package main

import (
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The administration stage over the real platform family and the real
// administration use case, sharing the console's seeded store. The Session
// and Review stages are built alongside it so that a change made on the
// administration page can be seen where it matters: at the stages that admit.

func newAdminHarness(t *testing.T) *stageHarness {
	t.Helper()
	return newStageHarness(t, func(adm *admissions, clock sk.Clock, log *slog.Logger) []Stage {
		session, err := newSessionStage(adm, clock, log)
		if err != nil {
			t.Fatal(err)
		}
		contentAdmission, err := adm.For("content")
		if err != nil {
			t.Fatal(err)
		}
		review, err := newReviewStage(contentAdmission, clock, log, nil, "cell-local", testCursorKeys(t))
		if err != nil {
			t.Fatal(err)
		}
		admin, err := newAdminStage(adm, log)
		if err != nil {
			t.Fatal(err)
		}
		return []Stage{session, review, admin}
	})
}

// epochOf reads the tenant epoch the detail page was drawn with, which is
// what the page posts back. Reading it from the page rather than from the
// store is the point: a test that took it from the store would not prove the
// page carries it.
var adminEpochPattern = regexp.MustCompile(`name="expectedTenantEpoch" value="(\d+)"`)

func epochOnPage(t *testing.T, body string) string {
	t.Helper()
	match := adminEpochPattern.FindStringSubmatch(body)
	if match == nil {
		t.Fatalf("the page carries no tenant epoch:\n%s", body[:min(2000, len(body))])
	}
	return match[1]
}

var adminVersionPattern = regexp.MustCompile(`name="expectedVersion" value="(\d+)"`)

func versionOnPage(t *testing.T, body string) string {
	t.Helper()
	match := adminVersionPattern.FindStringSubmatch(body)
	if match == nil {
		t.Fatalf("the page carries no membership version:\n%s", body[:min(2000, len(body))])
	}
	return match[1]
}

func TestAdminPagesRedirectAnOperatorWithNoCredential(t *testing.T) {
	h := newAdminHarness(t)
	for _, path := range []string{"/admin", "/admin/tenants/" + tenanttest.TenantARaw} {
		rec := h.get(nil, path)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/console/operator" {
			t.Errorf("%s: %d → %q, want a redirect to the operator page", path, rec.Code, rec.Header().Get("Location"))
		}
	}
}

func TestAdminListShowsEveryTenantWithBothLifecycles(t *testing.T) {
	h := newAdminHarness(t)
	cookies := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)

	rec := h.get(cookies, "/admin")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, head(rec, 400))
	}
	body := rec.Body.String()
	for _, tenant := range []string{tenanttest.TenantARaw, tenanttest.TenantBRaw} {
		if !strings.Contains(body, tenant) {
			t.Errorf("the list omits %s", tenant)
		}
	}
	// Both lifecycles are shown, because they answer different questions.
	// For a healthy tenant the two happen to spell the same word, so the
	// assertion counts the chips rather than looking for two spellings: one
	// per tenant per column. They diverge where it matters — a suspending
	// tenant reads "suspending" to an operator and "suspended" to admission.
	if got := strings.Count(body, `<span class="state">active</span>`); got != 4 {
		t.Errorf("state chips = %d, want 2 per tenant: the domain state and the kernel projection", got)
	}
	// And the page says whose identity it is borrowing.
	if !strings.Contains(body, "reconciler") {
		t.Errorf("the page does not say it acts under a borrowed service identity")
	}
}

// The main story: an active tenant offers exactly one verb, the verb is a
// request and not a completion, and the page afterwards offers none.
func TestAdminLifecycleStoryRequestsASuspensionAndStopsThere(t *testing.T) {
	h := newAdminHarness(t)
	cookies := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	detail := "/admin/tenants/" + tenanttest.TenantARaw

	rec := h.get(cookies, detail)
	if rec.Code != http.StatusOK {
		t.Fatalf("detail: %d %s", rec.Code, head(rec, 400))
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Request suspension") {
		t.Fatalf("an active tenant does not offer a suspension")
	}
	for _, hidden := range []string{"Request reactivation", "Request offboarding"} {
		if strings.Contains(body, hidden) {
			t.Errorf("an active tenant offers %q, which the aggregate refuses", hidden)
		}
	}
	// The destination shown is the waiting state, not "suspended".
	if !strings.Contains(body, "lifecycle_start_receipt_pending") {
		t.Errorf("the page does not say where the verb leads")
	}

	rec = h.post(cookies, detail+"/lifecycle", url.Values{
		"step": {"request_suspension"}, "expectedTenantEpoch": {epochOnPage(t, body)}, "reason": {"security review"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("suspend: %d %s", rec.Code, head(rec, 400))
	}

	rec = h.get(cookies, rec.Header().Get("Location"))
	body = rec.Body.String()
	if !strings.Contains(body, "Suspension requested") {
		t.Errorf("the page does not report what the route answered")
	}
	if strings.Contains(body, "Request suspension") || strings.Contains(body, "Request reactivation") {
		t.Errorf("a tenant waiting for its start fence is offered a verb; its transitions are the broker's")
	}
	if !strings.Contains(body, "offers an operator no step") {
		t.Errorf("the page does not say why it offers nothing")
	}
}

// What the page changes is what every other stage is admitted against. This
// is the assertion that makes the page administration rather than a
// simulation of it.
func TestAdminSuspensionIsRefusedAtTheOtherStages(t *testing.T) {
	h := newAdminHarness(t)
	cookies := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	detail := "/admin/tenants/" + tenanttest.TenantARaw

	if rec := h.get(cookies, "/review"); rec.Code != http.StatusOK {
		t.Fatalf("the editorial queue is refused before the suspension: %d %s", rec.Code, head(rec, 300))
	}
	page := h.get(cookies, detail).Body.String()
	rec := h.post(cookies, detail+"/lifecycle", url.Values{
		"step": {"request_suspension"}, "expectedTenantEpoch": {epochOnPage(t, page)}, "reason": {"security review"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("suspend: %d %s", rec.Code, head(rec, 400))
	}

	rec = h.get(cookies, "/review")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("the editorial queue after the suspension: %d, want 403", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `class="code">not_admitted<`) {
		t.Errorf("the refusal page does not show the code:\n%s", head(rec, 800))
	}
	// And the Session page, which is Tenant Management's own answer, refuses too.
	if rec := h.get(cookies, "/session"); !strings.Contains(rec.Body.String(), "not_admitted") {
		t.Errorf("the session page does not report the suspension:\n%s", head(rec, 800))
	}
}

// A page drawn before someone else acted posts a stale epoch. The route says
// version_conflict and the console keys its copy on that code.
func TestAdminStaleEpochIsAVersionConflict(t *testing.T) {
	h := newAdminHarness(t)
	cookies := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	detail := "/admin/tenants/" + tenanttest.TenantARaw
	stale := epochOnPage(t, h.get(cookies, detail).Body.String())

	if rec := h.post(cookies, detail+"/lifecycle", url.Values{
		"step": {"request_suspension"}, "expectedTenantEpoch": {stale}, "reason": {"first"},
	}); rec.Code != http.StatusSeeOther {
		t.Fatalf("first: %d %s", rec.Code, head(rec, 400))
	}
	rec := h.post(cookies, detail+"/lifecycle", url.Values{
		"step": {"request_suspension"}, "expectedTenantEpoch": {stale}, "reason": {"again"},
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("second: %d, want 409", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `class="code">version_conflict<`) {
		t.Errorf("the refusal page does not show version_conflict:\n%s", head(rec, 800))
	}
}

// A page that posts no epoch at all is refused by the console before the
// route is called, because a command with no epoch is a command that would
// act on whatever the record happens to be.
func TestAdminLifecycleRefusesAFormWithNoEpoch(t *testing.T) {
	h := newAdminHarness(t)
	cookies := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	rec := h.post(cookies, "/admin/tenants/"+tenanttest.TenantARaw+"/lifecycle", url.Values{
		"step": {"request_suspension"}, "reason": {"why"},
	})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `class="code">invalid_request<`) {
		t.Fatalf("status %d:\n%s", rec.Code, head(rec, 800))
	}
}

// The membership story: grant, change, revoke, and then the guard.
func TestAdminMembershipStory(t *testing.T) {
	h := newAdminHarness(t)
	cookies := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	detail := "/admin/tenants/" + tenanttest.TenantARaw

	rec := h.post(cookies, detail+"/memberships", url.Values{
		"change": {"grant"}, "subject": {"op-new"}, "grants": {"news:read"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("grant: %d %s", rec.Code, head(rec, 400))
	}
	body := h.get(cookies, rec.Header().Get("Location")).Body.String()
	if !strings.Contains(body, "Membership granted at version 1") || !strings.Contains(body, "op-new") {
		t.Fatalf("the page does not show the new membership:\n%s", body[:min(2000, len(body))])
	}

	// A second grant for the same subject is refused rather than restarting
	// the version and un-fencing every context issued against the first.
	rec = h.post(cookies, detail+"/memberships", url.Values{
		"change": {"grant"}, "subject": {"op-new"}, "grants": {"news:read"},
	})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `class="code">membership_exists<`) {
		t.Fatalf("second grant: %d\n%s", rec.Code, head(rec, 800))
	}

	// Change the grants at the version the page carries.
	version := versionOnPage(t, body)
	rec = h.post(cookies, detail+"/memberships", url.Values{
		"change": {"change_grants"}, "subject": {"op-new"}, "grants": {"news:read", "news:write"}, "expectedVersion": {version},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("change: %d %s", rec.Code, head(rec, 400))
	}

	// Removing every grant is refused: a revocation is a decision.
	rec = h.post(cookies, detail+"/memberships", url.Values{
		"change": {"change_grants"}, "subject": {"op-new"}, "expectedVersion": {"2"},
	})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `class="code">invalid_request<`) {
		t.Fatalf("no grants: %d\n%s", rec.Code, head(rec, 800))
	}

	// Revoke, then confirm neither command is offered or accepted again.
	rec = h.post(cookies, detail+"/memberships", url.Values{
		"change": {"revoke"}, "subject": {"op-new"}, "expectedVersion": {"2"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("revoke: %d %s", rec.Code, head(rec, 400))
	}
	after := h.get(cookies, rec.Header().Get("Location")).Body.String()
	if !strings.Contains(after, "Membership revoked") || !strings.Contains(after, ">revoked<") {
		t.Errorf("the page does not show the revocation:\n%s", after[:min(2000, len(after))])
	}
	rec = h.post(cookies, detail+"/memberships", url.Values{
		"change": {"revoke"}, "subject": {"op-new"}, "expectedVersion": {"3"},
	})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `class="code">illegal_transition<`) {
		t.Fatalf("second revoke: %d\n%s", rec.Code, head(rec, 800))
	}
}

// Revoking a membership through the page is what the other stages are
// admitted against on the next request.
func TestAdminRevocationIsRefusedAtTheOtherStages(t *testing.T) {
	h := newAdminHarness(t)
	subject := h.pair.A.Principal.Subject
	cookies := h.as(subject, tenanttest.TenantARaw)
	detail := "/admin/tenants/" + tenanttest.TenantARaw

	body := h.get(cookies, detail).Body.String()
	rec := h.post(cookies, detail+"/memberships", url.Values{
		"change": {"revoke"}, "subject": {subject}, "expectedVersion": {versionOnPage(t, body)},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("revoke: %d %s", rec.Code, head(rec, 400))
	}
	if rec := h.get(cookies, "/review"); rec.Code != http.StatusForbidden {
		t.Fatalf("the editorial queue after the revocation: %d, want 403", rec.Code)
	}
}

// Tenant A and Tenant B through the pages: a membership granted in one is not
// visible in the other, and the administration page reads each on its own.
func TestTenantIsolationAdminPagesKeepTheTenantsApart(t *testing.T) {
	h := newAdminHarness(t)
	cookies := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)

	if rec := h.post(cookies, "/admin/tenants/"+tenanttest.TenantARaw+"/memberships", url.Values{
		"change": {"grant"}, "subject": {"op-only-in-a"}, "grants": {"news:read"},
	}); rec.Code != http.StatusSeeOther {
		t.Fatalf("grant in A: %d %s", rec.Code, head(rec, 400))
	}
	b := h.get(cookies, "/admin/tenants/"+tenanttest.TenantBRaw)
	if b.Code != http.StatusOK {
		t.Fatalf("read B: %d", b.Code)
	}
	if strings.Contains(b.Body.String(), "op-only-in-a") {
		t.Errorf("Tenant B's page shows a membership granted in Tenant A")
	}
}

func TestAdminUnknownTenantIsAPlainNotFound(t *testing.T) {
	h := newAdminHarness(t)
	cookies := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	rec := h.get(cookies, "/admin/tenants/tnt_01JBQZ0000000000000000000A")
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `class="code">tenant_not_found<`) {
		t.Fatalf("status %d:\n%s", rec.Code, head(rec, 800))
	}
}

// The verbs a page offers are the use case's step table and never a list the
// console keeps. A label missing from the console's map shows the step's own
// name, so a step added to the table is visible rather than hidden.
func TestAdminVerbsComeFromTheStepTable(t *testing.T) {
	verbs := adminVerbsFrom([]adminStepWire{
		{Step: "request_suspension", Reaches: "lifecycle_start_receipt_pending"},
		{Step: "a_step_the_console_has_no_words_for", Reaches: "somewhere"},
	})
	if len(verbs) != 2 {
		t.Fatalf("verbs = %d, want 2", len(verbs))
	}
	if verbs[0].Label != "Request suspension" || verbs[0].Note == "" {
		t.Errorf("the known step lost its words: %+v", verbs[0])
	}
	if verbs[1].Label != "a_step_the_console_has_no_words_for" {
		t.Errorf("an unlabelled step was hidden rather than shown: %+v", verbs[1])
	}
}
