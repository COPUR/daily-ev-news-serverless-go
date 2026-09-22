package outbound

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpclient"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// FeedFetcher reads a syndication feed over HTTPS and returns its items.
//
// It is the first connector in this platform that touches the outside world on
// a tenant's behalf, and it is deliberately the narrowest kind. A feed is the
// one method where the source published a machine-readable document *for this
// purpose*: there is no robots.txt obligation (`Method.RespectsRobots` is true
// for a scrape only), no credential, and no interpretation of pages meant for
// people. A scrape connector is a separate, heavier thing and is not here.
//
// Every request goes through internal/platform/httpclient, which is what makes
// this safe to point at an arbitrary tenant-supplied URL: HTTPS only, one exact
// host and path per policy, no redirects followed, public unicast addresses
// only, a bounded body, a bounded deadline, and an accepted media type. The
// connector adds no network behaviour of its own; it converts a policy into
// that client's policy and parses what comes back.
//
// The bytes it returns are untrusted (P-13). It parses the feed envelope to
// find the items, and it never interprets an item's own content: the body is
// the item element's raw inner XML, carried as bytes for a store to keep and a
// later, separate validation step to judge. Go's encoding/xml resolves no
// external entity, so a feed cannot reach back out through the parser.

// Feed connector bounds. They are written here, before any measurement, so
// that the limit a run hits is one somebody chose rather than one a source
// discovered (P-04).
const (
	// MaxFeedBytes bounds one feed document. A syndication feed that does not
	// fit is not a feed this connector reads; it is a bulk export.
	MaxFeedBytes int64 = 4 << 20
	// FeedTimeout is the total budget for one feed read including the body.
	FeedTimeout = 20 * time.Second
	// MaxFeedInFlight caps concurrent reads of one host.
	MaxFeedInFlight = 2
	// MaxRequestPathBytes bounds the request line.
	MaxRequestPathBytes = 2048
)

// feedMediaTypes are what a feed may answer with. A source that serves its
// feed as text/html is misconfigured, and the client classifies that as a
// schema failure rather than this connector guessing.
var feedMediaTypes = []string{
	"application/rss+xml",
	"application/atom+xml",
	"application/xml",
	"text/xml",
	"application/rdf+xml",
}

// ErrUnsupportedMethod refuses a method this connector does not implement. It
// refuses rather than falling back: a policy that says "api" and is read as a
// feed is a policy whose promises were not kept.
var ErrUnsupportedMethod = errors.New("acquisition/outbound: this connector reads feeds only")

// ErrNotAFeed refuses a document whose root element is neither RSS nor Atom.
var ErrNotAFeed = errors.New("acquisition/outbound: the document is neither an RSS channel nor an Atom feed")

// FeedFetcher implements application.SourceFetcher.
type FeedFetcher struct {
	clientOptions []httpclient.Option
}

var _ application.SourceFetcher = (*FeedFetcher)(nil)

// NewFeedFetcher builds the connector. The options are the http client's own
// and exist for the test seam that lets an httptest server stand in for a real
// host; a composition root passes none.
func NewFeedFetcher(options ...httpclient.Option) *FeedFetcher {
	return &FeedFetcher{clientOptions: options}
}

// Fetch reads one feed under the promises the request carries.
func (f *FeedFetcher) Fetch(ctx context.Context, scope sk.DataScope, request application.FetchRequest) (application.FetchResult, error) {
	if scope.Validate() != nil || !scope.IsTenant() {
		return application.FetchResult{}, application.NewFetchError(application.FetchRefusedLocally, false, application.ErrScopeRequired)
	}
	if request.Method != domain.MethodFeed {
		return application.FetchResult{}, application.NewFetchError(application.FetchRefusedLocally, false, fmt.Errorf("%w: got %q", ErrUnsupportedMethod, request.Method))
	}
	if strings.TrimSpace(request.UserAgent) == "" {
		return application.FetchResult{}, application.NewFetchError(application.FetchRefusedLocally, false, application.ErrNoUserAgent)
	}
	policy, path, err := feedPolicy(request.Endpoint, request.UserAgent)
	if err != nil {
		return application.FetchResult{}, application.NewFetchError(application.FetchRefusedLocally, false, err)
	}
	client, err := httpclient.New(policy, f.clientOptions...)
	if err != nil {
		return application.FetchResult{}, application.NewFetchError(application.FetchRefusedLocally, false, fmt.Errorf("acquisition/outbound: feed client: %w", err))
	}
	result, err := client.Do(ctx, httpclient.Request{Method: "GET", Path: path})
	if err != nil {
		return application.FetchResult{}, fetchError(err)
	}
	parsed, err := parseFeed(result.Body, result.MediaType, request.MaxItems)
	if err != nil {
		// A document that is not the kind the method promised is unreadable,
		// not unreachable: reading it again will produce the same thing.
		return application.FetchResult{}, application.NewFetchError(application.FetchUnreadable, false, err)
	}
	return parsed, nil
}

// feedPolicy turns the endpoint the policy names into the one host and the one
// path this client may ever reach. The whole path is the prefix and the request
// path is "/", so the client is locked to exactly this document: a connector
// that could walk to a sibling path would be a connector that could be aimed
// somewhere the tenant never agreed to.
func feedPolicy(endpoint, userAgent string) (httpclient.Policy, string, error) {
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil {
		return httpclient.Policy{}, "", fmt.Errorf("acquisition/outbound: endpoint: %w", err)
	}
	if parsed.Scheme != "https" || parsed.Host == "" {
		return httpclient.Policy{}, "", application.ErrEndpointNotHTTPS
	}
	if parsed.RawQuery != "" {
		// A feed whose identity depends on a query string is one this
		// connector would have to re-assemble on every read. The policy's
		// endpoint is the document; a query is refused rather than dropped
		// silently, which would read a different document than the one the
		// tenant registered.
		return httpclient.Policy{}, "", application.ErrEndpointHasQuery
	}
	prefix := parsed.EscapedPath()
	if prefix == "" {
		prefix = "/"
	}
	if len(prefix) > 1 {
		prefix = strings.TrimSuffix(prefix, "/")
	}
	return httpclient.Policy{
		Host:                strings.ToLower(parsed.Hostname()),
		Port:                parsed.Port(),
		PathPrefix:          prefix,
		Methods:             []string{"GET"},
		AcceptMediaTypes:    feedMediaTypes,
		UserAgent:           userAgent,
		MaxResponseBytes:    MaxFeedBytes,
		MaxRequestPathBytes: MaxRequestPathBytes,
		Timeout:             FeedTimeout,
		MaxInFlight:         MaxFeedInFlight,
	}, "/", nil
}

// --- parsing --------------------------------------------------------------------

// rssDocument is RSS 2.0 and RDF/RSS 1.0 as far as this connector reads them:
// a channel of items, each with a title, a link, an optional guid and an
// optional publication date. Everything else in the document is the source's
// business and is carried, unread, as the item's raw bytes.
type rssDocument struct {
	Channel struct {
		Title string    `xml:"title"`
		Items []rssItem `xml:"item"`
	} `xml:"channel"`
	// RDF/RSS 1.0 puts items beside the channel rather than inside it.
	Items []rssItem `xml:"item"`
}

type rssItem struct {
	Title   string `xml:"title"`
	Link    string `xml:"link"`
	Guid    string `xml:"guid"`
	PubDate string `xml:"pubDate"`
	Date    string `xml:"date"`
	Raw     []byte `xml:",innerxml"`
}

type atomDocument struct {
	Title   string      `xml:"title"`
	Entries []atomEntry `xml:"entry"`
}

type atomEntry struct {
	Title     string     `xml:"title"`
	Id        string     `xml:"id"`
	Links     []atomLink `xml:"link"`
	Updated   string     `xml:"updated"`
	Published string     `xml:"published"`
	Raw       []byte     `xml:",innerxml"`
}

type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
}

// parseFeed reads the envelope and maps its items. The root element decides
// which vocabulary is used; a document with any other root is refused rather
// than guessed at.
func parseFeed(body []byte, mediaType string, maxItems uint32) (application.FetchResult, error) {
	root, err := rootElement(body)
	if err != nil {
		return application.FetchResult{}, err
	}
	switch root {
	case "rss", "RDF":
		var document rssDocument
		if err := xml.Unmarshal(body, &document); err != nil {
			return application.FetchResult{}, fmt.Errorf("acquisition/outbound: rss: %w", err)
		}
		items := document.Channel.Items
		if len(items) == 0 {
			items = document.Items
		}
		return mapRSS(items, mediaType, maxItems), nil
	case "feed":
		var document atomDocument
		if err := xml.Unmarshal(body, &document); err != nil {
			return application.FetchResult{}, fmt.Errorf("acquisition/outbound: atom: %w", err)
		}
		return mapAtom(document.Entries, mediaType, maxItems), nil
	default:
		return application.FetchResult{}, fmt.Errorf("%w: root element is %q", ErrNotAFeed, root)
	}
}

// rootElement reads just far enough to learn the document's vocabulary. It
// uses the decoder rather than a string search so that a document mentioning
// "<feed" inside a comment or a CDATA section cannot change how it is read.
func rootElement(body []byte) (string, error) {
	decoder := xml.NewDecoder(strings.NewReader(string(body)))
	for {
		token, err := decoder.Token()
		if err != nil {
			return "", fmt.Errorf("%w: no element found", ErrNotAFeed)
		}
		if start, ok := token.(xml.StartElement); ok {
			return start.Name.Local, nil
		}
	}
}

func mapRSS(items []rssItem, mediaType string, maxItems uint32) application.FetchResult {
	out := application.FetchResult{}
	for _, item := range items {
		id := strings.TrimSpace(item.Guid)
		if id == "" {
			id = strings.TrimSpace(item.Link)
		}
		published, dated := feedTime(item.PubDate, item.Date)
		out = appendItem(out, application.FetchedItem{
			SourceItemId: id,
			Title:        strings.TrimSpace(item.Title),
			Link:         strings.TrimSpace(item.Link),
			PublishedAt:  published,
			Body:         item.Raw,
			MediaType:    mediaType,
		}, dated, maxItems)
	}
	return summarize(out, len(items))
}

func mapAtom(entries []atomEntry, mediaType string, maxItems uint32) application.FetchResult {
	out := application.FetchResult{}
	for _, entry := range entries {
		link := ""
		for _, candidate := range entry.Links {
			if candidate.Rel == "" || candidate.Rel == "alternate" {
				link = strings.TrimSpace(candidate.Href)
				break
			}
		}
		id := strings.TrimSpace(entry.Id)
		if id == "" {
			id = link
		}
		published, dated := feedTime(entry.Published, entry.Updated)
		out = appendItem(out, application.FetchedItem{
			SourceItemId: id,
			Title:        strings.TrimSpace(entry.Title),
			Link:         link,
			PublishedAt:  published,
			Body:         entry.Raw,
			MediaType:    mediaType,
		}, dated, maxItems)
	}
	return summarize(out, len(entries))
}

// appendItem applies the two rules that decide whether an item is usable: it
// must carry an identifier the source itself minted, and it must fit inside
// the batch the run was admitted with.
func appendItem(out application.FetchResult, item application.FetchedItem, dated bool, maxItems uint32) application.FetchResult {
	if item.SourceItemId == "" {
		// No guid and no link. A synthetic id would make this item new on
		// every read, so it is dropped and counted rather than invented.
		out.ItemsDropped++
		return out
	}
	if maxItems > 0 && uint32(len(out.Items)) >= maxItems {
		out.ItemsDropped++
		return out
	}
	if !dated {
		out.Warnings = append(out.Warnings,
			"an item carries no publication date this connector could read; its collection time is recorded instead")
	}
	out.Items = append(out.Items, item)
	return out
}

func summarize(out application.FetchResult, read int) application.FetchResult {
	if len(out.Items) == 0 && read > 0 {
		out.Warnings = append(out.Warnings, "the feed has items but none carried an identifier this connector could use")
	}
	if out.ItemsDropped > 0 {
		out.Warnings = append(out.Warnings,
			fmt.Sprintf("%d of %d items were not collected: the batch limit was reached, or they carried no identifier", out.ItemsDropped, read))
	}
	// One warning per distinct cause, not one per item: a feed of fifty
	// undated items should tell an operator one thing, not fifty.
	out.Warnings = dedupe(out.Warnings)
	return out
}

func dedupe(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if _, done := seen[value]; done {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

// feedLayouts are the date spellings a syndication feed uses in practice. RSS
// specifies RFC 822 and Atom RFC 3339, and real feeds vary within both.
var feedLayouts = []string{
	time.RFC3339,
	time.RFC1123Z,
	time.RFC1123,
	time.RFC822Z,
	time.RFC822,
	"Mon, 02 Jan 2006 15:04:05 -0700",
	"Mon, 2 Jan 2006 15:04:05 -0700",
	"2006-01-02T15:04:05Z07:00",
	"2006-01-02",
}

// feedTime reads the first of the candidate spellings that parses. A date it
// cannot read is reported as absent rather than guessed at, because a wrong
// date on an item is worse than no date: it decides what a later pass thinks
// is recent.
func feedTime(candidates ...string) (time.Time, bool) {
	for _, candidate := range candidates {
		trimmed := strings.TrimSpace(candidate)
		if trimmed == "" {
			continue
		}
		for _, layout := range feedLayouts {
			if parsed, err := time.Parse(layout, trimmed); err == nil {
				return parsed.UTC(), true
			}
		}
	}
	return time.Time{}, false
}

// fetchError translates the transport's classification into Acquisition's.
//
// This mapping is the port's whole job at this seam. Above it, a use case
// knows only whether a source could be read, whose refusal it was, and whether
// reading again later is worth doing; it never learns that a web client was
// involved, which is what lets the next connector not be one.
func fetchError(err error) error {
	switch httpclient.ClassOf(err) {
	case httpclient.ClassUnauthorized, httpclient.ClassBlocked:
		// The source answered and said no. Recorded, never bypassed.
		return application.NewFetchError(application.FetchRefused, false, err)
	case httpclient.ClassRateLimited:
		return application.NewFetchError(application.FetchRateLimited, true, err)
	case httpclient.ClassUpstreamError, httpclient.ClassNetwork:
		return application.NewFetchError(application.FetchUnreachable, true, err)
	case httpclient.ClassDNSBlocked, httpclient.ClassTLSError:
		// A host that does not resolve to a public address, or whose
		// certificate does not check out, is not a transient condition: it is
		// the endpoint being wrong or the connection being untrustworthy.
		return application.NewFetchError(application.FetchUnreachable, false, err)
	case httpclient.ClassTimeout:
		return application.NewFetchError(application.FetchTimedOut, true, err)
	case httpclient.ClassOversize:
		return application.NewFetchError(application.FetchTooLarge, false, err)
	case httpclient.ClassSchema, httpclient.ClassUnexpectedStatus:
		return application.NewFetchError(application.FetchUnreadable, false, err)
	case httpclient.ClassPolicy:
		return application.NewFetchError(application.FetchRefusedLocally, false, err)
	default:
		return application.NewFetchError(application.FetchUnreachable, true, err)
	}
}
