// Command pipeline-worker drives one tenant's editorial pipeline run from the
// first stage to a terminal state.
//
// This is a composition root and nothing else. It reads configuration, builds
// the stores, use cases and handlers once, and hands the orchestrator the work
// each stage names. It holds no business rule, and it imports no context's
// domain: if a decision has to be made here, it belongs in an aggregate
// instead (P-13).
//
// What a stage *means* is the one thing it does know, and that is deliberate.
// Workflow Operations is a process manager: it records where a run is and
// which transitions are legal, and it never learns what ACQUIRE or ASSEMBLE
// stand for, because a process manager that imported the contexts it
// coordinates would make their models part of its own (ADR-0027, DDD-004).
//
// TODO(Technology seat): this deployable has no bill-of-materials component.
// Every directory under cmd/ must be named by a function row in the bill of
// materials, and the traceability gate reports it until one exists. That
// identifier is allocated from main by the seat that owns the register; it is
// not invented here, and this deployable does not merge without it. The gate
// record's pre-G0 exception admits a cmd/ deployable only once its component
// id, infrastructure unit, execution role and requirement ids are recorded
// with it, so the same row is what makes this directory admissible at all.
//
// Nothing here reaches a cloud service: the stores are in memory, the relay
// between contexts is a loop rather than a bus, and no AWS SDK is linked.
// Everything it composes is Proposed code under the pre-G0 implementation
// exception in docs/gates/G0.md and has no authority.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"

	acqout "github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/adapters/outbound"
	acqapp "github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"

	cntin "github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/inbound"
	cntout "github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	cntapp "github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"

	dedin "github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/adapters/inbound"
	dedout "github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/adapters/outbound"
	dedapp "github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"

	nwsout "github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/adapters/outbound"
	nwsapp "github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/application"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"

	wflout "github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/adapters/outbound"
	wflapp "github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/application"
)

const (
	// defaultStepBudget bounds one drive. Five stages, one review pause and a
	// full retry budget at any one of them fit inside it with room to spare;
	// anything past it is a run that is not progressing.
	defaultStepBudget = 40

	// normalizerActorId is the identity normalization is recorded under. It is
	// a service identity, not a person: a person did not write the article,
	// and recording one would be a lie in the provenance field.
	normalizerActorId = "svc_content_normalizer"
)

// The issue this worker assembles. A tenant's real title and standing copy
// come from an editorial profile that does not exist yet, so these are
// placeholders and are named here rather than buried in the stage, so that a
// reader can see exactly how much of the issue is still a stand-in.
const (
	issueTitle = "EV Weekly"
	issueBody  = "one story this week"
)

// The source the development collection registers and reads.
//
// Acquisition reads a real source through its connector seam
// (acqapp.WithConnector), and no connector is wired here: the fetcher and the
// raw-item store arrive with the connector work package. Until then the
// ACQUIRE stage registers one source and records one item against it, which is
// what test/pipeline did and is the honest extent of what this worker can
// collect. It is a development stand-in, not collection.
const (
	seededSourceKey       = "ev-freight-wire"
	seededSourceEndpoint  = "https://feeds.example.com/ev-freight.xml"
	seededSourceType      = "official"
	seededSourceMethod    = "feed"
	seededUserAgent       = "daily-ev-news/1.0 (+https://example.com/bot; bot@example.com)"
	seededRawItemId       = "raw_2m9q4x7k3b8vn5htgpr61z"
	seededSourceItemId    = "item-1"
	seededHeadline        = "Corridor opens"
	seededBody            = "The corridor opens in March."
	seededLocale          = "en"
	seededObjectClass     = "raw-item"
	seededBatchLimit      = 10
	seededFetchInterval   = 300
	seededRequestsPerHour = 12
)

// deployedRuntimeMarkers are set by the Lambda runtime. Every development-only
// source this worker composes is refused where one is set: that is a cheap
// tripwire rather than the fence, and the fence is that neither source starts
// unless it is explicitly named.
var deployedRuntimeMarkers = []string{"AWS_LAMBDA_FUNCTION_NAME", "AWS_EXECUTION_ENV", "AWS_LAMBDA_RUNTIME_API"}

// ErrNoAdmittedPrincipalSource is why this worker composes but does not drive.
//
// Every stage acts under an admitted tenant context, and two of them — the
// resume of a run that waited for a person, and the approval of what readers
// receive — refuse a service principal outright. Nothing here may build that
// context: it comes from Tenant Management's admission decision over a
// verified principal, and the authorizer that produces one is ADR-0006 and
// does not exist. A composition root that assembled one itself would be the
// back door the whole scope discipline exists to prevent, so this refuses to
// start rather than starting open.
var ErrNoAdmittedPrincipalSource = errors.New(
	"pipeline-worker: no admitted tenant context source is wired; a run is driven under an admitted principal, never one this process invented")

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(log)

	if err := run(log); err != nil {
		log.Error("pipeline-worker: exiting", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

type config struct {
	// placement is the cell this process runs in. A published fact names the
	// cell that produced it, so the relay cannot map one without it.
	placement string
	// coverAssets is the development cover-asset allowlist.
	coverAssets []string
	stepBudget  int
}

// loadConfig reads the environment. Every value is named. A required value
// that is missing, or any value that is set but malformed, is a startup
// failure rather than a permissive default. The step budget alone has a
// default, because it bounds a drive rather than choosing what one reads.
func loadConfig() (config, error) {
	stepBudget, err := stepBudgetFrom(os.Getenv("PIPELINE_WORKER_STEP_BUDGET"))
	if err != nil {
		return config{}, err
	}
	cfg := config{
		placement:  os.Getenv("PIPELINE_WORKER_PLACEMENT"),
		stepBudget: stepBudget,
	}
	if cfg.placement == "" {
		return config{}, errors.New(
			"PIPELINE_WORKER_PLACEMENT is required: a published fact names the cell that produced it, and this process cannot infer one")
	}

	// The development cover-asset allowlist. Media and Documents is WP-7A.4,
	// so without it nothing validates a cover, approval is unreachable and the
	// review stage can never complete.
	raw := os.Getenv("PIPELINE_WORKER_LOCAL_COVER_ASSETS")
	if raw == "" {
		return config{}, errors.New(
			"PIPELINE_WORKER_LOCAL_COVER_ASSETS is required until Media and Documents exists: without a validated cover no article is approved and the review stage cannot complete")
	}

	// One guard for every development-only mechanism: the cover-asset
	// allowlist and the seeded source alike. Asking for one in a deployed
	// runtime is a startup failure rather than a warning somebody scrolls past.
	for _, marker := range deployedRuntimeMarkers {
		if os.Getenv(marker) != "" {
			return config{}, errors.New(
				"a development-only source is enabled in a deployed runtime: Media and the connector seam are the only sources there")
		}
	}

	cfg.coverAssets = cntout.ParseDevelopmentCoverAssets(raw)
	if len(cfg.coverAssets) == 0 {
		return config{}, errors.New("PIPELINE_WORKER_LOCAL_COVER_ASSETS is set but names no cover asset")
	}
	return cfg, nil
}

func run(log *slog.Logger) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	plat, err := newPlatform(cfg, sk.SystemClock{}, sk.RandomIdGenerator{})
	if err != nil {
		return err
	}
	orchestration, err := newOrchestrator(plat.workflow, plat.stages(), cfg.stepBudget)
	if err != nil {
		return err
	}

	log.Warn("pipeline-worker: the cover-asset allowlist and the seeded source stand in for Media and the connector seam; neither is a production source",
		slog.Any("coverAssets", cfg.coverAssets))
	log.Info("pipeline-worker: composed",
		slog.Int("stages", len(orchestration.stages)),
		slog.Int("stepBudget", orchestration.budget),
		slog.String("placement", cfg.placement))
	return ErrNoAdmittedPrincipalSource
}

// platform is every context wired together, as a composition root wires them.
//
// One platform serves every tenant. Nothing request-, user- or tenant-specific
// is held here: the scope arrives with each call, from the admitted context.
type platform struct {
	acquisition *acqapp.Service
	acqStore    *acqout.Store

	content     *cntapp.Service
	contentRepo *cntout.MemoryArticleRepository
	normalizer  *cntin.RawItemNormalizer

	dedStore  *dedout.Store
	projector *dedin.ArticleProjector

	newsletter *nwsapp.Service

	workflow *wflapp.Service
	wflStore *wflout.Store

	bodies *rawItemBodies

	clock     sk.Clock
	ids       sk.IdGenerator
	placement string
	// coverAsset is the cover an approval binds. The gateway validates the
	// whole allowlist; an approval names exactly one, and the first named is
	// the one this worker uses until an editorial profile chooses per issue.
	coverAsset string
}

// newPlatform composes the five contexts this pipeline crosses.
func newPlatform(cfg config, clock sk.Clock, ids sk.IdGenerator) (*platform, error) {
	switch {
	case clock == nil:
		return nil, errors.New("pipeline-worker: no clock was injected")
	case ids == nil:
		return nil, errors.New("pipeline-worker: no id generator was injected")
	case cfg.placement == "":
		return nil, errors.New("pipeline-worker: a published fact names the cell that produced it")
	case len(cfg.coverAssets) == 0:
		return nil, errors.New("pipeline-worker: no cover asset is validated, so no article can be approved")
	}

	// The cell this process runs in is the cell every store here commits in:
	// Acquisition's, Content's, Duplicate resolution's and the newsletter's.
	// Every fact they render at commit names it, and it keys the pending outbox
	// indexes the relays read.
	cell, err := keygrammar.ParseCellId(cfg.placement)
	if err != nil {
		return nil, fmt.Errorf("pipeline-worker: the placement is not a cell id: %w", err)
	}

	acqStore, err := acqout.NewStore(cell)
	if err != nil {
		return nil, fmt.Errorf("composing the acquisition store: %w", err)
	}
	// Platform source definitions live in their own store, the model of the
	// separately permissioned acquisition-reference table (DATA-13).
	acqRefs, err := acqout.NewReferenceStore(cell)
	if err != nil {
		return nil, fmt.Errorf("composing the acquisition reference store: %w", err)
	}
	acquisition, err := acqapp.NewService(acqStore.Policies(), acqRefs.Definitions(), acqStore.Runs(), clock, ids)
	if err != nil {
		return nil, fmt.Errorf("composing acquisition: %w", err)
	}

	contentRepo, err := cntout.NewMemoryArticleRepository(cell)
	if err != nil {
		return nil, fmt.Errorf("composing the article store: %w", err)
	}
	media, err := cntout.NewDevelopmentMediaGateway(cfg.coverAssets...)
	if err != nil {
		return nil, fmt.Errorf("composing the cover-asset gateway: %w", err)
	}
	content, err := cntapp.NewService(contentRepo, media, clock, ids)
	if err != nil {
		return nil, fmt.Errorf("composing content: %w", err)
	}
	bodies := newRawItemBodies()
	normalizer, err := cntin.NewRawItemNormalizer(content, bodies, normalizerActorId)
	if err != nil {
		return nil, fmt.Errorf("composing the raw item normalizer: %w", err)
	}

	// Duplicate resolution commits in the same cell: the fact it renders at
	// commit names it, and it keys that store's own pending outbox index.
	dedStore, err := dedout.NewStore(cell)
	if err != nil {
		return nil, fmt.Errorf("composing the dedup store: %w", err)
	}
	projector, err := dedin.NewArticleProjector(dedStore.Candidates(), &articleTexts{content: content}, clock)
	if err != nil {
		return nil, fmt.Errorf("composing the article projector: %w", err)
	}

	// The newsletter store commits in the same cell: EVT-NWS-001 names it and
	// the pending outbox index is keyed by it. Nothing in this process relays
	// that fact yet, because nothing consumes it (ADR-0025 decision 9).
	nwsStore, err := nwsout.NewStore(cell)
	if err != nil {
		return nil, fmt.Errorf("composing the newsletter store: %w", err)
	}
	newsletter, err := nwsapp.NewService(nwsStore.Documents(), nwsStore.Bodies(), clock, ids)
	if err != nil {
		return nil, fmt.Errorf("composing the newsletter: %w", err)
	}

	wflStore := wflout.NewStore()
	workflow, err := wflapp.NewService(wflStore, clock, ids)
	if err != nil {
		return nil, fmt.Errorf("composing workflow operations: %w", err)
	}

	return &platform{
		acquisition: acquisition, acqStore: acqStore,
		content: content, contentRepo: contentRepo, normalizer: normalizer,
		dedStore: dedStore, projector: projector,
		newsletter: newsletter,
		workflow:   workflow, wflStore: wflStore,
		bodies: bodies,
		clock:  clock, ids: ids,
		placement: cfg.placement, coverAsset: cfg.coverAssets[0],
	}, nil
}

// stages is the composition root's answer to what each stage name means.
//
// The map is rebuilt per call so a caller that substitutes one stage does not
// mutate the platform's own wiring.
func (p *platform) stages() map[string]stageWork {
	return map[string]stageWork{
		wflapp.StageAcquire:     p.acquire,
		wflapp.StageNormalize:   p.normalize,
		wflapp.StageDeduplicate: p.deduplicate,
		wflapp.StageReview:      p.review,
		wflapp.StageAssemble:    p.assemble,
	}
}

// --- the stages ----------------------------------------------------------------

// acquire collects from the tenant's sources and keeps the fact that says so.
func (p *platform) acquire(ctx context.Context, tctx sk.TenantContext, state *pipelineState) error {
	envelope, payload, err := p.collectOne(ctx, tctx)
	if err != nil {
		return err
	}
	state.envelope, state.payload = envelope, payload
	return nil
}

// normalize turns the collected item into an article, through Content's own
// handler. Normalization stays Content's: this only delivers the fact.
func (p *platform) normalize(ctx context.Context, tctx sk.TenantContext, state *pipelineState) error {
	if state.normalizedAt.IsZero() {
		state.normalizedAt = p.clock.Now()
	}
	article, err := p.normalizer.Handle(ctx, tctx, state.envelope, state.payload)
	if err != nil {
		return err
	}
	state.articleId = article.ArticleId
	return nil
}

// deduplicate delivers Content's normalization facts to Duplicate resolution
// and checks that the article this run produced is comparable.
//
// It names the article this run normalized rather than counting the pool: a
// tenant's pool holds every article it has been told about, so a count would
// pass for the wrong reason on the second run of the day.
func (p *platform) deduplicate(ctx context.Context, tctx sk.TenantContext, state *pipelineState) error {
	if err := p.relayContent(ctx, tctx, state.normalizedAt); err != nil {
		return err
	}
	candidates, err := p.dedStore.Candidates().Candidates(ctx, tctx.Scope(), 0)
	if err != nil {
		return err
	}
	for _, candidate := range candidates {
		if candidate.Ref().Id() == state.articleId {
			return nil
		}
	}
	return errors.New("the article did not reach duplicate resolution")
}

// review records the decision a person came back to make.
//
// The run rested at this stage for a person. By the time this runs, that
// person has already resumed it, which is what the state machine enforced, and
// the actor recorded is the admitted subject rather than a name this wiring
// chose.
func (p *platform) review(ctx context.Context, tctx sk.TenantContext, state *pipelineState) error {
	approved, err := p.approve(ctx, tctx, state.articleId)
	if err != nil {
		return err
	}
	state.revision = approved.CurrentRevision
	return nil
}

// assemble puts the approved article into an issue a person approves.
func (p *platform) assemble(ctx context.Context, tctx sk.TenantContext, state *pipelineState) error {
	items := []nwsapp.ItemInput{{ArticleId: state.articleId, Revision: state.revision}}
	issue, err := p.newsletter.CreateNewsletter(ctx, tctx, nwsapp.CreateNewsletterCommand{
		Title: issueTitle, Body: []byte(issueBody), Items: items,
	})
	if err != nil {
		return fmt.Errorf("creating the issue: %w", err)
	}
	// The approval names exactly the version that was created, by number and
	// by hash, so it cannot land on whatever is there by the time it arrives.
	approved, err := p.newsletter.Approve(ctx, tctx, nwsapp.ApproveCommand{
		NewsletterId: issue.Id, ExpectedVersion: issue.Version,
		VersionNumber: issue.LatestVersion, ContentHash: issue.LatestHash,
		Items: items,
	})
	if err != nil {
		return fmt.Errorf("approving the issue: %w", err)
	}
	state.issueId = approved.Id
	return nil
}

// --- what the stages are built from ---------------------------------------------

// collectOne records one collected item and returns the fact it published.
//
// The tenant is the admitted one, asserted back to Acquisition so a mismatch is
// a refusal rather than a write into somebody else's sources.
func (p *platform) collectOne(
	ctx context.Context, tctx sk.TenantContext,
) (events.Envelope, events.RawItemAcceptedV1, error) {
	var noEnvelope events.Envelope
	var noPayload events.RawItemAcceptedV1

	tenant, ok := tctx.TenantId()
	if !ok {
		return noEnvelope, noPayload, errors.New("a pipeline run is tenant-owned; this context names no tenant")
	}
	// The relay's horizon starts here: every fact this collection commits is
	// first due at or after this instant.
	since := p.clock.Now()
	policy, err := p.acquisition.RegisterPrivateSource(ctx, tctx, acqapp.RegisterPrivateSourceCommand{
		AssertedTenant: tenant.String(),
		Key:            seededSourceKey,
		Method:         seededSourceMethod,
		Endpoint:       seededSourceEndpoint,
		SourceType:     seededSourceType,
		Compliance: acqapp.ComplianceInput{
			FetchIntervalSeconds: seededFetchInterval,
			RequestsPerHour:      seededRequestsPerHour,
			UserAgent:            seededUserAgent,
		},
	})
	if err != nil {
		return noEnvelope, noPayload, fmt.Errorf("registering the source: %w", err)
	}
	if _, err := p.acquisition.Enable(ctx, tctx, acqapp.PolicyStateCommand{
		SourcePolicyId: policy.SourcePolicyId, ExpectedVersion: policy.Version,
	}); err != nil {
		return noEnvelope, noPayload, fmt.Errorf("enabling the source: %w", err)
	}
	collection, err := p.acquisition.StartRun(ctx, tctx, acqapp.StartRunCommand{
		SourcePolicyId: policy.SourcePolicyId, BatchLimit: seededBatchLimit,
	})
	if err != nil {
		return noEnvelope, noPayload, fmt.Errorf("starting the collection run: %w", err)
	}

	// The bytes are kept where the normalizer will look for them, and the hash
	// is taken here, at the moment of reading. That is what makes the receipt
	// evidence rather than a claim nobody checked.
	raw, err := json.Marshal(cntin.RawItem{Headline: seededHeadline, Body: seededBody, Locale: seededLocale})
	if err != nil {
		return noEnvelope, noPayload, fmt.Errorf("rendering the collected item: %w", err)
	}
	if err := p.bodies.Put(tctx.Scope(), seededRawItemId, raw); err != nil {
		return noEnvelope, noPayload, err
	}
	item, err := p.acquisition.RecordItem(ctx, tctx, acqapp.RecordItemCommand{
		RunId: collection.RunId, ExpectedVersion: collection.Version,
		RawItemId: seededRawItemId, SourceItemId: seededSourceItemId,
		ContentHash: sk.ContentHashOf(raw).String(), ObjectClass: seededObjectClass,
		FetchedAt: p.clock.Now(),
	})
	if err != nil {
		return noEnvelope, noPayload, fmt.Errorf("recording the collected item: %w", err)
	}
	if _, err := p.acquisition.CompleteRun(ctx, tctx, acqapp.FinishRunCommand{
		RunId: collection.RunId, ExpectedVersion: item.Version,
	}); err != nil {
		return noEnvelope, noPayload, fmt.Errorf("completing the collection run: %w", err)
	}
	return p.relayCollection(ctx, tctx, collection.RunId, since)
}

// relayCollection is Acquisition's outbox relay for one collection run, done
// inline because the relay deployable (FN-EVT-01/FN-EVT-02) does not exist
// yet, and it follows the relay contract the store defines (DKP-13), as
// relayContent does for Content:
//
//  1. discover pending facts through the worker-only pending outbox index,
//     one day bucket and one fixed shard at a time, a bounded page at a time;
//  2. take only the admitted tenant's entries, and of those only this run's:
//     another tenant's facts are that tenant's relay's to send, and an earlier
//     run's undelivered facts are the reconciler's;
//  3. reload each row under the tenant its entry names, checked against the
//     admitted context, and deliver the message the commit rendered, with the
//     event id the commit derived, never one minted here;
//  4. mark the row dispatched, conditional on it still being pending.
//
// The raw item fact, EVT-ACQ-001, is delivered to the run's state, where the
// normalize stage hands it to Content's normalizer; the run-completed fact has
// no subscriber here and is dispatched to nobody, as a bus with no matching
// rule would drop it. Delivery is at least once: a delivery whose mark fails
// is found and sent again, with the same event id, and Content's inbox claim
// by that id makes the second one a recorded no-op.
//
// The stage carries one collected item. A second raw item fact of the same
// run is left pending rather than marked, because marking a fact nothing
// received would lose it.
func (p *platform) relayCollection(ctx context.Context, tctx sk.TenantContext, runId string, since time.Time) (events.Envelope, events.RawItemAcceptedV1, error) {
	var noEnvelope events.Envelope
	var noPayload events.RawItemAcceptedV1
	tenant, ok := tctx.TenantId()
	if !ok {
		return noEnvelope, noPayload, errors.New("a pipeline run is tenant-owned; this context names no tenant")
	}
	now := p.clock.Now()
	if since.IsZero() || since.After(now) {
		since = now
	}
	bucket, err := acqout.PendingOutboxBucket(since)
	if err != nil {
		return noEnvelope, noPayload, err
	}
	last, err := acqout.PendingOutboxBucket(now)
	if err != nil {
		return noEnvelope, noPayload, err
	}
	shards, err := acqout.PendingOutboxShards()
	if err != nil {
		return noEnvelope, noPayload, err
	}
	var envelope events.Envelope
	var collected events.RawItemAcceptedV1
	delivered := false
	for {
		for _, shard := range shards {
			after := ""
			for {
				page, err := p.acqStore.PendingOutbox(ctx, acqout.PendingPageRequest{Bucket: bucket, Shard: shard, After: after})
				if err != nil {
					return noEnvelope, noPayload, fmt.Errorf("reading the pending acquisition outbox: %w", err)
				}
				for _, fact := range page.Facts {
					if !fact.Tenant.Equal(tenant) || fact.Key.AggregateId() != runId {
						continue
					}
					if err := tctx.AssertTenant(fact.Tenant.String()); err != nil {
						return noEnvelope, noPayload, fmt.Errorf("a pending fact names a tenant the relay is not admitted to: %w", err)
					}
					msg, err := p.acqStore.LoadPending(ctx, tctx.Scope(), fact.Key)
					if errors.Is(err, acqout.ErrNotPending) {
						// Another relay sent it between the page and the reload.
						continue
					}
					if err != nil {
						return noEnvelope, noPayload, fmt.Errorf("reloading %s: %w", fact.EventId, err)
					}
					if msg.Envelope.EventType == events.RawItemAccepted {
						if delivered {
							continue
						}
						payload, err := events.DecodePayload[events.RawItemAcceptedV1](msg.Envelope)
						if err != nil {
							return noEnvelope, noPayload, fmt.Errorf("a collection fact carried a payload of another shape: %w", err)
						}
						envelope, collected, delivered = msg.Envelope, payload, true
					}
					err = p.acqStore.MarkDispatched(ctx, tctx.Scope(), fact.Key)
					if err != nil && !errors.Is(err, acqout.ErrNotPending) {
						return noEnvelope, noPayload, fmt.Errorf("marking %s dispatched: %w", fact.EventId, err)
					}
				}
				if page.NextCursor == "" {
					break
				}
				after = page.NextCursor
			}
		}
		if bucket == last {
			break
		}
		if bucket, err = bucket.Next(); err != nil {
			return noEnvelope, noPayload, err
		}
	}
	if !delivered {
		return noEnvelope, noPayload, errors.New("acquisition published no collection fact")
	}
	return envelope, collected, nil
}

// relayContent is Content's outbox relay, done inline because the relay
// deployable (FN-EVT-01/FN-EVT-02) does not exist yet, and it follows the
// relay contract the store defines:
//
//  1. discover pending facts through the worker-only pending outbox index,
//     one day bucket and one fixed shard at a time, a bounded page at a time;
//  2. take only the admitted tenant's entries: this relay acts for one run,
//     and another tenant's facts are that tenant's relay's to send;
//  3. reload each row under the tenant its entry names, which is checked
//     against the admitted context, and deliver the message the commit
//     rendered, never one re-mapped here;
//  4. mark the row dispatched, conditional on it still being pending.
//
// Normalization facts go to Duplicate resolution. A fact nothing here
// subscribes to is dispatched to nobody, as a bus with no matching rule
// would drop it. Delivery is at least once: a delivery whose mark fails is
// found and sent again, and the projection claims each fact by its eventId in
// the same transaction as its effect, so the second delivery is reported as
// already consumed, applies nothing, and is marked dispatched like the first.
//
// The horizon is the run's own: the day buckets from the first normalization
// attempt to now. Facts older than that belong to the reconciler that sweeps
// the index, which does not exist yet either.
func (p *platform) relayContent(ctx context.Context, tctx sk.TenantContext, since time.Time) error {
	tenant, ok := tctx.TenantId()
	if !ok {
		return errors.New("a pipeline run is tenant-owned; this context names no tenant")
	}
	now := p.clock.Now()
	if since.IsZero() || since.After(now) {
		since = now
	}
	bucket, err := cntout.PendingOutboxBucket(since)
	if err != nil {
		return err
	}
	last, err := cntout.PendingOutboxBucket(now)
	if err != nil {
		return err
	}
	shards, err := cntout.PendingOutboxShards()
	if err != nil {
		return err
	}
	for {
		for _, shard := range shards {
			if err := p.relayContentPartition(ctx, tctx, tenant, bucket, shard); err != nil {
				return err
			}
		}
		if bucket == last {
			return nil
		}
		if bucket, err = bucket.Next(); err != nil {
			return err
		}
	}
}

// relayContentPartition relays one tenant's entries of one index partition.
func (p *platform) relayContentPartition(ctx context.Context, tctx sk.TenantContext, tenant sk.TenantId, bucket keygrammar.TimeBucket, shard keygrammar.FixedBucket) error {
	after := ""
	for {
		page, err := p.contentRepo.PendingOutbox(ctx, cntout.PendingPageRequest{Bucket: bucket, Shard: shard, After: after})
		if err != nil {
			return fmt.Errorf("reading the pending content outbox: %w", err)
		}
		for _, fact := range page.Facts {
			if !fact.Tenant.Equal(tenant) {
				continue
			}
			if err := tctx.AssertTenant(fact.Tenant.String()); err != nil {
				return fmt.Errorf("a pending fact names a tenant the relay is not admitted to: %w", err)
			}
			if err := p.relayContentFact(ctx, tctx, fact); err != nil {
				return err
			}
		}
		if page.NextCursor == "" {
			return nil
		}
		after = page.NextCursor
	}
}

// relayContentFact reloads, delivers and marks one row.
func (p *platform) relayContentFact(ctx context.Context, tctx sk.TenantContext, fact cntout.PendingFact) error {
	msg, err := p.contentRepo.LoadPending(ctx, tctx.Scope(), fact.Key)
	if errors.Is(err, cntout.ErrNotPending) {
		// Another relay sent it between the page and the reload.
		return nil
	}
	if err != nil {
		return fmt.Errorf("reloading %s: %w", fact.EventId, err)
	}
	if msg.Envelope.EventType == events.ArticleNormalized {
		payload, err := events.DecodePayload[events.ArticleNormalizedV1](msg.Envelope)
		if err != nil {
			return fmt.Errorf("a normalization fact carried a payload of another shape: %w", err)
		}
		err = p.projector.Handle(ctx, tctx, msg.Envelope, payload)
		if err != nil && !errors.Is(err, dedapp.ErrAlreadyConsumed) {
			return fmt.Errorf("projecting %s: %w", payload.ArticleId, err)
		}
	}
	err = p.contentRepo.MarkDispatched(ctx, tctx.Scope(), fact.Key)
	if err != nil && !errors.Is(err, cntout.ErrNotPending) {
		return fmt.Errorf("marking %s dispatched: %w", fact.EventId, err)
	}
	return nil
}

// approve moves one article from DRAFT to APPROVED through the real use cases.
//
// Content records the admitted subject as the actor of both decisions and
// refuses a service principal, so this wiring cannot name anyone else.
func (p *platform) approve(
	ctx context.Context, tctx sk.TenantContext, articleId string,
) (cntapp.ArticleResult, error) {
	article, err := p.content.GetArticle(ctx, tctx, "", articleId)
	if err != nil {
		return cntapp.ArticleResult{}, fmt.Errorf("reading the article: %w", err)
	}
	submitted, err := p.content.SubmitForReview(ctx, tctx, cntapp.SubmitForReviewCommand{
		ArticleId: articleId, ExpectedVersion: article.Version,
	})
	if err != nil {
		return cntapp.ArticleResult{}, fmt.Errorf("submitting the article for review: %w", err)
	}
	// An approval names a cover asset the Media context has validated. Here
	// that is the development allowlist; in the target it is a call to Media.
	approved, err := p.content.Approve(ctx, tctx, cntapp.ApproveCommand{
		ArticleId: articleId, ExpectedVersion: submitted.Version,
		Revision: submitted.CurrentRevision, ContentHash: submitted.ContentHash,
		CoverAsset: p.coverAsset,
	})
	if err != nil {
		return cntapp.ArticleResult{}, fmt.Errorf("approving the article: %w", err)
	}
	return approved, nil
}

// --- ports with no adapter yet ---------------------------------------------------

// rawItemBodies stands in for the object store a collected body lives in.
//
// Content declares the RawItemBodies port and no outbound adapter implements
// it: object storage arrives with the Media and Documents storage work, and
// until then the only implementation was the one inside test/pipeline. This is
// that implementation, lifted so the worker composes. It is the piece here
// that most obviously belongs in internal/content/adapters/outbound rather
// than in a composition root.
//
// Unlike the test's version it is keyed by scope, so one tenant's collected
// bytes are not reachable under another's even though one map holds both.
type rawItemBodies struct {
	mu     sync.Mutex
	bodies map[rawItemBodyKey][]byte
}

func newRawItemBodies() *rawItemBodies {
	return &rawItemBodies{bodies: map[rawItemBodyKey][]byte{}}
}

// Put records the bytes a collection receipt refers to.
func (s *rawItemBodies) Put(scope sk.DataScope, rawItemId string, body []byte) error {
	key, err := bodyKeyFor(scope, rawItemId)
	if err != nil {
		return err
	}
	stored := make([]byte, len(body))
	copy(stored, body)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bodies[key] = stored
	return nil
}

// Fetch satisfies the RawItemBodies port.
func (s *rawItemBodies) Fetch(ctx context.Context, scope sk.DataScope, rawItemId string) ([]byte, error) {
	key, err := bodyKeyFor(scope, rawItemId)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	body, ok := s.bodies[key]
	if !ok {
		return nil, errors.New("pipeline-worker: no collected body is held for that raw item in this scope")
	}
	out := make([]byte, len(body))
	copy(out, body)
	return out, nil
}

// rawItemBodyKey addresses one collected body by scope and raw item id. The
// scope is part of the map key itself, so a read that forgot whose bytes it
// wanted cannot be written, and no storage-shaped string is spelled here: a
// table or object key is rendered by the adapter that owns the store
// (internal/platform/keygrammar, ADR-0003 clause 2), not by a composition
// root.
type rawItemBodyKey struct {
	scope     sk.DataScope
	rawItemId string
}

func bodyKeyFor(scope sk.DataScope, rawItemId string) (rawItemBodyKey, error) {
	if err := scope.Validate(); err != nil {
		return rawItemBodyKey{}, errors.New("pipeline-worker: a collected body is addressed within a scope")
	}
	if rawItemId == "" {
		return rawItemBodyKey{}, errors.New("pipeline-worker: a collected body is addressed by its raw item id")
	}
	return rawItemBodyKey{scope: scope, rawItemId: rawItemId}, nil
}

// articleTexts reads an article's text back out of Content for comparison.
//
// Duplicate resolution declares the ArticleTexts port and no outbound adapter
// implements it either; this is the same lift, and the same note applies. It
// goes through the use case rather than the repository, so the scope check
// applies to it like any other reader.
type articleTexts struct{ content *cntapp.Service }

// errRevisionNotCurrent is the answer when the text asked for belongs to a
// revision that is not the article's current one.
//
// Duplicate resolution keys a candidate by article and revision and
// fingerprints the text it is given, so text from another revision would be
// recorded under the wrong one. Content's read model exposes only the current
// revision, so there is no right text to return for any other: this refuses,
// and says why, rather than answering with the nearest thing it has. The
// projector wraps it with %w, so a consumer can tell a revision that moved on
// from text that could not be read at all.
var errRevisionNotCurrent = errors.New("pipeline-worker: the requested revision is not the article's current revision")

// Text satisfies the ArticleTexts port.
func (a *articleTexts) Text(
	ctx context.Context, scope sk.DataScope, articleId string, revision uint64,
) (headline, body, url string, err error) {
	tctx, err := sk.NewSystemTenantContext(sk.ServiceReconciler, scope)
	if err != nil {
		return "", "", "", err
	}
	view, err := a.content.GetArticle(ctx, tctx, "", articleId)
	if err != nil {
		return "", "", "", err
	}
	if view.CurrentRevision != revision {
		return "", "", "", fmt.Errorf("%w: asked for revision %d, the article is at revision %d",
			errRevisionNotCurrent, revision, view.CurrentRevision)
	}
	// The canonical URL is left absent: Content records no source URL on a
	// revision, and guessing one would merge two articles that were never
	// compared.
	return view.Headline, view.Body, "", nil
}

// stepBudgetFrom reads the step budget. Unset, it is the default. Set, it is a
// positive integer or a startup failure: a typo that quietly became the
// default would be the one permissive fallback in a config that refuses every
// other one.
func stepBudgetFrom(raw string) (int, error) {
	if raw == "" {
		return defaultStepBudget, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("PIPELINE_WORKER_STEP_BUDGET must be a positive integer, got %q", raw)
	}
	return v, nil
}
