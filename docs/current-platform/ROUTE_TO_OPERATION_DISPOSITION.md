# Route-to-Operation Disposition

Last reviewed: 2026-09-09

Status: Proposed WP-0.1 disposition report. It records where every current
surface goes; it authorizes no port, alias, retirement or cutover. The
Node.js/MongoDB platform stays authoritative for every binding until its
named tenant/platform cohort and bounded context pass a signed cutover gate.

## 1. What this document is

`DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` section 6 requires that "WP-0.1 maps
every current route to one operation, temporary edge alias, retained
capability, companion, deferment, or retirement before G0", and section 12
adds that "omission is not a disposition". This is that matrix, plus the
assessment and the migration sequence that follow from it.

It answers three questions in order:

1. **Where does each current surface go?** Section 5, one row per surface,
   with its target context, target operation and disposition.
2. **What is wrong with the current shape that migration must not carry
   over?** Section 7, seventeen findings with evidence.
3. **In what order can this be done safely?** Sections 9 and 10 — the
   prerequisites inside the current platform, then the per-context waves and
   the gate each one has to pass.

## 2. Inputs and rules applied

| Input | Role |
| --- | --- |
| `API_CATALOGUE_BY_BOUNDED_CONTEXT.md` (evidence date 2026-09-08, `daily-ev-news-agent` @ `07fc717`) | The inventory being re-cut: 129 REST endpoints, 6 auxiliary listeners, 11 MCP tools / 2 prompts / 1 resource, 16 broker topics, 48 collections, 3 scheduled jobs, 30 outbound adapters |
| `docs/current-platform/API_CATALOGUE.md` | The frozen route-level snapshot; unchanged by this pass |
| `DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` §2, §5, §6, §7, §12, §13 | Target context map, command and event catalogues, target API operation BOM, capability disposition, collection migration map |
| `POOL_MULTI_TENANT_ARCHITECTURE.md` §3, §5, §12 | Scope vocabulary, admission and request propagation, current-platform-to-pool migration rules |
| `IMPLEMENTATION_ROADMAP.md` §2, §3, §4 | REC-01..REC-20 reconciliations, critical path, milestone content |
| `.claude/skills/ev-newsroom-domain-map`, `ev-ddd-context-design`, `ev-multi-agent-ownership` | Which context owns a fact, how a boundary is validated, how the waves divide across agents without colliding |

Rules applied, in precedence order:

1. **Pool is normative.** Where the current shape and the Pool baseline
   disagree, the current shape is the thing that changes.
2. **The owner of a fact decides where a route goes**, not the router file it
   happens to live in. Seven surfaces move context for this reason (section 3.2).
3. **A disposition is one of the six words** in section 4. Where a `port`
   also changes shape — path, method, synchronous to accepted, one call split
   into two — the change is named in its own column rather than invented as a
   seventh disposition.
4. **No route is assumed.** A surface with no target operation is recorded as
   a gap against the target BOM (section 8), not quietly dropped.

## 3. How the inventory changes when it is re-cut by target context

### 3.1 Context correspondence

| Current context | Endpoints | Target context(s) | Role in the target | Endpoints after re-cut |
| --- | --- | --- | --- | --- |
| SA Source acquisition | 14 | Acquisition | Core | 13 |
| CE Content and editorial | 7 | Content and editorial | Core | 8 |
| DEDUP Deduplication | 5 | Duplicate resolution | Supporting | 5 |
| PUB Publishing | 12 | Publishing | Core | 15 |
| NL Newsletter | 13 | Newsletter | Supporting | 10 |
| CPO CPO pricing | 26 | CPO intelligence | Core | 26 |
| CAT Catalog | 5 | Product catalog | Supporting | 5 |
| WF Workflow operations | 18 | Workflow operations | Generic | 15 |
| IAM Identity and administration | 15 | Identity and administration | Generic capability | 15 |
| EVT Event delivery | 0 | Event delivery | Generic platform | 0 |
| LLM Model gateway and harness | 7 | Model gateway | Generic platform | 7 |
| MIG Data migration | 0 | (workers and evidence, no API) | — | 0 |
| OBS Observability | 7 | Observability and read model | Generic platform | 10 |
| XCUT Composition root | 0 | (edge and static hosting) | — | 0 |
| — | — | **Media and Documents** | **Core** | **0 today** |
| — | — | **Tenant Management** | **Supporting** | **0 today** |
| — | — | **Recovery Safety Evidence** | Supporting | 0 today |
| **Total** | **129** | | | **129** |

Three target contexts have no current surface at all. Media and Documents is
Core in the target (`MEDIA_AND_DOCUMENT_STORAGE_ARCHITECTURE.md` §4.1) and
has no counterpart in a platform that stores no tenant media; Tenant
Management and Recovery Safety Evidence are the two contexts that exist
*because* the target is multi-tenant. Everything they own is net new, which
is the difference between porting a platform and migrating one.

### 3.2 What moved, and why

Seven surfaces, in the five rows below, change context when ownership rather
than file location decides.
Each one is an instance of the same test: the context that owns the *fact*
owns the route.

| Surface | Catalogued under | Owner in the target | Why |
| --- | --- | --- | --- |
| `GET /taxonomy/packs` | Source acquisition | **Content and editorial** | Content owns taxonomy and variants; Acquisition is a consumer of the packs, not their author |
| `GET /newsletter/news/:articleId/x-publishing-context` | Newsletter | **Publishing** | It returns approval and delivery state, which is Publishing's ledger; Newsletter owns versions, not delivery |
| `POST /newsletter/documents/:documentId/news/:articleId/approval` | Newsletter | **Publishing** | Approving one news item binds a content revision for external delivery — CMD-PUB-002, not a newsletter version |
| `POST /newsletter/documents/:documentId/manual-posted` | Newsletter | **Publishing** | Recording that an external effect happened is a delivery-ledger write |
| `GET /pipeline/runs/:runId/logs/page`, `GET /system/logs/page`, `GET /system/logs/recent` | Workflow operations | **Observability** | Workflow owns run and stage state; a log stream is telemetry |

`GET /clusters/:clusterId` and `GET /stats` were already catalogued against
their owning context rather than their router file, and stay where they are.

The pattern behind all seven is the one the domain map states directly: a
newsroom platform reads like one pipeline, so routes accrete onto whichever
router was open at the time. Re-cutting by owner is what makes the eventual
`/v1` contract reviewable by the people who own each context.

## 4. Disposition vocabulary

The six values are fixed by `DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` §12.

| Disposition | Meaning | Cutover consequence |
| --- | --- | --- |
| `port` | Becomes a `/v1` operation owned by a target context | Enters its context's wave; needs paired Tenant A / Tenant B / platform fixtures |
| `edge-alias` | The old path is served at the edge and translated to the canonical operation for a published window | Alias and its removal date are part of the cutover gate; never permanent |
| `retain` | Stays in the Node platform or on the operator workstation; not ported | Named as a retained capability with an owner; excluded from the `/v1` contract |
| `companion` | Needs a runtime the Lambda path does not provide; a separate deployment decision | Blocked on its own ADR before any code |
| `defer` | Deliberately outside the first serverless release | Recorded with the condition that would bring it back |
| `retire` | Removed; no target equivalent | Needs a caller check before the switch, not after |

A `port` row that also changes shape carries the change in the **Change**
column. Five change kinds recur and each has a reason in the target:

- `path` — the path names the wrong owner today.
- `method` — the target uses `PATCH` for partial policy change and `POST` for
  a named command.
- `→202` — the operation performs an external effect or an unbounded amount
  of work and becomes an accepted command with a durable receipt.
- `split` — one call currently does two things that must be separately
  authorized (the approval/delivery split is the important one).
- `scope` — the grant changes, because the target allocates a grant per
  operation rather than per router prefix.

## 5. The matrix

Effect column from the source inventory: R = read, W = writes state,
X = external side effect.

### 5.1 Acquisition (Core) — 13 surfaces

Target operations: `sources.create`, `sources.change`,
`platform.sources.change`; commands CMD-ACQ-001/002/003; events
EVT-ACQ-001/002.

| Current | Effect | Disposition | Target operation | Change | Note |
| --- | --- | --- | --- | --- | --- |
| `GET /sources` | R | port | `sources.list` (gap G-01) | scope | `sources:read`; auth payloads and config stay redacted |
| `GET /sources/page` | R | port | `sources.list` | — | Signed pagination token replaces skip/limit |
| `GET /sources/health` | R | port | `sources.runs.list` (gap G-02) | — | Today it reads Workflow's `pipeline_logs`; in the target Acquisition answers from its own acquisition-run terminal state |
| `POST /sources/test-scrape` | X | port | CMD-ACQ-002 with a dry-run mode | →202 | An API Lambda must not perform an unbounded upstream fetch in the request path (P-22, NET-08); returns a receipt and the preview arrives as a run result |
| `POST /sources` | W | port | `sources.create` | scope | `sources:admin`; idempotency key required |
| `PUT /sources/:sourceId` | W | port | `sources.change` | method, scope | `PATCH /v1/sources/{sourceId}` with expected policy version |
| `POST /sources/:sourceId/toggle` | W | port | `sources.change` | path, method | Enablement is a field of the policy, not a separate verb |
| `DELETE /sources/:sourceId` | W | port | `sources.change` (lifecycle `retired`) | method | A hard delete breaks the provenance chain from every raw item that references the source (A-12) |
| `GET /x/preview` | X | port | CMD-ACQ-002 dry-run | →202, scope | Also returns a dedup result today, which is Duplicate resolution's decision; the preview returns raw items only |
| `POST /x/api-request` | R | retire | — | — | An unsigned request builder is a developer tool, not a platform operation |
| `GET /scraper-improvements/proposals/page` | R | port | `sources.proposals.list` (gap G-03) | — | Advisory model-task evidence, `sources:read` |
| `POST /scraper-improvements/proposals/from-run` | X | port | CMD-AI-001 `model.task.requested.v1` | →202 | Proposal-only model task (§12) |
| `PATCH /scraper-improvements/proposals/:proposalId/decision` | W | port | `sources.proposals.decide` (gap G-04) | split | **The implementation-dispatch half does not port.** The decision records a human verdict and stops there (A-8) |

`GET /taxonomy/packs` leaves this context (section 3.2).

### 5.2 Content and editorial (Core) — 8 surfaces

Target operations: `articles.list`, `articles.get`, `articles.review`;
command CMD-CNT-001; model work through CMD-AI-001, which the model gateway
owns and Content produces; events EVT-CNT-001/002.

| Current | Effect | Disposition | Target operation | Change | Note |
| --- | --- | --- | --- | --- | --- |
| `GET /articles/page` | R | port | `articles.list` | — | Eventual projection with a signed pagination token and freshness marker |
| `GET /articles/:articleId` | R | port | `articles.get` | — | Projection plus exact revision |
| `POST /articles/:articleId/enrich` | X | port | CMD-CNT-001 | →202 | Full-text fetch and model work move to the content worker |
| `POST /articles/enrich/backfill` | X | port | CMD-WFL-001 | →202, path | A bounded backfill is a workflow run, not a content API call; Workflow issues the per-article commands |
| `PATCH /articles/:articleId/status` | W | port | `articles.review` | path, method | `POST /v1/articles/{id}/reviews` with `editorial:review`; the transition is a reviewed decision bound to an article revision |
| `GET /article-variants/page` | R | port | `articles.variants.list` (gap G-05) | — | — |
| `GET /article-variants/:variantId` | R | port | `articles.variants.get` (gap G-06) | — | — |
| `GET /taxonomy/packs` | R | port | `taxonomy.packs.list` (gap G-07) | path | Moves here from Source acquisition (section 3.2); packs are platform reference facts under `PlatformScope` |

### 5.3 Duplicate resolution (Supporting) — 5 surfaces

Target command CMD-DED-001; event EVT-DED-001.

| Current | Effect | Disposition | Target operation | Change | Note |
| --- | --- | --- | --- | --- | --- |
| `GET /clusters/:clusterId` | R | port | `dedup.clusters.get` (gap G-08) | — | `news:read` |
| `GET /dedup-engine/health` | R | retire | — | — | Component liveness is telemetry, not a public operation; `health.get` and the context's own alarms replace it |
| `GET /dedup-engine/schema` | R | retire | — | — | Publishing a persistence contract descriptor over HTTP has no target equivalent (A-10) |
| `GET /dedup-engine/runs/latest` | R | port | `dedup.runs.list` (gap G-09) | — | Run evidence stays immutable |
| `POST /dedup-engine/runs` | W | port | CMD-DED-001 | →202 | Accepted command with an idempotency key; the run result arrives as EVT-DED-001 |

### 5.4 Publishing (Core) — 15 surfaces

Target operations: `publications.prepare`, `publications.approve`,
`publications.get`; commands CMD-PUB-001/002/003; events EVT-PUB-001/002.
This is the context where an error is irreversible, so it carries the most
consequential shape change — every `split` in the matrix is here.

| Current | Effect | Disposition | Target operation | Change | Note |
| --- | --- | --- | --- | --- | --- |
| `GET /posts/latest` | R | port | `publications.list` (gap G-10) | path | The daily post is a publication projection |
| `GET /posts/:postDate` | R | port | `publications.list?date=` | path | — |
| `GET /posted-news/page` | R | port | `publications.list` | path, scope | `publication:read`; the delivery ledger is the authoritative status link |
| `POST /oauth/x/connect` | W | port | `publishers.connections.start` (gap G-11) | scope | Token lifecycle stays with delivery authority (§12); envelope is KMS-encrypted (DATA-19) |
| `GET /oauth/x/callback` | X | port | `publishers.connections.complete` (gap G-12) | — | Stays state-bound, one-time, TTL-limited and PKCE-verified; remains a pre-auth surface protected by its own protocol controls |
| `GET /oauth/x/status` | R | port | `publishers.connections.get` (gap G-13) | — | Sanitized metadata only; never a token |
| `POST /oauth/x/refresh` | X | port | `publishers.connections.refresh` (gap G-14) | →202 | Provider call moves to a worker with a receipt |
| `DELETE /oauth/x/connection` | W | port | `publishers.connections.revoke` (gap G-15) | — | Revocation is a lifecycle transition with audit, and it fences the safety sequence |
| `POST /newsletter/documents/:documentId/news/:articleId/prepare-x-post` | X | port | `publications.prepare` (CMD-PUB-001) | path, →202 | `POST /v1/publications`; the guarded rewrite is a model task, so preparation is accepted rather than synchronous |
| `POST /newsletter/documents/:documentId/news/:articleId/approve-and-post-to-x` | X | port | `publications.approve` (CMD-PUB-002) | path, split | **The split that matters.** Approval binds an exact content hash and stops; FN-EVT-12 routes `publication.approved.v1` to CMD-PUB-003 and FN-WRK-11A/B performs the delivery with a receipt continuation (A-6) |
| `POST /newsletter/documents/:documentId/news/:articleId/approval` | W | port | `publications.approve` | path | Moves here from Newsletter (section 3.2) |
| `POST /newsletter/documents/:documentId/manual-posted` | W | port | `publications.record-external-effect` (gap G-16) | path | Moves here from Newsletter; recording an effect that already happened still needs a receipt and an actor |
| `GET /newsletter/news/:articleId/x-publishing-context` | R | port | `publications.list?articleId=` | path | Moves here from Newsletter |
| `POST /newsletter/documents/:documentId/post-to-x` | R | retire | — | — | Disabled bulk stub, answers `409 hitl_draft_required` |
| `POST /newsletter/documents/:documentId/news/:articleId/post-to-x` | R | retire | — | — | Disabled direct-publish stub, same |

The path column tells its own story: nine of these fifteen live under
`/newsletter/...` or `/posts/...` today. The URL names the wrong owner, which
is how a reviewer ends up reading a publishing change in a newsletter pull
request (A-5).

### 5.5 Newsletter (Supporting) — 10 surfaces

Target operations: `newsletters.create-version`, `newsletters.approve`;
command CMD-NWS-001; event EVT-NWS-001.

| Current | Effect | Disposition | Target operation | Change | Note |
| --- | --- | --- | --- | --- | --- |
| `GET /newsletter/documents/latest` | R | port | `newsletters.list` (gap G-17) | — | — |
| `GET /newsletter/documents/page` | R | port | `newsletters.list` | — | The language filter loads up to 5000 documents in memory today; the target filters in the projection |
| `GET /newsletter/documents/:documentId` | R | port | `newsletters.get` (gap G-18) | — | — |
| `GET /newsletter/documents/:documentId/versions` | R | port | `newsletters.versions.list` (gap G-19) | — | Versions are immutable |
| `POST /newsletter/documents/:documentId/save-draft` | W | port | `newsletters.create-version` | method, path | Every edit is a new version with a base-version reference and an idempotency key; there is no in-place draft |
| `POST /newsletter/documents/:documentId/refine` | X | port | CMD-AI-001 | →202 | Model output is advisory and cannot advance a version by itself |
| `POST /newsletter/documents/:documentId/approve-convert-tr` | X | port | CMD-AI-001 then `newsletters.approve` | split, →202 | **Also drops a boundary violation:** it calls `markSourcesFetchedForRun` in Workflow through an injected dependency; in the target Newsletter publishes a fact and Workflow consumes it |
| `POST /newsletter/documents/:documentId/authorize` | W | port | `newsletters.approve` | scope | `newsletter:approve`, bound to exact version and item revisions; it also calls `markSourcesFetchedForRun` today and loses that call for the same reason as the row above |
| `POST /newsletter/documents/:documentId/delete` | W | port | `newsletters.change-lifecycle` (gap G-20) | — | A deleted newsletter is a lifecycle state with evidence, not a removed record (A-12) |
| `POST /newsletter/documents/:documentId/rollback` | W | port | `newsletters.create-version` | — | Rolling back produces a new version whose content is the old one; history is never rewritten |

### 5.6 CPO intelligence (Core) — 26 surfaces

Target operations: `cpo.stations.list`, `cpo.stations.get`,
`cpo.watches.change`, `cpo.watches.remove`, `cpo.sync`; commands
CMD-CPO-001..004; events EVT-CPO-001..005. This is the only context where the
current platform already uses the word *tenant*, and it does not mean what it
looks like: REC-14 and R-19 fix it as `CpoExecutionShardId`, worker
partitioning, never SaaS identity.

**Platform reference lane** (`PlatformScope`):

| Current | Effect | Disposition | Target operation | Change | Note |
| --- | --- | --- | --- | --- | --- |
| `GET /cpo-pricing-engine/health` | R | retire | — | — | Replaced by `health.get` plus context alarms |
| `GET /cpo-pricing-engine/schema` | R | retire | — | — | Persistence contract descriptor (A-10) |
| `GET /cpo-pricing-engine/scaling` | R | retire | — | — | Worker partition and lease configuration is deployment state, not an API |
| `GET /cpo-pricing-engine/cpos` | R | port | `cpo.operators.list` (gap G-21) | — | `cpo:read` over the platform reference family |
| `GET /cpo-pricing-engine/source-configs` | R | port | `platform.cpo.sources.list` (gap G-22) | scope | `platform:cpo:admin`; the "tenant filter" becomes a shard filter |
| `PUT /cpo-pricing-engine/source-configs/:cpoKey` | W | port | `platform.sources.change` | scope | PlatformScope definition and version, explicit provenance, reason and audit |
| `POST /cpo-pricing-engine/source-configs/:cpoKey/toggle` | W | port | `platform.sources.change` | path, method | Enablement is a field |
| `GET /cpo-pricing-engine/pipeline/sources/plan` | R | port | `platform.cpo.syncs.plan` (gap G-23) | scope | — |
| `POST /cpo-pricing-engine/pipeline/sources/run` | X | port | `cpo.sync` (CMD-CPO-001) | →202 | `POST /v1/platform/cpo/syncs` |
| `POST /cpo-pricing-engine/pipeline/tenants/run` | X | edge-alias | `cpo.sync` | path, →202 | Time-bounded alias translating the legacy shard route (§12, REC-14). It must not survive the published window: the word *tenant* in this path is the single most misleading string in the current contract |
| `POST /cpo-pricing-engine/cpos/:cpoKey/review` | X | port | CMD-CPO-001 | →202 | The scrape moves into the worker |
| `POST /cpo-pricing-engine/review/batch` | X | port | CMD-CPO-001 (batched) | →202 | — |
| `GET /cpo-pricing-engine/cpos/:cpoKey/latest` | R | port | `cpo.reviews.get` (gap G-24) | — | — |
| `GET /cpo-pricing-engine/cpos/:cpoKey/history` | R | port | `cpo.reviews.list` (gap G-25) | — | — |
| `GET /cpo-pricing-engine/cpos/:cpoKey/comparison/latest` | R | port | `cpo.comparisons.get` (gap G-26) | — | CMD-CPO-002 produces it |
| `GET /cpo-pricing-engine/results/latest` | R | port | `cpo.reviews.list` | — | Aggregation moves to the read model |

**Tenant overlay lane** (`TenantScope`) — net new behaviour on existing data:

| Current | Effect | Disposition | Target operation | Change | Note |
| --- | --- | --- | --- | --- | --- |
| `GET /cpo-pricing-engine/notifications` | R | port | `cpo.notifications.list` (gap G-27) | scope | A notification derives from a tenant's watch; today it has no owner beyond the shard |
| `POST /cpo-pricing-engine/notifications/:notificationId/ack` | W | port | `cpo.notifications.ack` (gap G-28) | scope | Acknowledgement is tenant-scoped state |

**EPDK read facade** — the M3 pilot, and the one lane where code already
exists (`internal/cpointelligence`, PR #4):

| Current | Effect | Disposition | Target operation | Change | Note |
| --- | --- | --- | --- | --- | --- |
| `GET /epdk/stations` | X | port | `cpo.stations.list` | →projection | **Every row in this block is `Effect: X`** — a GET that performs a live upstream call. In the target these answer from a projection refreshed by CMD-CPO-001 (A-7) |
| `GET /epdk/stations/id/:stationId` | X | port | `cpo.stations.get` | →projection | `?at=` becomes an exact projection revision |
| `GET /epdk/stations/search` | X | port | `cpo.stations.list` | →projection | The 12,000-character filter JSON becomes typed query parameters with a bounded page |
| `GET /epdk/stationsmobile/search` | X | port | `cpo.stations.list` | →projection | Bandwidth variant becomes a response projection, not a second path |
| `GET /epdk/stations/getMinMaxPrice` | X | port | `cpo.stations.price-bounds` (gap G-29) | →projection | — |
| `GET /epdk/brands` | X | port | `cpo.reference.brands` (gap G-30) | →projection | WP-3.3 |
| `GET /epdk/cities/list` | X | port | `cpo.reference.cities` (gap G-31) | →projection | WP-3.3 |
| `GET /epdk/districts/list/id/:cityId` | X | port | `cpo.reference.districts` (gap G-32) | →projection | WP-3.3 |

### 5.7 Product catalog (Supporting) — 5 surfaces

Target operation `catalog.import`; command CMD-CAT-001; event EVT-CAT-001.

| Current | Effect | Disposition | Target operation | Change | Note |
| --- | --- | --- | --- | --- | --- |
| `GET /catalog/health` | R | retire | — | — | Requires the catalog actor even for a health read, which is a sign the route is doing two jobs |
| `POST /catalog/imports` | W | port | `catalog.import` | →202 | Immutable object hash and import ID; the payload moves to the bounded upload flow rather than a request body |
| `GET /catalog/products/:productId` | R | port | `catalog.products.get` (gap G-33) | — | Redis cache-aside does not port; the read model is the rebuildable projection (§12) |
| `POST /catalog/migrations/reclassify` | W | port | `catalog.migrations.create` (gap G-34) | →202 | Version-checked, actor-bound, evidence-producing |
| `POST /catalog/migrations/:runId/rollback` | W | port | `catalog.migrations.rollback` (gap G-35) | →202 | — |

Every row in this context currently accepts `X-Catalog-Actor-Id` as an
alternative to the operator session. A caller-supplied header naming the
actor is the confused-deputy pattern the domain map's supersession table
names, and it is finding A-1.

### 5.8 Workflow operations (Generic) — 15 surfaces

Target operations: `runs.start`, `runs.get`, `runs.retry-stage`; commands
CMD-WFL-001/002; events EVT-WFL-001/002. The domain map's warning applies
directly here: Workflow coordinates and owns nothing but run and stage state,
and the moment it reads another context's data the boundary is gone.

| Current | Effect | Disposition | Target operation | Change | Note |
| --- | --- | --- | --- | --- | --- |
| `GET /scheduler/jobs` | R | port | `schedules.list` (gap G-36) | — | Backed by EventBridge Scheduler, not in-process cron |
| `PUT /scheduler/jobs/:jobId` | W | port | `schedules.change` (gap G-37) | — | Current job state is in memory and is not persisted; nothing here is migrated state (A-13) |
| `POST /scheduler/jobs/:jobId/run` | W | port | `runs.start` | path | A manual dispatch is a run request, not a scheduler mutation |
| `GET /pipeline/preflight` | R | port | `runs.preflight` (gap G-38) | — | Cross-checks become the process manager's own readiness view |
| `POST /pipeline/operations/preview` | R | port | `runs.preview` (gap G-39) | — | Read-only policy preview; creates nothing |
| `POST /pipeline/operations/prepare` | R | port | `runs.prepare` (gap G-40) | — | The digest-bound confirmation phrase is retained deliberately — it is the governed-operator-command pattern the target keeps |
| `POST /pipeline/operations/accept` | W | port | `runs.start` (CMD-WFL-001) | — | Already `202` with a durable receipt; the atomic command + audit + outbox transaction is exactly the target shape |
| `GET /pipeline/operations/:commandId/status` | R | port | `runs.get` | path | Caller-bound minimized projection |
| `GET /pipeline/runs/page` | R | port | `runs.list` (gap G-41) | — | — |
| `GET /pipeline/runs/:runId` | R | port | `runs.get` | — | — |
| `GET /pipeline/runs/:runId/trace` | R | port | `runs.trace` (gap G-42) | — | Harness runs stay projected without prompts or responses |
| `GET /pipeline/runs/:runId/output` | R | port | read-model projection (gap G-43) | path | **Boundary violation to remove:** it joins `daily_posts`, `articles` and `newsletter_documents`. Workflow may reference a run's outputs by identity; the join belongs to the read model (A-11) |
| `POST /pipeline/runs/:runId/recover` | W | port | `runs.retry-stage` (CMD-WFL-002) | — | Source set derives only from the persisted failed run, which the target keeps |
| `POST /pipeline/run` | W | retire | — | — | Compatibility alias for governed acceptance |
| `POST /pipeline/run/async` | W | retire | — | — | Compatibility alias for governed acceptance |

### 5.9 Identity and administration (Generic capability) — 15 surfaces

Not a business bounded context (§2). Authentication proves who a subject is;
it never proves what tenant they may act in — that is Tenant Management's
`TenantAccessDecision`.

| Current | Effect | Disposition | Target operation | Change | Note |
| --- | --- | --- | --- | --- | --- |
| `POST /authenticate` | W | retire | — | — | Cognito issues tokens; no shared application admin credential (§12) |
| `POST /logout` | W | retire | — | — | Revocation is an identity-provider concern |
| `GET /business` | R | retire | — | — | An internal-auth smoke check with no target meaning |
| `GET /system/setup-readiness` | R | retire | — | — | A deliberately public readiness surface that reports credential presence; the target exposes `health.get` only |
| `GET /auth/policy` | R | retire | — | — | Token policy belongs to the identity provider |
| `GET /system/config` | R | retire | — | — | Configuration is deployed and version-controlled, not read back over HTTP (A-9) |
| `PUT /system/config/:key` | W | retire | — | — | Runtime configuration mutation over HTTP has no target equivalent (A-9) |
| `GET /system/secrets` | R | retire | — | — | Secret metadata is a Secrets Manager and audit concern |
| `PUT /system/secrets/:key` | W | retire | — | — | Secrets are written once by a governed path with no read-back and no HTTP setter (A-9) |
| `DELETE /system/secrets/:key` | W | retire | — | — | Rotation and revocation are audited transitions, not a clear operation |
| `GET /auth/passkeys/status` | R | port | Cognito hosted flow | — | Migrate to Cognito WebAuthn after RP, origin and account-linking tests (§12) |
| `POST /auth/passkeys/registration/options` | W | port | Cognito hosted flow | — | Same |
| `POST /auth/passkeys/registration/verify` | W | port | Cognito hosted flow | — | Same |
| `POST /auth/passkeys/authentication/options` | W | port | Cognito hosted flow | — | Same |
| `POST /auth/passkeys/authentication/verify` | W | port | Cognito hosted flow | — | Issues a revocable internal JWT today; in the target it yields a Cognito bootstrap token with no tenant authority |

Ten retirements in one context is the correct answer, not an oversight: an
internal admin plane built from HTTP setters is replaced by managed identity,
deployed configuration and governed secret storage.

### 5.10 Tenant Management (Supporting) — 0 current surfaces, 9 target operations

Nothing in the current platform maps here. The target operations
`tenants.provision`, `tenants.memberships.change`, `tenants.lifecycle.change`,
`tenants.entitlements.change`, `tenants.placement.change`,
`tenants.exports.create`, `tenants.offboarding-decisions.create`,
`session.memberships.list`, `session.tenant.select` and the admission port
`tenant-admission-api` are all net new, together with CMD-TEN-001..022 and
the EVT-TEN series (EVT-TEN-001..015 and 017..019; there is no 016).
Several of those contracts are owned by the named business context or
lifecycle participant rather than by Tenant Management itself.

This is the largest single item of work in the programme and it has no
migration counterpart, only a construction plan (WP-2.5, WP-2.5A, WP-7.3A).
Media and Documents (WP-7A.*) and Recovery Safety Evidence are in the same
position.

### 5.11 Event delivery (Generic platform) — 0 HTTP surfaces

| Current | Disposition | Target | Note |
| --- | --- | --- | --- |
| `event_outbox`, `event_dead_letters`, `event_replay_audit`, `event_dispatch_runs`, `event_consumer_offsets` | port | Context outbox/inbox plus AWS queues and audit export (§13) | Per-context, not a shared table |
| `npm run eventing:dlq:replay` and siblings | port | `events.replay` (CMD-EVT-001) | A CLI script becomes an authorized, audited operation with `events:replay` |
| Kafka/Redpanda and RabbitMQ adapters | retire | EventBridge and SQS | No measured MSK need (§12); the current Node path is unchanged until cutover |

`event_consumer_offsets` is a dispatch marker, not a durable inbox claim.
Durable claims are PLAT-002 in the current platform and a precondition for
any cohort cutover (R-26).

### 5.12 Model gateway (Generic platform) — 7 surfaces

| Current | Effect | Disposition | Target operation | Change | Note |
| --- | --- | --- | --- | --- | --- |
| `POST /local-llm/prompt` | X | retain | — | — | Local LM Studio/Qwen stays a local development adapter; AWS must not depend on a workstation or LAN (§12) |
| `GET /local-llm/runs/page` | R | retain | — | — | Same |
| `GET /local-llm/runs/:runId` | R | retain | — | — | Same |
| `POST /local-llm/sessions` | W | retain | — | — | Same |
| `GET /local-llm/sessions/page` | R | retain | — | — | Same |
| `GET /local-llm/sessions/:sessionId` | R | retain | — | — | Same |
| `POST /local-llm/sessions/:sessionId/messages` | X | retain | — | — | Same |

In the target, model work reaches the gateway as CMD-AI-001 from a context
that owns the task, with policy, DLP, budget and redacted evidence. A
general-purpose chat surface on the product API is not part of that shape;
keeping it local is the disposition, not a deferral.

### 5.13 Observability and read model (Generic platform) — 10 surfaces

| Current | Effect | Disposition | Target operation | Change | Note |
| --- | --- | --- | --- | --- | --- |
| `GET /health` | R | port | `health.get` | — | Public, bounded, no dependency details |
| `GET /ready` | R | port | `health.ready` (gap G-44) | — | Status-only, 200/503 |
| `GET /health/verbose` | R | port | `health.verbose` (gap G-45) | scope | **The active external probes do not port.** Outbound probing from a health route is egress in the request path; probe results become scheduled synthetic checks |
| `GET /metrics` | R | retire | — | — | CloudWatch and OTel replace the scrape endpoint |
| `GET /system/metrics` | R | port | read-model projection (gap G-46) | — | Aggregations are rebuildable projections |
| `GET /system/recovery` | R | port | read-model projection | — | — |
| `GET /stats` | R | port | read-model projection | path | Cross-context counters served by the posts router today |
| `GET /pipeline/runs/:runId/logs/page` | R | port | `logs.list` (gap G-47) | path, scope | Moves here from Workflow (section 3.2) |
| `GET /system/logs/page` | R | port | `logs.list` | scope | Moves here; scope becomes an observability grant rather than `pipeline:operate` |
| `GET /system/logs/recent` | R | port | `logs.list` | scope | Moves here |

### 5.14 Listeners, MCP surfaces, topics, jobs and adapters

**Auxiliary listeners (6):**

| Listener | Disposition | Note |
| --- | --- | --- |
| `127.0.0.1:3001/mcp` Editorial HITL Streamable HTTP | companion | Sessions, sampling and progress do not fit the stateless Lambda path; App Runner or Fargate decision, deferred (§12) |
| `127.0.0.1:3001/.well-known/oauth-protected-resource[/mcp]` | companion | Moves with its listener |
| `127.0.0.1:3001/health` | companion | Moves with its listener |
| `127.0.0.1:9090/metrics` internal | retire | CloudWatch and OTel |
| `GET /` and `/api` root redirect | retire | Edge concern |
| `/dashboard/*` static assets | port | Build separately, host on S3/CloudFront (§12) |

**MCP surfaces (11 tools, 2 prompts, 1 resource):**

| Server | Disposition | Note |
| --- | --- | --- |
| `daily-ev-business-intelligence` (3 tools, 2 prompts, 1 resource) | retain | Read-only Node/local adapter, or rebuilt against the read API later (§12) |
| `daily-ev-editorial-hitl` (4 tools) over STDIO | retain | Local operator adapter invoking versioned APIs; the HTTP transport is the companion row above |
| `daily_ev_pipeline_ops` (4 tools) | retain | Same; short-lived operator token, never a cloud MCP runtime |

The three MCP servers are the clearest example of `retain` doing real work.
They encode governed human-in-the-loop workflows — elicitation, confirmation
phrases, hash-bound publication — that the target keeps as *API* behaviour.
Porting the servers into Lambda would move the sessions, not the governance.

**Broker topics (16):** twelve port as renamed contracts and four retire. Not
one current name survives: target names are the CMD- and EVT- contracts,
versioned in the name, on EventBridge and SQS.

| Current topic family | Target contract |
| --- | --- |
| `news.raw.ingested`, `ingestion.completed` | EVT-ACQ-001/002 |
| `scraper.improvement.implementation.requested.v1` | retire — no implementation authority in the target (A-8) |
| `dedup.run.requested` | CMD-DED-001 |
| `dedup.candidates.loaded`, `dedup.clustering.completed`, `dedup.persistence.completed` | retire — internal process events, not integration contracts |
| `dedup.run.completed`, `dedup.run.failed` | EVT-DED-001 |
| `pricing.scrape.requested/completed/failed`, `pricing.aggregation.completed` | CMD-CPO-001 and its results |
| `pricing.notification.created` | EVT-CPO-002 |
| `catalog.product.changed` | EVT-CAT-001 |
| `pipeline.operation.requested.v1` | CMD-WFL-001 |

Nothing outside the repository consumes any of them (A-16), so these are
green-field contracts rather than a compatibility problem.

**Scheduled jobs (3):** `daily_pipeline`, `cpo_sources_hourly` and
`news_sources_poll` all `port` to EventBridge Scheduler entries that emit
CMD-WFL-001 or CMD-CPO-001; none keeps in-process cron.

**Outbound adapters (30):** dispositions follow §12 — feeds, HTML scrape,
X read and write, EPDK and CPO pages `port` behind context ACLs; Playwright
browser rendering is a `companion` Fargate adapter if the feed/API/HTTP path
fails; hosted model providers `port` through the model gateway with Bedrock
preferred; local model providers `retain`; Redis and Elasticsearch are
`defer` — not ported initially, added only after a measured query need.

## 6. Security parameter rework

### 6.1 Scope translation

The current platform has two modes and twelve scope classes. The target has
one mode and a grant per operation. The translation is not one-to-one, and
the places where it is not are where the security work lives.

| Current class | Current meaning | Target |
| --- | --- | --- |
| `bypass` | `GET /health` only, no token | `health.get`, public bounded response |
| `pre-auth` | `/ready`, `/auth/passkeys/*`, `GET /oauth/x/callback` — mounted before the DPoP middleware | Two different things in the target: `health.ready` is public; the passkey and OAuth-callback flows become protocol-protected identity surfaces with no business authority |
| `baseline` | Every other GET plus `/authenticate` and `/logout` | **Does not survive.** A read is not automatically less dangerous than a write once tenants share a cell; every read operation gets a named read grant (`news:read`, `cpo:read`, `publication:read`) and an explicit `DataScope` |
| `system:operations` | `/health/verbose`, `/metrics`, `/system/metrics`, `/system/recovery` | Observability grants; `/metrics` retires |
| `system:secrets` | `/system/secrets/*` and `/oauth/x/*` | Splits: secret routes retire; publisher-connection operations get their own grant under Publishing, because token lifecycle belongs to delivery authority |
| `system:config` | `/system/config/*`, `/auth/policy` | Retires with its routes |
| `scheduler:manage` | `/scheduler/jobs/*` | Workflow schedule grants |
| `catalog:manage` | `/catalog/*` | `catalog:admin` |
| `pipeline:operate` | `/pipeline/*`, four CPO routes, `/system/logs/*` | Splits three ways: `pipeline:run`, `pipeline:read`, `pipeline:recover`, and the log routes move to an observability grant |
| `cpo:manage` | CPO mutations | Splits: `platform:cpo:admin` for the platform lane, `cpo:watches:write` for the tenant overlay |
| `sources:manage` | `/x/*` and source and proposal mutations | `sources:admin`, plus `platform:sources:admin` for platform source definitions |
| `news:write` | Every remaining mutation | **Does not survive as one grant.** Its 19 routes split by owner: `editorial:review` for article status; `newsletter:edit` and `newsletter:approve` for drafting, refinement, authorization, rollback and lifecycle; `publication:prepare` and `publication:approve` for the human-in-the-loop X commands and the external-effect record; `pipeline:run` for the dedup run and the enrichment backfill, both of which become Workflow-issued commands; an unallocated Content command grant for single-article enrichment; and nothing at all for the three local-model prompt and session routes, which do not port (section 5.12) |

Two of these deserve emphasis. `baseline` collapsing into per-operation read
grants is the change that touches the most rows: 46 of the 129 endpoints
carry `baseline` today. And the dissolution of `news:write` is the change
that matters most for blast radius, because today one grant covers article
status, newsletter authorization, dedup runs, model prompts and the
human-in-the-loop publication commands.

### 6.2 What has no tenant model today

Every business operation in the target derives `TenantContext` from verified
access-token membership, and any tenant value in a path is a consistency
assertion that must equal it (Pool §5.4). The current inventory has:

- **no `TenantId` anywhere** — 48 collections, 129 endpoints, zero tenant
  scope;
- **one word that looks like tenancy and is not** — CPO `tenantId`,
  `/pipeline/tenants/run` and the source-config tenant filter are worker
  partitioning, renamed `CpoExecutionShardId` (REC-14, R-19);
- **one actor concept that is not identity** — `X-Catalog-Actor-Id`;
- **one authorization substitute** — private-network deployment plus CORS
  plus `INTERNAL_AUTH_REQUIRE_PRIVATE_NETWORK`, which is network position, not
  authority.

So the migration adds an admission step to every ported operation and a scope
to every migrated record. Existing single-customer data receives one
canonical legacy `TenantId`, assigned only by the versioned offline migrator;
missing scope is rejected at runtime (Pool §12) and ambiguous
ownership is quarantined rather than defaulted (§13). Truly shared reference facts — EPDK observations, approved public
sources, taxonomy packs, the CPO licence catalogue — receive explicit
`PlatformScope`, and no fabricated `platform`, `global` or `public` tenant is
permitted anywhere (REC-02).

### 6.3 Three authority patterns that must not be carried across

| Pattern | Where | Why it fails in a pooled cell |
| --- | --- | --- |
| Identity from a request header | `X-Catalog-Actor-Id` on all five catalog routes | A header is caller-supplied data at some hop; treating it as authority is a confused deputy |
| Authorization from network position | Every `none (private-network deployment assumed)` row — 88 of 129 endpoints in legacy mode, 91 counting the two feature-flagged proposal rows and the single-operator local-model prompt | Network position does not distinguish one tenant from another; it only distinguishes inside from outside |
| A scope that follows the router prefix | `/system/logs/*` under `pipeline:operate`; `/x/preview` under `sources:manage` on a GET; `/catalog/health` needing the catalog actor | A client that assumes scope-by-prefix will be surprised, and a grant that covers a prefix grows silently as routes are added to that router |

## 7. Assessment findings

Seventeen findings. Each names the evidence, what it blocks, and where it is
answered. They fall into three classes, and the classes matter more than the
count: **shape** findings change how an operation is expressed; **authority**
findings are the ones that would be unsafe to carry into a pooled cell; and
**evidence** findings are things WP-0.1 must reconcile before G0.

| # | Class | Principle | Finding | Evidence | Answered by |
| --- | --- | --- | --- | --- | --- |
| A-1 | authority | P-07 | Identity arrives in a request header. All five catalog routes accept `X-Catalog-Actor-Id` as an alternative to the operator session | Catalog context, "Actor required even for the health read" | `catalog:admin` grant plus verified subject; header accepted nowhere (Pool §5.4) |
| A-2 | authority | P-06, P-07 | No tenant model exists anywhere: 48 collections, 129 endpoints, zero `TenantId`. The only occurrences of the word are CPO worker partitioning | CPO source configs, `/pipeline/tenants/run`; REC-14, R-19 | Every ported operation gains admission; every migrated record gains a scope; legacy data receives one canonical legacy `TenantId` from the offline migrator (Pool §12) |
| A-3 | shape | P-12 | Seven route modules read persistence directly (DDD-EDA-029): `api.ts`, `health.ts`, `localLlm.ts`, `pipeline.ts`, `posts.ts`, `sources.ts`, `system.ts` | Per-context boundary notes | `archcheck` and `tools/config/architecture-boundaries.json` reject it at compile time; every affected row is a port-with-rework, never a lift |
| A-4 | shape | P-11 | Five surfaces have no owning context in the current map; re-cutting by owner moves one of them and confirms the other four | Source catalogue `[assignment]` note | Section 3.2; an ADR amendment makes the assignment authoritative |
| A-5 | shape | P-11 | Publishing's operations are mounted on Newsletter's and Posts' paths — nine of fifteen | Section 5.4 path column | `/v1/publications/*` under Publishing's own deployable |
| A-6 | authority | P-21 | Approval and irreversible delivery happen in one call. `approve-and-post-to-x` records the approval and posts to X in the same request | Publishing boundary notes; "posting/uncertain states block automatic retries" | CMD-PUB-002 approves and stops; FN-EVT-12 routes `publication.approved.v1` to CMD-PUB-003; FN-WRK-11A/B delivers with a receipt continuation. A duplicate post cannot be retracted, so the split is the point |
| A-7 | shape | P-22 | Eight EPDK reads perform live upstream calls on the GET path — every row is `Effect: X` | Section 5.6 EPDK block | Answers come from a projection refreshed by CMD-CPO-001; egress moves into a governed worker (P-22, NET-08) |
| A-8 | authority | P-23 | An AI proposal can queue an implementation command: approving a scraper-improvement proposal "atomically queues one implementation command to the outbox" | `PATCH /scraper-improvements/proposals/:proposalId/decision`; topic `scraper.improvement.implementation.requested.v1` | §12 ports the proposal only; model output is advisory and cannot authorize an irreversible action (`AGENTS.md`). The decision terminates in a recorded verdict; the topic retires |
| A-9 | authority | P-20 | Runtime configuration and secrets are HTTP-mutable: `PUT /system/config/:key`, `PUT`/`DELETE /system/secrets/:key` | Identity context | All three retire. Configuration is deployed; secrets are written once with no read-back |
| A-10 | shape | P-13 | Two routes publish a persistence contract descriptor: `/dedup-engine/schema`, `/cpo-pricing-engine/schema` | Sections 5.3, 5.6 | Retire; no target equivalent |
| A-11 | shape | P-11 | Workflow reads three other contexts. `GET /pipeline/runs/:runId/output` joins `daily_posts`, `articles` and `newsletter_documents` | Workflow boundary notes | The join moves to the read model; Workflow references outputs by identity only (§2: it coordinates, it never decides) |
| A-12 | shape | P-21 | Deletion is destructive where the target models a lifecycle transition: source delete, newsletter delete, secret clear | Sections 5.1, 5.5, 5.9 | Lifecycle states with evidence; a published or referenced thing is never removed in place |
| A-13 | evidence | P-01 | Scheduler job state is in memory and is not persisted | `PUT /scheduler/jobs/:jobId` note | Nothing here is migrated state; EventBridge Scheduler entries are created fresh and the current cron values are input, not authority |
| A-14 | shape | P-19 | Scope classification follows router prefixes, with five non-obvious edges | Source catalogue `[observation]` | The target allocates a grant per operation; the migration must not preserve these accidents (section 6.1) |
| A-15 | evidence | P-30 | Two drift items block a clean WP-0.1 reconciliation: the eventing catalogue is two topics short (14 documented, 16 provisioned), and the collection count reads 47 in prose against 48 in the table | Source catalogue `[drift]` | Refactor items RF-7; both are current-platform document fixes |
| A-16 | evidence | P-15 | No broker consumer exists in the code base. Sixteen topics are provisioned and the only consumers are in-process dispatchers | Source catalogue `[observation]` | Good news for migration: the event contracts are green-field. It also means PLAT-002 (durable inbox claims) has never been exercised in anger, which RF-2 addresses |
| A-17 | evidence | P-05 | Neither unmodelled capability from the design study exists here either — no live broadcast, no reader community or grounded AI replies, in any of the 129 endpoints | Whole inventory | Confirms that those directorate briefs describe intent, not deployed behaviour. They stay ADR-shaped questions and must not be grown inside Publishing or Content |

The distribution is worth reading as a whole. Five authority findings, eight
shape findings, four evidence findings — and every authority finding is an
instance of the same thing: something that is *not* identity (a header, a
network position, a model output, a router prefix) being allowed to decide
what happens. That is the failure the pooled architecture is built to make
impossible, and it is why the security rework in section 6 is not a
translation exercise.

## 8. Operations the target BOM does not yet have

Forty-seven operation families are needed by ported routes and are not in
`DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` §6. They are referenced as `G-nn` in
section 5 and summarized here by context, because allocating them is a
prerequisite for the contract freeze, not a detail.

| Context | Gaps | Shape |
| --- | --- | --- |
| Acquisition | G-01..G-04 | Source reads, run history, proposal read and decision |
| Content and editorial | G-05..G-07 | Variant reads, taxonomy pack read |
| Duplicate resolution | G-08, G-09 | Cluster read, run read |
| Publishing | G-10..G-16 | Publication list, five publisher-connection operations, external-effect record |
| Newsletter | G-17..G-20 | Document and version reads, lifecycle change |
| CPO intelligence | G-21..G-32 | Operator and source reads, sync plan, review and comparison reads, notification list and ack, price bounds, three reference reads |
| Product catalog | G-33..G-35 | Product read, migration create and rollback |
| Workflow operations | G-36..G-43 | Schedule read and change, preflight, preview, prepare, run list, trace, run-output projection |
| Observability and read model | G-44..G-47 | Readiness, verbose health, one projection, log list |

The pattern is one-sided and instructive: the target BOM is rich in commands
and thin in queries. Thirty-two of the forty-seven gaps are reads outright,
and thirty-six once the four EPDK reference reads are counted as the reads
they are — they carry `Effect: X` today only because of the live upstream
call. Nine are writes and two are external-effect operations. That is
the natural consequence of designing the write side first, and it is exactly
what a route inventory catches — a platform is judged by its reads, because
that is what every client actually calls.

## 9. Refactor plan — what changes in the current platform first

These are current-platform changes, not target work. Each one either removes
a row from the matrix before cutover or removes a risk from it.

| # | Change | Why it comes first | Blocks |
| --- | --- | --- | --- |
| RF-1 | Close DDD-EDA-029 for the two modules that migrate earliest, `sources.ts` and `api.ts` | A route that reads Mongoose directly has nowhere clean to attach the Node-side fence and inbox adapter (LEG-01/03) | W-3, W-4 |
| RF-2 | PLAT-002 durable inbox claims | `event_consumer_offsets` is a dispatch marker, not a claim; at-least-once transfer during cutover needs a real claim on the Node side | Every cohort cutover (R-26) |
| RF-3 | PLAT-011 explicit `schemaVersion` and `aggregateVersion` | Gates the legacy envelope translator | WP-1.3, WP-4.4 |
| RF-4 | Retire the four compatibility stubs once the dashboard and SPA move: `POST /pipeline/run`, `POST /pipeline/run/async`, and the two `post-to-x` 409 routes | Removes four rows from the matrix and four caller checks from the cutover | W-3, W-5 |
| RF-5 | Replace `X-Catalog-Actor-Id` with the operator session | The catalog is the one context whose authority already depends on a header; fixing it in Node is cheaper than carrying it to the cutover | W-7 |
| RF-6 | Persist scheduler job state, or record explicitly that schedule configuration is not migrated state | Avoids a cutover that silently loses operator-set cron values | W-7 |
| RF-7 | Fix the two drift items (A-15): add `catalog.product.changed` and `pipeline.operation.requested.v1` to the eventing catalogue; reconcile 47 against 48 collections | WP-0.1 evidence must reconcile before G0 accepts it | G0 |
| RF-8 | ADR amendment assigning the five unowned surfaces (A-4) | An ownership assignment made by a catalogue is a proposal until a decision record adopts it | G0 |
| RF-9 | REL-001 MongoDB HA, REL-002 TLS/auth, REL-003 PITR and restore | Rollback windows depend on REL-003 evidence; a cutover with no proven restore has no rollback | W-7, W-8 |

RF-4 through RF-8 are the ones this matrix adds. RF-1, RF-2, RF-3 and RF-9 are
already on the current platform's backlog — R-26 names DDD-EDA-029, PLAT-002,
PLAT-011 and REL-001..003 — and are listed here because the migration depends
on them, which is the substance of that risk: G0 is tracked
as ARCH-001 at P2 behind the P0 reliability items, on the same team.

## 10. Migration plan — waves and gates

The waves follow the bounded-context map because that is what makes them
independent: a change inside one context does not force a change inside
another, so one context is one wave, one owner, one gate.

The waves are nonetheless gate-serialised: roadmap §3.1 keeps the path linear
at the gate level, and §3.2 admits exactly one milestone-level overlap, M6
with M7A after G5 — so W-5 and W-6 are the only pair that may run together.
Parallelism belongs *inside* a wave, where one agent takes one context slice
and the crossings between them are agreed as contracts first.

| Wave | Milestone / gate | Contexts and surfaces | What must be true to close it |
| --- | --- | --- | --- |
| W-0 | M0 / G0 | This matrix; RF-7, RF-8 | 100% disposition with no omission; named owners; the five ownership assignments adopted by ADR; drift reconciled |
| W-1 | M1–M2 / G1–G2 | Identity (15), Tenant Management (0 → 9 net-new operations) | Cognito WebAuthn parity proven against the current passkey flow; `TenantAccessDecision` port live; paired Tenant A / Tenant B / platform fixtures for admission itself |
| W-2 | M3 / G3 | CPO intelligence read facade (8 EPDK surfaces) | Parity against the current facade on a frozen fixture set; every read answered from a projection, not upstream (A-7); already coded as the read pilot |
| W-3 | M4 / G4 | Acquisition (13) + Workflow run orchestration (7 of 15) | Shadow acquisition matches Node run-for-run on the same sources; the proposal decision path carries no implementation authority (A-8) |
| W-4 | M5 / G5 | Content and editorial (8), Duplicate resolution (5), model tasks | Article revisions and cluster decisions reconcile; `articles.review` replaces the status PATCH with no lost transitions |
| W-5 | M6 / G6 | Newsletter (10), Publishing (15) | **The approval/delivery split (A-6) is proven before any live delivery.** Crash-before-ack, crash-after-effect and duplicate tests show one authoritative effect; the `PublisherEffectHandoffManifest` shows zero unresolved Q-10/Q-30/Q-31 items |
| W-6 | M7A / G7A | Media and Documents (0 → net new) | Scan-before-serve; no S3 capability crosses the API boundary; quarantine and promotion chain proven |
| W-7 | M7 / G7 | CPO platform reference lane (16) and tenant overlay (2), Product catalog (5), remaining Workflow (8), Observability (10) | `X-Catalog-Actor-Id` gone (RF-5); the `/pipeline/tenants/run` edge alias has a published removal date |
| W-8 | M8–M9 / G8–G9 | Per-cohort cutover, then decommission | One writer at every instant; edge aliases removed at the end of their window; the six auxiliary listeners resolved, including the MCP HTTP companion decision; legacy topics and the internal metrics listener retired |

Every one of the 122 ported, aliased and retired endpoints sits in exactly
one wave — W-1 15, W-2 8, W-3 20, W-4 13, W-5 25, W-7 41 — and the seven
`retain` rows in the model gateway sit in none, because they never leave the
Node platform. W-0, W-6 and W-8 carry no current endpoint. Omission is not a
disposition, and it is not a wave assignment either.

Three sequencing rules come out of the matrix rather than the roadmap:

1. **Identity and Tenant Management lead, and cannot be parallelised with
   anything that needs them.** Every ported tenant-member business
   operation acquires an admission step — 99 ports minus the bounded public
   health and identity-protocol surfaces; that step must exist and be proven before the first one
   ports. This is why W-1 is a single wave with a single owner.
2. **Publishing is the last irreversible-effect context**, after Content and
   Newsletter, because its input is their output and because it is the one
   place a mistake cannot be taken back. CPO intelligence and Product catalog
   migrate after it in W-7. Roadmap M8 orders cutover authority differently —
   Acquisition, then Content and Dedup, then CPO and Catalog, then Newsletter,
   Media, Publishing/X and finally Workflow Operations — so the M8 cohort
   sequence and this build sequence diverge deliberately: build order follows
   dependency, cutover order follows blast radius. Both put Publishing near
   the end. W-5 pairs
   Newsletter with
   Publishing deliberately: seven of Publishing's surfaces live on
   Newsletter's paths today (A-5), so splitting them across waves would mean
   two cutovers of the same routes.
3. **The four serialization points bind every wave**: the artifact manifest
   regenerates last on the rebased tip; requirement, BOM and ADR identifiers
   are allocated from `main` immediately before each pull request; shared
   kernel and analyzer changes land alone and everyone rebases. Two waves
   that allocate the next ADR number in parallel both believe they are
   right.

Per-context cutover mechanics are unchanged from §13: snapshot → transform
with versioned code → write to an isolated target → replay legacy deltas →
shadow reads → freeze the single writer briefly → drain and reconcile →
switch authority → retain the rollback delta → close the window. No dual
writer at any point, one tenant and context cohort at a time.

## 11. Counts and reconciliation

| Disposition | REST endpoints | Share |
| --- | --- | --- |
| `port` | 99 | 77% |
| `retire` | 22 | 17% |
| `retain` | 7 | 5% |
| `edge-alias` | 1 | 1% |
| `companion` | 0 | — |
| `defer` | 0 | — |
| **Total** | **129** | **100%** |

| Surface class | Count | Dispositions |
| --- | --- | --- |
| REST endpoints | 129 | 99 port, 22 retire, 7 retain, 1 edge-alias |
| Auxiliary listeners | 6 | 3 companion, 2 retire, 1 port |
| MCP servers | 3 | 3 retain (11 tools, 2 prompts, 1 resource) |
| Broker topics | 16 | 12 port as renamed contracts, 4 retire |
| Scheduled jobs | 3 | 3 port |
| Outbound adapters | 30 | Per §12: port behind context ACLs, one companion, two defer, local providers retain |
| MongoDB collections | 48 | Per §13 context families; every record gains a scope |

Retirements by context: Identity and administration 10, CPO intelligence 3,
Duplicate resolution 2, Publishing 2, Workflow operations 2, Acquisition 1,
Product catalog 1, Observability 1. Ten of the twenty-two are the internal
admin plane, which managed identity, deployed configuration and governed
secret storage replace; four are compatibility stubs that already answer
`409` or alias another route.

The three target contexts with no current surface — Tenant Management, Media
and Documents, Recovery Safety Evidence — appear in no row above, because
there is nothing to dispose of. Tenant Management carries nine target
operations plus the `tenant-admission-api` port; Media and Documents carries
the six object-owning-context families (`uploads.*` and
`objects.read-range.*`) instantiated for `media`, plus the route surface in
`MEDIA_AND_DOCUMENT_STORAGE_ARCHITECTURE.md` §11. They are the reason this is a migration and not a port.

## 12. Open decisions for the owners

1. **Adopt the five ownership assignments by ADR** (A-4): `/taxonomy/packs`
   to Content, `/stats` to Observability, `/scheduler/jobs/*` to Workflow,
   `/epdk/*` to CPO intelligence as an anti-corruption read facade, and
   `/x/api-request` retired. A catalogue can propose an assignment; only a
   decision record settles it. The three log routes moving from Workflow to
   Observability (section 3.2) are a re-cut of an already-owned surface, not
   one of these five, and need only the owning contexts' agreement.
2. **Allocate the forty-seven missing operation families** (section 8) into
   the target API BOM before the contract freeze, and decide whether the
   read-heavy gap list changes the `query-api` deployable's shape.
3. **Confirm the published window and removal date for the one edge alias**,
   `/cpo-pricing-engine/pipeline/tenants/run`. It is the only alias in the
   matrix and the only place the word *tenant* means something other than a
   tenant.
4. **Decide the Streamable HTTP MCP companion** (App Runner or Fargate) or
   accept that the Grok custom-MCP integration ends at cutover. Three
   listeners depend on this and it is currently deferred with no date.
5. **Confirm the ten retirements in Identity and administration.** They are
   correct in the target, but each one is a capability an operator uses
   today, and the replacement is a different tool rather than a different
   route.
6. **Sequence RF-9 (REL-001..003) against W-7 and W-8 explicitly.** A cutover
   whose rollback depends on unproven Mongo PITR is a cutover without a
   rollback, and the current backlog ranks those items P0 while G0 is P2 on
   the same team.
