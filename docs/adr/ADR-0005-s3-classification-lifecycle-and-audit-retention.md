# ADR-0005: S3 classification, lifecycle, deletion and audit retention

Status: Proposed

Date: 2026-09-11

## Context

WP-2.1 builds the DynamoDB and S3 adapters and the generic object-owning-context
pattern (reservation broker, exact part lease, quarantine, the FN-WRK-20..25
chain) that Media reuses in M7A, so every bucket it creates needs a class, a
lifecycle and a deletion rule recorded before the first byte lands.
`docs/aws-serverless/BILL_OF_MATERIALS.md` allocates S3-01..S3-09 with a shared
baseline (Block Public Access, ownership enforcement, explicit lifecycle,
TLS-only and KMS policy, deletion protection, environment and data-class tags)
and records the deliberate S3-09 telemetry exception under SEC-15.
`docs/aws-serverless/SECURITY_RELIABILITY_OPERATIONS.md` section 2 names four
handling classes and section 11 leaves domain audit and deployment evidence as
"Policy-defined", yet NFR-CMP-001 already requires a fifth class,
Tenant-confidential, that no package document defines; roadmap section 6 row 5
makes defining it the subject of this record.
`docs/aws-serverless/MEDIA_AND_DOCUMENT_STORAGE_ARCHITECTURE.md` sections 4 and 6
supply the first workload whose objects are tenant bytes rather than platform
bytes, with soft deletion, renditions, imports and reference-only versions.

Three settlements are recorded here rather than re-decided: scan-before-serve
with a per-context quarantine bucket (P-17, SEC-OBJ-001, roadmap REC-08), the
prohibition on returning any S3 capability to a reader (roadmap REC-09, risk
R-20), and the ban on TTL as the sole legal deletion or audit-retention
mechanism (NFR-DAT-006). ADR-0017 owns the tenant-owned storage read path and
the import-to-validate or reference-only rule, ADR-0016 owns tenant storage
credentials, ADR-0003 owns table retention and recovery tier per context,
ADR-0004 owns the integration-event payload rule, ADR-0013 owns tenant data
holdings, the erasure lanes and identities and the never-reuse tombstone, and
ADR-0019 leaves public delivery Deferred. None of them is reopened here.

## Decision

1. **Five classes, assigned per object, independent of scope.** Every object
   carries exactly one handling class — Public, Internal, Confidential,
   Restricted or Tenant-confidential (NFR-CMP-001) — and, separately, a
   `DataScope` that is `TenantScope(TenantId)` or an explicit `PlatformScope`
   (P-06). Class never implies scope and scope never implies class: a Public
   classification does not authorize sharing a tenant-owned object, and
   `PlatformScope` does not lower a class. A magic tenant such as `global`,
   `public`, `platform` or an empty value is a forbidden sentinel, not a scope.

2. **Tenant-confidential is Confidential handling plus enforced tenant
   isolation.** It covers tenant-supplied bytes and every platform-made
   derivative: uploaded media and documents, candidate and validated versions,
   renditions, extracts, imports, per-tenant exports and model evidence. It adds
   four obligations. (a) Keys are adapter-generated and tenant-leading,
   `tenant/<tenantId>/<context>/...`; no client-supplied string is a key
   component. (b) Registration before the copy exists is ADR-0013 clause 4 and
   is not reopened: every family — quarantine, staging, restore and export
   copies included — is a registered `TenantDataHolding` before the first write
   (P-10, TEN-007). This record adds only that each object family named above is
   such a family, so no S3 prefix may be created outside a registered holding.
   (c) The event-payload rule is ADR-0004 clause 11 and is not reopened: a Media
   event carries tenant ID, asset ID, version, content hash, MIME class, size
   and state, never storage keys, ETags, provider IDs or endpoints. This record
   adds only that the same values — object body, key, version ID, ETag, bucket
   name and endpoint — are equally forbidden in a log field, metric dimension or
   model prompt for every Tenant-confidential object, not only Media
   (NFR-OBS-001, NFR-OBS-003, P-23, P-25). (d) A cross-tenant read or copy is a
   release-blocking security incident, not a defect class (NFR-MED-003, P-08).

3. **Class, lifecycle and deletion per bucket.** S3-06 is the one inheriting
   case: it takes the highest class of whatever a restore or export run stages
   into it and never downgrades it, so a tenant export is Tenant-confidential.
   The numeric values below are recorded in advance of any measurement (P-04)
   and stay Proposed until the named gate accepts them.

   | Bucket | Class | Lifecycle and deletion |
   | --- | --- | --- |
   | S3-01 | Tenant-confidential | Versioned, KMS; `AbortIncompleteMultipartUpload` at 1 day (Proposed); noncurrent versions expire after the context's rollback window (Proposed 30 days); no current-version expiration by class default; deletion is soft in the ledger first and physical only through a registered erasure lane |
   | S3-02 | Restricted, metadata-only; the lane carries `SECURITY_NEGATIVE` safety evidence, which Security section 2 places in Restricted, and the opaque `TenantId` is non-PII (NFR-CMP-002) with no business body written, so the Restricted handling rule costs nothing here | Object Lock at creation, no expiration, no transition that could break retention, cross-Region copy per BAK-05; no delete or retention reduction by any role |
   | S3-03 | Public | Immutable static dashboard assets behind a private origin; superseded prefixes expire 30 days after the superseding release is promoted (Proposed); never a rollback identity — the rollback identity is the S3-05 artifact digest |
   | S3-04 | Restricted | Access and security logs at NFR-OBS-004 retention (14/30/90 days by environment) plus the selected archive period; expiration suspended while a legal hold is recorded |
   | S3-05 | Internal | Content-addressed, versioned, never overwritten; receipts kept at least 90 days and, in production, for the audit-retention period (NFR-OBS-008); deletion only after the promotion record it supports has expired |
   | S3-06 | Inherited maximum | Staged objects expire 7 days (Proposed) after the run that created them closes; restore role only; a tenant export is deleted on expiry, not archived |
   | S3-07 / S3-08 | Internal or Public, `PlatformScope`, separately permissioned from any pooled tenant-wildcard grant | Version-pinned; replica objects expire when superseded plus the freshness window; one writer across cells and no projection-role delete |
   | S3-09 | Tenant-confidential, unvalidated | Versioned, KMS, short bounded retention: candidates expire 7 days (Proposed), noncurrent versions 1 day, `AbortIncompleteMultipartUpload` 1 day; expiry is the durable cleanup for abandoned sessions and orphan parts |

4. **Object Lock only where evidence must survive the account that wrote it.**
   S3-02 is created with Object Lock and is the safety WORM store in the ORG-11
   recovery account; the `safety-evidence-writer-<SafetyLaneId>` role holds
   create and HEAD only, no role holds retention-reduction or governance-bypass
   authority, and a receipt cannot precede the locked object and the DATA-20
   advance. Object Lock is **not** applied to S3-01, S3-06 or S3-09: a locked
   tenant object would make the erasure obligation (NFR-CMP-003, TEN-007)
   unsatisfiable, and this record resolves that conflict in favour of
   erasability. A regulatory retention requirement on tenant objects is
   Conditional and needs its own bucket, data class, legal basis and written
   erasure-impact statement; it is never added to a pooled bucket in place.

5. **Audit retention is explicit, and expiration is never deletion evidence.**
   Domain audit and evidence exports are retained 30 days in development, 90
   days in staging and 365 days in production (Proposed; recorded in advance,
   confirmed at G0 with legal input by the data owner accountable for
   NFR-CMP-003 and NFR-DAT-006, and re-checked at G9). Safety-recovery evidence
   in S3-02 is retained for at least the production audit period and never less
   than the longest tenant lifecycle window. The never-reuse reservation, the
   tombstone and their exclusion from every deletion role are ADR-0013 clause 8;
   this record decides only their storage class and location: offboarding
   safety, erasure, cleanup and fact evidence is Restricted, metadata-only,
   written to S3-02 under clause 4, and carries no expiration until the
   independent absence proof of ADR-0013 clause 6 closes the holding. TTL and
   lifecycle expiration are convenience mechanisms and are never the sole legal
   deletion or audit-retention mechanism for any class (NFR-DAT-006; Security
   section 2); where a class carries a legal deletion or audit-retention
   obligation, a registered lane under clause 6 is the mechanism and expiration
   is at most a backstop.

6. **Deletion is a domain act executed by a registered lane.** The erasure
   mechanics for a versioned bucket — paginated live `ListObjectVersions` and
   `ListMultipartUploads` with scoped `DeleteObjectVersion`, an S3 Inventory
   that may seed work but is never terminal evidence, an unversioned
   `DeleteObject` that is not erasure, and the four separate export, erasure,
   cleanup and absence-verification identities — are ADR-0013 clauses 6 and 7
   and are not reopened here. This record adds only the storage-side obligation:
   delete markers and every derived family — renditions, extracts, imports and
   staged exports — are in scope of the ADR-0013 absence proof before the
   terminal manifest is signed.

7. **Scan-before-serve, restated as a storage rule.** Untrusted bytes land only
   in the context-owned S3-09 quarantine bucket. Nothing is served, rendered,
   extracted, previewed or handed to a business parser or model task from S3-09.
   Its only principals are the BOM S3-09 set: the FN-API-13 upload broker, the
   SEC-30 GuardDuty Malware Protection service role, which alone scans the
   candidate bytes, the FN-WRK-24 capability broker, which mints one very
   short-lived exact bucket/key/version capability for the `PER_TENANT` sandbox,
   the FN-WRK-22 promoter, which exact-copies one validated version to the
   validated prefix in S3-01 before the version pin, and the lifecycle role;
   never a business parser, model or read role. A candidate that reaches
   lifecycle
   expiry without a verdict is a non-serving terminal outcome, never a pass. The
   S3-09 telemetry exception (no server-access logging, no CloudTrail data-event
   selector) is deliberate and must be tested for drift under SEC-15.

8. **No S3 capability for platform-managed objects.** For any object this
   platform manages, a reader never receives a bucket name, key, version ID,
   listing or presigned GET. Authenticated reads go through
   `object-read-api-<context>`, which rechecks admission and returns a capped
   exact-version Range with a validated `Content-Type`, safe
   `Content-Disposition` and `nosniff`. Upload capabilities remain
   reservation-bound, exact-part and checksum-bound with the TTL recorded in
   NFR-SEC-009. Whether a narrow exception exists for tenant-**owned** objects is
   ADR-0017's decision, not this record's.

9. **Explicitly left open.** The S3-04 archive period beyond 90 days, and
   confirmation of the clause 5 retention values, belong to the data owner at G0
   with legal input. Per-tenant customer-managed keys (SEC-38) stay Conditional
   on a contractual requirement and a cost line. Per-context lifecycle values
   for S3-01 noncurrent versions may be tightened by the activating context's
   work package but never loosened without a superseding ADR.

## Consequences

### Positive

- WP-2.1 can write one lifecycle and one bucket-policy template per class
  instead of negotiating rules per context, and every later object-owning
  context activation inherits them.
- Erasability is protected in the S3 layer by construction: the only
  Object-Lock bucket holds metadata-only evidence, so no offboarding run can be
  blocked by an S3 lock this record applies. The remaining platform-applied
  immutability over tenant data is the BAK-02 production R0B Vault Lock
  retention, which BAK-04 and BAK-05 feed with real recovery points; reconciling
  that retention with the NFR-CMP-003 erasure obligation belongs to ADR-0010 and
  WP-2.7, not to this record.
- The quarantine bucket has a bounded, stated cost profile, and an abandoned
  multipart upload cannot accumulate silently.

### Negative and accepted risks

- Retention values in clauses 3 and 5 are hypotheses recorded before evidence;
  if the G0 legal review requires a longer production audit period, the S3-02
  Object Lock retention and the cost worksheet both move, and locked objects
  already written cannot be shortened.
- Forbidding Object Lock on tenant object buckets means a future regulated
  tenant needs a new bucket and data class, not a policy change in place.
- Keeping S3-09 out of server-access logging and CloudTrail data events removes
  a forensic source reviewers will ask for; the compensating evidence is
  GuardDuty results, management events, coarse request and error metrics and the
  fixed-field application audit.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| One bucket per tenant | Pool is the default isolation model; per-tenant buckets hit account limits, break the shared GuardDuty plan and prefix headroom, and move isolation from code to provisioning (P-08) |
| Object Lock on S3-01 and S3-09 for uniform immutability | Makes the NFR-CMP-003 erasure obligation unsatisfiable and would let a backup resurrect tenant data |
| Lifecycle expiration as the deletion mechanism for retention obligations | TTL and expiration are asynchronous and unproven; NFR-DAT-006 forbids either as the sole legal deletion or audit-retention mechanism |
| Short-TTL presigned GET for platform-managed reads | Reintroduces exactly what roadmap REC-09 removed and risk R-20 guards; clause 8 instead specifies a read adapter returning capped exact-version Ranges |
| Class inherited from the bucket rather than assigned per object | S3-06 stages several classes and S3-02 binds tenant identifiers; a bucket-level class would silently downgrade the strictest content |
| Enabling server-access logging on S3-09 for consistency | A compromised sandbox could persist capability or body fragments in URI, referrer, user-agent or failed-request metadata; SEC-15 records the exception |
| Serving a candidate that expires without a verdict | An expired or missing verdict is not a negative verdict; SEC-OBJ-001 requires an independent verdict before anything is served |

### Affected requirement, NFR and principle IDs

DATA-003, DATA-004, SEC-OBJ-001, SEC-003, TEN-006, TEN-007, OPS-002.
NFR-CMP-001, NFR-CMP-002, NFR-CMP-003, NFR-CMP-004, NFR-CMP-005, NFR-DAT-004,
NFR-DAT-006, NFR-DAT-007, NFR-SEC-009, NFR-CAP-005, NFR-MED-003, NFR-MED-004,
NFR-OBS-001, NFR-OBS-003, NFR-OBS-004, NFR-OBS-008, NFR-REC-008, NFR-TEN-003.
P-04, P-06, P-08, P-10, P-13, P-17, P-19, P-23, P-25, P-26, P-29, P-30.
BOM rows S3-01..S3-09, BAK-02, BAK-04, BAK-05, BAK-07, SEC-15, SEC-26, SEC-28,
SEC-30, SEC-32, FN-API-13, FN-API-14, FN-WRK-20..25, DATA-16, DATA-20, RB-16,
RB-21, plus the Media-delta rows SEC-38 and FN-WRK-33 named in
`docs/aws-serverless/MEDIA_AND_DOCUMENT_STORAGE_ARCHITECTURE.md` section 13.
Reconciliations REC-08, REC-09, REC-12, REC-13. Risks R-07, R-18, R-20.

### Enforcement

- **Fitness rule, WP-2.1 definition of done.** An S3 adapter may not accept a
  caller-supplied key, bucket or version; keys come from a generated-key
  constructor taking `DataScope` and the context, so a `TenantScope` key cannot
  be built without a `TenantId`. **Exists today:** `tools/archcheck` fails a
  build on a forbidden tenant sentinel literal, its `sentinel-tenant` rule
  covering `global`, `public`, `TENANT#platform`-shaped strings and hard-coded
  `tnt_` identifiers; a bare `platform` or empty literal is not among them.
  **To be added by the package that introduces the pattern:** the key-shape rule
  and the `DataScope`-parameter rule on object ports are not in `tools/archcheck`
  yet; they are WP-1.2 and WP-2.1 deliverables and belong in the definition of
  done of the package that first writes an object adapter (P-29).
- **Contract check.** A response or event schema carrying a bucket, key, version
  ID, ETag, endpoint or URL field for a platform-managed object must fail the
  contract gate; this is the machine form of clause 8 and roadmap REC-09. **No
  such check exists yet:** there is no `contracts/` tree, no `test-contract`
  target in the `Makefile` and no contract job in
  `.github/workflows/pr-verify.yml`, whose single `go-quality` job runs
  `make verify`. WP-1.3 builds the contract toolchain and G1 is the gate at
  which this becomes evidence.
- **IaC assertion.** Every bucket template must declare Block Public Access,
  ownership enforcement, an explicit lifecycle, TLS-only and KMS policies,
  deletion protection and environment and data-class tags; a bucket missing a
  data-class tag or a lifecycle rule must fail template review. S3-02 must
  additionally assert Object Lock at creation and the absence of any
  retention-reduction or governance-bypass permission. **No such assertion
  exists yet:** this repository holds no IaC template, stack or AWS account and
  `make build-arm64` reports no deployables. WP-1.5 lands the SAM baseline and
  WP-2.1 the bucket templates; G2 is the gate at which this becomes evidence.
- **Fixture family and drills.** **Exists today:**
  `internal/sharedkernel/tenanttest` supplies the Tenant A / Tenant B / Platform
  triple whose aggregate, idempotency, event and content-hash identifiers are
  deliberately identical, and `test/tenantisolation` runs it under
  `make test-tenant-isolation`. **To be added by the package that introduces the
  pattern:** the object fixtures that extend that triple with deliberately
  identical asset and version identifiers, so isolation is proven by scope
  alone, with negatives for cross-tenant read, copy and list, a quarantine read
  by a business role, a capability appearing in a response, and a verdict that
  is missing, late or expired; they are a WP-2.1 deliverable due at G2. The
  offboarding and tenant-selective restore drills (BAK-07) must enumerate
  versions and delete markers and run the independent absence verifier, and each
  object gate rerun must carry the S3-09 telemetry-exception drift test; no
  drill harness, absence verifier or drift test exists in this repository yet —
  they are WP-2.7 and WP-7.3A deliverables, first evidenced at G2 and re-run at
  G9.
- **Document-level check, runnable before any account exists.**
  `scripts/verify_artifacts.py` gains a rule asserting that every S3-nn row in
  `docs/aws-serverless/BILL_OF_MATERIALS.md` has exactly one class and one
  lifecycle-and-deletion entry in the clause 3 table of this record, and that no
  S3-nn row appears in one and not the other, so a bucket added to the bill of
  materials without a class here fails the build before any IaC exists. **No
  such rule exists yet:** `validate_adrs` in that script checks ADR naming,
  status vocabulary, template sections and the index row, not the clause 3
  table. It needs no AWS account and is a WP-0.4 deliverable due before G0,
  which matters because every other check in this section that binds clauses 3
  to 6 is deferred to G1, G2 or G9.
- **Repository check.** `python3 scripts/verify_artifacts.py` keeps this
  record's status, date, sections and index row honest (P-30), and the manifest
  is regenerated last in the change that lands this record.

### Ratified at

G0 ratifies this record as part of the ADR-0001..0015 disposition in evidence row
6 of `docs/gates/G0.md`; acceptance is the owner's act at the gate, and authoring
is not acceptance. The reviewers are those named in
`docs/aws-serverless/DEVELOPMENT_PLAN.md` section 3.3: the architecture owner for
the record, the security owner and platform owner for the KMS, bucket-policy and
Object Lock clauses, the tenant platform owner and security owner for the object
key and scope clauses with Tenant A / Tenant B / Platform fixtures, and, per the
"Publication, OAuth, erasure, placement, restore" row, the security owner, SRE
owner and product/domain owner for retention, deletion and restore, with the
data owner accountable for NFR-CMP-003 and NFR-DAT-006 confirming the clause 5
values at G0. G2 ratifies the lifecycle, quarantine and erasure behaviour in
evidence; G7A ratifies the Tenant-confidential class against Media; G9 ratifies
the retention and cost numbers this record records in advance.

## Related backlog items

WP-2.1 (needed by), WP-0.2, WP-0.3, WP-0.4, WP-2.3, WP-2.5A, WP-2.6, WP-2.7,
WP-7A.0, WP-7A.3, WP-7A.4, WP-7A.8, WP-7.3A; G0 evidence row 6 and gates G2,
G7A, G9; roadmap section 6 row 5; reconciliations REC-08, REC-09, REC-12,
REC-13; RAID risks R-07, R-18, R-20; ADR-0004 (the integration-event payload
rule cited in clause 2), ADR-0013 (tenant data holdings, the erasure lanes and
identities, and the never-reuse tombstone cited in clauses 2, 5 and 6),
ADR-0010 (the BAK-02 R0B Vault Lock retention over tenant data), and ADR-0003,
ADR-0016, ADR-0017 and ADR-0019 for the table retention, tenant storage
credentials, tenant-owned read path and public delivery this record does not
reopen.
