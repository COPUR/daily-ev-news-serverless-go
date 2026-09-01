# AWS Serverless Requirements Traceability

Status: Architecture/package traceability; implementation evidence is pending

Last reviewed: 2026-09-01

This register prevents an attractive diagram from being mistaken for a complete
solution. `Designed` means the requirement has an architecture, BOM, work
package, and acceptance method. It does not mean the new repository or AWS
resource exists. `Decision pending` means implementation must stop at the named
gate until the remaining product/operational value is approved.

## 1. User objective and runtime requirements

| ID | Requirement | Priority | Design evidence | BOM/WP | Verification/gate | Status |
| --- | --- | --- | --- | --- | --- | --- |
| USR-ARC-001 | Provide a fully AWS-compatible serverless solution architecture | P0 | [Solution architecture](SOLUTION_ARCHITECTURE.md), DIA-001..DIA-007 | Cloud BOM, WP-0.4 | Architecture review G0 | Designed |
| USR-BOM-001 | Present all cloud, function, data, event, identity, software, CI, telemetry, operations, and cost BOMs | P0 | [BOM sections 0–16](BILL_OF_MATERIALS.md) | ORG/EDGE/FN/DATA/S3/BAK/EVT/Q/AI/SEC/NET/OBS/SW/TOOL/ART/RB/COST rows; WP-0.2/1/2 | BOM completeness/owner/quantity check G0/G1 | Designed |
| USR-DOC-001 | Provide the complete documentation package and canonical diagrams | P0 | [Package index](README.md), [diagram catalogue](diagrams/README.md) | ART-14, every WP DoD | Link/render/trace check G1 | Designed |
| USR-DDD-001 | Refine DDD and hexagonal boundaries for serverless | P0 | [Domain architecture](DOMAIN_AND_INTEGRATION_ARCHITECTURE.md), DIA-005 | WP-0.4, WP-1.2 | Go import fitness and IAM negative tests G1/G2 | Designed |
| USR-CICD-001 | Define CI/CD for safe AWS delivery | P0 | [CI/CD architecture](CI_CD_ARCHITECTURE.md), DIA-007 | TOOL/ART BOM, WP-2.8 | Exact-SHA gates, immutable promotion, canary rollback G2 | Designed |
| USR-PLAN-001 | Create an implementation project plan for a new repository | P0 | [Project plan](IMPLEMENTATION_PROJECT_PLAN.md) | M0..M9 | Gate-by-gate project evidence | Designed |
| USR-RUN-001 | Use Go on Amazon Linux 2023 Lambda and Arm64 | P0 | Solution runtime section | FN/SW BOM, WP-1.1/1.5 | ELF AArch64 + live `provided.al2023` smoke G1 | Designed |
| USR-RUN-002 | Initialize clients, transports, and immutable config once and reuse safely | P1 | Solution runtime section | Every function BOM row | Warm/cold lifecycle and stale-connection tests G1/G3 | Designed |
| USR-FN-001 | One cohesive job per function without one function per line/route | P0 | Solution function decomposition; Domain physical map | FN BOM, WP-1.2 | Deployable/role/context architecture fitness G1 | Designed |
| USR-ARM-001 | Prefer Arm for price/performance but verify it | P1 | Solution runtime; Project WP-0.5/WP-3.4 | FN/SW/cost BOM | Arm vs x86 production-shaped benchmark G0/G3 | Designed |
| USR-MEM-001 | Right-size memory because memory changes CPU and cost | P1 | Runtime sizing and capacity controls | FN BOM, TOOL-13 | Lambda Power Tuning + cost per success G3/G9 | Designed |
| USR-PACK-001 | Keep binaries small/static with `CGO_ENABLED=0` | P0 | Runtime/build sections | SW/ART BOM, WP-1.1 | static AArch64 ELF, ZIP root/name/size gate G1 | Designed |
| USR-TIME-001 | Set timeouts deliberately and alarm on errors/throttles | P0 | Security/reliability alarms; function BOM | FN/OBS BOM, WP-2.6 | IaC assertion and injected timeout/throttle G2 | Designed |
| USR-OBS-001 | JSON logs, log levels, and retention from day one | P0 | Security/reliability logging section | OBS BOM, WP-1.5/2.6 | schema/privacy/retention checks G1/G2 | Designed |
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
| DDD-001 | Contexts own aggregates, invariants, persistence, commands, and facts | Domain context/aggregate catalog, DIA-005 | DATA/FN BOM, WP-1.2 | Import/IAM/contract ownership tests G1/G2 | Designed |
| DDD-002 | Platform delivery, AI, read models, and observability have no business authority | Domain principles/physical map | EVT/AI/OBS BOM | Mutation-permission negative tests G2 | Designed |
| DDD-003 | Domain, HTTP, event, persistence, UI, and provider types are distinct | Domain package rules | SW/ART BOM | Compile-time and golden mapping tests G1 | Designed |
| DDD-004 | Workflow Operations is a process manager, not a super-domain | Domain map and PipelineRun catalog | FN/DATA BOM, WP-2.4 | Cross-context repository denial G2 | Designed |
| DATA-001 | One local invariant transaction contains aggregate effect and outbox | Domain transaction rules, DIA-004 | DATA/FN-EVT BOM, WP-2.1/2.2 | forced rollback/crash tests G2 | Designed |
| DATA-002 | Every mutating consumer has a durable inbox claim with its effect | Domain event rules | DATA/FN/queue BOM, WP-2.2 | duplicate/crash-after-effect G2 | Designed |
| DATA-003 | Large/immutable bodies use S3 references with hashes | Solution data section | S3/ART BOM, WP-2.1 | orphan/adoption/hash/access tests G2 | Designed |
| DATA-004 | GSIs are query-owned and tested for skew/hot keys | Domain access patterns | DATA BOM, WP-0.2/2.1 | production-shaped key/load plan G2/G9 | Designed |
| EVT-001 | Delivery is at least once; no end-to-end exactly-once claim | Solution/domain/security | EVT/Q BOM, WP-2.2/2.3 | duplicate/reorder/ack failure tests G2 | Designed |
| EVT-002 | Commands target one owner; facts are past tense and may fan out | Domain command/event catalog | EVT/Q BOM | schema/route ownership check G1/G2 | Designed |
| EVT-003 | Separate `schemaVersion` and `aggregateVersion`; translate legacy `version` explicitly | Domain envelope/evolution | ART-02/03, WP-1.3 | per-producer legacy fixtures G1/G4 | Designed |
| EVT-004 | Streams wake dispatch; outbox/reconciler/export provide recovery beyond stream retention | Solution/security outbox sections | FN-EVT/DATA/BAK BOM, WP-2.2/2.7 | expired-stream recovery G2 | Designed |

## 4. Security, identity, external integration, and AI requirements

| ID | Requirement | Design evidence | BOM/WP | Verification/gate | Status |
| --- | --- | --- | --- | --- | --- |
| SEC-001 | Separate environments/accounts, least privilege, KMS, secrets, audit | Solution/security architecture, DIA-003/DIA-006 | ORG/SEC BOM, WP-1.4/2.5 | IAM/KMS/CloudTrail negative tests G1/G2 | Designed |
| SEC-002 | Use Regional REST API plus WAF for hardened production ingress | Solution/security WAF decision | EDGE BOM, WP-0.4/2.5 | WAF/API/auth/size/rate tests G2 | Designed |
| SEC-003 | Cognito passkeys/JWT authenticate; application grants authorize commands | Solution/security identity sections | EDGE/SEC BOM, WP-2.5 | RP/origin/account recovery/scope tests G2 | Designed |
| SEC-004 | GitHub OIDC has exact trust claims and no long-lived AWS keys | CI/CD OIDC design | SEC/TOOL BOM, WP-1.4 | trusted/untrusted subject tests G1 | Designed |
| SEC-EPDK-001 | EPDK is read-only and cannot use APK identity, dummy certificates, WAF bypass, unsafe redirects, or private IPs | Solution EPDK flow; security connectors | NET BOM, WP-3.1 | SSRF/DNS/TLS/method/403 fixtures G3 | Designed |
| SEC-PUB-001 | External publication is hash-approved, idempotent, and reconciles ambiguous outcomes | Domain publication state; solution flow | DATA/Q/SEC BOM, WP-6.2–6.5 | injected duplicates/timeouts G6 | Designed |
| AI-001 | Model calls use a provider-neutral task gateway | Solution/domain AI sections | AI/SW BOM, WP-5.4 | provider contract/architecture tests G5 | Designed |
| AI-002 | Local LM Studio/Qwen is development-only; AWS uses approved provider adapters | Capability disposition | AI BOM, WP-5.5 | deployed-config denial and local adapter tests G5 | Designed |
| AI-003 | `max_tokens=900` is a model budget distinct from deterministic X length | Solution/BOM/domain | AI/SW-09, WP-5.4/6.2 | token policy and Unicode/X fixtures G5/G6 | Designed |
| AI-004 | Input isolation, DLP, prompt-attack checks, schema/domain validation and provenance protect model paths | Security AI section | AI BOM, WP-5.5 | hostile corpus and data-leak tests G5 | Designed |
| AI-005 | Models have no approval, publishing, secret, AWS, shell, browser, migration, or deployment authority | Domain/security principles | AI/SEC BOM | IAM/tool/mutation negative tests G2/G5 | Designed |
| AI-006 | Maximum calls/tokens/time/spend and one bounded fallback prevent amplification | Security AI map | AI/OBS/cost BOM | fault/load/budget circuit tests G5/G9 | Designed |

## 5. User experience, operations, delivery, and migration requirements

| ID | Requirement | Design evidence | BOM/WP | Verification/gate | Status |
| --- | --- | --- | --- | --- | --- |
| UX-001 | Long work returns accepted/status and provides recoverable progress | Solution pipeline/progress flow | EDGE/FN/EVT/DATA BOM, WP-2.4 | disconnect/reconnect/poll/failure tests G2 | Designed |
| UX-002 | Logs/progress never expose raw content, prompts, secrets, tokens, or stack payloads | Security logging policy | OBS BOM, WP-2.6 | privacy/redaction fixtures G2 | Designed |
| OPS-001 | Every SLO/alarm has formula, owner, missing-data policy, and runbook | Security SLO/alarm sections | OBS/RB BOM, WP-2.6 | alarm game day G2/G9 | Designed |
| OPS-002 | Backup/PITR/restore/replay/projection rebuild are tested, not asserted | Security DR section | BAK/RB BOM, WP-2.7 | isolated restore and signed reconcile G2/G9 | Designed |
| CICD-001 | Exact release SHA reruns/verifies all gates and produces immutable signed bundle | CI/CD PR/release design | TOOL/ART BOM, WP-2.8 | manifest/signature/exact-SHA evidence G2 | Designed |
| CICD-002 | Same hashes promote dev→stage→prod through protected OIDC roles | CI/CD promotion design | SEC/ART BOM, WP-2.8 | cross-environment manifest comparison G2/G9 | Designed |
| CICD-003 | Versions/aliases/canaries/hooks/alarms roll application traffic back | CI/CD production/rollback design, DIA-007 | FN/OBS/RB BOM | forced canary failure G1/G2/G9 | Designed |
| CICD-004 | IaC failure has explicit change-set/rollback/continue-forward and data policy | CI/CD infrastructure failure policy | ART/RB BOM, WP-2.8 | injected stack failure and drift check G2 | Designed |
| MIG-001 | Shadow first, no second writer, context-specific signed authority switch | Package authority table; project M8 | migration artifact BOM, WP-8.x | snapshot/delta/count/hash/reference gate G8 | Designed |
| MIG-002 | Rollback has compatible old binary/data/events and reverse delta during window | Domain evolution; CI/CD; project M8 | ART/RB BOM | switch-back rehearsal G8 | Designed |
| MIG-003 | Every current capability and route has an explicit disposition | Domain capability table; project WP-0.1 | WP-0.1 | 100% generated report G0/G7 | Designed |
| MCP-001 | Read-only/STDIO MCP may be retained; stateful sampling/progress needs companion decision | Solution scope and capability disposition | Conditional companion BOM, WP-7.4 | approved retain/companion/defer contracts G7 | Decision pending |
| DR-001 | Initial deployment is single-Region; regional authority switch is fenced and operator-controlled | Solution/security DR | BAK/SEC/RB BOM, WP-2.7/9.3 | split-brain/fence/restore drill G9 | Designed |

## 6. Architecture-document completion evidence

| Deliverable | Evidence in this repository | Completion rule |
| --- | --- | --- |
| Solution architecture | `SOLUTION_ARCHITECTURE.md` plus DIA-001..DIA-007 | Links and PlantUML renders verify |
| All BOMs | `BILL_OF_MATERIALS.md` sections 0–16 plus section 17 sources | Every category has owner/quantity/status/acceptance; pilot BOM subset identified |
| Refined DDD | `DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` | Contexts, aggregates, contracts, authority, migration, package rules agree |
| CI/CD target | `CI_CD_ARCHITECTURE.md` | Exact-SHA gate, build-once bundle, OIDC/promotion/canary/infra rollback covered |
| Security/reliability/operations | `SECURITY_RELIABILITY_OPERATIONS.md` | Threat/data/IAM/SLO/alarm/failure/restore/quota controls covered |
| New-repo implementation plan | `IMPLEMENTATION_PROJECT_PLAN.md` | WBS M0–M9, dependencies, gates, RACI, RAID, DoD covered |
| Canonical diagrams | `diagrams/*.puml` and `diagrams/rendered/*.svg` | Syntax passes and source/render catalogue has no orphan |

## 7. Implementation trace automation

At WP-1.3 this Markdown baseline becomes `requirements/requirements.yaml` in the
new repository and a Go `tracecheck` command generates the report. CI fails when:

- An active requirement lacks owner, priority, BOM row, work package,
  verification, and gate.
- A public API/command/event, deployable, table, queue, IAM role, alarm, or test
  references no known requirement.
- A requirement references a missing ADR, contract, diagram, runbook, or test.
- An implemented requirement has no immutable evidence record.
- A current capability is omitted rather than explicitly dispositioned.
