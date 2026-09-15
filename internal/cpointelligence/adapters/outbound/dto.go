package outbound

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Upstream DTOs, in the shape the current platform validates
// (nodejs/src/services/epdkStations/contracts.ts). Unknown fields are
// ignored: the upstream contract is not ours to close. Numbers are decoded
// as json.Number so that money and coordinates never pass through float64.
type stationDetailDto struct {
	Id             json.Number        `json:"id"`
	Title          string             `json:"title"`
	Address        string             `json:"address"`
	Lat            json.Number        `json:"lat"`
	Lng            json.Number        `json:"lng"`
	Phone          string             `json:"phone"`
	ReservationUrl *string            `json:"reservationUrl"`
	ReportUrl      string             `json:"reportUrl"`
	Sockets        []socketDto        `json:"sockets"`
	PaymentTypes   []paymentOptionDto `json:"paymentTypes"`
	Brand          *string            `json:"brand"`
	Green          string             `json:"green"`
	Smart          string             `json:"smart"`
}

type socketDto struct {
	Id           json.Number       `json:"id"`
	SubType      string            `json:"subType"`
	Power        json.Number       `json:"power"`
	Prices       []timedPriceDto   `json:"prices"`
	Availability []availabilityDto `json:"availability"`
}

type timedPriceDto struct {
	Price     json.Number `json:"price"`
	StartTime string      `json:"startTime"`
	EndTime   string      `json:"endTime"`
}

type availabilityDto struct {
	Status    string `json:"status"`
	StartTime string `json:"startTime"`
	EndTime   string `json:"endTime"`
}

type paymentOptionDto struct {
	Name string `json:"name"`
}

type stationListItemDto struct {
	Id        json.Number `json:"id"`
	Lat       json.Number `json:"lat"`
	Lng       json.Number `json:"lng"`
	Available bool        `json:"available"`
	Green     string      `json:"green"`
	Title     *string     `json:"title"`
	Brand     *string     `json:"brand"`
}

var socketTypes = map[string]domain.SocketType{
	"AC_TYPE2":   domain.SocketTypeACType2,
	"DC_CCS":     domain.SocketTypeDCCCS,
	"DC_CHADEMO": domain.SocketTypeDCCHAdeMO,
}

var socketStatuses = map[string]domain.SocketStatus{
	"FREE":               domain.SocketStatusFree,
	"IN_USE":             domain.SocketStatusInUse,
	"RESERVED":           domain.SocketStatusReserved,
	"FAULT":              domain.SocketStatusFault,
	"MAINTENANCE":        domain.SocketStatusMaintenance,
	"NON_BUSINESS_HOURS": domain.SocketStatusNonBusinessHours,
}

// Upstream time formats: RFC 3339 with zone, or a local Istanbul timestamp.
var timeLayouts = []struct {
	layout string
	local  bool
}{
	{time.RFC3339Nano, false},
	{"2006-01-02T15:04:05", true},
	{"2006-01-02 15:04:05", true},
}

func decodeJSON(raw []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(target); err != nil {
		return schemaErr("body", "malformed JSON")
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return schemaErr("body", "trailing data after the JSON document")
	}
	return nil
}

func decodeStationList(raw []byte) ([]StationListing, error) {
	var items []stationListItemDto
	if err := decodeJSON(raw, &items); err != nil {
		return nil, err
	}
	if len(items) > MaxStationsPerListing {
		return nil, schemaErr("stations", "more than 100000 entries")
	}
	out := make([]StationListing, 0, len(items))
	for i, item := range items {
		field := "stations[" + strconv.Itoa(i) + "]"
		key, err := positiveInt(item.Id)
		if err != nil {
			return nil, schemaErr(field+".id", "must be a positive integer")
		}
		id, err := domain.NewStationId(domain.SourceEpdk, strconv.FormatInt(key, 10))
		if err != nil {
			return nil, mappingErr(field+".id", err)
		}
		coordinates, err := coordinatesOf(item.Lat, item.Lng, field)
		if err != nil {
			return nil, err
		}
		out = append(out, StationListing{
			Id:          id,
			Coordinates: coordinates,
			Available:   item.Available,
			Green:       flag(item.Green),
			Title:       deref(item.Title),
			Brand:       deref(item.Brand),
		})
	}
	return out, nil
}

func decodeStation(raw []byte, expectedKey int64, provenance domain.Provenance) (domain.StationSnapshotInput, error) {
	var dto stationDetailDto
	if err := decodeJSON(raw, &dto); err != nil {
		return domain.StationSnapshotInput{}, err
	}
	key, err := positiveInt(dto.Id)
	if err != nil {
		return domain.StationSnapshotInput{}, schemaErr("id", "must be a positive integer")
	}
	if key != expectedKey {
		return domain.StationSnapshotInput{}, schemaErr("id", "upstream returned a different station than requested")
	}
	id, err := domain.NewStationId(domain.SourceEpdk, strconv.FormatInt(key, 10))
	if err != nil {
		return domain.StationSnapshotInput{}, mappingErr("id", err)
	}
	coordinates, err := coordinatesOf(dto.Lat, dto.Lng, "")
	if err != nil {
		return domain.StationSnapshotInput{}, err
	}
	if len(dto.Sockets) > domain.MaxSocketsPerStation {
		return domain.StationSnapshotInput{}, schemaErr("sockets", "more than 200 sockets")
	}
	sockets := make([]domain.Socket, 0, len(dto.Sockets))
	for i, socket := range dto.Sockets {
		mapped, err := mapSocket(socket, "sockets["+strconv.Itoa(i)+"]")
		if err != nil {
			return domain.StationSnapshotInput{}, err
		}
		sockets = append(sockets, mapped)
	}
	if len(dto.PaymentTypes) > domain.MaxPaymentOptions {
		return domain.StationSnapshotInput{}, schemaErr("paymentTypes", "more than 100 payment options")
	}
	paymentOptions := make([]string, 0, len(dto.PaymentTypes))
	for _, option := range dto.PaymentTypes {
		paymentOptions = append(paymentOptions, option.Name)
	}
	reservation, err := domain.ParseExternalLink(deref(dto.ReservationUrl))
	if err != nil {
		// A malformed upstream link is dropped, never rendered (read-model
		// DTOs omit anything a client could be tricked into following).
		reservation = ""
	}
	report, err := domain.ParseExternalLink(dto.ReportUrl)
	if err != nil {
		report = ""
	}
	input := domain.StationSnapshotInput{
		Id:              id,
		Revision:        domain.FirstRevision,
		Title:           dto.Title,
		Address:         dto.Address,
		Phone:           dto.Phone,
		Brand:           deref(dto.Brand),
		Coordinates:     coordinates,
		Sockets:         sockets,
		PaymentOptions:  paymentOptions,
		Green:           flag(dto.Green),
		Smart:           flag(dto.Smart),
		ReservationLink: reservation,
		ReportLink:      report,
		Provenance:      provenance,
	}
	// Validate every invariant now so a caller never receives an input that
	// the platform writer would reject later.
	if _, err := domain.NewStationSnapshot(input); err != nil {
		return domain.StationSnapshotInput{}, mappingErr("station", err)
	}
	return input, nil
}

func mapSocket(dto socketDto, field string) (domain.Socket, error) {
	key, err := positiveInt(dto.Id)
	if err != nil {
		return domain.Socket{}, schemaErr(field+".id", "must be a positive integer")
	}
	socketType, ok := socketTypes[dto.SubType]
	if !ok {
		return domain.Socket{}, schemaErr(field+".subType", "unknown socket type")
	}
	powerWatts, err := scaledInt(dto.Power, 3, true)
	if err != nil || powerWatts < 0 || powerWatts > domain.MaxSocketPowerWatts {
		return domain.Socket{}, schemaErr(field+".power", "must be a kW value within [0, 10000]")
	}
	if len(dto.Prices) > domain.MaxPricesPerSocket || len(dto.Availability) > domain.MaxAvailabilityPerSocket {
		return domain.Socket{}, schemaErr(field, "more than 256 price or availability windows")
	}
	prices := make([]domain.TimedPrice, 0, len(dto.Prices))
	for i, price := range dto.Prices {
		priceField := field + ".prices[" + strconv.Itoa(i) + "]"
		money, err := sharedkernel.ParseMoneyDecimal(price.Price.String(), TariffCurrency)
		if err != nil || money.IsNegative() {
			return domain.Socket{}, schemaErr(priceField+".price", "must be a non-negative amount with at most six fractional digits")
		}
		start, err := parseTime(price.StartTime)
		if err != nil {
			return domain.Socket{}, schemaErr(priceField+".startTime", "unrecognised time")
		}
		end, err := parseTime(price.EndTime)
		if err != nil {
			return domain.Socket{}, schemaErr(priceField+".endTime", "unrecognised time")
		}
		prices = append(prices, domain.TimedPrice{Price: money, Start: start, End: end})
	}
	availability := make([]domain.AvailabilityWindow, 0, len(dto.Availability))
	for i, window := range dto.Availability {
		windowField := field + ".availability[" + strconv.Itoa(i) + "]"
		status, ok := socketStatuses[window.Status]
		if !ok {
			return domain.Socket{}, schemaErr(windowField+".status", "unknown socket status")
		}
		start, err := parseTime(window.StartTime)
		if err != nil {
			return domain.Socket{}, schemaErr(windowField+".startTime", "unrecognised time")
		}
		end, err := parseTime(window.EndTime)
		if err != nil {
			return domain.Socket{}, schemaErr(windowField+".endTime", "unrecognised time")
		}
		availability = append(availability, domain.AvailabilityWindow{Status: status, Start: start, End: end})
	}
	socket, err := domain.NewSocket(domain.SocketInput{
		Id:           domain.SocketId(strconv.FormatInt(key, 10)),
		Type:         socketType,
		PowerWatts:   uint32(powerWatts),
		Prices:       prices,
		Availability: availability,
	})
	if err != nil {
		return domain.Socket{}, mappingErr(field, err)
	}
	return socket, nil
}

func coordinatesOf(lat, lng json.Number, field string) (domain.Coordinates, error) {
	prefix := ""
	if field != "" {
		prefix = field + "."
	}
	latMicro, err := scaledInt(lat, 6, true)
	if err != nil {
		return domain.Coordinates{}, schemaErr(prefix+"lat", "must be a decimal latitude")
	}
	lngMicro, err := scaledInt(lng, 6, true)
	if err != nil {
		return domain.Coordinates{}, schemaErr(prefix+"lng", "must be a decimal longitude")
	}
	coordinates, err := domain.NewCoordinates(latMicro, lngMicro)
	if err != nil {
		return domain.Coordinates{}, mappingErr(prefix+"coordinates", err)
	}
	return coordinates, nil
}

func positiveInt(value json.Number) (int64, error) {
	n, err := strconv.ParseInt(value.String(), 10, 64)
	if err != nil || n <= 0 {
		return 0, errors.New("not a positive integer")
	}
	return n, nil
}

// scaledInt converts a JSON number to an integer scaled by 10^digits without
// floating point. Exponent notation is accepted only when it denotes an
// integer value within range.
func scaledInt(value json.Number, digits int, round bool) (int64, error) {
	text := value.String()
	if text == "" {
		return 0, errors.New("missing")
	}
	if strings.ContainsAny(text, "eE") {
		f, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) || math.Abs(f) > 1e12 {
			return 0, errors.New("unsupported exponent form")
		}
		text = strconv.FormatInt(int64(f), 10)
	}
	return parseDecimalScaled(text, digits, round)
}

// parseDecimalScaled mirrors the shared kernel's exact decimal parser for
// non-money quantities (coordinates, power).
func parseDecimalScaled(value string, digits int, round bool) (int64, error) {
	negative := false
	body := value
	if strings.HasPrefix(body, "-") {
		negative = true
		body = body[1:]
	}
	if body == "" {
		return 0, errors.New("sign without digits")
	}
	intPart, fracPart := body, ""
	if i := strings.IndexByte(body, '.'); i >= 0 {
		intPart, fracPart = body[:i], body[i+1:]
	}
	if intPart == "" {
		intPart = "0"
	}
	for _, part := range [2]string{intPart, fracPart} {
		for i := 0; i < len(part); i++ {
			if part[i] < '0' || part[i] > '9' {
				return 0, errors.New("non-digit")
			}
		}
	}
	if len(intPart) > 12 {
		return 0, errors.New("out of range")
	}
	roundUp := false
	if len(fracPart) > digits {
		if !round {
			return 0, errors.New("too many fractional digits")
		}
		roundUp = fracPart[digits] >= '5'
		fracPart = fracPart[:digits]
	}
	fracPart += strings.Repeat("0", digits-len(fracPart))
	whole, err := strconv.ParseInt(intPart, 10, 64)
	if err != nil {
		return 0, err
	}
	frac := int64(0)
	if digits > 0 {
		frac, err = strconv.ParseInt(fracPart, 10, 64)
		if err != nil {
			return 0, err
		}
	}
	scale := int64(math.Pow10(digits))
	scaled := whole*scale + frac
	if roundUp {
		scaled++
	}
	if negative {
		scaled = -scaled
	}
	return scaled, nil
}

func parseTime(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, errors.New("empty")
	}
	for _, candidate := range timeLayouts {
		if candidate.local {
			if parsed, err := time.ParseInLocation(candidate.layout, value, istanbul); err == nil {
				return parsed.UTC(), nil
			}
			continue
		}
		if parsed, err := time.Parse(candidate.layout, value); err == nil {
			return parsed.UTC(), nil
		}
	}
	return time.Time{}, errors.New("unrecognised time")
}

// flag interprets the upstream's textual booleans ("1", "true", "yes",
// "evet"), matching the current platform's map serializer.
func flag(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "evet":
		return true
	default:
		return false
	}
}

func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
