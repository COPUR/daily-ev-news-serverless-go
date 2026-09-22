package application

import "github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"

// The stage and state names this context reports.
//
// [RunResult] carries the stage and the state as strings, deliberately: a
// caller outside this context reads where a run is without depending on the
// aggregate. These constants are those same strings, so that caller compares
// against the context's own vocabulary rather than against a literal it copied
// out of a test. They are constant expressions over the domain's values, so
// renaming a stage or a state is a compile error here rather than a silent
// divergence somewhere downstream.
//
// The composition root is the caller that needs them. The layer table forbids
// cmd/ from importing a domain (P-13), and what a stage *means* is the
// composition root's knowledge rather than this context's (ADR-0027): Workflow
// Operations names the stages and records where a run is; the wiring decides
// what work each name stands for. Without these constants that wiring would
// hard-code the names, which is the coupling with none of the checking.
const (
	// StageAcquire collects from a tenant's enabled sources.
	StageAcquire = string(domain.StageAcquire)
	// StageNormalize turns collected items into articles.
	StageNormalize = string(domain.StageNormalize)
	// StageDeduplicate decides which articles are the same story.
	StageDeduplicate = string(domain.StageDeduplicate)
	// StageReview is where a person reads what the machine produced.
	StageReview = string(domain.StageReview)
	// StageAssemble puts the approved articles into a newsletter issue.
	StageAssemble = string(domain.StageAssemble)
)

// The run states, as [RunSummary.State] reports them.
const (
	// StateAccepted is admitted and has not started.
	StateAccepted = string(domain.StateAccepted)
	// StateRunning is working on its current stage.
	StateRunning = string(domain.StateRunning)
	// StateAwaitingReview is resting at a stage that needs a person.
	StateAwaitingReview = string(domain.StateAwaitingReview)
	// StateStalled is a stage attempt that did not succeed, with attempts left.
	StateStalled = string(domain.StateStalled)
	// StateCompleted finished every stage.
	StateCompleted = string(domain.StateCompleted)
	// StateFailed stopped for a recorded reason.
	StateFailed = string(domain.StateFailed)
	// StateAbandoned was ended by a person without finishing.
	StateAbandoned = string(domain.StateAbandoned)
)

// MaxAttemptsPerStage is the budget one stage has. A driver reports it so an
// operator reading a failed run can tell an exhausted budget from a run that
// stopped for some other reason.
const MaxAttemptsPerStage = domain.MaxAttemptsPerStage

// AllStageNames returns the pipeline in order.
//
// It exists so a composition root can prove it wired work for every stage the
// process manager can name, rather than discovering a gap when a run reaches
// the stage nobody implemented.
func AllStageNames() []string {
	stages := domain.AllStages()
	out := make([]string, 0, len(stages))
	for _, stage := range stages {
		out = append(out, stage.String())
	}
	return out
}
