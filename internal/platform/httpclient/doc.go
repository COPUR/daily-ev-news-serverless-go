// Package httpclient is the governed HTTP egress client for external
// sources and provider APIs (security document section 7 "Source and EPDK
// adapters", P-22, NET-08, NFR-CMP-007).
//
// A Client is built from one Policy that names the exact HTTPS host, port,
// path prefix and methods it may reach. Every request is checked against
// that policy before it is sent; DNS answers are filtered to public unicast
// addresses inside the dialer so that a poisoned or private answer cannot
// turn a request into SSRF; redirects are never followed; TLS 1.2 is the
// floor with normal certificate validation; connect, header and total
// timeouts and the maximum response size are bounded; in-flight requests are
// capped below the upstream's policy.
//
// Outcomes are classified, never bypassed: 401, 403, 429, 5xx, TLS, DNS,
// timeout, oversize, content-type and policy failures are distinct classes
// (RB-07). No response body, header, cookie or challenge material of a
// failed request is retained or returned, and no error string carries one.
//
// The package is technical only. It imports the standard library and the
// shared kernel; it knows nothing about a bounded context, a tenant or a
// source catalogue.
package httpclient
