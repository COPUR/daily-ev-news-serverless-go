// Package memtabletest lets a test read a whole memtable.Table: every item,
// every index key it carries and its record. An adapter's isolation test uses
// it to check everything that was stored against the adapter's own
// invariants — every tenant-owned item inventoried, no platform item in a
// tenant index — rather than against a list the test keeps in step with the
// adapter.
//
// It is test-only (tools/config/architecture-boundaries.json,
// testOnlyPackages): a shipped caller would hold a Scan, which ADR-0003
// clause 4 rules out of every read path.
package memtabletest

import (
	"sort"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/memtable"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/memtable/internal/audit"
)

// Item is one stored item: its base keys, its key in each index it is in, by
// index name, and its record bytes.
type Item struct {
	PK, SK  string
	Indexes map[string]memtable.IndexKey
	Record  []byte
}

// Items returns every item of the table in base-key order.
func Items(t testing.TB, table *memtable.Table) []Item {
	t.Helper()
	if table == nil || audit.Snapshot == nil {
		t.Fatal("memtabletest: no table to read")
	}
	raw := audit.Snapshot(table)
	out := make([]Item, 0, len(raw))
	for _, it := range raw {
		indexes := make(map[string]memtable.IndexKey, len(it.Indexes))
		for name, k := range it.Indexes {
			indexes[name] = memtable.IndexKey{PK: k[0], SK: k[1]}
		}
		out = append(out, Item{PK: it.PK, SK: it.SK, Indexes: indexes, Record: it.Record})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].PK != out[j].PK {
			return out[i].PK < out[j].PK
		}
		return out[i].SK < out[j].SK
	})
	return out
}
