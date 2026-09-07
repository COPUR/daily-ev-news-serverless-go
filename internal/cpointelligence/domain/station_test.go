package domain

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

func TestCoordinates(t *testing.T) {
	c, err := NewCoordinates(41_008_238, 28_978_359)
	if err != nil || c.LatitudeMicroDegrees() != 41_008_238 || c.LongitudeMicroDegrees() != 28_978_359 {
		t.Fatalf("NewCoordinates: %+v %v", c, err)
	}
	same, _ := NewCoordinates(41_008_238, 28_978_359)
	other, _ := NewCoordinates(0, 0)
	if !c.Equal(same) || c.Equal(other) {
		t.Fatal("Equal misreports")
	}
	for _, tc := range [][2]int64{{90_000_001, 0}, {-90_000_001, 0}, {0, 180_000_001}, {0, -180_000_001}} {
		if _, err := NewCoordinates(tc[0], tc[1]); !errors.Is(err, ErrInvalidStation) {
			t.Errorf("NewCoordinates(%d, %d) = %v, want ErrInvalidStation", tc[0], tc[1], err)
		}
	}
	for _, tc := range [][2]int64{{90_000_000, 180_000_000}, {-90_000_000, -180_000_000}} {
		if _, err := NewCoordinates(tc[0], tc[1]); err != nil {
			t.Errorf("NewCoordinates(%d, %d): %v", tc[0], tc[1], err)
		}
	}
}

func TestSocketTypeAndStatusCodes(t *testing.T) {
	for _, socketType := range []SocketType{SocketTypeACType2, SocketTypeDCCCS, SocketTypeDCCHAdeMO} {
		parsed, err := ParseSocketType(socketType.String())
		if err != nil || parsed != socketType || !socketType.IsValid() {
			t.Errorf("socket type %v round trip failed: %v", socketType, err)
		}
	}
	if SocketTypeACType2.Connector() != ConnectorAC || SocketTypeDCCCS.Connector() != ConnectorDC || SocketTypeDCCHAdeMO.Connector() != ConnectorDC || SocketType(0).Connector() != ConnectorOther {
		t.Fatal("connector classes are wrong")
	}
	if _, err := ParseSocketType("DC_CCS"); !errors.Is(err, ErrInvalidSocket) {
		t.Fatalf("upstream code must not parse as a domain code: %v", err)
	}
	if SocketType(9).String() != "invalid" || SocketType(9).IsValid() {
		t.Fatal("invalid socket type misreports")
	}
	for _, status := range []SocketStatus{SocketStatusFree, SocketStatusInUse, SocketStatusReserved, SocketStatusFault, SocketStatusMaintenance, SocketStatusNonBusinessHours} {
		parsed, err := ParseSocketStatus(status.String())
		if err != nil || parsed != status || !status.IsValid() {
			t.Errorf("socket status %v round trip failed: %v", status, err)
		}
	}
	if _, err := ParseSocketStatus("FREE"); !errors.Is(err, ErrInvalidSocket) {
		t.Fatalf("upstream status must not parse as a domain code: %v", err)
	}
	if SocketStatus(9).String() != "invalid" {
		t.Fatal("invalid socket status misreports")
	}
}

func TestNewSocket(t *testing.T) {
	price := try(t, "TRY", "8.4567")
	eur := try(t, "EUR", "0.5")
	negative, _ := sharedkernel.NewMoneyMicro(-1, "TRY")
	valid := SocketInput{Id: "1", Type: SocketTypeDCCCS, PowerWatts: 180_000,
		Prices:       []TimedPrice{{Price: price, Start: windowFrom, End: windowTo}},
		Availability: []AvailabilityWindow{{Status: SocketStatusFree, Start: windowFrom, End: windowTo}}}
	s, err := NewSocket(valid)
	if err != nil {
		t.Fatalf("NewSocket: %v", err)
	}
	if s.Id() != "1" || s.Type() != SocketTypeDCCCS || s.PowerWatts() != 180_000 || len(s.Prices()) != 1 || len(s.Availability()) != 1 {
		t.Fatalf("unexpected socket %+v", s)
	}
	if got, ok := s.PriceAt(windowFrom.Add(time.Hour)); !ok || !got.Equal(price) {
		t.Fatalf("PriceAt inside window = %v %v", got, ok)
	}
	if _, ok := s.PriceAt(windowTo); ok {
		t.Fatal("window end is exclusive")
	}
	if status, ok := s.StatusAt(windowFrom); !ok || status != SocketStatusFree {
		t.Fatalf("StatusAt = %v %v", status, ok)
	}
	if _, ok := s.StatusAt(windowFrom.Add(-time.Second)); ok {
		t.Fatal("before the window there is no status")
	}
	many := make([]TimedPrice, MaxPricesPerSocket+1)
	for i := range many {
		many[i] = TimedPrice{Price: price, Start: windowFrom, End: windowTo}
	}
	manyWindows := make([]AvailabilityWindow, MaxAvailabilityPerSocket+1)
	for i := range manyWindows {
		manyWindows[i] = AvailabilityWindow{Status: SocketStatusFree, Start: windowFrom, End: windowTo}
	}
	cases := []struct {
		name string
		in   SocketInput
		want error
	}{
		{"bad id", SocketInput{Id: "a b", Type: SocketTypeDCCCS}, ErrInvalidId},
		{"bad type", SocketInput{Id: "1", Type: 0}, ErrInvalidSocket},
		{"too much power", SocketInput{Id: "1", Type: SocketTypeDCCCS, PowerWatts: MaxSocketPowerWatts + 1}, ErrInvalidSocket},
		{"too many prices", SocketInput{Id: "1", Type: SocketTypeDCCCS, Prices: many}, ErrInvalidSocket},
		{"too many windows", SocketInput{Id: "1", Type: SocketTypeDCCCS, Availability: manyWindows}, ErrInvalidSocket},
		{"zero price", SocketInput{Id: "1", Type: SocketTypeDCCCS, Prices: []TimedPrice{{Start: windowFrom, End: windowTo}}}, ErrInvalidSocket},
		{"negative price", SocketInput{Id: "1", Type: SocketTypeDCCCS, Prices: []TimedPrice{{Price: negative, Start: windowFrom, End: windowTo}}}, ErrInvalidSocket},
		{"mixed currency", SocketInput{Id: "1", Type: SocketTypeDCCCS, Prices: []TimedPrice{{Price: price, Start: windowFrom, End: windowTo}, {Price: eur, Start: windowFrom, End: windowTo}}}, ErrCurrencyMismatch},
		{"reversed price window", SocketInput{Id: "1", Type: SocketTypeDCCCS, Prices: []TimedPrice{{Price: price, Start: windowTo, End: windowFrom}}}, ErrInvalidSocket},
		{"zero price window", SocketInput{Id: "1", Type: SocketTypeDCCCS, Prices: []TimedPrice{{Price: price}}}, ErrInvalidSocket},
		{"overlong price window", SocketInput{Id: "1", Type: SocketTypeDCCCS, Prices: []TimedPrice{{Price: price, Start: windowFrom, End: windowFrom.AddDate(2, 0, 0)}}}, ErrInvalidSocket},
		{"bad status", SocketInput{Id: "1", Type: SocketTypeDCCCS, Availability: []AvailabilityWindow{{Status: 0, Start: windowFrom, End: windowTo}}}, ErrInvalidSocket},
		{"reversed availability window", SocketInput{Id: "1", Type: SocketTypeDCCCS, Availability: []AvailabilityWindow{{Status: SocketStatusFree, Start: windowTo, End: windowFrom}}}, ErrInvalidSocket},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewSocket(tc.in); !errors.Is(err, tc.want) {
				t.Fatalf("NewSocket = %v, want %v", err, tc.want)
			}
		})
	}
	// Equal start and end is a permitted zero-length window.
	if _, err := NewSocket(SocketInput{Id: "1", Type: SocketTypeACType2, Prices: []TimedPrice{{Price: price, Start: windowFrom, End: windowFrom}}}); err != nil {
		t.Fatalf("zero-length window: %v", err)
	}
	// Window times are normalized to UTC.
	local := windowFrom.In(time.FixedZone("TRT", 3*3600))
	normalized, err := NewSocket(SocketInput{Id: "1", Type: SocketTypeACType2, Prices: []TimedPrice{{Price: price, Start: local, End: local.Add(time.Hour)}}})
	if err != nil || normalized.Prices()[0].Start.Location() != time.UTC {
		t.Fatalf("windows must be UTC: %v", err)
	}
}

func TestParseExternalLink(t *testing.T) {
	for _, ok := range []string{"", "https://example.com/a?b=1", "http://example.org/"} {
		if _, err := ParseExternalLink(ok); err != nil {
			t.Errorf("ParseExternalLink(%q): %v", ok, err)
		}
	}
	for _, bad := range []string{"javascript:alert(1)", "data:text/html,x", "ftp://example.com/x", "//example.com/x", "https://user:pw@example.com/", "https://", "relative/path", "https://example.com/" + strings.Repeat("a", 2048), "https://example.com/\n"} {
		if _, err := ParseExternalLink(bad); !errors.Is(err, ErrInvalidStation) {
			t.Errorf("ParseExternalLink(%q) = %v, want ErrInvalidStation", bad, err)
		}
	}
	if !ExternalLink("").IsEmpty() || ExternalLink("https://x.example").IsEmpty() {
		t.Fatal("IsEmpty misreports")
	}
}

func TestNewStationSnapshot(t *testing.T) {
	s := station(t)
	in := stationInput(t)
	if s.IsZero() || s.Id() != in.Id || s.Revision() != FirstRevision || s.Title() != in.Title || s.Address() != in.Address || s.Phone() != in.Phone || s.Brand() != in.Brand || s.Operator() != in.Operator || !s.Coordinates().Equal(in.Coordinates) || len(s.Sockets()) != 2 || len(s.PaymentOptions()) != 2 || !s.Green() || s.Smart() || s.ReservationLink() != in.ReservationLink || !s.ReportLink().IsEmpty() || s.Provenance() != in.Provenance {
		t.Fatalf("getters disagree with input: %+v", s)
	}
	if s.Scope().Kind() != sharedkernel.ScopeKindPlatform {
		t.Fatal("a station snapshot is a platform fact")
	}
	if !s.AvailableAt(windowFrom.Add(time.Hour)) || s.AvailableAt(windowTo) {
		t.Fatal("AvailableAt is wrong")
	}
	types := s.SocketTypes()
	if len(types) != 2 || types[0] != SocketTypeACType2 || types[1] != SocketTypeDCCCS {
		t.Fatalf("SocketTypes = %v", types)
	}
	event := s.Accepted()
	if event.EventName() != "cpo.station.snapshot.accepted.v1" || event.StationId != s.Id() || event.Revision != 1 || event.Hash != s.Provenance().Hash() || !event.ObservedAt.Equal(observedAt) {
		t.Fatalf("unexpected event %+v", event)
	}
	var zero StationSnapshot
	if !zero.IsZero() || zero.AvailableAt(windowFrom) || len(zero.SocketTypes()) != 0 {
		t.Fatal("zero snapshot misbehaves")
	}
	// Returned slices are copies.
	s.Sockets()[0] = Socket{}
	if s.Sockets()[0].Id() != "1" {
		t.Fatal("Sockets must return a copy")
	}
}

func TestNewStationSnapshotRejects(t *testing.T) {
	eurSocket := func() Socket {
		sk, err := NewSocket(SocketInput{Id: "3", Type: SocketTypeACType2, Prices: []TimedPrice{{Price: try(t, "EUR", "0.5"), Start: windowFrom, End: windowTo}}})
		if err != nil {
			t.Fatal(err)
		}
		return sk
	}
	tooManySockets := make([]Socket, 0, MaxSocketsPerStation+1)
	for i := 0; i <= MaxSocketsPerStation; i++ {
		tooManySockets = append(tooManySockets, socket(t, "s"+strings.Repeat("x", i%3)+string(rune('a'+i%26))+string(rune('a'+(i/26)%26))+string(rune('a'+(i/676)%26)), SocketTypeACType2, 0, "", 0))
	}
	tooManyOptions := make([]string, MaxPaymentOptions+1)
	for i := range tooManyOptions {
		tooManyOptions[i] = "option"
	}
	cases := []struct {
		name   string
		mutate func(*StationSnapshotInput)
		want   error
	}{
		{"bad id", func(in *StationSnapshotInput) { in.Id = "nope" }, ErrInvalidStation},
		{"zero revision", func(in *StationSnapshotInput) { in.Revision = 0 }, ErrInvalidStation},
		{"empty title", func(in *StationSnapshotInput) { in.Title = "" }, ErrInvalidStation},
		{"long title", func(in *StationSnapshotInput) { in.Title = strings.Repeat("t", 501) }, ErrInvalidStation},
		{"control char title", func(in *StationSnapshotInput) { in.Title = "a\x00b" }, ErrInvalidStation},
		{"invalid utf8 title", func(in *StationSnapshotInput) { in.Title = "a\xffb" }, ErrInvalidStation},
		{"long address", func(in *StationSnapshotInput) { in.Address = strings.Repeat("a", 2001) }, ErrInvalidStation},
		{"long phone", func(in *StationSnapshotInput) { in.Phone = strings.Repeat("1", 81) }, ErrInvalidStation},
		{"long brand", func(in *StationSnapshotInput) { in.Brand = strings.Repeat("b", 301) }, ErrInvalidStation},
		{"bad operator", func(in *StationSnapshotInput) { in.Operator = "bad" }, ErrInvalidStation},
		{"provenance from another source", func(in *StationSnapshotInput) {
			in.Provenance = provenance(t, "other", "r", observedAt, "x")
		}, ErrInvalidStation},
		{"too many sockets", func(in *StationSnapshotInput) { in.Sockets = tooManySockets }, ErrInvalidStation},
		{"unconstructed socket", func(in *StationSnapshotInput) { in.Sockets = []Socket{{}} }, ErrInvalidStation},
		{"duplicate socket", func(in *StationSnapshotInput) { in.Sockets = append(in.Sockets, in.Sockets[0]) }, ErrInvalidStation},
		{"mixed currency across sockets", func(in *StationSnapshotInput) { in.Sockets = append(in.Sockets, eurSocket()) }, ErrCurrencyMismatch},
		{"too many payment options", func(in *StationSnapshotInput) { in.PaymentOptions = tooManyOptions }, ErrInvalidStation},
		{"empty payment option", func(in *StationSnapshotInput) { in.PaymentOptions = []string{""} }, ErrInvalidStation},
		{"bad reservation link", func(in *StationSnapshotInput) { in.ReservationLink = "javascript:alert(1)" }, ErrInvalidStation},
		{"bad report link", func(in *StationSnapshotInput) { in.ReportLink = "ftp://x" }, ErrInvalidStation},
		{"missing provenance", func(in *StationSnapshotInput) { in.Provenance = Provenance{} }, ErrInvalidStation},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := stationInput(t)
			tc.mutate(&in)
			if _, err := NewStationSnapshot(in); !errors.Is(err, tc.want) {
				t.Fatalf("NewStationSnapshot = %v, want %v", err, tc.want)
			}
		})
	}
	// Optional fields may be empty.
	in := stationInput(t)
	in.Operator, in.Brand, in.Address, in.Phone, in.Sockets, in.PaymentOptions, in.ReservationLink = "", "", "", "", nil, nil, ""
	if _, err := NewStationSnapshot(in); err != nil {
		t.Fatalf("minimal station must be valid: %v", err)
	}
}

func TestStationCorrect(t *testing.T) {
	current := station(t)
	next := stationInput(t)
	next.Revision = 2
	next.Title = "Example Charge — Sultanahmet (renamed)"
	next.Provenance = provenance(t, SourceEpdk, "2026-09-07 13:30:00", observedAt.Add(time.Hour), `{"id":4242,"rev":2}`)
	corrected, err := current.Correct(next)
	if err != nil || corrected.Revision() != 2 || corrected.Title() != next.Title || corrected.Id() != current.Id() {
		t.Fatalf("Correct: %+v %v", corrected, err)
	}
	cases := []struct {
		name   string
		mutate func(*StationSnapshotInput)
		want   error
	}{
		{"other station", func(in *StationSnapshotInput) { in.Id = "epdk:4243" }, ErrRevisionConflict},
		{"skipped revision", func(in *StationSnapshotInput) { in.Revision = 3 }, ErrRevisionConflict},
		{"same revision", func(in *StationSnapshotInput) { in.Revision = 1 }, ErrRevisionConflict},
		{"missing provenance", func(in *StationSnapshotInput) { in.Provenance = Provenance{} }, ErrInvalidStation},
		{"identical observation", func(in *StationSnapshotInput) {
			in.Provenance = provenance(t, SourceEpdk, "later", observedAt.Add(time.Hour), `{"id":4242,"rev":1}`)
		}, ErrRevisionConflict},
		{"older observation", func(in *StationSnapshotInput) {
			in.Provenance = provenance(t, SourceEpdk, "earlier", observedAt.Add(-time.Hour), `{"id":4242,"rev":0}`)
		}, ErrRevisionConflict},
		{"invalid next content", func(in *StationSnapshotInput) { in.Title = "" }, ErrInvalidStation},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := stationInput(t)
			in.Revision = 2
			in.Provenance = provenance(t, SourceEpdk, "2026-09-07 13:30:00", observedAt.Add(time.Hour), `{"id":4242,"rev":2}`)
			tc.mutate(&in)
			if _, err := current.Correct(in); !errors.Is(err, tc.want) {
				t.Fatalf("Correct = %v, want %v", err, tc.want)
			}
		})
	}
	var zero StationSnapshot
	if _, err := zero.Correct(next); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("zero.Correct = %v", err)
	}
}
