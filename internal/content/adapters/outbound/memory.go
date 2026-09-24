package outbound

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// MemoryArticleRepository implements application.ArticleRepository over
// in-memory maps keyed exactly as the table and its state index are keyed.
//
// It stores records, not aggregates, so every read and write exercises the real
// mapping, and it builds its keys with the same builders the table adapter uses.
// That is what makes it a useful test double rather than a second, friendlier
// implementation: a scope the caller forgot cannot address a row here either.
//
// It models the table semantics the key design depends on:
//
//   - An article is several items: META and one REV child per revision. A
//     command reload reads META and then the REV children of that one
//     partition; a listing reads the state index only, never META and never a
//     revision. Every item returned by a read is recorded (Reads), so a test
//     can prove which items a use case touched.
//   - Create and Save are one-scope transactions: META, each new REV child and
//     the outbox rows commit together or not at all. Create is conditional on
//     META and every REV child being absent; Save is conditional on the stored
//     version (and revision) being the expected one, and on every new REV child
//     being absent.
//   - Every item is held to MaxItemBytes and every transaction to
//     MaxTransactionItems and MaxTransactionBytes (NFR-CAP-001).
//   - The state index holds one StateIndexEntry per article, replaced when
//     META moves, carrying the projected summary only.
//   - The clause 9 inventory index holds one entry per base item that
//     carries the inventory attribute, META and every REV child, as a sparse
//     DynamoDB index would. The legacy outbox rows carry none, so they are
//     not in it until DKP-10 moves them into the article partition.
//
// It also holds the legacy outbox, and commits the aggregate and its events
// under one lock: the atomic intent that P-15 asks for, with delivery left at
// least once.
type MemoryArticleRepository struct {
	mu         sync.RWMutex
	metas      map[string]ArticleMetaRecord         // by PK
	revisions  map[string]map[string]RevisionRecord // by PK, then SK
	stateIndex map[string]StateIndexEntry           // by the PK of the META item that projects it
	inventory  map[string]map[string]itemRef        // by INVPK, then INVSK
	outbox     map[string]OutboxRecord
	sequence   uint64

	readsMu sync.Mutex
	reads   []ItemRead
}

// NewMemoryArticleRepository returns an empty repository.
func NewMemoryArticleRepository() *MemoryArticleRepository {
	return &MemoryArticleRepository{
		metas:      map[string]ArticleMetaRecord{},
		revisions:  map[string]map[string]RevisionRecord{},
		stateIndex: map[string]StateIndexEntry{},
		inventory:  map[string]map[string]itemRef{},
		outbox:     map[string]OutboxRecord{},
	}
}

// itemRef is where an inventory entry points: one base-table item.
type itemRef struct{ pk, sk string }

var _ application.ArticleRepository = (*MemoryArticleRepository)(nil)

// ItemRead is one item a read returned: from the base table, or from the
// state index when Index is set.
type ItemRead struct {
	Index bool
	PK    string
	SK    string
}

func (r ItemRead) String() string {
	where := "table"
	if r.Index {
		where = "index"
	}
	return where + " " + r.PK + " | " + r.SK
}

// Reads returns every item returned by a read since the repository was made
// or ResetReads was called, in order.
func (r *MemoryArticleRepository) Reads() []ItemRead {
	r.readsMu.Lock()
	defer r.readsMu.Unlock()
	return append([]ItemRead(nil), r.reads...)
}

// ResetReads forgets the recorded reads.
func (r *MemoryArticleRepository) ResetReads() {
	r.readsMu.Lock()
	defer r.readsMu.Unlock()
	r.reads = nil
}

func (r *MemoryArticleRepository) recordRead(index bool, pk, sortKey string) {
	r.readsMu.Lock()
	defer r.readsMu.Unlock()
	r.reads = append(r.reads, ItemRead{Index: index, PK: pk, SK: sortKey})
}

func rowKey(pk, sortKey string) string { return pk + "\x00" + sortKey }

// StorageError is a refusal by the store that is neither a key problem nor a
// concurrency conflict. Its Code is stable and its Detail never carries
// content.
type StorageError struct {
	Code   string
	Detail string
}

func (e *StorageError) Error() string {
	if e.Detail == "" {
		return e.Code
	}
	return e.Code + ": " + e.Detail
}

// Is matches by Code.
func (e *StorageError) Is(target error) bool {
	other, ok := target.(*StorageError)
	return ok && other.Code == e.Code
}

// Sentinels for errors.Is.
var (
	// ErrOverBudget: an item or a transaction exceeds an NFR-CAP-001 budget.
	ErrOverBudget = &StorageError{Code: "editorial_item_over_budget"}
	// ErrIncompleteChange: a Save whose events do not account for the
	// revisions the aggregate gained, so the new revision children cannot be
	// named without reading the stored article first.
	ErrIncompleteChange = &StorageError{Code: "editorial_change_incomplete"}
)

// transaction is the write set of one Create or Save: one scope, one article.
type transaction struct {
	meta      ArticleMetaRecord
	revisions []RevisionRecord
	outbox    map[string]OutboxRecord
}

// checkBudget holds the write set to the NFR-CAP-001 budgets before anything
// is applied.
func (tx transaction) checkBudget() error {
	if n := 1 + len(tx.revisions) + len(tx.outbox); n > MaxTransactionItems {
		return &StorageError{Code: ErrOverBudget.Code, Detail: fmt.Sprintf("a write of %d items exceeds the %d-item transaction budget", n, MaxTransactionItems)}
	}
	total := 0
	measure := func(what string, record any) error {
		n := ItemBytes(record)
		if n > MaxItemBytes {
			return &StorageError{Code: ErrOverBudget.Code, Detail: fmt.Sprintf("a %s item of %d bytes exceeds the %d-byte item budget", what, n, MaxItemBytes)}
		}
		total += n
		return nil
	}
	if err := measure("META", tx.meta); err != nil {
		return err
	}
	for _, rev := range tx.revisions {
		if err := measure("revision", rev); err != nil {
			return err
		}
	}
	for _, out := range tx.outbox {
		if err := measure("outbox", out); err != nil {
			return err
		}
	}
	if total > MaxTransactionBytes {
		return &StorageError{Code: ErrOverBudget.Code, Detail: fmt.Sprintf("a write of %d bytes exceeds the %d-byte transaction budget", total, MaxTransactionBytes)}
	}
	return nil
}

// Load returns the article stored in this scope, or ErrNotFound. An article that
// exists for another tenant is not found here, and nothing distinguishes the two
// cases to the caller: the other tenant's article is in another partition.
//
// It is the command reload: a strong read of META, then of the REV children of
// the same partition, because the aggregate is rebuilt with its history.
func (r *MemoryArticleRepository) Load(_ context.Context, scope sk.DataScope, id domain.ArticleId) (*domain.Article, error) {
	pk, err := ArticlePartitionKey(scope, id)
	if err != nil {
		return nil, err
	}
	r.mu.RLock()
	meta, ok := r.metas[pk.String()]
	revisions := r.revisionsOf(pk.String())
	r.mu.RUnlock()
	if !ok {
		return nil, application.ErrNotFound
	}
	r.recordRead(false, meta.PK, meta.SK)
	for _, rev := range revisions {
		r.recordRead(false, rev.PK, rev.SK)
	}
	return FromArticleItems(scope, ArticleItems{Meta: meta, Revisions: revisions})
}

// LoadRevision reads one revision child by exact key. It is not a port: it
// exists so a history read can be expressed, and proven scope-bound, without
// rebuilding the aggregate. Another tenant's revision with the same article id
// and number is not found.
func (r *MemoryArticleRepository) LoadRevision(_ context.Context, scope sk.DataScope, id domain.ArticleId, number domain.RevisionNumber) (domain.Revision, error) {
	pk, err := ArticlePartitionKey(scope, id)
	if err != nil {
		return domain.Revision{}, err
	}
	sortKey, err := RevisionSortKey(number)
	if err != nil {
		return domain.Revision{}, err
	}
	r.mu.RLock()
	rec, ok := r.revisions[pk.String()][sortKey.String()]
	r.mu.RUnlock()
	if !ok {
		return domain.Revision{}, application.ErrNotFound
	}
	r.recordRead(false, rec.PK, rec.SK)
	if rec.SchemaVersion != articleSchemaVersion || rec.ArticleId != id.String() {
		return domain.Revision{}, &KeyError{detail: "the stored revision is not the one its key names"}
	}
	if err := checkOwnership(scope, rec.TenantId, rec.PK, id); err != nil {
		return domain.Revision{}, err
	}
	return fromRevisionRecord(rec)
}

// revisionsOf returns the REV children of one partition in sort-key order,
// which is revision order. Callers hold the lock.
func (r *MemoryArticleRepository) revisionsOf(pk string) []RevisionRecord {
	children := r.revisions[pk]
	out := make([]RevisionRecord, 0, len(children))
	for _, rec := range children {
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SK < out[j].SK })
	return out
}

// Create stores a new article, its revision children and its events in one
// commit, only if none of its items exists yet.
func (r *MemoryArticleRepository) Create(_ context.Context, scope sk.DataScope, article *domain.Article, events []domain.Event) error {
	items, err := ToArticleItems(scope, article)
	if err != nil {
		return err
	}
	pk := items.Meta.PK

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.metas[pk]; exists {
		return application.ErrAlreadyExists
	}
	for _, rev := range items.Revisions {
		if _, exists := r.revisions[pk][rev.SK]; exists {
			return application.ErrAlreadyExists
		}
	}
	pending, err := r.stageEvents(scope, events)
	if err != nil {
		return err
	}
	tx := transaction{meta: items.Meta, revisions: items.Revisions, outbox: pending}
	if err := tx.checkBudget(); err != nil {
		return err
	}
	r.commit(tx)
	return nil
}

// Save stores a changed article with its events in one commit, only if the
// stored version still matches expected.
//
// It writes META and one REV child for each revision the change created, and
// it learns which revisions those are from the events it commits: each
// ArticleRevised names one. That is what a table adapter can do without
// reading first, and the condition it would send is the one checked here:
// META is at the expected version and at the revision before the new ones,
// and every new REV child is absent. An aggregate that gained a revision no
// event announces is refused as an incomplete change.
func (r *MemoryArticleRepository) Save(_ context.Context, scope sk.DataScope, article *domain.Article, expected domain.Version, events []domain.Event) error {
	meta, err := toMetaRecord(scope, article)
	if err != nil {
		return err
	}
	created, err := revisionsCreatedBy(article, events)
	if err != nil {
		return err
	}
	base := meta.CurrentRevision - uint64(len(created))
	revisions := make([]RevisionRecord, 0, len(created))
	for _, rev := range created {
		rec, err := toRevisionRecord(scope, article.Id(), meta, rev)
		if err != nil {
			return err
		}
		revisions = append(revisions, rec)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	stored, exists := r.metas[meta.PK]
	if !exists {
		return application.ErrNotFound
	}
	if stored.Version != expected.Uint() {
		return application.ErrVersionConflict
	}
	if stored.CurrentRevision != base {
		return &StorageError{Code: ErrIncompleteChange.Code, Detail: "the stored article is not at the revision the change started from"}
	}
	for _, rev := range revisions {
		if _, taken := r.revisions[meta.PK][rev.SK]; taken {
			return application.ErrVersionConflict
		}
	}
	pending, err := r.stageEvents(scope, events)
	if err != nil {
		return err
	}
	tx := transaction{meta: meta, revisions: revisions, outbox: pending}
	if err := tx.checkBudget(); err != nil {
		return err
	}
	r.commit(tx)
	return nil
}

// revisionsCreatedBy returns the revisions the events say this change created,
// in order. They must be the newest revisions of the aggregate, contiguous and
// ending at its current revision.
func revisionsCreatedBy(article *domain.Article, events []domain.Event) ([]domain.Revision, error) {
	if article == nil {
		return nil, &KeyError{detail: "no article to map"}
	}
	var numbers []uint64
	for _, e := range events {
		switch revised := e.(type) {
		case domain.ArticleRevised:
			numbers = append(numbers, revised.Revision.Uint())
		case *domain.ArticleRevised:
			if revised != nil {
				numbers = append(numbers, revised.Revision.Uint())
			}
		}
	}
	sort.Slice(numbers, func(i, j int) bool { return numbers[i] < numbers[j] })
	all := article.Revisions()
	current := uint64(len(all))
	if uint64(len(numbers)) > current {
		return nil, &StorageError{Code: ErrIncompleteChange.Code, Detail: "the events name more revisions than the article holds"}
	}
	first := current - uint64(len(numbers)) + 1
	out := make([]domain.Revision, 0, len(numbers))
	for i, n := range numbers {
		if n != first+uint64(i) {
			return nil, &StorageError{Code: ErrIncompleteChange.Code, Detail: "the revised events do not name the newest revisions of the article"}
		}
		out = append(out, all[n-1])
	}
	return out, nil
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

// commit applies one transaction. The state index entry of the article is
// replaced by the projection of the new META, which is what moving GSI1PK and
// GSI1SK does to a DynamoDB index. Callers hold the lock.
func (r *MemoryArticleRepository) commit(tx transaction) {
	pk := tx.meta.PK
	if old, ok := r.metas[pk]; ok {
		r.unindexInventory(old.InvPK, old.InvSK)
	}
	r.metas[pk] = tx.meta
	r.indexInventory(tx.meta.InvPK, tx.meta.InvSK, tx.meta.PK, tx.meta.SK)
	if r.revisions[pk] == nil {
		r.revisions[pk] = map[string]RevisionRecord{}
	}
	for _, rev := range tx.revisions {
		if old, ok := r.revisions[pk][rev.SK]; ok {
			r.unindexInventory(old.InvPK, old.InvSK)
		}
		r.revisions[pk][rev.SK] = rev
		r.indexInventory(rev.InvPK, rev.InvSK, rev.PK, rev.SK)
	}
	r.stateIndex[pk] = ProjectStateIndex(tx.meta)
	for k, v := range tx.outbox {
		r.outbox[k] = v
		if v.Sequence > r.sequence {
			r.sequence = v.Sequence
		}
	}
}

// indexInventory files one base item under its inventory pair. An item
// without the attribute is not in the index, as in a sparse DynamoDB index.
// Callers hold the lock.
func (r *MemoryArticleRepository) indexInventory(invPK, invSK, pk, sortKey string) {
	if invPK == "" {
		return
	}
	if r.inventory[invPK] == nil {
		r.inventory[invPK] = map[string]itemRef{}
	}
	r.inventory[invPK][invSK] = itemRef{pk: pk, sk: sortKey}
}

// unindexInventory removes one inventory entry. Callers hold the lock.
func (r *MemoryArticleRepository) unindexInventory(invPK, invSK string) {
	if invPK == "" {
		return
	}
	delete(r.inventory[invPK], invSK)
	if len(r.inventory[invPK]) == 0 {
		delete(r.inventory, invPK)
	}
}

// InventoryEntry is one entry of the clause 9 inventory index: the inventory
// key pair a base item carries, and the base-table key it points at.
type InventoryEntry struct {
	InventoryPK string
	InventorySK string
	PK          string
	SK          string
}

// Inventory enumerates every base item one tenant owns in this context,
// through every fixed bucket of the inventory scheme, in inventory order. It
// reads the inventory index only and needs no knowledge of the article
// layout. It is not an application port: it is what restore, export and
// offboarding workers read (ADR-0003 clauses 9 and 11.7), and it refuses the
// platform scope and an unset scope.
//
// The legacy outbox rows are not in it: they predate the grammar, and DKP-10
// moves them into the article partition, where they gain the attribute.
func (r *MemoryArticleRepository) Inventory(_ context.Context, scope sk.DataScope) ([]InventoryEntry, error) {
	partitions, err := InventoryPartitionKeys(scope)
	if err != nil {
		return nil, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]InventoryEntry, 0)
	for _, pk := range partitions {
		entries := r.inventory[pk.String()]
		keys := make([]string, 0, len(entries))
		for key := range entries {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			ref := entries[key]
			out = append(out, InventoryEntry{InventoryPK: pk.String(), InventorySK: key, PK: ref.pk, SK: ref.sk})
		}
	}
	return out, nil
}

// ListByState returns a page from the state index, within one scope.
//
// The walk: for each UTC day of the window, oldest first, it queries every
// fixed bucket of that day's partition and merges the entries in sort-key
// order, which is last-change order at fixed width and then article id. The
// page cursor is the sort key of the last entry returned; the next page starts
// on that entry's day, strictly after it, and moves on through later days. So
// every entry is returned once across a page boundary, including two entries
// in the same second. The cursor is checked to be a sort key this adapter
// renders (it is signed in DKP-17). The listing reads index entries only.
func (r *MemoryArticleRepository) ListByState(_ context.Context, scope sk.DataScope, state domain.EditorialState, page application.PageRequest) (application.SummaryPage, error) {
	if err := requireTenant(scope); err != nil {
		return application.SummaryPage{}, err
	}
	if _, err := domain.ParseEditorialState(string(state)); err != nil {
		return application.SummaryPage{}, &KeyError{detail: "a state index key needs a known editorial state"}
	}
	days, err := page.Days()
	if err != nil {
		return application.SummaryPage{}, err
	}
	buckets, err := StateIndexBuckets()
	if err != nil {
		return application.SummaryPage{}, err
	}
	limit := page.Limit
	if limit <= 0 {
		limit = application.DefaultPageLimit
	}
	if limit > application.MaxPageLimit {
		limit = application.MaxPageLimit
	}
	var cursorDay time.Time
	if page.Cursor != "" {
		at, err := parseStateCursor(page.Cursor)
		if err != nil {
			return application.SummaryPage{}, err
		}
		cursorDay = utcDay(at)
	}

	out := application.SummaryPage{}
	last := ""
	for _, day := range days {
		if !cursorDay.IsZero() && day.Before(cursorDay) {
			continue
		}
		after := ""
		if day.Equal(cursorDay) {
			after = page.Cursor
		}
		var entries []StateIndexEntry
		for _, bucket := range buckets {
			indexPK, err := StateIndexPartitionKey(scope, state, day, bucket)
			if err != nil {
				return application.SummaryPage{}, err
			}
			entries = append(entries, r.queryStateIndex(indexPK, after)...)
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].GSI1SK < entries[j].GSI1SK })
		for _, entry := range entries {
			if len(out.Items) == limit {
				// The cursor is the last key *included*, and the next page
				// asks for keys strictly after it. Handing back the first
				// excluded key would skip a row on every page boundary.
				out.NextCursor = last
				return out, nil
			}
			summary, err := toSummary(scope, entry)
			if err != nil {
				return application.SummaryPage{}, err
			}
			out.Items = append(out.Items, summary)
			last = entry.GSI1SK
		}
	}
	return out, nil
}

// queryStateIndex is one index Query: the entries of one index partition with
// a sort key strictly after the given one, in sort-key order.
func (r *MemoryArticleRepository) queryStateIndex(indexPK keygrammar.IndexKey, after string) []StateIndexEntry {
	r.mu.RLock()
	matched := make([]StateIndexEntry, 0, 8)
	for _, entry := range r.stateIndex {
		if entry.GSI1PK == indexPK.String() && entry.GSI1SK > after {
			matched = append(matched, entry)
		}
	}
	r.mu.RUnlock()
	sort.Slice(matched, func(i, j int) bool { return matched[i].GSI1SK < matched[j].GSI1SK })
	for _, entry := range matched {
		r.recordRead(true, entry.GSI1PK, entry.GSI1SK)
	}
	return matched
}

// parseStateCursor accepts only a state index sort key this adapter would
// render, and returns the time it names.
func parseStateCursor(cursor string) (time.Time, error) {
	invalid := fmt.Errorf("%w: the page cursor is not one this listing issued", application.ErrInvalidCommand)
	parts := strings.Split(cursor, "#")
	if len(parts) != 4 {
		return time.Time{}, invalid
	}
	at, err := keygrammar.ParseKeyTime(parts[1])
	if err != nil {
		return time.Time{}, invalid
	}
	id, err := domain.ParseArticleId(parts[3])
	if err != nil {
		return time.Time{}, invalid
	}
	want, err := StateIndexSortKey(at, id)
	if err != nil || want.String() != cursor {
		return time.Time{}, invalid
	}
	return at, nil
}

func utcDay(t time.Time) time.Time {
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
}

// toSummary maps one state index entry to the listing projection. It reads
// nothing else: the entry carries every attribute a summary needs.
func toSummary(scope sk.DataScope, entry StateIndexEntry) (application.ArticleSummary, error) {
	tenant, ok := scope.TenantId()
	if !ok || entry.TenantId != tenant.String() {
		return application.ArticleSummary{}, &KeyError{detail: "an index entry does not belong to the scope it was read under"}
	}
	id, err := domain.ParseArticleId(entry.ArticleId)
	if err != nil {
		return application.ArticleSummary{}, err
	}
	state, err := domain.ParseEditorialState(entry.State)
	if err != nil {
		return application.ArticleSummary{}, err
	}
	headline, err := domain.ParseHeadline(entry.Headline)
	if err != nil {
		return application.ArticleSummary{}, err
	}
	locale, err := domain.ParseLocale(entry.Locale)
	if err != nil {
		return application.ArticleSummary{}, err
	}
	number, err := domain.ParseRevisionNumber(entry.CurrentRevision)
	if err != nil {
		return application.ArticleSummary{}, err
	}
	hash, err := domain.ParseContentHash(entry.ContentHash)
	if err != nil {
		return application.ArticleSummary{}, err
	}
	return application.ArticleSummary{
		Id: id, Headline: headline, Locale: locale, State: state,
		Version: domain.Version(entry.Version), CurrentRevision: number, ContentHash: hash,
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

// Rows returns every stored base-table row key, META, revision and outbox
// alike. It exists for tests that assert what the key layout actually is,
// rather than trusting that it is tenant-leading.
func (r *MemoryArticleRepository) Rows() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.metas)+len(r.outbox))
	for _, meta := range r.metas {
		out = append(out, meta.PK+" | "+meta.SK)
	}
	for _, children := range r.revisions {
		for _, rev := range children {
			out = append(out, rev.PK+" | "+rev.SK)
		}
	}
	for k := range r.outbox {
		out = append(out, strings.ReplaceAll(k, "\x00", " | "))
	}
	sort.Strings(out)
	return out
}

// IndexRows returns every state index entry key, "GSI1PK | GSI1SK".
func (r *MemoryArticleRepository) IndexRows() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.stateIndex))
	for _, entry := range r.stateIndex {
		out = append(out, entry.GSI1PK+" | "+entry.GSI1SK)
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
