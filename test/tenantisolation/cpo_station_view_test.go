package tenantisolation_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The CPO read pilot merges one platform fact with exactly one tenant's
// overlay. Tenant A and Tenant B hold watches with identical identifiers on
// the identical station; only the TenantContext separates them.

var cpoNow = time.Date(2026, 9, 7, 12, 0, 0, 0, time.UTC)

func cpoStation(t testing.TB) application.StationRecord {
	t.Helper()
	coordinates, err := domain.NewCoordinates(41_008_238, 28_978_359)
	if err != nil {
		t.Fatal(err)
	}
	provenance, err := domain.NewProvenance(domain.SourceEpdk, "2026-09-07 12:30:00", cpoNow.Add(-time.Hour), domain.HashBytes([]byte(tenanttest.SharedContentHash)))
	if err != nil {
		t.Fatal(err)
	}
	price, err := sharedkernel.ParseMoneyDecimal("8.4567", "TRY")
	if err != nil {
		t.Fatal(err)
	}
	socket, err := domain.NewSocket(domain.SocketInput{
		Id: "1", Type: domain.SocketTypeDCCCS, PowerWatts: 180_000,
		Prices:       []domain.TimedPrice{{Price: price, Start: cpoNow.Add(-24 * time.Hour), End: cpoNow.Add(24 * time.Hour)}},
		Availability: []domain.AvailabilityWindow{{Status: domain.SocketStatusFree, Start: cpoNow.Add(-24 * time.Hour), End: cpoNow.Add(24 * time.Hour)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := domain.NewStationSnapshot(domain.StationSnapshotInput{
		Id: "epdk:4242", Revision: domain.FirstRevision, Title: "Shared platform fact", Operator: "epdk:op-example",
		Coordinates: coordinates, Sockets: []domain.Socket{socket}, Provenance: provenance,
	})
	if err != nil {
		t.Fatal(err)
	}
	return application.StationRecord{Snapshot: snapshot, Freshness: application.Freshness{ObservedAt: provenance.ObservedAt(), ProjectedAt: cpoNow, SourceRevision: "2026-09-07 12:30:00"}}
}

type platformFake struct {
	record application.StationRecord
	scopes []sharedkernel.PlatformScope
}

func (p *platformFake) Station(_ context.Context, scope sharedkernel.PlatformScope, id domain.StationId) (application.StationRecord, error) {
	p.scopes = append(p.scopes, scope)
	if !scope.IsValid() {
		return application.StationRecord{}, errors.New("invalid scope reached the platform reader")
	}
	if id != p.record.Snapshot.Id() {
		return application.StationRecord{}, application.ErrNotFound
	}
	return p.record, nil
}

func (p *platformFake) ListStations(_ context.Context, scope sharedkernel.PlatformScope, _ application.StationFilter, _ int) ([]application.StationRecord, error) {
	p.scopes = append(p.scopes, scope)
	if !scope.IsValid() {
		return nil, errors.New("invalid scope reached the platform reader")
	}
	return []application.StationRecord{p.record}, nil
}

// watchFake partitions by the tenant scope it is handed, exactly as a
// DynamoDB adapter would build a TENANT#<tenantId> partition key.
type watchFake struct {
	partitions map[string][]domain.WatchRef
	asked      []sharedkernel.TenantContext
}

func (w *watchFake) Watches(_ context.Context, tenant sharedkernel.TenantContext, _ []domain.StationId) ([]domain.WatchRef, error) {
	w.asked = append(w.asked, tenant)
	if tenant.IsZero() {
		return nil, errors.New("zero tenant context reached the overlay reader")
	}
	return w.partitions[tenant.Scope().String()], nil
}

func cpoTenant(t testing.TB, tenant, subject string) sharedkernel.TenantContext {
	t.Helper()
	decision := tenanttest.Decision(t, tenant, subject)
	grants, err := sharedkernel.NewGrantSet(application.GrantCpoRead)
	if err != nil {
		t.Fatal(err)
	}
	decision.TenantGrants = grants
	ctx, err := sharedkernel.NewTenantContext(tenanttest.Actor(t, subject), decision)
	if err != nil {
		t.Fatal(err)
	}
	return ctx
}

func TestTenantIsolationCpoStationOverlayFollowsScopeOnly(t *testing.T) {
	t.Parallel()
	record := cpoStation(t)
	tenantA := cpoTenant(t, tenanttest.TenantAId, tenanttest.SubjectA)
	tenantB := cpoTenant(t, tenanttest.TenantBId, tenanttest.SubjectB)
	sharedWatch := func(active bool) domain.WatchRef {
		ref, err := domain.NewWatchRef(domain.WatchRefInput{Id: domain.WatchId(tenanttest.SharedAggregateId), Version: 1, Kind: domain.WatchTargetStation, Station: record.Snapshot.Id(), Active: active})
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	watches := &watchFake{partitions: map[string][]domain.WatchRef{
		tenantA.Scope().String(): {sharedWatch(true)},
		tenantB.Scope().String(): {sharedWatch(false)},
	}}
	platform := &platformFake{record: record}
	queries, err := application.NewStationQueries(platform, watches, sharedkernel.NewFixedClock(cpoNow))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	viewA, err := queries.StationForTenant(ctx, tenantA, record.Snapshot.Id())
	if err != nil {
		t.Fatalf("tenant A: %v", err)
	}
	viewB, err := queries.StationForTenant(ctx, tenantB, record.Snapshot.Id())
	if err != nil {
		t.Fatalf("tenant B: %v", err)
	}
	viewP, err := queries.StationForPlatform(ctx, tenanttest.Platform(), record.Snapshot.Id())
	if err != nil {
		t.Fatalf("platform: %v", err)
	}

	// Positive: the tenant with an active watch sees exactly its watch.
	if viewA.Overlay == nil || !viewA.Overlay.Watched || len(viewA.Overlay.Watches) != 1 || viewA.Overlay.Watches[0].WatchId != tenanttest.SharedAggregateId {
		t.Fatalf("tenant A overlay: %+v", viewA.Overlay)
	}
	// Negative: the other tenant's identical watch id, disabled in its own
	// partition, never lights up because A's partition is active.
	if viewB.Overlay == nil || viewB.Overlay.Watched || len(viewB.Overlay.Watches) != 0 {
		t.Fatalf("tenant B overlay must be empty: %+v", viewB.Overlay)
	}
	// Platform: no overlay exists at all.
	if viewP.Overlay != nil || viewP.Scope != "platform" {
		t.Fatalf("platform view: %+v", viewP)
	}
	// The platform fact is identical for every scope.
	a, _ := json.Marshal(viewA.Station)
	b, _ := json.Marshal(viewB.Station)
	p, _ := json.Marshal(viewP.Station)
	if string(a) != string(b) || string(a) != string(p) {
		t.Fatal("platform fact differs between scopes")
	}
	// No view repeats a tenant identity; the scope label is the kind only.
	for _, view := range []application.StationView{viewA, viewB} {
		raw, _ := json.Marshal(view)
		if strings.Contains(string(raw), "tnt_") {
			t.Fatalf("tenant identity leaked into a view: %s", raw)
		}
	}
	// Every overlay read carried exactly the requesting tenant.
	if len(watches.asked) != 2 || !sharedkernel.SameScope(watches.asked[0].Scope(), tenantA.Scope()) || !sharedkernel.SameScope(watches.asked[1].Scope(), tenantB.Scope()) {
		t.Fatalf("overlay reads: %+v", watches.asked)
	}
	// Every platform read carried the platform scope, never a tenant.
	if len(platform.scopes) != 3 {
		t.Fatalf("platform reads: %d", len(platform.scopes))
	}
	for _, scope := range platform.scopes {
		if !sharedkernel.SameScope(scope, tenanttest.Platform()) {
			t.Fatal("platform reader received something other than the platform scope")
		}
	}
}

func TestTenantIsolationCpoQueriesFailClosedWithoutAdmission(t *testing.T) {
	t.Parallel()
	record := cpoStation(t)
	watches := &watchFake{partitions: map[string][]domain.WatchRef{}}
	platform := &platformFake{record: record}
	queries, err := application.NewStationQueries(platform, watches, sharedkernel.NewFixedClock(cpoNow))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pair := tenanttest.Paired(t)
	var zero sharedkernel.TenantContext
	var zeroPlatform sharedkernel.PlatformScope

	// Missing context, and a membership without the grant, are refused
	// before any port is touched.
	if _, err := queries.StationForTenant(ctx, zero, record.Snapshot.Id()); !errors.Is(err, application.ErrScopeRequired) {
		t.Fatalf("zero context: %v", err)
	}
	if _, err := queries.StationForTenant(ctx, pair.A, record.Snapshot.Id()); !errors.Is(err, application.ErrForbidden) {
		t.Fatalf("tenant A without grant: %v", err)
	}
	if _, err := queries.StationForTenant(ctx, pair.B, record.Snapshot.Id()); !errors.Is(err, application.ErrForbidden) {
		t.Fatalf("tenant B without grant: %v", err)
	}
	if _, err := queries.ListForTenant(ctx, zero, application.StationFilter{}, 5); !errors.Is(err, application.ErrScopeRequired) {
		t.Fatalf("zero context list: %v", err)
	}
	// The platform read path fails closed on an unconstructed scope.
	if _, err := queries.StationForPlatform(ctx, zeroPlatform, record.Snapshot.Id()); !errors.Is(err, application.ErrScopeRequired) {
		t.Fatalf("zero platform scope: %v", err)
	}
	if _, err := queries.ListForPlatform(ctx, zeroPlatform, application.StationFilter{}, 5); !errors.Is(err, application.ErrScopeRequired) {
		t.Fatalf("zero platform scope list: %v", err)
	}
	if len(platform.scopes) != 0 || len(watches.asked) != 0 {
		t.Fatalf("ports were touched before admission: platform=%d watches=%d", len(platform.scopes), len(watches.asked))
	}
	// A stale, denied or forged admission never becomes a context, so the
	// query layer cannot even be reached with one.
	denied := tenanttest.Decision(t, tenanttest.TenantAId, tenanttest.SubjectA)
	denied.Allowed = false
	if _, err := sharedkernel.NewTenantContext(tenanttest.Actor(t, tenanttest.SubjectA), denied); !errors.Is(err, sharedkernel.ErrAdmissionDenied) {
		t.Fatalf("denied admission: %v", err)
	}
	forged := tenanttest.Decision(t, tenanttest.TenantBId, tenanttest.SubjectB)
	if _, err := sharedkernel.NewTenantContext(tenanttest.Actor(t, tenanttest.SubjectA), forged); !errors.Is(err, sharedkernel.ErrPrincipalMismatch) {
		t.Fatalf("forged admission: %v", err)
	}
}
