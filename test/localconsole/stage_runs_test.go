package main

import (
	"html"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

// runsHarness is the console with the Runs stage alone, over Tenant
// Management's real use case. Every refusal seen below is the route's.
func runsHarness(t *testing.T) *stageHarness {
	t.Helper()
	return newStageHarness(t, func(adm *admissions, clock sk.Clock, log *slog.Logger) []Stage {
		admission, err := adm.For("workflowops")
		if err != nil {
			t.Fatal(err)
		}
		stage, err := newRunsStage(admission, clock, log, "cell-local", testCursorKeys(t))
		if err != nil {
			t.Fatal(err)
		}
		return []Stage{stage}
	})
}

var expectedVersionRe = regexp.MustCompile(`name="expectedVersion" value="(\d+)"`)

// versionOn reads the version every form on a detail page carries, so a test
// acts from the page the way an operator would rather than from a count it
// keeps itself.
func versionOn(t *testing.T, body string) string {
	t.Helper()
	m := expectedVersionRe.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("the page carries no expectedVersion: %s", body[:min(600, len(body))])
	}
	return m[1]
}

// offers asserts which verb forms a detail page carries and which it hides.
func offers(t *testing.T, step, body string, present, absent []string) {
	t.Helper()
	for _, action := range present {
		if !strings.Contains(body, "/"+action+`"`) {
			t.Errorf("%s: the page does not offer %s", step, action)
		}
	}
	for _, action := range absent {
		if strings.Contains(body, "/"+action+`"`) {
			t.Errorf("%s: the page offers %s, which the table forbids from this state", step, action)
		}
	}
}

// TestTheRunsStageOffersExactlyTheTransitionTablesVerbs is ADR-0033's rule as
// a test: over every state, stage and attempt count, the states the two
// panels' verbs lead to are exactly the states the table reaches from there,
// nothing a verb offers is a pair the table forbids, and every offered verb
// has a route. The one stage move that is not a transition — completing a
// machine stage leaves the run RUNNING — is the aggregate's own exception and
// is excluded the way the aggregate excludes it.
func TestTheRunsStageOffersExactlyTheTransitionTablesVerbs(t *testing.T) {
	for _, from := range domain.AllRunStates() {
		want := map[domain.RunState]bool{}
		for _, to := range domain.ReachableFrom(from) {
			want[to] = true
		}
		got := map[domain.RunState]bool{}
		for _, stage := range domain.AllStages() {
			for _, attempts := range []uint32{0, 1, domain.MaxAttemptsPerStage} {
				recovery, harness := pipelineRunVerbsFor(string(from), string(stage), attempts)
				for _, v := range append(recovery, harness...) {
					to := domain.RunState(v.To)
					if to == from {
						if v.Action != "complete_stage" || from != domain.StateRunning {
							t.Errorf("%s at %s: %s offers a self-transition", from, stage, v.Action)
						}
						continue
					}
					if err := domain.CheckTransition(from, to); err != nil {
						t.Errorf("%s at %s: %s leads to %s, which the table forbids", from, stage, v.Action, to)
					}
					if _, routed := runVerbRoutes[v.Action]; !routed {
						t.Errorf("%s: verb %q has no route", from, v.Action)
					}
					got[to] = true
				}
			}
		}
		if len(got) != len(want) {
			t.Errorf("%s: the pages reach %v, the table allows %v", from, got, want)
		}
		for to := range want {
			if !got[to] {
				t.Errorf("%s: the table allows %s, no page offers a way there", from, to)
			}
		}
		if from.IsTerminal() {
			recovery, harness := pipelineRunVerbsFor(string(from), string(domain.StageAssemble), 1)
			if len(recovery)+len(harness) != 0 {
				t.Errorf("%s offers %v %v; it is terminal and gets no verbs at all", from, recovery, harness)
			}
		}
	}
	if recovery, harness := pipelineRunVerbsFor("NOT_A_STATE", string(domain.StageAcquire), 0); recovery != nil || harness != nil {
		t.Fatal("an unknown state produced verbs")
	}
	if recovery, harness := pipelineRunVerbsFor(string(domain.StateAccepted), "NOT_A_STAGE", 0); recovery != nil || harness != nil {
		t.Fatal("an unknown stage produced verbs")
	}
	// A spent budget hides the verbs that go through Begin and nothing else.
	recovery, _ := pipelineRunVerbsFor(string(domain.StateStalled), string(domain.StageNormalize), domain.MaxAttemptsPerStage)
	for _, v := range recovery {
		if v.Action == "retry_stage" {
			t.Error("a stalled run with its attempts spent still offers a retry the route would refuse")
		}
	}
}

// TestARunIsDrivenThroughThePagesAsTheDriveLoopDrivesIt walks one run from
// the start form to COMPLETED the way test/pipeline's drive loop walks it —
// begin, fail once, retry, complete to REVIEW, resume, complete to the end —
// asserting at each step what the page offers, what it hides and what the
// notice says. Nothing here reaches the service: the pages issue requests to
// /v1 and read the wire, exactly as a browser would.
func TestARunIsDrivenThroughThePagesAsTheDriveLoopDrivesIt(t *testing.T) {
	h := runsHarness(t)
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)

	// The list is empty and says so, and offers the start form with a key.
	rec := h.get(asA, "/runs")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "No runs for this tenant") {
		t.Fatalf("empty list: %d %s", rec.Code, head(rec, 600))
	}
	if !strings.Contains(body, `name="idempotencyKey" value="console-`) {
		t.Fatal("the start form carries no minted idempotency key")
	}
	for _, absent := range []string{"<script", `name="runId"`, `name="expectedVersion"`} {
		if strings.Contains(body, absent) {
			t.Errorf("the list page carries %q", absent)
		}
	}

	// Start through the page: 202 is a receipt, and the notice says so.
	rec = h.post(asA, "/runs/start", url.Values{"idempotencyKey": {"nightly-2026-09-21"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("start: %d %s", rec.Code, head(rec, 600))
	}
	location := rec.Header().Get("Location")
	if !strings.HasPrefix(location, "/runs/run_") || !strings.HasSuffix(location, "?ok=started") {
		t.Fatalf("start redirected to %q", location)
	}
	id := strings.TrimPrefix(strings.SplitN(location, "?", 2)[0], "/runs/")

	rec = h.get(asA, location)
	body = rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "receipt of committed intent") {
		t.Fatalf("started detail: %d %s", rec.Code, head(rec, 800))
	}
	if !strings.Contains(body, `<span class="state">ACCEPTED</span>`) || !strings.Contains(body, `<span class="state">ACQUIRE</span>`) {
		t.Fatalf("the detail does not show ACCEPTED at ACQUIRE: %s", head(rec, 800))
	}
	offers(t, "ACCEPTED", body, []string{"abandon_run", "begin_stage", "fail_run"},
		[]string{"retry_stage", "resume_run", "complete_stage", "fail_stage"})
	if !strings.Contains(body, "harness only") || !strings.Contains(body, "pipeline:run") || !strings.Contains(body, "pipeline:recover") {
		t.Fatal("the panels do not say which is the harness's and which grant each verb needs")
	}

	// The same key again is the same run, and the page says it was reused.
	rec = h.post(asA, "/runs/start", url.Values{"idempotencyKey": {"nightly-2026-09-21"}})
	if got := rec.Header().Get("Location"); rec.Code != http.StatusSeeOther || got != "/runs/"+id+"?ok=reused" {
		t.Fatalf("a repeated key: %d %q", rec.Code, got)
	}
	if body := h.get(asA, "/runs/"+id+"?ok=reused").Body.String(); !strings.Contains(body, "already names a run") {
		t.Fatal("the reused notice is missing")
	}

	// The list now shows the run with its two axes in two columns.
	body = h.get(asA, "/runs").Body.String()
	if !strings.Contains(body, `href="/runs/`+id+`"`) || !strings.Contains(body, "nightly-2026-09-21") {
		t.Fatalf("the list does not show the run: %s", body[:min(800, len(body))])
	}

	// Begin: 202, a receipt.
	step := func(name, action string, values url.Values, wantFlag string) string {
		t.Helper()
		body := h.get(asA, "/runs/"+id).Body.String()
		values.Set("expectedVersion", versionOn(t, body))
		rec := h.post(asA, "/runs/"+id+"/"+action, values)
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("%s: %d %s", name, rec.Code, head(rec, 600))
		}
		if got := rec.Header().Get("Location"); got != "/runs/"+id+"?ok="+wantFlag {
			t.Fatalf("%s redirected to %q, want the %s notice", name, got, wantFlag)
		}
		rec = h.get(asA, "/runs/"+id+"?ok="+wantFlag)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: detail %d", name, rec.Code)
		}
		out := rec.Body.String()
		if !strings.Contains(out, html.EscapeString(runNotices[wantFlag])) {
			t.Errorf("%s: the notice for %s is missing", name, wantFlag)
		}
		return out
	}

	body = step("begin", "begin_stage", url.Values{}, "begin_stage_accepted")
	if !strings.Contains(body, `<span class="state">RUNNING</span>`) || !strings.Contains(body, "attempt 1 of 5") {
		t.Fatalf("after begin: %s", body[:min(800, len(body))])
	}
	offers(t, "RUNNING", body, []string{"abandon_run", "complete_stage", "fail_stage", "fail_run"},
		[]string{"begin_stage", "retry_stage", "resume_run"})

	// A stage attempt fails: the run stalls with the reason on the page, and
	// retry is now the recovery decision.
	body = step("stage failed", "fail_stage", url.Values{"reason": {"the collector timed out"}}, "fail_stage")
	if !strings.Contains(body, `<span class="state">STALLED</span>`) || !strings.Contains(body, "the collector timed out") {
		t.Fatalf("after a stage failure: %s", body[:min(800, len(body))])
	}
	offers(t, "STALLED", body, []string{"retry_stage", "abandon_run", "fail_run"},
		[]string{"begin_stage", "resume_run", "complete_stage", "fail_stage"})

	body = step("retry", "retry_stage", url.Values{}, "retry_stage_accepted")
	if !strings.Contains(body, `<span class="state">RUNNING</span>`) || !strings.Contains(body, "attempt 2 of 5") {
		t.Fatalf("after retry: %s", body[:min(800, len(body))])
	}

	// Complete ACQUIRE, NORMALIZE and DEDUPLICATE: the run rests at REVIEW for
	// a person by the pipeline's own shape, and resume is the decision.
	for _, stage := range []string{"NORMALIZE", "DEDUPLICATE", "REVIEW"} {
		body = step("complete to "+stage, "complete_stage", url.Values{}, "complete_stage")
		if !strings.Contains(body, `<span class="state">`+stage+`</span>`) {
			t.Fatalf("the run is not at %s: %s", stage, body[:min(800, len(body))])
		}
	}
	if !strings.Contains(body, `<span class="state">AWAITING_REVIEW</span>`) || !strings.Contains(body, "waiting for a person") {
		t.Fatalf("the run does not rest at REVIEW: %s", body[:min(800, len(body))])
	}
	offers(t, "AWAITING_REVIEW", body, []string{"resume_run", "abandon_run", "fail_run"},
		[]string{"begin_stage", "retry_stage", "complete_stage", "fail_stage"})

	body = step("resume", "resume_run", url.Values{}, "resume_run_accepted")
	if !strings.Contains(body, `<span class="state">RUNNING</span>`) || !strings.Contains(body, `<span class="state">REVIEW</span>`) {
		t.Fatalf("after resume: %s", body[:min(800, len(body))])
	}

	body = step("complete REVIEW", "complete_stage", url.Values{}, "complete_stage")
	if !strings.Contains(body, `<span class="state">ASSEMBLE</span>`) {
		t.Fatalf("the run is not at ASSEMBLE: %s", body[:min(800, len(body))])
	}
	body = step("complete ASSEMBLE", "complete_stage", url.Values{}, "complete_stage")
	if !strings.Contains(body, `<span class="state">COMPLETED</span>`) {
		t.Fatalf("the run did not complete: %s", body[:min(800, len(body))])
	}
	offers(t, "COMPLETED", body, nil,
		[]string{"begin_stage", "retry_stage", "resume_run", "abandon_run", "complete_stage", "fail_stage", "fail_run"})
	if !strings.Contains(body, "is terminal") || !strings.Contains(body, "cannot be stepped again") {
		t.Fatal("a terminal run does not say why both panels are empty")
	}
	if strings.Contains(body, `name="expectedVersion"`) {
		t.Fatal("a terminal run still carries a form")
	}
}

// TestAbandoningThroughThePageIsNotFailing checks the two ways a person ends
// a run are two different records: abandonment names the person and needs no
// reason; failure records a reason and names nobody.
func TestAbandoningThroughThePageIsNotFailing(t *testing.T) {
	h := runsHarness(t)
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)

	start := func(key string) string {
		t.Helper()
		rec := h.post(asA, "/runs/start", url.Values{"idempotencyKey": {key}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("start %s: %d %s", key, rec.Code, head(rec, 400))
		}
		return strings.TrimPrefix(strings.SplitN(rec.Header().Get("Location"), "?", 2)[0], "/runs/")
	}

	abandoned := start("k-abandon")
	rec := h.post(asA, "/runs/"+abandoned+"/abandon_run", url.Values{"expectedVersion": {"1"}})
	if got := rec.Header().Get("Location"); rec.Code != http.StatusSeeOther || got != "/runs/"+abandoned+"?ok=abandon_run" {
		t.Fatalf("abandon: %d %q %s", rec.Code, got, head(rec, 400))
	}
	body := h.get(asA, "/runs/"+abandoned).Body.String()
	if !strings.Contains(body, `<span class="state">ABANDONED</span>`) || !strings.Contains(body, "Ended by <code>"+h.pair.A.Principal.Subject+"</code>") {
		t.Fatalf("the abandoned run does not name the person: %s", body[:min(800, len(body))])
	}

	failed := start("k-fail")
	rec = h.post(asA, "/runs/"+failed+"/fail_run", url.Values{"expectedVersion": {"1"}, "reason": {"the sources are down"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("fail: %d %s", rec.Code, head(rec, 400))
	}
	body = h.get(asA, "/runs/"+failed).Body.String()
	if !strings.Contains(body, `<span class="state">FAILED</span>`) || !strings.Contains(body, "the sources are down") || strings.Contains(body, "Ended by") {
		t.Fatalf("the failed run is wrong: %s", body[:min(800, len(body))])
	}

	// Failing without a reason is the route's refusal, keyed on its code.
	third := start("k-no-reason")
	rec = h.post(asA, "/runs/"+third+"/fail_run", url.Values{"expectedVersion": {"1"}})
	body = rec.Body.String()
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(body, `class="code">reason_required<`) {
		t.Fatalf("no reason: %d %s", rec.Code, head(rec, 600))
	}
	if !strings.Contains(body, html.EscapeString((&runsStage{}).RefusalCopy()["reason_required"])) {
		t.Fatal("the refusal page did not use the stage's copy for reason_required")
	}
}

func TestTheRunsPagesRedirectAnOperatorWithNoTenant(t *testing.T) {
	h := runsHarness(t)
	for _, path := range []string{"/runs", "/runs/run_7h3k9m2q4x8vn5btgpr61z"} {
		if rec := h.get(nil, path); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/console/operator" {
			t.Errorf("%s with no tenant: %d %q", path, rec.Code, rec.Header().Get("Location"))
		}
	}
	for _, path := range []string{"/runs/start", "/runs/run_7h3k9m2q4x8vn5btgpr61z/begin_stage"} {
		if rec := h.post(nil, path, url.Values{"idempotencyKey": {"k"}, "expectedVersion": {"1"}}); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/console/operator" {
			t.Errorf("%s with no tenant: %d %q", path, rec.Code, rec.Header().Get("Location"))
		}
	}
}

// TestAReaderIsRefusedOnEveryMutatingRunsPage: op-reader holds pipeline:read
// only. The list and the detail render; every command is the route's flat
// 403, shown by its code.
func TestAReaderIsRefusedOnEveryMutatingRunsPage(t *testing.T) {
	h := runsHarness(t)
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	rec := h.post(asA, "/runs/start", url.Values{"idempotencyKey": {"k-reader"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("start: %d %s", rec.Code, head(rec, 400))
	}
	id := strings.TrimPrefix(strings.SplitN(rec.Header().Get("Location"), "?", 2)[0], "/runs/")

	asReader := h.as("op-reader", tenanttest.TenantARaw)
	if rec := h.get(asReader, "/runs"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), id) {
		t.Fatalf("the reader cannot read the list: %d %s", rec.Code, head(rec, 400))
	}
	if rec := h.get(asReader, "/runs/"+id); rec.Code != http.StatusOK {
		t.Fatalf("the reader cannot read the run: %d %s", rec.Code, head(rec, 400))
	}
	mutations := []struct {
		path   string
		values url.Values
	}{
		{"/runs/start", url.Values{"idempotencyKey": {"k-reader-2"}}},
		{"/runs/" + id + "/begin_stage", url.Values{"expectedVersion": {"1"}}},
		{"/runs/" + id + "/abandon_run", url.Values{"expectedVersion": {"1"}}},
		{"/runs/" + id + "/fail_run", url.Values{"expectedVersion": {"1"}, "reason": {"r"}}},
	}
	for _, m := range mutations {
		rec := h.post(asReader, m.path, m.values)
		body := rec.Body.String()
		if rec.Code != http.StatusForbidden || !strings.Contains(body, `class="code">not_admitted<`) {
			t.Errorf("%s as op-reader: %d %s", m.path, rec.Code, head(rec, 600))
		}
		if !strings.Contains(body, html.EscapeString(refusalCopy["not_admitted"])) {
			t.Errorf("%s: the refusal page did not use the code's copy", m.path)
		}
	}
	// Nothing moved: the run is still ACCEPTED at version 1.
	if body := h.get(asA, "/runs/"+id).Body.String(); !strings.Contains(body, `<span class="state">ACCEPTED</span>`) || versionOn(t, body) != "1" {
		t.Fatal("a refused command moved the run")
	}
}

// TestTenantIsolationARunIsInvisibleToTheOtherTenantThroughThePages creates
// in Tenant A, then acts as Tenant B: the list is empty and the run is a
// 404 run_not_found, indistinguishable from an id that never existed.
func TestTenantIsolationARunIsInvisibleToTheOtherTenantThroughThePages(t *testing.T) {
	h := runsHarness(t)
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	rec := h.post(asA, "/runs/start", url.Values{"idempotencyKey": {"k-shared"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("start: %d %s", rec.Code, head(rec, 400))
	}
	id := strings.TrimPrefix(strings.SplitN(rec.Header().Get("Location"), "?", 2)[0], "/runs/")

	asB := h.as(h.pair.B.Principal.Subject, tenanttest.TenantBRaw)
	rec = h.get(asB, "/runs")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), id) || !strings.Contains(rec.Body.String(), "No runs for this tenant") {
		t.Fatalf("tenant B sees tenant A's run in the list: %d %s", rec.Code, head(rec, 600))
	}
	rec = h.get(asB, "/runs/"+id)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `class="code">run_not_found<`) {
		t.Fatalf("tenant B reading tenant A's run: %d %s", rec.Code, head(rec, 600))
	}
	rec = h.post(asB, "/runs/"+id+"/abandon_run", url.Values{"expectedVersion": {"1"}})
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `class="code">run_not_found<`) {
		t.Fatalf("tenant B acting on tenant A's run: %d %s", rec.Code, head(rec, 600))
	}
	// The same key under B is B's own run, not A's.
	rec = h.post(asB, "/runs/start", url.Values{"idempotencyKey": {"k-shared"}})
	if got := rec.Header().Get("Location"); rec.Code != http.StatusSeeOther || strings.Contains(got, id) || !strings.HasSuffix(got, "?ok=started") {
		t.Fatalf("tenant B's start with A's key: %d %q", rec.Code, got)
	}
	// A's operator, having picked B, is not admitted there: the seed gives
	// every subject every tenant, so this is the route's answer to a subject
	// the store does know, asserted against a tenant it is a member of. What
	// it must not do is show A's run.
	asAInB := h.as(h.pair.A.Principal.Subject, tenanttest.TenantBRaw)
	if rec := h.get(asAInB, "/runs"); strings.Contains(rec.Body.String(), id) {
		t.Fatalf("tenant A's run leaked through a tenant B selection: %s", head(rec, 600))
	}
}

// TestAStaleRunsPageGetsTheRealRefusal: the page still names version 1 after
// begin moved the run to 2, so the route refuses the version before it looks
// at the transition; then the current version with a verb RUNNING forbids is
// the transition refusal itself. Each refusal page keys its copy on the code.
func TestAStaleRunsPageGetsTheRealRefusal(t *testing.T) {
	h := runsHarness(t)
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	rec := h.post(asA, "/runs/start", url.Values{"idempotencyKey": {"k-stale"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("start: %d %s", rec.Code, head(rec, 400))
	}
	id := strings.TrimPrefix(strings.SplitN(rec.Header().Get("Location"), "?", 2)[0], "/runs/")
	if rec := h.post(asA, "/runs/"+id+"/begin_stage", url.Values{"expectedVersion": {"1"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("begin: %d %s", rec.Code, head(rec, 400))
	}
	for _, stale := range []struct {
		name, version, code string
	}{
		{"stale version", "1", "version_conflict"},
		{"illegal verb at the current version", "2", "illegal_transition"},
	} {
		rec := h.post(asA, "/runs/"+id+"/begin_stage", url.Values{"expectedVersion": {stale.version}})
		body := rec.Body.String()
		if rec.Code != http.StatusConflict || !strings.Contains(body, `class="code">`+stale.code+"<") {
			t.Fatalf("%s: %d %s", stale.name, rec.Code, head(rec, 600))
		}
		if !strings.Contains(body, html.EscapeString(refusalCopy[stale.code])) {
			t.Fatalf("%s: the refusal page did not use the code's copy", stale.name)
		}
		if !strings.Contains(body, `href="/runs/`+id+`"`) {
			t.Fatalf("%s: the refusal page does not lead back to the run", stale.name)
		}
	}
	// An action no route serves is the console's 404, not a route call.
	if rec := h.post(asA, "/runs/"+id+"/publish", url.Values{"expectedVersion": {"2"}}); rec.Code != http.StatusNotFound {
		t.Fatalf("an unknown action: %d", rec.Code)
	}
}

// The stage's pages do not shadow the routes and carry the console's CSP.
func TestTheRunsRoutesAreMountedUnderTheVerifier(t *testing.T) {
	h := runsHarness(t)
	req := httptest.NewRequest(http.MethodGet, "/v1/tenants/"+tenanttest.TenantARaw+"/runs", nil)
	rec := httptest.NewRecorder()
	h.console.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), `"unauthenticated"`) {
		t.Fatalf("the bare route without a credential: %d %s", rec.Code, head(rec, 300))
	}
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	page := h.get(asA, "/runs")
	if csp := page.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("CSP = %q", csp)
	}
}
