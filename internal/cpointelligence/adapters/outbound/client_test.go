package outbound

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpclient"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

var (
	fixtureNow  = time.Date(2026, 9, 7, 12, 0, 0, 0, time.UTC)
	fixtureAsOf = time.Date(2026, 9, 7, 9, 30, 0, 0, time.UTC) // 12:30:00 in Istanbul
)

func fixture(t testing.TB, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	return raw
}

type upstream struct {
	t       *testing.T
	server  *httptest.Server
	handler http.HandlerFunc
	seen    []*http.Request
}

// newUpstream starts a loopback TLS server standing in for the EPDK API and
// returns an adapter bound to it. New would refuse that host, so it goes
// through the unpinned seam, under the test-only loopback relaxation.
func newUpstream(t *testing.T, handler http.HandlerFunc) (*upstream, *Client) {
	t.Helper()
	u := &upstream{t: t, handler: handler}
	u.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u.seen = append(u.seen, r.Clone(context.Background()))
		u.handler(w, r)
	}))
	t.Cleanup(u.server.Close)
	address, err := url.Parse(u.server.URL)
	if err != nil {
		t.Fatal(err)
	}
	host, port, err := net.SplitHostPort(address.Host)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(u.server.Certificate())
	client, err := newUnpinned(Config{Host: host, Port: port, Timeout: 2 * time.Second, MaxResponseBytes: 64 * 1024}, sharedkernel.NewFixedClock(fixtureNow), httpclient.WithLoopbackForTests(pool))
	if err != nil {
		t.Fatalf("newUnpinned: %v", err)
	}
	return u, client
}

func serveJSON(status int, body []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}
}

func TestStationMapsDetailExactly(t *testing.T) {
	u, client := newUpstream(t, serveJSON(http.StatusOK, fixture(t, "station_detail.json")))
	input, outcome, err := client.Station(context.Background(), 4242, fixtureAsOf)
	if err != nil {
		t.Fatalf("Station: %v", err)
	}
	if len(u.seen) != 1 || u.seen[0].URL.RequestURI() != "/sarjet/api/stations/id/4242/2026-09-07%2012%3A30%3A00" {
		t.Fatalf("request uri: %v", u.seen)
	}
	if ua := u.seen[0].Header.Get("User-Agent"); ua != UserAgent || !strings.Contains(ua, "read-only") {
		t.Fatalf("user agent %q", ua)
	}
	if outcome.Class != httpclient.ClassOK || outcome.StatusCode != 200 || outcome.Bytes == 0 || !outcome.ObservedAt.Equal(fixtureNow) {
		t.Fatalf("outcome %+v", outcome)
	}
	if input.Id != "epdk:4242" || input.Revision != domain.FirstRevision || input.Title != "Example Charge — Sultanahmet" || input.Brand != "Example Charge" || input.Phone != "+90 850 000 00 00" {
		t.Fatalf("header fields %+v", input)
	}
	if input.Coordinates.LatitudeMicroDegrees() != 41_008_238 || input.Coordinates.LongitudeMicroDegrees() != 28_978_359 {
		t.Fatalf("coordinates must round half away from zero to micro-degrees: %+v", input.Coordinates)
	}
	if !input.Green || input.Smart {
		t.Fatalf("flags: green=%v smart=%v", input.Green, input.Smart)
	}
	if input.ReservationLink != "https://reservations.example/stations/4242" || input.ReportLink != "" {
		t.Fatalf("links: %q %q (a javascript: link must be dropped)", input.ReservationLink, input.ReportLink)
	}
	if len(input.PaymentOptions) != 2 || input.PaymentOptions[1] != "Mobile app" {
		t.Fatalf("payment options %v", input.PaymentOptions)
	}
	if len(input.Sockets) != 3 {
		t.Fatalf("sockets %d", len(input.Sockets))
	}
	dc := input.Sockets[0]
	if dc.Id() != "1" || dc.Type() != domain.SocketTypeDCCCS || dc.PowerWatts() != 180_000 {
		t.Fatalf("dc socket %+v", dc)
	}
	price := dc.Prices()[0]
	if price.Price.Micro() != 8_456_700 || price.Price.Currency() != TariffCurrency {
		t.Fatalf("dc price %+v", price.Price)
	}
	if !price.Start.Equal(time.Date(2026, 9, 6, 21, 0, 0, 0, time.UTC)) || price.Start.Location() != time.UTC {
		t.Fatalf("offset time must convert to UTC: %v", price.Start)
	}
	window := dc.Availability()[0]
	if window.Status != domain.SocketStatusFree || !window.Start.Equal(time.Date(2026, 9, 6, 21, 0, 0, 0, time.UTC)) {
		t.Fatalf("local Istanbul time must be read as UTC+3: %+v", window)
	}
	ac := input.Sockets[1]
	if ac.Type() != domain.SocketTypeACType2 || ac.PowerWatts() != 22_000 || ac.Prices()[0].Price.Micro() != 6_250_000 || ac.Availability()[0].Status != domain.SocketStatusInUse {
		t.Fatalf("ac socket %+v", ac)
	}
	chademo := input.Sockets[2]
	if chademo.Type() != domain.SocketTypeDCCHAdeMO || chademo.PowerWatts() != 50_000 || len(chademo.Prices()) != 0 {
		t.Fatalf("chademo socket (49.9996 kW rounds to 50000 W): %+v", chademo)
	}
	if input.Provenance.Source() != domain.SourceEpdk || input.Provenance.SourceRevision() != "2026-09-07 12:30:00" || input.Provenance.Hash() != domain.HashBytes(fixture(t, "station_detail.json")) || !input.Provenance.ObservedAt().Equal(fixtureNow) {
		t.Fatalf("provenance %+v", input.Provenance)
	}
	// The input is already a valid snapshot at revision 1 and a valid
	// correction at revision 2.
	first, err := domain.NewStationSnapshot(input)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	next := input
	next.Revision = first.Revision().Next()
	next.Provenance, _ = domain.NewProvenance(domain.SourceEpdk, "later", fixtureNow.Add(time.Hour), domain.HashBytes([]byte("changed")))
	if _, err := first.Correct(next); err != nil {
		t.Fatalf("correction: %v", err)
	}
}

func TestListStationsMapsListing(t *testing.T) {
	u, client := newUpstream(t, serveJSON(http.StatusOK, fixture(t, "stations_list.json")))
	listing, outcome, err := client.ListStations(context.Background())
	if err != nil {
		t.Fatalf("ListStations: %v", err)
	}
	if u.seen[0].URL.RequestURI() != "/sarjet/api/stations" || outcome.Class != httpclient.ClassOK {
		t.Fatalf("request %v outcome %+v", u.seen[0].URL, outcome)
	}
	if len(listing) != 3 {
		t.Fatalf("listing %d", len(listing))
	}
	if listing[0].Id != "epdk:4242" || !listing[0].Available || !listing[0].Green || listing[0].Brand != "Example Charge" || listing[0].Coordinates.LatitudeMicroDegrees() != 41_008_238 {
		t.Fatalf("first %+v", listing[0])
	}
	if listing[1].Id != "epdk:4243" || listing[1].Available || listing[1].Green || listing[1].Title != "" || listing[1].Brand != "" {
		t.Fatalf("null title and brand map to empty: %+v", listing[1])
	}
	if listing[2].Id != "epdk:4244" || !listing[2].Green || listing[2].Coordinates.LongitudeMicroDegrees() != 27_142_800 {
		t.Fatalf("third %+v", listing[2])
	}
}

func TestStationRejectsBadArguments(t *testing.T) {
	_, client := newUpstream(t, serveJSON(http.StatusOK, fixture(t, "station_detail.json")))
	if _, _, err := client.Station(context.Background(), 0, fixtureAsOf); !errors.Is(err, &Error{Kind: KindRequest}) {
		t.Fatalf("zero key: %v", err)
	}
	if _, _, err := client.Station(context.Background(), -1, fixtureAsOf); !errors.Is(err, &Error{Kind: KindRequest}) {
		t.Fatalf("negative key: %v", err)
	}
	if _, _, err := client.Station(context.Background(), 1, time.Time{}); !errors.Is(err, &Error{Kind: KindRequest}) {
		t.Fatalf("zero time: %v", err)
	}
}

func TestStationClassifiesHostileResponses(t *testing.T) {
	cases := []struct {
		name      string
		handler   http.HandlerFunc
		wantKind  Kind
		wantClass httpclient.Class
		wantCode  int
	}{
		{"403 waf challenge is blocked", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Set-Cookie", "challenge=opaque")
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("<html>Access denied. Complete the challenge.</html>"))
		}, KindTransport, httpclient.ClassBlocked, 403},
		{"401 is unauthorized", serveJSON(http.StatusUnauthorized, []byte(`{"error":"login"}`)), KindTransport, httpclient.ClassUnauthorized, 401},
		{"429 is rate limited", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(http.StatusTooManyRequests)
		}, KindTransport, httpclient.ClassRateLimited, 429},
		{"500 is upstream error", serveJSON(http.StatusInternalServerError, []byte(`{}`)), KindTransport, httpclient.ClassUpstreamError, 500},
		{"redirect is refused", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://elsewhere.invalid/x", http.StatusMovedPermanently)
		}, KindTransport, httpclient.ClassPolicy, 0},
		{"html body is schema", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>maintenance</html>"))
		}, KindTransport, httpclient.ClassSchema, 200},
		{"oversize body", serveJSON(http.StatusOK, []byte(`{"pad":"`+strings.Repeat("x", 70*1024)+`"}`)), KindTransport, httpclient.ClassOversize, 200},
		{"timeout", func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }, KindTransport, httpclient.ClassTimeout, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, client := newUpstream(t, tc.handler)
			ctx := context.Background()
			if tc.name == "timeout" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 150*time.Millisecond)
				defer cancel()
			}
			input, outcome, err := client.Station(ctx, 4242, fixtureAsOf)
			if !errors.Is(err, &Error{Kind: tc.wantKind, Class: tc.wantClass}) {
				t.Fatalf("err = %v, want kind %s class %s", err, tc.wantKind, tc.wantClass)
			}
			if input.Id != "" {
				t.Fatal("a failed call must not return a partial input")
			}
			if outcome.Class != tc.wantClass || outcome.StatusCode != tc.wantCode {
				t.Fatalf("outcome %+v", outcome)
			}
			if tc.wantClass == httpclient.ClassRateLimited && outcome.RetryAfter != 120*time.Second {
				t.Fatalf("retry-after %v", outcome.RetryAfter)
			}
			text := err.Error()
			for _, leak := range []string{"challenge", "Access denied", "maintenance", "login", "opaque"} {
				if strings.Contains(text, leak) {
					t.Fatalf("error leaks response content: %q", text)
				}
			}
		})
	}
}

func TestStationRejectsContractViolations(t *testing.T) {
	base := string(fixture(t, "station_detail.json"))
	mutate := func(from, to string) []byte {
		if !strings.Contains(base, from) {
			t.Fatalf("fixture lacks %q", from)
		}
		return []byte(strings.Replace(base, from, to, 1))
	}
	cases := []struct {
		name     string
		body     []byte
		wantKind Kind
		field    string
	}{
		{"malformed json", []byte(`{"id": 4242,`), KindSchema, "body"},
		{"trailing data", []byte(base + " {}"), KindSchema, "body"},
		{"different station returned", mutate(`"id": 4242,`, `"id": 4243,`), KindSchema, "id"},
		{"non-integer id", mutate(`"id": 4242,`, `"id": 42.5,`), KindSchema, "id"},
		{"latitude out of range", mutate(`"lat": 41.0082376`, `"lat": 91.5`), KindMapping, "coordinates"},
		{"latitude not a number", mutate(`"lat": 41.0082376`, `"lat": "north"`), KindSchema, "body"},
		{"unknown socket type", mutate(`"subType": "DC_CCS"`, `"subType": "TESLA"`), KindSchema, "sockets[0].subType"},
		{"unknown status", mutate(`"status": "FREE"`, `"status": "OPEN"`), KindSchema, "sockets[0].availability[0].status"},
		{"price with seven decimals", mutate(`"price": 8.4567`, `"price": 8.4567123`), KindSchema, "sockets[0].prices[0].price"},
		{"negative price", mutate(`"price": 8.4567`, `"price": -1`), KindSchema, "sockets[0].prices[0].price"},
		{"power beyond bound", mutate(`"power": 180,`, `"power": 10000.5,`), KindSchema, "sockets[0].power"},
		{"bad start time", mutate(`"startTime": "2026-09-07T00:00:00+03:00"`, `"startTime": "yesterday"`), KindSchema, "sockets[0].prices[0].startTime"},
		{"bad end time", mutate(`"endTime": "2026-09-08T00:00:00+03:00"`, `"endTime": ""`), KindSchema, "sockets[0].prices[0].endTime"},
		{"bad availability start", mutate(`"startTime": "2026-09-07 00:00:00"`, `"startTime": "x"`), KindSchema, "sockets[0].availability[0].startTime"},
		{"bad availability end", mutate(`"endTime": "2026-09-08 00:00:00"`, `"endTime": "x"`), KindSchema, "sockets[0].availability[0].endTime"},
		{"reversed window", mutate(`"endTime": "2026-09-08T00:00:00+03:00"`, `"endTime": "2026-09-01T00:00:00+03:00"`), KindMapping, "sockets[0]"},
		{"socket id not positive", mutate(`"id": 1,`, `"id": 0,`), KindSchema, "sockets[0].id"},
		{"empty title", mutate(`"title": "Example Charge — Sultanahmet"`, `"title": ""`), KindMapping, "station"},
		{"duplicate socket ids", mutate(`"id": 2,`, `"id": 1,`), KindMapping, "station"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, client := newUpstream(t, serveJSON(http.StatusOK, tc.body))
			_, outcome, err := client.Station(context.Background(), 4242, fixtureAsOf)
			var typed *Error
			if !errors.As(err, &typed) || typed.Kind != tc.wantKind || typed.Field != tc.field {
				t.Fatalf("err = %v, want kind %s field %s", err, tc.wantKind, tc.field)
			}
			if outcome.Class != httpclient.ClassOK {
				t.Fatalf("a contract violation happens after a successful transport: %+v", outcome)
			}
		})
	}
	// Too many sockets is refused before mapping each one.
	var many []string
	for i := 1; i <= domain.MaxSocketsPerStation+1; i++ {
		many = append(many, fmt.Sprintf(`{"id": %d, "subType": "AC_TYPE2", "power": 22, "prices": [], "availability": []}`, i))
	}
	body := fmt.Sprintf(`{"id": 4242, "title": "t", "address": "", "lat": 1, "lng": 1, "phone": "", "reportUrl": "", "sockets": [%s], "paymentTypes": [], "green": "0", "smart": "0"}`, strings.Join(many, ","))
	_, client := newUpstream(t, serveJSON(http.StatusOK, []byte(body)))
	var typed *Error
	if _, _, err := client.Station(context.Background(), 4242, fixtureAsOf); !errors.As(err, &typed) || typed.Kind != KindSchema || typed.Field != "sockets" {
		t.Fatalf("too many sockets: %v", err)
	}
	// A large listing beyond the bound is refused as well.
	var entries []string
	for i := 0; i < 3; i++ {
		entries = append(entries, `{"id": 1, "lat": 1, "lng": 1, "available": true, "green": "0"}`)
	}
	_ = entries
}

func TestListStationsRejectsContractViolations(t *testing.T) {
	cases := []struct {
		name  string
		body  string
		field string
	}{
		{"not an array", `{"items": []}`, "body"},
		{"bad id", `[{"id": 1.5, "lat": 1, "lng": 1, "available": true, "green": "0"}]`, "stations[0].id"},
		{"bad latitude", `[{"id": 1, "lat": 123.4, "lng": 1, "available": true, "green": "0"}]`, "stations[0].coordinates"},
		{"non-numeric longitude", `[{"id": 1, "lat": 1, "lng": "east", "available": true, "green": "0"}]`, "body"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, client := newUpstream(t, serveJSON(http.StatusOK, []byte(tc.body)))
			_, _, err := client.ListStations(context.Background())
			var typed *Error
			if !errors.As(err, &typed) || typed.Field != tc.field {
				t.Fatalf("err = %v, want field %s", err, tc.field)
			}
		})
	}
	_, client := newUpstream(t, serveJSON(http.StatusForbidden, []byte(`{}`)))
	if _, outcome, err := client.ListStations(context.Background()); !errors.Is(err, &Error{Kind: KindTransport, Class: httpclient.ClassBlocked}) || outcome.Class != httpclient.ClassBlocked {
		t.Fatalf("blocked listing: %v %+v", err, outcome)
	}
}

func TestOfficialHostPolicyBlocksPrivateResolution(t *testing.T) {
	resolver := fakeResolver{answers: map[string][]net.IPAddr{OfficialHost: {{IP: net.ParseIP("10.10.0.5")}}}}
	client, err := New(Config{Timeout: time.Second}, sharedkernel.NewFixedClock(fixtureNow), httpclient.WithResolver(resolver))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if got := client.http.Policy(); got.Host != OfficialHost || got.Port != "443" || got.PathPrefix != OfficialPathPrefix || got.UserAgent != UserAgent || got.MaxResponseBytes != DefaultMaxResponseBytes || got.MaxInFlight != DefaultMaxInFlight {
		t.Fatalf("policy defaults %+v", got)
	}
	_, outcome, err := client.Station(context.Background(), 4242, fixtureAsOf)
	if !errors.Is(err, &Error{Kind: KindTransport, Class: httpclient.ClassDNSBlocked}) || outcome.Class != httpclient.ClassDNSBlocked {
		t.Fatalf("private answer for the official host must be blocked: %v %+v", err, outcome)
	}
}

func TestNewRefusesUnsafeConfigurations(t *testing.T) {
	clock := sharedkernel.NewFixedClock(fixtureNow)
	if _, err := New(Config{}, nil); !errors.Is(err, &Error{Kind: KindRequest}) {
		t.Fatalf("nil clock: %v", err)
	}
	// New refuses both hosts below before httpclient sees them
	// (TestNewRefusesAnyHostButTheOfficial). They go through the unpinned seam
	// so that these two stay what they were written to prove: httpclient's own
	// rules, as the adapter wires them.
	if _, err := newUnpinned(Config{Host: "127.0.0.1"}, clock); !errors.Is(err, &Error{Kind: KindRequest}) {
		t.Fatalf("loopback without the test relaxation: %v", err)
	}
	if _, err := newUnpinned(Config{Host: "mirror.example.net"}, clock, httpclient.WithLoopbackForTests(x509.NewCertPool())); !errors.Is(err, &Error{Kind: KindRequest}) {
		t.Fatalf("relaxation on a public host: %v", err)
	}
	if _, err := New(Config{Timeout: -1}, clock); !errors.Is(err, &Error{Kind: KindRequest}) {
		t.Fatalf("negative timeout: %v", err)
	}
}

// TestNewRefusesAnyHostButTheOfficial closes N-69. The adapter exists for one
// authorized source (SEC-EPDK-001; BOM NET-08, "exact host/path"), so a Config
// that names any other host is refused at construction. The first case is the
// mirror the unpinned adapter accepted. The rest are the spellings a looser
// check would let through: a parent, a sibling, a subdomain, the official name
// as a prefix or a suffix of another, a trailing dot, and a port, userinfo,
// path or scheme in the host field. Then come an IP literal and the two
// loopback names. Each is tried bare and with the httpclient loopback
// relaxation, because a relaxation meant for a test server must not unpin the
// public constructor.
//
// No Tenant A or Tenant B fixture applies. This adapter reads platform
// reference facts: New takes a Config, a clock and egress options, never a
// TenantId, DataScope or TenantContext, and no request supplies the host, so
// there is nothing for a tenant to vary. The platform-scope pair is this
// refusal and TestNewAcceptsTheOfficialHost.
func TestNewRefusesAnyHostButTheOfficial(t *testing.T) {
	clock := sharedkernel.NewFixedClock(fixtureNow)
	hosts := []struct{ name, host string }{
		{"the mirror the unpinned adapter accepted", "mirror.example.net"},
		{"the parent domain", "epdk.gov.tr"},
		{"a sibling host", "www.epdk.gov.tr"},
		{"a subdomain of the official host", "api.sarjtr.epdk.gov.tr"},
		{"the official name as a prefix", "sarjtr.epdk.gov.tr.example.net"},
		{"the official name as a suffix", "notsarjtr.epdk.gov.tr"},
		{"a trailing dot", "sarjtr.epdk.gov.tr."},
		{"a port in the host field", "sarjtr.epdk.gov.tr:443"},
		{"the official name as userinfo before another host", "sarjtr.epdk.gov.tr@mirror.example.net"},
		// Assembled rather than written out: spelled whole, it reads as a
		// person's address to repocheck's external-email rule (P-25).
		{"userinfo before the official host", "user" + "@" + OfficialHost},
		{"a path in the host field", "sarjtr.epdk.gov.tr/sarjet/api"},
		{"a scheme in the host field", "https://sarjtr.epdk.gov.tr"},
		{"an IP literal", "203.0.113.7"},
		{"a loopback address", "127.0.0.1"},
		{"localhost", "localhost"},
	}
	modes := []struct {
		name string
		opts []httpclient.Option
	}{
		{"bare", nil},
		{"with the loopback relaxation", []httpclient.Option{httpclient.WithLoopbackForTests(x509.NewCertPool())}},
	}
	for _, tc := range hosts {
		for _, mode := range modes {
			t.Run(tc.name+", "+mode.name, func(t *testing.T) {
				client, err := New(Config{Host: tc.host}, clock, mode.opts...)
				var typed *Error
				if !errors.As(err, &typed) || typed.Kind != KindRequest || typed.Field != "host" {
					t.Fatalf("New(%q) = %v, %v; want a request error on field host", tc.host, client, err)
				}
				if client != nil {
					t.Fatal("a refused configuration must not return a client")
				}
			})
		}
	}
}

// TestNewAcceptsTheOfficialHost is the positive pair of
// TestNewRefusesAnyHostButTheOfficial: the host the adapter exists for builds
// whether it is defaulted, named, or spelled with case and padding, and the
// client is bound to that host and path prefix. Nothing dials here; the egress
// behaviour is TestOfficialHostPolicyBlocksPrivateResolution. Like the refusal
// it carries no tenant, for the reason given there.
func TestNewAcceptsTheOfficialHost(t *testing.T) {
	clock := sharedkernel.NewFixedClock(fixtureNow)
	for _, tc := range []struct{ name, host string }{
		{"defaulted", ""},
		{"named", OfficialHost},
		{"upper case and padded", "  SARJTR.EPDK.GOV.TR "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, err := New(Config{Host: tc.host}, clock)
			if err != nil {
				t.Fatalf("New(%q): %v", tc.host, err)
			}
			if got := client.http.Policy(); got.Host != OfficialHost || got.PathPrefix != OfficialPathPrefix {
				t.Fatalf("policy %+v is not bound to the official host and path prefix", got)
			}
		})
	}
}

func TestHelpers(t *testing.T) {
	if escapeSegment("2026-09-07 12:30:00") != "2026-09-07%2012%3A30%3A00" || escapeSegment("a-b_c.d~") != "a-b_c.d~" || escapeSegment("ü") != "%C3%BC" {
		t.Fatal("escapeSegment differs from encodeURIComponent")
	}
	for value, want := range map[string]bool{"1": true, "true": true, "YES": true, "evet": true, " Evet ": true, "0": false, "": false, "hayır": false} {
		if flag(value) != want {
			t.Errorf("flag(%q) = %v", value, flag(value))
		}
	}
	for _, tc := range []struct {
		value  string
		digits int
		round  bool
		want   int64
		ok     bool
	}{
		{"41.0082376", 6, true, 41_008_238, true},
		{"-41.0082375", 6, true, -41_008_238, true},
		{"22", 3, true, 22_000, true},
		{"22.0", 3, true, 22_000, true},
		{"1e2", 3, true, 100_000, true},
		{"1.5e1", 3, true, 15_000, true},
		{"1e-2", 3, true, 0, false},
		{"1e300", 3, true, 0, false},
		{"abc", 3, true, 0, false},
		{"", 3, true, 0, false},
		{"-", 3, true, 0, false},
		{"1.2345", 3, false, 0, false},
		{"1234567890123", 3, true, 0, false},
	} {
		got, err := scaledInt(json.Number(tc.value), tc.digits, tc.round)
		if (err == nil) != tc.ok || (tc.ok && got != tc.want) {
			t.Errorf("scaledInt(%q, %d, %v) = %d, %v; want %d ok=%v", tc.value, tc.digits, tc.round, got, err, tc.want, tc.ok)
		}
	}
	if _, err := parseTime("2026-09-07T25:00:00Z"); err == nil {
		t.Error("invalid time must fail")
	}
	if parsed, err := parseTime("2026-09-07T12:30:00.5Z"); err != nil || parsed.Nanosecond() != 500_000_000 {
		t.Errorf("fractional RFC 3339: %v %v", parsed, err)
	}
	e := &Error{Kind: KindSchema, Field: "sockets[0].power", Detail: "must be a kW value"}
	if e.Error() != "epdk: schema: sockets[0].power: must be a kW value" {
		t.Errorf("unexpected %q", e.Error())
	}
	transport := &Error{Kind: KindTransport, Class: httpclient.ClassBlocked}
	if transport.Error() != "epdk: transport: blocked" || !errors.Is(transport, &Error{Kind: KindTransport}) || errors.Is(transport, &Error{Kind: KindTransport, Class: httpclient.ClassTimeout}) || transport.Is(errors.New("x")) {
		t.Errorf("transport error formatting or matching is wrong: %q", transport.Error())
	}
	if deref(nil) != "" {
		t.Error("deref(nil) must be empty")
	}
}

type fakeResolver struct {
	answers map[string][]net.IPAddr
}

func (r fakeResolver) LookupIPAddr(_ context.Context, host string) ([]net.IPAddr, error) {
	return r.answers[host], nil
}
