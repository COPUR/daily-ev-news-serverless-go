// Package outbound holds the CPO intelligence context's outbound adapters. Its
// one adapter today is the anti-corruption adapter for the EPDK charging-station
// API (solution architecture section 6.5, security document section 7,
// NET-08, RB-07, SEC-EPDK-001). It is authorized, read-only integration:
// exact HTTPS host and path prefix, GET only, honest User-Agent, no
// redirects, public-unicast resolution, bounded sizes and times, and a
// 401/403/429 recorded as a classified outcome, never bypassed.
//
// The upstream contract (endpoints, DTO shapes, socket types and statuses)
// is the one the current platform already validates in
// nodejs/src/services/epdkStations/contracts.ts; the sanitized fixtures
// under testdata/ are synthetic samples in that shape (ART-06). Mapping is
// exact: coordinates become integer micro-degrees, power becomes integer
// watts, prices become sharedkernel.Money in TRY micro units with at most
// six fractional digits, and every observation carries a Provenance whose
// hash is the SHA-256 of the raw response bytes.
//
// The adapter returns validated StationSnapshotInput values; the revision a
// new observation receives is decided by the platform writer that owns the
// reference family, not by the source.
package outbound
