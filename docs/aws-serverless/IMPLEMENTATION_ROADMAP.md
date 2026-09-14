# Implementation Roadmap: Solutionized Target

Status: Proposed delivery sequence for the complete solutionized target (Go/AWS
serverless platform, Pool multi-tenancy, Media and Documents); sequence only,
no calendar dates; nothing beyond WP-0.0 is authorized before Gate G0

Last reviewed: 2026-09-07

Companion to [Implementation project plan](IMPLEMENTATION_PROJECT_PLAN.md),
which remains the work-breakdown structure of record (M0–M9, gates, RACI, RAID,
definition of done), and to the [Development plan](DEVELOPMENT_PLAN.md),
[Non-functional requirements](NON_FUNCTIONAL_REQUIREMENTS.md) and
[Architecture principles](ARCHITECTURE_PRINCIPLES.md). This roadmap does not
restate those tables. It adds what a
delivery team needs to start executing: the reconciliation of the later
extension documents against the merged Pool baseline, the critical path and
allowed overlaps across milestones, how the Media and Documents context (M7A)
folds into the Pool model, the complete decision register, and an ordered
start-now backlog.

Normative precedence used throughout: the merged
[Pool multi-tenant architecture](POOL_MULTI_TENANT_ARCHITECTURE.md) and the
current package documents win over the extension documents
`TENANCY_FOUNDATION.md`, `MEDIA_AND_DOCUMENT_STORAGE_ARCHITECTURE.md`, and
`MEDIA_STORAGE_PACKAGE_DELTAS.md`. Where they disagree, section 2 records the
resolution and the work package that applies it.

## 1. Where the solution stands today

| Asset | State on `main` (commit `47eff50`, 2026-09-06) | Consequence for the plan |
| --- | --- | --- |
| Package documents (solution, BOM, domain, CI/CD, security, plan, traceability) | Present; last reviewed 2026-09-01; Pool merged 2026-09-06 via PR #1 | Baseline is decision-ready but pre-G0 |
| `POOL_MULTI_TENANT_ARCHITECTURE.md` | Merged; normative for tenancy, Tenant Management, object validation, lifecycle, placement | Extension documents must be re-aligned to it (section 2) |
| PR #2 `codex/pool-usecase-diagrams` | Open, `blocked`; proposes DIA-011..DIA-038 as source-only PlantUML; 10 frozen renders unchanged | Diagram IDs DIA-011..038 are taken; media view becomes DIA-039 |
| Tenancy foundation, Media and Documents architecture, package deltas | Media architecture revision 2 is in `docs/aws-serverless/` on the WP-0.0 branch together with this roadmap, the development plan, the NFR register, the principles and the review log; the superseded Tenancy pointer stays out of the repository; the package deltas (revision 2) remain in the project workspace and their BOM, traceability and catalogue rows are not yet applied | WP-0.0 completes when the deltas rows are applied and the pull request is approved |
| Current platform repository `COPUR/daily-ev-news-agent` (docs, `AGENTS.md`, `README.md`, `BACKLOG.md`, `ROADMAP.md` and `ui/` synced into the project) | Node/MongoDB modular monolith with its own principles, harness rules, CI guardrails, ADR series (ADR-0001..0021), observability SLOs, a decoupled Vite/TypeScript SPA on Keycloak OAuth 2.1 + PKCE + DPoP, and an open readiness backlog (REL-001..003 P0, PLAT-002/005/011, DDD-EDA-025/029); its roadmap lists the Go/AWS option as Conditional and tracks G0 as backlog item ARCH-001 (P2); its `docs/aws-serverless/` folder and `docs/GO_AWS_SERVERLESS_REPOSITORY_PLAN.md` are pre-Pool copies of this package | Engineering conventions are harmonized toward it where the target architecture allows (development plan §13); M0 is the same work as ARCH-001 and competes with the P0 reliability items for the same people (risk R-26); the identity ADR must settle continuity with the DPoP-bound SPA contract (section 6, ADR-6); the package copies are stale and the serverless repository is canonical (risk R-27) |
| Application code, Go module, SAM, AWS accounts | None; repository is architecture-only by rule (`AGENTS.md`) and by the pre-G0 boundary check in `scripts/verify_artifacts.py`, lifted only by an `Approved` record in `docs/gates/G0.md` | M1 cannot start before G0 |
| Verification | `scripts/verify_artifacts.py`, `scripts/verify_rendered_diagrams.sh`, `scripts/verify_svg_change_policy.py`, `artifact-integrity.yml`; manifest `ARTIFACT_MANIFEST.sha256` | Every documentation change in WP-0.0 must pass both commands and regenerate the manifest |
| Required ADRs | 15 numbered decisions listed in the repository plan and indexed in `docs/adr/README.md` as not yet recorded; ADR-0016..0019 (Media) and ADR-0020 (renderer container) exist as `Proposed` records on the WP-0.0 branch | ADR numbering 12–15 is taken; media decisions are ADR-16..19; WP-0.4 authors 0001–0015 and reviews 0016–0020 |
| Named owners | Roles defined in RACI; no named people | G0 blocker by rule; part of WP-0.3 |

"Solutionized" therefore means: the target is fully specified and internally
traceable, but it is a hypothesis until M0 evidence and G0 ratify it. The first
executable work is documentation consolidation and evidence gathering, not code.

## 2. Reconciliation: extension documents against the Pool baseline

Resolution rule: Pool is normative. Each row names the conflict, the resolution
this roadmap adopts, and the work package that carries it out. Items marked
**ADR** stay open until the named decision is accepted.

| # | Topic | Extension documents say | Pool baseline says | Resolution | Applied in |
| --- | --- | --- | --- | --- | --- |
| REC-01 | Tenant ownership | `Tenant` and `TenantGrant` aggregates in Identity/Administration | Supporting context **Tenant Management** owns `TenantAccount`, `TenantMembership`, `EntitlementProfile`, `TenantPlacement`, `TenantAuthorityBinding`, `TenantUsageReservation`, `TenantDataHolding`, lifecycle runs and receipts | Retire `TENANCY_FOUNDATION.md` sections 1–3; Media consumes the `TenantAccessDecision` port (`tenant-admission-api`) like every business context | WP-0.0 |
| REC-02 | Scope of shared contexts | Option A: shared editorial pipeline stores a sentinel tenant `platform` | `PlatformScope` is a distinct type; a fabricated platform tenant, `global`, `public`, or empty tenant is a forbidden sentinel; articles, editorial state, newsletters and publications are **tenant** scope; only reference facts (EPDK observations, approved public sources, glossary) are platform scope | Option A is rejected; the merged classification table in Pool section 4 stands; no `platform` key value anywhere | WP-0.0; enforced by WP-1.2 analyzer |
| REC-03 | Tenant identifier | Opaque immutable ID, slug | `tnt_` + 26-character Crockford Base32 ULID, regex `^tnt_[0-7][0-9A-HJKMNP-TV-Z]{25}$`, server-generated, never client-supplied | Media keys, events, secrets tags and audit use the Pool grammar | WP-0.0, WP-7A.* |
| REC-04 | Identity claim | Immutable Cognito attribute `custom:tenant_id`; operators carry `tenant_id = platform` | Tenant-bound business access token with `tenant_id`, membership/grant reference, `membership_version`, placement, `recovery_auth_epoch`; separate bootstrap token for membership selection; multi-membership supported; platform operators use a separate client/grant | Media routes require a business token; the `custom:tenant_id` design is dropped | WP-0.0; built in WP-2.5 |
| REC-05 | Operator acting on a tenant | `onBehalfOfTenantId` field plus `platform.media.admin` grant | Distinct platform-administration route: separately granted adapter parses the explicit target, resolves lifecycle/placement/epochs from Tenant Management, constructs `TenantScope(target)`, requires reason/MFA/TTL policy, audits the target; the path value alone is never authority | `/v1/platform/media/...` routes adopt the Pool pattern; the free-text on-behalf-of field is removed | WP-0.0; built in WP-7A.6 |
| REC-06 | Path tenant parameter | JWT claim must equal `{tenantId}` in the path | Any tenant value in a URL is a consistency assertion that must equal the verified token | Compatible; keep | none |
| REC-07 | Key shape and IAM isolation | `TENANT#<tenantId>#...` leading keys; every tenant-scoped role assumed with `sts:TagSession` and `dynamodb:LeadingKeys` conditions | Tenant-leading keys and separately permissioned worker indexes are mandatory; first-cell IAM isolation stays mostly at environment/context level; `LeadingKeys` is used for specific namespaces (Tenant Management ORCH) | Key shape is compatible; session-tag ABAC is **not** a platform-wide foundation but remains a Media-specific control for tenant credential envelopes and the platform-managed media prefix (BOM SEC-35..37; requirement SEC-MEDIA-001) | ADR-16; WP-7A.2 |
| REC-08 | Platform-managed storage (model D) | `media-api` presigns PUT/part URLs; `media-storage-worker` completes and verifies; scanning Conditional with an explicit `unscanned` flag | Every object-owning context uses `object-upload-api-<context>` (reservation, exact part lease, complete/abort), `object-read-api-<context>`, a per-context quarantine bucket (S3-09), and the split validation chain FN-WRK-20..25 with GuardDuty, `PER_TENANT` sandbox, supervisor and promoter; **scan-before-serve is mandatory** | Model D is implemented as the Media instance of the standard object-owning-context pattern; the `unscanned` allowance is removed for platform-managed storage; renditions and model extracts run only on promoted versions | WP-0.0; WP-7A.0/7A.3/7A.4 |
| REC-09 | Read path | `POST /assets/{id}/access-url` returns a presigned GET (≤5 min) | Authenticated reads go through a context read adapter returning a capped exact-version Range with validated headers; **no S3 capability is ever returned** | Platform-managed assets and renditions use `object-read-api-media`; MEDIA-001 is narrowed to uploads ("upload bytes never transit platform compute"); tenant-owned storage is decided by ADR-17 | ADR-17; WP-7A.4/7A.6 |
| REC-10 | Tenant-owned storage (models A, B, C) and validation | Platform verifies size/hash/MIME by `HeadObject`; scanning of tenant-owned objects is Conditional (Fargate scanner) | The validation chain assumes platform-owned quarantine buckets, GuardDuty protection plans and a DNS firewall pinned to one regional S3 hostname; tenant buckets and S3-compatible endpoints cannot enter it in place | Default rule for ADR-17: **import-to-validate or reference-only**. A tenant-owned object the platform will render, extract or parse is first copied into the Media quarantine bucket (server-side copy for model A, bounded worker copy for B/C) and passes the standard chain; otherwise it stays a reference-only ledger entry with metadata, no rendition, no model extract and no inline preview | ADR-17; WP-7A.4 |
| REC-11 | Quotas and limits | Per-tenant connection, byte, object, size, MIME and session limits enforced by Media | `EntitlementProfile` holds policy; `TenantUsageReservation` (DATA-12) provides idempotent reserve/settle; admission is hard and tenant-fair | Media quota keys are entitlement attributes; Media reserves against DATA-12 before issuing any upload capability | WP-0.0; WP-7A.3 |
| REC-12 | Lifecycle and offboarding | `closed` tenant retains data for a window and blocks commands | Lifecycle `provisioning → active → suspending → suspended → offboarding … → tombstoned` with fences, `TenantDataHolding` registration before any copy, split export/erasure/cleanup workers, receipts | Every Media store (context table, quarantine and validated prefixes, renditions, connection secrets, read models) is a registered holding; Media supplies export, erasure and cleanup lanes; for tenant-owned storage the platform erases ledger, credentials, imports and renditions and never deletes tenant bucket objects | WP-7A.8; WP-7.3A |
| REC-13 | Cost attribution | `tenant` cost-allocation tag on every tenant-scoped resource; cost per tenant reported | Pooled resources are shared; cost attribution is an estimate built from a scoped usage ledger and an approved allocation policy; no unbounded per-tenant metric dimension | Media meters connections, uploads, bytes, reconciliation objects and model tasks into the usage ledger; per-connection resources (secrets) may carry the opaque `TenantId` tag | WP-2.6; WP-7A.7 |
| REC-14 | CPO tenant route | Port `/pipeline/tenants/run` under `/v1/tenants/{tenantId}/cpo/...` as evidence of tenancy | Legacy CPO `tenantId` is a **CPO execution shard**, never SaaS identity (R-19 in RAID; `AGENTS.md`) | Delete that capability-disposition row from the deltas; tenant-scoped CPO features are `CpoWatch` per WP-7.1 | WP-0.0 |
| REC-15 | Model task `media.correlate.v1` | Bounded text extract; restricted class excluded | Model gateway is tenant-local; caches, retrieval and evidence never cross tenants | Extract comes only from a promoted (validated) version; task is registered as AI-10 with 1 call maximum and no fallback | WP-7A.5 |
| REC-16 | ADR numbers | ADR-12 tenancy, ADR-13 credentials, ADR-14 scanning, ADR-15 provider allowlist, ADR-16 public delivery | ADR-12 Pool isolation, ADR-13 tenant lifecycle/placement, ADR-14 HTTP safety handoff, ADR-15 EventBridge delivery already exist | Media decisions renumber to **ADR-16..19** (section 6); "tenancy ADR-12" is satisfied by the existing ADR-12/13 | WP-0.0 |
| REC-17 | Requirement IDs | TEN-001..TEN-006 (new) | TEN-001..TEN-010 exist for Pool | Drop the extension TEN rows; what survives (per-tenant credential isolation, closure behaviour of connections) becomes MEDIA-003 and SEC-MEDIA-001 | WP-0.0; WP-0.3 |
| REC-18 | BOM and diagram IDs | FN-API-09, FN-WRK-13..16, DATA-10, S3-07, Q-15..17, EDGE-12/13, RB-15..17, DIA-011 | FN-WRK-13A/B..30, DATA-01..23, S3-01..09, Q-10..32, EDGE-12/13, RB-18..22 and DIA-011..038 (PR #2) are allocated | Allocated in deltas revision 2 from the current BOM inventory: FN-API-15, FN-WRK-31..34, DATA-24, Q-33/34, SEC-35..38, NET-15, OBS-13, RB-23/24, AI-10, CMD-MED/EVT-MED catalogue IDs, DIA-039; `SLO-MEDIA-`, `MEDIA-` and `SEC-MEDIA-001` stay in the requirements namespace | WP-0.0 |
| REC-19 | Work package placement | New WP-2.9 "Tenant foundation" before WP-2.1 | Tenant identity, scope tooling and lifecycle already live in WP-1.2, WP-1.3, WP-2.5 and WP-2.5A | WP-2.9 is not created; M7A becomes the only new milestone | WP-0.0 |
| REC-20 | Diagrams | Add `aws-media-storage.puml` and render `AwsServerlessMediaStorage.svg`; raise verifier counts to 11 | Rendered SVG paths are frozen until the renderer-container ADR; PR #2 already established a source-only proposal path with syntax validation | Media view is a source-only proposal (DIA-039) alongside PR #2; promotion happens in WP-0.7 | WP-0.0; WP-0.7 |

What survives from the extension documents unchanged: the four storage models
and their credential rules (cross-account role with per-connection `ExternalId`
preferred; per-connection secrets under a dedicated KMS key; no credential in
DynamoDB, logs, events or URLs), the capability-profile probe and regression
handling, the S3-compatible SSRF policy, the `DocumentCorrelation` model with
human-only confirmation and approval-hash binding, the reconciliation ledger
rule ("ledger is authority for what should exist; storage is authority for what
does"), the Manager and Viewer functions, SLO-MEDIA-01..05, and the M7A/G7A
structure.

## 3. Delivery sequence

### 3.1 Critical path

The path is linear at the gate level. Work packages inside a milestone run in
parallel only when their dependency and shared-contract gates are satisfied;
milestones and cutover cohorts stay sequential unless an overlap in section 3.2
is explicitly invoked.

```mermaid
flowchart LR
  WP00["WP-0.0<br/>Package consolidation"] --> M0["M0<br/>Decision and evidence"]
  M0 --> G0{{"G0"}}
  G0 --> M1["M1<br/>Repository and landing zone"] --> G1{{"G1"}}
  G1 --> M2["M2<br/>Reliability, security,<br/>tenancy substrate"] --> G2{{"G2"}}
  G2 --> M3["M3<br/>Read-only EPDK pilot"] --> G3{{"G3"}}
  G3 --> M4["M4<br/>Acquisition shadow"] --> G4{{"G4"}}
  G4 --> M5["M5<br/>Content, dedup, governed AI"] --> G5{{"G5"}}
  G5 --> M6["M6<br/>Newsletter and publication"] --> G6{{"G6"}}
  G5 --> M7A["M7A<br/>Media and Documents"] --> G7A{{"G7A"}}
  G6 --> M7["M7<br/>CPO, catalog, administration"] --> G7{{"G7"}}
  G7A --> G7
  G7 --> M8["M8<br/>Per-cohort cutover<br/>(repeat per tenant/platform cohort and context)"] --> G8{{"G8 per cohort"}}
  G8 --> M9["M9<br/>Hardening and decommission"] --> G9{{"G9"}}
```

Reading the diagram: G0 is the only gate that authorizes code and AWS
provisioning. G2 is the gate that every later context depends on, because it
proves the scoped outbox/inbox, tenant-bound identity, fair queues, the object
validation chain and tenant-selective restore once, generically. G5 releases
both M6 and M7A. G7 now depends on G7A so the remaining-capability disposition
includes Media.

### 3.2 Allowed overlaps and their conditions

| Overlap | Condition | Who invokes it |
| --- | --- | --- |
| WP-0.1 and WP-0.2 start while WP-0.0 is in review; WP-0.5 follows WP-0.2 | They read the current platform, not the package; WP-0.3/0.4 wait for WP-0.0 because the requirement register and ADR set must include the reconciled Media rows | Delivery lead |
| WP-1.4 (accounts/OIDC) starts on G0 day | Depends only on account approvals; blocks WP-1.5 and everything in M2 | Platform owner |
| WP-2.8 (immutable promotion) runs alongside WP-2.1–2.7 | Needs WP-1.4/1.5 only; G2 needs it complete | SRE owner |
| M6 and M7A run in parallel after G5 | Distinct contexts, no shared table; both rerun the untrusted-object gate independently; the dashboard build slot is shared and must be scheduled | Product owner and delivery lead |
| WP-7A.1 adapter and probe fixtures start after G2 as fixture-only pre-work | No Media context activation, no AWS resources beyond the sandbox account, no correlation work; treated as spare-capacity work that does not delay M3–M5 | Delivery lead, recorded in the rebaseline |
| Acquisition cohort cutover (M8) after G4 rather than after G7 | G8 entry is "relevant context gate plus G2"; invoking it early requires a rebaseline record, a named migration lead and proof that M5+ capacity is unaffected | Product/domain owner with data and SRE owners |
| M9 drills (WP-9.2/9.3) rehearsed per gate rather than at the end | Canary rollback and restore drills are already required evidence at G1/G2/G9; running them earlier de-risks G9 | SRE owner |

Overlaps never move an authority, security, recovery or irreversible
publication gate.

## 4. Execution notes by milestone

Each block lists the entry condition, the ordered work, what changes because of
the Pool baseline or Media, and the exit evidence. Work packages are the ones in
the project plan unless marked **new**.

### M0 — Decision and evidence baseline

Entry: now. This is the pre-G0 runway; it is documentation, fixtures,
benchmarks and decisions only. In the current platform's backlog this
milestone is item ARCH-001; keep the two records pointing at each other.

| Order | Work | Output | Blocks |
| --- | --- | --- | --- |
| 1 | **WP-0.0 Package consolidation (new)**: land the reconciled documents (Media architecture revision 2, the superseded Tenancy pointer and deltas revision 2 were refactored in the project on 2026-09-07 per section 2) by applying the deltas to the package documents; add DIA-039 as a source-only proposal; run both verification commands; regenerate the manifest; one pull request with CODEOWNER approval | Reconciled package on `main`; this roadmap, the development plan, the NFR register and the architecture principles added to the document set | WP-0.3, WP-0.4, WP-0.7 |
| 2 | Disposition of PR #2 | Rebased and merged as source-only proposals, or closed with its catalogue carried into WP-0.7 | DIA numbering, WP-0.7 |
| 3 | WP-0.1 Capability inventory | 100% disposition report; explicitly includes any current attachment/media storage in MongoDB or on disk, the CPO execution-shard route, the MCP capabilities governed by current ADR-0015..0021, and the status of the current platform's open readiness items (REL-001..003, PLAT-002, PLAT-005, DDD-EDA-025/029) as program dependencies | WP-0.3, WP-0.6, MIG-003 |
| 4 | WP-0.2 Workload fixtures | Signed dataset manifest; adds Media dimensions: connections by storage model, uploads and GB per month, object size distribution, expected scan latency and GuardDuty plan headroom, reconciliation object counts; tenant skew and quiet-tenant impact thresholds recorded **before** benchmarks | WP-0.5, ADR-1, ADR-12, G0 |
| 5 | WP-0.3 Requirements baseline | Normalized register with named owners; MEDIA-001..014 rows revised per section 2 (MEDIA-001 narrowed to uploads); no duplicate TEN rows | G0 |
| 6 | WP-0.4 Architecture decisions | ADR-1..15 accepted or explicitly rejected; ADR-16..19 drafted and reviewed (ADR-16/17 must be accepted before M7A entry, and earlier if their outcome changes the entitlement schema reserved in M2); renderer-container ADR accepted by the architecture owner; the open `tenant.data-holding.changed` DATA-23 bootstrap-lane question from PR #2 resolved | WP-0.7, G0 |
| 7 | WP-0.5 Compute/TCO benchmark | Reproducible latency, cold-start, cost, package and operations report for Node baseline vs Go Arm/x86 Lambda and Fargate | WP-0.6, G0 |
| 8 | WP-0.6 First-context decision | Go/no-go record naming the first shadow context (EPDK/read projection expected), owner and rollback | G0 |
| 9 | WP-0.7 Current architecture views | Post-Pool/safety source and render views under the pinned renderer, including DIA-039; verifier counts raised in the same pull request | G0 input |
| 10 | **WP-0.8 Client scope migration (new, `Proposed`)**: allocate, own and schedule the move of every endpoint the reconciled inventory takes from `baseline` to a named read grant — the grant, the identity-provider client-scope change and an IDOR fixture per endpoint; held jointly by the security owner and the API owner | The grant per endpoint, the client-scope change and the identity-provider configuration decision recorded at G0; the live-tenant measurement recorded at G3 | **G3** (first tenant-facing read) |
| 11 | Name owners for every RACI row | Named people with on-call/approval identity | G0 |

WP-0.8 is allocated as the next free M0 number after WP-0.7. It depends on the
identity ADR (serverless ADR-0006) because the grant model follows the token
model, and on one operation inventory existing on `main` for the endpoint list.
It is the only item the contract reconciliation leaves open that blocks a gate,
and the gate it blocks is G3, not G0.

Exit (G0): the ratification criteria in the project plan, plus the reconciled
package, reviewed ADR-16..19 drafts, MEDIA rows in the register (those that
depend on ADR-17 carry `Decision pending`), and Media dimensions in the workload
evidence. Lambda and Pool are selected or rejected against the pre-recorded
thresholds.

### M1 — Repository and landing-zone foundation

Entry: G0. Order: WP-1.1 → WP-1.2 and WP-1.3 in parallel → WP-1.6; WP-1.4 from
day one → WP-1.5.

Media/Pool specifics: WP-1.2's analyzer already enforces `TenantId`/`DataScope`
on ports, keys, GSIs, objects and caches; add two rules from the deltas — an
`ObjectStorage` implementation may live only under `internal/media/adapters`,
and no provider SDK import outside adapters. WP-1.3 adds the secret-pattern gate
(access key IDs, presigned-URL signatures, endpoint credentials in fixtures).
`cmd/` receives only shared foundations and the approved pilot paths; no Media
deployable is created in M1.

Exit (G1): static Arm `bootstrap` executes in the sandbox; architecture,
contracts, OIDC, SAM, canary and rollback baselines pass; Tenant A/B/Platform
fixtures pass.

### M2 — Reliability, security and tenancy substrate

Entry: G1. This milestone is where tenancy is actually built; the extension
documents' WP-2.9 has no separate existence.

| Order | Work | Note |
| --- | --- | --- |
| 1 | WP-2.1 DynamoDB/S3 adapters | Builds the generic object-owning-context pattern (reservation broker, part lease, quarantine, FN-WRK-20..25 chain) that Media reuses in M7A; the Media table is **not** created here |
| 2 | WP-2.2 Outbox/inbox, then WP-2.3 EventBridge/SQS/DLQ | Scoped envelopes, tenant-fair queues, SEC-34 encrypted targets |
| 3 | WP-2.5 Identity/security and WP-2.5A Tenant lifecycle/fence | Tenant-bound tokens, bootstrap token, Tenant Management, `tenant-admission-api`, protected mutation broker, holdings, receipts |
| 4 | WP-2.4 Workflow/status/progress; WP-2.6 Observability/SLO; WP-2.7 Backup/recovery | WP-2.6 includes the scoped usage ledger that Media later meters into |
| 5 | WP-2.8 Immutable promotion | Runs alongside from WP-1.5 |

Media hook: reserve the entitlement keys Media will use (connections, bytes,
objects, max object size, MIME classes, concurrent sessions) in the
`EntitlementProfile` schema now, so no schema migration is needed in M7A.

Exit (G2): as listed in the project plan, including one scoped effect under
duplicate/crash, tenant-bound auth, fair queues, encrypted rule targets, lifecycle
fences, recovery-safety alarms and tenant-selective restore.

### M3 — Read-only EPDK/query pilot

Entry: G2. Order: WP-3.1 → WP-3.2 → WP-3.3 → WP-3.4. Unchanged by Media. Exit
(G3): Tenant A/B/Platform serializer and security parity plus approved
latency/skew/cost/availability targets. G3 is the first point at which the
Lambda/Pool decision is re-validated with cloud measurements.

Code status (Proposed, under the ADR-0021 owner exception): the cloud-free
parts of WP-3.1 and WP-3.2 are in the repository as `internal/cpointelligence`
(domain, application ports and queries, EPDK anti-corruption adapter) over
`internal/platform/httpclient` and `sharedkernel.Money`, with paired Tenant
A/B/Platform golden fixtures. The entry gate, ADR-0009 (egress and
external-source compliance), the persistence adapters (ADR-0003/0004/0012),
the query API deployable and the cloud benchmark are untouched; none of this
is evidence that G2 or G3 passed.

### M4 — Acquisition shadow

Entry: G3. Order: WP-4.1 → WP-4.2 → WP-4.3 → WP-4.4 → WP-4.5 observation window.
Unchanged by Media. Dependency on the current platform: the legacy Node
envelope translator used by WP-4.4 and WP-4.5 needs PLAT-011 (explicit
`schemaVersion` and `aggregateVersion`) to have landed there; until it does,
parity comparison interprets `version` per producer/topic contract. Exit (G4): source policy, receipt parity, error
classification, DLQ/replay/reconciliation pass. After G4 the Acquisition cohort
is eligible for the early M8 overlap in section 3.2.

### M5 — Content, deduplication and governed AI

Entry: G4. Order: WP-5.1 → WP-5.2 and WP-5.3 → WP-5.4 → WP-5.5 → WP-5.6.
Media dependency: `Article` revision identity from WP-5.1 is the first
correlation target type; WP-7A.5 cannot start before it exists. Every
untrusted-object context activated here reruns the full object gate. Exit (G5)
releases M6 and M7A.

### M6 — Newsletter and governed publication

Entry: G5. Order: WP-6.1 → WP-6.2 → WP-6.3 → WP-6.4 → WP-6.5; WP-6.6 only if
sending is in scope. Media dependency: WP-6.2 and WP-6.1 approval hashes must
accept a correlated asset content hash (MEDIA-010), so the hash input schema is
defined here even if Media lands later. Exit (G6): zero duplicate or reordered
external publication across injected failures and the receipt-before-provider
proofs.

### M7A — Media and Documents (new milestone)

Entry: G5 (correlation targets exist) and G2 (substrate). May run in parallel
with M6 and M7. Work packages are re-specified against the Pool baseline:

| Work package | Deliverable | Dependency | Acceptance evidence |
| --- | --- | --- | --- |
| WP-7A.0 Context activation (new) | Media registered as an object-owning context: media context table (DATA-24) with tenant-leading keys and GSIs from the access-pattern catalogue, quarantine bucket S3-09 instance and validated prefix in S3-01, Q-26 candidate/deadline/service-verdict lanes, FN-WRK-20..25 instances, `object-upload-api-media`, `object-read-api-media`, GuardDuty protection-plan headroom, NET-13/14 walled garden, `TenantDataHolding` families, entitlement and admission classes | G2, G5, ADR-16, ADR-17 | Full untrusted-object gate rerun (FN-WRK-20..25, Q-26/28/29, RES-OBJ-001/002, SEC-28..30, NET-13/14); holdings registered before any write; Tenant A/B/Platform fixtures |
| WP-7A.1 `ObjectStorage` port and four adapters | Cross-account role, static key, S3-compatible, platform-managed adapters; capability probe; SSRF policy for S3-compatible endpoints | WP-7A.0, ADR-18 | Probe fixture suite per model including hostile endpoints, DNS rebinding, redirect and TLS-chain cases; capability regression downgrades and alarms |
| WP-7A.2 Connection lifecycle and Manager commands | Register, validate, rotate (two-key overlap), suspend, resume, revoke; per-connection Secrets Manager secret (SEC-37) under the Media credential KMS key (SEC-36); tenant-access role (SEC-35) assumed with session tags; masked previews; audit without values | WP-7A.1, ADR-16 | Secret-pattern gate; IAM negatives: `query-api`, projection, model and CI roles cannot read secrets; rotation and revocation receipts |
| WP-7A.3 Upload sessions and verification | Platform-managed: reservation, exact part lease, complete/abort through the upload broker and FN-WRK-20 reconciler; tenant-owned: `UploadSession` adapter issuing exact-part `UploadPart` capabilities from tenant credentials with the same lease rules (`media-storage-worker`, FN-WRK-31; Q-33); usage reservation against DATA-12 before any URL; `upload-sweeper` (FN-WRK-33) and lifecycle abort rule; hash and size agreement | WP-7A.1, WP-7A.2 | Fault-injected multipart tests; orphan abort; quota refusal; declared-versus-observed hash disagreement lands in `hash_unverified` or `rejected` |
| WP-7A.4 Validation, import and renditions | Platform-managed objects follow the standard chain to `available`; tenant-owned objects follow ADR-17 (import-to-validate or reference-only); pure-Go image renditions on promoted versions; byte-sniffed MIME; asset state machine with `quarantined` never reaching `available` without a verdict or audited override | WP-7A.3 | State-machine tests; rendition parity; no rendition, extract or inline preview for unvalidated versions |
| WP-7A.5 Correlation and consumer inboxes | `DocumentCorrelation`; human confirmation; `media.correlation.confirmed.v1`/`superseded.v1`; Content, Newsletter and Publishing inboxes; approval hash includes asset content hash; AI-10 `media.correlate.v1` proposals from validated extracts only | G5, WP-7A.4, approval-hash input contract from WP-6.1/6.2 | Consumers act only on confirmed facts; changed asset invalidates approval; model proposal cannot self-confirm |
| WP-7A.6 Viewer and Manager UI | Dashboard views over read models and `/v1` commands; reads through the read adapter; PDF preview in a sandboxed iframe; platform-administration route pattern with acting-tenant banner | WP-7A.2–7A.5, dashboard build slot | CSP, no inline HTML/SVG, no S3 capability in the browser except the ADR-17 exception, target attribution in every audit record |
| WP-7A.7 Reconciliation and reports | Per-connection ledger-versus-inventory comparison by `storage-reconciler` (FN-WRK-32, Q-34); drift classes including transient provider consistency; scheduled and on-demand runs; read-only reconciler role; usage metering into the scoped ledger | WP-7A.1 | Drift fixtures; no silent deletion; cost per tenant and per storage model reported |
| WP-7A.8 Lifecycle participation (new) | Media export, receipt-gated erasure and residual-cleanup lanes; offboarding freeze honoured; tenant-owned storage disposition (ledger, credentials, imports and renditions erased; tenant objects untouched); selective restore of one tenant's Media state | WP-7A.0, WP-2.5A, WP-7.3A | Offboarding and selective-restore drills include Media; no orphan secret survives tombstone |

Exit (**G7A**): zero cross-tenant object or secret access in negative tests;
zero credential values in any store, log, event or response; proven multipart
abort cleanup; capability-profile regression handling; confirmed-only
correlation consumption; the object gate rerun; Media holdings covered by
offboarding and restore drills; an approved cost worksheet for the connection
count in scope; SLO-MEDIA-01..05 instrumented with owners.

### M7 — CPO, catalog, administration and remaining capabilities

Entry: G6. Order: WP-7.1 → WP-7.2 → WP-7.3 → WP-7.3A → WP-7.4 → WP-7.5. Media
dependency: WP-7.3A tenant onboarding/offboarding must include the Media
participant lanes from WP-7A.8; WP-7.4 disposition covers Media routes. Exit
(G7): as in the project plan, and G7A accepted.

### M8 — Per-cohort migration and cutover

Entry per cohort: the relevant context gate plus G2. Before the first cohort,
classify every current record, object, credential and event as tenant-owned or
platform scope; assign the canonical legacy `TenantId`; map legacy CPO
`tenantId` to `CpoExecutionShardId`. Repeat WP-8.x.1–8.x.8 per cohort.
Suggested authority order: Acquisition → Content/Dedup → CPO/Catalog →
Newsletter → Media (if any legacy attachments were dispositioned into it) →
Publishing/X → Workflow Operations. Exit (G8 per cohort): signed reconciliation,
exactly one writer, tenant-safe rollback rehearsed.

### M9 — Production hardening and legacy decommission

Entry: all approved G8s. Order: WP-9.1 → WP-9.2 → WP-9.3 → WP-9.4 → WP-9.5 →
WP-9.6. Media adds the tenant-credential rotation drill, reconciliation drift
game day and quarantined-asset review to WP-9.3. Exit (G9): as in the project
plan.

## 5. Workstreams and handoffs

Estimates are deliberately absent. The estimating unit in the project plan (one
cross-functional team) still applies; the workstreams below describe ownership
and sequencing, not headcount, and one person may hold more than one stream.

| Stream | Owns | Consumes from | Hands off to |
| --- | --- | --- | --- |
| S1 Decision and evidence | WP-0.0–0.7, G0 preparation, ADR authoring, rebaselines after every gate | Current-platform telemetry, product scope | Every other stream (accepted ADRs, thresholds, first context) |
| S2 Platform substrate | WP-1.1, 1.4, 1.5, 1.6, 2.1–2.4, 2.6–2.8, WP-9.1–9.3 | S1 thresholds; account approvals | Generic object-owning-context pattern (to S5), scoped outbox/queues (to S4), promotion pipeline (to all) |
| S3 Tenancy and lifecycle | WP-1.2, 1.3, 2.5, 2.5A, 7.3A, placement drills in WP-9.3 | S2 substrate | `TenantAccessDecision` port, entitlement schema, holding registry, export/erasure lane contracts (to S4 and S5) |
| S4 Business contexts | M3–M7 work packages | S2, S3 | Correlation target identities (Article revision, newsletter version, CPO snapshot) and approval-hash schema (to S5); shadow facts (to S6) |
| S5 Media and Documents | WP-7A.0–7A.8, ADR-16..19 drafting with S1 | S2 object pattern, S3 lifecycle contracts, S4 targets | Confirmed correlation facts (to S4 consumers), Media participant lanes (to S3 offboarding), cost inputs (to S1 worksheet) |
| S6 Migration and cutover | Scope classification, WP-8.x per cohort, WP-9.4–9.6 | Every context gate, S3 authority bindings | Signed authority switches; decommission approvals |

Handoff rule: a stream may not consume an artifact that has not passed its
gate. S5 in particular may not create a Media table, queue or bucket until G2
and the M7A entry conditions hold, regardless of spare capacity; fixture-only
pre-work is the sole exception (section 3.2).

## 6. Decision register

Decisions 1–15 are the repository plan's required ADRs; 16–19 are the Media
decisions renumbered per REC-16. "Needed by" is the first work package that
cannot proceed without the accepted record.

| ADR | Decision | Needed by | Roadmap note |
| --- | --- | --- | --- |
| 1 | Workload evidence and compute choice (Node, Lambda ZIP, Fargate) | G0 | Thresholds recorded before WP-0.5 results are visible |
| 2 | Bounded-context extraction order and data ownership | G0, M8 order | Includes Media's position in the authority order |
| 3 | DynamoDB keys, indexes, consistency, retention, restore per context | WP-2.1 | Media access patterns are added in WP-0.0 for review here |
| 4 | Integration event envelope, outbox/inbox, ordering, replay, schema policy | WP-2.2 | Media events carry tenant ID, asset ID, version, hash, MIME class, size, state; never keys, ETags or endpoints |
| 5 | S3 classification, lifecycle, deletion, audit retention | WP-2.1 | Adds the tenant-confidential class for Media |
| 6 | Regional REST API/WAF, authentication/authorization, passkeys, data classification | WP-2.5 | Business token and bootstrap token model; must decide identity-provider continuity with the current SPA contract (Keycloak OAuth 2.1 + PKCE, DPoP-bound tokens held in memory only, `news:read` scope, passkey/internal auth) versus Cognito, including whether sender-constrained tokens require a Lambda authorizer; ties to RAID R-10 |
| 7 | Model-provider routing, DLP, quality, fallback, budgets | WP-5.4 | AI-10 `media.correlate.v1` registered under it |
| 8 | CI identity, artifact signing/provenance, environments, canary, rollback | WP-1.4, WP-2.8 | — |
| 9 | Network/VPC/egress and external-source compliance | WP-3.1 | S3-compatible endpoint policy and the Conditional connector VPC are cited here |
| 10 | One-active-writer R0A plus production R0B (ORG-11, backup, safety receipts, SEC-33) | WP-2.7 | — |
| 11 | Runtime lifecycle replacement before `provided.al2023` retirement | WP-1.1 | Scheduled lifecycle check |
| 12 | Pool isolation: identity/membership, `DataScope`, keys/GSIs/S3/cache, epochs, admission/fairness, telemetry, platform separation | WP-1.2, WP-2.1 | Satisfies what the extension documents called "ADR-12 tenancy model" |
| 13 | Tenant lifecycle, offboarding/erasure, restore, cell sizing, pool-to-cell/silo placement | WP-2.5A | Media participant lanes are an instance |
| 14 | HTTP safety handoff and receipt lifecycle (DATA-21, SafetyLaneId Q-30/31) | WP-2.2 | Media credential revoke and hard delete are candidates for the direct-negative pattern; decide in ADR-16 |
| 15 | EventBridge delivery: SEC-34 keys, exact-rule policies, durable Q-32 | WP-2.3 | — |
| 16 | **Tenant storage credential policy**: storage models permitted per environment; cross-account role with per-connection `ExternalId` as preferred model; per-connection secret under a dedicated KMS key; session-tag ABAC as a Media-specific control; rotation maximum age; break-glass notification to the tenant administrator; whether revoke/hard-delete use the DATA-21 direct-negative pattern | WP-7A.0 (reviewed at WP-0.4) | Renumbered from extension ADR-13 |
| 17 | **Tenant-owned storage validation and read path**: import-to-validate or reference-only for models A/B/C; whether an exact-version, short-TTL, attachment-disposition presigned GET is permitted as a documented exception to the no-S3-capability rule for tenant-owned objects, or reads are reference-only in the first release; read adapter for platform-managed objects | WP-7A.0 (reviewed at WP-0.4) | Replaces extension ADR-14 "Conditional scanning"; scanning is mandatory for anything the platform serves |
| 18 | **S3-compatible provider allowlist and probe minimums** | WP-7A.1 in production | Renumbered from extension ADR-15; development and staging may probe unknown providers |
| 19 | **Public media delivery to readers** | Deferred | Renumbered from extension ADR-16; changes data class and edge cost; not in the first release |
| — | Renderer-container ADR (pinned JRE/Graphviz/font image digest) | WP-0.7, PR #2 promotion | Owned by the architecture owner inside WP-0.4; G0 ratifies rather than first authorizes it |

Open questions that are not ADRs but block G0: the `tenant.data-holding.changed`
DATA-23 bootstrap lane noted in PR #2; named owners for every RACI row; the
license decision for the repository.

## 7. Gate evidence summary

The project plan holds the full exit criteria. This table is the checklist a
gate review opens with; a gate is not passed by merged code but by accepted
evidence.

| Gate | Opens | Must-have evidence (abridged) | Sign-off |
| --- | --- | --- | --- |
| G0 | M1 | 100% capability disposition; workload, skew and tenant-impact thresholds; ADR-1..15 accepted or rejected, ADR-16..19 drafted and reviewed; renderer ADR accepted and current views reviewed; named owners; TCO and first context; reconciled package on `main` | Architecture, product, security, platform, data owners |
| G1 | M2 | Static Arm `bootstrap` in sandbox; analyzer with `TenantId`/`DataScope` and adapter-placement rules; contract toolchain with secret-pattern gate; OIDC allow/deny; SAM canary/rollback; Tenant A/B/Platform fixtures | Platform and domain architecture owners |
| G2 | M3, M7A pre-work | One scoped effect under duplicate/crash; tenant-bound auth and bootstrap token; tenant-leading data/object/event/cache; fair queues and admission; encrypted rule targets; object validation chain; lifecycle fences and receipts; recovery-safety alarms; tenant-selective restore; signed promotion | Security, SRE, domain, data owners |
| G3 | M4 | Tenant A/B/Platform EPDK serializer/security parity; latency/skew/cost/availability targets met in the cloud | Product and platform owners |
| G4 | M5, early Acquisition cohort | Source policy, receipt parity, error classification, DLQ/replay/reconciliation | Domain and data owners |
| G5 | M6, M7A | Content/dedup parity; model quality/schema/DLP/budgets/HITL; object gate rerun for activated contexts | Editorial/content and security owners |
| G6 | M7 | Zero duplicate or reordered publication across injected failures; receipt-before-provider; distinct SafetyLaneIds; reconciled `uncertain` outcomes | Product, security, SRE owners |
| G7A | G7 | Zero cross-tenant object/secret access; zero credential values anywhere; multipart abort cleanup; capability regression handling; confirmed-only correlation; object gate rerun; Media holdings in offboarding/restore drills; cost worksheet; SLO-MEDIA owners | Security owner, Media owner, platform owner |
| G7 | M8 | CPO/catalog invariants; every remaining capability dispositioned; no broad admin API; G7A accepted | Product owner, domain owners |
| G8 (per cohort) | next cohort | Scope classification; snapshot/delta/reference reconciliation; exactly one writer; authority and placement epochs; rollback rehearsed | Domain, data, SRE, security owners |
| G9 | production/decommission | SLO and noisy-neighbor soak; isolation, offboarding, selective restore; ORG-11 safety tail; identity DR; security/cost/quota/canary; legacy retention/deletion approval | Product, data, security, SRE owners |

## 8. Risks introduced or sharpened by this roadmap

The RAID register (R-01..R-19) stays authoritative; the following are proposed
additions to it, with the extension documents' three Media risks folded in.

| ID | Risk | Trigger | Response |
| --- | --- | --- | --- |
| R-20 | Extension documents are applied verbatim, reintroducing a `platform` sentinel, `custom:tenant_id` or presigned-GET reads that the Pool baseline forbids | Any pull request touching tenancy or Media before WP-0.0 merges | WP-0.0 is the only permitted vehicle; WP-1.2 analyzer and contract checks reject sentinel scopes and S3 capabilities in responses |
| R-21 | Tenant credential compromise or revocation on a live connection | Probe failure, access alarm, tenant report | ADR-16 rotation/revoke procedure; connection suspended; every use audited without values; tenant administrator notified (extends RB-14 break-glass) |
| R-22 | S3-compatible provider behaviour diverges from probed capabilities (URL expiry, checksums, consistency) | Capability regression or reconciliation false drift | Capability profile downgrade and alarm; provider allowlist (ADR-18); transient-drift classification before reporting |
| R-23 | Import-to-validate copies for models B/C exceed Lambda time/memory budgets | Object-size distribution from WP-0.2 | Size bound per class at session creation; Conditional Fargate copy path decided in ADR-17 before M7A |
| R-24 | M7A competes with M6/M7 for the single dashboard build slot and security review capacity | Parallel milestones after G5 | Schedule the slot explicitly at the G5 rebaseline; if capacity is short, M6 precedes M7A |
| R-25 | ID and diagram numbering collisions between concurrent documentation branches (PR #2, WP-0.0) | Two open branches allocating IDs | Allocate IDs from `main` only after rebasing; WP-0.0 lands after PR #2's disposition |
| R-26 | The current platform's open readiness items (REL-001 MongoDB HA, REL-002 TLS/auth, REL-003 PITR and restore, PLAT-002 durable inbox coverage, PLAT-005 managed secrets, PLAT-011 explicit `schemaVersion`/`aggregateVersion`, DDD-EDA-025/029) remain open while Node stays authoritative for uncut cohorts, weakening M8 reconciliation, rollback and fence guarantees; the current backlog ranks G0 (ARCH-001) P2 behind those P0 items, so M0 capacity is contended | Any cohort cutover whose Node-side context lacks a durable inbox and fence adapter; any restore drill that depends on Mongo PITR; admission of the legacy envelope translator before PLAT-011 lands | Track the items as program dependencies from WP-0.1; a cohort's G8 requires the Node fence/inbox adapter (LEG-01/03) for its contexts; rollback windows require REL-003 evidence; the WP-1.3/WP-4.4 legacy translator requires PLAT-011; the product owner sequences REL-001..003 against M0 explicitly at the first rebaseline; owners named at G0 |
| R-27 | The current platform repository carries pre-Pool copies of this package (`docs/aws-serverless/`, `docs/GO_AWS_SERVERLESS_REPOSITORY_PLAN.md`) and its `README.md`, `ROADMAP.md`, `BACKLOG.md` (ARCH-001) and `docs/README.md` link to them; reviewers and tooling may cite stale rules (no tenancy, single-context cutover) | Any reference to the agent repository's package copies | The serverless repository is canonical; replace the copies with pointers (or exclude them from the project sync) and repoint the four index files; note the precedence in both README files |

## 9. Start-now backlog

Ordered, with the blocking relation that justifies the order. Everything here
is inside M0 and requires no G0 approval, no code and no AWS resource.

1. **Decide PR #2.** Rebase and merge as source-only proposals, or close it and
   carry its catalogue into WP-0.7. Unblocks stable DIA numbering for WP-0.0.
2. **Open the WP-0.0 branch.** Add this roadmap, the development plan, the
   NFR register, the principles and the Media architecture revision 2 to
   `docs/aws-serverless/` and the document-set table; apply deltas revision 2
   to the package documents; leave `TENANCY_FOUNDATION.md` out of the
   repository (the superseded pointer lives in the project); add DIA-039 as a
   source-only proposal; run `python3 scripts/verify_artifacts.py` and
   `scripts/verify_rendered_diagrams.sh`; regenerate the manifest; request
   CODEOWNER review. Unblocks WP-0.3, WP-0.4 and WP-0.7.
3. **Retire the stale package copies.** Replace `docs/aws-serverless/` and
   `docs/GO_AWS_SERVERLESS_REPOSITORY_PLAN.md` in the current platform
   repository with pointers to the serverless repository (or exclude them from
   the project sync) and repoint `README.md`, `ROADMAP.md`, `BACKLOG.md`
   (ARCH-001) and `docs/README.md`, so reviewers cannot cite pre-Pool rules
   (risk R-27).
4. **Draft ADR-16 and ADR-17** with the default rules in section 6, and stubs
   for ADR-18/19. Unblocks WP-0.4 acceptance and M7A entry conditions.
5. **Start WP-0.1 and WP-0.2 in parallel with steps 2–4.** Extend the fixture
   manifest with the Media dimensions and record every numeric threshold before
   any benchmark runs. Unblocks WP-0.5 and ADR-1/12.
6. **Complete WP-0.3.** Normalize the register, add the revised MEDIA rows,
   remove duplicate TEN rows, and fill named owners. Named owners are a G0
   blocker by rule.
7. **Run WP-0.4.** Accept or reject ADR-1..15 and 16/17; accept the
   renderer-container ADR; resolve the DATA-23 bootstrap-lane question.
   Unblocks WP-0.7 and the G0 review. ADR-0001..0015 are authored and carry
   `Status: Proposed`; authoring is not acceptance, and the owner's accept or
   reject decision is what closes G0 evidence row 6. Recording the identity
   ADR (ADR-6) is what releases WP-0.8 and is also what lets NFR-SEC-001 leave
   `Decision pending` and NFR-SEC-002, NFR-TEN-004 and NFR-SEC-009's TTL values
   leave `Proposed`; until then the token class, token lifetime, staleness
   window and capability TTLs are all open.
7a. **Allocate and own WP-0.8.** Name the joint security and API owner and
   schedule the grant, client-scope change and IDOR fixture per endpoint. It
   blocks G3, not G0, so it is scheduled here and proved at M3.
8. **Run WP-0.5 and WP-0.6.** Benchmark against pre-recorded thresholds and
   record the first-context go/no-go.
9. **Run WP-0.7.** Generate current source/render views under the pinned
   renderer, including DIA-039; raise verifier counts in the same pull request.
10. **Hold the G0 review** against section 7. On pass, execute WP-1.1 and WP-1.4
   on the same day; on fail, rebaseline M0 with the failing evidence named.

## 10. Governance and rebaseline rules

- This roadmap is rebaselined after G0 and after every gate and cohort cutover,
  in the same pull request that records the gate evidence.
- Sequence changes need the same reviewers as the affected gate; an overlap from
  section 3.2 is invoked in writing with its condition satisfied.
- Progress is reported as gate evidence accepted, requirements verified by
  priority, open decisions, and isolation/skew/lifecycle indicators — never as
  percentage complete or calendar burn-down.
- No schedule pressure changes an authority, security, recovery, or irreversible
  publication gate without an explicit, owned risk acceptance recorded in the
  RAID register.
