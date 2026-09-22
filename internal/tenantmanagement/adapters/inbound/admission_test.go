package inbound_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// The in-process admission source is what lets one local process admit
// without the HTTP admission API (ADR-0033 decision 4). It is an
// httpauth.AdmissionSource, so a consuming context's handler cannot tell it
// from the HTTP client.
var _ httpauth.AdmissionSource = (*inbound.InProcessAdmission)(nil)

// staticIds is a generator that always answers the same identifier, so a test
// can prove what the adapter does with the identifier it is given.
type staticIds struct{ id string }

func (s staticIds) NewId() string { return s.id }

type inProcessRig struct {
	pair   tenanttest.Pair
	reg    *registry
	svc    *application.AdmissionService
	source *inbound.InProcessAdmission
}

func newInProcessRig(t *testing.T, boundedContext string, ids sk.IdGenerator) *inProcessRig {
	t.Helper()
	p := tenanttest.Paired(t)
	reg := newRegistry()
	seed(t, reg, p.A.Tenant, p.A.Principal.Subject)
	svc := newService(t, reg, sk.NewFixedClock(p.Now))
	source, err := inbound.NewInProcessAdmission(svc, boundedContext, ids)
	if err != nil {
		t.Fatalf("NewInProcessAdmission: %v", err)
	}
	return &inProcessRig{pair: p, reg: reg, svc: svc, source: source}
}

// consumerRequest is the request a consuming context's adapter would hand the
// seam. The tenant is escaped because a malformed assertion — blank, spaces —
// is one of the cases, and the request is only the carrier of it.
func consumerRequest(tenant string) *http.Request {
	return httptest.NewRequest(http.MethodGet, "/v1/tenants/"+url.PathEscape(tenant)+"/articles", nil)
}

// The seam carries a request, a principal and an asserted tenant. The use case
// needs a bounded context and a nonce as well; the adapter carries the first
// from its construction and mints the second, so the decision that comes back
// is one the kernel accepts for the principal that asked.
func TestInProcessAdmissionFillsWhatTheSeamDoesNotCarry(t *testing.T) {
	r := newInProcessRig(t, fixtureContext, sk.NewCountingIdGenerator(fixtureNonce))

	decision, err := r.source.Admit(consumerRequest(tenanttest.TenantARaw), r.pair.A.Principal, tenanttest.TenantARaw)
	if err != nil {
		t.Fatalf("Admit: %v", err)
	}
	if !decision.Admitted || !decision.Tenant.Equal(r.pair.A.Tenant) || decision.Subject != r.pair.A.Principal.Subject {
		t.Fatalf("decision = %+v", decision)
	}
	if decision.MembershipVersion != 1 || decision.EntitlementVersion != fixturePolicyVersion {
		t.Errorf("versions: membership %d entitlement %d", decision.MembershipVersion, decision.EntitlementVersion)
	}
	if decision.Epochs.Authority != 1 {
		t.Errorf("authority epoch = %d: the binding of the constructed context was not read", decision.Epochs.Authority)
	}
	if !decision.TenantGrants.Has("news:read") {
		t.Error("the membership's grants travel on the decision")
	}
	if !decision.DecidedAt.Equal(r.pair.Now) {
		t.Errorf("decidedAt = %v, want %v", decision.DecidedAt, r.pair.Now)
	}

	built, err := sk.NewTenantContext(r.pair.A.Principal, decision, r.pair.Now, tenanttest.AdmissionStaleness)
	if err != nil {
		t.Fatalf("the kernel must accept the decision: %v", err)
	}
	if !built.Scope().Equal(r.pair.A.Scope) {
		t.Error("the context lands in the admitted tenant")
	}
}

// A selection is per bounded context: the source loads the authority binding
// of the context it was built for, and a tenant with no binding for that
// context is not admitted to it.
func TestInProcessAdmissionSelectsTheAuthorityBindingOfItsContext(t *testing.T) {
	r := newInProcessRig(t, "newsletter", sk.NewCountingIdGenerator(fixtureNonce))
	_, err := r.source.Admit(consumerRequest(tenanttest.TenantARaw), r.pair.A.Principal, tenanttest.TenantARaw)
	if !errors.Is(err, application.ErrNotFound) {
		t.Fatalf("want ErrNotFound for a context with no binding, got %v", err)
	}
}

func TestInProcessAdmissionRefusesAnUnverifiedPrincipalBeforeAnyPort(t *testing.T) {
	r := newInProcessRig(t, fixtureContext, sk.NewCountingIdGenerator(fixtureNonce))
	r.reg.mutate(func(reg *registry) { reg.err = errors.New("no port may be called") })

	forged := r.pair.A.Principal
	forged.Verified = false
	blank := r.pair.A.Principal
	blank.Subject = "   "

	for name, principal := range map[string]sk.Principal{
		"zero principal":           {},
		"not verified":             forged,
		"verified with no subject": blank,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := r.source.Admit(consumerRequest(tenanttest.TenantARaw), principal, tenanttest.TenantARaw)
			if !errors.Is(err, application.ErrUnverifiedPrincipal) {
				t.Fatalf("want ErrUnverifiedPrincipal, got %v", err)
			}
		})
	}
	if r.reg.loadCount() != 0 {
		t.Errorf("%d port calls were made for an unverified principal", r.reg.loadCount())
	}
}

func TestInProcessAdmissionRefusesAMalformedTenantBeforeAnyPort(t *testing.T) {
	r := newInProcessRig(t, fixtureContext, sk.NewCountingIdGenerator(fixtureNonce))
	r.reg.mutate(func(reg *registry) { reg.err = errors.New("no port may be called") })

	for _, tenant := range []string{"", "  ", "tenant-a", "tnt_notarealtenantidentifier", strings.ToLower(tenanttest.TenantARaw), strings.Repeat("t", 65)} {
		_, err := r.source.Admit(consumerRequest(tenant), r.pair.A.Principal, tenant)
		if !errors.Is(err, domain.ErrInvalidRequestedTenant) {
			t.Errorf("tenant %q: want ErrInvalidRequestedTenant, got %v", tenant, err)
		}
	}
	if r.reg.loadCount() != 0 {
		t.Errorf("%d port calls were made for a malformed tenant", r.reg.loadCount())
	}
}

// The nonce is the generator's identifier and nothing else: an identifier the
// use case would refuse is refused, which is the only way to observe from
// outside that the generator's answer is what travels as the nonce.
func TestInProcessAdmissionMintsTheNonceFromItsGenerator(t *testing.T) {
	for name, ids := range map[string]sk.IdGenerator{
		"a blank identifier":      staticIds{""},
		"an over-long identifier": staticIds{strings.Repeat("n", application.MaxNonceLength+1)},
	} {
		t.Run(name, func(t *testing.T) {
			r := newInProcessRig(t, fixtureContext, ids)
			_, err := r.source.Admit(consumerRequest(tenanttest.TenantARaw), r.pair.A.Principal, tenanttest.TenantARaw)
			if !errors.Is(err, application.ErrMalformedRequest) {
				t.Fatalf("want ErrMalformedRequest, got %v", err)
			}
		})
	}
	t.Run("a usable identifier admits", func(t *testing.T) {
		r := newInProcessRig(t, fixtureContext, staticIds{strings.Repeat("n", application.MaxNonceLength)})
		if _, err := r.source.Admit(consumerRequest(tenanttest.TenantARaw), r.pair.A.Principal, tenanttest.TenantARaw); err != nil {
			t.Fatalf("Admit: %v", err)
		}
	})
}

// The principal's placement is the cell the runtime observed serving the
// request. It travels to admission as the asserted cell, where it can only
// refuse: a request served by a cell the tenant is not placed in is refused
// before the kernel would refuse it, and never selects a placement.
func TestInProcessAdmissionAssertsThePrincipalsPlacement(t *testing.T) {
	r := newInProcessRig(t, fixtureContext, sk.NewCountingIdGenerator(fixtureNonce))

	elsewhere := r.pair.A.Principal
	elsewhere.Placement = tenanttest.CellSecondary
	if _, err := r.source.Admit(consumerRequest(tenanttest.TenantARaw), elsewhere, tenanttest.TenantARaw); !errors.Is(err, application.ErrWrongCell) {
		t.Fatalf("want ErrWrongCell, got %v", err)
	}

	unobserved := r.pair.A.Principal
	unobserved.Placement = ""
	for name, principal := range map[string]sk.Principal{"the tenant's cell": r.pair.A.Principal, "no observed cell": unobserved} {
		t.Run(name, func(t *testing.T) {
			decision, err := r.source.Admit(consumerRequest(tenanttest.TenantARaw), principal, tenanttest.TenantARaw)
			if err != nil {
				t.Fatalf("Admit: %v", err)
			}
			if decision.Placement != tenanttest.CellPrimary {
				t.Errorf("placement = %q: the decision carries the tenant's placement, never the caller's", decision.Placement)
			}
		})
	}
}

func TestInProcessAdmissionSurfacesPortFailures(t *testing.T) {
	r := newInProcessRig(t, fixtureContext, sk.NewCountingIdGenerator(fixtureNonce))
	boom := errors.New("registry unavailable")
	r.reg.mutate(func(reg *registry) { reg.err = boom })
	if _, err := r.source.Admit(consumerRequest(tenanttest.TenantARaw), r.pair.A.Principal, tenanttest.TenantARaw); !errors.Is(err, boom) {
		t.Fatalf("want the port error, got %v", err)
	}
}

func TestNewInProcessAdmissionRefusesAnIncompleteWiring(t *testing.T) {
	p := tenanttest.Paired(t)
	svc := newService(t, newRegistry(), sk.NewFixedClock(p.Now))
	ids := sk.NewCountingIdGenerator(fixtureNonce)

	cases := map[string]func() (*inbound.InProcessAdmission, error){
		"no service": func() (*inbound.InProcessAdmission, error) {
			return inbound.NewInProcessAdmission(nil, fixtureContext, ids)
		},
		"no bounded context": func() (*inbound.InProcessAdmission, error) { return inbound.NewInProcessAdmission(svc, "", ids) },
		"a context outside the slug": func() (*inbound.InProcessAdmission, error) {
			return inbound.NewInProcessAdmission(svc, "Content Editorial", ids)
		},
		"no identifier generator": func() (*inbound.InProcessAdmission, error) {
			return inbound.NewInProcessAdmission(svc, fixtureContext, nil)
		},
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := build(); err == nil {
				t.Error("an incomplete wiring was accepted")
			}
		})
	}
}
