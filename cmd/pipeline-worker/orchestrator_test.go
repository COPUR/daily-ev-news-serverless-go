package main

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"

	cntout "github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	cntapp "github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	nwsapp "github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/application"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	wflout "github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/adapters/outbound"
	wflapp "github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/application"
)

// These drive the production composition root. The orchestrator under test is
// the one main() builds, wired from the same platform, so what passes here is
// what the deployable would do rather than what a test helper does.

var at = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

const (
	// testCoverAsset is a cover correlation the development media gateway is
	// told to treat as validated. Approval requires one, because an approved
	// article is one somebody saw in full.
	testCoverAsset = "mca_7k3b8vn5htgpr61z2m9q4x"
	testPlacement  = "eu-west-1a"
)

func testConfig() config {
	return config{placement: testPlacement, coverAssets: []string{testCoverAsset}, stepBudget: defaultStepBudget}
}

func newTestPlatform(t *testing.T) *platform {
	t.Helper()
	plat, err := newPlatform(testConfig(), sk.NewFixedClock(at), sk.NewSequentialIdGenerator())
	if err != nil {
		t.Fatalf("composing the platform: %v", err)
	}
	return plat
}

// newTestOrchestrator builds the orchestrator from the platform's own stage
// wiring, with any named stage substituted. Substituting a stage is how a
// failure is injected: the driver itself holds no way to fail on purpose.
func newTestOrchestrator(t *testing.T, plat *platform, overrides map[string]stageWork) *orchestrator {
	t.Helper()
	stages := plat.stages()
	for name, work := range overrides {
		stages[name] = work
	}
	o, err := newOrchestrator(plat.workflow, stages, defaultStepBudget)
	if err != nil {
		t.Fatalf("composing the orchestrator: %v", err)
	}
	return o
}

// failsTimes makes a stage report failure a fixed number of times before doing
// its work, so the recovery path is driven without breaking anything real. A
// negative count means always. The drive loop is sequential, so the counter
// needs no lock.
func failsTimes(count int, wrapped stageWork) stageWork {
	left := count
	return func(ctx context.Context, tctx sk.TenantContext, state *pipelineState) error {
		if left != 0 {
			if left > 0 {
				left--
			}
			return errors.New("the stage was told to fail")
		}
		return wrapped(ctx, tctx, state)
	}
}

// The process manager drives the whole pipeline, and the run it records is an
// account of what actually happened.
func TestTheProcessManagerDrivesTheWholePipeline(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	plat := newTestPlatform(t)
	o := newTestOrchestrator(t, plat, nil)

	final, state, err := o.startAndDrive(ctx, p.A.Context, wflapp.StartRunCommand{
		AssertedTenant: p.A.Tenant.String(), IdempotencyKey: "nightly-2026-03-01",
	})
	if err != nil {
		t.Fatalf("driving the run: %v", err)
	}
	if final.State != wflapp.StateCompleted {
		t.Fatalf("the run ended as %s at %s: %s", final.State, final.Stage, final.Reason)
	}
	if state.issueId == "" || state.articleId == "" {
		t.Fatalf("the run completed without producing an issue: %+v", state)
	}

	// The issue exists, names one article, and was approved by a person.
	issue, err := plat.newsletter.GetNewsletter(ctx, p.A.Context, "", state.issueId)
	if err != nil {
		t.Fatal(err)
	}
	if issue.ApprovedBy != p.A.Context.Subject() || issue.LatestVersion != 1 {
		t.Errorf("the issue is %+v", issue)
	}

	// And the run is a readable account of it, under the key the caller gave.
	back, err := plat.workflow.GetRun(ctx, p.A.Context, "", final.RunId)
	if err != nil {
		t.Fatal(err)
	}
	if back.State != wflapp.StateCompleted ||
		back.Stage != wflapp.StageAssemble ||
		back.IdempotencyKey != "nightly-2026-03-01" {
		t.Errorf("the recorded run is %+v", back)
	}
}

// A stage that always fails exhausts its budget and ends the run, rather than
// retrying where nobody is told.
func TestAStageThatAlwaysFailsEndsTheRun(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	plat := newTestPlatform(t)
	o := newTestOrchestrator(t, plat, map[string]stageWork{
		wflapp.StageNormalize: failsTimes(-1, plat.normalize),
	})

	final, _, err := o.startAndDrive(ctx, p.A.Context, wflapp.StartRunCommand{IdempotencyKey: "k1"})
	if err != nil {
		t.Fatalf("driving the run: %v", err)
	}
	if final.State != wflapp.StateFailed {
		t.Fatalf("a stage that always fails ended the run as %s", final.State)
	}
	if final.Stage != wflapp.StageNormalize {
		t.Errorf("the failed run is at %s", final.Stage)
	}
	// The budget is spent rather than merely exceeded once: an operator
	// reading this can tell an exhausted stage from one that stopped early.
	if final.Attempts != wflapp.MaxAttemptsPerStage {
		t.Errorf("the failed run records %d attempts, want the whole budget of %d",
			final.Attempts, wflapp.MaxAttemptsPerStage)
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
	plat := newTestPlatform(t)
	o := newTestOrchestrator(t, plat, map[string]stageWork{
		wflapp.StageNormalize: failsTimes(1, plat.normalize),
	})

	final, _, err := o.startAndDrive(ctx, p.A.Context, wflapp.StartRunCommand{IdempotencyKey: "k1"})
	if err != nil {
		t.Fatalf("driving the run: %v", err)
	}
	if final.State != wflapp.StateCompleted {
		t.Fatalf("a run that recovered from one failure ended as %s: %s", final.State, final.Reason)
	}
	if final.Stage != wflapp.StageAssemble {
		t.Errorf("the recovered run ended at %s", final.Stage)
	}

	// The retry is visible: a progress fact reports the stage being attempted
	// again, not silently the first time.
	pending, err := plat.wflStore.PendingFacts(p.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	var secondAttempt bool
	for _, record := range pending {
		publication, ok, err := wflout.ToIntegrationEvent(p.A.Scope,
			wflout.Origin{Placement: testPlacement, AuthorityEpoch: 1, TenantEpoch: 1}, "evt_1", record.Event)
		if err != nil {
			t.Fatal(err)
		}
		if !ok || publication.Envelope.EventType != events.PipelineRunProgressed {
			continue
		}
		payload, isProgress := publication.Payload.(events.PipelineRunProgressedV1)
		if !isProgress {
			t.Fatalf("a progress fact carried a payload of another shape: %T", publication.Payload)
		}
		if payload.To == wflapp.StageNormalize && payload.Retry && payload.Attempt > 1 {
			secondAttempt = true
		}
	}
	if !secondAttempt {
		t.Error("the retry is not visible in the published facts")
	}
}

// TestTenantIsolationARunDrivesOnlyItsOwnTenantsPipeline keeps the whole
// orchestration inside one tenant. Both tenants are served by one platform and
// one set of stores, so anything of tenant A's that tenant B can read was read
// because the key carried no scope, not because the data differed.
func TestTenantIsolationARunDrivesOnlyItsOwnTenantsPipeline(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	plat := newTestPlatform(t)
	o := newTestOrchestrator(t, plat, nil)

	final, _, err := o.startAndDrive(ctx, p.A.Context, wflapp.StartRunCommand{IdempotencyKey: "k1"})
	if err != nil {
		t.Fatalf("driving the run: %v", err)
	}
	if final.State != wflapp.StateCompleted {
		t.Fatalf("the run ended as %s: %s", final.State, final.Reason)
	}

	// Tenant B has an empty platform: no articles, no clusters, no issues, and
	// no run, even though the same stores served both.
	articles, err := plat.content.ListByState(ctx, p.B.Context, "", "APPROVED", cntapp.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(articles.Items) != 0 {
		t.Errorf("tenant B holds %d of tenant A's articles", len(articles.Items))
	}
	candidates, err := plat.dedStore.Candidates().Candidates(ctx, p.B.Scope, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 0 {
		t.Errorf("tenant B holds %d of tenant A's duplicate candidates", len(candidates))
	}
	issues, err := plat.newsletter.ListNewsletters(ctx, p.B.Context, "", nwsapp.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(issues.Items) != 0 {
		t.Errorf("tenant B holds %d of tenant A's issues", len(issues.Items))
	}
	runs, err := plat.workflow.ListRuns(ctx, p.B.Context, "", wflapp.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(runs.Items) != 0 {
		t.Errorf("tenant B holds %d of tenant A's runs", len(runs.Items))
	}
	if _, err := plat.workflow.GetRun(ctx, p.B.Context, "", final.RunId); !wflapp.IsNotFound(err) {
		t.Errorf("tenant B read tenant A's run: %v", err)
	}
	// The collected bytes are addressed within a scope too: the raw item id is
	// the same for both tenants on purpose, so a store that answered would be
	// answering from the id alone.
	if _, err := plat.bodies.Fetch(ctx, p.B.Scope, seededRawItemId); err == nil {
		t.Error("tenant B read the bytes tenant A collected")
	}
}

// --- the composition root's own fences -------------------------------------------

// Every stage the process manager can name has work wired for it. A run that
// reached a stage nobody implemented would fail where nobody is watching.
func TestEveryStageTheProcessManagerNamesHasWorkWired(t *testing.T) {
	plat := newTestPlatform(t)
	stages := plat.stages()
	for _, name := range wflapp.AllStageNames() {
		if _, ok := stages[name]; !ok {
			t.Errorf("no work is wired for the %s stage", name)
		}
	}
	if len(stages) != len(wflapp.AllStageNames()) {
		t.Errorf("the wiring names %d stages, the pipeline has %d", len(stages), len(wflapp.AllStageNames()))
	}
}

func TestTheOrchestratorRefusesAMissingStage(t *testing.T) {
	plat := newTestPlatform(t)
	stages := plat.stages()
	delete(stages, wflapp.StageReview)

	if _, err := newOrchestrator(plat.workflow, stages, defaultStepBudget); err == nil {
		t.Fatal("the orchestrator was built with no work for the review stage")
	}
}

func TestTheOrchestratorRefusesAnUnboundedDrive(t *testing.T) {
	plat := newTestPlatform(t)
	if _, err := newOrchestrator(plat.workflow, plat.stages(), 0); err == nil {
		t.Fatal("the orchestrator was built without a step budget")
	}
}

func withPlacement(t *testing.T) {
	t.Helper()
	t.Setenv("PIPELINE_WORKER_PLACEMENT", testPlacement)
}

func TestLoadConfigRequiresTheCellThatProducesAFact(t *testing.T) {
	t.Setenv("PIPELINE_WORKER_LOCAL_COVER_ASSETS", testCoverAsset)

	if _, err := loadConfig(); err == nil {
		t.Fatal("the worker started without naming the cell its facts are produced in")
	}
}

// Media and Documents does not exist, so without an allowlist no cover is
// validated, no article is approved and the review stage can never complete.
// Starting in that state would look like a stuck pipeline rather than a
// missing context.
func TestLoadConfigRequiresACoverAssetAllowlistUntilMediaExists(t *testing.T) {
	withPlacement(t)

	if _, err := loadConfig(); err == nil {
		t.Fatal("the worker started with nothing able to validate a cover asset")
	}
}

func TestLoadConfigRefusesACoverAssetAllowlistThatNamesNothing(t *testing.T) {
	withPlacement(t)
	t.Setenv("PIPELINE_WORKER_LOCAL_COVER_ASSETS", " , , ")

	if _, err := loadConfig(); err == nil {
		t.Fatal("an allowlist naming no cover asset was accepted")
	}
}

// A deployed runtime is not where a development source may run. The marker
// check is a tripwire rather than the fence, but a tripwire that never fires
// is not one.
func TestLoadConfigRefusesTheDevelopmentSourcesInADeployedRuntime(t *testing.T) {
	for _, marker := range deployedRuntimeMarkers {
		t.Run(marker, func(t *testing.T) {
			withPlacement(t)
			t.Setenv("PIPELINE_WORKER_LOCAL_COVER_ASSETS", testCoverAsset)
			t.Setenv(marker, "pipeline-worker")

			if _, err := loadConfig(); err == nil {
				t.Fatalf("a development-only source was accepted with %s set", marker)
			}
		})
	}
}

// The worker composes, and then refuses to drive. Every stage acts under an
// admitted tenant context and two of them refuse a service principal; nothing
// here may build one, so starting would mean this process invented the
// authority it acts under.
func TestTheWorkerComposesAndRefusesToDriveWithoutAnAdmittedPrincipal(t *testing.T) {
	withPlacement(t)
	t.Setenv("PIPELINE_WORKER_LOCAL_COVER_ASSETS", testCoverAsset)

	err := run(slog.New(slog.NewTextHandler(discard{}, nil)))
	if !errors.Is(err, ErrNoAdmittedPrincipalSource) {
		t.Fatalf("the worker started without an admitted principal source: %v", err)
	}
}

// discard swallows the startup log so the test output stays readable.
type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

// A step budget that is set is a positive integer or a startup failure. A typo
// that quietly became the default would be the permissive fallback loadConfig
// refuses for every other value it reads.
func TestLoadConfigRefusesAStepBudgetThatIsSetButNotAPositiveInteger(t *testing.T) {
	for _, raw := range []string{"abc", "0", "-3", "12s", " 40"} {
		t.Run(raw, func(t *testing.T) {
			withPlacement(t)
			t.Setenv("PIPELINE_WORKER_LOCAL_COVER_ASSETS", testCoverAsset)
			t.Setenv("PIPELINE_WORKER_STEP_BUDGET", raw)
			if _, err := loadConfig(); err == nil {
				t.Fatalf("a step budget of %q was accepted", raw)
			}
		})
	}
}

// Unset, the budget takes its default; set to a positive integer, it is used.
func TestLoadConfigReadsTheStepBudget(t *testing.T) {
	withPlacement(t)
	t.Setenv("PIPELINE_WORKER_LOCAL_COVER_ASSETS", testCoverAsset)

	t.Setenv("PIPELINE_WORKER_STEP_BUDGET", "")
	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.stepBudget != defaultStepBudget {
		t.Errorf("an unset budget became %d, not the default %d", cfg.stepBudget, defaultStepBudget)
	}

	t.Setenv("PIPELINE_WORKER_STEP_BUDGET", "7")
	if cfg, err = loadConfig(); err != nil {
		t.Fatal(err)
	}
	if cfg.stepBudget != 7 {
		t.Errorf("a budget of 7 became %d", cfg.stepBudget)
	}
}

// Duplicate resolution keys a candidate by article and revision, so the text
// it fingerprints must be that revision's. Content reads only the current
// revision; asked for any other, the port refuses rather than handing back
// text that would be recorded under the wrong revision.
func TestArticleTextsRefusesARevisionThatIsNotCurrent(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	plat := newTestPlatform(t)
	o := newTestOrchestrator(t, plat, nil)

	final, state, err := o.startAndDrive(ctx, p.A.Context, wflapp.StartRunCommand{
		AssertedTenant: p.A.Tenant.String(), IdempotencyKey: "texts-revision",
	})
	if err != nil || final.State != wflapp.StateCompleted {
		t.Fatalf("driving the run: %v (%s)", err, final.State)
	}
	texts := &articleTexts{content: plat.content}

	headline, body, _, err := texts.Text(ctx, p.A.Context.Scope(), state.articleId, state.revision)
	if err != nil {
		t.Fatalf("the current revision could not be read: %v", err)
	}
	if headline != seededHeadline || body != seededBody {
		t.Errorf("the current revision read as %q / %q", headline, body)
	}

	for _, other := range []uint64{state.revision + 1, state.revision + 7} {
		if _, _, _, err := texts.Text(ctx, p.A.Context.Scope(), state.articleId, other); !errors.Is(err, errRevisionNotCurrent) {
			t.Errorf("revision %d (current is %d) answered %v, not errRevisionNotCurrent", other, state.revision, err)
		}
	}

	// The same article id under the other tenant's scope is not this article.
	if _, _, _, err := texts.Text(ctx, p.B.Context.Scope(), state.articleId, state.revision); err == nil {
		t.Error("tenant B's scope read tenant A's article text")
	}
	// Nor is it readable under the platform scope.
	if _, _, _, err := texts.Text(ctx, sk.PlatformScope(), state.articleId, state.revision); err == nil {
		t.Error("the platform scope read tenant A's article text")
	}
}

// pendingContentFacts counts the pending content facts of each tenant in the
// cell's index for the test clock's day.
func pendingContentFacts(t *testing.T, plat *platform) map[string]int {
	t.Helper()
	bucket, err := cntout.PendingOutboxBucket(at)
	if err != nil {
		t.Fatal(err)
	}
	shards, err := cntout.PendingOutboxShards()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for _, shard := range shards {
		page, err := plat.contentRepo.PendingOutbox(context.Background(), cntout.PendingPageRequest{Bucket: bucket, Shard: shard, Limit: cntapp.MaxPageLimit})
		if err != nil {
			t.Fatal(err)
		}
		if page.NextCursor != "" {
			t.Fatal("the fixture outgrew one page")
		}
		for _, fact := range page.Facts {
			out[fact.Tenant.String()]++
		}
	}
	return out
}

// The inline content relay marks what it delivered, so a second pass sends
// nothing and reads no row; and it relays only the admitted tenant's facts,
// leaving another tenant's pending entry in the same cell to that tenant's
// relay. It used to re-project every historical fact on every run.
func TestTenantIsolationTheContentRelayMarksWhatItDeliveredAndOnlyItsOwnTenants(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	plat := newTestPlatform(t)

	stateB := &pipelineState{}
	if err := plat.acquire(ctx, p.B.Context, stateB); err != nil {
		t.Fatal(err)
	}
	if err := plat.normalize(ctx, p.B.Context, stateB); err != nil {
		t.Fatal(err)
	}
	stateA := &pipelineState{}
	if err := plat.acquire(ctx, p.A.Context, stateA); err != nil {
		t.Fatal(err)
	}
	if err := plat.normalize(ctx, p.A.Context, stateA); err != nil {
		t.Fatal(err)
	}
	if got := pendingContentFacts(t, plat); got[p.A.Tenant.String()] != 1 || got[p.B.Tenant.String()] != 1 {
		t.Fatalf("pending before the relay = %v", got)
	}

	if err := plat.deduplicate(ctx, p.A.Context, stateA); err != nil {
		t.Fatalf("deduplicate: %v", err)
	}
	got := pendingContentFacts(t, plat)
	if got[p.A.Tenant.String()] != 0 {
		t.Errorf("tenant A's delivered fact is still pending: %v", got)
	}
	if got[p.B.Tenant.String()] != 1 {
		t.Errorf("tenant A's relay touched tenant B's pending fact: %v", got)
	}

	plat.contentRepo.ResetReads()
	if err := plat.relayContent(ctx, p.A.Context, stateA.normalizedAt); err != nil {
		t.Fatalf("a second relay pass: %v", err)
	}
	for _, read := range plat.contentRepo.Reads() {
		if !read.Index {
			t.Errorf("a second relay pass reloaded %s; nothing was pending", read)
		}
	}
	candidates, err := plat.dedStore.Candidates().Candidates(ctx, p.B.Scope, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 0 {
		t.Errorf("tenant B holds %d candidates it never relayed", len(candidates))
	}
}

// The inline acquisition relay (DKP-13) delivers the message Acquisition's
// commit rendered, from the commit's cell and fences, and marks what it
// relayed, so a second relay pass for the run finds nothing left to send. It
// used to re-map the fact under a freshly minted event id on every read, so
// Content's inbox could not tell a redelivery from a new fact; the event id
// is now the outbox row's own (test/pipeline pins it against EventIdFor).
// Delivering the relayed fact twice yields one article and one inbox claim.
func TestTheAcquisitionRelayDeliversTheCommittedEventIdAndMarksIt(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	plat := newTestPlatform(t)

	state := &pipelineState{}
	if err := plat.acquire(ctx, p.A.Context, state); err != nil {
		t.Fatal(err)
	}
	if state.envelope.EventType != events.RawItemAccepted || state.envelope.Scope.TenantId != p.A.Tenant.String() ||
		state.envelope.Routing.ProducerCellId != testPlacement || state.envelope.Authority.Epoch != p.A.Context.Epochs().Authority {
		t.Fatalf("the relayed fact is not the one the commit rendered: %+v", state.envelope)
	}
	if rows := plat.acqStore.PendingIndexRows(); len(rows) != 0 {
		t.Fatalf("the relay left acquisition facts pending: %v", rows)
	}
	if _, _, err := plat.relayCollection(ctx, p.A.Context, state.payload.RunId, at); err == nil {
		t.Fatal("a second relay pass found a collection fact to send again")
	}

	var articles []string
	for delivery := 0; delivery < 2; delivery++ {
		if err := plat.normalize(ctx, p.A.Context, state); err != nil {
			t.Fatalf("delivery %d: %v", delivery+1, err)
		}
		articles = append(articles, state.articleId)
	}
	if articles[0] != articles[1] {
		t.Fatalf("two deliveries of one fact produced two articles: %v", articles)
	}
	claims := 0
	for _, row := range plat.contentRepo.Rows() {
		if strings.Contains(row, "#INBOX#") {
			claims++
		}
	}
	if claims != 1 {
		t.Fatalf("two deliveries of one fact left %d inbox claims", claims)
	}
}
