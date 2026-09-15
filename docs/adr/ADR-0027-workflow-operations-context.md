# ADR-0027: Workflow operations, and what a run is allowed to do when it goes wrong

Status: Proposed

Date: 2026-09-13

## Context

The four business contexts compose, and ADR-0026 proved it with a test that
orchestrates them by hand. Nothing in the system does that orchestration: there
is no record that a pass happened, no way to ask where it got to, and no way to
retry one stage without re-running everything.

Workflow operations is the process manager. It coordinates and decides nothing
about content. Its own invariants are the ones
[Domain and integration architecture](../aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md)
states for `PipelineRun`: command idempotency, monotonic stage transitions, and
every run reaching a terminal or review state.

The context is Proposed code under the ADR-0021 exception.

## Decision

1. **Idempotency is the caller's key, honoured exactly.** Starting a run
   requires an idempotency key, because only the caller knows whether two
   requests are the same intent. The key is a row written in the same commit as
   the run, so two concurrent requests carrying one key cannot both create a
   run: the loser collides and reads the winner rather than refusing. Keys are
   per tenant, so two tenants may use the same one.

2. **Stages are an ordered list and that order is the specification.** A run
   moves forward through `ACQUIRE → NORMALIZE → DEDUPLICATE → REVIEW → ASSEMBLE`
   and never backward. Monotonicity is checked against rank rather than
   remembered.

3. **A run rests at `REVIEW` because the pipeline's shape says so**, not because
   a caller remembered to stop. The stage declares that it needs a person, and
   completing the stage before it puts the run in `AWAITING_REVIEW`.

4. **A stage failure stalls the run rather than looping inside it.** `STALLED`
   exists so that a retry is a transition somebody can see. A run whose retry
   budget is spent is **failed there**, not left stalled: a run whose only legal
   next step is one nobody will take is a stuck run with extra steps.

5. **"Every run reaches a terminal or review state" is checked over the table.**
   `TestEveryRunCanReachATerminalState` walks the transition graph from each
   state and fails if no terminal state is reachable. Reading the table and
   believing it is how the property gets quietly lost.

6. **Abandoning is not failing.** A run someone stopped on purpose is a separate
   outcome with its own state and its own field on the termination fact.
   Reporting it as a failure teaches an operations team to ignore the alert that
   matters.

7. **Recovery is a separate grant from driving.** `pipeline:run` starts a run
   and drives its machine stages; `pipeline:recover` retries a stalled stage,
   resumes a run waiting for a person, and abandons one. Those are what somebody
   does when a run has already gone wrong.

8. **A service principal cannot resume or abandon.** A run awaiting a human
   decision that a worker could resume was never waiting for one. The actor is
   the admitted subject, never a command field.

9. **Two facts cross the context boundary:** EVT-WFL-001
   `pipeline.run.progressed.v1`, naming both stages so a consumer can tell a
   retry from an advance, and EVT-WFL-002 `pipeline.run.terminated.v1`, naming
   which of the three outcomes occurred. A run's acceptance stays local: a run
   that has been admitted and done nothing is not yet news.

10. **No deployable yet.** Like the four contexts before it, this waits on the
    identity decision (ADR-0006). It also does not yet drive the other contexts:
    it records where a run is, and something still has to do the work.

## A guardrail rule that was wrong and had never fired

`tools/config/architecture-boundaries.json` carried a rule forbidding
`internal/workflowops` from importing `internal/*/adapters/outbound`, with the
reason "a process manager never reads a foreign repository". It had never fired,
because the analyzer was scanning nothing until ADR-0026.

With the analyzer repaired and this context landed, the rule fired on Workflow
Operations importing **its own** outbound adapter, which is how it persists its
own runs. The rule's stated intent is about *foreign* repositories, and that is
already enforced independently by the `cross-context` rule: an import of another
context's outbound adapter is refused with or without it, which was checked
directly before removing it.

The rule was therefore removed rather than worked around with an allowlist, the
reason is recorded in the config's own comment, and
`TestAContextMayImportItsOwnOutboundAdapter` pins the distinction so the pair is
not forbidden outright again.

## What driving the pipeline with it found

`test/pipeline` now drives the whole editorial pipeline through this process
manager, with the orchestration in the composition-root position rather than
inside the context: a process manager that imported the contexts it coordinates
would make their models part of its own, and the layer table refuses it.
Workflow Operations knows stage names; what a stage means is knowledge the
wiring holds.

Doing that immediately found an off-by-one. A stage reached by completing the
one before it recorded no attempt, because only `Begin` counted. Every stage
after the first therefore had one more execution than its budget named. The
defect was invisible until a stage failed repeatedly, which is precisely when a
retry bound matters. Entering a machine stage now counts as an attempt;
arriving at a stage that needs a person does not, because the attempt starts
when somebody resumes the run.
`TestEnteringAStageCountsAsAnAttemptHoweverTheRunGotThere` holds it down.

## Consequences

### Positive

- A pass is now a thing with an identity, a position and a history, which is
  what makes "where did last night's run get to" answerable.
- Retrying one stage no longer means re-running the pipeline.

### Negative and accepted risks

- The process manager records progress; it does not yet call the other contexts.
  Wiring it to them is the obvious next step and is deliberately not done in the
  same change as defining the state machine.
- The retry budget is a fixed five attempts per stage, not a backoff policy and
  not per-stage. It is a bound rather than a tuning; a measured policy needs
  production behaviour to measure.
- A run has no deadline. A run left stalled stays stalled until a person acts.
  Making that visible is an alarm, which is cloud-tier work.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| Server-generated idempotency keys | The server cannot tell a retry from a new intent |
| Retrying inside the stage | A loop nothing records is a run nobody is told about |
| Leaving an exhausted run stalled | Its only legal next step is one nobody will take |
| One `pipeline:operate` grant | Collapses driving and recovering, so the thing that responds to trouble is the thing that caused it |
| Modelling abandonment as failure | Trains an operations team to ignore failures |

### Affected requirement, NFR and principle IDs

P-06 (explicit scope), P-07 (verified identity), P-11, P-12 (dependencies
inward), P-13. Events EVT-WFL-001, EVT-WFL-002. Commands CMD-WFL-001,
CMD-WFL-002. Grants `pipeline:read`, `pipeline:run`, `pipeline:recover`.

### Enforcement

`make verify`. Specifically `TestEveryRunCanReachATerminalState`,
`TestTheRunStateTableIsTheSpecification`, `TestTheStagesOnlyMoveForward`,
`TestTheSameIdempotencyKeyIsTheSameRun`,
`TestRetryingAStageIsBoundedThenTheRunIsEnded`,
`TestRecoveryIsAnOperatorsDecisionAndNotAWorkers` and
`TestTenantIsolationTwoTenantsMayUseTheSameIdempotencyKey`. Dropping the tenant
from the key partition, letting a service principal resume, and removing the
retry bound each fail a named test.

### Ratified at

G0.

## Related backlog items

WP-2.4 (operations API), WP-5.3, ADR-0006 (identity provider), ADR-0003/0004
(AWS SDK admission), ADR-0026 (the seams this run manages).
