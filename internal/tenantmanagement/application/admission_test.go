package application

import (
	"context"
	"errors"
	"testing"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	tt "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

const (
	nonce  = "req_0000000000000001"
	family = "CMD-ACQ-002"
)

// serviceName is one of the kernel's allowlisted services. The kernel checks
// its own allowlist when it mints a system context, so a name this context
// allowlists but the kernel does not would be refused at the last step.
const serviceName = sk.ServiceScheduler

// The fakes key by the scope they were handed, so a use case that passed the
// wrong scope reads nothing rather than reading someone else's record.

type registry struct {
	accounts    map[string]domain.TenantAccount
	memberships map[string]domain.TenantMembership
	placements  map[string]domain.TenantPlacement
	profiles    map[string]domain.EntitlementProfile
	authorities map[string]domain.TenantAuthorityBinding
	allowed     map[string]bool
	standings   map[string]domain.TenantIdStanding
	err         error
}

func newRegistry() *registry {
	return &registry{
		accounts:    map[string]domain.TenantAccount{},
		memberships: map[string]domain.TenantMembership{},
		placements:  map[string]domain.TenantPlacement{},
		profiles:    map[string]domain.EntitlementProfile{},
		authorities: map[string]domain.TenantAuthorityBinding{},
		allowed:     map[string]bool{},
		standings:   map[string]domain.TenantIdStanding{},
	}
}

func (r *registry) LoadAccount(_ context.Context, scope sk.DataScope) (domain.TenantAccount, error) {
	if r.err != nil {
		return domain.TenantAccount{}, r.err
	}
	account, ok := r.accounts[scope.String()]
	if !ok {
		return domain.TenantAccount{}, ErrNotFound
	}
	return account, nil
}

func (r *registry) LoadMembership(_ context.Context, scope sk.DataScope, subject string) (domain.TenantMembership, error) {
	if r.err != nil {
		return domain.TenantMembership{}, r.err
	}
	membership, ok := r.memberships[scope.String()+"|"+string(subject)]
	if !ok {
		return domain.TenantMembership{}, ErrNotFound
	}
	return membership, nil
}

func (r *registry) LoadPlacement(_ context.Context, scope sk.DataScope) (domain.TenantPlacement, error) {
	if r.err != nil {
		return domain.TenantPlacement{}, r.err
	}
	placement, ok := r.placements[scope.String()]
	if !ok {
		return domain.TenantPlacement{}, ErrNotFound
	}
	return placement, nil
}

func (r *registry) LoadProfile(_ context.Context, scope sk.DataScope) (domain.EntitlementProfile, error) {
	if r.err != nil {
		return domain.EntitlementProfile{}, r.err
	}
	profile, ok := r.profiles[scope.String()]
	if !ok {
		return domain.EntitlementProfile{}, ErrNotFound
	}
	return profile, nil
}

func (r *registry) LoadAuthority(_ context.Context, scope sk.DataScope, boundedContext domain.BoundedContext) (domain.TenantAuthorityBinding, error) {
	if r.err != nil {
		return domain.TenantAuthorityBinding{}, r.err
	}
	binding, ok := r.authorities[scope.String()+"|"+boundedContext.String()]
	if !ok {
		return domain.TenantAuthorityBinding{}, ErrNotFound
	}
	return binding, nil
}

func (r *registry) Allows(_ context.Context, scope sk.DataScope, service sk.SystemService, commandFamily string) (bool, error) {
	if r.err != nil {
		return false, r.err
	}
	return r.allowed[scope.String()+"|"+string(service)+"|"+commandFamily], nil
}

// Standing is the ledger port: an identifier the fake holds no standing for
// is one the ledger has never seen.
func (r *registry) Standing(_ context.Context, scope sk.DataScope) (domain.TenantIdStanding, error) {
	if r.err != nil {
		return domain.TenantIdStanding{}, r.err
	}
	if standing, ok := r.standings[scope.String()]; ok {
		return standing, nil
	}
	return domain.NewTenantIdStanding(scope, false, false)
}

// Adapters onto the four repository ports, so the service sees separate ports
// over one registry.
type accounts struct{ *registry }
type memberships struct{ *registry }
type placements struct{ *registry }
type entitlements struct{ *registry }
type authorities struct{ *registry }

func (a accounts) Load(ctx context.Context, scope sk.DataScope) (domain.TenantAccount, error) {
	return a.registry.LoadAccount(ctx, scope)
}

func (m memberships) Load(ctx context.Context, scope sk.DataScope, subject string) (domain.TenantMembership, error) {
	return m.registry.LoadMembership(ctx, scope, subject)
}

func (p placements) Load(ctx context.Context, scope sk.DataScope) (domain.TenantPlacement, error) {
	return p.registry.LoadPlacement(ctx, scope)
}

func (e entitlements) Load(ctx context.Context, scope sk.DataScope) (domain.EntitlementProfile, error) {
	return e.registry.LoadProfile(ctx, scope)
}

func (a authorities) Load(ctx context.Context, scope sk.DataScope, boundedContext domain.BoundedContext) (domain.TenantAuthorityBinding, error) {
	return a.registry.LoadAuthority(ctx, scope, boundedContext)
}

// admissionNow is the instant every decision in this file is dated at. It is
// fixed so that a test can reason about staleness rather than about wall time.
var admissionNow = time.Date(2026, 9, 12, 8, 0, 0, 0, time.UTC)

func newService(t *testing.T) (*AdmissionService, *registry) {
	t.Helper()
	reg := newRegistry()
	service, err := NewAdmissionService(accounts{reg}, memberships{reg}, placements{reg}, entitlements{reg}, authorities{reg}, reg, reg, sk.NewFixedClock(admissionNow))
	if err != nil {
		t.Fatal(err)
	}
	return service, reg
}

// verifiedActor is a principal an edge has already verified. Admission does
// not authenticate, so what a test varies here is what the edge established:
// the subject, and whether it was verified at all.
func verifiedActor(subject string) sk.Principal {
	return sk.Principal{Subject: subject, SessionId: "ses_" + subject, Verified: true}
}

func requested(t *testing.T, tenant sk.TenantId) domain.RequestedTenant {
	t.Helper()
	parsed, err := domain.ParseRequestedTenant(tenant.String())
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func boundedContext(t *testing.T) domain.BoundedContext {
	t.Helper()
	parsed, err := domain.ParseBoundedContext("acquisition")
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

// seed registers a fully admissible tenant: an active account, a membership
// for the subject, a settled placement inside the tenant's residency, and an
// authority binding for the acquisition context.
func seed(t *testing.T, reg *registry, tenant sk.TenantId, subject string) sk.DataScope {
	t.Helper()
	scope, err := requested(t, tenant).LookupScope()
	if err != nil {
		t.Fatal(err)
	}
	region, err := domain.ParseRegion("eu-central-1")
	if err != nil {
		t.Fatal(err)
	}
	residency, err := domain.NewResidencyEligibility(region)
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
	budget, err := domain.ParseBudgetPolicyRef("budget-standard")
	if err != nil {
		t.Fatal(err)
	}
	feature, err := domain.ParseFeatureKey("acquisition-runs")
	if err != nil {
		t.Fatal(err)
	}
	profile, err := domain.GrantEntitlements(scope, 4, budget, map[domain.FeatureKey]uint64{feature: 20})
	if err != nil {
		t.Fatal(err)
	}
	grants, err := sk.NewGrantSet(tt.FullGrants...)
	if err != nil {
		t.Fatal(err)
	}
	membership, err := domain.GrantMembership(scope, string(subject), grants)
	if err != nil {
		t.Fatal(err)
	}
	placement, err := domain.PlaceTenant(scope, domain.CellId(tt.CellPrimary), region)
	if err != nil {
		t.Fatal(err)
	}
	writer, err := domain.ParseWriterId("acquisition-api")
	if err != nil {
		t.Fatal(err)
	}
	binding, err := domain.BindAuthority(scope, boundedContext(t), writer)
	if err != nil {
		t.Fatal(err)
	}

	reg.accounts[scope.String()] = active
	reg.memberships[scope.String()+"|"+subject] = membership
	reg.placements[scope.String()] = placement
	reg.profiles[scope.String()] = profile
	reg.authorities[scope.String()+"|acquisition"] = binding
	reg.allowed[scope.String()+"|"+string(serviceName)+"|"+family] = true
	standing, err := domain.NewTenantIdStanding(scope, true, false)
	if err != nil {
		t.Fatal(err)
	}
	reg.standings[scope.String()] = standing
	return scope
}

func actorRequest(t *testing.T, tenant sk.TenantId, subject string) ActorAdmissionRequest {
	t.Helper()
	return ActorAdmissionRequest{
		Actor:     verifiedActor(subject),
		Requested: requested(t, tenant),
		Context:   boundedContext(t),
		Nonce:     nonce,
	}
}

func serviceRequest(t *testing.T, tenant sk.TenantId) ServiceAdmissionRequest {
	t.Helper()
	return ServiceAdmissionRequest{
		Service:       serviceName,
		CommandFamily: family,
		Requested:     requested(t, tenant),
		Context:       boundedContext(t),
		Nonce:         nonce,
	}
}

func TestAdmissionServiceRejectsMissingPorts(t *testing.T) {
	t.Parallel()
	reg := newRegistry()
	cases := map[string]func() (*AdmissionService, error){
		"accounts": func() (*AdmissionService, error) {
			return NewAdmissionService(nil, memberships{reg}, placements{reg}, entitlements{reg}, authorities{reg}, reg, reg, sk.NewFixedClock(admissionNow))
		},
		"memberships": func() (*AdmissionService, error) {
			return NewAdmissionService(accounts{reg}, nil, placements{reg}, entitlements{reg}, authorities{reg}, reg, reg, sk.NewFixedClock(admissionNow))
		},
		"placements": func() (*AdmissionService, error) {
			return NewAdmissionService(accounts{reg}, memberships{reg}, nil, entitlements{reg}, authorities{reg}, reg, reg, sk.NewFixedClock(admissionNow))
		},
		"entitlements": func() (*AdmissionService, error) {
			return NewAdmissionService(accounts{reg}, memberships{reg}, placements{reg}, nil, authorities{reg}, reg, reg, sk.NewFixedClock(admissionNow))
		},
		"authorities": func() (*AdmissionService, error) {
			return NewAdmissionService(accounts{reg}, memberships{reg}, placements{reg}, entitlements{reg}, nil, reg, reg, sk.NewFixedClock(admissionNow))
		},
		"allowlist": func() (*AdmissionService, error) {
			return NewAdmissionService(accounts{reg}, memberships{reg}, placements{reg}, entitlements{reg}, authorities{reg}, nil, reg, sk.NewFixedClock(admissionNow))
		},
		"ledger": func() (*AdmissionService, error) {
			return NewAdmissionService(accounts{reg}, memberships{reg}, placements{reg}, entitlements{reg}, authorities{reg}, reg, nil, sk.NewFixedClock(admissionNow))
		},
		"clock": func() (*AdmissionService, error) {
			return NewAdmissionService(accounts{reg}, memberships{reg}, placements{reg}, entitlements{reg}, authorities{reg}, reg, reg, nil)
		},
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := build(); !errors.Is(err, ErrMissingPort) {
				t.Fatalf("want ErrMissingPort, got %v", err)
			}
		})
	}
}

// The decision an admitted actor receives is complete: every field the shared
// kernel needs to build a TenantContext, and every epoch that fences one.
// The proof is that the kernel accepts it.
func TestAdmitActorProducesAUsableDecision(t *testing.T) {
	t.Parallel()
	service, reg := newService(t)
	scope := seed(t, reg, tt.TenantA(), tt.SubjectA)
	request := actorRequest(t, tt.TenantA(), tt.SubjectA)

	decision, err := service.AdmitActor(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if !decision.Admitted {
		t.Fatal("an admitted actor is admitted")
	}
	if decision.Subject != string(tt.SubjectA) {
		t.Fatalf("subject: got %q", decision.Subject)
	}
	scopeTenant, ok := scope.TenantId()
	if !ok || !decision.Tenant.Equal(scopeTenant) {
		t.Fatalf("tenant: got %q", decision.Tenant)
	}
	if decision.Lifecycle != sk.LifecycleActive {
		t.Fatalf("lifecycle: got %q", decision.Lifecycle)
	}
	if decision.MembershipVersion != 1 {
		t.Fatalf("membership version: got %d", decision.MembershipVersion)
	}
	if !decision.TenantGrants.Has("news:read") {
		t.Fatal("the membership's grants travel on the decision")
	}
	if decision.Epochs.Lifecycle != 2 {
		t.Fatalf("lifecycle epoch: got %d", decision.Epochs.Lifecycle)
	}
	if decision.Epochs.Authority != 1 || decision.Epochs.Placement != 1 || decision.Epochs.Recovery != 1 {
		t.Fatalf("epochs: authority %d placement %d recovery %d",
			decision.Epochs.Authority, decision.Epochs.Placement, decision.Epochs.Recovery)
	}
	if decision.EntitlementVersion != 4 {
		t.Fatalf("policy version: got %d", decision.EntitlementVersion)
	}
	if decision.Placement != tt.CellPrimary {
		t.Fatalf("cell: got %q", decision.Placement)
	}
	if !decision.DecidedAt.Equal(admissionNow) {
		t.Fatalf("decided at: got %v", decision.DecidedAt)
	}

	// The end-to-end proof: the shared kernel builds a context from it.
	built, err := sk.NewTenantContext(request.Actor, decision, admissionNow, tt.AdmissionStaleness)
	if err != nil {
		t.Fatalf("the kernel must accept the decision: %v", err)
	}
	if !built.Scope().Equal(scope) {
		t.Fatal("the context lands in the admitted tenant")
	}
	if !built.HasGrant("news:read") {
		t.Fatal("and carries the membership's grants")
	}
}

// The same for the system branch, which returns a context rather than a
// decision. A service holds no membership and can hold no tenant grants, so
// there is nothing for a decision's subject and membership version to say; the
// context it gets back must carry the admitted scope and nothing more.
func TestAdmitServiceProducesAUsableSystemContext(t *testing.T) {
	t.Parallel()
	service, reg := newService(t)
	scope := seed(t, reg, tt.TenantA(), tt.SubjectA)
	request := serviceRequest(t, tt.TenantA())

	built, err := service.AdmitService(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if !built.IsSystem() {
		t.Fatal("a service is admitted as a system actor")
	}
	if !built.Scope().Equal(scope) {
		t.Fatal("the context lands in the admitted tenant")
	}
	if built.Subject() != string(serviceName) {
		t.Fatalf("subject: got %q", built.Subject())
	}
	if built.MembershipVersion() != 0 || built.TenantGrants().Len() != 0 {
		t.Fatal("a service carries no membership and no tenant grants")
	}
}

// A service is admitted to a tenant only where it is allowlisted for that
// tenant and that command family. Allowlisting elsewhere is not allowlisting
// here.
func TestAdmitServiceRequiresTheAllowlistForThisTenantAndFamily(t *testing.T) {
	t.Parallel()
	service, reg := newService(t)
	seed(t, reg, tt.TenantA(), tt.SubjectA)
	scopeB := seed(t, reg, tt.TenantB(), tt.SubjectB)
	delete(reg.allowed, scopeB.String()+"|"+string(serviceName)+"|"+family)

	if _, err := service.AdmitService(context.Background(), serviceRequest(t, tt.TenantB())); !errors.Is(err, ErrServiceNotAllowlisted) {
		t.Fatalf("other tenant: want ErrServiceNotAllowlisted, got %v", err)
	}

	request := serviceRequest(t, tt.TenantA())
	request.CommandFamily = "CMD-ACQ-001"
	if _, err := service.AdmitService(context.Background(), request); !errors.Is(err, ErrServiceNotAllowlisted) {
		t.Fatalf("other family: want ErrServiceNotAllowlisted, got %v", err)
	}
}

// Every state that is not active fails closed, at every point in the
// lifecycle. This is the rule an outage of Tenant Management must never
// invert: no decision means no admission.
func TestAdmissionFailsClosedOnEveryInadmissibleLifecycleState(t *testing.T) {
	t.Parallel()
	_, seeded := newService(t)
	scope := seed(t, seeded, tt.TenantA(), tt.SubjectA)
	active := seeded.accounts[scope.String()]

	suspending, err := mustSuspend(t, active)
	if err != nil {
		t.Fatal(err)
	}
	inadmissible := map[string]domain.TenantAccount{
		"provisioning":                    mustProvision(t, scope),
		"lifecycle_start_receipt_pending": mustRequestSuspension(t, active),
		"suspending":                      suspending,
	}
	for name, account := range inadmissible {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			local, reg := newService(t)
			seed(t, reg, tt.TenantA(), tt.SubjectA)
			reg.accounts[scope.String()] = account
			if _, err := local.AdmitActor(context.Background(), actorRequest(t, tt.TenantA(), tt.SubjectA)); !errors.Is(err, ErrTenantNotAdmissible) {
				t.Fatalf("want ErrTenantNotAdmissible, got %v", err)
			}
			if _, err := local.AdmitService(context.Background(), serviceRequest(t, tt.TenantA())); !errors.Is(err, ErrTenantNotAdmissible) {
				t.Fatalf("service: want ErrTenantNotAdmissible, got %v", err)
			}
		})
	}

	// A repository that answers with a zero record has returned nothing
	// usable. That is a defect on this side and reads as not found, not as
	// another tenant's record and not as an inadmissible lifecycle state.
	t.Run("a zero record from any port", func(t *testing.T) {
		t.Parallel()
		ports := map[string]func(*registry, sk.DataScope){
			"account":   func(r *registry, s sk.DataScope) { r.accounts[s.String()] = domain.TenantAccount{} },
			"placement": func(r *registry, s sk.DataScope) { r.placements[s.String()] = domain.TenantPlacement{} },
			"entitlements": func(r *registry, s sk.DataScope) {
				r.profiles[s.String()] = domain.EntitlementProfile{}
			},
			"authority": func(r *registry, s sk.DataScope) {
				r.authorities[s.String()+"|acquisition"] = domain.TenantAuthorityBinding{}
			},
		}
		for name, corrupt := range ports {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				local, reg := newService(t)
				corrupt(reg, seed(t, reg, tt.TenantA(), tt.SubjectA))
				if _, err := local.AdmitActor(context.Background(), actorRequest(t, tt.TenantA(), tt.SubjectA)); !errors.Is(err, ErrNotFound) {
					t.Fatalf("want ErrNotFound, got %v", err)
				}
			})
		}
	})
}

// Malformed, missing and unverified inputs are refused before any port is
// touched, so an unparseable assertion never reaches a repository.
func TestAdmissionRefusesMalformedRequests(t *testing.T) {
	t.Parallel()
	valid := actorRequest(t, tt.TenantA(), tt.SubjectA)

	cases := map[string]struct {
		mutate func(ActorAdmissionRequest) ActorAdmissionRequest
		want   error
	}{
		"no tenant asserted": {func(r ActorAdmissionRequest) ActorAdmissionRequest {
			r.Requested = domain.RequestedTenant{}
			return r
		}, ErrMalformedRequest},
		"no bounded context": {func(r ActorAdmissionRequest) ActorAdmissionRequest {
			r.Context = domain.BoundedContext{}
			return r
		}, ErrMalformedRequest},
		"no nonce": {func(r ActorAdmissionRequest) ActorAdmissionRequest {
			r.Nonce = "  "
			return r
		}, ErrMalformedRequest},
		"no principal": {func(r ActorAdmissionRequest) ActorAdmissionRequest {
			r.Actor = sk.Principal{}
			return r
		}, ErrUnverifiedPrincipal},
		"a subject the edge did not verify": {func(r ActorAdmissionRequest) ActorAdmissionRequest {
			r.Actor.Verified = false
			return r
		}, ErrUnverifiedPrincipal},
		"verified with no subject": {func(r ActorAdmissionRequest) ActorAdmissionRequest {
			r.Actor.Subject = "   "
			return r
		}, ErrUnverifiedPrincipal},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			local, reg := newService(t)
			reg.err = errors.New("no port may be called")
			seedless := valid
			if _, err := local.AdmitActor(context.Background(), tc.mutate(seedless)); !errors.Is(err, tc.want) {
				t.Fatalf("want %v, got %v", tc.want, err)
			}
		})
	}

	t.Run("service without a name", func(t *testing.T) {
		t.Parallel()
		local, reg := newService(t)
		reg.err = errors.New("no port may be called")
		request := serviceRequest(t, tt.TenantA())
		request.Service = sk.SystemService("")
		if _, err := local.AdmitService(context.Background(), request); !errors.Is(err, ErrUnverifiedPrincipal) {
			t.Fatalf("want ErrUnverifiedPrincipal, got %v", err)
		}
	})
}

// The membership is what binds a subject to a tenant, so a subject with no
// membership, or a membership that was revoked, is not admitted.
func TestAdmitActorRequiresALiveMembership(t *testing.T) {
	t.Parallel()

	t.Run("no membership at all", func(t *testing.T) {
		t.Parallel()
		service, reg := newService(t)
		seed(t, reg, tt.TenantA(), tt.SubjectA)
		if _, err := service.AdmitActor(context.Background(), actorRequest(t, tt.TenantA(), tt.SubjectB)); !errors.Is(err, ErrNotFound) {
			t.Fatalf("want ErrNotFound, got %v", err)
		}
	})

	t.Run("a revoked membership", func(t *testing.T) {
		t.Parallel()
		service, reg := newService(t)
		scope := seed(t, reg, tt.TenantA(), tt.SubjectA)
		key := scope.String() + "|" + tt.SubjectA
		reg.memberships[key] = reg.memberships[key].Revoke()
		if _, err := service.AdmitActor(context.Background(), actorRequest(t, tt.TenantA(), tt.SubjectA)); !errors.Is(err, ErrNotAMember) {
			t.Fatalf("want ErrNotAMember, got %v", err)
		}
	})
}

// A cell the caller asserts is checked against the placement, never trusted.
func TestAdmitActorChecksAnAssertedCell(t *testing.T) {
	t.Parallel()
	service, reg := newService(t)
	seed(t, reg, tt.TenantA(), tt.SubjectA)
	right := actorRequest(t, tt.TenantA(), tt.SubjectA)
	right.AssertedCell = domain.CellId(tt.CellPrimary)
	if _, err := service.AdmitActor(context.Background(), right); err != nil {
		t.Fatalf("the correct cell must be admitted, got %v", err)
	}

	wrong := actorRequest(t, tt.TenantA(), tt.SubjectA)
	wrong.AssertedCell = "cell-99"
	if _, err := service.AdmitActor(context.Background(), wrong); !errors.Is(err, ErrWrongCell) {
		t.Fatalf("want ErrWrongCell, got %v", err)
	}
}

// A tenant placed outside its own residency eligibility is a compliance
// breach, and admission refuses rather than serving it.
func TestAdmissionRefusesAResidencyViolation(t *testing.T) {
	t.Parallel()
	service, reg := newService(t)
	scope := seed(t, reg, tt.TenantA(), tt.SubjectA)

	elsewhere, err := domain.ParseRegion("us-east-1")
	if err != nil {
		t.Fatal(err)
	}
	moved, err := domain.PlaceTenant(scope, domain.CellId(tt.CellPrimary), elsewhere)
	if err != nil {
		t.Fatal(err)
	}
	reg.placements[scope.String()] = moved

	if _, err := service.AdmitActor(context.Background(), actorRequest(t, tt.TenantA(), tt.SubjectA)); !errors.Is(err, ErrResidencyViolation) {
		t.Fatalf("want ErrResidencyViolation, got %v", err)
	}
}

// A repository answering with another tenant's record is refused. Admission
// is the one place that reads before a scope is verified, so it is the one
// place that must check every record it reads against the scope it asked for.
func TestTenantIsolationAdmissionRefusesARecordFromAnotherScope(t *testing.T) {
	t.Parallel()
	scopeA, scopeB := scopeFor(t, tt.TenantA()), scopeFor(t, tt.TenantB())

	cases := map[string]func(*registry){
		"an account from another tenant": func(r *registry) {
			r.accounts[scopeA.String()] = r.accounts[scopeB.String()]
		},
		"a membership from another tenant": func(r *registry) {
			r.memberships[scopeA.String()+"|"+tt.SubjectA] = r.memberships[scopeB.String()+"|"+tt.SubjectB]
		},
		"a placement from another tenant": func(r *registry) {
			r.placements[scopeA.String()] = r.placements[scopeB.String()]
		},
		"an entitlement profile from another tenant": func(r *registry) {
			r.profiles[scopeA.String()] = r.profiles[scopeB.String()]
		},
		"an authority binding from another tenant": func(r *registry) {
			r.authorities[scopeA.String()+"|acquisition"] = r.authorities[scopeB.String()+"|acquisition"]
		},
	}
	for name, corrupt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			service, reg := newService(t)
			seed(t, reg, tt.TenantA(), tt.SubjectA)
			seed(t, reg, tt.TenantB(), tt.SubjectB)
			corrupt(reg)

			_, err := service.AdmitActor(context.Background(), actorRequest(t, tt.TenantA(), tt.SubjectA))
			if !errors.Is(err, ErrScopeMismatch) && !errors.Is(err, ErrNotAMember) {
				t.Fatalf("want a refusal, got %v", err)
			}
		})
	}
}

// A port failure is a refusal, never a default decision.
func TestAdmissionSurfacesPortFailures(t *testing.T) {
	t.Parallel()
	boom := errors.New("registry unavailable")
	service, reg := newService(t)
	seed(t, reg, tt.TenantA(), tt.SubjectA)
	reg.err = boom

	if _, err := service.AdmitActor(context.Background(), actorRequest(t, tt.TenantA(), tt.SubjectA)); !errors.Is(err, boom) {
		t.Fatalf("actor: want the port error, got %v", err)
	}
	if _, err := service.AdmitService(context.Background(), serviceRequest(t, tt.TenantA())); !errors.Is(err, boom) {
		t.Fatalf("service: want the port error, got %v", err)
	}
}

// Helpers that build accounts in states the seed does not.
func scopeFor(t *testing.T, tenant sk.TenantId) sk.DataScope {
	t.Helper()
	scope, err := requested(t, tenant).LookupScope()
	if err != nil {
		t.Fatal(err)
	}
	return scope
}

func mustProvision(t *testing.T, scope sk.DataScope) domain.TenantAccount {
	t.Helper()
	region, err := domain.ParseRegion("eu-central-1")
	if err != nil {
		t.Fatal(err)
	}
	residency, err := domain.NewResidencyEligibility(region)
	if err != nil {
		t.Fatal(err)
	}
	account, err := domain.ProvisionAccount(scope, residency)
	if err != nil {
		t.Fatal(err)
	}
	return account
}

func mustRequestSuspension(t *testing.T, active domain.TenantAccount) domain.TenantAccount {
	t.Helper()
	pending, err := active.RequestSuspension()
	if err != nil {
		t.Fatal(err)
	}
	return pending
}

func mustSuspend(t *testing.T, active domain.TenantAccount) (domain.TenantAccount, error) {
	t.Helper()
	pending, err := active.RequestSuspension()
	if err != nil {
		return domain.TenantAccount{}, err
	}
	receipt, err := domain.NewSecurityReceipt(active.TenantScope(), domain.ReceiptLifecycleStartFence, 1, "rcp_0000000000000001")
	if err != nil {
		return domain.TenantAccount{}, err
	}
	return pending.ApplyLifecycleStartFence(receipt)
}

// Admission reads the DATA-16 ledger beside the account. An account that is
// active under an identifier the ledger tombstoned, or never reserved, admits
// nobody, as an actor or as a service; a ledger that cannot answer refuses;
// and a ledger that answers for another tenant is a cross-tenant read. Tenant
// B, reserved and live, is admitted throughout.
func TestTenantIsolationAdmissionReadsTheLedger(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, arrange := range map[string]func(t *testing.T, reg *registry, a, b sk.DataScope) error{
		"tombstoned": func(t *testing.T, reg *registry, a, _ sk.DataScope) error {
			standing, err := domain.NewTenantIdStanding(a, true, true)
			if err != nil {
				t.Fatal(err)
			}
			reg.standings[a.String()] = standing
			return ErrTenantNotAdmissible
		},
		"never reserved": func(_ *testing.T, reg *registry, a, _ sk.DataScope) error {
			delete(reg.standings, a.String())
			return ErrTenantNotAdmissible
		},
		"another tenant's standing": func(_ *testing.T, reg *registry, a, b sk.DataScope) error {
			reg.standings[a.String()] = reg.standings[b.String()]
			return ErrScopeMismatch
		},
		"a zero standing": func(_ *testing.T, reg *registry, a, _ sk.DataScope) error {
			reg.standings[a.String()] = domain.TenantIdStanding{}
			return ErrNotFound
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			svc, reg := newService(t)
			scopeA := seed(t, reg, tt.TenantA(), "sub-a")
			scopeB := seed(t, reg, tt.TenantB(), "sub-b")
			want := arrange(t, reg, scopeA, scopeB)
			if _, err := svc.AdmitActor(ctx, actorRequest(t, tt.TenantA(), "sub-a")); !errors.Is(err, want) {
				t.Errorf("actor: want %v, got %v", want, err)
			}
			if _, err := svc.AdmitService(ctx, serviceRequest(t, tt.TenantA())); !errors.Is(err, want) {
				t.Errorf("service: want %v, got %v", want, err)
			}
			if _, err := svc.AdmitActor(ctx, actorRequest(t, tt.TenantB(), "sub-b")); err != nil {
				t.Errorf("tenant B: %v", err)
			}
		})
	}
}
