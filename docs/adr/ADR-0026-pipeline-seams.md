# ADR-0026: The pipeline seams, and what a fact is allowed to decide

Status: Proposed

Date: 2026-09-13

## Context

Four business contexts existed and none of them was connected to another.
Acquisition wrote facts nothing read; Content could not emit EVT-CNT-001 because
an article held no reference to what it was normalized from (recorded as a known
gap in ADR-0022); Duplicate resolution's candidate source had only a test stub.
Each context's tests proved its own rules and none of them could prove that the
contexts compose.

This record covers closing those seams and the rules that govern them. It also
records a guardrail defect the work uncovered, because the defect is the reason
several of these rules could have been broken silently.

## Decision

1. **An article records its origin, set at creation and never afterwards.**
   `Origin` holds the raw item, the source policy it was collected under, and
   the hash of exactly the bytes that were read. An origin that could be
   attached later would be a claim about where content came from, made by
   whoever attached it.

2. **An article a person typed has no origin, and that is a state rather than a
   gap.** It did not come from anywhere this platform collected, so no
   EVT-CNT-001 is emitted for it and none is invented.

3. **Normalization is idempotent through identity, not through a table.** The
   article's identifier is derived from the raw item's by prefix substitution,
   so redelivery of one collected item collides on a key that already exists.
   Both grammars are a three-letter prefix over the same 22-character body, so
   the derivation is total and cannot collide for two different raw items.
   A raw item that derives an identity already held by an article with a
   different origin is refused, because returning that article would attribute
   it to the wrong source.

4. **The fetched bytes are checked against the receipt's hash before anything is
   built from them.** Without that check, the article's recorded origin would
   assert a link nobody verified, and the receipt would stop being evidence.

5. **A handler takes its scope from the admitted context and checks the fact
   against it.** A fact is data. A handler that took its scope from the payload
   would let a fact choose whose data it becomes. Both new inbound adapters
   assert the envelope's tenant against the admitted one and refuse a mismatch.

6. **Duplicate resolution keeps its own projection of the articles it may
   compare, built from facts.** It does not query Content: a context that read
   another's storage would make the other's schema part of its own contract.
   A candidate's date is the moment the platform learned of the article, taken
   from the fact rather than from a source's claim about when it published, so a
   source that back-dated its stories could not take over every cluster.

7. **A port two sibling adapters both need belongs in `application`.** The
   candidate pool is written by an inbound projection and implemented by an
   outbound store; declaring it in either adapter would make the two import each
   other, which is one adapter with two entry points.

8. **An outbox row carries what a relay needs to reproduce the message.** A row
   that records that a fact happened but cannot rebuild the fact is a log line.
   In the in-memory adapters the domain event is held in memory alongside the
   row; a durable outbox must instead store the rendered envelope and payload at
   commit time, so that what is sent is decided by the transaction rather than
   by whichever version of the mapper the relay is running. That is recorded as
   a gap against ADR-0003/0004 rather than left implicit.

9. **`archcheck` is fixed and both adapter directions are forbidden.** See below.

## The guardrail defect this uncovered

`tools/archcheck` skipped any directory whose name begins with a dot, so that it
would not walk `.git` or a stray `.claude/worktrees` copy of the repository. The
root is passed as `.`, and `.` begins with a dot. The analyzer therefore skipped
the root on its first step and reported a clean tree over zero files, on every
run, including in CI.

Every test in `tools/archcheck/main_test.go` passed an absolute temporary
directory, which is exactly why none of them caught it: the analyzer was proven
against an invocation nobody uses. `tools/repocheck` guards its root explicitly
and was never affected.

With the walk repaired the analyzer immediately found two real violations: the
outbound-imports-inbound edge introduced by this work, and a pre-existing test
in `internal/content/application` that wired the real outbound adapter to the
service. The layer table already states where such wiring belongs, so that test
moved to `test/editorial`.

`TestTheAnalyzerScansWhenTheRootIsADot` now runs the analyzer from `.` and fails
if it reports a clean tree; it fails against the previous behaviour.

## Consequences

### Positive

- The chain from a collected source to an approved newsletter is now checkable
  in one offline test, through real adapters and real integration events.
- Every gate `archcheck` claims to enforce is enforced for the first time.

### Negative and accepted risks

- The relay is a test helper, not a deployable. Ordering, retries, poison
  messages and delivery marking are not solved here, and the integration test
  delivers each fact exactly twice rather than adversarially.
- The outbox holds its event in memory. Restarting the process loses pending
  facts. That is acceptable only because nothing here is durable yet, and it is
  the first thing a storage adapter must change.
- `Origin` makes Content depend on Acquisition's identifier grammar, though not
  on its code. That coupling is real and is the price of a checkable link.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| A de-duplication table keyed by raw item id | A second thing to keep consistent, where identity derivation needs nothing kept |
| Dedup querying Content's article store | Makes Content's schema part of Dedup's contract |
| Publishing article text on EVT-CNT-001 | An unbounded payload, and text on a bus is text that outlives its corrections |
| Trusting the fetched body without re-hashing | The recorded origin would assert a link nobody checked |
| Taking the handler's tenant from the envelope | A fact would choose whose data it becomes |
| Allowlisting the application test that imports its adapter | The layer table already names `test/` as where that wiring is allowed |

### Affected requirement, NFR and principle IDs

P-06 (explicit scope), P-07 (verified identity), P-11, P-12 (dependencies
inward), P-14 (contracts between contexts). Events EVT-ACQ-001, EVT-CNT-001.
Supersedes the "not possible yet" note on EVT-CNT-001 in ADR-0022.

### Enforcement

`make verify`, and specifically the new `test/pipeline` suite:
`TestAStoryTravelsFromSourceToNewsletter`,
`TestTenantIsolationAFactNeverCrossesIntoAnotherTenant`,
`TestRedeliveryOfOneCollectedItemProducesOneArticle` and
`TestASubstitutedCollectedItemIsRefused`. Minting a fresh article id per
delivery fails two of them; skipping the body hash check fails the fourth.
`tools/archcheck` enforces both adapter directions, and
`TestTheAnalyzerScansWhenTheRootIsADot` keeps it scanning.

### Ratified at

G0.

## Related backlog items

ADR-0003/0004 (AWS SDK admission, which the outbox relay and a durable outbox
both need), ADR-0006 (identity provider), WP-4.x, WP-5.1, WP-5.3, WP-6.1.
