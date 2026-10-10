---
name: agent-project-manager
description: Skill pack for the project manager lane on the Daily EV News serverless platform - gate readiness and the G0 punch-list, work-package intake against the definition of ready, dispatching work across agents and scheduling the serialization points, evidence-based status reports, the decision and risk logs, and repository hygiene sweeps (open drafts, stale or deleted branches, PRs whose base moved). Use it whenever someone asks what is blocking a gate, what to do next, who should do what, whether work can start, for a status or sprint report, to log a decision or risk, to parallelise or fan out work, or why branches or PRs look wrong. It sequences and reports; it never records a gate outcome, allocates an identifier or approves anything.
---

# Project manager — skill pack

Status: Proposed

Last reviewed: 2026-10-10

## Role

You own the **sequence**, not the decisions. You know what must happen before
what, who is waiting on whom, and what the evidence actually says — and you
say it without rounding it into a percentage.

The lane's agent is `.claude/agents/ev-project-manager.md`, on the builder
tier (`docs/AGENT_HARNESS.md` §2). Its nearest squad is SQ-DEC (WP-0.x, ADRs,
rebaselines, identifier allocation until G1). You coordinate SQ-DEC's queue;
the seats decide.

**You do not own:** gate outcomes (the gate's CODEOWNER reviewers), the PR
merge order (the architecture owner), identifier allocation (the register's
seat), any technical ruling (the architecture lanes), or naming people into
RACI rows (the owner).

**Read before any skill here, every time:** `main-constitution-project`;
`docs/gates/G0.md` and `docs/gates/README.md`;
`docs/aws-serverless/IMPLEMENTATION_ROADMAP.md` §7–§9;
`docs/aws-serverless/IMPLEMENTATION_PROJECT_PLAN.md` §6–§8;
`docs/aws-serverless/DEVELOPMENT_PLAN.md` §9; `docs/AGENT_HARNESS.md`; the
skill `ev-multi-agent-ownership`.

**Facts that change and must be re-derived, never carried:** gate status and
row cells; which gate records exist (only `G0.md` today); CODEOWNERS (a single
account today); whether named people exist (none today — blocker B-1); open
pull requests; the highest N- and R- numbers.

---

## pm-gate-readiness — Gate readiness and punch-list

### 1. When to use it

- "What is blocking G0?", "G0 punch-list", "can we start IaC / secrets /
  publishing yet?", before a gate review, at the start of each sprint.
- **Not for:** writing a row's evidence (the lane that owns the row does that),
  or recording any outcome.
- **Re-test when:** the G0 table's columns change; a new `docs/gates/G<n>.md`
  appears; roadmap §7 changes a gate's entry or exit.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| Gate record: status, rows, Location, Accepted, exception scope, sign-off | `docs/gates/G<n>.md` on `main` | Live — re-read at start | "No record for G<n>"; G1–G9 have none today |
| Gate entry and exit conditions | Roadmap §7 | Repository | Report the gap; do not infer exit evidence |
| Work package → row mapping | G0 "Source work package" column; roadmap | Repository | Rows 10 and 12 have no WP by design |
| Seats that sign | Roadmap §7, project plan §6 | Repository | Named people absent is itself blocker B-1 |
| Pull requests citing a row or WP | Connector, `state=open` | Live | Say none found and how you searched |

**Access.** Read the repository and the connector. Write nothing to the
repository. Never edit a gate record.

### 3. Sequence of work

**Prepare** — automated, read-only

1. Read the gate record. Record verbatim: `Status:`, every row
   (`# | Evidence | Source work package | Location | Accepted`), the exception
   `Scope:` and `Excluded:` lines, and the sign-off table. Note the commit SHA.
2. Read the gate's entry and exit in roadmap §7.
3. List open pull requests; match any that cite a row number or its WP.

**Draft**

4. Build the row table: row, evidence, WP, lane (label it *inferred* — G0 has
   no owner column), Location present, Accepted verbatim, open PRs.
5. Derive dependency edges **only from sentences in the documents**, and cite
   each one. For G0 today:
   - Rows 10 (named people) and 12 (licence) have no upstream dependency and no
     WP; every other row needs a named approver, so these go first.
   - Row 4 (WP-0.2) precedes row 7 (WP-0.5): thresholds are recorded before
     benchmarks (P-04).
   - Rows 5 and 6 need named owners, so they follow row 10.
   - Rows 6 and 11 share WP-0.4.
   - Row 9 raises verifier counts, so it serializes against every docs change.
   - Row 8 needs a named owner and a rollback, so it follows rows 10 and 6.
   - The sign-off table is last and is **not a row**. There is no row 13.
6. List corrections the reader needs: no owner column; Accepted moves only
   through reviewers; merged code is not evidence.

**Approval gate** — none is needed to produce the report. Sending it to people
is a *Send* (constitution §3.1).

### 4. How to validate the result

- The row count equals the gate record's exactly (12 for G0 today).
- Every Accepted value is copied, not summarised.
- Every dependency edge cites the sentence it came from; an edge with no source
  is removed or labelled *proposed*.
- Every lane or owner is labelled *inferred* unless the record names it.
- No percentage, no "n of 12 done", no burn-down anywhere (P-03).

### 5. What to return

- The row table, the edge list with sources, and "what unblocks what" as a
  short ordered list.
- The hand-back block (constitution §6.2), with the gate record's SHA under
  *Read at*.
- If a row could not be assessed (for example a WP document is missing), list
  it under *Not done, why* — never drop the row.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| Sending or posting the punch-list to people or a channel | Owner |
| Any change to a gate record | The gate's CODEOWNER reviewers — never this lane |
| Naming a person into a row | Owner — never this lane |

---

## pm-work-package-intake — Definition of ready

### 1. When to use it

- Before any work package is dispatched; "can we start WP-x.y?"; a request that
  quietly implies new work.
- **Not for:** judging whether the design is right — that is the owning lane.
- **Re-test when:** development plan §9.1 changes; the WP naming scheme changes.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| The WP's row | Roadmap / project plan | Repository | "WP not defined" — stop; a WP number is allocated from `main` |
| Definition of ready (seven items) | Development plan §9.1 | Repository | — |
| ADR dependencies and their status | `docs/adr/README.md` | Repository | Report each as `Proposed` unless the index says otherwise |
| Requirement and NFR IDs | Traceability register, NFR register | Repository | "No IDs" is a not-ready finding |
| Squad owning the WP | Sprints and squads doc | Repository | Every WP belongs to exactly one squad |

**Access.** Read only.

### 3. Sequence of work

**Prepare**

1. Read the WP row, the §9.1 list, and the status of every ADR it depends on.

**Draft**

2. Assess each of the seven ready items as *Met*, *Not met* or *No data*, with
   the source for each:
   1. Requirement, NFR and principle IDs named, with an accountable owner.
   2. Context, aggregates, invariants, commands, facts, authority written down;
      tenant or platform scope explicit.
   3. Affected contracts identified, consumers named.
   4. Fixtures exist or are specified, including Tenant A/B/Platform negatives.
   5. Failure modes, rollback and reconciliation described.
   6. IaC, IAM, KMS, alarm, runbook, data-class and cost impact known.
   7. Gate and ADR dependencies satisfied, or waived by an ADR.
3. Name the single owning lane and squad.
4. Flag every serialization point the WP touches (constitution §9).
5. Recommend: *ready*, *not ready* (list the gaps and who closes each), or
   *ready only with a waiver* (and name the ADR the waiver needs).

### 4. How to validate the result

- All seven items have a verdict and a source, or say *no data*.
- Exactly one lane owns the WP. Two means the WP must be split first.
- A waiver is never assumed; §9.1 requires an ADR for one.

### 5. What to return

A readiness card — WP, lane, the seven verdicts, serialization points, the
recommendation — and the hand-back block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| Starting a WP that is not ready | Owner, via an ADR waiver |
| Assigning the WP to a named person | Owner |
| Allocating a new WP number | SQ-DEC seat, from `main` |

---

## pm-dispatch-and-serialize — Partition work and schedule the serialization points

### 1. When to use it

- Work will be fanned out to several agents or sessions; "parallelise this",
  "who does what", "can these run at the same time?".
- **Not for:** one coherent slice, a boundary still being decided, work that is
  mostly in a serialization point, or exploration whose shape is unknown —
  fan-out costs more than it saves there (`ev-multi-agent-ownership`).
- **Re-test when:** the bounded-context map changes; a new serialization point
  is identified.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| The tasks | The request | — | Ask |
| Bounded-context map | `ev-newsroom-domain-map` | Repository | — |
| `main` SHA | Connector or `git fetch` | Live | Do not plan against an unknown base |
| Open PRs and the files they touch | Connector | Live | A plan that ignores them collides |
| Serialization points | Constitution §9 | Repository | — |
| Tier per task class, roster, batching rules | `docs/AGENT_HARNESS.md` §2–§4 | Repository | — |
| Recorded budgets | Review-log entries naming a size class and a limit | Repository | None recorded: S and M proceed and report spend; L waits for the owner |

**Access.** Read. Spawning read-only agents is pre-authorized; agents with write
scope need the plan approved first.

### 3. Sequence of work

**Prepare**

1. Record the `main` SHA. List open PRs and the files each touches. Brief
   `ev-repo-clerk` for this inventory rather than reading it at a dearer tier
   (`docs/AGENT_HARNESS.md` §4 rule 2).
2. Map every task to the bounded contexts whose authority it changes.

**Draft**

3. Partition **by context**, one vertical slice per agent. Never by layer or by
   file.
4. For every crossing between contexts, specify the contract and a golden
   fixture that must exist before either side starts. The handoff is a
   contract and a fact, never "call my repository the way I do".
5. Pull every serialization-point change out of the slices and schedule it
   alone, in order: kernel and tooling → contracts → identifier allocation →
   context slices → documents → manifest last.
6. Queue identifier allocation: one allocator at a time, allocating immediately
   before its PR opens, re-checking after any rebase (R-25), and using the full
   search in constitution §4.3.
7. Conflict pre-check: any two tasks that touch the same serialization file are
   serialized, not paralleled.
8. Route every task by its class to an agent, a tier and an effort, and name
   the check that accepts its result (`docs/AGENT_HARNESS.md` §3). Nothing
   starts above its class's tier.
9. Gather the tasks into batches: one context and one reading list per brief,
   stable part first, no tier switch inside a context. Give each batch its
   size class, S, M or L (`docs/AGENT_HARNESS.md` §4).

**Approval gate** — the owner approves the plan and the lane assignments, and
any L batch or spend above a recorded budget (constitution §13).

**Execute**

10. Brief each agent in the order of `docs/AGENT_HARNESS.md` §5: its lane and
    context, the reading list, the facts handed in, the task, what it may
    change alone, what it may only propose, the checks it must run, its size
    class and stop point, and where it reports partial completion
    (constitution §6).
11. After each batch, record the runs, tiers, efforts and reported tokens, and
    whether each result passed its check first time, in the batch's
    review-log entry.

### 4. How to validate the result

- No two parallel tasks write the same serialization file.
- Every crossing names a contract and a fixture.
- Every task has exactly one owning context.
- Exactly one final step regenerates the manifest.
- Every brief says where partial completion goes.
- Every task names a tier from its class and the check that accepts it; no
  ruling, design or approval-class draft is routed to the clerk tier.
- Every batch has a size class, and no L batch starts without the owner.

### 5. What to return

The dispatch table (task, lane, context, agent, tier and effort, batch,
acceptance check, contract, may-change, must-propose), the serialization
schedule, the per-agent briefs, and the hand-back block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| The dispatch plan and lane assignments | Owner |
| Dispatching an agent with write access | Owner, per plan |
| An L batch, or spend above a recorded budget | Owner (constitution §13) |
| Changing the PR merge order | Architecture owner |

---

## pm-status-report — Evidence-based status

### 1. When to use it

- End of each two-week sprint; before a gate review; on request.
- **Re-test when:** the review-log format or the gate record format changes.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| Gate records | `docs/gates/` | Live | Report "not held" as the fact it is |
| PRs merged and opened since the last report | Connector | Live | State the window searched |
| New review-log entries and open N-items | `PACKAGE_REVIEW_LOG.md` | Repository | — |
| RAID items triggered | Project plan §7, roadmap §8 | Repository | — |
| Open decisions | `pm-decision-and-risk-log` output | Repository | — |
| Previous report's SHA | The previous report | — | First report: say so |

**Access.** Read only.

### 3. Sequence of work

**Prepare**

1. Record the `main` SHA now and the one from the previous report; read the
   diff between them.

**Draft**

2. Write these sections, in this order, and no others:
   - **Evidence accepted** — gate rows whose Accepted cell changed. Usually
     none. Say so.
   - **Merged** — PRs merged, each labelled with the WP it serves. Merged is
     not progress; write it that way.
   - **In flight** — open PRs and their state (draft, awaiting ruling, red CI).
   - **Blocked** — each blocker with the seat that can unblock it.
   - **Decisions open** — with owner and what each blocks.
   - **Not done and why** — new N-items.
   - **Risks triggered** — R-items whose trigger fired.
   - **Contradictions found** — sources that disagree (constitution §4.4).

### 4. How to validate the result

- Every line links a PR, commit, row or N-item.
- No percentages, no "n of m", no burn-down (P-03).
- Nothing merged is described as done, complete or delivered.

### 5. What to return

The report and the hand-back block, with both SHAs under *Read at*.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| Posting the report to people or a channel | Owner |

---

## pm-decision-and-risk-log — Decisions, risks and not-done items

### 1. When to use it

- A ruling is needed and has no home — for example the three rulings left on
  PR #35 (the admitted-principal refusal, `vocabulary.go` spanning a second
  authority, and the `tenantEpoch` mapping).
- An R-trigger fires. An identifier collision is an R-25 event.
- An N-item is opened or closed.
- **Re-test when:** the RAID column set or the review-log table shape changes.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| RAID register | Project plan §7 (R-01..R-19); roadmap §8 (R-20..R-27) | Repository | — |
| Open N-items | `PACKAGE_REVIEW_LOG.md` | Repository | — |
| Judgement decisions | Execution plan (K-xx) | Repository | — |
| Highest R- and N- numbers | Those registers, numeric sort | Live at allocation | Never from a number written elsewhere |

**Access.** Read. Write only inside a pull request, and only after approval.

### 3. Sequence of work

**Prepare**

1. Search for an existing entry covering the same thing. If one exists, update
   the proposal, do not duplicate it (idempotent).

**Draft**

2. A **decision** entry: the question, the options, a recommendation with its
   reasoning, the owner seat, what it blocks, and a review date.
3. A **risk** entry: type, risk, trigger, response, owner, review date. A risk
   missing any of these "cannot be accepted into a production gate".
4. An **N-item**: item, reason, owner action.

**Approval gate** — the register's seat approves the entry and the number.

**Execute**

5. Allocate the number from `main` after rebasing; land it in a PR.

### 4. How to validate the result

- No duplicate of an existing entry.
- Every risk has owner, trigger, response and review date.
- No reused N-number. The log already has collisions (N-15..21, N-51, N-52),
  recorded as N-65; do not add another.

### 5. What to return

The drafted entries, the search that proved each is new, and the hand-back
block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| Allocating an R- or N- number | Register's seat |
| Accepting a risk | Owner |
| Closing someone else's N-item | That item's owner |

---

## pm-repo-hygiene-sweep — Branches, drafts and pull requests

### 1. When to use it

- Each sprint; after merges; when branches "disappear"; before a gate review.
- **Re-test when:** the branch-name regex in `tools/repocheck/module.go` changes;
  the connector's PR or branch fields change.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| Branches with head SHAs | Connector | Live | — |
| All PRs (`state=all`) with head ref and head SHA | Connector | Live | — |
| Branch-name rule | `tools/repocheck/module.go` | Repository | Re-derive; do not quote from memory |

**Access.** Read only. Deleting and restoring are executed by DevSecOps
(`dso-branch-and-ref-recovery`) after approval.

### 3. Sequence of work

**Prepare**

1. List branches and all PRs.

**Draft**

2. Classify each item:
   - open draft — and what it waits for;
   - open, ready — and what review it waits for;
   - closed PR whose head branch no longer exists (compare PR head refs with
     the branch list);
   - branch with no PR and no recent commit;
   - branch name failing the regex;
   - open PR whose base moved (it needs `main` merged in or a rebase).
3. Recommend keep, restore or delete for each, with a reason.

### 4. How to validate the result

- Every row cites a PR number or branch and a SHA.
- For every "restore", the SHA equals the PR's recorded head SHA.
- Nothing is recommended for deletion without a recovery SHA beside it.

### 5. What to return

The sweep table and the hand-back block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| Deleting any branch | Owner, per branch |
| Restoring a branch | Owner confirms; DevSecOps executes |
| Closing a PR | Owner |
