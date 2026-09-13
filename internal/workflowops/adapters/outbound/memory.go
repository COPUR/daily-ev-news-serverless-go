// Package outbound implements the Workflow operations ports: key construction,
// records, the idempotency index and the transactional outbox.
package outbound

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

// The single-table layout. Every partition is tenant-leading: the tenant is
// part of the identity of the row, so a query that forgets the scope cannot be
// written.
//
//	runs    PK = TENANT#<tenantId>#WORKFLOW         SK = RUN#<runId>
//	keys    PK = TENANT#<tenantId>#WORKFLOW#KEY     SK = KEY#<idempotencyKey>
//	outbox  PK = TENANT#<tenantId>#WORKFLOW#OUTBOX  SK = SEQ#<020d>#<eventName>
//
// The key row is what makes the whole context idempotent. It is written in the
// same commit as the run, so two requests carrying one key cannot both create a
// run: the second collides on a row that already exists.
const (
	contextPrefix = "#WORKFLOW"
	keyPrefix     = "#KEY"
	outboxPrefix  = "#OUTBOX"
	schemaVersion = 1
)

// ErrUnscoped is returned by every key builder handed a scope nobody set.
var ErrUnscoped = &KeyError{detail: "no usable data scope was supplied to a key builder"}

// KeyError is a typed key-construction failure.
type KeyError struct{ detail string }

func (e *KeyError) Error() string { return "workflow_key_unscoped: " + e.detail }
func (e *KeyError) Is(target error) bool {
	_, ok := target.(*KeyError)
	return ok
}

func scopeToken(scope sk.DataScope) (string, error) {
	if err := scope.Validate(); err != nil {
		return "", ErrUnscoped
	}
	if !scope.IsTenant() {
		return "", &KeyError{detail: "pipeline runs are tenant-owned; the platform scope has no workflow partition"}
	}
	return scope.String() + contextPrefix, nil
}

// RunPartitionKey is the partition a tenant's runs share.
func RunPartitionKey(scope sk.DataScope) (string, error) { return scopeToken(scope) }

// RunSortKey is the sort key for one run.
func RunSortKey(id domain.RunId) (string, error) {
	if id.IsZero() {
		return "", &KeyError{detail: "a run sort key needs a run id"}
	}
	return "RUN#" + id.String(), nil
}

// KeyPartitionKey is the partition a tenant's idempotency keys share.
func KeyPartitionKey(scope sk.DataScope) (string, error) {
	token, err := scopeToken(scope)
	if err != nil {
		return "", err
	}
	return token + keyPrefix, nil
}

// KeySortKey addresses one idempotency key. Keys are per tenant, so two tenants
// using the same key are two runs.
func KeySortKey(key domain.IdempotencyKey) (string, error) {
	if key.IsZero() {
		return "", &KeyError{detail: "an idempotency row needs a key"}
	}
	return "KEY#" + key.String(), nil
}

// OutboxPartitionKey is the outbox partition for a scope.
func OutboxPartitionKey(scope sk.DataScope) (string, error) {
	token, err := scopeToken(scope)
	if err != nil {
		return "", err
	}
	return token + outboxPrefix, nil
}

// OutboxSortKey orders a scope's pending facts, zero-padded so lexical order is
// chronological order.
func OutboxSortKey(sequence uint64, eventName string) (string, error) {
	if eventName == "" {
		return "", &KeyError{detail: "an outbox sort key needs an event name"}
	}
	return fmt.Sprintf("SEQ#%020d#%s", sequence, eventName), nil
}

type runRecord struct {
	SchemaVersion  int
	TenantId       string
	RunId          string
	IdempotencyKey string
	State          string
	Stage          string
	Attempts       map[string]uint32
	Reason         string
	EndedBy        string
	Version        uint64
	StartedAt      time.Time
	UpdatedAt      time.Time
}

// OutboxRecord is one fact awaiting relay, committed with the change that made
// it true.
//
// Event is the domain event the row announces, carried in memory only. A durable
// outbox stores the rendered envelope and payload at commit time instead; that
// belongs with the storage adapter (ADR-0003/0004, ADR-0026).
type OutboxRecord struct {
	Event         domain.Event
	SchemaVersion int
	TenantId      string
	Sequence      uint64
	EventName     string
	AggregateId   string
	Version       uint64
	OccurredAt    time.Time
}

type row struct {
	pk, sk string
	run    *runRecord
	keyFor *string
	outbox *OutboxRecord
}

func rowKey(pk, sk string) string { return pk + "\x00" + sk }

// Store is an in-memory implementation of the Workflow operations port.
//
// It stores records under the real keys rather than aggregates in a map, so the
// key layout is exercised by every test that touches it.
type Store struct {
	mu       sync.Mutex
	rows     map[string]row
	sequence uint64
}

// NewStore returns an empty store.
func NewStore() *Store { return &Store{rows: map[string]row{}} }

var _ application.PipelineRunRepository = (*Store)(nil)

func notFound() error {
	return &application.Error{Code: application.CodeNotFound, Detail: "no pipeline run with that id in this scope"}
}

func tenantOf(scope sk.DataScope) (string, error) {
	id, ok := scope.TenantId()
	if !ok {
		return "", ErrUnscoped
	}
	return id.String(), nil
}

func toRecord(scope sk.DataScope, run *domain.PipelineRun) (runRecord, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return runRecord{}, err
	}
	attempts := make(map[string]uint32, len(run.AttemptsByStage()))
	for stage, n := range run.AttemptsByStage() {
		attempts[stage.String()] = n
	}
	return runRecord{
		SchemaVersion: schemaVersion, TenantId: tenant, RunId: run.Id().String(),
		IdempotencyKey: run.Key().String(), State: run.State().String(), Stage: run.Stage().String(),
		Attempts: attempts, Reason: run.Reason(), EndedBy: run.EndedBy(), Version: run.Version(),
		StartedAt: run.StartedAt(), UpdatedAt: run.UpdatedAt(),
	}, nil
}

func fromRecord(scope sk.DataScope, r runRecord) (*domain.PipelineRun, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return nil, err
	}
	if r.TenantId != tenant {
		return nil, &KeyError{detail: "a stored run names a different tenant than the scope it was read under"}
	}
	id, err := domain.ParseRunId(r.RunId)
	if err != nil {
		return nil, err
	}
	key, err := domain.ParseIdempotencyKey(r.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	state, err := domain.ParseRunState(r.State)
	if err != nil {
		return nil, err
	}
	stage, err := domain.ParseStage(r.Stage)
	if err != nil {
		return nil, err
	}
	attempts := make(map[domain.Stage]uint32, len(r.Attempts))
	for raw, n := range r.Attempts {
		s, err := domain.ParseStage(raw)
		if err != nil {
			return nil, err
		}
		attempts[s] = n
	}
	return domain.RehydrateRun(scope, id, key, state, stage, attempts, r.Reason, r.EndedBy, r.Version, r.StartedAt, r.UpdatedAt)
}

func (s *Store) Load(ctx context.Context, scope sk.DataScope, id domain.RunId) (*domain.PipelineRun, error) {
	pk, err := RunPartitionKey(scope)
	if err != nil {
		return nil, err
	}
	sortKey, err := RunSortKey(id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	found, ok := s.rows[rowKey(pk, sortKey)]
	if !ok || found.run == nil {
		return nil, notFound()
	}
	return fromRecord(scope, *found.run)
}

// LoadByKey answers the idempotency question from the key row rather than by
// scanning the runs: a scan would be a different answer under concurrency.
func (s *Store) LoadByKey(ctx context.Context, scope sk.DataScope, key domain.IdempotencyKey) (*domain.PipelineRun, error) {
	keyPk, err := KeyPartitionKey(scope)
	if err != nil {
		return nil, err
	}
	keySk, err := KeySortKey(key)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	found, ok := s.rows[rowKey(keyPk, keySk)]
	s.mu.Unlock()
	if !ok || found.keyFor == nil {
		return nil, notFound()
	}
	id, err := domain.ParseRunId(*found.keyFor)
	if err != nil {
		return nil, err
	}
	return s.Load(ctx, scope, id)
}

// Create writes the run, its idempotency key row and its facts in one commit.
// The key row is what a second request with the same key collides on.
func (s *Store) Create(ctx context.Context, scope sk.DataScope, run *domain.PipelineRun, events []domain.Event) error {
	pk, err := RunPartitionKey(scope)
	if err != nil {
		return err
	}
	sortKey, err := RunSortKey(run.Id())
	if err != nil {
		return err
	}
	keyPk, err := KeyPartitionKey(scope)
	if err != nil {
		return err
	}
	keySk, err := KeySortKey(run.Key())
	if err != nil {
		return err
	}
	record, err := toRecord(scope, run)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.rows[rowKey(pk, sortKey)]; exists {
		return &application.Error{Code: application.CodeAlreadyExists, Detail: "a run with that id already exists in this scope"}
	}
	if _, exists := s.rows[rowKey(keyPk, keySk)]; exists {
		return &application.Error{Code: application.CodeAlreadyExists, Detail: "a run with that idempotency key already exists in this scope"}
	}
	if err := s.appendOutbox(scope, events); err != nil {
		return err
	}
	owner := run.Id().String()
	s.rows[rowKey(pk, sortKey)] = row{pk: pk, sk: sortKey, run: &record}
	s.rows[rowKey(keyPk, keySk)] = row{pk: keyPk, sk: keySk, keyFor: &owner}
	return nil
}

func (s *Store) Save(ctx context.Context, scope sk.DataScope, run *domain.PipelineRun, expected uint64, events []domain.Event) error {
	pk, err := RunPartitionKey(scope)
	if err != nil {
		return err
	}
	sortKey, err := RunSortKey(run.Id())
	if err != nil {
		return err
	}
	record, err := toRecord(scope, run)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.rows[rowKey(pk, sortKey)]
	if !ok || existing.run == nil {
		return notFound()
	}
	if existing.run.Version != expected {
		return &application.Error{Code: application.CodeVersionConflict, Detail: "the stored run moved on since it was read"}
	}
	if err := s.appendOutbox(scope, events); err != nil {
		return err
	}
	s.rows[rowKey(pk, sortKey)] = row{pk: pk, sk: sortKey, run: &record}
	return nil
}

func (s *Store) List(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.RunPage, error) {
	pk, err := RunPartitionKey(scope)
	if err != nil {
		return application.RunPage{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	keys := make([]string, 0, len(s.rows))
	for key, r := range s.rows {
		if r.pk == pk && r.run != nil && r.sk > page.Cursor {
			keys = append(keys, key)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return s.rows[keys[i]].sk < s.rows[keys[j]].sk })

	out := application.RunPage{}
	for _, key := range keys {
		if len(out.Items) == page.Limit {
			out.NextCursor = s.rows[keys[len(out.Items)-1]].sk
			break
		}
		record := s.rows[key].run
		out.Items = append(out.Items, application.RunSummary{
			RunId: record.RunId, IdempotencyKey: record.IdempotencyKey,
			State: record.State, Stage: record.Stage, Attempts: record.Attempts[record.Stage],
			NeedsAPerson: record.State == domain.StateAwaitingReview.String(), Version: record.Version,
		})
	}
	return out, nil
}

// appendOutbox writes the facts in the same critical section as the aggregate.
// The caller holds the lock.
func (s *Store) appendOutbox(scope sk.DataScope, events []domain.Event) error {
	pk, err := OutboxPartitionKey(scope)
	if err != nil {
		return err
	}
	tenant, err := tenantOf(scope)
	if err != nil {
		return err
	}
	for _, e := range events {
		if !e.Scope().Equal(scope) {
			return &KeyError{detail: "a fact belonging to another scope cannot be written to this outbox"}
		}
		s.sequence++
		sortKey, err := OutboxSortKey(s.sequence, e.EventName())
		if err != nil {
			return err
		}
		record := OutboxRecord{
			Event: e, SchemaVersion: schemaVersion, TenantId: tenant, Sequence: s.sequence,
			EventName: e.EventName(), AggregateId: e.AggregateId(),
			Version: e.AggregateVersion(), OccurredAt: e.OccurredAt(),
		}
		s.rows[rowKey(pk, sortKey)] = row{pk: pk, sk: sortKey, outbox: &record}
	}
	return nil
}

// PendingFacts returns one scope's outbox in sequence order.
func (s *Store) PendingFacts(scope sk.DataScope) ([]OutboxRecord, error) {
	pk, err := OutboxPartitionKey(scope)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]OutboxRecord, 0)
	for _, r := range s.rows {
		if r.pk == pk && r.outbox != nil {
			out = append(out, *r.outbox)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Sequence < out[j].Sequence })
	return out, nil
}
