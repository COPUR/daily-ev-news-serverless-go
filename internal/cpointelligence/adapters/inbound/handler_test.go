package inbound_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// --- the two tenant routes ---------------------------------------------------------

func TestStationGetReturns200AndTheTenantView(t *testing.T) {
	r := newRig(t)
	resp, raw := r.get(tenantStations(tenanttest.TenantARaw) + "/" + sharedStationId)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	for header, want := range map[string]string{
		"Content-Type":           "application/json; charset=utf-8",
		"Cache-Control":          "no-store",
		"X-Content-Type-Options": "nosniff",
	} {
		if got := resp.Header.Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}

	var view wireView
	mustJSON(t, raw, &view)
	if view.Kind != "cpo.station.view.v1" || view.Scope != "tenant" {
		t.Fatalf("kind/scope = %q/%q", view.Kind, view.Scope)
	}
	s := view.Station
	if s.Id != sharedStationId || s.Revision != 1 || s.OperatorId != exampleOperator || s.Brand != "Example Charge" {
		t.Fatalf("station = %+v", s)
	}
	if !s.Available || s.Marker != "available-green" || !s.Green || !s.Smart {
		t.Errorf("availability = available:%v marker:%q green:%v smart:%v", s.Available, s.Marker, s.Green, s.Smart)
	}
	if len(s.SocketTypes) != 3 || len(s.Sockets) != 3 || len(s.PaymentOptions) != 2 {
		t.Errorf("socketTypes=%v sockets=%d paymentOptions=%v", s.SocketTypes, len(s.Sockets), s.PaymentOptions)
	}
	if s.Coordinates.Latitude != 41.008238 || s.Coordinates.Longitude != 28.978359 {
		t.Errorf("coordinates = %+v", s.Coordinates)
	}
	// The first socket has a current price and status; the third has neither.
	first, third := s.Sockets[0], s.Sockets[2]
	if first.CurrentPrice == nil || first.CurrentPrice.MicroUnits != 8_456_700 || first.CurrentPrice.Currency != "TRY" || first.CurrentPrice.Display != "8.4567" {
		t.Errorf("first socket price = %+v", first.CurrentPrice)
	}
	if first.CurrentStatus == nil || first.CurrentStatus.Status != "free" || first.CurrentStatus.Tone != "success" || first.PowerLabel != "180 kW" {
		t.Errorf("first socket status = %+v label %q", first.CurrentStatus, first.PowerLabel)
	}
	if third.CurrentPrice != nil || third.CurrentStatus != nil || third.SocketType.Code != "dc_chademo" {
		t.Errorf("third socket = %+v", third)
	}
	// The overlay is this tenant's: the station watch and the operator watch.
	if view.Overlay == nil || !view.Overlay.Watched || len(view.Overlay.Watches) != 2 {
		t.Fatalf("overlay = %+v", view.Overlay)
	}
	targets := map[string]string{}
	for _, w := range view.Overlay.Watches {
		targets[w.WatchId] = w.Target
		if !w.Active || w.Version != 2 {
			t.Errorf("watch %+v", w)
		}
	}
	if targets[sharedWatchId] != "station" || targets[operatorWatchId] != "operator" {
		t.Errorf("watch targets = %v", targets)
	}
	// Freshness is displayed, and the age is from the fixed clock.
	if view.Freshness.AgeSeconds != 3600 || view.Freshness.SourceRevision != sourceRevision || view.Freshness.ObservedAt.IsZero() {
		t.Errorf("freshness = %+v", view.Freshness)
	}
	// The path tenant reached admission as the question that was asked.
	if asked := r.admission.askedTenants(); len(asked) != 1 || asked[0] != tenanttest.TenantARaw {
		t.Errorf("admission was asked about %v", asked)
	}
}

func TestStationListReturns200AndOneBoundedPage(t *testing.T) {
	r := newRig(t)
	resp, raw := r.get(tenantStations(tenanttest.TenantARaw) + "?limit=10")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	var list wireList
	mustJSON(t, raw, &list)
	if list.Kind != "cpo.station.list.v1" || list.Scope != "tenant" {
		t.Fatalf("kind/scope = %q/%q", list.Kind, list.Scope)
	}
	if list.Total != 2 || len(list.Items) != list.Total || list.Limit != 10 {
		t.Fatalf("page header total=%d items=%d limit=%d", list.Total, len(list.Items), list.Limit)
	}
	// Station-id order, every item a full view with this tenant's overlay.
	if list.Items[0].Station.Id != sharedStationId || list.Items[1].Station.Id != otherStationId {
		t.Fatalf("order = %q, %q", list.Items[0].Station.Id, list.Items[1].Station.Id)
	}
	for _, item := range list.Items {
		if item.Kind != "cpo.station.view.v1" || item.Scope != "tenant" || item.Overlay == nil {
			t.Errorf("item %q = kind %q scope %q overlay %v", item.Station.Id, item.Kind, item.Scope, item.Overlay)
		}
	}
	if !list.Items[0].Overlay.Watched || list.Items[1].Overlay.Watched {
		t.Errorf("tenant A watches the shared station only: %+v / %+v", list.Items[0].Overlay, list.Items[1].Overlay)
	}
}

func TestStationListPassesEveryFilterToTheUseCase(t *testing.T) {
	r := newRig(t)
	resp, raw := r.get(tenantStations(tenanttest.TenantARaw) +
		"?socketType=dc_ccs&socketType=ac_type2&availableOnly=true&operator=" + exampleOperator + "&limit=5")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	filter, limit := r.platform.lastList()
	if len(filter.SocketTypes) != 2 || filter.SocketTypes[0] != domain.SocketTypeDCCCS || filter.SocketTypes[1] != domain.SocketTypeACType2 {
		t.Errorf("socket types = %v", filter.SocketTypes)
	}
	if !filter.AvailableOnly || filter.Operator != exampleOperator || limit != 5 {
		t.Errorf("filter = %+v limit %d", filter, limit)
	}
	var list wireList
	mustJSON(t, raw, &list)
	if list.Total != 1 || list.Items[0].Station.Id != sharedStationId || list.Limit != 5 {
		t.Errorf("filtered page = %+v", list)
	}

	// An empty page is a page, not an error.
	resp, raw = r.get(tenantStations(tenanttest.TenantARaw) + "?operator=epdk:op-nobody&limit=50")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	mustJSON(t, raw, &list)
	if list.Total != 0 || list.Items == nil || len(list.Items) != 0 {
		t.Errorf("empty page = %s", raw)
	}
}

// The wire type is its own; today it coincides with the application's read
// model byte for byte. That is a fact this test pins, so that a field renamed in
// the use case cannot silently rename itself in the API.
func TestWireShapeCoincidesWithTheReadModelToday(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()

	view, err := r.queries.StationForTenant(ctx, r.pair.A.Context, sharedStationId)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := json.Marshal(view)
	_, raw := r.get(tenantStations(tenanttest.TenantARaw) + "/" + sharedStationId)
	if !bytes.Equal(bytes.TrimSpace(raw), want) {
		t.Fatalf("view differs from the read model:\n%s\n%s", raw, want)
	}

	list, err := r.queries.ListForTenant(ctx, r.pair.A.Context, application.StationFilter{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	want, _ = json.Marshal(list)
	_, raw = r.get(tenantStations(tenanttest.TenantARaw) + "?limit=10")
	if !bytes.Equal(bytes.TrimSpace(raw), want) {
		t.Fatalf("list differs from the read model:\n%s\n%s", raw, want)
	}
}

// --- the closed request contract --------------------------------------------------

func TestTheQueryContractIsClosedAndEveryValueIsChecked(t *testing.T) {
	list := tenantStations(tenanttest.TenantARaw)
	get := list + "/" + sharedStationId
	cases := []struct {
		name string
		path string
	}{
		{"unknown query key on the list", list + "?limit=10&cursor=abc"},
		{"unknown query key on the detail", get + "?profile=mobile"},
		{"socket type outside the closed set", list + "?limit=10&socketType=tesla"},
		{"availableOnly that is not a bool", list + "?limit=10&availableOnly=maybe"},
		{"availableOnly with no value", list + "?limit=10&availableOnly="},
		{"availableOnly repeated", list + "?limit=10&availableOnly=true&availableOnly=false"},
		{"operator that is not source-qualified", list + "?limit=10&operator=nope"},
		{"operator with no value", list + "?limit=10&operator="},
		{"operator repeated", list + "?limit=10&operator=epdk:a&operator=epdk:b"},
		{"limit that is not an integer", list + "?limit=ten"},
		{"limit missing", list},
		{"limit zero", list + "?limit=0"},
		{"limit over the page bound", list + "?limit=51"},
		{"limit negative", list + "?limit=-1"},
		{"limit repeated", list + "?limit=5&limit=6"},
		{"station id without a source", list + "/4242"},
		{"station id with a bad source", list + "/EPDK:4242"},
		{"station id with a bad key", list + "/epdk:42%2042"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			resp, raw := r.get(tc.path)
			p := expectProblem(t, resp, raw, http.StatusBadRequest, "invalid_request")
			if p.Message != "the request is not a valid CPO station query" {
				t.Errorf("message = %q", p.Message)
			}
			// The rejected value is never repeated to the caller.
			if strings.Contains(string(raw), "tesla") || strings.Contains(string(raw), "maybe") || strings.Contains(string(raw), "ten") {
				t.Errorf("the refusal repeats the input: %s", raw)
			}
			if reads := r.platform.reads(); len(reads) != 0 {
				t.Errorf("an invalid query reached the platform reader %d time(s)", len(reads))
			}
		})
	}
}

func TestABodyOnAReadRouteIsRefusedWithoutBeingDecoded(t *testing.T) {
	r := newHarnessRig(t)
	body := []byte(`{"limit": 10, "tenantId": "` + tenanttest.TenantBRaw + `"}`)
	for _, path := range []string{
		tenantStations(tenanttest.TenantARaw) + "?limit=10",
		tenantStations(tenanttest.TenantARaw) + "/" + sharedStationId,
		platformStations + "?limit=10",
		platformStations + "/" + sharedStationId,
	} {
		resp, raw := r.do(http.MethodGet, path, body, [2]string{"Content-Type", "application/json"})
		expectProblem(t, resp, raw, http.StatusBadRequest, "invalid_request")
	}
	// A large body is refused the same way: the probe reads one byte, so the
	// refusal never depends on the body being read to its end.
	large := bytes.Repeat([]byte("a"), 128<<10)
	resp, raw := r.do(http.MethodGet, tenantStations(tenanttest.TenantARaw)+"?limit=10", large)
	expectProblem(t, resp, raw, http.StatusBadRequest, "invalid_request")
	if reads := r.platform.reads(); len(reads) != 0 {
		t.Errorf("a request with a body reached the platform reader %d time(s)", len(reads))
	}
}

// --- the closed refusal set -------------------------------------------------------

func TestErrorsMapToStableCodesAndCarryNoInternalDetail(t *testing.T) {
	list := tenantStations(tenanttest.TenantARaw)
	get := list + "/" + sharedStationId
	throttled := errors.New("dynamodb: throttled on TENANT#partition")
	cases := []struct {
		name       string
		arrange    func(r *rig)
		path       string
		wantStatus int
		wantCode   string
		wantMsg    string
	}{
		{"unknown station", func(*rig) {}, list + "/epdk:9999", http.StatusNotFound, "station_not_found", "no such station"},
		{"platform reader failure on the detail", func(r *rig) { r.platform.fail(throttled) }, get, http.StatusServiceUnavailable, "read_failed", "the station projection could not be read"},
		{"platform reader failure on the list", func(r *rig) { r.platform.fail(throttled) }, list + "?limit=10", http.StatusServiceUnavailable, "read_failed", "the station projection could not be read"},
		{"overlay reader failure on the detail", func(r *rig) { r.watches.fail(throttled) }, get, http.StatusServiceUnavailable, "read_failed", "the station projection could not be read"},
		{"overlay reader failure on the list", func(r *rig) { r.watches.fail(throttled) }, list + "?limit=10", http.StatusServiceUnavailable, "read_failed", "the station projection could not be read"},
		{"a foreign snapshot from the reader", func(r *rig) {
			r.platform.answerWith(func(domain.StationId) (application.StationRecord, error) {
				return stationRecord(t, otherStationId, otherOperator, false, r.pair.Now), nil
			})
		}, get, http.StatusServiceUnavailable, "read_failed", "the station projection could not be read"},
		{"an empty snapshot from the reader", func(r *rig) {
			r.platform.answerWith(func(domain.StationId) (application.StationRecord, error) {
				return application.StationRecord{}, nil
			})
		}, get, http.StatusServiceUnavailable, "read_failed", "the station projection could not be read"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			tc.arrange(r)
			resp, raw := r.get(tc.path)
			p := expectProblem(t, resp, raw, tc.wantStatus, tc.wantCode)
			if p.Message != tc.wantMsg {
				t.Errorf("message = %q, want %q", p.Message, tc.wantMsg)
			}
			for _, leak := range []string{"dynamodb", "TENANT#", "tnt_", "epdk:", "foreign", "empty", "cpointelligence"} {
				if strings.Contains(string(raw), leak) {
					t.Errorf("refusal leaks %q: %s", leak, raw)
				}
			}
		})
	}
}

func TestTheCauseGoesToTheLogAndNotTheBody(t *testing.T) {
	r := newRig(t)
	r.platform.fail(errors.New("dynamodb: throttled"))
	_, raw := r.get(tenantStations(tenanttest.TenantARaw) + "/" + sharedStationId)

	logs := r.logs.String()
	var line map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(logs)), &line); err != nil {
		t.Fatalf("the log is not one JSON line: %q", logs)
	}
	if line["errorCode"] != "read_failed" || line["status"] != float64(http.StatusServiceUnavailable) || line["method"] != http.MethodGet {
		t.Errorf("log line = %v", line)
	}
	// The cause is the typed chain (httpjson.Cause, SR-2): the application's
	// code and detail, then the port's error by kind. The port's own text is
	// not logged: an untyped error may name a key or quote a value.
	if cause, _ := line["cause"].(string); !strings.Contains(cause, "cpo.query.read_failed") || !strings.Contains(cause, "*errors.errorString") {
		t.Errorf("the cause is missing from the log: %v", line)
	}
	if cause, _ := line["cause"].(string); strings.Contains(cause, "dynamodb: throttled") {
		t.Errorf("the log carries an untyped error's text: %v", line)
	}
	if route, _ := line["route"].(string); !strings.Contains(route, "{tenantId}") {
		t.Errorf("the route pattern is missing from the log: %v", line)
	}
	// The tenant is a log attribute, never in the body.
	if scope, _ := line["scope"].(string); !strings.Contains(scope, tenanttest.TenantARaw) {
		t.Errorf("the tenant is missing from the log: %v", line)
	}
	if strings.Contains(string(raw), "throttled") || strings.Contains(string(raw), tenanttest.TenantARaw) {
		t.Errorf("the body carries the cause or the tenant: %s", raw)
	}
}

// --- the two harness-only platform routes ------------------------------------------

func TestPlatformRoutesRefuseEveryoneUntilAHarnessWiresASystemContext(t *testing.T) {
	r := newRig(t)
	for _, path := range []string{platformStations + "?limit=10", platformStations + "/" + sharedStationId} {
		resp, raw := r.get(path)
		expectProblem(t, resp, raw, http.StatusForbidden, "not_admitted")
	}
	if reads := r.platform.reads(); len(reads) != 0 {
		t.Errorf("an unwired platform route reached the platform reader %d time(s)", len(reads))
	}
}

func TestPlatformRoutesServeTheHarnessSystemContext(t *testing.T) {
	r := newHarnessRig(t)

	resp, raw := r.get(platformStations + "?limit=10")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list: status %d: %s", resp.StatusCode, raw)
	}
	var list wireList
	mustJSON(t, raw, &list)
	if list.Kind != "cpo.station.list.v1" || list.Scope != "platform" || list.Total != 2 || list.Limit != 10 {
		t.Fatalf("list header = %+v", list)
	}
	for _, item := range list.Items {
		if item.Overlay != nil || item.Scope != "platform" {
			t.Errorf("platform item %q carries an overlay: %+v", item.Station.Id, item.Overlay)
		}
	}

	resp, raw = r.get(platformStations + "/" + sharedStationId)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get: status %d: %s", resp.StatusCode, raw)
	}
	var asMap map[string]any
	mustJSON(t, raw, &asMap)
	if overlay, present := asMap["overlay"]; !present || overlay != nil {
		t.Errorf("overlay = %v (present %v), want an explicit null", overlay, present)
	}
	if asMap["scope"] != "platform" || asMap["kind"] != "cpo.station.view.v1" {
		t.Errorf("scope/kind = %v/%v", asMap["scope"], asMap["kind"])
	}
	// The platform fact is byte-identical to the tenant view of the same record.
	var platformView, tenantView wireView
	mustJSON(t, raw, &platformView)
	_, tenantRaw := r.get(tenantStations(tenanttest.TenantARaw) + "/" + sharedStationId)
	mustJSON(t, tenantRaw, &tenantView)
	p, _ := json.Marshal(platformView.Station)
	a, _ := json.Marshal(tenantView.Station)
	if !bytes.Equal(p, a) {
		t.Errorf("the platform fact differs between scopes:\n%s\n%s", p, a)
	}
	// No overlay was read for a platform view; the platform reads carried the
	// platform scope and nothing else.
	if reads := r.watches.reads(); len(reads) != 1 {
		t.Errorf("overlay reads = %d, want only the tenant view's", len(reads))
	}
	for _, scope := range r.platform.reads() {
		if !scope.Equal(sk.PlatformScope()) {
			t.Errorf("platform reader received %v", scope)
		}
	}
	if r.platformContexts.consulted() != 2 {
		t.Errorf("the harness seam was consulted %d time(s), want once per platform request", r.platformContexts.consulted())
	}
}

func TestPlatformRoutesStillVerifyThePrincipalFirst(t *testing.T) {
	r := newHarnessRig(t)
	r.principals.set(sk.Principal{}, errors.New("token verification failed"))
	for _, path := range []string{platformStations + "?limit=10", platformStations + "/" + sharedStationId} {
		resp, raw := r.get(path)
		expectProblem(t, resp, raw, http.StatusUnauthorized, "unauthenticated")
	}
	if r.platformContexts.consulted() != 0 {
		t.Error("an unverified principal reached the harness seam")
	}
}

// --- routing and wiring --------------------------------------------------------------

func TestUnknownRoutesAndMethodsAreNotServed(t *testing.T) {
	r := newRig(t)
	base := tenantStations(tenanttest.TenantARaw)

	if resp, _ := r.do(http.MethodPost, base, nil); resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST on the collection: %d, want 405", resp.StatusCode)
	}
	if resp, _ := r.do(http.MethodDelete, base+"/"+sharedStationId, nil); resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("DELETE on a station: %d, want 405", resp.StatusCode)
	}
	// The catalogue's untenanted path family (cpo.stations.list, API catalogue
	// 4.13) is not served here.
	if resp, _ := r.get("/v1/cpo/stations"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("the untenanted path: %d, want 404", resp.StatusCode)
	}
	if resp, _ := r.get(base + "/" + sharedStationId + "/sockets"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("an unknown sub-resource: %d, want 404", resp.StatusCode)
	}
	if resp, _ := r.get("/v1/platform/cpo/operators"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("an operation with no use case: %d, want 404", resp.StatusCode)
	}
}

func TestNewHandlerRefusesAnIncompleteWiring(t *testing.T) {
	pair := tenanttest.Paired(t)
	platform := newFakePlatform(pair.Now)
	queries, err := application.NewStationQueries(platform, newFakeWatches(), pair.Clock)
	if err != nil {
		t.Fatal(err)
	}
	principals, admission, clock := &stubPrincipals{}, &stubAdmission{}, pair.Clock
	good := inbound.Options{MaxStaleness: time.Minute}

	cases := map[string]func() (*inbound.Handler, error){
		"no queries":    func() (*inbound.Handler, error) { return inbound.NewHandler(nil, principals, admission, clock, good) },
		"no principals": func() (*inbound.Handler, error) { return inbound.NewHandler(queries, nil, admission, clock, good) },
		"no admission":  func() (*inbound.Handler, error) { return inbound.NewHandler(queries, principals, nil, clock, good) },
		"no clock":      func() (*inbound.Handler, error) { return inbound.NewHandler(queries, principals, admission, nil, good) },
		"unbounded staleness": func() (*inbound.Handler, error) {
			return inbound.NewHandler(queries, principals, admission, clock, inbound.Options{})
		},
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := build(); err == nil {
				t.Error("an incomplete wiring was accepted")
			}
		})
	}
	if _, err := inbound.NewHandler(queries, principals, admission, clock, good); err != nil {
		t.Errorf("a complete wiring was refused: %v", err)
	}
}
