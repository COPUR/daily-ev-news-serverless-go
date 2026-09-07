# Architecture and Engineering Principles

Status: Proposed principle set for the solutionized target; binding for design
reviews, ADRs and code review once accepted at G0, and applied to the pre-G0
documentation package immediately

Last reviewed: 2026-09-07

These principles are the compact form of decisions already made across the
package, harmonized with the current platform's engineering principles
(`daily-ev-news-agent/docs/PRINCIPLES.md`) wherever the target architecture
allows: the [Solution architecture](SOLUTION_ARCHITECTURE.md),
[Pool multi-tenant architecture](POOL_MULTI_TENANT_ARCHITECTURE.md),
[Domain and integration architecture](DOMAIN_AND_INTEGRATION_ARCHITECTURE.md),
[Security, reliability and operations](SECURITY_RELIABILITY_OPERATIONS.md),
[CI/CD architecture](CI_CD_ARCHITECTURE.md), `AGENTS.md` and
`NAMING_AND_GUARDRAILS.md`. They exist so that a reviewer can name the rule a
change breaks, and so that a new decision can be tested for consistency before
it becomes an ADR. Measurable consequences live in the
[Non-functional requirements](NON_FUNCTIONAL_REQUIREMENTS.md); day-to-day
practice lives in the [Development plan](DEVELOPMENT_PLAN.md).

## 1. How to use this document

- Precedence: an accepted ADR wins over a principle; a principle wins over
  convenience. A change that conflicts with a principle needs an ADR that says
  so explicitly, or the principle is amended in the same pull request.
- Every principle has an ID (`P-nn`), a statement, the reason it exists, the
  concrete implications a reviewer checks, and where compliance is verified.
  P-01..P-30 come from the package; P-31 and P-32 are adopted from the current
  platform's principles.
- Principles are not aspirations. Each one maps to at least one automated
  check, gate or fixture family. A principle that cannot be verified is a
  candidate for removal, not for softening.
- Exceptions are named, bounded and recorded. The package contains exactly one
  named exception to scope mixing (`TENANT_BOOTSTRAP_TRANSITION`), one named
  exception to application logging (FN-WRK-21) and one named exception to the
  no-S3-capability rule under review (ADR-17). New exceptions follow the same
  pattern: a single closed shape, a fitness rule that allowlists it, and
  negative fixtures for every near-miss.

## 2. Authority and change

| ID | Principle and rationale | Implications | Verified by |
| --- | --- | --- | --- |
| P-01 | **One named authority per fact.** Every business fact has exactly one writer for one scope, context and epoch. Queues, buses, projections, caches, logs, traces and model output are never authorities. Two writers create silent divergence that no reconciliation fully repairs. | `TenantAuthorityBinding` / `PlatformAuthorityBinding` name the writer; shadow stores are non-authoritative until a signed switch; projections are rebuildable and disposable; no dual-write shortcut, including during placement moves. | NFR-DAT-001; authority-binding and migration reconciliation tests (G2, G8) |
| P-02 | **Strangle by context and cohort, never big-bang.** Migration proceeds one bounded context and one tenant/platform cohort at a time, shadow first, with a brief freeze, signed reconciliation and rehearsed rollback. | The Node/MongoDB platform stays authoritative for every binding not yet cut over; a projection switch is not an authority switch; Publishing migrates last; rollback fences the new writer before re-enabling the old. | MIG-001..003; WP-8.x fixtures; G8 |
| P-03 | **Evidence over claims.** Progress is gate evidence accepted, never merged code, percentage complete or calendar burn-down. The status vocabulary (Current, Proposed, Conditional, Deferred) is used exactly, and "deployed", "live" or "production-ready" appear only with evidence. | Every work package closes with signed evidence tied to requirement IDs; the traceability register carries `Designed` / `Decision pending` only; documentation renders and manifests are verified artifacts. | Gate reviews; `verify_artifacts.py`; tracecheck (G0–G9) |
| P-04 | **Decide before you look.** Pass/fail thresholds are recorded before the benchmark, load test or drill that measures them; results never choose the threshold. | WP-0.2/0.4 write numbers first; NFR `Proposed` rows are hypotheses until recorded; a threshold changed after measurement voids the evidence. | NFR §14 and §16; G0 |
| P-05 | **Irreversible or authority-changing decisions need an ADR.** Runtime, Region, accounts, edge type, identity, data authority, event semantics, model authority, recovery, migration, tenant isolation or placement changes are ADRs with the named reviewers, never pull-request side effects. | Required ADR list is the register; ADR numbers are allocated on `main`; a principle conflict is resolved by ADR or amendment in the same change. | CONTRIBUTING change gates; CODEOWNER review |

## 3. Tenancy

| ID | Principle and rationale | Implications | Verified by |
| --- | --- | --- | --- |
| P-06 | **Scope is explicit everywhere.** `DataScope` is `TenantScope(TenantId)` or `PlatformScope`; there is no null, default, `global`, `public` or fabricated platform tenant. Implicit scope is how cross-tenant defects are born. | Every port, key, GSI partition, object key, cache key, contract, audit record, usage record and model task carries scope; platform reference facts live in separately permissioned stores; one transaction never mixes scopes except the closed bootstrap transition. | NFR-TEN-003; analyzer scope rules; key fixtures (G1, G2) |
| P-07 | **Tenant identity comes only from verified identity and membership.** A request-local `TenantContext` is derived from the token and Tenant Management's admission decision; a body, path, query, header, object key, broker payload or model output never grants authority. | Path tenant values are consistency assertions; operators act on a tenant only through the platform-administration route with explicit target, reason, MFA/TTL and audit; system principals are allowlisted to one command family. | NFR-SEC-001; IDOR and confused-deputy fixtures (G2) |
| P-08 | **Shared infrastructure is not isolation.** The pool shares compute, tables, buses and buckets; correctness depends on scope-first application code proven adversarially. A shared Lambda role is never accepted as proof of row isolation. | Tenant A / Tenant B / Platform fixtures at every mapping (DTO, port, repository, event, queue, object, cache, model, projection, response); any cross-tenant effect is a release-blocking security incident, not a flake; IAM boundaries are defence in depth beneath the application check. | NFR-TEN-001; tenant-isolation gate (G1–G9) |
| P-09 | **Fairness is designed, not hoped for.** One tenant's load must not become another tenant's outage. Admission is hard, usage is reserved and settled, queues are tenant-fair, and the quiet-tenant objective is a gate. | Per-tenant reservations for requests, backlog, in-flight work, bytes, connector calls, model spend and publication attempts; cell ceilings alongside; reserved concurrency is a workload control, not a tenant quota; skew tests make one tenant dominate. | NFR-TEN-002/005; SLO-TEN-01 (G2, G9) |
| P-10 | **Lifecycle is receipted, fenced and reversible only by design.** Provisioning, suspension, placement, export, erasure and restore follow the holding registry and safety-receipt protocol so that no copy exists unregistered and no access reduction can be regressed or repeated. | Holdings are registered before any authoritative, shadow, quarantine or export copy; export, erasure and cleanup are separate identities; `TenantId` is never reused; single-tenant restore is proven; unavailable evidence fails closed. | NFR-TEN-006/007, NFR-REC-008; lifecycle drills (G2, G7, G9) |

## 4. Domain and code structure

| ID | Principle and rationale | Implications | Verified by |
| --- | --- | --- | --- |
| P-11 | **Bounded contexts own their language, aggregates, invariants and facts.** Cross-context work uses an explicit application port, a named command to one consumer, or a versioned past-tense integration event that may fan out. | No handler imports another context's repository or record types; long workflows are sagas or state machines, never cross-context transactions; Workflow Operations coordinates through commands and never reads foreign repositories. | NFR-MNT-001; import fitness; cross-context IAM negatives (G1, G2) |
| P-12 | **Dependencies point inward.** `domain` imports only the standard library and accepted shared-kernel primitives; `application` owns ports and orchestration; adapters translate; `cmd` composes. Domain, persistence, HTTP, event, UI and provider types are distinct with explicit mappings. | No AWS SDK, Lambda, HTTP, JSON or DynamoDB annotations in domain types; money is integer minor units plus currency; EPDK and providers sit behind anti-corruption adapters; no `utils`/`helpers`/`common`/`models`/`services` packages. | NFR-MNT-001/008; analyzer (G1) |
| P-13 | **One cohesive job, one deployable, one role.** A function has one business or operational responsibility and one least-privilege execution role; a small router is acceptable only while its routes share context, permissions, latency, scaling and failure policy. | Every `cmd/*` maps to one BOM component, IaC function and requirement; receipt-preflight and post-receipt capabilities never share a role; shared code is allowed, shared roles are not; no broad admin API. | NFR-MNT-003, NFR-SEC-003; tracecheck; IaC policy (G1, G2) |
| P-14 | **Contracts first, versioned, compatible.** APIs, commands, events, results and persisted items are explicit contracts with owners, semantic versions, compatibility tests, retention rules and deprecation windows. | Major version in command/event names; additive changes keep the major; breaking changes get a new contract and overlap window; `schemaVersion` and `aggregateVersion` are separate; golden serializers guard UI and provider mappings; strict unknown-field policy. | NFR-DEP-008, NFR-DAT-005; contract-compatibility gate (G1) |

## 5. Data and eventing

| ID | Principle and rationale | Implications | Verified by |
| --- | --- | --- | --- |
| P-15 | **Atomic intent, durable claim, at least once.** Aggregate state and outbox intent commit in one local transaction; every mutating consumer commits a durable inbox claim with its effect; delivery is at least once and never described as exactly once. | Broker acknowledgements and offsets are not idempotency authority; duplicate, out-of-order, crash-before-ack and crash-after-effect tests prove one effect; streams wake dispatch, scheduled reconcilers recover beyond retention. | NFR-DAT-002/003; fault tests (G2) |
| P-16 | **Access patterns before tables.** Every DynamoDB key, GSI and S3 prefix is derived from a named query with a fixture and a skew estimate; tenant-leading keys, item budgets and no tenant-facing scans are non-negotiable. | No GSI without its query fixture; items ≤256 KiB and transactions within internal budgets; worker-only indexes are separately permissioned; platform stores are physically separate where a tenant wildcard could reach them. | NFR-CAP-001/007, NFR-TEN-003; key fixtures (G2) |
| P-17 | **Bytes are untrusted until validated, referenced by exact version and hash, and never proxied casually.** Large or immutable bodies live in S3; upload capabilities are minimal and short-lived; reads go through an admission-checking adapter; nothing is served, parsed or rendered before an independent verdict. | Reservation-bound `UploadPart` only; quarantine bucket per object-owning context; `PER_TENANT` sandbox with no AWS, log or network authority; promotion copies exactly one validated version; Media tenant-owned objects follow import-to-validate or reference-only (ADR-17). | NFR-SEC-009, NFR-DAT-004, NFR-CAP-005; object gate (G2, G7A) |
| P-18 | **Recovery is designed per data class and rehearsed.** RPO/RTO are proposals per tier until drills at representative volume confirm them; restore fences the former writer, advances the authority epoch and never creates a second writer. | Hourly off-account copies plus synchronous safety receipts for the tail; identity DR decided separately; restored planes stay non-serving until identity, safety and provider proofs pass; extend RTO rather than risk split brain. | NFR-REC-001..009; SLO-REC-01 drills (G2, G9) |

## 6. Security

| ID | Principle and rationale | Implications | Verified by |
| --- | --- | --- | --- |
| P-19 | **Deny by default, prove the denial.** Least privilege per deployable with permission boundaries; every denial is demonstrated by policy simulation and by real temporary credentials, not asserted. | `query-api` cannot mutate, publish, decrypt or read secrets; dispatchers publish only to their exact bus/source/detail-type set; CI roles cannot pass arbitrary roles; the default bus is native-service only. | NFR-SEC-003/004; IAM negatives and SEC-34 probes (G1, G2) |
| P-20 | **Secrets never travel.** Credential, token and secret values exist only in Secrets Manager or KMS envelopes with class-specific keys and encryption context; they never appear in code, logs, traces, events, DynamoDB, URLs, fixtures or responses. | Per-connection secrets tagged by opaque tenant; masked previews only; break-glass is a separate grant with MFA, TTL, reason, notification and audit; the secret-pattern gate blocks fixtures; browser clients hold tokens and proof keys in memory only and never serialize them to storage; exposure means immediate rotation and revocation of the old credential. | NFR-SEC-006/014; secret gate; log-schema tests; SPA build guard (G1–G9) |
| P-21 | **Irreversible effects are receipted, idempotent, ordered and reconciled.** Publication, OAuth exchange, access reduction, erasure and placement obtain a safety receipt before the effect, carry stable idempotency identity, preserve per-connection order and resolve ambiguity through a ledger, never a blind retry. | API returns `202` after the atomic pending+intent commit; producer and continuation are separate identities; provider retries are disabled for create; timeout yields `uncertain`; zero duplicate publication; operator commands that mutate authority carry an idempotency key, a reason and an explicit human confirmation bound to the exact command, and approval for one action never authorizes another (the current platform's governed-command pattern). | NFR-SEC-013, NFR-REC-008; SLO-PUB-01 (G6) |
| P-22 | **Outbound trust is allowlisted and bounded.** Every external call has an allowlisted host, public unicast resolution, no redirects, bounded timeouts and sizes, and honest client identity; upstream access policy is never bypassed. | EPDK is read-only with no APK identity or dummy certificates; S3-compatible providers pass SSRF, TLS chain, redirect and expiry probes and a production allowlist (ADR-18); a fixed source IP is a Conditional connector VPC, never a default NAT. | NFR-SEC-005/008; hostile endpoint fixtures (G3, G7A) |
| P-31 | **Compliance-first acquisition.** Collecting news is done as a polite, identifiable, policy-respecting client: `robots.txt` is honoured, the `User-Agent` is honest, paywalls and authentication are never bypassed, and an unavailable provider API is an unconfigured connector, not a target for workarounds. Adopted from the current platform's principle 2. | Source policy carries the compliance attributes per source; blocked-source continuity preserves intent and uses only governed, approved channels (current DDD-EDA-023); scraper improvement proposals are governed and never circumvent access control; acquisition fixtures include robots and rate-limit cases. | NFR-CMP-007; SEC-EPDK-001; ADR-9 external-source compliance (G4) |

## 7. AI and model use

| ID | Principle and rationale | Implications | Verified by |
| --- | --- | --- | --- |
| P-23 | **Models are advisory, governed and tenant-local.** A model proposes; deterministic validation and human approval decide. One provider-neutral gateway enforces task and model allowlists, strict schemas, DLP, prompt-injection treatment and call, token, time and spend ceilings. | No shell, browser, filesystem, secret, AWS, migration, catalog, publishing or administrative authority; at most two calls per task with one bounded fallback; no cross-tenant retrieval, cache or training by default; no model call after approval; a bounded model call is never called an "agent". | NFR-CST-005, NFR-CMP-002; AI-001..006 fixtures (G5) |

## 8. Runtime and operations

| ID | Principle and rationale | Implications | Verified by |
| --- | --- | --- | --- |
| P-24 | **Small static binaries, explicit limits, budgets below maxima.** Go on `provided.al2023` for `linux/arm64`, `CGO_ENABLED=0`, `bootstrap` at the ZIP root; clients and immutable configuration initialize once; every function declares memory, timeout, concurrency, storage, tracing and retention; AWS quotas are limits to stay under, not capacity targets. | No mutable request, user, tenant or secret state in globals; timeouts shorter than visibility timeouts; internal budgets (ZIP, payload, item, transaction, message) enforced in CI; Arm versus x86 and memory are benchmark evidence; `provided.al2023` lifecycle is a tracked dependency. | NFR-CAP-001/002, NFR-AVL-009, NFR-MNT-005/007; package gate; Power Tuning (G1, G3) |
| P-25 | **Observable by construction, private by default.** Structured JSON logs with a fixed schema, propagated correlation and causation, bounded-cardinality metrics, sampled traces, and SLOs with owners, missing-data policy and runbooks; forbidden content never enters telemetry. | Tenant IDs are attributes, never metric dimensions; the hostile-parser sandbox has no log channel by design; retention is explicit per environment; every alarm names a runbook; detection of isolation, duplicate-effect and safety failures is fast enough to matter. | NFR-OBS-001..008; readiness gate (G2, G9) |
| P-26 | **Cost is a design input measured per outcome.** Every estimate includes API, WAF, logs, data, messaging, workflow, identity, secrets, backup, network, model, CI and support; fixed-cost features wait for a measured trigger; per-tenant cost is attributed from a usage ledger and never presented as billing truth. | Low/base/peak worksheet at G0 and G9; budgets and circuits that pause non-critical work without discarding accepted authority; avoiding an unneeded NAT gateway outweighs micro-optimizing duration. | NFR-CST-001..005; cost review (G0, G9) |

## 9. Delivery

| ID | Principle and rationale | Implications | Verified by |
| --- | --- | --- | --- |
| P-27 | **Build once, promote hashes, sign everything.** One immutable bundle per protected commit is verified, attested and signed, then promoted unchanged through dev, stage and prod by OIDC-assumed short-lived roles; pull-request jobs hold no production trust. | No rebuild for staging or production; `$LATEST` and mutable tags are never traffic or rollback identities; deployment receipts bind commit, artifacts, templates, approver and outcome; release evidence is never held only in a CI log. | NFR-DEP-001/002, NFR-SEC-010, NFR-OBS-008 (G1, G2, G9) |
| P-28 | **Every change is reversible before it is shipped.** Code rollback and data/event compatibility are designed together; the previous binary reads active data throughout the rollback window; destructive cleanup is a later, separately approved release. | Expand → migrate → contract; additive-first DynamoDB changes with separately observed GSI backfill; safety-contract changes deploy ORG-11 first and old lanes remain until every retention window expires; alias rollback is automatic on alarm, data repair is a domain-owned runbook. | NFR-DEP-003/004/008, NFR-DAT-005; rollback game day (G2, G9) |
| P-29 | **Done means proven.** A work package is done when its boundary, invariants, failure modes, contracts, tests, fitness checks, IaC, traceability, cost, data class, runbooks and rollback rehearsal all exist, and Tenant A/B/Platform fixtures pass. | The definition of done in the project plan is the checklist; a green pull request is not acceptance; gates accept evidence, not merges. | Project plan §8; gate reviews (G1–G9) |
| P-30 | **Documentation is a verified artifact.** Architecture sources, renders, manifests and contracts are checked in CI; generated output is never hand-edited; names follow the canonical vocabulary and status language. | Source-only proposals until the renderer container is pinned; manifest regenerated last in every documentation change; misleading claims (exactly once, HTTP API with WAF, active/active, "agent" for bounded calls) are rejected in review. | NFR-MNT-006/008; `verify_artifacts.py`; hygiene job (G0, G1) |
| P-32 | **Local-first verification.** A clean clone builds and proves the domain, application, contract and adapter layers on a developer machine with no cloud credential; the cloud proves only what emulators cannot (IAM, streams, KMS, CodeDeploy). Adopted from the current platform's principle 1 and adapted to a serverless target. | `make verify-fast` before integration and `make verify` on a clean clone are G1 evidence; DynamoDB Local or testcontainers for adapter tests with documented emulator gaps; deterministic clocks, IDs and fixtures; preview stacks cover the gaps and are part of the merge gate for trusted branches. | NFR-DEP-005, NFR-MNT-002; G1 clean-clone evidence |

## 10. Anti-patterns this set rejects

These are the shortcuts the package has already considered and refused. A pull
request that reintroduces one is closed with a reference to the principle.

| Anti-pattern | Why it is rejected | Principle |
| --- | --- | --- |
| Sentinel or default tenant (`global`, `public`, `platform`, empty) | Hides scope decisions and defeats the analyzer | P-06 |
| Tenant taken from path, header, body or object key | Confused-deputy and IDOR surface | P-07 |
| Claiming isolation from a shared Lambda role or a shared bucket | Infrastructure sharing proves nothing about rows | P-08 |
| Dual-write or second command-accepting writer during migration | Silent divergence, unreconcilable rollback | P-01, P-02 |
| "Exactly once" delivery | Not achievable end to end; hides missing idempotency | P-15 |
| Presigned read capability or generic `PutObject` for untrusted bytes | Reusable capability until expiry; unvalidated bytes served | P-17 |
| Generic receipt router, shared receipt role, body-selected schema | Producer impersonation across lanes | P-21 |
| Provider SDK, AWS SDK or HTTP types in domain packages | Couples invariants to infrastructure; blocks testing | P-12 |
| `utils` / `helpers` / `common` packages | Ownerless code without a contract | P-12 |
| Percentage-complete or date-driven reporting | Measures activity, not risk retired | P-03 |
| Thresholds chosen after seeing results | Invalidates the evidence | P-04 |
| Model output invoking a mutation or approval | Untrusted proposal treated as authority | P-23 |
| NAT gateway, provisioned concurrency or multi-Region "just in case" | Fixed cost without a measured trigger | P-26 |
| Rebuilding artifacts per environment; `$LATEST` as traffic identity | Breaks provenance and rollback | P-27 |
| Hand-edited rendered diagrams or unpinned renderers | Unverifiable documentation | P-30 |
| Bypassing `robots.txt`, paywalls or authentication to reach a source; imitating another client | Non-compliant collection; upstream policy evasion | P-31, P-22 |
| Tests that only pass against a live cloud account | Unreviewable, slow, credential-dependent verification | P-32 |

## 11. Principle-to-requirement map

| Principle | Package requirements it protects |
| --- | --- |
| P-01, P-02 | MIG-001..003, DR-001, TEN-010 |
| P-03, P-04, P-05 | USR-DOC-001, USR-PLAN-001, COST-001, all gate criteria |
| P-06, P-07, P-08 | TEN-001..004, TEN-009, SEC-003 |
| P-09 | TEN-005, TEN-008, SLO-TEN-01 |
| P-10 | TEN-006, TEN-007, OPS-002 |
| P-11, P-12, P-13, P-14 | DDD-001..004, USR-FN-001, EVT-002, EVT-003 |
| P-15, P-16 | DATA-001, DATA-002, DATA-004, EVT-001, EVT-004 |
| P-17 | DATA-003, SEC-OBJ-001, MEDIA-001..008 (after WP-0.0) |
| P-18 | DR-001, OPS-002, SLO-REC-01 |
| P-19, P-20 | SEC-001, SEC-004, SEC-EVT-001 |
| P-21 | SEC-PUB-001, SLO-PUB-01 |
| P-22 | SEC-EPDK-001, MEDIA-005 (after WP-0.0) |
| P-23 | AI-001..006 |
| P-24, P-25, P-26 | USR-RUN-001/002, USR-PACK-001, USR-TIME-001, USR-OBS-001, QUOTA-001..003, COST-003/005, TEN-008 |
| P-27, P-28, P-29, P-30 | CICD-001..004, USR-DEP-001, USR-DOC-001 |
| P-31 | SEC-EPDK-001, ADR-9, NFR-CMP-007 |
| P-32 | USR-PACK-001, USR-RUN-001, G1 clean-clone criterion, NFR-DEP-005 |

## 12. Relationship to the current platform's principles

The current platform's seven engineering principles remain in force for the
Node/MongoDB runtime while it is authoritative. The mapping below keeps the two
sets consistent so that a reviewer moving between repositories applies the same
rules.

| Current platform principle | Target principles | Delta |
| --- | --- | --- |
| 1. Local-first by default | P-32, P-24 | Emulator gaps are covered by ephemeral preview stacks; there is no local equivalent of IAM or CodeDeploy |
| 2. Compliance-first collection | P-31, P-22 | Same rules; source policy becomes a tenant- or platform-scoped aggregate |
| 3. Resilience and recovery | P-15, P-18, P-21 | Retries are bounded and idempotent; irreversible effects are receipted before the effect |
| 4. Observability and auditability | P-25, P-20, P-03 | Run logs and dashboards become structured JSON logs, EMF metrics, traces and gate evidence; MongoDB-persisted run logs become the workflow table plus audit ledgers |
| 5. Reproducible delivery | P-27, P-28, P-30 | Multi-arch images by digest become signed Arm ZIP bundles promoted by hash; the same build-once, admission-gated, receipt-retaining pattern |
| 6. Domain ownership and integration | P-01, P-11, P-12, P-14, P-15 | Same DDD/hexagonal rules; adds explicit `DataScope` and one-writer authority bindings |
| 7. Development guardrail: secrets recipe | P-20 and development plan §7.8 | The runtime secret API is replaced by Secrets Manager with workload identity |

## 13. Automated verification

Every principle is enforced by at least one command that a developer can run
locally and that CI runs on every pull request, mirroring the current
platform's `verify_principles.mjs` practice.

| Command | Principles it enforces |
| --- | --- |
| `make verify-fast` (format, vet, unit, `archcheck`, `repocheck`) | P-11, P-12, P-13, P-06 (static scope rules), P-30 (link and ID hygiene), P-32 |
| `tools/archcheck` | P-06, P-11, P-12, P-13, P-16 (key and index rules), P-17 (adapter placement) |
| `tools/tracecheck` | P-03, P-13, P-14, P-29 |
| `tools/repocheck` | P-20 (secret literals), P-30 (naming, status vocabulary, links), P-05 (ADR references) |
| Contract-compatibility job | P-14, P-28 |
| Tenant-isolation job and fixtures | P-06, P-07, P-08, P-09 |
| Fault and safety fixtures | P-15, P-21, P-18 |
| Security-scan job and IaC policy | P-19, P-20, P-22, P-24, P-27 |
| Object-validation gate | P-17 |
| Acquisition compliance fixtures | P-31 |
| Model gateway fixtures and eval corpus | P-23 |
| Skew, drill and game-day evidence (staging, scheduled assurance) | P-09, P-10, P-18, P-25, P-26 |
| `python3 scripts/verify_artifacts.py`, `scripts/verify_rendered_diagrams.sh` | P-30 |
| SPA build (`tsc --noEmit`, `vitest`, DOM XSS sink guard) | P-17 (no inline tenant content), P-20 (memory-only tokens) |
| Gate reviews against recorded thresholds | P-01, P-02, P-03, P-04, P-29 |

## 14. Amendment

A principle changes through the same pull-request path as an ADR: state the
principle, the conflict, the evidence, the affected requirements and NFR rows,
and the fitness rule or fixture that will enforce the new form. The last
reviewed date and the traceability register are updated in the same change.
