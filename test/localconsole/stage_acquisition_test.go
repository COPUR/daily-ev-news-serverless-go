package main

import (
	"html"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// acquireHarness builds the console with the Acquire stage alone, over Tenant
// Management's real use case, so every refusal below is the route's.
func acquireHarness(t *testing.T) *stageHarness {
	t.Helper()
	return newStageHarness(t, func(adm *admissions, clock sk.Clock, log *slog.Logger) []Stage {
		source, err := adm.For("acquisition")
		if err != nil {
			t.Fatal(err)
		}
		stage, err := newAcquireStage(source, clock, log, tenanttest.CellPrimary)
		if err != nil {
			t.Fatal(err)
		}
		return []Stage{stage}
	})
}

// registration is a private feed source the domain accepts, as the register
// form posts it. A feed answers for no robots.txt, so the check time is left
// empty, which is what the form sends when no check was made.
func registration(key string) url.Values {
	return url.Values{
		"key": {key}, "method": {string(domain.MethodFeed)}, "endpoint": {"https://example.com/" + key},
		"sourceType": {string(domain.SourceOfficial)}, "fetchIntervalSeconds": {"60"}, "requestsPerHour": {"30"},
		"userAgent": {"daily-ev-news/0.1 (+https://example.com/bot)"},
	}
}

// location strips the query from a redirect target.
func location(t *testing.T, rec interface{ Header() http.Header }) string {
	t.Helper()
	return strings.SplitN(rec.Header().Get("Location"), "?", 2)[0]
}

// TestTheAcquireStageDerivesPolicyVerbsFromTheAggregatesGuards pins the
// derivation in policyVerbsFor to SourcePolicy's guards: a source policy has
// no transition table, so the enabled flag and the subscription facet are the
// whole specification, and each combination offers exactly what the aggregate
// would accept.
func TestTheAcquireStageDerivesPolicyVerbsFromTheAggregatesGuards(t *testing.T) {
	cases := []struct {
		enabled, subscription bool
		want                  []string
	}{
		{false, false, []string{"enable", "revise"}},
		{false, true, []string{"enable"}},
		{true, false, []string{"disable", "revise", "run"}},
		{true, true, []string{"disable", "run"}},
	}
	for _, tc := range cases {
		var got []string
		for _, v := range policyVerbsFor(tc.enabled, tc.subscription) {
			got = append(got, v.Action)
			if v.Action == "run" {
				if !v.Harness {
					t.Errorf("enabled=%v subscription=%v: the run verb is not labelled harness-only", tc.enabled, tc.subscription)
				}
				continue
			}
			if _, routed := policyVerbRoutes[v.Action]; !routed {
				t.Errorf("verb %q has no route", v.Action)
			}
		}
		if strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Errorf("enabled=%v subscription=%v: offered %v, guards allow %v", tc.enabled, tc.subscription, got, tc.want)
		}
	}
}

// TestTheAcquireStageOffersExactlyTheRunTablesVerbs is the ev-ui-designer
// rule for runs: the verbs a page offers are the pairs runTransitions allows
// that a route can reach. The one legal pair no route reaches is ACCEPTED →
// FETCHING, which the start route commits in one write, and this test names
// it so a pair added to the table later without a route fails here.
func TestTheAcquireStageOffersExactlyTheRunTablesVerbs(t *testing.T) {
	for _, from := range domain.AllRunStates() {
		want := map[string]bool{}
		for _, to := range domain.AllRunStates() {
			if domain.CheckRunTransition(from, to) != nil {
				continue
			}
			if from == domain.StateAccepted && to == domain.StateFetching {
				continue
			}
			want[string(to)] = true
		}
		got := map[string]bool{}
		for _, v := range acquisitionRunVerbsFor(string(from)) {
			got[v.To] = true
			if _, routed := acquisitionRunVerbRoutes[domain.RunState(v.To)]; !routed {
				t.Errorf("%s: verb to %s has no route", from, v.To)
			}
		}
		if len(got) != len(want) {
			t.Errorf("%s: offered %v, table allows %v", from, got, want)
		}
		for to := range want {
			if !got[to] {
				t.Errorf("%s: table allows → %s, page does not offer it", from, to)
			}
		}
		if from.IsTerminal() && (len(got) != 0 || runRecordable(string(from))) {
			t.Errorf("%s is terminal and must offer nothing", from)
		}
	}
	if !runRecordable(string(domain.StateFetching)) || runRecordable(string(domain.StateAccepted)) {
		t.Fatal("recording is offered exactly while FETCHING, AcceptItem's own guard")
	}
	if acquisitionRunVerbsFor("NOT_A_STATE") != nil {
		t.Fatal("an unknown state produced verbs")
	}
}

// TestAnAcquireStoryActsOnlyThroughTheRoutes walks a policy from registration
// to a completed run through the pages, and checks at each step what the page
// offers and what it hides. Nothing here reaches the service: the pages issue
// requests to /v1 and read the wire, exactly as a browser would.
func TestAnAcquireStoryActsOnlyThroughTheRoutes(t *testing.T) {
	h := acquireHarness(t)

	// (b) No tenant chosen: the page sends the operator to the switcher.
	for _, path := range []string{"/acquire", "/acquire/src_2m9q4x7k3b8vn5htgpr61z", "/acquire/runs/run_2m9q4x7k3b8vn5htgpr61z"} {
		if rec := h.get(nil, path); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/console/operator" {
			t.Fatalf("%s with no operator: %d → %q", path, rec.Code, rec.Header().Get("Location"))
		}
	}
	if rec := h.post(nil, "/acquire/register", registration("zes")); rec.Code != http.StatusSeeOther {
		t.Fatalf("register with no operator: %d", rec.Code)
	}

	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)

	// The inventory is empty and says so; the runs panel is labelled.
	rec := h.get(asA, "/acquire")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "No source policies in this tenant") {
		t.Fatalf("empty list: %d %s", rec.Code, head(rec, 600))
	}
	if !strings.Contains(body, "harness only") || !strings.Contains(body, "No runs were started") {
		t.Fatal("the list page does not show the labelled, empty runs panel")
	}
	if strings.Contains(body, "<script") {
		t.Fatal("a page carries script")
	}

	// Register through the page: 201 becomes a redirect to the detail page.
	rec = h.post(asA, "/acquire/register", registration("zes"))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("register: %d %s", rec.Code, head(rec, 600))
	}
	detail := location(t, rec)
	if !strings.HasPrefix(detail, "/acquire/src_") || !strings.HasSuffix(rec.Header().Get("Location"), "?ok=registered") {
		t.Fatalf("register redirected to %q", rec.Header().Get("Location"))
	}
	id := strings.TrimPrefix(detail, "/acquire/")

	// Disabled, private: Enable and Revise compliance; no Disable, no run.
	rec = h.get(asA, detail+"?ok=registered")
	body = rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, acquireNotices["registered"]) {
		t.Fatalf("detail after register: %d %s", rec.Code, head(rec, 600))
	}
	for _, want := range []string{`/enable"`, `/revise"`, `<span class="state">disabled</span>`, `name="expectedVersion" value="1"`} {
		if !strings.Contains(body, want) {
			t.Errorf("disabled detail lacks %s", want)
		}
	}
	for _, absent := range []string{`/disable"`, `/run"`} {
		if strings.Contains(body, absent) {
			t.Errorf("disabled detail offers %s, which the guards forbid", absent)
		}
	}
	if !strings.Contains(body, "not shown: no read returns them") {
		t.Error("the detail page does not say why the endpoint and user agent are absent")
	}

	// The inventory now lists it.
	if body := h.get(asA, "/acquire").Body.String(); !strings.Contains(body, `href="/acquire/`+id+`"`) || !strings.Contains(body, "<td>zes</td>") {
		t.Fatalf("the list does not show the registered policy: %s", body[:min(800, len(body))])
	}

	// Enable through the page.
	rec = h.post(asA, detail+"/enable", url.Values{"expectedVersion": {"1"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != detail+"?ok=enable" {
		t.Fatalf("enable: %d %s", rec.Code, head(rec, 600))
	}

	// Enabled, private: Disable, Revise compliance and the harness-only run.
	body = h.get(asA, detail).Body.String()
	for _, want := range []string{`/disable"`, `/revise"`, `/run"`, `<span class="state">enabled</span>`, `name="expectedVersion" value="2"`, "harness only"} {
		if !strings.Contains(body, want) {
			t.Errorf("enabled detail lacks %s", want)
		}
	}
	if strings.Contains(body, `/enable"`) {
		t.Error("enabled detail still offers Enable")
	}

	// (e) A stale page, twice. First the version the page no longer has: the
	// route refuses the version before it looks at the flag. Then the current
	// version with a verb the flag forbids: the guard's own refusal. Each
	// refusal page keys its copy on the code, not the message.
	for _, stale := range []struct {
		name, version, code string
	}{
		{"stale version", "1", "version_conflict"},
		{"already enabled at the current version", "2", "illegal_transition"},
	} {
		rec := h.post(asA, detail+"/enable", url.Values{"expectedVersion": {stale.version}})
		body := rec.Body.String()
		if rec.Code != http.StatusConflict || !strings.Contains(body, `class="code">`+stale.code+"<") {
			t.Fatalf("%s: %d %s", stale.name, rec.Code, head(rec, 600))
		}
		if !strings.Contains(body, html.EscapeString(refusalCopy[stale.code])) {
			t.Fatalf("%s: the refusal page did not use the code's copy", stale.name)
		}
	}

	// Revise the promises: a domain refusal reaches the page with the
	// adapter's code and this stage's copy for it.
	bad := registration("zes")
	bad.Set("expectedVersion", "2")
	bad.Set("userAgent", "Mozilla/5.0 (compatible; daily-ev-news; +https://example.com/bot)")
	rec = h.post(asA, detail+"/revise", bad)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `class="code">invalid_user_agent<`) {
		t.Fatalf("an imitating user agent: %d %s", rec.Code, head(rec, 600))
	}
	if !strings.Contains(rec.Body.String(), html.EscapeString(acquireRefusalCopy["invalid_user_agent"])) {
		t.Fatal("the refusal page did not use this stage's copy for invalid_user_agent")
	}
	good := registration("zes")
	good.Set("expectedVersion", "2")
	good.Set("requestsPerHour", "20")
	rec = h.post(asA, detail+"/revise", good)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != detail+"?ok=revise" {
		t.Fatalf("revise: %d %s", rec.Code, head(rec, 600))
	}

	// Start a run from the enabled policy: 202 becomes a redirect to the run
	// panel, which says FETCHING and offers exactly the table's verbs plus
	// item recording.
	rec = h.post(asA, detail+"/run", url.Values{"batchLimit": {"2"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("start run: %d %s", rec.Code, head(rec, 600))
	}
	runPage := location(t, rec)
	if !strings.HasPrefix(runPage, "/acquire/runs/run_") || !strings.HasSuffix(rec.Header().Get("Location"), "?ok=started") {
		t.Fatalf("start run redirected to %q", rec.Header().Get("Location"))
	}
	rec = h.get(asA, runPage+"?ok=started")
	body = rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, acquireNotices["started"]) {
		t.Fatalf("run page: %d %s", rec.Code, head(rec, 600))
	}
	for _, want := range []string{`/item"`, `/complete"`, `/fail"`, `<span class="state">FETCHING</span>`, `name="expectedVersion" value="2"`, "harness only", "items 0"} {
		if !strings.Contains(body, want) {
			t.Errorf("FETCHING run page lacks %s", want)
		}
	}
	if strings.Contains(body, "ACCEPTED") {
		t.Error("the run page shows ACCEPTED, which the start route never leaves a run in")
	}

	// Record an item: the page hashes the bytes and posts the hash.
	rec = h.post(asA, runPage+"/item", url.Values{"expectedVersion": {"2"}, "sourceItemId": {"item-1"}, "objectClass": {"raw"}, "body": {"the bytes that were read"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != runPage+"?ok=item" {
		t.Fatalf("record item: %d %s", rec.Code, head(rec, 600))
	}
	body = h.get(asA, runPage).Body.String()
	if !strings.Contains(body, "items 1") || !strings.Contains(body, `name="expectedVersion" value="3"`) {
		t.Fatalf("after one item the page does not show the route's answer: %s", body[:min(800, len(body))])
	}
	// The same source item again is the domain's refusal, with this stage's copy.
	rec = h.post(asA, runPage+"/item", url.Values{"expectedVersion": {"3"}, "sourceItemId": {"item-1"}, "objectClass": {"raw"}, "body": {"other bytes"}})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `class="code">duplicate_item<`) {
		t.Fatalf("duplicate item: %d %s", rec.Code, head(rec, 600))
	}
	if !strings.Contains(rec.Body.String(), html.EscapeString(acquireRefusalCopy["duplicate_item"])) {
		t.Fatal("the refusal page did not use this stage's copy for duplicate_item")
	}
	// A stale run page: the version an item already moved past.
	rec = h.post(asA, runPage+"/complete", url.Values{"expectedVersion": {"2"}})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `class="code">version_conflict<`) {
		t.Fatalf("stale run page: %d %s", rec.Code, head(rec, 600))
	}

	// Complete: terminal, no verbs at all.
	rec = h.post(asA, runPage+"/complete", url.Values{"expectedVersion": {"3"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("complete: %d %s", rec.Code, head(rec, 600))
	}
	body = h.get(asA, runPage+"?ok=complete").Body.String()
	if !strings.Contains(body, `<span class="state">COMPLETED</span>`) || !strings.Contains(body, "is terminal") || !strings.Contains(body, acquireNotices["complete"]) {
		t.Fatalf("completed run page: %s", body[:min(800, len(body))])
	}
	for _, absent := range []string{`/item"`, `/complete"`, `/fail"`} {
		if strings.Contains(body, absent) {
			t.Errorf("a completed run still offers %s", absent)
		}
	}
	// And the route agrees: a verb the table forbids at the current version
	// is illegal_transition, not something the page absorbed.
	rec = h.post(asA, runPage+"/fail", url.Values{"expectedVersion": {"4"}, "reason": {"too late"}})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `class="code">illegal_transition<`) {
		t.Fatalf("fail after complete: %d %s", rec.Code, head(rec, 600))
	}

	// The inventory's runs panel and the policy's runs list both show it.
	runId := strings.TrimPrefix(runPage, "/acquire/runs/")
	for _, path := range []string{"/acquire", detail} {
		if body := h.get(asA, path).Body.String(); !strings.Contains(body, `href="/acquire/runs/`+runId+`"`) || !strings.Contains(body, "COMPLETED") {
			t.Errorf("%s does not list the completed run", path)
		}
	}

	// Disable: stopping is always allowed, and a disabled policy offers no run.
	rec = h.post(asA, detail+"/disable", url.Values{"expectedVersion": {"3"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("disable: %d %s", rec.Code, head(rec, 600))
	}
	body = h.get(asA, detail).Body.String()
	if !strings.Contains(body, `/enable"`) || strings.Contains(body, `/run"`) || strings.Contains(body, `/disable"`) {
		t.Fatalf("after disable the page offers the wrong verbs: %s", body[:min(800, len(body))])
	}
	// Starting a run on it is the aggregate's refusal, with this stage's copy.
	rec = h.post(asA, detail+"/run", url.Values{"batchLimit": {"2"}})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `class="code">policy_disabled<`) {
		t.Fatalf("run on a disabled policy: %d %s", rec.Code, head(rec, 600))
	}
	if !strings.Contains(rec.Body.String(), html.EscapeString(acquireRefusalCopy["policy_disabled"])) {
		t.Fatal("the refusal page did not use this stage's copy for policy_disabled")
	}
}

// TestTheAcquireReaderIsRefusedOnAMutatingPage: "op-reader" holds only
// sources:read. The inventory renders; every command is the route's flat
// not_admitted, shown with its code, and the console cannot override it.
func TestTheAcquireReaderIsRefusedOnAMutatingPage(t *testing.T) {
	h := acquireHarness(t)
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	rec := h.post(asA, "/acquire/register", registration("zes"))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("register as A: %d %s", rec.Code, head(rec, 600))
	}
	detail := location(t, rec)

	asReader := h.as("op-reader", tenanttest.TenantARaw)
	if rec := h.get(asReader, "/acquire"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<td>zes</td>") {
		t.Fatalf("the reader cannot read the inventory: %d %s", rec.Code, head(rec, 600))
	}
	for _, mutation := range []struct {
		path   string
		values url.Values
	}{
		{"/acquire/register", registration("tesla")},
		{detail + "/enable", url.Values{"expectedVersion": {"1"}}},
		{detail + "/run", url.Values{"batchLimit": {"1"}}},
	} {
		rec := h.post(asReader, mutation.path, mutation.values)
		body := rec.Body.String()
		if rec.Code != http.StatusForbidden || !strings.Contains(body, `class="code">not_admitted<`) {
			t.Fatalf("reader on %s: %d %s", mutation.path, rec.Code, head(rec, 600))
		}
		if !strings.Contains(body, html.EscapeString(refusalCopy["not_admitted"])) {
			t.Fatalf("reader on %s: the refusal page did not use the code's copy", mutation.path)
		}
	}
	// Nothing the reader posted was recorded.
	if body := h.get(asA, "/acquire").Body.String(); strings.Contains(body, "<td>tesla</td>") || !strings.Contains(body, `<span class="state">disabled</span>`) {
		t.Fatal("a refused command changed something")
	}
}

// TestTheAcquireStageKeepsTenantsApart: what Tenant A registers and runs is
// not visible, not actionable and not remembered for an operator acting in
// Tenant B — the list is empty, the detail is the not-in-list state with no
// verbs, the run panel does not know the run, and every command is the
// route's own not-found, indistinguishable from an id that never existed.
func TestTheAcquireStageKeepsTenantsApart(t *testing.T) {
	h := acquireHarness(t)
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	rec := h.post(asA, "/acquire/register", registration("zes"))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("register: %d %s", rec.Code, head(rec, 600))
	}
	detail := location(t, rec)
	id := strings.TrimPrefix(detail, "/acquire/")
	if rec := h.post(asA, detail+"/enable", url.Values{"expectedVersion": {"1"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("enable: %d %s", rec.Code, head(rec, 600))
	}
	rec = h.post(asA, detail+"/run", url.Values{"batchLimit": {"3"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("start run: %d %s", rec.Code, head(rec, 600))
	}
	runPage := location(t, rec)
	runId := strings.TrimPrefix(runPage, "/acquire/runs/")

	// The same subject, acting in Tenant B, where it is also a member.
	asB := h.as(h.pair.A.Principal.Subject, tenanttest.TenantBRaw)
	rec = h.get(asB, "/acquire")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "No source policies in this tenant") || strings.Contains(body, id) || strings.Contains(body, runId) {
		t.Fatalf("Tenant B sees Tenant A's records: %d %s", rec.Code, head(rec, 800))
	}
	rec = h.get(asB, detail)
	body = rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "not in the current list for this tenant") {
		t.Fatalf("Tenant A's policy in Tenant B: %d %s", rec.Code, head(rec, 800))
	}
	for _, absent := range []string{`/enable"`, `/disable"`, `/revise"`, `/run"`, "zes"} {
		if strings.Contains(body, absent) {
			t.Errorf("Tenant B's detail page carries %s from Tenant A", absent)
		}
	}
	rec = h.get(asB, runPage)
	body = rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "not known to this console session for this tenant") || strings.Contains(body, "FETCHING") {
		t.Fatalf("Tenant A's run in Tenant B: %d %s", rec.Code, head(rec, 800))
	}
	for _, command := range []struct {
		path, code string
		values     url.Values
	}{
		{detail + "/disable", "source_policy_not_found", url.Values{"expectedVersion": {"2"}}},
		{detail + "/run", "source_policy_not_found", url.Values{"batchLimit": {"1"}}},
		{runPage + "/complete", "run_not_found", url.Values{"expectedVersion": {"2"}}},
	} {
		rec := h.post(asB, command.path, command.values)
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `class="code">`+command.code+"<") {
			t.Fatalf("Tenant B on %s: %d %s", command.path, rec.Code, head(rec, 600))
		}
		if !strings.Contains(rec.Body.String(), html.EscapeString(acquireRefusalCopy[command.code])) {
			t.Fatalf("Tenant B on %s: the refusal page did not use this stage's copy", command.path)
		}
	}
	// Tenant A's run is unchanged by any of it.
	if body := h.get(asA, runPage).Body.String(); !strings.Contains(body, `<span class="state">FETCHING</span>`) || !strings.Contains(body, `name="expectedVersion" value="2"`) {
		t.Fatalf("Tenant A's run moved: %s", body[:min(800, len(body))])
	}
}
