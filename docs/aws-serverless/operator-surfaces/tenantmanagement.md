# Tenant Management operator surface

Status: Proposed

Last reviewed: 2026-09-24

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
`adapters/` directory holding two inbound HTTP handlers
(`adapters/inbound/{handler.go,administration.go,problem.go,response.go}`),
the in-process admission source (`adapters/inbound/admission.go`) and an
in-memory store for the six read-only ports and the two administration ports
(`adapters/outbound/memory.go`). It has no `cmd/` deployable, no outbox and
no domain event, and one contract in code,
`contracts/tenant-admission.v1.json`.

The application exposes two use cases. `admission.go` holds `AdmitActor` and
`AdmitService`, both read-only; `administration.go` holds
`AdministrationService`, which reads across tenants and writes the account
lifecycle and memberships under compare-and-set. They are separate because
they serve different principals and therefore carry different refusal
vocabularies: admission collapses every failure onto one answer so that a
caller cannot learn which tenants exist, while administration answers a
platform principal who can already list them and is told which record was
missing or which version moved.

Everything below is proportioned to that. Seven routes are mounted across
three families — the bootstrap selection, the internal decision route, and
the platform administration family — and of the eleven target operations
`docs/current-platform/ROUTE_TO_OPERATION_DISPOSITION.md` §5.10 lists, four
are now served and the rest are owed and recorded with what each lacks.

## 2. Authoritative sources

| File | Authoritative for |
| --- | --- |
| `internal/tenantmanagement/domain/account.go` | The tenant lifecycle: fifteen states plus the zero value, every transition, the receipt gates, `MayAdmit`, the lossy `KernelLifecycle` projection |
| `internal/tenantmanagement/domain/membership.go` | Who belongs: `GrantMembership`, `ChangeGrants`, `Revoke`, `Binds`, the monotonic version |
| `internal/tenantmanagement/domain/placement.go`, `entitlement.go`, `reservation.go`, `authority.go`, `holding.go`, `journal.go`, `provisioning.go`, `offboarding.go`, `vocabulary.go` | The other ten aggregates, the receipt vocabulary, the 36 untyped sentinels prefixed `tenantmanagement:` |
| `internal/tenantmanagement/application/admission.go` | `AdmitActor`, `AdmitService`, `resolve`, `requireScope`, the six read-only ports and the clock, `MaxNonceLength` |
| `internal/tenantmanagement/application/administration.go` | `AdministrationService`, the operator lifecycle step table (`lifecycleStepTable`, `StepsFrom`, `StepReaches`, `ParseLifecycleStep`), the two administration ports, `DefaultPageLimit`/`MaxPageLimit`, and the read projections |
| `internal/tenantmanagement/application/errors.go` | The sixteen application `Code` constants and their `&Error{Code}` sentinels |
| `internal/sharedkernel/tenantcontext.go`, `grants.go`, `scope.go` | `AdmissionDecision`, `Principal`, the system allowlist, `NewTenantContext`, `NewSystemTenantContext`, `GrantSet`, `PlatformScope` (scope.go) |
| `internal/platform/httpauth/principal.go`, `tenant.go` | `PrincipalSource`, `AdmissionSource` (principal.go), the two collapsed refusals `unauthenticated` and `not_admitted` with fixed messages (tenant.go) |
| `contracts/tenant-admission.v1.json` | The closed decision contract |
| `internal/tenantmanagement/adapters/inbound/handler.go` | `Routes()` (the bootstrap family: the selection), `InternalRoutes()` (the decision route), `SessionTenantSelectionsPath`, `InternalTenantAdmissionsPath`, the bounded decoder, `verifiedPrincipal`, `relayable` |
| `internal/tenantmanagement/adapters/inbound/administration.go` | The platform administration family: `AdministrationHandler`, `AdministrationContextSource`, the four route constants, and the two recorded divergences from the catalogue (200 for every membership change; 202 with no command status URL) |
| `internal/tenantmanagement/adapters/inbound/problem.go` | The closed refusal register, its reserved entries, `refuseWith`, `statusFor`; `TestRefusalSetIsClosed` holds the adapter to it. `causeFor` and `domainRefusals`, which name the 36 untyped domain sentinels by identity for the log; `TestEveryDomainRefusalIsRenderedByName` holds the list to the domain |
| `internal/platform/httpjson` | The bounded strict decoder `decodeStrict` calls, the response headers both families write, the logged-cause rendering and the page-limit parser every adapter shares |
| `internal/tenantmanagement/adapters/inbound/response.go` | `selectionResponse` (what a browser receives) and `decisionResponse` (the v1 contract field for field) |
| `internal/tenantmanagement/adapters/inbound/admission.go` | `InProcessAdmission`: the use case as an `httpauth.AdmissionSource`, bound to one bounded context at construction, minting the nonce per call |
| `internal/tenantmanagement/adapters/inbound/tenant_isolation_test.go` | The paired fixtures through both routes |
| `internal/tenantmanagement/adapters/outbound/memory.go` | `MemoryStore`: the six read-only ports and the two administration ports over the same records, with `Put*` methods a composition root seeds through |
| `internal/content/adapters/outbound/admission.go` | The consumer's side of the v1 contract: `GET` with `subject` and `tenant` as query parameters, deny on anything but 200 |
| `internal/content/adapters/inbound/{handler.go,problem.go,response.go}` | The route-shape and refusal-set precedent every adapter follows (ADR-0033 decision 2) |
| `test/localconsole/stage_admin.go` | The administration page: the verbs it offers are `application.StepsFrom`, and the platform context it acts under is a borrowed service identity it labels as one |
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
- The adapter's package comment and `response.go` first named BOM FN-API-03
  for the selection route. The BOM gives FN-API-03 to `content-api`; the
  catalogue places `session.tenant.select` on FN-API-10 `session-api` with
  FN-API-11, and the comments now say FN-API-10.
- The platform administration family exists and five of the register's
  reserved codes now have producers. `AdministrationService`
  (`application/administration.go`) and `AdministrationHandler`
  (`adapters/inbound/administration.go`) serve `platform.tenants.list`,
  `platform.tenants.get`, `tenants.lifecycle.change` and
  `tenants.memberships.change`, plus a memberships listing the catalogue
  puts on FN-API-01. `illegal_transition`, `version_conflict`,
  `tenant_not_found` and `membership_not_found` carry the meanings they were
  reserved with; `membership_exists` is newly allocated. They are answered on
  the platform family only: on the two admission routes an absent record
  stays one flat 403.
- The guard §7.2 recorded as owed is closed. `ChangeGrants` and a second
  `Revoke` on a revoked membership are refused by the use case as
  `illegal_transition`, so an operator is never told they changed something
  that was already gone. The aggregate still permits both; the guard is the
  use case's, and `TestMembershipCommandsRefuseARevokedMembership` pins it.
- The context has `Save` and `Create` ports now, on the account and the
  membership only, both compare-and-set. It still has no outbox and no
  domain event: P-15 is owed, not satisfied, and no command here publishes a
  fact.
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
| Tenant administrator (`tenant:memberships:admin`) | **Still nothing in code.** No `sk.Grant` constant exists in this context; the string appears only in documents (`TENANT_ACCESS_IMPLEMENTATION_PLAN.md`, `API_CATALOGUE.md`, DIA) and is absent from `tenanttest.FullGrants` (`sharedkernel/tenanttest/paired.go`). A membership could carry the string — `GrantSet` accepts any non-empty name — but no use case reads it | `tenants.memberships.change` exists as a use case and a route, but **not for this actor**: it is served on the platform family under a platform-scope system context, not on a tenant-member route under this grant. Declaring the grant, and moving the operation to a tenant-member route behind it, is WP-0.3's with a named owner (G0 evidence row 5 is `No`, `docs/gates/G0.md`). It still has no outbox: P-15 is owed |
| Platform operator (`platform:tenants:read/admin/place/export/offboard`) | **Still nothing in code.** `sk.PlatformScope` exists (`scope.go`) but no constructor derives a platform-scoped context from a *principal*; `AdmitActor` yields only `TenantScope(requested)` (`vocabulary.go`), and a `platform` assertion is not in the tenant-id grammar. None of the five grant strings is declared | The `/v1/platform/tenants/...` family is mounted and reachable only where a composition root hands `AdministrationHandler` an `AdministrationContextSource`; with none wired, which is every deployable's default, it refuses every request as `not_admitted`. The one implementation is the local console, which borrows `sk.ServiceReconciler` (§8). Authority there is the platform system context itself and nothing finer: the family enforces no grant because none exists to enforce |
| System service (class S) | `AdmitService`: `ServiceAllowlist.Allows` (`admission.go`) and the kernel allowlist — outbox-relay, scheduler, reconciler, retention-sweeper (`tenantcontext.go`). No membership, no grants (`HasGrant` always false, `tenantcontext.go`). Under `PlatformScope` the kernel mints the context directly, with no tenant record consulted, which is what `AdministrationContextSource` yields | The one command family the allowlist row names, in-process only: `AdmitService` returns `sk.TenantContext`, not a wire type (DDD-003), with no contract, so there is no route. Downstream it is wider than intent: Content's `scopeFor` skips the grant check for a system context and says narrowing it to a command family is not yet implemented (`content/application/service.go`) |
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
167-168); requested → reserved (`ReserveTenantId`, 214, only on the DATA-16
ledger's standing for that identifier, and only when the ledger has never
reserved it: a live or tombstoned identifier is `ErrTenantIdNotReusable`,
ADR-0013 clause 8); reserved → completed
(`Complete`, 231, `TENANT_BOOTSTRAP` receipt); requested or reserved →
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
tombstoned takes nothing (`ErrErasureRecordTombstoned`). The open record is
the DATA-16 never-reuse reservation, created once by the bootstrap
transaction, and the tombstone is appended once by the terminal
transaction with the account's terminal state; neither is ever updated or
deleted (`internal/tenantmanagement/adapters/outbound/ledger.go`). **No
operator verb.**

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

Three families. The bootstrap family is `Routes()` and the decision route is
`InternalRoutes()`, both on `Handler` and both mapping onto `AdmitActor`; the
platform administration family is `PlatformRoutes()` on
`AdministrationHandler` and maps onto `AdministrationService`. A composition
root mounts each on its own listener: the bootstrap family behind the edge,
the decision route on loopback, the platform family on the platform
operator's listener. Refusals follow §6.

| Operation | Method and path | Use case | Grant | Success | Request | Response | BOM |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `session.tenant.select` | `POST /v1/session/tenant-selections` | `AdmitActor` — the verification half of DIA; the token-issuing half (ADR-0006) does not exist here | none: bootstrap class B (`TENANT_ACCESS_IMPLEMENTATION_PLAN.md`); the caller is a verified `sk.Principal` with a non-blank subject and nothing more (`verifiedPrincipal`) | `200` | body `tenantId` (candidate; `ParseRequestedTenant`), `nonce` (non-blank, at most `MaxNonceLength` = 64), `context` (bounded context slug, `ParseBoundedContext`); strict, bounded to 16 KiB by default; principal never in the body; `AssertedCell` from `Principal.Placement` as observed by the runtime. The decision is run through `sk.NewTenantContext` at this transport's clock and asserted against the tenant asked for (`relayable`) before it is answered | `tenantId, subject, lifecycle, membershipVersion, entitlementVersion, decidedAt, grants[]` (`selectionResponse`; grants sorted). Epochs and placement are withheld from a browser | FN-API-10 `session-api` (+ FN-API-11 verification, in-process in the harness) |
| admission decision (no DIA §6 operation id; the port of `ROUTE_TO_OPERATION_DISPOSITION.md`) | `GET /v1/internal/tenant-admissions?subject=&tenant=` (`InternalTenantAdmissionsPath`), which the consumer reaches at the URL its configuration names (`cmd/content-editorial-api/main.go` `TENANT_ADMISSION_ENDPOINT`) | the `AdmissionSource` the handler was built with — `InProcessAdmission` over `AdmitActor` in the harness | none: SP-INT, IAM SigV4 between deployables (`API_CATALOGUE.md`); the route trusts its private listener for the principal | `200` | query `subject` (non-blank, at most 200 characters, the contract's bound), `tenant` (`ParseRequestedTenant`), both parsed before any port is consulted. The context and the nonce `resolve` requires come from the source, not the wire | the closed v1 contract, ten fields, `additionalProperties: false` (`decisionResponse`); a decision the kernel would refuse is answered as one 403, never relayed (`relayable`) | FN-API-11 `tenant-admission-api` |

#### The platform administration family

Served by `AdministrationHandler` (`adapters/inbound/administration.go`).
Every route first verifies the principal, then asks the
`AdministrationContextSource` a composition root wired, then checks that what
came back is a system context in the platform scope; each step refuses on its
own and none trusts the one before it. With no source wired the whole family
answers `not_admitted`. No grant is enforced, because none is declared (§3).

| Operation | Method and path | Use case | Grant | Success | Request | Response | Deployable |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `platform.tenants.list` | `GET /v1/platform/tenants?limit=&cursor=` (`PlatformTenantsPath`) | `ListTenants` | none declared | `200` | `limit` clamped to `DefaultPageLimit` = 25 / `MaxPageLimit` = 100 by the service, never by the port; a non-numeric limit is the default and not a refusal | `items[]` of `accountResponse` (`tenantId, state, kernelLifecycle, mayAdmit, tenantEpoch, recoveryAuthEpoch, lastReceiptSequence, regions[]`), `nextCursor` | **None allocated.** The catalogue puts the read on FN-API-01 `query-api`, marked NEW |
| `platform.tenants.get` | `GET /v1/platform/tenants/{tenantId}` (`PlatformTenantPath`) | `GetTenant` | none declared | `200` | the path tenant, parsed by `ParseRequestedTenant` before any port is read | `tenantDetailResponse`: the account, `placement` and `entitlements` as nullable objects (an account in provisioning legitimately has neither, and `null` says absent where a zero object would say "placed in the empty cell"), and `steps[]` of `{step, reaches}` from `StepsFrom` | **None allocated**; FN-API-01, NEW |
| `tenants.lifecycle.change` | `POST /v1/platform/tenants/{tenantId}/lifecycle` (`PlatformTenantLifecyclePath`) | `ChangeLifecycle` | none declared | `202` | body `step` (one row of the operator step table), `expectedTenantEpoch`, `reason` (non-blank, at most 500 characters); strict, bounded, unknown field refused | `accountResponse` carrying the state the aggregate actually reached — `lifecycle_start_receipt_pending`, `reactivating` or `offboarding_requested`, never `suspended` | **None allocated** |
| `tenants.memberships.change` | `POST /v1/platform/tenants/{tenantId}/memberships` (`PlatformTenantMembershipsPath`) | `GrantMembership`, `ChangeGrants`, `RevokeMembership` | none declared | `200` | body `change` (`grant` \| `change_grants` \| `revoke`), `subject`, `grants[]`, `expectedVersion` (not read for `grant`). `change` is explicit so a client cannot revoke by sending an empty grant list | `membershipResponse` (`tenantId, subject, grants[], version, active`) | **None allocated**; the catalogue puts this on a tenant-member route (§5.3) |
| memberships listing (no catalogue operation id; `tenant.memberships.list` is the nearest) | `GET /v1/platform/tenants/{tenantId}/memberships?limit=&cursor=` | `ListMemberships` | none declared | `200` | as the accounts listing; the account is read first, so a listing for a tenant that does not exist is `tenant_not_found` and not an empty page — an empty page means the tenant admits nobody, which is a different fact | `items[]` of `membershipResponse`, `nextCursor` | **None allocated**; FN-API-01, NEW |

No schema exists under `contracts/` for any of these. They are Proposed wire
types, separate from the application's own summaries (DDD-003, P-14), and no
client may decode them strictly until one does.

Two divergences from the catalogue are deliberate and recorded rather than
hidden in the adapter:

1. **A membership change answers 200 whether it adds or reduces.** The
   catalogue and ADR-0013 decision 2 say 202 for a reduction, because the
   loss of access is fenced by a receipt. This slice has no lane that issues
   one, so a 202 would promise a fence that is never applied. When the
   receipt lane exists, the status changes and this row is what changes with
   it.
2. **A lifecycle change answers 202 with no command status URL.** The 202 is
   honest — the transition genuinely does not complete without the broker's
   receipt — but `commands.get` (UX-001) has no producer here, so the answer
   carries the state the aggregate reached and nothing to poll.

The `reason` a lifecycle command carries is required and not stored: no field
on `TenantAccount` holds it and no journal entry is written here. It is
refused when blank so that a client written against the catalogue is not
silently accepted while sending nothing.

The `TenantSelection` and `TenantSelectionResult` schemas the catalogue names
(`API_CATALOGUE.md`, `contracts/paths/session.yaml`) do not exist under
`contracts/`; the request and response field sets above are Proposed wire
types, separate from `sk.AdmissionDecision` (DDD-003, P-14), not a contract.

### 5.2 Owed by DIA §6 and the disposition, not mountable

Each row names the domain method that would back it and what is missing.
None has a use case, a `Save` port, an outbox (P-15), a declared grant
constant or a contract schema; the platform rows also lack a platform-scope
admission path for a human principal (§3). The four operations §5.1 now
serves are struck from this table; what is still owed for them — a declared
grant, a deployable, an outbox, a contract schema, a receipt lane and a
command-status route — is recorded in §5.1 and §9 rather than here.

| Operation (catalogue line) | Path and status | Grant (documents only) | Domain method | Screen |
| --- | --- | --- | --- | --- |
| `session.memberships.list` | `GET /v1/session/memberships` → 200 | none, class B | **none**: `MembershipRepository.Load` takes `(scope, subject)` (`admission.go`); no list-by-subject port, no DATA-15 projection | stage panel reads configuration instead (§8) |
| `tenant.get` | `GET /v1/tenant` → 200 | `tenant:read` | read served by FN-API-01 `query-api`, marked NEW; no tenant-member port here. The same facts are readable on the platform family (§5.1), which is a different actor |
| `tenants.memberships.change` as a **tenant-member** route | `POST /v1/tenant/memberships` → 200 add / 202 reduction; `expectedVersion` | `tenant:memberships:admin` | served on the platform family instead (§5.1); moving it behind a tenant-member grant needs that grant declared (WP-0.3) and a receipt lane for the 202 | membership list and detail |
| `tenants.provision` | `POST /v1/platform/tenants` → 202 | `platform:tenants:admin` | `RequestProvisioning`: gated on a `TENANT_BOOTSTRAP` receipt, and no lane issues one | provisioning list |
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

### 6.1 Shipped: reachable through the mounted routes

Reproduced from the `refusals` register in `problem.go`; `statusFor` is the
mapping. One register serves all three families, because the vocabulary is
the context's; which codes a family can answer with is the family's.

| Code | Status | Message | From |
| --- | --- | --- | --- |
| `unauthenticated` | 401 | the request carries no verified principal | `httpauth.ErrNoVerifiedPrincipal`; `application.ErrUnverifiedPrincipal` (a principal the verifier did not mark verified, a blank subject, or a decision-route query with no `subject`); `sk.ErrPrincipalUnverified` |
| `not_admitted` | 403 | the principal is not admitted to this tenant | `application.ErrNotAMember`, `ErrTenantNotAdmissible`, `ErrWrongCell`, `ErrResidencyViolation`, `ErrScopeMismatch`, `ErrNotFound` (any `Load`, `requireScope` — collapsed, not 404, because the lookup precedes any admitted scope and a 404 would be a tenant-existence oracle), `ErrServiceNotAllowlisted`; every kernel refusal `relayable` meets when it rebuilds the context: `sk.ErrAdmissionDenied`, `ErrTenantSuspended`, `ErrMembershipStale`, `ErrPlacementMismatch`, `ErrAdmissionStale`, `ErrScopeMismatch`, `ErrSystemActorForbidden` |
| `invalid_request` | 400 | the request is not a valid tenant management command | `application.ErrMalformedRequest` (a blank or over-long nonce; a decision-route subject over 200 characters), `domain.ErrInvalidRequestedTenant`, `domain.ErrInvalidBoundedContext` (the selection's `context` field), and the other domain `ErrInvalid*` sentinels (`ErrInvalidMembership`, `ErrInvalidEntitlement`, `ErrInvalidPlacement`, `ErrInvalidRegion`, `ErrInvalidResidency`, `ErrInvalidWriterId`, `ErrInvalidProvisioningRequest`, `ErrInvalidExportRun`, `ErrInvalidOffboardingRun`), mapped now although no mounted route produces them |
| `invalid_request_body` | 400, 413 over the bound | the request body could not be read as this operation's contract | the adapter's strict bounded decoder: malformed JSON, an unknown field, a second document; POST only |
| `internal_error` | 500 | the request could not be completed | `application.ErrMissingPort`; any port error passed through unwrapped; a code outside the register, which `refuseWith` answers as this rather than inventing a message |

The flatness of `not_admitted` is deliberate on the two admission routes:
which check refused tells an unauthorized caller which tenants exist or which
it belongs to. A screen cannot build 'you lack this grant' from a 403;
capability-shaped UI comes from the `grants[]` the selection returned. On
those routes `application.ErrNotFound` therefore collapses to this 403 and
never to a 404.

On the platform administration family it is also what
`ErrNotPlatformScoped` answers as, which is every refusal of the seam: an
unwired context source, a source that errored, and a source that yielded
anything but a system context in the platform scope.

#### Answered on the platform administration family only

These five carry the meanings they were reserved with in the register; the
family in §5.1 is their producer. They are 404 and 409 rather than one flat
403 because the caller already holds a platform-scope context and can list
every tenant: withholding which record was missing would hide their typo and
reveal nothing.

| Code | Status | Message | From |
| --- | --- | --- | --- |
| `tenant_not_found` | 404 | no such tenant | `application.ErrTenantNotFound` — `AccountAdministration.Load` answered `ErrNotFound`, or a save found no account |
| `membership_not_found` | 404 | no such membership | `application.ErrMembershipNotFound` — `MembershipAdministration.Load` answered `ErrNotFound` under an existing tenant |
| `membership_exists` | 409 | this subject already has a membership in this tenant | `application.ErrMembershipExists` — a second `grant` for one subject, which would restart the version at 1 and un-fence every context issued against the first |
| `version_conflict` | 409 | the record has changed since the version this request names | `application.ErrVersionConflict` — `expectedTenantEpoch` or `expectedVersion` is not the record's current one. Compared in the use case *before* the aggregate is asked to transition, and again in the port under its own lock, so staleness never reaches a screen dressed as a malformed request |
| `illegal_transition` | 409 | the tenant's current state does not allow this operation | `application.ErrIllegalTransition` — the lifecycle left the state the step is legal from, or the membership is revoked. The second is the guard §7.2 recorded as owed, and it is the use case's: the aggregate permits `ChangeGrants` and a second `Revoke` on a revoked membership and would advance the version each time |

### 6.2 Reserved: allocated in the register for the owed routes, reachable through none today

These entries carry `Reserved: true` in `problem.go`, so a code is allocated
once and never re-used with another meaning. Their messages are the code's.
`TestRefusalCodeProducers` holds the adapter to exactly this list: every
other code in the register is reachable from some error or raised by a
handler, and a code nothing can produce is either a spelling mistake or a
promise.

| Code | Status | Message | From |
| --- | --- | --- | --- |
| `legal_hold_already_decided` | 409 | the legal hold on this offboarding run has already been decided | `domain.ErrLegalHoldAlreadyDecided` (`offboarding.go`), mapped in `statusFor` but reachable through no route: no offboarding-decision use case exists |
| `legal_hold_undecided` | 422 | the legal hold on this offboarding run has not been decided | `domain.ErrLegalHoldUndecided` (`offboarding.go`), same |
| `run_not_found` | 404 | no such run | **no producer at all**; no run repository port exists in this context |

`illegal_transition` also carries `domain.ErrInvalidLifecycleTransition`
(`account.go`), `ErrInvalidPlacementTransition` (`placement.go`) and
`ErrOffboardingRunNotOpen` (`offboarding.go`) through `statusFor`. In the
target those are raised by the broker after the API's 202 and reach the
operator through command status (P-21, UX-001); the administration family's
own producer is the use-case guard in §6.1, which is synchronous.

`ErrInvalidEntitlement` is raised both for malformed input and for a
non-increasing policy version (§4.4); when a revision use case exists it must
compare the expected version first so that staleness reaches a screen as
`version_conflict`, not `invalid_request` — the pattern
`ChangeLifecycle` and the two membership commands already follow.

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
below, 7.0, 7.1 and 7.2 exist; 7.3 and 7.4 exist as the read-only panels of
7.1; the rest do not. A verb that would be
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

### 7.1 TenantAccount — list ('Tenants') and detail — exists

The Administration stage (`test/localconsole/stage_admin.go`) is this screen
as built; what follows describes it. Both pages are the platform family of
§5.1 and need no tenant selection — they list every tenant — so, unlike a
tenant-scoped stage, only the operator has to be chosen.

- **List reads**: `GET /v1/platform/tenants`. Opaque id, the fifteen-state Go
  lifecycle, `TenantEpoch`, `RecoveryAuthEpoch`, `LastReceiptSequence`,
  `MayAdmit`, residency; `KernelLifecycle` in its own column as 'what
  admission sees', never instead of the domain state. For a healthy tenant
  the two spell the same word; they diverge where it matters, and a
  suspending tenant reads `suspending` to an operator and `suspended` to
  admission. No verb on the list.
- **Detail reads**: `GET /v1/platform/tenants/{tenantId}` and the memberships
  listing. The account, the placement and entitlement panels of 7.3 and 7.4
  read-only, the memberships of 7.2, and the verbs.
- **Detail verbs by state**: exactly `steps[]`, which is
  `application.StepsFrom` filtered by the current state and nothing the
  console keeps: `active` → Request suspension; `suspended` → Request
  reactivation, Request offboarding; every other state → none. Each form
  carries the `expectedTenantEpoch` the page was drawn with and a required
  reason, and names the state the step reaches, which is the waiting state
  and never the destination.
- **Empty**: a state with no operator step shows 'This tenant's state offers
  an operator no step' and says why — the transitions out of it consume a
  receipt or are a worker's. **Conflict**: `version_conflict`, keyed on the
  code, telling the operator to reload; the page never re-sends with the new
  epoch.
- **Refusal copy**: the stage's `RefusalCopy()`, keyed on the code
  (`illegal_transition`, `version_conflict`, `tenant_not_found`,
  `membership_not_found`, `membership_exists`, `invalid_request`,
  `not_admitted`), with the route's fixed message beneath it.
- **Honesty banner**: the list carries a `harness-only` panel saying the page
  acts under a borrowed service identity, because no platform principal
  exists (§8).

### 7.2 TenantMembership — list and detail — exists

Built as a section of the tenant detail page rather than as its own screen: a
membership is read and changed in the context of the tenant it belongs to,
and a separate page would mean carrying a tenant identifier between two
screens for no gain.

- **List reads**: `GET /v1/platform/tenants/{tenantId}/memberships`. Subject,
  sorted grants, version, active.
- **Verbs by state**: `active` → Change grants, Revoke, both carrying the
  `expectedVersion` the page was drawn with; `revoked` → none, and the page
  says why. The guard this section previously recorded as owed is closed:
  `ChangeGrants` and a second `Revoke` on a revoked membership are refused as
  `illegal_transition` by the use case, so an operator is never told they
  changed something that was already gone. Both changes answer 200, not the
  catalogue's 202 for a reduction (§5.1 divergence 1).
- **Grant**: a form at the foot of the page, subject plus checkboxes for the
  grants in `tenanttest.FullGrants`. A grant is chosen and never typed; a
  grant the console does not know cannot be granted from the page, which is
  the register doing its job. A second grant for one subject is
  `membership_exists`.
- **Empty**: 'No memberships in this tenant. A tenant with no membership
  admits nobody.' **Conflict**: `version_conflict`, keyed on the code.
- **Refusal copy**: `invalid_request` — a membership keeps at least one
  grant; to remove all access, revoke instead. Sending no grants is refused
  by the route, not by the page: the page does not decide that on the route's
  behalf.

### 7.3 TenantPlacement — read-only panel of 7.1 — exists

- **Reads**: cell, region, state, epoch, target cell when fencing or
  migrating; an absent placement is reported as absent and does not fail the
  read, because an account in provisioning legitimately has none. **No verb
  in any state**: `BeginPlacementChange` is gated on a placement start fence
  receipt and this slice has no lane that issues one, so the panel says so
  rather than offering a button. The verbs below are what the screen would
  offer when that lane exists.
- **Would-be detail verbs by state**: `settled` → Begin placement change
  (202 'move requested; the current cell keeps serving until the start
  fence'); `fencing`, `migrating`, `unknown` → none.
- **Conflict**: 'The placement epoch moved since you read it. Re-read; if a
  move is in flight the screen offers nothing.' **Refusal copy**:
  `illegal_transition` — 'A placement change is already in progress.'

### 7.4 EntitlementProfile — read-only panel of 7.1 — exists

- **Reads**: policy version, budget reference (never an amount), sorted
  features and quotas; an absent profile is reported as absent. **No verb**:
  `Revise` has no use case. The verb below is what the screen would offer
  when one exists.
- **Would-be detail verb**: Revise (version above current,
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

No route is harness-only. The two admission routes are served by a BOM row;
the five platform administration routes are served by none, which is a
different problem and is recorded in §5.1 and §9, not here. The harness-only
material is not a route:

0. **The borrowed platform identity** (`test/localconsole/stage_admin.go`).
   No platform principal exists: `httpauth` derives tenant contexts only, and
   the kernel's sole platform-scoped constructor takes an allowlisted
   `SystemService`. The stage therefore implements
   `AdministrationContextSource` by minting one context for
   `sk.ServiceReconciler` — the one allowlisted service whose job is to read
   and repair tenant control records — and the page says so in a labelled
   panel rather than letting an operator believe they hold platform
   authority. The operator's own credential is still verified by the adapter
   before the seam is asked, and the seam refuses an unverified principal
   again rather than trust that order. Allocating a real identity is the
   owner's (§9).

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
  G0 evidence row 5 is `No`. Until they exist the platform administration
  family enforces authority at one granularity — a system context in the
  platform scope — and cannot tell a reader from an administrator.
- **Who the platform administration family belongs to.** No BOM row carries
  it. The catalogue puts its reads on FN-API-01 `query-api` (NEW) and leaves
  its commands unhomed; a separate platform tenant-administration deployable,
  with its own role and its own reach into DATA-11, is the technology
  architect's to allocate. The routes exist so a screen can be built and
  reviewed before that allocation, not instead of it.
- **A platform principal.** The console borrows a service identity (§8).
  Whether tenant administration gets a `SystemService` of its own, or the
  kernel grows a constructor for a human platform operator, is a
  shared-kernel change with its own review.
- **The outbox.** `ChangeLifecycle`, `GrantMembership`, `ChangeGrants` and
  `RevokeMembership` write a record and publish nothing. Tenant Management
  declares no domain event type, so there is no fact to publish and P-15 is
  owed. Every consumer of a lifecycle or membership change learns of it by
  asking admission again, which is correct for admission and is not a
  substitute for an event.
- **The receipt lane.** Four lifecycle transitions and one placement
  transition consume a `SecurityReceipt` that `RecoveryJournal.IssueReceipt`
  produces. Nothing in this slice issues one, so every lifecycle path stops
  at its first waiting state. That is why the page offers three steps and not
  fifteen, and why a membership reduction answers 200.
- **The index the accounts listing reads.** `AccountAdministration.List` is a
  platform-scope read across tenant-leading partitions. In the proposed
  DynamoDB store that is an index read, not a scan; which index and what its
  key is has no DATA row and is the data architect's.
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
