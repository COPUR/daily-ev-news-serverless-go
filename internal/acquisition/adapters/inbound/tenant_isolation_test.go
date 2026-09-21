package inbound_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The transport half of the release gate for this context. The question these
// answer is the one that matters at every boundary: can anything a caller
// writes — a path segment, a header, a body field, a cursor — choose which
// tenant it acts as?

// routesFor enumerates every route the adapter serves, with a body that would
// succeed for the tenant that owns the aggregates named. The isolation tests
// walk it so a route added later cannot be forgotten.
type route struct {
	name   string
	method string
	path   string
	body   any
}

func (r *rig) routesFor(tenant, policyId, runId string) []route {
	sources := r.sourcesPath(tenant)
	runs := r.runsPath(tenant)
	return []route{
		{"sources.list", http.MethodGet, sources, nil},
		{"sources.create", http.MethodPost, sources, r.registerBody("", "zes", "feed")},
		{"sources.create.subscription", http.MethodPost, sources + "/subscriptions", map[string]any{"definitionId": definitionIdRaw}},
		{"sources.change.enable", http.MethodPost, sources + "/" + policyId + "/enablement", map[string]any{"expectedVersion": 1}},
		{"sources.change.disable", http.MethodDelete, sources + "/" + policyId + "/enablement", map[string]any{"expectedVersion": 2}},
		{"sources.change.compliance", http.MethodPost, sources + "/" + policyId + "/compliance-revisions", map[string]any{"expectedVersion": 1, "compliance": r.compliance()}},
		{"acquisition.runs.start", http.MethodPost, runs, map[string]any{"sourcePolicyId": policyId, "batchLimit": 5}},
		{"acquisition.runs.record-item", http.MethodPost, runs + "/" + runId + "/items", r.itemBody(2, itemIdRaw, "item-1")},
		{"acquisition.runs.complete", http.MethodPost, runs + "/" + runId + "/completion", map[string]any{"expectedVersion": 2}},
		{"acquisition.runs.fail", http.MethodPost, runs + "/" + runId + "/failure", map[string]any{"expectedVersion": 2, "reason": "stopped"}},
	}
}

// The path segment is an assertion. When it disagrees with the admitted tenant,
// every route refuses — none of them helpfully reroutes to the admitted one.
func TestTenantIsolationPathTenantCannotSelectAnotherTenant(t *testing.T) {
	r := newRig(t)
	r.putDefinition(true)
	policy := r.registerAndEnable(tenanttest.TenantARaw, policyIdRaw)
	run := r.startRun(tenanttest.TenantARaw, policy["sourcePolicyId"].(string), runIdRaw, 5)

	// The principal stays tenant A's. The caller writes tenant B in the path.
	for _, rt := range r.routesFor(tenanttest.TenantBRaw, policy["sourcePolicyId"].(string), run["runId"].(string)) {
		t.Run(rt.name, func(t *testing.T) {
			resp, raw := r.do(rt.method, rt.path, rt.body)
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("status %d, want 403 (%s)", resp.StatusCode, raw)
			}
			if code := problemCode(t, raw); code != "not_admitted" {
				t.Errorf("code = %q, want not_admitted", code)
			}
		})
	}
	// Nothing landed in B's partition, and A's aggregates did not move.
	if n := r.store.rows(r.pair.B.Scope); n != 0 {
		t.Errorf("tenant B holds %d rows after requests it never made", n)
	}
	if version, _ := r.store.policyVersion(r.pair.A.Scope, policy["sourcePolicyId"].(string)); version != 2 {
		t.Errorf("A's policy moved to version %d", version)
	}

	// A malformed or sentinel tenant in the path is refused the same way.
	for _, bogus := range []string{"global", "public", "platform", "tnt_notarealtenantidentifier", ""} {
		resp, raw := r.do(http.MethodGet, "/v1/tenants/"+bogus+"/sources", nil)
		if bogus == "" {
			// An empty segment matches no route at all.
			if resp.StatusCode != http.StatusNotFound {
				t.Errorf("empty path tenant: status %d, want 404", resp.StatusCode)
			}
			continue
		}
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("path tenant %q: status %d, want 403 (%s)", bogus, resp.StatusCode, raw)
		}
	}
}

// An aggregate that exists for tenant A does not exist for tenant B: a read is
// empty, a command is not found, and B cannot tell "absent" from "someone
// else's".
func TestTenantIsolationAnAggregateOfTenantAIsInvisibleToTenantB(t *testing.T) {
	r := newRig(t)
	policy := r.registerAndEnable(tenanttest.TenantARaw, policyIdRaw)
	run := r.startRun(tenanttest.TenantARaw, policy["sourcePolicyId"].(string), runIdRaw, 5)

	r.principals.set(r.pair.B.Principal)

	resp, raw := r.do(http.MethodGet, r.sourcesPath(tenanttest.TenantBRaw), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("B's listing: %d %s", resp.StatusCode, raw)
	}
	var page struct {
		Items []map[string]any `json:"items"`
	}
	mustJSON(t, raw, &page)
	if len(page.Items) != 0 {
		t.Errorf("B's listing shows A's policies: %v", page.Items)
	}

	wantNotFound := map[string]string{
		"sources.change.enable":        "source_policy_not_found",
		"sources.change.disable":       "source_policy_not_found",
		"sources.change.compliance":    "source_policy_not_found",
		"acquisition.runs.start":       "source_policy_not_found",
		"acquisition.runs.record-item": "run_not_found",
		"acquisition.runs.complete":    "run_not_found",
		"acquisition.runs.fail":        "run_not_found",
	}
	for _, rt := range r.routesFor(tenanttest.TenantBRaw, policy["sourcePolicyId"].(string), run["runId"].(string)) {
		want, ok := wantNotFound[rt.name]
		if !ok {
			continue
		}
		t.Run(rt.name, func(t *testing.T) {
			resp, raw := r.do(rt.method, rt.path, rt.body)
			if resp.StatusCode != http.StatusNotFound {
				t.Fatalf("status %d, want 404 (%s)", resp.StatusCode, raw)
			}
			if code := problemCode(t, raw); code != want {
				t.Errorf("code = %q, want %q", code, want)
			}
		})
	}
	// A's aggregates are exactly as A left them.
	if version, _ := r.store.policyVersion(r.pair.A.Scope, policy["sourcePolicyId"].(string)); version != 2 {
		t.Errorf("A's policy moved to version %d", version)
	}
	if n := r.store.rows(r.pair.B.Scope); n != 0 {
		t.Errorf("tenant B holds %d rows", n)
	}
}

// Two tenants, the same policy, run and item ids, over the wire.
func TestTenantIsolationTwoTenantsHoldTheSameIdentifiersOverHttp(t *testing.T) {
	r := newRig(t)

	for _, who := range []tenanttest.Fixture{r.pair.A, r.pair.B} {
		r.principals.set(who.Principal)
		tenant := who.Tenant.String()
		created := r.register(tenant, policyIdRaw, "zes-"+who.Name, "feed")
		if created["sourcePolicyId"] != policyIdRaw {
			t.Fatalf("%s: policy id %v, want the shared one; the test is vacuous", who.Name, created["sourcePolicyId"])
		}
		enabled := r.enable(tenant, policyIdRaw, created["version"])
		run := r.startRun(tenant, enabled["sourcePolicyId"].(string), runIdRaw, 5)
		if run["runId"] != runIdRaw {
			t.Fatalf("%s: run id %v, want the shared one", who.Name, run["runId"])
		}
		resp, raw := r.do(http.MethodPost, r.runsPath(tenant)+"/"+runIdRaw+"/items", r.itemBody(run["version"], itemIdRaw, "item-1"))
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s record item: %d %s", who.Name, resp.StatusCode, raw)
		}
	}

	for _, who := range []tenanttest.Fixture{r.pair.A, r.pair.B} {
		r.principals.set(who.Principal)
		resp, raw := r.do(http.MethodGet, r.sourcesPath(who.Tenant.String()), nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s list: %d %s", who.Name, resp.StatusCode, raw)
		}
		var page struct {
			Items []struct {
				Key     string  `json:"key"`
				Version float64 `json:"version"`
			} `json:"items"`
		}
		mustJSON(t, raw, &page)
		if len(page.Items) != 1 || page.Items[0].Key != "zes-"+who.Name || page.Items[0].Version != 2 {
			t.Errorf("%s sees %+v — a row crossed the tenant boundary", who.Name, page.Items)
		}
	}
	if a, b := r.store.rows(r.pair.A.Scope), r.store.rows(r.pair.B.Scope); a != 2 || b != 2 {
		t.Errorf("rows: A=%d B=%d, want a policy and a run each", a, b)
	}
}

// A tenant header is not read at all. Sending one changes nothing.
func TestTenantIsolationTenantHeadersAreIgnored(t *testing.T) {
	r := newRig(t)
	resp, raw := r.do(http.MethodPost, r.sourcesPath(tenanttest.TenantARaw), r.registerBody("", "zes", "feed"),
		[2]string{"X-Tenant-Id", tenanttest.TenantBRaw},
		[2]string{"X-Tenant", tenanttest.TenantBRaw},
		[2]string{"X-Forwarded-Tenant", tenanttest.TenantBRaw},
	)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	if a, b := r.store.rows(r.pair.A.Scope), r.store.rows(r.pair.B.Scope); a != 1 || b != 0 {
		t.Fatalf("headers moved the write: A has %d rows, B has %d", a, b)
	}
}

// A cursor is opaque and belongs to the listing it came from. Presented under
// another tenant it selects nothing of the first tenant's.
func TestTenantIsolationACursorDoesNotCarryAcrossATenantSwitch(t *testing.T) {
	r := newRig(t)
	r.register(tenanttest.TenantARaw, "src_1111111111111111111111", "zes", "feed")
	r.register(tenanttest.TenantARaw, "src_2222222222222222222222", "esarj", "feed")
	resp, raw := r.do(http.MethodGet, r.sourcesPath(tenanttest.TenantARaw)+"?limit=1", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("A's page: %d %s", resp.StatusCode, raw)
	}
	var first struct {
		NextCursor string `json:"nextCursor"`
	}
	mustJSON(t, raw, &first)
	if first.NextCursor == "" {
		t.Fatal("no cursor to carry")
	}

	r.principals.set(r.pair.B.Principal)
	r.register(tenanttest.TenantBRaw, "src_3333333333333333333333", "voltrun", "feed")
	resp, raw = r.do(http.MethodGet, r.sourcesPath(tenanttest.TenantBRaw)+"?cursor="+first.NextCursor, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("B's page with A's cursor: %d %s", resp.StatusCode, raw)
	}
	var page struct {
		Items []struct {
			Key string `json:"key"`
		} `json:"items"`
	}
	mustJSON(t, raw, &page)
	for _, item := range page.Items {
		if item.Key != "voltrun" {
			t.Errorf("B's listing under A's cursor shows %q", item.Key)
		}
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
			r.principals.set(n.Principal)
			r.admission.set(n.Principal.Subject, n.Admission)
			// Advance the clock the handler is actually holding; replacing the
			// field would leave the handler on the original instant and quietly
			// turn the "stale" case into a fresh one.
			r.clock.Advance(n.At.Sub(r.clock.Now()))

			resp, raw := r.do(http.MethodGet, r.sourcesPath(tenanttest.TenantARaw), nil)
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
	r.principals.setErr(errors.New("token verification failed"))

	resp, raw := r.do(http.MethodPost, r.sourcesPath(tenanttest.TenantARaw), r.registerBody("", "zes", "feed"))
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status %d, want 401 (%s)", resp.StatusCode, raw)
	}
	if code := problemCode(t, raw); code != "unauthenticated" {
		t.Errorf("code = %q, want unauthenticated", code)
	}
	if asked := r.admission.questions(); len(asked) != 0 {
		t.Error("an unverified principal reached tenant management")
	}
	if n := r.store.rows(r.pair.A.Scope); n != 0 {
		t.Errorf("an unauthenticated request stored %d rows", n)
	}
}

func TestTenantIsolationADeniedAdmissionNeverReachesTheUseCase(t *testing.T) {
	r := newRig(t)
	r.admission.setErr(errors.New("not a member"))

	resp, raw := r.do(http.MethodPost, r.sourcesPath(tenanttest.TenantARaw), r.registerBody("", "zes", "feed"))
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status %d, want 403 (%s)", resp.StatusCode, raw)
	}
	if n := r.store.rows(r.pair.A.Scope); n != 0 {
		t.Errorf("a denied admission produced %d stored rows", n)
	}
}

// A capability the membership does not carry is refused, and it is refused the
// same way a foreign tenant is: a caller must not be able to tell "you are not
// in this tenant" from "you are, but you lack this capability".
func TestTenantIsolationAGrantTheMembershipLacksIsRefusedLikeAForeignTenant(t *testing.T) {
	r := newRig(t)
	created := r.register(tenanttest.TenantARaw, "", "zes", "feed")
	enablement := r.sourcesPath(tenanttest.TenantARaw) + "/" + created["sourcePolicyId"].(string) + "/enablement"

	// The foreign-tenant refusal, to compare against.
	foreign, foreignBody := r.do(http.MethodGet, r.sourcesPath(tenanttest.TenantBRaw), nil)
	if foreign.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign tenant: %d %s", foreign.StatusCode, foreignBody)
	}

	narrow := func(grants ...sk.Grant) {
		set, err := sk.NewGrantSet(grants...)
		if err != nil {
			t.Fatal(err)
		}
		admission := r.pair.A.Admission
		admission.TenantGrants = set
		r.admission.set(r.pair.A.Principal.Subject, admission)
	}

	cases := []struct {
		name   string
		grants []sk.Grant
		method string
		path   string
		body   any
	}{
		{"a read grant does not admit a create", []sk.Grant{application.GrantRead}, http.MethodPost, r.sourcesPath(tenanttest.TenantARaw), r.registerBody("", "zes", "feed")},
		{"a read grant does not admit a change", []sk.Grant{application.GrantRead}, http.MethodPost, enablement, map[string]any{"expectedVersion": created["version"]}},
		{"a read grant does not admit a run", []sk.Grant{application.GrantRead}, http.MethodPost, r.runsPath(tenanttest.TenantARaw), map[string]any{"sourcePolicyId": created["sourcePolicyId"], "batchLimit": 5}},
		{"an admin grant does not imply a read grant", []sk.Grant{application.GrantAdmin}, http.MethodGet, r.sourcesPath(tenanttest.TenantARaw), nil},
		{"no grant admits nothing", nil, http.MethodGet, r.sourcesPath(tenanttest.TenantARaw), nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			narrow(tc.grants...)
			resp, raw := r.do(tc.method, tc.path, tc.body)
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("status %d, want 403 (%s)", resp.StatusCode, raw)
			}
			if string(raw) != string(foreignBody) {
				t.Errorf("a missing grant and a foreign tenant are distinguishable:\n%s\n%s", raw, foreignBody)
			}
		})
	}
	if version, _ := r.store.policyVersion(r.pair.A.Scope, created["sourcePolicyId"].(string)); version != 1 {
		t.Errorf("a refused grant changed the policy: version %d", version)
	}
}

// A platform or system context is not a master key over a tenant's sources.
//
// Over HTTP a context is only ever derived from an admission decision, and a
// decision that names no tenant is refused before any use case runs. Beneath
// the transport, the platform context itself is refused by every use case,
// while a system principal scoped to one tenant is confined to that tenant —
// which is the shape FN-WRK-03 would call StartRun with.
func TestTenantIsolationAPlatformContextCannotActOnATenantRoute(t *testing.T) {
	r := newRig(t)
	created := r.register(tenanttest.TenantARaw, policyIdRaw, "zes", "feed")

	// A decision that admits to no tenant is a 403 at the door.
	untenanted := r.pair.A.Admission
	untenanted.Tenant = sk.TenantId{}
	r.admission.set(r.pair.A.Principal.Subject, untenanted)
	resp, raw := r.do(http.MethodGet, r.sourcesPath(tenanttest.TenantARaw), nil)
	if resp.StatusCode != http.StatusForbidden || problemCode(t, raw) != "not_admitted" {
		t.Fatalf("an untenanted admission: %d %s", resp.StatusCode, raw)
	}

	ctx := context.Background()
	platform := r.pair.Platform.Context
	state := application.PolicyStateCommand{AssertedTenant: tenanttest.TenantARaw, SourcePolicyId: policyIdRaw, ExpectedVersion: 1}
	refusals := map[string]error{}
	_, refusals["list"] = r.svc.ListPolicies(ctx, platform, tenanttest.TenantARaw, application.PageRequest{})
	_, refusals["register"] = r.svc.RegisterPrivateSource(ctx, platform, application.RegisterPrivateSourceCommand{AssertedTenant: tenanttest.TenantARaw, Key: "zes"})
	_, refusals["subscribe"] = r.svc.Subscribe(ctx, platform, application.SubscribeCommand{AssertedTenant: tenanttest.TenantARaw, DefinitionId: definitionIdRaw})
	_, refusals["enable"] = r.svc.Enable(ctx, platform, state)
	_, refusals["disable"] = r.svc.Disable(ctx, platform, state)
	_, refusals["revise"] = r.svc.ReviseCompliance(ctx, platform, application.ReviseComplianceCommand{AssertedTenant: tenanttest.TenantARaw, SourcePolicyId: policyIdRaw, ExpectedVersion: 1})
	_, refusals["start"] = r.svc.StartRun(ctx, platform, application.StartRunCommand{AssertedTenant: tenanttest.TenantARaw, SourcePolicyId: policyIdRaw, BatchLimit: 5})
	_, refusals["record"] = r.svc.RecordItem(ctx, platform, application.RecordItemCommand{AssertedTenant: tenanttest.TenantARaw, RunId: runIdRaw, ExpectedVersion: 1})
	_, refusals["complete"] = r.svc.CompleteRun(ctx, platform, application.FinishRunCommand{AssertedTenant: tenanttest.TenantARaw, RunId: runIdRaw, ExpectedVersion: 1})
	_, refusals["fail"] = r.svc.FailRun(ctx, platform, application.FinishRunCommand{AssertedTenant: tenanttest.TenantARaw, RunId: runIdRaw, ExpectedVersion: 1, Reason: "x"})
	for name, err := range refusals {
		if !errors.Is(err, application.ErrNotAdmitted) {
			t.Errorf("%s under the platform context: %v, want not admitted", name, err)
		}
	}

	// A system principal confined to A reads A and nothing else.
	system, err := sk.NewSystemTenantContext(sk.ServiceScheduler, r.pair.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	page, err := r.svc.ListPolicies(ctx, system, "", application.PageRequest{})
	if err != nil || len(page.Items) != 1 || page.Items[0].Id != created["sourcePolicyId"] {
		t.Errorf("a scheduler scoped to A could not read A: %v %+v", err, page)
	}
	if _, err := r.svc.ListPolicies(ctx, system, tenanttest.TenantBRaw, application.PageRequest{}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("a scheduler scoped to A asserted B: %v", err)
	}
}
