package outbound_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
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

// Deny by default: anything but a clear, contract-shaped yes is a no.
func TestHTTPAdmissionDeniesOnAnythingUnexpected(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"server error": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
		"forbidden":    func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) },
		"unknown field": func(w http.ResponseWriter, _ *http.Request) {
			body := validAdmissionBody()
			body["superpowers"] = true
			_ = json.NewEncoder(w).Encode(body)
		},
		"bad tenant id": func(w http.ResponseWriter, _ *http.Request) {
			body := validAdmissionBody()
			body["tenantId"] = "global"
			_ = json.NewEncoder(w).Encode(body)
		},
		"bad timestamp": func(w http.ResponseWriter, _ *http.Request) {
			body := validAdmissionBody()
			body["decidedAt"] = "yesterday"
			_ = json.NewEncoder(w).Encode(body)
		},
		"not json": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) },
	}
	// Each refusal is a port error whose code names the kind of failure (N-67).
	want := map[string]error{
		"server error":  application.ErrAdmissionRefused,
		"forbidden":     application.ErrAdmissionRefused,
		"unknown field": application.ErrAdmissionMalformed,
		"bad tenant id": application.ErrAdmissionMalformed,
		"bad timestamp": application.ErrAdmissionMalformed,
		"not json":      application.ErrAdmissionMalformed,
	}
	for name, handler := range cases {
		t.Run(name, func(t *testing.T) {
			server := admissionServer(t, handler)
			client, err := outbound.NewHTTPAdmission(server.URL, time.Second)
			if err != nil {
				t.Fatalf("NewHTTPAdmission: %v", err)
			}
			_, err = client.Admit(httptest.NewRequest(http.MethodGet, "/", nil), verifiedPrincipal(), tenanttest.TenantARaw)
			if err == nil {
				t.Fatal("an unexpected answer was accepted as an admission")
			}
			if !errors.Is(err, want[name]) {
				t.Errorf("err = %v, want %v", err, want[name])
			}
		})
	}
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
	if err == nil {
		t.Fatal("the client followed a redirect")
	}
	if !errors.Is(err, application.ErrAdmissionUnavailable) {
		t.Errorf("err = %v, want %v", err, application.ErrAdmissionUnavailable)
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
	if _, err := client.Admit(httptest.NewRequest(http.MethodGet, "/", nil), sk.Principal{Subject: "sub-1042"}, tenanttest.TenantARaw); !errors.Is(err, application.ErrAdmissionUnverified) {
		t.Errorf("an unverified principal was sent to tenant management: %v", err)
	}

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

// N-67: what the far side sent and where the request went stay out of the
// error's message. The URL carries the subject and the tenant as query values,
// and an upstream body may say anything; both are reachable only as the cause.
func TestHTTPAdmissionFailuresCarryAFixedDetailAndKeepTheirCause(t *testing.T) {
	const upstream = "zzzUpstreamSaidThis"
	server := admissionServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"admitted":true,"` + upstream + `":1}`))
	})
	client, err := outbound.NewHTTPAdmission(server.URL, time.Second)
	if err != nil {
		t.Fatalf("NewHTTPAdmission: %v", err)
	}
	_, err = client.Admit(httptest.NewRequest(http.MethodGet, "/", nil), verifiedPrincipal(), tenanttest.TenantARaw)
	var portErr *application.Error
	if !errors.As(err, &portErr) || portErr.Code != application.CodeAdmissionMalformed {
		t.Fatalf("err = %v, want a %s port error", err, application.CodeAdmissionMalformed)
	}
	if strings.Contains(err.Error(), upstream) {
		t.Errorf("the message carries the upstream text: %s", err)
	}
	if !strings.Contains(errors.Unwrap(err).Error(), upstream) {
		t.Errorf("the decoder's refusal is not the cause: %v", errors.Unwrap(err))
	}

	server.Close()
	_, err = client.Admit(httptest.NewRequest(http.MethodGet, "/", nil), verifiedPrincipal(), tenanttest.TenantARaw)
	if !errors.Is(err, application.ErrAdmissionUnavailable) {
		t.Fatalf("err = %v, want %v", err, application.ErrAdmissionUnavailable)
	}
	for _, text := range []string{tenanttest.TenantARaw, "sub-1042", "127.0.0.1"} {
		if strings.Contains(err.Error(), text) {
			t.Errorf("the message carries %q: %s", text, err)
		}
	}
}
