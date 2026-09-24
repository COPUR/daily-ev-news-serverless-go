package outbound

import (
	"context"
	"sort"
	"sync"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The in-memory store exists so the use cases and their isolation can be
// proven on a developer machine with no cloud credential. It stores records
// under the real keys rather than aggregates in a map, and it models the
// DynamoDB semantics the key design depends on, so the layout is exercised by
// every test that touches it:
//
//   - a base table addressed by exact (PK, SK), read with GetItem;
//   - two indexes read with Query: the overloaded tenant-leading listing index
//     (GSI1) and the clause 9 inventory index;
//   - TransactWriteItems: every condition is checked before any write is
//     applied, one transaction never touches an item twice, and it never
//     mixes two scopes (ADR-0003 clause 7);
//   - an opt-in access log, so a test can prove which operations a use case
//     needed (for example that Offer finds an article by exact key, not by a
//     Query). It is off unless StartAccessLog is called, so a composition
//     root that holds a store for a process's lifetime accumulates nothing.
//
// It proves nothing about DynamoDB's own limits (item size, transaction
// action count, throughput); WP-2.1 repeats these fixtures against the
// service.

// item is one base-table item.
type item struct {
	pk, sk string
	// scope is the scope the item's key was built for. A transaction refuses
	// to write two.
	scope sk.DataScope
	// invPK and invSK are the clause 9 inventory attributes. Every
	// tenant-owned item carries them from its first write, except the legacy
	// outbox rows (outbox.go, until DKP-14).
	invPK, invSK string
	// idxPK and idxSK are the listing-index attributes, empty for an item in
	// no listing.
	idxPK, idxSK string

	run         *runRecord
	cluster     *clusterRecord
	reservation *reservationRecord
	proposal    *proposalRecord
	pointer     *pointerRecord
	candidate   *domain.Candidate
	outbox      *OutboxRecord
}

func itemKey(pk, sortKey string) string { return pk + "\x00" + sortKey }

// newItem builds a tenant-owned base item under its keys, with the inventory
// attributes derived from those keys by the key grammar.
func newItem(scope sk.DataScope, pk keygrammar.PartitionKey, sortKey keygrammar.SortKey) (item, error) {
	invPK, invSK, err := keygrammar.InventoryEntry(scope, bucketScheme, pk, sortKey)
	if err != nil {
		return item{}, keyError("inventory", err)
	}
	return item{pk: pk.String(), sk: sortKey.String(), scope: scope, invPK: invPK.String(), invSK: invSK.String()}, nil
}

// listedAs files the item under one named listing of the listing index.
func (it item) listedAs(query keygrammar.Query, pk keygrammar.PartitionKey, idxSK keygrammar.SortKey) (item, error) {
	idxPK, err := listingPartition(it.scope, query, pk)
	if err != nil {
		return item{}, err
	}
	it.idxPK, it.idxSK = idxPK.String(), idxSK.String()
	return it, nil
}

// The operations the access log records, and the indexes a Query names.
const (
	OperationGetItem  = "GetItem"
	OperationQuery    = "Query"
	OperationTransact = "TransactWriteItems"

	// IndexListing is the overloaded tenant-leading listing index (GSI1).
	IndexListing = "GSI1"
	// IndexInventory is the clause 9 inventory index.
	IndexInventory = "INVENTORY"
)

// Access is one storage operation the store served. A GetItem names the key
// it read; a Query the index and partition it read; a transaction how many
// items it wrote.
type Access struct {
	Operation    string
	Index        string
	PartitionKey string
	SortKey      string
	Writes       int
}

// Store is an in-memory implementation of every Duplicate resolution port.
type Store struct {
	mu       sync.Mutex
	items    map[string]item
	sequence uint64
	logging  bool
	accesses []Access
}

// NewStore returns an empty store.
func NewStore() *Store { return &Store{items: map[string]item{}} }

// StartAccessLog clears the access log and records every operation from now
// on.
func (s *Store) StartAccessLog() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logging = true
	s.accesses = nil
}

// Accesses returns every operation recorded since StartAccessLog, oldest
// first, or nothing if the log was never started.
func (s *Store) Accesses() []Access {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Access(nil), s.accesses...)
}

// record appends one operation to the access log if it was started. The
// caller holds the lock.
func (s *Store) record(access Access) {
	if s.logging {
		s.accesses = append(s.accesses, access)
	}
}

// get is GetItem: one item by its exact key. The caller holds the lock.
func (s *Store) get(pk, sortKey string) (item, bool) {
	s.record(Access{Operation: OperationGetItem, PartitionKey: pk, SortKey: sortKey})
	found, ok := s.items[itemKey(pk, sortKey)]
	return found, ok
}

// queryBase is a Query of one base-table partition, in sort-key order. Only
// the legacy outbox needs it. The caller holds the lock.
func (s *Store) queryBase(pk string) []item {
	s.record(Access{Operation: OperationQuery, PartitionKey: pk})
	out := make([]item, 0)
	for _, it := range s.items {
		if it.pk == pk {
			out = append(out, it)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].sk < out[j].sk })
	return out
}

// queryIndex is a Query of every given partition of one index, each read
// after the exclusive start sort key, merged in index sort-key order. A
// listing with more than one bucket is read this way, so its order is the
// same whatever the bucket count. The caller holds the lock.
func (s *Store) queryIndex(index string, partitions []string, after string) []item {
	out := make([]item, 0)
	for _, partition := range partitions {
		s.record(Access{Operation: OperationQuery, Index: index, PartitionKey: partition})
		for _, it := range s.items {
			pk, sortKey := indexKeys(index, it)
			if pk == partition && sortKey > after {
				out = append(out, it)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		_, a := indexKeys(index, out[i])
		_, b := indexKeys(index, out[j])
		return a < b
	})
	return out
}

func indexKeys(index string, it item) (string, string) {
	if index == IndexInventory {
		return it.invPK, it.invSK
	}
	return it.idxPK, it.idxSK
}

// write is one action of a transaction: a put, or a delete when put is nil,
// with the condition it is written under.
type write struct {
	pk, sk string
	scope  sk.DataScope
	put    *item
	check  func(existing item, found bool) error
}

func put(it item, check func(existing item, found bool) error) write {
	stored := it
	return write{pk: it.pk, sk: it.sk, scope: it.scope, put: &stored, check: check}
}

func remove(it item, check func(existing item, found bool) error) write {
	return write{pk: it.pk, sk: it.sk, scope: it.scope, check: check}
}

// mustNotExist is attribute_not_exists(PK).
func mustNotExist(what string) func(item, bool) error {
	return func(_ item, found bool) error {
		if found {
			return &application.Error{Code: application.CodeAlreadyExists, Detail: "a " + what + " with that id already exists in this scope"}
		}
		return nil
	}
}

// transact is TransactWriteItems. It refuses a transaction that mixes
// scopes or touches one item twice, checks every condition, and only then
// applies every write, so a refused transaction changes nothing. The caller
// holds the lock.
func (s *Store) transact(scope sk.DataScope, writes []write) error {
	seen := make(map[string]struct{}, len(writes))
	for _, w := range writes {
		if !w.scope.Equal(scope) {
			return refuseKey("one transaction writes one scope; an item of another scope was staged")
		}
		key := itemKey(w.pk, w.sk)
		if _, twice := seen[key]; twice {
			return refuseKey("one transaction touches one item once")
		}
		seen[key] = struct{}{}
	}
	for _, w := range writes {
		existing, found := s.items[itemKey(w.pk, w.sk)]
		if w.check != nil {
			if err := w.check(existing, found); err != nil {
				return err
			}
		}
	}
	for _, w := range writes {
		key := itemKey(w.pk, w.sk)
		if w.put == nil {
			delete(s.items, key)
			continue
		}
		s.items[key] = *w.put
		if w.put.outbox != nil && w.put.outbox.Sequence > s.sequence {
			s.sequence = w.put.outbox.Sequence
		}
	}
	s.record(Access{Operation: OperationTransact, Writes: len(writes)})
	return nil
}

// InventoryItem is one entry of the clause 9 inventory index: the index key
// and the base-table key of the item it lists.
type InventoryItem struct {
	InventoryPartition string
	InventorySortKey   string
	PartitionKey       string
	SortKey            string
}

// Inventory enumerates one tenant's items through every bucket of the
// inventory index (ADR-0003 clause 9), in inventory sort-key order. It is
// what a tenant-selective restore, export or offboarding reads, without
// knowing this context's partition shapes. The platform scope and an unset
// scope have no inventory and are refused.
func (s *Store) Inventory(ctx context.Context, scope sk.DataScope) ([]InventoryItem, error) {
	partitions, err := inventoryPartitions(scope)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	found := s.queryIndex(IndexInventory, partitions, "")
	out := make([]InventoryItem, 0, len(found))
	for _, it := range found {
		out = append(out, InventoryItem{
			InventoryPartition: it.invPK, InventorySortKey: it.invSK, PartitionKey: it.pk, SortKey: it.sk,
		})
	}
	return out, nil
}
