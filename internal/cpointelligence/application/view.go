package application

import (
	"strconv"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// View kinds carry the read-model contract version. A golden change
// without a kind change is a defect (development plan section 7.5).
const (
	StationViewKind     = "cpo.station.view.v1"
	StationListViewKind = "cpo.station.list.v1"
)

// Marker states mirror the current platform's map serializer.
const (
	MarkerAvailableGreen = "available-green"
	MarkerAvailable      = "available"
	MarkerUnavailable    = "unavailable"
)

// StationView is the UI read model of one station for one scope. Public
// and read-model DTOs omit credentials, cookies, raw certificates and
// upstream diagnostics by construction: only domain values reach them.
type StationView struct {
	Kind      string         `json:"kind"`
	Scope     string         `json:"scope"`
	Station   StationDto     `json:"station"`
	Overlay   *TenantOverlay `json:"overlay"`
	Freshness FreshnessDto   `json:"freshness"`
}

// StationListView is a bounded page of station views.
type StationListView struct {
	Kind  string        `json:"kind"`
	Scope string        `json:"scope"`
	Items []StationView `json:"items"`
	Total int           `json:"total"`
	Limit int           `json:"limit"`
}

// StationDto is the platform fact part of a view.
type StationDto struct {
	Id             string         `json:"id"`
	Revision       uint64         `json:"revision"`
	Title          string         `json:"title"`
	Address        string         `json:"address"`
	Phone          string         `json:"phone"`
	Brand          string         `json:"brand"`
	OperatorId     string         `json:"operatorId"`
	Coordinates    CoordinatesDto `json:"coordinates"`
	Green          bool           `json:"green"`
	Smart          bool           `json:"smart"`
	ReservationUrl string         `json:"reservationUrl"`
	ReportUrl      string         `json:"reportUrl"`
	PaymentOptions []string       `json:"paymentOptions"`
	Available      bool           `json:"available"`
	Marker         string         `json:"marker"`
	SocketTypes    []string       `json:"socketTypes"`
	Sockets        []SocketDto    `json:"sockets"`
}

// CoordinatesDto renders coordinates both as exact micro-degrees and as
// decimal degrees for map clients.
type CoordinatesDto struct {
	Latitude              float64 `json:"latitude"`
	Longitude             float64 `json:"longitude"`
	LatitudeMicroDegrees  int64   `json:"latitudeMicroDegrees"`
	LongitudeMicroDegrees int64   `json:"longitudeMicroDegrees"`
}

// SocketTypeDto is the UI label set of a socket type.
type SocketTypeDto struct {
	Code  string `json:"code"`
	Label string `json:"label"`
	Image string `json:"image"`
}

// MoneyDto renders exact money: integer micro units, currency and a
// display string; never a floating-point amount.
type MoneyDto struct {
	Currency   string `json:"currency"`
	MicroUnits int64  `json:"microUnits"`
	Display    string `json:"display"`
}

// PriceWindowDto is a per-kWh price window.
type PriceWindowDto struct {
	Price MoneyDto  `json:"price"`
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

// AvailabilityDto is a status window with its UI label and tone.
type AvailabilityDto struct {
	Status string    `json:"status"`
	Label  string    `json:"label"`
	Tone   string    `json:"tone"`
	Start  time.Time `json:"start"`
	End    time.Time `json:"end"`
}

// SocketDto is one socket with its current price and status at view time.
type SocketDto struct {
	Id            string            `json:"id"`
	SocketType    SocketTypeDto     `json:"socketType"`
	PowerWatts    uint32            `json:"powerWatts"`
	PowerLabel    string            `json:"powerLabel"`
	Prices        []PriceWindowDto  `json:"prices"`
	Availability  []AvailabilityDto `json:"availability"`
	CurrentPrice  *MoneyDto         `json:"currentPrice"`
	CurrentStatus *AvailabilityDto  `json:"currentStatus"`
}

// TenantOverlay is the tenant-owned part of a view. It is nil on a platform
// view and never contains another tenant's watches.
type TenantOverlay struct {
	Watched bool        `json:"watched"`
	Watches []WatchView `json:"watches"`
}

// WatchView is one active watch of the requesting tenant on the station.
type WatchView struct {
	WatchId string `json:"watchId"`
	Version uint64 `json:"version"`
	Target  string `json:"target"`
	Active  bool   `json:"active"`
}

// FreshnessDto displays projection freshness.
type FreshnessDto struct {
	ObservedAt     time.Time `json:"observedAt"`
	ProjectedAt    time.Time `json:"projectedAt"`
	SourceRevision string    `json:"sourceRevision"`
	AgeSeconds     int64     `json:"ageSeconds"`
}

var socketTypeUi = map[domain.SocketType]SocketTypeDto{
	domain.SocketTypeACType2:   {Code: "ac_type2", Label: "AC Type 2", Image: "ac_type2.png"},
	domain.SocketTypeDCCCS:     {Code: "dc_ccs", Label: "DC CCS", Image: "dc_ccs.png"},
	domain.SocketTypeDCCHAdeMO: {Code: "dc_chademo", Label: "DC CHAdeMO", Image: "dc_chademo.png"},
}

var statusUi = map[domain.SocketStatus]struct{ label, tone string }{
	domain.SocketStatusFree:             {"free", "success"},
	domain.SocketStatusInUse:            {"in_use", "warning"},
	domain.SocketStatusReserved:         {"reserved", "info"},
	domain.SocketStatusFault:            {"fault", "danger"},
	domain.SocketStatusMaintenance:      {"maintenance", "warning"},
	domain.SocketStatusNonBusinessHours: {"non_business_hours", "neutral"},
}

// scopeLabel renders a scope kind for a view. It deliberately carries the
// kind only: a tenant view never repeats the tenant identity in its body,
// and a platform view is labelled by the PlatformScope value itself.
func scopeLabel(scope sharedkernel.DataScope) string {
	return scope.Kind().String()
}

// SerializeStation maps a platform record and an optional tenant overlay to
// the view. overlay is nil for a platform-scope view.
func SerializeStation(scope sharedkernel.DataScope, record StationRecord, overlay *TenantOverlay, now time.Time) StationView {
	snapshot := record.Snapshot
	available := snapshot.AvailableAt(now)
	marker := MarkerUnavailable
	if available {
		marker = MarkerAvailable
		if snapshot.Green() {
			marker = MarkerAvailableGreen
		}
	}
	socketTypes := make([]string, 0)
	for _, socketType := range snapshot.SocketTypes() {
		socketTypes = append(socketTypes, socketType.String())
	}
	sockets := make([]SocketDto, 0, len(snapshot.Sockets()))
	for _, socket := range snapshot.Sockets() {
		sockets = append(sockets, serializeSocket(socket, now))
	}
	operator := ""
	if !snapshot.Operator().IsZero() {
		operator = string(snapshot.Operator())
	}
	freshness := record.Freshness
	age := now.Sub(freshness.ObservedAt)
	if freshness.ObservedAt.IsZero() || age < 0 {
		age = 0
	}
	return StationView{
		Kind:  StationViewKind,
		Scope: scopeLabel(scope),
		Station: StationDto{
			Id:             string(snapshot.Id()),
			Revision:       uint64(snapshot.Revision()),
			Title:          snapshot.Title(),
			Address:        snapshot.Address(),
			Phone:          snapshot.Phone(),
			Brand:          snapshot.Brand(),
			OperatorId:     operator,
			Coordinates:    serializeCoordinates(snapshot.Coordinates()),
			Green:          snapshot.Green(),
			Smart:          snapshot.Smart(),
			ReservationUrl: string(snapshot.ReservationLink()),
			ReportUrl:      string(snapshot.ReportLink()),
			PaymentOptions: nonNil(snapshot.PaymentOptions()),
			Available:      available,
			Marker:         marker,
			SocketTypes:    socketTypes,
			Sockets:        sockets,
		},
		Overlay: overlay,
		Freshness: FreshnessDto{
			ObservedAt:     freshness.ObservedAt.UTC(),
			ProjectedAt:    freshness.ProjectedAt.UTC(),
			SourceRevision: freshness.SourceRevision,
			AgeSeconds:     int64(age / time.Second),
		},
	}
}

func serializeCoordinates(c domain.Coordinates) CoordinatesDto {
	return CoordinatesDto{
		Latitude:              float64(c.LatitudeMicroDegrees()) / domain.MicroDegreesPerDegree,
		Longitude:             float64(c.LongitudeMicroDegrees()) / domain.MicroDegreesPerDegree,
		LatitudeMicroDegrees:  c.LatitudeMicroDegrees(),
		LongitudeMicroDegrees: c.LongitudeMicroDegrees(),
	}
}

// SerializeMoney renders exact money.
func SerializeMoney(m sharedkernel.Money) MoneyDto {
	return MoneyDto{Currency: string(m.Currency()), MicroUnits: m.Micro(), Display: m.DecimalString()}
}

func serializeAvailability(window domain.AvailabilityWindow) AvailabilityDto {
	ui := statusUi[window.Status]
	return AvailabilityDto{Status: window.Status.String(), Label: ui.label, Tone: ui.tone, Start: window.Start.UTC(), End: window.End.UTC()}
}

func serializeSocket(socket domain.Socket, now time.Time) SocketDto {
	prices := make([]PriceWindowDto, 0, len(socket.Prices()))
	for _, price := range socket.Prices() {
		prices = append(prices, PriceWindowDto{Price: SerializeMoney(price.Price), Start: price.Start.UTC(), End: price.End.UTC()})
	}
	availability := make([]AvailabilityDto, 0, len(socket.Availability()))
	for _, window := range socket.Availability() {
		availability = append(availability, serializeAvailability(window))
	}
	dto := SocketDto{
		Id:           string(socket.Id()),
		SocketType:   socketTypeUi[socket.Type()],
		PowerWatts:   socket.PowerWatts(),
		PowerLabel:   powerLabel(socket.PowerWatts()),
		Prices:       prices,
		Availability: availability,
	}
	if price, ok := socket.PriceAt(now); ok {
		current := SerializeMoney(price)
		dto.CurrentPrice = &current
	}
	if status, ok := socket.StatusAt(now); ok {
		for _, window := range socket.Availability() {
			if window.Status == status && !now.Before(window.Start) && now.Before(window.End) {
				current := serializeAvailability(window)
				dto.CurrentStatus = &current
				break
			}
		}
	}
	return dto
}

// powerLabel renders watts as kilowatts with up to three decimals, exactly:
// 22000 -> "22 kW", 7400 -> "7.4 kW", 180000 -> "180 kW".
func powerLabel(watts uint32) string {
	whole := watts / 1000
	frac := watts % 1000
	if frac == 0 {
		return strconv.FormatUint(uint64(whole), 10) + " kW"
	}
	digits := strconv.FormatUint(uint64(frac), 10)
	for len(digits) < 3 {
		digits = "0" + digits
	}
	for digits[len(digits)-1] == '0' {
		digits = digits[:len(digits)-1]
	}
	return strconv.FormatUint(uint64(whole), 10) + "." + digits + " kW"
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
