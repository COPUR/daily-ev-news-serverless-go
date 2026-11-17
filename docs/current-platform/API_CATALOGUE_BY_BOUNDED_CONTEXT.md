# API Catalogue and Inventory by Bounded Context

Repository: `COPUR/daily-ev-news-agent` · branch `master` · commit `07fc717` (2026-09-05) · evidence date 2026-09-08

Counts: 13 bounded contexts/capabilities · 129 REST endpoints (each on `/` and `/api`) · 6 auxiliary listeners · 11 MCP tools, 2 prompts, 1 resource across 3 servers · 16 broker topics · 48 MongoDB collections · 3 scheduled jobs · 30 outbound adapters.

Effect column: R = read, W = writes state, X = external side effect. Legacy protection applies when `OAUTH2_DPOP_ENABLED=false`; the OAuth scope column is the additional route scope when it is true (`baseline` = DPoP token with the baseline scopes only; `bypass`/`pre-auth` = reachable without a DPoP token).

## Context map

| Code | Context | Type | Responsibility | Collections | REST | MCP | Topics | Outbound |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| SA | Source acquisition | Core | Connector policy and raw-record lifecycle, including governed scraper-improvement proposals. | 3 | 14 | 0 | 3 | 5 |
| CE | Content and editorial | Core | Normalization, enrichment, variants and reviewable article status transitions. | 1 | 7 | 1 | 1 | 3 |
| DEDUP | Deduplication | Supporting | Deterministic clustering (URL normalization, title, SimHash, embeddings) and immutable run evidence. | 2 | 5 | 0 | 5 | 1 |
| PUB | Publishing | Core | Ranking, daily-post lifecycle, approvals, X OAuth connection state and the external-delivery ledger. | 4 | 12 | 6 | 0 | 3 |
| NL | Newsletter | Supporting | Newsletter document draft, version and authorization lifecycle (document draft → authorized → posted; per-language draft → preauth → authorized → posted). | 1 | 13 | 0 | 0 | 1 |
| CPO | CPO pricing | Core | CPO source policy, tariff and policy snapshots, comparisons and notifications; EPDK/CPO publications remain the external upstream authorities. | 11 | 26 | 0 | 5 | 3 |
| CAT | Catalog | Supporting | Vendor catalog imports, products, migrations and rebuildable projections (Redis cache-aside, Elasticsearch index). | 7 | 5 | 0 | 1 | 2 |
| WF | Workflow operations | Generic platform | Pipeline process state, attributable operator commands, progress, recovery and scheduled dispatch. | 4 | 18 | 5 | 1 | 0 |
| IAM | Identity and administration | Generic platform | Internal auth tokens, shared attempt/rate state, passkeys and one-use challenges, encrypted runtime secrets, grants and scheduler leases. | 6 | 15 | 0 | 0 | 1 |
| EVT | Event delivery | Generic platform | Transactional outbox dispatch, dead letters, replay audit, dispatch runs and consumer offsets over Kafka/Redpanda or RabbitMQ. | 5 | 0 | 0 | 0 | 2 |
| LLM | Model gateway and harness | Generic platform | Provider policy, DLP and endpoint policy, redacted run evidence and bounded local chat sessions. Holds no publishing, secret, migration or infrastructure authority. | 3 | 7 | 0 | 0 | 7 |
| MIG | Data migration and reconciliation | Generic platform | Versioned migration execution and immutable reconciliation evidence. | 1 | 0 | 0 | 0 | 1 |
| OBS | Observability | Generic platform | Derived metrics, traces, logs, dashboards and correlation views only; owns no collections. | 0 | 7 | 0 | 0 | 1 |
| XCUT | Composition root and cross-context adapters | Cross-cutting (not a bounded context) | Surfaces that belong to the Express composition root or deliberately span several contexts (root redirects, static dashboard, cross-context MCP prompts). | 0 | 0 | 2 | 0 | 0 |

## Source acquisition (SA) — Core

Connector policy and raw-record lifecycle, including governed scraper-improvement proposals.

### Owned collections

| Collection | Model | Record role | Owned state |
| --- | --- | --- | --- |
| `sources` | Source | Domain authority | Connector identity, policy, schedule, source configuration and fetch state |
| `raw_items` | RawItem | Domain authority | Captured ingestion receipt, normalized source identity and untrusted raw payload |
| `scraper_improvement_proposals` | ScraperImprovementProposal | Operational authority | Governed advisory proposal, human decision and restricted implementation-dispatch state |

### HTTP endpoints (14)

| Method | Path | Purpose | Legacy protection | OAuth scope | Effect | Module | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- |
| GET | `/sources` | List sources (auth payloads redacted, config redacted) | none (private-network deployment assumed) | `baseline` | R | `routes/sources.ts` |  |
| GET | `/sources/page` | Paginated/sorted source list | none (private-network deployment assumed) | `baseline` | R | `routes/sources.ts` |  |
| GET | `/sources/health` | Per-source ingestion outcome and signal counters from pipeline logs | none (private-network deployment assumed) | `baseline` | R | `routes/sources.ts` |  |
| GET | `/taxonomy/packs` | 2026 trend/taxonomy pack list used for signal scoring | none (private-network deployment assumed) | `baseline` | R | `routes/sources.ts` | Owner not named in the context map; assigned here. |
| POST | `/sources/test-scrape` | Connector smoke run (rss, scrape, x, grok) with signal preview; nothing persisted | none (private-network deployment assumed) | `sources:manage` | X | `routes/sources.ts` | Rejects configs that look like they contain secrets. |
| POST | `/sources` | Create a source | none (private-network deployment assumed) | `sources:manage` | W | `routes/sources.ts` | 409 on duplicate name. |
| PUT | `/sources/:sourceId` | Update a source | none (private-network deployment assumed) | `sources:manage` | W | `routes/sources.ts` |  |
| GET | `/x/preview` | Fetch enabled X handles through the official API and preview the dedup result | none (private-network deployment assumed) | `sources:manage` | X | `routes/sources.ts` | Scope required even for GET. |
| POST | `/x/api-request` | Build a validated, unsigned X API v2 request for explicit operator use | none (private-network deployment assumed) | `sources:manage` | R | `routes/sources.ts` | Pure request builder; no network call. |
| POST | `/sources/:sourceId/toggle` | Enable or disable a source (?enabled=) | none (private-network deployment assumed) | `sources:manage` | W | `routes/sources.ts` |  |
| DELETE | `/sources/:sourceId` | Delete a source | none (private-network deployment assumed) | `sources:manage` | W | `routes/sources.ts` |  |
| GET | `/scraper-improvements/proposals/page` | Proposals with workflow projection, governance audit and capability summary | none (private-network deployment assumed) | `baseline` | R | `routes/scraperImprovements.ts` | Cache-Control: no-store. |
| POST | `/scraper-improvements/proposals/from-run` | Ask the local model for a tool-free proposal from persisted run advisory evidence | none (private-network deployment assumed); feature flag SCRAPER_IMPROVEMENT_PROPOSALS_ENABLED | `sources:manage` | X | `routes/scraperImprovements.ts` | 422 scraper_improvement_policy_rejected on policy failure; 409 when disabled. |
| PATCH | `/scraper-improvements/proposals/:proposalId/decision` | Record a human approve/reject; approval atomically queues one implementation command to the outbox | none (private-network deployment assumed); feature flag | `sources:manage` | W | `routes/scraperImprovements.ts` | Emits scraper.improvement.implementation.requested.v1. |

### Broker topics produced (3)

| Topic | Classification | Producer | Key | Consumer | Notes |
| --- | --- | --- | --- | --- | --- |
| `news.raw.ingested` | Domain/integration event | Pipeline ingestion | `source:{sourceId}` | No consumer registered in nodejs/src; integration-safe candidate | Listed in EVENTING_PUBSUB_CATALOG.md. |
| `ingestion.completed` | Process/application event | Pipeline ingestion | `runId` | None in repo | Step-level event; internal-facing. |
| `scraper.improvement.implementation.requested.v1` | Internal application command, versioned | Scraper improvement application (proposal approval) | `proposalId` | Implementation queue (implementationQueueAvailable=true; sandbox executor unavailable) | Written atomically with the proposal transition; Kafka off the HTTP path. |

### Outbound integrations (5)

| System | Protocol / endpoint | Configuration keys | Purpose | Adapter |
| --- | --- | --- | --- | --- |
| RSS feeds | HTTP GET, rss-parser; polite USER_AGENT, REQUEST_RATE_LIMIT_SECONDS | `USER_AGENT, REQUEST_TIMEOUT_SECONDS` | Feed ingestion | `services/connectors/rss.ts` |
| News sites (HTML scrape) | HTTP GET via axios/cheerio; optional Playwright/Chromium JS render behind the DNS-pinned Node fetch broker; robots.txt honoured | `JS_RENDER_MAX_*, EXTRACTION_JS_RENDER_FALLBACK` | List/detail page scraping | `services/connectors/scrape.ts, infrastructure/robots/` |
| X API v2 (read) | GET https://api.x.com/2/users/by/username/:handle, GET /2/users/:id/tweets (app bearer) | `TWITTER_BEARER_TOKEN` | X handle ingestion and /x/preview | `services/connectors/x.ts` |
| xAI Grok (discovery) | Chat completion through the model gateway provider xai (XAI_BASE_URL https://api.x.ai/v1) | `XAI_API_KEY, XAI_MODEL` | Grok-based link discovery | `services/connectors/grok.ts` |
| Local model (advisor/proposals) | Model gateway provider local (Qwen) — tool-free advisory and proposal generation | `SCRAPER_ADVISOR_*, SCRAPER_IMPROVEMENT_*` | Scraper diagnostics and governed proposals | `services/scraperAdvisor.ts, services/scraperImprovement/` |

### Boundary notes

- routes/sources.ts still imports Mongoose models directly (DDD-EDA-029).
- GET /taxonomy/packs and POST /x/api-request are served by the sources router; the context map does not name an owner for either, so this catalogue assigns them here (taxonomy packs drive ingestion signal scoring; the X request builder is guarded by sources:manage).

Modules: `services/newsSources/`, `services/connectors/`, `services/ingestion/`, `services/scraperImprovement/`, `services/scraperAdvisor.ts`, `routes/sources.ts`, `routes/scraperImprovements.ts`

## Content and editorial (CE) — Core

Normalization, enrichment, variants and reviewable article status transitions.

### Owned collections

| Collection | Model | Record role | Owned state |
| --- | --- | --- | --- |
| `articles` | Article | Domain authority | Normalized article, editorial status, enrichment, embedded variants, links and content signals |

### HTTP endpoints (7)

| Method | Path | Purpose | Legacy protection | OAuth scope | Effect | Module | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- |
| GET | `/articles/page` | Paginated articles with topic, status, trend-pack, jargon and date-window filters | none (private-network deployment assumed) | `baseline` | R | `routes/api.ts` | Defaults to the INGEST_LOOKBACK_DAYS window. |
| GET | `/articles/:articleId` | Article detail with source, raw item, variants and cluster | none (private-network deployment assumed) | `baseline` | R | `routes/api.ts` |  |
| POST | `/articles/:articleId/enrich` | Re-run enrichment (full text, facts, related links) for one article | none (private-network deployment assumed) | `news:write` | X | `routes/api.ts` | Outbound fetch of the article page; Serper when configured. |
| POST | `/articles/enrich/backfill` | Bulk enrichment over a day window with bounded concurrency | none (private-network deployment assumed) | `news:write` | X | `routes/api.ts` |  |
| PATCH | `/articles/:articleId/status` | Status transition (new/duplicate/ignored/selected) through content invariants | none (private-network deployment assumed) | `news:write` | W | `routes/api.ts` | 409 with violations on invariant or concurrent change. |
| GET | `/article-variants/page` | Paginated localized variants | none (private-network deployment assumed) | `baseline` | R | `routes/api.ts` |  |
| GET | `/article-variants/:variantId` | Variant detail with parent article and source | none (private-network deployment assumed) | `baseline` | R | `routes/api.ts` |  |

### MCP surfaces (1)

| Kind | Name | Server | Purpose | HTTP scope / annotation | Effect | Notes |
| --- | --- | --- | --- | --- | --- | --- |
| tool | `search_business_news` | daily-ev-business-intelligence v1.1.0 | Bounded search over normalized scraped news (last 3 days by default, duplicates excluded); minimized evidence projection | read-only annotations | R | Inputs: query, publishedFrom/To, days ≤31, topic, trendPack, is2026Trend, status, minJargonScore, limit ≤50, offset ≤5000. |

### Broker topics produced (1)

| Topic | Classification | Producer | Key | Consumer | Notes |
| --- | --- | --- | --- | --- | --- |
| `dedup.run.requested` | Command/process event | Content application + dedup service | `runId` | Dedup engine run (in process) |  |

### Outbound integrations (3)

| System | Protocol / endpoint | Configuration keys | Purpose | Adapter |
| --- | --- | --- | --- | --- |
| Article pages (full text) | HTTP GET + Readability/jsdom; JS render fallback | `EXTRACTION_MIN_CHARS` | Full-text and fact extraction | `services/extraction.ts, services/enrichment.ts` |
| Serper | POST https://google.serper.dev/search | `SERPER_API_KEY, SERPER_ENDPOINT` | Optional related links | `services/retrievalTools.ts` |
| Model gateway | Variants, optional news analysis (advisory, NEWS_ANALYSIS_AI_ENABLED) | `LLM_PROVIDER` | Localized variants and advisory analysis | `services/articleVariants.ts, services/newsAnalysis.ts` |

### Boundary notes

- routes/api.ts reads ArticleModel/SourceModel/RawItemModel/DedupClusterModel directly (DDD-EDA-029); only the status transition goes through the content application service.

Modules: `services/content/`, `services/enrichment.ts`, `services/extraction.ts`, `services/articleVariants.ts`, `services/newsAnalysis.ts`, `services/taxonomy.ts`, `routes/api.ts`

## Deduplication (DEDUP) — Supporting

Deterministic clustering (URL normalization, title, SimHash, embeddings) and immutable run evidence.

### Owned collections

| Collection | Model | Record role | Owned state |
| --- | --- | --- | --- |
| `dedup_clusters` | DedupCluster | Domain authority | Current deterministic cluster membership and primary-article decision |
| `dedup_runs` | DedupRun | Operational evidence | Immutable run inputs, cluster output, counters, errors and emitted-event evidence |

### HTTP endpoints (5)

| Method | Path | Purpose | Legacy protection | OAuth scope | Effect | Module | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- |
| GET | `/clusters/:clusterId` | Cluster membership and primary article | none (private-network deployment assumed) | `baseline` | R | `routes/api.ts` | Served by routes/api.ts. |
| GET | `/dedup-engine/health` | Engine liveness, latest run and stats | none (private-network deployment assumed) | `baseline` | R | `routes/dedupEngine.ts` |  |
| GET | `/dedup-engine/schema` | MongoDB collection contract descriptor | none (private-network deployment assumed) | `baseline` | R | `routes/dedupEngine.ts` |  |
| GET | `/dedup-engine/runs/latest` | Latest dedup run | none (private-network deployment assumed) | `baseline` | R | `routes/dedupEngine.ts` |  |
| POST | `/dedup-engine/runs` | Run deduplication over the last N days (trigger api\|manual\|pipeline) | none (private-network deployment assumed) | `news:write` | W | `routes/dedupEngine.ts` | Emits dedup.* topics through the outbox. |

### Broker topics produced (5)

| Topic | Classification | Producer | Key | Consumer | Notes |
| --- | --- | --- | --- | --- | --- |
| `dedup.candidates.loaded` | Internal process event | Dedup service | `runId` | None in repo | Implementation-detail event. |
| `dedup.clustering.completed` | Internal process event | Dedup service | `runId` | None in repo | Implementation-detail event. |
| `dedup.persistence.completed` | Internal process event | Dedup service | `runId` | None in repo | Implementation-detail event. |
| `dedup.run.completed` | Domain/process completion event | Dedup service | `runId` | None in repo; integration-safe candidate |  |
| `dedup.run.failed` | Process failure event | Dedup service | `runId` | None in repo |  |

### Outbound integrations (1)

| System | Protocol / endpoint | Configuration keys | Purpose | Adapter |
| --- | --- | --- | --- | --- |
| Model gateway (optional) | AI adjudication for ambiguous pairs only | `DEDUP_AI_PROVIDER, DEDUP_AI_MODEL, DEDUP_AI_ENDPOINT_URL` | Ambiguous-pair adjudication | `services/dedupEngine/` |

### Boundary notes

- GET /clusters/:clusterId lives in routes/api.ts but reads dedup_clusters, so it is catalogued here.
- Optional AI adjudication for ambiguous pairs (DEDUP_AI_PROVIDER) routes through the model gateway; the deterministic path stays primary.

Modules: `services/dedupEngine/`, `services/dedup.ts`, `routes/dedupEngine.ts`

## Publishing (PUB) — Core

Ranking, daily-post lifecycle, approvals, X OAuth connection state and the external-delivery ledger.

### Owned collections

| Collection | Model | Record role | Owned state |
| --- | --- | --- | --- |
| `daily_posts` | DailyPost | Domain authority | Ranked daily composition and rendered post content |
| `posted_news` | PostedNews | Domain authority | Approved external-publication ledger, deduplication key, approval history and X delivery result |
| `x_oauth_attempts` | XOAuthAttempt | Operational authority | Ephemeral PKCE authorization-attempt state (TTL index) |
| `x_oauth_connections` | XOAuthConnection | Operational authority | X account connection, scope, token-expiry, refresh and disconnect state |

### HTTP endpoints (12)

| Method | Path | Purpose | Legacy protection | OAuth scope | Effect | Module | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- |
| GET | `/posts/latest` | Latest generated daily post | none (private-network deployment assumed) | `baseline` | R | `routes/posts.ts` |  |
| GET | `/posts/:postDate` | Daily post by date | none (private-network deployment assumed) | `baseline` | R | `routes/posts.ts` |  |
| POST | `/oauth/x/connect` | Create one encrypted, TTL-bound PKCE attempt and return the X authorization URL | internal operator session (passkey or /authenticate) | `system:secrets` | W | `routes/xOAuth.ts` |  |
| GET | `/oauth/x/callback` | Exchange the code, call /2/users/me, enforce the managed account and persist the encrypted token bundle | state-bound, one-time, TTL-limited, PKCE-verified; rate-limited | `pre-auth` | X | `routes/xOAuth.ts` | Redirects to /dashboard/?x_oauth=...; code/state never logged. |
| GET | `/oauth/x/status` | Sanitized account/scope/expiry metadata; never tokens | internal operator session (passkey or /authenticate) | `system:secrets` | R | `routes/xOAuth.ts` |  |
| POST | `/oauth/x/refresh` | Force an access-token refresh with the server-managed refresh token and revalidate /2/users/me | internal operator session (passkey or /authenticate) | `system:secrets` | X | `routes/xOAuth.ts` |  |
| DELETE | `/oauth/x/connection` | Atomically delete the token bundle and deactivate connection metadata | internal operator session (passkey or /authenticate) | `system:secrets` | W | `routes/xOAuth.ts` |  |
| POST | `/newsletter/documents/:documentId/post-to-x` | Disabled bulk publishing compatibility route | none (private-network deployment assumed) | `news:write` | R | `routes/newsletter.ts` | Always 409 hitl_draft_required. |
| POST | `/newsletter/documents/:documentId/news/:articleId/post-to-x` | Disabled direct-publish compatibility route | none (private-network deployment assumed) | `news:write` | R | `routes/newsletter.ts` | Always 409 hitl_draft_required. |
| POST | `/newsletter/documents/:documentId/news/:articleId/prepare-x-post` | Preflight, guarded Turkish rewrite and immutable pending_approval reservation; never calls X | internal operator session (passkey or /authenticate) | `news:write` | X | `routes/newsletter.ts` | language=tr only; model call through the gateway. |
| POST | `/newsletter/documents/:documentId/news/:articleId/approve-and-post-to-x` | Command bound to postedNewsId and contentHash: record approval and publish the exact stored draft | internal operator session (passkey or /authenticate) | `news:write` | X | `routes/newsletter.ts` | posting/uncertain states block automatic retries. |
| GET | `/posted-news/page` | Filtered durable per-news X publication ledger | none (private-network deployment assumed) | `baseline` | R | `routes/newsletter.ts` |  |

### Other HTTP listeners (3)

| Method | Address | Purpose | Protection | Effect | Module | Notes |
| --- | --- | --- | --- | --- | --- | --- |
| POST/GET/DELETE | `127.0.0.1:3001/mcp (Editorial HITL Streamable HTTP)` | MCP Streamable HTTP transport for the editorial server: initialize, JSON-RPC requests, standalone SSE, session close | OIDC bearer (daily-ev:editorial:read required to connect); mcp-session-id bound to client+subject; per-principal session/in-flight/rate limits; 256 kb body; no JSON-RPC batches | W | `editorialMcp/editorialHitlHttpRuntime.ts` | Optional adapter (npm run mcp:editorial-hitl:http) for OAuth-protected Grok custom MCP; single-tenant; HTTPS issuer required off loopback. |
| GET | `127.0.0.1:3001/.well-known/oauth-protected-resource[/mcp]` | OAuth protected-resource metadata (resource, authorization_servers, scopes_supported) | public | R | `editorialMcp/editorialHitlHttpRuntime.ts` | Scopes: daily-ev:editorial:read, daily-ev:editorial:review, daily-ev:x:publish. |
| GET | `127.0.0.1:3001/health` | Status-only liveness of the editorial MCP HTTP listener | public | R | `editorialMcp/editorialHitlHttpRuntime.ts` |  |

### MCP surfaces (6)

| Kind | Name | Server | Purpose | HTTP scope / annotation | Effect | Notes |
| --- | --- | --- | --- | --- | --- | --- |
| tool | `get_daily_business_brief` | daily-ev-business-intelligence v1.1.0 | Latest or date-specific generated daily brief with selected evidence (en\|tr) | read-only annotations | R |  |
| resource | `business://daily/latest` | daily-ev-business-intelligence v1.1.0 | Latest generated English daily brief (application/json) | — | R |  |
| tool | `list_tesla_x_approval_queue` | daily-ev-editorial-hitl v1.2.0 | Bounded Tesla X drafts by source-news age and approval status (limit ≤5) | daily-ev:editorial:read | R |  |
| tool | `prepare_tesla_x_drafts` | daily-ev-editorial-hitl v1.2.0 | Two-pass client-controlled Sampling for localization, translation and homologation; creates idempotent pending_approval records only | daily-ev:editorial:review | W | Requires client Sampling capability; ≤4 sampling events per item; identity re-checked after sampling. |
| tool | `review_tesla_x_draft` | daily-ev-editorial-hitl v1.2.0 | Elicited human approve/reject with exact confirmation phrase; cannot publish | daily-ev:editorial:review | W | Form elicitation with 10-minute timeout. |
| tool | `publish_tesla_x_draft` | daily-ev-editorial-hitl v1.2.0 | Elicited immutable publication of one approved Turkish draft to the managed X account | daily-ev:x:publish | X | approved\|failed → posting → posted\|failed\|uncertain; second hash-bound confirmation phrase. |

### Outbound integrations (3)

| System | Protocol / endpoint | Configuration keys | Purpose | Adapter |
| --- | --- | --- | --- | --- |
| X API v2 (write) | POST https://api.x.com/2/tweets then GET /2/tweets/:id verify; managed OAuth2 user token (XDK) or OAuth 1.0a fallback | `TWITTER_USER_ACCESS_TOKEN, TWITTER_API_KEY/SECRET, TWITTER_ACCESS_TOKEN/SECRET, TWITTER_POST_HANDLE` | Per-news publication; ambiguous results become uncertain | `services/xPublisher.ts, services/xApiV2.ts` |
| X OAuth 2.0 (PKCE) | Authorization URL, token exchange/refresh, GET /2/users/me through @xdevplatform/xdk (confined to infrastructure/x/) | `TWITTER_OAUTH2_CLIENT_ID (runtime secret)` | Managed @managed-x-account connection | `infrastructure/x/xdkOAuthProvider.ts, services/xOAuth/` |
| Model gateway | Post generation, Turkish rewrite for HITL drafts, shadow editorial harness | `AI_HARNESS_*` | Draft text; advisory only | `services/postGeneration.ts, services/newsPublishing/, services/editorialHarness/` |

### Boundary notes

- Per-news X publication is human-in-the-loop only: prepare → approve-and-post (HTTP) or prepare → review → publish (MCP). Bulk and direct post-to-x routes are retained as 409 compatibility stubs.
- The Editorial HITL MCP server is an inbound adapter of this context; model calls happen through client-controlled MCP Sampling, never inside the server.
- routes/posts.ts reads DailyPostModel directly (DDD-EDA-029).

Modules: `services/publishing/`, `services/newsPublishing/`, `services/xApproval/`, `services/xOAuth/`, `services/ranking.ts`, `services/postGeneration.ts`, `services/xPublisher.ts`, `services/xApiV2.ts`, `infrastructure/x/`, `routes/posts.ts`, `routes/xOAuth.ts`, `editorialMcp/`

## Newsletter (NL) — Supporting

Newsletter document draft, version and authorization lifecycle (document draft → authorized → posted; per-language draft → preauth → authorized → posted).

### Owned collections

| Collection | Model | Record role | Owned state |
| --- | --- | --- | --- |
| `newsletter_documents` | NewsletterDocument | Domain authority | Newsletter draft/document status and links to its source publication records |

### HTTP endpoints (13)

| Method | Path | Purpose | Legacy protection | OAuth scope | Effect | Module | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- |
| GET | `/newsletter/documents/latest` | Latest newsletter document | none (private-network deployment assumed) | `baseline` | R | `routes/newsletter.ts` |  |
| GET | `/newsletter/documents/page` | Paginated documents with status/language filters | none (private-network deployment assumed) | `baseline` | R | `routes/newsletter.ts` | Language filter loads up to 5000 documents in memory. |
| GET | `/newsletter/documents/:documentId` | Document detail | none (private-network deployment assumed) | `baseline` | R | `routes/newsletter.ts` |  |
| GET | `/newsletter/news/:articleId/x-publishing-context` | Latest Turkish approval and X publishing context for one source article | none (private-network deployment assumed) | `baseline` | R | `routes/newsletter.ts` |  |
| GET | `/newsletter/documents/:documentId/versions` | Document version history | none (private-network deployment assumed) | `baseline` | R | `routes/newsletter.ts` |  |
| POST | `/newsletter/documents/:documentId/save-draft` | Save manual draft edits for one collection/language | none (private-network deployment assumed) | `news:write` | W | `routes/newsletter.ts` |  |
| POST | `/newsletter/documents/:documentId/refine` | Model-assisted refinement for a target language | none (private-network deployment assumed) | `news:write` | X | `routes/newsletter.ts` | Model call through the gateway. |
| POST | `/newsletter/documents/:documentId/approve-convert-tr` | Turkish conversion approval flow | none (private-network deployment assumed) | `news:write` | X | `routes/newsletter.ts` | Calls markSourcesFetchedForRun on completion (workflow operations). |
| POST | `/newsletter/documents/:documentId/authorize` | Authorize the document or one variant for posting | none (private-network deployment assumed) | `news:write` | W | `routes/newsletter.ts` |  |
| POST | `/newsletter/documents/:documentId/news/:articleId/approval` | Approve or revoke one collection news item | none (private-network deployment assumed) | `news:write` | W | `routes/newsletter.ts` | Actor = OAuth subject or local-operator. |
| POST | `/newsletter/documents/:documentId/manual-posted` | Mark the document as manually posted | none (private-network deployment assumed) | `news:write` | W | `routes/newsletter.ts` |  |
| POST | `/newsletter/documents/:documentId/delete` | Mark the document deleted | none (private-network deployment assumed) | `news:write` | W | `routes/newsletter.ts` |  |
| POST | `/newsletter/documents/:documentId/rollback` | Roll back to a previous version | none (private-network deployment assumed) | `news:write` | W | `routes/newsletter.ts` |  |

### Outbound integrations (1)

| System | Protocol / endpoint | Configuration keys | Purpose | Adapter |
| --- | --- | --- | --- | --- |
| Model gateway | Refinement and Turkish conversion; HF → OpenAI fallback for Turkish refinement | `LLM_PROVIDER, HUGGINGFACE_*, OPENAI_*` | Newsletter refinement | `services/newsletterRefine.ts` |

### Boundary notes

- Routes go through the newsletter application service; the boundary check forbids routes importing newsletterStore.ts directly.
- approve-convert-tr and authorize call back into workflow operations (markSourcesFetchedForRun) through an injected dependency.

Modules: `services/newsletter/`, `services/newsletterStore.ts`, `services/newsletterRefine.ts`, `routes/newsletter.ts`

## CPO pricing (CPO) — Core

CPO source policy, tariff and policy snapshots, comparisons and notifications; EPDK/CPO publications remain the external upstream authorities.

### Owned collections

| Collection | Model | Record role | Owned state |
| --- | --- | --- | --- |
| `cpo_source_configs` | CpoSourceConfig | Domain authority | CPO source policy, license/catalog metadata, tenant scheduling and latest source run state |
| `cpo_registry` | CpoRegistry | Domain authority | Canonical local CPO identity and latest snapshot/review references |
| `cpo_pricing_snapshots` | CpoPricingSnapshot | Domain authority | Immutable local observation and fingerprint of an upstream pricing publication |
| `cpo_pricing_products` | CpoPricingProduct | Domain authority | Normalized CPO charging product and connector classification |
| `cpo_pricing_lines` | CpoPricingLine | Domain authority | Snapshot-owned tariff line, power band, currency and TL/kWh amount |
| `cpo_policy_snapshots` | CpoPolicySnapshot | Domain authority | Immutable local observation and fingerprint of upstream policy terms |
| `cpo_policy_clauses` | CpoPolicyClause | Domain authority | Normalized clause attached to a policy snapshot |
| `cpo_review_events` | CpoReviewEvent | Domain authority | Domain review provenance, warnings, notes and invariant violations for paired snapshots |
| `cpo_price_comparisons` | CpoPriceComparison | Domain authority | Persisted domain comparison and price/policy change summary |
| `cpo_comparison_lines` | CpoComparisonLine | Domain authority | Persisted per-tariff comparison result and deltas |
| `cpo_notifications` | CpoNotification | Domain authority | Domain notification generated from a reviewed comparison and its acknowledgement state |

### HTTP endpoints (26)

| Method | Path | Purpose | Legacy protection | OAuth scope | Effect | Module | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- |
| GET | `/cpo-pricing-engine/health` | Engine liveness, supported CPOs and store stats | none (private-network deployment assumed) | `baseline` | R | `routes/cpoPricingEngine.ts` |  |
| GET | `/cpo-pricing-engine/schema` | MongoDB collection contract descriptor | none (private-network deployment assumed) | `baseline` | R | `routes/cpoPricingEngine.ts` |  |
| GET | `/cpo-pricing-engine/scaling` | Worker partition and lease configuration (not MongoDB sharding) | none (private-network deployment assumed) | `pipeline:operate` | R | `routes/cpoPricingEngine.ts` |  |
| GET | `/cpo-pricing-engine/cpos` | CPO registry list | none (private-network deployment assumed) | `baseline` | R | `routes/cpoPricingEngine.ts` |  |
| GET | `/cpo-pricing-engine/source-configs` | Source config list (tenant filter) | none (private-network deployment assumed) | `cpo:manage` | R | `routes/cpoPricingEngine.ts` | Route group requires cpo:manage for any method. |
| PUT | `/cpo-pricing-engine/source-configs/:cpoKey` | Upsert a CPO source config | none (private-network deployment assumed) | `cpo:manage` | W | `routes/cpoPricingEngine.ts` |  |
| POST | `/cpo-pricing-engine/source-configs/:cpoKey/toggle` | Enable or disable a source config | none (private-network deployment assumed) | `cpo:manage` | W | `routes/cpoPricingEngine.ts` |  |
| GET | `/cpo-pricing-engine/pipeline/sources/plan` | Source-driven pipeline plan scoped to this shard | none (private-network deployment assumed) | `pipeline:operate` | R | `routes/cpoPricingEngine.ts` |  |
| GET | `/cpo-pricing-engine/cpos/:cpoKey/latest` | Latest persisted review for a CPO | none (private-network deployment assumed) | `baseline` | R | `routes/cpoPricingEngine.ts` |  |
| GET | `/cpo-pricing-engine/cpos/:cpoKey/history` | Review history for a CPO | none (private-network deployment assumed) | `baseline` | R | `routes/cpoPricingEngine.ts` |  |
| GET | `/cpo-pricing-engine/cpos/:cpoKey/comparison/latest` | Latest price/policy comparison for a CPO | none (private-network deployment assumed) | `baseline` | R | `routes/cpoPricingEngine.ts` |  |
| GET | `/cpo-pricing-engine/notifications` | Notification list (acknowledged filter) | none (private-network deployment assumed) | `baseline` | R | `routes/cpoPricingEngine.ts` |  |
| POST | `/cpo-pricing-engine/notifications/:notificationId/ack` | Acknowledge a notification | none (private-network deployment assumed) | `cpo:manage` | W | `routes/cpoPricingEngine.ts` |  |
| POST | `/cpo-pricing-engine/cpos/:cpoKey/review` | Scrape, review and persist one CPO (persist, strictInvariants) | none (private-network deployment assumed) | `cpo:manage` | X | `routes/cpoPricingEngine.ts` | Outbound scrape of the CPO tariff page. |
| POST | `/cpo-pricing-engine/review/batch` | Batch review over CPO keys | none (private-network deployment assumed) | `cpo:manage` | X | `routes/cpoPricingEngine.ts` |  |
| POST | `/cpo-pricing-engine/pipeline/tenants/run` | Tenant orchestrator run (scraper/aggregator concurrency, timeout) | none (private-network deployment assumed) | `pipeline:operate` | X | `routes/cpoPricingEngine.ts` | Emits pricing.* topics. |
| POST | `/cpo-pricing-engine/pipeline/sources/run` | Source-config pipeline run under the shard lease | none (private-network deployment assumed) | `pipeline:operate` | X | `routes/cpoPricingEngine.ts` | triggeredBy route:/cpo-pricing-engine/pipeline/sources/run. |
| GET | `/cpo-pricing-engine/results/latest` | Latest results aggregation per tenant/CPO | none (private-network deployment assumed) | `baseline` | R | `routes/cpoPricingEngine.ts` |  |
| GET | `/epdk/stations` | Lightweight map station DTOs with optional distance ordering (latitude, longitude) | none (private-network deployment assumed) | `baseline` | X | `routes/epdkStations.ts` | Read-only EPDK facade; upstream GET without credentials; 422 epdk_contract_invalid / 502 epdk_upstream_failed. |
| GET | `/epdk/stations/id/:stationId` | Typed station, socket, availability and tariff detail at a point in time (?at=) | none (private-network deployment assumed) | `baseline` | X | `routes/epdkStations.ts` |  |
| GET | `/epdk/stations/search` | Strict full station search (?filter=JSON) | none (private-network deployment assumed) | `baseline` | X | `routes/epdkStations.ts` | Filter JSON capped at 12,000 characters. |
| GET | `/epdk/stationsmobile/search` | Bandwidth-optimized mobile station search (?filter=JSON, cities only) | none (private-network deployment assumed) | `baseline` | X | `routes/epdkStations.ts` |  |
| GET | `/epdk/stations/getMinMaxPrice` | Cached minimum and maximum tariff bounds | none (private-network deployment assumed) | `baseline` | X | `routes/epdkStations.ts` | Metadata cache TTL EPDK_STATION_METADATA_CACHE_TTL_MS. |
| GET | `/epdk/brands` | Cached network operator brands | none (private-network deployment assumed) | `baseline` | X | `routes/epdkStations.ts` |  |
| GET | `/epdk/cities/list` | Cached city reference data | none (private-network deployment assumed) | `baseline` | X | `routes/epdkStations.ts` |  |
| GET | `/epdk/districts/list/id/:cityId` | Cached districts for one validated city id | none (private-network deployment assumed) | `baseline` | X | `routes/epdkStations.ts` |  |

### Broker topics produced (5)

| Topic | Classification | Producer | Key | Consumer | Notes |
| --- | --- | --- | --- | --- | --- |
| `pricing.scrape.requested` | Command/process event | CPO orchestrator | `tenantId` | None in repo |  |
| `pricing.scrape.completed` | Process event | CPO orchestrator | `tenantId` | None in repo |  |
| `pricing.scrape.failed` | Process failure event | CPO orchestrator | `tenantId` | None in repo |  |
| `pricing.aggregation.completed` | Process event | CPO orchestrator | `tenantId` | None in repo |  |
| `pricing.notification.created` | Domain/integration event | CPO orchestrator | `tenantId` | None in repo; integration-safe candidate |  |

### Outbound integrations (3)

| System | Protocol / endpoint | Configuration keys | Purpose | Adapter |
| --- | --- | --- | --- | --- |
| EPDK Şarj@TR API | GET https://sarjtr.epdk.gov.tr/sarjet/api/{stations, stations/id/:id, stations/search/:filter, stationsmobile/search/:filter, stations/getMinMaxPrice, brands, cities/list, districts/list/id/:cityId}; no token or TLS client credential; allowlisted host | `EPDK_STATION_API_BASE_URL, EPDK_STATION_API_TIMEOUT_MS, EPDK_STATION_METADATA_CACHE_TTL_MS` | Station facade upstream; 403 = upstream policy | `infrastructure/http/epdkStationHttpAdapter.ts` |
| CPO operator tariff/policy pages | HTTP scrape per scraper key (config/cpo-scraper-enablement.json) | `CPO_SCRAPER_ENABLEMENT_PATH` | Tariff and policy snapshots | `services/cpoPricingEngine/` |
| EPDK licence catalogue (CSV) | Local file data/cpo/epdk_licenses_current.csv; refresh script | `CPO_CATALOG_CSV_PATH` | CPO registry seed | `src/scripts/refreshCpoLicenseCatalog.ts` |

### Boundary notes

- The EPDK station read facade (/epdk) is not named in the context map. It owns no collections and only translates the official Şarj@TR contract, so this catalogue treats it as an anti-corruption read facade inside CPO pricing.
- Architecture guardrails forbid any import between cpoPricingEngine/ and dedupEngine/ in either direction.

Modules: `services/cpoPricingEngine/`, `services/cpoPricing/`, `services/epdkStations/`, `infrastructure/http/epdkStationHttpAdapter.ts`, `routes/cpoPricingEngine.ts`, `routes/epdkStations.ts`

## Catalog (CAT) — Supporting

Vendor catalog imports, products, migrations and rebuildable projections (Redis cache-aside, Elasticsearch index).

### Owned collections

| Collection | Model | Record role | Owned state |
| --- | --- | --- | --- |
| `catalog_vendors` | CatalogVendor | Domain authority | Vendor reference identity and display name |
| `catalog_categories` | CatalogCategory | Domain authority | Category reference identity and display name |
| `catalog_warehouses` | CatalogWarehouse | Domain authority | Warehouse reference identity and name |
| `catalog_products` | CatalogProduct | Domain authority | Product aggregate, price, version and aggregate-owned embedded inventory |
| `catalog_import_jobs` | CatalogImportJob | Operational authority | Import idempotency, input hash, lifecycle and summary |
| `catalog_migration_runs` | CatalogMigrationRun | Operational authority | Versioned catalog migration, applied changes, actor and rollback coordination |
| `catalog_outbox_events` | CatalogOutboxEvent | Technical delivery | Catalog event plus independent projection and broker delivery/retry state |

### HTTP endpoints (5)

| Method | Path | Purpose | Legacy protection | OAuth scope | Effect | Module | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- |
| GET | `/catalog/health` | Catalog authority, projection and broker outbox stats | internal operator session (CATALOG_ADMIN_REQUIRE_INTERNAL_AUTH) or X-Catalog-Actor-Id | `catalog:manage` | R | `routes/catalog.ts` | Actor required even for the health read. |
| POST | `/catalog/imports` | Idempotent vendor catalog import through the transactional outbox (201, or 200 when reused) | internal operator session (CATALOG_ADMIN_REQUIRE_INTERNAL_AUTH) or X-Catalog-Actor-Id | `catalog:manage` | W | `routes/catalog.ts` |  |
| GET | `/catalog/products/:productId` | Product authority read with Redis cache-aside | internal operator session (CATALOG_ADMIN_REQUIRE_INTERNAL_AUTH) or X-Catalog-Actor-Id | `catalog:manage` | R | `routes/catalog.ts` |  |
| POST | `/catalog/migrations/reclassify` | Bounded, version-checked category reclassification | internal operator session (CATALOG_ADMIN_REQUIRE_INTERNAL_AUTH) or X-Catalog-Actor-Id | `catalog:manage` | W | `routes/catalog.ts` |  |
| POST | `/catalog/migrations/:runId/rollback` | Version-safe administrative migration rollback | internal operator session (CATALOG_ADMIN_REQUIRE_INTERNAL_AUTH) or X-Catalog-Actor-Id | `catalog:manage` | W | `routes/catalog.ts` |  |

### Broker topics produced (1)

| Topic | Classification | Producer | Key | Consumer | Notes |
| --- | --- | --- | --- | --- | --- |
| `catalog.product.changed` | Integration event | Catalog broker dispatcher from catalog_outbox_events | `product aggregate id` | None in repo; external subscribers must be provisioned before enabling the dispatcher | Declared in docker-compose/k8s but missing from EVENTING_PUBSUB_CATALOG.md. |

### Outbound integrations (2)

| System | Protocol / endpoint | Configuration keys | Purpose | Adapter |
| --- | --- | --- | --- | --- |
| Redis | redis://… cache-aside projection (CATALOG_REDIS_KEY_PREFIX) | `CATALOG_REDIS_URL, CATALOG_REDIS_CACHE_TTL_SECONDS` | Rebuildable product projection | `services/catalog/projectionAdapters.ts` |
| Elasticsearch | Index catalog-products-v1 (@elastic/elasticsearch) | `CATALOG_ELASTICSEARCH_NODE, CATALOG_ELASTICSEARCH_INDEX` | Rebuildable search projection | `services/catalog/projectionAdapters.ts` |

### Boundary notes

- Catalog has its own outbox (catalog_outbox_events) with independent projection and broker delivery state; both dispatchers are disabled by default (CATALOG_*_DISPATCHER_ENABLED).
- Even GET /catalog/health requires the catalog actor.

Modules: `services/catalog/`, `routes/catalog.ts`

## Workflow operations (WF) — Generic platform

Pipeline process state, attributable operator commands, progress, recovery and scheduled dispatch.

### Owned collections

| Collection | Model | Record role | Owned state |
| --- | --- | --- | --- |
| `pipeline_runs` | PipelineRun | Operational authority | Pipeline lifecycle, correlation, counters, completion and recovery state |
| `pipeline_operation_commands` | PipelineOperationCommand | Operational authority | Attributable manual command, idempotency claim, dispatch claim and execution status |
| `pipeline_operation_audit` | PipelineOperationAudit | Operational evidence | Immutable accept/reject/dispatch/run decision trail |
| `pipeline_logs` | PipelineLog | Operational evidence | Run-scoped structured progress and diagnostic records |

### HTTP endpoints (18)

| Method | Path | Purpose | Legacy protection | OAuth scope | Effect | Module | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- |
| GET | `/scheduler/jobs` | List scheduler jobs and status (daily_pipeline, cpo_sources_hourly, news_sources_poll) | internal operator session (passkey or /authenticate) | `scheduler:manage` | R | `routes/platformAdmin.ts` |  |
| PUT | `/scheduler/jobs/:jobId` | Update cron expression and enabled flag | internal operator session (passkey or /authenticate) | `scheduler:manage` | W | `routes/platformAdmin.ts` | In-memory job state; not persisted. |
| POST | `/scheduler/jobs/:jobId/run` | Dispatch a scheduler job now | internal operator session (passkey or /authenticate) | `scheduler:manage` | W | `routes/platformAdmin.ts` | Runs the job in process (pipeline, CPO sources or news-source worker). |
| GET | `/pipeline/preflight` | Required/warning cross-checks for MongoDB, sources, active runs, scheduler, outbox and active LLM | none (private-network deployment assumed) | `pipeline:operate` | R | `routes/pipeline.ts` |  |
| POST | `/pipeline/operations/preview` | Read-only policy preview over a bounded enabled-source set | internal operator session; OAuth pipeline:operate identity when DPoP is on | `pipeline:operate` | R | `routes/pipeline.ts` | Body limited to operation, sourceIds, originalRunId. |
| POST | `/pipeline/operations/prepare` | Preflight and policy recheck; returns the digest-bound confirmation phrase | internal operator session; OAuth pipeline:operate identity when DPoP is on | `pipeline:operate` | R | `routes/pipeline.ts` | 503 pipeline_preflight_blocked when preflight is not ready. |
| POST | `/pipeline/operations/accept` | Exact-confirmation acceptance: atomic command + audit + outbox transaction; ingestion only | internal operator session; OAuth pipeline:operate identity when DPoP is on | `pipeline:operate` | W | `routes/pipeline.ts` | 202 with durable receipt; publishing always disabled. |
| GET | `/pipeline/operations/:commandId/status` | Caller-bound command, delivery and minimized run-status projection | internal operator session; OAuth pipeline:operate identity when DPoP is on | `pipeline:operate` | R | `routes/pipeline.ts` |  |
| POST | `/pipeline/run` | Compatibility alias for governed trigger acceptance | internal operator session; OAuth pipeline:operate identity when DPoP is on | `pipeline:operate` | W | `routes/pipeline.ts` | Never executes directly; deprecation candidate. |
| POST | `/pipeline/run/async` | Compatibility alias for governed trigger acceptance (returns the receipt) | internal operator session; OAuth pipeline:operate identity when DPoP is on | `pipeline:operate` | W | `routes/pipeline.ts` | Deprecation candidate. |
| GET | `/pipeline/runs/page` | Paginated pipeline run history | none (private-network deployment assumed) | `pipeline:operate` | R | `routes/pipeline.ts` |  |
| GET | `/pipeline/runs/:runId` | Pipeline run detail | none (private-network deployment assumed) | `pipeline:operate` | R | `routes/pipeline.ts` |  |
| GET | `/pipeline/runs/:runId/trace` | Redacted stage, source, advisory, correlation and AI execution evidence | none (private-network deployment assumed) | `pipeline:operate` | R | `routes/pipeline.ts` | Harness runs are projected without prompts/responses. |
| GET | `/pipeline/runs/:runId/output` | Run output: generated daily post, selected articles and linked newsletter document | none (private-network deployment assumed) | `pipeline:operate` | R | `routes/pipeline.ts` | Cross-context read (daily_posts, articles, newsletter_documents). |
| POST | `/pipeline/runs/:runId/recover` | Governed retry whose source IDs derive only from the persisted failed run | internal operator session; OAuth pipeline:operate identity when DPoP is on | `pipeline:operate` | W | `routes/pipeline.ts` |  |
| GET | `/pipeline/runs/:runId/logs/page` | Paginated run log stream | none (private-network deployment assumed) | `pipeline:operate` | R | `routes/pipeline.ts` |  |
| GET | `/system/logs/page` | Paginated pipeline logs with run/level/step/source filters | none (private-network deployment assumed) | `pipeline:operate` | R | `routes/system.ts` | Scope is pipeline:operate, not system:operations. |
| GET | `/system/logs/recent` | Most recent pipeline logs | none (private-network deployment assumed) | `pipeline:operate` | R | `routes/system.ts` |  |

### MCP surfaces (5)

| Kind | Name | Server | Purpose | HTTP scope / annotation | Effect | Notes |
| --- | --- | --- | --- | --- | --- | --- |
| tool | `get_pipeline_business_report` | daily-ev-business-intelligence v1.1.0 | Safe pipeline report: accepted/rejected signal counts and per-source counters; no raw logs, prompts or errors | read-only annotations | R |  |
| tool | `preview_pipeline_run` | daily_ev_pipeline_ops v1.0.0 | Immutable source set and server-side concurrency, cooldown and rate-limit blockers; creates nothing | pipeline:execute (internal token) | R |  |
| tool | `trigger_ingestion_pipeline` | daily_ev_pipeline_ops v1.0.0 | One bounded ingestion-only run: prepare → form elicitation → atomic command + audit + outbox | pipeline:execute (internal token) | W | sourceIds ≤20; idempotencyKey and reason required; never publishes. |
| tool | `get_pipeline_run_status` | daily_ev_pipeline_ops v1.0.0 | Minimized projection of one caller-owned command, its outbox delivery and stable run id | pipeline:execute (internal token) | R |  |
| tool | `retry_failed_sources` | daily_ev_pipeline_ops v1.0.0 | Bounded retry whose source set derives only from the original persisted failed outcomes | pipeline:execute (internal token) | W | Fresh elicitation per call. |

### Broker topics produced (1)

| Topic | Classification | Producer | Key | Consumer | Notes |
| --- | --- | --- | --- | --- | --- |
| `pipeline.operation.requested.v1` | Governed command, versioned | Pipeline operations accept (HTTP or MCP) via event_outbox | `commandId` | In-process pipeline operations dispatcher (PIPELINE_OPERATIONS_CONSUMER_ID) after outbox dispatch, under the shared ingestion lease | Declared in docker-compose/k8s but missing from EVENTING_PUBSUB_CATALOG.md. |

### Scheduled triggers (3)

| Job | Schedule | Enabled | Runs | Reaches |
| --- | --- | --- | --- | --- |
| `daily_pipeline` | `{DAILY_POST_MINUTE_UTC} {DAILY_POST_HOUR_UTC} * * * (default 5 0 * * *, UTC)` | enabled | runPipeline(trigger=scheduled): ingestion → enrichment → dedup → ranking → daily post → newsletter document | SA, CE, DEDUP, PUB, NL |
| `cpo_sources_hourly` | `0 * * * * (UTC)` | enabled | CPO source-config pipeline for enabled sources under the CPO_PIPELINE_LOCK lease | CPO |
| `news_sources_poll` | `NEWS_SOURCE_WORKER_CRON (default */15 * * * *)` | NEWS_SOURCE_WORKER_ENABLED (default false) | Due RSS and scrape sources through the bounded news-source worker pool (ADR-0011) | SA |

### Boundary notes

- Scheduler job control is served by the platform-admin route module under scheduler:manage; the context map does not name an owner. It is catalogued here because the jobs are attributable pipeline commands.
- Every mutation is ingestion-only: accepted commands are written transactionally (command + audit + outbox) and executed later by the in-process dispatcher with publishing disabled.
- routes/pipeline.ts reads run/log/harness/post/article models directly (DDD-EDA-029).

Modules: `services/pipeline.ts`, `services/pipelineOperations/`, `services/pipelinePreflight.ts`, `services/pipelineTrace.ts`, `services/scheduler.ts`, `pipelineMcp/`, `routes/pipeline.ts`, `routes/platformAdmin.ts (scheduler routes)`, `routes/system.ts (logs)`

## Identity and administration (IAM) — Generic platform

Internal auth tokens, shared attempt/rate state, passkeys and one-use challenges, encrypted runtime secrets, grants and scheduler leases.

### Owned collections

| Collection | Model | Record role | Owned state |
| --- | --- | --- | --- |
| `internal_auth_tokens` | InternalAuthToken | Operational authority | Internal session/token identity, expiry, use and revocation state |
| `internal_auth_passkeys` | InternalAuthPasskey | Operational authority | Registered passkey credential and replay counter |
| `internal_auth_passkey_challenges` | InternalAuthPasskeyChallenge | Operational authority | One-use, TTL-bound registration/authentication challenge |
| `runtime_secrets` | RuntimeSecret | Operational authority | Encrypted runtime secret material and masked metadata (also the AES-256-GCM X token envelope) |
| `runtime_leases` | RuntimeLease | Operational authority | TTL-bound scheduler/worker lease and fencing token |
| `internal_auth_attempt_states` | InternalAuthAttemptState | Operational authority | TTL-bound, keyed account/source request-rate and failed-password lock state shared by all replicas |

### HTTP endpoints (15)

| Method | Path | Purpose | Legacy protection | OAuth scope | Effect | Module | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- |
| POST | `/authenticate` | Issue an internal auth token (recovery/CLI; the dashboard uses passkeys) | username/password, private network, rate-limited, min-response delay | `baseline` | W | `routes/platformAdmin.ts` | No route scope in OAuth mode; internal credential check still applies. |
| POST | `/logout` | Revoke the internal token/session | internal operator session (passkey or /authenticate) | `baseline` | W | `routes/platformAdmin.ts` |  |
| GET | `/business` | Internal-auth protected business check | internal operator session (passkey or /authenticate) | `baseline` | R | `routes/platformAdmin.ts` |  |
| GET | `/system/setup-readiness` | Active draft provider and boolean credential readiness for the dashboard landing page | none (private-network deployment assumed) | `baseline` | R | `routes/platformAdmin.ts` | Intentionally public in legacy mode; never returns values, previews or X state; no-store. |
| GET | `/auth/policy` | Internal token/session policy | internal operator session (passkey or /authenticate) | `system:config` | R | `routes/platformAdmin.ts` |  |
| GET | `/system/config` | List runtime configuration | internal operator session (passkey or /authenticate) | `system:config` | R | `routes/platformAdmin.ts` |  |
| PUT | `/system/config/:key` | Update one runtime configuration key | internal operator session (passkey or /authenticate) | `system:config` | W | `routes/platformAdmin.ts` |  |
| GET | `/system/secrets` | List runtime secret metadata with masked previews | internal operator session (passkey or /authenticate) | `system:secrets` | R | `routes/platformAdmin.ts` | Plaintext is never returned. |
| PUT | `/system/secrets/:key` | Set a runtime secret (encrypted at rest with RUNTIME_SECRETS_MASTER_KEY) | internal operator session (passkey or /authenticate) | `system:secrets` | W | `routes/platformAdmin.ts` | Rejects non-ASCII X client ids (invalid_x_client_id). |
| DELETE | `/system/secrets/:key` | Clear a runtime secret | internal operator session (passkey or /authenticate) | `system:secrets` | W | `routes/platformAdmin.ts` |  |
| GET | `/auth/passkeys/status` | Credential count and local bootstrap availability (no credential material) | exact browser-origin allowlist + rate limit | `pre-auth` | R | `routes/passkeyAuth.ts` | Accepts X-Passkey-Origin when Referer is suppressed. |
| POST | `/auth/passkeys/registration/options` | Create a one-use registration challenge | exact browser-origin allowlist + rate limit; local bootstrap for the first credential, active session thereafter | `pre-auth` | W | `routes/passkeyAuth.ts` |  |
| POST | `/auth/passkeys/registration/verify` | Verify attestation; persist public credential, counter, transports and opaque user handle | exact browser-origin allowlist + rate limit; challenge, RP ID, user verification | `pre-auth` | W | `routes/passkeyAuth.ts` |  |
| POST | `/auth/passkeys/authentication/options` | Create a one-use discoverable-credential assertion challenge | exact browser-origin allowlist + rate limit | `pre-auth` | W | `routes/passkeyAuth.ts` |  |
| POST | `/auth/passkeys/authentication/verify` | Verify assertion, update counter and issue a revocable internal JWT session | exact browser-origin allowlist + rate limit; challenge, RP ID, user verification, signature counter | `pre-auth` | W | `routes/passkeyAuth.ts` |  |

### Outbound integrations (1)

| System | Protocol / endpoint | Configuration keys | Purpose | Adapter |
| --- | --- | --- | --- | --- |
| Keycloak / OIDC issuer | JWKS at {issuer}/protocol/openid-connect/certs (or OAUTH2_JWKS_JSON); DPoP-bound token verification | `OAUTH2_ISSUER_URL, OAUTH2_AUDIENCE, OAUTH2_JWKS_URI, OAUTH2_JWKS_JSON` | OAuth 2.1 + DPoP verification (also for the editorial MCP HTTP listener) | `security/oauthDpop.ts, infrastructure/security/mcpOidcTokenVerifier.ts` |

### Boundary notes

- Two authentication modes coexist: legacy internal session (passkey or /authenticate) and OAuth 2.1 + PKCE + DPoP (Keycloak). See the access model section.
- @simplewebauthn/server may only be imported under infrastructure/webauthn/ (package import policy).

Modules: `services/internalAuth.ts`, `services/internalAuth/`, `services/internalAuthBoundary.ts`, `services/passkeyAuth/`, `services/platformAdmin/`, `services/runtimeAdmin.ts`, `services/runtimeLease.ts`, `security/`, `infrastructure/webauthn/`, `routes/platformAdmin.ts`, `routes/passkeyAuth.ts`

## Event delivery (EVT) — Generic platform

Transactional outbox dispatch, dead letters, replay audit, dispatch runs and consumer offsets over Kafka/Redpanda or RabbitMQ.

### Owned collections

| Collection | Model | Record role | Owned state |
| --- | --- | --- | --- |
| `event_outbox` | EventOutbox | Technical delivery | Canonical event dispatch claim, retry, ordering metadata and delivery status |
| `event_dead_letters` | EventDeadLetter | Technical delivery | Terminal delivery failure, replay count and resolution state |
| `event_replay_audit` | EventReplayAudit | Operational evidence | Attributable replay request, state transition and error snapshot |
| `event_dispatch_runs` | EventDispatchRun | Operational evidence | Dispatcher batch result and delivery counters |
| `event_consumer_offsets` | EventConsumerOffset | Technical delivery | Last-dispatched marker by consumer/topic; explicitly not a durable consumer inbox claim |

### Outbound integrations (2)

| System | Protocol / endpoint | Configuration keys | Purpose | Adapter |
| --- | --- | --- | --- | --- |
| Kafka / Redpanda | kafkajs producer, LegacyPartitioner, policy routing; KAFKA_TOPIC_PREFIX | `KAFKA_BROKERS_CSV, KAFKA_CLIENT_ID, EVENT_BROKER_KAFKA_TOPICS_CSV` | Stream/analytics delivery for outbox events | `services/eventing/broker.ts` |
| RabbitMQ | amqplib, exchange eventing.topic, routing prefix | `RABBITMQ_URL, RABBITMQ_EXCHANGE, EVENT_BROKER_RABBITMQ_TOPICS_CSV` | Task/command delivery when routed by policy | `services/eventing/broker.ts` |

### Boundary notes

- No HTTP surface. Operated through npm scripts (eventing:dlq:replay, eventing:mongo:status, eventing:init) and observed through /health/verbose and /ready.
- event_consumer_offsets is a dispatch marker only; durable consumer inbox claims remain PLAT-002.

Modules: `services/eventing/outbox.ts`, `services/eventing/broker.ts`, `services/eventing/envelope.ts`, `src/scripts/replayDeadLetters.ts`, `src/scripts/reportEventingMongoStatus.ts`

## Model gateway and harness (LLM) — Generic platform

Provider policy, DLP and endpoint policy, redacted run evidence and bounded local chat sessions. Holds no publishing, secret, migration or infrastructure authority.

### Owned collections

| Collection | Model | Record role | Owned state |
| --- | --- | --- | --- |
| `ai_harness_runs` | AiHarnessRun | Operational evidence | Data-minimized model-run, step, evaluation, policy and failure evidence |
| `local_llm_prompt_runs` | LocalLlmPromptRun | Operational evidence | Local-provider prompt request/response trace, model choice, timing and error evidence |
| `local_llm_chat_sessions` | LocalLlmChatSession | Operational authority | Bounded local-model chat session and embedded message history; never editorial authority |

### HTTP endpoints (7)

| Method | Path | Purpose | Legacy protection | OAuth scope | Effect | Module | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- |
| POST | `/local-llm/prompt` | One-shot prompt through the gateway (provider local\|huggingface), optionally stored as a run | none (private-network deployment assumed); single-operator owner | `news:write` | X | `routes/localLlm.ts` | Server-configured models only; inline credentials rejected; Retry-After on capacity. |
| GET | `/local-llm/runs/page` | Prompt run history for the owner | none (private-network deployment assumed) | `baseline` | R | `routes/localLlm.ts` | Owner = OAuth subject/client or the single-operator id. |
| GET | `/local-llm/runs/:runId` | Prompt run detail (redacted request/response) | none (private-network deployment assumed) | `baseline` | R | `routes/localLlm.ts` |  |
| POST | `/local-llm/sessions` | Create a bounded chat session (endpoint policy enforced) | none (private-network deployment assumed) | `news:write` | W | `routes/localLlm.ts` |  |
| GET | `/local-llm/sessions/page` | Session list for the owner | none (private-network deployment assumed) | `baseline` | R | `routes/localLlm.ts` |  |
| GET | `/local-llm/sessions/:sessionId` | Session detail with messages | none (private-network deployment assumed) | `baseline` | R | `routes/localLlm.ts` |  |
| POST | `/local-llm/sessions/:sessionId/messages` | Chat round-trip (24 retained messages, 30k-character history budget) | none (private-network deployment assumed) | `news:write` | X | `routes/localLlm.ts` |  |

### Outbound integrations (7)

| System | Protocol / endpoint | Configuration keys | Purpose | Adapter |
| --- | --- | --- | --- | --- |
| Local OpenAI-compatible server | POST {LOCAL_LLM_BASE_URL}/v1/chat/completions (llama.cpp, LM Studio, bundled mock) | `LOCAL_LLM_BASE_URL, LOCAL_LLM_MODEL, LOCAL_LLM_API_KEY` | Provider local | `services/llmGateway/strategies.ts` |
| Ollama | POST {OLLAMA_BASE_URL}/api/chat | `OLLAMA_BASE_URL, OLLAMA_MODEL` | Provider ollama (default LLM_PROVIDER) | `services/llmGateway/strategies.ts` |
| Hugging Face | router.huggingface.co or a configured Inference Endpoint (TGI/vLLM) | `HUGGINGFACE_API_KEY, HUGGINGFACE_MODEL_ID, HUGGINGFACE_ENDPOINT_URL` | Provider huggingface (Turkish models) | `services/huggingface.ts via gateway` |
| OpenAI | openai SDK chat completions | `OPENAI_API_KEY, OPENAI_MODEL` | Provider openai / HF fallback | `services/llmGateway/strategies.ts` |
| Anthropic | @anthropic-ai/sdk messages | `ANTHROPIC_API_KEY, ANTHROPIC_MODEL` | Provider anthropic | `services/llmGateway/strategies.ts` |
| xAI | OpenAI-compatible chat at XAI_BASE_URL | `XAI_API_KEY, XAI_MODEL` | Provider xai | `services/llmGateway/strategies.ts` |
| MCP client Sampling (editorial) | Sampling requests answered by the MCP client; the client-side callback routes to EDITORIAL_SAMPLING_PROVIDER | `EDITORIAL_SAMPLING_PROVIDER, EDITORIAL_SAMPLING_MODEL, EDITORIAL_SAMPLING_ENDPOINT_URL` | Editorial drafts without server-held credentials | `mcpClient/editorialSamplingCallback.ts` |

### Boundary notes

- Feature services must call providers through services/llmGateway/; direct imports of huggingface.ts or localLlm.ts from routes or feature services are forbidden by architecture-boundaries.json.
- HTTP prompt/chat routes accept only server-configured models and reject inline credentials; admission is capped per principal and globally.

Modules: `services/llmGateway/`, `services/localLlm.ts`, `services/huggingface.ts`, `services/editorialHarness/`, `services/editorialStyle/`, `mcpClient/editorialSamplingCallback.ts`, `routes/localLlm.ts`

## Data migration and reconciliation (MIG) — Generic platform

Versioned migration execution and immutable reconciliation evidence.

### Owned collections

| Collection | Model | Record role | Owned state |
| --- | --- | --- | --- |
| `data_migration_runs` | DataMigrationRun | Operational evidence | Versioned source fingerprint, counts, status and immutable migration failure evidence |

### Outbound integrations (1)

| System | Protocol / endpoint | Configuration keys | Purpose | Adapter |
| --- | --- | --- | --- | --- |
| MongoDB 8 replica set rs0 | Mongoose 9 for application writes; native driver (read-only) for the BI MCP; transactions, strict schemas, index sync | `MONGODB_URI, MONGODB_REQUIRE_REPLICA_SET, MONGODB_MAX_POOL_SIZE` | Sole authoritative persistence for all 48 collections | `infrastructure/mongodb/` |

### Boundary notes

- No HTTP or MCP surface; CLI only (npm run mongo:*).

Modules: `src/scripts/reconcileMongoMigration.ts`, `src/scripts/migrateLocalLlmOwnership.ts`, `src/scripts/ensureMongoIndexes.ts`, `src/scripts/verifyMongoQueryPlans.ts`, `src/scripts/verifyMongoDistributionPolicy.ts`

## Observability (OBS) — Generic platform

Derived metrics, traces, logs, dashboards and correlation views only; owns no collections.

### HTTP endpoints (7)

| Method | Path | Purpose | Legacy protection | OAuth scope | Effect | Module | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- |
| GET | `/health` | Status-only liveness ({"status":"ok"}) | public | `bypass` | R | `routes/health.ts` | Only path in OAUTH2_BYPASS_PATHS_CSV by default; Cache-Control: no-store. |
| GET | `/ready` | Status-only readiness: MongoDB writable primary + outbox broker within a bounded deadline | public | `pre-auth` | R | `routes/health.ts` | Shared in-flight probe, 1 s cache, 200/503 only. |
| GET | `/health/verbose` | Diagnostics across storage, secrets, outbox, scheduler, connectors, pipeline, sanity checks and integrations; external probes only with probe=true | none (private-network deployment assumed) | `system:operations` | R | `routes/health.ts` | External probes are DNS-pinned, no-redirect, shared and briefly cached; Serper probe intentionally skipped. |
| GET | `/metrics` | Prometheus process, HTTP, pipeline, connector and reliability metrics on the public listener | none (private-network deployment assumed) | `system:operations` | R | `infrastructure/observability/metrics.ts` | Cluster Prometheus uses the separate internal listener instead. |
| GET | `/system/metrics` | Aggregated metrics: articles by day/topic/status, runs by day, log levels, recovery, editorial harness | none (private-network deployment assumed) | `system:operations` | R | `routes/system.ts` |  |
| GET | `/system/recovery` | Recovery counters by pipeline step over a day window | none (private-network deployment assumed) | `system:operations` | R | `routes/system.ts` |  |
| GET | `/stats` | Top-level counters: sources, articles, runs, duplicates | none (private-network deployment assumed) | `baseline` | R | `routes/posts.ts` | Derived cross-context counters; served by the posts router. |

### Other HTTP listeners (1)

| Method | Address | Purpose | Protection | Effect | Module | Notes |
| --- | --- | --- | --- | --- | --- | --- |
| GET | `127.0.0.1:9090/metrics (internal listener)` | Unauthenticated Prometheus scrape endpoint on a dedicated listener | none; NetworkPolicy-restricted in Kubernetes; INTERNAL_METRICS_ENABLED=false by default | R | `infrastructure/observability/internalMetricsServer.ts` | Keeps the main API's OAuth+DPoP boundary intact. |

### Outbound integrations (1)

| System | Protocol / endpoint | Configuration keys | Purpose | Adapter |
| --- | --- | --- | --- | --- |
| OpenTelemetry collector | OTLP http/protobuf traces (parentbased_traceidratio 0.25) | `OTEL_EXPORTER_OTLP_ENDPOINT, OTEL_SERVICE_NAME` | Distributed tracing (disabled without an endpoint) | `infrastructure/observability/instrumentation.ts` |

### Boundary notes

- Public-listener /metrics requires DPoP + system:operations; cluster Prometheus scrapes the separate unauthenticated internal listener (127.0.0.1:9090 by default, NetworkPolicy-restricted in Kubernetes).
- routes/health.ts reads several models directly (DDD-EDA-029).

Modules: `infrastructure/observability/`, `services/health/`, `routes/health.ts`, `routes/system.ts (metrics, recovery)`, `routes/posts.ts (/stats)`

## Composition root and cross-context adapters (XCUT) — Cross-cutting (not a bounded context)

Surfaces that belong to the Express composition root or deliberately span several contexts (root redirects, static dashboard, cross-context MCP prompts).

### Other HTTP listeners (2)

| Method | Address | Purpose | Protection | Effect | Module | Notes |
| --- | --- | --- | --- | --- | --- | --- |
| GET | `/ and /api` | Redirect to /dashboard/ (SERVE_DASHBOARD_STATIC=true) or JSON status pointing at /api | public | R | `src/server.ts` | Composition root; not part of the API router. |
| GET | `/dashboard/* and /api/dashboard/*` | Bundled dashboard static assets plus one exact-route locked vendor asset | public; loopback-IP requests redirected to localhost for passkey origin | R | `src/server.ts, infrastructure/http/dashboardVendorAssets.ts` | Only when SERVE_DASHBOARD_STATIC=true; never mounts node_modules. |

### MCP surfaces (2)

| Kind | Name | Server | Purpose | HTTP scope / annotation | Effect | Notes |
| --- | --- | --- | --- | --- | --- | --- |
| prompt | `daily_ev_ai_market_intelligence` | daily-ev-business-intelligence v1.1.0 | Source-grounded EV/AI market brief built from the three read-only tools (days 1–31, en\|tr) | — | R | Cross-context prompt template. |
| prompt | `monitor_tesla_nvidia_battery_physical_ai` | daily-ev-business-intelligence v1.1.0 | Repeatable Tesla/FSD, NVIDIA, battery and Physical AI watch lanes over search_business_news | — | R | Cross-context prompt template. |

### Boundary notes

- Listed for completeness; nothing here holds business authority.

Modules: `src/server.ts`, `routes/api.ts (composition)`, `routes/apiMount.ts`, `mcp/businessIntelligenceMcp.ts (prompts)`

## MCP servers

| Server | Version | Registration | Transport | Entry | Capabilities | Authentication | Data access | ADRs | Docs / guardrail |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `daily-ev-business-intelligence` | 1.1.0 | daily_ev_business (.codex/config.toml) | STDIO | npm run mcp:business · scripts/mcp-business-intelligence.sh | tools, prompts, resources, logging; request-scoped monotonic progress | Trusted local Codex workspace; MCP roots authorization (mcp/rootAuthorization.ts) | Read-only native MongoDB driver adapter with explicit projections; excludes raw HTML, embeddings, prompts, source auth/config, raw errors, audit history and secret collections | ADR-0015, ADR-0018, ADR-0019, ADR-0020 | docs/BUSINESS_INTELLIGENCE_MCP.md · scripts/check_business_mcp_guardrails.mjs |
| `daily-ev-editorial-hitl` | 1.2.0 | daily_ev_editorial_hitl (.codex/config.toml) | STDIO (local_stdio) or Streamable HTTP on 127.0.0.1:3001/mcp (oauth_http) | npm run mcp:editorial-hitl · npm run mcp:editorial-hitl:http · scripts/mcp-editorial-hitl.sh | tools, logging; requires client Sampling (prepare) and form Elicitation (review, publish) | STDIO: local operator; HTTP: OIDC bearer with scopes daily-ev:editorial:read / daily-ev:editorial:review / daily-ev:x:publish, identity re-checked before every action | X approval drafts (posted_news) through XApprovalService; X credentials stay inside the encrypted infrastructure adapter | ADR-0016, ADR-0017, ADR-0018, ADR-0019, ADR-0020 | docs/EDITORIAL_HITL_MCP.md · scripts/check_editorial_hitl_mcp_guardrails.mjs |
| `daily_ev_pipeline_ops` | 1.0.0 | daily_ev_pipeline_ops (.codex/config.toml, disabled by default) | STDIO (local only) | npm run mcp:pipeline-operations · scripts/mcp-pipeline-operations.sh | tools, logging; requires form Elicitation for trigger and retry | Short-lived internal operator token supplied at process launch; server-owned pipeline:execute scope validated on every call | PipelineOperationsService only: preview/status reads, transactional command + audit + outbox writes; never calls workers, brokers, schedulers, publishing, models, shell, browser, filesystem, Kubernetes, configuration or secrets | ADR-0021 | docs/PIPELINE_OPERATIONS_MCP.md · scripts/check_pipeline_operations_mcp_guardrails.mjs |

## Access model

**Legacy dashboard mode (`OAUTH2_DPOP_ENABLED=false`).** Operator identity is a revocable internal JWT session issued by a WebAuthn passkey ceremony (or `POST /authenticate` for recovery). It is required by platform-admin, X OAuth management, pipeline mutations, the HITL X commands and catalog routes. Everything else is unauthenticated and relies on private-network deployment, CORS allow-listing and `INTERNAL_AUTH_REQUIRE_PRIVATE_NETWORK`.

**OAuth 2.1 + PKCE + DPoP (`OAUTH2_DPOP_ENABLED=true`).** Every route except bypass and pre-auth surfaces requires a DPoP-bound Keycloak access token plus the baseline scopes, then the route scope below. Internal-session and catalog-actor checks still apply on top.

| Scope | Route groups | Note |
| --- | --- | --- |
| `bypass` | GET /health only (OAUTH2_BYPASS_PATHS_CSV) | No token required. |
| `pre-auth` | /ready, /auth/passkeys/*, GET /oauth/x/callback | Mounted before the DPoP middleware; protected by their own protocol controls. |
| `baseline` | Every other GET/HEAD not listed below, plus POST /authenticate, POST /logout | DPoP-bound access token with OAUTH2_REQUIRED_SCOPES_CSV (openid, profile, email); no route scope. |
| `system:operations` | /health/verbose, /metrics, /system/metrics, /system/recovery | Any method. |
| `system:secrets` | /system/secrets/*, /oauth/x/* (connect, status, refresh, connection) | Any method; internal operator session still required. |
| `system:config` | /system/config/*, /auth/policy | Any method; internal operator session still required. |
| `scheduler:manage` | /scheduler/jobs/* | Any method; internal operator session still required. |
| `catalog:manage` | /catalog/* | Any method; catalog actor still required. |
| `pipeline:operate` | /pipeline/*, /cpo-pricing-engine/pipeline/*, /cpo-pricing-engine/scaling, /system/logs/* | Any method; pipeline mutations also need a complete OAuth identity (sub, client, exp). |
| `cpo:manage` | /cpo-pricing-engine/source-configs/* (any method); other /cpo-pricing-engine mutations |  |
| `sources:manage` | /x/preview, /x/api-request (any method); /sources/* and /scraper-improvements/* mutations |  |
| `news:write` | All remaining mutations: articles, article status, newsletter, dedup-engine runs, local-llm prompts/sessions, posted-news HITL commands | Default mutation scope. |

### Clients and consumers

| Client | How it authenticates | Uses | Source |
| --- | --- | --- | --- |
| Bundled dashboard | Express static /dashboard/; WebAuthn passkey → internal session; legacy mode | REST (all) | nodejs/public |
| Decoupled SPA | Vite app; Keycloak public client daily-ev-spa; authorization code + PKCE S256; DPoP-bound tokens kept in memory only (ApiTokenManager) | REST under OAuth2.1 + DPoP | ui/ |
| Codex (local) | STDIO MCP via .codex/config.toml: daily_ev_business, daily_ev_editorial_hitl, daily_ev_pipeline_ops (disabled by default) | MCP tools, prompts, resource | .codex/config.toml |
| Grok custom MCP | Streamable HTTP with OIDC bearer against the editorial listener | Editorial HITL tools | editorialMcp/editorialHitlHttpRuntime.ts |
| Prometheus | Scrapes the internal metrics listener (cluster) or /metrics with DPoP + system:operations | Metrics | k8s/observability |
| Scheduler (node-cron) | In-process cron dispatching daily_pipeline, cpo_sources_hourly, news_sources_poll | Pipeline commands | services/scheduler.ts |
| X (redirect) | User-agent redirect to /oauth/x/callback after authorization | OAuth callback | routes/xOAuth.ts |
| CLI / CI scripts | npm run scripts for seeding, migrations, eventing ops, UAT, guardrails | Application services directly | nodejs/package.json |

## Boundary notes and drift

- **[drift] Eventing catalogue is two topics short.** nodejs/docs/EVENTING_PUBSUB_CATALOG.md lists 14 Kafka topics; docker-compose.yml (redpanda-init) and the Kubernetes redpanda-event-topics contract provision 16. catalog.product.changed and pipeline.operation.requested.v1 are missing from the document. _(nodejs/docs/EVENTING_PUBSUB_CATALOG.md · docker-compose.yml)_
- **[drift] Collection count prose says 47, table says 48.** docs/architecture/CURRENT_DOMAIN_DATA_OWNERSHIP.md states 47 collection bindings and 47 registrations in its prose and reproducible-evidence commands, but its catalogue table and count reconciliation contain 48 rows (internal_auth_attempt_states was appended after the evidence date). The counts in the evidence section need refreshing. _(docs/architecture/CURRENT_DOMAIN_DATA_OWNERSHIP.md)_
- **[gap] Editorial MCP HTTP listener and internal metrics listener are undocumented as surfaces.** nodejs/docs/API_CATALOGUE.md covers the three MCP servers' tools but not the Streamable HTTP adapter (127.0.0.1:3001 /mcp, /.well-known/oauth-protected-resource, /health) or the dedicated 9090 metrics listener as catalogued surfaces. Both are inventoried here. _(editorialMcp/editorialHitlHttpRuntime.ts · infrastructure/observability/internalMetricsServer.ts)_
- **[gap] Seven route modules still bypass application ports (DDD-EDA-029).** routes/api.ts, health.ts, localLlm.ts, pipeline.ts, posts.ts, sources.ts and system.ts import infrastructure/mongodb/models directly. The boundary checklist does not yet deny every such import. Rows served by these modules are marked in the per-context notes. _(docs/DDD_HEX_MICROSERVICES_REFACTOR_PLAN.md)_
- **[assignment] Five surfaces have no named owner in the context map.** The EPDK station facade (/epdk/*), scheduler job control (/scheduler/jobs/*), GET /taxonomy/packs, GET /stats and POST /x/api-request are not assigned by the DDD context map. This catalogue assigns them to CPO pricing (anti-corruption read facade), Workflow operations, Source acquisition, Observability and Source acquisition respectively, and marks each row. An ADR amendment would make the assignment authoritative. _(docs/DDD_HEX_MICROSERVICES_REFACTOR_PLAN.md)_
- **[observation] Scope classification has non-obvious edges.** /system/logs/* requires pipeline:operate rather than system:operations; /oauth/x/* requires system:secrets; /cpo-pricing-engine/scaling requires pipeline:operate; /x/preview requires sources:manage even though it is a GET; /catalog/health requires the catalog actor. Clients that assume scope-by-prefix will be surprised. _(security/oauthDpop.ts)_
- **[observation] Legacy mode leaves most read and write routes unauthenticated.** With OAUTH2_DPOP_ENABLED=false only platform-admin, X OAuth, pipeline mutations, HITL X commands and catalog routes require an operator session. Source CRUD, article status, newsletter drafting/authorization, dedup runs, CPO reviews, EPDK reads and local-LLM prompts rely on private-network deployment, CORS and INTERNAL_AUTH_REQUIRE_PRIVATE_NETWORK. This matches the local-first positioning but should be explicit in any exposure decision. _(routes/*.ts · docs/RUNBOOK.md)_
- **[observation] Four compatibility stubs are deprecation candidates.** POST /pipeline/run and /pipeline/run/async now only alias governed acceptance; the two post-to-x routes always answer 409 hitl_draft_required. They can be retired once dashboard/SPA callers move to the governed paths. _(routes/pipeline.ts · routes/newsletter.ts)_
- **[observation] Broker consumers are not part of the code base.** A code search over nodejs/src found no broker consumer registration; the only in-repo consumers are in-process dispatchers (pipeline operations, catalog projection/broker). PLAT-002 (durable inbox claims) and PLAT-011 (schema/aggregate version split) gate any external consumer. _(services/eventing/ · services/pipelineOperations/dispatcher.ts)_

## Method

- A REST endpoint is one `router.<method>(path)` registration in `nodejs/src/routes` or the metrics router; the `/api` mirror is not counted twice.
- Root redirects, static dashboard files, the internal metrics listener and the editorial MCP HTTP transport are listed as listeners, not endpoints.
- Broker topics are the 16 names provisioned by `docker-compose.yml` (`redpanda-init`); in-memory scheduler events are excluded.
- Collections are the 48 Mongoose registrations in `infrastructure/mongodb/models.ts` as catalogued in the data-ownership document.
- Context assignment follows the repository context map first, the owning service module second, and is marked where neither settles it.
- Only names, paths and configuration keys appear here; no secret values were read or recorded.

Sources read: README.md, AGENTS.md, nodejs/README.md (excerpts); docs/DDD_HEX_MICROSERVICES_REFACTOR_PLAN.md (context map, dependency rule, gaps); docs/architecture/CURRENT_DOMAIN_DATA_OWNERSHIP.md (48 collections, record roles); nodejs/docs/API_CATALOGUE.md, EVENTING_PUBSUB_CATALOG.md, INTEGRATION_MAP.md; nodejs/config/architecture-boundaries.json, scripts/check_architecture_boundaries.mjs; nodejs/src/server.ts, routes/*.ts (all 18 modules), security/oauthDpop.ts; nodejs/src/mcp/businessIntelligenceMcp.ts, editorialMcp/editorialHitlMcp.ts, editorialMcp/editorialHitlHttpRuntime.ts, pipelineMcp/pipelineOperationsMcp.ts; nodejs/src/services/scheduler.ts, connectors/x.ts, connectors/grok.ts, xPublisher.ts, llmGateway/types.ts, infrastructure/observability/internalMetricsServer.ts; nodejs/.env.example, nodejs/package.json, docker-compose.yml, ui/.env.example, postman/README.md
