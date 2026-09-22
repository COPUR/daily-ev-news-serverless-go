package main

import (
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The platform source catalogue and the subscribe page. The catalogue is one
// platform fact read through the tenant-admitted route; a subscription is
// this tenant's policy; the platform family is read through the system
// context the harness builds, and nowhere else.

const (
	seededApiKey    = "epdk-sarjtr"
	seededScrapeKey = "zes"
	seededFeedKey   = "ev-press-feed-example"
)

func TestTheCatalogueIsSeededFromTheEnablementRecord(t *testing.T) {
	record, err := loadPlatformSourceCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	if record.DefaultEnabled {
		t.Fatal("the record enables by default")
	}
	if !record.enabled(seededApiKey) || !record.enabled(seededFeedKey) || record.enabled(seededScrapeKey) {
		t.Fatalf("enabled keys = %v", record.EnabledKeys)
	}
	// An alias resolves to its canonical key and is never a second key.
	record.EnabledKeys = []string{"sarj-tr"}
	if !record.enabled(seededApiKey) {
		t.Fatal("the alias sarj-tr did not resolve to epdk-sarjtr")
	}
}

func TestACatalogueStorySubscribesThroughTheRoutes(t *testing.T) {
	h := acquireHarness(t)

	// (b) no tenant: the subscribe page sends the operator to the switcher;
	// the platform page needs an operator, not a tenant.
	if rec := h.post(nil, "/acquire/subscribe", url.Values{"definitionId": {"psd_0epdksarjtr00000000001"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("subscribe with no operator: %d", rec.Code)
	}
	if rec := h.get(nil, "/acquire/platform"); rec.Code != http.StatusSeeOther {
		t.Fatalf("platform page with no operator: %d", rec.Code)
	}

	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)

	// The catalogue lists the three seeded definitions with their hosts,
	// their enablement, and a Subscribe form each; the definition id is a
	// hidden field, never typed.
	rec := h.get(asA, "/acquire")
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, head(rec, 600))
	}
	for _, want := range []string{
		"Platform source catalogue",
		"<td>" + seededApiKey + "</td>", "<code>https://sarjtr.epdk.gov.tr/sarjet/api/stations</code>",
		"<td>" + seededScrapeKey + "</td>", "<code>https://zes.net/tr/fiyatlandirma</code>",
		"<td>" + seededFeedKey + "</td>",
		`name="definitionId" value="psd_0epdksarjtr00000000001"`,
		`href="/acquire/platform"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the catalogue panel lacks %s", want)
		}
	}
	if strings.Count(body, `action="/acquire/subscribe"`) != 3 {
		t.Fatalf("want one Subscribe form per definition, got %d", strings.Count(body, `action="/acquire/subscribe"`))
	}
	// The platform's promises to the source are not the tenant's to read.
	if strings.Contains(body, "example.org/bot") {
		t.Fatal("the catalogue shows the platform's user agent")
	}

	// Subscribe to the enabled API definition: 201 becomes the detail page.
	rec = h.post(asA, "/acquire/subscribe", url.Values{"definitionId": {"psd_0epdksarjtr00000000001"}})
	if rec.Code != http.StatusSeeOther || !strings.HasSuffix(rec.Header().Get("Location"), "?ok=subscribed") {
		t.Fatalf("subscribe: %d %s %q", rec.Code, head(rec, 600), rec.Header().Get("Location"))
	}
	detail := location(t, rec)
	rec = h.get(asA, detail+"?ok=subscribed")
	body = rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, html.EscapeString(acquireNotices["subscribed"])) {
		t.Fatalf("detail after subscribe: %d %s", rec.Code, head(rec, 600))
	}
	for _, want := range []string{"follows a platform definition", `<span class="state">disabled</span>`, `/enable"`} {
		if !strings.Contains(body, want) {
			t.Errorf("subscription detail lacks %s", want)
		}
	}
	// A subscription has no promises of its own: revision is not offered,
	// and the route refuses it if asked anyway.
	if strings.Contains(body, `/revise"`) {
		t.Error("a subscription offers a compliance revision")
	}
	revision := registration("x")
	revision.Set("expectedVersion", "1")
	rec = h.post(asA, detail+"/revise", revision)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `class="code">subscription_stale<`) {
		t.Fatalf("revise on a subscription: %d %s", rec.Code, head(rec, 600))
	}
	if !strings.Contains(rec.Body.String(), html.EscapeString(acquireRefusalCopy["subscription_stale"])) {
		t.Fatal("the refusal page did not use the stage's copy for subscription_stale")
	}

	// Enabling the subscription re-checks the inherited promises and holds.
	rec = h.post(asA, detail+"/enable", url.Values{"expectedVersion": {"1"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("enable subscription: %d %s", rec.Code, head(rec, 600))
	}
	if body := h.get(asA, detail).Body.String(); !strings.Contains(body, `<span class="state">enabled</span>`) || !strings.Contains(body, `/run"`) {
		t.Fatal("an enabled subscription of an enabled definition does not offer a run")
	}

	// The inventory shows the subscription as following a platform definition.
	if body := h.get(asA, "/acquire").Body.String(); !strings.Contains(body, "a platform definition") || !strings.Contains(body, "<td>"+seededApiKey+"</td>") {
		t.Fatal("the inventory does not show the subscription")
	}

	// A subscription to the disabled scrape definition can be enabled, but a
	// run under it is refused: the definition, not the policy, says no.
	rec = h.post(asA, "/acquire/subscribe", url.Values{"definitionId": {"psd_0zesfyat00000000000001"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("subscribe to zes: %d %s", rec.Code, head(rec, 600))
	}
	zes := location(t, rec)
	if rec := h.post(asA, zes+"/enable", url.Values{"expectedVersion": {"1"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("enable zes subscription: %d %s", rec.Code, head(rec, 600))
	}
	rec = h.post(asA, zes+"/run", url.Values{"batchLimit": {"5"}})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `class="code">policy_disabled<`) {
		t.Fatalf("run under a disabled definition: %d %s", rec.Code, head(rec, 600))
	}

	// A definition that does not exist is the route's own not-found.
	rec = h.post(asA, "/acquire/subscribe", url.Values{"definitionId": {"psd_2m9q4x7k3b8vn5htgpr61z"}})
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `class="code">platform_source_not_found<`) {
		t.Fatalf("subscribe to an unknown definition: %d %s", rec.Code, head(rec, 600))
	}

	// The platform family: the same catalogue as platform-source-api serves
	// it, under the system context, with the record beside it.
	rec = h.get(asA, "/acquire/platform")
	body = rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("platform page: %d %s", rec.Code, head(rec, 600))
	}
	for _, want := range []string{"harness only", "platform-source-api", "psd_0epdksarjtr00000000001", "DATA-13", "default enabled <strong>false</strong>", "<code>sarj-tr</code>"} {
		if !strings.Contains(body, want) {
			t.Errorf("the platform page lacks %s", want)
		}
	}
	if strings.Contains(body, "<script") {
		t.Fatal("a page carries script")
	}
}

// (c) A reader holds sources:read: it sees the catalogue and is refused on
// subscribe, with the flat code, and nothing is recorded.
func TestTheReaderSeesTheCatalogueAndCannotSubscribe(t *testing.T) {
	h := acquireHarness(t)
	asReader := h.as("op-reader", tenanttest.TenantARaw)
	if body := h.get(asReader, "/acquire").Body.String(); !strings.Contains(body, "<td>"+seededApiKey+"</td>") {
		t.Fatal("the reader cannot read the catalogue")
	}
	rec := h.post(asReader, "/acquire/subscribe", url.Values{"definitionId": {"psd_0epdksarjtr00000000001"}})
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `class="code">not_admitted<`) {
		t.Fatalf("reader subscribing: %d %s", rec.Code, head(rec, 600))
	}
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	if body := h.get(asA, "/acquire").Body.String(); !strings.Contains(body, "No source policies in this tenant") {
		t.Fatal("a refused subscription was recorded")
	}
}

// (d) Tenant A and Tenant B read one catalogue; A's subscription is A's.
func TestTheCatalogueIsSharedAndSubscriptionsAreNot(t *testing.T) {
	h := acquireHarness(t)
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	rec := h.post(asA, "/acquire/subscribe", url.Values{"definitionId": {"psd_0pressfeed000000000001"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("A subscribes: %d %s", rec.Code, head(rec, 600))
	}
	id := strings.TrimPrefix(location(t, rec), "/acquire/")

	asB := h.as(h.pair.A.Principal.Subject, tenanttest.TenantBRaw)
	rec = h.get(asB, "/acquire")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "<td>"+seededFeedKey+"</td>") {
		t.Fatalf("B does not see the shared catalogue: %d %s", rec.Code, head(rec, 600))
	}
	if strings.Contains(body, id) || !strings.Contains(body, "No source policies in this tenant") {
		t.Fatal("B sees A's subscription")
	}
	// B's own subscription to the same definition is B's own policy.
	rec = h.post(asB, "/acquire/subscribe", url.Values{"definitionId": {"psd_0pressfeed000000000001"}})
	if rec.Code != http.StatusSeeOther || strings.TrimPrefix(location(t, rec), "/acquire/") == id {
		t.Fatalf("B subscribes: %d %q", rec.Code, rec.Header().Get("Location"))
	}
}
