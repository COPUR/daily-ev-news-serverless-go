// Package audit carries memtable's one whole-table read from memtable to
// memtabletest and nowhere else. Go's internal rule limits its importers to
// the memtable tree, so shipped code outside memtable cannot reach it; and
// memtabletest, its only exporter, is a test-only package archcheck refuses in
// shipped code. Together they keep ADR-0003 clause 4 (no Scan) true of every
// read path while a test can still check a whole table against its own
// invariants.
package audit

// Item is one stored item as the audit sees it: its base keys, every index
// key it carries by index name, and its record bytes.
type Item struct {
	PK, SK  string
	Indexes map[string][2]string
	Record  []byte
}

// Snapshot is set by memtable when it is initialised. It returns every item
// of the table passed, in no particular order; the table must be a
// *memtable.Table.
var Snapshot func(table any) []Item
