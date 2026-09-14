# Architecture Decision Records

Status: Decision index for the pre-G0 architecture baseline; every record here
is `Proposed` until the named gate ratifies it

Last reviewed: 2026-09-07

Records live in this directory as `ADR-NNNN-<lower-kebab-slug>.md`, created
from [template.md](template.md). Numbers follow the required-ADR register in
the [Go repository decision plan](../GO_AWS_SERVERLESS_REPOSITORY_PLAN.md)
and the [Implementation roadmap](../aws-serverless/IMPLEMENTATION_ROADMAP.md)
decision register: 0001–0015 are the package's required decisions, 0016–0019
are the Media and Documents decisions, 0020 is the renderer-container
decision owned by the architecture owner inside WP-0.4, 0021 records the
module identity and the owner's pre-G0 implementation exception, and
0022-0025 record the Content and Editorial, Acquisition, Duplicate
resolution and Newsletter contexts, 0026 records the seams between them, and
0027 and 0028 record Workflow operations and Product catalog. Numbers are
allocated
from `main` after rebasing; two open branches never claim the same number
(roadmap risk R-25).

This repository's ADR sequence is independent of the current platform's
(`COPUR/daily-ev-news-agent`). A cross-repository reference always names the
repository, for example "serverless ADR-0012 Pool isolation".

Allowed status values: `Proposed`, `Accepted`, `Superseded by ADR-NNNN`,
`Rejected`. `scripts/verify_artifacts.py` checks that every record in this
directory has a valid status and date, a unique number, the template's
sections, and a row in the index below.

## Index

| ADR | Decision | Status | Needed by | Record |
| --- | --- | --- | --- | --- |
| 0001 | Workload evidence and compute choice (Node, Lambda ZIP, Fargate) | Not yet recorded | G0 | WP-0.4 |
| 0002 | Bounded-context extraction order and data ownership | Not yet recorded | G0, M8 order | WP-0.4 |
| 0003 | DynamoDB keys, indexes, consistency, retention, restore per context | Not yet recorded | WP-2.1 | WP-0.4 |
| 0004 | Integration event envelope, outbox/inbox, ordering, replay, schema policy | Not yet recorded | WP-2.2 | WP-0.4 |
| 0005 | S3 classification, lifecycle, deletion, audit retention | Not yet recorded | WP-2.1 | WP-0.4 |
| 0006 | Regional REST API/WAF, authentication/authorization, passkeys, data classification; identity-provider and token-binding continuity with the current SPA | Not yet recorded | WP-2.5 | WP-0.4 |
| 0007 | Model-provider routing, DLP, quality, fallback, budgets | Not yet recorded | WP-5.4 | WP-0.4 |
| 0008 | CI identity, artifact signing/provenance, environments, canary, rollback | Not yet recorded | WP-1.4, WP-2.8 | WP-0.4 |
| 0009 | Network/VPC/egress and external-source compliance | Not yet recorded | WP-3.1 | WP-0.4 |
| 0010 | One-active-writer R0A plus production R0B (ORG-11, backup, safety receipts, SEC-33) | Not yet recorded | WP-2.7 | WP-0.4 |
| 0011 | Runtime lifecycle replacement before `provided.al2023` retirement | Not yet recorded | WP-1.1 | WP-0.4 |
| 0012 | Pool isolation: identity/membership, `DataScope`, keys/GSIs/S3/cache, epochs, admission/fairness, telemetry, platform separation | Not yet recorded | WP-1.2, WP-2.1 | WP-0.4 |
| 0013 | Tenant lifecycle, offboarding/erasure, restore, cell sizing, pool-to-cell/silo placement | Not yet recorded | WP-2.5A | WP-0.4 |
| 0014 | HTTP safety handoff and receipt lifecycle (DATA-21, SafetyLaneId Q-30/31) | Not yet recorded | WP-2.2 | WP-0.4 |
| 0015 | EventBridge delivery: SEC-34 keys, exact-rule policies, durable Q-32 | Not yet recorded | WP-2.3 | WP-0.4 |
| 0016 | Tenant storage credential policy | Proposed | WP-7A.0 (reviewed at WP-0.4) | [ADR-0016](ADR-0016-tenant-storage-credential-policy.md) |
| 0017 | Tenant-owned storage validation and read path | Proposed | WP-7A.0 (reviewed at WP-0.4) | [ADR-0017](ADR-0017-tenant-owned-storage-validation-and-read-path.md) |
| 0018 | S3-compatible provider allowlist and probe minimums | Proposed | WP-7A.1 in production | [ADR-0018](ADR-0018-s3-compatible-provider-allowlist.md) |
| 0019 | Public media delivery to readers | Proposed (Deferred capability) | Deferred | [ADR-0019](ADR-0019-public-media-delivery.md) |
| 0020 | Renderer container pinned by immutable JRE/Graphviz/font image digest | Proposed | WP-0.7, PR #2 promotion | [ADR-0020](ADR-0020-renderer-container.md) |
| 0021 | Go module identity and pre-G0 implementation start under a recorded owner exception | Proposed | WP-1.1 | [ADR-0021](ADR-0021-go-module-identity-and-pre-g0-implementation-start.md) |
| 0022 | Content and Editorial vertical slice: editorial lifecycle, context-local events, route shape, the Media port and the identifier grammars | Proposed | WP-5.1 | [ADR-0022](ADR-0022-content-editorial-vertical-slice.md) |
| 0023 | Acquisition context: compliance-first collection, expiring robots decisions, version-bound subscriptions and a batch limit fixed at acceptance | Proposed | WP-4.1 | [ADR-0023](ADR-0023-acquisition-context.md) |
| 0024 | Duplicate resolution: deterministic clustering, a measured similarity threshold, and where a model may not decide | Proposed | WP-5.3 | [ADR-0024](ADR-0024-duplicate-resolution-context.md) |
| 0025 | Newsletter: immutable versions, an approval bound to exact bytes and revisions, and drafting separated from approving | Proposed | WP-6.1 | [ADR-0025](ADR-0025-newsletter-context.md) |
| 0026 | The pipeline seams: article origin, idempotent normalization, fact-driven projections, and the archcheck defect this uncovered | Proposed | WP-4.x, WP-5.3 | [ADR-0026](ADR-0026-pipeline-seams.md) |
| 0027 | Workflow operations: caller-supplied idempotency, monotonic stages, a bounded retry that ends the run, and recovery as its own grant | Proposed | WP-2.4 | [ADR-0027](ADR-0027-workflow-operations-context.md) |
| 0028 | Product catalog: hash-keyed idempotent imports, validation before an atomic pointer switch, frozen rollback targets and governed migrations | Proposed | WP-7.2 | [ADR-0028](ADR-0028-product-catalog-context.md) |

`Not yet recorded` means the decision is required by the register and its
context already exists in the package documents, but no record has been
authored. Authoring those records is WP-0.4 work. An index row is never
evidence that a decision was accepted.
