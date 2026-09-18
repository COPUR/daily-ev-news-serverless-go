# ADR-0010: One active writer, recovery safety evidence and the separate safety account

Status: Proposed

Date: 2026-09-11

## Context

Decision register row 10 in `docs/aws-serverless/IMPLEMENTATION_ROADMAP.md` section 6
names this record "One-active-writer R0A plus production R0B (ORG-11, backup, safety
receipts, SEC-33)" and makes WP-2.7 the first work package that cannot proceed without
it. The mechanism is largely settled and this record binds it rather than reopening it:
`docs/aws-serverless/SECURITY_RELIABILITY_OPERATIONS.md` section 14 holds the recovery
tiers and the restore procedure, `docs/aws-serverless/POOL_MULTI_TENANT_ARCHITECTURE.md`
holds the safety-receipt protocol, `ScopeAuthorityFence`, `TenantFence` and the epoch
condition checks, and `docs/aws-serverless/BILL_OF_MATERIALS.md` holds the ORG, S3-02,
DATA, Q, SEC, BAK and function rows they depend on. What exists nowhere is one authority
rule stating which numbers were recorded in advance, which tier may serve traffic, and
what is still open with a named closer.

The failure this record exists to prevent is not the outage. It is two writers during the
recovery from an outage, which is worse than the outage that triggered it: a second writer
admitted for minutes produces divergence across a pooled table, an off-account evidence
store and a provider account that no later reconciliation fully repairs (P-01,
NFR-DAT-001, RAID R-01). Every clause below is ordered so that the access-reducing or
authority-changing step happens after — never before — the evidence that proves it is
safe. NFR-REC-009 is `Decision pending` and blocks G0; on acceptance at G0 this record is
the named ADR that closes it for the production shape, in the same change that amends the
register row, and it marks the residue.

## Decision

This record applies to the proposed AWS target platform's production environments. The
Node.js/MongoDB platform remains the sole authority for a binding until its cohort passes a
signed cutover gate; a still-authoritative Node context implements the same Q-30/Q-31/SEC-32
barrier and the DATA-19-compatible pre-provider checkpoint through LEG-01/ART-17/ART-19 with
separately deployed producer and continuation identities, per Security section 14 (MIG-001,
RAID R-01).

1. **One active writer at every instant, for one scope, context and epoch.** The writer
   is named by `TenantAuthorityBinding` (tenant scope) or `PlatformAuthorityBinding`
   (`PlatformScope`, a distinct type, never a `global`, `public` or `platform` sentinel)
   plus its authority epoch. A pooled table may hold authoritative rows for one binding
   and shadow rows for another; physical co-location never changes authority phase. There
   is no dual-write mode, no "brief overlap", and no writer that exists because a fence
   could not be applied in time (P-01, P-08).
2. **Account topology.** Put the source authorities in ORG-06, the production workload
   account, and the safety evidence in ORG-11 — a separate recovery-safety/evidence account
   in a selected recovery Region distinct from the primary, under its own recovery OU and
   SCP. ORG-11 hosts nothing but the Q-30/FN-WRK-26 lanes, DATA-20, the S3-02
   safety-recovery prefix, SEC-32 and the R0B vault and copies; no other workload may be
   added to it without amending this record. Source workloads may enqueue an exact intent
   and nothing else: no administer, read, delete or `kms:Sign` authority crosses into
   ORG-11, and the recovery-audit role that reads back is read-only. The security and
   log-archive account does not host this workload. Both ORG-06 and ORG-11 remain
   allowlisted members of the ORG-01 organization; organization drift fails closed (SEC-001).
3. **Split recovery into two tiers with different mechanisms and different rights.** Use
   R0A when the source account and Region are available: restore through PITR plus
   bidirectional source/lane reconciliation, and serve once its checks pass. Use R0B when
   the source account or Region is unavailable or a deletion is hostile: restore from hourly
   ORG-11 snapshots, exports and Vault Lock copies, and hold the tier **data-only by
   default** — every serving route stays disabled until clause 9's identity proof, the
   safety tail and provider reconciliation pass. A source-Region-only copy never satisfies
   R0B.
4. **The numbers are recorded here, in advance, and stay Proposed.** R0A: logical-corruption
   RPO ≤5 minutes, RTO ≤4 hours. R0B: off-account completed-recovery-point age ≤4 hours,
   RTO ≤8 hours, serving RTO unset. These are the NFR-REC-001/002 values written down
   before the drill that measures them (P-04); they are proposals, not AWS service
   guarantees, and WP-2.7 then WP-9.3 confirm or replace them at representative volume.
   Because AWS Backup turns continuous recovery into snapshots no more frequent than
   hourly and export windows are at least 15 minutes, a missed objective is recorded with
   its fallback rather than reinterpreted.
5. **Immutable intent record first, monotonic index second, signature third, receipt
   last.** Each protected intent — the closed set `TENANT_BOOTSTRAP`,
   `HOLDING_REGISTRATION`, `LIFECYCLE_START_FENCE`, `SECURITY_NEGATIVE`, `EXTERNAL_EFFECT`,
   `PLACEMENT_START_FENCE`, `ERASURE_START_FENCE`, `ERASURE_TERMINAL_INTENT` — becomes a
   deterministic S3-02 Object-Lock object, then a monotonic DATA-20 entry, then a SEC-32
   signature over the canonical `SafetyLaneId` and the full
   `(intentClass, sourceContext, sourceAction, laneVersion)` tuple, and only then a
   RES-TEN-002 receipt on the matching Q-31. No role holds retention reduction or
   governance bypass on S3-02. A receipt that exists without a provable source commit is
   applied conservatively (a bootstrap ID stays reserved, an OAuth intent requires a new
   ceremony); no receipt means the source was forbidden to progress.
6. **Every transition that reduces access waits for a signed receipt from the separate
   account.** Fence, suspension, entitlement reduction, placement activation, erasure and
   every non-idempotent external effect are access-reducing or irreversible and are
   receipt-gated (P-10, P-21, NFR-REC-008); tenant storage connection revoke and hard
   delete are receipt-gated on the same rule by ADR-0016 clause 6, which owns that scope.
   Safety-path outage — Q-30, S3-02, DATA-20 or SEC-32 — stops the protected source
   action; it never degrades to an ungated write. An HTTP-origin action commits source
   pending state plus a metadata-only DATA-21 safety-intent outbox item in one
   same-account, same-Region transaction and returns `202`; the API holds no Q-30
   permission, and only its exact FN-EVT-10 dispatcher or FN-EVT-11 overdue reconciler
   sends the lane. Intent producer and receipt continuation are separate deployables with
   separate roles and event-source mappings; shared package code does not satisfy that
   boundary. Delivery is at least once with idempotent effects, so redelivery closes the
   pre-commit crash and the post-commit duplicate is a no-op.
7. **Fence before enabling any replacement.** The restore order is: open the incident and
   freeze affected writers; block ingress, disable event-source mappings, schedules and
   state-machine starts, set the relevant reserved concurrency to zero, apply the approved
   IAM and SCP deny; record and verify a new signed authority epoch; only then restore to
   isolated names and rehydrate from reviewed IaC with mappings `Enabled: false`. If the
   former writer cannot be *proven* fenced, the RTO is extended; a second writer is not
   activated (NFR-REC-007, P-18).
8. **Rollback fences the new writer before re-enabling the old one.** The symmetric rule is
   the one that is normally forgotten, and the rollback direction is where split brain is
   actually created, because the old writer's configuration still exists and is trivially
   re-enabled. Rollback therefore repeats clause 7 with the roles exchanged and advances the
   authority epoch again; an epoch is never reused or decremented. A safety-contract change
   deploys ORG-11 first, and the old lane stays until its pending inventory drains and every
   retention window expires, so a rolled-back binary still finds the lane it was built
   against (ADR-0014 clause 4; P-28, NFR-DAT-005).
9. **SEC-33 is one identity disaster-recovery profile per production environment with two
   separately tested branches.** Same-account Region loss may select Cognito user-pool
   multi-Region replication, Conditional on an eligibility preflight (feature plan,
   multi-Region KMS key, issuer and routing, selected Regions) and on the recovery stack
   pinning the secondary pre-token-generation trigger ARN, version, alias and IAM and
   recreating the Region-specific WAF, log-export, email/SMS and tag controls; drift blocks
   routing. Account loss selects the deny-by-default re-enrollment and account-linking
   ceremony, whose immutable old-subject-to-new-subject evidence is independently retained
   and human- and audit-verified; subject equality is never inferred from a mutable claim.
   An external identity authority remains Deferred and needs its own ADR. Tenant-bound
   human and M2M business tokens carry the current logical `RecoveryAuthEpoch` in the exact
   claim `recovery_auth_epoch`; bootstrap tokens carry `ActorContext`, the exact bootstrap
   client and class and the environment/issuer `IdentityRecoveryGeneration` in the exact
   claim `identity_recovery_generation`, never a tenant claim, and that generation is
   incremented before bootstrap routing. Every token issued before recovery fails
   admission. Until the selected branch proves issuer, subject linkage, M2M credentials and
   passkey/MFA recovery, the restored plane is quarantine recovery, not serving recovery.
10. **Recovery re-entry is evidence-first and the epoch advance is itself receipted.**
    Through the read-only ORG-11 recovery-audit role, load DATA-20, enumerate and
    hash/retention-check the S3-02 versions, verify the SEC-32 receipts, then reconcile every
    activated DATA-21, DATA-22 and DATA-23 lane bidirectionally against its source before
    FN-EVT-10/11/13..16 or FN-WRK-30 is enabled; any orphan, gap, sibling-lane record or
    mismatch quarantines and is never dispatched. The recovery interval is enumerated from
    the independently retained DATA-19 checkpoints; an intent whose window intersects the gap
    is marked `uncertain` and reconciled against provider evidence, and a restored `pending`
    row never authorizes replaying a create. The next `RecoveryAuthEpoch` is persisted
    pending, sent by FN-OPS-03A through Q-27 and Q-30, and claimed by the separately deployed
    FN-OPS-03B, which may invoke only FN-WRK-29's recovery-epoch alias; FN-WRK-29 remains the
    sole raw writer of protected DATA-11 AUTH, DATA-16 ERASURE and DATA-18 SECJOURNAL state.

Left open deliberately, with its closer: the confirmed RPO/RTO values per tier, which WP-2.7
and WP-9.3 replace after drills at representative volume; whether the ORG-11 Region uses the
native AWS Backup copy path or the approved native-export/import fallback, which WP-0.4's
architecture decision selects on recorded eligibility criteria and the WP-1.4 BAK-04 bootstrap
preflight confirms against the landed accounts at G1; the Q-30 lane inventory beyond the
initial tenant-control and Publishing lanes, which each owning work package adds with its own
`HOLDING_REGISTRATION`; and the DATA-23 bootstrap-lane question G0 evidence row 6 carries. The
handoff and receipt lifecycle contract belongs to ADR-0014, pool isolation and epochs to
ADR-0012, lifecycle and placement to ADR-0013. Clauses 1, 5, 6 and 8 restate their rules only
where this record's evidence order depends on them, vary none of them, and defer to the owning
record on any difference.

## Consequences

### Positive

- WP-2.7 can start: the tier split, the account topology, the receipt order, the fence
  order and the identity branches are fixed, and the numbers exist before the drill.
- Split brain has a single named prevention at both ends of a change — forward activation
  and rollback — instead of a forward-only rule that quietly permits the reverse.
- The evidence that decides whether recovery may serve lives in an account the source
  account cannot administer, read, delete or sign into, so a hostile deletion in ORG-06
  cannot erase the record of what it destroyed.
- R0B being data-only by default turns "can we serve yet?" from a judgement call under
  incident pressure into a checklist with a signature, and on acceptance at G0 this record
  is the named ADR that lets NFR-REC-009 move off `Decision pending` for the production
  shape — in the same change that amends the register row — without pretending the drills
  have run.

### Negative and accepted risks

- Recovery is slower by design. Loading DATA-20, hashing S3-02 versions and reconciling
  three lane families in both directions before any dispatcher is enabled consumes RTO, and
  the ≤8 hour R0B proposal must absorb it.
- ORG-11 is a standing cost and an operational surface (a second Region, a second OU, vault
  and bucket guards, budgets) that produces no customer-visible value until the day it does.
- A safety-path outage is a source outage: protected actions fail closed and tenants see
  `202`-then-stalled lifecycle work. This is accepted as preferable to an unrecorded access
  reduction.
- The deny-by-default re-enrollment ceremony for account loss is slow and support-heavy and
  sharpens RAID R-10; it is chosen because it depends on no authority the platform does not
  already control.
- Per-table recovery points are not atomic, so every restore has skew; bidirectional
  reconciliation is mandatory rather than a fast path, and both directions must be drilled.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| Active/active authority across two Regions | Creates two writers by construction and contradicts P-01 and NFR-DAT-001; BAK-05 is explicit that cross-Region copy is never active/active authority |
| Keep the safety evidence in the workload account ORG-06 | The account most likely to be compromised or deleted would hold the only proof of what it did; an off-account precommit is the entire point |
| Put the safety evidence in the existing security/log-archive account | That account's mandate is aggregation and retention, not hosting an application write path with a signing key; the BOM explicitly excludes it |
| One generic safety receipt router across lanes | Body-asserted class or action would select authority; the naming guardrails forbid a generic receipt router and require the queue ARN plus deployed lane manifest to select producer, schema and continuation before parsing |
| Enable the replacement writer first and fence the old one after | This is the exact split-brain window the record exists to close, and it is the tempting order under incident pressure |
| Assign an R0B serving RTO now and prove identity later | A serving objective without a proven issuer, subject linkage and stale-token denial is a number that cannot be met; the value stays unset until the SEC-33 branch passes |
| Replicate the authority tables continuously instead of copying them | Multi-active replication is last-writer-wins and is two writers under another name; it moves the authority question into infrastructure, where no epoch or fence can answer it |

### Affected requirement, NFR and principle IDs

DR-001, SEC-001, SEC-003, TEN-007, TEN-010, DATA-001, EVT-004, OPS-001, OPS-002,
SEC-PUB-001, MIG-001; NFR-DAT-001, NFR-DAT-002, NFR-DAT-003, NFR-DAT-005, NFR-REC-001,
NFR-REC-002, NFR-REC-006, NFR-REC-007, NFR-REC-008, NFR-REC-009, NFR-SEC-003, NFR-CMP-003;
P-01, P-03, P-04, P-05, P-06, P-10, P-15, P-18, P-19, P-21, P-28, P-29. BOM: ORG-01, ORG-06,
ORG-11, S3-02, DATA-11, DATA-16, DATA-18, DATA-19, DATA-20, DATA-21, DATA-22, DATA-23,
Q-27, Q-30, Q-31, SEC-32, SEC-33, BAK-02, BAK-04, BAK-05, BAK-07, EDGE-08, EDGE-12,
FN-EVT-10, FN-EVT-11, FN-EVT-13..16, FN-WRK-26, FN-WRK-27, FN-WRK-29, FN-WRK-30,
FN-OPS-03A, FN-OPS-03B, ART-17, ART-19, ART-20, RB-21, RB-22, LEG-01.

### Enforcement

- **To be added by WP-2.7.** ART-19 safety-recovery intent/receipt fixtures: golden
  `SafetyLaneId` derivation from the length-prefixed tuple, and collision, cross-action
  and lane-version substitution vectors that must fail. **They do not exist yet**:
  ART-19 is a Bill-of-Materials artefact row, and the repository holds no
  `SafetyLaneId`, lane manifest or safety-path package for a fixture to bind to. They
  are WP-2.7 (backup/recovery, DATA-21 safety path) acceptance evidence at G2.
- **To be added by WP-2.7.** Crash injection at every edge of the protected path —
  source transaction, stream, send, object create, index advance, sign, receipt,
  continuation, commit — proving no protected action proceeds without its receipt
  (NFR-REC-008). **No such harness exists yet**: the `test/fault` tree named in
  `docs/aws-serverless/DEVELOPMENT_PLAN.md` section 5 is not in the repository and the
  `Makefile` has no fault or harness target. The family is WP-2.7 evidence at G2 and is
  re-run at G6.
- **Exists today, in part.** `internal/sharedkernel/tenanttest` supplies the paired
  Tenant A / Tenant B / `PlatformScope` fixtures, whose admission decisions already
  carry `AuthorityEpoch`, `PlacementEpoch` and `RecoveryAuthEpoch`, and
  `test/tenantisolation` runs them under `make test-tenant-isolation` and `make verify`
  with no cloud credential; today they prove that the paired scopes stay distinct, that
  `PlatformScope` is not a tenant, and that an admission decision for another tenant
  cannot build a `TenantContext`. The authority-binding cases — a write at a stale
  `authorityEpoch`, `tenantEpoch` or `placementEpoch` rejected by the condition check,
  and a second writer for the same binding unable to commit — **do not exist yet**,
  there being no repository port, table or conditional write in the repository; they are
  WP-2.7 deliverables and G2 evidence.
- **No IAM negatives exist yet**, and clauses 2, 5 and 6 depend on them. Policy
  simulation plus real temporary-credential negatives (P-19) must prove that the source
  role cannot administer, read, delete or reduce retention on S3-02, cannot write
  DATA-20 and cannot call `kms:Sign` on SEC-32; that the ORG-11 audit session is
  read-only; and that an intent producer cannot consume its own Q-31 and a continuation
  cannot create or send a Q-30 intent. This repository holds no IaC template, stack, AWS
  account, OU or execution role, and `make build-arm64` reports no deployables. WP-1.4
  lands the accounts and the separately protected ORG-11 recovery-safety roles and
  WP-1.5 the SAM baseline at G1; the lane roles themselves arrive with WP-2.7 and G2
  accepts their negatives.
- **To be added by the package that introduces the pattern.** A `tools/archcheck` rule
  that no single deployable both produces a Q-30 intent and consumes a Q-31 receipt, and
  a rule that only the broker package writes protected DATA-11 AUTH, DATA-16 and DATA-18
  state. **Neither exists yet**: `archcheck` today fires `parse`, `layer`,
  `package-name`, `cgo`, `forbidden-dependency`, `transport-in-core`,
  `one-context-per-deployable`, `sentinel-tenant`, `test-helper-in-production`,
  `kernel-imports`, `platform-imports`, `third-party-in-core`, `dependency-admission`,
  `dependency-usage` and the three configured `boundary` prohibitions in
  `tools/config/architecture-boundaries.json`, none of which names a queue, a lane or a
  table. They are WP-2.7 deliverables and G2 evidence, and ship with a repository
  self-test as the existing rules do.
- **Exists today.** The sentinel half of clause 1 is machine-checked: `tools/archcheck`
  fails a build on a forbidden tenant sentinel literal — its `sentinel-tenant` rule
  matches `global`, `public`, `TENANT#global|public|platform`-shaped and `tnt_`-shaped
  string literals — so a `PlatformScope` writer cannot be named by a sentinel, and
  `tools/repocheck`'s hygiene scan fails a hard-coded `tnt_` tenant identifier in
  production Go code. `make verify-fast` and `make verify` run both. `repocheck` runs
  exactly five checks — branch naming, hygiene, committed compiled binaries, non-text content and
  dependency admission — and none of them reads a lane, receipt, recovery or
  backup artefact.
- **No preflight exists yet.** The BAK-04 bootstrap preflight must assert
  same-organization membership, AWS Backup trusted and cross-account access,
  `ResourceTypeOptInPreference.DynamoDB` and `ResourceTypeManagementPreference.DynamoDB`
  true in every source and destination Region, CMK and vault policies, and a completed
  ORG-06 to ORG-11 destination copy and restore; drift must fail closed and the
  environment must then fall back to the approved export/import path, which may not
  claim BAK-04 snapshot recovery. This repository holds no AWS organization, account,
  vault or preflight script. WP-0.4's architecture decision selects the copy path on
  recorded eligibility criteria; WP-1.4 lands the accounts and the AWS Organizations and
  Backup trusted access at G1 and its BAK-04 bootstrap preflight confirms that selection
  against the landed accounts; WP-2.7 proves the destination copy and restore at G2.
- **To be added by WP-2.7 and WP-9.3.** The drills: both split-recovery skew directions
  per origin class, stream-wake loss, a tenant-selective quarantine restore with TTL and
  dispatchers disabled, an account/Region-loss drill that keeps traffic disabled
  throughout, and a rollback rehearsal exercising clause 8's fence order. **No drill
  harness, runbook artefact or SLO instrumentation exists in this repository yet**:
  SLO-REC-01 is defined as a row in the Security section 10 SLO catalogue and cited by
  NFR-REC-006's measurement, and RB-21, RB-22 and ART-20 are Bill-of-Materials rows naming
  what those packages must produce — the drill-success objective, the ordered restore and
  rollback runbooks, and the SEC-33 parity evidence — not files on disk. They are WP-2.7
  evidence at G2 and WP-9.3 evidence at G9.
- **Exists today.** `python3 scripts/verify_artifacts.py`, run by the `docs-verify`
  target inside `make verify`, keeps this record's status, date, sections and index row
  honest (P-30), and `pr-verify`'s single `go-quality` job runs `make verify` on every
  pull request, without cloud credentials (P-32). What `make verify` carries for this
  record today is the `sentinel-tenant` and hygiene rules and the tenanttest triple
  above; every other family named here arrives with its own work package.

### Ratified at

G0 ratifies the account topology, the R0A/R0B split, the recorded threshold values and the
SEC-33 profile selection; nothing here is Accepted before that. G2 ratifies the receipt,
crash, replay, alarm and tenant-selective restore evidence; G8 ratifies exactly one writer,
the authority and placement epochs and the rehearsed rollback per cohort; G9 ratifies the
drills, the ORG-11 safety tail and the identity disaster-recovery outcome. Reviewers per
`docs/aws-serverless/DEVELOPMENT_PLAN.md` section 3.3: the security owner, SRE owner and
product/domain owner for the irreversible-effect rows (restore, placement, erasure) with
receipt-before-effect and crash-window fixtures; the security owner and platform owner for
the IAM, KMS and identity clauses; the SRE owner and platform owner for the IaC, rollback and
promotion clauses with change-set, drift and rollback evidence; the architecture owner for the
record itself.

## Related backlog items

WP-2.7 (the work package this record unblocks), WP-9.3, WP-0.4 (the R0A/R0B and
backup-eligibility decisions and the cost worksheet), WP-1.4, WP-2.1, WP-2.2, WP-2.3,
WP-2.5A; G0 evidence row 6 and the open DATA-23 bootstrap-lane question it carries; RAID
R-01, R-08, R-09, R-10, R-18; runbooks RB-21 and RB-22; ADR-0003 (recovery tier per table,
quarantine restore), ADR-0004 (outbox, inbox and replay across a rollback window),
ADR-0005 (S3-02 Object Lock and audit retention), ADR-0006 (token classes and recovery
claims, which delegates SEC-33 here), ADR-0008 (ORG-11 deployed first in a safety-contract
change, and rollback), ADR-0014 (the handoff and receipt lifecycle contract, which owns
the lane-version retirement rule clause 8 restates), ADR-0016 (tenant storage connection
revoke and hard delete on the same receipt gate), ADR-0021 (Proposed status of code
written under the pre-G0 exception).
