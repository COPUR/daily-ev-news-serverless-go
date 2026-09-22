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
	"sync"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The fixtures are the paired ones: Tenant A and Tenant B hold watches with
// identical identifiers on the identical platform station. Only the admitted
// context can tell their overlays apart, which is what every test here leans
// on.
const (
	sharedStationId = "epdk:4242"
	otherStationId  = "epdk:4243"
	exampleOperator = "epdk:op-example"
	otherOperator   = "epdk:op-other"
	sharedWatchId   = "w-shared"
	operatorWatchId = "w-operator"
	sourceRevision  = "2026-09-12 07:00:00"
)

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

// stubAdmission stands in for Tenant Management. It answers per subject, not
// per path: the path is a question, the decision is the answer.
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

func (s *stubAdmission) askedTenants() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.asked...)
}

// stubPlatformContexts is the harness seam behind the two platform routes. A
// test wires it with a system context built in-process, exactly as the local
// console would, or with something that is not one, to prove the adapter
// refuses it.
type stubPlatformContexts struct {
	mu    sync.Mutex
	ctx   sk.TenantContext
	err   error
	calls int
}

func (s *stubPlatformContexts) PlatformContext(*http.Request, sk.Principal) (sk.TenantContext, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	return s.ctx, s.err
}

func (s *stubPlatformContexts) consulted() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

// fakePlatform is an in-memory PlatformStationReader. It checks IsPlatform and
// not merely validity, because the kernel carries both scopes in one type and
// a fake that only asked whether the scope was valid would accept a tenant
// scope on a platform-owned read.
type fakePlatform struct {
	mu         sync.Mutex
	now        time.Time
	records    map[domain.StationId]application.StationRecord
	err        error
	override   func(domain.StationId) (application.StationRecord, error)
	calls      []sk.DataScope
	lastFilter application.StationFilter
	lastLimit  int
}

func newFakePlatform(now time.Time, records ...application.StationRecord) *fakePlatform {
	p := &fakePlatform{now: now, records: map[domain.StationId]application.StationRecord{}}
	for _, record := range records {
		p.records[record.Snapshot.Id()] = record
	}
	return p
}

func (p *fakePlatform) Station(_ context.Context, scope sk.DataScope, id domain.StationId) (application.StationRecord, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, scope)
	if scope.Validate() != nil || !scope.IsPlatform() {
		return application.StationRecord{}, errors.New("fake platform: not the platform scope")
	}
	if p.err != nil {
		return application.StationRecord{}, p.err
	}
	if p.override != nil {
		return p.override(id)
	}
	record, ok := p.records[id]
	if !ok {
		return application.StationRecord{}, application.ErrNotFound
	}
	return record, nil
}

func (p *fakePlatform) ListStations(_ context.Context, scope sk.DataScope, filter application.StationFilter, limit int) ([]application.StationRecord, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, scope)
	p.lastFilter, p.lastLimit = filter, limit
	if scope.Validate() != nil || !scope.IsPlatform() {
		return nil, errors.New("fake platform: not the platform scope")
	}
	if p.err != nil {
		return nil, p.err
	}
	ids := make([]string, 0, len(p.records))
	for id := range p.records {
		ids = append(ids, string(id))
	}
	sort.Strings(ids)
	out := []application.StationRecord{}
	for _, id := range ids {
		record := p.records[domain.StationId(id)]
		if !filter.Operator.IsZero() && record.Snapshot.Operator() != filter.Operator {
			continue
		}
		if filter.AvailableOnly && !record.Snapshot.AvailableAt(p.now) {
			continue
		}
		if len(filter.SocketTypes) > 0 && !offersAny(record.Snapshot, filter.SocketTypes) {
			continue
		}
		out = append(out, record)
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

func offersAny(station domain.StationSnapshot, wanted []domain.SocketType) bool {
	for _, want := range wanted {
		for _, have := range station.SocketTypes() {
			if want == have {
				return true
			}
		}
	}
	return false
}

func (p *fakePlatform) reads() []sk.DataScope {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]sk.DataScope(nil), p.calls...)
}

func (p *fakePlatform) fail(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.err = err
}

func (p *fakePlatform) answerWith(override func(domain.StationId) (application.StationRecord, error)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.override = override
}

func (p *fakePlatform) lastList() (application.StationFilter, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lastFilter, p.lastLimit
}

// fakeWatches partitions by the tenant scope it is handed, exactly as a
// DynamoDB adapter would build a TENANT#<tenantId> partition key. It records
// every context so a test can prove which tenant the query asked for.
type fakeWatches struct {
	mu      sync.Mutex
	byScope map[string][]domain.WatchRef
	err     error
	calls   []sk.TenantContext
}

func newFakeWatches() *fakeWatches { return &fakeWatches{byScope: map[string][]domain.WatchRef{}} }

func (w *fakeWatches) add(scope sk.DataScope, refs ...domain.WatchRef) {
	w.byScope[scope.String()] = append(w.byScope[scope.String()], refs...)
}

func (w *fakeWatches) Watches(_ context.Context, tenant sk.TenantContext, _ []domain.StationId) ([]domain.WatchRef, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = append(w.calls, tenant)
	if tenant.IsZero() {
		return nil, errors.New("fake watches: zero tenant context")
	}
	if w.err != nil {
		return nil, w.err
	}
	return append([]domain.WatchRef(nil), w.byScope[tenant.Scope().String()]...), nil
}

func (w *fakeWatches) reads() []sk.TenantContext {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]sk.TenantContext(nil), w.calls...)
}

func (w *fakeWatches) fail(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.err = err
}

// lockedBuffer collects the handler's JSON log lines.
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

// --- domain fixtures ---------------------------------------------------------

func money(t testing.TB, decimal string) sk.Money {
	t.Helper()
	m, err := sk.ParseMoneyDecimal(decimal, "TRY")
	if err != nil {
		t.Fatalf("money: %v", err)
	}
	return m
}

func socket(t testing.TB, id string, socketType domain.SocketType, watts uint32, price string, status domain.SocketStatus, now time.Time) domain.Socket {
	t.Helper()
	from, to := now.Add(-24*time.Hour), now.Add(24*time.Hour)
	in := domain.SocketInput{Id: domain.SocketId(id), Type: socketType, PowerWatts: watts}
	if price != "" {
		in.Prices = []domain.TimedPrice{{Price: money(t, price), Start: from, End: to}}
	}
	if status != 0 {
		in.Availability = []domain.AvailabilityWindow{{Status: status, Start: from, End: to}}
	}
	s, err := domain.NewSocket(in)
	if err != nil {
		t.Fatalf("socket: %v", err)
	}
	return s
}

// stationRecord builds a platform fact. Its identifier is the same for every
// tenant: only scope separates what Tenant A and Tenant B see on top of it.
func stationRecord(t testing.TB, id domain.StationId, operator domain.CpoOperatorId, green bool, now time.Time, sockets ...domain.Socket) application.StationRecord {
	t.Helper()
	coordinates, err := domain.NewCoordinates(41_008_238, 28_978_359)
	if err != nil {
		t.Fatal(err)
	}
	observedAt := now.Add(-time.Hour)
	provenance, err := domain.NewProvenance(domain.SourceEpdk, sourceRevision, observedAt, domain.HashBytes([]byte(id)))
	if err != nil {
		t.Fatal(err)
	}
	if sockets == nil {
		sockets = []domain.Socket{
			socket(t, "1", domain.SocketTypeDCCCS, 180_000, "8.4567", domain.SocketStatusFree, now),
			socket(t, "2", domain.SocketTypeACType2, 22_000, "6.25", domain.SocketStatusInUse, now),
			socket(t, "3", domain.SocketTypeDCCHAdeMO, 50_000, "", 0, now),
		}
	}
	snapshot, err := domain.NewStationSnapshot(domain.StationSnapshotInput{
		Id:              id,
		Revision:        domain.FirstRevision,
		Title:           "Example Charge — Sultanahmet",
		Address:         "Binbirdirek Mh., Fatih, İstanbul",
		Phone:           "+90 850 000 00 00",
		Brand:           "Example Charge",
		Operator:        operator,
		Coordinates:     coordinates,
		Sockets:         sockets,
		PaymentOptions:  []string{"Credit card", "Mobile app"},
		Green:           green,
		Smart:           true,
		ReservationLink: domain.ExternalLink("https://reservations.example/stations/" + id.Key()),
		Provenance:      provenance,
	})
	if err != nil {
		t.Fatalf("station: %v", err)
	}
	return application.StationRecord{
		Snapshot:  snapshot,
		Freshness: application.Freshness{ObservedAt: observedAt, ProjectedAt: observedAt.Add(time.Minute), SourceRevision: sourceRevision},
	}
}

func watchRef(t testing.TB, id string, kind domain.WatchTargetKind, station domain.StationId, operator domain.CpoOperatorId, active bool) domain.WatchRef {
	t.Helper()
	ref, err := domain.NewWatchRef(domain.WatchRefInput{Id: domain.WatchId(id), Version: 2, Kind: kind, Station: station, Operator: operator, Active: active})
	if err != nil {
		t.Fatalf("watch: %v", err)
	}
	return ref
}

// --- the rig -----------------------------------------------------------------

type rig struct {
	t                *testing.T
	server           *httptest.Server
	principals       *stubPrincipals
	admission        *stubAdmission
	platformContexts *stubPlatformContexts
	clock            *sk.FixedClock
	pair             tenanttest.Pair
	platform         *fakePlatform
	watches          *fakeWatches
	queries          *application.StationQueries
	logs             *lockedBuffer
}

// newRig wires the adapter the way a target deployable would: the two tenant
// routes are reachable through admission, and the platform routes have no
// context source at all.
func newRig(t *testing.T) *rig {
	t.Helper()
	return build(t, nil, nil)
}

// newHarnessRig wires the adapter the way the local console would: the
// platform routes are handed a system context built in-process.
func newHarnessRig(t *testing.T) *rig {
	t.Helper()
	pair := tenanttest.Paired(t)
	seam := &stubPlatformContexts{ctx: pair.Platform.Context}
	return build(t, seam, seam)
}

func build(t *testing.T, seam inbound.PlatformContextSource, stub *stubPlatformContexts) *rig {
	t.Helper()
	pair := tenanttest.Paired(t)
	now := pair.Now

	platform := newFakePlatform(now,
		stationRecord(t, sharedStationId, exampleOperator, true, now),
		stationRecord(t, otherStationId, otherOperator, false, now,
			socket(t, "1", domain.SocketTypeACType2, 7_400, "5.9", domain.SocketStatusNonBusinessHours, now)),
	)
	watches := newFakeWatches()
	// Tenant A and Tenant B hold watches with the SAME identifiers. A targets
	// the shared station directly and its operator; B holds a disabled watch
	// on the shared station and watches the other operator.
	watches.add(pair.A.Scope,
		watchRef(t, sharedWatchId, domain.WatchTargetStation, sharedStationId, "", true),
		watchRef(t, operatorWatchId, domain.WatchTargetOperator, "", exampleOperator, true),
	)
	watches.add(pair.B.Scope,
		watchRef(t, sharedWatchId, domain.WatchTargetStation, sharedStationId, "", false),
		watchRef(t, operatorWatchId, domain.WatchTargetOperator, "", otherOperator, true),
	)

	clock := pair.Clock
	queries, err := application.NewStationQueries(platform, watches, clock)
	if err != nil {
		t.Fatalf("NewStationQueries: %v", err)
	}

	principals := &stubPrincipals{principal: pair.A.Principal}
	admission := &stubAdmission{bySubject: map[string]sk.AdmissionDecision{
		pair.A.Principal.Subject: pair.A.Admission,
		pair.B.Principal.Subject: pair.B.Admission,
	}}
	logs := &lockedBuffer{}

	handler, err := inbound.NewHandler(queries, principals, admission, clock, inbound.Options{
		MaxStaleness:     tenanttest.AdmissionStaleness,
		Logger:           slog.New(slog.NewJSONHandler(logs, nil)),
		PlatformContexts: seam,
	})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	server := httptest.NewServer(handler.Routes())
	t.Cleanup(server.Close)
	return &rig{
		t: t, server: server, principals: principals, admission: admission, platformContexts: stub,
		clock: clock, pair: pair, platform: platform, watches: watches, queries: queries, logs: logs,
	}
}

func (r *rig) do(method, path string, body []byte, headers ...[2]string) (*http.Response, []byte) {
	r.t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, r.server.URL+path, reader)
	if err != nil {
		r.t.Fatalf("NewRequest: %v", err)
	}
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

func (r *rig) get(path string, headers ...[2]string) (*http.Response, []byte) {
	r.t.Helper()
	return r.do(http.MethodGet, path, nil, headers...)
}

func tenantStations(tenant string) string { return "/v1/tenants/" + tenant + "/cpo/stations" }

const platformStations = "/v1/platform/cpo/stations"

// --- wire shapes, as a client would read them ----------------------------------

type wireMoney struct {
	Currency   string
	MicroUnits int64
	Display    string
}

type wireAvailability struct {
	Status string
	Label  string
	Tone   string
	Start  time.Time
	End    time.Time
}

type wireSocket struct {
	Id         string
	SocketType struct{ Code, Label, Image string }
	PowerWatts uint32
	PowerLabel string
	Prices     []struct {
		Price      wireMoney
		Start, End time.Time
	}
	Availability  []wireAvailability
	CurrentPrice  *wireMoney
	CurrentStatus *wireAvailability
}

type wireStation struct {
	Id             string
	Revision       uint64
	Title          string
	Address        string
	Phone          string
	Brand          string
	OperatorId     string
	Coordinates    struct{ Latitude, Longitude float64 }
	Green          bool
	Smart          bool
	ReservationUrl string
	ReportUrl      string
	PaymentOptions []string
	Available      bool
	Marker         string
	SocketTypes    []string
	Sockets        []wireSocket
}

type wireWatch struct {
	WatchId string
	Version uint64
	Target  string
	Active  bool
}

type wireOverlay struct {
	Watched bool
	Watches []wireWatch
}

type wireFreshness struct {
	ObservedAt     time.Time
	ProjectedAt    time.Time
	SourceRevision string
	AgeSeconds     int64
}

type wireView struct {
	Kind      string
	Scope     string
	Station   wireStation
	Overlay   *wireOverlay
	Freshness wireFreshness
}

type wireList struct {
	Kind  string
	Scope string
	Items []wireView
	Total int
	Limit int
}

func mustJSON(t *testing.T, raw []byte, into any) {
	t.Helper()
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatalf("unmarshal %s: %v", raw, err)
	}
}

type wireProblem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func problemOf(t *testing.T, raw []byte) wireProblem {
	t.Helper()
	var p wireProblem
	mustJSON(t, raw, &p)
	if p.Code == "" {
		t.Fatalf("no problem code in %s", raw)
	}
	return p
}

func expectProblem(t *testing.T, resp *http.Response, raw []byte, status int, code string) wireProblem {
	t.Helper()
	if resp.StatusCode != status {
		t.Fatalf("status %d, want %d (%s)", resp.StatusCode, status, raw)
	}
	p := problemOf(t, raw)
	if p.Code != code {
		t.Fatalf("code = %q, want %q (%s)", p.Code, code, raw)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q on a refusal, want no-store", got)
	}
	return p
}
