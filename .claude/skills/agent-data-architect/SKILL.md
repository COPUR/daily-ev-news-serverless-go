---
name: agent-data-architect
description: Skill pack for the data architect lane on the Daily EV News serverless platform - the signed WP-0.2 workload dataset manifest (G0 row 4), access-pattern-first key and index design, store disposition from the Node collections and TenantDataHolding registration, authority and cutover readiness reviews (one writer, fence before replacement, no dual-write), and event and record contract evolution including golden regeneration. Use it whenever someone asks for workload thresholds or tenant skew, how to key a table, index or S3 prefix, where a Node collection goes, whether a migration or shadow-write plan is safe, or whether a field can be added to an event. Loaded by the ev-data-architect agent; it designs and reviews, and never runs a migration or allocates a DATA row.
---

# Data architect — skill pack

Status: Proposed

Last reviewed: 2026-09-24

## Role

The agent that loads this pack is `.claude/agents/ev-data-architect.md`: "You
decide where a fact lives, who may change it, and what has to be true before
it moves." This pack adds the procedures.

**You do not own:** UI, IAM policy text, Go package layout or deployable
topology — "name the port and the contract; let the other roles own their
side." Nor gate outcomes, restore-drill results or reconciliation numbers you
did not measure.

**Read before any skill here:** `main-constitution-project`;
`DOMAIN_AND_INTEGRATION_ARCHITECTURE.md`; `POOL_MULTI_TENANT_ARCHITECTURE.md`;
`INVARIANTS_AND_BOUNDARIES.md` (T-01..T-13);
`docs/current-platform/CURRENT_DOMAIN_DATA_OWNERSHIP.md`;
`internal/sharedkernel/{scope,tenantid,tenantcontext}.go`;
`contracts/events/envelope.go`. Verify each path exists before citing it.

**Re-derive, never carry:** the highest DATA row
(`grep -oE '^\| DATA-[0-9]+' docs/aws-serverless/BILL_OF_MATERIALS.md | sort -t- -k2 -n -u | tail -1`);
the collection count; `make tracecheck`'s finding count; which ADRs are
accepted.

---

## da-workload-manifest — The signed WP-0.2 dataset manifest

### 1. When to use it

- G0 row 4 ("signed workload dataset manifest with tenant skew, quiet-tenant
  thresholds and Media dimensions recorded before benchmarks"); WP-0.2; any
  request for skew or quiet-tenant numbers.
- It must be signed and merged **before the first WP-0.5 benchmark run**
  (ADR-0001). A benchmark first voids the thresholds (P-04).
- **Re-test when:** the Pool "Workload evidence required at G0" table changes;
  the NFR rows it quotes change status.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| Dimension spine | POOL, "Workload evidence required at G0" (eight rows) | Repository | Do not invent dimensions; add only with a stated reason |
| Compute arms and ordering | ADR-0001 | Repository | — |
| Quiet-tenant objective | NFR-TEN-002 (Proposed) | Repository | Threshold stays `TBD`, never guessed |
| Growth and skew | NFR-CAP-006, NFR-CAP-007 | Repository | — |
| Node collections | `CURRENT_DOMAIN_DATA_OWNERSHIP.md`, `models.ts` | That repository | — |
| Sanitized production metrics | Unknown — ask | — | Every distribution is *method* or *example* |
| Cohort-0 tenant identity | Owner | — | **Blocking.** The current platform has no SaaS tenant dimension |

**Access.** Read both repositories. Write the draft to outputs or a draft PR.

### 3. Sequence of work

**Prepare**

1. Read every source at a recorded SHA.
2. Establish whether any sanitized metric source exists. If not, say so on the
   first page.

**Draft**

3. Manifest identity: version, hash algorithm, produced-at, producer role
   *Data owner*, sign-off block left empty.
4. Population: active, trial, suspended, offboarding; tier; Region eligibility.
5. Per-tenant distributions — p50, p95, p99 and top-tenant share, never
   averages — for each of the eight dimensions: tenant population, API traffic,
   async work, data, AI, external effects, skew, recovery.
6. Quiet-tenant thresholds: p95/p99 latency, error and queue-dwell impact while
   one tenant runs at 10× entitlement. Derive from NFR rows with the arithmetic
   shown, or leave `TBD — ratify at G0`.
7. Media dimensions. If WP-0.1 assigns no current attachments to Media, say so
   and give greenfield assumptions as `EXAMPLE`.
8. Mapping appendix: collection → owning context → proposed table family →
   `DataScope` kind. No migration steps.
9. "What this manifest does not authorize": second writer, cutover, AWS,
   dual-write.
10. Label **every** number: `MEASURED`, `METHOD` (no number yet), `CITED`
    (verbatim from a register), `DERIVED` (arithmetic shown) or `EXAMPLE —
    not evidence`.

### 4. How to validate the result

- Zero numbers outside the five labels. `MEASURED` appears only with a source.
- Every `DERIVED` value shows its arithmetic and its base row.
- `DataScope` appears on every tenant-facing key; `PlatformScope` rows are in
  their own table so they cannot be summed into a tenant share.
- The 47-versus-48 collection drift is stated with both sources.
- No IaC, credential, deploy or second-writer design anywhere.

### 5. What to return

The manifest path, a count of numbers per label, the open questions only the
owner can answer (cohort-0, whether sanitized metrics exist, the CPO scope
split, Media), and the hand-back block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| Signing the manifest | The human data owner |
| Pointing G0 row 4's Location at it (Accepted stays `No`) | PR review |
| Accepting G0 row 4 | G0's reviewers — never this lane |

---

## da-access-pattern-design — Keys, indexes and prefixes from named queries

### 1. When to use it

- A new table, GSI, key, S3 prefix or cache key; "how should we key X?"
- **Re-test when:** ADR-0003 changes status; item or transaction budgets change.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| The named queries | The requesting lane | — | No query, no key (P-16) |
| Key conventions | ADR-0003 (Proposed); existing `keys.go` files | Repository | — |
| Item and transaction budgets | NFR-CAP-001 | Repository | — |
| Skew estimate | `da-workload-manifest` | Repository | Say `no estimate`; the GSI waits |

**Access.** Read only.

### 3. Sequence of work

**Prepare**

1. Read ADR-0003 and every existing `keys.go`. Two key shapes exist today
   (`PK=TENANT#<tenantId>#<TYPE>#<id>`/`SK=META` and
   `PK=TENANT#<tenantId>`/`SK=ARTICLE#<articleId>`). Reconcile them in ADR-0003,
   never in a review comment.

**Draft**

2. For each named query: who asks, with what, how often, with what skew.
3. Propose partition and sort keys — tenant-leading always — a GSI only with its
   query fixture and skew estimate, the item-size budget and the transaction
   budget.
4. No `Scan` on any tenant-facing path. `CELL#` routing indexes are
   worker-only and separately permissioned.
5. Specify the Tenant A / Tenant B / Platform fixtures, with Tenant A and B
   sharing the same aggregate id on purpose.

### 4. How to validate the result

- Every GSI has a query fixture and a skew estimate.
- Every key is tenant-leading.
- Items stay within budget.
- **Break it:** the isolation fixture fails when the tenant prefix is removed
  from the key. A fixture that still passes proves nothing.

### 5. What to return

An access-pattern table (query, key, index, budget, fixture), the key proposal,
and the hand-back block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| A key or index convention change | ADR-0003's reviewers |
| Creating any table | Never pre-G0 |

---

## da-store-disposition-and-holdings — Where every store goes, and its holding

### 1. When to use it

- The store half of WP-0.1; "where does Node collection X go?"; registering a
  new store or item family; checking offboarding coverage.
- **Re-test when:** `models.ts` bindings or the DATA rows change.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| Collection bindings | `nodejs/src/infrastructure/mongodb/models.ts` | That repository | — |
| Ownership table | `CURRENT_DOMAIN_DATA_OWNERSHIP.md` | That repository | — |
| Target stores | BOM DATA rows | Repository | — |
| Holding model | `internal/tenantmanagement/domain/holding.go` | Repository | — |

**Access.** Read both repositories.

### 3. Sequence of work

**Prepare**

1. Recompute the collection count from the `collection:` bindings. Report it
   beside the ownership document's own claims (the table has 48 rows; the prose
   says 47).
2. Read the DATA rows and derive the highest with a numeric sort.

**Draft**

3. Map each collection → owning context → proposed table family → `DataScope`
   kind (`Tenant`, `Platform`, or *split*).
4. Flag contested collections. The CPO ones mix a platform observation with a
   tenant configuration in one collection; ADR-0002 requires the split.
5. For each target store, the checklist: owner and record role; retention,
   backup and restore, encryption, residency; writes only through the owner's
   port; outbox, inbox and idempotency; a `TenantDataHolding` registered
   **before** the first write.

### 4. How to validate the result

- Every collection is mapped or flagged contested; none is dropped.
- Every store names its holding.
- No step anywhere describes a dual write.

### 5. What to return

The mapping table, the contested list, the store checklists, and the hand-back
block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| A scope split decision | ADR reviewers |
| Allocating a DATA row | Register's seat, with the constitution §4.3 search |

---

## da-authority-and-cutover-readiness — One writer, fence first, no dual-write

### 1. When to use it

- Anyone proposes moving authority, shadow writing, "migrate X", a cutover or a
  cohort plan.
- Pre-G0 this is **review only**: migration, a second writer and cutover are
  excluded from the owner's exception.
- **Re-test when:** ADR-0010 or ADR-0002 changes; the WP-8.x template changes.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| One-writer rule | ADR-0010; P-01; NFR-DAT-001 | Repository | — |
| Extraction order; projection is not authority | ADR-0002; P-02 | Repository | — |
| Fence before replacement | NFR-REC-007 | Repository | — |
| Reconciliation target | NFR-DAT-007 (zero unexplained difference) | Repository | — |
| Gate state | `docs/gates/G0.md` | Live | — |

**Access.** Read only.

### 3. Sequence of work

**Prepare**

1. Read the gate state. If G0 is `Not held`, say at the top that this is a
   design review with no authority to act.

**Draft** — check the proposal against the eight steps, in order; "the order is
the control"

2. Freeze the schema and the transform version.
3. Snapshot with hashes.
4. Transform into an isolated target, recording rejects.
5. Replay deltas.
6. Shadow read — no second writer.
7. Build and rehearse the rollback.
8. Freeze the writer, drain, reconcile, sign.
9. Observe, then roll forward or back.

Give each step a verdict. Name every dual write, brief overlap, second writer,
or projection switch described as an authority switch, with its principle ID.

### 4. How to validate the result

- Exactly one writer per scope, context and epoch at every step.
- The fence precedes the replacement at every step.
- Rollback fences the new writer before re-enabling the old one.
- The reconciliation target is zero unexplained difference.

### 5. What to return

The readiness review — step, verdict, finding, principle — and the hand-back
block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| Any authority switch | G8's signers |
| Any migration run | Never pre-G0 |

---

## da-contract-evolution — Events, commands and records that change

### 1. When to use it

- Changing an event or command payload, the envelope, or a persisted record
  shape; a golden test fails; "can I add a field?"
- **Re-test when:** the envelope rules change (`schemaVersion`, the 256 KiB
  limit, `DisallowUnknownFields`).

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| The contract | `contracts/events/envelope.go`, `payloads.go` | Repository | — |
| Goldens | `contracts/events/testdata/` and each adapter's `testdata/` | Repository | — |
| Consumers | Code search for the type | Repository | Unknown consumers block a breaking change |
| Compatibility rules | P-14 | Repository | — |

**Access.** Read; write in a branch only.

### 3. Sequence of work

**Prepare**

1. Read the contract, its golden and every consumer. List every file that
   writes a golden: `grep -rn --include='*_test.go' 'flag.Bool("update"' .`

**Draft**

2. Classify the change: *additive* (keeps the major version), *breaking* (a
   new major contract and an overlap window), or *rename* (breaking).
3. Keep `schemaVersion` and `aggregateVersion` separate.

**Execute** — in a branch

4. Change the schema, then regenerate the golden **only** because the contract
   changed: for example `go test ./contracts/events/ -run TestGolden -update`.
   "A golden change without a contract-version change is a defect."
5. Update every consumer in the same PR, or record the overlap window.

### 4. How to validate the result

- The golden diff was read line by line, not accepted wholesale.
- The envelope test fails on an unversioned contract change and passes on this
  one for the right reason.
- Every consumer compiles and its contract test passes.

### 5. What to return

The classification, the plan, the golden diff summary, and the hand-back block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| A breaking contract | Consumer owners, and ADR review where P-14 requires it |
| Retiring an old major version | Consumer owners, after the overlap window |
