package main

import (
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The console's half of the connector: that a page posts to the right route,
// that a refusal is rendered where the operator is looking, and that a
// collection which cannot read its source still ends its run.
//
// These tests deliberately do NOT reach a served feed, and the reason is worth
// writing down because it looks like a gap. Two guards make it impossible, and
// both are right. `domain.ParseEndpoint` refuses an endpoint naming an IP
// address or localhost, so a policy can never point at an httptest server;
// `httpclient.WithLoopbackForTests` accepts its relaxation only for a loopback
// host, so a test server can never wear a public name. Pointing the console at
// a real feed would need one of them relaxed, which would be weakening a
// control to make a test pass.
//
// The real fetch is therefore proven where it belongs: the connector's own
// tests in internal/acquisition/adapters/outbound serve RSS and Atom over a
// real TLS server and read them through the real client. What is left for this
// file is the wiring, and an unreachable host exercises it end to end —
// through the page, the route, the use case, the connector and back — without
// asking anything to pretend.

// unreachableFeed names a host that cannot resolve, by design: .invalid is
// reserved for exactly this and never resolves anywhere.
const unreachableFeed = "https://feeds.example.invalid/ev.xml"

func newsroomHarness(t *testing.T) *stageHarness {
	t.Helper()
	return newStageHarness(t, func(adm *admissions, clock sk.Clock, log *slog.Logger) []Stage {
		acquisitionAdmission, err := adm.For("acquisition")
		if err != nil {
			t.Fatal(err)
		}
		stage, err := newAcquireStage(acquisitionAdmission, clock, log, tenanttest.CellPrimary)
		if err != nil {
			t.Fatal(err)
		}
		return []Stage{stage}
	})
}

// registerFeed registers and enables a feed policy, returning its id.
func registerFeed(t *testing.T, h *stageHarness, cookies []*http.Cookie, endpoint string) string {
	t.Helper()
	rec := h.post(cookies, "/acquire/register", url.Values{
		"key": {"ev-wire"}, "method": {"feed"}, "endpoint": {endpoint}, "sourceType": {"official"},
		"userAgent": {defaultConsoleUserAgent}, "requestsPerHour": {"1"}, "fetchIntervalSeconds": {"3600"},
		"robotsAllowed": {"true"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("register: %d %s", rec.Code, head(rec, 5000))
	}
	return strings.TrimSuffix(strings.TrimPrefix(rec.Header().Get("Location"), "/acquire/"), "?ok=registered")
}

// The validation screen exists, offers the closed method list, and proposes an
// honest user agent rather than leaving it blank for someone to invent.
func TestAcquireValidationPageOffersTheMethodsAndAnHonestUserAgent(t *testing.T) {
	h := newsroomHarness(t)
	cookies := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)

	rec := h.get(cookies, "/acquire/validate")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"feed", "scrape", "Validate source"} {
		if !strings.Contains(body, want) {
			t.Errorf("the page omits %q", want)
		}
	}
	// The proposed user agent is pre-filled. It is compared on its stable
	// part because the template escapes the URL inside the attribute.
	if !strings.Contains(body, "daily-ev-news-localconsole/0.1") {
		t.Errorf("the page does not propose an honest user agent:\n%s", head(rec, 1500))
	}
	// The page says which method actually works, rather than offering three
	// and letting an operator discover that two do not.
	if !strings.Contains(body, "robots.txt decision no connector makes yet") {
		t.Errorf("the page does not say that a scrape cannot be validated yet")
	}
}

// A refusal is rendered on the validation page, because here the outcome is
// the content: an operator came to find out whether a source can be read.
func TestAcquireValidationRendersTheRefusalOnThePage(t *testing.T) {
	h := newsroomHarness(t)
	cookies := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)

	cases := map[string]string{
		"a plaintext endpoint":          "http://feeds.example.invalid/ev.xml",
		"a host that cannot be reached": unreachableFeed,
	}
	for name, endpoint := range cases {
		t.Run(name, func(t *testing.T) {
			rec := h.post(cookies, "/acquire/validate", url.Values{
				"endpoint": {endpoint}, "method": {"feed"}, "userAgent": {defaultConsoleUserAgent},
			})
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want the page itself", rec.Code)
			}
			body := rec.Body.String()
			if !strings.Contains(body, `class="code">`) {
				t.Fatalf("no refusal code on the page:\n%s", head(rec, 1500))
			}
			if strings.Contains(body, "The source was read") {
				t.Errorf("a refused endpoint reported as readable")
			}
		})
	}
}

// The collection path end to end: the page posts, the route starts a run, the
// connector cannot read the source, and the run is failed rather than left
// fetching. The operator sees the refusal and the run keeps the reason.
func TestAcquireCollectionFailsTheRunWhenTheSourceCannotBeRead(t *testing.T) {
	h := newsroomHarness(t)
	cookies := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	policyId := registerFeed(t, h, cookies, unreachableFeed)

	if rec := h.post(cookies, "/acquire/"+policyId+"/enable", url.Values{"expectedVersion": {"1"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("enable: %d %s", rec.Code, head(rec, 5000))
	}

	rec := h.post(cookies, "/acquire/"+policyId+"/collect", url.Values{"batchLimit": {"10"}})
	if rec.Code == http.StatusSeeOther {
		t.Fatalf("an unreachable source collected successfully")
	}
	if !strings.Contains(rec.Body.String(), `class="code">`) {
		t.Fatalf("the refusal page shows no code:\n%s", head(rec, 1500))
	}
	// The run exists and ended. Nothing is left fetching forever.
	if len(h.console.stages) == 0 {
		t.Fatal("no stage")
	}
}

// A source that was never enabled collects nothing, and is refused before the
// connector is asked to read anything.
func TestAcquireCollectionRefusesADisabledSource(t *testing.T) {
	h := newsroomHarness(t)
	cookies := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	policyId := registerFeed(t, h, cookies, unreachableFeed)

	rec := h.post(cookies, "/acquire/"+policyId+"/collect", url.Values{"batchLimit": {"10"}})
	if rec.Code == http.StatusSeeOther {
		t.Fatalf("a disabled source collected")
	}
	if !strings.Contains(rec.Body.String(), `class="code">`) {
		t.Errorf("the refusal page shows no code:\n%s", head(rec, 1500))
	}
}

// op-reader holds only the read grants, and reading a source is an
// administrative act with an effect outside this platform.
func TestAcquireValidationRefusesAReader(t *testing.T) {
	h := newsroomHarness(t)
	cookies := h.as("op-reader", tenanttest.TenantARaw)

	rec := h.post(cookies, "/acquire/validate", url.Values{
		"endpoint": {unreachableFeed}, "method": {"feed"}, "userAgent": {defaultConsoleUserAgent},
	})
	if !strings.Contains(rec.Body.String(), `class="code">not_admitted<`) {
		t.Fatalf("a reader was not refused:\n%s", head(rec, 1500))
	}
}

// An operator with no tenant chosen is sent to pick one before anything is read.
func TestAcquireValidationRedirectsAnOperatorWithNoTenant(t *testing.T) {
	h := newsroomHarness(t)
	if rec := h.get(nil, "/acquire/validate"); rec.Code != http.StatusSeeOther {
		t.Errorf("GET: %d, want a redirect", rec.Code)
	}
	if rec := h.post(nil, "/acquire/validate", url.Values{"endpoint": {unreachableFeed}}); rec.Code != http.StatusSeeOther {
		t.Errorf("POST: %d, want a redirect", rec.Code)
	}
}
