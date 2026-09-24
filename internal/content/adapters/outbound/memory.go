package outbound

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/memtable"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// stateIndex is the state index's name in the table definition.
const stateIndex = "gsi1"

// MemoryArticleRepository implements application.ArticleRepository over
// internal/platform/memtable, keyed exactly as the table is keyed.
//
// It stores records, not aggregates, so every read and write exercises the real
// mapping, and it builds its keys with the same builders the table adapter will
// use. The table refuses what DynamoDB would: a key outside the caller's scope,
// an item over the 256 KiB budget, a transaction over 50 actions or 2 MiB, a
// failed condition. That is what makes it a useful stand-in rather than a
// second, friendlier implementation.
//
// An article's root item, its new revision items and its outbox rows commit in
// one scoped transaction — the atomic intent P-15 asks for, with delivery left
// at least once.
type MemoryArticleRepository struct {
	table *memtable.Table

	// mu serializes the outbox sequence, which DKP-10 replaces with the
	// aggregate version, and the record of written keys behind Rows.
	mu       sync.Mutex
	sequence uint64
	written  map[string]struct{}
	// events holds each outbox row's domain event by row address. The stored
	// row cannot carry it (OutboxRecord.Event is not serialized), and the
	// relay needs it to build the message; see OutboxRecord.
	events map[string]domain.Event
}

// NewMemoryArticleRepository returns an empty repository.
func NewMemoryArticleRepository() *MemoryArticleRepository {
	table, err := memtable.New(memtable.IndexSpec{Name: stateIndex, Projection: summaryAttributes})
	if err != nil {
		// The definition is a constant; failing to build it is a programming error.
		panic(err)
	}
	return &MemoryArticleRepository{table: table, written: map[string]struct{}{}, events: map[string]domain.Event{}}
}

var _ application.ArticleRepository = (*MemoryArticleRepository)(nil)

// Load returns the article stored in this scope, or ErrNotFound. An article that
// exists for another tenant is not found here, and nothing distinguishes the two
// cases to the caller.
func (r *MemoryArticleRepository) Load(_ context.Context, scope sk.DataScope, id domain.ArticleId) (*domain.Article, error) {
	items, found, err := r.loadItems(scope, id)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, application.ErrNotFound
	}
	return FromArticleItems(scope, items)
}

// loadItems reads the root item and every revision child of one article.
func (r *MemoryArticleRepository) loadItems(scope sk.DataScope, id domain.ArticleId) (ArticleItems, bool, error) {
	pk, err := ArticlePartitionKey(scope, id)
	if err != nil {
		return ArticleItems{}, false, err
	}
	var items ArticleItems
	found, err := r.table.GetInto(scope, pk, MetaSortKey(), &items.Meta)
	if err != nil || !found {
		return ArticleItems{}, found, storeErr(err)
	}
	q := memtable.Query{PK: pk, SKPrefix: revisionPrefix(), Limit: memtable.MaxPageSize}
	for {
		page, err := r.table.Query(scope, q)
		if err != nil {
			return ArticleItems{}, false, storeErr(err)
		}
		for _, stored := range page.Items {
			var ri RevisionItem
			if err := json.Unmarshal(stored.Record, &ri); err != nil {
				return ArticleItems{}, false, &KeyError{detail: "a stored revision item does not decode"}
			}
			items.Revisions = append(items.Revisions, ri)
		}
		if page.Next == "" {
			return items, true, nil
		}
		q.After = page.Next
	}
}

// Create stores a new article with its events in one commit.
func (r *MemoryArticleRepository) Create(_ context.Context, scope sk.DataScope, article *domain.Article, events []domain.Event) error {
	items, err := ToArticleItems(scope, article)
	if err != nil {
		return err
	}
	puts := []memtable.Put{metaPut(items.Meta, memtable.Condition{IfAbsent: true})}
	for _, ri := range items.Revisions {
		puts = append(puts, revisionPut(ri))
	}
	err = r.commit(scope, puts, events)
	if errors.Is(err, memtable.ErrConditionFailed) {
		return application.ErrAlreadyExists
	}
	return err
}

// Save stores a changed article with its events in one commit, only if the
// stored version still matches expected. Only revisions newer than the stored
// ones are written: revision items are append-only.
func (r *MemoryArticleRepository) Save(_ context.Context, scope sk.DataScope, article *domain.Article, expected domain.Version, events []domain.Event) error {
	items, err := ToArticleItems(scope, article)
	if err != nil {
		return err
	}
	var stored ArticleRecord
	found, err := r.table.GetInto(scope, items.Meta.PK, MetaSortKey(), &stored)
	if err != nil {
		return storeErr(err)
	}
	if !found {
		return application.ErrNotFound
	}
	if stored.Version != expected.Uint() {
		return application.ErrVersionConflict
	}
	puts := []memtable.Put{metaPut(items.Meta, memtable.Condition{VersionAttr: "version", Version: expected.Uint()})}
	for _, ri := range items.Revisions {
		if ri.Number > stored.RevisionCount {
			puts = append(puts, revisionPut(ri))
		}
	}
	err = r.commit(scope, puts, events)
	if errors.Is(err, memtable.ErrConditionFailed) {
		// The article moved between the read and the write.
		return application.ErrVersionConflict
	}
	return err
}

func metaPut(rec ArticleRecord, c memtable.Condition) memtable.Put {
	return memtable.Put{Item: memtable.Item{
		PK: rec.PK, SK: rec.SK, Record: rec,
		Indexes: map[string]memtable.IndexKey{stateIndex: {PK: rec.GSI1PK, SK: rec.GSI1SK}},
	}, Condition: c}
}

func revisionPut(ri RevisionItem) memtable.Put {
	return memtable.Put{Item: memtable.Item{PK: ri.PK, SK: ri.SK, Record: ri}, Condition: memtable.Condition{IfAbsent: true}}
}

// commit stages the events as outbox rows and writes everything in one scoped
// transaction. The sequence is only advanced when the transaction lands.
func (r *MemoryArticleRepository) commit(scope sk.DataScope, puts []memtable.Put, events []domain.Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	next := r.sequence
	staged := make(map[string]domain.Event, len(events))
	for _, e := range events {
		next++
		out, err := ToOutboxRecord(scope, next, e)
		if err != nil {
			return err
		}
		puts = append(puts, memtable.Put{Item: memtable.Item{PK: out.PK, SK: out.SK, Record: out}, Condition: memtable.Condition{IfAbsent: true}})
		staged[address(out.PK, out.SK)] = e
	}
	if err := r.table.Transact(scope, puts, nil); err != nil {
		return storeErr(err)
	}
	r.sequence = next
	for _, p := range puts {
		r.written[address(p.Item.PK, p.Item.SK)] = struct{}{}
	}
	for k, e := range staged {
		r.events[k] = e
	}
	return nil
}

func address(pk, sortKey string) string { return pk + "\x00" + sortKey }

// storeErr maps the table's refusals onto this package's contract. A
// condition failure is passed through for the caller to interpret.
func storeErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, sk.ErrScopeMissing):
		return ErrUnscoped
	case errors.Is(err, sk.ErrScopeMismatch):
		return &KeyError{detail: "a key does not belong to the scope it was used under"}
	}
	return err
}

// ListByState returns a page from the state index, within one scope.
func (r *MemoryArticleRepository) ListByState(_ context.Context, scope sk.DataScope, state domain.EditorialState, page application.PageRequest) (application.SummaryPage, error) {
	indexPK, err := StateIndexPartitionKey(scope, state)
	if err != nil {
		return application.SummaryPage{}, err
	}
	limit := page.Limit
	if limit <= 0 || limit > memtable.MaxPageSize {
		limit = memtable.MaxPageSize
	}
	after, err := base64.RawURLEncoding.DecodeString(page.Cursor)
	if err != nil {
		return application.SummaryPage{}, application.ErrInvalidCommand
	}
	got, err := r.table.Query(scope, memtable.Query{Index: stateIndex, PK: indexPK, After: string(after), Limit: limit})
	if err != nil {
		return application.SummaryPage{}, storeErr(err)
	}
	// The table's continuation carries raw keys and NUL separators; it leaves
	// the adapter encoded, never as it is. Signing it is DKP-17 (NFR-CAP-009).
	out := application.SummaryPage{NextCursor: base64.RawURLEncoding.EncodeToString([]byte(got.Next))}
	for _, stored := range got.Items {
		summary, err := toSummary(scope, stored.Record)
		if err != nil {
			return application.SummaryPage{}, err
		}
		out.Items = append(out.Items, summary)
	}
	return out, nil
}

// toSummary builds a summary from the state index's projection alone: the
// index never carries a body, so a listing cannot read one (ADR-0003 clause
// 11.3).
func toSummary(scope sk.DataScope, projected []byte) (application.ArticleSummary, error) {
	var rec ArticleRecord
	if err := json.Unmarshal(projected, &rec); err != nil {
		return application.ArticleSummary{}, &KeyError{detail: "a state index entry does not decode"}
	}
	tenant, ok := scope.TenantId()
	if !ok || rec.TenantId != tenant.String() || rec.SchemaVersion != schemaVersion {
		return application.ArticleSummary{}, &KeyError{detail: "a state index entry does not belong to the scope it was read under"}
	}
	id, err := domain.ParseArticleId(rec.ArticleId)
	if err != nil {
		return application.ArticleSummary{}, err
	}
	state, err := domain.ParseEditorialState(rec.State)
	if err != nil {
		return application.ArticleSummary{}, err
	}
	headline, err := domain.ParseHeadline(rec.Current.Headline)
	if err != nil {
		return application.ArticleSummary{}, err
	}
	locale, err := domain.ParseLocale(rec.Current.Locale)
	if err != nil {
		return application.ArticleSummary{}, err
	}
	number, err := domain.ParseRevisionNumber(rec.Current.Number)
	if err != nil {
		return application.ArticleSummary{}, err
	}
	hash, err := domain.ParseContentHash(rec.Current.ContentHash)
	if err != nil {
		return application.ArticleSummary{}, err
	}
	return application.ArticleSummary{
		Id: id, Headline: headline, Locale: locale, State: state,
		Version: domain.Version(rec.Version), CurrentRevision: number, ContentHash: hash,
	}, nil
}

// PendingOutbox returns one scope's undelivered facts in sequence order. It is
// what the relay reads; it never returns another scope's rows.
func (r *MemoryArticleRepository) PendingOutbox(scope sk.DataScope) ([]OutboxRecord, error) {
	pk, err := OutboxPartitionKey(scope)
	if err != nil {
		return nil, err
	}
	out := make([]OutboxRecord, 0, 8)
	q := memtable.Query{PK: pk, Limit: memtable.MaxPageSize}
	for {
		page, err := r.table.Query(scope, q)
		if err != nil {
			return nil, storeErr(err)
		}
		for _, stored := range page.Items {
			var rec OutboxRecord
			if err := json.Unmarshal(stored.Record, &rec); err != nil {
				return nil, &KeyError{detail: "a stored outbox row does not decode"}
			}
			if rec.Delivered {
				continue
			}
			r.mu.Lock()
			rec.Event = r.events[address(stored.PK, stored.SK)]
			r.mu.Unlock()
			out = append(out, rec)
		}
		if page.Next == "" {
			break
		}
		q.After = page.Next
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Sequence < out[j].Sequence })
	return out, nil
}

// MarkDelivered records that a fact has been relayed. Delivery is at least once,
// so a duplicate mark is an idempotent no-op rather than an error.
func (r *MemoryArticleRepository) MarkDelivered(scope sk.DataScope, sortKey string) error {
	pk, err := OutboxPartitionKey(scope)
	if err != nil {
		return err
	}
	var rec OutboxRecord
	found, err := r.table.GetInto(scope, pk, sortKey, &rec)
	if err != nil {
		return storeErr(err)
	}
	if !found {
		return application.ErrNotFound
	}
	if rec.Delivered {
		return nil
	}
	rec.Delivered = true
	put := memtable.Put{Item: memtable.Item{PK: pk, SK: sortKey, Record: rec}, Condition: memtable.Condition{IfPresent: true}}
	return storeErr(r.table.Transact(scope, []memtable.Put{put}, nil))
}

// Rows returns every stored row key this repository has written. It exists for
// tests that assert what the key layout actually is, rather than trusting that
// it is tenant-leading; the table itself offers no scan.
func (r *MemoryArticleRepository) Rows() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.written))
	for k := range r.written {
		out = append(out, strings.ReplaceAll(k, "\x00", " | "))
	}
	sort.Strings(out)
	return out
}

// StaticMediaGateway is a MediaGateway that answers from a fixed set of
// validated correlations, per scope. The real adapter calls Media and Documents.
type StaticMediaGateway struct {
	mu        sync.RWMutex
	validated map[sk.DataScope]map[string]struct{}
}

// NewStaticMediaGateway returns an empty gateway.
func NewStaticMediaGateway() *StaticMediaGateway {
	return &StaticMediaGateway{validated: map[sk.DataScope]map[string]struct{}{}}
}

var _ application.MediaGateway = (*StaticMediaGateway)(nil)

// Validate marks a correlation as a validated asset in one scope.
func (g *StaticMediaGateway) Validate(scope sk.DataScope, cover domain.MediaCorrelationId) error {
	if err := scope.Validate(); err != nil {
		return ErrUnscoped
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.validated[scope] == nil {
		g.validated[scope] = map[string]struct{}{}
	}
	g.validated[scope][cover.String()] = struct{}{}
	return nil
}

// IsCoverAssetValidated answers only for the scope it is asked about.
func (g *StaticMediaGateway) IsCoverAssetValidated(_ context.Context, scope sk.DataScope, cover domain.MediaCorrelationId) (bool, error) {
	if err := scope.Validate(); err != nil {
		return false, ErrUnscoped
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	_, ok := g.validated[scope][cover.String()]
	return ok, nil
}
