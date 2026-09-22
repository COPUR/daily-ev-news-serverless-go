package main

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/inbound"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// stageHarness builds the console over Tenant Management's real use case and
// seeded store, with whichever stages the test under construction needs. It
// is what every stage's test builds on, so that no stage test stands in for
// admission: a refusal seen through a page is the use case's.
//
// Tenant A and Tenant B are both seeded, for the paired fixtures' subjects
// and for "op-reader", whose membership carries only the read grants.
type stageHarness struct {
	t       *testing.T
	console *Console
	pair    tenanttest.Pair
	adm     *admissions
	clock   *sk.FixedClock
	log     *slog.Logger
}

func newStageHarness(t *testing.T, build func(adm *admissions, clock sk.Clock, log *slog.Logger) []Stage) *stageHarness {
	t.Helper()
	return newStageHarnessAt(t, 0, build)
}

// newStageHarnessAt builds the harness on a clock offset from the fixtures'
// instant by skew. A skew with a sub-second part is how a test proves that a
// time the page renders and posts back survives the round trip at the full
// precision the routes stamp with; the fixtures' own instant is whole seconds.
func newStageHarnessAt(t *testing.T, skew time.Duration, build func(adm *admissions, clock sk.Clock, log *slog.Logger) []Stage) *stageHarness {
	t.Helper()
	pair := tenanttest.Paired(t)
	if skew != 0 {
		pair.Clock = sk.NewFixedClock(pair.Now.Add(skew))
	}
	key := []byte("0123456789abcdef0123456789abcdef")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	subjects := []string{pair.A.Principal.Subject, pair.B.Principal.Subject, "op-reader"}
	tenants := []string{tenanttest.TenantARaw, tenanttest.TenantBRaw}

	adm, err := newAdmissions(tenants, subjects, tenanttest.CellPrimary, stageContexts, pair.Clock, sk.NewCountingIdGenerator("req_0000000000000001"))
	if err != nil {
		t.Fatal(err)
	}
	ops := newOperators(key, subjects, tenants, pair.Clock.Now)
	verifier, err := inbound.NewLocalTokenVerifier(key, pair.Clock, inbound.LocalTokenOptions{Placement: tenanttest.CellPrimary, Logger: log})
	if err != nil {
		t.Fatal(err)
	}
	stages := build(adm, pair.Clock, log)
	console, err := New(stages, ops, func(next http.Handler) http.Handler { return ops.asHeaderMiddleware(verifier.Middleware(next)) }, log, pair.Clock.Now)
	if err != nil {
		t.Fatal(err)
	}
	return &stageHarness{t: t, console: console, pair: pair, adm: adm, clock: pair.Clock, log: log}
}

// as picks a subject and a tenant through the operator page and returns the
// cookies to carry.
func (h *stageHarness) as(subject, tenant string) []*http.Cookie {
	h.t.Helper()
	pick := httptest.NewRequest(http.MethodPost, "/console/operator", strings.NewReader(url.Values{
		"subject": {subject}, "tenant": {tenant},
	}.Encode()))
	pick.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.console.Handler().ServeHTTP(rec, pick)
	if rec.Code != http.StatusSeeOther {
		h.t.Fatalf("pick operator %s in %s: %d %s", subject, tenant, rec.Code, rec.Body.String())
	}
	return rec.Result().Cookies()
}

// get renders a page as the operator the cookies name.
func (h *stageHarness) get(cookies []*http.Cookie, path string) *httptest.ResponseRecorder {
	h.t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.console.Handler().ServeHTTP(rec, req)
	return rec
}

// post submits a page form as the operator the cookies name.
func (h *stageHarness) post(cookies []*http.Cookie, path string, values url.Values) *httptest.ResponseRecorder {
	h.t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.console.Handler().ServeHTTP(rec, req)
	return rec
}

// head is the first n bytes of a body, for a failure message.
func head(rec *httptest.ResponseRecorder, n int) string {
	body := rec.Body.String()
	return body[:min(n, len(body))]
}
