# The agent harness: model tiers, routing and batched work

Status: Proposed developer harness; it is not product architecture and nothing here is deployed, authoritative or gate evidence

Last reviewed: 2026-10-10

The harness is how work on this repository is done by Claude Code sessions and
the project subagents in `.claude/agents/`, guided by the skills in
`.claude/skills/`. This document is the authority for three things the agent
files and skills only implement:

- which **model tier** each agent runs on, and at which reasoning **effort**;
- which tier a **task class** goes to, whoever asks for it;
- how tasks are **gathered into batches**, so the most expensive context in a
  run is loaded once and the cheapest tier that its checks can make safe does
  the work.

Rules every agent obeys about tiers and spend are in `main-constitution-project`
§13; the dispatch procedure that applies this document is
`pm-dispatch-and-serialize` in `agent-project-manager`. A change to a tier is
made here first and in the agent file second, in the same pull request
(`AGENTS.md`, *Skills*). `scripts/verify_artifacts.py` refuses a disagreement
between the two (§8).

## 1. Tiers

An agent file names a tier by its Claude Code family alias. Claude Code
resolves the alias to the current model of that family. A versioned model
identifier would pin an agent to one release and go stale with the next, so
the agent files never carry one.

| Tier | Alias | Cost rank | What it is for | What it must not be given |
| --- | --- | --- | --- | --- |
| Clerk | `haiku` | Lowest | Gathering facts with a command that re-derives them; mechanical edits a deterministic check verifies (a manifest regeneration, a list the verifier flagged) | Judgment: a ruling, a design, an approval-class draft, anything no check can verify |
| Builder | `sonnet` | Middle | Implementation with tests; reviews against a written checklist; plans; requirements and register work; UI and UX | The final word on authority, migration, tenant isolation design, identity, security or model capability |
| Deep | `opus` | Highest of the three | Decisions that are expensive to get wrong and that no check can settle: authority and migration, contract evolution, isolation design, security and identity, and ADR drafts for acceptance | Mechanical work, inventories, status reports |

Two values are deliberately unused. `inherit` makes an agent's cost whatever
the calling session happens to run on, so the roster would decide nothing.
`fable` is priced above the deep tier, and no task class here has shown
headroom it would buy. Adding either is a change to this table first.

The ranking is stable from release to release; the prices are not. Re-derive
the current prices before planning spend: in a session, load the `claude-api`
skill and read its model table. Do not copy a price into this repository.

An alias resolves per platform. On the Anthropic API all three tiers resolve
to models that take every effort level. On Amazon Bedrock, Google Cloud and
Microsoft Foundry, `sonnet` and `haiku` can resolve to older models that take
no effort setting, so `effort` may not apply there. Check Claude Code's model
configuration page for the platform in use before relying on an effort level.

**Delegate by name.** An agent's `model` and `effort` apply only when a
session starts it by name, as a subagent of that type. A fork runs on the
calling session's own model and ignores the roster. A fork is the cheaper
choice only for a short task that needs what the session has already read,
because it reuses the session's prompt cache.

The **main session** is the person's choice. The guidance is to run it at the
builder tier on implementation days and at the deep tier on design and ADR days,
and to delegate reading-heavy work to the clerk tier either way (§4 rule 2).

## 2. Roster

`scripts/verify_artifacts.py` reads this table. Every agent in
`.claude/agents/` has exactly one row, and its `model` and `effort` frontmatter
must equal the row.

| Agent | Lane | Tier | Effort | Writes | Why this tier |
| --- | --- | --- | --- | --- | --- |
| `ev-data-architect` | Data | `opus` | `high` | No | Authority, migration safety and contract evolution: the costliest decisions to get wrong, and no check settles them (P-01, ADR-0026) |
| `ev-application-architect` | Application | `sonnet` | `high` | No | Seams and boundaries: `archcheck` verifies most of a review mechanically; a new context or seam escalates (§3) |
| `ev-business-architect` | Business | `sonnet` | `high` | No | Requirements and ownership rulings are proposals the owner accepts; register reconciliation is search-heavy |
| `ev-technology-architect` | Technology | `sonnet` | `high` | Yes | BOM, NFR and cost work is reconciliation against registers that `tracecheck` and the full reservation search verify |
| `ev-sre-devsecops` | DevSecOps | `sonnet` | `medium` | No | CI triage and delivery questions end in a command whose output decides them |
| `ev-test-engineer` | Testing | `sonnet` | `high` | No | Test design decides what would fail; the break-it test verifies it |
| `ev-ui-designer` | UI | `sonnet` | `medium` | Yes | Layout and copy, reviewed by a person against the wire contract |
| `ev-ux-researcher` | UX | `sonnet` | `medium` | No | Journeys and inventories derived from aggregates, reviewed by a person |
| `ev-project-manager` | Project manager | `sonnet` | `medium` | No | Sequence, dispatch and status: reading-heavy and checkable; it decides nothing |
| `ev-go-implementer` | Implementation | `sonnet` | `medium` | Yes | One scoped slice in one context with its tests, verified by `make verify`; raise to `high` after a failed check |
| `ev-repo-clerk` | Clerk | `haiku` | `low` | Yes | Inventories and verifier-driven mechanical edits, each with the command that verifies it |

## 3. Routing by task class

A task goes to the tier its class names, whichever agent or session asks for
it. The Agent call's own `model` and `effort` parameters override an agent's
frontmatter for that call, and that override is how escalation is done. Two
environment variables beat both, so check them when a run's tier looks wrong:
`CLAUDE_CODE_EFFORT_LEVEL` fixes every effort, and
`CLAUDE_CODE_SUBAGENT_MODEL_FORCE` with `CLAUDE_CODE_SUBAGENT_MODEL` fixes every
subagent's model.

| Task class | Examples | Agent | Tier, effort | Accepted when |
| --- | --- | --- | --- | --- |
| Inventory | Branches and PRs, register maxima, N-items still open, "which files cite X" | `ev-repo-clerk` | `haiku`, `low` | Every fact carries the command that re-derives it |
| Verifier-driven edit | Manifest regeneration, link fixes, list renumbering the verifier names | `ev-repo-clerk` | `haiku`, `low` | The same verifier passes |
| Status and plan | `pm-status-report`, `pm-dispatch-and-serialize` | `ev-project-manager` | `sonnet`, `medium` | Every claim links its evidence |
| Implementation | A Go change in one context with Tenant A, Tenant B and platform fixtures | `ev-go-implementer` | `sonnet`, `medium` | `make verify` passes and the break-it test was run |
| Test design | Fixtures, isolation, fuzz targets | `ev-test-engineer` | `sonnet`, `high` | The new test was seen to fail first |
| Checklist review | `aa-pr-boundary-review`, archcheck remediation | `ev-application-architect` | `sonnet`, `high` | `archcheck` passes and the checklist is answered item by item |
| Requirements, registers, BOM, cost | `ba-` and `ta-` skills | Lane agent | `sonnet`, `high` | `tracecheck` and the full reservation search |
| High consequence | Authority, migration, contract evolution, isolation design, identity, IAM, security, model capability, an ADR drafted for acceptance | `ev-data-architect`, or the drafting lane escalated | `opus`, `high` | The named human reviewers; nothing here accepts |
| UI and UX | Screens, flows, copy | Lane agent | `sonnet`, `medium` | A person's review |

**Escalation.** A result that fails its acceptance check is retried once, one
step up: effort first, then tier. A second failure stops and reports with the
hand-back block (constitution §6.2). Nothing starts above its class's tier
just in case.

**De-escalation.** A deep-tier agent that finds its task is mechanical hands it
to the clerk with the command that verifies it, rather than doing it itself.

## 4. Gathering work: batching rules

1. **One context, one brief.** Tasks that read the same sources go to one agent
   run as one batch, so the sources are loaded once. Partition by bounded
   context, never by layer (`ev-multi-agent-ownership`).
2. **Read cheap, decide dear.** The clerk reads the raw sources and returns a
   compact table of facts with the commands behind them. The builder or deep
   tier decides from that table, re-reading a raw source only to confirm a
   fact the decision turns on.
3. **Keep the prefix stable.** Briefs in one batch share their opening (lane,
   reading list in the same order, rules) and differ only at the end, so the
   prompt cache is reused. A cache belongs to one model, so a batch does not
   switch tiers part-way through the same context. A subagent's cache lives
   five minutes by default, so a batch's runs go back to back.
4. **Parallel only when independent.** Fan-out pays for every agent to
   re-establish context. Run agents in parallel only for independent contexts
   with no shared serialization file (constitution §9); otherwise serialize.
5. **Verify cheaply, then trust.** A cheaper tier's output is accepted only
   with the deterministic check its class names (§3). The brief states the
   check.
6. **Effort before tier.** Start every agent at its roster effort. Raise effort
   on a failed check before raising the tier (§3).
7. **Say the size first.** A batch states its size class before it starts.
   **S** is one clerk run and at most one builder run. **M** is up to three runs
   in one context. **L** is a fan-out across contexts or more than one deep-tier
   run. An L batch needs the owner's go-ahead first; spend above a budget the
   owner has recorded is a *Purchase* (constitution §3.1).
8. **Measure what was spent.** After a batch, record in its review-log entry
   the runs, their tiers and efforts, the tokens each reported, and whether
   each passed its check first time (`how-to-learn-and-develop-skills` §5).

## 5. The brief

Every agent run gets a brief in this order. The stable part comes first, so
rule 3 holds.

1. **Lane and context.** The roster row and the bounded context.
2. **Read, in this order.** The sources, the same list for every brief in the
   batch.
3. **Facts handed in.** The clerk's table, or none.
4. **The task.** One task, or the batch's tasks in one list.
5. **May change / must propose.** Files and decisions, explicitly.
6. **Checks.** The acceptance check from §3, as a command.
7. **Size and stop.** The size class, and the point at which to stop and
   report.
8. **Report.** Where partial completion goes (constitution §6).

**Read at a pinned commit.** Name the commit the sources are read at, and
have the agent read them with `git show <sha>:<path>` and
`git grep <pattern> <sha>`, never from the working tree. Two things make the
working tree unsafe to read. Another session may be editing it while the
agent runs. And an agent started with worktree isolation gets a checkout of
`main`, not of the branch being integrated, so a source that exists only on
that branch is missing. The first branch inventory under this harness lost
its reading list that way (review log, 2026-10-10).

## 6. Budgets

The owner records budgets; the harness proposes them. Until a budget is
recorded for a size class, an S or M batch proceeds and reports its spend, and
an L batch waits for the owner (§4 rule 7). A budget is recorded as a dated
review-log entry naming the size class and the limit, so the next agent can
re-derive it.

## 7. Re-testing a lane on a new tier

A tier or effort change is a re-test trigger (constitution §7). Before the
changed agent's result is trusted, run its lane's known-bad eval case
(`.claude/skills/<pack>/evals/evals.json`) on the new tier and record the
outcome in the review log. The tiers in §2 were set on 2026-10-10. No lane has
been measured on its new tier yet; say so until one has.

## 8. Enforcement

`validate_agent_roster` in `scripts/verify_artifacts.py`, run by
`make verify`, fails when:

- an agent file has no `model` or no `effort` line, or names `inherit`, an
  unknown alias or a versioned model identifier;
- an agent file's `model` or `effort` differs from its row in §2;
- an agent file has no row in §2, or a row in §2 has no agent file.

The tests are in `scripts/test_verify_artifacts.py` (`AgentRoster`).
