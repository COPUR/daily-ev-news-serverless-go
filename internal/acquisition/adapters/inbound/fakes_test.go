package inbound_test

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The three Acquisition ports, satisfied in memory for these tests.
//
// They live here rather than being borrowed from adapters/outbound because
// tools/archcheck applies the layer table to _test.go files as well: an inbound
// adapter's tests may not import the outbound store, and the integration
// position under test/ that Content uses for the same purpose is not this
// slice's to create. Every row is keyed by the scope it was written under, so
// the isolation tests below measure the adapter and the use case, not a store
// that happened to keep one map per tenant.

type policyRow struct {
	scope  sk.DataScope
	policy *domain.SourcePolicy
}

type runRow struct {
	scope sk.DataScope
	run   *domain.AcquisitionRun
}

type fakeStore struct {
	mu       sync.Mutex
	policies map[string]policyRow
	defs     map[string]*domain.PlatformSourceDefinition
	runs     map[string]runRow
	events   int
	// fail, when set, is what every port call returns. It stands in for a
	// store that is unreachable, which is the one failure a caller did not
	// cause and must see as internal_error.
	fail error
}

func newFakeStore() *fakeStore {
	return &fakeStore{policies: map[string]policyRow{}, defs: map[string]*domain.PlatformSourceDefinition{}, runs: map[string]runRow{}}
}

type (
	fakePolicies    struct{ s *fakeStore }
	fakeDefinitions struct{ s *fakeStore }
	fakeRuns        struct{ s *fakeStore }
)

var (
	_ application.SourcePolicyRepository   = fakePolicies{}
	_ application.PlatformSourceRepository = fakeDefinitions{}
	_ application.AcquisitionRunRepository = fakeRuns{}
)

func (s *fakeStore) policyPort() fakePolicies        { return fakePolicies{s: s} }
func (s *fakeStore) definitionPort() fakeDefinitions { return fakeDefinitions{s: s} }
func (s *fakeStore) runPort() fakeRuns               { return fakeRuns{s: s} }

func rowKey(scope sk.DataScope, id string) string { return scope.String() + "|" + id }

func notFound(what string) error {
	return &application.Error{Code: application.CodeNotFound, Detail: "no " + what + " with that id in this scope"}
}

// The clones go through the domain's own rehydration, so a loaded aggregate is
// a separate value: a use case that mutates it and then fails to save leaves
// the stored row untouched, exactly as a real store would.

func clonePolicy(p *domain.SourcePolicy) (*domain.SourcePolicy, error) {
	return domain.RehydrateSourcePolicy(
		p.Scope(), p.Id(), p.Key(), p.Method(), p.Endpoint(), p.SourceType(), p.Compliance(),
		p.Subscription(), p.Enabled(), p.Version(), p.CreatedAt(), p.UpdatedAt(),
	)
}

func cloneRun(r *domain.AcquisitionRun) (*domain.AcquisitionRun, error) {
	return domain.RehydrateRun(
		r.Scope(), r.Id(), r.PolicyId(), r.PolicyVersion(), r.State(), r.BatchLimit(),
		r.Receipts(), r.TerminalReason(), r.Version(), r.AcceptedAt(), r.UpdatedAt(),
	)
}

func cloneDefinition(d *domain.PlatformSourceDefinition) (*domain.PlatformSourceDefinition, error) {
	return domain.RehydratePlatformSourceDefinition(
		d.Scope(), d.Id(), d.Key(), d.Method(), d.Endpoint(), d.SourceType(), d.Compliance(),
		d.Enabled(), d.Version(), d.CreatedAt(), d.UpdatedAt(),
	)
}

// --- source policies -----------------------------------------------------------

func (p fakePolicies) Load(_ context.Context, scope sk.DataScope, id domain.SourcePolicyId) (*domain.SourcePolicy, error) {
	s := p.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return nil, s.fail
	}
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	row, ok := s.policies[rowKey(scope, id.String())]
	if !ok || !row.scope.Equal(scope) {
		return nil, notFound("source policy")
	}
	return clonePolicy(row.policy)
}

func (p fakePolicies) Create(_ context.Context, scope sk.DataScope, _ sk.Epochs, policy *domain.SourcePolicy, events []domain.Event) error {
	s := p.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return s.fail
	}
	if err := scope.Validate(); err != nil {
		return err
	}
	key := rowKey(scope, policy.Id().String())
	if _, exists := s.policies[key]; exists {
		return &application.Error{Code: application.CodeAlreadyExists, Detail: "a source policy with that id already exists in this scope"}
	}
	stored, err := clonePolicy(policy)
	if err != nil {
		return err
	}
	s.policies[key] = policyRow{scope: scope, policy: stored}
	s.events += len(events)
	return nil
}

func (p fakePolicies) Save(_ context.Context, scope sk.DataScope, _ sk.Epochs, policy *domain.SourcePolicy, expected uint64, events []domain.Event) error {
	s := p.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return s.fail
	}
	key := rowKey(scope, policy.Id().String())
	row, ok := s.policies[key]
	if !ok || !row.scope.Equal(scope) {
		return notFound("source policy")
	}
	if row.policy.Version() != expected {
		return &application.Error{Code: application.CodeVersionConflict, Detail: "the stored source policy has moved on"}
	}
	stored, err := clonePolicy(policy)
	if err != nil {
		return err
	}
	s.policies[key] = policyRow{scope: scope, policy: stored}
	s.events += len(events)
	return nil
}

// List pages by a sort key shaped like the memory adapter's, POLICY#<id>, so
// the transport is exercised with a cursor that carries a '#' and has to be
// passed back verbatim rather than rendered.
func (p fakePolicies) List(_ context.Context, scope sk.DataScope, page application.PageRequest) (application.PolicyPage, error) {
	s := p.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return application.PolicyPage{}, s.fail
	}
	if err := scope.Validate(); err != nil {
		return application.PolicyPage{}, err
	}
	byKey := map[string]*domain.SourcePolicy{}
	var keys []string
	for _, row := range s.policies {
		if !row.scope.Equal(scope) {
			continue
		}
		sortKey := "POLICY#" + row.policy.Id().String()
		if strings.Compare(sortKey, page.Cursor) > 0 {
			keys = append(keys, sortKey)
			byKey[sortKey] = row.policy
		}
	}
	sort.Strings(keys)
	out := application.PolicyPage{}
	for _, k := range keys {
		if len(out.Items) == page.Limit {
			out.NextCursor = keys[len(out.Items)-1]
			break
		}
		policy := byKey[k]
		out.Items = append(out.Items, application.PolicySummary{
			Id: policy.Id().String(), Key: policy.Key().String(), Method: policy.Method().String(),
			SourceType: policy.SourceType().String(), Enabled: policy.Enabled(),
			IsSubscription: policy.IsSubscription(), Version: policy.Version(),
		})
	}
	return out, nil
}

// --- platform definitions ------------------------------------------------------

func (d fakeDefinitions) Load(_ context.Context, scope sk.DataScope, id domain.PlatformSourceDefinitionId) (*domain.PlatformSourceDefinition, error) {
	s := d.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return nil, s.fail
	}
	// A definition is platform-owned. Asked for under any other scope, it is
	// not there.
	if !scope.IsPlatform() {
		return nil, notFound("platform source definition")
	}
	stored, ok := s.defs[id.String()]
	if !ok {
		return nil, notFound("platform source definition")
	}
	return cloneDefinition(stored)
}

// List answers the catalogue under the platform scope only, in key order,
// with the same opaque cursor the inventory uses.
func (d fakeDefinitions) List(_ context.Context, scope sk.DataScope, page application.PageRequest) (application.DefinitionPage, error) {
	s := d.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return application.DefinitionPage{}, s.fail
	}
	if !scope.IsPlatform() {
		return application.DefinitionPage{}, notFound("platform source definition")
	}
	ids := make([]string, 0, len(s.defs))
	for id := range s.defs {
		if id > page.Cursor {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	out := application.DefinitionPage{}
	for _, id := range ids {
		if len(out.Items) == page.Limit {
			out.NextCursor = ids[len(out.Items)-1]
			break
		}
		d := s.defs[id]
		out.Items = append(out.Items, application.DefinitionSummary{
			Id: d.Id().String(), Key: d.Key().String(), Method: d.Method().String(), Endpoint: d.Endpoint().String(),
			SourceType: d.SourceType().String(), Enabled: d.Enabled(), Version: d.Version(),
		})
	}
	return out, nil
}

// putDefinition is the test's seam for platform administration, which this
// context exposes no route for.
func (s *fakeStore) putDefinition(d *domain.PlatformSourceDefinition) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !d.Scope().IsPlatform() {
		return errors.New("a definition is platform-owned")
	}
	stored, err := cloneDefinition(d)
	if err != nil {
		return err
	}
	s.defs[d.Id().String()] = stored
	return nil
}

// --- runs ----------------------------------------------------------------------

func (r fakeRuns) Load(_ context.Context, scope sk.DataScope, id domain.RunId) (*domain.AcquisitionRun, error) {
	s := r.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return nil, s.fail
	}
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	row, ok := s.runs[rowKey(scope, id.String())]
	if !ok || !row.scope.Equal(scope) {
		return nil, notFound("acquisition run")
	}
	return cloneRun(row.run)
}

func (r fakeRuns) Create(_ context.Context, scope sk.DataScope, _ sk.Epochs, run *domain.AcquisitionRun, events []domain.Event) error {
	s := r.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return s.fail
	}
	if err := scope.Validate(); err != nil {
		return err
	}
	key := rowKey(scope, run.Id().String())
	if _, exists := s.runs[key]; exists {
		return &application.Error{Code: application.CodeAlreadyExists, Detail: "a run with that id already exists in this scope"}
	}
	stored, err := cloneRun(run)
	if err != nil {
		return err
	}
	s.runs[key] = runRow{scope: scope, run: stored}
	s.events += len(events)
	return nil
}

func (r fakeRuns) Save(_ context.Context, scope sk.DataScope, _ sk.Epochs, run *domain.AcquisitionRun, expected uint64, events []domain.Event) error {
	s := r.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return s.fail
	}
	key := rowKey(scope, run.Id().String())
	row, ok := s.runs[key]
	if !ok || !row.scope.Equal(scope) {
		return notFound("acquisition run")
	}
	if row.run.Version() != expected {
		return &application.Error{Code: application.CodeVersionConflict, Detail: "the stored run has moved on"}
	}
	stored, err := cloneRun(run)
	if err != nil {
		return err
	}
	s.runs[key] = runRow{scope: scope, run: stored}
	s.events += len(events)
	return nil
}

// --- what a test can observe ---------------------------------------------------

// rows counts the aggregate rows held for one scope, so a test can assert that
// a refused request stored nothing and that a header moved nothing.
func (s *fakeStore) rows(scope sk.DataScope) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, row := range s.policies {
		if row.scope.Equal(scope) {
			n++
		}
	}
	for _, row := range s.runs {
		if row.scope.Equal(scope) {
			n++
		}
	}
	return n
}

// policyVersion reads a stored policy's version without going through a port.
func (s *fakeStore) policyVersion(scope sk.DataScope, id string) (uint64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.policies[rowKey(scope, id)]
	if !ok {
		return 0, false
	}
	return row.policy.Version(), true
}

func (s *fakeStore) setFailure(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = err
}

// --- the transport's two ports -------------------------------------------------

// stubPrincipals stands in for the token verifier. It returns whatever the test
// configured, including an unverified principal, so the handler's own checks
// are what is under test.
type stubPrincipals struct {
	mu        sync.Mutex
	principal sk.Principal
	err       error
}

func (s *stubPrincipals) Principal(*http.Request) (sk.Principal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.principal, s.err
}

func (s *stubPrincipals) set(p sk.Principal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.principal = p
}

func (s *stubPrincipals) setErr(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.err = err
}

// stubAdmission stands in for Tenant Management. It answers per subject, not
// per path: the path is a question, the decision is the answer.
type stubAdmission struct {
	mu        sync.Mutex
	bySubject map[string]sk.AdmissionDecision
	err       error
	asked     []string
}

func (s *stubAdmission) Admit(_ *http.Request, p sk.Principal, requestedTenant string) (sk.AdmissionDecision, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, requestedTenant)
	if s.err != nil {
		return sk.AdmissionDecision{}, s.err
	}
	decision, ok := s.bySubject[p.Subject]
	if !ok {
		return sk.AdmissionDecision{}, errors.New("no admission for this subject")
	}
	return decision, nil
}

func (s *stubAdmission) set(subject string, d sk.AdmissionDecision) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bySubject = map[string]sk.AdmissionDecision{subject: d}
}

func (s *stubAdmission) setErr(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.err = err
}

func (s *stubAdmission) questions() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.asked...)
}

// syncBuffer collects the handler's log lines so a test can prove what they do
// not contain. The handler writes from the server's goroutine.
type syncBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
