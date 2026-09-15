# Tenant Access Implementation Plan

Status: Proposed route-to-operation matrix and implementation sequence for
every current business capability, organised by the tenant access class it
receives in the pooled target; seeds the WP-0.1 disposition report and the
WP-0.3 grant register; nothing here is authorized before its gate

Last reviewed: 2026-09-08

Inputs: the current-platform API catalogue evidence of 2026-09-08
(`COPUR/daily-ev-news-agent` at `07fc717`: 13 contexts, 129 REST endpoints,
11 MCP tools, 16 broker topics, 48 collections, 3 scheduled jobs, two
authentication modes), the [target API operation BOM](DOMAIN_AND_INTEGRATION_ARCHITECTURE.md)
(section 6), the current capability disposition (section 12), the
[Pool identity and authorization rules](POOL_MULTI_TENANT_ARCHITECTURE.md)
(section 5) and the [Implementation roadmap](IMPLEMENTATION_ROADMAP.md).
Every current route receives exactly one disposition (`port`, `edge-alias`,
`retain`, `companion`, `defer`, `retire`); omission is not a disposition.

## 1. Tenant access classes in the target

The current platform has two modes: a legacy internal session where most
reads and many writes are unauthenticated behind a private network, and an
OAuth 2.1 + DPoP mode with eleven route scopes and no tenant concept. The
target replaces both with six access classes. Every business capability
below is assigned to exactly one.

| Class | Who | Token or principal | Scope | How authority is derived | Examples |
| --- | --- | --- | --- | --- | --- |
| **T** Tenant-member business route | Tenant users and tenant M2M clients | Business access token with immutable `tenant_id`, membership version, placement, recovery epoch | `TenantScope(tenantId)` | `TenantContext` from verified token plus `tenant-admission-api` decision; a tenant value in the path is only a consistency assertion | `GET /v1/articles`, `POST /v1/sources`, `POST /v1/publications/{id}/approvals` |
| **R** Tenant-member read of platform reference facts | Same as T | Same as T | Reads `PlatformScope` reference through an explicit version-bound reference; never writes it | Query projections of platform facts, admission-checked per tenant | `GET /v1/cpo/stations`, `GET /v1/platform/sources` (read view) |
| **P** Platform-administration route | Platform operators | Separately allowed client and platform-operator grant; MFA, TTL, reason, audit | `PlatformScope`, or an explicit `TenantScope(target)` resolved through Tenant Management | The adapter parses the explicit target, resolves lifecycle/placement/epochs, constructs the trusted scope and audits actor, target, reason | `POST /v1/platform/tenants`, `PUT /v1/platform/sources/{id}`, `POST /v1/platform/cpo/syncs` |
| **B** Bootstrap route | Any authenticated subject | Bootstrap token class with `ActorContext` only; no tenant, membership or grant claim | none | Exact-subject membership projection; admission port verifies before a business token is issued | `GET /v1/session/memberships`, `POST /v1/session/tenant-selections` |
| **S** System principal | Schedulers, dispatchers, workers, fan-out planners | `SystemPrincipal` (service, policy version, one command family); no actor, no membership | Scope of the envelope it processes, re-admitted per tenant | Canonical envelope validated (schema, producer, scope, cell, policy version, idempotency) then `NewSystemTenantContext` | EventBridge Scheduler → `source-scheduler`, `outbox-dispatcher`, `content-worker` |
| **U** Unauthenticated bounded | Anyone | none | none | Status-only body; no dependency details | `GET /v1/health` |

Rules that apply across classes:

- Grants use the colon grammar of the operation BOM: `<context>:<capability>`
  or `<context>:<capability>:<verb>` (`news:read`, `sources:admin`,
  `publication:approve`, `platform:tenants:admin`). The Media document's dot
  names (`media.read`) and the repository fixtures' `content.read` are
  normalised to this grammar in WP-0.3; ADR-0006 records it.
- A read grant never implies a write grant; a tenant grant never implies a
  platform grant; a platform-operator grant never relabels tenant data as
  platform scope (P-06, P-07).
- Model output never holds any class; a model task is a bounded call inside
  a T or S flow whose result a human or deterministic validation decides
  (P-23).
- Every class T/R/P/S boundary ships with Tenant A, Tenant B and Platform
  positive and negative fixtures before it is merged (P-08).

## 2. How a tenant obtains access

The order is fixed; no step can be skipped or reordered by a client.

1. **Provision** (class P, `platform:tenants:admin`): `POST /v1/platform/tenants`
   returns `202` after the `PLATFORM#ORCH` pending item and the
   `TENANT_BOOTSTRAP` safety intent commit; the broker alone executes the
   single `TENANT_BOOTSTRAP_TRANSITION` that creates the `TenantAccount`,
   entitlement profile, holdings and the first placement. Only after the last
   holding-registration transaction is the tenant `active`.
2. **Membership** (class T for a tenant administrator, `tenant:memberships:admin`,
   or class P at first provisioning): `POST /v1/tenant/memberships` adds a
   subject with a grant set; grant additions are one-scope increases,
   reductions are receipt-gated.
3. **Authenticate** (identity provider per ADR-0006): the subject receives a
   bootstrap token with `ActorContext` only.
4. **Discover and select** (class B): `GET /v1/session/memberships` lists the
   exact subject's memberships from the derived `SUBJECT#` projection;
   `POST /v1/session/tenant-selections` asks the admission port to verify the
   exact subject, tenant, lifecycle and versions in authoritative storage,
   then issues the business token bound to that tenant.
5. **Use** (classes T and R): every request maps the verified token into an
   immutable `TenantContext`, checks lifecycle, membership freshness,
   entitlement, resource scope, command and expected version, and only then
   invokes a scope-first port.
6. **Change** (classes T and P): membership reductions, suspension, placement
   moves, exports and offboarding increment the relevant epoch; stale
   contexts are refused at admission before any repository or provider call.

Entitlement keys reserved in M2 so that later contexts need no schema change:
requests per window, backlog and in-flight work, source count and fetch rate,
model calls/tokens/spend, publication attempts, newsletter versions, storage
connections, bytes, objects, max object size, MIME classes, concurrent
sessions.

## 3. Route-to-operation matrix by context

Columns: current surface (from the catalogue, with its current scope), target
disposition, target operation or deployable, access class, grant, work package
and gate. `retain` means the capability stays in the Node platform (or as a
local adapter) and is not rebuilt; `companion` means a separately decided
non-Lambda runtime; `edge-alias` is a time-bounded path alias at the edge.

### 3.1 Source acquisition (core) → Acquisition context

| Current surface (scope) | Disposition | Target operation / deployable | Class | Grant | WP / gate |
| --- | --- | --- | --- | --- | --- |
| `GET /sources`, `/sources/page` (baseline) | port | `sources.list` on `query-api` (read model, secrets never projected). **Implemented** as the use case `ListPolicies`, whose summary omits the endpoint and user agent: a listing is an inventory, not a way to read every source's configuration | T | `sources:read` | WP-4.1 / G4 |
| `GET /sources/health` (baseline) | port | `sources.health` projection from `AcquisitionRun` outcomes | T | `sources:read` | WP-4.4 / G4 |
| `POST /sources`, `PUT /sources/{id}`, `POST .../toggle`, `DELETE /sources/{id}` (sources:manage) | port | `sources.create`, `sources.change` on `source-api`; toggle and delete become `SourcePolicy` disable transitions with expected version. **Implemented** as register, subscribe, enable, disable and revise-compliance, each re-checking the promises at the moment it acts (ADR-0022 sibling work; no route yet) | T | `sources:admin` | WP-4.1 / G4 |
| `POST /sources/test-scrape` (sources:manage, X) | port | `sources.probe` on `source-api` → `202` + status; executes on `source-fetch-worker` under the policy's compliance attributes; nothing persisted | T + S | `sources:admin` | WP-4.2 / G4 |
| `GET /x/preview`, `POST /x/api-request` (sources:manage, X/R) | defer | X read connector waits for the X publishing port and the ADR-9 external-source compliance decision | T | `sources:admin` | WP-6.6 or retire at WP-7.4 |
| `GET /taxonomy/packs` (baseline, unowned) | port | `platform.taxonomy.get` read of a `PlatformSourceDefinition`-adjacent reference set | R | `news:read` | WP-5.1 / G5 |
| `GET /scraper-improvements/proposals/page` (baseline) | port | `sources.proposals.list` on `query-api` | T | `sources:read` | WP-5.4 / G5 |
| `POST /scraper-improvements/proposals/from-run` (sources:manage, X) | port | model task `source.proposal.v1` through the model gateway; proposal only, no implementation or deploy authority | T + S | `sources:admin` | WP-5.4 / G5 |
| `PATCH .../proposals/{id}/decision` (sources:manage) | port | `sources.proposals.decide` human decision; the current implementation-dispatch command is **retired** (no sandbox executor in the target) | T | `sources:admin` | WP-5.4 / G5 |
| Topics `news.raw.ingested`, `ingestion.completed` | port | `raw.item.accepted.v1` (EVT-ACQ-001), `acquisition.run.completed.v1` (EVT-ACQ-002) through the scoped outbox | S | — | WP-4.3 / G4 |
| Topic `scraper.improvement.implementation.requested.v1` | retire | Proposal-only model task; no implementation queue | — | — | WP-5.4 |
| Schedule `news_sources_poll` (node-cron) | port | EventBridge Scheduler → `source-scheduler` (S) → `acquisition.run.requested.v1` per due tenant policy; platform due sources via `PLATFORM#DUE` index | S | service allowlist | WP-4.2 / G4 |
| Collections `sources`, `raw_items` | port | `SourcePolicy` (tenant), `PlatformSourceDefinition` (platform), `AcquisitionRun`, `RawItemReceipt`; classification at M8 scope classification | — | — | WP-8.x |
| Collection `scraper_improvement_proposals` | port | `SourceImprovementProposal` (tenant) | — | — | WP-5.4 |

Platform side: licensed or shared sources become `PlatformSourceDefinition`
under `PUT /v1/platform/sources/{sourceId}` (class P, `platform:sources:admin`)
on `platform-source-api`; a tenant subscribes to an exact definition version
through `sources.change`.

### 3.2 Content and editorial (core) → Content context

| Current surface (scope) | Disposition | Target operation / deployable | Class | Grant | WP / gate |
| --- | --- | --- | --- | --- | --- |
| `GET /articles/page`, `GET /articles/{id}` (baseline) | port | `articles.list`, `articles.get` on `query-api`; tenant-leading `STATE#<state>#<day>` projection | T | `news:read` | WP-5.1 / G5 |
| `GET /article-variants/page`, `/{id}` (baseline) | port | `articles.variants.list/get` on `query-api` | T | `news:read` | WP-5.1 / G5 |
| `PATCH /articles/{id}/status` (news:write) | port | `articles.review` on `content-editorial-api` (FN-API-16); explicit transition table, expected revision, unique review command. **Implemented** as `/v1/tenants/{tenantId}/articles/{id}/{submit-for-review,rejection,approval,publication,archival}` under ADR-0022, with `editorial:review` enforced at the use-case boundary | T | `editorial:review` | WP-5.1 / G5 |
| `POST /articles/{id}/enrich`, `POST /articles/enrich/backfill` (news:write, X) | port | `articles.enrich` → `202`; `content-worker` (S) fetches under the source policy's compliance attributes; backfill is a bounded Workflow run | T + S | `editorial:review` | WP-5.2 / G5 |
| MCP `search_business_news` (read-only) | retain | Business-intelligence MCP stays a local read-only adapter or is rebuilt on `articles.list` later | — | — | WP-7.4 disposition |
| Topic `dedup.run.requested` | port | `dedup.run.requested.v1` (CMD-DED-001) to `dedup-worker` | S | — | WP-5.3 / G5 |
| Collection `articles` | port | `Article` aggregate with revisions; variants as child values; embedded signals as projection | — | — | WP-8.x |

### 3.3 Deduplication (supporting) → Duplicate resolution context

| Current surface (scope) | Disposition | Target operation / deployable | Class | Grant | WP / gate |
| --- | --- | --- | --- | --- | --- |
| `GET /clusters/{id}` (baseline) | port | `clusters.get` on `query-api`. **Implemented** as `ListClusters`, returning each cluster's members and its primary | T | `pipeline:read` | WP-5.3 / G5 |
| `GET /dedup-engine/runs/latest`, `/health`, `/schema` (baseline) | port / retire | `runs.get` via Workflow for the latest dedup run; `/schema` retired (contract lives in `contracts/`). **Implemented** as `GetRun`, which reports the threshold the pass decided under alongside its counts | T | `pipeline:read` | WP-5.3 / G5 |
| `POST /dedup-engine/runs` (news:write) | port | `runs.start` with stage `dedup` on `operations-api`, `202`. **Implemented** as `RunDedup` under ADR-0024; no route yet | T | `pipeline:run` | WP-5.3 / G5 |
| Topics `dedup.candidates.loaded`, `clustering.completed`, `persistence.completed`, `run.failed` | retire | Internal step events stay local to the worker; only `dedup.run.completed.v1` (EVT-DED-001) is published | S | — | WP-5.3 |
| Collections `dedup_clusters`, `dedup_runs` | port | `DuplicateCluster` and `DedupRun` (both tenant), plus a member reservation row that makes "an article is in at most one cluster" a storage fact | — | — | WP-8.x |
| No current surface | new | `proposals.list` and `proposals.answer`. A model may propose a merge the deterministic rules did not make; only a person may answer, and a service principal is refused outright (ADR-0024, P-23) | T | `pipeline:read` to list, `editorial:review` to answer | WP-5.3 / G5 |

### 3.4 Publishing (core) → Publishing context

| Current surface (scope) | Disposition | Target operation / deployable | Class | Grant | WP / gate |
| --- | --- | --- | --- | --- | --- |
| `GET /posts/latest`, `GET /posts/{date}` (baseline) | port | `publications.get` and a `publications.list` projection on `query-api` | T | `publication:read` | WP-6.3 / G6 |
| `POST .../prepare-x-post` (news:write, X) | port | `publications.prepare` on `publishing-api`: content revision and hash, idempotency key, `pending_approval` reservation; model rewrite is a bounded gateway task | T | `publication:prepare` | WP-6.1 / G6 |
| `POST .../approve-and-post-to-x` (news:write, X) | port | `publications.approve` (actor-bound, exact hash/version/expiry) → `202`; safety-intent outbox → Q-30 receipt → `x-delivery-safety-continuation`; zero duplicate publication | T + S | `publication:approve` | WP-6.2 / G6 |
| `POST .../post-to-x`, `POST .../news/{id}/post-to-x` (409 stubs) | retire | Bulk and direct publish never existed in the target | — | — | WP-7.4 |
| `GET /posted-news/page` (baseline) | port | `publications.attempts.list` ledger projection | T | `publication:read` | WP-6.3 / G6 |
| `POST /oauth/x/connect`, `GET /oauth/x/status`, `POST /oauth/x/refresh`, `DELETE /oauth/x/connection` (system:secrets) | port | `publisher-connections.*` on `publishing-api`: per-tenant `PublisherConnection` with KMS-encrypted token envelope; OAuth exchange and refresh follow the receipt barriers | T | `publication:connections:admin` (new) | WP-6.4 / G6 |
| `GET /oauth/x/callback` (pre-auth) | port | Callback lands on `publishing-api` bound to the encrypted PKCE attempt; `callback_received → safety_dispatch_pending → …` | U → T | state-bound | WP-6.4 / G6 |
| MCP `list_tesla_x_approval_queue`, `prepare_tesla_x_drafts`, `review_tesla_x_draft`, `publish_tesla_x_draft` (editorial scopes) | retain | Editorial HITL MCP stays a local operator adapter calling `publications.*` with the operator's business token; Sampling stays client-side | T via adapter | `publication:prepare/approve` | WP-7.4 disposition |
| MCP `get_daily_business_brief`, resource `business://daily/latest` | retain | Local read-only adapter over `publications.get` | — | — | WP-7.4 |
| Editorial MCP Streamable HTTP listener (127.0.0.1:3001) | companion | Stateful MCP does not fit Lambda; App Runner or Fargate decision deferred | — | — | ADR pending |
| Collections `daily_posts`, `posted_news`, `x_oauth_attempts`, `x_oauth_connections` | port | `DailyPublication`, `PublicationAttempt`, `ExternalEffectRecoveryRecord`, `PublisherConnection` (all tenant) | — | — | WP-8.x |

### 3.5 Newsletter (supporting) → Newsletter context

| Current surface (scope) | Disposition | Target operation / deployable | Class | Grant | WP / gate |
| --- | --- | --- | --- | --- | --- |
| `GET /newsletter/documents/latest`, `/page`, `/{id}`, `/{id}/versions` (baseline) | port | `newsletters.list/get/versions` on `query-api`. **Implemented** as `ListNewsletters`, `GetNewsletter` and `GetVersion`; the listing omits the body and the item list | T | `newsletter:read` (new) | WP-6.3 / G6 |
| `GET /newsletter/news/{id}/x-publishing-context` (baseline) | port | Joined projection over Publishing facts; consumed, never queried cross-context | T | `newsletter:read` | WP-6.3 / G6 |
| `POST .../save-draft`, `.../rollback` (news:write) | port | `newsletters.create-version` (immutable versions; rollback creates a new version from an old one). **Implemented** as `AddVersion` and `RollBack` under ADR-0025; the body is hashed by the use case and stored behind its own port | T | `newsletter:edit` | WP-6.1 / G6 |
| `POST .../refine`, `.../approve-convert-tr` (news:write, X) | port | Bounded model task `newsletter.refine.v1` via the gateway → new version; conversion approval is a human `newsletters.approve`. **Partly implemented**: a model-written version records both the model and the person who asked, and a service principal is refused every approving and sending path. The gateway call itself is not built | T + S | `newsletter:edit`, `newsletter:approve` | WP-6.1 / G6 |
| `POST .../authorize`, `.../news/{id}/approval`, `.../manual-posted`, `.../delete` (news:write) | port | `newsletters.approve` (exact version and item revisions); manual-posted and delete are explicit lifecycle transitions. **Implemented** as `Approve`, `MarkSent` and `Archive`. Delete is archival: the history stays readable, because removing it would destroy the record of what readers received | T | `newsletter:approve` to approve and send, `newsletter:edit` to archive | WP-6.2 / G6 |
| Collection `newsletter_documents` | port | `NewsletterDocument` with immutable versions, plus a body row addressed by the hash of its own bytes so storing one is idempotent | — | — | WP-8.x |

### 3.6 CPO pricing (core) → CPO intelligence context

The legacy CPO `tenantId` is a `CpoExecutionShardId`, never a `TenantId`.
Platform facts (operators, stations, tariffs) are `PlatformScope`; tenant
overlays (`CpoWatch`, `TariffComparison`) are `TenantScope`.

| Current surface (scope) | Disposition | Target operation / deployable | Class | Grant | WP / gate |
| --- | --- | --- | --- | --- | --- |
| `GET /epdk/stations`, `/stations/id/{id}`, `/stations/search`, `/stationsmobile/search`, `/getMinMaxPrice`, `/brands`, `/cities/list`, `/districts/list/id/{id}` (baseline, live upstream calls) | port | `cpo.stations.list/get` and reference lists on `query-api` over platform `StationSnapshot` projections; strict read-only EPDK ACL; **first pilot** | R | `cpo:read` | WP-3.1–3.4 / G3 |
| `GET /cpo-pricing-engine/cpos`, `/cpos/{key}/latest`, `/history`, `/comparison/latest`, `/results/latest` (baseline) | port | `cpo.operators.list`, `cpo.tariffs.get/history` (platform snapshots) and `cpo.comparisons.get` (tenant overlay) on `query-api` | R / T | `cpo:read` | WP-7.1 / G7 |
| `GET /cpo-pricing-engine/notifications`, `POST .../notifications/{id}/ack` (baseline / cpo:manage) | port | `cpo.watches.notifications.list/ack` per tenant watch | T | `cpo:read`, `cpo:watches:write` | WP-7.1 / G7 |
| `GET/PUT /cpo-pricing-engine/source-configs/{key}`, `POST .../toggle` (cpo:manage) | port | `PUT /v1/platform/sources/{sourceId}` for the platform CPO source definition (class P); tenant watch preferences via `cpo.watches.change` | P / T | `platform:sources:admin` / `cpo:watches:write` | WP-7.1 / G7 |
| `POST /cpo-pricing-engine/cpos/{key}/review`, `POST .../review/batch` (cpo:manage, X) | port | `POST /v1/platform/cpo/syncs` → `202`; `cpo-platform-sync-worker` (S) scrapes under the platform definition's compliance attributes | P + S | `platform:cpo:admin` | WP-7.1 / G7 |
| `POST /cpo-pricing-engine/pipeline/tenants/run`, `.../sources/run`, `GET .../sources/plan`, `GET .../scaling` (pipeline:operate) | edge-alias → retire | Time-bounded alias translating `tenantId` to `CpoExecutionShardId` and the run to `cpo.sync`; removed after the CPO cohort cutover | P | `platform:cpo:admin` | WP-7.1, WP-8.x |
| `GET /cpo-pricing-engine/health`, `/schema` (baseline) | retire | Health is `GET /v1/health`; the schema lives in `contracts/` | U | — | WP-7.4 |
| Topics `pricing.scrape.*`, `pricing.aggregation.completed` | retire | Internal worker steps | — | — | WP-7.1 |
| Topic `pricing.notification.created` | port | `cpo.comparison.changed.v1` tenant fact after `platform-fanout-planner` admission per subscribed `CpoWatch` | S | — | WP-7.1 / G7 |
| Schedule `cpo_sources_hourly` | port | EventBridge Scheduler → `cpo-platform-sync-worker` (platform due sources) | S | service allowlist | WP-7.1 / G7 |
| 11 `cpo_*` collections | port | Platform: `OperatorProfile`, `StationSnapshot`, `TariffSnapshot`, policy snapshots; tenant: `CpoWatch`, `TariffComparison`; shard state → `CpoExecutionShardId` | — | — | WP-8.x |

### 3.7 Catalog (supporting) → Product catalog context

| Current surface (scope) | Disposition | Target operation / deployable | Class | Grant | WP / gate |
| --- | --- | --- | --- | --- | --- |
| `POST /catalog/imports` (catalog:manage) | port | `catalog.import` on `catalog-api` → `202`; import file through `uploads.*.catalog` and the object validation chain; immutable object hash. **Implemented** as `RequestImport`, `ReadChunk`, `ValidateImport` and `ActivateImport` under ADR-0028. The object hash is the idempotency key: the same file offered twice is one import | T | `catalog:admin` | WP-7.2 / G7 |
| `GET /catalog/products/{id}` (catalog:manage) | port | `catalog.products.get` on `query-api` (DynamoDB read model; Redis and Elasticsearch deferred). **Implemented** as `GetProduct` and `ListProducts`, which read the live version only and carry the import that stated each product | T | `catalog:read` (new) | WP-7.2 / G7 |
| `POST /catalog/migrations/reclassify`, `POST .../{runId}/rollback` (catalog:manage) | port | `catalog.reclassify` and `catalog.reclassify.rollback` governed commands (idempotency key, reason, confirmation). **Implemented** as `Reclassify` and `RollBack`, each previewing before it acts and requiring a confirmation phrase derived from that preview's digest. A reclassification derives a new validated version and does not activate it: a migration is two decisions | T | `catalog:admin` | WP-7.2 / G7 |
| `GET /catalog/health` (catalog actor) | retire | Covered by `GET /v1/health` and the operations projection | — | — | WP-7.4 |
| Topic `catalog.product.changed` | retire | **Not in the integration catalogue.** A fact per product for a whole import is an unbounded fan-out of internal steps, and EVT-CAT-001 already tells a read model that everything it holds for this tenant is superseded. ADR-0028 records the reasoning and this row is amended rather than left contradicting §7 of the domain document | — | — | WP-7.2 |
| 7 `catalog_*` collections | port | `CatalogImport` with its chunks, a `Catalog` holding the active-version pointer and activation history, and product rows keyed import-first so a newer version never overwrites an older one's rows; vendors, categories and warehouses as reference values | — | — | WP-8.x |

### 3.8 Workflow operations (platform) → Workflow Operations context

| Current surface (scope) | Disposition | Target operation / deployable | Class | Grant | WP / gate |
| --- | --- | --- | --- | --- | --- |
| `POST /pipeline/operations/preview`, `/prepare`, `/accept`, `GET .../{commandId}/status` (pipeline:operate) | port | `runs.start` on `operations-api` with the governed pattern (preview, digest-bound confirmation phrase, atomic command + audit + outbox, `202`, status URL) | T | `pipeline:run`, `pipeline:read` | WP-2.4 / G2, exercised at G4 |
| `POST /pipeline/run`, `/pipeline/run/async` (aliases) | retire | Callers move to `runs.start` | — | — | WP-7.4 |
| `GET /pipeline/runs/page`, `/{runId}`, `/{runId}/trace`, `/{runId}/output`, `/{runId}/logs/page` (pipeline:operate) | port | `runs.list/get` (authoritative Workflow state) plus evidence projections; logs come from structured log queries, never a Mongo log collection | T | `pipeline:read` | WP-2.4 / G2 |
| `POST /pipeline/runs/{runId}/recover` (pipeline:operate) | port | `runs.retry-stage` (failed stage identity, actor, reason, idempotency) | T | `pipeline:recover` | WP-2.4 / G2 |
| `GET /pipeline/preflight` (pipeline:operate) | port | `runs.preflight` read on `operations-api` | T | `pipeline:read` | WP-2.4 / G2 |
| `GET /system/logs/page`, `/recent` (pipeline:operate) | port | Tenant-scoped structured log query via the observability read adapter; platform-wide view is class P | T / P | `pipeline:read` / `platform:operations:read` (new) | WP-2.6 / G2 |
| `GET /scheduler/jobs`, `PUT /{jobId}`, `POST /{jobId}/run` (scheduler:manage) | port | EventBridge Scheduler schedules are IaC; `platform.schedules.list/change` on `operations-api` class P; "run now" is `runs.start` | P | `platform:schedules:admin` (new) | WP-2.4 / G2 |
| MCP `preview_pipeline_run`, `trigger_ingestion_pipeline`, `get_pipeline_run_status`, `retry_failed_sources`, `get_pipeline_business_report` | retain | Local pipeline-operations MCP stays a STDIO adapter calling `runs.*` with an operator business token | T via adapter | `pipeline:run/read/recover` | WP-7.4 |
| Topic `pipeline.operation.requested.v1` | port | `acquisition.run.requested.v1` and stage commands through the scoped outbox and `pipeline-starter` | S | — | WP-2.4 |
| Schedule `daily_pipeline` | port | EventBridge Scheduler → `pipeline-starter` (S) per tenant with an enabled schedule entitlement; tenant-fair due-work index | S | service allowlist | WP-2.4 / G2 |
| Collections `pipeline_runs`, `pipeline_operation_commands`, `pipeline_operation_audit`, `pipeline_logs` | port / retire | `PipelineRun` and command/audit ledger (tenant); `pipeline_logs` retired in favour of structured logs | — | — | WP-8.x |

### 3.9 Identity and administration (platform) → Tenant Management and identity provider

| Current surface (scope) | Disposition | Target operation / deployable | Class | Grant | WP / gate |
| --- | --- | --- | --- | --- | --- |
| `POST /authenticate`, `POST /logout`, `GET /business`, `GET /auth/policy` (internal session) | retire | Internal JWT is replaced by the identity provider's tokens and the bootstrap/business token classes (ADR-0006) | B | — | WP-2.5 / G2 |
| `GET /auth/passkeys/status`, `POST .../registration/options`, `.../registration/verify`, `.../authentication/options`, `.../authentication/verify` (pre-auth) | port | Passkeys migrate to the identity provider's WebAuthn after RP/origin/account-linking tests; no application-owned credential store | B | — | WP-2.5 / G2 |
| `GET /system/config`, `PUT /system/config/{key}` (system:config) | retire | Configuration is immutable typed IaC; per-tenant policy is `tenants.entitlements.change` (class P) | P | `platform:tenants:admin` | WP-2.5A / G2 |
| `GET /system/secrets`, `PUT /system/secrets/{key}`, `DELETE /system/secrets/{key}` (system:secrets) | retire | Secrets Manager with workload identity; per-tenant connection secrets are owned by the context that uses them (Publishing, Media) with masked previews only | — | — | WP-1.4 / G1 |
| `GET /system/setup-readiness` (baseline) | retire | Dashboard reads `GET /v1/health` and its own configuration | — | — | WP-7.4 |
| (new) | port | `tenants.provision`, `tenants.lifecycle.change`, `tenants.entitlements.change`, `tenants.placement.change`, `tenants.exports.create`, `tenants.offboarding-decisions.create` on `tenant-api` | P | `platform:tenants:admin/place/export/offboard` | WP-2.5A / G2 |
| (new) | port | `tenants.memberships.change` on `tenant-api` | T | `tenant:memberships:admin` | WP-2.5 / G2 |
| (new) | port | `session.memberships.list`, `session.tenant.select` on `session-api` | B | bootstrap class | WP-2.5 / G2 |
| Collections `internal_auth_*`, `runtime_secrets`, `runtime_leases` | retire | Identity provider, Secrets Manager, DynamoDB conditional leases | — | — | WP-8.x |

### 3.10 Event delivery, model gateway, migration, observability (platform)

| Current surface (scope) | Disposition | Target operation / deployable | Class | Grant | WP / gate |
| --- | --- | --- | --- | --- | --- |
| Eventing CLI (`eventing:dlq:replay`, status) and collections `event_outbox`, `event_dead_letters`, `event_replay_audit`, `event_dispatch_runs`, `event_consumer_offsets` | port | Per-context scoped outbox and inbox tables, `outbox-dispatcher`/`reconciler`, DLQs; `events.replay` on `operations-api` (original event reference, reason, target, unique replay ID) | T / P | `events:replay` | WP-2.2, WP-2.3 / G2 |
| `POST /local-llm/prompt`, `POST /local-llm/sessions`, `POST .../messages` (news:write) | retain | Local model chat stays a development adapter; production model use is only bounded gateway tasks inside T or S flows | — | — | WP-5.4 disposition |
| `GET /local-llm/runs/page`, `/{runId}`, `/sessions/page`, `/{sessionId}` (baseline) | retain | Same | — | — | WP-5.4 |
| Collections `ai_harness_runs`, `local_llm_prompt_runs`, `local_llm_chat_sessions` | port / retain | Model-task evidence per tenant through the gateway audit ledger; chat sessions retained locally | — | — | WP-5.4 |
| Data migration CLI, collection `data_migration_runs` | port | `migrations/` translators and per-cohort reconciliation evidence | P | `platform:migration:admin` (new) | WP-8.x / G8 |
| `GET /health` (bypass), `GET /ready` (pre-auth) | port | `GET /v1/health` status-only; readiness is the alias and canary health | U | — | WP-1.5 / G1 |
| `GET /health/verbose`, `/metrics`, `/system/metrics`, `/system/recovery`, `GET /stats` (system:operations / baseline) | port | Tenant-scoped counters as `query-api` projections (class T, `news:read`); platform-wide operations views class P through CloudWatch dashboards and `platform:operations:read`; no Prometheus listener | T / P | `news:read` / `platform:operations:read` | WP-2.6 / G2 |
| Internal metrics listener 127.0.0.1:9090 | retire | CloudWatch EMF | — | — | WP-2.6 |

### 3.11 Media and Documents (new context, no current surface)

Routes under `/v1/tenants/{tenantId}/media/...` from the
[Media architecture](MEDIA_AND_DOCUMENT_STORAGE_ARCHITECTURE.md) section 11
are class T with grants normalised to `media:read`, `media:upload`,
`media:delete`, `media:correlate`, `media:connections:admin`; the
`/v1/platform/media/...` routes are class P. They enter at WP-7A.0 after G2,
G5, ADR-0016 and ADR-0017.

## 4. Grant register (seed for WP-0.3)

| Grant | Class | Context | Operations | Current scope it replaces |
| --- | --- | --- | --- | --- |
| `news:read` | T | Content, Dedup, Observability | articles, variants, clusters, tenant counters | baseline reads |
| `editorial:review` | T | Content | `articles.review`, `articles.enrich` | `news:write` |
| `sources:read`, `sources:admin` | T | Acquisition | sources list/health, create/change/probe, proposals | baseline, `sources:manage` |
| `platform:sources:admin` | P | Acquisition (platform) | `platform.sources.change` | `cpo:manage` source configs, operator-only |
| `publication:read`, `publication:prepare`, `publication:approve`, `publication:connections:admin` | T | Publishing | posts, prepare, approve, publisher connections | baseline, `news:write`, `system:secrets` |
| `newsletter:read`, `newsletter:edit`, `newsletter:approve` | T | Newsletter | documents, versions, approvals | baseline, `news:write` |
| `cpo:read` | R / T | CPO intelligence | stations, operators, tariffs, comparisons, notifications | baseline EPDK and CPO reads |
| `cpo:watches:write` | T | CPO intelligence | watches, acknowledgements | `cpo:manage` |
| `platform:cpo:admin` | P | CPO intelligence (platform) | `cpo.sync`, shard aliases | `cpo:manage`, `pipeline:operate` |
| `catalog:read`, `catalog:admin` | T | Product catalog | products, imports, reclassify | `catalog:manage` |
| `pipeline:read`, `pipeline:run`, `pipeline:recover` | T | Workflow Operations, Duplicate resolution | runs, preflight, retries; dedup runs, clusters and merge proposals. Answering a merge proposal needs `editorial:review` instead, because a merge changes what readers see (ADR-0024) | `pipeline:operate` |
| `events:replay` | T | Workflow Operations | `events.replay` | CLI |
| `tenant:memberships:admin` | T | Tenant Management | memberships | — |
| `platform:tenants:admin`, `platform:tenants:place`, `platform:tenants:export`, `platform:tenants:offboard` | P | Tenant Management | provisioning, lifecycle, entitlements, placement, export, offboarding | `system:config`, internal admin |
| `platform:schedules:admin`, `platform:operations:read`, `platform:migration:admin` | P | Workflow, Observability, Migration | schedules, platform views, migration runs | `scheduler:manage`, `system:operations` |
| `media:*` | T / P | Media | per Media section 11 | — |

Bootstrap (class B) and unauthenticated health (class U) carry no grant.
System principals (class S) carry a service allowlist, never a grant.

## 5. Implementation sequence by access class

Each slice names its entry gate, what becomes reachable for a tenant, and the
evidence that closes it. Slices follow the roadmap's critical path; none
moves an authority or security gate.

| Slice | Entry | Access classes activated | Deployables | Business functions reachable per tenant | Exit evidence |
| --- | --- | --- | --- | --- | --- |
| 0 Foundation (now, ADR-0021 exception) | — | T for Content, Acquisition, Duplicate resolution, Newsletter, Workflow operations, Product catalog, CPO intelligence and Tenant Management, enforcing `news:read`, `editorial:review`, `sources:read`, `sources:admin`, `pipeline:read`, `pipeline:run`, `pipeline:recover`, `newsletter:read`, `newsletter:edit`, `newsletter:approve`, `catalog:read`, `catalog:admin` and `cpo:read` | `content-editorial-api` (FN-API-16) | Editorial drafting, revision, review, approval, publication and archival; source policies, platform subscriptions, bounded runs and hash-bound receipts; deterministic duplicate clustering with human-confirmed merges; newsletter issues with immutable versions and approvals bound to exact bytes; pipeline runs with caller-supplied idempotency; product catalogues with frozen versions and governed migrations; read-only CPO station and tariff projections; and tenant admission, lifecycle, placement and offboarding. All in memory; only Content has a route | `make verify`; per-layer coverage floors; the paired-tenant isolation suite |
| 1 Identity and tenancy substrate | G1 | B, P (tenant admin), S | `session-api`, `tenant-admission-api`, `tenant-api`, `query-api` health, outbox/inbox dispatchers, `pipeline-starter` | A tenant can be provisioned, given members and selected; no business data yet | G2: one scoped effect under duplicate/crash, tenant-bound auth, bootstrap token, fences, fair queues |
| 2 Read-only pilot | G2 | R | `query-api` with `cpo.stations.*`, EPDK read ACL, `cpo-platform-sync-worker` | Station and tariff reference reads with `cpo:read` | G3: Tenant A/B/Platform serializer and security parity; latency, skew, cost targets |
| 3 Acquisition shadow | G3 | T (`sources:*`), P (`platform:sources:admin`), S (scheduler, fetch worker) | `source-api`, `platform-source-api`, `source-scheduler`, `source-fetch-worker` | Tenant-owned source policies, probes, runs and receipts; platform source subscriptions | G4: source policy compliance, receipt parity, error classification, DLQ/replay |
| 4 Content, dedup, governed AI | G4 | T (`news:read`, `editorial:review`, `pipeline:*`), S | `content-api`, `content-worker`, `dedup-worker`, `llm-task-worker`, `operations-api` | Articles, reviews, enrichment, dedup runs, governed pipeline runs | G5: content/dedup parity; model schema, DLP, budgets, HITL |
| 5 Newsletter and publication | G5 | T (`newsletter:*`, `publication:*`) | `newsletter-api`, `publishing-api`, safety-intent producers and continuations | Newsletter versions and approvals; publisher connections; prepare and approve X posts | G6: zero duplicate or reordered publication; receipt before provider |
| 6 CPO overlays, catalog, administration | G6 | T (`cpo:watches:write`, `catalog:*`, `events:replay`), P (remaining) | `cpo-api`, `platform-cpo-api`, `catalog-api`, `operations-api` complete | Watches and comparisons, catalog imports and reclassification, replay, platform schedules | G7: CPO/catalog invariants; every remaining capability dispositioned |
| 6A Media | G5 + G2 | T (`media:*`), P (`platform:media:*`) | `media-api`, `object-upload-api-media`, `object-read-api-media`, workers | Storage connections, uploads, validated assets, correlations | G7A |
| 7 Cohort cutover | per cohort | authority switch only | migration translators | Each tenant cohort's context becomes authoritative in AWS after signed reconciliation | G8 per cohort |

Per slice, the definition of ready in the development plan applies, and the
following are mandatory before merge: a scope-first port for every operation,
the grant named in the OpenAPI contract under `contracts/openapi/`, inbound
adapter tests for missing, forged, stale, suspended, wrong-placement and
mixed-scope contexts, and the paired-tenant isolation test in
`test/tenantisolation/`.

## 6. Retire, defer and companion summary

- **Retire (never rebuilt):** internal JWT session and `/authenticate`;
  `/system/config` and `/system/secrets`; `/pipeline/run` aliases; the two
  `post-to-x` 409 stubs; `/dedup-engine/schema`, `/cpo-pricing-engine/schema`,
  `/cpo-pricing-engine/health`, `/catalog/health`, `/system/setup-readiness`;
  internal step topics (`dedup.*` internals, `pricing.scrape.*`,
  `ingestion.completed`); the scraper implementation queue; the internal
  Prometheus listener; `pipeline_logs` and the internal auth collections.
- **Defer (measured trigger or ADR first):** X read connector and
  `/x/api-request` (ADR-9); Redis and Elasticsearch projections; public
  media delivery (ADR-0019); browser-rendered scraping (isolated Fargate
  adapter if feed/API/HTTP fails).
- **Companion (non-Lambda runtime decision):** Streamable HTTP MCP listener.
- **Retain (stays local or in Node until its cohort cuts over):** all three
  MCP servers as local adapters over the `/v1` API; local model chat; the
  Node platform as sole authority for every uncut binding.

## 7. Open decisions this plan depends on

1. ADR-0006: identity provider and token binding (Keycloak/DPoP continuity
   versus Cognito), bootstrap and business token classes, grant claim
   format, and the colon grant grammar including the Media rename. It must
   settle how a **token** conveys grants. The `TenantAccessDecision` contract
   already carries them (a `grants` array in the colon grammar) and Content
   enforces `news:read` and `editorial:review`, so what remains for ADR-0006 is
   the claim format and the staleness window, not the vocabulary (ADR-0022).
2. WP-0.6: confirmation that the EPDK/CPO station read is the first pilot
   (slice 2).
3. ADR-9: external-source compliance for the X read connector.
4. The CPO shard alias retirement window (WP-7.1, WP-8.x).
5. Named owners for every grant family before G0 (WP-0.3).
