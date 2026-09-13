package outbound_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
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
	for name, handler := range cases {
		t.Run(name, func(t *testing.T) {
			server := admissionServer(t, handler)
			client, err := outbound.NewHTTPAdmission(server.URL, time.Second)
			if err != nil {
				t.Fatalf("NewHTTPAdmission: %v", err)
			}
			if _, err := client.Admit(httptest.NewRequest(http.MethodGet, "/", nil), verifiedPrincipal(), tenanttest.TenantARaw); err == nil {
				t.Fatal("an unexpected answer was accepted as an admission")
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
	if _, err := client.Admit(httptest.NewRequest(http.MethodGet, "/", nil), verifiedPrincipal(), tenanttest.TenantARaw); err == nil {
		t.Fatal("the client followed a redirect")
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
	if _, err := client.Admit(httptest.NewRequest(http.MethodGet, "/", nil), sk.Principal{Subject: "sub-1042"}, tenanttest.TenantARaw); err == nil {
		t.Error("an unverified principal was sent to tenant management")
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
