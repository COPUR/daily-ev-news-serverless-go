package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	wflapp "github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/application"
)

// The process manager records where a run is; something still has to do the
// work. That something is a composition root, and this is the composition root
// position, so the orchestrator lives here.
//
// It deliberately does not live in internal/workflowops. A process manager that
// imported the contexts it coordinates would make their models part of its own,
// and the layer table refuses it (ADR-0027, DDD-004). Workflow Operations knows
// stage names; what a stage means is knowledge the wiring holds.

// pipelineState is what one run carries between its stages.
type pipelineState struct {
	envelope  events.Envelope
	payload   events.RawItemAcceptedV1
	articleId string
	revision  uint64
	issueId   string
	// normalizedAt is when normalization was first attempted: the start of
	// the horizon the inline content relay covers.
	normalizedAt time.Time
}

// stageWork does the work one stage names.
//
// It takes the admitted context rather than a scope because every use case it
// reaches takes one: the tenant a stage acts for is the tenant the driver was
// admitted to, never a value read out of the state it carries.
//
// It is a function rather than a method set so the composition root supplies
// each stage independently, and so a test can substitute one stage without a
// failure switch living in the driver. A driver that knew how to fail on
// purpose would be carrying test scaffolding into production wiring.
type stageWork func(ctx context.Context, tctx sk.TenantContext, state *pipelineState) error

// orchestrator drives one pipeline run to a terminal state.
//
// It holds no state of its own between calls: one orchestrator serves every
// tenant, and the scope arrives with each drive.
type orchestrator struct {
	workflow *wflapp.Service
	stages   map[string]stageWork
	// budget bounds one drive. It is what turns "the run never terminated"
	// into a reported failure rather than a process that spins.
	budget int
}

// newOrchestrator wires the driver.
//
// Work must exist for every stage the process manager can name. A missing
// stage is a wiring error at startup rather than a run that dies on reaching
// the one nobody implemented.
func newOrchestrator(workflow *wflapp.Service, stages map[string]stageWork, budget int) (*orchestrator, error) {
	switch {
	case workflow == nil:
		return nil, errors.New("pipeline-worker: the workflow operations service is not wired")
	case len(stages) == 0:
		return nil, errors.New("pipeline-worker: no stage work is wired")
	case budget <= 0:
		return nil, errors.New("pipeline-worker: driving a run needs a positive step budget")
	}
	wired := make(map[string]stageWork, len(stages))
	for _, name := range wflapp.AllStageNames() {
		work, ok := stages[name]
		if !ok || work == nil {
			return nil, fmt.Errorf("pipeline-worker: no work is wired for the %s stage", name)
		}
		wired[name] = work
	}
	return &orchestrator{workflow: workflow, stages: wired, budget: budget}, nil
}

// startAndDrive is the worker's entry: it starts one run and drives it to a
// terminal state, or to the review rest where it waits for a person.
//
// The command carries the caller's idempotency key, because only the caller
// knows whether two requests are the same intent. A key that matched an
// earlier run returns that run, and driving it again is safe: every stage
// reached is a transition the process manager either permits or refuses.
func (o *orchestrator) startAndDrive(
	ctx context.Context, tctx sk.TenantContext, cmd wflapp.StartRunCommand,
) (wflapp.RunResult, *pipelineState, error) {
	run, err := o.workflow.StartRun(ctx, tctx, cmd)
	if err != nil {
		return wflapp.RunResult{}, nil, fmt.Errorf("starting the run: %w", err)
	}
	state := &pipelineState{}
	final, err := o.drive(ctx, tctx, run, state)
	return final, state, err
}

// continueRun drives a run a person has resumed, from where it rests, with the
// state the run carried so far.
//
// It reads the run under the caller's admitted context, so a run of another
// tenant is not found rather than driven.
func (o *orchestrator) continueRun(
	ctx context.Context, tctx sk.TenantContext, runId string, state *pipelineState,
) (wflapp.RunResult, error) {
	if state == nil {
		return wflapp.RunResult{}, errors.New("pipeline-worker: continuing a run needs the state it carried")
	}
	run, err := o.workflow.GetRun(ctx, tctx, "", runId)
	if err != nil {
		return wflapp.RunResult{}, fmt.Errorf("reading the run: %w", err)
	}
	return o.drive(ctx, tctx, run, state)
}

// drive walks a run to a terminal state or to the review rest, doing each
// stage's work and reporting the outcome back to the process manager.
//
// Every branch is a command the process manager validates: this loop decides
// nothing about whether a transition is legal, it only offers one and carries
// the answer forward. The step budget is what turns a run that never
// terminated into a reported failure rather than a hang.
func (o *orchestrator) drive(
	ctx context.Context, tctx sk.TenantContext, run wflapp.RunResult, state *pipelineState,
) (wflapp.RunResult, error) {
	current := run
	for step := 0; step < o.budget; step++ {
		switch current.State {
		case wflapp.StateCompleted, wflapp.StateFailed, wflapp.StateAbandoned:
			return current, nil

		case wflapp.StateAccepted:
			next, err := o.workflow.BeginStage(ctx, tctx, runCommandFor(current))
			if err != nil {
				return current, fmt.Errorf("beginning the %s stage: %w", current.Stage, err)
			}
			current = next

		case wflapp.StateAwaitingReview:
			// The run rests here for a person, and the drive ends with it. The
			// driver does not resume it, even under a person's context: the
			// resumption is that person's own command through Workflow
			// Operations after they have read and approved the article, and a
			// driver that resumed would turn starting a run into approving its
			// output (P-21). continueRun picks the run up once resumed.
			return current, nil

		case wflapp.StateStalled:
			next, err := o.workflow.RetryStage(ctx, tctx, runCommandFor(current))
			if err != nil {
				return current, fmt.Errorf("retrying the %s stage: %w", current.Stage, err)
			}
			current = next

		case wflapp.StateRunning:
			next, err := o.runStage(ctx, tctx, current, state)
			if err != nil {
				return current, err
			}
			current = next

		default:
			return current, fmt.Errorf(
				"pipeline-worker: the run is in a state this driver does not know: %q", current.State)
		}
	}
	return current, fmt.Errorf(
		"pipeline-worker: the run did not reach a terminal state within %d steps", o.budget)
}

// runStage does the work the current stage names and reports the outcome.
//
// A stage that returns an error is reported as a failed attempt rather than
// retried here: whether there is another attempt left is the process manager's
// decision, and a driver that retried inside a stage would make the retry
// invisible to everyone watching.
func (o *orchestrator) runStage(
	ctx context.Context, tctx sk.TenantContext, current wflapp.RunResult, state *pipelineState,
) (wflapp.RunResult, error) {
	work, ok := o.stages[current.Stage]
	if !ok {
		return wflapp.RunResult{}, fmt.Errorf(
			"pipeline-worker: the run names a stage no work is wired for: %q", current.Stage)
	}
	if workErr := work(ctx, tctx, state); workErr != nil {
		failing := runCommandFor(current)
		failing.Reason = workErr.Error()
		next, err := o.workflow.FailStage(ctx, tctx, failing)
		if err != nil {
			return wflapp.RunResult{}, fmt.Errorf("recording the failed %s stage: %w", current.Stage, err)
		}
		return next, nil
	}
	next, err := o.workflow.CompleteStage(ctx, tctx, runCommandFor(current))
	if err != nil {
		return wflapp.RunResult{}, fmt.Errorf("completing the %s stage: %w", current.Stage, err)
	}
	return next, nil
}

// runCommandFor names the run and the version the driver last read, so a run
// that moved on underneath it is a conflict rather than a lost update.
func runCommandFor(run wflapp.RunResult) wflapp.RunCommand {
	return wflapp.RunCommand{RunId: run.RunId, ExpectedVersion: run.Version}
}
