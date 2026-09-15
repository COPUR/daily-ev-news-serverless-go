# ADR-0024: Duplicate resolution, and where a model may not decide

Status: Proposed

Date: 2026-09-13

## Context

Duplicate resolution decides which articles are the same story told twice. It is
the first context where a language model is genuinely useful and also the first
where letting one decide would be a defect rather than a feature: a merge
removes an article from what readers see, and an editor who asks why two
articles were merged has to be able to get the same answer twice.

P-23 says models are advisory. This record states what that means in code here,
because "advisory" is the kind of principle that is satisfied by a comment and
violated by the next method someone adds.

The context is Proposed code under the ADR-0021 exception, in the same scope as
ADR-0022 and ADR-0023.

## Decision

1. **The automatic decision is deterministic and model-free.** Clustering is a
   pure function of the candidates and the threshold. It is independent of the
   order the candidates arrive in, and the primary is the oldest member with the
   lowest article id breaking a tie. Two passes over the same inputs produce the
   same clusters and the same primaries, including after a replay.

2. **Two articles are the same story when their canonical URLs match exactly, or
   when their content fingerprints differ by no more than the run's threshold.**
   A URL match is decisive on its own: the same address is the same article,
   whatever the text does.

3. **The default threshold is three bits of sixty-four, and that is narrow on
   purpose.** Measured against the cases in `internal/dedup/domain/normalize_test.go`,
   text that normalizes to the same words is 0 bits apart, a four-word trailing
   attribution is 5, a one-word rewrite is 7 and an unrelated story is 33. So
   the fingerprint rule merges republication and nothing looser. Widening it is
   a calibration decision that needs a measured corpus, not a larger number, and
   until then a rewrite of the same event is left to a person.

4. **A model may propose a merge; only a person may confirm one.** This is
   enforced in three places, deliberately: `MergeProposal.Confirm` and `Reject`
   refuse an empty actor; there is no method that turns a proposal into a
   cluster without a confirmation; and `Service.AnswerProposal` refuses a system
   principal outright. The refusal has its own code, `dedup_model_may_not_decide`,
   rather than reusing the admission one, because it is not a missing capability:
   no grant exists that lets a machine answer.

5. **The actor is the admitted subject, never a field in the command.** A
   command that named its own actor would let one person record a decision as
   another, and would let a worker record one as a person.

6. **A confirmation is bound to the exact revisions it answered.** An article
   that moved on is a different question.

7. **The run records the threshold it decided under.** A later change of policy
   must not silently re-explain an earlier decision.

8. **One fact crosses the context boundary:** EVT-DED-001
   `dedup.run.completed.v1`, carrying counts and the threshold rather than
   membership. A proposal is never published. A suggestion that crossed a
   boundary would be acted on somewhere, which is precisely what makes it a
   decision.

9. **Grants:** `pipeline:read` to read runs, clusters and proposals;
   `pipeline:run` to start a pass or record a model's suggestion, both of which
   are machine work; `editorial:review` to answer a suggestion, because merging
   two articles changes what readers see and is therefore an editorial act.

10. **No deployable yet**, and no inbound adapter. Like Content and Acquisition,
    this waits on the identity decision.

## Consequences

### Positive

- The decision an editor is asked to justify is reproducible, and the part a
  model touched is visibly separate from the part it did not.
- The narrow default means an automatic merge is close to unarguable: the two
  texts normalize to the same words, or they are literally the same address.

### Negative and accepted risks

- The default threshold catches far fewer real duplicates than a tuned one
  would. That is the accepted cost of not inventing a number; syndicated copies
  and shared links are caught, rewrites are not. The measured figures are in the
  ADR above so the next person calibrating starts from evidence.
- The fingerprint is a 64-bit SimHash over 3-word shingles. It is stable across
  builds and has no seed, but it is not a tuned similarity model.
- A pass compares every pair, so it is bounded at 500 candidates. An archive
  sweep is not a pass and is not supported.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| Let a model merge, with an editor reviewing afterwards | Review-after-merge means readers saw the merged result; the decision was already taken |
| A `confirmedBy` field on the command | It would let a worker record an answer as though a person gave it |
| Raise the threshold to catch rewrites | The number would come from four hand-written examples. A calibration claim needs a corpus |
| Publish proposals as integration facts | A suggestion another service consumes is a decision |

### Affected requirement, NFR and principle IDs

P-06 (explicit scope), P-07 (verified identity), P-12 (dependencies inward),
P-23 (models advisory). Event EVT-DED-001. Grants `pipeline:read`,
`pipeline:run`, `editorial:review` from the grant register in
[Tenant access implementation plan](../aws-serverless/TENANT_ACCESS_IMPLEMENTATION_PLAN.md).

### Enforcement

`make verify`. Specifically: `TestClusteringIsIndependentOfInputOrder` (40
shuffles), `TestThePrimaryIsTheOldestMember`,
`TestGroupingIsTransitiveSoAnArticleIsInOneCluster`,
`TestAModelMayProposeButNeverDecide`,
`TestTheServiceThatProposesAMergeCannotAnswerIt`,
`TestAPersonAnswersOnceAndTheAnswerNamesThem`, and the
`TestTenantIsolation*` members in this context. Removing the tenant-leading
partition key fails two isolation tests; disabling the system-principal refusal
fails one.

### Ratified at

G0.

## Related backlog items

WP-5.3 (dedup worker), WP-8.x (`dedup_clusters` and `dedup_runs` collections),
ADR-0006 (identity provider), ADR-0003/0004 (AWS SDK admission).
