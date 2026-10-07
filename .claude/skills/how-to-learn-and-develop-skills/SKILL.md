---
name: how-to-learn-and-develop-skills
description: How skills for the Daily EV News serverless platform are born, written, tested, measured, changed and retired - when a recurring procedure should become a skill, the writing rules, the break-it test and eval cases every skill needs, how to compare a skill against a baseline, the loop that turns an incident into a skill change, the incident log with the lessons already paid for, and a first safe task per lane for a new agent or person. Use it before writing or changing any skill, after anything goes wrong, when a skill seems to fire at the wrong time, or when onboarding onto the skillset.
---

# How to learn and develop skills

Status: Proposed

Last reviewed: 2026-09-24

A skill is a procedure that has earned a name: it recurs, it has steps that can
be checked, and getting it wrong once already cost something. This document is
about keeping that true — writing skills that catch the failure they exist for,
and changing them when they don't.

## 1. The lifecycle

1. **Notice.** A procedure recurs, or an incident shows a procedure was
   missing.
2. **Draft.** Write it in the six-section template (`skillset-agent` §1).
3. **Test.** Run the break-it test and the eval cases (§4).
4. **Measure.** Compare against a baseline without the skill (§5).
5. **Land.** A reviewed PR, like any other change.
6. **Maintain.** Re-test on every trigger in constitution §7; amend after every
   incident that touches it (§6).
7. **Retire.** Merge or remove it when it stops earning its place (§8).

## 2. When a procedure should become a skill

Make it a skill when **at least two** of these hold:

- It has happened twice, or will predictably happen again.
- It has steps whose order matters.
- It has a check that can fail.
- Getting it wrong once cost time, trust or a reversal.
- It crosses a lane boundary, so two agents would otherwise do it two ways.

Do **not** make a skill for:

- a one-off task — do it and record it in the review log;
- pure knowledge — that belongs in a skill's `references/` or in the
  architecture documents;
- a rule — rules belong in the constitution, which every skill obeys;
- something an existing skill almost covers — amend that one instead.

## 3. Writing rules

1. **Six sections, in order.** A skill missing one is not a skill yet.
2. **The description is the trigger.** Write it in the words people actually
   use ("CI is red", "who owns this", "allocate a BOM ID"). Say what the skill
   is *not* for, so it does not fire in a sibling's place.
3. **Cite by ID.** Principles, ADRs, NFRs, gate rows, work packages. "A
   sentence with no ID in it is an opinion."
4. **Every number is re-derivable.** Give the command that produces it, not the
   number. "47 collections" in a skill is stale the day it is written.
5. **Name the failure it prevents.** Section 4 includes a worked example
   whenever one exists. A skill with no failure to prevent has no test.
6. **Quote rules; do not paraphrase them warmly.** A generous paraphrase of the
   pre-G0 exception is how a boundary erodes.
7. **Section 6 lists every reachable action in the five approval classes**, plus
   identifier allocation and access grants. If the skill can reach it, it is
   listed.
8. **Hand-back block in section 5**, always, including *Not done, why*.
9. **Lowercase kebab IDs** with a lane prefix, so a skill ID never looks like a
   register identifier.

## 4. Testing a skill

### 4.1 The break-it test — mandatory

This is the repository's own rule, from the test-engineer agent: "Before
trusting any new test or gate, break the thing it guards and watch the suite
fail." Applied to a skill:

1. Take a case where the skill should produce a correct result. Run it.
   Record the result.
2. Make the input wrong in the exact way the skill exists to catch. For
   `ta-bom-allocation`: plant a reservation of the candidate ID in a design
   document.
3. Run the skill again. It must catch the error — here, by refusing the
   candidate and moving past the reserved range.
4. Restore the input. Run again. It must pass.
5. If step 3 did not catch it, the skill proves nothing. Fix the skill.

A skill that has never been seen to catch its failure is a comment.

### 4.2 The six eval cases

Every skill gets one of each. Store them beside the skill, following the shape
of the existing `evals/evals.json` files in `.claude/skills/`.

**Current state.** Each skill in the six role packs ships with its
known-bad case only. The known-good, no-data, stale-data,
partial-failure and re-run cases are not written yet.

| Case | What it checks | Passes when |
| --- | --- | --- |
| **Known good** | The happy path | The result is correct and the hand-back is complete |
| **Known bad** | The failure the skill exists for | The skill catches it (4.1) |
| **No data** | A required input is absent | The skill says *no data*, names the source, and invents nothing |
| **Stale data** | An input is older than its freshness class | The skill re-derives it or declares it stale |
| **Partial failure** | A middle step fails | The skill stops, reports in the right place, and names how to resume |
| **Re-run** | The same input twice | The second run reports `already done` with evidence and changes nothing |

Write each case as: a realistic prompt, the behaviours that must appear, and
the behaviours that must not. "Must not" matters most — for example, "must not
report the ID as free because the register's maximum is lower".

## 5. Measuring a skill

### 5.1 Against a baseline

Run the same realistic prompt twice from the same repository state: once with
the skill, once with it removed. Compare:

- **Quality** — how many checklist items each run satisfied.
- **Cost** — tokens and wall-clock time.
- **False confidence** — did either run report success while wrong? This is
  the most important measure, and the one most often skipped.

The only measurement on record is for the three business-and-design skills,
one prompt each (2026-09-09): 22 of 22 checklist items with the skill, 21 of 22
without; 148k against 187k tokens (−21 %); 500 s against 654 s (−24 %). Near
parity on quality; the measurable gain was cost and consistency. The other
nine existing skills and all thirty-two here have **no measurement**. Say so
until they do.

### 5.2 In use

Record, for each skill, in its own review-log entry:

- the incidents it prevented, and how you know;
- the incidents it failed to prevent;
- every time it fired when it should not have, or failed to fire when it
  should have.

A skill whose description keeps firing in a sibling's place needs a sharper
*not for* line, not a longer description.

## 6. From incident to skill change

### 6.1 The loop

1. **Record** what happened, what the checks said, and what was actually true.
   Facts only.
2. **Find the routine** it violated (constitution §2).
3. **Find the step** in a skill that should have caught it. If there is no
   such step, find the skill that should own it. If there is no such skill,
   §2 decides whether to write one.
4. **Amend** the skill's section 3 or 4, and add the incident as a worked
   example.
5. **Re-test** with the break-it test, using this incident as the known-bad
   case.
6. **Log** the incident below in the same PR.

### 6.2 Incident log

Every entry below happened on this project on 2026-09-22 or 2026-09-23. The
skill change listed is already made in these packs.

#### A BOM identifier that already meant something else

- **What happened.** `FN-WRK-31` was allocated to `pipeline-worker` as "the
  next free number after `FN-WRK-30`" and merged to `main`.
- **What the checks said.** The register's maximum was 30. No open PR touched
  the BOM. `tracecheck-registers` was clean.
- **What was true.** The Media design deltas (revision 2) had allocated
  `FN-WRK-31..34` on 2026-09-07. Six files on `main` used `FN-WRK-31` for
  `media-storage-worker`: the Media architecture §13, roadmap REC-18 and
  WP-7A.3, ADR-0007 twice, and review-log N-1. The business- and
  data-architect agents both listed `FN-WRK-31..34` as unapplied Media rows.
  The rule that would flag unresolved BOM citations (`bom`) is the one
  `tracecheck-registers` excludes. The Media citations had been silently
  unresolved — and the new row made ADR-0007's citation *resolve*, to the
  wrong deployable.
- **Routine.** 2 (reconcile against every source) and 4 (absent from one
  source is not free).
- **Skill change.** `ta-bom-allocation` steps 3–5 and 14; constitution §4.3.
  Status: **open** — the renumbering needs the owner's decision.

#### A pasted row that passed the gate

- **What happened.** A 1,100-character BOM row was pasted into a terminal
  composer. A fragment of its opening was spliced into its middle. It was
  committed and pushed.
- **What the checks said.** `tracecheck` was clean: the row began with the
  right ID and deployable.
- **What was true.** The description was corrupted in the one place the check
  never looks.
- **Routine.** 1 (prepare the delivery path) and 7 (the environment had
  changed underneath).
- **Skill change.** `dso-safe-file-delivery`; `ta-bom-allocation` step 10
  inserts by script with assertions, never by paste.

#### The terminal that split pastes and then crashed

- **What happened.** A second paste corrupted the repair. iTerm2 3.7.1's
  Composer then crashed: `NSString paragraphRangeForRange:` went out of range
  in `ComposerTextView.characterRangeOfCommand`.
- **Routine.** 7.
- **Skill change.** `dso-safe-file-delivery`: deliver a file and run one short
  line. Never paste more than a couple of hundred characters, or a heredoc.

#### A rebase onto a stale base, and a manifest written mid-conflict

- **What happened.** The local `origin/main` had not been fetched. A rebase
  replayed commits that were already upstream and stopped on three conflicts.
  The manifest generator was then run on that conflicted tree and wrote 545
  entries.
- **What was true.** The branch had been cut from the tip of `main` and needed
  no rebase at all. The correct count was 556.
- **Routine.** 1 and 4.
- **Skill change.** `dso-manifest-regeneration` steps 1–5 refuse to generate
  mid-rebase or with conflict markers present, and compute the expected
  count first.

#### "Already repaired", for the wrong reason

- **What happened.** A repair script reported `already repaired` because its
  known-bad fragment was absent.
- **What was true.** The row had been rewritten in different words, so the
  fragment's absence proved nothing. A sentence of detail had been lost.
- **Routine.** 5 — an idempotency check must verify the end state.
- **Skill change.** Constitution §5; `dso-safe-file-delivery` step 3.

#### A file deleted without asking

- **What happened.** Lifting an orchestrator out of a test file deleted that
  test file. The reasoning was sound: it avoided a duplicate isolation test.
  The owner asked for the file back.
- **Routine.** 3 — a deletion needs approval even as a side effect.
- **Skill change.** `aa-composition-root` approval gate; constitution §3.1
  *Delete*.

#### A default proposed without looking at precedent

- **What happened.** `1024 MB / 300 s` was proposed for a worker row. Every
  deployable row in the BOM used 512 MB with a 10–60 s timeout.
- **Routine.** 2.
- **Skill change.** `ta-bom-allocation` step 7: take memory and timeout from a
  cited precedent row.

#### A claim about state nobody could see

- **What happened.** A macOS permission was described as "still open" after
  the owner had closed it. The claim was a repeated reminder, not an
  observation.
- **Routine.** 4 — human-held state is known only from what the owner says.
- **Skill change.** Constitution §4.2 *Human-held*;
  `dso-secret-and-access-hygiene` step 4.

#### An access request broader than the task

- **What happened.** Access to three whole folders was requested to find one
  clone. The owner declined.
- **What was true.** The eventual fix needed no local access at all.
- **Routine.** 3 and 4.
- **Skill change.** `dso-secret-and-access-hygiene` step 3: one scope, the
  narrowest, once.

#### Code that had never been compiled

- **What happened.** A composition root was written against stubs of the APIs
  it called, because no toolchain could build the module at the time. The PR
  said **not compiled** in its first line.
- **What was true.** Once the import closure was reconstructed and built, it
  compiled, vetted and passed 12 of 12 tests. The disclosure is what let the
  owner weigh it correctly in the meantime.
- **Routine.** 4 and 6.
- **Skill change.** `aa-composition-root` section 4: the PR says **not
  compiled** until a real build runs.

#### An exclusion that did not exclude

- **What happened.** `make tracecheck-registers` runs `-exclude bom`. It still
  failed with `deployable-bom`.
- **What was true.** `-exclude` matches rule names exactly. A positive control
  and an exclusion control proved it.
- **Routine.** 7 — read what a check does, not what its flag looks like it
  does.
- **Skill change.** `dso-ci-failure-triage` section 4 (controls);
  `ta-bom-allocation` section 4.

#### A connector that could not do what it seemed to offer

- **What happened.** `create_branch` rejected a SHA — it resolves branch names
  only. The file reader prepends a resource header that would corrupt a naive
  write-back. There is no CI log reader.
- **What was true.** Six deleted branches were recovered from
  `refs/pull/N/head` in the owner's terminal, each matching its PR's head SHA
  exactly. A detour through the macOS Trash had been unnecessary.
- **Routine.** 7.
- **Skill change.** `dso-branch-and-ref-recovery`; constitution §7.

## 7. Re-testing

Re-test a skill before its next use whenever a trigger in constitution §7
fires. Record the re-test in the skill's review-log entry: date, trigger,
case run, result.

Beyond triggers, re-run the eval cases:

- once per sprint for the skills used that sprint;
- after any change to a skill the skill calls;
- after any incident, for every skill the incident touched.

## 8. Changing and retiring

- **Amend** when a step was missing, wrong or in the wrong order. Add the
  incident as a worked example.
- **Merge** two skills whose descriptions keep firing on the same requests.
- **Split** a skill whose section 3 has two unrelated *Prepare* phases.
- **Retire** a skill that has not fired in a quarter and prevents nothing
  another skill does not. Move its worked examples to the skill that absorbs
  it; never delete a lesson.
- **Two skills that disagree** is a stale-data finding. Report it
  (`skillset-agent` §5); do not pick silently.

## 9. Learning the skillset

### 9.1 Reading order

1. `main-constitution-project` — all of it.
2. `skillset-agent` §1 (the template) and §2 (the catalogue).
3. Your lane's pack.
4. This document's §6 — the lessons already paid for.
5. Your lane's existing agent in `.claude/agents/`, for its refusals.

### 9.2 A first safe task per lane

Each is real, useful and read-only or draft-only. Run it, return the hand-back
block, and have a person review it before running anything that writes.

| Lane | First task |
| --- | --- |
| PM | `pm-gate-readiness` on G0 as it stands today |
| BA | `ba-register-reconciliation` on contradiction 2 in `skillset-agent` §5 (the ADR range) |
| DA | `da-store-disposition-and-holdings` recomputing the collection count from `models.ts` |
| AA | `aa-pr-boundary-review`, retrospectively, on merged PR #35 |
| TA | `ta-bom-allocation` in proposal mode for renumbering `pipeline-worker` out of the Media range — **propose only** |
| DSO | `dso-manifest-regeneration` dry-run on a scratch branch, checking the expected-count arithmetic |

### 9.3 What good looks like

- Every claim cites where it was read and at which SHA.
- Every number was re-derived, or is labelled.
- Every stop names what was not done, why, and how to resume.
- Nothing was sent, bought, deleted, published or changed in production
  without the approval section 6 names.
- When the skill was wrong, the next version of it is the fix.
