package main

import (
	"html"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// Fixture articles for the items an issue names. Newsletter has no port to
// Content, so the route checks only the grammar: an art_ opaque id and a
// revision above 0.
const (
	assembleArticleOne = tenanttest.SharedAggregateId
	assembleArticleTwo = "art_7h3k9m2q4x8vn5btgpr61z"
	assembleFirstBody  = "EV Weekly: the corridor opens in March."
	assembleSecondBody = "EV Weekly: the corridor opens in March, with forty bays."
	assembleItemsOne   = assembleArticleOne + " 1"
	assembleItemsTwo   = assembleArticleOne + " 1\n" + assembleArticleTwo + " 2"
)

// assembleHarness builds the console with only the Assemble stage, admitted
// through Tenant Management's real use case for the "newsletter" context.
func assembleHarness(t *testing.T) (*stageHarness, *assembleStage) {
	t.Helper()
	var stage *assembleStage
	h := newStageHarness(t, func(adm *admissions, clock sk.Clock, log *slog.Logger) []Stage {
		source, err := adm.For("newsletter")
		if err != nil {
			t.Fatal(err)
		}
		stage, err = newAssembleStage(source, clock, log, "cell-local")
		if err != nil {
			t.Fatal(err)
		}
		return []Stage{stage}
	})
	return h, stage
}

// TestTheAssembleStageOffersExactlyTheTablesPairsAndTheGuardedVersionVerbs
// holds the two sources the pages derive from together: every lifecycle verb
// offered is a pair in domain's transition table and every pair is offered,
// and the version verbs are offered exactly where the aggregate's guard
// (AddVersion and RollBackTo refuse SENT and ARCHIVED) would not refuse them.
func TestTheAssembleStageOffersExactlyTheTablesPairsAndTheGuardedVersionVerbs(t *testing.T) {
	for _, from := range domain.AllDocumentStates() {
		want := map[string]bool{}
		reachesDraft := false
		for _, to := range domain.AllDocumentStates() {
			if domain.CheckTransition(from, to) != nil {
				continue
			}
			if to == domain.StateDraft {
				reachesDraft = true
				continue
			}
			want[string(to)] = true
		}
		got := map[string]bool{}
		for _, v := range assembleVerbsFor(string(from)) {
			got[v.To] = true
			if _, routed := assembleVerbRoutes[v.Action]; !routed {
				t.Errorf("%s: verb %q has no route", from, v.Action)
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
		// The guard, stated as the aggregate states it.
		guardAllows := from != domain.StateSent && from != domain.StateArchived
		if versionable := assembleVersionable(string(from)); versionable != guardAllows {
			t.Errorf("%s: version verbs offered %v, the aggregate's guard allows %v", from, versionable, guardAllows)
		}
		// A table pair into DRAFT is only ever the effect of a version verb.
		if reachesDraft && !assembleVersionable(string(from)) {
			t.Errorf("%s: the table reaches DRAFT but no version verb is offered", from)
		}
	}
	if verbs := assembleVerbsFor(string(domain.StateArchived)); len(verbs) != 0 {
		t.Fatalf("ARCHIVED offers %v; it is terminal and gets no verbs at all", verbs)
	}
	if assembleVerbsFor("NOT_A_STATE") != nil || assembleVersionable("NOT_A_STATE") {
		t.Fatal("an unknown state produced verbs")
	}
	for _, route := range []string{"new_version", "roll_back"} {
		if _, routed := assembleVerbRoutes[route]; !routed {
			t.Errorf("version verb %q has no route", route)
		}
	}
}

// TestTheAssembleStageHasCopyForEveryCodeInTheAdaptersRegister is rule 4: the
// closed refusal set of internal/newsletter/adapters/inbound/problem.go, each
// code with copy either in the shared set or in the stage's own, and the
// stage never rewording a shared code for every other stage.
func TestTheAssembleStageHasCopyForEveryCodeInTheAdaptersRegister(t *testing.T) {
	_, stage := assembleHarness(t)
	own := stage.RefusalCopy()
	register := []string{
		"unauthenticated", "not_admitted", "model_may_not_approve", "newsletter_not_found",
		"newsletter_already_exists", "version_conflict", "illegal_transition", "version_immutable",
		"approval_stale", "not_approved", "invalid_version", "invalid_request", "invalid_request_body",
		"internal_error",
	}
	for _, code := range register {
		_, shared := refusalCopy[code]
		_, mine := own[code]
		switch {
		case !shared && !mine:
			t.Errorf("%s: no copy anywhere; the operator would get the generic line", code)
		case shared && mine:
			t.Errorf("%s: the stage rewords a shared code, which changes every other stage's page", code)
		}
	}
}

var (
	assembleLocation = regexp.MustCompile(`^/assemble/(nws_[0-9a-z]{22})\?ok=([a-z_]+)$`)
)

func assembleCreated(t *testing.T, h *stageHarness, cookies []*http.Cookie, items, body string) string {
	t.Helper()
	rec := h.post(cookies, "/assemble/create", url.Values{
		"title": {"EV Weekly"}, "items": {items}, "body": {body},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("create: %d %s", rec.Code, head(rec, 600))
	}
	m := assembleLocation.FindStringSubmatch(rec.Header().Get("Location"))
	if m == nil || m[2] != "created" {
		t.Fatalf("create redirected to %q", rec.Header().Get("Location"))
	}
	return m[1]
}

// TestAssemblePagesActOnlyThroughTheRoutes walks an issue from creation to
// archival through the pages and checks at each step that what the page
// offers is what the route's state allows, and what it hides is what the
// route would refuse. Nothing here reaches the service: the page issues
// requests to /v1 and reads the wire, exactly as a browser would.
func TestAssemblePagesActOnlyThroughTheRoutes(t *testing.T) {
	h, stage := assembleHarness(t)
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	subject := h.pair.A.Principal.Subject

	// The list is empty, says so, and offers the harness-only create.
	rec := h.get(asA, "/assemble")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "No newsletters in this tenant") {
		t.Fatalf("empty list: %d %s", rec.Code, head(rec, 400))
	}
	for _, want := range []string{`action="/assemble/create"`, "harness only", "not a target route"} {
		if !strings.Contains(body, want) {
			t.Errorf("list lacks %q", want)
		}
	}
	if strings.Contains(body, "<script") {
		t.Error("a page carries script")
	}

	// Create through the page: the route mints the id.
	id := assembleCreated(t, h, asA, assembleItemsOne, assembleFirstBody)
	hashOne := sk.ContentHashOf([]byte(assembleFirstBody)).String()

	// DRAFT with one version: approve, archive and a new version are offered;
	// record-as-sent is not, and there is nothing to roll back to.
	rec = h.get(asA, "/assemble/"+id+"?ok=created")
	body = rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `<span class="state">DRAFT</span>`) {
		t.Fatalf("detail: %d %s", rec.Code, head(rec, 600))
	}
	for _, want := range []string{`/approve"`, `/archive"`, `/new_version"`, hashOne, "written by <code>" + subject + "</code>",
		`name="expectedVersion" value="1"`, "Created:", "versions/1\"", "Nothing to roll back to"} {
		if !strings.Contains(body, want) {
			t.Errorf("DRAFT detail lacks %s", want)
		}
	}
	for _, absent := range []string{`/mark_sent"`, `/roll_back"`, "approved by"} {
		if strings.Contains(body, absent) {
			t.Errorf("DRAFT detail offers %s, which the route would refuse", absent)
		}
	}
	if !strings.Contains(body, "<td>1</td>") || !strings.Contains(body, `href="/review/`+assembleArticleOne+`"`) {
		t.Error("the latest version's items are not shown with their revisions")
	}

	// Append a version through the page.
	rec = h.post(asA, "/assemble/"+id+"/new_version", url.Values{
		"expectedVersion": {"1"}, "items": {assembleItemsTwo}, "body": {assembleSecondBody},
	})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/assemble/"+id+"?ok=new_version" {
		t.Fatalf("new version: %d %s %s", rec.Code, rec.Header().Get("Location"), head(rec, 400))
	}
	hashTwo := sk.ContentHashOf([]byte(assembleSecondBody)).String()
	rec = h.get(asA, "/assemble/"+id+"?ok=new_version")
	body = rec.Body.String()
	for _, want := range []string{"latest version 2 of 2", hashTwo, `/roll_back"`, `<option value="1">`, `name="expectedVersion" value="2"`,
		`name="versionNumber" value="2"`, `name="contentHash" value="` + hashTwo + `"`, `name="item" value="` + assembleArticleTwo + ` 2"`, "versions/2\""} {
		if !strings.Contains(body, want) {
			t.Errorf("DRAFT detail after a new version lacks %s", want)
		}
	}
	if strings.Contains(body, `<option value="2">`) {
		t.Error("the rollback form offers the latest version, which the route refuses")
	}

	// A stale page: the form still names version 1, the document is at 2.
	// The route refuses the version before it looks at the approval.
	rec = h.post(asA, "/assemble/"+id+"/approve", url.Values{
		"expectedVersion": {"1"}, "versionNumber": {"2"}, "contentHash": {hashTwo}, "item": {assembleArticleOne + " 1", assembleArticleTwo + " 2"},
	})
	body = rec.Body.String()
	if rec.Code != http.StatusConflict || !strings.Contains(body, `class="code">version_conflict<`) {
		t.Fatalf("stale approve: %d %s", rec.Code, head(rec, 600))
	}
	if !strings.Contains(body, html.EscapeString(refusalCopy["version_conflict"])) {
		t.Fatal("the refusal page did not use the code's copy")
	}

	// A form that lost the version it read is refused by the page itself,
	// because 0 would mean "whatever is there now" to the route.
	if rec := h.post(asA, "/assemble/"+id+"/archive", url.Values{"expectedVersion": {""}}); rec.Code != http.StatusBadRequest {
		t.Fatalf("a form without the version it read: %d, want 400 from the page", rec.Code)
	}

	// Approving other bytes than the version holds: the route says the
	// approval is stale, in the stage's own words.
	rec = h.post(asA, "/assemble/"+id+"/approve", url.Values{
		"expectedVersion": {"2"}, "versionNumber": {"2"}, "contentHash": {hashOne}, "item": {assembleArticleOne + " 1", assembleArticleTwo + " 2"},
	})
	body = rec.Body.String()
	if rec.Code != http.StatusConflict || !strings.Contains(body, `class="code">approval_stale<`) {
		t.Fatalf("approving other bytes: %d %s", rec.Code, head(rec, 600))
	}
	if !strings.Contains(body, html.EscapeString(stage.RefusalCopy()["approval_stale"])) {
		t.Fatal("the refusal page did not use the stage's copy for approval_stale")
	}

	// Approve what the page read.
	rec = h.post(asA, "/assemble/"+id+"/approve", url.Values{
		"expectedVersion": {"2"}, "versionNumber": {"2"}, "contentHash": {hashTwo}, "item": {assembleArticleOne + " 1", assembleArticleTwo + " 2"},
	})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/assemble/"+id+"?ok=approve" {
		t.Fatalf("approve: %d %s %s", rec.Code, rec.Header().Get("Location"), head(rec, 400))
	}
	rec = h.get(asA, "/assemble/"+id+"?ok=approve")
	body = rec.Body.String()
	for _, want := range []string{`<span class="state">APPROVED</span>`, `/mark_sent"`, `/archive"`, `/new_version"`, `/roll_back"`,
		"version 2 approved by <code>" + subject + "</code>", "drops the approval", "Approved."} {
		if !strings.Contains(body, want) {
			t.Errorf("APPROVED detail lacks %s", want)
		}
	}
	if strings.Contains(body, `/approve"`) {
		t.Error("APPROVED still offers approval, which the table forbids")
	}

	// The current version with a verb APPROVED forbids: the transition
	// refusal itself.
	rec = h.post(asA, "/assemble/"+id+"/approve", url.Values{
		"expectedVersion": {"3"}, "versionNumber": {"2"}, "contentHash": {hashTwo}, "item": {assembleArticleOne + " 1", assembleArticleTwo + " 2"},
	})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `class="code">illegal_transition<`) {
		t.Fatalf("illegal verb at the current version: %d %s", rec.Code, head(rec, 600))
	}

	// The version page reads one version and offers a rollback only to an
	// earlier one.
	rec = h.get(asA, "/assemble/"+id+"/versions/1")
	body = rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, assembleFirstBody) || !strings.Contains(body, `name="toVersion" value="1"`) {
		t.Fatalf("version 1: %d %s", rec.Code, head(rec, 600))
	}
	if !strings.Contains(body, "drops the approval") {
		t.Error("version 1 of an approved newsletter does not say a rollback drops the approval")
	}
	rec = h.get(asA, "/assemble/"+id+"/versions/2")
	body = rec.Body.String()
	if !strings.Contains(body, "this version is approved by") || strings.Contains(body, `/roll_back"`) || !strings.Contains(body, "latest version") {
		t.Fatalf("version 2: %s", head(rec, 800))
	}
	rec = h.get(asA, "/assemble/"+id+"/versions/3")
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `class="code">invalid_version<`) {
		t.Fatalf("a version that does not exist: %d %s", rec.Code, head(rec, 600))
	}

	// Record as sent: 200 from the route, "recorded" on the page.
	rec = h.post(asA, "/assemble/"+id+"/mark_sent", url.Values{"expectedVersion": {"3"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("mark sent: %d %s", rec.Code, head(rec, 400))
	}
	rec = h.get(asA, "/assemble/"+id+"?ok=mark_sent")
	body = rec.Body.String()
	for _, want := range []string{`<span class="state">SENT</span>`, `/archive"`, "Recorded as sent", "takes no new versions"} {
		if !strings.Contains(body, want) {
			t.Errorf("SENT detail lacks %s", want)
		}
	}
	for _, absent := range []string{`/approve"`, `/mark_sent"`, `/new_version"`, `/roll_back"`} {
		if strings.Contains(body, absent) {
			t.Errorf("SENT detail offers %s, which the route would refuse", absent)
		}
	}
	if body := h.get(asA, "/assemble/"+id+"/versions/1").Body.String(); strings.Contains(body, `/roll_back"`) || !strings.Contains(body, "cannot be rolled back") {
		t.Error("a SENT newsletter's version page offers a rollback")
	}
	// The guard, through the route: the page did not offer it, and the
	// route refuses it with version_immutable.
	rec = h.post(asA, "/assemble/"+id+"/roll_back", url.Values{"expectedVersion": {"4"}, "toVersion": {"1"}})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `class="code">version_immutable<`) {
		t.Fatalf("rollback of a SENT newsletter: %d %s", rec.Code, head(rec, 600))
	}

	// Archive: terminal, versions still readable.
	rec = h.post(asA, "/assemble/"+id+"/archive", url.Values{"expectedVersion": {"4"}, "reason": {"superseded"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("archive: %d %s", rec.Code, head(rec, 400))
	}
	rec = h.get(asA, "/assemble/"+id+"?ok=archive")
	body = rec.Body.String()
	for _, want := range []string{`<span class="state">ARCHIVED</span>`, "is terminal", "versions/1\"", "versions/2\"", "Archived."} {
		if !strings.Contains(body, want) {
			t.Errorf("ARCHIVED detail lacks %s", want)
		}
	}
	for _, absent := range []string{`/approve"`, `/mark_sent"`, `/new_version"`, `/roll_back"`, `/archive"`} {
		if strings.Contains(body, absent) {
			t.Errorf("ARCHIVED detail offers %s; it is terminal", absent)
		}
	}
	if rec := h.get(asA, "/assemble/"+id+"/versions/2"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), assembleSecondBody) {
		t.Fatalf("an archived newsletter's versions must stay readable: %d", rec.Code)
	}

	// The list shows the row in its final state.
	body = h.get(asA, "/assemble").Body.String()
	if !strings.Contains(body, `href="/assemble/`+id+`"`) || !strings.Contains(body, `<span class="state">ARCHIVED</span>`) || !strings.Contains(body, "<code>"+subject+"</code>") {
		t.Fatalf("list after the story: %s", body[:min(800, len(body))])
	}
}

// TestAssembleWithoutATenantRedirectsToTheOperatorPage: no tenant chosen,
// nothing is asked with nobody's credential.
func TestAssembleWithoutATenantRedirectsToTheOperatorPage(t *testing.T) {
	h, _ := assembleHarness(t)
	for _, path := range []string{"/assemble", "/assemble/nws_2m9q4x7k3b8vn5htgpr61z", "/assemble/nws_2m9q4x7k3b8vn5htgpr61z/versions/1"} {
		if rec := h.get(nil, path); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/console/operator" {
			t.Errorf("GET %s without a tenant: %d %q", path, rec.Code, rec.Header().Get("Location"))
		}
	}
	for _, path := range []string{"/assemble/create", "/assemble/nws_2m9q4x7k3b8vn5htgpr61z/archive"} {
		if rec := h.post(nil, path, url.Values{"expectedVersion": {"1"}}); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/console/operator" {
			t.Errorf("POST %s without a tenant: %d %q", path, rec.Code, rec.Header().Get("Location"))
		}
	}
}

// TestAssembleReaderIsRefusedOnEveryMutation: op-reader's membership carries
// newsletter:read only. The page shows the reader the same verbs, because a
// missing grant is the same flat 403 as any other admission failure and the
// console cannot know which; the route answers not_admitted and the page
// shows that code.
func TestAssembleReaderIsRefusedOnEveryMutation(t *testing.T) {
	h, _ := assembleHarness(t)
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	id := assembleCreated(t, h, asA, assembleItemsOne, assembleFirstBody)
	hashOne := sk.ContentHashOf([]byte(assembleFirstBody)).String()

	asReader := h.as("op-reader", tenanttest.TenantARaw)
	if rec := h.get(asReader, "/assemble"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `href="/assemble/`+id+`"`) {
		t.Fatalf("the reader cannot list: %d %s", rec.Code, head(rec, 400))
	}
	if rec := h.get(asReader, "/assemble/"+id+"/versions/1"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), assembleFirstBody) {
		t.Fatalf("the reader cannot read a version: %d %s", rec.Code, head(rec, 400))
	}
	for _, tc := range []struct {
		path   string
		values url.Values
	}{
		{"/assemble/create", url.Values{"title": {"t"}, "items": {assembleItemsOne}, "body": {assembleFirstBody}}},
		{"/assemble/" + id + "/new_version", url.Values{"expectedVersion": {"1"}, "items": {assembleItemsOne}, "body": {assembleSecondBody}}},
		{"/assemble/" + id + "/approve", url.Values{"expectedVersion": {"1"}, "versionNumber": {"1"}, "contentHash": {hashOne}, "item": {assembleItemsOne}}},
		{"/assemble/" + id + "/mark_sent", url.Values{"expectedVersion": {"1"}}},
		{"/assemble/" + id + "/archive", url.Values{"expectedVersion": {"1"}, "reason": {"r"}}},
	} {
		rec := h.post(asReader, tc.path, tc.values)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `class="code">not_admitted<`) {
			t.Errorf("reader on %s: %d %s", tc.path, rec.Code, head(rec, 400))
		}
	}
	// Nothing was written: the document is still at version 1, still DRAFT.
	if body := h.get(asA, "/assemble/"+id).Body.String(); !strings.Contains(body, `name="expectedVersion" value="1"`) || !strings.Contains(body, `<span class="state">DRAFT</span>`) {
		t.Fatal("a refused grant still wrote")
	}
}

// TestAssembleTenantACannotBeSeenFromTenantB: a newsletter created in Tenant A
// is not in Tenant B's list, and its id is a 404 there — indistinguishable
// from an id that never existed, on reads and on commands alike.
func TestAssembleTenantACannotBeSeenFromTenantB(t *testing.T) {
	h, _ := assembleHarness(t)
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	id := assembleCreated(t, h, asA, assembleItemsOne, assembleFirstBody)

	asB := h.as(h.pair.B.Principal.Subject, tenanttest.TenantBRaw)
	rec := h.get(asB, "/assemble")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "No newsletters in this tenant") || strings.Contains(rec.Body.String(), id) {
		t.Fatalf("Tenant B's list: %d %s", rec.Code, head(rec, 600))
	}
	for _, path := range []string{"/assemble/" + id, "/assemble/" + id + "/versions/1"} {
		if rec := h.get(asB, path); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `class="code">newsletter_not_found<`) {
			t.Errorf("Tenant B reading %s: %d %s", path, rec.Code, head(rec, 400))
		}
	}
	if rec := h.post(asB, "/assemble/"+id+"/archive", url.Values{"expectedVersion": {"1"}, "reason": {"r"}}); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `class="code">newsletter_not_found<`) {
		t.Errorf("Tenant B archiving A's newsletter: %d %s", rec.Code, head(rec, 400))
	}
	// A's own view is untouched.
	if body := h.get(asA, "/assemble/"+id).Body.String(); !strings.Contains(body, `<span class="state">DRAFT</span>`) {
		t.Fatal("Tenant A's newsletter changed")
	}
}

// TestAssembleRefusesACreateTheRouteRefuses: the page passes the route's own
// refusal on. An identifier that already exists and a body the grammar
// refuses are the route's answers, keyed on the code.
func TestAssembleRefusesACreateTheRouteRefuses(t *testing.T) {
	h, stage := assembleHarness(t)
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	rec := h.post(asA, "/assemble/create", url.Values{
		"newsletterId": {"nws_2m9q4x7k3b8vn5htgpr61z"}, "title": {"EV Weekly"}, "items": {assembleItemsOne}, "body": {assembleFirstBody},
	})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/assemble/nws_2m9q4x7k3b8vn5htgpr61z?ok=created" {
		t.Fatalf("create with a caller-supplied id: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	rec = h.post(asA, "/assemble/create", url.Values{
		"newsletterId": {"nws_2m9q4x7k3b8vn5htgpr61z"}, "title": {"EV Weekly again"}, "items": {assembleItemsOne}, "body": {assembleFirstBody},
	})
	body := rec.Body.String()
	if rec.Code != http.StatusConflict || !strings.Contains(body, `class="code">newsletter_already_exists<`) || !strings.Contains(body, html.EscapeString(stage.RefusalCopy()["newsletter_already_exists"])) {
		t.Fatalf("a second create with the same id: %d %s", rec.Code, head(rec, 600))
	}
	rec = h.post(asA, "/assemble/create", url.Values{
		"title": {"EV Weekly"}, "items": {assembleArticleOne + " not-a-revision"}, "body": {assembleFirstBody},
	})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `class="code">invalid_request<`) {
		t.Fatalf("an item without a revision: %d %s", rec.Code, head(rec, 600))
	}
}
