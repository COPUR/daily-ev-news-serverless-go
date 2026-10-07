package memtable

import (
	"bytes"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/memtable/internal/audit"
)

// The whole-table read a test needs to check a table against its own
// invariants: every item, every index key, every record. It is not a method
// of Table, so no shipped caller can make it a Scan; it is reached only
// through memtabletest (internal/audit).
func init() {
	audit.Snapshot = func(table any) []audit.Item {
		t, ok := table.(*Table)
		if !ok || t == nil {
			return nil
		}
		return t.snapshot()
	}
}

func (t *Table) snapshot() []audit.Item {
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := make([]audit.Item, 0, len(t.items))
	for k, it := range t.items {
		indexes := make(map[string][2]string, len(it.indexes))
		for name, ik := range it.indexes {
			indexes[name] = [2]string{ik.PK, ik.SK}
		}
		out = append(out, audit.Item{PK: k.pk, SK: k.sk, Indexes: indexes, Record: bytes.Clone(it.record)})
	}
	return out
}
