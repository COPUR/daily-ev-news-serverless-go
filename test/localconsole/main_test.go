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

// harness builds the console the way run does, over Tenant Management's real
// use case and in-memory store, seeded with the paired fixtures' Tenant A and
// its subject. Nothing stands in for admission: every page's refusal below is
// the use case's.
func harness(t *testing.T) (*Console, *operators, tenanttest.Pair) {
	t.Helper()
	pair := tenanttest.Paired(t)
	key := []byte("0123456789abcdef0123456789abcdef")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	subjects := []string{pair.A.Principal.Subject, "op-reader"}

	adm, err := newAdmissions([]string{tenanttest.TenantARaw}, subjects, tenanttest.CellPrimary, stageContexts, pair.Clock, sk.NewCountingIdGenerator("req_0000000000000001"))
	if err != nil {
		t.Fatal(err)
	}
	ops := newOperators(key, subjects, []string{tenanttest.TenantARaw, tenanttest.TenantBRaw}, pair.Clock.Now)
	verifier, err := inbound.NewLocalTokenVerifier(key, pair.Clock, inbound.LocalTokenOptions{Placement: tenanttest.CellPrimary, Logger: log})
	if err != nil {
		t.Fatal(err)
	}
	session, err := newSessionStage(adm, pair.Clock, log)
	if err != nil {
		t.Fatal(err)
	}
	contentAdmission, err := adm.For("content")
	if err != nil {
		t.Fatal(err)
	}
	review, err := newReviewStage(contentAdmission, pair.Clock, log, nil, "cell-local", testCursorKeys(t))
	if err != nil {
		t.Fatal(err)
	}
	console, err := New([]Stage{session, review}, ops, func(next http.Handler) http.Handler { return ops.asHeaderMiddleware(verifier.Middleware(next)) }, log, pair.Clock.Now)
	if err != nil {
		t.Fatal(err)
	}
	return console, ops, pair
}

// pickOperator selects a subject and a tenant through the operator page and
// returns a function that carries the resulting cookies on a request.
func pickOperator(t *testing.T, h http.Handler, subject, tenant string) func(*http.Request) *http.Request {
	t.Helper()
	pick := httptest.NewRequest(http.MethodPost, "/console/operator", strings.NewReader(url.Values{
		"subject": {subject}, "tenant": {tenant},
	}.Encode()))
	pick.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, pick)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("pick operator: %d %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	return func(r *http.Request) *http.Request {
		for _, c := range cookies {
			r.AddCookie(c)
		}
		return r
	}
}

// TestTheSessionStageShowsTenantManagementsAnswer drives the tenant switcher:
// the page asks the real selection route and shows exactly what came back.
// An admitted selection lists the membership's grants; a context the tenant
// holds no authority binding for, a tenant the store never seeded, and a
// reader's narrower membership each show what Tenant Management said.
func TestTheSessionStageShowsTenantManagementsAnswer(t *testing.T) {
	console, _, pair := harness(t)
	h := console.Handler()

	get := func(with func(*http.Request) *http.Request, path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, with(httptest.NewRequest(http.MethodGet, path, nil)))
		return rec
	}

	asA := pickOperator(t, h, pair.A.Principal.Subject, tenanttest.TenantARaw)
	rec := get(asA, "/session")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "Admitted to") || !strings.Contains(body, "<code>editorial:review</code>") {
		t.Fatalf("admitted selection: %d %s", rec.Code, body[:min(800, len(body))])
	}
	if !strings.Contains(body, `<span class="state">active</span>`) {
		t.Error("the page does not show the lifecycle the decision carries")
	}

	rec = get(asA, "/session?context=not-a-context")
	body = rec.Body.String()
	if !strings.Contains(body, `class="code">not_admitted<`) || strings.Contains(body, "Admitted to") {
		t.Fatalf("a context with no binding must be refused: %s", body[:min(800, len(body))])
	}

	asAInB := pickOperator(t, h, pair.A.Principal.Subject, tenanttest.TenantBRaw)
	if body := get(asAInB, "/session").Body.String(); !strings.Contains(body, `class="code">not_admitted<`) {
		t.Fatalf("a tenant the store never seeded must be refused: %s", body[:min(800, len(body))])
	}

	asReader := pickOperator(t, h, "op-reader", tenanttest.TenantARaw)
	body = get(asReader, "/session").Body.String()
	if !strings.Contains(body, "<code>news:read</code>") || strings.Contains(body, "<code>editorial:review</code>") {
		t.Fatalf("the reader's membership is the narrower one: %s", body[:min(800, len(body))])
	}

	// Without an operator the page cannot ask, so it sends the operator to
	// the switcher rather than asking with nobody's credential.
	if rec := get(func(r *http.Request) *http.Request { return r }, "/session"); rec.Code != http.StatusSeeOther {
		t.Fatalf("no operator: %d", rec.Code)
	}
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
	withCookies := pickOperator(t, h, pair.A.Principal.Subject, tenanttest.TenantARaw)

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
