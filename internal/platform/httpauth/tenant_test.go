package httpauth_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

type stubPrincipals struct {
	principal sk.Principal
	err       error
}

func (s stubPrincipals) Principal(*http.Request) (sk.Principal, error) { return s.principal, s.err }

type stubAdmission struct {
	decision  sk.AdmissionDecision
	err       error
	requested string
}

func (s *stubAdmission) Admit(_ *http.Request, _ sk.Principal, requested string) (sk.AdmissionDecision, error) {
	s.requested = requested
	return s.decision, s.err
}

func request(tenant string) *http.Request {
	return httptest.NewRequest(http.MethodGet, "/v1/tenants/"+tenant+"/things", nil)
}

func TestTenantContextForAdmitsAVerifiedPrincipalWithACurrentDecision(t *testing.T) {
	pair := tenanttest.Paired(t)
	admission := &stubAdmission{decision: pair.A.Admission}

	tctx, refusal := httpauth.TenantContextFor(request(tenanttest.TenantARaw),
		stubPrincipals{principal: pair.A.Principal}, admission, pair.Clock, tenanttest.AdmissionStaleness, tenanttest.TenantARaw)
	if refusal != nil {
		t.Fatalf("refused: %v", refusal)
	}
	if id, _ := tctx.TenantId(); id != pair.A.Tenant {
		t.Fatalf("context is for %v, want %v", id, pair.A.Tenant)
	}
	// The asserted tenant is the question put to admission, verbatim.
	if admission.requested != tenanttest.TenantARaw {
		t.Fatalf("admission was asked about %q", admission.requested)
	}
}

func TestTenantContextForRefusesAnUnverifiedPrincipalAs401(t *testing.T) {
	pair := tenanttest.Paired(t)
	admission := &stubAdmission{decision: pair.A.Admission}

	_, refusal := httpauth.TenantContextFor(request(tenanttest.TenantARaw),
		stubPrincipals{err: httpauth.ErrNoVerifiedPrincipal}, admission, pair.Clock, tenanttest.AdmissionStaleness, tenanttest.TenantARaw)
	if refusal == nil || refusal.Status != http.StatusUnauthorized || refusal.Code != httpauth.CodeUnauthenticated {
		t.Fatalf("refusal = %+v, want 401 unauthenticated", refusal)
	}
	if !errors.Is(refusal, httpauth.ErrNoVerifiedPrincipal) {
		t.Fatal("the cause is not preserved for the log")
	}
	// Admission is never consulted for a caller nobody verified.
	if admission.requested != "" {
		t.Fatal("admission was asked about an unverified principal")
	}
}

func TestTenantContextForRefusesADeniedAdmissionAs403(t *testing.T) {
	pair := tenanttest.Paired(t)
	denied := errors.New("membership revoked")

	_, refusal := httpauth.TenantContextFor(request(tenanttest.TenantARaw),
		stubPrincipals{principal: pair.A.Principal}, &stubAdmission{err: denied}, pair.Clock, tenanttest.AdmissionStaleness, tenanttest.TenantARaw)
	if refusal == nil || refusal.Status != http.StatusForbidden || refusal.Code != httpauth.CodeNotAdmitted {
		t.Fatalf("refusal = %+v, want 403 not_admitted", refusal)
	}
	if !errors.Is(refusal, denied) {
		t.Fatal("the cause is not preserved for the log")
	}
	// The message is fixed and never carries the cause.
	if refusal.Message != "the principal is not admitted to this tenant" {
		t.Fatalf("message = %q", refusal.Message)
	}
}

// TestTenantIsolationEveryAdmissionNegativeCollapsesToOneRefusal is the property
// every adapter inherits by using this package instead of its own switch: a
// stale decision, a suspended tenant, a wrong placement, a mismatched subject and
// a decision for another tenant are all the same 403 from the outside.
func TestTenantIsolationEveryAdmissionNegativeCollapsesToOneRefusal(t *testing.T) {
	pair := tenanttest.Paired(t)
	for _, negative := range pair.Negatives() {
		t.Run(negative.Name, func(t *testing.T) {
			clock := sk.NewFixedClock(negative.At)
			tctx, refusal := httpauth.TenantContextFor(request(tenanttest.TenantARaw),
				stubPrincipals{principal: negative.Principal}, &stubAdmission{decision: negative.Admission},
				clock, tenanttest.AdmissionStaleness, tenanttest.TenantARaw)
			if refusal == nil {
				t.Fatalf("%s was admitted as %v", negative.Name, tctx)
			}
			if refusal.Status != http.StatusForbidden || refusal.Code != httpauth.CodeNotAdmitted {
				t.Fatalf("%s: refusal = %d %s, want 403 not_admitted", negative.Name, refusal.Status, refusal.Code)
			}
			if !errors.Is(refusal, negative.WantErr) {
				t.Fatalf("%s: cause = %v, want %v", negative.Name, refusal, negative.WantErr)
			}
			if !tctx.IsZero() {
				t.Fatalf("%s: a refused request still produced a context", negative.Name)
			}
		})
	}
}

// TestTenantIsolationADecisionForTenantBNeverYieldsTenantAsContext proves that
// the asserted tenant confers nothing: admission's answer is the only source of
// tenant identity, so a decision for B under a path naming A is B's context, for
// the handler to re-assert and refuse.
func TestTenantIsolationADecisionForTenantBNeverYieldsTenantAsContext(t *testing.T) {
	pair := tenanttest.Paired(t)
	tctx, refusal := httpauth.TenantContextFor(request(tenanttest.TenantARaw),
		stubPrincipals{principal: pair.B.Principal}, &stubAdmission{decision: pair.B.Admission},
		pair.Clock, tenanttest.AdmissionStaleness, tenanttest.TenantARaw)
	if refusal != nil {
		t.Fatalf("refused: %v", refusal)
	}
	if id, _ := tctx.TenantId(); id != pair.B.Tenant {
		t.Fatalf("context is for %v, want B", id)
	}
	if err := tctx.AssertTenant(tenanttest.TenantARaw); err == nil {
		t.Fatal("B's context asserted as A")
	}
}

func TestRefusalErrorNamesTheCodeAndTheCauseForTheLog(t *testing.T) {
	pair := tenanttest.Paired(t)
	_, refusal := httpauth.TenantContextFor(request(tenanttest.TenantARaw),
		stubPrincipals{principal: pair.A.Principal}, &stubAdmission{err: errors.New("suspended")},
		pair.Clock, time.Minute, tenanttest.TenantARaw)
	if got := refusal.Error(); got != "not_admitted: suspended" {
		t.Fatalf("Error() = %q", got)
	}
}
