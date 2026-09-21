package outbound_test

import (
	"context"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpclient"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The connector is exercised against a real TLS server over the real client,
// because what is worth proving here is not the XML mapping alone: it is that
// a tenant-supplied URL goes through a locked-down client, that what comes
// back is classified in Acquisition's words rather than HTTP's, and that a
// source which says no is recorded rather than worked around.

const feedAgent = "daily-ev-news/0.1 (+https://example.org/bot)"

// servedFeed starts a TLS server for one document and returns a fetcher that
// trusts it plus the endpoint to ask for.
func servedFeed(t *testing.T, mediaType string, body string) (*outbound.FeedFetcher, string) {
	t.Helper()
	return servedHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", mediaType)
		_, _ = w.Write([]byte(body))
	}))
}

func servedHandler(t *testing.T, handler http.Handler) (*outbound.FeedFetcher, string) {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	address, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("server url: %v", err)
	}
	host, port, err := net.SplitHostPort(address.Host)
	if err != nil {
		t.Fatalf("server host: %v", err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(server.Certificate())
	fetcher := outbound.NewFeedFetcher(httpclient.WithLoopbackForTests(pool))
	return fetcher, "https://" + net.JoinHostPort(host, port) + "/feed.xml"
}

func feedRequest(endpoint string, maxItems uint32) application.FetchRequest {
	return application.FetchRequest{
		Endpoint: endpoint, Method: domain.MethodFeed, UserAgent: feedAgent, MaxItems: maxItems,
	}
}

const rssBody = `<?xml version="1.0"?>
<rss version="2.0"><channel>
<title>EV wire</title>
<item>
  <title>Corridor opens to electric trucks</title>
  <link>https://example.org/a</link>
  <guid>urn:example:a</guid>
  <pubDate>Mon, 21 Sep 2026 08:00:00 +0000</pubDate>
  <description>Twelve 350 kW chargers.</description>
</item>
<item>
  <title>Tariff review published</title>
  <link>https://example.org/b</link>
  <guid>urn:example:b</guid>
  <pubDate>Mon, 21 Sep 2026 09:30:00 +0000</pubDate>
</item>
</channel></rss>`

const atomBody = `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
<title>EV wire</title>
<entry>
  <title>Charging network adds a hundred sites</title>
  <id>urn:example:atom-1</id>
  <link rel="alternate" href="https://example.org/atom-1"/>
  <published>2026-09-21T08:00:00Z</published>
  <summary>A hundred sites.</summary>
</entry>
</feed>`

func TestFeedFetcherReadsRSS(t *testing.T) {
	pair := tenanttest.Paired(t)
	fetcher, endpoint := servedFeed(t, "application/rss+xml", rssBody)

	result, err := fetcher.Fetch(context.Background(), pair.A.Context.Scope(), feedRequest(endpoint, 10))
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if len(result.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(result.Items))
	}
	first := result.Items[0]
	if first.SourceItemId != "urn:example:a" {
		t.Errorf("source item id = %q, want the guid", first.SourceItemId)
	}
	if first.Title != "Corridor opens to electric trucks" || first.Link != "https://example.org/a" {
		t.Errorf("item = %+v", first)
	}
	if first.PublishedAt.IsZero() || first.PublishedAt.Year() != 2026 {
		t.Errorf("published at = %v", first.PublishedAt)
	}
	// The body is the item's own bytes, carried and not interpreted.
	if !strings.Contains(string(first.Body), "350 kW chargers") {
		t.Errorf("the body does not carry the item's own bytes: %q", string(first.Body))
	}
}

func TestFeedFetcherReadsAtom(t *testing.T) {
	pair := tenanttest.Paired(t)
	fetcher, endpoint := servedFeed(t, "application/atom+xml", atomBody)

	result, err := fetcher.Fetch(context.Background(), pair.A.Context.Scope(), feedRequest(endpoint, 10))
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if len(result.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(result.Items))
	}
	if result.Items[0].SourceItemId != "urn:example:atom-1" {
		t.Errorf("source item id = %q, want the entry id", result.Items[0].SourceItemId)
	}
	if result.Items[0].Link != "https://example.org/atom-1" {
		t.Errorf("link = %q, want the alternate link", result.Items[0].Link)
	}
}

// The batch limit is the run's, and the connector reports what it left rather
// than making a bounded read look like a short feed.
func TestFeedFetcherHonoursTheBatchLimitAndSaysWhatItDropped(t *testing.T) {
	pair := tenanttest.Paired(t)
	fetcher, endpoint := servedFeed(t, "application/rss+xml", rssBody)

	result, err := fetcher.Fetch(context.Background(), pair.A.Context.Scope(), feedRequest(endpoint, 1))
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if len(result.Items) != 1 || result.ItemsDropped != 1 {
		t.Fatalf("items = %d dropped = %d, want 1 and 1", len(result.Items), result.ItemsDropped)
	}
	if len(result.Warnings) == 0 {
		t.Errorf("a bounded read reported no warning")
	}
}

// An item with neither a guid nor a link cannot be re-read idempotently, so it
// is dropped rather than given an id this platform invented.
func TestFeedFetcherDropsAnItemWithNoIdentifierOfItsOwn(t *testing.T) {
	pair := tenanttest.Paired(t)
	body := `<rss version="2.0"><channel><item><title>Anonymous</title></item></channel></rss>`
	fetcher, endpoint := servedFeed(t, "application/rss+xml", body)

	result, err := fetcher.Fetch(context.Background(), pair.A.Context.Scope(), feedRequest(endpoint, 10))
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if len(result.Items) != 0 || result.ItemsDropped != 1 {
		t.Fatalf("items = %d dropped = %d, want 0 and 1", len(result.Items), result.ItemsDropped)
	}
}

// An undated item is collected and flagged, not refused: the date is the
// source's to provide and its absence is a thing an operator should see.
func TestFeedFetcherWarnsOnAnUndatedItem(t *testing.T) {
	pair := tenanttest.Paired(t)
	body := `<rss version="2.0"><channel><item><title>No date</title><guid>urn:x</guid></item></channel></rss>`
	fetcher, endpoint := servedFeed(t, "application/rss+xml", body)

	result, err := fetcher.Fetch(context.Background(), pair.A.Context.Scope(), feedRequest(endpoint, 10))
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if len(result.Items) != 1 || !result.Items[0].PublishedAt.IsZero() {
		t.Fatalf("items = %+v", result.Items)
	}
	if len(result.Warnings) != 1 {
		t.Errorf("warnings = %v, want exactly one", result.Warnings)
	}
}

// The transport's classification never reaches the use case: every failure is
// reported in Acquisition's own vocabulary.
func TestFeedFetcherTranslatesFailuresIntoAcquisitionsWords(t *testing.T) {
	pair := tenanttest.Paired(t)
	cases := []struct {
		name   string
		status int
		want   application.FetchReason
		retry  bool
	}{
		{"the source says no", http.StatusForbidden, application.FetchRefused, false},
		{"the source asks for a slower pace", http.StatusTooManyRequests, application.FetchRateLimited, true},
		{"the source is broken", http.StatusInternalServerError, application.FetchUnreachable, true},
		{"the source answers with something else", http.StatusNotFound, application.FetchUnreadable, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fetcher, endpoint := servedHandler(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
			}))
			_, err := fetcher.Fetch(context.Background(), pair.A.Context.Scope(), feedRequest(endpoint, 10))
			if application.ReasonOf(err) != tc.want {
				t.Fatalf("reason = %q, want %q (err %v)", application.ReasonOf(err), tc.want, err)
			}
			var fetchErr *application.FetchError
			if errors.As(err, &fetchErr) && fetchErr.Retryable != tc.retry {
				t.Errorf("retryable = %v, want %v", fetchErr.Retryable, tc.retry)
			}
			// The upstream's own words never travel on the error's reason.
			if strings.Contains(string(application.ReasonOf(err)), "HTTP") {
				t.Errorf("the reason carries transport wording: %q", application.ReasonOf(err))
			}
		})
	}
}

// A document that is not a feed is unreadable rather than unreachable: reading
// it again would produce the same thing.
func TestFeedFetcherRefusesADocumentThatIsNotAFeed(t *testing.T) {
	pair := tenanttest.Paired(t)
	fetcher, endpoint := servedFeed(t, "application/xml", `<html><body>not a feed</body></html>`)

	_, err := fetcher.Fetch(context.Background(), pair.A.Context.Scope(), feedRequest(endpoint, 10))
	if application.ReasonOf(err) != application.FetchUnreadable {
		t.Fatalf("reason = %q, want unreadable (err %v)", application.ReasonOf(err), err)
	}
}

// Everything the connector refuses before it sends anything is refused
// locally, which is the caller's to fix and never the source's fault.
func TestFeedFetcherRefusesBadRequestsLocally(t *testing.T) {
	pair := tenanttest.Paired(t)
	fetcher, endpoint := servedFeed(t, "application/rss+xml", rssBody)

	cases := map[string]application.FetchRequest{
		"a plaintext endpoint":                       {Endpoint: "http://example.org/feed.xml", Method: domain.MethodFeed, UserAgent: feedAgent},
		"an endpoint with a query":                   {Endpoint: "https://example.org/feed.xml?page=2", Method: domain.MethodFeed, UserAgent: feedAgent},
		"a method this connector does not implement": {Endpoint: endpoint, Method: domain.MethodScrape, UserAgent: feedAgent},
		"no user agent":                              {Endpoint: endpoint, Method: domain.MethodFeed, UserAgent: "  "},
	}
	for name, request := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := fetcher.Fetch(context.Background(), pair.A.Context.Scope(), request)
			if application.ReasonOf(err) != application.FetchRefusedLocally {
				t.Fatalf("reason = %q, want refused_locally (err %v)", application.ReasonOf(err), err)
			}
		})
	}
}

// A fetch is performed for one tenant. Without a tenant scope it files its
// evidence nowhere, so it does not happen.
func TestFeedFetcherRefusesAFetchForNobody(t *testing.T) {
	fetcher, endpoint := servedFeed(t, "application/rss+xml", rssBody)
	for name, scope := range unscopedCases() {
		t.Run(name, func(t *testing.T) {
			_, err := fetcher.Fetch(context.Background(), scope, feedRequest(endpoint, 10))
			if application.ReasonOf(err) != application.FetchRefusedLocally {
				t.Fatalf("reason = %q, want refused_locally", application.ReasonOf(err))
			}
		})
	}
}

// The honest user agent the policy promised is what the source actually sees.
func TestFeedFetcherSendsThePromisedUserAgent(t *testing.T) {
	pair := tenanttest.Paired(t)
	seen := make(chan string, 1)
	fetcher, endpoint := servedHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = w.Write([]byte(rssBody))
	}))
	if _, err := fetcher.Fetch(context.Background(), pair.A.Context.Scope(), feedRequest(endpoint, 10)); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if got := <-seen; got != feedAgent {
		t.Fatalf("user agent = %q, want %q", got, feedAgent)
	}
}
