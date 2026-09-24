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
//   - three indexes read with Query: the overloaded tenant-leading listing
//     index (GSI1), the clause 9 inventory index, and the worker-only sparse
//     pending outbox index keyed by cell (outbox.go);
//   - TransactWriteItems: every condition, a ConditionCheck action included,
//     is checked before any write is applied, one transaction never touches
//     an item twice, and it never mixes two scopes (ADR-0003 clause 7);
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
	// tenant-owned item carries them from its first write: outbox rows and
	// inbox claims included (DKP-14).
	invPK, invSK string
	// idxPK and idxSK are the listing-index attributes, empty for an item in
	// no listing.
	idxPK, idxSK string
	// opsPK and opsSK are the sparse pending outbox index attributes, set
	// only on an outbox row with a message from commit until dispatch.
	opsPK, opsSK string

	run         *runRecord
	cluster     *clusterRecord
	reservation *reservationRecord
	proposal    *proposalRecord
	pointer     *pointerRecord
	candidate   *domain.Candidate
	outbox      *OutboxRecord
	claim       *InboxClaimRecord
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
	OperationUpdate   = "UpdateItem"

	// IndexListing is the overloaded tenant-leading listing index (GSI1).
	IndexListing = "GSI1"
	// IndexInventory is the clause 9 inventory index.
	IndexInventory = "INVENTORY"
	// IndexPending is the worker-only sparse pending outbox index, keyed by
	// cell rather than by tenant (ADR-0004 clause 5).
	IndexPending = "PENDING_OUTBOX"
)

// Access is one storage operation the store served. A GetItem or an
// UpdateItem names the key it addressed; a Query the index and partition it
// read; a transaction how many actions it held, a ConditionCheck included.
type Access struct {
	Operation    string
	Index        string
	PartitionKey string
	SortKey      string
	Writes       int
}

// Store is an in-memory implementation of every Duplicate resolution port.
//
// It is composed with the cell it commits in, which every rendered message
// names as its producer and which keys the pending outbox index. The cell
// comes from the composition root, never from a request.
type Store struct {
	cell     keygrammar.CellId
	mu       sync.Mutex
	items    map[string]item
	logging  bool
	accesses []Access
}

// NewStore returns an empty store for one cell. It refuses the zero cell: a
// fact the store renders names the cell that committed it, and this store
// cannot infer one.
func NewStore(cell keygrammar.CellId) (*Store, error) {
	if cell.IsZero() {
		return nil, refuseKey("the dedup store names the cell it commits in; the composition root supplies it")
	}
	return &Store{cell: cell, items: map[string]item{}}, nil
}

// Cell is the cell the store commits in.
func (s *Store) Cell() keygrammar.CellId { return s.cell }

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
// OutboxOf needs it. The caller holds the lock.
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
	switch index {
	case IndexInventory:
		return it.invPK, it.invSK
	case IndexPending:
		return it.opsPK, it.opsSK
	default:
		return it.idxPK, it.idxSK
	}
}

// write is one action of a transaction: a put, a delete when put is nil, or
// a ConditionCheck that writes nothing, with the condition it is checked
// under.
type write struct {
	pk, sk        string
	scope         sk.DataScope
	put           *item
	conditionOnly bool
	check         func(existing item, found bool) error
}

func put(it item, check func(existing item, found bool) error) write {
	stored := it
	return write{pk: it.pk, sk: it.sk, scope: it.scope, put: &stored, check: check}
}

func remove(it item, check func(existing item, found bool) error) write {
	return write{pk: it.pk, sk: it.sk, scope: it.scope, check: check}
}

// conditionCheck is a ConditionCheck action: the item is not written, but
// the transaction lands only if its condition holds.
func conditionCheck(it item, check func(existing item, found bool) error) write {
	return write{pk: it.pk, sk: it.sk, scope: it.scope, conditionOnly: true, check: check}
}

// precheck evaluates one action condition against the stored item without
// writing and without recording a read. It lets a commit report the
// condition a caller cares about first (a stale version) before it renders
// anything else; the transaction checks it again. The caller holds the lock.
func (s *Store) precheck(w write) error {
	if w.check == nil {
		return nil
	}
	existing, found := s.items[itemKey(w.pk, w.sk)]
	return w.check(existing, found)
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
		switch {
		case w.conditionOnly:
		case w.put == nil:
			delete(s.items, key)
		default:
			s.items[key] = *w.put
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
