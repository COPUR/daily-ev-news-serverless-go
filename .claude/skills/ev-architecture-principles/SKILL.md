---
name: ev-architecture-principles
description: Apply the Daily EV News serverless architecture principles P-01..P-32 (one authority per fact, explicit DataScope, tenant identity only from verified admission, fairness, untrusted bytes, at-least-once with idempotent effects, models advisory, build-once promotion, documentation as verified artifact). Use this whenever you design, review, plan, or implement anything in this repository, write or judge an ADR, answer "is X allowed here", assess a pull request, or the user mentions tenancy, isolation, scope, outbox, publication, recovery, cost, or "principles", even if they do not name a principle ID.
---

# Architecture principles as a working skill

The principles are the compact form of decisions already made across the
package. A reviewer names the rule a change breaks by ID; a designer tests a
new idea against them before it becomes an ADR. Precedence: an accepted ADR
wins over a principle; a principle wins over convenience. A change that
conflicts with a principle needs an ADR that says so, or the principle is
amended in the same pull request. Never resolve a conflict by a waiver in a
comment.

Authoritative source: `docs/aws-serverless/ARCHITECTURE_PRINCIPLES.md`. Read
the relevant section of it when the rationale or the exact implication
matters; the index below is only for orientation. The measurable side lives in
`docs/aws-serverless/NON_FUNCTIONAL_REQUIREMENTS.md`; the practice side in
`docs/aws-serverless/DEVELOPMENT_PLAN.md` (see the `ev-scope-first-go` and
`ev-change-governance` skills).

## How to apply

1. Identify which principles the task touches. Tenancy (P-06..P-10) and
   authority (P-01, P-02) apply to almost every change; list them explicitly.
2. For each, check the concrete implications in the principles document, not
   the one-line summary.
3. State compliance or conflict by ID in your output: in a design, an ADR's
   "Affected requirement, NFR and principle IDs" section, a review comment,
   or the pull-request description.
4. Name the verification that proves it (`archcheck`, `repocheck`, tenant
   isolation fixtures, `verify_artifacts.py`, gate evidence). A principle with
   no verification path is a defect in the proposal, not a formality.
5. If a shortcut is tempting, check the anti-pattern table below first; every
   entry there was considered and refused.

## Index (orientation only)

Authority and change

- P-01 One named authority per fact; queues, buses, projections, caches, logs and model output are never authorities.
- P-02 Strangle by context and cohort; Node/MongoDB stays authoritative until a signed cutover.
- P-03 Evidence over claims; status vocabulary Current / Proposed / Conditional / Deferred used exactly.
- P-04 Decide before you look; thresholds recorded before measurement.
- P-05 Irreversible or authority-changing decisions need an ADR.

Tenancy

- P-06 Scope is explicit everywhere; `DataScope` is `TenantScope(TenantId)` or `PlatformScope`; no null, default, `global`, `public` or fabricated platform tenant.
- P-07 Tenant identity only from verified identity plus Tenant Management admission; never from body, path, query, header, object key, broker payload or model output.
- P-08 Shared infrastructure is not isolation; Tenant A / Tenant B / Platform fixtures at every mapping; a cross-tenant effect is a security incident, never a flake.
- P-09 Fairness is designed: hard admission, reserved usage, tenant-fair queues, quiet-tenant objective.
- P-10 Lifecycle is receipted and fenced; holdings registered before any copy; `TenantId` never reused.

Domain and code structure

- P-11 Bounded contexts own their language, aggregates and facts; cross-context only via port, command or versioned event.
- P-12 Dependencies point inward; domain imports only stdlib and shared kernel; no `utils`/`helpers`/`common`/`models`/`services`.
- P-13 One cohesive job, one deployable, one role; shared code yes, shared roles no.
- P-14 Contracts first, versioned, compatible; major version in names; strict unknown-field policy.

Data and eventing

- P-15 Atomic intent, durable inbox claim, at least once; never claim exactly once.
- P-16 Access patterns before tables; tenant-leading keys; no GSI without its query fixture.
- P-17 Bytes untrusted until validated; exact version and hash; reads through an admission-checking adapter; no presigned read capability.
- P-18 Recovery per data class, rehearsed; restore fences the former writer.

Security

- P-19 Deny by default and prove the denial with policy simulation and real credentials.
- P-20 Secrets never travel; Secrets Manager or KMS envelopes only; exposure means rotation.
- P-21 Irreversible effects are receipted, idempotent, ordered and reconciled; `202` after the atomic commit.
- P-22 Outbound trust is allowlisted and bounded; honest client identity; no redirects.
- P-31 Compliance-first acquisition; `robots.txt`, honest `User-Agent`, no paywall or auth bypass.

AI, runtime, delivery

- P-23 Models are advisory, governed and tenant-local; a bounded model call is never an "agent".
- P-24 Small static binaries, explicit limits, budgets below maxima; `provided.al2023`, `linux/arm64`, `CGO_ENABLED=0`.
- P-25 Observable by construction, private by default; tenant IDs are attributes, never metric dimensions.
- P-26 Cost is a design input; fixed-cost features wait for a measured trigger.
- P-27 Build once, promote hashes, sign everything.
- P-28 Every change is reversible before it ships; expand → migrate → contract.
- P-29 Done means proven; a green pull request is not acceptance.
- P-30 Documentation is a verified artifact; generated output never hand-edited.
- P-32 Local-first verification; `make verify` on a clean clone without cloud credentials.

## Anti-patterns already refused

Sentinel or default tenant (P-06); tenant from path, header, body or object
key (P-07); isolation claimed from a shared role or bucket (P-08); dual-write
or second writer during migration (P-01, P-02); "exactly once" (P-15);
presigned read or generic `PutObject` for untrusted bytes (P-17); generic
receipt router or body-selected schema (P-21); provider or AWS SDK types in
domain packages (P-12); `utils`/`helpers`/`common` packages (P-12);
percentage-complete or date-driven reporting (P-03); thresholds chosen after
results (P-04); model output invoking a mutation or approval (P-23); NAT
gateway, provisioned concurrency or multi-Region "just in case" (P-26);
rebuilding per environment or `$LATEST` as traffic identity (P-27);
hand-edited renders or unpinned renderers (P-30); bypassing `robots.txt`,
paywalls or authentication (P-31, P-22); tests that only pass against a live
cloud account (P-32).

## Language that is rejected in review

"Exactly once", "HTTP API with WAF" (the edge is Regional REST API plus WAF),
"active/active", "deployed" or "production-ready" without evidence, "agent"
for a bounded model call, and any tenant sentinel string. Legacy CPO
`tenantId` is a CPO execution shard, never a SaaS `TenantId`.
