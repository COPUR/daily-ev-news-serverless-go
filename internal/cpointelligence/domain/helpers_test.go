package domain

import (
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

var (
	observedAt = time.Date(2026, 9, 7, 9, 30, 0, 0, time.UTC)
	windowFrom = time.Date(2026, 9, 7, 0, 0, 0, 0, time.UTC)
	windowTo   = time.Date(2026, 9, 8, 0, 0, 0, 0, time.UTC)
)

func try(t testing.TB, currency string, decimal string) sharedkernel.Money {
	t.Helper()
	m, err := sharedkernel.ParseMoneyDecimal(decimal, sharedkernel.Currency(currency))
	if err != nil {
		t.Fatalf("money %s %s: %v", decimal, currency, err)
	}
	return m
}

func provenance(t testing.TB, source SourceId, revision string, at time.Time, body string) Provenance {
	t.Helper()
	p, err := NewProvenance(source, revision, at, HashBytes([]byte(body)))
	if err != nil {
		t.Fatalf("provenance: %v", err)
	}
	return p
}

func socket(t testing.TB, id string, socketType SocketType, watts uint32, price string, status SocketStatus) Socket {
	t.Helper()
	in := SocketInput{Id: SocketId(id), Type: socketType, PowerWatts: watts}
	if price != "" {
		in.Prices = []TimedPrice{{Price: try(t, "TRY", price), Start: windowFrom, End: windowTo}}
	}
	if status != 0 {
		in.Availability = []AvailabilityWindow{{Status: status, Start: windowFrom, End: windowTo}}
	}
	s, err := NewSocket(in)
	if err != nil {
		t.Fatalf("socket %s: %v", id, err)
	}
	return s
}

func stationInput(t testing.TB) StationSnapshotInput {
	t.Helper()
	coords, err := NewCoordinates(41_008_238, 28_978_359)
	if err != nil {
		t.Fatalf("coordinates: %v", err)
	}
	return StationSnapshotInput{
		Id:          "epdk:4242",
		Revision:    FirstRevision,
		Title:       "Example Charge — Sultanahmet",
		Address:     "Binbirdirek Mh., Fatih, İstanbul",
		Phone:       "+90 850 000 00 00",
		Brand:       "Example Charge",
		Operator:    "epdk:op-example",
		Coordinates: coords,
		Sockets: []Socket{
			socket(t, "1", SocketTypeDCCCS, 180_000, "8.4567", SocketStatusFree),
			socket(t, "2", SocketTypeACType2, 22_000, "6.25", SocketStatusInUse),
		},
		PaymentOptions:  []string{"Credit card", "Mobile app"},
		Green:           true,
		Smart:           false,
		ReservationLink: "https://reservations.example/stations/4242",
		ReportLink:      "",
		Provenance:      provenance(t, SourceEpdk, "2026-09-07 12:30:00", observedAt, `{"id":4242,"rev":1}`),
	}
}

func station(t testing.TB) StationSnapshot {
	t.Helper()
	s, err := NewStationSnapshot(stationInput(t))
	if err != nil {
		t.Fatalf("station: %v", err)
	}
	return s
}

func tariffInput(t testing.TB, revision SnapshotRevision, lines ...TariffLine) TariffSnapshotInput {
	t.Helper()
	if len(lines) == 0 {
		lines = []TariffLine{
			{Code: "dc-180", Category: "DC", Label: "DC 180 kW", Connector: ConnectorDC, PricePerKwh: try(t, "TRY", "8.4567")},
			{Code: "ac-22", Category: "AC", Label: "AC 22 kW", Connector: ConnectorAC, PricePerKwh: try(t, "TRY", "6.25")},
		}
	}
	return TariffSnapshotInput{
		Operator:      "epdk:op-example",
		Revision:      revision,
		EffectiveFrom: windowFrom,
		Lines:         lines,
		Provenance:    provenance(t, SourceEpdk, "rev-"+string(rune('0'+revision)), observedAt.Add(time.Duration(revision)*time.Hour), "tariff-"+string(rune('0'+revision))),
	}
}
