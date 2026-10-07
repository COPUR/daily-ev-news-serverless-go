package memtable

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Codes owned by this package. Stable, never reworded; a detail never repeats a
// key or a record, because either can hold caller-supplied identifiers.
const (
	CodeConditionFailed  sk.Code = "store_condition_failed"
	CodeItemTooLarge     sk.Code = "store_item_too_large"
	CodeTransactionLarge sk.Code = "store_transaction_too_large"
	CodeKeyInvalid       sk.Code = "store_key_invalid"
	CodeIndexUnknown     sk.Code = "store_index_unknown"
	CodeRecordInvalid    sk.Code = "store_record_invalid"
	CodePageInvalid      sk.Code = "store_page_invalid"
)

// Sentinels for errors.Is. A key outside the caller's scope is
// sk.ErrScopeMismatch; an unset scope is sk.ErrScopeMissing.
var (
	ErrConditionFailed  = &sk.Error{Code: CodeConditionFailed}
	ErrItemTooLarge     = &sk.Error{Code: CodeItemTooLarge}
	ErrTransactionLarge = &sk.Error{Code: CodeTransactionLarge}
	ErrKeyInvalid       = &sk.Error{Code: CodeKeyInvalid}
	ErrIndexUnknown     = &sk.Error{Code: CodeIndexUnknown}
	ErrRecordInvalid    = &sk.Error{Code: CodeRecordInvalid}
	ErrPageInvalid      = &sk.Error{Code: CodePageInvalid}
)

func fail(code sk.Code, format string, args ...any) error {
	return &sk.Error{Code: code, Detail: fmt.Sprintf(format, args...)}
}

const (
	maxPartitionKeyBytes = 2048
	maxSortKeyBytes      = 1024
	// MaxPageSize bounds every query page (NFR-CAP-009).
	MaxPageSize = 100
	cursorSep   = "\x00"
)

// IndexSpec declares a secondary index. Projection lists the record's
// top-level attributes the index copies (INCLUDE); the keys are always
// returned. A worker-only index is the ADR-0003 clause 3 CELL# exception: its
// partition keys do not lead with a scope, it is read only through
// QueryWorkerIndex, and whatever it returns must be reloaded from the
// tenant-leading base item before any effect.
type IndexSpec struct {
	Name       string
	Projection []string
	WorkerOnly bool
}

// IndexKey is one item's key in one index. An item without a key for an index
// is absent from it (a sparse index).
type IndexKey struct{ PK, SK string }

// Item is one item to write: its base keys, its index keys and the record,
// which is encoded as JSON and must encode as an object.
type Item struct {
	PK, SK  string
	Indexes map[string]IndexKey
	Record  any
}

// Condition guards one write. The zero value always holds.
type Condition struct {
	// IfAbsent requires that no item exists at the key (attribute_not_exists).
	IfAbsent bool
	// IfPresent requires that an item exists at the key.
	IfPresent bool
	// VersionAttr, when set, requires that the stored item's top-level numeric
	// attribute of that name equals Version. It implies IfPresent.
	VersionAttr string
	Version     uint64
}

// Put writes an item under a condition.
type Put struct {
	Item      Item
	Condition Condition
}

// Delete removes an item under a condition.
type Delete struct {
	PK, SK    string
	Condition Condition
}

// Stored is one item as read back: its keys and its record bytes, or, from an
// index, the keys and the projected record. PK and SK are always the base
// item's. Index is the item's key in the index queried, as DynamoDB returns an
// index's key attributes with every item it projects; it is zero from Get and
// from a base-table query.
type Stored struct {
	PK, SK string
	Index  IndexKey
	Record []byte
}

// Query reads one partition in sort-key order. Index names an index, or is
// empty for the base table. SKPrefix, if set, keeps sort keys with that prefix
// (begins_with); SKFrom and SKTo, if set, bound it inclusively (between).
// After is the Next value of the previous page. Limit is 1..MaxPageSize.
type Query struct {
	Index    string
	PK       string
	SKPrefix string
	SKFrom   string
	SKTo     string
	After    string
	Limit    int
}

// Page is one bounded page. Next is empty on the last page, and otherwise is
// passed as the next Query's After. It is an internal continuation, not a
// caller-facing cursor: an inbound adapter signs and encodes whatever it hands
// out (NFR-CAP-009).
type Page struct {
	Items []Stored
	Next  string
}

type key struct{ pk, sk string }

type stored struct {
	record  []byte
	indexes map[string]IndexKey
}

// Table is one in-memory table. It is safe for concurrent use; a transaction
// is atomic with respect to every other operation on the same table.
type Table struct {
	mu      sync.RWMutex
	indexes map[string]IndexSpec
	items   map[key]stored
}

// New builds a table with its indexes declared up front, as a table
// definition would be.
func New(indexes ...IndexSpec) (*Table, error) {
	t := &Table{indexes: map[string]IndexSpec{}, items: map[key]stored{}}
	for _, ix := range indexes {
		if ix.Name == "" {
			return nil, fail(CodeIndexUnknown, "an index needs a name")
		}
		if _, dup := t.indexes[ix.Name]; dup {
			return nil, fail(CodeIndexUnknown, "an index name is declared twice")
		}
		t.indexes[ix.Name] = IndexSpec{Name: ix.Name, Projection: append([]string(nil), ix.Projection...), WorkerOnly: ix.WorkerOnly}
	}
	return t, nil
}

// scopePrefix is the prefix every key the scope owns begins with.
func scopePrefix(scope sk.DataScope) (string, error) {
	if err := scope.Validate(); err != nil {
		return "", &sk.Error{Code: sk.CodeScopeMissing, Detail: "the store needs a set scope"}
	}
	return scope.String() + "#", nil
}

func checkKey(pk, sk string) error {
	if pk == "" || len(pk) > maxPartitionKeyBytes || strings.Contains(pk, cursorSep) {
		return fail(CodeKeyInvalid, "a partition key is 1 to %d bytes with no NUL", maxPartitionKeyBytes)
	}
	if sk == "" || len(sk) > maxSortKeyBytes || strings.Contains(sk, cursorSep) {
		return fail(CodeKeyInvalid, "a sort key is 1 to %d bytes with no NUL", maxSortKeyBytes)
	}
	return nil
}

func owned(prefix, pk string) error {
	if !strings.HasPrefix(pk, prefix) {
		return &sk.Error{Code: sk.CodeScopeMismatch, Detail: "a key does not belong to the caller's scope"}
	}
	return nil
}

// Get reads one item by its exact key. The key must belong to the scope: a
// tenant cannot read another tenant's item even when it knows the key.
func (t *Table) Get(scope sk.DataScope, pk, sortKey string) (Stored, bool, error) {
	prefix, err := scopePrefix(scope)
	if err != nil {
		return Stored{}, false, err
	}
	if err := checkKey(pk, sortKey); err != nil {
		return Stored{}, false, err
	}
	if err := owned(prefix, pk); err != nil {
		return Stored{}, false, err
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	it, ok := t.items[key{pk, sortKey}]
	if !ok {
		return Stored{}, false, nil
	}
	return Stored{PK: pk, SK: sortKey, Record: bytes.Clone(it.record)}, true, nil
}

// GetInto reads one item and decodes its record into dst.
func (t *Table) GetInto(scope sk.DataScope, pk, sortKey string, dst any) (bool, error) {
	got, ok, err := t.Get(scope, pk, sortKey)
	if err != nil || !ok {
		return ok, err
	}
	if err := json.Unmarshal(got.Record, dst); err != nil {
		return true, fail(CodeRecordInvalid, "a stored record does not decode into the destination")
	}
	return true, nil
}

type prepared struct {
	put    bool
	k      key
	cond   Condition
	record []byte
	idx    map[string]IndexKey
	size   int
}

// Transact applies puts and deletes atomically in one scope: either every
// condition holds and every action is applied, or nothing is written. It
// refuses more than MaxTransactActions actions, an item over MaxItemBytes, a
// total over MaxTransactionBytes, two actions on one key, and any key — base or
// index — outside the scope, except the keys of a worker-only index.
func (t *Table) Transact(scope sk.DataScope, puts []Put, deletes []Delete) error {
	prefix, err := scopePrefix(scope)
	if err != nil {
		return err
	}
	n := len(puts) + len(deletes)
	if n == 0 || n > MaxTransactActions {
		return fail(CodeTransactionLarge, "a transaction holds 1 to %d actions", MaxTransactActions)
	}

	actions := make([]prepared, 0, n)
	seen := map[key]bool{}
	total := 0
	for _, p := range puts {
		a, err := t.preparePut(prefix, p)
		if err != nil {
			return err
		}
		total += a.size
		actions = append(actions, a)
	}
	for _, d := range deletes {
		if err := checkKey(d.PK, d.SK); err != nil {
			return err
		}
		if err := owned(prefix, d.PK); err != nil {
			return err
		}
		actions = append(actions, prepared{k: key{d.PK, d.SK}, cond: d.Condition})
	}
	for _, a := range actions {
		if seen[a.k] {
			return fail(CodeTransactionLarge, "a transaction touches one key twice")
		}
		seen[a.k] = true
	}
	if total > MaxTransactionBytes {
		return fail(CodeTransactionLarge, "a transaction is at most %d bytes", MaxTransactionBytes)
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	for _, a := range actions {
		if err := t.holds(a.k, a.cond); err != nil {
			return err
		}
	}
	for _, a := range actions {
		if a.put {
			t.items[a.k] = stored{record: a.record, indexes: a.idx}
		} else {
			delete(t.items, a.k)
		}
	}
	return nil
}

func (t *Table) preparePut(prefix string, p Put) (prepared, error) {
	it := p.Item
	if err := checkKey(it.PK, it.SK); err != nil {
		return prepared{}, err
	}
	if err := owned(prefix, it.PK); err != nil {
		return prepared{}, err
	}
	idx := make(map[string]IndexKey, len(it.Indexes))
	for name, k := range it.Indexes {
		spec, ok := t.indexes[name]
		if !ok {
			return prepared{}, fail(CodeIndexUnknown, "the item names an index the table does not declare")
		}
		if k.PK == "" && k.SK == "" {
			continue
		}
		if err := checkKey(k.PK, k.SK); err != nil {
			return prepared{}, err
		}
		if !spec.WorkerOnly {
			if err := owned(prefix, k.PK); err != nil {
				return prepared{}, err
			}
		}
		idx[name] = k
	}
	record, err := json.Marshal(it.Record)
	if err != nil || len(record) == 0 || record[0] != '{' {
		return prepared{}, fail(CodeRecordInvalid, "a record must encode as a JSON object")
	}
	size, err := EstimateItemSize(it.PK, it.SK, idx, record)
	if err != nil {
		return prepared{}, fail(CodeRecordInvalid, "a record must encode as a JSON object")
	}
	if size > MaxItemBytes {
		return prepared{}, fail(CodeItemTooLarge, "an item is at most %d bytes; this one is estimated at %d", MaxItemBytes, size)
	}
	return prepared{put: true, k: key{it.PK, it.SK}, cond: p.Condition, record: record, idx: idx, size: size}, nil
}

// holds checks one condition against the current table. Callers hold the lock.
func (t *Table) holds(k key, c Condition) error {
	current, exists := t.items[k]
	switch {
	case c.IfAbsent && exists:
		return fail(CodeConditionFailed, "an item already exists at the key")
	case (c.IfPresent || c.VersionAttr != "") && !exists:
		return fail(CodeConditionFailed, "no item exists at the key")
	}
	if c.VersionAttr == "" {
		return nil
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(current.record, &top); err != nil {
		return fail(CodeConditionFailed, "the stored item has no readable version")
	}
	var v uint64
	if raw, ok := top[c.VersionAttr]; !ok || json.Unmarshal(raw, &v) != nil || v != c.Version {
		return fail(CodeConditionFailed, "the stored version is not the expected one")
	}
	return nil
}

// Query reads one bounded page of one partition of the base table or of a
// scoped index. The partition key must belong to the scope.
func (t *Table) Query(scope sk.DataScope, q Query) (Page, error) {
	prefix, err := scopePrefix(scope)
	if err != nil {
		return Page{}, err
	}
	if q.Index != "" {
		spec, ok := t.indexes[q.Index]
		if !ok {
			return Page{}, fail(CodeIndexUnknown, "the query names an index the table does not declare")
		}
		if spec.WorkerOnly {
			return Page{}, fail(CodeIndexUnknown, "a worker-only index is read through QueryWorkerIndex")
		}
	}
	if err := owned(prefix, q.PK); err != nil {
		return Page{}, err
	}
	return t.query(q)
}

// QueryWorkerIndex reads one bounded page of a worker-only index. It takes no
// scope, because a CELL# partition spans tenants by design; every result must
// be reloaded from its tenant-leading base item, under that item's own scope,
// before any effect (ADR-0003 clause 3).
func (t *Table) QueryWorkerIndex(q Query) (Page, error) {
	spec, ok := t.indexes[q.Index]
	if !ok || !spec.WorkerOnly {
		return Page{}, fail(CodeIndexUnknown, "the query names no worker-only index")
	}
	return t.query(q)
}

type row struct {
	sortKey string
	base    key
	record  []byte
}

func (t *Table) query(q Query) (Page, error) {
	if q.PK == "" || strings.Contains(q.PK, cursorSep) {
		return Page{}, fail(CodeKeyInvalid, "a query names one partition key")
	}
	if q.Limit < 1 || q.Limit > MaxPageSize {
		return Page{}, fail(CodePageInvalid, "a page holds 1 to %d items", MaxPageSize)
	}
	var spec IndexSpec
	if q.Index != "" {
		spec = t.indexes[q.Index]
	}

	t.mu.RLock()
	rows := make([]row, 0)
	for k, it := range t.items {
		r, ok := t.candidate(q, spec, k, it)
		if ok {
			rows = append(rows, r)
		}
	}
	t.mu.RUnlock()

	sort.Slice(rows, func(i, j int) bool { return cursorOf(rows[i], q.Index) < cursorOf(rows[j], q.Index) })

	page := Page{}
	last := ""
	for _, r := range rows {
		c := cursorOf(r, q.Index)
		if q.After != "" && c <= q.After {
			continue
		}
		if len(page.Items) == q.Limit {
			// Another row qualifies, so the page is full rather than final.
			page.Next = last
			break
		}
		last = c
		record := r.record
		if q.Index != "" {
			projected, err := project(record, spec.Projection)
			if err != nil {
				return Page{}, err
			}
			record = projected
		}
		out := Stored{PK: r.base.pk, SK: r.base.sk, Record: bytes.Clone(record)}
		if q.Index != "" {
			out.Index = IndexKey{PK: q.PK, SK: r.sortKey}
		}
		page.Items = append(page.Items, out)
	}
	return page, nil
}

// candidate reports whether an item belongs to the queried partition and range.
func (t *Table) candidate(q Query, spec IndexSpec, k key, it stored) (row, bool) {
	pk, sortKey := k.pk, k.sk
	if q.Index != "" {
		ik, ok := it.indexes[spec.Name]
		if !ok {
			return row{}, false
		}
		pk, sortKey = ik.PK, ik.SK
	}
	if pk != q.PK {
		return row{}, false
	}
	if q.SKPrefix != "" && !strings.HasPrefix(sortKey, q.SKPrefix) {
		return row{}, false
	}
	if q.SKFrom != "" && sortKey < q.SKFrom {
		return row{}, false
	}
	if q.SKTo != "" && sortKey > q.SKTo {
		return row{}, false
	}
	return row{sortKey: sortKey, base: k, record: it.record}, true
}

// cursorOf orders rows and continues pages. Index sort keys need not be
// unique, so an index cursor carries the base keys as a tie-breaker.
func cursorOf(r row, index string) string {
	if index == "" {
		return r.sortKey
	}
	return r.sortKey + cursorSep + r.base.pk + cursorSep + r.base.sk
}

// project keeps the listed top-level attributes of a record.
func project(record []byte, attrs []string) ([]byte, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(record, &top); err != nil {
		return nil, fail(CodeRecordInvalid, "a stored record is not a JSON object")
	}
	out := make(map[string]json.RawMessage, len(attrs))
	for _, a := range attrs {
		if v, ok := top[a]; ok {
			out[a] = v
		}
	}
	return json.Marshal(out)
}
