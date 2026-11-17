// Package sharedkernel holds the vocabulary every bounded context shares:
// tenant identity, data scope, the verified tenant context, and the
// deterministic clock and identifier sources the domain depends on.
//
// Read this file before writing scope-carrying code.
//
// # Scope is explicit everywhere (P-06)
//
// A [DataScope] is exactly one of a tenant scope or the platform scope. There
// is no third state and no usable zero value: the zero DataScope fails
// [DataScope.Validate] with [ErrScopeMissing], so a port method that is called
// without a scope fails closed instead of quietly reading everything. There is
// deliberately no "global", "public", "default" or fabricated platform tenant —
// [ParseTenantId] rejects all of them as values, and tools/archcheck rejects
// them as literals outside tests.
//
// # Tenant identity comes only from verified admission (P-07)
//
// A [TenantContext] is constructed only by [NewTenantContext], from a verified
// [Principal] together with Tenant Management's [AdmissionDecision], or by
// [NewSystemTenantContext] or [NewSystemTenantContextWithFamily] for an allowlisted service. Nothing downstream
// reconstructs one. A tenant value arriving in a path, header, body, object key
// or model output is at most a consistency assertion, checked with
// [TenantContext.AssertTenant]; it is never a source of authority.
//
// # Why scope is a parameter and not ambient state
//
// Any instance may serve any request and no instance remembers which tenant it
// is serving, so isolation is re-derived per request rather than held in
// process state. Scope therefore travels as an explicit argument on every
// tenant-owned command, query, repository method, object reference, cache key
// and model task. It is never a struct field a caller can forget to set, and
// never a context.Context value — both of those inherit nothing when work runs
// outside the request that created it (a retry, a worker, a reconciler, a
// batch), which is exactly when a missing scope becomes a cross-tenant read.
package sharedkernel
