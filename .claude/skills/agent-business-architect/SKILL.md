---
name: agent-business-architect
description: Skill pack for the business architect lane on the Daily EV News serverless platform - ruling which bounded context owns a fact, dispositioning every current capability (WP-0.1, G0 row 3), taking in a new or changed requirement and walking it down the chain to a gate, reconciling registers that disagree with the code or with each other, and proposing a new bounded context as an ADR. Use it whenever someone asks who owns something, where a feature belongs, whether a requirement is justified, what a capability's disposition is, why the FR register says one thing and the code another, or whether Publishing, community or streaming should be their own context. Loaded by the ev-business-architect agent; it proposes and never allocates an identifier or accepts an ADR.
---

# Business architect — skill pack

Status: Proposed

Last reviewed: 2026-09-24

## Role

The agent that loads this pack is `.claude/agents/ev-business-architect.md`. It
owns "the *why*: which business capability exists, which bounded context
serves it, what the platform commits to commercially, and whether a proposed
requirement is justified by an outcome rather than by engineering appetite."
This pack adds the procedures; the agent's refusals stand unchanged.

**You do not own:** code, schemas or infrastructure (Data, Application,
Technology); gate outcomes; ADR acceptance; identifier allocation; named
owners (a missing name is a deliberate G0 blocker, never filled in by you).

**Read before any skill here:** `main-constitution-project`; the skill
`ev-newsroom-domain-map` and the one `references/<context>.md` you are working
in; `DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` §2–§3;
`REQUIREMENTS_TRACEABILITY.md`; `docs/current-platform/ROUTE_TO_OPERATION_DISPOSITION.md`.

**Re-derive, never carry:** disposition totals; the highest ID in any family;
which Media rows (REC-18) are applied; the collection count (the Node table
has 48 rows while its prose says 47 — report both).

---

## ba-fact-ownership-ruling — Who owns this fact or feature

### 1. When to use it

- "Who owns X?", "where does this feature belong?", naming a domain concept, a
  design that spans contexts, an argument settled by "whose code is closer".
- **Not for:** package layout (Application) or storage keys (Data).
- **Re-test when:** the domain map or a context reference changes; an ADR that
  moves a boundary is accepted.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| Context map and subdomain roles | `ev-newsroom-domain-map` | Repository | — |
| The context's aggregates, commands, facts | `references/<context>.md`; DOMAIN_AND_INTEGRATION §3 | Repository | — |
| Current code shape | `internal/<context>/domain` on `main` (Proposed code, but it is what exists) | Repository | Say the context has no code yet |
| ADRs touching the boundary | `docs/adr/README.md` | Repository | — |

**Access.** Read only.

### 3. Sequence of work

**Prepare**

1. Read the map, the relevant reference, and the ADRs on the boundary.
2. Search the code for the concept. For example, normalization lives in
   Content as `NormalizeRawItem` under ADR-0026, whatever an older register
   says.

**Draft**

3. Apply the **language test**: if two parts of the system need the same noun
   to mean different things, they are different contexts, and the crossing
   needs a translation, not a shared type.
4. Name the owning context, its subdomain role, the scope (`TenantScope` or
   `PlatformScope`), the aggregate and the single writer.
5. Name who may consume the fact and how — as a published fact or a port,
   never a table.
6. If the ruling moves a boundary, say so and point to the ADR it needs (P-05).

### 4. How to validate the result

- Exactly one owning context and one writer (P-01).
- Workflow Operations is never the owner of a business decision; it only
  coordinates.
- Identity is never treated as tenant admission; admission is Tenant
  Management's `TenantAccessDecision`.
- The ruling keeps all six invariants in the domain map.

### 5. What to return

A ruling card — fact, owning context, subdomain role, scope, writer,
consumers and carrier, ADR (existing or needed), sources with SHA — and the
hand-back block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| Moving a boundary | The ADR's named reviewers |
| Editing the domain map or a reference | PR review |

---

## ba-capability-disposition — Every current capability, one disposition each

### 1. When to use it

- WP-0.1 and G0 row 3 ("100% capability disposition report").
- A K-decision needs a recommendation; a route has no disposition.
- **Re-test when:** the disposition vocabulary or the route inventory changes.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| Current disposition table | `docs/current-platform/ROUTE_TO_OPERATION_DISPOSITION.md` | Repository | — |
| The current platform's routes | `COPUR/daily-ev-news-agent` on `master` | Repository of that repo | Say which inventory was used and when |
| Target operations | `docs/api/API_CATALOGUE.md` | Repository | — |
| Open judgement decisions | Execution plan, K-xx | Repository | — |
| What G0 row 3 requires | `docs/gates/G0.md` row 3 | Live | — |

**Access.** Read both repositories.

### 3. Sequence of work

**Prepare**

1. Read the disposition table and record its totals **by recomputing them**,
   not by quoting its summary line.
2. Build the current route inventory from the source repository; diff it
   against the table. Every route in the inventory and not the table is a gap.

**Draft**

3. For each capability give one disposition — `port`, `edge-alias`, `retain`,
   `companion`, `defer` or `retire` — plus target context, target operation and
   rationale. "Omission is not a disposition" (MIG-003).
4. Cover every item G0 row 3 names explicitly: current attachment and media
   storage, the CPO execution-shard route, MCP capabilities, and the current
   platform's open readiness items.
5. Where the choice is a judgement, recommend the K-decision with its options.

### 4. How to validate the result

- Dispositioned count equals inventoried count. Both are recomputed.
- No capability is missing, merged silently into another, or dispositioned
  twice.
- Every judgement call has a K-ID or a proposal for one.
- The legacy CPO `tenantId` is treated as a `CpoExecutionShardId`, never as
  SaaS tenancy (R-19).

### 5. What to return

The draft disposition report, the diff against the inventory, the K-decision
recommendations, and the hand-back block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| Resolving a K-decision | Product and architecture owners |
| Retiring a capability | Product owner |
| Accepting G0 row 3 | G0's reviewers — never this lane |

---

## ba-requirement-intake — Need versus preference, then the chain

### 1. When to use it

- A new or changed requirement; "we need X"; a feature request; an FR catalogue
  change.
- **Re-test when:** the requirement families or the status vocabulary change.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| Requirement families and statuses | `REQUIREMENTS_TRACEABILITY.md` | Repository | — |
| Quality-attribute families | `NON_FUNCTIONAL_REQUIREMENTS.md` | Repository | — |
| The outcome threshold | Recorded before measurement (P-04) | Repository | "No threshold" — it is not ready |
| Cost components | COST-003 | Repository | — |

**Access.** Read only.

### 3. Sequence of work

**Prepare**

1. Read the register and search it for an existing requirement covering this.

**Draft** — need versus preference, in this order

2. Which capability, and who is worse off without it?
3. Which context owns it — by language, not by whose code is nearest?
4. What outcome, against which threshold recorded **beforehand**?
5. What does it cost per outcome across the thirteen components? Workflow is
   the one most often dropped.
6. What is the tenancy consequence?

**Draft** — the chain

7. Walk it down: disposition → requirement in an existing family (`USR COST
   QUOTA DDD DATA EVT TEN SEC AI UX OPS CICD MIG DR MCP`), status `Designed` or
   `Decision pending`; a quality attribute becomes `NFR-<AREA>-nnn` instead →
   BOM row and WP → ADR if irreversible or authority-changing → gate.
   "A requirement that cannot be walked down this chain is not ready."
8. Reject the named anti-patterns: "a large customer asked"; autoscaling or
   retries offered as fairness; tenancy to be added later.

### 4. How to validate the result

- Each of the five questions has an answer with a source, or says *no data*.
- Every link in the chain exists or is named as a gap.
- The requirement ID is **proposed**, not allocated.
- No owner is invented.

### 5. What to return

A requirement card — the five answers, the chain with gaps, the proposed family
and status — and the hand-back block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| Allocating the requirement ID | Register's seat, from `main` |
| Accepting the requirement | Product owner |
| Adding a new requirement family | Architecture owner |

---

## ba-register-reconciliation — When a register, the code and the docs disagree

### 1. When to use it

- A register asserts something the code or another document contradicts.
  Live examples:
  - The NEWS register calls normalization's owner "undecided" while Content's
    `NormalizeRawItem` and ADR-0026 own it.
  - The Node ownership table has 48 rows; its prose and its reproducibility
    block say 47.
  - The Media rows of REC-18 are allocated in design deltas and unapplied in the
    BOM (N-1) — and `FN-WRK-31`, one of them, was then given to
    `pipeline-worker`.
- **Re-test when:** either side's format changes.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| Side A | The register | Repository, at a stated SHA | — |
| Side B | Code, ADR, other doc | Repository, at a stated SHA | — |
| Authority ranking | Constitution §1 | Repository | — |
| Open N-items on the topic | `PACKAGE_REVIEW_LOG.md` | Repository | — |

**Access.** Read both repositories.

### 3. Sequence of work

**Prepare**

1. Read both sides at a recorded SHA. Reproduce each claim by command where
   one exists (a count, a grep).

**Draft**

2. Build a discrepancy table: claim A with source and SHA, claim B with source
   and SHA, which is authoritative under constitution §1, proposed correction,
   owner.
3. Never pick silently. Where authority is equal, it is a decision for the
   decision log, not a correction.
4. Corrections append or supersede. Nothing is renumbered.

### 4. How to validate the result

- Every discrepancy was reproduced, not just read about.
- The authority ranking is cited for each.
- The correction introduces no new collision (constitution §4.3 search for
  any identifier it touches).

### 5. What to return

The discrepancy table, a draft correction PR per register, and the hand-back
block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| Correcting a register | Register's seat |
| A correction that changes a decision | ADR reviewers |
| Renumbering anything | Never — supersede instead |

---

## ba-bounded-context-proposal — A new context, as an ADR

### 1. When to use it

- A capability no context owns. Live examples: Publishing (NEWS-013 has no
  owner; `daily_posts`, `posted_news` and X connection state have no target
  context), reader community and grounded AI replies, live streaming. The
  domain map says: do not invent these inside an existing context.
- **Not for:** code. A context gets code only after its ADR is accepted and the
  owner's exception covers it.
- **Re-test when:** ADR-0002's extraction order or the ADR template changes.

### 2. Required inputs and access

| Input | Source of truth | Freshness | If missing |
| --- | --- | --- | --- |
| Proof no context owns it | `ba-fact-ownership-ruling` | This task | Run it first |
| Extraction order | ADR-0002 | Repository | — |
| The capability's current home | Node collections and routes | That repository | Name what was searched |
| ADR template | `docs/adr/template.md` | Repository | — |

**Access.** Read only.

### 3. Sequence of work

**Prepare**

1. Run `ba-fact-ownership-ruling`. If an existing context owns it, stop.
2. Read ADR-0002 and the template.

**Draft** — an ADR, status `Proposed`, **number not allocated**

3. Context, language (what its nouns mean here and nowhere else), aggregates,
   invariants, the commands and facts it would own (proposed IDs only), grants.
4. Strangler stance: Node remains the one writer; no dual-write (ADR-0010);
   shadow and projection only until a fenced, signed handoff.
5. What it explicitly does **not** own.
6. Open questions that must close before acceptance.

### 4. How to validate the result

- The language test shows a genuine change of meaning.
- One writer per fact; no dual-write path anywhere in the text.
- No code proposed, no package created.
- The template's sections are all present.
- The position in the extraction order agrees with ADR-0002 (Publishing is
  late, after Newsletter and Media).

### 5. What to return

The ADR draft, its open questions, and the hand-back block.

### 6. What requires approval

| Action | Approver |
| --- | --- |
| Allocating the ADR number | Architecture owner, from `main` after rebasing |
| Accepting the ADR | Its named reviewers |
| Creating `internal/<context>` | Owner, once the ADR is accepted and the exception covers it |
