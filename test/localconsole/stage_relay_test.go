package main

import (
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The relay is what makes the console one pipeline rather than five islands.
// These tests drive the whole business story through the pages, as a person
// at a browser would: a source is registered and enabled, a run collects two
// Turkish items, the relay turns them into drafts and offers them to the
// candidate pool, a pass finds one story, the primary is reviewed, approved
// and published, and an issue is assembled around it and approved. Nothing
// here reaches a service directly: every step is a page acting through its
// route, and the relay is the one harness-only step between them.

const (
	relayCover    = "mca_2m9q4x7k3b8vn5htgpr61z"
	relayHeadline = "Türkiye'de hızlı şarj ağı 2026'da iki katına çıkıyor"
	relayBody     = "Enerji Bakanlığı, otoyol koridorlarındaki DC hızlı şarj istasyonu sayısının yıl sonuna kadar iki katına çıkarılacağını açıkladı."
	relayIssue    = "<p>Günün elektrikli araç haberleri</p>"
)

var relayArticleLink = regexp.MustCompile(`href="/review/(art_[0-9a-z]{22})"`)

// pipelineHarness builds the five stages the story crosses over one admission
// store, with the relay wired to the same stores the other stages serve, the
// way wireStages does for the process. Collected bodies go to a directory of
// the test's own.
func pipelineHarness(t *testing.T) *stageHarness {
	t.Helper()
	t.Setenv("CONSOLE_DATA_DIR", t.TempDir())
	return newStageHarness(t, func(adm *admissions, clock sk.Clock, log *slog.Logger) []Stage {
		sources := map[string]httpauth.AdmissionSource{}
		for _, boundedContext := range []string{"acquisition", "dedup", "content", "newsletter"} {
			source, err := adm.For(boundedContext)
			if err != nil {
				t.Fatal(err)
			}
			sources[boundedContext] = source
		}
		acquire, err := newAcquireStage(sources["acquisition"], clock, log, tenanttest.CellPrimary)
		if err != nil {
			t.Fatal(err)
		}
		dedup, err := newDedupStage(sources["dedup"], clock, log, tenanttest.CellPrimary)
		if err != nil {
			t.Fatal(err)
		}
		review, err := newReviewStage(sources["content"], clock, log, []string{relayCover}, tenanttest.CellPrimary, testCursorKeys(t))
		if err != nil {
			t.Fatal(err)
		}
		relay, err := newRelayStage(sources["content"], clock, log, acquire.store, acquire.rawItems, review.articles, review.svc, dedup.store)
		if err != nil {
			t.Fatal(err)
		}
		assemble, err := newAssembleStage(sources["newsletter"], clock, log, tenanttest.CellPrimary)
		if err != nil {
			t.Fatal(err)
		}
		return []Stage{acquire, relay, dedup, review, assemble}
	})
}

// collectTwoItems registers a feed, enables it, starts a run, records two
// identical Turkish items under different source item ids and completes the
// run, all through the Acquire pages. The run's version is tracked the way the
// pages hand it back: 2 after the start, one more per item.
func collectTwoItems(t *testing.T, h *stageHarness, as []*http.Cookie) {
	t.Helper()
	rec := h.post(as, "/acquire/register", registration("zes"))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("register: %d %s", rec.Code, head(rec, 600))
	}
	detail := location(t, rec)
	if rec := h.post(as, detail+"/enable", url.Values{"expectedVersion": {"1"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("enable: %d %s", rec.Code, head(rec, 600))
	}
	rec = h.post(as, detail+"/run", url.Values{"batchLimit": {"2"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("start run: %d %s", rec.Code, head(rec, 600))
	}
	runPage := location(t, rec)
	version := 2
	for _, source := range []string{"zes-1", "zes-2"} {
		rec := h.post(as, runPage+"/item", url.Values{
			"expectedVersion": {strconv.Itoa(version)}, "sourceItemId": {source}, "objectClass": {"raw"},
			"headline": {relayHeadline}, "body": {relayBody}, "locale": {"tr"},
		})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("record %s: %d %s", source, rec.Code, head(rec, 600))
		}
		version++
	}
	if rec := h.post(as, runPage+"/complete", url.Values{"expectedVersion": {strconv.Itoa(version)}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("complete: %d %s", rec.Code, head(rec, 600))
	}
}

// pending reads one hop's pending count off the relay page.
func pending(t *testing.T, body, hop string) int {
	t.Helper()
	re := regexp.MustCompile(`<td>` + regexp.QuoteMeta(hop) + `</td><td class="muted">[^<]*</td><td>([0-9]+)</td>`)
	m := re.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no pending count for %s on the page: %s", hop, body[:min(2500, len(body))])
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// press delivers and returns the page the redirect lands on.
func press(t *testing.T, h *stageHarness, as []*http.Cookie) (string, string) {
	t.Helper()
	rec := h.post(as, "/relay/deliver", nil)
	if rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/relay?ok=delivered&n=") {
		t.Fatalf("deliver: %d %q %s", rec.Code, rec.Header().Get("Location"), head(rec, 600))
	}
	landing := rec.Header().Get("Location")
	rec = h.get(as, landing)
	if rec.Code != http.StatusOK {
		t.Fatalf("relay page after delivery: %d %s", rec.Code, head(rec, 600))
	}
	return landing, rec.Body.String()
}

// receiptsOf is the receipts section of a relay page, for a failure message
// that would otherwise be the layout's stylesheet.
func receiptsOf(body string) string {
	if i := strings.Index(body, "<h2>Receipts</h2>"); i >= 0 {
		return strings.ReplaceAll(body[i:], "</tr>", "</tr>\n")
	}
	return body[:min(3000, len(body))]
}

func articleIds(body string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range relayArticleLink.FindAllStringSubmatch(body, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	return out
}

// TestTheRelayCarriesACollectionThroughToAnApprovedIssue is the business
// story end to end, and the proof that the harness runs it: collection,
// normalization, duplicate resolution, review, publication and assembly,
// each through its own context's routes, with the relay between them.
func TestTheRelayCarriesACollectionThroughToAnApprovedIssue(t *testing.T) {
	h := pipelineHarness(t)
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	asB := h.as(h.pair.B.Principal.Subject, tenanttest.TenantBRaw)

	collectTwoItems(t, h, asA)

	// Before the relay: the facts are pending and nothing is a draft yet.
	body := h.get(asA, "/relay").Body.String()
	if n := pending(t, body, hopNormalize); n < 2 {
		t.Fatalf("two receipts were recorded, %d facts are pending", n)
	}
	if n := pending(t, body, hopProject); n != 0 {
		t.Fatalf("nothing was normalized, %d content facts are pending", n)
	}
	if !strings.Contains(body, "Nothing has been relayed") {
		t.Fatal("receipts shown before any delivery")
	}
	if ids := articleIds(h.get(asA, "/review").Body.String()); len(ids) != 0 {
		t.Fatalf("drafts %v exist before the relay ran", ids)
	}

	// One press runs both hops: two drafts, two candidates.
	_, body = press(t, h, asA)
	for _, want := range []string{"Dispatched ", `<span class="state">dispatched</span>`, "normalized into article art_", "offered revision 1 to the candidate pool"} {
		if !strings.Contains(body, want) {
			t.Errorf("the relay page after delivery lacks %q: %s", want, receiptsOf(body))
		}
	}
	if n := strings.Count(body, "normalized into article art_"); n != 2 {
		t.Errorf("normalized %d items, want 2", n)
	}
	if n := strings.Count(body, "offered revision 1 to the candidate pool"); n != 2 {
		t.Errorf("offered %d candidates, want 2", n)
	}
	if strings.Contains(body, "left pending:") {
		t.Errorf("a fact was left pending: %s", receiptsOf(body))
	}
	if a, b := pending(t, body, hopNormalize), pending(t, body, hopProject); a != 0 || b != 0 {
		t.Fatalf("after delivery %d/%d facts are still pending", a, b)
	}

	// A second press finds nothing: the facts were marked, and the inbox
	// claims would make a redelivery a no-op anyway.
	landing, _ := press(t, h, asA)
	if landing != "/relay?ok=delivered&n=0" {
		t.Fatalf("a second press dispatched something: %q", landing)
	}

	// The drafts are Content's: two, in Turkish, DRAFT.
	list := h.get(asA, "/review").Body.String()
	ids := articleIds(list)
	if len(ids) != 2 {
		t.Fatalf("drafts after the relay: %v, want two", ids)
	}
	if !strings.Contains(list, "hızlı şarj ağı 2026") || !strings.Contains(list, `<span class="state">DRAFT</span>`) {
		t.Fatalf("the review list does not show the normalized drafts: %s", list[:min(3000, len(list))])
	}

	// A pass compares both candidates and records one story.
	rec := h.post(asA, "/dedup/runs", url.Values{"thresholdBits": {"3"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("start pass: %d %s", rec.Code, head(rec, 600))
	}
	pass := h.get(asA, rec.Header().Get("Location")).Body.String()
	if !strings.Contains(pass, "<td>3</td><td>2</td><td>1</td>") {
		t.Fatalf("the pass did not compare two candidates into one cluster: %s", pass[:min(3000, len(pass))])
	}
	clusters := h.get(asA, "/dedup/clusters").Body.String()
	for _, id := range ids {
		if !strings.Contains(clusters, `<span class="id">`+id+`</span>`) {
			t.Errorf("the cluster does not name %s: %s", id, clusters[:min(3000, len(clusters))])
		}
	}

	// The first draft goes through review to publication, through the pages.
	article := "/review/" + ids[0]
	if rec := h.post(asA, article+"/submit_for_review", url.Values{"expectedVersion": {"1"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("submit: %d %s", rec.Code, head(rec, 600))
	}
	detail := h.get(asA, article).Body.String()
	hash := regexp.MustCompile(`name="contentHash" value="([0-9a-f]+)"`).FindStringSubmatch(detail)
	if hash == nil {
		t.Fatalf("no content hash on the detail page: %s", detail[:min(1500, len(detail))])
	}
	if rec := h.post(asA, article+"/approve", url.Values{"expectedVersion": {"2"}, "revision": {"1"}, "contentHash": {hash[1]}, "coverAsset": {relayCover}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("approve: %d %s", rec.Code, head(rec, 600))
	}
	detail = h.get(asA, article).Body.String()
	publishAt := regexp.MustCompile(`name="publishAt" value="([^"]+)"`).FindStringSubmatch(detail)
	if publishAt == nil {
		t.Fatalf("no publish default on the page: %s", detail[:min(1500, len(detail))])
	}
	rec = h.post(asA, article+"/publish", url.Values{"expectedVersion": {"3"}, "publishAt": {publishAt[1]}})
	if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "ok=publication_accepted") {
		t.Fatalf("publish: %d %q %s", rec.Code, rec.Header().Get("Location"), head(rec, 600))
	}
	if detail = h.get(asA, article).Body.String(); !strings.Contains(detail, `<span class="state">PUBLISHED</span>`) {
		t.Fatalf("the article is not PUBLISHED after the accepted publication: %s", detail[:min(1500, len(detail))])
	}

	// An issue is assembled around the published revision and approved.
	issue := assembleCreated(t, h, asA, ids[0]+" 1", relayIssue)
	issueHash := sk.ContentHashOf([]byte(relayIssue)).String()
	rec = h.post(asA, "/assemble/"+issue+"/approve", url.Values{
		"expectedVersion": {"1"}, "versionNumber": {"1"}, "contentHash": {issueHash}, "item": {ids[0] + " 1"},
	})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/assemble/"+issue+"?ok=approve" {
		t.Fatalf("approve issue: %d %q %s", rec.Code, rec.Header().Get("Location"), head(rec, 600))
	}
	if page := h.get(asA, "/assemble/"+issue).Body.String(); !strings.Contains(page, `<span class="state">APPROVED</span>`) {
		t.Fatalf("the issue is not APPROVED: %s", page[:min(1500, len(page))])
	}

	// Tenant B saw none of it: no pending facts, no receipts, no drafts, no
	// decisions. A's facts were never read under B's context.
	relayB := h.get(asB, "/relay").Body.String()
	if a, b := pending(t, relayB, hopNormalize), pending(t, relayB, hopProject); a != 0 || b != 0 {
		t.Errorf("tenant B sees %d/%d of tenant A's pending facts", a, b)
	}
	if !strings.Contains(relayB, "Nothing has been relayed") {
		t.Error("tenant B sees tenant A's receipts")
	}
	if got := articleIds(h.get(asB, "/review").Body.String()); len(got) != 0 {
		t.Errorf("tenant B sees tenant A's drafts: %v", got)
	}
	if clustersB := h.get(asB, "/dedup/clusters").Body.String(); !strings.Contains(clustersB, "No duplicate decisions") {
		t.Error("tenant B sees tenant A's cluster")
	}
}

// TestTheRelayLeavesAFactPendingWhenContentRefusesTheOperator: the relay acts
// under the operator's own admission, so a reader's press cannot normalize
// anything. The raw item facts stay pending with Content's refusal on their
// receipts, the fact nobody subscribes to is dispatched to nobody, and an
// editor's press then delivers what was left — at least once, nothing lost.
func TestTheRelayLeavesAFactPendingWhenContentRefusesTheOperator(t *testing.T) {
	h := pipelineHarness(t)
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	asReader := h.as("op-reader", tenanttest.TenantARaw)

	collectTwoItems(t, h, asA)

	_, body := press(t, h, asReader)
	if !strings.Contains(body, "left pending: Content refused it") {
		t.Fatalf("the reader's press did not report Content's refusal: %s", receiptsOf(body))
	}
	if strings.Contains(body, "normalized into article") {
		t.Fatal("a reader normalized an item")
	}
	if n := pending(t, body, hopNormalize); n != 2 {
		t.Fatalf("%d facts pending after the reader's press, want the two raw item facts", n)
	}
	if ids := articleIds(h.get(asA, "/review").Body.String()); len(ids) != 0 {
		t.Fatalf("drafts %v exist after a refused delivery", ids)
	}

	_, body = press(t, h, asA)
	if n := strings.Count(body, "normalized into article art_"); n != 2 {
		t.Fatalf("the editor's press normalized %d items, want the two left pending: %s", n, receiptsOf(body))
	}
	if n := pending(t, body, hopNormalize); n != 0 {
		t.Fatalf("%d facts still pending after the editor's press", n)
	}
}

// TestTheRelayRefusesAnOperatorAsARouteWould: no tenant chosen sends the
// operator to the switcher; a tenant chosen with no credential is the
// routes' own 401, rendered as the refusal page with the same code.
func TestTheRelayRefusesAnOperatorAsARouteWould(t *testing.T) {
	h := pipelineHarness(t)

	rec := h.get(nil, "/relay")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/console/operator" {
		t.Fatalf("no operator: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	rec = h.post(nil, "/relay/deliver", nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/console/operator" {
		t.Fatalf("no operator, deliver: %d %q", rec.Code, rec.Header().Get("Location"))
	}

	tenantOnly := []*http.Cookie{{Name: tenantCookie, Value: tenanttest.TenantARaw}}
	rec = h.get(tenantOnly, "/relay")
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), `class="code">unauthenticated<`) {
		t.Fatalf("a tenant without a credential: %d %s", rec.Code, head(rec, 600))
	}
	rec = h.post(tenantOnly, "/relay/deliver", nil)
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), `class="code">unauthenticated<`) {
		t.Fatalf("a tenant without a credential, deliver: %d %s", rec.Code, head(rec, 600))
	}
}
