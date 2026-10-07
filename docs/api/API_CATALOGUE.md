# Target API Catalogue

Status: Proposed `/v1` contract catalogue for the pooled multi-tenant target;
expands the operation families of the domain document's section 6 into
signatures, security parameters and boundaries; no route exists until its
owning work package creates the deployable after Gate G0

Last reviewed: 2026-09-07

This catalogue is the API inventory of record for the proposed Go/AWS target.
It is generated from one operation inventory so that the Markdown tables and
the companion [OpenAPI 3.1 skeleton](contracts/openapi-v1.yaml) never
diverge; the skeleton is a root document whose path items live in one file
per API family under `contracts/paths/` (12 files, each named in
section 4). WP-1.3 moves that skeleton to `contracts/openapi/` when the
contract toolchain lands, and `tools/repocheck` then enforces that every
`/v1` route appears in both. Precedence: the
[Pool multi-tenant architecture](../aws-serverless/POOL_MULTI_TENANT_ARCHITECTURE.md) (identity,
scope, admission) and the
[domain and integration architecture](../aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md)
(operation BOM, commands, events) are normative; where this catalogue expands
them, the `Origin` column says so, and section 12 lists the conflicts found
while reconciling the sources. Regenerate both files with
`python3 scripts/api_catalogue/generate.py` after editing the inventory under
`scripts/api_catalogue/`.

Inventory size: 147 operations (43 from the domain operation BOM,
29 from the Media architecture revision 2, 75 proposed expansions
for WP-0.1/WP-1.3 review) in 16 catalogue groups, mapped to
128 current-platform routes and capabilities in section 10.

## 1. Conventions

| Convention | Rule |
| --- | --- |
| Base path | One canonical `/v1`; legacy `/<path>` and `/api/<path>` mounts are edge aliases for a published window per cohort (M8) and are removed in M9 |
| Tenant in the URL | Tenant-member routes carry no tenant segment; the verified token's `tenant_id` is the only tenant authority. Where a tenant value appears in a URL (platform-administration routes) it is an explicit target resolved through Tenant Management, or a consistency assertion that must equal the token (P-07) |
| Identifiers | `TenantId` is `^tnt_[0-7][0-9A-HJKMNP-TV-Z]{25}$` (30 ASCII characters, server-generated); every other ID crossing the boundary is an opaque string; storage keys, ETags, provider IDs and endpoints never appear in a contract |
| Commands | `POST` creates a resource or a command; `PUT` replaces with `expectedVersion`; `PATCH` changes with `expectedVersion`; `DELETE` needs `expectedVersion` as a query parameter. Long or provider-touching work returns `202` with `CommandAccepted {commandId, status, statusUrl}`; the status resource is `commands.get` of the same family |
| Idempotency | `Idempotency-Key` header (UUIDv4 or ULID) on every create; scoped to `(tenantId, subject, operation)`; a replay with the same key and payload returns the original outcome, a replay with a different payload returns `409 idempotency_conflict`; window 24 h |
| Pagination | `cursor` is an opaque, signed, tenant-scoped token; `limit` 1–100; responses carry `items`, `nextCursor` and `freshness {asOf, projectionVersion}`; offset pagination survives only on alias paths during the window |
| Errors | `application/problem+json` with `type`, `title`, `status`, `detail`, `instance`, stable `errorCode` (`validation`, `duplicate`, `conflict`, `dependency`, `throttled`, `forbidden_scope`, `stale_version`, `idempotency_conflict`) and `correlationId`; alias paths additionally keep the legacy `{"detail":"..."}` field |
| Correlation | Clients may send `X-Correlation-Id`; the response always returns it plus `X-Request-Id`; both propagate as `correlationId`/`causationId` through commands and events |
| Body budgets | Control DTOs ≤ 64 KiB; the API Gateway 10 MB and Lambda 6 MB envelopes are never approached; objects move only through the upload and read families |
| JSON | Strict decoding on closed schemas: unknown fields rejected, money and counts as integers, sizes bounded before decoding (P-14) |
| Time and money | RFC 3339 UTC timestamps; money as integer minor units plus ISO 4217 currency |
| Versioning | The major version is in the path; additive changes keep `/v1`; breaking changes open `/v2` with an overlap window and consumer migration plan (development plan section 8.1) |
| Throttle classes (initial hypotheses, recorded before measurement per P-04) | T0 public: WAF rate rule per IP; T1 tenant read and T2 tenant command: per-tenant token buckets sized from the entitlement profile; T3 platform: per-operator; application usage reservations remain the hard admission boundary, API usage plans are shaping only (Pool section 8) |

## 2. Boundaries

| Boundary | URL family | Caller identity | Contexts | Deployables | Profiles |
| --- | --- | --- | --- | --- | --- |
| Public | `/v1/health` | None | Platform | FN-API-01 | SP-PUB |
| Identity bootstrap | `/v1/session/...` | Bootstrap token | Identity bootstrap (Tenant Management projection) | FN-API-10, FN-API-11 | SP-BOOT |
| Tenant member | `/v1/<family>/...` without a tenant path segment | Business token; `tenant_id` is the only tenant authority | Every tenant-scoped context | FN-API-01..09, 13, 14, 15 | SP-TR, SP-TC, SP-TCX, SP-OU, SP-OR |
| Platform administration | `/v1/platform/<family>/...` with an explicit target where the command acts on one tenant | Platform-operator token class | Tenant Management, Acquisition and CPO platform cells, Media operator surface | FN-API-09, FN-API-12A, FN-API-12B, FN-API-15 (platform adapter) | SP-PA, SP-PD |
| Provider callback | `/v1/publishing/connections/x/callback` | State-bound, single use | Publishing | FN-API-04 | SP-CALLBACK |
| Internal | Not routable | IAM SigV4 | Tenant Management admission and routing | FN-API-11, FN-EDGE-01 | SP-INT |

Every deployable serves one bounded context and one URL family (P-13). The
`query-api` (FN-API-01) serves read models for all tenant-member families and
the operator projections for platform families; it has no mutation, secret,
publish or KMS-decrypt permission. Reads that need authoritative state
(`runs.get`, `catalog.imports.get`, upload status) are served by the owning
command API instead and are marked as such in the tables.

## 3. Security parameter profiles

Each operation references one profile. The profile fixes the authorizer,
token class and claims, the admission and grant rule, the edge controls, and
the response policy; the operation row adds the grant name and the
idempotency or version rule.

| Profile | Name | Token class and claims | Admission and grant | Edge and validation | Response and audit | Used by |
| --- | --- | --- | --- | --- | --- | --- |
| SP-PUB | Public bounded read | None | — | WAF web ACL, IP rate rule, request-size limit; API Gateway throttle class T0 | No body; `Cache-Control: public, max-age=30`; response contains no dependency names, identifiers or secrets | `GET /v1/health` only |
| SP-CALLBACK | Provider redirect | None; `state` bound to a stored PKCE attempt, single use, TTL ≤ 10 min (hypothesis) | — | WAF; T0; exact registered redirect URI; issuer check | `303` to the dashboard status page carrying only `attemptId`; `code`/`state` redacted from access and application logs and never persisted | X OAuth callback; stores the KMS-encrypted pending intent plus the exact DATA-21 safety-intent outbox item |
| SP-BOOT | Identity bootstrap | Bootstrap access token: `token_use=access`, `client_id` in the bootstrap allowlist, `identity_recovery_generation` equal to the current environment/issuer generation; no `tenant_id`, membership, grant, placement or `recovery_auth_epoch` claim | None; exact-subject membership discovery and selection only | WAF; T1; Cognito authorizer with `session:bootstrap` route scope | `Cache-Control: no-store`; no tenant business data | `session-api` only; every business route denies this token class |
| SP-TR | Tenant read | Business access token: `token_use=access`, allowlisted `client_id`, immutable `tenant_id`, membership/grant reference, `membership_version`, placement, `recovery_auth_epoch`, `<family>:read` route scope | Tenant grant from the `TenantAccessDecision`; lifecycle, membership version, epochs and entitlement verified per request; decision cached ≤ 5 min (NFR-TEN-004) | WAF; T1; Cognito authorizer plus application admission | `Cache-Control: private, max-age ≤ 60` on projections with `freshness`; `no-store` on anything Confidential or Restricted; opaque signed cursors | All GET routes on tenant-member families |
| SP-TC | Tenant command | As SP-TR with `<family>:write` route scope | Tenant grant; usage reservation (`TenantUsagePort`) before any capability or budgeted work is issued | WAF; T2; request validator with closed JSON Schema; body ≤ 64 KiB control budget; strict decoding, unknown fields rejected | `Idempotency-Key` on every create; `expectedVersion` on every change; audit record; `202 CommandAccepted` with `statusUrl` whenever a provider, worker or receipt is involved | Ordinary tenant commands |
| SP-TCX | Tenant command, step-up | As SP-TC plus recent authentication (`auth_time` ≤ 10 min, hypothesis) and MFA per the identity ADR | As SP-TC plus a required `reason`; the command binds the exact content hash, version or resource identity it acts on | As SP-TC; WAF rate rule per subject | As SP-TC; `no-store`; approval for one action never authorizes another | Approvals, publication, revocation, deletion, retirement, replay, backfill |
| SP-PA | Platform administration | Platform-operator client and token class; platform grant in `ActorContext`; MFA; short TTL | Explicit target `tenantId` in the path resolved through Tenant Management (lifecycle, placement, epochs) into a trusted `TenantScope(target)`; `reason` required; target audited | WAF; T3; separately allowed client; the path value alone is never authority | `no-store`; every action produces an immutable audit record naming actor, target scope and reason | `/v1/platform/...` routes; a tenant administrator can never obtain a platform grant |
| SP-PD | Platform destructive | As SP-PA | As SP-PA plus decision kind, policy versions and approval references; commits the exact DATA-22 intent before `202` | As SP-PA | As SP-PA; no destructive effect before the later SEC-32 receipt | Offboarding decisions and any erasure-initiating command |
| SP-OU | Object upload | As SP-TC with the owning context's write grant | Reservation and byte quota per tenant before any capability; `purpose`, media type, declared size and SHA-256 recorded | As SP-TC; the only client-to-S3 write capability is one exact, short-lived `UploadPart` URL with signed checksum/length headers | Status only; no S3 key, upload ID, list or general put capability is ever returned | `uploads.*` families and Media sessions |
| SP-OR | Object read | As SP-TR with the owning context's read grant | Current admission and lifecycle checked on every request; opaque validated `objectRef` only | As SP-TR; one server-capped `Range` (initial hypothesis 4 MiB) below the tested API Gateway/Lambda binary limits | `X-Content-Type-Options: nosniff`, validated media type, safe `Content-Disposition`, `no-store`; never an S3 URL | `objects.read-range.*` and Media content reads |
| SP-INT | Internal service | IAM SigV4 between deployables; nonce/request bound; not routable from the edge | `SystemPrincipal` allowlisted to one command family and policy version | Resource policy on the target function; no API Gateway exposure | Response bound to nonce, principal, scope, grant, version, epoch, issued and expiry | `tenant-admission-api` (FN-API-11), `tenant-placement-router` (FN-EDGE-01) |

Shared rules behind every profile:

- The REST Cognito authorizer validates signature, issuer, expiry and route
  scope; the application (or an approved Lambda authorizer) additionally
  requires `token_use=access` and an allowlisted access-token `client_id`,
  and validates `aud` only when the selected flow deliberately issues it
  (Pool section 5).
- Route scopes are coarse (`<family>:read`, `<family>:write`,
  `platform:admin`, `session:bootstrap`); grants are fine-grained and come
  only from the `TenantAccessDecision` or the platform-operator grant set.
  The `Grant` column names the grant; the route scope follows from the
  family and method.
- A missing, malformed, suspended, stale-membership, wrong-cell or
  conflicting scope fails closed before any repository or provider call.
- DPoP sender constraint is retained only if ADR-0006 proves the need; if
  retained, replay claims are conditional DynamoDB writes and authorizer
  caching cannot bypass proof validation.
- Business access tokens live ≤ 60 minutes (NFR-SEC-002); authorization
  staleness is bounded to 5 minutes (NFR-TEN-004); mutable decisions are
  never cached globally.
- Tokens, proofs, secrets, presigned URLs, object keys, prompts and article
  bodies never appear in logs, traces, events or error strings.

## 4. Operation catalogue by boundary

Column key: **Signature** lists query and header parameters (`?` = optional),
the request body schema and the responses; path parameters are visible in
the path. **Deployable** is the BOM function; **Milestone** is the work
package that creates it and the gate that accepts it; **Contracts** are the
commands, events and results the operation starts or reads; **Origin** is
`BOM` (domain operation BOM), `MEDIA` (Media architecture revision 2) or
`NEW` (proposed expansion).

### 4.1 Platform

OpenAPI path items: `contracts/paths/platform.yaml`

| Operation | Method and path | Signature | Profile | Grant | Idempotency / version | Deployable | Milestone | Contracts | Origin |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `health.get` | `GET /v1/health` | → `200` `Health` | SP-PUB | `none` | n/a | FN-API-01 `query-api` (WP-1.5 health/query function) | M1 / G1 | — | BOM |

- `health.get`: No secrets, dependency names or internal identifiers in the body.

### 4.2 Platform (every command API)

OpenAPI path items: `contracts/paths/platform.yaml`

| Operation | Method and path | Signature | Profile | Grant | Idempotency / version | Deployable | Milestone | Contracts | Origin |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `commands.get` | `GET /v1/{family}/commands/{commandId}` | → `200` `CommandStatus`; `404` `Problem` | SP-TR | `read grant of the family` | n/a | Accepting API of the family | M2 / G2 | — | NEW |

- `commands.get`: The `statusUrl` in every CommandAccepted body points here; a command is never looked up across tenants.

### 4.3 Identity bootstrap (session-api)

OpenAPI path items: `contracts/paths/session.yaml`

| Operation | Method and path | Signature | Profile | Grant | Idempotency / version | Deployable | Milestone | Contracts | Origin |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `session.memberships.list` | `GET /v1/session/memberships` | → `200` `MembershipList` | SP-BOOT | `bootstrap client class only` | n/a | FN-API-10 `session-api` | M2 / G2 | — | BOM |
| `session.tenant.select` | `POST /v1/session/tenant-selections` | body: `TenantSelection` · → `200` `TenantSelectionResult`; `403` `Problem` | SP-BOOT | `bootstrap client class only` | Natural: (subject, tenantId, nonce) | FN-API-10 `session-api` + FN-API-11 `tenant-admission-api` | M2 / G2 | — | BOM |

- `session.memberships.list`: Denied on every business route; returns no tenant business data.

### 4.4 Tenant Management (tenant-api)

OpenAPI path items: `contracts/paths/tenant-management.yaml`

| Operation | Method and path | Signature | Profile | Grant | Idempotency / version | Deployable | Milestone | Contracts | Origin |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `tenant.get` | `GET /v1/tenant` | → `200` `TenantSummary` | SP-TR | `tenant:read` | n/a | FN-API-01 `query-api` (tenant projection) | M2 / G2 | — | NEW |
| `tenant.memberships.list` | `GET /v1/tenant/memberships` | query: `cursor`?, `limit`? · → `200` `MembershipPage` | SP-TR | `tenant:memberships:admin` | n/a | FN-API-01 `query-api` | M2 / G2 | — | NEW |
| `tenants.memberships.change` | `POST /v1/tenant/memberships` | body: `MembershipChange` · → `200` `Membership`; `202` `CommandAccepted` | SP-TCX | `tenant:memberships:admin` | Idempotency-Key required plus expectedVersion in body | FN-API-09 `tenant-api` | M2 / G2 | CMD-TEN-001, EVT-TEN-001 | BOM |

- `tenants.memberships.change`: API writes the ORCH prefix only; protected state is written by FN-WRK-29 alone.

### 4.5 Tenant Management, platform administration (tenant-api)

OpenAPI path items: `contracts/paths/tenant-management.yaml`

| Operation | Method and path | Signature | Profile | Grant | Idempotency / version | Deployable | Milestone | Contracts | Origin |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `platform.tenants.list` | `GET /v1/platform/tenants` | query: `lifecycle`?, `cursor`?, `limit`? · → `200` `TenantPage` | SP-PA | `platform:tenants:read` | n/a | FN-API-01 `query-api` (operator projection) | M2 / G2 | — | NEW |
| `platform.tenants.get` | `GET /v1/platform/tenants/{tenantId}` | → `200` `TenantSummary` | SP-PA | `platform:tenants:read` | n/a | FN-API-01 `query-api` (operator projection) | M2 / G2 | — | NEW |
| `tenants.provision` | `POST /v1/platform/tenants` | body: `TenantProvision` · → `202` `CommandAccepted` | SP-PA | `platform:tenants:admin` | Idempotency-Key plus request hash; a client-chosen tenant ID is rejected | FN-API-09 `tenant-api` | M2 / G2 | CMD-TEN-010, CMD-TEN-021, EVT-TEN-011 | BOM |
| `tenants.lifecycle.change` | `POST /v1/platform/tenants/{tenantId}/lifecycle` | body: `LifecycleChange` · → `202` `CommandAccepted` | SP-PA | `platform:tenants:admin` | Idempotency-Key plus expectedTenantEpoch and reason | FN-API-09 `tenant-api` | M2 / G2 | CMD-TEN-002, EVT-TEN-002, EVT-TEN-004 | BOM |
| `tenants.entitlements.change` | `PUT /v1/platform/tenants/{tenantId}/entitlements` | body: `EntitlementChange` · → `200` `Entitlement`; `202` `CommandAccepted` | SP-PA | `platform:tenants:admin` | expectedPolicyVersion plus Idempotency-Key | FN-API-09 `tenant-api` | M2 / G2 | CMD-TEN-004, EVT-TEN-006 | BOM |
| `tenants.placement.change` | `POST /v1/platform/tenants/{tenantId}/placements` | body: `PlacementChange` · → `202` `CommandAccepted` | SP-PA | `platform:tenants:place` | Idempotency-Key plus expected epochs and cell | FN-API-09 `tenant-api` | M2 design; drills G8/G9 | CMD-TEN-003, EVT-TEN-005 | BOM |
| `tenants.exports.create` | `POST /v1/platform/tenants/{tenantId}/exports` | body: `ExportRequest` · → `202` `CommandAccepted` | SP-PA | `platform:tenants:export` | Idempotency-Key plus reason | FN-API-09 `tenant-api` | M2 / G2; drills G7 | CMD-TEN-008, EVT-TEN-008 | BOM |
| `tenants.offboarding-decisions.create` | `POST /v1/platform/tenants/{tenantId}/offboarding-decisions` | body: `OffboardingDecision` · → `202` `CommandAccepted` | SP-PD | `platform:tenants:offboard` | Idempotency hash over decision kind, policy versions and approval references | FN-API-09 `tenant-api` | M2 / G2; drills G7/G9 | CMD-TEN-020, EVT-TEN-014 | BOM |

- `tenants.provision`: FN-WRK-27 verifies the Q-31 receipt and may invoke only the FN-WRK-29 bootstrap alias.

### 4.6 Acquisition (source-api, platform-source-api)

OpenAPI path items: `contracts/paths/acquisition.yaml`

| Operation | Method and path | Signature | Profile | Grant | Idempotency / version | Deployable | Milestone | Contracts | Origin |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `sources.list` | `GET /v1/sources` | query: `enabled`?, `cursor`?, `limit`? · → `200` `SourcePage` | SP-TR | `sources:read` | n/a | FN-API-01 `query-api` | M4 / G4 | — | NEW |
| `sources.get` | `GET /v1/sources/{sourceId}` | → `200` `Source` | SP-TR | `sources:read` | n/a | FN-API-01 `query-api` | M4 / G4 | — | NEW |
| `sources.health.get` | `GET /v1/sources/health` | → `200` `SourceHealth` | SP-TR | `sources:read` | n/a | FN-API-01 `query-api` | M4 / G4 | — | NEW |
| `taxonomy.packs.list` | `GET /v1/taxonomy/packs` | → `200` `TaxonomyPackList` | SP-TR | `news:read` | n/a | FN-API-01 `query-api` | M4 / G4 | — | NEW |
| `sources.create` | `POST /v1/sources` | body: `SourceCreate` · → `201` `Source`; `409` `Problem` | SP-TC | `sources:admin` | Idempotency-Key required; scoped to (tenant, subject, operation); 24 h dedupe window | FN-API-02 `source-api` | M4 / G4 | CMD-ACQ-001 | BOM |
| `sources.change` | `PATCH /v1/sources/{sourceId}` | body: `SourcePatch` · → `200` `Source`; `409` `Problem` | SP-TC | `sources:admin` | expectedPolicyVersion | FN-API-02 `source-api` | M4 / G4 | CMD-ACQ-001 | BOM |
| `sources.retire` | `POST /v1/sources/{sourceId}/retirements` | body: `Retirement` · → `200` `Source` | SP-TCX | `sources:admin` | Idempotency-Key required plus expectedVersion in body | FN-API-02 `source-api` | M4 / G4 | CMD-ACQ-001 | NEW |
| `sources.probe` | `POST /v1/sources/{sourceId}/probes` | body: `ProbeRequest` · → `202` `CommandAccepted` | SP-TC | `sources:admin` | Idempotency-Key required; scoped to (tenant, subject, operation); 24 h dedupe window | FN-API-02 `source-api` → Q-02 | M4 / G4 | CMD-ACQ-002 | NEW |
| `sources.proposals.list` | `GET /v1/sources/proposals` | query: `state`?, `cursor`?, `limit`? · → `200` `ProposalPage` | SP-TR | `sources:read` | n/a | FN-API-01 `query-api` | M5 / G5 | — | NEW |
| `sources.proposals.request` | `POST /v1/sources/{sourceId}/proposals` | body: `ProposalRequest` · → `202` `CommandAccepted` | SP-TC | `sources:admin` | Idempotency-Key required; scoped to (tenant, subject, operation); 24 h dedupe window | FN-API-02 `source-api` → Q-05 | M5 / G5 | CMD-AI-001 | NEW |
| `sources.proposals.decide` | `POST /v1/sources/proposals/{proposalId}/decisions` | body: `ProposalDecision` · → `200` `Proposal` | SP-TCX | `sources:admin` | Idempotency-Key required plus expectedVersion in body | FN-API-02 `source-api` | M5 / G5 | CMD-ACQ-001 | NEW |
| `platform.sources.list` | `GET /v1/platform/sources` | query: `cursor`?, `limit`? · → `200` `PlatformSourcePage` | SP-PA | `platform:sources:read` | n/a | FN-API-12A `platform-source-api` | M4 / G4 | — | NEW |
| `platform.sources.change` | `PUT /v1/platform/sources/{sourceId}` | body: `PlatformSourceDefinition` · → `200` `PlatformSource` | SP-PA | `platform:sources:admin` | expectedDefinitionVersion plus reason | FN-API-12A `platform-source-api` | M4 / G4 | CMD-ACQ-003 | BOM |

- `taxonomy.packs.list`: Read of a platform reference; never written by a tenant route.
- `sources.retire`: Replaces the current DELETE; nothing is physically deleted.
- `sources.probe`: Response-size, timeout and host policy identical to a scheduled fetch; no persistence of body text.
- `sources.proposals.list`: Model output is advisory evidence; no implementation authority.
- `platform.sources.change`: Runs only in the Acquisition PlatformAuthorityBinding cell; no tenant-table access.

### 4.7 Content and editorial (content-api)

OpenAPI path items: `contracts/paths/content.yaml`

| Operation | Method and path | Signature | Profile | Grant | Idempotency / version | Deployable | Milestone | Contracts | Origin |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `articles.list` | `GET /v1/articles` | query: `state`?, `trend`?, `from`?, `to`?, `cursor`?, `limit`? · → `200` `ArticlePage` | SP-TR | `news:read` | n/a | FN-API-01 `query-api` | M5 / G5 | — | BOM |
| `articles.get` | `GET /v1/articles/{articleId}` | → `200` `Article` | SP-TR | `news:read` | n/a | FN-API-01 `query-api` | M5 / G5 | — | BOM |
| `articles.review` | `POST /v1/articles/{articleId}/reviews` | body: `ArticleReview` · → `200` `ArticleReviewResult`; `409` `Problem` | SP-TC | `editorial:review` | Unique review command ID plus expectedRevision | FN-API-03 `content-api` | M5 / G5 | EVT-CNT-002 | BOM |
| `articles.enrichments.request` | `POST /v1/articles/{articleId}/enrichments` | body: `EnrichmentRequest` · → `202` `CommandAccepted` | SP-TC | `editorial:review` | Idempotency-Key required; scoped to (tenant, subject, operation); 24 h dedupe window | FN-API-03 `content-api` → Q-03 | M5 / G5 | CMD-CNT-001, EVT-CNT-001 | NEW |
| `articles.enrichments.backfill` | `POST /v1/articles/enrichment-backfills` | body: `BackfillRequest` · → `202` `CommandAccepted` | SP-TCX | `editorial:admin` | Idempotency-Key required; scoped to (tenant, subject, operation); 24 h dedupe window | FN-API-03 `content-api` | M5 / G5 | CMD-CNT-001, CMD-TEN-005 | NEW |
| `article-variants.list` | `GET /v1/article-variants` | query: `locale`?, `cursor`?, `limit`? · → `200` `VariantPage` | SP-TR | `news:read` | n/a | FN-API-01 `query-api` | M5 / G5 | — | NEW |
| `article-variants.get` | `GET /v1/article-variants/{variantId}` | → `200` `Variant` | SP-TR | `news:read` | n/a | FN-API-01 `query-api` | M5 / G5 | — | NEW |
| `dedup-runs.request` | `POST /v1/dedup-runs` | body: `DedupRunRequest` · → `202` `CommandAccepted` | SP-TC | `editorial:admin` | Idempotency-Key required; scoped to (tenant, subject, operation); 24 h dedupe window | FN-API-03 `content-api` → Q-04 | M5 / G5 | CMD-DED-001, EVT-DED-001 | NEW |
| `article-readings.create` | `POST /v1/articles/{articleId}/readings` | body: `ReadingCreate` · → `201` `Reading`; `409` `Problem` | SP-TC | `editorial:review` | Server-minted reading ID | FN-API-16 `content-editorial-api` | M5 / G5 | — | NEW |
| `article-readings.list` | `GET /v1/articles/{articleId}/readings` | → `200` `ReadingList` | SP-TR | `news:read` | n/a | FN-API-16 `content-editorial-api` | M5 / G5 | — | NEW |
| `article-readings.get` | `GET /v1/articles/{articleId}/readings/{readingId}` | → `200` `Reading` | SP-TR | `news:read` | n/a | FN-API-16 `content-editorial-api` | M5 / G5 | — | NEW |
| `article-readings.script` | `POST /v1/articles/{articleId}/readings/{readingId}/script` | body: `ReadingScript` · → `200` `Reading`; `409` `Problem` | SP-TC | `editorial:review` | expectedVersion in body; 409 on stale version | FN-API-16 `content-editorial-api` | M5 / G5 | — | NEW |
| `article-readings.synthesize` | `POST /v1/articles/{articleId}/readings/{readingId}/synthesis` | body: `ReadingVersion` · → `200` `Reading`; `503` `Problem` | SP-TC | `editorial:review` | expectedVersion in body; 409 on stale version | FN-API-16 `content-editorial-api` | M5 / G5 | — | NEW |
| `article-readings.accept` | `POST /v1/articles/{articleId}/readings/{readingId}/acceptance` | body: `ReadingAcceptance` · → `200` `Reading`; `409` `Problem` | SP-TCX | `editorial:review` | expectedVersion in body; 409 on stale version | FN-API-16 `content-editorial-api` | M5 / G5 | — | NEW |
| `article-readings.reject` | `POST /v1/articles/{articleId}/readings/{readingId}/rejection` | body: `ReadingRejection` · → `200` `Reading` | SP-TC | `editorial:review` | expectedVersion in body; 409 on stale version | FN-API-16 `content-editorial-api` | M5 / G5 | — | NEW |
| `article-readings.audio` | `GET /v1/articles/{articleId}/readings/{readingId}/audio` | → `200` `AudioBytes` | SP-TR | `news:read` | n/a | harness only | M5 / G5 | — | NEW |

- `articles.review`: Replaces the current PATCH status route; transition table is an explicit state machine.
- `dedup-runs.request`: Duplicate resolution has no HTTP surface of its own; Content owns the command.
- `article-readings.create`: Harness route shape is /v1/tenants/{tenantId}/articles/... (ADR-0022 decision 3).
- `article-readings.list`: Harness route shape is /v1/tenants/{tenantId}/articles/... (ADR-0022 decision 3).
- `article-readings.get`: Harness route shape is /v1/tenants/{tenantId}/articles/... (ADR-0022 decision 3).
- `article-readings.script`: Harness route shape is /v1/tenants/{tenantId}/articles/... (ADR-0022 decision 3).
- `article-readings.synthesize`: Target shape is 202 CommandAccepted (UX-001); one call, one deadline, no retry, development-only adapter (ADR-0034 decisions 5 and 8).
- `article-readings.accept`: A service principal is refused; no body names its actor.
- `article-readings.reject`: Harness route shape is /v1/tenants/{tenantId}/articles/... (ADR-0022 decision 3).
- `article-readings.audio`: FN-API-16 serves no bytes; the target reads a rendering through FN-API-14 `object-read-api-<context>` (ADR-0017).

### 4.8 Duplicate resolution (read model)

OpenAPI path items: `contracts/paths/content.yaml`

| Operation | Method and path | Signature | Profile | Grant | Idempotency / version | Deployable | Milestone | Contracts | Origin |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `clusters.get` | `GET /v1/clusters/{clusterId}` | → `200` `Cluster` | SP-TR | `news:read` | n/a | FN-API-01 `query-api` | M5 / G5 | — | NEW |
| `dedup-runs.latest` | `GET /v1/dedup-runs/latest` | → `200` `DedupRun` | SP-TR | `news:read` | n/a | FN-API-01 `query-api` | M5 / G5 | — | NEW |

### 4.9 Workflow operations (operations-api)

OpenAPI path items: `contracts/paths/workflow.yaml`

| Operation | Method and path | Signature | Profile | Grant | Idempotency / version | Deployable | Milestone | Contracts | Origin |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `runs.preflight.get` | `GET /v1/runs/preflight` | → `200` `Preflight` | SP-TR | `pipeline:read` | n/a | FN-API-08 `operations-api` | M4 / G4 | — | NEW |
| `runs.start` | `POST /v1/runs` | body: `RunStart` · → `202` `CommandAccepted`; `429` `Problem` | SP-TC | `pipeline:run` | Idempotency-Key required; scoped to (tenant, subject, operation); 24 h dedupe window | FN-API-08 `operations-api` → Q-01 | M4 / G4 | CMD-WFL-001, CMD-TEN-005, EVT-WFL-001 | BOM |
| `runs.list` | `GET /v1/runs` | query: `state`?, `cursor`?, `limit`? · → `200` `RunPage` | SP-TR | `pipeline:read` | n/a | FN-API-01 `query-api` | M4 / G4 | — | NEW |
| `runs.get` | `GET /v1/runs/{runId}` | → `200` `Run` | SP-TR | `pipeline:read` | n/a | FN-API-08 `operations-api` | M2 / G2 (status); M4 first real runs | — | BOM |
| `runs.trace.get` | `GET /v1/runs/{runId}/trace` | → `200` `RunTrace` | SP-TR | `pipeline:read` | n/a | FN-API-01 `query-api` | M4 / G4 | — | NEW |
| `runs.retry-stage` | `POST /v1/runs/{runId}/stage-retries` | body: `StageRetry` · → `202` `CommandAccepted` | SP-TCX | `pipeline:recover` | Idempotency-Key plus stage identity, reason and expectedRunVersion | FN-API-08 `operations-api` | M4 / G4 | CMD-WFL-002 | BOM |
| `events.replay` | `POST /v1/event-replays` | body: `EventReplay` · → `202` `CommandAccepted` | SP-TCX | `events:replay` | Unique replay ID plus original event reference and reason | FN-API-08 `operations-api` → Q-13 `replay-controller` | M2 / G2 | CMD-EVT-001 | BOM |
| `run-schedules.list` | `GET /v1/run-schedules` | → `200` `ScheduleList` | SP-TR | `pipeline:read` | n/a | FN-API-08 `operations-api` | M4 / G4 | — | NEW |
| `run-schedules.change` | `PUT /v1/run-schedules/{scheduleId}` | body: `ScheduleChange` · → `200` `Schedule` | SP-TC | `pipeline:admin` | expectedVersion in body; 409 on stale version | FN-API-08 `operations-api` | M4 / G4 | — | NEW |
| `run-schedules.trigger` | `POST /v1/run-schedules/{scheduleId}/runs` | body: `RunStart` · → `202` `CommandAccepted` | SP-TC | `pipeline:run` | Idempotency-Key required; scoped to (tenant, subject, operation); 24 h dedupe window | FN-API-08 `operations-api` | M4 / G4 | CMD-WFL-001 | NEW |

- `run-schedules.list`: Scope decision (tenant vs platform schedule) is a WP-0.1 disposition item.

### 4.10 Publishing (publishing-api)

OpenAPI path items: `contracts/paths/publishing.yaml`

| Operation | Method and path | Signature | Profile | Grant | Idempotency / version | Deployable | Milestone | Contracts | Origin |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `publications.prepare` | `POST /v1/publications` | body: `PublicationPrepare` · → `202` `CommandAccepted` | SP-TC | `publication:prepare` | Idempotency-Key plus content revision/hash | FN-API-04 `publishing-api` | M6 / G6 | CMD-PUB-001 | BOM |
| `publications.approve` | `POST /v1/publications/{publicationId}/approvals` | body: `PublicationApproval` · → `202` `CommandAccepted`; `409` `Problem` | SP-TCX | `publication:approve` | Approval bound to contentHash, expectedVersion, actor and expiry; no model call after approval | FN-API-04 `publishing-api` | M6 / G6 | CMD-PUB-002, EVT-PUB-001, CMD-PUB-003 | BOM |
| `publications.cancel` | `POST /v1/publications/{publicationId}/cancellations` | body: `Cancellation` · → `200` `Publication`; `409` `Problem` | SP-TCX | `publication:approve` | Idempotency-Key required plus expectedVersion in body | FN-API-04 `publishing-api` | M6 / G6 | — | NEW |
| `publications.list` | `GET /v1/publications` | query: `targetType`?, `targetId`?, `state`?, `cursor`?, `limit`? · → `200` `PublicationPage` | SP-TR | `publication:read` | n/a | FN-API-01 `query-api` | M6 / G6 | — | NEW |
| `publications.get` | `GET /v1/publications/{publicationId}` | → `200` `Publication` | SP-TR | `publication:read` | n/a | FN-API-01 `query-api` | M6 / G6 | — | BOM |
| `publications.deliveries.get` | `GET /v1/publications/{publicationId}/deliveries/{deliveryId}` | → `200` `Delivery` | SP-TR | `publication:read` | n/a | FN-API-01 `query-api` | M6 / G6 | — | NEW |
| `publications.deliveries.reconcile` | `POST /v1/publications/{publicationId}/deliveries/{deliveryId}/reconciliations` | body: `Reconciliation` · → `202` `CommandAccepted` | SP-TCX | `publication:reconcile` | Idempotency-Key required; scoped to (tenant, subject, operation); 24 h dedupe window | FN-API-04 `publishing-api` | M6 / G6 | EVT-PUB-002 | NEW |
| `publishing.connections.x.connect` | `POST /v1/publishing/connections/x/authorization-requests` | body: `ConnectRequest` · → `202` `AuthorizationRequest` | SP-TCX | `publication:connection:admin` | Idempotency-Key required; scoped to (tenant, subject, operation); 24 h dedupe window | FN-API-04 `publishing-api` | M6 / G6 | — | NEW |
| `publishing.connections.x.callback` | `GET /v1/publishing/connections/x/callback` | query: `code`, `state` · → `303` —; `400` `Problem` | SP-CALLBACK | `none (state-bound)` | Single-use state | FN-API-04 `publishing-api` | M6 / G6 | CMD-TEN-021 | NEW |
| `publishing.connections.x.get` | `GET /v1/publishing/connections/x` | → `200` `XConnectionStatus` | SP-TR | `publication:read` | n/a | FN-API-01 `query-api` | M6 / G6 | — | NEW |
| `publishing.connections.x.refresh` | `POST /v1/publishing/connections/x/refreshes` | → `202` `CommandAccepted` | SP-TCX | `publication:connection:admin` | Idempotency-Key required; scoped to (tenant, subject, operation); 24 h dedupe window | FN-API-04 `publishing-api` | M6 / G6 | CMD-TEN-021 | NEW |
| `publishing.connections.x.revoke` | `DELETE /v1/publishing/connections/x` | → `202` `CommandAccepted` | SP-TCX | `publication:connection:admin` | Idempotent by connection version | FN-API-04 `publishing-api` | M6 / G6 | — | NEW |
| `daily-publications.latest` | `GET /v1/daily-publications/latest` | → `200` `DailyPublication` | SP-TR | `publication:read` | n/a | FN-API-01 `query-api` | M6 / G6 | — | NEW |
| `daily-publications.get` | `GET /v1/daily-publications/{date}` | → `200` `DailyPublication` | SP-TR | `publication:read` | n/a | FN-API-01 `query-api` | M6 / G6 | — | NEW |

- `publishing.connections.x.connect`: Static client credentials stay in Secrets Manager; dynamic tokens become KMS-encrypted Publishing aggregate state.
- `publishing.connections.x.callback`: Stores the KMS-encrypted pending intent plus the exact DATA-21 safety-intent outbox item; FN-WRK-28 continues after the Q-31 receipt.

### 4.11 Read model

OpenAPI path items: `contracts/paths/platform.yaml`

| Operation | Method and path | Signature | Profile | Grant | Idempotency / version | Deployable | Milestone | Contracts | Origin |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `stats.get` | `GET /v1/stats` | → `200` `Stats` | SP-TR | `news:read` | n/a | FN-API-01 `query-api` | M5 / G5 | — | NEW |

### 4.12 Newsletter (newsletter-api)

OpenAPI path items: `contracts/paths/newsletter.yaml`

| Operation | Method and path | Signature | Profile | Grant | Idempotency / version | Deployable | Milestone | Contracts | Origin |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `newsletters.build` | `POST /v1/newsletters` | body: `NewsletterBuild` · → `202` `CommandAccepted` | SP-TC | `newsletter:edit` | Idempotency-Key required; scoped to (tenant, subject, operation); 24 h dedupe window | FN-API-05 `newsletter-api` → Q-07 | M6 / G6 | CMD-NWS-001, EVT-NWS-001 | NEW |
| `newsletters.list` | `GET /v1/newsletters` | query: `state`?, `cursor`?, `limit`? · → `200` `NewsletterPage` | SP-TR | `newsletter:read` | n/a | FN-API-01 `query-api` | M6 / G6 | — | NEW |
| `newsletters.latest` | `GET /v1/newsletters/latest` | → `200` `Newsletter` | SP-TR | `newsletter:read` | n/a | FN-API-01 `query-api` | M6 / G6 | — | NEW |
| `newsletters.get` | `GET /v1/newsletters/{newsletterId}` | → `200` `Newsletter` | SP-TR | `newsletter:read` | n/a | FN-API-01 `query-api` | M6 / G6 | — | NEW |
| `newsletters.versions.list` | `GET /v1/newsletters/{newsletterId}/versions` | query: `cursor`?, `limit`? · → `200` `VersionPage` | SP-TR | `newsletter:read` | n/a | FN-API-01 `query-api` | M6 / G6 | — | NEW |
| `newsletters.create-version` | `POST /v1/newsletters/{newsletterId}/versions` | body: `NewsletterVersionCreate` · → `201` `NewsletterVersion`; `409` `Problem` | SP-TC | `newsletter:edit` | Idempotency-Key plus baseVersion | FN-API-05 `newsletter-api` | M6 / G6 | EVT-NWS-001 | BOM |
| `newsletters.refine` | `POST /v1/newsletters/{newsletterId}/refinements` | body: `RefinementRequest` · → `202` `CommandAccepted` | SP-TC | `newsletter:edit` | Idempotency-Key required; scoped to (tenant, subject, operation); 24 h dedupe window | FN-API-05 `newsletter-api` → Q-05 | M6 / G6 | CMD-AI-001 | NEW |
| `newsletters.items.approval` | `POST /v1/newsletters/{newsletterId}/items/{articleId}/approvals` | body: `ItemApproval` · → `200` `NewsletterVersion` | SP-TCX | `newsletter:approve` | Idempotency-Key required plus expectedVersion in body | FN-API-05 `newsletter-api` | M6 / G6 | — | NEW |
| `newsletters.approve` | `POST /v1/newsletters/{newsletterId}/approvals` | body: `NewsletterApproval` · → `200` `NewsletterVersion`; `409` `Problem` | SP-TCX | `newsletter:approve` | Exact version and item revisions | FN-API-05 `newsletter-api` | M6 / G6 | — | BOM |
| `newsletters.rollback` | `POST /v1/newsletters/{newsletterId}/rollbacks` | body: `Rollback` · → `201` `NewsletterVersion` | SP-TC | `newsletter:edit` | Idempotency-Key required plus expectedVersion in body | FN-API-05 `newsletter-api` | M6 / G6 | — | NEW |
| `newsletters.manual-posted` | `POST /v1/newsletters/{newsletterId}/manual-postings` | body: `ManualPosting` · → `200` `Newsletter` | SP-TCX | `newsletter:approve` | Idempotency-Key required plus expectedVersion in body | FN-API-05 `newsletter-api` | M6 / G6 | — | NEW |
| `newsletters.delete` | `POST /v1/newsletters/{newsletterId}/deletions` | body: `Deletion` · → `200` `Newsletter` | SP-TCX | `newsletter:edit` | Idempotency-Key required plus expectedVersion in body | FN-API-05 `newsletter-api` | M6 / G6 | — | NEW |

- `newsletters.approve`: Authorization to publish to X remains a separate Publishing approval.

### 4.13 CPO intelligence (query-api, cpo-api, platform-cpo-api)

OpenAPI path items: `contracts/paths/cpo.yaml`

| Operation | Method and path | Signature | Profile | Grant | Idempotency / version | Deployable | Milestone | Contracts | Origin |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `cpo.stations.list` | `GET /v1/cpo/stations` | query: `near`?, `radiusKm`?, `bbox`?, `operator`?, `connector`?, `minPowerKw`?, `profile`?, `cursor`?, `limit`? · → `200` `StationPage` | SP-TR | `cpo:read` | n/a | FN-API-01 `query-api` | M3 / G3 | — | BOM |
| `cpo.stations.get` | `GET /v1/cpo/stations/{stationId}` | → `200` `Station` | SP-TR | `cpo:read` | n/a | FN-API-01 `query-api` | M3 / G3 | — | BOM |
| `cpo.price-bounds.get` | `GET /v1/cpo/stations/price-bounds` | → `200` `PriceBounds` | SP-TR | `cpo:read` | n/a | FN-API-01 `query-api` | M3 / G3 | — | NEW |
| `cpo.operators.list` | `GET /v1/cpo/operators` | query: `cursor`?, `limit`? · → `200` `OperatorPage` | SP-TR | `cpo:read` | n/a | FN-API-01 `query-api` | M3 / G3 | — | NEW |
| `cpo.operators.get` | `GET /v1/cpo/operators/{operatorId}` | → `200` `Operator` | SP-TR | `cpo:read` | n/a | FN-API-01 `query-api` | M7 / G7 | — | NEW |
| `cpo.operators.tariffs.list` | `GET /v1/cpo/operators/{operatorId}/tariffs` | query: `from`?, `cursor`?, `limit`? · → `200` `TariffPage` | SP-TR | `cpo:read` | n/a | FN-API-01 `query-api` | M7 / G7 | — | NEW |
| `cpo.comparisons.latest` | `GET /v1/cpo/operators/{operatorId}/comparisons/latest` | → `200` `Comparison` | SP-TR | `cpo:read` | n/a | FN-API-01 `query-api` | M7 / G7 | — | NEW |
| `cpo.reference.cities.list` | `GET /v1/cpo/reference/cities` | → `200` `ReferenceList` | SP-TR | `cpo:read` | n/a | FN-API-01 `query-api` | M3 / G3 | — | NEW |
| `cpo.reference.districts.list` | `GET /v1/cpo/reference/cities/{cityId}/districts` | → `200` `ReferenceList` | SP-TR | `cpo:read` | n/a | FN-API-01 `query-api` | M3 / G3 | — | NEW |
| `cpo.watches.list` | `GET /v1/cpo/watches` | query: `cursor`?, `limit`? · → `200` `WatchPage` | SP-TR | `cpo:read` | n/a | FN-API-01 `query-api` | M7 / G7 | — | NEW |
| `cpo.watches.change` | `PUT /v1/cpo/watches/{watchId}` | body: `WatchChange` · → `200` `Watch`; `201` `Watch` | SP-TC | `cpo:watches:write` | Idempotency-Key required plus expectedVersion in body | FN-API-06 `cpo-api` | M7 / G7 | CMD-CPO-003, EVT-CPO-003 | BOM |
| `cpo.watches.remove` | `DELETE /v1/cpo/watches/{watchId}` | query: `expectedVersion` · → `204` —; `409` `Problem` | SP-TC | `cpo:watches:write` | expectedVersion | FN-API-06 `cpo-api` | M7 / G7 | CMD-CPO-004, EVT-CPO-004 | BOM |
| `cpo.alerts.list` | `GET /v1/cpo/alerts` | query: `acknowledged`?, `cursor`?, `limit`? · → `200` `AlertPage` | SP-TR | `cpo:read` | n/a | FN-API-01 `query-api` | M7 / G7 | — | NEW |
| `cpo.alerts.acknowledge` | `POST /v1/cpo/alerts/{alertId}/acknowledgements` | → `200` `Alert` | SP-TC | `cpo:watches:write` | Natural: acknowledgement is idempotent | FN-API-06 `cpo-api` | M7 / G7 | — | NEW |
| `cpo.sync` | `POST /v1/platform/cpo/syncs` | body: `CpoSyncRequest` · → `202` `CommandAccepted` | SP-PA | `platform:cpo:admin` | Idempotency-Key required; scoped to (tenant, subject, operation); 24 h dedupe window | FN-API-12B `platform-cpo-api` → Q-08 | M7 / G7 | CMD-CPO-001, EVT-CPO-001, EVT-CPO-005 | BOM |
| `platform.cpo.source-configs.list` | `GET /v1/platform/cpo/source-configs` | query: `cursor`?, `limit`? · → `200` `SourceConfigPage` | SP-PA | `platform:cpo:read` | n/a | FN-API-12B `platform-cpo-api` | M7 / G7 | — | NEW |
| `platform.cpo.source-configs.change` | `PUT /v1/platform/cpo/source-configs/{cpoKey}` | body: `SourceConfig` · → `200` `SourceConfig` | SP-PA | `platform:cpo:admin` | expectedVersion plus reason | FN-API-12B `platform-cpo-api` | M7 / G7 | — | NEW |
| `platform.cpo.reviews.request` | `POST /v1/platform/cpo/reviews` | body: `ReviewRequest` · → `202` `CommandAccepted` | SP-PA | `platform:cpo:admin` | Idempotency-Key required; scoped to (tenant, subject, operation); 24 h dedupe window | FN-API-12B `platform-cpo-api` | M7 / G7 | CMD-CPO-002 | NEW |

- `cpo.sync`: M3 sync runs on the platform schedule only; the API arrives with the platform-CPO cell in M7.

### 4.14 Product catalog (catalog-api)

OpenAPI path items: `contracts/paths/catalog.yaml`

| Operation | Method and path | Signature | Profile | Grant | Idempotency / version | Deployable | Milestone | Contracts | Origin |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `catalog.import` | `POST /v1/catalog/imports` | body: `CatalogImportRequest` · → `202` `CommandAccepted` | SP-TC | `catalog:admin` | Idempotency-Key plus immutable object hash | FN-API-07 `catalog-api` → Q-09 | M7 / G7 | CMD-CAT-001, EVT-CAT-001 | BOM |
| `catalog.imports.get` | `GET /v1/catalog/imports/{importId}` | → `200` `CatalogImport` | SP-TR | `catalog:read` | n/a | FN-API-07 `catalog-api` | M7 / G7 | — | NEW |
| `catalog.products.get` | `GET /v1/catalog/products/{productId}` | → `200` `Product` | SP-TR | `catalog:read` | n/a | FN-API-01 `query-api` | M7 / G7 | — | NEW |
| `catalog.reclassify` | `POST /v1/catalog/reclassifications` | body: `Reclassification` · → `202` `CommandAccepted` | SP-TCX | `catalog:admin` | Idempotency-Key required plus expectedVersion in body | FN-API-07 `catalog-api` | M7 / G7 | — | NEW |
| `catalog.migrations.rollback` | `POST /v1/catalog/migrations/{runId}/rollbacks` | body: `RollbackRequest` · → `202` `CommandAccepted` | SP-TCX | `catalog:admin` | Idempotency-Key required plus expectedVersion in body | FN-API-07 `catalog-api` | M7 / G7 | — | NEW |

- `catalog.import`: The object reference comes from uploads.complete.catalog; a client never names an S3 key.

### 4.15 Object upload and read (object-upload-api-<context>, object-read-api-<context>)

OpenAPI path items: `contracts/paths/objects.yaml`

| Operation | Method and path | Signature | Profile | Grant | Idempotency / version | Deployable | Milestone | Contracts | Origin |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `uploads.create.content` | `POST /v1/content/uploads` | body: `UploadReservationRequest` · → `201` `UploadReservation`; `429` `Problem` | SP-OU | `content:write` | Idempotency-Key plus request hash (purpose, media type, declared size, declared SHA-256) | FN-API-13 `object-upload-api-content` | M5 / G5 | CMD-TEN-005 | BOM |
| `uploads.authorize-part.content` | `POST /v1/content/uploads/{uploadId}/part-authorizations` | body: `PartAuthorizationRequest` · → `200` `PartAuthorization` | SP-OU | `content:write` | Natural: same part number returns the current lease | FN-API-13 `object-upload-api-content` | M5 / G5 | — | BOM |
| `uploads.complete.content` | `POST /v1/content/uploads/{uploadId}/completion` | body: `UploadCompletion` · → `202` `UploadStatus` | SP-OU | `content:write` | Repeated completion returns the existing outcome | FN-API-13 `object-upload-api-content` | M5 / G5 | CMD-OBJ-001, RES-OBJ-001, RES-OBJ-002 | BOM |
| `uploads.get.content` | `GET /v1/content/uploads/{uploadId}` | → `200` `UploadStatus` | SP-OU | `content:write` | n/a | FN-API-13 `object-upload-api-content` | M5 / G5 | — | BOM |
| `uploads.abort.content` | `DELETE /v1/content/uploads/{uploadId}` | → `204` — | SP-OU | `content:write` | Natural | FN-API-13 `object-upload-api-content` | M5 / G5 | — | BOM |
| `objects.read-range.content` | `GET /v1/content/objects/{objectRef}` | header: `Range` · → `206` —; `200` — | SP-OR | `content:read` | n/a | FN-API-14 `object-read-api-content` | M5 / G5 | — | BOM |
| `uploads.create.catalog` | `POST /v1/catalog/uploads` | body: `UploadReservationRequest` · → `201` `UploadReservation`; `429` `Problem` | SP-OU | `catalog:write` | Idempotency-Key plus request hash (purpose, media type, declared size, declared SHA-256) | FN-API-13 `object-upload-api-catalog` | M7 / G7 | CMD-TEN-005 | BOM |
| `uploads.authorize-part.catalog` | `POST /v1/catalog/uploads/{uploadId}/part-authorizations` | body: `PartAuthorizationRequest` · → `200` `PartAuthorization` | SP-OU | `catalog:write` | Natural: same part number returns the current lease | FN-API-13 `object-upload-api-catalog` | M7 / G7 | — | BOM |
| `uploads.complete.catalog` | `POST /v1/catalog/uploads/{uploadId}/completion` | body: `UploadCompletion` · → `202` `UploadStatus` | SP-OU | `catalog:write` | Repeated completion returns the existing outcome | FN-API-13 `object-upload-api-catalog` | M7 / G7 | CMD-OBJ-001, RES-OBJ-001, RES-OBJ-002 | BOM |
| `uploads.get.catalog` | `GET /v1/catalog/uploads/{uploadId}` | → `200` `UploadStatus` | SP-OU | `catalog:write` | n/a | FN-API-13 `object-upload-api-catalog` | M7 / G7 | — | BOM |
| `uploads.abort.catalog` | `DELETE /v1/catalog/uploads/{uploadId}` | → `204` — | SP-OU | `catalog:write` | Natural | FN-API-13 `object-upload-api-catalog` | M7 / G7 | — | BOM |
| `objects.read-range.catalog` | `GET /v1/catalog/objects/{objectRef}` | header: `Range` · → `206` —; `200` — | SP-OR | `catalog:read` | n/a | FN-API-14 `object-read-api-catalog` | M7 / G7 | — | BOM |

### 4.16 Media and Documents (media-api)

OpenAPI path items: `contracts/paths/media.yaml`

| Operation | Method and path | Signature | Profile | Grant | Idempotency / version | Deployable | Milestone | Contracts | Origin |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `media.connections.create` | `POST /v1/media/storage-connections` | body: `StorageConnectionCreate` · → `202` `StorageConnectionAccepted` | SP-TCX | `media:admin:connection` | Idempotency-Key required; scoped to (tenant, subject, operation); 24 h dedupe window | FN-API-15 `media-api` | M7A / G7A | CMD-MED-* | MEDIA |
| `media.connections.list` | `GET /v1/media/storage-connections` | query: `cursor`?, `limit`? · → `200` `StorageConnectionPage` | SP-TR | `media:read` | n/a | FN-API-01 `query-api` | M7A / G7A | — | MEDIA |
| `media.connections.get` | `GET /v1/media/storage-connections/{connectionId}` | → `200` `StorageConnection` | SP-TR | `media:read` | n/a | FN-API-01 `query-api` | M7A / G7A | — | MEDIA |
| `media.connections.validate` | `POST /v1/media/storage-connections/{connectionId}/validations` | → `202` `CommandAccepted` | SP-TC | `media:admin:connection` | Idempotency-Key required; scoped to (tenant, subject, operation); 24 h dedupe window | FN-API-15 `media-api` | M7A / G7A | — | MEDIA |
| `media.connections.rotate` | `POST /v1/media/storage-connections/{connectionId}/rotations` | body: `RotationRequest` · → `202` `CommandAccepted` | SP-TCX | `media:admin:connection` | Idempotency-Key required plus expectedVersion in body | FN-API-15 `media-api` | M7A / G7A | — | MEDIA |
| `media.connections.suspension` | `POST /v1/media/storage-connections/{connectionId}/suspensions` | body: `ConnectionTransition` · → `202` `CommandAccepted` | SP-TCX | `media:admin:connection` | Idempotency-Key required plus expectedVersion in body | FN-API-15 `media-api` | M7A / G7A | — | MEDIA |
| `media.connections.resumption` | `POST /v1/media/storage-connections/{connectionId}/resumptions` | body: `ConnectionTransition` · → `202` `CommandAccepted` | SP-TCX | `media:admin:connection` | Idempotency-Key required plus expectedVersion in body | FN-API-15 `media-api` | M7A / G7A | — | MEDIA |
| `media.connections.revocation` | `POST /v1/media/storage-connections/{connectionId}/revocations` | body: `ConnectionTransition` · → `202` `CommandAccepted` | SP-TCX | `media:admin:connection` | Idempotency-Key required plus expectedVersion in body | FN-API-15 `media-api` | M7A / G7A | — | MEDIA |
| `media.uploads.create` | `POST /v1/media/uploads` | body: `MediaUploadCreate` · → `201` `MediaUploadSession` | SP-OU | `media:upload` | Idempotency-Key plus request hash | FN-API-15 `media-api`; platform-managed reservations delegate to FN-API-13 `object-upload-api-media` behind this route | M7A / G7A | CMD-TEN-005 | MEDIA |
| `media.uploads.capabilities` | `POST /v1/media/uploads/{sessionId}/part-urls` | body: `CapabilityBatchRequest` · → `200` `CapabilityBatch` | SP-OU | `media:upload` | Natural | FN-API-15 `media-api` | M7A / G7A | — | MEDIA |
| `media.uploads.complete` | `POST /v1/media/uploads/{sessionId}/complete` | body: `UploadCompletion` · → `202` `CommandAccepted` | SP-OU | `media:upload` | Repeated completion returns the existing outcome | FN-API-15 `media-api` | M7A / G7A | — | MEDIA |
| `media.uploads.abort` | `POST /v1/media/uploads/{sessionId}/abort` | → `202` `CommandAccepted` | SP-OU | `media:upload` | Natural | FN-API-15 `media-api` | M7A / G7A | — | MEDIA |
| `media.uploads.get` | `GET /v1/media/uploads/{sessionId}` | → `200` `MediaUploadSession` | SP-OU | `media:upload` | n/a | FN-API-15 `media-api` | M7A / G7A | — | MEDIA |
| `media.assets.list` | `GET /v1/media/assets` | query: `state`?, `mimeClass`?, `cursor`?, `limit`? · → `200` `AssetPage` | SP-TR | `media:read` | n/a | FN-API-01 `query-api` | M7A / G7A | — | MEDIA |
| `media.assets.get` | `GET /v1/media/assets/{assetId}` | → `200` `Asset` | SP-TR | `media:read` | n/a | FN-API-01 `query-api` | M7A / G7A | — | MEDIA |
| `media.assets.versions.list` | `GET /v1/media/assets/{assetId}/versions` | query: `cursor`?, `limit`? · → `200` `AssetVersionPage` | SP-TR | `media:read` | n/a | FN-API-01 `query-api` | M7A / G7A | — | MEDIA |
| `media.assets.content.read` | `GET /v1/media/assets/{assetId}/versions/{version}/content` | header: `Range` · → `206` — | SP-OR | `media:read` | n/a | FN-API-14 `object-read-api-media` | M7A / G7A | — | MEDIA |
| `media.assets.import` | `POST /v1/media/assets/{assetId}/imports` | body: `ImportRequest` · → `202` `CommandAccepted` | SP-TC | `media:upload` | Idempotency-Key required; scoped to (tenant, subject, operation); 24 h dedupe window | FN-API-15 `media-api` | M7A / G7A | CMD-OBJ-001 | MEDIA |
| `media.assets.delete` | `DELETE /v1/media/assets/{assetId}` | query: `expectedVersion` · → `202` `CommandAccepted` | SP-TCX | `media:delete` | expectedVersion | FN-API-15 `media-api` | M7A / G7A | — | MEDIA |
| `media.assets.restore` | `POST /v1/media/assets/{assetId}/restorations` | → `200` `Asset` | SP-TCX | `media:delete` | Idempotency-Key required plus expectedVersion in body | FN-API-15 `media-api` | M7A / G7A | — | MEDIA |
| `media.correlations.create` | `POST /v1/media/correlations` | body: `CorrelationCreate` · → `201` `Correlation` | SP-TC | `media:correlate` | Idempotency-Key required; scoped to (tenant, subject, operation); 24 h dedupe window | FN-API-15 `media-api` | M7A / G7A | EVT-MED-* | MEDIA |
| `media.correlations.confirmation` | `POST /v1/media/correlations/{correlationId}/confirmations` | body: `CorrelationDecision` · → `200` `Correlation` | SP-TCX | `media:correlate` | Idempotency-Key required plus expectedVersion in body | FN-API-15 `media-api` | M7A / G7A | — | MEDIA |
| `media.correlations.rejection` | `POST /v1/media/correlations/{correlationId}/rejections` | body: `CorrelationDecision` · → `200` `Correlation` | SP-TCX | `media:correlate` | Idempotency-Key required plus expectedVersion in body | FN-API-15 `media-api` | M7A / G7A | — | MEDIA |
| `media.correlations.list` | `GET /v1/media/correlations` | query: `target`?, `assetId`?, `cursor`?, `limit`? · → `200` `CorrelationPage` | SP-TR | `media:read` | n/a | FN-API-01 `query-api` | M7A / G7A | — | MEDIA |
| `media.reconciliations.create` | `POST /v1/media/reconciliations` | body: `ReconciliationRequest` · → `202` `CommandAccepted` | SP-TC | `media:admin:connection` | Idempotency-Key required; scoped to (tenant, subject, operation); 24 h dedupe window | FN-API-15 `media-api` → Q-34 | M7A / G7A | — | MEDIA |
| `media.reconciliations.get` | `GET /v1/media/reconciliations/{reconciliationId}` | → `200` `ReconciliationReport` | SP-TR | `media:read` | n/a | FN-API-01 `query-api` | M7A / G7A | — | MEDIA |
| `platform.media.tenants.list` | `GET /v1/platform/media/tenants` | query: `cursor`?, `limit`? · → `200` `PlatformMediaTenantPage` | SP-PA | `platform:media:admin` | n/a | FN-API-01 `query-api` (operator projection) | M7A / G7A | — | MEDIA |
| `platform.media.connections.act` | `POST /v1/platform/media/connections/{tenantId}/{connectionId}/{transition}` | body: `ConnectionTransition` · → `202` `CommandAccepted` | SP-PA | `platform:media:admin` | Idempotency-Key required plus expectedVersion in body | FN-API-15 `media-api` (platform-administration adapter) | M7A / G7A | — | MEDIA |
| `platform.media.reconciliations.create` | `POST /v1/platform/media/reconciliations` | body: `PlatformReconciliationRequest` · → `202` `CommandAccepted` | SP-PA | `platform:media:admin` | Idempotency-Key required; scoped to (tenant, subject, operation); 24 h dedupe window | FN-API-15 `media-api` (platform-administration adapter) | M7A / G7A | — | MEDIA |

- `media.connections.create`: Secret values are written once to Secrets Manager under the SEC-36 key and never returned.
- `media.uploads.create`: Same path fronts both storage families; ADR-0017 fixes the split.
- `media.uploads.capabilities`: Harmonize with part-authorizations of the generic family in WP-7A.0.
- `media.assets.content.read`: Platform-managed and imported versions only; reference-only versions per ADR-0017.

## 5. Request and response schemas

Schemas are named in the tables and defined in the OpenAPI skeleton with
their required fields; WP-1.3 generates the Go types, JSON Schema files and
golden fixtures from that source. Every schema that crosses the boundary
carries an explicit major version in its contract name and is a distinct
type from domain, persistence, event and provider models (P-14).

| Shared schema | Fields | Used by |
| --- | --- | --- |
| `CommandAccepted` | `commandId`, `status` (`accepted`, `duplicate`), `statusUrl`, `correlationId` | Every `202` |
| `CommandStatus` | `commandId`, `status`, `errorCode?`, `resultRef?`, `updatedAt` | `commands.get` |
| `Problem` | RFC 9457 fields plus `errorCode`, `correlationId` | Every error |
| `Page<T>` | `items`, `nextCursor?`, `freshness {asOf, projectionVersion}` | Every list |
| `TenantId` | string, `^tnt_[0-7][0-9A-HJKMNP-TV-Z]{25}$` | Platform routes |

## 6. Internal boundaries: commands, events and results

HTTP is the smallest part of the boundary. Each API operation ends in one
context-local transaction that commits aggregate state and outbox intent
together (DATA-001); everything else flows through the contracts below,
which are owned by the domain document (sections 5, 7 and 8) and only
referenced here.

| Boundary | Contracts | Transport | Rule |
| --- | --- | --- | --- |
| Commands | `CMD-ACQ-001..003`, `CMD-CNT-001`, `CMD-DED-001`, `CMD-AI-001`, `CMD-PUB-001..003`, `CMD-NWS-001`, `CMD-CPO-001..004`, `CMD-CAT-001`, `CMD-WFL-001..002`, `CMD-EVT-001`, `CMD-TEN-001..022`, `CMD-OBJ-001..002`, Media `CMD-MED-*` | Named SQS queue per consumer (Q-01..Q-34), FIFO only where ordering is an invariant | One target owner; stable command ID and scope-qualified idempotency; delivery at least once with a durable inbox claim |
| Integration events | `EVT-ACQ-001..002`, `EVT-CNT-001..002`, `EVT-DED-001`, `EVT-PUB-001..002`, `EVT-NWS-001`, `EVT-CPO-001..005`, `EVT-CAT-001`, `EVT-WFL-001..002`, `EVT-TEN-001..019`, Media `EVT-MED-*` | Per-context outbox dispatcher to the custom EventBridge bus; exact source/detail-type sets | Past-tense facts owned by the context whose transaction made them true; consumers revalidate scope before application code |
| Operational results | `RES-TEN-001..002`, `RES-OBJ-001..002` | Dedicated result queues | Authenticated sensor outputs; no aggregate authority |
| Internal service calls | `TenantAccessDecision`, `TenantUsagePort` (FN-API-11); placement routing (FN-EDGE-01) | IAM SigV4 invoke, nonce and request bound | `SystemPrincipal` allowlisted to one command family |
| Model tasks | `news.localize.v1`, `news.translate.v1`, `news.homologate.v1`, `newsletter.refine.v1`, `scraper.proposal.v1`, `media.correlate.v1` | Model gateway port (AI-01) | Advisory only; no approval, publish, secret, deploy or migration authority |
| Companion adapters | Business Intelligence, editorial HITL and pipeline-operations MCP servers | Local STDIO; Streamable HTTP deferred | Invoke versioned `/v1` operations; no separate authority |

## 7. Delivery alignment

Operations become real only when their deployable is created by its work
package after G0 (development plan section 2.1). The table reads the
inventory by milestone; the gate accepts evidence, not merged code (P-03).

| Milestone / gate | Deployables created | Operations activated | Prerequisite decisions |
| --- | --- | --- | --- |
| M1 / G1 | FN-API-01 health slice (WP-1.5) | `health.get` | ADR-0011 runtime lifecycle; module identity (ADR-0021) |
| M2 / G2 | FN-API-08 status path (WP-2.4); FN-API-09, FN-API-10, FN-API-11 (WP-2.5, WP-2.5A); replay controller (WP-2.3) | `session.*`, `tenant.*`, `tenants.*`, `platform.tenants.*`, `runs.get`, `events.replay`, `commands.get` | ADR-0004 envelope, ADR-0006 identity, ADR-0012 Pool isolation, ADR-0013 lifecycle, ADR-0014 safety handoff |
| M3 / G3 | FN-API-01 CPO read path (WP-3.2, WP-3.3) | `cpo.stations.*`, `cpo.price-bounds.get`, `cpo.operators.list`, `cpo.reference.*` | ADR-0009 egress; first-context record (WP-0.6) |
| M4 / G4 | FN-API-02, FN-API-12A (WP-4.1..4.3); FN-API-08 run commands | `sources.*` (except proposals), `taxonomy.packs.list`, `platform.sources.*`, `runs.*`, `run-schedules.*` | Source policy ADR context; WP-0.1 schedule-scope disposition |
| M5 / G5 | FN-API-03 (WP-5.1..5.3); FN-API-13/14 for `content` (WP-2.1 pattern, activated here) | `articles.*`, `article-variants.*`, `clusters.get`, `dedup-runs.*`, `sources.proposals.*`, `stats.get`, `uploads.*.content`, `objects.read-range.content` | ADR-0007 model routing; ADR-0003/0005 data classes |
| M6 / G6 | FN-API-04, FN-API-05 (WP-6.1..6.5) | `publications.*`, `publishing.connections.x.*`, `daily-publications.*`, `newsletters.*` | ADR-0006 identity (OAuth callback continuity); non-production channel for G6 tests |
| M7 / G7 | FN-API-06, FN-API-07, FN-API-12B (WP-7.1..7.3); FN-API-13/14 for `catalog` | `cpo.watches.*`, `cpo.alerts.*`, `cpo.operators.get`, `cpo.operators.tariffs.list`, `cpo.comparisons.latest`, `cpo.sync`, `platform.cpo.*`, `catalog.*`, `uploads.*.catalog`, `objects.read-range.catalog` | ADR-0002 extraction order |
| M7A / G7A (parallel to M6 after G5) | FN-API-15; FN-API-13/14 for `media` behind the Media routes (WP-7A.1..7A.7) | `media.*`, `platform.media.*` | ADR-0016, ADR-0017 accepted before entry; ADR-0018 for production S3-compatible providers |
| M8 / G8 per cohort | Edge alias mappings for the cutover cohort | Legacy routes in section 10 marked `edge-alias` | Cohort cutover record; one active writer |
| M9 / G9 | — | Alias removal; `companion` and `retain` capabilities re-dispositioned | Contract, replay, audit and rollback windows expired |

Sequencing notes that affect the API specifically:

- `commands.get` and the `CommandAccepted` envelope are M2 substrate (WP-2.4
  status API), so every later family inherits the same status resource.
- The M3 read pilot needs a real tenant and a business token, so FN-API-10/11
  and `tenants.provision` (M2) precede any `cpo.stations.*` traffic; this is
  already the roadmap order.
- `cpo-api` (FN-API-06) is created in M7, not M3; the pilot is read-only through
  `query-api`, which is why no watch command appears before G7.
- M6 and M7A share the dashboard build slot (roadmap section 3.2); the Viewer
  and the publication approval screens are scheduled, not assumed.

## 8. Implementation state on `main` (2026-09-07)

What exists today, checked against commit `03e24de` (PR #3 merged):

| Area | State | API relevance |
| --- | --- | --- |
| `internal/sharedkernel` | `TenantId` grammar with exact 128-bit parse and canonical re-encode plus fuzz targets; sealed `DataScope` (`TenantScope`, `PlatformScope`); `PrincipalContext` (`ActorPrincipal`, `SystemPrincipal`); sorted immutable `GrantSet`; `AdmissionDecision` → immutable `TenantContext` with membership version, epochs, entitlement policy version, cell and decision ID; `Clock`; standard library only | The request-local context every operation in section 4 derives before touching a port; grant checks (`TenantContext.HasGrant`) are the application half of every SP-T* profile |
| `test/tenantisolation` | Paired Tenant A / Tenant B / Platform scope fixtures | Basis for the IDOR and confused-deputy fixtures each family must ship (P-08) |
| `tools/archcheck`, `tools/repocheck`, `tools/config/*.json` | Import, layer, dumping-ground, cross-context, one-context-per-deployable and sentinel-literal rules; branch naming, hygiene, dependency inventory | `repocheck` has no route-coverage rule yet; it arrives with the contract toolchain (WP-1.3) and will read this catalogue and the OpenAPI skeleton |
| `Makefile`, `pr-verify.yml`, `artifact-integrity.yml` | `make verify` without cloud credentials; pinned read-only workflows | No `cmd/`, `contracts/`, `infra/` or `migrations/`; no deployable, authorizer, API Gateway resource or OpenAPI exists |
| `docs/gates/G0.md` | Not held; all twelve evidence rows `No`; owner implementation exception granted (ADR-0021) for `internal/`, `tools/`, `test/` and later `cmd/` | Nothing in this catalogue is authorized for provisioning; the exception does not cover API Gateway, Cognito or IaC |
| `docs/adr/` | ADR-0001..0015 not yet recorded; ADR-0016..0021 `Proposed` | ADR-0006 (edge, identity, token binding) decides the authorizer model and DPoP for every profile in section 3 |
| Pull request #2 | Open: Pool use-case PlantUML proposals | Disposition is G0 evidence row 2 |

Schedule position: M0 is in progress. WP-0.0 (package consolidation) landed on
2026-09-07; WP-0.1..0.7 have not started; the M1 shared-kernel slice was
pulled forward under the owner exception and is candidate G1 evidence, not
proof that G0 or G1 passed. Against the project plan's elapsed ranges (M0
2–4 weeks, M1 2–3, M2 3–5, M3 2–3, M4 3–4, M5 4–6, M6 4–6, M7 3–5, M7A 4–6 in
parallel with M6, M8 2–4 per cohort, M9 variable) the first tenant-facing
API (`cpo.stations.*`, G3) sits roughly 7–11 elapsed weeks after G0, and the
first mutating tenant API (`sources.*`, G4) 10–15 weeks after G0. G0 itself has
no date: it opens when the twelve evidence rows and the named owners exist.

## 9. Requirements added by this catalogue

Rows for `REQUIREMENTS_TRACEABILITY.md` (WP-0.3 normalizes owners):

| ID | Requirement | Design evidence | Verification / gate | Status |
| --- | --- | --- | --- | --- |
| API-001 | One `/v1` contract; every route appears in this catalogue and the OpenAPI skeleton with an owner, profile, grant, deployable and milestone | Sections 4, 7 | `repocheck` route coverage, `tracecheck` G1 | Designed |
| API-002 | Tenant-member routes carry no tenant authority in the URL; platform routes resolve an explicit target through Tenant Management | Sections 1–3 | IDOR/confused-deputy fixtures G2 | Designed |
| API-003 | Every create is idempotent by scoped `Idempotency-Key`; every change carries an expected version; replays return the original outcome | Section 1 | Duplicate and conflict fixtures G2 | Designed |
| API-004 | Provider-touching and receipt-gated commands return `202` with a status resource and never execute inline | Sections 1, 4 | Contract tests G2 | Designed |
| API-005 | Step-up profile (SP-TCX) on approvals, publication, revocation, deletion, replay and backfill; reason recorded; one approval never authorizes another | Section 3 | Identity fixtures G2/G6 | Designed |
| API-006 | Object bytes cross the boundary only through the upload and read families; control DTOs ≤ 64 KiB | Section 3; object upload and read tables | Package and envelope tests G2/G5 | Designed |
| API-007 | Errors are `problem+json` with stable `errorCode` and correlation; alias paths preserve the legacy `detail` field for the window | Section 1 | Golden fixtures G1 | Designed |
| API-008 | Every current route and MCP capability has exactly one disposition | Section 10 | WP-0.1 report; G0 evidence row 3 | Designed |

## 10. Current-platform route dispositions (WP-0.1 seed)

Source: the frozen snapshot `docs/current-platform/API_CATALOGUE.md` (reviewed
2026-08-27; both `/<path>` and `/api/<path>` mounts). Dispositions are proposed
and become evidence only when WP-0.1 signs the 100% report. Vocabulary:
`port` (target operation), `edge-alias` (temporary mapping), `retain`
(stays in Node/local), `companion` (local operator or development adapter),
`defer`, `retire`.

| Disposition | Count |
| --- | ---: |
| `port` | 83 |
| `retire` | 32 |
| `companion` | 10 |
| `retain` | 1 |
| `edge-alias` | 1 |
| `defer` | 1 |
| **Total** | **128** |

| Method | Current route or capability | Disposition | Target operation or capability | Note |
| --- | --- | --- | --- | --- |
| `GET` | `/health` | port | `health.get` | Also served on the `/api/health` alias during the window |
| `GET` | `/health/verbose` | retire | CloudWatch Synthetics and dependency alarms | Dependency detail never leaves the platform |
| `POST` | `/authenticate` | retire | Cognito managed login (ADR-0006) | Recovery/CLI token issuance ends with the internal JWT |
| `POST` | `/logout` | retire | Cognito revocation and NFR-TEN-004 staleness window | — |
| `GET` | `/business` | retire | — | Internal-auth smoke check has no target equivalent |
| `GET` | `/auth/policy` | retire | Identity ADR token configuration | — |
| `GET` | `/scheduler/jobs` | port | `run-schedules.list` | Scope (tenant vs platform) decided in WP-0.1 |
| `PUT` | `/scheduler/jobs/:jobId` | port | `run-schedules.change` | — |
| `POST` | `/scheduler/jobs/:jobId/run` | port | `run-schedules.trigger` | — |
| `GET` | `/system/setup-readiness` | retire | Dashboard reads Cognito configuration | — |
| `GET` | `/system/config` | retire | SSM Parameter Store through IaC | No runtime configuration API |
| `PUT` | `/system/config/:key` | retire | IaC change set | — |
| `GET` | `/system/secrets` | retire | Secrets Manager with workload identity (PLAT-005) | Development plan section 7.8 |
| `PUT` | `/system/secrets/:key` | retire | Secrets Manager | — |
| `DELETE` | `/system/secrets/:key` | retire | Secrets Manager | — |
| `GET` | `/auth/passkeys/status` | retire | Cognito WebAuthn (ADR-0006) | Credentials are RP-bound; operators re-enrol |
| `POST` | `/auth/passkeys/registration/options` | retire | Cognito WebAuthn | — |
| `POST` | `/auth/passkeys/registration/verify` | retire | Cognito WebAuthn | — |
| `POST` | `/auth/passkeys/authentication/options` | retire | Cognito WebAuthn | — |
| `POST` | `/auth/passkeys/authentication/verify` | retire | Cognito WebAuthn | — |
| `GET` | `/sources` | port | `sources.list` | — |
| `GET` | `/sources/page` | port | `sources.list` | Cursor pagination replaces offset |
| `GET` | `/sources/health` | port | `sources.health.get` | — |
| `GET` | `/taxonomy/packs` | port | `taxonomy.packs.list` | PlatformScope reference read |
| `POST` | `/sources/test-scrape` | port | `sources.probe` | 202 with status resource |
| `POST` | `/sources` | port | `sources.create` | — |
| `PUT` | `/sources/:sourceId` | port | `sources.change` | PATCH with expectedPolicyVersion |
| `GET` | `/x/preview` | retire | publications.prepare output | Preview is the prepared publication |
| `POST` | `/x/api-request` | companion | Local operator tool | Unsigned request composer stays outside the cloud API |
| `POST` | `/sources/:sourceId/toggle` | port | `sources.change` | enabled flag |
| `DELETE` | `/sources/:sourceId` | port | `sources.retire` | Soft retirement; evidence retained |
| `POST` | `/oauth/x/connect` | port | `publishing.connections.x.connect` | — |
| `GET` | `/oauth/x/callback` | port | `publishing.connections.x.callback` | Receipt-gated continuation (FN-WRK-28) |
| `GET` | `/oauth/x/status` | port | `publishing.connections.x.get` | — |
| `POST` | `/oauth/x/refresh` | port | `publishing.connections.x.refresh` | — |
| `DELETE` | `/oauth/x/connection` | port | `publishing.connections.x.revoke` | — |
| `GET` | `/articles/page` | port | `articles.list` | — |
| `GET` | `/articles/:articleId` | port | `articles.get` | — |
| `POST` | `/articles/:articleId/enrich` | port | `articles.enrichments.request` | — |
| `POST` | `/articles/enrich/backfill` | port | `articles.enrichments.backfill` | Usage-reserved |
| `PATCH` | `/articles/:articleId/status` | port | `articles.review` | Explicit transition command |
| `GET` | `/article-variants/page` | port | `article-variants.list` | — |
| `GET` | `/article-variants/:variantId` | port | `article-variants.get` | — |
| `GET` | `/clusters/:clusterId` | port | `clusters.get` | — |
| `POST` | `/pipeline/run` | retire | `runs.start` | No synchronous pipeline execution in the target |
| `GET` | `/pipeline/preflight` | port | `runs.preflight.get` | — |
| `POST` | `/pipeline/run/async` | port | `runs.start` | — |
| `GET` | `/pipeline/runs/page` | port | `runs.list` | — |
| `GET` | `/pipeline/runs/:runId` | port | `runs.get` | — |
| `GET` | `/pipeline/runs/:runId/trace` | port | `runs.trace.get` | — |
| `GET` | `/pipeline/runs/:runId/output` | port | `runs.get` | Output references are part of the run resource |
| `POST` | `/pipeline/runs/:runId/recover` | port | `runs.retry-stage` | — |
| `GET` | `/pipeline/runs/:runId/logs/page` | retire | CloudWatch Logs Insights; runs.trace.get for redacted evidence | Raw logs never reach a browser |
| `GET` | `/scraper-improvements/proposals/page` | port | `sources.proposals.list` | — |
| `POST` | `/scraper-improvements/proposals/from-run` | port | `sources.proposals.request` | Advisory model task |
| `PATCH` | `/scraper-improvements/proposals/:proposalId/decision` | port | `sources.proposals.decide` | — |
| `GET` | `/system/logs/page` | retire | CloudWatch Logs | — |
| `GET` | `/system/logs/recent` | retire | CloudWatch Logs | — |
| `GET` | `/system/metrics` | retire | CloudWatch dashboards; stats.get keeps business counters | — |
| `GET` | `/system/recovery` | retire | CloudWatch dashboards and reconciliation reports | — |
| `GET` | `/posts/latest` | port | `daily-publications.latest` | — |
| `GET` | `/posts/:postDate` | port | `daily-publications.get` | — |
| `GET` | `/stats` | port | `stats.get` | — |
| `GET` | `/newsletter/documents/latest` | port | `newsletters.latest` | — |
| `GET` | `/newsletter/documents/page` | port | `newsletters.list` | — |
| `GET` | `/newsletter/documents/:documentId` | port | `newsletters.get` | — |
| `GET` | `/newsletter/news/:articleId/x-publishing-context` | port | `publications.list` | targetType=article filter |
| `GET` | `/newsletter/documents/:documentId/versions` | port | `newsletters.versions.list` | — |
| `POST` | `/newsletter/documents/:documentId/save-draft` | port | `newsletters.create-version` | — |
| `POST` | `/newsletter/documents/:documentId/refine` | port | `newsletters.refine` | — |
| `POST` | `/newsletter/documents/:documentId/approve-convert-tr` | port | `newsletters.approve` | locale=tr in the approval body |
| `POST` | `/newsletter/documents/:documentId/authorize` | port | `newsletters.approve` | Variant authorization is an approval attribute |
| `POST` | `/newsletter/documents/:documentId/post-to-x` | retire | — | Already returns 409 hitl_draft_required |
| `POST` | `/newsletter/documents/:documentId/news/:articleId/approval` | port | `newsletters.items.approval` | — |
| `POST` | `/newsletter/documents/:documentId/news/:articleId/post-to-x` | retire | — | Already returns 409 hitl_draft_required |
| `POST` | `/newsletter/documents/:documentId/news/:articleId/prepare-x-post` | port | `publications.prepare` | — |
| `POST` | `/newsletter/documents/:documentId/news/:articleId/approve-and-post-to-x` | port | `publications.approve` | Delivery follows through Q-10 |
| `GET` | `/posted-news/page` | port | `publications.list` | — |
| `POST` | `/newsletter/documents/:documentId/manual-posted` | port | `newsletters.manual-posted` | — |
| `POST` | `/newsletter/documents/:documentId/delete` | port | `newsletters.delete` | — |
| `POST` | `/newsletter/documents/:documentId/rollback` | port | `newsletters.rollback` | — |
| `POST` | `/local-llm/prompt` | companion | Local development adapter | AI-05; absent from deployed configuration |
| `GET` | `/local-llm/runs/page` | companion | Local development adapter | — |
| `GET` | `/local-llm/runs/:runId` | companion | Local development adapter | — |
| `POST` | `/local-llm/sessions` | companion | Local development adapter | — |
| `GET` | `/local-llm/sessions/page` | companion | Local development adapter | — |
| `GET` | `/local-llm/sessions/:sessionId` | companion | Local development adapter | — |
| `POST` | `/local-llm/sessions/:sessionId/messages` | companion | Local development adapter | — |
| `GET` | `/dedup-engine/health` | retire | Platform health and alarms | — |
| `GET` | `/dedup-engine/schema` | retire | — | Persistence contract is not an API |
| `GET` | `/dedup-engine/runs/latest` | port | `dedup-runs.latest` | — |
| `POST` | `/dedup-engine/runs` | port | `dedup-runs.request` | Content owns CMD-DED-001 |
| `GET` | `/cpo-pricing-engine/health` | retire | Platform health and alarms | — |
| `GET` | `/cpo-pricing-engine/schema` | retire | — | — |
| `GET` | `/cpo-pricing-engine/scaling` | retire | — | Lease/partition configuration is IaC |
| `GET` | `/cpo-pricing-engine/cpos` | port | `cpo.operators.list` | — |
| `GET` | `/cpo-pricing-engine/source-configs` | port | `platform.cpo.source-configs.list` | PlatformScope |
| `PUT` | `/cpo-pricing-engine/source-configs/:cpoKey` | port | `platform.cpo.source-configs.change` | — |
| `POST` | `/cpo-pricing-engine/source-configs/:cpoKey/toggle` | port | `platform.cpo.source-configs.change` | enabled flag |
| `GET` | `/cpo-pricing-engine/pipeline/sources/plan` | port | `platform.cpo.source-configs.list` | Plan is derived from configurations; separate route only if WP-0.1 keeps it |
| `GET` | `/cpo-pricing-engine/cpos/:cpoKey/latest` | port | `cpo.operators.get` | — |
| `GET` | `/cpo-pricing-engine/cpos/:cpoKey/history` | port | `cpo.operators.tariffs.list` | — |
| `GET` | `/cpo-pricing-engine/cpos/:cpoKey/comparison/latest` | port | `cpo.comparisons.latest` | Tenant-scoped comparison |
| `GET` | `/cpo-pricing-engine/notifications` | port | `cpo.alerts.list` | — |
| `POST` | `/cpo-pricing-engine/notifications/:notificationId/ack` | port | `cpo.alerts.acknowledge` | — |
| `POST` | `/cpo-pricing-engine/cpos/:cpoKey/review` | port | `platform.cpo.reviews.request` | — |
| `POST` | `/cpo-pricing-engine/review/batch` | port | `platform.cpo.reviews.request` | — |
| `POST` | `/cpo-pricing-engine/pipeline/tenants/run` | retire | platform-fanout-planner-cpo | Legacy CPO execution shard is not a TenantId; fan-out is automatic |
| `POST` | `/cpo-pricing-engine/pipeline/sources/run` | port | `cpo.sync` | — |
| `GET` | `/cpo-pricing-engine/results/latest` | port | `cpo.comparisons.latest` | — |
| `GET` | `/epdk/stations` | port | `cpo.stations.list` | M3 pilot |
| `GET` | `/epdk/stations/id/:stationId` | port | `cpo.stations.get` | M3 pilot |
| `GET` | `/epdk/stations/search` | port | `cpo.stations.list` | Strict filters |
| `GET` | `/epdk/stationsmobile/search` | port | `cpo.stations.list` | profile=mobile |
| `GET` | `/epdk/stations/getMinMaxPrice` | port | `cpo.price-bounds.get` | — |
| `GET` | `/epdk/brands` | port | `cpo.operators.list` | — |
| `GET` | `/epdk/cities/list` | port | `cpo.reference.cities.list` | — |
| `GET` | `/epdk/districts/list/id/:cityId` | port | `cpo.reference.districts.list` | — |
| `GET` | `/catalog/health` | retire | Platform health and alarms | — |
| `POST` | `/catalog/imports` | port | `catalog.import` | Object arrives through uploads.*.catalog |
| `GET` | `/catalog/products/:productId` | port | `catalog.products.get` | — |
| `POST` | `/catalog/migrations/reclassify` | port | `catalog.reclassify` | — |
| `POST` | `/catalog/migrations/:runId/rollback` | port | `catalog.migrations.rollback` | — |
| `*` | `/api/<path> (second mount)` | edge-alias | Canonical /v1 | Published window per cohort (M8); removed in M9 |
| `MCP` | `Business Intelligence STDIO tools` | retain | Node/local read-only adapter | Rebuild against the read API later if needed |
| `MCP` | `Editorial HITL STDIO tools` | companion | Local operator adapter invoking /v1 | — |
| `MCP` | `Pipeline operations STDIO tools` | companion | Local operator adapter invoking /v1 | — |
| `MCP` | `Stateful Streamable HTTP server` | defer | App Runner/Fargate companion decision | Sessions, sampling and progress do not fit stateless Lambda |

## 11. Verification hooks

- `contracts/openapi-v1.yaml` with its `contracts/paths/*.yaml` path-item
  files (this package) lints clean under an OpenAPI 3.1 validator that
  resolves relative `$ref`s; WP-1.3 adds breaking-change comparison against
  the last production contract and golden serializers for every schema.
- `tools/repocheck` gains route-catalogue coverage in WP-1.3: every `/v1`
  route in the code, this catalogue and the OpenAPI file must agree.
- Every operation ships Tenant A / Tenant B / Platform positive and negative
  fixtures at the DTO, port, repository, event and response mappings (P-08).
- Security profile behaviour is proven by forged, stale, wrong-class,
  wrong-cell and replayed-token fixtures (NFR-SEC-001) and by real
  temporary-credential IAM negatives (NFR-SEC-003).

## 12. Reconciliation findings

Conflicts found between the sources while building the inventory; each is a
WP-0.1 or WP-0.3 item unless an ADR is named.

| # | Finding | Sources | Proposed resolution |
| --- | --- | --- | --- |
| F-1 | Media revision 2 keeps `/v1/tenants/{tenantId}/media/...` while the domain operation BOM has no tenant segment on tenant-member routes | Media §11; Domain §6; Pool §5 | Catalogue uses `/v1/media/...`; the path tenant is redundant with the token and invites IDOR-shaped tests; harmonize in WP-7A.0 |
| F-2 | Grant spelling differs: colon form in the operation BOM (`sources:admin`), dot form in Media revision 2 and the shared-kernel comment (`media.read`) | Domain §6; Media §11; `principal.go` | Catalogue uses the colon form everywhere; WP-0.3 fixes one spelling and `GrantSet` fixtures follow |
| F-3 | Media upload session routes (`part-urls`, `complete`, `abort`) differ from the generic object family (`part-authorizations`, `completion`, `DELETE`) and `/v1/media/uploads` fronts both tenant-owned sessions and platform-managed reservations | Media §6, §11; Domain §6 | ADR-0017 decides the read path; WP-7A.0 aligns the tenant-owned session routes to the generic family or documents why they differ |
| F-4 | `runs.get` is served by `operations-api` (authoritative) while other reads are projections on `query-api` | Domain §6 | Kept; the catalogue marks authoritative reads explicitly so `query-api` keeps no Workflow table permission |
| F-5 | `cpo-api` is created in M7 but the CPO read pilot is M3 | BOM §3.1; roadmap M3 | Consistent because the pilot is read-only through `query-api`; the catalogue records it so nobody schedules watch commands before G7 |
| F-6 | Media deltas revision 2 (FN-API-15, Q-33/34, SEC-35..38, DATA-24, AI-10) are not yet applied to the BOM and traceability documents | Source provenance; review log | Apply under WP-0.0 close-out; this catalogue already references the allocated IDs |
| F-7 | The OAuth callback must be a browser redirect, but FN-API-04 describes the callback command as returning `202` plus status | BOM §3.1 | Catalogue: `303` to the dashboard status page carrying only `attemptId`; the `202` semantics live in the status resource |
| F-8 | No target operation existed for scheduler jobs, scraper proposals, preflight, run history, article variants, clusters, dedup runs, daily posts, stats, newsletter build/refine/rollback, CPO alerts, catalog reads, X connection lifecycle | Current catalogue vs Domain §6 | Added as `NEW` rows for WP-0.1 to accept, re-route or retire |
| F-9 | Scope of pipeline schedules (tenant vs platform) is undecided under Pool | Current `/scheduler/jobs`; Pool §4 | Catalogue places them tenant-scoped under `run-schedules.*`; WP-0.1 confirms |
