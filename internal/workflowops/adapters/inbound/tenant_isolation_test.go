package inbound_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

// The transport half of the isolation gate for Workflow operations. The
// question these answer is the one every boundary answers: can anything a
// caller writes choose which tenant it acts as, or see or move what another
// tenant's pipeline is doing?

// route is one of the ten operations, so a table can walk the whole surface
// with one principal.
type route struct {
	name   string
	method string
	path   func(tenant string) string
	body   any
}

func sub(action string) func(tenant string) string {
	return func(tenant string) string { return runPath(tenant, namedRun) + "/" + action }
}

func allRoutes() []route {
	return []route{
		{"runs.start", http.MethodPost, runsPath, startBody(nightlyKey)},
		{"runs.list", http.MethodGet, runsPath, nil},
		{"runs.get", http.MethodGet, func(t string) string { return runPath(t, namedRun) }, nil},
		{"runs.retry-stage", http.MethodPost, sub("stage-retries"), version(1)},
		{"runs.resume", http.MethodPost, sub("resumption"), version(1)},
		{"runs.abandon", http.MethodPost, sub("abandonment"), reasoned(1, "operator decision")},
		{"runs.fail", http.MethodPost, sub("failure"), reasoned(1, "incident")},
		{"stage-attempts", http.MethodPost, sub("stage-attempts"), version(1)},
		{"stage-completions", http.MethodPost, sub("stage-completions"), version(1)},
		{"stage-failures", http.MethodPost, sub("stage-failures"), reasoned(1, "the stage was told to fail")},
	}
}

// commandRoutes are the operations that act on a named run.
func commandRoutes() []route { return allRoutes()[3:] }

// The path segment is an assertion. When it disagrees with the admitted tenant,
// the request is refused on every route; it is never helpfully rerouted to the
// admitted one.
func TestTenantIsolationPathTenantCannotSelectAnotherTenant(t *testing.T) {
	for _, rt := range allRoutes() {
		t.Run(rt.name, func(t *testing.T) {
			r := newRig(t)
			r.store.seed(t, storedRun(t, r.pair.B.Scope, namedRun, domain.StateAccepted, domain.StageAcquire, 0, "", r.pair.Now))

			// The principal stays tenant A's. The caller writes tenant B in the path.
			resp, raw := r.do(rt.method, rt.path(tenanttest.TenantBRaw), rt.body)
			expectRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")

			// A malformed or sentinel tenant in the path is refused the same way.
			for _, bogus := range []string{"global", "public", "platform", "tnt_notarealtenantidentifier"} {
				resp, raw := r.do(rt.method, rt.path(bogus), rt.body)
				expectRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")
			}
			if r.store.runsIn(r.pair.A.Scope) != 0 {
				t.Error("a refused request wrote into tenant A's partition")
			}
			if got := r.getRunAs(r.pair.B, namedRun); got.State != "ACCEPTED" || got.Version != 3 {
				t.Errorf("tenant B's run was moved by a request tenant A's principal made: %+v", got)
			}
		})
	}
}

// getRunAs reads a run as the given fixture and restores tenant A's principal.
func (r *rig) getRunAs(who tenanttest.Fixture, run string) runBody {
	r.t.Helper()
	r.principals.set(who.Principal, nil)
	defer r.principals.set(r.pair.A.Principal, nil)
	return r.getRun(who.Tenant.String(), run)
}

// What tenant A is running is invisible to tenant B: every read answers as
// though the run never existed, and every command refuses it the same way.
func TestTenantIsolationATenantsRunsAreInvisibleToTheOther(t *testing.T) {
	r := newRig(t)
	started := r.startRun(tenanttest.TenantARaw, map[string]any{"idempotencyKey": nightlyKey, "runId": namedRun})
	if started.RunId != namedRun {
		t.Fatalf("runId = %q", started.RunId)
	}

	r.principals.set(r.pair.B.Principal, nil)
	b := tenanttest.TenantBRaw

	resp, raw := r.do(http.MethodGet, runPath(b, namedRun), nil)
	expectRefusal(t, resp, raw, http.StatusNotFound, "run_not_found")

	if page := r.page(runsPath(b)); len(page.Items) != 0 || page.NextCursor != nil {
		t.Errorf("tenant B lists tenant A's runs: %+v", page)
	}

	for _, rt := range commandRoutes() {
		resp, raw := r.do(rt.method, rt.path(b), rt.body)
		expectRefusal(t, resp, raw, http.StatusNotFound, "run_not_found")
	}

	// Nothing B did moved A's run, and A still sees it.
	if got := r.getRunAs(r.pair.A, namedRun); got != started {
		t.Errorf("tenant A's run after B's attempts = %+v, want %+v", got, started)
	}
	if r.store.runsIn(r.pair.B.Scope) != 0 {
		t.Error("tenant B's attempts wrote into its own partition")
	}
}

// Two tenants, the same run id and the same idempotency key, over the wire. The
// scope is what separates them; the identifiers do not.
func TestTenantIsolationIdenticalRunIdsAndKeysUnderAAndBDoNotCollide(t *testing.T) {
	r := newRig(t)
	body := map[string]any{"idempotencyKey": tenanttest.SharedIdempotencyKey, "runId": namedRun}
	for _, who := range []tenanttest.Fixture{r.pair.A, r.pair.B} {
		r.principals.set(who.Principal, nil)
		started := r.startRun(who.Tenant.String(), body)
		if started.RunId != namedRun || started.Reused {
			t.Fatalf("%s: started %+v", who.Name, started)
		}
	}
	if r.store.runsIn(r.pair.A.Scope) != 1 || r.store.runsIn(r.pair.B.Scope) != 1 {
		t.Fatal("the two tenants did not each record one run under the shared id and key")
	}

	// A drives its run; B's stays where it was, and B's key still names B's run.
	r.principals.set(r.pair.A.Principal, nil)
	moved := r.command(tenanttest.TenantARaw, namedRun, "stage-attempts", version(1), http.StatusAccepted)
	if moved.State != "RUNNING" || moved.Version != 2 {
		t.Fatalf("A's begin = %+v", moved)
	}
	r.principals.set(r.pair.B.Principal, nil)
	if got := r.getRun(tenanttest.TenantBRaw, namedRun); got.State != "ACCEPTED" || got.Version != 1 {
		t.Errorf("B's run moved when A's did: %+v", got)
	}
	if again := r.startRun(tenanttest.TenantBRaw, body); !again.Reused || again.State != "ACCEPTED" {
		t.Errorf("B's retry of its own key answered %+v", again)
	}
	r.principals.set(r.pair.A.Principal, nil)
	if again := r.startRun(tenanttest.TenantARaw, body); !again.Reused || again.State != "RUNNING" {
		t.Errorf("A's retry of its own key answered %+v", again)
	}
}

// An idempotency conflict is judged inside the admitted tenant only. Tenant B
// sending tenant A's key with another run id starts B's own run; each tenant
// naming the other's run id under the shared key is refused 409 against its own
// run, and the refusal names neither; a path naming the other tenant and a
// decision naming no tenant are refused before any key is read.
func TestTenantIsolationAnIdempotencyConflictIsJudgedWithinTheAdmittedTenant(t *testing.T) {
	r := newRig(t)
	a, b := tenanttest.TenantARaw, tenanttest.TenantBRaw
	key := tenanttest.SharedIdempotencyKey
	withRun := func(run string) map[string]any { return map[string]any{"idempotencyKey": key, "runId": run} }

	mine := r.startRun(a, withRun(namedRun))

	// Positive, tenant B: the same key with another run id is B's own new run.
	r.principals.set(r.pair.B.Principal, nil)
	if theirs := r.startRun(b, withRun(unknownRun)); theirs.RunId != unknownRun || theirs.Reused {
		t.Fatalf("tenant B's start under tenant A's key answered %+v", theirs)
	}

	// Negative, each tenant: the other tenant's run id under the shared key.
	for _, tc := range []struct {
		who    tenanttest.Fixture
		tenant string
		asks   string
	}{{r.pair.A, a, unknownRun}, {r.pair.B, b, namedRun}} {
		r.principals.set(tc.who.Principal, nil)
		resp, raw := r.do(http.MethodPost, runsPath(tc.tenant), withRun(tc.asks))
		expectRefusal(t, resp, raw, http.StatusConflict, "idempotency_conflict")
		for _, leak := range []string{namedRun, unknownRun, key, a, b} {
			if strings.Contains(string(raw), leak) {
				t.Errorf("%s's refusal names %q: %s", tc.who.Name, leak, raw)
			}
		}
	}

	// Negative, assertion: tenant B's principal naming tenant A in the path.
	r.principals.set(r.pair.B.Principal, nil)
	resp, raw := r.do(http.MethodPost, runsPath(a), withRun(unknownRun))
	expectRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")

	// Negative, platform: an admission decision naming no tenant.
	r.principals.set(r.pair.A.Principal, nil)
	unscoped := r.pair.A.Admission
	unscoped.Tenant = sk.TenantId{}
	r.admission.set(map[string]sk.AdmissionDecision{r.pair.A.Principal.Subject: unscoped}, nil)
	resp, raw = r.do(http.MethodPost, runsPath(a), withRun(unknownRun))
	expectRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")

	// Each tenant still holds exactly its one run, and A's did not move.
	if r.store.runsIn(r.pair.A.Scope) != 1 || r.store.runsIn(r.pair.B.Scope) != 1 {
		t.Errorf("runs: A %d, B %d; want 1 each", r.store.runsIn(r.pair.A.Scope), r.store.runsIn(r.pair.B.Scope))
	}
	r.admission.set(map[string]sk.AdmissionDecision{r.pair.A.Principal.Subject: r.pair.A.Admission}, nil)
	if got := r.getRun(a, namedRun); got != mine {
		t.Errorf("tenant A's run is now %+v, want %+v", got, mine)
	}
}

// Every admission failure looks the same from outside: the client learns that it
// was refused, never which of the checks refused it. On a read and on a command.
func TestTenantIsolationEveryAdmissionNegativeIsRefusedIdentically(t *testing.T) {
	for _, rt := range []route{allRoutes()[2], allRoutes()[0]} {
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
						t.Error("a refused admission recorded a run")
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
// use case, the platform fixture is refused by every operation, and a system
// principal confined to the tenant is still refused the two decisions that are
// a person's.
func TestTenantIsolationAPlatformOrSystemContextCannotActOnATenantRoute(t *testing.T) {
	r := newRig(t)
	unscoped := r.pair.A.Admission
	unscoped.Tenant = sk.TenantId{}
	r.admission.set(map[string]sk.AdmissionDecision{r.pair.A.Principal.Subject: unscoped}, nil)
	for _, rt := range allRoutes() {
		resp, raw := r.do(rt.method, rt.path(tenanttest.TenantARaw), rt.body)
		expectRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")
	}
	if r.store.runsIn(r.pair.A.Scope) != 0 {
		t.Error("a decision naming no tenant reached a use case")
	}

	ctx := context.Background()
	a := tenanttest.TenantARaw
	named := application.RunCommand{AssertedTenant: a, RunId: namedRun, ExpectedVersion: 1, Reason: "r"}
	useCases := func(tctx sk.TenantContext) map[string]func() error {
		run := func(f func(context.Context, sk.TenantContext, application.RunCommand) (application.RunResult, error)) func() error {
			return func() error { _, err := f(ctx, tctx, named); return err }
		}
		return map[string]func() error{
			"StartRun": func() error {
				_, err := r.svc.StartRun(ctx, tctx, application.StartRunCommand{AssertedTenant: a, IdempotencyKey: nightlyKey})
				return err
			},
			"GetRun":        func() error { _, err := r.svc.GetRun(ctx, tctx, a, namedRun); return err },
			"ListRuns":      func() error { _, err := r.svc.ListRuns(ctx, tctx, a, application.PageRequest{}); return err },
			"BeginStage":    run(r.svc.BeginStage),
			"CompleteStage": run(r.svc.CompleteStage),
			"FailStage":     run(r.svc.FailStage),
			"RetryStage":    run(r.svc.RetryStage),
			"ResumeRun":     run(r.svc.ResumeRun),
			"AbandonRun":    run(r.svc.AbandonRun),
			"FailRun":       run(r.svc.FailRun),
		}
	}
	for name, call := range useCases(r.pair.Platform.Context) {
		if err := call(); !errors.Is(err, application.ErrNotAdmitted) {
			t.Errorf("%s admitted the platform context: %v", name, err)
		}
	}

	// A worker confined to tenant A may drive the machine stages, but it may
	// not make the decisions that belong to a person.
	worker, err := sk.NewSystemTenantContext(sk.ServiceScheduler, r.pair.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	r.store.seed(t, storedRun(t, r.pair.A.Scope, namedRun, domain.StateAwaitingReview, domain.StageReview, 0, "", r.pair.Now))
	calls := useCases(worker)
	for _, name := range []string{"ResumeRun", "AbandonRun"} {
		if err := calls[name](); !errors.Is(err, application.ErrNotAdmitted) {
			t.Errorf("%s admitted a system principal: %v", name, err)
		}
	}
	// Read it back as tenant A's admitted person, which the store confirms.
	r.admission.set(map[string]sk.AdmissionDecision{r.pair.A.Principal.Subject: r.pair.A.Admission}, nil)
	if got := r.getRun(a, namedRun); got.State != "AWAITING_REVIEW" {
		t.Errorf("a system principal moved a run that waits for a person: %+v", got)
	}
}

// A tenant header is not read at all. Sending one changes nothing about where
// the write lands.
func TestTenantIsolationTenantHeadersAreIgnored(t *testing.T) {
	r := newRig(t)
	resp, raw := r.do(http.MethodPost, runsPath(tenanttest.TenantARaw), startBody(nightlyKey),
		[2]string{"X-Tenant-Id", tenanttest.TenantBRaw},
		[2]string{"X-Tenant", tenanttest.TenantBRaw},
		[2]string{"X-Forwarded-Tenant", tenanttest.TenantBRaw},
	)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	if a, b := r.store.runsIn(r.pair.A.Scope), r.store.runsIn(r.pair.B.Scope); a != 1 || b != 0 {
		t.Fatalf("headers moved the write: A has %d runs, B has %d", a, b)
	}
}

// A capability the membership does not carry is refused, and it is refused the
// same way a foreign tenant is, so a caller cannot learn its own membership by
// comparing the two answers.
func TestTenantIsolationAGrantTheMembershipLacksIsRefused(t *testing.T) {
	withOnly := func(t *testing.T, r *rig, grants ...sk.Grant) {
		t.Helper()
		decision := r.pair.A.Admission
		decision.TenantGrants = mustGrants(t, grants...)
		r.admission.set(map[string]sk.AdmissionDecision{r.pair.A.Principal.Subject: decision}, nil)
	}
	routes := allRoutes()
	readAndRecover := []sk.Grant{application.GrantRead, application.GrantRecover}
	runAndRecover := []sk.Grant{application.GrantRun, application.GrantRecover}
	readAndRun := []sk.Grant{application.GrantRead, application.GrantRun}
	cases := []struct {
		name   string
		grants []sk.Grant
		route  route
	}{
		{"read and recover do not imply run: start", readAndRecover, routes[0]},
		{"read and recover do not imply run: stage-attempts", readAndRecover, routes[7]},
		{"read and recover do not imply run: stage-completions", readAndRecover, routes[8]},
		{"read and recover do not imply run: stage-failures", readAndRecover, routes[9]},
		{"read and recover do not imply run: fail", readAndRecover, routes[6]},
		{"run and recover do not imply read: get", runAndRecover, routes[2]},
		{"run and recover do not imply read: list", runAndRecover, routes[1]},
		{"read and run do not imply recover: retry", readAndRun, routes[3]},
		{"read and run do not imply recover: resume", readAndRun, routes[4]},
		{"read and run do not imply recover: abandon", readAndRun, routes[5]},
		{"no grant can do nothing", nil, routes[0]},
	}
	// The body a foreign tenant gets, to compare against.
	foreign := newRig(t)
	foreignResp, foreignRaw := foreign.do(http.MethodGet, runsPath(tenanttest.TenantBRaw), nil)
	expectRefusal(t, foreignResp, foreignRaw, http.StatusForbidden, "not_admitted")

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			r.store.seed(t, storedRun(t, r.pair.A.Scope, namedRun, domain.StateStalled, domain.StageAcquire, 1, "kept failing", r.pair.Now))
			withOnly(t, r, tc.grants...)
			resp, raw := r.do(tc.route.method, tc.route.path(tenanttest.TenantARaw), tc.route.body)
			expectRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")
			if string(raw) != string(foreignRaw) {
				t.Errorf("a missing grant and a foreign tenant are distinguishable: %s vs %s", raw, foreignRaw)
			}
			if r.store.runsIn(r.pair.A.Scope) != 1 {
				t.Error("a refused grant reached a use case")
			}
			// Read it back with the full membership: the run did not move.
			withOnly(t, r, tenanttest.FullGrants...)
			if got := r.getRunAs(r.pair.A, namedRun); got.State != "STALLED" || got.Version != 3 {
				t.Errorf("a refused grant moved the run: %+v", got)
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
	if r.store.runsIn(r.pair.A.Scope) != 0 {
		t.Error("a denied admission produced stored rows")
	}
	if page := r.store.lastPage(); page.Limit != 0 {
		t.Error("a denied admission read the repository")
	}
}

// A cursor is opaque to the transport and scoped by the port: one tenant's
// cursor presented by another opens nothing of the first tenant's.
func TestTenantIsolationACursorIsNotAKeyIntoAnotherTenant(t *testing.T) {
	r := newRig(t)
	a, b := tenanttest.TenantARaw, tenanttest.TenantBRaw
	r.startRun(a, startBody("k-one"))
	r.startRun(a, startBody("k-two"))
	first := r.page(runsPath(a) + "?limit=1")
	if first.NextCursor == nil {
		t.Fatalf("no cursor: %+v", first)
	}

	r.principals.set(r.pair.B.Principal, nil)
	r.startRun(b, map[string]any{"idempotencyKey": nightlyKey, "runId": namedRun})
	page := r.page(runsPath(b) + "?limit=10&cursor=" + url.QueryEscape(*first.NextCursor))
	for _, item := range page.Items {
		if item.RunId != namedRun {
			t.Errorf("tenant A's cursor showed tenant B a run of A's: %+v", item)
		}
	}
	if got := r.store.lastPage(); got.Cursor != *first.NextCursor {
		t.Errorf("the cursor reached the port as %q", got.Cursor)
	}
}

func TestTenantIsolationADuplicateRunIdConflictIsScopedToTheCallersTenant(t *testing.T) {
	r := newRig(t)
	a, b := tenanttest.TenantARaw, tenanttest.TenantBRaw
	const keyA = "idem_a_111111111111111111"
	const keyB = "idem_b_222222222222222222"
	const keyFresh = "idem_f_333333333333333333"

	// Tenant A claims namedRun under keyA.
	r.startRun(a, map[string]any{"idempotencyKey": keyA, "runId": namedRun})

	// Tenant B using the same namedRun with keyB succeeds in B's own scope.
	r.principals.set(r.pair.B.Principal, nil)
	startedB := r.startRun(b, map[string]any{"idempotencyKey": keyB, "runId": namedRun})
	if startedB.RunId != namedRun || startedB.Reused {
		t.Fatalf("tenant B start with same runId = %+v, want new run %s", startedB, namedRun)
	}

	// Tenant A reusing namedRun under a fresh key is refused with 409 duplicate.
	r.principals.set(r.pair.A.Principal, nil)
	resp, raw := r.do(http.MethodPost, runsPath(a), map[string]any{"idempotencyKey": keyFresh, "runId": namedRun})
	expectRefusal(t, resp, raw, http.StatusConflict, "duplicate")
	for _, leak := range []string{namedRun, keyA, keyFresh, a, b, "workflow_"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("duplicate refusal leaked %q: %s", leak, raw)
		}
	}

	// Tenant B asserting Tenant A's path stops at admission before duplicate detection.
	r.principals.set(r.pair.B.Principal, nil)
	resp, raw = r.do(http.MethodPost, runsPath(a), map[string]any{"idempotencyKey": keyFresh, "runId": namedRun})
	expectRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")

	// Platform context naming Tenant A stops at admission as well.
	r.principals.set(r.pair.A.Principal, nil)
	unscoped := r.pair.A.Admission
	unscoped.Tenant = sk.TenantId{}
	r.admission.set(map[string]sk.AdmissionDecision{r.pair.A.Principal.Subject: unscoped}, nil)
	resp, raw = r.do(http.MethodPost, runsPath(a), map[string]any{"idempotencyKey": keyFresh, "runId": namedRun})
	expectRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")

	if r.store.runsIn(r.pair.A.Scope) != 1 || r.store.runsIn(r.pair.B.Scope) != 1 {
		t.Errorf("run counts = A:%d B:%d, want 1, 1", r.store.runsIn(r.pair.A.Scope), r.store.runsIn(r.pair.B.Scope))
	}
}
