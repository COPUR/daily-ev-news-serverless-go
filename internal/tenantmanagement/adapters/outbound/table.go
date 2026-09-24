package outbound

import (
	"errors"
	"sort"
	"sync"

	kg "github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
)

// What the two namespaces share: the vocabulary of a read, the access log a
// test reads to prove which partitions an operation touched, and the paging
// arithmetic. Nothing here renders or accepts a key of either namespace; each
// namespace's item map and key type live in its own file, orch.go and auth.go.

// errKeyNotBuilt refuses a zero key. A key that was never rendered must not
// address the empty partition.
var errKeyNotBuilt = errors.New("tenantmanagement/outbound: a key was never built")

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
// to prove which partitions an operation read or wrote, which is the only
// evidence an in-memory map can give that a listing did not walk tenants.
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

// row is one item read back from a partition or an index, in sort-key order.
type row struct {
	sortKey string
	record  any
}

// pageRows returns the items of one partition in sort-key order, strictly
// after the named sort key, at most limit of them (all of them when limit is
// not positive).
func pageRows(partition map[string]any, after string, limit int) []row {
	keys := make([]string, 0, len(partition))
	for key := range partition {
		if key > after {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	if limit > 0 && len(keys) > limit {
		keys = keys[:limit]
	}
	out := make([]row, 0, len(keys))
	for _, key := range keys {
		out = append(out, row{sortKey: key, record: partition[key]})
	}
	return out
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
