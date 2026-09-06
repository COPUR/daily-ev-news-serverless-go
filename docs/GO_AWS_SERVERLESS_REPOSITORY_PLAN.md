# Go Native AWS Serverless Repository Plan

Status: Proposed; implementation and migration are not authorized
Last reviewed: 2026-09-01

## Decision frame

The private `daily-ev-news-serverless-go` repository exists as a pre-G0
architecture and evidence container. Adding an application scaffold, Go module,
AWS deployment authority, or migration capability is permitted only after the
feasibility gates in this plan pass. The proposed application runtime is Go,
compiled for `linux/arm64`, and run on AWS Lambda's `provided.al2023` OS-only
runtime. "Amazon runtime 2023" is not a Go managed runtime name: the precise
Lambda runtime is `provided.al2023`.

This document does not replace the current Node.js modular monolith, authorize a
production deployment, or authorize moving MongoDB data. Until a cutover ADR is
approved, the current repository and MongoDB remain authoritative. The first Go
deliverables are benchmarks and read-only shadow paths.

The detailed [AWS serverless architecture package](aws-serverless/README.md) is
the normative expansion of this decision frame. It contains the solution views,
all BOMs, refined domain/contracts, security/operations, CI/CD, implementation
WBS and traceability. The frozen PlantUML/render pairs are provenance-preserved
historical views, not complete post-Pool/safety architecture. Where this older
summary is less specific, the detailed narrative package controls the proposed target.
The default proposed tenant model is **Pool**: one shared cell per environment
initially, with trusted tenant context and scope-qualified application/data/event
paths. [Pool multi-tenant architecture](aws-serverless/POOL_MULTI_TENANT_ARCHITECTURE.md)
is normative. Another cell or Silo is Conditional and does not authorize itself.

## Goals and non-goals

### Goals

- Preserve DDD and hexagonal boundaries while giving independently different
  workloads separate IAM, scaling, timeout, retry, and deployment policies.
- Produce small static Arm binaries with predictable cold-start behavior.
- Make every asynchronous state change recoverable, idempotent, and observable.
- Build once and promote the same verified artifact through development, staging,
  and production.
- Keep model output advisory and require deterministic validation and human
  authority for external publication.
- Establish measured cost, latency, capacity, recovery, and migration gates
  before replacing any current capability.
- Prove Tenant A/Tenant B/Platform isolation, hard admission, fair async work,
  tenant lifecycle/restore and a measured pool-to-cell/silo escape path.

### Non-goals

- A Lambda per HTTP route or per line of application logic.
- A generic agent runtime, autonomous infrastructure mutation, or direct provider
  SDK usage inside business contexts.
- Browser automation or long-running scraping inside Lambda without workload
  evidence. Browser-heavy acquisition belongs in an ECS Fargate or AWS Batch
  adapter if it cannot meet Lambda's package, duration, memory, and reliability
  envelope.
- A single shared database model that lets one context mutate another context's
  records.
- A table, bucket, key, queue, function, stack or code fork per tenant by default,
  or a claim that shared Cognito/Lambda IAM automatically isolates tenant rows.
- Claims of exactly-once delivery. AWS event delivery and the proposed outbox are
  at least once; business effects must be idempotent.
- Multi-Region active/active, DynamoDB global tables, Redis, OpenSearch, or
  provisioned concurrency in the first release.
- Copying APK identity, bypassing EPDK's WAF/TLS policy, or treating an APK signing
  certificate as a client TLS credential. Live EPDK access still requires an
  authorized upstream policy/network path.

## Workload evidence required

The design cannot be approved from request counts alone. Phase 0 must capture the
following production-shaped variables from the current system and retain the
fixture set used to measure them:

| Variable | Evidence required |
| --- | --- |
| Synchronous traffic | requests/month, peak requests/second, burst duration, payload percentiles, latency SLO |
| Acquisition | sources/run, runs/day, response-size percentiles, upstream latency/error/rate-limit distribution |
| Content | articles/day, body-size percentiles, CPU and memory distribution, duplicate rate |
| Publishing | commands/day, approval expiry, upstream X/API error distribution, uncertain-outcome frequency |
| CPO intelligence | operators, stations/snapshot, update frequency, query shapes, required freshness |
| AI | calls/article, input/output token percentiles, provider latency/error rate, quality acceptance rate, monthly budget |
| Recovery | target RPO/RTO, replay window, maximum acceptable queue age, retained audit period |
| Tenancy/skew | tenant count/tier/residency/membership, per-tenant traffic/data/queue/model/connector/publication distribution, top-tenant share, offboarding/delete/restore volume |

The capacity model must include bursts, retries, duplicate delivery, cold starts,
downstream quotas, slow/dominant tenants and quiet-tenant p95/p99/error/queue-
dwell impact. Average or uniformly distributed traffic is not a concurrency plan.

## Architecture choice

### Selected candidate

- AWS Lambda ZIP functions on `provided.al2023`, `arm64`.
- Regional API Gateway REST API with AWS WAF for the production synchronous
  surface. HTTP API remains a lean Phase 0 comparison only because WAF cannot
  associate with it directly.
- EventBridge Scheduler for time-based triggers.
- SQS fair standard queues with tenant grouping, work-class separation and dead-
  letter queues for buffered work/backpressure; fairness is not a hard quota.
- A custom EventBridge bus for versioned integration-event routing.
- Every EventBridge SQS target and target DLQ uses an explicit customer-managed
  KMS key plus exact rule/source-account queue policy; AWS-owned/default keys are
  rejected. Publication approval lands on durable Standard Q-32 before routing
  to FIFO Q-10.
- Context-owned DynamoDB tenant tables pooled across eligible tenants, plus
  separately permissioned platform-reference families where needed, for
  aggregate state, inbox claims, and outbox records; pooled tenant and platform
  S3 families for immutable raw payloads, article bodies, reports, and artifacts.
- DynamoDB Streams to wake the outbox relay, not as the durable replay archive.
- Step Functions Standard only for workflows that genuinely need durable waits,
  human approval, or multi-step compensation.
- Tenant Management for membership, lifecycle, entitlement, usage reservation,
  placement and writer epochs; one pooled cell per environment initially.
- Canonical server-generated Tenant IDs (`tnt_` plus exactly 26 uppercase
  Crockford ULID characters), one business access token per selected tenant, and
  discriminated workload-cell versus control-plane routing; pseudo cells fail.
- HTTP-origin protected tenant/OAuth actions atomically write source pending
  state plus a separately permissioned metadata-only DATA-21 source/action
  safety outbox. Exact stream/scheduled FN-EVT-10/11 deployments alone hand one
  stable CMD-TEN-021 to one SafetyLaneId-specific Q-30 lane; APIs cannot send
  Q-30 or read the stream.
- An independently administered ORG-11 recovery account/Region records every
  protected precommit intent in S3 Object Lock plus DATA-20, signs SEC-32 and
  returns an exact Q-31 continuation. Initial DATA-21 tenant-control lanes are
  bootstrap holdings; later lane activation requires `HOLDING_REGISTRATION`.
- Production R0B uses same-Organization cross-account/cross-Region advanced
  DynamoDB backup copies plus immutable exports, and a SEC-33 identity recovery
  gate. The primary Region is the only active serving/writer Region; recovery is
  not active/active and stays data-only until identity/authority checks pass.
- Secrets Manager, KMS, CloudWatch, CloudTrail, and AWS Config from the first
  deployed environment; OpenTelemetry/ADOT for any activated trace export.
- AWS SAM/CloudFormation for infrastructure so the application remains Go-native
  without introducing a Node.js IaC runtime.

```mermaid
flowchart LR
  clients["Dashboard / API clients"] --> edge["Regional REST API + WAF"]
  edge --> tenant["Verified tenant context + admission"]
  tenant --> api["Read-only query / context command APIs"]
  schedule["EventBridge Scheduler"] --> ops["Workflow command application"]
  api --> txn["Context-local transaction"]
  api --> safetyTxn["Atomic source pending + metadata-only DATA-21"]
  ops --> txn
  txn --> tables["Pooled context DynamoDB\ntenant-leading aggregate + inbox + outbox"]
  txn --> objects["Tenant/platform scoped S3 objects"]
  tables --> streams["DynamoDB Streams wake-up"]
  streams --> relay["Per-context outbox dispatcher"]
  relay --> bus["EventBridge integration bus"]
  bus --> queues["Per-consumer fair queues + DLQs"]
  queues --> workers["Context / projection / publishing workers"]
  workers --> txn
  workers --> model["Model gateway adapters"]
  reconcile["Scheduled per-context outbox reconciler"] --> bus
  approval["Step Functions coarse workflow"] --> queues
  safetyTxn --> safetyRelay["Exact FN-EVT-10/11 source/action handoff"]
  safetyRelay --> recovery["ORG-11 Q-30 → S3 Object Lock + DATA-20 + SEC-32"]
  recovery --> receipt["Exact Q-31 receipt continuation"]
  receipt --> txn
```

### Alternatives considered

| Alternative | Benefit | Reason not selected as the initial target |
| --- | --- | --- |
| Keep Node.js modular monolith on ECS/EKS | Lowest migration and data risk | Remains the baseline and may win Phase 0; it does not satisfy the requested Go/Lambda experiment |
| Go service on ECS Fargate | Better for browsers, long work, steady traffic, and connection-heavy processes | Higher idle cost and operational surface for short bursty handlers; retain as the heavy-acquisition adapter |
| Lambda container images | Up to 10 GB and easy OS dependency packaging | Larger artifacts and slower distribution; ZIP is preferred for static Go binaries |
| One Lambda for the whole product | Fewer deployable units | Excess IAM scope, shared scaling and retry policy, and wider blast radius |
| Lambda per route | Narrow code units | Deployment sprawl without a business or operational boundary |
| One DynamoDB single table for all contexts | Potentially efficient known access patterns | Couples ownership and migrations; reconsider only with measured access patterns and an ADR |
| Immediate event-first microservices rewrite | Independent deployments | Maximizes migration, consistency, and operational risk before workload evidence exists |
| Silo every tenant from launch | Strong physical isolation | Fixed resource/operations/cardinality cost before evidence; retain as Conditional placement for measured compliance/load/recovery need |

## DDD context map

Platform mechanisms are not business bounded contexts. Event delivery transports
events owned by a business context, and the model gateway is an anti-corruption
boundary around providers.

| Type | Bounded context or capability | Aggregate authority | Integration boundary |
| --- | --- | --- | --- |
| Core | Acquisition | `SourcePolicy`, `PlatformSourceDefinition`, `AcquisitionRun`, `RawItemReceipt`, context-owned `PlatformAuthorityBinding` | Emits `raw.item.accepted.v1`; never writes Content state |
| Core | Content and editorial | `Article` (owns variants, editorial state, and localization decisions) | Consumes accepted raw items; emits normalized/enriched/review events |
| Supporting | Duplicate resolution | `DedupCluster`, `DedupRun` | Returns deterministic cluster decisions through events/application ports |
| Core | Publishing | `DailyPublication`, `PublicationAttempt`, `PublisherConnection`, `ExternalEffectRecoveryRecord` | Accepts only approved, hash-bound content; owns external-delivery ledger and independently retained minimal effect checkpoints |
| Core | CPO intelligence | `OperatorProfile`, `StationSnapshot`, `TariffSnapshot`, `CpoWatch`, `TariffComparison`, context-owned `PlatformAuthorityBinding` | Owns platform station/tariff evidence and separate tenant watches/comparisons; emits versioned CPO facts |
| Supporting | Newsletter | `NewsletterDocument` and versions | Consumes approved content; cannot authorize X publication |
| Supporting | Product catalog | `CatalogImport`, `CatalogProduct` | Owns catalog mutations and publishes rebuildable projections |
| Generic capability | Identity and administration | operator grants, secret references, leases | Authenticates commands; business policies still live in owning contexts; not a business bounded context |
| Supporting | Tenant Management | `TenantProvisioningRequest`, `TenantAccount`, `TenantMembership`, `EntitlementProfile`, `TenantPlacement`, `TenantAuthorityBinding`, `TenantUsageReservation`, `TenantDataHolding`, `TenantSecurityRecoveryRecord`, `TenantExportRun`, `TenantOffboardingRun`, `TenantErasureRecord` | Binds subject to tenant/grants/cell/epochs and governs bootstrap, export-only runs, holdings/lifecycle/recovery; protected DATA-11/16/18 writes exist only behind FN-WRK-29 aliases |
| Supporting security | Recovery Safety Evidence | `SafetyRecoveryIntent` only | In ORG-11, persists deterministic WORM intent/index/receipt evidence and returns one exact continuation; no source transition, business aggregate, provider or delete authority |
| Generic | Event delivery | semantic outbox, DATA-21 safety handoff, physically split DATA-22 command control/fan-out/dispatch, dead letter, replay audit | No business authority; transports validated integration envelopes through deployment-bound routes |
| Generic | Model gateway | task policy and redacted invocation evidence | Provider-neutral outbound port; no publication or infrastructure authority |
| Generic | Workflow operations | `PipelineRun`, recovery commands, and safe progress | Coordinates contexts through commands; never reads their repositories directly |
| Generic platform | Read model | rebuildable projection state only | Consumes owner facts; never becomes command or aggregate authority |
| Generic | Observability | logs, metrics, traces, audit export | Read-only evidence; never becomes transaction authority |

### Context interaction rules

1. A context changes only its own aggregate state.
2. A synchronous cross-context call uses an explicit application port and a
   bounded contract; an asynchronous call uses a versioned integration event.
3. No handler imports another context's repository or DynamoDB representation.
4. Domain events are internal facts. An application service translates selected
   facts into public integration events after policy and schema validation.
5. A long workflow is a state machine or saga. It is never held open as a
   cross-context database transaction.
6. Every integration contract has an owner, semantic version, compatibility test,
   retention rule, and deprecation window.
7. A command expresses an intent and goes to one named consumer. An integration
   event is a past-tense fact and may fan out. Pipeline progress telemetry is not
   promoted to a business event unless a user-facing contract needs it.
8. `DataScope` is `TenantScope(TenantId)` or explicit `PlatformScope`; there is
   no null/default/`global` tenant. Tenant-owned aggregate identity and every
   port/contract/object/cache/model reference include scope.
9. Identity authentication does not grant tenancy. Only verified membership,
   lifecycle, entitlement and placement produce request-local `TenantContext`.

## Hexagonal package layout

The canonical deployable and package tree is maintained once in
[Implementation project plan section 5](aws-serverless/IMPLEMENTATION_PROJECT_PLAN.md#5-new-repository-structure).
It includes the tenant/session/admission/platform-reference APIs, placement
router and controllers, usage/fence/fan-out/CPO workers, release hooks,
dedup/workflow/read-model/shared-kernel packages, and all contract and test
families. This decision plan does not maintain a second, divergent executable
inventory; every `cmd/` entry must map to a BOM ID, work package, IaC unit, and
least-privilege role before it is scaffolded.

- `domain` imports only the Go standard library and its own domain packages.
- `application` owns commands, queries, transaction orchestration, and domain
  port interfaces. It does not import AWS SDK, Lambda event, API Gateway, SQS,
  HTTP-provider, or persistence representation types.
- Inbound adapters validate untrusted payloads and translate them to commands.
- Outbound adapters implement ports for DynamoDB, S3, SQS/EventBridge, external
  APIs, and model providers.
- Domain objects, persistence records, HTTP DTOs, event contracts, UI serializers,
  and external-provider DTOs are distinct types with explicit mappings. Domain
  types carry no JSON, DynamoDB, Lambda, HTTP, or AWS SDK annotations.
- EPDK models live in an anti-corruption adapter and map into CPO domain value
  objects. Money uses an integer minor/micro-unit plus currency, never binary
  floating point.
- `cmd` is the composition root. SDK clients, immutable configuration, and safe
  connection pools are initialized once and injected into handlers.
- Do not create generic `utils`, `helpers`, `common`, or `shared` dumping grounds.
  Promote a package only when it has one named owner and a stable contract.

## Lambda decomposition

"One function, one job" means one cohesive business/operational responsibility.
A small command/query router is acceptable while its routes share a context,
permissions, latency, scaling, and failure policy.

| Function | Responsibility | Trigger | Isolation reason |
| --- | --- | --- | --- |
| `query-api` | Read-only dashboard/search/detail projections | REST API | User latency and no business mutation role |
| Context command APIs | Small routers for source/content/publishing/newsletter/CPO/catalog commands | REST API | Context-specific grants, tables, permissions and failure policy |
| `tenant-api` / `publishing-api` protected HTTP actions | Atomically persist source pending state plus one metadata-only DATA-21 safety-intent item and return `202` | REST API | Same-account/Region transaction only; no Q-30/provider permission and no wait for receipt |
| `operations-api` | Pipeline command, status, and authorized replay entry | REST API | Workflow table and named command queues only |
| `object-upload-api-<context>` | Bounded create/part-authorize/complete/abort upload control broker for one object-owning context | REST API | Broker owns create/complete/abort and grants only a very short-lived exact checksum/length-bound `UploadPart` URL; context reservation/lease and prefix, no generic cross-context role |
| `object-read-api-<context>` | Bounded authenticated exact-version Range reads for one object-owning context | REST API | Rechecks admission on every Range, forces validated media/security headers, and returns no S3 capability/key/list/cross-context access |
| Context object-validation chain | Reconcile deadlines/copy crashes, normalize raw GuardDuty input, broker exact read capability and sanitize raw parser output, sandbox hostile parsing, supervise normalized-result policy, and promote one validated version | Scheduler; separate tenant-fair Q-26 candidate/deadline/service-verdict lanes; exact context-owned bucket/plan native-service default bus→Q-29→FN-WRK-25→RES-OBJ-002 service-verdict lane; trusted synchronous invokes, attested Q-28, and NET-13/14 S3-only network/DNS walled garden | Activated per object-owning context as six split deployables FN-WRK-20..25: each Q-26 producer class has its own queue/policy/event-source ARN/schema binding, deadline/copy reconciliation is separate, raw AWS input stops at the normalizer, URL flows broker→sandbox only, sandbox has mandatory immutable Lambda `PER_TENANT` isolation and no runtime AWS/log permission, broker reconstructs a closed fixed-field DTO or unknown, Resolver DNS Firewall permits only the pinned S3 name with no QNAME logs, supervisor alone signs SEC-29, promoter alone copies; see Solution/BOM |
| `source-scheduler` | Decide which approved sources are due and enqueue receipts | Scheduler | Schedule/lease policy; no internet-fetch permission |
| `source-fetch-worker-<scope>` | Fetch one tenant or platform-authority source and persist immutable raw evidence | Scope-specific SQS | Internet egress, upstream timeout/rate limits, burst scaling; one platform writer binding across cells |
| `content-worker` | Normalize, validate, enrich, and request deterministic dedup | SQS | CPU/memory profile and poison-message isolation |
| `llm-task-worker` / `draft-worker` | Invoke the governed model gateway, then create reviewable Article variants/editorial transitions | Separate SQS queues | Provider secrets, cost/concurrency cap, DLP and fallback policy isolated from domain writes |
| `publication-command-router` | Recompute canonical per-connection group and materialize stable publication command | Durable Q-32 Standard ESM → direct Q-10 send | Acknowledge Q-32 only after Q-10 accepts; stable IDs survive retry/redrive; explicit FIFO dedup ID and no table/credential/provider/Q-30/31 authority |
| `x-delivery-safety-intent-producer` | Reserve pending sequence and send the external-effect safety intent | Q-10 FIFO | No Q-31, decrypt, provider, effect lease, `posting` or DATA-19 permission |
| `x-delivery-safety-continuation` | Claim exact next SEC-32 receipt/checkpoint, then execute/reconcile one provider effect | Exact Q-31 FIFO in a separate function/role | Cannot consume Q-10 or create/send Q-30; strict uncertain-outcome ledger |
| `outbox-dispatcher-<context>` | Publish one context's pending integration events and record dispatch evidence | One DynamoDB Stream per deployment | Exact custom-bus ARN/name and set-safe `ForAllValues:StringEquals` context `events:source`/`events:detail-type` role conditions across every batch entry; default bus denied; no broad cross-context access |
| `outbox-reconciler-<context>` | Recover overdue pending outbox records | Scheduler | Required beyond the stream wake-up window |
| `safety-intent-outbox-dispatcher-<source>-<action>` | Deliver one canonical stable DATA-21 item to one exact Q-30 ARN and mark delivery | One separately permissioned DATA-21 stream | Cannot read source table/stream, decrypt, publish EventBridge, send another lane, or perform the action |
| `safety-intent-outbox-reconciler-<source>-<action>` | Recover overdue/lost-stream DATA-21 handoff with the same intent/message ID | Scheduler plus one DATA-21 overdue GSI | Same fixed queue and no source-data/transition authority |
| `safety-evidence-writer-<SafetyLaneId>` | Persist deterministic S3 Object-Lock evidence, advance DATA-20, sign SEC-32 and send one Q-31 | Exact immutable `(intentClass, sourceContext, sourceAction, laneVersion)` Q-30 lane in ORG-11 | One function/role/ESM per action lane; exact queue ARN/manifest selects schema before parsing; independently administered evidence only, no source/provider permission |
| Tenant safety continuations | Verify exact SEC-32/Q-31 route and invoke only one immutable FN-WRK-29 alias | Separate Q-31 function/role per action | No raw protected write, generic receipt router or sibling/unqualified/version alias |
| `tenant-control-mutation-broker` | Sole raw DATA-11 AUTH/DATA-16 ERASURE/DATA-18 SECJOURNAL transition builder | Trusted exact-alias synchronous invoke | Alias selects schema before payload; protected+ORCH+one DATA-22 control/single intent transaction; no queue/provider/fence/business authority |
| `tenant-control-command-fanout-planner-<action>` | Page one frozen manifest into stable target DATA-22 leaves | Exact metadata-only DATA-22 control stream/reconciler | Cursor/high-water/count/hash coverage; no protected read, broker invoke or queue send |
| `tenant-control-command-outbox-dispatcher/reconciler-<action>-<target>` | Reload exact ORCH/frozen metadata, reconstruct and send one fixed command | One physical DATA-22 leaf stream/overdue GSI | Never receives/reads DATA-11 protected or sibling streams; target independently verifies current protected phase |
| `tenant-semantic-outbox-dispatcher/reconciler-<fact>` | Publish/recover one stable closed Tenant Management fact | One physical DATA-23 fact stream/fixed-fact pending GSI | No DATA-11/16/18 stream/protected read; exact source/detail-type/custom bus, sibling/default denied |
| Tenant participant lifecycle workers | Separate export, receipt-gated erasure and residual cleanup | Three exact Q-22 lanes/functions/roles per participant | Export denied delete; erasure verifies SEC-32/current phase; cleanup marker-only. Node uses LEG-03 equivalent |
| OAuth safety continuations | Verify exact SEC-32/Q-31 route and commit DATA-19 checkpoint before provider effect | Separate Q-31 function/role per effect/exchange/refresh | No generic receipt router; distinct sequence/identity per action |
| `projection-worker` | Build disposable query/search/report projections | EventBridge to SQS | Replayable derived state and independent scaling |
| `cpo-platform-sync-worker` / `cpo-comparison-worker` | Refresh official platform tariff evidence under one writer binding; compare it into tenant-owned overlays separately | Scope-specific scheduler/SQS | Platform authority, tenant mutation, cadence, and data volume remain separate |

Newsletter and catalog workers are added only when their workload or IAM boundary
cannot remain in a cohesive existing handler.

## API, commands, and progress

- Publish one canonical versioned API such as `/v1`. During migration, edge
  mappings may preserve legacy routes for a documented deprecation window.
- Tenant-member routes derive one tenant-bound `TenantContext` from verified
  business-access-token membership. Bounded public/platform-reference reads and
  the isolated exact-subject bootstrap selector are non-tenant exceptions; the
  short-lived bootstrap token supplies only `ActorContext`, exact bootstrap
  client/class and current environment/issuer logical
  `IdentityRecoveryGeneration` serialized only as JWT claim
  `identity_recovery_generation`; it has no tenant/membership/grant/placement/
  logical tenant `RecoveryAuthEpoch` (`recovery_auth_epoch`) claim and
  cannot reach business data. Tenant-bound human/M2M business tokens instead
  require the current tenant RecoveryAuthEpoch. A separately granted, audited platform-administration command
  is the other narrow exception: its adapter resolves an explicit target through
  Tenant Management and constructs `TenantScope(targetTenantId)` with current
  lifecycle/placement/context epochs. On member routes, body/query/path/header
  tenant values never select authority; mismatches fail before repository work.
- Long operations return `202 Accepted`, an opaque command/run ID, and a status
  URL. They do not hold an API request open for the whole pipeline.
- Use API Gateway WebSocket only if measured user experience requires push
  progress. Each authoritative stage update and its bounded
  `run.progressed.v1` event commit together; a notifier sends only stage, current,
  total, status, and a safe message.
- WebSocket connection records bind tenant, subject and expiry, have TTL and no
  business authority. Reconnect uses the tenant-authorized status API, and polling
  remains a fallback, so missed notifications cannot lose state.
- Never stream raw application logs, article content, prompts, secrets, or stack
  traces to a browser. UI serializers consume versioned read models at the HTTP
  boundary.

## Persistence, transactions, and delivery

### Invariants

- An aggregate mutation and its semantic outbox item commit in one context-local
  DynamoDB transaction using conditional version checks.
- An HTTP-origin protected tenant/OAuth action uses one same-account/Region
  DynamoDB transaction for source pending state plus its metadata-only DATA-21
  source/action item. API roles cannot send Q-30 or read the DATA-21 stream.
- Membership/grant/entitlement reductions cannot publish changed before their
  direct `SECURITY_NEGATIVE` receipt. Suspension first claims
  `LIFECYCLE_START_FENCE` before `suspending`, Q-16 or any context fence, then
  claims a distinct final `SECURITY_NEGATIVE` before the suspended epoch/state.
  Q-16 uses one physical receipted-start queue and one producer-bound ack queue
  per context/runtime; increases/reactivation are separate one-scope operations
  only after current fences/readiness pass.
- A consumer claims an inbox/idempotency key in the same local transaction as its
  authoritative effect whenever that effect is in DynamoDB.
- Publishing has a unique `(tenantId, channel, publisherConnectionId,
  contentHash, approvalId)` command identity.
  `posted`, `failed`, and `uncertain` outcomes are immutable ledger transitions;
  an uncertain result is reconciled before any retry.
- External effects cannot be atomically committed with DynamoDB. Use a durable
  intent, off-account precommit receipt, DATA-19 checkpoint, idempotency key
  supported by the provider where available, result ledger, and reconciliation.
- Cross-context transactions are forbidden. Compensating commands must be
  explicit, auditable business decisions.
- Every mutation condition-checks its closed authority route. Workload TenantScope
  uses tenant/lifecycle, target-context authority, `targetCellId` and placement
  epochs; Tenant Management uses `targetControlPlaneId=tenant-management` plus
  control-plane authority and treats placement as separate expected evidence.
  Facts use the matching producer-cell or producer-control-plane discriminator;
  pseudo `CellId=control-plane` is invalid. API idempotency
  is `(tenantId, operation, key)` plus canonical request hash; inbox is
  `(tenantId, consumer, kind, messageId)`, where message ID is a fact's
  `eventId`, a command's `commandId`, or an operational result's `resultId`.
  One domain/repository transaction or application batch cannot mix scopes. The
  sole transaction-builder exception is Tenant Management's closed
  `TENANT_BOOTSTRAP_TRANSITION`: exact FN-WRK-27 verifies/claims and invokes only
  FN-WRK-29 bootstrap alias, which condition-completes one immutable PlatformScope request while creating only its same-ID TenantScope
  reservation/account/control-holding cohort bound to the exact request/hash and
  SEC-32 receipt. No generic repository, second request/tenant, business/derived
  item, provider effect or fan-out may use it. An
  SQS invocation may deliver independent records from multiple tenant groups;
  each is validated/processed in isolated state and partial failure names only
  that record.

### Outbox flow

1. The application transaction writes the aggregate and a `PENDING` outbox item.
2. DynamoDB Streams invokes the relay through an event-source filter for outbox
   items.
3. The relay explicitly names the cell custom EventBridge bus, publishes the
   versioned envelope under its set-safe `ForAllValues:StringEquals` IAM-bound
   context source/detail-type sets, and
   conditionally records dispatch evidence. Default-bus omission is denied.
4. Each mutating consumer receives through its own SQS queue, claims an inbox key,
   and applies its effect idempotently.
5. Every EventBridge SQS target and target DLQ uses SEC-34 customer-managed KMS;
   key policy grants EventBridge only Decrypt/GenerateDataKey for the approved
   source account/rule family and queue policy grants SendMessage only to the
   exact rule ARN/account. AWS-owned/default/omitted key IDs fail IaC and cloud
   delivery tests.
6. Failed messages use partial batch responses, bounded retry, and a DLQ. Replay
   creates an audited replay command; operators never edit a DLQ payload in place.

The public envelope separates `schemaVersion` from `aggregateVersion` and carries
a discriminated tenant/platform scope plus context-qualified authority. The
tenant scope additionally carries its lifecycle epoch. Workload facts preserve
immutable `producerCellId`; Tenant Management facts use
`producerControlPlaneId=tenant-management`. Workload tenant commands carry
platform-generated `targetCellId` plus expected placement epoch; control-plane
commands/results use `targetControlPlaneId` and authority epoch with placement
separate. A cross-cell transport wrapper may add
`deliveryCellId` but cannot rewrite a fact. Platform facts contain no tenant
lifecycle or placement fields. Standard tenant queue work uses tenant fair
grouping; an ambiguous field named only `version` is not sufficient for future
compatibility.

DynamoDB Streams retains records for only 24 hours. Therefore outbox items and an
S3 audit/export are the replay authority for the approved retention period; the
stream is only a wake-up/change-capture mechanism.

### Protected HTTP safety handoff

1. The API transaction writes source pending state and one canonical metadata-
   only DATA-21 item with a stable intent/message ID, then returns `202`.
2. The deployment-fixed FN-EVT-10 stream mapping sends only that source/action
   schema to its one SafetyLaneId/Q-30 ARN and conditionally marks delivery. FN-EVT-11 queries
   the same table's overdue GSI and closes commit-before-stream/send loss with the
   identical ID, including after stream retention expires.
3. `SafetyLaneId` is deterministic over the immutable intent-class/source-
   context/source-action/lane-version tuple. The Q-30 queue admits only those exact roles; they cannot access DATA-04/11
   tables or streams, decrypt credentials, or perform the protected transition.
4. ORG-11 FN-WRK-26 writes deterministic S3 Object-Lock evidence, advances
   DATA-20, signs SEC-32 and sends the matching Q-31. A source-specific
   continuation verifies and locally claims the receipt; no invocation waits
   across hops.
5. `TENANT_BOOTSTRAP` binds DATA-11/16/18, initial tenant-control DATA-21 holdings
   and the minimal provisioned-fact DATA-23 **holding only**. Bootstrap emits no
   fact. Each initial receipt-bound holding-registration alias conditionally
   advances a frozen count/hash checklist; the last registration transaction
   atomically commits active + stable EVT-TEN-011 in DATA-23. Q-31 retry closes
   conflicts/crashes and no separate finalizer exists. The R1 DATA-12 usage
   family instead keeps EVT-TEN-007 in its safe co-located outbox and uses a
   DATA-12-only FN-EVT-01/02 deployment with no protected-store access. Any later tenant-scoped DATA-21/22/23 lane requires a prior
   `HOLDING_REGISTRATION`; its tenant-leading pending/terminal/retained inventory
   participates in offboarding and independent absence verification.

### Data model and indexing

- Begin with one tenant-owned pooled table per bounded context or tightly coupled
  aggregate family; separately permission platform-reference authority.
- Tenant PKs and every tenant-facing GSI partition begin
  `TENANT#<tenantId>`. Repository ports require `DataScope`; tenant APIs cannot
  `Scan`, construct raw keys or submit one repository batch/transaction that
  mixes tenants.
- `TenantId` is exactly `^tnt_[0-7][0-9A-HJKMNP-TV-Z]{25}$`, must decode to 128
  bits and re-encode identically, and is always server-generated. DATA-21 uses a
  bounded `PROSPECTIVE#...` bootstrap item before authority and tenant-leading
  keys/reverse inventory after TenantScope exists.
- Choose partition keys from the actual command/query matrix; test hot-key and
  skew behavior under peak plus replay traffic.
- Name every GSI after a documented query. Do not add speculative indexes.
- Keep aggregate items below a deliberately lower internal limit than the AWS
  maximum. Store raw pages, article bodies, reports, and model artifacts in S3 by
  content hash/version under generated `tenant/<tenantId>/<context>/...` or
  separately permissioned `platform/<context>/...`, and store scoped typed
  references in DynamoDB.
- Use S3 versioning, encryption, lifecycle/retention, and object-lock policy where
  audit requirements demand it.
- Enable DynamoDB point-in-time recovery and rehearse whole-table quarantine,
  erasure-ledger replay, exact one-tenant extraction and fenced reconciliation.
- Start with one active serving/writer Region. Production still requires the
  distinct ORG-11 recovery Region, off-account safety precommit path and R0B
  copies; no secondary serves until SEC-33 identity, fencing and authority gates
  pass. Active/active conflict semantics remain Deferred behind a separate ADR.
- Do not add a cache until a measured read-latency/cost problem exists. Its key
  includes tenant/platform scope, epoch and revisions; it is rebuildable and
  cannot authorize commands, quotas, credentials or publication.

## AI and model gateway boundary

- Business contexts call a task-specific `ModelGateway` port. Provider clients
  exist only in adapters for Amazon Bedrock, OpenAI, or an approved local
  development service.
- Local-LAN model endpoints are development adapters; deployed Lambdas must not
  depend on a private workstation address.
- The task policy fixes allowed models, token/cost ceilings, timeout, retries,
  schema, data classification, and fallback. A `max_tokens=900` ceiling may be
  applied to X localization/translation/homologation, but X character validation
  is a separate deterministic postcondition.
- Scraped text, prompts, model output, and retrieved context are untrusted. Apply
  input size/type validation, prompt-injection isolation, DLP/redaction, strict
  output schema validation, and provenance capture.
- Models cannot approve publication, change sources, access secrets, deploy,
  migrate data, or invoke arbitrary shell/browser/filesystem tools.
- Model outage or budget exhaustion degrades to deterministic extraction, a
  review-needed state, or delayed work. It must not silently publish lower-quality
  output.
- Store hashes, task/model/version, latency, token usage, policy decision, and
  redacted evidence. Do not put full sensitive prompts in logs.
- Scope every model request, retrieval, exact-hash cache, evidence record and
  token/call/spend reservation. Tenant prompts/output/training data never cross
  tenants; explicit immutable Platform inputs are a separate namespace.

Stateful MCP Streamable HTTP sampling, progress, logging, subscriptions, and
server-to-client requests rely on long-lived session communication. They are not
silently converted to stateless API Gateway/Lambda calls. If the product retains
those capabilities, use a separately approved Arm companion on App Runner or ECS
Fargate, or keep STDIO as a local operator adapter, while reusing the same
versioned application contracts.

## Security architecture

- Use a separate AWS account for development, staging, and production, with AWS
  Organizations guardrails where available.
- Give every function a distinct least-privilege execution role. Separate read,
  command, relay, model, and publication permissions.
- Authenticate API clients with a JWT authorizer; derive one server-controlled
  tenant claim and verify current membership/lifecycle/placement/grants in the
  application. An authenticated caller is not automatically a tenant member or
  permitted to publish/administer; missing tenant is not platform authority.
- Use GitHub Actions OIDC and tightly scoped role trust conditions for CI/CD;
  never store long-lived AWS access keys in GitHub.
- Store provider credentials in Secrets Manager, encrypt with KMS, rotate, and
  redact. Configuration without secret value may use SSM Parameter Store.
- Keep functions out of a VPC initially when they need only AWS public endpoints
  and outbound HTTPS. A VPC requires an explicit route, endpoint, NAT cost, DNS,
  and failure analysis; do not add it reflexively.
- API Gateway access logs, CloudTrail management/data events selected by threat
  model, AWS Config, WAF rate rules where exposed, dependency scanning, and
  artifact signing form the audit/control plane.
- Deny wildcard administration and production mutation to model roles, read-only
  APIs, projection workers, and CI pull-request jobs.
- A shared Lambda execution role does not enforce pooled tenant rows. Typed
  scope-first repositories, tenant-leading keys, generated S3 prefixes and
  paired-tenant tests are mandatory; tenant-tagged STS/`LeadingKeys` is
  Conditional on a measured ADR. Platform admin uses a separately allowed client/grant,
  target scope, short TTL, reason, notification and immutable audit.
- EPDK/source adapters retain exact host/path/method allowlists, DNS/private-IP
  denial, redirect policy, response-size bounds, TLS validation, robots/access
  rules, and explicit `403` classification. Security controls never attempt WAF
  impersonation or certificate extraction.

## Runtime and packaging

ZIP is the default package. Each function binary is named `bootstrap`, executable,
and placed at the ZIP root.

```bash
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 \
  go build -trimpath -tags lambda.norpc -ldflags="-s -w" \
  -o bootstrap ./cmd/query-api
```

Use a separate build directory for each handler before zipping. The SAM function
sets:

```yaml
Runtime: provided.al2023
Architectures:
  - arm64
```

Rules:

- Initialize AWS SDK clients, immutable configuration, and reusable safe
  connections outside the handler. Reconnect stale connections and never retain
  request-, user-, tenant-, or secret-specific mutable state globally.
- Set memory, timeout, reserved concurrency, ephemeral storage, log retention,
  and tracing explicitly in IaC.
- Keep `CGO_ENABLED=0` unless a reviewed dependency requires CGO. If it does,
  build against AL2023 and reassess a container image.
- Prefer Arm on price-performance grounds, but benchmark Arm and x86 with the
  real payload; architecture support and latency are release evidence, not
  assumptions.
- SnapStart is unavailable for `provided.al2023`. Provisioned concurrency is a
  measured latency option on a version/alias, never a default or `$LATEST` target.
- Track the current `provided.al2023` lifecycle: deprecation is scheduled for
  2029-06-30, create blocking for 2029-07-31, and update blocking for 2029-08-31.

### Initial sizing hypotheses

These are experiment starting points, not production commitments. Lambda Power
Tuning and production-shaped load tests select the final values.

| Function class | Memory start | Timeout start | Concurrency control |
| --- | ---: | ---: | --- |
| API query/command | 512 MB | 10 s | reserved capacity only if it protects user SLO |
| Scheduler | 256 MB | 10 s | one logical schedule/lease owner |
| Source fetch | 512–1,024 MB | 60 s | cap below source and network limits |
| Content/editorial | 1,024–1,769 MB | 120 s | cap by queue age, model quota, and budget |
| Outbox/projection | 256–512 MB | 30 s | batch-size and downstream quota aware |
| Publication | 512 MB | 30 s | deliberately low; protect external account |

Timeouts must be shorter than visibility timeout and upstream operation budgets,
with room for retry variance. More memory gives more CPU but is not automatically
cheaper.

## CI, release, and deployment

### Pull-request verification

1. `gofmt` check, `go vet`, `go test ./...`, and host-architecture
   `go test -race ./...`.
2. Coverage gates on application/domain packages and approved behavioral fixtures.
3. Architecture tests using `go list`/dependency rules: domain cannot import AWS,
   Lambda, HTTP, persistence, or provider adapters; contexts cannot import another
   context's repositories.
4. Contract compatibility tests for HTTP DTOs, event schemas, idempotency, and
   persisted item versions.
5. `govulncheck`, CodeQL, secret scanning, license policy, and an SBOM.
6. Cross-compile every handler with `GOOS=linux GOARCH=arm64 CGO_ENABLED=0`; inspect
   the ELF architecture, executable bit, ZIP root name, and package size.
7. `sam validate --lint`, CloudFormation lint/policy checks, least-privilege
   assertions, and `sam build`.
8. Adapter tests against local emulators where useful, followed by an ephemeral
   AWS sandbox stack for IAM, API Gateway, DynamoDB transactions/streams, SQS
   partial failures, alarms, and rollback behavior that local emulation cannot
   prove.
9. Resilience tests for duplicates, retries, poison batches, timeouts, throttling,
   stale versions, provider uncertainty, replay, and restoration.
10. Tenant-isolation tests span forged/missing/stale contexts, PK/GSI/no-scan,
    mixed batches, S3/presign, cache/model, event/replay, WebSocket/credential,
    noisy-neighbor skew, offboarding/erasure restore and placement fencing using
    Tenant A, Tenant B and Platform fixtures.

### Artifact and supply-chain policy

- Build once from a clean, pinned toolchain; produce content hashes, test evidence,
  SBOM, provenance, and an optional AWS Signer signature.
- Store content-addressed ZIP artifacts in a restricted S3 release bucket. Never
  rebuild between environments.
- Pin deployments to the artifact hash and immutable Lambda version. Do not route
  production to `$LATEST` or a mutable container tag.
- Scheduled dependency/runtime rebuilds must pass the same gates even without an
  application change.

### Environment promotion

1. Pull-request jobs have no production role.
2. Merge deploys the verified artifact to a disposable or development account by
   OIDC, then runs cloud contract/integration tests.
3. Staging promotion uses the identical hash, production-like configuration, data
   minimization, restore/replay checks, and load tests.
4. Production requires a protected environment and human approval. SAM publishes
   an immutable version and moves a `live` alias with CodeDeploy canary/linear
   traffic shifting.
5. Pre-traffic and post-traffic tests plus CloudWatch alarms automatically stop or
   roll back the alias. Database schema changes use expand/migrate/contract and
   keep old readers compatible through rollback.
6. A deployment receipt records commit, artifact hash, IaC change set, approver,
   alias versions/weights, alarms, tests, and rollback result.

The current repository's GHCR workflow is release packaging, not environment CD.
The new repository must not claim continuous deployment until these promotion and
rollback paths exist and are exercised.

## Observability and operations

- Emit single-line JSON with `timestamp`, `level`, `service`, `functionVersion`,
  `requestId`, `correlationId`, `causationId`, operation, outcome, duration, and a
  stable error code plus opaque tenant/cell/scope/epoch attributes for tenant
  work. Redact secrets, tokens, article bodies, and model prompts.
- Create log groups in IaC with explicit retention; default indefinite retention
  is not acceptable.
- Use CloudWatch Embedded Metric Format or bounded custom metrics and
  OpenTelemetry/ADOT trace propagation. Never use tenant, article, URL, user or
  event ID as an unbounded metric dimension; use scoped usage evidence and top-N
  analysis.
- Alarm on API 5xx/latency, Lambda errors/throttles/duration/concurrency, SQS oldest
  message/DLQ depth, DynamoDB throttles/system errors, stream iterator age,
  EventBridge failed invocations, Step Functions failures/timeouts, publication
  uncertainty, and model error/latency/token-cost ceilings.
- Define SLOs for API availability/latency, acquisition freshness, queue age,
  publication correctness, and projection lag. An alarm must name an owner and a
  tested runbook.
- Reconcile aggregate/outbox/inbox/projection state on a schedule and after
  incidents. Backups are not proven until an isolated restore and hash/count
  reconciliation pass.
- Alarm and report on quiet-group dwell/noisy groups, top-tenant share, usage-
  reservation drift, cross-tenant canary, lifecycle/fence mismatch and cell
  impact. One tenant's overload must not consume conforming-tenant SLO/budget.

## Failure-mode matrix

| Failure | Detection | Guardrail | Recovery evidence |
| --- | --- | --- | --- |
| Duplicate SQS/EventBridge delivery | duplicate-claim metric | conditional inbox claim and idempotent command | duplicate replay causes one authority transition |
| Partial SQS batch failure | batch-item failure and queue-age metrics | `ReportBatchItemFailures`, bounded batch, DLQ | successful records are not retried; failed record is replayable |
| Poison payload | validation error code, receive count | boundary schema/size checks, DLQ | sanitized replay or explicit terminal rejection |
| Lambda timeout/OOM | duration, timeout, max-memory metrics | explicit budget, payload bound, checkpointed work | retry resumes safely or moves to DLQ without duplicate effect |
| External 429/5xx | provider metrics | jittered backoff, circuit breaker, concurrency cap | backlog drains within freshness SLO after recovery |
| External publication times out after send | `uncertain` ledger state | unique command identity; no blind retry | provider reconciliation resolves posted/not-posted |
| DynamoDB conditional conflict | conflict metric | optimistic aggregate version | caller retries from fresh state; invariant remains true |
| Hot partition/throttling | throttles and consumed-capacity skew | key/load test, bounded concurrency | replay load meets SLO without authority loss |
| Outbox relay unavailable | pending age, iterator age | durable outbox; stream alarm before 24 hours | relay catches up and event IDs remain stable |
| Stream record expires | iterator age/DLQ | outbox is replay authority, not stream | audited outbox scan republishes missing event |
| HTTP safety stream/send gap | DATA-21 pending age/iterator/reconciler alarm | atomic source+DATA-21 commit; exact FN-EVT-11 overdue recovery with stable ID; API cannot send Q-30 | lost/expired wake drill reaches one Q-30 intent with no protected action before Q-31 |
| ORG-11 receipt path unavailable | DATA-21/SafetyLaneId Q-30/Q-31 age, DATA-20 gap and SEC-32 alarms | protected action remains pending/fenced; deterministic retry and no receipt bypass | every S3→index→sign→continuation crash yields one conservative receipt/deny intent |
| Lifecycle start/final receipt path fails | Q-16 lane and start/final receipt age | no `suspending`/fence before start receipt; no suspended epoch before final receipt | account/Region-loss drill restores only conservative deny/fence state |
| EventBridge encrypted target or publication router fails | SEC-34 drift/target DLQ and Q-32 age/DLQ | no AWS-owned-key fallback; Q-32 retries/redrives stable IDs | crash before/after Q-10 send yields one publication attempt |
| Model outage/budget exhausted | provider/cost circuit metric | deterministic fallback or review-needed state | no automatic publication; delayed work resumes |
| Approval expires | state-machine timeout | immutable approval hash and expiry | explicit new approval required |
| Bad deployment | alias errors/latency alarms | canary, hooks, immutable version | alias rolls back; schema remains backward compatible |
| Primary Region/account loss | health, copy age and ORG-11 safety head | one writer plus same-Organization cross-account/cross-Region copies/exports and off-account safety precommit | fenced restore reconciles DATA-16/18/19/21/22/23 bidirectionally before FN-WRK-30/FN-EVT-10/11/13..16; no repeat/regression |
| Identity recovery incomplete | secondary issuer/trigger/WAF/claim parity and stale-token tests by token class | SEC-33 data-only fail-closed gate; no route enabled on data restore alone | tenant business tokens prove subject/membership/grant and logical RecoveryAuthEpoch in exact `recovery_auth_epoch`; bootstrap proves ActorContext, exact client/class and logical IdentityRecoveryGeneration in exact `identity_recovery_generation`, with passkey/MFA/M2M/casing-alias negatives—otherwise serving remains disabled |
| Cross-tenant ID/path/body/header/cache/object/event | isolation canary/audit | trusted `TenantContext`, scope-first keys/contracts and platform separation | zero foreign read/write/effect; incident evidence preserved |
| One tenant dominates queue/model/data | fair-queue/usage/skew metrics | hard admission/reservations, work classes, bounded concurrency and cell circuit | quiet-tenant objectives hold or placement trigger activates |
| Offboarded tenant appears in restore | erasure-ledger or DATA-21/22/23 holding mismatch | quarantine restore/fence | terminal/retained safety/command/fact inventories reconcile, foreign scopes unchanged, signed manifest |

## Pricing and quota baseline

Prices are a planning snapshot for `us-east-1` on 2026-08-31 and must be rechecked
at approval. They exclude taxes and negotiated discounts.

| Item | Planning value | Important qualification |
| --- | ---: | --- |
| [Lambda requests](https://aws.amazon.com/lambda/pricing/) | $0.20 / 1M | Request charge is separate from duration |
| [Lambda Arm duration](https://aws.amazon.com/lambda/pricing/) | $0.0000133334 / GB-second | First on-demand tier used in AWS examples |
| [Lambda free allowance](https://aws.amazon.com/lambda/pricing/) | 1M requests + 400,000 GB-seconds/month | Verify account/program eligibility; provisioned concurrency is separate |
| [API Gateway HTTP API alternative](https://aws.amazon.com/api-gateway/pricing/) | about $1.00 / 1M for first 300M | Lean Phase 0 comparison only; no direct WAF association |
| [Regional REST API target](https://aws.amazon.com/api-gateway/pricing/) | use current Regional REST rate for selected Region | WAF web ACL/rules/requests/logs and integrations are additional |
| [CloudWatch Lambda log ingestion](https://aws.amazon.com/cloudwatch/pricing/) | starts at $0.50/GB | Volume-tiered; retention/storage/query/delivery costs also apply |

Corrected demonstration before free allowances:

```text
100,000 requests × 0.125 GB × 0.010 seconds = 125 GB-seconds
Compute: 125 × $0.0000133334 = $0.001666675
Requests: 0.1M × $0.20/M = $0.02
Lambda subtotal: approximately $0.02167
Lean HTTP API alternative for 100,000 small requests: approximately $0.10
Lean alternative subtotal: approximately $0.12167
```

The selected production REST/WAF profile is higher and is calculated separately
in the architecture package. Every estimate is incomplete until it includes
DynamoDB, S3, SQS, EventBridge,
Step Functions, Secrets Manager, KMS, data transfer, WAF, traces, logs, backups,
support, CI, and any NAT gateway. Avoiding an unnecessary NAT gateway is often
more material than micro-optimizing Lambda duration.

### Standard Lambda limits to design against

| Limit | Current standard value |
| --- | ---: |
| Timeout | 1–900 seconds; default 3 seconds |
| Memory | 128–10,240 MB, 1 MB increments |
| Direct ZIP upload | 50 MB compressed |
| Unzipped function plus layers/runtime | 250 MB |
| Container image | 10 GB uncompressed |
| Ephemeral `/tmp` | 512–10,240 MB |
| Default regional account concurrency | typically 1,000, adjustable; new accounts may start lower |
| Per-function scaling | 1,000 new execution environments per 10 seconds |
| Synchronous request/response payload | 6 MB each without response streaming |

Quotas are not capacity targets. The design must reserve concurrency for critical
APIs, cap expensive or externally constrained workers, and request quota changes
before load tests or launches.

## Delivery phases and gates

| Phase | Deliverable | Exit gate |
| --- | --- | --- |
| 0. Evidence and ADR | Tenant workload/skew, Pool/placement and Node/ECS/Lambda alternatives, Arm/x86 benchmark, complete cost model | Architecture review selects/rejects Lambda and Pool with measured evidence/thresholds |
| 1. Repository harness | Go module, DDD/tenant-scope guardrails, SAM, OIDC sandbox deploy, observability baseline | Tenant A/B/Platform PR and ephemeral-stack gates pass; no production credentials |
| 2. Read-only shadow | Tenant/platform-scoped health and one query projection from sanitized fixtures/events | Isolation/contract parity, skew latency/cost, tenant restore and deletion tests pass |
| 3. Acquisition shadow | Scheduler/fetch path writes isolated raw evidence only | Source policy, rate limits, duplicates, DLQ, and reconciliation pass |
| 4. Content/event parity | Content, outbox, inbox, and projections run in shadow | Deterministic fixture parity and backlog recovery meet SLO |
| 5. Governed publication | Approval workflow and publication ledger in a non-production channel | Timeout/uncertain outcome, human approval, and rollback drills pass |
| 6. Context cutover | One bounded context migrates with dual-read comparison and rollback window | Signed reconciliation, RPO/RTO, security, cost, and ownership approval |

There is no big-bang cutover and no second command-accepting writer. Before the
switch, snapshot/delta replication may populate only an isolated, non-serving
target while the current authority remains the sole writer; shadow/dual reads
compare it. A brief source freeze, drain and signed reconciliation precede the
single authority switch. Rollback applies the reverse delta only after fencing
the new writer, so two authorities never accept commands concurrently.

## Required ADRs

1. Workload evidence and compute choice: current Node deployment, Lambda ZIP, or
   Fargate.
2. Bounded-context extraction order and data ownership.
3. DynamoDB keys, indexes, consistency, retention, and restore design per context.
4. Integration event envelope, outbox/inbox, ordering, replay, and schema policy.
5. S3 classification, lifecycle, deletion, and audit retention.
6. Regional REST API/WAF, authentication/authorization, passkeys, and tenant/user
   data classification; HTTP API may replace it only through an explicit ADR.
7. Model-provider routing, DLP, quality, fallback, and budget controls.
8. CI identity, artifact signing/provenance, environments, canary, and rollback.
9. Network/VPC/egress design and external-source compliance.
10. One-active-writer R0A plus mandatory production R0B: ORG-11 account/Region,
    same-Organization advanced-DynamoDB backup/export, safety precommit receipts,
    SEC-33 identity/data-only gate and future active/active trigger conditions.
11. Runtime lifecycle replacement before the `provided.al2023` retirement dates.
12. Pool isolation: tenant identity/membership, `DataScope`, keys/GSIs/S3/cache,
    event epochs, hard admission/fairness, telemetry and platform separation.
13. Tenant lifecycle, offboarding/erasure, whole-cell and tenant-selective restore,
    pool cell sizing and measured pool-to-cell/silo placement/fencing/rollback.
14. HTTP safety handoff and receipt lifecycle: DATA-21 table/stream/overdue GSI
    per source/action, bootstrap/later-lane holdings, SafetyLaneId Q-30/31 role binding,
    unsigned evidence identity, retention/erasure and rollback order.
15. EventBridge delivery: SEC-34 customer-managed target/DLQ keys and exact-rule
    policies, durable Q-32 publication ingress and stable-ID replay.

## Definition of ready for application scaffolding and the AWS sandbox

- Phase 0 workload fixtures and latency/cost baselines are checked in.
- A decision ADR explains why a separate Go runtime repository beats a Go module
  in the current Node deployment for the selected first context.
- The first context, aggregate invariants, owner, API/events, data migration, and
  rollback are named.
- Development AWS account, OIDC trust, budget, log retention, deletion policy,
  and least-privilege role review are approved.
- RPO/RTO, SLOs, alarms, on-call owner, and runbooks have acceptance tests.
- Production topology has approved ORG-11 ownership, advanced-DynamoDB source/
  destination settings and restore proof, SafetyLaneId Q-30/31/DATA-20/S3-02/SEC-32 safety
  roles, DATA-21 lost-wake tests and a SEC-33 identity serving decision; data
  recovery alone never implies API activation.
- Tenant workload/skew and scope inventory are approved; Tenant A/B/Platform
  isolation, quiet-tenant impact, admission/usage, lifecycle/delete/restore and
  cell/Silo promotion thresholds have owners and acceptance tests.
- No production data, credential, or publishing capability is required to prove
  the initial repository harness.

## Primary AWS references

- [Go on Lambda and OS-only runtimes](https://docs.aws.amazon.com/lambda/latest/dg/lambda-golang.html)
- [`provided.al2023` runtime](https://docs.aws.amazon.com/lambda/latest/dg/runtimes-provided.html)
- [Packaging Go ZIP functions](https://docs.aws.amazon.com/lambda/latest/dg/golang-package.html)
- [Lambda best practices](https://docs.aws.amazon.com/lambda/latest/dg/best-practices.html)
- [Lambda quotas](https://docs.aws.amazon.com/lambda/latest/dg/gettingstarted-limits.html)
- [Lambda pricing](https://aws.amazon.com/lambda/pricing/)
- [API Gateway pricing](https://aws.amazon.com/api-gateway/pricing/)
- [API Gateway REST versus HTTP features](https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-vs-rest.html)
- [AWS WAF pricing](https://aws.amazon.com/waf/pricing/)
- [CloudWatch pricing](https://aws.amazon.com/cloudwatch/pricing/)
- [DynamoDB Streams retention](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/Streams.html)
- [`TransactWriteItems` limits](https://docs.aws.amazon.com/amazondynamodb/latest/APIReference/API_TransactWriteItems.html)
- [SQS message size and retention quotas](https://docs.aws.amazon.com/AWSSimpleQueueService/latest/SQSDeveloperGuide/quotas-messages.html)
- [Lambda with SQS](https://docs.aws.amazon.com/lambda/latest/dg/with-sqs.html)
- [`PutEvents` request limit](https://docs.aws.amazon.com/eventbridge/latest/APIReference/API_PutEvents.html)
- [EventBridge SQS target message-group limit](https://docs.aws.amazon.com/eventbridge/latest/APIReference/API_SqsParameters.html)
- [SQS `MessageGroupId` limit](https://docs.aws.amazon.com/AWSSimpleQueueService/latest/APIReference/API_SendMessage.html)
- [`PutEventsRequestEntry` default-bus behavior](https://docs.aws.amazon.com/eventbridge/latest/APIReference/API_PutEventsRequestEntry.html)
- [EventBridge IAM condition keys for producers](https://docs.aws.amazon.com/eventbridge/latest/userguide/eb-use-conditions.html)
- [Set-safe EventBridge custom-bus producer policy example](https://docs.aws.amazon.com/eventbridge/latest/userguide/eb-event-bus-example-policy-cross-account-custom-bus-source.html)
- [EventBridge event structure and reserved `aws.*` source namespace](https://docs.aws.amazon.com/eventbridge/latest/ref/events-structure.html)
- [EventBridge target retry policy](https://docs.aws.amazon.com/eventbridge/latest/userguide/eb-rule-retry-policy.html)
- [EventBridge SQS target permissions and KMS restriction](https://docs.aws.amazon.com/eventbridge/latest/userguide/eb-targets.html#eb-targets-permissions)
- [Step Functions workflow types](https://docs.aws.amazon.com/step-functions/latest/dg/choosing-workflow-type.html)
- [Step Functions quotas](https://docs.aws.amazon.com/general/latest/gr/step-functions.html)
- [Cognito passkey authentication](https://docs.aws.amazon.com/cognito/latest/developerguide/amazon-cognito-user-pools-authentication-flow-methods.html)
- [Cognito user-pool feature plans](https://docs.aws.amazon.com/cognito/latest/developerguide/cognito-sign-in-feature-plans.html)
- [AWS Backup for DynamoDB](https://docs.aws.amazon.com/aws-backup/latest/devguide/advanced-ddb-backup.html)
- [AWS Backup cross-account management](https://docs.aws.amazon.com/aws-backup/latest/devguide/manage-cross-account.html)
- [AWS Backup cross-account copies](https://docs.aws.amazon.com/aws-backup/latest/devguide/create-cross-account-backup.html)
- [AWS Backup quotas](https://docs.aws.amazon.com/aws-backup/latest/devguide/aws-backup-limits.html)
- [Cognito user-pool multi-Region replication](https://docs.aws.amazon.com/cognito/latest/developerguide/user-pool-multi-region.html)
- [Lambda code signing](https://docs.aws.amazon.com/lambda/latest/dg/configuration-codesigning.html)
- [AWS IAM OIDC federation](https://docs.aws.amazon.com/IAM/latest/UserGuide/id_roles_providers_oidc.html)
- [AWS SAM gradual deployments](https://docs.aws.amazon.com/serverless-application-model/latest/developerguide/automating-updates-to-serverless-apps.html)
- [Lambda versions](https://docs.aws.amazon.com/lambda/latest/dg/configuration-versions.html)
- [Lambda log format](https://docs.aws.amazon.com/lambda/latest/dg/monitoring-cloudwatchlogs-logformat.html)
- [AWS SaaS Pool/Silo/Bridge models](https://docs.aws.amazon.com/wellarchitected/latest/saas-lens/silo-pool-and-bridge-models.html)
- [AWS SaaS tenant isolation](https://docs.aws.amazon.com/whitepapers/latest/saas-architecture-fundamentals/tenant-isolation.html)
- [Cognito token customization](https://docs.aws.amazon.com/cognito/latest/developerguide/user-pool-lambda-pre-token-generation.html)
- [DynamoDB fine-grained conditions](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/specifying-conditions.html)
- [SQS fair queues](https://docs.aws.amazon.com/AWSSimpleQueueService/latest/SQSDeveloperGuide/sqs-fair-queues.html)
- [DynamoDB PITR restores](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/pointintimerecovery_restores.html)
- [AWS X-Ray SDK support timeline](https://docs.aws.amazon.com/xray/latest/devguide/xray-sdk-daemon-timeline.html)
