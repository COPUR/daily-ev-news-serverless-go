package editorial_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The composition the deployable builds when the local development principal
// source is enabled: the real verifier in front of the real handler, reading
// the principal back through RequestContextPrincipals. Nothing here stubs the
// principal, which is the point — this is the path cmd/content-editorial-api
// wires, and the one that was unreachable before.

type localRig struct {
	t         *testing.T
	server    *httptest.Server
	key       []byte
	clock     *sk.FixedClock
	pair      tenanttest.Pair
	withLocal bool
}

func newLocalRig(t *testing.T, withLocal bool) *localRig {
	t.Helper()
	p := tenanttest.Paired(t)

	repo, gw := newArticleRepo(t), outbound.NewStaticMediaGateway()
	clock := sk.NewFixedClock(p.Now)
	svc, err := application.NewService(repo, gw, clock, sk.NewCountingIdGenerator("2m9q4x7k3b8vn5htgpr61z"))
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	admission := &stubAdmission{bySubject: map[string]sk.AdmissionDecision{
		p.A.Principal.Subject: p.A.Admission,
		p.B.Principal.Subject: p.B.Admission,
	}}

	handler, err := inbound.NewHandler(svc, inbound.RequestContextPrincipals{}, admission, clock, inbound.Options{
		MaxStaleness: tenanttest.AdmissionStaleness,
		MaxBodyBytes: 4 << 10,
		Logger:       slog.New(slog.NewJSONHandler(io.Discard, nil)),
		CursorKeys:   cursorKeys(t, cursorKey(t, "k1", "one")),
	})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}

	key := make([]byte, inbound.LocalTokenMinKeyBytes)
	for i := range key {
		key[i] = 0x3a ^ byte(i)
	}

	var routes http.Handler = handler.Routes()
	if withLocal {
		verifier, err := inbound.NewLocalTokenVerifier(key, clock, inbound.LocalTokenOptions{
			Placement: tenanttest.CellPrimary,
			Logger:    slog.New(slog.NewJSONHandler(io.Discard, nil)),
		})
		if err != nil {
			t.Fatalf("NewLocalTokenVerifier: %v", err)
		}
		routes = verifier.Middleware(routes)
	}

	server := httptest.NewServer(routes)
	t.Cleanup(server.Close)
	return &localRig{t: t, server: server, key: key, clock: clock, pair: p, withLocal: withLocal}
}

func (r *localRig) credential(subject string, lifetime time.Duration) string {
	r.t.Helper()
	token, err := inbound.SignLocalDevelopmentToken(r.key, subject, "ses-local-"+subject, r.clock.Now(), lifetime)
	if err != nil {
		r.t.Fatalf("minting: %v", err)
	}
	return "Local " + token
}

func (r *localRig) call(method, path, credential string, body any) (*http.Response, []byte) {
	r.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			r.t.Fatalf("marshal: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, r.server.URL+path, reader)
	if err != nil {
		r.t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if credential != "" {
		req.Header.Set("Authorization", credential)
	}
	resp, err := r.server.Client().Do(req)
	if err != nil {
		r.t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		r.t.Fatalf("read body: %v", err)
	}
	return resp, raw
}

func articles(tenant string) string { return "/v1/tenants/" + tenant + "/articles" }

func draftBody() map[string]any {
	return map[string]any{
		"headline": "Charging corridor opens",
		"body":     "The corridor went live with forty-two fast chargers this morning.",
		"locale":   "en",
	}
}

// The gap this change closes: with the source enabled, a credential-bearing
// request reaches the use case and creates an article.
func TestALocalCredentialReachesTheUseCaseOverHttp(t *testing.T) {
	r := newLocalRig(t, true)

	resp, raw := r.call(http.MethodPost, articles(tenanttest.TenantARaw),
		r.credential(r.pair.A.Principal.Subject, 5*time.Minute), draftBody())
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("draft: %d %s", resp.StatusCode, raw)
	}
	var created map[string]any
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if created["state"] != "DRAFT" {
		t.Fatalf("state = %v, want DRAFT", created["state"])
	}
}

// And the default composition is unchanged: no verifier, no principal, the same
// 401 the deployable gave before. This is the test ADR-0029 names as proving
// the source is off unless it is asked for.
func TestTheDefaultCompositionStillRefusesEveryRequest(t *testing.T) {
	r := newLocalRig(t, false)

	// Even presenting a credential that a wired verifier would accept.
	valid, err := inbound.SignLocalDevelopmentToken(r.key, r.pair.A.Principal.Subject, "ses-local-a", r.clock.Now(), 5*time.Minute)
	if err != nil {
		t.Fatalf("minting: %v", err)
	}
	for _, credential := range []string{"", "Local " + valid} {
		resp, raw := r.call(http.MethodPost, articles(tenanttest.TenantARaw), credential, draftBody())
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401: %s", resp.StatusCode, raw)
		}
		if !bytes.Contains(raw, []byte("unauthenticated")) {
			t.Fatalf("body = %s, want the unauthenticated refusal", raw)
		}
	}
}

// TestTenantIsolationALocalCredentialGrantsNoTenantAccess is the property that
// matters most: verifying a credential establishes a subject, and admission
// still decides which tenant that subject may act in. A credential minted for
// tenant A's subject reaches tenant B's routes and is refused there.
func TestTenantIsolationALocalCredentialGrantsNoTenantAccess(t *testing.T) {
	r := newLocalRig(t, true)
	credentialA := r.credential(r.pair.A.Principal.Subject, 5*time.Minute)

	// Its own tenant: admitted.
	resp, raw := r.call(http.MethodPost, articles(tenanttest.TenantARaw), credentialA, draftBody())
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("tenant A: %d %s", resp.StatusCode, raw)
	}

	// The other tenant: refused, and refused as not admitted rather than as
	// unauthenticated — the credential was fine, the authority was not.
	resp, raw = r.call(http.MethodPost, articles(tenanttest.TenantBRaw), credentialA, draftBody())
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("tenant B: %d %s, want 403", resp.StatusCode, raw)
	}
	if !bytes.Contains(raw, []byte("not_admitted")) {
		t.Fatalf("body = %s, want the not_admitted refusal", raw)
	}
}

// TestTenantIsolationAnExpiredLocalCredentialStopsWorkingMidSession proves the
// credential is bounded in time rather than for a session: the same credential
// that worked a minute ago is refused once the clock passes its expiry.
func TestTenantIsolationAnExpiredLocalCredentialStopsWorkingMidSession(t *testing.T) {
	r := newLocalRig(t, true)
	credential := r.credential(r.pair.A.Principal.Subject, 2*time.Minute)

	resp, raw := r.call(http.MethodPost, articles(tenanttest.TenantARaw), credential, draftBody())
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("before expiry: %d %s", resp.StatusCode, raw)
	}

	r.clock.Advance(3 * time.Minute)

	resp, raw = r.call(http.MethodPost, articles(tenanttest.TenantARaw), credential, draftBody())
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("after expiry: %d %s, want 401", resp.StatusCode, raw)
	}
}
