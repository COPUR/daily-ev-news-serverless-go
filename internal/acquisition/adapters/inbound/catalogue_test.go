package inbound_test

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The platform catalogue: what a tenant may subscribe from, read under tenant
// admission from the platform scope, and what `platform-source-api` lists
// under a system context. The catalogue carries the endpoint, because a
// subscriber is entitled to know which host it would be reading; it never
// carries the platform's own promises to the source.

type catalogueWire struct {
	Items []struct {
		DefinitionId string `json:"definitionId"`
		Key          string `json:"key"`
		Method       string `json:"method"`
		Endpoint     string `json:"endpoint"`
		SourceType   string `json:"sourceType"`
		Enabled      bool   `json:"enabled"`
		Version      uint64 `json:"version"`
	} `json:"items"`
	NextCursor string `json:"nextCursor"`
}

func (r *rig) definitionsPath(tenant string) string { return r.sourcesPath(tenant) + "/definitions" }

func TestTheCatalogueListsPlatformDefinitionsForAnAdmittedTenant(t *testing.T) {
	r := newRig(t)
	def := r.putDefinition(true)

	resp, raw := r.do(http.MethodGet, r.definitionsPath(tenanttest.TenantARaw), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	wantHeaders(t, resp)
	var page catalogueWire
	mustJSON(t, raw, &page)
	if len(page.Items) != 1 || page.NextCursor != "" {
		t.Fatalf("page = %+v; want the one seeded definition and no cursor", page)
	}
	item := page.Items[0]
	if item.DefinitionId != def.Id().String() || item.Key != "epdk" || item.Method != "api" ||
		item.Endpoint != "https://example.com/register" || item.SourceType != "official" || !item.Enabled || item.Version != 2 {
		t.Errorf("item = %+v", item)
	}
	// The platform's promises to the source are not the tenant's to read.
	for _, absent := range []string{"userAgent", "robots", userAgent} {
		if strings.Contains(string(raw), absent) {
			t.Errorf("the catalogue carries %q", absent)
		}
	}
}

func TestTheCatalogueIsEmptyUntilPlatformAdministrationDefinesASource(t *testing.T) {
	r := newRig(t)
	resp, raw := r.do(http.MethodGet, r.definitionsPath(tenanttest.TenantARaw), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	var page catalogueWire
	mustJSON(t, raw, &page)
	if len(page.Items) != 0 {
		t.Fatalf("an empty catalogue lists %d items", len(page.Items))
	}
}

// The catalogue is one platform fact shared by every tenant; a subscription
// to it is one tenant's policy and nobody else's. Tenant A and Tenant B read
// the same definition; A's subscription is invisible in B's inventory.
func TestTenantIsolationThePlatformCatalogueIsSharedAndSubscriptionsAreNot(t *testing.T) {
	r := newRig(t)
	def := r.putDefinition(true)

	seen := map[string]string{}
	for _, tenant := range []struct {
		raw       string
		principal sk.Principal
	}{{tenanttest.TenantARaw, r.pair.A.Principal}, {tenanttest.TenantBRaw, r.pair.B.Principal}} {
		r.principals.set(tenant.principal)
		resp, raw := r.do(http.MethodGet, r.definitionsPath(tenant.raw), nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %s", tenant.raw, resp.StatusCode, raw)
		}
		var page catalogueWire
		mustJSON(t, raw, &page)
		if len(page.Items) != 1 || page.Items[0].DefinitionId != def.Id().String() {
			t.Fatalf("%s sees %+v", tenant.raw, page.Items)
		}
		seen[tenant.raw] = string(raw)
	}
	if seen[tenanttest.TenantARaw] != seen[tenanttest.TenantBRaw] {
		t.Fatal("the catalogue differs between tenants; it is one platform fact")
	}

	// A subscribes; B's inventory stays empty.
	r.principals.set(r.pair.A.Principal)
	resp, raw := r.do(http.MethodPost, r.sourcesPath(tenanttest.TenantARaw)+"/subscriptions", map[string]any{"definitionId": def.Id().String()})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("subscribe: %d %s", resp.StatusCode, raw)
	}
	r.principals.set(r.pair.B.Principal)
	resp, raw = r.do(http.MethodGet, r.sourcesPath(tenanttest.TenantBRaw), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("B's inventory: %d %s", resp.StatusCode, raw)
	}
	if strings.Contains(string(raw), `"sourcePolicyId"`) {
		t.Fatalf("A's subscription is visible to B: %s", raw)
	}

	// The path tenant is an assertion: A's member asking for B's catalogue
	// is refused like any other foreign-tenant read.
	r.principals.set(r.pair.A.Principal)
	resp, raw = r.do(http.MethodGet, r.definitionsPath(tenanttest.TenantBRaw), nil)
	if resp.StatusCode != http.StatusForbidden || problemCode(t, raw) != "not_admitted" {
		t.Fatalf("A reading under B's path: %d %s", resp.StatusCode, raw)
	}
}

// The catalogue needs the read grant, like the inventory, and refuses a
// membership that lacks it exactly like a foreign tenant.
func TestTheCatalogueNeedsTheReadGrant(t *testing.T) {
	r := newRig(t)
	r.putDefinition(true)
	set, err := sk.NewGrantSet("news:read")
	if err != nil {
		t.Fatal(err)
	}
	admission := r.pair.A.Admission
	admission.TenantGrants = set
	r.admission.set(r.pair.A.Principal.Subject, admission)

	resp, raw := r.do(http.MethodGet, r.definitionsPath(tenanttest.TenantARaw), nil)
	if resp.StatusCode != http.StatusForbidden || problemCode(t, raw) != "not_admitted" {
		t.Fatalf("without sources:read: %d %s", resp.StatusCode, raw)
	}
}

// --- the platform family --------------------------------------------------------

// stubPlatformContexts is the seam a harness fills. The test chooses what it
// yields, so the route's own guard is what is under test.
type stubPlatformContexts struct {
	ctx sk.TenantContext
	err error
}

func (s stubPlatformContexts) PlatformContext(*http.Request, sk.Principal) (sk.TenantContext, error) {
	return s.ctx, s.err
}

func platformServer(t *testing.T, r *rig, contexts inbound.PlatformContextSource) *httptest.Server {
	t.Helper()
	handler, err := inbound.NewPlatformHandler(r.svc, r.principals, r.clock, inbound.PlatformOptions{
		Contexts: contexts, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatalf("NewPlatformHandler: %v", err)
	}
	server := httptest.NewServer(handler.Routes())
	t.Cleanup(server.Close)
	return server
}

func getPlatform(t *testing.T, server *httptest.Server, query string) (*http.Response, []byte) {
	t.Helper()
	resp, err := http.Get(server.URL + inbound.PlatformSourcesPath + query)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, raw
}

// TestThePlatformFamilyAnswersOnlyUnderASystemContext is the DIA-041
// boundary as a test: `platform-source-api` lists the catalogue under the
// platform scope, and nothing that is not a system context in that scope is
// admitted. With no context source wired, which is every deployable's
// default, it refuses everything.
func TestThePlatformFamilyAnswersOnlyUnderASystemContext(t *testing.T) {
	r := newRig(t)
	def := r.putDefinition(false)
	system, err := sk.NewSystemTenantContext(sk.ServiceScheduler, sk.PlatformScope())
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name       string
		contexts   inbound.PlatformContextSource
		wantStatus int
		wantCode   string
	}{
		{"no context source wired", nil, http.StatusForbidden, "not_admitted"},
		{"the source refuses", stubPlatformContexts{err: errors.New("no")}, http.StatusForbidden, "not_admitted"},
		{"a tenant context is not a platform context", stubPlatformContexts{ctx: r.pair.A.Context}, http.StatusForbidden, "not_admitted"},
		{"a zero context", stubPlatformContexts{}, http.StatusForbidden, "not_admitted"},
		{"a system context under the platform scope", stubPlatformContexts{ctx: system}, http.StatusOK, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := platformServer(t, r, tc.contexts)
			resp, raw := getPlatform(t, server, "?limit=10")
			if resp.StatusCode != tc.wantStatus {
				t.Fatalf("status %d, want %d: %s", resp.StatusCode, tc.wantStatus, raw)
			}
			if tc.wantCode != "" {
				if code := problemCode(t, raw); code != tc.wantCode {
					t.Fatalf("code %q, want %q", code, tc.wantCode)
				}
				return
			}
			wantHeaders(t, resp)
			var page catalogueWire
			mustJSON(t, raw, &page)
			if len(page.Items) != 1 || page.Items[0].DefinitionId != def.Id().String() || page.Items[0].Enabled {
				t.Fatalf("page = %+v", page)
			}
		})
	}

	// The operator's own credential is verified before the seam is asked.
	r.principals.setErr(errors.New("no verified principal"))
	server := platformServer(t, r, stubPlatformContexts{ctx: system})
	resp, raw := getPlatform(t, server, "")
	if resp.StatusCode != http.StatusUnauthorized || problemCode(t, raw) != "unauthenticated" {
		t.Fatalf("unverified: %d %s", resp.StatusCode, raw)
	}
}

func TestNewPlatformHandlerRefusesAnIncompleteWiring(t *testing.T) {
	r := newRig(t)
	if _, err := inbound.NewPlatformHandler(nil, r.principals, r.clock, inbound.PlatformOptions{}); err == nil {
		t.Error("no service was accepted")
	}
	if _, err := inbound.NewPlatformHandler(r.svc, nil, r.clock, inbound.PlatformOptions{}); err == nil {
		t.Error("no principal source was accepted")
	}
	if _, err := inbound.NewPlatformHandler(r.svc, r.principals, nil, inbound.PlatformOptions{}); err == nil {
		t.Error("no clock was accepted")
	}
	// The application refuses the platform read for anything but a system
	// context, independently of the transport's guard.
	if _, err := r.svc.ListPlatformSourcesForPlatform(t.Context(), r.pair.A.Context, application.PageRequest{}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Fatalf("a tenant context read the platform catalogue: %v", err)
	}
}
