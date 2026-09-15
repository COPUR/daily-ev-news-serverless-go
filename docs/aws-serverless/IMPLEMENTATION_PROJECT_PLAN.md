# Go-Native AWS Serverless Implementation Project Plan

Status: Proposed plan; application scaffolding, AWS provisioning, and migration require Gate G0 approval

Last reviewed: 2026-09-14

## 1. Objective and outcome

After Gate G0, evolve this architecture-only `daily-ev-news-serverless-go`
repository into a platform that can build, test, deploy, operate, recover, and
safely migrate the approved bounded contexts to AWS. The proposed backend is Go
native, compiled for `linux/arm64`, and deployed as static ZIP Lambda functions
on `provided.al2023` through AWS SAM/CloudFormation.

The project is not complete when a Lambda returns `200`. Completion requires
domain and contract parity, one named authority, least privilege, durable
outbox/inbox processing, governed AI, immutable CI/CD promotion, alarms/runbooks,
restore/replay, cost evidence, and a rehearsed rollback for every cut-over
context.
The approved target also requires a Pool that proves tenant identity/scope,
fairness, lifecycle, tenant-safe restore and measured cell/silo placement; shared
resources alone are not multi-tenant readiness.

## 2. Planning assumptions

- One cross-functional delivery team is the estimating unit: two to four Go
  engineers, one platform/SRE engineer, shared security, data, QA, product, and
  editorial/CPO domain owners.
- Estimates are elapsed engineering ranges, not contractual dates. External
  identity, EPDK, X/provider access, security review, and AWS account work can
  extend them.
- Work packages inside a milestone may run in parallel only when their dependency
  and shared-contract gates are satisfied. Milestones and tenant/context cohort
  cutovers remain sequential.
- The current Node/MongoDB platform continues to operate. Go shadow stores are
  non-authoritative until a signed tenant/platform cohort and context switch.
- Initial production is one Region and one writer. The project does not hide a
  multi-Region or dual-write program inside the first release.
- The proposed default is one pooled cell per environment. Tenant-owned state is
  scope-qualified; platform reference authority is explicit. A new cell or Silo
  is Conditional and uses the same binary/contracts after placement/fence gates.

## 3. Work breakdown and sequence

### M0 — Decision and evidence baseline (2–4 weeks)

| Work package | Deliverable | Dependency | Acceptance evidence |
| --- | --- | --- | --- |
| WP-0.1 Capability inventory | Every current API route, scheduler, worker, MCP tool, auth, model, CPO, catalog, newsletter, publication, and operator capability marked `port`, `edge-alias`, `retain`, `companion`, `defer`, or `retire` | None | 100% disposition report; no silent omission |
| WP-0.2 Workload fixtures | Tenant population/tier/residency plus per-tenant request, payload, data, quarantine object/GB/scan, event, queue/replay, connector, publication, model/token/spend distributions, bursts, skew and current cost/ops effort | Current telemetry and sanitized fixtures | Signed dataset manifest, top-tenant shares and sampling limits |
| WP-0.3 Requirements baseline | Versioned manual Markdown requirements baseline plus ownership-assignment template | WP-0.1 | Every active requirement has priority, architecture/BOM/WP/test/gate; accountable role and named owner are explicit G0 blockers |
| WP-0.4 Architecture decisions | Region, accounts/cell, ORG-11 recovery-safety trust plane, REST/WAF edge, pool isolation, tenant identity/scope/lifecycle, SEC-33 identity DR, contexts, data/event/cache/fairness, R0A/R0B recovery, migration, pool-to-silo placement and deterministic renderer container/toolchain | WP-0.1–0.3 | Architecture owner accepts the renderer-container ADR and remaining decision set before G0 so WP-0.7 can render/review current views; G0 later ratifies the complete baseline. Includes same-Organization/advanced-DynamoDB backup, identity serving-vs-data-only, tenant-impact, promotion and threat/data decisions |
| WP-0.5 Compute/TCO benchmark | Node baseline vs Go Arm/x86 Lambda and Fargate for the read-only pilot | WP-0.2 | Reproducible latency/cold-start/cost/package/ops report |
| WP-0.6 First-context decision | EPDK/read projection or another low-risk context selected with owner and rollback | WP-0.1–0.5 | Go/no-go record and Gate G0 |
| WP-0.7 Current architecture views | Review DIA-011..038 source-only Pool use-case proposals, then using WP-0.4's approved renderer-container ADR create approved post-Pool/safety source+render views without rewriting the frozen provenance baseline | WP-0.4 | Proposal syntax/catalogue/no-SVG gate passes before ADR; promoted account/trust, event/safety, security/object-sandbox, DDD, use-case and CI views match normative narratives; source/render/link/security checks and architecture review pass in M0 and remain automated before G1 |
| WP-0.8 Client scope migration (`Proposed`) | For every endpoint the reconciled operation inventory moves from `baseline` to a named read grant — 46 of 129 by the count the open reconciliation carries — three artefacts each: the grant itself, the identity-provider client-scope change, and an IDOR fixture. It is a decision and a configuration change, not a configuration edit | WP-0.4 identity ADR (serverless ADR-0006), because the grant model follows the token model; the frozen operation inventory on `main` for the endpoint list | G0 accepts the grant per endpoint, the client-scope change and the identity-provider configuration decision. **G3 accepts the measurement**: the named reads answer under their grants against a live tenant with paired Tenant A / Tenant B / Platform fixtures that fail when the grant is removed. NFR-SEC-001, NFR-TEN-001, NFR-TEN-004 |

WP-0.8 is the one M0 package whose proof arrives at a later gate, and that is
deliberate: it changes the identity-provider client configuration and the SPA
token request, both settled by the identity ADR, so it has to be decided before
any grant is spelled into the contract — while the only honest proof that a
grant works is a live tenant read at G3. It is the only open item in the
contract reconciliation that blocks a gate. The endpoint list is not final until
one operation inventory exists on `main`; until then the scope is the rule, not
the count.

Before benchmarking, approvers record numeric pass/fail values for p95/p99
latency, cold-start tail, error rate, package size, monthly fixed/variable cost,
cost per successful operation, backlog drain, RPO/RTO, and staffing/operational
burden. Thresholds cannot be chosen after results are visible.
The workload gate includes the maximum quiet-tenant p95/p99 latency, error and
queue-dwell impact while one tenant dominates the cell.

### M1 — Repository and landing-zone foundation (2–3 weeks)

| Work package | Deliverable | Dependency | Acceptance evidence |
| --- | --- | --- | --- |
| WP-1.1 Repository scaffold | Go module, pinned toolchain, governance/bootstrap files, approved pilot `cmd/internal/contracts/infra/test/docs` paths, AGENTS rules | G0 | Clean clone builds/tests without cloud credentials |
| WP-1.2 DDD/tenancy fitness tool | Go analyzer for domain/application/adapters/context boundaries plus required `TenantId`/`DataScope` ports, keys, GSIs, objects and caches | WP-1.1 | Tenant A/Tenant B/Platform positive and negative fixtures |
| WP-1.3 Contract toolchain | OpenAPI/JSON Schema generation, compatibility, discriminated tenant/platform scope and trace checks | WP-1.1 | Drift/break/orphan/missing-scope fixtures fail CI |
| WP-1.4 AWS accounts/OIDC | Dev/stage/prod plus separately protected ORG-11 recovery-safety account/Region roles, boundaries, AWS Organizations/Backup trusted access, artifact/signing bootstrap and budgets | Account approvals | Source/recovery OIDC and execution-role cross-deny, organization/account drift and CloudTrail evidence |
| WP-1.5 SAM baseline | Nested stack skeleton, health/query Lambda, explicit logs/alarms/version/alias | WP-1.1, WP-1.4 | Arm `provided.al2023` sandbox canary/rollback |
| WP-1.6 Developer harness | Deterministic fixtures, local handler tests, DynamoDB Local where useful, make targets | WP-1.1–1.3 | One-command documented verify path |

### M2 — Reliability and security substrate (3–5 weeks)

| Work package | Deliverable | Dependency | Acceptance evidence |
| --- | --- | --- | --- |
| WP-2.1 DynamoDB/S3 adapters | Scope-first conditional/versioned repository, tenant-leading keys/GSIs, worker-only cell indexes/inventory, single-writer platform separation, read-only cell replicas, atomic replica-ready handoff, exact short-lived part/version capabilities, context upload reservation/reconciler and split GuardDuty service-normalizer + sanitizing capability broker/`PER_TENANT` sandbox/supervisor/promoter quarantine path | G1 | Cross-tenant/no-scan/conflict/orphan/replica/capability tests plus plan/eTag/profile mismatch, early-before-GSI, malicious/unknown/late/disagreeing service verdict, sandbox no-AWS/network/log/DNS-exfil with exact S3 resolution, cross-tenant warm-reuse persistence denial, raw-response/body/capability sentinel non-leakage through the closed broker DTO, old-attempt and copy-before-pin races |
| WP-2.2 Outbox/inbox | Context semantic outbox/inbox including safe R1 DATA-12 usage; DATA-21 safety; physical DATA-22 command control/leaf with FN-WRK-30/FN-EVT-13/14; physical metadata-only Tenant Management control-fact DATA-23 lanes with FN-EVT-15/16; scoped envelopes/exact bus/queue | WP-2.1 | Source+DATA-21, protected/ORCH+DATA-22/23 and DATA-12+local EVT-TEN-007 outbox atomic commits; no DATA-11/16/18 semantic mapping; lost wake, fan-out coverage; real protected/sibling stream non-delivery; DATA-12 role denial on protected/fixed-route siblings; fixed queue/fact/bus/KMS positive/negative and publish/log exfil denial |
| WP-2.3 EventBridge/SQS/DLQ | Cell custom bus, producer-bound rules, SEC-34 customer-managed-key/exact-rule policies for every EventBridge SQS target/target DLQ, durable publication Q-32 input, SQS fair grouping/work classes, platform-to-tenant fan-out planners, durable replica-ready dispatcher/reconciler, native-service-only context bucket/plan GuardDuty default-bus route to raw Q-29, FN-WRK-25 RES-OBJ-002 normalization, separate Q-26 candidate/deadline/service-verdict lanes with queue-ARN/schema binding and per-mapping maximum concurrency whose sum fits FN-WRK-23 reserved concurrency/account headroom, attested Q-28 joins, partial batches, concurrency and DLQs | WP-2.2 | Poison/redrive/out-of-order/cross-tenant replay/fan-out, Q-32 router crash before/after Q-10 send with stable-ID redrive, replica crash, default/custom-bus confusion, AWS-owned/default/omitted target-key rejection plus real encrypted target/forced-DLQ delivery, AWS-service schema/account/Region/plan/bucket/eTag mismatch, early-index retry, cross-lane producer impersonation, queue-ARN/schema mismatch, duplicate/late/disagreeing result and candidate-flood skew proving deadline/verdict SLO/capacity tests |
| WP-2.4 Workflow/status/progress | Pipeline process state, Standard workflow, status API, optional WebSocket | WP-2.1–2.3 | Duplicate start, timeout, reconnect/poll parity |
| WP-2.5 Identity/security | REST/API WAF, separate Cognito user-pool WAF, retained/deletion-protected Cognito passkeys and tenant-bound claims, Tenant Management membership/lifecycle/entitlement/placement/fence, SEC-33 Region/account identity-DR profile, IAM/KMS/secrets and connector controls | WP-1.4–1.5 | Forged/stale/suspended/wrong-tenant/IAM/passkey/SSRF/secret plus secondary trigger/WAF/log/notification/tag parity, deletion/drift, identity-quota and data-only-on-failure tests |
| WP-2.5A Tenant lifecycle/fence | Separate 13A/B, 15A/B, 18A/B and 27 receipt roles; FN-WRK-29 exact-alias protected mutation broker; ORCH/AUTH/ERASURE/SECJOURNAL PK separation; versioned provisioning holding checklist with last-registration activation; DATA-22/FN-WRK-30/FN-EVT-13/14 command fan-out; Q-16 and Q-18 physical lanes; split FN-EVT-06A/B/C and LEG-03 export/erasure/cleanup identities; DATA-21 safety path, DATA-18 journal, placement router, SafetyLaneId Q-30/31/26 and LEG-01 protected producer/continuation split | WP-2.1–2.5 | Real tenant-api/A/B credentials fail protected Update/TransactWrite and sibling/unqualified/version aliases; concurrent/out-of-order/duplicate holding receipts prove only the last expected count/hash transaction activates + EVT-TEN-011, Q-31 crash recovery and no separate finalizer; real DATA-22 stream/queue/KMS lane tests, fan-out cap/+1/crash-page/coverage, target-side SEC-32/current-phase verification, Q-16/18/22/23/30/31 impersonation, Node LEG-01/03 credential denial, lifecycle start-before-fence/final-negative and no reduction-before-receipt. Bootstrap/placement/terminal transaction cap/+1 and mixed-runtime recovery/effect tests gate serving |
| WP-2.6 Observability/SLO | JSON logs/traces, bounded metrics, tenant usage/reservations, fairness/skew, Cognito category quota and Lambda tenant-isolation environment/cold-start/cost dashboards/alarms/runbooks; explicit sandbox no-Logs/no-DNS-query-name/no-S3-access-or-data-event/no-raw-flow-log boundary observed only by fixed service/supervisor and aggregate metrics | WP-1.5, WP-2.1–2.5A | Alarm-to-owner, identity/tenant-isolation capacity, sentinel log/query/referrer/user-agent/path denial and DNS Firewall drift, tenant-impact and privacy/cardinality game day |
| WP-2.7 Backup/recovery | Split R0A/R0B; DATA-21 safety path; hourly DATA-04/11/16/18/19 and every activated DATA-21/22/23 copy; receipt broker alias; bidirectional source↔21, origin-class transition↔22 and transition↔23 reconciliation; identity DR | WP-1.4, WP-2.1–2.3, WP-2.5A | Fail every safety/command/fact stream-page-dispatch-mark edge; both skew directions per receipt/API/A/fact origin quarantine or deterministic reconstruction before FN-WRK-30/FN-EVT-10/11/13..16; copy/restore, identity and no-repeat pass |
| WP-2.8 Immutable promotion | Build-once bundle, SBOM/provenance, Signer, dev/stage/prod canary/rollback | WP-1.4–1.5 | Same hashes and signed deployment receipt |

### M3 — Read-only EPDK/query pilot (2–3 weeks)

| Work package | Deliverable | Dependency | Acceptance evidence |
| --- | --- | --- | --- |
| WP-3.1 EPDK ACL adapter | Typed requests, host/DNS/TLS/redirect/size controls, explicit `403` | G2 | Approved/hostile fixture suite; no APK/WAF bypass |
| WP-3.2 CPO read model/serializer | Exact platform-fact/tenant-overlay mapping and UI DTO parity | WP-3.1 | Tenant A/Tenant B/Platform golden serializer/price/money/location fixtures |
| WP-3.3 Query API | Tenant-bound JWT/scope read API, opaque tenant-bound pagination, freshness metadata | WP-3.2 | IDOR/auth/load/skew/consistency tests |
| WP-3.4 Cloud benchmark | Arm/x86 memory tuning, latency/cost/availability/security comparison | WP-3.3 | Gate G3 decision report |

Live EPDK access is not a CI prerequisite. Authorized production connectivity is
tested only from an approved environment; a `403` remains a valid blocked result.

### M4 — Acquisition shadow (3–4 weeks)

- WP-4.1 SourcePolicy/AcquisitionRun/RawItemReceipt aggregates and contracts.
- WP-4.2 Tenant/platform-scoped scheduler, fair leases/idempotency, source queue,
  admission and run acceptance.
- WP-4.3 HTTP/feed connectors, tenant/private versus platform/shared evidence,
  generated S3 keys and bounded batching.
- WP-4.4 Outbox facts into Content shadow commands and read projections.
- WP-4.5 Node-vs-Go identity/hash/error/access-policy reconciliation over the
  approved observation window.

Gate G4 requires no source-policy regression, bounded rate/concurrency, safe
duplicate/DLQ/replay, and agreed parity on accepted/blocked/rejected receipts.

### M5 — Content, deduplication, and governed AI (4–6 weeks)

- WP-5.1 Article/variant aggregate, revisioned S3 bodies, lifecycle invariants.
- WP-5.2 Deterministic normalization, enrichment, localization pre/postconditions.
- WP-5.3 Dedup run/cluster model and deterministic fixture parity.
- WP-5.4 Provider-neutral task gateway for localization, translation,
  homologation, newsletter refinement, and proposal tasks.
- WP-5.5 Bedrock/external/local-dev adapters, Guardrails, DLP, strict schemas,
  tenant-local exact-hash cache, tenant plus cell call/token/time/spend
  reservations/circuits and no cross-tenant retrieval/training.
- WP-5.6 Editorial review state, quality/eval corpus, traceability and cost per
  accepted result.

Gate G5 requires bounded amplification, no autonomous loop, no model mutation or
approval authority, deterministic failure state, agreed content/dedup parity, and
an editorial quality threshold recorded before evaluation. Every untrusted-object
context activated here also reruns the full FN-WRK-20..25, Q-26/28/29,
RES-OBJ-002/001, SEC-28..30 and NET-13/14 capacity, isolation and fail-closed gate.

### M6 — Newsletter and governed publication (4–6 weeks)

- WP-6.1 Newsletter document/version aggregate and item revision approvals.
- WP-6.2 DailyPublication preparation, content hash, expiry, operator approval.
- WP-6.3 Cognito/operator grant and X OAuth2/PKCE/token-envelope lifecycle:
  API atomically persists encrypted DATA-04 pending state plus metadata-only
  DATA-21 intent and returns `202`; exact FN-EVT-10/11 deliver/recover Q-30,
  FN-WRK-28 consumes Q-31, commits DATA-19, then performs one exchange/refresh.
- WP-6.4 FIFO delivery, PublicationAttempt reservation/result/effect-lease
  ledger and sequence-conditioned minimal DATA-19 recovery checkpoints through
  durable Q-32 → FN-EVT-12 plus separately deployed FN-WRK-11A/11B roles; Q-10/Q-30/Q-31 keep
  canonical group/source sequence and exact dedup IDs. Provider retries are
  disabled for create; connection, uniqueness, idempotency and message group
  include tenant scope.
- WP-6.5 `uncertain` reconciliation, duplicate/crash/timeout fault injection.
- WP-6.6 SES or external newsletter-delivery adapter decision and implementation
  only if newsletter sending—not merely authoring—is in scope.

Gate G6 requires zero duplicate or reordered external publication across
injected failures, SEC-34 encrypted EventBridge→Q-32 target/DLQ and router
before/after-Q-10 crash recovery, FIFO first-failure safety, FN-EVT-12 group/dedup proof,
11A provider/decrypt denial and 11B Q-30/cross-action denial, no model call after
approval, inaccessible credentials outside Publishing, and
reconciled `uncertain` outcomes. Tests use a non-production channel/account.
Every untrusted-object context activated here independently reruns the full
FN-WRK-20..25, Q-26/28/29, RES-OBJ-002/001, SEC-28..30 and NET-13/14 capacity, isolation and
fail-closed gate.

### M7 — CPO, catalog, administration, and remaining capabilities (3–5 weeks)

- WP-7.1 Platform-scoped CPO profiles and immutable tariff/station snapshots plus
  tenant-scoped `CpoWatch` create/change/delete contracts, transactional
  watch-and-fixed-shard subscription-index mutation, comparison provenance and
  anomaly/review/alert behavior. Acceptance races disable/delete a watch between
  fan-out discovery and consumer claim and prove current-watch version checks
  prevent a stale tenant comparison or alert.
- WP-7.2 Catalog import chunks, product revisions, atomic active-version pointer,
  rollback evidence.
- WP-7.3 Source/CPO/catalog administration scopes and audit.
- WP-7.3A Tenant onboarding, membership, suspension, export, offboarding,
  deletion/erasure proof, usage attribution and placement operations. A narrow
  controller freezes all authoritative and derived tenant-data participants;
  a TenantDataHolding registry also captures shadow/quarantine/staging/rollback
  and legacy copies. Separate FN-EVT-06A/B/C AWS workers and LEG-03/ART-17 Node
  identities durably export, receipt-gated stage-erasure and clean only residual
  markers; LEG-01 separately governs protected/effect handoff. FN-EVT-09 or
  LEG-02 independent read-only verifiers provide central absence evidence
  without cross-family access.
- WP-7.4 Final disposition/compatibility adapters for BI/editorial/pipeline MCP,
  scraper proposals, aliases, and operator tools.
- WP-7.5 Projection rebuild, performance, retention, and cost review.

Gate G7 requires money/provenance/history and catalog activation/rollback
invariants, explicit remaining capability disposition, and no broad admin API.
Every untrusted-object context activated here independently reruns the full
FN-WRK-20..25, Q-26/28/29, RES-OBJ-002/001, SEC-28..30 and NET-13/14 capacity, isolation and
fail-closed gate.

### M8 — Per-context migration and cutover (2–4 weeks per context)

Before the first cohort, classify every current record/object/credential/event as
tenant-owned or explicit platform scope. Approved single-customer tenant data
gets one canonical legacy `TenantId`; unresolved scope is quarantined. Legacy CPO
`tenantId` becomes `CpoExecutionShardId`, never SaaS identity.

For each tenant/platform cohort and context, repeat this independent work package
set:

Before Tenant Management serves lifecycle operations in a mixed-runtime cohort,
each still-authoritative Node context must implement the versioned fence command
as an application adapter with a durable MongoDB inbox, local fence plus
transactional outbox acknowledgement. The required-context registry pins its
authority runtime and contract version. A bridge may transport or translate but
cannot assert success. Without this evidence, lifecycle remains served by the
current platform and the AWS controller is shadow-only.
Each Node context that retains an access-reducing transition or non-idempotent
provider/OAuth effect also implements the reviewed LEG-01/ART-17/19 Q-30/Q-31
source/continuation lanes as separately deployed workload identities/credentials
and atomically checkpoints the receipt with its local
transition or DATA-19-compatible intent before the effect. The release fixture
injects every receipt/checkpoint/call crash window and proves the producer is
denied provider/decrypt/protected transition while continuation is denied
original/Q-30/cross-action lanes. A failing context keeps that
operation disabled/non-serving until its authority cutover.

1. WP-8.x.1 Freeze source schema/contract and transformation version.
2. WP-8.x.2 Snapshot MongoDB and large objects with manifest/hashes.
3. WP-8.x.3 Transform/backfill isolated tenant-leading or platform-reference
   DynamoDB/S3 target and record rejects/scope coverage.
4. WP-8.x.4 Replay deltas through stable versioned contracts.
5. WP-8.x.5 Shadow/dual-read comparison without a second writer.
6. WP-8.x.6 Implement and rehearse rollback deltas: Go outbox/export → versioned
   Go-to-Node translator → Node durable inbox/application command, with ordering,
   idempotency, rejects, and reconciliation. A tenant cohort uses a qualified
   target-context authority epoch plus tenant/placement fences; a platform
   cohort uses its owning context's `PlatformAuthorityBinding` and platform
   authority fence. Only one writer can accept commands.
7. WP-8.x.7 Briefly freeze the current writer, drain, reconcile counts/hashes/
   references/outbox/tenant scope/fence, and sign the authority switch. For each
   PublisherConnection also freeze both Node identities; inventory visible/in-
   flight/DLQ Q-10/Q-30/Q-31, persist a stable-ID source disposition/outbox,
   copy at least once into a conditional target inbox/import, treat duplicates
   as semantic no-ops and delete/fence source only after target ack. Reconcile
   every effect lease/uncertain provider intent and sign zero-unresolved counts/
   hash/high-water plus the authority-epoch-qualified
   safety-sequence high-water/next value, idempotency IDs and DATA-19 checkpoint
   manifest before either Go identity enables.
8. WP-8.x.8 Observe; either roll forward or execute the controlled rollback.

Rollback activation first freezes/fences the Go writer and both effect identities, drains and exports the
last authoritative delta, applies it through the Node application/inbox, proves
counts/hashes/references, conditionally changes the authority epoch, and only
then re-enables Node commands. PublisherConnection rollback reverse-transfers
the signed sequence/idempotency/DATA-19/Q-10/30/31 manifest and rejects all old-
epoch delayed receipts; sequence is never reset. If either writer/identity cannot be proven fenced, rollback
stops rather than create split brain.
Pool-to-cell/silo placement reuses this sequence for one tenant, advances a
separate placement epoch, uses identical contracts/artifacts, and proves that no
foreign tenant moved. It is not a dual-write shortcut.

M3 may switch read traffic to a proven projection/EPDK facade, but a projection is
never an authority cutover. Suggested authority order begins with Acquisition
after G4, then Content/Dedup → CPO/Catalog → Newsletter → Publishing/X → Workflow
Operations, subject to each context's evidence. Publishing migrates last because
it contains approvals, dynamic credentials, and irreversible effects.

### M9 — Production hardening and legacy decommission (variable)

- WP-9.1 Production load, SLO/error budget, quota, cost, threat, and dependency
  review.
- WP-9.2 Canary rollout and rollback game day for every release unit.
- WP-9.3 Restore, outbox replay, projection rebuild, key/secret rotation, regional
  impairment, tenant-selective restore/erasure-ledger, noisy-neighbor,
  offboarding, pool-to-cell/silo, ORG-11 safety-tail/SEC-32 rotation, advanced-
  DynamoDB destination restore and SEC-33 identity-region/account drills.
- WP-9.4 Retain legacy read-only data and reverse-delta path for approved windows.
- WP-9.5 Remove aliases/consumers/data only after contract/replay/audit/rollback
  windows expire and final reconciliation is signed.
- WP-9.6 Update operating model, ownership, support, cost and runtime lifecycle.

## 4. Milestones, dependencies, and gates

| Gate | Entry dependency | Exit criteria |
| --- | --- | --- |
| G0 Architecture decision | M0 complete, including pre-G0 architecture-owner acceptance of WP-0.4 renderer ADR and reviewed WP-0.7 current views | Ratifies the complete architecture baseline: 100% capability disposition; named owners; approved workload/skew, scope/Pool/placement, ORG-11 safety, SEC-33 identity DR/backup copy, impact/Silo triggers, Region/accounts, RPO/RTO, first context and TCO; Lambda selected or rejected honestly |
| G1 Repository foundation | G0 | Static Arm `bootstrap` executes; architecture/contracts/OIDC/SAM/canary/rollback plus `TenantId`/`DataScope` fitness and Tenant A/B/Platform fixtures pass |
| G2 Reliability substrate | G1 | One scoped effect under duplicate/crash; tenant-bound auth, tenant-leading data/object/event/cache, fair queues/admission/usage, SEC-34 encrypted rule targets/DLQs, atomic source+DATA-21 with FN-EVT-10/11 lost-wake recovery and source-table/decrypt denial, exact physical Q-16/23 and SafetyLaneId Q-30/31 lanes, lifecycle start-before-fence plus final-negative barriers, FN-WRK-13A/B/15A/B/18A/B/26/27 and FN-OPS-03A/B split safety tail, preflight/continuation IAM negatives, recovery-safety alarms and tenant-selective restore pass |
| G3 Read pilot | G2 | Tenant A/B/Platform EPDK serializer/security parity plus approved latency/skew/cost/availability targets pass |
| G4 Acquisition shadow | G3 | Source policy, receipt parity, error classification, DLQ/replay/reconciliation pass |
| G5 Content/AI | G4 | Content/dedup parity, model quality/schema/DLP/budgets/HITL pass |
| G6 Publication | G5 | Approval hash, OAuth scope, SEC-34 EventBridge→durable Q-32→FN-EVT-12→Q-10 group/dedup route with both router crash windows, registered Publishing DATA-21 lane plus FN-EVT-10/11 lost-wake/source-table-deny proof, distinct X/OAuth SafetyLaneIds, separately permissioned FN-WRK-11A/11B and FN-WRK-28 receipt-before-provider flows, monotonic FIFO ordering/first-failure, zero duplicate and uncertainty reconciliation pass |
| G7 Full capability target | G6 | CPO/catalog and every remaining capability have accepted implementation/disposition |
| G8 Context cutover | Relevant context gate plus G2 | Tenant/platform scope, snapshot/delta/references and authority/placement epochs reconcile, exactly one writer, tenant-safe rollback rehearsed, domain/data/SRE/security owners sign |
| G9 Production/decommission | All approved G8s | SLO/noisy-neighbor soak, isolation/offboarding/selective restore, ORG-11 safety tail, same-Organization advanced-DynamoDB destination restore or explicit fallback, SEC-33 serving identity or data-only disablement, security/cost/quota/canary and legacy retention/deletion approval pass; if no Silo trigger fired, a synthetic/tabletop two-cell fence/rollback rehearsal substitutes for live SEC-23 provisioning |

## 5. New repository structure

```text
daily-ev-news-serverless-go/
├── go.mod
├── go.sum
├── Makefile
├── AGENTS.md
├── README.md
├── LICENSE
├── CONTRIBUTING.md
├── SECURITY.md
├── CODEOWNERS
├── .gitignore
├── .editorconfig
├── .tool-versions
├── tools.lock.json
├── dependabot.yml
├── cmd/
│   ├── query-api/
│   ├── source-api/
│   ├── content-api/
│   ├── publishing-api/
│   ├── newsletter-api/
│   ├── cpo-api/
│   ├── catalog-api/
│   ├── operations-api/
│   ├── tenant-api/
│   ├── session-api/
│   ├── tenant-admission-api/
│   ├── platform-source-api/
│   ├── platform-cpo-api/
│   ├── object-upload-api/
│   ├── object-read-api/
│   ├── object-upload-reconciler/
│   ├── object-scan-service-normalizer/
│   ├── object-scan-capability-broker/
│   ├── object-scan-sandbox/
│   ├── object-scan-supervisor/
│   ├── object-promoter/
│   ├── tenant-placement-router/
│   ├── pipeline-starter/
│   ├── source-scheduler/
│   ├── source-fetch-worker/
│   ├── content-worker/
│   ├── dedup-worker/
│   ├── llm-task-worker/
│   ├── draft-worker/
│   ├── newsletter-worker/
│   ├── cpo-platform-sync-worker/
│   ├── cpo-comparison-worker/
│   ├── platform-fanout-planner/
│   ├── platform-replica-handoff-dispatcher/
│   ├── platform-replica-handoff-reconciler/
│   ├── catalog-worker/
│   ├── publication-command-router/
│   ├── x-delivery-safety-intent-producer/
│   ├── x-delivery-safety-continuation/
│   ├── outbox-dispatcher/
│   ├── outbox-reconciler/
│   ├── safety-intent-outbox-dispatcher/
│   ├── safety-intent-outbox-reconciler/
│   ├── tenant-control-command-outbox-dispatcher/
│   ├── tenant-control-command-outbox-reconciler/
│   ├── tenant-semantic-outbox-dispatcher/
│   ├── tenant-semantic-outbox-reconciler/
│   ├── projection-worker/
│   ├── progress-notifier/
│   ├── replay-controller/
│   ├── tenant-lifecycle-safety-intent-producer/
│   ├── tenant-lifecycle-safety-continuation/
│   ├── tenant-placement-safety-intent-producer/
│   ├── tenant-placement-safety-continuation/
│   ├── tenant-placement-data-worker/
│   ├── tenant-usage-reconciler/
│   ├── tenant-fence-controller/
│   ├── tenant-offboarding-safety-intent-producer/
│   ├── tenant-offboarding-safety-continuation/
│   ├── tenant-data-export-worker/
│   ├── tenant-data-erasure-worker/
│   ├── tenant-data-cleanup-worker/
│   ├── tenant-erasure-verifier/
│   ├── safety-evidence-writer/
│   ├── tenant-control-safety-continuation/
│   ├── tenant-control-mutation-broker/
│   ├── tenant-control-command-fanout-planner/
│   ├── publishing-oauth-safety-continuation/
│   ├── pre-traffic-hook/
│   ├── post-traffic-hook/
│   ├── restore-safety-intent-producer/
│   └── restore-safety-continuation/
├── internal/
│   ├── acquisition/{domain,application,adapters}/
│   ├── content/{domain,application,adapters}/
│   ├── dedup/{domain,application,adapters}/
│   ├── publishing/{domain,application,adapters}/
│   ├── newsletter/{domain,application,adapters}/
│   ├── cpointelligence/{domain,application,adapters}/
│   ├── catalog/{domain,application,adapters}/
│   ├── workflowops/{domain,application,adapters}/
│   ├── tenantmanagement/{domain,application,adapters}/
│   ├── recoverysafety/{domain,application,adapters}/
│   ├── readmodel/{application,adapters}/
│   ├── sharedkernel/
│   └── platform/{auth,config,eventing,telemetry,httpclient,awsclient}/
├── contracts/{openapi,commands,events,results}/
├── requirements/
├── infra/{template.yaml,stacks,policies,environments}/
├── migrations/
├── test/{fixtures,contract,integration,e2e,fault,migration,tenantisolation,skew}/
├── tools/{archcheck,tracecheck,releasecheck}/
├── docs/{architecture,adr,runbooks,threat-model}/
│   ├── adr/template.md
│   ├── BRANCH_AND_RULESET_POLICY.md
│   └── VERSION_AND_RELEASE_POLICY.md
└── .github/workflows/
```

This is the target topology. After Gate G0, application scaffolding adds only
shared foundations and the approved pilot paths; later `cmd`/context directories
are added by their work packages instead of creating empty or broadly
permissioned deployables. Generic business-context FN-EVT-01/02 semantic-outbox
binaries are reusable, but SAM deploys one instance per active context with
context-scoped environment and IAM and never maps DATA-11/16/18. Tenant
Management `tenant-semantic-outbox-dispatcher/reconciler-<fact>` binaries are
also reusable code, but SAM deploys one immutable FN-EVT-15/16 function/role per
physical DATA-23 fact lane with one fixed source/detail-type/custom bus and no
protected or sibling stream. Safety-intent dispatcher/reconciler binaries are also
reusable code, but every DATA-21 source/action deployment has an immutable
table/stream or schedule, one SafetyLaneId/Q-30 ARN and a distinct role with no source-table/
stream/decrypt permission.

WP-1.1 also records branch/ruleset protection, semantic contract/release policy,
security reporting, contribution rules, tool versions/checksums, dependency
update ownership, code ownership, license, and ADR template before the first
merge.

## 6. Roles and RACI

| Decision/deliverable | Accountable | Responsible | Consulted | Informed |
| --- | --- | --- | --- | --- |
| Product scope/capability disposition | Product owner | Domain leads | Engineering, editorial/CPO | Stakeholders |
| Context/invariants/contracts | Domain architecture owner | Go/domain engineers | Data, QA, product | Platform/SRE |
| AWS accounts/IAM/KMS/network | Platform owner | SRE/platform engineer | Security, app engineers | Product |
| Threat/data/identity approval | Security owner | Security + platform | Domain/data/legal as applicable | Engineering |
| Tenant isolation/lifecycle/placement | Product/platform owner | Tenant-platform engineers | Security, domain, data, SRE, legal/support | All context owners |
| AI task/quality/budget/HITL | Editorial/content owner | AI/application engineer | Security, finance | Product |
| Migration/reconciliation | Data owner | Data/application engineers | Domain, SRE, QA | Product/support |
| Release/promotion/rollback | SRE owner | Platform/release engineer | Security, domain owner | Support/product |
| Context authority switch | Product/domain owner | Migration lead | Data, SRE, security, QA | All operators |
| Decommission | Product and data owners | Platform/data engineers | Security/legal/SRE | Stakeholders |

Actual named people and delegates are filled in before G0. A role name without an
on-call/approval identity is not sufficient for production.

## 7. RAID register

| ID | Type | Risk/assumption/dependency | Mitigation/decision trigger |
| --- | --- | --- | --- |
| R-01 | Risk | Big-bang rewrite or dual authority causes divergence | Context strangler, shadow reads, brief freeze, signed one-writer switch |
| R-02 | Risk | DynamoDB keys/transactions do not fit real access/volume | Phase 0 query/volume fixtures, item budgets, load/skew tests, reject candidate if unsuitable |
| R-03 | Risk | EPDK production remains blocked | Fixtures and read-only pilot; formal access/fixed egress decision; no bypass |
| R-04 | Risk | X timeout duplicates an irreversible post | Reservation ledger, no SDK create retry, `uncertain` reconciliation |
| R-05 | Risk | AI fan-out/quality/cost becomes unbounded | Named tasks, maximum two calls, budgets/circuit, eval fixtures, HITL |
| R-06 | Risk | HTTP/REST/WAF cost/features change TCO | Selected REST/WAF baseline; HTTP only by ADR and full retest |
| R-07 | Risk | NAT/log/security fixed cost dominates low traffic | Conditional egress/VPC, retention, cost scenarios and budgets |
| R-08 | Risk | Rollback binary cannot read new data/events | Expand/migrate/contract, compatibility tests, delayed destructive cleanup |
| R-09 | Risk | Stream retention loses dispatch wake-up | Durable outbox index, scheduled reconciler, export/replay evidence |
| R-10 | Risk | Passkey account migration locks users out | RP/origin/account-linking fixtures, staged enrollment/recovery, support runbook |
| R-11 | Risk | Stateful MCP requirements are silently lost | Explicit retain/companion/defer disposition and contract tests |
| R-12 | Dependency | AWS accounts/OIDC/security owners unavailable | G0/G1 cannot pass; continue local fixtures/design only |
| R-13 | Dependency | Region/model/provider access and quotas | Select before AI/load gates; no hard-coded assumption |
| R-14 | Risk | `provided.al2023` reaches lifecycle end | Scheduled lifecycle check and migration plan before 2029 block dates |
| R-15 | Risk | Skills/ownership insufficient for two platforms during migration | Limit contexts in flight; fund on-call/training; stop cutover on capacity breach |
| R-16 | Risk | Scope omission causes cross-tenant disclosure or mutation | Trusted context, scope-first ports/keys/contracts, platform separation, paired-tenant property/IAM/canary gates |
| R-17 | Risk | One tenant monopolizes shared capacity/provider budget | Hard admission/usage reservations, fair queues/work classes, skew SLOs, circuits and measured cell/Silo promotion |
| R-18 | Risk | Pooled backup/offboarding resurrects or retains tenant data | Context fences, erasure ledger, quarantine restore, exact inventory, deletion manifest and contractual Silo trigger |
| R-19 | Risk | Legacy CPO `tenantId` is mis-migrated as SaaS identity | Map only to `CpoExecutionShardId`; quarantine ambiguous ownership; target terminology lint |

The project maintains decisions, assumptions, dependencies, issues, and risks as
versioned records. A risk without owner, review date, trigger, and response cannot
be accepted into a production gate.

## 8. Definition of done for every work package

- Domain boundary, invariant, command/query, failure modes, and authority are
  named.
- Tenant/platform scope, lifecycle/fence, isolation/fairness/placement impact and
  cross-tenant failure modes are named; Tenant A/B/Platform fixtures are present.
- Implementation has unit/contract/adapter/fault tests and approved fixtures.
- Architecture fitness, security, dependency, and secret checks pass.
- API/event/persistence/UI/provider contracts and compatibility are updated.
- SAM/IAM/KMS/network/timeout/memory/concurrency/log/alarm/runbook impact is
  reflected in the BOM and IaC.
- Requirements and traceability link code, ADR, diagrams, tests, gate, and
  evidence.
- Cost/capacity and data classification/retention are updated.
- Tenant admission/usage, high-cardinality telemetry policy, offboarding/
  selective restore and pool-to-cell/silo trigger impact are updated.
- Rollback/reconciliation behavior is implemented and exercised.
- For any current diagram delivered by the work package, documentation source
  and render are synchronized. The frozen pre-Pool baseline proves only paired
  source/render provenance and does not satisfy a post-Pool/safety diagram DoD;
  that current-view deliverable remains gated by the renderer-container ADR.
- No production credential, data, or external publication is required in CI.

## 9. Project reporting

Track gate evidence rather than percentage-complete estimates:

- Requirements covered/verified/blocked by priority.
- Work packages accepted by gate, not merely merged.
- Open ADR/security/data decisions.
- Contract compatibility and migration reconciliation status.
- SLO/load/fault/restore/canary evidence.
- Cost forecast versus measured cost per outcome.
- Queue/outbox/DLQ and shadow parity during migration.
- Tenant-isolation violations/canaries, quiet-tenant impact, top-tenant skew,
  quota/reservation drift, lifecycle fences, deletion/restore and placement
  epoch status.
- Risks triggered, residual risk, and accountable acceptance.

The implementation plan is rebaselined after G0 and after every tenant/context
cohort cutover.
No schedule pressure changes an authority, security, recovery, or irreversible
publication gate without an explicit risk acceptance.
