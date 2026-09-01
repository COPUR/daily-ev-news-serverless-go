# Go-Native AWS Serverless Solution Architecture

Status: Proposed target; implementation requires the approved project gates

Last reviewed: 2026-09-01

## 1. Executive decision

The target is an AWS-native, event-driven backend written in Go and deployed as
small static `linux/arm64` binaries on AWS Lambda's `provided.al2023` OS-only
runtime. The production edge uses Regional API Gateway REST API with AWS WAF.
AWS SAM and CloudFormation define every environment. A separately built
dashboard is delivered by CloudFront and S3; the new backend repository remains
Go-native and owns only API, contracts, infrastructure, migrations, and
operations code.

The system uses synchronous HTTP only for bounded commands and queries. Long
operations are accepted durably, return `202`, and continue through Step
Functions, EventBridge, and SQS. Context-owned DynamoDB tables and versioned S3
objects become authoritative only after their context's explicit cutover. The
transactional outbox and durable consumer inbox make at-least-once delivery safe;
no component claims exactly-once delivery.

![AWS serverless container architecture](diagrams/rendered/AwsServerlessContainers.svg)

## 2. Scope and quality attributes

### In scope

- Source acquisition, normalization, content/editorial processing,
  deduplication, newsletters, governed publication, CPO intelligence, catalog,
  workflow operations, and read projections.
- EPDK and other source integrations through explicit anti-corruption adapters.
- Provider-neutral AI tasks for localization, translation, homologation,
  newsletter refinement, and governed proposals.
- Browser/API authentication, passkeys, operator authorization, progress,
  auditability, observability, backup, restore, and delivery automation.
- A strangler migration from the current Node.js/MongoDB authority.

### Out of scope for the first release

- Multi-Region active/active writes, DynamoDB global tables, a global event bus,
  or an untested automatic regional failover.
- EKS, MSK, ElastiCache, OpenSearch, Aurora, DAX, or a permanent GPU fleet without
  a measured activation threshold.
- A Lambda per route, one cross-domain monolithic Lambda, or API Gateway direct
  mutations to DynamoDB.
- Chromium/browser acquisition in Lambda. If feed/API/HTTP extraction is
  insufficient, a separately approved Fargate task becomes an adapter.
- Stateful MCP Streamable HTTP. Its bidirectional session, sampling, logging,
  and progress requirements need an App Runner/Fargate companion or a local
  STDIO operator adapter, not a stateless Lambda substitution.
- Reliance on a LAN model endpoint from AWS. LM Studio/Qwen remains a local
  development adapter only.

### Initial measurable objectives

These are design hypotheses that Phase 0 must confirm or revise.

| Attribute | Initial objective | Evidence before production |
| --- | --- | --- |
| API availability | 99.5% rolling 30 days | Synthetic checks and error-budget report |
| Query latency | p95 below 2 seconds | Production-shaped load test |
| Async command acceptance | p95 below 500 ms | API and transaction traces |
| Pipeline outcome | 99% reaches completed or explicit failed state within 15 minutes | Step/run ledger and queue-age test |
| Outbox freshness | p95 pending age below 60 seconds; oldest below 5 minutes | Failure/recovery drill |
| Progress freshness | p95 notification lag below 5 seconds when WebSocket is enabled | Reconnect and load test |
| Duplicate irreversible publication | Zero | Duplicate, timeout, and reconciliation tests |
| Recovery | RPO/RTO proposed per data class, not promised globally | Isolated restore and signed reconciliation |

## 3. Assumptions and decision inputs

- The first deployment is one AWS Region selected by data-residency, service
  availability, latency, and price. `us-east-1` is only the pricing baseline in
  this package; it is not an implicit production Region decision.
- Development, staging, and production are isolated AWS accounts. A management
  account and security/log-archive account are recommended when AWS Organizations
  is available.
- Work is bursty and low-to-moderate volume. On-demand capacity is the starting
  point; provisioned capacity is evidence-driven.
- Article bodies, raw pages, reports, evidence, and other large blobs go to S3.
  DynamoDB stores aggregate state, indexes, small contracts, and typed S3
  references.
- X/newsletter publication remains human-authorized. Models can create proposals
  but cannot approve, publish, rotate secrets, deploy, or migrate.
- EPDK access remains read-only, TLS-validated, host/path/method allowlisted, and
  subject to EPDK authorization. No APK identity or WAF bypass is used.

## 4. Account, Region, and environment topology

![AWS deployment topology](diagrams/rendered/AwsServerlessDeployment.svg)

| Account | Purpose | Production access |
| --- | --- | --- |
| Management | AWS Organizations, billing, SCPs, account vending | No application workloads |
| Security/log archive | Organization CloudTrail, Config aggregation, security findings, immutable audit copies | Security role only |
| Development | Ephemeral and shared development stacks with synthetic data | Engineering OIDC role, no production trust |
| Staging | Production-shaped release and recovery rehearsal | Protected deploy role, minimized data |
| Production | Customer-facing APIs, workflows, cut-over context authorities, backups | Protected deploy and break-glass roles |

Each workload account has separate KMS keys, Cognito resources, event bus,
tables, buckets, queues, functions, logs, alarms, budgets, and deployment roles.
There is no cross-environment data plane. Artifact promotion crosses accounts by
an allowlisted content-addressed release bucket and signature policy, not by
rebuilding.

The initial Region is single-writer. A second Region may receive encrypted
artifacts, infrastructure templates, selected S3 replicas, and backup copies.
Restoration is an operator-controlled runbook until a regional failover ADR and
drill prove otherwise.

## 5. Logical architecture

### 5.1 Edge and experience

- Route 53 and ACM provide DNS and certificates.
- CloudFront delivers immutable dashboard assets from a private S3 origin using
  origin access control. WAF applies managed baselines, explicit rate limits,
  request-size rules, and tested false-positive exceptions.
- Regional API Gateway REST API exposes `/v1`. AWS WAF associates with the API
  stage; the API custom domain uses TLS and exact CORS allowlists.
- API Gateway WebSocket API is conditional. It sends sanitized progress only;
  polling `GET /v1/runs/{id}` always remains available.
- Cognito User Pools issue JWTs and support WebAuthn/passkey sign-in on the
  Essentials or Plus feature plan selected at G0. Route scopes are checked by
  API Gateway and business permissions are rechecked in the application service.
  Authentication never substitutes for authorization.

### 5.2 Synchronous application plane

| Lambda | Boundary | Permitted authority |
| --- | --- | --- |
| `query-api` | Dashboard/search/detail read models | Read-only projection table and safe S3 views |
| `source-api` | Source commands and policies | Acquisition table only |
| `content-api` | Editorial review and content commands | Content table only |
| `publishing-api` | Approval, OAuth callback, delivery status | Publishing table and approved token envelope only |
| `newsletter-api` | Newsletter draft/version/approval commands | Newsletter table only |
| `cpo-api` | CPO queries and governed configuration | CPO table only |
| `catalog-api` | Catalog import/review commands | Catalog table only |
| `operations-api` | Pipeline command/status/replay requests | Workflow table and named command queues only |

Each is a small router for one cohesive boundary. It is not one Lambda per route.
The read-only `query-api` consumes rebuildable projections and never obtains
write access to business-context tables.

### 5.3 Asynchronous processing plane

| Worker | Trigger | Responsibility |
| --- | --- | --- |
| `pipeline-starter` | accepted run command | Start one versioned Step Functions execution |
| `source-scheduler` | EventBridge Scheduler | Select due approved sources and enqueue bounded work |
| `source-fetch-worker` | acquisition SQS | Fetch/validate one bounded source batch and persist raw evidence |
| `content-worker` | content SQS | Normalize, validate, enrich, and create content state |
| `dedup-worker` | dedup SQS | Apply deterministic clustering and record a dedup run |
| `llm-task-worker` | model-task SQS | Execute one governed model task with one bounded fallback |
| `draft-worker` | editorial SQS | Rank facts and create reviewable drafts |
| `newsletter-worker` | newsletter SQS | Build or refine a newsletter version |
| `cpo-sync-worker` | CPO SQS/schedule | Fetch authorized CPO evidence and compare tariff snapshots |
| `catalog-worker` | catalog SQS | Validate imports and build catalog state |
| `x-delivery-worker` | publication FIFO SQS | Perform one approved external side effect and update its ledger |
| `projection-worker-*` | consumer-specific SQS | Build versioned, disposable query projections |
| `progress-notifier` | progress SQS | Push a safe progress DTO to active WebSocket connections |
| `outbox-dispatcher-*` | context DynamoDB Stream | Publish committed context events to EventBridge |
| `outbox-reconciler-*` | Scheduler | Recover overdue pending outbox records for one context |

`*` means the same code may be instantiated per context/consumer with a distinct
role, table, queue, concurrency, and alarm. A single broad relay or projection
role is not used merely to reduce the function count.

### 5.4 Workflow and event plane

- Step Functions Standard coordinates coarse pipeline stages, waits, and human
  approval where durable orchestration adds value. It does not orchestrate every
  record or replace aggregate state.
- The owning context commits aggregate state plus a `PENDING` outbox item in one
  DynamoDB transaction.
- DynamoDB Streams wakes a context-scoped dispatcher. The dispatcher publishes a
  versioned integration envelope to a custom EventBridge bus, checks per-entry
  results, and conditionally records dispatch evidence.
- EventBridge routes each consumer to a dedicated SQS queue. SQS supplies
  backpressure, consumer-specific retry, concurrency control, and DLQ isolation.
- The consumer transaction claims a unique inbox key and applies the business
  effect together. Redelivery becomes a no-op.
- Commands target one queue/consumer. Past-tense facts fan out through
  EventBridge. Operational telemetry is not promoted to a business event.

![Transactional event and data flow](diagrams/rendered/AwsServerlessEventFlow.svg)

## 6. End-to-end flows

### 6.1 Query

1. The client authenticates and calls API Gateway.
2. The JWT authorizer verifies issuer, audience, expiry, and route scope.
3. `query-api` validates parameters and an opaque signed pagination token.
4. It reads only a projection and, where allowed, a short-lived S3 object URL.
5. It returns a versioned UI DTO with correlation and cache policy metadata.

### 6.2 Long-running pipeline

1. `operations-api` validates authorization and idempotency identity.
2. One Workflow-table transaction creates `PipelineRun(accepted)` and its outbox
   event; the API returns `202`, run ID, and status URL.
3. Event delivery reaches `pipeline-starter`, which conditionally records and
   starts the state-machine execution.
4. Coarse stages enqueue bounded context commands. Workers update only their own
   aggregates and emit completion facts.
5. Workflow state consumes facts and advances idempotently. Every terminal path
   is `completed`, `failed`, `cancelled`, or `needs_review`; no run stays silently
   in progress.
6. Safe progress events update WebSocket clients. Polling reconstructs the same
   status from authority after reconnect.

### 6.3 Governed AI task

1. A business application submits a named task such as `news.translate.v1` with
   content hash, locale, glossary version, policy version, and budgets.
2. The AI adapter validates size/classification, isolates untrusted source text,
   redacts prohibited data, and performs prompt-attack checks.
3. Deterministic code or exact-hash cache is tried before a model when valid.
4. The policy selects Bedrock or another approved provider. One primary call and
   at most one bounded fallback are allowed; autonomous loops are forbidden.
5. Output passes schema, DLP, provenance, content, and domain validation.
6. A `ProposedVariant` is returned. Human workflow remains the only approval
   authority for publication-sensitive output.

Bedrock Guardrails can supplement prompt-attack and sensitive-information
inspection, but tool results and domain invariants still require deterministic
application checks. Guardrails are not the authorization system.

### 6.4 X publication

1. Preparation freezes text, locale, source link, DLP result, length result, and
   content hash in `pending_approval`.
2. An operator approval is bound to delivery ID, content hash, actor, version,
   and expiry.
3. The approval transaction records state and the
   `publication.approved.v1` fact in its outbox. A command router validates the
   fact and sends `publication.delivery.requested.v1` to the named FIFO queue.
4. The FIFO worker conditionally creates/reserves the delivery attempt and moves
   it to `posting`.
5. It performs exactly one create attempt with provider retries disabled.
6. A verified provider ID becomes `posted`; deterministic rejection becomes
   `failed`; a timeout or ambiguous 5xx becomes `uncertain`.
7. `uncertain` blocks blind retry and requires provider reconciliation.
8. No model call occurs after approval.

### 6.5 EPDK/CPO read path

1. The CPO adapter accepts only approved query/filter value objects.
2. It resolves the exact allowlisted HTTPS host, path, method, and response-size
   policy; private IPs and redirects outside policy are rejected.
3. An authorized live response or approved fixture maps from external DTOs to
   CPO value objects. A `403` is recorded as blocked access, not bypassed.
4. Snapshot, provenance, and comparison state commit transactionally.
5. Public/read-model DTOs omit credentials, cookies, raw certificates, and
   sensitive upstream diagnostics.

## 7. Data architecture

### Authority and consistency

- Each bounded context owns one DynamoDB table or explicitly justified aggregate
  family. No context directly reads or writes another context's table.
- Strongly consistent reads are used only where a command invariant needs them.
  Queries use versioned eventual projections and display freshness.
- Optimistic aggregate versions and conditional expressions prevent lost
  updates. Unique conditional items protect business idempotency.
- One transaction contains only one context's aggregate/invariant, its inbox
  claim when consuming, and its outbox events. Cross-context transactions are
  forbidden even though DynamoDB can technically transact across tables.
- A transaction design remains far below AWS's maximum item/count/size limits;
  large content is referenced from S3.

### S3 object lifecycle

- Keys are generated by the adapter from domain identity, revision, and SHA-256;
  callers never supply arbitrary bucket/key paths.
- Upload the immutable object first, then make its reference visible through the
  aggregate transaction. A failed transaction creates an invisible orphan that
  lifecycle/reconciliation can remove.
- Versioning, KMS encryption, Block Public Access, lifecycle, legal hold/Object
  Lock where required, and access logging are explicit IaC settings.
- Public UI assets are in a different bucket and account path from raw content,
  audit evidence, and release artifacts.

### Index policy

Every GSI must name its query, expected result bound, key distribution, and
consistency. Due-work and status-list indexes use time buckets and, only if load
evidence requires it, small deterministic hash buckets. A global partition such
as `status=READY` is prohibited. On-demand DynamoDB is the default; DAX,
ElastiCache, OpenSearch, and application sharding require measured activation
ADRs.

## 8. Network architecture

![AWS security trust boundaries](diagrams/rendered/AwsServerlessSecurity.svg)

- CloudFront/WAF, API Gateway, Cognito, and public Lambda service endpoints form
  the managed ingress path. There are no public Lambda function URLs.
- Lambdas remain outside a VPC when they need only AWS APIs and ordinary outbound
  HTTPS. This reduces ENI, NAT, DNS, and cost failure modes.
- A dedicated connector VPC is conditional when an upstream requires a fixed
  allowlisted egress IP. Only connector functions enter private subnets; they use
  a NAT Gateway/EIP and required VPC endpoints. All other functions stay out.
- Security groups, route tables, endpoints, NAT, DNS resolver behavior, and
  egress firewall/proxy rules are IaC. Fixed egress never weakens TLS, host, path,
  redirect, or private-IP checks.
- S3/DynamoDB access is through AWS SDK endpoints and least-privilege IAM. VPC
  endpoints are added only for VPC-attached connectors and measured cost/security
  benefit.

## 9. Runtime design

Each deployable is compiled as follows, with a separate output directory:

```bash
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 \
  go build -trimpath -tags lambda.norpc -ldflags="-s -w" \
  -o bootstrap ./cmd/<handler>
```

- `bootstrap` is executable and placed at the ZIP root.
- AWS SDK clients, HTTP transports, serializers, and immutable configuration are
  initialized once outside the handler. Stale connections reconnect. Mutable
  request, user, token, or tenant data never enters global state.
- Timeouts, memory, ephemeral storage, reserved/maximum concurrency, SQS batch
  and visibility settings, tracing, and log retention are explicit per function.
- Arm is the baseline for price/performance, but Arm/x86 and memory settings are
  benchmark evidence. More memory provides more CPU; it is not automatically
  cheaper.
- SnapStart is not available for the OS-only runtime. Provisioned concurrency is
  conditional on a measured cold-start SLO and targets a published alias, never
  `$LATEST`.
- The `provided.al2023` lifecycle is a monitored dependency: AWS currently
  schedules deprecation for 2029-06-30, create blocking for 2029-07-31, and
  update blocking for 2029-08-31. CI raises an owned upgrade item well before
  those dates and verifies the dates against the runtime support table.

## 10. Deployment architecture

AWS SAM/CloudFormation stacks are split by lifecycle and ownership:

1. `foundation`: KMS, audit buckets, artifact access, budgets, notification
   channels, and shared deployment roles.
2. `edge-identity`: Route 53 records, ACM, CloudFront, WAF, Cognito, Regional
   REST API, and optional WebSocket API.
3. `data-<context>`: context table, PITR, backup policy, stream, bucket references,
   and least-privilege roles.
4. `eventing`: custom bus, schemas, queues, DLQs, policies, and replay controls.
5. `workflow`: Scheduler, Step Functions, workflow table, status/progress paths.
6. `compute-<context>`: APIs, workers, event mappings, versions, aliases, and
   CodeDeploy preferences.
7. `observability`: log groups, metrics, dashboards, alarms, synthetics, and
   incident routing.
8. `recovery`: backup vault/copy policy, restore automation, reconciliation jobs,
   and optional cross-Region copies.

Nested stacks may compose these units, but each resource retains a named owner,
deletion policy, data class, recovery rule, cost tag, and least-privilege role.

## 11. Well-Architected alignment

| Pillar | Architectural response |
| --- | --- |
| Operational excellence | IaC, immutable artifacts, JSON telemetry, runbooks, game days, deployment receipts |
| Security | Multi-account isolation, OIDC, Cognito/JWT, least privilege, KMS, secrets, WAF, audit, AI input/output gates |
| Reliability | Local transactions, outbox/inbox, SQS backpressure, DLQs, reconciliations, PITR, restore drills, canaries |
| Performance efficiency | Arm/static binaries, asynchronous work, per-worker sizing, on-demand capacity, benchmark-driven tuning |
| Cost optimization | No idle clusters, conditional NAT/provisioned concurrency/search/cache, budgets, cost-per-outcome metrics |
| Sustainability | Bounded execution, Arm baseline, no permanent unused compute, retention and right-sizing reviews |

## 12. Architecture decision gates

The solution is ready to implement only when the following are approved:

1. Primary Region and account/landing-zone model.
2. Workload baseline, peak/replay capacity, and Arm/x86 benchmark method.
3. Context map, first migration context, aggregate invariants, and authority.
4. DynamoDB keys/GSIs/retention and S3 classification per first context.
5. Synchronous-interface identity, Cognito WebAuthn migration, business
   authorization, and session revocation behavior.
6. Event envelope, command contracts, outbox/inbox, replay, and schema policy.
7. Model providers, Bedrock Region/model access, DLP, quality, fallback, and spend
   limits.
8. Egress design and upstream authorization for EPDK/X/sources.
9. SLOs, RPO/RTO, backup retention, restore acceptance, and incident ownership.
10. OIDC trust, supply-chain policy, artifact signing, environment promotion,
    canary, and rollback.

## 13. Primary AWS references

- [Go on Lambda](https://docs.aws.amazon.com/lambda/latest/dg/lambda-golang.html)
- [Lambda OS-only runtimes](https://docs.aws.amazon.com/lambda/latest/dg/runtimes-provided.html)
- [Packaging Go ZIP functions](https://docs.aws.amazon.com/lambda/latest/dg/golang-package.html)
- [Lambda quotas](https://docs.aws.amazon.com/lambda/latest/dg/gettingstarted-limits.html)
- [Cognito authentication and passkeys](https://docs.aws.amazon.com/cognito/latest/developerguide/authentication.html)
- [DynamoDB transactions](https://docs.aws.amazon.com/amazondynamodb/latest/APIReference/API_TransactWriteItems.html)
- [Lambda with SQS](https://docs.aws.amazon.com/lambda/latest/dg/with-sqs.html)
- [Bedrock prompt-attack guardrails](https://docs.aws.amazon.com/bedrock/latest/userguide/guardrails-prompt-attack.html)
- [AWS SAM gradual deployments](https://docs.aws.amazon.com/serverless-application-model/latest/developerguide/automating-updates-to-serverless-apps.html)
