# ADR-0037: CPO intelligence context design: immutable platform snapshots, a tenant watch overlay joined per request, and a read-only EPDK anti-corruption adapter

Status: Proposed

Date: 2026-10-10

## Context

`internal/cpointelligence` is the only coded bounded context with no decision
record of its own (package review log N-62).
[ADR-0021](ADR-0021-go-module-identity-and-pre-g0-implementation-start.md)
admitted "the cloud-free part of the CPO intelligence read pilot" under the
owner's pre-G0 implementation exception.
[ADR-0032](ADR-0032-cpo-intelligence-extraction.md) plans the context's
extraction to a separate product. Neither one records why the context was
built the way it was. ADR-0032 says it plainly: "Whatever is not written
here is not written anywhere."

This record writes it down retrospectively. It records the design **as
coded** on `main` at `6e2e3ce`. Each claim names the file that a reviewer can
check it against. It changes no code and decides nothing new about scope,
placement or extraction. Everything it describes is `Proposed` code under
the ADR-0021 exception. No deployable wires it: `cmd/` holds
`content-editorial-api` and `pipeline-worker` only. The only callers outside
the package are a test (`test/tenantisolation/cpo_station_view_test.go`) and
the developer-harness console (`test/localconsole/stage_cpo.go`, ADR-0033).
Node.js/MongoDB stays the sole authority for every CPO binding.

The number is 0037, not 0036. ADR-0036 is held by an unmerged branch, and
taking 0036 here would have two branches claiming one identifier, which is
roadmap risk R-25 and has already happened once (review log N-62a).

The context sits inside these decisions:

- P-06, P-07 and P-08 on scope and isolation.
- P-12 (anti-corruption adapters and integer money), P-14 (golden
  serializers) and P-22 and P-31 (outbound trust and compliance-first
  acquisition).
- SEC-EPDK-001, NET-08, RB-07 and ART-06.
- The roadmap's M3 work packages WP-3.1 (EPDK ACL adapter) and WP-3.2 (CPO
  read model and serializer). WP-3.3 (query API) and WP-3.4 are not started.

## Decision

1. **Purpose and subdomain role.** CPO intelligence is a core context. It
   answers one question: what the market observation says. Platform reference
   facts about operators, stations and tariffs are observed from an
   authorized external source, EPDK first, and each tenant watches them
   privately. The context owns those observations and the tenant's overlay on
   them. It owns no article, no publication and no tenant membership.

2. **Platform facts are immutable, revisioned snapshots in platform scope.**
   - The three platform aggregates are `StationSnapshot`
     (`domain/station.go`), `TariffSnapshot` (`domain/tariff.go`) and
     `OperatorProfile` (`domain/operator.go`). Each one's `Scope()` returns
     `sharedkernel.PlatformScope()` unconditionally. None carries a
     `TenantId` (`domain/doc.go`).
   - Every snapshot carries a `Provenance` (`domain/provenance.go`): source,
     opaque source revision, UTC observation time, and the SHA-256 of the
     exact bytes it was decoded from.
   - A correction never mutates a snapshot. `Correct` keeps the identity and
     requires exactly revision n+1, a different content hash and an
     observation time that is not earlier. An identical hash is
     `cpo.revision.conflict`, not a new revision.
   - `StationSnapshotAccepted` and `TariffSnapshotAccepted` name the
     catalogue events EVT-CPO-005 and EVT-CPO-001 as domain values. No
     outbox publishes them yet.
   - `TariffSnapshot.Compare` computes an exact integer `TariffDelta`
     between two revisions of one operator's tariff.

3. **Value objects keep floating point out of every invariant.**
   - Coordinates are integer micro-degrees and power is integer watts.
   - Money is `sharedkernel.Money`: integer micro units plus currency.
   - Identifiers are source-qualified (`<source>:<key>`, `domain/ids.go`), so
     one station observed through two sources cannot collide.
   - Socket type and socket status are closed sets.
   - `ExternalLink` accepts only absolute `http(s)` URLs without
     credentials.
   - Domain bounds reject an out-of-range source value and never truncate it
     (`domain/station.go`).
   - Domain types carry no serialization tags.

4. **The tenant part is an overlay, read separately and joined in memory.**
   - `WatchRef` (`domain/watch.go`) is the read side of a tenant's
     `CpoWatch`: identity, version, a station or operator target, and an
     active flag. It does not carry the tenant identity, because the
     `TenantContext` that loaded it does.
   - The application declares two driven ports in `application/ports.go`.
     `PlatformStationReader` takes an explicit `DataScope`.
     `TenantWatchReader` takes a `TenantContext` and derives its partition
     from it alone.
   - No port receives a tenant identity together with platform authority.
   - `StationQueries` (`application/queries.go`) reads the platform fact
     under `PlatformScope()` and the overlay under the tenant context. It
     joins them per request, and an inactive watch never reaches the view.
   - The `CpoWatch` write model, `TariffComparison` and the tenant mutation
     API are M7 material (BOM FN-API-06, DATA-06) and are not coded.

5. **Scope handling fails closed.**
   - A tenant query requires a non-zero `TenantContext` with a valid scope and
     the `cpo:read` grant (`GrantCpoRead`). Otherwise it is
     `cpo.query.scope_required` or `cpo.query.forbidden`.
   - The kernel has one `DataScope` type for both scope kinds. A platform
     query therefore checks `IsPlatform()` explicitly (`platformScopeFor`),
     so a tenant scope cannot satisfy a parameter that names the platform.
   - A platform view's overlay is `nil`. A tenant view's scope label is the
     scope *kind* only (`application/view.go`, `scopeLabel`) and never
     repeats the tenant identity in the body.
   - Every list is a single bounded page of 1 to 50 (`MaxPageSize`).
     Continuation tokens are WP-3.3.

6. **Inbound adapter: two route families, one of them harness-only.** The
   handler is `adapters/inbound/handler.go`, documented in the [operator
   surface](../aws-serverless/operator-surfaces/cpointelligence.md).
   - **Tenant family**, `GET /v1/tenants/{tenantId}/cpo/stations[/{stationId}]`.
     The tenant context comes from `httpauth.TenantContextFor`. The path
     tenant is a consistency assertion that can only reject (P-07).
   - **Platform family**, `GET /v1/platform/cpo/stations[...]`. It answers
     only when a harness wires a `PlatformContextSource` that yields a system
     context under the platform scope. Unwired, which is every deployable's
     default, it refuses with `not_admitted`.
   - The query contract is closed: unknown, repeated or malformed parameters
     and any body are refused.
   - Refusals come from a closed set of six codes (`problem.go`). They never
     echo the cause, the input or a tenant.

7. **Outbound adapter: authorized, read-only EPDK integration.**
   `adapters/outbound/client.go` is the anti-corruption adapter over
   `internal/platform/httpclient`, and its policy follows SEC-EPDK-001, P-22
   and P-31:
   - The host is `sarjtr.epdk.gov.tr`, the path prefix is `/sarjet/api`, the
     method is GET only and the media type is `application/json` only. TLS
     1.2 is the minimum.
   - Redirects are never followed. DNS answers must be public unicast. The
     response is at most 10 MB, with a 10-second timeout and at most 4
     requests in flight.
   - The honest `User-Agent` names this platform and imitates no other
     client. There is no APK identity, no certificate material and no
     bypass path.
   - Exactly two reads are coded: `ListStations` (`GET /stations`) and
     `Station` (`GET /stations/id/{id}/{as-of}`).
   - A 401, 403 or 429 is returned as a classified `Outcome` (`unauthorized`,
     `blocked`, `rate_limited`). The 429's bounded `Retry-After` is kept.
     The adapter itself never retries.
   - Decoding uses `json.Number`, so no amount passes through `float64`.
     Trailing data is refused. A station detail whose id differs from the
     one requested is refused.
   - A malformed upstream link is dropped rather than rendered.
   - The returned `StationSnapshotInput` is pinned at `FirstRevision`. The
     real revision belongs to the platform writer of the reference family
     (BOM FN-WRK-09, DATA-14), which is not coded.

8. **CPO execution shard and `TenantId` are never mapped.**
   `CpoOperatorId` is documented as distinct from `TenantId`,
   `PublisherConnectionId` and the legacy CPO execution shard
   (`domain/ids.go`). No code reads or carries a legacy CPO `tenantId`.
   `CpoExecutionShardId` exists only as a documentary rule (R-19, REC-14,
   [naming and guardrails](../NAMING_AND_GUARDRAILS.md)), as ADR-0032
   records. This record does not make it a type.

9. **Failure modes are typed and stay inside the context.**
   - Domain errors carry stable `cpo.*` codes (`domain/errors.go`).
   - Application errors are `scope_required`, `forbidden`, `not_found`,
     `invalid` and `read_failed`.
   - A port failure, a foreign or empty snapshot, or a page over the
     requested limit is `read_failed` (`application/queries.go`). The
     inbound adapter maps that to 503 `read_failed`, the one refusal that
     earns a retry.
   - Adapter failures are `transport` (with the httpclient class), `schema`,
     `mapping` or `request` (`adapters/outbound/client.go`). None carries
     response bytes.

### What this record does not decide

- **Extraction.** The phases, the status of `internal/platform/httpclient`
  and the owner's open questions belong to
  [ADR-0032](ADR-0032-cpo-intelligence-extraction.md).
- **The `mappingErr` detail path.** `mappingErr` renders the wrapped domain
  error's text as its detail. Whether that path is typed by stable code is
  N-67's CPO step, which lives in another pull request. It is not decided
  here.
- **The rest of the context.** The persistence adapters (DATA-06, DATA-14),
  the platform sync writer, event publication, the query API deployable,
  continuation tokens, the `CpoWatch` write model and tariff or operator
  reads in the application are all unbuilt. They stay with their work
  packages.
- **Whether NFR-CMP-007's `robots.txt` clause applies to an authorized API
  integration.** The client does not read `robots.txt`.

## Consequences

### Positive

- A future reader, or the destination product after extraction, can learn
  why the context has this shape from one record instead of from code
  comments.
- The isolation property is structural. Platform facts cannot carry a
  tenant, the overlay is read only under the tenant's own context, and the
  join happens in memory per request.
- Money, coordinates and power are exact from upstream bytes to the golden
  views.

### Negative and accepted risks

- **The host is pinned, through one test seam, and the port is not.** `New`
  refuses any `Config.Host` but `sarjtr.epdk.gov.tr`, which an empty value
  selects, as a `request` error on field `host`. The comparison is exact on
  the trimmed, lower-cased value, so a parent, sibling, subdomain, look-alike
  or loopback name is refused, and the httpclient loopback relaxation does
  not unpin the constructor (`TestNewRefusesAnyHostButTheOfficial`, with
  `TestNewAcceptsTheOfficialHost` as the positive case). At `6e2e3ce`
  `Config.Host` accepted any public hostname while the package comment said
  the adapter "connects to no other host" (review log N-69). This bullet
  describes the code after the N-69 change. Three things stay open:
  - The seam is `newUnpinned` (`adapters/outbound/client.go`), which a test
    in the package uses to reach a loopback server. It is unexported, so no
    composition root can call it, and `New` is its only caller in shipped
    code. Nothing but review stops a later exported constructor in that
    package from passing a host through it.
  - `Config.Port` is still caller-settable and defaults to 443. The
    allowlist in [the security document, section
    7](../aws-serverless/SECURITY_RELIABILITY_OPERATIONS.md) names the port
    beside the host, and the host pin does not cover it. No composition root
    builds the adapter today.
  - The pin is a Go constant, not configuration.
    [ADR-0009](ADR-0009-network-egress-and-external-source-compliance.md)
    clause 4 puts each EPDK destination in an exact, per-environment
    allowlist with a named owner and says WP-3.1 lands that configuration. It
    is not built, and no document names a second EPDK host. The earlier free
    `Config.Host` was never that allowlist, because it consulted none. Where
    the pin should read from once the allowlist exists is not decided here.
- **The design is broader than its use.** `OperatorProfile`,
  `TariffSnapshot`, `Correct`, `Compare` and the accepted-event values are
  exercised only by domain tests. Nothing in the application calls them.
- **The context-boundary rule is not machine-enforced.**
  `tools/config/architecture-boundaries.json` names no CPO rule (ADR-0032
  Phase 0). The `cpo:read` grant still sits in
  `internal/sharedkernel/tenanttest/paired.go` (ADR-0032 Phase 1).

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| One repository call returning the platform fact with the tenant's overlay | It hands one adapter a tenant identity together with platform authority, so a single defect crosses scopes (P-06, P-08) |
| Store station facts per tenant | Duplicates a platform reference fact per tenant, multiplies revisions, and makes "what EPDK said" depend on who asked |
| Mutable station rows updated in place | Loses provenance and the revision a watch or comparison pins; a correction must be the next revision |
| Floating-point prices and coordinates | A float in an invariant, hash or golden fixture is not reproducible; P-12 requires integer money |
| Retry or vary identity on 403/429 inside the adapter | That is a bypass under SEC-EPDK-001 and P-31; a classified outcome is recorded instead (RB-07) |
| Serve the platform route family to operators now | DIA names no platform station-read operation and no BOM row serves one; it stays harness-only |

### Affected requirement, NFR and principle IDs

SEC-EPDK-001, TEN-001..004; NFR-TEN-001, NFR-TEN-003, NFR-SEC-001,
NFR-SEC-005, NFR-SEC-008, NFR-CMP-007, NFR-OBS-001; BOM NET-08, RB-07, ART-06,
DATA-06, DATA-14, FN-API-06, FN-WRK-09; EVT-CPO-001, EVT-CPO-005; P-06, P-07,
P-08, P-12, P-14, P-22, P-25, P-31.

### Enforcement

- **Domain tests** cover identifiers, provenance, bounds, `Correct` and
  `Compare`: `internal/cpointelligence/domain/ids_test.go`, `station_test.go`,
  `tariff_test.go` and `operator_watch_test.go`.
- **Tenant A / Tenant B / Platform golden views** sit in
  `internal/cpointelligence/application/testdata/golden/`
  (`station_view_tenant_a.json`, `station_view_tenant_b.json`,
  `station_view_platform.json`, `station_list_tenant_a.json`).
  `internal/cpointelligence/application/queries_test.go` asserts them
  (`TestStationViewGoldenPairedScopes`, `TestStationListGolden`) and also
  covers the fail-closed paths (`TestStationQueriesFailClosed`,
  `TestTenantIsolationOverlayNeverCrossesScopes`).
- **Inbound isolation.**
  `internal/cpointelligence/adapters/inbound/tenant_isolation_test.go` covers
  a path tenant that cannot select another tenant, ignored tenant headers, an
  overlay that follows only the admitted tenant, identical refusals, and
  system and tenant contexts that never cross route families.
  `problem_test.go` and `log_test.go` cover the closed refusal set and a log
  free of caller text.
- **Cross-package isolation.** `test/tenantisolation/cpo_station_view_test.go`
  (`TestTenantIsolationCpoStationOverlayFollowsScopeOnly`,
  `TestTenantIsolationCpoQueriesFailClosedWithoutAdmission`) gives Tenant A and
  Tenant B identical watch identifiers on one station.
- **Egress.** `internal/cpointelligence/adapters/outbound/client_test.go`
  covers:
  - exact mapping from the ART-06-style synthetic fixtures in `testdata/`;
  - 401, 403 and 429 classification, redirect refusal, wrong media type,
    oversize and timeout (`TestStationClassifiesHostileResponses`);
  - a private DNS answer for the official host
    (`TestOfficialHostPolicyBlocksPrivateResolution`);
  - loopback outside the test relaxation (`TestNewRefusesUnsafeConfigurations`).
  The platform adapter carries no tenant, so it has no tenant fixtures.
- **Harness.** `test/localconsole/stage_cpo_test.go` covers a tenant overlay
  kept to the admitted tenant, a refused non-member, and a platform view that
  is harness-only.
- `make verify`.

### Ratified at

G0 reviews the record as a retrospective description. The architecture
owner, the domain architecture owner, the tenant platform owner and the
security owner, as the development plan's section 3.3 review rules assign
them for ADRs, aggregate boundaries, tenant scope and network egress, accept
or amend it. G3 (read pilot) is where the WP-3.1 and
WP-3.2 evidence it cites is accepted or refused. Authoring it is not
acceptance.

## Related backlog items

Package review log N-62 (this record), N-62a, N-67; ADR-0021, ADR-0032,
ADR-0033; WP-3.1, WP-3.2 (WP-3.3 and WP-3.4 not started); RAID R-19; roadmap
REC-14, R-25.
