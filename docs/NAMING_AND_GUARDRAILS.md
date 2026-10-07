# Naming and Guardrails

Status: Repository policy for the pre-G0 architecture baseline

Last reviewed: 2026-10-07

## Canonical identity

| Concept | Canonical value | Rule |
| --- | --- | --- |
| Product label | Daily EV News | Human-facing prose |
| Repository slug | `daily-ev-news-serverless-go` | Lower-kebab-case; product, deployment style, language |
| GitHub repository | `COPUR/daily-ev-news-serverless-go` | Private by default; `main` is the protected default branch |
| Go module | `github.com/COPUR/daily-ev-news-serverless-go` | Recorded by ADR-0021 under the owner's pre-G0 implementation exception; private, never published to a proxy or index |
| Lambda runtime | `provided.al2023` | Do not call it “Amazon runtime 2023” |
| Target | `linux/arm64` | Use `arm64` in AWS configuration |
| Lambda ZIP executable | `bootstrap` | Static with `CGO_ENABLED=0` unless an ADR permits otherwise |

Repository creation records an architecture baseline only. It does not satisfy
Gate G0 and does not authorize an AWS account, stack, implementation, migration,
second writer, deployment, or cutover.

## Code and resource names after G0

- Go packages: short lowercase names with no separators; exported identifiers
  use Go conventions.
- Lambda commands and artifact directories: lower-kebab-case, named for a
  bounded capability rather than an HTTP route or implementation detail.
- CloudFormation logical IDs: UpperCamelCase and stable across environments.
- Physical AWS resources: `daily-ev-news-<context>-<capability>-<env>` where the
  service permits it; canonical environments are `dev`, `stage`, and `prod`.
- Put account, Region, owner, data class, cost center, and authority phase in
  tags or configuration rather than inventing ambiguous abbreviations in names.
- API paths: canonical `/v1/...`; aliases are time-bounded migration contracts.
- Commands: lower dot-separated intent names ending in a major version, for
  example `newsletter.build.requested.v1`.
- Integration events: owner-qualified, past-tense facts ending in a major
  version, for example `article.normalized.v1`.
- IDs crossing context boundaries are opaque strings with a named canonical
  grammar where an AWS surface imposes one. Storage keys and provider
  identifiers do not leak into domain contracts.

Names must not contain credentials, account numbers, personal data, customer
data, provider tokens, or environment secrets.

## Tenancy vocabulary

| Concept | Canonical meaning | Guardrail |
| --- | --- | --- |
| `TenantId` | Server-generated immutable non-PII `tnt_` + canonical 26-character uppercase Crockford Base32 ULID; `^tnt_[0-7][0-9A-HJKMNP-TV-Z]{25}$`, exactly 30 ASCII characters | Parse 128 bits and require byte-for-byte parse→re-encode equality/no overflow; reject client-supplied, 8/Z-leading, lowercase/noncanonical, Unicode, whitespace and wrong-length values before reservation, token, key, event, group or Lambda tenant-ID construction |
| `ActorContext` | Verified actor subject, auth client, actor grants and authentication version | Kept separate from target data ownership; operator privilege cannot relabel tenant data |
| `Principal` | Verified subject, session, verification flag and placement at ingress; the system branch is an allowlisted `SystemService` | Async system work has no invented actor/membership; neither principal kind can alter `DataScope`. Grants ride on the admission decision, not the principal, because only Tenant Management can state one (ADR-0022) |
| `TenantContext` | Request/command-local `TenantId`, principal, tenant/authority/placement/entitlement/recovery epochs, target context and `CellId`; actor membership/grants appear only for actor flows | Derived from verified identity/trusted canonical envelope; never global mutable state or a mandatory human subject |
| `DataScope` | Discriminated `TenantScope(TenantId)` or `PlatformScope`, as an opaque struct whose fields are unexported, so the only ways to obtain one are those two constructors and no package outside the shared kernel can add a third alternative | No null/empty/`global` sentinel; the unset value fails closed rather than reading as platform |
| Aggregate id | `<prefix>_` + 22 lower-case Crockford Base32 characters, for example `art_`, `ard_`, `mca_`, `src_`, `drn_`, `dcl_`, `nws_`, `run_`, `imp_`, `prd_`; stated by `sharedkernel.ValidateOpaqueId` | Opaque and server-generated; never a name, address, account number or storage key. Distinct from the uppercase `TenantId` grammar above, and both alphabets exclude the ambiguous glyphs so no identifier can be mistranscribed into another (ADR-0022) |
| `TenantMembership` | Subject-to-tenant authorization with a monotonic version | Authentication alone is not membership |
| `TenantPlacement` | Platform-owned cell/silo location plus epoch/fence | `cell_id` cannot grant business access |
| `ScopeAuthorityFence` | Context-local accepted `(DataScope, context, authority epoch)` | Facts qualify producer authority; commands qualify target authority |
| Pool | Default proposed model: tenants share a bounded environment cell | Shared resource is not proof of isolation |
| Silo | Conditional dedicated placement using the same code/contracts | Requires measured trigger, ADR, fenced migration and rollback |

Pooled physical AWS names do not include a tenant name or ID. Tags/configuration
identify cell and environment; scoped records identify the tenant. Use
`AwsAccountId`, `PublisherConnectionId`, `CpoOperatorId`, `ActorSubjectId`, and
`TenantId` for their distinct concepts.

The current CPO snapshot's `tenantId`, `CpoPricingTenantOrchestrator`, and
`/pipeline/tenants/run` mean CPO/source work partitioning, not a subscribing SaaS
tenant. Target code and documents use `CpoExecutionShardId` and
`CpoSourceBatchOrchestrator`; migration must not copy the legacy value into
`TenantId`.

## Bounded-context vocabulary

Canonical prose names and their permitted Go/package or deployable prefixes are:

| Canonical context | Code/deployable shorthand |
| --- | --- |
| Acquisition | `acquisition`, `source-*` |
| Content and editorial | `content` |
| Duplicate resolution | `dedup` |
| Publishing | `publishing`, `publication-*` |
| Newsletter | `newsletter` |
| CPO intelligence | `cpointelligence`, `cpo-*` |
| Product catalog | `catalog` |
| Workflow operations | `workflowops`, `workflow-*`, `operations-*` |
| Tenant Management | `tenantmanagement`, `tenant-*` |
| Recovery Safety Evidence | `recoverysafety`, `tenant-safety-recovery-*` |

Architecture context maps use canonical prose names. Aggregate/contract/BOM
tables may use the listed shorthand only where the column clearly denotes code
or a compact owner label; no second bounded context is implied.

`recovery-safety` is the canonical integration authority/context key and
`targetControlPlaneId`; it is not a workload `CellId`. Every safety route has an
immutable tuple `(intentClass, sourceContext, sourceAction, laneVersion)` and a
canonical `SafetyLaneId`: `sln-` plus lowercase unpadded Base32 of the first
20 bytes of SHA-256 over the canonical length-prefixed tuple. Q-30 is
`tenant-safety-intent-<SafetyLaneId>` and Q-31 is
`tenant-safety-receipt-<SafetyLaneId>` (plus `.fifo` where required); the ORG-11
writer is `safety-evidence-writer-<SafetyLaneId>`. These remain within Lambda/SQS
name limits, while tags/configuration retain the full readable tuple. Exact queue
ARN and deployed lane manifest select producer/schema/continuation before body
parsing; self-asserted class/context/action fields never select authority. Never
create a generic receipt router. Publication FIFO ordering
uses `pub_` plus uppercase Base32 SHA-256 over the canonical length-prefixed
TenantId/channel/publisher-connection tuple, never raw concatenation.

HTTP-origin safety handoff uses `safety-intent-outbox-<source>-<action>` for the
separately permissioned DATA-21 table family and
`safety-intent-outbox-{dispatcher|reconciler}-<source>-<action>` for its exact
deployments. One deployment binds one table/stream or overdue index and one Q-30
ARN; it is never shortened to generic `safety-*` or merged with semantic outbox.
For durable SQS-origin safety work, the pre-receipt deployable is named
`<capability>-safety-intent-producer`; the separately permissioned Q-31 worker is
`<capability>-safety-continuation-<action>`. BOM suffixes `A`/`B` denote that IAM
split and are not aliases for one function. The durable approved-publication
adapter is `publication-command-router`; it consumes exact Q-32, has no table,
and is neither the delivery worker nor a generic event router.

Generic capabilities use these canonical names but are not business bounded
contexts: Identity and administration (`identity-*`, `session-*`), Event delivery
(`outbox-*`, `safety-intent-outbox-*`, `projection-*`, `replay-*`), Model gateway (`llm-*`, `model-*`),
Read model (`query-*`) and Observability (`telemetry-*`).

## Status and authority language

For architecture authority/deployment disposition, use only the package
vocabulary: **Current**, **Proposed**, **Conditional**, and **Deferred**. The
requirements evidence register has a separate lifecycle and may use **Designed**
and **Decision pending** exactly as defined in that register; those terms never
claim deployment or authority. Before a signed tenant/platform scope cohort and context cutover,
MongoDB remains authoritative for that binding and AWS data is shadow or
projection evidence. Queues, event buses, caches,
projections, telemetry, and model outputs are never business authorities.

Avoid these misleading or unsafe claims:

- “deployed”, “live”, “production-ready”, or “migrated” without evidence;
- “exactly once” for distributed delivery—use at least once plus idempotency;
- API Gateway HTTP API with direct AWS WAF association;
- active/active or dual-writer authority in the initial architecture;
- APK certificate, dummy certificate, client impersonation, TLS/WAF bypass, or
  any attempt to evade upstream access policy;
- “uncensored” as a trust or safety mode; provider output remains untrusted;
- “agent” for deterministic workers, schedulers, routers, or bounded model calls.

Prefer primary/replica, allow/deny, leader/follower, source/target, and `main`
over legacy exclusionary control terminology.

## AI and MCP boundary

Model calls use one governed model-gateway port. Adapters may target Bedrock,
approved hosted providers, or a local development endpoint, but domain and
application packages never import provider SDKs. Required controls are:

- task and model allowlists;
- strict input/output schemas and prompt-injection treatment for untrusted text;
- DLP/redaction before egress and data-minimized evidence;
- token, time, call, and spend ceilings with bounded retries;
- no shell, browser, filesystem, secret, AWS, migration, catalog, publishing, or
  administrative mutation authority;
- deterministic post-validation and human approval for irreversible actions.

Stateful MCP sampling/progress remains a separately approved companion-runtime
decision. Stateless HTTP must not be described as supporting sampling, progress,
subscriptions, or server-to-client requests.

## Change gates

Any change to repository identity, runtime, Region, account topology, edge/API
type, identity, data authority, event semantics, model authority, recovery,
migration, tenant placement/isolation, or cutover needs an ADR and the reviewers
named by the project plan.
Generated output changes require their source change, pinned-tool regeneration,
manifest refresh, CI pass, and CODEOWNER approval in the same pull request.
