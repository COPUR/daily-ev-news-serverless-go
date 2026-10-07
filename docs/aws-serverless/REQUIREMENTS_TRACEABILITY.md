# AWS Serverless Requirements Traceability

Status: Architecture/package traceability; implementation evidence is pending

Last reviewed: 2026-10-07

This register prevents an attractive diagram from being mistaken for a complete
solution. `Designed` means the requirement has an architecture, BOM, work
package, and acceptance method. It does not mean the new repository or AWS
resource exists. `Decision pending` means implementation must stop at the named
gate until the remaining product/operational value is approved.
This Markdown register is the manual pre-G0 baseline. Accountable roles are in
the project RACI, but named people are intentionally not invented; missing named
owners block G0. After G0, WP-1.3 converts the accepted baseline into versioned
YAML and generates this view plus the executable trace check.
The compact sections below do not yet repeat every priority/BOM/WP/owner field;
normalizing all active rows and assigning named owners is the outstanding
WP-0.3 deliverable, not evidence that G0 has passed.

## 1. User objective and runtime requirements

| ID | Requirement | Priority | Design evidence | BOM/WP | Verification/gate | Status |
| --- | --- | --- | --- | --- | --- | --- |
| USR-ARC-001 | Provide a fully AWS-compatible serverless solution architecture | P0 | [Solution architecture](SOLUTION_ARCHITECTURE.md), Pool/Domain/Security narratives; frozen DIA views are historical only | Cloud BOM, WP-0.4 | Architecture review G0 | Designed |
| USR-BOM-001 | Present all cloud, function, data, event, identity, software, CI, telemetry, operations, and cost BOMs | P0 | [BOM sections 0–17](BILL_OF_MATERIALS.md) | ORG/EDGE/FN/DATA/S3/BAK/EVT/Q/AI/SEC/NET/OBS/SW/TOOL/ART/RB rows plus the cost BOM section/worksheet; WP-0.2, WP-1.1–1.6, WP-2.1–2.8 | BOM completeness/owner/quantity check G0/G1 | Designed |
| USR-DOC-001 | Provide the complete documentation package and current post-Pool/safety diagrams | P0 | Narrative package is complete; [diagram catalogue](diagrams/README.md) freezes historical pairs and separately labels source-only use-case proposals until WP-0.4 acceptance | ART-14/21, pre-G0 architecture-owner renderer-container ADR, WP-0.7 | Proposal syntax/catalogue/no-SVG gate now; accepted pinned renderer → reviewed current source/render becomes G0 input; link/render/freeze/trace gate remains automated G1 | Designed — DIA-011..038 are non-evidentiary source proposals; current renders await pre-G0 WP-0.4 renderer ADR |
| USR-DOC-001 | Provide the complete documentation package and current post-Pool/safety diagrams | P0 | Narrative package is complete; [diagram catalogue](diagrams/README.md) truthfully freezes only historical paired provenance until WP-0.4 acceptance | ART-14, pre-G0 architecture-owner renderer-container ADR, WP-0.7 | Accepted pinned renderer → current source/render/review becomes G0 input; link/render/freeze/trace gate remains automated G1 | Designed — current views await pre-G0 WP-0.4 renderer ADR, not G0-first authorization |
| USR-DDD-001 | Refine DDD and hexagonal boundaries for serverless | P0 | [Domain architecture](DOMAIN_AND_INTEGRATION_ARCHITECTURE.md), [pool architecture](POOL_MULTI_TENANT_ARCHITECTURE.md) | WP-0.4, WP-1.2 | Go import fitness and IAM negative tests G1/G2 | Designed |
| USR-CICD-001 | Define CI/CD for safe AWS delivery | P0 | [CI/CD architecture](CI_CD_ARCHITECTURE.md); frozen DIA-007 is historical only | TOOL/ART BOM, WP-2.8 | Exact-SHA gates, immutable promotion, canary rollback G2 | Designed |
| USR-PLAN-001 | Create an implementation project plan for a new repository | P0 | [Project plan](IMPLEMENTATION_PROJECT_PLAN.md) | M0..M9 | Gate-by-gate project evidence | Designed |
| USR-RUN-001 | Use Go on Amazon Linux 2023 Lambda and Arm64 | P0 | Solution runtime section | FN/SW BOM, WP-1.1/1.5 | ELF AArch64 + live `provided.al2023` smoke G1 | Designed |
| USR-RUN-002 | Initialize clients, transports, and immutable config once and reuse safely | P1 | Solution runtime section | Every function BOM row | Warm/cold lifecycle and stale-connection tests G1/G3 | Designed |
| USR-FN-001 | One cohesive job per function without one function per line/route | P0 | Solution function decomposition; Domain physical map | FN BOM, WP-1.2 | Deployable/role/context architecture fitness G1 | Designed |
| USR-ARM-001 | Prefer Arm for price/performance but verify it | P1 | Solution runtime; Project WP-0.5/WP-3.4 | FN/SW/cost BOM | Arm vs x86 production-shaped benchmark G0/G3 | Designed |
| USR-MEM-001 | Right-size memory because memory changes CPU and cost | P1 | Runtime sizing and capacity controls | FN BOM, TOOL-13 | Lambda Power Tuning + cost per success G3/G9 | Designed |
| USR-PACK-001 | Keep binaries small/static with `CGO_ENABLED=0` | P0 | Runtime/build sections | SW/ART BOM, WP-1.1 | static AArch64 ELF, ZIP root/name/size gate G1 | Designed |
| USR-TIME-001 | Set timeouts deliberately and alarm on errors/throttles | P0 | Security/reliability alarms; function BOM | FN/OBS BOM, WP-2.6 | IaC assertion and injected timeout/throttle G2 | Designed |
| USR-OBS-001 | JSON logs, log levels, and retention from day one; hostile parser sandbox deliberately has no application log channel and is observed through service metrics/supervisor telemetry | P0 | Security/reliability logging and object-validation sections | OBS-01..12, SEC-28, WP-1.5/2.6 | schema/privacy/retention plus FN-WRK-21 Logs-deny/telemetry checks G1/G2 | Designed |
| USR-DEP-001 | Publish versions and route through aliases for safe rollout | P0 | CI/CD architecture | FN/ART BOM, WP-2.8 | canary, alarm rollback, receipt G1/G2/G9 | Designed |

## 2. Pricing, limits, capacity, and cost requirements

| ID | Requirement | Design evidence | Verification/gate | Status |
| --- | --- | --- | --- | --- |
| COST-001 | Preserve current regional/date pricing inputs, not hard-coded claims | BOM cost worksheet | AWS Pricing Calculator/Price List snapshot at G0/G9 | Designed |
| COST-002 | Correct the 100k × 128 MB × 10 ms calculation | BOM cost example and Go decision plan | Formula test/review G0 | Designed |
| COST-003 | Include API, WAF, logs, data, messaging, workflow, identity, secrets, backup, network, model, CI and support—not Lambda only | BOM cost component table | Low/base/peak dev/stage/prod worksheet G0/G9 | Designed |
| COST-004 | Treat free allocation as eligibility-dependent, not the business baseline | BOM qualification | Cost review G0/G9 | Designed |
| COST-005 | Track cost per business outcome and bound AI amplification | BOM tags/cost; Security AI section | Budget/circuit/load evidence G5/G9 | Designed |
| QUOTA-001 | Design within Lambda timeout, memory, ZIP/image, `/tmp`, payload, concurrency, and scaling limits | Solution/BOM/runtime references | IaC/package/load/quota checks G1/G9 | Designed |
| QUOTA-002 | Design within DynamoDB item/transaction/stream, SQS/EventBridge payload/retention, and Step Functions limits | Data/event/reliability sections | Contract size, batch, stream recovery and load tests G2 | Designed |
| QUOTA-003 | Keep internal budgets below service maxima and approve quota increases before launch | Security capacity section | Dated quota worksheet and alarms G9 | Designed |

## 3. Domain, data, and event requirements

| ID | Requirement | Design evidence | BOM/WP | Verification/gate | Status |
| --- | --- | --- | --- | --- | --- |
| DDD-001 | Contexts own aggregates, invariants, persistence, commands, and facts | Domain context/aggregate catalog; frozen DIA-005 is historical only | DATA/FN BOM, WP-1.2 | Import/IAM/contract ownership tests G1/G2 | Designed |
| DDD-002 | Platform delivery, AI, read models, and observability have no business authority | Domain principles/physical map | EVT/AI/OBS BOM | Mutation-permission negative tests G2 | Designed |
| DDD-003 | Domain, HTTP, event, persistence, UI, and provider types are distinct | Domain package rules | SW/ART BOM | Compile-time and golden mapping tests G1 | Designed |
| DDD-004 | Workflow Operations is a process manager, not a super-domain | Domain map and PipelineRun catalog | FN/DATA BOM, WP-2.4 | Cross-context repository denial G2 | Designed |
| DATA-001 | One local invariant transaction contains aggregate effect and semantic outbox; an HTTP-origin protected action atomically commits source pending state plus a metadata-only DATA-21 safety-intent outbox | Domain transaction rules; Pool safety protocol; frozen DIA-004 is historical | DATA/FN-EVT BOM including DATA-21/FN-EVT-10/11, WP-2.1/2.2 | forced rollback plus source+DATA-21 transaction/stream/send crash tests G2 | Designed |
| DATA-002 | Every mutating consumer has a durable inbox claim with its effect | Domain event rules | DATA/FN/queue BOM, WP-2.2 | duplicate/crash-after-effect G2 | Designed |
| DATA-003 | Large/immutable bodies use exact versioned S3 references/hashes; client writes use reservation-bound `UploadPart`; reads use an authenticated capped Range; untrusted versions remain quarantined until the split GuardDuty normalizer/broker/tenant-isolated sandbox/supervisor/promoter policy resolves | Solution/Pool object sections; Domain CMD/RES object contracts | FN-API-13/14, FN-WRK-20..25, S3-01/06/07/08/09, EVT-10, Q-26/28/29, SEC-26/28/29/30/31, NET-13/14, CMD-OBJ-001/002, RES-OBJ-001/002, ART-02/04/15/18; WP-2.1/2.3 | Range/auth/cap, orphan/adoption/hash/part replay/signature-age, archive/magic/malware/profile bounds, service-event plan/eTag ACL, Q-26 queue-ARN/schema/cross-lane producer denial, early-index/missing/late/disagreeing verdict, sandbox no-AWS/network/log/DNS-exfil and no cross-tenant warm reuse, exact S3 DNS success, broker capability non-leak, attestation rotation/revocation/old-attempt and copy-before-pin tests G2 | Designed |
| DATA-004 | GSIs are query-owned and tested for skew/hot keys | Domain access patterns | DATA BOM, WP-0.2/2.1 | production-shaped key/load plan G2/G9 | Designed |
| EVT-001 | Delivery is at least once; no end-to-end exactly-once claim | Solution/domain/security | EVT/Q BOM, WP-2.2/2.3 | duplicate/reorder/ack failure tests G2 | Designed |
| EVT-002 | Commands target one owner; facts are past tense and may fan out | Domain command/event catalog | EVT/Q BOM | schema/route ownership check G1/G2 | Designed |
| EVT-003 | Separate `schemaVersion` and `aggregateVersion`; translate legacy `version` explicitly | Domain envelope/evolution | ART-02/03, WP-1.3 | per-producer legacy fixtures G1/G4 | Designed |
| EVT-004 | Streams wake dispatch; semantic, DATA-21 safety, DATA-22 command and physical Tenant Management DATA-23 fact outboxes recover beyond retention | Solution/security outbox | FN-EVT-01/02/10/11/13..16, FN-WRK-30, DATA-21/22/23, WP-2.2/2.7 | Lost wakes, no-Scan recovery, stable fan-out/command/event IDs, protected-stream and publish-exfil denial G2 | Designed |

## 4. Pool multi-tenant requirements

| ID | Requirement | Design evidence | BOM/WP | Verification/gate | Status |
| --- | --- | --- | --- | --- | --- |
| TEN-001 | Pool is the default proposed model: one shared cell/environment initially; platform scope is explicit and physical per-tenant stacks are not default | [Pool architecture sections 1–4](POOL_MULTI_TENANT_ARCHITECTURE.md), Solution topology | EDGE/FN/DATA/S3/EVT/Q BOM; WP-0.2/0.4 | Workload/skew/classification/Pool ADR G0 | Designed |
| TEN-002 | One tenant-bound human/M2M business token/session selects one verified membership and carries logical RecoveryAuthEpoch only in exact claim `recovery_auth_epoch`; immutable `TenantContext` comes only from verified identity/trusted event. The separate short-lived bootstrap token carries ActorContext, exact client/class and logical environment IdentityRecoveryGeneration only in exact claim `identity_recovery_generation`, with no tenant claims, and can access only exact-subject membership selection | Pool identity; Domain shared-kernel/context | EDGE-08/09/12, FN-API-10/11, SEC-21/33, DATA-11/15/18, ART-01/20; WP-2.5/2.5A | Bootstrap candidate-only/cross-class/casing-alias claim denial, authoritative selection, nonce/replay/admission-outage, stale IdentityRecoveryGeneration, forged/stale/suspended/path-body-header/wrong-cell/tenant-RecoveryAuthEpoch tests G1/G2 | Designed |
| TEN-003 | Every tenant authority/port/key/index/object/reference/projection path is tenant-qualified; worker indexes separately permissioned; platform stores separated; tenant APIs cannot scan | Pool persistence; Domain access | DATA-01..23, FN-EVT-07/08/10/11/13..16, FN-WRK-20..25/30; WP-1.2/2.1..2.3 | Key/GSI/no-Scan, DATA-21/22/23 holding/recovery, protected/sibling stream isolation and Tenant A/B/Platform G1/G2 | Designed |
| TEN-004 | Commands/facts/results and idempotency/inbox/outbox/ordering/replay have discriminated scope, authority, stable typed IDs/epochs; only closed bootstrap mixes scopes | Pool eventing; Domain envelopes | ART-02/03/15/18/19, DATA-12/21/22/23, FN-EVT-01..16, FN-WRK-13A/B/15A/B/18A/B/19..30, Q-15..32, CMD/EVT/RES; WP-1.3/2.2/2.3/2.5A | duplicate/misroute/stale/replay, broker-only bootstrap, DATA-12+local EVT-TEN-007 atomic outbox and protected-access denial, DATA-22 fixed stream/queue, DATA-23 fixed control fact/bus, fan-out coverage, protected-stream denial and SafetyLaneId/receipt/fence tests G2 | Designed |
| TEN-005 | Per-tenant hard admission/usage plus cell ceilings, SQS fair queues/work classes and bounded concurrency protect conforming tenants | Pool noisy-neighbor controls; Security SLO-TEN-01 | DATA-12, FN-API-11, FN-WRK-14, Q-17, OBS-05/06/12; WP-0.2/2.3/2.6 | Dominant/slow-tenant skew meets quiet-tenant objective G0/G2/G9 | Designed |
| TEN-006 | Model tasks, tenant caches/retrieval/evidence/budgets and tenant-owned OAuth/provider connection envelopes are tenant-local unless an explicit immutable Platform input is approved; shared service credentials never share tenant state | Pool objects/cache/models; Security AI/secrets | AI-01..09, SEC-10/13/21; WP-5.4/5.5/6.3 | cross-tenant cache/prompt/retrieval/connection and budget tests G5/G6 | Designed |
| TEN-007 | Provision, reduce, suspend, place, export, offboard, delete and restore use fences, holdings, broker-only protected writes, split workers and receipts; recovery cannot regress/repeat/resurrect | Pool lifecycle; Security recovery | ORG-11, DATA-11/16/18..23, FN-WRK-13A/B/15A/B/18A/B/26..30, FN-EVT-05/06A/B/C/09/10/11/13..16, LEG-01..03, CMD-TEN-001/002/004/008/017/019..022, EVT-TEN-008/011; WP-2.5A/2.7/7.3A/8.x/9.3 | Real protected/alias/stream/lane denial; concurrent/out-of-order/duplicate holding registration and last-checklist activation crash tests; DATA-22 fan-out and DATA-23 recovery; effect-side receipt checks; lifecycle/crash tests G2/G7/G8/G9 | Designed |
| TEN-008 | Tenant usage/cost evidence is scoped and idempotent; tenant IDs remain searchable log/trace attributes, not unbounded metric dimensions or billing authority | Pool observability/cost; Security telemetry | DATA-12, OBS-03/04/11/12; WP-2.6 | reservation settle/reconcile, privacy/cardinality and CUR allocation review G2/G9 | Designed |
| TEN-009 | Every boundary and migration includes Tenant A, Tenant B and Platform adversarial fixtures; any cross-tenant disclosure/mutation blocks release | Pool verification; CI tenant-isolation gate and source-only use-case views | ART-15/21, TOOL/SW analyzers; WP-1.2/1.3/2.8 | Static/property/contract/IAM/cloud/canary gates G1–G9; diagrams remain review aids rather than proof | Designed |
| TEN-009 | Every boundary and migration includes Tenant A, Tenant B and Platform adversarial fixtures; any cross-tenant disclosure/mutation blocks release | Pool verification; CI tenant-isolation gate | ART-15, TOOL/SW analyzers; WP-1.2/1.3/2.8 | Static/property/contract/IAM/cloud/canary gates G1–G9 | Designed |
| TEN-010 | Another cell/Silo is Conditional and moves contracts with placement/authority epochs, pending copy/fence/final activation and signed external-effect handoff/rollback | Pool placement; migration project | EDGE-13, FN-WRK-15A/B/19, DATA-04/11/17..19/22, Q-10/15/18/21/24/30/31, ART-16/17/19, RB-18/19; WP-0.4/8.x/9.3 | Two-cell drill plus per-connection Node↔Go sequence/idempotency/DATA-19/Q-10/30/31 manifest, old-epoch delayed receipt denial and crash-every-handoff boundary G8/G9 | Designed |

## 5. Security, identity, external integration, and AI requirements

| ID | Requirement | Design evidence | BOM/WP | Verification/gate | Status |
| --- | --- | --- | --- | --- | --- |
| SEC-001 | Separate environments/accounts including ORG-11, least privilege, KMS, secrets, audit and protected identity state | Solution/security architecture; frozen DIA views are historical | ORG-01/03/06/11, SEC BOM, EDGE-08, WP-1.4/2.5/2.7 | Source↔recovery role cross-deny, same-Organization/Backup trust, IAM/KMS/CloudTrail and Cognito retain/drift negatives G1/G2 | Designed |
| SEC-002 | Use Regional REST API plus API/edge WAF and a separate user-pool WAF for hardened public ingress | Solution/security WAF decision | EDGE-05/05A/06/08, SEC-20, WP-0.4/2.5 | API and Cognito WAF association/log/auth/size/rate/false-positive tests G2 | Designed |
| SEC-003 | Cognito passkeys/JWT authenticate; application grants authorize; pooled identity capacity and SEC-33 Region/account DR are proven before serving recovery | Solution/security identity/capacity/DR | EDGE-08/09/12, SEC-33, ART-20, OBS-06, RB-09/22, WP-0.4/2.5/2.6/2.7 | RP/origin/scope, auth quotas, secondary trigger/WAF/log/email-SMS/tag parity; tenant human/M2M claims plus RecoveryAuthEpoch versus bootstrap ActorContext/client/class/IdentityRecoveryGeneration separation; subject link/passkey/MFA/stale-token; otherwise routes disabled G0/G2/G9 | Designed |
| SEC-EVT-001 | Application EventBridge producers are role/bus/source/type bound; the default bus is native-service-only; every EventBridge SQS target/DLQ uses an exact-rule customer-managed key/policy; heterogeneous direct SQS producers cannot authenticate message type through self-asserted body fields | Solution workflow; Pool event envelope; Security IAM | EVT-01/02/03/10, Q-16/26/29/32, FN-EVT-01/12, SEC-31/34, WP-2.2/2.3 | Exact custom-bus plus `ForAllValues:StringEquals`; mixed/default/omitted/cross-account deny; AWS-owned/default/omitted target-key denial and real encrypted target/forced-DLQ delivery; AWS-reserved source/exact rule-account; wrong Q-16/Q-26 producer lane and queue-ARN/schema tests G2 | Designed |
| SEC-OBJ-001 | Hostile object bytes never share raw-service normalization, parsing, capability minting, result signing or promotion authority; independent malware verdict, per-tenant parser environment and exact current attempt are mandatory | Security untrusted-object section; Pool objects | FN-WRK-20..25, S3-09, EVT-10, Q-26/28/29, RES-OBJ-002, SEC-15/28..31, NET-13/14, ART-18, RB-20; WP-2.1/2.3 | Role-policy simulation, no Logs/network/egress/AWS runtime, DNS Firewall exact allow/block with no query-name logging, S3 access/data-event/raw-flow sentinel denial, `PER_TENANT`/tenant-ID and no cross-tenant warm-reuse, URL/raw-response non-transit and closed DTO sentinel reconstruction, AWS plan/eTag event ACL, Q-26 cross-lane producer denial, early-index/missing/late/old-attempt, profile/capacity, signature/key and exact-copy tests G2/G5–G7 | Designed |
| SEC-004 | GitHub OIDC has exact trust claims and no long-lived AWS keys | CI/CD OIDC design | SEC/TOOL BOM, WP-1.4 | trusted/untrusted subject tests G1 | Designed |
| SEC-EPDK-001 | EPDK is read-only and cannot use APK identity, dummy certificates, WAF bypass, unsafe redirects, or private IPs | Solution EPDK flow; security connectors | NET BOM, WP-3.1 | SSRF/DNS/TLS/method/403 fixtures G3 | Designed |
| SEC-PUB-001 | External publication/OAuth is hash-approved, durably handed off and receipted before provider interaction, idempotent, ordered per connection and reconciles ambiguity/restore gaps | Domain publication/effect recovery; solution flow | DATA-04/19/20/21, FN-API-04, FN-WRK-11A/11B/26/28, FN-EVT-10/11/12, Q-10/30/31/32, SEC-10/32/34, CMD-TEN-021, RES-TEN-002, ART-19, NET-09, WP-6.2–6.5 | API `202`; encrypted EventBridge→Q-32 target/DLQ, FN-EVT-12 crash before/after Q-10 and stable canonical group/explicit dedup; distinct X/OAuth SafetyLaneIds; source+DATA-21/stream/send/receipt/checkpoint/call crash; identical group/sequence, cross-lane/FIFO first-failure, IAM, ECDSA re-sign, duplicate/timeout/late-success, Node and DATA-19/provider reconciliation G6 | Designed |
| AI-001 | Model calls use a provider-neutral task gateway | Solution/domain AI sections | AI/SW BOM, WP-5.4 | provider contract/architecture tests G5 | Designed |
| AI-002 | Local LM Studio/Qwen is development-only; AWS uses approved provider adapters | Capability disposition | AI BOM, WP-5.5 | deployed-config denial and local adapter tests G5 | Designed |
| AI-003 | `max_tokens=900` is a model budget distinct from deterministic X length | Solution/BOM/domain | AI/SW-09, WP-5.4/6.2 | token policy and Unicode/X fixtures G5/G6 | Designed |
| AI-004 | Input isolation, DLP, prompt-attack checks, schema/domain validation and provenance protect model paths | Security AI section | AI BOM, WP-5.5 | hostile corpus and data-leak tests G5 | Designed |
| AI-005 | Models have no approval, publishing, secret, AWS, shell, browser, migration, or deployment authority | Domain/security principles | AI/SEC BOM | IAM/tool/mutation negative tests G2/G5 | Designed |
| AI-006 | Maximum calls/tokens/time/spend and one bounded fallback prevent amplification | Security AI map | AI/OBS/cost BOM | fault/load/budget circuit tests G5/G9 | Designed |
| AI-007 | A model-rendered article reading is a proposal bound to the exact revision, script hash and settings hash; only a named person accepts or rejects it, a service principal is refused, the bytes are inert and tenant-confidential, and script text and audio never enter logs | [ADR-0034](../adr/ADR-0034-article-audio-readings.md); Content domain | AI-01, AI-05, AI-07; WP-5.1, WP-5.4 | Use-case refusal tests, `TestTenantIsolation*` on readings and audio, adapter bound tests G1; provider tests G5 | Implemented in the harness (Proposed) |

## 6. User experience, operations, delivery, and migration requirements

| ID | Requirement | Design evidence | BOM/WP | Verification/gate | Status |
| --- | --- | --- | --- | --- | --- |
| UX-001 | Long work returns accepted/status and provides recoverable progress | Solution pipeline/progress flow | EDGE/FN/EVT/DATA BOM, WP-2.4 | disconnect/reconnect/poll/failure tests G2 | Designed |
| UX-002 | Logs/progress never expose raw content, prompts, secrets, tokens, or stack payloads | Security logging policy | OBS BOM, WP-2.6 | privacy/redaction fixtures G2 | Designed |
| UX-003 | A reader page says a rendering is model-generated and unreviewed until a named person accepts it, shows the revision it was made from and marks it stale when the article moves, offers only the verbs the reading's state allows, and never attaches a reading on publication | [ADR-0034](../adr/ADR-0034-article-audio-readings.md); operator surface for Content; `test/localconsole` | WP-1.6 | Console page tests against the reading's transition table G1 | Implemented in the harness (Proposed) |
| OPS-001 | Every SLO/alarm, including safety/command/fact recovery, has owner/policy/runbook | Security SLO | DATA-21/22/23, FN-WRK-30, FN-EVT-10/11/13..16, RB-21/22 | Age/iterator/coverage/DLQ/lost-wake and safety/identity game day G2/G9 | Designed |
| OPS-002 | Backup/restore/replay and safety/security/command/fact/effect/identity reconciliation are tested | Security DR | DATA-04/11/16/18..23, BAK-04/05/07, FN-EVT-10/11/13..16, FN-WRK-30, FN-OPS-03A/B | Each DATA-21/22/23 origin/skew, copy/restore, fan-out/fact dispatch crash, broker/identity gates G2/G9 | Designed |
| CICD-001 | Exact release SHA reruns/verifies all gates and produces immutable signed bundle | CI/CD PR/release design | TOOL/ART BOM, WP-2.8 | manifest/signature/exact-SHA evidence G2 | Designed |
| CICD-002 | Same hashes promote dev→stage→prod through protected OIDC roles | CI/CD promotion design | SEC/ART BOM, WP-2.8 | cross-environment manifest comparison G2/G9 | Designed |
| CICD-003 | Versions/aliases/canaries/hooks/alarms roll application traffic back | CI/CD production/rollback design, DIA-007 | FN/OBS/RB BOM | forced canary failure G1/G2/G9 | Designed |
| CICD-004 | IaC failure has explicit change-set/rollback/continue-forward and data policy | CI/CD infrastructure failure policy | ART/RB BOM, WP-2.8 | injected stack failure and drift check G2 | Designed |
| MIG-001 | Shadow first, no second writer, context-specific signed authority switch | Package authority table; project M8 | migration artifact BOM, WP-8.x | snapshot/delta/count/hash/reference gate G8 | Designed |
| MIG-002 | Rollback has compatible old binary/data/events and reverse delta during window | Domain evolution; CI/CD; project M8 | ART/RB BOM | switch-back rehearsal G8 | Designed |
| MIG-003 | Every current capability and route has an explicit disposition | Domain capability table; project WP-0.1 | WP-0.1 | 100% generated report G0/G7 | Designed |
| MCP-001 | Read-only/STDIO MCP may be retained; stateful sampling/progress needs companion decision | Solution scope and capability disposition | Conditional companion BOM, WP-7.4 | approved retain/companion/defer contracts G7 | Decision pending |
| DR-001 | Initial business authority is single-Region; R0B uses cross-Region ORG-11 evidence/copies but serving switch stays fenced, operator-controlled and identity-gated | Solution/security DR | ORG-11, BAK-04/05/07, SEC-32/33, ART-19/20, RB-21/22, WP-0.4/2.7/9.3 | source-account/Region loss, safety tail, destination restore, split-brain and identity parity; data-only when SEC-33 fails G0/G9 | Designed |

## 7. Architecture-document completion evidence

| Deliverable | Evidence in this repository | Completion rule |
| --- | --- | --- |
| Solution architecture | `SOLUTION_ARCHITECTURE.md` plus DIA-001..DIA-007 | Links and PlantUML renders verify |
| All BOMs | `BILL_OF_MATERIALS.md` sections 0–16 plus section 17 sources | Every category has owner/quantity/status/acceptance; pilot BOM subset identified |
| Refined DDD | `DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` | Contexts, aggregates, contracts, authority, migration, package rules agree |
| Pool multi-tenancy | `POOL_MULTI_TENANT_ARCHITECTURE.md` | Identity/scope, pooled storage/event/cache, fairness, lifecycle/recovery and placement gates agree with every target document |
| CI/CD target | `CI_CD_ARCHITECTURE.md` | Exact-SHA gate, build-once bundle, OIDC/promotion/canary/infra rollback covered |
| Security/reliability/operations | `SECURITY_RELIABILITY_OPERATIONS.md` | Threat/data/IAM/SLO/alarm/failure/restore/quota controls covered |
| New-repo implementation plan | `IMPLEMENTATION_PROJECT_PLAN.md` | WBS M0–M9, dependencies, gates, RACI, RAID, DoD covered |
| Canonical diagrams | `diagrams/*.puml` and `diagrams/rendered/*.svg` | Syntax passes and source/render catalogue has no orphan |

## 9. News agent functional requirements

The `NEWS` family refactors the operator-facing behaviour of the current
Node.js news agent into requirements this package can gate against. The full
statements, their context ownership, and the two blockers that hold three of
them are in the
[EV news agent functional requirements](NEWS_AGENT_FUNCTIONAL_REQUIREMENTS.md).
Status here is this package's; every row is implemented on the Node platform,
which stays authoritative until a signed cutover (P-02).

| ID | Requirement | Priority | Design evidence | BOM/WP | Verification/gate | Status |
| --- | --- | --- | --- | --- | --- | --- |
| NEWS-001 | Register a source by method, name, endpoint and cadence | P0 | [Functional requirements](NEWS_AGENT_FUNCTIONAL_REQUIREMENTS.md) 3.1; `internal/acquisition/domain` | FN-API-02, WP-1.6 | Domain and adapter tests | Implemented (Proposed status) |
| NEWS-002 | Validate a source against its real endpoint before it may be saved; create nothing | P0 | Functional requirements 3.1 | FN-API-02 | Connector tests against a served feed | Implemented for the feed method |
| NEWS-003 | A scrape source honours robots.txt and is refused when the decision is absent, stale or negative | P0 | Functional requirements 3.1 | FN-API-02 | Domain tests | Designed — rules exist, no connector fetches robots.txt |
| NEWS-004 | Identify this platform honestly on every read and keep the promised pace | P0 | Functional requirements 3.1 | FN-API-02 | Connector tests | Partial — user agent enforced, rate limit not scheduled |
| NEWS-005 | Store collected bytes untrusted: hashed, tenant-filed, never interpreted at rest | P0 | Functional requirements 3.1 | S3-09 (target) | Store tests including a tampered body | Implemented against a local stand-in |
| NEWS-006 | An editorial profile selects output language, length budget and persona | P1 | Functional requirements 3.2 | — | — | Not built — blocked, functional requirements 6 |
| NEWS-007 | Persist the selected language on the produced item and pass it to the model | P1 | Functional requirements 3.2 | — | — | Not built — blocked, functional requirements 6 |
| NEWS-008 | Model output is advisory and authorizes nothing | P0 | Functional requirements 3.2; [principles](ARCHITECTURE_PRINCIPLES.md) | AI BOM | Dedup proposal tests | Held — satisfied trivially, nothing calls a model |
| NEWS-009 | A raw item becomes a draft article through a normalization step owned by one context | P0 | Functional requirements 3.2; [ADR-0035](../adr/ADR-0035-feed-entry-normalization-and-source-language.md) | FN-WRK-03 | Feed entry translation and fuzz tests; `test/pipeline/feed_test.go` | Partial — Content owns it (Proposed); no executor drives the stage |
| NEWS-010 | A preflight resolves required warnings before a first run | P1 | Functional requirements 3.3 | — | — | Not built |
| NEWS-011 | A pipeline run produces a draft only; nothing in the run publishes | P0 | Functional requirements 3.3 | — | Absence of any publication path | Structurally true |
| NEWS-012 | An editor authorizes a newsletter variant explicitly, against exact bytes | P0 | Functional requirements 3.3; `internal/newsletter/domain` | — | Domain and adapter tests | Implemented (Proposed status) |
| NEWS-013 | Item approval and external publication are separate explicit human decisions | P0 | Functional requirements 3.3 | — | — | Not built — blocked, functional requirements 5 |
| NEWS-014 | A pipeline run records stages, attempts, stalls and terminal outcomes | P1 | Functional requirements 3.3; `internal/workflowops/domain` | — | Domain tests | Implemented; no executor drives it |
| NEWS-015 | Separate install, debugging and administration from daily editorial privilege | P1 | Functional requirements 3.4; [ADR-0033](../adr/ADR-0033-operator-surfaces-and-the-local-console.md) | WP-1.6 | Console stage tests | Partial |
| NEWS-016 | A debugging surface is read-only | P1 | Functional requirements 3.4 | — | — | Not built |
| NEWS-017 | Every administrative mutation names the version it read and is refused when it moved | P0 | Functional requirements 3.4; `internal/tenantmanagement/application` | — | Conflict tests at use case, port and page | Implemented (Proposed status) |
| NEWS-018 | A screen offers only the verbs the aggregate allows, and says why when it offers none | P1 | Functional requirements 3.4; operator surfaces | WP-1.6 | Stage tests against the transition tables | Implemented (Proposed status) |
| NEWS-019 | A stored credential is never returned by the surface that stored it | P0 | Functional requirements 3.5 | — | — | Not built — blocked, functional requirements 5 |
| NEWS-020 | The key protecting stored credentials comes from the process environment only | P0 | Functional requirements 3.5 | — | — | Not built — blocked, functional requirements 5 |
| NEWS-021 | An optional model harness is default-off, tool-less, redacted and self-pausing | P1 | Functional requirements 3.5 | AI BOM | — | Not built — blocked, functional requirements 6 |
| NEWS-022 | An approved article can be read aloud by a local speech model; the reading is a separate Content aggregate bound to the exact revision, its script is a person's editable text, and only a named person accepts the rendering | P2 | Functional requirements 3.2; [ADR-0034](../adr/ADR-0034-article-audio-readings.md); `internal/content/domain/reading.go` | AI-01, AI-05, AI-07; WP-1.6, WP-5.1 | Domain, use-case and route tests including `TestTenantIsolation*`; console page tests | Implemented in the harness (Proposed); provider development-only |

## 8. Implementation trace automation

At WP-1.3 this Markdown baseline becomes `requirements/requirements.yaml` in the
new repository and a Go `tracecheck` command generates the report. CI fails when:

- At G0 or later, an active requirement lacks named owner, priority, BOM row,
  work package, verification, or gate.
- A public API/command/event, deployable, table, queue, IAM role, alarm, or test
  references no known requirement.
- A requirement references a missing ADR, contract, diagram, runbook, or test.
- An implemented requirement has no immutable evidence record.
- A current capability is omitted rather than explicitly dispositioned.
- A tenant-facing contract, port, key/index, object/cache/model reference, event,
  usage record or test lacks `DataScope`, or a TEN requirement lacks paired-
  tenant and Platform evidence.
