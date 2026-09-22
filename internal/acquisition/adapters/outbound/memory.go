package outbound

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The in-memory store exists so the use cases and their isolation can be proven
// on a developer machine with no cloud credential. It stores records under the
// real keys rather than aggregates in a map, so the key layout is exercised by
// every test that touches it: a store that kept aggregates would prove nothing
// about the thing that actually separates tenants.

type row struct {
	pk, sk string
	policy *policyRecord
	run    *runRecord
	def    *definitionRecord
	outbox *OutboxRecord
}

func rowKey(pk, sk string) string { return pk + "\x00" + sk }

// Store is an in-memory implementation of every Acquisition port.
type Store struct {
	mu       sync.Mutex
	rows     map[string]row
	sequence uint64
}

// NewStore returns an empty store.
func NewStore() *Store { return &Store{rows: map[string]row{}} }

// One store holds the rows; three thin adapters satisfy the three ports. They
// are separate types because each port declares its own Load, and a single type
// cannot answer all three: the compiler asking which aggregate is the point.
type (
	// Policies satisfies SourcePolicyRepository.
	Policies struct{ store *Store }
	// Definitions satisfies PlatformSourceRepository.
	Definitions struct{ store *Store }
	// Runs satisfies AcquisitionRunRepository.
	Runs struct{ store *Store }
)

var (
	_ application.SourcePolicyRepository   = Policies{}
	_ application.PlatformSourceRepository = Definitions{}
	_ application.AcquisitionRunRepository = Runs{}
)

// Policies returns the source-policy port backed by this store.
func (s *Store) Policies() Policies { return Policies{store: s} }

// Definitions returns the platform-definition port backed by this store.
func (s *Store) Definitions() Definitions { return Definitions{store: s} }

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

func (d Definitions) Load(ctx context.Context, scope sk.DataScope, id domain.PlatformSourceDefinitionId) (*domain.PlatformSourceDefinition, error) {
	return d.store.LoadDefinition(ctx, scope, id)
}

func (d Definitions) List(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.DefinitionPage, error) {
	return d.store.ListDefinitions(ctx, scope, page)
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

// --- source policies -----------------------------------------------------------

// Load returns a policy, or a not-found error.
func (s *Store) LoadPolicy(ctx context.Context, scope sk.DataScope, id domain.SourcePolicyId) (*domain.SourcePolicy, error) {
	pk, err := PolicyPartitionKey(scope)
	if err != nil {
		return nil, err
	}
	sortKey, err := PolicySortKey(id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.rows[rowKey(pk, sortKey)]
	if !ok || r.policy == nil {
		return nil, notFound("source policy")
	}
	return fromPolicyRecord(scope, *r.policy)
}

// Create stores a new policy and its events atomically.
func (s *Store) CreatePolicy(ctx context.Context, scope sk.DataScope, policy *domain.SourcePolicy, events []domain.Event) error {
	record, err := toPolicyRecord(scope, policy)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.rows[rowKey(record.PK, record.SK)]; exists {
		return &application.Error{Code: application.CodeAlreadyExists, Detail: "a source policy with that id already exists in this scope"}
	}
	return s.commit(scope, events, row{pk: record.PK, sk: record.SK, policy: &record})
}

// Save stores a changed policy and its events atomically, only if the stored
// version still matches. The caller reloads and decides; it never retries
// blindly.
func (s *Store) SavePolicy(ctx context.Context, scope sk.DataScope, policy *domain.SourcePolicy, expected uint64, events []domain.Event) error {
	record, err := toPolicyRecord(scope, policy)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.rows[rowKey(record.PK, record.SK)]
	if !ok || existing.policy == nil {
		return notFound("source policy")
	}
	if existing.policy.Version != expected {
		return &application.Error{Code: application.CodeVersionConflict, Detail: "the stored source policy has moved on"}
	}
	return s.commit(scope, events, row{pk: record.PK, sk: record.SK, policy: &record})
}

// List returns a page of policy summaries for one tenant.
func (s *Store) ListPolicies(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.PolicyPage, error) {
	pk, err := PolicyPartitionKey(scope)
	if err != nil {
		return application.PolicyPage{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	var keys []string
	for k, r := range s.rows {
		if r.pk == pk && r.policy != nil && strings.Compare(r.sk, page.Cursor) > 0 {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return s.rows[keys[i]].sk < s.rows[keys[j]].sk })

	out := application.PolicyPage{}
	for _, k := range keys {
		if len(out.Items) == page.Limit {
			out.NextCursor = s.rows[keys[len(out.Items)-1]].sk
			break
		}
		p := s.rows[k].policy
		out.Items = append(out.Items, application.PolicySummary{
			Id: p.SourcePolicyId, Key: p.Key, Method: p.Method, SourceType: p.SourceType,
			Enabled: p.Enabled, IsSubscription: p.DefinitionId != "", Version: p.Version,
		})
	}
	return out, nil
}

// --- platform definitions ------------------------------------------------------

// PutDefinition stores a platform definition. It is separate from the ports
// because defining one is platform administration, which this context does not
// yet expose as a route.
func (s *Store) PutDefinition(scope sk.DataScope, d *domain.PlatformSourceDefinition) error {
	record, err := toDefinitionRecord(scope, d)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows[rowKey(record.PK, record.SK)] = row{pk: record.PK, sk: record.SK, def: &record}
	return nil
}

// LoadDefinition satisfies PlatformSourceRepository.
func (s *Store) LoadDefinition(ctx context.Context, scope sk.DataScope, id domain.PlatformSourceDefinitionId) (*domain.PlatformSourceDefinition, error) {
	pk, err := DefinitionPartitionKey(scope)
	if err != nil {
		return nil, err
	}
	sortKey, err := DefinitionSortKey(id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.rows[rowKey(pk, sortKey)]
	if !ok || r.def == nil {
		return nil, notFound("platform source definition")
	}
	return fromDefinitionRecord(scope, *r.def)
}

// ListDefinitions satisfies PlatformSourceRepository. The partition is the
// platform's, so a tenant scope is refused at the key and reads nothing.
func (s *Store) ListDefinitions(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.DefinitionPage, error) {
	pk, err := DefinitionPartitionKey(scope)
	if err != nil {
		return application.DefinitionPage{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	var keys []string
	for k, r := range s.rows {
		if r.pk == pk && r.def != nil && strings.Compare(r.sk, page.Cursor) > 0 {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return s.rows[keys[i]].sk < s.rows[keys[j]].sk })

	out := application.DefinitionPage{}
	for _, k := range keys {
		if len(out.Items) == page.Limit {
			out.NextCursor = s.rows[keys[len(out.Items)-1]].sk
			break
		}
		d, err := fromDefinitionRecord(scope, *s.rows[k].def)
		if err != nil {
			return application.DefinitionPage{}, err
		}
		out.Items = append(out.Items, application.DefinitionSummary{
			Id: d.Id().String(), Key: d.Key().String(), Method: d.Method().String(), Endpoint: d.Endpoint().String(),
			SourceType: d.SourceType().String(), Enabled: d.Enabled(), Version: d.Version(),
		})
	}
	return out, nil
}

// --- runs ----------------------------------------------------------------------

// LoadRun satisfies AcquisitionRunRepository.
func (s *Store) LoadRun(ctx context.Context, scope sk.DataScope, id domain.RunId) (*domain.AcquisitionRun, error) {
	pk, err := PolicyPartitionKey(scope)
	if err != nil {
		return nil, err
	}
	sortKey, err := RunSortKey(id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.rows[rowKey(pk, sortKey)]
	if !ok || r.run == nil {
		return nil, notFound("acquisition run")
	}
	return fromRunRecord(scope, *r.run)
}

// CreateRun satisfies AcquisitionRunRepository.
func (s *Store) CreateRun(ctx context.Context, scope sk.DataScope, run *domain.AcquisitionRun, events []domain.Event) error {
	record, err := toRunRecord(scope, run)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.rows[rowKey(record.PK, record.SK)]; exists {
		return &application.Error{Code: application.CodeAlreadyExists, Detail: "a run with that id already exists in this scope"}
	}
	return s.commit(scope, events, row{pk: record.PK, sk: record.SK, run: &record})
}

// SaveRun satisfies AcquisitionRunRepository.
func (s *Store) SaveRun(ctx context.Context, scope sk.DataScope, run *domain.AcquisitionRun, expected uint64, events []domain.Event) error {
	record, err := toRunRecord(scope, run)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.rows[rowKey(record.PK, record.SK)]
	if !ok || existing.run == nil {
		return notFound("acquisition run")
	}
	if existing.run.Version != expected {
		return &application.Error{Code: application.CodeVersionConflict, Detail: "the stored run has moved on"}
	}
	return s.commit(scope, events, row{pk: record.PK, sk: record.SK, run: &record})
}

// --- outbox --------------------------------------------------------------------

// commit writes the aggregate row and its events under one lock. That is the
// transactional outbox: the intent and the fact that announces it cannot
// diverge, because there is no second write to fail.
func (s *Store) commit(scope sk.DataScope, events []domain.Event, r row) error {
	pending := make([]row, 0, len(events))
	for _, e := range events {
		if !e.Scope().Equal(scope) {
			return &KeyError{detail: "an event was committed under a scope it does not belong to"}
		}
		s.sequence++
		record, err := toOutboxRecord(scope, s.sequence, e)
		if err != nil {
			return err
		}
		pending = append(pending, row{pk: record.PK, sk: record.SK, outbox: &record})
	}
	s.rows[rowKey(r.pk, r.sk)] = r
	for _, p := range pending {
		s.rows[rowKey(p.pk, p.sk)] = p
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
	for _, r := range s.rows {
		if r.pk == pk && r.outbox != nil && !r.outbox.Delivered {
			out = append(out, *r.outbox)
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
	r, ok := s.rows[rowKey(pk, sortKey)]
	if !ok || r.outbox == nil {
		return notFound("outbox row")
	}
	r.outbox.Delivered = true
	s.rows[rowKey(pk, sortKey)] = r
	return nil
}

// Rows exposes the stored keys so a test can assert the layout directly. A key
// that is not tenant-leading is visible here.
func (s *Store) Rows() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.rows))
	for _, r := range s.rows {
		out = append(out, r.pk+" | "+r.sk)
	}
	sort.Strings(out)
	return out
}

var _ = time.Time{}
