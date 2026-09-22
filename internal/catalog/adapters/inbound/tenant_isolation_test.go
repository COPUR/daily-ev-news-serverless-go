package inbound_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/application"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The transport half of the release gate for this context. The question these
// answer is the one the platform does not get wrong: can anything a caller
// writes — a path segment, a header, a body field, an aggregate id — choose
// which tenant it acts as, or read what another tenant loaded?

// route is one mounted operation with a body that passes decoding, so that a
// refusal in these tests is the tenancy check and never the contract.
type route struct {
	name   string
	method string
	path   func(tenant string) string
	body   any
}

// everyRoute lists the twelve operations the adapter mounts, aimed at the
// aggregates the test is probing. The bodies are well formed on purpose.
func everyRoute(importId, productId string) []route {
	probe := digestOf("probe")
	return []route{
		{"catalog.state.get", http.MethodGet, catalogPath, nil},
		{"catalog.imports.list", http.MethodGet, importsPath, nil},
		{"catalog.import", http.MethodPost, importsPath, importBody(probe, 1)},
		{"catalog.imports.read-chunk", http.MethodPost, func(t string) string { return importPath(t, importId) + "/chunks" },
			map[string]any{"expectedVersion": 0, "chunk": 1, "chunkHash": probe, "products": []map[string]any{product("P-1", "Probe", "c")}}},
		{"catalog.imports.fail-chunk", http.MethodPost, func(t string) string { return importPath(t, importId) + "/chunk-failures" },
			map[string]any{"expectedVersion": 0, "chunk": 1, "problem": "unreadable"}},
		{"catalog.imports.validate", http.MethodPost, func(t string) string { return importPath(t, importId) + "/validation" },
			map[string]any{"expectedVersion": 0}},
		{"catalog.imports.reject", http.MethodPost, func(t string) string { return importPath(t, importId) + "/rejection" },
			map[string]any{"expectedVersion": 0, "reason": "probe"}},
		{"catalog.imports.activate", http.MethodPost, func(t string) string { return importPath(t, importId) + "/activation" },
			map[string]any{"expectedVersion": 0}},
		{"catalog.migrations.create", http.MethodPost, migrationsPath,
			map[string]any{"reason": "probe", "from": "c", "to": "d", "confirmation": ""}},
		{"catalog.migrations.rollback", http.MethodPost, rollbacksPath,
			map[string]any{"reason": "probe", "to": importId, "confirmation": ""}},
		{"catalog.products.list", http.MethodGet, productsPath, nil},
		{"catalog.products.get", http.MethodGet, func(t string) string { return productsPath(t) + "/" + productId }, nil},
	}
}

// The path segment is an assertion. When it disagrees with the admitted tenant,
// every route refuses — none helpfully reroutes to the admitted tenant, and a
// sentinel or malformed tenant is refused the same way.
func TestTenantIsolationPathTenantCannotSelectAnotherTenant(t *testing.T) {
	r := newRig(t)
	live := r.goLive(tenanttest.TenantARaw, "v1", product("A-1", "One", "c"))
	productId := r.firstProductId(tenanttest.TenantARaw)
	_, importVersion, _ := r.store.importView(r.pair.A.Scope, live)

	// The principal stays tenant A's. The caller writes another tenant in the path.
	for _, rt := range everyRoute(live, productId) {
		for _, asserted := range []string{tenanttest.TenantBRaw, "global", "public", "platform", "tnt_notarealtenantidentifier"} {
			t.Run(rt.name+"/"+asserted, func(t *testing.T) {
				resp, raw := r.do(rt.method, rt.path(asserted), rt.body)
				if resp.StatusCode != http.StatusForbidden {
					t.Fatalf("status %d, want 403 (%s)", resp.StatusCode, raw)
				}
				if code := problemCode(t, raw); code != "not_admitted" {
					t.Errorf("code = %q, want not_admitted", code)
				}
			})
		}
	}

	// Nothing landed anywhere: B holds no import, and A's is as it was.
	if n := r.store.importCount(r.pair.B.Scope); n != 0 {
		t.Errorf("tenant B holds %d imports after refused requests", n)
	}
	if _, version, _ := r.store.importView(r.pair.A.Scope, live); version != importVersion {
		t.Errorf("tenant A's import moved from version %d to %d", importVersion, version)
	}
}

// A tenant header is not read at all. Sending one changes nothing.
func TestTenantIsolationTenantHeadersAreIgnored(t *testing.T) {
	r := newRig(t)
	resp, raw := r.do(http.MethodPost, importsPath(tenanttest.TenantARaw), importBody(sourceHashFor(t, digestOf("file-1")), 1),
		[2]string{"X-Tenant-Id", tenanttest.TenantBRaw},
		[2]string{"X-Tenant", tenanttest.TenantBRaw},
		[2]string{"X-Forwarded-Tenant", tenanttest.TenantBRaw},
	)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	// The row landed in tenant A's partition, and nothing landed in B's.
	if a, b := r.store.importCount(r.pair.A.Scope), r.store.importCount(r.pair.B.Scope); a != 1 || b != 0 {
		t.Fatalf("headers moved the write: A has %d imports, B has %d", a, b)
	}
}

// Two tenants, the same import id, the same declared digest and the same SKU —
// which derives the same product id — over the wire. If a key, a source index
// or a product row could tell the two apart, it is because it carried the
// scope, not because the data differed.
func TestTenantIsolationTwoTenantsHoldTheSameImportAndProductIds(t *testing.T) {
	r := newRig(t)
	const sharedImport = "imp_2m9q4x7k3b8vn5htgpr61z"
	hash := digestOf("the same file")
	source := sourceHashFor(t, hash)

	productIds := map[string]string{}
	for _, who := range []tenanttest.Fixture{r.pair.A, r.pair.B} {
		r.principals.principal = who.Principal
		tenant := who.Tenant.String()
		created := r.expect(http.MethodPost, importsPath(tenant),
			map[string]any{"importId": sharedImport, "vendor": "Vendor " + who.Name, "sourceHash": source, "chunkCount": 1}, http.StatusAccepted)
		if created["importId"] != sharedImport {
			t.Fatalf("%s: importId = %v, want the shared one", who.Name, created["importId"])
		}
		read := r.readChunk(tenant, sharedImport, 1, 1, hash, []map[string]any{product("EV-1", "Charger for "+who.Name, "c")})
		validated := r.validate(tenant, sharedImport, num(read, "version"))
		r.activate(tenant, sharedImport, num(validated, "version"))
		productIds[who.Name] = r.firstProductId(tenant)
	}
	if productIds[r.pair.A.Name] != productIds[r.pair.B.Name] {
		t.Fatal("the two tenants did not derive the same product id; the test is vacuous")
	}

	for _, who := range []tenanttest.Fixture{r.pair.A, r.pair.B} {
		r.principals.principal = who.Principal
		tenant := who.Tenant.String()
		page := r.expect(http.MethodGet, importsPath(tenant), nil, http.StatusOK)
		items := page["items"].([]any)
		if len(items) != 1 || items[0].(map[string]any)["vendor"] != "Vendor "+who.Name {
			t.Errorf("%s lists %v — an import crossed the tenant boundary", who.Name, items)
		}
		one := r.expect(http.MethodGet, productsPath(tenant)+"/"+productIds[who.Name], nil, http.StatusOK)
		if want := "Charger for " + who.Name; one["name"] != want {
			t.Errorf("%s read %q, want %q — a product crossed the tenant boundary", who.Name, one["name"], want)
		}
		if state := r.expect(http.MethodGet, catalogPath(tenant), nil, http.StatusOK); state["activeImportId"] != sharedImport || num(state, "activations") != 1 {
			t.Errorf("%s catalogue = %v", who.Name, state)
		}
	}
}

// Tenant B, admitted to its own tenant, names what tenant A loaded. On every
// read the aggregate does not exist for B; on every command nothing runs; and
// A's aggregates are untouched afterwards.
func TestTenantIsolationTenantBCannotReachTenantAsAggregates(t *testing.T) {
	r := newRig(t)
	live := r.goLive(tenanttest.TenantARaw, "v1", product("A-1", "One", "c"))
	productId := r.firstProductId(tenanttest.TenantARaw)
	stateBefore, importVersionBefore, _ := r.store.importView(r.pair.A.Scope, live)
	activeBefore, catalogVersionBefore, _ := r.store.catalogView(r.pair.A.Scope)

	r.principals.principal = r.pair.B.Principal
	tenant := tenanttest.TenantBRaw

	// The reads: A's activation is invisible, A's import is absent, A's product is absent.
	if state := r.expect(http.MethodGet, catalogPath(tenant), nil, http.StatusOK); state["activeImportId"] != "" || num(state, "activations") != 0 {
		t.Errorf("tenant B sees tenant A's activation: %v", state)
	}
	if page := r.expect(http.MethodGet, importsPath(tenant), nil, http.StatusOK); len(page["items"].([]any)) != 0 {
		t.Errorf("tenant B lists tenant A's imports: %v", page["items"])
	}
	for _, path := range []string{productsPath(tenant), productsPath(tenant) + "/" + productId} {
		resp, raw := r.do(http.MethodGet, path, nil)
		if resp.StatusCode != http.StatusNotFound || problemCode(t, raw) != "product_not_found" {
			t.Errorf("GET %s: %d %s, want 404 product_not_found", path, resp.StatusCode, raw)
		}
	}

	// The commands that name A's import: not found for B, so nothing runs.
	for _, rt := range everyRoute(live, productId) {
		switch rt.name {
		case "catalog.imports.read-chunk", "catalog.imports.fail-chunk", "catalog.imports.validate", "catalog.imports.reject", "catalog.imports.activate":
			resp, raw := r.do(rt.method, rt.path(tenant), rt.body)
			if resp.StatusCode != http.StatusNotFound || problemCode(t, raw) != "import_not_found" {
				t.Errorf("%s: %d %s, want 404 import_not_found", rt.name, resp.StatusCode, raw)
			}
		}
	}

	// The governed commands: B's own catalogue has no live version to
	// reclassify, and A's version was never served to B, so it is no rollback
	// target. A preview is not a write, so the confirmed form is what is probed.
	resp, raw := r.do(http.MethodPost, migrationsPath(tenant), map[string]any{"reason": "probe", "from": "c", "to": "d", "confirmation": ""})
	if resp.StatusCode != http.StatusConflict || problemCode(t, raw) != "refused" {
		t.Errorf("migration: %d %s, want 409 refused", resp.StatusCode, raw)
	}
	resp, raw = r.do(http.MethodPost, rollbacksPath(tenant), map[string]any{"reason": "probe", "to": live, "confirmation": r.rollbackPhrase(tenant, live)})
	if resp.StatusCode != http.StatusConflict || problemCode(t, raw) != "not_activated" {
		t.Errorf("rollback: %d %s, want 409 not_activated", resp.StatusCode, raw)
	}

	// A is exactly as it was, and B still holds nothing.
	if state, version, ok := r.store.importView(r.pair.A.Scope, live); !ok || state != stateBefore || version != importVersionBefore {
		t.Errorf("tenant A's import changed: %s v%d -> %s v%d", stateBefore, importVersionBefore, state, version)
	}
	if active, version, ok := r.store.catalogView(r.pair.A.Scope); !ok || active != activeBefore || version != catalogVersionBefore {
		t.Errorf("tenant A's catalogue changed: %s v%d -> %s v%d", activeBefore, catalogVersionBefore, active, version)
	}
	if n := r.store.importCount(r.pair.B.Scope); n != 0 {
		t.Errorf("tenant B holds %d imports after refused requests", n)
	}
}

// Every admission failure looks the same from outside: the client learns that it
// was refused, never which of the checks refused it.
func TestTenantIsolationEveryAdmissionNegativeIsRefusedIdentically(t *testing.T) {
	var (
		wantStatus int
		wantBody   string
	)
	for i, n := range tenanttest.Paired(t).Negatives() {
		t.Run(n.Name, func(t *testing.T) {
			r := newRig(t)
			r.principals.principal = n.Principal
			r.admission.bySubject = map[string]sk.AdmissionDecision{n.Principal.Subject: n.Admission}
			// Advance the clock the handler is actually holding; replacing the
			// field would leave the handler on the original instant and quietly
			// turn the "stale" case into a fresh one.
			r.clock.Advance(n.At.Sub(r.clock.Now()))

			resp, raw := r.do(http.MethodGet, catalogPath(tenanttest.TenantARaw), nil)
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("status %d, want 403 (%s)", resp.StatusCode, raw)
			}
			if code := problemCode(t, raw); code != "not_admitted" {
				t.Errorf("code = %q, want not_admitted", code)
			}
			if i == 0 {
				wantStatus, wantBody = resp.StatusCode, string(raw)
				return
			}
			if resp.StatusCode != wantStatus || string(raw) != wantBody {
				t.Errorf("refusal for %q differs from the others; it tells the caller which check failed", n.Name)
			}
		})
	}
}

func TestTenantIsolationAnUnverifiedPrincipalNeverReachesAdmission(t *testing.T) {
	r := newRig(t)
	r.principals.err = errors.New("token verification failed")

	resp, raw := r.do(http.MethodGet, catalogPath(tenanttest.TenantARaw), nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status %d, want 401 (%s)", resp.StatusCode, raw)
	}
	if code := problemCode(t, raw); code != "unauthenticated" {
		t.Errorf("code = %q, want unauthenticated", code)
	}
	if len(r.admission.asked) != 0 {
		t.Error("an unverified principal reached tenant management")
	}
}

func TestTenantIsolationADeniedAdmissionNeverReachesTheUseCase(t *testing.T) {
	r := newRig(t)
	r.admission.err = errors.New("not a member")

	resp, raw := r.do(http.MethodPost, importsPath(tenanttest.TenantARaw), importBody(sourceHashFor(t, digestOf("file-1")), 1))
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status %d, want 403 (%s)", resp.StatusCode, raw)
	}
	if n := r.store.importCount(r.pair.A.Scope); n != 0 {
		t.Errorf("a denied admission produced %d stored imports", n)
	}
}

// A decision that names no tenant — the shape a platform-scope admission would
// have — cannot act on a tenant route, and neither can a decision for a tenant
// other than the one in the path. The transport can mint no system context at
// all: every context it derives comes from httpauth.TenantContextFor, which
// builds a member context or refuses, so a system principal on an operator
// route is not a case the wire can present.
func TestTenantIsolationADecisionForNoOrAnotherTenantIsRefused(t *testing.T) {
	r := newRig(t)
	noTenant := r.pair.A.Admission
	noTenant.Tenant = sk.TenantId{}
	otherTenant := r.pair.B.Admission
	otherTenant.Subject = r.pair.A.Principal.Subject

	for name, decision := range map[string]sk.AdmissionDecision{"no tenant": noTenant, "another tenant": otherTenant} {
		t.Run(name, func(t *testing.T) {
			r.admission.bySubject[r.pair.A.Principal.Subject] = decision
			resp, raw := r.do(http.MethodPost, importsPath(tenanttest.TenantARaw), importBody(sourceHashFor(t, digestOf("file-1")), 1))
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("status %d, want 403 (%s)", resp.StatusCode, raw)
			}
			if code := problemCode(t, raw); code != "not_admitted" {
				t.Errorf("code = %q, want not_admitted", code)
			}
		})
	}
	if a, b := r.store.importCount(r.pair.A.Scope), r.store.importCount(r.pair.B.Scope); a != 0 || b != 0 {
		t.Errorf("a refused decision wrote: A has %d imports, B has %d", a, b)
	}
}

// A capability the membership does not carry is refused on every route, and it
// is refused exactly as a foreign tenant is: a caller must not be able to tell
// "you are not in this tenant" from "you are, but you lack this capability".
func TestTenantIsolationAGrantTheMembershipLacksIsRefusedLikeAForeignTenant(t *testing.T) {
	r := newRig(t)
	live := r.goLive(tenanttest.TenantARaw, "v1", product("A-1", "One", "c"))
	productId := r.firstProductId(tenanttest.TenantARaw)
	_, importVersion, _ := r.store.importView(r.pair.A.Scope, live)

	readOnly := admissionWith(t, r.pair.A, application.GrantRead)
	adminOnly := admissionWith(t, r.pair.A, application.GrantAdmin)
	none := admissionWith(t, r.pair.A)

	// The reference refusal: tenant B's principal on tenant A's path.
	r.principals.principal = r.pair.B.Principal
	foreign, foreignRaw := r.do(http.MethodGet, catalogPath(tenanttest.TenantARaw), nil)
	if foreign.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign tenant: status %d (%s)", foreign.StatusCode, foreignRaw)
	}
	r.principals.principal = r.pair.A.Principal

	for _, rt := range everyRoute(live, productId) {
		// A read route needs catalog:read, so the lacking membership is the
		// admin-only one; a command needs catalog:admin, so it is read-only.
		lacking := readOnly
		if rt.method == http.MethodGet {
			lacking = adminOnly
		}
		for _, m := range []struct {
			name     string
			decision sk.AdmissionDecision
		}{{"lacking", lacking}, {"none", none}} {
			t.Run(rt.name+"/"+m.name, func(t *testing.T) {
				r.admission.bySubject[r.pair.A.Principal.Subject] = m.decision
				resp, raw := r.do(rt.method, rt.path(tenanttest.TenantARaw), rt.body)
				if resp.StatusCode != http.StatusForbidden {
					t.Fatalf("status %d, want 403 (%s)", resp.StatusCode, raw)
				}
				if code := problemCode(t, raw); code != "not_admitted" {
					t.Errorf("code = %q, want not_admitted", code)
				}
				if string(raw) != string(foreignRaw) {
					t.Errorf("a missing grant and a foreign tenant are distinguishable: %s vs %s", raw, foreignRaw)
				}
			})
		}
	}
	r.admission.bySubject[r.pair.A.Principal.Subject] = r.pair.A.Admission
	if _, version, _ := r.store.importView(r.pair.A.Scope, live); version != importVersion {
		t.Errorf("a refused grant changed the import: version %d -> %d", importVersion, version)
	}
}
