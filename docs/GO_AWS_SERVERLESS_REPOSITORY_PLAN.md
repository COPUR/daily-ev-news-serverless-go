# Go Native AWS Serverless Repository Plan

Status: Proposed; implementation and migration are not authorized
Last reviewed: 2026-09-01

## Decision frame

The private `daily-ev-news-serverless-go` repository exists as a pre-G0
architecture and evidence container. Adding an application scaffold, Go module,
AWS deployment authority, or migration capability is permitted only after the
feasibility gates in this plan pass. The proposed application runtime is Go,
compiled for `linux/arm64`, and run on AWS Lambda's `provided.al2023` OS-only
runtime. "Amazon runtime 2023" is not a Go managed runtime name: the precise
Lambda runtime is `provided.al2023`.

This document does not replace the current Node.js modular monolith, authorize a
production deployment, or authorize moving MongoDB data. Until a cutover ADR is
approved, the current repository and MongoDB remain authoritative. The first Go
deliverables are benchmarks and read-only shadow paths.

The detailed [AWS serverless architecture package](aws-serverless/README.md) is
the normative expansion of this decision frame. It contains the solution views,
all BOMs, refined domain/contracts, security/operations, CI/CD, implementation
WBS, traceability, and canonical PlantUML diagrams. Where this older summary is
less specific, the detailed package controls the proposed target.

## Goals and non-goals

### Goals

- Preserve DDD and hexagonal boundaries while giving independently different
  workloads separate IAM, scaling, timeout, retry, and deployment policies.
- Produce small static Arm binaries with predictable cold-start behavior.
- Make every asynchronous state change recoverable, idempotent, and observable.
- Build once and promote the same verified artifact through development, staging,
  and production.
- Keep model output advisory and require deterministic validation and human
  authority for external publication.
- Establish measured cost, latency, capacity, recovery, and migration gates
  before replacing any current capability.

### Non-goals

- A Lambda per HTTP route or per line of application logic.
- A generic agent runtime, autonomous infrastructure mutation, or direct provider
  SDK usage inside business contexts.
- Browser automation or long-running scraping inside Lambda without workload
  evidence. Browser-heavy acquisition belongs in an ECS Fargate or AWS Batch
  adapter if it cannot meet Lambda's package, duration, memory, and reliability
  envelope.
- A single shared database model that lets one context mutate another context's
  records.
- Claims of exactly-once delivery. AWS event delivery and the proposed outbox are
  at least once; business effects must be idempotent.
- Multi-Region active/active, DynamoDB global tables, Redis, OpenSearch, or
  provisioned concurrency in the first release.
- Copying APK identity, bypassing EPDK's WAF/TLS policy, or treating an APK signing
  certificate as a client TLS credential. Live EPDK access still requires an
  authorized upstream policy/network path.

## Workload evidence required

The design cannot be approved from request counts alone. Phase 0 must capture the
following production-shaped variables from the current system and retain the
fixture set used to measure them:

| Variable | Evidence required |
| --- | --- |
| Synchronous traffic | requests/month, peak requests/second, burst duration, payload percentiles, latency SLO |
| Acquisition | sources/run, runs/day, response-size percentiles, upstream latency/error/rate-limit distribution |
| Content | articles/day, body-size percentiles, CPU and memory distribution, duplicate rate |
| Publishing | commands/day, approval expiry, upstream X/API error distribution, uncertain-outcome frequency |
| CPO pricing | operators, stations/snapshot, update frequency, query shapes, required freshness |
| AI | calls/article, input/output token percentiles, provider latency/error rate, quality acceptance rate, monthly budget |
| Recovery | target RPO/RTO, replay window, maximum acceptable queue age, retained audit period |

The capacity model must include bursts, retries, duplicate delivery, cold starts,
and downstream quotas. Average traffic is not a concurrency plan.

## Architecture choice

### Selected candidate

- AWS Lambda ZIP functions on `provided.al2023`, `arm64`.
- Regional API Gateway REST API with AWS WAF for the production synchronous
  surface. HTTP API remains a lean Phase 0 comparison only because WAF cannot
  associate with it directly.
- EventBridge Scheduler for time-based triggers.
- SQS with dead-letter queues for buffered work and backpressure.
- A custom EventBridge bus for versioned integration-event routing.
- Context-owned DynamoDB tables for aggregate state, inbox claims, and outbox
  records; S3 for immutable raw payloads, article bodies, reports, and large
  artifacts.
- DynamoDB Streams to wake the outbox relay, not as the durable replay archive.
- Step Functions Standard only for workflows that genuinely need durable waits,
  human approval, or multi-step compensation.
- Secrets Manager, KMS, CloudWatch, X-Ray, CloudTrail, and AWS Config from the
  first deployed environment.
- AWS SAM/CloudFormation for infrastructure so the application remains Go-native
  without introducing a Node.js IaC runtime.

```mermaid
flowchart LR
  clients["Dashboard / API clients"] --> edge["Regional REST API + WAF"]
  edge --> api["Read-only query / context command APIs"]
  schedule["EventBridge Scheduler"] --> ops["Workflow command application"]
  api --> txn["Context-local transaction"]
  ops --> txn
  txn --> tables["Context-owned DynamoDB\naggregate + inbox + outbox"]
  txn --> objects["Versioned S3 objects"]
  tables --> streams["DynamoDB Streams wake-up"]
  streams --> relay["Per-context outbox dispatcher"]
  relay --> bus["EventBridge integration bus"]
  bus --> queues["Per-consumer queues + DLQs"]
  queues --> workers["Context / projection / publishing workers"]
  workers --> txn
  workers --> model["Model gateway adapters"]
  reconcile["Scheduled per-context outbox reconciler"] --> bus
  approval["Step Functions coarse workflow"] --> queues
```

### Alternatives considered

| Alternative | Benefit | Reason not selected as the initial target |
| --- | --- | --- |
| Keep Node.js modular monolith on ECS/EKS | Lowest migration and data risk | Remains the baseline and may win Phase 0; it does not satisfy the requested Go/Lambda experiment |
| Go service on ECS Fargate | Better for browsers, long work, steady traffic, and connection-heavy processes | Higher idle cost and operational surface for short bursty handlers; retain as the heavy-acquisition adapter |
| Lambda container images | Up to 10 GB and easy OS dependency packaging | Larger artifacts and slower distribution; ZIP is preferred for static Go binaries |
| One Lambda for the whole product | Fewer deployable units | Excess IAM scope, shared scaling and retry policy, and wider blast radius |
| Lambda per route | Narrow code units | Deployment sprawl without a business or operational boundary |
| One DynamoDB single table for all contexts | Potentially efficient known access patterns | Couples ownership and migrations; reconsider only with measured access patterns and an ADR |
| Immediate event-first microservices rewrite | Independent deployments | Maximizes migration, consistency, and operational risk before workload evidence exists |

## DDD context map

Platform mechanisms are not business bounded contexts. Event delivery transports
events owned by a business context, and the model gateway is an anti-corruption
boundary around providers.

| Type | Bounded context or capability | Aggregate authority | Integration boundary |
| --- | --- | --- | --- |
| Core | Source acquisition | `SourcePolicy`, `AcquisitionRun`, raw-record receipt | Emits `RawItemAccepted`; never writes Content state |
| Core | Content and editorial | `Article`, `EditorialDraft`, localization decision | Consumes accepted raw items; emits normalized/enriched/review events |
| Supporting | Deduplication | `DedupCluster`, `DedupRun` | Returns deterministic cluster decisions through events/application ports |
| Core | Publishing | `DailyPublication`, `PublicationAttempt` | Accepts only approved, hash-bound content; owns external-delivery ledger |
| Core | CPO pricing | `CpoProfile`, `TariffSnapshot`, comparison/review | Owns tariff evidence and emits versioned price-change events |
| Supporting | Newsletter | `NewsletterDocument` and versions | Consumes approved content; cannot authorize X publication |
| Supporting | Catalog | `CatalogProduct`, import and projection state | Owns catalog mutations and publishes rebuildable projections |
| Generic | Identity and administration | operator grants, secret references, leases | Authenticates commands; business policies still live in owning contexts |
| Generic | Event delivery | outbox dispatch, dead letter, replay audit | No business authority; transports validated integration envelopes |
| Generic | Model gateway | task policy and redacted invocation evidence | Provider-neutral outbound port; no publication or infrastructure authority |
| Generic | Workflow operations | pipeline process state, recovery commands, and safe progress | Coordinates contexts through commands; never reads their repositories directly |
| Generic | Observability | logs, metrics, traces, audit export | Read-only evidence; never becomes transaction authority |

### Context interaction rules

1. A context changes only its own aggregate state.
2. A synchronous cross-context call uses an explicit application port and a
   bounded contract; an asynchronous call uses a versioned integration event.
3. No handler imports another context's repository or DynamoDB representation.
4. Domain events are internal facts. An application service translates selected
   facts into public integration events after policy and schema validation.
5. A long workflow is a state machine or saga. It is never held open as a
   cross-context database transaction.
6. Every integration contract has an owner, semantic version, compatibility test,
   retention rule, and deprecation window.
7. A command expresses an intent and goes to one named consumer. An integration
   event is a past-tense fact and may fan out. Pipeline progress telemetry is not
   promoted to a business event unless a user-facing contract needs it.

## Hexagonal package layout

```text
cmd/
  query-api/main.go
  source-api/main.go
  content-api/main.go
  publishing-api/main.go
  newsletter-api/main.go
  cpo-api/main.go
  catalog-api/main.go
  operations-api/main.go
  source-scheduler/main.go
  source-fetch/main.go
  content-worker/main.go
  editorial-worker/main.go
  publish-worker/main.go
  outbox-dispatcher/main.go
  outbox-reconciler/main.go
  projection-worker/main.go
  cpo-sync/main.go
internal/
  acquisition/
    domain/
    application/
    ports/
    adapters/inbound/
    adapters/outbound/
  content/
  publishing/
  cpopricing/
  newsletter/
  catalog/
  platform/
    auth/
    eventdelivery/
    llmgateway/
    observability/
contracts/
  events/
  http/
infra/
  template.yaml
  policies/
  parameters/
docs/
  adr/
  runbooks/
tests/
  contract/
  integration/
  resilience/
```

- `domain` imports only the Go standard library and its own domain packages.
- `application` owns commands, queries, transaction orchestration, and domain
  port interfaces. It does not import AWS SDK, Lambda event, API Gateway, SQS,
  HTTP-provider, or persistence representation types.
- Inbound adapters validate untrusted payloads and translate them to commands.
- Outbound adapters implement ports for DynamoDB, S3, SQS/EventBridge, external
  APIs, and model providers.
- Domain objects, persistence records, HTTP DTOs, event contracts, UI serializers,
  and external-provider DTOs are distinct types with explicit mappings. Domain
  types carry no JSON, DynamoDB, Lambda, HTTP, or AWS SDK annotations.
- EPDK models live in an anti-corruption adapter and map into CPO domain value
  objects. Money uses an integer minor/micro-unit plus currency, never binary
  floating point.
- `cmd` is the composition root. SDK clients, immutable configuration, and safe
  connection pools are initialized once and injected into handlers.
- Do not create generic `utils`, `helpers`, `common`, or `shared` dumping grounds.
  Promote a package only when it has one named owner and a stable contract.

## Lambda decomposition

"One function, one job" means one cohesive business/operational responsibility.
A small command/query router is acceptable while its routes share a context,
permissions, latency, scaling, and failure policy.

| Function | Responsibility | Trigger | Isolation reason |
| --- | --- | --- | --- |
| `query-api` | Read-only dashboard/search/detail projections | REST API | User latency and no business mutation role |
| Context command APIs | Small routers for source/content/publishing/newsletter/CPO/catalog commands | REST API | Context-specific grants, tables, permissions and failure policy |
| `operations-api` | Pipeline command, status, and authorized replay entry | REST API | Workflow table and named command queues only |
| `source-scheduler` | Decide which approved sources are due and enqueue receipts | Scheduler | Schedule/lease policy; no internet-fetch permission |
| `source-fetch` | Fetch one source and persist immutable raw evidence | SQS | Internet egress, upstream timeout/rate limits, burst scaling |
| `content-worker` | Normalize, validate, enrich, and request deterministic dedup | SQS | CPU/memory profile and poison-message isolation |
| `editorial-worker` | Invoke the governed model gateway and create reviewable drafts | SQS | Provider secrets, cost/concurrency cap, DLP and fallback policy |
| `publish-worker` | Execute an approved, idempotent external publication command | SQS or Step Functions | Narrow credentials and strict uncertain-outcome ledger |
| `outbox-dispatcher-<context>` | Publish one context's pending integration events and record dispatch evidence | One DynamoDB Stream per deployment | Context-scoped delivery role; no broad cross-context access |
| `outbox-reconciler-<context>` | Recover overdue pending outbox records | Scheduler | Required beyond the stream wake-up window |
| `projection-worker` | Build disposable query/search/report projections | EventBridge to SQS | Replayable derived state and independent scaling |
| `cpo-sync` | Refresh official tariff evidence and compare snapshots | Scheduler/SQS | Separate upstream policy, cadence, and data volume |

Newsletter and catalog workers are added only when their workload or IAM boundary
cannot remain in a cohesive existing handler.

## API, commands, and progress

- Publish one canonical versioned API such as `/v1`. During migration, edge
  mappings may preserve legacy routes for a documented deprecation window.
- Long operations return `202 Accepted`, an opaque command/run ID, and a status
  URL. They do not hold an API request open for the whole pipeline.
- Use API Gateway WebSocket only if measured user experience requires push
  progress. Each authoritative stage update and its bounded
  `run.progressed.v1` event commit together; a notifier sends only stage, current,
  total, status, and a safe message.
- WebSocket connection records have TTL and no business authority. Reconnect uses
  the status API, and polling remains a supported fallback, so missed notifications
  cannot lose state.
- Never stream raw application logs, article content, prompts, secrets, or stack
  traces to a browser. UI serializers consume versioned read models at the HTTP
  boundary.

## Persistence, transactions, and delivery

### Invariants

- An aggregate mutation and its semantic outbox item commit in one context-local
  DynamoDB transaction using conditional version checks.
- A consumer claims an inbox/idempotency key in the same local transaction as its
  authoritative effect whenever that effect is in DynamoDB.
- Publishing has a unique `(channel, contentHash, approvalId)` command identity.
  `posted`, `failed`, and `uncertain` outcomes are immutable ledger transitions;
  an uncertain result is reconciled before any retry.
- External effects cannot be atomically committed with DynamoDB. Use a durable
  intent, idempotency key supported by the provider where available, result
  ledger, and reconciliation.
- Cross-context transactions are forbidden. Compensating commands must be
  explicit, auditable business decisions.

### Outbox flow

1. The application transaction writes the aggregate and a `PENDING` outbox item.
2. DynamoDB Streams invokes the relay through an event-source filter for outbox
   items.
3. The relay publishes the versioned envelope to EventBridge and conditionally
   records dispatch evidence.
4. Each mutating consumer receives through its own SQS queue, claims an inbox key,
   and applies its effect idempotently.
5. Failed messages use partial batch responses, bounded retry, and a DLQ. Replay
   creates an audited replay command; operators never edit a DLQ payload in place.

The public envelope separates `schemaVersion` from `aggregateVersion`; an
ambiguous field named only `version` is not sufficient for future compatibility.

DynamoDB Streams retains records for only 24 hours. Therefore outbox items and an
S3 audit/export are the replay authority for the approved retention period; the
stream is only a wake-up/change-capture mechanism.

### Data model and indexing

- Begin with one table per bounded context or tightly coupled aggregate family.
- Choose partition keys from the actual command/query matrix; test hot-key and
  skew behavior under peak plus replay traffic.
- Name every GSI after a documented query. Do not add speculative indexes.
- Keep aggregate items below a deliberately lower internal limit than the AWS
  maximum. Store raw pages, article bodies, reports, and model artifacts in S3 by
  content hash/version, and store typed references in DynamoDB.
- Use S3 versioning, encryption, lifecycle/retention, and object-lock policy where
  audit requirements demand it.
- Enable DynamoDB point-in-time recovery and rehearse restore plus reconciliation.
- Start single-Region. Multi-Region conflict semantics require a separate ADR and
  domain conflict policy.
- Do not add a cache until a measured read-latency/cost problem exists. A cache is
  rebuildable and cannot authorize commands or publication.

## AI and model gateway boundary

- Business contexts call a task-specific `ModelGateway` port. Provider clients
  exist only in adapters for Amazon Bedrock, OpenAI, or an approved local
  development service.
- Local-LAN model endpoints are development adapters; deployed Lambdas must not
  depend on a private workstation address.
- The task policy fixes allowed models, token/cost ceilings, timeout, retries,
  schema, data classification, and fallback. A `max_tokens=900` ceiling may be
  applied to X localization/translation/homologation, but X character validation
  is a separate deterministic postcondition.
- Scraped text, prompts, model output, and retrieved context are untrusted. Apply
  input size/type validation, prompt-injection isolation, DLP/redaction, strict
  output schema validation, and provenance capture.
- Models cannot approve publication, change sources, access secrets, deploy,
  migrate data, or invoke arbitrary shell/browser/filesystem tools.
- Model outage or budget exhaustion degrades to deterministic extraction, a
  review-needed state, or delayed work. It must not silently publish lower-quality
  output.
- Store hashes, task/model/version, latency, token usage, policy decision, and
  redacted evidence. Do not put full sensitive prompts in logs.

Stateful MCP Streamable HTTP sampling, progress, logging, subscriptions, and
server-to-client requests rely on long-lived session communication. They are not
silently converted to stateless API Gateway/Lambda calls. If the product retains
those capabilities, use a separately approved Arm companion on App Runner or ECS
Fargate, or keep STDIO as a local operator adapter, while reusing the same
versioned application contracts.

## Security architecture

- Use a separate AWS account for development, staging, and production, with AWS
  Organizations guardrails where available.
- Give every function a distinct least-privilege execution role. Separate read,
  command, relay, model, and publication permissions.
- Authenticate API clients with a JWT authorizer; authorize business commands in
  the application layer. An authenticated caller is not automatically permitted
  to publish or administer.
- Use GitHub Actions OIDC and tightly scoped role trust conditions for CI/CD;
  never store long-lived AWS access keys in GitHub.
- Store provider credentials in Secrets Manager, encrypt with KMS, rotate, and
  redact. Configuration without secret value may use SSM Parameter Store.
- Keep functions out of a VPC initially when they need only AWS public endpoints
  and outbound HTTPS. A VPC requires an explicit route, endpoint, NAT cost, DNS,
  and failure analysis; do not add it reflexively.
- API Gateway access logs, CloudTrail management/data events selected by threat
  model, AWS Config, WAF rate rules where exposed, dependency scanning, and
  artifact signing form the audit/control plane.
- Deny wildcard administration and production mutation to model roles, read-only
  APIs, projection workers, and CI pull-request jobs.
- EPDK/source adapters retain exact host/path/method allowlists, DNS/private-IP
  denial, redirect policy, response-size bounds, TLS validation, robots/access
  rules, and explicit `403` classification. Security controls never attempt WAF
  impersonation or certificate extraction.

## Runtime and packaging

ZIP is the default package. Each function binary is named `bootstrap`, executable,
and placed at the ZIP root.

```bash
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 \
  go build -trimpath -tags lambda.norpc -ldflags="-s -w" \
  -o bootstrap ./cmd/query-api
```

Use a separate build directory for each handler before zipping. The SAM function
sets:

```yaml
Runtime: provided.al2023
Architectures:
  - arm64
```

Rules:

- Initialize AWS SDK clients, immutable configuration, and reusable safe
  connections outside the handler. Reconnect stale connections and never retain
  request-, user-, tenant-, or secret-specific mutable state globally.
- Set memory, timeout, reserved concurrency, ephemeral storage, log retention,
  and tracing explicitly in IaC.
- Keep `CGO_ENABLED=0` unless a reviewed dependency requires CGO. If it does,
  build against AL2023 and reassess a container image.
- Prefer Arm on price-performance grounds, but benchmark Arm and x86 with the
  real payload; architecture support and latency are release evidence, not
  assumptions.
- SnapStart is unavailable for `provided.al2023`. Provisioned concurrency is a
  measured latency option on a version/alias, never a default or `$LATEST` target.
- Track the current `provided.al2023` lifecycle: deprecation is scheduled for
  2029-06-30, create blocking for 2029-07-31, and update blocking for 2029-08-31.

### Initial sizing hypotheses

These are experiment starting points, not production commitments. Lambda Power
Tuning and production-shaped load tests select the final values.

| Function class | Memory start | Timeout start | Concurrency control |
| --- | ---: | ---: | --- |
| API query/command | 512 MB | 10 s | reserved capacity only if it protects user SLO |
| Scheduler | 256 MB | 10 s | one logical schedule/lease owner |
| Source fetch | 512–1,024 MB | 60 s | cap below source and network limits |
| Content/editorial | 1,024–1,769 MB | 120 s | cap by queue age, model quota, and budget |
| Outbox/projection | 256–512 MB | 30 s | batch-size and downstream quota aware |
| Publication | 512 MB | 30 s | deliberately low; protect external account |

Timeouts must be shorter than visibility timeout and upstream operation budgets,
with room for retry variance. More memory gives more CPU but is not automatically
cheaper.

## CI, release, and deployment

### Pull-request verification

1. `gofmt` check, `go vet`, `go test ./...`, and host-architecture
   `go test -race ./...`.
2. Coverage gates on application/domain packages and approved behavioral fixtures.
3. Architecture tests using `go list`/dependency rules: domain cannot import AWS,
   Lambda, HTTP, persistence, or provider adapters; contexts cannot import another
   context's repositories.
4. Contract compatibility tests for HTTP DTOs, event schemas, idempotency, and
   persisted item versions.
5. `govulncheck`, CodeQL, secret scanning, license policy, and an SBOM.
6. Cross-compile every handler with `GOOS=linux GOARCH=arm64 CGO_ENABLED=0`; inspect
   the ELF architecture, executable bit, ZIP root name, and package size.
7. `sam validate --lint`, CloudFormation lint/policy checks, least-privilege
   assertions, and `sam build`.
8. Adapter tests against local emulators where useful, followed by an ephemeral
   AWS sandbox stack for IAM, API Gateway, DynamoDB transactions/streams, SQS
   partial failures, alarms, and rollback behavior that local emulation cannot
   prove.
9. Resilience tests for duplicates, retries, poison batches, timeouts, throttling,
   stale versions, provider uncertainty, replay, and restoration.

### Artifact and supply-chain policy

- Build once from a clean, pinned toolchain; produce content hashes, test evidence,
  SBOM, provenance, and an optional AWS Signer signature.
- Store content-addressed ZIP artifacts in a restricted S3 release bucket. Never
  rebuild between environments.
- Pin deployments to the artifact hash and immutable Lambda version. Do not route
  production to `$LATEST` or a mutable container tag.
- Scheduled dependency/runtime rebuilds must pass the same gates even without an
  application change.

### Environment promotion

1. Pull-request jobs have no production role.
2. Merge deploys the verified artifact to a disposable or development account by
   OIDC, then runs cloud contract/integration tests.
3. Staging promotion uses the identical hash, production-like configuration, data
   minimization, restore/replay checks, and load tests.
4. Production requires a protected environment and human approval. SAM publishes
   an immutable version and moves a `live` alias with CodeDeploy canary/linear
   traffic shifting.
5. Pre-traffic and post-traffic tests plus CloudWatch alarms automatically stop or
   roll back the alias. Database schema changes use expand/migrate/contract and
   keep old readers compatible through rollback.
6. A deployment receipt records commit, artifact hash, IaC change set, approver,
   alias versions/weights, alarms, tests, and rollback result.

The current repository's GHCR workflow is release packaging, not environment CD.
The new repository must not claim continuous deployment until these promotion and
rollback paths exist and are exercised.

## Observability and operations

- Emit single-line JSON with `timestamp`, `level`, `service`, `functionVersion`,
  `requestId`, `correlationId`, `causationId`, operation, outcome, duration, and a
  stable error code. Redact secrets, tokens, article bodies, and model prompts.
- Create log groups in IaC with explicit retention; default indefinite retention
  is not acceptable.
- Use CloudWatch Embedded Metric Format or bounded custom metrics and X-Ray trace
  propagation. Never use article ID, URL, user ID, or event ID as a metric
  dimension.
- Alarm on API 5xx/latency, Lambda errors/throttles/duration/concurrency, SQS oldest
  message/DLQ depth, DynamoDB throttles/system errors, stream iterator age,
  EventBridge failed invocations, Step Functions failures/timeouts, publication
  uncertainty, and model error/latency/token-cost ceilings.
- Define SLOs for API availability/latency, acquisition freshness, queue age,
  publication correctness, and projection lag. An alarm must name an owner and a
  tested runbook.
- Reconcile aggregate/outbox/inbox/projection state on a schedule and after
  incidents. Backups are not proven until an isolated restore and hash/count
  reconciliation pass.

## Failure-mode matrix

| Failure | Detection | Guardrail | Recovery evidence |
| --- | --- | --- | --- |
| Duplicate SQS/EventBridge delivery | duplicate-claim metric | conditional inbox claim and idempotent command | duplicate replay causes one authority transition |
| Partial SQS batch failure | batch-item failure and queue-age metrics | `ReportBatchItemFailures`, bounded batch, DLQ | successful records are not retried; failed record is replayable |
| Poison payload | validation error code, receive count | boundary schema/size checks, DLQ | sanitized replay or explicit terminal rejection |
| Lambda timeout/OOM | duration, timeout, max-memory metrics | explicit budget, payload bound, checkpointed work | retry resumes safely or moves to DLQ without duplicate effect |
| External 429/5xx | provider metrics | jittered backoff, circuit breaker, concurrency cap | backlog drains within freshness SLO after recovery |
| External publication times out after send | `uncertain` ledger state | unique command identity; no blind retry | provider reconciliation resolves posted/not-posted |
| DynamoDB conditional conflict | conflict metric | optimistic aggregate version | caller retries from fresh state; invariant remains true |
| Hot partition/throttling | throttles and consumed-capacity skew | key/load test, bounded concurrency | replay load meets SLO without authority loss |
| Outbox relay unavailable | pending age, iterator age | durable outbox; stream alarm before 24 hours | relay catches up and event IDs remain stable |
| Stream record expires | iterator age/DLQ | outbox is replay authority, not stream | audited outbox scan republishes missing event |
| Model outage/budget exhausted | provider/cost circuit metric | deterministic fallback or review-needed state | no automatic publication; delayed work resumes |
| Approval expires | state-machine timeout | immutable approval hash and expiry | explicit new approval required |
| Bad deployment | alias errors/latency alarms | canary, hooks, immutable version | alias rolls back; schema remains backward compatible |
| Region loss | regional health/backup evidence | initially documented single-Region RTO/RPO | restore/redeploy drill meets approved objective |

## Pricing and quota baseline

Prices are a planning snapshot for `us-east-1` on 2026-08-31 and must be rechecked
at approval. They exclude taxes and negotiated discounts.

| Item | Planning value | Important qualification |
| --- | ---: | --- |
| [Lambda requests](https://aws.amazon.com/lambda/pricing/) | $0.20 / 1M | Request charge is separate from duration |
| [Lambda Arm duration](https://aws.amazon.com/lambda/pricing/) | $0.0000133334 / GB-second | First on-demand tier used in AWS examples |
| [Lambda free allowance](https://aws.amazon.com/lambda/pricing/) | 1M requests + 400,000 GB-seconds/month | Verify account/program eligibility; provisioned concurrency is separate |
| [API Gateway HTTP API alternative](https://aws.amazon.com/api-gateway/pricing/) | about $1.00 / 1M for first 300M | Lean Phase 0 comparison only; no direct WAF association |
| [Regional REST API target](https://aws.amazon.com/api-gateway/pricing/) | use current Regional REST rate for selected Region | WAF web ACL/rules/requests/logs and integrations are additional |
| [CloudWatch Lambda log ingestion](https://aws.amazon.com/cloudwatch/pricing/) | starts at $0.50/GB | Volume-tiered; retention/storage/query/delivery costs also apply |

Corrected demonstration before free allowances:

```text
100,000 requests × 0.125 GB × 0.010 seconds = 125 GB-seconds
Compute: 125 × $0.0000133334 = $0.001666675
Requests: 0.1M × $0.20/M = $0.02
Lambda subtotal: approximately $0.02167
Lean HTTP API alternative for 100,000 small requests: approximately $0.10
Lean alternative subtotal: approximately $0.12167
```

The selected production REST/WAF profile is higher and is calculated separately
in the architecture package. Every estimate is incomplete until it includes
DynamoDB, S3, SQS, EventBridge,
Step Functions, Secrets Manager, KMS, data transfer, WAF, traces, logs, backups,
support, CI, and any NAT gateway. Avoiding an unnecessary NAT gateway is often
more material than micro-optimizing Lambda duration.

### Standard Lambda limits to design against

| Limit | Current standard value |
| --- | ---: |
| Timeout | 1–900 seconds; default 3 seconds |
| Memory | 128–10,240 MB, 1 MB increments |
| Direct ZIP upload | 50 MB compressed |
| Unzipped function plus layers/runtime | 250 MB |
| Container image | 10 GB uncompressed |
| Ephemeral `/tmp` | 512–10,240 MB |
| Default regional account concurrency | typically 1,000, adjustable; new accounts may start lower |
| Per-function scaling | 1,000 new execution environments per 10 seconds |
| Synchronous request/response payload | 6 MB each without response streaming |

Quotas are not capacity targets. The design must reserve concurrency for critical
APIs, cap expensive or externally constrained workers, and request quota changes
before load tests or launches.

## Delivery phases and gates

| Phase | Deliverable | Exit gate |
| --- | --- | --- |
| 0. Evidence and ADR | Workload capture, Node/ECS/Lambda alternatives, Arm/x86 benchmark, complete cost model | Architecture review selects or rejects Lambda with measured evidence |
| 1. Repository harness | Go module, package guardrails, SAM, OIDC sandbox deploy, observability baseline | PR and ephemeral-stack gates pass; no production credentials |
| 2. Read-only shadow | Health and one query projection populated from sanitized fixtures/events | Contract parity, latency/cost, restore, and deletion tests pass |
| 3. Acquisition shadow | Scheduler/fetch path writes isolated raw evidence only | Source policy, rate limits, duplicates, DLQ, and reconciliation pass |
| 4. Content/event parity | Content, outbox, inbox, and projections run in shadow | Deterministic fixture parity and backlog recovery meet SLO |
| 5. Governed publication | Approval workflow and publication ledger in a non-production channel | Timeout/uncertain outcome, human approval, and rollback drills pass |
| 6. Context cutover | One bounded context migrates with dual-read comparison and rollback window | Signed reconciliation, RPO/RTO, security, cost, and ownership approval |

There is no big-bang cutover. Dual writes are avoided where possible; if a
temporary dual-write is approved, one authority is named and discrepancies are
reconciled before any authority switch.

## Required ADRs

1. Workload evidence and compute choice: current Node deployment, Lambda ZIP, or
   Fargate.
2. Bounded-context extraction order and data ownership.
3. DynamoDB keys, indexes, consistency, retention, and restore design per context.
4. Integration event envelope, outbox/inbox, ordering, replay, and schema policy.
5. S3 classification, lifecycle, deletion, and audit retention.
6. Regional REST API/WAF, authentication/authorization, passkeys, and tenant/user
   data classification; HTTP API may replace it only through an explicit ADR.
7. Model-provider routing, DLP, quality, fallback, and budget controls.
8. CI identity, artifact signing/provenance, environments, canary, and rollback.
9. Network/VPC/egress design and external-source compliance.
10. Single-Region RPO/RTO and future multi-Region trigger conditions.
11. Runtime lifecycle replacement before the `provided.al2023` retirement dates.

## Definition of ready for application scaffolding and the AWS sandbox

- Phase 0 workload fixtures and latency/cost baselines are checked in.
- A decision ADR explains why a separate Go runtime repository beats a Go module
  in the current Node deployment for the selected first context.
- The first context, aggregate invariants, owner, API/events, data migration, and
  rollback are named.
- Development AWS account, OIDC trust, budget, log retention, deletion policy,
  and least-privilege role review are approved.
- RPO/RTO, SLOs, alarms, on-call owner, and runbooks have acceptance tests.
- No production data, credential, or publishing capability is required to prove
  the initial repository harness.

## Primary AWS references

- [Go on Lambda and OS-only runtimes](https://docs.aws.amazon.com/lambda/latest/dg/lambda-golang.html)
- [`provided.al2023` runtime](https://docs.aws.amazon.com/lambda/latest/dg/runtimes-provided.html)
- [Packaging Go ZIP functions](https://docs.aws.amazon.com/lambda/latest/dg/golang-package.html)
- [Lambda best practices](https://docs.aws.amazon.com/lambda/latest/dg/best-practices.html)
- [Lambda quotas](https://docs.aws.amazon.com/lambda/latest/dg/gettingstarted-limits.html)
- [Lambda pricing](https://aws.amazon.com/lambda/pricing/)
- [API Gateway pricing](https://aws.amazon.com/api-gateway/pricing/)
- [API Gateway REST versus HTTP features](https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-vs-rest.html)
- [AWS WAF pricing](https://aws.amazon.com/waf/pricing/)
- [CloudWatch pricing](https://aws.amazon.com/cloudwatch/pricing/)
- [DynamoDB Streams retention](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/Streams.html)
- [`TransactWriteItems` limits](https://docs.aws.amazon.com/amazondynamodb/latest/APIReference/API_TransactWriteItems.html)
- [SQS message size and retention quotas](https://docs.aws.amazon.com/AWSSimpleQueueService/latest/SQSDeveloperGuide/quotas-messages.html)
- [Lambda with SQS](https://docs.aws.amazon.com/lambda/latest/dg/with-sqs.html)
- [`PutEvents` request limit](https://docs.aws.amazon.com/eventbridge/latest/APIReference/API_PutEvents.html)
- [EventBridge target retry policy](https://docs.aws.amazon.com/eventbridge/latest/userguide/eb-rule-retry-policy.html)
- [Step Functions workflow types](https://docs.aws.amazon.com/step-functions/latest/dg/choosing-workflow-type.html)
- [Step Functions quotas](https://docs.aws.amazon.com/general/latest/gr/step-functions.html)
- [Cognito passkey authentication](https://docs.aws.amazon.com/cognito/latest/developerguide/amazon-cognito-user-pools-authentication-flow-methods.html)
- [Cognito user-pool feature plans](https://docs.aws.amazon.com/cognito/latest/developerguide/cognito-sign-in-feature-plans.html)
- [AWS Backup for DynamoDB](https://docs.aws.amazon.com/aws-backup/latest/devguide/advanced-ddb-backup.html)
- [Lambda code signing](https://docs.aws.amazon.com/lambda/latest/dg/configuration-codesigning.html)
- [AWS IAM OIDC federation](https://docs.aws.amazon.com/IAM/latest/UserGuide/id_roles_providers_oidc.html)
- [AWS SAM gradual deployments](https://docs.aws.amazon.com/serverless-application-model/latest/developerguide/automating-updates-to-serverless-apps.html)
- [Lambda versions](https://docs.aws.amazon.com/lambda/latest/dg/configuration-versions.html)
- [Lambda log format](https://docs.aws.amazon.com/lambda/latest/dg/monitoring-cloudwatchlogs-logformat.html)
