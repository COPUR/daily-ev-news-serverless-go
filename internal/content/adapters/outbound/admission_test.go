package outbound_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpjson"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func validAdmissionBody() map[string]any {
	return map[string]any{
		"admitted": true, "tenantId": tenanttest.TenantARaw, "subject": "sub-1042",
		"membershipVersion": 9, "entitlementVersion": 3, "lifecycle": "active",
		"epochs":    map[string]any{"lifecycle": 2, "authority": 5, "placement": 1, "recovery": 0},
		"placement": "cell-01", "decidedAt": "2026-09-12T08:00:00Z",
	}
}

func admissionServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

func verifiedPrincipal() sk.Principal {
	return sk.Principal{Subject: "sub-1042", Verified: true, Placement: "cell-01"}
}

func TestHTTPAdmissionTranslatesTheV1Contract(t *testing.T) {
	var askedTenant, askedSubject string
	server := admissionServer(t, func(w http.ResponseWriter, r *http.Request) {
		askedTenant = r.URL.Query().Get("tenant")
		askedSubject = r.URL.Query().Get("subject")
		_ = json.NewEncoder(w).Encode(validAdmissionBody())
	})

	client, err := outbound.NewHTTPAdmission(server.URL, time.Second)
	if err != nil {
		t.Fatalf("NewHTTPAdmission: %v", err)
	}
	decision, err := client.Admit(httptest.NewRequest(http.MethodGet, "/", nil), verifiedPrincipal(), tenanttest.TenantARaw)
	if err != nil {
		t.Fatalf("Admit: %v", err)
	}
	if !decision.Admitted || decision.Tenant.String() != tenanttest.TenantARaw {
		t.Errorf("decision = %+v", decision)
	}
	if decision.Lifecycle != sk.LifecycleActive || decision.MembershipVersion != 9 || decision.Epochs.Authority != 5 {
		t.Errorf("decision fields = %+v", decision)
	}
	if decision.DecidedAt.Location() != time.UTC {
		t.Error("decidedAt was not normalised to UTC")
	}
	if askedTenant != tenanttest.TenantARaw || askedSubject != "sub-1042" {
		t.Errorf("asked tenant=%q subject=%q", askedTenant, askedSubject)
	}
}

// Deny by default: anything but a clear, contract-shaped yes is a no, and the
// no names which failure it was by a fixed reason (N-67). What the log carries
// is the rendered cause, which must never repeat the subject, the requested
// tenant, the service's address or anything the far side wrote.
func TestHTTPAdmissionDeniesOnAnythingUnexpected(t *testing.T) {
	withBody := func(edit func(map[string]any)) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			body := validAdmissionBody()
			edit(body)
			_ = json.NewEncoder(w).Encode(body)
		}
	}
	cases := []struct {
		name    string
		handler http.HandlerFunc
		reason  httpauth.AdmissionFailureReason
		field   httpauth.AdmissionField
		status  int
		forbid  []string
	}{
		{name: "server error", handler: func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("stack trace from the far side"))
		}, reason: httpauth.AdmissionAnsweredNonOK, status: http.StatusInternalServerError, forbid: []string{"stack trace"}},
		{name: "forbidden", handler: func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) },
			reason: httpauth.AdmissionAnsweredNonOK, status: http.StatusForbidden},
		{name: "unknown field", handler: withBody(func(b map[string]any) { b["superpowers"] = true }),
			reason: httpauth.AdmissionOffContract, field: httpauth.AdmissionFieldBody, forbid: []string{"superpowers"}},
		{name: "bad tenant id", handler: withBody(func(b map[string]any) { b["tenantId"] = "global" }),
			reason: httpauth.AdmissionOffContract, field: httpauth.AdmissionFieldTenantId, forbid: []string{"global"}},
		{name: "bad timestamp", handler: withBody(func(b map[string]any) { b["decidedAt"] = "yesterday" }),
			reason: httpauth.AdmissionOffContract, field: httpauth.AdmissionFieldDecidedAt, forbid: []string{"yesterday"}},
		{name: "empty grant name", handler: withBody(func(b map[string]any) { b["grants"] = []string{"content.read", ""} }),
			reason: httpauth.AdmissionOffContract, field: httpauth.AdmissionFieldGrants},
		{name: "not json", handler: func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) },
			reason: httpauth.AdmissionOffContract, field: httpauth.AdmissionFieldBody, forbid: []string{"<html>"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := admissionServer(t, tc.handler)
			client, err := outbound.NewHTTPAdmission(server.URL, time.Second)
			if err != nil {
				t.Fatalf("NewHTTPAdmission: %v", err)
			}
			_, err = client.Admit(httptest.NewRequest(http.MethodGet, "/", nil), verifiedPrincipal(), tenanttest.TenantARaw)
			failure := requireAdmissionFailure(t, err, tc.reason)
			if failure.Field != tc.field || failure.Status != tc.status {
				t.Errorf("field = %q, status = %d; want %q, %d", failure.Field, failure.Status, tc.field, tc.status)
			}
			requireRenderedCauseIsClean(t, err, server.URL, append(tc.forbid, "sub-1042", tenanttest.TenantARaw)...)
		})
	}
}

// A service that does not answer, answers too late, or loses its caller is a
// failure of its own kind, told apart from a wrong answer.
func TestHTTPAdmissionNamesATransportFailure(t *testing.T) {
	t.Run("unreachable", func(t *testing.T) {
		server := httptest.NewServer(http.NotFoundHandler())
		endpoint := server.URL
		server.Close()
		client, err := outbound.NewHTTPAdmission(endpoint, time.Second)
		if err != nil {
			t.Fatalf("NewHTTPAdmission: %v", err)
		}
		_, err = client.Admit(httptest.NewRequest(http.MethodGet, "/", nil), verifiedPrincipal(), tenanttest.TenantARaw)
		requireAdmissionFailure(t, err, httpauth.AdmissionUnreachable)
		requireRenderedCauseIsClean(t, err, endpoint, "sub-1042", tenanttest.TenantARaw)
	})
	t.Run("timed out", func(t *testing.T) {
		// The handler holds the answer until the client gives up; no sleep.
		server := admissionServer(t, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
		client, err := outbound.NewHTTPAdmission(server.URL, 20*time.Millisecond)
		if err != nil {
			t.Fatalf("NewHTTPAdmission: %v", err)
		}
		_, err = client.Admit(httptest.NewRequest(http.MethodGet, "/", nil), verifiedPrincipal(), tenanttest.TenantARaw)
		requireAdmissionFailure(t, err, httpauth.AdmissionTimedOut)
		requireRenderedCauseIsClean(t, err, server.URL, "sub-1042", tenanttest.TenantARaw)
	})
	t.Run("canceled", func(t *testing.T) {
		server := admissionServer(t, func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(validAdmissionBody())
		})
		client, err := outbound.NewHTTPAdmission(server.URL, time.Second)
		if err != nil {
			t.Fatalf("NewHTTPAdmission: %v", err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err = client.Admit(httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx), verifiedPrincipal(), tenanttest.TenantARaw)
		requireAdmissionFailure(t, err, httpauth.AdmissionCanceled)
	})
}

// A redirect would let the far side move where this request is sent.
func TestHTTPAdmissionDoesNotFollowRedirects(t *testing.T) {
	elsewhere := admissionServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(validAdmissionBody())
	})
	server := admissionServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL, http.StatusTemporaryRedirect)
	})

	client, err := outbound.NewHTTPAdmission(server.URL, time.Second)
	if err != nil {
		t.Fatalf("NewHTTPAdmission: %v", err)
	}
	_, err = client.Admit(httptest.NewRequest(http.MethodGet, "/", nil), verifiedPrincipal(), tenanttest.TenantARaw)
	requireAdmissionFailure(t, err, httpauth.AdmissionRedirectRefused)
	requireRenderedCauseIsClean(t, err, elsewhere.URL, "sub-1042", tenanttest.TenantARaw)
}

// Tenant A and Tenant B share a subject shape and differ only in scope. Each
// is admitted to its own tenant, and each one's failure names the reason and
// neither tenant: a log line of one tenant's failed admission must not carry
// that tenant's id or the other's. A platform scope is not something
// admission answers, so an answer naming one is off contract at tenantId.
func TestTenantIsolationAdmissionFailuresNameNoTenant(t *testing.T) {
	pair := tenanttest.Paired(t)
	for _, f := range []tenanttest.Fixture{pair.A, pair.B} {
		t.Run(f.Name, func(t *testing.T) {
			raw := f.Tenant.String()
			ok := admissionServer(t, func(w http.ResponseWriter, r *http.Request) {
				body := validAdmissionBody()
				body["tenantId"], body["subject"] = r.URL.Query().Get("tenant"), r.URL.Query().Get("subject")
				_ = json.NewEncoder(w).Encode(body)
			})
			client, err := outbound.NewHTTPAdmission(ok.URL, time.Second)
			if err != nil {
				t.Fatalf("NewHTTPAdmission: %v", err)
			}
			decision, err := client.Admit(httptest.NewRequest(http.MethodGet, "/", nil), f.Principal, raw)
			if err != nil || decision.Tenant != f.Tenant || decision.Subject != f.Principal.Subject {
				t.Fatalf("decision = %+v, err = %v; want %s for %s", decision, err, raw, f.Principal.Subject)
			}

			down := admissionServer(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
			client, err = outbound.NewHTTPAdmission(down.URL, time.Second)
			if err != nil {
				t.Fatalf("NewHTTPAdmission: %v", err)
			}
			_, err = client.Admit(httptest.NewRequest(http.MethodGet, "/", nil), f.Principal, raw)
			requireAdmissionFailure(t, err, httpauth.AdmissionAnsweredNonOK)
			requireRenderedCauseIsClean(t, err, down.URL, tenanttest.TenantARaw, tenanttest.TenantBRaw, tenanttest.SubjectA, tenanttest.SubjectB)
		})
	}
	t.Run("platform", func(t *testing.T) {
		platform := admissionServer(t, func(w http.ResponseWriter, _ *http.Request) {
			body := validAdmissionBody()
			body["tenantId"] = sk.PlatformScope().String()
			_ = json.NewEncoder(w).Encode(body)
		})
		client, err := outbound.NewHTTPAdmission(platform.URL, time.Second)
		if err != nil {
			t.Fatalf("NewHTTPAdmission: %v", err)
		}
		_, err = client.Admit(httptest.NewRequest(http.MethodGet, "/", nil), pair.A.Principal, tenanttest.TenantARaw)
		failure := requireAdmissionFailure(t, err, httpauth.AdmissionOffContract)
		if failure.Field != httpauth.AdmissionFieldTenantId {
			t.Errorf("field = %q, want tenantId", failure.Field)
		}
	})
}

func requireAdmissionFailure(t *testing.T, err error, reason httpauth.AdmissionFailureReason) *httpauth.AdmissionFailure {
	t.Helper()
	var failure *httpauth.AdmissionFailure
	if !errors.As(err, &failure) {
		t.Fatalf("err = %v (%T), want an httpauth.AdmissionFailure", err, err)
	}
	if failure.Reason != reason {
		t.Fatalf("reason = %q, want %q", failure.Reason, reason)
	}
	return failure
}

// requireRenderedCauseIsClean renders err as an inbound adapter's log line
// would and checks that it starts with the failure's reason and carries none
// of forbid, nor the endpoint's host and port.
func requireRenderedCauseIsClean(t *testing.T, err error, endpoint string, forbid ...string) {
	t.Helper()
	rendered := httpjson.Cause(err, nil)
	var failure *httpauth.AdmissionFailure
	if errors.As(err, &failure) && !strings.HasPrefix(rendered, string(failure.Reason)+": ") {
		t.Errorf("rendered cause %q does not lead with its reason", rendered)
	}
	if u, perr := url.Parse(endpoint); perr == nil && u.Host != "" {
		forbid = append(forbid, u.Host)
	}
	for _, f := range forbid {
		if f != "" && strings.Contains(rendered, f) {
			t.Errorf("rendered cause %q carries %q", rendered, f)
		}
	}
}

func TestHTTPAdmissionRequiresAVerifiedPrincipalAndAnHTTPSEndpoint(t *testing.T) {
	server := admissionServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(validAdmissionBody())
	})
	client, err := outbound.NewHTTPAdmission(server.URL, 0)
	if err != nil {
		t.Fatalf("NewHTTPAdmission: %v", err)
	}
	_, err = client.Admit(httptest.NewRequest(http.MethodGet, "/", nil), sk.Principal{Subject: "sub-1042"}, tenanttest.TenantARaw)
	requireAdmissionFailure(t, err, httpauth.AdmissionPrincipalUnverified)

	if _, err := outbound.NewHTTPAdmission("http://admission.example.com/v1", time.Second); err == nil {
		t.Error("a plaintext remote endpoint was accepted")
	}
	if _, err := outbound.NewHTTPAdmission("https://admission.example.com/v1", time.Second); err != nil {
		t.Errorf("an https endpoint was refused: %v", err)
	}
	if _, err := outbound.NewHTTPAdmission("://not a url", time.Second); err == nil {
		t.Error("a malformed endpoint was accepted")
	}
	if !strings.HasPrefix(server.URL, "http://127.0.0.1") {
		t.Fatalf("the local test server moved: %s", server.URL)
	}
}
