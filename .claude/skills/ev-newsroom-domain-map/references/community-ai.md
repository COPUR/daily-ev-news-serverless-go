# Community and grounded AI replies — a proposed context

**Status: not modelled in the target platform.** The study's "Community &
AI Interaction Directorate" describes reader comments, moderation, and
retrieval-augmented answers written in the publisher's voice. The target has
no context that owns reader-generated content, and the model gateway is a
provider anti-corruption layer with no editorial or community authority.

This file exists so that the capability is designed deliberately if it is
ever wanted, rather than accreting inside Content because comments happen to
hang off articles.

## Why it cannot live inside Content and editorial

Content's aggregate is a *staff-authored, reviewed, publishable* article
with an editorial state machine. A comment is:

- authored by someone with no membership and no editorial standing,
- untrusted input at arrival, like scraped bytes,
- moderated on a completely different lifecycle (`submitted → screened →
  visible | withheld | removed`), often automatically and often reversed,
- and legally distinct — liability for reader speech is not liability for
  editorial copy.

Same page, different domain. Modelling it as a child of `Article` gives the
editorial aggregate an unbounded collection with a foreign lifecycle, which
is the classic way a core aggregate stops being reasonable about.

## Shape it would need

| Aggregate | Owns |
| --- | --- |
| `Comment` | Reader-submitted text, its moderation state and the exact article revision it responds to |
| `ModerationDecision` | Who or what decided, on what basis, and whether it is appealable |
| `AssistedReply` | A generated reply, the retrieval context it was grounded in, and whether a human released it |
| `RetrievalIndexEntry` | The indexed representation of one approved revision, scoped to one tenant |

**Relationship:** customer of Content's *published* facts. It indexes what
was published; it never reads drafts, and it never writes back to an
article.

## The isolation problem this capability creates

Retrieval-augmented generation is the highest-risk feature in the whole
study, because a leak there is silent and plausible. If a similarity search
runs without a scope restriction, one tenant's unpublished or private
articles can surface *inside a fluent answer shown to another tenant's
reader* — no error, no log line, no obvious symptom.

The study's mitigation is a metadata filter on every query. That is the
right intent and the wrong altitude: a filter that a caller must remember is
a filter that will eventually be forgotten. The platform's rule is stronger —
the retrieval port takes a `DataScope` like every other tenant-owned port,
an index is addressed through it, and paired Tenant A / Tenant B fixtures
prove that a query issued in A's scope cannot return B's content even when
both tenants hold documents with identical identifiers and near-identical
text. Design the fixture before the feature.

Two further rules from principle P-23 and the platform's AI stance:

- **Grounding is a constraint, not a prompt suggestion.** A reply that
  cannot be supported by the retrieved context is refused, not softened.
  "Answer only from the provided context" in a prompt is guidance; a check
  that the claim appears in the context is a control.
- **A generated reply is advisory until released.** Whether it posts
  automatically is a per-tenant policy decision with an accountable owner —
  the platform is speaking in the publisher's voice, and the publisher wears
  the consequence.

## Business competencies this capability needs

- Moderation as a discipline: toxicity and harassment detection, and
  detecting coordinated inauthentic behaviour (astroturfing), which is a
  pattern across accounts and time rather than a property of one comment.
- Persona and voice management: the reply must sound like the publication
  without impersonating a named journalist.
- Appeal and correction paths, because automated moderation is wrong often
  enough that the wrongness needs a route back.

## Before any of this is built

It needs a bounded-context decision (ADR), an entitlement and quota model
(reader traffic and token spend are unbounded by nature), a data
classification for reader-supplied personal data, and a retention and
erasure story that survives a deletion request. None of those are code
questions, and all of them are cheaper to answer before the first table
exists.
