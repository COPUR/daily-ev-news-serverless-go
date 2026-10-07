# Non-Functional Requirements

Status: Proposed quality-attribute register for the solutionized target; every
numeric target is a hypothesis until it is recorded before benchmarking (WP-0.2,
WP-0.4) and measured by the named gate

Last reviewed: 2026-10-07

This register consolidates the quality attributes that the package already
states across the solution, security/reliability, Pool, CI/CD and Media
documents, adds proposed targets where those documents name an attribute
without a number, and harmonizes measurement conventions with the current
platform's observability architecture and engineering principles
(`daily-ev-news-agent`) where the target architecture allows. It complements [Requirements traceability](REQUIREMENTS_TRACEABILITY.md),
which remains the register of record for functional and architectural
requirements; NFR rows reference those IDs rather than duplicating them. The
[Architecture principles](ARCHITECTURE_PRINCIPLES.md) explain why these targets
exist; the [Development plan](DEVELOPMENT_PLAN.md) explains how they are tested.

## 1. Conventions

- IDs use `NFR-<AREA>-nnn`. Areas: AVL availability and latency, CAP capacity
  and limits, TEN tenant isolation and fairness, SEC security, DAT data
  integrity, REC recoverability, OBS observability and operability, DEP
  deployability and change safety, MNT maintainability, CST cost, CMP
  compliance and privacy, MED Media and Documents.
- **Status** is one of: `Stated` (the target already appears in a package
  document with the same value), `Proposed` (a new hypothesis introduced here
  to close a gap; must be confirmed or replaced at G0), `Decision pending`
  (depends on a named ADR or a G0 threshold).
- **Owner** is a role from the project RACI; named people are assigned in
  WP-0.3. A row without a named owner blocks G0.
- Thresholds are recorded before the benchmark or drill that measures them.
  Choosing a threshold after seeing results invalidates the evidence.
- Error budgets never waive security, isolation, data-corruption, duplicate
  publication or audit requirements.
- Missing data on an expected continuous signal is a breach; missing data on a
  truly idle signal is non-breaching only when a heartbeat or synthetic proves
  collection health.
- Every target is measured on production-shaped fixtures with at least Tenant A,
  Tenant B and Platform scope; uniform load is insufficient.

## 2. Availability, latency and experience (AVL)

| ID | Requirement | Target | Measurement / verification | Gate | Owner | Status | Source |
| --- | --- | --- | --- | --- | --- | --- | --- |
| NFR-AVL-001 | Synchronous API availability | ≥99.5% eligible requests succeed, rolling 30 days (error budget 3 h 36 min); health and readiness routes excluded from the SLI; multi-window burn-rate alerts at 14.4× (5 min and 1 h) and 6× (30 min and 6 h) with low-traffic guards | SLO-API-01 error-budget report plus synthetics; alert rules in IaC | G3, G9 | API owner | Stated (target) / Proposed (alerting harmonized with the current platform) | Security §10; Solution §2; current platform observability architecture |
| NFR-AVL-002 | Query/read latency | p95 integration latency <2 s per 5-minute window and 30-day report | SLO-API-02 on production-shaped load | G3 | API owner | Stated | Security §10 |
| NFR-AVL-003 | Command acceptance latency | p95 <500 ms to durable acceptance (`202`) | SLO-CMD-01 from API and transaction traces | G2, G3 | Workflow owner | Stated | Security §10 |
| NFR-AVL-004 | Pipeline outcome | ≥99% of bounded runs reach `completed` or explicit failure within 15 minutes | SLO-PIPE-01 run ledger and queue-age test | G4, G5 | Workflow owner | Stated | Security §10 |
| NFR-AVL-005 | Outbox freshness | p95 pending age <60 s; oldest pending <5 minutes | SLO-EVT-01; failure and recovery drill | G2 | Event platform owner | Stated | Security §10 |
| NFR-AVL-006 | Queue dwell | Oldest eligible message <2 minutes in business-as-usual; workload-specific drain target under replay | SLO-Q-01; drain test with peak plus retry/replay traffic | G2, G9 | Consumer owner | Stated | Security §10, §15 |
| NFR-AVL-007 | Progress freshness | p95 notification lag <5 s when WebSocket is enabled; polling/status path passes independently | SLO-PROG-01; reconnect and load test | G2 | Experience owner | Stated | Security §10; UX-001 |
| NFR-AVL-008 | Asynchronous by design | Any operation that calls a provider, waits on a receipt or exceeds the command budget returns `202` with a status resource; no synchronous wait on Q-31, providers or scans | Contract tests; API timeout ≤10 s asserted in IaC | G1, G2 | API owner | Stated | Package canonical decisions; Security §15 |
| NFR-AVL-009 | Cold start | p99 init-plus-first-invoke ≤1 s for API functions at the selected memory on `arm64`; provisioned concurrency only on an alias and only if this is breached | WP-0.5 and WP-3.4 benchmark; Lambda Power Tuning | G0, G3 | Platform owner | Proposed | Solution §9 (attribute stated, no number) |
| NFR-AVL-010 | Server error rate | 5xx ≤0.5% of non-health eligible requests per 5-minute window before alarm; sustained breach consumes the NFR-AVL-001 budget through the burn-rate alerts | Alarm catalogue; synthetic canaries | G2 | API owner | Proposed | Derived from NFR-AVL-001 |
| NFR-AVL-011 | Read-model freshness | p95 fact-to-projection visibility ≤2 minutes; freshness metadata returned to the UI on every projection read | Projection lag metric; contract test for freshness field | G3 | Read-model owner | Proposed | WP-3.3 (freshness metadata stated, no number) |
| NFR-AVL-012 | Degradation behaviour | Provider, model or safety-path outage produces a deterministic failure or fenced state, never a partial approval, duplicate effect or silent drop; reads continue to serve | Fault injection per dependency | G2, G5, G6 | Domain owners | Stated | Security §8, §9; Pool §9 |

## 3. Capacity, scalability and limits (CAP)

| ID | Requirement | Target | Measurement / verification | Gate | Owner | Status | Source |
| --- | --- | --- | --- | --- | --- | --- | --- |
| NFR-CAP-001 | Internal budgets below AWS maxima | Lambda timeout default ≤180 s (named exceptions FN-WRK-19/21/23/24 only, always ≤900 s); ZIP ≤25 MB; API body and payload DTO ≤256 KiB; DynamoDB item ≤256 KiB; generic transaction ≤50 actions / 2 MiB; SQS and event contracts ≤64 KiB or S3 reference | IaC assertions, contract size tests, package gate | G1, G2 | Platform owner | Stated | Security §15 |
| NFR-CAP-002 | Headroom and quota discipline | ≥30% headroom on concurrency, throttle and quota at expected peak; quota-increase work opens when expected or replay peak exceeds 70% of an adjustable quota; non-adjustable limits change the design | Dated quota snapshot in release evidence; alarms before quota | G1, G9 | Platform owner | Stated | Security §15; QUOTA-003 |
| NFR-CAP-003 | Peak and replay design factor | Sustain 3× the measured p99 daily request peak, and drain a replay burst equal to one full day of accepted backlog within 60 minutes, without breaching NFR-AVL-005/006 | Staging load and replay test against WP-0.2 distributions | G2, G9 | Platform owner | Proposed | WP-0.2 (distributions stated, factor not) |
| NFR-CAP-004 | Worker concurrency caps | Maximum concurrency below table partition, provider rate and cost limits; publication concurrency deliberately low; per-Q-26-lane maxima sum within FN-WRK-23 reserved concurrency | IaC assertions; skew and flood tests | G2, G6 | Consumer owners | Stated | Security §15; CI/CD §3.7 |
| NFR-CAP-005 | Untrusted-object budgets | Candidate ≤256 MiB, expanded archive ≤1 GiB, ≤10,000 files, depth ≤20; sandbox ≤5 minutes, copy ≤60 s; scan p99 plus Q-29 retry below the validation deadline; over-budget rejected before upload | Activation preflight per object-owning context | G2, G5–G7, G7A | Security owner | Stated | Security §15; Pool §7 |
| NFR-CAP-006 | Tenant cardinality per cell | Design one cell for up to 500 active tenants and 2,000 total (trial, suspended, offboarding included) before a cell-sizing review; `PER_TENANT` environment forecast keeps ≥30% headroom under 2,500 environments per 1,000 configured concurrency | WP-0.2 tenant population; G0 cell-sizing record; FN-WRK-21 preflight | G0, G9 | Tenant platform owner | Proposed | Pool §1; Security §15 (limits stated, cell target not) |
| NFR-CAP-007 | Data growth and skew | 24-month per-tenant, per-context item and byte projection from WP-0.2; hot-key and partition tests at 10× the top-tenant share | Key/load plan; skew test | G2, G9 | Data owner | Proposed | DATA-004 (test stated, horizon not) |
| NFR-CAP-008 | Workflow bounds | Step Functions Standard workflows ≤2,000 transitions with explicit task/execution timeouts and heartbeats; no indefinite approval wait | Workflow tests; IaC assertions | G2 | Workflow owner | Stated | Security §15 |
| NFR-CAP-010 | Article reading bounds | A reading's script is at most 12,000 bytes, a rendering at most 96 MiB of one declared media type, an article holds at most 20 readings, one synthesis call has a 180 s deadline, speed is 500–2,000 per mille, and the local adapter pauses for 30 s after 3 consecutive failures; each exceeded bound is a refusal, never a truncation | Domain bound tests; adapter deadline, size and pause tests; listing bounded without a cursor | G1 | Domain architecture owner | Proposed | ADR-0034 decision 11, recorded before any measurement (P-04) |
| NFR-CAP-009 | Page and result-set bounds | Every list operation bounds `limit` to 1–100 and returns an opaque signed cursor; an unbounded list, an unsigned or caller-forgeable cursor, and a caller-chosen page size above the maximum are each a violation | Contract test per list operation; route-catalogue rule in `repocheck` once one operation inventory exists on `main` | G1, G2 | Domain architecture owner | Proposed | WP-0.3 intake; the API conventions specify the limit but nothing makes exceeding it a violation, and NFR-CAP-001 bounds bytes, never records |

## 4. Tenant isolation and fairness (TEN)

| ID | Requirement | Target | Measurement / verification | Gate | Owner | Status | Source |
| --- | --- | --- | --- | --- | --- | --- | --- |
| NFR-TEN-001 | Cross-tenant isolation | Zero confirmed cross-tenant disclosures or mutations; any occurrence is a security incident and release blocker, never a test flake | SLO-ISO-01; paired Tenant A/B/Platform property, contract, IAM, object, cache and replay tests | G1–G9 | Security and domain owners | Stated | Security §10; TEN-009 |
| NFR-TEN-002 | Quiet-tenant impact | While one tenant runs at 10× its entitlement across API, queues, DynamoDB and model budgets, conforming tenants stay within NFR-AVL-002/003/006 with ≤20% p95 degradation and no error-rate increase | SLO-TEN-01 skew test in staging; G0 records the numeric objective | G0, G2, G9 | Tenant platform owner | Proposed | Pool §1; Security §10 (objective stated, numbers not) |
| NFR-TEN-003 | Scope everywhere | Every tenant-facing key, GSI partition, object key, cache key, event, idempotency claim, model task and usage record carries `DataScope`; tenant-facing table scans are impossible | Analyzer, key fixtures, IAM negatives | G1, G2 | Domain architecture owner | Stated | TEN-003; Pool §3 |
| NFR-TEN-004 | Authorization staleness | Membership removal, suspension or entitlement reduction blocks new commands within 5 minutes; token lifetime and any authorization cache are bounded accordingly; mutable decisions are never cached globally | Contract and admission tests with clock control | G2 | Tenant platform owner | Proposed | Pool §5 (window stated as "approved maximum", value not) |
| NFR-TEN-005 | Hard admission | Per-tenant reservations for requests, accepted backlog, in-flight work, imports, bytes, connector calls, model tokens/spend and publication attempts, combined with cell ceilings; refusal is explicit and audited; API usage plans are shaping only | DATA-12 reservation tests; skew test | G2, G9 | Tenant platform owner | Stated | Security §15; TEN-005 |
| NFR-TEN-006 | Lifecycle guarantees | Suspension blocks new commands and external effects while preserving evidence; offboarding produces an export and an independently verified erasure proof; `TenantId` is never reused; one tenant can be restored from a whole-table backup | Lifecycle drills; RES-TEN-001 verification | G2, G7, G9 | Tenant platform owner | Stated | Pool §10; TEN-007 |
| NFR-TEN-007 | Single-tenant lifecycle time | Export completes ≤24 hours and erasure verification ≤72 hours after the offboarding fence for a tenant at the measured p95 data volume; single-tenant restore ≤8 hours | Production-shaped drill; WP-0.2 recovery dimensions | G9 | Tenant platform owner | Proposed | Pool §1 recovery evidence (dimension stated, target not) |
| NFR-TEN-008 | Placement portability | Pool-to-cell/silo movement preserves `TenantId` and every contract, moves no foreign tenant, and has numeric triggers approved at G0 | Two-cell drill or tabletop rehearsal | G8, G9 | Platform owner | Stated | TEN-010; Pool §12 |

## 5. Security (SEC)

| ID | Requirement | Target | Measurement / verification | Gate | Owner | Status | Source |
| --- | --- | --- | --- | --- | --- | --- | --- |
| NFR-SEC-001 | Identity model | Tenant-bound business tokens carry server-controlled `tenant_id`, membership version, placement and `recovery_auth_epoch`; bootstrap tokens carry only `ActorContext`; passkeys/MFA per the identity ADR; users cannot edit claims; the identity ADR (ADR-6) decides provider continuity with the current SPA contract (Keycloak OAuth 2.1 + PKCE, DPoP sender-constrained tokens, tokens and DPoP keys held in memory only) and either preserves token binding or records why bearer tokens are accepted | Identity fixtures; forged/stale/wrong-class token denial; replay of a token without its proof | G0 (ADR-6), G2 | Security owner | Stated / Decision pending (binding model) | Pool §5; TEN-002; current platform README and RUNBOOK |
| NFR-SEC-002 | Token lifetimes | Business access token ≤60 minutes; refresh and session policy per the identity ADR; revocation effective within the NFR-TEN-004 window | Token configuration assertions; revocation tests | G2 | Security owner | Proposed | Pool §5 (bounded lifetime stated, value not) |
| NFR-SEC-003 | Least privilege | One execution role per deployable; no role crosses context tables, secrets, queues or KMS keys; denial proven by policy simulation **and** real temporary credentials | IAM negative tests in sandbox | G1, G2 | Platform owner | Stated | Security §5 |
| NFR-SEC-004 | Encryption at rest | Customer-managed KMS keys separated by class (application data, token envelopes, logs/audit, release artifacts, Media credential envelopes); every EventBridge SQS target and DLQ under an allowlisted CMK | IaC policy checks; SEC-34 delivery probe | G1, G2 | Security owner | Stated | Security §5; SEC-EVT-001 |
| NFR-SEC-005 | Encryption in transit | TLS 1.2 minimum and 1.3 preferred on every edge and outbound call; full chain validation; no custom CA without an ADR; HTTPS only | Connector fixtures; WAF/API configuration assertions | G2, G3 | Security owner | Proposed | Security §7 (HTTPS and chain stated, version floor not) |
| NFR-SEC-006 | Secret hygiene | Zero credential, token or secret values in code, logs, traces, events, DynamoDB, URLs, fixtures or responses; masked previews show at most the last four characters of an access key ID; any exposure triggers immediate rotation, revocation of the old credential and confirmation that dependents recovered | Secret-pattern gate; log-schema tests; rotation drill | G1–G9 | Security owner | Stated | Security §6, §11; Media §5.2; current platform secrets recipe |
| NFR-SEC-007 | Edge protection | Regional REST API behind AWS WAF plus a separate Cognito user-pool WAF; size, rate and false-positive rules tested; API body ≤256 KiB | WAF association and rule tests | G2 | Platform owner | Stated | SEC-002; Security §3 |
| NFR-SEC-008 | Outbound egress | Allowlisted hosts; public unicast addresses only; no redirects; bounded connect/header/body/total timeouts and sizes; pinned resolution against rebinding; never APK identity, dummy certificates or upstream policy bypass | Hostile endpoint fixtures | G3, G7A | Security owner | Stated | SEC-EPDK-001; Media §5.3 |
| NFR-SEC-009 | Untrusted objects and capabilities | Uploads land in quarantine and are served only after an independent malware verdict and `PER_TENANT` sandbox validation; upload capabilities are exact-part, checksum-bound and expire ≤15 minutes; a read capability exists only where ADR-17 permits and expires ≤5 minutes | Object gate rerun per context; capability replay tests | G2, G7A | Security owner | Stated (model) / Proposed (TTL values) | Pool §7; SEC-OBJ-001; Media §5.1 |
| NFR-SEC-010 | Supply chain | Exact commit SHAs for actions, checksums for tools, exact module versions; SBOM and provenance per bundle; AWS Signer for production ZIPs; OIDC only, no long-lived AWS keys; release admission blocks on any HIGH or CRITICAL finding in the bundle's modules or SBOM unless a reviewed exception with an expiry exists | Release gate; OIDC negative tests; blocked-release fixture | G1, G2 | SRE owner | Stated / Proposed (blocking policy harmonized with the current platform's PLAT-009) | CI/CD §1, §3.5, §5; current platform release workflow |
| NFR-SEC-011 | Vulnerability response | Critical findings fixed or mitigated ≤7 days, high ≤30 days; every exception has an owner and an expiry | Scheduled assurance report | G2, G9 | Security owner | Proposed | CI/CD §3.5 (exceptions expire stated, service levels not) |
| NFR-SEC-012 | Auditability | Every authority-changing command, credential use, operator action on a tenant and break-glass event produces an immutable audit record with actor, target scope, reason and outcome; retention per policy | Audit-record schema tests | G2, G7A | Security owner | Stated | Security §4; Media §5.2 |
| NFR-SEC-013 | Irreversible external effects | Receipt before effect; idempotent, ordered per connection; timeout yields `uncertain` and reconciliation, never a blind retry; zero duplicate publications | SLO-PUB-01; injected duplicate/crash/timeout | G6 | Publishing owner | Stated | SEC-PUB-001 |
| NFR-SEC-014 | Break-glass | Separate client and grant, MFA, short TTL, reason and change reference, notification, immutable audit; access to a tenant credential additionally notifies the tenant administrator | Break-glass drill | G2, G7A | Security owner | Stated | Pool §5; Media §5.2 |
| NFR-SEC-015 | Local model adapters are development-only | A model adapter that calls a developer-hosted endpoint is off unless its endpoint is named exactly, refuses any host that is not loopback, follows no redirect, bounds its deadline and response, sends no tenant or subject identifier, and is read by no deployable's configuration | Adapter construction tests (non-loopback refused, redirect refused, oversized response refused); deployed-configuration denial test G5 | G1, G5 | Security owner | Proposed | ADR-0029; ADR-0034 decision 5; AI-002, AI-05 |

## 6. Data integrity and consistency (DAT)

| ID | Requirement | Target | Measurement / verification | Gate | Owner | Status | Source |
| --- | --- | --- | --- | --- | --- | --- | --- |
| NFR-DAT-001 | Single authority | Exactly one writer per tenant/platform scope, context and epoch; shadow stores are non-authoritative until a signed switch | Authority-binding tests; migration reconciliation | G2, G8 | Data owner | Stated | MIG-001; Pool §3 |
| NFR-DAT-002 | Atomic intent | Aggregate state and outbox intent commit in one local transaction; every mutating consumer commits a durable inbox claim with its effect; duplicate, crash-before-ack, crash-after-effect and replay produce exactly one authoritative effect | Fault tests per consumer | G2 | Domain owners | Stated | DATA-001/002 |
| NFR-DAT-003 | Delivery semantics | At least once, never claimed exactly once; every contract carries idempotency identity; consumers tolerate duplicates and reordering | Event tests | G2 | Event platform owner | Stated | EVT-001 |
| NFR-DAT-004 | Content integrity | Large or immutable bodies are referenced by exact S3 version and content hash; declared and observed size/hash/MIME agree or the item is explicitly `hash_unverified`/`rejected` | Object and Media verification tests | G2, G7A | Domain owners | Stated | DATA-003; Media §6 |
| NFR-DAT-005 | Version compatibility | Current and rollback binaries read every active persisted item and event version throughout the release window; migrators have golden fixtures | Migrator fixtures; rollback rehearsal | G2, G8 | Data owner | Stated | Domain §14; CI/CD §8 |
| NFR-DAT-006 | Retention and deletion | Retention and deletion follow data class and domain decision; TTL is never the sole legal deletion mechanism; versioned buckets are erased including every version and delete marker | Erasure verifier; retention policy tests | G7, G9 | Data owner | Stated | Security §2, §14 |
| NFR-DAT-007 | Reconciliation | Migration cohorts reconcile counts, hashes and references to zero unexplained difference before an authority switch; Media ledger versus storage shows zero unexplained drift per run | Migration fixtures; SLO-MEDIA-04 | G8, G7A | Data owner | Stated | MIG-001; Media §15 |

## 7. Recoverability (REC)

Targets are proposals until measured by drills at representative volume; AWS
snapshot schedules and export windows are not application guarantees.

| ID | Requirement | Target | Measurement / verification | Gate | Owner | Status | Source |
| --- | --- | --- | --- | --- | --- | --- | --- |
| NFR-REC-001 | R0A recovery | Logical-corruption RPO ≤5 minutes, RTO ≤4 hours for protected pending state, every activated safety/command/fact lane and effect checkpoints, source account available | PITR restore drill with bidirectional reconciliation | G2, G9 | Data and SRE owners | Stated | Security §14 |
| NFR-REC-002 | R0B recovery | Off-account recovery-point age ≤4 hours, RTO ≤8 hours; serving remains disabled until identity, safety and provider proof | ORG-11 destination restore drill | G9 | Data and SRE owners | Stated | Security §14 |
| NFR-REC-003 | R1 recovery | RPO ≤5 minutes, RTO ≤4 hours for usage reservations, publication ledgers, connection state and command audit | Restore and reconcile drill | G9 | Data owner | Stated | Security §14 |
| NFR-REC-004 | R2 recovery | RPO ≤15 minutes, RTO ≤8 hours for acquisition, content, newsletter, CPO and catalog authorities | Restore drill | G9 | Data owner | Stated | Security §14 |
| NFR-REC-005 | R3 recovery | Read models, connections and caches rebuilt from source facts within 8 hours or the product SLO | Projection rebuild test | G2, G9 | Read-model owner | Stated | Security §14 |
| NFR-REC-006 | Drill success | 100% of scheduled restore drills succeed; quarterly production-shaped whole-cell and single-tenant restore, erasure-ledger and placement rehearsal | SLO-REC-01; scheduled assurance | G2, G9 | Data and SRE owners | Stated | Security §10; CI/CD §12 |
| NFR-REC-007 | Fence before restore | The former writer is provably fenced and a new authority epoch signed before any replacement serves; if fencing cannot be proven, RTO is extended rather than risking split brain | Restore runbook drill | G8, G9 | SRE owner | Stated | Security §14 |
| NFR-REC-008 | Safety-receipt invariant | No protected action (bootstrap, holding registration, fence, security negative, external effect, placement, erasure) proceeds without its SEC-32 receipt; safety-path outage fails closed | Crash injection at every edge | G2, G6 | Security owner | Stated | Security §14; ADR-14 |
| NFR-REC-009 | Identity continuity | SEC-33 identity-DR decision approved at G0; until the selected path proves issuer, subject linkage, M2M and passkey/MFA recovery, a restored data plane stays non-serving | Identity DR drill | G0, G9 | Security owner | Decision pending | Security §14; DR-001 |

## 8. Observability and operability (OBS)

| ID | Requirement | Target | Measurement / verification | Gate | Owner | Status | Source |
| --- | --- | --- | --- | --- | --- | --- | --- |
| NFR-OBS-001 | Log schema | Structured JSON with the required field set (timestamp, level, service, boundedContext, function, functionVersion, coldStart, requestId, correlationId, causationId, command/event ID, operation, outcome, durationMs, errorCode; opaque tenantId, cellId, scope kind and epochs for tenant work); forbidden content never logged; FN-WRK-21 has no application log channel | Log-schema and privacy fixtures | G1, G2 | Platform owner | Stated | Security §11 |
| NFR-OBS-002 | Correlation and tracing | Correlation and causation IDs propagate API → command → event → worker → effect; new Go instrumentation uses OpenTelemetry/ADOT | Trace propagation tests | G1, G3 | Platform owner | Stated | Security §11 |
| NFR-OBS-003 | Metric cardinality | No unbounded custom-metric dimension; only bounded server-owned label values (method, normalized route template, status, `status`/`trigger`/`kind`/`stage`/`outcome`/`source_type`/`result`/`language`), unknown input collapsed to `unknown` or `other`; tenant IDs, URLs, user IDs, request IDs, model names and coordinates are log/trace attributes only; attribution via the scoped usage ledger | Telemetry policy gate | G2 | Platform owner | Stated | Security §11; TEN-008; current platform cardinality policy |
| NFR-OBS-004 | Retention | Application logs 7/14/30 days (dev/stage/prod); API, WAF and security logs 14/30/90 days plus archive; traces sampled by cost and privacy decision; explicit in IaC | IaC assertions | G1 | Platform owner | Stated | Security §11 |
| NFR-OBS-005 | SLO and alarm completeness | Every SLO has a formula, dashboard, owner, missing-data policy and runbook; every alarm names its runbook and escalation; alarm delivery is tested | Readiness gate review | G2, G9 | SRE owner | Stated | Security §10, §16; OPS-001 |
| NFR-OBS-006 | Detection latency | Isolation violations, duplicate publications, credential exposure, safety-path failures and connection probe failures alarm within 5 minutes of occurrence | Alarm injection tests | G2, G7A | SRE owner | Proposed (generalized from SLO-MEDIA-05) | Media §15; Security §12 |
| NFR-OBS-007 | Incident response | P1 acknowledged ≤15 minutes and runbook started ≤30 minutes by the on-call roster; every incident has a signed evidence record; an incident is resolved only when the triggering SLI stays below threshold for its full evaluation window and every delayed outbox item is dispatched or every dead letter has an audited outcome; alerts are never cleared by broadening trust boundaries (CORS, scopes, origins, proxy CIDRs) and tokens or proofs are never copied into tickets | Escalation drill; runbook review | G9 | SRE owner | Proposed (service levels) / Stated (resolution and handling rules from the current platform runbook) | Security §1; current platform RUNBOOK |
| NFR-OBS-008 | Deployment evidence | A signed deployment receipt reconstructs commit, artifacts, templates, approver, target, versions, alarms, tests and outcome without any mutable tag; receipts and verification output are retained ≥90 days and, in production, for the audit retention period | Receipt schema test; retention policy | G2 | SRE owner | Stated | CI/CD §7, §11, §13; current platform release workflow |
| NFR-OBS-009 | Health and readiness endpoints | `/health` and `/ready` are public, status-only and expose no dependency detail; readiness fails closed on a live authority or delivery failure; verbose health and metrics require an operations scope; probe traffic is excluded from availability and latency SLIs | Contract tests; SLI exclusion test | G1, G2 | API owner | Proposed (harmonized with the current platform) | Current platform RUNBOOK and observability architecture; NFR-AVL-001 |

## 9. Deployability and change safety (DEP)

| ID | Requirement | Target | Measurement / verification | Gate | Owner | Status | Source |
| --- | --- | --- | --- | --- | --- | --- | --- |
| NFR-DEP-001 | Build once and admit strictly | One bundle per protected commit; identical ZIP, template, contract and SBOM hashes promoted dev → stage → prod; pull-request jobs hold no production trust; release admission requires the commit to equal the protected `main` tip and verifies the effective branch rules, failing closed if absent; an existing release locator is never overwritten | Manifest comparison across environments; admission negative tests | G1, G2 | SRE owner | Stated / Proposed (rule verification harmonized with the current platform) | CI/CD §1, §5; current platform release workflow |
| NFR-DEP-002 | Progressive delivery | Immutable Lambda versions behind a `live` alias; canary 10% for 5 minutes where volume is statistically useful, synthetic pre/post hooks with a longer window otherwise; alarms or hook failure route traffic back automatically | Forced canary failure test | G1, G2, G9 | SRE owner | Stated | CI/CD §7, §9 |
| NFR-DEP-003 | Rollback time | Alias rollback to the recorded prior version, with health and invariant verification, completes ≤15 minutes from decision | Rollback game day | G2, G9 | SRE owner | Proposed | CI/CD §9 (mechanism stated, time not) |
| NFR-DEP-004 | Rollback compatibility | The previous binary reads all active data and events throughout the rollback window; destructive cleanup ships only in a later approved release with reconciliation evidence | Compatibility tests; rehearsal | G2, G8 | Data owner | Stated | CI/CD §8; MIG-002 |
| NFR-DEP-005 | Verification determinism and time | Pull-request verification uses deterministic clocks, IDs and fixtures with no live production call and completes ≤20 minutes wall time for the standard job DAG | CI metrics | G1 | SRE owner | Proposed | CI/CD §3 (determinism stated, time not) |
| NFR-DEP-006 | Ephemeral environments | Preview stacks carry a TTL and are removed automatically; a leaked stack opens an incident and cost issue | Teardown workflow evidence | G1 | Platform owner | Stated | CI/CD §4 |
| NFR-DEP-007 | Infrastructure change safety | Reviewed change sets; retain/replace policies on stateful resources; drift, routing, IAM, alarms and mappings verified before any traffic decision; `UPDATE_ROLLBACK_FAILED` handled by a protected runbook | Injected stack failure test | G2 | Platform owner | Stated | CI/CD §10; CICD-004 |
| NFR-DEP-008 | Additive change | Data and contract changes follow expand → migrate → contract with overlap windows; producers deploy before consumers only when consumers tolerate the additive schema | Contract compatibility gate | G1, G2 | Domain architecture owner | Stated | CI/CD §8; Domain §14 |

## 10. Maintainability and code quality (MNT)

| ID | Requirement | Target | Measurement / verification | Gate | Owner | Status | Source |
| --- | --- | --- | --- | --- | --- | --- | --- |
| NFR-MNT-001 | Architecture fitness | Zero violations of import rules, package cycles, context isolation, deployable-to-BOM mapping and scope-first ports | Repository analyzer in CI | G1 | Domain architecture owner | Stated | Domain §9; CI/CD §3.3 |
| NFR-MNT-002 | Test coverage | Domain packages ≥85% and application packages ≥75% line coverage per package; adapters covered by contract and cloud integration suites rather than a line target | Coverage gate in CI | G1 | Engineering lead | Proposed | CI/CD §3.2 (per-package gates stated, values not) |
| NFR-MNT-003 | Traceability | Every deployable, table, queue, event, API, role and alarm maps to a BOM ID, IaC unit and requirement; the `tracecheck` command fails otherwise | tracecheck in CI | G1 | Domain architecture owner | Stated | Traceability §8 |
| NFR-MNT-004 | Dependency policy | Exact versions only; admission requires owner, license, vulnerability status, update cadence, binary-size and cold-start impact and a reason the standard library is insufficient; no AWS SDK v1 | Dependency review; SBOM | G1 | Engineering lead | Stated | BOM §10 |
| NFR-MNT-005 | Toolchain currency | Supported stable Go release pinned in `go.mod`; a `provided.al2023` replacement item is owned before 2029-06-30 (deprecation), 2029-07-31 (create block) and 2029-08-31 (update block) | Scheduled lifecycle check | G1, ongoing | Platform owner | Stated | Solution §9; ADR-11 |
| NFR-MNT-006 | Documentation parity | Architecture sources, renders, manifest and contract files are verified in CI; generated output never hand-edited | `verify_artifacts.py`, contract drift check | G1 | Architecture owner | Stated | AGENTS.md; CI/CD §3 |
| NFR-MNT-007 | Binary budget | Every ZIP ≤25 MB (stated); API and dispatcher functions target ≤15 MB compressed to protect cold start | Package gate | G1 | Platform owner | Stated / Proposed (15 MB) | Security §15 |
| NFR-MNT-008 | Conventions | Package, deployable, resource, command and event names follow `NAMING_AND_GUARDRAILS.md`; no `utils`, `helpers`, `common`, `models` or `services` dumping grounds | Analyzer and review | G1 | Engineering lead | Stated | Naming and guardrails |
| NFR-MNT-009 | Route and operation coverage | Every `/v1` route resolves to exactly one operation in the generated inventory and one OpenAPI path entry; a route with no operation, an operation with no route and a duplicate mapping each fail the check | Route-catalogue coverage rule in `repocheck` against the generated inventory | G1 | Domain architecture owner | Proposed | WP-0.3 intake; NFR-MNT-003 requires traceability to a BOM ID, IaC unit and requirement, which is not enumeration, so the coverage rule enforces a rule no row states |

## 11. Cost efficiency (CST)

| ID | Requirement | Target | Measurement / verification | Gate | Owner | Status | Source |
| --- | --- | --- | --- | --- | --- | --- | --- |
| NFR-CST-001 | Cost per outcome | Cost per successful operation and per environment tracked from the first sandbox; low/base/peak scenario worksheet approved at G0 and re-approved at G9 | Cost worksheet; billing tags | G0, G9 | Platform owner | Stated | COST-003/005; BOM §14 |
| NFR-CST-002 | Fixed-cost discipline | No NAT gateway, provisioned concurrency, semantic cache, search or multi-Region feature without a measured trigger and an approved monthly ceiling | BOM activation table review | G0, G9 | Platform owner | Stated | Security §15; BOM §15 |
| NFR-CST-003 | Budget alarms | AWS Budgets at 50%, 80% and 100% of the approved monthly ceiling per environment; non-critical model and acquisition work pausable by circuit without discarding accepted authority | Budget and circuit tests | G1, G9 | Platform owner | Proposed (thresholds) | Security §15 (circuits stated) |
| NFR-CST-004 | Tenant attribution | Per-tenant cost estimate produced from the scoped usage ledger under an approved allocation policy from the first tenant-scoped environment; never presented as billing authority | Cost report | G3, G9 | Tenant platform owner | Stated | TEN-008; Pool §11 |
| NFR-CST-005 | AI spend bounds | Per-task, per-tenant and per-cell call, token, time and spend ceilings; at most two model calls per task with one bounded fallback; hard stop to a deterministic failure state | Budget circuit tests | G5 | AI/content owner | Stated | AI-006; RAID R-05 |

## 12. Compliance, privacy and data handling (CMP)

| ID | Requirement | Target | Measurement / verification | Gate | Owner | Status | Source |
| --- | --- | --- | --- | --- | --- | --- | --- |
| NFR-CMP-001 | Classification | Every store and object carries a class (Public, Internal, Confidential, Restricted, Tenant-confidential) and a `DataScope`; logging and model policy follow the class | Classification review; fixture tags | G0, G2 | Security owner | Stated | Security §2; Media deltas |
| NFR-CMP-002 | Data minimization | User location and personalized query history are not persisted without an approved use case; `TenantId` is opaque and non-PII; prompts receive only bounded, redacted extracts | DLP and fixture tests | G5 | Security owner | Stated | Security §2, §8 |
| NFR-CMP-003 | Erasure proof | Offboarding produces independently verified absence evidence (RES-TEN-001) per participant; legal hold is honoured; retention windows are explicit | Offboarding drill | G7, G9 | Data owner | Stated | Pool §10; Security §14 |
| NFR-CMP-004 | Tenant export | A tenant can obtain an export of its data per participant, including the Media manifest (asset IDs, versions, hashes, keys, correlations) | Export drill | G7, G7A | Tenant platform owner | Stated | Pool §10; Media §10 |
| NFR-CMP-005 | Licensing and provenance | Public upstream data is shared across tenants only where licensing, provenance, retention and deletion policy permit; Media license values are tenant-declared, never platform-determined | Classification review | G5, G7A | Product owner | Stated | Pool §4; Media §8 |
| NFR-CMP-006 | Clean pipelines | No production data, credential or publishing capability is required in CI or fixtures; fixture manifests are sanitized and signed | Secret gate; WP-0.2 manifest | G1 | SRE owner | Stated | Project plan §8; CI/CD §11 |
| NFR-CMP-008 | Model-rendered media handling | Audio a model renders from tenant text is Tenant-confidential: hashed on receipt, stored under the tenant's own scope, never decoded, rendered or executed by the server, served only through the tenant's authenticated route with a fixed media type, `nosniff` and `no-store`, and never given a public URL; the script text and the audio never appear in logs, traces, events or metrics | Store scope and hash tests; route header tests; log redaction tests | G1, G5 | Security owner; Domain owner (Content) | Proposed | ADR-0034 decisions 6 and 7; ADR-0017; ADR-0019; NFR-CMP-001; UX-002 |
| NFR-CMP-007 | Compliance-first acquisition | Every source connector honours `robots.txt`, sends an honest identifiable `User-Agent`, never bypasses paywalls or authentication, treats an unavailable provider API as an unconfigured connector, and handles blocked sources through governed, approved channels without circumvention | Source-policy fixtures; connector contract tests; blocked-source continuity drill | G4 | Domain owner (Acquisition) | Stated (current platform principle 2; ADR-9) | Current platform principles; SEC-EPDK-001; Solution §8 |

## 13. Media and Documents (MED)

These rows come from the Media extension and enter the package through WP-0.0
after the reconciliation in the roadmap; numbers are the extension's initial
objectives.

| ID | Requirement | Target | Measurement / verification | Gate | Owner | Status | Source |
| --- | --- | --- | --- | --- | --- | --- | --- |
| NFR-MED-001 | Upload session completion | ≥99% of started sessions complete or abort explicitly within TTL, rolling 30 days | SLO-MEDIA-01; fault-injected upload test | G7A | Media owner | Stated (extension) | Media §2, §15 |
| NFR-MED-002 | Upload-to-available latency | p95 <2 minutes for images ≤25 MB; <5 minutes for documents ≤100 MB, measured from accepted `complete` to `available` through the validation chain | SLO-MEDIA-02 on production-shaped fixtures | G7A | Media owner | Stated (extension) | Media §2 |
| NFR-MED-003 | Cross-tenant object access | Zero object or secret accesses across tenants | SLO-MEDIA-03; IAM negatives; reconciliation | G7A | Security owner | Stated (extension) | Media §15 |
| NFR-MED-004 | Reconciliation drift | Zero unexplained differences between ledger and storage inventory per scheduled run; transient provider consistency classified, not reported as drift | SLO-MEDIA-04 | G7A | Media owner | Stated (extension) | Media §15 |
| NFR-MED-005 | Connection health | Probe failure alarmed within 5 minutes; a suspended connection blocks new uploads immediately | SLO-MEDIA-05 health drill | G7A | Platform owner | Stated (extension) | Media §15 |
| NFR-MED-006 | Credential lifecycle | Zero credential values anywhere; cross-account role preferred; static keys rotated with two-key overlap at a maximum age of 90 days; expiry alarmed | Rotation drill; secret-pattern gate | G7A | Security owner | Proposed (90-day value; policy via ADR-16) | Media §5.2 |
| NFR-MED-007 | Capability currency | Capability profile re-probed at activation, after rotation, on operator demand and at least every 24 hours; a regression downgrades the profile and alarms rather than silently disabling the connection | Probe scheduler test | G7A | Media owner | Proposed (cadence) | Media §5.4 |

## 14. Thresholds that must be recorded before measurement

The following values are open and must be written down by the named work
package before the benchmark or drill that measures them:

| Threshold | Recorded by | Consumed by |
| --- | --- | --- |
| Quiet-tenant impact numbers (p95/p99, error, queue dwell, budget) | WP-0.2, ratified at G0 | NFR-TEN-002, SLO-TEN-01 |
| Peak and replay factors | WP-0.2 | NFR-CAP-003 |
| Cell tenant-cardinality and `PER_TENANT` forecast | WP-0.2, WP-0.4 | NFR-CAP-006 |
| Cold-start, latency, cost and package pass/fail values for the compute decision | WP-0.5 approvers, before results | NFR-AVL-009, ADR-1 |
| Authorization staleness window, token lifetimes and token-binding model (DPoP continuity or justified bearer tokens) | Identity ADR (ADR-6) | NFR-TEN-004, NFR-SEC-001, NFR-SEC-002 |
| Coverage percentages and PR wall-time budget | WP-1.1 | NFR-MNT-002, NFR-DEP-005 |
| Monthly cost ceilings per environment | WP-0.4 cost worksheet | NFR-CST-001/003 |
| RPO/RTO confirmation per tier at representative volume | WP-2.7 drill, WP-9.3 | NFR-REC-001..005 |
| Media rotation age, probe cadence, read-capability TTL | ADR-16, ADR-17 | NFR-MED-006/007, NFR-SEC-009 |
| Vulnerability response service levels | Security owner at WP-1.1 | NFR-SEC-011 |
| Article reading bounds: script bytes, audio bytes, readings per article, synthesis deadline, speed range, failure pause | ADR-0034 decision 11 (recorded 2026-10-07, before any measurement) | NFR-CAP-010, NFR-SEC-015 |

## 15. NFR-to-gate matrix

| Gate | NFR areas verified | Blocking rows |
| --- | --- | --- |
| G0 | Thresholds recorded; NFR-CAP-006, NFR-CST-001/002, NFR-CMP-001 classification, NFR-REC-009 decision | Any missing threshold or owner |
| G1 | NFR-MNT-001..009, NFR-DEP-001/005/006, NFR-OBS-001/002/004/009, NFR-SEC-003/010, NFR-CAP-001/009, NFR-AVL-008 contract shape, NFR-CMP-006 | Analyzer, coverage, package, OIDC, route coverage, clean fixtures |
| G2 | NFR-AVL-003/005/006/007/008/010/012, NFR-CAP-002/004/005/008/009, NFR-TEN-001/003/004/005, NFR-SEC-001..007/012/014, NFR-DAT-001..005, NFR-REC-001/005/006/007/008, NFR-OBS-003/005/006/008, NFR-DEP-002/003/004/007/008 | One-effect, isolation, fences, restore, promotion |
| G3 | NFR-AVL-001/002/009/011, NFR-SEC-005/008, NFR-CST-004 | Cloud-measured latency, skew and cost |
| G4–G5 | NFR-AVL-004/012, NFR-CMP-002/005/007, NFR-CST-005 | Parity, source compliance, model budgets, DLP |
| G6 | NFR-SEC-013, NFR-AVL-012, NFR-REC-008 | Zero duplicate publication |
| G7A | NFR-MED-001..007, NFR-CAP-005, NFR-SEC-006/008/009/012/014, NFR-DAT-004/007, NFR-CMP-004/005 | Media isolation, credentials, drift |
| G7 | NFR-TEN-006, NFR-DAT-006, NFR-CMP-003/004 | Lifecycle and disposition |
| G8 | NFR-DAT-001/005/007, NFR-REC-007, NFR-TEN-008 | Reconciliation and single writer |
| G9 | NFR-AVL-001/006, NFR-CAP-002/003/006/007, NFR-TEN-002/006/007/008, NFR-SEC-011, NFR-REC-001..006, NFR-OBS-005/007, NFR-CST-001/002/003, NFR-CMP-003 | Soak, drills, cost and quota approval |

## 16. Change control

- A change to any `Stated` value requires the same ADR and reviewers as the
  source document that states it.
- A `Proposed` value becomes `Stated` when G0 (or the named work package)
  records it and the source document is updated in the same pull request.
- A target may be relaxed only with a recorded risk acceptance in the RAID
  register; security, isolation, duplicate-effect and audit targets are never
  relaxed.
- Measured results are stored as gate evidence with the threshold they were
  compared against; a threshold changed after measurement voids the evidence.
- **A new row enters through WP-0.3.** This section governed how a value
  changes and not how a row is added, which left the only intake path the
  register showed by example: the MED family, which entered through WP-0.0 from
  an upstream package document with that source updated in the same pull
  request. A new row now follows that example explicitly — it is raised in
  WP-0.3 with `Proposed` status, a role owner, a verification and a gate, and
  the document that relies on the rule is updated in the same pull request.
  NFR-CAP-009 and NFR-MNT-009 are the first two rows raised this way, both
  because the reconciled operation contract relies on a rule that no row
  stated. The gap in this section is itself recorded as WP-0.3 output rather
  than left implicit.

One citation defect is recorded here rather than propagated, because an
implementer meets it on the first command. The reconciliation cites
NFR-DAT-001 for "an expected version on every change; a strong reload before a
command decides". NFR-DAT-001 states single authority — exactly one writer per
scope, context and epoch — and carries no optimistic-concurrency rule. The
obligation is right and the citation does not support it. WP-0.3 either states
the rule in a row of its own or repoints the citation; until it does, no
document should cite NFR-DAT-001 for optimistic concurrency.
