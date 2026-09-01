# AWS Serverless Bills of Materials

Status: Proposed procurement and provisioning baseline

Last reviewed: 2026-09-01

This document is the consolidated BOM for the proposed Go serverless repository.
It covers cloud resources, functions, data, eventing, identities, software,
tooling, observability, evidence, and cost inputs. Quantities are per environment
unless stated otherwise. `Required` means required for the production target;
`Conditional` means provision only after its activation condition is approved.

No floating software version, mutable image tag, or unqualified `latest` value is
an acceptable production BOM identity. Exact module versions, action commit SHAs,
tool checksums, Lambda ZIP hashes, SBOMs, and CloudFormation template hashes are
recorded in the new repository's release manifest.

## 0. Minimal pilot BOM

The first repository milestone does not provision the full-product BOM. Only the
approved read-only EPDK/CPO pilot and reliability slice are instantiated:

| Pilot item | Phase | Included resources | Explicitly absent |
| --- | --- | --- | --- |
| Repository harness | M1 | Go/SAM/tooling, OIDC dev role, artifact bucket, signing test, JSON logs, one health Lambda | Production credentials/data, X/model/newsletter/catalog functions |
| Reliability slice | M2 | One shadow CPO table with inbox/outbox, evidence S3 prefix, stream, context dispatcher/reconciler, EventBridge bus, one queue/DLQ, alarms, backup/restore fixture | Other context tables/queues/workers and external side effects |
| Read-only pilot | M3 | `cpo-api`/`query-api`, selected REST/WAF or measured HTTP comparison stack, Cognito test identity, EPDK fixture/live-authorized ACL, read-model projection | Production authority, mutation aliases, publication/OAuth/model secrets |

All later BOM rows have an activation milestone. SAM templates fail review if a
resource is provisioned before its milestone/ADR/requirement is active.

| BOM prefix/resource family | Earliest activation | Gate |
| --- | --- | --- |
| ORG/SEC release and account baseline, TOOL/ART harness | M1 | G1 |
| Pilot EDGE, FN-API-01/FN-API-06, one FN-EVT pair, pilot DATA/S3/EVT/Q/OBS/BAK slice | M1–M3 | G1–G3 |
| Acquisition FN/DATA/Q/source NET resources | M4 | G4 |
| Content/Dedup/AI FN/DATA/Q/AI resources | M5 | G5 |
| Newsletter/Publishing/X/SES resources and secrets | M6 | G6 |
| Remaining CPO/Catalog/Admin resources | M7 | G7 |
| Production backup copies, full alarms, canaries, and cut-over routing | M8–M9 | G8–G9 |
| Conditional VPC/NAT, WebSocket, companion runtime, cache/search/multi-Region | Only its explicit ADR/trigger | Named gate |

## 1. AWS organization and account BOM

| ID | Item | Quantity | Status | Owner/purpose |
| --- | --- | ---: | --- | --- |
| ORG-01 | AWS Organizations organization | 1 | Required where an organization is available | Account and SCP boundary |
| ORG-02 | Management account | 1 | Required | Billing, organization administration; no workloads |
| ORG-03 | Security/log-archive account | 1 | Recommended production baseline | Central audit and findings |
| ORG-04 | Development workload account | 1 | Required | Ephemeral/shared development stacks |
| ORG-05 | Staging workload account | 1 | Required | Production-shaped promotion and recovery rehearsal |
| ORG-06 | Production workload account | 1 | Required | Hosts only explicitly cut-over context authorities; remaining contexts stay authoritative in Node/MongoDB |
| ORG-07 | Workload organizational units | At least non-prod and prod | Required | SCP separation |
| ORG-08 | SCP baseline | One approved policy set per OU | Required | Deny unsupported Regions, public storage, broad IAM, and control-plane bypass |
| ORG-09 | AWS IAM Identity Center | 1 organization instance | Recommended | Human federation and permission sets |
| ORG-10 | AWS Budgets and cost-anomaly monitors | At least 1/account plus context tags | Required | Spend control and notification |

For a small existing AWS organization, ORG-02 and ORG-03 may already exist. The
architecture consumes them; it does not duplicate them.

## 2. Edge and identity BOM

| ID | AWS resource | Quantity | Status | Key configuration |
| --- | --- | ---: | --- | --- |
| EDGE-01 | Route 53 hosted zone/records | Existing zone plus records | Required for custom domains | Alias records; DNS changes audited |
| EDGE-02 | ACM certificates | 1 edge certificate plus API certificate as Region requires | Required | DNS validation and expiry alarm |
| EDGE-03 | CloudFront distribution | 1 | Required when dashboard is hosted | Private S3 origin, TLS, compression, bounded cache policies |
| EDGE-04 | S3 dashboard bucket | 1 | Required when dashboard is hosted | Block Public Access; CloudFront origin access control only |
| EDGE-05 | AWS WAF web ACL | 1 attached to the Regional REST API, plus CloudFront ACL when the UI needs separate policy | Required for public production | Managed baseline, rate, request-size, IP/reputation rules |
| EDGE-06 | Regional API Gateway REST API | 1 | Required production baseline | `/v1`, access logs, Cognito/Lambda authorizer, request validation, throttles, exact CORS, WAF association |
| EDGE-06A | API Gateway HTTP API | 0 initially | Conditional lean pilot alternative; cannot receive WAF directly | Requires an ADR that accepts the security/feature trade-off and updates pricing/tests |
| EDGE-07 | API Gateway WebSocket API | 1 | Conditional on measured push-progress need | `$connect`, `$disconnect`, progress only; polling fallback |
| EDGE-08 | Cognito User Pool | 1 | Required for AWS-native user identity | Essentials or Plus for passkeys/WebAuthn; token lifetimes and Plus threat protection by risk/cost decision |
| EDGE-09 | Cognito app client | One per trusted client type | Required | No client secret in browser; exact callbacks/logout URLs |
| EDGE-10 | Cognito custom domain | 1 | Recommended | Stable relying-party/custom sign-in domain |
| EDGE-11 | API Gateway stages/custom domains | One stage/domain per environment | Required | No shared production/non-production stage |

Shield Standard is inherent for supported edge services and does not require a
separate resource. Shield Advanced is conditional on business impact, DDoS risk,
support model, and cost approval.

## 3. Lambda function BOM

All functions use `Runtime: provided.al2023`, `Architectures: [arm64]`,
`Handler: bootstrap`, a published version, and a `live` alias. Each function has
an explicit log group, execution role, timeout, memory, ephemeral storage,
concurrency policy, tracing setting, alarms, and deployment preference.

### 3.1 Synchronous functions

| ID | Deployable | Initial instances | Authority/IAM scope | Initial memory / timeout |
| --- | --- | ---: | --- | --- |
| FN-API-01 | `query-api` | 1 | Read model and approved object reads only | 512 MB / 10 s |
| FN-API-02 | `source-api` | 1 | Acquisition commands/table | 512 MB / 10 s |
| FN-API-03 | `content-api` | 1 | Content commands/table | 512 MB / 10 s |
| FN-API-04 | `publishing-api` | 1 | Publishing commands/token envelope | 512 MB / 10 s |
| FN-API-05 | `newsletter-api` | 1 | Newsletter commands/table | 512 MB / 10 s |
| FN-API-06 | `cpo-api` | 1 | CPO commands/table | 512 MB / 10 s |
| FN-API-07 | `catalog-api` | 1 | Catalog commands/table | 512 MB / 10 s |
| FN-API-08 | `operations-api` | 1 | Workflow commands/status only | 512 MB / 10 s |

### 3.2 Worker functions

| ID | Deployable | Initial instances | Trigger | Initial memory / timeout |
| --- | --- | ---: | --- | --- |
| FN-WRK-01 | `pipeline-starter` | 1 | workflow command queue | 256 MB / 30 s |
| FN-WRK-02 | `source-scheduler` | 1 | EventBridge Scheduler | 256 MB / 10 s |
| FN-WRK-03 | `source-fetch-worker` | 1 | source SQS | 512–1,024 MB / 60 s |
| FN-WRK-04 | `content-worker` | 1 | content SQS | 1,024 MB / 120 s |
| FN-WRK-05 | `dedup-worker` | 1 | dedup SQS | 1,024 MB / 120 s |
| FN-WRK-06 | `llm-task-worker` | 1 | model-task SQS | 1,024–1,769 MB / 180 s |
| FN-WRK-07 | `draft-worker` | 1 | editorial SQS | 1,024 MB / 120 s |
| FN-WRK-08 | `newsletter-worker` | 1 | newsletter SQS | 512–1,024 MB / 120 s |
| FN-WRK-09 | `cpo-sync-worker` | 1 | CPO SQS/schedule | 512–1,024 MB / 120 s |
| FN-WRK-10 | `catalog-worker` | 1 | catalog SQS | 512–1,024 MB / 120 s |
| FN-WRK-11 | `x-delivery-worker` | 1 | publication FIFO SQS | 512 MB / 30 s |
| FN-WRK-12 | `progress-notifier` | 1 | progress SQS | 256 MB / 10 s; conditional |

### 3.3 Delivery and projection functions

| ID | Deployable pattern | Quantity rule | Scope |
| --- | --- | ---: | --- |
| FN-EVT-01 | `outbox-dispatcher-<context>` | One per authoritative context table | One stream/table and EventBridge `PutEvents` only |
| FN-EVT-02 | `outbox-reconciler-<context>` | One per authoritative context table | One table's pending-outbox index only |
| FN-EVT-03 | `projection-worker-<projection>` | One per independently scaled projection consumer | One input queue and one projection table/index family |
| FN-EVT-04 | `replay-controller` | 1 | Audited operator command; no arbitrary payload editing |
| FN-OPS-01 | canary/pre-traffic hook | One implementation, instantiated by release unit | Read-only release verification |
| FN-OPS-02 | post-traffic hook | One implementation, instantiated by release unit | Contract/synthetic verification |
| FN-OPS-03 | restore-reconciler | One implementation per restored data class | Counts, hashes, references, outbox/inbox consistency |

Memory values are hypotheses. Lambda Power Tuning and cost-per-success tests set
final values. Concurrency is reserved for user-facing APIs only when required for
their SLO; expensive/provider-facing workers always have maximum concurrency.

## 4. Authoritative data BOM

### 4.1 DynamoDB tables

| ID | Table | Authority | Required indexes/access paths | Protection |
| --- | --- | --- | --- | --- |
| DATA-01 | `acquisition` | Source policy, acquisition run, raw receipt, inbox/outbox | source ID; due-source buckets; raw-by-source/time; pending outbox | PITR, KMS, stream |
| DATA-02 | `content` | Article, variant, editorial state, inbox/outbox | article ID; status/time buckets; source/hash lookup; pending outbox | PITR, KMS, stream |
| DATA-03 | `dedup` | Cluster, membership, run, inbox/outbox | cluster ID; article membership; run status/time; pending outbox | PITR, KMS, stream |
| DATA-04 | `publishing` | Daily publication, approval, delivery attempt, OAuth envelope, inbox/outbox | publication date/locale; delivery identity; approval expiry; pending/uncertain; pending outbox | PITR, KMS, stream |
| DATA-05 | `newsletter` | Document, immutable version, item approval, inbox/outbox | document/version; publication state/time; pending outbox | PITR, KMS, stream |
| DATA-06 | `cpo` | Operator, tariff/station snapshot, provenance, comparison, inbox/outbox | operator/time; station/geobucket; price/change review; pending outbox | PITR, KMS, stream |
| DATA-07 | `catalog` | Product/import/migration state, inbox/outbox | product/vendor; import status/time; pending outbox | PITR, KMS, stream |
| DATA-08 | `workflow` | Pipeline run/process state, command audit, inbox/outbox | run ID; status/time buckets; idempotency; pending outbox | PITR, KMS, stream |
| DATA-09 | `read-model` | Rebuildable dashboard/search/detail projections | projection type/date/status/geobucket; source revision | PITR optional by rebuild RTO; KMS |
| DATA-10 | `connections` | WebSocket connection/subject/expiry | subject and expiry | Conditional; TTL; no business authority |

Outbox and consumer inbox items are co-located with the owning context when this
is required for one `TransactWriteItems`. Inbox TTL exceeds the maximum replay and
DLQ retention window. A consumer offset alone is not an inbox.

### 4.2 S3 buckets

| ID | Bucket purpose | Quantity | Data class and lifecycle |
| --- | --- | ---: | --- |
| S3-01 | Raw/content object authority | 1/environment | Private, versioned, KMS; lifecycle by source/content retention |
| S3-02 | Domain audit/evidence export | 1/environment or central destination | Private, KMS, optional Object Lock; policy retention |
| S3-03 | Static dashboard assets | 1/environment | Private origin, immutable hashes; old releases expired by policy |
| S3-04 | Access/security log destination | 1/account or central | Log-archive controls and restricted writers |
| S3-05 | Release artifact/SBOM/provenance store | 1 tooling or workload account | Content-addressed, versioned, KMS, signature policy |
| S3-06 | Restore/export staging | 1/environment or prefix in evidence bucket | Short retention; access limited to restore role |

Each bucket has Block Public Access, ownership enforcement, explicit lifecycle,
TLS-only policy, KMS policy, access logging where useful, deletion protection, and
environment/data-class tags.

### 4.3 Backup BOM

| ID | Resource | Quantity | Configuration |
| --- | --- | ---: | --- |
| BAK-01 | DynamoDB PITR | Every authoritative table | Enabled before writes |
| BAK-02 | AWS Backup vault | 1/environment | KMS, access policy, vault lock decision |
| BAK-03 | Backup plan | At least one per data tier | Schedule, retention, copy, restore-test selection |
| BAK-04 | Cross-account backup copy | Production data tiers | Conditional on approved RPO/RTO and residency |
| BAK-05 | Cross-Region copy/replication | Selected artifacts/audit/backups | Conditional; not active/active authority |
| BAK-06 | Restore-test plan and evidence | At least quarterly production-shaped drill | Isolated restore, duration, hashes/counts/references, sign-off |

## 5. Eventing and workflow BOM

### 5.1 Core resources

| ID | Resource | Quantity | Required configuration |
| --- | --- | ---: | --- |
| EVT-01 | Custom EventBridge bus | 1/environment | Resource policy, archive decision, schema ownership, alarms |
| EVT-02 | EventBridge rules | One per fact-to-consumer route | Exact source/detail type/schema version; SQS target |
| EVT-03 | EventBridge target DLQ | One per critical target/rule group | KMS, alarm, restricted replay |
| EVT-04 | EventBridge Scheduler group | 1/environment | Named schedules, flexible window decision, DLQ |
| EVT-05 | Pipeline Step Functions Standard state machine | 1 versioned definition | Coarse stages, explicit timeout/retry/catch, execution logging |
| EVT-06 | Approval Step Functions Standard state machine | 1 or integrated pipeline state machine | Conditional callback/wait pattern; expiry and cancellation |
| EVT-07 | Step Functions log group | One per state machine | Redacted execution data and retention |

### 5.2 Queue catalogue

Every standard queue has a redrive DLQ. Every Lambda event source uses bounded
batch size/window, visibility timeout greater than the function's total attempt
budget, maximum concurrency, and partial batch responses.

| ID | Queue | Type | Consumer |
| --- | --- | --- | --- |
| Q-01 | `pipeline-start` | Standard | `pipeline-starter` |
| Q-02 | `source-fetch` | Standard | `source-fetch-worker` |
| Q-03 | `content-process` | Standard | `content-worker` |
| Q-04 | `dedup-run` | Standard or FIFO only if measured ordering needs it | `dedup-worker` |
| Q-05 | `model-task` | Standard | `llm-task-worker` |
| Q-06 | `editorial-draft` | Standard | `draft-worker` |
| Q-07 | `newsletter-build` | Standard | `newsletter-worker` |
| Q-08 | `cpo-sync` | Standard | `cpo-sync-worker` |
| Q-09 | `catalog-import` | Standard | `catalog-worker` |
| Q-10 | `publication-delivery.fifo` | FIFO | `x-delivery-worker`; message group by channel/account |
| Q-11 | `projection-<name>` | Standard, one per consumer | `projection-worker-<name>` |
| Q-12 | `progress` | Standard | `progress-notifier`; conditional |
| Q-13 | `replay-command` | Standard | `replay-controller` |
| Q-14 | event-source failure destinations | One per critical stream mapping | Operator recovery path |

## 6. AI/model BOM

| ID | Item | Status | Boundary |
| --- | --- | --- | --- |
| AI-01 | Application `TaskGateway` port | Required | Provider-neutral, named tasks only |
| AI-02 | Amazon Bedrock Runtime adapter | Preferred AWS production adapter | Exact allowed model/inference profile and Region |
| AI-03 | Bedrock Guardrail | Required when Bedrock handles untrusted text | Prompt attack, content, sensitive information; version pinned |
| AI-04 | External hosted-model adapter | Conditional | Dedicated secret, egress allowlist, DPA/data classification approval |
| AI-05 | LM Studio/OpenAI-compatible local adapter | Development only | Loopback/LAN only; absent from deployed configuration |
| AI-06 | Exact-hash result cache items | Conditional by task | DynamoDB TTL; key includes source revision, policy, glossary, provider/model |
| AI-07 | Model run evidence | Required | Hashes, policy decision, tokens/cost, latency, model/version; no secrets/raw sensitive prompts in logs |
| AI-08 | Deterministic DLP/schema/domain validators | Required | Run before and after model; hard-stop authority |
| AI-09 | Human review state | Required for publication-sensitive tasks | Explicit actor, version, hash, expiry |

Allowed initial task contracts are `news.localize.v1`, `news.translate.v1`,
`news.homologate.v1`, `newsletter.refine.v1`, and `scraper.proposal.v1`. Each has
input/output schemas, timeout, token/call/spend budgets, quality fixture, fallback,
and stop conditions. `max_tokens=900` is a model-output budget, not an X length
rule.

## 7. Security and IAM BOM

| ID | Control/resource | Quantity | Required scope |
| --- | --- | ---: | --- |
| SEC-01 | Lambda execution roles | One per deployable or identical least-privilege unit | Exact table/index, bucket prefix, queue, secret, key, and API actions |
| SEC-02 | GitHub OIDC provider | One/account if not centrally managed | Exact organization/repository/ref/environment trust claims |
| SEC-03 | CI validation role | One/non-prod account | No deployment or production mutation |
| SEC-04 | Deployment roles | One/environment | CloudFormation deployment through protected environment |
| SEC-05 | CloudFormation execution roles | One stack family/environment | Permissions boundary; no pass-role wildcard |
| SEC-06 | Read-only operations role | One/account | Logs/metrics/status without secret or mutation access |
| SEC-07 | Replay/repair operator role | One/environment | Named commands only; reason and audit required |
| SEC-08 | Break-glass role | One/production | MFA, short session, alert, post-use review |
| SEC-09 | KMS application-data key | One/environment or approved data class | DynamoDB/S3/SQS/EventBridge evidence encryption |
| SEC-10 | KMS secret-envelope key | One/environment | Dynamic OAuth/token envelope only |
| SEC-11 | KMS audit/log key | One/account/central archive | Security/audit destinations |
| SEC-12 | KMS release-artifact key | One release account | Artifact/SBOM/provenance store and signer policy |
| SEC-13 | Secrets Manager secrets | One per static provider/client credential | Rotation owner, resource policy, access alarm |
| SEC-14 | SSM Parameter Store hierarchy | One hierarchy/environment | Non-secret dynamic configuration and ARNs |
| SEC-15 | CloudTrail organization/account trails | Organization baseline plus selected data events | KMS log archive, integrity validation, alarms |
| SEC-16 | AWS Config recorder/aggregator | One/account plus central aggregator | Required rules and drift evidence |
| SEC-17 | GuardDuty/Security Hub/Access Analyzer | Organization/account baseline | Findings routing and owner |
| SEC-18 | Amazon Inspector Lambda scanning | Production and staging | Dependency/package findings policy |
| SEC-19 | AWS Signer profile and Lambda code-signing config | One release profile plus protected functions | Production ZIP signature enforcement |
| SEC-20 | WAF logging destination | One web ACL | Redacted, retained, alertable |

Service Control Policies and permissions boundaries deny unmanaged Regions,
public S3, disabling audit controls, long-lived CI users, broad model/admin roles,
and production deployment outside the approved promotion role.

## 8. Network and external-integration BOM

| ID | Item | Status | Activation/configuration |
| --- | --- | --- | --- |
| NET-01 | Public AWS-managed Lambda networking | Required default | AWS APIs and bounded HTTPS; no inbound endpoint |
| NET-02 | Connector VPC | Conditional | Only when fixed egress/private endpoint is required |
| NET-03 | Private subnets | Conditional, at least two AZs | Connector functions only |
| NET-04 | NAT Gateway and Elastic IP | Conditional | Fixed allowlisted egress; cost and AZ failure accepted |
| NET-05 | VPC endpoints | Conditional | S3/DynamoDB gateway and interface endpoints by cost/threat model |
| NET-06 | Security groups/NACL/routes | Conditional with VPC | Least egress, IaC, flow-log decision |
| NET-07 | Route 53 Resolver/DNS controls | Conditional with controlled egress | DNS/private-IP rebinding checks remain in adapter |
| NET-08 | EPDK adapter policy | Required | GET-only exact host/path, TLS, redirect/private-IP/size controls |
| NET-09 | X/provider adapter policy | Required when enabled | Exact endpoint/method, short timeout, idempotency/uncertainty ledger |
| NET-10 | Source connector policies | Required | robots/access policy, user-agent, rate limits, response bounds |

No client certificate is copied from an APK. Any future mutual TLS credential
must be formally issued to this service and stored through a reviewed secret/key
policy.

## 9. Observability BOM

| ID | Resource/evidence | Quantity | Minimum configuration |
| --- | --- | ---: | --- |
| OBS-01 | CloudWatch log groups | One/function plus API/state machines | JSON, KMS decision, explicit retention, data-protection policy |
| OBS-02 | API Gateway access logs | One/stage | Request/correlation/status/latency; no tokens/body |
| OBS-03 | Embedded/custom metrics | Bounded set per service/context | No IDs/URLs/users as dimensions |
| OBS-04 | X-Ray traces or approved OTel path | Per function/stage | Sampled; errors retained; context propagated |
| OBS-05 | CloudWatch dashboards | At least platform, pipeline, publication, AI/cost | Owner and environment links |
| OBS-06 | CloudWatch alarms | One per named SLO/failure signal | Owner, severity, action, runbook URL |
| OBS-07 | CloudWatch Synthetics canaries | Public health/query and auth-critical paths | No production mutation |
| OBS-08 | SNS/EventBridge incident topics | At least warning and critical | Chat/pager integration and delivery alarm |
| OBS-09 | Domain audit records | Per sensitive command | DynamoDB/S3 authority, not CloudWatch logs |
| OBS-10 | Reconciliation reports | Per scheduled/incident run | Counts, hashes, missing/duplicate/stale evidence |
| OBS-11 | Cost and Usage Report/tag reports | One payer setup | Context/environment/cost-per-outcome analysis |

Required alarms cover API 5xx/latency/auth, Lambda error/throttle/duration/memory
and concurrency, SQS age/depth/DLQ, DynamoDB throttling/system/transaction
cancellation, stream iterator age, EventBridge failures, Step Functions failure,
outbox pending age, projection lag, model latency/schema/token/spend/circuit,
publication `uncertain`, backup/restore, canary, and budget anomalies.

## 10. Software/runtime BOM

Exact versions are selected and committed during repository bootstrap. The first
release manifest cannot contain ranges for production dependencies.

| ID | Component | Purpose | Version policy |
| --- | --- | --- | --- |
| SW-01 | Go toolchain | Build/test runtime | Exact supported stable version in `go.mod` toolchain and developer manifest |
| SW-02 | `github.com/aws/aws-lambda-go` | Lambda runtime/events | Exact module version and checksum in `go.sum` |
| SW-03 | `github.com/aws/aws-sdk-go-v2` plus required service modules | AWS outbound adapters | Exact minimal service modules; no v1 SDK |
| SW-04 | Go standard library `log/slog`, `net/http`, `encoding/json` | Logging, HTTP, JSON | Toolchain-pinned |
| SW-05 | OpenAPI 3 validator/generator selected by ADR | HTTP contract validation | Exact version; generated output drift checked |
| SW-06 | JSON Schema validator/generator selected by ADR | Event/command compatibility | Exact version; strict unknown-field policy |
| SW-07 | OpenTelemetry/ADOT modules | Conditional trace export | Exact version; package/latency budget |
| SW-08 | Testcontainers/DynamoDB Local helpers | Adapter tests only | Development dependency; emulator gaps documented |
| SW-09 | Unicode/X-length implementation | Deterministic publication limit | Fixture-pinned behavior; no model judgment |
| SW-10 | Internal architecture analyzer | Go package-boundary fitness | Repository-owned and tested |

Dependency admission requires ownership, license, vulnerability status, update
cadence, binary-size impact, cold-start impact, and a reason the standard library
or a small local package is insufficient.

## 11. Build, test, and CI/CD tooling BOM

| ID | Tool/action | Purpose | Pinning/evidence |
| --- | --- | --- | --- |
| TOOL-01 | AWS SAM CLI | Build/validate/package/deploy | Exact release/checksum in tool manifest |
| TOOL-02 | AWS CLI v2 | Deployment/query operations | Exact supported release in runner image |
| TOOL-03 | `gofmt`/`go vet` | Compiler-owned quality gates | Go toolchain version |
| TOOL-04 | `gofumpt`, `staticcheck`, `golangci-lint` | Style/static analysis | Exact versions/checksums |
| TOOL-05 | `govulncheck` | Go vulnerability analysis | Exact version; reviewed exceptions expire |
| TOOL-06 | CodeQL Go | SAST | GitHub action pinned to full commit SHA |
| TOOL-07 | gitleaks | Secret scanning | Exact binary/action digest |
| TOOL-08 | Syft or CycloneDX Go module tool | SPDX/CycloneDX SBOM | One selected by ADR, exact version |
| TOOL-09 | SLSA/GitHub artifact attestation tooling | Provenance | Pinned action and verified subject digest |
| TOOL-10 | AWS Signer | Lambda ZIP signing | Signer profile/version and code-signing config |
| TOOL-11 | `cfn-lint`, CloudFormation Guard, policy checks | IaC/schema/policy | Exact versions/rule pack hash |
| TOOL-12 | PlantUML | Architecture source/render parity | Pinned JAR checksum |
| TOOL-13 | Lambda Power Tuning | Memory/cost benchmark | Pinned deployment/version and deleted after use if temporary |
| TOOL-14 | `actions/checkout`, `actions/setup-go`, artifact actions | GitHub workflow building blocks | Full commit SHAs, not major tags |
| TOOL-15 | `aws-actions/configure-aws-credentials` | OIDC role assumption | Full commit SHA and exact trust policy |
| TOOL-16 | Dependabot/Renovate policy | Reviewed dependency/action updates | Grouping, tests, runtime-lifecycle issue automation |

## 12. Contract and artifact BOM

| ID | Artifact | Format | Producer/consumer |
| --- | --- | --- | --- |
| ART-01 | HTTP contract | OpenAPI 3.x | API adapters and clients |
| ART-02 | Command schemas | JSON Schema plus Go types | Named queue producer/consumer |
| ART-03 | Integration event schemas | JSON Schema plus examples | Context owner, EventBridge/SQS consumers |
| ART-04 | Persistence item schema/migration fixtures | Go records and golden fixtures | Context repository adapters |
| ART-05 | UI serializer fixtures | JSON golden files | `query-api` and dashboard |
| ART-06 | External-provider fixtures | Sanitized JSON/HTTP evidence | EPDK/X/source/model adapters |
| ART-07 | Lambda ZIP | Static Arm `bootstrap` | Release pipeline and Lambda version |
| ART-08 | SBOM | CycloneDX JSON or SPDX JSON | Security/release review |
| ART-09 | Provenance/attestation | Signed in-toto/SLSA-compatible statement | Promotion policy |
| ART-10 | Artifact manifest | JSON with commit, toolchain, hashes, modules, IaC | Every environment promotion |
| ART-11 | CloudFormation change set | AWS-native change record | Protected deployment |
| ART-12 | Deployment receipt | Signed JSON/Markdown evidence | Audit, incident, rollback |
| ART-13 | Reconciliation/restore report | Machine-readable plus summary | Migration and recovery approval |
| ART-14 | Architecture renders | PlantUML source plus deterministic SVG | Documentation gate |

## 13. Operations/runbook BOM

| ID | Runbook | Required proof |
| --- | --- | --- |
| RB-01 | API/Lambda error and throttle response | Alarm-to-owner routing and recovery test |
| RB-02 | Queue age, poison message, and DLQ replay | Partial batch, quarantine, authorized replay |
| RB-03 | Outbox stuck/duplicate/reconciliation | Stable event ID and safe redelivery |
| RB-04 | DynamoDB throttling/hot partition/conflict | Capacity/key diagnosis without invariant loss |
| RB-05 | DynamoDB/S3 backup and restore | Isolated restore and signed reconciliation |
| RB-06 | Model outage, guardrail rejection, and spend circuit | Deterministic/human fallback; no unsafe publish |
| RB-07 | EPDK/source block/403/rate limit | Explicit blocked state; no bypass |
| RB-08 | X `uncertain` publication | Provider reconciliation; no blind retry |
| RB-09 | Cognito/passkey/token incident | Revoke/session response and access audit |
| RB-10 | Secret/KMS failure or rotation | Fail closed for sensitive operation and recover |
| RB-11 | Bad release/canary rollback | Alias rollback and schema compatibility |
| RB-12 | Regional impairment | Restore/redeploy decision, DNS change, authority declaration |
| RB-13 | Cost anomaly/runaway fan-out | Concurrency/circuit controls and owner decision |
| RB-14 | Break-glass access | Approval, MFA, alert, command log, post-use review |

## 14. Cost BOM and worksheet

Prices are inputs, not constants in code or IaC. The estimate is recalculated for
the chosen Region and date before every environment approval.

| Cost component | Required input | Monthly formula |
| --- | --- | --- |
| Lambda requests | invocations by function | billable requests × regional request rate |
| Lambda duration | invocations × billed duration × configured memory | sum GB-seconds × Arm rate |
| Provisioned concurrency | configured GB and hours | conditional hourly plus invocation duration |
| REST/WebSocket API | messages/requests and payload increments | metered units × tier rate |
| DynamoDB | reads, writes, transactions, streams, storage, backups | operation/storage units × regional rates |
| S3 | storage by class, requests, retrieval, lifecycle, replication | usage × class/request/transfer rates |
| SQS/EventBridge/Scheduler | requests/events and payload chunks | metered operations × rates |
| Step Functions | Standard state transitions and execution logs | transitions × rate plus logs |
| CloudWatch/X-Ray | log ingestion/storage/query, metrics, alarms, traces, canaries | each metered category × rate |
| Cognito | monthly active users and feature tier | MAU/features × rate |
| KMS/Secrets Manager | keys, API calls, secrets | resources/calls × rate |
| WAF | web ACL, rules, requests, logging | resources/requests × rate |
| NAT/VPC endpoints | gateway hours, bytes, endpoint hours/data | conditional; often dominant at low traffic |
| Bedrock/external AI | input/output tokens, guardrails, retries | task route usage × provider rates |
| Backup/transfer/support | protected GB, copies, restores, egress, support plan | usage × rates |

The user's lean HTTP API comparison remains useful for Phase 0. For 100,000 small
HTTP API requests, before free allowances and excluding every other service,
using the dated public rates on the [Lambda pricing page](https://aws.amazon.com/lambda/pricing/)
and [API Gateway pricing page](https://aws.amazon.com/api-gateway/pricing/):

```text
Lambda duration: 100,000 × 0.125 GB × 0.010 s = 125 GB-s
Arm duration:    125 × $0.0000133334              = $0.001666675
Lambda requests: 0.1M × $0.20/M                  = $0.02
HTTP API:        0.1M × about $1.00/M             = about $0.10
Lean HTTP API subtotal:                               about $0.12167
```

The selected production REST API uses the applicable REST request rate instead
(the [API Gateway pricing page](https://aws.amazon.com/api-gateway/pricing/)
shows the Region- and tier-specific rate), and the
[AWS WAF pricing page](https://aws.amazon.com/waf/pricing/) separately meters the
web ACL, rules, requests, logging, and optional managed-rule groups. The Lambda
free allowance may reduce the Lambda portion to zero for an eligible account; it
does not make the rest of the architecture free. CloudWatch log ingestion,
storage, queries, metrics, alarms, traces, and retention are recalculated from
the selected Region's current pricing rather than copied into this document as a
timeless rate.

Every resource is tagged with `application`, `bounded-context`, `environment`,
`owner`, `cost-center`, `data-class`, `managed-by`, and `recovery-tier`. Cost
reports track cost per accepted command, completed pipeline, processed article,
CPO snapshot, model task, and approved publication—not only cost per request.

### Required environment scenario worksheet

Gate G0 fills every `{input}` from workload evidence for the selected Region and
pricing date. Blank cells block approval; invented request volumes are not an
architecture estimate.

| Environment/scenario | API requests | Pipelines/articles | Async events/messages | DynamoDB R/W + GB | S3/log GB | Model tokens/tasks | Fixed WAF/NAT/security | Monthly total/ceiling |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Development low/base/peak | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{calculated}` |
| Staging low/base/peak | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{calculated}` |
| Production low | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{calculated}` |
| Production expected | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{calculated}` |
| Production peak/replay | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{calculated}` |

Each calculation records service, Region, pricing date/source, free-tier
treatment, discounts, low/expected/peak quantity, unit, unit price, estimate,
budget/anomaly alarm, service quota/headroom, and owner. NAT, WAF, security,
backup, support, and CI fixed costs remain visible even at zero application load.

## 15. Explicitly excluded initial BOM

The first implementation contains no EKS, MSK/Kafka, OpenSearch, ElastiCache,
DAX, Aurora, DocumentDB, AppSync, Neptune, Redshift, SageMaker endpoint, permanent
GPU instance, Lambda container image, VPC on every function, or multi-Region
active/active write path. Adding one requires a measured bottleneck, ownership,
failure/cost analysis, migration and rollback plan, ADR, and updated BOM.

## 16. BOM acceptance checklist

- Every provisioned row has an IaC logical ID, owner, environment, data class,
  deletion policy, recovery tier, cost tag, and least-privilege role.
- Every software/tool row has an exact version/digest, license, vulnerability
  result, update owner, and checksum in the release manifest.
- Every function has a timeout, memory, concurrency, queue/API budget, log group,
  alarms, runbook, alias, and code-signing policy.
- Every table/index maps to a documented command/query and tested key
  distribution.
- Every queue has producer, consumer, schema, retention, visibility, retry, DLQ,
  replay, and idempotency policy.
- Every secret/key has rotation, recovery, deletion, and denied-access tests.
- Every cost-bearing conditional resource has an explicit activation decision.

## 17. Primary AWS BOM and pricing references

- [Lambda quotas](https://docs.aws.amazon.com/lambda/latest/dg/gettingstarted-limits.html)
- [Lambda pricing](https://aws.amazon.com/lambda/pricing/)
- [API Gateway REST versus HTTP features](https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-vs-rest.html)
- [API Gateway pricing](https://aws.amazon.com/api-gateway/pricing/)
- [AWS WAF pricing](https://aws.amazon.com/waf/pricing/)
- [DynamoDB constraints](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/Constraints.html)
- [`TransactWriteItems` limits and semantics](https://docs.aws.amazon.com/amazondynamodb/latest/APIReference/API_TransactWriteItems.html)
- [DynamoDB Streams retention](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/Streams.html)
- [DynamoDB pricing](https://aws.amazon.com/dynamodb/pricing/)
- [SQS message size and retention quotas](https://docs.aws.amazon.com/AWSSimpleQueueService/latest/SQSDeveloperGuide/quotas-messages.html)
- [Lambda SQS event-source configuration](https://docs.aws.amazon.com/lambda/latest/dg/services-sqs-configure.html)
- [`PutEvents` request limit](https://docs.aws.amazon.com/eventbridge/latest/APIReference/API_PutEvents.html)
- [EventBridge target retry policy](https://docs.aws.amazon.com/eventbridge/latest/userguide/eb-rule-retry-policy.html)
- [EventBridge pricing](https://aws.amazon.com/eventbridge/pricing/)
- [Step Functions workflow types](https://docs.aws.amazon.com/step-functions/latest/dg/choosing-workflow-type.html)
- [Step Functions quotas](https://docs.aws.amazon.com/general/latest/gr/step-functions.html)
- [Cognito passkey authentication](https://docs.aws.amazon.com/cognito/latest/developerguide/amazon-cognito-user-pools-authentication-flow-methods.html)
- [Cognito user-pool feature plans](https://docs.aws.amazon.com/cognito/latest/developerguide/cognito-sign-in-feature-plans.html)
- [Lambda code signing](https://docs.aws.amazon.com/lambda/latest/dg/configuration-codesigning.html)
- [KMS pricing](https://aws.amazon.com/kms/pricing/)
- [Secrets Manager pricing](https://aws.amazon.com/secrets-manager/pricing/)
- [VPC pricing](https://aws.amazon.com/vpc/pricing/)
- [AWS Backup pricing](https://aws.amazon.com/backup/pricing/)
- [Bedrock pricing](https://aws.amazon.com/bedrock/pricing/)
