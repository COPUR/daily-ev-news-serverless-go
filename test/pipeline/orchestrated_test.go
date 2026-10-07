package pipeline_test

import (
	"context"
	"errors"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	cntapp "github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	nwsapp "github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	wflout "github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/adapters/outbound"
	wflapp "github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/application"
	wfldomain "github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

// The process manager records where a run is; something still has to do the
// work. That something is a composition root, and this is the composition root
// position, so the orchestrator lives here.
//
// It deliberately does not live in internal/workflowops. A process manager that
// imported the contexts it coordinates would make their models part of its own,
// and the layer table refuses it. Workflow Operations knows stage names; what a
// stage means is knowledge the wiring holds.

// pipelineState is what one run carries between its stages.
type pipelineState struct {
	envelope  events.Envelope
	payload   events.RawItemAcceptedV1
	articleId string
	revision  uint64
	issueId   string
}

type orchestrator struct {
	workflow *wflapp.Service
	platform *platform
	// failStage and failuresLeft make a stage report failure a fixed number of
	// times, so the recovery path can be driven without breaking anything real.
	failStage    wfldomain.Stage
	failuresLeft int
}

// runStage does the work one stage names, against the four business contexts.
func (o *orchestrator) runStage(t *testing.T, ctx context.Context, fixture tenanttest.Fixture, stage wfldomain.Stage, state *pipelineState) error {
	t.Helper()
	if stage == o.failStage && o.failuresLeft != 0 {
		if o.failuresLeft > 0 {
			o.failuresLeft--
		}
		return errors.New("the stage was told to fail")
	}
	switch stage {
	case wfldomain.StageAcquire:
		state.envelope, state.payload = o.platform.collectOne(t, ctx, fixture)
		return nil

	case wfldomain.StageNormalize:
		article, err := o.platform.normalizer.Handle(ctx, fixture.Context, state.envelope, state.payload)
		if err != nil {
			return err
		}
		state.articleId = article.ArticleId
		return nil

	case wfldomain.StageDeduplicate:
		o.platform.relayContent(t, ctx, fixture, 1)
		candidates, err := o.platform.dedStore.Candidates().Candidates(ctx, fixture.Scope, 0)
		if err != nil {
			return err
		}
		if len(candidates) != 1 {
			return errors.New("the article did not reach duplicate resolution")
		}
		return nil

	case wfldomain.StageReview:
		// The run rested here for a person. By the time this runs, that person
		// has already resumed it, which is what the state machine enforced.
		approved := o.platform.approve(t, ctx, fixture, state.articleId)
		state.revision = approved.CurrentRevision
		return nil

	case wfldomain.StageAssemble:
		issue, err := o.platform.newsletter.CreateNewsletter(ctx, fixture.Context, nwsapp.CreateNewsletterCommand{
			Title: "EV Weekly", Body: []byte("one story this week"),
			Items: []nwsapp.ItemInput{{ArticleId: state.articleId, Revision: state.revision}},
		})
		if err != nil {
			return err
		}
		approved, err := o.platform.newsletter.Approve(ctx, fixture.Context, nwsapp.ApproveCommand{
			NewsletterId: issue.Id, ExpectedVersion: issue.Version,
			VersionNumber: 1, ContentHash: issue.LatestHash,
			Items: []nwsapp.ItemInput{{ArticleId: state.articleId, Revision: state.revision}},
		})
		if err != nil {
			return err
		}
		state.issueId = approved.Id
		return nil
	}
	return errors.New("the orchestrator does not know this stage")
}

// drive walks a run to a terminal state, doing each stage's work and reporting
// the outcome back to the process manager. The step budget is what turns "the
// run never terminated" into a test failure rather than a hang.
func (o *orchestrator) drive(t *testing.T, ctx context.Context, fixture tenanttest.Fixture, run wflapp.RunResult, state *pipelineState) wflapp.RunResult {
	t.Helper()
	current := run
	for step := 0; step < 40; step++ {
		switch current.State {
		case wfldomain.StateCompleted.String(), wfldomain.StateFailed.String(), wfldomain.StateAbandoned.String():
			return current

		case wfldomain.StateAccepted.String():
			current = o.call(t, "BeginStage", func() (wflapp.RunResult, error) {
				return o.workflow.BeginStage(ctx, fixture.Context, command(current))
			})

		case wfldomain.StateAwaitingReview.String():
			current = o.call(t, "ResumeRun", func() (wflapp.RunResult, error) {
				return o.workflow.ResumeRun(ctx, fixture.Context, command(current))
			})

		case wfldomain.StateStalled.String():
			current = o.call(t, "RetryStage", func() (wflapp.RunResult, error) {
				return o.workflow.RetryStage(ctx, fixture.Context, command(current))
			})

		default:
			stage, err := wfldomain.ParseStage(current.Stage)
			if err != nil {
				t.Fatalf("the run names an unknown stage %q", current.Stage)
			}
			if workErr := o.runStage(t, ctx, fixture, stage, state); workErr != nil {
				failing := command(current)
				failing.Reason = workErr.Error()
				current = o.call(t, "FailStage", func() (wflapp.RunResult, error) {
					return o.workflow.FailStage(ctx, fixture.Context, failing)
				})
				continue
			}
			current = o.call(t, "CompleteStage", func() (wflapp.RunResult, error) {
				return o.workflow.CompleteStage(ctx, fixture.Context, command(current))
			})
		}
	}
	t.Fatal("the run did not reach a terminal state within its step budget")
	return current
}

func (o *orchestrator) call(t *testing.T, name string, f func() (wflapp.RunResult, error)) wflapp.RunResult {
	t.Helper()
	out, err := f()
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return out
}

func command(run wflapp.RunResult) wflapp.RunCommand {
	return wflapp.RunCommand{RunId: run.RunId, ExpectedVersion: run.Version}
}

func newOrchestrator(t *testing.T) (*orchestrator, *wflout.Store) {
	t.Helper()
	cell, err := keygrammar.ParseCellId(placement)
	if err != nil {
		t.Fatalf("cell: %v", err)
	}
	store, err := wflout.NewStore(cell)
	if err != nil {
		t.Fatalf("workflow store: %v", err)
	}
	workflow, err := wflapp.NewService(store, sk.NewFixedClock(at), sk.NewSequentialIdGenerator())
	if err != nil {
		t.Fatalf("workflow: %v", err)
	}
	return &orchestrator{workflow: workflow, platform: wire(t)}, store
}

// relayWorkflowFacts follows Workflow operations' relay contract: discover
// the tenant's pending facts through the pending outbox index for the fixed
// clock's day, reload each row under the tenant its entry names, collect the
// message the commit rendered, and mark it dispatched.
func relayWorkflowFacts(t *testing.T, store *wflout.Store, tenant sk.TenantId) []events.Envelope {
	t.Helper()
	ctx := context.Background()
	bucket, err := wflout.PendingOutboxBucket(at)
	if err != nil {
		t.Fatal(err)
	}
	shards, err := wflout.PendingOutboxShards()
	if err != nil {
		t.Fatal(err)
	}
	var sent []events.Envelope
	for _, shard := range shards {
		after := ""
		for {
			page, err := store.PendingOutbox(ctx, wflout.PendingPageRequest{Bucket: bucket, Shard: shard, After: after})
			if err != nil {
				t.Fatal(err)
			}
			for _, fact := range page.Facts {
				if !fact.Tenant.Equal(tenant) {
					continue
				}
				msg, err := store.LoadPending(ctx, fact.Scope(), fact.Key)
				if err != nil {
					t.Fatalf("reloading %s: %v", fact.EventId, err)
				}
				sent = append(sent, msg.Envelope)
				if err := store.MarkDispatched(ctx, fact.Scope(), fact.Key); err != nil {
					t.Fatalf("marking %s dispatched: %v", fact.EventId, err)
				}
			}
			if page.NextCursor == "" {
				break
			}
			after = page.NextCursor
		}
	}
	return sent
}

// The process manager drives the whole pipeline, and the run it records is an
// account of what actually happened.
func TestTheProcessManagerDrivesTheWholePipeline(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	o, _ := newOrchestrator(t)

	run, err := o.workflow.StartRun(ctx, p.A.Context, wflapp.StartRunCommand{
		AssertedTenant: p.A.Tenant.String(), IdempotencyKey: "nightly-2026-03-01",
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	state := &pipelineState{}
	final := o.drive(t, ctx, p.A, run, state)
	if final.State != wfldomain.StateCompleted.String() {
		t.Fatalf("the run ended as %s at %s: %s", final.State, final.Stage, final.Reason)
	}
	if state.issueId == "" || state.articleId == "" {
		t.Fatalf("the run completed without producing an issue: %+v", state)
	}

	// The issue exists, names one article, and was approved by a person.
	issue, err := o.platform.newsletter.GetNewsletter(ctx, p.A.Context, "", state.issueId)
	if err != nil {
		t.Fatal(err)
	}
	if issue.ApprovedBy != p.A.Context.Subject() || issue.LatestVersion != 1 {
		t.Errorf("the issue is %+v", issue)
	}

	// And the run is a readable account of it, under the key the caller gave.
	back, err := o.workflow.GetRun(ctx, p.A.Context, "", run.RunId)
	if err != nil {
		t.Fatal(err)
	}
	if back.State != wfldomain.StateCompleted.String() ||
		back.Stage != wfldomain.StageAssemble.String() ||
		back.IdempotencyKey != "nightly-2026-03-01" {
		t.Errorf("the recorded run is %+v", back)
	}
}

// A stage that always fails exhausts its budget and ends the run, rather than
// retrying where nobody is told.
func TestAStageThatAlwaysFailsEndsTheRun(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	o, _ := newOrchestrator(t)
	o.failStage, o.failuresLeft = wfldomain.StageNormalize, -1 // -1 means always

	run, err := o.workflow.StartRun(ctx, p.A.Context, wflapp.StartRunCommand{IdempotencyKey: "k1"})
	if err != nil {
		t.Fatal(err)
	}
	final := o.drive(t, ctx, p.A, run, &pipelineState{})

	if final.State != wfldomain.StateFailed.String() {
		t.Fatalf("a stage that always fails ended the run as %s", final.State)
	}
	if final.Stage != wfldomain.StageNormalize.String() || final.Attempts != wfldomain.MaxAttemptsPerStage {
		t.Errorf("the failed run is at %s after %d attempts", final.Stage, final.Attempts)
	}
	if final.Reason == "" {
		t.Error("the failed run records no reason")
	}
}

// A stage that fails once and then succeeds is retried, and the run completes.
// The retry is in the record rather than hidden inside the stage.
func TestAStageThatFailsOnceIsRetriedAndTheRunCompletes(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	o, store := newOrchestrator(t)
	o.failStage, o.failuresLeft = wfldomain.StageNormalize, 1

	run, err := o.workflow.StartRun(ctx, p.A.Context, wflapp.StartRunCommand{IdempotencyKey: "k1"})
	if err != nil {
		t.Fatal(err)
	}
	final := o.drive(t, ctx, p.A, run, &pipelineState{})

	if final.State != wfldomain.StateCompleted.String() {
		t.Fatalf("a run that recovered from one failure ended as %s: %s", final.State, final.Reason)
	}
	if final.Stage != wfldomain.StageAssemble.String() {
		t.Errorf("the recovered run ended at %s", final.Stage)
	}

	// The retry is visible: a progress fact reports the stage being attempted
	// again, not silently the first time.
	var secondAttempt bool
	for _, envelope := range relayWorkflowFacts(t, store, p.A.Tenant) {
		if envelope.EventType != events.PipelineRunProgressed {
			continue
		}
		payload, err := events.DecodePayload[events.PipelineRunProgressedV1](envelope)
		if err != nil {
			t.Fatalf("a progress fact carried a payload of another shape: %v", err)
		}
		if payload.To == wfldomain.StageNormalize.String() && payload.Retry && payload.Attempt > 1 {
			secondAttempt = true
		}
	}
	if again := relayWorkflowFacts(t, store, p.A.Tenant); len(again) != 0 {
		t.Errorf("a second relay pass sent %d workflow facts; the first marked them dispatched", len(again))
	}
	if !secondAttempt {
		t.Error("the retry is not visible in the published facts")
	}
}

// TestTenantIsolationARunDrivesOnlyItsOwnTenantsPipeline keeps the whole
// orchestration inside one tenant.
func TestTenantIsolationARunDrivesOnlyItsOwnTenantsPipeline(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	o, _ := newOrchestrator(t)

	run, err := o.workflow.StartRun(ctx, p.A.Context, wflapp.StartRunCommand{IdempotencyKey: "k1"})
	if err != nil {
		t.Fatal(err)
	}
	if final := o.drive(t, ctx, p.A, run, &pipelineState{}); final.State != wfldomain.StateCompleted.String() {
		t.Fatalf("the run ended as %s", final.State)
	}

	// Tenant B has an empty platform: no articles, no clusters, no issues, and
	// no run, even though the same store served both.
	articles, err := o.platform.content.ListByState(ctx, p.B.Context, "", "APPROVED", cntapp.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(articles.Items) != 0 {
		t.Errorf("tenant B holds %d of tenant A's articles", len(articles.Items))
	}
	issues, err := o.platform.newsletter.ListNewsletters(ctx, p.B.Context, "", nwsapp.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(issues.Items) != 0 {
		t.Errorf("tenant B holds %d of tenant A's issues", len(issues.Items))
	}
	runs, err := o.workflow.ListRuns(ctx, p.B.Context, "", wflapp.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(runs.Items) != 0 {
		t.Errorf("tenant B holds %d of tenant A's runs", len(runs.Items))
	}
	if _, err := o.workflow.GetRun(ctx, p.B.Context, "", run.RunId); !wflapp.IsNotFound(err) {
		t.Errorf("tenant B read tenant A's run: %v", err)
	}
}
