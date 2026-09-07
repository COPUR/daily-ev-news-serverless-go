package application

import (
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func TestPowerLabel(t *testing.T) {
	cases := map[uint32]string{0: "0 kW", 7_400: "7.4 kW", 22_000: "22 kW", 22_050: "22.05 kW", 180_000: "180 kW", 1: "0.001 kW", 999: "0.999 kW"}
	for watts, want := range cases {
		if got := powerLabel(watts); got != want {
			t.Errorf("powerLabel(%d) = %q, want %q", watts, got, want)
		}
	}
}

func TestSerializeStationMarkersAndCurrentValues(t *testing.T) {
	green := fixtureStation(t, "1", "", true)
	notGreen := fixtureStation(t, "2", "", false)
	busy := fixtureStation(t, "3", "", true, fixtureSocket(t, "1", domain.SocketTypeACType2, 22_000, "6.25", domain.SocketStatusInUse))
	platform := tenanttest.Platform()

	if view := SerializeStation(platform, green, nil, fixtureNow); view.Station.Marker != MarkerAvailableGreen || !view.Station.Available {
		t.Fatalf("green available marker: %+v", view.Station)
	}
	if view := SerializeStation(platform, notGreen, nil, fixtureNow); view.Station.Marker != MarkerAvailable {
		t.Fatalf("available marker: %q", view.Station.Marker)
	}
	if view := SerializeStation(platform, busy, nil, fixtureNow); view.Station.Marker != MarkerUnavailable || view.Station.Available {
		t.Fatalf("unavailable marker: %+v", view.Station)
	}
	// Outside every window nothing is current and the station is unavailable.
	later := SerializeStation(platform, green, nil, fixtureWindowTo.Add(time.Hour))
	if later.Station.Available || later.Station.Sockets[0].CurrentPrice != nil || later.Station.Sockets[0].CurrentStatus != nil {
		t.Fatalf("nothing is current outside the windows: %+v", later.Station.Sockets[0])
	}
	inside := SerializeStation(platform, green, nil, fixtureNow)
	first := inside.Station.Sockets[0]
	if first.CurrentPrice == nil || first.CurrentPrice.MicroUnits != 8_456_700 || first.CurrentPrice.Display != "8.4567" || first.CurrentPrice.Currency != "TRY" {
		t.Fatalf("current price: %+v", first.CurrentPrice)
	}
	if first.CurrentStatus == nil || first.CurrentStatus.Status != "free" || first.CurrentStatus.Tone != "success" {
		t.Fatalf("current status: %+v", first.CurrentStatus)
	}
	third := inside.Station.Sockets[2]
	if third.CurrentPrice != nil || third.CurrentStatus != nil || len(third.Prices) != 0 || len(third.Availability) != 0 || third.SocketType.Code != "dc_chademo" {
		t.Fatalf("socket without windows: %+v", third)
	}
	if inside.Station.Coordinates.Latitude != 41.008238 || inside.Station.Coordinates.LongitudeMicroDegrees != 28_978_359 {
		t.Fatalf("coordinates: %+v", inside.Station.Coordinates)
	}
	if inside.Freshness.AgeSeconds != 9000 || !inside.Freshness.ObservedAt.Equal(fixtureObservedAt) {
		t.Fatalf("freshness: %+v", inside.Freshness)
	}
	if inside.Station.OperatorId != "" || inside.Station.ReportUrl != "" || len(inside.Station.PaymentOptions) != 2 {
		t.Fatalf("optional fields: %+v", inside.Station)
	}
	// Freshness never goes negative and tolerates a zero observation time.
	future := green
	future.Freshness = Freshness{ObservedAt: fixtureNow.Add(time.Hour)}
	if SerializeStation(platform, future, nil, fixtureNow).Freshness.AgeSeconds != 0 {
		t.Fatal("age must not be negative")
	}
	unknown := green
	unknown.Freshness = Freshness{}
	if SerializeStation(platform, unknown, nil, fixtureNow).Freshness.AgeSeconds != 0 {
		t.Fatal("age of an unknown observation is zero")
	}
	// A station without payment options serializes an empty array, not null.
	bare, err := domain.NewStationSnapshot(domain.StationSnapshotInput{
		Id: "epdk:9", Revision: 1, Title: "Bare", Coordinates: green.Snapshot.Coordinates(), Provenance: green.Snapshot.Provenance(),
	})
	if err != nil {
		t.Fatal(err)
	}
	bareView := SerializeStation(platform, StationRecord{Snapshot: bare}, nil, fixtureNow)
	if bareView.Station.PaymentOptions == nil || bareView.Station.Sockets == nil || bareView.Station.SocketTypes == nil {
		t.Fatalf("empty collections must not be null: %+v", bareView.Station)
	}
	// The scope label is the kind only.
	tenantView := SerializeStation(tenantA(t).Scope(), green, &TenantOverlay{Watches: []WatchView{}}, fixtureNow)
	if tenantView.Scope != "tenant" || tenantView.Kind != StationViewKind {
		t.Fatalf("tenant view header: %+v", tenantView)
	}
	if SerializeMoney(sharedkernel.Money{}) != (MoneyDto{}) {
		t.Fatal("zero money serializes to the zero dto")
	}
}
