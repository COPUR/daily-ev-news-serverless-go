# Domain and Integration Architecture

Status: Proposed DDD baseline for the new Go repository

Last reviewed: 2026-09-01

## 1. Domain design principles

1. A bounded context owns its language, aggregates, invariants, commands,
   persistence records, and published facts.
2. A context changes only its own authority. Cross-context work uses an explicit
   application port, a named command, or a versioned integration event.
3. Platform mechanisms—Lambda, Step Functions, EventBridge, SQS, DynamoDB
   Streams, model providers, projections, logs, and caches—have no business
   authority.
4. Domain types contain no Lambda, HTTP, JSON, DynamoDB, AWS SDK, provider, or
   UI annotations. Domain, persistence, HTTP, event, UI, and provider models are
   distinct mappings.
5. Aggregate state and required outbox facts commit in one context-local
   transaction. Cross-context and external side effects never share a database
   transaction.
6. Delivery is at least once. A mutating consumer commits its durable inbox claim
   with its business effect; a broker acknowledgement or consumer offset is not
   idempotency authority.
7. AI output is an untrusted proposal. It cannot approve, publish, administer,
   deploy, rotate a secret, or migrate data.

![DDD context map](diagrams/rendered/AwsServerlessDomainMap.svg)

## 2. Context map

| Type | Bounded context/capability | Upstream/downstream relationship | Authority |
| --- | --- | --- | --- |
| Core | Acquisition | Conformist only to approved feed/API contracts; ACL for web sources; upstream of Content | Source policy, acquisition run, raw-item receipt |
| Core | Content and editorial | Customer of Acquisition facts; supplier of approved content facts | Article, localized variant, editorial state |
| Supporting | Duplicate resolution | Customer of Content command; supplier of cluster decision | Dedup run, cluster, membership |
| Core | Publishing | Customer of approved Content; separate external X ACL | Daily publication, approval, delivery attempt, token connection state |
| Supporting | Newsletter | Customer of approved Content; supplier of newsletter publication facts | Newsletter document and immutable versions |
| Core | CPO intelligence | ACL around EPDK/CPO sources; supplier of price/station facts | Operator, tariff/station snapshot, comparison/review |
| Supporting | Product catalog | ACL around vendor/import contracts; supplier of product projections | Product, import, migration/rollback evidence |
| Generic | Workflow operations | Process manager issuing versioned commands and consuming facts | Pipeline run/process state only |
| Generic | Identity/administration | Authentication and operator grant boundary | Identity references, grants, approved configuration references |
| Generic platform | Event delivery | Transports owner-created facts and commands | Outbox dispatch, DLQ/replay evidence; no business fact ownership |
| Generic platform | AI/model gateway | Provider ACL and task policy | Invocation policy/evidence; no editorial authority |
| Generic platform | Read model | Consumes facts from all contexts | Rebuildable projections only |
| Generic platform | Observability | Receives sanitized signals | Telemetry only |

Acquisition does not own overall pipeline progression. Workflow Operations does
not own articles or source receipts. Content owns editorial variants; Publishing
owns the approval and irreversible delivery ledger. Newsletter owns newsletter
versions but not article truth or X authorization.

## 3. Aggregate and invariant catalogue

| Context | Aggregate | Critical invariants | Local transaction contents |
| --- | --- | --- | --- |
| Acquisition | `SourcePolicy` | Only approved source/method/rate/access policy can be scheduled; versioned policy changes | Policy/version plus audit/outbox |
| Acquisition | `AcquisitionRun` | One idempotent run identity; bounded source batch; terminal reason is explicit | Run transition plus inbox/outbox; receipts are separate aggregate transactions |
| Acquisition | `RawItemReceipt` | Stable source/content identity; immutable provenance points to S3 hash | One receipt/reference plus inbox/outbox |
| Content | `Article` | Valid lifecycle transition; source revision and normalized hash preserved; approved state cannot be silently replaced | Article/variant changes plus inbox/outbox |
| Duplicate resolution | `DedupRun` | Input revision set frozen; algorithm/policy version recorded; terminal summary references bounded cluster decisions | Run transition/summary plus inbox/outbox |
| Duplicate resolution | `DedupCluster` | Membership changes are bounded; one primary decision per article revision | One bounded cluster/membership unit plus inbox/outbox |
| Publishing | `DailyPublication` | Draft/approval binds date, locale, content revision and hash; expired approval cannot deliver | Draft/approval plus inbox/outbox |
| Publishing | `PublicationAttempt` | Unique `(channel, account, contentHash, approvalId)`; no transition out of `posted`; `uncertain` requires reconciliation | Reservation/result/audit plus inbox/outbox |
| Publishing | `PublisherConnection` | OAuth subject/account binding and encrypted token version are consistent; refresh rotation is monotonic | Encrypted envelope/metadata plus audit/outbox |
| Newsletter | `NewsletterDocument` | Versions are immutable; item approval references an exact article revision | New version/approval plus inbox/outbox |
| CPO intelligence | `OperatorProfile` | License/source identity and provenance remain explicit | Profile/review plus outbox |
| CPO intelligence | `TariffSnapshot` | Money is integer minor/micro units plus currency; source/time/hash immutable | Snapshot/comparison plus inbox/outbox |
| Product catalog | `CatalogImport` | Import is idempotent; chunk validation completes before an atomic active-version pointer switch; rollback target remains immutable | Import/chunk status or active-version pointer plus inbox/outbox |
| Product catalog | `CatalogProduct` | Product identity/version/provenance is stable within one import revision | One product revision plus inbox/outbox; never the whole import |
| Workflow operations | `PipelineRun` | Command idempotency; stage transitions monotonic; every run reaches a terminal or review state | Run/command audit plus inbox/outbox |

No aggregate grows without bound. Large memberships and version histories use
bounded child items or S3 evidence, with domain limits and pagination.

## 4. State models

### Article

```text
accepted → normalized → enriched → deduped → review_needed → approved
                  ↘ rejected                 ↘ rejected
```

Reprocessing creates a new revision or explicit supersession. It does not mutate
already approved evidence invisibly.

### Pipeline run

```text
accepted → running(stage) → completed
                  ├───────→ needs_review
                  ├───────→ failed → recovering → running(stage)
                  └───────→ cancelled
```

Retries are stage commands with stable identities; they do not reset history.

### Daily publication approval

```text
drafted → pending_approval → approved
            ├→ rejected
            └→ expired
```

### Publication attempt

```text
requested → posting → posted
                 ├→ failed
                 └→ uncertain → reconciled_posted
                              └→ reconciled_not_posted
```

An attempt can be created only from a hash-bound, unexpired approval. Only
`reconciled_not_posted` can produce a separately approved new attempt.

## 5. Command catalogue

Commands are imperative, have one target owner, carry a stable command ID and
idempotency key, and are delivered to a named application handler/queue.

| Contract ID | Command | Owner | Produced by | Result/fact |
| --- | --- | --- | --- | --- |
| CMD-ACQ-001 | `source.policy.change.requested.v1` | Acquisition | `source-api` | policy changed/rejected |
| CMD-ACQ-002 | `acquisition.run.requested.v1` | Acquisition | Scheduler/Workflow | run accepted/completed/failed |
| CMD-CNT-001 | `content.process.requested.v1` | Content | Acquisition fact router | article normalized/rejected |
| CMD-DED-001 | `dedup.run.requested.v1` | Duplicate resolution | Content/Workflow | dedup completed/failed |
| CMD-AI-001 | `model.task.requested.v1` | Model gateway | Content/Newsletter | model task completed/rejected/failed |
| CMD-PUB-001 | `publication.prepare.requested.v1` | Publishing | Workflow/operator | publication prepared/rejected |
| CMD-PUB-002 | `publication.approve.requested.v1` | Publishing | authenticated operator | publication approved/rejected |
| CMD-PUB-003 | `publication.delivery.requested.v1` | Publishing | router consuming `publication.approved.v1` | delivery posted/failed/uncertain |
| CMD-NWS-001 | `newsletter.build.requested.v1` | Newsletter | Workflow/operator | version created/failed |
| CMD-CPO-001 | `cpo.sync.requested.v1` | CPO intelligence | Scheduler/operator | snapshot accepted/blocked/failed |
| CMD-CAT-001 | `catalog.import.requested.v1` | Product catalog | operator | import validated/activated/rejected |
| CMD-WFL-001 | `pipeline.run.requested.v1` | Workflow operations | `operations-api`/Scheduler | run accepted/terminal |
| CMD-WFL-002 | `pipeline.stage.retry.requested.v1` | Workflow operations | authorized operator | retry accepted/rejected |
| CMD-EVT-001 | `event.replay.requested.v1` | Event delivery | authorized operator | replay completed/rejected |

## 6. Target API operation BOM

The target publishes one `/v1` contract. These operation families are the
baseline; WP-0.1 maps every current route to one operation, temporary edge alias,
retained capability, companion, deferment, or retirement before G0.

| Operation ID | Method/path family | Type/function | Required scope | Idempotency/consistency |
| --- | --- | --- | --- | --- |
| `health.get` | `GET /v1/health` | platform read | public bounded response | No dependency details/secrets |
| `articles.list` | `GET /v1/articles` | query / `query-api` | `news:read` | Eventual projection; signed pagination token/freshness |
| `articles.get` | `GET /v1/articles/{articleId}` | query / `query-api` | `news:read` | Eventual projection plus exact revision |
| `cpo.stations.list` | `GET /v1/cpo/stations` | query / `query-api` | `cpo:read` | Eventual projection; bounded geo/filter page |
| `cpo.stations.get` | `GET /v1/cpo/stations/{stationId}` | query / `query-api` | `cpo:read` | Exact projection revision/freshness |
| `sources.create` | `POST /v1/sources` | command / `source-api` | `sources:admin` | Required idempotency key; Acquisition transaction |
| `sources.change` | `PATCH /v1/sources/{sourceId}` | command / `source-api` | `sources:admin` | Expected policy version |
| `articles.review` | `POST /v1/articles/{articleId}/reviews` | command / `content-api` | `editorial:review` | Article revision and unique review command |
| `publications.prepare` | `POST /v1/publications` | command / `publishing-api` | `publication:prepare` | Content revision/hash and idempotency key |
| `publications.approve` | `POST /v1/publications/{id}/approvals` | command / `publishing-api` | `publication:approve` | Exact content hash/version/expiry; actor-bound |
| `publications.get` | `GET /v1/publications/{id}` | query / `query-api` | `publication:read` | Projection with authoritative status link |
| `newsletters.create-version` | `POST /v1/newsletters/{id}/versions` | command / `newsletter-api` | `newsletter:edit` | Base version + idempotency key |
| `newsletters.approve` | `POST /v1/newsletters/{id}/approvals` | command / `newsletter-api` | `newsletter:approve` | Exact version/item revisions |
| `cpo.sync` | `POST /v1/cpo/syncs` | command / `cpo-api` | `cpo:admin` | `202`, source/scope/idempotency key |
| `catalog.import` | `POST /v1/catalog/imports` | command / `catalog-api` | `catalog:admin` | `202`, immutable object hash/import ID |
| `runs.start` | `POST /v1/runs` | command / `operations-api` | `pipeline:run` | `202`, required idempotency key/status URL |
| `runs.get` | `GET /v1/runs/{runId}` | query / `operations-api` | `pipeline:read` | Authoritative Workflow run state |
| `runs.retry-stage` | `POST /v1/runs/{runId}/stage-retries` | command / `operations-api` | `pipeline:recover` | Failed stage identity, actor/reason/idempotency |
| `events.replay` | `POST /v1/event-replays` | command / `operations-api` | `events:replay` | Original event reference, reason, target, unique replay ID |

Mutating APIs accept small metadata/typed references only. Large import/content
objects use a separately authorized, bounded upload flow and content hash; a
client never selects an arbitrary S3 key. Every command returns explicit
accepted/duplicate/conflict/validation/dependency outcomes.

## 7. Integration event catalogue

Facts are past tense and owned by the context whose transaction made them true.
The initial catalogue is deliberately small; internal step details remain local.

| Contract ID | Fact | Owner | Typical consumers | Ordering key |
| --- | --- | --- | --- | --- |
| EVT-ACQ-001 | `raw.item.accepted.v1` | Acquisition | Content, audit projection | raw item ID |
| EVT-ACQ-002 | `acquisition.run.completed.v1` | Acquisition | Workflow, operations projection | run ID |
| EVT-CNT-001 | `article.normalized.v1` | Content | Dedup, read model | article ID |
| EVT-CNT-002 | `article.review.state.changed.v1` | Content | Publishing/Newsletter projections | article ID |
| EVT-DED-001 | `dedup.run.completed.v1` | Duplicate resolution | Content, Workflow | run ID |
| EVT-PUB-001 | `publication.approved.v1` | Publishing | delivery command router, audit | publication ID |
| EVT-PUB-002 | `publication.delivery.resolved.v1` | Publishing | Workflow, read model, audit | delivery ID |
| EVT-NWS-001 | `newsletter.version.created.v1` | Newsletter | Workflow/read model | newsletter ID |
| EVT-CPO-001 | `cpo.tariff.snapshot.accepted.v1` | CPO intelligence | comparison/read model/editorial | operator ID |
| EVT-CPO-002 | `cpo.price.change.reviewed.v1` | CPO intelligence | notification/editorial | review ID |
| EVT-CAT-001 | `catalog.import.activated.v1` | Product catalog | read model/audit | import ID |
| EVT-WFL-001 | `pipeline.run.progressed.v1` | Workflow operations | progress/read model | run ID |
| EVT-WFL-002 | `pipeline.run.terminated.v1` | Workflow operations | operations/read model | run ID |

## 8. Canonical integration envelope

The Go design does not carry the Node envelope's ambiguous `version` field. A
migration adapter explicitly interprets legacy events by topic/producer and emits
the new envelope. Shadow compatibility tests cover every legacy producer.

```json
{
  "eventId": "opaque-id",
  "eventType": "article.normalized.v1",
  "schemaVersion": 1,
  "aggregateType": "Article",
  "aggregateId": "opaque-id",
  "aggregateVersion": 12,
  "occurredAt": "RFC3339 timestamp",
  "producer": "content",
  "correlationId": "opaque-id",
  "causationId": "opaque-id",
  "idempotencyKey": "stable-domain-key",
  "dataClassification": "internal",
  "payload": {}
}
```

Rules:

- `eventType` contains the contract major version. `schemaVersion` supports
  validation/migration tooling and never means aggregate version.
- `aggregateVersion` protects stale/out-of-order effects where relevant.
- The maximum event is deliberately below EventBridge/SQS limits. Large data is
  an immutable S3 reference with hash, media type, size, and data class.
- Unknown fields follow each contract's compatibility policy; invalid envelopes
  are quarantined before business code.
- Events contain no secret, access token, cookie, raw prompt, or unrestricted
  article body.

## 9. Package and compile-time boundaries

```text
cmd/<deployable>            composition only
  ↓
internal/<context>/adapters/inbound
  ↓
internal/<context>/application
  ↓
internal/<context>/domain

internal/<context>/adapters/outbound → application-owned ports
internal/platform/*                    reusable technical adapters only
contracts/*                            versioned transport contracts
```

Allowed domain dependencies are the standard library and explicitly accepted
shared-kernel primitives: opaque IDs, currency/money, locale, clock abstractions,
and correlation metadata. Context packages cannot import another context's
`internal` packages. Cross-context contracts live under `contracts` and use
primitive/contract types, not domain objects.

A repository-owned `go/analysis` fitness command fails CI for:

- AWS SDK, Lambda events, `net/http`, DynamoDB record, or provider SDK imports in
  domain/application packages.
- Context-to-context internal imports.
- Direct EventBridge/SQS/provider calls outside adapters.
- Persistence records or HTTP DTOs used as domain objects.
- Generic `utils`, `helpers`, `common`, `models`, or `services` dumping grounds.
- Package cycles or a `cmd` package containing business behavior.

## 10. Physical ownership mapping

| Context/capability | Inbound adapters | Application/domain | Outbound adapters | Authority |
| --- | --- | --- | --- | --- |
| Acquisition | `source-api`, scheduler, source queue | policy/run/receipt use cases | DynamoDB/S3, HTTP sources, outbox | acquisition table + raw S3 |
| Content | `content-api`, content queue | article/variant transitions | DynamoDB/S3, dedup/model command ports, outbox | content table + content S3 |
| Duplicate resolution | dedup queue | run/cluster decisions | DynamoDB, outbox | dedup table |
| Publishing | `publishing-api`, FIFO queue | approval/delivery ledger | DynamoDB/KMS, X adapter, outbox | publishing table |
| Newsletter | `newsletter-api`, queue | document/version behavior | DynamoDB/S3, model port, outbox | newsletter table + S3 |
| CPO intelligence | `cpo-api`, sync queue | snapshot/comparison behavior | DynamoDB/S3, EPDK/CPO ACL, outbox | CPO table + evidence S3 |
| Product catalog | `catalog-api`, import queue | import/product lifecycle | DynamoDB/S3, vendor ACL, outbox | catalog table + evidence S3 |
| Workflow operations | `operations-api`, pipeline starter | run/process manager | DynamoDB, Step Functions command adapter, outbox | workflow table |
| Read model | query API and projection queues | projection reducers | DynamoDB/S3 safe views | read-model table; rebuildable |

These stores become authoritative one context at a time. Before a context's
signed cutover, its AWS table/S3 objects are shadow evidence and Node/MongoDB
remains authoritative for that context.

## 11. DynamoDB access-pattern catalogue

| Query/command | Key/index design | Consistency/bound |
| --- | --- | --- |
| Aggregate by ID | `PK=<TYPE>#<id>`, `SK=META` | Strong for command reload; one item/bounded family |
| Aggregate versions/children | same PK, typed time/version SK | Bounded page; eventual for history |
| Due sources | `GSI1PK=DUE#<timeBucket>#<bucket>`, `GSI1SK=<nextRunAt>#<id>` | Eventual; fixed horizon/page |
| Raw receipts by source/time | `GSI2PK=SOURCE#<id>#<month>`, `GSI2SK=<observedAt>#<rawId>` | Eventual; time-bounded |
| Articles by state/time | bucketed state/day/hash GSI | Eventual; read-model preferred for UI |
| Publication uniqueness | conditional item `DELIVERY#<channel>#<account>#<contentHash>#<approvalId>` | Strong conditional write |
| CPO tariff history | `PK=OPERATOR#<id>`, `SK=TARIFF#<observedAt>#<snapshotId>` | Eventual history; exact snapshot by key |
| Workflow status/history | `GSI=RUNSTATUS#<state>#<day>#<bucket>` | Eventual; bounded time window |
| Pending outbox recovery | `GSI=OUTBOX#PENDING#<bucket>`, `SK=<nextAttemptAt>#<eventId>` | Eventual scan plus conditional claim |
| Inbox claim | `PK=INBOX#<consumer>#<eventId>`, unique conditional put | Same transaction as effect |

Exact attribute names, volume estimates, key buckets, and item-size budgets are
completed per context in Phase 0/1. No GSI is approved without its query fixture,
selectivity/skew estimate, and load test.

## 12. Current capability disposition

| Current capability | Target disposition | Reason/condition |
| --- | --- | --- |
| Dashboard static UI | Build separately; host on S3/CloudFront | Keeps backend repository Go-native |
| Existing REST/API route aliases | Map to canonical `/v1` at edge during a published window | Avoid permanent duplicate contracts |
| MongoDB authority | Retain until each context passes migration gate | No second writer/big bang |
| Passkeys | Migrate to Cognito WebAuthn after RP/origin/account-linking tests | AWS-native JWT path; explicit identity migration |
| Internal JWT/admin auth | Replace with Cognito scopes/operator grants | No shared application admin secret |
| DPoP | Retain only if threat/contract ADR requires it; implement conditional replay claim | JWT alone may be sufficient; no silent downgrade |
| X OAuth2 | Port into Publishing with KMS-encrypted dynamic token envelope | Token lifecycle must stay with delivery authority |
| Local LM Studio/Qwen | Retain as local development adapter | AWS must not depend on workstation/LAN |
| Hosted model providers | Port through model gateway; Bedrock preferred AWS adapter | Central policy/DLP/budget |
| Kafka/RabbitMQ | Replace target integration path with EventBridge/SQS | No measured MSK need; current Node remains unchanged until cutover |
| Redis/Elasticsearch projections | Do not port initially; rebuildable DynamoDB read model | Add only after measured query need |
| Business Intelligence MCP | Retain in Node/local read-only adapter or rebuild against read API later | No need for MCP in Lambda core |
| Editorial/Pipeline MCP STDIO | Retain as local operator adapters invoking versioned APIs | Preserves governed workflows without cloud MCP runtime |
| Stateful Streamable HTTP MCP | Companion App Runner/Fargate decision; deferred | Sessions/sampling/progress do not fit stateless Lambda path |
| Scraper improvement proposals | Port proposal-only model task; no implementation/deploy authority | Keeps AI advisory |
| Browser scraping | Isolated Fargate adapter if feed/API/HTTP path fails | Lambda package/duration/reliability boundary |
| EPDK read facade | First read-only pilot through strict ACL | Low-risk parity and security evidence |
| Pipeline scheduler | EventBridge Scheduler plus Workflow process manager | Durable accepted commands and explicit state |

The current [API catalogue](../current-platform/API_CATALOGUE.md) seeds a generated
route-to-operation migration matrix in Phase 0. Every route receives one of:
`port`, `edge-alias`, `retain`, `companion`, `defer`, or `retire`; omission is not
a disposition.

## 13. Collection-to-target migration map

The detailed map is generated from the authoritative collection inventory before
cutover. The context-level baseline is:

| Current MongoDB family | Target owner/store | Migration/reconciliation unit |
| --- | --- | --- |
| `sources`, raw items, source-worker receipts | Acquisition DynamoDB + raw S3 | policy versions, source IDs, raw hashes, acquisition terminal states |
| `articles` and editorial evidence | Content DynamoDB + content S3 | article ID/revision/hash/status/source reference |
| `dedup_*` | Dedup DynamoDB | run policy/version, cluster identity/membership hashes |
| `daily_posts`, `posted_news`, X approval/OAuth state | Publishing DynamoDB with KMS envelope | content/approval hash, delivery ID/status/provider ID/token version |
| `newsletter_documents` | Newsletter DynamoDB + S3 | document/version/item revision/approval hashes |
| `cpo_*` | CPO DynamoDB + evidence S3 | operator/license IDs, money/currency, observed time, source hash |
| `catalog_*` | Catalog DynamoDB + evidence S3 | import/product identity, activation and rollback evidence |
| `pipeline_runs`, pipeline command/audit state | Workflow DynamoDB | workflow run/stage/command IDs and terminal outcomes |
| outbox/dead-letter/replay collections | Context outbox/inbox plus AWS queues/audit export | event ID/schema/aggregate version/delivery/replay outcome |
| read/search/cache projections | Rebuildable target read-model table | source event/revision and projection version |

Per-context migration is: snapshot → transform with versioned code → write to an
isolated target → replay legacy deltas → shadow reads → freeze the single writer
briefly → drain/reconcile → switch authority → retain rollback delta/export →
close the rollback window. A transformation report records counts, hashes,
references, rejects, versions, timings, and approvers.

## 14. Contract compatibility and evolution

- HTTP contracts use explicit operation IDs and semantic compatibility tests.
- Event/command major versions appear in names. Additive compatible changes keep
  the major version; breaking semantics use a new contract and overlap window.
- Persisted item versions have deterministic migrators and golden fixtures.
- Producers deploy before consumers only when old consumers tolerate the new
  additive schema. Breaking changes use expand/migrate/contract.
- A Lambda rollback is permitted only while the older binary can read the active
  item/event versions.
- The legacy Node envelope translator is temporary, observable, and removed only
  after all required replay windows expire.

## 15. Domain verification gates

- Table-driven aggregate transition/invariant tests with deterministic clock and
  IDs.
- Property/fuzz tests for URLs, Unicode, X length, money, state machines, event
  decoding, and pagination tokens.
- Architecture/import fitness checks and cross-context IAM negative tests.
- Contract compatibility tests for every API, command, event, persisted item,
  UI serializer, and legacy envelope translation.
- Duplicate, out-of-order, stale-version, crash-before-ack, crash-after-effect,
  and replay tests proving one authoritative effect.
- Migration fixtures proving counts, hashes, references, rejects, freeze, switch,
  and rollback behavior.
- Model output cannot directly invoke an aggregate mutation; publication tests
  prove no model call occurs after approval.
