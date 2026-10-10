package outbound

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpclient"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Official endpoint of the EPDK charging-station API. The adapter connects
// to no other host: New refuses any Config.Host but OfficialHost (BOM NET-08,
// "exact host/path"). The one way past the pin is the unexported newUnpinned,
// the seam a test in this package uses to reach a loopback httptest server,
// and httpclient accepts a loopback host only under `go test`.
const (
	OfficialHost       = "sarjtr.epdk.gov.tr"
	OfficialPathPrefix = "/sarjet/api"
	// UserAgent identifies this platform honestly (P-31). It names no
	// person and imitates no other client.
	UserAgent = "DailyEVNews-Serverless/0 (read-only EPDK integration; +https://github.com/COPUR/daily-ev-news-serverless-go)"
	// TariffCurrency is the currency of every EPDK price.
	TariffCurrency sharedkernel.Currency = "TRY"
	// MaxStationsPerListing bounds the station listing (upstream contract
	// max 100,000).
	MaxStationsPerListing = 100_000
	// DefaultMaxResponseBytes mirrors the current platform's 10 MB bound.
	DefaultMaxResponseBytes = 10_000_000
	// DefaultTimeout is the per-request budget.
	DefaultTimeout = 10 * time.Second
	// DefaultMaxInFlight caps concurrent upstream requests.
	DefaultMaxInFlight = 4
)

// istanbul is Türkiye's fixed UTC+3 offset (no daylight saving since
// 2016), used for the "as of" path parameter the detail endpoint expects.
// A fixed zone avoids a tzdata dependency on the Lambda runtime.
var istanbul = time.FixedZone("TRT", 3*60*60)

const asOfLayout = "2006-01-02 15:04:05"

// Kind discriminates adapter failures.
type Kind string

const (
	// KindTransport is a classified egress failure; Class carries the class.
	KindTransport Kind = "transport"
	// KindSchema is a response that does not match the upstream contract.
	KindSchema Kind = "schema"
	// KindMapping is a response that matches the contract but violates a
	// domain invariant (for example a coordinate out of range).
	KindMapping Kind = "mapping"
	// KindRequest is an invalid caller argument.
	KindRequest Kind = "request"
)

// Error is a typed adapter failure. It never carries response bytes.
type Error struct {
	Kind   Kind
	Class  httpclient.Class
	Field  string
	Detail string
	cause  error
}

func (e *Error) Error() string {
	var b strings.Builder
	b.WriteString("epdk: ")
	b.WriteString(string(e.Kind))
	if e.Class != "" {
		b.WriteString(": ")
		b.WriteString(string(e.Class))
	}
	if e.Field != "" {
		b.WriteString(": ")
		b.WriteString(e.Field)
	}
	if e.Detail != "" {
		b.WriteString(": ")
		b.WriteString(e.Detail)
	}
	return b.String()
}

// Unwrap exposes the classified transport error or domain error.
func (e *Error) Unwrap() error { return e.cause }

// Is matches on kind (and class when the target names one).
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Kind == e.Kind && (t.Class == "" || t.Class == e.Class)
}

// Outcome is the result-ledger record of one upstream call. It is returned
// with every call, including failed ones, so that a blocked or rate-limited
// response is recorded as such (RB-07).
type Outcome struct {
	Class      httpclient.Class
	StatusCode int
	RetryAfter time.Duration
	Duration   time.Duration
	Bytes      int
	ObservedAt time.Time
}

// Config selects the port and the bounds. The zero value targets the official
// host with the defaults; the host is not a free choice (see Host).
type Config struct {
	// Host defaults to OfficialHost and may only be OfficialHost: New refuses
	// any other value. A test in this package names another through
	// newUnpinned.
	Host string
	// Port defaults to 443.
	Port             string
	Timeout          time.Duration
	MaxResponseBytes int64
	MaxInFlight      int
}

// Client is the EPDK read adapter.
type Client struct {
	http  *httpclient.Client
	clock sharedkernel.Clock
}

// hostOf is the host a Config names: trimmed and lower-cased, and OfficialHost
// when empty. New checks it and newUnpinned builds the egress policy from it,
// so the host that was checked is the host that is used.
func hostOf(cfg Config) string {
	if host := strings.ToLower(strings.TrimSpace(cfg.Host)); host != "" {
		return host
	}
	return OfficialHost
}

// New builds the adapter for the official EPDK host and refuses any other:
// cfg.Host must be empty or OfficialHost, so no configuration can aim the
// adapter at a mirror, a proxy or a look-alike. The refusal is a KindRequest
// error on field "host" whose detail does not repeat the value. Every request
// goes through the httpclient policy for that host.
func New(cfg Config, clock sharedkernel.Clock, opts ...httpclient.Option) (*Client, error) {
	if hostOf(cfg) != OfficialHost {
		return nil, &Error{Kind: KindRequest, Field: "host", Detail: "only the official EPDK host is allowed"}
	}
	return newUnpinned(cfg, clock, opts...)
}

// newUnpinned is New without the host pin. It is the explicit test seam: a
// test in this package uses it to aim the adapter at a loopback httptest
// server, which httpclient accepts only under `go test` and only through
// httpclient.WithLoopbackForTests. Being unexported, it is out of reach of
// every composition root; New must stay its only caller outside tests.
func newUnpinned(cfg Config, clock sharedkernel.Clock, opts ...httpclient.Option) (*Client, error) {
	if clock == nil {
		return nil, &Error{Kind: KindRequest, Detail: "clock is required"}
	}
	host := hostOf(cfg)
	if cfg.Timeout == 0 {
		cfg.Timeout = DefaultTimeout
	}
	if cfg.MaxResponseBytes == 0 {
		cfg.MaxResponseBytes = DefaultMaxResponseBytes
	}
	if cfg.MaxInFlight == 0 {
		cfg.MaxInFlight = DefaultMaxInFlight
	}
	policy := httpclient.Policy{
		Host:             host,
		Port:             cfg.Port,
		PathPrefix:       OfficialPathPrefix,
		Methods:          []string{"GET"},
		AcceptMediaTypes: []string{"application/json"},
		UserAgent:        UserAgent,
		MaxResponseBytes: cfg.MaxResponseBytes,
		Timeout:          cfg.Timeout,
		MaxInFlight:      cfg.MaxInFlight,
	}
	client, err := httpclient.New(policy, append(opts, httpclient.WithClock(clock))...)
	if err != nil {
		return nil, &Error{Kind: KindRequest, Detail: "egress policy rejected", cause: err}
	}
	return &Client{http: client, clock: clock}, nil
}

// StationListing is one entry of the upstream station list: enough to
// discover stations and place map markers, not a domain aggregate.
type StationListing struct {
	Id          domain.StationId
	Coordinates domain.Coordinates
	Available   bool
	Green       bool
	Title       string
	Brand       string
}

// ListStations fetches the full station listing (GET /stations).
func (c *Client) ListStations(ctx context.Context) ([]StationListing, Outcome, error) {
	body, outcome, err := c.get(ctx, "/stations")
	if err != nil {
		return nil, outcome, err
	}
	listing, err := decodeStationList(body)
	if err != nil {
		return nil, outcome, err
	}
	return listing, outcome, nil
}

// Station fetches one station's detail as of the given instant
// (GET /stations/id/{id}/{as-of}) and maps it to a validated snapshot
// input at FirstRevision. The platform writer assigns the real revision.
func (c *Client) Station(ctx context.Context, stationKey int64, asOf time.Time) (domain.StationSnapshotInput, Outcome, error) {
	if stationKey <= 0 {
		return domain.StationSnapshotInput{}, Outcome{}, &Error{Kind: KindRequest, Field: "stationKey", Detail: "must be positive"}
	}
	if asOf.IsZero() {
		return domain.StationSnapshotInput{}, Outcome{}, &Error{Kind: KindRequest, Field: "asOf", Detail: "must be set"}
	}
	revision := asOf.In(istanbul).Format(asOfLayout)
	path := "/stations/id/" + strconv.FormatInt(stationKey, 10) + "/" + escapeSegment(revision)
	body, outcome, err := c.get(ctx, path)
	if err != nil {
		return domain.StationSnapshotInput{}, outcome, err
	}
	provenance, err := domain.NewProvenance(domain.SourceEpdk, revision, outcome.ObservedAt, domain.HashBytes(body))
	if err != nil {
		return domain.StationSnapshotInput{}, outcome, &Error{Kind: KindMapping, Field: "provenance", Detail: "invalid provenance", cause: err}
	}
	input, err := decodeStation(body, stationKey, provenance)
	if err != nil {
		return domain.StationSnapshotInput{}, outcome, err
	}
	return input, outcome, nil
}

func (c *Client) get(ctx context.Context, path string) ([]byte, Outcome, error) {
	started := c.clock.Now()
	result, err := c.http.Do(ctx, httpclient.Request{Method: "GET", Path: path})
	outcome := Outcome{ObservedAt: started, Duration: c.clock.Now().Sub(started), RetryAfter: result.RetryAfter}
	if err != nil {
		var classified *httpclient.Error
		if errors.As(err, &classified) {
			outcome.Class, outcome.StatusCode = classified.Class, classified.StatusCode
			return nil, outcome, &Error{Kind: KindTransport, Class: classified.Class, cause: err}
		}
		outcome.Class = httpclient.ClassNetwork
		return nil, outcome, &Error{Kind: KindTransport, Class: httpclient.ClassNetwork, cause: err}
	}
	outcome.Class, outcome.StatusCode, outcome.Bytes = httpclient.ClassOK, result.StatusCode, len(result.Body)
	return result.Body, outcome, nil
}

// escapeSegment percent-encodes everything but RFC 3986 unreserved
// characters, matching the current platform's encodeURIComponent so that
// the upstream sees the identical "as of" segment.
func escapeSegment(value string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(value); i++ {
		c := value[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}
	return b.String()
}

func schemaErr(field, detail string) error {
	return &Error{Kind: KindSchema, Field: field, Detail: detail}
}

func mappingErr(field string, cause error) error {
	return &Error{Kind: KindMapping, Field: field, Detail: fmt.Sprintf("%v", cause), cause: cause}
}
