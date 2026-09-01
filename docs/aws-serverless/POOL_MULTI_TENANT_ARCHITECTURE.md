# Pool Multi-Tenant Architecture

Status: Proposed pooled-tenancy baseline; implementation requires Gate G0 and
the tenant-isolation gates in this document

Last reviewed: 2026-09-01

This document makes multi-tenancy explicit for the proposed Go/AWS platform.
It selects a **pool model** for the initial product: tenants share the edge,
compute, context-owned DynamoDB tables, event plane, and environment S3 buckets.
It does not claim hard physical isolation. Correctness depends on trusted tenant
context, scope-first application ports, tenant-prefixed storage and messaging,
quotas, negative tests, operational evidence, and a measured pool-to-cell/silo
escape path.

The current Node.js/MongoDB platform remains authoritative until each bounded
context and tenant cohort passes its signed cutover gate. This architecture is
pre-G0; it neither provisions AWS nor authorizes migration or a second writer.

## 1. Decision, workload, and assumptions

### Selected model

- One pooled **cell** per environment and Region initially, identified as
  `cell-01`. A cell is the tenant business-data-plane fault, capacity,
  data-residency, and deployment unit containing shared application, data,
  queue, and telemetry resources. Tenant Management control-plane stores and
  controllers explicitly marked one per environment/Region remain shared
  dependencies across cells; their outage fails new admission, placement,
  lifecycle, and membership changes closed but cannot grant or move authority.
- One Cognito user pool per environment. A tenant-bound business access token
  selects one active membership; switching tenant requires a new token. A
  distinct short-lived bootstrap token is limited to exact-subject membership
  selection and cannot call tenant or platform business operations.
- Cognito is not recovered from pooled data backup. R0B remains data-only and
  non-serving until the G0 SEC-33 identity-DR profile proves eligible Region-loss
  replication or external IdP/re-enrollment with immutable old-subject→new-
  subject linkage; account loss is never assumed solved by same-account Cognito.
- One context-owned tenant table or explicitly justified aggregate family per
  bounded context, shared by eligible tenants.
  Authoritative and tenant-facing keys/indexes are scope-prefixed. The only
  derived exceptions are the exact-subject bootstrap projection and fixed-shard
  `CELL` worker-operations indexes, each separately permissioned and unable to
  grant business scope. Platform reference authority uses a separately
  permissioned context table/family where a tenant wildcard could otherwise
  reach it.
- Shared tenant buckets use generated tenant prefixes; approved platform
  reference objects use a separate bucket/family. Shared queues carry trusted
  scope and implement admission limits plus tenant-fair scheduling.
- A platform reference context has one authority binding/writer across cells.
  Before a second cell activates, it receives a named read-only projection/object
  replica with source authority epoch, revision and freshness watermark; it does
  not run another platform writer or perform an untracked cross-cell fallback.
  A one-way authority-bus/object replication role writes only the target replica
  through a dedicated queue/DLQ. Lag alarms stop freshness-sensitive tenant work;
  replay/rebuild verifies epoch/revision before the replica returns to service.
  The replica transaction creates a durable pending-ready handoff only after
  each referenced object/hash is present. A stream dispatcher plus scheduled
  reconciler delivers that revision to the local fan-out queue and conditionally
  records delivery, so tenant work cannot race or disappear after projection.
- A measured tenant may move from the initial pool to another pool cell or a
  silo. The domain contracts and opaque `TenantId` do not change.

This model targets early-stage SaaS economics and fast iteration. Its accepted
trade-off is that application defects or unconstrained workloads can affect more
than one tenant. IAM, encryption, and infrastructure isolation remain mostly at
environment/context level in the first cell, so application-enforced isolation
and adversarial verification are release gates rather than optional hardening.

### Workload evidence required at G0

The pool choice is a hypothesis until the following distributions are measured,
not just averaged:

| Evidence | Required dimensions | Decision use |
| --- | --- | --- |
| Tenant population | active, trial, suspended, offboarding; tier and Region eligibility | account/cell capacity and lifecycle |
| API traffic | per-tenant p50/p95/p99 request rate, burst, payload, route, error and retry | admission limits, SLO and edge sizing |
| Async work | jobs, batch size, duration, retries, backlog age and replay volume per tenant/task | queue fairness and concurrency |
| Data | item count/bytes, S3 bytes/objects, daily growth and retention per tenant/context | key distribution, backup and cost |
| AI | calls, input/output tokens, latency, failure and spend per tenant/task/model | budgets, fallback and kill switches |
| External effects | publication/import/source rate and ambiguous outcomes per tenant/connection | idempotency, credentials and reconciliation |
| Skew | top tenant share of requests, duration, write capacity, queue age, tokens and bytes | pool/cell/silo promotion |
| Recovery | table/object volume, one-tenant export/restore/delete time and whole-cell restore time | RPO/RTO and runbooks |

The initial SLO values in the solution architecture apply to the shared cell.
G0 must also set a tenant-impact objective: a load test for one abusive or failed
tenant cannot cause conforming tenants to exceed the approved latency, queue-age,
error-rate, or budget threshold.

## 2. Pooled cell and trust flow

The following Mermaid is an illustrative, manually reviewed source-only view;
the prose, invariants and catalogues in this document are normative. Generated
PlantUML/SVG changes stay frozen until the architecture owner accepts WP-0.4's
complete renderer container before G0; current reviewed views then become G0
input. No unpinned Mermaid renderer is introduced as a workaround.

```mermaid
flowchart LR
  TA[Tenant A] --> E[Regional REST API and WAF]
  TB[Tenant B] --> E

  subgraph CP[Environment and Region control plane]
    ID[Cognito identity]
    TD[(Tenant Management stores)]
    ADM[Tenant admission and usage]
  end

  subgraph C1[cell-01 shared tenant business data plane]
    API[Context APIs]
    APP[Scope-first application ports]
    DDB[(Pooled context tables)]
    S3[(Pooled private buckets)]
    OB[Scoped outboxes]
    BUS[EventBridge]
    Q[SQS tenant-fair queues]
    W[Context workers]
    RM[(Tenant-scoped read models)]
  end

  E --> ID
  ID -->|trusted ActorContext| TD
  TD -->|trusted TenantContext| API
  API --> ADM
  ADM --> APP
  APP --> DDB
  APP --> S3
  APP --> OB
  OB --> BUS
  BUS --> Q
  Q --> W
  W --> APP
  DDB --> RM
  RM --> API

  PREF[(Separate PlatformScope reference authority)] -->|immutable versioned reference| APP
  OPS[Audited platform operator] -->|separate grant target and reason| TD
  OPS -->|separate platform command| PREF
```

Tenant identity is established once at the ingress or trusted event boundary,
then propagated as typed context. No downstream adapter reconstructs it from a
resource ID, request body, arbitrary header, S3 path, prompt, or broker payload.

## 3. Scope vocabulary and invariants

### Shared-kernel types

```text
TenantId       server-generated `tnt_` + canonical 26-character uppercase
               Crockford Base32 ULID; regex
               `^tnt_[0-7][0-9A-HJKMNP-TV-Z]{25}$`, length 30 ASCII
CellId         platform-controlled placement identifier
DataScope      TenantScope(TenantId) | PlatformScope
PrincipalContext  ActorPrincipal(ActorSubjectId + AuthClientId + ActorGrantSet +
                  AuthnVersion) | SystemPrincipal(ServiceId + PolicyVersion)
ActorContext      the actor branch of PrincipalContext used at human/M2M ingress
TenantContext     TenantId + PrincipalContext + MembershipVersion? + TenantEpoch +
                  TargetContext + AuthorityEpoch + TenantGrantSet? + CellId +
                  PlacementEpoch + EntitlementPolicyVersion + RecoveryAuthEpoch
```

`TenantId` is generated and canonicalized before the prospective-ID receipt; a
client value, lowercase/noncanonical encoding, Unicode, whitespace, wrong length
or overflow 8/Z-leading ULID is rejected before reservation, token, event, queue
key, storage key or Lambda tenant-ID construction. Parsing consumes exactly 128
bits and must re-encode to the identical string; decoder truncation/aliasing is
forbidden. It is not a customer name, email domain, Cognito
username, AWS account ID, or storage key. The 30-character grammar fits the
strict EventBridge SQS target group limit and is immutable across migration.
`PlatformScope` is a distinct type; the strings `global`,
`public`, empty tenant, or a fabricated platform tenant are forbidden sentinels.
`CellId` is routing metadata, never business authority and never client chosen.
`PrincipalContext` says who or which named service is acting; `DataScope` says
what authority is read or changed. A system principal is allowlisted to one
command family and cannot invent an actor or inherit membership.
`MembershipVersion`/`TenantGrantSet` are present only on the actor branch; a
system branch is authorized by its exact service/policy/handler allowlist and
current TenantAccessDecision. A platform
operator acting on a tenant keeps a platform-operator grant in `ActorContext`
while the target remains `TenantScope(targetTenantId)`. Principal privilege
never changes data ownership.

### Non-negotiable invariants

1. Every business command, query, repository method, object reference, cache
   key, integration contract, audit record, and model task has an explicit
   `DataScope`.
2. A tenant command can write or mutate only its own scope. It may read an
   explicitly authorized, immutable, version-bound `PlatformScope` reference as
   input, but that fact remains outside the tenant transaction. A transaction
   cannot mix two tenants or tenant and platform authority. The sole named
   exception is Tenant Management's closed `TENANT_BOOTSTRAP_TRANSITION`: exact
   FN-WRK-27 verifies/claims and invokes only FN-WRK-29 bootstrap alias, which may condition-complete one immutable PlatformScope provisioning
   request while creating only its one matching TenantScope control/holding
   cohort from the same prospective ID/request/SEC-32 receipt. It cannot include
   business data, a derived copy, another request/tenant, a provider effect or
   fan-out; every other mixed-scope shape fails closed.
3. Platform facts are physically and logically separated from tenant-wildcard
   authority and immutable to tenants. A tenant subscription, policy,
   editorial decision, alert, or publication derived from a platform fact is a
   new tenant-owned aggregate or reference.
4. Missing, malformed, suspended, stale-membership, wrong-cell, or conflicting
   scope fails closed before a repository/provider call.
5. All tenant uniqueness and idempotency include `TenantId`; identical IDs or
   keys in different tenants do not collide.
6. Every asynchronous consumer revalidates the signed/generated envelope scope
   against its destination and scoped application command. Broker routing is not
   authorization.
7. Shared infrastructure, projections, caches, telemetry, and model output are
   never business authorities.
8. A pooled table may contain authoritative rows for one migrated tenant/context
   binding and shadow rows for another. `TenantAuthorityBinding` plus epoch names
   exactly one writer; physical co-location never changes authority phase.

## 4. DDD ownership and data classification

### Tenant Management context

Add a supporting bounded context named **Tenant Management**.
It owns:

- `TenantProvisioningRequest`: PlatformScope idempotency/request hash plus one
  server-generated prospective ID; it creates no TenantScope or reservation
  until the exact tenant-ID RES-TEN-002 is condition-checked;
- `TenantAccount`: lifecycle `provisioning → active → lifecycle_start_receipt_pending
  → suspending → final_security_receipt_pending → suspended`; neither
  `suspending` nor a context fence is reachable before the start receipt, and
  `suspended` is unreachable before the separate final negative receipt;
  from suspended, explicit `reactivating → active` or
  `offboarding_requested → fencing → start_receipt_pending → export_pending
  → deleting → verifying → terminal_receipt_pending → tombstoned`; plus
  residency eligibility and policy version;
- `TenantMembership`: subject, tenant, role/grants, validity, and monotonic
  membership version;
- `EntitlementProfile`: approved feature, quota and budget policy references;
- `TenantPlacement`: current cell, placement epoch/fence, and migration state;
- `TenantAuthorityBinding`: exactly one writer/authority epoch per tenant and
  bounded context during strangler migration or placement change;
- `TenantUsageReservation`: idempotent reserve/settle evidence for limited or
  expensive accepted work;
- `TenantDataHolding`: registry entry created before any authoritative, shadow,
  quarantine, staging, rollback/export or legacy-retention copy; records its
  participant, location, purpose, authority phase, epochs, retention and final
  disposition;
- `TenantSecurityRecoveryRecord`: immutable sequenced recovery entry, written
  atomically with each lifecycle, membership/grant, entitlement,
  placement/authority, recovery-auth epoch and holding registration/closure
  transition into an independently retained journal with no business payload;
- `TenantOffboardingRun`: frozen required-holding/participant/runtime set, export/erasure
  acknowledgements, legal-hold decision and immutable manifest references; it
  coordinates but cannot access business data;
- `TenantExportRun`: immutable export-only run with a frozen registered
  holding/participant/runtime set and unique idempotent conditional acknowledgement claims; it
  cannot transition to erasure, cleanup, tombstone or offboarding completion;
- `TenantErasureRecord`: immutable ID reservation plus append-only sequenced
  legal-hold, deletion and independently retained recovery entries; its
  reservation is created with TenantAccount/control holdings only after the
  PlatformScope `TENANT_BOOTSTRAP` receipt and a unique terminal tombstone is
  appended without rewriting history; independent SEC-32
  `ERASURE_START_FENCE` and `ERASURE_TERMINAL_INTENT` receipts gate destructive
  and terminal progress;
- auditable invitation, suspension, grant, placement, export, and deletion
  commands/facts.

It does not own articles, sources, publications, credentials, tariffs, catalog
products, or workflow runs and cannot mutate those aggregates. Business
contexts consume a small `TenantAccessDecision` port or trusted snapshot; they
do not import tenant-management persistence models. The named implementation is
the internal `tenant-admission-api`: it uses one bounded `TransactGetItems` (or
a version-fenced retry with the same semantics) for the DATA-11 account,
membership, entitlement, placement and context-authority records and returns a
short-lived, versioned decision over an IAM/SigV4-authenticated synchronous
path. The response binds request nonce, principal, tenant, context, grant,
`issuedAt`/`expiresAt` and every relevant version/epoch; the caller rejects a
mismatch or replay before touching a repository or provider. Unknown, stale or
unavailable decisions fail closed; DATA-15 remains bootstrap-only and is never
business authority.

Pool co-location does not collapse Tenant Management write authority. DATA-11
uses distinct partition-key namespaces: API and A orchestration items use only
`PLATFORM#ORCH#...` or `TENANT#<tenantId>#ORCH#...`; protected authority uses
`TENANT#<tenantId>#AUTH#...`. DATA-16 and DATA-18 protected items use
`TENANT#<tenantId>#ERASURE#...` and `TENANT#<tenantId>#SECJOURNAL#...` as
partition keys, never only an SK discriminator. Tenant API and every A/B
continuation receive `dynamodb:LeadingKeys` only for their ORCH namespaces and
cannot raw UpdateItem/TransactWrite protected keys.

FN-WRK-29 `tenant-control-mutation-broker` is the sole raw protected writer.
One immutable Lambda alias per closed action selects the transition from
`InvokedFunctionArn` before payload parsing; each API/B caller can invoke only
its exact alias, never the unqualified function, version or sibling alias. The
broker strongly reloads ORCH/current protected state, verifies SEC-32 and
SafetyLaneId for receipt actions, classifies increase versus reduction, and
transactionally commits protected state, ORCH completion, zero or one alias-
defined DATA-23 fact and at most one DATA-22 single-target/fan-out control. It has no stream, queue, Q-30,
provider, fence or business-context authority.
For provisioning, every exact holding-registration alias also strongly reloads
the immutable required-holding manifest and versioned coverage checklist. It
conditionally registers one expected holding and advances one checklist
revision. The last holding-registration transaction—the one whose post-state
matches the frozen count/hash—also changes `provisioning` to `active` and writes
stable EVT-TEN-011 to its already registered DATA-23 lane. Conditional conflicts
retry from a strong read; Q-31 redelivery after a crash is an idempotent no-op.
There is no separate provisioning finalizer, timer or broadly invocable alias.

DATA-22 is physically split by origin action and target; a dispatcher can read
only one metadata-only table/stream, never the DATA-11 stream or protected
images. FN-EVT-13/14 strongly reload exact ORCH/frozen-manifest metadata, reconstruct a
new closed command and send only their deployment-fixed Q-15/Q-16/Q-18-control/
Q-22/Q-23 lane. They do not read current protected state; the target independently
verifies that phase before effect. API, A, B and broker roles cannot direct-send those lanes. Every
tenant-scoped DATA-22 family is registered as a holding before activation and
has explicit retention/offboarding disposition. A tenant-leading reverse
inventory supports offboarding; a separate worker-only fixed-shard/time-bucket
pending index lets FN-WRK-30/FN-EVT-14 recover expired/lost stream wakes without
Scan. It is physical-lane scoped, leased/fair and always strongly reloads tenant
ORCH/current state before an effect. Real temporary credentials—not
policy simulation alone—must fail protected UpdateItem/TransactWrite and
cross-alias/cross-lane attempts; sentinel stream tests prove sibling/protected
records never enter a dispatcher invocation.

Tenant Management control facts sourced from DATA-11/16/18 are physically
isolated too. There is no FN-EVT-01 event-source mapping on DATA-11. Each
approved control fact has one metadata-
only DATA-23 table/stream and FN-EVT-15/16 role fixed to one source/detail-type/
custom bus; it cannot receive protected or sibling images. The minimal
`tenant.provisioned` fact lane is a bootstrap holding; other fact lanes are
registered before first write. The separately classified R1 DATA-12 usage
aggregate contains no protected AUTH/ERASURE/SECJOURNAL image; its reservation
transaction retains a co-located safe EVT-TEN-007 outbox and scoped FN-EVT-01/02
deployment. Real sentinels prove no DATA-11 image reaches any publisher and no
protected field can be exfiltrated through events/logs.

### Recovery Safety Evidence context

Add a supporting, independently administered bounded context named
**Recovery Safety Evidence** with canonical context key `recovery-safety`. It
owns only `SafetyRecoveryIntent`: deterministic S3-02 Object-Lock evidence,
monotonic DATA-20 index state and SEC-32 RES-TEN-002 receipts for approved
tenant-ID/holding/security-negative/external-effect/erasure intents. Every
immutable `(intentClass, sourceContext, sourceAction, laneVersion)` tuple derives
one canonical SafetyLaneId. One `safety-evidence-writer-<SafetyLaneId>` function/
role/ESM consumes that exact ARN-manifest-bound Q-30 lane and returns only its
matching Q-31 continuation; body fields cannot select the action;
its authority epoch is separate from every source context. It cannot mutate
Tenant Management, a business aggregate, provider, credential, source receipt or
serving route. Source contexts cannot write/read/delete/sign its evidence; the
restore workflow receives only the exact read/verify role. Production hosts it
in ORG-11 and a selected recovery Region, never the security/log archive account.

### Classification by scope

| Capability/data | Scope | Rule |
| --- | --- | --- |
| Approved public source definition and immutable fetched evidence | Platform when shared; tenant when private/configured by one tenant | Classification is explicit at creation and cannot silently change |
| EPDK public station/operator/tariff observation | Platform | Read-only upstream fact; tenant cannot edit it |
| Tenant source subscription, filters, schedules and alerts | Tenant | References a platform source/fact by immutable ID/version |
| Article, editorial variant, review and dedup decision | Tenant | No cross-tenant training, retrieval or dedup membership by default |
| Newsletter, publication approval/attempt and X/SES connection | Tenant | Credential envelope and uniqueness are tenant-bound |
| Catalog import/product/activation | Tenant | Tenant import can reference approved platform evidence only |
| Pipeline run, progress, replay request and operational command | Tenant | Platform maintenance is a separate operator contract |
| Public reference glossary/taxonomy | Platform | Versioned and immutable to tenant commands |
| Tenant glossary, policy, model budget and result evidence | Tenant | Never enters another tenant's prompt/cache |
| Rebuildable UI/read projection | Same scope as source facts | A view cannot widen visibility |

Public upstream data may be processed once and shared only when licensing,
provenance, retention, and deletion policy permit it. “Public” data
classification does not itself imply `PlatformScope`.

## 5. Identity, authorization, and request propagation

1. Cognito authenticates the subject. The REST Cognito authorizer validates the
   token signature, issuer, expiry and route scopes. The application or an
   approved Lambda authorizer also enforces `token_use=access` and an allowlist
   of access-token `client_id` values; it validates `aud` only when that claim is
   intentionally issued. An `aud`-only identity-validation expression is not
   treated as app-client validation for standard Cognito access tokens.
2. A business access token contains one immutable `tenant_id`, a membership/grant
   set or reference, `membership_version`, selected cell/placement version and
   server-issued `recovery_auth_epoch` according to the accepted identity ADR.
   This applies to tenant-bound human and M2M business tokens; admission rejects
   an absent/stale tenant epoch before repository/provider access. A bootstrap
   token has no tenant/membership/grant/placement/`recovery_auth_epoch` claim. It
   carries only `ActorContext`, its exact bootstrap client/token class and the
   current environment/issuer-scoped `identity_recovery_generation`, which is not
   tenant authority. A user with several memberships gets a new business token
   when selecting another tenant.
   `RecoveryAuthEpoch` and `IdentityRecoveryGeneration` are logical value-object
   names. Their exact JWT wire claims are respectively `recovery_auth_epoch` and
   `identity_recovery_generation`; aliases or casing variants are rejected.
3. The application maps verified claims into `TenantContext`, verifies tenant
   lifecycle, membership freshness, entitlement, resource scope, command, and
   expected version, then invokes a scope-first port.
4. On a tenant-member route, any tenant value retained in a URL is only a
   consistency assertion and must exactly equal the verified token. Tenant
   values in body, query, path, or headers never override that token. A distinct
   platform-administration route is the narrow exception: its separately
   granted adapter parses the explicit target ID, resolves lifecycle/placement/
   context epochs from Tenant Management, constructs the trusted
   `TenantScope(targetTenantId)`, requires reason/MFA/TTL policy where applicable,
   and audits the target. It never treats the path value alone as authority.
5. Tenant-authority workers accept only platform-produced canonical envelopes.
   Custom-bus producers use an explicit bus name and set-safe
   `ForAllValues:StringEquals` role conditions for the exact context
   `events:source`/`events:detail-type` sets across the complete request batch;
   the consumer still validates
   schema, producer, scope kind, tenant/cell, destination, policy version, and
   idempotency before application code. The explicit AWS-service
   ingress exception terminates at raw Q-29: FN-WRK-25 validates the exact
   GuardDuty object-result detail type/schema, service source, account, Region,
   protection-plan ARN, protected bucket and object version/eTag, resolves only
   the sparse worker GSI, strongly reloads an already durable tenant-leading
   candidate, and emits canonical tenant-scoped RES-OBJ-002 only to Q-26's
   service-verdict lane. The AWS-reserved `aws.guardduty` source establishes
   native-service origin; workload roles are denied the default bus, no cross-
   account PutEvents grant exists, and Q-29 admits only the exact rule/source
   account. It derives
   no tenant authority from a key/tag. An event arriving before the GSI becomes
   visible retries only to the candidate deadline/queue age. Protection-plan/tag-failure status
   is separate PlatformScope operational input to the security circuit/alarms
   and never enters the tenant-fair validation queue.

The only missing-tenant exception is a separately issued, short-lived bootstrap
token class whose client/grant can call only exact-subject membership discovery
and tenant selection. That adapter receives `ActorContext`, reads the derived
`SUBJECT#ActorSubjectId` projection, returns no tenant business data, and cannot
reach business tables/providers. Selection treats that projection only as a
candidate list and calls the admission port to verify the exact
subject/tenant membership, lifecycle and versions in authoritative DATA-11
before token issuance. The identity ADR must prove the supported
selection/token-issuance flow, condition-check the current SEC-33
`identity_recovery_generation`, and deny bootstrap tokens on every other route.
Recovery increments that environment/issuer generation before bootstrap routing;
it never copies a tenant's `RecoveryAuthEpoch` or membership claims into a
pre-selection token.

Tenant claims and any source attributes are administrator/server controlled and
cannot be self-edited by the user. The identity ADR selects and cost-checks the
Cognito pre-token-generation trigger version/feature plan for human and M2M
flows; V2 access-token customization and V3 client-credentials behavior are not
silently assumed interchangeable.

Membership removal or tenant suspension increments the relevant version and
blocks new commands. Token lifetime and revocation/cache behavior must meet the
approved maximum authorization-staleness window. Mutable authorization decisions
are not cached globally.

Platform administration and break-glass use a separately allowed client/grant,
short TTL, MFA, reason/change reference, explicit target `DataScope`,
notification, and immutable audit. A platform actor targeting a tenant does not
turn tenant data into `PlatformScope`; a normal tenant admin cannot obtain a
platform-operator grant.

## 6. Authoritative persistence and access patterns

### Table model

Each bounded context retains its own tenant-owned DynamoDB table or explicitly
justified aggregate family, shared by eligible tenants. Approved platform reference authority uses a separate
context-owned table/family and role so a tenant wildcard cannot reach it. The
first key component remains typed scope for auditable adapters and exports:

```text
Tenant aggregate:  PK=TENANT#<tenantId>#<TYPE>#<aggregateId>  SK=META
Tenant child:      PK=TENANT#<tenantId>#<TYPE>#<aggregateId>  SK=<CHILD>#...
Platform fact:     PK=PLATFORM#<TYPE>#<aggregateId>           SK=META
Tenant GSI:        GSIxPK=TENANT#<tenantId>#<QUERY>#<bucket>  GSIxSK=...
Platform GSI:      GSIxPK=PLATFORM#<QUERY>#<bucket>           GSIxSK=...
Tenant inventory:  INVPK=TENANT#<tenantId>#INVENTORY#<fixedBucket>
                   INVSK=<TYPE>#<aggregateId>#<basePK>#<baseSK>
Cell operations:   OPSPK=CELL#<cellId>#<WORK>#<timeBucket>#<fixedShard>
                   OPSSK=<dueTime>#TENANT#<tenantId>#<workId>
Cell subscribers:  SUBPK=CELL#<cellId>#PLATFORMREF#<context>#<referenceId>#<fixedShard>
                   SUBSK=TENANT#<tenantId>#<subscriptionId>#<version>
```

Every tenant-owned base item participates in the fixed-count, deterministic,
sparse inventory access path required for export, legal hold, restore and
offboarding. The bucket count and key projection are schema-versioned and fixed
per table version. The cell-operations GSI is a derived, worker-only routing
index for bounded due-work/outbox discovery; `CELL` is routing, not
`PlatformScope`, and every result carries and revalidates its tenant scope.

No business adapter exposes `Get(id)`, a table scan, or an unscoped query. Its
ports use forms such as `Load(TenantScope, ArticleId)` or
`List(PlatformScope, TariffQuery)`. Adapter key builders accept `DataScope` and
typed IDs rather than strings. A tenant-facing GSI lacking tenant scope in its
partition key is a CI failure. A cell-operations index additionally requires a
named worker role, fixed shards, a bounded time horizon or reference page,
projected tenant scope, a fair lease, and paired-tenant tests. Strong reads reload command aggregates; UI queries use
bounded, versioned eventual projections and surface freshness.

### Critical query and uniqueness plan

| Operation | Key/condition | Bound and consistency |
| --- | --- | --- |
| Aggregate command reload | `TENANT#t#TYPE#id` / `META` | Strong read; one bounded family |
| Tenant list by state/time | `TENANT#t#STATE#state#day#bucket` | Eventual, time/page bounded |
| Cross-tenant due discovery | `CELL#cell#DUE#timeBucket#fixedShard` operations GSI | Privileged scheduler only; fixed horizon/page; fair tenant lease; each command remains TenantScope |
| Platform due work | `PLATFORM#DUE#bucket` | Platform-owned work only; fixed horizon/page |
| Idempotent API command | `TENANT#t#IDEMPOTENCY#operation#key` | Conditional put in authority transaction |
| Consumer inbox | `TENANT#t#INBOX#consumer#kind#messageId` | Conditional claim with effect; message ID normalizes fact `eventId`, command `commandId` or operational `resultId`, and platform equivalent is distinct |
| Pending tenant outbox | `CELL#cell#OUTBOX#timeBucket#fixedShard` operations GSI | Per-context reconciler only; tenant carried/revalidated; bounded page and fair conditional lease |
| Publication uniqueness | `TENANT#t#DELIVERY#channel#connection#contentHash#approvalId` | Strong conditional write |
| Tenant WebSocket connection | `TENANT#t#SUBJECT#subject` plus connection/expiry | TTL only for cleanup; authorization rechecked |
| CPO platform history | `PLATFORM#OPERATOR#id` / `TARIFF#time#snapshot` | Immutable observation; bounded time page |
| Tenant inventory/export/delete | all fixed `TENANT#t#INVENTORY#bucket` values | Writers fenced; bounded pages; repeat until stable; privileged absence proof |
| Membership selection bootstrap | `SUBJECT#<actorSubjectId>` in a separate derived identity projection | Exact verified subject only; no business data or arbitrary tenant query |
| Membership projection inventory | worker-only `TENANT#t#MEMBERSHIP#fixedBucket` reverse item transactionally paired with each subject projection item | Offboarding/rebuild/verifier only; bounded pages plus exact subject checks; never exposed to bootstrap |
| Platform-reference subscribers | `CELL#cell#PLATFORMREF#context#referenceId#fixedShard` | Named fan-out planner only; fixed shards/bounded pages, fair lease, lifecycle/placement/admission reload |
| Quarantine candidate service join | tenant-leading base candidate transactionally maintains sparse `GSI...PK=CELL#cell#OBJECTCANDIDATE#sha256(bucket\0key\0version)`; remove on terminal plus TTL | FN-WRK-25 exact query, then strong base reload/match of plan/profile/bucket/key/version/eTag/hash/state; early raw results retry to deadline; no Scan or key/tag authority |

Final attribute names, buckets and indexes require production-shaped cardinality,
skew, selectivity, item-size and cost fixtures. The first release has no
application sharding. Hash buckets, split-for-heat, another cell, or a silo are
introduced only from measured hot-key or tenant-impact evidence and an ADR.

### Transaction boundary

One `TransactWriteItems` operation may contain the tenant aggregate transition,
its scoped idempotency or inbox claim, a context-local usage claim where it is
part of that same invariant, and its scoped outbox records. It cannot update
another tenant, another bounded context, a central usage aggregate, or a
platform fact. The only platform/tenant transaction exception is the closed
Tenant Management `TENANT_BOOTSTRAP_TRANSITION` defined in invariant 2: one
PlatformScope request condition-completion plus only its same-ID TenantScope
control/holding cohort. It is unavailable to this generic business transaction
path. A cross-context tenant/cell budget reservation is a prior
idempotent Tenant Management command sent through the narrow internal
`TenantUsagePort`/`tenant-admission-api`; its reservation ID follows the work.
The usage service alone writes the usage aggregate family, while an
expiry/settlement reconciler handles crash gaps. External effects and all other
cross-context work remain outbox-driven and at least once.

No queue message is the sole record of accepted tenant work. Before enqueue,
the owning context commits a bounded intent/run/attempt record and outbox with a
stable semantic idempotency key. Before a lifecycle, placement, authority-
cutover, rollback or erasure flow may change any context gate, its contract-
specific off-account start-fence receipt is locally claimed. Only then may that
context atomically change its tenant work/effect gate to `closing`; this blocks new claims and external-effect leases while still
allowing an already leased attempt to settle its result. The context then
drains or explicitly marks every accepted intent terminal, cancelled,
`uncertain`, or paused and records a hashed continuation manifest. Paused work
is rematerialized only after reactivation/target authority, with a new command
ID/current epochs and the same intent/semantic idempotency identity. Old queue
envelopes may fail stale, but their durable intent cannot disappear.

For an irreversible provider effect, the worker first persists a canonical
external-effect safety intent through its Q-30 lane and verifies the matching
SEC-32 RES-TEN-002 from Q-31. Only then may `posting`, that receipt, its tenant-
qualified `ExternalEffectLease` and the next immutable DATA-19 recovery
checkpoint commit together before the provider call; every accepted/result transition likewise
checkpoints without storing a credential or content body. A fence cannot
acknowledge until new leases are closed and every existing lease is terminal or
has reached an explicit reconciled/human-review outcome. Only then does the
context advance its local fence and emit the final acknowledgement/watermark.
The reviewed LEG-01/ART-17 contract requires every still-authoritative Node
context to use separately deployed producer and receipt-continuation workload
identities/credentials on its dedicated Q-30 and Q-31 lanes. The producer has
no provider/decrypt/protected-transition authority; the continuation has no
original-lane/Q-30/cross-action authority. Package code may be shared, process
identity may not. Both
verify the same SEC-32/ART-19 vectors, and atomically checkpoint the receipt with
the local transition or DATA-19-compatible intent before a provider call. A
bridge cannot invent drain, receipt or reconciliation evidence. Until a Node
context passes that release fixture, its access-reducing transition and
non-idempotent provider effects stay disabled/non-serving or wait for cutover.

Safety-critical source actions use the same precommit protocol in an
independently administered recovery account and selected recovery Region. A
`TENANT_BOOTSTRAP`, later `HOLDING_REGISTRATION`, `LIFECYCLE_START_FENCE`,
`SECURITY_NEGATIVE`, `EXTERNAL_EFFECT`, `PLACEMENT_START_FENCE`, `ERASURE_START_FENCE` or
`ERASURE_TERMINAL_INTENT` first becomes a deterministic S3-02 Object-Lock object and
monotonic DATA-20 entry through its SafetyLaneId-specific Q-30/FN-WRK-26 lane.
For HTTP-origin tenant/OAuth actions, one same-account/Region DynamoDB
transaction commits source pending state plus a stable metadata-only DATA-21
source/action safety-intent outbox and returns `202`; the API has no Q-30
permission. The exact FN-EVT-10 DATA-21 stream dispatcher or FN-EVT-11 overdue
reconciler sends that one Q-30 lane. For an already durable SQS-origin
controller, a send failure fails the invocation before acknowledgement, so the
original command is redelivered with the same stable intent ID.
The writer signs RES-TEN-002 with SEC-32 over canonical SafetyLaneId and the full
intent-class/source-context/source-action/lane-version tuple, then returns it
through the matching single-producer Q-31 continuation lane. The source
recomputes the lane ID and condition-checks that signed tuple, environment,
source account/Region and exactly one
provenance variant—source cell plus context-authority epoch, or source control-
plane plus control-plane-authority epoch. Expected tenant placement cell/epoch
is separate evidence. TenantScope binds authoritative tenant/lifecycle epochs;
the closed PlatformScope bootstrap instead binds prospective ID/request version,
retains source-control-plane authority and omits only tenant/placement epochs.
It also condition-checks sequence/effect ID,
expected DATA versions, intent/object hash, version/checksum/retention and
DATA-20 revision. If the receipt exists but
the source commit does not, recovery applies the conservative deny/reconcile
intent; if no receipt exists, the source was forbidden to progress. General
hourly R0B copies may lag, but they cannot contain an unrecorded safety-negative
tail under this invariant.

Every mutating context maintains a local `ScopeAuthorityFence`; tenant-owned
contexts also maintain a local `TenantFence`. A tenant authority transaction
condition-checks `tenantEpoch`, `authorityEpoch` and `placementEpoch`. A platform
authority transaction condition-checks its context-local platform
`authorityEpoch`. For suspension, tenant-api first atomically stores
`lifecycle_start_receipt_pending` plus a stable metadata-only DATA-21
`LIFECYCLE_START_FENCE` intent and returns `202`; it cannot send Q-30 or issue a
fence. Exact FN-EVT-10/11 deliver/recover that lane. FN-WRK-13B claims the
start Q-31 receipt and invokes only the FN-WRK-29 lifecycle-start alias; the
broker condition-enters `suspending`, freezes the required-context set and
commits the stable Q-16 DATA-22 intent. FN-EVT-13/14 deliver it. Tenant Management's FN-WRK-13A lifecycle
safety-intent producer consumes only that receipted command, independently
verifies SEC-32/current protected phase, drives preflight barriers and commits
one versioned DATA-22 fan-out control for the frozen context set. FN-WRK-30 alone
pages stable context leaves; exact FN-EVT-13/14 dispatchers publish fixed Q-15
lanes, and full count/hash/high-water coverage gates the next stage. Every target
fence controller independently verifies the full signed start receipt, frozen-
set membership, target epochs and current broker-protected phase through the
admission port before closing a lease or fence; an A/ORCH assertion is never
sufficient;
it cannot apply either protected lifecycle transition. Each context-local
`tenant-fence-controller-<context>` commits its fence and outbox acknowledgement
in one local transaction. After the complete acknowledgement set, 13A persists/
sends the separate final `SECURITY_NEGATIVE` Q-30 intent; the action-specific
FN-WRK-13B final continuation claims exact Q-31 and invokes only the broker
final alias. FN-WRK-29 alone advances the protected tenant epoch/state to
`suspended` and appends DATA-18. A
stale token, queued message or old writer cannot cross the fence; a timeout
leaves the tenant in a non-serving intermediate state.

During the strangler period, the required-context set names the current
authority runtime as well as the context and contract version. A still-
authoritative Node/MongoDB context must consume the same
`tenant.context.fence.requested.v1` through a reviewed legacy inbound adapter,
claim it in a durable MongoDB inbox, commit the local tenant/authority fence and
transactional outbox acknowledgement with its domain state, and emit
`tenant.context.fenced.v1`. A transport translator may validate/translate a
versioned envelope but cannot fabricate an acknowledgement. Until every
required legacy authority supplies that behavior—or has migrated and been
fenced—the AWS Tenant Management lifecycle controller is shadow-only and the
current platform retains lifecycle serving authority.

## 7. Objects, cache, models, and secrets

### S3

- Adapters generate keys under `tenant/<tenantId>/<context>/...` in pooled
  tenant buckets or `platform/<context>/...` in separately permissioned platform
  reference buckets; clients and model output never provide an arbitrary key or
  prefix. S3-09 is deliberately one quarantine bucket per activated
  untrusted-upload context/cell, while keeping the tenant-first key; this gives
  each raw GuardDuty plan/result exactly one context Q-29 target without parsing
  the object key for routing authority.
- A presigned URL is a reusable capability until expiry, not a single-use or
  immutable object. The context upload broker therefore alone creates,
  completes and aborts multipart candidates and never grants
  `CreateMultipartUpload`, `CompleteMultipartUpload`, general `PutObject`, or an
  arbitrary key. A reservation binds verified tenant, random generated key,
  media type, total bytes/quota and purpose. For each part it durably leases an
  exact part number, content length and checksum, then returns only a very
  short-lived SigV4 `UploadPart` URL bound to that key/upload/part and signed
  headers. S3 bucket policy caps signature age. Completion rechecks current
  lifecycle, reservation, every live S3 part/checksum/size and quota; it records
  a non-claimable quarantine candidate for validation. Expired
  reservations are aborted by a context reconciler. Authenticated reads go
  through a context-specific Lambda adapter that rechecks current admission and
  returns only a capped exact-version Range with validated `Content-Type`, safe
  `Content-Disposition` and `nosniff`; it never returns an S3 capability. No
  capability allows list, another tenant/context/key/version, or object mutation
  beyond its one reserved part.
- Completion first commits a durable `completing` reservation. After the S3
  complete call, exact candidate version/checksum, `pending_validation` and a
  stable CMD-OBJ-001 outbox commit together. FN-WRK-20 recovers a crash in
  between from a bounded status index by HEADing only the generated key and
  matching reservation metadata/hash; it adopts and emits the same command or
  deletes/rejects the orphan. The context outbox dispatcher/reconciler provides
  the durable Q-26 candidate-lane handoff. Candidate, deadline and service-
  verdict inputs use separate queues, producer policies, DLQs and event-source mappings.
  The supervisor binds each queue ARN to its one closed schema before
  parsing, so a permitted direct sender cannot impersonate another input class.
- Completed client bytes remain an untrusted, non-claimable version in a
  separately permissioned quarantine bucket/prefix. A hostile-input scan
  sandbox in a no-NAT endpoint-only VPC is invoked synchronously for one
  nonce-bound candidate. The sandbox function is created with immutable Lambda
  `TenancyConfig.TenantIsolationMode=PER_TENANT`; its execution environment is
  never reused across tenant IDs, and it uses no provisioned concurrency,
  SnapStart or Function URL. A distinct trusted capability broker first reloads the
  authoritative `pending_validation` reservation and, without accepting a raw
  key, mints only a very short-lived exact bucket/key/version presigned GET
  under static signature-age/query-auth policy. The broker has context-prefix
  version-read/KMS-via-S3 plus exact sandbox-invoke authority but no parser,
  queue, Sign, copy or list authority. It passes the URL directly to the sandbox
  with the strongly resolved tenant as Lambda's required tenant-ID; tenant-ID
  selects isolation but grants the sandbox no domain authority. The sandbox's
  response is capped at 4 KiB. FN-WRK-24 alone consumes it, validates a closed
  `additionalProperties=false` schema, exact nonce/hash/profile and only fixed
  enums/booleans/bucketed counters, then constructs a new sanitized DTO from
  trusted identity and those categories. Filenames, snippets, errors, arbitrary
  strings/maps/arrays and unknown fields are forbidden. Invalid/oversize output
  is discarded without logging/persistence and becomes fixed
  `SANDBOX_UNKNOWN`. The URL and raw response never reach the supervisor, logs,
  queues or state. The sandbox execution role has no S3 read/list,
  queue/table/KMS Sign/model/secret/copy/write or application-log authority;
  the bounded response is an untrusted proposal. It checks allowlisted
  magic/media, size/hash, archive traversal/decompression and content/parser
  policy, but a parser compromise cannot sign or enqueue a clean result and
  cannot reach an internet/private-network destination. SGs/NACLs cannot filter
  AmazonProvidedDNS, so NET-14 is mandatory: Resolver DNS Firewall allows only
  the broker-pinned exact regional S3 hostname with `TRUST_REDIRECTION_DOMAIN` only for
  its in-query AWS CNAME chain, and then blocks `*` fail closed; direct queries
  to CNAME targets remain blocked. HTTP redirect/accelerate/dualstack variants are forbidden, association/rules are
  drift-alarmed, and only aggregate allow/block metrics are retained—never raw
  query names that could carry object bytes. S3-09 server-access logging,
  CloudTrail object data events and raw sandbox-ENI/subnet flow logs are also
  disabled because request URI/referrer/user-agent/failed-request metadata can
  carry a presigned URL or object bytes. Management events, fixed-field
  application audit and coarse S3/network metrics remain. A raw GuardDuty result
  first enters Q-29; the separate non-parsing FN-WRK-25 verifies its origin,
  protection plan and exact object eTag/version, resolves the sparse worker GSI,
  strongly reloads the tenant-leading candidate and emits RES-OBJ-002 to
  tenant-fair Q-26 service-verdict. The supervisor durably joins that normalized verdict and
  invokes the broker/sandbox chain only for a current service-clean candidate.
  It sees and persists only the broker-reconstructed DTO or fixed unknown,
  verifies its reservation/hash/profile and only then signs SEC-29 RES-OBJ-001.
  `NO_THREATS_FOUND` is necessary but
  not sufficient; `THREATS_FOUND`, unsupported, access-denied, failed, missing,
  late or disagreeing results stay non-serving. A third non-parsing promoter
  verifies the attested candidate/hash/profile/outcome and conditionally claims
  only a reservation still `pending_validation` at its exact current attempt,
  deadline and profile with no terminal result/promotion. It then rechecks the
  current tenant fence/quota, copies only that version to the generated validated prefix, and
  conditionally marks its opaque `(key, versionId, checksum, size,
  validatedType)` reference claimable. Orphaned clean copies stay invisible and
  are reconciled. Business parser/model/read roles cannot access quarantine.
  Scan admission reduces risk but never proves arbitrary bytes safe: every
  downstream parser remains least-privilege and sandboxed for its own input.
- The initial accepted validation profile caps one candidate at 256 MiB,
  expanded archive content at 1 GiB, 10,000 files and depth 20, and must fit the
  measured sandbox/copy/deadline budgets. Each context activation proves
  GuardDuty protected-bucket/prefix headroom and scan latency; over-limit or
  unsupported inputs are rejected before upload and never become serving.
- Tenant and platform object prefixes never overlap. Prefix traversal, Unicode
  normalization, alternate encoding, and copied object-reference tests are
  mandatory.
- Bucket-level defaults such as versioning and default encryption are shared.
  Prefix lifecycle/object retention can differ only through reviewed rules and
  tests; it is not an independent tenant bucket boundary.
- The pool uses a shared KMS key per environment/data class initially. A
  tenant requirement incompatible with shared encryption, retention, residency
  or backup controls activates a Conditional key/bucket/cell/silo review; those
  properties are not falsely claimed by the pool.

### Cache and read projections

A cache is added only for a measured need and is disposable. Its key starts with
`TENANT#t` or `PLATFORM`, followed by operation, policy/schema revision, source
revision and normalized query hash. Authorization decisions, plaintext secrets,
personal data, unpublished bodies, and mutable tenant context are never placed
in a shared global cache. TTL jitter, single-flight and request coalescing limit
stampedes; loss or eviction cannot change an invariant.

### Model gateway

Every task request, exact-hash cache record, evidence record, token/call/spend
reservation, glossary and retrieval query is scoped. Tenant input, prompt,
retrieval result, fine-tuning/evaluation corpus, or output is never combined with
another tenant by default. Approved platform glossaries and public facts are
explicit immutable inputs. Models remain advisory and receive no tenant lookup,
filesystem, shell, AWS, secret, migration, publishing, or administration tool.

Static provider credentials remain environment/data-class scoped in Secrets
Manager. Tenant OAuth/provider connections are tenant-owned encrypted envelopes;
only the owning context and scoped operation may decrypt them. Plaintext is
request-local and never retained in execution-environment globals.

## 8. Events, ordering, and noisy-neighbor controls

### Canonical scope fragment

A tenant fact contains immutable producer routing:

```json
{
  "scope": {
    "kind": "tenant",
    "tenantId": "opaque-id",
    "tenantEpoch": 7
  },
  "authority": {
    "context": "content",
    "epoch": 3
  },
  "routing": {
    "producerCellId": "cell-01"
  }
}
```

The tenant command materialized by a named consumer instead contains destination
routing and an expected placement fence:

```json
{
  "scope": {
    "kind": "tenant",
    "tenantId": "opaque-id",
    "tenantEpoch": 7
  },
  "authority": {
    "context": "content",
    "epoch": 4
  },
  "routing": {
    "targetCellId": "cell-02",
    "placementEpoch": 4
  }
}
```

Platform facts contain producer provenance:

```json
{
  "scope": {"kind": "platform"},
  "authority": {"context": "cpo-intelligence", "epoch": 3},
  "routing": {"producerCellId": "cell-01"}
}
```

Platform commands instead contain their platform-controlled destination and no
tenant lifecycle or placement field:

```json
{
  "scope": {"kind": "platform"},
  "authority": {"context": "cpo-intelligence", "epoch": 4},
  "routing": {"targetCellId": "cell-02"}
}
```

Recovery-safety commands use neither workload-cell shape. Q-30's immutable ARN
and IaC pin the recovery account/Region; the command names the independent
control-plane authority and binds source provenance separately:

```json
{
  "scope": {"kind": "tenant", "tenantId": "tnt_...", "tenantEpoch": 7},
  "authority": {"context": "recovery-safety", "epoch": 2},
  "routing": {"targetControlPlaneId": "recovery-safety"},
  "sourceEvidence": {
    "environment": "prod",
    "sourceAccountId": "allowlisted-id",
    "sourceRegion": "primary-region",
    "sourceContext": "tenant-management",
    "sourceControlPlaneId": "tenant-management",
    "sourceControlPlaneAuthorityEpoch": 5,
    "expectedPlacementCellId": "cell-01",
    "expectedPlacementEpoch": 4
  }
}
```

The `TENANT_BOOTSTRAP` class substitutes PlatformScope plus
`prospectiveTenantId`, expected provisioning-request version and
`sourceControlPlaneAuthorityEpoch`; it omits only tenant/placement epochs.
RES-TEN-002 returns only on the source-specific Q-31 ARN and binds the exact
source/control-plane continuation authority; it never routes by an ORG-11
`targetCellId`.

`scope` is business contract data generated from trusted context. Tenant
lifecycle and qualified context-authority epochs fence stale work and multiple
writers. On facts, `authority` identifies the producer context/epoch; on
commands, it identifies the target context/epoch. The named consumer's inbound
adapter validates the fact's producer binding/cutover watermark and then creates
a target command from the target context's trusted binding—it never compares one
context's epoch to another's. `routing` is platform metadata and cannot grant
access. A business-context tenant command carries `targetCellId` plus expected
`placementEpoch`; a business-context fact carries immutable `producerCellId`.
Tenant Management commands/results use
`targetControlPlaneId=tenant-management` and its authority epoch, while its
facts use `producerControlPlaneId=tenant-management`; tenant placement is
expected evidence, never a pseudo control-plane cell. A workload platform
command carries trusted `targetCellId` and context-authority epoch without
tenant/placement. Cross-cell
delivery adds an outer transport-only `deliveryCellId` and never rewrites the
fact's producer route. Platform facts omit tenant lifecycle/placement but carry
their producing workload context's `authority` and `producerCellId`.
Application outbox dispatchers must name the exact custom bus and use
`ForAllValues:StringEquals` IAM conditions over their fixed context source and
detail-type sets so every PutEvents entry is allowed; they are explicitly denied
the default bus. The default bus accepts
native AWS service delivery only and has no cross-account PutEvents grant. AWS
reserves the `aws.*` source namespace, but application custom source/detail/body
fields remain insufficient authorization: consumer schema, route and producer-
binding checks still fail closed.
Recovery-safety commands use a closed control-plane routing variant rather than
pretending ORG-11 is a workload cell: `targetControlPlaneId=recovery-safety`
plus its authority epoch, while the immutable Q-30 ARN/IaC pins recovery account
and Region. TenantScope intents use either source cell or source control-plane
provenance plus source authority; tenant placement remains separate expected
evidence. `TENANT_BOOTSTRAP` carries PlatformScope, prospective ID/request and
source-control-plane authority but no tenant/placement epoch. RES-TEN-002 returns
on a Q-31 ARN pinned to the named source continuation and applicable cell or
control-plane authority fields.
Event identity,
aggregate identity and idempotency are evaluated within scope. Publication FIFO
ordering uses `pub_` plus uppercase Base32 SHA-256 over the canonical length-
prefixed tuple `(TenantId, channel, publisherConnectionId)`; the bounded 56-
character key is deterministic, collision-tested and never accepts raw string
concatenation. Q-10 and the Publishing `EXTERNAL_EFFECT`, OAuth exchange and
OAuth refresh Q-30/Q-31 FIFO lanes preserve that exact group and the source-
monotonic PublisherConnection safety sequence. Separate FIFO lanes cannot by
themselves order one another, so each receipt continuation condition-claims the
exact next sequence in DATA-04 before acquiring an effect lease, writing the
DATA-19 checkpoint or calling a provider; an early receipt is retried without
advancing state. Each FIFO handler stops at the first failed record in a group
and returns that record plus all later unprocessed records. No tenant receives
a global ordering lock.

### Admission and fairness

The shared cell applies controls in layers:

| Layer | Pool control |
| --- | --- |
| Edge | WAF abuse controls plus authenticated per-tenant request/token-bucket limits |
| Application | entitlement-based operation, payload, import, run, in-flight and daily budget reservations |
| Queue | tenant message-group/fairness key, bounded batch, per-task maximum concurrency, backlog/age circuit |
| Lambda | reserved concurrency by workload; provider-facing event-source maximum concurrency. FN-WRK-23 pins positive candidate/deadline/verdict mapping maxima, caps candidate, and reserves at least their sum so candidate floods cannot borrow terminal-resolution capacity |
| Data | scoped keys, bounded pages/transactions, skew alarms and hot-partition tests |
| Model/provider | per-tenant and cell call/token/spend/latency ceilings with one bounded fallback |
| External publication | per-tenant connection rate and stable idempotency/uncertainty ledger |

Reserved Lambda concurrency is a workload/cell control, not tenant isolation.
API Gateway usage plans are best-effort tier shaping and API keys are not
authentication, so application reservations remain the hard admission boundary.
The scheduler uses weighted or deficit fairness so a large tenant cannot occupy
all available work slots. When supported and validated for the selected queue,
standard SQS messages use the canonical 30-character TenantId as
`MessageGroupId` for fair-queue dwell-time
behavior; FIFO uses the group only where ordering is a real invariant. Except
for mandatory FN-WRK-21 tenant isolation in each activated untrusted-object
context, a
dedicated queue, function, table, key or account is a measured promotion, not
the default pool topology.

Critical/interactive, bulk, replay and deletion work use separate work-class
queues where their starvation and latency requirements differ. SQS fair queues
improve quiet-tenant dwell time; they are not quotas. Lambda `PER_TENANT`
execution-environment isolation is mandatory for FN-WRK-21 and may additionally
be benchmarked for other high-risk
model/content work, but it shares the execution role, does not isolate data,
adds cold-start/cost constraints, and requires a supported trusted invocation
path. API Gateway HTTP API is not such a path; a REST/direct integration must
derive `X-Amz-Tenant-Id` from verified authorization rather than pass through an
untrusted client header. G0 also models active/idle tenant-environment
cardinality and churn against the documented ratio of 2,500 tenant-isolated
environments per 1,000 configured concurrent executions, with throttling alarms,
bounded backoff and quota evidence. The selected Region/invocation-source
support and incompatibility with function URLs, provisioned concurrency,
SnapStart and unsupported event sources are rechecked; this setting is
immutable after function creation and its pricing is not assumed.

Over-limit commands receive a stable throttled/deferred result and safe retry
guidance. Already accepted work remains durable; the system does not silently
drop it. A platform emergency circuit may pause a tenant's dispatch while
preserving its backlog and audit trail.

## 9. Security failure modes and controls

| Failure/attack | Required prevention/detection |
| --- | --- |
| IDOR or guessed aggregate ID | Trusted `TenantContext`; scope-first port/key; response-scope assertion |
| Body/path/header tenant override | Reject mismatch; ignore as authority; malicious contract fixtures |
| Forged/stale membership or wrong cell | JWT validation, membership/placement version, lifecycle check, short staleness bound |
| Repository or GSI forgets tenant | Typed key builder, no raw table client in application, static analyzer and negative canary |
| Cross-tenant idempotency/replay | Scope in API key, inbox, event identity, aggregate version and replay authorization |
| S3 prefix/reference escape | Generated canonical key, bound presign, ownership/hash verification, bucket policy defense |
| Cache/read-model bleed | Scope-first key and projection item; response assertion; paired-tenant tests |
| Queue confused deputy | Trusted producer policy, envelope/destination/scope validation, scoped command |
| Shared OAuth/secret bleed | Tenant-owned envelope, encryption context/reference, no plaintext global cache |
| Model prompt/retrieval bleed | Scoped input/cache/budget/evidence, explicit platform references, hostile corpus |
| Log/metric leak | Opaque tenant ID, redaction, no raw content/token, bounded-cardinality telemetry policy |
| Noisy tenant exhaustion | admission quotas, fairness, bounded batches/concurrency, spend/capacity circuits and promotion |
| Platform-admin escalation | separately allowed client/grant, target scope, reason, TTL, MFA, alert and review |

A shared Lambda execution role does not provide per-tenant row-level IAM by
itself. Initial isolation is enforced by application and repository design plus
tests; IAM remains least-privilege at context/table/prefix where practical.
Assuming a tenant-tagged STS session and `dynamodb:LeadingKeys` for each request
is **Conditional** on an ADR and measured latency, quota, cache-safety and cost.

## 10. Lifecycle, retention, backup, and restore

### Provisioning and suspension

Provisioning first atomically stores only a PlatformScope idempotent
`TenantProvisioningRequest` with its request hash and adapter-generated
prospective ID; this is neither a tenant directory record nor an ID reservation.
The same transaction writes the stable metadata-only DATA-21
`TENANT_BOOTSTRAP` safety-intent outbox item binding the closed, G0-bounded
initial control-plane holding set for DATA-11 account/membership/entitlement,
DATA-16 reservation, DATA-18 journal and every approved tenant-control DATA-21
HTTP safety lane plus the minimal provisioned-fact DATA-23 lane needed to
register later holdings/direct negatives, then
returns `202`/status without waiting on SQS. The tenant-api has no Q-30
permission. The exact source/action FN-EVT-10 DATA-21 dispatcher—or FN-EVT-11 overdue
reconciler after a missing stream/send—delivers that stable CMD-TEN-021/message
ID through the one bound Q-30 lane. The exact FN-WRK-27 Q-31 continuation verifies SEC-32
RES-TEN-002 and may invoke only FN-WRK-29's immutable bootstrap alias. Only then
does that broker alias execute the single named `TENANT_BOOTSTRAP_TRANSITION`
Tenant Management `TransactWriteItems`
condition-check that exact receipt and
request version, condition-create the never-reuse DATA-16 ID reservation, new
`TenantAccount`, eligible cell, entitlement, initial membership and first
sequence-conditioned DATA-18 entry, create every bound control-plane
`TenantDataHolding` including those DATA-21 lane families, complete the request,
and the minimal `tenant.provisioned` DATA-23 lane holding registration only,
and append audit/
outbox evidence that cannot fan out or create a data holding. Every created item
binds the same prospective ID, request version/hash and receipt; the transaction
cannot include a second request/tenant, business/derived record or provider
effect. It does not emit
`tenant.provisioned.v1`. Each initial holding uses an exact
`HOLDING_REGISTRATION` receipt and FN-WRK-27 continuation. FN-WRK-29's matching
holding-registration alias strongly reloads the immutable required-holding
manifest and versioned coverage checklist, condition-registers exactly one
expected holding and advances one checklist revision. The last
holding-registration transaction—whose post-state exactly equals the frozen
count/hash—also commits protected `active` plus stable EVT-TEN-011 in the
already registered DATA-23 lane. Conditional conflicts cause a strong-read
retry; a crash before the transaction leaves Q-31 unacknowledged, while a crash
after it makes redelivery an idempotent no-op. No separate finalizer or timer is
required. A receipt without this local commit still reserves/denies that
ID during recovery; a local reservation without a receipt is impossible. Any
existing receipt/reservation/tombstone or sequence conflict fails closed without
choosing a replacement ID. This is a same-context aggregate-family transaction,
not a cross-context write, and is the sole closed PlatformScope-to-TenantScope
transaction exception. While the tenant remains `provisioning`, each initial
context/derived family obtains its own holding receipt and registers the holding
before creating that copy; only the transaction that completes the full
receipted/registered checklist permits `active`,
business writes and `tenant.provisioned.v1` fan-out. A crash between account
creation and holding registration leaves the tenant non-serving and cannot
create a projection/object/cache copy.
Later entitlement/context activation, migration, restore or placement likewise
registers its holding under the current lifecycle/tenant epoch before any copy
or write. A later context/action DATA-21 lane—Publishing OAuth included—must
first obtain `HOLDING_REGISTRATION` through an already registered tenant-control
lane, register its tenant-leading inventory/retention disposition, and only then
activate its API/dispatcher. Offboarding freeze rejects new registrations.

A membership/grant or entitlement increase is a normal one-scope transaction
only while the current lifecycle/fence/readiness checks pass. A revoke, grant
reduction or entitlement reduction is instead an HTTP-origin direct negative:
tenant-api atomically stores the expected-version pending delta plus a stable
metadata-only DATA-21 `SECURITY_NEGATIVE`, returns `202`, and cannot publish
`changed`. Exact FN-EVT-10/11 hand it to Q-30 and only the action-specific
FN-WRK-27 Q-31 continuation may invoke its receipt-bound reduction alias.
FN-WRK-29 alone condition-commits protected DATA-11/DATA-18 and `changed`.

Suspension begins by atomically storing
`lifecycle_start_receipt_pending`, the immutable expected tenant/version/epoch
and frozen required-context-set hash, plus DATA-21 `LIFECYCLE_START_FENCE`.
Only after the exact start receipt is claimed may FN-WRK-13B invoke the broker
start alias. FN-WRK-29 enters `suspending` and commits the Q-16 DATA-22 intent;
FN-EVT-13/14 delivery makes access-reducing context-fence work eligible. That state
records both `expectedTenantEpoch` and the
new `fenceTenantEpoch`, plus the versioned required-context set. Each fence
command and acknowledgement echoes those values and its target context/authority
epoch plus the accepted-work continuation and external-effect lease evidence.
After all required local fences are durable and all irreversible effects are
reconciled, FN-WRK-13A persists/sends a distinct final `SECURITY_NEGATIVE`.
Only its exact FN-WRK-13B continuation may invoke the final broker alias after
claiming that receipt; FN-WRK-29 advances the public tenant epoch/state to
`suspended` and appends DATA-18;
retries are idempotent and a disagreement is quarantined. Old queued work cannot
cross that fence, while paused durable intents are reissued with current epochs
only after explicit reactivation. Suspension rejects new
commands and external effects,
preserves evidence, and allows only explicitly approved read/export/support
operations. Reactivation is a separate access-increasing, explicit audited
one-scope transition only after every current fence/readiness/epoch check passes
and before offboarding begins.

### Offboarding and erasure

The least-privilege FN-WRK-18A `tenant-offboarding-safety-intent-producer` freezes every open
`TenantDataHolding` and its versioned participant/runtime but has no
tenant-data-store access. A holding plus its independent SEC-32 safety receipt
are registered before any authoritative,
shadow, quarantined, staging, restore, old-cell, rollback/export or
legacy-retention copy is created. Registered participants also include every
read-model, connection, DATA-15 identity/access projection, activated
cache/model-evidence family that retains tenant data, and every tenant-scoped
DATA-21 safety, DATA-22 command-control/leaf and DATA-23 semantic-fact lane. All inventories
distinguish pending, delivered, locally claimed/committed, terminal and retained
items. A participant cannot delete pending work or the current offboarding
safety/erasure/cleanup command evidence. DATA-21 becomes erasable only after
Q-30 delivery, Q-31 local claim/source commit and approved retention; DATA-22
only after target command claim/terminal result, controller coverage claim and
approved retention. No new DATA-22/23 holding may appear after freeze; cleanup
reuses its pre-registered lane. DATA-23 remains until source-terminal, published
and retained disposition. Independent absence closes each lane without a self-
referential cleanup command. Every DATA-15 subject item
is written or removed in one transaction with a tenant-led reverse inventory
item; only that projection writer role can mutate either shape. Offboarding
freezes membership projection updates, reconciles the authoritative DATA-11
membership set, deletes every exact subject/reverse pair, and requires an
independent bounded reverse-inventory plus exact-subject absence result. A
missing pair or count/hash disagreement blocks tombstoning and triggers a
privileged projection rebuild; normal/bootstrap roles never receive `Scan`.
Participant work is physically split per holding. Each export/erasure/cleanup
wave commits exactly one frozen-manifest DATA-22 control; FN-WRK-30 alone pages
stable participant leaves, and the next stage requires complete count/hash/high-
water coverage. An exact Q-22 export lane
invokes `tenant-data-export-worker-<participant>`, whose actual role is denied
all table/object/cache/token/connection deletion and multipart abort. Only the
receipt-gated broker transaction may create the erasure control; its paged leaf
and fixed dispatcher reach `tenant-data-erasure-worker-<participant>`, which can
stage-delete only that participant's allowlist. After central staged-ack claim,
a different cleanup control/leaf reaches `tenant-data-cleanup-worker-<participant>`,
which deletes only enumerated lifecycle inbox/outbox/marker identities and
emits no self-retaining acknowledgement. Queue ARN fixes schema/producer before
parsing; API/A/B/broker cannot send Q-22 directly.

Still-authoritative Node participants implement the same physical credential
split through LEG-03/ART-17: separate export, erasure and cleanup deployables and
inbox collections. Export is actually denied delete/abort/cleanup; erasure is
reachable only from its receipt-gated route; cleanup can touch only residual
marker identities. LEG-01 separately covers protected control/effect producer
versus continuation identities, and LEG-02 independently verifies Mongo/object/
cache holdings. A body action or bridge cannot select another credential or
fabricate an acknowledgement/absence result. Retention-only stores such as minimized logs are
declared separately with their non-selective retention policy and cannot be
silently omitted from the signed manifest.

After export and before erasure, context-local read gates, new broker
part-capability issuance and completion are fenced in durable context state.
Static S3 policy permits only named application/erasure roles and caps presign
signature age; no runtime actor has `s3:PutBucketPolicy`. The controller waits
through the maximum configured `UploadPart` signature age plus in-flight request
window and repeatedly aborts/reconciles live multipart uploads and parts until
none remain. A late in-flight part cannot become readable because only the
fenced broker can complete the upload. The fence remains through tombstone;
there is no bucket-wide mutable deny set or removal race.

For versioned S3 holdings, an S3 Inventory may seed bulk work but is never
terminal evidence. Deletion uses paginated live `ListObjectVersions` and
`ListMultipartUploads`/`ListParts`, applies legal-hold/Object-Lock policy, and uses
scoped `DeleteObjectVersion` to remove every permitted version and delete marker;
an unversioned `DeleteObject` is not erasure. The independent verifier proves no
current or noncurrent version/delete marker remains under the generated tenant
prefix using repeated live listings after the deny/quiescence fence and records
any legally retained version explicitly.

Erasure is deliberately two phase so the acknowledgement cannot keep its own
inventory non-empty forever. The participant worker first deletes business and
derived tenant data but retains only its bounded lifecycle inbox/outbox/marker.
After the controller durably claims that staged acknowledgement in DATA-11, it
sends an idempotent cleanup command that conditionally deletes those residual
rows and emits no participant-local ack. A separately permissioned, read-only
`tenant-erasure-verifier-<participant>` then checks every fixed inventory bucket,
prefix/cache/connection family and the approved privileged absence path. It
sends a deterministic SEC-27 result to its participant-specific Q-23 absence
lane; that immutable queue ARN binds verifier/participant/schema before parsing,
and failure to send causes a retry. Control, participant export and erasure acks
use their own Q-23 lanes, so an allowed producer cannot impersonate another
contract. Only that centrally claimed absence evidence closes the holding. Minimal
queue/log identifiers that cannot be selectively removed follow disclosed
retention and appear in the manifest; no content, credential or object body is
placed in them.

1. Fence new tenant commands and placement changes; stop schedules and provider
   dispatch while preserving accepted-work evidence.
2. Drain, cancel or reconcile scoped runs, outbox/inbox, DLQs, external effects
   and credentials according to policy.
3. Resolve legal hold, retention, export and customer-verification requirements;
   collect the complete durable per-holding/participant export acknowledgement
   set.
4. Canonicalize the `ERASURE_START_FENCE` intent with tenant/run, frozen holding set,
   expected DATA-11/16/18 sequences, RecoveryAuthEpoch and manifest hash; obtain
   and locally condition-claim the exact off-account S3-02/DATA-20/SEC-32 receipt.
   Until then, no participant erasure/cleanup command is claimable and the
   tenant remains fenced/non-serving.
5. Delete or crypto-erase tenant-owned items, objects, projections, caches,
   connections and provider tokens by a versioned context inventory, then
   run staged erasure, residual-marker cleanup and independent verification, then
   collect the complete central stable-empty per-holding/participant evidence
   set. The
   independently retained `TenantErasureRecord`/never-reuse ledger, DATA-18
   security/holding recovery journal and required legal/audit evidence are
   excluded from the tenant deletion role and retained under their approved
   minimized policy. DATA-19 effect checkpoints follow their registered
   retention/erasure disposition and are not silently omitted. DATA-21 lane
   holdings are independently inventoried: terminal expired items are erased and
   verified, while exact terminal/off-account-reconcile evidence remains an
   explicit `retained_until` disposition and closes only after policy expiry plus
   independent absence proof.
6. Prove counts, hashes, tombstones/references and residual searches. Before the
   terminal step, each approved legal-hold/retention/deletion decision is a
   sequence-conditioned immutable DATA-16 entry written only by the
   offboarding controller and coupled to the corresponding DATA-11/DATA-18 run
   transition. It precomputes the exact next DATA-11/16/18 versions and terminal
   manifest hash, persists an `ERASURE_TERMINAL_INTENT` through Q-30, and verifies the
   matching S3-02 version/checksum/retention, DATA-20 revision and SEC-32 receipt.
   One final Tenant Management transaction condition-checks that receipt, binds the immutable
   aggregate deletion manifest and approvals, advances `TenantAccount` from
   `verifying` to `tombstoned`, appends the unique independent
   `TenantErasureRecord` tombstone and matching DATA-18 lifecycle holding-closure
   or approved retained-disposition entries, completes the `TenantOffboardingRun`, and writes the
   `tenant.erasure.completed.v1` outbox item; no completed fact can precede the
   terminal tombstone or its independent receipt. A receipt followed by a source
   crash remains a conservative recovery deny; it cannot resurrect an active
   tenant.
   Missing, duplicate, conflicting or fabricated acknowledgements leave the run
   non-serving and quarantined.

Platform facts and evidence shared lawfully with other tenants are not deleted
as if the departing tenant owned them. DynamoDB TTL is not the erasure workflow.

Platform facts never acquire tenant scope implicitly. Where a shared source or
CPO fact must trigger tenant work, a named fan-out planner queries a
fixed-shard, worker-only cell subscription index, reloads tenant
lifecycle/placement/admission, and emits one idempotent tenant command containing
the immutable platform fact identity and revision. Its stable idempotency key is
`(platformFactId, platformFactRevision, tenantId, subscriptionId,
subscriptionVersion, commandType)`; a later revision or a second valid watch
cannot collide with earlier work. It uses fair leases and bounded pages;
the planner cannot write either platform authority or tenant business state.

### Restore

DynamoDB PITR restores a shared table to a new table; it does not perform an
in-place single-tenant rollback. A tenant restore therefore restores to an
isolated/quarantined table, filters and validates exact tenant-prefixed records,
reconciles S3 versions and event evidence, transforms under a versioned tool,
and imports through fenced domain-owned repair commands or an approved offline
migrator. It never overwrites live pooled authority blindly. Whole-cell and
single-tenant restore drills record time, count/hash/reference reconciliation,
cross-tenant exclusion and approvers.
Ephemeral, disabled-by-default FN-OPS-03A `restore-safety-intent-producer` consumes only the
operator-approved CMD-TEN-019 under SEC-07 while routes, event mappings,
schedules and writers remain fenced. It binds an exact recovery run/scope and
DATA-16/18/19/20 checkpoints, invokes sequence-conditioned domain recovery ports,
persists `recovery_epoch_receipt_pending`, sends exact Q-30, and emits
ready/blocked evidence; it cannot consume Q-31, mutate RecoveryAuthEpoch/DATA-18
or enable traffic. Its ORG-11
audit session is read-only. Before the final access-reducing RecoveryAuthEpoch
advance, separately deployed FN-OPS-03B consumes only the exact Q-31, has no
Q-27/audit/Q-30/raw protected authority, verifies/claims SEC-32 and invokes only
FN-WRK-29's recovery-epoch alias. The broker alone commits epoch/DATA-18.
Shared code is allowed; functions/roles are not. Receipt
outage keeps all routes fenced.
Before reading a source-account recovery point, recovery loads independently
administered recovery-Region DATA-20 and enumerates/verifies its S3-02 WORM
objects and SEC-32 receipts. Tenant-ID/holding creations are materialized;
security-negative and erasure intents become deny/fence state; every external-
effect intent is reconciled before retry. A gap, receipt/object/index mismatch or
unknown intent class keeps that tenant/connection non-serving. Before any
restored table/object set can serve traffic, the immutable
`TenantErasureRecord` ledger from its independently retained Tenant Management
store/Object-Lock evidence copy is replayed so a backup cannot resurrect a
deleted or fenced tenant. It is never restored from the same recovery point as
the tenant-control table under repair. Recovery derives the source snapshot gap
from the independently precommitted safety head plus checkpoints and replays
every sequenced DATA-18 membership/grant
revocation, lifecycle/offboarding, entitlement reduction, placement/authority,
recovery-auth-epoch and holding registration/closure entry. A new independently
retained `RecoveryAuthEpoch` invalidates every pre-recovery token at admission
and forces reauthentication; issuer signature/expiry or Cognito revocation alone
cannot authorize an old token. A missing journal sequence leaves the tenant
non-serving.

Before activation, recovery rebuilds and reconciles every `TenantDataHolding`
against DATA-18, the configured participant/location catalogue, restore
manifests and privileged live table/object/cache/connection inventories. Any
unmatched copy blocks serving and offboarding. The recovery gap is enumerated
from the independently retained, sequence-checked DATA-19 effect journal,
including attempts absent from the restored business table. Every
non-idempotent provider or OAuth intent whose accepted/attempt/result interval
overlaps the gap is marked `uncertain` and reconciled against exhaustive
provider evidence or human account review; a restored `pending` row or missing
result never authorizes a create replay. If journal completeness or
provider/account reconciliation cannot be proven, that connection and tenant
remain non-serving.
Every activated DATA-21 lane and its DATA-04/11 source pending family are part of
R0A/R0B. Because per-table recovery points are not atomic, recovery compares
them in both directions before FN-EVT-10/11 enablement. Source pending with a
missing outbox deterministically reconstructs the exact item only from persisted
stable ID/hash/lane version; outbox without source is quarantined and never
dispatched. Existing off-account receipt evidence is applied conservatively—an
orphan bootstrap reserves/denies the ID and an orphan OAuth intent requires a
new ceremony—rather than inventing credentials or effects. Any mismatch blocks
serving. Drills inject both split-recovery directions and a stream-wake loss.
Because the inventory GSI is eventually consistent, live offboarding first
fences writers, drains streams/outbox, queries every fixed inventory bucket to a
stable empty result, and then proves absence with a separately authorized,
time-bounded export or scan. A quarantine restore may be scanned only by the
recovery role. Tenant APIs and normal business roles never receive `Scan`.

## 11. Observability, metering, and cost allocation

JSON logs and traces carry `tenantId`, `cellId`, scope kind, correlation,
operation, outcome and policy version where applicable. `TenantId` is opaque and
non-PII; raw payloads, prompts, locations, credentials and tokens remain absent.
The deliberate exception is the hostile-input scan sandbox: it has no
application Logs permission or log group because parser compromise would turn
logs into an exfiltration/non-selective-retention path. Lambda service metrics
and bounded non-parsing supervisor telemetry provide its operational signal;
CI must preserve this denial rather than adding a generic logging policy.

Do not create an unbounded CloudWatch custom-metric dimension per tenant.
Cell/workload SLO metrics remain bounded-cardinality. Tenant investigation and
usage use structured logs/EMF where appropriate, a scoped usage ledger, sampled
traces, and top-N/noisy-neighbor reports. Alerts name the owning runbook and
preserve evidence for a tenant-impact analysis.

New Go instrumentation uses OpenTelemetry/ADOT. The AWS X-Ray SDK/daemon support
timeline is rechecked before implementation; the legacy SDK path is not added to
new code.

Pool cost attribution is an estimate, not a billing authority. Record scoped
request counts, Lambda duration, queue work, model tokens/provider cost, stored
bytes, egress and external calls, then allocate shared baseline costs using an
approved policy. Per-tenant budgets and circuits use conservative reservations
and reconcile actual usage. Commercial billing requires a separate domain and
finance-approved invariants.

## 12. Migration and placement evolution

### Current platform to initial pool

- Inventory every current record as `TenantScope` or `PlatformScope`. Existing
  single-customer tenant-owned data receives one canonical **legacy tenant ID**;
  missing scope is rejected at runtime. A default is permitted only inside the
  versioned offline migrator.
- Current CPO routes that use the word `tenant` for worker orchestration are not
  evidence of SaaS tenancy. The target calls that concept a **CPO execution
  shard**; immutable current-platform snapshots are not rewritten.
- Transform and reconcile by tenant, bounded context, item/object/event version,
  count, hash and reference. Platform facts migrate separately.
- Shadow reads compare exact tenant scopes. The authority epoch/fence permits
  one writer only; migration does not introduce a dual writer.
- A tenant/context cutover uses `TenantAuthorityBinding`; a `PlatformScope`
  cutover uses the platform-owning context's `PlatformAuthorityBinding`. Both
  advance a scope-specific authority epoch copied to that context's local
  `ScopeAuthorityFence`; platform events carry it even though they omit tenant
  lifecycle and placement fields.

### Pool to cell or silo

Promotion preserves `TenantId` and contracts:

1. Create target cell/silo with eligible Region, keys, quotas and policies.
2. Record a pending placement epoch and register each target
   `TenantDataHolding` before copying. For each context, an ephemeral,
   least-privilege `tenant-placement-data-worker-<context>` receives an
   exact-tenant/expected-epoch command, reads only the source tenant inventory,
   writes only pending-placement records/objects through that context's
   migration port, and replays bounded deltas. Pending rows bind the proposed
   epoch, are excluded from active CELL/due/outbox indexes and dispatcher stream
   filters, and fail every business read/write fence; objects use a pending
   prefix. Historical inbox/outbox state is evidence, never replayable target
   intent. It cannot change central placement, context authority or routing; only
   CMD-TEN-018 may conditionally flip its context-local target placement fence
   after the activation manifest. Its SEC-25 role expires after reconciliation.
3. Validate pre-copy counts/hashes/references, event positions and no foreign
   scope. Each target context emits `target.prepared` evidence; it is not yet
   allowed to serve.
4. Only after the complete prepared set does the placement controller persist a
   `PLACEMENT_START_FENCE` pending intent binding tenant, expected/proposed
   placement/authority epochs, frozen context set and source/target cells, send
   Q-30 and acknowledge. Its exact Q-31 continuation verifies SEC-32; only then
   may it send each source context a placement-fence command binding expected/new placement
   epochs and source/target cells. Each source first closes new work/effect
   leases, drains or classifies every accepted intent, reconciles irreversible
   effects, and freezes a continuation manifest. Its acknowledgement carries
   that manifest plus the final stream/outbox watermark. The controller then
   sends a finalize command to each
   target data worker; it applies deltas through that exact source-fence
   watermark, reconciles again, and emits a new context-qualified `target.ready`
   fact bound to the source-fence fact/watermark.
5. After the complete source-fenced and final target-ready sets agree, Tenant
   Management conditionally advances the proposed placement to `activating` but
   issues no business token/route. The controller sends each target context an
   activation command. The same scoped
   `tenant-placement-data-worker-<context>` materializes active indexes from
   the pending inventory, moves/binds object references, flips the local
   placement fence to the proposed placement epoch and proposed context
   authority epoch, and writes an activation acknowledgement only after the
   activation manifest is complete. Target workers still reload central state,
   so `activating` cannot execute business work.
6. Only after every target context has activated does the placement controller
   compute the exact final placement/authority/DATA-18 versions, persist a
   security-negative pending intent through its Q-30 lane, and verify the
   matching SEC-32 RES-TEN-002 from Q-31. Only then may one conditional Tenant
   Management transaction, bound to that receipt, advance `TenantPlacement` to
   the target/active epoch, advance
   every moved context's `TenantAuthorityBinding` to its target writer/authority
   epoch, append the sequence-conditioned DATA-18 placement/authority recovery
   entry, and write the audit/outbox record. The enabled context set is bounded
   at G0 so this commit fits one DynamoDB transaction; exceeding that bound is a
   blocking architecture decision, not a partial-update fallback. Only after
   this commit may the router issue traffic/new tokens and rematerialize paused
   accepted intents with new command IDs/current epochs but their original
   semantic idempotency identities. Missing, duplicate or
   disagreeing prepared/fenced/ready/activated acknowledgements leave placement
   non-serving and are idempotently retryable.
7. Roll forward or fence every activated target before restoring source
   placement. An aborted or rolled-back target remains an open
   `TenantDataHolding` until its pending/active copies receive verified cleanup
   or an approved retention disposition. Never let two
   cells accept the same placement epoch for one tenant; the tenant lifecycle
   epoch remains a separate suspension/offboarding fence.

Promotion triggers are numeric and agreed at G0: sustained share of cell
requests/concurrency/write capacity/queue dwell/model spend, measurable p95/p99
impact on conforming tenants, regulatory or residency boundary, customer-owned
KMS/account requirement, or stricter RPO/RTO. A sales tier name alone is not a
technical isolation claim.

## 13. Verification and release gates

### Required automated evidence

- Property/fuzz tests explicitly generate `Tenant A`, `Tenant B`, and
  `PlatformScope` fixtures and prove no read, write, event, cache, object, model
  or response crosses scope.
- Contract tests attack body/path/header tenant mismatch, forged/stale tokens,
  removed membership, suspended tenant and wrong placement epoch.
- Identical aggregate IDs, command idempotency keys, event IDs, content hashes,
  provider connections and pagination cursors in different tenants remain
  independent.
- Key/index fixtures reject tenant-less PKs/GSIs, scans and unbounded queries.
- S3 tests cover traversal, Unicode/encoding, copied references, attempts to
  widen/replay an exact part/version capability, signature-age/checksum/length
  enforcement, upload-lease/quota abuse, and deletion of every version/delete
  marker. Hostile-input tests cover sandbox credential/egress/log denial,
  mandatory `PER_TENANT` configuration/tenant-ID and cross-tenant warm-reuse
  persistence denial, response-size/schema/profile/capacity limits, raw Q-29
  source/account/Region/plan/bucket/version/eTag mismatch, early-before-GSI and
  forged/missing/duplicate/late/disagreeing GuardDuty results, RES-OBJ-002
  conflict semantics, cross-lane producer impersonation (candidate as verdict,
  reconciler as verdict and normalizer as deadline), queue-ARN/schema binding,
  SEC-29 canonicalization/key rotation/revocation,
  normalizer/supervisor/promoter role separation and copy-before-pin recovery;
  cache/read-model tests use paired tenants.
- Event tests inject duplicate, delayed, out-of-order, misrouted and replayed
  envelopes across tenants and prove one scoped effect.
- CPO tests race watch removal/version change against an eventual subscription
  index; the comparison transaction rejects stale watch/version commands while
  allowing two distinct valid watches for the same fact revision.
- Load/skew tests make one tenant dominate traffic, queue work, DynamoDB and
  model budgets while verifying the tenant-impact objective for conforming
  tenants.
- Restore, export, offboarding/legal-hold, pool-to-cell fencing, rollback and
  cross-tenant exclusion are rehearsed with production-shaped synthetic data.

### Gates

| Gate | Pooled-tenancy exit evidence |
| --- | --- |
| G0 | Accepted tenancy/data/identity/placement ADRs, measured distributions, tenant-impact objective, classification and promotion thresholds |
| G1 | `TenantId`, `DataScope`, `TenantContext`, scope-first port/key analyzer and negative fixtures |
| G2 | Tenant-bound auth, tables/GSIs/S3/events/inbox/outbox/cache, quotas/fairness, alarms and isolated restore proof |
| G3–G7 | Every added context/API/worker/model/provider supplies paired-tenant security, skew, budget and lifecycle evidence |
| G8 | Each migration cohort reconciles its tenant or platform authority binding/epoch; tenant placement epoch is separate; rollback is scope-safe |
| G9 | Production-shaped noisy-neighbor, offboarding, restore and pool-to-cell game days meet approved targets |

Any cross-tenant disclosure or mutation, missing scope, unbounded tenant metric,
unfenced placement, or inability to restore/delete one tenant blocks promotion.

## 14. Alternatives and rejected shortcuts

| Alternative | Decision |
| --- | --- |
| Silo every tenant from launch | Rejected initially: strongest isolation but high fixed cost and operational/cardinality burden for an unmeasured early workload |
| Bridge model with selected silo tenants | Conditional: implement only after a promotion trigger and placement ADR |
| One table for every context and tenant | Rejected: couples bounded-context ownership, transactions, IAM, migrations and blast radius |
| One table per tenant in the pool | Rejected initially: resource and deployment cardinality undermines pooling; reconsider only for measured isolation needs |
| Client-supplied `X-Tenant-ID` as authority | Rejected: enables confused-deputy and IDOR failures |
| Sentinel tenant named `global` | Rejected: use the distinct `PlatformScope` type |
| Scan then filter by tenant | Rejected: leaks timing/capacity and can return foreign data; scope must be in the key/query |
| Global cache or cross-tenant semantic/vector memory | Rejected: authority and disclosure risk; explicit platform reference data is the only shared namespace |
| Per-tenant CloudWatch metric dimension for all telemetry | Rejected: unbounded cardinality and cost; use usage evidence/top-N analysis |
| Assume shared-role IAM enforces DynamoDB tenant rows | Rejected: application/repository isolation is mandatory; dynamic session enforcement is conditional |
| Restore selected records directly into the live table | Rejected: restore to isolation, filter/reconcile, then use fenced repair/import |

## 15. Primary AWS references

- [AWS SaaS Tenant Isolation Strategies](https://docs.aws.amazon.com/whitepapers/latest/saas-tenant-isolation-strategies/welcome.html)
- [AWS Well-Architected SaaS Lens](https://docs.aws.amazon.com/wellarchitected/latest/saas-lens/saas-lens.html)
- [Amazon Cognito multi-tenancy approaches](https://docs.aws.amazon.com/cognito/latest/developerguide/bp_user-pool-based-multi-tenancy.html)
- [Verifying Cognito JWTs and access-token client IDs](https://docs.aws.amazon.com/cognito/latest/developerguide/amazon-cognito-user-pools-using-tokens-verifying-a-jwt.html)
- [Cognito pre-token-generation access-token customization](https://docs.aws.amazon.com/cognito/latest/developerguide/user-pool-lambda-pre-token-generation.html)
- [API Gateway usage-plan limits are best effort](https://docs.aws.amazon.com/apigateway/latest/developerguide/api-gateway-api-usage-plans.html)
- [Lambda tenant isolation](https://docs.aws.amazon.com/lambda/latest/dg/tenant-isolation.html)
- [CloudFormation Lambda `TenancyConfig`](https://docs.aws.amazon.com/AWSCloudFormation/latest/TemplateReference/aws-properties-lambda-function-tenancyconfig.html)
- [Lambda tenant-isolation throttling](https://docs.aws.amazon.com/lambda/latest/dg/tenant-isolation-troubleshooting.html)
- [DynamoDB multitenancy building blocks](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/data-modeling-blocks.html#data-modeling-blocks-multi-tenancy)
- [DynamoDB fine-grained access control](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/specifying-conditions.html)
- [DynamoDB Query key conditions](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/Query.KeyConditionExpressions.html)
- [SQS fair queues](https://docs.aws.amazon.com/AWSSimpleQueueService/latest/SQSDeveloperGuide/sqs-fair-queues.html)
- [DynamoDB point-in-time recovery](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/PointInTimeRecovery.html)
- [DynamoDB PITR restore behavior](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/pointintimerecovery_restores.html)
- [S3 presigned URL behavior](https://docs.aws.amazon.com/AmazonS3/latest/userguide/using-presigned-url.html)
- [S3 conditional-write enforcement](https://docs.aws.amazon.com/AmazonS3/latest/userguide/conditional-writes-enforce.html)
- [GuardDuty Malware Protection for S3 processing and result delivery](https://docs.aws.amazon.com/guardduty/latest/ug/how-malware-protection-for-s3-gdu-works.html)
- [GuardDuty S3 scan-result EventBridge events](https://docs.aws.amazon.com/guardduty/latest/ug/monitor-with-eventbridge-s3-malware-protection.html)
- [EventBridge event structure and reserved `aws.*` source namespace](https://docs.aws.amazon.com/eventbridge/latest/ref/events-structure.html)
- [`PutEventsRequestEntry` default-bus behavior](https://docs.aws.amazon.com/eventbridge/latest/APIReference/API_PutEventsRequestEntry.html)
- [EventBridge IAM condition keys for producers](https://docs.aws.amazon.com/eventbridge/latest/userguide/eb-use-conditions.html)
- [Set-safe EventBridge custom-bus producer policy example](https://docs.aws.amazon.com/eventbridge/latest/userguide/eb-event-bus-example-policy-cross-account-custom-bus-source.html)
- [GuardDuty Malware Protection for S3 quotas](https://docs.aws.amazon.com/guardduty/latest/ug/malware-protection-s3-quotas-guardduty.html)
- [S3 `CopyObject` limit](https://docs.aws.amazon.com/AmazonS3/latest/API/API_CopyObject.html)
- [AmazonProvidedDNS rules and SG/NACL filtering limitation](https://docs.aws.amazon.com/vpc/latest/userguide/AmazonDNS-concepts.html)
- [Route 53 Resolver DNS Firewall](https://docs.aws.amazon.com/Route53/latest/DeveloperGuide/resolver-dns-firewall.html)
- [S3 server-access log fields](https://docs.aws.amazon.com/AmazonS3/latest/userguide/LogFormat.html)
- [CloudTrail advanced data-event selectors](https://docs.aws.amazon.com/awscloudtrail/latest/userguide/filtering-data-events.html)
- [Cognito user-pool AWS WAF association](https://docs.aws.amazon.com/cognito/latest/developerguide/user-pool-waf.html)
- [Cognito user-pool deletion protection](https://docs.aws.amazon.com/cognito/latest/developerguide/user-pool-settings-deletion-protection.html)
- [CloudWatch EMF dimensions and metrics](https://docs.aws.amazon.com/AmazonCloudWatch/latest/monitoring/CloudWatch_Embedded_Metric_Format_Specification.html)
- [AWS X-Ray SDK and daemon support timeline](https://docs.aws.amazon.com/xray/latest/devguide/xray-sdk-daemon-timeline.html)
