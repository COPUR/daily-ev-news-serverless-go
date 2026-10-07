package editorial_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/cursor"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

const coverRaw = "mca_7k3b8vn5htgpr61z2m9q4x"

// stubPrincipals stands in for the token verifier. It returns whatever the test
// configured, including an unverified principal, so the handler's own checks are
// what is under test.
type stubPrincipals struct {
	principal sk.Principal
	err       error
}

func (s *stubPrincipals) Principal(*http.Request) (sk.Principal, error) {
	return s.principal, s.err
}

// stubAdmission stands in for Tenant Management. It answers per subject, not per
// path: the path is a question, the decision is the answer.
type stubAdmission struct {
	bySubject map[string]sk.AdmissionDecision
	err       error
	asked     []string
}

func (s *stubAdmission) Admit(_ *http.Request, p sk.Principal, requestedTenant string) (sk.AdmissionDecision, error) {
	s.asked = append(s.asked, requestedTenant)
	if s.err != nil {
		return sk.AdmissionDecision{}, s.err
	}
	decision, ok := s.bySubject[p.Subject]
	if !ok {
		return sk.AdmissionDecision{}, errors.New("no admission for this subject")
	}
	return decision, nil
}

type rig struct {
	t          *testing.T
	server     *httptest.Server
	principals *stubPrincipals
	admission  *stubAdmission
	clock      *sk.FixedClock
	pair       tenanttest.Pair
	repo       *outbound.MemoryArticleRepository
	svc        *application.Service
}

// cursorKey is a fixed page-cursor key. Its material is derived from a label
// at run time, so no key material is written in a source file.
func cursorKey(t testing.TB, id, label string) cursor.Key {
	t.Helper()
	sum := sha256.Sum256([]byte("editorial cursor fixture " + label))
	key, err := cursor.NewKey(id, sum[:])
	if err != nil {
		t.Fatalf("cursor key: %v", err)
	}
	return key
}

// cursorKeys is a ring of fixed keys: the first signs, the rest still verify.
func cursorKeys(t testing.TB, signing cursor.Key, previous ...cursor.Key) cursor.KeyRing {
	t.Helper()
	ring, err := cursor.NewStaticKeyRing(signing, previous...)
	if err != nil {
		t.Fatalf("cursor key ring: %v", err)
	}
	return ring
}

// newArticleRepo is Content's article store in the fixtures' primary cell,
// as a composition root names it.
func newArticleRepo(t *testing.T) *outbound.MemoryArticleRepository {
	t.Helper()
	cell, err := keygrammar.ParseCellId(tenanttest.CellPrimary)
	if err != nil {
		t.Fatalf("ParseCellId: %v", err)
	}
	repo, err := outbound.NewMemoryArticleRepository(cell)
	if err != nil {
		t.Fatalf("NewMemoryArticleRepository: %v", err)
	}
	return repo
}

func newRig(t *testing.T) *rig {
	t.Helper()
	return newRigLogging(t, io.Discard)
}

// newRigLogging is newRig with the handler's JSON log written to logs.
func newRigLogging(t *testing.T, logs io.Writer) *rig {
	t.Helper()
	p := tenanttest.Paired(t)

	repo, gw := newArticleRepo(t), outbound.NewStaticMediaGateway()
	cover, err := domain.ParseMediaCorrelationId(coverRaw)
	if err != nil {
		t.Fatalf("cover: %v", err)
	}
	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		if err := gw.Validate(who.Scope, cover); err != nil {
			t.Fatalf("Validate: %v", err)
		}
	}

	clock := sk.NewFixedClock(p.Now)
	svc, err := application.NewService(repo, gw, clock, sk.NewCountingIdGenerator("2m9q4x7k3b8vn5htgpr61z"))
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	principals := &stubPrincipals{principal: p.A.Principal}
	admission := &stubAdmission{bySubject: map[string]sk.AdmissionDecision{
		p.A.Principal.Subject: p.A.Admission,
		p.B.Principal.Subject: p.B.Admission,
	}}

	handler, err := inbound.NewHandler(svc, principals, admission, clock, inbound.Options{
		MaxStaleness: tenanttest.AdmissionStaleness,
		MaxBodyBytes: 4 << 10,
		Logger:       slog.New(slog.NewJSONHandler(logs, nil)),
		CursorKeys:   cursorKeys(t, cursorKey(t, "k1", "one")),
	})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}

	server := httptest.NewServer(handler.Routes())
	t.Cleanup(server.Close)
	return &rig{t: t, server: server, principals: principals, admission: admission, clock: clock, pair: p, repo: repo, svc: svc}
}

// withCursorKeys serves the same service and admission behind a second
// handler with another cursor key ring, as a redeployment after a key
// rotation would, and returns that server's base URL.
func (r *rig) withCursorKeys(ring cursor.KeyRing) string {
	r.t.Helper()
	handler, err := inbound.NewHandler(r.svc, r.principals, r.admission, r.clock, inbound.Options{
		MaxStaleness: tenanttest.AdmissionStaleness,
		MaxBodyBytes: 4 << 10,
		Logger:       slog.New(slog.NewJSONHandler(io.Discard, nil)),
		CursorKeys:   ring,
	})
	if err != nil {
		r.t.Fatalf("NewHandler: %v", err)
	}
	server := httptest.NewServer(handler.Routes())
	r.t.Cleanup(server.Close)
	return server.URL
}

func (r *rig) do(method, path string, body any, headers ...[2]string) (*http.Response, []byte) {
	r.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			r.t.Fatalf("marshal: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, r.server.URL+path, reader)
	if err != nil {
		r.t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	for _, h := range headers {
		req.Header.Set(h[0], h[1])
	}
	resp, err := r.server.Client().Do(req)
	if err != nil {
		r.t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		r.t.Fatalf("read body: %v", err)
	}
	return resp, raw
}

func (r *rig) articlesPath(tenant string) string { return "/v1/tenants/" + tenant + "/articles" }

func (r *rig) draft(tenant string) map[string]any {
	r.t.Helper()
	resp, raw := r.do(http.MethodPost, r.articlesPath(tenant), map[string]any{
		"articleId": "", "headline": "Charging corridor opens",
		"body": "The corridor spans four provinces.", "locale": "en",
	})
	if resp.StatusCode != http.StatusCreated {
		r.t.Fatalf("draft: status %d body %s", resp.StatusCode, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		r.t.Fatalf("unmarshal: %v", err)
	}
	return out
}

// --- transport behaviour --------------------------------------------------------

func TestDraftReturns201AndTheArticleResult(t *testing.T) {
	r := newRig(t)
	out := r.draft(tenanttest.TenantARaw)

	if out["state"] != "DRAFT" || out["version"].(float64) != 1 {
		t.Fatalf("result = %v", out)
	}
	if !strings.HasPrefix(out["articleId"].(string), "art_") {
		t.Errorf("articleId = %v", out["articleId"])
	}
	// The path tenant reached admission as the question that was asked.
	if len(r.admission.asked) != 1 || r.admission.asked[0] != tenanttest.TenantARaw {
		t.Errorf("admission was asked about %v", r.admission.asked)
	}
}

func TestPublishAnswers202AfterTheAtomicCommit(t *testing.T) {
	r := newRig(t)
	out := r.draft(tenanttest.TenantARaw)
	id := out["articleId"].(string)
	base := r.articlesPath(tenanttest.TenantARaw) + "/" + id

	resp, raw := r.do(http.MethodPost, base+"/submit-for-review", map[string]any{"expectedVersion": 1})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("submit: %d %s", resp.StatusCode, raw)
	}
	var submitted map[string]any
	mustJSON(t, raw, &submitted)

	resp, raw = r.do(http.MethodPost, base+"/approval", map[string]any{
		"expectedVersion": submitted["version"], "revision": submitted["currentRevision"],
		"contentHash": submitted["contentHash"], "coverAsset": coverRaw})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("approve: %d %s", resp.StatusCode, raw)
	}
	var approved map[string]any
	mustJSON(t, raw, &approved)

	r.clock.Advance(time.Minute)
	resp, raw = r.do(http.MethodPost, base+"/publication", map[string]any{
		"expectedVersion": approved["version"], "publishAt": r.clock.Now().Format(time.RFC3339)})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("publish: %d %s", resp.StatusCode, raw)
	}
}

func TestContractsAreClosedAndBodiesAreBounded(t *testing.T) {
	r := newRig(t)
	path := r.articlesPath(tenanttest.TenantARaw)

	resp, raw := r.do(http.MethodPost, path, map[string]any{
		"headline": "h", "body": "b", "locale": "en", "tenantId": tenanttest.TenantBRaw})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("an unknown field was accepted: %d %s", resp.StatusCode, raw)
	}
	if code := problemCode(t, raw); code != "invalid_request_body" {
		t.Errorf("code = %q", code)
	}

	resp, _ = r.do(http.MethodPost, path, map[string]any{
		"headline": "h", "body": strings.Repeat("a", 8<<10), "locale": "en"})
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized body: status %d, want 413", resp.StatusCode)
	}
}

func TestErrorsMapToStableCodes(t *testing.T) {
	r := newRig(t)
	out := r.draft(tenanttest.TenantARaw)
	id := out["articleId"].(string)
	base := r.articlesPath(tenanttest.TenantARaw) + "/" + id

	cases := []struct {
		name       string
		method     string
		path       string
		body       any
		wantStatus int
		wantCode   string
	}{
		{"unknown article", http.MethodGet, r.articlesPath(tenanttest.TenantARaw) + "/art_9m9q4x7k3b8vn5htgpr61z", nil, http.StatusNotFound, "article_not_found"},
		{"version conflict", http.MethodPost, base + "/submit-for-review", map[string]any{"expectedVersion": 99}, http.StatusConflict, "version_conflict"},
		{"illegal transition", http.MethodPost, base + "/publication", map[string]any{"expectedVersion": 1, "publishAt": r.clock.Now().Format(time.RFC3339)}, http.StatusConflict, "illegal_transition"},
		{"invalid command", http.MethodPost, r.articlesPath(tenanttest.TenantARaw), map[string]any{"articleId": "", "headline": "", "body": "b", "locale": "en"}, http.StatusBadRequest, "invalid_request"},
		{"unknown state", http.MethodGet, r.articlesPath(tenanttest.TenantARaw) + "?state=LIVE", nil, http.StatusBadRequest, "invalid_request"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, raw := r.do(tc.method, tc.path, tc.body)
			if resp.StatusCode != tc.wantStatus {
				t.Fatalf("status %d, want %d (%s)", resp.StatusCode, tc.wantStatus, raw)
			}
			if code := problemCode(t, raw); code != tc.wantCode {
				t.Errorf("code = %q, want %q", code, tc.wantCode)
			}
		})
	}
}

// A refusal says what happened, never why, and never repeats the input.
func TestRefusalsCarryNoInternalDetail(t *testing.T) {
	r := newRig(t)
	secret := "art_deadbeefcafe8vn5htgpr61z"
	resp, raw := r.do(http.MethodGet, r.articlesPath(tenanttest.TenantARaw)+"/"+secret, nil)

	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status %d", resp.StatusCode)
	}
	body := string(raw)
	for _, leak := range []string{"deadbeef", "TENANT#", "pk", "sk", "editorial_"} {
		if strings.Contains(body, leak) {
			t.Errorf("refusal leaks %q: %s", leak, body)
		}
	}
}

func TestListReturnsOnlyThisTenantsSummaries(t *testing.T) {
	r := newRig(t)
	r.draft(tenanttest.TenantARaw)

	resp, raw := r.do(http.MethodGet, r.articlesPath(tenanttest.TenantARaw)+"?state=DRAFT&limit=10", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	var page struct {
		Items []struct {
			ArticleId string `json:"articleId"`
			Headline  string `json:"headline"`
		} `json:"items"`
	}
	mustJSON(t, raw, &page)
	if len(page.Items) != 1 || page.Items[0].Headline != "Charging corridor opens" {
		t.Fatalf("page = %+v", page)
	}
	// The listing carries no body: a list is not a way to read every article.
	if strings.Contains(string(raw), "four provinces") {
		t.Error("the listing returned article bodies")
	}
}

func TestNewHandlerRefusesAnIncompleteWiring(t *testing.T) {
	p := tenanttest.Paired(t)
	repo, gw := newArticleRepo(t), outbound.NewStaticMediaGateway()
	svc, err := application.NewService(repo, gw, sk.NewFixedClock(p.Now), sk.NewCountingIdGenerator("2m9q4x7k3b8vn5htgpr61z"))
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	principals, admission, clock := &stubPrincipals{}, &stubAdmission{}, sk.NewFixedClock(p.Now)
	keys := cursorKeys(t, cursorKey(t, "k1", "one"))
	good := inbound.Options{MaxStaleness: time.Minute, CursorKeys: keys}

	cases := map[string]func() (*inbound.Handler, error){
		"no service":    func() (*inbound.Handler, error) { return inbound.NewHandler(nil, principals, admission, clock, good) },
		"no principals": func() (*inbound.Handler, error) { return inbound.NewHandler(svc, nil, admission, clock, good) },
		"no admission":  func() (*inbound.Handler, error) { return inbound.NewHandler(svc, principals, nil, clock, good) },
		"no clock":      func() (*inbound.Handler, error) { return inbound.NewHandler(svc, principals, admission, nil, good) },
		"unbounded staleness": func() (*inbound.Handler, error) {
			return inbound.NewHandler(svc, principals, admission, clock, inbound.Options{CursorKeys: keys})
		},
		"no cursor key ring": func() (*inbound.Handler, error) {
			return inbound.NewHandler(svc, principals, admission, clock, inbound.Options{MaxStaleness: time.Minute})
		},
		"a cursor key ring with no signing key": func() (*inbound.Handler, error) {
			var empty *cursor.StaticKeyRing
			return inbound.NewHandler(svc, principals, admission, clock, inbound.Options{MaxStaleness: time.Minute, CursorKeys: empty})
		},
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := build(); err == nil {
				t.Error("an incomplete wiring was accepted")
			}
		})
	}
	if _, err := inbound.NewHandler(svc, principals, admission, clock, good); err != nil {
		t.Fatalf("the complete wiring was refused: %v", err)
	}
}

func mustJSON(t *testing.T, raw []byte, into any) {
	t.Helper()
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatalf("unmarshal %s: %v", raw, err)
	}
}

func problemCode(t *testing.T, raw []byte) string {
	t.Helper()
	var p struct {
		Code string `json:"code"`
	}
	mustJSON(t, raw, &p)
	return p.Code
}
