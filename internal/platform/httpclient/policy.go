package httpclient

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
)

// Defaults applied by Policy.normalized when a field is zero.
const (
	DefaultPort                = "443"
	DefaultMaxResponseBytes    = 10 * 1024 * 1024
	DefaultMaxRequestPathBytes = 16 * 1024
	DefaultTimeout             = 10 * time.Second
	DefaultMaxInFlight         = 4
	DefaultMaxRetryAfter       = time.Hour
	maxResponseHeaderBytes     = 64 * 1024
	tlsHandshakeTimeout        = 5 * time.Second
)

// ErrInvalidPolicy is returned by New for a policy that would not fail closed.
var ErrInvalidPolicy = errors.New("httpclient: invalid egress policy")

// Policy is the complete outbound policy for one external source. Every
// field is explicit; a zero Policy is invalid.
type Policy struct {
	// Host is the exact lowercase hostname (no scheme, port or path). It is
	// the only host the client will ever connect to and the TLS server name.
	Host string
	// Port is the TCP port; "443" when empty.
	Port string
	// PathPrefix is the leading path every request must stay under, for
	// example "/sarjet/api". It must start with "/" and not end with "/".
	PathPrefix string
	// Methods lists the allowed HTTP methods (GET and HEAD are the only
	// candidates for a read-only source); GET only when empty.
	Methods []string
	// AcceptMediaTypes lists the response media types accepted, for example
	// "application/json". Parameters such as charset are ignored when
	// matching. A response with another media type is classified as schema.
	AcceptMediaTypes []string
	// UserAgent is the honest, identifiable client string (P-31). Required.
	UserAgent string
	// MaxResponseBytes bounds the decompressed body; a larger body is
	// classified as oversize and discarded.
	MaxResponseBytes int64
	// MaxRequestPathBytes bounds the encoded request path and query.
	MaxRequestPathBytes int
	// Timeout is the total budget for one request including the body read.
	Timeout time.Duration
	// MaxInFlight caps concurrent requests to this host.
	MaxInFlight int
	// MaxRetryAfter caps the Retry-After value reported on a 429 or 503.
	MaxRetryAfter time.Duration
	// TLSMinVersion is the TLS floor; TLS 1.2 when zero. It can only be
	// raised, never lowered below TLS 1.2.
	TLSMinVersion uint16
}

func (p Policy) normalized() (Policy, error) {
	out := p
	out.Host = strings.ToLower(strings.TrimSpace(out.Host))
	if out.Host == "" || strings.ContainsAny(out.Host, "/:?# \\@") {
		return Policy{}, fmt.Errorf("%w: host must be a bare hostname", ErrInvalidPolicy)
	}
	if out.Port == "" {
		out.Port = DefaultPort
	}
	for i := 0; i < len(out.Port); i++ {
		if out.Port[i] < '0' || out.Port[i] > '9' {
			return Policy{}, fmt.Errorf("%w: port must be numeric", ErrInvalidPolicy)
		}
	}
	if out.PathPrefix == "" || !strings.HasPrefix(out.PathPrefix, "/") || (len(out.PathPrefix) > 1 && strings.HasSuffix(out.PathPrefix, "/")) || strings.Contains(out.PathPrefix, "..") {
		return Policy{}, fmt.Errorf("%w: path prefix must be absolute, normalized and without a trailing slash", ErrInvalidPolicy)
	}
	if len(out.Methods) == 0 {
		out.Methods = []string{"GET"}
	}
	for _, method := range out.Methods {
		if method != "GET" && method != "HEAD" {
			return Policy{}, fmt.Errorf("%w: method %q is not allowed by the egress policy", ErrInvalidPolicy, method)
		}
	}
	if len(out.AcceptMediaTypes) == 0 {
		return Policy{}, fmt.Errorf("%w: at least one accepted media type is required", ErrInvalidPolicy)
	}
	for i, mediaType := range out.AcceptMediaTypes {
		mediaType = strings.ToLower(strings.TrimSpace(mediaType))
		if mediaType == "" || !strings.Contains(mediaType, "/") || strings.Contains(mediaType, ";") {
			return Policy{}, fmt.Errorf("%w: media type %q is malformed", ErrInvalidPolicy, mediaType)
		}
		out.AcceptMediaTypes[i] = mediaType
	}
	if strings.TrimSpace(out.UserAgent) == "" || strings.ContainsAny(out.UserAgent, "\r\n") {
		return Policy{}, fmt.Errorf("%w: an honest User-Agent is required", ErrInvalidPolicy)
	}
	if out.MaxResponseBytes == 0 {
		out.MaxResponseBytes = DefaultMaxResponseBytes
	}
	if out.MaxResponseBytes < 0 {
		return Policy{}, fmt.Errorf("%w: max response bytes must be positive", ErrInvalidPolicy)
	}
	if out.MaxRequestPathBytes == 0 {
		out.MaxRequestPathBytes = DefaultMaxRequestPathBytes
	}
	if out.MaxRequestPathBytes < 0 {
		return Policy{}, fmt.Errorf("%w: max request path bytes must be positive", ErrInvalidPolicy)
	}
	if out.Timeout == 0 {
		out.Timeout = DefaultTimeout
	}
	if out.Timeout < 0 || out.Timeout > time.Minute {
		return Policy{}, fmt.Errorf("%w: timeout must be within (0, 60s]", ErrInvalidPolicy)
	}
	if out.MaxInFlight == 0 {
		out.MaxInFlight = DefaultMaxInFlight
	}
	if out.MaxInFlight < 0 || out.MaxInFlight > 64 {
		return Policy{}, fmt.Errorf("%w: max in-flight must be within [1, 64]", ErrInvalidPolicy)
	}
	if out.MaxRetryAfter == 0 {
		out.MaxRetryAfter = DefaultMaxRetryAfter
	}
	if out.MaxRetryAfter < 0 {
		return Policy{}, fmt.Errorf("%w: max retry-after must be positive", ErrInvalidPolicy)
	}
	if out.TLSMinVersion == 0 {
		out.TLSMinVersion = tls.VersionTLS12
	}
	if out.TLSMinVersion < tls.VersionTLS12 {
		return Policy{}, fmt.Errorf("%w: TLS floor below 1.2 is not allowed", ErrInvalidPolicy)
	}
	return out, nil
}

func (p Policy) allowsMethod(method string) bool {
	for _, allowed := range p.Methods {
		if allowed == method {
			return true
		}
	}
	return false
}

func (p Policy) acceptsMediaType(mediaType string) bool {
	for _, allowed := range p.AcceptMediaTypes {
		if allowed == mediaType {
			return true
		}
	}
	return false
}

// Resolver resolves a hostname to IP addresses. The default uses the system
// resolver; tests inject a deterministic one.
type Resolver interface {
	LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error)
}

// loopbackTestOnly relaxes the public-address rule for a loopback host so
// that an httptest TLS server can stand in for the upstream. It is accepted
// only inside `go test` (testing.Testing) and only for a loopback Host.
type loopbackTestOnly struct {
	enabled bool
	rootCAs *x509.CertPool
}

// IsPublicUnicast reports whether an address is a globally routable unicast
// address. Loopback, unspecified, link-local, private (RFC 1918 and
// fc00::/7), carrier-grade NAT, multicast, broadcast, reserved and
// documentation ranges are rejected; an IPv4-mapped IPv6 address is judged
// by its IPv4 form.
func IsPublicUnicast(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	switch {
	case ip.IsUnspecified(), ip.IsLoopback(), ip.IsPrivate(), ip.IsMulticast(),
		ip.IsLinkLocalUnicast(), ip.IsLinkLocalMulticast(), ip.IsInterfaceLocalMulticast():
		return false
	}
	if len(ip) == net.IPv4len {
		a, b, c := ip[0], ip[1], ip[2]
		switch {
		case a == 0: // "this" network
			return false
		case a == 100 && b >= 64 && b <= 127: // carrier-grade NAT
			return false
		case a == 192 && b == 0 && c == 0: // IETF protocol assignments
			return false
		case a == 192 && b == 0 && c == 2: // TEST-NET-1
			return false
		case a == 192 && b == 88 && c == 99: // 6to4 relay anycast
			return false
		case a == 198 && (b == 18 || b == 19): // benchmarking
			return false
		case a == 198 && b == 51 && c == 100: // TEST-NET-2
			return false
		case a == 203 && b == 0 && c == 113: // TEST-NET-3
			return false
		case a >= 240: // reserved and broadcast
			return false
		}
		return true
	}
	if len(ip) == net.IPv6len {
		if ip[0] == 0x20 && ip[1] == 0x01 && ip[2] == 0x0d && ip[3] == 0xb8 { // 2001:db8::/32
			return false
		}
		if ip[0] == 0x20 && ip[1] == 0x02 { // 6to4: judge by embedded IPv4
			return IsPublicUnicast(net.IPv4(ip[2], ip[3], ip[4], ip[5]))
		}
		return true
	}
	return false
}

func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}
