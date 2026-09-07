# Media and Document Storage Architecture

Status: Proposed extension to the pre-G0 package, revision 2, aligned to the
merged Pool multi-tenant baseline; requires ADR-16 and ADR-17 acceptance and
Gate G0 before any implementation; enters the repository through WP-0.0

Last reviewed: 2026-09-07

Revision 2 replaces the 2026-09-06 draft, which was written against the
pre-Pool package. It keeps the same section numbering so that references from
the [Implementation roadmap](IMPLEMENTATION_ROADMAP.md),
[Non-functional requirements](NON_FUNCTIONAL_REQUIREMENTS.md) and the
Media storage package deltas (revision 2, held in the project workspace
until its BOM and traceability rows are applied) stay valid. The former
Tenancy foundation document is superseded and deliberately not added to this
repository (roadmap section 9, step 2); every tenancy rule used here comes
from the [Pool multi-tenant architecture](POOL_MULTI_TENANT_ARCHITECTURE.md).
The decisions this document requires are drafted as
[ADR-0016](../adr/ADR-0016-tenant-storage-credential-policy.md),
[ADR-0017](../adr/ADR-0017-tenant-owned-storage-validation-and-read-path.md),
[ADR-0018](../adr/ADR-0018-s3-compatible-provider-allowlist.md) and
[ADR-0019](../adr/ADR-0019-public-media-delivery.md).

This document adds a tenant-scoped **Media and Documents** bounded context to
the proposed Go/AWS serverless target: object-storage adapters for
news-related documents, images and media held in tenant-owned or
platform-managed storage; a Document Viewer that correlates stored assets with
articles, newsletters and CPO evidence; and a Document Manager that registers,
validates, rotates and reconciles many tenant storage connections from one
control plane. Nothing here is provisioned and no tenant storage is connected.

## 1. Decision summary

1. **Upload bytes never transit platform compute; reads are mediated.**
   Browsers upload directly to storage through exact-part, checksum-bound,
   short-lived `UploadPart` capabilities. Platform-managed objects are read
   through the context read adapter (`object-read-api-media`) as authenticated,
   capped, exact-version Range responses; no S3 read capability is returned to a
   browser for platform-managed storage. Reads of tenant-owned objects follow
   ADR-17.
2. **One `ObjectStorage` port, four adapters.** Tenant-owned AWS bucket via
   cross-account role, tenant-supplied static key, S3-compatible non-AWS
   endpoint, and platform-managed pooled storage under a generated tenant
   prefix. A per-connection **capability profile**, discovered at registration,
   decides which features the UI exposes.
3. **Credentials are per connection, never per platform.** A cross-account role
   with a per-connection `ExternalId` is preferred because it stores no
   long-lived secret. Static keys and S3-compatible secrets live in one Secrets
   Manager secret per connection under the Media credential KMS key, readable
   only by Media roles carrying a matching `tenantId` session tag. No credential
   is logged, returned, embedded in a URL or written to DynamoDB.
4. **Untrusted until validated.** Platform-managed uploads are the Media instance
   of the package's standard object-owning-context pattern: quarantine bucket,
   independent malware verdict, `PER_TENANT` sandbox, supervisor and promoter;
   scan-before-serve is mandatory and there is no `unscanned` serving state.
   Tenant-owned objects that the platform will render, extract or parse are
   first **imported** into the same quarantine path; otherwise they remain
   **reference-only** ledger entries (ADR-17).
5. **Correlation is a Media fact, not an article mutation.** A
   `DocumentCorrelation` references an opaque, tenant-scoped article, newsletter
   or CPO revision ID. Content, Newsletter and Publishing consume the confirmed
   fact through their own inboxes. A model may propose; only a human confirms.
6. **One identity plane, two route classes.** Tenant users act through
   tenant-bound business tokens and see exactly one tenant. Platform operators
   act on a tenant only through the platform-administration route pattern:
   separately granted client, explicit target tenant resolved through Tenant
   Management, reason/MFA/TTL policy and an immutable audit record.

```mermaid
flowchart LR
  user["Tenant user / operator browser"] --> ui["Viewer + Manager UI<br/>S3/CloudFront"]
  ui --> edge["Regional REST API + WAF<br/>tenant-bound business token"]
  edge --> mapi["media-api"]
  edge --> upl["object-upload-api-media"]
  edge --> rd["object-read-api-media"]
  edge --> qapi["query-api"]
  mapi --> adm["tenant-admission-api<br/>TenantAccessDecision"]
  upl --> adm
  mapi --> table["media DynamoDB (DATA-24)<br/>TENANT#tnt_...# keys + inbox + outbox"]
  mapi --> sts["STS session tags / Secrets Manager / KMS"]
  upl -. exact-part UploadPart URLs .-> user
  user -- direct PUT parts --> quar["S3-09 media quarantine<br/>tenant/&lt;tenantId&gt;/media/"]
  user -- direct PUT parts --> ext["Tenant storage<br/>A cross-account | B static key | C S3-compatible"]
  quar --> chain["FN-WRK-20..25 validation chain<br/>GuardDuty + PER_TENANT sandbox + promoter"]
  chain --> val["Validated prefix in S3-01<br/>exact version + hash"]
  rd -- capped exact-version Range --> val
  table --> disp["outbox-dispatcher-media"] --> bus["EventBridge custom bus"]
  bus --> q33["media-process (Q-33)"] --> worker["media-storage-worker"]
  worker --> sts
  worker -- probe / complete / head / import copy / renditions --> ext
  worker --> quar
  worker --> table
  bus --> proj["projection-worker-media"] --> rm["read-model table"] --> qapi
  bus --> consumers["Content / Newsletter / Publishing inboxes<br/>confirmed correlation facts"]
  sched["EventBridge Scheduler"] --> recon["storage-reconciler (Q-34)"] --> ext
  sched --> sweeper["upload-sweeper"] --> ext
```

The PlantUML source for this view is proposed as DIA-039
(`proposed-diagrams/aws-media-storage.puml`) and stays source-only until the
renderer-container ADR permits rendering; the Mermaid block above is the
reviewed source-only view until then.

## 2. Scope and quality attributes

### In scope

- Registration, validation, health, rotation, suspension and reconciliation of
  tenant storage connections across the four storage models.
- Multipart and single-object upload with client-side parallelism, resumption
  within a session window, per-part checksum capture and server-side
  verification.
- Asset lifecycle: `uploading` → `uploaded` → `verified` → `pending_validation`
  → `available`, with the terminal side states `reference_only`,
  `hash_unverified`, `rejected`, `quarantined`, `archived` and `deleted`;
  versions and renditions.
- Import-to-validate of tenant-owned objects into the platform quarantine path
  when the platform will render, extract or parse them.
- Correlation of assets with article revisions, newsletter document versions
  and CPO snapshots; human confirmation of model proposals.
- Document Viewer for tenant users and operators; Document Manager for tenant
  administrators and platform operators.
- Image renditions (thumbnail, preview) in pure Go from validated versions;
  MIME determined by the validation chain; size and type policy per tenant
  entitlement.

### Out of scope for the first release

- Public anonymous delivery of media through CloudFront to article readers
  (**Deferred**, ADR-19): it changes the data class of tenant objects and the
  edge cost model.
- Video transcoding, OCR, full-text and semantic search (**Conditional** on
  measured demand; each needs an activation ADR).
- Any `unscanned` serving state. In-Lambda antivirus is not used; validation is
  the package's GuardDuty-plus-sandbox chain.
- Managing tenant replication, Object Lock retention or bucket policy on the
  tenant's behalf. The Manager generates templates and verifies results; it
  mutates bucket configuration only in the platform-managed model.
- SSE-C: presigned browser uploads cannot carry the key safely.
- Platform-scope media. Every asset is `TenantScope`; a shared reference
  library would be a separate platform-authority context and a new ADR.

### Initial measurable objectives

Design hypotheses that WP-0.2 evidence must confirm; they are registered as
NFR-MED-001..007.

| Attribute | Initial objective | Evidence before production |
| --- | --- | --- |
| Upload session completion | ≥99% of started sessions complete or abort explicitly within TTL | Fault-injected upload test |
| Upload-to-available latency | p95 below 2 minutes for images ≤25 MB and 5 minutes for documents ≤100 MB, measured from accepted `complete` through the validation chain | Production-shaped fixture set |
| Cross-tenant object or secret access | Zero | IAM negative tests, paired-tenant fixtures, reconciliation |
| Credential exposure | Zero credential values in logs, traces, events, DynamoDB or responses | Log-schema and secret-pattern gates |
| Reconciliation drift | Zero unexplained differences between ledger and storage inventory | Scheduled reconciliation report |
| Connection health | Failed probe alarmed within 5 minutes; suspended connection blocks new uploads | Health drill |

## 3. Tenancy baseline consumed from the Pool architecture

Media introduces no tenancy mechanism of its own. It consumes:

| Pool element | How Media uses it |
| --- | --- |
| `TenantId` (`tnt_` + canonical ULID) and `DataScope` | Every key, GSI partition, object key, secret tag, event, audit record, usage record and model task is `TenantScope(tenantId)`; there is no platform-scope media |
| `TenantContext` from the tenant-bound business token plus `tenant-admission-api` | Every command and query runs under a verified, request-local context; the `{tenantId}` path value is a consistency assertion only |
| `EntitlementProfile` | Media policy keys: connections per tenant, bytes and objects in platform-managed storage, maximum object size, allowed MIME classes, concurrent upload sessions, import allowance |
| `TenantUsageReservation` (DATA-12) | Reserve before any upload capability, import copy or model task is issued; settle on completion or abort |
| `TenantDataHolding` | The media table, quarantine and validated prefixes, renditions, connection secrets and read models are registered holdings before any write |
| Lifecycle fences and participant lanes | Suspension blocks new sessions and effects; offboarding freezes holdings and runs Media export, receipt-gated erasure and residual cleanup as a registered participant |
| Platform-administration route pattern | Operator access to any tenant's Media surface |
| Scoped usage ledger | Per-tenant cost attribution for connections, uploads, bytes, imports, reconciliation objects and model tasks |
| Object-owning-context pattern (`object-upload-api-<context>`, `object-read-api-<context>`, S3-09, FN-WRK-20..25, Q-26/28/29) | Platform-managed storage and every import-to-validate copy |

Retrofitting a tenant dimension after a context cutover would be a second
migration; Media is therefore built only on the substrate proven at G2.

## 4. Domain model

### 4.1 Context map addition

| Type | Bounded context | Upstream/downstream relationship | Authority |
| --- | --- | --- | --- |
| Core | Media and Documents | ACL around tenant object storage providers; supplier of asset and correlation facts to Content, Newsletter, Publishing and Read Model; customer of Tenant Management (`TenantAccessDecision`, entitlement, holdings, usage) and of the shared object-validation mechanism | `StorageConnection`, `UploadSession`, `MediaAsset` with versions and renditions, `DocumentCorrelation`; the ledger of what exists in each tenant storage and why |

It is Core rather than Supporting because it holds tenant-facing external
credentials, performs irreversible effects on storage the platform does not
own, and is the product surface for tenant users. Media does not own article
truth, newsletter versions, publication approval, tenant identity or the
validation verdict.

### 4.2 Aggregates and invariants

| Aggregate | Critical invariants | Local transaction contents |
| --- | --- | --- |
| `StorageConnection` | Exactly one tenant owner; one storage model; endpoint, bucket and prefix immutable after activation (a change is a new connection); credential reference is a secret ARN or role identity, never a value; capability profile and health state are versioned; a `suspended` or `revoked` connection accepts no new upload session or import | Connection state/version plus audit and outbox |
| `UploadSession` (tenant-owned models) | Bound to one connection and one declared object identity; part count and size within provider and entitlement limits; a usage reservation exists before the first capability; expires at a fixed instant; terminal state is `completed`, `aborted` or `expired`, never silently dropped | Session state plus outbox; part receipts are bounded child items |
| `MediaAsset` | Adapter-generated key from tenant, asset ID, version and content hash; declared and observed size and hash agree or the version is `hash_unverified`; lifecycle transitions are monotonic per version; `available` is reachable only through a promoted validated version; `reference_only` versions are never rendered, extracted or parsed; deletion is soft with a retention window before objects are removed | Asset/version/rendition item plus inbox/outbox |
| `DocumentCorrelation` | References exactly one asset version and one opaque, tenant-scoped target revision; `model_proposed` cannot become `confirmed` without a human actor; a confirmed correlation is immutable (supersede, do not edit); the target context's ID is never dereferenced inside Media | Correlation plus inbox/outbox |

For platform-managed storage the upload reservation is the standard
object-owning-context reservation owned by `object-upload-api-media`; Media
records a provisional `MediaAsset` version bound to that reservation and does
not duplicate its part-lease state. No aggregate grows without bound: part
receipts, versions, renditions and correlations are bounded child items.

### 4.3 Commands and integration events

Commands go to one named consumer; events are past-tense facts and may fan out.
Every envelope carries `DataScope`, tenant and authority epochs per the package
envelope rules.

| ID | Contract | Kind | Producer → consumer | Purpose |
| --- | --- | --- | --- | --- |
| CMD-MED-001 | `media.connection.validate.requested.v1` | command | `media-api` → `media-storage-worker` | Probe a new or rotated connection and record its capability profile |
| CMD-MED-002 | `media.upload.finalize.requested.v1` | command | `media-api` → `media-storage-worker` | Complete a tenant-owned multipart upload and verify the object |
| CMD-MED-003 | `media.import.requested.v1` | command | `media-api` → `media-storage-worker` | Copy a tenant-owned object version into the Media quarantine path for validation |
| CMD-MED-004 | `media.rendition.build.requested.v1` | command | `media-storage-worker` → `media-storage-worker` | Build renditions for a promoted version |
| CMD-MED-005 | `media.reconcile.requested.v1` | command | scheduler or `operations-api` → `storage-reconciler` | Compare ledger and storage inventory for one connection |
| AI-10 | `media.correlate.v1` | model task | `media-storage-worker` → model gateway | Advisory correlation proposal from a validated extract; no authority |
| EVT-MED-001 | `media.connection.activated.v1` | event | Media → Read Model, Tenant Management | Connection is usable |
| EVT-MED-002 | `media.connection.suspended.v1` | event | Media → Read Model | Connection blocked; reason class |
| EVT-MED-003 | `media.asset.uploaded.v1` | event | Media → Media worker, Read Model | Object exists in storage; verification pending |
| EVT-MED-004 | `media.asset.available.v1` | event | Media → Content, Newsletter, Publishing, Read Model | Version promoted by the validation chain and readable |
| EVT-MED-005 | `media.asset.quarantined.v1` | event | Media → Read Model, Observability | Version blocked by verdict or policy |
| EVT-MED-006 | `media.asset.deleted.v1` | event | Media → Content, Newsletter, Publishing, Read Model | Consumers must drop references |
| EVT-MED-007 | `media.correlation.confirmed.v1` | event | Media → Content, Newsletter, Publishing, Read Model | Human-confirmed link to an exact target revision |
| EVT-MED-008 | `media.correlation.superseded.v1` | event | Media → same consumers | Prior correlation replaced |

Platform-managed uploads additionally use the standard CMD-OBJ-001/002 and
RES-OBJ-001/002 contracts of the object-owning-context pattern; Media does not
redefine them. Storage keys, ETags, provider IDs and endpoints never appear in
integration events, which carry tenant ID, asset ID, version, content hash,
MIME class, size and state.

## 5. Storage models and credential design

### 5.1 Model comparison

| Property | A. Tenant AWS account, cross-account role | B. Tenant-supplied static key | C. S3-compatible endpoint | D. Platform-managed pooled storage |
| --- | --- | --- | --- | --- |
| Status | Proposed, preferred | Proposed, fallback | Proposed, gated by ADR-18 allowlist | Proposed |
| Who owns bytes and bills storage | Tenant | Tenant | Tenant | Platform; attributed to the tenant through the usage ledger |
| Identity mechanism | `sts:AssumeRole` into a tenant-created role with a per-connection `ExternalId` and `tenantId`/`connectionId` session tags | Access key ID and secret in Secrets Manager | Access key ID, secret, endpoint, region string and path-style flag in Secrets Manager | Media roles with `tenant/${tenantId}/media/` prefix conditions; upload broker only |
| Long-lived secret stored by platform | None | Yes; rotation policy per ADR-16 | Yes; rotation policy per ADR-16 | None |
| Upload capability source | Assumed-role temporary credentials (≤1 h) issued as exact-part leases | Stored key | Stored key against custom endpoint, SigV4 | `object-upload-api-media` reservation and part lease |
| Capability TTL | Part URL ≤15 min | Same | Same; provider must honour `X-Amz-Expires` | Very short-lived per the object pattern; bucket policy caps signature age |
| Read path | ADR-17: import-to-validate, or reference-only, or the documented short-TTL attachment-disposition exception | Same | Same | `object-read-api-media` capped exact-version Range |
| Capability floor | Full S3 feature set as granted by the tenant policy | Full set as granted | Whatever the registration probe proves | Full, platform-controlled |
| Registration proof | Assume role succeeds only with the correct `ExternalId`; probe writes, reads and deletes under `probe/`; CORS preflight succeeds | Same probe | Probe plus SigV4, path-style, multipart, presign, expiry and TLS-chain checks | Prefix created; KMS grant verified; holding registered |
| Rotation | Not applicable | Two-key overlap: add new, verify, retire old, alarm on expiry | Same | Not applicable |
| Revocation | Tenant deletes trust; probe fails; connection `suspended` | Tenant deletes key or platform deletes secret | Same | Platform disables prefix grant |
| Egress path | AWS public S3 endpoints; no VPC | Same | Outbound HTTPS to a non-AWS host under NET-15 controls; connector VPC **Conditional** if a fixed IP is required | AWS endpoints |

### 5.2 Credential rules that apply to every model

- The platform's own AWS credentials are never shared with a tenant, and a
  tenant credential is never used for anything but that tenant's connection.
- Secret values are written once by `media-api` to Secrets Manager under the
  Media credential KMS key (SEC-36) with encryption context
  `{tenantId, connectionId}`, and are readable only by `media-storage-worker`,
  `media-api` (capability path) and `storage-reconciler` when those roles have
  assumed the tenant-access role (SEC-35) with `tenantId` and `connectionId`
  session tags equal to the secret's tags. `query-api`, projection workers,
  model workers, the validation chain and CI cannot read them.
- Session-tag attribute-based access is a Media-specific control justified in
  ADR-16; it does not change the package rule that first-cell isolation is
  application-enforced and IAM is defence in depth.
- Secret ARNs, role ARNs and `ExternalId` hashes are aggregate state; secret
  values are not. A DynamoDB item that contains an access key or secret is a
  release-blocking defect and the secret-pattern gate rejects it in fixtures.
- Masked previews return at most the last four characters of an access key ID
  and never any part of the secret.
- Every use of a tenant credential produces a domain audit record with actor,
  command, connection and outcome class; the value is never in the record.
- The `ExternalId` for model A is generated by the platform (at least 32 random
  bytes, encoded), shown once to the tenant administrator inside the generated
  trust-policy template, and stored only as a KMS-encrypted envelope.
- Revocation and hard deletion of a connection are access-reducing operations;
  ADR-16 decides whether they use the DATA-21 direct-negative safety handoff.
  Until then they are modelled as `202` commands with an audited receipt.
- Break-glass access to a tenant secret follows the package break-glass rules
  (separate grant, MFA, TTL, reason, audit) and additionally notifies the
  tenant administrator.

### 5.3 Endpoint and SSRF policy for S3-compatible providers

The S3-compatible adapter inherits every rule the EPDK adapter already enforces
and adds provider-specific checks, catalogued as NET-15:

- HTTPS only with full chain validation; no custom CA before an ADR.
- The endpoint host must resolve to a public unicast address at registration
  and at every probe; private, link-local, loopback and metadata ranges are
  rejected; the resolved address is pinned for the request to defeat DNS
  rebinding.
- No redirects; a `3xx` from the provider is a classification, not a follow.
- Region string and path-style flag are explicit connection attributes.
- The provider allowlist (ADR-18) names the endpoints permitted in production;
  unknown providers are permitted only in development and staging.
- Bounded connect, header, body and total timeouts; bounded response size for
  listing and metadata calls.

### 5.4 S3 feature capability matrix

`Required` must pass at registration or the connection cannot activate.
`Verified` is probed and recorded; the UI hides features that failed.
`Tenant-managed` is configured by the tenant and only observed.

| S3 feature | A. Cross-account | B. Static key | C. S3-compatible | D. Platform-managed | How the platform uses it |
| --- | --- | --- | --- | --- | --- |
| Multipart upload (create, upload part, complete, abort, list parts) | Required | Required | Required | Required | All uploads above the single-PUT threshold |
| Presigned `UploadPart`/PUT with SigV4 | Required | Required | Required | Required | Browser direct upload |
| CORS on the bucket | Required | Required | Required | Platform-set | Browser direct upload |
| `AbortIncompleteMultipartUpload` lifecycle rule | Verified, template provided | Verified | Verified | Platform-set | Orphan part cleanup beyond session TTL |
| Server-side encryption SSE-S3 or SSE-KMS | Verified | Verified | Verified | SSE-KMS required | Encryption at rest; key ARN recorded |
| Bucket versioning | Verified | Verified | Verified | Required | Asset versions and soft-delete recovery |
| Object tagging | Verified | Verified | Verified | Required | Opaque `tenantId`, `assetId`, `dataClass`, `state` tags for reconciliation |
| User metadata | Verified | Verified | Verified | Required | Content hash, MIME class, asset version |
| Checksum attestation on upload (SHA-256 or CRC per part/object) | Verified | Verified | Verified | Required | Hash verification without streaming bytes through the platform |
| Lifecycle transitions and expiration | Tenant-managed, template provided | Tenant-managed | Tenant-managed | Platform-set per entitlement | Archive and expire per retention class |
| Storage classes and Intelligent-Tiering | Tenant-managed | Tenant-managed | Provider-specific | Platform-set | Cost policy |
| Object Lock, legal hold, retention | Tenant-managed, observed | Tenant-managed | Provider-specific, observed | **Conditional** per data class | Regulatory retention |
| Event notifications to the platform | **Conditional**; tenant grants a cross-account EventBridge/SQS target | Unsupported | Unsupported | Platform-set (native-service default bus) | Detect out-of-band changes faster than scheduled reconciliation |
| Inventory reports | Tenant-managed, template provided | Tenant-managed | Provider-specific | Platform-set | Large-scale reconciliation input; never terminal evidence |
| Access logging | Tenant-managed | Tenant-managed | Provider-specific | Platform-set except quarantine (package rule) | Tenant audit evidence |
| Replication | Tenant-managed | Tenant-managed | Provider-specific | **Deferred** | Not orchestrated by the platform |
| Transfer Acceleration | Verified | Verified | Unsupported | Not used | Presigned uploads use the accelerate endpoint when verified |
| Requester Pays | Verified; header set | Verified | Unsupported | Not used | Correct billing attribution |
| Batch Operations | Not used in first release | Not used | Unsupported | **Conditional** | Bulk tag or restore jobs |
| SSE-C | Unsupported | Unsupported | Unsupported | Unsupported | Cannot be presigned safely for browsers |

The probe runs on activation, after rotation, on operator demand and on a
schedule (NFR-MED-007). A capability that regresses downgrades the profile,
raises an alarm and suspends dependent features; it never silently disables the
connection.

## 6. Upload flow

### 6.1 Platform-managed storage (model D)

1. The Viewer requests `POST /v1/tenants/{tenantId}/media/uploads` with file
   name, declared size, MIME class, client-computed SHA-256 and the target
   connection. `media-api` verifies the `TenantContext`, connection state,
   entitlement policy and allowed MIME class, reserves usage against DATA-12,
   and commits a provisional `MediaAsset` version in `uploading`.
2. `object-upload-api-media` creates the standard reservation: verified tenant,
   generated key under `tenant/<tenantId>/media/`, media type, total bytes and
   purpose. For each part it durably leases an exact part number, content
   length and checksum and returns a very short-lived `UploadPart` capability;
   bucket policy caps signature age. Objects at or below the single-PUT
   threshold (initial hypothesis 8 MiB) use one leased single-part capability.
3. The browser uploads parts in parallel directly to the S3-09 media quarantine
   bucket, sending the per-part checksum header, and records each ETag.
4. `POST .../uploads/{uploadId}/complete` carries the ordered part ETags. The
   broker rechecks lifecycle, reservation, every live part, checksum, size and
   quota, commits `completing`, calls `CompleteMultipartUpload`, then commits
   the exact candidate version and checksum, `pending_validation` and the stable
   CMD-OBJ-001 outbox item together. The API returns `202` with a status URL.
5. The validation chain runs unchanged from the package: FN-WRK-20 recovers
   crashes and deadlines; GuardDuty results enter through Q-29 and FN-WRK-25;
   the supervisor invokes the broker and `PER_TENANT` sandbox for a
   service-clean candidate; the promoter copies exactly one validated version to
   the validated prefix in S3-01 and marks the opaque reference claimable.
6. Media consumes the promotion result, moves the version to `available`,
   publishes EVT-MED-004 and issues CMD-MED-004 for renditions. A negative or
   unknown verdict moves the version to `quarantined` (EVT-MED-005) or
   `rejected`, with the reason class visible in the Manager.

### 6.2 Tenant-owned storage (models A, B, C)

1. `media-api` performs the same admission, entitlement and DATA-12 reservation
   checks, then commits an `UploadSession` and a provisional `MediaAsset`.
2. `media-storage-worker`, acting through the tenant-access role and the
   connection's credentials, creates the multipart upload on the tenant storage
   and returns exact-part, checksum-bound part capabilities with TTL ≤15
   minutes in batches; further batches come through
   `POST .../uploads/{uploadId}/part-urls`.
3. The browser uploads parts directly to the tenant storage and records ETags.
4. `POST .../uploads/{uploadId}/complete` validates the part list against the
   session's receipts, records the completion intent and sends CMD-MED-002. The
   API returns `202`; it never calls the provider inline.
5. The worker completes the multipart upload, calls `HeadObject`, and compares
   size and attested checksum with the declaration. Agreement moves the version
   to `verified`; disagreement moves it to `hash_unverified` (visible to
   administrators only) or `rejected`. A provider that cannot attest a checksum
   leaves the version `hash_unverified` unless it is imported.
6. If the tenant's entitlement and ADR-17 permit and the asset class requires
   rendering, extraction or parsing, the worker issues CMD-MED-003. Import
   copies the exact version into the S3-09 media quarantine bucket (server-side
   copy for model A; bounded worker copy within NFR-CAP-005 budgets for models
   B and C; a **Conditional** Fargate copier above the Lambda budget) and hands
   the candidate to the standard chain as in 6.1. Otherwise the version becomes
   `reference_only`: metadata, hash state and correlation are available, but the
   platform never renders, extracts or parses it.
7. A session that reaches expiry without completion is moved to `expired` by
   `upload-sweeper`, which calls `AbortMultipartUpload` best-effort; the bucket
   abort lifecycle rule is the durable cleanup.

Uploads are idempotent per session: repeating `complete` returns the existing
outcome. A second session for the same declared hash and file name is a new
version, never a silent overwrite.

## 7. Post-upload processing

- **MIME and content checks** are produced by the validation chain for every
  platform-managed or imported version; the stored `Content-Type` comes from the
  chain's fixed-enum result, not from the client. HTML, SVG and executable
  classes are never served inline. `reference_only` versions carry the declared
  MIME marked unverified.
- **Renditions**: image thumbnails and previews are built in pure Go (`image`,
  `golang.org/x/image`) from promoted versions so `CGO_ENABLED=0` holds; they
  are written under a generated `renditions/` key in the validated prefix as
  derived versions with `derivedFrom`. PDF page previews and video posters are
  **Conditional** and run in a Fargate task because they need native tools.
- **Verdicts** are facts owned by the validation chain with scanner identity and
  profile version. A `quarantined` version is never readable by tenant users,
  is excluded from correlation, and appears in the Manager with its reason.
  Review follows RB-20; an operator override is an audited command with reason.
- **Model task AI-10** receives sanitized metadata and at most a bounded text
  extract taken from a promoted version, never from `reference_only`,
  `quarantined` or restricted-class objects. Its output is a proposal list
  validated against the Content read model before it is stored as
  `model_proposed`; one call, no fallback, hard stop to "no proposal".

## 8. Correlation

| Field | Rule |
| --- | --- |
| `assetId`, `assetVersion` | Exact version; a new asset version does not carry correlations forward automatically |
| `targetType` | `article_revision`, `newsletter_document_version`, `cpo_snapshot` |
| `targetId` | Opaque, tenant-scoped string from the owning context; never dereferenced inside Media |
| `relation` | `source_evidence`, `illustration`, `cover`, `attachment`, `citation` |
| `origin` | `human` or `model_proposed` |
| `status` | `proposed` → `confirmed` or `rejected`; `confirmed` → `superseded` |
| `actor`, `confirmedAt`, `license` | Required for `confirmed`; `license` is a value the tenant declares, not a platform determination |

Consumers apply their own policy. Content may show a confirmed illustration in
the editorial UI. Publishing may attach a `cover` only when the correlation is
confirmed, the version is `available` and the license value is in the approved
set; the publication approval hash includes the asset content hash so a later
asset change invalidates the approval. Newsletter follows the same rule. A
`reference_only` version may be cited but never attached as a cover.

## 9. Document Viewer

The Viewer is part of the separately built dashboard served from
S3/CloudFront and follows the current platform's decoupled SPA baseline (Vite
and TypeScript; authorization code with PKCE; tokens and any proof key held in
memory only; DOM XSS sink guard in the build; strict CSP). It talks to
`query-api` for read models, `media-api` for commands,
`object-upload-api-media` for platform-managed uploads and
`object-read-api-media` for reads. It holds no credential and never receives a
storage key.

| View | Behaviour | Guardrail |
| --- | --- | --- |
| Library | Tenant-scoped grid/list; filters by state, MIME class, date, correlation status, connection | Opaque, tenant-bound pagination; freshness metadata shown |
| Asset detail | Metadata, versions, renditions, verdict state, audit trail | Preview uses a rendition; the original of a platform-managed or imported version is read through the read adapter with validated headers |
| PDF preview | Streamed through the read adapter into a sandboxed iframe | Strict CSP; no script; no inline HTML or SVG rendering |
| Reference-only asset | Metadata, hash state, tenant object key, correlations | No preview; the tenant opens the object in its own tooling unless the ADR-17 exception is accepted, in which case a ≤5-minute exact-version capability with forced `Content-Disposition: attachment` is issued and audited |
| Correlation panel | Search articles, newsletters and CPO snapshots through `query-api`; link, unlink, confirm or reject proposals | Confirm requires `media.correlate`; proposals are visibly labelled |
| Upload | Drag-drop, multi-file, parallel multipart, retry per part, resume within session TTL | Client-side SHA-256; declared size checked against entitlement before any capability is issued |
| Version history | Per-asset versions and supersession chain | Restore creates a new version, never rewrites history |

Operators reach a tenant's Viewer only through the platform-administration
route: the UI shows the acting-tenant banner, and every command carries the
explicit target tenant, reason and grant that the audit record stores.

## 10. Document Manager

| Function | Tenant administrator | Platform operator (platform-administration route) |
| --- | --- | --- |
| Register connection | Own tenant; wizard per storage model generates trust policy, bucket policy, CORS and lifecycle templates with placeholders | Any tenant with explicit target and reason |
| Validate / probe | Own connections | Any |
| Rotate credentials (models B and C) | Own connections; two-key overlap enforced | Any; rotation reason required |
| Suspend / resume / revoke | Own connections | Any; revoke is two-step with reason |
| Quotas and policy | View own entitlement | Set through Tenant Management entitlement commands, not through Media |
| Import policy | View own allowance | Set through entitlement |
| Reconciliation | Run and view own reports | Run any; schedule policy |
| Delete assets | Own tenant; soft delete with retention window | Any with reason; hard delete only after window |
| Export manifest | Own tenant: asset IDs, versions, hashes, keys, correlations | Any tenant |
| Audit log | Own tenant | Cross-tenant, operator-only projection |
| Cross-tenant dashboard | Not visible | Connection health, drift, quota, cost per tenant |

Every Manager mutation is a `/v1` command, returns `202` where a provider call
is involved, and produces a domain audit record. The Manager never edits
provider objects directly; a "fix" is a command that the worker performs and
records.

## 11. API surface

Routes live under `/v1/tenants/{tenantId}/media/...`. The verified token's
tenant must equal `{tenantId}`; the path value is a consistency assertion and
never authority. Grants are tenant grants resolved by `tenant-admission-api`:
`media.read`, `media.upload`, `media.delete`, `media.correlate` and
`media.admin.connection`.

| Method | Path | Grant | Purpose |
| --- | --- | --- | --- |
| `POST` | `/storage-connections` | `media.admin.connection` | Register; returns templates and a validation command ID |
| `GET` | `/storage-connections`, `/storage-connections/{id}` | `media.read` | List/detail with capability profile and health; secrets masked |
| `POST` | `/storage-connections/{id}/validate` | `media.admin.connection` | Re-probe |
| `POST` | `/storage-connections/{id}/rotate` | `media.admin.connection` | Begin two-key rotation |
| `POST` | `/storage-connections/{id}/suspend`, `/resume`, `/revoke` | `media.admin.connection` | State transitions |
| `POST` | `/uploads` | `media.upload` | Create session or platform-managed reservation and first capabilities |
| `POST` | `/uploads/{id}/part-urls` | `media.upload` | Next capability batch |
| `POST` | `/uploads/{id}/complete`, `/abort` | `media.upload` | Finalize or abort |
| `GET` | `/uploads/{id}` | `media.upload` | Status |
| `GET` | `/assets`, `/assets/{id}`, `/assets/{id}/versions` | `media.read` | Read model |
| `GET` | `/assets/{id}/versions/{v}/content` | `media.read` | Capped exact-version Range through `object-read-api-media` (platform-managed and imported versions) |
| `POST` | `/assets/{id}/import` | `media.upload` | Import a tenant-owned version for validation |
| `DELETE` | `/assets/{id}` | `media.delete` | Soft delete |
| `POST` | `/assets/{id}/restore` | `media.delete` | Restore within window |
| `POST` | `/correlations` | `media.correlate` | Human correlation |
| `POST` | `/correlations/{id}/confirm`, `/reject` | `media.correlate` | Decide a proposal |
| `GET` | `/correlations?target=...` | `media.read` | By target or asset |
| `POST` | `/reconciliations` | `media.admin.connection` | Run reconciliation |
| `GET` | `/reconciliations/{id}` | `media.read` | Report |

Operator routes `/v1/platform/media/tenants`, `/v1/platform/media/connections`
and `/v1/platform/media/reconciliations` follow the platform-administration
route pattern: separately granted client, explicit target tenant resolved and
audited through Tenant Management, reason and MFA/TTL policy. The
`access-url` route of the first draft is removed; ADR-17 decides whether a
narrowly scoped equivalent exists for `reference_only` versions.

## 12. Data design

One `media` context table per environment (DATA-24), tenant-prefixed with the
Pool grammar.

| Item family | Key | Notes |
| --- | --- | --- |
| Connection | `PK=TENANT#<tnt_…>#CONN#<c>`, `SK=META` / `PROFILE#<v>` / `HEALTH#<ts>` | Secret ARN and role ARN only; bounded health history |
| Upload session | `PK=TENANT#<tnt_…>#UPLOAD#<u>`, `SK=META` / `PART#<n>` | Tenant-owned models only; TTL after expiry plus audit window |
| Asset | `PK=TENANT#<tnt_…>#ASSET#<a>`, `SK=META` / `VERSION#<v>` / `REND#<v>#<kind>` / `CORR#<id>` | Generated key or opaque validated reference on the version item; item size budget ≤256 KiB |
| Correlation | Same PK as asset, `SK=CORR#<id>` | Duplicated to GSI2 by target |
| Inbox / outbox | Package-standard items | Same transaction as the effect |

| Query | Index | Consistency/bound |
| --- | --- | --- |
| Assets by tenant, state, time | `GSI1PK=TENANT#<t>#STATE#<s>#<dayBucket>`, `GSI1SK=<updatedAt>#<a>` | Eventual; read model preferred for UI |
| Correlations by target | `GSI2PK=TENANT#<t>#TARGET#<type>#<id>`, `GSI2SK=<status>#<confirmedAt>#<corr>` | Eventual; bounded page |
| Expiring uploads | Worker-only fixed-shard index `GSI3PK=CELL#<shard>#UPLOAD#EXPIRES#<hourBucket>`, `GSI3SK=<expiresAt>#<t>#<u>` | Sweeper only; separately permissioned; cannot grant business scope |
| Connections due for probe | Worker-only fixed-shard index `GSI4PK=CELL#<shard>#CONN#PROBE#<hourBucket>`, `GSI4SK=<nextProbeAt>#<t>#<c>` | Scheduler only; separately permissioned |
| Pending outbox, inbox claim | Package-standard | Package-standard |

Tenant-facing partitions are tenant-leading; the two worker-only indexes follow
the package's separately permissioned `CELL` index exception. No GSI is
approved without its query fixture and skew estimate. Every item family is a
registered `TenantDataHolding`.

## 13. IAM, KMS and network

| Deployable (BOM) | May | May not |
| --- | --- | --- |
| `media-api` (FN-API-15) | Media table; write connection secrets; assume the tenant-access role with session tags; issue tenant-owned upload capabilities; `PutEvents` via outbox only | Read another tenant's secret; call providers for anything but capability issuance; touch other context tables |
| `object-upload-api-media` (FN-API-13 instance) | Standard upload-broker authority for the Media quarantine prefix | Any generic `PutObject`, read or list capability |
| `object-read-api-media` (FN-API-14 instance) | Capped exact-version Range reads of validated Media objects after admission recheck | Return an S3 capability, key or listing |
| `media-storage-worker` (FN-WRK-31) | Media table; read tenant secrets by session-tag ABAC; assume the tenant-access role; provider calls for probe, complete, abort, head, tag and import copy; write renditions to the validated prefix; AI-10 via the model gateway | Publish, approve, delete without a command, read Content tables, sign verdicts, promote candidates |
| `storage-reconciler` (FN-WRK-32, Scheduler and Q-34) | List and head objects for one connection; write reconciliation report items | Delete or modify objects |
| `upload-sweeper` (FN-WRK-33) | Read expiring-upload index; abort multipart uploads | Anything else |
| Media validation chain (FN-WRK-20..25 instances) | Package-standard authority for the Media quarantine bucket and Q-26/28/29 media lanes | Media table writes beyond the promotion result; secrets |
| `media-import-copier` (FN-WRK-34, **Conditional** Fargate) | Bounded copy from one tenant object to the Media quarantine prefix | Anything else |
| `outbox-dispatcher-media`, `outbox-reconciler-media`, `projection-worker-media` | Package-standard | Package-standard |
| `query-api` | Read model only | Secrets, capabilities, Media table |

- The tenant-access role `daily-ev-news-media-tenant-access-<env>` (SEC-35) is
  assumed only by Media roles with `sts:TagSession` `tenantId` and
  `connectionId`. Its policy grants Secrets Manager and KMS access only where
  resource tags equal the session tags, and grants the platform-managed prefix
  only under `tenant/${aws:PrincipalTag/tenantId}/media/`.
- KMS: one Media credential key (SEC-36) with encryption context
  `{tenantId, connectionId}`, separate from application data, audit and
  release keys; per-connection secrets (SEC-37); per-tenant customer-managed
  keys (SEC-38) are **Conditional** on a contractual requirement and appear in
  the cost worksheet.
- Model A cross-account roles are assumed only from the tenant-access role,
  never from CI or operator identities.
- Network: functions stay outside a VPC. Model C outbound calls follow NET-15.
  A provider that requires a fixed source IP triggers the **Conditional**
  connector VPC already defined in the solution architecture.

## 14. Failure modes

| Failure | Detection | Guardrail | Recovery evidence |
| --- | --- | --- | --- |
| Part capability expires mid-upload | Client `403`; session part gaps | Batch refresh endpoint; session TTL longer than capability TTL | Resume completes with the same upload ID |
| `complete` with missing or mismatched parts | Provider error class or broker recheck | Server validates the part list against leases before calling the provider | Explicit `rejected` state; no orphan |
| Tenant revokes credential mid-session or mid-import | Probe, complete or copy `403` | Connection `suspended`; sessions `aborted`; import candidate expired | Sessions cannot restart until re-validation |
| Endpoint unreachable or TLS failure | Distinct error classes | Bounded timeouts; no retry storms; circuit per connection | Health item and alarm; no blocked-state bypass |
| Bucket policy denies platform role | `AccessDenied` on probe | Connection cannot activate; template diff shown | Re-probe passes |
| Secret leaked or suspected | Access alarm; tenant report | Immediate rotation command; audit of every use | Rotation receipt; old key rejected by probe (RB-23) |
| CORS misconfiguration | Browser preflight failure | Registration preflight probe; template | Probe passes before activation |
| Object changed or deleted out of band | Reconciliation drift; ETag mismatch on head | Ledger is authority for what should exist; storage is authority for what does | Drift report with explicit disposition per object (RB-24) |
| Oversize or disallowed object | Entitlement check before capability; chain result after upload | Session refused or version `rejected` | Reject reason visible |
| Malware or unknown verdict | Chain result | `quarantined`; not readable; correlations excluded | Operator review with reason (RB-20) |
| Late, duplicate or disagreeing verdict | Chain conflict semantics | Version stays non-serving | Package conflict fixtures |
| Import copy exceeds budget | Size check before CMD-MED-003 | Reference-only outcome or Conditional copier | Explicit `reference_only` state |
| Cross-tenant key collision attempt | Adapter generates keys; client keys ignored | Tenant-leading keys and prefix conditions | Paired-tenant negative test |
| Quota exceeded | DATA-12 reservation refused at session creation | Refuse new sessions; alarm tenant | Entitlement change is an audited Tenant Management command |
| S3-compatible provider eventual consistency on list | Reconciliation false drift | Re-check after delay before reporting | Report classifies as transient |
| Provider does not honour capability expiry | Registration probe | Connection cannot activate; ADR-18 allowlist | Probe evidence |
| Rendition worker OOM/timeout | Duration/memory metrics | Size bound per class; Fargate **Conditional** for large classes | Version `available` without preview, flagged |

## 15. SLO additions

| ID | SLI formula | Objective/window | Owner |
| --- | --- | --- | --- |
| SLO-MEDIA-01 | completed or explicitly aborted sessions / started sessions | ≥99% / 30d | Media owner |
| SLO-MEDIA-02 | p95 `complete` accepted → `available` for images ≤25 MB | <2 min / 5m and 30d | Media owner |
| SLO-MEDIA-03 | cross-tenant object or secret access events | 0 | Security owner; any occurrence is an incident |
| SLO-MEDIA-04 | unexplained reconciliation drift items | 0 per scheduled run | Media owner |
| SLO-MEDIA-05 | connection probe failures alarmed within 5 minutes | 100% | Platform owner |

These map to NFR-MED-001..005; missing-data policy follows the package SLO
catalogue. The Media alarm set (probe failure, rotation overdue, session
expiry rate, import backlog, drift, quarantine count, cross-tenant attempt,
prefix policy change) is catalogued as OBS-13.

## 16. Cost drivers

| Driver | Model | Note |
| --- | --- | --- |
| Secrets Manager secret per connection | B, C | Monthly per-secret charge plus API calls; dominant fixed cost at many small tenants |
| KMS requests for envelope decrypt | All | Cached decrypt inside the warm execution environment with bounded lifetime |
| Per-tenant customer-managed KMS key | Conditional | Monthly per-key charge; only by contract |
| STS assume-role calls | A | Free; cached per session with bounded lifetime |
| Validation chain (GuardDuty, sandbox, supervisor, promoter) | D and imports | Per-object scan and sandbox duration; bounded by NFR-CAP-005 |
| Import copy | A (server-side), B/C (worker or Fargate) | B/C copies are the only case where object bytes transit platform compute; bounded by policy |
| Read adapter duration | D and imports | Lambda duration per capped Range; no proxying for uploads |
| DynamoDB | All | Sessions, parts, assets, correlations; part receipts dominate during large uploads |
| Rendition compute | All promoted versions | Lambda duration by image size; Fargate **Conditional** |
| Storage, requests, transfer | A, B, C | Tenant-billed; the platform pays only for HEAD/LIST during verification and reconciliation |
| Storage, requests, KMS, GuardDuty | D | Platform-billed; attributed per tenant through the usage ledger, never by resource tag |

The environment scenario worksheet gains a "connections by model, uploads and
GB per month, imports, reconciliation objects" input column set.

## 17. Activation plan

| Work package | Milestone | Dependency | Acceptance evidence |
| --- | --- | --- | --- |
| WP-7A.0 Context activation | M7A | G2, G5, ADR-16, ADR-17 | Media registered as an object-owning context: DATA-24, S3-09 media instance and validated prefix, Q-26/28/29 media lanes, FN-WRK-20..25 instances, `object-upload-api-media`, `object-read-api-media`, GuardDuty plan headroom, NET-13/14, holdings, entitlement and admission classes; full object gate rerun; Tenant A/B/Platform fixtures |
| WP-7A.1 `ObjectStorage` port and four adapters | M7A | WP-7A.0, ADR-18 | Capability probe fixture suite per model, including hostile S3-compatible endpoints; regression downgrade and alarm |
| WP-7A.2 Connection lifecycle and Manager commands | M7A | WP-7A.1, ADR-16 | Register, validate, rotate, suspend, resume, revoke with audit and masked secrets; secret-pattern gate; IAM negatives for non-Media roles |
| WP-7A.3 Upload sessions and verification | M7A | WP-7A.1, WP-7A.2 | Fault-injected multipart tests for both paths; orphan abort; DATA-12 refusal; hash agreement and disagreement states |
| WP-7A.4 Validation, import and renditions | M7A | WP-7A.3 | State-machine tests; import-to-validate and reference-only outcomes; pure-Go rendition parity; no rendition, extract or preview of unvalidated versions |
| WP-7A.5 Correlation and consumer inboxes | M7A | G5, WP-7A.4, approval-hash contract from WP-6.1/6.2 | Content, Newsletter and Publishing consume confirmed facts; changed asset invalidates approval; AI-10 cannot self-confirm |
| WP-7A.6 Viewer and Manager UI | M7A | WP-7A.2–7A.5, dashboard build slot | CSP; read adapter; no inline HTML/SVG; no S3 capability in the browser except the ADR-17 exception; platform-administration banner and attribution |
| WP-7A.7 Reconciliation and reports | M7A | WP-7A.1 | Drift classification fixtures; scheduled run; usage metering; cost per tenant and per model reported |
| WP-7A.8 Lifecycle participation | M7A | WP-7A.0, WP-2.5A, WP-7.3A | Export, receipt-gated erasure and residual cleanup lanes; offboarding freeze; tenant-owned storage disposition; selective restore; no orphan secret after tombstone |

Gate G7A requires: zero cross-tenant access in negative tests; zero credential
values in any store, log, event or response; proven multipart abort cleanup;
capability-profile regression handling; confirmed-only correlation consumption;
the object gate rerun; Media holdings covered by offboarding and restore
drills; an approved cost worksheet for the connection count in scope; and
SLO-MEDIA-01..05 instrumented with owners.

M7A enters after G5 because correlation targets need Content aggregates, and
precedes G7 so the remaining-capability disposition includes Media. Adapter and
probe fixture work may start after G2 as fixture-only pre-work under the
roadmap's overlap conditions.

## 18. Decisions required

| ADR | Decision | Blocks |
| --- | --- | --- |
| ADR-12 (existing) | Pool isolation: identity, `DataScope`, keys, admission, platform separation | WP-7A.0 |
| ADR-13 (existing) | Tenant lifecycle, offboarding and placement, of which Media is a participant | WP-7A.8 |
| ADR-14 (existing) | HTTP safety handoff; whether Media revoke and hard delete use it is settled in ADR-16 | WP-7A.2 |
| ADR-16 | Tenant storage credential policy: models permitted per environment, cross-account preference, per-connection secrets and Media credential key, session-tag ABAC as a Media-specific control, rotation maximum age, break-glass notification, direct-negative use for revoke and hard delete | WP-7A.0 |
| ADR-17 | Tenant-owned storage validation and read path: import-to-validate or reference-only; whether a ≤5-minute exact-version attachment-disposition capability is a documented exception to the no-S3-capability rule; Conditional Fargate copier trigger | WP-7A.0 |
| ADR-18 | S3-compatible provider allowlist and probe minimums | WP-7A.1 in production |
| ADR-19 | Public media delivery to readers | Deferred |

## 19. Primary references

- [S3 multipart upload limits](https://docs.aws.amazon.com/AmazonS3/latest/userguide/qfacts.html)
- [S3 presigned URLs](https://docs.aws.amazon.com/AmazonS3/latest/userguide/using-presigned-url.html)
- [S3 checksums](https://docs.aws.amazon.com/AmazonS3/latest/userguide/checking-object-integrity.html)
- [S3 `CopyObject`](https://docs.aws.amazon.com/AmazonS3/latest/API/API_CopyObject.html)
- [Cross-account access with `ExternalId`](https://docs.aws.amazon.com/IAM/latest/UserGuide/id_roles_common-scenarios_third-party.html)
- [Session tags and ABAC](https://docs.aws.amazon.com/IAM/latest/UserGuide/id_session-tags.html)
- [DynamoDB `LeadingKeys` condition](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/specifying-conditions.html)
- [Lambda tenant isolation](https://docs.aws.amazon.com/lambda/latest/dg/tenant-isolation.html)
- [Secrets Manager pricing](https://aws.amazon.com/secrets-manager/pricing/)
- [GuardDuty Malware Protection for S3](https://docs.aws.amazon.com/guardduty/latest/ug/gdu-malware-protection-s3.html)
