package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

// A storage failure becomes a refusal, never a leaked storage detail, and the
// cause stays reachable so an operator can diagnose it.
func TestAStorageFailureBecomesARefusal(t *testing.T) {
	p := tenanttest.Paired(t)
	boom := errors.New("the table is on fire")
	svc, err := application.NewService(stubRuns{createErr: boom}, sk.NewFixedClock(time.Now()), sk.NewSequentialIdGenerator())
	if err != nil {
		t.Fatal(err)
	}

	_, err = svc.StartRun(context.Background(), p.A.Context, application.StartRunCommand{IdempotencyKey: "k"})
	if !errors.Is(err, application.ErrRefused) {
		t.Fatalf("a storage failure did not refuse: %v", err)
	}
	if !errors.Is(err, boom) {
		t.Error("the cause is not reachable through errors.Is")
	}
	if !application.IsNotFound(application.ErrNotFound) || application.IsNotFound(boom) {
		t.Error("IsNotFound does not answer correctly")
	}
	if application.ErrRefused.Unwrap() != nil || application.ErrNotFound.Error() == "" {
		t.Error("the error type does not report itself")
	}

	// A lookup failure that is not "not found" is surfaced rather than treated
	// as "no such key", which would start a duplicate run.
	lookupFails, err := application.NewService(stubRuns{loadByKeyErr: boom}, sk.NewFixedClock(time.Now()), sk.NewSequentialIdGenerator())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lookupFails.StartRun(context.Background(), p.A.Context, application.StartRunCommand{IdempotencyKey: "k"}); !errors.Is(err, application.ErrRefused) {
		t.Errorf("a failed idempotency lookup started a run anyway: %v", err)
	}
}

// A run loaded from a foreign scope is refused by the use case even if an
// adapter returned it. Defence in depth.
func TestAForeignRunIsRefusedEvenIfStorageReturnsIt(t *testing.T) {
	p := tenanttest.Paired(t)
	theirs := runFor(t, p.B.Scope)
	svc, err := application.NewService(stubRuns{run: theirs}, sk.NewFixedClock(time.Now()), sk.NewSequentialIdGenerator())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetRun(context.Background(), p.A.Context, "", theirs.Id().String()); !errors.Is(err, application.ErrNotAdmitted) {
		t.Fatalf("a foreign run was returned to tenant A: %v", err)
	}
	if _, err := svc.BeginStage(context.Background(), p.A.Context, application.RunCommand{RunId: theirs.Id().String()}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Fatalf("a foreign run was driven by tenant A: %v", err)
	}
}

// Listings are bounded by the service, not by the caller.
func TestAListingIsBoundedByTheServiceNotTheCaller(t *testing.T) {
	p := tenanttest.Paired(t)
	runs := &recordingRuns{}
	svc, err := application.NewService(runs, sk.NewFixedClock(time.Now()), sk.NewSequentialIdGenerator())
	if err != nil {
		t.Fatal(err)
	}
	for _, asked := range []int{0, -5, 10, 1000} {
		if _, err := svc.ListRuns(context.Background(), p.A.Context, "", application.PageRequest{Limit: asked}); err != nil {
			t.Fatal(err)
		}
		if runs.seen.Limit <= 0 || runs.seen.Limit > application.MaxPageLimit {
			t.Errorf("asking for %d reached the port as %d", asked, runs.seen.Limit)
		}
	}
}

// A malformed command is refused before anything is written.
func TestAMalformedCommandIsRefused(t *testing.T) {
	p := tenanttest.Paired(t)
	svc, err := application.NewService(stubRuns{}, sk.NewFixedClock(time.Now()), sk.NewSequentialIdGenerator())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	if _, err := svc.StartRun(ctx, p.A.Context, application.StartRunCommand{IdempotencyKey: "has a space"}); !errors.Is(err, application.ErrInvalidCommand) {
		t.Errorf("an unusable idempotency key was accepted: %v", err)
	}
	if _, err := svc.StartRun(ctx, p.A.Context, application.StartRunCommand{IdempotencyKey: "k", RunId: "nope"}); !errors.Is(err, application.ErrInvalidCommand) {
		t.Errorf("a malformed run id was accepted: %v", err)
	}
	for name, call := range map[string]func() error{
		"begin": func() error {
			_, err := svc.BeginStage(ctx, p.A.Context, application.RunCommand{RunId: "nope"})
			return err
		},
		"complete": func() error {
			_, err := svc.CompleteStage(ctx, p.A.Context, application.RunCommand{RunId: "nope"})
			return err
		},
		"fail stage": func() error {
			_, err := svc.FailStage(ctx, p.A.Context, application.RunCommand{RunId: "nope", Reason: "r"})
			return err
		},
		"retry": func() error {
			_, err := svc.RetryStage(ctx, p.A.Context, application.RunCommand{RunId: "nope"})
			return err
		},
		"fail": func() error {
			_, err := svc.FailRun(ctx, p.A.Context, application.RunCommand{RunId: "nope", Reason: "r"})
			return err
		},
		"resume": func() error {
			_, err := svc.ResumeRun(ctx, p.A.Context, application.RunCommand{RunId: "nope"})
			return err
		},
		"abandon": func() error {
			_, err := svc.AbandonRun(ctx, p.A.Context, application.RunCommand{RunId: "nope"})
			return err
		},
	} {
		if err := call(); !errors.Is(err, application.ErrInvalidCommand) {
			t.Errorf("%s with a malformed id was accepted: %v", name, err)
		}
	}
}

// --- fixtures ------------------------------------------------------------------

func runFor(t *testing.T, scope sk.DataScope) *domain.PipelineRun {
	t.Helper()
	id, err := domain.ParseRunId("run_3k9m2q4x7b8vn5htgpr61z")
	if err != nil {
		t.Fatal(err)
	}
	key, err := domain.ParseIdempotencyKey("k")
	if err != nil {
		t.Fatal(err)
	}
	run, _, err := domain.AcceptRun(scope, id, key, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return run
}

type stubRuns struct {
	run          *domain.PipelineRun
	createErr    error
	loadByKeyErr error
	// claim, when set, is what LoadByKey answers; claimAfterCreate is what it
	// answers only once Create has lost a race, so the race branch is reached.
	claim            *application.KeyClaim
	claimAfterCreate *application.KeyClaim
	created          *bool
}

func (s stubRuns) Load(context.Context, sk.DataScope, domain.RunId) (*domain.PipelineRun, error) {
	if s.run == nil {
		return nil, application.ErrNotFound
	}
	return s.run, nil
}
func (s stubRuns) LoadByKey(context.Context, sk.DataScope, domain.IdempotencyKey) (application.KeyClaim, error) {
	if s.loadByKeyErr != nil {
		return application.KeyClaim{}, s.loadByKeyErr
	}
	if s.claim != nil {
		return *s.claim, nil
	}
	if s.claimAfterCreate != nil && s.created != nil && *s.created {
		return *s.claimAfterCreate, nil
	}
	return application.KeyClaim{}, application.ErrNotFound
}
func (s stubRuns) Create(context.Context, sk.DataScope, sk.Epochs, *domain.PipelineRun, domain.RequestFingerprint, []domain.Event) error {
	if s.created != nil {
		*s.created = true
	}
	return s.createErr
}
func (s stubRuns) Save(context.Context, sk.DataScope, sk.Epochs, *domain.PipelineRun, uint64, []domain.Event) error {
	return nil
}
func (s stubRuns) List(context.Context, sk.DataScope, application.PageRequest) (application.RunPage, error) {
	return application.RunPage{}, nil
}

type recordingRuns struct {
	stubRuns
	seen application.PageRequest
}

func (r *recordingRuns) List(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.RunPage, error) {
	r.seen = page
	return application.RunPage{}, nil
}
