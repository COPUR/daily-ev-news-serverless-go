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

Data classification and authority scope are independent. Every item/object is
also `TenantScope` or explicit `PlatformScope`; public classification does not
make tenant-owned data platform-shared. Platform reference tables/buckets are
permissioned separately from pooled tenant-wildcard stores where required.

## 3. Trust boundaries and threat model

![Security trust boundaries](diagrams/rendered/AwsServerlessSecurity.svg)

| Boundary | Primary threats | Controls |
| --- | --- | --- |
| Browser → CloudFront/API | credential theft, replay, injection, abuse, tenant-ID override, oversized payload | TLS, Cognito/passkeys, JWT issuer/access-token/client/scope checks, membership/lifecycle/placement checks, WAF, hard tenant admission, size/schema validation, exact CORS |
| API adapter → application | mass assignment, IDOR, confused deputy, cross-context/tenant escalation | Explicit DTO→command mapping, trusted `TenantContext`, scope-first port, subject/grant/resource checks, scoped idempotency |
| Lambda → DynamoDB/S3 | cross-context/tenant access, unscoped GSI/scan, prefix escape, tampering, stale write, data leak | Per-function IAM, typed tenant-leading keys/indexes, generated object keys, no tenant scan, KMS/TLS, paired-tenant tests |
| Context → event plane | forged/mis-scoped event, schema confusion, duplicate/reorder, oversized body | Owner-only publish, discriminated scope/epoch schema, outbox-key match, aggregate version, scoped inbox, S3 hash reference |
| Event plane → consumer | poison message, replay abuse, fan-out amplification | Queue policy, batch limits, max concurrency, validation, DLQ, authorized replay, budgets |
| Lambda → source/EPDK/X | SSRF, DNS rebinding, redirect escape, WAF bypass, uncertain side effect | Exact host/path/method, private-IP/DNS checks, redirect deny, TLS, size/time/rate bounds, result ledger |
| Application → model | prompt injection, data exfiltration, runaway tokens/calls, unsafe output | Task allowlist, isolation tags, DLP, Bedrock Guardrails, schema/domain validation, one fallback, spend circuit, HITL |
| GitHub → AWS | malicious fork/ref, stolen key, supply-chain substitution | OIDC claim binding, protected environments, pinned actions, short sessions, signed content-addressed artifacts |
| Human operator → production | excessive privilege, untracked repair/replay, break-glass abuse | Identity Center/MFA, least privilege, named commands, reason/approval, CloudTrail, post-use review |
| Noisy tenant → shared cell | concurrency, partition, queue, provider or spend exhaustion | Tenant admission/reservations, fair queues/work classes, bounded concurrency/batches, cell circuits, skew alarms and placement trigger |

### WAF and API type decision

AWS WAF does not directly associate with API Gateway HTTP APIs. This package
therefore selects a Regional API Gateway REST API plus a directly associated WAF
web ACL for the production target. JWT/Cognito authorization, throttling, request
validation, size limits, and application authorization remain mandatory behind
WAF. CloudFront has a separate ACL when the dashboard edge needs a different
policy.

Cognito is a separate public request boundary: one identity-specific regional
web ACL is associated directly with the user pool for managed-login and Cognito
API requests. API Gateway/CloudFront ACL association does not protect it.
Identity rate/IP/reputation/bot controls, flow-compatible challenge behavior,
redacted WAF logs and alarms are tested against sign-in, passkey and recovery
flows.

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
- The user pool is created with `DeletionProtection=ACTIVE`, CloudFormation
  `DeletionPolicy: Retain` and `UpdateReplacePolicy: Retain`. The AWS Config
  deletion-protection rule plus drift/change alarms detects weakening; deletion
  requires a separately approved destructive runbook and cannot be hidden in a
  routine stack update.
- The REST Cognito authorizer validates signature, issuer, expiry and route
  scopes. The application or approved Lambda authorizer additionally requires
  `token_use=access` and an allowed access-token `client_id`; `aud` is validated
  only when the selected flow deliberately issues it. The application derives
  one request-local `TenantContext` and checks immutable
  tenant claim, current membership/version, tenant lifecycle/epoch, placement,
  server-issued `recovery_auth_epoch`, entitlement, subject/grant, command,
  resource/version, and approval policy for tenant-bound human/M2M business
  tokens. A bootstrap token carries no tenant/membership/grant/placement or
  tenant `recovery_auth_epoch`; it binds only ActorContext, exact bootstrap
  client/class and current environment/issuer `identity_recovery_generation`.
  Missing/stale class-appropriate generation or epoch fails before access.
- One business access token selects one tenant membership. A multi-tenant subject
  switches by receiving a new business token. A separately allowed, short-lived
  bootstrap token supplies only `ActorContext` and can call only exact-subject
  membership discovery/selection against the derived projection; every business
  route denies it. Tenant claims are server-controlled; a body, query,
  path or header can only be equality-checked and never overrides authority.
  Missing tenant context is rejection on business routes, not platform
  administration.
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
- Platform-admin and break-glass sessions use a separately allowed client/grant
  and require MFA, short duration, explicit target `DataScope`, incident/change reason,
  immediate notification, complete audit/CloudTrail coverage, and post-use
  review. A tenant administrator has no wildcard tenant operation.

## 5. IAM and KMS rules

1. One execution role per deployable or identical least-privilege deployment
   unit. Context APIs/workers cannot access another context's table or secret.
2. `query-api` has no business-table mutation, EventBridge publish, queue send,
   KMS decrypt for OAuth, or secret-read permission.
3. A context outbox dispatcher reads one stream, updates one context table's
   dispatch items, and calls `PutEvents` only on the exact custom-bus ARN with
   explicit `EventBusName`. Its role uses `ForAllValues:StringEquals` for the
   context's fixed `events:source` and `events:detail-type` sets, requiring every
   entry in a multi-entry request to match; application roles are
   denied the default bus, including omitted-name fallback.
   Tenant Management protected/control facts are the explicit exception: no
   semantic dispatcher has DATA-11/16/18 stream GetRecords. FN-EVT-15/16 read one physical metadata-only
   DATA-23 fact lane and publish one fixed source/detail-type/custom bus; actual
   protected/sibling stream sentinels and publish/log exfiltration tests fail.
   R1 DATA-12 usage remains a safe scoped FN-EVT-01/02 context outbox with no
   protected-store access.
4. The account/Region default bus is reserved for native AWS service events and
   has no cross-account `PutEvents` resource-policy grant. AWS reserves the
   `aws.*` source namespace; exact service-source/detail filters establish that
   origin, while default-bus workload denial and exact rule/source-account
   target policies provide defense in depth.
5. A direct SQS queue never asks a body field to identify an authorized producer.
   Heterogeneous producer classes use separate queues/resource policies/event-
   source mappings, and the consumer binds the immutable queue ARN to one closed
   schema before parsing. A deliberately shared result queue instead requires a
   release-pinned cryptographic attestation and verifies it before claiming work.
   Every EventBridge SQS target and EventBridge target DLQ is encrypted with an
   allowlisted customer-managed symmetric KMS key; an AWS-owned SQS key/default
   is rejected. Its key policy grants `events.amazonaws.com` only
   `kms:Decrypt`/`kms:GenerateDataKey` for the approved source account/rule family,
   while the queue policy grants `sqs:SendMessage` only from the exact rule ARN
   plus `aws:SourceAccount`. IaC and a real delivery/DLQ probe prove both policies.
6. X delivery alone can decrypt the dynamic publisher token and call the X
   adapter. Model workers cannot assume or pass that role.
7. Receipt-preflight and post-receipt capabilities never coexist in one Lambda
   role. FN-WRK-11A/13A/15A/18A and FN-OPS-03A may write only their pending/ORCH
   state and exact intent lane; tenant-control A roles cannot raw-write AUTH,
   ERASURE or SECJOURNAL. Each tenant-control B continuation consumes one exact
   Q-31 and may invoke only its immutable FN-WRK-29 alias; it cannot raw-write
   protected state, invoke unqualified/version/sibling aliases, create/send
   Q-30 or consume original/cross-action lanes. FN-WRK-29 is the sole protected
   writer and has no queue/provider/fence/business authority. Commands are
   committed as one DATA-22 single-target or frozen-manifest control intent;
   action-specific FN-WRK-30 pages leaves and exact FN-EVT-13/14 roles alone send
   fixed queues. Shared packages are allowed; functions/roles are not.
8. CI roles cannot pass arbitrary roles. CloudFormation execution roles use
   permissions boundaries and exact stack/tag conditions.
9. KMS grants and encryption context distinguish application data, dynamic token
   envelopes, logs/audit, and release artifacts.
10. Secrets Manager/Parameter Store access is by exact ARN/path and environment.
11. IAM policy simulation plus real temporary-role credentials prove cross-
   context, secret, KMS, queue and environment denial. Tenant-api and every A/B
   role actually attempt UpdateItem/TransactWrite on AUTH/ERASURE/SECJOURNAL
   partition keys and must receive AccessDenied; each caller also fails
   unqualified/version/sibling FN-WRK-29 alias invocation. DATA-22 stream
   sentinels prove a dispatcher invocation never receives DATA-11 protected or
   sibling-lane records, and real queue/KMS probes prove only its fixed lane.
12. A shared Lambda execution role does not enforce DynamoDB rows per tenant.
   Tenant isolation is mandatory in typed application/repository contracts and
   negative tests. Tenant-tagged STS plus `dynamodb:LeadingKeys` is Conditional
   on a latency/quota/cache/cost ADR; one domain/repository batch or transaction
   cannot mix tenants. A fair-queue SQS delivery may contain independently
   validated tenant records, which use isolated per-record state and partial-
   batch failure responses.
13. Tenant object prefixes and encrypted publisher connections are derived from
    verified context. Platform reference stores have separate read/write roles;
    tenant wildcards never include platform authority.

## 6. Secret and configuration lifecycle

| Kind | Store | Cache | Rotation/failure |
| --- | --- | --- | --- |
| Static provider/client secret | Secrets Manager | Bounded execution-environment TTL with version | Rotation owner; sensitive operation fails closed if no valid version |
| Dynamic X OAuth token | Publishing table KMS envelope | Never global plaintext; request-local only | Atomic monotonic token version; refresh uncertainty audited |
| Tenant membership/entitlement/placement | Tenant-control authority and nonce/request-bound versioned `TenantAccessDecision` from one bounded `TransactGetItems` (or version-fenced equivalent) over IAM/SigV4-authenticated internal invocation | No reusable response cache; retain only inside the originating request/command evaluation | Principal/scope/grant/nonce/version/epoch mismatch, replay, suspension, unknown placement or admission outage fails closed; DATA-15 is bootstrap-only |
| Non-secret runtime policy | SSM Parameter Store or versioned config artifact | Bounded TTL with last-known-safe rules where approved | Invalid/new version rejected; policy version in evidence |
| Immutable deployment config | Lambda version environment/IaC | Runtime lifetime | Change creates a version and passes promotion |
| Cognito/JWT discovery keys | Issuer JWKS cache | Bounded by headers and fail-safe policy | Unknown key refresh; invalid issuer/audience fails closed |

No credential or token appears in source, `.env.example`, event, URL, deployment
receipt, log, trace, metric label, test artifact, or model prompt. OAuth callback
protocol values are short-lived, single-use, and redacted as described above.
Secret rotation and KMS denial are tested in staging.
Tenant connection envelopes bind `TenantId`, provider subject/account, policy
version and encryption context. No execution-environment global may retain
tenant plaintext or authorization state across invocations.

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

### Untrusted object validation

- Multipart completion exposes only an exact versioned, non-claimable S3-09
  candidate. A trusted capability broker reloads its authoritative reservation,
  mints a very short-lived bucket/key/version presigned GET under static query-
  auth/signature-age policy and passes it directly to the sandbox; neither raw
  key nor URL transits the supervisor and the broker never parses bytes.
- The hostile-input sandbox receives that one capability in a no-NAT/no-IGW VPC.
  The function is created with immutable Lambda
  `TenancyConfig.TenantIsolationMode=PER_TENANT`; the broker supplies only the
  tenant ID from its strong candidate reload as Lambda's invocation tenant-ID.
  No execution environment is reused across tenant IDs, and provisioned
  concurrency, SnapStart and Function URLs are prohibited. Tenant-ID selects
  isolation but conveys no domain authority. Its runtime role has no
  application, Logs, EC2, S3, queue, table, KMS, model or
  secret permission. VPC-attachment permissions are deploy-time only and are
  detached before alias activation. Its response is capped at 4 KiB and remains
  untrusted. FN-WRK-24 alone consumes it under a closed
  `additionalProperties=false` schema, exact nonce/candidate-hash/profile match,
  and fixed enum/boolean/bucketed-counter fields. It constructs a new sanitized
  DTO from trusted identity and validated categories; filenames, snippets,
  errors, arbitrary strings/maps/arrays and unknown fields are forbidden. Any
  invalid/oversize body is discarded without logging or persistence and becomes
  fixed `SANDBOX_UNKNOWN`. Raw output can never sign, enqueue, copy, promote or
  establish structural safety by itself.
- AmazonProvidedDNS cannot be filtered with security groups or NACLs. NET-14
  therefore associates a fail-closed Resolver DNS Firewall rule group to NET-13:
  allow only the broker-pinned exact regional virtual-hosted S3 A/AAAA name,
  with `TRUST_REDIRECTION_DOMAIN` only for that rule's in-query AWS CNAME chain, then
  block `*`; direct CNAME-target queries remain blocked. The broker uses a no-dot bucket name and rejects HTTP redirect,
  accelerate and dualstack host changes. Association/rule drift and aggregate
  block volume alarm; Resolver/DNS Firewall query-name logging is disabled for
  this hostile VPC so attacker-encoded QNAMEs cannot become a log exfiltration
  path.
- S3-09 has no server-access logging and is excluded from CloudTrail object data
  events. Those services can retain request URI, referrer, user-agent or failed-
  request metadata controlled by a compromised parser, including a presigned
  capability. CloudTrail management events remain, and the upload broker,
  normalizer, promoter and domain state emit only fixed-field audit; S3 request/
  error and NET-13/14 network/DNS signals are coarse aggregate metrics. Raw VPC
  flow logs are likewise disabled for sandbox ENIs/subnets. This narrow
  no-content-log exception is a stronger audit boundary, not permission to
  suppress business/security state transitions.
- Raw GuardDuty object-result events use the AWS-reserved `aws.guardduty` source
  and route by an exact context-owned bucket/plan rule only to Q-29; tenant-first
  object keys are not routing authority. Workload roles are denied the default
  bus, it has no cross-account PutEvents grant, and Q-29/KMS admit only the exact
  rule ARN/source account. FN-WRK-25 validates the AWS detail type/schema/source/account/Region,
  allowlisted protection-plan ARN/bucket and exact version/eTag, resolves only a
  sparse worker GSI, then strongly reloads and matches the tenant-leading
  candidate before emitting canonical RES-OBJ-002 only to the tenant-fair Q-26
  service-verdict lane. Candidate, deadline and service-verdict use distinct
  queues, producer policies, DLQs and event-source mappings; the supervisor
  maps the queue ARN to exactly one closed schema before parsing. It
  derives no tenant scope from the key or tag; an event that arrives before the
  projection retries only to the candidate deadline/queue age.
- A non-parsing supervisor consumes no raw AWS event or sandbox response. It
  durably joins the exact candidate, normalized RES-OBJ-002, broker-reconstructed
  fixed-field DTO (or fixed unknown) and validation deadline. Only clean policy
  consensus can produce SEC-29-attested
  RES-OBJ-001; missing, late, failed, unsupported, access-denied, malicious or
  disagreeing inputs become non-serving `unknown`/rejected outcomes.
- A separate non-parsing promoter verifies the attestation, active key/policy,
  current tenant fence and quota before an exact version-pinned copy. Copy-before-
  pin and timeout paths are reconciled. GuardDuty and a sandbox reduce risk; all
  downstream parsing still runs in a least-privilege/non-executable boundary or
  an independently trusted canonicalizer.

## 8. AI security, workload amplification, and degradation

| Task | Max calls | Primary route | Fallback | Hard stop/HITL |
| --- | ---: | --- | --- | --- |
| Localization/translation/homologation | 2 total | deterministic/cache then approved model | one approved alternate/smaller model | schema/DLP/domain failure or budget → review |
| Newsletter refinement | 2 total | approved model | deterministic original version | no auto-publish |
| Scraper proposal | 1 | approved model | no proposal | no implementation/deploy tool |

Budgets cap input bytes, input/output tokens, wall time, retries, concurrent tasks,
calls per pipeline, and spend per run/day/month. Metrics track cache/deterministic
route, model/provider, latency, token use, rejection, fallback, quality acceptance,
and cost per accepted result. Exact-hash caching includes `TenantId` (or explicit
platform scope), tenant epoch, content revision, locale, glossary, policy,
prompt template, provider, and model. Semantic caching of fresh news is disabled
until a separate stale/cross-tenant/licensing risk decision.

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
- Every tenant mutation condition-checks tenant lifecycle/fence, target-context
  authority epoch, `CellId` and placement epoch. Facts carry a qualified producer
  authority; target commands carry a qualified target authority. One transaction,
  inbox and outbox contain one tenant/platform scope except the closed
  `TENANT_BOOTSTRAP_TRANSITION` below.
- The pre-authority provisioning request and tenant-ID receipt enable the only
  mixed-scope transaction exception: they carry a server-generated prospective ID and
  request version, never tenant/placement epochs. TenantScope begins only in the
  receipt-conditioned DATA-11/16/18 creation transaction, which also registers
  every manifest-bound initial tenant-control DATA-21 lane holding while
  condition-completing that same PlatformScope request. No second request/tenant,
  business/derived record, provider effect or fan-out is allowed.

### Queue processing

- Visibility timeout exceeds function timeout plus bounded retry/backoff budget.
- Batch size is domain-safe; Standard-queue handlers return
  `ReportBatchItemFailures` so one poison record does not replay successful
  records. A FIFO handler stops processing at the first failure and returns that
  record plus every later unprocessed record, preserving group order.
- Maximum concurrency protects DynamoDB partitions, providers, budgets, and
  publication accounts.
- Standard shared queues set the canonical 30-character TenantId as
  `MessageGroupId` for SQS fair-queue dwell behavior; invalid length, Unicode,
  whitespace or noncanonical encodings fail before delivery. This remains below
  EventBridge target's stricter 100-character limit; fair queues do not replace
  hard tenant admission.
  Interactive/critical, bulk, replay and deletion work use separate classes
  when starvation requirements differ.
- DLQ retention exceeds operational response time. Replay is a new authorized
  command referencing the immutable original; operators never edit payloads in
  place.
- FIFO is used only for publication/account ordering or another proven invariant.
  Publication uses a bounded 56-character `pub_` + uppercase Base32 SHA-256 of
  the canonical length-prefixed `(TenantId, channel, publisherConnectionId)`
  tuple, never raw concatenation; this stays below SQS's 128-character limit.
  Q-10 and its Publishing `EXTERNAL_EFFECT`/OAuth Q-30/Q-31 safety lanes preserve
  that identical group and a monotonic per-connection source sequence through
  the receipt continuation. The continuation condition-claims the next sequence
  before the provider call; reordered/delayed receipts cannot invert calls.
  FIFO does not replace scoped inbox/idempotency.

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
| SLO-TEN-01 | conforming-tenant requests/runs meeting approved objective during one-tenant skew / eligible conforming work | G0 numeric p95/p99, error and queue-dwell target | Tenant platform owner | Missing skew evidence fails gate |
| SLO-ISO-01 | confirmed cross-tenant disclosures or mutations | 0 | Security/domain owners | Any occurrence is a security incident |

Error budgets do not waive security, data-corruption, duplicate publication, or
audit requirements.

## 11. Metrics, logs, traces, and retention

### JSON log schema

Required fields: `timestamp`, `level`, `service`, `boundedContext`, `function`,
`functionVersion`, `coldStart`, `requestId`, `correlationId`, `causationId`,
`commandId`/`eventId` where applicable, `operation`, `outcome`, `durationMs`, and
stable `errorCode`. Tenant work also records opaque `tenantId`, `cellId`, scope
kind, tenant/authority/placement epoch and entitlement-policy version.

Forbidden: credentials, tokens, cookies, OAuth query values, raw prompts/model
outputs, article bodies, user location, stack dumps containing payloads, and
unbounded external response bodies.

FN-WRK-21 is the explicit exception to application logging: a compromised
hostile parser must not exfiltrate bytes into non-selectively retained logs. It
has no Logs permission/group; Lambda service metrics and bounded supervisor
telemetry provide status without object content or capability URLs.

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
coordinates do not become dimensions. `TenantId` likewise never becomes an
unbounded custom-metric dimension; scoped usage ledgers and top-N/log analysis
support attribution and noisy-neighbor diagnosis. New Go traces use
OpenTelemetry/ADOT rather than adding the legacy X-Ray SDK.

## 12. Alarm catalogue

| Area | Required alarms | Response |
| --- | --- | --- |
| API/edge | 5xx, p95/p99 latency, auth denial anomaly, throttles, WAF blocks, canary failure | API/security runbook |
| Identity | Cognito account/Region `CallCount` utilization and any `ThrottleCount` for `UserAuthentication`, `UserCreation`, `AccountRecovery`, managed-login/domain errors, user-pool WAF anomaly or deletion-protection drift | Identity-capacity/security runbook; protect all tenants and request quota before 70% expected peak |
| Lambda | errors, throttles, timeout proximity, duration, concurrency, max memory where available | Function owner runbook |
| SQS | oldest age, quiet-group age/backlog, noisy-group count, visible/in-flight depth, DLQ >0, redrive failure | Consumer/fairness/event runbook |
| DynamoDB/Streams | throttle/system error, transaction cancellation anomaly, iterator age, stream failure destination | Data/event runbook |
| EventBridge/Scheduler | failed invocation, target DLQ, missed schedule heartbeat, AWS-owned/default SQS key or customer-key/queue-policy drift; Q-32 publication-router input age/DLQ | Event/workflow runbook; disable the affected route and replay the stable event only after CMK/policy repair |
| Step Functions | failed, timed out, aborted, execution-age anomaly | Workflow runbook |
| Outbox/inbox | oldest pending, retry/dead count, duplicate rate anomaly | Outbox/replay runbook |
| Publication | any `uncertain`, duplicate identity conflict, OAuth refresh failure | Publishing incident |
| AI | latency/error/schema/DLP/guardrail rejection, token/call/spend budget, circuit open | AI/content runbook |
| Security | secret/KMS denial anomaly, break-glass use, Config/GuardDuty/Security Hub critical finding | Security response |
| Object validation | GuardDuty protection-plan/tag-failure status, Q-29 raw age/DLQ/early-index retries, RES-OBJ-002 normalization/conflict, per-Q-26-lane age/throttle/concurrency plus FN-WRK-23 reserved-vs-sum drift, scan-result age/missing, validation deadline, sandbox/broker timeout, NET-14 association/rule drift and aggregate DNS blocks, SEC-29 verification and copy-before-pin backlog | Cap/stop candidate admission before verdict/deadline capacity is consumed; fence claimability and use RB-20; unknown stays non-serving |
| Recovery safety | DATA-21 age/iterator/DLQ and FN-EVT-10/11; DATA-22 age/coverage/iterator/DLQ and FN-WRK-30/FN-EVT-13/14; DATA-23 fact age/iterator/DLQ and FN-EVT-15/16; Q-30/31, FN-WRK-26/S3-02/DATA-20/SEC-32 and ORG-11 trust | Stop protected actions, command and fact dispatch; invoke RB-21 |
| Recovery/release | backup/restore failure, source PITR lag, off-account last-completed-recovery-point age/copy failure, synthetic failure, canary/rollback failure, artifact signature failure | SRE/release incident |
| Cost | account/context daily/monthly anomaly, NAT/log/model spike | Owner throttles/circuit review |
| Tenancy | cross-tenant canary, suspended/stale-epoch write, quota reservation drift, top tenant share, placement/fence mismatch | Security/tenant-platform incident |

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
| EventBridge cannot deliver to encrypted SQS target/DLQ | Route remains failed/alarms; no fallback queue or AWS-owned key is substituted | Exact-rule target DLQ or source outbox replay after SEC-34 CMK and queue-policy repair |
| Publication router crashes before/after Q-10 send | Q-32 message retries/redrives; stable event/command IDs are reused | Q-10 scoped inbox plus deterministic group/dedup proves one publication attempt |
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
| Tenant A presents Tenant B ID/path/body/object | Reject before repository/provider call without existence leak | Paired-tenant trace proves zero B access and records safe mismatch audit |
| Missing or stale tenant/authority epoch | Reject/quarantine; no default or platform fallback | Fence/version evidence and no mutation |
| One tenant floods API/queue/model/data | Only that tenant is throttled/deferred; accepted work remains durable | Quiet-tenant p95/p99/error/queue-dwell and budget stay within objective |
| Tenant-scoped cache/GSI/event omits scope | Fail CI/canary or quarantine before response/effect | No cross-tenant hit, read or write |
| Offboard races queued work | Old tenant epoch cannot mutate after every context fence | Drain/cancel/reconcile and deletion manifest |

## 14. Backup, restore, and disaster recovery

### Tenant lifecycle and pooled-retention limits

Suspension first commits `lifecycle_start_receipt_pending` plus DATA-21 and claims
the exact `LIFECYCLE_START_FENCE` receipt. Its B role invokes only the broker
start alias; FN-WRK-29 then enters protected `suspending`, records epochs and
atomically creates one DATA-22 start/fan-out control. It
remains non-serving until the lifecycle controller durably obtains the complete
versioned required-context fence acknowledgement set and the separate final
`SECURITY_NEGATIVE` receipt. During
strangler migration this set includes each still-authoritative Node context and
contract version; its reviewed adapter must claim the command in a durable
MongoDB inbox and commit the local fence plus transactional outbox
acknowledgement. A translator cannot synthesize success, and the AWS lifecycle
controller remains shadow-only until all required legacy authorities provide
this behavior or migrate. Offboarding then
drains or explicitly cancels accepted work, resolves legal hold/export, deletes
exact tenant table keys, projections, caches, connections and credential
envelopes through registered participant workers. Each tenant-scoped DATA-21
DATA-22 and DATA-23 lane is a registered participant with tenant-leading inventory.
DATA-21 is removable only after Q-30 delivery, Q-31 source commit and retention;
DATA-22 only after target claim, controller terminal/coverage claim and
retention; DATA-23 only after source terminal, publish claim and retention.
Pending/current offboarding safety/erasure/cleanup/fact evidence remains
an explicit retained disposition until independent absence proof; cleanup reuses
a pre-registered lane and cannot create a self-referential holding after freeze.
After export, durable
context-local state fences authenticated reads, new `UploadPart` capability
issuance and broker create/complete operations. Static S3 policy permits only
named application/erasure roles and caps signature age; no runtime role receives
`s3:PutBucketPolicy`. Existing part signatures expire within the configured
window, durable leases drain, and live multipart uploads/parts are repeatedly
listed and aborted; a late part cannot become readable because completion
remains fenced.
S3 Inventory may seed work but is not terminal evidence. Versioned-bucket
erasure uses live paginated `ListObjectVersions` and
`ListMultipartUploads`/`ListParts` and deletes every permitted object version
and delete marker with `DeleteObjectVersion`; a current-key delete is
insufficient. A
separate read-only verifier proves fixed inventory, prefix versions/delete
markers and derived families absent before the terminal manifest is signed.
`TenantId` is never reused.

AWS participant export, receipt-gated erasure and residual cleanup use separate
Q-22 functions, roles and DATA-22 leaf lanes. Export credentials are explicitly
denied every delete/abort/cleanup capability; erasure independently verifies the
full SEC-32 receipt, frozen participant and current protected phase before any
delete; cleanup can touch only enumerated marker identities. Node participants
use the same three-credential/three-inbox LEG-03 split. Body fields cannot select
another workload identity.

Each independent absence verifier canonicalizes RES-TEN-001 and signs it with
its own asymmetric SEC-27 KMS key. Q-23 uses separate control, per-participant
export, per-participant erasure and per-verifier absence queues; the immutable
event-source ARN selects one producer/participant/schema before parsing. The
controller verifies algorithm, active key ID, participant/runtime binding,
policy version, deterministic result ID, evidence hash and rotation window with
the allowlisted public key, while holding no signing permission. Unknown,
revoked, cross-participant, replayed or non-canonical attestations fail closed
and are quarantined. Rotation overlap and emergency revocation are exercised in
staging.

Hourly recovery copies cannot prove an absent tail. Every safety-critical source
action therefore uses one closed precommit intent class: `TENANT_BOOTSTRAP`
binds the prospective ID plus complete bounded initial DATA-11/16/18 and approved
tenant-control DATA-21 lane holding IDs/versions/hash; `HOLDING_REGISTRATION`
precedes every later copy or context/action DATA-21 lane activation;
`LIFECYCLE_START_FENCE` precedes suspension state/fence issuance;
`SECURITY_NEGATIVE`, `EXTERNAL_EFFECT`, `PLACEMENT_START_FENCE`,
`ERASURE_START_FENCE` and `ERASURE_TERMINAL_INTENT` cover the remaining actions.
For HTTP-origin tenant/OAuth actions, one same-account/Region DynamoDB
transaction commits source pending state plus a stable metadata-only DATA-21
source/action safety-intent outbox and returns `202`; API roles cannot send Q-30
or read the DATA-21 stream. The exact FN-EVT-10 DATA-21 stream dispatcher or FN-EVT-11 scheduled
overdue reconciler sends canonical CMD-TEN-021 through its one fixed SafetyLaneId/Q-30 lane,
and duplicate delivery reuses the same intent/message ID. For durable SQS-origin
controller work, send failure fails the invocation before acknowledgement so
the original command redelivers. FN-WRK-26 writes a
deterministic S3-02 Object-Lock version, conditionally advances DATA-20, signs
RES-TEN-002 with SEC-32 over the canonical SafetyLaneId plus full intent-class/
source-context/source-action/lane-version tuple, and returns it only through the
matching Q-31 continuation lane. The source recomputes that lane identity and
condition-checks it plus exact sequence/effect ID, expected versions,
intent/object hash, S3 version/checksum/retention and DATA-20 revision in its
local transition; no external call, access reduction, new tenant holding,
destructive erasure or terminal completion occurs first. A receipt whose source
commit is lost becomes conservative deny/reconcile evidence during recovery.
Unavailable or conflicting evidence leaves the operation and tenant/connection
fenced, trading availability for no access regression, resurrection or duplicate
effect.
The signed source route is discriminated: cell-local contexts bind source cell/
authority; Tenant Management binds `sourceControlPlaneId`, its authority epoch
and expected tenant placement separately. `control-plane` is never a CellId.
`TENANT_BOOTSTRAP` retains the source control-plane authority epoch even though
it omits tenant/placement epochs. Suspension requires two independent stages:
`LIFECYCLE_START_FENCE` before `suspending` or any context fence, then a separate
final `SECURITY_NEGATIVE` after all context acknowledgements and before the
public suspended/tenant-epoch transition. A direct membership/grant/entitlement
reduction is an HTTP-origin `SECURITY_NEGATIVE`: pending DATA-11 plus DATA-21
commits atomically, the API returns `202`, and only the exact FN-WRK-27 receipt
continuation may invoke its immutable reduction alias; FN-WRK-29 alone publishes
the protected reduced state and DATA-18. Adds, grants, entitlement increases
and lifecycle reactivation are separate one-scope increases allowed only after
current lifecycle/fence/readiness checks. Placement requires two independent stages:
`PLACEMENT_START_FENCE` before any source fence command and `SECURITY_NEGATIVE`
before final placement/authority activation; loss between any stage is an
off-account deny/fence, not restored active authority.
Each lifecycle/placement/erasure multi-target stage atomically commits one
receipt-bound, frozen-manifest DATA-22 fan-out control—not N target writes.
Action-specific FN-WRK-30 pages stable leaves with cursor/high-water/count/hash,
and the next/terminal stage requires complete coverage. At the effect boundary,
the context fence or erasure worker independently verifies the full SEC-32
receipt, frozen-set membership, exact target/epochs/wave and current protected
phase through admission before any fence/delete; A/ORCH assertions are
insufficient. At-cap/+1 and crash-every-page tests are mandatory.
`TENANT_BOOTSTRAP` is PlatformScope until the tenant exists: the exact Q-30 lane
binds server-generated ID, request version and full DATA-11/16/18/21 initial
control-plane holding manifest, and the FN-WRK-29 bootstrap alias condition-creates DATA-11 control
records/holding registrations—including each approved tenant-control DATA-21
lane plus minimal provisioned-fact DATA-23 **holding registration only**—and
DATA-16/18 after RES-TEN-002. No fact is
emitted until every derived/context holding is separately receipted/registered.
Each exact holding-registration continuation invokes only its matching broker
alias. The broker conditionally registers one immutable manifest member and
advances one versioned coverage checklist; the transaction whose post-state
matches the frozen count/hash also commits protected active + exact DATA-23
`tenant.provisioned.v1`. Concurrent conflicts retry after a strong read and
Q-31 redelivery after commit is a no-op, so there is no separate finalizer or
lost-wake timer. Its dispatcher never reads DATA-11. The separately classified
R1 DATA-12 usage family keeps a co-located safe EVT-TEN-007 outbox; its exact
FN-EVT-01/02 role cannot access DATA-11/16/18 or publish another source/type/bus.
An orphan receipt reserves/denies the ID; a local reservation cannot precede it.
Placement activation and recovery-auth-epoch advance are security-negative
transitions and independently obtain/condition-check their own receipt after
their final expected versions are known.
Still-authoritative Node contexts implement the same Q-30/Q-31/SEC-32 barrier
and DATA-19-compatible pre-provider checkpoint through LEG-01/ART-17/19 using
separately deployed producer and continuation workload identities/credentials.
The producer is denied provider/decrypt/protected transition; the continuation
is denied original/Q-30/cross-action lanes. Shared package code does not satisfy
this process boundary. Any
context that has not passed those fixtures keeps the affected transition/effect
disabled or non-serving until cutover; transport cannot fabricate the receipt.

Pooled queues/DLQs, event evidence, CloudWatch logs, DynamoDB backups and S3
versions cannot be promised as instantly/selectively purgeable per tenant.
Contracts therefore keep queue/event/log payloads minimized and reference-based,
retention is part of the tenant offering, and an incompatible erasure/KMS/
residency requirement is a cell/Silo trigger. Every restored backup first loads
and verifies DATA-20/S3-02/SEC-32 safety evidence, then replays the immutable
erasure ledger before serving traffic.
The authoritative `TenantErasureRecord` ledger is an append-only Tenant
Management store with an independently retained Object-Lock evidence copy; it is
not restored from the same recovery point as `tenant-control` and cannot be
deleted by a tenant lifecycle role.

### Proposed recovery tiers

| Tier | Data | Proposed target pending drill | Mechanism |
| --- | --- | --- | --- |
| R0A — source account/Region available | DATA-04/11 protected pending, every activated DATA-21/22/23 lane, DATA-16/18, every DATA-19 and independent DATA-20 | Logical-corruption RPO ≤5m; RTO ≤4h pending drill | PITR; bidirectional source↔DATA-21, transition↔DATA-22 and transition↔DATA-23 reconciliation; safety replay/gap/fenced recovery |
| R0B — source account/Region unavailable or hostile deletion | Same R0 dataset including every activated DATA-21/22/23 lane copied to ORG-11 plus S3-02/DATA-20/SEC-32 | General recovery-point age ≤4h/RTO ≤8h proposals; serving unset until identity/safety/provider proof | Hourly snapshots/exports, Vault Lock and trust/settings preflight. Before FN-EVT-10/11/13..16 or FN-WRK-30 enable: broker security DATA-22 reconstructs only from exact receipt + protected/ORCH; nonreceipt API/A DATA-22 from immutable ORCH request-hash/manifest; DATA-23 from exact source transition/event identity. Every orphan/mismatch quarantines. Account-loss drills keep traffic disabled |
| R1 | DATA-12 tenant usage reservations/evidence, Publishing approvals/delivery ledger, dynamic connection state and workflow command audit | Source-account logical-corruption RPO ≤5m; RTO ≤4h | DynamoDB PITR/Backup, KMS, expired/unsettled reservation reconciliation, evidence export and tested restore/reconcile |
| R2 | Acquisition/content/newsletter/CPO/catalog authorities | Source-account logical-corruption RPO ≤15m; RTO ≤8h | PITR, S3 versioning, Backup/copy by policy; account/Region-loss objective is separately measured per selected copy policy |
| R3 | Read models/connections/caches | RPO from source events/state; RTO ≤8h or product SLO | Rebuild; TTL connections may be lost |

These values are proposals, not AWS service guarantees. AWS Backup turns a
cross-account/cross-Region copy of continuous recovery into periodic snapshots;
snapshot schedules are no more frequent than hourly and completion is not an
application RPO guarantee. DynamoDB incremental export windows are at least 15
minutes and export completion is asynchronous. Production approval therefore
measures both source PITR and off-account completed-recovery-point age at
representative volume and documents a fallback if either objective is missed.
Before native DynamoDB copies are relied on, bootstrap proves the source and
destination accounts share the approved AWS Organization, cross-account backup
is enabled, and both `ResourceTypeOptInPreference.DynamoDB` and
`ResourceTypeManagementPreference.DynamoDB` are true in every source/destination
Region. It verifies CMK/vault policies, feature availability and account IDs,
then completes a destination copy and restore. Capacity evidence includes one
concurrent backup/copy job per resource, 30 concurrent cross-account copies of
the same resource to one destination Region, 100 destination-Region copy jobs,
and 30-condition/tag-selection constraints; internal headroom and start windows
are approved rather than assuming quotas are targets.
The asynchronous copy objective is distinct from the synchronous safety-receipt
invariant; Q-30/S3-02/DATA-20/SEC-32 outage stops the protected source action.

Cognito identity is not covered by DynamoDB/S3 backup. G0 must approve one
identity-DR ADR before assigning an R0B serving RTO. For same-account Region loss,
the ADR may select and test Cognito user-pool multi-Region replication only when
the chosen feature plan, multi-Region KMS key, issuer/routing and selected Regions
are eligible; it must accept eventual replication and secondary restrictions,
including unsupported enrollment/reset/profile writes and authentication-method
limitations. Lambda triggers, WAF ACLs, email/SMS configuration, log export and
tags are Region-specific rather than synchronized: the recovery stack pins the
secondary pre-token-generation trigger ARN/version/alias and IAM, recreates the
user-pool WAF/log/notification/tag controls, and blocks routing on drift.
Secondary tenant-bound human/M2M business tokens must carry current server-
controlled tenant/membership/grant/RecoveryAuthEpoch claims. Bootstrap tokens
instead carry ActorContext, exact bootstrap client/class and the current SEC-33
environment/issuer `identity_recovery_generation`, with no tenant claims;
recovery increments that generation before bootstrap routing. A missing/stale
class-appropriate trigger, claim or configuration is a hard admission failure.
That feature does not solve account loss. Hostile account loss must
use an approved external identity authority or a deny-by-default re-enrollment/
account-linking ceremony whose immutable old-subject→new-subject evidence is
independently retained and human/audit verified. Until the selected path proves
issuer, ActorSubjectId linkage, M2M credentials, passkey/MFA recovery and stale-
token denial, the restored data plane remains quarantined and traffic disabled.

Restore procedure:

1. Open incident/change and freeze affected writers.
2. Fence the former writer before enabling any replacement: block ingress,
   disable event-source mappings/schedules/state-machine starts, set relevant
   reserved concurrency to zero, and apply the approved IAM/SCP deny. Record and
   verify a new signed authority epoch. If the old Region cannot be proven
   fenced, do not activate a second writer; extend RTO instead of risking split
   brain.
3. Restore tables/buckets from the independently administered account and
   selected recovery Region to isolated names; source-Region-only copies do not
   satisfy R0B.
4. Rehydrate the restored control plane from reviewed IaC before replay or
   traffic: rebind least-privilege IAM/resource policies and KMS references;
   recreate Streams and Lambda event-source mappings with `Enabled: false` (or
   isolated quarantine-only sinks); keep schedules/state-machine starts disabled
   and relevant reserved concurrency at zero; keep TTL disabled while recording
   its intended configuration and inventorying past-due attributes, then restore
   autoscaling, alarms/Contributor Insights, tags, deletion protection and PITR/backup policy;
   then run negative configuration tests. A missing stream, disabled-state proof,
   or recovery control blocks activation.
5. Through the exact ORG-11 read-only recovery-audit role, load DATA-20 first,
   enumerate and hash/retention-check the deterministic S3-02 Object-Lock
   versions, and verify SEC-32 receipts. Materialize tenant-ID/holding intents,
   apply every security-negative/erasure intent as deny/fence, and mark every
   external-effect intent for provider reconciliation. Any unknown class,
   sequence/high-water gap, object/index/receipt conflict or receipt without a
   provable source commit stays conservative/non-serving. Then derive the source
   snapshot gap from that independently precommitted safety head plus retained
   checkpoints. Replay both the DATA-16 immutable erasure ledger and every DATA-18
   security-negative/holding delta after the restored point: membership/grant
   revocation, suspension/offboarding, entitlement reduction,
   placement/authority fence, recovery-auth epoch and holding
   registration/closure. Any sequence gap keeps the affected tenant non-serving.
   Compute the next `RecoveryAuthEpoch` and expected DATA-11/18 versions, persist
   `recovery_epoch_receipt_pending`, send the stable intent from FN-OPS-03A's
   durable Q-27 invocation and acknowledge only after Q-30 accepts it. The
   invocation does not wait and its role cannot mutate the epoch/DATA-18 port.
   Exact Q-31 delivery later invokes separately deployed FN-OPS-03B and its
   receipt-only role to verify/claim the receipt and invoke only FN-WRK-29's
   recovery-epoch alias. Only the broker may atomically advance the protected
   epoch plus DATA-18 after the condition check; B has no raw write. All
   tokens issued before recovery fail admission
   and users/services must reauthenticate. The ORG-11 audit session remains
   read-only; Cognito token revocation alone is insufficient for an offline JWT
   verifier.
6. Rebuild and reconcile DATA-11 `TenantDataHolding` from the DATA-18 journal,
   configured participant/location catalogue, restore manifests and privileged
   live tenant/object/cache/connection inventories. An unmatched live copy,
   missing registration or count/hash disagreement blocks both serving and a
   future offboarding completion. Validate KMS/access, schema versions,
   tenant/platform scope exclusion, counts, hashes, references, aggregate
   invariants, inbox/outbox state, and audit manifests.
   Reconcile every activated DATA-21 lane against its DATA-04/11 source pending
   record in both directions before enabling FN-EVT-10/11. A valid source pending
   record with a missing outbox deterministically reconstructs the exact item
   from the persisted stable intent ID/hash/lane version; a DATA-21 item with no
   matching source is quarantined and never dispatched. If off-account receipt
   evidence exists, apply its conservative deny/reconcile meaning (bootstrap ID
   remains reserved; OAuth requires a new ceremony) rather than recreate a
   credential/effect. Hash/version mismatch, duplicate stable ID or unknown lane
   blocks serving. Split-recovery-point tests exercise both skew directions.
   Reconcile every activated DATA-22 lane in both directions against its
   protected/ORCH transition before enabling FN-WRK-30 or FN-EVT-13/14. A
   broker security lane may reconstruct only from exact SEC-32 receipt plus
   protected/ORCH state; a nonreceipt API/A lane only from immutable ORCH
   idempotency/request hash and frozen manifest. An orphan, stale coverage
   cursor, sibling-lane record or mismatch is quarantined and never dispatched.
   Tests restore both skew directions for each origin class,
   plus crash after every fan-out page and dispatch/mark boundary.
   Reconcile every DATA-23 fact lane bidirectionally against its exact source
   transition/event ID before enabling FN-EVT-15/16. Missing canonical fact may
   be rebuilt only from the stable transition/version/hash; orphan/sibling/
   changed closed fields quarantine. Crash before/after stream, publish and mark
   uses the same event ID and never reads DATA-11 stream.
7. Enumerate the recovery interval from each effect-owning context's
   independently retained, gap-checked DATA-19 checkpoints, including intents
   absent from the restored business table. For every non-idempotent
   external-effect or OAuth intent whose accepted, attempt or result window
   intersects the gap, write `uncertain` before replay and reconcile exhaustive
   provider account evidence or require explicit human account resolution. A
   restored `pending`/missing result is never proof that a create did not happen,
   and no create is replayed from restored local evidence alone. A DATA-19 gap
   or incomplete provider/account reconciliation keeps the connection/tenant
   non-serving. Replay other approved missing deltas only with stable identities
   and semantic idempotency.
8. Run read/contract/security/load tests, including stale pre-recovery JWT denial,
   holding-registry mismatch, late provider success and no duplicate external
   effect.
9. Execute the SEC-33 identity-DR profile. Verify the recovered issuer/routing,
   immutable old-subject→new-subject link where required, M2M credentials,
   passkey/MFA disposition and tenant-bound RecoveryAuthEpoch. Increment and
   verify the environment/issuer IdentityRecoveryGeneration before bootstrap
   routing; reject bootstrap tenant claims and stale generation as well as
   cross-subject/stale business tokens. If identity continuity is unavailable, keep APIs disabled;
   data quarantine recovery is not a serving recovery.
10. Only after steps 5–9 pass, apply the reviewed expiry policy to the reconciled
   inventory, preserve required quarantine/replay evidence, and enable TTL on
   the final rebuilt table only after an expired-item fault test proves nothing
   needed for reconciliation can disappear. Then conditionally advance the
   business authority epoch and enable the reviewed mappings, schedules/concurrency and
   adapters/DNS/aliases through one ordered change set; canaries verify that no
   restored event dispatched before this step.
11. Preserve incident evidence and reconcile the former authority before reuse or
   deletion. Failback repeats the freeze, fence, delta, reconcile, and epoch
   sequence; an old Region is never simply brought back as a writer.

For a single tenant, DynamoDB PITR still restores the whole shared table to a new
quarantine table. The recovery tool extracts exact tenant-prefixed items,
reconciles S3 versions and event evidence, proves no foreign scope, and imports
through fenced idempotent domain repair. It never overwrites the live pool
directly. Whole-cell, one-tenant and pool-to-cell/silo rollback drills are
separate evidence.

## 15. Capacity and quota controls

### Dated design limits and internal headroom

Baseline checked 2026-09-01. The deployment workflow queries Service Quotas and
selected provider/model quotas for the target account/Region and stores that
snapshot in the release evidence. Internal limits are intentionally lower.

| Service/path | AWS design limit used | Initial internal budget | Official source |
| --- | --- | --- | --- |
| Lambda | 900 s maximum; 128–10,240 MB; 6 MB synchronous request/response; 50 MB direct ZIP and 250 MB unzipped; regional concurrency commonly starts near 1,000 | BOM-specific timeout, always ≤900 s; default ≤180 s, with named long-running exceptions FN-WRK-19/21/23/24 only. Nested supervisor 8 min → broker 6 min → sandbox 5 min budgets include invocation/cleanup margin and are fault-tested; ≤25 MB ZIP; payload DTO ≤256 KiB; ≥30% launch concurrency headroom | [Lambda quotas](https://docs.aws.amazon.com/lambda/latest/dg/gettingstarted-limits.html) |
| Lambda tenant isolation | `PER_TENANT` execution environments are not reused across tenants; tenant-ID is required; 2,500 active/idle tenant-isolated environments per 1,000 configured concurrent executions; additional environment-creation cost; no provisioned concurrency, SnapStart or Function URL; Region support is feature-specific | Mandatory only for FN-WRK-21; G0/activation IaC preflight proves the selected Region exposes `TenancyConfig=PER_TENANT`, with no shared-environment fallback. Unsupported Region blocks that untrusted-object context. Dated active-tenant/concurrency/cold-start/cost forecast and ≥30% environment headroom; broker-derived tenant-ID and cross-tenant warm-reuse persistence tests | [Lambda tenant isolation and supported Regions](https://docs.aws.amazon.com/lambda/latest/dg/tenant-isolation.html#tenant-isolation-supported-regions), [CloudFormation `TenancyConfig`](https://docs.aws.amazon.com/AWSCloudFormation/latest/TemplateReference/aws-properties-lambda-function-tenancyconfig.html) |
| Regional REST API | 10 MB buffered payload; account/Region throttle and integration timeout are quota/config dependent | API body ≤256 KiB; command/query timeout 10 s; long work returns `202`; ≥30% throttle headroom | [REST response limits and timeout behavior](https://docs.aws.amazon.com/apigateway/latest/developerguide/response-transfer-mode.html), [API Gateway account quotas](https://docs.aws.amazon.com/apigateway/latest/developerguide/limits.html) |
| DynamoDB | 400 KiB item; transaction up to 100 unique actions and 4 MB in one account/Region; Streams retain 24 h | Item ≤256 KiB; generic transaction ≤50 actions/2 MiB. Bootstrap and final placement cohorts compile to ≤32 actions/1 MiB; terminal offboarding to ≤16/512 KiB. At-cap succeeds, +1 rejects before receipt/activation/terminal intent. N-target commands use one DATA-22 control plus paged leaves. Stream alarm/recovery well before 24 h | [`TransactWriteItems`](https://docs.aws.amazon.com/amazondynamodb/latest/APIReference/API_TransactWriteItems.html), [Streams](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/Streams.html) |
| SQS/Lambda | SQS message ≤1 MiB; retention ≤14 days; Lambda standard batch up to 10,000 and FIFO 10, subject to 6 MB invocation | Contract ≤64 KiB or S3 reference; batch and visibility set per worker; DLQ retention 14 days | [SQS message quotas](https://docs.aws.amazon.com/AWSSimpleQueueService/latest/SQSDeveloperGuide/quotas-messages.html), [Lambda SQS configuration](https://docs.aws.amazon.com/lambda/latest/dg/services-sqs-configure.html) |
| EventBridge/Scheduler | `PutEvents` request <1 MiB; target retry can be bounded up to 24 h/185 attempts | Event ≤64 KiB or S3 reference; explicit max age/retries/DLQ; outbox remains recovery authority | [`PutEvents`](https://docs.aws.amazon.com/eventbridge/latest/APIReference/API_PutEvents.html), [target retry policy](https://docs.aws.amazon.com/eventbridge/latest/userguide/eb-rule-retry-policy.html) |
| Step Functions Standard | Execution up to one year; finite execution-history/service quotas apply | No indefinite approval wait; coarse workflow ≤2,000 transitions; explicit task/execution timeout/heartbeat | [workflow types](https://docs.aws.amazon.com/step-functions/latest/dg/choosing-workflow-type.html), [service quotas](https://docs.aws.amazon.com/general/latest/gr/step-functions.html) |
| GuardDuty/S3 object validation | 25 protected buckets/account/Region, 5 protected prefixes/plan, 100 GB/object, 100,000 extracted files and archive depth 100; one `CopyObject` source is at most 5 GB | At most 17 protected buckets and 4 prefixes/plan before topology review; initial accepted candidate ≤256 MiB, expanded aggregate ≤1 GiB, ≤10,000 files and depth ≤20, additionally proven inside the 5-minute sandbox/ephemeral budget and 60-second copy budget; scan p99 plus Q-29 retry stays below validation deadline. Unsupported/over-budget is non-serving | [GuardDuty Malware Protection for S3 quotas](https://docs.aws.amazon.com/guardduty/latest/ug/malware-protection-s3-quotas-guardduty.html), [S3 `CopyObject`](https://docs.aws.amazon.com/AmazonS3/latest/API/API_CopyObject.html) |
| KMS/Secrets/Bedrock | Account/Region and feature/model quotas vary | Discover in G0/G5; ≥30% expected-peak headroom; hard application call/token/concurrency circuits | [Service Quotas](https://docs.aws.amazon.com/servicequotas/latest/userguide/intro.html), [Bedrock quotas](https://docs.aws.amazon.com/bedrock/latest/userguide/quotas.html) |
| Cognito user-pool API categories | Request-rate quotas aggregate all user pools in one account/Region; categories include `UserAuthentication`, `UserCreation`, `AccountRecovery` | Dated G0/launch peak by auth flow including challenge rounds/refresh/recovery; ≥30% headroom; account-level `CallCount` utilization and any `ThrottleCount` alarm; quota increase before expected peak >70% | [Cognito quotas and usage metrics](https://docs.aws.amazon.com/cognito/latest/developerguide/quotas.html) |

- The API and event internal body budgets exclude transport overhead; contract
  tests measure the serialized envelope and full SQS batch.
- An expected or replay peak above 70% of an adjustable quota opens the quota-
  increase work package before load/launch.
- A non-adjustable limit breach changes the design or partitions the bounded unit;
  it is not hidden behind retries.
- Every object-owning context activation records its protection-plan/prefix and
  bucket headroom, measured scan/sandbox/copy latency, accepted-profile bounds
  and validation deadline. Exceeding a GuardDuty, sandbox or single-copy bound
  rejects the reservation before upload; no larger implicit path is available.

- Reserve account concurrency for critical APIs only after measuring contention.
- Cognito WAF blocks occur before user-pool processing, but WAF logs cannot be
  treated as a tenant-attribution source because identity request PII is not a
  safe rule/metric dimension. Account/Region category capacity protects the
  whole pooled identity plane; sustained auth skew or contractual isolation is
  a cell/account identity-placement review trigger.
- Apply global/cell ceilings and per-tenant entitlement/admission reservations
  together for requests, accepted backlog, in-flight work, imports, bytes,
  connector calls, model tokens/spend and publication attempts. API usage plans
  are best-effort shaping, not the hard quota authority.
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
- SQS fair queues and per-tenant work permits protect quiet-tenant dwell time;
  reserved Lambda concurrency remains a workload/cell control, not a tenant
  quota. Sustained skew or incompatible residency/key/recovery policy activates
  the measured pool-to-cell/silo placement review.

## 16. Production readiness gates

- Threat model, data classification, WAF/API choice, identity/passkey migration,
  route scopes, IAM/KMS, secrets, and egress are approved and negative-tested.
- SEC-33 identity DR is selected and production-shaped for Region and account
  loss, or R0B remains explicitly data-only with every serving route disabled.
- ORG-11 recovery-safety account/Region, Q-30/31 lane policies, deterministic
  S3-02 Object Lock/DATA-20 persistence and SEC-32 receipts pass every crash,
  conflict, replay, retention and account/Region-loss gate before a protected
  source action can activate.
- ORG-01 common-organization membership, AWS Backup trusted/cross-account access,
  advanced DynamoDB Region settings, CMK/vault policies, copy-job headroom and a
  completed ORG-06→ORG-11 destination restore pass; otherwise R0B is explicitly
  export/import-only.
- Duplicate/crash/replay tests prove one authoritative effect for every mutating
  consumer.
- All SLOs have formulas, dashboards, owners, missing-data policy, and runbooks.
- Alarm delivery and escalation are tested; telemetry contains no prohibited data.
- Backup/PITR, isolated restore, outbox replay, projection rebuild, and regional
  procedure have signed evidence.
- Every FN-WRK-21 activation preflight proves `PER_TENANT` support in the selected
  Region; there is no shared-environment fallback.
- AI call amplification, tokens, spend, fallback, DLP, quality, and human gates
  pass production-shaped fixtures.
- Publication timeout produces `uncertain`, never a duplicate retry.
- Canary and rollback work with active data/event versions.
- Expected/peak monthly cost and service quotas are approved for the selected
  Region.
- Trusted tenant claims/membership/lifecycle/placement, scope-first keys/GSIs/
  S3/cache/events/model evidence, quota reservations and platform separation pass
  Tenant A/Tenant B/platform negative tests.
- Noisy-neighbor load, suspension/offboarding, erasure-ledger restore, one-tenant
  recovery and fenced pool-to-cell/silo rollback meet their approved objectives.

## 17. Primary AWS control references

- [API Gateway REST versus HTTP features](https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-vs-rest.html)
- [Cognito passkey authentication](https://docs.aws.amazon.com/cognito/latest/developerguide/amazon-cognito-user-pools-authentication-flow-methods.html)
- [Cognito user-pool feature plans](https://docs.aws.amazon.com/cognito/latest/developerguide/cognito-sign-in-feature-plans.html)
- [Cognito user-pool AWS WAF association](https://docs.aws.amazon.com/cognito/latest/developerguide/user-pool-waf.html)
- [Cognito user-pool deletion protection](https://docs.aws.amazon.com/cognito/latest/developerguide/user-pool-settings-deletion-protection.html)
- [Cognito user-pool multi-Region replication](https://docs.aws.amazon.com/cognito/latest/developerguide/user-pool-multi-region.html)
- [AWS Config Cognito deletion-protection rule](https://docs.aws.amazon.com/config/latest/developerguide/cognito-user-pool-deletion-protection-enabled.html)
- [Cognito quotas and CloudWatch usage metrics](https://docs.aws.amazon.com/cognito/latest/developerguide/quotas.html)
- [IAM best practices](https://docs.aws.amazon.com/IAM/latest/UserGuide/best-practices.html)
- [GitHub OIDC roles](https://docs.aws.amazon.com/IAM/latest/UserGuide/id_roles_create_for-idp_oidc.html)
- [Lambda code signing](https://docs.aws.amazon.com/lambda/latest/dg/configuration-codesigning.html)
- [KMS key policies](https://docs.aws.amazon.com/kms/latest/developerguide/key-policies.html)
- [Secrets Manager best practices](https://docs.aws.amazon.com/secretsmanager/latest/userguide/best-practices.html)
- [Lambda VPC internet access](https://docs.aws.amazon.com/lambda/latest/dg/configuration-vpc-internet.html)
- [Lambda VPC execution-role permission removal](https://docs.aws.amazon.com/lambda/latest/dg/configuration-vpc.html)
- [DynamoDB point-in-time recovery](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/PointInTimeRecovery.html)
- [AWS Backup for DynamoDB](https://docs.aws.amazon.com/aws-backup/latest/devguide/advanced-ddb-backup.html)
- [S3 security best practices](https://docs.aws.amazon.com/AmazonS3/latest/userguide/security-best-practices.html)
- [GuardDuty Malware Protection for S3](https://docs.aws.amazon.com/guardduty/latest/ug/how-malware-protection-for-s3-gdu-works.html)
- [GuardDuty S3 object-result EventBridge schemas](https://docs.aws.amazon.com/guardduty/latest/ug/monitor-with-eventbridge-s3-malware-protection.html)
- [EventBridge event structure and reserved `aws.*` source namespace](https://docs.aws.amazon.com/eventbridge/latest/ref/events-structure.html)
- [`PutEventsRequestEntry` default-bus behavior](https://docs.aws.amazon.com/eventbridge/latest/APIReference/API_PutEventsRequestEntry.html)
- [EventBridge IAM condition keys for producers](https://docs.aws.amazon.com/eventbridge/latest/userguide/eb-use-conditions.html)
- [Set-safe EventBridge custom-bus producer policy example](https://docs.aws.amazon.com/eventbridge/latest/userguide/eb-event-bus-example-policy-cross-account-custom-bus-source.html)
- [GuardDuty Malware Protection for S3 quotas](https://docs.aws.amazon.com/guardduty/latest/ug/malware-protection-s3-quotas-guardduty.html)
- [S3 `CopyObject` limit](https://docs.aws.amazon.com/AmazonS3/latest/API/API_CopyObject.html)
- [Lambda tenant isolation](https://docs.aws.amazon.com/lambda/latest/dg/tenant-isolation.html)
- [CloudFormation Lambda `TenancyConfig`](https://docs.aws.amazon.com/AWSCloudFormation/latest/TemplateReference/aws-properties-lambda-function-tenancyconfig.html)
- [AmazonProvidedDNS rules and SG/NACL filtering limitation](https://docs.aws.amazon.com/vpc/latest/userguide/AmazonDNS-concepts.html)
- [Route 53 Resolver DNS Firewall](https://docs.aws.amazon.com/Route53/latest/DeveloperGuide/resolver-dns-firewall.html)
- [S3 server-access log fields](https://docs.aws.amazon.com/AmazonS3/latest/userguide/LogFormat.html)
- [CloudTrail advanced data-event selectors](https://docs.aws.amazon.com/awscloudtrail/latest/userguide/filtering-data-events.html)
- [Bedrock prompt-attack guardrails](https://docs.aws.amazon.com/bedrock/latest/userguide/guardrails-prompt-attack.html)
- [AWS SaaS tenant isolation](https://docs.aws.amazon.com/whitepapers/latest/saas-architecture-fundamentals/tenant-isolation.html)
- [DynamoDB fine-grained conditions](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/specifying-conditions.html)
- [SQS fair queues](https://docs.aws.amazon.com/AWSSimpleQueueService/latest/SQSDeveloperGuide/sqs-fair-queues.html)
- [Lambda SQS event-source maximum concurrency](https://docs.aws.amazon.com/lambda/latest/dg/services-sqs-scaling.html)
- [EventBridge target parameters](https://docs.aws.amazon.com/eventbridge/latest/APIReference/API_Target.html)
- [EventBridge SQS target permissions and KMS restriction](https://docs.aws.amazon.com/eventbridge/latest/userguide/eb-targets.html#eb-targets-permissions)
- [SQS `SendMessage` group and deduplication IDs](https://docs.aws.amazon.com/AWSSimpleQueueService/latest/APIReference/API_SendMessage.html)
- [API Gateway usage plans](https://docs.aws.amazon.com/apigateway/latest/developerguide/api-gateway-api-usage-plans.html)
- [X-Ray SDK and daemon support timeline](https://docs.aws.amazon.com/xray/latest/devguide/xray-sdk-daemon-timeline.html)
