# Naming and Guardrails

Status: Repository policy for the pre-G0 architecture baseline

Last reviewed: 2026-09-01

## Canonical identity

| Concept | Canonical value | Rule |
| --- | --- | --- |
| Product label | Daily EV News | Human-facing prose |
| Repository slug | `daily-ev-news-serverless-go` | Lower-kebab-case; product, deployment style, language |
| GitHub repository | `COPUR/daily-ev-news-serverless-go` | Private by default; `main` is the protected default branch |
| Go module | Undecided until Gate G0 | Do not reserve or publish a module identity prematurely |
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
- IDs crossing context boundaries are opaque strings. Storage keys and provider
  identifiers do not leak into domain contracts.

Names must not contain credentials, account numbers, personal data, customer
data, provider tokens, or environment secrets.

## Status and authority language

Use only the package vocabulary: **Current**, **Proposed**, **Conditional**, and
**Deferred**. Before a signed context cutover, MongoDB remains authoritative and
AWS data is shadow or projection evidence. Queues, event buses, caches,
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
migration, or cutover needs an ADR and the reviewers named by the project plan.
Generated output changes require their source change, pinned-tool regeneration,
manifest refresh, CI pass, and CODEOWNER approval in the same pull request.
