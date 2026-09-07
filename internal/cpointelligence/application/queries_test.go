package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// update rewrites the golden files under testdata/golden. Regenerate with
// `go test ./internal/cpointelligence/application/ -run Golden -update` and
// bump the view kind when the shape changes.
var update = flag.Bool("update", false, "rewrite golden files")

func assertGolden(t *testing.T, name string, value any) {
	t.Helper()
	got, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	got = append(got, '\n')
	path := filepath.Join("testdata", "golden", name)
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("golden %s missing; run with -update: %v", name, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("golden %s differs from the serializer output:\n%s", name, got)
	}
}

const sharedStationKey = "4242"

func pairedSetup(t *testing.T) (*StationQueries, *fakePlatform, *fakeWatches, StationRecord) {
	t.Helper()
	operator := domain.CpoOperatorId("epdk:op-example")
	record := fixtureStation(t, sharedStationKey, operator, true)
	other := fixtureStation(t, "4243", "epdk:op-other", false,
		fixtureSocket(t, "1", domain.SocketTypeACType2, 7_400, "5.9", domain.SocketStatusNonBusinessHours))
	platform := newFakePlatform(record, other)
	watches := newFakeWatches()
	// Tenant A and Tenant B hold watches with the SAME identifiers; Tenant A
	// targets the station directly, Tenant B watches a different station and
	// holds a disabled watch on the shared one.
	watches.add(tenanttest.TenantAId,
		watch(t, "w-shared", domain.WatchTargetStation, record.Snapshot.Id(), "", true),
		watch(t, "w-operator", domain.WatchTargetOperator, "", operator, true),
		watch(t, "w-elsewhere", domain.WatchTargetStation, other.Snapshot.Id(), "", true),
	)
	watches.add(tenanttest.TenantBId,
		watch(t, "w-shared", domain.WatchTargetStation, record.Snapshot.Id(), "", false),
		watch(t, "w-operator", domain.WatchTargetOperator, "", "epdk:op-other", true),
	)
	return newQueries(t, platform, watches), platform, watches, record
}

func TestStationViewGoldenPairedScopes(t *testing.T) {
	queries, platform, watches, record := pairedSetup(t)
	ctx := context.Background()

	viewA, err := queries.StationForTenant(ctx, tenantA(t), record.Snapshot.Id())
	if err != nil {
		t.Fatalf("tenant A: %v", err)
	}
	viewB, err := queries.StationForTenant(ctx, tenantB(t), record.Snapshot.Id())
	if err != nil {
		t.Fatalf("tenant B: %v", err)
	}
	viewP, err := queries.StationForPlatform(ctx, tenanttest.Platform(), record.Snapshot.Id())
	if err != nil {
		t.Fatalf("platform: %v", err)
	}
	assertGolden(t, "station_view_tenant_a.json", viewA)
	assertGolden(t, "station_view_tenant_b.json", viewB)
	assertGolden(t, "station_view_platform.json", viewP)

	if viewA.Overlay == nil || !viewA.Overlay.Watched || len(viewA.Overlay.Watches) != 2 {
		t.Fatalf("tenant A overlay: %+v", viewA.Overlay)
	}
	if viewB.Overlay == nil || viewB.Overlay.Watched || len(viewB.Overlay.Watches) != 0 {
		t.Fatalf("tenant B overlay must be empty (disabled and foreign watches): %+v", viewB.Overlay)
	}
	if viewP.Overlay != nil {
		t.Fatalf("platform view carries no overlay: %+v", viewP.Overlay)
	}
	// The platform fact is byte-identical across the three scopes.
	a, _ := json.Marshal(viewA.Station)
	b, _ := json.Marshal(viewB.Station)
	p, _ := json.Marshal(viewP.Station)
	if !bytes.Equal(a, b) || !bytes.Equal(a, p) {
		t.Fatal("platform fact differs between scopes")
	}
	if viewA.Scope != "tenant" || viewB.Scope != "tenant" || viewP.Scope != "platform" {
		t.Fatalf("scope labels %q %q %q", viewA.Scope, viewB.Scope, viewP.Scope)
	}
	for _, view := range []StationView{viewA, viewB} {
		raw, _ := json.Marshal(view)
		if bytes.Contains(raw, []byte(tenanttest.TenantAId)) || bytes.Contains(raw, []byte(tenanttest.TenantBId)) {
			t.Fatalf("a view must not repeat a tenant identity: %s", raw)
		}
	}
	// Platform facts were read under the platform scope only; overlays under
	// the exact tenant contexts.
	for _, scope := range platform.calls {
		if !scope.IsValid() {
			t.Fatal("platform reader received an invalid scope")
		}
	}
	if len(watches.calls) != 2 || watches.calls[0].TenantId().String() != tenanttest.TenantAId || watches.calls[1].TenantId().String() != tenanttest.TenantBId {
		t.Fatalf("watch reader contexts: %+v", watches.calls)
	}
}

func TestStationListGolden(t *testing.T) {
	queries, _, _, _ := pairedSetup(t)
	ctx := context.Background()
	list, err := queries.ListForTenant(ctx, tenantA(t), StationFilter{}, 10)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	assertGolden(t, "station_list_tenant_a.json", list)
	if list.Total != 2 || len(list.Items) != 2 || list.Limit != 10 || list.Kind != StationListViewKind || list.Scope != "tenant" {
		t.Fatalf("list header %+v", list)
	}
	if !list.Items[0].Overlay.Watched || !list.Items[1].Overlay.Watched {
		t.Fatalf("tenant A watches both stations: %+v", list.Items)
	}
	listB, err := queries.ListForTenant(ctx, tenantB(t), StationFilter{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if listB.Items[0].Overlay.Watched || !listB.Items[1].Overlay.Watched || listB.Items[1].Overlay.Watches[0].Target != "operator" {
		t.Fatalf("tenant B watches only the other operator's station: %+v", listB.Items)
	}
	platformList, err := queries.ListForPlatform(ctx, tenanttest.Platform(), StationFilter{AvailableOnly: true}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if platformList.Total != 1 || platformList.Items[0].Overlay != nil || platformList.Scope != "platform" {
		t.Fatalf("platform list %+v", platformList)
	}
	filtered, err := queries.ListForPlatform(ctx, tenanttest.Platform(), StationFilter{SocketTypes: []domain.SocketType{domain.SocketTypeDCCHAdeMO}, Operator: "epdk:op-example"}, 1)
	if err != nil || filtered.Total != 1 || filtered.Items[0].Station.Id != "epdk:"+sharedStationKey {
		t.Fatalf("filtered list %+v %v", filtered, err)
	}
	empty, err := queries.ListForTenant(ctx, tenantA(t), StationFilter{Operator: "epdk:op-nobody"}, 5)
	if err != nil || empty.Total != 0 || len(empty.Items) != 0 {
		t.Fatalf("empty list %+v %v", empty, err)
	}
}

func TestStationQueriesFailClosed(t *testing.T) {
	queries, platform, watches, record := pairedSetup(t)
	ctx := context.Background()
	id := record.Snapshot.Id()
	noGrant := tenantWithGrant(t, tenanttest.TenantAId, tenanttest.SubjectA, "content.read")
	var zeroTenant sharedkernel.TenantContext
	var zeroPlatform sharedkernel.PlatformScope

	cases := []struct {
		name string
		run  func() error
		want error
	}{
		{"zero tenant context", func() error { _, err := queries.StationForTenant(ctx, zeroTenant, id); return err }, ErrScopeRequired},
		{"missing grant", func() error { _, err := queries.StationForTenant(ctx, noGrant, id); return err }, ErrForbidden},
		{"invalid station id", func() error { _, err := queries.StationForTenant(ctx, tenantA(t), "nope"); return err }, ErrInvalidQuery},
		{"unknown station", func() error { _, err := queries.StationForTenant(ctx, tenantA(t), "epdk:9999"); return err }, ErrNotFound},
		{"zero platform scope", func() error { _, err := queries.StationForPlatform(ctx, zeroPlatform, id); return err }, ErrScopeRequired},
		{"platform invalid id", func() error { _, err := queries.StationForPlatform(ctx, tenanttest.Platform(), "nope"); return err }, ErrInvalidQuery},
		{"platform unknown station", func() error {
			_, err := queries.StationForPlatform(ctx, tenanttest.Platform(), "epdk:9999")
			return err
		}, ErrNotFound},
		{"list zero tenant", func() error { _, err := queries.ListForTenant(ctx, zeroTenant, StationFilter{}, 5); return err }, ErrScopeRequired},
		{"list missing grant", func() error { _, err := queries.ListForTenant(ctx, noGrant, StationFilter{}, 5); return err }, ErrForbidden},
		{"list zero limit", func() error { _, err := queries.ListForTenant(ctx, tenantA(t), StationFilter{}, 0); return err }, ErrInvalidQuery},
		{"list over max", func() error {
			_, err := queries.ListForTenant(ctx, tenantA(t), StationFilter{}, MaxPageSize+1)
			return err
		}, ErrInvalidQuery},
		{"list bad socket type", func() error {
			_, err := queries.ListForTenant(ctx, tenantA(t), StationFilter{SocketTypes: []domain.SocketType{99}}, 5)
			return err
		}, ErrInvalidQuery},
		{"list bad operator", func() error {
			_, err := queries.ListForTenant(ctx, tenantA(t), StationFilter{Operator: "bad"}, 5)
			return err
		}, ErrInvalidQuery},
		{"platform list zero scope", func() error { _, err := queries.ListForPlatform(ctx, zeroPlatform, StationFilter{}, 5); return err }, ErrScopeRequired},
		{"platform list bad limit", func() error {
			_, err := queries.ListForPlatform(ctx, tenanttest.Platform(), StationFilter{}, -1)
			return err
		}, ErrInvalidQuery},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.run(); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
	if len(watches.calls) != 0 {
		t.Fatalf("no overlay read may happen before admission and platform read succeed: %d calls", len(watches.calls))
	}

	// Port failures are wrapped as read failures and never leak partial views.
	platform.err = errors.New("dynamodb: throttled")
	if _, err := queries.StationForTenant(ctx, tenantA(t), id); !errors.Is(err, ErrReadFailed) || !errors.Is(err, platform.err) {
		t.Fatalf("platform failure: %v", err)
	}
	if _, err := queries.ListForPlatform(ctx, tenanttest.Platform(), StationFilter{}, 5); !errors.Is(err, ErrReadFailed) {
		t.Fatalf("platform list failure: %v", err)
	}
	platform.err = nil
	watches.err = errors.New("dynamodb: unavailable")
	if _, err := queries.StationForTenant(ctx, tenantA(t), id); !errors.Is(err, ErrReadFailed) {
		t.Fatalf("watch failure: %v", err)
	}
	if _, err := queries.ListForTenant(ctx, tenantA(t), StationFilter{}, 5); !errors.Is(err, ErrReadFailed) {
		t.Fatalf("watch list failure: %v", err)
	}
	watches.err = nil
	// A reader that answers with a foreign or empty snapshot is a defect,
	// not data.
	foreign := fixtureStation(t, "7777", "", false)
	platform.override = func(domain.StationId) (StationRecord, error) { return foreign, nil }
	if _, err := queries.StationForTenant(ctx, tenantA(t), id); !errors.Is(err, ErrReadFailed) {
		t.Fatalf("foreign snapshot: %v", err)
	}
	platform.override = func(domain.StationId) (StationRecord, error) { return StationRecord{}, nil }
	if _, err := queries.StationForPlatform(ctx, tenanttest.Platform(), id); !errors.Is(err, ErrReadFailed) {
		t.Fatalf("empty snapshot: %v", err)
	}
	platform.override = nil
	// A list reader that returns more than asked, or an empty snapshot, is refused.
	over := newFakePlatform(record, fixtureStation(t, "1", "", false), fixtureStation(t, "2", "", false))
	over.listCap = 1
	overQueries := newQueries(t, over, watches)
	if _, err := overQueries.ListForPlatform(ctx, tenanttest.Platform(), StationFilter{}, 1); !errors.Is(err, ErrReadFailed) {
		t.Fatalf("over-limit list: %v", err)
	}
	empty := newFakePlatform()
	empty.records[domain.StationId("epdk:0")] = StationRecord{}
	emptyQueries := newQueries(t, empty, watches)
	if _, err := emptyQueries.ListForPlatform(ctx, tenanttest.Platform(), StationFilter{}, 5); !errors.Is(err, ErrReadFailed) {
		t.Fatalf("empty list snapshot: %v", err)
	}
}

func TestTenantIsolationOverlayNeverCrossesScopes(t *testing.T) {
	queries, _, watches, record := pairedSetup(t)
	ctx := context.Background()
	pair := tenanttest.Paired(t)
	// The default paired fixtures lack the cpo.read grant: both are refused
	// identically, proving the grant check does not depend on the tenant.
	for name, tenant := range map[string]sharedkernel.TenantContext{"A": pair.A, "B": pair.B} {
		if _, err := queries.StationForTenant(ctx, tenant, record.Snapshot.Id()); !errors.Is(err, ErrForbidden) {
			t.Fatalf("tenant %s without grant: %v", name, err)
		}
	}
	viewA, err := queries.StationForTenant(ctx, tenantA(t), record.Snapshot.Id())
	if err != nil {
		t.Fatal(err)
	}
	viewB, err := queries.StationForTenant(ctx, tenantB(t), record.Snapshot.Id())
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range viewA.Overlay.Watches {
		if w.WatchId == "w-elsewhere" {
			t.Fatal("a watch on another station leaked into the view")
		}
	}
	if len(viewB.Overlay.Watches) != 0 {
		t.Fatalf("tenant B must not see tenant A's active watch with the same id: %+v", viewB.Overlay.Watches)
	}
	// Every overlay read carried the requesting tenant's own context and
	// nothing else; a reader is never asked for tenant A on behalf of B.
	for _, call := range watches.calls {
		if call.Principal().PrincipalKind() != sharedkernel.PrincipalKindActor {
			t.Fatal("overlay read without an actor principal")
		}
	}
	if watches.calls[len(watches.calls)-1].TenantId().String() != tenanttest.TenantBId {
		t.Fatal("last overlay read was not for tenant B")
	}
	// A stale or suspended admission never becomes a context at all, so the
	// query cannot receive one: constructing it fails closed in the kernel.
	denied := tenanttest.Decision(t, tenanttest.TenantAId, tenanttest.SubjectA)
	denied.Allowed = false
	if _, err := sharedkernel.NewTenantContext(tenanttest.Actor(t, tenanttest.SubjectA), denied); !errors.Is(err, sharedkernel.ErrAdmissionDenied) {
		t.Fatalf("denied admission must not build a context: %v", err)
	}
	forged := tenanttest.Decision(t, tenanttest.TenantBId, tenanttest.SubjectB)
	if _, err := sharedkernel.NewTenantContext(tenanttest.Actor(t, tenanttest.SubjectA), forged); !errors.Is(err, sharedkernel.ErrPrincipalMismatch) {
		t.Fatalf("a decision for another subject must not build a context: %v", err)
	}
}

func TestNewStationQueriesRequiresDependencies(t *testing.T) {
	platform := newFakePlatform()
	watches := newFakeWatches()
	if _, err := NewStationQueries(nil, watches, fixtureClock()); !errors.Is(err, ErrInvalidQuery) {
		t.Fatalf("nil platform: %v", err)
	}
	if _, err := NewStationQueries(platform, nil, fixtureClock()); !errors.Is(err, ErrInvalidQuery) {
		t.Fatalf("nil watches: %v", err)
	}
	if _, err := NewStationQueries(platform, watches, nil); !errors.Is(err, ErrInvalidQuery) {
		t.Fatalf("nil clock: %v", err)
	}
	if _, err := NewStationQueries(platform, watches, fixtureClock()); err != nil {
		t.Fatalf("valid: %v", err)
	}
}

func TestApplicationErrorStrings(t *testing.T) {
	wrapped := &Error{Code: CodeReadFailed, Detail: "platform station read failed", cause: errors.New("boom")}
	if wrapped.Error() != "cpointelligence/application: cpo.query.read_failed: platform station read failed: boom" {
		t.Fatalf("unexpected %q", wrapped.Error())
	}
	if ErrNotFound.Error() != "cpointelligence/application: cpo.query.not_found: no such platform fact" {
		t.Fatalf("unexpected %q", ErrNotFound.Error())
	}
	if errors.Is(wrapped, ErrNotFound) || !errors.Is(wrapped, ErrReadFailed) || wrapped.Is(errors.New("x")) {
		t.Fatal("Is misreports")
	}
}
