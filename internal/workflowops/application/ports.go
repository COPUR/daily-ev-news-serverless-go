package application

import (
	"context"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

// PipelineRunRepository is the authority for runs.
//
// Create and Save take the aggregate together with the events it produced and
// commit them in one atomic write: the change and the fact that announces it
// cannot diverge, because there is no second write to fail.
//
// LoadByKey is what makes the whole context idempotent. It is a port method
// rather than a use-case lookup because only storage can answer it atomically
// with the write that would otherwise create a duplicate. The key belongs to
// the start-run operation: it is the only command that takes one.
//
// Create also takes the fingerprint of the request that started the run. It
// is stored on the idempotency claim, written in the same commit as the run
// (ADR-0003 clause 7 admits a scoped idempotency claim to the aggregate's
// transaction), so a later request reusing the key can be told apart from a
// retry of the first one (DKB-13).
//
// Create and Save also take the fences the command was admitted under. A
// stored fact names the authority and tenant epochs of the transaction that
// made it true, and the outbox renders it at commit, so what is sent is
// decided by the transaction rather than by whichever process relays it later
// (ADR-0026 decision 8). Delivery is at least once and consumers are
// idempotent: this port never promises exactly once.
type PipelineRunRepository interface {
	Load(ctx context.Context, scope sk.DataScope, id domain.RunId) (*domain.PipelineRun, error)
	LoadByKey(ctx context.Context, scope sk.DataScope, key domain.IdempotencyKey) (KeyClaim, error)
	Create(ctx context.Context, scope sk.DataScope, fences sk.Epochs, run *domain.PipelineRun, fingerprint domain.RequestFingerprint, events []domain.Event) error
	Save(ctx context.Context, scope sk.DataScope, fences sk.Epochs, run *domain.PipelineRun, expected uint64, events []domain.Event) error
	List(ctx context.Context, scope sk.DataScope, page PageRequest) (RunPage, error)
}

// KeyClaim is what an idempotency key was first used for: the run that request
// started, and the fingerprint of the request itself.
type KeyClaim struct {
	Run         *domain.PipelineRun
	Fingerprint domain.RequestFingerprint
}

// PageRequest bounds a listing. The limit is clamped by the service, so a
// caller cannot ask for an unbounded scan.
type PageRequest struct {
	Limit  int
	Cursor string
}

// RunPage is one page of run summaries.
type RunPage struct {
	Items      []RunSummary
	NextCursor string
}

// RunSummary is the read projection: where a run is and whether anyone needs to
// do anything about it.
type RunSummary struct {
	RunId          string
	IdempotencyKey string
	State          string
	Stage          string
	Attempts       uint32
	NeedsAPerson   bool
	Version        uint64
}

// RunResult is one run as a caller sees it after acting on it.
type RunResult struct {
	RunSummary
	Reason  string
	EndedBy string
	// Reused is true when an idempotency key matched an existing run and that
	// run was returned instead of a new one being started. A caller that
	// retried a request deserves to know it was a retry.
	Reused bool
}
