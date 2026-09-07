// Package application holds the CPO intelligence use cases of the read-only
// EPDK/query pilot (WP-3.2): the driven ports a query needs
// (PlatformStationReader for platform reference facts, TenantWatchReader for
// a tenant's overlay) and the StationQueries service that merges an
// immutable platform snapshot with exactly one tenant's watches into a
// StationView.
//
// Scope is explicit on every call. A tenant query takes a
// sharedkernel.TenantContext and reads the platform fact through an explicit
// sharedkernel.PlatformScope; a platform-administration query takes the
// PlatformScope alone and never receives an overlay. Platform snapshot and
// tenant overlay are read by different ports and are never joined in one
// repository call, so no adapter can be handed a tenant identity together
// with platform authority (solution architecture section 6.5, P-06, P-07).
//
// StationView and its parts are the UI serializer's DTOs: explicit mapping
// from domain values, JSON tags, integer money and micro-degree
// coordinates, and golden fixtures for Tenant A, Tenant B and Platform
// under testdata/golden (regenerate with
// `go test ./internal/cpointelligence/application/ -run Golden -update`).
// The package imports its domain, the shared kernel and the standard
// library only; no transport type appears here.
package application
