# Security, Reliability, and Operations Architecture

Status: Proposed production control baseline

Last reviewed: 2026-09-01

## 1. Operating model

Correctness, security, and recovery are properties of the full request/event/data
path, not properties of Lambda alone. A request may be acknowledged only after
the owning context commits its authoritative state and required outbox intent.
Telemetry failure cannot roll back that business transaction, while DynamoDB or
KMS failure causes sensitive mutations to fail closed.

Every alarm, permission, data class, backup, replay, approval, and conditional
resource has an owner and a tested runbook. Proposed SLO/RPO/RTO values remain
targets until production-shaped drills prove them.

## 2. Data classification and handling

| Class | Examples | Allowed stores | Logging/model policy | Baseline retention |
| --- | --- | --- | --- | --- |
| Public | Published article metadata, approved public CPO price | Read model, public asset bucket after approval | May log stable operation metadata; not full body | Product policy |
| Internal | Source policy, pipeline status, non-sensitive drafts | Context tables/private S3 | Hash/reference in logs; model only by approved task | Operational/product policy |
| Confidential | Unpublished content, detailed provenance, operator identity | KMS context table/private S3 | No body in logs; DLP before provider | Minimum required workflow/audit period |
| Restricted | OAuth tokens, provider secrets, passkey/account-linking evidence, security events | Secrets Manager or KMS-encrypted envelope; restricted audit store | Never in prompts/logs/events; access alarmed | Security/legal policy, minimized |

Latitude/longitude from public charging stations may be public facts, but user
location and personalized query history are separate personal data and are not
persisted unless a specifically approved use case requires them.

Deletion and retention are domain decisions. DynamoDB TTL is allowed for
expirable connections, challenges, caches, and inbox claims only when delayed
physical deletion is acceptable. TTL is not used as the sole legal deletion or
audit-retention mechanism.

## 3. Trust boundaries and threat model

![Security trust boundaries](diagrams/rendered/AwsServerlessSecurity.svg)

| Boundary | Primary threats | Controls |
| --- | --- | --- |
| Browser → CloudFront/API | credential theft, replay, injection, abuse, oversized payload | TLS, Cognito/passkeys, JWT issuer/audience/scope, WAF at supported edge, throttles, size/schema validation, exact CORS |
| API adapter → application | mass assignment, confused deputy, cross-context escalation | Explicit DTO→command mapping, subject/grant checks, context-scoped role, idempotency |
| Lambda → DynamoDB/S3 | cross-context access, tampering, stale write, data leak | Per-function IAM, KMS, condition expressions, generated keys, TLS, audit/negative tests |
| Context → event plane | forged event, schema confusion, duplicate/reorder, oversized body | Owner-only publish, strict envelope/schema, outbox, aggregate version, inbox, S3 hash reference |
| Event plane → consumer | poison message, replay abuse, fan-out amplification | Queue policy, batch limits, max concurrency, validation, DLQ, authorized replay, budgets |
| Lambda → source/EPDK/X | SSRF, DNS rebinding, redirect escape, WAF bypass, uncertain side effect | Exact host/path/method, private-IP/DNS checks, redirect deny, TLS, size/time/rate bounds, result ledger |
| Application → model | prompt injection, data exfiltration, runaway tokens/calls, unsafe output | Task allowlist, isolation tags, DLP, Bedrock Guardrails, schema/domain validation, one fallback, spend circuit, HITL |
| GitHub → AWS | malicious fork/ref, stolen key, supply-chain substitution | OIDC claim binding, protected environments, pinned actions, short sessions, signed content-addressed artifacts |
| Human operator → production | excessive privilege, untracked repair/replay, break-glass abuse | Identity Center/MFA, least privilege, named commands, reason/approval, CloudTrail, post-use review |

### WAF and API type decision

AWS WAF does not directly associate with API Gateway HTTP APIs. This package
therefore selects a Regional API Gateway REST API plus a directly associated WAF
web ACL for the production target. JWT/Cognito authorization, throttling, request
validation, size limits, and application authorization remain mandatory behind
WAF. CloudFront has a separate ACL when the dashboard edge needs a different
policy.

A lean HTTP API remains a Phase 0 comparison only. Adopting it requires an ADR
that accepts the missing direct WAF association and other REST-only capabilities,
updates the BOM/cost/threat model, and reruns all edge tests. Documentation never
claims HTTP API has direct WAF support.

## 4. Identity, authentication, and authorization

- Cognito User Pools is the proposed user identity provider. Passkeys/WebAuthn
  use an approved relying-party ID, exact origins, user verification policy, and
  account-recovery process. Passkey sign-in requires the Essentials or Plus
  feature plan rather than Lite; G0 selects the tier from threat-protection and
  cost requirements and records it in the cost worksheet.
- API Gateway validates JWT issuer, audience, expiry, and route scopes. The
  application checks subject, operator grant, command, resource/version, and
  approval policy again.
- Authorization is deny-by-default. Read, editorial review, source administration,
  replay, secret administration, CPO administration, and publication are separate
  grants.
- DPoP is retained only after an ADR proves the threat/compatibility need. If
  retained, replay claims are conditional DynamoDB writes and authorizer caching
  cannot bypass proof validation.
- OAuth callbacks use state/PKCE/issuer checks, exact redirect URI, short expiry,
  and single-use claims. Unavoidable short-lived protocol parameters in the
  callback query are redacted from access/application logs and never persisted.
  Credentials, access tokens, refresh tokens, and client secrets never appear in
  a URL. Dynamic X tokens are KMS-encrypted Publishing aggregate state; static
  client credentials remain in Secrets Manager.
- Break-glass sessions require MFA, short duration, incident/change reference,
  immediate notification, complete CloudTrail coverage, and post-use review.

## 5. IAM and KMS rules

1. One execution role per deployable or identical least-privilege deployment
   unit. Context APIs/workers cannot access another context's table or secret.
2. `query-api` has no business-table mutation, EventBridge publish, queue send,
   KMS decrypt for OAuth, or secret-read permission.
3. A context outbox dispatcher reads one stream, updates one context table's
   dispatch items, and calls only the named EventBridge bus.
4. X delivery alone can decrypt the dynamic publisher token and call the X
   adapter. Model workers cannot assume or pass that role.
5. CI roles cannot pass arbitrary roles. CloudFormation execution roles use
   permissions boundaries and exact stack/tag conditions.
6. KMS grants and encryption context distinguish application data, dynamic token
   envelopes, logs/audit, and release artifacts.
7. Secrets Manager/Parameter Store access is by exact ARN/path and environment.
8. IAM policy simulation plus real negative tests prove cross-context, secret,
   KMS, queue, and environment denial.

## 6. Secret and configuration lifecycle

| Kind | Store | Cache | Rotation/failure |
| --- | --- | --- | --- |
| Static provider/client secret | Secrets Manager | Bounded execution-environment TTL with version | Rotation owner; sensitive operation fails closed if no valid version |
| Dynamic X OAuth token | Publishing table KMS envelope | Never global plaintext; request-local only | Atomic monotonic token version; refresh uncertainty audited |
| Non-secret runtime policy | SSM Parameter Store or versioned config artifact | Bounded TTL with last-known-safe rules where approved | Invalid/new version rejected; policy version in evidence |
| Immutable deployment config | Lambda version environment/IaC | Runtime lifetime | Change creates a version and passes promotion |
| Cognito/JWT discovery keys | Issuer JWKS cache | Bounded by headers and fail-safe policy | Unknown key refresh; invalid issuer/audience fails closed |

No credential or token appears in source, `.env.example`, event, URL, deployment
receipt, log, trace, metric label, test artifact, or model prompt. OAuth callback
protocol values are short-lived, single-use, and redacted as described above.
Secret rotation and KMS denial are tested in staging.

## 7. External connector security

### Source and EPDK adapters

- Accept only typed domain query/filter objects; never a raw URL from clients or
  model output.
- Exact HTTPS scheme, host, port, path prefix, and method allowlists.
- Resolve DNS and reject loopback, link-local, private, metadata, multicast, and
  disallowed address ranges; revalidate redirects or disable them.
- TLS 1.2 or stronger with normal hostname/certificate validation. No insecure
  fallback or copied APK certificate identity.
- Bounded connect/headers/body/total timeouts and maximum compressed/decompressed
  response sizes.
- Rate/concurrency limits below upstream policy; robots/access rules preserved.
- Cookies, WAF challenge material, authorization headers, and raw certificates
  are never persisted or returned.
- `401`, `403`, `429`, TLS, DNS, timeout, schema, and size errors are distinct safe
  classifications. A blocked response is not a bypass signal.

### Publication provider

- Prepare and validate before approval; do not call a model after approval.
- Disable automatic create retries in the provider SDK.
- Use a stable business command identity and provider idempotency feature where
  available, but retain the local result ledger.
- Timeout/network/ambiguous 5xx after send becomes `uncertain`; no blind retry.
- Reconciliation has separate permission and records provider evidence.

## 8. AI security, workload amplification, and degradation

| Task | Max calls | Primary route | Fallback | Hard stop/HITL |
| --- | ---: | --- | --- | --- |
| Localization/translation/homologation | 2 total | deterministic/cache then approved model | one approved alternate/smaller model | schema/DLP/domain failure or budget → review |
| Newsletter refinement | 2 total | approved model | deterministic original version | no auto-publish |
| Scraper proposal | 1 | approved model | no proposal | no implementation/deploy tool |

Budgets cap input bytes, input/output tokens, wall time, retries, concurrent tasks,
calls per pipeline, and spend per run/day/month. Metrics track cache/deterministic
route, model/provider, latency, token use, rejection, fallback, quality acceptance,
and cost per accepted result. Exact-hash caching includes content revision,
locale, glossary, policy, prompt template, provider, and model. Semantic caching
of fresh news is disabled until a separate stale/cross-user risk decision.

Graceful degradation order is task-specific: deterministic rule/exact cache →
approved smaller/primary model → one fallback → review-needed/delayed → hard
stop. A provider or Guardrail outage never silently publishes unchecked output.

Bedrock Guardrails supplements application checks. Prompt/tool results and domain
side effects are not assumed safe merely because a guardrail passed.

## 9. Reliability patterns

### Transactions and concurrency

- Aggregate writes use expected-version condition expressions.
- Business uniqueness uses conditional items.
- Mutation, inbox claim, and outbox events commit atomically when they belong to
  one local invariant.
- Transaction cancellation is classified as conflict, duplicate, validation,
  throttling, or dependency failure; retries are bounded and jittered only for
  retryable classes.
- External effects use durable intent, reservation, result state, and
  reconciliation.

### Queue processing

- Visibility timeout exceeds function timeout plus bounded retry/backoff budget.
- Batch size is domain-safe; handlers return `ReportBatchItemFailures` so one
  poison record does not replay successful records.
- Maximum concurrency protects DynamoDB partitions, providers, budgets, and
  publication accounts.
- DLQ retention exceeds operational response time. Replay is a new authorized
  command referencing the immutable original; operators never edit payloads in
  place.
- FIFO is used only for publication/account ordering or another proven invariant.
  FIFO does not replace inbox/idempotency.

### Outbox recovery

- DynamoDB Streams is a wake-up path with limited retention, not the replay
  archive.
- Each context has a pending/next-attempt outbox index and a scheduled
  `outbox-reconciler-<context>`.
- If EventBridge accepts but dispatch status update fails, the stable event is
  sent again; destination inbox claims make it safe.
- Outbox records remain authoritative for the approved replay window. Immutable
  S3 exports include schema, hashes, counts, and chain/manifest evidence before
  table retention expires.
- Replay import validates owner, schema, hash, retention/legal policy, and
  destination compatibility.

## 10. SLO and SLI catalogue

Owners are role names resolved in the on-call roster. Missing data on expected
continuous signals is breaching; missing data on truly idle queues is non-breaching
only when a separate heartbeat/synthetic proves collection health.

| ID | SLI formula | Objective/window | Owner | Missing-data policy |
| --- | --- | --- | --- | --- |
| SLO-API-01 | successful eligible API requests / eligible requests | ≥99.5% / rolling 30d | API owner | Breach when synthetics also fail |
| SLO-API-02 | p95 integration latency for eligible API routes | <2s / 5m and 30d report | API owner | Breach during expected traffic; synthetic fallback |
| SLO-CMD-01 | p95 accepted-command latency | <500ms / 5m | Workflow owner | Breach during traffic |
| SLO-PIPE-01 | terminal bounded runs within 15m / accepted bounded runs | ≥99% / 30d | Workflow owner | Breach if accepted run exists without data |
| SLO-EVT-01 | p95 now−outbox occurredAt for dispatched events | <60s; oldest <5m | Event platform owner | Breach if heartbeat/outbox exists |
| SLO-Q-01 | oldest eligible queue message age | <2m BAU; workload-specific drain target | Consumer owner | Idle is healthy; heartbeat monitors poller |
| SLO-PROG-01 | p95 client send time−authoritative progress time | <5s when enabled | Experience owner | Polling/status must still pass |
| SLO-PUB-01 | duplicate irreversible publications | 0 | Publishing owner | Any occurrence is incident |
| SLO-AI-01 | accepted valid model results / attempted task results | Task-specific approved threshold | AI/content owner | Missing expected evidence fails release |
| SLO-REC-01 | successful scheduled restore drills / scheduled drills | 100% | Data/SRE owner | Missing report is failure |

Error budgets do not waive security, data-corruption, duplicate publication, or
audit requirements.

## 11. Metrics, logs, traces, and retention

### JSON log schema

Required fields: `timestamp`, `level`, `service`, `boundedContext`, `function`,
`functionVersion`, `coldStart`, `requestId`, `correlationId`, `causationId`,
`commandId`/`eventId` where applicable, `operation`, `outcome`, `durationMs`, and
stable `errorCode`.

Forbidden: credentials, tokens, cookies, OAuth query values, raw prompts/model
outputs, article bodies, user location, stack dumps containing payloads, and
unbounded external response bodies.

### Retention baseline

| Signal | Development | Staging | Production |
| --- | ---: | ---: | ---: |
| Application logs | 7 days | 14 days | 30 days |
| Debug traces | 3–7 days | 7 days | disabled or tightly sampled |
| Sampled traces | 7 days | 14 days | 14–30 days by cost/privacy decision |
| API/WAF/security operational logs | 14 days | 30 days | 90 days plus selected archive |
| Domain audit/deployment evidence | Policy-defined | Policy-defined | Policy/legal retention in authority store |

CloudWatch retention is explicit in IaC. High-cardinality IDs are log/trace
attributes, never metric dimensions. Article URLs, user IDs, event IDs, and
coordinates do not become dimensions.

## 12. Alarm catalogue

| Area | Required alarms | Response |
| --- | --- | --- |
| API/edge | 5xx, p95/p99 latency, auth denial anomaly, throttles, WAF blocks, canary failure | API/security runbook |
| Lambda | errors, throttles, timeout proximity, duration, concurrency, max memory where available | Function owner runbook |
| SQS | oldest age, visible/in-flight depth, DLQ >0, redrive failure | Consumer/event runbook |
| DynamoDB/Streams | throttle/system error, transaction cancellation anomaly, iterator age, stream failure destination | Data/event runbook |
| EventBridge/Scheduler | failed invocation, target DLQ, missed schedule heartbeat | Event/workflow runbook |
| Step Functions | failed, timed out, aborted, execution-age anomaly | Workflow runbook |
| Outbox/inbox | oldest pending, retry/dead count, duplicate rate anomaly | Outbox/replay runbook |
| Publication | any `uncertain`, duplicate identity conflict, OAuth refresh failure | Publishing incident |
| AI | latency/error/schema/DLP/guardrail rejection, token/call/spend budget, circuit open | AI/content runbook |
| Security | secret/KMS denial anomaly, break-glass use, Config/GuardDuty/Security Hub critical finding | Security response |
| Recovery/release | backup/restore failure, synthetic failure, canary/rollback failure, artifact signature failure | SRE/release incident |
| Cost | account/context daily/monthly anomaly, NAT/log/model spike | Owner throttles/circuit review |

Every alarm declares severity, threshold/window, missing-data behavior, owner,
notification destination, dedup key, and runbook URL. Warning alarms do not page
unless escalation criteria are met.

## 13. Failure matrix

| Failure | Required behavior | Recovery evidence |
| --- | --- | --- |
| DynamoDB unavailable | No mutation accepted; return retryable dependency error | No partial aggregate/outbox |
| S3 upload succeeds, transaction fails | Object remains invisible orphan | Lifecycle/reconciler deletes or adopts by exact hash |
| Conditional conflict | Reload/reject/bounded retry by command semantics | Invariant and version remain correct |
| Dispatcher unavailable | Outbox remains pending; stream/scheduler retry | Pending age returns below SLO |
| Event accepted, dispatch update fails | Stable duplicate is possible | Inbox makes redelivery a no-op |
| Consumer commits, SQS delete fails | Redelivery occurs | Inbox proves one business effect |
| Poison record | Valid records succeed; failed record retries then DLQ | Quarantine/replay audit |
| Stream record expires | Scheduled outbox scan remains possible | Missing event republished from outbox/export |
| Hot partition/throttling | Bounded concurrency/backoff; user/system sees explicit delay | Skew/capacity evidence and no authority loss |
| Step Functions task timeout | Stage idempotency protects retry; run becomes explicit failed/review state | Terminal run and retry audit |
| Model/Guardrail/provider unavailable | Deterministic/review/delay/hard stop by task policy | No automatic unchecked publication |
| EPDK/source `403` | Record blocked classification | No identity imitation or bypass |
| X timeout after create | `uncertain`; stop blind retry | Reconciliation resolves provider state |
| Cognito/KMS/Secrets failure | Sensitive operation fails closed | Recovery/rotation evidence |
| Projection loss | Authoritative writes continue | Projection rebuild from facts/state |
| Telemetry export failure | Business transaction continues; local/domain audit retained | Export recovers without duplicate business effect |
| Bad deployment | Canary stops/alias rolls back | Previous version passes contract/health; data stays compatible |
| Region impairment | No hidden active/active; operator restores/redeploys and declares authority | RTO/RPO drill and reconciliation |

## 14. Backup, restore, and disaster recovery

### Proposed recovery tiers

| Tier | Data | Proposed target pending drill | Mechanism |
| --- | --- | --- | --- |
| R1 | Publishing approvals/delivery ledger, dynamic connection state, workflow command audit | RPO ≤5m; RTO ≤4h | DynamoDB PITR/Backup, KMS, evidence export, tested restore/reconcile |
| R2 | Acquisition/content/newsletter/CPO/catalog authorities | RPO ≤15m; RTO ≤8h | PITR, S3 versioning, Backup/copy by policy |
| R3 | Read models/connections/caches | RPO from source events/state; RTO ≤8h or product SLO | Rebuild; TTL connections may be lost |

These values are proposals, not AWS service guarantees. Production approval
requires measured restore duration at representative volume and a documented
fallback if the target is missed.

Restore procedure:

1. Open incident/change and freeze affected writers.
2. Fence the former writer before enabling any replacement: block ingress,
   disable event-source mappings/schedules/state-machine starts, set relevant
   reserved concurrency to zero, and apply the approved IAM/SCP deny. Record and
   verify a new signed authority epoch. If the old Region cannot be proven
   fenced, do not activate a second writer; extend RTO instead of risking split
   brain.
3. Restore tables/buckets to isolated names/account/Region.
4. Validate KMS/access, schema versions, counts, hashes, references, aggregate
   invariants, inbox/outbox state, and audit manifests.
5. Replay only approved missing deltas with stable identities.
6. Run read/contract/security/load tests.
7. Conditionally advance the authority epoch, then update adapters/DNS/aliases
   through a reviewed change set and observe.
8. Preserve incident evidence and reconcile the former authority before reuse or
   deletion. Failback repeats the freeze, fence, delta, reconcile, and epoch
   sequence; an old Region is never simply brought back as a writer.

## 15. Capacity and quota controls

### Dated design limits and internal headroom

Baseline checked 2026-09-01. The deployment workflow queries Service Quotas and
selected provider/model quotas for the target account/Region and stores that
snapshot in the release evidence. Internal limits are intentionally lower.

| Service/path | AWS design limit used | Initial internal budget | Official source |
| --- | --- | --- | --- |
| Lambda | 900 s maximum; 128–10,240 MB; 6 MB synchronous request/response; 50 MB direct ZIP and 250 MB unzipped; regional concurrency commonly starts near 1,000 | Function-specific 10–180 s; ≤25 MB ZIP; payload DTO ≤256 KiB; ≥30% launch concurrency headroom | [Lambda quotas](https://docs.aws.amazon.com/lambda/latest/dg/gettingstarted-limits.html) |
| Regional REST API | 10 MB buffered payload; account/Region throttle and integration timeout are quota/config dependent | API body ≤256 KiB; command/query timeout 10 s; long work returns `202`; ≥30% throttle headroom | [REST response limits and timeout behavior](https://docs.aws.amazon.com/apigateway/latest/developerguide/response-transfer-mode.html), [API Gateway account quotas](https://docs.aws.amazon.com/apigateway/latest/developerguide/limits.html) |
| DynamoDB | 400 KiB item; transaction up to 100 unique actions and 4 MB in one account/Region; Streams retain 24 h | Item ≤256 KiB; transaction ≤50 actions/2 MB; stream alarm/recovery well before 24 h | [`TransactWriteItems`](https://docs.aws.amazon.com/amazondynamodb/latest/APIReference/API_TransactWriteItems.html), [Streams](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/Streams.html) |
| SQS/Lambda | SQS message ≤1 MiB; retention ≤14 days; Lambda standard batch up to 10,000 and FIFO 10, subject to 6 MB invocation | Contract ≤64 KiB or S3 reference; batch and visibility set per worker; DLQ retention 14 days | [SQS message quotas](https://docs.aws.amazon.com/AWSSimpleQueueService/latest/SQSDeveloperGuide/quotas-messages.html), [Lambda SQS configuration](https://docs.aws.amazon.com/lambda/latest/dg/services-sqs-configure.html) |
| EventBridge/Scheduler | `PutEvents` request <1 MiB; target retry can be bounded up to 24 h/185 attempts | Event ≤64 KiB or S3 reference; explicit max age/retries/DLQ; outbox remains recovery authority | [`PutEvents`](https://docs.aws.amazon.com/eventbridge/latest/APIReference/API_PutEvents.html), [target retry policy](https://docs.aws.amazon.com/eventbridge/latest/userguide/eb-rule-retry-policy.html) |
| Step Functions Standard | Execution up to one year; finite execution-history/service quotas apply | No indefinite approval wait; coarse workflow ≤2,000 transitions; explicit task/execution timeout/heartbeat | [workflow types](https://docs.aws.amazon.com/step-functions/latest/dg/choosing-workflow-type.html), [service quotas](https://docs.aws.amazon.com/general/latest/gr/step-functions.html) |
| KMS/Secrets/Cognito/Bedrock | Account/Region and feature/model quotas vary | Discover in G0/G5; ≥30% expected-peak headroom; hard application call/token/concurrency circuits | [Service Quotas](https://docs.aws.amazon.com/servicequotas/latest/userguide/intro.html), [Bedrock quotas](https://docs.aws.amazon.com/bedrock/latest/userguide/quotas.html) |

- The API and event internal body budgets exclude transport overhead; contract
  tests measure the serialized envelope and full SQS batch.
- An expected or replay peak above 70% of an adjustable quota opens the quota-
  increase work package before load/launch.
- A non-adjustable limit breach changes the design or partitions the bounded unit;
  it is not hidden behind retries.

- Reserve account concurrency for critical APIs only after measuring contention.
- Set worker maximum concurrency below table partition, provider, rate, and cost
  limits. Publication concurrency remains deliberately low.
- Alarm well before Lambda concurrency, API rate, DynamoDB, EventBridge, SQS,
  Step Functions, KMS, and Bedrock quotas.
- Queue-drain tests include peak ingress plus retry/replay traffic, not averages.
- Keep ZIPs and transactions below internal budgets, not merely AWS maxima.
- Avoid NAT, provisioned concurrency, semantic cache, search, and multi-Region
  features until their trigger and monthly ceiling are approved.
- Cost circuit breakers can pause non-critical model/acquisition work, but cannot
  discard accepted authority or bypass audit/reconciliation.

## 16. Production readiness gates

- Threat model, data classification, WAF/API choice, identity/passkey migration,
  route scopes, IAM/KMS, secrets, and egress are approved and negative-tested.
- Duplicate/crash/replay tests prove one authoritative effect for every mutating
  consumer.
- All SLOs have formulas, dashboards, owners, missing-data policy, and runbooks.
- Alarm delivery and escalation are tested; telemetry contains no prohibited data.
- Backup/PITR, isolated restore, outbox replay, projection rebuild, and regional
  procedure have signed evidence.
- AI call amplification, tokens, spend, fallback, DLP, quality, and human gates
  pass production-shaped fixtures.
- Publication timeout produces `uncertain`, never a duplicate retry.
- Canary and rollback work with active data/event versions.
- Expected/peak monthly cost and service quotas are approved for the selected
  Region.

## 17. Primary AWS control references

- [API Gateway REST versus HTTP features](https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-vs-rest.html)
- [Cognito passkey authentication](https://docs.aws.amazon.com/cognito/latest/developerguide/amazon-cognito-user-pools-authentication-flow-methods.html)
- [Cognito user-pool feature plans](https://docs.aws.amazon.com/cognito/latest/developerguide/cognito-sign-in-feature-plans.html)
- [IAM best practices](https://docs.aws.amazon.com/IAM/latest/UserGuide/best-practices.html)
- [GitHub OIDC roles](https://docs.aws.amazon.com/IAM/latest/UserGuide/id_roles_create_for-idp_oidc.html)
- [Lambda code signing](https://docs.aws.amazon.com/lambda/latest/dg/configuration-codesigning.html)
- [KMS key policies](https://docs.aws.amazon.com/kms/latest/developerguide/key-policies.html)
- [Secrets Manager best practices](https://docs.aws.amazon.com/secretsmanager/latest/userguide/best-practices.html)
- [Lambda VPC internet access](https://docs.aws.amazon.com/lambda/latest/dg/configuration-vpc-internet.html)
- [DynamoDB point-in-time recovery](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/PointInTimeRecovery.html)
- [AWS Backup for DynamoDB](https://docs.aws.amazon.com/aws-backup/latest/devguide/advanced-ddb-backup.html)
- [S3 security best practices](https://docs.aws.amazon.com/AmazonS3/latest/userguide/security-best-practices.html)
- [Bedrock prompt-attack guardrails](https://docs.aws.amazon.com/bedrock/latest/userguide/guardrails-prompt-attack.html)
