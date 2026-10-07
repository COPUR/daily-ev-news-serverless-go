package outbound_test

import (
	"context"
	"errors"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

// Two run ids in the opaque grammar. Both tenants use both, with the same key,
// so only the scope can tell their runs apart.
const (
	firstRun  = "run_3k9m2q4x7b8vn5htgpr61z"
	secondRun = "run_7h3k9m2q4x8vn5btgpr61z"
)

// A start that reuses a key for a different run is refused, and the refusal
// writes nothing: the key still names its run, no run is added under the other
// id, and no fact is queued. A genuine replay, with no run id or with the run's
// own, still returns the run as it now stands (P-15, P-21).
func TestAReplayNamingADifferentRunIsRefusedAndWritesNothing(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	svc := service(t, store)
	ctx := context.Background()
	key := tenanttest.SharedIdempotencyKey

	started, err := svc.StartRun(ctx, p.A.Context, application.StartRunCommand{IdempotencyKey: key, RunId: firstRun})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	// Move the run on, so a replay has to answer with the run as it stands now.
	current, err := svc.BeginStage(ctx, p.A.Context, application.RunCommand{RunId: firstRun, ExpectedVersion: started.Version})
	if err != nil {
		t.Fatalf("BeginStage: %v", err)
	}
	rowsBefore := store.Rows()
	factsBefore := outboxRows(t, store, p.A.Scope, firstRun, secondRun)

	refused, err := svc.StartRun(ctx, p.A.Context, application.StartRunCommand{IdempotencyKey: key, RunId: secondRun})
	if !errors.Is(err, application.ErrIdempotencyMismatch) {
		t.Fatalf("a key reused for a different run answered %+v, %v", refused, err)
	}

	page, err := svc.ListRuns(ctx, p.A.Context, "", application.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].RunId != firstRun || page.Items[0].IdempotencyKey != key {
		t.Errorf("after the refusal tenant A holds %+v, want only %s under the key", page.Items, firstRun)
	}
	if _, err := svc.GetRun(ctx, p.A.Context, "", secondRun); !application.IsNotFound(err) {
		t.Errorf("the refused run id was recorded: %v", err)
	}
	if factsAfter := outboxRows(t, store, p.A.Scope, firstRun, secondRun); factsAfter != factsBefore {
		t.Errorf("the refusal queued %d new facts", factsAfter-factsBefore)
	}
	if rowsAfter := store.Rows(); len(rowsAfter) != len(rowsBefore) {
		t.Errorf("the refusal changed the table from %d to %d rows", len(rowsBefore), len(rowsAfter))
	}

	for _, runId := range []string{"", firstRun} {
		again, err := svc.StartRun(ctx, p.A.Context, application.StartRunCommand{IdempotencyKey: key, RunId: runId})
		if err != nil {
			t.Fatalf("a genuine replay naming %q was refused: %v", runId, err)
		}
		if again.RunId != firstRun || !again.Reused || again.State != current.State || again.Version != current.Version {
			t.Errorf("a genuine replay naming %q answered %+v, want %s reused at %s v%d",
				runId, again, firstRun, current.State, current.Version)
		}
	}
}

// TestTenantIsolationAnIdempotencyMismatchIsJudgedOnlyInsideTheCallersTenant:
// keys are per tenant, so the refusal must be too. Tenant B reusing tenant A's
// key and naming another run is a new run for B, not a conflict with A's; each
// tenant's key is judged against its own run only; and neither the platform
// context nor a tenant asserting the other's id reaches the rule at all.
func TestTenantIsolationAnIdempotencyMismatchIsJudgedOnlyInsideTheCallersTenant(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	svc := service(t, store)
	ctx := context.Background()
	key := tenanttest.SharedIdempotencyKey

	mine, err := svc.StartRun(ctx, p.A.Context, application.StartRunCommand{IdempotencyKey: key, RunId: firstRun})
	if err != nil {
		t.Fatal(err)
	}

	// Positive, tenant B: the same key and another run id is B's own new run.
	theirs, err := svc.StartRun(ctx, p.B.Context, application.StartRunCommand{IdempotencyKey: key, RunId: secondRun})
	if err != nil {
		t.Fatalf("tenant B was refused tenant A's key: %v", err)
	}
	if theirs.RunId != secondRun || theirs.Reused {
		t.Fatalf("tenant B's start answered %+v, want a new run %s", theirs, secondRun)
	}

	// Negative, each tenant: the key is judged against the caller's own run, so
	// naming the id the *other* tenant's key holds is still a mismatch.
	if _, err := svc.StartRun(ctx, p.A.Context, application.StartRunCommand{IdempotencyKey: key, RunId: secondRun}); !errors.Is(err, application.ErrIdempotencyMismatch) {
		t.Errorf("tenant A's key accepted tenant B's run id: %v", err)
	}
	if _, err := svc.StartRun(ctx, p.B.Context, application.StartRunCommand{IdempotencyKey: key, RunId: firstRun}); !errors.Is(err, application.ErrIdempotencyMismatch) {
		t.Errorf("tenant B's key accepted tenant A's run id: %v", err)
	}
	// And each tenant's genuine replay is its own run.
	for _, tc := range []struct {
		fixture tenanttest.Fixture
		runId   string
	}{{p.A, firstRun}, {p.B, secondRun}} {
		again, err := svc.StartRun(ctx, tc.fixture.Context, application.StartRunCommand{IdempotencyKey: key})
		if err != nil || again.RunId != tc.runId || !again.Reused {
			t.Errorf("%s's replay answered %+v, %v; want %s reused", tc.fixture.Name, again, err, tc.runId)
		}
	}

	// Negative, platform: the platform context is refused before any key is read.
	if _, err := svc.StartRun(ctx, p.Platform.Context, application.StartRunCommand{IdempotencyKey: key, RunId: secondRun}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("the platform context started a run: %v", err)
	}
	// Negative, assertion: tenant B naming tenant A's id is refused, not rerouted.
	if _, err := svc.StartRun(ctx, p.B.Context, application.StartRunCommand{
		AssertedTenant: p.A.Tenant.String(), IdempotencyKey: key, RunId: secondRun,
	}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("tenant B acted as tenant A: %v", err)
	}

	// Nothing above moved tenant A's run or added one to either tenant.
	got, err := svc.GetRun(ctx, p.A.Context, "", firstRun)
	if err != nil || got.State != mine.State || got.Version != mine.Version {
		t.Errorf("tenant A's run is now %+v, %v; want %+v", got, err, mine)
	}
	for _, fixture := range []tenanttest.Fixture{p.A, p.B} {
		page, err := svc.ListRuns(ctx, fixture.Context, "", application.PageRequest{})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Items) != 1 {
			t.Errorf("%s holds %d runs, want 1", fixture.Name, len(page.Items))
		}
	}
}

// outboxRows counts the outbox rows of the named runs in one scope: the
// facts their commits queued.
func outboxRows(t *testing.T, store *outbound.Store, scope sk.DataScope, runs ...string) int {
	t.Helper()
	n := 0
	for _, raw := range runs {
		id, err := domain.ParseRunId(raw)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := store.OutboxOf(context.Background(), scope, id)
		if err != nil {
			t.Fatalf("OutboxOf(%s): %v", raw, err)
		}
		n += len(rows)
	}
	return n
}
