package inbound_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The HTTP adapter over the real use cases, against an in-test store that
// implements the application's ports. The store lives here rather than being
// the outbound adapter because an inbound adapter's tests may not import its
// sibling: the layer table forbids it for shipped code and the analyzer reads
// test files under the same rule.

// Fixture identifiers. Every one matches the opaque grammar; the aggregate ids
// are shared between the two tenants on purpose.
const (
	articleOldest  = "art_7h3k9m2q4x8vn5btgpr61z"
	articleNewer   = tenanttest.SharedAggregateId
	articleThird   = "art_9c4d6f8g2h3j5k7m1n2p4q"
	articleFourth  = "art_5w7x9y1z3a5b7c9d2e4f6g"
	namedRun       = "drn_2m9q4x7k3b8vn5htgpr61z"
	unknownRun     = "drn_7h3k9m2q4x8vn5btgpr61z"
	namedProposal  = "dcl_2m9q4x7k3b8vn5htgpr61z"
	secondProposal = "dcl_7h3k9m2q4x8vn5btgpr61z"
	unknownDcl     = "dcl_9c4d6f8g2h3j5k7m1n2p4q"
	modelName      = "similarity-judge-v1"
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

// memStore keeps aggregates per scope. Its refusals mirror the outbound
// adapter's: a missing row is not found, a second create is already-exists, a
// stale save is a version conflict, and a proposal already answered in storage
// refuses a second answer.
type memStore struct {
	mu           sync.Mutex
	runs         map[string]*domain.DedupRun
	clusters     map[string][]domain.DuplicateCluster
	proposals    map[string]*domain.MergeProposal
	candidates   map[string][]domain.Candidate
	candidateErr error
	completeErr  error
	seenLimit    int
	seenPage     application.PageRequest
}

func newMemStore() *memStore {
	return &memStore{
		runs:       map[string]*domain.DedupRun{},
		clusters:   map[string][]domain.DuplicateCluster{},
		proposals:  map[string]*domain.MergeProposal{},
		candidates: map[string][]domain.Candidate{},
	}
}

func scopedKey(scope sk.DataScope, id string) string { return scope.String() + "|" + id }

func notFound() error {
	return &application.Error{Code: application.CodeNotFound, Detail: "no such aggregate in this scope"}
}

func alreadyExists() error {
	return &application.Error{Code: application.CodeAlreadyExists, Detail: "an aggregate with that id already exists in this scope"}
}

func conflict() error {
	return &application.Error{Code: application.CodeVersionConflict, Detail: "the stored aggregate moved on since it was read"}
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

func (s *memStore) proposalsIn(scope sk.DataScope) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for key := range s.proposals {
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

func (s *memStore) lastLimit() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seenLimit
}

func (s *memStore) fail(candidates, complete error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.candidateErr, s.completeErr = candidates, complete
}

type memRuns struct{ s *memStore }

func (m memRuns) Load(_ context.Context, scope sk.DataScope, id domain.RunId) (*domain.DedupRun, error) {
	m.s.mu.Lock()
	defer m.s.mu.Unlock()
	run, ok := m.s.runs[scopedKey(scope, id.String())]
	if !ok {
		return nil, notFound()
	}
	cp := *run
	return &cp, nil
}

func (m memRuns) Create(_ context.Context, scope sk.DataScope, _ sk.Epochs, run *domain.DedupRun, _ []domain.Event) error {
	m.s.mu.Lock()
	defer m.s.mu.Unlock()
	key := scopedKey(scope, run.Id().String())
	if _, exists := m.s.runs[key]; exists {
		return alreadyExists()
	}
	cp := *run
	m.s.runs[key] = &cp
	return nil
}

func (m memRuns) Save(_ context.Context, scope sk.DataScope, _ sk.Epochs, run *domain.DedupRun, expected uint64, _ []domain.Event) error {
	m.s.mu.Lock()
	defer m.s.mu.Unlock()
	key := scopedKey(scope, run.Id().String())
	existing, ok := m.s.runs[key]
	if !ok {
		return notFound()
	}
	if existing.Version() != expected {
		return conflict()
	}
	cp := *run
	m.s.runs[key] = &cp
	return nil
}

// SaveCompleted commits the completion and the clusters together, or neither:
// an injected failure stores nothing, as the outbound adapter's refusal does.
func (m memRuns) SaveCompleted(_ context.Context, scope sk.DataScope, _ sk.Epochs, run *domain.DedupRun, expected uint64,
	clusters []domain.DuplicateCluster, _ []domain.Event) error {
	m.s.mu.Lock()
	defer m.s.mu.Unlock()
	if m.s.completeErr != nil {
		return m.s.completeErr
	}
	key := scopedKey(scope, run.Id().String())
	existing, ok := m.s.runs[key]
	if !ok {
		return notFound()
	}
	if existing.Version() != expected {
		return conflict()
	}
	cp := *run
	m.s.runs[key] = &cp
	m.s.clusters[scope.String()] = append(m.s.clusters[scope.String()], clusters...)
	return nil
}

type memClusters struct{ s *memStore }

func (m memClusters) Load(context.Context, sk.DataScope, domain.ClusterId) (domain.DuplicateCluster, error) {
	return domain.DuplicateCluster{}, notFound()
}

func (m memClusters) List(_ context.Context, scope sk.DataScope, page application.PageRequest) (application.ClusterPage, error) {
	m.s.mu.Lock()
	defer m.s.mu.Unlock()
	m.s.seenPage = page
	all := append([]domain.DuplicateCluster{}, m.s.clusters[scope.String()]...)
	sort.Slice(all, func(i, j int) bool { return all[i].Id().String() < all[j].Id().String() })
	out := application.ClusterPage{}
	for _, c := range all {
		if c.Id().String() <= page.Cursor {
			continue
		}
		if len(out.Items) == page.Limit {
			out.NextCursor = out.Items[len(out.Items)-1].Id
			break
		}
		members := make([]string, 0, c.Size())
		for _, ref := range c.Members() {
			members = append(members, ref.Id())
		}
		out.Items = append(out.Items, application.ClusterSummary{
			Id: c.Id().String(), PrimaryId: c.Primary().Id(), MemberIds: members, Size: c.Size(),
		})
	}
	return out, nil
}

type memProposals struct{ s *memStore }

func (m memProposals) Load(_ context.Context, scope sk.DataScope, id domain.ClusterId) (*domain.MergeProposal, error) {
	m.s.mu.Lock()
	defer m.s.mu.Unlock()
	p, ok := m.s.proposals[scopedKey(scope, id.String())]
	if !ok {
		return nil, notFound()
	}
	cp := *p
	return &cp, nil
}

func (m memProposals) Create(_ context.Context, scope sk.DataScope, _ sk.Epochs, p *domain.MergeProposal, _ []domain.Event) error {
	m.s.mu.Lock()
	defer m.s.mu.Unlock()
	key := scopedKey(scope, p.Id().String())
	if _, exists := m.s.proposals[key]; exists {
		return alreadyExists()
	}
	cp := *p
	m.s.proposals[key] = &cp
	return nil
}

func (m memProposals) Save(_ context.Context, scope sk.DataScope, _ sk.Epochs, p *domain.MergeProposal, _ []domain.Event) error {
	m.s.mu.Lock()
	defer m.s.mu.Unlock()
	key := scopedKey(scope, p.Id().String())
	existing, ok := m.s.proposals[key]
	if !ok {
		return notFound()
	}
	if existing.State() != domain.ProposalOpen {
		return conflict()
	}
	cp := *p
	m.s.proposals[key] = &cp
	return nil
}

func (m memProposals) List(_ context.Context, scope sk.DataScope, page application.PageRequest) (application.ProposalPage, error) {
	m.s.mu.Lock()
	defer m.s.mu.Unlock()
	m.s.seenPage = page
	prefix := scope.String() + "|"
	var all []*domain.MergeProposal
	for key, p := range m.s.proposals {
		if strings.HasPrefix(key, prefix) {
			all = append(all, p)
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Id().String() < all[j].Id().String() })
	out := application.ProposalPage{}
	for _, p := range all {
		if p.Id().String() <= page.Cursor {
			continue
		}
		if len(out.Items) == page.Limit {
			out.NextCursor = out.Items[len(out.Items)-1].Id
			break
		}
		out.Items = append(out.Items, application.ProposalSummary{
			Id: p.Id().String(), LeftId: p.Left().Id(), RightId: p.Right().Id(), Model: p.Model(),
			Rationale: p.Rationale(), State: string(p.State()), DecidedBy: p.DecidedBy(),
		})
	}
	return out, nil
}

type memCandidates struct{ s *memStore }

func (m memCandidates) Candidates(_ context.Context, scope sk.DataScope, limit int) ([]domain.Candidate, error) {
	m.s.mu.Lock()
	defer m.s.mu.Unlock()
	m.s.seenLimit = limit
	if m.s.candidateErr != nil {
		return nil, m.s.candidateErr
	}
	return append([]domain.Candidate{}, m.s.candidates[scope.String()]...), nil
}

// twoDuplicatePairs builds four candidates: two pairs, each sharing a canonical
// URL and a text, with the two texts far enough apart that the pairs never
// merge with each other. One pass over them forms exactly two clusters whose
// primaries are the older member of each pair.
func twoDuplicatePairs(t *testing.T, now time.Time) []domain.Candidate {
	t.Helper()
	corridor := domain.ComputeFingerprint("Charging corridor opens", "The corridor spans four provinces and adds sixty fast chargers along the motorway.")
	factory := domain.ComputeFingerprint("Battery plant breaks ground", "The cell factory will employ two thousand people by next spring, the ministry said.")
	if d := corridor.Distance(factory); d <= domain.DefaultThresholdBits {
		t.Fatalf("the two fixture texts are %d bits apart; the fixture needs them further apart than the default threshold", d)
	}
	build := func(id string, revision uint64, rawUrl string, fingerprint domain.Fingerprint, age time.Duration) domain.Candidate {
		ref, err := domain.NewArticleRef(id, revision)
		if err != nil {
			t.Fatalf("ref %s: %v", id, err)
		}
		url, err := domain.Canonicalize(rawUrl)
		if err != nil {
			t.Fatalf("url: %v", err)
		}
		c, err := domain.NewCandidate(ref, url, fingerprint, now.Add(-age))
		if err != nil {
			t.Fatalf("candidate: %v", err)
		}
		return c
	}
	return []domain.Candidate{
		build(articleNewer, 1, "https://example.com/story-one", corridor, time.Hour),
		build(articleOldest, 1, "https://example.com/story-one", corridor, 2*time.Hour),
		build(articleFourth, 1, "https://example.com/story-two", factory, time.Hour),
		build(articleThird, 1, "https://example.com/story-two", factory, 2*time.Hour),
	}
}

// clusterPage and proposalPage are the wire shapes as a client reads them. A
// page is decoded into a fresh value every time, because json.Unmarshal leaves
// a field absent from the document untouched, and a cursor left over from the
// previous page would make a "no more pages" assertion vacuous.
type clusterPage struct {
	Items []struct {
		ClusterId string   `json:"clusterId"`
		PrimaryId string   `json:"primaryId"`
		MemberIds []string `json:"memberIds"`
		Size      int      `json:"size"`
	} `json:"items"`
	NextCursor *string `json:"nextCursor"`
}

type proposalPage struct {
	Items []struct {
		ProposalId string `json:"proposalId"`
		Model      string `json:"model"`
		Rationale  string `json:"rationale"`
		State      string `json:"state"`
		DecidedBy  string `json:"decidedBy"`
	} `json:"items"`
	NextCursor *string `json:"nextCursor"`
}

func (r *rig) clusterPage(path string) clusterPage {
	r.t.Helper()
	resp, raw := r.do(http.MethodGet, path, nil)
	if resp.StatusCode != http.StatusOK {
		r.t.Fatalf("%s: status %d: %s", path, resp.StatusCode, raw)
	}
	var page clusterPage
	mustJSON(r.t, raw, &page)
	return page
}

func (r *rig) proposalPage(path string) proposalPage {
	r.t.Helper()
	resp, raw := r.do(http.MethodGet, path, nil)
	if resp.StatusCode != http.StatusOK {
		r.t.Fatalf("%s: status %d: %s", path, resp.StatusCode, raw)
	}
	var page proposalPage
	mustJSON(r.t, raw, &page)
	return page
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

func newRig(t *testing.T) *rig {
	t.Helper()
	p := tenanttest.Paired(t)
	store := newMemStore()
	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		store.candidates[who.Scope.String()] = twoDuplicatePairs(t, p.Now)
	}

	clock := sk.NewFixedClock(p.Now)
	svc, err := application.NewService(memRuns{store}, memClusters{store}, memProposals{store}, memCandidates{store},
		clock, sk.NewCountingIdGenerator("2m9q4x7k3b8vn5htgpr61z"))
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

func runsPath(tenant string) string      { return "/v1/tenants/" + tenant + "/dedup-runs" }
func clustersPath(tenant string) string  { return "/v1/tenants/" + tenant + "/clusters" }
func proposalsPath(tenant string) string { return "/v1/tenants/" + tenant + "/merge-proposals" }

func proposalBody(id string) map[string]any {
	return map[string]any{
		"proposalId": id,
		"leftId":     articleOldest, "leftRevision": 1,
		"rightId": articleThird, "rightRevision": 2,
		"model": modelName, "rationale": "same launch reported by two outlets",
	}
}

func (r *rig) startRun(tenant string, body map[string]any) map[string]any {
	r.t.Helper()
	resp, raw := r.do(http.MethodPost, runsPath(tenant), body)
	if resp.StatusCode != http.StatusCreated {
		r.t.Fatalf("start run: status %d body %s", resp.StatusCode, raw)
	}
	var out map[string]any
	mustJSON(r.t, raw, &out)
	return out
}

func (r *rig) propose(tenant string, body map[string]any) map[string]any {
	r.t.Helper()
	resp, raw := r.do(http.MethodPost, proposalsPath(tenant), body)
	if resp.StatusCode != http.StatusCreated {
		r.t.Fatalf("propose: status %d body %s", resp.StatusCode, raw)
	}
	var out map[string]any
	mustJSON(r.t, raw, &out)
	return out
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
}

// --- wiring ---------------------------------------------------------------------

func TestNewHandlerRefusesAnIncompleteWiring(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newMemStore()
	svc, err := application.NewService(memRuns{store}, memClusters{store}, memProposals{store}, memCandidates{store},
		sk.NewFixedClock(p.Now), sk.NewCountingIdGenerator("2m9q4x7k3b8vn5htgpr61z"))
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	principals, admission, clock := &stubPrincipals{}, &stubAdmission{}, sk.NewFixedClock(p.Now)
	good := inbound.Options{MaxStaleness: time.Minute}

	cases := map[string]func() (*inbound.Handler, error){
		"no service":    func() (*inbound.Handler, error) { return inbound.NewHandler(nil, principals, admission, clock, good) },
		"no principals": func() (*inbound.Handler, error) { return inbound.NewHandler(svc, nil, admission, clock, good) },
		"no admission":  func() (*inbound.Handler, error) { return inbound.NewHandler(svc, principals, nil, clock, good) },
		"no clock":      func() (*inbound.Handler, error) { return inbound.NewHandler(svc, principals, admission, nil, good) },
		"unbounded staleness": func() (*inbound.Handler, error) {
			return inbound.NewHandler(svc, principals, admission, clock, inbound.Options{})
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

// --- routes ---------------------------------------------------------------------

func TestStartRunAnswers201WithTheTerminalState(t *testing.T) {
	r := newRig(t)
	resp, raw := r.do(http.MethodPost, runsPath(tenanttest.TenantARaw), map[string]any{})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cc)
	}
	var out struct {
		RunId          string `json:"runId"`
		State          string `json:"state"`
		ThresholdBits  int    `json:"thresholdBits"`
		CandidateCount uint32 `json:"candidateCount"`
		ClusterCount   uint32 `json:"clusterCount"`
		DuplicateCount uint32 `json:"duplicateCount"`
	}
	mustJSON(t, raw, &out)
	if !strings.HasPrefix(out.RunId, "drn_") {
		t.Errorf("runId = %q, want a minted drn_ id", out.RunId)
	}
	if out.State != "COMPLETED" || out.ThresholdBits != domain.DefaultThresholdBits ||
		out.CandidateCount != 4 || out.ClusterCount != 2 || out.DuplicateCount != 2 {
		t.Errorf("result = %+v", out)
	}
	// The wire shape is closed: nothing beyond the six named fields.
	var fields map[string]any
	mustJSON(t, raw, &fields)
	if len(fields) != 6 {
		t.Errorf("the run body carries %d fields, want 6: %s", len(fields), raw)
	}
	// The path tenant reached admission as the question that was asked.
	if asked := r.admission.questions(); len(asked) != 1 || asked[0] != tenanttest.TenantARaw {
		t.Errorf("admission was asked about %v", asked)
	}
}

func TestStartRunHonoursTheOptionalFields(t *testing.T) {
	cases := []struct {
		name          string
		body          any
		wantThreshold int
		wantRunId     string
		wantLimit     int
	}{
		{"an absent threshold is the default policy", map[string]any{}, domain.DefaultThresholdBits, "", application.DefaultCandidateLimit},
		{"an explicit zero threshold is zero, not the default", map[string]any{"thresholdBits": 0}, 0, "", application.DefaultCandidateLimit},
		{"an explicit threshold is recorded", map[string]any{"thresholdBits": 6}, 6, "", application.DefaultCandidateLimit},
		{"a named run id is the pass's identity", map[string]any{"runId": namedRun}, domain.DefaultThresholdBits, namedRun, application.DefaultCandidateLimit},
		{"a candidate limit within range reaches the source", map[string]any{"candidateLimit": 7}, domain.DefaultThresholdBits, "", 7},
		{"a candidate limit above the bound falls back to the default", map[string]any{"candidateLimit": domain.MaxCandidatesPerRun + 1}, domain.DefaultThresholdBits, "", application.DefaultCandidateLimit},
		{"an empty body starts a pass under every default", nil, domain.DefaultThresholdBits, "", application.DefaultCandidateLimit},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			var raw []byte
			if tc.body != nil {
				raw, _ = json.Marshal(tc.body)
			}
			resp, body := r.doRaw(http.MethodPost, runsPath(tenanttest.TenantARaw), raw)
			if resp.StatusCode != http.StatusCreated {
				t.Fatalf("status %d: %s", resp.StatusCode, body)
			}
			var out map[string]any
			mustJSON(t, body, &out)
			if int(out["thresholdBits"].(float64)) != tc.wantThreshold {
				t.Errorf("thresholdBits = %v, want %d", out["thresholdBits"], tc.wantThreshold)
			}
			if tc.wantRunId != "" && out["runId"] != tc.wantRunId {
				t.Errorf("runId = %v, want %s", out["runId"], tc.wantRunId)
			}
			if got := r.store.lastLimit(); got != tc.wantLimit {
				t.Errorf("the candidate source was asked for %d, want %d", got, tc.wantLimit)
			}
		})
	}
}

func TestGetRunAnswers200WithTheSameShape(t *testing.T) {
	r := newRig(t)
	started := r.startRun(tenanttest.TenantARaw, map[string]any{"runId": namedRun, "thresholdBits": 5})

	resp, raw := r.do(http.MethodGet, runsPath(tenanttest.TenantARaw)+"/"+namedRun, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	var read map[string]any
	mustJSON(t, raw, &read)
	for _, field := range []string{"runId", "state", "thresholdBits", "candidateCount", "clusterCount", "duplicateCount"} {
		if read[field] != started[field] {
			t.Errorf("%s: read %v, started %v", field, read[field], started[field])
		}
	}
}

func TestListClustersAnswers200WithAPage(t *testing.T) {
	r := newRig(t)
	r.startRun(tenanttest.TenantARaw, map[string]any{})

	page := r.clusterPage(clustersPath(tenanttest.TenantARaw))
	if len(page.Items) != 2 || page.NextCursor != nil {
		t.Fatalf("page = %+v", page)
	}
	primaries := map[string]bool{}
	for _, item := range page.Items {
		if !strings.HasPrefix(item.ClusterId, "dcl_") || item.Size != 2 || len(item.MemberIds) != 2 {
			t.Errorf("item = %+v", item)
		}
		primaries[item.PrimaryId] = true
	}
	// The primary is the oldest member of each pair.
	if !primaries[articleOldest] || !primaries[articleThird] {
		t.Errorf("primaries = %v, want the oldest member of each pair", primaries)
	}

	// Paging: a limit of one yields a cursor, and the cursor yields the rest.
	first := r.clusterPage(clustersPath(tenanttest.TenantARaw) + "?limit=1")
	if len(first.Items) != 1 || first.NextCursor == nil || *first.NextCursor == "" {
		t.Fatalf("first page = %+v", first)
	}
	second := r.clusterPage(clustersPath(tenanttest.TenantARaw) + "?limit=1&cursor=" + *first.NextCursor)
	if len(second.Items) != 1 || second.Items[0].ClusterId == first.Items[0].ClusterId || second.NextCursor != nil {
		t.Fatalf("second page = %+v", second)
	}
}

func TestAnEmptyListingIsAnEmptyArrayNotNull(t *testing.T) {
	r := newRig(t)
	for _, path := range []string{clustersPath(tenanttest.TenantARaw), proposalsPath(tenanttest.TenantARaw)} {
		resp, raw := r.do(http.MethodGet, path, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d: %s", path, resp.StatusCode, raw)
		}
		if !strings.Contains(string(raw), `"items":[]`) {
			t.Errorf("%s: an empty page is %s, want an empty items array", path, raw)
		}
	}
}

func TestProposeMergeAnswers201WithAnOpenProposal(t *testing.T) {
	r := newRig(t)
	body := proposalBody("")
	resp, raw := r.do(http.MethodPost, proposalsPath(tenanttest.TenantARaw), body)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	var out map[string]any
	mustJSON(t, raw, &out)
	if !strings.HasPrefix(out["proposalId"].(string), "dcl_") {
		t.Errorf("proposalId = %v, want a minted dcl_ id", out["proposalId"])
	}
	if out["leftId"] != articleOldest || out["rightId"] != articleThird || out["model"] != modelName ||
		out["rationale"] != body["rationale"] || out["state"] != "OPEN" || out["decidedBy"] != "" {
		t.Errorf("proposal = %v", out)
	}
	if len(out) != 7 {
		t.Errorf("the proposal body carries %d fields, want 7: %s", len(out), raw)
	}
}

func TestListProposalsAnswers200WithEveryState(t *testing.T) {
	r := newRig(t)
	r.propose(tenanttest.TenantARaw, proposalBody(namedProposal))
	r.propose(tenanttest.TenantARaw, proposalBody(secondProposal))
	resp, raw := r.do(http.MethodPost, proposalsPath(tenanttest.TenantARaw)+"/"+namedProposal+"/confirmation", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("confirm: %d %s", resp.StatusCode, raw)
	}

	page := r.proposalPage(proposalsPath(tenanttest.TenantARaw))
	if len(page.Items) != 2 || page.NextCursor != nil {
		t.Fatalf("page = %+v", page)
	}
	// The listing returns every state; an inbox of open questions is a
	// client-side filter over it.
	states := map[string]string{}
	for _, item := range page.Items {
		states[item.ProposalId] = item.State
		if item.Model != modelName || item.Rationale == "" {
			t.Errorf("item %+v lost its provenance", item)
		}
	}
	if states[namedProposal] != "CONFIRMED" || states[secondProposal] != "OPEN" {
		t.Errorf("states = %v", states)
	}

	first := r.proposalPage(proposalsPath(tenanttest.TenantARaw) + "?limit=1")
	if len(first.Items) != 1 || first.NextCursor == nil {
		t.Fatalf("first page = %+v", first)
	}
	second := r.proposalPage(proposalsPath(tenanttest.TenantARaw) + "?limit=1&cursor=" + *first.NextCursor)
	if len(second.Items) != 1 || second.Items[0].ProposalId == first.Items[0].ProposalId || second.NextCursor != nil {
		t.Fatalf("second page = %+v", second)
	}
}

func TestConfirmationAndRejectionAnswer200WithTheDecidedSubject(t *testing.T) {
	r := newRig(t)
	r.propose(tenanttest.TenantARaw, proposalBody(namedProposal))
	r.propose(tenanttest.TenantARaw, proposalBody(secondProposal))

	cases := []struct {
		name, transition, wantState string
		body                        []byte
	}{
		{"confirmation with no body", "confirmation", "CONFIRMED", nil},
		{"rejection with an empty document", "rejection", "REJECTED", []byte(`{}`)},
	}
	ids := []string{namedProposal, secondProposal}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, raw := r.doRaw(http.MethodPost, proposalsPath(tenanttest.TenantARaw)+"/"+ids[i]+"/"+tc.transition, tc.body)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status %d: %s", resp.StatusCode, raw)
			}
			var out map[string]any
			mustJSON(t, raw, &out)
			if out["proposalId"] != ids[i] || out["state"] != tc.wantState || out["decidedBy"] != tenanttest.SubjectA {
				t.Errorf("answer = %v, want %s decided by the admitted subject", out, tc.wantState)
			}
			if out["model"] != modelName {
				t.Errorf("the answer lost the model that proposed: %v", out)
			}
		})
	}
}

// --- contracts --------------------------------------------------------------------

func TestContractsAreClosedAndBodiesAreBounded(t *testing.T) {
	r := newRig(t)
	r.propose(tenanttest.TenantARaw, proposalBody(namedProposal))
	answer := proposalsPath(tenanttest.TenantARaw) + "/" + namedProposal

	cases := []struct {
		name       string
		path       string
		body       []byte
		wantStatus int
	}{
		{"start refuses an unknown field", runsPath(tenanttest.TenantARaw), []byte(`{"tenantId":"` + tenanttest.TenantBRaw + `"}`), http.StatusBadRequest},
		{"start refuses a caller-named actor", runsPath(tenanttest.TenantARaw), []byte(`{"actorId":"editor-1"}`), http.StatusBadRequest},
		{"start refuses malformed json", runsPath(tenanttest.TenantARaw), []byte(`{"thresholdBits":`), http.StatusBadRequest},
		{"start refuses a second document", runsPath(tenanttest.TenantARaw), []byte(`{}{}`), http.StatusBadRequest},
		{"start refuses a threshold that is not a number", runsPath(tenanttest.TenantARaw), []byte(`{"thresholdBits":"3"}`), http.StatusBadRequest},
		{"propose refuses an unknown field", proposalsPath(tenanttest.TenantARaw), []byte(`{"model":"m","decidedBy":"me"}`), http.StatusBadRequest},
		{"propose refuses an empty body", proposalsPath(tenanttest.TenantARaw), nil, http.StatusBadRequest},
		{"propose refuses a negative revision", proposalsPath(tenanttest.TenantARaw), []byte(`{"leftId":"` + articleOldest + `","leftRevision":-1,"rightId":"` + articleThird + `","rightRevision":1,"model":"m"}`), http.StatusBadRequest},
		{"propose refuses a body over the bound", proposalsPath(tenanttest.TenantARaw), []byte(`{"model":"m","rationale":"` + strings.Repeat("a", 8<<10) + `"}`), http.StatusRequestEntityTooLarge},
		{"confirmation refuses a caller-named actor", answer + "/confirmation", []byte(`{"actorId":"chief-3"}`), http.StatusBadRequest},
		{"rejection refuses an expected version it has no use for", answer + "/rejection", []byte(`{"expectedVersion":1}`), http.StatusBadRequest},
		{"confirmation refuses malformed json", answer + "/confirmation", []byte(`{`), http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, raw := r.doRaw(http.MethodPost, tc.path, tc.body)
			expectRefusal(t, resp, raw, tc.wantStatus, "invalid_request_body")
		})
	}
	// None of the refused bodies reached a use case.
	if n := r.store.runsIn(r.pair.A.Scope); n != 0 {
		t.Errorf("%d passes were recorded from refused bodies", n)
	}
	if n := r.store.proposalsIn(r.pair.A.Scope); n != 1 {
		t.Errorf("%d proposals exist, want only the one seeded", n)
	}
}

func TestListingsAreClampedAndCursorsPassThroughVerbatim(t *testing.T) {
	r := newRig(t)
	for _, path := range []string{clustersPath(tenanttest.TenantARaw), proposalsPath(tenanttest.TenantARaw)} {
		cases := []struct {
			query      string
			wantLimit  int
			wantCursor string
		}{
			{"", application.DefaultPageLimit, ""},
			{"?limit=0", application.DefaultPageLimit, ""},
			{"?limit=-3", application.DefaultPageLimit, ""},
			{"?limit=abc", application.DefaultPageLimit, ""},
			{"?limit=10", 10, ""},
			{"?limit=1000", application.MaxPageLimit, ""},
			{"?cursor=CLUSTER%23dcl_2m9q4x7k3b8vn5htgpr61z", application.DefaultPageLimit, "CLUSTER#dcl_2m9q4x7k3b8vn5htgpr61z"},
		}
		for _, tc := range cases {
			resp, raw := r.do(http.MethodGet, path+tc.query, nil)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("%s%s: status %d: %s", path, tc.query, resp.StatusCode, raw)
			}
			if got := r.store.lastPage(); got.Limit != tc.wantLimit || got.Cursor != tc.wantCursor {
				t.Errorf("%s%s reached the port as %+v, want limit %d cursor %q", path, tc.query, got, tc.wantLimit, tc.wantCursor)
			}
		}
	}
}

// --- refusals ---------------------------------------------------------------------

func TestEveryRefusalCodeIsReachableOverHttp(t *testing.T) {
	readOnly := func(r *rig) {
		decision := r.pair.A.Admission
		grants, err := sk.NewGrantSet(application.GrantRead)
		if err != nil {
			t.Fatal(err)
		}
		decision.TenantGrants = grants
		r.admission.set(map[string]sk.AdmissionDecision{r.pair.A.Principal.Subject: decision}, nil)
	}
	cases := []struct {
		name       string
		setup      func(r *rig)
		method     string
		path       string
		body       any
		wantStatus int
		wantCode   string
	}{
		{"unauthenticated: no verified principal", func(r *rig) { r.principals.set(sk.Principal{}, errors.New("token verification failed")) },
			http.MethodGet, runsPath(tenanttest.TenantARaw) + "/" + namedRun, nil, http.StatusUnauthorized, "unauthenticated"},
		{"not_admitted: tenant management refuses", func(r *rig) { r.admission.set(nil, errors.New("not a member")) },
			http.MethodGet, runsPath(tenanttest.TenantARaw) + "/" + namedRun, nil, http.StatusForbidden, "not_admitted"},
		{"not_admitted: the membership lacks the grant", readOnly,
			http.MethodPost, runsPath(tenanttest.TenantARaw), map[string]any{}, http.StatusForbidden, "not_admitted"},
		{"not_admitted: the path names another tenant", nil,
			http.MethodGet, clustersPath(tenanttest.TenantBRaw), nil, http.StatusForbidden, "not_admitted"},
		{"invalid_request_body", nil,
			http.MethodPost, runsPath(tenanttest.TenantARaw), map[string]any{"unknown": true}, http.StatusBadRequest, "invalid_request_body"},
		{"invalid_request: a run id outside the grammar", nil,
			http.MethodPost, runsPath(tenanttest.TenantARaw), map[string]any{"runId": "not-an-id"}, http.StatusBadRequest, "invalid_request"},
		{"invalid_request: a path run id outside the grammar", nil,
			http.MethodGet, runsPath(tenanttest.TenantARaw) + "/not-an-id", nil, http.StatusBadRequest, "invalid_request"},
		{"invalid_request: a proposal id outside the grammar", nil,
			http.MethodPost, proposalsPath(tenanttest.TenantARaw), withField(proposalBody(""), "proposalId", "nope"), http.StatusBadRequest, "invalid_request"},
		{"invalid_request: a path proposal id outside the grammar", nil,
			http.MethodPost, proposalsPath(tenanttest.TenantARaw) + "/nope/confirmation", nil, http.StatusBadRequest, "invalid_request"},
		{"invalid_threshold: above 16 bits", nil,
			http.MethodPost, runsPath(tenanttest.TenantARaw), map[string]any{"thresholdBits": 17}, http.StatusUnprocessableEntity, "invalid_threshold"},
		{"invalid_threshold: below zero", nil,
			http.MethodPost, runsPath(tenanttest.TenantARaw), map[string]any{"thresholdBits": -1}, http.StatusUnprocessableEntity, "invalid_threshold"},
		{"run_already_exists", func(r *rig) { r.startRun(tenanttest.TenantARaw, map[string]any{"runId": namedRun}) },
			http.MethodPost, runsPath(tenanttest.TenantARaw), map[string]any{"runId": namedRun}, http.StatusConflict, "run_already_exists"},
		{"run_not_found", nil,
			http.MethodGet, runsPath(tenanttest.TenantARaw) + "/" + unknownRun, nil, http.StatusNotFound, "run_not_found"},
		{"proposal_not_found: confirmation", nil,
			http.MethodPost, proposalsPath(tenanttest.TenantARaw) + "/" + unknownDcl + "/confirmation", nil, http.StatusNotFound, "proposal_not_found"},
		{"proposal_not_found: rejection", nil,
			http.MethodPost, proposalsPath(tenanttest.TenantARaw) + "/" + unknownDcl + "/rejection", nil, http.StatusNotFound, "proposal_not_found"},
		{"proposal_already_exists", func(r *rig) { r.propose(tenanttest.TenantARaw, proposalBody(namedProposal)) },
			http.MethodPost, proposalsPath(tenanttest.TenantARaw), proposalBody(namedProposal), http.StatusConflict, "proposal_already_exists"},
		{"version_conflict: a proposal already answered", func(r *rig) {
			r.propose(tenanttest.TenantARaw, proposalBody(namedProposal))
			resp, raw := r.do(http.MethodPost, proposalsPath(tenanttest.TenantARaw)+"/"+namedProposal+"/rejection", nil)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("first answer: %d %s", resp.StatusCode, raw)
			}
		}, http.MethodPost, proposalsPath(tenanttest.TenantARaw) + "/" + namedProposal + "/confirmation", nil, http.StatusConflict, "version_conflict"},
		{"invalid_member: one article named twice", nil,
			http.MethodPost, proposalsPath(tenanttest.TenantARaw), withField(proposalBody(""), "rightId", articleOldest), http.StatusUnprocessableEntity, "invalid_member"},
		{"invalid_member: a revision of zero", nil,
			http.MethodPost, proposalsPath(tenanttest.TenantARaw), withField(proposalBody(""), "leftRevision", 0), http.StatusUnprocessableEntity, "invalid_member"},
		{"invalid_member: an id outside the grammar", nil,
			http.MethodPost, proposalsPath(tenanttest.TenantARaw), withField(proposalBody(""), "rightId", "art_x"), http.StatusUnprocessableEntity, "invalid_member"},
		{"model_may_not_decide: a proposal with no model", nil,
			http.MethodPost, proposalsPath(tenanttest.TenantARaw), withField(proposalBody(""), "model", ""), http.StatusUnprocessableEntity, "model_may_not_decide"},
		{"refused: the candidate source was unreadable", func(r *rig) { r.store.fail(errors.New("the projection is unreadable"), nil) },
			http.MethodPost, runsPath(tenanttest.TenantARaw), map[string]any{}, http.StatusServiceUnavailable, "refused"},
		{"refused: the decisions could not be stored", func(r *rig) { r.store.fail(nil, errors.New("the table is on fire")) },
			http.MethodPost, runsPath(tenanttest.TenantARaw), map[string]any{}, http.StatusServiceUnavailable, "refused"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			if tc.setup != nil {
				tc.setup(r)
			}
			resp, raw := r.do(tc.method, tc.path, tc.body)
			expectRefusal(t, resp, raw, tc.wantStatus, tc.wantCode)
		})
	}
}

func withField(body map[string]any, field string, value any) map[string]any {
	body[field] = value
	return body
}

func TestAFailedPassIsRefusedYetReadableByItsNamedId(t *testing.T) {
	r := newRig(t)
	r.store.fail(errors.New("the projection is unreadable"), nil)

	resp, raw := r.do(http.MethodPost, runsPath(tenanttest.TenantARaw), map[string]any{"runId": namedRun})
	expectRefusal(t, resp, raw, http.StatusServiceUnavailable, "refused")
	if strings.Contains(string(raw), namedRun) {
		t.Errorf("the refusal carries the run id: %s", raw)
	}

	// The pass was recorded FAILED and decided nothing; the client that named
	// the id can read that.
	resp, raw = r.do(http.MethodGet, runsPath(tenanttest.TenantARaw)+"/"+namedRun, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	var out map[string]any
	mustJSON(t, raw, &out)
	if out["state"] != "FAILED" || out["clusterCount"].(float64) != 0 || out["duplicateCount"].(float64) != 0 {
		t.Errorf("failed pass = %v", out)
	}
}

// A refusal says what happened, never why, and never repeats the input. The
// cause and the tenant go to the log; the input goes nowhere.
func TestRefusalsCarryNoInternalDetail(t *testing.T) {
	r := newRig(t)
	secret := "drn_deadbeefcafe8vn5htgpr61z"
	resp, raw := r.do(http.MethodGet, runsPath(tenanttest.TenantARaw)+"/"+secret, nil)
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status %d", resp.StatusCode)
	}
	for _, leak := range []string{"deadbeef", "TENANT#", "dedup_", "scope", "grammar"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("refusal leaks %q: %s", leak, raw)
		}
	}
	if nosniff := resp.Header.Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q", nosniff)
	}

	rationale := "RATIONALE-7731-NEVER-LOGGED"
	resp, raw = r.do(http.MethodPost, proposalsPath(tenanttest.TenantARaw),
		withField(withField(proposalBody(""), "model", ""), "rationale", rationale))
	expectRefusal(t, resp, raw, http.StatusUnprocessableEntity, "model_may_not_decide")
	logged := r.logs.String()
	if strings.Contains(string(raw), rationale) || strings.Contains(logged, rationale) {
		t.Errorf("the model's text reached a response or the log: %s / %s", raw, logged)
	}
	if !strings.Contains(logged, `"errorCode":"model_may_not_decide"`) || !strings.Contains(logged, `"tenantId":"`+tenanttest.TenantARaw+`"`) {
		t.Errorf("the log does not carry the code and the tenant as attributes: %s", logged)
	}
	if !strings.Contains(logged, `"route":"POST /v1/tenants/{tenantId}/merge-proposals"`) {
		t.Errorf("the log does not carry the route pattern: %s", logged)
	}
}
