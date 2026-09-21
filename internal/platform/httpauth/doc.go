// Package httpauth is the HTTP transport's side of tenant admission: how a
// verified principal reaches a handler, and how a handler turns that principal
// plus Tenant Management's decision into the one immutable TenantContext a use
// case accepts (P-06, P-07, P-13; ADR-0012 clauses on admission).
//
// It exists because the first context's inbound adapter carried these three
// things privately — the two ports, and the request-context key under which a
// verifier attaches the principal — and a second context cannot reuse a key
// another package keeps unexported. One process serving two contexts behind one
// verifier could never work: the principal attached by the verifier would be
// invisible to every handler but the first. So the ports and the key live here,
// once, and every context's adapter reads the same principal the same way.
//
// The package decides nothing. It reads what a verifier established, asks the
// admission port, and builds the context the shared kernel defines; every
// failure collapses to the same refusal, so a caller learns that it was refused
// and never why. It imports the standard library and the shared kernel; it
// knows nothing about a bounded context, a route or a use case.
package httpauth
