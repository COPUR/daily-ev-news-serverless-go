package inbound

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// The refusal set is closed: exactly the codes the surface design names, at
// the statuses it names, with a fixed message each. A code that is reserved
// has a status and a message but no producer yet, and the test says which.
func TestRefusalSetIsClosed(t *testing.T) {
	want := map[string]struct {
		status   int
		reserved bool
	}{
		"unauthenticated":            {http.StatusUnauthorized, false},
		"not_admitted":               {http.StatusForbidden, false},
		"invalid_request":            {http.StatusBadRequest, false},
		"invalid_request_body":       {http.StatusBadRequest, false},
		"internal_error":             {http.StatusInternalServerError, false},
		"illegal_transition":         {http.StatusConflict, false},
		"version_conflict":           {http.StatusConflict, false},
		"tenant_not_found":           {http.StatusNotFound, false},
		"membership_not_found":       {http.StatusNotFound, false},
		"membership_exists":          {http.StatusConflict, false},
		"legal_hold_already_decided": {http.StatusConflict, true},
		"legal_hold_undecided":       {http.StatusUnprocessableEntity, true},
		"run_not_found":              {http.StatusNotFound, true},
	}
	if len(refusals) != len(want) {
		t.Fatalf("the refusal set has %d codes, want %d", len(refusals), len(want))
	}
	for code, w := range want {
		got, ok := refusals[code]
		if !ok {
			t.Errorf("code %q is missing", code)
			continue
		}
		if got.Status != w.status {
			t.Errorf("%s: status %d, want %d", code, got.Status, w.status)
		}
		if got.Reserved != w.reserved {
			t.Errorf("%s: reserved %v, want %v", code, got.Reserved, w.reserved)
		}
		if strings.TrimSpace(got.Message) == "" {
			t.Errorf("%s: a refusal carries a fixed message", code)
		}
		for _, leak := range []string{"tnt_", "TENANT#", "%", "tenantmanagement_"} {
			if strings.Contains(got.Message, leak) {
				t.Errorf("%s: the fixed message contains %q", code, leak)
			}
		}
	}
	for code, r := range refusals {
		if r.Reserved && r.Status < 400 {
			t.Errorf("%s: a reserved code is still a refusal", code)
		}
	}
}

// Every error either register can raise maps to one code, and the message
// that comes back is the fixed one for that code, never the error's text.
func TestStatusForMapsEveryKnownErrorToItsCode(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"nil", nil, http.StatusOK, ""},

		{"no verified principal", httpauth.ErrNoVerifiedPrincipal, http.StatusUnauthorized, "unauthenticated"},
		{"unverified principal", application.ErrUnverifiedPrincipal, http.StatusUnauthorized, "unauthenticated"},
		{"kernel: principal unverified", sk.ErrPrincipalUnverified, http.StatusUnauthorized, "unauthenticated"},

		{"not a member", application.ErrNotAMember, http.StatusForbidden, "not_admitted"},
		{"tenant not admissible", application.ErrTenantNotAdmissible, http.StatusForbidden, "not_admitted"},
		{"wrong cell", application.ErrWrongCell, http.StatusForbidden, "not_admitted"},
		{"residency violation", application.ErrResidencyViolation, http.StatusForbidden, "not_admitted"},
		{"scope mismatch", application.ErrScopeMismatch, http.StatusForbidden, "not_admitted"},
		{"not found collapses on an admission route", application.ErrNotFound, http.StatusForbidden, "not_admitted"},
		{"service not allowlisted", application.ErrServiceNotAllowlisted, http.StatusForbidden, "not_admitted"},
		{"kernel: admission denied", sk.ErrAdmissionDenied, http.StatusForbidden, "not_admitted"},
		{"kernel: tenant suspended", sk.ErrTenantSuspended, http.StatusForbidden, "not_admitted"},
		{"kernel: membership stale", sk.ErrMembershipStale, http.StatusForbidden, "not_admitted"},
		{"kernel: placement mismatch", sk.ErrPlacementMismatch, http.StatusForbidden, "not_admitted"},
		{"kernel: admission stale", sk.ErrAdmissionStale, http.StatusForbidden, "not_admitted"},
		{"kernel: scope mismatch", sk.ErrScopeMismatch, http.StatusForbidden, "not_admitted"},
		{"kernel: system actor forbidden", sk.ErrSystemActorForbidden, http.StatusForbidden, "not_admitted"},

		{"malformed request", application.ErrMalformedRequest, http.StatusBadRequest, "invalid_request"},
		{"invalid requested tenant", domain.ErrInvalidRequestedTenant, http.StatusBadRequest, "invalid_request"},
		{"invalid membership", domain.ErrInvalidMembership, http.StatusBadRequest, "invalid_request"},
		{"invalid entitlement", domain.ErrInvalidEntitlement, http.StatusBadRequest, "invalid_request"},
		{"invalid placement", domain.ErrInvalidPlacement, http.StatusBadRequest, "invalid_request"},
		{"invalid region", domain.ErrInvalidRegion, http.StatusBadRequest, "invalid_request"},
		{"invalid residency", domain.ErrInvalidResidency, http.StatusBadRequest, "invalid_request"},
		{"invalid bounded context", domain.ErrInvalidBoundedContext, http.StatusBadRequest, "invalid_request"},
		{"invalid writer id", domain.ErrInvalidWriterId, http.StatusBadRequest, "invalid_request"},
		{"invalid provisioning request", domain.ErrInvalidProvisioningRequest, http.StatusBadRequest, "invalid_request"},
		{"invalid export run", domain.ErrInvalidExportRun, http.StatusBadRequest, "invalid_request"},
		{"invalid offboarding run", domain.ErrInvalidOffboardingRun, http.StatusBadRequest, "invalid_request"},

		{"tenant tombstoned", application.ErrTenantTombstoned, http.StatusConflict, "illegal_transition"},
		{"invalid lifecycle transition", domain.ErrInvalidLifecycleTransition, http.StatusConflict, "illegal_transition"},
		{"invalid placement transition", domain.ErrInvalidPlacementTransition, http.StatusConflict, "illegal_transition"},
		{"offboarding run not open", domain.ErrOffboardingRunNotOpen, http.StatusConflict, "illegal_transition"},
		{"legal hold already decided", domain.ErrLegalHoldAlreadyDecided, http.StatusConflict, "legal_hold_already_decided"},
		{"legal hold undecided", domain.ErrLegalHoldUndecided, http.StatusUnprocessableEntity, "legal_hold_undecided"},

		{"missing port", application.ErrMissingPort, http.StatusInternalServerError, "internal_error"},
		{"a port error passed through", errors.New("registry unavailable"), http.StatusInternalServerError, "internal_error"},
		{"a wrapped refusal is still the refusal", fmt.Errorf("loading: %w", application.ErrNotAMember), http.StatusForbidden, "not_admitted"},
		{"a wrapped port error is still internal", fmt.Errorf("loading: %w", errors.New("timeout")), http.StatusInternalServerError, "internal_error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, p := statusFor(tc.err)
			if status != tc.status || p.Code != tc.code {
				t.Fatalf("got %d %q, want %d %q", status, p.Code, tc.status, tc.code)
			}
			if tc.code == "" {
				return
			}
			if p.Message != refusals[tc.code].Message {
				t.Errorf("message = %q, want the fixed message for %s", p.Message, tc.code)
			}
			if tc.err != nil && strings.Contains(p.Message, tc.err.Error()) {
				t.Errorf("the message repeats the cause: %q", p.Message)
			}
		})
	}
}

// Which codes have a producer, and which are still allocated against nothing.
//
// This test is the one the earlier version of itself said would change when a
// route reached a reserved code. The platform administration family reached
// five of them — illegal_transition, version_conflict, tenant_not_found,
// membership_not_found and the newly allocated membership_exists — and each
// carries the meaning it was reserved with, which is the point of allocating
// a code once. `run_not_found` is the last one with no producer: no run
// repository port exists in this context.
func TestRefusalCodeProducers(t *testing.T) {
	everyKnownError := []error{
		application.ErrMissingPort, application.ErrMalformedRequest, application.ErrUnverifiedPrincipal,
		application.ErrNotFound, application.ErrScopeMismatch, application.ErrTenantNotAdmissible,
		application.ErrNotAMember, application.ErrWrongCell, application.ErrResidencyViolation,
		application.ErrServiceNotAllowlisted,
		application.ErrNotPlatformScoped, application.ErrTenantNotFound, application.ErrMembershipNotFound,
		application.ErrMembershipExists, application.ErrVersionConflict, application.ErrIllegalTransition,
		application.ErrTenantTombstoned, application.ErrTenantIdNotReusable,
		domain.ErrInvalidLifecycleTransition, domain.ErrReceiptKindMismatch, domain.ErrReceiptOutOfSequence,
		domain.ErrReceiptScopeMismatch, domain.ErrInvalidBoundedContext, domain.ErrInvalidWriterId,
		domain.ErrInvalidAuthorityTransition, domain.ErrInvalidEntitlement, domain.ErrFeatureNotEntitled,
		domain.ErrQuotaExceeded, domain.ErrInvalidHolding, domain.ErrHoldingConflict, domain.ErrInvalidExportRun,
		domain.ErrExportRunNotOpen, domain.ErrNotInFrozenSet, domain.ErrAcknowledgementsOutstanding,
		domain.ErrInvalidErasureEntry, domain.ErrErasureRecordTombstoned, domain.ErrInvalidOffboardingRun,
		domain.ErrOffboardingRunNotOpen, domain.ErrLegalHoldUndecided, domain.ErrLegalHoldAlreadyDecided,
		domain.ErrLegalHoldApplies, domain.ErrInvalidPlacement, domain.ErrInvalidPlacementTransition,
		domain.ErrInvalidProvisioningRequest, domain.ErrInvalidProvisioningTransition, domain.ErrInvalidReservation,
		domain.ErrReservationNotOpen, domain.ErrReservationConflict, domain.ErrInvalidRegion,
		domain.ErrInvalidResidency, domain.ErrInvalidReceipt, domain.ErrInvalidRequestedTenant,
	}
	unproduced := map[string]bool{"run_not_found": true}
	for _, err := range everyKnownError {
		if _, p := statusFor(err); unproduced[p.Code] {
			t.Errorf("%v produces %s, which the register says nothing produces", err, p.Code)
		}
	}
	// Every other code in the register is reachable from some error. A code
	// nothing can produce is either a spelling mistake or a promise, and both
	// are worse than an absent code.
	for code := range refusals {
		if unproduced[code] {
			continue
		}
		produced := false
		for _, err := range everyKnownError {
			if _, p := statusFor(err); p.Code == code {
				produced = true
			}
		}
		// The four codes the transport raises itself, never from an error.
		switch code {
		case "invalid_request_body", "internal_error", "unauthenticated", "not_admitted":
			produced = true
		}
		if !produced {
			t.Errorf("%s is in the register, but statusFor never yields it and no handler raises it", code)
		}
	}
}

// The domain declares its errors with errors.New, so causeFor names them only
// through domainRefusals. A domain error missing from that list would be
// logged as *errors.errorString; this holds the list to the declarations.
func TestEveryDomainRefusalIsRenderedByName(t *testing.T) {
	fset := token.NewFileSet()
	declared := map[string]bool{}
	files, err := filepath.Glob(filepath.Join("..", "..", "domain", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			for i, name := range spec.Names {
				if i < len(spec.Values) && strings.HasPrefix(name.Name, "Err") && isErrorsNew(spec.Values[i]) {
					declared[name.Name] = true
				}
			}
			return true
		})
	}
	if len(declared) == 0 {
		t.Fatal("no domain errors were found; the test is not reading the domain")
	}
	source, err := os.ReadFile("problem.go")
	if err != nil {
		t.Fatal(err)
	}
	for name := range declared {
		if !strings.Contains(string(source), "\tdomain."+name+",\n") {
			t.Errorf("domain.%s is not in domainRefusals", name)
		}
	}
	if len(domainRefusals) != len(declared) {
		t.Errorf("domainRefusals has %d entries, the domain declares %d", len(domainRefusals), len(declared))
	}
	for _, sentinel := range domainRefusals {
		if got, want := causeFor(sentinel), "tenantmanagement_domain: "+sentinel.Error(); got != want {
			t.Errorf("causeFor = %q, want %q", got, want)
		}
	}
}

// A store's refusal reaches the log by its reason and fixed detail, under
// the transport's own code, and is still an internal error to the caller.
func TestAStoreRefusalIsLoggedByReason(t *testing.T) {
	err := fmt.Errorf("admitting: %w", application.NewStoreError(application.StorePlatformScope, errors.New("TENANT#"+tenanttest.TenantARaw)))
	got := causeFor(err)
	want := "*fmt.wrapError <- " + string(application.StorePlatformScope) + ": the platform scope has no tenant partition <- *errors.errorString"
	if got != want {
		t.Errorf("causeFor = %q, want %q", got, want)
	}
	if status, p := statusFor(err); status != http.StatusInternalServerError || p.Code != "internal_error" {
		t.Errorf("statusFor = %d %q, want 500 internal_error", status, p.Code)
	}
}

func isErrorsNew(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "errors" && sel.Sel.Name == "New"
}
