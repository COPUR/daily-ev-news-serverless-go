# API Catalogue

Last reviewed: 2026-08-27

This catalogue is the route-level inventory for the Node runtime API.

## 1) Base URL and Routing

API router is mounted twice in `$REPO_ROOT/nodejs/src/server.ts`:

1. root mount: `app.use(apiRouter)`
2. prefixed mount: `app.use("/api", apiRouter)`

Every endpoint below is reachable via both forms:

1. `/<path>`
2. `/api/<path>`

Example:

1. `GET /health`
2. `GET /api/health`

## 2) Authentication Modes and Route Protection

| Mode | Main switches | Route protection behavior |
| --- | --- | --- |
| Legacy dashboard/internal auth | `OAUTH2_DPOP_ENABLED=false` | Routes are not DPoP-gated. Internal platform auth is still required for internal-protected endpoints (for example `/system/config` and `/system/secrets`). |
| OAuth2.1 + PKCE + DPoP | `OAUTH2_DPOP_ENABLED=true` plus issuer/audience/JWKS config | All non-bypassed routes pass through DPoP middleware in `$REPO_ROOT/nodejs/src/security/oauthDpop.ts`. |

Default DPoP bypass paths:

1. `/health`
2. `/health/verbose`

Internal auth-protected endpoints are enforced by platform admin service authorization:

1. `/business`
2. `/auth/policy`
3. `/system/config*`
4. `/system/secrets*`
5. `/oauth/x/connect`, `/oauth/x/status`, `/oauth/x/refresh`, and `/oauth/x/connection`

The bundled dashboard uses WebAuthn passkeys for operator authentication. The
passkey ceremony endpoints are mounted before DPoP enforcement because the
browser has no API token before authentication. They remain bound to an exact
allowlisted origin and RP ID, require user verification, consume one-time
short-lived challenges, and issue the same revocable internal session used by
protected platform-admin routes.

`GET /oauth/x/callback` is intentionally mounted before API DPoP enforcement
because X redirects the user agent without an API access token. It remains
state-bound, one-time, TTL-limited, PKCE-verified, and returns only a sanitized
dashboard redirect. Callback `code` and `state` query values are not logged.

Reference:

1. `$REPO_ROOT/nodejs/src/routes/api.ts`
2. `$REPO_ROOT/nodejs/src/routes/platformAdmin.ts`
3. `$REPO_ROOT/nodejs/src/security/oauthDpop.ts`

## 3) Endpoint Inventory

### 3.1 Health

| Method | Path | Purpose | Route module |
| --- | --- | --- | --- |
| `GET` | `/health` | Liveness health | `$REPO_ROOT/nodejs/src/routes/health.ts` |
| `GET` | `/health/verbose` | Extended runtime/integration probes | `$REPO_ROOT/nodejs/src/routes/health.ts` |

### 3.2 Platform Admin and Runtime Control

| Method | Path | Purpose | Route module |
| --- | --- | --- | --- |
| `POST` | `/authenticate` | Recovery/CLI internal auth token issuance; not used by the dashboard | `$REPO_ROOT/nodejs/src/routes/platformAdmin.ts` |
| `POST` | `/logout` | Internal auth token/session revoke | `$REPO_ROOT/nodejs/src/routes/platformAdmin.ts` |
| `GET` | `/business` | Internal-auth protected business check | `$REPO_ROOT/nodejs/src/routes/platformAdmin.ts` |
| `GET` | `/auth/policy` | Internal auth token/session policy | `$REPO_ROOT/nodejs/src/routes/platformAdmin.ts` |
| `GET` | `/scheduler/jobs` | Scheduler job list/status | `$REPO_ROOT/nodejs/src/routes/platformAdmin.ts` |
| `PUT` | `/scheduler/jobs/:jobId` | Update scheduler expression/enabled flag | `$REPO_ROOT/nodejs/src/routes/platformAdmin.ts` |
| `POST` | `/scheduler/jobs/:jobId/run` | Manual scheduler dispatch | `$REPO_ROOT/nodejs/src/routes/platformAdmin.ts` |
| `GET` | `/system/setup-readiness` | Read-only BAU setup readiness without secret values or masked previews | `$REPO_ROOT/nodejs/src/routes/platformAdmin.ts` |
| `GET` | `/system/config` | List runtime config | `$REPO_ROOT/nodejs/src/routes/platformAdmin.ts` |
| `PUT` | `/system/config/:key` | Update runtime config key | `$REPO_ROOT/nodejs/src/routes/platformAdmin.ts` |
| `GET` | `/system/secrets` | List runtime secret metadata (masked) | `$REPO_ROOT/nodejs/src/routes/platformAdmin.ts` |
| `PUT` | `/system/secrets/:key` | Set runtime secret value | `$REPO_ROOT/nodejs/src/routes/platformAdmin.ts` |
| `DELETE` | `/system/secrets/:key` | Clear runtime secret value | `$REPO_ROOT/nodejs/src/routes/platformAdmin.ts` |

`GET /system/setup-readiness` intentionally does not require the internal
operator session in legacy mode so the dashboard can choose a safe landing page
before passkey authentication. It returns only the active draft provider and
boolean credential readiness, is served with `Cache-Control: no-store`, and
never returns a credential value, masked preview, X account state, or mutable
configuration. OAuth2/DPoP enforcement still applies when that mode is enabled.

### 3.2A Passkey Operator Authentication

| Method | Path | Protection | Purpose | Route module |
| --- | --- | --- | --- | --- |
| `GET` | `/auth/passkeys/status` | Exact allowed browser origin | Return credential count and local bootstrap availability without credential material | `$REPO_ROOT/nodejs/src/routes/passkeyAuth.ts` |
| `POST` | `/auth/passkeys/registration/options` | Local bootstrap for the first credential; active internal session thereafter | Create a one-use registration challenge | `$REPO_ROOT/nodejs/src/routes/passkeyAuth.ts` |
| `POST` | `/auth/passkeys/registration/verify` | Challenge, exact origin/RP ID, and user verification | Verify attestation and persist only the public credential, counter, transports, and opaque user handle | `$REPO_ROOT/nodejs/src/routes/passkeyAuth.ts` |
| `POST` | `/auth/passkeys/authentication/options` | Exact allowed browser origin | Create a one-use discoverable-credential assertion challenge | `$REPO_ROOT/nodejs/src/routes/passkeyAuth.ts` |
| `POST` | `/auth/passkeys/authentication/verify` | Challenge, exact origin/RP ID, user verification, and signature counter | Verify assertion, update usage/counter, and issue a revocable internal JWT session | `$REPO_ROOT/nodejs/src/routes/passkeyAuth.ts` |

`internal_auth_passkeys` stores public-key credential metadata only;
`internal_auth_passkey_challenges` has a TTL index and challenges are consumed
atomically. Biometric data and authenticator private keys never reach the API.
When the global `Referrer-Policy` suppresses `Referer`, the read-only status
request may send `X-Passkey-Origin`; ceremony POSTs still require the browser's
`Origin` header, and every supplied origin is matched against the server-side
exact allowlist.

For local HTTP development, WebAuthn ceremonies use `http://localhost`; an IP
address such as `127.0.0.1` is not a valid RP ID and is rejected before options
are generated. Local `/dashboard` and `/api/dashboard` requests received on
`127.0.0.1` or `::1` receive a non-cacheable `307` redirect to `localhost`
while preserving the path and query. This keeps the passkey session on one
origin without changing API or OAuth callback endpoints.

Base deployments keep first-credential bootstrap disabled. The local-sentinel
overlay enables it only for private/loopback access. Relevant configuration:
`INTERNAL_AUTH_PASSKEY_ENABLED`, `INTERNAL_AUTH_PASSKEY_BOOTSTRAP_ENABLED`,
`INTERNAL_AUTH_PASSKEY_RP_NAME`,
`INTERNAL_AUTH_PASSKEY_ALLOWED_ORIGINS_CSV`, and
`INTERNAL_AUTH_PASSKEY_CHALLENGE_TTL_SECONDS`.

### 3.3 Sources, Taxonomy, and X Preview

| Method | Path | Purpose | Route module |
| --- | --- | --- | --- |
| `GET` | `/sources` | List sources | `$REPO_ROOT/nodejs/src/routes/sources.ts` |
| `GET` | `/sources/page` | Paginated/sorted source list | `$REPO_ROOT/nodejs/src/routes/sources.ts` |
| `GET` | `/sources/health` | Source ingestion and signal counters | `$REPO_ROOT/nodejs/src/routes/sources.ts` |
| `GET` | `/taxonomy/packs` | 2026 trend/taxonomy pack list | `$REPO_ROOT/nodejs/src/routes/sources.ts` |
| `POST` | `/sources/test-scrape` | Connector smoke + signal preview | `$REPO_ROOT/nodejs/src/routes/sources.ts` |
| `POST` | `/sources` | Create source | `$REPO_ROOT/nodejs/src/routes/sources.ts` |
| `PUT` | `/sources/:sourceId` | Update source | `$REPO_ROOT/nodejs/src/routes/sources.ts` |
| `GET` | `/x/preview` | X handles preview + dedup result | `$REPO_ROOT/nodejs/src/routes/sources.ts` |
| `POST` | `/x/api-request` | Build a validated unsigned X API v2 request for explicit operator use | `$REPO_ROOT/nodejs/src/routes/sources.ts` |
| `POST` | `/sources/:sourceId/toggle` | Enable/disable source | `$REPO_ROOT/nodejs/src/routes/sources.ts` |
| `DELETE` | `/sources/:sourceId` | Delete source | `$REPO_ROOT/nodejs/src/routes/sources.ts` |

### 3.3A Managed X OAuth2 Connection

| Method | Path | Protection | Purpose | Route module |
| --- | --- | --- | --- | --- |
| `POST` | `/oauth/x/connect` | Internal admin and DPoP when enabled | Create one encrypted, TTL-bound PKCE attempt and return the X authorization URL | `$REPO_ROOT/nodejs/src/routes/xOAuth.ts` |
| `GET` | `/oauth/x/callback` | Public state/PKCE callback | Exchange code, call `/2/users/me`, enforce `@steerf0cus`, and persist encrypted token bundle | `$REPO_ROOT/nodejs/src/routes/xOAuth.ts` |
| `GET` | `/oauth/x/status` | Internal admin and DPoP when enabled | Return sanitized account/scope/expiry metadata; never tokens | `$REPO_ROOT/nodejs/src/routes/xOAuth.ts` |
| `POST` | `/oauth/x/refresh` | Internal admin and DPoP when enabled | Force an access-token refresh using the encrypted server-managed refresh token, revalidate `/2/users/me`, and return sanitized metadata | `$REPO_ROOT/nodejs/src/routes/xOAuth.ts` |
| `DELETE` | `/oauth/x/connection` | Internal admin and DPoP when enabled | Atomically delete token bundle and deactivate connection metadata | `$REPO_ROOT/nodejs/src/routes/xOAuth.ts` |

The token bundle is an AES-256-GCM envelope in the existing `runtime_secrets`
collection. Non-secret connection metadata is stored in
`x_oauth_connections`; encrypted PKCE attempts are stored in
`x_oauth_attempts` with a TTL index. The official XDK is confined to
`$REPO_ROOT/nodejs/src/infrastructure/x/xdkOAuthProvider.ts`.

`TWITTER_OAUTH2_CLIENT_ID` accepts only a bounded visible-ASCII value copied
exactly from X Developer Console. The vault write boundary returns
`invalid_x_client_id` for Unicode homoglyphs or control characters, and the
OAuth service repeats the check before persisting PKCE state or calling X.
Lifecycle audit events never include authorization URLs, callback codes,
state/verifier values, client credentials, or token material.
If X omits an unchanged refresh token or scope list during rotation, the
application preserves the previously validated values before atomically saving
the new access token. The refresh endpoint never accepts or returns token
material.

### 3.4 Articles, Variants, and Clusters

| Method | Path | Purpose | Route module |
| --- | --- | --- | --- |
| `GET` | `/articles/page` | Paginated article list with trend filters | `$REPO_ROOT/nodejs/src/routes/api.ts` |
| `GET` | `/articles/:articleId` | Detailed article payload | `$REPO_ROOT/nodejs/src/routes/api.ts` |
| `POST` | `/articles/:articleId/enrich` | Re-run enrichment for an article | `$REPO_ROOT/nodejs/src/routes/api.ts` |
| `POST` | `/articles/enrich/backfill` | Bulk enrichment backfill window | `$REPO_ROOT/nodejs/src/routes/api.ts` |
| `PATCH` | `/articles/:articleId/status` | Status transition (`new/duplicate/ignored/selected`) with invariants | `$REPO_ROOT/nodejs/src/routes/api.ts` |
| `GET` | `/article-variants/page` | Paginated localized variant list | `$REPO_ROOT/nodejs/src/routes/api.ts` |
| `GET` | `/article-variants/:variantId` | Variant detail + parent article/source | `$REPO_ROOT/nodejs/src/routes/api.ts` |
| `GET` | `/clusters/:clusterId` | Cluster membership and primary article | `$REPO_ROOT/nodejs/src/routes/api.ts` |

### 3.5 Pipeline Runs

| Method | Path | Purpose | Route module |
| --- | --- | --- | --- |
| `POST` | `/pipeline/run` | Synchronous pipeline run | `$REPO_ROOT/nodejs/src/routes/pipeline.ts` |
| `GET` | `/pipeline/preflight` | Required/warning cross-checks for MongoDB, sources, active runs, scheduler, outbox, and active LLM | `$REPO_ROOT/nodejs/src/routes/pipeline.ts` |
| `POST` | `/pipeline/run/async` | Preflight-gated async trigger; returns `202` only after the authoritative run record exists | `$REPO_ROOT/nodejs/src/routes/pipeline.ts` |
| `GET` | `/pipeline/runs/page` | Paginated pipeline run history | `$REPO_ROOT/nodejs/src/routes/pipeline.ts` |
| `GET` | `/pipeline/runs/:runId` | Pipeline run detail | `$REPO_ROOT/nodejs/src/routes/pipeline.ts` |
| `GET` | `/pipeline/runs/:runId/trace` | Redacted stage, source, advisory, correlation, and safe AI execution evidence | `$REPO_ROOT/nodejs/src/routes/pipeline.ts` |
| `GET` | `/pipeline/runs/:runId/output` | Pipeline output payload | `$REPO_ROOT/nodejs/src/routes/pipeline.ts` |
| `POST` | `/pipeline/runs/:runId/recover` | Recover from previous failed run | `$REPO_ROOT/nodejs/src/routes/pipeline.ts` |
| `GET` | `/pipeline/runs/:runId/logs/page` | Paginated run log stream | `$REPO_ROOT/nodejs/src/routes/pipeline.ts` |

### 3.5A Scraper Improvement Proposals

Proposal mutations are DPoP-protected when OAuth security is enabled and are
disabled unless `SCRAPER_IMPROVEMENT_PROPOSALS_ENABLED=true`. The authenticated
OAuth subject is the audit actor; body-supplied actor identities are ignored.
Approval means sandbox eligibility only and never applies code. New proposals
include a server-computed `governance` snapshot with policy version,
principles, skillsets, clause checks, HITL requirement, sandbox requirement,
and `toolAuthority=none`. Policy failures return `422` with
`scraper_improvement_policy_rejected` and do not persist a proposal. List
responses append a deterministic `workflow` projection to each item plus a
`workflowSummary`. The capability flags always report
`sandboxExecutorAvailable=false`, `implementationQueueAvailable=true`, the
runtime-configured `implementationDispatcherAvailable`, and
`deploymentExecutorAvailable=false`.
Each workflow also reports `qwenReviewMode=proposal_only` and
`qwenReviewRequiredAfterHumanDecision=false`; the summary reports
`qwenReauditAfterDecision=false`. Approve/reject therefore does not invoke Qwen
again, while deterministic policy-version, scope, integrity, transition, and
actor checks remain mandatory.
Approval of a mutating proposal atomically sets `implementation.status=queued`
and inserts `scraper.improvement.implementation.requested.v1` into the MongoDB
outbox. The response includes the opaque `implementation.requestId`; Kafka is
not part of the HTTP transaction. Rejection and `no_change` approval emit no
implementation command.
`workflow.sourceContinuity` reports whether blocked-source recovery is required,
that source intent must be preserved, and that access circumvention is denied.
The proposal policy does not reject a fixed operator-approved VPN/static proxy
mention by keyword: it retains it as a non-executable high-risk review requiring
written authorization and separate network-security approval. Rotation,
residential proxies, CAPTCHA/identity bypass, and explicit access evasion remain
policy failures.
`workflowSummary.continuityRequired` counts proposals needing an approved
alternative channel. Stale governance policy versions are blocked.

| Method | Path | Purpose | Route module |
| --- | --- | --- | --- |
| `GET` | `/scraper-improvements/proposals/page` | Read proposal, horizontal workflow projection, test specification, governance audit, capability summary, and decision state (`Cache-Control: no-store`) | `$REPO_ROOT/nodejs/src/routes/scraperImprovements.ts` |
| `POST` | `/scraper-improvements/proposals/from-run` | Ask Qwen for a tool-free proposal from persisted run advisory evidence | `$REPO_ROOT/nodejs/src/routes/scraperImprovements.ts` |
| `PATCH` | `/scraper-improvements/proposals/:proposalId/decision` | Record a reasoned human decision; approval atomically queues one bounded implementation command without a second Qwen audit | `$REPO_ROOT/nodejs/src/routes/scraperImprovements.ts` |

### 3.6 Observability and System Metrics

| Method | Path | Purpose | Route module |
| --- | --- | --- | --- |
| `GET` | `/system/logs/page` | Paginated logs | `$REPO_ROOT/nodejs/src/routes/system.ts` |
| `GET` | `/system/logs/recent` | Recent logs | `$REPO_ROOT/nodejs/src/routes/system.ts` |
| `GET` | `/system/metrics` | Metrics aggregation (articles/runs/recovery) | `$REPO_ROOT/nodejs/src/routes/system.ts` |
| `GET` | `/system/recovery` | Recovery counters by step | `$REPO_ROOT/nodejs/src/routes/system.ts` |

### 3.7 Daily Posts and Stats

| Method | Path | Purpose | Route module |
| --- | --- | --- | --- |
| `GET` | `/posts/latest` | Latest generated post | `$REPO_ROOT/nodejs/src/routes/posts.ts` |
| `GET` | `/posts/:postDate` | Post by date | `$REPO_ROOT/nodejs/src/routes/posts.ts` |
| `GET` | `/stats` | Top-level counters | `$REPO_ROOT/nodejs/src/routes/posts.ts` |

### 3.8 Newsletter Document Lifecycle

| Method | Path | Purpose | Route module |
| --- | --- | --- | --- |
| `GET` | `/newsletter/documents/latest` | Latest newsletter document | `$REPO_ROOT/nodejs/src/routes/newsletter.ts` |
| `GET` | `/newsletter/documents/page` | Paginated newsletter docs | `$REPO_ROOT/nodejs/src/routes/newsletter.ts` |
| `GET` | `/newsletter/documents/:documentId` | Document detail | `$REPO_ROOT/nodejs/src/routes/newsletter.ts` |
| `GET` | `/newsletter/news/:articleId/x-publishing-context` | Latest Turkish newsletter approval and X publishing context for one source article | `$REPO_ROOT/nodejs/src/routes/newsletter.ts` |
| `GET` | `/newsletter/documents/:documentId/versions` | Document version history | `$REPO_ROOT/nodejs/src/routes/newsletter.ts` |
| `POST` | `/newsletter/documents/:documentId/save-draft` | Save manual draft edits | `$REPO_ROOT/nodejs/src/routes/newsletter.ts` |
| `POST` | `/newsletter/documents/:documentId/refine` | LLM refine for target language | `$REPO_ROOT/nodejs/src/routes/newsletter.ts` |
| `POST` | `/newsletter/documents/:documentId/approve-convert-tr` | Turkish conversion approval flow | `$REPO_ROOT/nodejs/src/routes/newsletter.ts` |
| `POST` | `/newsletter/documents/:documentId/authorize` | Authorize variant for posting | `$REPO_ROOT/nodejs/src/routes/newsletter.ts` |
| `POST` | `/newsletter/documents/:documentId/post-to-x` | Disabled bulk publishing compatibility route; returns `409 hitl_draft_required` | `$REPO_ROOT/nodejs/src/routes/newsletter.ts` |
| `POST` | `/newsletter/documents/:documentId/news/:articleId/approval` | Approve/revoke one collection news item | `$REPO_ROOT/nodejs/src/routes/newsletter.ts` |
| `POST` | `/newsletter/documents/:documentId/news/:articleId/post-to-x` | Disabled direct-publish compatibility route; returns `409 hitl_draft_required` | `$REPO_ROOT/nodejs/src/routes/newsletter.ts` |
| `POST` | `/newsletter/documents/:documentId/news/:articleId/prepare-x-post` | Passkey/operator-session protected preflight, guarded Turkish rewrite, and immutable `pending_approval` reservation; never calls X | `$REPO_ROOT/nodejs/src/routes/newsletter.ts` |
| `POST` | `/newsletter/documents/:documentId/news/:articleId/approve-and-post-to-x` | Passkey/operator-session protected command bound to `postedNewsId` and `contentHash`; records approval and publishes the exact stored draft without another model call | `$REPO_ROOT/nodejs/src/routes/newsletter.ts` |
| `GET` | `/posted-news/page` | Filtered durable per-news X publication ledger | `$REPO_ROOT/nodejs/src/routes/newsletter.ts` |
| `POST` | `/newsletter/documents/:documentId/manual-posted` | Mark manually posted | `$REPO_ROOT/nodejs/src/routes/newsletter.ts` |
| `POST` | `/newsletter/documents/:documentId/delete` | Mark deleted | `$REPO_ROOT/nodejs/src/routes/newsletter.ts` |
| `POST` | `/newsletter/documents/:documentId/rollback` | Rollback to previous version | `$REPO_ROOT/nodejs/src/routes/newsletter.ts` |

Both HITL commands accept only `language=tr` and require an authenticated
operator session. Preparation performs account/scope/token preflight, creates
the final text, and persists one language-independent `pending_approval`
reservation without approving or publishing. The publish confirmation is bound
to document, collection, article, language, `postedNewsId`, `contentHash`, and
the managed `@steerf0cus` account. Publishing repeats preflight, records the
actor, and sends the exact stored text without another model call. `posting` and
`uncertain` states block automatic retries. Sanitized preflight responses and
`approvalHistory` never contain access or refresh tokens.

### 3.9 Local LLM Gateway

| Method | Path | Purpose | Route module |
| --- | --- | --- | --- |
| `POST` | `/local-llm/prompt` | One-shot local LLM prompt run | `$REPO_ROOT/nodejs/src/routes/localLlm.ts` |
| `GET` | `/local-llm/runs/page` | Prompt run history | `$REPO_ROOT/nodejs/src/routes/localLlm.ts` |
| `GET` | `/local-llm/runs/:runId` | Prompt run detail | `$REPO_ROOT/nodejs/src/routes/localLlm.ts` |
| `POST` | `/local-llm/sessions` | Create local LLM chat session | `$REPO_ROOT/nodejs/src/routes/localLlm.ts` |
| `GET` | `/local-llm/sessions/page` | Session list | `$REPO_ROOT/nodejs/src/routes/localLlm.ts` |
| `GET` | `/local-llm/sessions/:sessionId` | Session detail | `$REPO_ROOT/nodejs/src/routes/localLlm.ts` |
| `POST` | `/local-llm/sessions/:sessionId/messages` | Session chat message round-trip | `$REPO_ROOT/nodejs/src/routes/localLlm.ts` |

### 3.10 Dedup Engine API

All routes are mounted under `/dedup-engine`.

| Method | Path | Purpose | Route module |
| --- | --- | --- | --- |
| `GET` | `/dedup-engine/health` | Dedup engine liveness + latest run | `$REPO_ROOT/nodejs/src/routes/dedupEngine.ts` |
| `GET` | `/dedup-engine/schema` | Dedup MongoDB collection contract | `$REPO_ROOT/nodejs/src/routes/dedupEngine.ts` |
| `GET` | `/dedup-engine/runs/latest` | Latest dedup run | `$REPO_ROOT/nodejs/src/routes/dedupEngine.ts` |
| `POST` | `/dedup-engine/runs` | Trigger dedup run | `$REPO_ROOT/nodejs/src/routes/dedupEngine.ts` |

### 3.11 CPO Pricing Engine API

All routes are mounted under `/cpo-pricing-engine`.

| Method | Path | Purpose | Route module |
| --- | --- | --- | --- |
| `GET` | `/cpo-pricing-engine/health` | Engine liveness + stats | `$REPO_ROOT/nodejs/src/routes/cpoPricingEngine.ts` |
| `GET` | `/cpo-pricing-engine/schema` | Engine MongoDB collection contract | `$REPO_ROOT/nodejs/src/routes/cpoPricingEngine.ts` |
| `GET` | `/cpo-pricing-engine/scaling` | Worker-partition and lease configuration (not MongoDB sharding) | `$REPO_ROOT/nodejs/src/routes/cpoPricingEngine.ts` |
| `GET` | `/cpo-pricing-engine/cpos` | CPO list | `$REPO_ROOT/nodejs/src/routes/cpoPricingEngine.ts` |
| `GET` | `/cpo-pricing-engine/source-configs` | Source config list | `$REPO_ROOT/nodejs/src/routes/cpoPricingEngine.ts` |
| `PUT` | `/cpo-pricing-engine/source-configs/:cpoKey` | Upsert CPO source config | `$REPO_ROOT/nodejs/src/routes/cpoPricingEngine.ts` |
| `POST` | `/cpo-pricing-engine/source-configs/:cpoKey/toggle` | Enable/disable source config | `$REPO_ROOT/nodejs/src/routes/cpoPricingEngine.ts` |
| `GET` | `/cpo-pricing-engine/pipeline/sources/plan` | Compute source-driven pipeline plan | `$REPO_ROOT/nodejs/src/routes/cpoPricingEngine.ts` |
| `GET` | `/cpo-pricing-engine/cpos/:cpoKey/latest` | Latest persisted CPO review | `$REPO_ROOT/nodejs/src/routes/cpoPricingEngine.ts` |
| `GET` | `/cpo-pricing-engine/cpos/:cpoKey/history` | CPO history | `$REPO_ROOT/nodejs/src/routes/cpoPricingEngine.ts` |
| `GET` | `/cpo-pricing-engine/cpos/:cpoKey/comparison/latest` | Latest comparison for CPO | `$REPO_ROOT/nodejs/src/routes/cpoPricingEngine.ts` |
| `GET` | `/cpo-pricing-engine/notifications` | Notification list | `$REPO_ROOT/nodejs/src/routes/cpoPricingEngine.ts` |
| `POST` | `/cpo-pricing-engine/notifications/:notificationId/ack` | Acknowledge notification | `$REPO_ROOT/nodejs/src/routes/cpoPricingEngine.ts` |
| `POST` | `/cpo-pricing-engine/cpos/:cpoKey/review` | Trigger single CPO review | `$REPO_ROOT/nodejs/src/routes/cpoPricingEngine.ts` |
| `POST` | `/cpo-pricing-engine/review/batch` | Trigger batch CPO review | `$REPO_ROOT/nodejs/src/routes/cpoPricingEngine.ts` |
| `POST` | `/cpo-pricing-engine/pipeline/tenants/run` | Tenant orchestrator run | `$REPO_ROOT/nodejs/src/routes/cpoPricingEngine.ts` |
| `POST` | `/cpo-pricing-engine/pipeline/sources/run` | Source-config pipeline run | `$REPO_ROOT/nodejs/src/routes/cpoPricingEngine.ts` |
| `GET` | `/cpo-pricing-engine/results/latest` | Latest results aggregation | `$REPO_ROOT/nodejs/src/routes/cpoPricingEngine.ts` |

### 3.11A EPDK Station Read API

The normalized read facade is mounted under both `/epdk` and `/api/epdk`, uses
GET only, and calls the allowlisted official Şarj@TR API through a guarded
outbound adapter. With the default application listener, the local bases are
`http://localhost:8000/epdk` and `http://localhost:8000/api/epdk`. This is not a
transparent `/sarjet/api` reverse proxy, and the repository does not bind
`https://localhost:9443`.

These routes pass through the global OAuth 2.0/DPoP middleware when it is enabled;
they have no separate EPDK-specific local authentication when that middleware is
disabled. Upstream requests use no API token or TLS client credential. Coordinates
and encoded filters are not retained in verbose request logs. See
`$REPO_ROOT/docs/EPDK_STATION_API_SECURITY_ANALYSIS.md` and the production
collection in `$REPO_ROOT/postman`.

| Method | Path | Purpose | Route module |
| --- | --- | --- | --- |
| `GET` | `/epdk/stations` | Lightweight map station DTOs with optional distance ordering | `$REPO_ROOT/nodejs/src/routes/epdkStations.ts` |
| `GET` | `/epdk/stations/id/:stationId` | Typed station, socket, availability, and tariff detail | `$REPO_ROOT/nodejs/src/routes/epdkStations.ts` |
| `GET` | `/epdk/stations/search` | Strict full station search filter | `$REPO_ROOT/nodejs/src/routes/epdkStations.ts` |
| `GET` | `/epdk/stationsmobile/search` | Bandwidth-optimized mobile station search | `$REPO_ROOT/nodejs/src/routes/epdkStations.ts` |
| `GET` | `/epdk/stations/getMinMaxPrice` | Cached minimum and maximum tariff bounds | `$REPO_ROOT/nodejs/src/routes/epdkStations.ts` |
| `GET` | `/epdk/brands` | Cached network operator brands | `$REPO_ROOT/nodejs/src/routes/epdkStations.ts` |
| `GET` | `/epdk/cities/list` | Cached city reference data | `$REPO_ROOT/nodejs/src/routes/epdkStations.ts` |
| `GET` | `/epdk/districts/list/id/:cityId` | Cached districts for one validated city ID | `$REPO_ROOT/nodejs/src/routes/epdkStations.ts` |

### 3.12 Catalog Reliability API

Catalog mutation routes require the configured internal authorization boundary.

| Method | Path | Purpose | Route module |
| --- | --- | --- | --- |
| `GET` | `/catalog/health` | Catalog authority/projection dispatcher health | `$REPO_ROOT/nodejs/src/routes/catalog.ts` |
| `POST` | `/catalog/imports` | Idempotent vendor catalog import with transactional outbox | `$REPO_ROOT/nodejs/src/routes/catalog.ts` |
| `GET` | `/catalog/products/:productId` | Product authority read with cache-aside projection | `$REPO_ROOT/nodejs/src/routes/catalog.ts` |
| `POST` | `/catalog/migrations/reclassify` | Bounded, version-checked category reclassification | `$REPO_ROOT/nodejs/src/routes/catalog.ts` |
| `POST` | `/catalog/migrations/:runId/rollback` | Version-safe administrative migration rollback | `$REPO_ROOT/nodejs/src/routes/catalog.ts` |

## 4) Contract Conventions

1. JSON error envelope uses `{"detail":"..."}` for route-level errors.
2. Paginated endpoints commonly return:
   - `items`
   - `total`
   - `limit`
   - `offset`
   - `hasMore`
3. Health endpoints return status metadata and UTC timestamps.
4. Secret APIs return masked previews only; secret plaintext is never returned.

## 5) Local MCP Catalogue

The local STDIO MCP server is a separate adapter, not an HTTP route. It is
started by `$REPO_ROOT/scripts/mcp-business-intelligence.sh` and configured for
trusted Codex workspaces in `$REPO_ROOT/.codex/config.toml`.

| MCP capability | Type | Purpose | Mutation authority |
| --- | --- | --- | --- |
| `search_business_news` | Tool | Bounded search over normalized scraped news | None |
| `get_daily_business_brief` | Tool | Latest/date-specific generated brief and selected evidence | None |
| `get_pipeline_business_report` | Tool | Pipeline and per-source ingestion counters | None |
| `business://daily/latest` | Resource | Latest English daily brief | None |
| `list_tesla_x_approval_queue` | Tool | Bounded Tesla X draft queue | None |
| `prepare_tesla_x_drafts` | Tool | Two-pass client-controlled MCP Sampling for localization, translation, and homologation (900 tokens per pass) | Create idempotent `pending_approval` records only |
| `review_tesla_x_draft` | Tool | Elicited human approve/reject decision | Conditional approval-state update only; no publishing |
| `publish_tesla_x_draft` | Tool | Elicited immutable X publication | Conditional `approved|failed -> posting -> posted|failed|uncertain` transition |
| `preview_pipeline_run` | Tool | Bounded enabled-source and execution-policy preview | None |
| `trigger_ingestion_pipeline` | Tool | Elicited ingestion-only command acceptance | Transactional receipt + audit + outbox; no direct execution or publishing |
| `get_pipeline_run_status` | Tool | Caller-owned minimized command, delivery, run, stage, trace, counter, and source-outcome projection | None |
| `retry_failed_sources` | Tool | Elicited new command derived only from persisted failed-source outcomes | Transactional receipt + audit + outbox; no caller-selected retry sources |

MCP contracts exclude raw HTML/full text, embeddings, prompt/model payloads,
source authentication/configuration, raw errors/logs, audit history, and secret
collections. See `$REPO_ROOT/docs/BUSINESS_INTELLIGENCE_MCP.md`.

Both MCP servers advertise logging and emit request-scoped progress for tool
calls. Notifications use fixed stage text and bounded numeric counters only;
source/generated content, identifiers, errors, credentials, endpoints, and
human confirmation values remain exclusively in their governed result or
elicitation boundaries. Progress is strictly monotonic, bound to the caller's
opaque progress token, and capped at 32 notifications per channel and tool call.

The editorial tools run in the separate `daily_ev_editorial_hitl` STDIO server.
Review decisions and publication confirmations are not accepted as tool
arguments; each requires a separate MCP form elicitation. X credentials remain
inside the encrypted infrastructure adapter and are never returned. See
`$REPO_ROOT/docs/EDITORIAL_HITL_MCP.md`.

The operational tools run in the separate, local-only
`daily_ev_pipeline_ops` STDIO server. Every call validates an inherited
short-lived internal operator token and the server-owned `pipeline:execute`
scope. Mutations require fresh form elicitation and return before pipeline
execution; the application dispatcher starts only outbox-dispatched receipts
under the shared ingestion lease with publishing disabled. See
`$REPO_ROOT/docs/PIPELINE_OPERATIONS_MCP.md`.
