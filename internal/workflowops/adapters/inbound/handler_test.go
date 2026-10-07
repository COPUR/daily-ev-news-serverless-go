package inbound_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/cursor"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

// The HTTP adapter over the real use cases, against an in-test store that
// implements the application's port. The store lives here rather than being
// the outbound adapter because an inbound adapter's tests may not import its
// sibling: the layer table forbids it for shipped code and the analyzer reads
// test files under the same rule.

// Fixture identifiers. Every one matches the opaque grammar. namedRun and the
// shared idempotency key are used by both tenants on purpose: if the store can
// tell the two apart it is because it carried the scope.
const (
	namedRun   = "run_7h3k9m2q4x8vn5btgpr61z"
	unknownRun = "run_9c4d6f8g2h3j5k7m1n2p4q"
	nightlyKey = "nightly-2026-09-20"
)

// --- transport stubs -------------------------------------------------------------

// stubPrincipals stands in for the token verifier. It returns whatever the test
// configured, including an unverified principal, so the handler's own checks are
// what is under test.
type stubPrincipals struct {
	mu        sync.Mutex
	principal sk.Principal
	err       error
}

func (s *stubPrincipals) Principal(*http.Request) (sk.Principal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.principal, s.err
}

func (s *stubPrincipals) set(p sk.Principal, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.principal, s.err = p, err
}

// stubAdmission stands in for Tenant Management. It answers per subject, not per
// path: the path is a question, the decision is the answer.
type stubAdmission struct {
	mu        sync.Mutex
	bySubject map[string]sk.AdmissionDecision
	err       error
	asked     []string
}

func (s *stubAdmission) Admit(_ *http.Request, p sk.Principal, requestedTenant string) (sk.AdmissionDecision, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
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

func (s *stubAdmission) set(bySubject map[string]sk.AdmissionDecision, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bySubject, s.err = bySubject, err
}

func (s *stubAdmission) questions() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string{}, s.asked...)
}

// lockedBuffer collects the handler's log lines from the server goroutine so a
// test can read them without a race.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// --- in-test store ----------------------------------------------------------------

// memStore keeps runs per scope. Its refusals mirror the outbound adapter's: a
// missing row is not found, a second create on an id or a key is already-exists,
// and a stale save is a version conflict. Its cursor is the adapter's sort key,
// so the transport is proven to pass it back verbatim rather than to understand
// it.
type memStore struct {
	mu       sync.Mutex
	runs     map[string]*domain.PipelineRun
	keys     map[string]keyClaim
	seenPage application.PageRequest
	failures storeFailures
}

// keyClaim is what the in-test store remembers about an idempotency key: the
// run it started and the fingerprint of the request that started it.
type keyClaim struct {
	runId       string
	fingerprint domain.RequestFingerprint
}

// storeFailures are the port failures a test can inject, one per method.
type storeFailures struct {
	load, loadByKey, create, save, list error
}

func newMemStore() *memStore {
	return &memStore{runs: map[string]*domain.PipelineRun{}, keys: map[string]keyClaim{}}
}

func scopedKey(scope sk.DataScope, id string) string { return scope.String() + "|" + id }

func notFound() error {
	return &application.Error{Code: application.CodeNotFound, Detail: "no pipeline run with that id in this scope"}
}

func alreadyExists() error {
	return &application.Error{Code: application.CodeAlreadyExists, Detail: "a run with that id or key already exists in this scope"}
}

func conflict() error {
	return &application.Error{Code: application.CodeVersionConflict, Detail: "the stored run moved on since it was read"}
}

// clone rebuilds a run through the domain's own constructor so the stored copy
// and the copy a use case mutates share nothing, not even the attempts map.
func clone(run *domain.PipelineRun) (*domain.PipelineRun, error) {
	return domain.RehydrateRun(run.Scope(), run.Id(), run.Key(), run.State(), run.Stage(), run.AttemptsByStage(),
		run.Reason(), run.EndedBy(), run.Version(), run.StartedAt(), run.UpdatedAt())
}

func (s *memStore) Load(_ context.Context, scope sk.DataScope, id domain.RunId) (*domain.PipelineRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failures.load != nil {
		return nil, s.failures.load
	}
	run, ok := s.runs[scopedKey(scope, id.String())]
	if !ok {
		return nil, notFound()
	}
	return clone(run)
}

func (s *memStore) LoadByKey(_ context.Context, scope sk.DataScope, key domain.IdempotencyKey) (application.KeyClaim, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failures.loadByKey != nil {
		return application.KeyClaim{}, s.failures.loadByKey
	}
	claim, ok := s.keys[scopedKey(scope, key.String())]
	if !ok {
		return application.KeyClaim{}, notFound()
	}
	run, ok := s.runs[scopedKey(scope, claim.runId)]
	if !ok {
		return application.KeyClaim{}, notFound()
	}
	cp, err := clone(run)
	if err != nil {
		return application.KeyClaim{}, err
	}
	return application.KeyClaim{Run: cp, Fingerprint: claim.fingerprint}, nil
}

func (s *memStore) Create(_ context.Context, scope sk.DataScope, _ sk.Epochs, run *domain.PipelineRun, fingerprint domain.RequestFingerprint, _ []domain.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failures.create != nil {
		return s.failures.create
	}
	runKey, keyKey := scopedKey(scope, run.Id().String()), scopedKey(scope, run.Key().String())
	if _, exists := s.runs[runKey]; exists {
		return alreadyExists()
	}
	if _, exists := s.keys[keyKey]; exists {
		return alreadyExists()
	}
	cp, err := clone(run)
	if err != nil {
		return err
	}
	s.runs[runKey] = cp
	s.keys[keyKey] = keyClaim{runId: run.Id().String(), fingerprint: fingerprint}
	return nil
}

func (s *memStore) Save(_ context.Context, scope sk.DataScope, _ sk.Epochs, run *domain.PipelineRun, expected uint64, _ []domain.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failures.save != nil {
		return s.failures.save
	}
	runKey := scopedKey(scope, run.Id().String())
	existing, ok := s.runs[runKey]
	if !ok {
		return notFound()
	}
	if existing.Version() != expected {
		return conflict()
	}
	cp, err := clone(run)
	if err != nil {
		return err
	}
	s.runs[runKey] = cp
	return nil
}

func (s *memStore) List(_ context.Context, scope sk.DataScope, page application.PageRequest) (application.RunPage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seenPage = page
	if s.failures.list != nil {
		return application.RunPage{}, s.failures.list
	}
	prefix := scope.String() + "|"
	var all []*domain.PipelineRun
	for key, run := range s.runs {
		if strings.HasPrefix(key, prefix) {
			all = append(all, run)
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Id().String() < all[j].Id().String() })
	out := application.RunPage{}
	for _, run := range all {
		if "RUN#"+run.Id().String() <= page.Cursor {
			continue
		}
		if len(out.Items) == page.Limit {
			out.NextCursor = "RUN#" + out.Items[len(out.Items)-1].RunId
			break
		}
		out.Items = append(out.Items, application.RunSummary{
			RunId: run.Id().String(), IdempotencyKey: run.Key().String(),
			State: run.State().String(), Stage: run.Stage().String(),
			Attempts: run.Attempts(run.Stage()), NeedsAPerson: run.State() == domain.StateAwaitingReview,
			Version: run.Version(),
		})
	}
	return out, nil
}

func (s *memStore) runsIn(scope sk.DataScope) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for key := range s.runs {
		if strings.HasPrefix(key, scope.String()+"|") {
			n++
		}
	}
	return n
}

func (s *memStore) lastPage() application.PageRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seenPage
}

func (s *memStore) fail(f storeFailures) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failures = f
}

// seed places a run in storage as though an earlier act had left it there, so a
// state the commands alone cannot reach over HTTP can still be tested.
func (s *memStore) seed(t *testing.T, run *domain.PipelineRun) {
	t.Helper()
	cp, err := clone(run)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.runs[scopedKey(run.Scope(), run.Id().String())] = cp
	s.keys[scopedKey(run.Scope(), run.Key().String())] = keyClaim{runId: run.Id().String(), fingerprint: domain.StartRunFingerprint(domain.RunId{})}
}

// storedRun builds a run in a given state through the domain's rehydration
// path, which re-checks what the constructor guaranteed. Its version is 3.
func storedRun(t *testing.T, scope sk.DataScope, id string, state domain.RunState, stage domain.Stage, attempts uint32, reason string, at time.Time) *domain.PipelineRun {
	t.Helper()
	runId, err := domain.ParseRunId(id)
	if err != nil {
		t.Fatalf("run id: %v", err)
	}
	key, err := domain.ParseIdempotencyKey(nightlyKey)
	if err != nil {
		t.Fatalf("key: %v", err)
	}
	counts := map[domain.Stage]uint32{}
	if attempts > 0 {
		counts[stage] = attempts
	}
	run, err := domain.RehydrateRun(scope, runId, key, state, stage, counts, reason, "", 3, at, at)
	if err != nil {
		t.Fatalf("rehydrate: %v", err)
	}
	return run
}

// --- rig --------------------------------------------------------------------------

type rig struct {
	t          *testing.T
	server     *httptest.Server
	principals *stubPrincipals
	admission  *stubAdmission
	clock      *sk.FixedClock
	pair       tenanttest.Pair
	store      *memStore
	svc        *application.Service
	logs       *lockedBuffer
}

// cursorKey is a fixed page-cursor key. Its material is derived from a label
// at run time, so no key material is written in a source file.
func cursorKey(t testing.TB, id, label string) cursor.Key {
	t.Helper()
	sum := sha256.Sum256([]byte("workflowops cursor fixture " + label))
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

func newRig(t *testing.T) *rig {
	t.Helper()
	p := tenanttest.Paired(t)
	store := newMemStore()
	clock := sk.NewFixedClock(p.Now)
	svc, err := application.NewService(store, clock, sk.NewCountingIdGenerator("2m9q4x7k3b8vn5htgpr61z"))
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	principals := &stubPrincipals{principal: p.A.Principal}
	admission := &stubAdmission{bySubject: map[string]sk.AdmissionDecision{
		p.A.Principal.Subject: p.A.Admission,
		p.B.Principal.Subject: p.B.Admission,
	}}
	logs := &lockedBuffer{}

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
	return &rig{t: t, server: server, principals: principals, admission: admission, clock: clock, pair: p, store: store, svc: svc, logs: logs}
}

func (r *rig) do(method, path string, body any, headers ...[2]string) (*http.Response, []byte) {
	r.t.Helper()
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			r.t.Fatalf("marshal: %v", err)
		}
	}
	return r.doRaw(method, path, raw, headers...)
}

func (r *rig) doRaw(method, path string, raw []byte, headers ...[2]string) (*http.Response, []byte) {
	r.t.Helper()
	var reader io.Reader
	if raw != nil {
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
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		r.t.Fatalf("read body: %v", err)
	}
	return resp, out
}

func runsPath(tenant string) string       { return "/v1/tenants/" + tenant + "/runs" }
func runPath(tenant, run string) string   { return runsPath(tenant) + "/" + run }
func version(v uint64) map[string]any     { return map[string]any{"expectedVersion": v} }
func startBody(key string) map[string]any { return map[string]any{"idempotencyKey": key} }

func reasoned(v uint64, reason string) map[string]any {
	return map[string]any{"expectedVersion": v, "reason": reason}
}

// runBody is the wire shape of a run as a client reads it.
type runBody struct {
	RunId          string `json:"runId"`
	IdempotencyKey string `json:"idempotencyKey"`
	State          string `json:"state"`
	Stage          string `json:"stage"`
	Attempts       uint32 `json:"attempts"`
	NeedsAPerson   bool   `json:"needsAPerson"`
	Version        uint64 `json:"version"`
	Reason         string `json:"reason"`
	EndedBy        string `json:"endedBy"`
	Reused         bool   `json:"reused"`
}

// runPage is the wire shape of a listing. It is decoded into a fresh value every
// time, because json.Unmarshal leaves a field absent from the document
// untouched, and a cursor left over from the previous page would make a "no
// more pages" assertion vacuous.
type runPage struct {
	Items []struct {
		RunId          string `json:"runId"`
		IdempotencyKey string `json:"idempotencyKey"`
		State          string `json:"state"`
		Stage          string `json:"stage"`
		Attempts       uint32 `json:"attempts"`
		NeedsAPerson   bool   `json:"needsAPerson"`
		Version        uint64 `json:"version"`
	} `json:"items"`
	NextCursor *string `json:"nextCursor"`
}

func (r *rig) startRun(tenant string, body map[string]any) runBody {
	r.t.Helper()
	resp, raw := r.do(http.MethodPost, runsPath(tenant), body)
	if resp.StatusCode != http.StatusAccepted {
		r.t.Fatalf("start run: status %d body %s", resp.StatusCode, raw)
	}
	var out runBody
	mustJSON(r.t, raw, &out)
	return out
}

func (r *rig) getRun(tenant, run string) runBody {
	r.t.Helper()
	resp, raw := r.do(http.MethodGet, runPath(tenant, run), nil)
	if resp.StatusCode != http.StatusOK {
		r.t.Fatalf("get run: status %d body %s", resp.StatusCode, raw)
	}
	var out runBody
	mustJSON(r.t, raw, &out)
	return out
}

// command posts one of the run's sub-resources and expects the designed status.
func (r *rig) command(tenant, run, action string, body map[string]any, wantStatus int) runBody {
	r.t.Helper()
	resp, raw := r.do(http.MethodPost, runPath(tenant, run)+"/"+action, body)
	if resp.StatusCode != wantStatus {
		r.t.Fatalf("%s: status %d, want %d: %s", action, resp.StatusCode, wantStatus, raw)
	}
	var out runBody
	mustJSON(r.t, raw, &out)
	return out
}

func (r *rig) page(path string) runPage {
	r.t.Helper()
	resp, raw := r.do(http.MethodGet, path, nil)
	if resp.StatusCode != http.StatusOK {
		r.t.Fatalf("%s: status %d: %s", path, resp.StatusCode, raw)
	}
	var page runPage
	mustJSON(r.t, raw, &page)
	return page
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

func expectRefusal(t *testing.T, resp *http.Response, raw []byte, wantStatus int, wantCode string) {
	t.Helper()
	if resp.StatusCode != wantStatus {
		t.Fatalf("status %d, want %d (%s)", resp.StatusCode, wantStatus, raw)
	}
	if code := problemCode(t, raw); code != wantCode {
		t.Errorf("code = %q, want %q (%s)", code, wantCode, raw)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q on a refusal, want no-store", cc)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q on a refusal", ct)
	}
	var fields map[string]any
	mustJSON(t, raw, &fields)
	if len(fields) != 2 {
		t.Errorf("a refusal carries %d fields, want code and message only: %s", len(fields), raw)
	}
}

// --- wiring ---------------------------------------------------------------------

func TestNewHandlerRefusesAnIncompleteWiring(t *testing.T) {
	p := tenanttest.Paired(t)
	svc, err := application.NewService(newMemStore(), sk.NewFixedClock(p.Now), sk.NewCountingIdGenerator("2m9q4x7k3b8vn5htgpr61z"))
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
		t.Errorf("a complete wiring was refused: %v", err)
	}
}

// --- runs.start -----------------------------------------------------------------

func TestStartRunAnswers202WithTheAcceptedRun(t *testing.T) {
	r := newRig(t)
	resp, raw := r.do(http.MethodPost, runsPath(tenanttest.TenantARaw), startBody(nightlyKey))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cc)
	}
	var out runBody
	mustJSON(t, raw, &out)
	if !strings.HasPrefix(out.RunId, "run_") {
		t.Errorf("runId = %q, want a minted run_ id", out.RunId)
	}
	want := runBody{RunId: out.RunId, IdempotencyKey: nightlyKey, State: "ACCEPTED", Stage: "ACQUIRE", Version: 1}
	if out != want {
		t.Errorf("result = %+v, want %+v", out, want)
	}
	// The wire shape is closed: the ten named fields and nothing else.
	var fields map[string]any
	mustJSON(t, raw, &fields)
	if len(fields) != 10 {
		t.Errorf("the run body carries %d fields, want 10: %s", len(fields), raw)
	}
	// The path tenant reached admission as the question that was asked.
	if asked := r.admission.questions(); len(asked) != 1 || asked[0] != tenanttest.TenantARaw {
		t.Errorf("admission was asked about %v", asked)
	}
	if r.store.runsIn(r.pair.A.Scope) != 1 {
		t.Errorf("tenant A holds %d runs, want 1", r.store.runsIn(r.pair.A.Scope))
	}
}

func TestStartRunWithTheSameKeyIsTheSameRunAndSaysSo(t *testing.T) {
	r := newRig(t)
	first := r.startRun(tenanttest.TenantARaw, startBody(nightlyKey))
	second := r.startRun(tenanttest.TenantARaw, startBody(nightlyKey))
	if second.RunId != first.RunId || !second.Reused || first.Reused {
		t.Errorf("first = %+v, second = %+v: the retry did not return the winner as reused", first, second)
	}
	if r.store.runsIn(r.pair.A.Scope) != 1 {
		t.Errorf("the same key started %d runs", r.store.runsIn(r.pair.A.Scope))
	}
	// A different key is a different run.
	third := r.startRun(tenanttest.TenantARaw, startBody("nightly-2026-09-21"))
	if third.RunId == first.RunId || third.Reused {
		t.Errorf("a new key returned the old run: %+v", third)
	}
}

func TestStartRunHonoursANamedRunIdAndTrimsTheKey(t *testing.T) {
	r := newRig(t)
	out := r.startRun(tenanttest.TenantARaw, map[string]any{"idempotencyKey": "  " + nightlyKey + " ", "runId": namedRun})
	if out.RunId != namedRun || out.IdempotencyKey != nightlyKey {
		t.Errorf("result = %+v", out)
	}
}

// The same key naming a different run is a different intent, and it is refused
// with the catalogue's 409 idempotency_conflict (API_CATALOGUE.md, Idempotency).
// Neither the body nor the log names the run the key holds, the run asked for,
// or the key; the stored run is untouched and no second one is recorded.
func TestStartRunWithTheSameKeyAndAnotherRunIdIs409AndNamesNothing(t *testing.T) {
	r := newRig(t)
	a := tenanttest.TenantARaw
	started := r.startRun(a, map[string]any{"idempotencyKey": nightlyKey, "runId": namedRun})

	resp, raw := r.do(http.MethodPost, runsPath(a), map[string]any{"idempotencyKey": nightlyKey, "runId": unknownRun})
	expectRefusal(t, resp, raw, http.StatusConflict, "idempotency_conflict")

	body, logs := string(raw), r.logs.String()
	for _, leak := range []string{namedRun, unknownRun, nightlyKey, "workflow_"} {
		if strings.Contains(body, leak) {
			t.Errorf("the refusal names %q: %s", leak, body)
		}
	}
	for _, leak := range []string{namedRun, unknownRun, nightlyKey} {
		if strings.Contains(logs, leak) {
			t.Errorf("the log names %q: %s", leak, logs)
		}
	}
	if !strings.Contains(logs, `"errorCode":"idempotency_conflict"`) || !strings.Contains(logs, `"status":409`) {
		t.Errorf("the log lacks the refusal: %s", logs)
	}
	if r.store.runsIn(r.pair.A.Scope) != 1 {
		t.Errorf("tenant A holds %d runs after the refusal, want 1", r.store.runsIn(r.pair.A.Scope))
	}
	// The genuine replay still answers 202 with the run, as it did before.
	if again := r.startRun(a, map[string]any{"idempotencyKey": nightlyKey, "runId": namedRun}); !again.Reused || again.RunId != started.RunId || again.Version != started.Version {
		t.Errorf("the genuine replay answered %+v, want %+v reused", again, started)
	}
}

// --- runs.get and runs.list -----------------------------------------------------

func TestGetRunAnswers200WithTheRunState(t *testing.T) {
	r := newRig(t)
	started := r.startRun(tenanttest.TenantARaw, startBody(nightlyKey))
	got := r.getRun(tenanttest.TenantARaw, started.RunId)
	if got != started {
		t.Errorf("read %+v, want what was started %+v", got, started)
	}
	if got.Reused {
		t.Error("a read reports reused")
	}
}

func TestListRunsPagesInRunIdOrderAndClampsTheLimit(t *testing.T) {
	r := newRig(t)
	a := tenanttest.TenantARaw

	// An empty tenant is an empty page, never a not-found, and never null.
	resp, raw := r.do(http.MethodGet, runsPath(a), nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"items":[]`) {
		t.Fatalf("empty listing: %d %s", resp.StatusCode, raw)
	}

	var ids []string
	for _, key := range []string{"k-one", "k-two", "k-three"} {
		ids = append(ids, r.startRun(a, startBody(key)).RunId)
	}
	sort.Strings(ids)

	first := r.page(runsPath(a) + "?limit=2")
	if len(first.Items) != 2 || first.NextCursor == nil || *first.NextCursor == "" {
		t.Fatalf("first page = %+v", first)
	}
	if first.Items[0].RunId != ids[0] || first.Items[1].RunId != ids[1] {
		t.Errorf("first page order = %s, %s; want %s, %s", first.Items[0].RunId, first.Items[1].RunId, ids[0], ids[1])
	}
	if got := first.Items[0]; got.IdempotencyKey == "" || got.State != "ACCEPTED" || got.Stage != "ACQUIRE" || got.Version != 1 {
		t.Errorf("summary = %+v", got)
	}
	if lastSeen := r.store.lastPage(); lastSeen.Cursor != "" || lastSeen.Limit != 2 {
		t.Errorf("the port saw %+v for the first page", lastSeen)
	}
	// The caller holds a sealed token, never the port's key (DKP-17).
	storeCursor := "RUN#" + ids[1]
	if *first.NextCursor == storeCursor || strings.Contains(*first.NextCursor, "#") || strings.Contains(*first.NextCursor, ids[1]) {
		t.Fatalf("the caller was handed the port's key: %q", *first.NextCursor)
	}
	// The token is opaque bytes; a client query-escapes it like any value, and
	// the transport opens it back into the port's own cursor.
	second := r.page(runsPath(a) + "?limit=2&cursor=" + url.QueryEscape(*first.NextCursor))
	if len(second.Items) != 1 || second.Items[0].RunId != ids[2] || second.NextCursor != nil {
		t.Fatalf("second page = %+v", second)
	}
	if lastSeen := r.store.lastPage(); lastSeen.Cursor != storeCursor {
		t.Errorf("the cursor reached the port as %q, want %q", lastSeen.Cursor, storeCursor)
	}

	// The summary shape is closed: seven fields.
	_, raw = r.do(http.MethodGet, runsPath(a)+"?limit=1", nil)
	var shape struct {
		Items []map[string]any `json:"items"`
	}
	mustJSON(t, raw, &shape)
	if len(shape.Items) != 1 || len(shape.Items[0]) != 7 {
		t.Errorf("summary carries %d fields, want 7: %s", len(shape.Items[0]), raw)
	}

	// The limit is the use case's to clamp, not the caller's to choose.
	for query, want := range map[string]int{"": application.DefaultPageLimit, "?limit=1000": application.MaxPageLimit, "?limit=abc": application.DefaultPageLimit, "?limit=7": 7} {
		r.page(runsPath(a) + query)
		if got := r.store.lastPage().Limit; got != want {
			t.Errorf("%q reached the port as limit %d, want %d", query, got, want)
		}
	}
}

// --- the commands ---------------------------------------------------------------

// A run walked through every stage over HTTP, with the status each command
// answers: 202 where the command leaves work outstanding and the outcome
// arrives as a fact, 200 where the command's own effect is the whole effect.
func TestEveryCommandRouteAnswersItsDesignedStatus(t *testing.T) {
	r := newRig(t)
	a := tenanttest.TenantARaw
	run := r.startRun(a, startBody(nightlyKey))
	id := run.RunId

	type expectation struct {
		state, stage string
		attempts     uint32
		needsAPerson bool
		reason       string
	}
	check := func(step string, got runBody, want expectation) {
		t.Helper()
		if got.State != want.state || got.Stage != want.stage || got.Attempts != want.attempts ||
			got.NeedsAPerson != want.needsAPerson || got.Reason != want.reason {
			t.Errorf("%s: got %+v, want %+v", step, got, want)
		}
		if got.RunId != id || got.IdempotencyKey != nightlyKey || got.Reused || got.EndedBy != "" {
			t.Errorf("%s: the run's identity changed: %+v", step, got)
		}
	}

	cur := r.command(a, id, "stage-attempts", version(run.Version), http.StatusAccepted)
	check("begin", cur, expectation{"RUNNING", "ACQUIRE", 1, false, ""})
	if cur.Version != run.Version+1 {
		t.Errorf("begin: version %d, want %d", cur.Version, run.Version+1)
	}

	cur = r.command(a, id, "stage-failures", reasoned(cur.Version, "the collector timed out"), http.StatusOK)
	check("stage failed", cur, expectation{"STALLED", "ACQUIRE", 1, false, "the collector timed out"})

	cur = r.command(a, id, "stage-retries", version(cur.Version), http.StatusAccepted)
	check("retry", cur, expectation{"RUNNING", "ACQUIRE", 2, false, ""})

	cur = r.command(a, id, "stage-completions", version(cur.Version), http.StatusOK)
	check("acquire done", cur, expectation{"RUNNING", "NORMALIZE", 1, false, ""})

	cur = r.command(a, id, "stage-completions", version(cur.Version), http.StatusOK)
	check("normalize done", cur, expectation{"RUNNING", "DEDUPLICATE", 1, false, ""})

	cur = r.command(a, id, "stage-completions", version(cur.Version), http.StatusOK)
	check("resting for a person", cur, expectation{"AWAITING_REVIEW", "REVIEW", 0, true, ""})

	cur = r.command(a, id, "resumption", version(cur.Version), http.StatusAccepted)
	check("resumed", cur, expectation{"RUNNING", "REVIEW", 1, false, ""})

	cur = r.command(a, id, "stage-completions", version(cur.Version), http.StatusOK)
	check("review done", cur, expectation{"RUNNING", "ASSEMBLE", 1, false, ""})

	cur = r.command(a, id, "stage-completions", version(cur.Version), http.StatusOK)
	check("completed", cur, expectation{"COMPLETED", "ASSEMBLE", 1, false, ""})

	// What was answered is what is stored.
	if stored := r.getRun(a, id); stored != cur {
		t.Errorf("stored %+v, answered %+v", stored, cur)
	}
}

func TestAbandoningIsNotFailing(t *testing.T) {
	r := newRig(t)
	a := tenanttest.TenantARaw

	abandoned := r.startRun(a, startBody("k-abandon"))
	out := r.command(a, abandoned.RunId, "abandonment", reasoned(abandoned.Version, "not this week"), http.StatusOK)
	if out.State != "ABANDONED" || out.Stage != "ACQUIRE" || out.Reason != "not this week" || out.EndedBy != tenanttest.SubjectA {
		t.Errorf("abandon = %+v", out)
	}
	// The reason is optional on abandonment.
	second := r.startRun(a, startBody("k-abandon-quietly"))
	if out := r.command(a, second.RunId, "abandonment", version(second.Version), http.StatusOK); out.State != "ABANDONED" || out.EndedBy != tenanttest.SubjectA {
		t.Errorf("abandon without a reason = %+v", out)
	}

	failed := r.startRun(a, startBody("k-fail"))
	out = r.command(a, failed.RunId, "failure", reasoned(failed.Version, "the sources are down"), http.StatusOK)
	if out.State != "FAILED" || out.Stage != "ACQUIRE" || out.Reason != "the sources are down" || out.EndedBy != "" {
		t.Errorf("fail = %+v", out)
	}
}

func TestAStageFailureWithTheBudgetSpentEndsTheRun(t *testing.T) {
	r := newRig(t)
	r.store.seed(t, storedRun(t, r.pair.A.Scope, namedRun, domain.StateRunning, domain.StageNormalize, domain.MaxAttemptsPerStage, "", r.pair.Now))
	out := r.command(tenanttest.TenantARaw, namedRun, "stage-failures", reasoned(3, "still broken"), http.StatusOK)
	if out.State != "FAILED" || out.Stage != "NORMALIZE" || out.Attempts != domain.MaxAttemptsPerStage || out.Reason != "still broken" {
		t.Errorf("the fifth failure left the run %+v", out)
	}
}

// --- the contract is closed and bounded -----------------------------------------

func TestContractsAreClosedAndBodiesAreBounded(t *testing.T) {
	a := tenanttest.TenantARaw
	posts := []struct {
		name string
		path string
		good map[string]any
	}{
		{"runs.start", runsPath(a), startBody(nightlyKey)},
		{"runs.retry-stage", runPath(a, unknownRun) + "/stage-retries", version(1)},
		{"runs.resume", runPath(a, unknownRun) + "/resumption", version(1)},
		{"runs.abandon", runPath(a, unknownRun) + "/abandonment", reasoned(1, "r")},
		{"runs.fail", runPath(a, unknownRun) + "/failure", reasoned(1, "r")},
		{"stage-attempts", runPath(a, unknownRun) + "/stage-attempts", version(1)},
		{"stage-completions", runPath(a, unknownRun) + "/stage-completions", version(1)},
		{"stage-failures", runPath(a, unknownRun) + "/stage-failures", reasoned(1, "r")},
	}
	for _, route := range posts {
		t.Run(route.name, func(t *testing.T) {
			r := newRig(t)

			// An unknown field is refused, not skipped: a field nobody
			// recognises is a mistake or an attack.
			withExtra := map[string]any{"tenantId": tenanttest.TenantBRaw}
			for k, v := range route.good {
				withExtra[k] = v
			}
			resp, raw := r.do(http.MethodPost, route.path, withExtra)
			expectRefusal(t, resp, raw, http.StatusBadRequest, "invalid_request_body")

			// A field of the wrong type.
			resp, raw = r.doRaw(http.MethodPost, route.path, []byte(`{"expectedVersion":"one"}`))
			expectRefusal(t, resp, raw, http.StatusBadRequest, "invalid_request_body")

			// No body, a truncated document and a second document.
			for name, body := range map[string][]byte{"empty": nil, "truncated": []byte(`{"expectedVersion":`), "two documents": []byte(`{}{}`), "not json": []byte(`expectedVersion=1`)} {
				resp, raw := r.doRaw(http.MethodPost, route.path, body)
				if resp.StatusCode != http.StatusBadRequest || problemCode(t, raw) != "invalid_request_body" {
					t.Errorf("%s body: %d %s", name, resp.StatusCode, raw)
				}
			}

			// A body over the bound is refused before it is read as anything.
			oversized := map[string]any{}
			for k, v := range route.good {
				oversized[k] = v
			}
			oversized["reason"] = strings.Repeat("a", 8<<10)
			resp, raw = r.do(http.MethodPost, route.path, oversized)
			expectRefusal(t, resp, raw, http.StatusRequestEntityTooLarge, "invalid_request_body")

			// None of the above reached storage.
			if r.store.runsIn(r.pair.A.Scope) != 0 {
				t.Error("a refused body reached the use case")
			}
		})
	}
}

// --- the closed refusal set -----------------------------------------------------

// Every code in the closed set is reachable over the wire, with the status the
// design names.
func TestEveryRefusalCodeIsReachable(t *testing.T) {
	a, b := tenanttest.TenantARaw, tenanttest.TenantBRaw
	type request struct {
		method, path string
		body         any
	}
	cases := []struct {
		name       string
		wantStatus int
		wantCode   string
		prepare    func(t *testing.T, r *rig) request
	}{
		{"unauthenticated", http.StatusUnauthorized, "unauthenticated", func(t *testing.T, r *rig) request {
			r.principals.set(sk.Principal{}, errors.New("token verification failed"))
			return request{http.MethodGet, runPath(a, namedRun), nil}
		}},
		{"not_admitted: the path names a tenant the principal is not in", http.StatusForbidden, "not_admitted", func(t *testing.T, r *rig) request {
			return request{http.MethodGet, runPath(b, namedRun), nil}
		}},
		{"not_admitted: the membership lacks the grant", http.StatusForbidden, "not_admitted", func(t *testing.T, r *rig) request {
			decision := r.pair.A.Admission
			decision.TenantGrants = mustGrants(t, application.GrantRead)
			r.admission.set(map[string]sk.AdmissionDecision{r.pair.A.Principal.Subject: decision}, nil)
			return request{http.MethodPost, runsPath(a), startBody(nightlyKey)}
		}},
		{"invalid_request: the idempotency key is unusable", http.StatusBadRequest, "invalid_request", func(t *testing.T, r *rig) request {
			return request{http.MethodPost, runsPath(a), startBody("has a space")}
		}},
		{"invalid_request: the idempotency key is absent", http.StatusBadRequest, "invalid_request", func(t *testing.T, r *rig) request {
			return request{http.MethodPost, runsPath(a), map[string]any{}}
		}},
		{"invalid_request: the supplied run id is malformed", http.StatusBadRequest, "invalid_request", func(t *testing.T, r *rig) request {
			return request{http.MethodPost, runsPath(a), map[string]any{"idempotencyKey": nightlyKey, "runId": "nope"}}
		}},
		{"invalid_request: the path run id is malformed", http.StatusBadRequest, "invalid_request", func(t *testing.T, r *rig) request {
			return request{http.MethodGet, runPath(a, "nope"), nil}
		}},
		{"invalid_request: the path run id is malformed on a command", http.StatusBadRequest, "invalid_request", func(t *testing.T, r *rig) request {
			return request{http.MethodPost, runPath(a, "art_2m9q4x7k3b8vn5htgpr61z") + "/stage-attempts", version(1)}
		}},
		{"invalid_request_body", http.StatusBadRequest, "invalid_request_body", func(t *testing.T, r *rig) request {
			return request{http.MethodPost, runsPath(a), map[string]any{"idempotencyKey": nightlyKey, "actorId": "editor-17"}}
		}},
		{"invalid_request_body: over the bound", http.StatusRequestEntityTooLarge, "invalid_request_body", func(t *testing.T, r *rig) request {
			return request{http.MethodPost, runsPath(a), map[string]any{"idempotencyKey": strings.Repeat("k", 8<<10)}}
		}},
		{"idempotency_conflict: the key already names a run a different request started", http.StatusConflict, "idempotency_conflict", func(t *testing.T, r *rig) request {
			r.startRun(a, startBody(nightlyKey))
			return request{http.MethodPost, runsPath(a), map[string]any{"idempotencyKey": nightlyKey, "runId": namedRun}}
		}},
		{"run_not_found: a read", http.StatusNotFound, "run_not_found", func(t *testing.T, r *rig) request {
			return request{http.MethodGet, runPath(a, unknownRun), nil}
		}},
		{"run_not_found: a command", http.StatusNotFound, "run_not_found", func(t *testing.T, r *rig) request {
			return request{http.MethodPost, runPath(a, unknownRun) + "/stage-attempts", version(1)}
		}},
		{"run_not_found: the row is gone at save", http.StatusNotFound, "run_not_found", func(t *testing.T, r *rig) request {
			started := r.startRun(a, startBody(nightlyKey))
			r.store.fail(storeFailures{save: notFound()})
			return request{http.MethodPost, runPath(a, started.RunId) + "/stage-attempts", version(started.Version)}
		}},
		{"version_conflict: the version named is not the stored one", http.StatusConflict, "version_conflict", func(t *testing.T, r *rig) request {
			started := r.startRun(a, startBody(nightlyKey))
			return request{http.MethodPost, runPath(a, started.RunId) + "/stage-attempts", version(99)}
		}},
		{"version_conflict: the row moved between load and save", http.StatusConflict, "version_conflict", func(t *testing.T, r *rig) request {
			started := r.startRun(a, startBody(nightlyKey))
			r.store.fail(storeFailures{save: conflict()})
			return request{http.MethodPost, runPath(a, started.RunId) + "/stage-attempts", version(started.Version)}
		}},
		{"illegal_transition: completing a stage nobody began", http.StatusConflict, "illegal_transition", func(t *testing.T, r *rig) request {
			started := r.startRun(a, startBody(nightlyKey))
			return request{http.MethodPost, runPath(a, started.RunId) + "/stage-completions", version(started.Version)}
		}},
		{"illegal_transition: retrying a run that is not stalled", http.StatusConflict, "illegal_transition", func(t *testing.T, r *rig) request {
			started := r.startRun(a, startBody(nightlyKey))
			return request{http.MethodPost, runPath(a, started.RunId) + "/stage-retries", version(started.Version)}
		}},
		{"illegal_transition: resuming a run that is not waiting", http.StatusConflict, "illegal_transition", func(t *testing.T, r *rig) request {
			started := r.startRun(a, startBody(nightlyKey))
			return request{http.MethodPost, runPath(a, started.RunId) + "/resumption", version(started.Version)}
		}},
		{"illegal_transition: a second begin on a running run", http.StatusConflict, "illegal_transition", func(t *testing.T, r *rig) request {
			started := r.startRun(a, startBody(nightlyKey))
			running := r.command(a, started.RunId, "stage-attempts", version(started.Version), http.StatusAccepted)
			return request{http.MethodPost, runPath(a, started.RunId) + "/stage-attempts", version(running.Version)}
		}},
		{"illegal_transition: abandoning a finished run", http.StatusConflict, "illegal_transition", func(t *testing.T, r *rig) request {
			started := r.startRun(a, startBody(nightlyKey))
			ended := r.command(a, started.RunId, "abandonment", version(started.Version), http.StatusOK)
			return request{http.MethodPost, runPath(a, started.RunId) + "/abandonment", version(ended.Version)}
		}},
		{"retry_exhausted: a stalled stage with its budget spent", http.StatusConflict, "retry_exhausted", func(t *testing.T, r *rig) request {
			r.store.seed(t, storedRun(t, r.pair.A.Scope, namedRun, domain.StateStalled, domain.StageAcquire, domain.MaxAttemptsPerStage, "kept failing", r.pair.Now))
			return request{http.MethodPost, runPath(a, namedRun) + "/stage-retries", version(3)}
		}},
		{"retry_exhausted: a review stage with its budget spent", http.StatusConflict, "retry_exhausted", func(t *testing.T, r *rig) request {
			r.store.seed(t, storedRun(t, r.pair.A.Scope, namedRun, domain.StateAwaitingReview, domain.StageReview, domain.MaxAttemptsPerStage, "", r.pair.Now))
			return request{http.MethodPost, runPath(a, namedRun) + "/resumption", version(3)}
		}},
		{"idempotency_conflict: the key already names a different run", http.StatusConflict, "idempotency_conflict", func(t *testing.T, r *rig) request {
			r.startRun(a, map[string]any{"idempotencyKey": nightlyKey, "runId": namedRun})
			return request{http.MethodPost, runsPath(a), map[string]any{"idempotencyKey": nightlyKey, "runId": unknownRun}}
		}},
		{"reason_required: failing a stage without saying why", http.StatusUnprocessableEntity, "reason_required", func(t *testing.T, r *rig) request {
			started := r.startRun(a, startBody(nightlyKey))
			running := r.command(a, started.RunId, "stage-attempts", version(started.Version), http.StatusAccepted)
			return request{http.MethodPost, runPath(a, started.RunId) + "/stage-failures", reasoned(running.Version, "")}
		}},
		{"reason_required: failing a run without saying why", http.StatusUnprocessableEntity, "reason_required", func(t *testing.T, r *rig) request {
			started := r.startRun(a, startBody(nightlyKey))
			return request{http.MethodPost, runPath(a, started.RunId) + "/failure", version(started.Version)}
		}},
		{"internal_error: the repository failed on a read", http.StatusInternalServerError, "internal_error", func(t *testing.T, r *rig) request {
			r.store.fail(storeFailures{load: errors.New("the table is on fire")})
			return request{http.MethodGet, runPath(a, namedRun), nil}
		}},
		{"internal_error: the repository failed on a listing", http.StatusInternalServerError, "internal_error", func(t *testing.T, r *rig) request {
			r.store.fail(storeFailures{list: errors.New("the table is on fire")})
			return request{http.MethodGet, runsPath(a), nil}
		}},
		{"internal_error: the idempotency lookup failed", http.StatusInternalServerError, "internal_error", func(t *testing.T, r *rig) request {
			r.store.fail(storeFailures{loadByKey: errors.New("the table is on fire")})
			return request{http.MethodPost, runsPath(a), startBody(nightlyKey)}
		}},
		{"internal_error: the create failed", http.StatusInternalServerError, "internal_error", func(t *testing.T, r *rig) request {
			r.store.fail(storeFailures{create: errors.New("the table is on fire")})
			return request{http.MethodPost, runsPath(a), startBody(nightlyKey)}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			req := tc.prepare(t, r)
			resp, raw := r.do(req.method, req.path, req.body)
			expectRefusal(t, resp, raw, tc.wantStatus, tc.wantCode)
		})
	}
}

func mustGrants(t *testing.T, grants ...sk.Grant) sk.GrantSet {
	t.Helper()
	set, err := sk.NewGrantSet(grants...)
	if err != nil {
		t.Fatalf("grants: %v", err)
	}
	return set
}

// The use case wraps an illegal transition as its version-conflict code, and the
// adapter must still name it: an operator retrying a stale intent and an
// operator asking for something the state forbids are different mistakes.
func TestAnIllegalTransitionIsNotReportedAsAVersionConflict(t *testing.T) {
	r := newRig(t)
	a := tenanttest.TenantARaw
	started := r.startRun(a, startBody(nightlyKey))

	resp, raw := r.do(http.MethodPost, runPath(a, started.RunId)+"/stage-completions", version(started.Version))
	expectRefusal(t, resp, raw, http.StatusConflict, "illegal_transition")

	// And a real version conflict is still a version conflict.
	resp, raw = r.do(http.MethodPost, runPath(a, started.RunId)+"/stage-attempts", version(started.Version+1))
	expectRefusal(t, resp, raw, http.StatusConflict, "version_conflict")

	// A refused command changed nothing.
	if got := r.getRun(a, started.RunId); got != started {
		t.Errorf("a refused command moved the run: %+v", got)
	}
}

// A refusal says what happened, never why, and never repeats the input; the log
// carries the cause and the tenant, and never the body.
func TestRefusalsCarryNoInternalDetailAndLogsCarryNoBodyText(t *testing.T) {
	r := newRig(t)
	a := tenanttest.TenantARaw

	resp, raw := r.doRaw(http.MethodPost, runsPath(a), []byte(`{"idempotencyKey":"k","secretField":"hunter2-in-the-body"}`))
	expectRefusal(t, resp, raw, http.StatusBadRequest, "invalid_request_body")
	resp, raw = r.doRaw(http.MethodPost, runsPath(a), []byte(`{"idempotencyKey":"k","x":zebra-token}`))
	expectRefusal(t, resp, raw, http.StatusBadRequest, "invalid_request_body")
	resp, raw = r.do(http.MethodGet, runPath(a, unknownRun), nil)
	expectRefusal(t, resp, raw, http.StatusNotFound, "run_not_found")

	body, logs := string(raw), r.logs.String()
	for _, leak := range []string{"TENANT#", "RUN#", "workflow_", unknownRun, "scope"} {
		if strings.Contains(body, leak) {
			t.Errorf("refusal leaks %q: %s", leak, body)
		}
	}
	for _, leak := range []string{"secretField", "hunter2", "zebra"} {
		if strings.Contains(logs, leak) {
			t.Errorf("the log repeats the request body (%q): %s", leak, logs)
		}
	}
	for _, want := range []string{
		`"errorCode":"invalid_request_body"`, `"errorCode":"run_not_found"`,
		`"tenantId":"` + a + `"`, `"route":"GET /v1/tenants/{tenantId}/runs/{runId}"`, `"status":404`,
	} {
		if !strings.Contains(logs, want) {
			t.Errorf("the log lacks %s: %s", want, logs)
		}
	}
	if strings.Contains(logs, "\n\n") || !strings.HasPrefix(logs, "{") {
		t.Errorf("the log is not JSON lines: %s", logs)
	}
}

// A request that never reached admission is logged without a tenant: there is
// none to name, and inventing one from the path would log an assertion as a fact.
func TestARefusalBeforeAdmissionNamesNoTenant(t *testing.T) {
	r := newRig(t)
	r.principals.set(sk.Principal{}, errors.New("token verification failed"))
	resp, raw := r.do(http.MethodGet, runPath(tenanttest.TenantARaw, namedRun), nil)
	expectRefusal(t, resp, raw, http.StatusUnauthorized, "unauthenticated")
	if logs := r.logs.String(); strings.Contains(logs, `"tenantId"`) || !strings.Contains(logs, `"errorCode":"unauthenticated"`) {
		t.Errorf("log = %s", logs)
	}
}
