package outbound

import (
	"context"
	"sort"
	"strings"
	"sync"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// MemoryArticleRepository implements application.ArticleRepository over an
// in-memory map keyed exactly as the table is keyed.
//
// It stores records, not aggregates, so every read and write exercises the real
// mapping, and it builds its keys with the same builders the table adapter uses.
// That is what makes it a useful test double rather than a second, friendlier
// implementation: a scope the caller forgot cannot address a row here either.
//
// It also holds the outbox, and commits the aggregate and its events under one
// lock — the atomic intent that P-15 asks for, with delivery left at least once.
type MemoryArticleRepository struct {
	mu       sync.RWMutex
	articles map[string]ArticleRecord
	outbox   map[string]OutboxRecord
	sequence uint64
}

// NewMemoryArticleRepository returns an empty repository.
func NewMemoryArticleRepository() *MemoryArticleRepository {
	return &MemoryArticleRepository{
		articles: map[string]ArticleRecord{},
		outbox:   map[string]OutboxRecord{},
	}
}

var _ application.ArticleRepository = (*MemoryArticleRepository)(nil)

func rowKey(pk, sortKey string) string { return pk + "\x00" + sortKey }

func (r *MemoryArticleRepository) addressOf(scope sk.DataScope, id domain.ArticleId) (string, error) {
	pk, err := ArticlePartitionKey(scope)
	if err != nil {
		return "", err
	}
	sortKey, err := ArticleSortKey(id)
	if err != nil {
		return "", err
	}
	return rowKey(pk, sortKey), nil
}

// Load returns the article stored in this scope, or ErrNotFound. An article that
// exists for another tenant is not found here, and nothing distinguishes the two
// cases to the caller.
func (r *MemoryArticleRepository) Load(_ context.Context, scope sk.DataScope, id domain.ArticleId) (*domain.Article, error) {
	address, err := r.addressOf(scope, id)
	if err != nil {
		return nil, err
	}
	r.mu.RLock()
	rec, ok := r.articles[address]
	r.mu.RUnlock()
	if !ok {
		return nil, application.ErrNotFound
	}
	return FromArticleRecord(scope, rec)
}

// Create stores a new article with its events in one commit.
func (r *MemoryArticleRepository) Create(_ context.Context, scope sk.DataScope, article *domain.Article, events []domain.Event) error {
	rec, err := ToArticleRecord(scope, article)
	if err != nil {
		return err
	}
	address, err := r.addressOf(scope, article.Id())
	if err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.articles[address]; exists {
		return application.ErrAlreadyExists
	}
	pending, err := r.stageEvents(scope, events)
	if err != nil {
		return err
	}
	r.commit(address, rec, pending)
	return nil
}

// Save stores a changed article with its events in one commit, only if the
// stored version still matches expected.
func (r *MemoryArticleRepository) Save(_ context.Context, scope sk.DataScope, article *domain.Article, expected domain.Version, events []domain.Event) error {
	rec, err := ToArticleRecord(scope, article)
	if err != nil {
		return err
	}
	address, err := r.addressOf(scope, article.Id())
	if err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	stored, exists := r.articles[address]
	if !exists {
		return application.ErrNotFound
	}
	if stored.Version != expected.Uint() {
		return application.ErrVersionConflict
	}
	pending, err := r.stageEvents(scope, events)
	if err != nil {
		return err
	}
	r.commit(address, rec, pending)
	return nil
}

// stageEvents maps the events without publishing them. Callers hold the lock.
func (r *MemoryArticleRepository) stageEvents(scope sk.DataScope, events []domain.Event) (map[string]OutboxRecord, error) {
	pending := make(map[string]OutboxRecord, len(events))
	next := r.sequence
	for _, e := range events {
		next++
		out, err := ToOutboxRecord(scope, next, e)
		if err != nil {
			return nil, err
		}
		pending[rowKey(out.PK, out.SK)] = out
	}
	return pending, nil
}

// commit applies the article and its events together. Callers hold the lock.
func (r *MemoryArticleRepository) commit(address string, rec ArticleRecord, pending map[string]OutboxRecord) {
	r.articles[address] = rec
	for k, v := range pending {
		r.outbox[k] = v
		if v.Sequence > r.sequence {
			r.sequence = v.Sequence
		}
	}
}

// ListByState returns a page from the state index, within one scope.
func (r *MemoryArticleRepository) ListByState(_ context.Context, scope sk.DataScope, state domain.EditorialState, page application.PageRequest) (application.SummaryPage, error) {
	indexPK, err := StateIndexPartitionKey(scope, state)
	if err != nil {
		return application.SummaryPage{}, err
	}

	r.mu.RLock()
	matched := make([]ArticleRecord, 0, 8)
	for _, rec := range r.articles {
		if rec.GSI1PK == indexPK && rec.GSI1SK > page.Cursor {
			matched = append(matched, rec)
		}
	}
	r.mu.RUnlock()

	sort.Slice(matched, func(i, j int) bool { return matched[i].GSI1SK < matched[j].GSI1SK })

	var lastKey string

	out := application.SummaryPage{}
	for _, rec := range matched {
		if page.Limit > 0 && len(out.Items) == page.Limit {
			// The cursor is the last key *included*, and the next page asks for
			// keys strictly after it. Handing back the first excluded key would
			// skip a row on every page boundary.
			out.NextCursor = lastKey
			break
		}
		summary, err := toSummary(rec)
		if err != nil {
			return application.SummaryPage{}, err
		}
		out.Items = append(out.Items, summary)
		lastKey = rec.GSI1SK
	}
	return out, nil
}

func toSummary(rec ArticleRecord) (application.ArticleSummary, error) {
	if len(rec.Revisions) == 0 {
		return application.ArticleSummary{}, &KeyError{detail: "a stored article has no revisions"}
	}
	current := rec.Revisions[len(rec.Revisions)-1]
	id, err := domain.ParseArticleId(rec.ArticleId)
	if err != nil {
		return application.ArticleSummary{}, err
	}
	state, err := domain.ParseEditorialState(rec.State)
	if err != nil {
		return application.ArticleSummary{}, err
	}
	headline, err := domain.ParseHeadline(current.Headline)
	if err != nil {
		return application.ArticleSummary{}, err
	}
	locale, err := domain.ParseLocale(current.Locale)
	if err != nil {
		return application.ArticleSummary{}, err
	}
	number, err := domain.ParseRevisionNumber(current.Number)
	if err != nil {
		return application.ArticleSummary{}, err
	}
	hash, err := domain.ParseContentHash(current.ContentHash)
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
	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make([]OutboxRecord, 0, 8)
	for _, rec := range r.outbox {
		if rec.PK == pk && !rec.Delivered {
			out = append(out, rec)
		}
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
	r.mu.Lock()
	defer r.mu.Unlock()
	address := rowKey(pk, sortKey)
	rec, ok := r.outbox[address]
	if !ok {
		return application.ErrNotFound
	}
	rec.Delivered = true
	r.outbox[address] = rec
	return nil
}

// Rows returns every stored row key. It exists for tests that assert what the
// key layout actually is, rather than trusting that it is tenant-leading.
func (r *MemoryArticleRepository) Rows() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.articles)+len(r.outbox))
	for k := range r.articles {
		out = append(out, strings.ReplaceAll(k, "\x00", " | "))
	}
	for k := range r.outbox {
		out = append(out, strings.ReplaceAll(k, "\x00", " | "))
	}
	sort.Strings(out)
	return out
}

// StaticMediaGateway is a MediaGateway that answers from a fixed set of
// validated correlations, per scope. The real adapter calls Media and Documents.
type StaticMediaGateway struct {
	mu        sync.RWMutex
	validated map[string]map[string]struct{}
}

// NewStaticMediaGateway returns an empty gateway.
func NewStaticMediaGateway() *StaticMediaGateway {
	return &StaticMediaGateway{validated: map[string]map[string]struct{}{}}
}

var _ application.MediaGateway = (*StaticMediaGateway)(nil)

// Validate marks a correlation as a validated asset in one scope.
func (g *StaticMediaGateway) Validate(scope sk.DataScope, cover domain.MediaCorrelationId) error {
	if err := scope.Validate(); err != nil {
		return ErrUnscoped
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	token := scope.String()
	if g.validated[token] == nil {
		g.validated[token] = map[string]struct{}{}
	}
	g.validated[token][cover.String()] = struct{}{}
	return nil
}

// IsCoverAssetValidated answers only for the scope it is asked about.
func (g *StaticMediaGateway) IsCoverAssetValidated(_ context.Context, scope sk.DataScope, cover domain.MediaCorrelationId) (bool, error) {
	if err := scope.Validate(); err != nil {
		return false, ErrUnscoped
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	_, ok := g.validated[scope.String()][cover.String()]
	return ok, nil
}
