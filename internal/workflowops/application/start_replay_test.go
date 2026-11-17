package application_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

// The run id is the only parameter a start carries besides its key, so it is the
// whole of the "same key, different parameters is refused" rule (run.go). These
// walk both places a start can find its key already taken: the lookup before the
// create (a replay) and the re-read after losing the create (a race).

// winnerRun is runFor's id: the run the key already names.
const (
	winnerRun = "run_3k9m2q4x7b8vn5htgpr61z"
	otherRun  = "run_7h3k9m2q4x8vn5btgpr61z"
)

// sequencedRuns answers the first missesBefore key lookups "not found" and every
// later one with the winner, and refuses every create as a key collision. With
// missesBefore 0 a start meets the winner at its first lookup; with 1 it passes
// the lookup, loses the create to a request that committed in between, and meets
// the winner on the re-read. stubRuns cannot reach that second branch: its key
// lookup only ever answers "not found".
type sequencedRuns struct {
	stubRuns
	winner       *domain.PipelineRun
	missesBefore int
	lookups      int
	creates      int
}

func (s *sequencedRuns) LoadByKey(context.Context, sk.DataScope, domain.IdempotencyKey) (*domain.PipelineRun, error) {
	s.lookups++
	if s.lookups <= s.missesBefore {
		return nil, application.ErrNotFound
	}
	return s.winner, nil
}

func (s *sequencedRuns) Create(context.Context, sk.DataScope, *domain.PipelineRun, []domain.Event) error {
	s.creates++
	return application.ErrAlreadyExists
}

func TestAStartWhoseKeyNamesADifferentRunIsRefusedOnTheReplayAndTheRace(t *testing.T) {
	paths := []struct {
		name         string
		missesBefore int
		wantCreates  int
	}{
		{"replay: the key is found before the create", 0, 0},
		{"race: the create loses and the re-read finds the winner", 1, 1},
	}
	requests := []struct {
		name       string
		runId      string
		wantReused bool
		wantErr    error
	}{
		{"no run id is the same intent", "", true, nil},
		{"the winner's own run id is the same intent", winnerRun, true, nil},
		{"a different run id is a different intent", otherRun, false, application.ErrIdempotencyMismatch},
	}
	for _, path := range paths {
		for _, req := range requests {
			t.Run(path.name+"/"+req.name, func(t *testing.T) {
				p := tenanttest.Paired(t)
				winner := runFor(t, p.A.Scope)
				runs := &sequencedRuns{winner: winner, missesBefore: path.missesBefore}
				svc, err := application.NewService(runs, sk.NewFixedClock(time.Now()), sk.NewSequentialIdGenerator())
				if err != nil {
					t.Fatal(err)
				}

				got, err := svc.StartRun(context.Background(), p.A.Context,
					application.StartRunCommand{IdempotencyKey: winner.Key().String(), RunId: req.runId})

				if req.wantErr != nil {
					if !errors.Is(err, req.wantErr) {
						t.Fatalf("StartRun = %+v, %v; want %v", got, err, req.wantErr)
					}
					var refusal *application.Error
					if !errors.As(err, &refusal) || refusal.Code != application.CodeIdempotencyMismatch {
						t.Fatalf("the refusal carries code %v, want %s", refusal, application.CodeIdempotencyMismatch)
					}
					if strings.Contains(err.Error(), winnerRun) || strings.Contains(err.Error(), otherRun) {
						t.Errorf("the refusal names a run: %v", err)
					}
					if got != (application.RunResult{}) {
						t.Errorf("a refused start returned a run: %+v", got)
					}
				} else {
					if err != nil {
						t.Fatalf("StartRun: %v", err)
					}
					if got.RunId != winnerRun || got.Reused != req.wantReused ||
						got.Version != winner.Version() || got.State != winner.State().String() {
						t.Errorf("StartRun = %+v; want the winner %s as reused at version %d", got, winnerRun, winner.Version())
					}
				}
				if runs.creates != path.wantCreates {
					t.Errorf("creates = %d, want %d", runs.creates, path.wantCreates)
				}
			})
		}
	}
}

// A replay that names a malformed run id is a malformed command, whatever its key
// already names. Before the rule existed such a replay was silently reused,
// because the key was looked up before the id was read.
func TestAReplayNamingAMalformedRunIdIsAnInvalidCommand(t *testing.T) {
	for _, missesBefore := range []int{0, 1} {
		p := tenanttest.Paired(t)
		winner := runFor(t, p.A.Scope)
		runs := &sequencedRuns{winner: winner, missesBefore: missesBefore}
		svc, err := application.NewService(runs, sk.NewFixedClock(time.Now()), sk.NewSequentialIdGenerator())
		if err != nil {
			t.Fatal(err)
		}
		_, err = svc.StartRun(context.Background(), p.A.Context,
			application.StartRunCommand{IdempotencyKey: winner.Key().String(), RunId: "nope"})
		if !errors.Is(err, application.ErrInvalidCommand) {
			t.Errorf("missesBefore=%d: a malformed run id on a replay answered %v, want %v", missesBefore, err, application.ErrInvalidCommand)
		}
		if runs.lookups != 0 {
			t.Errorf("missesBefore=%d: a malformed command reached LoadByKey (%d calls)", missesBefore, runs.lookups)
		}
		if runs.creates != 0 {
			t.Errorf("missesBefore=%d: a malformed command reached the create", missesBefore)
		}
	}
}

type collisionRuns struct {
	stubRuns
	firstErr  error
	rereadErr error
	lookups   int
	creates   int
}

func (c *collisionRuns) LoadByKey(context.Context, sk.DataScope, domain.IdempotencyKey) (*domain.PipelineRun, error) {
	c.lookups++
	if c.lookups == 1 {
		return nil, c.firstErr
	}
	return nil, c.rereadErr
}

func (c *collisionRuns) Create(context.Context, sk.DataScope, *domain.PipelineRun, []domain.Event) error {
	c.creates++
	return application.ErrAlreadyExists
}

func TestAnExplicitRunIdCollisionUnderAFreshKeyReturnsAlreadyExists(t *testing.T) {
	p := tenanttest.Paired(t)
	runs := &collisionRuns{firstErr: application.ErrNotFound, rereadErr: application.ErrNotFound}
	svc, err := application.NewService(runs, sk.NewFixedClock(time.Now()), sk.NewSequentialIdGenerator())
	if err != nil {
		t.Fatal(err)
	}

	got, err := svc.StartRun(context.Background(), p.A.Context, application.StartRunCommand{
		IdempotencyKey: tenanttest.SharedIdempotencyKey,
		RunId:          winnerRun,
	})
	if !errors.Is(err, application.ErrAlreadyExists) {
		t.Fatalf("StartRun = %+v, %v; want %v", got, err, application.ErrAlreadyExists)
	}
	var refusal *application.Error
	if !errors.As(err, &refusal) || refusal.Code != application.CodeAlreadyExists {
		t.Fatalf("refusal code = %v, want %s", refusal, application.CodeAlreadyExists)
	}
	if strings.Contains(err.Error(), winnerRun) || strings.Contains(err.Error(), tenanttest.SharedIdempotencyKey) {
		t.Errorf("refusal leaks identifier: %v", err)
	}
	if runs.lookups != 2 || runs.creates != 1 {
		t.Errorf("calls = lookups:%d creates:%d, want 2, 1", runs.lookups, runs.creates)
	}

	// A genuine port failure on the race re-read must still translate as ErrRefused.
	broken := &collisionRuns{firstErr: application.ErrNotFound, rereadErr: errors.New("table unreachable")}
	svcBroken, err := application.NewService(broken, sk.NewFixedClock(time.Now()), sk.NewSequentialIdGenerator())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svcBroken.StartRun(context.Background(), p.A.Context, application.StartRunCommand{
		IdempotencyKey: tenanttest.SharedIdempotencyKey,
		RunId:          winnerRun,
	}); !errors.Is(err, application.ErrRefused) {
		t.Fatalf("port failure on race re-read = %v, want %v", err, application.ErrRefused)
	}
	if broken.lookups != 2 || broken.creates != 1 {
		t.Errorf("broken calls = lookups:%d creates:%d, want 2, 1", broken.lookups, broken.creates)
	}
}
