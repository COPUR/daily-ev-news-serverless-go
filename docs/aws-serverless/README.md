# AWS Serverless Architecture Package

Status: Proposed target architecture; no production cutover is authorized

Last reviewed: 2026-09-02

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
| [Diagram catalogue](diagrams/README.md) | Frozen pre-Pool PlantUML/SVG provenance baseline and explicit historical-view limitations; current narrative architecture controls |
| [Pool use-case diagram proposals](diagrams/proposals/pool-use-cases/README.md) | Source-only sequence and domain/state UML for the 14 catalogued Pool use cases; non-evidentiary until renderer ADR review |

The existing [Go repository decision plan](../GO_AWS_SERVERLESS_REPOSITORY_PLAN.md)
remains the decision frame and feasibility gate. This repository records the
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
