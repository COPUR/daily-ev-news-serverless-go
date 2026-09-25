package application

import (
	"context"
	"errors"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

// Listings are bounded here, not trusted from the caller.
const (
	DefaultPageLimit = 25
	MaxPageLimit     = 100
)

// The grants this context requires, from the grant register in the tenant
// access implementation plan.
const (
	// GrantRead lists and reads runs.
	GrantRead sk.Grant = "pipeline:read"
	// GrantRun starts a run and drives its machine stages.
	GrantRun sk.Grant = "pipeline:run"
	// GrantRecover retries a stalled stage, resumes a run waiting for a person,
	// and abandons one. These are the operator's decisions, separate from
	// starting a run, because they are what someone does when a run has already
	// gone wrong.
	GrantRecover sk.Grant = "pipeline:recover"
)

// StartRunCommand asks for one pipeline run.
//
// The idempotency key is required and comes from the caller, because only the
// caller knows whether two requests are the same intent.
type StartRunCommand struct {
	AssertedTenant string
	RunId          string
	IdempotencyKey string
}

// RunCommand names a run and the version the caller read.
type RunCommand struct {
	AssertedTenant  string
	RunId           string
	ExpectedVersion uint64
	Reason          string
}

// Service is the Workflow operations use-case layer.
type Service struct {
	runs  PipelineRunRepository
	clock sk.Clock
	ids   sk.IdGenerator
}

// NewService wires the ports.
func NewService(runs PipelineRunRepository, clock sk.Clock, ids sk.IdGenerator) (*Service, error) {
	switch {
	case runs == nil:
		return nil, newError(CodeMisconfigured, "the pipeline run repository port is not wired")
	case clock == nil:
		return nil, newError(CodeMisconfigured, "no clock was injected")
	case ids == nil:
		return nil, newError(CodeMisconfigured, "no id generator was injected")
	}
	return &Service{runs: runs, clock: clock, ids: ids}, nil
}

// scopeFor derives the scope for one call and checks the grant it needs.
//
// A missing grant is refused exactly like a failed admission, so a caller
// cannot tell "you are not in this tenant" from "you are, but you lack this
// capability" and learn its own membership by comparing errors.
func (s *Service) scopeFor(tctx sk.TenantContext, asserted string, required sk.Grant) (sk.DataScope, error) {
	scope := tctx.Scope()
	if err := scope.Validate(); err != nil {
		return sk.DataScope{}, wrapError(CodeNotAdmitted, err, "the request carries no admitted tenant context")
	}
	if !scope.IsTenant() {
		return sk.DataScope{}, newError(CodeNotAdmitted, "pipeline runs are tenant-owned; a platform context cannot act here")
	}
	if asserted != "" {
		if err := tctx.AssertTenant(asserted); err != nil {
			return sk.DataScope{}, wrapError(CodeNotAdmitted, err, "the tenant asserted by the caller does not match the admitted tenant")
		}
	}
	// A system principal holds no membership and so no grant; its authority is
	// the service allowlist. It is still confined to the scope it names.
	if !tctx.IsSystem() && !tctx.HasGrant(required) {
		return sk.DataScope{}, newError(CodeNotAdmitted, "the admitted membership does not carry the %s grant", required)
	}
	return scope, nil
}

// StartRun admits one run, or returns the run an earlier request with the same
// key already started.
//
// The key is looked up before the run is built, and the create is still allowed
// to lose: two concurrent requests with one key produce one run, and whichever
// loses the race reads the winner rather than refusing. That is what makes the
// command idempotent rather than merely usually idempotent.
//
// A run id the caller names is read before the key, so a malformed one is a
// malformed command whether or not the key already names a run. The request's
// fingerprint is stored with the claim when the key is first used (DKB-13);
// a replay is judged by the run id it names (replayOf).
func (s *Service) StartRun(ctx context.Context, tctx sk.TenantContext, cmd StartRunCommand) (RunResult, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantRun)
	if err != nil {
		return RunResult{}, err
	}
	key, err := domain.ParseIdempotencyKey(cmd.IdempotencyKey)
	if err != nil {
		return RunResult{}, wrapError(CodeInvalidCommand, err, "the command carries no usable idempotency key")
	}
	var named domain.RunId
	if cmd.RunId != "" {
		if named, err = domain.ParseRunId(cmd.RunId); err != nil {
			return RunResult{}, wrapError(CodeInvalidCommand, err, "the command names no valid run id")
		}
	}

	if claim, err := s.runs.LoadByKey(ctx, scope, key); err == nil {
		return replayOf(scope, claim, named)
	} else if !IsNotFound(err) {
		return RunResult{}, s.translate(err, "the run could not be read")
	}

	id := named
	if id.IsZero() {
		if id, err = domain.ParseRunId("run_" + s.ids.NewId()); err != nil {
			return RunResult{}, wrapError(CodeInvalidCommand, err, "the command names no valid run id")
		}
	}
	run, events, err := domain.AcceptRun(scope, id, key, s.clock.Now())
	if err != nil {
		return RunResult{}, s.translate(err, "the run was not admitted")
	}
	err = s.runs.Create(ctx, scope, tctx.Epochs(), run, domain.StartRunFingerprint(named), events)
	if err == nil {
		return resultOf(run), nil
	}
	if !errors.Is(err, ErrAlreadyExists) {
		return RunResult{}, s.translate(err, "the run could not be recorded")
	}
	// Someone else won the race with the same key. Read theirs, and hold it to
	// the same rule: winning a race does not make a different run the same
	// intent.
	claim, loadErr := s.runs.LoadByKey(ctx, scope, key)
	if loadErr != nil {
		return RunResult{}, s.translate(loadErr, "the run could not be read")
	}
	return replayOf(scope, claim, named)
}

// replayOf answers a start whose key already names a run. With no run id, or
// with that run's own, it is the same intent sent again and gets the run back as
// a retry. With another run id it is a different intent under a reused key, and
// it is refused rather than attached to a run the caller did not mean (P-21).
// The refusal names neither run nor the key. Like load, it re-checks the stored
// run's scope, so even an adapter that returned a foreign run is refused here.
func replayOf(scope sk.DataScope, claim KeyClaim, named domain.RunId) (RunResult, error) {
	if claim.Run == nil {
		return RunResult{}, newError(CodeRefused, "the idempotency claim names no run")
	}
	if !claim.Run.Scope().Equal(scope) {
		return RunResult{}, newError(CodeNotAdmitted, "the stored run belongs to a different scope than the request")
	}
	if !named.IsZero() && named != claim.Run.Id() {
		return RunResult{}, newError(CodeIdempotencyMismatch,
			"the idempotency key already names a different run; a new run needs a new key")
	}
	return reused(claim.Run), nil
}

// BeginStage starts work on the run's current stage.
func (s *Service) BeginStage(ctx context.Context, tctx sk.TenantContext, cmd RunCommand) (RunResult, error) {
	return s.act(ctx, tctx, cmd, GrantRun, func(run *domain.PipelineRun) ([]domain.Event, error) {
		return run.Begin(s.clock.Now())
	})
}

// CompleteStage finishes the current stage and moves to the next.
func (s *Service) CompleteStage(ctx context.Context, tctx sk.TenantContext, cmd RunCommand) (RunResult, error) {
	return s.act(ctx, tctx, cmd, GrantRun, func(run *domain.PipelineRun) ([]domain.Event, error) {
		return run.CompleteStage(s.clock.Now())
	})
}

// FailStage records that the current stage's attempt did not succeed.
func (s *Service) FailStage(ctx context.Context, tctx sk.TenantContext, cmd RunCommand) (RunResult, error) {
	return s.act(ctx, tctx, cmd, GrantRun, func(run *domain.PipelineRun) ([]domain.Event, error) {
		return run.StageFailed(cmd.Reason, s.clock.Now())
	})
}

// RetryStage begins a stalled stage again.
func (s *Service) RetryStage(ctx context.Context, tctx sk.TenantContext, cmd RunCommand) (RunResult, error) {
	return s.act(ctx, tctx, cmd, GrantRecover, func(run *domain.PipelineRun) ([]domain.Event, error) {
		return run.Retry(s.clock.Now())
	})
}

// ResumeRun restarts a run that was waiting for a person.
//
// The person is the admitted subject, and a service principal is refused: a run
// waiting for a human decision that a worker could resume was never waiting for
// one.
func (s *Service) ResumeRun(ctx context.Context, tctx sk.TenantContext, cmd RunCommand) (RunResult, error) {
	if tctx.IsSystem() {
		return RunResult{}, newError(CodeNotAdmitted,
			"a run awaiting review is resumed by a person; a service principal resuming it would make the wait meaningless")
	}
	actor := tctx.Subject()
	return s.act(ctx, tctx, cmd, GrantRecover, func(run *domain.PipelineRun) ([]domain.Event, error) {
		return run.Resume(actor, s.clock.Now())
	})
}

// AbandonRun ends a run because a person decided to stop it.
func (s *Service) AbandonRun(ctx context.Context, tctx sk.TenantContext, cmd RunCommand) (RunResult, error) {
	if tctx.IsSystem() {
		return RunResult{}, newError(CodeNotAdmitted,
			"abandoning a run is a person's decision; a service principal has no grant that permits it")
	}
	actor := tctx.Subject()
	return s.act(ctx, tctx, cmd, GrantRecover, func(run *domain.PipelineRun) ([]domain.Event, error) {
		return run.Abandon(actor, cmd.Reason, s.clock.Now())
	})
}

// FailRun ends a run for a recorded reason.
func (s *Service) FailRun(ctx context.Context, tctx sk.TenantContext, cmd RunCommand) (RunResult, error) {
	return s.act(ctx, tctx, cmd, GrantRun, func(run *domain.PipelineRun) ([]domain.Event, error) {
		return run.Fail(cmd.Reason, s.clock.Now())
	})
}

// GetRun reads one run.
func (s *Service) GetRun(ctx context.Context, tctx sk.TenantContext, assertedTenant, runId string) (RunResult, error) {
	scope, err := s.scopeFor(tctx, assertedTenant, GrantRead)
	if err != nil {
		return RunResult{}, err
	}
	run, err := s.load(ctx, scope, runId, 0)
	if err != nil {
		return RunResult{}, err
	}
	return resultOf(run), nil
}

// ListRuns pages a tenant's runs.
func (s *Service) ListRuns(ctx context.Context, tctx sk.TenantContext, assertedTenant string, page PageRequest) (RunPage, error) {
	scope, err := s.scopeFor(tctx, assertedTenant, GrantRead)
	if err != nil {
		return RunPage{}, err
	}
	if page.Limit <= 0 {
		page.Limit = DefaultPageLimit
	}
	if page.Limit > MaxPageLimit {
		page.Limit = MaxPageLimit
	}
	out, err := s.runs.List(ctx, scope, page)
	if err != nil {
		return RunPage{}, s.translate(err, "the runs could not be listed")
	}
	return out, nil
}

// act is the shared shape of every state-changing use case: derive the scope,
// load within it, apply the aggregate's own method, and save under the expected
// version together with the events it produced.
func (s *Service) act(ctx context.Context, tctx sk.TenantContext, cmd RunCommand, required sk.Grant,
	apply func(*domain.PipelineRun) ([]domain.Event, error)) (RunResult, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, required)
	if err != nil {
		return RunResult{}, err
	}
	run, err := s.load(ctx, scope, cmd.RunId, cmd.ExpectedVersion)
	if err != nil {
		return RunResult{}, err
	}
	expected := run.Version()
	events, err := apply(run)
	if err != nil {
		return RunResult{}, s.translate(err, "the command was refused")
	}
	if err := s.runs.Save(ctx, scope, tctx.Epochs(), run, expected, events); err != nil {
		return RunResult{}, s.translate(err, "the change could not be recorded")
	}
	return resultOf(run), nil
}

// load reads a run and checks the caller's expected version against it. It also
// re-checks the loaded aggregate's scope: even an adapter that returned a
// foreign run is refused here.
func (s *Service) load(ctx context.Context, scope sk.DataScope, rawId string, expected uint64) (*domain.PipelineRun, error) {
	id, err := domain.ParseRunId(rawId)
	if err != nil {
		return nil, wrapError(CodeInvalidCommand, err, "the request names no valid run id")
	}
	run, err := s.runs.Load(ctx, scope, id)
	if err != nil {
		return nil, s.translate(err, "the run could not be read")
	}
	if !run.Scope().Equal(scope) {
		return nil, newError(CodeNotAdmitted, "the stored run belongs to a different scope than the request")
	}
	if expected != 0 && run.Version() != expected {
		return nil, newError(CodeVersionConflict, "the run moved on since it was read; re-read it and decide again")
	}
	return run, nil
}

func summaryOf(run *domain.PipelineRun) RunSummary {
	return RunSummary{
		RunId: run.Id().String(), IdempotencyKey: run.Key().String(),
		State: run.State().String(), Stage: run.Stage().String(),
		Attempts: run.Attempts(run.Stage()), NeedsAPerson: run.State() == domain.StateAwaitingReview,
		Version: run.Version(),
	}
}

func resultOf(run *domain.PipelineRun) RunResult {
	return RunResult{RunSummary: summaryOf(run), Reason: run.Reason(), EndedBy: run.EndedBy()}
}

func reused(run *domain.PipelineRun) RunResult {
	out := resultOf(run)
	out.Reused = true
	return out
}

// translate turns a domain refusal or a port failure into a use-case error.
func (s *Service) translate(err error, detail string) error {
	var applicationError *Error
	if asError(err, &applicationError) {
		return err
	}
	var domainError *domain.Error
	if asDomainError(err, &domainError) {
		switch domainError.Code {
		case domain.CodeVersionConflict, domain.CodeIllegalTransition, domain.CodeStageNotMonotonic:
			// Each means the run moved on since the caller read it. A caller
			// retrying a stale intent deserves a conflict, not a generic
			// refusal, so an operator's dashboard does not show an incident.
			return wrapError(CodeVersionConflict, err, "%s", detail)
		case domain.CodeInvalidScope:
			return wrapError(CodeNotAdmitted, err, "%s", detail)
		case domain.CodeIdempotencyMismatch:
			return wrapError(CodeIdempotencyMismatch, err, "%s", detail)
		default:
			return wrapError(CodeRefused, err, "%s", detail)
		}
	}
	return wrapError(CodeRefused, err, "%s", detail)
}
