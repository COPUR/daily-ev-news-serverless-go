# Content and editorial (the study's "Core Content Directorate")

**Role:** Core — both the study and the target agree, and it is the one
context where they agree on everything that matters. **Owns:** whether an
article is fit to publish, its taxonomy, and its variants.

This is the context where a platform earns or loses its reputation, so it
gets the most modelling care: an explicit state machine, immutable
revisions, and no shortcut from "the model suggested it" to "it is live".

## Ubiquitous language

- **Article** — an editable aggregate with identity, revisions and an
  editorial state. Distinct from Acquisition's raw item (an observation)
  and from Publishing's approved revision (an immutable, hashed fact).
- **Revision** — a version of an article's content. Revisions are the unit
  everything downstream binds to: an approval, a hash, a correlation, a
  newsletter item.
- **Editorial state** — `DRAFT → UNDER_REVIEW → APPROVED → PUBLISHED →
  ARCHIVED`, with the transitions enumerated as a table, not implied by
  scattered `if` statements.
- **Variant** — a localised or translated rendering of an exact article
  revision. A variant is bound to the revision it was made from; if the
  revision moves, the variant is stale, not silently updated.
- **Enrichment** — an advisory model task (summarise, localise, translate,
  homologate) that proposes content for a human to accept.
- **Cluster** (Duplicate resolution) — a set of article revisions judged to
  report the same event, with exactly one primary decision.

## Aggregates and invariants

| Aggregate | Invariant that must hold |
| --- | --- |
| `Article` | Every state change is an enumerated transition with an expected version; an illegal transition is a typed error, never a silent no-op |
| `ArticleVariant` | Bound to an exact source revision and locale; never re-pointed |
| `EditorialReview` | Records who decided, when, on which revision, and why; an approval never authorises a second action |
| `DedupCluster` | Membership changes are bounded; exactly one primary per article revision |

The publishing precondition from the study — an article cannot become
`PUBLISHED` without a validated cover asset and an explicit publication
timestamp — is a genuine business invariant worth keeping. In this platform
it lands as an approval-time check binding an exact media correlation, not
as a nullable column.

## What crosses the boundary

Content is a **customer** of Acquisition (it consumes standardised facts)
and a **supplier** to Publishing, Newsletter and Duplicate resolution. Those
customers consume *facts* — "revision R of article A was approved" — and
never Content's tables. This is what lets editorial change its internal
model without a coordinated release.

Duplicate resolution is worth noting as a modelling choice: it has no HTTP
surface of its own. Content owns the command that starts a dedup run, and
Duplicate resolution supplies the cluster decision back as a fact. A
supporting context does not need a front door just because it exists.

## Business competencies this context needs

- Editorial workflow design: what a review actually checks, who may
  approve, what happens to a piece that fails review, and how corrections
  are issued after publication.
- Taxonomy and ontology: categories, tags and hierarchies that stay
  coherent as volume grows. A taxonomy is a shared asset with an owner, not
  a free-text field.
- News judgement expressed as metrics rather than vibes — what "performing"
  means, and what editorial velocity the newsroom can actually sustain.
- Knowing which decisions are *not* automatable. Summarisation and
  translation are model tasks; whether a story is fit to run is not.

## The rule that keeps this context honest

Model output is advisory (P-23). An enrichment can populate a draft; it
cannot move an article's state, and no model call happens after approval.
If a proposed design has an AI step deciding publication, the boundary has
been crossed and the answer is no — not because models are bad at it, but
because an irreversible, attributable public act needs an accountable
decider.
