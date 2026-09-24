// Package outbound implements the Workflow operations ports: key construction,
// records, the idempotency claim, the runs listing, the inventory index, the
// co-located outbox and the pending outbox index its relay reads.
package outbound

import (
	"context"
	"sort"
	"strings"
	"sync"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

// item is one row of the modelled DATA-08 table: its base key, the index keys
// it carries, and one of the three record shapes. An index key left empty is
// a sparse index the item is not in, as on DynamoDB.
type item struct {
	pk, sk         string
	runsPK, runsSK string
	invPK, invSK   string
	opsPK, opsSK   string
	run            *runRecord
	claim          *claimRecord
	outbox         *OutboxRecord
}

func itemKey(pk, sk string) string { return pk + "\x00" + sk }

func runItem(r runRecord) item {
	return item{pk: r.PK, sk: r.SK, runsPK: r.RunsPK, runsSK: r.RunsSK, invPK: r.InventoryPK, invSK: r.InventorySK, run: &r}
}

func claimItem(c claimRecord) item {
	return item{pk: c.PK, sk: c.SK, invPK: c.InventoryPK, invSK: c.InventorySK, claim: &c}
}

func outboxItem(r OutboxRecord) item {
	return item{pk: r.PK, sk: r.SK, invPK: r.InvPK, invSK: r.InvSK, opsPK: r.OpsPK, opsSK: r.OpsSK, outbox: &r}
}

// ItemRead is one item a read returned: from the base table, or from an
// index when Index is set (the runs and inventory indexes, whose keys lead
// with TENANT#, or the pending outbox index, whose keys lead with CELL#).
type ItemRead struct {
	Index bool
	PK    string
	SK    string
}

func (r ItemRead) String() string {
	where := "table"
	if r.Index {
		where = "index"
	}
	return where + " " + r.PK + " | " + r.SK
}

// Store is an in-memory implementation of the Workflow operations port.
//
// It stores records under the real keys rather than aggregates in a map, and
// answers listings, inventory reads and the pending outbox from the index
// attributes the records carry rather than from the base keys, so the key
// layout is exercised by every test that touches it.
//
// Create and Save are one-scope transactions. Every item a commit writes, the
// run META item, the idempotency claim of a create and one outbox row per
// domain event, is rendered and every condition checked before any item is
// written, so a refused commit writes nothing: META and the claim must be
// absent for a create, META must be at the expected version for a save, and
// every outbox row must be absent for both (attribute_not_exists). Every
// item returned by a read is recorded (Reads), so a test can prove which
// items a caller touched.
//
// The store is composed with the cell it commits in, which every rendered
// message names as its producer and which keys the pending index. It comes
// from the composition root, never from a request.
type Store struct {
	cell keygrammar.CellId

	mu    sync.Mutex
	items map[string]item

	readsMu sync.Mutex
	reads   []ItemRead
}

// NewStore returns an empty store for one cell. It refuses the zero cell: a
// fact the store renders names the cell that committed it, and this store
// cannot infer one.
func NewStore(cell keygrammar.CellId) (*Store, error) {
	if cell.IsZero() {
		return nil, &KeyError{detail: "the workflow store names the cell it commits in; the composition root supplies it"}
	}
	return &Store{cell: cell, items: map[string]item{}}, nil
}

// Cell is the cell the store commits in.
func (s *Store) Cell() keygrammar.CellId { return s.cell }

var _ application.PipelineRunRepository = (*Store)(nil)

// Reads returns every item returned by a read since the store was made or
// ResetReads was called, in order.
func (s *Store) Reads() []ItemRead {
	s.readsMu.Lock()
	defer s.readsMu.Unlock()
	return append([]ItemRead(nil), s.reads...)
}

// ResetReads forgets the recorded reads.
func (s *Store) ResetReads() {
	s.readsMu.Lock()
	defer s.readsMu.Unlock()
	s.reads = nil
}

func (s *Store) recordRead(index bool, pk, sortKey string) {
	s.readsMu.Lock()
	defer s.readsMu.Unlock()
	s.reads = append(s.reads, ItemRead{Index: index, PK: pk, SK: sortKey})
}

func notFound() error {
	return &application.Error{Code: application.CodeNotFound, Detail: "no pipeline run with that id in this scope"}
}

// Load reads one run's META item by its exact key.
func (s *Store) Load(ctx context.Context, scope sk.DataScope, id domain.RunId) (*domain.PipelineRun, error) {
	pk, err := RunPartitionKey(scope, id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	found, ok := s.items[itemKey(pk.String(), keygrammar.Meta().String())]
	s.mu.Unlock()
	if !ok || found.run == nil {
		return nil, notFound()
	}
	s.recordRead(false, found.pk, found.sk)
	return fromRunRecord(scope, *found.run)
}

// LoadByKey answers the idempotency question from the claim item rather than
// by searching the runs: a search would be a different answer under
// concurrency. It returns the fingerprint the claim holds, so the use case can
// tell a retry from a different request under the same key.
func (s *Store) LoadByKey(ctx context.Context, scope sk.DataScope, key domain.IdempotencyKey) (application.KeyClaim, error) {
	pk, err := IdempotencyPartitionKey(scope, key)
	if err != nil {
		return application.KeyClaim{}, err
	}
	s.mu.Lock()
	found, ok := s.items[itemKey(pk.String(), keygrammar.Meta().String())]
	s.mu.Unlock()
	if !ok || found.claim == nil {
		return application.KeyClaim{}, notFound()
	}
	s.recordRead(false, found.pk, found.sk)
	id, fingerprint, err := fromClaimRecord(scope, key, *found.claim)
	if err != nil {
		return application.KeyClaim{}, err
	}
	run, err := s.Load(ctx, scope, id)
	if err != nil {
		return application.KeyClaim{}, err
	}
	if run.Key() != key {
		return application.KeyClaim{}, &KeyError{detail: "an idempotency claim names a run started under another key"}
	}
	return application.KeyClaim{Run: run, Fingerprint: fingerprint}, nil
}

// Create writes the run's META item, its idempotency claim and one outbox row
// per event in one commit, each item conditional on not existing. The claim
// is what a second request with the same key collides on; an outbox row is
// what a second commit of the same version collides on. Every item is built
// before anything is written, so a refused build writes nothing.
func (s *Store) Create(ctx context.Context, scope sk.DataScope, fences sk.Epochs, run *domain.PipelineRun, fingerprint domain.RequestFingerprint, events []domain.Event) error {
	if run == nil {
		return &KeyError{detail: "no run to create"}
	}
	record, err := toRunRecord(scope, run)
	if err != nil {
		return err
	}
	claim, err := toClaimRecord(scope, run, fingerprint)
	if err != nil {
		return err
	}
	rows, err := ToOutboxRecords(scope, s.cell, fences, run, 0, events)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.items[itemKey(record.PK, record.SK)]; exists {
		return &application.Error{Code: application.CodeAlreadyExists, Detail: "a run with that id already exists in this scope"}
	}
	if _, exists := s.items[itemKey(claim.PK, claim.SK)]; exists {
		return &application.Error{Code: application.CodeAlreadyExists, Detail: "a run with that idempotency key already exists in this scope"}
	}
	for _, row := range rows {
		if _, exists := s.items[itemKey(row.PK, row.SK)]; exists {
			return &application.Error{Code: application.CodeAlreadyExists, Detail: "an outbox row of that run version already exists in this scope"}
		}
	}
	s.items[itemKey(record.PK, record.SK)] = runItem(record)
	s.items[itemKey(claim.PK, claim.SK)] = claimItem(claim)
	for _, row := range rows {
		s.items[itemKey(row.PK, row.SK)] = outboxItem(row)
	}
	return nil
}

// Save replaces the run's META item conditional on the version the caller
// read, and writes one outbox row per event, each conditional on not
// existing, in the same commit.
func (s *Store) Save(ctx context.Context, scope sk.DataScope, fences sk.Epochs, run *domain.PipelineRun, expected uint64, events []domain.Event) error {
	if run == nil {
		return &KeyError{detail: "no run to save"}
	}
	record, err := toRunRecord(scope, run)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.items[itemKey(record.PK, record.SK)]
	if !ok || existing.run == nil {
		return notFound()
	}
	if existing.run.Version != expected {
		return &application.Error{Code: application.CodeVersionConflict, Detail: "the stored run moved on since it was read"}
	}
	// The rows are rendered once the stored version is known to be the
	// expected one, so a stale caller hears a version conflict rather than a
	// complaint about its events.
	rows, err := ToOutboxRecords(scope, s.cell, fences, run, expected, events)
	if err != nil {
		return err
	}
	// attribute_not_exists on every outbox row: a second commit of the same
	// aggregate version is refused by the row's own condition, whatever META
	// says.
	for _, row := range rows {
		if _, taken := s.items[itemKey(row.PK, row.SK)]; taken {
			return &application.Error{Code: application.CodeVersionConflict, Detail: "an outbox row of that run version was already committed"}
		}
	}
	s.items[itemKey(record.PK, record.SK)] = runItem(record)
	for _, row := range rows {
		s.items[itemKey(row.PK, row.SK)] = outboxItem(row)
	}
	return nil
}

// List pages a tenant's runs through the runs index: every bucket of the
// scheme, merged in sort-key order, which is start time and then run id. The
// cursor is the last row's index sort key, and one is accepted only if it
// re-renders as a key this adapter would build. It is adapter-internal: the
// inbound adapter seals it before a caller sees it and opens it before it
// arrives here (DKP-17), so no caller holds a raw key.
func (s *Store) List(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.RunPage, error) {
	partitions, err := runsIndexPartitions(scope)
	if err != nil {
		return application.RunPage{}, err
	}
	if page.Cursor != "" {
		if err := checkRunsCursor(page.Cursor); err != nil {
			return application.RunPage{}, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	rows := make([]item, 0)
	for _, it := range s.items {
		if it.run != nil && partitions[it.runsPK] && it.runsSK > page.Cursor {
			rows = append(rows, it)
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].runsSK < rows[j].runsSK })

	out := application.RunPage{}
	for _, row := range rows {
		if len(out.Items) == page.Limit {
			out.NextCursor = rows[len(out.Items)-1].runsSK
			break
		}
		s.recordRead(true, row.runsPK, row.runsSK)
		record := row.run
		out.Items = append(out.Items, application.RunSummary{
			RunId: record.RunId, IdempotencyKey: record.IdempotencyKey,
			State: record.State, Stage: record.Stage, Attempts: record.Attempts[record.Stage],
			NeedsAPerson: record.State == domain.StateAwaitingReview.String(), Version: record.Version,
		})
	}
	return out, nil
}

// checkRunsCursor accepts only a runs index sort key this adapter would
// render.
func checkRunsCursor(cursor string) error {
	invalid := &application.Error{Code: application.CodeInvalidCommand, Detail: "the page cursor is not one this listing issued"}
	parts := strings.Split(cursor, "#")
	if len(parts) != 4 {
		return invalid
	}
	at, err := keygrammar.ParseKeyTime(parts[1])
	if err != nil {
		return invalid
	}
	id, err := domain.ParseRunId(parts[3])
	if err != nil {
		return invalid
	}
	want, err := RunsIndexSortKey(at, id)
	if err != nil || want.String() != cursor {
		return invalid
	}
	return nil
}

func runsIndexPartitions(scope sk.DataScope) (map[string]bool, error) {
	buckets, err := bucketScheme.Buckets()
	if err != nil {
		return nil, keyError("the bucket scheme has no buckets", err)
	}
	out := make(map[string]bool, len(buckets))
	for _, bucket := range buckets {
		pk, err := RunsIndexPartitionKey(scope, bucket)
		if err != nil {
			return nil, err
		}
		out[pk.String()] = true
	}
	return out, nil
}

// InventoryItem is one entry of the ADR-0003 clause 9 inventory index: the
// base key of an item a tenant owns.
type InventoryItem struct {
	PK string
	SK string
}

// Inventory enumerates every item the scope's tenant owns through every
// bucket of the inventory index, in bucket and then inventory sort-key order,
// without knowing this context's partition shapes. It is what a
// tenant-selective restore, an export or offboarding reads. The platform scope
// owns no workflow item and is refused.
//
// Outbox rows are in it: they are tenant-owned base items like META and the
// idempotency claim (DKP-11).
func (s *Store) Inventory(scope sk.DataScope) ([]InventoryItem, error) {
	buckets, err := bucketScheme.Buckets()
	if err != nil {
		return nil, keyError("the bucket scheme has no buckets", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]InventoryItem, 0)
	for _, bucket := range buckets {
		invPK, err := keygrammar.InventoryPartition(scope, bucket)
		if err != nil {
			return nil, keyError("an inventory partition could not be built", err)
		}
		rows := make([]item, 0)
		for _, it := range s.items {
			if it.invPK == invPK.String() {
				rows = append(rows, it)
			}
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].invSK < rows[j].invSK })
		for _, row := range rows {
			out = append(out, InventoryItem{PK: row.pk, SK: row.sk})
		}
	}
	return out, nil
}

// PendingOutbox reads one page of the worker-only pending outbox index: this
// store's cell, one time bucket, one fixed shard, in due order. It is what the
// relay reads (FN-EVT-01/FN-EVT-02 when they exist), never a tenant-facing
// adapter, and it is not an application port.
//
// Every entry carries its tenant, and entries of every tenant placed in the
// cell share the partition: the index is routing. The page returns routing
// only, never a message; the relay reloads each row under the tenant the entry
// names (LoadPending) and sends nothing a reload does not confirm. The cursor
// is the sort key of the last entry returned; the next page starts strictly
// after it.
func (s *Store) PendingOutbox(_ context.Context, req PendingPageRequest) (PendingPage, error) {
	pk, err := PendingOutboxPartitionKey(s.cell, req.Bucket, req.Shard)
	if err != nil {
		return PendingPage{}, err
	}
	if req.After != "" {
		if _, err := keygrammar.ParseCellOutboxSortKey(req.After); err != nil {
			return PendingPage{}, &application.Error{Code: application.CodeInvalidCommand, Detail: "the page cursor is not one this index issued"}
		}
	}
	limit := pendingLimit(req.Limit)

	s.mu.Lock()
	entries := make([]PendingIndexEntry, 0, 8)
	for _, it := range s.items {
		if it.outbox == nil || it.opsPK != pk.String() || it.opsSK <= req.After {
			continue
		}
		if entry, ok := ProjectPendingIndex(*it.outbox); ok {
			entries = append(entries, entry)
		}
	}
	s.mu.Unlock()
	sort.Slice(entries, func(i, j int) bool { return entries[i].OpsSK < entries[j].OpsSK })

	page := PendingPage{}
	for i, entry := range entries {
		if i == limit {
			page.NextCursor = entries[i-1].OpsSK
			break
		}
		s.recordRead(true, entry.OpsPK, entry.OpsSK)
		fact, err := toPendingFact(entry)
		if err != nil {
			return PendingPage{}, err
		}
		page.Facts = append(page.Facts, fact)
	}
	return page, nil
}

// LoadPending strongly reads one outbox row under the scope a pending entry
// named and returns its message, exactly as the commit rendered it. It is the
// relay's scope revalidation: a row another tenant owns is not found here, a
// row whose stored identity or message disagrees with its key is refused, and
// a row that is no longer pending is ErrNotPending, so a relay that lost a
// race sends nothing.
func (s *Store) LoadPending(_ context.Context, scope sk.DataScope, key OutboxKey) (OutboxMessage, error) {
	pk, sortKey, err := outboxAddress(scope, key)
	if err != nil {
		return OutboxMessage{}, err
	}
	s.mu.Lock()
	found, ok := s.items[itemKey(pk, sortKey)]
	s.mu.Unlock()
	if !ok || found.outbox == nil {
		return OutboxMessage{}, notFound()
	}
	s.recordRead(false, found.pk, found.sk)
	return checkPendingRow(scope, key, *found.outbox)
}

// MarkDispatched removes one row's pending attributes, conditional on the row
// still being pending: the model of an UpdateItem that REMOVEs opspk, opssk
// and nextAttemptAt under attribute_exists(opspk). A row that is not pending
// is ErrNotPending: another relay dispatched it, or it never carried a
// message. That is a conflict to record, never a reason to send again.
//
// Delivery stays at least once. A relay that sent a message and then failed
// here will find the row again and send it again; the consumer's inbox claim
// is what makes that harmless.
func (s *Store) MarkDispatched(_ context.Context, scope sk.DataScope, key OutboxKey) error {
	pk, sortKey, err := outboxAddress(scope, key)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	found, ok := s.items[itemKey(pk, sortKey)]
	if !ok || found.outbox == nil {
		return notFound()
	}
	rec := *found.outbox
	if err := checkOwnership(scope, rec.TenantId, rec.PK, key.run); err != nil {
		return err
	}
	if !rec.Pending() {
		return ErrNotPending
	}
	rec.OpsPK, rec.OpsSK, rec.NextAttemptAt = "", "", ""
	s.items[itemKey(pk, sortKey)] = outboxItem(rec)
	return nil
}

// OutboxOf reads the outbox rows of one run in one scope, in version and
// ordinal order: a Query of the run partition for SK beginning OUTBOX#. It is
// not a port; it lets a test or an operator read what a commit recorded, and
// another tenant's run with the same id is not in it.
func (s *Store) OutboxOf(_ context.Context, scope sk.DataScope, id domain.RunId) ([]OutboxRecord, error) {
	if err := requireTenant(scope); err != nil {
		return nil, err
	}
	pk, err := RunPartitionKey(scope, id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	rows := make([]OutboxRecord, 0, 8)
	for _, it := range s.items {
		if it.pk == pk.String() && it.outbox != nil {
			rows = append(rows, *it.outbox)
		}
	}
	s.mu.Unlock()
	sort.Slice(rows, func(i, j int) bool { return rows[i].SK < rows[j].SK })
	for _, row := range rows {
		s.recordRead(false, row.PK, row.SK)
	}
	return rows, nil
}

// Rows returns every stored base-table row key, "PK | SK": META, idempotency
// claim and outbox row alike. It exists for tests that assert what the key
// layout actually is, rather than trusting that it is tenant-leading.
func (s *Store) Rows() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.items))
	for _, it := range s.items {
		out = append(out, it.pk+" | "+it.sk)
	}
	sort.Strings(out)
	return out
}

// PendingIndexRows returns every pending outbox index entry key,
// "OPSPK | OPSSK".
func (s *Store) PendingIndexRows() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0)
	for _, it := range s.items {
		if it.opsPK != "" {
			out = append(out, it.opsPK+" | "+it.opsSK)
		}
	}
	sort.Strings(out)
	return out
}
