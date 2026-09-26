package httpclient

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

const testUserAgent = "DailyEVNews-Serverless-Test/0 (+read-only fixture client)"

// fakeResolver answers from a fixed table; it never touches the network.
type fakeResolver struct {
	answers map[string][]net.IPAddr
	err     error
}

func (r fakeResolver) LookupIPAddr(_ context.Context, host string) ([]net.IPAddr, error) {
	if r.err != nil {
		return nil, r.err
	}
	return r.answers[host], nil
}

func loopbackServer(t *testing.T, handler http.Handler) (*httptest.Server, Policy, *x509.CertPool) {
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
	policy := Policy{
		Host:             host,
		Port:             port,
		PathPrefix:       "/sarjet/api",
		AcceptMediaTypes: []string{"application/json"},
		UserAgent:        testUserAgent,
		MaxResponseBytes: 4096,
		Timeout:          2 * time.Second,
	}
	return server, policy, pool
}

func newLoopbackClient(t *testing.T, policy Policy, pool *x509.CertPool, opts ...Option) *Client {
	t.Helper()
	opts = append([]Option{WithLoopbackForTests(pool), WithClock(sharedkernel.NewFixedClock(time.Date(2026, 9, 7, 12, 0, 0, 0, time.UTC)))}, opts...)
	client, err := New(policy, opts...)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return client
}

func jsonHandler(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

func TestDoSuccess(t *testing.T) {
	var seen *http.Request
	server, policy, pool := loopbackServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Clone(context.Background())
		jsonHandler(http.StatusOK, `{"ok":true}`)(w, r)
	}))
	_ = server
	client := newLoopbackClient(t, policy, pool)
	result, err := client.Do(context.Background(), Request{Method: "GET", Path: "/stations/id/42/2026-09-07%2012%3A00%3A00", Query: url.Values{"b": {"2"}, "a": {"1 2"}}})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if result.StatusCode != 200 || result.MediaType != "application/json" || string(result.Body) != `{"ok":true}` {
		t.Fatalf("unexpected result %+v", result)
	}
	if seen == nil {
		t.Fatal("server saw no request")
	}
	if seen.URL.RequestURI() != "/sarjet/api/stations/id/42/2026-09-07%2012%3A00%3A00?a=1+2&b=2" {
		t.Fatalf("request uri %q", seen.URL.RequestURI())
	}
	if seen.Header.Get("User-Agent") != testUserAgent || seen.Header.Get("Accept") != "application/json" {
		t.Fatalf("headers %v", seen.Header)
	}
	if seen.Method != "GET" {
		t.Fatalf("method %q", seen.Method)
	}
}

func TestDoClassifiesStatuses(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		headers    map[string]string
		wantClass  Class
		wantRetry  time.Duration
		bodyMarker string
	}{
		{"401 is unauthorized", http.StatusUnauthorized, nil, ClassUnauthorized, 0, "challenge"},
		{"403 is blocked, never bypassed", http.StatusForbidden, map[string]string{"Set-Cookie": "waf=secret"}, ClassBlocked, 0, "waf-challenge-html"},
		{"429 with seconds", http.StatusTooManyRequests, map[string]string{"Retry-After": "30"}, ClassRateLimited, 30 * time.Second, "slow down"},
		{"429 with http date", http.StatusTooManyRequests, map[string]string{"Retry-After": "Mon, 07 Sep 2026 12:05:00 GMT"}, ClassRateLimited, 5 * time.Minute, ""},
		{"429 capped", http.StatusTooManyRequests, map[string]string{"Retry-After": "999999"}, ClassRateLimited, time.Hour, ""},
		{"429 negative ignored", http.StatusTooManyRequests, map[string]string{"Retry-After": "-5"}, ClassRateLimited, 0, ""},
		{"429 past date ignored", http.StatusTooManyRequests, map[string]string{"Retry-After": "Mon, 07 Sep 2026 11:00:00 GMT"}, ClassRateLimited, 0, ""},
		{"429 garbage ignored", http.StatusTooManyRequests, map[string]string{"Retry-After": "soon"}, ClassRateLimited, 0, ""},
		{"503 carries retry-after", http.StatusServiceUnavailable, map[string]string{"Retry-After": "7"}, ClassUpstreamError, 7 * time.Second, ""},
		{"500 is upstream error", http.StatusInternalServerError, nil, ClassUpstreamError, 0, "stack trace"},
		{"404 is unexpected", http.StatusNotFound, nil, ClassUnexpectedStatus, 0, ""},
		{"204 with no body is schema", http.StatusNoContent, nil, ClassSchema, 0, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, policy, pool := loopbackServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				for k, v := range tc.headers {
					w.Header().Set(k, v)
				}
				w.Header().Set("Content-Type", "text/html")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte("<html>" + tc.bodyMarker + "</html>"))
			}))
			client := newLoopbackClient(t, policy, pool)
			result, err := client.Do(context.Background(), Request{Method: "GET", Path: "/stations"})
			if ClassOf(err) != tc.wantClass {
				t.Fatalf("class = %q (%v), want %q", ClassOf(err), err, tc.wantClass)
			}
			if result.Body != nil {
				t.Fatalf("body of a failed request must not be returned: %q", result.Body)
			}
			if result.RetryAfter != tc.wantRetry {
				t.Fatalf("retry-after = %v, want %v", result.RetryAfter, tc.wantRetry)
			}
			if tc.bodyMarker != "" && strings.Contains(err.Error(), tc.bodyMarker) {
				t.Fatalf("error string leaks the body: %q", err.Error())
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatalf("error string leaks a header: %q", err.Error())
			}
			var classified *Error
			if !errors.As(err, &classified) || classified.StatusCode != tc.status && tc.status != http.StatusNoContent {
				t.Fatalf("status code not carried: %v", err)
			}
			if !errors.Is(err, &Error{Class: tc.wantClass}) {
				t.Fatalf("errors.Is by class failed for %v", err)
			}
		})
	}
}

func TestDoRefusesRedirect(t *testing.T) {
	_, policy, pool := loopbackServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://attacker.invalid/steal", http.StatusFound)
	}))
	client := newLoopbackClient(t, policy, pool)
	_, err := client.Do(context.Background(), Request{Method: "GET", Path: "/stations"})
	if ClassOf(err) != ClassPolicy {
		t.Fatalf("class = %q (%v), want policy", ClassOf(err), err)
	}
}

func TestDoRejectsWrongMediaType(t *testing.T) {
	_, policy, pool := loopbackServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html>challenge</html>"))
	}))
	client := newLoopbackClient(t, policy, pool)
	_, err := client.Do(context.Background(), Request{Method: "GET", Path: "/stations"})
	if ClassOf(err) != ClassSchema {
		t.Fatalf("class = %q (%v), want schema", ClassOf(err), err)
	}
}

func TestDoRejectsOversizeBody(t *testing.T) {
	_, policy, pool := loopbackServer(t, jsonHandler(http.StatusOK, `{"pad":"`+strings.Repeat("x", 5000)+`"}`))
	client := newLoopbackClient(t, policy, pool)
	_, err := client.Do(context.Background(), Request{Method: "GET", Path: "/stations"})
	if ClassOf(err) != ClassOversize {
		t.Fatalf("class = %q (%v), want oversize", ClassOf(err), err)
	}
	exact := strings.Repeat("y", 4096)
	_, policy2, pool2 := loopbackServer(t, jsonHandler(http.StatusOK, exact))
	client2 := newLoopbackClient(t, policy2, pool2)
	result, err := client2.Do(context.Background(), Request{Method: "GET", Path: "/stations"})
	if err != nil || len(result.Body) != 4096 {
		t.Fatalf("exact-limit body must pass: %v", err)
	}
}

func TestDoTimesOut(t *testing.T) {
	// The handler blocks on a channel the test controls rather than on the
	// request context.
	//
	// Blocking on the request context makes the outcome a race: the client's
	// timeout cancels the request, the handler returns immediately, and the
	// server writes an implicit empty 200 — which under load can reach the
	// client before its own deadline error surfaces, so the call is classified
	// as a schema failure instead of a timeout. Holding the handler open means
	// the server never responds at all, and the only outcome the client can
	// reach is the one this test is about.
	//
	// The release is deferred rather than registered with t.Cleanup: the
	// server's own Close is a cleanup, cleanups run last-in-first-out, and a
	// Close that runs while the handler is still blocked waits forever.
	release := make(chan struct{})
	defer close(release)
	_, policy, pool := loopbackServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	policy.Timeout = 200 * time.Millisecond
	client := newLoopbackClient(t, policy, pool)
	_, err := client.Do(context.Background(), Request{Method: "GET", Path: "/stations"})
	if ClassOf(err) != ClassTimeout {
		t.Fatalf("class = %q (%v), want timeout", ClassOf(err), err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline cause not preserved: %v", err)
	}
}

// headerTimeout is the error the transport returns when its response-header
// timer fires: a net.Error that reports a timeout and, like net/http's own
// timeoutError, matches context.DeadlineExceeded although no context expired.
type headerTimeout struct{}

func (headerTimeout) Error() string     { return "net/http: timeout awaiting response headers" }
func (headerTimeout) Timeout() bool     { return true }
func (headerTimeout) Temporary() bool   { return true }
func (headerTimeout) Is(err error) bool { return err == context.DeadlineExceeded }

// The transport's response-header timer and the request's context deadline are
// the same policy timeout. When the timer fires first the context is still
// live, and the timeout must carry the deadline cause all the same; before,
// that depended on which timer won, and TestDoTimesOut failed intermittently.
func TestATransportTimerThatBeatsTheContextStillReportsTheDeadline(t *testing.T) {
	ctx := context.Background()
	err := classifyTransportError(ctx, headerTimeout{})
	if ClassOf(err) != ClassTimeout {
		t.Fatalf("class = %q, want timeout", ClassOf(err))
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline cause not preserved: %v", err)
	}
	if strings.Contains(err.Error(), "awaiting response headers") {
		t.Errorf("the transport's own text reached the error string: %v", err)
	}
}

// A transport error that reports a cancellation while the request's context
// is still live keeps that cause rather than none.
func TestATransportCancellationBeforeTheContextKeepsItsCause(t *testing.T) {
	err := classifyTransportError(context.Background(), fmt.Errorf("round trip: %w", context.Canceled))
	if ClassOf(err) != ClassTimeout {
		t.Fatalf("class = %q, want timeout", ClassOf(err))
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation cause not preserved: %v", err)
	}
}

func TestDoCancelledContext(t *testing.T) {
	_, policy, pool := loopbackServer(t, jsonHandler(http.StatusOK, `{}`))
	client := newLoopbackClient(t, policy, pool)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := client.Do(ctx, Request{Method: "GET", Path: "/stations"})
	if ClassOf(err) != ClassTimeout {
		t.Fatalf("class = %q (%v), want timeout", ClassOf(err), err)
	}
}

func TestDoTLSFailure(t *testing.T) {
	_, policy, _ := loopbackServer(t, jsonHandler(http.StatusOK, `{}`))
	client := newLoopbackClient(t, policy, x509.NewCertPool())
	_, err := client.Do(context.Background(), Request{Method: "GET", Path: "/stations"})
	if ClassOf(err) != ClassTLSError {
		t.Fatalf("class = %q (%v), want tls_error", ClassOf(err), err)
	}
}

func TestDialBlocksPrivateResolution(t *testing.T) {
	policy := Policy{Host: "source.example", PathPrefix: "/api", AcceptMediaTypes: []string{"application/json"}, UserAgent: testUserAgent, Timeout: time.Second}
	cases := []struct {
		name     string
		resolver Resolver
	}{
		{"private answer", fakeResolver{answers: map[string][]net.IPAddr{"source.example": {{IP: net.ParseIP("10.0.0.8")}}}}},
		{"metadata answer", fakeResolver{answers: map[string][]net.IPAddr{"source.example": {{IP: net.ParseIP("169.254.169.254")}}}}},
		{"loopback answer without relaxation", fakeResolver{answers: map[string][]net.IPAddr{"source.example": {{IP: net.ParseIP("127.0.0.1")}}}}},
		{"empty answer", fakeResolver{answers: map[string][]net.IPAddr{}}},
		{"resolver error", fakeResolver{err: errors.New("nxdomain")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, err := New(policy, WithResolver(tc.resolver))
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			_, err = client.Do(context.Background(), Request{Method: "GET", Path: "/v1"})
			if ClassOf(err) != ClassDNSBlocked {
				t.Fatalf("class = %q (%v), want dns_blocked", ClassOf(err), err)
			}
		})
	}
}

func TestDialRejectsForeignTarget(t *testing.T) {
	policy := Policy{Host: "source.example", PathPrefix: "/api", AcceptMediaTypes: []string{"application/json"}, UserAgent: testUserAgent}
	client, err := New(policy)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := client.dial(context.Background(), "tcp", "other.example:443"); ClassOf(err) != ClassPolicy {
		t.Fatalf("foreign host: %v", err)
	}
	if _, err := client.dial(context.Background(), "tcp", "source.example:8443"); ClassOf(err) != ClassPolicy {
		t.Fatalf("foreign port: %v", err)
	}
	if _, err := client.dial(context.Background(), "tcp", "malformed"); ClassOf(err) != ClassPolicy {
		t.Fatalf("malformed address: %v", err)
	}
}

func TestBuildURLPolicy(t *testing.T) {
	policy := Policy{Host: "source.example", PathPrefix: "/sarjet/api", AcceptMediaTypes: []string{"application/json"}, UserAgent: testUserAgent, MaxRequestPathBytes: 64}
	client, err := New(policy)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	cases := []struct {
		name    string
		request Request
		want    string
	}{
		{"root", Request{Method: "GET", Path: "/"}, "https://source.example/sarjet/api"},
		{"plain", Request{Method: "GET", Path: "/stations"}, "https://source.example/sarjet/api/stations"},
		{"encoded segment", Request{Method: "GET", Path: "/stations/search/%7B%22text%22%3A%22a%22%7D"}, "https://source.example/sarjet/api/stations/search/%7B%22text%22%3A%22a%22%7D"},
		{"query encoded", Request{Method: "GET", Path: "/x", Query: url.Values{"q": {"a&b"}}}, "https://source.example/sarjet/api/x?q=a%26b"},
		{"head allowed when listed", Request{Method: "HEAD", Path: "/x"}, ""},
		{"post refused", Request{Method: "POST", Path: "/x"}, ""},
		{"relative refused", Request{Method: "GET", Path: "stations"}, ""},
		{"empty refused", Request{Method: "GET", Path: ""}, ""},
		{"double slash refused", Request{Method: "GET", Path: "//evil"}, ""},
		{"dot segment refused", Request{Method: "GET", Path: "/a/../b"}, ""},
		{"single dot refused", Request{Method: "GET", Path: "/./b"}, ""},
		{"trailing slash refused", Request{Method: "GET", Path: "/a/"}, ""},
		{"query in path refused", Request{Method: "GET", Path: "/a?b=1"}, ""},
		{"fragment refused", Request{Method: "GET", Path: "/a#b"}, ""},
		{"crlf refused", Request{Method: "GET", Path: "/a\r\nX: y"}, ""},
		{"backslash refused", Request{Method: "GET", Path: "/a\\b"}, ""},
		{"encoded slash refused", Request{Method: "GET", Path: "/a%2Fb"}, ""},
		{"encoded query refused", Request{Method: "GET", Path: "/a%3Fb"}, ""},
		{"bad percent refused", Request{Method: "GET", Path: "/a%ZZ"}, ""},
		{"too long refused", Request{Method: "GET", Path: "/" + strings.Repeat("a", 70)}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target, err := client.buildURL(tc.request)
			if tc.want == "" {
				if tc.name == "head allowed when listed" {
					if ClassOf(err) != ClassPolicy {
						t.Fatalf("HEAD must be refused when the policy lists GET only: %v", err)
					}
					return
				}
				if ClassOf(err) != ClassPolicy {
					t.Fatalf("want policy refusal, got %v (%v)", target, err)
				}
				return
			}
			if err != nil || target.String() != tc.want {
				t.Fatalf("buildURL = %v, %v; want %s", target, err, tc.want)
			}
		})
	}
}

func TestInFlightCap(t *testing.T) {
	release := make(chan struct{})
	entered := make(chan struct{}, 1)
	_, policy, pool := loopbackServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		<-release
		jsonHandler(http.StatusOK, `{}`)(w, r)
	}))
	policy.MaxInFlight = 1
	client := newLoopbackClient(t, policy, pool)
	done := make(chan error, 1)
	go func() {
		_, err := client.Do(context.Background(), Request{Method: "GET", Path: "/slow"})
		done <- err
	}()
	<-entered
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := client.Do(ctx, Request{Method: "GET", Path: "/second"})
	if ClassOf(err) != ClassTimeout {
		t.Fatalf("second request must wait for admission and honour cancellation: %v", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("first request: %v", err)
	}
}

func TestNewRejectsInvalidPolicies(t *testing.T) {
	valid := Policy{Host: "source.example", PathPrefix: "/api", AcceptMediaTypes: []string{"application/json"}, UserAgent: testUserAgent}
	mutate := func(f func(*Policy)) Policy {
		p := valid
		p.Methods = append([]string(nil), valid.Methods...)
		p.AcceptMediaTypes = append([]string(nil), valid.AcceptMediaTypes...)
		f(&p)
		return p
	}
	cases := []struct {
		name   string
		policy Policy
	}{
		{"empty host", mutate(func(p *Policy) { p.Host = "" })},
		{"host with scheme", mutate(func(p *Policy) { p.Host = "https://source.example" })},
		{"host with port", mutate(func(p *Policy) { p.Host = "source.example:443" })},
		{"host with userinfo", mutate(func(p *Policy) { p.Host = "user@example.com" })},
		{"loopback host without relaxation", mutate(func(p *Policy) { p.Host = "127.0.0.1" })},
		{"localhost without relaxation", mutate(func(p *Policy) { p.Host = "localhost" })},
		{"non-numeric port", mutate(func(p *Policy) { p.Port = "http" })},
		{"relative prefix", mutate(func(p *Policy) { p.PathPrefix = "api" })},
		{"trailing slash prefix", mutate(func(p *Policy) { p.PathPrefix = "/api/" })},
		{"dot-dot prefix", mutate(func(p *Policy) { p.PathPrefix = "/api/.." })},
		{"empty prefix", mutate(func(p *Policy) { p.PathPrefix = "" })},
		{"post method", mutate(func(p *Policy) { p.Methods = []string{"POST"} })},
		{"no media type", mutate(func(p *Policy) { p.AcceptMediaTypes = nil })},
		{"media type with parameter", mutate(func(p *Policy) { p.AcceptMediaTypes = []string{"application/json; charset=utf-8"} })},
		{"malformed media type", mutate(func(p *Policy) { p.AcceptMediaTypes = []string{"json"} })},
		{"empty user agent", mutate(func(p *Policy) { p.UserAgent = "  " })},
		{"user agent with crlf", mutate(func(p *Policy) { p.UserAgent = "a\r\nb" })},
		{"negative response bytes", mutate(func(p *Policy) { p.MaxResponseBytes = -1 })},
		{"negative path bytes", mutate(func(p *Policy) { p.MaxRequestPathBytes = -1 })},
		{"negative timeout", mutate(func(p *Policy) { p.Timeout = -time.Second })},
		{"timeout above a minute", mutate(func(p *Policy) { p.Timeout = 2 * time.Minute })},
		{"negative in-flight", mutate(func(p *Policy) { p.MaxInFlight = -1 })},
		{"in-flight above 64", mutate(func(p *Policy) { p.MaxInFlight = 65 })},
		{"negative retry-after cap", mutate(func(p *Policy) { p.MaxRetryAfter = -1 })},
		{"tls floor below 1.2", mutate(func(p *Policy) { p.TLSMinVersion = 0x0302 })},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := New(tc.policy); !errors.Is(err, ErrInvalidPolicy) {
				t.Fatalf("New = %v, want ErrInvalidPolicy", err)
			}
		})
	}
	client, err := New(valid)
	if err != nil {
		t.Fatalf("valid policy rejected: %v", err)
	}
	got := client.Policy()
	if got.Port != DefaultPort || got.Timeout != DefaultTimeout || got.MaxInFlight != DefaultMaxInFlight || got.MaxResponseBytes != DefaultMaxResponseBytes || got.MaxRequestPathBytes != DefaultMaxRequestPathBytes || got.MaxRetryAfter != DefaultMaxRetryAfter || got.TLSMinVersion != 0x0303 || len(got.Methods) != 1 || got.Methods[0] != "GET" {
		t.Fatalf("defaults not applied: %+v", got)
	}
	upper := valid
	upper.Host = "Source.Example"
	upper.AcceptMediaTypes = []string{" Application/JSON "}
	client, err = New(upper)
	if err != nil || client.Policy().Host != "source.example" || client.Policy().AcceptMediaTypes[0] != "application/json" {
		t.Fatalf("normalization failed: %+v %v", client.Policy(), err)
	}
}

func TestOptionsFailClosed(t *testing.T) {
	valid := Policy{Host: "source.example", PathPrefix: "/api", AcceptMediaTypes: []string{"application/json"}, UserAgent: testUserAgent}
	if _, err := New(valid, WithResolver(nil)); !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("nil resolver: %v", err)
	}
	if _, err := New(valid, WithClock(nil)); !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("nil clock: %v", err)
	}
	if _, err := New(valid, WithLoopbackForTests(x509.NewCertPool())); !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("loopback relaxation on a public host: %v", err)
	}
	loop := valid
	loop.Host = "127.0.0.1"
	if _, err := New(loop, WithLoopbackForTests(nil)); !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("loopback relaxation without a pool: %v", err)
	}
}

func TestIsPublicUnicast(t *testing.T) {
	cases := []struct {
		address string
		want    bool
	}{
		{"8.8.8.8", true},
		{"193.140.1.1", true},
		{"0.0.0.0", false},
		{"0.1.2.3", false},
		{"10.1.2.3", false},
		{"127.0.0.1", false},
		{"100.64.0.1", false},
		{"100.127.255.255", false},
		{"100.128.0.1", true},
		{"169.254.169.254", false},
		{"172.16.0.1", false},
		{"172.32.0.1", true},
		{"192.0.0.1", false},
		{"192.0.2.1", false},
		{"192.88.99.1", false},
		{"192.168.1.1", false},
		{"198.18.0.1", false},
		{"198.19.255.255", false},
		{"198.51.100.1", false},
		{"203.0.113.1", false},
		{"224.0.0.1", false},
		{"240.0.0.1", false},
		{"255.255.255.255", false},
		{"2a00:1450:4001::1", true},
		{"::", false},
		{"::1", false},
		{"fc00::1", false},
		{"fd12::1", false},
		{"fe80::1", false},
		{"ff02::1", false},
		{"2001:db8::1", false},
		{"2002:c0a8:0101::1", false},
		{"2002:0808:0808::1", true},
		{"::ffff:10.0.0.1", false},
		{"::ffff:8.8.8.8", true},
	}
	for _, tc := range cases {
		ip := net.ParseIP(tc.address)
		if ip == nil {
			t.Fatalf("bad test address %q", tc.address)
		}
		if got := IsPublicUnicast(ip); got != tc.want {
			t.Errorf("IsPublicUnicast(%s) = %v, want %v", tc.address, got, tc.want)
		}
	}
	if IsPublicUnicast(nil) || IsPublicUnicast(net.IP{1, 2, 3}) {
		t.Error("nil or malformed ip must not be public")
	}
}

func TestErrorStrings(t *testing.T) {
	withStatus := &Error{Class: ClassBlocked, StatusCode: 403, Op: "response"}
	if withStatus.Error() != "httpclient: response: blocked (status 403)" {
		t.Fatalf("unexpected %q", withStatus.Error())
	}
	withCause := &Error{Class: ClassDNSBlocked, Op: "resolve", cause: errors.New("no public unicast address")}
	if withCause.Error() != "httpclient: resolve: dns_blocked: no public unicast address" {
		t.Fatalf("unexpected %q", withCause.Error())
	}
	bare := &Error{Class: ClassTLSError, Op: "tls"}
	if bare.Error() != "httpclient: tls: tls_error" {
		t.Fatalf("unexpected %q", bare.Error())
	}
	if ClassOf(errors.New("plain")) != "" {
		t.Fatal("ClassOf must ignore foreign errors")
	}
	if errors.Is(withStatus, &Error{Class: ClassBlocked, StatusCode: 404}) {
		t.Fatal("status-specific match must respect the status")
	}
	if safeNetError(nil) != nil {
		t.Fatal("safeNetError(nil) must be nil")
	}
	if safeNetError(&net.OpError{Op: "dial", Err: errors.New("10.0.0.1 refused")}).Error() != "dial failed" {
		t.Fatal("safeNetError must drop addresses")
	}
}
