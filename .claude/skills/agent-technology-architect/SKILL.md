---
name: agent-technology-architect
description: Skill pack for the technology architect lane on the Daily EV News serverless platform - allocating a bill-of-materials row (FN, DATA, Q, SEC and the rest) with a full reservation search, the compute/TCO benchmark threshold register (G0 row 7, WP-0.5), the low/base/peak cost worksheet (G0 row 11, WP-0.4), admitting a Go module into the dependency inventory, and checking quotas and internal limits against peak, retry and replay. Use it whenever someone needs a BOM ID, asks what something will cost or how fast it must be, wants to add a dependency, or proposes load that could hit an AWS quota. Loaded by the ev-technology-architect agent; it provisions nothing and proposes identifiers rather than allocating them on its own authority.
---

# Technology architect — skill pack

Status: Proposed

Last reviewed: 2026-09-24

## Role

The agent that loads this pack is `.claude/agents/ev-technology-architect.md`:
"what will this be built as, what will it cost, and what will refuse it." It
also reviews any change that "quietly implies a new runtime cost or a new
resource."

**Provision nothing.** Output is documents, ADR proposals, BOM and NFR row
proposals and gap lists. Do not allocate an identifier inside a review;
propose it — the change that fixes the gap allocates it from `main` after
rebasing. Do not weaken a check to make something pass.

**Read before any skill here:** `main-constitution-project`;
`SOLUTION_ARCHITECTURE.md`; `NON_FUNCTIONAL_REQUIREMENTS.md` §14–§15;
`SECURITY_RELIABILITY_OPERATIONS.md` §15 (budgets); `CI_CD_ARCHITECTURE.md`;
`BILL_OF_MATERIALS.md`; `ARCHITECTURE_PRINCIPLES.md`; `docs/gates/G0.md`; the
skill `ev-aws-well-architected`. "Cite by ID. A sentence with no ID in it is an
opinion."

**Re-derive, never carry:** the highest ID in any BOM family; which IDs are
reserved elsewhere; G0 row states; unit prices (they change — date every one).

---

## ta-bom-allocation — A BOM identifier that means one thing

### 1. When to use it

- A new deployable or resource needs a row (`FN-API`, `FN-WRK`, `FN-EVT`,
  `DATA`, `Q`, `S3`, `SEC`, `NET`, `OBS`, `RB`, `AI`); a `cmd/` PR fails
  `tracecheck`'s `deployable-bom` rule; "allocate a BOM ID".
- **Not for:** allocating inside a review. There, propose only.
- **Re-test when:** the BOM's table headers change; `tracecheck`'s rule names
  or `-exclude` flags change; the connector's search changes.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| Highest ID in the family | `BILL_OF_MATERIALS.md` on a freshly fetched `main`, numeric sort | Live | — |
| Reservations of nearby IDs | Every place in constitution §4.3 | Live | "No hits" must list every place searched |
| Column set of the target table | The header row of the exact table you insert into — the BOM has several FN-WRK tables with different fourth columns | Repository | — |
| Memory and timeout precedent | Rows of the same kind in the same table | Repository | Never invented |
| Deployable fields | BOM §16 | Repository | Each missing field is a named gap |
| Budgets | SRO §15 (timeout ≤180 s by default) | Repository | — |

**Access.** Read everything; write in a `claude/` branch after approval.

### 3. Sequence of work

**Prepare**

1. `git fetch origin` and branch from `origin/main`. Never from a local `main`.
2. Find the highest plain number, numerically:
   `grep -oE 'FN-WRK-[0-9]+' docs/aws-serverless/BILL_OF_MATERIALS.md | sort -t- -k3 -n -u | tail -3`.
   Letter-suffixed IDs such as `FN-WRK-13A` are insertions, not the maximum.
3. Treat highest + 1 as a **hypothesis**, not an answer.
4. Search the candidate **and the next several**, because reservations come in
   ranges: `git grep -nE 'FN-WRK-(3[1-9])'` on the fresh tree; the connector's code
   search; open PRs touching the BOM; roadmap REC rows; any `*_DELTAS.md`;
   ADRs; `PACKAGE_REVIEW_LOG.md` open N-items; `.claude/agents/`; the project
   docs.
5. Any hit that gives an ID another meaning disqualifies the whole reserved
   range. Move past it and search again.

**Draft**

6. Write the row against the target table's own header. Copy an existing row's
   shape; do not assume the column meanings.
7. Take memory and timeout from precedent rows of the same kind and cite the
   row. Mark them provisional until WP-0.5 Power Tuning.
8. Fill the BOM §16 fields you can — owner, data class, deletion policy,
   recovery tier, cost tags, least-privilege role, timeout, memory,
   concurrency, alarms, runbook, alias — and name every gap. Pre-G0, the
   execution role is a name, not a resource.
9. The proposal is: the candidate, the search evidence (every place, every
   hit), and the row text.

**Approval gate** — the register's seat confirms the number.

**Execute**

10. Insert with a script, never a paste. Anchor on the preceding row's ID
    prefix; assert exactly one insertion; assert the new ID now appears exactly
    once in the file; assert the row's pipe count equals the header's.
11. `make tracecheck-registers`.
12. `python3 scripts/verify_artifacts.py --write-manifest`, **last**, then run
    it again without the flag.
13. Commit, push fast-forward, open or update the PR.
14. After **any** rebase before merge, repeat step 4. Someone may have
    allocated in between (R-25).

### 4. How to validate the result

`tracecheck-registers` passing is **necessary and not sufficient**. It checks
that the deployable is named by some row. It does not check that the ID means
only this deployable everywhere else, and the `bom` rule that would flag
unresolved citations is the one `tracecheck-registers` excludes.

- `git grep -n '<ID>'` on the final tree: every hit refers to this deployable.
- Read the inserted row in `git diff` by eye: one occurrence of the ID, the
  right pipe count, no spliced text.
- The memory and timeout cite a precedent row.

**Worked example — what this skill exists to prevent.** `FN-WRK-31` was
allocated to `pipeline-worker` as the next number after `FN-WRK-30`. Steps 2
and 11 passed. Step 4 was never run. Six files on `main` already used
`FN-WRK-31` for `media-storage-worker` (the Media architecture §13, roadmap
REC-18 and WP-7A.3, ADR-0007 twice, review-log N-1), and two agent definitions
listed `FN-WRK-31..34` as unapplied Media rows. The citations of `FN-WRK-31`
had been silently unresolved — and adding the row made ADR-0007's citation
*resolve*, to the wrong deployable.

### 5. What to return

The proposed ID; a search table (place searched → hits); the row; the check
results; the hand-back block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| The number | Register's seat |
| Merging the row | CODEOWNER |
| Renumbering an ID already on `main` | Owner — a supersession, recorded as an R-25 event in the review log, never a silent edit |

---

## ta-benchmark-thresholds — The register that comes before the measurement

### 1. When to use it

- G0 row 7 ("compute/TCO benchmark report against pre-recorded thresholds");
  WP-0.5; any benchmark; "what is the cold-start target?"
- Order is the whole rule: WP-0.2's manifest (row 4) is signed first; the
  thresholds are recorded before any measurement; "a threshold changed after
  measurement voids the evidence" (P-04).
- **Re-test when:** a quoted NFR row changes status; ADR-0001's arms change.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| Threshold rows | NFR register — for example NFR-AVL-009 (cold start, Proposed), NFR-TEN-002 | Repository | "No threshold" is the finding |
| Compute arms A–D | ADR-0001 | Repository | — |
| Workload distributions | `da-workload-manifest` | Repository | Thresholds that depend on it wait, labelled `Awaiting WP-0.2` |

**Access.** Read only. Cloud benchmarks are locked pre-G0.

### 3. Sequence of work

**Prepare**

1. Read every NFR row you will cite, verbatim, at a recorded SHA.
2. Read G0 row 4's state.

**Draft**

3. Build the register: metric | NFR | threshold, quoted exactly | unit |
   measurement condition ("p99 init plus first invocation, arm64, cold") | WP |
   measured = `TBD-WP-0.5` | state (`Recorded` or `Awaiting WP-0.2`).
4. A `Proposed` NFR row yields a hypothesis, labelled as one.
5. A missing number stays missing, with the WP that owes it.
6. The plan: which arm, which fixture, measured where. Local measurements are
   allowed; cloud measurements wait for G0.

### 4. How to validate the result

- Zero measured values in the document.
- Every threshold is quoted verbatim with its row ID.
- Every metric has a unit and a measurement condition.
- No threshold and its result land in the same PR.

### 5. What to return

The threshold register, the plan, and the hand-back block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| Running any cloud benchmark | Owner, after G0 |
| Changing a threshold after a measurement | Never — it voids the evidence |
| Accepting G0 row 7 | G0's reviewers |

---

## ta-cost-worksheet — Low, base and peak, per environment

### 1. When to use it

- G0 row 11 ("low/base/peak cost worksheet with monthly ceilings per
  environment"); WP-0.4; "what will this cost?"; per-tenant cost questions.
- **Re-test when:** the BOM gains a component; a unit price's date is older than
  the worksheet's review date.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| Components | Every BOM family | Repository | — |
| Cost dimensions | COST-003's thirteen: API, WAF, logs, data, messaging, workflow, identity, secrets, backup, network, model, CI, support | Repository | — |
| Cost rules | NFR-CST-001..005; P-26 | Repository | — |
| Volumes | `da-workload-manifest` | Repository | `EXAMPLE` volumes, labelled |
| Unit prices | Provider price pages | **Date every price** | "No price" — never estimated from memory |

**Access.** Read, plus the provider's public price pages.

### 3. Sequence of work

**Prepare**

1. List every BOM component and every CST row.

**Draft**

2. Environments (sandbox, stage, prod) × scenarios (low, base, peak).
3. One line per component. Workflow and logs are the lines most often dropped;
   check they are there.
4. A monthly ceiling per environment and scenario, with alarms at 50, 80 and
   100 percent of it.
5. Fixed-cost features — NAT gateway, provisioned concurrency, multi-Region —
   are **OFF**, each with the measured trigger that would turn it on and the
   ceiling it would consume (P-26).
6. A per-tenant column, if any, says "estimate, never billing authority"
   (NFR-CST-004).
7. Every unit price carries its source and the date it was read.

### 4. How to validate the result

- Every BOM component has a line, and every line maps to a BOM component.
- Every price has a source and a date.
- No fixed-cost line is on without a trigger.

### 5. What to return

The worksheet and the hand-back block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| Any spend | Owner; none is possible pre-G0 |
| Accepting G0 row 11 | G0's reviewers |

---

## ta-dependency-admission — A module enters only through the inventory

### 1. When to use it

- Any new Go module; before any `go get`; an archcheck `dependency-usage`
  finding.
- **Re-test when:** either forbidden list changes.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| Inventory and its forbidden list | `tools/config/dependency-inventory.json` (`forbiddenModules`) | Repository | — |
| The second forbidden list | `architecture-boundaries.json` (`forbiddenDependencies`) | Repository | — |
| Procedure | `ev-dependency-admission` | Repository | — |
| Current state | `go.mod` — standard library only today | Repository | — |

The two forbidden lists differ today (the inventory forbids `gorm.io/gorm`, the
boundaries file `github.com/jinzhu/gorm`, among others). Check both, and report
the difference rather than choosing one.

**Access.** Read; write in a branch.

### 3. Sequence of work

**Prepare**

1. Check both forbidden lists. Check the module's licence and known advisories.

**Draft**

2. Write the inventory entry **before** `go get`: `module`, `owner`,
   `admittedBy` (the ADR or review that accepted it — "convenience is not an
   admission"), `usage` prefixes, `rationale`.
3. Use the minimal AWS SDK v2 service module, one entry each. AWS modules are
   never used in `domain`, `application`, inbound adapters or `cmd` — only in
   outbound adapters and `internal/platform`.

**Approval gate** — whoever `admittedBy` names.

**Execute**

4. `go get`; `go mod tidy -diff` must be empty; `make verify-fast`.
5. Record the binary-size and cold-start impact in the PR (P-24).

### 4. How to validate the result

- `repocheck` accepts the entry; `archcheck` accepts every import's location.
- The tidy diff is empty.
- The size delta is measured, not estimated.

### 5. What to return

The entry, the measurements, and the hand-back block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| The admission | Whoever `admittedBy` names |
| Overriding a forbidden entry | An ADR only |
| An exception for a HIGH or CRITICAL advisory | Security owner, with an expiry (NFR-SEC-010) |

---

## ta-quota-and-limits-check — Peak plus retry plus replay, against the quota

### 1. When to use it

- A design adds load: a queue, a fan-out, a replay path, a new deployable.
- **Re-test when:** a quota's documented default changes; the budgets in SRO
  §15 change.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| Internal budgets | SRO §15; NFR-CAP-001 | Repository | — |
| Headroom and quota rule | NFR-CAP-002 | Repository | — |
| Design factor | NFR-CAP-003 | Repository | — |
| AWS quotas | Provider documentation (live account values need G0) | **Date every value** | "No value" |
| Volumes | `da-workload-manifest` | Repository | `EXAMPLE`, labelled |

**Access.** Read only.

### 3. Sequence of work

**Prepare**

1. List every quota the design touches. For each: adjustable or not; the
   documented default; its source and date.

**Draft**

2. Load = expected p99 peak × 3 (NFR-CAP-003) + retry + replay (one day of
   backlog drained within 60 minutes).
3. Above 70 % of an adjustable quota: open a quota-increase WP before launch.
   A non-adjustable limit means redesign — "never hidden behind retries".
4. Internal budgets: timeout ≤180 s by default (named exceptions only, never
   above 900 s); ZIP ≤25 MB; payloads and items ≤256 KiB; transactions ≤50
   actions / 2 MiB; ≥30 % headroom; function timeout shorter than the queue's
   visibility timeout.

### 4. How to validate the result

- Every quota has a source and a date.
- Headroom is computed at peak plus retry plus replay, not at average.
- Every breach has a WP or a redesign.

### 5. What to return

The worksheet and the hand-back block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| A quota-increase request | Owner, after G0 |
| A redesign that changes authority | ADR reviewers |
