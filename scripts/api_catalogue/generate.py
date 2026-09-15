#!/usr/bin/env python3
"""Generate docs/api/API_CATALOGUE.md and the OpenAPI skeleton under docs/api/contracts/.

The skeleton is a root document (openapi-v1.yaml: info, servers, security schemes,
components) whose path items live in one file per API family under paths/, each
referenced from the root with a JSON-pointer $ref, so no single generated file
grows with the whole inventory.

Run from the repository root: python3 scripts/api_catalogue/generate.py
The operation inventory (inventory.py) and the route dispositions (migration.py)
are the single source; edit them, regenerate, then refresh the manifest.
"""
from __future__ import annotations

import collections
import os
import re
import sys

import yaml

sys.path.insert(0, str(__import__("pathlib").Path(__file__).resolve().parent))
from inventory import OPS  # noqa: E402
from migration import ROWS  # noqa: E402

OUT_MD = "docs/api/API_CATALOGUE.md"
OUT_YAML = "docs/api/contracts/openapi-v1.yaml"
OUT_PATHS_DIR = "docs/api/contracts/paths"

# Catalogue group -> path-item file under OUT_PATHS_DIR. Groups not listed here
# take the slug of the group name before its first "(" or ",".
PATH_FILE_OVERRIDES = {
    "Platform (every command API)": "platform",
    "Read model": "platform",
    "Identity bootstrap (session-api)": "session",
    "Tenant Management, platform administration (tenant-api)": "tenant-management",
    "Duplicate resolution (read model)": "content",
    "Content and editorial (content-api)": "content",
    "Workflow operations (operations-api)": "workflow",
    "CPO intelligence (query-api, cpo-api, platform-cpo-api)": "cpo",
    "Product catalog (catalog-api)": "catalog",
    "Object upload and read (object-upload-api-<context>, object-read-api-<context>)": "objects",
    "Media and Documents (media-api)": "media",
}

PROFILES = [
    ("SP-PUB", "Public bounded read", "None", "—", "WAF web ACL, IP rate rule, request-size limit; API Gateway throttle class T0",
     "No body; `Cache-Control: public, max-age=30`; response contains no dependency names, identifiers or secrets", "`GET /v1/health` only"),
    ("SP-CALLBACK", "Provider redirect", "None; `state` bound to a stored PKCE attempt, single use, TTL ≤ 10 min (hypothesis)", "—",
     "WAF; T0; exact registered redirect URI; issuer check", "`303` to the dashboard status page carrying only `attemptId`; `code`/`state` redacted from access and application logs and never persisted",
     "X OAuth callback; stores the KMS-encrypted pending intent plus the exact DATA-21 safety-intent outbox item"),
    ("SP-BOOT", "Identity bootstrap", "Bootstrap access token: `token_use=access`, `client_id` in the bootstrap allowlist, `identity_recovery_generation` equal to the current environment/issuer generation; no `tenant_id`, membership, grant, placement or `recovery_auth_epoch` claim",
     "None; exact-subject membership discovery and selection only", "WAF; T1; Cognito authorizer with `session:bootstrap` route scope", "`Cache-Control: no-store`; no tenant business data",
     "`session-api` only; every business route denies this token class"),
    ("SP-TR", "Tenant read", "Business access token: `token_use=access`, allowlisted `client_id`, immutable `tenant_id`, membership/grant reference, `membership_version`, placement, `recovery_auth_epoch`, `<family>:read` route scope",
     "Tenant grant from the `TenantAccessDecision`; lifecycle, membership version, epochs and entitlement verified per request; decision cached ≤ 5 min (NFR-TEN-004)",
     "WAF; T1; Cognito authorizer plus application admission", "`Cache-Control: private, max-age ≤ 60` on projections with `freshness`; `no-store` on anything Confidential or Restricted; opaque signed cursors",
     "All GET routes on tenant-member families"),
    ("SP-TC", "Tenant command", "As SP-TR with `<family>:write` route scope", "Tenant grant; usage reservation (`TenantUsagePort`) before any capability or budgeted work is issued",
     "WAF; T2; request validator with closed JSON Schema; body ≤ 64 KiB control budget; strict decoding, unknown fields rejected",
     "`Idempotency-Key` on every create; `expectedVersion` on every change; audit record; `202 CommandAccepted` with `statusUrl` whenever a provider, worker or receipt is involved",
     "Ordinary tenant commands"),
    ("SP-TCX", "Tenant command, step-up", "As SP-TC plus recent authentication (`auth_time` ≤ 10 min, hypothesis) and MFA per the identity ADR", "As SP-TC plus a required `reason`; the command binds the exact content hash, version or resource identity it acts on",
     "As SP-TC; WAF rate rule per subject", "As SP-TC; `no-store`; approval for one action never authorizes another",
     "Approvals, publication, revocation, deletion, retirement, replay, backfill"),
    ("SP-PA", "Platform administration", "Platform-operator client and token class; platform grant in `ActorContext`; MFA; short TTL", "Explicit target `tenantId` in the path resolved through Tenant Management (lifecycle, placement, epochs) into a trusted `TenantScope(target)`; `reason` required; target audited",
     "WAF; T3; separately allowed client; the path value alone is never authority", "`no-store`; every action produces an immutable audit record naming actor, target scope and reason",
     "`/v1/platform/...` routes; a tenant administrator can never obtain a platform grant"),
    ("SP-PD", "Platform destructive", "As SP-PA", "As SP-PA plus decision kind, policy versions and approval references; commits the exact DATA-22 intent before `202`",
     "As SP-PA", "As SP-PA; no destructive effect before the later SEC-32 receipt",
     "Offboarding decisions and any erasure-initiating command"),
    ("SP-OU", "Object upload", "As SP-TC with the owning context's write grant", "Reservation and byte quota per tenant before any capability; `purpose`, media type, declared size and SHA-256 recorded",
     "As SP-TC; the only client-to-S3 write capability is one exact, short-lived `UploadPart` URL with signed checksum/length headers",
     "Status only; no S3 key, upload ID, list or general put capability is ever returned",
     "`uploads.*` families and Media sessions"),
    ("SP-OR", "Object read", "As SP-TR with the owning context's read grant", "Current admission and lifecycle checked on every request; opaque validated `objectRef` only",
     "As SP-TR; one server-capped `Range` (initial hypothesis 4 MiB) below the tested API Gateway/Lambda binary limits",
     "`X-Content-Type-Options: nosniff`, validated media type, safe `Content-Disposition`, `no-store`; never an S3 URL",
     "`objects.read-range.*` and Media content reads"),
    ("SP-INT", "Internal service", "IAM SigV4 between deployables; nonce/request bound; not routable from the edge", "`SystemPrincipal` allowlisted to one command family and policy version",
     "Resource policy on the target function; no API Gateway exposure", "Response bound to nonce, principal, scope, grant, version, epoch, issued and expiry",
     "`tenant-admission-api` (FN-API-11), `tenant-placement-router` (FN-EDGE-01)"),
]

BOUNDARIES = [
    ("Public", "`/v1/health`", "None", "Platform", "FN-API-01", "SP-PUB"),
    ("Identity bootstrap", "`/v1/session/...`", "Bootstrap token", "Identity bootstrap (Tenant Management projection)", "FN-API-10, FN-API-11", "SP-BOOT"),
    ("Tenant member", "`/v1/<family>/...` without a tenant path segment", "Business token; `tenant_id` is the only tenant authority", "Every tenant-scoped context", "FN-API-01..09, 13, 14, 15", "SP-TR, SP-TC, SP-TCX, SP-OU, SP-OR"),
    ("Platform administration", "`/v1/platform/<family>/...` with an explicit target where the command acts on one tenant", "Platform-operator token class", "Tenant Management, Acquisition and CPO platform cells, Media operator surface", "FN-API-09, FN-API-12A, FN-API-12B, FN-API-15 (platform adapter)", "SP-PA, SP-PD"),
    ("Provider callback", "`/v1/publishing/connections/x/callback`", "State-bound, single use", "Publishing", "FN-API-04", "SP-CALLBACK"),
    ("Internal", "Not routable", "IAM SigV4", "Tenant Management admission and routing", "FN-API-11, FN-EDGE-01", "SP-INT"),
]

# ------------------------------------------------------------------ helpers

def esc(s: str) -> str:
    return s.replace("|", "\\|")


def sig(o: dict) -> str:
    parts = []
    path_params = [p for p in o["params"] if p[1] == "path"]
    query = [p for p in o["params"] if p[1] == "query"]
    header = [p for p in o["params"] if p[1] == "header"]
    if query:
        parts.append("query: " + ", ".join(f"`{p[0]}`" + ("" if p[3] else "?") for p in query))
    if header:
        parts.append("header: " + ", ".join(f"`{p[0]}`" for p in header))
    if o["body"]:
        parts.append(f"body: `{o['body']}`")
    resp = "; ".join(f"`{code}` " + (f"`{schema}`" if schema else "—") for code, (schema, _) in o["responses"].items())
    parts.append("→ " + resp)
    return " · ".join(parts)


def by_ctx(ops):
    groups = collections.OrderedDict()
    for o in ops:
        groups.setdefault(o["ctx"], []).append(o)
    return groups


def path_file(ctx: str) -> str:
    """Slug of the path-item file that holds the operations of a catalogue group."""
    if ctx in PATH_FILE_OVERRIDES:
        return PATH_FILE_OVERRIDES[ctx]
    base = re.split(r"[(,]", ctx, maxsplit=1)[0].strip().lower()
    return re.sub(r"[^a-z0-9]+", "-", base).strip("-")


def by_path_file(ops):
    files = collections.OrderedDict()
    for o in ops:
        files.setdefault(path_file(o["ctx"]), []).append(o)
    return files


def path_pointer(path: str) -> str:
    """RFC 6901 pointer for a path key, percent-encoded for use in a URI fragment."""
    return path.replace("~", "~0").replace("/", "~1").replace("{", "%7B").replace("}", "%7D")


# ------------------------------------------------------------------ markdown

def render_markdown() -> str:
    L = []
    w = L.append
    w("# Target API Catalogue")
    w("")
    w("Status: Proposed `/v1` contract catalogue for the pooled multi-tenant target;")
    w("expands the operation families of the domain document's section 6 into")
    w("signatures, security parameters and boundaries; no route exists until its")
    w("owning work package creates the deployable after Gate G0")
    w("")
    w("Last reviewed: 2026-09-07")
    w("")
    w("This catalogue is the API inventory of record for the proposed Go/AWS target.")
    w("It is generated from one operation inventory so that the Markdown tables and")
    w("the companion [OpenAPI 3.1 skeleton](contracts/openapi-v1.yaml) never")
    w("diverge; the skeleton is a root document whose path items live in one file")
    w(f"per API family under `contracts/paths/` ({len(by_path_file(OPS))} files, each named in")
    w("section 4). WP-1.3 moves that skeleton to `contracts/openapi/` when the")
    w("contract toolchain lands, and `tools/repocheck` then enforces that every")
    w("`/v1` route appears in both. Precedence: the")
    w("[Pool multi-tenant architecture](../aws-serverless/POOL_MULTI_TENANT_ARCHITECTURE.md) (identity,")
    w("scope, admission) and the")
    w("[domain and integration architecture](../aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md)")
    w("(operation BOM, commands, events) are normative; where this catalogue expands")
    w("them, the `Origin` column says so, and section 12 lists the conflicts found")
    w("while reconciling the sources. Regenerate both files with")
    w("`python3 scripts/api_catalogue/generate.py` after editing the inventory under")
    w("`scripts/api_catalogue/`.")
    w("")
    n_bom = sum(1 for o in OPS if o["origin"] == "BOM")
    n_media = sum(1 for o in OPS if o["origin"] == "MEDIA")
    n_new = sum(1 for o in OPS if o["origin"] == "NEW")
    w(f"Inventory size: {len(OPS)} operations ({n_bom} from the domain operation BOM,")
    w(f"{n_media} from the Media architecture revision 2, {n_new} proposed expansions")
    w(f"for WP-0.1/WP-1.3 review) in {len(by_ctx(OPS))} catalogue groups, mapped to")
    w(f"{len(ROWS)} current-platform routes and capabilities in section 10.")
    w("")
    w("## 1. Conventions")
    w("")
    w("| Convention | Rule |")
    w("| --- | --- |")
    w("| Base path | One canonical `/v1`; legacy `/<path>` and `/api/<path>` mounts are edge aliases for a published window per cohort (M8) and are removed in M9 |")
    w("| Tenant in the URL | Tenant-member routes carry no tenant segment; the verified token's `tenant_id` is the only tenant authority. Where a tenant value appears in a URL (platform-administration routes) it is an explicit target resolved through Tenant Management, or a consistency assertion that must equal the token (P-07) |")
    w("| Identifiers | `TenantId` is `^tnt_[0-7][0-9A-HJKMNP-TV-Z]{25}$` (30 ASCII characters, server-generated); every other ID crossing the boundary is an opaque string; storage keys, ETags, provider IDs and endpoints never appear in a contract |")
    w("| Commands | `POST` creates a resource or a command; `PUT` replaces with `expectedVersion`; `PATCH` changes with `expectedVersion`; `DELETE` needs `expectedVersion` as a query parameter. Long or provider-touching work returns `202` with `CommandAccepted {commandId, status, statusUrl}`; the status resource is `commands.get` of the same family |")
    w("| Idempotency | `Idempotency-Key` header (UUIDv4 or ULID) on every create; scoped to `(tenantId, subject, operation)`; a replay with the same key and payload returns the original outcome, a replay with a different payload returns `409 idempotency_conflict`; window 24 h |")
    w("| Pagination | `cursor` is an opaque, signed, tenant-scoped token; `limit` 1–100; responses carry `items`, `nextCursor` and `freshness {asOf, projectionVersion}`; offset pagination survives only on alias paths during the window |")
    w("| Errors | `application/problem+json` with `type`, `title`, `status`, `detail`, `instance`, stable `errorCode` (`validation`, `duplicate`, `conflict`, `dependency`, `throttled`, `forbidden_scope`, `stale_version`, `idempotency_conflict`) and `correlationId`; alias paths additionally keep the legacy `{\"detail\":\"...\"}` field |")
    w("| Correlation | Clients may send `X-Correlation-Id`; the response always returns it plus `X-Request-Id`; both propagate as `correlationId`/`causationId` through commands and events |")
    w("| Body budgets | Control DTOs ≤ 64 KiB; the API Gateway 10 MB and Lambda 6 MB envelopes are never approached; objects move only through the upload and read families |")
    w("| JSON | Strict decoding on closed schemas: unknown fields rejected, money and counts as integers, sizes bounded before decoding (P-14) |")
    w("| Time and money | RFC 3339 UTC timestamps; money as integer minor units plus ISO 4217 currency |")
    w("| Versioning | The major version is in the path; additive changes keep `/v1`; breaking changes open `/v2` with an overlap window and consumer migration plan (development plan section 8.1) |")
    w("| Throttle classes (initial hypotheses, recorded before measurement per P-04) | T0 public: WAF rate rule per IP; T1 tenant read and T2 tenant command: per-tenant token buckets sized from the entitlement profile; T3 platform: per-operator; application usage reservations remain the hard admission boundary, API usage plans are shaping only (Pool section 8) |")
    w("")
    w("## 2. Boundaries")
    w("")
    w("| Boundary | URL family | Caller identity | Contexts | Deployables | Profiles |")
    w("| --- | --- | --- | --- | --- | --- |")
    for b in BOUNDARIES:
        w("| " + " | ".join(esc(c) for c in b) + " |")
    w("")
    w("Every deployable serves one bounded context and one URL family (P-13). The")
    w("`query-api` (FN-API-01) serves read models for all tenant-member families and")
    w("the operator projections for platform families; it has no mutation, secret,")
    w("publish or KMS-decrypt permission. Reads that need authoritative state")
    w("(`runs.get`, `catalog.imports.get`, upload status) are served by the owning")
    w("command API instead and are marked as such in the tables.")
    w("")
    w("## 3. Security parameter profiles")
    w("")
    w("Each operation references one profile. The profile fixes the authorizer,")
    w("token class and claims, the admission and grant rule, the edge controls, and")
    w("the response policy; the operation row adds the grant name and the")
    w("idempotency or version rule.")
    w("")
    w("| Profile | Name | Token class and claims | Admission and grant | Edge and validation | Response and audit | Used by |")
    w("| --- | --- | --- | --- | --- | --- | --- |")
    for p in PROFILES:
        w("| " + " | ".join(esc(c) for c in p) + " |")
    w("")
    w("Shared rules behind every profile:")
    w("")
    w("- The REST Cognito authorizer validates signature, issuer, expiry and route")
    w("  scope; the application (or an approved Lambda authorizer) additionally")
    w("  requires `token_use=access` and an allowlisted access-token `client_id`,")
    w("  and validates `aud` only when the selected flow deliberately issues it")
    w("  (Pool section 5).")
    w("- Route scopes are coarse (`<family>:read`, `<family>:write`,")
    w("  `platform:admin`, `session:bootstrap`); grants are fine-grained and come")
    w("  only from the `TenantAccessDecision` or the platform-operator grant set.")
    w("  The `Grant` column names the grant; the route scope follows from the")
    w("  family and method.")
    w("- A missing, malformed, suspended, stale-membership, wrong-cell or")
    w("  conflicting scope fails closed before any repository or provider call.")
    w("- DPoP sender constraint is retained only if ADR-0006 proves the need; if")
    w("  retained, replay claims are conditional DynamoDB writes and authorizer")
    w("  caching cannot bypass proof validation.")
    w("- Business access tokens live ≤ 60 minutes (NFR-SEC-002); authorization")
    w("  staleness is bounded to 5 minutes (NFR-TEN-004); mutable decisions are")
    w("  never cached globally.")
    w("- Tokens, proofs, secrets, presigned URLs, object keys, prompts and article")
    w("  bodies never appear in logs, traces, events or error strings.")
    w("")
    w("## 4. Operation catalogue by boundary")
    w("")
    w("Column key: **Signature** lists query and header parameters (`?` = optional),")
    w("the request body schema and the responses; path parameters are visible in")
    w("the path. **Deployable** is the BOM function; **Milestone** is the work")
    w("package that creates it and the gate that accepts it; **Contracts** are the")
    w("commands, events and results the operation starts or reads; **Origin** is")
    w("`BOM` (domain operation BOM), `MEDIA` (Media architecture revision 2) or")
    w("`NEW` (proposed expansion).")
    w("")
    section = 1
    for ctx, ops in by_ctx(OPS).items():
        w(f"### 4.{section} {ctx}")
        w("")
        w(f"OpenAPI path items: `contracts/paths/{path_file(ctx)}.yaml`")
        w("")
        w("| Operation | Method and path | Signature | Profile | Grant | Idempotency / version | Deployable | Milestone | Contracts | Origin |")
        w("| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |")
        for o in ops:
            row = [
                f"`{o['id']}`",
                f"`{o['method']} {o['path']}`",
                sig(o),
                o["profile"],
                f"`{o['grant']}`" if o["grant"] else "—",
                o["idem"],
                o["fn"],
                o["ms"],
                ", ".join(o["contracts"]) if o["contracts"] else "—",
                o["origin"],
            ]
            w("| " + " | ".join(esc(c) for c in row) + " |")
        notes = [o for o in ops if o["notes"]]
        if notes:
            w("")
            for o in notes:
                w(f"- `{o['id']}`: {o['notes']}.")
        w("")
        section += 1

    w("## 5. Request and response schemas")
    w("")
    w("Schemas are named in the tables and defined in the OpenAPI skeleton with")
    w("their required fields; WP-1.3 generates the Go types, JSON Schema files and")
    w("golden fixtures from that source. Every schema that crosses the boundary")
    w("carries an explicit major version in its contract name and is a distinct")
    w("type from domain, persistence, event and provider models (P-14).")
    w("")
    w("| Shared schema | Fields | Used by |")
    w("| --- | --- | --- |")
    w("| `CommandAccepted` | `commandId`, `status` (`accepted`, `duplicate`), `statusUrl`, `correlationId` | Every `202` |")
    w("| `CommandStatus` | `commandId`, `status`, `errorCode?`, `resultRef?`, `updatedAt` | `commands.get` |")
    w("| `Problem` | RFC 9457 fields plus `errorCode`, `correlationId` | Every error |")
    w("| `Page<T>` | `items`, `nextCursor?`, `freshness {asOf, projectionVersion}` | Every list |")
    w("| `TenantId` | string, `^tnt_[0-7][0-9A-HJKMNP-TV-Z]{25}$` | Platform routes |")
    w("")
    w("## 6. Internal boundaries: commands, events and results")
    w("")
    w("HTTP is the smallest part of the boundary. Each API operation ends in one")
    w("context-local transaction that commits aggregate state and outbox intent")
    w("together (DATA-001); everything else flows through the contracts below,")
    w("which are owned by the domain document (sections 5, 7 and 8) and only")
    w("referenced here.")
    w("")
    w("| Boundary | Contracts | Transport | Rule |")
    w("| --- | --- | --- | --- |")
    w("| Commands | `CMD-ACQ-001..003`, `CMD-CNT-001`, `CMD-DED-001`, `CMD-AI-001`, `CMD-PUB-001..003`, `CMD-NWS-001`, `CMD-CPO-001..004`, `CMD-CAT-001`, `CMD-WFL-001..002`, `CMD-EVT-001`, `CMD-TEN-001..022`, `CMD-OBJ-001..002`, Media `CMD-MED-*` | Named SQS queue per consumer (Q-01..Q-34), FIFO only where ordering is an invariant | One target owner; stable command ID and scope-qualified idempotency; delivery at least once with a durable inbox claim |")
    w("| Integration events | `EVT-ACQ-001..002`, `EVT-CNT-001..002`, `EVT-DED-001`, `EVT-PUB-001..002`, `EVT-NWS-001`, `EVT-CPO-001..005`, `EVT-CAT-001`, `EVT-WFL-001..002`, `EVT-TEN-001..019`, Media `EVT-MED-*` | Per-context outbox dispatcher to the custom EventBridge bus; exact source/detail-type sets | Past-tense facts owned by the context whose transaction made them true; consumers revalidate scope before application code |")
    w("| Operational results | `RES-TEN-001..002`, `RES-OBJ-001..002` | Dedicated result queues | Authenticated sensor outputs; no aggregate authority |")
    w("| Internal service calls | `TenantAccessDecision`, `TenantUsagePort` (FN-API-11); placement routing (FN-EDGE-01) | IAM SigV4 invoke, nonce and request bound | `SystemPrincipal` allowlisted to one command family |")
    w("| Model tasks | `news.localize.v1`, `news.translate.v1`, `news.homologate.v1`, `newsletter.refine.v1`, `scraper.proposal.v1`, `media.correlate.v1` | Model gateway port (AI-01) | Advisory only; no approval, publish, secret, deploy or migration authority |")
    w("| Companion adapters | Business Intelligence, editorial HITL and pipeline-operations MCP servers | Local STDIO; Streamable HTTP deferred | Invoke versioned `/v1` operations; no separate authority |")
    w("")
    w("## 7. Delivery alignment")
    w("")
    w("Operations become real only when their deployable is created by its work")
    w("package after G0 (development plan section 2.1). The table reads the")
    w("inventory by milestone; the gate accepts evidence, not merged code (P-03).")
    w("")
    w("| Milestone / gate | Deployables created | Operations activated | Prerequisite decisions |")
    w("| --- | --- | --- | --- |")
    w("| M1 / G1 | FN-API-01 health slice (WP-1.5) | `health.get` | ADR-0011 runtime lifecycle; module identity (ADR-0021) |")
    w("| M2 / G2 | FN-API-08 status path (WP-2.4); FN-API-09, FN-API-10, FN-API-11 (WP-2.5, WP-2.5A); replay controller (WP-2.3) | `session.*`, `tenant.*`, `tenants.*`, `platform.tenants.*`, `runs.get`, `events.replay`, `commands.get` | ADR-0004 envelope, ADR-0006 identity, ADR-0012 Pool isolation, ADR-0013 lifecycle, ADR-0014 safety handoff |")
    w("| M3 / G3 | FN-API-01 CPO read path (WP-3.2, WP-3.3) | `cpo.stations.*`, `cpo.price-bounds.get`, `cpo.operators.list`, `cpo.reference.*` | ADR-0009 egress; first-context record (WP-0.6) |")
    w("| M4 / G4 | FN-API-02, FN-API-12A (WP-4.1..4.3); FN-API-08 run commands | `sources.*` (except proposals), `taxonomy.packs.list`, `platform.sources.*`, `runs.*`, `run-schedules.*` | Source policy ADR context; WP-0.1 schedule-scope disposition |")
    w("| M5 / G5 | FN-API-03 (WP-5.1..5.3); FN-API-13/14 for `content` (WP-2.1 pattern, activated here) | `articles.*`, `article-variants.*`, `clusters.get`, `dedup-runs.*`, `sources.proposals.*`, `stats.get`, `uploads.*.content`, `objects.read-range.content` | ADR-0007 model routing; ADR-0003/0005 data classes |")
    w("| M6 / G6 | FN-API-04, FN-API-05 (WP-6.1..6.5) | `publications.*`, `publishing.connections.x.*`, `daily-publications.*`, `newsletters.*` | ADR-0006 identity (OAuth callback continuity); non-production channel for G6 tests |")
    w("| M7 / G7 | FN-API-06, FN-API-07, FN-API-12B (WP-7.1..7.3); FN-API-13/14 for `catalog` | `cpo.watches.*`, `cpo.alerts.*`, `cpo.operators.get`, `cpo.operators.tariffs.list`, `cpo.comparisons.latest`, `cpo.sync`, `platform.cpo.*`, `catalog.*`, `uploads.*.catalog`, `objects.read-range.catalog` | ADR-0002 extraction order |")
    w("| M7A / G7A (parallel to M6 after G5) | FN-API-15; FN-API-13/14 for `media` behind the Media routes (WP-7A.1..7A.7) | `media.*`, `platform.media.*` | ADR-0016, ADR-0017 accepted before entry; ADR-0018 for production S3-compatible providers |")
    w("| M8 / G8 per cohort | Edge alias mappings for the cutover cohort | Legacy routes in section 10 marked `edge-alias` | Cohort cutover record; one active writer |")
    w("| M9 / G9 | — | Alias removal; `companion` and `retain` capabilities re-dispositioned | Contract, replay, audit and rollback windows expired |")
    w("")
    w("Sequencing notes that affect the API specifically:")
    w("")
    w("- `commands.get` and the `CommandAccepted` envelope are M2 substrate (WP-2.4")
    w("  status API), so every later family inherits the same status resource.")
    w("- The M3 read pilot needs a real tenant and a business token, so FN-API-10/11")
    w("  and `tenants.provision` (M2) precede any `cpo.stations.*` traffic; this is")
    w("  already the roadmap order.")
    w("- `cpo-api` (FN-API-06) is created in M7, not M3; the pilot is read-only through")
    w("  `query-api`, which is why no watch command appears before G7.")
    w("- M6 and M7A share the dashboard build slot (roadmap section 3.2); the Viewer")
    w("  and the publication approval screens are scheduled, not assumed.")
    w("")
    w("## 8. Implementation state on `main` (2026-09-07)")
    w("")
    w("What exists today, checked against commit `03e24de` (PR #3 merged):")
    w("")
    w("| Area | State | API relevance |")
    w("| --- | --- | --- |")
    w("| `internal/sharedkernel` | `TenantId` grammar with exact 128-bit parse and canonical re-encode plus fuzz targets; sealed `DataScope` (`TenantScope`, `PlatformScope`); `PrincipalContext` (`ActorPrincipal`, `SystemPrincipal`); sorted immutable `GrantSet`; `AdmissionDecision` → immutable `TenantContext` with membership version, epochs, entitlement policy version, cell and decision ID; `Clock`; standard library only | The request-local context every operation in section 4 derives before touching a port; grant checks (`TenantContext.HasGrant`) are the application half of every SP-T* profile |")
    w("| `test/tenantisolation` | Paired Tenant A / Tenant B / Platform scope fixtures | Basis for the IDOR and confused-deputy fixtures each family must ship (P-08) |")
    w("| `tools/archcheck`, `tools/repocheck`, `tools/config/*.json` | Import, layer, dumping-ground, cross-context, one-context-per-deployable and sentinel-literal rules; branch naming, hygiene, dependency inventory | `repocheck` has no route-coverage rule yet; it arrives with the contract toolchain (WP-1.3) and will read this catalogue and the OpenAPI skeleton |")
    w("| `Makefile`, `pr-verify.yml`, `artifact-integrity.yml` | `make verify` without cloud credentials; pinned read-only workflows | No `cmd/`, `contracts/`, `infra/` or `migrations/`; no deployable, authorizer, API Gateway resource or OpenAPI exists |")
    w("| `docs/gates/G0.md` | Not held; all twelve evidence rows `No`; owner implementation exception granted (ADR-0021) for `internal/`, `tools/`, `test/` and later `cmd/` | Nothing in this catalogue is authorized for provisioning; the exception does not cover API Gateway, Cognito or IaC |")
    w("| `docs/adr/` | ADR-0001..0015 not yet recorded; ADR-0016..0021 `Proposed` | ADR-0006 (edge, identity, token binding) decides the authorizer model and DPoP for every profile in section 3 |")
    w("| Pull request #2 | Open: Pool use-case PlantUML proposals | Disposition is G0 evidence row 2 |")
    w("")
    w("Schedule position: M0 is in progress. WP-0.0 (package consolidation) landed on")
    w("2026-09-07; WP-0.1..0.7 have not started; the M1 shared-kernel slice was")
    w("pulled forward under the owner exception and is candidate G1 evidence, not")
    w("proof that G0 or G1 passed. Against the project plan's elapsed ranges (M0")
    w("2–4 weeks, M1 2–3, M2 3–5, M3 2–3, M4 3–4, M5 4–6, M6 4–6, M7 3–5, M7A 4–6 in")
    w("parallel with M6, M8 2–4 per cohort, M9 variable) the first tenant-facing")
    w("API (`cpo.stations.*`, G3) sits roughly 7–11 elapsed weeks after G0, and the")
    w("first mutating tenant API (`sources.*`, G4) 10–15 weeks after G0. G0 itself has")
    w("no date: it opens when the twelve evidence rows and the named owners exist.")
    w("")
    w("## 9. Requirements added by this catalogue")
    w("")
    w("Rows for `REQUIREMENTS_TRACEABILITY.md` (WP-0.3 normalizes owners):")
    w("")
    w("| ID | Requirement | Design evidence | Verification / gate | Status |")
    w("| --- | --- | --- | --- | --- |")
    w("| API-001 | One `/v1` contract; every route appears in this catalogue and the OpenAPI skeleton with an owner, profile, grant, deployable and milestone | Sections 4, 7 | `repocheck` route coverage, `tracecheck` G1 | Designed |")
    w("| API-002 | Tenant-member routes carry no tenant authority in the URL; platform routes resolve an explicit target through Tenant Management | Sections 1–3 | IDOR/confused-deputy fixtures G2 | Designed |")
    w("| API-003 | Every create is idempotent by scoped `Idempotency-Key`; every change carries an expected version; replays return the original outcome | Section 1 | Duplicate and conflict fixtures G2 | Designed |")
    w("| API-004 | Provider-touching and receipt-gated commands return `202` with a status resource and never execute inline | Sections 1, 4 | Contract tests G2 | Designed |")
    w("| API-005 | Step-up profile (SP-TCX) on approvals, publication, revocation, deletion, replay and backfill; reason recorded; one approval never authorizes another | Section 3 | Identity fixtures G2/G6 | Designed |")
    w("| API-006 | Object bytes cross the boundary only through the upload and read families; control DTOs ≤ 64 KiB | Section 3; object upload and read tables | Package and envelope tests G2/G5 | Designed |")
    w("| API-007 | Errors are `problem+json` with stable `errorCode` and correlation; alias paths preserve the legacy `detail` field for the window | Section 1 | Golden fixtures G1 | Designed |")
    w("| API-008 | Every current route and MCP capability has exactly one disposition | Section 10 | WP-0.1 report; G0 evidence row 3 | Designed |")
    w("")
    w("## 10. Current-platform route dispositions (WP-0.1 seed)")
    w("")
    w("Source: the frozen snapshot `docs/current-platform/API_CATALOGUE.md` (reviewed")
    w("2026-08-27; both `/<path>` and `/api/<path>` mounts). Dispositions are proposed")
    w("and become evidence only when WP-0.1 signs the 100% report. Vocabulary:")
    w("`port` (target operation), `edge-alias` (temporary mapping), `retain`")
    w("(stays in Node/local), `companion` (local operator or development adapter),")
    w("`defer`, `retire`.")
    w("")
    counts = collections.Counter(r[2] for r in ROWS)
    w("| Disposition | Count |")
    w("| --- | ---: |")
    for k in ("port", "retire", "companion", "retain", "edge-alias", "defer"):
        w(f"| `{k}` | {counts.get(k, 0)} |")
    w(f"| **Total** | **{len(ROWS)}** |")
    w("")
    w("| Method | Current route or capability | Disposition | Target operation or capability | Note |")
    w("| --- | --- | --- | --- | --- |")
    for m, p, d, t, n in ROWS:
        target = f"`{t}`" if re.match(r"^[a-z][a-z0-9.-]*\.[a-z][a-z0-9.-]*$", t) else t
        w(f"| `{m}` | `{esc(p)}` | {d} | {esc(target)} | {esc(n) if n else '—'} |")
    w("")
    w("## 11. Verification hooks")
    w("")
    w("- `contracts/openapi-v1.yaml` with its `contracts/paths/*.yaml` path-item")
    w("  files (this package) lints clean under an OpenAPI 3.1 validator that")
    w("  resolves relative `$ref`s; WP-1.3 adds breaking-change comparison against")
    w("  the last production contract and golden serializers for every schema.")
    w("- `tools/repocheck` gains route-catalogue coverage in WP-1.3: every `/v1`")
    w("  route in the code, this catalogue and the OpenAPI file must agree.")
    w("- Every operation ships Tenant A / Tenant B / Platform positive and negative")
    w("  fixtures at the DTO, port, repository, event and response mappings (P-08).")
    w("- Security profile behaviour is proven by forged, stale, wrong-class,")
    w("  wrong-cell and replayed-token fixtures (NFR-SEC-001) and by real")
    w("  temporary-credential IAM negatives (NFR-SEC-003).")
    w("")
    w("## 12. Reconciliation findings")
    w("")
    w("Conflicts found between the sources while building the inventory; each is a")
    w("WP-0.1 or WP-0.3 item unless an ADR is named.")
    w("")
    w("| # | Finding | Sources | Proposed resolution |")
    w("| --- | --- | --- | --- |")
    w("| F-1 | Media revision 2 keeps `/v1/tenants/{tenantId}/media/...` while the domain operation BOM has no tenant segment on tenant-member routes | Media §11; Domain §6; Pool §5 | Catalogue uses `/v1/media/...`; the path tenant is redundant with the token and invites IDOR-shaped tests; harmonize in WP-7A.0 |")
    w("| F-2 | Grant spelling differs: colon form in the operation BOM (`sources:admin`), dot form in Media revision 2 and the shared-kernel comment (`media.read`) | Domain §6; Media §11; `principal.go` | Catalogue uses the colon form everywhere; WP-0.3 fixes one spelling and `GrantSet` fixtures follow |")
    w("| F-3 | Media upload session routes (`part-urls`, `complete`, `abort`) differ from the generic object family (`part-authorizations`, `completion`, `DELETE`) and `/v1/media/uploads` fronts both tenant-owned sessions and platform-managed reservations | Media §6, §11; Domain §6 | ADR-0017 decides the read path; WP-7A.0 aligns the tenant-owned session routes to the generic family or documents why they differ |")
    w("| F-4 | `runs.get` is served by `operations-api` (authoritative) while other reads are projections on `query-api` | Domain §6 | Kept; the catalogue marks authoritative reads explicitly so `query-api` keeps no Workflow table permission |")
    w("| F-5 | `cpo-api` is created in M7 but the CPO read pilot is M3 | BOM §3.1; roadmap M3 | Consistent because the pilot is read-only through `query-api`; the catalogue records it so nobody schedules watch commands before G7 |")
    w("| F-6 | Media deltas revision 2 (FN-API-15, Q-33/34, SEC-35..38, DATA-24, AI-10) are not yet applied to the BOM and traceability documents | Source provenance; review log | Apply under WP-0.0 close-out; this catalogue already references the allocated IDs |")
    w("| F-7 | The OAuth callback must be a browser redirect, but FN-API-04 describes the callback command as returning `202` plus status | BOM §3.1 | Catalogue: `303` to the dashboard status page carrying only `attemptId`; the `202` semantics live in the status resource |")
    w("| F-8 | No target operation existed for scheduler jobs, scraper proposals, preflight, run history, article variants, clusters, dedup runs, daily posts, stats, newsletter build/refine/rollback, CPO alerts, catalog reads, X connection lifecycle | Current catalogue vs Domain §6 | Added as `NEW` rows for WP-0.1 to accept, re-route or retire |")
    w("| F-9 | Scope of pipeline schedules (tenant vs platform) is undecided under Pool | Current `/scheduler/jobs`; Pool §4 | Catalogue places them tenant-scoped under `run-schedules.*`; WP-0.1 confirms |")
    return "\n".join(L).rstrip("\n") + "\n"


# ------------------------------------------------------------------ openapi

SCHEMAS = {
    "Problem": {"type": "object", "required": ["type", "title", "status", "errorCode", "correlationId"],
                "properties": {"type": {"type": "string", "format": "uri"}, "title": {"type": "string"}, "status": {"type": "integer"},
                               "detail": {"type": "string"}, "instance": {"type": "string"},
                               "errorCode": {"type": "string", "enum": ["validation", "duplicate", "conflict", "dependency", "throttled", "forbidden_scope", "stale_version", "idempotency_conflict", "not_found"]},
                               "correlationId": {"type": "string"}}},
    "CommandAccepted": {"type": "object", "required": ["commandId", "status", "statusUrl", "correlationId"],
                        "properties": {"commandId": {"type": "string"}, "status": {"type": "string", "enum": ["accepted", "duplicate"]},
                                       "statusUrl": {"type": "string", "format": "uri-reference"}, "correlationId": {"type": "string"}}},
    "CommandStatus": {"type": "object", "required": ["commandId", "status", "updatedAt"],
                      "properties": {"commandId": {"type": "string"}, "status": {"type": "string", "enum": ["accepted", "duplicate", "running", "completed", "rejected", "dependency_failed"]},
                                     "errorCode": {"type": "string"}, "resultRef": {"type": "string"}, "updatedAt": {"type": "string", "format": "date-time"}}},
    "Freshness": {"type": "object", "required": ["asOf", "projectionVersion"], "properties": {"asOf": {"type": "string", "format": "date-time"}, "projectionVersion": {"type": "integer"}}},
    "TenantId": {"type": "string", "pattern": "^tnt_[0-7][0-9A-HJKMNP-TV-Z]{25}$", "minLength": 30, "maxLength": 30},
    "Money": {"type": "object", "required": ["amountMinor", "currency"], "properties": {"amountMinor": {"type": "integer"}, "currency": {"type": "string", "pattern": "^[A-Z]{3}$"}}},
    "Health": {"type": "object", "required": ["status", "timestamp"], "properties": {"status": {"type": "string", "enum": ["ok"]}, "timestamp": {"type": "string", "format": "date-time"}, "version": {"type": "string"}}},
    "TenantSelection": {"type": "object", "required": ["tenantId", "nonce"], "properties": {"tenantId": {"$ref": "#/components/schemas/TenantId"}, "nonce": {"type": "string"}}},
    "TenantSelectionResult": {"type": "object", "required": ["selectionId", "status"], "properties": {"selectionId": {"type": "string"}, "status": {"type": "string", "enum": ["accepted", "denied"]}, "tokenExchangeHint": {"type": "string"}}},
    "MembershipChange": {"type": "object", "required": ["subject", "action", "expectedMembershipVersion", "reason"],
                         "properties": {"subject": {"type": "string"}, "action": {"type": "string", "enum": ["add", "grant_change", "revoke"]}, "grants": {"type": "array", "items": {"type": "string"}},
                                        "expectedMembershipVersion": {"type": "integer"}, "reason": {"type": "string", "maxLength": 512}}},
    "TenantProvision": {"type": "object", "required": ["displayName", "initialAdministratorSubject", "entitlementProfileRef", "reason"],
                        "properties": {"displayName": {"type": "string", "maxLength": 120}, "initialAdministratorSubject": {"type": "string"}, "entitlementProfileRef": {"type": "string"},
                                       "placementPolicy": {"type": "string"}, "reason": {"type": "string", "maxLength": 512}}},
    "LifecycleChange": {"type": "object", "required": ["action", "expectedTenantEpoch", "reason"], "properties": {"action": {"type": "string", "enum": ["suspend", "reactivate"]}, "expectedTenantEpoch": {"type": "integer"}, "reason": {"type": "string"}}},
    "EntitlementChange": {"type": "object", "required": ["expectedPolicyVersion", "reason", "profile"], "properties": {"expectedPolicyVersion": {"type": "integer"}, "reason": {"type": "string"}, "profile": {"type": "object", "additionalProperties": {"type": "integer"}}}},
    "PlacementChange": {"type": "object", "required": ["targetCellId", "expectedPlacementEpoch", "reason"], "properties": {"targetCellId": {"type": "string"}, "expectedPlacementEpoch": {"type": "integer"}, "reason": {"type": "string"}}},
    "ExportRequest": {"type": "object", "required": ["reason"], "properties": {"reason": {"type": "string"}}},
    "OffboardingDecision": {"type": "object", "required": ["decisionKind", "reason", "legalHoldPolicyVersion", "retentionPolicyVersion", "deletionPolicyVersion", "approvalReferences", "idempotencyHash"],
                            "properties": {"decisionKind": {"type": "string"}, "reason": {"type": "string"}, "legalHoldPolicyVersion": {"type": "integer"}, "retentionPolicyVersion": {"type": "integer"},
                                           "deletionPolicyVersion": {"type": "integer"}, "approvalReferences": {"type": "array", "items": {"type": "string"}, "minItems": 1}, "idempotencyHash": {"type": "string"}}},
    "SourceCreate": {"type": "object", "required": ["name", "kind", "url", "schedule"], "properties": {"name": {"type": "string"}, "kind": {"type": "string", "enum": ["feed", "api", "http"]}, "url": {"type": "string", "format": "uri"},
                                                                                                       "schedule": {"type": "string"}, "rateLimit": {"type": "object"}, "accessPolicy": {"type": "object"}, "taxonomyTags": {"type": "array", "items": {"type": "string"}}}},
    "SourcePatch": {"type": "object", "required": ["expectedPolicyVersion"], "properties": {"expectedPolicyVersion": {"type": "integer"}, "enabled": {"type": "boolean"}, "schedule": {"type": "string"}, "rateLimit": {"type": "object"}, "taxonomyTags": {"type": "array", "items": {"type": "string"}}}},
    "Retirement": {"type": "object", "required": ["expectedVersion", "reason"], "properties": {"expectedVersion": {"type": "integer"}, "reason": {"type": "string"}}},
    "ProbeRequest": {"type": "object", "properties": {"maxItems": {"type": "integer", "maximum": 20}}},
    "ProposalRequest": {"type": "object", "required": ["runId"], "properties": {"runId": {"type": "string"}}},
    "ProposalDecision": {"type": "object", "required": ["decision", "reason", "expectedVersion"], "properties": {"decision": {"type": "string", "enum": ["approve", "reject"]}, "reason": {"type": "string"}, "expectedVersion": {"type": "integer"}}},
    "PlatformSourceDefinition": {"type": "object", "required": ["definition", "expectedDefinitionVersion", "reason", "provenance"], "properties": {"definition": {"type": "object"}, "expectedDefinitionVersion": {"type": "integer"}, "reason": {"type": "string"}, "provenance": {"type": "string"}}},
    "ArticleReview": {"type": "object", "required": ["decision", "expectedRevision", "reviewCommandId"], "properties": {"decision": {"type": "string", "enum": ["select", "ignore", "duplicate_of", "reopen"]}, "targetArticleId": {"type": "string"}, "expectedRevision": {"type": "integer"}, "reviewCommandId": {"type": "string"}, "reason": {"type": "string"}}},
    "ArticleReviewResult": {"type": "object", "required": ["articleId", "revision", "state"], "properties": {"articleId": {"type": "string"}, "revision": {"type": "integer"}, "state": {"type": "string"}}},
    "EnrichmentRequest": {"type": "object", "properties": {"reason": {"type": "string"}}},
    "BackfillRequest": {"type": "object", "required": ["from", "to", "reason"], "properties": {"from": {"type": "string", "format": "date-time"}, "to": {"type": "string", "format": "date-time"}, "reason": {"type": "string"}}},
    "DedupRunRequest": {"type": "object", "properties": {"revisionSetRef": {"type": "string"}, "policyVersion": {"type": "integer"}}},
    "RunStart": {"type": "object", "required": ["kind"], "properties": {"kind": {"type": "string", "enum": ["ingestion", "full"]}, "sourceSelection": {"type": "array", "items": {"type": "string"}}, "reason": {"type": "string"}}},
    "StageRetry": {"type": "object", "required": ["stage", "reason", "expectedRunVersion"], "properties": {"stage": {"type": "string"}, "reason": {"type": "string"}, "expectedRunVersion": {"type": "integer"}}},
    "EventReplay": {"type": "object", "required": ["eventRef", "target", "reason", "replayId"], "properties": {"eventRef": {"type": "object", "required": ["eventId", "source", "detailType"], "properties": {"eventId": {"type": "string"}, "source": {"type": "string"}, "detailType": {"type": "string"}}},
                                                                                              "target": {"type": "string"}, "reason": {"type": "string"}, "replayId": {"type": "string"}}},
    "ScheduleChange": {"type": "object", "required": ["expectedVersion"], "properties": {"expression": {"type": "string"}, "enabled": {"type": "boolean"}, "expectedVersion": {"type": "integer"}}},
    "PublicationPrepare": {"type": "object", "required": ["targetType", "targetId", "contentRevision", "contentHash", "channel", "locale"], "properties": {"targetType": {"type": "string", "enum": ["article", "newsletter_item"]}, "targetId": {"type": "string"}, "contentRevision": {"type": "integer"}, "contentHash": {"type": "string"}, "channel": {"type": "string", "enum": ["x"]}, "locale": {"type": "string"}}},
    "PublicationApproval": {"type": "object", "required": ["contentHash", "expectedVersion", "reason"], "properties": {"contentHash": {"type": "string"}, "expectedVersion": {"type": "integer"}, "expiresAt": {"type": "string", "format": "date-time"}, "reason": {"type": "string"}}},
    "Cancellation": {"type": "object", "required": ["expectedVersion", "reason"], "properties": {"expectedVersion": {"type": "integer"}, "reason": {"type": "string"}}},
    "Reconciliation": {"type": "object", "required": ["reason"], "properties": {"providerEvidenceRef": {"type": "string"}, "reason": {"type": "string"}}},
    "ConnectRequest": {"type": "object", "properties": {"reason": {"type": "string"}}},
    "AuthorizationRequest": {"type": "object", "required": ["authorizationUrl", "attemptId", "expiresAt"], "properties": {"authorizationUrl": {"type": "string", "format": "uri"}, "attemptId": {"type": "string"}, "expiresAt": {"type": "string", "format": "date-time"}}},
    "XConnectionStatus": {"type": "object", "required": ["connected"], "properties": {"connected": {"type": "boolean"}, "accountHandle": {"type": "string"}, "scopes": {"type": "array", "items": {"type": "string"}}, "accessTokenExpiresAt": {"type": "string", "format": "date-time"}, "tokenVersion": {"type": "integer"}}},
    "NewsletterBuild": {"type": "object", "required": ["locale"], "properties": {"runId": {"type": "string"}, "articleSelection": {"type": "array", "items": {"type": "string"}}, "locale": {"type": "string"}}},
    "NewsletterVersionCreate": {"type": "object", "required": ["baseVersion", "edits"], "properties": {"baseVersion": {"type": "integer"}, "edits": {"type": "object"}, "reason": {"type": "string"}}},
    "RefinementRequest": {"type": "object", "required": ["version", "targetLanguage"], "properties": {"version": {"type": "integer"}, "targetLanguage": {"type": "string"}}},
    "ItemApproval": {"type": "object", "required": ["version", "decision", "expectedVersion", "reason"], "properties": {"version": {"type": "integer"}, "decision": {"type": "string", "enum": ["approve", "revoke"]}, "expectedVersion": {"type": "integer"}, "reason": {"type": "string"}}},
    "NewsletterApproval": {"type": "object", "required": ["version", "itemRevisions", "reason"], "properties": {"version": {"type": "integer"}, "itemRevisions": {"type": "object", "additionalProperties": {"type": "integer"}}, "locale": {"type": "string"}, "authorizedVariant": {"type": "string"}, "reason": {"type": "string"}}},
    "Rollback": {"type": "object", "required": ["toVersion", "expectedVersion", "reason"], "properties": {"toVersion": {"type": "integer"}, "expectedVersion": {"type": "integer"}, "reason": {"type": "string"}}},
    "ManualPosting": {"type": "object", "required": ["expectedVersion", "reason"], "properties": {"expectedVersion": {"type": "integer"}, "reason": {"type": "string"}, "externalReference": {"type": "string"}}},
    "Deletion": {"type": "object", "required": ["expectedVersion", "reason"], "properties": {"expectedVersion": {"type": "integer"}, "reason": {"type": "string"}}},
    "WatchChange": {"type": "object", "required": ["expectedVersion", "notificationPolicy"], "properties": {"operatorRefs": {"type": "array", "items": {"type": "string"}}, "stationRefs": {"type": "array", "items": {"type": "string"}}, "filters": {"type": "object"}, "notificationPolicy": {"type": "object"}, "expectedVersion": {"type": "integer"}}},
    "CpoSyncRequest": {"type": "object", "required": ["sourceRef", "reason"], "properties": {"sourceRef": {"type": "string"}, "reason": {"type": "string"}}},
    "SourceConfig": {"type": "object", "required": ["expectedVersion", "reason"], "properties": {"enabled": {"type": "boolean"}, "definition": {"type": "object"}, "expectedVersion": {"type": "integer"}, "reason": {"type": "string"}}},
    "ReviewRequest": {"type": "object", "required": ["cpoKeys", "reason"], "properties": {"cpoKeys": {"type": "array", "items": {"type": "string"}, "minItems": 1}, "reason": {"type": "string"}}},
    "CatalogImportRequest": {"type": "object", "required": ["objectRef", "vendor"], "properties": {"objectRef": {"type": "string"}, "vendor": {"type": "string"}, "expectedActiveVersion": {"type": "integer"}}},
    "Reclassification": {"type": "object", "required": ["changes", "expectedVersion", "reason"], "properties": {"changes": {"type": "array", "items": {"type": "object"}}, "expectedVersion": {"type": "integer"}, "reason": {"type": "string"}}},
    "RollbackRequest": {"type": "object", "required": ["expectedVersion", "reason"], "properties": {"expectedVersion": {"type": "integer"}, "reason": {"type": "string"}}},
    "UploadReservationRequest": {"type": "object", "required": ["purpose", "mediaType", "declaredSize", "declaredSha256", "requestHash"], "properties": {"purpose": {"type": "string"}, "mediaType": {"type": "string"}, "declaredSize": {"type": "integer"}, "declaredSha256": {"type": "string"}, "requestHash": {"type": "string"}}},
    "UploadReservation": {"type": "object", "required": ["uploadId", "partSize", "maxParts", "expiresAt"], "properties": {"uploadId": {"type": "string"}, "partSize": {"type": "integer"}, "maxParts": {"type": "integer"}, "expiresAt": {"type": "string", "format": "date-time"}}},
    "PartAuthorizationRequest": {"type": "object", "required": ["partNumber", "contentLength", "sha256"], "properties": {"partNumber": {"type": "integer", "minimum": 1, "maximum": 10000}, "contentLength": {"type": "integer"}, "sha256": {"type": "string"}}},
    "PartAuthorization": {"type": "object", "required": ["url", "expiresAt", "requiredHeaders"], "properties": {"url": {"type": "string", "format": "uri"}, "expiresAt": {"type": "string", "format": "date-time"}, "requiredHeaders": {"type": "object", "additionalProperties": {"type": "string"}}}},
    "UploadCompletion": {"type": "object", "required": ["parts"], "properties": {"parts": {"type": "array", "items": {"type": "object", "required": ["partNumber", "etag"], "properties": {"partNumber": {"type": "integer"}, "etag": {"type": "string"}}}}}},
    "UploadStatus": {"type": "object", "required": ["uploadId", "status"], "properties": {"uploadId": {"type": "string"}, "status": {"type": "string", "enum": ["pending", "completing", "pending_validation", "validating", "validated", "rejected", "expired"]}, "objectRef": {"type": "string"}}},
    "StorageConnectionCreate": {"type": "object", "required": ["model", "displayName"], "properties": {"model": {"type": "string", "enum": ["cross_account_role", "static_key", "s3_compatible", "platform_managed"]}, "displayName": {"type": "string"}, "region": {"type": "string"}, "bucket": {"type": "string"}, "prefix": {"type": "string"}, "endpoint": {"type": "string", "format": "uri"}, "pathStyle": {"type": "boolean"}, "roleArn": {"type": "string"}, "credential": {"type": "object", "description": "Write-once; never returned", "properties": {"accessKeyId": {"type": "string"}, "secret": {"type": "string"}}}}},
    "StorageConnectionAccepted": {"type": "object", "required": ["connectionId", "validationCommandId"], "properties": {"connectionId": {"type": "string"}, "validationCommandId": {"type": "string"}, "templates": {"type": "object"}}},
    "RotationRequest": {"type": "object", "required": ["expectedVersion", "reason"], "properties": {"expectedVersion": {"type": "integer"}, "reason": {"type": "string"}, "credential": {"type": "object"}}},
    "ConnectionTransition": {"type": "object", "required": ["expectedVersion", "reason"], "properties": {"expectedVersion": {"type": "integer"}, "reason": {"type": "string"}}},
    "MediaUploadCreate": {"type": "object", "required": ["connectionId", "fileName", "mediaType", "declaredSize", "declaredSha256"], "properties": {"connectionId": {"type": "string"}, "fileName": {"type": "string"}, "mediaType": {"type": "string"}, "declaredSize": {"type": "integer"}, "declaredSha256": {"type": "string"}}},
    "CapabilityBatchRequest": {"type": "object", "required": ["partNumbers"], "properties": {"partNumbers": {"type": "array", "items": {"type": "integer"}, "maxItems": 100}}},
    "CapabilityBatch": {"type": "object", "required": ["capabilities"], "properties": {"capabilities": {"type": "array", "items": {"$ref": "#/components/schemas/PartAuthorization"}}}},
    "ImportRequest": {"type": "object", "required": ["version", "reason"], "properties": {"version": {"type": "integer"}, "reason": {"type": "string"}}},
    "CorrelationCreate": {"type": "object", "required": ["assetId", "assetVersion", "targetType", "targetId", "relation"], "properties": {"assetId": {"type": "string"}, "assetVersion": {"type": "integer"}, "targetType": {"type": "string", "enum": ["article_revision", "newsletter_document_version", "cpo_snapshot"]}, "targetId": {"type": "string"}, "relation": {"type": "string", "enum": ["source_evidence", "illustration", "cover", "attachment", "citation"]}, "license": {"type": "string"}}},
    "CorrelationDecision": {"type": "object", "required": ["expectedVersion", "reason"], "properties": {"expectedVersion": {"type": "integer"}, "reason": {"type": "string"}, "license": {"type": "string"}}},
    "ReconciliationRequest": {"type": "object", "required": ["connectionId"], "properties": {"connectionId": {"type": "string"}}},
    "PlatformReconciliationRequest": {"type": "object", "required": ["tenantId", "connectionId", "reason"], "properties": {"tenantId": {"$ref": "#/components/schemas/TenantId"}, "connectionId": {"type": "string"}, "reason": {"type": "string"}}},
}


def page_schema(item: str) -> dict:
    return {"type": "object", "required": ["items", "freshness"],
            "properties": {"items": {"type": "array", "items": {"$ref": f"#/components/schemas/{item}"}}, "nextCursor": {"type": "string"}, "freshness": {"$ref": "#/components/schemas/Freshness"}}}


def render_openapi() -> tuple[str, "collections.OrderedDict[str, str]"]:
    """Return (root document text, {file slug: path-item file text})."""
    referenced = set()
    for o in OPS:
        if o["body"]:
            referenced.add(o["body"])
        for schema, _ in o["responses"].values():
            if schema:
                referenced.add(schema)
    schemas = dict(SCHEMAS)
    for name in sorted(referenced):
        if name in schemas:
            continue
        if name.endswith("Page"):
            item = name[:-4]
            schemas[name] = page_schema(item)
            schemas.setdefault(item, {"type": "object", "x-todo": "define in WP-1.3", "additionalProperties": True})
        elif name.endswith("List"):
            schemas[name] = {"type": "object", "required": ["items"], "properties": {"items": {"type": "array", "items": {"type": "object"}}}}
        else:
            schemas[name] = {"type": "object", "x-todo": "define in WP-1.3", "additionalProperties": True}

    paths = collections.OrderedDict()   # path -> path item (full operations)
    path_files = collections.OrderedDict()  # file slug -> OrderedDict(path -> path item)
    for o in OPS:
        slug = path_file(o["ctx"])
        item = paths.setdefault(o["path"], collections.OrderedDict())
        owner = path_files.setdefault(slug, collections.OrderedDict())
        assert not any(o["path"] in other for s, other in path_files.items() if s != slug), \
            f"{o['path']} would be split across two path-item files"
        owner[o["path"]] = item
        params = []
        for name, loc, typ, req, desc in o["params"]:
            schema = {"$ref": "#/components/schemas/TenantId"} if typ == "TenantId" else {"type": {"integer": "integer", "number": "number", "boolean": "boolean"}.get(typ, "string")}
            if typ in ("date-time", "date"):
                schema["format"] = typ
            params.append({"name": name, "in": loc, "required": bool(req) or loc == "path", "description": desc, "schema": schema})
        if o["method"] in ("POST", "PUT", "PATCH") and o["profile"] not in ("SP-BOOT", "SP-PUB", "SP-CALLBACK"):
            params.append({"$ref": "#/components/parameters/IdempotencyKey"})
        responses = collections.OrderedDict()
        for code, (schema, desc) in o["responses"].items():
            entry = {"description": desc}
            if schema:
                entry["content"] = {"application/json": {"schema": {"$ref": f"#/components/schemas/{schema}"}}}
            responses[str(code)] = entry
        responses["default"] = {"$ref": "#/components/responses/Problem"}
        security = {"SP-PUB": [], "SP-CALLBACK": [], "SP-BOOT": [{"cognitoBootstrapToken": ["session:bootstrap"]}],
                    "SP-PA": [{"platformOperatorToken": ["platform:admin"]}], "SP-PD": [{"platformOperatorToken": ["platform:admin"]}],
                    "SP-INT": [{"iamSigV4": []}]}
        if o["profile"] not in security:
            family = o["path"].split("/")[2]
            scope = f"{family}:read" if o["method"] == "GET" else f"{family}:write"
            sec = [{"cognitoBusinessToken": [scope]}]
        else:
            sec = security[o["profile"]]
        operation = collections.OrderedDict()
        operation["operationId"] = o["id"]
        operation["summary"] = o["summary"]
        operation["tags"] = [o["ctx"]]
        operation["x-security-profile"] = o["profile"]
        operation["x-grant"] = o["grant"]
        operation["x-idempotency"] = o["idem"]
        operation["x-deployable"] = o["fn"]
        operation["x-milestone"] = o["ms"]
        operation["x-contracts"] = o["contracts"]
        operation["x-origin"] = o["origin"]
        if params:
            operation["parameters"] = params
        if o["body"]:
            operation["requestBody"] = {"required": True, "content": {"application/json": {"schema": {"$ref": f"#/components/schemas/{o['body']}"}}}}
        operation["responses"] = responses
        operation["security"] = sec
        item[o["method"].lower()] = operation

    doc = collections.OrderedDict()
    doc["openapi"] = "3.1.0"
    doc["info"] = {"title": "Daily EV News target API", "version": "1.0.0-proposed",
                   "description": "Proposed /v1 contract skeleton generated from docs/api/API_CATALOGUE.md. Status: Proposed; no route exists before Gate G0 and its owning work package. Path items live in one file per API family under paths/ and are referenced from this root document; WP-1.3 moves these files to contracts/openapi/ and generates Go types, JSON Schema and golden fixtures from them. Conventions that apply to every operation and are not repeated per path: optional X-Correlation-Id request header echoed with X-Request-Id; 401 (wrong token class or unbound token), 403 (admission denied), 409 (stale version or idempotency conflict) and 429 (tenant reservation or cell ceiling; Retry-After) as application/problem+json; Idempotency-Key required on every command listed with SP-TC, SP-TCX, SP-PA, SP-PD and SP-OU profiles.",
                   "x-status": "Proposed", "x-last-reviewed": "2026-09-07"}
    doc["servers"] = [{"url": "https://{apiHost}/v1", "variables": {"apiHost": {"default": "api.example.com", "description": "Regional API Gateway REST API custom domain per environment"}}}]
    doc["security"] = [{"cognitoBusinessToken": []}]
    doc["x-path-item-files"] = [f"paths/{slug}.yaml" for slug in path_files]
    path_slug = {path: slug for slug, items in path_files.items() for path in items}
    doc["paths"] = collections.OrderedDict(
        (path, {"$ref": f"paths/{path_slug[path]}.yaml#/{path_pointer(path)}"}) for path in paths)
    doc["components"] = collections.OrderedDict([
        ("securitySchemes", collections.OrderedDict([
            ("cognitoBusinessToken", {"type": "http", "scheme": "bearer", "bearerFormat": "JWT",
                                      "description": "Tenant-bound business access token: token_use=access, allowlisted client_id, tenant_id, membership_version, placement, recovery_auth_epoch; route scope <family>:read or <family>:write; DPoP conditional on ADR-0006"}),
            ("cognitoBootstrapToken", {"type": "http", "scheme": "bearer", "bearerFormat": "JWT",
                                       "description": "Bootstrap token class: ActorContext only, identity_recovery_generation; valid on /v1/session routes only"}),
            ("platformOperatorToken", {"type": "http", "scheme": "bearer", "bearerFormat": "JWT",
                                       "description": "Platform-operator client and grant set; MFA and short TTL; explicit target tenant resolved through Tenant Management"}),
            ("iamSigV4", {"type": "apiKey", "in": "header", "name": "Authorization", "description": "AWS SigV4 between deployables; internal only, not exposed at the edge"}),
        ])),
        ("parameters", collections.OrderedDict([
            ("IdempotencyKey", {"name": "Idempotency-Key", "in": "header", "required": True, "description": "UUIDv4 or ULID; scoped to (tenantId, subject, operation); 24 h window", "schema": {"type": "string", "minLength": 26, "maxLength": 36}}),
            ("CorrelationId", {"name": "X-Correlation-Id", "in": "header", "required": False, "description": "Optional client correlation; always echoed with X-Request-Id", "schema": {"type": "string", "maxLength": 64}}),
        ])),
        ("responses", collections.OrderedDict([
            ("Problem", {"description": "Error", "content": {"application/problem+json": {"schema": {"$ref": "#/components/schemas/Problem"}}}}),
            ("Unauthorized", {"description": "Missing, expired, wrong-class or unbound token", "content": {"application/problem+json": {"schema": {"$ref": "#/components/schemas/Problem"}}}}),
            ("Forbidden", {"description": "Admission denied: grant, membership version, lifecycle, epoch, placement or scope mismatch", "content": {"application/problem+json": {"schema": {"$ref": "#/components/schemas/Problem"}}}}),
            ("Throttled", {"description": "Tenant reservation or cell ceiling reached; retry guidance in Retry-After", "content": {"application/problem+json": {"schema": {"$ref": "#/components/schemas/Problem"}}}}),
        ])),
        ("schemas", collections.OrderedDict(sorted(schemas.items()))),
    ])

    class Dumper(yaml.SafeDumper):
        pass

    def represent_odict(dumper, data):
        return dumper.represent_mapping("tag:yaml.org,2002:map", data.items())

    Dumper.add_representer(collections.OrderedDict, represent_odict)

    def dump(data) -> str:
        return yaml.dump(data, Dumper=Dumper, sort_keys=False, allow_unicode=True, width=120, default_flow_style=False)

    header = "# Generated by scripts/api_catalogue/generate.py from the operation inventory; do not edit by hand.\n"
    root = header + dump(doc)
    files = collections.OrderedDict()
    for slug, items in path_files.items():
        groups = sorted({o["ctx"] for o in OPS if path_file(o["ctx"]) == slug})
        note = (f"# Generated by scripts/api_catalogue/generate.py from the operation inventory; do not edit by hand.\n"
                f"# OpenAPI 3.1 path items for: {'; '.join(groups)}.\n"
                f"# Referenced from ../openapi-v1.yaml, which holds info, servers, security schemes and components.\n")
        files[slug] = note + dump(items)
    return root, files


if __name__ == "__main__":
    md = render_markdown()
    open(OUT_MD, "w", encoding="utf-8").write(md)
    root, files = render_openapi()
    outputs = {OUT_YAML: root}
    outputs.update({f"{OUT_PATHS_DIR}/{slug}.yaml": text for slug, text in files.items()})
    os.makedirs(OUT_PATHS_DIR, exist_ok=True)
    for name, text in outputs.items():
        assert not any(line.rstrip(" \t") != line for line in text.splitlines()), f"trailing whitespace in {name}"
        open(name, "w", encoding="utf-8").write(text)
    for stale in sorted(os.listdir(OUT_PATHS_DIR)):
        if stale.endswith(".yaml") and f"{OUT_PATHS_DIR}/{stale}" not in outputs:
            os.remove(f"{OUT_PATHS_DIR}/{stale}")
            print("removed stale path-item file", stale)
    yaml_lines = sum(len(t.splitlines()) for t in outputs.values())
    print(len(OPS), "operations;", len(ROWS), "migration rows;", len(md.splitlines()), "md lines;",
          len(outputs), "yaml files with", yaml_lines, "lines")
