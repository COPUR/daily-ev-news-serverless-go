package editorial_test

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// upstreamMarker is text only the far side wrote. It must reach no log line
// and no body.
const upstreamMarker = "zzzTenantManagementSaidThis"

// admissionLogServer serves the editorial routes behind the real admission
// client, pointed at farSide, and logs to logs. It returns the base URL.
func admissionLogServer(t *testing.T, principal sk.Principal, farSide string, logs io.Writer) string {
	t.Helper()
	p := tenanttest.Paired(t)
	clock := sk.NewFixedClock(p.Now)
	svc, err := application.NewService(newArticleRepo(t), outbound.NewStaticMediaGateway(), clock, sk.NewCountingIdGenerator("2m9q4x7k3b8vn5htgpr61z"))
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	admission, err := outbound.NewHTTPAdmission(farSide, time.Second)
	if err != nil {
		t.Fatalf("NewHTTPAdmission: %v", err)
	}
	handler, err := inbound.NewHandler(svc, &stubPrincipals{principal: principal}, admission, clock, inbound.Options{
		MaxStaleness: tenanttest.AdmissionStaleness,
		MaxBodyBytes: 4 << 10,
		Logger:       slog.New(slog.NewJSONHandler(logs, nil)),
		CursorKeys:   cursorKeys(t, cursorKey(t, "k1", "one")),
	})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	server := httptest.NewServer(handler.Routes())
	t.Cleanup(server.Close)
	return server.URL
}

// deniedBody is the refusal a stubbed denial answers with, which a real
// admission failure must answer with byte for byte.
func deniedBody(t *testing.T) []byte {
	t.Helper()
	r := newRig(t)
	r.admission.err = errors.New("denied")
	resp, raw := r.do(http.MethodGet, r.articlesPath(tenanttest.TenantARaw), nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("stubbed denial: status %d (%s)", resp.StatusCode, raw)
	}
	return raw
}

// N-67, Content: a real admission failure is logged by its stable code and
// fixed detail, never by what Tenant Management sent or where the request
// went, and the caller's answer is unchanged.
//
// The refusal comes before any scope is admitted, so the line carries no
// scope of its own to assert. What each fixture asserts instead is that
// neither tenant's id, the subject or the far side's text reaches the line:
// the asserted tenant is the caller's input, and the other tenant's id is
// what the far side put in its answer.
func TestTenantIsolationAnAdmissionFailureIsLoggedByCodeAlone(t *testing.T) {
	p := tenanttest.Paired(t)
	answer := func(tenant string) []byte {
		raw, _ := json.Marshal(map[string]any{
			"admitted": true, "tenantId": tenant, "subject": p.A.Principal.Subject,
			"membershipVersion": 1, "entitlementVersion": 1, "lifecycle": "active",
			"epochs":    map[string]any{"lifecycle": 1, "authority": 1, "placement": 1, "recovery": 0},
			"placement": tenanttest.CellPrimary, "decidedAt": "2026-09-12T08:00:00Z",
			upstreamMarker: true,
		})
		return raw
	}
	cases := []struct {
		name      string
		principal sk.Principal
		asked     string
		farSide   http.HandlerFunc
		wantCause string
	}{
		{
			name: "tenant A, tenant management fails", principal: p.A.Principal, asked: tenanttest.TenantARaw,
			farSide: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(upstreamMarker + " " + tenanttest.TenantBRaw))
			},
			wantCause: "not_admitted <- editorial_admission_refused: tenant management answered other than 200",
		},
		{
			name: "tenant B, the answer names tenant A", principal: p.B.Principal, asked: tenanttest.TenantBRaw,
			farSide: func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write(answer(tenanttest.TenantARaw))
			},
			wantCause: "not_admitted <- editorial_admission_malformed: the admission answer is outside the v1 contract",
		},
		{
			name: "platform, the answer names a magic tenant", principal: p.A.Principal, asked: "platform",
			farSide: func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write(answer("global"))
			},
			wantCause: "not_admitted <- editorial_admission_malformed: the admission answer is outside the v1 contract",
		},
	}

	want := deniedBody(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			farSide := httptest.NewServer(tc.farSide)
			t.Cleanup(farSide.Close)
			var logs lockedBuffer
			base := admissionLogServer(t, tc.principal, farSide.URL, &logs)

			resp, err := http.Get(base + "/v1/tenants/" + tc.asked + "/articles")
			if err != nil {
				t.Fatalf("GET: %v", err)
			}
			raw, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusForbidden || string(raw) != string(want) {
				t.Errorf("answer %d %s, want 403 %s", resp.StatusCode, raw, want)
			}

			logged := logs.String()
			if !strings.Contains(logged, `"cause":"`+tc.wantCause) {
				t.Errorf("the log does not carry %q: %s", tc.wantCause, logged)
			}
			for _, text := range []string{
				upstreamMarker, tenanttest.TenantARaw, tenanttest.TenantBRaw, "global",
				tc.principal.Subject, farSide.URL,
			} {
				if strings.Contains(logged, text) {
					t.Errorf("the log carries %q: %s", text, logged)
				}
			}
		})
	}
}

// When Tenant Management cannot be reached at all, the cause says so by code;
// the transport's message, which quotes the URL with the subject and the
// tenant in its query, does not reach the line.
func TestAnUnreachableAdmissionIsLoggedByCodeAlone(t *testing.T) {
	p := tenanttest.Paired(t)
	farSide := httptest.NewServer(http.NotFoundHandler())
	farSide.Close()
	var logs lockedBuffer
	base := admissionLogServer(t, p.A.Principal, farSide.URL, &logs)

	resp, err := http.Get(base + "/v1/tenants/" + tenanttest.TenantARaw + "/articles")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status %d", resp.StatusCode)
	}
	logged := logs.String()
	if !strings.Contains(logged, `"cause":"not_admitted <- editorial_admission_unavailable: tenant management did not answer`) {
		t.Errorf("the log does not carry the code: %s", logged)
	}
	for _, text := range []string{tenanttest.TenantARaw, p.A.Principal.Subject, farSide.URL} {
		if strings.Contains(logged, text) {
			t.Errorf("the log carries %q: %s", text, logged)
		}
	}
}
