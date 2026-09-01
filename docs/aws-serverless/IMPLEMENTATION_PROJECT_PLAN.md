# Go-Native AWS Serverless Implementation Project Plan

Status: Proposed plan; application scaffolding, AWS provisioning, and migration require Gate G0 approval

Last reviewed: 2026-09-01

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

## 2. Planning assumptions

- One cross-functional delivery team is the estimating unit: two to four Go
  engineers, one platform/SRE engineer, shared security, data, QA, product, and
  editorial/CPO domain owners.
- Estimates are elapsed engineering ranges, not contractual dates. External
  identity, EPDK, X/provider access, security review, and AWS account work can
  extend them.
- Work packages inside a milestone may run in parallel only when their dependency
  and shared-contract gates are satisfied. Milestones and context cutovers remain
  sequential.
- The current Node/MongoDB platform continues to operate. Go shadow stores are
  non-authoritative until a signed context-specific switch.
- Initial production is one Region and one writer. The project does not hide a
  multi-Region or dual-write program inside the first release.

## 3. Work breakdown and sequence

### M0 — Decision and evidence baseline (2–4 weeks)

| Work package | Deliverable | Dependency | Acceptance evidence |
| --- | --- | --- | --- |
| WP-0.1 Capability inventory | Every current API route, scheduler, worker, MCP tool, auth, model, CPO, catalog, newsletter, publication, and operator capability marked `port`, `edge-alias`, `retain`, `companion`, `defer`, or `retire` | None | 100% disposition report; no silent omission |
| WP-0.2 Workload fixtures | Request/payload/source/article/event/token distributions, bursts, error rates, retries, queue/replay volume, current cost/ops effort | Current telemetry and sanitized fixtures | Signed dataset manifest and sampling limits |
| WP-0.3 Requirements baseline | Versioned requirements register and generated traceability | WP-0.1 | Every active requirement has owner, architecture/BOM/WP/test/gate |
| WP-0.4 Architecture decisions | Region, accounts, REST/WAF edge, identity, contexts, data, eventing, AI, recovery, migration | WP-0.1–0.3 | Accepted ADR set and threat/data review |
| WP-0.5 Compute/TCO benchmark | Node baseline vs Go Arm/x86 Lambda and Fargate for the read-only pilot | WP-0.2 | Reproducible latency/cold-start/cost/package/ops report |
| WP-0.6 First-context decision | EPDK/read projection or another low-risk context selected with owner and rollback | WP-0.1–0.5 | Go/no-go record and Gate G0 |

Before benchmarking, approvers record numeric pass/fail values for p95/p99
latency, cold-start tail, error rate, package size, monthly fixed/variable cost,
cost per successful operation, backlog drain, RPO/RTO, and staffing/operational
burden. Thresholds cannot be chosen after results are visible.

### M1 — Repository and landing-zone foundation (2–3 weeks)

| Work package | Deliverable | Dependency | Acceptance evidence |
| --- | --- | --- | --- |
| WP-1.1 Repository scaffold | Go module, pinned toolchain, governance/bootstrap files, approved pilot `cmd/internal/contracts/infra/test/docs` paths, AGENTS rules | G0 | Clean clone builds/tests without cloud credentials |
| WP-1.2 DDD fitness tool | Go analyzer for domain/application/adapters/context boundaries | WP-1.1 | Positive and negative fixture suites |
| WP-1.3 Contract toolchain | OpenAPI/JSON Schema generation, compatibility and trace checks | WP-1.1 | Drift/break/orphan fixtures fail CI |
| WP-1.4 AWS accounts/OIDC | Dev/stage/prod roles, boundaries, artifact/signing bootstrap, budgets | Account approvals | OIDC allow/deny and CloudTrail evidence |
| WP-1.5 SAM baseline | Nested stack skeleton, health/query Lambda, explicit logs/alarms/version/alias | WP-1.1, WP-1.4 | Arm `provided.al2023` sandbox canary/rollback |
| WP-1.6 Developer harness | Deterministic fixtures, local handler tests, DynamoDB Local where useful, make targets | WP-1.1–1.3 | One-command documented verify path |

### M2 — Reliability and security substrate (3–5 weeks)

| Work package | Deliverable | Dependency | Acceptance evidence |
| --- | --- | --- | --- |
| WP-2.1 DynamoDB/S3 adapters | Conditional/versioned repository, typed blob references, keys/index fixtures | G1 | Transaction conflict/item bound/orphan tests |
| WP-2.2 Outbox/inbox | Context-local atomic helper, stable envelope, dispatcher per context, consumer claim | WP-2.1 | Duplicate/crash tests prove one authority effect |
| WP-2.3 EventBridge/SQS/DLQ | Bus, rules, queues, partial batches, concurrency, target/consumer DLQs | WP-2.2 | Poison/redrive/out-of-order/replay tests |
| WP-2.4 Workflow/status/progress | Pipeline process state, Standard workflow, status API, optional WebSocket | WP-2.1–2.3 | Duplicate start, timeout, reconnect/poll parity |
| WP-2.5 Identity/security | REST/WAF, Cognito passkeys/scopes, IAM/KMS/secrets, connector controls | WP-1.4–1.5 | Threat/IAM/passkey/SSRF/secret negative tests |
| WP-2.6 Observability/SLO | JSON logs, trace propagation, metrics, dashboards, alarms, runbooks | WP-1.5, WP-2.1–2.5 | Alarm-to-owner game day and privacy fixtures |
| WP-2.7 Backup/recovery | PITR, Backup, S3 policy, restore/reconcile tools | WP-2.1–2.3 | Isolated restore/replay meets approved target |
| WP-2.8 Immutable promotion | Build-once bundle, SBOM/provenance, Signer, dev/stage/prod canary/rollback | WP-1.4–1.5 | Same hashes and signed deployment receipt |

### M3 — Read-only EPDK/query pilot (2–3 weeks)

| Work package | Deliverable | Dependency | Acceptance evidence |
| --- | --- | --- | --- |
| WP-3.1 EPDK ACL adapter | Typed requests, host/DNS/TLS/redirect/size controls, explicit `403` | G2 | Approved/hostile fixture suite; no APK/WAF bypass |
| WP-3.2 CPO read model/serializer | Exact domain mapping and UI DTO parity | WP-3.1 | Golden serializer/price/money/location fixtures |
| WP-3.3 Query API | JWT/scoped read API, opaque pagination, freshness metadata | WP-3.2 | OpenAPI/auth/load/consistency tests |
| WP-3.4 Cloud benchmark | Arm/x86 memory tuning, latency/cost/availability/security comparison | WP-3.3 | Gate G3 decision report |

Live EPDK access is not a CI prerequisite. Authorized production connectivity is
tested only from an approved environment; a `403` remains a valid blocked result.

### M4 — Acquisition shadow (3–4 weeks)

- WP-4.1 SourcePolicy/AcquisitionRun/RawItemReceipt aggregates and contracts.
- WP-4.2 Scheduler, leases/idempotency, source queue, and run acceptance.
- WP-4.3 HTTP/feed connectors, immutable S3 evidence, bounded batching.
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
  exact-hash cache, call/token/time/spend circuits.
- WP-5.6 Editorial review state, quality/eval corpus, traceability and cost per
  accepted result.

Gate G5 requires bounded amplification, no autonomous loop, no model mutation or
approval authority, deterministic failure state, agreed content/dedup parity, and
an editorial quality threshold recorded before evaluation.

### M6 — Newsletter and governed publication (4–6 weeks)

- WP-6.1 Newsletter document/version aggregate and item revision approvals.
- WP-6.2 DailyPublication preparation, content hash, expiry, operator approval.
- WP-6.3 Cognito/operator grant and X OAuth2/PKCE/token-envelope lifecycle.
- WP-6.4 FIFO delivery, PublicationAttempt reservation/result ledger, provider
  retries disabled for create.
- WP-6.5 `uncertain` reconciliation, duplicate/crash/timeout fault injection.
- WP-6.6 SES or external newsletter-delivery adapter decision and implementation
  only if newsletter sending—not merely authoring—is in scope.

Gate G6 requires zero duplicate external publication across injected failures,
no model call after approval, inaccessible credentials outside Publishing, and
reconciled `uncertain` outcomes. Tests use a non-production channel/account.

### M7 — CPO, catalog, administration, and remaining capabilities (3–5 weeks)

- WP-7.1 CPO profiles, tariff/station snapshots, comparisons, provenance,
  anomaly/review contracts.
- WP-7.2 Catalog import chunks, product revisions, atomic active-version pointer,
  rollback evidence.
- WP-7.3 Source/CPO/catalog administration scopes and audit.
- WP-7.4 Final disposition/compatibility adapters for BI/editorial/pipeline MCP,
  scraper proposals, aliases, and operator tools.
- WP-7.5 Projection rebuild, performance, retention, and cost review.

Gate G7 requires money/provenance/history and catalog activation/rollback
invariants, explicit remaining capability disposition, and no broad admin API.

### M8 — Per-context migration and cutover (2–4 weeks per context)

For each context, repeat this independent work package set:

1. WP-8.x.1 Freeze source schema/contract and transformation version.
2. WP-8.x.2 Snapshot MongoDB and large objects with manifest/hashes.
3. WP-8.x.3 Transform/backfill isolated DynamoDB/S3 target and record rejects.
4. WP-8.x.4 Replay deltas through stable versioned contracts.
5. WP-8.x.5 Shadow/dual-read comparison without a second writer.
6. WP-8.x.6 Implement and rehearse rollback deltas: Go outbox/export → versioned
   Go-to-Node translator → Node durable inbox/application command, with ordering,
   idempotency, rejects, and reconciliation. Both authority directions use an
   epoch/fence so only one writer can accept commands.
7. WP-8.x.7 Briefly freeze the current writer, drain, reconcile counts/hashes/
   references/outbox, and sign the authority switch.
8. WP-8.x.8 Observe; either roll forward or execute the controlled rollback.

Rollback activation first freezes/fences the Go writer, drains and exports the
last authoritative delta, applies it through the Node application/inbox, proves
counts/hashes/references, conditionally changes the authority epoch, and only
then re-enables Node commands. If either writer cannot be proven fenced, rollback
stops rather than create split brain.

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
  impairment, and break-glass drills.
- WP-9.4 Retain legacy read-only data and reverse-delta path for approved windows.
- WP-9.5 Remove aliases/consumers/data only after contract/replay/audit/rollback
  windows expire and final reconciliation is signed.
- WP-9.6 Update operating model, ownership, support, cost and runtime lifecycle.

## 4. Milestones, dependencies, and gates

| Gate | Entry dependency | Exit criteria |
| --- | --- | --- |
| G0 Architecture decision | M0 complete | 100% capability disposition; approved thresholds, Region, accounts, first context, SLO/RPO/RTO, TCO and ADRs; Lambda selected or rejected honestly |
| G1 Repository foundation | G0 | Static Arm `bootstrap` executes in sandbox; architecture/contracts/OIDC/SAM/canary/rollback baseline passes |
| G2 Reliability substrate | G1 | One effect under duplicate/crash; outbox recovery, queue drain, IAM negatives, alarms, restore/reconcile and signed artifact promotion pass |
| G3 Read pilot | G2 | EPDK serializer/security parity plus approved latency/cost/availability targets pass |
| G4 Acquisition shadow | G3 | Source policy, receipt parity, error classification, DLQ/replay/reconciliation pass |
| G5 Content/AI | G4 | Content/dedup parity, model quality/schema/DLP/budgets/HITL pass |
| G6 Publication | G5 | Approval hash, OAuth scope, zero duplicate, uncertainty reconciliation pass |
| G7 Full capability target | G6 | CPO/catalog and every remaining capability have accepted implementation/disposition |
| G8 Context cutover | Relevant context gate plus G2 | Snapshot/delta/references reconcile, exactly one writer, rollback rehearsed, domain/data/SRE/security owners sign |
| G9 Production/decommission | All approved G8s | SLO soak, security/cost/quota/recovery evidence, canary and legacy retention/deletion approval pass |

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
│   ├── pipeline-starter/
│   ├── source-fetch-worker/
│   ├── content-worker/
│   ├── dedup-worker/
│   ├── llm-task-worker/
│   ├── draft-worker/
│   ├── newsletter-worker/
│   ├── cpo-sync-worker/
│   ├── catalog-worker/
│   ├── x-delivery-worker/
│   ├── outbox-dispatcher/
│   ├── outbox-reconciler/
│   ├── projection-worker/
│   ├── progress-notifier/
│   └── replay-controller/
├── internal/
│   ├── acquisition/{domain,application,adapters}/
│   ├── content/{domain,application,adapters}/
│   ├── dedup/{domain,application,adapters}/
│   ├── publishing/{domain,application,adapters}/
│   ├── newsletter/{domain,application,adapters}/
│   ├── cpointelligence/{domain,application,adapters}/
│   ├── catalog/{domain,application,adapters}/
│   ├── workflowops/{domain,application,adapters}/
│   ├── readmodel/{application,adapters}/
│   ├── sharedkernel/
│   └── platform/{auth,config,eventing,telemetry,httpclient,awsclient}/
├── contracts/{openapi,commands,events}/
├── requirements/
├── infra/{template.yaml,stacks,policies,environments}/
├── migrations/
├── test/{fixtures,contract,integration,e2e,fault,migration}/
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
permissioned deployables. The outbox dispatcher/reconciler binaries are reusable,
but SAM deploys one instance per active context with context-scoped environment
and IAM.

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

The project maintains decisions, assumptions, dependencies, issues, and risks as
versioned records. A risk without owner, review date, trigger, and response cannot
be accepted into a production gate.

## 8. Definition of done for every work package

- Domain boundary, invariant, command/query, failure modes, and authority are
  named.
- Implementation has unit/contract/adapter/fault tests and approved fixtures.
- Architecture fitness, security, dependency, and secret checks pass.
- API/event/persistence/UI/provider contracts and compatibility are updated.
- SAM/IAM/KMS/network/timeout/memory/concurrency/log/alarm/runbook impact is
  reflected in the BOM and IaC.
- Requirements and traceability link code, ADR, diagrams, tests, gate, and
  evidence.
- Cost/capacity and data classification/retention are updated.
- Rollback/reconciliation behavior is implemented and exercised.
- Documentation source and renders are synchronized.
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
- Risks triggered, residual risk, and accountable acceptance.

The implementation plan is rebaselined after G0 and after every context cutover.
No schedule pressure changes an authority, security, recovery, or irreversible
publication gate without an explicit risk acceptance.
