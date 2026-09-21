package main

import (
	"html"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The CPO stage over the shared stage harness: Tenant Management's real use
// case admits, the read pilot's real adapter answers, and the pages read the
// wire. Nothing here reaches the station queries or the seeds except the one
// seed call a tenant's watches need, which goes through the watch seed's own
// Put — there is no route that could create a watch, so that is the only
// way a tenant-owned fact enters the pilot.

// cpoForeignTenant is a well-formed tenant id that no seed ever wrote a
// membership for. It exists to prove that the navigation cookie is an
// assertion the route re-checks against admission, not an authority the
// console confers.
const cpoForeignTenant = "tnt_01JBQZ3F7K29QD8M4XZ6B1VN5J"

func cpoHarness(t *testing.T) (*stageHarness, *cpoStage) {
	t.Helper()
	var stage *cpoStage
	h := newStageHarness(t, func(adm *admissions, clock sk.Clock, log *slog.Logger) []Stage {
		source, err := adm.For("cpointelligence")
		if err != nil {
			t.Fatal(err)
		}
		stage, err = newCpoStage(source, clock, log)
		if err != nil {
			t.Fatal(err)
		}
		return []Stage{stage}
	})
	return h, stage
}

// withTenant swaps the navigation cookie for another tenant, the way a
// browser with an edited cookie would present it. It changes nothing about
// the credential.
func withTenant(cookies []*http.Cookie, tenant string) []*http.Cookie {
	out := make([]*http.Cookie, 0, len(cookies))
	for _, c := range cookies {
		if c.Name == tenantCookie {
			c = &http.Cookie{Name: tenantCookie, Value: tenant}
		}
		out = append(out, c)
	}
	return out
}

func mustOK(t *testing.T, rec *httptest.ResponseRecorder, what string) string {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", what, rec.Code, head(rec, 800))
	}
	return rec.Body.String()
}

// mainOf is what the stage rendered: everything after the layout's header,
// which carries the operator banner (with the chosen tenant's id) and the
// layout's own "change operator" form.
func mainOf(t *testing.T, body string) string {
	t.Helper()
	i := strings.Index(body, "<main>")
	if i < 0 {
		t.Fatalf("no <main> in %s", body[:min(400, len(body))])
	}
	return body[i:]
}

// TestTheCpoStageWalksTheReadPilotThroughItsPages is the story: the list, a
// bounded page, a filter, the detail with its sockets and freshness, and at
// every step what the page offers and what it does not — here, never a verb.
func TestTheCpoStageWalksTheReadPilotThroughItsPages(t *testing.T) {
	h, _ := cpoHarness(t)
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)

	// The list: every seeded station, every marker the view can produce,
	// the scope kind and never the tenant id, and no form that posts.
	body := mustOK(t, h.get(asA, "/cpo"), "list")
	for _, want := range []string{
		`href="/cpo/` + cpoSeedStationGreen + `"`, `href="/cpo/` + cpoSeedStationAvailable + `"`,
		`href="/cpo/` + cpoSeedStationFaulted + `"`, `href="/cpo/` + cpoSeedStationMaintenance + `"`,
		`<span class="state">available-green</span>`, `<span class="state">available</span>`, `<span class="state">unavailable</span>`,
		"first 4 of at most 25", "Scope <code>tenant</code>", "Harness only", `href="/cpo/platform?`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("list lacks %q", want)
		}
	}
	content := mainOf(t, body)
	for _, absent := range []string{`method="post"`, "<script", tenanttest.TenantARaw, "Sync now", "sync now"} {
		if strings.Contains(content, absent) {
			t.Errorf("list must not contain %q", absent)
		}
	}
	if strings.Count(content, "<form") != 1 || strings.Count(content, "<button") != 1 {
		t.Errorf("the list has %d forms and %d buttons; the filter is the only one", strings.Count(content, "<form"), strings.Count(content, "<button"))
	}
	// The filter offers exactly the domain's socket types, derived from
	// the constants, and the bounded page sizes.
	for socketType := domain.SocketTypeACType2; socketType.IsValid(); socketType++ {
		if !strings.Contains(body, `name="socketType" value="`+socketType.String()+`"`) {
			t.Errorf("filter does not offer socket type %s", socketType)
		}
	}
	if !strings.Contains(body, `name="socketType" value="dc_chademo"`) || strings.Contains(body, `name="socketType" value="invalid"`) {
		t.Error("the socket type set is not the domain's closed set")
	}
	if !strings.Contains(body, `<option value="50" `) && !strings.Contains(body, `<option value="50">`) {
		t.Error("the page does not offer the route's bound as a page size")
	}

	// A smaller page is the first two stations in id order and says so.
	body = mustOK(t, h.get(asA, "/cpo?limit=2"), "page of two")
	if !strings.Contains(body, "first 2 of at most 2") || !strings.Contains(body, cpoSeedStationGreen) || !strings.Contains(body, cpoSeedStationAvailable) || strings.Contains(body, `href="/cpo/`+cpoSeedStationFaulted+`"`) {
		t.Fatalf("page of two: %s", body[:min(1200, len(body))])
	}
	// A page size outside the route's bound is the route's refusal, keyed
	// on the code, not something the page decided for itself.
	rec := h.get(asA, "/cpo?limit=500")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `class="code">invalid_request<`) {
		t.Fatalf("limit 500: %d %s", rec.Code, head(rec, 600))
	}
	// Filters go to the route as its closed query: socket type narrows,
	// available-only narrows, an operator narrows; a type the domain does not
	// know is the route's invalid_request.
	body = mustOK(t, h.get(asA, "/cpo?socketType=dc_chademo&limit=25"), "chademo filter")
	if !strings.Contains(body, "first 2 of") || strings.Contains(body, `href="/cpo/`+cpoSeedStationAvailable+`"`) {
		t.Fatalf("socket type filter: %s", body[:min(1200, len(body))])
	}
	if !strings.Contains(body, `value="dc_chademo" checked`) {
		t.Error("the chosen socket type is not echoed into the form")
	}
	// The harness-only link carries the same query to the platform family,
	// with its separators intact (HTML-escaped, not percent-encoded).
	if !strings.Contains(body, `href="/cpo/platform?limit=25&amp;socketType=dc_chademo"`) {
		t.Errorf("the platform link does not carry the query: %s", body[:min(2500, len(body))])
	}
	body = mustOK(t, h.get(asA, "/cpo?availableOnly=true&limit=25"), "available filter")
	if !strings.Contains(body, "first 2 of") || strings.Contains(body, `href="/cpo/`+cpoSeedStationFaulted+`"`) {
		t.Fatalf("available-only filter: %s", body[:min(1200, len(body))])
	}
	body = mustOK(t, h.get(asA, "/cpo?operator="+cpoSeedOperatorSample+"&limit=25"), "operator filter")
	if !strings.Contains(body, "first 2 of") || strings.Contains(body, `href="/cpo/`+cpoSeedStationGreen+`"`) {
		t.Fatalf("operator filter: %s", body[:min(1200, len(body))])
	}
	rec = h.get(asA, "/cpo?socketType=tesla&limit=25")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `class="code">invalid_request<`) {
		t.Fatalf("unknown socket type: %d %s", rec.Code, head(rec, 600))
	}
	// A filter that matches nothing is an empty page, not a refusal, and
	// the empty state names what can be widened and offers no sync.
	body = mustOK(t, h.get(asA, "/cpo?operator=epdk:op-nobody&limit=25"), "empty page")
	if !strings.Contains(body, "No stations match these filters") || strings.Contains(body, "<table>") {
		t.Fatalf("empty page: %s", body[:min(1200, len(body))])
	}

	// The detail: sockets with their current price and status, the socket
	// with no window covering now, freshness, the overlay panel, and no verb.
	body = mustOK(t, h.get(asA, "/cpo/"+cpoSeedStationGreen), "detail")
	for _, want := range []string{
		"Example Charge — Sultanahmet", `<span class="state">available-green</span>`, "revision 1",
		`<span class="state">free</span>`, `<span class="state">in_use</span>`, "8.4567", "TRY",
		"no price window covers now", "no status window covers now",
		"Freshness", "Source revision", cpoSeedSourceRevision, "1h 00m",
		"Not watched by this tenant", "What can happen next", "Nothing from here", "reachable by no route",
		`href="https://reservations.example/stations/1001"`, "Back to the list",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("detail lacks %q", want)
		}
	}
	content = mainOf(t, body)
	for _, absent := range []string{"<form", "<button", "<script", tenanttest.TenantARaw, `name="watch`} {
		if strings.Contains(content, absent) {
			t.Errorf("detail must not contain %q", absent)
		}
	}
	// The observed statuses on the wire are the domain's closed set, rendered
	// as text, never as a colour alone.
	body = mustOK(t, h.get(asA, "/cpo/"+cpoSeedStationFaulted), "faulted detail")
	if !strings.Contains(body, `<span class="state">fault</span>`) || !strings.Contains(body, `<span class="state">non_business_hours</span>`) || !strings.Contains(body, "No socket is free now") {
		t.Fatalf("faulted station: %s", body[:min(1500, len(body))])
	}

	// A station the projection does not hold is the route's 404, with the
	// stage's own copy for the code.
	rec = h.get(asA, "/cpo/epdk:9999")
	body = rec.Body.String()
	if rec.Code != http.StatusNotFound || !strings.Contains(body, `class="code">station_not_found<`) {
		t.Fatalf("missing station: %d %s", rec.Code, head(rec, 600))
	}
	if !strings.Contains(body, html.EscapeString(h.console.copyFor("cpo", "station_not_found"))) {
		t.Error("the refusal page did not use the stage's copy for station_not_found")
	}
	// A malformed station id is the route's invalid_request; the page never
	// parsed it.
	rec = h.get(asA, "/cpo/not-qualified")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `class="code">invalid_request<`) {
		t.Fatalf("malformed id: %d %s", rec.Code, head(rec, 600))
	}
}

// TestTheCpoStageNeedsAChosenTenant is rule (b): with no operator, every
// page sends the operator to the switcher rather than calling a route with
// nobody's credential.
func TestTheCpoStageNeedsAChosenTenant(t *testing.T) {
	h, _ := cpoHarness(t)
	for _, path := range []string{"/cpo", "/cpo/" + cpoSeedStationGreen, "/cpo/platform", "/cpo/platform/" + cpoSeedStationGreen} {
		rec := h.get(nil, path)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/console/operator" {
			t.Errorf("%s without an operator: %d → %q", path, rec.Code, rec.Header().Get("Location"))
		}
	}
}

// TestTheCpoStageRefusesATenantTheOperatorIsNotAMemberOf is rule (c) for a
// stage with no mutating page. The seed gives "op-reader" cpo:read, so the
// reader is admitted to read and the page shows the projection. The refusal
// proven instead is admission's: the navigation cookie names a tenant the
// seed never wrote a membership for, and the route answers the collapsed
// not_admitted, the same code a missing grant would produce. The page keys
// its copy on that code.
func TestTheCpoStageRefusesATenantTheOperatorIsNotAMemberOf(t *testing.T) {
	h, _ := cpoHarness(t)
	asReader := h.as("op-reader", tenanttest.TenantARaw)
	if body := mustOK(t, h.get(asReader, "/cpo"), "reader list"); !strings.Contains(body, cpoSeedStationGreen) {
		t.Fatalf("op-reader holds cpo:read and must see the projection: %s", body[:min(800, len(body))])
	}
	if _, err := sk.ParseTenantId(cpoForeignTenant); err != nil {
		t.Fatalf("the foreign tenant id must be well-formed so that admission, not parsing, refuses it: %v", err)
	}
	for _, path := range []string{"/cpo", "/cpo/" + cpoSeedStationGreen} {
		rec := h.get(withTenant(asReader, cpoForeignTenant), path)
		body := rec.Body.String()
		if rec.Code != http.StatusForbidden || !strings.Contains(body, `class="code">not_admitted<`) {
			t.Fatalf("%s in a tenant with no membership: %d %s", path, rec.Code, head(rec, 600))
		}
		if !strings.Contains(body, html.EscapeString(refusalCopy["not_admitted"])) {
			t.Errorf("%s: the refusal page did not use the shared copy for not_admitted", path)
		}
		if strings.Contains(body, cpoSeedStationGreen+"</a>") {
			t.Errorf("%s: a refused page still lists a station", path)
		}
	}
}

// TestTheCpoStageKeepsTheOverlayToTheAdmittedTenant is rule (d). The
// platform fact is shared by design — both tenants read the same station
// under the platform scope — so what must not cross is the tenant-owned
// overlay: Tenant A's watches, seeded for A alone through the watch seed's
// own Put, show on A's page and not on B's, whichever operator asks.
func TestTheCpoStageKeepsTheOverlayToTheAdmittedTenant(t *testing.T) {
	h, stage := cpoHarness(t)
	if err := stage.seedTenantWatches(tenanttest.TenantARaw); err != nil {
		t.Fatal(err)
	}
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	asB := h.as(h.pair.B.Principal.Subject, tenanttest.TenantBRaw)

	body := mustOK(t, h.get(asA, "/cpo/"+cpoSeedStationGreen), "A's detail")
	if !strings.Contains(body, "w-station") || !strings.Contains(body, "<td>station</td>") || strings.Contains(body, "Not watched by this tenant") {
		t.Fatalf("A's station watch is missing from A's page: %s", body[:min(1500, len(body))])
	}
	body = mustOK(t, h.get(asA, "/cpo/"+cpoSeedStationFaulted), "A's operator-watched detail")
	if !strings.Contains(body, "w-operator") || !strings.Contains(body, "<td>operator</td>") {
		t.Fatalf("A's operator watch does not reach the operator's station: %s", body[:min(1500, len(body))])
	}
	body = mustOK(t, h.get(asA, "/cpo"), "A's list")
	if !strings.Contains(body, "watched by this tenant 3") {
		t.Fatalf("A's list does not tally its watches: %s", body[:min(1200, len(body))])
	}

	body = mustOK(t, h.get(asB, "/cpo/"+cpoSeedStationGreen), "B's detail")
	if strings.Contains(body, "w-station") || !strings.Contains(body, "Not watched by this tenant") {
		t.Fatalf("A's watch leaked into B's page: %s", body[:min(1500, len(body))])
	}
	body = mustOK(t, h.get(asB, "/cpo"), "B's list")
	if !strings.Contains(body, "watched by this tenant 0") || !strings.Contains(body, cpoSeedStationGreen) {
		t.Fatalf("B's list: %s", body[:min(1200, len(body))])
	}
	// The same operator switching tenants sees B's answer in B, not A's.
	body = mustOK(t, h.get(h.as(h.pair.A.Principal.Subject, tenanttest.TenantBRaw), "/cpo/"+cpoSeedStationGreen), "A's operator in B")
	if strings.Contains(body, "w-station") {
		t.Fatal("A's watch followed A's operator into tenant B")
	}
}

// TestTheCpoPlatformViewIsHarnessOnly: the platform family answers only
// because this stage hands the adapter a system context in-process. The
// page shows the platform scope and no overlay, needs a verified operator
// but no tenant, and says what it is.
func TestTheCpoPlatformViewIsHarnessOnly(t *testing.T) {
	h, stage := cpoHarness(t)
	if err := stage.seedTenantWatches(tenanttest.TenantARaw); err != nil {
		t.Fatal(err)
	}
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)

	body := mustOK(t, h.get(asA, "/cpo/platform"), "platform list")
	for _, want := range []string{"Harness only", "Scope <code>platform</code>", "no human principal can reach", `href="/cpo/platform/` + cpoSeedStationGreen + `"`, "first 4 of at most 25"} {
		if !strings.Contains(body, want) {
			t.Errorf("platform list lacks %q", want)
		}
	}
	if strings.Contains(body, "watched by this tenant") || strings.Contains(body, "<th>Watched</th>") {
		t.Error("the platform list shows a tenant overlay column")
	}
	body = mustOK(t, h.get(asA, "/cpo/platform/"+cpoSeedStationGreen), "platform detail")
	if !strings.Contains(body, "scope <code>platform</code>") || strings.Contains(body, "w-station") || strings.Contains(body, "This tenant's watches") {
		t.Fatalf("platform detail carries an overlay: %s", body[:min(1500, len(body))])
	}
	if !strings.Contains(body, `href="/cpo/`+cpoSeedStationGreen+`"`) {
		t.Error("the platform detail does not link back to the tenant view")
	}
	// The same operator with the cookie naming a tenant nobody seeded: the
	// platform family does not consult admission, so the page still answers
	// — the credential, not the tenant, is what it verifies.
	if rec := h.get(withTenant(asA, cpoForeignTenant), "/cpo/platform"); rec.Code != http.StatusOK {
		t.Fatalf("platform view with a foreign tenant cookie: %d %s", rec.Code, head(rec, 600))
	}
	// Without a credential the route's own verifier refuses before the seam
	// is asked; the page never gets that far because it redirects first.
	if rec := h.get(nil, "/cpo/platform"); rec.Code != http.StatusSeeOther {
		t.Fatalf("platform view without an operator: %d", rec.Code)
	}
}

// TestTheCpoStageOffersNoVerbBecauseTheDomainHasNoTable is the ADR-0033
// verb test for a context with no transition table: the verb set is empty,
// and the pages say why instead of drawing a disabled control.
func TestTheCpoStageOffersNoVerbBecauseTheDomainHasNoTable(t *testing.T) {
	h, _ := cpoHarness(t)
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	for _, path := range []string{"/cpo", "/cpo/" + cpoSeedStationGreen, "/cpo/platform", "/cpo/platform/" + cpoSeedStationGreen} {
		content := mainOf(t, mustOK(t, h.get(asA, path), path))
		if strings.Contains(content, `method="post"`) {
			t.Errorf("%s offers a verb", path)
		}
		// A list has the filter form, a GET; a detail has no form at all.
		forms, gets := strings.Count(content, "<form"), strings.Count(content, `method="get"`)
		isDetail := strings.HasSuffix(path, cpoSeedStationGreen)
		if forms != gets || (isDetail && forms != 0) || (!isDetail && forms != 1) {
			t.Errorf("%s: %d forms, %d of them GET", path, forms, gets)
		}
	}
	// There is no version, no expectedVersion and no conflict code in this
	// adapter: rule (e) has nothing to exercise, and a page that carried an
	// expectedVersion field would be inventing one.
	body := mustOK(t, h.get(asA, "/cpo/"+cpoSeedStationGreen), "detail")
	if strings.Contains(body, "expectedVersion") {
		t.Error("the detail carries a version field no route reads")
	}
}

// TestTheCpoStageRefusalCopyCoversItsOwnCodes: the stage adds copy for
// exactly the codes its problem.go has and the shared map lacks, and never
// replaces a shared entry.
func TestTheCpoStageRefusalCopyCoversItsOwnCodes(t *testing.T) {
	_, stage := cpoHarness(t)
	own := stage.RefusalCopy()
	for _, code := range []string{"station_not_found", "read_failed", "internal_error"} {
		if own[code] == "" {
			t.Errorf("no copy for %s", code)
		}
		if _, shared := refusalCopy[code]; shared {
			t.Errorf("%s is already in the shared set", code)
		}
	}
	for code := range own {
		if _, shared := refusalCopy[code]; shared {
			t.Errorf("the stage replaces the shared copy for %s", code)
		}
	}
	if _, shared := refusalCopy["not_admitted"]; !shared {
		t.Fatal("the shared set must carry not_admitted, which this stage relies on")
	}
	_ = application.MaxPageSize
}

// TestTheCpoSeedsFailClosedOnScope: the seeded readers refuse a scope that
// is not theirs, so a wiring mistake could not serve a platform fact to a
// tenant scope or a tenant's watches to the platform.
func TestTheCpoSeedsFailClosedOnScope(t *testing.T) {
	_, stage := cpoHarness(t)
	pair := tenanttest.Paired(t)
	if _, err := stage.stations.Station(t.Context(), pair.A.Scope, cpoSeedStationGreen); err == nil {
		t.Error("the station seed served a platform fact under a tenant scope")
	}
	if _, err := stage.stations.ListStations(t.Context(), sk.DataScope{}, application.StationFilter{}, 10); err == nil {
		t.Error("the station seed listed under a zero scope")
	}
	if err := stage.watches.Put(sk.PlatformScope()); err == nil {
		t.Error("the watch seed accepted the platform scope")
	}
	if _, err := stage.watches.Watches(t.Context(), pair.Platform.Context, nil); err == nil {
		t.Error("the watch seed answered a platform context")
	}
	if err := stage.seedTenantWatches("not-a-tenant"); err == nil {
		t.Error("a malformed tenant seeded watches")
	}
}
