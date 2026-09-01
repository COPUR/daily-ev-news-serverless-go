# Go-Native AWS Serverless Solution Architecture

Status: Proposed target; implementation requires the approved project gates

Last reviewed: 2026-09-01

## 1. Executive decision

The target is an AWS-native, event-driven backend written in Go and deployed as
small static `linux/arm64` binaries on AWS Lambda's `provided.al2023` OS-only
runtime. The production edge uses Regional API Gateway REST API with AWS WAF.
AWS SAM and CloudFormation define every environment. A separately built
dashboard is delivered by CloudFront and S3; the new backend repository remains
Go-native and owns only API, contracts, infrastructure, migrations, and
operations code.

The initial SaaS placement is one **pooled cell** per environment: eligible
tenants share the edge, compute, context-owned tables, event plane, and private
bucket families. Tenant isolation is an end-to-end correctness property, not a
Lambda or Cognito feature. [Pool multi-tenant architecture](POOL_MULTI_TENANT_ARCHITECTURE.md)
is normative for tenant identity, scope, keys, fairness, lifecycle, recovery,
and Conditional pool-to-cell/silo promotion.

The system uses synchronous HTTP only for bounded commands and queries. Long
operations are accepted durably, return `202`, and continue through Step
Functions, EventBridge, and SQS. Context-owned DynamoDB tables and versioned S3
objects become authoritative only after the named tenant/platform scope cohort
and context's explicit cutover. The
transactional outbox and durable consumer inbox make at-least-once delivery safe;
no component claims exactly-once delivery.

![AWS serverless container architecture](diagrams/rendered/AwsServerlessContainers.svg)

## 2. Scope and quality attributes

### In scope

- Source acquisition, normalization, content/editorial processing,
  deduplication, newsletters, governed publication, CPO intelligence, catalog,
  workflow operations, and read projections.
- EPDK and other source integrations through explicit anti-corruption adapters.
- Provider-neutral AI tasks for localization, translation, homologation,
  newsletter refinement, and governed proposals.
- Browser/API authentication, passkeys, operator authorization, progress,
  auditability, observability, backup, restore, and delivery automation.
- Tenant membership, entitlements, placement, admission, usage evidence,
  offboarding, tenant-safe restore, and noisy-neighbor controls for the pool.
- A strangler migration from the current Node.js/MongoDB authority.

### Out of scope for the first release

- Multi-Region active/active writes, DynamoDB global tables, a global event bus,
  or an untested automatic regional failover.
- EKS, MSK, ElastiCache, OpenSearch, Aurora, DAX, or a permanent GPU fleet without
  a measured activation threshold.
- A Lambda per route, one cross-domain monolithic Lambda, or API Gateway direct
  mutations to DynamoDB.
- Chromium/browser acquisition in Lambda. If feed/API/HTTP extraction is
  insufficient, a separately approved Fargate task becomes an adapter.
- Stateful MCP Streamable HTTP. Its bidirectional session, sampling, logging,
  and progress requirements need an App Runner/Fargate companion or a local
  STDIO operator adapter, not a stateless Lambda substitution.
- Reliance on a LAN model endpoint from AWS. LM Studio/Qwen remains a local
  development adapter only.
- A resource stack, table, bucket, key, queue, function, or code fork per tenant
  by default. Dedicated placement is Conditional on a measured trigger and ADR.

### Initial measurable objectives

These are design hypotheses that Phase 0 must confirm or revise.

| Attribute | Initial objective | Evidence before production |
| --- | --- | --- |
| API availability | 99.5% rolling 30 days | Synthetic checks and error-budget report |
| Query latency | p95 below 2 seconds | Production-shaped load test |
| Async command acceptance | p95 below 500 ms | API and transaction traces |
| Pipeline outcome | 99% reaches completed or explicit failed state within 15 minutes | Step/run ledger and queue-age test |
| Outbox freshness | p95 pending age below 60 seconds; oldest below 5 minutes | Failure/recovery drill |
| Progress freshness | p95 notification lag below 5 seconds when WebSocket is enabled | Reconnect and load test |
| Duplicate irreversible publication | Zero | Duplicate, timeout, and reconciliation tests |
| Cross-tenant disclosure or mutation | Zero | Paired-tenant property, IAM, contract, object, cache and replay tests |
| Tenant impact | One over-limit tenant does not push conforming tenants beyond approved p95/p99, error, queue-age or budget thresholds | Production-shaped skew/fairness test |
| Recovery | RPO/RTO proposed per data class, not promised globally | Isolated restore and signed reconciliation |

## 3. Assumptions and decision inputs

- The first deployment is one AWS Region selected by data-residency, service
  availability, latency, and price. `us-east-1` is only the pricing baseline in
  this package; it is not an implicit production Region decision.
- Development, staging, and production are isolated AWS accounts. A management
  account and security/log-archive account are recommended when AWS Organizations
  is available.
- Work is bursty and low-to-moderate volume. On-demand capacity is the starting
  point; provisioned capacity is evidence-driven.
- Tenant count, tier, Region eligibility, membership, per-tenant traffic/data/
  queue/model/external-effect distributions and top-tenant skew are G0 inputs.
  A global average cannot validate a pooled design.
- Article bodies, raw pages, reports, evidence, and other large blobs go to S3.
  DynamoDB stores aggregate state, indexes, small contracts, and typed S3
  references.
- X/newsletter publication remains human-authorized. Models can create proposals
  but cannot approve, publish, rotate secrets, deploy, or migrate.
- EPDK access remains read-only, TLS-validated, host/path/method allowlisted, and
  subject to EPDK authorization. No APK identity or WAF bypass is used.

## 4. Account, Region, and environment topology

![AWS deployment topology](diagrams/rendered/AwsServerlessDeployment.svg)

This frozen pre-G0 render predates the recovery-safety tail and therefore omits
ORG-11. The account table and numbered deployment-stack text in this document,
the BOM and the Pool architecture are normative until a separately approved,
pinned renderer ADR regenerates all source/render pairs together.

| Account | Purpose | Production access |
| --- | --- | --- |
| Management | AWS Organizations, billing, SCPs, account vending | No application workloads |
| Security/log archive | Organization CloudTrail, Config aggregation, security findings, immutable audit copies | Security role only |
| Recovery safety/evidence | Independently administered selected recovery Region: safety-intent queues/writers, WORM evidence/index/receipt keys and R0B vault/copies | Narrow recovery deployment role and read-only recovery-audit role; source workloads may enqueue exact intents only. No customer API, business authority or security/log workload |
| Development | Ephemeral and shared development stacks with synthetic data | Engineering OIDC role, no production trust |
| Staging | Production-shaped release and recovery rehearsal | Protected deploy role, minimized data |
| Production | Customer-facing APIs, workflows, cut-over context authorities, backups | Protected deploy and break-glass roles |

Each workload account has separate KMS keys, Cognito resources, event bus,
tables, buckets, queues, functions, logs, alarms, budgets, and deployment roles.
There is no cross-environment data plane. Artifact promotion crosses accounts by
an allowlisted content-addressed release bucket and signature policy, not by
rebuilding.
The recovery-safety account is a distinct ORG-11 trust boundary, not the
security/log archive account. Its OU/SCP, selected recovery Region, KMS/bucket/
vault retention policy, deployment role, read-only recovery-audit role and
budgets are independently owned. Production safety-critical actions cannot begin
until its Q-30/FN-WRK-26/DATA-20/S3-02/SEC-32 path is healthy.
Production R0B also requires ORG-06 and ORG-11 to remain allowlisted members of
the same AWS Organization, with AWS Backup trusted/cross-account access and
advanced DynamoDB features enabled and preflighted in every source/destination
Region; otherwise only the approved native-export/import fallback is claimed.

Within an environment, `cell-01` is the initial shared placement. Tenant
Management records immutable `TenantId`, lifecycle, entitlement,
residency eligibility, `CellId`, and placement epoch. Additional bounded cells
or a silo reuse the same release and contracts and are provisioned only after
the placement gate; physical AWS resource names do not contain tenant identity.
Before a second cell can serve traffic, a separately permissioned placement
router must resolve an authoritative admission decision to one cell and bind
the internal target context to a nonce/request over IAM/SigV4-authenticated
invocation. Before cell 2, the placement router uses a strongly
consistent exact-key read of the DATA-11 TenantPlacement/lifecycle record and
checks the token's expected versions; it owns no hidden routing projection and
cannot scan Tenant Management. API integrations do not infer routing from a
client-supplied tenant header or dynamically trust an unverified cell ID; there
is no second untracked application-signature scheme.

The initial Region is single-writer. A second Region may receive encrypted
artifacts, infrastructure templates, selected S3 replicas, and backup copies.
Restoration is an operator-controlled runbook until a regional failover ADR and
drill prove otherwise.

## 5. Logical architecture

### 5.1 Edge and experience

- Route 53 and ACM provide DNS and certificates.
- CloudFront delivers immutable dashboard assets from a private S3 origin using
  origin access control. WAF applies managed baselines, explicit rate limits,
  request-size rules, and tested false-positive exceptions.
- Regional API Gateway REST API exposes `/v1`. AWS WAF associates with the API
  stage; the API custom domain uses TLS and exact CORS allowlists.
- API Gateway WebSocket API is conditional. It sends sanitized progress only;
  polling `GET /v1/runs/{id}` always remains available.
- Cognito User Pools issue JWTs and support WebAuthn/passkey sign-in on the
  Essentials or Plus feature plan selected at G0. Route scopes are checked by
  API Gateway and business permissions are rechecked in the application service.
  Authentication never substitutes for authorization. A separate WAF web ACL
  is associated directly with the user pool for managed-login and Cognito API
  abuse controls; the API/CloudFront ACLs do not cover that boundary. The pool
  uses active deletion protection, CloudFormation retain policies and Config/
  drift alarms so a normal stack change cannot silently destroy identity state.
- Cognito is not treated as recoverable through DynamoDB/S3 backup. Before an
  R0B serving objective exists, SEC-33 and its G0 identity-DR ADR must select and test either
  eligible same-account Cognito multi-Region replication for Region loss
  (including feature-plan, multi-Region KMS, issuer/routing, eventual-consistency
  and secondary-operation/auth-method limits) or an external IdP/re-enrollment
  flow. Account loss always needs the latter class of recovery with independently
  retained, human-verified old-subject→new-subject linkage. Until issuer,
  ActorSubjectId, passkey/MFA/M2M and stale-token tests pass, restored APIs remain
  disabled and R0B is data-only quarantine recovery.
  Cognito replication does not synchronize Region-specific Lambda triggers, WAF
  ACLs, email/SMS settings, log export or tags. SEC-33 therefore pins the
  secondary pre-token trigger ARN/version/alias/IAM, recreates and drift-checks
  those controls, and proves secondary tenant-bound human/M2M business tokens
  carry current server-controlled tenant/membership/grant/RecoveryAuthEpoch
  claims. A bootstrap token instead carries only ActorContext, exact bootstrap
  client/class and current environment/issuer `identity_recovery_generation`,
  never tenant claims; recovery increments that generation before routing.
  `RecoveryAuthEpoch`/`IdentityRecoveryGeneration` are logical value-object
  names; the only accepted JWT claim names are `recovery_auth_epoch`/
  `identity_recovery_generation`, with casing aliases rejected.
  Missing or stale class-appropriate parity blocks routing and admission.
- One business access token selects one tenant membership. Server-controlled
  claims, including `recovery_auth_epoch`, and the tenant registry produce a
  request-local `TenantContext`; tenant-bound human/M2M issuance binds the
  current tenant epoch and admission rejects an absent/stale value;
  switching tenant requires a new business token. A separate short-lived
  bootstrap token can access only the exact-subject membership selector,
  supplies `ActorContext` plus current `identity_recovery_generation`, and never
  tenant membership/epoch/business authority. A
  body/path/query/header tenant value can only be checked for equality and never
  selects authority. Missing/stale/suspended/wrong-cell context fails before a
  repository or provider call on every business route.
- API Gateway usage plans may shape tiers but are best-effort and API keys are
  not authentication. Hard limits for costly or billable operations are
  enforced by the application admission/usage boundary.

### 5.2 Synchronous application plane

| Lambda | Boundary | Permitted authority |
| --- | --- | --- |
| `query-api` | Dashboard/search/detail read models | Read-only projection table and prebuilt safe-view objects only; no tenant domain-object body/quarantine read |
| `source-api` | Source commands and policies | Acquisition table only |
| `content-api` | Editorial review and content commands | Content table only |
| `publishing-api` | Approval, OAuth callback, delivery status | DATA-04 and approved token envelope; OAuth exchange/refresh atomically persists an encrypted pending intent plus stable metadata-only DATA-21 safety-intent outbox and returns `202`/status. It has no Q-30/provider permission; FN-EVT-10/11 own exact Q-30 delivery/recovery and FN-WRK-28 owns Q-31 continuation |
| `newsletter-api` | Newsletter draft/version/approval commands | Newsletter table only |
| `cpo-api` | Tenant watch/filter/notification-policy commands | Tenant CPO overlay table only; platform station/tariff reads remain in `query-api` and platform sync remains in `platform-cpo-api` |
| `catalog-api` | Catalog import/review commands | Catalog table only |
| `operations-api` | Pipeline command/status/replay requests | Workflow table and named command queues only |
| `tenant-api` | Provisioning, membership, entitlement, lifecycle, placement and export/offboarding-run initiation | Writes only DATA-11 `PLATFORM#ORCH#...`/`TENANT#<id>#ORCH#...` partitions under `dynamodb:LeadingKeys`; no raw AUTH/ERASURE/SECJOURNAL write. Protected reductions persist ORCH pending + DATA-21 and return `202`; receipt continuations invoke only their immutable FN-WRK-29 alias. Increase/reactivate may invoke only its monotonic-increase alias. CMD-TEN-008 and the distinct CMD-TEN-020 atomically create their exact DATA-22 intents; FN-EVT-13/14 alone deliver the fixed Q-23 export-start or offboarding-decision lane. The API has no direct queue, Q-30, fence or participant authority and never waits on SQS |
| `session-api` | Bootstrap membership discovery/selection | Exact-subject derived membership projection and identity-flow port only; no tenant-control/business table write |
| `tenant-admission-api` | Internal access-decision and usage reserve-settle port | One bounded read-only DATA-11 `TransactGetItems` (or version-fenced equivalent), short-lived nonce/request-bound versioned `TenantAccessDecision` over IAM/SigV4-authenticated synchronous invocation; writes only DATA-12 reservation + co-located EVT-TEN-007 outbox atomically. No protected write, DATA-23/sibling fact route, public route or other business aggregate mutation |
| `platform-source-api` | Platform source-definition commands | Acquisition DATA-13 only under a separate platform-operator grant; no CPO or tenant table |
| `platform-cpo-api` | Platform CPO-sync commands | CPO DATA-14 command queue/table only under a separate platform-operator grant; no Acquisition or tenant table |
| `object-upload-api-<context>` | Upload reservation, exact-part capability, completion and abort control for one object-owning context | That context's reservation/lease records and exact generated S3 prefix only; client receives only a very short-lived checksum/length-bound `UploadPart` URL, never create/complete/general-put/list or a free-form context/key/cross-context claim |
| `object-read-api-<context>` | Bounded authenticated object Range reads for one context | Current admission plus opaque validated reference; exact key/version/Range only with forced safe response headers, no S3 URL/list/free-form key or cross-context authority |

Each is a small router for one cohesive boundary. It is not one Lambda per route.
The read-only `query-api` consumes rebuildable projections and never obtains
write access to business-context tables.
All tenant-facing adapters construct one trusted `TenantContext` and call
scope-first application ports. A shared Lambda execution role does not claim
per-tenant row IAM; typed repository keys, application policy and adversarial
tests are mandatory.

### 5.3 Asynchronous processing plane

| Worker | Trigger | Responsibility |
| --- | --- | --- |
| `pipeline-starter` | accepted run command | Start one versioned Step Functions execution |
| `source-scheduler-<scope>` | EventBridge Scheduler | Separate tenant and platform-reference deployments select due approved sources through distinct roles/indexes |
| `source-fetch-worker-<scope>` | scope-specific acquisition SQS | Fetch/validate one bounded source batch and write only its tenant or platform authority family |
| `content-worker` | content SQS | Normalize, validate, enrich, and create content state |
| `dedup-worker` | dedup SQS | Apply deterministic clustering and record a dedup run |
| `llm-task-worker` | model-task SQS | Execute one governed model task with one bounded fallback |
| `draft-worker` | editorial SQS | Rank facts and create reviewable drafts |
| `newsletter-worker` | newsletter SQS | Build or refine a newsletter version |
| `cpo-platform-sync-worker` | platform CPO SQS/schedule | Fetch authorized platform CPO evidence and write only platform-reference authority |
| `cpo-comparison-worker` | tenant-fair comparison SQS | Read immutable platform snapshot and write only one tenant comparison/alert transaction |
| `platform-fanout-planner-*` | platform fact queue | Query a bounded cell subscription index and emit fair, admitted tenant commands with immutable platform references; no authority write |
| `platform-replica-handoff-dispatcher-*` | DATA-17 stream | Deliver only durable replica revisions to the local fan-out queue and conditionally record handoff |
| `platform-replica-handoff-reconciler-*` | Scheduler | Recover pending replica-ready handoffs beyond the stream window without a second business effect |
| `catalog-worker` | catalog SQS | Validate imports and build catalog state |
| `publication-command-router` | Q-32 Standard ESM for exact `publication.approved.v1` | EventBridge durably targets Q-32, never this Lambda/Q-10 directly. The router binds Q-32 ARN to the schema, revalidates owner/tuple, recomputes the canonical `pub_...` group, then sends Q-10 with an explicit deterministic command `MessageDeduplicationId` and acknowledges only after acceptance. Runtime failure stays on Q-32/redrives with stable IDs. It has no DATA-04/provider/credential/Q-30/Q-31 authority |
| `x-delivery-safety-intent-producer` | Q-10 Publication FIFO only | Reserves the source-monotonic PublisherConnection safety sequence, persists canonical `safety_receipt_pending`, sends FIFO Q-30 with the identical canonical `pub_...` group/sequence and acks. Its role cannot consume Q-31, decrypt credentials, acquire the effect lease, write `posting`/DATA-19, reconcile or call the provider. FIFO stops at first failure |
| `x-delivery-safety-continuation` | Separately deployed exact FIFO Q-31 external-effect function/role | Verifies SEC-32 and condition-claims the exact next group/sequence while committing receipt + DATA-04 lease/`posting` + DATA-19 before one provider call. Cannot consume Q-10, create/send Q-30 or accept OAuth/another Q-31 class. It may share a code package with the producer, never a function or role; FIFO stops at first failure |
| `projection-worker-*` | consumer-specific SQS | Build versioned, disposable query projections |
| `progress-notifier` | progress SQS | Push a safe progress DTO to active WebSocket connections |
| `outbox-dispatcher-*` | Authoritative business-context or safe R1 DATA-12 usage DynamoDB Stream; never DATA-11/16/18 | Publish committed events to EventBridge. Tenant Management protected/control facts use only metadata-only DATA-23/FN-EVT-15 |
| `outbox-reconciler-*` | Scheduler for one business-context or DATA-12 outbox; never Tenant Management protected state | Recover overdue pending outbox records. Tenant Management protected/control fact recovery uses DATA-23/FN-EVT-16 |
| `safety-intent-outbox-dispatcher-*` | Exact metadata-only DATA-21 source/action stream | For HTTP-origin actions only, deliver one stable CMD-TEN-021 to the deployment-fixed Q-30 lane and conditionally mark delivery; Publishing deployments preserve the canonical `pub_...` group, source sequence and intent-ID deduplication on FIFO. API roles cannot send Q-30 and this role cannot access DATA-04/11 tables/streams, decrypt tokens, or perform transitions |
| `safety-intent-outbox-reconciler-*` | Exact DATA-21 source/action overdue GSI plus Scheduler | Recover commit-before-stream/send loss using the same message ID and exact Q-30 lane; no source-table/decrypt, broad queue, transition or effect authority |
| `tenant-control-command-outbox-dispatcher-<action>-<target>` | One exact metadata-only DATA-22 physical table/stream | Strongly reload exact ORCH/frozen-manifest metadata, reconstruct a closed command and deliver stable ID to one fixed queue; condition-mark DATA-22. It never reads current protected state/DATA-11 stream or forwards raw bytes; target verifies protected phase. No broker/result/Q-30/Q-31/data-selected destination authority |
| `tenant-control-command-outbox-reconciler-<action>-<target>` | Same physical DATA-22 overdue GSI plus Scheduler | Recover loss by reconstructing the same command from ORCH/frozen metadata with same ID/fixed destination; target still verifies protected phase. Same no-protected/broker/alternate-queue boundary |
| `tenant-semantic-outbox-dispatcher-<fact>` | One exact metadata-only DATA-23 physical fact stream | Publish the stable closed fact/reference to one deployment-fixed source/detail-type/custom bus and condition-mark DATA-23. It never receives/reads DATA-11/16/18 stream/protected images, invokes broker, sends queues or publishes sibling/default-bus facts |
| `tenant-semantic-outbox-reconciler-<fact>` | Same DATA-23 fixed-fact pending GSI plus Scheduler | Recover beyond stream retention without Scan using same event ID/fixed fact/bus; no protected stream/table or sibling publish authority |
| `tenant-control-command-fanout-planner-<action>` | Exact metadata-only DATA-22 fan-out control stream/reconciler wake | Strongly reload the frozen ORCH manifest, deterministically page stable target-leaf DATA-22 intents and condition-advance cursor/high-water/coverage. Completion requires exact count/hash coverage. No protected stream/table, broker invoke, queue/Q-30/Q-31 or sibling-action write |
| `replay-controller` | Audited operator replay command | Validate named consumer/range/reason/approval and send immutable existing messages to the exact replay path; no arbitrary payload editing or business-table mutation |
| `object-upload-reconciler-*` | Scheduler | Query one context's bounded expired reservation/lease, validation-deadline and pending-promotion indexes; abort/reconcile or emit stable CMD-OBJ-002, never complete or claim a business reference |
| `object-scan-service-normalizer-*` | Raw context Q-29 GuardDuty object result | Validate exact AWS-reserved source/detail type/schema/account/Region and context-owned plan/bucket plus eTag/version, resolve only the sparse worker GSI, strongly reload the tenant-leading candidate and emit canonical RES-OBJ-002 only to tenant-fair Q-26 service-verdict; early events retry only to deadline/queue age and no key/tag-derived authority is accepted |
| `object-scan-capability-broker-*` | Trusted synchronous supervisor invoke | Reload one authoritative pending candidate, mint a very short exact-version presigned GET and invoke the sandbox directly with the authoritative tenant as Lambda's required tenant-ID. Consume at most 4 KiB, strict-validate a closed fixed enum/boolean/bucket schema plus exact nonce/hash/profile, and reconstruct a new sanitized DTO; discard invalid raw output without logs/state and return fixed `SANDBOX_UNKNOWN`. URL/raw response never reaches supervisor/log/queue/state. Context-prefix version-read/KMS-via-S3 plus exact sandbox invoke only; no raw key input/parser/Sign/queue/copy |
| `object-scan-sandbox-*` | Synchronous broker invoke | Immutable Lambda `PER_TENANT` isolation; in NET-13/14 parse/scan only the broker-minted exact quarantine version and return at most 4 KiB of untrusted output. Tenant-ID selects the isolated execution environment but grants no domain authority; runtime role has no AWS application/EC2/log/data permission and cannot sign/send/promote; no provisioned concurrency, SnapStart or Function URL |
| `object-scan-supervisor-*` | Q-26 candidate/deadline/service-verdict queue family | Maps each event-source ARN to exactly one canonical schema/producer class before body validation; each mapping has a positive IaC-pinned maximum concurrency, candidate is capped, verdict/deadline capacity cannot be borrowed, and function reserved concurrency is at least their sum with account headroom. It never receives a body capability, parses bytes or consumes raw AWS events. It durably joins normalized inputs, invokes broker only after a current service-clean verdict, and signs SEC-29 RES-OBJ-001/sends Q-28 only after clean policy consensus; missing/failed/unknown terminalizes non-serving |
| `object-promoter-*` | Q-28 attested scan result | Never parse bytes; claim only the exact current candidate/profile/attempt/deadline still pending with no terminal result, then verify attestation/fence/quota, copy exact version to generated validated prefix, conditionally pin it, and rely on FN-WRK-20 for copy-before-pin recovery |
| `tenant-lifecycle-safety-intent-producer` | Separate physical Q-16 receipted-start and per-context/runtime ack lanes only | Independently verify the full start receipt/current protected phase before ORCH work. Drive barriers and commit one frozen-manifest lifecycle-fence DATA-22 fan-out control; FN-WRK-30 pages leaves and complete count/hash/high-water coverage gates progress. Then persist/send distinct final `SECURITY_NEGATIVE`. Cannot direct-send Q-15, consume Q-31, invoke broker aliases or raw-write protected state |
| `tenant-lifecycle-safety-continuation-<action>` | Separately deployed exact lifecycle-start or final-negative Q-31 function/role | Verifies/claims SEC-32 then invokes only its FN-WRK-29 alias. The start alias alone enters `suspending` and commits the producer-bound Q-16 outbox; the final alias alone commits suspended epoch/state + DATA-18. Continuations have no raw protected write, Q-16/ack, Q-30 or sibling-alias authority |
| `tenant-placement-safety-intent-producer` | Separate Q-18 control and per-context/runtime evidence lanes | Immutable queue ARN fixes producer/schema before parsing. It writes ORCH only; after target prepare persists/sends `PLACEMENT_START_FENCE`, and after receipted source/finalize persists/sends final `SECURITY_NEGATIVE`. Cannot consume Q-31, invoke broker aliases, fence sources or activate placement |
| `tenant-placement-safety-continuation-*` | Separately deployed exact Q-31 placement-start or final-security function/role | Verifies/claims one receipt and invokes only the matching FN-WRK-29 alias. Start alias commits producer-bound source-fence outbox; final alias condition-activates protected placement/authority/DATA-18. Continuations have no raw protected write, preparation lane, Q-30 or sibling alias |
| `tenant-placement-data-worker-*` | scoped placement-data queue | Prepare/finalize one tenant/context copy, prove the source-fence watermark, then under CMD-TEN-018 materialize indexes and conditionally flip only the context-local target fence; cannot change central placement, authority or route |
| `tenant-fence-controller-*` | Separate physical Q-15 lifecycle and placement queues per context/runtime | Map immutable queue ARN to CMD-TEN-007 or CMD-TEN-013 and its sole producer before parsing; commit one context-local fence plus acknowledgement outbox to the matching producer-bound ack lane |
| `tenant-offboarding-safety-intent-producer` | Separate Q-23 export-start, decision and participant-result lanes | Creates export-only ORCH runs for CMD-TEN-008. Each export/cleanup wave commits one frozen-manifest DATA-22 fan-out control; FN-WRK-30 pages leaves and exact coverage gates progress. For offboarding, freezes holdings/evidence and persists `ERASURE_START_FENCE` or terminal intent; nonterminal protected decisions use named broker aliases. Cannot direct-send Q-22, consume Q-31, raw-write protected state, tombstone/complete or mutate participant data |
| `tenant-offboarding-safety-continuation-*` | Separately deployed exact erasure-start or terminal Q-31 function/role | Verifies/claims one receipt and invokes only its FN-WRK-29 alias. The broker's start transaction commits bounded erasure-command outbox; terminal alias commits protected DATA-11/16/18/tombstone/fact. Continuations have no raw protected write, Q-30, general Q-23, sibling alias or participant data |
| `tenant-data-export-worker-*` | Exact participant Q-22 export lane | Read/export exactly one bounded holding and write immutable evidence; actual role is denied table/object/cache/token/connection delete, multipart abort and erasure/cleanup lanes |
| `tenant-data-erasure-worker-*` | Exact participant receipt-gated Q-22 erasure lane | Stage-delete only the allowlisted authoritative/derived tenant family after broker outbox dispatch; cannot export, clean residual markers or erase retained control/safety evidence |
| `tenant-data-cleanup-worker-*` | Exact participant Q-22 cleanup lane | After central staged-ack claim, delete only enumerated lifecycle inbox/outbox/marker identities and emit no self-retaining acknowledgement; cannot access business/object/cache/token/connection data |
| `tenant-erasure-verifier-*` | participant-scoped read-only verification queue | After residual lifecycle-marker cleanup, prove exact inventory/prefix/cache/connection absence and send deterministic central evidence; no participant mutation |
| `safety-evidence-writer-<SafetyLaneId>` | One exact source-action Q-30 lane/function/role/ESM in ORG-11 recovery Region | Immutable Q-30 ARN plus lane manifest binds intent class/source context/source action/lane version before parsing. Persist one canonical safety intent to S3-02 Object Lock plus DATA-20, sign SEC-32 RES-TEN-002 and send only matching Q-31; no source business/control/provider data or delete/retention-reduction authority |
| `tenant-control-safety-continuation-*` | One exact tenant-api-originated Q-31 action lane | Verify SEC-32 and queue-ARN/action/request/epoch/version binding, then invoke only the matching immutable FN-WRK-29 alias. A holding-registration continuation retries conditional conflicts; the last expected registration can activate only inside that broker transaction. No raw protected write, unqualified/version/sibling alias, cross-action queue, provider, ORG-11 write/Sign or participant data |
| `tenant-control-mutation-broker` | Trusted synchronous exact-alias invocation only | Sole raw writer for protected state. Alias selects transition; strong checks precede protected + ORCH + zero/one alias-defined DATA-23 fact + at most one DATA-22 control/single transaction. Bootstrap registers the provisioned-fact holding and frozen required-holding count/hash only. Each exact holding-registration transaction advances one versioned checklist; the transaction that completes it also writes active + EVT-TEN-011. Q-31 retry is idempotent and there is no separate finalizer. FN-WRK-30 pages, FN-EVT-13/14 commands, FN-EVT-15/16 facts. No stream/queue/provider authority |
| `publishing-oauth-safety-continuation-*` | One exact OAuth exchange/refresh FIFO Q-31 lane | Verify SEC-32, identical canonical `pub_...` group and source-monotonic sequence; condition-claim only the exact next PublisherConnection sequence while appending receipt plus DATA-19 checkpoint before one provider call. Separate effect/exchange/refresh FIFO lanes rely on this shared local sequence to prevent cross-lane inversion; early receipts retry. FIFO batch stops at first failure; request-local decrypt and uncertain reconciliation, no X-post or generic receipt authority |
| `tenant-usage-reconciler` | Scheduler/usage queue | Expire and reconcile idempotent DATA-12 reservations while atomically writing stable EVT-TEN-007 to the safe co-located outbox; scoped FN-EVT-01/02 publish it and cannot access protected Tenant Management stores; no billing authority |
| `restore-safety-intent-producer` | Disabled Q-27 command only | Under SEC-07/fences, use read-only ORG-11 audit; reconcile DATA-04/11 pending↔DATA-21, transition↔DATA-22 and transition/event↔DATA-23 plus DATA-16/18/19; keep FN-WRK-30/FN-EVT-10/11/13..16 disabled; then persist epoch-receipt-pending/send Q-30/ack. Cannot consume Q-31, invoke RecoveryAuthEpoch/DATA-18 mutation or enable traffic |
| `restore-safety-continuation` | Separately deployed exact Q-31 recovery-epoch function/role | Verify/claim receipt then invoke only FN-WRK-29 recovery-epoch alias; broker alone commits protected RecoveryAuthEpoch/DATA-18. B has no raw port/write, Q-27/ORG-11 audit/Q-30/traffic authority; shared package only |

`*` means the same code may be instantiated per context/consumer with a distinct
role, table, queue, concurrency, and alarm. A single broad relay or projection
role is not used merely to reduce the function count.
Every tenant-authority worker reconstructs scope only from a validated canonical
envelope, rechecks placement/policy where required, and applies per-tenant plus
cell budgets. FN-WRK-25 is the narrow raw AWS-service ACL exception and may emit
scope only after its worker-GSI lookup plus strong tenant-leading reload;
FN-WRK-24 reloads the candidate named by a trusted synchronous supervisor call
and supplies its authoritative tenant as the Lambda tenant-ID; FN-WRK-21
receives only an exact capability in a `PER_TENANT` execution environment and
has no tenant/domain authority to reconstruct. Shared standard queues use tenant fairness grouping; FIFO grouping is
`tenantId#orderingIdentity` only where ordering is an invariant.

### 5.4 Workflow and event plane

- Step Functions Standard coordinates coarse pipeline stages, waits, and human
  approval where durable orchestration adds value. It does not orchestrate every
  record or replace aggregate state.
- The owning context commits aggregate state plus a `PENDING` outbox item in one
  DynamoDB transaction.
- DynamoDB Streams wakes a context-scoped dispatcher. The dispatcher publishes a
  versioned integration envelope to an explicitly named custom EventBridge bus,
  checks per-entry results, and conditionally records dispatch evidence. Its
  role can call `PutEvents` only on that bus ARN and uses
  `ForAllValues:StringEquals` for the context's fixed `events:source` and
  `events:detail-type` sets, so every entry in a batch must be allowed. It is denied
  the default bus, so omission of `EventBusName` fails rather than silently
  changing the trust path.
- EventBridge routes each consumer to a dedicated SQS queue. Every target and
  target DLQ uses an explicit customer-managed symmetric KMS key; AWS-owned SQS
  keys/defaults are rejected. KMS policy grants `events.amazonaws.com` only
  Decrypt/GenerateDataKey for the approved source account/rule family, and queue
  policy permits SendMessage only from the exact rule ARN plus source account.
  The FIFO publication path first targets durable Standard Q-32 for the narrow
  `publication-command-router`, because
  an EventBridge rule target cannot compute the per-connection SHA-256 group or
  set an explicit FIFO deduplication ID. The router recomputes the group and
  sends Q-10 directly with the deterministic command ID; it acknowledges Q-32
  only after acceptance and has no business,
  credential, provider or safety-lane authority. SQS otherwise supplies
  backpressure, consumer-specific retry, concurrency control, and DLQ isolation.
- Before cell 2 activates, each platform-reference authority has a one-way,
  allowlisted source-bus/object replication route to a dedicated target-cell
  replica queue/role. Replica workers validate source context, authority epoch
  and revision and verify referenced target objects/hashes. In one transaction
  they write the DATA-17 revision plus a pending replica-ready handoff. A stream
  dispatcher and scheduled reconciler deliver that stable handoff to the local
  Q-20 fan-out planner only after durability, then conditionally record delivery.
  They publish lag/freshness and rebuild from approved authority evidence after
  a DLQ/gap; the route and handoff cannot write target business authority.
- The event `scope` is `tenant` with opaque `tenantId` or explicitly `platform`.
  Both variants carry a context-qualified authority; tenant routing also carries
  platform-controlled placement epoch, while every fact carries immutable
  `producerCellId`. Tenant commands carry `targetCellId`; cross-cell replication
  adds an outer transport-only `deliveryCellId` without rewriting the fact.
  Platform facts carry no tenant placement. For application events, custom
  EventBridge `source`, detail type, and detail are not sufficient producer
  identity; IAM binds the first two to a named role/custom bus, while exact
  schemas, canonical producer binding and any required signature/attestation
  bind the detail. AWS reserves the `aws.*` source namespace for service events;
  exact native-service filters plus the route/resource controls below establish
  that separate ingress boundary. EventBridge
  rules are routing, not authorization. Consumers validate scope/destination
  and tenant-fair grouping before application code.
- The consumer transaction claims a unique inbox key and applies the business
  effect together. Redelivery becomes a no-op.
- Before any `TENANT_BOOTSTRAP`, `HOLDING_REGISTRATION`, `LIFECYCLE_START_FENCE`, `SECURITY_NEGATIVE`,
  `EXTERNAL_EFFECT`, `PLACEMENT_START_FENCE`, `ERASURE_START_FENCE` or
  `ERASURE_TERMINAL_INTENT`, the source derives canonical SafetyLaneId from the
  immutable intent-class/source-context/source-action/lane-version tuple and
  sends CMD-TEN-021 through its exact Q-30 ARN to ORG-11. The lane-specific
  FN-WRK-26 persists immutable S3-02 plus DATA-20 evidence, signs that full lane
  identity in SEC-32 RES-TEN-002 and returns it through matching Q-31. The source
  recomputes the lane ID and condition-checks
  that receipt in the local transition; outage stops the action. During recovery,
  a receipt without a source commit is a conservative deny/reconcile intent, so
  an hourly snapshot tail cannot broaden access, resurrect a tenant or repeat an
  external effect.
- Q-30/Q-31 are Standard except Publishing external-effect and OAuth lanes,
  which are FIFO and preserve Q-10's canonical `pub_...` group, source-monotonic
  PublisherConnection safety sequence and intent-ID deduplication. Because
  separate FIFO lanes do not order one another, every Publishing continuation
  condition-claims only the exact next local sequence before a lease/checkpoint
  or provider call; an early receipt is retried. FIFO consumers stop at their
  first failed record and report it plus every later unprocessed record.
- For synchronous HTTP-origin tenant/OAuth actions, “the source sends” means the
  API atomically commits pending state plus a stable metadata-only DATA-21
  safety-intent outbox in one same-account/Region DynamoDB transaction and
  returns `202`; it never calls `SendMessage`. The source/action-specific
  FN-EVT-10 stream dispatcher or FN-EVT-11 overdue reconciler alone sends the
  exact Q-30 lane. For already-durable SQS-origin controllers, the named
  controller persists, sends and acknowledges only after send success so input
  redelivery closes the same gap.
- A direct membership/grant/entitlement reduction uses the HTTP-origin
  `SECURITY_NEGATIVE` path and cannot publish `changed` before FN-WRK-27 claims
  the receipt and invokes only its FN-WRK-29 receipt alias. Suspension uses two stages: tenant-api persists
  `lifecycle_start_receipt_pending` plus DATA-21, FN-WRK-13B claims
  `LIFECYCLE_START_FENCE` and invokes the start broker alias before the broker
  enters `suspending`/commits the Q-16 outbox, FN-WRK-13A
  then fences/drains contexts and sends the distinct final `SECURITY_NEGATIVE`,
  and the final action-specific FN-WRK-13B invokes only the broker final alias;
  the broker alone advances protected tenant epoch/state and appends DATA-18.
  Increase/reactivation is a separate one-scope transaction after all current
  fences/readiness pass through its monotonic-increase alias. API, A and B roles
  never receive raw AUTH/ERASURE/SECJOURNAL writes.
- During strangler operation the same rule applies inside every authoritative
  Node context through reviewed LEG-01/ART-17 separate producer/continuation
  workload identities and Q-30/31 lanes plus ART-19 vectors; producer credentials
  cannot decrypt/call/apply the protected transition and continuation credentials
  cannot consume original work or send Q-30. Package sharing cannot merge those
  process identities;
  the receipt and DATA-19-compatible intent commit before a provider call. A
  context without this evidence keeps the affected transition/effect disabled.
- Participant lifecycle work is also physically split. Export, receipt-gated
  erasure and residual cleanup use different Q-22 queues, functions and roles in
  AWS. Still-authoritative Node participants use three separately credentialed
  inbox/deployable identities with the same command separation; an export
  credential is explicitly denied delete/abort/cleanup and an erasure or cleanup
  credential cannot select another lane from a body field.
- Commands target one queue/consumer. Past-tense facts fan out through
  EventBridge. The named consumer worker's inbound adapter validates the fact's
  producer binding/cutover watermark and materializes the target command with
  the current trusted target-context authority epoch; there is no unnamed broad
  router role. Operational telemetry is not promoted to a business event.

![Transactional event and data flow](diagrams/rendered/AwsServerlessEventFlow.svg)

## 6. End-to-end flows

### 6.1 Query

1. The client authenticates and calls API Gateway.
2. The REST Cognito authorizer verifies signature, issuer, expiry and route
   scope. The application/approved Lambda authorizer also requires an access
   token and an allowed `client_id` (and `aud` only when deliberately issued),
   then verifies tenant membership, lifecycle, placement and grant.
3. `query-api` validates parameters and an opaque signed pagination token bound
   to tenant/platform scope, query and projection revision.
4. It reads only the matching scoped projection and prebuilt safe-view object.
   A tenant domain-object body is a separate `object-read-api-<context>` request
   with current admission and a capped exact-version Range; `query-api` does not
   issue a tenant-object S3 capability.
5. It returns a versioned UI DTO with correlation and cache policy metadata.

### 6.2 Long-running pipeline

1. `operations-api` validates `TenantContext`, entitlement, admission budget,
   authorization and tenant-qualified idempotency identity.
2. One Workflow-table transaction creates `PipelineRun(accepted)` and its outbox
   event; the API returns `202`, run ID, and status URL.
3. Event delivery reaches `pipeline-starter`, which conditionally records and
   starts the state-machine execution.
4. Coarse stages enqueue bounded, tenant-scoped context commands. Fair workers
   update only the same tenant/context aggregates and emit scoped facts.
5. Workflow state consumes facts and advances idempotently. Every terminal path
   is `completed`, `failed`, `cancelled`, or `needs_review`; no run stays silently
   in progress.
6. Safe progress events update only tenant/subject-bound WebSocket connections.
   Polling authorizes the same tenant run and reconstructs status after reconnect.

### 6.3 Governed AI task

1. A business application submits a named task such as `news.translate.v1` with
   `TenantScope`, content hash, locale, glossary version, policy version, and
   tenant plus cell budgets.
2. The AI adapter validates size/classification, isolates untrusted source text,
   redacts prohibited data, and performs prompt-attack checks.
3. Deterministic code or a tenant-qualified exact-hash cache is tried before a
   model when valid. Approved immutable platform references use a separate
   namespace; tenant prompts, retrieval and outputs never cross scope.
4. The policy selects Bedrock or another approved provider. One primary call and
   at most one bounded fallback are allowed; autonomous loops are forbidden.
5. Output passes schema, DLP, provenance, content, and domain validation.
6. A `ProposedVariant` is returned. Human workflow remains the only approval
   authority for publication-sensitive output.

Bedrock Guardrails can supplement prompt-attack and sensitive-information
inspection, but tool results and domain invariants still require deterministic
application checks. Guardrails are not the authorization system.

### 6.4 X publication

1. Preparation freezes `TenantId`, publisher connection, text, locale, source
   link, DLP result, length result, and content hash in `pending_approval`.
2. An operator approval is bound to delivery ID, content hash, actor, version,
   and expiry.
3. The tenant-scoped approval transaction records state and the
   closed `publication.approved.v1` fact in its outbox with immutable TenantId,
   channel, publisherConnectionId, publication/approval IDs/version, contentHash
   and stable event ID. The exact EventBridge rule durably writes Standard Q-32
   under SEC-34; the Q-32 ESM invokes `publication-command-router`, which validates owner/schema, recomputes
   the canonical group from the trusted tuple and sends
   `publication.delivery.requested.v1` to Q-10 with an explicit deterministic
   command deduplication ID and acknowledges Q-32 only after Q-10 accepts it.
   EventBridge target failure uses its encrypted target DLQ, router failure
   remains in Q-32/redrives, and the source outbox covers the upstream gap; all
   retries/replays preserve event/command IDs. The router cannot access Publishing state or safety/provider
   capabilities. FN-WRK-11A reloads DATA-04 and condition-matches every tuple,
   approval and hash field before reserving work.
4. The FIFO group is the bounded 56-character `pub_` plus uppercase Base32
   SHA-256 of the canonical length-prefixed `(TenantId, channel,
   publisherConnectionId)` tuple; raw concatenation is forbidden. The Q-10
   worker conditionally creates/reserves the tenant-qualified attempt in
   `safety_receipt_pending`, allocates the next source-monotonic
   PublisherConnection safety sequence, sends `EXTERNAL_EFFECT` to the FIFO
   Q-30 lane with the same group/sequence and stable intent-ID deduplication,
   then acknowledges Q-10. It does not acquire a lease or call the provider.
5. FN-WRK-26 persists the immutable safety evidence and returns SEC-32
   RES-TEN-002 through the matching FIFO Q-31 with that same group and sequence.
   On failure a FIFO consumer stops and reports the failed plus all later
   unprocessed records so group order is not skipped.
6. The Q-31 continuation verifies the route/receipt and condition-claims the
   exact next PublisherConnection sequence. In one Publishing transaction it
   records the receipt, acquires the `ExternalEffectLease`, moves the attempt to
   `posting`, and appends the DATA-19 pre-provider checkpoint. Only then does it
   perform exactly one create attempt with provider retries disabled. Separate
   OAuth/effect FIFO lanes cannot invert calls because the same local sequence
   gate retries an early receipt without advancing state. A lifecycle,
   placement or cutover fence atomically closes new leases only after its
   contract-specific start-fence receipt has been claimed.
7. A verified provider ID becomes `posted`; deterministic rejection becomes
   `failed`; a timeout or ambiguous 5xx becomes `uncertain`.
8. `uncertain` blocks blind retry and requires provider reconciliation or an
   explicit human decision. Existing-lease settlement remains permitted while a
   fence gate is closing; the fence acknowledgement waits for every lease to
   become terminal/reconciled.
9. No model call occurs after approval.

### 6.5 EPDK/CPO read path

1. The CPO adapter accepts only approved query/filter value objects. Authorized
   shared EPDK observations become explicit `PlatformScope`; tenant filters,
   alerts, reviews and editorial use remain tenant-owned overlays.
2. It resolves the exact allowlisted HTTPS host, path, method, and response-size
   policy; private IPs and redirects outside policy are rejected.
3. An authorized live response or approved fixture maps from external DTOs to
   CPO value objects. A `403` is recorded as blocked access, not bypassed.
4. Platform snapshot/provenance and a tenant comparison never share a
   transaction. Each owner commits its own scope and outbox transactionally.
5. Public/read-model DTOs omit credentials, cookies, raw certificates, and
   sensitive upstream diagnostics.

## 7. Data architecture

### Authority and consistency

- Each bounded context owns one DynamoDB table or explicitly justified aggregate
  family shared by eligible tenants. Platform reference authority is physically
  separated where tenant-wildcard access could reach it. No context directly
  reads or writes another context's table.
- Physical co-location does not make every row authoritative. During migration,
  a `(DataScope, boundedContext)` authority binding and epoch distinguish Node
  authority from AWS authority inside the same pooled table.
- Each platform-reference context has one environment authority binding/writer.
  A non-authority cell reads a local, rebuildable read-only projection/object
  replica carrying source authority epoch, revision and freshness; a stale or
  unavailable replica degrades explicitly and never enables a second writer.
- Tenant keys begin `TENANT#<tenantId>` and platform facts use the distinct
  `PLATFORM` scope. Every tenant-facing GSI is scope-leading; fixed-shard
  `CELL#...` indexes are worker-only routing projections for bounded due/outbox
  discovery and never mean `PlatformScope`. Tenant APIs have no `Scan` path.
  Repository ports require `DataScope`, and one transaction cannot mix tenants
  or tenant/platform authority except the single closed Tenant Management
  `TENANT_BOOTSTRAP_TRANSITION`: exact FN-WRK-27 verifies/claims and invokes only
  FN-WRK-29 bootstrap alias, which may condition-complete one immutable PlatformScope request while creating only its same-ID TenantScope
  control/holding cohort bound to one SEC-32 receipt. No generic repository,
  business/derived record, provider effect, second request/tenant or fan-out may
  use that exception.
- Strongly consistent reads are used only where a command invariant needs them.
  Queries use versioned eventual projections and display freshness.
- Optimistic aggregate versions and conditional expressions prevent lost
  updates. Unique conditional items protect business idempotency.
- One transaction contains only one context's aggregate/invariant, its inbox
  claim when consuming, and its outbox events. Cross-context transactions are
  forbidden even though DynamoDB can technically transact across tables.
- API idempotency, inbox/outbox identity, optimistic conditions, publication
  uniqueness, pagination, replay, progress and model usage all include scope.
- A transaction design remains far below AWS's maximum item/count/size limits;
  large content is referenced from S3.

### S3 object lifecycle

- Keys are generated by the adapter under `tenant/<tenantId>/<context>/...` or
  `platform/<context>/...` from domain identity, revision, and SHA-256; callers
  never supply arbitrary bucket/key paths.
- Upload a versioned, unreferenced candidate first, then make one exact
  `(key, versionId, checksum, size)` reference visible through the aggregate
  transaction. A failed transaction creates an invisible orphan that
  lifecycle/reconciliation can remove.
- Versioning, KMS encryption, Block Public Access, lifecycle, legal hold/Object
  Lock where required, and access logging are explicit IaC settings.
- Public UI assets are in a different bucket and account path from raw content,
  audit evidence, and release artifacts.
- Bucket-level versioning/default encryption are shared; prefix lifecycle or
  object retention requires reviewed rules/tests and is not an independent
  tenant boundary. An incompatible encryption, retention, residency or backup
  requirement is a cell/silo trigger. Tenant erasable data uses a
  context-instantiated multipart control broker. It owns create/complete/abort,
  lifecycle checks, reservation/byte budget, durable part leases and the final
  version pin. The client uploads bytes directly to S3 only with a very
  short-lived SigV4 `UploadPart` URL bound to one generated key, multipart ID,
  part number, signed content length/checksum headers and bucket-policy signature
  age. It never receives create/complete/general-put/list authority. Exact
  Authenticated reads instead use a context Lambda that rechecks current
  admission and returns one capped exact-version Range with safe media headers;
  it never returns a GET capability or allows enumeration/mutation.
- Multipart completion creates only a non-claimable candidate in the isolated
  context-owned S3-09 upload-quarantine bucket with a tenant-first key. One
  bucket/plan routes to one context Q-29 without object-key-derived authority.
  A trusted, non-parsing capability broker
  reloads that exact candidate and mints a very short-lived version-bound GET.
  The broker passes the URL directly using the strongly resolved tenant as the
  mandatory Lambda tenant-ID to a hostile-input sandbox in NET-13. Immutable
  `PER_TENANT` isolation prevents warm execution environments from crossing
  tenants; the sandbox has no runtime AWS application/data/log permission and
  returns at most 4 KiB of untrusted output. The broker alone strict-validates a
  closed schema and exact nonce/hash/profile, reconstructs a new fixed-field DTO,
  and turns any invalid response into `SANDBOX_UNKNOWN` without logging or
  persistence. URL, bytes and raw sandbox output never transit the supervisor.
  The account/Region default bus is reserved for native AWS service delivery;
  AWS rejects customer `PutEvents` entries whose source begins with `aws.`. As
  defense in depth,
  workload principals are explicitly denied `PutEvents` to it (including the
  omitted-name fallback), it accepts no cross-account `PutEvents` grant, and the
  Q-29 queue/KMS policy admits only the exact EVT-10 rule ARN/source account.
  Raw default-bus GuardDuty object results route once by exact context-owned bucket/plan to Q-29;
  tenant-first object keys are never parsed by EventBridge for authority. The
  context normalizer validates the service/account/Region/protection plan and
  exact version/eTag, resolves only the sparse candidate GSI, strongly reloads
  the tenant-leading record and emits canonical RES-OBJ-002 to the tenant-fair
  Q-26 service-verdict lane. Candidate and deadline inputs use separate Q-26
  queues, producer policies, DLQs and event-source mappings; the supervisor
  binds each queue ARN to exactly one schema before deserializing, so one direct
  producer cannot impersonate another. A different non-parsing supervisor joins that normalized result, invokes
  the broker chain only after a current service-clean result, and treats every
  missing/failed/unsupported/unknown outcome
  as non-clean, and alone signs RES-OBJ-001. A third non-parsing promoter verifies
  attestation and current fence/quota, copies only that exact version to the
  generated authority prefix, and conditionally exposes its opaque reference.
  The initial validation profile accepts at most 256 MiB, 1 GiB expanded,
  10,000 archive members and depth 20; context activation proves GuardDuty
  bucket/prefix headroom and measured scan/sandbox/single-copy deadline. Larger,
  unsupported or over-budget candidates fail before upload and remain non-serving.
  Scan admission is defense in depth, not proof of parser safety; downstream
  parsing remains least-privilege/sandboxed. Business parsers/readers cannot
  access quarantine.
- The upload reservation commits `completing` before S3 completion. Exact
  candidate version/hash, `pending_validation` and stable CMD-OBJ-001 outbox then
  commit together; FN-WRK-20 recovers complete-before-status crashes by an exact
  metadata/hash HEAD and adopt/delete rule, while the normal context outbox and
  scheduled reconciler make Q-26 candidate-lane delivery durable.

### Index policy

Every GSI must name its query, expected result bound, key distribution, and
consistency. Due-work and status-list indexes use time buckets and, only if load
evidence requires it, small deterministic hash buckets. A global partition such
as `status=READY` is prohibited. On-demand DynamoDB is the default; DAX,
ElastiCache, OpenSearch, and application sharding require measured activation
ADRs.

Tenant-facing indexes are tenant-leading. A named cell scheduler/reconciler may
use an explicit `CELL#cellId#work#timeBucket#fixedShard` cross-tenant operations
index only through a non-tenant API/role, bounded pages, projected tenant scope,
and fairness scheduler; it can never back a tenant-facing query. Every tenant
item also projects into fixed tenant-inventory buckets for fenced export/delete;
only a recovery role may use a time-bounded export/scan to prove absence.

## 8. Network architecture

![AWS security trust boundaries](diagrams/rendered/AwsServerlessSecurity.svg)

- CloudFront/WAF, API Gateway, Cognito, and public Lambda service endpoints form
  the managed ingress path. There are no public Lambda function URLs.
- Lambdas remain outside a VPC when they need only AWS APIs and ordinary outbound
  HTTPS. This reduces ENI, NAT, DNS, and cost failure modes.
- A dedicated connector VPC is conditional when an upstream requires a fixed
  allowlisted egress IP. Only connector functions enter those private subnets;
  they use a NAT Gateway/EIP and required VPC endpoints.
- The explicit non-connector exception is the hostile-object scan sandbox in
  NET-13: it uses a separate no-NAT/no-IGW subnet and only a policy-restricted S3
  endpoint for its exact presigned GET. It has no Logs/KMS/SQS/table/secret/EC2
  endpoint; supervisor-side telemetry contains no bytes or capability. Because
  AmazonProvidedDNS bypasses SG/NACL filtering, mandatory NET-14 associates a
  Resolver DNS Firewall walled garden: allow only the broker-pinned exact
  no-dot-bucket regional S3 hostname, with `TRUST_REDIRECTION_DOMAIN` scoped to that
  rule for its in-query AWS CNAME chain, then block `*` fail closed. A direct
  query to a CNAME target is still blocked. The broker
  rejects redirects/accelerate/dualstack host changes. Only aggregate DNS
  allow/block metrics are retained; query-name logs are disabled so blocked
  QNAMEs cannot become an exfiltration log channel. S3-09 server-access logging,
  CloudTrail object data events and raw sandbox-ENI/subnet flow logs are also
  disabled; request URI/referrer/user-agent/failed-request metadata is a hostile
  content channel. Management events, fixed-field application audit and coarse
  S3/network metrics remain.
- Security groups, route tables, endpoints, NAT, DNS resolver behavior, and
  egress firewall/proxy rules are IaC. Fixed egress never weakens TLS, host, path,
  redirect, or private-IP checks.
- S3/DynamoDB access is through AWS SDK endpoints and least-privilege IAM. VPC
  endpoints are added only for the named connector or NET-13 profiles and a
  measured cost/security benefit.

## 9. Runtime design

Each deployable is compiled as follows, with a separate output directory:

```bash
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 \
  go build -trimpath -tags lambda.norpc -ldflags="-s -w" \
  -o bootstrap ./cmd/<handler>
```

- `bootstrap` is executable and placed at the ZIP root.
- AWS SDK clients, HTTP transports, serializers, and immutable configuration are
  initialized once outside the handler. Stale connections reconnect. Mutable
  request, user, token, or tenant data never enters global state.
- Timeouts, memory, ephemeral storage, reserved/maximum concurrency, SQS batch
  and visibility settings, tracing, and log retention are explicit per function.
- Arm is the baseline for price/performance, but Arm/x86 and memory settings are
  benchmark evidence. More memory provides more CPU; it is not automatically
  cheaper.
- Lambda `PER_TENANT` execution-environment isolation is mandatory for FN-WRK-21
  whenever its object-validation context is activated, and otherwise Conditional
  for measured high-risk workloads. It does not isolate data or execution roles, adds cold-
  start/cost constraints, is immutable after function creation, and must be
  invoked through a supported trusted integration that derives the tenant ID
  from verified context. G0 must model tenant cardinality/churn against 2,500
  active-or-idle tenant environments per 1,000 configured concurrent executions,
  add throttling/backoff alarms, and prove the selected Region/invocation-source support,
  pricing, and incompatibility with function URLs, provisioned concurrency and
  SnapStart before an ADR enables any additional workload; FN-WRK-21 activation
  fails with no shared-environment fallback if `PER_TENANT` is unavailable or
  this capacity/support/cost gate cannot pass.
- SnapStart is not available for the OS-only runtime. Provisioned concurrency is
  conditional on a measured cold-start SLO and targets a published alias, never
  `$LATEST`.
- The `provided.al2023` lifecycle is a monitored dependency: AWS currently
  schedules deprecation for 2029-06-30, create blocking for 2029-07-31, and
  update blocking for 2029-08-31. CI raises an owned upgrade item well before
  those dates and verifies the dates against the runtime support table.

## 10. Deployment architecture

AWS SAM/CloudFormation stacks are split by lifecycle and ownership:

1. `foundation`: KMS, audit buckets, artifact access, budgets, notification
   channels, and shared deployment roles.
2. `edge-identity`: Route 53 records, ACM, CloudFront, API/edge WAF, separate
   Cognito user-pool WAF, deletion-protected/retained Cognito, Regional
   REST API, tenant-context integration, and optional WebSocket API.
3. `tenant-control`: tenant registry/membership/entitlement/placement authority,
   usage/admission evidence, and audited lifecycle operations.
4. `data-<context>`: pooled context table, PITR, backup policy, stream, generated
   scope-qualified bucket references,
   and least-privilege roles.
5. `eventing`: custom bus, scoped schemas, fair queues, DLQs, policies, and replay controls.
6. `workflow`: Scheduler, Step Functions, workflow table, status/progress paths.
7. `compute-<context>`: APIs, workers, event mappings, versions, aliases, and
   CodeDeploy preferences.
8. `observability`: log groups, metrics, usage evidence, dashboards, alarms, synthetics, and
   incident routing.
9. `recovery-safety` in ORG-11/selected recovery Region: producer-class Q-30
   lanes, FN-WRK-26, S3-02 WORM safety prefix, DATA-20, SEC-32 and source-specific
   Q-31 policies; independently deployed and never in the security/log account.
10. Source `compute-<context>` and `tenant-control`: exact DATA-21 table/stream/
   overdue GSI plus FN-EVT-10/11 safety-intent deployments for each approved
   HTTP-origin Q-30 lane. `tenant-control` also owns physical DATA-22 command
   control/leaf lanes with FN-WRK-30/FN-EVT-13/14 and metadata-only DATA-23 fact
   lanes with FN-EVT-15/16. Stream/schedule/GSI mappings and roles cannot be
   shared across source/action/queue or fact/source/detail-type/bus.
11. `recovery`: mandatory production R0B cross-account/cross-Region vault/copy
   policy, whole-cell and tenant-selective restore automation, read-only ORG-11
   audit role and reconciliation jobs; other cross-Region copies remain Conditional.

Nested stacks may compose these units, but each resource retains a named owner,
deletion policy, data class, recovery rule, cost tag, and least-privilege role.

## 11. Well-Architected alignment

| Pillar | Architectural response |
| --- | --- |
| Operational excellence | IaC, immutable artifacts, JSON telemetry, runbooks, game days, deployment receipts |
| Security | Multi-account isolation, OIDC, Cognito/JWT, least privilege, KMS, secrets, WAF, audit, AI input/output gates |
| Reliability | Local transactions, outbox/inbox, SQS backpressure, DLQs, reconciliations, PITR, restore drills, canaries |
| Performance efficiency | Arm/static binaries, asynchronous work, per-worker sizing, on-demand capacity, benchmark-driven tuning |
| Cost optimization | No idle clusters, conditional NAT/provisioned concurrency/search/cache, budgets, cost-per-outcome metrics |
| Sustainability | Bounded execution, Arm baseline, no permanent unused compute, retention and right-sizing reviews |

## 12. Architecture decision gates

The solution is ready to implement only when the following are approved:

1. Primary Region and account/landing-zone model.
2. Workload baseline, peak/replay capacity, and Arm/x86 benchmark method.
3. Context map, first migration context, aggregate invariants, and authority.
4. DynamoDB keys/GSIs/retention and S3 classification per first context.
5. Synchronous-interface identity, Cognito WebAuthn migration, business
   authorization, and session revocation behavior.
6. Event envelope, command contracts, outbox/inbox, replay, and schema policy.
7. Model providers, Bedrock Region/model access, DLP, quality, fallback, and spend
   limits.
8. Egress design and upstream authorization for EPDK/X/sources.
9. SLOs, RPO/RTO, backup retention, restore acceptance, and incident ownership.
10. OIDC trust, supply-chain policy, artifact signing, environment promotion,
    canary, and rollback.
11. Pool isolation model, tenant/platform classification, trusted token/context,
    lifecycle, scope-first storage/event/cache contracts, usage/admission and
    tenant-impact thresholds.
12. Cell sizing/placement, mandatory FN-WRK-21 Lambda tenant isolation and any
    additional Conditional tenant-isolated workloads, pool-to-cell/silo
    promotion triggers, fencing, recovery and rollback.

## 13. Primary AWS references

- [Go on Lambda](https://docs.aws.amazon.com/lambda/latest/dg/lambda-golang.html)
- [Lambda OS-only runtimes](https://docs.aws.amazon.com/lambda/latest/dg/runtimes-provided.html)
- [Packaging Go ZIP functions](https://docs.aws.amazon.com/lambda/latest/dg/golang-package.html)
- [Lambda quotas](https://docs.aws.amazon.com/lambda/latest/dg/gettingstarted-limits.html)
- [Cognito authentication and passkeys](https://docs.aws.amazon.com/cognito/latest/developerguide/authentication.html)
- [Cognito user-pool multi-Region replication](https://docs.aws.amazon.com/cognito/latest/developerguide/user-pool-multi-region.html)
- [DynamoDB transactions](https://docs.aws.amazon.com/amazondynamodb/latest/APIReference/API_TransactWriteItems.html)
- [Lambda with SQS](https://docs.aws.amazon.com/lambda/latest/dg/with-sqs.html)
- [Bedrock prompt-attack guardrails](https://docs.aws.amazon.com/bedrock/latest/userguide/guardrails-prompt-attack.html)
- [AWS SAM gradual deployments](https://docs.aws.amazon.com/serverless-application-model/latest/developerguide/automating-updates-to-serverless-apps.html)
- [AWS SaaS tenant-isolation fundamentals](https://docs.aws.amazon.com/whitepapers/latest/saas-architecture-fundamentals/tenant-isolation.html)
- [AWS cell sizing](https://docs.aws.amazon.com/wellarchitected/latest/reducing-scope-of-impact-with-cell-based-architecture/cell-sizing.html)
- [Lambda tenant isolation](https://docs.aws.amazon.com/lambda/latest/dg/tenant-isolation.html)
- [CloudFormation Lambda `TenancyConfig`](https://docs.aws.amazon.com/AWSCloudFormation/latest/TemplateReference/aws-properties-lambda-function-tenancyconfig.html)
- [GuardDuty S3 scan-result EventBridge events](https://docs.aws.amazon.com/guardduty/latest/ug/monitor-with-eventbridge-s3-malware-protection.html)
- [`PutEventsRequestEntry` default-bus behavior](https://docs.aws.amazon.com/eventbridge/latest/APIReference/API_PutEventsRequestEntry.html)
- [EventBridge IAM condition keys for producers](https://docs.aws.amazon.com/eventbridge/latest/userguide/eb-use-conditions.html)
- [Set-safe EventBridge custom-bus producer policy example](https://docs.aws.amazon.com/eventbridge/latest/userguide/eb-event-bus-example-policy-cross-account-custom-bus-source.html)
- [EventBridge event structure and reserved `aws.*` source namespace](https://docs.aws.amazon.com/eventbridge/latest/ref/events-structure.html)
- [`NotAuthorizedForSourceException` result behavior](https://docs.aws.amazon.com/eventbridge/latest/APIReference/API_PutEventsResultEntry.html)
- [GuardDuty Malware Protection for S3 quotas](https://docs.aws.amazon.com/guardduty/latest/ug/malware-protection-s3-quotas-guardduty.html)
- [S3 `CopyObject` limit](https://docs.aws.amazon.com/AmazonS3/latest/API/API_CopyObject.html)
- [AmazonProvidedDNS rules and SG/NACL filtering limitation](https://docs.aws.amazon.com/vpc/latest/userguide/AmazonDNS-concepts.html)
- [Route 53 Resolver DNS Firewall](https://docs.aws.amazon.com/Route53/latest/DeveloperGuide/resolver-dns-firewall.html)
- [S3 server-access log fields](https://docs.aws.amazon.com/AmazonS3/latest/userguide/LogFormat.html)
- [CloudTrail advanced data-event selectors](https://docs.aws.amazon.com/awscloudtrail/latest/userguide/filtering-data-events.html)
- [SQS fair queues](https://docs.aws.amazon.com/AWSSimpleQueueService/latest/SQSDeveloperGuide/sqs-fair-queues.html)
