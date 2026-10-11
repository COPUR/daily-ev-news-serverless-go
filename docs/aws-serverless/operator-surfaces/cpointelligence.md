# CPO intelligence — operator surface

Status: Proposed

Last reviewed: 2026-09-24

Derived from `internal/cpointelligence` under the owner's
pre-G0 implementation exception (`docs/gates/G0.md`, `Implementation exception:
Granted`; `Status: Not held`). Nothing here is gate evidence, nothing is deployed,
and the Node.js/MongoDB platform remains the sole authority for every binding
(P-02, P-03). Recorded per ADR-0033 decision 3 (`docs/adr/ADR-0033-operator-surfaces-and-the-local-console.md`).
The context's inbound HTTP adapter exists at
`internal/cpointelligence/adapters/inbound` (`handler.go`, `problem.go`,
`response.go`, with `TestTenantIsolation*` fixtures through the routes); no
`cmd/` deployable composes it. The local console at `test/localconsole` admits
through Tenant Management's real use case over its in-memory store; a stage
for this context mounts the adapter's `Routes()` when it is added.

## 1. Purpose

State, from the code and only the code, what an operator can see and do in the
CPO intelligence read pilot: which routes its inbound adapter should expose,
which grant each needs, which refusals it can answer, who the actors are and
what the platform can prove about them, and which screens the local console
(`test/localconsole`, ADR-0033 decision 4) may draw. Everything absent from the
code is absent from the surface; what the target owes but the code lacks is
named as a gap, never drawn.

The context is a read-only pilot beside the pipeline (M3, WP-3.1/3.2;
`docs/aws-serverless/IMPLEMENTATION_ROADMAP.md`), planned for extraction
into a separate product by ADR-0032 (`Status: Proposed`). `test/pipeline` has no
reference to it.

## 2. Authoritative sources

Code (what a browser would receive):

- `internal/cpointelligence/domain/station.go` — `StationSnapshot`; `Correct`; `Scope` always platform; `SocketType`; `SocketStatus`; `StationSnapshotAccepted`.
- `internal/cpointelligence/domain/tariff.go` — `TariffSnapshot`; `Correct`; `Compare`; `ChangeKind`.
- `internal/cpointelligence/domain/operator.go` — `OperatorProfile`; `LicenseStatus`; `Scope`.
- `internal/cpointelligence/domain/watch.go` — `WatchRef` (read-side reference only); `Matches`.
- `internal/cpointelligence/domain/ids.go` — source-qualified `StationId` and `CpoOperatorId` (`<source>:<key>`), `WatchId`, `SnapshotRevision`, `FirstRevision = 1`.
- `internal/cpointelligence/domain/errors.go` — the domain register (nine codes).
- `internal/cpointelligence/application/ports.go` — `GrantCpoRead = "cpo:read"`; `MaxPageSize = 50`; application register; sentinels; `StationFilter`; `PlatformStationReader`; `TenantWatchReader`.
- `internal/cpointelligence/application/queries.go` — `admit`; `platformScopeFor`; `StationForTenant`; `StationForPlatform`; `ListForTenant`; `ListForPlatform`; `overlayFor`.
- `internal/cpointelligence/application/view.go` — view kinds; DTOs; `scopeLabel`.
- `internal/cpointelligence/application/testdata/golden/{station_view_tenant_a,station_view_tenant_b,station_view_platform,station_list_tenant_a}.json`.
- `internal/cpointelligence/application/queries_test.go` — `TestStationQueriesFailClosed`, `TestTenantIsolationOverlayNeverCrossesScopes`, `TestNewStationQueriesRequiresDependencies`, `TestApplicationErrorStrings`.
- `test/tenantisolation/cpo_station_view_test.go` — `TestTenantIsolationCpoStationOverlayFollowsScopeOnly`, `TestTenantIsolationCpoQueriesFailClosedWithoutAdmission`.
- `internal/cpointelligence/adapters/inbound/handler.go` — `Routes()`, the closed query contract (`listQueryKeys`, `single`, `noBody`, `noQuery`), the path-tenant assertion, and `PlatformContextSource`, the harness-only seam behind the platform family.
- `internal/cpointelligence/adapters/inbound/problem.go` — the six-code refusal set and `statusFor`.
- `internal/cpointelligence/adapters/inbound/response.go` — the wire types, re-declared from the view DTOs and pinned byte for byte by a test.
- `internal/cpointelligence/adapters/inbound/tenant_isolation_test.go` — the paired fixtures through the routes.
- `internal/platform/httpauth/tenant.go` — `Refusal`, `CodeUnauthenticated`, `CodeNotAdmitted`, `TenantContextFor` (ADR-0033 decision 1).
- `internal/platform/httpjson` — the response headers and the logged-cause rendering every adapter shares; `causeFor` in `problem.go` names this context's typed errors and the adapter's own fixed-text `adapterCause` refusals. The strict `limit` parameter stays here: it is refused rather than defaulted, which is a different contract from `httpjson.PageLimit`.
- `internal/sharedkernel/tenantcontext.go` — `NewTenantContext` (always `TenantScope`), `NewSystemTenantContext` (only `PlatformScope` constructor), `HasGrant`, `AssertTenant`.
- Precedent: `internal/content/adapters/inbound/{handler.go,problem.go,response.go}`; `internal/content/application/service.go` (`scopeFor`).
- Harness: `test/localconsole/{console.go,stages.go,admission.go,operator.go,stage_session.go,stage_review.go}`.

### 2.1 Divergences from the earlier design

This document was first derived at an earlier commit, before the adapter existed. Re-derived against this branch, the following changed:

- `internal/cpointelligence/adapters/inbound` now exists and settles three questions the earlier design left open: the adapter re-asserts the path tenant against the admitted context itself (`tenantContextFor`), mapping a mismatch to `403 not_admitted`; `response.go` re-declares the view DTOs as wire types, with a test pinning that the two coincide byte for byte; and an absent `limit` gets no adapter default, so it reaches the application as zero and is refused as `invalid_request`.
- The query contract is closed on the wire: a parameter outside `socketType`, `availableOnly`, `operator` and `limit`, a repeated single-valued parameter, any query on the station read, and any body on any route are refused as `invalid_request`, with a fixed cause in the log that never carries the value.
- The platform family is served behind `PlatformContextSource`, a seam only a harness implements. With no source wired, which is every deployable, both platform routes answer `401` for a missing principal and otherwise `403 not_admitted`; a source that yields anything but a system context under the platform scope is refused the same way.
- The console no longer refuses everything through a placeholder admission source. `test/localconsole/admission.go` seeds Tenant Management's in-memory store and answers admission through its real use case, one source per bounded context, and `cpointelligence` is among the contexts it seeds authority for. The CPO stage itself is not mounted yet, so the screens below remain a specification.

Documents (Proposed unless stated):

- `docs/aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` §3 (aggregates), §5 (CMD-CPO-001..004), §6 (operations and grants), §7 (EVT-CPO-001..005), §12 (dashboard built separately).
- `docs/current-platform/ROUTE_TO_OPERATION_DISPOSITION.md` §5.6 and the scope split at.
- `docs/api/contracts/paths/cpo.yaml` (`cpo.stations.list`, `cpo.stations.get` on FN-API-01); `docs/api/API_CATALOGUE.md` (§4.13, the same two rows; F-1 is the tenant path segment question for Media).
- `docs/aws-serverless/BILL_OF_MATERIALS.md` (M3 read-only pilot), 109 (FN-API-01 `query-api`), 114 (FN-API-06 `cpo-api`, 1 from M7).
- `docs/adr/ADR-0021`, `ADR-0022` (decision 3, route shape), `ADR-0029` (local credential class), `ADR-0032` (extraction phases), `ADR-0033` (this document's mandate).
- `docs/aws-serverless/REQUIREMENTS_TRACEABILITY.md` — TEN-002, DDD-003 , AI-005 , UX-001 , UX-002 ; `NON_FUNCTIONAL_REQUIREMENTS.md` NFR-AVL-011.
- `docs/aws-serverless/ARCHITECTURE_PRINCIPLES.md` — P-03 , P-07 , P-14 , P-21 , P-22 , P-23 .
- `docs/NAMING_AND_GUARDRAILS.md` — the canonical `/v1/...` prefix, the opaque `TenantId` grammar, the `CpoExecutionShardId` rule.

## 3. Actors

| Actor | What the platform can prove | Citation | What they reach |
| --- | --- | --- | --- |
| Tenant member with `cpo:read` | An `AdmissionDecision.TenantGrants` set carrying `cpo:read`; `admit` checks `HasGrant(GrantCpoRead)` | `application/queries.go`; `ports.go`; `sharedkernel/tenantcontext.go` | Both tenant read routes; their own active watches as a read-only overlay. No command exists |
| Tenant member without `cpo:read` | Admitted, but `admit` returns `ErrForbidden` (`cpo.query.forbidden`) | `test/tenantisolation/cpo_station_view_test.go` (`WithGrants(t, "news:read")`) | Nothing: flat `403 not_admitted`. Whether the console shows the stage at all comes from the session's membership projection (DIA §6 `session.memberships.list`), never from the 403 |
| Tenant watch owner (`cpo:watches:write`) | **Nothing in code.** Declared only by DIA §6 on FN-API-06 `cpo-api` "1 from M7" (BOM). `CpoWatch` (DIA §3 row 110) is absent; `WatchRef` is the read-side reference only (`domain/watch.go`); CMD-CPO-003/004 exist only in DIA §5 | — | Nothing. A Proposed M7 actor; not drawn |
| Platform operator (`platform:cpo:admin`) | **Nothing in code.** Named only for `cpo.sync` (DIA §6 row 478; disposition). No use case, no port, no CMD-CPO-001 consumer. `NewTenantContext` never yields `PlatformScope` (`tenantcontext.go`) | — | Nothing through an operator route; refused on tenant routes (`HasGrant` false) |
| System service (`outbox-relay`, `scheduler`, `reconciler`, `retention-sweeper`) | `NewSystemTenantContext(service, scope)`; carries no grants. **Narrower than Content**: `admit` grants no system exemption (compare `content/application/service.go`) | `sharedkernel/tenantcontext.go`; `queries.go` | The only principal that can call `ListForPlatform` / `StationForPlatform` (with `PlatformScope`). Refused (`403`) on both tenant routes |
| Reader / public map consumer | Not modelled. Current EPDK facade rows are `Effect: X` live reads; `baseline` scope "does not survive" — every read gets a named grant | `ROUTE_TO_OPERATION_DISPOSITION.md` | Nothing. No screen |

Rows three and four are WP-0.3 / M7 material: they are written as Proposed and never drawn as if they existed (G0 evidence row 5 is still `No`).

## 4. The state machine is the interface

**There is no transition table in this context.** `grep -rn transitions internal/cpointelligence` returns nothing; no aggregate has a named lifecycle state. The only progression is the revision number, and it is reproduced here from the two `Correct` methods because a screen must know that a station it shows can be superseded but never edited.

From `internal/cpointelligence/domain/station.go` (`StationSnapshot.Correct(next)`) and, identically shaped, `tariff.go` (`TariffSnapshot.Correct(next)`):

| From | To | Guard (every one must hold) | Refusal code (domain register) |
| --- | --- | --- | --- |
| revision *n* (constructed, non-zero) | revision *n+1* | receiver is not zero | `cpo.revision.conflict` |
| | | `next.Id == s.id` (tariff: same `Operator`) | `cpo.revision.conflict` |
| | | `next.Revision == n+1` exactly | `cpo.revision.conflict` |
| | | `next.Provenance` non-zero | `cpo.station.invalid` / `cpo.tariff.invalid` |
| | | `next.Provenance.Hash != current hash` (an identical observation is not a new revision — `provenance.go`) | `cpo.revision.conflict` |
| | | `next.ObservedAt` not before the current | `cpo.revision.conflict` |
| | | then `NewStationSnapshot(next)` / `NewTariffSnapshot(next)` re-validates every invariant | `cpo.station.invalid`, `cpo.socket.invalid`, `cpo.currency.mismatch`, … |

Consequences for a screen:

- **Zero verbs.** No use case calls `Correct`, `Compare` or any constructor; the four queries read. A read-only membership sees the station and no verbs — not verbs that fail — and here *every* membership is read-only.
- **A correction is a new revision with its own provenance, never an edit in place.** The detail screen names `station.revision` and the freshness of that revision, and a re-read that returns *n+1* is presented as "re-observed since you read it", not as a conflict: nothing was typed, so nothing was lost.
- **Closed sets that are values, not states** (no transitions, observed only): `LicenseStatus` unknown | active (`operator.go`); `SocketType` ac_type2 | dc_ccs | dc_chademo (`station.go`); `SocketStatus` free | in_use | reserved | fault | maintenance | non_business_hours (`station.go`); `ConnectorClass` ac | dc | other (`tariff.go`); `ChangeKind` unchanged | increase | decrease | added | removed (`tariff.go`, a classification of `Compare` output); `WatchTargetKind` station | operator (`watch.go`). The view adds `marker` available-green | available | unavailable, computed at view time from the clock (`view.go`).
- **Two axes, do not merge them into one "Status" column.** A socket's observed availability window (`currentStatus`, source fact), the station's view-time `marker` (derived from the clock), and projection freshness (`freshness.ageSeconds`, NFR-AVL-011) are three different things. The ADR-0022 lesson about mixing acquisition state with editorial state applies here in its own shape.
- **`TariffSnapshot.Compare`** (`tariff.go`) produces a platform-scope `TariffDelta` value with no tenant identity; the tenant-scoped `TariffComparison` aggregate that would bind it (DIA §3 row 111) does not exist. No screen shows a comparison.

## 5. Routes

Tenant-owned routes under `/v1/tenants/{tenantId}/...` (ADR-0022 decision 3; ADR-0033 decision 2). The path tenant is a consistency assertion checked against the admitted context and can only reject; it never selects the tenant (P-07, TEN-002). Because no query takes an asserted tenant, the adapter calls `TenantContext.AssertTenant` on the path value itself (`tenantContextFor` in `handler.go`) before invoking the query, mapping `sk.ErrScopeMismatch` to `403 not_admitted`.

| Method and path | Use case | Grant | Success | Request (from the parameters) | Response (from the result) | Refusals | BOM row |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `GET /v1/tenants/{tenantId}/cpo/stations` | `StationQueries.ListForTenant` (`queries.go`) — operation `cpo.stations.list` | `cpo:read` | 200 | `socketType` (repeatable; closed set), `availableOnly` (bool), `operator` (`<source>:<key>`), `limit` (1..50, `MaxPageSize`); no body, no `expectedVersion`, no `actorId`, no cursor (`ports.go`) | `kind` = `cpo.station.list.v1`, `scope` = `"tenant"` (kind label only), `items[]` (StationView with non-nil `overlay`), `total` (= len(items), one bounded page), `limit` | `unauthenticated`, `not_admitted`, `invalid_request`, `read_failed`, `internal_error` | FN-API-01 `query-api` (DIA §6; `cpo.yaml`), M3/G3 |
| `GET /v1/tenants/{tenantId}/cpo/stations/{stationId}` | `StationQueries.StationForTenant` (`queries.go`) — operation `cpo.stations.get` | `cpo:read` | 200 | `stationId` (source-qualified `StationId`, followed by link, never typed); no body | `kind` = `cpo.station.view.v1`, `scope`, `station{id, revision, title, address, phone, brand, operatorId, coordinates{…}, green, smart, reservationUrl, reportUrl, paymentOptions[], available, marker, socketTypes[], sockets[]{id, socketType{code,label,image}, powerWatts, powerLabel, prices[], availability[], currentPrice, currentStatus}}`, `overlay{watched, watches[]{watchId, version, target, active}}`, `freshness{observedAt, projectedAt, sourceRevision, ageSeconds}` | `unauthenticated`, `not_admitted`, `station_not_found`, `invalid_request`, `read_failed`, `internal_error` | FN-API-01 `query-api` (DIA §6; `cpo.yaml`) |
| `GET /v1/platform/cpo/stations` | `StationQueries.ListForPlatform` (`queries.go`) — **no DIA §6 operation** | none declared; `platformScopeFor` requires `IsPlatform` (`queries.go`) | 200 | same filter and `limit` | same list view with `scope` = `"platform"` and `overlay` = `null` on every item | same set | **harness-only** (see below) |
| `GET /v1/platform/cpo/stations/{stationId}` | `StationQueries.StationForPlatform` (`queries.go`) — **no DIA §6 operation** | none declared; platform scope only | 200 | `stationId` | same station view, `overlay` = `null`; `station` bytes identical to the tenant view (`cpo_station_view_test.go`) | same set plus `station_not_found` | **harness-only** |

Notes that bind the adapter:

- **`limit` has no default in the application or the adapter**: `limit <= 0` is `ErrInvalidQuery` (`queries.go`), and an absent parameter reaches the application as zero (`parseListQuery`), so a list request without `limit` is `invalid_request`. The console always sends an explicit value from a bounded set of page sizes (ev-ui-designer rule).
- **The query contract is closed.** A key outside `socketType`, `availableOnly`, `operator` and `limit` is refused; `availableOnly`, `operator` and `limit` may appear at most once; the station read accepts no query at all; no route accepts a body. Each is `invalid_request` with a fixed cause in the log.
- **Path-family divergence, reported and not resolved.** DIA §6 and `cpo.yaml` place these operations at `/v1/cpo/stations` on FN-API-01 with `near`/`radiusKm`/`bbox`/`connector`/`minPowerKw`/`profile`, an opaque signed `cursor` and `limit` 1-100 default 25. The code's filter is `socketType[]`/`availableOnly`/`operator` with `limit` 1-50 and no cursor, and ADR-0022/ADR-0033 put tenant-owned routes under `/v1/tenants/{tenantId}/...`. `docs/api/API_CATALOGUE.md` records the same tenant-segment divergence for Media as finding F-1, to be harmonized in WP-7A.0, and none of its findings F-1 to F-9 records it for CPO. This section is where the CPO divergence is reported, with the filter and page-bound difference.
- **Response headers** follow Content's `write` (`problem.go`): `Content-Type: application/json; charset=utf-8`, `Cache-Control: no-store`, `X-Content-Type-Options: nosniff`.
- **Wire types.** The view DTOs in `view.go` are JSON-tagged, kind-versioned (`cpo.station.view.v1`, `cpo.station.list.v1`) and golden-guarded (P-14; `DEVELOPMENT_PLAN.md` §7.5). `response.go` re-declares them as the adapter's own types (ADR-0033 decision 2's shape), and a test pins that the two coincide byte for byte today; the kind label carries the contract version.
- **Identifiers.** `StationId` and `CpoOperatorId` are source-qualified (`epdk:4242`), not opaque `art_`-style ids (`ids.go`). They appear in links the list produces; a screen never offers a field to type one. `CpoOperatorId` is distinct from `TenantId` and from the legacy CPO execution shard (`ids.go`; `NAMING_AND_GUARDRAILS.md`).

## 6. Refusal set

Closed, in `internal/cpointelligence/adapters/inbound/problem.go`, in the shape of Content's: the body is `{code, message}`, the message is fixed and carries no input, the cause goes to the log with the tenant as an attribute (UX-002; `DEVELOPMENT_PLAN.md` §7.4).

| Code | Status | Message | Maps from |
| --- | --- | --- | --- |
| `unauthenticated` | 401 | the request carries no verified principal | `httpauth.ErrNoVerifiedPrincipal` → `Refusal{CodeUnauthenticated}` (`httpauth/tenant.go`). Raised before admission is consulted. The only refusal whose recovery is *re-authenticate* |
| `not_admitted` | 403 | the principal is not admitted to act on this resource | `httpauth.Refusal{CodeNotAdmitted}` for a failed `Admit` or rejected `NewTenantContext` — revoked, suspended, stale, wrong placement, wrong subject (`tenant.go`; that path emits its own fixed text "the principal is not admitted to this tenant" under the same code); `sharedkernel.ErrScopeMismatch` from `AssertTenant` on the path tenant; `application.ErrScopeRequired` (`cpo.query.scope_required`); `application.ErrForbidden` (`cpo.query.forbidden`, missing `cpo:read`); on the platform family, no `PlatformContextSource` wired, or one that yields anything but a system context under the platform scope — collapsed deliberately, as `content/application/service.go` explains: saying which check failed tells an unauthorized caller which tenants it belongs to |
| `station_not_found` | 404 | no such station | `application.ErrNotFound` (`cpo.query.not_found`, `ports.go`) via `readStation` (`queries.go`) |
| `invalid_request` | 400 | the request is not a valid CPO station query | `application.ErrInvalidQuery` (`cpo.query.invalid`): malformed station id (`queries.go`), invalid socket type or operator in the filter (`ports.go`), `limit` outside [1, 50] (`queries.go`); `domain.ErrInvalidId` (`cpo.id.invalid`) if the adapter parses path or query values with `ParseStationId` / `ParseCpoOperatorId`; any other `*domain.Error` surfacing from a request value (Content's fallthrough, `problem.go`) |
| `read_failed` | 503 | the station projection could not be read | `application.ErrReadFailed` (`cpo.query.read_failed`, wraps the cause): platform reader error other than not-found; zero or foreign snapshot (`queries.go`); list port failure, over-limit result or empty snapshot (`queries.go`); overlay read failure (`queries.go`). Not the operator's to fix; the one refusal that earns a retry affordance (the `media_unavailable` precedent, `problem.go`) |
| `internal_error` | 500 | the request could not be completed | Anything else — the fallthrough `problem.go` establishes. Maps no named error |

Deliberately **absent**, because no route can produce them: `version_conflict` and `illegal_transition` (no mutation, no transition table), `invalid_request_body` (no route decodes a body), and one wire code per remaining domain constant (`cpo.provenance.invalid`, `cpo.station.invalid`, `cpo.socket.invalid`, `cpo.tariff.invalid`, `cpo.operator.invalid`, `cpo.watch.invalid`, `cpo.revision.conflict`, `cpo.currency.mismatch`) — each is raised only by a constructor or `Correct`/`Compare`, none of which a route reaches. A code added here for symmetry would be an invented refusal. ADR-0033 names a `problem.go`-to-`domain/errors.go` drift check as a candidate follow-up; this table is the input to it.

Two screen states with different recoveries, and no third: `401` means re-authenticate; `403` means this tenant refused you and the screen cannot say why. "You lack `cpo:read`" is built from the session's membership projection, never from the 403.

## 7. Screens

Rules applied (ev-ui-designer, ev-ux-researcher; ADR-0033 decision 3): every verb comes from the transition table — here, none; every refusal presentation keys on the code above; never a tenant id rendered as a name (`TenantId` is an opaque identifier; the view's `scope` is the kind label only, `view.go`); freshness on every projection read (NFR-AVL-011); no raw content, secrets or diagnostics in any view (UX-002; `view.go`); state never encoded by colour alone (`marker` and `tone` are words first). Read-only pages in the console are server-rendered `html/template` with no client script (ADR-0033 decision 4).

### Stage panel — "CPO intelligence" (`cpo-stage-panel`)

- **Reads:** `GET /v1/tenants/{tenantId}/cpo/stations?limit=50`. Shows stations in the first page ("first 50", never "all"), a tally by `marker`, how many are `overlay.watched`, and the oldest and newest `freshness.ageSeconds` / `observedAt`.
- **Commands:** none. There is no "sync now": `cpo.sync` (CMD-CPO-001, `POST /v1/platform/cpo/syncs`, `platform:cpo:admin`) has no use case in this repository, and its consumer for the EPDK adapter's `StationSnapshotInput` does not exist.
- **Verbs by state:** `projection has items` → none; `projection empty` → none.
- **Empty state:** "No stations in the platform projection for this tenant's view. Nothing to do from here: the projection is refreshed by CMD-CPO-001, which is not implemented in this repository."
- **Conflict state:** not applicable (no mutation). A higher `station.revision` on re-read is reported as "Observations changed since the last read" beside the freshness line.
- **Refusal copy:** `unauthenticated` — "Your session has no verified principal. Sign in again." · `not_admitted` — "You are not admitted to this tenant for this stage. This message cannot say which check refused you." · `invalid_request` — "The stage requested an invalid page (limit must be 1–50); this is a console defect." · `read_failed` — "The station projection could not be read. Nothing you did caused this. Retry." · `internal_error` — "The request could not be completed. Retry; the correlation id is in the log."
- **Placement:** the stage is a tab after the pipeline stages, labelled read-only pilot. The `Stage` interface (`test/localconsole/console.go`) needs a slug, a name and a summary; the summary states exactly the above, and the slug is the harness's choice, not named here.

### Stations list (`cpo-stations-list`)

- **Reads:** `GET /v1/tenants/{tenantId}/cpo/stations` with `socketType`, `availableOnly`, `operator`, `limit` from a bounded control set (page sizes 10 / 25 / 50; socket types as three checkboxes; operator as a link-followed filter, not free text). Columns: title, brand, operatorId ("—" when unresolved), `marker` (word plus tone), `socketTypes`, watched, `freshness.ageSeconds`, `revision`.
- **Commands:** none.
- **Verbs by state:** `marker=available-green` → none; `marker=available` → none; `marker=unavailable` → none; `overlay.watched=true|false` → none; `revision n` → none.
- **Empty state:** "No stations match these filters in the platform projection. Clear a filter to widen the page. A list is one bounded page of at most 50; there is no cross-page search until continuation tokens arrive with WP-3.3."
- **Conflict state:** not applicable as a refusal. Items whose `revision` rose since the previous render show "Observations changed since your last read"; nothing was lost.
- **Refusal copy:** as the stage panel, with `invalid_request` — "That filter is not a valid station query: socket type must be one of ac_type2, dc_ccs, dc_chademo; operator must be <source>:<key>; page size must be 1–50."

### Station detail (`cpo-station-detail`)

- **Reads:** `GET /v1/tenants/{tenantId}/cpo/stations/{stationId}`. Header: title, brand, operatorId, `marker`, `revision`, freshness (`observedAt`, `projectedAt`, `sourceRevision`, `ageSeconds`). Body: address, phone, `paymentOptions`, green, smart; `reservationUrl` / `reportUrl` rendered as links only when non-empty (already `ParseExternalLink`-validated: absolute http(s), no userinfo). Sockets table: id, `socketType.label` (image by name only, never inline), `powerLabel`, `currentPrice.display` or "—", `currentStatus.label` with `tone` or "—"; expandable price and availability windows, times in UTC as serialized. Overlay panel: `watched`; `watches[]` with `watchId`, `version`, `target`, `active`.
- **Commands:** none. No "add watch" or "remove watch": `cpo.watches.change/remove` are DIA §6 rows on FN-API-06 from M7 with no use case here.
- **Verbs by state:** `marker=*` → none; `overlay.watched=*` → none; `socket.currentStatus ∈ {free, in_use, reserved, fault, maintenance, non_business_hours}` → none; `revision n` → none.
- **Empty sub-states:** `sockets=[]` → "No sockets observed at this station"; `overlay.watched=false` → "Not watched by this tenant"; `currentPrice`/`currentStatus` null → "No price/status window covers the current time". A missing station is `404 station_not_found`, not an empty screen.
- **Conflict state:** not applicable as a refusal. On re-read with a higher `revision`: "This station was re-observed since you last read it (revision *n* → *n+1*); showing the newer observation." Never auto-refresh silently; the screen names the revision it shows.
- **Refusal copy:** as above, plus `station_not_found` — "No such station in the platform projection. The link may be stale; go back to the list." and `invalid_request` — "That station identifier is not well-formed (<source>:<key>). Station ids are followed from the list, never typed."

### Screens not drawn, and why

| Would-be screen | Aggregate | What is missing | Gap |
| --- | --- | --- | --- |
| Operators list / detail | `OperatorProfile` exists (`operator.go`) | no application query, port, view or route reads it | `cpo.operators.list` (G-21; disposition) |
| Tariff list / detail | `TariffSnapshot` exists (`tariff.go`) | no query, port, view or route | `cpo.reviews.get` / `cpo.reviews.list` (G-24, G-25; disposition) |
| Comparison / price-change review | only `TariffSnapshot.Compare → TariffDelta` (platform value) | `TariffComparison` (DIA §3 row 111), `PriceChangeReview`, EVT-CPO-002, CMD-CPO-002 have no Go type | `cpo.comparisons.get` (G-26) |
| Watches list | `WatchRef` is read-side only (`watch.go`) | `CpoWatch` write aggregate, `cpo.watches.*` use cases (M7, FN-API-06) | `cpo.watches.list` exists in `cpo.yaml` only |
| Notifications, price bounds, reference brands/cities/districts | none | none | G-27..G-32 |

### Tenancy on screen

- Switching tenant is obtaining a new admission: DIA §6 `session.memberships.list` then `session.tenant.select` (FN-API-11 authoritative). The selection has code in Tenant Management's adapter and is mounted by the console's Session stage; the memberships list has none. In the console the tenant cookie is "a navigation choice only: every route re-derives the tenant from admission" (`test/localconsole/operator.go`); the pages are server-rendered, so there is no client cache to drop, but every link re-asserts the path tenant and a mismatch is `403`.
- The acting-tenant banner is the console's existing operator page; it renders the tenant id in code font as an identifier, never as a name. The CPO views cannot leak one: `scope` is the kind string (proven at `cpo_station_view_test.go`).

## 8. What is harness-only and why

- `GET /v1/platform/cpo/stations` and `GET /v1/platform/cpo/stations/{stationId}`: the use cases exist (`ListForPlatform`, `StationForPlatform`) but DIA §6 has no platform station-read operation, no BOM row serves one, the application declares no grant for them, and no human admission path to `PlatformScope` exists — `NewTenantContext` always yields `TenantScope(d.Tenant)` (`tenantcontext.go`) and `NewSystemTenantContext` is limited to four allowlisted services. The adapter serves them only behind `PlatformContextSource`, which a harness implements by constructing a system context in-process; with no source wired, which is every deployable, they answer `403 not_admitted` after the principal check. They are never presented as target routes (ADR-0033 decision 2).
- The console's tenant cookie and operator page (ADR-0029 credential class, `operator.go`) stand in for the DIA §6 session flow, which has no code.
- ADR-0032 seam note: a console stage importing `internal/cpointelligence` becomes the second importer of the context (ADR-0032's table counts one test file today). Phase 0's prohibition covers `internal/*` only, so `test/localconsole` is permitted by that rule; Phase 4 moves the isolation test and would move any adapter and this document with it.

## 9. What this does not decide

- The path family. `/v1/tenants/{tenantId}/cpo/stations` (ADR-0022 decision 3, ADR-0033 decision 2) versus `/v1/cpo/stations` (DIA §6, `cpo.yaml`, FN-API-01) — reported in section 5 as a divergence, not chosen. `docs/api/API_CATALOGUE.md` records the same divergence for Media as F-1.
- The filter contract. Geo filters, `profile`, an opaque cursor and `limit` up to 100 are DIA/`cpo.yaml` material; the code offers socket type, available-only, operator and `limit` ≤ 50 with no cursor (WP-3.3).
- Whether the path-tenant assertion should move from the adapter (`AssertTenant` in `tenantContextFor`, as built) to an `AssertedTenant` parameter on the queries, as every other context's use cases take it (an application change for the context owner).
- The status chosen for `read_failed` (503 on the `media_unavailable` precedent).
- Any new grant: `cpo:watches:write` and `platform:cpo:admin` are DIA-declared and not implemented; adding either is a WP-0.3 proposal with a named owner (G0 evidence row 5 is `No`).
- Anything about `cpo.sync`, comparisons, reviews, notifications or reference reads (G-21..G-32): no aggregate, use case or port behind them here.
- The extraction (ADR-0032, Proposed) and the §8.3 SPA (deferred by ADR-0033). This document is what a later SPA would be built from; it is not a substitute for it.
- No gate outcome. `docs/gates/G0.md` reads `Not held`; nothing above is evidence that any gate passed.
