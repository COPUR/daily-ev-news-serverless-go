// Package domain is the CPO intelligence bounded context's domain model
// (domain document section 3, aggregate rows "CPO intelligence"; solution
// architecture section 6.5).
//
// Platform-owned reference facts — OperatorProfile, StationSnapshot and
// TariffSnapshot — are immutable observations of an authorized external
// source (EPDK first). Every snapshot carries its Provenance (source, source
// revision, observation time, content hash); a correction never mutates a
// revision, it creates the next one. Their DataScope is always
// sharedkernel.PlatformScope; no tenant identity appears anywhere in them.
//
// Tenant-owned overlays (CpoWatch, TariffComparison) reference an exact
// immutable platform revision and live in TenantScope. This package holds
// the read-side WatchRef value that the query model merges onto platform
// facts; the CpoWatch write model arrives with the tenant CPO mutation API
// (M7), which the read-only pilot excludes (BOM "Read-only pilot" row).
//
// The package imports only the standard library and the shared kernel.
// Money is sharedkernel.Money (integer micro units plus currency),
// coordinates are integer micro-degrees and power is integer watts, so no
// floating point reaches an invariant, a hash or a golden fixture.
// Types carry no serialization tags; the EPDK adapter and the query
// serializer own their own DTOs and mapping functions.
package domain
