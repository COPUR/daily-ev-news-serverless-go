// Package sharedkernel holds the primitives every bounded context shares:
// the opaque TenantId, the sealed DataScope (TenantScope or PlatformScope),
// principal and tenant contexts derived only from verified identity and a
// Tenant Management admission decision, exact Money in integer micro units
// plus an ISO 4217 Currency, and the injected Clock.
//
// The package imports only the standard library. It carries no
// serialization tags, no AWS, Lambda or HTTP types, and no default or
// sentinel scope: a zero value never grants authority. Names follow the
// package vocabulary of the architecture documents (TenantId, CellId) so
// that reviewers, analyzers and documents use one spelling (ADR-0021).
package sharedkernel
