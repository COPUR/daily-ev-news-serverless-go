# AWS Serverless Architecture Package

Status: Proposed target architecture; no production cutover is authorized

Last reviewed: 2026-10-07

This package defines the decision-ready blueprint for a separate Go-native AWS
serverless repository. It is not implementation-ready until Gate G0 resolves the
named workload, ADR, Region, cost, recovery, and first-context decisions. It
complements the current Node.js/MongoDB runtime;
it does not make the proposed AWS stack authoritative or authorize a second
writer. Migration remains context-by-context and requires the gates in the
project plan.

## Document set

| Document | Purpose |
| --- | --- |
| [Solution architecture](SOLUTION_ARCHITECTURE.md) | End-to-end logical, physical, deployment, data-flow, network, AI, security, and recovery design |
| [Pool multi-tenant architecture](POOL_MULTI_TENANT_ARCHITECTURE.md) | Normative tenant identity, scope, pooled data/event/cache isolation, fairness, lifecycle, recovery, and pool-to-silo design |
| [Bill of materials](BILL_OF_MATERIALS.md) | AWS resources, functions, data stores, queues, identities, software, CI tooling, telemetry, and cost inputs |
| [Domain and integration architecture](DOMAIN_AND_INTEGRATION_ARCHITECTURE.md) | Refined DDD context map, aggregates, invariants, ports, contracts, data ownership, and deployable mapping |
| [CI/CD architecture](CI_CD_ARCHITECTURE.md) | Build-once supply chain, OIDC, environments, immutable promotion, canary, rollback, and evidence gates |
| [Security, reliability, and operations](SECURITY_RELIABILITY_OPERATIONS.md) | Threat controls, failure behavior, SLOs, alarms, backup, restore, incident, and cost guardrails |
| [Implementation project plan](IMPLEMENTATION_PROJECT_PLAN.md) | Work breakdown, sequencing, dependencies, roles, risks, migration, acceptance, and exit gates |
| [Requirements traceability](REQUIREMENTS_TRACEABILITY.md) | Objective-to-artifact and requirement-to-verification coverage |
| [Architecture principles](ARCHITECTURE_PRINCIPLES.md) | Principle set P-01..P-32 with rationale, reviewer implications, verification mapping and rejected anti-patterns |
| [Non-functional requirements](NON_FUNCTIONAL_REQUIREMENTS.md) | Quality-attribute register (NFR-<AREA>-nnn), thresholds to record before measurement, and the NFR-to-gate matrix |
| [Development plan](DEVELOPMENT_PLAN.md) | Repository and module plan, branching and review, environments and promotion, test strategy, quality gates, Go-on-Lambda coding standards, definitions of ready and done |
| [Implementation roadmap](IMPLEMENTATION_ROADMAP.md) | Reconciliation of the extension documents against the Pool baseline, critical path and overlaps, M7A, decision register, gate evidence summary and the start-now backlog |
| [Media and Document Storage architecture](MEDIA_AND_DOCUMENT_STORAGE_ARCHITECTURE.md) | Proposed tenant-scoped Media and Documents context (revision 2): storage models, credential design, upload and validation flows, correlation, Viewer and Manager, activation plan |
| [Package review log](PACKAGE_REVIEW_LOG.md) | Running record of package reviews and refactors with findings, actions and open items |
| [Tenant access implementation plan](TENANT_ACCESS_IMPLEMENTATION_PLAN.md) | Route-to-operation matrix for every current capability by target access class (tenant-member, platform reference, platform administration, bootstrap, system, public), grant register and slice sequence |
| [Invariants and boundaries](INVARIANTS_AND_BOUNDARIES.md) | Where each business and tenancy invariant is enforced and which test proves it, and which boundaries are checked at build time versus runtime |
| [Operator surfaces](operator-surfaces/README.md) | Per-context operator surfaces derived from code under ADR-0033 decision 3: transition tables, routes, refusal sets, actors and screens, indexed in pipeline order |
| [Local development](../LOCAL_DEVELOPMENT.md) | Running the whole pipeline on one machine through the local operator console: `make run-local`, the business story through the pages, the harness-only Relay stage, what runs in memory and what cannot run before G0 |
| [Target API catalogue](../api/API_CATALOGUE.md) | Proposed `/v1` operation inventory with signatures, security profiles, boundaries, current-route dispositions (WP-0.1 seed), delivery alignment and the generated OpenAPI skeleton; lives under `docs/api/` until WP-1.3 creates `contracts/` |
| [Diagram catalogue](diagrams/README.md) | Frozen pre-Pool PlantUML/SVG provenance baseline and explicit historical-view limitations; current narrative architecture controls |

The existing [Go repository decision plan](../GO_AWS_SERVERLESS_REPOSITORY_PLAN.md)
remains the decision frame and feasibility gate. Decision records live in
[docs/adr](../adr/README.md) and gate evidence records in
[docs/gates](../gates/README.md); G0 is [not held](../gates/G0.md). This repository records the
pre-G0 solution package only; adding implementation scaffolding or provisioning
AWS still requires Gate G0 approval.

## Architecture status vocabulary

- **Current:** implemented and authoritative in the Node.js/MongoDB repository.
- **Proposed:** specified here but not provisioned.
- **Conditional:** provision only when the stated workload, compliance, or
  availability trigger is measured and approved.
- **Deferred:** intentionally excluded from the first serverless release.

No proposed diagram, BOM row, or project-plan task is evidence that an AWS
resource already exists.

## Authority by migration phase

| Phase | Authority |
| --- | --- |
| Before any cutover | Node.js/MongoDB is the sole business authority |
| Go shadow/read pilot | AWS shadow tables and projections are non-authoritative evidence |
| One tenant/platform cohort and context cut over | AWS is authoritative only for that named scope cohort and context; Node remains authoritative for every other binding |
| Migration complete | AWS becomes the full business authority only after every approved tenant/platform cohort and context passes its signed cutover gate |

## Canonical decisions

- Go native executables on Lambda `provided.al2023`, compiled for `linux/arm64`.
- Static ZIP packages named `bootstrap`; `CGO_ENABLED=0` unless an ADR approves
  an Amazon Linux 2023-compatible native dependency.
- Regional API Gateway REST API plus AWS WAF for the production synchronous
  surface; asynchronous commands return `202` and expose a status resource.
- After a tenant/platform scope cohort and context-specific cutover, only that
  binding's DynamoDB/S3 state becomes authoritative. EventBridge, SQS,
  projections, caches, logs, traces, and model output are never authorities.
- Aggregate state and outbox intent commit atomically; every mutating consumer
  uses a durable inbox claim. Delivery is at least once.
- Models are advisory. Deterministic validation and human approval protect
  external publication and other irreversible actions.
- GitHub Actions uses AWS OIDC, builds once, signs and retains immutable
  artifacts, and promotes the same hashes through protected environments.
- Initial production is single-Region and single-writer. Multi-Region
  active/active is not claimed.
- Pool is the default proposed SaaS isolation model: one shared cell per
  environment initially, with tenant-scoped identity, ports, keys, objects,
  contracts, queues, model work, usage, quotas, and evidence. Platform reference
  facts use a distinct scope.
- Another pooled cell or a Silo is Conditional on measured skew, tenant impact,
  residency, key ownership, or recovery needs and uses a fenced placement epoch,
  the same contracts, and the same immutable release artifacts.

## Review and approval sequence

1. Approve workload and tenant-skew distributions, data/scope classification,
   Region, account/cell, tenant-impact SLO, RPO/RTO, cost-allocation, isolation,
   lifecycle, and pool-to-silo trigger assumptions.
2. Accept the required ADRs and the first bounded context selected for shadowing.
3. After Gate G0, add the approved Go scaffold and create the AWS sandbox through
   the implementation plan.
4. Prove architecture, security, resilience, cost, and rollback gates using
   production-shaped fixtures.
5. Authorize one tenant/platform scope cohort and context cutover only after
   signed reconciliation. The current system remains authoritative for all
   other bindings until their explicit decisions.
