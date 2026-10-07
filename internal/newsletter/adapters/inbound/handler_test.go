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
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The HTTP adapter over the real use cases, against an in-test store that
// implements the application's two ports. The store lives here rather than
// being the outbound adapter because an inbound adapter's tests may not import
// its sibling: the layer table forbids it for shipped code and the analyzer
// reads test files under the same rule.

// Fixture identifiers. Every one matches the opaque grammar, and the newsletter
// id is shared between the two tenants on purpose.
const (
	articleOne   = tenanttest.SharedAggregateId
	articleTwo   = "art_7h3k9m2q4x8vn5btgpr61z"
	articleThree = "art_9c4d6f8g2h3j5k7m1n2p4q"

	namedNewsletter   = "nws_2m9q4x7k3b8vn5htgpr61z"
	unknownNewsletter = "nws_7h3k9m2q4x8vn5btgpr61z"

	firstBody  = "EV Weekly: the corridor opens in March."
	secondBody = "EV Weekly: the corridor opens in March, with forty bays."
)

// --- transport stubs -------------------------------------------------------------

// stubPrincipals stands in for the token verifier. It returns whatever the test
// configured, so the handler's own checks are what is under test.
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

// memStore keeps documents, their versions and bodies per scope. Its refusals
// mirror the outbound adapter's: a missing row is not found, a second create is
// already-exists, and a stale save is a version conflict. Load hands back a
// rehydrated copy, so a use case that mutates what it loaded cannot move the
// stored version before Save compares it; versions are kept apart from the
// document, as the outbound adapter keeps them.
type memStore struct {
	mu       sync.Mutex
	docs     map[string]*domain.NewsletterDocument
	versions map[string]domain.Version
	bodies   map[string][]byte
	facts    map[string]int
	listErr  error
	putErr   error
}

func newMemStore() *memStore {
	return &memStore{
		docs: map[string]*domain.NewsletterDocument{}, versions: map[string]domain.Version{},
		bodies: map[string][]byte{}, facts: map[string]int{},
	}
}

func versionKey(scope sk.DataScope, id string, number uint64) string {
	return storeKey(scope, id) + "|" + strconv.FormatUint(number, 10)
}

// keepVersions stores the versions a document created. The caller holds the
// lock.
func (m *memStore) keepVersions(scope sk.DataScope, doc *domain.NewsletterDocument) {
	for _, v := range doc.NewVersions() {
		m.versions[versionKey(scope, doc.Id().String(), v.Number())] = v
	}
}

func storeKey(scope sk.DataScope, id string) string { return scope.String() + "|" + id }

func refusal(code application.Code, detail string) error {
	return &application.Error{Code: code, Detail: detail}
}

func copyOf(d *domain.NewsletterDocument) (*domain.NewsletterDocument, error) {
	return domain.Rehydrate(d.Scope(), d.Id(), d.Title(), d.State(), d.Latest(), d.Approval(),
		d.SentAt(), d.Version(), d.CreatedAt(), d.UpdatedAt())
}

func (m *memStore) Load(_ context.Context, scope sk.DataScope, id domain.NewsletterId) (*domain.NewsletterDocument, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	stored, ok := m.docs[storeKey(scope, id.String())]
	if !ok {
		return nil, refusal(application.CodeNotFound, "no newsletter with that id in this scope")
	}
	return copyOf(stored)
}

func (m *memStore) LoadVersion(_ context.Context, scope sk.DataScope, id domain.NewsletterId, number uint64) (domain.Version, error) {
	if err := scope.Validate(); err != nil {
		return domain.Version{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.versions[versionKey(scope, id.String(), number)]
	if !ok {
		return domain.Version{}, refusal(application.CodeNotFound, "no newsletter version with that id in this scope")
	}
	return v, nil
}

func (m *memStore) Create(_ context.Context, scope sk.DataScope, _ sk.Epochs, doc *domain.NewsletterDocument, events []domain.Event) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := storeKey(scope, doc.Id().String())
	if _, exists := m.docs[key]; exists {
		return refusal(application.CodeAlreadyExists, "a newsletter with that id already exists in this scope")
	}
	stored, err := copyOf(doc)
	if err != nil {
		return err
	}
	m.docs[key] = stored
	m.keepVersions(scope, doc)
	m.facts[scope.String()] += len(events)
	return nil
}

func (m *memStore) Save(_ context.Context, scope sk.DataScope, _ sk.Epochs, doc *domain.NewsletterDocument, expected uint64, events []domain.Event) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := storeKey(scope, doc.Id().String())
	existing, ok := m.docs[key]
	if !ok {
		return refusal(application.CodeNotFound, "no newsletter with that id in this scope")
	}
	if existing.Version() != expected {
		return refusal(application.CodeVersionConflict, "the stored newsletter moved on since it was read")
	}
	stored, err := copyOf(doc)
	if err != nil {
		return err
	}
	m.docs[key] = stored
	m.keepVersions(scope, doc)
	m.facts[scope.String()] += len(events)
	return nil
}

func (m *memStore) List(_ context.Context, scope sk.DataScope, page application.PageRequest) (application.DocumentPage, error) {
	if err := scope.Validate(); err != nil {
		return application.DocumentPage{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.listErr != nil {
		return application.DocumentPage{}, m.listErr
	}
	prefix := scope.String() + "|"
	ids := make([]string, 0)
	for key, d := range m.docs {
		if strings.HasPrefix(key, prefix) && d.Id().String() > page.Cursor {
			ids = append(ids, d.Id().String())
		}
	}
	sort.Strings(ids)
	out := application.DocumentPage{Items: []application.DocumentSummary{}}
	for _, id := range ids {
		if len(out.Items) == page.Limit {
			out.NextCursor = ids[len(out.Items)-1]
			break
		}
		d := m.docs[prefix+id]
		out.Items = append(out.Items, application.DocumentSummary{
			Id: id, Title: d.Title().String(), State: d.State().String(),
			LatestVersion: d.Latest().Number(), VersionCount: d.VersionCount(),
			ApprovedBy: d.Approval().ApprovedBy(), Version: d.Version(),
		})
	}
	return out, nil
}

func (m *memStore) Put(_ context.Context, scope sk.DataScope, hash sk.ContentHash, body []byte) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.putErr != nil {
		return m.putErr
	}
	m.bodies[storeKey(scope, hash.String())] = append([]byte{}, body...)
	return nil
}

func (m *memStore) Get(_ context.Context, scope sk.DataScope, hash sk.ContentHash) ([]byte, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	body, ok := m.bodies[storeKey(scope, hash.String())]
	if !ok {
		return nil, refusal(application.CodeNotFound, "no newsletter body with that hash in this scope")
	}
	return append([]byte{}, body...), nil
}

// documents counts the rows one scope holds; committed counts the facts written
// with them. Both are what an isolation test reads to prove where a write landed.
func (m *memStore) documents(scope sk.DataScope) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for key := range m.docs {
		if strings.HasPrefix(key, scope.String()+"|") {
			n++
		}
	}
	return n
}

func (m *memStore) committed(scope sk.DataScope) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.facts[scope.String()]
}

func (m *memStore) failList(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.listErr = err
}

func (m *memStore) failPut(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.putErr = err
}

// --- the rig ------------------------------------------------------------------------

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

func newRig(t *testing.T) *rig { return newRigWithBodyBound(t, 0) }

func newRigWithBodyBound(t *testing.T, maxBodyBytes int64) *rig {
	t.Helper()
	p := tenanttest.Paired(t)
	store := newMemStore()
	clock := sk.NewFixedClock(p.Now)
	svc, err := application.NewService(store, store, clock, p.Ids)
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
		MaxBodyBytes: maxBodyBytes,
		Logger:       slog.New(slog.NewJSONHandler(logs, nil)),
	})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	server := httptest.NewServer(handler.Routes())
	t.Cleanup(server.Close)
	return &rig{t: t, server: server, principals: principals, admission: admission, clock: clock, pair: p, store: store, svc: svc, logs: logs}
}

// do sends one request. A string body is sent verbatim so malformed JSON can
// be exercised; anything else is marshalled.
func (r *rig) do(method, path string, body any, headers ...[2]string) (*http.Response, []byte) {
	r.t.Helper()
	var reader io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		reader = strings.NewReader(b)
	default:
		raw, err := json.Marshal(b)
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

func (r *rig) base(tenant string) string { return "/v1/tenants/" + tenant + "/newsletters" }

func itemBodies(ids ...string) []map[string]any {
	out := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		out = append(out, map[string]any{"articleId": id, "revision": 1})
	}
	return out
}

// create seeds one document for a tenant, optionally under a named id.
func (r *rig) create(tenant, id string) documentOut {
	r.t.Helper()
	resp, raw := r.do(http.MethodPost, r.base(tenant), map[string]any{
		"newsletterId": id, "title": "EV Weekly, issue 12", "body": firstBody, "items": itemBodies(articleOne, articleTwo),
	})
	if resp.StatusCode != http.StatusCreated {
		r.t.Fatalf("create: status %d body %s", resp.StatusCode, raw)
	}
	var out documentOut
	mustJSON(r.t, raw, &out)
	return out
}

// approveLatest reads the latest version and approves exactly what it read.
func (r *rig) approveLatest(tenant string, doc documentOut) documentOut {
	r.t.Helper()
	path := r.base(tenant) + "/" + doc.NewsletterId
	resp, raw := r.do(http.MethodGet, path+"/versions/"+itoa(doc.LatestVersion), nil)
	if resp.StatusCode != http.StatusOK {
		r.t.Fatalf("read latest: %d %s", resp.StatusCode, raw)
	}
	var version versionOut
	mustJSON(r.t, raw, &version)
	items := make([]map[string]any, 0, len(version.Items))
	for _, item := range version.Items {
		items = append(items, map[string]any{"articleId": item.ArticleId, "revision": item.Revision})
	}
	resp, raw = r.do(http.MethodPost, path+"/approval", map[string]any{
		"expectedVersion": doc.Version, "versionNumber": version.Number, "contentHash": version.ContentHash, "items": items,
	})
	if resp.StatusCode != http.StatusOK {
		r.t.Fatalf("approve: %d %s", resp.StatusCode, raw)
	}
	var out documentOut
	mustJSON(r.t, raw, &out)
	return out
}

func (r *rig) markSent(tenant string, doc documentOut) documentOut {
	r.t.Helper()
	resp, raw := r.do(http.MethodPost, r.base(tenant)+"/"+doc.NewsletterId+"/sending", map[string]any{"expectedVersion": doc.Version})
	if resp.StatusCode != http.StatusOK {
		r.t.Fatalf("sending: %d %s", resp.StatusCode, raw)
	}
	var out documentOut
	mustJSON(r.t, raw, &out)
	return out
}

// --- wire shapes as a client reads them ----------------------------------------------

type documentOut struct {
	NewsletterId    string `json:"newsletterId"`
	Title           string `json:"title"`
	State           string `json:"state"`
	LatestVersion   uint64 `json:"latestVersion"`
	LatestHash      string `json:"latestHash"`
	VersionCount    int    `json:"versionCount"`
	ApprovedVersion uint64 `json:"approvedVersion"`
	ApprovedBy      string `json:"approvedBy"`
	Version         uint64 `json:"version"`
}

type itemOut struct {
	ArticleId string `json:"articleId"`
	Revision  uint64 `json:"revision"`
}

type versionOut struct {
	Number      uint64    `json:"number"`
	ContentHash string    `json:"contentHash"`
	Items       []itemOut `json:"items"`
	Actor       string    `json:"actor"`
	Model       string    `json:"model"`
	ByModel     bool      `json:"byModel"`
	DerivedFrom uint64    `json:"derivedFrom"`
	Body        string    `json:"body"`
}

type summaryOut struct {
	NewsletterId  string `json:"newsletterId"`
	Title         string `json:"title"`
	State         string `json:"state"`
	LatestVersion uint64 `json:"latestVersion"`
	VersionCount  int    `json:"versionCount"`
	ApprovedBy    string `json:"approvedBy"`
	Version       uint64 `json:"version"`
}

type listOut struct {
	Items      []summaryOut `json:"items"`
	NextCursor string       `json:"nextCursor"`
}

var (
	documentKeys = []string{"approvedBy", "approvedVersion", "latestHash", "latestVersion", "newsletterId", "state", "title", "version", "versionCount"}
	versionKeys  = []string{"actor", "body", "byModel", "contentHash", "derivedFrom", "items", "model", "number"}
	summaryKeys  = []string{"approvedBy", "latestVersion", "newsletterId", "state", "title", "version", "versionCount"}
	problemKeys  = []string{"code", "message"}
)

func hashOf(body string) string { return sk.ContentHashOf([]byte(body)).String() }

func itoa(n uint64) string { return strconv.FormatUint(n, 10) }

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

// keysOf returns the sorted top-level keys of a JSON object, so a test can say
// the wire shape is closed rather than merely that the fields it knows exist.
func keysOf(t *testing.T, raw []byte) []string {
	t.Helper()
	var m map[string]json.RawMessage
	mustJSON(t, raw, &m)
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sameKeys(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func expectRefusal(t *testing.T, resp *http.Response, raw []byte, wantStatus int, wantCode string) {
	t.Helper()
	if resp.StatusCode != wantStatus {
		t.Fatalf("status %d, want %d (%s)", resp.StatusCode, wantStatus, raw)
	}
	if code := problemCode(t, raw); code != wantCode {
		t.Fatalf("code = %q, want %q (%s)", code, wantCode, raw)
	}
	if keys := keysOf(t, raw); !sameKeys(keys, problemKeys) {
		t.Errorf("a refusal carries %v, want exactly %v", keys, problemKeys)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q on a refusal, want no-store", cc)
	}
}

// --- the routes -------------------------------------------------------------------------

// TestTheLifecycleAnswersTheDesignedStatusesAndShapes walks one document from
// draft to archive through every route, checking each answer's status, its
// closed key set and the values the design names.
func TestTheLifecycleAnswersTheDesignedStatusesAndShapes(t *testing.T) {
	r := newRig(t)
	base := r.base(tenanttest.TenantARaw)

	// newsletters.create: 201, a document and its version 1 in one call.
	resp, raw := r.do(http.MethodPost, base, map[string]any{
		"title": "  EV Weekly, issue 12  ", "body": firstBody, "items": itemBodies(articleOne, articleTwo),
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create: %d %s", resp.StatusCode, raw)
	}
	if keys := keysOf(t, raw); !sameKeys(keys, documentKeys) {
		t.Errorf("create answered %v, want %v", keys, documentKeys)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q on success, want no-store", cc)
	}
	var created documentOut
	mustJSON(t, raw, &created)
	if _, err := domain.ParseNewsletterId(created.NewsletterId); err != nil {
		t.Errorf("newsletterId %q is not in the nws_ grammar", created.NewsletterId)
	}
	want := documentOut{
		NewsletterId: created.NewsletterId, Title: "EV Weekly, issue 12", State: "DRAFT",
		LatestVersion: 1, LatestHash: hashOf(firstBody), VersionCount: 1, ApprovedVersion: 0, ApprovedBy: "", Version: 1,
	}
	if created != want {
		t.Fatalf("created = %+v, want %+v", created, want)
	}
	if asked := r.admission.questions(); len(asked) != 1 || asked[0] != tenanttest.TenantARaw {
		t.Errorf("admission was asked about %v", asked)
	}
	id := created.NewsletterId
	doc := base + "/" + id

	// newsletters.list: 200, summaries without bodies, no cursor on a short page.
	resp, raw = r.do(http.MethodGet, base, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list: %d %s", resp.StatusCode, raw)
	}
	var page listOut
	mustJSON(t, raw, &page)
	if len(page.Items) != 1 || page.NextCursor != "" {
		t.Fatalf("page = %+v", page)
	}
	if got, want := page.Items[0], (summaryOut{NewsletterId: id, Title: "EV Weekly, issue 12", State: "DRAFT", LatestVersion: 1, VersionCount: 1, Version: 1}); got != want {
		t.Errorf("summary = %+v, want %+v", got, want)
	}
	if strings.Contains(string(raw), "nextCursor") {
		t.Error("a page that was not full still carries nextCursor")
	}
	if strings.Contains(string(raw), "corridor") {
		t.Error("the listing returned a body")
	}
	var rawPage struct {
		Items []json.RawMessage `json:"items"`
	}
	mustJSON(t, raw, &rawPage)
	if keys := keysOf(t, rawPage.Items[0]); !sameKeys(keys, summaryKeys) {
		t.Errorf("summary carries %v, want %v", keys, summaryKeys)
	}

	// newsletters.get: 200, the same shape as the command answers.
	resp, raw = r.do(http.MethodGet, doc, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get: %d %s", resp.StatusCode, raw)
	}
	if keys := keysOf(t, raw); !sameKeys(keys, documentKeys) {
		t.Errorf("get answered %v, want %v", keys, documentKeys)
	}
	var read documentOut
	mustJSON(t, raw, &read)
	if read != created {
		t.Errorf("get = %+v, want %+v", read, created)
	}

	// newsletters.create-version: 201, every edit is a new version.
	resp, raw = r.do(http.MethodPost, doc+"/versions", map[string]any{
		"expectedVersion": 1, "body": secondBody, "items": itemBodies(articleOne, articleTwo, articleThree),
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create-version: %d %s", resp.StatusCode, raw)
	}
	var revised documentOut
	mustJSON(t, raw, &revised)
	want = documentOut{NewsletterId: id, Title: "EV Weekly, issue 12", State: "DRAFT", LatestVersion: 2, LatestHash: hashOf(secondBody), VersionCount: 2, Version: 2}
	if revised != want {
		t.Fatalf("revised = %+v, want %+v", revised, want)
	}

	// newsletters.versions.get: 200 with the body, re-hashed on the way out.
	resp, raw = r.do(http.MethodGet, doc+"/versions/2", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("versions.get: %d %s", resp.StatusCode, raw)
	}
	if keys := keysOf(t, raw); !sameKeys(keys, versionKeys) {
		t.Errorf("versions.get answered %v, want %v", keys, versionKeys)
	}
	var second versionOut
	mustJSON(t, raw, &second)
	if second.Number != 2 || second.ContentHash != hashOf(secondBody) || second.Body != secondBody ||
		second.Actor != tenanttest.SubjectA || second.Model != "" || second.ByModel || second.DerivedFrom != 0 {
		t.Fatalf("version 2 = %+v", second)
	}
	if len(second.Items) != 3 || second.Items[2] != (itemOut{ArticleId: articleThree, Revision: 1}) {
		t.Errorf("version 2 items = %+v", second.Items)
	}

	// newsletters.rollback: 201, a new version holding what version 1 held.
	resp, raw = r.do(http.MethodPost, doc+"/rollbacks", map[string]any{"expectedVersion": 2, "toVersion": 1})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("rollback: %d %s", resp.StatusCode, raw)
	}
	var rolled documentOut
	mustJSON(t, raw, &rolled)
	want = documentOut{NewsletterId: id, Title: "EV Weekly, issue 12", State: "DRAFT", LatestVersion: 3, LatestHash: hashOf(firstBody), VersionCount: 3, Version: 3}
	if rolled != want {
		t.Fatalf("rolled = %+v, want %+v", rolled, want)
	}
	resp, raw = r.do(http.MethodGet, doc+"/versions/3", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("versions.get 3: %d %s", resp.StatusCode, raw)
	}
	var third versionOut
	mustJSON(t, raw, &third)
	if third.DerivedFrom != 1 || third.Body != firstBody || len(third.Items) != 2 {
		t.Fatalf("version 3 = %+v", third)
	}
	// History is never removed by a rollback.
	if resp, _ := r.do(http.MethodGet, doc+"/versions/2", nil); resp.StatusCode != http.StatusOK {
		t.Errorf("version 2 vanished after the rollback: %d", resp.StatusCode)
	}

	// newsletters.approve: 200, approving exactly what was read, items in any order.
	resp, raw = r.do(http.MethodPost, doc+"/approval", map[string]any{
		"expectedVersion": 3, "versionNumber": 3, "contentHash": third.ContentHash,
		"items": []map[string]any{
			{"articleId": third.Items[1].ArticleId, "revision": third.Items[1].Revision},
			{"articleId": third.Items[0].ArticleId, "revision": third.Items[0].Revision},
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("approve: %d %s", resp.StatusCode, raw)
	}
	var approved documentOut
	mustJSON(t, raw, &approved)
	want = documentOut{NewsletterId: id, Title: "EV Weekly, issue 12", State: "APPROVED", LatestVersion: 3, LatestHash: hashOf(firstBody), VersionCount: 3, ApprovedVersion: 3, ApprovedBy: tenanttest.SubjectA, Version: 4}
	if approved != want {
		t.Fatalf("approved = %+v, want %+v", approved, want)
	}

	// A second click from an unrefreshed page is a version conflict; only a
	// re-read reveals the transition is now illegal.
	resp, raw = r.do(http.MethodPost, doc+"/approval", map[string]any{
		"expectedVersion": 3, "versionNumber": 3, "contentHash": third.ContentHash, "items": itemBodies(articleOne, articleTwo),
	})
	expectRefusal(t, resp, raw, http.StatusConflict, "version_conflict")
	resp, raw = r.do(http.MethodPost, doc+"/approval", map[string]any{
		"expectedVersion": 4, "versionNumber": 3, "contentHash": third.ContentHash, "items": itemBodies(articleOne, articleTwo),
	})
	expectRefusal(t, resp, raw, http.StatusConflict, "illegal_transition")

	// newsletters.change-lifecycle (sending): 200, recorded as sent, nothing performed.
	resp, raw = r.do(http.MethodPost, doc+"/sending", map[string]any{"expectedVersion": 4})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sending: %d %s", resp.StatusCode, raw)
	}
	var sent documentOut
	mustJSON(t, raw, &sent)
	want.State, want.Version = "SENT", 5
	if sent != want {
		t.Fatalf("sent = %+v, want %+v", sent, want)
	}

	// newsletters.change-lifecycle (archival): 200, terminal.
	resp, raw = r.do(http.MethodPost, doc+"/archival", map[string]any{"expectedVersion": 5, "reason": "superseded by issue 13"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("archival: %d %s", resp.StatusCode, raw)
	}
	var archived documentOut
	mustJSON(t, raw, &archived)
	want.State, want.Version = "ARCHIVED", 6
	if archived != want {
		t.Fatalf("archived = %+v, want %+v", archived, want)
	}

	// Versions stay readable after archival, and the listing shows the state.
	if resp, _ := r.do(http.MethodGet, doc+"/versions/1", nil); resp.StatusCode != http.StatusOK {
		t.Errorf("version 1 unreadable after archival: %d", resp.StatusCode)
	}
	_, raw = r.do(http.MethodGet, base, nil)
	mustJSON(t, raw, &page)
	if len(page.Items) != 1 || page.Items[0].State != "ARCHIVED" || page.Items[0].ApprovedBy != tenanttest.SubjectA {
		t.Errorf("final listing = %+v", page)
	}
}

func TestANewVersionAfterApprovalReturnsToDraftAndDropsTheApproval(t *testing.T) {
	r := newRig(t)
	created := r.create(tenanttest.TenantARaw, "")
	approved := r.approveLatest(tenanttest.TenantARaw, created)
	if approved.State != "APPROVED" || approved.ApprovedVersion != 1 {
		t.Fatalf("approved = %+v", approved)
	}

	resp, raw := r.do(http.MethodPost, r.base(tenanttest.TenantARaw)+"/"+created.NewsletterId+"/versions", map[string]any{
		"expectedVersion": approved.Version, "body": secondBody, "items": itemBodies(articleOne),
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create-version: %d %s", resp.StatusCode, raw)
	}
	var out documentOut
	mustJSON(t, raw, &out)
	if out.State != "DRAFT" || out.ApprovedVersion != 0 || out.ApprovedBy != "" || out.LatestVersion != 2 {
		t.Fatalf("after a new version = %+v", out)
	}
}

func TestAModelWrittenVersionRecordsTheModelAndThePersonWhoAsked(t *testing.T) {
	r := newRig(t)
	base := r.base(tenanttest.TenantARaw)
	resp, raw := r.do(http.MethodPost, base, map[string]any{
		"title": "EV Weekly, issue 12", "body": firstBody, "items": itemBodies(articleOne), "model": "assembler-v1",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create: %d %s", resp.StatusCode, raw)
	}
	var created documentOut
	mustJSON(t, raw, &created)

	resp, raw = r.do(http.MethodGet, base+"/"+created.NewsletterId+"/versions/1", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("versions.get: %d %s", resp.StatusCode, raw)
	}
	var version versionOut
	mustJSON(t, raw, &version)
	if !version.ByModel || version.Model != "assembler-v1" || version.Actor != tenanttest.SubjectA {
		t.Fatalf("version = %+v, want byModel with the admitted subject as the asker", version)
	}
}

func TestListPagesInIdOrderAndClampsTheLimit(t *testing.T) {
	r := newRig(t)
	base := r.base(tenanttest.TenantARaw)
	ids := []string{"nws_0000000000000000000001", "nws_0000000000000000000002", "nws_0000000000000000000003"}
	for _, id := range ids {
		r.create(tenanttest.TenantARaw, id)
	}

	resp, raw := r.do(http.MethodGet, base+"?limit=2", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list: %d %s", resp.StatusCode, raw)
	}
	var first listOut
	mustJSON(t, raw, &first)
	if len(first.Items) != 2 || first.Items[0].NewsletterId != ids[0] || first.Items[1].NewsletterId != ids[1] || first.NextCursor == "" {
		t.Fatalf("first page = %+v", first)
	}

	resp, raw = r.do(http.MethodGet, base+"?limit=2&cursor="+first.NextCursor, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list: %d %s", resp.StatusCode, raw)
	}
	var second listOut
	mustJSON(t, raw, &second)
	if len(second.Items) != 1 || second.Items[0].NewsletterId != ids[2] || second.NextCursor != "" {
		t.Fatalf("second page = %+v", second)
	}

	for _, limit := range []string{"", "0", "-3", "abc", "1000"} {
		resp, raw := r.do(http.MethodGet, base+"?limit="+limit, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("limit %q: %d %s", limit, resp.StatusCode, raw)
		}
		var page listOut
		mustJSON(t, raw, &page)
		if len(page.Items) != 3 || page.NextCursor != "" {
			t.Errorf("limit %q: page = %+v, want all three and no cursor", limit, page)
		}
	}
}

// --- decoding -----------------------------------------------------------------------------

func TestRequestBodiesAreStrictAndBounded(t *testing.T) {
	r := newRig(t)
	created := r.create(tenanttest.TenantARaw, namedNewsletter)
	base := r.base(tenanttest.TenantARaw)
	doc := base + "/" + created.NewsletterId

	valid := map[string]map[string]any{
		"create":         {"title": "t", "body": firstBody, "items": itemBodies(articleOne)},
		"create-version": {"expectedVersion": 1, "body": secondBody, "items": itemBodies(articleOne)},
		"rollback":       {"expectedVersion": 1, "toVersion": 1},
		"approve":        {"expectedVersion": 1, "versionNumber": 1, "contentHash": created.LatestHash, "items": itemBodies(articleOne, articleTwo)},
		"sending":        {"expectedVersion": 1},
		"archival":       {"expectedVersion": 1, "reason": "r"},
	}
	paths := map[string]string{
		"create": base, "create-version": doc + "/versions", "rollback": doc + "/rollbacks",
		"approve": doc + "/approval", "sending": doc + "/sending", "archival": doc + "/archival",
	}
	for name, body := range valid {
		t.Run("unknown field on "+name, func(t *testing.T) {
			withExtra := map[string]any{}
			for k, v := range body {
				withExtra[k] = v
			}
			withExtra["actorId"] = "somebody-else"
			resp, raw := r.do(http.MethodPost, paths[name], withExtra)
			expectRefusal(t, resp, raw, http.StatusBadRequest, "invalid_request_body")
		})
	}

	cases := []struct {
		name       string
		path       string
		body       any
		wantStatus int
		wantCode   string
	}{
		{"malformed json", doc + "/sending", `{"expectedVersion":`, http.StatusBadRequest, "invalid_request_body"},
		{"empty body", doc + "/sending", "", http.StatusBadRequest, "invalid_request_body"},
		{"two documents", doc + "/sending", `{"expectedVersion":1}{"expectedVersion":1}`, http.StatusBadRequest, "invalid_request_body"},
		{"wrong type", doc + "/sending", `{"expectedVersion":"one"}`, http.StatusBadRequest, "invalid_request_body"},
		{"unknown field inside an item", doc + "/versions", map[string]any{
			"expectedVersion": 1, "body": secondBody, "items": []map[string]any{{"articleId": articleOne, "revision": 1, "tenantId": tenanttest.TenantBRaw}},
		}, http.StatusBadRequest, "invalid_request_body"},
		{"a version body over its own bound", base, map[string]any{
			"title": "t", "body": strings.Repeat("a", application.MaxBodyBytes+1), "items": itemBodies(articleOne),
		}, http.StatusBadRequest, "invalid_request"},
		{"a version body at its bound", base, map[string]any{
			"title": "t", "body": strings.Repeat("a", application.MaxBodyBytes), "items": itemBodies(articleOne),
		}, http.StatusCreated, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, raw := r.do(http.MethodPost, tc.path, tc.body)
			if tc.wantCode == "" {
				if resp.StatusCode != tc.wantStatus {
					t.Fatalf("status %d, want %d (%s)", resp.StatusCode, tc.wantStatus, raw)
				}
				return
			}
			expectRefusal(t, resp, raw, tc.wantStatus, tc.wantCode)
		})
	}

	// Over the request bound the answer is 413 with the same code.
	bounded := newRigWithBodyBound(t, 4<<10)
	resp, raw := bounded.do(http.MethodPost, bounded.base(tenanttest.TenantARaw), map[string]any{
		"title": "t", "body": strings.Repeat("a", 8<<10), "items": itemBodies(articleOne),
	})
	expectRefusal(t, resp, raw, http.StatusRequestEntityTooLarge, "invalid_request_body")
	if bounded.store.documents(bounded.pair.A.Scope) != 0 {
		t.Error("an oversized request still stored a document")
	}
}

// --- the refusal set ----------------------------------------------------------------------

func TestRefusalsMapToStableCodes(t *testing.T) {
	r := newRig(t)
	created := r.create(tenanttest.TenantARaw, namedNewsletter)
	base := r.base(tenanttest.TenantARaw)
	doc := base + "/" + created.NewsletterId
	otherHash := hashOf("not what was stored")

	cases := []struct {
		name       string
		method     string
		path       string
		body       any
		wantStatus int
		wantCode   string
	}{
		{"unknown newsletter", http.MethodGet, base + "/" + unknownNewsletter, nil, http.StatusNotFound, "newsletter_not_found"},
		{"unknown newsletter on a command", http.MethodPost, base + "/" + unknownNewsletter + "/sending", map[string]any{"expectedVersion": 1}, http.StatusNotFound, "newsletter_not_found"},
		{"malformed newsletter id", http.MethodGet, base + "/nws_short", nil, http.StatusBadRequest, "invalid_request"},
		{"malformed newsletter id on a command", http.MethodPost, base + "/issue-12/archival", map[string]any{"expectedVersion": 1}, http.StatusBadRequest, "invalid_request"},
		{"version that does not exist", http.MethodGet, doc + "/versions/99", nil, http.StatusNotFound, "invalid_version"},
		{"version zero", http.MethodGet, doc + "/versions/0", nil, http.StatusNotFound, "invalid_version"},
		{"non-numeric version", http.MethodGet, doc + "/versions/latest", nil, http.StatusNotFound, "invalid_version"},
		{"signed version", http.MethodGet, doc + "/versions/+1", nil, http.StatusNotFound, "invalid_version"},
		{"version of an unknown newsletter", http.MethodGet, base + "/" + unknownNewsletter + "/versions/1", nil, http.StatusNotFound, "newsletter_not_found"},
		{"stale expected version", http.MethodPost, doc + "/versions", map[string]any{"expectedVersion": 99, "body": secondBody, "items": itemBodies(articleOne)}, http.StatusConflict, "version_conflict"},
		{"no items", http.MethodPost, doc + "/versions", map[string]any{"expectedVersion": 1, "body": secondBody, "items": []map[string]any{}}, http.StatusBadRequest, "invalid_request"},
		{"an article twice", http.MethodPost, doc + "/versions", map[string]any{"expectedVersion": 1, "body": secondBody, "items": itemBodies(articleOne, articleOne)}, http.StatusBadRequest, "invalid_request"},
		{"empty version body", http.MethodPost, doc + "/versions", map[string]any{"expectedVersion": 1, "body": "", "items": itemBodies(articleOne)}, http.StatusBadRequest, "invalid_request"},
		{"item at revision zero", http.MethodPost, doc + "/versions", map[string]any{"expectedVersion": 1, "body": secondBody, "items": []map[string]any{{"articleId": articleOne, "revision": 0}}}, http.StatusBadRequest, "invalid_request"},
		{"item that is not an article", http.MethodPost, doc + "/versions", map[string]any{"expectedVersion": 1, "body": secondBody, "items": itemBodies(namedNewsletter)}, http.StatusBadRequest, "invalid_request"},
		{"blank title", http.MethodPost, base, map[string]any{"title": "   ", "body": firstBody, "items": itemBodies(articleOne)}, http.StatusBadRequest, "invalid_request"},
		{"multi-line title", http.MethodPost, base, map[string]any{"title": "EV\nWeekly", "body": firstBody, "items": itemBodies(articleOne)}, http.StatusBadRequest, "invalid_request"},
		{"malformed caller-supplied id", http.MethodPost, base, map[string]any{"newsletterId": "issue-12", "title": "t", "body": firstBody, "items": itemBodies(articleOne)}, http.StatusBadRequest, "invalid_request"},
		{"newsletter id already taken", http.MethodPost, base, map[string]any{"newsletterId": namedNewsletter, "title": "t", "body": firstBody, "items": itemBodies(articleOne)}, http.StatusConflict, "newsletter_already_exists"},
		{"rollback to the latest", http.MethodPost, doc + "/rollbacks", map[string]any{"expectedVersion": 1, "toVersion": 1}, http.StatusUnprocessableEntity, "invalid_version"},
		{"rollback to a version that does not exist", http.MethodPost, doc + "/rollbacks", map[string]any{"expectedVersion": 1, "toVersion": 5}, http.StatusUnprocessableEntity, "invalid_version"},
		{"rollback to version zero", http.MethodPost, doc + "/rollbacks", map[string]any{"expectedVersion": 1, "toVersion": 0}, http.StatusUnprocessableEntity, "invalid_version"},
		{"approve with the wrong hash", http.MethodPost, doc + "/approval", map[string]any{"expectedVersion": 1, "versionNumber": 1, "contentHash": otherHash, "items": itemBodies(articleOne, articleTwo)}, http.StatusConflict, "approval_stale"},
		{"approve with different items", http.MethodPost, doc + "/approval", map[string]any{"expectedVersion": 1, "versionNumber": 1, "contentHash": created.LatestHash, "items": itemBodies(articleOne)}, http.StatusConflict, "approval_stale"},
		{"approve with a malformed hash", http.MethodPost, doc + "/approval", map[string]any{"expectedVersion": 1, "versionNumber": 1, "contentHash": "sha1:abc", "items": itemBodies(articleOne, articleTwo)}, http.StatusBadRequest, "invalid_request"},
		{"approve a version that does not exist", http.MethodPost, doc + "/approval", map[string]any{"expectedVersion": 1, "versionNumber": 7, "contentHash": created.LatestHash, "items": itemBodies(articleOne, articleTwo)}, http.StatusUnprocessableEntity, "invalid_version"},
		{"record a draft as sent", http.MethodPost, doc + "/sending", map[string]any{"expectedVersion": 1}, http.StatusConflict, "illegal_transition"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, raw := r.do(tc.method, tc.path, tc.body)
			expectRefusal(t, resp, raw, tc.wantStatus, tc.wantCode)
		})
	}

	// None of the refusals above moved the document.
	resp, raw := r.do(http.MethodGet, doc, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get: %d %s", resp.StatusCode, raw)
	}
	var after documentOut
	mustJSON(t, raw, &after)
	if after != created {
		t.Errorf("a refused command changed the document: %+v", after)
	}
}

func TestASentOrArchivedNewsletterRefusesWhatItsStateForbids(t *testing.T) {
	r := newRig(t)
	created := r.create(tenanttest.TenantARaw, "")
	base := r.base(tenanttest.TenantARaw)
	doc := base + "/" + created.NewsletterId
	sent := r.markSent(tenanttest.TenantARaw, r.approveLatest(tenanttest.TenantARaw, created))
	if sent.State != "SENT" {
		t.Fatalf("sent = %+v", sent)
	}

	afterSend := []struct {
		name     string
		path     string
		body     map[string]any
		wantCode string
	}{
		{"a new version", doc + "/versions", map[string]any{"expectedVersion": sent.Version, "body": secondBody, "items": itemBodies(articleOne)}, "version_immutable"},
		{"a rollback", doc + "/rollbacks", map[string]any{"expectedVersion": sent.Version, "toVersion": 1}, "version_immutable"},
		{"another approval", doc + "/approval", map[string]any{"expectedVersion": sent.Version, "versionNumber": 1, "contentHash": created.LatestHash, "items": itemBodies(articleOne, articleTwo)}, "illegal_transition"},
		{"a second send", doc + "/sending", map[string]any{"expectedVersion": sent.Version}, "illegal_transition"},
	}
	for _, tc := range afterSend {
		t.Run("after send, "+tc.name, func(t *testing.T) {
			resp, raw := r.do(http.MethodPost, tc.path, tc.body)
			expectRefusal(t, resp, raw, http.StatusConflict, tc.wantCode)
		})
	}

	resp, raw := r.do(http.MethodPost, doc+"/archival", map[string]any{"expectedVersion": sent.Version, "reason": "done"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("archival: %d %s", resp.StatusCode, raw)
	}
	var archived documentOut
	mustJSON(t, raw, &archived)

	afterArchive := []struct {
		name     string
		path     string
		body     map[string]any
		wantCode string
	}{
		{"a second archival", doc + "/archival", map[string]any{"expectedVersion": archived.Version, "reason": "again"}, "illegal_transition"},
		{"a new version", doc + "/versions", map[string]any{"expectedVersion": archived.Version, "body": secondBody, "items": itemBodies(articleOne)}, "version_immutable"},
		{"a send", doc + "/sending", map[string]any{"expectedVersion": archived.Version}, "illegal_transition"},
	}
	for _, tc := range afterArchive {
		t.Run("after archival, "+tc.name, func(t *testing.T) {
			resp, raw := r.do(http.MethodPost, tc.path, tc.body)
			expectRefusal(t, resp, raw, http.StatusConflict, tc.wantCode)
		})
	}
	if resp, _ := r.do(http.MethodGet, doc+"/versions/1", nil); resp.StatusCode != http.StatusOK {
		t.Errorf("an archived newsletter's version is unreadable: %d", resp.StatusCode)
	}
}

func TestTheVersionCapIsRefusedAsInvalidVersion(t *testing.T) {
	r := newRig(t)
	created := r.create(tenanttest.TenantARaw, "")
	ctx := context.Background()
	expected := created.Version
	for n := created.VersionCount; n < domain.MaxVersionsPerDocument; n++ {
		out, err := r.svc.AddVersion(ctx, r.pair.A.Context, application.AddVersionCommand{
			AssertedTenant: tenanttest.TenantARaw, NewsletterId: created.NewsletterId, ExpectedVersion: expected,
			Body: []byte(secondBody), Items: []application.ItemInput{{ArticleId: articleOne, Revision: 1}},
		})
		if err != nil {
			t.Fatalf("AddVersion %d: %v", n, err)
		}
		expected = out.Version
	}

	resp, raw := r.do(http.MethodPost, r.base(tenanttest.TenantARaw)+"/"+created.NewsletterId+"/versions", map[string]any{
		"expectedVersion": expected, "body": secondBody, "items": itemBodies(articleOne),
	})
	expectRefusal(t, resp, raw, http.StatusUnprocessableEntity, "invalid_version")
}

func TestAPortFailureIsAnInternalErrorWithNoDetail(t *testing.T) {
	r := newRig(t)
	r.create(tenanttest.TenantARaw, "")
	base := r.base(tenanttest.TenantARaw)

	r.store.failList(errors.New("table TENANT#missing is unreachable"))
	resp, raw := r.do(http.MethodGet, base, nil)
	expectRefusal(t, resp, raw, http.StatusInternalServerError, "internal_error")
	if strings.Contains(string(raw), "unreachable") || strings.Contains(string(raw), "TENANT#") {
		t.Errorf("the refusal leaks the port's failure: %s", raw)
	}
	// The cause is logged as the typed chain (httpjson.Cause, SR-2): an
	// untyped port error by its kind, because its text may name a key.
	if !strings.Contains(r.logs.String(), `"cause":"`) || strings.Contains(r.logs.String(), "unreachable") {
		t.Errorf("the cause of the internal error was not logged by kind: %s", r.logs.String())
	}

	r.store.failPut(errors.New("object store refused the write"))
	resp, raw = r.do(http.MethodPost, base, map[string]any{"title": "t", "body": firstBody, "items": itemBodies(articleOne)})
	expectRefusal(t, resp, raw, http.StatusInternalServerError, "internal_error")
	if r.store.documents(r.pair.A.Scope) != 1 {
		t.Error("a document was recorded although its body could not be stored")
	}
}

// A refusal says what happened, never why, never repeats the input, and is
// never cached.
func TestRefusalsCarryNoInternalDetail(t *testing.T) {
	r := newRig(t)
	probe := "nws_deadbeefcafe8vn5htgpr61z"
	resp, raw := r.do(http.MethodGet, r.base(tenanttest.TenantARaw)+"/"+probe, nil)
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if keys := keysOf(t, raw); !sameKeys(keys, problemKeys) {
		t.Errorf("a refusal carries %v, want exactly %v", keys, problemKeys)
	}
	for _, leak := range []string{"deadbeef", "TENANT#", "DOC#", "newsletter_invalid", "newsletter_not_admitted", "nws_"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("refusal leaks %q: %s", leak, raw)
		}
	}
	if resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("refusal headers = %v", resp.Header)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q", ct)
	}
}

// The log gets the cause, the code and the tenant as attributes, and never the
// body or a field name a caller wrote.
func TestRefusalsLogTheCauseAndTheTenantButNeverTheBody(t *testing.T) {
	r := newRig(t)
	created := r.create(tenanttest.TenantARaw, "")
	doc := r.base(tenanttest.TenantARaw) + "/" + created.NewsletterId

	resp, raw := r.do(http.MethodPost, doc+"/versions", map[string]any{
		"expectedVersion": 99, "body": "BODY-TEXT-THAT-MUST-NOT-BE-LOGGED", "items": itemBodies(articleOne),
	})
	expectRefusal(t, resp, raw, http.StatusConflict, "version_conflict")

	resp, raw = r.do(http.MethodPost, doc+"/versions", map[string]any{
		"expectedVersion": 1, "body": secondBody, "items": itemBodies(articleOne), "FIELD-NAME-A-CALLER-WROTE": 1,
	})
	expectRefusal(t, resp, raw, http.StatusBadRequest, "invalid_request_body")

	logs := r.logs.String()
	for _, want := range []string{`"errorCode":"version_conflict"`, `"errorCode":"invalid_request_body"`, `"tenantId":"` + tenanttest.TenantARaw + `"`, `"cause":`} {
		if !strings.Contains(logs, want) {
			t.Errorf("the log lacks %s:\n%s", want, logs)
		}
	}
	for _, leak := range []string{"BODY-TEXT-THAT-MUST-NOT-BE-LOGGED", "FIELD-NAME-A-CALLER-WROTE", secondBody} {
		if strings.Contains(logs, leak) {
			t.Errorf("the log carries %q:\n%s", leak, logs)
		}
	}
}

func TestNewHandlerRefusesAnIncompleteWiring(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newMemStore()
	svc, err := application.NewService(store, store, sk.NewFixedClock(p.Now), p.Ids)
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
