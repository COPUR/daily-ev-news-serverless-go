package outbound

import (
	"context"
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
// policies, runs, their receipts and the outbox, and nothing platform-owned:
// platform source definitions live in ReferenceStore, the model of the
// separately permissioned acquisition-reference table (DATA-13, DKB-11), and no
// method here can reach one.
//
// It models three DynamoDB behaviours the keys rely on. Items are grouped by
// partition, so a read is an exact key or one partition. The clause 9
// inventory is a separate index maintained on every write and enumerated by
// INVPK alone. A commit is one single-scope transaction, staged completely
// before anything is written and bounded by ADR-0003 clause 7's action budget.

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
	mu        sync.Mutex
	items     map[string]map[string]item    // PK, then SK
	inventory map[string]map[string]baseKey // INVPK, then INVSK
	sequence  uint64
}

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{items: map[string]map[string]item{}, inventory: map[string]map[string]baseKey{}}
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

func (p Policies) Create(ctx context.Context, scope sk.DataScope, policy *domain.SourcePolicy, events []domain.Event) error {
	return p.store.CreatePolicy(ctx, scope, policy, events)
}

func (p Policies) Save(ctx context.Context, scope sk.DataScope, policy *domain.SourcePolicy, expected uint64, events []domain.Event) error {
	return p.store.SavePolicy(ctx, scope, policy, expected, events)
}

func (p Policies) List(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.PolicyPage, error) {
	return p.store.ListPolicies(ctx, scope, page)
}

func (r Runs) Load(ctx context.Context, scope sk.DataScope, id domain.RunId) (*domain.AcquisitionRun, error) {
	return r.store.LoadRun(ctx, scope, id)
}

func (r Runs) Create(ctx context.Context, scope sk.DataScope, run *domain.AcquisitionRun, events []domain.Event) error {
	return r.store.CreateRun(ctx, scope, run, events)
}

func (r Runs) Save(ctx context.Context, scope sk.DataScope, run *domain.AcquisitionRun, expected uint64, events []domain.Event) error {
	return r.store.SaveRun(ctx, scope, run, expected, events)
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

// --- table primitives (the caller holds the lock) ----------------------------

func (s *Store) get(pk, sortKey string) (item, bool) {
	it, ok := s.items[pk][sortKey]
	return it, ok
}

// put writes one item and keeps the inventory index in step with it, the way
// DynamoDB maintains a GSI from the item attributes.
func (s *Store) put(it item) {
	if previous, ok := s.get(it.pk, it.sk); ok && previous.invPK != "" {
		delete(s.inventory[previous.invPK], previous.invSK)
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
	return fromPolicyRecord(scope, *it.policy)
}

// CreatePolicy stores a new policy and its events atomically.
func (s *Store) CreatePolicy(ctx context.Context, scope sk.DataScope, policy *domain.SourcePolicy, events []domain.Event) error {
	record, err := toPolicyRecord(scope, policy)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.get(record.PK, record.SK); exists {
		return &application.Error{Code: application.CodeAlreadyExists, Detail: "a source policy with that id already exists in this scope"}
	}
	return s.commit(scope, events, policyItem(record))
}

// SavePolicy stores a changed policy and its events atomically, only if the
// stored version still matches. The caller reloads and decides; it never
// retries blindly.
func (s *Store) SavePolicy(ctx context.Context, scope sk.DataScope, policy *domain.SourcePolicy, expected uint64, events []domain.Event) error {
	record, err := toPolicyRecord(scope, policy)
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
		return &application.Error{Code: application.CodeVersionConflict, Detail: "the stored source policy has moved on"}
	}
	return s.commit(scope, events, policyItem(record))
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
			Id: p.SourcePolicyId, Key: p.Key, Method: p.Method, SourceType: p.SourceType,
			Enabled: p.Enabled, IsSubscription: p.DefinitionId != "", Version: p.Version,
		})
	}
	return out, nil
}

// --- runs ----------------------------------------------------------------------

// LoadRun satisfies AcquisitionRunRepository. It reads the run META item by
// exact key and its receipts from the same partition. The receipts are read
// because the run refuses a source item it already accepted, and that
// invariant spans them; they are bounded by domain.MaxBatchLimit.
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
	var children []receiptRecord
	for _, it := range s.partition(pk.String()) {
		if it.receipt != nil {
			children = append(children, *it.receipt)
		}
	}
	return fromRunRecords(scope, *meta.run, children)
}

// CreateRun satisfies AcquisitionRunRepository.
func (s *Store) CreateRun(ctx context.Context, scope sk.DataScope, run *domain.AcquisitionRun, events []domain.Event) error {
	meta, children, err := toRunRecords(scope, run)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.get(meta.PK, meta.SK); exists {
		return &application.Error{Code: application.CodeAlreadyExists, Detail: "a run with that id already exists in this scope"}
	}
	writes := []item{runItem(meta)}
	for _, child := range children {
		if _, exists := s.get(child.PK, child.SK); exists {
			return &application.Error{Code: application.CodeVersionConflict, Detail: "a receipt of that run is already stored"}
		}
		writes = append(writes, receiptItem(child))
	}
	return s.commit(scope, events, writes...)
}

// SaveRun satisfies AcquisitionRunRepository. It rewrites the META item under
// the expected version and adds only the receipts the stored run does not hold
// yet, each as a new child item that must not already exist
// (attribute_not_exists). A stored receipt is evidence of a read that
// happened, so a save that would drop or replace one is refused.
func (s *Store) SaveRun(ctx context.Context, scope sk.DataScope, run *domain.AcquisitionRun, expected uint64, events []domain.Event) error {
	meta, children, err := toRunRecords(scope, run)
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
		return &application.Error{Code: application.CodeVersionConflict, Detail: "the stored run has moved on"}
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
			return &application.Error{Code: application.CodeVersionConflict, Detail: "a receipt of that run is already stored"}
		}
		writes = append(writes, receiptItem(child))
	}
	return s.commit(scope, events, writes...)
}

func runItem(rec runRecord) item {
	return item{pk: rec.PK, sk: rec.SK, invPK: rec.INVPK, invSK: rec.INVSK, run: &rec}
}

func receiptItem(rec receiptRecord) item {
	return item{pk: rec.PK, sk: rec.SK, invPK: rec.INVPK, invSK: rec.INVSK, receipt: &rec}
}

// --- commit and outbox ---------------------------------------------------------

// commit writes the aggregate items and their events under one lock. That is
// the transactional outbox: the intent and the fact that announces it cannot
// diverge, because there is no second write to fail. Everything is staged and
// checked before anything is written, so a refused commit leaves no partial
// outbox, and the whole write stays inside clause 7's action budget.
func (s *Store) commit(scope sk.DataScope, events []domain.Event, writes ...item) error {
	if len(writes)+len(events) > maxTransactionItems {
		return &KeyError{detail: "a commit exceeds the transaction action budget"}
	}
	for _, w := range writes {
		if w.invPK == "" {
			return &KeyError{detail: "a tenant-owned item was staged without its inventory attribute"}
		}
	}
	pending := make([]item, 0, len(events))
	sequence := s.sequence
	for _, e := range events {
		if !e.Scope().Equal(scope) {
			return &KeyError{detail: "an event was committed under a scope it does not belong to"}
		}
		sequence++
		record, err := toOutboxRecord(scope, sequence, e)
		if err != nil {
			return err
		}
		pending = append(pending, item{pk: record.PK, sk: record.SK, outbox: &record})
	}
	s.sequence = sequence
	for _, w := range writes {
		s.put(w)
	}
	for _, p := range pending {
		s.put(p)
	}
	return nil
}

// PendingOutbox returns one scope's undelivered facts in order.
func (s *Store) PendingOutbox(scope sk.DataScope) ([]OutboxRecord, error) {
	pk, err := OutboxPartitionKey(scope)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []OutboxRecord
	for _, it := range s.items[pk] {
		if it.outbox != nil && !it.outbox.Delivered {
			out = append(out, *it.outbox)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Sequence < out[j].Sequence })
	return out, nil
}

// MarkDelivered records that a fact reached the bus.
func (s *Store) MarkDelivered(scope sk.DataScope, sortKey string) error {
	pk, err := OutboxPartitionKey(scope)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	it, ok := s.get(pk, sortKey)
	if !ok || it.outbox == nil {
		return notFound("outbox row")
	}
	delivered := *it.outbox
	delivered.Delivered = true
	it.outbox = &delivered
	s.put(it)
	return nil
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
// Outbox rows are not in it yet: their legacy keys are not rendered by
// keygrammar, so they carry no inventory attribute until DKP-13.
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
