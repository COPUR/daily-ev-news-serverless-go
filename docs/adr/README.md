# Architecture Decision Records

Status: Decision index for the pre-G0 architecture baseline; every record here
is `Proposed` until the named gate ratifies it, or until the owner accepts it
explicitly and the record's "Ratified at" section says when and what the
acceptance covers

Last reviewed: 2026-10-10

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
0027 and 0028 record Workflow operations and Product catalog, 0029 records the
local development principal source, 0030 records the environment promotion and
branch model, 0031 and 0032 record the general-purpose news positioning
with the tenant persona and the CPO intelligence extraction, and 0033 records
the shared transport admission ports, the per-context operator surfaces and
the local operator console, 0034 records article audio readings, the
first model call in the package, accepted by the owner, and 0035 records
feed entry normalization in Content and the language a source declares,
and 0037 retrospectively records the CPO intelligence context's design as
coded (0036 is held by an unmerged branch).
Numbers are allocated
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
| 0001 | Workload evidence and compute choice (Node, Lambda ZIP, Fargate) | Proposed | G0 | [ADR-0001](ADR-0001-workload-evidence-and-compute-choice.md) |
| 0002 | Bounded-context extraction order and data ownership | Proposed | G0, M8 order | [ADR-0002](ADR-0002-bounded-context-extraction-order-and-data-ownership.md) |
| 0003 | DynamoDB keys, indexes, consistency, retention, restore per context | Proposed | WP-2.1 | [ADR-0003](ADR-0003-dynamodb-keys-indexes-consistency-and-retention.md) |
| 0004 | Integration event envelope, outbox/inbox, ordering, replay, schema policy | Proposed | WP-2.2 | [ADR-0004](ADR-0004-integration-event-envelope-outbox-and-inbox.md) |
| 0005 | S3 classification, lifecycle, deletion, audit retention | Proposed | WP-2.1 | [ADR-0005](ADR-0005-s3-classification-lifecycle-and-audit-retention.md) |
| 0006 | Regional REST API/WAF, authentication/authorization, passkeys, data classification; identity-provider and token-binding continuity with the current SPA | Proposed | WP-2.5 | [ADR-0006](ADR-0006-edge-identity-authorization-and-token-binding.md) |
| 0007 | Model-provider routing, DLP, quality, fallback, budgets | Proposed | WP-5.4 | [ADR-0007](ADR-0007-model-provider-routing-dlp-and-budgets.md) |
| 0008 | CI identity, artifact signing/provenance, environments, canary, rollback | Proposed | WP-1.4, WP-2.8 | [ADR-0008](ADR-0008-ci-identity-artifact-provenance-and-promotion.md) |
| 0009 | Network/VPC/egress and external-source compliance | Proposed | WP-3.1 | [ADR-0009](ADR-0009-network-egress-and-external-source-compliance.md) |
| 0010 | One-active-writer R0A plus production R0B (ORG-11, backup, safety receipts, SEC-33) | Proposed | WP-2.7 | [ADR-0010](ADR-0010-one-active-writer-and-recovery-safety-evidence.md) |
| 0011 | Runtime lifecycle replacement before `provided.al2023` retirement | Proposed | WP-1.1 | [ADR-0011](ADR-0011-runtime-lifecycle-replacement.md) |
| 0012 | Pool isolation: identity/membership, `DataScope`, keys/GSIs/S3/cache, epochs, admission/fairness, telemetry, platform separation | Proposed | WP-1.2, WP-2.1 | [ADR-0012](ADR-0012-pool-isolation.md) |
| 0013 | Tenant lifecycle, offboarding/erasure, restore, cell sizing, pool-to-cell/silo placement | Proposed | WP-2.5A | [ADR-0013](ADR-0013-tenant-lifecycle-offboarding-and-placement.md) |
| 0014 | HTTP safety handoff and receipt lifecycle (DATA-21, SafetyLaneId Q-30/31) | Proposed | WP-2.2 | [ADR-0014](ADR-0014-http-safety-handoff-and-receipt-lifecycle.md) |
| 0015 | EventBridge delivery: SEC-34 keys, exact-rule policies, durable Q-32 | Proposed | WP-2.3 | [ADR-0015](ADR-0015-eventbridge-delivery.md) |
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
| 0029 | Local development principal source: a third, development-only credential class, off unless named exactly, that establishes a subject and confers no authority | Proposed | WP-5.1 | [ADR-0029](ADR-0029-local-development-principal-source.md) |
| 0030 | Environments are promotion targets selected by release ID, not long-lived branches; `main` stays the only long-lived branch and nothing promotes before G0 | Proposed | WP-0.4 | [ADR-0030](ADR-0030-environment-promotion-and-branch-model.md) |
| 0031 | General-purpose news positioning and the tenant persona: an editorial remit owned by Content, a persona that is a projection owning nothing, and templates copied rather than bound | Proposed | WP-5.2 | [ADR-0031](ADR-0031-general-purpose-news-and-tenant-persona.md) |
| 0032 | CPO and EPDK intelligence extraction to a separate product: the seam, the phases and the decisions that remain the owner's | Proposed | WP-3.1, WP-3.2 | [ADR-0032](ADR-0032-cpo-intelligence-extraction.md) |
| 0033 | Operator surfaces and the local console: transport admission ports shared in `internal/platform/httpauth`, an inbound adapter and a derived surface document per context, and a developer-harness console at `test/localconsole` that acts only through the routes | Proposed | WP-1.6, G1 candidate evidence | [ADR-0033](ADR-0033-operator-surfaces-and-the-local-console.md) |
| 0034 | Article audio readings: a second Content aggregate bound to an approved revision, one `SpeechSynthesizer` port with a development-only loopback adapter, the model's rendering as a proposal only a named person accepts, redacted evidence and bounded failure | Accepted (owner, 2026-10-07; code Proposed under the G0 exception) | WP-1.6, WP-5.1; provider seam WP-5.4 | [ADR-0034](ADR-0034-article-audio-readings.md) |
| 0035 | Feed entry normalization: Content's raw item adapter translates an RSS item or Atom entry after the hash check, the stored bytes are never rewritten, and a source declares the language it publishes in, snapshotted by the run and carried as an additive `locale` on EVT-ACQ-001 | Proposed | WP-1.6; NEWS-009 | [ADR-0035](ADR-0035-feed-entry-normalization-and-source-language.md) |
| 0037 | CPO intelligence context design, recorded retrospectively as coded: immutable platform-scope station, tariff and operator snapshots with provenance and n+1 corrections, a tenant watch overlay read under the `TenantContext` and joined in memory per request, a harness-only platform route family, and a read-only EPDK anti-corruption adapter; 0036 is held by an unmerged branch (R-25) | Proposed | WP-3.1, WP-3.2 | [ADR-0037](ADR-0037-cpo-intelligence-context-design.md) |

`Not yet recorded` means the decision is required by the register and its
context already exists in the package documents, but no record has been
authored. Authoring those records is WP-0.4 work. An index row is never
evidence that a decision was accepted.
