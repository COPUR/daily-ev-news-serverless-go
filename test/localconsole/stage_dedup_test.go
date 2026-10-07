package main

import (
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// Fixture identifiers in the opaque grammar. The article ids are shared with
// the adapter's own tests on purpose: what separates tenants is the scope.
const (
	dedupArticleOne  = "art_7h3k9m2q4x8vn5btgpr61z"
	dedupArticleTwo  = tenanttest.SharedAggregateId
	dedupProposalId  = "dcl_2m9q4x7k3b8vn5htgpr61z"
	dedupStandInName = "console-stand-in"
)

var dedupRunIdPattern = regexp.MustCompile(`drn_[0-9a-hjkmnp-tv-z]{22}`)

func dedupOnly(t *testing.T) *stageHarness {
	t.Helper()
	return newStageHarness(t, func(adm *admissions, clock sk.Clock, log *slog.Logger) []Stage {
		source, err := adm.For("dedup")
		if err != nil {
			t.Fatal(err)
		}
		stage, err := newDedupStage(source, clock, log, tenanttest.CellPrimary)
		if err != nil {
			t.Fatal(err)
		}
		return []Stage{stage}
	})
}

func dedupProposalForm(id string) url.Values {
	return url.Values{
		"proposalId": {id},
		"leftId":     {dedupArticleOne}, "leftRevision": {"1"},
		"rightId": {dedupArticleTwo}, "rightRevision": {"1"},
		"model": {dedupStandInName}, "rationale": {"same launch, two wires"},
	}
}

// TestTheDedupStageOffersExactlyTheAnswersTheDomainAccepts is ADR-0033's
// enforcement for a context without a transition table: the verbs a proposal
// row offers are exactly the answers the aggregate's decide guard accepts
// from that state, proven against the aggregate rather than against a list.
// A pass offers no verb in any of its states, because no route exposes one.
func TestTheDedupStageOffersExactlyTheAnswersTheDomainAccepts(t *testing.T) {
	pair := tenanttest.Paired(t)
	left, err := domain.NewArticleRef(dedupArticleOne, 1)
	if err != nil {
		t.Fatal(err)
	}
	right, err := domain.NewArticleRef(dedupArticleTwo, 1)
	if err != nil {
		t.Fatal(err)
	}
	id, err := domain.ParseClusterId(dedupProposalId)
	if err != nil {
		t.Fatal(err)
	}
	inState := func(state domain.ProposalState) *domain.MergeProposal {
		t.Helper()
		p, err := domain.ProposeMerge(pair.A.Scope, id, left, right, dedupStandInName, "", pair.Now)
		if err != nil {
			t.Fatal(err)
		}
		switch state {
		case domain.ProposalConfirmed:
			err = p.Confirm(tenanttest.SubjectA, pair.Now)
		case domain.ProposalRejected:
			err = p.Reject(tenanttest.SubjectA, pair.Now)
		}
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	answers := map[string]func(*domain.MergeProposal) error{
		"confirm": func(p *domain.MergeProposal) error { return p.Confirm(tenanttest.SubjectA, pair.Now) },
		"reject":  func(p *domain.MergeProposal) error { return p.Reject(tenanttest.SubjectA, pair.Now) },
	}
	for _, state := range []domain.ProposalState{domain.ProposalOpen, domain.ProposalConfirmed, domain.ProposalRejected} {
		offered := map[string]string{}
		for _, v := range proposalVerbsFor(string(state)) {
			offered[v.Action] = v.To
		}
		for action, answer := range answers {
			p := inState(state)
			allowed := answer(p) == nil
			to, shown := offered[action]
			if allowed != shown {
				t.Errorf("from %s: the domain allows %s = %v, the page offers it = %v", state, action, allowed, shown)
			}
			if allowed && to != string(p.State()) {
				t.Errorf("from %s: %s leads to %s, the page says %s", state, action, p.State(), to)
			}
		}
		if len(offered) != len(proposalVerbsFor(string(state))) {
			t.Errorf("from %s: a verb is offered twice", state)
		}
	}
	if verbs := proposalVerbsFor("not-a-state"); verbs != nil {
		t.Errorf("an unknown state offers %v", verbs)
	}
	for _, state := range domain.AllRunStates() {
		if verbs := runVerbsFor(string(state)); len(verbs) != 0 {
			t.Errorf("a pass in %s offers %v; no route exposes a run transition", state, verbs)
		}
	}
}

// TestTheDedupStageWalksAPassAndAQuestionThroughTheRoutes is the story: start
// a pass and read it, see no decisions, record a model's suggestion, see the
// two answers the domain allows, answer it, and see the answer stand with no
// verb left. At every step the page offers what the route would allow and
// nothing else.
func TestTheDedupStageWalksAPassAndAQuestionThroughTheRoutes(t *testing.T) {
	h := dedupOnly(t)
	a := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)

	// The stage panel: the one command, a page-minted identity, no verbs.
	rec := h.get(a, "/dedup")
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /dedup: %d %s", rec.Code, head(rec, 300))
	}
	minted := dedupRunIdPattern.FindString(body)
	if minted == "" || !strings.Contains(body, `name="runId" value="`+minted+`"`) {
		t.Fatalf("the panel does not mint a pass identity: %s", head(rec, 2000))
	}
	for _, want := range []string{`action="/dedup/runs"`, `name="thresholdBits"`, `<a href="/dedup/clusters"`, `<a href="/dedup/proposals"`} {
		if !strings.Contains(body, want) {
			t.Errorf("the panel lacks %s", want)
		}
	}
	if strings.Contains(body, "/confirm") || strings.Contains(body, "/reject") {
		t.Error("the panel offers an answer verb; those belong to a proposal in OPEN")
	}

	// Start: 201 from the route, redirect to the pass by the id it answered.
	rec = h.post(a, "/dedup/runs", url.Values{"runId": {minted}, "thresholdBits": {"5"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("start: %d %s", rec.Code, head(rec, 300))
	}
	if loc := rec.Header().Get("Location"); loc != "/dedup/runs/"+minted+"?ok=started" {
		t.Fatalf("start redirected to %q", loc)
	}
	rec = h.get(a, "/dedup/runs/"+minted+"?ok=started")
	body = rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("GET pass: %d %s", rec.Code, head(rec, 300))
	}
	for _, want := range []string{
		`<span class="state">COMPLETED</span>`, "<td>5</td>", "Pass recorded.", "compared nothing", "Nothing. A pass has no operator verb",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the pass page lacks %q: %s", want, head(rec, 3000))
		}
	}
	if strings.Contains(body, `<form method="post"`) {
		t.Error("the pass page offers a command; a pass has no operator verb in any state")
	}

	// No decisions: a pass over an empty pool forms no cluster.
	rec = h.get(a, "/dedup/clusters")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "No duplicate decisions") {
		t.Fatalf("clusters: %d %s", rec.Code, head(rec, 300))
	}

	// No questions yet, and the harness-only stand-in is labelled as such.
	rec = h.get(a, "/dedup/proposals")
	body = rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "No model has proposed") {
		t.Fatalf("proposals: %d %s", rec.Code, head(rec, 300))
	}
	if !strings.Contains(body, `<span class="state">harness only</span>`) || !strings.Contains(body, `action="/dedup/proposals"`) {
		t.Error("the stand-in form is missing or not labelled harness only")
	}

	// Record a suggestion through the route.
	rec = h.post(a, "/dedup/proposals", dedupProposalForm(dedupProposalId))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/dedup/proposals?ok=proposed" {
		t.Fatalf("propose: %d %q %s", rec.Code, rec.Header().Get("Location"), head(rec, 300))
	}
	rec = h.get(a, "/dedup/proposals?ok=proposed")
	body = rec.Body.String()
	for _, want := range []string{
		"Suggestion recorded", dedupProposalId, `<span class="state">OPEN</span>`,
		"proposed by model <code>" + dedupStandInName + "</code>", "same launch, two wires",
		`action="/dedup/proposals/` + dedupProposalId + `/confirm"`, `action="/dedup/proposals/` + dedupProposalId + `/reject"`,
		"recorded under <code>" + h.pair.A.Principal.Subject + "</code>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the open proposal lacks %q: %s", want, head(rec, 4000))
		}
	}

	// Answer it. The route records the admitted subject, not a form field.
	rec = h.post(a, "/dedup/proposals/"+dedupProposalId+"/confirm", url.Values{"actorId": {"someone-else"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/dedup/proposals?ok=confirm" {
		t.Fatalf("confirm: %d %q %s", rec.Code, rec.Header().Get("Location"), head(rec, 300))
	}
	rec = h.get(a, "/dedup/proposals?ok=confirm")
	body = rec.Body.String()
	for _, want := range []string{
		"Confirmed under your name", `<span class="state">CONFIRMED</span>`,
		"answered by <code>" + h.pair.A.Principal.Subject + "</code>", "No answer is possible",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the answered proposal lacks %q: %s", want, head(rec, 4000))
		}
	}
	if strings.Contains(body, "/confirm\"") || strings.Contains(body, "/reject\"") || strings.Contains(body, "someone-else") {
		t.Errorf("an answered proposal still offers an answer, or the form named the actor: %s", head(rec, 4000))
	}
}

// TestTheDedupStageSendsAnOperatorWithNoTenantToPickOne: every page of the
// stage needs a tenant to build a route path, and the tenant is a navigation
// choice the operator page makes.
func TestTheDedupStageSendsAnOperatorWithNoTenantToPickOne(t *testing.T) {
	h := dedupOnly(t)
	for _, path := range []string{"/dedup", "/dedup/runs?runId=x", "/dedup/runs/drn_x", "/dedup/clusters", "/dedup/proposals"} {
		rec := h.get(nil, path)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/console/operator" {
			t.Errorf("GET %s with no operator: %d → %q", path, rec.Code, rec.Header().Get("Location"))
		}
	}
	for _, path := range []string{"/dedup/runs", "/dedup/proposals", "/dedup/proposals/" + dedupProposalId + "/confirm"} {
		rec := h.post(nil, path, url.Values{})
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/console/operator" {
			t.Errorf("POST %s with no operator: %d → %q", path, rec.Code, rec.Header().Get("Location"))
		}
	}
}

// TestTheDedupStageShowsTheReaderTheRoutesRefusal: a membership with only
// pipeline:read can read every list and start nothing, record nothing and
// answer nothing. The refusal is the route's flat not_admitted, shown by code.
func TestTheDedupStageShowsTheReaderTheRoutesRefusal(t *testing.T) {
	h := dedupOnly(t)
	a := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	if rec := h.post(a, "/dedup/proposals", dedupProposalForm(dedupProposalId)); rec.Code != http.StatusSeeOther {
		t.Fatalf("propose as A: %d %s", rec.Code, head(rec, 300))
	}

	reader := h.as("op-reader", tenanttest.TenantARaw)
	for _, path := range []string{"/dedup", "/dedup/clusters", "/dedup/proposals"} {
		if rec := h.get(reader, path); rec.Code != http.StatusOK {
			t.Errorf("the reader cannot read %s: %d %s", path, rec.Code, head(rec, 300))
		}
	}
	mutations := []struct {
		path   string
		values url.Values
	}{
		{"/dedup/runs", url.Values{}},
		{"/dedup/proposals", dedupProposalForm("")},
		{"/dedup/proposals/" + dedupProposalId + "/confirm", url.Values{}},
		{"/dedup/proposals/" + dedupProposalId + "/reject", url.Values{}},
	}
	for _, m := range mutations {
		rec := h.post(reader, m.path, m.values)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `class="code">not_admitted<`) {
			t.Errorf("POST %s as the reader: %d %s", m.path, rec.Code, head(rec, 600))
		}
	}
	// Nothing the reader posted changed the proposal.
	rec := h.get(reader, "/dedup/proposals")
	if body := rec.Body.String(); !strings.Contains(body, `<span class="state">OPEN</span>`) {
		t.Errorf("the reader's refused answer changed the proposal: %s", head(rec, 3000))
	}
}

// TestTheDedupStageKeepsTenantAsRecordsFromTenantB: what A started and what a
// model proposed to A are, through B's pages, absent or not found — never a
// refusal that says they exist.
func TestTheDedupStageKeepsTenantAsRecordsFromTenantB(t *testing.T) {
	h := dedupOnly(t)
	a := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	rec := h.get(a, "/dedup")
	minted := dedupRunIdPattern.FindString(rec.Body.String())
	if rec := h.post(a, "/dedup/runs", url.Values{"runId": {minted}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("start as A: %d %s", rec.Code, head(rec, 300))
	}
	if rec := h.post(a, "/dedup/proposals", dedupProposalForm(dedupProposalId)); rec.Code != http.StatusSeeOther {
		t.Fatalf("propose as A: %d %s", rec.Code, head(rec, 300))
	}

	b := h.as(h.pair.B.Principal.Subject, tenanttest.TenantBRaw)
	rec = h.get(b, "/dedup/proposals")
	if body := rec.Body.String(); rec.Code != http.StatusOK || strings.Contains(body, dedupProposalId) || !strings.Contains(body, "No model has proposed") {
		t.Errorf("B sees A's proposal: %d %s", rec.Code, head(rec, 3000))
	}
	rec = h.get(b, "/dedup/clusters")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "No duplicate decisions") {
		t.Errorf("B's cluster list: %d %s", rec.Code, head(rec, 300))
	}
	rec = h.get(b, "/dedup/runs/"+minted)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `class="code">run_not_found<`) {
		t.Errorf("B reads A's pass: %d %s", rec.Code, head(rec, 600))
	}
	for _, action := range []string{"confirm", "reject"} {
		rec = h.post(b, "/dedup/proposals/"+dedupProposalId+"/"+action, url.Values{})
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `class="code">proposal_not_found<`) {
			t.Errorf("B answers A's proposal (%s): %d %s", action, rec.Code, head(rec, 600))
		}
	}
	// A's question is still open, untouched by B.
	rec = h.get(a, "/dedup/proposals")
	if !strings.Contains(rec.Body.String(), `<span class="state">OPEN</span>`) {
		t.Errorf("B's attempts changed A's proposal: %s", head(rec, 3000))
	}
}

// TestTheDedupStageShowsAStalePageTheRealConflict: a proposal answered since
// the page loaded is answered again from that page, and the route says
// version_conflict — the first answer stands and nothing is resent.
func TestTheDedupStageShowsAStalePageTheRealConflict(t *testing.T) {
	h := dedupOnly(t)
	a := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	if rec := h.post(a, "/dedup/proposals", dedupProposalForm(dedupProposalId)); rec.Code != http.StatusSeeOther {
		t.Fatalf("propose: %d %s", rec.Code, head(rec, 300))
	}
	if rec := h.post(a, "/dedup/proposals/"+dedupProposalId+"/confirm", url.Values{}); rec.Code != http.StatusSeeOther {
		t.Fatalf("confirm: %d %s", rec.Code, head(rec, 300))
	}
	rec := h.post(a, "/dedup/proposals/"+dedupProposalId+"/reject", url.Values{})
	body := rec.Body.String()
	if rec.Code != http.StatusConflict || !strings.Contains(body, `class="code">version_conflict<`) || !strings.Contains(body, `href="/dedup/proposals"`) {
		t.Fatalf("a stale reject: %d %s", rec.Code, head(rec, 800))
	}
	rec = h.get(a, "/dedup/proposals")
	if body := rec.Body.String(); !strings.Contains(body, `<span class="state">CONFIRMED</span>`) || strings.Contains(body, `<span class="state">REJECTED</span>`) {
		t.Errorf("the second answer overwrote the first: %s", head(rec, 3000))
	}
}

// TestTheDedupStageNamesTheRoutesRefusalsByCode: the page-minted identity makes
// a double submit collide, a threshold outside the policy is named by its own
// code, and a proposal that names one article twice is refused as a member —
// each shown by the code the route answered, with a way back.
func TestTheDedupStageNamesTheRoutesRefusalsByCode(t *testing.T) {
	h := dedupOnly(t)
	a := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	rec := h.get(a, "/dedup")
	minted := dedupRunIdPattern.FindString(rec.Body.String())
	if rec := h.post(a, "/dedup/runs", url.Values{"runId": {minted}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("start: %d %s", rec.Code, head(rec, 300))
	}
	cases := []struct {
		name     string
		path     string
		values   url.Values
		status   int
		code     string
		backLink string
	}{
		{"a double submit", "/dedup/runs", url.Values{"runId": {minted}}, http.StatusConflict, "run_already_exists", `href="/dedup"`},
		{"a threshold outside the policy", "/dedup/runs", url.Values{"thresholdBits": {"17"}}, http.StatusUnprocessableEntity, "invalid_threshold", `href="/dedup"`},
		{"a threshold that is not a number", "/dedup/runs", url.Values{"thresholdBits": {"wide"}}, http.StatusBadRequest, "invalid_request_body", `href="/dedup"`},
		{"one article named twice", "/dedup/proposals", url.Values{
			"leftId": {dedupArticleOne}, "leftRevision": {"1"}, "rightId": {dedupArticleOne}, "rightRevision": {"1"}, "model": {dedupStandInName},
		}, http.StatusUnprocessableEntity, "invalid_member", `href="/dedup/proposals"`},
		{"a proposal naming no model", "/dedup/proposals", url.Values{
			"leftId": {dedupArticleOne}, "leftRevision": {"1"}, "rightId": {dedupArticleTwo}, "rightRevision": {"1"},
		}, http.StatusUnprocessableEntity, "model_may_not_decide", `href="/dedup/proposals"`},
		{"a pass nobody started", "/dedup/runs/drn_7h3k9m2q4x8vn5btgpr61z", nil, http.StatusNotFound, "run_not_found", `href="/dedup"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var rec = h.get(a, tc.path)
			if tc.values != nil {
				rec = h.post(a, tc.path, tc.values)
			}
			body := rec.Body.String()
			if rec.Code != tc.status || !strings.Contains(body, `class="code">`+tc.code+`<`) || !strings.Contains(body, tc.backLink) {
				t.Fatalf("%d %s", rec.Code, head(rec, 800))
			}
			if !strings.Contains(body, "<p><strong>") {
				t.Error("the refusal carries no operator copy for its code")
			}
		})
	}
	// The pass the double submit collided with is still the one pass.
	rec = h.get(a, "/dedup/runs/"+minted)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `<span class="state">COMPLETED</span>`) {
		t.Errorf("the collided pass: %d %s", rec.Code, head(rec, 300))
	}
}
