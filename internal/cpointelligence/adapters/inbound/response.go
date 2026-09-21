package inbound

import (
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/application"
)

// HTTP responses are their own types, separate from the application's read
// model and from the domain's snapshots. The wire shape is a contract with every
// client that has already been written against it, so it changes only
// deliberately — a field renamed in the read model must not silently rename
// itself in the API. Today the two coincide byte for byte, and a test pins
// that; the kind label carries the contract version.

type stationViewResponse struct {
	Kind      string            `json:"kind"`
	Scope     string            `json:"scope"`
	Station   stationResponse   `json:"station"`
	Overlay   *overlayResponse  `json:"overlay"`
	Freshness freshnessResponse `json:"freshness"`
}

type stationListResponse struct {
	Kind  string                `json:"kind"`
	Scope string                `json:"scope"`
	Items []stationViewResponse `json:"items"`
	Total int                   `json:"total"`
	Limit int                   `json:"limit"`
}

type stationResponse struct {
	Id             string              `json:"id"`
	Revision       uint64              `json:"revision"`
	Title          string              `json:"title"`
	Address        string              `json:"address"`
	Phone          string              `json:"phone"`
	Brand          string              `json:"brand"`
	OperatorId     string              `json:"operatorId"`
	Coordinates    coordinatesResponse `json:"coordinates"`
	Green          bool                `json:"green"`
	Smart          bool                `json:"smart"`
	ReservationUrl string              `json:"reservationUrl"`
	ReportUrl      string              `json:"reportUrl"`
	PaymentOptions []string            `json:"paymentOptions"`
	Available      bool                `json:"available"`
	Marker         string              `json:"marker"`
	SocketTypes    []string            `json:"socketTypes"`
	Sockets        []socketResponse    `json:"sockets"`
}

type coordinatesResponse struct {
	Latitude              float64 `json:"latitude"`
	Longitude             float64 `json:"longitude"`
	LatitudeMicroDegrees  int64   `json:"latitudeMicroDegrees"`
	LongitudeMicroDegrees int64   `json:"longitudeMicroDegrees"`
}

type socketTypeResponse struct {
	Code  string `json:"code"`
	Label string `json:"label"`
	Image string `json:"image"`
}

// moneyResponse renders exact money: integer micro units, currency and a
// display string; never a floating-point amount.
type moneyResponse struct {
	Currency   string `json:"currency"`
	MicroUnits int64  `json:"microUnits"`
	Display    string `json:"display"`
}

type priceWindowResponse struct {
	Price moneyResponse `json:"price"`
	Start time.Time     `json:"start"`
	End   time.Time     `json:"end"`
}

type availabilityResponse struct {
	Status string    `json:"status"`
	Label  string    `json:"label"`
	Tone   string    `json:"tone"`
	Start  time.Time `json:"start"`
	End    time.Time `json:"end"`
}

type socketResponse struct {
	Id            string                 `json:"id"`
	SocketType    socketTypeResponse     `json:"socketType"`
	PowerWatts    uint32                 `json:"powerWatts"`
	PowerLabel    string                 `json:"powerLabel"`
	Prices        []priceWindowResponse  `json:"prices"`
	Availability  []availabilityResponse `json:"availability"`
	CurrentPrice  *moneyResponse         `json:"currentPrice"`
	CurrentStatus *availabilityResponse  `json:"currentStatus"`
}

// overlayResponse is the tenant-owned part of a view. It is null on a platform
// view and never carries another tenant's watches.
type overlayResponse struct {
	Watched bool            `json:"watched"`
	Watches []watchResponse `json:"watches"`
}

type watchResponse struct {
	WatchId string `json:"watchId"`
	Version uint64 `json:"version"`
	Target  string `json:"target"`
	Active  bool   `json:"active"`
}

type freshnessResponse struct {
	ObservedAt     time.Time `json:"observedAt"`
	ProjectedAt    time.Time `json:"projectedAt"`
	SourceRevision string    `json:"sourceRevision"`
	AgeSeconds     int64     `json:"ageSeconds"`
}

func toStationListResponse(list application.StationListView) stationListResponse {
	items := make([]stationViewResponse, 0, len(list.Items))
	for _, item := range list.Items {
		items = append(items, toStationViewResponse(item))
	}
	return stationListResponse{Kind: list.Kind, Scope: list.Scope, Items: items, Total: list.Total, Limit: list.Limit}
}

func toStationViewResponse(view application.StationView) stationViewResponse {
	return stationViewResponse{
		Kind:      view.Kind,
		Scope:     view.Scope,
		Station:   toStationResponse(view.Station),
		Overlay:   toOverlayResponse(view.Overlay),
		Freshness: freshnessResponse(view.Freshness),
	}
}

func toStationResponse(dto application.StationDto) stationResponse {
	sockets := make([]socketResponse, 0, len(dto.Sockets))
	for _, socket := range dto.Sockets {
		sockets = append(sockets, toSocketResponse(socket))
	}
	return stationResponse{
		Id:             dto.Id,
		Revision:       dto.Revision,
		Title:          dto.Title,
		Address:        dto.Address,
		Phone:          dto.Phone,
		Brand:          dto.Brand,
		OperatorId:     dto.OperatorId,
		Coordinates:    coordinatesResponse(dto.Coordinates),
		Green:          dto.Green,
		Smart:          dto.Smart,
		ReservationUrl: dto.ReservationUrl,
		ReportUrl:      dto.ReportUrl,
		PaymentOptions: nonNilStrings(dto.PaymentOptions),
		Available:      dto.Available,
		Marker:         dto.Marker,
		SocketTypes:    nonNilStrings(dto.SocketTypes),
		Sockets:        sockets,
	}
}

func toSocketResponse(dto application.SocketDto) socketResponse {
	prices := make([]priceWindowResponse, 0, len(dto.Prices))
	for _, price := range dto.Prices {
		prices = append(prices, priceWindowResponse{Price: moneyResponse(price.Price), Start: price.Start, End: price.End})
	}
	availability := make([]availabilityResponse, 0, len(dto.Availability))
	for _, window := range dto.Availability {
		availability = append(availability, availabilityResponse(window))
	}
	out := socketResponse{
		Id:           dto.Id,
		SocketType:   socketTypeResponse(dto.SocketType),
		PowerWatts:   dto.PowerWatts,
		PowerLabel:   dto.PowerLabel,
		Prices:       prices,
		Availability: availability,
	}
	if dto.CurrentPrice != nil {
		current := moneyResponse(*dto.CurrentPrice)
		out.CurrentPrice = &current
	}
	if dto.CurrentStatus != nil {
		current := availabilityResponse(*dto.CurrentStatus)
		out.CurrentStatus = &current
	}
	return out
}

func toOverlayResponse(overlay *application.TenantOverlay) *overlayResponse {
	if overlay == nil {
		return nil
	}
	watches := make([]watchResponse, 0, len(overlay.Watches))
	for _, watch := range overlay.Watches {
		watches = append(watches, watchResponse(watch))
	}
	return &overlayResponse{Watched: overlay.Watched, Watches: watches}
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
