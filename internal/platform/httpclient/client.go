package httpclient

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Class is the safe classification of one request outcome (security document
// section 7, RB-07). Every class other than ClassOK is terminal for the
// request; none is a signal to retry with different identity or to bypass a
// control.
type Class string

const (
	// ClassOK is a 2xx response with an accepted media type within bounds.
	ClassOK Class = "ok"
	// ClassUnauthorized is an upstream 401.
	ClassUnauthorized Class = "unauthorized"
	// ClassBlocked is an upstream 403: recorded as blocked access, never
	// bypassed (AGENTS.md, SEC-EPDK-001).
	ClassBlocked Class = "blocked"
	// ClassRateLimited is an upstream 429; RetryAfter carries the bounded
	// server hint when one was sent.
	ClassRateLimited Class = "rate_limited"
	// ClassUpstreamError is an upstream 5xx.
	ClassUpstreamError Class = "upstream_error"
	// ClassUnexpectedStatus is any other non-2xx status, including a 3xx
	// because redirects are never followed.
	ClassUnexpectedStatus Class = "unexpected_status"
	// ClassDNSBlocked means the host resolved to no public unicast address
	// or did not resolve at all.
	ClassDNSBlocked Class = "dns_blocked"
	// ClassTLSError is a certificate, hostname or protocol failure.
	ClassTLSError Class = "tls_error"
	// ClassTimeout is a deadline or cancellation before a bounded response.
	ClassTimeout Class = "timeout"
	// ClassOversize is a body larger than the policy allows.
	ClassOversize Class = "oversize"
	// ClassSchema is a response whose media type is not accepted.
	ClassSchema Class = "schema"
	// ClassPolicy is a request refused before sending, or an attempted
	// redirect.
	ClassPolicy Class = "policy"
	// ClassNetwork is any other transport failure.
	ClassNetwork Class = "network"
)

// Error is a classified request failure. It never carries response bytes,
// headers or the full URL.
type Error struct {
	Class      Class
	StatusCode int
	Op         string
	cause      error
}

func (e *Error) Error() string {
	if e.StatusCode != 0 {
		return fmt.Sprintf("httpclient: %s: %s (status %d)", e.Op, e.Class, e.StatusCode)
	}
	if e.cause != nil {
		return fmt.Sprintf("httpclient: %s: %s: %v", e.Op, e.Class, e.cause)
	}
	return fmt.Sprintf("httpclient: %s: %s", e.Op, e.Class)
}

// Unwrap exposes the transport cause for errors.Is on context errors.
func (e *Error) Unwrap() error { return e.cause }

// Is lets errors.Is match on the class: errors.Is(err, &Error{Class: ClassBlocked}).
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Class == e.Class && (t.StatusCode == 0 || t.StatusCode == e.StatusCode)
}

// ClassOf returns the class of a client error, or "" for any other error.
func ClassOf(err error) Class {
	var e *Error
	if errors.As(err, &e) {
		return e.Class
	}
	return ""
}

// Request is one policy-checked call. Path is relative to the policy's
// PathPrefix and must be an absolute, normalized path; Query is encoded by
// the client so a caller never assembles a raw URL.
type Request struct {
	Method string
	Path   string
	Query  url.Values
}

// Result is a successful, bounded response.
type Result struct {
	StatusCode int
	MediaType  string
	Body       []byte
	// RetryAfter is the bounded Retry-After hint of a 429 or 503; it is also
	// set on the *Error returned for those classes.
	RetryAfter time.Duration
	Duration   time.Duration
}

// Option configures a Client.
type Option func(*Client) error

// WithResolver replaces the DNS resolver (tests use a deterministic one).
func WithResolver(resolver Resolver) Option {
	return func(c *Client) error {
		if resolver == nil {
			return fmt.Errorf("%w: nil resolver", ErrInvalidPolicy)
		}
		c.resolver = resolver
		return nil
	}
}

// WithClock replaces the clock used for durations and Retry-After dates.
func WithClock(clock sharedkernel.Clock) Option {
	return func(c *Client) error {
		if clock == nil {
			return fmt.Errorf("%w: nil clock", ErrInvalidPolicy)
		}
		c.clock = clock
		return nil
	}
}

// WithLoopbackForTests lets an httptest TLS server on a loopback address
// stand in for the upstream: loopback resolution is accepted and the given
// root pool verifies the test certificate. It is refused outside `go test`
// and for any non-loopback policy host, so it can never relax production
// egress.
func WithLoopbackForTests(rootCAs *x509.CertPool) Option {
	return func(c *Client) error {
		if !testing.Testing() {
			return fmt.Errorf("%w: loopback relaxation is available only under go test", ErrInvalidPolicy)
		}
		if !isLoopbackHost(c.policy.Host) {
			return fmt.Errorf("%w: loopback relaxation requires a loopback host", ErrInvalidPolicy)
		}
		if rootCAs == nil {
			return fmt.Errorf("%w: loopback relaxation requires a test root pool", ErrInvalidPolicy)
		}
		c.loopback = loopbackTestOnly{enabled: true, rootCAs: rootCAs}
		return nil
	}
}

// Client sends policy-checked requests to exactly one host.
type Client struct {
	policy   Policy
	resolver Resolver
	clock    sharedkernel.Clock
	loopback loopbackTestOnly
	inFlight chan struct{}
	http     *http.Client
}

// New builds a client for the policy. It fails closed on any invalid field.
func New(policy Policy, opts ...Option) (*Client, error) {
	normalized, err := policy.normalized()
	if err != nil {
		return nil, err
	}
	c := &Client{policy: normalized, resolver: net.DefaultResolver, clock: sharedkernel.SystemClock{}}
	for _, opt := range opts {
		if err := opt(c); err != nil {
			return nil, err
		}
	}
	if !c.loopback.enabled && isLoopbackHost(c.policy.Host) {
		return nil, fmt.Errorf("%w: loopback host %q is not a public source", ErrInvalidPolicy, c.policy.Host)
	}
	c.inFlight = make(chan struct{}, c.policy.MaxInFlight)
	tlsConfig := &tls.Config{MinVersion: c.policy.TLSMinVersion, ServerName: c.policy.Host}
	if c.loopback.enabled {
		tlsConfig.RootCAs = c.loopback.rootCAs
	}
	transport := &http.Transport{
		Proxy:                  nil,
		DialContext:            c.dial,
		TLSClientConfig:        tlsConfig,
		TLSHandshakeTimeout:    tlsHandshakeTimeout,
		ResponseHeaderTimeout:  c.policy.Timeout,
		MaxResponseHeaderBytes: maxResponseHeaderBytes,
		MaxConnsPerHost:        c.policy.MaxInFlight,
		MaxIdleConnsPerHost:    c.policy.MaxInFlight,
		IdleConnTimeout:        30 * time.Second,
		ForceAttemptHTTP2:      true,
	}
	c.http = &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errRedirectRefused
		},
		Jar: nil,
	}
	return c, nil
}

var errRedirectRefused = errors.New("redirect refused by egress policy")

// Policy returns the normalized policy in force.
func (c *Client) Policy() Policy { return c.policy }

// dial resolves the policy host and connects to the first public unicast
// address. The address is checked here, inside the connection path, so a
// DNS answer can never redirect a request to a private or metadata address.
func (c *Client) dial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, &Error{Class: ClassPolicy, Op: "dial", cause: errors.New("malformed dial address")}
	}
	if host != c.policy.Host || port != c.policy.Port {
		return nil, &Error{Class: ClassPolicy, Op: "dial", cause: errors.New("dial target differs from the policy host")}
	}
	addrs, err := c.resolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, &Error{Class: ClassDNSBlocked, Op: "resolve", cause: errors.New("resolution failed")}
	}
	var candidates []net.IP
	for _, addr := range addrs {
		if IsPublicUnicast(addr.IP) || (c.loopback.enabled && addr.IP.IsLoopback()) {
			candidates = append(candidates, addr.IP)
		}
	}
	if len(candidates) == 0 {
		return nil, &Error{Class: ClassDNSBlocked, Op: "resolve", cause: errors.New("no public unicast address")}
	}
	dialer := &net.Dialer{Timeout: c.policy.Timeout}
	var lastErr error
	for _, ip := range candidates {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, &Error{Class: ClassNetwork, Op: "dial", cause: safeNetError(lastErr)}
}

// Do sends one request under the policy. The returned Result is complete and
// bounded; any failure is a classified *Error.
func (c *Client) Do(ctx context.Context, request Request) (Result, error) {
	target, err := c.buildURL(request)
	if err != nil {
		return Result{}, err
	}
	select {
	case c.inFlight <- struct{}{}:
		defer func() { <-c.inFlight }()
	case <-ctx.Done():
		return Result{}, &Error{Class: ClassTimeout, Op: "admit", cause: ctx.Err()}
	}
	ctx, cancel := context.WithTimeout(ctx, c.policy.Timeout)
	defer cancel()

	started := c.clock.Now()
	httpRequest, err := http.NewRequestWithContext(ctx, request.Method, target.String(), nil)
	if err != nil {
		return Result{}, &Error{Class: ClassPolicy, Op: "build", cause: errors.New("request construction failed")}
	}
	httpRequest.Header.Set("User-Agent", c.policy.UserAgent)
	httpRequest.Header.Set("Accept", strings.Join(c.policy.AcceptMediaTypes, ", "))

	response, err := c.http.Do(httpRequest)
	if err != nil {
		return Result{}, classifyTransportError(ctx, err)
	}
	defer response.Body.Close()

	retryAfter := c.retryAfter(response)
	if response.StatusCode < 200 || response.StatusCode > 299 {
		// Drain a bounded amount so the connection can be reused; the bytes
		// are never retained.
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64*1024))
		return Result{RetryAfter: retryAfter}, &Error{Class: classifyStatus(response.StatusCode), StatusCode: response.StatusCode, Op: "response"}
	}
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || !c.policy.acceptsMediaType(mediaType) {
		return Result{}, &Error{Class: ClassSchema, StatusCode: response.StatusCode, Op: "content-type"}
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, c.policy.MaxResponseBytes+1))
	if err != nil {
		return Result{}, classifyTransportError(ctx, err)
	}
	if int64(len(body)) > c.policy.MaxResponseBytes {
		return Result{}, &Error{Class: ClassOversize, StatusCode: response.StatusCode, Op: "body"}
	}
	return Result{
		StatusCode: response.StatusCode,
		MediaType:  mediaType,
		Body:       body,
		RetryAfter: retryAfter,
		Duration:   c.clock.Now().Sub(started),
	}, nil
}

func (c *Client) buildURL(request Request) (*url.URL, error) {
	if !c.policy.allowsMethod(request.Method) {
		return nil, &Error{Class: ClassPolicy, Op: "method", cause: errors.New("method not allowed by policy")}
	}
	p := request.Path
	if p == "" || !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.ContainsAny(p, "\\\r\n?#") {
		return nil, &Error{Class: ClassPolicy, Op: "path", cause: errors.New("path must be absolute and free of delimiters")}
	}
	for _, segment := range strings.Split(p[1:], "/") {
		if segment == "." || segment == ".." || segment == "" && p != "/" {
			return nil, &Error{Class: ClassPolicy, Op: "path", cause: errors.New("path segment is not normalized")}
		}
		if decoded, err := url.PathUnescape(segment); err != nil || strings.ContainsAny(decoded, "/\\?#") {
			return nil, &Error{Class: ClassPolicy, Op: "path", cause: errors.New("path segment encodes a delimiter")}
		}
	}
	full := c.policy.PathPrefix
	if p != "/" {
		full += p
	}
	target := &url.URL{Scheme: "https", Host: net.JoinHostPort(c.policy.Host, c.policy.Port), RawPath: full, Path: mustUnescape(full)}
	if c.policy.Port == DefaultPort {
		target.Host = c.policy.Host
	}
	if len(request.Query) > 0 {
		target.RawQuery = request.Query.Encode()
	}
	if len(target.RequestURI()) > c.policy.MaxRequestPathBytes {
		return nil, &Error{Class: ClassPolicy, Op: "path", cause: errors.New("request path exceeds the policy limit")}
	}
	return target, nil
}

func mustUnescape(p string) string {
	decoded, err := url.PathUnescape(p)
	if err != nil {
		return p
	}
	return decoded
}

func (c *Client) retryAfter(response *http.Response) time.Duration {
	if response.StatusCode != http.StatusTooManyRequests && response.StatusCode != http.StatusServiceUnavailable {
		return 0
	}
	value := strings.TrimSpace(response.Header.Get("Retry-After"))
	if value == "" {
		return 0
	}
	var wait time.Duration
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		if seconds < 0 {
			return 0
		}
		wait = time.Duration(seconds) * time.Second
	} else if at, err := http.ParseTime(value); err == nil {
		wait = at.Sub(c.clock.Now())
	} else {
		return 0
	}
	if wait < 0 {
		return 0
	}
	if wait > c.policy.MaxRetryAfter {
		wait = c.policy.MaxRetryAfter
	}
	return wait
}

func classifyStatus(status int) Class {
	switch {
	case status == http.StatusUnauthorized:
		return ClassUnauthorized
	case status == http.StatusForbidden:
		return ClassBlocked
	case status == http.StatusTooManyRequests:
		return ClassRateLimited
	case status >= 500:
		return ClassUpstreamError
	default:
		return ClassUnexpectedStatus
	}
}

func classifyTransportError(ctx context.Context, err error) error {
	var classified *Error
	if errors.As(err, &classified) {
		return classified
	}
	switch {
	case errors.Is(err, errRedirectRefused):
		return &Error{Class: ClassPolicy, Op: "redirect", cause: errRedirectRefused}
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled), ctx.Err() != nil:
		return &Error{Class: ClassTimeout, Op: "transport", cause: timeoutCause(ctx, err)}
	}
	var certErr *tls.CertificateVerificationError
	var hostErr x509.HostnameError
	var unknownAuthority x509.UnknownAuthorityError
	var recordErr tls.RecordHeaderError
	var alertErr tls.AlertError
	if errors.As(err, &certErr) || errors.As(err, &hostErr) || errors.As(err, &unknownAuthority) || errors.As(err, &recordErr) || errors.As(err, &alertErr) {
		return &Error{Class: ClassTLSError, Op: "tls"}
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		// Every transport timer here (dial, TLS handshake, response header) is
		// the policy timeout, the same bound as the request's context deadline.
		// When one of them fires a moment before the context does, the call
		// still ended because the policy deadline elapsed, so the cause says
		// so rather than depending on which timer won the race.
		return &Error{Class: ClassTimeout, Op: "transport", cause: errors.Join(context.DeadlineExceeded, safeNetError(err))}
	}
	if strings.Contains(strings.ToLower(err.Error()), "tls") {
		return &Error{Class: ClassTLSError, Op: "tls"}
	}
	return &Error{Class: ClassNetwork, Op: "transport", cause: safeNetError(err)}
}

// timeoutCause is the context error a transport timeout reports.
//
// The context's own error wins once it has one. Until then the transport's
// error says which it was: net/http's response-header timer and the net
// package's deadlines match context.DeadlineExceeded although the request's
// context is still live, because they fire on the same policy timeout a moment
// before it does.
func timeoutCause(ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	return context.DeadlineExceeded
}

// safeNetError keeps only the operation of a net.OpError so that no address
// or body fragment reaches an error string or log.
func safeNetError(err error) error {
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		return errors.New(opErr.Op + " failed")
	}
	if err == nil {
		return nil
	}
	return errors.New("transport failed")
}
