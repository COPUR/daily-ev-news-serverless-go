// Package outbound implements the Product catalog ports: key construction,
// records, the source-digest uniqueness claim, the listing and inventory
// indexes, and the transactional outbox.
//
// The key layout is in keys.go. The store below is in memory, and it models
// the three DynamoDB behaviours the layout depends on: a partition is queried
// in sort-key order, an index holds only the items that carry its attributes,
// and a write that fails a condition leaves nothing behind.
package outbound

import (
	"context"
	"sort"
	"sync"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

const schemaVersion = 1

// ErrUnscoped is returned by every legacy key builder handed a scope nobody
// set. The keygrammar builders return keygrammar.ErrScopeMissing instead.
var ErrUnscoped = &KeyError{detail: "no usable data scope was supplied to a key builder"}

// KeyError is a typed key-construction failure.
type KeyError struct{ detail string }

func newKeyError(detail string) error { return &KeyError{detail: detail} }

func (e *KeyError) Error() string { return "catalog_key_unscoped: " + e.detail }
func (e *KeyError) Is(target error) bool {
	_, ok := target.(*KeyError)
	return ok
}

func rowKey(pk, sk string) string { return pk + "\x00" + sk }

// itemRef is where an index entry points: one base-table item.
type itemRef struct{ pk, sk string }

// table is the in-memory model of the context's one table: partitions of
// items in sort-key order, the tenant-leading import listing index (GSI1) and
// the clause 9 inventory index. An index entry exists exactly when the item
// carries that index's attributes, as in DynamoDB.
type table struct {
	partitions map[string]map[string]Item
	list       map[string]map[string]itemRef
	inventory  map[string]map[string]itemRef
}

func newTable() table {
	return table{
		partitions: map[string]map[string]Item{},
		list:       map[string]map[string]itemRef{},
		inventory:  map[string]map[string]itemRef{},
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
	}
	if t.partitions[it.PK] == nil {
		t.partitions[it.PK] = map[string]Item{}
	}
	t.partitions[it.PK][it.SK] = it
	index(t.list, it.GSI1PK, it.GSI1SK, it)
	index(t.inventory, it.InvPK, it.InvSK, it)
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
type Store struct {
	mu       sync.Mutex
	table    table
	outbox   map[string]outboxRow
	sequence uint64
}

// NewStore returns an empty store.
func NewStore() *Store { return &Store{table: newTable(), outbox: map[string]outboxRow{}} }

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
// every fixed bucket of the table's scheme, in inventory order. It is what
// restore, export and offboarding read (ADR-0003 clauses 9 and 11.7), and it
// needs no knowledge of the partition shapes in keys.go.
//
// The legacy outbox rows are not in it: they predate the grammar, and DKP-12
// moves them into the aggregate partition, where they gain the attribute.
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

func tenantOf(scope sk.DataScope) (string, error) {
	id, ok := scope.TenantId()
	if !ok {
		return "", ErrUnscoped
	}
	return id.String(), nil
}
