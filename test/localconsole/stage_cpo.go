package main

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The CPO stage is the CPO intelligence read pilot: platform station facts
// from the EPDK projection, each with the acting tenant's watch overlay. It
// is a read-only stage. No route mutates a station — the snapshot's only
// progression, a corrected revision n → n+1 (domain.StationSnapshot.Correct),
// is reachable by no route, and the watch command is M7 material with no use
// case here — so the pages offer no verbs and say so. The domain has no
// transition table to derive from; what the pages derive from the domain is
// the closed socket-type set the list filter offers, read from the constants.
//
// Everything a page shows comes from the wire contract in
// internal/cpointelligence/adapters/inbound (response.go, problem.go), read
// back exactly as a browser would read it.
//
// Two route families are mounted. The tenant family is the target surface.
// The platform family is harness-only: the adapter's package comment says no
// human principal can reach the platform scope through admission, because
// the shared kernel builds a platform-scoped context only for an allowlisted
// system service. This stage is the harness that hands the adapter such a
// context in-process (cpoPlatformContexts), which is the whole reason the
// family answers here and nowhere else.

type cpoStage struct {
	handler  *inbound.Handler
	stations *cpoStationSeed
	watches  *cpoWatchSeed
	log      *slog.Logger
}

// newCpoStage builds the read pilot's real adapter over two seeded in-memory
// readers. The context's only outbound adapter is the EPDK HTTP client
// (internal/cpointelligence/adapters/outbound), which the console must not
// call, and no in-memory reader ships with it, so the seeds below stand in
// for the projection: they are filled through their own Put methods, never
// by reaching past the application. The station seed is fixed at
// construction; tenant watches are seeded per tenant through
// seedTenantWatches, because a watch belongs to a tenant scope and the
// constructor is handed no tenant.
func newCpoStage(admission httpauth.AdmissionSource, clock sk.Clock, log *slog.Logger) (*cpoStage, error) {
	if admission == nil || clock == nil || log == nil {
		return nil, errors.New("localconsole: the CPO stage needs an admission source, a clock and a logger")
	}
	stations := newCpoStationSeed(clock)
	if err := seedCpoStations(stations, clock.Now()); err != nil {
		return nil, fmt.Errorf("localconsole: seeding CPO stations: %w", err)
	}
	watches := newCpoWatchSeed()
	queries, err := application.NewStationQueries(stations, watches, clock)
	if err != nil {
		return nil, err
	}
	seam, err := newCpoPlatformContexts()
	if err != nil {
		return nil, err
	}
	handler, err := inbound.NewHandler(queries, httpauth.RequestContextPrincipals{}, admission, clock, inbound.Options{
		MaxStaleness: admissionStaleness, Logger: log, PlatformContexts: seam,
	})
	if err != nil {
		return nil, err
	}
	return &cpoStage{handler: handler, stations: stations, watches: watches, log: log}, nil
}

func (s *cpoStage) Slug() string      { return "cpo" }
func (s *cpoStage) Name() string      { return "CPO stations" }
func (s *cpoStage) Templates() string { return cpoTemplates }
func (s *cpoStage) Summary() string {
	return "CPO intelligence read pilot: platform station facts from the EPDK projection, with this tenant's watch overlay on each. Read-only — no route mutates a station, and a corrected revision is reachable by no route."
}

// RefusalCopy adds the operator's words for the codes the read pilot's
// problem.go has and the shared set lacks. The shared codes it also answers
// with (unauthenticated, not_admitted, invalid_request) keep the shared copy,
// because a stage's entry replaces the console's for every stage.
func (s *cpoStage) RefusalCopy() map[string]string {
	return map[string]string{
		"station_not_found": "No such station in the platform projection. The link may be stale; go back to the list.",
		"read_failed":       "The station projection could not be read. Nothing you did caused this; retry, and if it persists the cause is in the console log.",
		"internal_error":    "The request could not be completed. Retry; the cause is in the console log, not in this page.",
	}
}

// Mount attaches the read pilot's real routes: both families, each with the
// collection and everything under it.
func (s *cpoStage) Mount(mux *http.ServeMux) {
	routes := s.handler.Routes()
	mux.Handle("/v1/tenants/{tenantId}/cpo/stations", routes)
	mux.Handle("/v1/tenants/{tenantId}/cpo/stations/", routes)
	mux.Handle("/v1/platform/cpo/stations", routes)
	mux.Handle("/v1/platform/cpo/stations/", routes)
}

// Pages are all GET: there is no mutation to redirect after, so this stage
// has no notices map and no ?ok flag. The literal /cpo/platform wins over
// /cpo/{stationId} by the mux's specificity rule, and a station id is
// source-qualified (<source>:<key>) so it can never spell "platform".
func (s *cpoStage) Pages(mux *http.ServeMux, c *Console) {
	mux.HandleFunc("GET /cpo", func(w http.ResponseWriter, r *http.Request) { s.list(w, r, c, false) })
	mux.HandleFunc("GET /cpo/platform", func(w http.ResponseWriter, r *http.Request) { s.list(w, r, c, true) })
	mux.HandleFunc("GET /cpo/platform/{stationId}", func(w http.ResponseWriter, r *http.Request) { s.detail(w, r, c, true) })
	mux.HandleFunc("GET /cpo/{stationId}", func(w http.ResponseWriter, r *http.Request) { s.detail(w, r, c, false) })
}

// --- the harness seam behind the platform family ------------------------------

// cpoPlatformContexts is the stage's implementation of the adapter's
// PlatformContextSource. It yields one system context, built in-process for
// the reconciler — the allowlisted service whose job is to read platform
// facts and compare, and the one the paired fixtures use — under the
// platform scope. No human principal can obtain this on the platform:
// httpauth derives tenant contexts only, and sk.NewSystemTenantContext is the
// kernel's sole platform-scoped constructor. The operator's own credential is
// still verified by the adapter before the seam is asked, and the seam
// refuses an unverified principal again rather than trust that order.
type cpoPlatformContexts struct {
	ctx sk.TenantContext
}

func newCpoPlatformContexts() (*cpoPlatformContexts, error) {
	ctx, err := sk.NewSystemTenantContext(sk.ServiceReconciler, sk.PlatformScope())
	if err != nil {
		return nil, fmt.Errorf("localconsole: building the harness platform context: %w", err)
	}
	return &cpoPlatformContexts{ctx: ctx}, nil
}

func (p *cpoPlatformContexts) PlatformContext(_ *http.Request, principal sk.Principal) (sk.TenantContext, error) {
	if !principal.Verified || principal.Subject == "" {
		return sk.TenantContext{}, errors.New("localconsole: the platform family needs a verified operator")
	}
	return p.ctx, nil
}

// --- the seeded readers -----------------------------------------------------

// cpoStationSeed is an in-memory PlatformStationReader for the harness. It
// checks IsPlatform and not merely validity, because the kernel carries both
// scopes in one type and a reader that only asked whether the scope was valid
// would serve a platform-owned read to a tenant scope. Records enter only
// through Put.
type cpoStationSeed struct {
	mu      sync.RWMutex
	clock   sk.Clock
	records map[domain.StationId]application.StationRecord
}

func newCpoStationSeed(clock sk.Clock) *cpoStationSeed {
	return &cpoStationSeed{clock: clock, records: map[domain.StationId]application.StationRecord{}}
}

// Put stores one platform record at its snapshot's identity. A later Put of
// the same station replaces it: the seed holds the latest accepted revision,
// as the projection would.
func (s *cpoStationSeed) Put(record application.StationRecord) error {
	if record.Snapshot.IsZero() {
		return errors.New("localconsole: a station seed needs a non-empty snapshot")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records[record.Snapshot.Id()] = record
	return nil
}

func (s *cpoStationSeed) Station(_ context.Context, scope sk.DataScope, id domain.StationId) (application.StationRecord, error) {
	if scope.Validate() != nil || !scope.IsPlatform() {
		return application.StationRecord{}, errors.New("localconsole: station seed read outside the platform scope")
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	record, ok := s.records[id]
	if !ok {
		return application.StationRecord{}, application.ErrNotFound
	}
	return record, nil
}

func (s *cpoStationSeed) ListStations(_ context.Context, scope sk.DataScope, filter application.StationFilter, limit int) ([]application.StationRecord, error) {
	if scope.Validate() != nil || !scope.IsPlatform() {
		return nil, errors.New("localconsole: station seed list outside the platform scope")
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := make([]string, 0, len(s.records))
	for id := range s.records {
		ids = append(ids, string(id))
	}
	sort.Strings(ids)
	now := s.clock.Now()
	out := []application.StationRecord{}
	for _, id := range ids {
		record := s.records[domain.StationId(id)]
		if !filter.Operator.IsZero() && record.Snapshot.Operator() != filter.Operator {
			continue
		}
		if filter.AvailableOnly && !record.Snapshot.AvailableAt(now) {
			continue
		}
		if len(filter.SocketTypes) > 0 && !cpoOffersAny(record.Snapshot, filter.SocketTypes) {
			continue
		}
		out = append(out, record)
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

func cpoOffersAny(station domain.StationSnapshot, wanted []domain.SocketType) bool {
	for _, want := range wanted {
		for _, have := range station.SocketTypes() {
			if want == have {
				return true
			}
		}
	}
	return false
}

// cpoWatchSeed is an in-memory TenantWatchReader partitioned by the tenant
// scope it is handed, the way a table adapter would build a tenant partition
// key. It never receives a tenant identity from anywhere but the context and
// never returns another scope's watches.
type cpoWatchSeed struct {
	mu      sync.RWMutex
	byScope map[string][]domain.WatchRef
}

func newCpoWatchSeed() *cpoWatchSeed { return &cpoWatchSeed{byScope: map[string][]domain.WatchRef{}} }

// Put stores watches under a tenant scope. A platform or invalid scope is
// refused: a watch is tenant-owned by definition.
func (w *cpoWatchSeed) Put(scope sk.DataScope, refs ...domain.WatchRef) error {
	if scope.Validate() != nil || !scope.IsTenant() {
		return errors.New("localconsole: a watch seed needs a tenant scope")
	}
	for _, ref := range refs {
		if ref.IsZero() {
			return errors.New("localconsole: a watch seed needs non-empty watch references")
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.byScope[scope.String()] = append(w.byScope[scope.String()], refs...)
	return nil
}

func (w *cpoWatchSeed) Watches(_ context.Context, tenant sk.TenantContext, _ []domain.StationId) ([]domain.WatchRef, error) {
	if tenant.IsZero() || tenant.Scope().Validate() != nil || !tenant.Scope().IsTenant() {
		return nil, errors.New("localconsole: watch seed read without a tenant context")
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	return append([]domain.WatchRef(nil), w.byScope[tenant.Scope().String()]...), nil
}

// --- the seed itself ----------------------------------------------------------

// The seeded stations. Four fictional stations under two fictional operators,
// chosen so that every marker the view can produce appears on the list page:
// a green available station, a plain available one, and two unavailable
// ones (a faulted socket, a socket under maintenance). Station 1001 also has
// a socket with no price or status window, so the detail page shows that
// sub-state. Identifiers are source-qualified, as the domain requires.
const (
	cpoSeedStationGreen       = "epdk:1001"
	cpoSeedStationAvailable   = "epdk:1002"
	cpoSeedStationFaulted     = "epdk:1003"
	cpoSeedStationMaintenance = "epdk:1004"
	cpoSeedOperatorExample    = "epdk:op-example"
	cpoSeedOperatorSample     = "epdk:op-sample"
	cpoSeedSourceRevision     = "2026-09-12 07:00:00"
	cpoSeedCurrency           = "TRY"
	// cpoSeedWindow is how far either side of the seed instant the price and
	// availability windows reach. Wide enough that a console started later
	// still sees them covering "now"; well inside the domain's one-year bound.
	cpoSeedWindow = 120 * 24 * time.Hour
)

type cpoSeedSocket struct {
	id     string
	kind   domain.SocketType
	watts  uint32
	price  string
	status domain.SocketStatus
}

type cpoSeedStation struct {
	id, title, address, brand, operator string
	latMicro, lonMicro                  int64
	green                               bool
	sockets                             []cpoSeedSocket
}

func cpoSeedStations() []cpoSeedStation {
	return []cpoSeedStation{
		{
			id: cpoSeedStationGreen, title: "Example Charge — Sultanahmet", address: "Binbirdirek Mh., Fatih, İstanbul",
			brand: "Example Charge", operator: cpoSeedOperatorExample, latMicro: 41_008_238, lonMicro: 28_978_359, green: true,
			sockets: []cpoSeedSocket{
				{"1", domain.SocketTypeDCCCS, 180_000, "8.4567", domain.SocketStatusFree},
				{"2", domain.SocketTypeACType2, 22_000, "6.25", domain.SocketStatusInUse},
				{"3", domain.SocketTypeDCCHAdeMO, 50_000, "", 0},
			},
		},
		{
			id: cpoSeedStationAvailable, title: "Example Charge — Kadıköy Rıhtım", address: "Caferağa Mh., Kadıköy, İstanbul",
			brand: "Example Charge", operator: cpoSeedOperatorExample, latMicro: 40_990_500, lonMicro: 29_023_100, green: false,
			sockets: []cpoSeedSocket{
				{"1", domain.SocketTypeACType2, 22_000, "6.25", domain.SocketStatusFree},
				{"2", domain.SocketTypeACType2, 11_000, "6.25", domain.SocketStatusReserved},
			},
		},
		{
			id: cpoSeedStationFaulted, title: "Sample Volt — Söğütözü", address: "Söğütözü Mh., Çankaya, Ankara",
			brand: "Sample Volt", operator: cpoSeedOperatorSample, latMicro: 39_910_700, lonMicro: 32_810_200, green: true,
			sockets: []cpoSeedSocket{
				{"1", domain.SocketTypeDCCCS, 120_000, "7.9", domain.SocketStatusFault},
				{"2", domain.SocketTypeACType2, 7_400, "5.9", domain.SocketStatusNonBusinessHours},
			},
		},
		{
			id: cpoSeedStationMaintenance, title: "Sample Volt — Bornova", address: "Kazımdirik Mh., Bornova, İzmir",
			brand: "Sample Volt", operator: cpoSeedOperatorSample, latMicro: 38_462_900, lonMicro: 27_216_300, green: false,
			sockets: []cpoSeedSocket{
				{"1", domain.SocketTypeDCCHAdeMO, 50_000, "", domain.SocketStatusMaintenance},
			},
		},
	}
}

// seedCpoStations writes the fixed station set through the seed's Put. Every
// value passes the domain's constructors first: the harness holds no fact the
// domain would refuse.
func seedCpoStations(store *cpoStationSeed, now time.Time) error {
	observedAt := now.Add(-time.Hour)
	from, to := now.Add(-cpoSeedWindow), now.Add(cpoSeedWindow)
	for _, seed := range cpoSeedStations() {
		id, err := domain.ParseStationId(seed.id)
		if err != nil {
			return err
		}
		operator, err := domain.ParseCpoOperatorId(seed.operator)
		if err != nil {
			return err
		}
		coordinates, err := domain.NewCoordinates(seed.latMicro, seed.lonMicro)
		if err != nil {
			return err
		}
		sockets := make([]domain.Socket, 0, len(seed.sockets))
		for _, sock := range seed.sockets {
			in := domain.SocketInput{Id: domain.SocketId(sock.id), Type: sock.kind, PowerWatts: sock.watts}
			if sock.price != "" {
				price, err := sk.ParseMoneyDecimal(sock.price, cpoSeedCurrency)
				if err != nil {
					return err
				}
				in.Prices = []domain.TimedPrice{{Price: price, Start: from, End: to}}
			}
			if sock.status != 0 {
				in.Availability = []domain.AvailabilityWindow{{Status: sock.status, Start: from, End: to}}
			}
			socket, err := domain.NewSocket(in)
			if err != nil {
				return err
			}
			sockets = append(sockets, socket)
		}
		reservation, err := domain.ParseExternalLink("https://reservations.example/stations/" + id.Key())
		if err != nil {
			return err
		}
		provenance, err := domain.NewProvenance(domain.SourceEpdk, cpoSeedSourceRevision, observedAt, domain.HashBytes([]byte(seed.id)))
		if err != nil {
			return err
		}
		snapshot, err := domain.NewStationSnapshot(domain.StationSnapshotInput{
			Id: id, Revision: domain.FirstRevision, Title: seed.title, Address: seed.address, Phone: "+90 850 000 00 00",
			Brand: seed.brand, Operator: operator, Coordinates: coordinates, Sockets: sockets,
			PaymentOptions: []string{"Credit card", "Mobile app"}, Green: seed.green, Smart: true,
			ReservationLink: reservation, Provenance: provenance,
		})
		if err != nil {
			return err
		}
		record := application.StationRecord{
			Snapshot:  snapshot,
			Freshness: application.Freshness{ObservedAt: observedAt, ProjectedAt: observedAt.Add(time.Minute), SourceRevision: cpoSeedSourceRevision},
		}
		if err := store.Put(record); err != nil {
			return err
		}
	}
	return nil
}

// seedTenantWatches gives one tenant a fixed pair of watches through the
// watch seed's own Put: a station watch on the green station and an operator
// watch on the second operator. The tenant is named by its raw id because
// that is what the console's configuration and the harness hold; it becomes
// a scope here and nowhere else. A tenant never seeded reads "not watched"
// on every station, which is honest: there is no watch command in this
// context to change that.
func (s *cpoStage) seedTenantWatches(tenant string) error {
	id, err := sk.ParseTenantId(tenant)
	if err != nil {
		return err
	}
	station, err := domain.NewWatchRef(domain.WatchRefInput{Id: "w-station", Version: 1, Kind: domain.WatchTargetStation, Station: cpoSeedStationGreen, Active: true})
	if err != nil {
		return err
	}
	operator, err := domain.NewWatchRef(domain.WatchRefInput{Id: "w-operator", Version: 1, Kind: domain.WatchTargetOperator, Operator: cpoSeedOperatorSample, Active: true})
	if err != nil {
		return err
	}
	return s.watches.Put(sk.TenantScope(id), station, operator)
}

// --- the wire contract, as this client reads it -------------------------------

type cpoViewWire struct {
	Kind      string           `json:"kind"`
	Scope     string           `json:"scope"`
	Station   cpoStationWire   `json:"station"`
	Overlay   *cpoOverlayWire  `json:"overlay"`
	Freshness cpoFreshnessWire `json:"freshness"`
}

type cpoListWire struct {
	Kind  string        `json:"kind"`
	Scope string        `json:"scope"`
	Items []cpoViewWire `json:"items"`
	Total int           `json:"total"`
	Limit int           `json:"limit"`
}

type cpoStationWire struct {
	Id             string             `json:"id"`
	Revision       uint64             `json:"revision"`
	Title          string             `json:"title"`
	Address        string             `json:"address"`
	Phone          string             `json:"phone"`
	Brand          string             `json:"brand"`
	OperatorId     string             `json:"operatorId"`
	Coordinates    cpoCoordinatesWire `json:"coordinates"`
	Green          bool               `json:"green"`
	Smart          bool               `json:"smart"`
	ReservationUrl string             `json:"reservationUrl"`
	ReportUrl      string             `json:"reportUrl"`
	PaymentOptions []string           `json:"paymentOptions"`
	Available      bool               `json:"available"`
	Marker         string             `json:"marker"`
	SocketTypes    []string           `json:"socketTypes"`
	Sockets        []cpoSocketWire    `json:"sockets"`
}

type cpoCoordinatesWire struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type cpoMoneyWire struct {
	Currency   string `json:"currency"`
	MicroUnits int64  `json:"microUnits"`
	Display    string `json:"display"`
}

type cpoPriceWindowWire struct {
	Price cpoMoneyWire `json:"price"`
	Start time.Time    `json:"start"`
	End   time.Time    `json:"end"`
}

type cpoAvailabilityWire struct {
	Status string    `json:"status"`
	Label  string    `json:"label"`
	Tone   string    `json:"tone"`
	Start  time.Time `json:"start"`
	End    time.Time `json:"end"`
}

type cpoSocketWire struct {
	Id         string `json:"id"`
	SocketType struct {
		Code  string `json:"code"`
		Label string `json:"label"`
	} `json:"socketType"`
	PowerWatts    uint32                `json:"powerWatts"`
	PowerLabel    string                `json:"powerLabel"`
	Prices        []cpoPriceWindowWire  `json:"prices"`
	Availability  []cpoAvailabilityWire `json:"availability"`
	CurrentPrice  *cpoMoneyWire         `json:"currentPrice"`
	CurrentStatus *cpoAvailabilityWire  `json:"currentStatus"`
}

type cpoOverlayWire struct {
	Watched bool           `json:"watched"`
	Watches []cpoWatchWire `json:"watches"`
}

type cpoWatchWire struct {
	WatchId string `json:"watchId"`
	Version uint64 `json:"version"`
	Target  string `json:"target"`
	Active  bool   `json:"active"`
}

type cpoFreshnessWire struct {
	ObservedAt     time.Time `json:"observedAt"`
	ProjectedAt    time.Time `json:"projectedAt"`
	SourceRevision string    `json:"sourceRevision"`
	AgeSeconds     int64     `json:"ageSeconds"`
}

// Presentation helpers on the wire types, so the templates never format a
// time or invent a placeholder themselves. A time is shown in UTC because the
// windows arrive in UTC; an age is the route's ageSeconds, not the page's
// clock.

func cpoStamp(t time.Time) string { return t.UTC().Format("2006-01-02 15:04:05 UTC") }

func (f cpoFreshnessWire) Observed() string  { return cpoStamp(f.ObservedAt) }
func (f cpoFreshnessWire) Projected() string { return cpoStamp(f.ProjectedAt) }
func (f cpoFreshnessWire) Age() string {
	d := time.Duration(f.AgeSeconds) * time.Second
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d s", f.AgeSeconds)
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	default:
		return fmt.Sprintf("%dh %02dm", int(d.Hours()), int(d.Minutes())%60)
	}
}

func (p cpoPriceWindowWire) From() string  { return cpoStamp(p.Start) }
func (p cpoPriceWindowWire) Until() string { return cpoStamp(p.End) }

func (a cpoAvailabilityWire) From() string  { return cpoStamp(a.Start) }
func (a cpoAvailabilityWire) Until() string { return cpoStamp(a.End) }

// --- what the list filter offers ------------------------------------------------

// cpoPageSizes is the bounded set of page sizes the list offers. The route's
// bound is the application's MaxPageSize; the page offers that and two
// smaller sizes, and a hand-typed value goes to the route untouched so that
// the route's refusal, not the page's, is what the operator sees.
var cpoPageSizes = []int{10, 25, application.MaxPageSize}

const cpoDefaultLimit = "25"

// cpoSocketTypes is the closed socket-type set, derived from the domain's
// constants: it starts at the first and stops at the first value the domain
// does not recognise. There is no transition table in this context; this is
// the one list a page derives from the domain, and a type the domain adds is
// offered without anyone editing the console.
func cpoSocketTypes() []string {
	var out []string
	for socketType := domain.SocketTypeACType2; socketType.IsValid(); socketType++ {
		out = append(out, socketType.String())
	}
	return out
}

// cpoFilter is what the operator asked for, echoed back into the form. It is
// never validated here: the route owns the query contract and answers
// invalid_request for a value outside it.
type cpoFilter struct {
	SocketTypes   []string
	AvailableOnly bool
	Operator      string
	Limit         string
}

func (f cpoFilter) Has(socketType string) bool {
	for _, chosen := range f.SocketTypes {
		if chosen == socketType {
			return true
		}
	}
	return false
}

// cpoListQuery reads the page's query and builds the route's, passing only
// the keys the route's closed contract names and only when the operator set
// them. limit is always sent: the route requires an explicit one.
func cpoListQuery(r *http.Request) (cpoFilter, url.Values) {
	in := r.URL.Query()
	filter := cpoFilter{Limit: strings.TrimSpace(in.Get("limit")), Operator: strings.TrimSpace(in.Get("operator"))}
	if filter.Limit == "" {
		filter.Limit = cpoDefaultLimit
	}
	filter.AvailableOnly = in.Get("availableOnly") == "true"
	for _, raw := range in["socketType"] {
		if raw = strings.TrimSpace(raw); raw != "" {
			filter.SocketTypes = append(filter.SocketTypes, raw)
		}
	}
	out := url.Values{"limit": {filter.Limit}}
	for _, socketType := range filter.SocketTypes {
		out.Add("socketType", socketType)
	}
	if filter.AvailableOnly {
		out.Set("availableOnly", "true")
	}
	if filter.Operator != "" {
		out.Set("operator", filter.Operator)
	}
	return filter, out
}

// --- pages ------------------------------------------------------------------------

// cpoStats is the page's tally of what the route returned — counts of what is
// on this page, never of the projection, because the route returns one
// bounded page and says nothing about the rest.
type cpoStats struct {
	Markers        []string
	ByMarker       map[string]int
	Watched        int
	OldestObserved string
}

func cpoStatsFor(list cpoListWire) cpoStats {
	stats := cpoStats{ByMarker: map[string]int{}}
	var oldest time.Time
	for _, item := range list.Items {
		stats.ByMarker[item.Station.Marker]++
		if item.Overlay != nil && item.Overlay.Watched {
			stats.Watched++
		}
		if oldest.IsZero() || item.Freshness.ObservedAt.Before(oldest) {
			oldest = item.Freshness.ObservedAt
		}
	}
	stats.Markers = sortedKeys(stats.ByMarker)
	if !oldest.IsZero() {
		stats.OldestObserved = cpoStamp(oldest)
	}
	return stats
}

type cpoListData struct {
	Platform    bool
	Base        string
	List        cpoListWire
	Filter      cpoFilter
	SocketTypes []string
	PageSizes   []int
	MaxLimit    int
	Stats       cpoStats
	// OtherHref is the same query on the other family's list page. It is
	// typed as a URL because it is already url.Values-encoded; left as a
	// string, the template would percent-encode the separators again.
	OtherHref template.URL
}

type cpoDetailData struct {
	Platform bool
	Base     string
	View     cpoViewWire
}

func (s *cpoStage) view() *stageView {
	return &stageView{Slug: s.Slug(), Name: s.Name(), Summary: s.Summary(), Current: true}
}

// collection is the route family a page calls and the page path it lives
// under. The tenant family needs a chosen tenant, taken from the navigation
// cookie and re-checked by the route against admission; the platform family
// needs no tenant, only an operator whose credential the adapter can verify.
func (s *cpoStage) collection(c *Console, r *http.Request, platform bool) (route, base string, ok bool) {
	if platform {
		if !c.operators.view(r, c.clock()).Selected {
			return "", "", false
		}
		return "/v1/platform/cpo/stations", "/cpo/platform", true
	}
	tenant := c.operators.tenant(r)
	if tenant == "" {
		return "", "", false
	}
	return "/v1/tenants/" + url.PathEscape(tenant) + "/cpo/stations", "/cpo", true
}

func (s *cpoStage) list(w http.ResponseWriter, r *http.Request, c *Console, platform bool) {
	route, base, ok := s.collection(c, r, platform)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	filter, query := cpoListQuery(r)
	rep := c.call(r, http.MethodGet, route+"?"+query.Encode(), nil)
	if !rep.OK() {
		c.refused(w, r, s, rep, base)
		return
	}
	var list cpoListWire
	if err := rep.Decode(&list); err != nil {
		c.refused(w, r, s, reply{Status: 500, Code: "unexpected_response", Message: err.Error()}, base)
		return
	}
	title, other := "CPO stations", "/cpo/platform"
	if platform {
		title, other = "CPO stations · platform (harness only)", "/cpo"
	}
	c.render(w, r, http.StatusOK, "cpo_list", page{Title: title, Stage: s.view(), Data: cpoListData{
		Platform: platform, Base: base, List: list, Filter: filter,
		SocketTypes: cpoSocketTypes(), PageSizes: cpoPageSizes, MaxLimit: application.MaxPageSize, Stats: cpoStatsFor(list),
		OtherHref: template.URL(other + "?" + query.Encode()),
	}})
}

func (s *cpoStage) detail(w http.ResponseWriter, r *http.Request, c *Console, platform bool) {
	route, base, ok := s.collection(c, r, platform)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	id := r.PathValue("stationId")
	rep := c.call(r, http.MethodGet, route+"/"+url.PathEscape(id), nil)
	if !rep.OK() {
		c.refused(w, r, s, rep, base)
		return
	}
	var view cpoViewWire
	if err := rep.Decode(&view); err != nil {
		c.refused(w, r, s, reply{Status: 500, Code: "unexpected_response", Message: err.Error()}, base)
		return
	}
	c.render(w, r, http.StatusOK, "cpo_detail", page{Title: "CPO · " + view.Station.Title, Stage: s.view(), Data: cpoDetailData{
		Platform: platform, Base: base, View: view,
	}})
}

// The templates. One list and one detail, each rendering the tenant family
// by default and the platform family when Data.Platform is set: the platform
// view is the same fact with a null overlay, and the page says so rather than
// drawing a second, more official-looking screen for it.
const cpoTemplates = `
{{define "cpo_list"}}{{template "layout_head" .}}
{{$d := .Data}}
<h1>{{if $d.Platform}}CPO stations · platform view{{else}}CPO stations{{end}}</h1>
<p class="muted">{{.Stage.Summary}}</p>
{{if $d.Platform}}
<div class="panel"><strong>Harness only.</strong> This page reads <code>/v1/platform/cpo/stations</code>, a route no deployable serves and no human principal can reach: the platform scope is built only for an allowlisted system service, and this console hands the route such a context in-process. What you see is the platform fact with no tenant overlay. <a href="{{$d.OtherHref}}">Back to the tenant view</a></div>
{{end}}
<form method="get" action="{{$d.Base}}">
<fieldset><legend>One bounded page of the projection</legend>
<label>Socket type <span class="muted">(the domain's closed set; any of the chosen)</span></label>
{{range $d.SocketTypes}}<label><input type="checkbox" name="socketType" value="{{.}}"{{if $d.Filter.Has .}} checked{{end}} style="width:auto"> <code>{{.}}</code></label>{{end}}
<label><input type="checkbox" name="availableOnly" value="true"{{if $d.Filter.AvailableOnly}} checked{{end}} style="width:auto"> Only stations with a free socket now</label>
<label>Operator <span class="muted">(source-qualified, <code>&lt;source&gt;:&lt;key&gt;</code>; anything else the route answers <code>invalid_request</code>)</span> <input name="operator" value="{{$d.Filter.Operator}}" placeholder="epdk:op-example"></label>
<label>Page size <select name="limit">{{range $d.PageSizes}}<option value="{{.}}"{{if eq (printf "%d" .) $d.Filter.Limit}} selected{{end}}>{{.}}</option>{{end}}</select></label>
<p class="muted">The route returns the first <em>limit</em> stations in id order and no continuation token: there is no next page until the query work package adds one. The size set here is the route's bound, 1 to {{$d.MaxLimit}}.</p>
</fieldset>
<button class="primary">Read the projection</button>
</form>

{{if $d.List.Items}}
<p class="muted">Scope <code>{{$d.List.Scope}}</code> · kind <code>{{$d.List.Kind}}</code> · first {{$d.List.Total}} of at most {{$d.List.Limit}} · on this page: {{range $d.Stats.Markers}}<span class="state">{{.}}</span> {{index $d.Stats.ByMarker .}} {{end}}{{if not $d.Platform}}· watched by this tenant {{$d.Stats.Watched}}{{end}} · oldest observation {{$d.Stats.OldestObserved}}</p>
<table>
<tr><th>Station</th><th>Title</th><th>Brand</th><th>Operator</th><th>Marker</th><th>Sockets</th>{{if not $d.Platform}}<th>Watched</th>{{end}}<th>Observed</th><th>Rev</th></tr>
{{range $d.List.Items}}{{$s := .Station}}<tr>
<td><a class="id" href="{{$d.Base}}/{{$s.Id}}">{{$s.Id}}</a></td>
<td>{{$s.Title}}</td><td class="muted">{{$s.Brand}}</td><td class="id">{{if $s.OperatorId}}{{$s.OperatorId}}{{else}}—{{end}}</td>
<td><span class="state">{{$s.Marker}}</span></td>
<td class="muted">{{join $s.SocketTypes ", "}}</td>
{{if not $d.Platform}}<td>{{if .Overlay}}{{if .Overlay.Watched}}yes{{else}}no{{end}}{{else}}—{{end}}</td>{{end}}
<td class="muted">{{.Freshness.Age}} ago</td><td>{{$s.Revision}}</td>
</tr>{{end}}
</table>
{{else}}<div class="empty">No stations match these filters in the platform projection. Clear the socket-type, available-only or operator filter to widen the page. Nothing can be done from here: the projection is refreshed by a platform sync that has no use case in this repository, so there is no "sync now".</div>{{end}}

{{if not $d.Platform}}
<h2>Harness only</h2>
<div class="panel">
<p class="muted">The adapter also mounts <code>/v1/platform/cpo/stations</code>: the same facts with no tenant overlay, for a system service under the platform scope. No operator can reach it on the platform; this console builds that context in-process so the family can be read at all.</p>
<div class="verbs"><a href="{{$d.OtherHref}}">Open the platform view</a></div>
</div>
{{end}}
{{template "layout_foot" .}}{{end}}

{{define "cpo_detail"}}{{template "layout_head" .}}
{{$d := .Data}}{{$v := .Data.View}}{{$s := .Data.View.Station}}
<h1>{{$s.Title}}</h1>
<p><span class="id">{{$s.Id}}</span> · <span class="state">{{$s.Marker}}</span> · revision {{$s.Revision}} · scope <code>{{$v.Scope}}</code> · kind <code>{{$v.Kind}}</code></p>
{{if $d.Platform}}<div class="panel"><strong>Harness only.</strong> The platform view of this station: the same fact, no tenant overlay, read through the in-process system context described on the list page. <a href="/cpo/{{$s.Id}}">Tenant view of this station</a></div>{{end}}

<div class="panel">
<p>{{$s.Brand}} · operator <span class="id">{{if $s.OperatorId}}{{$s.OperatorId}}{{else}}— (unresolved){{end}}</span></p>
<p class="muted">{{$s.Address}}{{if $s.Phone}} · {{$s.Phone}}{{end}} · {{printf "%.6f" $s.Coordinates.Latitude}}, {{printf "%.6f" $s.Coordinates.Longitude}}</p>
<p class="muted">{{if $s.Green}}Green energy · {{end}}{{if $s.Smart}}Smart charging · {{end}}{{if $s.Available}}A socket is free now{{else}}No socket is free now{{end}}{{if $s.PaymentOptions}} · pays by {{join $s.PaymentOptions ", "}}{{end}}</p>
{{if or $s.ReservationUrl $s.ReportUrl}}<p class="muted">{{if $s.ReservationUrl}}<a href="{{$s.ReservationUrl}}" rel="noreferrer">Reservation (external)</a>{{end}} {{if $s.ReportUrl}}<a href="{{$s.ReportUrl}}" rel="noreferrer">Report (external)</a>{{end}}</p>{{end}}
</div>

<h2>Freshness</h2>
<table>
<tr><th>Observed at source</th><th>Projected</th><th>Source revision</th><th>Age</th></tr>
<tr><td>{{$v.Freshness.Observed}}</td><td>{{$v.Freshness.Projected}}</td><td class="id">{{$v.Freshness.SourceRevision}}</td><td>{{$v.Freshness.Age}}</td></tr>
</table>
<p class="muted">A projection read is eventual: the age is the route's, measured from the observation the source reported. Re-reading may show a higher revision; the page names the one it shows and never refreshes on its own.</p>

<h2>Sockets</h2>
{{if $s.Sockets}}
<table>
<tr><th>Socket</th><th>Type</th><th>Power</th><th>Price now</th><th>Status now</th><th>Windows</th></tr>
{{range $s.Sockets}}<tr>
<td class="id">{{.Id}}</td><td>{{.SocketType.Label}} <span class="muted"><code>{{.SocketType.Code}}</code></span></td><td>{{.PowerLabel}}</td>
<td>{{with .CurrentPrice}}{{.Display}} {{.Currency}}{{else}}<span class="muted">— no price window covers now</span>{{end}}</td>
<td>{{with .CurrentStatus}}<span class="state">{{.Label}}</span> <span class="muted">{{.Tone}}</span>{{else}}<span class="muted">— no status window covers now</span>{{end}}</td>
<td>{{if or .Prices .Availability}}<details><summary>{{len .Prices}} price, {{len .Availability}} availability</summary>
{{range .Prices}}<div class="muted">{{.Price.Display}} {{.Price.Currency}} from {{.From}} until {{.Until}}</div>{{end}}
{{range .Availability}}<div class="muted"><span class="state">{{.Status}}</span> from {{.From}} until {{.Until}}</div>{{end}}
</details>{{else}}<span class="muted">none observed</span>{{end}}</td>
</tr>{{end}}
</table>
{{else}}<div class="empty">No sockets observed at this station.</div>{{end}}

{{if not $d.Platform}}
<h2>This tenant's watches</h2>
{{with $v.Overlay}}
{{if .Watched}}
<table>
<tr><th>Watch</th><th>Target</th><th>Version</th><th>Active</th></tr>
{{range .Watches}}<tr><td class="id">{{.WatchId}}</td><td>{{.Target}}</td><td>{{.Version}}</td><td>{{if .Active}}yes{{else}}no{{end}}</td></tr>{{end}}
</table>
<p class="muted">Watches are read under the admitted tenant's scope only; another tenant's watch on this same station is not here and cannot be.</p>
{{else}}<div class="empty">Not watched by this tenant. There is no control to add a watch: the watch command has no use case in this repository.</div>{{end}}
{{else}}<div class="empty">The route returned no overlay for a tenant view; that is not something this page can explain.</div>{{end}}
{{end}}

<h2>What can happen next</h2>
<div class="empty">Nothing from here. This is a read pilot: no route changes a station, and the snapshot's only progression — a corrected observation at revision {{$s.Revision}} + 1 — is reachable by no route. A page that offered a verb here would be offering one the route would refuse.</div>
<p><a href="{{$d.Base}}">Back to the list</a></p>
{{template "layout_foot" .}}{{end}}
`
