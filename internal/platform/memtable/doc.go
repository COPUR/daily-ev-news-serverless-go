// Package memtable is one in-memory model of a DynamoDB single table, with the
// semantics ADR-0003 records, for the in-memory adapters every context runs on
// before WP-2.1.
//
// It exists because each context's in-memory store carried its own copy of the
// same table mechanics — a rows map, a rowKey helper, its own conditional-write
// code — and none of them measured an item. So nothing enforced NFR-CAP-001's
// 256 KiB item budget, and an article whose revisions grew inside one item
// passed every test while being unwritable on the real service (backlog
// DKB-03, DKB-04). Putting the table here once makes the
// budget, the conditions and the transaction boundary properties of the store
// rather than of each context's fixtures, and leaves WP-2.1 one seam to replace
// with the DynamoDB adapter instead of seven.
//
// What it enforces, and where it comes from:
//
//   - Scope (ADR-0003 clauses 2, 3, 4 and 7; P-06). Every read and every
//     transaction names a DataScope, and every key it touches must lead with
//     that scope. A tenant cannot read another tenant's item even by its exact
//     key, and one transaction never spans two scopes. The one exception is a
//     worker-only index (the CELL# indexes of clause 3), which is declared as
//     such and read only through QueryWorkerIndex.
//   - Budgets (clause 7, NFR-CAP-001): an item of at most 256 KiB, a
//     transaction of at most 50 actions and 2 MiB. They are the platform's
//     internal budgets, below the service maxima, so a store that passes here
//     has headroom on DynamoDB.
//   - Conditions (clause 6; ADR-0004 clause 5): a write can require that the
//     item is absent (attribute_not_exists) or that a named numeric attribute
//     holds an expected version. A failed condition fails the whole
//     transaction and writes nothing.
//   - Indexes (clauses 3 and 11.3): an index is declared with the record
//     attributes it projects (INCLUDE, never ALL), is sparse, and returns only
//     its projection.
//   - Reads: exact-key Get, and Query by partition key with a sort-key prefix
//     or range, in byte order, in bounded pages. An index read returns each
//     item's base keys and its key in that index. There is no Scan
//     (clause 4); a test that must check a whole table reads it through
//     memtabletest, which archcheck keeps out of shipped code.
//
// Item size is estimated from the record's JSON encoding, sized by DynamoDB's
// documented attribute rules (see EstimateItemSize). It is an estimate of the
// item as this package stores it, not a proof about the eventual DynamoDB
// marshalling; WP-2.1 repeats the size fixtures against the service.
//
// The package holds no domain knowledge. Which record goes under which key,
// which attributes an index projects and what a version means stay in each
// context's outbound adapter; keys come from internal/platform/keygrammar.
// It imports the standard library and the shared kernel only.
//
// Everything here is Proposed code written under the implementation exception
// (ADR-0021); it is an in-memory model and provisions nothing.
package memtable
