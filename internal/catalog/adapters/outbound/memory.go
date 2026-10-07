// Package outbound implements the Product catalog ports: key construction,
// records, the source-digest uniqueness claim, the listing and inventory
// indexes, and the co-located transactional outbox with its pending index.
//
// The key layout is in keys.go and outbox.go. The store below is in memory,
// and it models the DynamoDB behaviours the layout depends on: a partition is
// queried in sort-key order, an index holds only the items that carry its
// attributes, and a write that fails a condition leaves nothing behind.
package outbound

import (
	"context"
	"sort"
	"sync"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

const schemaVersion = 1

// ErrUnscoped is returned when a scope nobody set reaches a record mapper.
// The keygrammar builders return keygrammar.ErrScopeMissing instead.
var ErrUnscoped = &KeyError{detail: "no usable data scope was supplied to a key builder"}

// KeyError is a typed key-construction failure.
type KeyError struct{ detail string }

func newKeyError(detail string) error { return &KeyError{detail: detail} }

func (e *KeyError) Error() string { return "catalog_key_unscoped: " + e.detail }
func (e *KeyError) Is(target error) bool {
	_, ok := target.(*KeyError)
	return ok
}

// CauseCode and CauseDetail let a log line name a key refusal by its code and
// detail (httpjson.Coded, N-67). KeyError is declared here, in adapters/outbound,
// where no inbound adapter's typedCause can name it. The code is the one Error()
// leads with, and the detail is written at each construction site from constants.
func (e *KeyError) CauseCode() string   { return "catalog_key_unscoped" }
func (e *KeyError) CauseDetail() string { return e.detail }

// itemRef is where an index entry points: one base-table item.
type itemRef struct{ pk, sk string }

// table is the in-memory model of the one table of the context: partitions of
// items in sort-key order, the tenant-leading import listing index (GSI1),
// the clause 9 inventory index and the worker-only pending outbox index. An
// index entry exists exactly when the item carries the attributes of that
// index, as in DynamoDB.
type table struct {
	partitions map[string]map[string]Item
	list       map[string]map[string]itemRef
	inventory  map[string]map[string]itemRef
	pending    map[string]map[string]itemRef
}

func newTable() table {
	return table{
		partitions: map[string]map[string]Item{},
		list:       map[string]map[string]itemRef{},
		inventory:  map[string]map[string]itemRef{},
		pending:    map[string]map[string]itemRef{},
	}
}

func (t table) get(pk, sk string) (Item, bool) {
	it, ok := t.partitions[pk][sk]
	return it, ok
}

// query returns one partition in sort-key order.
func (t table) query(pk string) []Item {
	partition := t.partitions[pk]
	out := make([]Item, 0, len(partition))
	for _, it := range partition {
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SK < out[j].SK })
	return out
}

// aggregate returns the items of one partition that make up its aggregate,
// in sort-key order: everything but the outbox rows, which record what the
// aggregate said rather than what it is. A table adapter reads the same set
// with key conditions on the sort key; a reload never reads an outbox row.
func (t table) aggregate(pk string) []Item {
	all := t.query(pk)
	out := all[:0]
	for _, it := range all {
		if it.Outbox == nil {
			out = append(out, it)
		}
	}
	return out
}

// indexed returns one index partition as (index sort key, item) pairs in
// index sort-key order.
func (t table) indexed(index map[string]map[string]itemRef, pk string) ([]string, []Item) {
	entries := index[pk]
	keys := make([]string, 0, len(entries))
	for key := range entries {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	items := make([]Item, 0, len(keys))
	for _, key := range keys {
		ref := entries[key]
		it, _ := t.get(ref.pk, ref.sk)
		items = append(items, it)
	}
	return keys, items
}

func (t table) put(it Item) {
	if old, ok := t.get(it.PK, it.SK); ok {
		unindex(t.list, old.GSI1PK, old.GSI1SK)
		unindex(t.inventory, old.InvPK, old.InvSK)
		unindex(t.pending, old.OpsPK, old.OpsSK)
	}
	if t.partitions[it.PK] == nil {
		t.partitions[it.PK] = map[string]Item{}
	}
	t.partitions[it.PK][it.SK] = it
	index(t.list, it.GSI1PK, it.GSI1SK, it)
	index(t.inventory, it.InvPK, it.InvSK, it)
	index(t.pending, it.OpsPK, it.OpsSK, it)
}

func index(idx map[string]map[string]itemRef, pk, sk string, it Item) {
	if pk == "" {
		return
	}
	if idx[pk] == nil {
		idx[pk] = map[string]itemRef{}
	}
	idx[pk][sk] = itemRef{pk: it.PK, sk: it.SK}
}

func unindex(idx map[string]map[string]itemRef, pk, sk string) {
	if pk == "" {
		return
	}
	delete(idx[pk], sk)
	if len(idx[pk]) == 0 {
		delete(idx, pk)
	}
}

// Store is an in-memory implementation of every Product catalog port.
//
// It is composed with the cell it commits in, which every rendered message
// names as its producer and which keys the pending outbox index. The cell
// comes from the composition root, never from a request.
//
// Every item a read returns is recorded (Reads), base table and index alike,
// so a test can prove which items a use case or a relay touched.
type Store struct {
	cell keygrammar.CellId

	mu    sync.Mutex
	table table

	readsMu sync.Mutex
	reads   []ItemRead
}

// NewStore returns an empty store for one cell. It refuses the zero cell: a
// fact the store renders names the cell that committed it, and the store
// cannot infer one.
func NewStore(cell keygrammar.CellId) (*Store, error) {
	if cell.IsZero() {
		return nil, newKeyError("the catalog store names the cell it commits in; the composition root supplies it")
	}
	return &Store{cell: cell, table: newTable()}, nil
}

// Cell is the cell the store commits in.
func (s *Store) Cell() keygrammar.CellId { return s.cell }

// ItemRead is one item a read returned: from the base table, or from an index
// when Index is set (the listing and inventory indexes, whose keys lead with
// TENANT, or the pending outbox index, whose keys lead with CELL).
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

// Reads returns every item returned by a read since the store was made or
// ResetReads was called, in order.
func (s *Store) Reads() []ItemRead {
	s.readsMu.Lock()
	defer s.readsMu.Unlock()
	return append([]ItemRead(nil), s.reads...)
}

// ResetReads forgets the recorded reads.
func (s *Store) ResetReads() {
	s.readsMu.Lock()
	defer s.readsMu.Unlock()
	s.reads = nil
}

func (s *Store) recordRead(index bool, pk, sortKey string) {
	s.readsMu.Lock()
	defer s.readsMu.Unlock()
	s.reads = append(s.reads, ItemRead{Index: index, PK: pk, SK: sortKey})
}

func (s *Store) recordItems(items []Item) {
	for _, it := range items {
		s.recordRead(false, it.PK, it.SK)
	}
}

// One store holds the items; three thin adapters satisfy the three ports. They
// are separate types because each port declares its own Load, and a single type
// cannot answer all three.
type (
	// Imports satisfies ImportRepository.
	Imports struct{ store *Store }
	// Catalogs satisfies CatalogRepository.
	Catalogs struct{ store *Store }
	// Products satisfies ProductReader.
	Products struct{ store *Store }
)

var (
	_ application.ImportRepository  = Imports{}
	_ application.CatalogRepository = Catalogs{}
	_ application.ProductReader     = Products{}
)

// Imports returns the import port backed by this store.
func (s *Store) Imports() Imports { return Imports{store: s} }

// Catalogs returns the catalogue port backed by this store.
func (s *Store) Catalogs() Catalogs { return Catalogs{store: s} }

// Products returns the product read port backed by this store.
func (s *Store) Products() Products { return Products{store: s} }

// InventoryEntry is one entry of the clause 9 inventory index: the inventory
// key pair an item carries, and the base-table key it points at.
type InventoryEntry struct {
	InventoryPK string
	InventorySK string
	PK          string
	SK          string
}

// Inventory enumerates every item one tenant owns in this context, through
// every fixed bucket of the scheme of the table, in inventory order. It is
// what restore, export and offboarding read (ADR-0003 clauses 9 and 11.7),
// and it needs no knowledge of the partition shapes in keys.go. Outbox rows
// are in it: they are tenant-owned base items like META and its children
// (DKP-12).
func (s *Store) Inventory(ctx context.Context, scope sk.DataScope) ([]InventoryEntry, error) {
	buckets, err := bucketScheme.Buckets()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]InventoryEntry, 0)
	for _, bucket := range buckets {
		pk, err := keygrammar.InventoryPartition(scope, bucket)
		if err != nil {
			return nil, err
		}
		keys, items := s.table.indexed(s.table.inventory, pk.String())
		for i, it := range items {
			s.recordRead(true, pk.String(), keys[i])
			out = append(out, InventoryEntry{InventoryPK: pk.String(), InventorySK: keys[i], PK: it.PK, SK: it.SK})
		}
	}
	return out, nil
}

func notFound(what string) error {
	return &application.Error{Code: application.CodeNotFound, Detail: "no " + what + " in this scope"}
}

func conflict(what string) error {
	return &application.Error{Code: application.CodeVersionConflict, Detail: "the stored " + what + " moved on since it was read"}
}

func alreadyExists(detail string) error {
	return &application.Error{Code: application.CodeAlreadyExists, Detail: detail}
}

func tenantOf(scope sk.DataScope) (string, error) {
	id, ok := scope.TenantId()
	if !ok {
		return "", ErrUnscoped
	}
	return id.String(), nil
}

// --- the relay -----------------------------------------------------------------

// PendingOutbox reads one page of the worker-only pending outbox index: the
// cell of this store, one time bucket, one fixed shard, in due order. It is
// what the relay reads, never a tenant-facing adapter, and it is not an
// application port.
//
// Every entry carries its tenant, and entries of every tenant placed in the
// cell share the partition: the index is routing. The page returns routing
// only, never a message; the relay reloads each row under the tenant the entry
// names (LoadPending) and sends nothing a reload does not confirm. The cursor
// is the sort key of the last entry returned; the next page starts strictly
// after it.
func (s *Store) PendingOutbox(_ context.Context, req PendingPageRequest) (PendingPage, error) {
	pk, err := PendingOutboxPartitionKey(s.cell, req.Bucket, req.Shard)
	if err != nil {
		return PendingPage{}, err
	}
	if req.After != "" {
		if _, err := keygrammar.ParseCellOutboxSortKey(req.After); err != nil {
			return PendingPage{}, &application.Error{Code: application.CodeInvalidCommand, Detail: "the page cursor is not one this index issued"}
		}
	}
	limit := pendingLimit(req.Limit)

	s.mu.Lock()
	keys, items := s.table.indexed(s.table.pending, pk.String())
	s.mu.Unlock()

	page := PendingPage{}
	last := ""
	for i, key := range keys {
		if key <= req.After {
			continue
		}
		if len(page.Facts) == limit {
			// The cursor is the last key included; the next page asks for
			// keys strictly after it.
			page.NextCursor = last
			break
		}
		entry, ok := ProjectPendingIndex(items[i])
		if !ok {
			return PendingPage{}, newKeyError("the pending index points at an item that is not a pending outbox row")
		}
		s.recordRead(true, entry.OpsPK, entry.OpsSK)
		fact, err := toPendingFact(entry)
		if err != nil {
			return PendingPage{}, err
		}
		page.Facts = append(page.Facts, fact)
		last = key
	}
	return page, nil
}

// LoadPending strongly reads one outbox row under the scope a pending entry
// named and returns its message, exactly as the commit rendered it. It is the
// scope revalidation of the relay: a row another tenant owns is not found
// here, a row whose stored identity or message disagrees with its key is
// refused, and a row that is no longer pending is ErrNotPending, so a relay
// that lost a race sends nothing.
func (s *Store) LoadPending(_ context.Context, scope sk.DataScope, key OutboxKey) (OutboxMessage, error) {
	keys, err := key.keys(scope)
	if err != nil {
		return OutboxMessage{}, err
	}
	s.mu.Lock()
	it, ok := s.table.get(keys.PK, keys.SK)
	s.mu.Unlock()
	if !ok {
		return OutboxMessage{}, notFound("outbox row with that key")
	}
	s.recordRead(false, it.PK, it.SK)
	return checkPendingRow(scope, key, it)
}

// MarkDispatched removes the pending attributes of one row, conditional on
// the row still being pending: the model of an UpdateItem that REMOVEs opspk,
// opssk and nextAttemptAt under attribute_exists(opspk). A row that is not
// pending is ErrNotPending: another relay dispatched it, or it never carried a
// message. That is a conflict to record, never a reason to send again.
//
// Delivery stays at least once. A relay that sent a message and then failed
// here will find the row again and send it again; the inbox claim of the
// consumer is what makes that harmless.
func (s *Store) MarkDispatched(_ context.Context, scope sk.DataScope, key OutboxKey) error {
	keys, err := key.keys(scope)
	if err != nil {
		return err
	}
	tenant, err := tenantOf(scope)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	it, ok := s.table.get(keys.PK, keys.SK)
	if !ok || it.Outbox == nil {
		return notFound("outbox row with that key")
	}
	if it.Outbox.TenantId != tenant {
		return newKeyError("a stored outbox row names a different tenant than the scope it was marked under")
	}
	if !it.Pending() {
		return ErrNotPending
	}
	rec := *it.Outbox
	rec.NextAttemptAt = nil
	it.Outbox = &rec
	it.OpsPK, it.OpsSK = "", ""
	s.table.put(it)
	return nil
}

// ImportOutbox reads the outbox rows of one import in one scope, in version
// and ordinal order: a Query of the import partition for the outbox sort-key
// prefix. It is not a port; it lets a test or an operator read what a commit
// recorded, and an import of another tenant with the same id is not in it.
func (s *Store) ImportOutbox(_ context.Context, scope sk.DataScope, id domain.ImportId) ([]Item, error) {
	pk, err := ImportPartitionKey(scope, id)
	if err != nil {
		return nil, err
	}
	return s.outboxIn(pk.String()), nil
}

// CatalogOutbox reads the outbox rows of the catalogue of the scope, in
// version and ordinal order.
func (s *Store) CatalogOutbox(_ context.Context, scope sk.DataScope) ([]Item, error) {
	pk, err := CatalogPartitionKey(scope)
	if err != nil {
		return nil, err
	}
	return s.outboxIn(pk.String()), nil
}

func (s *Store) outboxIn(pk string) []Item {
	s.mu.Lock()
	all := s.table.query(pk)
	s.mu.Unlock()
	out := make([]Item, 0, len(all))
	for _, it := range all {
		if it.Outbox != nil {
			s.recordRead(false, it.PK, it.SK)
			out = append(out, it)
		}
	}
	return out
}

// Rows returns every stored base-table row key, "PK | SK". It exists for tests
// that assert what the key layout actually is.
func (s *Store) Rows() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0)
	for _, partition := range s.table.partitions {
		for _, it := range partition {
			out = append(out, it.PK+" | "+it.SK)
		}
	}
	sort.Strings(out)
	return out
}

// PendingIndexRows returns every pending outbox index entry key,
// "OPSPK | OPSSK".
func (s *Store) PendingIndexRows() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0)
	for pk, entries := range s.table.pending {
		for sortKey := range entries {
			out = append(out, pk+" | "+sortKey)
		}
	}
	sort.Strings(out)
	return out
}
