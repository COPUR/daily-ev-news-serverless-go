# AWS Serverless Bills of Materials

Status: Proposed procurement and provisioning baseline

Last reviewed: 2026-10-07

This document is the consolidated BOM for the proposed Go serverless repository.
It covers cloud resources, functions, data, eventing, identities, software,
tooling, observability, evidence, and cost inputs. Data-plane quantities are per
pooled cell and environment—not per tenant—unless stated otherwise; the initial
quantity is one cell per environment. Tenant placement, membership, erasure and
cross-cell admission resources explicitly marked control plane are one per
environment/Region. `Required` means required for the production target;
`Conditional` means provision only after its activation condition is approved.

No floating software version, mutable image tag, or unqualified `latest` value is
an acceptable production BOM identity. Exact module versions, action commit SHAs,
tool checksums, Lambda ZIP hashes, SBOMs, and CloudFormation template hashes are
recorded in the new repository's release manifest.

## 0. Minimal pilot BOM

The first repository milestone does not provision the full-product BOM. After
G0, only the approved read-only EPDK/CPO pilot and reliability slice are proposed
for staged instantiation:

| Pilot item | Phase | Included resources | Explicitly absent |
| --- | --- | --- | --- |
| Repository harness | M1 | Go/SAM/tooling, OIDC dev role, artifact bucket, signing test, JSON logs, one health Lambda | Production credentials/data, X/model/newsletter/catalog functions |
| Reliability slice | M2 | Tenant-control/fence fixture, one shadow CPO platform-reference plus tenant-overlay slice with scoped inbox/outbox, evidence S3 prefixes, stream, dispatcher/reconciler, EventBridge custom bus, SEC-31 producer/default-bus controls, fair queue/DLQ, alarms, tenant restore fixture; synthetic metadata-only DATA-21/FN-EVT-10/11 → ORG-11-equivalent FN-WRK-26/Q-30/31/DATA-20/S3-02/SEC-32 path plus FN-WRK-27 tenant-control continuation and bootstrap/later-lane holding fixtures; one auto-deleted synthetic object-validation stack containing FN-API-13/14, FN-WRK-20..25, S3-09, EVT-10, Q-26/28/29, SEC-28..31 and NET-13/14 with synthetic bytes only | Other product-context tables/workers, production object-validation activation/data and external side effects |
| Read-only pilot | M3 | `query-api`, selected REST/WAF or measured HTTP comparison stack, Cognito Tenant A/Tenant B identities, EPDK fixture/live-authorized ACL, scoped read-model projection | Tenant CPO mutation API, production authority, mutation aliases, publication/OAuth/model secrets |

All later BOM rows have an activation milestone. SAM templates fail review if a
resource is provisioned before its milestone/ADR/requirement is active.

| BOM prefix/resource family | Earliest activation | Gate |
| --- | --- | --- |
| ORG/SEC release and account baseline, TOOL/ART harness, FN-OPS-01/02 release hooks | M1 | G1 |
| Pilot EDGE, FN-API-01/FN-API-09..11/FN-API-12A/12B as required, FN-WRK-09/13A/13B/14/15A/15B/16/17 as required by the CPO/fence slice, FN-EVT-05, tenant-control DATA-21/FN-EVT-10/11 synthetic lanes, DATA-06/11..18, one semantic-outbox FN-EVT pair, pilot S3/EVT/Q/OBS/BAK slice | M1–M3 | G1–G3 |
| FN-OPS-03A/03B and Q-27/Q-31 disabled recovery slice | M2 | G2 |
| ORG-11 production trust boundary and source DATA-21/FN-EVT-10/11, FN-WRK-26/27, DATA-20, S3-02 safety prefix, Q-30/31, SEC-32, ART-19/RB-21 path | M2 synthetic; production before first protected action | G2 synthetic receipt/tail-loss drill; production account/Region/policy/holding gate before tenant-ID/holding/security-negative/external-effect/erasure action |
| Acquisition FN/DATA/Q/source NET resources | M4 | G4 |
| Synthetic FN-API-13/14, FN-WRK-20..25, S3-09, EVT-10, Q-26/28/29, SEC-28..31 and NET-13/14 object-validation test stack | M2 ephemeral only | G2; synthetic data, no product authority/credentials, budget-tagged and automatically destroyed |
| Content/Dedup/AI FN/DATA/Q/AI resources plus first product FN-API-13/14, FN-WRK-20..25, S3-09, EVT-10, Q-26/28/29, SEC-28..31 and NET-13/14 only for an activated untrusted-object context | M5 | G5 |
| Newsletter/Publishing/X/SES resources, durable Q-32 → FN-EVT-12 → Q-10 and separately permissioned FN-WRK-11A/11B publication path, Publishing OAuth DATA-21/FN-EVT-10/11 lanes after `HOLDING_REGISTRATION`, FN-WRK-28, FIFO Publishing Q-30/31, secrets and any context-local FN-API-13/14, FN-WRK-20..25, S3-09, EVT-10, Q-26/28/29, SEC-28..31/34 and NET-13/14 | M6 | G6 |
| Remaining CPO/Catalog/Admin resources, SEC-27 and any context-local FN-API-13/14, FN-WRK-20..25, S3-09, EVT-10, Q-26/28/29, SEC-28..31 and NET-13/14 | M7 | G7 |
| Production backup copies, full alarms, canaries, and cut-over routing | M8–M9 | G8–G9 |
| Conditional VPC/NAT, WebSocket, companion runtime, cache/search/multi-Region | Only its explicit ADR/trigger | Named gate |

## 1. AWS organization and account BOM

| ID | Item | Quantity | Status | Owner/purpose |
| --- | --- | ---: | --- | --- |
| ORG-01 | AWS Organizations organization | 1 | Required for production R0B; recommended for non-production | Account/SCP boundary and mandatory common-organization trust root for ORG-06 → ORG-11 AWS Backup copies. Production bootstrap enables AWS Backup trusted access and cross-account backup, pins source/destination account and organization IDs, and fails closed on organization drift; an environment that cannot satisfy this uses the separately approved native-export/import path and cannot claim BAK-04 snapshot-copy recovery |
| ORG-02 | Management account | 1 | Required | Billing, organization administration; no workloads |
| ORG-03 | Security/log-archive account | 1 | Recommended production baseline | Central audit and findings |
| ORG-04 | Development workload account | 1 | Required | Ephemeral/shared development stacks |
| ORG-05 | Staging workload account | 1 | Required | Production-shaped promotion and recovery rehearsal |
| ORG-06 | Production workload account | 1 | Required | Hosts only explicitly cut-over context authorities; remaining contexts stay authoritative in Node/MongoDB |
| ORG-07 | Workload organizational units | At least non-prod and prod | Required | SCP separation |
| ORG-08 | SCP baseline | One approved policy set per OU | Required | Deny unsupported Regions, public storage, broad IAM, and control-plane bypass |
| ORG-09 | AWS IAM Identity Center | 1 organization instance | Recommended | Human federation and permission sets |
| ORG-10 | AWS Budgets and cost-anomaly monitors | At least 1/account plus context tags | Required | Spend control and notification |
| ORG-11 | Recovery-safety/evidence account | 1 production, with a selected recovery Region distinct from the primary | Required before any production safety-critical source action | Hosts only Q-30/FN-WRK-26, DATA-20, S3-02 safety-recovery prefix, SEC-32 and R0B vault/copies. Separate recovery OU/SCP, deployment/read roles, KMS/bucket/vault retention guards, budgets and Region ownership; source workloads can enqueue exact intents but cannot administer/read/delete/sign. Security/log archive cannot host this application workload |

For a small existing AWS organization, ORG-02 and ORG-03 may already exist. The
architecture consumes them; it does not duplicate them. ORG-11 is a distinct
production trust boundary and is never collapsed into management or security/
log archive; a non-production rehearsal account may host only synthetic replicas.

## 2. Edge and identity BOM

| ID | AWS resource | Quantity | Status | Key configuration |
| --- | --- | ---: | --- | --- |
| EDGE-01 | Route 53 hosted zone/records | Existing zone plus records | Required for custom domains | Alias records; DNS changes audited |
| EDGE-02 | ACM certificates | 1 edge certificate plus API certificate as Region requires | Required | DNS validation and expiry alarm |
| EDGE-03 | CloudFront distribution | 1 | Required when dashboard is hosted | Private S3 origin, TLS, compression, bounded cache policies |
| EDGE-04 | S3 dashboard bucket | 1 | Required when dashboard is hosted | Block Public Access; CloudFront origin access control only |
| EDGE-05 | AWS WAF web ACL | 1 attached to the Regional REST API, plus CloudFront ACL when the UI needs separate policy | Required for public production | Managed baseline, rate, request-size, IP/reputation rules |
| EDGE-05A | Cognito user-pool AWS WAF web ACL | 1/environment user pool | Required for public production identity | Associated directly with EDGE-08; identity-specific rate/IP/reputation/bot policy, CAPTCHA only where flow-compatible, logs/alarms, and no assumption that EDGE-05 protects Cognito managed-login or API endpoints |
| EDGE-06 | Regional API Gateway REST API | 1 | Required production baseline | `/v1`, access logs, Cognito/Lambda authorizer, request validation, throttles, exact CORS, WAF association |
| EDGE-06A | API Gateway HTTP API | 0 initially | Conditional lean pilot alternative; cannot receive WAF directly | Requires an ADR that accepts the security/feature trade-off and updates pricing/tests |
| EDGE-07 | API Gateway WebSocket API | 1 | Conditional on measured push-progress need | `$connect`, `$disconnect`, progress only; polling fallback |
| EDGE-08 | Cognito User Pool | 1 | Required for AWS-native user identity | Essentials or Plus for passkeys/WebAuthn; token lifetimes and Plus threat protection by risk/cost decision; `DeletionProtection=ACTIVE`, CloudFormation `DeletionPolicy`/`UpdateReplacePolicy: Retain`, Config/drift alarm, and approved destructive-change runbook. Not assumed recoverable from data backup; SEC-33 decides serving continuity |
| EDGE-09 | Cognito app client | One per trusted client type | Required | No client secret in browser; exact callbacks/logout URLs |
| EDGE-10 | Cognito custom domain | 1 | Recommended | Stable relying-party/custom sign-in domain |
| EDGE-11 | API Gateway stages/custom domains | One stage/domain per environment | Required | No shared production/non-production stage |
| EDGE-12 | Tenant-bound token customization/access integration | One per user pool/client flow as approved | Required for tenant routes | Separate bootstrap/business token classes. Tenant-bound human/M2M business tokens carry server-controlled `tenant_id`, membership/grant/version and logical `RecoveryAuthEpoch` serialized only as `recovery_auth_epoch`; tenant switching issues a new token. Bootstrap carries ActorContext, exact client/class and SEC-33 environment/issuer logical `IdentityRecoveryGeneration` serialized only as `identity_recovery_generation`—never tenant claims. Alias/casing variants fail |
| EDGE-13 | Placement router | 0 initially; one per environment/Region before cell 2 | Conditional on another cell/Silo | Verified token plus authoritative admission decision and strongly consistent exact-key DATA-11 placement/lifecycle read; nonce/request-bound target over IAM/SigV4-authenticated invoke; no client tenant/cell authority or hidden routing store |

Shield Standard is inherent for supported edge services and does not require a
separate resource. Shield Advanced is conditional on business impact, DDoS risk,
support model, and cost approval.

## 3. Lambda function BOM

All functions use `Runtime: provided.al2023`, `Architectures: [arm64]`,
`Handler: bootstrap`, a published version, and a `live` alias. Each function has
an explicit log group, execution role, timeout, memory, ephemeral storage,
concurrency policy, tracing setting, alarms, and deployment preference, except
FN-WRK-21: the hostile parser intentionally has no application log group or
Logs permission and is observed only through Lambda service metrics and bounded
supervisor telemetry.

### 3.1 Synchronous functions

| ID | Deployable | Initial instances | Authority/IAM scope | Initial memory / timeout |
| --- | --- | ---: | --- | --- |
| FN-API-01 | `query-api` | 1 | Read model and prebuilt safe-view objects only; no tenant domain-object body/quarantine read (FN-API-14 owns those) | 512 MB / 10 s |
| FN-API-02 | `source-api` | 1 | Acquisition commands/table | 512 MB / 10 s |
| FN-API-03 | `content-api` | 1 | Content commands/table | 512 MB / 10 s |
| FN-API-04 | `publishing-api` | 1 | DATA-04 Publishing commands/token envelope. An OAuth callback/refresh command uses one same-account/Region `TransactWriteItems` to store the short-lived KMS-encrypted pending intent plus its metadata-only exact DATA-21 safety-intent outbox item, returns `202` plus status, and has no Q-30/provider permission. FN-EVT-10/11 alone deliver or recover the outbox into the bound Q-30 lane; FN-WRK-28 alone consumes the matching Q-31 receipt and continues. Receipt or dispatch outage means no provider call | 512 MB / 10 s |
| FN-API-05 | `newsletter-api` | 1 | Newsletter commands/table | 512 MB / 10 s |
| FN-API-06 | `cpo-api` | 1 from M7 | Tenant CPO watch/filter/notification-policy commands and DATA-06 only; no platform reference write | 512 MB / 10 s |
| FN-API-07 | `catalog-api` | 1 | Catalog commands/table | 512 MB / 10 s |
| FN-API-08 | `operations-api` | 1 | Workflow commands/status only | 512 MB / 10 s |
| FN-API-09 | `tenant-api` | 1 | Tenant command boundary with DATA-11 ORCH-prefix write only; no protected DATA-11/16/18, Q-30, fence or participant write. Protected HTTP reductions commit ORCH pending + exact DATA-21 and return `202`. Provisioning binds server ID/initial manifest in `PLATFORM#ORCH#...`. Increase/reactivate may invoke only its exact FN-WRK-29 alias, which rejects non-monotonic/stale/fenced changes. Receipt continuations—not API—invoke receipt aliases. Unqualified/other alias invocation is denied; no API wait for protected reductions | 512 MB / 10 s |
| FN-API-10 | `session-api` | 1/environment control plane | Exact-subject DATA-15 read and approved identity-selection port only; no business/tenant-control write | 256 MB / 10 s |
| FN-API-11 | `tenant-admission-api` | 1/environment control plane | Internal `TenantAccessDecision` plus `TenantUsagePort`; one bounded read-only DATA-11 `TransactGetItems` (or version-fenced equivalent), IAM/SigV4-authenticated request and nonce/principal/scope/grant/version/epoch/issued/expiry-bound response. Usage writes only DATA-12 reservation + co-located EVT-TEN-007 outbox atomically; no DATA-11/16/18 write, DATA-23/sibling fact lane, public route or commercial billing authority | 512 MB / 10 s |
| FN-API-12A | `platform-source-api` | 1 in the Acquisition `PlatformAuthorityBinding` cell when active | Separate platform-source operator grant and DATA-13 commands only; no CPO or tenant-table access | 512 MB / 10 s |
| FN-API-12B | `platform-cpo-api` | 1 in the CPO `PlatformAuthorityBinding` cell when active | Separate platform-CPO operator grant and DATA-14 command queue/table only; no Acquisition or tenant-table access | 512 MB / 10 s |
| FN-API-13 | `object-upload-api-<context>` | One per activated object-owning context/cell | Context reservation/part leases and exact S3-09 quarantine prefix; broker-only multipart create/complete/abort and very short-lived exact `UploadPart` presign with signed checksum/length; completion stays non-claimable, no general put/list/cross-context authority | 512 MB / 10 s |
| FN-API-14 | `object-read-api-<context>` | One per activated tenant-object read context/cell | Current TenantAccessDecision plus opaque validated object reference; exact S3 key/version and server-capped Range read only, forced validated media type/safe disposition/`nosniff`; no presign/list/cross-context authority | 512–1,024 MB / 10 s |
| FN-API-16 | `content-editorial-api` | 1/environment/cell | Content and editorial commands and queries under `/v1/tenants/{tenantId}/articles`. Derives `TenantContext` from a verified principal plus the `TenantAccessDecision` port, asserts the path tenant against it, and reaches only the Content context table and the Media `IsCoverAssetValidated` port; no cross-context table, no S3 capability, no secret read. Proposed under ADR-0021 and ADR-0022; requirement IDs USR-DDD-001, DDD-001..004, TEN-001..004. Outside a deployed environment only, the verified principal may come from the development-only source in ADR-0029, which is off unless explicitly named and confers no authority; the production principal source is ADR-0006's authorizer. Execution role `daily-ev-news-content-editorial-api-<env>` | 512 MB / 10 s |
| FN-EDGE-01 | `tenant-placement-router` | 0 initially | Conditional edge-to-cell routing; exact TenantPlacement/lifecycle key in DATA-11 and nonce/request-bound IAM/SigV4-authenticated internal invoke only; no Scan/projection write | 512 MB / 10 s |

### 3.2 Worker functions

| ID | Deployable | Initial instances | Trigger | Initial memory / timeout |
| --- | --- | ---: | --- | --- |
| FN-WRK-01 | `pipeline-starter` | 1 | workflow command queue | 256 MB / 30 s |
| FN-WRK-02 | `source-scheduler-<scope>` | One tenant deployment per cell; one platform-authority deployment per environment/context in its bound cell | EventBridge Scheduler; separate roles/index families; only the binding holder enables platform writes | 256 MB / 10 s |
| FN-WRK-03 | `source-fetch-worker-<scope>` | One tenant deployment per cell; one platform-authority deployment per environment/context in its bound cell | Scope-specific source SQS/table/S3 role; non-authority cells consume read-only projections | 512–1,024 MB / 60 s |
| FN-WRK-04 | `content-worker` | 1 | content SQS | 1,024 MB / 120 s |
| FN-WRK-05 | `dedup-worker` | 1 | dedup SQS | 1,024 MB / 120 s |
| FN-WRK-06 | `llm-task-worker` | 1 | model-task SQS | 1,024–1,769 MB / 180 s |
| FN-WRK-07 | `draft-worker` | 1 | editorial SQS | 1,024 MB / 120 s |
| FN-WRK-08 | `newsletter-worker` | 1 | newsletter SQS | 512–1,024 MB / 120 s |
| FN-WRK-09 | `cpo-platform-sync-worker` | 1/environment in the CPO PlatformAuthorityBinding cell | Platform CPO SQS/schedule; DATA-14/platform S3 only; every other cell writer disabled | 512–1,024 MB / 120 s |
| FN-WRK-10 | `catalog-worker` | 1 | catalog SQS | 512–1,024 MB / 120 s |
| FN-WRK-11A | `x-delivery-safety-intent-producer` | 1 | Q-10 Publication FIFO only: condition-creates canonical `safety_receipt_pending` with the next per-connection safety sequence, sends its FIFO Q-30 intent under the unchanged 56-character `pub_...` group and acknowledges without a provider call. Its role cannot consume Q-31, decrypt provider credentials, acquire an effect lease, write `posting`/DATA-19, reconcile, or call the provider. A FIFO batch stops at first failure and returns failed plus unprocessed records | 512 MB / 30 s |
| FN-WRK-11B | `x-delivery-safety-continuation` | One separately deployed function/role for the exact FIFO Q-31 external-effect lane | Queue ARN fixes RES-TEN-002 before parsing; verifies SEC-32/group/sequence and condition-commits the exact next receipt + DATA-04 lease/`posting` + DATA-19 checkpoint before one provider call/reconcile. Its role cannot consume Q-10, create/send Q-30 intent, or accept OAuth/other Q-31 classes. Shared package code with 11A is allowed; function, event-source mapping and execution role are not shared. FIFO stops at first failure | 512 MB / 30 s |
| FN-WRK-12 | `progress-notifier` | 1 | progress SQS | 256 MB / 10 s; conditional |
| FN-WRK-13A | `tenant-lifecycle-safety-intent-producer` | 1/environment control plane | On Q-16 start it verifies full SEC-32 `LIFECYCLE_START_FENCE`, frozen-set membership/epochs and current broker-protected `suspending` state through the admission port before any ORCH write. It drives barriers and creates one lifecycle-fan-out DATA-22 control intent; FN-WRK-30 pages Q-15 leaves carrying that receipt. After complete acks it persists/sends final `SECURITY_NEGATIVE`. Role cannot direct-send Q-15, consume Q-31, invoke broker aliases, enter protected state or forge a receipt | 512 MB / 30 s |
| FN-WRK-13B | `tenant-lifecycle-safety-continuation-<action>` | One separately deployed function/role for each exact lifecycle-start and final-security Q-31 lane | Queue ARN fixes RES-TEN-002/action before parsing. Start role verifies/claims `LIFECYCLE_START_FENCE` and may invoke only FN-WRK-29 lifecycle-start alias; broker enters `suspending`, freezes the set and commits Q-16 outbox. Final role verifies/claims `SECURITY_NEGATIVE` and may invoke only final alias; broker commits suspended AUTH + SECJOURNAL/audit/outbox. B has no raw protected write, Q-30, Q-16/ack or sibling alias. Shared package allowed; role/function/mapping is not | 512 MB / 30 s |
| FN-WRK-14 | `tenant-usage-reconciler` | 1/environment control plane | Exact Q-17/schedule only; expire/settle one idempotent DATA-12 reservation and co-located EVT-TEN-007 outbox atomically. Actual role has no DATA-11/16/18 write, DATA-23/sibling fact route or commercial billing authority | 512 MB / 30 s |
| FN-WRK-15A | `tenant-placement-safety-intent-producer` | 1/environment control plane | Consumes Q-18 control plus per-context/runtime preparation/fence/finalize evidence lanes through distinct ESMs and maps ARN→producer/schema before parsing. Writes only DATA-11 ORCH partitions. After target prepare it persists/sends `PLACEMENT_START_FENCE`; after receipted source/finalize it persists/sends final `SECURITY_NEGATIVE`. Cannot consume Q-31, raw-write protected DATA-11/18, invoke protected broker aliases, issue source-fence commands or activate placement | 512 MB / 60 s |
| FN-WRK-15B | `tenant-placement-safety-continuation-<action>` | One separately deployed function/role for each placement-start and final-security Q-31 lane | Queue ARN fixes one RES-TEN-002/action. Start continuation may invoke only FN-WRK-29 placement-start alias, which verifies/claims receipt and commits producer-bound Q-15 outbox; final continuation may invoke only placement-final alias, which condition-activates protected DATA-11 placement/authority + DATA-18. B has no raw protected write, Q-30 or sibling alias/queue; shared package allowed, function/role is separate | 512 MB / 60 s |
| FN-WRK-16 | `cpo-comparison-worker` | 1/cell | Tenant comparison SQS; local DATA-14 read in authority cell or DATA-17/S3-08 read with freshness policy elsewhere; DATA-06 tenant-overlay write only | 512–1,024 MB / 120 s |
| FN-WRK-17 | `platform-fanout-planner-<context>` | One per platform-to-tenant fan-out context/cell | Local authority or DATA-17/S3-08 reference read, worker-only subscription index, lifecycle/placement/admission lookup and tenant command send; freshness enforced; no business-table write | 512 MB / 30 s |
| FN-WRK-18A | `tenant-offboarding-safety-intent-producer` | 1/environment control plane from M7 | Coordinates non-destructive ORCH evidence/manifests and invokes only named nonterminal-decision broker aliases. Each export or cleanup wave transition commits exactly one frozen-manifest DATA-22 fan-out control; FN-WRK-30 alone pages leaves and the next stage gates full count/hash/high-water coverage. It cannot direct-send Q-22. Persists `ERASURE_START_FENCE` pending and Q-30 before destructive work; after RES-TEN-001 persists terminal intent. No raw protected write, Q-31, start/terminal alias, tombstone/complete or participant mutation | 512 MB / 60 s |
| FN-WRK-18B | `tenant-offboarding-safety-continuation-<action>` | One separately deployed function/role per erasure-start and terminal Q-31 lane | Queue ARN fixes one action. Start continuation may invoke only FN-WRK-29 erasure-start alias, whose protected transaction commits receipt + bounded erasure-command outbox; terminal continuation may invoke only terminal alias for DATA-11/16/18/tombstone/fact. B has no raw protected write, Q-30, general Q-23, sibling alias or participant data. Shared package allowed; function/role is separate | 512 MB / 60 s |
| FN-WRK-19 | `tenant-placement-data-worker-<context>` | 0 initially; one scoped deployment per context/source-target cell pair during an approved move | Exact-tenant prepare/finalize/activate port: source inventory read, pending target write, final delta/hash manifest, active-index materialization and conditional context-local target fence; cannot change central placement/context authority/routing or read another tenant/context | 1,024 MB / 15 min |
| FN-WRK-20 | `object-upload-reconciler-<context>` | One per activated object-owning context/cell | Scheduled bounded expired-reservation, validation-deadline and pending-promotion indexes; aborts multipart/late parts, conditionally emits stable CMD-OBJ-002 for an overdue candidate, then for an exact promoter destination/hash either adopts the version into validated reservation status or deletes only that orphan after current fence/profile checks; never claims a business aggregate reference | 512 MB / 60 s |
| FN-WRK-21 | `object-scan-sandbox-<context>` | One per activated untrusted-upload context/cell | Immutable Lambda `TenancyConfig.TenantIsolationMode=PER_TENANT`; synchronous invocation only by FN-WRK-24 with the authoritative candidate tenant as the Lambda tenant-ID for one nonce-bound candidate. It receives only a very short-lived exact bucket/key/version presigned GET, parses/scans in NET-13/14, and returns an untrusted proposal capped at 4 KiB; the tenant-ID selects an isolated execution environment but grants no domain authority. Runtime role has no application Logs/EC2/S3/queue/table/KMS/model/secret/data or control-plane permissions, while deploy-time VPC permissions are removed before alias activation; no provisioned concurrency, SnapStart or Function URL | 1,024–1,769 MB / 5 min |
| FN-WRK-22 | `object-promoter-<context>` | One per activated untrusted-upload context/cell | Q-28 SEC-29-attested policy result; never reads/parses bytes and conditionally claims only `pending_validation` at exact current candidate/version/hash/profile/attempt/deadline with no terminal result/promotion, then rechecks tenant fence/quota and exact-copies S3-09→S3-01 before version pin; late/old attempt fails closed, no arbitrary source/destination | 512 MB / 60 s |
| FN-WRK-23 | `object-scan-supervisor-<context>` | One per activated untrusted-upload context/cell | Q-26's separate candidate/service-verdict/deadline lanes only; the event-source ARN selects exactly one allowed schema/producer class before body validation. Each mapping has an IaC-pinned AWS-valid `MaximumConcurrency` (2..1000); candidate has a hard cap and service-verdict/deadline each retain at least 2, while function reserved concurrency is at least the sum of all three maxima and the account keeps release headroom. Candidate load cannot borrow verdict/deadline capacity. The non-parsing trusted supervisor durably claims the exact normalized service verdict, invokes FN-WRK-24 only for a current service-clean candidate, and records only the broker-reconstructed fixed-field sanitized DTO or fixed `SANDBOX_UNKNOWN`; timeout/unsupported/failed/unknown is non-clean. It alone signs RES-OBJ-001 and sends Q-28 after policy resolution and cannot consume raw SEC-30/EventBridge or sandbox response input | 512 MB / 8 min |
| FN-WRK-24 | `object-scan-capability-broker-<context>` | One per activated untrusted-upload context/cell | Synchronous IAM-authenticated invoke only from FN-WRK-23; strongly reloads the exact `pending_validation` candidate, mints a very short-lived bucket/key/version presigned GET, and invokes FN-WRK-21 directly with that authoritative tenant ID as Lambda's required tenant-ID. It accepts at most 4 KiB under a closed `additionalProperties=false` schema, exact-matches nonce/candidate hash/profile, permits only fixed enums/booleans/bucketed counters, and constructs a new sanitized DTO from trusted identity plus validated categories—no filename/snippet/error/free string/map/array. Invalid/unknown/oversize output is discarded without logging/persistence and becomes fixed `SANDBOX_UNKNOWN`; URL/raw response never reaches supervisor/log/queue/state. Context quarantine `GetObjectVersion`/KMS-via-S3 plus exact sandbox invoke only; no parsing, Sign, queue, copy, list or arbitrary key input | 256 MB / 6 min |
| FN-WRK-25 | `object-scan-service-normalizer-<context>` | One per activated untrusted-upload context/cell | Q-29 raw native-service default-bus GuardDuty object result from the exact EVT-10 rule; validates exact service source/detail type/schema/account/Region/protection-plan ARN/bucket, computes the candidate-identity digest, queries only the worker GSI, then strong-reloads and exactly matches the tenant-leading candidate's plan/profile, bucket/key/version/eTag/hash/state before emitting canonical tenant-scoped RES-OBJ-002 only to Q-26's service-verdict lane with the canonical 30-character TenantId as `MessageGroupId`. The AWS-reserved `aws.guardduty` source filter establishes native-service origin; the no-cross-account/default-bus workload deny and Q-29 exact rule/source-account policy provide defense in depth and bind the accepted route. An event arriving before the GSI projection retries only to the candidate deadline/queue age, and no key/tag-derived authority, body read, Sign, copy or business write is allowed | 256 MB / 30 s |
| FN-WRK-26 | `safety-evidence-writer-<SafetyLaneId>` | One function/role/ESM per immutable `(intentClass, sourceContext, sourceAction, laneVersion)` lane in ORG-11 recovery Region | Exact Q-30 ARN and deployed ART-19 lane manifest select one producer/action/schema before parsing; the body cannot. Allowed classes are only `TENANT_BOOTSTRAP`, `HOLDING_REGISTRATION`, `LIFECYCLE_START_FENCE`, `SECURITY_NEGATIVE`, `EXTERNAL_EFFECT`, `PLACEMENT_START_FENCE`, `ERASURE_START_FENCE` or `ERASURE_TERMINAL_INTENT`. Bootstrap binds complete bounded initial DATA-11/16/18 plus tenant-control DATA-21 holding IDs/versions/hash. Lifecycle start binds expected version/epochs and frozen required-context-set hash before `suspending`/fencing; final negative is a distinct action/lane/receipt. Publishing X delivery, OAuth exchange and OAuth refresh each have distinct FIFO SafetyLaneIds while preserving the immutable `pub_...` group and monotonic source sequence on matching Q-31. Other lanes remain Standard unless their contract proves ordering. Writer conditionally creates deterministic S3-02 Object-Lock object, advances DATA-20, signs RES-TEN-002 and sends only its matching Q-31. No source/business/provider/delete authority; crash recovery reuses canonical unsigned evidence | 512 MB / 30 s |
| FN-WRK-27 | `tenant-control-safety-continuation-<action>` | One separately deployed source role/event-source mapping per tenant-api-originated provisioning, holding or direct security-negative Q-31 lane | Queue ARN selects one RES-TEN-002 action schema. It verifies the receipt and may invoke only the matching immutable FN-WRK-29 alias. Bootstrap alias alone condition-completes one PlatformScope request while creating the exact same-ID TenantScope account/membership/entitlement/bound holdings, DATA-16 reservation and first DATA-18. A holding-registration continuation invokes only its exact alias; the conditionally last expected registration also activates and writes EVT-TEN-011. Q-31 redelivery closes pre-commit crashes and post-commit duplicates are no-ops. No raw AUTH/ERASURE/SECJOURNAL write, unqualified/version/sibling alias, Q-30/provider/ORG-11 Sign/cross-action authority | 512 MB / 30 s |
| FN-WRK-28 | `publishing-oauth-safety-continuation-<action>` | One separately deployed source role/event-source mapping per OAuth exchange/refresh Q-31 lane from M6 | Queue ARN selects one RES-TEN-002 OAuth schema before parsing. Verifies SEC-32 plus unchanged `pub_...` FIFO group and condition-claims the exact next PublisherConnection safety sequence; atomically appends receipt plus sequence-conditioned DATA-19 checkpoint, then decrypts request-locally and makes one provider call with uncertainty reconciliation. A FIFO batch stops after first failure. No generic receipt route, Q-30 send, ORG-11 write/Sign or X-post authority | 512 MB / 30 s |
| FN-WRK-29 | `tenant-control-mutation-broker` | One Tenant Management function/version with immutable action-specific aliases | Sole raw writer of protected DATA-11 AUTH, DATA-16 ERASURE and DATA-18 SECJOURNAL. Alias selects transition. Strong reload/receipt/monotonic checks precede protected state + ORCH plus **zero or one** alias-defined DATA-23 fact and at most one DATA-22 control/single item. Bootstrap creates only the provisioned-fact holding and frozen required-holding count/hash. Each exact holding-registration alias conditionally advances versioned coverage; the transaction whose post-state is complete also writes `active` + stable EVT-TEN-011. Conditional conflict/Q-31 redelivery retries idempotently; no separate finalizer. FN-WRK-30 pages; FN-EVT-13/14 commands; FN-EVT-15/16 facts. No stream/queue/provider authority | 512 MB / 30 s |
| FN-WRK-30 | `tenant-control-command-fanout-planner-<action>` | One separately deployed function/role per approved multi-target DATA-22 fan-out control lane | Consumes only its metadata-only DATA-22 control stream/reconciler wake, strongly reloads the frozen ORCH manifest and deterministically creates bounded pages of stable per-target DATA-22 leaf intents. Each page condition-advances cursor/high-water/coverage; retries are idempotent and completion requires full count/hash coverage. It cannot read protected tables/streams, invoke FN-WRK-29, send queues/Q-30/Q-31, or write another action's control/leaf table | 512 MB / 60 s |
| FN-WRK-31 | `pipeline-worker` | 1/environment/cell | Drives one tenant's editorial pipeline run from ACQUIRE to the REVIEW rest, where the drive stops for a person, and once that person has approved the article through Content and resumed the run through Workflow Operations, on to a terminal state; it approves nothing itself, and ASSEMBLE drafts an issue that a person approves through Newsletter. It offers each transition to the Workflow Operations process manager and doing the work each stage names. Composition root only: it holds no business rule and imports no context's domain (P-13), reaching Acquisition, Content, Duplicate resolution, Newsletter and Workflow Operations through their application ports and adapters. Every stage acts under an admitted `TenantContext`, and this deployable composes and then refuses to start until ADR-0006's authorizer supplies one, so it drives nothing today. Proposed under ADR-0021, ADR-0022, ADR-0026 and ADR-0027; requirement IDs USR-DDD-001, DDD-001..004, TEN-001..004. The cover-asset allowlist and the seeded source are development-only stand-ins, refused where a Lambda runtime marker is set. Memory and timeout are provisional until WP-0.5 Power Tuning measures them. Execution role `daily-ev-news-pipeline-worker-<env>` | 512 MB / 60 s |

### 3.3 Delivery and projection functions

| ID | Deployable pattern | Quantity rule | Scope |
| --- | --- | ---: | --- |
| FN-EVT-01 | `outbox-dispatcher-<context>` | One per authoritative business-context or safe R1 DATA-12 usage outbox stream; never DATA-11/16/18 | One stream/table and `events:PutEvents` only to exact custom bus with set-safe fixed source/detail-type conditions; default bus denied. Tenant Management protected/control state uses physical DATA-23/FN-EVT-15 instead, so no semantic dispatcher can GetRecords on AUTH/ERASURE/SECJOURNAL images |
| FN-EVT-02 | `outbox-reconciler-<context>` | One per authoritative context table | One table's pending-outbox index only |
| FN-EVT-03 | `projection-worker-<projection>` | One per independently scaled projection consumer | One input queue and one projection table/index family |
| FN-EVT-04 | `replay-controller` | 1 | Audited operator command; no arbitrary payload editing |
| FN-EVT-05 | `tenant-fence-controller-<context>` | One per active mutating context/cell/runtime | Consumes separate physical Q-15 lifecycle/placement lanes through distinct ESMs; immutable ARN selects schema before parsing. Before any fence it independently verifies full SEC-32 start receipt, intended context in frozen-set hash, epochs/current protected phase through admission, and stable wave/command ID; ORCH assertion alone is insufficient. Then closes leases, drains/classifies/reconciles and commits local fence plus ack to producer-bound Q-16/Q-18 lane |
| FN-EVT-06A | `tenant-data-export-worker-<participant>` | One per registered AWS participant/cell from M7 | Exact Q-22 export lane only; read/export one bounded holding and write immutable export evidence. Actual role is denied DeleteItem/DeleteObjectVersion/AbortMultipartUpload/cache/token/connection cleanup, erasure/cleanup queues and receipt aliases |
| FN-EVT-06B | `tenant-data-erasure-worker-<participant>` | One per erasable AWS participant/cell from M7 | Exact Q-22 erasure lane only; before deletion independently verifies full SEC-32 `ERASURE_START_FENCE`, intended participant in frozen manifest, current protected offboarding phase through admission and stable command ID. Then stage-deletes only that participant's business/derived family. Cannot consume export/cleanup, create export, erase retained DATA-16/18 or pending/current DATA-21; ORCH/body assertion alone is insufficient |
| FN-EVT-06C | `tenant-data-cleanup-worker-<participant>` | One per registered AWS participant/cell from M7 | Exact Q-22 cleanup lane only after staged-erasure acknowledgement; deletes only allowlisted residual lifecycle inbox/outbox/marker identities, emits no self-retaining ack, and cannot erase business/object/cache/token/connection data or consume export/erasure |
| FN-EVT-07 | `platform-replica-handoff-dispatcher-<context>` | One per DATA-17 replica before cell 2 | Replica stream to Q-20 only; publishes revision-ready references and conditionally records delivery; no authority write |
| FN-EVT-08 | `platform-replica-handoff-reconciler-<context>` | One per DATA-17 replica before cell 2 | Scheduled bounded query of pending replica-ready handoffs beyond stream retention; same Q-20 destination and conditional delivery record |
| FN-EVT-09 | `tenant-erasure-verifier-<participant>` | One per registered AWS tenant-data participant/cell from M7 | Read-only fixed inventory/prefix/cache/connection and privileged absence verification for one holding; canonical deterministic RES-TEN-001 signed only with that verifier's SEC-27 key and sent to Q-23; no participant mutation |
| FN-EVT-10 | `safety-intent-outbox-dispatcher-<source>-<action>` | One immutable DATA-21 stream mapping and role per approved HTTP-origin Q-30 lane | Reads only the metadata-only source/action safety-outbox table/stream, maps the deployment-fixed source/action to one Q-30 ARN, sends stable CMD-TEN-021 and conditionally records delivery. Publishing OAuth preserves the canonical `pub_...` FIFO group, dedup ID and PublisherConnection safety sequence. It has no DATA-04/11 table/stream, decrypt, EventBridge, alternate-Q-30, transition or effect authority; FN-API-04/09 have no Q-30 permission |
| FN-EVT-11 | `safety-intent-outbox-reconciler-<source>-<action>` | One scheduled deployment per FN-EVT-10 lane | Queries only the same DATA-21 table's bounded overdue GSI, reuses the identical stable intent/message ID, sends only the same Q-30 ARN, and conditionally records delivery. It covers commit-before-stream/send loss beyond stream retention and has the same no-source-table/no-decrypt/no-transition authority as FN-EVT-10 |
| FN-EVT-12 | `publication-command-router` | One Q-32 event-source mapping/function/role for exact EVT-PUB-001 | EventBridge targets durable Standard Q-32, never Lambda directly. The router maps the immutable Q-32 ARN to EVT-PUB-001 before parsing, validates owner/schema containing TenantId, channel, publisherConnectionId, publication/approval IDs/version, contentHash and stable event ID; recomputes the canonical 56-character `pub_...` group, materializes the stable CMD-PUB-003 ID and calls `SendMessage` only on Q-10 with that group plus explicit command-ID `MessageDeduplicationId`. It acknowledges Q-32 only after Q-10 accepts; runtime failure remains queued/redrives. Q-10 consumer reloads DATA-04 and condition-matches the tuple/approval/hash. No table, credential/decrypt, provider, Q-30/31 or alternate-queue permission |
| FN-EVT-13 | `tenant-control-command-outbox-dispatcher-<action>-<target>` | One immutable DATA-22 table/stream mapping/function/role per Tenant Management command target | Reads only its metadata-only physical DATA-22 lane, strongly reloads exact ORCH/frozen-manifest metadata, reconstructs a new closed command, maps deployment-fixed origin action/target to one fixed queue, sends stable ID and condition-marks DATA-22. It never reads current protected state/DATA-11 stream or forwards raw bytes; effect-side worker independently verifies current protected phase. No broker/result/Q-30/Q-31/data-selected destination authority |
| FN-EVT-14 | `tenant-control-command-outbox-reconciler-<action>-<target>` | One scheduled deployment per FN-EVT-13 lane | Queries only that physical DATA-22 overdue GSI, strongly reloads the same ORCH/frozen metadata, reconstructs the same command, sends only its fixed queue and condition-marks delivery. It closes lost stream/send gaps and has the same no-protected/broker/Q-30/Q-31/alternate-lane boundary |
| FN-EVT-15 | `tenant-semantic-outbox-dispatcher-<fact>` | One immutable DATA-23 table/stream/function/role per approved Tenant Management fact family | Reads only one metadata-only physical fact lane and publishes its stable closed DTO/reference to the exact custom bus/source/detail-type; condition-marks DATA-23. It never receives/reads DATA-11/16/18 streams or protected images, invokes broker, sends queues, or publishes a sibling fact/default bus |
| FN-EVT-16 | `tenant-semantic-outbox-reconciler-<fact>` | One scheduled deployment per FN-EVT-15 lane | Queries only that DATA-23 lane's bounded fixed-shard pending GSI, republishes same stable event ID/closed fields and condition-marks delivery. No protected stream/table, broker, queue, sibling fact or default-bus authority; recovers beyond stream retention without Scan |
| FN-OPS-01 | canary/pre-traffic hook | One implementation, instantiated by release unit | Read-only release verification |
| FN-OPS-02 | post-traffic hook | One implementation, instantiated by release unit | Contract/synthetic verification |
| FN-OPS-03A | `restore-safety-intent-producer` | One ephemeral disabled-by-default deployment per approved recovery run/data class | Q-27 CMD-TEN-019 only: read-only ORG-11 audit verifies safety/checkpoints, writes only recovery ORCH pending, sends exact Q-30 and acknowledges. Role cannot consume Q-31, invoke FN-WRK-29, raw-write protected state, enable traffic, write/Sign ORG-11 or perform unscoped writes |
| FN-OPS-03B | `restore-safety-continuation` | One separately deployed ephemeral function/role for the exact recovery-epoch Q-31 lane | Queue ARN fixes RES-TEN-002; verifies/claims its receipt then may invoke only the FN-WRK-29 recovery-epoch alias. It cannot raw-write protected state, invoke unqualified/version/sibling aliases, consume Q-27, read ORG-11 audit, create/send Q-30, enable traffic or write/Sign ORG-11. Shared package allowed; function/role is separate |

Memory values are hypotheses. Lambda Power Tuning and cost-per-success tests set
final values. Concurrency is reserved for user-facing APIs only when required for
their SLO; expensive/provider-facing workers always have maximum concurrency.
Lambda `PER_TENANT` execution-environment isolation is mandatory for FN-WRK-21
whenever an untrusted-object context is activated, and otherwise Conditional for
a selected high-risk function reached through a supported trusted REST/direct invocation
path after its immutable configuration, shared-role limitation, cold-start,
tenant-environment cardinality/churn ratio, throttling/backoff alarms,
invocation-source/Region compatibility and price trade-offs pass G0/G5. The
capacity check includes the documented 2,500 active-or-idle tenant environments
per 1,000 configured concurrent executions and the function URL, provisioned
concurrency and SnapStart exclusions. Outside FN-WRK-21 it is not the default pool, an SQS worker
assumption, or a substitute for data isolation.

### 3.4 Current-platform compatibility dependencies

These are required strangler-period changes in the authoritative Node platform,
not Go Lambda BOM quantities. They remain separately reviewed and deployed in
the current repository.

| ID | Component | Quantity | Required boundary |
| --- | --- | ---: | --- |
| LEG-01 | Legacy tenant lifecycle/data adapter | One separately deployed producer/continuation identity pair per immutable Node source action/SafetyLaneId; a family pair is allowed only when that family has exactly one action | Producer writes only a dedicated pending-intent/outbox MongoDB collection, consumes original work and sends its one Q-30; its actual credential cannot update protected aggregate/effect-checkpoint collections or decrypt/call provider. Continuation consumes one Q-31, verifies the lane/receipt and transactionally writes the protected aggregate or DATA-19-compatible checkpoint plus pending completion/outbox before any effect; its credential cannot consume original/sibling lanes or send Q-30. X delivery, OAuth exchange and refresh are distinct pairs. Package may be shared; process/workload identity/credential may not. Actual-credential negative updates and sibling/provider denial are release fixtures |
| LEG-02 | Legacy tenant absence verifier | One per registered Node/Mongo/object/cache holding family | Independently credentialed read-only inventory/version/prefix verification; canonical deterministic RES-TEN-001 signed with its approved SEC-27 key and sent to Q-23; no delete or business mutation |
| LEG-03 | Legacy tenant participant lifecycle adapters | Three separately deployed workload identities and dedicated inbox collection credentials per registered Node participant: export, erasure and cleanup | Export consumes only its producer-bound CMD-TEN-011 route and is explicitly denied Mongo/object/cache/token/connection delete, multipart abort and cleanup. Erasure consumes only the receipt-gated CMD-TEN-012 route and may stage-delete its allowlist but not export/cleanup or retained safety/control evidence. Cleanup consumes only CMD-TEN-015 after central staged-ack claim and deletes only enumerated residual inbox/outbox/marker identities. Body fields cannot select an identity; actual credentials prove cross-route/update/delete denial |

## 4. Authoritative data BOM

### 4.1 DynamoDB tables

| ID | Table | Authority | Required indexes/access paths | Protection |
| --- | --- | --- | --- | --- |
| DATA-01 | `acquisition` | Tenant/private source subscription/policy, run, receipt/overlay, inbox/outbox | tenant source ID; tenant inventory; cell due/outbox and fixed-shard platform-reference subscription ops; raw-by-source/time | PITR, KMS, stream |
| DATA-02 | `content` | Article, variant, editorial state, inbox/outbox | article ID; status/time buckets; source/hash lookup; pending outbox | PITR, KMS, stream |
| DATA-03 | `dedup` | Cluster, membership, run, inbox/outbox | cluster ID; article membership; run status/time; pending outbox | PITR, KMS, stream |
| DATA-04 | `publishing` | Daily publication, approval, delivery attempt, OAuth envelope and semantic outbox | publication date/locale; delivery identity; approval expiry; pending/uncertain; pending semantic outbox | OAuth pending state atomically commits with its stable metadata-only DATA-21 item; PITR, KMS, stream |
| DATA-05 | `newsletter` | Document, immutable version, item approval, inbox/outbox | document/version; publication state/time; pending outbox | PITR, KMS, stream |
| DATA-06 | `cpo-overlay` | Tenant CPO filters, watchlists, comparisons, review/alerts, inbox/outbox | tenant operator/station reference; tenant inventory; price/change review; cell outbox and fixed-shard platform-reference subscription ops | PITR, KMS, stream |
| DATA-07 | `catalog` | Product/import/migration state, inbox/outbox | product/vendor; import status/time; pending outbox | PITR, KMS, stream |
| DATA-08 | `workflow` | Pipeline run/process state, command audit, inbox/outbox | run ID; status/time buckets; idempotency; pending outbox | PITR, KMS, stream |
| DATA-09 | `read-model` | Rebuildable dashboard/search/detail projections | projection type/date/status/geobucket; source revision | PITR optional by rebuild RTO; KMS |
| DATA-10 | `connections` | WebSocket connection/subject/expiry | subject and expiry | Conditional; TTL; no business authority |
| DATA-11 | `tenant-control` | One environment/Region Tenant Management table with physically distinct ORCH and protected PK namespaces | API/A: `PLATFORM#ORCH#...` or `TENANT#<id>#ORCH#...` via `dynamodb:LeadingKeys`; protected: `TENANT#<id>#AUTH#...` | API/A persist ORCH plus DATA-21/22/23 as applicable; API/A/B have no raw protected write. FN-WRK-29 alone writes AUTH and completes ORCH with zero/one alias-defined DATA-22/23 items. Bootstrap alias performs closed DATA-16/18 and holding-only mix. No DATA-11 stream dispatcher/GetRecords authority |
| DATA-12 | `tenant-usage` | Separately justified R1 Tenant Management aggregate family for idempotent reservation/settlement, inbox/outbox and append-only scoped operational usage evidence; contains no AUTH/ERASURE/SECJOURNAL image | tenant/capability/window; reservation status; usage event ID; pending EVT-TEN-007 outbox; expiry/reconcile | Reservation transition + safe local outbox commit atomically. Its dedicated FN-EVT-01/02 roles read only DATA-12 and publish one fixed fact/bus; no DATA-11/16/18 access. PITR, KMS, stream, policy retention; not commercial billing authority |
| DATA-13 | `acquisition-reference` | One environment/context authority in its `PlatformAuthorityBinding` cell: approved source definitions and shared immutable receipt/provenance facts, inbox/outbox | platform source ID; due-source/time; pending outbox | Separately permissioned `PLATFORM` keys; PITR, KMS, stream; one writer across cells |
| DATA-14 | `cpo-reference` | One environment/context authority in its `PlatformAuthorityBinding` cell: operator/station/tariff snapshot and provenance facts, inbox/outbox | operator/time; station/geobucket; tariff/source revision; pending outbox | Separately permissioned `PLATFORM` keys; PITR, KMS, stream; one writer across cells |
| DATA-15 | `membership-access` | Rebuildable exact-subject bootstrap projection; no business authority | `SUBJECT#<ActorSubjectId>` active membership IDs/versions plus worker-only `TENANT#<TenantId>#MEMBERSHIP#<fixedBucket>` reverse inventory transactionally paired with each subject item | One environment/Region; bootstrap can read exact subject only; projection/offboarding/verifier roles separately scoped; KMS; rebuildable and registered as a tenant-data participant |
| DATA-16 | `tenant-erasure-ledger` | Immutable ID reservation plus append-only decisions/tombstone and exact safety references | Protected `TENANT#<id>#ERASURE#...` partition namespace; reservation/sequence, legal-hold/deletion manifest and exact receipts | FN-WRK-29 is sole raw writer. API/18A/18B write ORCH or invoke only allowed action alias; broker bootstrap/nonterminal/start/terminal aliases enforce the closed transition and receipts. Real credentials cannot put/update/delete ledger items. Independent PITR/KMS/stream/Object-Lock evidence |
| DATA-17 | `platform-reference-replica-<context>` | Rebuildable read-only projection in each non-authority cell; no business authority | platform ID/query keys plus source authority epoch, source revision, freshness watermark and pending replica-ready handoff index | Conditional before cell 2; KMS, projection role only, stale/unavailable behavior explicit; replica revision/object verification and pending handoff commit atomically |
| DATA-18 | `tenant-security-recovery-journal` | Independently retained append-only Tenant Management recovery authority for security-negative and holding-registry deltas; no business payload | Protected `TENANT#<id>#SECJOURNAL#...` partition namespace plus monotonic sequence; lifecycle, membership/grant, entitlement, placement/authority, recovery epoch and holding facts | FN-WRK-29 alone appends atomically with protected DATA-11/16 transition and ORCH completion; all API/A/B raw writes denied. No stream/outbox route; separate recovery point, deletion protection, PITR/KMS, cross-account backup/export evidence |
| DATA-19 | `external-effect-recovery-<context>` | Independently retained append-only recovery checkpoint family, one separately permissioned table per context that owns non-idempotent provider/OAuth effects; Publishing first | tenant/connection/intent/content-hash-or-safe-request-hash/state/time + monotonic sequence; no token, credential or content body | Attempt/token transition writes its context's checkpoint atomically; separate recovery point/PITR/KMS/immutable export; restore reconciler read-only, registered retention/erasure policy explicit |
| DATA-20 | `tenant-safety-recovery-index` | Independently administered deny/reconcile/receipt index rebuilt from S3-02; never business authority | SafetyLaneId plus source account/Region/context/action/lane version and discriminated source cell+authority or source control-plane+authority; expected tenant placement separate; authoritative tenant/epochs or PlatformScope prospective ID/request + sourceControlPlaneAuthorityEpoch + complete initial holdings; closed intent/DATA/S3/signing state | Exact `safety-evidence-writer-<SafetyLaneId>` roles only. Q-30 ARN/manifest pins one recovery target/action. Receipts gate bootstrap, later holdings, lifecycle start before `suspending`/fences, final lifecycle negative, placement/erasure fence, security/effect/terminal intent. Recovery cross-checks S3-02; pseudo-cell, lane mismatch, gap or replay fails closed |
| DATA-21 | `safety-intent-outbox-<source>-<action>` table family | One separately permissioned table/stream/overdue GSI per approved HTTP-origin Q-30 lane and one registered tenant-data participant/holding class when tenant-scoped | Canonical CMD-TEN-021 fields and hashes, stable message/intent ID, prospective or tenant identity, source/action/queue-binding version, state/attempt/time; never token, code, content body or business payload | Bootstrap manifest/receipt includes every initial tenant-control lane and completion creates those holdings. Any later context/action lane requires `HOLDING_REGISTRATION` through an already registered tenant-control lane before activation/write. API may transactionally create only its bound item with DATA-04/11 pending; FN-EVT-10/11 alone read/update/send its Q-30 and cannot access source tables/streams/decrypt. Pending/terminal/retained inventories and offboarding disposition are explicit; PITR/KMS/stream, deletion only after receipt/source terminal plus policy retention |
| DATA-22 | `tenant-command-outbox-<origin-action>-<target>` table family | One metadata-only physical control/leaf table and stream per approved lane, always in the DATA-11/16/18 source account/Region | Leaf `PK=TENANT#<tenantId>#COMMAND#<stableCommandId>`; control `...#FANOUT#...`. Tenant-leading reverse inventory supports offboarding. Separate worker-only `GSI_PENDING_PK=LANE#<action>#<target>#PENDING#<timeBucket>#<fixedShard>`, SK=`<nextAttempt>#<TenantId>#<stableId>` supports bounded no-Scan recovery; exact lane IAM, fair lease and strong tenant/ORCH reload. `<target>` is logical, never table placement. No protected image/payload/grants/free destination | Named API/A or FN-WRK-29 atomically creates one control/single intent with local transition. FN-WRK-30 pages stable leaves/cursor/coverage. FN-EVT-13/14 alone read/update one lane, reconstruct from trusted state and send one fixed queue. No raw stream forwarding/DATA-11 stream/protected read. Every lane is a holding with PITR/KMS/retention/offboarding; lost-wake beyond 24 h and real cross-tenant/stream/delivery proofs |
| DATA-23 | `tenant-semantic-outbox-<fact>` table family | One metadata-only physical table/stream per approved Tenant Management control fact sourced from DATA-11/16/18 in that account/Region; R1 DATA-12 usage facts remain in their safe local outbox | `PK=TENANT#<tenantId>#EVENT#<stableEventId>` plus tenant-leading reverse inventory; worker-only `FACT#<fact>#PENDING#<timeBucket>#<fixedShard>` index with nextAttempt/TenantId/eventId SK. Closed safe fact DTO/reference, aggregate version/hash, epochs and state/time only; no AUTH/ERASURE/SECJOURNAL image, grant set, credential or business payload | Bootstrap registers the minimal provisioned-fact lane holding but creates no event item; the conditionally last initial holding-registration transaction writes stable EVT-TEN-011 with protected `active`. FN-WRK-29 or a named DATA-11 ORCH/control transition writes every later exact item atomically with source state only after its lane holding exists. FN-EVT-15/16 alone read/update one table and publish one fixed source/detail-type/bus; no DATA-11 stream mapping. Every lane has PITR/KMS/retention/offboarding and R0 bidirectional transition↔event reconciliation; real protected/sibling stream sentinel and publish-exfil denial |

Outbox and consumer inbox items are co-located with the owning context when this
is required for one `TransactWriteItems`. Inbox TTL exceeds the maximum replay and
DLQ retention window. A consumer offset alone is not an inbox.
All tenant-owned PKs and every tenant-facing GSI partition start with
`TENANT#<tenantId>`; idempotency/inbox/outbox/uniqueness and connection identities
do too. Every tenant-owned item projects to fixed-count tenant-inventory buckets.
Worker-only `CELL#cellId#work#timeBucket#fixedShard` indexes provide bounded,
fair due/outbox discovery and must project/revalidate tenant scope; they are not
`PlatformScope`. DATA-15 is the separately permissioned exact-subject bootstrap
exception. Platform reference authority is separately permissioned and uses
explicit `PLATFORM` keys. Tenant adapters cannot `Scan` or submit one domain/
repository batch that mixes scopes. The only transaction-builder exception is
the closed DATA-11 `TENANT_BOOTSTRAP_TRANSITION` shape described above; it is
unavailable to business repositories or generic batch APIs. An SQS delivery may contain independent
tenant-group records, but adapters isolate per-record state/transactions and
return partial-batch failed IDs. Each mutating context table also holds its local scope/tenant/placement
fence projection so the business transaction can condition-check epochs/cell
without a cross-context transaction.

An activated quarantine context's tenant-leading candidate base item
transactionally maintains one short-lived sparse worker-only GSI projection
with `GSI...PK=CELL#<cellId>#OBJECTCANDIDATE#<sha256(bucket\0key\0version)>`.
The projection is removed on terminal state and also has bounded TTL cleanup.
Only FN-WRK-25 can query it; the projection returns tenant/candidate identity,
after which a strong tenant-leading base-record reload must match the expected
protection plan/profile, bucket/key/version/eTag/hash and `pending_validation`
state before scope becomes trusted. Raw service input never supplies or selects
a tenant key; only the authoritative GSI mapping drives the exact base reload,
and no scan or object key/tag can establish authority. An object-result that
beats projection visibility retries with bounded backoff only until the
candidate deadline/Q-29 maximum age, then fails non-serving.

DATA-16 and DATA-18 use separately permissioned recovery inventory and retention
paths and never project into an erasable participant inventory. DATA-19 is
registered with its owning context's explicit retention/erasure disposition;
offboarding cannot silently delete or retain it.

### 4.2 S3 buckets

| ID | Bucket purpose | Quantity | Data class and lifecycle |
| --- | --- | ---: | --- |
| S3-01 | Pooled tenant domain-object authority | 1/environment/cell or approved data class | Private, versioned, KMS; generated `tenant/<tenantId>/<context>/...` for Acquisition/Content/Newsletter/CPO/Catalog/model evidence and other approved tenant families; lifecycle compatible with all placed tenants |
| S3-02 | Domain audit/evidence export | 1/environment or central destination | Private/versioned/Object Lock at creation; safety WORM in ORG-11. Deterministic key binds SafetyLaneId, source account/Region/context/action/lane version and discriminated cell or control-plane provenance/authority, expected tenant placement separately, authoritative tenant/epochs or PlatformScope prospective ID/request/source-control epoch/initial holdings, expected DATA/hash/policy. Exact `safety-evidence-writer-<SafetyLaneId>` create/HEAD only; no cross-lane create, delete or retention reduction |
| S3-03 | Static dashboard assets | 1/environment | Private origin, immutable hashes; old releases expired by policy |
| S3-04 | Access/security log destination | 1/account or central | Log-archive controls and restricted writers |
| S3-05 | Release artifact/SBOM/provenance store | 1 tooling or workload account | Content-addressed, versioned, KMS, signature policy |
| S3-06 | Restore/export staging | 1/environment or prefix in evidence bucket | Short retention; access limited to restore role |
| S3-07 | Platform reference object authority | 1/environment/context or approved data class in the binding-holding cell | Separately permissioned `platform/<context>/...`; public classification alone does not authorize sharing; one writer across cells |
| S3-08 | Platform reference read replica | One per non-authority cell/data class when cell 2 activates | Conditional read-only replicated/version-pinned objects with source authority/revision/freshness; projection role cannot write authority |
| S3-09 | Tenant upload quarantine | One per activated untrusted-upload context/cell | Private, versioned, KMS, short bounded retention; one context owns the bucket and keys remain tenant-first (`tenant/<tenantId>/<context>/...`), so each GuardDuty rule has one non-overlapping bucket/plan→Q-29 target without wildcard tenant parsing. Only the upload broker, GuardDuty service role, FN-WRK-24 capability-broker role for exact-version `GetObjectVersion`/KMS-via-S3 and request-scoped sandbox capability minting, exact-copy promoter and lifecycle roles; never a business parser/model/read role. Deliberate hostile-path telemetry exception: no S3 server-access logging and no CloudTrail data-event selector for this bucket; management events, application fixed-field audit, GuardDuty events and coarse S3 request/error metrics remain |

Each bucket has Block Public Access, ownership enforcement, explicit lifecycle,
TLS-only policy, KMS policy, access logging where useful, deletion protection, and
environment/data-class tags. S3-09 is the explicit exception: server-access
logging and CloudTrail data events are disabled for that bucket so a compromised
sandbox cannot persist capability/body fragments in URI, referrer, user-agent or
failed-request metadata; CloudTrail management events and coarse S3 metrics
remain. Tenant erasure roles receive exact generated-prefix
`ListBucketVersions`/`DeleteObjectVersion` and multipart-abort permissions only
after legal-hold/export gates; read-only verifiers prove all versions and delete
markers absent. SEC-26 fences transfer adapters and waits/aborts outstanding
short-lived part capabilities without runtime bucket-policy mutation.

### 4.3 Backup BOM

| ID | Resource | Quantity | Configuration |
| --- | --- | ---: | --- |
| BAK-01 | DynamoDB PITR | Every authoritative table | Enabled before writes |
| BAK-02 | AWS Backup vault | 1/environment | KMS and access policy; production R0B destination requires approved Vault Lock mode/retention and an independently administered account, while non-production/other tiers retain an explicit lock decision |
| BAK-03 | Backup plan | At least one per data tier | Schedule, retention, copy, restore-test selection |
| BAK-04 | Cross-account/cross-Region backup copy | Production DATA-04/11/16/18/19 and every activated DATA-21/22/23 lane plus selected tiers | Hourly snapshots/immutable exports to ORG-11 with advanced DynamoDB/trust/CMK/vault preflight and completed restore. Before planners/dispatchers enable, reconcile source↔DATA-21, transition↔DATA-22 and transition↔DATA-23 both ways. Receipt lanes reconstruct from receipt+protected/ORCH; API/A lanes from immutable ORCH request-hash/manifest; facts from exact transition/event identity. Orphan/mismatch quarantines. Explicit fallback cannot claim snapshot RPO |
| BAK-05 | Cross-Region copy/replication | Selected artifacts/audit/backups | Mandatory production R0B DATA-04/11/16/18/19 and every activated DATA-21/22/23 recovery point plus S3-02/DATA-20 in selected recovery Region; Conditional otherwise. Never active/active authority |
| BAK-06 | Restore-test plan and evidence | At least quarterly production-shaped drill | Isolated restore, duration, hashes/counts/references, sign-off |
| BAK-07 | Tenant-selective restore/offboarding-erasure evidence | Every persistence release; production-shaped drill | Quarantine restore with TTL/FN-WRK-30/FN-EVT-10/11/13..16 disabled; load DATA-20/S3-02/SEC-32, exact tenant, DATA-16/18/19 and DATA-21/22/23 inventories. Bidirectionally reconcile each origin class; deterministic reconstruction only from its authoritative receipt or immutable ORCH/transition, otherwise quarantine. Prove both skew directions, stale-token/foreign-scope exclusion and no repeated effect before dispatch |

## 5. Eventing and workflow BOM

### 5.1 Core resources

| ID | Resource | Quantity | Required configuration |
| --- | --- | ---: | --- |
| EVT-01 | Custom EventBridge bus | 1/environment/cell | Cell-local resource policy permits only named producer roles/routes; producer identity is bound by exact bus ARN plus set-safe `ForAllValues:StringEquals` on `events:source`/`events:detail-type` for the entire PutEvents batch, with archive decision, schema ownership and alarms. Control-plane/cross-account facts enter only through named scoped custom-bus routes; the default bus is never a fallback |
| EVT-02 | EventBridge rules | One per fact-to-consumer route | Exact source/detail type/schema version and named SQS target; publication approval targets Q-32, never Lambda/Q-10. Every SQS target uses SEC-34 customer-managed KMS plus exact-rule/source-account queue policy. Matching a rule is routing, not authorization, and consumers still validate canonical producer/context binding |
| EVT-03 | EventBridge target DLQ | One per critical target/rule group | SQS encrypted only with SEC-34 customer-managed KMS; AWS-owned/default key is forbidden. Exact source rule/account policy, alarm and restricted stable-ID replay |
| EVT-04 | EventBridge Scheduler group | 1/environment/cell plus one control-plane group where needed | Named schedules, fixed cell target, flexible window decision, DLQ |
| EVT-05 | Pipeline Step Functions Standard state machine | 1 versioned definition | Coarse stages, explicit timeout/retry/catch, execution logging |
| EVT-06 | Approval Step Functions Standard state machine | 1 or integrated pipeline state machine | Conditional callback/wait pattern; expiry and cancellation |
| EVT-07 | Step Functions log group | One per state machine | Redacted execution data and retention |
| EVT-08 | Platform-reference replication route | One per authority context → non-authority cell before cell 2 | One-way source bus/rule to target replica queue; source context/authority epoch/revision allowlist, target policy, DLQ, lag alarm and rebuild watermark |
| EVT-09 | Platform-replica-ready handoff | One per DATA-17 replica before cell 2 | DATA-17 stream plus scheduled reconciliation dispatches only after replica revision and referenced S3-08 object/hash are durable; stable handoff ID to Q-20, conditional delivery record, DLQ/age alarm |
| EVT-10 | GuardDuty S3 scan-result routes | One exact object-result rule/target plus one operational-status rule per context-owned S3-09 bucket/protection plan on the account/Region default bus | The default bus is reserved for native AWS service delivery: every customer/workload role is denied `PutEvents` to its ARN (including omission of `EventBusName`), and it has no cross-account `PutEvents` resource-policy grant. Exact `source=aws.guardduty`/object-result detail type, account/Region and allowlisted context-owned protection-plan/bucket route once to that context's Q-29, whose resource/KMS policies permit only this rule ARN and source account. Rules are application-profile independent and no object-key wildcard or all-context fan-out selects authority. FN-WRK-25 verifies plan/eTag and selects the strong candidate's profile before Q-26. Protection-plan/tag-failure status is PlatformScope operational input to OBS-08/security circuit only, never a tenant queue/result |

### 5.2 Queue catalogue

Every standard queue has a redrive DLQ. Every Lambda event source uses bounded
batch size/window, visibility timeout greater than the function's total attempt
budget, maximum concurrency, and partial batch responses.
No consumer authenticates a producer from a self-asserted body field. Different
direct producer/message classes use separate physical queues, resource policies,
DLQs and event-source mappings whose queue ARN selects one closed schema before
deserialization. A deliberately shared result queue is allowed only when every
message carries a release-pinned cryptographic attestation verified before the
inbox claim.
Tenant-scoped standard messages carry the canonical 30-character TenantId as
`MessageGroupId` for SQS fair-queue behavior, within EventBridge's 100-character
target limit and SQS's 128-character direct limit. Fair queues reduce quiet-tenant dwell time but do not
replace hard admission or usage reservations. Critical/interactive, bulk,
replay and deletion work are split when starvation objectives differ.

| ID | Queue | Type | Consumer |
| --- | --- | --- | --- |
| Q-01 | `pipeline-start` | Standard | `pipeline-starter` |
| Q-02 | `source-fetch-<scope>` | Two Standard queues when tenant and platform source flows are active | matching `source-fetch-worker-<scope>` with separate role |
| Q-03 | `content-process` | Standard | `content-worker` |
| Q-04 | `dedup-run` | Standard or FIFO only if measured ordering needs it | `dedup-worker` |
| Q-05 | `model-task` | Standard | `llm-task-worker` |
| Q-06 | `editorial-draft` | Standard | `draft-worker` |
| Q-07 | `newsletter-build` | Standard | `newsletter-worker` |
| Q-08 | `cpo-platform-sync` | Standard | `cpo-platform-sync-worker` |
| Q-09 | `catalog-import` | Standard | `catalog-worker` |
| Q-10 | `publication-delivery.fifo` | FIFO; direct sender supplies explicit dedup ID | Only FN-EVT-12 may send; EventBridge never targets Q-10 directly. The router supplies deterministic CMD-PUB-003 `MessageDeduplicationId` and bounded group `pub_` plus uppercase Base32 SHA-256 of the canonical length-prefixed `(TenantId, channel, publisherConnectionId)` tuple (56 characters), never raw concatenation. Consumer recomputes/matches group and command identity; duplicate deliveries remain protected by the scoped inbox after SQS's deduplication interval |
| Q-11 | `projection-<name>` | Standard, one per consumer | `projection-worker-<name>` |
| Q-12 | `progress` | Standard | `progress-notifier`; conditional |
| Q-13 | `replay-command` | Standard | `replay-controller` |
| Q-14 | event-source failure destinations | One per critical stream mapping | Operator recovery path |
| Q-15 | `tenant-fence-<context-runtime>-<lifecycle\|placement>` lane family | Separate Standard queue per context/runtime and fence action/producer | Same context's FN-EVT-05 consumes each through a distinct ESM and maps immutable ARN to CMD-TEN-007/013 before parsing. Each lane admits only its exact FN-EVT-13/14 leaf dispatcher; lifecycle/placement fan-out controls originate in a receipt-bound FN-WRK-13A or broker transition and FN-WRK-30 alone pages leaves. Every command carries full SEC-32 receipt/frozen-set/context/epoch/wave evidence, independently verified with current protected phase before fencing. A/B/broker/planner cannot SendMessage; separate policy/KMS/DLQ prevents cross-action bodies |
| Q-16 | `tenant-lifecycle-<start\|ack-context-runtime>` lane family | Separate Standard queue per producer/message class in the environment control plane | FN-WRK-13A maps immutable ARN to one schema/producer. Start admits only FN-EVT-13/14 for broker-committed DATA-22 CMD-TEN-022, never EVT-TEN-002; carries full SEC-32/frozen set/epochs independently verified before ORCH. A/B/broker cannot send. Each ack admits only exact fence controller. Separate policy/KMS/DLQ; none is Q-31/protected authority |
| Q-17 | `tenant-usage` | Standard, environment control plane | `tenant-usage-reconciler`; expired/unsettled reservation reconciliation |
| Q-18 | `tenant-placement-<control\|target-prepared\|source-fenced\|target-ready\|target-activated>-<context>-<runtime>` lane family | One Standard control queue plus one physical evidence queue per approved context/runtime/message class | Control admits only its FN-EVT-13/14 dispatcher for tenant-api's committed CMD-TEN-003 ORCH outbox; API cannot send directly. Each evidence queue admits only its exact FN-WRK-19 or context fence/outbox producer and one closed schema. FN-WRK-15A maps immutable queue ARN→producer/schema/context/runtime before parsing. Separate policies/KMS/DLQs deny cross-lane send/consume; body fields cannot select evidence authority. Q-18 never grants Q-31, raw protected write, source-fence or final-activation authority |
| Q-19 | `cpo-compare` | Standard, tenant fair queue | `cpo-comparison-worker`; platform fact reference plus tenant target command |
| Q-20 | `platform-fanout-<context>` | Standard per fan-out planner/cell | `platform-fanout-planner-<context>`; PlatformScope fact input, bounded fair tenant command output |
| Q-21 | `platform-reference-replica-<context>-<cell>` | Standard per non-authority cell/context | `projection-worker-<context>-replica`; source epoch/revision checks, DLQ and rebuild path |
| Q-22 | `tenant-data-<participant>-<export\|erasure\|cleanup>` lane family | Three separate Standard queues per applicable registered AWS participant/cell | Every command lane admits only its exact FN-EVT-13/14 leaf dispatcher. Export/cleanup fan-out controls originate in FN-WRK-18A ORCH transitions; erasure control originates in FN-WRK-29's receipted transition; FN-WRK-30 alone pages stable leaves and next stage requires full count/hash/high-water coverage. Erasure leaf carries full SEC-32/frozen-participant/current-phase evidence independently verified before delete. API/A/B/broker/planner cannot SendMessage. Queue policy/KMS/DLQ/ESM and ARN→schema prevent lane crossing |
| Q-23 | `tenant-offboarding-<export-start\|decision\|participant-export-ack\|participant-erasure-ack\|absence>-<producer>` queue family | Separate Standard queue per message/producer class from M7 | Export-start and decision admit only their exact FN-EVT-13/14 dispatcher for tenant-api committed CMD-TEN-008 or CMD-TEN-020 ORCH outbox; API cannot send directly. Export-start creates only `TenantExportRun`; decision cannot masquerade as export/receipt. Export/erasure acknowledgement lanes are per participant/runtime; absence accepts only that participant's SEC-27 RES-TEN-001. FN-WRK-18A maps immutable ARN→schema/producer/participant before parsing. Separate policy/KMS/DLQ; FN-WRK-18B arrives only through Q-31 |
| Q-24 | `tenant-placement-data-<context>` | 0 initially; one per approved context/source-target cell pair | `tenant-placement-data-worker-<context>`; exact tenant/expected epochs, bounded prepare/finalize/activate commands and manifests, DLQ/age alarm |
| Q-25 | `tenant-erasure-verify-<participant>` | Standard, one per registered AWS participant/cell from M7 | `tenant-erasure-verifier-<participant>`; read-only deterministic verification after residual cleanup, result only to Q-23 |
| Q-26 | `object-validation-<context>-<candidate\|deadline\|service-verdict>` queue family | Three standard queues per activated untrusted-upload context/cell | `object-scan-supervisor-<context>` consumes all three through separate event-source mappings. Candidate accepts canonical tenant-scoped CMD-OBJ-001 only from the context outbox route; deadline accepts FN-WRK-20 CMD-OBJ-002 only; service-verdict accepts FN-WRK-25 RES-OBJ-002 only. Each mapping has a separate AWS-valid `MaximumConcurrency` of 2..1000; candidate is capped, deadline/verdict each retain at least 2, capacity cannot be borrowed, and FN-WRK-23 reserved concurrency is ≥ their sum with account headroom. Each queue/KMS policy names one producer class, has its own bounded retry/DLQ and required tenant fair group. The consumer maps the AWS event-source ARN to the one allowed schema before deserializing; no permitted producer can impersonate another lane, and no lane carries a raw body/service event |
| Q-27 | `tenant-recovery` | 0 normally; provisioned/activated only for an approved recovery run | FN-OPS-03A restore safety-intent producer only; CMD-TEN-019 with exact affected scope, read-only ORG-11 DATA-20/S3-02/SEC-32 plus source DATA-04/11 pending↔DATA-21 parity and DATA-16/18/19 checkpoints, recovery-run idempotency, DLQ/age alarm; route disabled outside fenced recovery and role cannot apply epoch/DATA-18 |
| Q-28 | `object-promotion-<context>` | One per activated untrusted-upload context/cell | `object-promoter-<context>`; SEC-29-attested candidate/hash/profile/outcome only from FN-WRK-23, exact producer policy, bounded retry/DLQ and tenant fair group |
| Q-29 | `object-scan-service-ingress-<context>` | One per activated S3-09 context/cell | Non-tenant raw AWS-service ingress consumed only by FN-WRK-25; queue and KMS policies require the exact default-bus EVT-10 rule ARN plus `aws:SourceAccount`, with no direct producer or broad EventBridge grant. Short retention and bounded retry/DLQ/age align to the candidate deadline including early-event-before-GSI retry. Raw event/DLQ access is limited to the normalizer and approved security response; it is never logged, exposed to a business consumer or redriven directly into Q-26, and has no tenant fair key |
| Q-30 | `tenant-safety-intent-<SafetyLaneId>[.fifo]` queue family | One physical Standard queue per approved source action by default; each Publishing X-delivery/OAuth-exchange/OAuth-refresh lane is a distinct FIFO queue | `SafetyLaneId` deterministically binds `(intentClass, sourceContext, sourceAction, laneVersion)`. Exact queue/KMS policy admits one producer role: HTTP-origin lanes only their exact FN-EVT-10/11 and deny FN-API-04/09; SQS-origin lanes only their retrying controller. FN-WRK-26 maps immutable queue ARN through the deployed ART-19 lane manifest to one class/action/schema before parsing; body fields must match but cannot grant authority. Publishing lanes require the same 56-character `pub_...` MessageGroupId as Q-10 plus source safety sequence and intent-ID deduplication. Separate retry/DLQ/age; no mixed action/class or DATA-20/S3-02/SEC-32 source access |
| Q-31 | `tenant-safety-receipt-<SafetyLaneId>[.fifo]` queue family | One physical source-account continuation queue per Q-30 SafetyLaneId, matching Standard/FIFO type | Exact corresponding `safety-evidence-writer-<SafetyLaneId>` role and SEC-32 RES-TEN-002 only. Publishing FIFO receipts preserve identical `pub_...` group/source sequence and the action-specific continuation condition-claims the next sequence before a provider call. The single named continuation role maps immutable queue ARN through the same lane manifest to one source action/schema before parsing and condition-checks locally. Separate queue/KMS/ESM/DLQ; FIFO consumers stop after first failure and return failed plus unprocessed records; no generic receipt router, context-only name or mixed producer |
| Q-32 | `publication-command-router-input` | Standard durable router input; one redrive DLQ | Exact EVT-PUB-001 EventBridge rule is the sole sender under SEC-34; FN-EVT-12 is the sole consumer through a bounded ESM with partial batch response. It acknowledges only after Q-10 accepts the deterministic CMD-PUB-003. Stable event/command IDs survive retry/redrive; replay never edits payload or IDs |

## 6. AI/model BOM

| ID | Item | Status | Boundary |
| --- | --- | --- | --- |
| AI-01 | Application `TaskGateway` port | Required | Provider-neutral, named tasks only |
| AI-02 | Amazon Bedrock Runtime adapter | Preferred AWS production adapter | Exact allowed model/inference profile and Region |
| AI-03 | Bedrock Guardrail | Required when Bedrock handles untrusted text | Prompt attack, content, sensitive information; version pinned |
| AI-04 | External hosted-model adapter | Conditional | Dedicated secret, egress allowlist, DPA/data classification approval |
| AI-05 | Local model adapters: LM Studio/OpenAI-compatible text adapter; the loopback speech-synthesis adapter of ADR-0034 | Development only | Loopback/LAN only; absent from deployed configuration |
| AI-06 | Exact-hash result cache items | Conditional by task | DynamoDB TTL; key includes tenant/platform scope, tenant epoch, source revision, policy, glossary, provider/model |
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
| SEC-07 | Replay/repair operator role | One/environment; short-lived session per approved run | CMD-TEN-019 and named domain repair commands only; exact recovery run/scope/checkpoints, MFA/change/reason, writers fenced, session expiry and immutable audit; no arbitrary table/S3 mutation |
| SEC-08 | Break-glass role | One/production | MFA, short session, alert, post-use review |
| SEC-09 | KMS application-data key | One/environment or approved data class | DynamoDB/S3/SQS/EventBridge evidence encryption |
| SEC-10 | KMS secret-envelope key | One/environment | Dynamic OAuth/token envelope only |
| SEC-11 | KMS audit/log key | One/account/central archive | Security/audit destinations |
| SEC-12 | KMS release-artifact key | One release account | Artifact/SBOM/provenance store and signer policy |
| SEC-13 | Secrets Manager secrets | One per static provider/client credential | Rotation owner, resource policy, access alarm |
| SEC-14 | SSM Parameter Store hierarchy | One hierarchy/environment | Non-secret dynamic configuration and ARNs |
| SEC-15 | CloudTrail organization/account trails | Organization baseline plus selected data events | KMS log archive, integrity validation and alarms. Advanced selectors explicitly exclude all S3-09 object data events while retaining management events; this hostile-parser no-content-log exception is tested for drift |
| SEC-16 | AWS Config recorder/aggregator | One/account plus central aggregator | Required rules and drift evidence |
| SEC-17 | GuardDuty/Security Hub/Access Analyzer | Organization/account baseline | Findings routing and owner |
| SEC-18 | Amazon Inspector Lambda scanning | Production and staging | Dependency/package findings policy |
| SEC-19 | AWS Signer profile and Lambda code-signing config | One release profile plus protected functions | Production ZIP signature enforcement |
| SEC-20 | WAF logging destination | One per EDGE-05/05A web ACL | Redacted, retained, identity/API policy-specific and alertable |
| SEC-21 | Tenant-context/policy enforcement adapter | One shared implementation and tests | Token/membership/lifecycle/placement/grant validation before scope-first ports |
| SEC-22 | Tenant-scoped credential/IAM session adapter | 0 initially | Conditional defense in depth after STS/`LeadingKeys` latency, quota, batch and cache ADR |
| SEC-23 | Additional pooled cell or Silo stack profile | 0 live instances initially | Live provisioning Conditional on measured skew/impact, residency/key/recovery trigger; a synthetic/tabletop two-cell contract/fence/rollback profile is mandatory before G9 |
| SEC-24 | Platform-reference replication role/policy | 0 initially; one scoped pair per authority context/target cell | Conditional before cell 2; one-way event/object replication only, source-version conditions, no target authority write |
| SEC-25 | Tenant placement data-move role/policy | 0 initially; one short-lived scoped role per approved tenant/context/source-target move | Exact source inventory/object read and quarantined target write; session-bound tenant/context/epochs, no route/authority mutation, expires after signed reconciliation |
| SEC-26 | Tenant object transfer-fence workflow | One controlled workflow implementation per cell/context, tenant-qualified state | Close read/upload-issuance/completion gates, wait maximum `UploadPart` signature age/in-flight window, reconcile and repeatedly abort live multipart work through absence proof; static S3 policy caps signature age and roles, and no runtime role has `s3:PutBucketPolicy` |
| SEC-27 | Erasure-result attestation key/policy | One asymmetric KMS signing key per independently trusted verifier participant/runtime and environment; public verification metadata centrally allowlisted | `SIGN_VERIFY`, ECDSA P-256/SHA-256; only exact verifier may Sign and controller only verifies. Signature covers canonical unsigned payload plus fixed algorithm/key/policy metadata; post-verification claim digest excludes nondeterministic ECDSA signature bytes. Issued time is persisted and stable across retry; rotation/revocation fail closed |
| SEC-28 | Untrusted-object validation profiles/roles | One policy/profile per accepted data class; separate service-normalizer, sandbox, supervisor, capability-broker and promoter role per deployment | Normalizer alone receives Q-29 and may exact-query the candidate join GSI/strong base record then send RES-OBJ-002 to Q-26; no raw event enters tenant grouping. Sandbox has immutable Lambda `PER_TENANT` isolation, no runtime application/EC2/log/data permission, and no provisioned concurrency/SnapStart/Function URL. Broker alone derives the required Lambda tenant-ID from the strong candidate, mints the exact query-signed URL and invokes sandbox directly; URL never returns/logs/persists. Supervisor has Q-26/status-join, exact broker invoke, SEC-29 Sign/Q-28 send but no URL/body. Promoter alone has exact source/destination copy; timeout/unknown rejects |
| SEC-29 | Object-scan result attestation key/policy | One asymmetric KMS signing key per scan trust profile/environment | ECDSA P-256/SHA-256; non-parsing supervisor alone may Sign, promoter only verifies. Canonical unsigned payload plus fixed algorithm/key/policy metadata binds tenant/context/candidate/version/hash/profile/engine/service-verdict/attempt/deadline/outcome/persisted time; evidence digest excludes signature bytes after verification, so valid re-sign retry is idempotent; rotation/revocation fail closed |
| SEC-30 | GuardDuty Malware Protection for S3 plan/service role | One protection plan per context-owned S3-09 bucket and Region | Exact context bucket, tenant-first quarantine prefix, KMS/object permissions and EventBridge routes; raw candidate object results feed only that context's Q-29 for FN-WRK-25 normalization before canonical RES-OBJ-002 enters Q-26, while plan/tag-failure status feeds only PlatformScope OBS-08/security circuit alarms. Each context activation proves protected-bucket/prefix headroom, scan latency and the stricter accepted profile (initially ≤256 MiB, expanded ≤1 GiB, ≤10,000 files/depth 20) fits sandbox/single-copy/deadline budgets. `NO_THREATS_FOUND` is required but not sufficient; over-limit and every other/missing/late result remains non-serving |
| SEC-31 | Event producer and bus boundary | One enforced policy set per environment/cell plus one mapping per producer role | Customer/workload principals may publish only to the exact custom-bus ARN and must supply explicit `EventBusName`; each producer role uses `ForAllValues:StringEquals` for its fixed `events:source` and `events:detail-type` sets so every entry in a multi-entry request is allowed. A permissions boundary plus organization/account guardrail explicitly denies workload `events:PutEvents` on the default-bus ARN, including the omitted-name fallback; the default bus has no cross-account PutEvents grant and is reserved for native AWS service delivery. Detail fields are not authenticated by EventBridge conditions, so schema/context/authority validation and, where required, signed/attested envelopes remain mandatory |
| SEC-32 | Safety-recovery receipt attestation key/policy | One asymmetric KMS signing key per approved recovery writer class/environment/Region with exact SafetyLaneId role allowlist | Exact `safety-evidence-writer-<SafetyLaneId>` signs only after S3-02/DATA-20; source verifies. Unsigned receipt binds canonical SafetyLaneId and full `(intentClass, sourceContext, sourceAction, laneVersion)`, environment/source account/Region, discriminated cell or control-plane provenance/authority, expected placement separately, authoritative tenant/epochs or prospective ID/request/source-control epoch, sequence/effect, DATA/S3/DATA-20/stable time. Post-verify digest excludes ECDSA bytes; cross-action/lane-version/route/epoch/replay fails closed |
| SEC-33 | Identity disaster-recovery profile/subject-link authority | One G0 ADR and tested profile per production environment | R0B serving RTO is unset until selected. Same-account Region loss may use eligible Cognito multi-Region replication only with approved plan/MRK/issuer/routing and secondary limits. Because Lambda triggers, WAF ACLs, email/SMS, log export and tags are Region-specific, IaC pins the secondary pre-token trigger ARN/version/alias/IAM and recreates/compares each control before routing. Tenant-bound human/M2M business tokens must carry current tenant/membership/grant plus logical `RecoveryAuthEpoch` in exact JWT claim `recovery_auth_epoch`. Bootstrap tokens instead carry ActorContext, exact bootstrap client/class and retained environment/issuer logical `IdentityRecoveryGeneration` in exact claim `identity_recovery_generation`, incremented before recovery routing, never tenant claims. Alias/casing variants fail. Account loss requires approved external IdP or deny-by-default re-enrollment with independently retained human/audit-verified old-subject→new-subject evidence. Until class-specific parity, passkey/MFA/M2M and stale-token/generation tests pass, APIs stay disabled |
| SEC-34 | EventBridge-to-SQS target encryption and policy set | One customer-managed symmetric KMS key per approved environment/data class plus exact policies per target/DLQ | Every EventBridge SQS target and target DLQ names this customer-managed key; IaC rejects AWS-owned keys, SQS defaults and omitted key IDs. Key policy grants `events.amazonaws.com` only `kms:Decrypt`/`kms:GenerateDataKey` for the allowlisted source account/rule family; each queue policy grants `sqs:SendMessage` only for its exact rule ARN plus `aws:SourceAccount`. Rotation/deletion is gated, Config/drift alarms fail the route closed, and a real encrypted target plus forced target-DLQ delivery test is mandatory |

Service Control Policies and permissions boundaries deny unmanaged Regions,
public S3, disabling audit controls, long-lived CI users, broad model/admin roles,
workload `PutEvents` to the default bus, and production deployment outside the
approved promotion role. Native AWS service delivery stays on the default bus;
customer-produced and approved cross-account events use only named custom buses.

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
| NET-11 | Tenant admission and upstream fairness policy | Required | Per-tenant plus global host/provider limits; one tenant cannot override upstream policy |
| NET-12 | Dedicated tenant egress | 0 initially | Conditional silo/cell profile for contractual fixed egress; no bypass of TLS/host/path controls |
| NET-13 | Hostile-object scanner VPC | Required with FN-WRK-21; one small multi-AZ VPC/subnet profile per environment/cell security boundary | No NAT/IGW route; one least-privilege S3 gateway endpoint only for the presigned exact-version GET; no Logs/KMS/SQS/table/secret endpoint authority. Route/endpoint policy and SG/NACL tests deny non-DNS internet/private-network egress; AmazonProvidedDNS is explicitly handled by mandatory NET-14. Raw VPC flow logs for sandbox ENIs/subnets are disabled to avoid a request-size/timing metadata channel; only coarse endpoint/service counters and fixed supervisor telemetry remain |
| NET-14 | Hostile scanner Resolver DNS Firewall walled garden | Required with NET-13; one rule group/association per hostile scanner VPC | Broker pins the no-dot bucket's exact regional virtual-hosted S3 name and refuses HTTP redirect/accelerate/dualstack variants. The exact hostname ALLOW rule alone uses the AWS API/CloudFormation enum `TRUST_REDIRECTION_DOMAIN` so its in-transaction AWS CNAME chain resolves; a direct query to any CNAME target has no trust context and hits the following block-`*` rule. VPC DNS Firewall failure mode is fail closed. Association/rule drift and bounded aggregate allow/block volume alarm; no Resolver/DNS Firewall query-name logging for this VPC because a compromised parser could encode bytes in blocked QNAMEs |

No client certificate is copied from an APK. Any future mutual TLS credential
must be formally issued to this service and stored through a reviewed secret/key
policy.

## 9. Observability BOM

| ID | Resource/evidence | Quantity | Minimum configuration |
| --- | --- | ---: | --- |
| OBS-01 | CloudWatch log groups | One/function plus API/state machines, except FN-WRK-21 | JSON, KMS decision, explicit retention, data-protection policy. FN-WRK-21 deliberately has no application log group/permission; Lambda service metrics and bounded supervisor telemetry are its only observability path |
| OBS-02 | API Gateway access logs | One/stage | Request/correlation/status/latency; no tokens/body |
| OBS-03 | Embedded/custom metrics | Bounded set per service/context/cell/tier | `TenantId`, IDs, URLs and users are not unbounded metric dimensions |
| OBS-04 | OpenTelemetry/ADOT traces | Per function/stage as activated | Sampled; errors retained; tenant/cell/correlation attributes; legacy X-Ray SDK not added |
| OBS-05 | CloudWatch dashboards | At least platform, tenant isolation/fairness, recovery safety, pipeline, publication, AI/cost | Owner and environment links |
| OBS-06 | CloudWatch alarms | One per named SLO/failure signal | Owner, severity, action, runbook URL |
| OBS-07 | CloudWatch Synthetics canaries | Public health/query and auth-critical paths | No production mutation |
| OBS-08 | SNS/EventBridge incident topics | At least warning and critical | Chat/pager integration and delivery alarm |
| OBS-09 | Domain audit records | Per sensitive command | DynamoDB/S3 authority, not CloudWatch logs |
| OBS-10 | Reconciliation reports | Per scheduled/incident run | Counts, hashes, missing/duplicate/stale evidence |
| OBS-11 | Cost and Usage Report/tag reports | One payer setup | Context/environment/cost-per-outcome analysis |
| OBS-12 | Tenant usage/skew reports | Per cell/context/capability | Scoped usage ledger, top-N contributors, quiet-group SQS dwell and tenant-impact evidence; no metric explosion |

Required alarms cover API 5xx/latency/auth, Lambda error/throttle/duration/memory
and concurrency, SQS age/depth/DLQ, DynamoDB throttling/system/transaction
cancellation, stream iterator age, EventBridge failures, Step Functions failure,
outbox pending age, projection lag, model latency/schema/token/spend/circuit,
publication `uncertain`, tenant fence/epoch mismatch, cross-tenant canary,
quiet-group dwell/noisy groups, reservation drift/top-tenant share,
Cognito category `CallCount`/`ThrottleCount` and deletion/WAF drift, GuardDuty
plan/scan age, validation deadline/copy-pin backlog, backup/restore, canary, and
budget anomalies.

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
| ART-01 | HTTP contract | OpenAPI 3.x | API adapters and clients; canonical server-generated TenantId is `^tnt_[0-7][0-9A-HJKMNP-TV-Z]{25}$` (30 ASCII characters), parses exactly 128 bits and must re-encode identically; never client-selectable |
| ART-02 | Command schemas | JSON Schema plus Go types; workload-cell, Tenant Management control-plane, participant-runtime and recovery-safety control-plane routing are closed discriminated variants; pseudo-cell `control-plane` forbidden | Named queue producer/consumer |
| ART-03 | Integration event schemas | JSON Schema plus examples; workload facts use producer cell while Tenant Management facts use `producerControlPlaneId` | Context owner, EventBridge/SQS consumers |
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
| ART-15 | Tenant isolation/fairness fixture corpus | Tenant A, Tenant B, Platform, malicious single-envelope mixed-scope, mixed-tenant transport-batch and skew datasets; one positive closed `TENANT_BOOTSTRAP_TRANSITION` vector and near-miss negatives adding a second request/tenant/business item/fan-out; canonical TenantId parse/re-encode, 8/Z-leading overflow, invalid Unicode/whitespace/lowercase/client-ID vectors across token/event/key/group paths; EventBridge group ≤100 and publication FIFO hash-group ≤128 fixtures | Architecture/contract/IAM/load/recovery gates |
| ART-16 | Tenant lifecycle/placement/deletion manifest | Versioned schema and signed evidence | Provisioning, suspension, offboarding, pool-to-cell/silo and restore tools |
| ART-17 | Legacy tenant lifecycle/data compatibility contract/fixtures | Fence, export, staged-erasure, residual-cleanup and independent absence-result schemas; Q-30 CMD-TEN-021/Q-31 RES-TEN-002 plus ART-19 receipt vectors for each Node security-negative/external-effect source; DATA-19-compatible pre-provider checkpoint and Node durable-inbox/outbox crash fixtures. Actual credentials prove producer versus continuation collection/update/provider denials and LEG-03 export versus erasure versus cleanup route/inbox/delete denials; a body action cannot select another deployable | LEG-01/02/03, every still-authoritative Node context and AWS lifecycle/offboarding controllers; package sharing cannot merge process identities/credentials, transport cannot fabricate an ack, receipt or absence result, and a context without passing receipt-before-effect evidence remains disabled/non-serving |
| ART-18 | Operational sensor/result schemas | JSON Schema with workload-cell versus Tenant Management control-plane result routes; pseudo-cell `control-plane` rejected; canonical unsigned bytes, SEC-27/29/32 policy, signature-excluded digest, stable times/IDs and ECDSA re-sign vectors; closed sandbox DTO | RES-TEN-001/002, RES-OBJ-001/002 claims; same unsigned evidence is idempotent, changed evidence conflicts |
| ART-19 | Safety-recovery intent/receipt fixtures | Canonical closed-class vectors including lifecycle start/final and golden SafetyLaneId derivation from the length-prefixed intent-class/source-context/source-action/lane-version tuple; exact Q-30/Q-31 ARN-manifest and signed SEC-32 bytes bind that tuple, while collision/cross-action/lane-version substitution fails. Cell vs `sourceControlPlaneId`/authority and target-control-plane vs target-cell routing reject pseudo-cell `control-plane`; scope-discriminated SafetyRecoveryIntent, bootstrap initial holdings, later DATA-21/22/23 registration/inventory/retention, exact FN-EVT-10/11 source/action lane and source-table/decrypt denial are covered; every source+outbox→Q30→S3→index→sign→Q31→source crash is injected. Concurrent/out-of-order/duplicate initial holding receipts conditionally advance one checklist version; only the last expected count/hash can write `active` + EVT-TEN-011, with crash before/after commit and no separate finalizer. Lifecycle vectors prove no `suspending`, Q-16 or fence before `LIFECYCLE_START_FENCE`, and no suspended/epoch commit before the distinct final negative. Real temporary credentials for tenant-api and every A/B role attempt UpdateItem and TransactWrite against AUTH/ERASURE/SECJOURNAL partition keys and must receive AccessDenied; callers can invoke only their exact FN-WRK-29 alias, never unqualified/version/sibling aliases. DATA-12 vectors prove reservation + local EVT-TEN-007 outbox atomicity and that its FN-EVT-01/02 roles cannot access protected tables/streams. DATA-22/23 vectors prove one fixed command queue or control-fact source/detail-type/bus, protected/sibling stream denial, publish/log exfiltration denial, lost-wake recovery and bidirectional reconstruction-or-quarantine. Publication vectors drive EVT-PUB-001 through durable Q-32, crash before/after Q-10, reuse dedup/group, preserve group/source sequence across distinct X/exchange/refresh SafetyLaneIds, reject delayed/reordered/cross-lane claims and stop FIFO remainder; re-sign keeps identical unsigned digest | CMD-TEN-021/022, EVT-TEN-007/011, DATA-11/12/16/18/21/22/23, FN-EVT-01/02/10..16, Q-10/Q-16/Q-30/Q-31/Q-32, FN-WRK-13A/B/15A/B/18A/B/26/27/29/30, RES-TEN-002 continuations/restore; SEC-34 encrypted EventBridge target/DLQ policy vectors |
| ART-20 | Identity DR and subject-link fixtures | Versioned issuer/client/token-class/subject-link/re-enrollment evidence schema, M2M/passkey/MFA disposition and negative vectors; secondary Region trigger ARN/version/alias/IAM, user-pool WAF, log export, email/SMS and tag configuration manifest/parity evidence. Separate vectors require tenant-bound human/M2M logical RecoveryAuthEpoch only as exact `recovery_auth_epoch` and forbid it on bootstrap, which instead requires exact client/class plus current logical environment/issuer IdentityRecoveryGeneration only as `identity_recovery_generation`; casing/alias variants fail | SEC-33 identity recovery workflow, admission/session adapters and restore gate; no credential/private key/authenticator secret |
| ART-21 | Pool use-case diagram proposal set | DIA-011..038: one source-only sequence plus one domain/state UML `.puml` for each of 14 catalogued Pool use cases; no SVG/external include/URI, unique named block, pinned-JAR `SANDBOX` syntax gate | Architecture review aid only. It maps operations/CMD/EVT/RES/TEN evidence but is non-evidentiary until WP-0.4 resolves the holding-change fact-lane bootstrap blocker and WP-0.7 renderer-container review promotes an approved source/render revision |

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
| RB-09 | Cognito/passkey/token/capacity incident | Revoke/session response, access audit, user-pool WAF/deletion drift and account/Region category-quota throttle/headroom response |
| RB-10 | Secret/KMS failure or rotation | Fail closed for sensitive operation and recover |
| RB-11 | Bad release/canary rollback | Alias rollback and schema compatibility |
| RB-12 | Regional impairment | Restore/redeploy decision, DNS change, authority declaration |
| RB-13 | Cost anomaly/runaway fan-out | Concurrency/circuit controls and owner decision |
| RB-14 | Break-glass access | Approval, MFA, alert, command log, post-use review |
| RB-15 | Cross-tenant access or credential/cache/model bleed | Contain cell/tenant, preserve evidence, revoke, assess affected scopes and notify per policy |
| RB-16 | Tenant suspension/offboarding/export/deletion | Context fences, drain/cancel, legal hold, exact inventory, erasure manifest and verification |
| RB-17 | Single-tenant restore from pooled backup | Quarantine restore, erasure-ledger replay, foreign-scope exclusion and fenced idempotent import |
| RB-18 | Noisy tenant and pool-to-cell/silo promotion | Admission/circuit response, impact evidence, snapshot/delta/fence/reconcile/rollback |
| RB-19 | Platform-reference replica lag/rebuild | Stop stale dependent work, replay/rebuild from authority export/events, verify epoch/revision/freshness, never promote replica to writer implicitly |
| RB-20 | Quarantine scan/promotion incident | Fence claimability, resolve GuardDuty plan/result failure, expire exact capabilities, reject unknown/malicious objects, rotate SEC-29 and reconcile copy-before-pin without exposing bytes |
| RB-21 | Safety-recovery receipt/index failure | Keep source transition/effect/erasure pending and tenant non-serving; reconcile source/action DATA-21 via exact FN-EVT-10/11, Q-30, deterministic S3-02 Object-Lock object, DATA-20 and SEC-32 receipt without bypassing retention or repeating a provider call; account/Region-loss recovery consumes off-account intents before source snapshots |
| RB-22 | Identity account/Region recovery | Keep APIs disabled; execute the SEC-33 selected Cognito multi-Region or external IdP/re-enrollment path, verify issuer/subject/M2M/passkey/MFA linkage and RecoveryAuthEpoch, then canary admission. Never infer old-to-new subject equality from mutable claims |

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
| Route 53 Resolver DNS Firewall | rule-group associations and inspected DNS queries | mandatory NET-14 regional rates × hostile-scanner VPC/query volume; query-name logs disabled |
| Bedrock/external AI | input/output tokens, guardrails, retries | task route usage × provider rates |
| GuardDuty Malware Protection for S3 | quarantine objects and GB scanned, optional tags/EventBridge | Region/date object + GB scan rates × low/base/peak upload mix |
| Backup/transfer/support | protected GB, copies, restores, egress, support plan | usage × rates |
| Pooled tenant attribution | requests, duration, queue work, tokens, stored/egress bytes, provider calls plus shared-base policy | scoped usage weights reconciled to CUR 2.0; estimate, not billing authority |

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
Pooled resources do not receive per-tenant physical tags; scoped usage evidence
allocates variable and approved shared-base cost. Per-tenant budgets/circuits are
operational controls until a separate billing domain is approved.

### Required environment scenario worksheet

Gate G0 fills every `{input}` from workload evidence for the selected Region and
pricing date. Blank cells block approval; invented request volumes are not an
architecture estimate.

| Environment/scenario | API requests | Pipelines/articles | Async events/messages | DynamoDB R/W + GB | S3/log GB | Quarantine objects/GB scanned | Model tokens/tasks | Fixed WAF/NAT/security | Monthly total/ceiling |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Development low/base/peak | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{calculated}` |
| Staging low/base/peak | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{calculated}` |
| Production low | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{calculated}` |
| Production expected | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{calculated}` |
| Production peak/replay | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{input}` | `{calculated}` |

Each calculation records service, Region, pricing date/source, free-tier
treatment, discounts, low/expected/peak quantity, unit, unit price, estimate,
budget/anomaly alarm, service quota/headroom, and owner. NAT, WAF, security,
backup, support, and CI fixed costs remain visible even at zero application load.

## 15. Explicitly excluded initial BOM

The first implementation contains no default per-tenant stack/table/bucket/key/
queue/function, EKS, MSK/Kafka, OpenSearch, ElastiCache,
DAX, Aurora, DocumentDB, AppSync, Neptune, Redshift, SageMaker endpoint, permanent
GPU instance, Lambda container image, VPC on every function, or multi-Region
active/active write path. Adding one requires a measured bottleneck, ownership,
failure/cost analysis, migration and rollback plan, ADR, and updated BOM.

## 16. BOM acceptance checklist

- Every provisioned row has an IaC logical ID, owner, environment, data class,
  deletion policy, recovery tier, cost tag, and least-privilege role.
- Every software/tool row has an exact version/digest, license, vulnerability
  result, update owner, and checksum in the release manifest.
- Every function has a timeout, memory, concurrency, queue/API budget, alarms,
  runbook, alias, and code-signing policy. Every function except the hostile
  parser sandbox has an application log group; FN-WRK-21 must instead prove Logs
  denial and supervisor/service-metric observability.
- Every table/index maps to a documented command/query and tested key
  distribution.
- Every tenant-owned table/index/object/cache/event/model path starts with trusted
  scope; Tenant A/Tenant B/Platform fixtures prove no cross-scope read/write,
  and tenant-facing code has no scan or client-selected key path.
- Every queue has producer, consumer, schema, retention, visibility, retry, DLQ,
  replay, and idempotency policy.
- Every secret/key has rotation, recovery, deletion, and denied-access tests.
- Every cost-bearing conditional resource has an explicit activation decision.
- The pool has tenant lifecycle/fence, hard admission, fair-queue, usage,
  noisy-neighbor, offboarding, one-tenant restore and measured Silo-promotion
  evidence; a shared Lambda role is not described as row-level isolation.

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
- [`PutEventsRequestEntry` default-bus behavior](https://docs.aws.amazon.com/eventbridge/latest/APIReference/API_PutEventsRequestEntry.html)
- [EventBridge IAM condition keys for producers](https://docs.aws.amazon.com/eventbridge/latest/userguide/eb-use-conditions.html)
- [Set-safe EventBridge custom-bus producer policy example](https://docs.aws.amazon.com/eventbridge/latest/userguide/eb-event-bus-example-policy-cross-account-custom-bus-source.html)
- [EventBridge event structure and reserved `aws.*` source namespace](https://docs.aws.amazon.com/eventbridge/latest/ref/events-structure.html)
- [`NotAuthorizedForSourceException` result behavior](https://docs.aws.amazon.com/eventbridge/latest/APIReference/API_PutEventsResultEntry.html)
- [EventBridge target retry policy](https://docs.aws.amazon.com/eventbridge/latest/userguide/eb-rule-retry-policy.html)
- [EventBridge SQS target permissions and KMS restriction](https://docs.aws.amazon.com/eventbridge/latest/userguide/eb-targets.html#eb-targets-permissions)
- [EventBridge pricing](https://aws.amazon.com/eventbridge/pricing/)
- [Step Functions workflow types](https://docs.aws.amazon.com/step-functions/latest/dg/choosing-workflow-type.html)
- [Step Functions quotas](https://docs.aws.amazon.com/general/latest/gr/step-functions.html)
- [Cognito passkey authentication](https://docs.aws.amazon.com/cognito/latest/developerguide/amazon-cognito-user-pools-authentication-flow-methods.html)
- [Cognito user-pool feature plans](https://docs.aws.amazon.com/cognito/latest/developerguide/cognito-sign-in-feature-plans.html)
- [Cognito user-pool AWS WAF association](https://docs.aws.amazon.com/cognito/latest/developerguide/user-pool-waf.html)
- [Cognito deletion protection and CloudFormation property](https://docs.aws.amazon.com/AWSCloudFormation/latest/TemplateReference/aws-resource-cognito-userpool.html)
- [Cognito quotas and account-level category metrics](https://docs.aws.amazon.com/cognito/latest/developerguide/quotas.html)
- [Lambda code signing](https://docs.aws.amazon.com/lambda/latest/dg/configuration-codesigning.html)
- [KMS pricing](https://aws.amazon.com/kms/pricing/)
- [Secrets Manager pricing](https://aws.amazon.com/secrets-manager/pricing/)
- [VPC pricing](https://aws.amazon.com/vpc/pricing/)
- [Lambda VPC execution-role permission removal](https://docs.aws.amazon.com/lambda/latest/dg/configuration-vpc.html)
- [AmazonProvidedDNS filtering limitations](https://docs.aws.amazon.com/vpc/latest/userguide/AmazonDNS-concepts.html)
- [Route 53 Resolver DNS Firewall](https://docs.aws.amazon.com/Route53/latest/DeveloperGuide/resolver-dns-firewall.html)
- [AWS Backup pricing](https://aws.amazon.com/backup/pricing/)
- [GuardDuty Malware Protection for S3 processing](https://docs.aws.amazon.com/guardduty/latest/ug/how-malware-protection-for-s3-gdu-works.html)
- [GuardDuty Malware Protection for S3 quotas](https://docs.aws.amazon.com/guardduty/latest/ug/malware-protection-s3-quotas-guardduty.html)
- [S3 `CopyObject` limits](https://docs.aws.amazon.com/AmazonS3/latest/API/API_CopyObject.html)
- [S3 server-access log fields](https://docs.aws.amazon.com/AmazonS3/latest/userguide/LogFormat.html)
- [CloudTrail advanced data-event selectors](https://docs.aws.amazon.com/awscloudtrail/latest/userguide/filtering-data-events.html)
- [Bedrock pricing](https://aws.amazon.com/bedrock/pricing/)
- [AWS SaaS Pool/Silo/Bridge models](https://docs.aws.amazon.com/wellarchitected/latest/saas-lens/silo-pool-and-bridge-models.html)
- [Cognito access-token customization](https://docs.aws.amazon.com/cognito/latest/developerguide/user-pool-lambda-pre-token-generation.html)
- [Lambda tenant isolation](https://docs.aws.amazon.com/lambda/latest/dg/tenant-isolation.html)
- [CloudFormation Lambda `TenancyConfig`](https://docs.aws.amazon.com/AWSCloudFormation/latest/TemplateReference/aws-properties-lambda-function-tenancyconfig.html)
- [SQS fair queues](https://docs.aws.amazon.com/AWSSimpleQueueService/latest/SQSDeveloperGuide/sqs-fair-queues.html)
- [DynamoDB fine-grained conditions](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/specifying-conditions.html)
- [DynamoDB PITR restore behavior](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/pointintimerecovery_restores.html)
- [AWS CUR 2.0 processing](https://docs.aws.amazon.com/cur/latest/userguide/dataexports-processing.html)
