// Package outbound implements the Workflow operations ports: key construction,
// records, the idempotency claim, the runs listing, the inventory index and
// the transactional outbox.
package outbound

import (
	"context"
	"sort"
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

// Store is an in-memory implementation of the Workflow operations port.
//
// It stores records under the real keys rather than aggregates in a map, and
// answers listings and inventory reads from the index attributes the records
// carry rather than from the base keys, so the key layout is exercised by
// every test that touches it.
type Store struct {
	mu       sync.Mutex
	items    map[string]item
	sequence uint64
}

// NewStore returns an empty store.
func NewStore() *Store { return &Store{items: map[string]item{}} }

var _ application.PipelineRunRepository = (*Store)(nil)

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
	defer s.mu.Unlock()
	found, ok := s.items[itemKey(pk.String(), keygrammar.Meta().String())]
	if !ok || found.run == nil {
		return nil, notFound()
	}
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

// Create writes the run's META item, its idempotency claim and its facts in
// one commit, each item conditional on not existing. The claim is what a
// second request with the same key collides on. Both items are built before
// anything is written, so a refused build writes nothing.
func (s *Store) Create(ctx context.Context, scope sk.DataScope, run *domain.PipelineRun, fingerprint domain.RequestFingerprint, events []domain.Event) error {
	record, err := toRunRecord(scope, run)
	if err != nil {
		return err
	}
	claim, err := toClaimRecord(scope, run, fingerprint)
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
	if err := s.appendOutbox(scope, events); err != nil {
		return err
	}
	s.items[itemKey(record.PK, record.SK)] = runItem(record)
	s.items[itemKey(claim.PK, claim.SK)] = claimItem(claim)
	return nil
}

// Save replaces the run's META item conditional on the version the caller read.
func (s *Store) Save(ctx context.Context, scope sk.DataScope, run *domain.PipelineRun, expected uint64, events []domain.Event) error {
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
	if err := s.appendOutbox(scope, events); err != nil {
		return err
	}
	s.items[itemKey(record.PK, record.SK)] = runItem(record)
	return nil
}

// List pages a tenant's runs through the runs index: every bucket of the
// scheme, merged in sort-key order, which is start time and then run id. The
// cursor is the last row's index sort key; it is plain text until DKP-17 signs
// cursors at the inbound adapter.
func (s *Store) List(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.RunPage, error) {
	partitions, err := runsIndexPartitions(scope)
	if err != nil {
		return application.RunPage{}, err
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
		record := row.run
		out.Items = append(out.Items, application.RunSummary{
			RunId: record.RunId, IdempotencyKey: record.IdempotencyKey,
			State: record.State, Stage: record.Stage, Attempts: record.Attempts[record.Stage],
			NeedsAPerson: record.State == domain.StateAwaitingReview.String(), Version: record.Version,
		})
	}
	return out, nil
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
// The legacy outbox rows are not in it until DKP-11 re-keys them (outbox.go).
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
