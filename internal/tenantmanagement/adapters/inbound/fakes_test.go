package inbound_test

import (
	"context"
	"sync"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// The six ports, faked here rather than borrowed from the outbound store: an
// inbound adapter's tests may not import the outbound adapter any more than
// the adapter itself may (architecture-boundaries.json, DDD-004). The store
// proves itself in its own package. These fakes key by the scope they were
// handed, so a use case that passed the wrong scope reads nothing rather than
// reading someone else's record.

const (
	fixtureContext       = "acquisition"
	fixtureRegion        = "eu-central-1"
	fixtureWriter        = "acquisition-api"
	fixtureBudget        = "budget-standard"
	fixtureFeature       = "acquisition-runs"
	fixturePolicyVersion = 4
	fixtureNonce         = "req_0000000000000001"
	fixtureFamily        = "CMD-ACQ-002"
)

type registry struct {
	mu          sync.Mutex
	accounts    map[string]domain.TenantAccount
	memberships map[string]domain.TenantMembership
	placements  map[string]domain.TenantPlacement
	profiles    map[string]domain.EntitlementProfile
	authorities map[string]domain.TenantAuthorityBinding
	allowed     map[string]bool
	tombstoned  map[string]bool
	err         error
	loads       int
}

func newRegistry() *registry {
	return &registry{
		accounts:    map[string]domain.TenantAccount{},
		memberships: map[string]domain.TenantMembership{},
		placements:  map[string]domain.TenantPlacement{},
		profiles:    map[string]domain.EntitlementProfile{},
		authorities: map[string]domain.TenantAuthorityBinding{},
		allowed:     map[string]bool{},
		tombstoned:  map[string]bool{},
	}
}

// mutate applies a change under the lock, so a test that edits the registry
// between two requests never races the server goroutine of the previous one.
func (r *registry) mutate(fn func(*registry)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fn(r)
}

func (r *registry) loadCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.loads
}

func membershipKey(scope sk.DataScope, subject string) string {
	return scope.String() + "|" + subject
}

func authorityKey(scope sk.DataScope, boundedContext string) string {
	return scope.String() + "|" + boundedContext
}

func allowKey(scope sk.DataScope, service sk.SystemService, family string) string {
	return scope.String() + "|" + string(service) + "|" + family
}

type accounts struct{ *registry }
type memberships struct{ *registry }
type placements struct{ *registry }
type entitlements struct{ *registry }
type authorities struct{ *registry }
type allowlist struct{ *registry }
type ledger struct{ *registry }

func (a accounts) Load(_ context.Context, scope sk.DataScope) (domain.TenantAccount, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.loads++
	if a.err != nil {
		return domain.TenantAccount{}, a.err
	}
	account, ok := a.accounts[scope.String()]
	if !ok {
		return domain.TenantAccount{}, application.ErrNotFound
	}
	return account, nil
}

func (m memberships) Load(_ context.Context, scope sk.DataScope, subject string) (domain.TenantMembership, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loads++
	if m.err != nil {
		return domain.TenantMembership{}, m.err
	}
	membership, ok := m.memberships[membershipKey(scope, subject)]
	if !ok {
		return domain.TenantMembership{}, application.ErrNotFound
	}
	return membership, nil
}

func (p placements) Load(_ context.Context, scope sk.DataScope) (domain.TenantPlacement, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.loads++
	if p.err != nil {
		return domain.TenantPlacement{}, p.err
	}
	placement, ok := p.placements[scope.String()]
	if !ok {
		return domain.TenantPlacement{}, application.ErrNotFound
	}
	return placement, nil
}

func (e entitlements) Load(_ context.Context, scope sk.DataScope) (domain.EntitlementProfile, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.loads++
	if e.err != nil {
		return domain.EntitlementProfile{}, e.err
	}
	profile, ok := e.profiles[scope.String()]
	if !ok {
		return domain.EntitlementProfile{}, application.ErrNotFound
	}
	return profile, nil
}

func (a authorities) Load(_ context.Context, scope sk.DataScope, boundedContext domain.BoundedContext) (domain.TenantAuthorityBinding, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.loads++
	if a.err != nil {
		return domain.TenantAuthorityBinding{}, a.err
	}
	binding, ok := a.authorities[authorityKey(scope, boundedContext.String())]
	if !ok {
		return domain.TenantAuthorityBinding{}, application.ErrNotFound
	}
	return binding, nil
}

func (l allowlist) Allows(_ context.Context, scope sk.DataScope, service sk.SystemService, commandFamily string) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.loads++
	if l.err != nil {
		return false, l.err
	}
	return l.allowed[allowKey(scope, service, commandFamily)], nil
}

// Standing answers the DATA-16 ledger's standing: every tenant the fake holds
// an account for was bootstrapped, so its identifier is reserved, and one it
// marked tombstoned is tombstoned. Anything else the ledger has never seen.
func (l ledger) Standing(_ context.Context, scope sk.DataScope) (domain.TenantIdStanding, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.loads++
	if l.err != nil {
		return domain.TenantIdStanding{}, l.err
	}
	_, reserved := l.accounts[scope.String()]
	return domain.NewTenantIdStanding(scope, reserved || l.tombstoned[scope.String()], l.tombstoned[scope.String()])
}

func newService(t *testing.T, reg *registry, clock sk.Clock) *application.AdmissionService {
	t.Helper()
	svc, err := application.NewAdmissionService(accounts{reg}, memberships{reg}, placements{reg}, entitlements{reg}, authorities{reg}, allowlist{reg}, ledger{reg}, clock)
	if err != nil {
		t.Fatalf("NewAdmissionService: %v", err)
	}
	return svc
}

func scopeOf(t *testing.T, tenant sk.TenantId) sk.DataScope {
	t.Helper()
	requested, err := domain.ParseRequestedTenant(tenant.String())
	if err != nil {
		t.Fatal(err)
	}
	scope, err := requested.LookupScope()
	if err != nil {
		t.Fatal(err)
	}
	return scope
}

func mustRegion(t *testing.T, raw string) domain.Region {
	t.Helper()
	region, err := domain.ParseRegion(raw)
	if err != nil {
		t.Fatal(err)
	}
	return region
}

func mustContext(t *testing.T, raw string) domain.BoundedContext {
	t.Helper()
	parsed, err := domain.ParseBoundedContext(raw)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

// activeAccount builds an account in the one state that admits.
func activeAccount(t *testing.T, scope sk.DataScope) domain.TenantAccount {
	t.Helper()
	residency, err := domain.NewResidencyEligibility(mustRegion(t, fixtureRegion))
	if err != nil {
		t.Fatal(err)
	}
	account, err := domain.ProvisionAccount(scope, residency)
	if err != nil {
		t.Fatal(err)
	}
	active, err := account.Activate()
	if err != nil {
		t.Fatal(err)
	}
	return active
}

// suspendedAccount walks an active account through its receipts to the
// suspended state, the way the lifecycle does.
func suspendedAccount(t *testing.T, scope sk.DataScope, active domain.TenantAccount) domain.TenantAccount {
	t.Helper()
	pending, err := active.RequestSuspension()
	if err != nil {
		t.Fatal(err)
	}
	start, err := domain.NewSecurityReceipt(scope, domain.ReceiptLifecycleStartFence, 1, "rcp_0000000000000001")
	if err != nil {
		t.Fatal(err)
	}
	suspending, err := pending.ApplyLifecycleStartFence(start)
	if err != nil {
		t.Fatal(err)
	}
	checking, err := suspending.BeginFinalSecurityCheck()
	if err != nil {
		t.Fatal(err)
	}
	negative, err := domain.NewSecurityReceipt(scope, domain.ReceiptSecurityNegative, 2, "rcp_0000000000000002")
	if err != nil {
		t.Fatal(err)
	}
	suspended, err := checking.ApplySecurityNegative(negative)
	if err != nil {
		t.Fatal(err)
	}
	return suspended
}

func membershipWith(t *testing.T, scope sk.DataScope, subject string, grants ...sk.Grant) domain.TenantMembership {
	t.Helper()
	if len(grants) == 0 {
		grants = tenanttest.FullGrants
	}
	set, err := sk.NewGrantSet(grants...)
	if err != nil {
		t.Fatal(err)
	}
	membership, err := domain.GrantMembership(scope, subject, set)
	if err != nil {
		t.Fatal(err)
	}
	return membership
}

// seed registers a fully admissible tenant: an active account, a settled
// placement inside its residency, an entitlement profile, an authority binding
// for the fixture context, an allowlist entry for the scheduler, and one
// membership for the subject carrying every grant the platform knows.
func seed(t *testing.T, reg *registry, tenant sk.TenantId, subject string) sk.DataScope {
	t.Helper()
	scope := scopeOf(t, tenant)
	region := mustRegion(t, fixtureRegion)
	budget, err := domain.ParseBudgetPolicyRef(fixtureBudget)
	if err != nil {
		t.Fatal(err)
	}
	feature, err := domain.ParseFeatureKey(fixtureFeature)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := domain.GrantEntitlements(scope, fixturePolicyVersion, budget, map[domain.FeatureKey]uint64{feature: 20})
	if err != nil {
		t.Fatal(err)
	}
	placement, err := domain.PlaceTenant(scope, domain.CellId(tenanttest.CellPrimary), region)
	if err != nil {
		t.Fatal(err)
	}
	writer, err := domain.ParseWriterId(fixtureWriter)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := domain.BindAuthority(scope, mustContext(t, fixtureContext), writer)
	if err != nil {
		t.Fatal(err)
	}
	account := activeAccount(t, scope)
	membership := membershipWith(t, scope, subject)

	reg.mutate(func(r *registry) {
		r.accounts[scope.String()] = account
		r.memberships[membershipKey(scope, subject)] = membership
		r.placements[scope.String()] = placement
		r.profiles[scope.String()] = profile
		r.authorities[authorityKey(scope, fixtureContext)] = binding
		r.allowed[allowKey(scope, sk.ServiceScheduler, fixtureFamily)] = true
	})
	return scope
}
