package domain_test

import (
	"errors"
	"testing"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

var t0 = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

func runId(t *testing.T) domain.RunId {
	t.Helper()
	id, err := domain.ParseRunId("run_3k9m2q4x7b8vn5htgpr61z")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func key(t *testing.T, raw string) domain.IdempotencyKey {
	t.Helper()
	k, err := domain.ParseIdempotencyKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func accepted(t *testing.T, scope sk.DataScope) *domain.PipelineRun {
	t.Helper()
	r, events, err := domain.AcceptRun(scope, runId(t), key(t, "nightly-2026-03-01"), t0)
	if err != nil {
		t.Fatalf("AcceptRun: %v", err)
	}
	if len(events) != 1 || events[0].EventName() != domain.EventRunAccepted {
		t.Fatalf("accepting produced %v", names(events))
	}
	return r
}

// The documented invariant is that every run reaches a terminal or review
// state. That is only true if no state exists from which a terminal state is
// unreachable, so it is checked over the table itself rather than read off it.
func TestEveryRunCanReachATerminalState(t *testing.T) {
	for _, start := range domain.AllRunStates() {
		seen := map[domain.RunState]bool{start: true}
		queue := []domain.RunState{start}
		reached := false
		for len(queue) > 0 && !reached {
			current := queue[0]
			queue = queue[1:]
			if current.IsTerminal() {
				reached = true
				break
			}
			for _, next := range domain.ReachableFrom(current) {
				if !seen[next] {
					seen[next] = true
					queue = append(queue, next)
				}
			}
		}
		if !reached {
			t.Errorf("no terminal state is reachable from %s; a run there is stuck", start)
		}
	}
}

// The state table is the specification, self-transitions included.
func TestTheRunStateTableIsTheSpecification(t *testing.T) {
	legal := map[string]bool{
		"ACCEPTED>RUNNING": true, "ACCEPTED>FAILED": true, "ACCEPTED>ABANDONED": true,
		"RUNNING>AWAITING_REVIEW": true, "RUNNING>STALLED": true, "RUNNING>COMPLETED": true,
		"RUNNING>FAILED": true, "RUNNING>ABANDONED": true,
		"STALLED>RUNNING": true, "STALLED>FAILED": true, "STALLED>ABANDONED": true,
		"AWAITING_REVIEW>RUNNING": true, "AWAITING_REVIEW>ABANDONED": true, "AWAITING_REVIEW>FAILED": true,
	}
	states := domain.AllRunStates()
	if len(states) != 7 {
		t.Fatalf("there are %d states", len(states))
	}
	for _, from := range states {
		for _, to := range states {
			k := from.String() + ">" + to.String()
			err := domain.CheckTransition(from, to)
			if legal[k] && err != nil {
				t.Errorf("%s is refused: %v", k, err)
			}
			if !legal[k] && err == nil {
				t.Errorf("%s is allowed", k)
			}
		}
	}
	for _, bad := range []string{"", "running", "DONE", "PAUSED"} {
		if _, err := domain.ParseRunState(bad); !errors.Is(err, domain.ErrUnknownState) {
			t.Errorf("ParseRunState(%q) was accepted", bad)
		}
	}
}

// The stages are ordered and the order is the specification.
func TestTheStagesOnlyMoveForward(t *testing.T) {
	stages := domain.AllStages()
	if len(stages) != 5 {
		t.Fatalf("there are %d stages", len(stages))
	}
	for i, s := range stages {
		if s.Rank() != i {
			t.Errorf("%s ranks %d, want %d", s, s.Rank(), i)
		}
		next, more := s.Next()
		if i == len(stages)-1 {
			if more || !s.IsLast() {
				t.Errorf("%s is not recognised as the last stage", s)
			}
			continue
		}
		if !more || next.Rank() != i+1 {
			t.Errorf("%s is followed by %s", s, next)
		}
	}
	if !domain.StageReview.NeedsAPerson() {
		t.Error("the review stage does not need a person")
	}
	for _, s := range stages {
		if s != domain.StageReview && s.NeedsAPerson() {
			t.Errorf("%s claims to need a person", s)
		}
	}
	for _, bad := range []string{"", "acquire", "PUBLISH", "REVIEWED"} {
		if _, err := domain.ParseStage(bad); !errors.Is(err, domain.ErrInvalidStage) {
			t.Errorf("ParseStage(%q) was accepted", bad)
		}
	}
	var unknown domain.Stage = "NOPE"
	if unknown.Rank() != -1 {
		t.Error("an unknown stage has a rank")
	}
	if _, more := unknown.Next(); more {
		t.Error("an unknown stage has a successor")
	}
}

// A run walks the pipeline, rests where a person is needed, and ends.
func TestARunWalksThePipelineAndRestsWhereAPersonIsNeeded(t *testing.T) {
	p := tenanttest.Paired(t)
	run := accepted(t, p.A.Scope)
	if run.State() != domain.StateAccepted || run.Stage() != domain.StageAcquire {
		t.Fatalf("a new run is %+v", run)
	}

	// Acquire, normalize, deduplicate, then rest at review.
	for _, stage := range []domain.Stage{domain.StageAcquire, domain.StageNormalize, domain.StageDeduplicate} {
		if run.Stage() != stage {
			t.Fatalf("the run is at %s, want %s", run.Stage(), stage)
		}
		if run.State() != domain.StateRunning {
			if _, err := run.Begin(t0); err != nil {
				t.Fatalf("Begin at %s: %v", stage, err)
			}
		}
		if _, err := run.CompleteStage(t0); err != nil {
			t.Fatalf("CompleteStage at %s: %v", stage, err)
		}
	}
	if run.Stage() != domain.StageReview || run.State() != domain.StateAwaitingReview {
		t.Fatalf("the run did not rest at review: %s / %s", run.Stage(), run.State())
	}

	// A run waiting for a person does not resume itself.
	if _, err := run.Resume("", t0); !errors.Is(err, domain.ErrInvalidActor) {
		t.Errorf("a run resumed itself: %v", err)
	}
	if _, err := run.CompleteStage(t0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Errorf("a resting run completed its stage without being resumed: %v", err)
	}

	events, err := run.Resume("editor-7", t0.Add(time.Hour))
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if run.State() != domain.StateRunning || len(events) != 1 {
		t.Fatalf("a resumed run is %s with facts %v", run.State(), names(events))
	}
	if _, err := run.CompleteStage(t0); err != nil {
		t.Fatal(err)
	}
	if run.Stage() != domain.StageAssemble || run.State() != domain.StateRunning {
		t.Fatalf("the run is %s / %s after review", run.Stage(), run.State())
	}

	final, err := run.CompleteStage(t0.Add(2 * time.Hour))
	if err != nil {
		t.Fatalf("CompleteStage at the last stage: %v", err)
	}
	if run.State() != domain.StateCompleted {
		t.Fatalf("the run ended as %s", run.State())
	}
	terminated, ok := final[0].(domain.RunTerminated)
	if !ok || terminated.Outcome != domain.StateCompleted || terminated.LastStage != domain.StageAssemble {
		t.Errorf("the termination fact is %+v", final[0])
	}
	if _, err := run.Begin(t0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Error("a completed run was restarted")
	}
}

// A stage is retried a bounded number of times, then the run is failed rather
// than left stalled where nobody is told.
func TestRetryingAStageIsBoundedThenTheRunIsEnded(t *testing.T) {
	p := tenanttest.Paired(t)
	run := accepted(t, p.A.Scope)

	for attempt := uint32(1); attempt <= domain.MaxAttemptsPerStage; attempt++ {
		var events []domain.Event
		var err error
		if attempt == 1 {
			events, err = run.Begin(t0)
		} else {
			events, err = run.Retry(t0)
		}
		if err != nil {
			t.Fatalf("attempt %d: %v", attempt, err)
		}
		if run.Attempts(domain.StageAcquire) != attempt || run.State() != domain.StateRunning {
			t.Fatalf("attempt %d left the run at %d attempts in %s", attempt, run.Attempts(domain.StageAcquire), run.State())
		}
		progressed, ok := events[0].(domain.RunProgressed)
		if !ok || !progressed.Retry || progressed.Attempt != attempt {
			t.Errorf("the progress fact is %+v", events[0])
		}

		if _, err := run.StageFailed("", t0); !errors.Is(err, domain.ErrInvalidReason) {
			t.Error("a stage failed for no recorded reason")
		}
		terminal, err := run.StageFailed("the source was unreachable", t0)
		if err != nil {
			t.Fatalf("StageFailed on attempt %d: %v", attempt, err)
		}
		if attempt < domain.MaxAttemptsPerStage {
			if run.State() != domain.StateStalled {
				t.Fatalf("attempt %d left the run in %s, want STALLED", attempt, run.State())
			}
			continue
		}
		// The budget is spent, so the run is failed here rather than stalled
		// with a next step nobody will take.
		if run.State() != domain.StateFailed || run.Reason() == "" {
			t.Fatalf("the exhausted run is %s with reason %q", run.State(), run.Reason())
		}
		if _, ok := terminal[0].(domain.RunTerminated); !ok {
			t.Errorf("exhausting the budget produced %v", names(terminal))
		}
	}

	if _, err := run.Retry(t0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Error("a failed run was retried")
	}

	// Beginning a stage whose budget is already spent is refused outright.
	fresh := accepted(t, p.A.Scope)
	stored, err := domain.RehydrateRun(p.A.Scope, fresh.Id(), fresh.Key(), domain.StateStalled,
		domain.StageAcquire, map[domain.Stage]uint32{domain.StageAcquire: domain.MaxAttemptsPerStage}, "", "", 2, t0, t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stored.Retry(t0); !errors.Is(err, domain.ErrRetryExhausted) {
		t.Fatalf("a stage was attempted beyond its budget: %v", err)
	}
	// It is still endable, which is the point of the bound.
	if _, err := stored.Fail("the acquire stage did not succeed within its attempt budget", t0); err != nil {
		t.Fatalf("an exhausted run could not be ended: %v", err)
	}

	// The attempt map handed out is a copy.
	counts := stored.AttemptsByStage()
	counts[domain.StageAcquire] = 0
	if stored.Attempts(domain.StageAcquire) == 0 {
		t.Error("resetting the returned map reset the run's retry budget")
	}
}

// Abandoning is not failing. A run someone stopped on purpose is not an
// incident, and the fact keeps them apart.
func TestAbandoningARunIsNotFailingIt(t *testing.T) {
	p := tenanttest.Paired(t)

	abandoned := accepted(t, p.A.Scope)
	if _, err := abandoned.Abandon("", "", t0); !errors.Is(err, domain.ErrInvalidActor) {
		t.Error("a run was abandoned by nobody")
	}
	events, err := abandoned.Abandon("editor-7", "the source was retired", t0)
	if err != nil {
		t.Fatalf("Abandon: %v", err)
	}
	terminated, ok := events[0].(domain.RunTerminated)
	if !ok || terminated.Outcome != domain.StateAbandoned || terminated.EndedBy != "editor-7" {
		t.Fatalf("the termination fact is %+v", events[0])
	}
	if abandoned.State() != domain.StateAbandoned || abandoned.EndedBy() != "editor-7" {
		t.Errorf("the abandoned run is %+v", abandoned)
	}

	failed := accepted(t, p.A.Scope)
	if _, err := failed.Fail("", t0); !errors.Is(err, domain.ErrInvalidReason) {
		t.Error("a run failed for no recorded reason")
	}
	if _, err := failed.Fail("the source was unreachable", t0); err != nil {
		t.Fatal(err)
	}
	if failed.State() == abandoned.State() {
		t.Error("failing and abandoning produce the same state")
	}
	if _, err := failed.Abandon("editor-7", "", t0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Error("a failed run was abandoned afterwards")
	}
}

// An idempotency key is required and bounded, because a retried request without
// one starts a second run.
func TestAnIdempotencyKeyIsRequiredAndBounded(t *testing.T) {
	long := make([]byte, domain.MaxIdempotencyKeyLength+1)
	for i := range long {
		long[i] = 'a'
	}
	for name, raw := range map[string]string{
		"empty":        "",
		"blank":        "   ",
		"with a space": "nightly run",
		"with a tab":   "nightly\trun",
		"non-ascii":    "nightly-café",
		"too long":     string(long),
	} {
		if _, err := domain.ParseIdempotencyKey(raw); !errors.Is(err, domain.ErrInvalidId) {
			t.Errorf("an idempotency key %s was accepted", name)
		}
	}
	good, err := domain.ParseIdempotencyKey("  nightly-2026-03-01  ")
	if err != nil || good.String() != "nightly-2026-03-01" || good.IsZero() {
		t.Errorf("a padded key became %q: %v", good, err)
	}
	for _, bad := range []string{"", "run", "run_short", "art_3k9m2q4x7b8vn5htgpr61z"} {
		if _, err := domain.ParseRunId(bad); !errors.Is(err, domain.ErrInvalidId) {
			t.Errorf("ParseRunId(%q) was accepted", bad)
		}
	}
}

// TestTenantIsolationAPipelineRunIsOwnedByOneTenant keeps the scope on the
// aggregate rather than on the caller's word.
func TestTenantIsolationAPipelineRunIsOwnedByOneTenant(t *testing.T) {
	p := tenanttest.Paired(t)
	for name, scope := range map[string]sk.DataScope{"platform": sk.PlatformScope(), "unset": {}} {
		if _, _, err := domain.AcceptRun(scope, runId(t), key(t, "k"), t0); !errors.Is(err, domain.ErrInvalidScope) {
			t.Errorf("a run was accepted under the %s scope: %v", name, err)
		}
	}
	run := accepted(t, p.A.Scope)
	events, err := run.Begin(t0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if !e.Scope().Equal(p.A.Scope) || e.Scope().Equal(p.B.Scope) {
			t.Errorf("a fact escaped its scope: %+v", e)
		}
	}
}

// A stored run is re-checked when it is read back.
func TestAStoredRunIsRecheckedWhenItIsReadBack(t *testing.T) {
	p := tenanttest.Paired(t)
	attempts := map[domain.Stage]uint32{domain.StageAcquire: 2}

	stored, err := domain.RehydrateRun(p.A.Scope, runId(t), key(t, "k"), domain.StateRunning,
		domain.StageNormalize, attempts, "", "", 3, t0, t0)
	if err != nil {
		t.Fatalf("RehydrateRun: %v", err)
	}
	if stored.Attempts(domain.StageAcquire) != 2 || stored.Stage() != domain.StageNormalize || stored.Version() != 3 {
		t.Errorf("a stored run did not rebuild: %+v", stored)
	}
	// The map handed in is copied, so a caller keeping it cannot change the run.
	attempts[domain.StageAcquire] = 99
	if stored.Attempts(domain.StageAcquire) != 2 {
		t.Error("the run kept the caller's map")
	}

	for name, call := range map[string]func() error{
		"platform scope": func() error {
			_, err := domain.RehydrateRun(sk.PlatformScope(), runId(t), key(t, "k"), domain.StateRunning, domain.StageAcquire, nil, "", "", 1, t0, t0)
			return err
		},
		"no key": func() error {
			_, err := domain.RehydrateRun(p.A.Scope, runId(t), domain.IdempotencyKey{}, domain.StateRunning, domain.StageAcquire, nil, "", "", 1, t0, t0)
			return err
		},
		"unknown state": func() error {
			_, err := domain.RehydrateRun(p.A.Scope, runId(t), key(t, "k"), domain.RunState("PAUSED"), domain.StageAcquire, nil, "", "", 1, t0, t0)
			return err
		},
		"unknown stage": func() error {
			_, err := domain.RehydrateRun(p.A.Scope, runId(t), key(t, "k"), domain.StateRunning, domain.Stage("PUBLISH"), nil, "", "", 1, t0, t0)
			return err
		},
		"no version": func() error {
			_, err := domain.RehydrateRun(p.A.Scope, runId(t), key(t, "k"), domain.StateRunning, domain.StageAcquire, nil, "", "", 0, t0, t0)
			return err
		},
		"attempts beyond the budget": func() error {
			_, err := domain.RehydrateRun(p.A.Scope, runId(t), key(t, "k"), domain.StateRunning, domain.StageAcquire,
				map[domain.Stage]uint32{domain.StageAcquire: domain.MaxAttemptsPerStage + 1}, "", "", 1, t0, t0)
			return err
		},
		"failed with no reason": func() error {
			_, err := domain.RehydrateRun(p.A.Scope, runId(t), key(t, "k"), domain.StateFailed, domain.StageAcquire, nil, "", "", 1, t0, t0)
			return err
		},
		"abandoned by nobody": func() error {
			_, err := domain.RehydrateRun(p.A.Scope, runId(t), key(t, "k"), domain.StateAbandoned, domain.StageAcquire, nil, "", "", 1, t0, t0)
			return err
		},
		"awaiting review at a machine stage": func() error {
			_, err := domain.RehydrateRun(p.A.Scope, runId(t), key(t, "k"), domain.StateAwaitingReview, domain.StageAcquire, nil, "", "", 1, t0, t0)
			return err
		},
	} {
		if err := call(); err == nil {
			t.Errorf("a stored run with %s was accepted", name)
		}
	}
}

func names(events []domain.Event) []string {
	out := make([]string, 0, len(events))
	for _, e := range events {
		out = append(out, e.EventName())
	}
	return out
}

// Entering a stage is an attempt at it, however the run got there.
//
// This exists because it once was not true: a stage reached by completing the
// one before it recorded no attempt, so every stage after the first had one
// more execution than its budget named. The defect was invisible until a stage
// failed repeatedly, which is exactly when a retry bound matters.
func TestEnteringAStageCountsAsAnAttemptHoweverTheRunGotThere(t *testing.T) {
	p := tenanttest.Paired(t)
	run := accepted(t, p.A.Scope)

	if _, err := run.Begin(t0); err != nil {
		t.Fatal(err)
	}
	if run.Attempts(domain.StageAcquire) != 1 {
		t.Fatalf("beginning the first stage recorded %d attempts", run.Attempts(domain.StageAcquire))
	}
	if _, err := run.CompleteStage(t0); err != nil {
		t.Fatal(err)
	}
	if run.Stage() != domain.StageNormalize || run.Attempts(domain.StageNormalize) != 1 {
		t.Fatalf("advancing into %s recorded %d attempts, want 1", run.Stage(), run.Attempts(run.Stage()))
	}

	// The budget therefore covers total executions, not just retries.
	executions := 1
	for {
		before := run.State()
		if _, err := run.StageFailed("it did not work", t0); err != nil {
			t.Fatalf("StageFailed after %d executions: %v", executions, err)
		}
		if run.State() == domain.StateFailed {
			break
		}
		if before == run.State() {
			t.Fatal("a failed stage did not move the run")
		}
		if _, err := run.Retry(t0); err != nil {
			t.Fatalf("Retry after %d executions: %v", executions, err)
		}
		executions++
	}
	if executions != domain.MaxAttemptsPerStage {
		t.Errorf("the stage executed %d times against a budget of %d", executions, domain.MaxAttemptsPerStage)
	}

	// Arriving at a stage that needs a person is not an attempt at it: the
	// attempt starts when somebody resumes the run.
	second := accepted(t, p.A.Scope)
	if _, err := second.Begin(t0); err != nil {
		t.Fatal(err)
	}
	for second.State() != domain.StateAwaitingReview {
		if _, err := second.CompleteStage(t0); err != nil {
			t.Fatal(err)
		}
	}
	if second.Attempts(domain.StageReview) != 0 {
		t.Errorf("arriving at review recorded %d attempts", second.Attempts(domain.StageReview))
	}
	if _, err := second.Resume("editor-7", t0); err != nil {
		t.Fatal(err)
	}
	if second.Attempts(domain.StageReview) != 1 {
		t.Errorf("resuming recorded %d attempts at review", second.Attempts(domain.StageReview))
	}
}
