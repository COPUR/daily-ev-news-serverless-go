package outbound_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

var at = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

func service(t *testing.T, store *outbound.Store) *application.Service {
	t.Helper()
	svc, err := application.NewService(store, sk.NewFixedClock(at), sk.NewSequentialIdGenerator())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return svc
}

// A run walks the pipeline through the real store and announces both of its
// catalogued facts.
func TestARunWalksThePipelineAndAnnouncesItself(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	svc := service(t, store)
	ctx := context.Background()

	run, err := svc.StartRun(ctx, p.A.Context, application.StartRunCommand{
		AssertedTenant: p.A.Tenant.String(), IdempotencyKey: "nightly-2026-03-01",
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	if run.Reused || run.State != domain.StateAccepted.String() || run.Stage != domain.StageAcquire.String() {
		t.Fatalf("a new run is %+v", run)
	}

	current := run
	for {
		if current.State == domain.StateAwaitingReview.String() {
			current, err = svc.ResumeRun(ctx, p.A.Context, application.RunCommand{
				RunId: current.RunId, ExpectedVersion: current.Version,
			})
			if err != nil {
				t.Fatalf("ResumeRun: %v", err)
			}
			continue
		}
		if current.State == domain.StateAccepted.String() {
			current, err = svc.BeginStage(ctx, p.A.Context, application.RunCommand{
				RunId: current.RunId, ExpectedVersion: current.Version,
			})
			if err != nil {
				t.Fatalf("BeginStage: %v", err)
			}
		}
		current, err = svc.CompleteStage(ctx, p.A.Context, application.RunCommand{
			RunId: current.RunId, ExpectedVersion: current.Version,
		})
		if err != nil {
			t.Fatalf("CompleteStage at %s: %v", current.Stage, err)
		}
		if current.State == domain.StateCompleted.String() {
			break
		}
	}
	if current.Stage != domain.StageAssemble.String() {
		t.Fatalf("the run completed at %s", current.Stage)
	}

	// The facts: several progressions and exactly one termination.
	pending, err := store.PendingFacts(p.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	var progressed, terminated int
	for _, record := range pending {
		if record.TenantId != p.A.Tenant.String() {
			t.Errorf("a fact in tenant A's outbox names %s", record.TenantId)
		}
		publication, ok, err := outbound.ToIntegrationEvent(p.A.Scope,
			outbound.Origin{Placement: "eu-west-1a", AuthorityEpoch: 1, TenantEpoch: 1}, "evt_1", record.Event)
		if err != nil {
			t.Fatalf("ToIntegrationEvent: %v", err)
		}
		if !ok {
			continue
		}
		switch publication.Envelope.EventType {
		case events.PipelineRunProgressed:
			progressed++
			payload := publication.Payload.(events.PipelineRunProgressedV1)
			if payload.RunId != run.RunId || payload.To == "" {
				t.Errorf("a progress payload is %+v", payload)
			}
		case events.PipelineRunTerminated:
			terminated++
			payload := publication.Payload.(events.PipelineRunTerminatedV1)
			if payload.Outcome != domain.StateCompleted.String() || payload.LastStage != domain.StageAssemble.String() {
				t.Errorf("the termination payload is %+v", payload)
			}
		}
	}
	if progressed == 0 || terminated != 1 {
		t.Errorf("%d progress facts and %d terminations", progressed, terminated)
	}
	// Acceptance stays local: a run that has done nothing is not yet news.
	for _, record := range pending {
		if record.EventName != domain.EventRunAccepted {
			continue
		}
		if _, crosses, _ := outbound.ToIntegrationEvent(p.A.Scope,
			outbound.Origin{Placement: "eu-west-1a"}, "evt_1", record.Event); crosses {
			t.Error("the acceptance fact crossed the context boundary")
		}
	}
}

// The same idempotency key is the same run, however many times it is sent.
func TestTheSameIdempotencyKeyIsTheSameRun(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	svc := service(t, store)
	ctx := context.Background()
	cmd := application.StartRunCommand{IdempotencyKey: "nightly-2026-03-01"}

	first, err := svc.StartRun(ctx, p.A.Context, cmd)
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	for i := 0; i < 3; i++ {
		again, err := svc.StartRun(ctx, p.A.Context, cmd)
		if err != nil {
			t.Fatalf("retry %d: %v", i+1, err)
		}
		if again.RunId != first.RunId {
			t.Fatalf("retry %d started a second run: %s then %s", i+1, first.RunId, again.RunId)
		}
		if !again.Reused {
			t.Errorf("retry %d was not reported as a retry", i+1)
		}
	}
	page, err := svc.ListRuns(ctx, p.A.Context, "", application.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("four identical requests produced %d runs", len(page.Items))
	}

	// A different key is a different run.
	other, err := svc.StartRun(ctx, p.A.Context, application.StartRunCommand{IdempotencyKey: "nightly-2026-03-02"})
	if err != nil {
		t.Fatal(err)
	}
	if other.RunId == first.RunId || other.Reused {
		t.Error("a different key reused an existing run")
	}
	// A run with no key at all is refused.
	if _, err := svc.StartRun(ctx, p.A.Context, application.StartRunCommand{}); !errors.Is(err, application.ErrInvalidCommand) {
		t.Errorf("a run was started with no idempotency key: %v", err)
	}
}

// TestTenantIsolationTwoTenantsMayUseTheSameIdempotencyKey keeps keys per
// tenant, and keeps one tenant's runs out of the other's reach.
func TestTenantIsolationTwoTenantsMayUseTheSameIdempotencyKey(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	svc := service(t, store)
	ctx := context.Background()
	cmd := application.StartRunCommand{IdempotencyKey: "nightly-2026-03-01"}

	mine, err := svc.StartRun(ctx, p.A.Context, cmd)
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := svc.StartRun(ctx, p.B.Context, cmd)
	if err != nil {
		t.Fatalf("tenant B could not use the same key: %v", err)
	}
	if theirs.RunId == mine.RunId || theirs.Reused {
		t.Fatal("one tenant's idempotency key blocked another tenant's run")
	}

	if _, err := svc.GetRun(ctx, p.B.Context, "", mine.RunId); !application.IsNotFound(err) {
		t.Errorf("tenant B read tenant A's run: %v", err)
	}
	if _, err := svc.BeginStage(ctx, p.B.Context, application.RunCommand{RunId: mine.RunId}); !application.IsNotFound(err) {
		t.Errorf("tenant B drove tenant A's run: %v", err)
	}
	if _, err := svc.GetRun(ctx, p.A.Context, p.B.Tenant.String(), theirs.RunId); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("tenant A asserted tenant B: %v", err)
	}
	for _, fixture := range []tenanttest.Fixture{p.A, p.B} {
		page, err := svc.ListRuns(ctx, fixture.Context, fixture.Tenant.String(), application.PageRequest{})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Items) != 1 {
			t.Errorf("%s sees %d runs, want 1", fixture.Name, len(page.Items))
		}
	}
}

// Driving a run, recovering one and reading one are separate capabilities, and
// a service principal cannot make the decisions a person is being waited on for.
func TestRecoveryIsAnOperatorsDecisionAndNotAWorkers(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	svc := service(t, store)
	ctx := context.Background()

	run, err := svc.StartRun(ctx, p.A.Context, application.StartRunCommand{IdempotencyKey: "k1"})
	if err != nil {
		t.Fatal(err)
	}
	// Walk to the review stage.
	current, err := svc.BeginStage(ctx, p.A.Context, application.RunCommand{RunId: run.RunId, ExpectedVersion: run.Version})
	if err != nil {
		t.Fatal(err)
	}
	for current.State != domain.StateAwaitingReview.String() {
		current, err = svc.CompleteStage(ctx, p.A.Context, application.RunCommand{RunId: current.RunId, ExpectedVersion: current.Version})
		if err != nil {
			t.Fatal(err)
		}
	}
	if !current.NeedsAPerson {
		t.Fatal("a run awaiting review does not report that it needs a person")
	}

	worker, err := sk.NewSystemTenantContext(sk.ServiceScheduler, p.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ResumeRun(ctx, worker, application.RunCommand{RunId: current.RunId, ExpectedVersion: current.Version}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("a service principal resumed a run awaiting a person: %v", err)
	}
	if _, err := svc.AbandonRun(ctx, worker, application.RunCommand{RunId: current.RunId, ExpectedVersion: current.Version}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("a service principal abandoned a run: %v", err)
	}

	driver := p.A.WithGrants(t, application.GrantRead, application.GrantRun)
	if _, err := svc.ResumeRun(ctx, driver, application.RunCommand{RunId: current.RunId, ExpectedVersion: current.Version}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("a run grant resumed a run: %v", err)
	}
	operator := p.A.WithGrants(t, application.GrantRead, application.GrantRecover)
	if _, err := svc.BeginStage(ctx, operator, application.RunCommand{RunId: current.RunId}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("a recover grant drove a stage: %v", err)
	}
	none := p.A.WithGrants(t)
	if _, err := svc.ListRuns(ctx, none, "", application.PageRequest{}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("a membership with no grants listed runs: %v", err)
	}

	resumed, err := svc.ResumeRun(ctx, operator, application.RunCommand{RunId: current.RunId, ExpectedVersion: current.Version})
	if err != nil {
		t.Fatalf("an operator could not resume: %v", err)
	}
	if resumed.State != domain.StateRunning.String() {
		t.Errorf("the resumed run is %s", resumed.State)
	}
}

// A stalled run is retried a bounded number of times, and abandoning one is
// recorded as a decision rather than an incident.
func TestAStalledRunIsRetriedThenEnded(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	svc := service(t, store)
	ctx := context.Background()

	run, err := svc.StartRun(ctx, p.A.Context, application.StartRunCommand{IdempotencyKey: "k1"})
	if err != nil {
		t.Fatal(err)
	}
	current, err := svc.BeginStage(ctx, p.A.Context, application.RunCommand{RunId: run.RunId, ExpectedVersion: run.Version})
	if err != nil {
		t.Fatal(err)
	}
	for {
		current, err = svc.FailStage(ctx, p.A.Context, application.RunCommand{
			RunId: current.RunId, ExpectedVersion: current.Version, Reason: "the source was unreachable",
		})
		if err != nil {
			t.Fatalf("FailStage: %v", err)
		}
		if current.State == domain.StateFailed.String() {
			break
		}
		if current.State != domain.StateStalled.String() {
			t.Fatalf("a failed stage left the run in %s", current.State)
		}
		current, err = svc.RetryStage(ctx, p.A.Context, application.RunCommand{RunId: current.RunId, ExpectedVersion: current.Version})
		if err != nil {
			t.Fatalf("RetryStage: %v", err)
		}
	}
	if current.Reason == "" {
		t.Error("the exhausted run records no reason")
	}
	if current.Attempts != domain.MaxAttemptsPerStage {
		t.Errorf("the run made %d attempts, want %d", current.Attempts, domain.MaxAttemptsPerStage)
	}

	// Abandoning is a separate outcome from failing.
	other, err := svc.StartRun(ctx, p.A.Context, application.StartRunCommand{IdempotencyKey: "k2"})
	if err != nil {
		t.Fatal(err)
	}
	abandoned, err := svc.AbandonRun(ctx, p.A.Context, application.RunCommand{
		RunId: other.RunId, ExpectedVersion: other.Version, Reason: "the source was retired",
	})
	if err != nil {
		t.Fatalf("AbandonRun: %v", err)
	}
	if abandoned.State != domain.StateAbandoned.String() || abandoned.EndedBy != p.A.Context.Subject() {
		t.Errorf("the abandoned run is %+v", abandoned)
	}
}

// A stale caller is refused rather than overwriting a change they did not see.
func TestAStaleCallerIsRefused(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	svc := service(t, store)
	ctx := context.Background()

	run, err := svc.StartRun(ctx, p.A.Context, application.StartRunCommand{IdempotencyKey: "k1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.BeginStage(ctx, p.A.Context, application.RunCommand{RunId: run.RunId, ExpectedVersion: run.Version}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.BeginStage(ctx, p.A.Context, application.RunCommand{
		RunId: run.RunId, ExpectedVersion: run.Version,
	}); !errors.Is(err, application.ErrVersionConflict) {
		t.Errorf("a stale caller was not refused: %v", err)
	}
	if _, err := svc.GetRun(ctx, p.A.Context, "", "not-a-run-id"); !errors.Is(err, application.ErrInvalidCommand) {
		t.Errorf("a malformed run id was read: %v", err)
	}
}

// A half-wired service refuses to exist.
func TestAHalfWiredServiceRefusesToExist(t *testing.T) {
	store := outbound.NewStore()
	clock, ids := sk.NewFixedClock(at), sk.NewSequentialIdGenerator()
	for name, build := range map[string]func() (*application.Service, error){
		"no runs":  func() (*application.Service, error) { return application.NewService(nil, clock, ids) },
		"no clock": func() (*application.Service, error) { return application.NewService(store, nil, ids) },
		"no ids":   func() (*application.Service, error) { return application.NewService(store, clock, nil) },
	} {
		if svc, err := build(); !errors.Is(err, application.ErrMisconfigured) || svc != nil {
			t.Errorf("a service with %s was built: %v", name, err)
		}
	}
}
