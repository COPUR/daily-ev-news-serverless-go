package outbound

import (
	"context"
	"fmt"
	"sort"
	"sync"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The in-memory store exists so the use cases and their isolation can be proven
// on a developer machine with no cloud credential. It stores records under the
// real keys rather than aggregates in a map, so the key layout is exercised by
// every test that touches it: a store that kept aggregates would prove nothing
// about the thing that actually separates tenants.
//
// Store models Acquisition's tenant business-authority table. It holds source
// policies, runs, their receipts and the tenant outbox, and nothing
// platform-owned: platform source definitions and their outbox live in
// ReferenceStore, the model of the separately permissioned
// acquisition-reference table (DATA-13, DKB-11), and no method here can reach
// one.
//
// It models the DynamoDB behaviours the keys rely on. Items are grouped by
// partition, so a read is an exact key or one partition. The clause 9
// inventory and the worker-only pending outbox index are separate indexes
// maintained on every write, as a GSI is from item attributes: an inventory
// entry for every item, outbox rows included, and a pending entry only for an
// outbox row carrying the sparse pending attributes. A commit is one
// single-scope transaction: the aggregate item, its new receipts and one
// outbox row per event, staged completely and checked (attribute_not_exists on
// every new item, the expected version on META) before anything is written,
// and bounded by ADR-0003 clause 7's action budget. Every item a read returns
// is recorded (Reads), so a test can prove what a relay touched.
//
// The store is composed with the cell it commits in, which every rendered
// message names as its producer and which keys the pending index. It comes
// from the composition root, never from a request.

// item is one stored item of the tenant table.
type item struct {
	pk, sk       string
	invPK, invSK string
	policy       *policyRecord
	run          *runRecord
	receipt      *receiptRecord
	outbox       *OutboxRecord
}

// baseKey locates one item from an index entry.
type baseKey struct{ pk, sk string }

// maxTransactionItems is ADR-0003 clause 7's internal budget for one generic
// transaction: the aggregate item, its new child items and its outbox rows.
const maxTransactionItems = 50

// Store is an in-memory implementation of the tenant-owned Acquisition ports.
type Store struct {
	cell keygrammar.CellId

	mu        sync.Mutex
	items     map[string]map[string]item              // PK, then SK
	inventory map[string]map[string]baseKey           // INVPK, then INVSK
	pending   map[string]map[string]PendingIndexEntry // OPSPK, then OPSSK

	readsMu sync.Mutex
	reads   []ItemRead
}

// NewStore returns an empty store for one cell. It refuses the zero cell: a
// fact the store renders names the cell that committed it, and this store
// cannot infer one.
func NewStore(cell keygrammar.CellId) (*Store, error) {
	if cell.IsZero() {
		return nil, &KeyError{detail: "the acquisition store names the cell it commits in; the composition root supplies it"}
	}
	return &Store{
		cell:      cell,
		items:     map[string]map[string]item{},
		inventory: map[string]map[string]baseKey{},
		pending:   map[string]map[string]PendingIndexEntry{},
	}, nil
}

// Cell is the cell the store commits in.
func (s *Store) Cell() keygrammar.CellId { return s.cell }

// ItemRead is one item a read returned: from the base table, or from an index
// when Index is set.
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

// One store holds the items; two thin adapters satisfy the two tenant ports.
// They are separate types because each port declares its own Load, and a single
// type cannot answer both: the compiler asking which aggregate is the point.
type (
	// Policies satisfies SourcePolicyRepository.
	Policies struct{ store *Store }
	// Runs satisfies AcquisitionRunRepository.
	Runs struct{ store *Store }
)

var (
	_ application.SourcePolicyRepository   = Policies{}
	_ application.AcquisitionRunRepository = Runs{}
)

// Policies returns the source-policy port backed by this store.
func (s *Store) Policies() Policies { return Policies{store: s} }

// Runs returns the run port backed by this store.
func (s *Store) Runs() Runs { return Runs{store: s} }

func (p Policies) Load(ctx context.Context, scope sk.DataScope, id domain.SourcePolicyId) (*domain.SourcePolicy, error) {
	return p.store.LoadPolicy(ctx, scope, id)
}

func (p Policies) Create(ctx context.Context, scope sk.DataScope, fences sk.Epochs, policy *domain.SourcePolicy, events []domain.Event) error {
	return p.store.CreatePolicy(ctx, scope, fences, policy, events)
}

func (p Policies) Save(ctx context.Context, scope sk.DataScope, fences sk.Epochs, policy *domain.SourcePolicy, expected uint64, events []domain.Event) error {
	return p.store.SavePolicy(ctx, scope, fences, policy, expected, events)
}

func (p Policies) List(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.PolicyPage, error) {
	return p.store.ListPolicies(ctx, scope, page)
}

func (r Runs) Load(ctx context.Context, scope sk.DataScope, id domain.RunId) (*domain.AcquisitionRun, error) {
	return r.store.LoadRun(ctx, scope, id)
}

func (r Runs) Create(ctx context.Context, scope sk.DataScope, fences sk.Epochs, run *domain.AcquisitionRun, events []domain.Event) error {
	return r.store.CreateRun(ctx, scope, fences, run, events)
}

func (r Runs) Save(ctx context.Context, scope sk.DataScope, fences sk.Epochs, run *domain.AcquisitionRun, expected uint64, events []domain.Event) error {
	return r.store.SaveRun(ctx, scope, fences, run, expected, events)
}

// notFound is what every port returns for an aggregate that does not exist in
// this scope. One that exists for another tenant is not found here, and the
// difference is never observable.
//
// It is the port's own error type rather than a bespoke one, because the port's
// contract is that a caller can test for it, and an adapter that invented its
// own type would make that contract false.
func notFound(what string) error {
	return &application.Error{
		Code:   application.CodeNotFound,
		Detail: "no " + what + " with that id in this scope",
	}
}

func alreadyExists(detail string) error {
	return &application.Error{Code: application.CodeAlreadyExists, Detail: detail}
}

func versionConflict(detail string) error {
	return &application.Error{Code: application.CodeVersionConflict, Detail: detail}
}

// --- table primitives (the caller holds the lock) ----------------------------

func (s *Store) get(pk, sortKey string) (item, bool) {
	it, ok := s.items[pk][sortKey]
	return it, ok
}

// put writes one item and keeps the inventory and pending indexes in step
// with it, the way DynamoDB maintains a GSI from the item attributes.
func (s *Store) put(it item) {
	if previous, ok := s.get(it.pk, it.sk); ok {
		if previous.invPK != "" {
			delete(s.inventory[previous.invPK], previous.invSK)
			if len(s.inventory[previous.invPK]) == 0 {
				delete(s.inventory, previous.invPK)
			}
		}
		if previous.outbox != nil && previous.outbox.Pending() {
			delete(s.pending[previous.outbox.OPSPK], previous.outbox.OPSSK)
			if len(s.pending[previous.outbox.OPSPK]) == 0 {
				delete(s.pending, previous.outbox.OPSPK)
			}
		}
	}
	if s.items[it.pk] == nil {
		s.items[it.pk] = map[string]item{}
	}
	s.items[it.pk][it.sk] = it
	if it.invPK != "" {
		if s.inventory[it.invPK] == nil {
			s.inventory[it.invPK] = map[string]baseKey{}
		}
		s.inventory[it.invPK][it.invSK] = baseKey{pk: it.pk, sk: it.sk}
	}
	if it.outbox != nil {
		if entry, ok := ProjectPendingIndex(*it.outbox); ok {
			if s.pending[entry.OPSPK] == nil {
				s.pending[entry.OPSPK] = map[string]PendingIndexEntry{}
			}
			s.pending[entry.OPSPK][entry.OPSSK] = entry
		}
	}
}

// partition returns one partition in sort-key order: a Query on PK.
func (s *Store) partition(pk string) []item {
	out := make([]item, 0, len(s.items[pk]))
	for _, it := range s.items[pk] {
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].sk < out[j].sk })
	return out
}

// inventoryPartitions renders every INVPK value of the scope, one per fixed
// bucket of the scheme. It refuses the platform scope: the inventory
// enumerates a tenant.
func inventoryPartitions(scope sk.DataScope) ([]string, error) {
	buckets, err := bucketScheme.Buckets()
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(buckets))
	for _, bucket := range buckets {
		invPK, err := keygrammar.InventoryPartition(scope, bucket)
		if err != nil {
			return nil, err
		}
		out = append(out, invPK.String())
	}
	return out, nil
}

func outboxItem(rec OutboxRecord) item {
	return item{pk: rec.PK, sk: rec.SK, invPK: rec.INVPK, invSK: rec.INVSK, outbox: &rec}
}

// stageOutbox renders a commit's outbox rows and checks each is absent, the
// attribute_not_exists condition on every row: a second commit of one
// aggregate version is refused by the row's own condition, whatever META says.
func (s *Store) stageOutbox(rows []OutboxRecord, taken func(string) error) ([]item, error) {
	out := make([]item, 0, len(rows))
	for _, row := range rows {
		if _, exists := s.get(row.PK, row.SK); exists {
			return nil, taken("an outbox row of that aggregate version is already stored")
		}
		out = append(out, outboxItem(row))
	}
	return out, nil
}

// --- source policies -----------------------------------------------------------

// LoadPolicy returns a policy, or a not-found error.
func (s *Store) LoadPolicy(ctx context.Context, scope sk.DataScope, id domain.SourcePolicyId) (*domain.SourcePolicy, error) {
	pk, err := PolicyPartitionKey(scope, id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	it, ok := s.get(pk.String(), keygrammar.Meta().String())
	if !ok || it.policy == nil {
		return nil, notFound("source policy")
	}
	s.recordRead(false, it.pk, it.sk)
	return fromPolicyRecord(scope, *it.policy)
}

func policyRef(scope sk.DataScope, p *domain.SourcePolicy) (aggregateRef, error) {
	pk, err := PolicyPartitionKey(scope, p.Id())
	if err != nil {
		return aggregateRef{}, err
	}
	return aggregateRef{kind: outboxPolicy, id: p.Id().String(), pk: pk, version: p.Version()}, nil
}

// CreatePolicy stores a new policy and one outbox row per event in one
// commit, only if none of its items exists yet.
func (s *Store) CreatePolicy(ctx context.Context, scope sk.DataScope, fences sk.Epochs, policy *domain.SourcePolicy, events []domain.Event) error {
	record, err := toPolicyRecord(scope, policy)
	if err != nil {
		return err
	}
	ref, err := policyRef(scope, policy)
	if err != nil {
		return err
	}
	rows, err := toOutboxRecords(scope, s.cell, fences, ref, 0, events)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.get(record.PK, record.SK); exists {
		return alreadyExists("a source policy with that id already exists in this scope")
	}
	staged, err := s.stageOutbox(rows, alreadyExists)
	if err != nil {
		return err
	}
	return s.commit(append([]item{policyItem(record)}, staged...)...)
}

// SavePolicy stores a changed policy and its outbox rows in one commit, only
// if the stored version still matches. The caller reloads and decides; it
// never retries blindly.
func (s *Store) SavePolicy(ctx context.Context, scope sk.DataScope, fences sk.Epochs, policy *domain.SourcePolicy, expected uint64, events []domain.Event) error {
	record, err := toPolicyRecord(scope, policy)
	if err != nil {
		return err
	}
	ref, err := policyRef(scope, policy)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.get(record.PK, record.SK)
	if !ok || existing.policy == nil {
		return notFound("source policy")
	}
	if existing.policy.Version != expected {
		return versionConflict("the stored source policy has moved on")
	}
	// The rows are rendered once the stored version is known to be the
	// expected one, so a stale caller hears a version conflict rather than a
	// complaint about its events.
	rows, err := toOutboxRecords(scope, s.cell, fences, ref, expected, events)
	if err != nil {
		return err
	}
	staged, err := s.stageOutbox(rows, versionConflict)
	if err != nil {
		return err
	}
	return s.commit(append([]item{policyItem(record)}, staged...)...)
}

func policyItem(rec policyRecord) item {
	return item{pk: rec.PK, sk: rec.SK, invPK: rec.INVPK, invSK: rec.INVSK, policy: &rec}
}

// ListPolicies returns a page of one tenant's policy summaries.
//
// A tenant-wide listing is a named query, never a base-table partition
// (ADR-0003 clause 2 as amended). It is answered by the clause 9 inventory
// index: every item's INVSK starts with its aggregate TYPE and id, so on
// DynamoDB this is a Query on each INVPK bucket with begins_with on the
// SOURCE_POLICY type, returning policies in id order. The cursor is the id of
// the last policy returned, never a key.
func (s *Store) ListPolicies(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.PolicyPage, error) {
	partitions, err := inventoryPartitions(scope)
	if err != nil {
		return application.PolicyPage{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	var found []*policyRecord
	for _, invPK := range partitions {
		for _, ref := range s.inventory[invPK] {
			it, ok := s.get(ref.pk, ref.sk)
			if ok && it.policy != nil && it.policy.SourcePolicyId > page.Cursor {
				found = append(found, it.policy)
			}
		}
	}
	sort.Slice(found, func(i, j int) bool { return found[i].SourcePolicyId < found[j].SourcePolicyId })

	out := application.PolicyPage{}
	for _, p := range found {
		if len(out.Items) == page.Limit {
			out.NextCursor = out.Items[len(out.Items)-1].Id
			break
		}
		out.Items = append(out.Items, application.PolicySummary{
			Id: p.SourcePolicyId, Key: p.Key, Method: p.Method, SourceType: p.SourceType, Language: p.Language,
			Enabled: p.Enabled, IsSubscription: p.DefinitionId != "", Version: p.Version,
		})
	}
	return out, nil
}

// --- runs ----------------------------------------------------------------------

// LoadRun satisfies AcquisitionRunRepository. It reads the run META item by
// exact key and its receipts from the same partition. The receipts are read
// because the run refuses a source item it already accepted, and that
// invariant spans them; they are bounded by domain.MaxBatchLimit. On DynamoDB
// this is a Query on the run partition with begins_with RECEIPT#, so the
// outbox rows beside them are not read.
func (s *Store) LoadRun(ctx context.Context, scope sk.DataScope, id domain.RunId) (*domain.AcquisitionRun, error) {
	pk, err := RunPartitionKey(scope, id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	meta, ok := s.get(pk.String(), keygrammar.Meta().String())
	if !ok || meta.run == nil {
		return nil, notFound("acquisition run")
	}
	s.recordRead(false, meta.pk, meta.sk)
	var children []receiptRecord
	for _, it := range s.partition(pk.String()) {
		if it.receipt != nil {
			s.recordRead(false, it.pk, it.sk)
			children = append(children, *it.receipt)
		}
	}
	return fromRunRecords(scope, *meta.run, children)
}

func runRef(scope sk.DataScope, r *domain.AcquisitionRun) (aggregateRef, error) {
	pk, err := RunPartitionKey(scope, r.Id())
	if err != nil {
		return aggregateRef{}, err
	}
	return aggregateRef{kind: outboxRun, id: r.Id().String(), pk: pk, version: r.Version()}, nil
}

// CreateRun satisfies AcquisitionRunRepository: the run, its receipts and one
// outbox row per event in one commit, only if none of them exists yet.
func (s *Store) CreateRun(ctx context.Context, scope sk.DataScope, fences sk.Epochs, run *domain.AcquisitionRun, events []domain.Event) error {
	meta, children, err := toRunRecords(scope, run)
	if err != nil {
		return err
	}
	ref, err := runRef(scope, run)
	if err != nil {
		return err
	}
	rows, err := toOutboxRecords(scope, s.cell, fences, ref, 0, events)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.get(meta.PK, meta.SK); exists {
		return alreadyExists("a run with that id already exists in this scope")
	}
	writes := []item{runItem(meta)}
	for _, child := range children {
		if _, exists := s.get(child.PK, child.SK); exists {
			return versionConflict("a receipt of that run is already stored")
		}
		writes = append(writes, receiptItem(child))
	}
	staged, err := s.stageOutbox(rows, alreadyExists)
	if err != nil {
		return err
	}
	return s.commit(append(writes, staged...)...)
}

// SaveRun satisfies AcquisitionRunRepository. It rewrites the META item under
// the expected version and adds only the receipts the stored run does not hold
// yet, each as a new child item that must not already exist
// (attribute_not_exists), with one new outbox row per event. A stored receipt
// is evidence of a read that happened, so a save that would drop or replace
// one is refused.
func (s *Store) SaveRun(ctx context.Context, scope sk.DataScope, fences sk.Epochs, run *domain.AcquisitionRun, expected uint64, events []domain.Event) error {
	meta, children, err := toRunRecords(scope, run)
	if err != nil {
		return err
	}
	ref, err := runRef(scope, run)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.get(meta.PK, meta.SK)
	if !ok || existing.run == nil {
		return notFound("acquisition run")
	}
	if existing.run.Version != expected {
		return versionConflict("the stored run has moved on")
	}
	stored := int(existing.run.ReceiptCount)
	if len(children) < stored {
		return &KeyError{detail: "a save would drop receipts the stored run holds"}
	}
	writes := []item{runItem(meta)}
	for i, child := range children {
		held, exists := s.get(child.PK, child.SK)
		if i < stored {
			if !exists || held.receipt == nil || held.receipt.RawItemId != child.RawItemId {
				return &KeyError{detail: "a save would replace a receipt the stored run holds"}
			}
			continue
		}
		if exists {
			return versionConflict("a receipt of that run is already stored")
		}
		writes = append(writes, receiptItem(child))
	}
	rows, err := toOutboxRecords(scope, s.cell, fences, ref, expected, events)
	if err != nil {
		return err
	}
	staged, err := s.stageOutbox(rows, versionConflict)
	if err != nil {
		return err
	}
	return s.commit(append(writes, staged...)...)
}

func runItem(rec runRecord) item {
	return item{pk: rec.PK, sk: rec.SK, invPK: rec.INVPK, invSK: rec.INVSK, run: &rec}
}

func receiptItem(rec receiptRecord) item {
	return item{pk: rec.PK, sk: rec.SK, invPK: rec.INVPK, invSK: rec.INVSK, receipt: &rec}
}

// --- commit --------------------------------------------------------------------

// commit writes one staged transaction under the lock the caller holds. That
// is the transactional outbox: the intent and the facts that announce it
// cannot diverge, because there is no second write to fail. The caller staged
// every item and checked every condition first, so a refused commit leaves no
// partial outbox; this checks the whole write stays inside clause 7's action
// budget and that every item, outbox rows included, carries its inventory
// attribute, and only then writes.
func (s *Store) commit(writes ...item) error {
	if len(writes) > maxTransactionItems {
		return &StorageError{Code: ErrOverBudget.Code, Detail: fmt.Sprintf("a write of %d items exceeds the %d-item transaction budget", len(writes), maxTransactionItems)}
	}
	for _, w := range writes {
		if w.invPK == "" {
			return &KeyError{detail: "a tenant-owned item was staged without its inventory attribute"}
		}
	}
	for _, w := range writes {
		s.put(w)
	}
	return nil
}

// --- the relay contract --------------------------------------------------------

// PendingOutbox reads one page of the worker-only pending outbox index: this
// store's cell, one time bucket, one fixed shard, in due order. It is what the
// relay reads, never a tenant-facing adapter, and it is not an application
// port.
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
			return PendingPage{}, fmt.Errorf("%w: the page cursor is not one this index issued", application.ErrInvalidCommand)
		}
	}
	limit := pendingLimit(req.Limit)

	s.mu.Lock()
	entries := make([]PendingIndexEntry, 0, 8)
	for key, entry := range s.pending[pk.String()] {
		if key > req.After {
			entries = append(entries, entry)
		}
	}
	s.mu.Unlock()
	sort.Slice(entries, func(i, j int) bool { return entries[i].OPSSK < entries[j].OPSSK })

	page := PendingPage{}
	for i, entry := range entries {
		if i == limit {
			page.NextCursor = entries[i-1].OPSSK
			break
		}
		s.recordRead(true, entry.OPSPK, entry.OPSSK)
		fact, err := toPendingFact(entry)
		if err != nil {
			return PendingPage{}, err
		}
		page.Facts = append(page.Facts, fact)
	}
	return page, nil
}

// tenantOutboxAddress renders one tenant row's keys. A platform key is
// refused: the tenant table holds no platform row.
func tenantOutboxAddress(scope sk.DataScope, key OutboxKey) (string, string, error) {
	if err := scope.Validate(); err != nil {
		return "", "", ErrUnscoped
	}
	if key.IsPlatform() {
		return "", "", &KeyError{detail: "the tenant table holds no platform outbox row"}
	}
	return key.address(scope)
}

// LoadPending strongly reads one outbox row under the scope a pending entry
// named and returns its message, exactly as the commit rendered it. It is the
// relay's scope revalidation: a row another tenant owns is not found here, a
// row whose stored identity or message disagrees with its key is refused, and
// a row that is no longer pending is ErrNotPending, so a relay that lost a
// race sends nothing.
func (s *Store) LoadPending(_ context.Context, scope sk.DataScope, key OutboxKey) (OutboxMessage, error) {
	pk, sortKey, err := tenantOutboxAddress(scope, key)
	if err != nil {
		return OutboxMessage{}, err
	}
	s.mu.Lock()
	it, ok := s.get(pk, sortKey)
	s.mu.Unlock()
	if !ok || it.outbox == nil {
		return OutboxMessage{}, notFound("outbox row")
	}
	s.recordRead(false, it.pk, it.sk)
	return checkPendingRow(scope, key, *it.outbox)
}

// MarkDispatched removes one row's pending attributes, conditional on the row
// still being pending: the model of an UpdateItem that REMOVEs OPSPK, OPSSK
// and nextAttemptAt under attribute_exists(OPSPK). A row that is not pending
// is ErrNotPending: another relay dispatched it, or it never carried a
// message. That is a conflict to record, never a reason to send again.
//
// Delivery stays at least once. A relay that sent a message and then failed
// here will find the row again and send it again, with the same event id; the
// consumer's inbox claim is what makes that harmless.
func (s *Store) MarkDispatched(_ context.Context, scope sk.DataScope, key OutboxKey) error {
	pk, sortKey, err := tenantOutboxAddress(scope, key)
	if err != nil {
		return err
	}
	tenant, err := tenantOf(scope)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	it, ok := s.get(pk, sortKey)
	if !ok || it.outbox == nil || it.outbox.TenantId != tenant.String() {
		return notFound("outbox row")
	}
	if !it.outbox.Pending() {
		return ErrNotPending
	}
	dispatched := *it.outbox
	dispatched.OPSPK, dispatched.OPSSK, dispatched.NextAttemptAt = "", "", ""
	s.put(outboxItem(dispatched))
	return nil
}

// PolicyOutbox reads the outbox rows of one policy in one scope, in version and
// ordinal order: a Query of the policy partition for SK beginning OUTBOX#. It
// is not a port; it lets a test or an operator read what a commit recorded.
func (s *Store) PolicyOutbox(_ context.Context, scope sk.DataScope, id domain.SourcePolicyId) ([]OutboxRecord, error) {
	pk, err := PolicyPartitionKey(scope, id)
	if err != nil {
		return nil, err
	}
	return s.outboxOf(pk.String()), nil
}

// RunOutbox reads the outbox rows of one run in one scope, in version and
// ordinal order.
func (s *Store) RunOutbox(_ context.Context, scope sk.DataScope, id domain.RunId) ([]OutboxRecord, error) {
	pk, err := RunPartitionKey(scope, id)
	if err != nil {
		return nil, err
	}
	return s.outboxOf(pk.String()), nil
}

func (s *Store) outboxOf(pk string) []OutboxRecord {
	s.mu.Lock()
	var rows []OutboxRecord
	for _, it := range s.partition(pk) {
		if it.outbox != nil {
			rows = append(rows, *it.outbox)
		}
	}
	s.mu.Unlock()
	for _, row := range rows {
		s.recordRead(false, row.PK, row.SK)
	}
	return rows
}

// PendingIndexRows returns every pending outbox index entry key,
// "OPSPK | OPSSK".
func (s *Store) PendingIndexRows() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, entries := range s.pending {
		for _, entry := range entries {
			out = append(out, entry.OPSPK+" | "+entry.OPSSK)
		}
	}
	sort.Strings(out)
	return out
}

// --- inventory -----------------------------------------------------------------

// InventoryItem is one entry of the clause 9 inventory index as a KEYS_ONLY
// projection: the index key and the base key it points at. Restore, export
// and offboarding enumerate a tenant through these without knowing any of
// this context's partition shapes.
type InventoryItem struct {
	INVPK, INVSK string
	PK, SK       string
}

// Inventory enumerates every inventory entry of one tenant, reading every
// fixed bucket of the scheme, in (INVPK, INVSK) order. It reads the index
// alone, never the base table, so it finds a receipt without listing runs.
// It refuses the platform scope, which has no inventory.
//
// Outbox rows are in it from DKP-13: they are tenant-owned base items like
// META and the receipts.
func (s *Store) Inventory(ctx context.Context, scope sk.DataScope) ([]InventoryItem, error) {
	partitions, err := inventoryPartitions(scope)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []InventoryItem
	for _, invPK := range partitions {
		for invSK, ref := range s.inventory[invPK] {
			out = append(out, InventoryItem{INVPK: invPK, INVSK: invSK, PK: ref.pk, SK: ref.sk})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].INVPK != out[j].INVPK {
			return out[i].INVPK < out[j].INVPK
		}
		return out[i].INVSK < out[j].INVSK
	})
	return out, nil
}

// Receipt reads the one receipt an inventory entry points at, by its exact
// base key. An entry that names no receipt, or another tenant's, is not found:
// the difference is never observable.
func (s *Store) Receipt(ctx context.Context, scope sk.DataScope, entry InventoryItem) (domain.RawItemReceipt, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return domain.RawItemReceipt{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	it, ok := s.get(entry.PK, entry.SK)
	if !ok || it.receipt == nil || it.receipt.TenantId != tenant.String() {
		return domain.RawItemReceipt{}, notFound("raw item receipt")
	}
	return fromReceiptRecord(scope, *it.receipt)
}

// Rows exposes the stored keys so a test can assert the layout directly. A key
// that is not scope-leading is visible here.
func (s *Store) Rows() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for pk, items := range s.items {
		for sortKey := range items {
			out = append(out, pk+" | "+sortKey)
		}
	}
	sort.Strings(out)
	return out
}
