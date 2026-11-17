package inbound_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The transport half of the isolation gate for Duplicate resolution. The
// question these answer is the one every boundary answers: can anything a
// caller writes choose which tenant it acts as, or see what another tenant
// decided?

// route is one of the seven operations, so a table can walk the whole surface
// with one principal.
type route struct {
	name   string
	method string
	path   func(tenant string) string
	body   any
}

func allRoutes() []route {
	return []route{
		{"dedup.runs.start", http.MethodPost, runsPath, map[string]any{}},
		{"dedup.runs.get", http.MethodGet, func(t string) string { return runsPath(t) + "/" + namedRun }, nil},
		{"dedup.clusters.list", http.MethodGet, clustersPath, nil},
		{"dedup.proposals.list", http.MethodGet, proposalsPath, nil},
		{"dedup.proposals.propose", http.MethodPost, proposalsPath, proposalBody("")},
		{"dedup.proposals.confirm", http.MethodPost, func(t string) string { return proposalsPath(t) + "/" + namedProposal + "/confirmation" }, nil},
		{"dedup.proposals.reject", http.MethodPost, func(t string) string { return proposalsPath(t) + "/" + namedProposal + "/rejection" }, nil},
	}
}

// The path segment is an assertion. When it disagrees with the admitted tenant,
// the request is refused on every route; it is never helpfully rerouted to the
// admitted one.
func TestTenantIsolationPathTenantCannotSelectAnotherTenant(t *testing.T) {
	for _, rt := range allRoutes() {
		t.Run(rt.name, func(t *testing.T) {
			r := newRig(t)
			// The principal stays tenant A's. The caller writes tenant B in the path.
			resp, raw := r.do(rt.method, rt.path(tenanttest.TenantBRaw), rt.body)
			expectRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")

			// A malformed or sentinel tenant in the path is refused the same way.
			for _, bogus := range []string{"global", "public", "platform", "tnt_notarealtenantidentifier"} {
				resp, raw := r.do(rt.method, rt.path(bogus), rt.body)
				expectRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")
			}
			if r.store.runsIn(r.pair.B.Scope) != 0 || r.store.proposalsIn(r.pair.B.Scope) != 0 {
				t.Error("a refused request wrote into tenant B's partition")
			}
		})
	}
}

// What tenant A decided is invisible to tenant B: every read answers as though
// the aggregate never existed, and every answer route refuses it the same way.
func TestTenantIsolationATenantsAggregatesAreInvisibleToTheOther(t *testing.T) {
	r := newRig(t)
	r.startRun(tenanttest.TenantARaw, map[string]any{"runId": namedRun})
	r.propose(tenanttest.TenantARaw, proposalBody(namedProposal))

	r.principals.set(r.pair.B.Principal, nil)
	b := tenanttest.TenantBRaw

	resp, raw := r.do(http.MethodGet, runsPath(b)+"/"+namedRun, nil)
	expectRefusal(t, resp, raw, http.StatusNotFound, "run_not_found")

	for _, path := range []string{clustersPath(b), proposalsPath(b)} {
		resp, raw := r.do(http.MethodGet, path, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d: %s", path, resp.StatusCode, raw)
		}
		var page struct {
			Items []map[string]any `json:"items"`
		}
		mustJSON(t, raw, &page)
		if len(page.Items) != 0 {
			t.Errorf("%s: tenant B sees tenant A's decisions: %s", path, raw)
		}
	}

	for _, transition := range []string{"confirmation", "rejection"} {
		resp, raw := r.do(http.MethodPost, proposalsPath(b)+"/"+namedProposal+"/"+transition, nil)
		expectRefusal(t, resp, raw, http.StatusNotFound, "proposal_not_found")
	}

	// Nothing B did answered A's question.
	r.principals.set(r.pair.A.Principal, nil)
	resp, raw = r.do(http.MethodGet, proposalsPath(tenanttest.TenantARaw), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	var page struct {
		Items []struct {
			State string `json:"state"`
		} `json:"items"`
	}
	mustJSON(t, raw, &page)
	if len(page.Items) != 1 || page.Items[0].State != "OPEN" {
		t.Errorf("tenant A's proposal after B's attempts = %s", raw)
	}
}

// Two tenants, the same run id and the same proposal id, over the wire. The
// scope is what separates them; the identifiers do not.
func TestTenantIsolationIdenticalAggregateIdsUnderAAndBDoNotCollide(t *testing.T) {
	r := newRig(t)
	for _, who := range []tenanttest.Fixture{r.pair.A, r.pair.B} {
		r.principals.set(who.Principal, nil)
		tenant := who.Tenant.String()
		started := r.startRun(tenant, map[string]any{"runId": namedRun})
		if started["runId"] != namedRun {
			t.Fatalf("%s: runId = %v", who.Name, started["runId"])
		}
		proposed := r.propose(tenant, withField(proposalBody(namedProposal), "rationale", "rationale for "+who.Name))
		if proposed["proposalId"] != namedProposal {
			t.Fatalf("%s: proposalId = %v", who.Name, proposed["proposalId"])
		}
	}
	if r.store.runsIn(r.pair.A.Scope) != 1 || r.store.runsIn(r.pair.B.Scope) != 1 {
		t.Fatal("the two tenants did not each record one pass under the shared id")
	}

	// A answers; B's question stays open and keeps B's text.
	r.principals.set(r.pair.A.Principal, nil)
	resp, raw := r.do(http.MethodPost, proposalsPath(tenanttest.TenantARaw)+"/"+namedProposal+"/confirmation", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("confirm: %d %s", resp.StatusCode, raw)
	}
	for _, who := range []tenanttest.Fixture{r.pair.A, r.pair.B} {
		r.principals.set(who.Principal, nil)
		resp, raw := r.do(http.MethodGet, proposalsPath(who.Tenant.String()), nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %s", who.Name, resp.StatusCode, raw)
		}
		var page struct {
			Items []struct {
				State     string `json:"state"`
				Rationale string `json:"rationale"`
				DecidedBy string `json:"decidedBy"`
			} `json:"items"`
		}
		mustJSON(t, raw, &page)
		if len(page.Items) != 1 || page.Items[0].Rationale != "rationale for "+who.Name {
			t.Fatalf("%s reads %s — content crossed the tenant boundary", who.Name, raw)
		}
		wantState, wantBy := "OPEN", ""
		if who.Name == r.pair.A.Name {
			wantState, wantBy = "CONFIRMED", tenanttest.SubjectA
		}
		if page.Items[0].State != wantState || page.Items[0].DecidedBy != wantBy {
			t.Errorf("%s: state %s by %q, want %s by %q", who.Name, page.Items[0].State, page.Items[0].DecidedBy, wantState, wantBy)
		}
	}
}

// Every admission failure looks the same from outside: the client learns that it
// was refused, never which of the checks refused it. On a read and on a command.
func TestTenantIsolationEveryAdmissionNegativeIsRefusedIdentically(t *testing.T) {
	for _, rt := range []route{allRoutes()[1], allRoutes()[0]} {
		t.Run(rt.name, func(t *testing.T) {
			var (
				wantStatus int
				wantBody   string
			)
			for i, n := range tenanttest.Paired(t).Negatives() {
				t.Run(n.Name, func(t *testing.T) {
					r := newRig(t)
					r.principals.set(n.Principal, nil)
					r.admission.set(map[string]sk.AdmissionDecision{n.Principal.Subject: n.Admission}, nil)
					// Advance the clock the handler is actually holding; replacing
					// the field would leave the handler on the original instant and
					// quietly turn the "stale" case into a fresh one.
					r.clock.Advance(n.At.Sub(r.clock.Now()))

					resp, raw := r.do(rt.method, rt.path(tenanttest.TenantARaw), rt.body)
					expectRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")
					if r.store.runsIn(r.pair.A.Scope) != 0 {
						t.Error("a refused admission recorded a pass")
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
		})
	}
}

// A request with no verified principal is a 401 on every route, and it never
// reaches Tenant Management: there is nothing to ask about.
func TestTenantIsolationAMissingPrincipalIs401AndNeverReachesAdmission(t *testing.T) {
	for _, rt := range allRoutes() {
		t.Run(rt.name, func(t *testing.T) {
			r := newRig(t)
			r.principals.set(sk.Principal{}, errors.New("token verification failed"))
			resp, raw := r.do(rt.method, rt.path(tenanttest.TenantARaw), rt.body)
			expectRefusal(t, resp, raw, http.StatusUnauthorized, "unauthenticated")
			if asked := r.admission.questions(); len(asked) != 0 {
				t.Errorf("an unverified principal reached tenant management: %v", asked)
			}
		})
	}
}

// A platform or system context has no place on a tenant route. Over HTTP an
// admission decision naming no tenant fails closed before any use case; at the
// use case, the platform fixture is refused by every operation.
func TestTenantIsolationAPlatformContextCannotActOnATenantRoute(t *testing.T) {
	r := newRig(t)
	unscoped := r.pair.A.Admission
	unscoped.Tenant = sk.TenantId{}
	r.admission.set(map[string]sk.AdmissionDecision{r.pair.A.Principal.Subject: unscoped}, nil)
	for _, rt := range allRoutes() {
		resp, raw := r.do(rt.method, rt.path(tenanttest.TenantARaw), rt.body)
		expectRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")
	}
	if r.store.runsIn(r.pair.A.Scope) != 0 || r.store.proposalsIn(r.pair.A.Scope) != 0 {
		t.Error("a decision naming no tenant reached a use case")
	}

	ctx := context.Background()
	platform := r.pair.Platform.Context
	calls := map[string]func() error{
		"RunDedup": func() error {
			_, err := r.svc.RunDedup(ctx, platform, application.RunDedupCommand{AssertedTenant: tenanttest.TenantARaw})
			return err
		},
		"GetRun": func() error {
			_, err := r.svc.GetRun(ctx, platform, tenanttest.TenantARaw, namedRun)
			return err
		},
		"ListClusters": func() error {
			_, err := r.svc.ListClusters(ctx, platform, tenanttest.TenantARaw, application.PageRequest{})
			return err
		},
		"GetCluster": func() error {
			_, err := r.svc.GetCluster(ctx, platform, tenanttest.TenantARaw, namedProposal)
			return err
		},
		"ListProposals": func() error {
			_, err := r.svc.ListProposals(ctx, platform, tenanttest.TenantARaw, application.PageRequest{})
			return err
		},
		"ProposeMerge": func() error {
			_, err := r.svc.ProposeMerge(ctx, platform, application.ProposeMergeCommand{AssertedTenant: tenanttest.TenantARaw, ProposalId: namedProposal, Model: modelName})
			return err
		},
		"AnswerProposal": func() error {
			_, err := r.svc.AnswerProposal(ctx, platform, application.AnswerProposalCommand{AssertedTenant: tenanttest.TenantARaw, ProposalId: namedProposal, Confirm: true})
			return err
		},
	}
	for name, call := range calls {
		if err := call(); !errors.Is(err, application.ErrNotAdmitted) {
			t.Errorf("%s admitted the platform context: %v", name, err)
		}
	}
}

// A tenant header is not read at all. Sending one changes nothing about where
// the write lands.
func TestTenantIsolationTenantHeadersAreIgnored(t *testing.T) {
	r := newRig(t)
	resp, raw := r.do(http.MethodPost, runsPath(tenanttest.TenantARaw), map[string]any{},
		[2]string{"X-Tenant-Id", tenanttest.TenantBRaw},
		[2]string{"X-Tenant", tenanttest.TenantBRaw},
		[2]string{"X-Forwarded-Tenant", tenanttest.TenantBRaw},
	)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	if a, b := r.store.runsIn(r.pair.A.Scope), r.store.runsIn(r.pair.B.Scope); a != 1 || b != 0 {
		t.Fatalf("headers moved the write: A has %d passes, B has %d", a, b)
	}
}

// A capability the membership does not carry is refused, and it is refused the
// same way a foreign tenant is, so a caller cannot learn its own membership by
// comparing the two answers.
func TestTenantIsolationAGrantTheMembershipLacksIsRefused(t *testing.T) {
	withOnly := func(t *testing.T, r *rig, grants ...sk.Grant) {
		t.Helper()
		set, err := sk.NewGrantSet(grants...)
		if err != nil {
			t.Fatal(err)
		}
		decision := r.pair.A.Admission
		decision.TenantGrants = set
		r.admission.set(map[string]sk.AdmissionDecision{r.pair.A.Principal.Subject: decision}, nil)
	}
	routes := allRoutes()
	cases := []struct {
		name   string
		grants []sk.Grant
		route  route
	}{
		{"read does not imply run: start", []sk.Grant{application.GrantRead, application.GrantReview}, routes[0]},
		{"read does not imply run: propose", []sk.Grant{application.GrantRead, application.GrantReview}, routes[4]},
		{"run does not imply read: get", []sk.Grant{application.GrantRun, application.GrantReview}, routes[1]},
		{"run does not imply read: clusters", []sk.Grant{application.GrantRun, application.GrantReview}, routes[2]},
		{"run does not imply read: proposals", []sk.Grant{application.GrantRun, application.GrantReview}, routes[3]},
		{"run does not imply review: confirm", []sk.Grant{application.GrantRead, application.GrantRun}, routes[5]},
		{"run does not imply review: reject", []sk.Grant{application.GrantRead, application.GrantRun}, routes[6]},
		{"no grant can do nothing", nil, routes[0]},
	}
	// The body a foreign tenant gets, to compare against.
	foreign := newRig(t)
	foreignResp, foreignRaw := foreign.do(http.MethodGet, clustersPath(tenanttest.TenantBRaw), nil)
	expectRefusal(t, foreignResp, foreignRaw, http.StatusForbidden, "not_admitted")

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			withOnly(t, r, tc.grants...)
			resp, raw := r.do(tc.route.method, tc.route.path(tenanttest.TenantARaw), tc.route.body)
			expectRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")
			if string(raw) != string(foreignRaw) {
				t.Errorf("a missing grant and a foreign tenant are distinguishable: %s vs %s", raw, foreignRaw)
			}
			if r.store.runsIn(r.pair.A.Scope) != 0 || r.store.proposalsIn(r.pair.A.Scope) != 0 {
				t.Error("a refused grant reached a use case")
			}
		})
	}
}

// A denial from Tenant Management stops the request before the use case.
func TestTenantIsolationADeniedAdmissionNeverReachesTheUseCase(t *testing.T) {
	r := newRig(t)
	r.admission.set(nil, errors.New("not a member"))
	for _, rt := range allRoutes() {
		resp, raw := r.do(rt.method, rt.path(tenanttest.TenantARaw), rt.body)
		expectRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")
	}
	if r.store.runsIn(r.pair.A.Scope) != 0 || r.store.proposalsIn(r.pair.A.Scope) != 0 {
		t.Error("a denied admission produced stored rows")
	}
	if r.store.lastLimit() != 0 {
		t.Error("a denied admission read the candidate source")
	}
}
