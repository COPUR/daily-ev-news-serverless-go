# ADR-0014: HTTP safety handoff and receipt lifecycle

Status: Proposed

Date: 2026-09-11

## Context

Decision register row 14 in `docs/aws-serverless/IMPLEMENTATION_ROADMAP.md` section 6
names this record "HTTP safety handoff and receipt lifecycle (DATA-21, SafetyLaneId
Q-30/31)" and makes WP-2.2 the first work package that cannot proceed without it. The
mechanism is settled but scattered: `docs/aws-serverless/POOL_MULTI_TENANT_ARCHITECTURE.md`
holds the precommit protocol, the Recovery Safety Evidence context and the FIFO grouping
rule; `docs/aws-serverless/SECURITY_RELIABILITY_OPERATIONS.md` section 14 holds the closed
intent-class set and the conservative-recovery rule;
`docs/aws-serverless/BILL_OF_MATERIALS.md` holds DATA-19/20/21, Q-30/31, S3-02, SEC-32,
FN-API-04/09, FN-EVT-10/11, FN-WRK-26/27/28 and ART-19;
`docs/aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` holds CMD-TEN-021 and
RES-TEN-002; `docs/NAMING_AND_GUARDRAILS.md` holds the `SafetyLaneId` derivation. ADR-0010
clause 5 fixes the evidence order inside the recovery account and clause 6 fixes what the
HTTP boundary may hold; ADR-0013 clause 3 fixes the A/B identity split. What exists nowhere
is the end-to-end four-step chain as one ordered rule binding those records together per
`SafetyLaneId`, and the uniqueness key that makes a second attempt a condition failure
rather than a second effect. ADR-0016 clause 6 already depends on this record by name for
"the DATA-21 direct-negative safety handoff pattern", and NFR-REC-008 cites this record as
its source.

The failure this record prevents is not a lost message. It is a second irreversible effect —
a duplicate post, a second token exchange, an access reduction applied twice or silently
regressed — which no compensating action retracts. State uncertain is therefore an outcome
reconciled against provider evidence, not a condition a retry resolves (NFR-SEC-013, RAID
R-04). Because the damage cannot be undone afterwards, every protection here is preventive
and ordered: the evidence is durable in a separate account before the effect, or the effect
does not happen.

## Decision

1. **Scope.** This record governs HTTP-origin safety handoff: a request arriving at the
   Regional API Gateway REST API with AWS WAF whose accepted action is safety-critical and
   therefore commits into a DATA-21 lane. For durable SQS-origin controller work
   (FN-WRK-11A, FN-WRK-13A, FN-WRK-15A, FN-WRK-18A, FN-OPS-03A), steps 2(a) and 2(b) are
   replaced by that record's own rule — send failure fails the invocation before
   acknowledgement so the original command redelivers with the same stable intent ID, per
   ADR-0010 and ADR-0013, unchanged here — while steps 2(c) and 2(d), clause 3's identity
   split and clause 6's uniqueness key apply to those lanes unchanged. The target is the
   proposed AWS platform; the Node.js/MongoDB platform remains the sole authority until its
   cohort passes cutover, and its LEG-01 adapter pairs follow clause 3's identity split.
2. **The chain has four steps in one order; no step may be reordered, merged or skipped.**
   (a) One same-account, same-Region `TransactWriteItems` commits the source pending state
   and exactly one metadata-only DATA-21 item, and the API returns `202` with a status
   resource (NFR-AVL-008). (b) The exact FN-EVT-10 dispatcher on that one DATA-21 stream, or
   the exact FN-EVT-11 scheduled reconciler on that one bounded overdue GSI, sends canonical
   CMD-TEN-021 to one fixed Q-30 ARN and conditionally records delivery. (c) FN-WRK-26 in
   ORG-11's selected recovery Region conditionally creates the deterministic S3-02
   Object-Lock object, conditionally advances the monotonic DATA-20 index, signs RES-TEN-002
   with SEC-32 and sends only its matching Q-31. (d) The one named continuation for that lane
   — FN-WRK-27 for tenant-control actions, FN-WRK-28 for Publishing OAuth, FN-WRK-11B,
   FN-WRK-13B, FN-WRK-15B, FN-WRK-18B or FN-OPS-03B for their own classes — verifies and
   condition-checks locally, then commits its claim and checkpoint **before** any provider
   call, access reduction, new tenant holding, destructive erasure or terminal completion.
3. **What each identity may hold.** Per `SafetyLaneId`, authority is partitioned as follows
   and no deployable may hold two partitions. The API role (FN-API-04, FN-API-09) holds no
   Q-30, provider or decrypt authority (ADR-0010 clause 6), so a receipt or dispatch outage
   means no provider call rather than a synchronous wait. FN-EVT-10/11 hold no source table
   or stream, no decrypt, no EventBridge, no alternate Q-30 and no transition authority.
   FN-WRK-26 holds no source, business, provider or delete authority and no retention
   reduction on S3-02. The continuation holds no Q-30 send, no sibling or cross-action lane
   and no raw protected write. The producer/continuation identity split is ADR-0010 clause 6
   and ADR-0013 clause 3 and is not reopened; this record adds only that the split is per
   `SafetyLaneId`, so no deployable both produces a Q-30 intent and consumes the matching
   Q-31 receipt for the same lane.
4. **One lane, one of everything.** The canonical `SafetyLaneId` is `sln-` plus lowercase
   unpadded Base32 of the first 20 bytes of SHA-256 over the canonical length-prefixed
   `(intentClass, sourceContext, sourceAction, laneVersion)` tuple. One tuple binds one
   DATA-21 table, stream and overdue GSI, one FN-EVT-10, one FN-EVT-11, one Q-30, one
   `safety-evidence-writer-<SafetyLaneId>` role, one Q-31 and one continuation role and
   mapping. `intentClass` is the closed set `TENANT_BOOTSTRAP`, `HOLDING_REGISTRATION`,
   `LIFECYCLE_START_FENCE`, `SECURITY_NEGATIVE`, `EXTERNAL_EFFECT`, `PLACEMENT_START_FENCE`,
   `ERASURE_START_FENCE`, `ERASURE_TERMINAL_INTENT`. A generic receipt router, a
   context-only lane name and a mixed-class queue are forbidden. A lane-version change is
   additive: the new tuple derives a new `SafetyLaneId` and therefore new physical
   resources, the ORG-11 side of the change lands first, and the old lane stays until its
   pending inventory drains and retention expires, so a rolled-back binary still finds the
   lane it was built against (P-28, NFR-DAT-005, RAID R-08).
5. **The intent carries no content and no credential.** A DATA-21 item holds only the
   canonical CMD-TEN-021 fields and hashes, the stable message/intent ID, the prospective or
   authoritative identity, the source/action/queue-binding version and state/attempt/time.
   It never holds a token, authorization code, content body, business payload, object key or
   endpoint (P-20). Authority is selected before parsing: the immutable queue ARN plus the
   deployed ART-19 lane manifest fix producer, action and schema, and a self-asserted class,
   context or action field in the body must match but can never grant authority.
6. **The uniqueness key: a second attempt is a condition failure, not a second effect.**
   Two identities carry that weight. (a) The stable intent/message ID is chosen once inside
   the clause 2(a) transaction and reused verbatim by both FN-EVT-10 and FN-EVT-11, which
   makes Q-30 deduplication, the deterministic S3-02 key and the conditional DATA-20 advance
   converge: a redelivery reproduces the same evidence, and a crash-retry that produces
   different valid signature bytes over an identical unsigned payload is idempotent while a
   changed unsigned field conflicts. (b) For an irreversible provider effect the
   continuation condition-claims the exact next monotonic per-connection safety sequence and
   atomically appends the sequence-conditioned DATA-19 checkpoint in the same transaction,
   before the single provider call. A duplicate or late attempt fails that condition check
   and writes nothing. Provider-SDK create retries are disabled; a timeout yields `uncertain`
   and reconciliation against provider evidence, never a blind retry (NFR-SEC-013).
7. **Per-connection ordering is claimed, never assumed.** The FIFO group is `pub_` plus
   uppercase Base32 SHA-256 over the canonical length-prefixed
   `(TenantId, channel, publisherConnectionId)` tuple, identical on Q-10 and on the distinct
   X-delivery, OAuth-exchange and OAuth-refresh Q-30/Q-31 FIFO lanes; raw concatenation is
   never accepted. Separate FIFO lanes cannot order one another, so clause 6(b)'s sequence
   claim — not the queue — is the ordering authority, and an early receipt is retried without
   advancing state. A FIFO handler stops at the first failed record in a group and returns
   that record plus every later unprocessed record. Every other lane is Standard unless the
   owning work package records an ordering proof for it. No tenant receives a global
   ordering lock (P-09).
8. **The direct-negative pattern.** An HTTP request that reduces access in one stage — a
   membership, grant or entitlement reduction, and by ADR-0016 clause 6 a tenant storage
   connection revoke or credential hard delete — atomically commits pending ORCH state plus a
   `SECURITY_NEGATIVE` DATA-21 intent and returns `202`; only the exact receipt continuation
   may invoke the immutable reduction alias, and FN-WRK-29 alone publishes the protected
   reduced state and the DATA-18 journal entry. One-scope increases — adds, grants,
   entitlement increases, lifecycle reactivation — are not direct negatives: they are
   single-scope conditional transactions through their own monotonic-increase FN-WRK-29
   alias after current lifecycle, fence, epoch and readiness checks, and may answer `200`
   (ADR-0013 clause 2). The direct negative never substitutes for a two-stage flow:
   lifecycle, placement and erasure keep their separate start-fence receipt and final
   negative receipt per ADR-0013.
9. **Bootstrap activation is the last receipt-bound registration transaction.**
   `TENANT_BOOTSTRAP` is the sole `PlatformScope` class — a distinct type, never a `global`,
   `public`, `platform` or empty sentinel — and binds the server-generated prospective ID,
   the request version and hash, the source-control-plane authority epoch and the complete
   bounded initial DATA-11/16/18 plus approved tenant-control DATA-21 lane holding IDs,
   versions and hash. Bootstrap activation follows ADR-0013 clause 5 unchanged; this record
   adds only that each initial holding registration travels its own DATA-21 lane and that
   `TENANT_BOOTSTRAP` is the sole `PlatformScope` lane class. Every later context or action
   DATA-21 lane stays
   disabled until it obtains `HOLDING_REGISTRATION` through an already registered
   tenant-control lane.
10. **Failure is closed, and the freshness objective is recorded now.** Unavailability of
    any link — DATA-21 stream, FN-EVT-10/11, Q-30, S3-02, DATA-20, SEC-32 or Q-31 — leaves
    the source action pending and the tenant or connection fenced; there is no ungated
    fallback and no operator override that performs the effect without its receipt
    (NFR-REC-008, RB-21). Delivery is at least once with idempotent effects: redelivery
    closes the pre-commit crash and the post-commit duplicate is a no-op. The pending-intent
    age objective for every DATA-21 lane is NFR-AVL-005's recorded p95 pending age under
    60 seconds and oldest pending under 5 minutes, adopted here in advance of the WP-2.2
    measurement (P-04); NFR-AVL-005 itself is `Stated`, and this record's extension of its
    value to every DATA-21 lane is Proposed until G0 records it and the G2 drill confirms or
    replaces it; a lane that needs a tighter objective records its number in its own work
    package before its drill.
11. **Retention and offboarding of a lane.** A DATA-21 item is removable only after Q-30
    delivery, the Q-31 source commit and approved policy retention. Every tenant-scoped lane
    is a registered `TenantDataHolding` with a tenant-leading inventory that distinguishes
    pending, delivered, locally claimed or committed, terminal and retained items, and a
    participant worker cannot delete pending work or current safety evidence. The per-class
    retention windows themselves are left open and are closed by ADR-0003 for the DATA-21
    items, ADR-0005 for the S3-02 evidence, and WP-2.2.
12. **Left open, with named closers.** The approved lane inventory for first production —
    WP-2.2 for tenant-control lanes, WP-6.2–6.5 for the Publishing X and OAuth lanes, gated
    by the ORG-11 account, Region, policy and holding gate before the first protected action;
    whether any non-Publishing lane needs FIFO under clause 7; the DATA-23 bootstrap-lane
    question carried by G0 evidence row 6, adjacent to clause 9 and not decided here; and the
    LEG-01/ART-17 cutover, until which a Node context's access-reducing transitions and
    non-idempotent provider effects stay disabled or non-serving.

## Consequences

### Positive

- One document now states the order, so a reviewer can reject a design by pointing at a
  clause instead of reassembling the rule from five package documents.
- The `202`-plus-status contract keeps the safety path off the request path: the API never
  waits on Q-31, a provider or a scan (NFR-AVL-008).
- Loss of the source account or Region cannot hide a safety-negative tail, because the
  evidence is already in ORG-11 before the effect and hourly copies never have to prove it.
- The producer/continuation identity split makes lane impersonation a real IAM negative that
  a fixture can assert with temporary credentials, not a code-review convention.

### Negative and accepted risks

- Every safety-critical HTTP action becomes asynchronous and cross-account. Clients must
  poll or subscribe to a status resource, and the user-visible completion time now includes
  a stream wake, a queue hop, an Object-Lock write and a signature.
- Resource count grows with the lane inventory: one tuple costs a table, a stream, a GSI,
  four functions (FN-EVT-10, FN-EVT-11, FN-WRK-26 and the named continuation), two queues
  and four execution roles across two accounts, and a lane-version change doubles that set
  for the retention window (NFR-CST-002 discipline applies).
- A safety-path outage stops protected actions outright, trading availability for no access
  regression, resurrection or duplicate effect.
- The per-connection sequence claim serializes one connection's irreversible effects; a stuck
  claim blocks that connection until it is reconciled, and the stop-at-first-failure rule
  holds the remainder of that FIFO group behind it.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| Let the API send Q-30 directly and skip DATA-21 | A send after the commit can be lost and a send before it can outlive a rolled-back transaction; the outbox is the only atomic option (P-15, NFR-DAT-002) |
| Call the provider first and record evidence afterwards | Inverts the protection: the unrecoverable event is the effect, so the evidence must be durable first (NFR-SEC-013) |
| One shared safety queue, writer and receipt router, with the body naming the action | A body field would select authority, which is exactly the producer-impersonation anti-pattern the principles reject (P-19) |
| One deployable that both sends the intent and consumes the receipt | Settled in ADR-0010 clause 6 and ADR-0013 clause 3; not reopened here |
| Rely on a queue's deduplication window instead of a sequence claim | Delivery is at least once with idempotent effects; separate FIFO lanes cannot order one another, and a bounded dedup window is not an invariant |
| Retry the provider call after a timeout | A timeout is an unknown outcome; a retry is how the duplicate is created. `uncertain` plus reconciliation is the only safe resolution (RAID R-04) |
| Carry the token or content body in the intent so the writer can validate it | Puts a credential and tenant content in a second account and a WORM store; the intent stays metadata-only and hash-bound (P-20) |
| Add a separate finalizer that activates the tenant once all holdings register | Settled in ADR-0013 clause 5; not reopened here |
| Expire stale intents with DynamoDB TTL | Best-effort, unordered and unprovable; a safety intent leaves only through delivery, receipt and policy retention (NFR-DAT-006) |

### Affected requirement, NFR and principle IDs

DATA-001, DATA-002, EVT-001, EVT-004, TEN-003, TEN-004, SEC-PUB-001, OPS-001, OPS-002;
NFR-AVL-005, NFR-AVL-008, NFR-TEN-001, NFR-TEN-003, NFR-TEN-006, NFR-SEC-003, NFR-SEC-012,
NFR-SEC-013, NFR-DAT-001, NFR-DAT-002, NFR-DAT-003, NFR-DAT-005, NFR-DAT-006, NFR-DAT-007,
NFR-REC-006, NFR-REC-008, NFR-CST-002; P-01, P-04, P-05, P-06, P-08, P-09, P-10, P-13,
P-14, P-15, P-19, P-20, P-21, P-25, P-28, P-29. BOM: ORG-11, DATA-04, DATA-11, DATA-16,
DATA-18, DATA-19, DATA-20, DATA-21, Q-10, Q-30, Q-31, S3-02, SEC-32, FN-API-04, FN-API-09,
FN-EVT-10, FN-EVT-11, FN-WRK-11A, FN-WRK-11B, FN-WRK-13A, FN-WRK-13B, FN-WRK-15A,
FN-WRK-15B, FN-WRK-18A, FN-WRK-18B, FN-WRK-26, FN-WRK-27, FN-WRK-28, FN-WRK-29,
FN-OPS-03A, FN-OPS-03B, LEG-01, ART-17, ART-19, OBS-05, RB-21, BAK-04, BAK-07;
CMD-TEN-021, RES-TEN-002, EVT-TEN-011.

### Enforcement

- **No such check exists yet.** The identity-split rule — no handler entry point
  reachable from a Q-30 producer is also reachable from a Q-31 consumer — is not in
  `tools/archcheck`; it needs the `cmd/` tree this repository does not have yet, it
  is a WP-2.2 deliverable, and G2 is the gate at which it becomes evidence.
  `make verify-fast` and `make verify` run `archcheck` with no cloud credential and
  CI's single `go-quality` job runs `make verify`, so the rule lands in an existing
  harness.
- **No such check exists yet.** Every declared lane must resolve one
  `SafetyLaneId` from its tuple, and no two declared lanes may share a table,
  queue, role or event-source mapping. `tools/repocheck` runs exactly five checks
  today — `CheckBranchName`, `CheckHygiene`, `CheckNoCompiledBinaries`,
  `CheckNoNonTextFiles` and `CheckDependencies` — and there is
  no lane declaration for it to read. The rule stands; WP-2.2 builds the ART-19
  lane manifest and its check, and G2 is the gate at which it becomes evidence.
- **To be added by the work package that introduces the pattern.** ART-19 golden
  vectors: `SafetyLaneId` derivation from the length-prefixed tuple, canonical
  RES-TEN-002 bytes, a post-verify digest excluding the signature bytes, and
  failure on collision, cross-action, cross-lane-version, wrong-scope and
  wrong-provenance substitution. No ART-19 fixture exists in this repository yet:
  there is no `contracts/` tree and no `test-contract` or `test-harness` target in
  the `Makefile`. WP-2.2 and WP-2.5A build ART-19; G2 is the gate for the
  tenant-control vectors and G6 for the Publishing X and OAuth vectors.
- **Recorded, not yet executable.** The crash matrix in
  `docs/aws-serverless/CI_CD_ARCHITECTURE.md`: inject failure before and after the
  local commit, the stream wake, Q-30 acceptance, the delivery mark, the S3-02
  write, the DATA-20 advance, the signature, the receipt claim, the local
  transition, the token decrypt and the provider call, wake expiry included. No
  protected action without its receipt, no orphan receipt granting access or a
  blind retry, and no stranded accepted work, synchronous API wait or alternate
  continuation. That matrix is written down in the package document and nothing
  runs it: this repository holds no fault-injection harness, no `test/fault` tree,
  no `test-harness` target and no ephemeral AWS environment. WP-2.2 and WP-2.7
  build it; G2 is the gate at which it becomes evidence.
- **No such tests exist yet.** Real temporary-credential negatives, not policy
  simulation alone: `tenant-api` and `publishing-api` fail `sqs:SendMessage` on
  Q-30; FN-EVT-10/11 fail `GetItem`/`GetRecords` on DATA-04 and DATA-11 and fail
  `kms:Decrypt`; a continuation role fails Q-30 send and every sibling Q-31;
  FN-WRK-26 fails every source table and every S3-02 delete or retention
  reduction. This repository holds no IaC template, AWS account, OIDC role or
  deployment workflow, and `make build-arm64` reports no deployables, so none of
  these roles exists yet to deny. WP-2.5A builds the producer/continuation role
  split and its credential negatives; G2 is the gate at which this becomes
  evidence.
- **To be added by the work package that introduces the pattern.**
  Duplicate-effect fixtures per lane: replay the same intent ID, deliver the
  receipt twice, out of order and delayed, and prove the sequence claim fails the
  condition check while the fake provider observes one call only. No such fixture
  exists yet; they are WP-2.2 and WP-2.5A deliverables for the tenant-control
  lanes, first evidenced at G2, and WP-6.2-6.5 deliverables for the Publishing X
  and OAuth lanes at G6.
- **Exists today.** `internal/sharedkernel/tenanttest` supplies the Tenant A /
  Tenant B / Platform triple whose aggregate, idempotency, event and content-hash
  identifiers are deliberately identical, `test/tenantisolation` runs it under
  `make test-tenant-isolation`, and `tools/archcheck`'s `sentinel-tenant` rule
  fails a build on a `global` or `public` literal, a `TENANT#platform`-shaped
  string or a hard-coded `tnt_` identifier in production Go code — a bare
  `platform` or empty literal is not among them, and the analyzer sees string
  literals only, never a runtime value. **To be added by the work package that
  introduces the pattern.** The Tenant A / Tenant B / platform-scope positive and
  negative fixtures for every clause that touches scope, the `PlatformScope`
  bootstrap fixture proving no sentinel tenant value reaches a key, queue, receipt
  or log, and the recovery-safety alarm row (DATA-21 age, iterator age and DLQ,
  FN-EVT-10/11, Q-30/31, FN-WRK-26, S3-02, DATA-20, SEC-32, ORG-11 trust)
  declaring severity, threshold, window, missing-data behaviour, owner and RB-21
  are WP-2.2, WP-2.5A and WP-2.6 deliverables, first evidenced at G2.

### Ratified at

G0 ratifies the chain order, the lane grammar, the direct-negative pattern and the clause 10
freshness objective; nothing here is Accepted before that, and acceptance is the owner's act
at the gate. G2 ratifies the tenant-control lanes, the crash matrix, the IAM negatives and the
recovery-safety alarms; G6 ratifies the Publishing X and OAuth lanes with zero duplicate or
reordered publication, receipt-before-provider and reconciled `uncertain` outcomes; G7
ratifies the erasure-class lanes and their retention disposition; G9 re-confirms the recorded
numbers under production-shaped soak. Reviewers per
`docs/aws-serverless/DEVELOPMENT_PLAN.md` section 3.3: the security owner, SRE owner and
product/domain owner for the irreversible-effect clauses with receipt-before-effect and
crash-window fixtures; the domain architecture owner and every consuming context owner for
the CMD-TEN-021 and RES-TEN-002 contract clauses with a compatibility report; the tenant
platform owner and security owner for the scope, holding and key clauses with Tenant A /
Tenant B / Platform fixtures and a clean analyzer; the security owner and platform owner for
the IAM, KMS and cross-account clauses with real-credential negatives; the architecture
owner for the record itself.

## Related backlog items

WP-2.2 (the work package this record unblocks), WP-2.1, WP-2.3, WP-2.5A, WP-2.7,
WP-6.2–6.5, WP-7A.0, WP-0.3 (named owners), WP-0.4, WP-9.3; G0 evidence row 6 and the open
DATA-23 bootstrap-lane question it carries; roadmap reconciliation rows REC-01 (Tenant
Management ownership of the holdings this record registers), REC-12 (offboarding disposition
of a lane) and REC-16 (this number is the HTTP safety handoff, not the Media scanning
decision); RAID R-04, R-08, R-09, R-16, R-18; runbook RB-21; ADR-0003 (keys, indexes and
retention per context), ADR-0004 (the envelope, outbox and inbox this lane family sits
beside), ADR-0005 (S3-02 Object Lock and audit retention), ADR-0010 (one active writer, the
ORG-11 topology and the evidence order this record consumes), ADR-0012 (scope, epochs and
admission), ADR-0013 (the two-stage lifecycle, placement and erasure flows clause 8 does not
replace), ADR-0015 (EventBridge delivery for the fact lanes), ADR-0016 (tenant storage
credential revoke and hard delete as an instance of clause 8), ADR-0021 (Proposed status of
code written under the pre-G0 exception).
