package outbound

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"

	kg "github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/memtable"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
)

// What the namespaces share: the vocabulary of a read, the access log a test
// reads to prove which partitions an operation touched, the paging
// arithmetic and the one way a staged item is written. Nothing here renders
// or accepts a key of any namespace; each namespace's key type, its table and
// its writer live in its own file, orch.go, auth.go and ledger.go.
//
// Each namespace is its own memtable.Table (data key design slice DKP-20).
// DATA-11's ORCH and AUTH namespaces are one table in the proposed
// deployment, kept apart by dynamodb:LeadingKeys; the harness keeps them
// physically apart instead, so the orchestration path holds no reference
// from which an AUTH item can be reached (TestTenantIsolationOrchPathHoldsNoAuthPath).
// DATA-16 is its own table in the deployment as well as here. memtable
// enforces what each table's items may be: the item and transaction budgets
// of ADR-0003 clause 7, scope-owned keys, sparse INCLUDE indexes and bounded
// pages with no scan.

// errKeyNotBuilt refuses a zero key. A key that was never rendered must not
// address the empty partition.
var errKeyNotBuilt = errors.New("tenantmanagement/outbound: a key was never built")

// errStoredRecord refuses an item whose bytes do not decode into the record
// its key promises. Only a write that bypassed this package's writers can
// have produced one.
var errStoredRecord = errors.New("tenantmanagement/outbound: a stored item does not hold the record its key promises")

// accessOp is one kind of table access. There is no scan: a listing is a
// query on one named partition or index partition.
type accessOp string

const (
	opPut   accessOp = "put"
	opGet   accessOp = "get"
	opQuery accessOp = "query"
)

// keySpace names what an access addressed: a base-table namespace or an
// index.
type keySpace string

const (
	spaceOrch            keySpace = "orch"
	spaceAuth            keySpace = "auth"
	spaceMembershipIndex keySpace = "membership-index"
)

// access is one recorded table access: what it did, in which space, and the
// rendered partition key it addressed.
type access struct {
	op        accessOp
	space     keySpace
	partition string
}

// accessLog records every access while enabled. It is off by default, so the
// developer-harness store does not grow without bound; a test switches it on
// to prove which partitions an operation read or wrote, which the table
// itself cannot tell it.
type accessLog struct {
	mu      sync.Mutex
	enabled bool
	entries []access
}

func (l *accessLog) record(op accessOp, space keySpace, partition string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.enabled {
		l.entries = append(l.entries, access{op: op, space: space, partition: partition})
	}
}

// staged is one item rendered, record encoded by the table and every index
// key attached, and not yet written: the unit a namespace hands to commit.
// Rendering everything before writing anything is what lets a transaction
// that spans namespaces refuse without leaving a half.
type staged struct {
	table *memtable.Table
	scope sk.DataScope
	space keySpace
	put   memtable.Put
	// undo restores what the put replaced, if a later write of the same
	// transaction fails: the previous item, or its absence.
	undo func() error
}

// commit writes staged items in order, one memtable transaction per item, and
// undoes every earlier one if a later one fails, so a transaction spanning
// namespaces, tables or scopes is all-or-nothing to every reader. Readers
// cannot see the window in between: every read and every write of the store
// holds its lock (memory.go), and so does the caller of commit.
//
// This is the harness's model of one TransactWriteItems across DATA-11 and
// DATA-16. memtable refuses a transaction that spans two scopes (ADR-0003
// clause 7), which TENANT_BOOTSTRAP_TRANSITION does by design; the WP-2.1
// DynamoDB adapter writes it as one request, and this is the only place the
// harness composes one from several.
func commit(log *accessLog, items ...staged) error {
	for i, item := range items {
		if err := item.table.Transact(item.scope, []memtable.Put{item.put}, nil); err != nil {
			for j := i - 1; j >= 0; j-- {
				if undoErr := items[j].undo(); undoErr != nil {
					return errors.Join(err, undoErr)
				}
			}
			return err
		}
	}
	for _, item := range items {
		log.record(opPut, item.space, item.put.Item.PK)
	}
	return nil
}

// stage renders one put and captures what it will replace, so commit can put
// that back. The caller holds the store's lock, so nothing changes the key
// between the capture and the write.
//
// The previous item is restored with the index keys of the put that replaced
// it. That is exact here: every index key an item of this context carries is
// rendered from its base key alone (the inventory pair from the key itself,
// the membership listing entry from the subject digest the key holds), so an
// item and the one it replaces carry the same ones.
func stage(table *memtable.Table, space keySpace, scope sk.DataScope, put memtable.Put) (staged, error) {
	pk, sortKey := put.Item.PK, put.Item.SK
	previous, existed, err := table.Get(scope, pk, sortKey)
	if err != nil {
		return staged{}, err
	}
	undo := func() error {
		if !existed {
			return table.Transact(scope, nil, []memtable.Delete{{PK: pk, SK: sortKey, Condition: memtable.Condition{IfPresent: true}}})
		}
		restored := memtable.Item{PK: pk, SK: sortKey, Indexes: put.Item.Indexes, Record: json.RawMessage(previous.Record)}
		return table.Transact(scope, []memtable.Put{{Item: restored}}, nil)
	}
	return staged{table: table, scope: scope, space: space, put: put, undo: undo}, nil
}

// getInto reads one item and decodes it, logging the read. A present item
// that does not decode is a storage defect.
func getInto(table *memtable.Table, log *accessLog, space keySpace, scope sk.DataScope, pk, sortKey string, dst any) (bool, error) {
	log.record(opGet, space, pk)
	found, err := table.GetInto(scope, pk, sortKey, dst)
	if errors.Is(err, memtable.ErrRecordInvalid) {
		return found, errStoredRecord
	}
	return found, err
}

// row is one item read back from a partition or an index, in sort-key order:
// the sort key it is ordered by (the index sort key for an index read), and
// its record or projection.
type row struct {
	sortKey string
	record  []byte
}

// queryRows reads one partition of a table or of a scoped index in sort-key
// order, strictly after the sort key named, at most limit items. It is
// DynamoDB's Query with a key condition on the partition and SK > after;
// there is no scan. A limit above memtable's page bound is read as several
// bounded pages, each logged.
func queryRows(table *memtable.Table, log *accessLog, space keySpace, scope sk.DataScope, index, pk, after string, limit int) ([]row, error) {
	out := make([]row, 0)
	q := memtable.Query{Index: index, PK: pk, SKFrom: after}
	for len(out) < limit {
		q.Limit = min(limit-len(out)+1, memtable.MaxPageSize)
		log.record(opQuery, space, pk)
		page, err := table.Query(scope, q)
		if err != nil {
			return nil, err
		}
		for _, item := range page.Items {
			sortKey := item.SK
			if index != "" {
				sortKey = item.Index.SK
			}
			// SKFrom is inclusive; the item a cursor names was on the last
			// page, so it is skipped here rather than read twice.
			if after != "" && sortKey == after {
				continue
			}
			if len(out) < limit {
				out = append(out, row{sortKey: sortKey, record: item.Record})
			}
		}
		if page.Next == "" {
			break
		}
		q.After = page.Next
	}
	return out, nil
}

// firstRows merges rows read from several buckets into sort-key order and
// keeps the first limit, reporting whether any were left over.
func firstRows(rows []row, limit int) ([]row, bool) {
	sort.Slice(rows, func(i, j int) bool { return rows[i].sortKey < rows[j].sortKey })
	if limit > 0 && len(rows) > limit {
		return rows[:limit], true
	}
	return rows, false
}

// cursorSortKey turns a caller's cursor back into the sort key to read
// after. An empty cursor reads from the start; a cursor that cannot be an
// identifier segment was not issued here and is malformed. The cursor a
// caller holds is an identity, a tenant or a subject, never a key: a key
// would tell a caller how this store files things.
func cursorSortKey(label kg.Label, cursor string) (string, error) {
	if cursor == "" {
		return "", nil
	}
	id, err := kg.ParseId(cursor)
	if err != nil {
		return "", application.ErrMalformedRequest
	}
	key, err := kg.SortKeyOf(kg.IdPart(label, id))
	if err != nil {
		return "", application.ErrMalformedRequest
	}
	return key.String(), nil
}
