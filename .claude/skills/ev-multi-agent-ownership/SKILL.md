---
name: ev-multi-agent-ownership
description: How to split work across several agents or sessions working on this platform at once - using the bounded-context map as the work-partitioning map, deciding what one agent may change alone versus what needs a coordinated change, handing off through contracts instead of internals, avoiding the serialization points (shared kernel, ID allocation, the artifact manifest) that make parallel work collide, and knowing when parallelising is the wrong call. Use this whenever you plan to fan work out to subagents or parallel sessions, are asked to parallelise or divide up a piece of work, coordinate with another agent or session, review work produced by several agents, or the user mentions multiple agents, swarms, fan-out, teams of sessions, or "who should do what".
---

# Dividing work across agents along context boundaries

Companion skills: `ev-newsroom-domain-map` (the contexts themselves),
`ev-ddd-context-design` (how a boundary is decided),
`ev-change-governance` (branches, IDs, pull requests, the manifest).

Several agents working the same repository is not the same problem as
several agents working one file faster. The bounded-context map already
encodes which parts of this system can change independently — it was drawn
so that a change inside one context does not force a change inside another.
That makes it the correct partitioning of *work*, and it means the useful
question is not "how do we split this task" but "which contexts does this
task actually touch".

## Partition by context, not by file or by layer

Give each agent one bounded context and the whole vertical slice inside it:
domain, application, adapters, tests, fixtures, and the document sections
that describe it. An agent that owns a slice can finish something.

The two tempting alternatives both fail:

- **By layer** ("you do domain, you do adapters") produces agents that
  cannot verify their own work, because a layer alone has no behaviour to
  test. Every agent then blocks on every other.
- **By file** produces conflicts on exactly the files everyone needs, and
  nobody holds enough context to make a coherent decision.

When a task genuinely spans contexts — a new fact flowing from Acquisition
to Content to Publishing — split it along the *crossings*: the supplier's
agent publishes the contract, the consumer's agent consumes it, and the
contract is agreed before either starts. That is the same discipline two
teams would use, and for the same reason.

## What one agent may change alone

| Change | Alone? | Because |
| --- | --- | --- |
| Anything inside one context's `internal/<context>/**` | Yes | The boundary exists precisely so this is safe |
| That context's tests, fixtures and golden files | Yes | They belong to the slice |
| A new adapter behind an existing port | Yes | The port is the contract; the adapter is an implementation |
| A document section owned by that context | Yes | With the review-log entry the governance skill requires |
| `internal/sharedkernel/**` | **No** | Every context depends on it; a change is a coordinated change |
| `contracts/**`, a command or event schema | **No** | Two sides; agree the contract first, then implement in parallel |
| `tools/config/*.json`, analyzer rules, the Makefile, workflows | **No** | These bind every agent at once |
| Requirement, BOM, `DIA-` or `ADR-` identifiers | **No** | Allocated from `main` after rebasing; two agents allocating at once collide silently |
| A gate record, the G0 boundary, an ADR status | **No** | Owner decisions; no agent records a gate outcome |

The rule behind the table: an agent may change what its context owns, and
may *propose* changes to anything shared. A shared change becomes one pull
request with one author, reviewed once, that everyone else rebases onto —
not three agents editing the same file hopefully.

## Hand off facts and contracts, never internals

When agent A's work is input to agent B's, hand over the same thing the
contexts hand over: a **contract and a fact**, not a pointer into the
implementation.

Good handoff: "Acquisition now emits `EVT-ACQ-001` with these fields and
this scope; here is the schema and a golden fixture; the event is the
boundary." Agent B can start immediately, against the fixture, before A has
finished the adapter.

Bad handoff: "read my `rawItemRepository` and call it the way I do."
B is now coupled to A's internals, B's tests break when A refactors, and the
boundary the architecture spent effort establishing has been dissolved by
the delivery process.

This has a practical payoff: contract-first handoff turns a sequential
dependency into a parallel one. Agree the schema, generate the fixture, and
both sides build against it at once.

## The serialization points

Some things cannot be parallelised no matter how the work is split. Plan
around them rather than discovering them at merge time.

1. **The artifact manifest.** `ARTIFACT_MANIFEST.sha256` covers every file,
   so every branch that adds or changes a file changes it. It is regenerated
   **last**, after all other intentional changes, and it conflicts on every
   concurrent branch. Sequence merges and regenerate on the rebased tip; do
   not try to merge two manifests.
2. **Identifier allocation.** Requirement, BOM, diagram and ADR numbers come
   from `main` after rebasing. Two agents that allocate `ADR-0022` in
   parallel both believe they are right. Allocate late, immediately before
   opening the pull request, and re-check after any rebase.
3. **The shared kernel.** A change here lands first, alone, and everyone
   rebases. A kernel change bundled inside a feature branch blocks every
   other agent until that feature is reviewed.
4. **Analyzer and tooling configuration.** A new `archcheck` or `repocheck`
   rule changes what passes for everyone; land it separately so that a
   failure is attributable to the rule rather than to whoever merged next.

A useful ordering when several agents are active: kernel and tooling
changes first, then contracts, then the parallel context slices, then
documents and the manifest.

## What every agent owes, regardless of its slice

- **Run the narrowest tests first, then `make verify-fast`, then
  `make verify`.** An agent that pushes work only the full suite can catch
  spends everyone else's time.
- **Ship paired Tenant A / Tenant B / Platform fixtures** for any behavioural
  boundary it touches. Isolation is the one property that cannot be checked
  by whoever reviews the diff — it has to be proven by a test that fails
  when the isolation is removed.
- **Keep one pull request to one context's authority.** A pull request that
  spans two contexts cannot be reviewed by the people who understand either.
- **Say what was not done and why.** Parallel work fails most often through
  a silent gap that each agent assumed another had covered. Naming the gap
  in the review log and the pull-request description is what makes the
  omission survivable.
- **Re-read shared state before editing it.** Another agent may have landed
  a change since this agent's copy was taken; for artifacts published
  outside the repository, read the current version before republishing.

## When not to parallelise

Fan-out has real costs — coordination, review load, merge friction, and the
tokens spent re-establishing context in every agent. Prefer one agent when:

- The work is one coherent slice. Splitting it creates handoffs that cost
  more than the work.
- The boundary is what is being *decided*. Context design, an extraction
  order or a gate record is a single judgement; parallel agents produce
  parallel opinions, not faster convergence.
- The change is mostly in a serialization point — kernel, contracts,
  tooling, manifest. Extra agents queue behind each other.
- The task is exploratory and the shape is unknown. Parallelising a question
  produces several partial answers that still need reconciling.

Fan-out earns its keep when the slices are genuinely independent (one
context each), when the same procedure runs over many inputs (fetching,
verifying or auditing a list), or when an adversarial second opinion is the
point — a reviewer agent that did not write the code, checking the claim
rather than the diff.

When work is divided, the tier each piece runs on is part of the plan.
`docs/AGENT_HARNESS.md` routes each task class to a model tier and gathers
tasks into batches: the clerk tier reads and inventories, and the builder and
deep tiers decide from what it returns. One context and one reading list go
into each brief, so the costly part of an agent's context is loaded once. A
cheap fan-out over many inputs is still bound by the serialization points
above.

## Reviewing what a fleet produced

Do not review parallel work by reading each diff in isolation, which is how
a gap between two agents' assumptions survives. Check the joins:

- Does every crossing have a contract, and do both sides agree on it —
  including field names, versions and scope fields?
- Does each new business rule have exactly one owning context, or did two
  agents each implement half of it?
- Do the isolation fixtures exist on both sides of every crossing?
- Was the manifest regenerated on the final tip rather than merged?
- Does anything appear twice under two names because two agents solved the
  same problem independently? That is the most common artefact of fan-out
  and the easiest to fix early.
