package domain

import (
	"net/url"
	"sort"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Bounds mirror the upstream contract limits observed in the current
// platform's EPDK contract (stations ≤ 200 sockets, ≤ 100 payment options,
// title ≤ 500, address ≤ 2000, brand ≤ 300, phone ≤ 80, link ≤ 2048, power
// ≤ 10,000 kW). They are domain limits: a source value beyond them is
// rejected, never truncated.
const (
	MaxSocketsPerStation      = 200
	MaxPaymentOptions         = 100
	MaxPricesPerSocket        = 256
	MaxAvailabilityPerSocket  = 256
	MaxStationTitleLength     = 500
	MaxStationAddressLength   = 2000
	MaxBrandLength            = 300
	MaxPhoneLength            = 80
	MaxPaymentOptionLength    = 160
	MaxExternalLinkLength     = 2048
	MaxSocketPowerWatts       = 10_000_000
	MicroDegreesPerDegree     = 1_000_000
	maxLatitudeMicroDegrees   = 90 * MicroDegreesPerDegree
	maxLongitudeMicroDegrees  = 180 * MicroDegreesPerDegree
	maxAvailabilitySampleSpan = 366 * 24 * time.Hour
)

// Coordinates are WGS84 coordinates in integer micro-degrees.
type Coordinates struct {
	latMicro int64
	lonMicro int64
}

// NewCoordinates validates coordinates given in micro-degrees.
func NewCoordinates(latitudeMicroDegrees, longitudeMicroDegrees int64) (Coordinates, error) {
	if latitudeMicroDegrees < -maxLatitudeMicroDegrees || latitudeMicroDegrees > maxLatitudeMicroDegrees {
		return Coordinates{}, invalid(CodeInvalidStation, "latitude", "outside [-90, 90] degrees")
	}
	if longitudeMicroDegrees < -maxLongitudeMicroDegrees || longitudeMicroDegrees > maxLongitudeMicroDegrees {
		return Coordinates{}, invalid(CodeInvalidStation, "longitude", "outside [-180, 180] degrees")
	}
	return Coordinates{latMicro: latitudeMicroDegrees, lonMicro: longitudeMicroDegrees}, nil
}

// LatitudeMicroDegrees returns the latitude in micro-degrees.
func (c Coordinates) LatitudeMicroDegrees() int64 { return c.latMicro }

// LongitudeMicroDegrees returns the longitude in micro-degrees.
func (c Coordinates) LongitudeMicroDegrees() int64 { return c.lonMicro }

// Equal reports whether two coordinates are identical.
func (c Coordinates) Equal(other Coordinates) bool { return c == other }

// SocketType is the closed set of connector types the source reports.
type SocketType uint8

const (
	// SocketTypeACType2 is an AC Type 2 (IEC 62196-2) socket.
	SocketTypeACType2 SocketType = iota + 1
	// SocketTypeDCCCS is a DC Combined Charging System socket.
	SocketTypeDCCCS
	// SocketTypeDCCHAdeMO is a DC CHAdeMO socket.
	SocketTypeDCCHAdeMO
)

var socketTypeCodes = map[SocketType]string{
	SocketTypeACType2:   "ac_type2",
	SocketTypeDCCCS:     "dc_ccs",
	SocketTypeDCCHAdeMO: "dc_chademo",
}

// ParseSocketType parses a domain socket type code.
func ParseSocketType(code string) (SocketType, error) {
	for socketType, known := range socketTypeCodes {
		if known == code {
			return socketType, nil
		}
	}
	return 0, invalid(CodeInvalidSocket, "socketType", "unknown socket type code")
}

// IsValid reports whether the type is one of the closed set.
func (t SocketType) IsValid() bool { _, ok := socketTypeCodes[t]; return ok }

// String returns the stable code, or "invalid".
func (t SocketType) String() string {
	if code, ok := socketTypeCodes[t]; ok {
		return code
	}
	return "invalid"
}

// Connector returns the connector class of the socket type.
func (t SocketType) Connector() ConnectorClass {
	switch t {
	case SocketTypeACType2:
		return ConnectorAC
	case SocketTypeDCCCS, SocketTypeDCCHAdeMO:
		return ConnectorDC
	default:
		return ConnectorOther
	}
}

// SocketStatus is the closed set of availability states the source reports.
type SocketStatus uint8

const (
	// SocketStatusFree means the socket can start a session.
	SocketStatusFree SocketStatus = iota + 1
	// SocketStatusInUse means a session is active.
	SocketStatusInUse
	// SocketStatusReserved means the socket is held for a reservation.
	SocketStatusReserved
	// SocketStatusFault means the socket reported a fault.
	SocketStatusFault
	// SocketStatusMaintenance means the socket is under maintenance.
	SocketStatusMaintenance
	// SocketStatusNonBusinessHours means the site is closed.
	SocketStatusNonBusinessHours
)

var socketStatusCodes = map[SocketStatus]string{
	SocketStatusFree:             "free",
	SocketStatusInUse:            "in_use",
	SocketStatusReserved:         "reserved",
	SocketStatusFault:            "fault",
	SocketStatusMaintenance:      "maintenance",
	SocketStatusNonBusinessHours: "non_business_hours",
}

// ParseSocketStatus parses a domain socket status code.
func ParseSocketStatus(code string) (SocketStatus, error) {
	for status, known := range socketStatusCodes {
		if known == code {
			return status, nil
		}
	}
	return 0, invalid(CodeInvalidSocket, "status", "unknown socket status code")
}

// IsValid reports whether the status is one of the closed set.
func (s SocketStatus) IsValid() bool { _, ok := socketStatusCodes[s]; return ok }

// String returns the stable code, or "invalid".
func (s SocketStatus) String() string {
	if code, ok := socketStatusCodes[s]; ok {
		return code
	}
	return "invalid"
}

// TimedPrice is a per-kWh price valid within a window.
type TimedPrice struct {
	Price sharedkernel.Money
	Start time.Time
	End   time.Time
}

// AvailabilityWindow is a socket status valid within a window.
type AvailabilityWindow struct {
	Status SocketStatus
	Start  time.Time
	End    time.Time
}

func validWindow(start, end time.Time) bool {
	return !start.IsZero() && !end.IsZero() && !start.After(end) && end.Sub(start) <= maxAvailabilitySampleSpan
}

// Socket is a versioned child value of a station snapshot; it is never an
// independently mutable aggregate (domain document, StationSnapshot row).
type Socket struct {
	id           SocketId
	socketType   SocketType
	powerWatts   uint32
	prices       []TimedPrice
	availability []AvailabilityWindow
}

// SocketInput is the constructor input for a Socket.
type SocketInput struct {
	Id           SocketId
	Type         SocketType
	PowerWatts   uint32
	Prices       []TimedPrice
	Availability []AvailabilityWindow
}

// NewSocket validates a socket. Prices must share one currency, windows
// must be ordered and bounded, and power must be at most MaxSocketPowerWatts.
func NewSocket(in SocketInput) (Socket, error) {
	if _, err := ParseSocketId(string(in.Id)); err != nil {
		return Socket{}, err
	}
	if !in.Type.IsValid() {
		return Socket{}, invalid(CodeInvalidSocket, "socketType", "invalid socket type")
	}
	if in.PowerWatts > MaxSocketPowerWatts {
		return Socket{}, invalid(CodeInvalidSocket, "powerWatts", "exceeds 10,000 kW")
	}
	if len(in.Prices) > MaxPricesPerSocket {
		return Socket{}, invalid(CodeInvalidSocket, "prices", "more than 256 price windows")
	}
	if len(in.Availability) > MaxAvailabilityPerSocket {
		return Socket{}, invalid(CodeInvalidSocket, "availability", "more than 256 availability windows")
	}
	var currency sharedkernel.Currency
	prices := make([]TimedPrice, 0, len(in.Prices))
	for _, price := range in.Prices {
		if price.Price.IsZero() || price.Price.IsNegative() {
			return Socket{}, invalid(CodeInvalidSocket, "prices", "price must be a non-negative amount")
		}
		if currency == "" {
			currency = price.Price.Currency()
		} else if currency != price.Price.Currency() {
			return Socket{}, invalid(CodeCurrencyMismatch, "prices", "price windows use more than one currency")
		}
		if !validWindow(price.Start, price.End) {
			return Socket{}, invalid(CodeInvalidSocket, "prices", "price window must be ordered and at most one year long")
		}
		prices = append(prices, TimedPrice{Price: price.Price, Start: price.Start.UTC(), End: price.End.UTC()})
	}
	availability := make([]AvailabilityWindow, 0, len(in.Availability))
	for _, window := range in.Availability {
		if !window.Status.IsValid() {
			return Socket{}, invalid(CodeInvalidSocket, "availability", "invalid status")
		}
		if !validWindow(window.Start, window.End) {
			return Socket{}, invalid(CodeInvalidSocket, "availability", "availability window must be ordered and at most one year long")
		}
		availability = append(availability, AvailabilityWindow{Status: window.Status, Start: window.Start.UTC(), End: window.End.UTC()})
	}
	return Socket{id: in.Id, socketType: in.Type, powerWatts: in.PowerWatts, prices: prices, availability: availability}, nil
}

// Id returns the socket identifier.
func (s Socket) Id() SocketId { return s.id }

// Type returns the socket type.
func (s Socket) Type() SocketType { return s.socketType }

// PowerWatts returns the rated power in watts.
func (s Socket) PowerWatts() uint32 { return s.powerWatts }

// Prices returns a copy of the price windows in source order.
func (s Socket) Prices() []TimedPrice { return append([]TimedPrice(nil), s.prices...) }

// Availability returns a copy of the availability windows in source order.
func (s Socket) Availability() []AvailabilityWindow {
	return append([]AvailabilityWindow(nil), s.availability...)
}

// PriceAt returns the first price window covering the instant.
func (s Socket) PriceAt(at time.Time) (sharedkernel.Money, bool) {
	for _, price := range s.prices {
		if !at.Before(price.Start) && at.Before(price.End) {
			return price.Price, true
		}
	}
	return sharedkernel.Money{}, false
}

// StatusAt returns the first availability window covering the instant.
func (s Socket) StatusAt(at time.Time) (SocketStatus, bool) {
	for _, window := range s.availability {
		if !at.Before(window.Start) && at.Before(window.End) {
			return window.Status, true
		}
	}
	return 0, false
}

// ExternalLink is an absolute http(s) URL without credentials, or empty.
// Anything else the source sends is rejected so that a read model can never
// render a javascript:, data: or credentialed link.
type ExternalLink string

// ParseExternalLink validates a link. The empty string is the empty link.
func ParseExternalLink(value string) (ExternalLink, error) {
	if value == "" {
		return "", nil
	}
	if len(value) > MaxExternalLinkLength || !validText(value, MaxExternalLinkLength) {
		return "", invalid(CodeInvalidStation, "link", "longer than 2048 characters or not printable")
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return "", invalid(CodeInvalidStation, "link", "must be an absolute http(s) URL without credentials")
	}
	return ExternalLink(value), nil
}

// IsEmpty reports whether no link was given.
func (l ExternalLink) IsEmpty() bool { return l == "" }

// StationSnapshotInput is the constructor input for a StationSnapshot.
type StationSnapshotInput struct {
	Id              StationId
	Revision        SnapshotRevision
	Title           string
	Address         string
	Phone           string
	Brand           string
	Operator        CpoOperatorId
	Coordinates     Coordinates
	Sockets         []Socket
	PaymentOptions  []string
	Green           bool
	Smart           bool
	ReservationLink ExternalLink
	ReportLink      ExternalLink
	Provenance      Provenance
}

// StationSnapshot is the immutable platform-scope observation of one station
// at one revision. Station identity, coordinates, socket set, availability,
// provenance and revision never change; a correction is Correct, which
// returns revision n+1.
type StationSnapshot struct {
	id              StationId
	revision        SnapshotRevision
	title           string
	address         string
	phone           string
	brand           string
	operator        CpoOperatorId
	coordinates     Coordinates
	sockets         []Socket
	paymentOptions  []string
	green           bool
	smart           bool
	reservationLink ExternalLink
	reportLink      ExternalLink
	provenance      Provenance
}

// NewStationSnapshot validates every invariant of a station snapshot.
func NewStationSnapshot(in StationSnapshotInput) (StationSnapshot, error) {
	if !in.Id.IsValid() {
		return StationSnapshot{}, invalid(CodeInvalidStation, "id", "invalid station id")
	}
	if !in.Revision.IsValid() {
		return StationSnapshot{}, invalid(CodeInvalidStation, "revision", "must be at least 1")
	}
	if in.Title == "" || !validText(in.Title, MaxStationTitleLength) {
		return StationSnapshot{}, invalid(CodeInvalidStation, "title", "required, at most 500 printable characters")
	}
	if !validText(in.Address, MaxStationAddressLength) {
		return StationSnapshot{}, invalid(CodeInvalidStation, "address", "at most 2000 printable characters")
	}
	if !validText(in.Phone, MaxPhoneLength) {
		return StationSnapshot{}, invalid(CodeInvalidStation, "phone", "at most 80 printable characters")
	}
	if !validText(in.Brand, MaxBrandLength) {
		return StationSnapshot{}, invalid(CodeInvalidStation, "brand", "at most 300 printable characters")
	}
	if !in.Operator.IsZero() && !in.Operator.IsValid() {
		return StationSnapshot{}, invalid(CodeInvalidStation, "operator", "invalid operator id")
	}
	if in.Id.Source() != in.Provenance.Source() {
		return StationSnapshot{}, invalid(CodeInvalidStation, "provenance", "station id and provenance name different sources")
	}
	if len(in.Sockets) > MaxSocketsPerStation {
		return StationSnapshot{}, invalid(CodeInvalidStation, "sockets", "more than 200 sockets")
	}
	seen := make(map[SocketId]struct{}, len(in.Sockets))
	var currency sharedkernel.Currency
	sockets := make([]Socket, 0, len(in.Sockets))
	for _, socket := range in.Sockets {
		if socket.id == "" {
			return StationSnapshot{}, invalid(CodeInvalidStation, "sockets", "socket was not constructed with NewSocket")
		}
		if _, dup := seen[socket.id]; dup {
			return StationSnapshot{}, invalid(CodeInvalidStation, "sockets", "duplicate socket id")
		}
		seen[socket.id] = struct{}{}
		for _, price := range socket.prices {
			if currency == "" {
				currency = price.Price.Currency()
			} else if currency != price.Price.Currency() {
				return StationSnapshot{}, invalid(CodeCurrencyMismatch, "sockets", "sockets price in more than one currency")
			}
		}
		sockets = append(sockets, socket)
	}
	if len(in.PaymentOptions) > MaxPaymentOptions {
		return StationSnapshot{}, invalid(CodeInvalidStation, "paymentOptions", "more than 100 payment options")
	}
	paymentOptions := make([]string, 0, len(in.PaymentOptions))
	for _, option := range in.PaymentOptions {
		if option == "" || !validText(option, MaxPaymentOptionLength) {
			return StationSnapshot{}, invalid(CodeInvalidStation, "paymentOptions", "option must be 1-160 printable characters")
		}
		paymentOptions = append(paymentOptions, option)
	}
	for _, link := range []struct {
		field string
		value ExternalLink
	}{{"reservationLink", in.ReservationLink}, {"reportLink", in.ReportLink}} {
		if _, err := ParseExternalLink(string(link.value)); err != nil {
			return StationSnapshot{}, invalid(CodeInvalidStation, link.field, "invalid external link")
		}
	}
	if in.Provenance.IsZero() {
		return StationSnapshot{}, invalid(CodeInvalidStation, "provenance", "required")
	}
	return StationSnapshot{
		id: in.Id, revision: in.Revision, title: in.Title, address: in.Address, phone: in.Phone,
		brand: in.Brand, operator: in.Operator, coordinates: in.Coordinates, sockets: sockets,
		paymentOptions: paymentOptions, green: in.Green, smart: in.Smart,
		reservationLink: in.ReservationLink, reportLink: in.ReportLink, provenance: in.Provenance,
	}, nil
}

// Scope is always the platform scope: a station observation is a platform
// reference fact, never tenant data.
func (s StationSnapshot) Scope() sharedkernel.PlatformScope { return sharedkernel.NewPlatformScope() }

// IsZero reports whether the snapshot was not constructed.
func (s StationSnapshot) IsZero() bool { return s.id == "" }

// Id returns the station identity.
func (s StationSnapshot) Id() StationId { return s.id }

// Revision returns the snapshot revision.
func (s StationSnapshot) Revision() SnapshotRevision { return s.revision }

// Title returns the station title as observed.
func (s StationSnapshot) Title() string { return s.title }

// Address returns the address as observed.
func (s StationSnapshot) Address() string { return s.address }

// Phone returns the contact phone as observed.
func (s StationSnapshot) Phone() string { return s.phone }

// Brand returns the operator brand label as observed.
func (s StationSnapshot) Brand() string { return s.brand }

// Operator returns the resolved operator identity, zero when unresolved.
func (s StationSnapshot) Operator() CpoOperatorId { return s.operator }

// Coordinates returns the station coordinates.
func (s StationSnapshot) Coordinates() Coordinates { return s.coordinates }

// Sockets returns a copy of the sockets in source order.
func (s StationSnapshot) Sockets() []Socket { return append([]Socket(nil), s.sockets...) }

// PaymentOptions returns a copy of the payment options.
func (s StationSnapshot) PaymentOptions() []string { return append([]string(nil), s.paymentOptions...) }

// Green reports the source's green-energy flag.
func (s StationSnapshot) Green() bool { return s.green }

// Smart reports the source's smart-charging flag.
func (s StationSnapshot) Smart() bool { return s.smart }

// ReservationLink returns the reservation link, possibly empty.
func (s StationSnapshot) ReservationLink() ExternalLink { return s.reservationLink }

// ReportLink returns the report link, possibly empty.
func (s StationSnapshot) ReportLink() ExternalLink { return s.reportLink }

// Provenance returns the observation provenance.
func (s StationSnapshot) Provenance() Provenance { return s.provenance }

// AvailableAt reports whether any socket is free at the instant.
func (s StationSnapshot) AvailableAt(at time.Time) bool {
	for _, socket := range s.sockets {
		if status, ok := socket.StatusAt(at); ok && status == SocketStatusFree {
			return true
		}
	}
	return false
}

// SocketTypes returns the distinct socket types present, in code order.
func (s StationSnapshot) SocketTypes() []SocketType {
	present := map[SocketType]bool{}
	for _, socket := range s.sockets {
		present[socket.socketType] = true
	}
	out := make([]SocketType, 0, len(present))
	for socketType := range present {
		out = append(out, socketType)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Correct creates the next revision from a new observation of the same
// station. The identity is fixed, the revision advances by exactly one, the
// content hash must differ (an identical observation is not a correction)
// and the observation must not predate the current one.
func (s StationSnapshot) Correct(next StationSnapshotInput) (StationSnapshot, error) {
	if s.IsZero() {
		return StationSnapshot{}, invalid(CodeRevisionConflict, "revision", "cannot correct a zero snapshot")
	}
	if next.Id != s.id {
		return StationSnapshot{}, invalid(CodeRevisionConflict, "id", "a correction keeps the station identity")
	}
	if next.Revision != s.revision.Next() {
		return StationSnapshot{}, invalid(CodeRevisionConflict, "revision", "a correction is exactly the next revision")
	}
	if next.Provenance.IsZero() {
		return StationSnapshot{}, invalid(CodeInvalidStation, "provenance", "required")
	}
	if next.Provenance.Hash() == s.provenance.Hash() {
		return StationSnapshot{}, invalid(CodeRevisionConflict, "provenance", "observation is identical to the current revision")
	}
	if next.Provenance.ObservedAt().Before(s.provenance.ObservedAt()) {
		return StationSnapshot{}, invalid(CodeRevisionConflict, "provenance", "observation predates the current revision")
	}
	return NewStationSnapshot(next)
}

// StationSnapshotAccepted is the domain event behind EVT-CPO-005
// (`cpo.station.snapshot.accepted.v1`). It names the station and revision
// only; consumers read the immutable revision.
type StationSnapshotAccepted struct {
	StationId  StationId
	Revision   SnapshotRevision
	Hash       ContentHash
	ObservedAt time.Time
}

// EventName returns the catalogue name of the event.
func (StationSnapshotAccepted) EventName() string { return "cpo.station.snapshot.accepted.v1" }

// Accepted returns the acceptance event for this revision.
func (s StationSnapshot) Accepted() StationSnapshotAccepted {
	return StationSnapshotAccepted{StationId: s.id, Revision: s.revision, Hash: s.provenance.Hash(), ObservedAt: s.provenance.ObservedAt()}
}
