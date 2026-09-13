package domain

import (
	"strings"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// MaxAttemptsPerStage bounds retrying one stage.
//
// A stage that has failed this many times is not going to succeed by being
// asked again, and a run that retried without limit would be a run nobody is
// told about. The bound is what turns a silent loop into a terminated run with
// a reason.
const MaxAttemptsPerStage = 5

// MaxIdempotencyKeyLength bounds the key a caller supplies.
const MaxIdempotencyKeyLength = 128

// RunId identifies one pipeline run.
type RunId struct{ value string }

// ParseRunId validates a run identifier.
func ParseRunId(raw string) (RunId, error) {
	if err := sk.ValidateOpaqueId("run", raw); err != nil {
		return RunId{}, newError(CodeInvalidId, "a pipeline run id is a run_ identifier in the opaque grammar")
	}
	return RunId{value: raw}, nil
}

func (r RunId) String() string { return r.value }
func (r RunId) IsZero() bool   { return r.value == "" }

// IdempotencyKey is what makes a command applied twice do what it did once.
//
// It is supplied by the caller, because only the caller knows whether two
// requests are the same intent. The platform's job is to honour it exactly: the
// same key is the same run, and the same key with different parameters is a
// mistake worth refusing rather than a second run worth starting.
type IdempotencyKey struct{ value string }

// ParseIdempotencyKey validates a key.
func ParseIdempotencyKey(raw string) (IdempotencyKey, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return IdempotencyKey{}, newError(CodeInvalidId,
			"starting a run needs an idempotency key; without one a retried request starts a second run")
	}
	if len(trimmed) > MaxIdempotencyKeyLength {
		return IdempotencyKey{}, newError(CodeInvalidId, "an idempotency key is at most %d characters", MaxIdempotencyKeyLength)
	}
	for _, r := range trimmed {
		if r < 0x21 || r > 0x7e {
			return IdempotencyKey{}, newError(CodeInvalidId,
				"an idempotency key is printable ASCII without spaces, so it is safe in a key and a log line")
		}
	}
	return IdempotencyKey{value: trimmed}, nil
}

func (k IdempotencyKey) String() string { return k.value }
func (k IdempotencyKey) IsZero() bool   { return k.value == "" }

// PipelineRun is one pass of the editorial pipeline for one tenant.
type PipelineRun struct {
	scope     sk.DataScope
	id        RunId
	key       IdempotencyKey
	state     RunState
	stage     Stage
	attempts  map[Stage]uint32
	reason    string
	endedBy   string
	version   uint64
	startedAt time.Time
	updatedAt time.Time
}

// AcceptRun admits a run at the first stage.
func AcceptRun(scope sk.DataScope, id RunId, key IdempotencyKey, now time.Time) (*PipelineRun, []Event, error) {
	if err := requireTenantScope(scope); err != nil {
		return nil, nil, err
	}
	if id.IsZero() {
		return nil, nil, newError(CodeInvalidId, "a pipeline run needs an id")
	}
	if key.IsZero() {
		return nil, nil, newError(CodeInvalidId, "a pipeline run needs an idempotency key")
	}
	at := now.UTC()
	r := &PipelineRun{
		scope: scope, id: id, key: key, state: StateAccepted, stage: orderedStages[0],
		attempts: map[Stage]uint32{}, version: 1, startedAt: at, updatedAt: at,
	}
	return r, []Event{RunAccepted{
		eventBase:      r.base(EventRunAccepted, at),
		IdempotencyKey: key.String(), FirstStage: r.stage,
	}}, nil
}

// RehydrateRun rebuilds a run from storage, re-checking what the constructor
// guaranteed. Storage is not trusted to have preserved it.
func RehydrateRun(
	scope sk.DataScope, id RunId, key IdempotencyKey, state RunState, stage Stage,
	attempts map[Stage]uint32, reason, endedBy string, version uint64, startedAt, updatedAt time.Time,
) (*PipelineRun, error) {
	if err := requireTenantScope(scope); err != nil {
		return nil, err
	}
	if id.IsZero() || key.IsZero() {
		return nil, newError(CodeInvalidId, "a stored run has an id and an idempotency key")
	}
	if _, err := ParseRunState(string(state)); err != nil {
		return nil, err
	}
	if _, err := ParseStage(string(stage)); err != nil {
		return nil, err
	}
	if version == 0 {
		return nil, newError(CodeVersionConflict, "a stored run has a version")
	}
	copied := make(map[Stage]uint32, len(attempts))
	for s, n := range attempts {
		if _, err := ParseStage(string(s)); err != nil {
			return nil, err
		}
		if n > MaxAttemptsPerStage {
			return nil, newError(CodeRetryExhausted, "a stored run records more attempts at a stage than are allowed")
		}
		copied[s] = n
	}
	if state == StateFailed && reason == "" {
		return nil, newError(CodeInvalidReason, "a failed run records why")
	}
	if state == StateAbandoned && endedBy == "" {
		return nil, newError(CodeInvalidActor, "an abandoned run names the person who ended it")
	}
	if state == StateAwaitingReview && !stage.NeedsAPerson() {
		return nil, newError(CodeIllegalTransition, "a stored run waits for a person only at a stage that needs one")
	}
	return &PipelineRun{
		scope: scope, id: id, key: key, state: state, stage: stage, attempts: copied,
		reason: reason, endedBy: endedBy, version: version,
		startedAt: startedAt.UTC(), updatedAt: updatedAt.UTC(),
	}, nil
}

func (r *PipelineRun) Scope() sk.DataScope  { return r.scope }
func (r *PipelineRun) Id() RunId            { return r.id }
func (r *PipelineRun) Key() IdempotencyKey  { return r.key }
func (r *PipelineRun) State() RunState      { return r.state }
func (r *PipelineRun) Stage() Stage         { return r.stage }
func (r *PipelineRun) Reason() string       { return r.reason }
func (r *PipelineRun) EndedBy() string      { return r.endedBy }
func (r *PipelineRun) Version() uint64      { return r.version }
func (r *PipelineRun) StartedAt() time.Time { return r.startedAt }
func (r *PipelineRun) UpdatedAt() time.Time { return r.updatedAt }

// Attempts is how many times a stage has been tried.
func (r *PipelineRun) Attempts(stage Stage) uint32 { return r.attempts[stage] }

// AttemptsByStage returns a copy, so a caller cannot reset a retry budget by
// reaching into the run.
func (r *PipelineRun) AttemptsByStage() map[Stage]uint32 {
	out := make(map[Stage]uint32, len(r.attempts))
	for s, n := range r.attempts {
		out[s] = n
	}
	return out
}

// Begin starts work on the current stage.
func (r *PipelineRun) Begin(now time.Time) ([]Event, error) {
	if err := CheckTransition(r.state, StateRunning); err != nil {
		return nil, err
	}
	if r.attempts[r.stage] >= MaxAttemptsPerStage {
		return nil, newError(CodeRetryExhausted,
			"the %s stage has been attempted %d times; asking again is not a plan", r.stage, MaxAttemptsPerStage)
	}
	r.attempts[r.stage]++
	from := r.stage
	r.advance(StateRunning, now)
	return []Event{RunProgressed{
		eventBase: r.base(EventRunProgressed, r.updatedAt),
		From:      from, To: r.stage, State: r.state, Attempt: r.attempts[r.stage], Retry: true,
	}}, nil
}

// CompleteStage finishes the current stage and moves to the next.
//
// If the next stage needs a person, the run rests there rather than proceeding:
// that is the documented review state, and it is reached by the pipeline's own
// shape rather than by a caller remembering to stop.
func (r *PipelineRun) CompleteStage(now time.Time) ([]Event, error) {
	if r.state != StateRunning {
		return nil, newError(CodeIllegalTransition, "only a running stage can be completed; this run is %s", r.state)
	}
	from := r.stage
	next, more := from.Next()
	if !more {
		if err := CheckTransition(r.state, StateCompleted); err != nil {
			return nil, err
		}
		r.advance(StateCompleted, now)
		return []Event{RunTerminated{
			eventBase: r.base(EventRunTerminated, r.updatedAt),
			Outcome:   StateCompleted, LastStage: from,
		}}, nil
	}
	if next.Rank() <= from.Rank() {
		return nil, newError(CodeStageNotMonotonic, "a run's stages only move forward")
	}

	to := StateRunning
	if next.NeedsAPerson() {
		to = StateAwaitingReview
	}
	// Moving from one machine stage to the next leaves the run RUNNING. That is
	// a stage move, not a state move, so the no-self-transition rule does not
	// apply to it: what must hold here is that the stage went forward, and that
	// is checked above.
	if to != r.state {
		if err := CheckTransition(r.state, to); err != nil {
			return nil, err
		}
	}
	r.stage = next
	// Entering a machine stage is an attempt at it. Counting only the attempts
	// that go through Begin would leave every stage after the first with one
	// more execution than its budget names, which is the kind of off-by-one
	// that is only visible when something fails repeatedly.
	//
	// A stage that needs a person is not attempted by arriving at it: the
	// attempt starts when someone resumes the run.
	if to == StateRunning {
		r.attempts[next]++
	}
	r.advance(to, now)
	return []Event{RunProgressed{
		eventBase: r.base(EventRunProgressed, r.updatedAt),
		From:      from, To: next, State: r.state, Attempt: r.attempts[next],
	}}, nil
}

// StageFailed records that the current stage's attempt did not succeed.
//
// With attempts left the run stalls and may be retried. With the budget spent
// the run is failed here rather than left stalled, because a run whose only
// legal next step is one nobody will take is a stuck run with extra steps.
func (r *PipelineRun) StageFailed(reason string, now time.Time) ([]Event, error) {
	if r.state != StateRunning {
		return nil, newError(CodeIllegalTransition, "only a running stage can fail; this run is %s", r.state)
	}
	if reason == "" {
		return nil, newError(CodeInvalidReason, "a failed stage records why, so a retry is a decision rather than a reflex")
	}
	if r.attempts[r.stage] >= MaxAttemptsPerStage {
		return r.Fail(reason, now)
	}
	from := r.stage
	r.reason = reason
	r.advance(StateStalled, now)
	return []Event{RunProgressed{
		eventBase: r.base(EventRunProgressed, r.updatedAt),
		From:      from, To: from, State: r.state, Attempt: r.attempts[from], Retry: true,
	}}, nil
}

// Retry begins the current stage again after a stall.
func (r *PipelineRun) Retry(now time.Time) ([]Event, error) {
	if r.state != StateStalled {
		return nil, newError(CodeIllegalTransition, "only a stalled run is retried; this run is %s", r.state)
	}
	r.reason = ""
	return r.Begin(now)
}

// Resume restarts a run that was waiting for a person, naming them.
func (r *PipelineRun) Resume(actor string, now time.Time) ([]Event, error) {
	if actor == "" {
		return nil, newError(CodeInvalidActor,
			"resuming a run names the person who decided to; a run that resumed itself was never waiting for one")
	}
	if r.state != StateAwaitingReview {
		return nil, newError(CodeIllegalTransition, "only a run awaiting review is resumed; this run is %s", r.state)
	}
	return r.Begin(now)
}

// Fail ends a run for a recorded reason.
func (r *PipelineRun) Fail(reason string, now time.Time) ([]Event, error) {
	if err := CheckTransition(r.state, StateFailed); err != nil {
		return nil, err
	}
	if reason == "" {
		return nil, newError(CodeInvalidReason, "a failed run records why, so an operator is not left guessing")
	}
	r.reason = reason
	r.advance(StateFailed, now)
	return []Event{RunTerminated{
		eventBase: r.base(EventRunTerminated, r.updatedAt),
		Outcome:   StateFailed, LastStage: r.stage, Reason: reason,
	}}, nil
}

// Abandon ends a run because a person decided to stop it.
//
// It is deliberately not failure. A run someone stopped on purpose is not an
// incident, and recording it as one teaches an operations team to ignore the
// alert that matters.
func (r *PipelineRun) Abandon(actor, reason string, now time.Time) ([]Event, error) {
	if err := CheckTransition(r.state, StateAbandoned); err != nil {
		return nil, err
	}
	if actor == "" {
		return nil, newError(CodeInvalidActor, "abandoning a run names the person who ended it")
	}
	r.endedBy = actor
	r.reason = reason
	r.advance(StateAbandoned, now)
	return []Event{RunTerminated{
		eventBase: r.base(EventRunTerminated, r.updatedAt),
		Outcome:   StateAbandoned, LastStage: r.stage, Reason: reason, EndedBy: actor,
	}}, nil
}

func (r *PipelineRun) advance(to RunState, now time.Time) {
	r.state = to
	r.version++
	r.updatedAt = now.UTC()
}

func (r *PipelineRun) base(name string, at time.Time) eventBase {
	return eventBase{
		name: name, scope: r.scope, aggregateType: AggregatePipelineRun,
		aggregate: r.id.String(), version: r.version, at: at,
	}
}

// requireTenantScope refuses the platform scope. A pipeline run is one tenant's
// work over one tenant's content.
func requireTenantScope(scope sk.DataScope) error {
	if err := scope.Validate(); err != nil {
		return newError(CodeInvalidScope, "no usable data scope was supplied")
	}
	if !scope.IsTenant() {
		return newError(CodeInvalidScope, "pipeline runs are tenant-owned; the platform scope has none")
	}
	return nil
}
