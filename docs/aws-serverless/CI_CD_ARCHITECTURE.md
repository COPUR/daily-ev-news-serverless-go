# Go Serverless CI/CD Architecture

Status: Proposed delivery design for the new repository

Last reviewed: 2026-09-19

This design is separate from the current Node image-packaging workflows. It
defines continuous verification, immutable release packaging, protected
environment promotion, and rollback for Go Lambda/SAM artifacts. A workflow is
not called deployment or production-ready until it exercises the environment
path and produces the evidence below.

![Serverless CI/CD promotion and rollback](diagrams/rendered/AwsServerlessCicd.svg)

This frozen pre-G0 render predates the cross-account recovery-safety deployment
transaction. The ordered ORG-11/source rollout and rollback text below is
normative until a pinned renderer ADR regenerates every diagram source/render
pair together.

## 1. Delivery invariants

1. Build every handler once from one protected commit and pinned toolchain.
2. Promote the exact ZIP, SBOM, provenance, contract, and IaC hashes through all
   environments; never rebuild for staging or production.
3. GitHub Actions authenticates to AWS through OIDC and short-lived roles. No AWS
   access key is stored in GitHub.
4. Pull-request jobs have no production trust and cannot publish a release.
5. Production uses immutable Lambda versions and a `live` alias. `$LATEST` and a
   mutable tag are never traffic or rollback identities.
6. AWS Signer/code-signing enforcement is mandatory for production ZIPs unless a
   signed ADR replaces it with an equivalent control.
7. Infrastructure uses reviewed CloudFormation change sets and protected
   environment approval.
8. Code rollback and data/event compatibility are designed together. Destructive
   schema changes cannot make the previous version unreadable during rollback.
9. Every gate emits machine-readable evidence tied to requirement IDs, commit,
   artifact hashes, environment, and approver.
10. Deployment failure rolls traffic back automatically when alarms or hooks
    fail; data restoration remains an explicit runbook, never an automatic blind
    overwrite.
11. Every tenant-facing change proves Tenant A/Tenant B/Platform isolation,
    scope-qualified contracts/storage and noisy-neighbor behavior before release.
    Pool-to-cell/silo placement promotes the same binary/contracts with a fenced
    epoch; it never forks tenant-specific code.

## 2. Repository workflow catalogue

| Workflow | Trigger | AWS authority | Outcome |
| --- | --- | --- | --- |
| `.github/workflows/pr-verify.yml` | pull request | None by default | Deterministic code/contract/security/IaC verification and Arm artifacts for inspection |
| `.github/workflows/preview.yml` | label/manual on trusted branch | Development preview role | Ephemeral stack, cloud integration tests, automatic TTL teardown |
| `.github/workflows/release.yml` | protected `main` merge or approved dispatch | Release artifact role | Build once, attest, sign, store immutable release bundle |
| `.github/workflows/promote.yml` | approved release ID/environment | Environment deploy role | Promote identical bundle to dev/stage/prod through change set and alias canary |
| `.github/workflows/rollback.yml` | alarm automation/manual incident | Environment rollback role | Shift alias to recorded prior version and verify; no rebuild |
| `.github/workflows/teardown-preview.yml` | schedule/PR close/manual | Development cleanup role | Delete expired preview stacks and confirm retained evidence |
| `.github/workflows/scheduled-assurance.yml` | schedule/manual | Read-only/security plus isolated test roles | Dependency/runtime lifecycle, restore, replay, IAM, cost, and synthetic checks |

Reusable workflows may implement common jobs, but callers pin the same repository
commit and cannot weaken required inputs, permissions, or gates.

## 3. Pull-request job DAG

```text
metadata/hygiene
  ├─ go-quality ─ unit/fuzz/race
  ├─ architecture-fitness
  ├─ tenant-isolation
  ├─ contract-compatibility
  ├─ security-scan
  ├─ docs-and-diagrams
  └─ iac-policy
         ↓
cross-compile-all-arm64
         ↓
package-inspect-and-local-smoke
         ↓
pr-evidence-summary
```

### 3.1 Metadata and hygiene

- Verify protected branch policy, commit metadata, no generated/untracked drift,
  license headers where required, and repository hygiene.
- `go mod tidy` must produce no diff. `go.sum` is committed.
- Check requirement, API, event, BOM, ADR, and diagram references for missing or
  orphaned IDs.
- Reject target use of the legacy CPO “tenant” as SaaS `TenantId`, magic
  `global` tenants, nullable tenant fallback, or tenant identity in pooled AWS
  physical resource names.
- Reject secret-like values, production identifiers, credentials, and unsafe
  example endpoints.

### 3.2 Code quality and tests

- Exact Go toolchain from `go.mod`/tool manifest.
- `gofmt`, `gofumpt`, `go vet`, `staticcheck`, selected `golangci-lint` rules.
- `go test ./...` and per-package coverage gates for domain/application packages.
- `go test -race ./...` on the runner architecture; the race detector is not a
  cross-compiled Arm execution test.
- Seeded fuzz/property corpora for URLs, money, Unicode/X length, state machines,
  serializers, event decoding, pagination, and external payloads.
- Paired Tenant A/Tenant B/Platform property corpora with identical aggregate,
  idempotency, event, content-hash and provider IDs; missing/forged/stale/
  suspended/wrong-placement contexts and single-envelope/application batches
  that mix scopes must fail closed. The sole transaction-builder positive is
  Tenant Management's `TENANT_BOOTSTRAP_TRANSITION`: one immutable PlatformScope
  request plus its one same-ID TenantScope control/holding cohort, exact request
  hash/version and SEC-32 receipt, with no business/derived item, second tenant/
  request, provider effect or fan-out. Every near-miss fails. A transport batch may contain independent
  Tenant A and Tenant B records; both are isolated and partial-batch failure
  reports only the failed item ID.
- Deterministic clocks, IDs, provider fixtures, and no live production calls.

### 3.3 Architecture fitness

The repository's Go analyzer checks:

- Domain/application import rules and package cycles.
- No AWS/Lambda/HTTP/persistence/provider types in the domain.
- No direct internal imports across bounded contexts.
- No direct EventBridge/SQS/model/X/EPDK calls outside approved adapters.
- No one API/role crossing unrelated command authorities.
- Every `cmd/*` deployable maps to one BOM component and IaC function.
- Every table/queue/event/API has an owner and requirement.
- Tenant-owned repository/application methods require `TenantContext`/`DataScope`;
  no raw table scan/key, tenant-less GSI partition, arbitrary S3 key, global
  cache/model key, or client-selected tenant reaches business code.

### 3.4 Contracts and persistence compatibility

- OpenAPI lint and breaking-change comparison against the last production
  contract.
- JSON Schema validation and backward compatibility for commands, facts and
  operational results. Result schemas include deterministic identity fields,
  canonicalization, typed causation, exact producer/consumer and SEC-27/29
  algorithm/key/policy lifecycle.
- Golden serializers for UI and external providers.
- Persistence migrator fixtures: previous active item versions must be readable
  by the new binary, and the rollback binary must remain compatible throughout
  the release window.
- Legacy Node event-envelope translation tests separate `schemaVersion` and
  `aggregateVersion` correctly per producer/topic.
- OpenAPI, command/event discriminated unions, UI serializers, persisted records,
  pagination/presign tokens, inbox/outbox/idempotency and cache evidence bind
  tenant/platform scope, tenant/authority epoch and placement where required.
- Contract routes discriminate workload cell, Tenant Management control plane,
  participant runtime and recovery-safety control plane. Tenant Management facts
  use `producerControlPlaneId`; commands/results use `targetControlPlaneId`;
  tenant placement is expected evidence. The pseudo CellId `control-plane` fails
  ART-02/03/18/19 validation.
- TenantId schema is exactly `^tnt_[0-7][0-9A-HJKMNP-TV-Z]{25}$`; parsing must
  consume 128 bits and re-encode identically with no overflow. Client-supplied,
  8/Z-leading, wrong-length, lowercase, Unicode and whitespace variants fail before
  reservation/token/event/key construction. Golden transport tests keep raw
  fair-queue TenantId within EventBridge's 100-character target limit and the
  hashed 56-character publication group within SQS's 128-character limit.
- RES-TEN-001/RES-TEN-002/RES-OBJ-001/RES-OBJ-002 golden vectors prove canonical bytes,
  deterministic `resultId`, evidence hash, exact producer role/key or
  transport policy, rotation overlap, revocation, replay, conflicting-verdict
  collision and wrong-participant/profile rejection. Operational
  results cannot validate as domain facts or commands.
- SEC-27/29/32 vectors verify ECDSA over canonical unsigned payload plus fixed
  algorithm/key/policy metadata, then derive the claim digest without signature
  bytes. A crash/retry that produces different valid ECDSA bytes for identical
  unsigned evidence is idempotent; a changed unsigned field conflicts.
- CMD-TEN-021/RES-TEN-002/ART-19 vectors bind `recovery-safety` control-plane
  authority, exact Q-30/Q-31 ARNs and canonical SafetyLaneId recomputed from the
  immutable `(intentClass, sourceContext, sourceAction, laneVersion)` tuple,
  recovery account/Region route, producer, environment/source account/Region
  and the closed discriminator
  (`sourceCellId`,`sourceContextAuthorityEpoch`) or
  (`sourceControlPlaneId`,`sourceControlPlaneAuthorityEpoch`), with expected
  placement cell/epoch separate. TenantScope binds authoritative tenant/lifecycle
  epochs; the closed PlatformScope prospective-ID/request-version bootstrap
  retains source-control-plane authority and omits only tenant/placement epochs.
  Its manifest binds DATA-11/16/18 and every approved initial tenant-control
  DATA-21 lane holding/version/hash; the completion transaction creates all those
  holdings. A later context/action DATA-21 deployment remains disabled until an
  already registered tenant-control lane obtains `HOLDING_REGISTRATION` and the
  tenant-leading inventory/retention disposition exists.
  Vectors also bind stable sequence/effect ID, expected
  DATA versions, S3-02 version/checksum/retention, DATA-20 revision and SEC-32
  key/policy. Q-31 pins the named source continuation. Exact retries are stable;
  wrong scope/control-plane route, client ID, cross-cell/epoch/class/action/lane-
  version receipt, SafetyLaneId collision/substitution and receipt/source-version
  mismatch fail closed.
- DATA-04/DATA-11 plus separately permissioned DATA-21 HTTP-origin safety-outbox
  fixtures prove pending aggregate state and one canonical metadata-only
  CMD-TEN-021 item commit in the same DynamoDB transaction with a stable
  message/intent ID. Queue ARN, source, action and schema are deployment-bound;
  duplicate DATA-21 stream/schedule delivery is idempotent, API roles cannot send
  Q-30, and FN-EVT-10/11 cannot access DATA-04/11 tables/streams or decrypt.
  A committed item cannot become terminal without Q-30 delivery evidence
  or a locally claimed Q-31 receipt. Fixtures enumerate DATA-21 pending,
  delivered, claimed/committed, terminal and retained inventories; offboarding
  cannot erase pending/current-terminal evidence and can close a lane holding
  only after policy expiry plus independent absence proof.
- Event transport contracts require an explicit custom `EventBusName`, exact bus
  ARN and per-dispatcher `ForAllValues:StringEquals` conditions over the fixed
  `events:source`/`events:detail-type` sets. Static fixtures reject the default-
  bus omission path, a dispatcher using another context's source/type, and a
  batch containing one allowed plus one foreign source/type. Direct heterogeneous SQS producer classes require
  separate queues/event-source mappings; the immutable queue ARN selects one
  schema before deserialization. Q-16 is mechanically a lane family: one
  receipted-start command queue admits only the lifecycle-start FN-WRK-13B, and
  each context/runtime acknowledgement has its own producer-bound queue/policy/
  DLQ/mapping. Cross-lane bodies and an acknowledgement role forging the start
  schema fail before parsing.

### 3.5 Security and supply chain

- `govulncheck`, CodeQL Go, gitleaks, dependency/license policy, IaC scanning,
  and reviewed vulnerability exceptions with expiry.
- Generate CycloneDX or SPDX SBOM for source/modules and each deployable bundle.
- Enforce exact GitHub Action commit SHAs and tool checksums.
- Reject wildcard IAM except a documented AWS-required pattern with conditions
  and an exception ADR.
- IaC requires a Cognito-specific WAF association/logging policy, active user-pool
  deletion protection, CloudFormation retain policies and the AWS Config/drift
  control. Removing any one fails before a change set.
- The object-validation role matrix is mechanically asserted: sandbox runtime
  role has zero application/EC2/Logs/data permissions; VPC permissions are
  deploy-time only and detached before activation; capability URL flows broker
  → sandbox only; supervisor alone signs SEC-29; promoter alone copies. Policy
  simulation denies every inverse edge.
- IaC/policy tests reserve the default bus for native AWS service delivery:
  workload principals are denied its ARN, no cross-account `PutEvents` resource
  policy exists, and Q-29/KMS accept only the exact EVT-10 rule ARN/source
  account. A custom-bus dispatcher cannot publish an `aws.*` source, cannot omit
  `EventBusName`, and cannot exceed its set-safe context source/detail-type
  policy, including within a mixed multi-entry batch.
- SEC-34 static IaC rejects every EventBridge SQS target or target DLQ with an
  AWS-owned/default/omitted key. Each must name an allowlisted customer-managed
  symmetric key whose policy grants `events.amazonaws.com` only Decrypt/
  GenerateDataKey for the approved source account/rule family; queue policy must
  grant SendMessage only to the exact rule ARN plus `aws:SourceAccount`. Policy
  simulation and a real encrypted delivery/forced-target-DLQ probe must pass.
- The ORG-11 safety-recovery role matrix is mechanically asserted: each source
  role can send only one Q-30 lane and cannot read/write/sign/delete ORG-11.
  HTTP-origin lanes name only their exact FN-EVT-10/11 dispatcher/reconciler
  roles; FN-API-04/09 are explicitly denied `sqs:SendMessage`. SQS-origin lanes
  name only their retrying controller role;
  each `safety-evidence-writer-<SafetyLaneId>` role reads one exact queue whose
  ARN/manifest binds intent class/source context/source action/lane version before
  parsing, writes/HEADs only its deterministic
  S3-02 prefix, conditionally advances only its DATA-20 family, signs only SEC-32
  and sends one Q-31 lane; source continuations and restore can verify but never
  Sign. Security/log archive has no recovery-safety workload permission.
- FN-WRK-27 and FN-WRK-28 are separate source-account continuation deployments:
  each event-source ARN/role accepts one Q-31 action schema and exact local
  table/version set. API invocations atomically persist pending plus the stable
  metadata-only DATA-21 safety-intent outbox and return `202`; FN-EVT-10/11 alone deliver/recover its
  exact Q-30 lane, no API waits for Q-31, and no continuation can consume another
  action or Sign/write ORG-11. Tenant-control continuations have no raw protected
  write and may invoke only their immutable FN-WRK-29 alias.
- FN-WRK-11A/13A/15A/18A and FN-OPS-03A are preflight/Q-30-producer
  deployments; FN-WRK-11B/13B/15B/18B and FN-OPS-03B are separately deployed
  exact Q-31 continuations with distinct functions, event-source mappings and
  execution roles. A Lambda mapping cannot supply a per-mapping role, so a code
  package may be shared but a deployable/role cannot. Each B role only verifies
  one receipt and invokes one FN-WRK-29 alias; the broker alone writes AUTH/
  ERASURE/SECJOURNAL and one DATA-22 single-target/fan-out control. FN-WRK-30
  pages leaves and FN-EVT-13/14 alone send fixed command queues. Real temporary
  API/A/B credentials—not simulation alone—must receive AccessDenied for raw
  protected UpdateItem/TransactWrite and unqualified/version/sibling aliases.
  A/B/broker/planner direct SendMessage and synchronous cross-hop waits fail.
- Production backup policy tests require ORG-06/ORG-11 membership in the same
  allowlisted Organization, AWS Backup trusted/cross-account access, both
  advanced-DynamoDB Region preferences, exact CMK/vault policies and an explicit
  export/import fallback. Settings/account/Region/quota drift fails the gate.
- SEC-33 IaC pins the secondary Cognito pre-token trigger ARN/version/alias/IAM
  and independently provisions/drift-checks Region-specific WAF, email/SMS, log-
  export, tags and the retained environment/issuer IdentityRecoveryGeneration
  authority. Missing parity cannot route identity traffic. Contract tests require
  current tenant/membership/grant/RecoveryAuthEpoch only on tenant-bound human/
  M2M business tokens; bootstrap must omit all tenant claims and carry only
  ActorContext, exact client/class and current IdentityRecoveryGeneration.
- Q-18 control/evidence, Q-22 export/erasure/cleanup, Q-23 export-start/decision/
  participant-result and Q-30/31 producers use distinct physical lanes/event-
  source ARNs. AWS and LEG-03 participant export/erasure/cleanup use distinct
  actual credentials. Wrong-lane bodies are rejected before deserialization;
  lifecycle/placement/erasure effect boundaries independently verify the full
  SEC-32 receipt, frozen membership/epochs and current protected phase.
- No Tenant Management protected/control semantic dispatcher maps DATA-11/16/18
  streams; the separately scoped R1 DATA-12 usage dispatcher cannot access them.
  FN-EVT-15/16 each receive one physical metadata-only DATA-23 fact lane and may
  publish only one fixed source/detail-type/custom bus. Actual stream sentinels
  prove protected/sibling images never enter invocation; closed-field/log/event
  sentinels prove no exfiltration, and fixed-shard recovery works beyond 24 h
  without Scan.
- Run policy simulation and negative tests for cross-context table/queue/secret
  access in the AWS sandbox.
- Run IDOR/confused-deputy tests across path/body/query/header, DynamoDB base/GSI/
  batch/transaction paths, S3 prefix/presign/reference, EventBridge/SQS/replay,
  WebSocket connection, publisher credentials and model prompt/cache/evidence.
  A shared Lambda role is never accepted as proof of row isolation.

### 3.6 Arm build and package verification

For each `cmd/<handler>`:

```bash
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 \
  go build -trimpath -tags lambda.norpc -ldflags="-s -w" \
  -o build/<handler>/bootstrap ./cmd/<handler>
```

The gate verifies:

- ELF is Linux AArch64 and statically linked as approved.
- File is executable, named `bootstrap`, and at the ZIP root.
- ZIP and uncompressed sizes are under internal budgets well below Lambda limits.
- No source, test fixture, `.git`, secret, cache, or unrelated handler enters the
  ZIP.
- Repeated builds in the controlled builder produce the expected reproducibility
  result or record an explained build-metadata difference.
- SAM template references exact artifact hashes, runtime, Arm architecture,
  version/alias, timeout, memory, concurrency, observability policy, and code-
  signing config. Every handler has a log group except FN-WRK-21, whose gate
  requires no application log group/permission and supervisor/service-metric
  observability.

### 3.7 Tenant-isolation gate

The gate generates at least Tenant A, Tenant B, and explicit Platform fixtures
and asserts the same operation through HTTP DTO, application port, repository,
event, queue, object, cache/model, projection and response mappings. Static rules
reject scope-less overloads, tenant-facing scans and GSIs without a tenant-leading
partition. Golden tests prove identical IDs/keys across tenants remain distinct.
One positive fixture exercises only the closed `TENANT_BOOTSTRAP_TRANSITION`
builder. Static analysis allowlists only the exact FN-WRK-29 bootstrap alias/builder and
item-kind set; adding a second request/tenant, business or derived item, provider
effect, N-target transaction, wrong prospective ID/request/receipt or calling
the builder from API/A/B is a release-blocking negative. Compiled bootstrap and
final-placement cohorts pass at 32 actions/1 MiB and fail at +1; terminal
offboarding passes at 16/512 KiB and fails at +1 before its safety intent.

Negative fixtures include forged/missing/conflicting tenant selectors, stale
membership/lifecycle/authority/placement epochs, internally mixed-scope
envelopes/application batches and mixed-tenant SQS deliveries with per-record
partial failure, S3 path/
presign escape/replay and version-delete-marker residue, stale CPO watch fan-out,
cross-tenant event replay, WebSocket subscription, credential envelope and
exact-hash model-cache reuse. Object fixtures add malicious/ambiguous magic,
archive traversal/decompression bombs, missing/late/duplicate/disagreeing
raw GuardDuty results with schema/account/Region/plan/bucket/version/eTag
mismatch, early-event-before-GSI retries, forged/old-attempt SEC-29 results,
default-bus/custom-bus confusion and Q-26 cross-lane impersonation (candidate
outbox CMD-OBJ-001 on either non-candidate lane, FN-WRK-20 CMD-OBJ-002 on either
non-deadline lane, and FN-WRK-25 RES-OBJ-002 on either non-verdict lane),
including queue-ARN/schema mismatch before deserialization,
broker capability leakage, sandbox AWS/network/log denial, object/capability
sentinels in every allowed/unknown/error/oversize response shape proving the
broker emits only a newly constructed closed fixed-field DTO or
`SANDBOX_UNKNOWN`, attacker-controlled
and sentinel-encoded DNS denial with no authoritative lookup/query-name log
while the exact regional S3 name and trusted in-query CNAME chain still work;
direct CNAME-target lookup remains blocked, and cross-tenant warm
execution-environment persistence, deadline-vs-late-clean races and copy-before-pin
adoption/deletion. Sentinels in method/path/query/referrer/user-agent and failed
requests prove S3-09 server-access logs, CloudTrail object data events and raw
sandbox flow logs are absent while management events/fixed aggregate metrics
remain. IaC asserts immutable FN-WRK-21
`TenancyConfig.TenantIsolationMode=PER_TENANT`, no provisioned concurrency/
SnapStart/Function URL, mandatory NET-14 exact S3 allow-before-block-`*`
association with no query-name logging, S3-09 data/access-log and sandbox raw-
flow-log exclusions, fair-queue group wiring, per-workload concurrency,
tenant plus cell admission controls, platform-store
separation, and no claim of per-row isolation from a shared Lambda role.
For FN-WRK-23, IaC also asserts positive per-Q-26-lane event-source
`MaximumConcurrency`, a capped candidate lane, reserved concurrency at least the
sum of candidate/deadline/verdict maxima and account headroom. A candidate-flood
skew test must keep service-verdict/deadline resolution within its SLO.

Safety fixtures add Q-16/Q-18/Q-22/Q-23/Q-30/Q-31 cross-lane impersonation, deterministic
Object-Lock key/checksum/retention, DATA-20 conflict/replay, SEC-32 rotation/
revocation, receipt local-claim mismatch and write → index → sign → continuation
crashes. Lifecycle fixtures crash before/after the source+DATA-21 start commit,
FN-EVT-10/11 Q-30 send, start receipt claim, broker alias, DATA-22 control,
every FN-WRK-30 page, FN-EVT-13/14 send/mark/reconcile, Q-16 start, every context
fence/ack, final-negative Q-30/receipt and suspended DATA-11/18 commit. They prove
no `suspending`, Q-16 or fence before `LIFECYCLE_START_FENCE`, no final state/
epoch before the distinct `SECURITY_NEGATIVE`, and no raw lifecycle or ack role
can enter the Q-16 start lane. Direct membership/grant/entitlement reductions
cannot publish changed before their exact FN-WRK-27 receipt and broker alias;
increase/reactivation uses only its monotonic-increase alias. Actual A credentials
attempt early/cross-tenant/cross-context DATA-22 work; every fence/erasure target
rejects unless full SEC-32, frozen membership/epochs, current protected phase
and wave ID match. Fan-out next/terminal stages require complete count/hash/high-
water coverage, including at-cap/+1 and crash-every-page cases.
Every protected or ORCH fact transition also crashes before/after its DATA-23
commit, stream wake, FN-EVT-15 PutEvents and mark; FN-EVT-16 recovers the same
stable event ID beyond retention. Transition-without-event and event-without-
transition restore skews reconstruct only exact canonical evidence or quarantine.
Publication fixtures prove closed EVT-PUB-001 carries the immutable
tenant/channel/connection/publication/approval-version/hash/event tuple,
EventBridge durably targets Q-32 under SEC-34, FN-EVT-12 alone recomputes its canonical group and sends Q-10 with explicit
stable command deduplication, and FN-WRK-11A condition-matches a DATA-04 reload;
crashes before/after Q-10 send leave/redrive Q-32 and reuse stable event/command
IDs, while a forced target failure reaches the encrypted target DLQ;
Q-10/Q-30/Q-31
preserve group/source sequence, FIFO handlers stop at first failure, and delayed,
reordered or cross-lane OAuth/effect receipts cannot claim past the next local
sequence. Simulation plus real credentials deny provider/decrypt/protected
transition to A roles, raw AUTH/ERASURE/SECJOURNAL writes to API/A/B and Q-30/
original/cross-action/sibling broker aliases to B. DATA-22 sentinels prove one
physical stream invocation never receives DATA-11 protected or sibling-lane
records; real KMS/queue delivery accepts only exact FN-EVT-13/14. A lost stream
wake beyond 24 hours is recovered through the bounded fixed-shard pending index
without Scan. HTTP-origin tests additionally crash before/after the source+DATA-21
transaction, DATA-21 stream wake, exact Q-30 send and conditional delivery mark;
FN-EVT-11 recovers an intentionally lost/expired stream wake with the same
message ID. Bootstrap fixtures prove the pre-authority item is manifest-bound
and its tenant-control lane holdings are created with TenantScope; publishing/
later lane activation before `HOLDING_REGISTRATION` is denied. They prove APIs
return `202`, FN-EVT-10/11 alone hand off Q-30,
FN-WRK-27/28 alone continue exact actions and tenant-control continuations only
invoke their FN-WRK-29 alias,
and no projection/object/cache copy exists before its holding receipt. Account/
Region loss before/after tenant-ID receipt, local reservation, placement/
RecoveryAuthEpoch activation, provider receipt/checkpoint/call and terminal
erasure proves missing evidence stops progress while orphan evidence becomes a
conservative deny/reconcile intent. Legacy Node fixtures prove the same
protected producer/continuation split and receipt-plus-DATA-19 checkpoint.
Initial provisioning additionally races concurrent, out-of-order and duplicate
holding receipts. Exactly one versioned checklist advance wins at a time; only
the transaction that completes the frozen count/hash may write `active` plus
EVT-TEN-011, a crash before commit retries from Q-31 and a crash after commit is
a semantic no-op. CI rejects any separately deployed provisioning finalizer
trigger or alias.
DATA-12 reservation tests crash before/after its aggregate + co-located
EVT-TEN-007 outbox transaction. Actual FN-API-11/FN-WRK-14 and DATA-12-scoped
FN-EVT-01/02 credentials can write/read only that family and fixed fact route;
they fail DATA-11/16/18, sibling source/type/bus and FN-EVT-15/16 lane access.
LEG-03 actual export credentials fail every delete/abort/cleanup operation;
erasure and cleanup fail sibling routes/collections. Identity fixtures execute SEC-33 issuer/ActorSubjectId/passkey/MFA/M2M,
secondary trigger/WAF/log/notification/tag parity and stale-token denial. They
separately reject a tenant business token missing/stale RecoveryAuthEpoch and a
bootstrap token with any tenant/membership/grant/placement/tenant-epoch claim or
missing/stale IdentityRecoveryGeneration; otherwise every serving route remains
disabled.
Placement fault injection additionally covers account/Region loss before and
after `PLACEMENT_START_FENCE`, each source-context fence, finalize, each target
activation and final `SECURITY_NEGATIVE` receipt/commit; no recovery point can
restore an active old source or serve a partially activated target.

Uniform load is insufficient. The cloud/staging job makes one tenant dominate
traffic, duration, queue dwell, hot keys and model budget and records the
conforming-tenant impact SLO. It also rehearses suspension/offboarding including
holding freeze, staged erase/residual cleanup/independent absence evidence and
outstanding capability fencing, immutable erasure-ledger application,
one-tenant restore from a quarantined whole-table backup, and the full
prepared/source-fenced/final-ready/activated pool-to-cell protocol. Any
cross-tenant effect is a release-
blocking security failure, not an accepted test flake.

## 4. Ephemeral AWS verification

Local emulators are useful but cannot prove IAM, API Gateway, Cognito, DynamoDB
transactions/streams, EventBridge/SQS redrive, Step Functions, KMS, code signing,
or CodeDeploy behavior. Trusted pull requests or post-merge workflows deploy a
unique, tagged development stack with synthetic data and an expiry timestamp.

Required cloud tests:

- Regional REST API/JWT allow/deny, request-size, CORS, throttling, and
  pagination behavior.
- Cognito user-pool WAF association/logging and authentication/recovery false-
  positive tests; deletion protection/retain/Config drift denial; account-level
  `UserAuthentication`, `UserCreation` and `AccountRecovery` quota headroom plus
  `CallCount`/`ThrottleCount` alarms. SEC-33 Region-loss tests recreate and
  compare secondary pre-token trigger ARN/version/alias/IAM, WAF, email/SMS,
  log export, tags and IdentityRecoveryGeneration. Tenant-bound human/M2M tokens
  must carry current server-controlled tenant claims/RecoveryAuthEpoch;
  bootstrap must carry only ActorContext, exact client/class and current
  IdentityRecoveryGeneration. Cross-class claims or stale values fail admission.
- DynamoDB transaction cancellation, optimistic conflicts, item/transaction
  bounds, stream filter, outbox dispatch, and inbox duplicate handling. DATA-22
  tests cover physical stream isolation, tenant/reverse keys, fixed-shard overdue
  Query with no Scan, fan-out page cursor/high-water/coverage and lost wake after
  stream retention.
- Tenant Management DATA-23 actual-role test: no DATA-11/16/18 GetRecords,
  protected/sibling sentinel never reaches invocation/log/event, only exact
  custom bus/source/detail type succeeds, and overdue recovery uses Query/no Scan.
- Crash after EventBridge acceptance but before outbox status update.
- SQS partial batch responses, visibility, concurrency, poison record, DLQ, and
  authorized replay.
- Step Functions timeout/retry/catch/terminal state and duplicate start.
- KMS/secret denied access, encryption context, and rotation behavior.
- Production DATA-16 evidence requires versioned S3-02 Object Lock, independent
  account/key/policy, retention/legal-hold authority separation and drift/write-
  failure denial; R0B destination requires approved Vault Lock and completed-
  copy-age evidence.
- Native DynamoDB R0B tests assert same-Organization membership, AWS Backup
  trusted/cross-account access, both advanced-feature Region preferences,
  feature availability, CMK/vault/account allowlists and copy-job headroom, then
  require a completed ORG-06→ORG-11 copy and destination restore. A failed
  preflight can exercise only the documented export/import fallback and cannot
  report snapshot-copy evidence.
- ORG-11 selected-recovery-Region integration drives every safety intent through
  Q-30 → FN-WRK-26 → deterministic S3-02 Object Lock → DATA-20 → SEC-32
  RES-TEN-002 → Q-31 → condition-checked source transition. Inject failure at
  every edge; no protected action occurs without the receipt and no orphan
  receipt permits access or a blind provider retry.
- Lifecycle recovery injects account/Region loss before/after the start intent,
  DATA-20/receipt, `suspending`, every Q-16/Q-15 context fence/ack, final negative
  and suspended epoch commit. Restore can only apply the conservative off-account
  intent: no older active/unfenced point becomes serving and no fence precedes
  the start receipt.
- Tenant-api and publishing-api receipt flows return `202` after the atomic
  source-pending+DATA-21 commit. Exact DATA-21 stream/scheduled FN-EVT-10/11 mappings
  deliver/recover one Q-30 lane and exact Q-31 mappings invoke FN-WRK-27/28.
  Inject crashes before/after local commit, stream wake, Q-30 acceptance,
  delivery mark, receipt claim, local transition, token decrypt and provider
  call—including wake expiry—and prove no stranded accepted work, synchronous
  API wait, direct API send or alternate continuation exists.
- Cross-context IAM negative tests.
- Tenant A/Tenant B/Platform API, table/GSI/no-scan, S3/presign, event/group,
  cache/model, connection and lifecycle/epoch negative tests.
- Quarantine upload completion → Q-26 candidate lane plus exact context-owned
  bucket/plan native-service default-bus rule → raw Q-29 → FN-WRK-25 strong
  candidate join → RES-OBJ-002/tenant-fair Q-26 service-verdict lane, with
  FN-WRK-20 isolated on the Q-26 deadline lane →
  broker/`PER_TENANT` sandbox/supervisor → SEC-29 RES-OBJ-001/Q-28 → promoter
  test, including early index, wrong plan/eTag, conflicting verdict, profile/
  GuardDuty/sandbox/copy capacity, cross-tenant warm-reuse, unknown deadline,
  malicious object, raw-response/body/capability sentinel non-leakage into
  supervisor state/log/trace/queue/attestation, old-attempt rejection and copy/pin
  crash recovery.
- One-tenant skew across API, queue, slow work, DynamoDB and model/provider
  budgets; quiet-tenant p95/p99/error/queue-dwell objectives must hold.
- Suspension/offboarding fence, registered shadow/derived holdings, staged
  erase/cleanup/RES-TEN-001 evidence, `ERASURE_START_FENCE`/
  `ERASURE_TERMINAL_INTENT` RES-TEN-002
  receipts, Q-18/22/23 producer lanes, split AWS/Node participant credentials,
  erasure-ledger/safety-index replay, DATA-22 protected/ORCH↔intent restore in
  both skew directions before FN-WRK-30/FN-EVT-13/14 enablement, single-tenant
  extraction from a whole-table PITR restore, and pool-to-cell/silo
  prepare/finalize/activate/rollback.
- WebSocket connect/disconnect/reconnect/status fallback when enabled.
- CloudWatch alarm and deployment-hook wiring.
- Stack deletion and retained-resource policy.

Preview teardown is part of the gate. A leaked stack opens an incident/cost issue.

## 5. Build-once release bundle

### Exact release-SHA admission

`release.yml` checks out the protected merge/release commit by full SHA and calls
the reusable verification workflow with that SHA. It reruns—or cryptographically
verifies reusable job artifacts whose attestation subject is exactly that SHA—
every required quality, test, architecture, contract, security, docs/diagram,
IaC, Arm build, and package gate. A green pull-request run for a parent commit is
supplementary evidence and cannot authorize release of a different merge commit.
Release admission itself has no environment-deployment role.

After exact-SHA admission, `release.yml` creates one bundle:

```text
release/<releaseId>/
  manifest.json
  templates/root.packaged.yaml
  templates/*.yaml
  functions/<handler>/<sha256>.zip
  contracts/openapi.json
  contracts/events/*.schema.json
  contracts/commands/*.schema.json
  sbom/*.cdx.json
  provenance/*.intoto.jsonl
  signatures/*
  evidence/pr-verification.json
  docs/requirements-trace.json
```

The restricted artifact bucket uses versioning, KMS, content-addressed keys,
write-once policy/retention, access logging, and cross-account read grants for
promotion roles. The release role can write a new hash but cannot overwrite or
delete an existing release.

### Manifest minimum schema

```json
{
  "releaseId": "opaque-id",
  "commitSha": "full-git-sha",
  "sourceTreeHash": "sha256",
  "goToolchain": "exact-version",
  "samCli": "exact-version",
  "plantUml": "exact-version-and-sha256",
  "functions": [{"name": "query-api", "zipSha256": "sha256", "sbomSha256": "sha256"}],
  "templates": [{"path": "root.packaged.yaml", "sha256": "sha256"}],
  "contracts": [{"id": "EVT-CNT-001", "sha256": "sha256"}],
  "provenanceSha256": "sha256",
  "requirementEvidenceSha256": "sha256"
}
```

AWS Signer signs production-eligible ZIPs. The release job verifies its own
uploaded objects and signature before marking the release `candidate`.

## 6. OIDC and role model

| Role | Trusted subject | Allowed actions | Explicitly denied |
| --- | --- | --- | --- |
| PR validation | none or GitHub read token only | No AWS production action | All environment deployment |
| Preview deploy | exact repository and preview workflow/ref | Assume dev CloudFormation role; tagged preview stack only | Stage/prod, IAM/SCP/security baseline mutation |
| Release writer | protected `main` workflow | Put new content-addressed release objects, Signer request | Overwrite/delete, environment deploy |
| Development deploy | protected promotion workflow/environment | Dev change sets and alias routing | Stage/prod |
| Staging deploy | protected staging environment | Staging change sets and alias routing | Production |
| Production workload deploy | protected production environment | Approved ORG-06/source-account change set and CodeDeploy | ORG-11 mutation, unreviewed template/artifact, arbitrary IAM |
| Recovery-safety deploy | separately protected recovery-safety environment | Approved ORG-11 change set for Q-30/FN-WRK-26/S3-02/DATA-20/SEC-32/Q-31 send policy only | Source workload alias/business data, security/log archive, retention reduction/delete, arbitrary IAM |
| Rollback | protected incident workflow/environment | Route alias to recorded previous version; invoke tests | Build/upload/delete/data overwrite |

OIDC trust checks organization, repository, workflow/ref or reusable-workflow
identity, audience, and GitHub environment. Session duration and name are bounded;
CloudTrail records release/environment context. CloudFormation assumes separate
source-workload and ORG-11 execution roles with permissions boundaries so GitHub
receives no raw resource permissions and neither role crosses the recovery/
source authority boundary.

## 7. Environment promotion

### What an environment is, and is not

An environment is a promotion target selected by a release identifier. It is not
a branch. `main` is the only long-lived branch (development plan section 3.1,
enforced by `tools/repocheck`); there is no `develop`, no `staging` branch and no
`production` branch, and there is no path to an environment that does not pass
through `main`.

What differs between environments is configuration, approval and evidence — the
role assumed, the change set reviewed, the data and secrets available, the tests
run, the soak required. What never differs is the source revision or the artifact
bytes: one bundle is built once from a protected `main` commit and promoted
unchanged (invariants 1 and 2, P-27).

Local is the fourth environment and the odd one out: it is not a deployment
target at all. It is the clean-clone verification of P-32 — `make verify` proves
the domain, application, contract and adapter layers with no cloud credential.
Local differs by having no cloud, not by tracking a different branch.

ADR-0030 records this decision, including the per-environment-branch alternative
and why it is rejected.

### What exists today

Two of the seven workflows in section 2 exist: `pr-verify.yml` and
`artifact-integrity.yml`, neither of which touches AWS. The other five —
`release.yml`, `promote.yml`, `rollback.yml`, `preview.yml` and
`teardown-preview.yml` — are cloud-tier artifacts and cannot exist until
`docs/gates/G0.md` reads `Status: Approved`. `scripts/verify_artifacts.py`
enforces that mechanically: it refuses a workflow matching `aws-actions/`,
`configure-aws-credentials`, `sam deploy`, `cloudformation deploy`,
`cdk deploy` or `terraform apply`, and refuses `infra/`, `.tf`, `template.yaml`
and `samconfig.toml` outright.

So everything from here to section 12 is a target design, not a description of
running machinery. It is written in the present tense because that is how a
specification reads, and no part of it is evidence that anything is deployed.

### Development

1. Verify release manifest, signatures, SBOM/provenance, and source admission.
2. Create/review the CloudFormation change set.
3. Deploy the identical artifacts.
4. Run cloud contract/integration, migration dry-run, observability, and teardown
   safety tests.
5. Record a deployment receipt; failed evidence blocks staging.

### Staging

1. Protected approval consumes the same release ID and hashes.
2. Apply production-like configuration without production secrets/data.
3. Run load, Arm memory tuning, duplicate/crash/replay, backup/restore,
   dependency-denial, cost ceiling, tenant-isolation/skew/offboarding/placement,
   and rollback rehearsals using at least two adversarial tenants plus Platform.
4. Soak for the approved period. Failed SLO/security/cost evidence blocks
   production.

### Production

1. Human approval verifies release, change set, migration compatibility, risk,
   maintenance/rollback plan, and staging evidence.
2. A safety-contract change is additive and ordered: first deploy ORG-11 Q-30
   schema/queue, FN-WRK-26 writer, S3-02/DATA-20 policy and overlapping SEC-32
   verification metadata; next deploy source Q-31 queues/consumer mappings and
   FN-WRK-27/28 or named controller verifiers disabled; then deploy the exact
   source/action FN-EVT-10/11 streams, schedules, indexes and roles disabled.
   Only after cross-account probes pass enable continuations, dispatcher/
   reconciler producers and source aliases/APIs. Old Q-30/31
   lanes, schemas and SEC-32 verification keys remain until every retained
   command/receipt/replay window expires.
3. SAM publishes immutable Lambda versions and updates `live` aliases through
   CodeDeploy canary, initially 10% for 5 minutes where traffic volume makes that
   statistically useful. Low-volume functions use synthetic pre/post hooks and a
   longer observation window rather than pretending 10% is meaningful.
4. Pre-traffic hooks check configuration, contracts, secrets/KMS access, and
   read-only dependency health.
5. Alarms evaluate errors, latency, throttles, concurrency, queue age, outbox age,
   Step Functions failures, publication uncertainty, and business canaries.
6. Post-traffic hooks run non-destructive contract and reconciliation checks.
7. CodeDeploy completes or automatically routes back. One signed deployment
   receipt binds source and ORG-11 account/Region IDs, both template/change-set
   hashes, Q-30/31 ARNs, SEC-32 key policy/version set, exact function versions/
   weights, alarms, probes, observations and outcome.

## 8. Data and contract deployment policy

- DynamoDB changes are additive first: new attributes/indexes/readers, backfill,
  writer switch, compatibility observation, then retired readers/attributes.
- GSI creation/backfill is separately observed and cannot be coupled blindly to
  traffic shifting.
- Event/API breaking changes create a new major contract and overlap consumers.
- Recovery-safety contracts expand ORG-11 first and source consumers second,
  then switch producers. Cleanup is a later release only after queue/DLQ/receipt
  retention and replay evidence prove no old schema or verification key is live.
- Persisted item migrators remain available until every live/rollback version and
  retained replay item is compatible.
- Destructive cleanup is a later approved release with reconciliation and backup
  evidence.
- A function rollback never attempts to reverse data automatically. If data
  repair is needed, a domain-owned, audited repair command/runbook is used.

## 9. Automatic rollback

CodeDeploy rollback is triggered by alarm or failed hook and routes the alias to
the recorded prior immutable version. Rollback succeeds only when:

- Previous artifact and configuration remain available.
- Database and event changes are backward compatible.
- Queue consumers tolerate messages produced during the failed version.
- External side effects use idempotency/uncertainty ledgers.
- Rollback tests verify health, version, queue/outbox age, and business
  invariants.
- Safety-path rollback disables source API/command producers first, retains and
  drains or quarantines every old safety outbox plus Q-30/Q-31 lane under its old
  verifier, then disables source continuation consumers and finally the ORG-11
  writer. Old queues, keys, schemas and dispatcher/reconciler roles are never
  deleted while any retained outbox, receipt, replay or rollback version can
  reference them.

An X `uncertain` result, data corruption, leaked secret, or cross-context policy
breach stops traffic/deployments and starts the incident runbook; alias rollback
alone is not declared recovery.

## 10. Infrastructure change failure policy

Lambda alias rollback and CloudFormation rollback solve different failures.

- Every promotion creates and reviews a change set before execution. Stateful
  authorities use explicit `DeletionPolicy` and `UpdateReplacePolicy`; a normal
  application release cannot replace/delete a table, evidence bucket, KMS key,
  or retained log/audit resource silently.
- If a change set fails, CloudFormation's stack rollback is allowed to restore
  the previous infrastructure state. The pipeline waits for the terminal stack
  event and verifies drift, edge routing, IAM, alarms, event mappings, and data
  resources before any traffic decision.
- `UPDATE_ROLLBACK_FAILED` invokes a protected incident workflow. `continue-update-
  rollback` may skip only resources named in an approved runbook after their
  actual state is inspected; it is never an automatic blanket retry.
- Partially applied IAM, API/WAF, queue/event mapping, or networking changes are
  tested in staging with injected failure. The evidence proves either full
  rollback or an explicit safe continue-forward change set.
- DynamoDB/S3 content is not overwritten to mimic infrastructure rollback. Data
  migration/repair uses domain-owned commands, backups, and reconciliation.
- A failed stack remains deployment-blocking until stack status, drift, aliases,
  data compatibility, alarms, and the deployment receipt agree.

## 11. Evidence and retention

| Evidence | Retention baseline | Authority |
| --- | --- | --- |
| PR test/coverage/architecture/contract reports | At least active support window | Artifact store/GitHub plus release references |
| SBOM/provenance/signatures/manifest | Life of artifact plus audit retention | Versioned release bucket |
| Cloud integration/fault/restore results | Release plus recovery-policy period | Evidence bucket |
| Change set and deployment receipt | Production audit retention | Evidence bucket and CloudTrail references |
| Approval and rollback result | Production audit retention | Deployment receipt/domain audit as applicable |
| Vulnerability exception | Until fixed expiry; cannot be indefinite | Reviewed policy repository |

No GitHub log is the only copy of release evidence. Logs are sanitized; secrets,
OAuth callbacks, article bodies, prompts, and tokens are never uploaded.

## 12. Scheduled assurance

- Daily/weekly dependency, action-SHA, base runtime, and `provided.al2023`
  lifecycle checks.
- CodeQL, secret, license, and vulnerability rescans of active releases.
- Synthetic API/auth/source checks with no publication side effect.
- Monthly IAM Access Analyzer/stale-permission and cost/right-sizing review.
- Contract replay and projection rebuild tests.
- SEC-27/29 result-signature/key-rotation/revocation vectors, RES-OBJ-002 exact
  transport-producer/conflict vectors and GuardDuty Q-29 normalizer/
  protection-plan/result-route/capacity health checks; custom-bus producer
  conditions, default-bus workload/cross-account denial and direct-queue lane
  ownership drift checks.
- SEC-34 EventBridge-to-SQS customer-key, exact rule/account queue-policy and
  encrypted target/DLQ delivery health; Q-32 age/DLQ and stable-ID replay checks.
- SEC-32/Q-30/31/S3-02/DATA-20 safety-receipt health, cross-account/cross-Region
  completion and conflict checks; SEC-33 identity-DR and FN-WRK-21 selected-
  Region `PER_TENANT` support preflight.
- Quarterly production-shaped whole-cell/single-tenant restore, erasure-ledger,
  regional recovery and pooled-placement rehearsal.
- Periodic Lambda Power Tuning after material workload/dependency changes.
- Automatic deletion of expired previews and alarm on residual resources.

## 13. CI/CD acceptance gates

- All actions/tools/modules are pinned and inventoried in the BOM/SBOM.
- Every handler cross-compiles to a verified Arm static `bootstrap` under the
  internal size budget.
- Architecture, contract, migration, security, and documentation checks pass.
- Command/fact/result schemas and canonical SEC-27/29 signature vectors pass;
  exact producers, deterministic IDs, replay and key lifecycle fail closed.
- Every application publisher names its custom bus and satisfies a role-specific
  `ForAllValues:StringEquals` source/detail-type condition for every batch entry;
  mixed allowed/foreign batches, default-bus omission/cross-account grants and
  direct-SQS cross-producer message-type impersonation fail closed.
- Every EventBridge SQS target/target DLQ passes SEC-34 customer-managed-key,
  exact rule/account policy and real delivery/DLQ tests; publication approval is
  durable Q-32 → FN-EVT-12 → Q-10 and survives both router crash windows.
- Canonical SEC-32 safety receipts, ORG-11 account/Region isolation, Q-23/30/31
  lane binding, all persistence/sign/continuation crash windows and account-loss
  tail recovery pass; SEC-33 either proves serving identity continuity or keeps
  all serving aliases/mappings disabled.
- Tenant context/scope static checks, paired-tenant contracts/IAM/adapters,
  fair-queue routing, hard usage reservations, skew SLO, lifecycle/offboarding,
  selective restore and placement prepare/fence/activate pass.
- OIDC negative tests prove untrusted refs/repos cannot assume environment roles.
- The release bundle is immutable, signed, attested, and verified after upload.
- Development and staging deploy the same production candidate hashes.
- Canary alarms and pre/post hooks can force a tested alias rollback.
- The previous binary reads active data/events throughout rollback.
- A deployment receipt can reconstruct commit, artifacts, templates, approver,
  target, versions, alarms, tests, and result without relying on a mutable tag.
