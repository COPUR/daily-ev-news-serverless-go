---
name: skillset-agent
description: Catalogue of the agent skillset for the Daily EV News serverless platform - every skill in the six role packs with its ID, owning lane, the G0 row or work package it serves and its trigger phrases; the six-section template every skill follows and how the seven routines for trust map into it; how the packs relate to the existing twelve skills and nine agents, and the model and effort each agent runs at; and the known contradictions in existing agent and skill text, each assigned to a lane. Use it to find which skill answers a request, to check whether a procedure already exists before writing one, or to see which lane owns a discrepancy.
---

# Agent skillset — catalogue

Status: Proposed

Last reviewed: 2026-10-10

Nine skills make up this skillset, each at `.claude/skills/<name>/SKILL.md`:

| Skill | What it is |
| --- | --- |
| `main-constitution-project` | The rules: authority order, the seven routines for trust, approvals, data freshness, idempotency, partial completion, re-test triggers. **Load it first.** |
| `agent-project-manager` | 6 skills — sequence, dispatch, status, logs, repository hygiene |
| `agent-business-architect` | 5 skills — ownership rulings, disposition, requirements, register reconciliation, new contexts |
| `agent-data-architect` | 5 skills — workload manifest, access patterns, store disposition, cutover readiness, contract evolution |
| `agent-application-architect` | 5 skills — composition roots, ports and adapters, seams, archcheck remediation, boundary review |
| `agent-technology-architect` | 5 skills — BOM allocation, benchmark thresholds, cost worksheet, dependency admission, quotas |
| `agent-devsecops` | 6 skills — CI triage, manifest, branch recovery, pre-G0 boundary, safe file delivery, secret and access hygiene |
| `skillset-agent` | This catalogue |
| `how-to-learn-and-develop-skills` | How a skill is born, written, tested, measured, changed and retired; the incident log |

## 1. The six-section template

Every skill has exactly these sections, in this order. The seven routines for
trust are built **into** the sections rather than added beside them, so a
skill that fills its sections correctly has applied every routine.

| Section | Must contain | Routines it carries |
| --- | --- | --- |
| **1. When to use it** | Triggers; what it is *not* for; **Re-test when** — the changes that invalidate it | 7 |
| **2. Required inputs and access** | A table: input, source of truth, **freshness class**, **what to do if missing**; then read / write / never access | 4 |
| **3. The sequence of work** | **Prepare** (automated, read-only) → **Draft** (reconcile, recommend) → **Approval gate** → **Execute**; idempotent or fenced steps marked | 1, 2, 5 |
| **4. How to validate the result** | Checks that would **fail** if the result were wrong; content checks beyond green gates; a worked example where one exists | 5 |
| **5. What to return** | The deliverable and the **hand-back block** (constitution §6.2), including *Not done, why* | 6 |
| **6. What requires approval** | A table: action, approver seat. Every send, purchase, delete, publish, production change, identifier allocation and access grant the skill can reach | 3 |

Skill IDs are lowercase kebab-case with a lane prefix (`pm-`, `ba-`, `da-`,
`aa-`, `ta-`, `dso-`). This is deliberate: no uppercase-letters-dash-digits
pattern, so a skill ID can never be mistaken for a register identifier by
`tracecheck` or by a reader.

## 2. Catalogue

| Skill | Lane | Serves | Use when someone says… | Hands to |
| --- | --- | --- | --- | --- |
| `pm-gate-readiness` | PM | G0, all rows | "what's blocking G0", "punch-list", "can we start IaC" | Every lane |
| `pm-work-package-intake` | PM | Definition of ready | "can we start WP-x.y" | The WP's lane |
| `pm-dispatch-and-serialize` | PM | Multi-agent work | "parallelise", "who does what" | Every lane |
| `pm-status-report` | PM | Sprint reporting | "status", "sprint report" | Owner |
| `pm-decision-and-risk-log` | PM | RAID, N-items, rulings | "log this decision", "is this a risk", a collision | Register seats |
| `pm-repo-hygiene-sweep` | PM | Repository state | "branches disappeared", "stale PRs" | `dso-branch-and-ref-recovery` |
| `ba-fact-ownership-ruling` | BA | Context boundaries | "who owns X", "where does this belong" | DA, AA |
| `ba-capability-disposition` | BA | G0 row 3, WP-0.1 | "disposition", "100% capability report" | PM (K-decisions) |
| `ba-requirement-intake` | BA | G0 row 5, WP-0.3 | "we need X", "new requirement" | TA (BOM), PM (WP) |
| `ba-register-reconciliation` | BA | G0 row 1, WP-0.0 | "the register says… but the code…" | Register seats |
| `ba-bounded-context-proposal` | BA | G0 row 6 (drafting) | "should Publishing be its own context" | Architecture owner |
| `da-workload-manifest` | DA | G0 row 4, WP-0.2 | "tenant skew", "quiet-tenant threshold" | TA (thresholds, cost) |
| `da-access-pattern-design` | DA | P-16, ADR-0003 | "how should we key X" | AA (adapter) |
| `da-store-disposition-and-holdings` | DA | WP-0.1 store half | "where does collection X go" | BA |
| `da-authority-and-cutover-readiness` | DA | G8 (review only) | "migrate", "shadow write", "cutover" | PM, owner |
| `da-contract-evolution` | DA | P-14 | "add a field", "golden failing" | AA |
| `aa-composition-root` | AA | New `cmd/` | "make it runnable", "lift the harness" | TA (BOM row), DSO |
| `aa-port-and-adapter` | AA | Hexagonal checklist | "add a repository / gateway" | DSO |
| `aa-cross-context-seam` | AA | ADR-0026 | "move this fact between contexts" | DA (contract) |
| `aa-archcheck-remediation` | AA | archcheck | "archcheck failed" | — |
| `aa-pr-boundary-review` | AA | Review | "review this PR's structure" | Owner (to post) |
| `ta-bom-allocation` | TA | BOM, `deployable-bom` | "allocate a BOM ID" | Register seat |
| `ta-benchmark-thresholds` | TA | G0 row 7, WP-0.5 | "cold-start target", "benchmark plan" | PM |
| `ta-cost-worksheet` | TA | G0 row 11, WP-0.4 | "what will it cost" | BA, PM |
| `ta-dependency-admission` | TA | Inventory | "go get", "add a module" | DSO |
| `ta-quota-and-limits-check` | TA | NFR-CAP | "will this hit a quota" | PM (quota WP) |
| `dso-ci-failure-triage` | DSO | CI | "CI is red", "why is go-quality failing" | The owning lane |
| `dso-manifest-regeneration` | DSO | Serialization point | "manifest", "artifact-integrity red" | — |
| `dso-branch-and-ref-recovery` | DSO | Repository state | "restore deleted branches" | Owner |
| `dso-pre-g0-boundary-check` | DSO | G0 lock | "can I add IaC", workflow changes | Owner |
| `dso-safe-file-delivery` | DSO | Owner's terminal | long commands, large-file edits | Owner |
| `dso-secret-and-access-hygiene` | DSO | P-20 | secrets, access grants | Owner, security |

## 3. G0 coverage

| G0 row | Evidence | Skill that drafts it | Who accepts |
| --- | --- | --- | --- |
| 1 | Reconciled package on `main` | `ba-register-reconciliation`, `dso-manifest-regeneration` | G0 reviewers |
| 2 | PR #2 dispositioned | `pm-decision-and-risk-log` | Architecture owner |
| 3 | 100% capability disposition | `ba-capability-disposition` | G0 reviewers |
| 4 | Signed workload dataset manifest | `da-workload-manifest` | Data owner signs; G0 reviewers accept |
| 5 | Requirements register with named owners | `ba-requirement-intake` | G0 reviewers |
| 6 | ADR dispositions | `ba-bounded-context-proposal` drafts; nothing here accepts | The ADRs' named reviewers |
| 7 | Compute/TCO benchmark | `ta-benchmark-thresholds` | G0 reviewers |
| 8 | First-context go/no-go | `pm-decision-and-risk-log`, `da-authority-and-cutover-readiness` | Named owner |
| 9 | Views under the pinned renderer | **No skill** — waits on ADR-0020 | Architecture owner |
| 10 | Named people for every RACI row | **No skill, by design** — only the owner can name people | Owner |
| 11 | Low/base/peak cost worksheet | `ta-cost-worksheet` | G0 reviewers |
| 12 | Licence decision | **No skill, by design** | Owner |

## 4. How this relates to what already exists

### 4.1 Agents in `.claude/agents/`

| Agent | Pack it loads | Model, effort (§4.3) | Note |
| --- | --- | --- | --- |
| `ev-business-architect` | `agent-business-architect` | `sonnet`, high | The agent's refusals stand; the pack adds procedures |
| `ev-data-architect` | `agent-data-architect` | `opus`, high | Same |
| `ev-application-architect` | `agent-application-architect` | `opus`, high | Same |
| `ev-technology-architect` | `agent-technology-architect` | `opus`, high | Same |
| `ev-sre-devsecops` | `agent-devsecops` | `sonnet`, medium | Same |
| `ev-project-manager` | `agent-project-manager` | `sonnet`, medium | Sequences and dispatches; decides nothing. Its queue is still squad SQ-DEC's |
| `ev-test-engineer` | — | `sonnet`, high | Its text is already procedural; no pack needed |
| `ev-ui-designer`, `ev-ux-researcher` | — | `sonnet`, medium | Outside these six roles |

`ev-gate-evidence-steward` was drafted on 2026-09-22 and never landed. Its scope
overlaps `pm-gate-readiness`, `da-workload-manifest`,
`ta-benchmark-thresholds` and `ta-cost-worksheet`. Decide whether it lands as
the lane that *authors* evidence documents, or is retired in favour of these
packs. Both is the wrong answer.

### 4.2 The twelve existing skills

The packs call them rather than repeating them.

| Existing skill | Called by |
| --- | --- |
| `ev-multi-agent-ownership` | `pm-dispatch-and-serialize`, `aa-pr-boundary-review` |
| `ev-newsroom-domain-map`, `ev-ddd-context-design` | Every `ba-` skill |
| `ev-saas-tenancy-models` | `ba-requirement-intake`, `da-access-pattern-design` |
| `ev-hexagonal-boundaries`, `ev-scope-first-go` | Every `aa-` skill |
| `ev-dependency-admission` | `ta-dependency-admission` |
| `ev-aws-well-architected` | Every `ta-` skill |
| `ev-change-governance` | Every skill that opens a PR |
| `ev-architecture-principles` | Every skill; principles are cited by ID |
| `ev-architecture-audit` | `aa-archcheck-remediation`, `ba-register-reconciliation` |
| `ev-source-policy-acquisition` | `ba-fact-ownership-ruling` for Acquisition |


### 4.3 Model and effort routing

Each agent's `model` and `effort` are set in its frontmatter. Before 2026-10-10,
six of the eight agents said `inherit` and ran at whatever the calling session
ran at, usually the most capable model. The tier now follows the
**decision the lane makes**, not the lane's seniority. It is set by two
questions: how expensive is a wrong answer, and can it be undone?

| Tier | Model, effort | Used for | Agents |
| --- | --- | --- | --- |
| Judgment | `opus`, high | Rulings that set authority, a key, a seam, a BOM row or a number other work is measured against; wrong answers are expensive or irreversible (P-01, P-04) | `ev-data-architect`, `ev-application-architect`, `ev-technology-architect` |
| Analysis | `sonnet`, high | Reasoning a person or a judgment-tier lane reviews before it binds: requirements, ownership proposals, fixture design | `ev-business-architect`, `ev-test-engineer` |
| Procedure | `sonnet`, medium | Following a written procedure: CI triage, manifest regeneration, dispatch, status, journeys, screens | `ev-sre-devsecops`, `ev-project-manager`, `ev-ux-researcher`, `ev-ui-designer` |
| Sweep | `haiku`, low | Read-only inventory with no judgment: listing branches, PRs or files, finding references, comparing a file to a known baseline | No named agent. The built-in `Explore` agent, or a per-call `model: haiku` |

`fable` is not assigned by default. Use it only for a task the owner names.

**Escalation is mandatory.** A task that touches anything AGENTS.md sends to
named reviewers runs at `opus`, whatever its lane's default. That list is
security, authority, migration, IAM, identity, external publication and model
capabilities. The caller passes the model on that invocation. A per-call
model or effort overrides the frontmatter. A task is never routed *below* its
lane's default.

A model choice never stands in for an approval. Constitution §3 still decides who
approves, at every tier.

**Economy rules.** These cut spend without lowering any check.

1. **Gather by lane.** Send each lane one brief per work package, carrying all of its
   questions. Do not send one call per question. To continue a lane, message
   the agent that already holds the context. Do not spawn a new one.
2. **Sweeps come back as conclusions.** Fan-out searches run on the sweep tier and
   return what they found, not the files they read.
3. **Verify once.** Each agent runs the narrowest check for its own slice. The
   integrating session runs `make verify` once per pull request, then
   regenerates the manifest last.
4. **Serialization points run once.** The integrator handles identifier
   allocation, the review log and the manifest after the slices land
   (`pm-dispatch-and-serialize` step 5). No agent does them in parallel.
5. **Do not fan out a single slice.** One context and one coherent change is one
   agent, or none (`ev-multi-agent-ownership`).
6. **Record what ran.** The dispatch table names each task's tier, and the
   hand-back says which model and effort did the work. Economy claims are
   then evidence, not impressions (P-04).

## 5. Known contradictions in existing text

Found while reading the existing agents and skills on `main` at `bf57f43`. Each
is a stale-data finding (constitution §4.4) with a lane assigned to reconcile
it. None has been fixed.

| # | Contradiction | Lane |
| --- | --- | --- |
| 1 | **`FN-WRK-31` means `pipeline-worker` in the BOM and `media-storage-worker` in six other files on `main`** | TA with PM (an R-25 event) |
| 2 | `ev-change-governance` says "ADR-0001..0021 are allocated"; `main` holds ADR-0001..0033 | BA |
| 3 | `ev-change-governance` calls DIA-039 "the Media view"; the business-architect agent lists it as unapplied | BA |
| 4 | 47 versus 48 collections (the data- and business-architect agents disagree, as does the Node document with itself) | DA |
| 5 | IAM: the application agent gives "keys, tables and IAM" to Data; Data refuses "IAM policy text"; Technology owns the least-privilege role | PM (decision log) |
| 6 | A boundaries-rule change needs "its ADR in the same PR" (application agent) versus a reason citing "principle, ADR or requirement" (`ev-hexagonal-boundaries`) | AA |
| 7 | `ev-scope-first-go`: `cmd` "builds … AWS clients"; `ev-dependency-admission`: AWS modules "never in … `cmd`" | TA with AA |
| 8 | A new `cmd` needs an "IaC function" in the same PR, while IaC is locked pre-G0 | TA — record the function name as a proposal |
| 9 | A clean-clone `make verify` called "G1 evidence" and also "not evidence" | PM |
| 10 | The data agent quotes "131 findings"; the business agent forbids quoting counts | DA |
| 11 | `scope sk.DataScope` required (application agent) versus `TenantContext` or `DataScope` accepted (skills) | AA |
| 12 | Incomplete lists: the code tier omits `contracts/`; banned names omit `misc` and `lib`; sentinels omit `default-tenant` | AA with DSO |
| 13 | Dead paths cited: `tools/archcheck/check.go`, `tools/archcheck/config.go`, `tools/repocheck/checks.go` | DSO |
| 14 | Two forbidden-dependency lists with different contents | TA |
| 15 | The application agent says one composition root exists; there are two | AA |
| 16 | The execution plan's "twelve judgement decisions" lists eleven | PM |

## 6. Where they live

Each skill is `.claude/skills/<name>/SKILL.md` with `evals/evals.json` beside
it — the same layout as the twelve existing skills — so they load
automatically in a Claude Code session in the repository. They sit outside
`docs/`, so `tracecheck` does not scan them. The artifact manifest does cover
them and is regenerated last whenever one changes.

Each `evals.json` carries one case per skill: the known-bad case the skill
exists to catch (`how-to-learn-and-develop-skills` §4.1). The other five cases
per skill (§4.2) are not written yet.
