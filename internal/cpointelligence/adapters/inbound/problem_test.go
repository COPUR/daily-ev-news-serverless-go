package inbound

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The refusal set is closed. Every error the use cases or the domain can
// produce maps to one of six codes with a fixed message, and anything else is
// the fallthrough — never a new code minted at the point of failure.
func TestStatusForMapsTheClosedRefusalSet(t *testing.T) {
	throttled := errors.New("dynamodb: throttled")
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"no error", nil, http.StatusOK, ""},
		{"path tenant disagrees with the context", sk.ErrScopeMismatch, http.StatusForbidden, "not_admitted"},
		{"zero or invalid scope on a use case", application.ErrScopeRequired, http.StatusForbidden, "not_admitted"},
		{"membership lacks the grant", application.ErrForbidden, http.StatusForbidden, "not_admitted"},
		{"no such platform fact", application.ErrNotFound, http.StatusNotFound, "station_not_found"},
		{"malformed query", application.ErrInvalidQuery, http.StatusBadRequest, "invalid_request"},
		{"a port failed", fmt.Errorf("wrapped: %w", application.ErrReadFailed), http.StatusServiceUnavailable, "read_failed"},
		{"a domain identifier did not parse", domain.ErrInvalidId, http.StatusBadRequest, "invalid_request"},
		{"a domain socket type did not parse", domain.ErrInvalidSocket, http.StatusBadRequest, "invalid_request"},
		{"any other domain rule", domain.ErrInvalidStation, http.StatusBadRequest, "invalid_request"},
		{"anything else", throttled, http.StatusInternalServerError, "internal_error"},
	}
	messages := map[string]string{}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, p := statusFor(tc.err)
			if status != tc.wantStatus || p.Code != tc.wantCode {
				t.Fatalf("statusFor(%v) = %d %q, want %d %q", tc.err, status, p.Code, tc.wantStatus, tc.wantCode)
			}
			if tc.err == nil {
				return
			}
			// One code, one message: the message never varies with the cause.
			if seen, ok := messages[p.Code]; ok && seen != p.Message {
				t.Errorf("code %q has two messages: %q and %q", p.Code, seen, p.Message)
			}
			messages[p.Code] = p.Message
			if p.Message == "" || strings.Contains(p.Message, tc.err.Error()) || strings.Contains(p.Message, "dynamodb") {
				t.Errorf("message %q carries the cause", p.Message)
			}
		})
	}
	if len(messages) != 5 {
		t.Errorf("the use-case refusals span %d codes, want 5 (plus unauthenticated from httpauth)", len(messages))
	}
}

// untouched ports fail the test if a refused request ever reaches them.
type untouchedPlatform struct{ t *testing.T }

func (p untouchedPlatform) Station(context.Context, sk.DataScope, domain.StationId) (application.StationRecord, error) {
	p.t.Fatal("the platform reader was touched")
	return application.StationRecord{}, nil
}

func (p untouchedPlatform) ListStations(context.Context, sk.DataScope, application.StationFilter, int) ([]application.StationRecord, error) {
	p.t.Fatal("the platform reader was touched")
	return nil, nil
}

type untouchedWatches struct{ t *testing.T }

func (w untouchedWatches) Watches(context.Context, sk.TenantContext, []domain.StationId) ([]domain.WatchRef, error) {
	w.t.Fatal("the overlay reader was touched")
	return nil, nil
}

// A system context on a tenant use case is refused, and the adapter maps that
// refusal to the same 403 a foreign tenant gets. A system context holds no
// membership, so it holds no grant; that it happens to be scoped to the
// platform is not what refuses it.
func TestTenantIsolationASystemContextOnATenantUseCaseIsNotAdmitted(t *testing.T) {
	pair := tenanttest.Paired(t)
	queries, err := application.NewStationQueries(untouchedPlatform{t}, untouchedWatches{t}, pair.Clock)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, system := range []sk.TenantContext{pair.Platform.Context, systemScopedTo(t, pair.A.Scope)} {
		_, err := queries.StationForTenant(ctx, system, domain.StationId("epdk:4242"))
		status, p := statusFor(err)
		if status != http.StatusForbidden || p.Code != "not_admitted" {
			t.Errorf("system context %v on the detail: %d %q (%v)", system.Scope(), status, p.Code, err)
		}
		_, err = queries.ListForTenant(ctx, system, application.StationFilter{}, 10)
		if status, p := statusFor(err); status != http.StatusForbidden || p.Code != "not_admitted" {
			t.Errorf("system context %v on the list: %d %q (%v)", system.Scope(), status, p.Code, err)
		}
	}
	// And the mirror image: a tenant scope on a platform use case.
	_, err = queries.StationForPlatform(ctx, pair.A.Scope, domain.StationId("epdk:4242"))
	if status, p := statusFor(err); status != http.StatusForbidden || p.Code != "not_admitted" {
		t.Errorf("tenant scope on the platform detail: %d %q (%v)", status, p.Code, err)
	}
	_, err = queries.ListForPlatform(ctx, pair.A.Scope, application.StationFilter{}, 10)
	if status, p := statusFor(err); status != http.StatusForbidden || p.Code != "not_admitted" {
		t.Errorf("tenant scope on the platform list: %d %q (%v)", status, p.Code, err)
	}
}

func systemScopedTo(t *testing.T, scope sk.DataScope) sk.TenantContext {
	t.Helper()
	ctx, err := sk.NewSystemTenantContext(sk.ServiceReconciler, scope)
	if err != nil {
		t.Fatal(err)
	}
	return ctx
}
