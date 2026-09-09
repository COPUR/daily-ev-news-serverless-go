---
name: ev-ddd-context-design
description: How to derive, classify and validate bounded contexts before code exists - finding boundaries from language rather than from workflow stages, classifying subdomains as core/supporting/generic and knowing what that buys, choosing the right context-map relationship (customer-supplier, conformist, anti-corruption layer, shared kernel, partnership), sizing aggregates, and catching the failure modes that make a boundary rot. Use this whenever you propose a new context, module, service or directorate, argue about where a capability belongs, split or merge something, write an extraction-order or context-map ADR, review a design document or FRD, or the user mentions bounded contexts, subdomains, ubiquitous language, context mapping, aggregates, microservice boundaries or "which service should own this".
---

# Designing and validating bounded contexts

Companion skills: `ev-newsroom-domain-map` (what this platform's contexts
actually are), `ev-hexagonal-boundaries` (enforcing a boundary in Go once it
exists), `ev-architecture-audit` (finding boundaries that have already
rotted). This skill covers the step before all three: deciding where a
boundary belongs and proving the decision was right.

Getting this wrong is expensive in a specific way. A wrong *internal* design
is refactorable; a wrong *boundary* becomes a deployment topology, a data
ownership model, an on-call rota and a set of contracts other teams depend
on. That is why the work below is worth doing carefully before anything is
built, and why the output of it is an ADR rather than a pull request.

## Find boundaries in the language, not the workflow

The most common failure is decomposing by pipeline stage — gather, edit,
publish, distribute — and calling the stages contexts. That produces
services that must all agree on one definition of the central noun, which is
precisely the coupling a boundary is supposed to remove.

Use the **same word, different meaning** test instead. Walk the process with
domain experts and listen for a noun that changes definition as it moves. In
this platform, "article" is:

- an untrusted observation with a source, fetch time and hash (Acquisition),
- an editable aggregate with a review state machine (Content),
- an immutable approved revision plus a content hash (Publishing),
- an indexed passage of published text (a proposed community context).

Four meanings, four models, four contexts. Each keeps its own type, and the
crossings are translations. When you *cannot* find a meaning change between
two candidate contexts, you probably have one context and a premature split —
merge them and pay the cost later if the meanings actually diverge.

Two supporting signals worth trusting:

- **Different rate of change.** Parts that change on different clocks —
  editorial policy monthly, provider integrations weekly, storage layout
  yearly — resist being versioned together.
- **Different failure appetite.** A capability where duplicate work is
  merely wasteful should not share an aggregate with one where a duplicate
  is a public, irreversible act.

And one signal that looks compelling and is not: **team shape**. The study
this platform draws on is organised as six "directorates" — an org chart.
Org units and contexts often correlate because Conway's law is real, but a
directorate that owns two capabilities with different aggregates and
different failure modes (as "Broadcasting & Distribution" does: discrete
irreversible posts *and* continuous preemptible streams) is one team holding
two contexts. Name them separately even when one team owns both.

## Classify the subdomain, and mean it

Core / Supporting / Generic is an **investment decision**, not a
description. It answers "where does deliberate effort go", so it only has
teeth if it changes behaviour:

| Role | What it buys | What it costs if you get it wrong |
| --- | --- | --- |
| Core | Your strongest people, the richest model, the most tests, no shortcuts | Calling too much Core spreads effort thin and nothing is excellent |
| Supporting | Built plainly and correctly in-house; no cleverness | Under-modelled Supporting contexts become the source of most incidents |
| Generic | Adopt, buy or use a platform capability; do not model it | Building your own Generic subdomain burns the budget Core needed |

Expect and welcome disagreement about a given capability, because the answer
depends on the business bet. News gathering is Supporting for a platform
whose edge is editorial judgement and Core for one whose edge is lawful
reach into sources nobody else has. Media storage is Generic until tenants
bring their own storage accounts and you must prove what you served was
scanned — at which point nothing off the shelf fits and it stops being
Generic. Record *why* alongside the classification; a role without a reason
cannot be revisited intelligently when the business changes.

A useful check on a proposed Generic: if the honest answer to "could we buy
this?" is no because of a tenancy, safety or evidence obligation, it is not
Generic — it is Supporting with an unpleasant surprise attached.

## Choose the relationship deliberately

Every crossing on a context map is one of a small set. Naming which one you
have prevents the default — an implicit shared database — from happening by
omission.

| Relationship | Use when | Obligation it creates |
| --- | --- | --- |
| Customer–supplier | Downstream needs upstream's facts and upstream can accommodate | Upstream owes a stable published contract and a deprecation path |
| Conformist | Upstream will never change for you (an external provider, a regulator's feed) | You take their shape as given and stop negotiating |
| Anti-corruption layer | Upstream's model would damage yours, or is untrusted | You own a translation layer; their vocabulary stops at it |
| Shared kernel | A genuinely universal vocabulary (identity, scope, money, time) | Every change is a coordinated change; keep it tiny and stable |
| Separate ways | The overlap is not worth the coupling | Accept duplication on purpose |
| Partnership | Two contexts must succeed or fail together | The heaviest coupling; prefer to redraw the boundary instead |

Two rules that follow from the table and are worth stating outright:

**Anything untrusted or external gets an ACL.** Scraped HTML, provider
DTOs, foreign feeds, model output and imported files all enter through a
translation that validates into your own value objects. This is where a
platform's resilience actually lives: an upstream that changes shape breaks
one adapter and one test, not a domain.

**Keep the shared kernel small enough to hold in your head.** Opaque
identifiers, the data scope, money, clock and correlation belong there.
A business type does not. Every addition multiplies coordination cost across
every context that depends on it.

## Size aggregates by invariant, not by convenience

An aggregate is a consistency boundary: the smallest set of things that must
change together to keep a rule true. Design it from the invariant.

- Start from the rule ("a publication with this content hash may be
  delivered at most once"), then include exactly what enforcing it requires.
- Prefer several small aggregates referencing each other by identity over
  one large one. Large aggregates are usually a rule that was never written
  down being defended by locking everything nearby.
- Anything unbounded in growth — memberships, comments, version history,
  events — belongs in bounded child items or object storage, with an
  explicit domain limit and pagination. An aggregate that grows without a
  ceiling has no safe transaction size.
- One transaction commits one aggregate plus its outbox. If a design needs
  two aggregates to commit together, either the boundary is wrong or the
  business tolerates eventual consistency and nobody asked.
- Value objects earn their place by making illegal states unrepresentable.
  A raw string that must satisfy a grammar is a parse waiting to be skipped.

## Failure modes to check for before you commit

Run this list against your own proposal; most bad boundaries are visible at
design time.

1. **The god coordinator.** A "workflow" or "orchestration" context that
   reads other contexts' data and makes their decisions. Coordinators issue
   commands and consume facts; they own only process state.
2. **The shared database boundary.** Two contexts against one table means
   one context in two deployments. The tell is a proposal that says
   "just read from" another context's storage.
3. **Authority derived from transport.** A header, path segment, body field
   or filename treated as proof of who the caller may act for. Authority
   comes from a verified decision; transport values are assertions to check
   against it.
4. **The entity service.** A context named after a noun ("Article service")
   rather than a capability. It collects every operation that mentions the
   noun and ends up owning nothing coherent.
5. **A generic subdomain built lovingly by hand.** Check the effort ledger
   against the classification.
6. **The invariant with no owner.** Write each business rule down and name
   exactly one context that enforces it. Rules owned by "everyone" are
   enforced by no one — and the ones enforced in two places drift.
7. **Unbounded aggregates.** See above; ask what the 99th-percentile size is
   in three years.
8. **Isolation left to caller discipline.** In a multi-tenant platform, "the
   caller passes a filter" is not a boundary. The scope must be a required
   parameter of the port, and a paired-tenant fixture must prove that
   omitting it cannot compile or cannot pass.

## What "done" looks like

A context-design decision is finished when it can be written as an ADR
containing: the contexts and their subdomain roles *with reasons*; the
context map naming the relationship on every crossing; the aggregates with
the invariant each one exists to protect; who owns each business rule; the
ubiquitous language for anything whose meaning changes at a boundary; and
the alternatives rejected, including the boundary you nearly drew.

Then validate it against reality before it hardens: walk two or three real
scenarios end to end (a correction after publication, a tenant offboarding
mid-run, an upstream that changes shape) and check that each stays inside
its boundaries. A scenario that forces a cross-context transaction has found
a boundary error while it is still cheap to move.
