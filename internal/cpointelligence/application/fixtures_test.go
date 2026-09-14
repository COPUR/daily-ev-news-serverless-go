package application

import (
	"context"
	"errors"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

var (
	fixtureNow        = time.Date(2026, 9, 7, 12, 0, 0, 0, time.UTC)
	fixtureObservedAt = time.Date(2026, 9, 7, 9, 30, 0, 0, time.UTC)
	fixtureProjected  = time.Date(2026, 9, 7, 9, 31, 0, 0, time.UTC)
	fixtureWindowFrom = time.Date(2026, 9, 7, 0, 0, 0, 0, time.UTC)
	fixtureWindowTo   = time.Date(2026, 9, 8, 0, 0, 0, 0, time.UTC)
)

func fixtureClock() sharedkernel.Clock { return sharedkernel.NewFixedClock(fixtureNow) }

func money(t testing.TB, decimal string) sharedkernel.Money {
	t.Helper()
	m, err := sharedkernel.ParseMoneyDecimal(decimal, "TRY")
	if err != nil {
		t.Fatalf("money: %v", err)
	}
	return m
}

func fixtureSocket(t testing.TB, id string, socketType domain.SocketType, watts uint32, price string, status domain.SocketStatus) domain.Socket {
	t.Helper()
	in := domain.SocketInput{Id: domain.SocketId(id), Type: socketType, PowerWatts: watts}
	if price != "" {
		in.Prices = []domain.TimedPrice{{Price: money(t, price), Start: fixtureWindowFrom, End: fixtureWindowTo}}
	}
	if status != 0 {
		in.Availability = []domain.AvailabilityWindow{{Status: status, Start: fixtureWindowFrom, End: fixtureWindowTo}}
	}
	socket, err := domain.NewSocket(in)
	if err != nil {
		t.Fatalf("socket: %v", err)
	}
	return socket
}

// fixtureStation builds the shared platform fact. Its identifiers are the
// same for every tenant: only scope can separate what Tenant A and Tenant B
// see on top of it.
func fixtureStation(t testing.TB, key string, operator domain.CpoOperatorId, green bool, sockets ...domain.Socket) StationRecord {
	t.Helper()
	coordinates, err := domain.NewCoordinates(41_008_238, 28_978_359)
	if err != nil {
		t.Fatal(err)
	}
	prov, err := domain.NewProvenance(domain.SourceEpdk, "2026-09-07 12:30:00", fixtureObservedAt, domain.HashBytes([]byte(`{"id":`+key+`}`)))
	if err != nil {
		t.Fatal(err)
	}
	if sockets == nil {
		sockets = []domain.Socket{
			fixtureSocket(t, "1", domain.SocketTypeDCCCS, 180_000, "8.4567", domain.SocketStatusFree),
			fixtureSocket(t, "2", domain.SocketTypeACType2, 22_000, "6.25", domain.SocketStatusInUse),
			fixtureSocket(t, "3", domain.SocketTypeDCCHAdeMO, 50_000, "", 0),
		}
	}
	snapshot, err := domain.NewStationSnapshot(domain.StationSnapshotInput{
		Id:              domain.StationId("epdk:" + key),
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
		ReservationLink: domain.ExternalLink("https://reservations.example/stations/" + key),
		Provenance:      prov,
	})
	if err != nil {
		t.Fatalf("station: %v", err)
	}
	return StationRecord{Snapshot: snapshot, Freshness: Freshness{ObservedAt: fixtureObservedAt, ProjectedAt: fixtureProjected, SourceRevision: "2026-09-07 12:30:00"}}
}

func watch(t testing.TB, id string, kind domain.WatchTargetKind, station domain.StationId, operator domain.CpoOperatorId, active bool) domain.WatchRef {
	t.Helper()
	ref, err := domain.NewWatchRef(domain.WatchRefInput{Id: domain.WatchId(id), Version: 2, Kind: kind, Station: station, Operator: operator, Active: active})
	if err != nil {
		t.Fatalf("watch: %v", err)
	}
	return ref
}

// tenantWithGrant builds a tenant context whose membership carries exactly the
// grants given. Everything else about the admission is the paired fixture's,
// so the only difference between a permitted call and a refused one is the
// grant — which is the whole point of testing a refusal this way.
func tenantWithGrant(t testing.TB, fixture tenanttest.Fixture, grants ...sharedkernel.Grant) sharedkernel.TenantContext {
	t.Helper()
	return fixture.WithGrants(t, grants...)
}

func tenantA(t testing.TB) sharedkernel.TenantContext {
	return tenantWithGrant(t, tenanttest.Paired(t).A, GrantCpoRead, "news:read")
}

func tenantB(t testing.TB) sharedkernel.TenantContext {
	return tenantWithGrant(t, tenanttest.Paired(t).B, GrantCpoRead, "news:read")
}

// fakePlatform is an in-memory PlatformStationReader that records the scope
// of every call and fails closed on an invalid one.
type fakePlatform struct {
	mu       sync.Mutex
	records  map[domain.StationId]StationRecord
	err      error
	calls    []sharedkernel.DataScope
	override func(id domain.StationId) (StationRecord, error)
	listCap  int
}

func newFakePlatform(records ...StationRecord) *fakePlatform {
	p := &fakePlatform{records: map[domain.StationId]StationRecord{}}
	for _, record := range records {
		p.records[record.Snapshot.Id()] = record
	}
	return p
}

func (p *fakePlatform) Station(_ context.Context, scope sharedkernel.DataScope, id domain.StationId) (StationRecord, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, scope)
	if scope.Validate() != nil || !scope.IsPlatform() {
		return StationRecord{}, errors.New("fake platform: not the platform scope")
	}
	if p.err != nil {
		return StationRecord{}, p.err
	}
	if p.override != nil {
		return p.override(id)
	}
	record, ok := p.records[id]
	if !ok {
		return StationRecord{}, ErrNotFound
	}
	return record, nil
}

func (p *fakePlatform) ListStations(_ context.Context, scope sharedkernel.DataScope, filter StationFilter, limit int) ([]StationRecord, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, scope)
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
	out := []StationRecord{}
	for _, id := range ids {
		record := p.records[domain.StationId(id)]
		if !filter.Operator.IsZero() && record.Snapshot.Operator() != filter.Operator {
			continue
		}
		if filter.AvailableOnly && !record.Snapshot.AvailableAt(fixtureNow) {
			continue
		}
		if len(filter.SocketTypes) > 0 {
			matched := false
			for _, want := range filter.SocketTypes {
				for _, have := range record.Snapshot.SocketTypes() {
					if want == have {
						matched = true
					}
				}
			}
			if !matched {
				continue
			}
		}
		out = append(out, record)
		if p.listCap == 0 && len(out) == limit {
			break
		}
	}
	return out, nil
}

// fakeWatches is an in-memory TenantWatchReader keyed by the tenant id it
// is handed through the context. It records every context so a test can
// prove which tenant the query asked for.
//
// The platform reader checks IsPlatform and not merely Validate. The kernel
// makes one type carry both scopes, so a fake that only checked validity would
// accept a tenant scope on a platform-owned read and the test would still pass.
type fakeWatches struct {
	mu       sync.Mutex
	byTenant map[string][]domain.WatchRef
	err      error
	calls    []sharedkernel.TenantContext
}

func newFakeWatches() *fakeWatches { return &fakeWatches{byTenant: map[string][]domain.WatchRef{}} }

// add seeds watches under a scope rather than a bare tenant id, because that
// is what the port is handed. A fake that keyed by an id the caller never
// passes could return another tenant's rows and still look right.
func (w *fakeWatches) add(scope sharedkernel.DataScope, refs ...domain.WatchRef) {
	w.byTenant[scope.String()] = append(w.byTenant[scope.String()], refs...)
}

func (w *fakeWatches) Watches(_ context.Context, tenant sharedkernel.TenantContext, _ []domain.StationId) ([]domain.WatchRef, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = append(w.calls, tenant)
	if tenant.IsZero() {
		return nil, errors.New("fake watches: zero tenant context")
	}
	if w.err != nil {
		return nil, w.err
	}
	return append([]domain.WatchRef(nil), w.byTenant[tenant.Scope().String()]...), nil
}

func newQueries(t testing.TB, platform PlatformStationReader, watches TenantWatchReader) *StationQueries {
	t.Helper()
	queries, err := NewStationQueries(platform, watches, fixtureClock())
	if err != nil {
		t.Fatal(err)
	}
	return queries
}
