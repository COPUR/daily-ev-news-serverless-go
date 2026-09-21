# Tenant Management operator surface

Status: Proposed

Last reviewed: 2026-09-21

Derived (P-03) from the code under `internal/tenantmanagement` under ADR-0033
(Proposed) decision 3 and the owner's implementation exception recorded in
`docs/gates/G0.md` (`Implementation exception: Granted`; `Status: Not held`).
Nothing here is evidence that any gate passed. The Node.js/MongoDB platform
remains the sole authority for every binding until a signed cutover (P-02).
No route in this document is deployed; the cloud tier is locked.

## 1. Purpose

Tenant Management is the pipeline's admission and session stage: the tenant
switcher every other stage depends on. This document derives its operator
surface from the code the way `.claude/agents/ev-ux-researcher.md` and
`.claude/agents/ev-ui-designer.md` require and ADR-0033 decision 3 records:
every verb a screen offers comes from a transition in a cited domain file,
every refusal presentation is keyed on a code the domain or application
returns, every grant is one the application declares, and nothing — state,
verb, role or code — is invented.

The context is built to three layers: `domain`, `application`, and an
`adapters/` directory holding the inbound HTTP adapter
(`adapters/inbound/{handler.go,problem.go,response.go}`), the in-process
admission source (`adapters/inbound/admission.go`) and an in-memory store for
the six read-only ports (`adapters/outbound/memory.go`). It has no `cmd/`
deployable, no `Save` or `Create` port, no outbox, no domain event, and one
contract in code, `contracts/tenant-admission.v1.json`. The application
exposes exactly two use cases, `AdmitActor` and `AdmitService`, both
read-only. Everything below is proportioned to that fact: two routes are
mounted, one on the public family and one on an internal family, and the nine
target operations `docs/current-platform/ROUTE_TO_OPERATION_DISPOSITION.md`
§5.10 lists are owed and recorded with what each lacks.

## 2. Authoritative sources

| File | Authoritative for |
| --- | --- |
| `internal/tenantmanagement/domain/account.go` | The tenant lifecycle: fifteen states plus the zero value, every transition, the receipt gates, `MayAdmit`, the lossy `KernelLifecycle` projection |
| `internal/tenantmanagement/domain/membership.go` | Who belongs: `GrantMembership`, `ChangeGrants`, `Revoke`, `Binds`, the monotonic version |
| `internal/tenantmanagement/domain/placement.go`, `entitlement.go`, `reservation.go`, `authority.go`, `holding.go`, `journal.go`, `provisioning.go`, `offboarding.go`, `vocabulary.go` | The other ten aggregates, the receipt vocabulary, the 36 untyped sentinels prefixed `tenantmanagement:` |
| `internal/tenantmanagement/application/admission.go` | `AdmitActor`, `AdmitService`, `resolve`, `requireScope`, the six read-only ports and the clock, `MaxNonceLength` |
| `internal/tenantmanagement/application/errors.go` | The ten application `Code` constants and their `&Error{Code}` sentinels |
| `internal/sharedkernel/tenantcontext.go`, `grants.go`, `scope.go` | `AdmissionDecision`, `Principal`, the system allowlist, `NewTenantContext`, `NewSystemTenantContext`, `GrantSet`, `PlatformScope` (scope.go) |
| `internal/platform/httpauth/principal.go`, `tenant.go` | `PrincipalSource`, `AdmissionSource` (principal.go), the two collapsed refusals `unauthenticated` and `not_admitted` with fixed messages (tenant.go) |
| `contracts/tenant-admission.v1.json` | The closed decision contract |
| `internal/tenantmanagement/adapters/inbound/handler.go` | `Routes()` (the bootstrap family: the selection), `InternalRoutes()` (the decision route), `SessionTenantSelectionsPath`, `InternalTenantAdmissionsPath`, the bounded decoder, `verifiedPrincipal`, `relayable` |
| `internal/tenantmanagement/adapters/inbound/problem.go` | The closed refusal register, its reserved entries, `refuseWith`, `statusFor`; `TestRefusalSetIsClosed` holds the adapter to it |
| `internal/tenantmanagement/adapters/inbound/response.go` | `selectionResponse` (what a browser receives) and `decisionResponse` (the v1 contract field for field) |
| `internal/tenantmanagement/adapters/inbound/admission.go` | `InProcessAdmission`: the use case as an `httpauth.AdmissionSource`, bound to one bounded context at construction, minting the nonce per call |
| `internal/tenantmanagement/adapters/inbound/tenant_isolation_test.go` | The paired fixtures through both routes |
| `internal/tenantmanagement/adapters/outbound/memory.go` | `MemoryStore`: the six read-only ports over seeded records, with `Put*` methods a composition root seeds through |
| `internal/content/adapters/outbound/admission.go` | The consumer's side of the v1 contract: `GET` with `subject` and `tenant` as query parameters, deny on anything but 200 |
| `internal/content/adapters/inbound/{handler.go,problem.go,response.go}` | The route-shape and refusal-set precedent every adapter follows (ADR-0033 decision 2) |
| `test/localconsole/{admission.go,stage_session.go,stages.go,operator.go,console.go}` | The harness: the seed and the per-context admission sources (admission.go); the Session stage that mounts `Routes()` and asks the selection route (stage_session.go); the tenant cookie is a navigation choice only and a typed subject or tenant is refused (operator.go) |
| `docs/aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` §3, §4, §6, §7 | Target aggregates, state spellings, operations and grants, commands |
| `docs/api/API_CATALOGUE.md` §4.3-4.5 | Session and tenant operations with profile, grant, status and deployable; access classes; SP-INT |
| `docs/aws-serverless/TENANT_ACCESS_IMPLEMENTATION_PLAN.md` | The six-step access flow, class B carries no grant, the grant register seed |
| `docs/adr/ADR-0013-tenant-lifecycle-offboarding-and-placement.md` | Who moves which lifecycle step; increase vs reduction semantics (decisions 1, 2, 5, 7, 13) |
| `docs/adr/ADR-0033-operator-surfaces-and-the-local-console.md` | The rule this document is written to |

### 2.1 Divergences from the earlier design

This document was first derived at an earlier commit, when the context had no
`adapters/` directory. Re-derived against this branch, the following changed:

- The two routes the earlier design called "mountable now" are mounted.
  `Routes()` serves `POST /v1/session/tenant-selections`; `InternalRoutes()`
  serves `GET /v1/internal/tenant-admissions?subject=&tenant=`, which fixes
  the path the earlier design left provisional. A composition root mounts the
  internal family on its own listener, never the public one.
- The refusal register is closed in code and carries the reserved entries the
  earlier design proposed, marked `Reserved`; their messages are the code's
  and are reproduced in section 6.2 as written there, not as first drafted.
  `invalid_request`'s message is "the request is not a valid tenant management
  command", and the domain's `ErrInvalid*` sentinels map to it now, because
  `ErrInvalidBoundedContext` is reachable through the selection route's
  `context` field.
- The seam gap is closed on the adapter's side, not the consumer's: the
  decision route hands its `AdmissionSource` the subject and the tenant, and
  the source supplies the bounded context it was built for and a minted
  nonce. What the source cannot learn from the wire is which context the
  consumer is asking about; section 9 records that.
- The console admits through `InProcessAdmission` over a `MemoryStore` seeded
  at start (`test/localconsole/admission.go`); the placeholder source that
  refused everything is gone. The Session stage (`stage_session.go`) mounts
  `Routes()` and its one page asks the selection route for a chosen bounded
  context, showing exactly what came back.
- The adapter's package comment and `response.go` name BOM FN-API-03 for the
  selection route. The BOM gives FN-API-03 to `content-api`; the catalogue
  places `session.tenant.select` on FN-API-10 `session-api` with FN-API-11.
  This document cites the BOM and reports the comment as a divergence.
- Isolation fixtures through both routes exist
  (`tenant_isolation_test.go`): a membership in Tenant A admits nothing in
  Tenant B; the same subject in two tenants is two memberships; every
  selection negative is refused identically; the decision route never relays
  what the kernel refuses; a missing principal is 401 and never reaches
  admission.

## 3. Actors

What the platform can prove, and what each actor reaches. Grants are stated
by Tenant Management on the admission decision (`admission.go`); this
context's application declares none of its own.

| Actor | What the platform can prove | What they reach |
| --- | --- | --- |
| Bootstrap subject (class B) | A verified `sk.Principal` — subject, session, `Verified` set only by a verifier (`tenantcontext.go`, `httpauth.WithVerifiedPrincipal`). Locally, ADR-0029's Local token: no tenant, membership, grant or placement claim (`content/adapters/inbound/localtoken.go`). Class B carries no grant (`TENANT_ACCESS_IMPLEMENTATION_PLAN.md`) | `POST /v1/session/tenant-selections` for its own subject. Nothing else here; denied on every business route (`API_CATALOGUE.md`) |
| Tenant member | `TenantMembership.Binds` true (`membership.go`) for an account with `MayAdmit` true (`account.go`), placement inside residency, entitlement profile and authority binding present (`admission.go`); grants are what the membership carries | The business contexts' routes according to those grants. No Tenant Management route is tenant-member class today |
| Tenant administrator (`tenant:memberships:admin`) | **Nothing in code.** No `sk.Grant` constant exists in this context; the string appears only in documents (`TENANT_ACCESS_IMPLEMENTATION_PLAN.md`, `API_CATALOGUE.md`, DIA) and is absent from `tenanttest.FullGrants` (`sharedkernel/tenanttest/paired.go`). A membership could carry the string — `GrantSet` accepts any non-empty name — but no use case reads it | Nothing today. Proposed: `tenants.memberships.change` once a use case, a `Save` port with outbox (P-15), a grant constant declared here and a WP-0.3 register entry with a named owner exist (G0 evidence row 5 is `No`, `docs/gates/G0.md`) |
| Platform operator (`platform:tenants:read/admin/place/export/offboard`) | **Nothing in code.** `sk.PlatformScope` exists (`scope.go`) but no constructor derives a platform-scoped context from a principal; `AdmitActor` yields only `TenantScope(requested)` (`vocabulary.go`). A `platform` assertion is not in the tenant-id grammar and is refused as `invalid_request` | Nothing today. Proposed: the `/v1/platform/tenants/...` family once a separately granted platform-admin adapter resolves and audits an explicit tenant target through Tenant Management (AGENTS.md boundaries); the acting-tenant banner is mandatory there |
| System service (class S) | `AdmitService`: `ServiceAllowlist.Allows` (`admission.go`) and the kernel allowlist — outbox-relay, scheduler, reconciler, retention-sweeper (`tenantcontext.go`). No membership, no grants (`HasGrant` always false, `tenantcontext.go`) | The one command family the allowlist row names, in-process only: `AdmitService` returns `sk.TenantContext`, not a wire type (DDD-003), with no contract, so there is no route. Downstream it is wider than intent: Content's `scopeFor` skips the grant check for a system context and says narrowing it to a command family is not yet implemented (`content/application/service.go`) |
| Calling deployable (FN-API-11 consumer) | Target: IAM SigV4 between deployables, not routable from the edge (SP-INT, `API_CATALOGUE.md`). In code the decision route trusts its private listener for the principal and re-checks everything else | `GET /v1/internal/tenant-admissions?subject=&tenant=` (`InternalRoutes()`) and the v1 decision. The console does not mount it: its stages reach the use case in process |
| Local console operator (harness) | ADR-0029 local development credential: subject and session, no authority (`test/localconsole/operator.go`). The store is seeded so that every configured subject is a member of every configured tenant, carrying `tenanttest.FullGrants` or, for a subject whose name contains "reader", only the `:read` grants (`test/localconsole/admission.go`) | The selection route for any configured tenant and any seeded bounded context, and through it the grants the seed gave that subject |
| Reader | Not modelled anywhere in the target | Nothing; no screen is drawn |

## 4. The state machine is the interface

The tables below are reproduced from the Go files, which are authoritative
for this document. Where the DIA spells a state differently the divergence
is named in §9, not resolved here. **Who moves it** is taken from DIA §6 and ADR-0013 decisions 2, 5 and 7: a transition that a
receipt gates or a broker or worker owns is not an operator verb, and the
screens in §7 do not offer it.

### 4.1 TenantAccount — `internal/tenantmanagement/domain/account.go`

| From | To | Method (line) | Gate | Who moves it |
| --- | --- | --- | --- | --- |
| (none) | provisioning | `ProvisionAccount`; tenantEpoch 1, recoveryAuth 1; invalid scope or zero residency refused | — | Broker bootstrap transition (DIA) |
| provisioning | active | `Activate` | — | Broker: activation is the last holding registration (ADR-0013 decision 5) |
| active | active | `RecoverIdentity`; recoveryAuth++ only, no lifecycle move, epoch unchanged | — | Recovery application port, CMD-TEN-019 (DIA); no DIA §6 operator route |
| active | lifecycle_start_receipt_pending | `RequestSuspension` | — | **Operator**: `tenants.lifecycle.change` (DIA) |
| lifecycle_start_receipt_pending | suspending | `ApplyLifecycleStartFence` | `LIFECYCLE_START_FENCE` receipt | Broker |
| suspending | final_security_receipt_pending | `BeginFinalSecurityCheck` | — | FN-WRK-13A (DIA) |
| final_security_receipt_pending | suspended | `ApplySecurityNegative` — the only way to reach suspended | `SECURITY_NEGATIVE` receipt | Broker final alias |
| suspended | reactivating | `RequestReactivation` | — | **Operator**: `tenants.lifecycle.change` ('Reactivate uses increase alias') |
| reactivating | active | `CompleteReactivation` | — | Broker increase alias |
| suspended | offboarding_requested | `RequestOffboarding` — reachable from suspended only | — | **Operator**: mapped to `tenants.offboarding-decisions.create` (DIA), the only offboarding operator route; DIA §6 does not name which operation moves this pair, so the mapping is flagged |
| offboarding_requested | fencing | `BeginFencing` | — | FN-WRK-18A |
| fencing | start_receipt_pending | `AwaitErasureStartFence` | — | FN-WRK-18A |
| start_receipt_pending | export_pending | `ApplyErasureStartFence` | `ERASURE_START_FENCE` receipt | Broker |
| export_pending | deleting | `BeginDeletion` | — | Worker |
| deleting | verifying | `BeginVerification` | — | Worker |
| verifying | terminal_receipt_pending | `AwaitTerminalIntent` | — | Worker |
| terminal_receipt_pending | tombstoned | `ApplyErasureTerminalIntent`; terminal, nothing leaves it | `ERASURE_TERMINAL_INTENT` receipt | Broker |

Invariants that bind a screen: any other state than `from` is
`ErrInvalidLifecycleTransition` (`advance`, `advanceOnReceipt`); every lifecycle transition advances `tenantEpoch`, fencing any
context issued before it; `advanceOnReceipt` also refuses a zero receipt, a
receipt for another gate, another tenant's receipt, and a sequence at or below
the last applied; `MayAdmit` is true only for `active`; `KernelLifecycle` collapses the fifteen states onto the kernel's four — every
suspension step reads as `suspended`, every terminal step as `offboarding`,
the zero account as inadmissible. **The operator's lifecycle surface is
therefore two states wide**: `active` offers one verb, `suspended` two, every
other state none.

### 4.2 TenantMembership — `membership.go`

| From | To | Method (line) | Refusals |
| --- | --- | --- | --- |
| (none) | active, version 1 | `GrantMembership` | invalid scope; blank subject or empty grant set → `ErrInvalidMembership` |
| active | active, version+1 | `ChangeGrants` | empty grant set → `ErrInvalidMembership`. Does not check `active`: a revoked membership can have its grants changed |
| active or revoked | revoked, version+1 | `Revoke` | none; revoking twice advances the version again |

`Binds(subject, scope)` is the one question admission asks and
answers no to every near miss. ADR-0013 decision 2: an addition may answer
200; a revoke or reduction is `202` and cannot publish `changed` before the
receipt.

### 4.3 TenantPlacement — `placement.go`

| From | To | Method (line) | Who |
| --- | --- | --- | --- |
| (none) | settled, epoch 1 | `PlaceTenant` | Broker bootstrap |
| settled | fencing | `BeginPlacementChange`; other states `ErrInvalidPlacementTransition`, blank target `ErrInvalidPlacement`, zero region `ErrInvalidRegion` | **Operator**: `tenants.placement.change` (DIA) |
| fencing | migrating | `ApplyPlacementStartFence`, `PLACEMENT_START_FENCE` receipt; kind and scope checked, no sequence check | Broker |
| migrating | settled, epoch+1 | `CompleteMigration` | FN-WRK-15A/B |

The epoch advances on arrival, not departure.

### 4.4 EntitlementProfile — `entitlement.go`

No state enum: a versioned value. `GrantEntitlements` refuses version 0,
zero budget, empty quotas, any zero key or quota (`ErrInvalidEntitlement`).
`Revise` refuses `version <= current` with the **same** sentinel — a use case must compare the expected policy version first so that
staleness reaches a screen as `version_conflict`, not `invalid_request`.
`PermitsAmount` is the business contexts' question, not an operator's.
Operator verb: Revise, via `tenants.entitlements.change` (DIA; 200 for an
increase, 202 for a reduction).

### 4.5 TenantUsageReservation — `reservation.go`

open → settled (`Settle`; same amount again is a no-op, a different one
`ErrReservationConflict`), open → released (`Release`; idempotent),
settled ↔ released refused (`ErrReservationNotOpen`). Scope is inherited from
the entitling profile; a reservation in a tenant that did not entitle it is
unrepresentable. **No operator verb**: Reserve, Settle and Release
are CMD-TEN-005/006 through the internal `TenantUsagePort` (DIA).

### 4.6 TenantAuthorityBinding — `authority.go`

(none) → current, epoch 1 (`BindAuthority`); current → transferring
(`BeginTransfer`; zero or same writer `ErrInvalidWriterId`); transferring
→ current, epoch+1 (`CompleteTransfer`). Exactly one writer at every
instant. **No operator verb**: transfer advances inside the
placement move (DIA; ADR-0013 decision 13).

### 4.7 TenantDataHolding — `holding.go`

(none) → open (`RegisterHolding`); open → closed erased or closed
retained-on-legal-hold (`Close`); closing again to the same disposition
is a no-op, to the other `ErrHoldingConflict`, to open `ErrInvalidHolding`.
**No operator verb**: registration is CMD-TEN-017 by provisioning, migration
or restore workflows (DIA); closure is the offboarding run's.

### 4.8 RecoveryJournal — `journal.go`

Append-only per tenant: `Append` and `IssueReceipt` advance the
sequence by exactly one; entries carry no payload and never will. DIA §3 names this `TenantSecurityRecoveryRecord` (DIA). **No
operator verb.**

### 4.9 TenantProvisioningRequest — `provisioning.go`

(none) → requested (`RequestProvisioning`; `PlatformScope` always,
104-105); requested → reserved (`ReserveTenantId`); reserved → completed
(`Complete`, 153, `TENANT_BOOTSTRAP` receipt); requested or reserved →
rejected (`Reject`); completed and rejected are terminal
(`ErrInvalidProvisioningTransition`). Only completed yields a scope.
Operator verb: Provision, via `tenants.provision` (DIA: 'a client-chosen
tenant ID is rejected'); Reserve, Complete and Reject are the broker's.

### 4.10 TenantExportRun — `offboarding.go`

(none) → frozen (`StartExportRun`); frozen → frozen (`Acknowledge`;
unknown key `ErrNotInFrozenSet`); frozen → completed (`Complete`;
outstanding keys `ErrAcknowledgementsOutstanding`); frozen → failed (`Fail`); completed and failed take nothing (`ErrExportRunNotOpen`). Export-only
by construction. Operator verb: Start export run via
`tenants.exports.create` (DIA, FN-WRK-18A creates the run); every
acknowledgement and completion is a participant's or worker's.

### 4.11 TenantErasureRecord — `offboarding.go`

(none) → open (`ReserveErasureRecord`, 292, the tenant's own bootstrap
receipt); open → open (`Append`, 321, kinds legal-hold, deletion, recovery);
open → tombstoned (`Tombstone`, 330, `ERASURE_TERMINAL_INTENT` receipt);
tombstoned takes nothing (`ErrErasureRecordTombstoned`). **No operator verb.**

### 4.12 TenantOffboardingRun — `offboarding.go`

| From | To | Method (line) | Who |
| --- | --- | --- | --- |
| (none) | frozen, legal hold undecided | `StartOffboardingRun` | FN-WRK-18A |
| frozen, undecided | frozen, none or applies | `DecideLegalHold`; undecided posted → `ErrLegalHoldUndecided`; same again no-op; different → `ErrLegalHoldAlreadyDecided`; closed run → `ErrOffboardingRunNotOpen` | **Operator**: `tenants.offboarding-decisions.create` (DIA) |
| frozen | frozen | `AcknowledgeExport`, `AcknowledgeErasure` (`ErrLegalHoldApplies` while a hold applies), `AddManifest` | Participants, FN-WRK-18A/B |
| frozen | completed | `Complete`; undecided → `ErrLegalHoldUndecided`; anything not exported, or not erased when no hold → `ErrAcknowledgementsOutstanding` | FN-WRK-18A |
| frozen | failed | `Fail` | FN-WRK-18A |

### 4.13 Admission — `application/admission.go`

`AdmitActor` is the switcher's own transition table, in the order that
touches the fewest ports before refusing: principal verified and
subject non-blank → request shape: `Requested`, `Context`, nonce
non-blank and at most 64, `LookupScope` → account loaded, scope
checked, `MayAdmit` → placement loaded, scope checked, asserted
cell equal, region inside residency → entitlement profile
→ authority binding for the named context → membership loaded and
`Binds`. The decision carries tenant, subject, membership and
entitlement versions, the four-value lifecycle, the four epochs, the cell,
`DecidedAt` and the grants. No path produces a decision by
default (package comment; Pool §3 rule 4).

## 5. Routes

### 5.1 Mounted

Both routes map onto `AdmitActor`. Refusals follow §6. The bootstrap family
is `Routes()`; the decision route is `InternalRoutes()`, which a composition
root mounts on a private listener.

| Operation | Method and path | Use case | Grant | Success | Request | Response | BOM |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `session.tenant.select` | `POST /v1/session/tenant-selections` | `AdmitActor` — the verification half of DIA; the token-issuing half (ADR-0006) does not exist here | none: bootstrap class B (`TENANT_ACCESS_IMPLEMENTATION_PLAN.md`); the caller is a verified `sk.Principal` with a non-blank subject and nothing more (`verifiedPrincipal`) | `200` | body `tenantId` (candidate; `ParseRequestedTenant`), `nonce` (non-blank, at most `MaxNonceLength` = 64), `context` (bounded context slug, `ParseBoundedContext`); strict, bounded to 16 KiB by default; principal never in the body; `AssertedCell` from `Principal.Placement` as observed by the runtime. The decision is run through `sk.NewTenantContext` at this transport's clock and asserted against the tenant asked for (`relayable`) before it is answered | `tenantId, subject, lifecycle, membershipVersion, entitlementVersion, decidedAt, grants[]` (`selectionResponse`; grants sorted). Epochs and placement are withheld from a browser | FN-API-10 `session-api` (+ FN-API-11 verification, in-process in the harness). The adapter's comment says FN-API-03; see §2.1 |
| admission decision (no DIA §6 operation id; the port of `ROUTE_TO_OPERATION_DISPOSITION.md`) | `GET /v1/internal/tenant-admissions?subject=&tenant=` (`InternalTenantAdmissionsPath`), which the consumer reaches at the URL its configuration names (`cmd/content-editorial-api/main.go` `TENANT_ADMISSION_ENDPOINT`) | the `AdmissionSource` the handler was built with — `InProcessAdmission` over `AdmitActor` in the harness | none: SP-INT, IAM SigV4 between deployables (`API_CATALOGUE.md`); the route trusts its private listener for the principal | `200` | query `subject` (non-blank, at most 200 characters, the contract's bound), `tenant` (`ParseRequestedTenant`), both parsed before any port is consulted. The context and the nonce `resolve` requires come from the source, not the wire | the closed v1 contract, ten fields, `additionalProperties: false` (`decisionResponse`); a decision the kernel would refuse is answered as one 403, never relayed (`relayable`) | FN-API-11 `tenant-admission-api` |

The `TenantSelection` and `TenantSelectionResult` schemas the catalogue names
(`API_CATALOGUE.md`, `contracts/paths/session.yaml`) do not exist under
`contracts/`; the request and response field sets above are Proposed wire
types, separate from `sk.AdmissionDecision` (DDD-003, P-14), not a contract.

### 5.2 Owed by DIA §6 and the disposition, not mountable

Each row names the domain method that would back it and what is missing.
None has a use case, a `Save` port, an outbox (P-15), a declared grant
constant or a contract schema; the platform rows also lack a platform-scope
admission path (§3).

| Operation (catalogue line) | Path and status | Grant (documents only) | Domain method | Screen |
| --- | --- | --- | --- | --- |
| `session.memberships.list` | `GET /v1/session/memberships` → 200 | none, class B | **none**: `MembershipRepository.Load` takes `(scope, subject)` (`admission.go`); no list-by-subject port, no DATA-15 projection | stage panel reads configuration instead (§8) |
| `tenant.get`, `tenant.memberships.list` | `GET /v1/tenant`, `GET /v1/tenant/memberships` → 200 | `tenant:read`, `tenant:memberships:admin` | reads served by FN-API-01 `query-api`, marked NEW; no port here | account detail, membership list |
| `tenants.memberships.change` | `POST /v1/tenant/memberships` → 200 add / 202 reduction; `expectedVersion` | `tenant:memberships:admin` | `GrantMembership`, `ChangeGrants`, `Revoke` | membership list and detail |
| `platform.tenants.list`, `platform.tenants.get` | `GET /v1/platform/tenants[/{tenantId}]` → 200 | `platform:tenants:read` | reads via FN-API-01, NEW | account list and detail |
| `tenants.provision` | `POST /v1/platform/tenants` → 202 | `platform:tenants:admin` | `RequestProvisioning` | provisioning list |
| `tenants.lifecycle.change` | `POST /v1/platform/tenants/{tenantId}/lifecycle` → 202; `expectedTenantEpoch`, reason | `platform:tenants:admin` | `RequestSuspension`, `RequestReactivation` | account detail |
| `tenants.entitlements.change` | `PUT /v1/platform/tenants/{tenantId}/entitlements` → 200 increase / 202 reduction; `expectedPolicyVersion` | `platform:tenants:admin` | `Revise` | entitlement detail |
| `tenants.placement.change` | `POST .../placements` → 202; expected epochs and cell | `platform:tenants:place` | `BeginPlacementChange` | placement detail |
| `tenants.exports.create` | `POST .../exports` → 202; reason | `platform:tenants:export` | `StartExportRun` (created by FN-WRK-18A after the intent) | export list |
| `tenants.offboarding-decisions.create` | `POST .../offboarding-decisions` → 202; SP-PD step-up, reason, decision kind, policy versions, approvals | `platform:tenants:offboard` | `DecideLegalHold`; `RequestOffboarding` (flagged mapping) | offboarding detail, account detail |
| `commands.get` | status URL in every `CommandAccepted` | — | none | every 202 above resolves here (UX-001) |

`AdmitService` has no route: it returns `sk.TenantContext`, which is not a
wire type (DDD-003) and has no contract; the seam is in-process.

### 5.3 Path divergences, reported and not resolved

- The catalogue puts tenant-member routes at `/v1/tenant/...` with no tenant
  segment (`API_CATALOGUE.md`); ADR-0022 decision 3 and
  ADR-0033 decision 2 put tenant-owned routes at
  `/v1/tenants/{tenantId}/...`, where the segment is a consistency assertion
  that can only reject (`tenantcontext.go`). The harness follows
  ADR-0033 when a tenant-member route exists; the catalogue owner decides
  the target.
- The admission API's path is fixed by the adapter
  (`InternalTenantAdmissionsPath`) and by no document; the consumer takes the
  full URL from configuration. `/v1/internal/...` is not one of ADR-0033's
  three operator families because the route is internal.

## 6. Refusal set

Body is `{"code","message"}` with `Cache-Control: no-store`; the message is
fixed and carries no input; the cause goes to the log with the tenant as an
attribute (`problem.go`; UX-002).

### 6.1 Shipped: reachable through the two mounted routes

Reproduced from the `refusals` register in `problem.go`; `statusFor` is the
mapping.

| Code | Status | Message | From |
| --- | --- | --- | --- |
| `unauthenticated` | 401 | the request carries no verified principal | `httpauth.ErrNoVerifiedPrincipal`; `application.ErrUnverifiedPrincipal` (a principal the verifier did not mark verified, a blank subject, or a decision-route query with no `subject`); `sk.ErrPrincipalUnverified` |
| `not_admitted` | 403 | the principal is not admitted to this tenant | `application.ErrNotAMember`, `ErrTenantNotAdmissible`, `ErrWrongCell`, `ErrResidencyViolation`, `ErrScopeMismatch`, `ErrNotFound` (any `Load`, `requireScope` — collapsed, not 404, because the lookup precedes any admitted scope and a 404 would be a tenant-existence oracle), `ErrServiceNotAllowlisted`; every kernel refusal `relayable` meets when it rebuilds the context: `sk.ErrAdmissionDenied`, `ErrTenantSuspended`, `ErrMembershipStale`, `ErrPlacementMismatch`, `ErrAdmissionStale`, `ErrScopeMismatch`, `ErrSystemActorForbidden` |
| `invalid_request` | 400 | the request is not a valid tenant management command | `application.ErrMalformedRequest` (a blank or over-long nonce; a decision-route subject over 200 characters), `domain.ErrInvalidRequestedTenant`, `domain.ErrInvalidBoundedContext` (the selection's `context` field), and the other domain `ErrInvalid*` sentinels (`ErrInvalidMembership`, `ErrInvalidEntitlement`, `ErrInvalidPlacement`, `ErrInvalidRegion`, `ErrInvalidResidency`, `ErrInvalidWriterId`, `ErrInvalidProvisioningRequest`, `ErrInvalidExportRun`, `ErrInvalidOffboardingRun`), mapped now although no mounted route produces them |
| `invalid_request_body` | 400, 413 over the bound | the request body could not be read as this operation's contract | the adapter's strict bounded decoder: malformed JSON, an unknown field, a second document; POST only |
| `internal_error` | 500 | the request could not be completed | `application.ErrMissingPort`; any port error passed through unwrapped; a code outside the register, which `refuseWith` answers as this rather than inventing a message |

The flatness of `not_admitted` is deliberate: which check refused tells an
unauthorized caller which tenants exist or which it belongs to. A screen
cannot build 'you lack this grant' from a 403; capability-shaped UI comes
from the `grants[]` the selection returned.

### 6.2 Reserved: allocated in the register for the owed routes, reachable through none today

These entries carry `Reserved: true` in `problem.go`, so a code is allocated
once and never re-used with another meaning. Their messages are the code's.

| Code | Status | Message | From |
| --- | --- | --- | --- |
| `illegal_transition` | 409 | the tenant's current state does not allow this operation | `domain.ErrInvalidLifecycleTransition` (`account.go`), `ErrInvalidPlacementTransition` (`placement.go`), `ErrOffboardingRunNotOpen` (`offboarding.go`), mapped in `statusFor`. In the target these are raised by the broker after the API's 202 and reach the operator through command status (P-21, UX-001); in the in-process harness they would be synchronous |
| `version_conflict` | 409 | the record has changed since the version this request names | **no producer in either register.** The `expectedVersion` / `expectedTenantEpoch` / `expectedPolicyVersion` comparisons the catalogue names exist in no use case |
| `legal_hold_already_decided` | 409 | the legal hold on this offboarding run has already been decided | `domain.ErrLegalHoldAlreadyDecided` (`offboarding.go`), mapped in `statusFor` |
| `legal_hold_undecided` | 422 | the legal hold on this offboarding run has not been decided | `domain.ErrLegalHoldUndecided` (`offboarding.go`), mapped in `statusFor` |
| `tenant_not_found` | 404 | no such tenant | no producer: `application.ErrNotFound` is `not_admitted` on both mounted routes; a platform read would map it here |
| `membership_not_found` | 404 | no such membership | no producer: would be `application.ErrNotFound` from `MembershipRepository.Load` under an admitted scope |
| `run_not_found` | 404 | no such run | no producer; no run repository port exists yet |

`ErrInvalidEntitlement` is raised both for malformed input and for a
non-increasing policy version (§4.4); a mutating use case must compare the
expected version first so that staleness reaches a screen as
`version_conflict`, not `invalid_request`.

### 6.3 Never on the operator wire

| Sentinel | Seam it belongs to |
| --- | --- |
| `ErrInvalidReceipt`, `ErrReceiptKindMismatch`, `ErrReceiptScopeMismatch`, `ErrReceiptOutOfSequence` | Receipts are issued by the journal and consumed by the broker (ADR-0013 decisions 2, 7); an operator never posts one |
| `ErrNotInFrozenSet`, `ErrLegalHoldApplies`, `ErrAcknowledgementsOutstanding`, `ErrExportRunNotOpen` | Participant acknowledgements and run completion, FN-WRK-18A/B (DIA) |
| `ErrInvalidReservation`, `ErrFeatureNotEntitled`, `ErrQuotaExceeded`, `ErrReservationNotOpen`, `ErrReservationConflict` | `TenantUsagePort`, CMD-TEN-005/006 (DIA); surface through the business context's own route |
| `ErrInvalidHolding`, `ErrHoldingConflict` | CMD-TEN-017 holding registration and offboarding closure (DIA) |
| `ErrInvalidJournalEntry`, `ErrInvalidErasureEntry`, `ErrErasureRecordTombstoned`, `ErrInvalidProvisioningTransition`, `ErrInvalidAuthorityTransition` | Journal and erasure appends, provisioning steps and authority transfer inside the broker's transactions |
| `ErrServiceNotAllowlisted` | `AdmitService`, in-process; would collapse to `not_admitted` |

## 7. Screens

For the local operator console (ADR-0033 decision 4), which mounts this
context's `Routes()` through its Session stage (`stage_session.go`). Every
page acts only by issuing a request to a mounted `/v1` route; a screen whose
route is not mounted is specified here so that its verb set is derived once
from the table, and is not rendered until the route exists. Of the screens
below, only 7.0 exists. A verb that would be
refused is not offered; six disabled buttons is a worse screen than none.
No tenant identifier is rendered as a name, and none is ever typed. No
accessibility NFR exists (the families are AVL, CAP, CMP, CST, DAT, DEP, MED,
MNT, OBS, REC, SEC, TEN); design to it anyway: keyboard-reachable verbs,
visible focus, labelled controls, state never encoded by color alone.

### 7.0 Stage panel: Session (the tenant switcher) — exists

The Session stage (`test/localconsole/stage_session.go`) is this screen as
built; what follows describes it.

- **Reads**: the console's configured subjects and tenant candidates
  (`operator.go`) — a navigation list standing in for
  `session.memberships.list`; the list of bounded contexts the console seeds
  authority for (`stageContexts` in `stages.go`); the selection response.
- **Commands**: on every visit, `POST /v1/session/tenant-selections
  {tenantId, nonce, context}` for the tenant the operator chose and the
  bounded context the page's form names (`content` by default), with a nonce
  the page mints; console-local clear (`operator.go`). Picking an operator
  redirects here, so the switcher shows Tenant Management's answer for the
  choice just made.
- **Verbs by state** (wire outcomes, not aggregate states): no credential or
  no tenant → redirected to the operator page; credentialed → Ask Tenant
  Management for a chosen context, Change operator; admitted (200) → the
  lifecycle, membership and entitlement versions, decision time and grants
  are shown, and the page says the decision is reused for minutes, never for
  a session; refused → the status, code and copy are rendered on this page
  rather than on the refusal page, because here the refusal is the content.
- **Empty**: an admitted membership with no grants shows "An admitted
  membership with no grants can read nothing and change nothing."
- **Conflict**: not applicable; a stale decision is refused as
  `not_admitted` by the consuming route and the page re-runs the selection.
- **Refusal copy**: the console's shared copy keyed on the code
  (`refusalCopy` in `console.go`), beneath it the route's fixed message, and
  the sentence that every admission failure is this one answer: whether the
  membership is missing, the tenant suspended or the decision stale is in
  Tenant Management's log, not here.
- **Banner**: the console's acting header shows the subject and the tenant
  id in code font as identifiers; no aggregate carries a tenant display name
  (`TenantSummary`, `API_CATALOGUE.md`, is NEW with no schema).

### 7.1 TenantAccount — list ('Tenants by lifecycle') and detail

- **List reads**: opaque id, the fifteen-state Go lifecycle, `TenantEpoch`,
  `RecoveryAuthEpoch`, `MayAdmit`; `KernelLifecycle` beside it as 'what
  admission sees', never instead of it. No verb. No read route
  (`platform.tenants.list` is NEW on FN-API-01).
- **Detail verbs by state**: `active` → Request suspension (202
  'suspension requested; the tenant keeps serving until the start fence
  receipt'); `suspended` → Request reactivation (202), Request
  offboarding (202, SP-PD with reason); every other state → none.
- **Empty**: 'No such tenant.' **Conflict**: 'The tenant's lifecycle epoch
  has moved since you read it. Re-read; the screen shows the new state and
  offers only its verbs.' Never re-send with the new epoch automatically.
- **Refusal copy**: `illegal_transition` — 'The tenant is no longer in the
  state this action needs. Re-read; the receipt-gated steps between states
  are the broker's, not yours.'; `version_conflict` — 'This tenant changed
  since you read it.'; `not_admitted` — 'You may not act on this tenant.'

### 7.2 TenantMembership — list and detail

- **List reads**: subject, sorted grants, version, active. **Verb**: Grant
  membership (subject and at least one grant). No read route
  (`tenant.memberships.list` is NEW on FN-API-01; no list port here).
- **Detail verbs by state**: `active` → Change grants (an addition 200,
  a reduction 202 'accepted; takes effect at the receipt'), Revoke (202
  'revocation accepted; the membership stays active until the receipt');
  `revoked` → none. The code does not refuse `ChangeGrants` or a second
  `Revoke` on a revoked membership and would advance the version again; offering them would let an operator believe they did something.
  A use case must guard this; recorded for the owner.
- **Empty**: 'No memberships in this tenant. A tenant with no membership
  admits nobody.' **Conflict**: 'This membership changed since you read it
  (expectedVersion). Re-read; your unsent grant set is kept on screen.'
- **Refusal copy**: `invalid_request` — 'A membership must keep at least one
  grant; to remove all access, revoke it instead.'; `membership_not_found`
  — 'No such membership in this tenant.'

### 7.3 TenantPlacement — list and detail

- **Reads**: cell, region, state, epoch, target cell when fencing or
  migrating. **Detail verbs by state**: `settled` → Begin placement change
  (202 'move requested; the current cell keeps serving until the start
  fence'); `fencing`, `migrating`, `unknown` → none.
- **Conflict**: 'The placement epoch moved since you read it. Re-read; if a
  move is in flight the screen offers nothing.' **Refusal copy**:
  `illegal_transition` — 'A placement change is already in progress.'

### 7.4 EntitlementProfile — list and detail

- **Reads**: policy version, budget reference (never an amount), sorted
  features and quotas. **Detail verb**: Revise (version above current,
  budget, at least one non-zero quota; 200 increase / 202 reduction).
- **Conflict**: 'The policy version moved since you read it. Re-read.' Note
  for the use case owner: `Revise` raises `ErrInvalidEntitlement` for a
  non-increasing version, the same sentinel as malformed input; compare
  `expectedPolicyVersion` first so staleness is `version_conflict`.

### 7.5 TenantUsageReservation — list and detail

- Read-only by construction: id (`rsv_` grammar), feature, reserved and
  settled amounts, policy version, state. No verb in any state. **Empty**:
  'No reservations. Accepted work is reserved before it runs.'

### 7.6 TenantAuthorityBinding — list and detail

- Read-only: bounded context, writer, phase, authority epoch, incoming
  writer. No verb. **Empty**: 'No authority bindings. A context with no
  binding has no writer rather than any writer, and admission for it is
  refused.'

### 7.7 TenantDataHolding — list and detail

- Read-only: holding key (participant, location reference, purpose), phase,
  epochs at registration, retention reference, disposition, `MayHoldCopy`.
  No verb. **Empty**: 'No registered holdings. The registry entry must exist
  before any copy of the tenant's data does.'

### 7.8 RecoveryJournal — entries and entry

- Read-only, UX-002-safe by construction: `jrn_<sequence>`, kind, subject;
  a receipt shows its kind from the closed set of six. No verb.

### 7.9 TenantProvisioningRequest — list and detail

- **List verb**: Provision tenant (202 'provisioning requested; the
  tenant exists only when the bootstrap receipt completes it'; the tenant id
  is server-generated). **Detail**: no verb in any state — Reserve, Complete
  and Reject are the broker's. **Refusal copy**: `invalid_request` — 'A
  provisioning request needs a canonical sha256 request hash; the tenant
  identifier cannot be supplied.'

### 7.10 TenantExportRun — list and detail

- **List verb**: Start export run (159 via the export-start intent; 202
  'export requested'). The POST commits an intent and FN-WRK-18A creates the
  run later, so the list shows an 'accepted, run not yet created' entry
  keyed on command status, not an optimistic run. The code holds no guard
  tying an export to the account's lifecycle; ADR-0013 decision 1 names
  `suspended` as the state that admits export — the use case decides.
  **Detail**: no verb; acknowledgements and completion are participants'.

### 7.11 TenantErasureRecord — entries and entry

- Read-only: sequence, kind (legal-hold, deletion, recovery, tombstone),
  subject; tombstoned flag. No verb.

### 7.12 TenantOffboardingRun — list and detail

- **List**: no verb (the run is created by FN-WRK-18A). **Detail verbs by
  state**: `frozen, legal hold undecided` → Decide legal hold: none (202 'decision recorded as intent; erasure may proceed only after the
  erasure-start receipt'), Decide legal hold: applies (202 'nothing will be
  erased while the hold applies'); `frozen, decided` → none (a repeat is
  absorbed by the code and not offered; a different decision is
  `legal_hold_already_decided`); `completed`, `failed` → none.
- **Refusal copy**: `legal_hold_already_decided` — 'This run already
  carries a different legal-hold decision. Re-read to see which was
  recorded.'; `legal_hold_undecided` — 'Choose none or applies.';
  `illegal_transition` — 'This run is closed and takes no further
  decisions.'

## 8. What is harness-only and why

No route is harness-only: both mounted routes are served by a BOM row. The
harness-only material is not a route:

1. **The seed** (`test/localconsole/admission.go`). `InProcessAdmission` and
   `MemoryStore` are the context's own adapters and are not harness-only;
   what the harness adds is the liberty of writing records into the store at
   start, because no provisioning or membership use case exists. Per
   configured tenant: an active account eligible for one region, a placement
   in the console's cell inside it, an entitlement profile naming one
   feature and one budget policy, an authority binding for every bounded
   context in `stageContexts` held by the writer `localconsole`, and one
   membership per configured subject carrying `tenanttest.FullGrants`, or
   only the `:read` grants when the subject's name contains "reader". The
   file says what this means: what an operator can do in the console is
   never what a tenant can do on the platform.
2. **One admission source per bounded context** (`admissions.For`), so the
   tenant an operator is admitted to is the same tenant at every stage and
   the authority binding read is the stage's own.
3. **The configured tenant list** (`operator.go`) standing in for
   `session.memberships.list` (§5.2).
4. **The decision route is not mounted by the console.** Its other stages
   reach the use case in process, which is the same answer without the hop;
   `InternalRoutes()` is exercised by the adapter's tests.

None of this is a target surface or gate evidence; the console refuses to
start with `AWS_LAMBDA_FUNCTION_NAME`, `AWS_EXECUTION_ENV` or
`AWS_LAMBDA_RUNTIME_API` set (ADR-0033 enforcement). The paired fixtures
through both routes exist in `tenant_isolation_test.go` (§2.1), on top of
the application-level `TestTenantIsolationAdmissionRefusesARecordFromAnotherScope`
(`admission_test.go`).

## 9. What this does not decide

- **Grants.** `tenant:memberships:admin` and `platform:tenants:*` are
  documented and undeclared. Declaring them is WP-0.3's, with a named owner;
  G0 evidence row 5 is `No`.
- **The decision route's bounded context.** The consumer sends `subject`
  and `tenant` only; `resolve` requires a nonce and a bounded context, and
  the adapter takes both from the `AdmissionSource` it was built with. Over
  HTTP that means one listener answers for one bounded context, and a
  consumer asking about another would be answered against the wrong
  authority binding. Carrying the context on the wire is a change to the v1
  contract and to Content's client, which is Content's authority.
- **A platform-scope admission path.** None exists; until it does no
  `/v1/platform/...` route here can be reached by anyone.
- **`session.memberships.list`.** Needs a list-by-subject port or the DATA-15
  projection; neither is designed here. `Routes()` deliberately does not
  mount it, so it is a 404 and not a promise.
- **Which states offer an export**, and **which operation moves
  `suspended → offboarding_requested`**: flagged in §4.1 and §7.10.
- **`version_conflict`.** Reserved with no producer until a mutating use case
  compares an expected version or epoch.
- **Whether a bootstrap client should ever receive epochs and placement**
  in the selection response. The adapter withholds them today; the catalogue
  owner decides the `TenantSelectionResult` schema.
- **Document-code divergences, reported not resolved**: DIA §4 has
  `holding_receipt_pending` (also ADR-0013 decision 1); the Go lifecycle does
  not, and `Activate` goes straight to `active`. DIA provisioning states are
  `prospective_id_pending → id_receipt_pending → tenant_committed`; Go has
  `requested → reserved → completed` plus `rejected`. DIA §3 names
  `TenantSecurityRecoveryRecord`; Go has `RecoveryJournal`. CMD-TEN-021 lists
  eight intent classes; Go has six receipt kinds. The v1 contract's
  `lifecycle` enum has four values against fifteen Go states.
  `CodeServiceNotAllowlised` is misspelled as an identifier.
- **The §8.3 SPA**, its toolchain and information architecture (ADR-0033
  decision 5). These documents are what it is built from; they are not it.
- **The `ChangeGrants`/`Revoke`-on-revoked quirk** (§7.2): a use-case guard
  or a domain change, the owner's call.

Report of evidence, not progress: the journeys with an aggregate, a route
and paired isolation fixtures behind them are the two admission routes;
every other journey has an aggregate and no route; the evidence missing is a
mutating use case with a `Save` port and outbox, declared grants, contract
schemas and a platform-scope admission path.
