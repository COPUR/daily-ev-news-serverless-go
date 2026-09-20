package main

import (
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func env(values map[string]string) func(string) string {
	return func(k string) string { return values[k] }
}

// TestTheConsoleRefusesToStartInADeployedRuntime is ADR-0033's enforcement:
// this is a harness, and a harness that could be deployed is a deployable
// with no BOM row.
func TestTheConsoleRefusesToStartInADeployedRuntime(t *testing.T) {
	for _, marker := range deployedRuntimeMarkers {
		t.Run(marker, func(t *testing.T) {
			_, err := loadConfig(env(map[string]string{marker: "set", "CONSOLE_TENANTS": tenanttest.TenantARaw}))
			if err != errDeployedRuntime {
				t.Fatalf("started with %s set: %v", marker, err)
			}
		})
	}
}

func TestLoadConfigNeedsATenantAndGeneratesAKeyItNeverWritesDown(t *testing.T) {
	if _, err := loadConfig(env(map[string]string{})); err == nil {
		t.Fatal("started with no tenant")
	}
	cfg, err := loadConfig(env(map[string]string{"CONSOLE_TENANTS": tenanttest.TenantARaw}))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.key) < inbound.LocalTokenMinKeyBytes {
		t.Fatalf("generated key is %d bytes", len(cfg.key))
	}
	if _, err := loadConfig(env(map[string]string{"CONSOLE_TENANTS": tenanttest.TenantARaw, "CONSOLE_LOCAL_KEY": "abcd"})); err == nil {
		t.Fatal("a short key was accepted")
	}
}

// TestTheReviewStageOffersExactlyTheTransitionTablesVerbs is the ev-ui-designer
// rule as a test: the verbs a page offers are the table's, and a hand-kept
// list cannot drift from it because there is no hand-kept list.
func TestTheReviewStageOffersExactlyTheTransitionTablesVerbs(t *testing.T) {
	for _, from := range domain.AllEditorialStates() {
		want := map[string]bool{}
		for _, to := range domain.AllEditorialStates() {
			if action, ok := domain.Transition(from, to); ok {
				want[string(action)] = true
			}
		}
		got := map[string]bool{}
		for _, v := range verbsFor(string(from)) {
			got[v.Action] = true
			if _, routed := verbRoutes[v.Action]; !routed {
				t.Errorf("%s: verb %q has no route", from, v.Action)
			}
		}
		if len(got) != len(want) {
			t.Errorf("%s: offered %v, table allows %v", from, got, want)
		}
		for action := range want {
			if !got[action] {
				t.Errorf("%s: table allows %q, page does not offer it", from, action)
			}
		}
	}
	if verbs := verbsFor(string(domain.StateArchived)); len(verbs) != 0 {
		t.Fatalf("ARCHIVED offers %v; it is terminal and gets no verbs at all", verbs)
	}
	if verbsFor("NOT_A_STATE") != nil {
		t.Fatal("an unknown state produced verbs")
	}
}

// admitA admits any verified principal to Tenant A with the editorial grants.
// It stands in for Tenant Management's in-process adapter in this test only.
type admitA struct {
	decision sk.AdmissionDecision
}

func (a admitA) Admit(_ *http.Request, p sk.Principal, _ string) (sk.AdmissionDecision, error) {
	d := a.decision
	d.Subject = p.Subject
	return d, nil
}

func harness(t *testing.T) (*Console, *operators, tenanttest.Pair) {
	t.Helper()
	pair := tenanttest.Paired(t)
	key := []byte("0123456789abcdef0123456789abcdef")
	decision := pair.A.Admission
	grants, err := sk.NewGrantSet(application.GrantEditorial, application.GrantRead)
	if err != nil {
		t.Fatal(err)
	}
	decision.TenantGrants = grants

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ops := newOperators(key, []string{pair.A.Principal.Subject}, []string{tenanttest.TenantARaw}, pair.Clock.Now)
	verifier, err := inbound.NewLocalTokenVerifier(key, pair.Clock, inbound.LocalTokenOptions{Placement: pair.A.Admission.Placement, Logger: log})
	if err != nil {
		t.Fatal(err)
	}
	review, err := newReviewStage(admitA{decision: decision}, pair.Clock, log, nil)
	if err != nil {
		t.Fatal(err)
	}
	console, err := New([]Stage{review}, ops, func(next http.Handler) http.Handler { return ops.asHeaderMiddleware(verifier.Middleware(next)) }, log, pair.Clock.Now)
	if err != nil {
		t.Fatal(err)
	}
	return console, ops, pair
}

func TestTheHomePageNamesItselfAHarnessAndNeedsAnOperator(t *testing.T) {
	console, _, _ := harness(t)
	rec := httptest.NewRecorder()
	console.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("home: %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"developer harness", "not the dashboard", "No operator selected", "<script"} {
		if (want == "<script") == strings.Contains(body, want) {
			t.Errorf("home page: %q presence is wrong", want)
		}
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("CSP = %q", csp)
	}
}

// TestAPageActsOnlyThroughTheRoute follows a draft from creation to submission
// through the pages, and checks at each step that what the page offers is what
// the route's state allows. Nothing here reaches the service: the page issues
// requests to /v1 and reads the wire, exactly as a browser would.
func TestAPageActsOnlyThroughTheRoute(t *testing.T) {
	console, ops, pair := harness(t)
	h := console.Handler()

	// Without an operator, a read is 401 through the page as a refusal.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/review", nil))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("no tenant chosen: %d, want a redirect to the operator page", rec.Code)
	}

	// Pick the operator: the console mints ADR-0029's credential.
	pick := httptest.NewRequest(http.MethodPost, "/console/operator", strings.NewReader(url.Values{
		"subject": {pair.A.Principal.Subject}, "tenant": {tenanttest.TenantARaw},
	}.Encode()))
	pick.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, pick)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("pick operator: %d %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	withCookies := func(r *http.Request) *http.Request {
		for _, c := range cookies {
			r.AddCookie(c)
		}
		return r
	}

	// The list is empty and says so.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, withCookies(httptest.NewRequest(http.MethodGet, "/review", nil)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "No articles in") {
		t.Fatalf("empty list: %d %s", rec.Code, rec.Body.String()[:min(400, rec.Body.Len())])
	}

	// Draft through the page.
	draft := withCookies(httptest.NewRequest(http.MethodPost, "/review/draft", strings.NewReader(url.Values{
		"articleId": {"art_2m9q4x7k3b8vn5htgpr61z"}, "headline": {"Freight corridor opens"},
		"body": {"The corridor opens in March."}, "locale": {"en"},
	}.Encode())))
	draft.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, draft)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("draft: %d %s", rec.Code, rec.Body.String())
	}
	location := rec.Header().Get("Location")
	if !strings.HasPrefix(location, "/review/art_") {
		t.Fatalf("draft redirected to %q", location)
	}

	// The detail page offers exactly DRAFT's verbs and a revise form.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, withCookies(httptest.NewRequest(http.MethodGet, location, nil)))
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("detail: %d %s", rec.Code, body)
	}
	for _, want := range []string{`/submit_for_review"`, `/archive"`, `/revise"`} {
		if !strings.Contains(body, want) {
			t.Errorf("DRAFT detail lacks %s", want)
		}
	}
	for _, absent := range []string{`/approve"`, `/publish"`, `/reject"`, `/withdraw_approval"`} {
		if strings.Contains(body, absent) {
			t.Errorf("DRAFT detail offers %s, which the table forbids", absent)
		}
	}

	// Submit through the page: the route is what decides.
	id := strings.TrimPrefix(strings.SplitN(location, "?", 2)[0], "/review/")
	submit := withCookies(httptest.NewRequest(http.MethodPost, "/review/"+id+"/submit_for_review", strings.NewReader(url.Values{
		"expectedVersion": {"1"},
	}.Encode())))
	submit.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, submit)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("submit: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, withCookies(httptest.NewRequest(http.MethodGet, "/review/"+id, nil)))
	body = rec.Body.String()
	if !strings.Contains(body, "UNDER_REVIEW") || !strings.Contains(body, `/approve"`) || !strings.Contains(body, `/reject"`) {
		t.Fatalf("after submit the page does not offer UNDER_REVIEW's verbs: %s", body[:min(600, len(body))])
	}
	if strings.Contains(body, `/submit_for_review"`) || strings.Contains(body, `name="headline"`) {
		t.Fatal("UNDER_REVIEW still offers submission or revision")
	}
	if !strings.Contains(body, "read-only") {
		t.Fatal("the page does not say why the text is read-only")
	}

	// A stale page, twice. First: the page still names version 1, but the
	// submit moved the article to version 2, so the route refuses the version
	// before it looks at the transition. Second: the current version with a
	// verb UNDER_REVIEW forbids, which is the transition refusal itself. Each
	// refusal page keys its copy on the code, not the message.
	post := func(path string, values url.Values) *httptest.ResponseRecorder {
		req := withCookies(httptest.NewRequest(http.MethodPost, path, strings.NewReader(values.Encode())))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	for _, stale := range []struct {
		name, version, code string
	}{
		{"stale version", "1", "version_conflict"},
		{"illegal verb at the current version", "2", "illegal_transition"},
	} {
		rec := post("/review/"+id+"/submit_for_review", url.Values{"expectedVersion": {stale.version}})
		body := rec.Body.String()
		if rec.Code != http.StatusConflict || !strings.Contains(body, `class="code">`+stale.code+"<") {
			t.Fatalf("%s: %d %s", stale.name, rec.Code, body[:min(600, len(body))])
		}
		// The page is HTML, so the copy appears escaped: an apostrophe in
		// the operator's words is &#39; on the wire.
		if !strings.Contains(body, html.EscapeString(refusalCopy[stale.code])) {
			t.Fatalf("%s: the refusal page did not use the code's copy", stale.name)
		}
	}
	_ = ops
	_ = time.Second
}
