// Package pipeline_test drives the whole editorial pipeline across four
// bounded contexts, through their real adapters and real integration events.
//
// Each context has its own tests and each proves its own rules. What none of
// them can prove is that the contexts compose: that a fact one publishes is a
// fact another can act on, that the identities line up, and that the tenant
// stays the same the whole way. That is what this is for, and it lives outside
// internal/ because it is the one position allowed to wire real adapters to
// real use cases.
//
// The pipeline is: a source is registered and collected from, the collected
// item becomes an article, the article is reviewed and approved, duplicate
// resolution sees it, and it goes into a newsletter issue that a person
// approves. No cloud credential is used and nothing leaves the process.
package pipeline_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"

	acqout "github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/adapters/outbound"
	acqapp "github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"

	cntin "github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/inbound"
	cntout "github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	cntapp "github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	cntdomain "github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"

	dedin "github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/adapters/inbound"
	dedout "github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/adapters/outbound"
	dedapp "github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"

	nwsout "github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/adapters/outbound"
	nwsapp "github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/application"
)

var at = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

// placement is the cell every store here commits in.
const placement = "eu-west-1a"

// coverRaw is a validated cover asset correlation. Approval requires one,
// because an approved article is one someone saw in full.
const coverRaw = "mca_7k3b8vn5htgpr61z2m9q4x"

func cntoutCover(fixture tenanttest.Fixture) (cntdomain.MediaCorrelationId, error) {
	return cntdomain.ParseMediaCorrelationId(coverRaw)
}

// platform is everything wired together, as a composition root would wire it.
type platform struct {
	acquisition *acqapp.Service
	acqStore    *acqout.Store

	content     *cntapp.Service
	contentRepo *cntout.MemoryArticleRepository
	normalizer  *cntin.RawItemNormalizer
	media       *cntout.StaticMediaGateway

	dedup     *dedapp.Service
	dedStore  *dedout.Store
	projector *dedin.ArticleProjector

	newsletter *nwsapp.Service

	objects *objectStore
	texts   *articleTexts
}

func wire(t *testing.T) *platform {
	t.Helper()
	clock := sk.NewFixedClock(at)
	ids := sk.NewSequentialIdGenerator()
	objects := &objectStore{bodies: map[string][]byte{}}

	cell, err := keygrammar.ParseCellId(placement)
	if err != nil {
		t.Fatalf("cell: %v", err)
	}

	acqStore, err := acqout.NewStore(cell)
	if err != nil {
		t.Fatalf("acquisition store: %v", err)
	}
	acqRefs, err := acqout.NewReferenceStore(cell)
	if err != nil {
		t.Fatalf("acquisition reference store: %v", err)
	}
	acquisition, err := acqapp.NewService(acqStore.Policies(), acqRefs.Definitions(), acqStore.Runs(), clock, ids)
	if err != nil {
		t.Fatalf("acquisition: %v", err)
	}

	contentRepo, err := cntout.NewMemoryArticleRepository(cell)
	if err != nil {
		t.Fatalf("content store: %v", err)
	}
	media := cntout.NewStaticMediaGateway()
	content, err := cntapp.NewService(contentRepo, media, clock, ids)
	if err != nil {
		t.Fatalf("content: %v", err)
	}
	normalizer, err := cntin.NewRawItemNormalizer(content, objects, "svc_content_normalizer")
	if err != nil {
		t.Fatalf("normalizer: %v", err)
	}

	dedStore, err := dedout.NewStore(cell)
	if err != nil {
		t.Fatalf("dedup store: %v", err)
	}
	texts := &articleTexts{service: content}
	dedup, err := dedapp.NewService(dedStore.Runs(), dedStore.Clusters(), dedStore.Proposals(), dedStore.Candidates(), clock, ids)
	if err != nil {
		t.Fatalf("dedup: %v", err)
	}
	projector, err := dedin.NewArticleProjector(dedStore.Candidates(), texts, clock)
	if err != nil {
		t.Fatalf("projector: %v", err)
	}

	nwsStore, err := nwsout.NewStore(cell)
	if err != nil {
		t.Fatalf("newsletter store: %v", err)
	}
	newsletter, err := nwsapp.NewService(nwsStore.Documents(), nwsStore.Bodies(), clock, ids)
	if err != nil {
		t.Fatalf("newsletter: %v", err)
	}

	return &platform{
		acquisition: acquisition, acqStore: acqStore,
		content: content, contentRepo: contentRepo, normalizer: normalizer, media: media,
		dedup: dedup, dedStore: dedStore, projector: projector,
		newsletter: newsletter, objects: objects, texts: texts,
	}
}

// The whole pipeline, end to end, for one tenant.
func TestAStoryTravelsFromSourceToNewsletter(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	plat := wire(t)

	// 1. A source is registered under promises this platform will keep.
	policy, err := plat.acquisition.RegisterPrivateSource(ctx, p.A.Context, registerCommand(p.A.Tenant.String()))
	if err != nil {
		t.Fatalf("RegisterPrivateSource: %v", err)
	}
	if _, err := plat.acquisition.Enable(ctx, p.A.Context, acqapp.PolicyStateCommand{
		SourcePolicyId: policy.SourcePolicyId, ExpectedVersion: policy.Version,
	}); err != nil {
		t.Fatalf("EnablePolicy: %v", err)
	}

	// 2. A bounded run collects two items: the same story from two addresses.
	run, err := plat.acquisition.StartRun(ctx, p.A.Context, acqapp.StartRunCommand{
		SourcePolicyId: policy.SourcePolicyId, BatchLimit: 10,
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	first := plat.collect(t, ctx, p.A.Context, run.RunId, run.Version, "raw_2m9q4x7k3b8vn5htgpr61z", "item-1",
		"Freight corridor opens to heavy vehicles",
		"The operator said the corridor between Lyon and Turin will open in March.")
	second := plat.collect(t, ctx, p.A.Context, run.RunId, first.Version, "raw_7h3k9m2q4x8vn5btgpr61z", "item-2",
		"Freight corridor opens to heavy vehicles",
		"The operator said the corridor between Lyon and Turin will open in March.")
	if _, err := plat.acquisition.CompleteRun(ctx, p.A.Context, acqapp.FinishRunCommand{
		RunId: run.RunId, ExpectedVersion: second.Version,
	}); err != nil {
		t.Fatalf("CompleteRun: %v", err)
	}

	// 3. Acquisition's facts reach Content. Delivery is at least once, so every
	//    fact is delivered twice here: the pipeline has to survive that.
	articles := plat.relayAcquisition(t, ctx, p.A, 2)
	if len(articles) != 2 {
		t.Fatalf("%d articles were normalized from 2 collected items", len(articles))
	}

	// 4. Content's facts reach Duplicate resolution, which sees two candidates.
	//    The relay marks what it delivered, so a second pass finds nothing.
	plat.relayContent(t, ctx, p.A, 2)
	plat.relayContent(t, ctx, p.A, 0)
	candidates, err := plat.dedStore.Candidates().Candidates(ctx, p.A.Scope, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 2 {
		t.Fatalf("dedup holds %d candidates, want 2", len(candidates))
	}

	// 5. A pass finds them to be one story, because their text is identical.
	result, err := plat.dedup.RunDedup(ctx, p.A.Context, dedapp.RunDedupCommand{})
	if err != nil {
		t.Fatalf("RunDedup: %v", err)
	}
	if result.ClusterCount != 1 || result.DuplicateCount != 1 {
		t.Fatalf("the pass decided %+v; the two copies of one story were not merged", result)
	}
	clusters, err := plat.dedup.ListClusters(ctx, p.A.Context, "", dedapp.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	primary := clusters.Items[0].PrimaryId

	// 6. The primary is reviewed and approved by a person.
	approved := plat.approve(t, ctx, p.A, primary)

	// 7. It goes into a newsletter that a person approves.
	issue, err := plat.newsletter.CreateNewsletter(ctx, p.A.Context, nwsapp.CreateNewsletterCommand{
		Title: "EV Weekly, issue 12",
		Body:  []byte("One story this week: the Lyon-Turin corridor."),
		Items: []nwsapp.ItemInput{{ArticleId: primary, Revision: approved.CurrentRevision}},
	})
	if err != nil {
		t.Fatalf("CreateNewsletter: %v", err)
	}
	sent, err := plat.newsletter.Approve(ctx, p.A.Context, nwsapp.ApproveCommand{
		NewsletterId: issue.Id, ExpectedVersion: issue.Version,
		VersionNumber: 1, ContentHash: issue.LatestHash,
		Items: []nwsapp.ItemInput{{ArticleId: primary, Revision: approved.CurrentRevision}},
	})
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if sent.ApprovedBy != p.A.Context.Subject() {
		t.Errorf("the issue was approved by %q", sent.ApprovedBy)
	}

	// The article the issue names is the one duplicate resolution chose, and it
	// still carries the raw item it was normalized from. That is the chain,
	// unbroken, from a source to a reader.
	article, err := plat.content.GetArticle(ctx, p.A.Context, "", primary)
	if err != nil {
		t.Fatal(err)
	}
	if article.State != "APPROVED" {
		t.Errorf("the article in the issue is %s", article.State)
	}
	if !recordsItsOrigin(t, ctx, plat, p.A, primary) {
		t.Error("the article in the issue does not record where it came from")
	}
}

// TestTenantIsolationAFactNeverCrossesIntoAnotherTenant hands tenant B the same
// facts under its own admitted context and checks nothing of A's is reachable,
// then hands tenant A a fact addressed to B and checks it is refused.
func TestTenantIsolationAFactNeverCrossesIntoAnotherTenant(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	plat := wire(t)

	policy, err := plat.acquisition.RegisterPrivateSource(ctx, p.A.Context, registerCommand(p.A.Tenant.String()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plat.acquisition.Enable(ctx, p.A.Context, acqapp.PolicyStateCommand{
		SourcePolicyId: policy.SourcePolicyId, ExpectedVersion: policy.Version,
	}); err != nil {
		t.Fatal(err)
	}
	run, err := plat.acquisition.StartRun(ctx, p.A.Context, acqapp.StartRunCommand{
		SourcePolicyId: policy.SourcePolicyId, BatchLimit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	item := plat.collect(t, ctx, p.A.Context, run.RunId, run.Version, "raw_2m9q4x7k3b8vn5htgpr61z", "item-1",
		"Corridor opens", "The corridor opens in March.")
	if _, err := plat.acquisition.CompleteRun(ctx, p.A.Context, acqapp.FinishRunCommand{
		RunId: run.RunId, ExpectedVersion: item.Version,
	}); err != nil {
		t.Fatal(err)
	}

	var accepted *events.Envelope
	var payload events.RawItemAcceptedV1
	for _, pending := range plat.pendingAcquisitionFacts(t, ctx, p.A) {
		if pending.message.Envelope.EventType != events.RawItemAccepted {
			continue
		}
		envelope := pending.message.Envelope
		accepted, payload = &envelope, pending.payload(t)
	}
	if accepted == nil {
		t.Fatal("acquisition published no collection fact")
	}
	// Tenant B's pending facts hold nothing of tenant A's: the relay for B
	// reads the same cell index and finds no entry of A's to send.
	if others := plat.pendingAcquisitionFacts(t, ctx, p.B); len(others) != 0 {
		t.Fatalf("tenant B's relay found %d facts it never produced", len(others))
	}
	if accepted.Scope.TenantId != p.A.Tenant.String() {
		t.Fatalf("the fact names tenant %s", accepted.Scope.TenantId)
	}

	// Tenant B's handler is given tenant A's fact. The handler takes its scope
	// from the admitted context and checks the fact against it, so this is a
	// refusal rather than a write into B.
	if _, err := plat.normalizer.Handle(ctx, p.B.Context, *accepted, payload); err == nil {
		t.Fatal("tenant A's collection fact was normalized into tenant B")
	}
	page, err := plat.content.ListByState(ctx, p.B.Context, "", "DRAFT", cntapp.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 0 {
		t.Fatalf("tenant B holds %d articles from tenant A's fact", len(page.Items))
	}

	// The same fact through tenant A's own handler lands.
	if _, err := plat.normalizer.Handle(ctx, p.A.Context, *accepted, payload); err != nil {
		t.Fatalf("tenant A could not normalize its own fact: %v", err)
	}
}

// Delivery is at least once. Normalizing the same collected item repeatedly
// must produce one article, or a tenant sees the same story three times.
func TestRedeliveryOfOneCollectedItemProducesOneArticle(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	plat := wire(t)

	envelope, payload := plat.collectOne(t, ctx, p.A)
	var ids []string
	for i := 0; i < 3; i++ {
		article, err := plat.normalizer.Handle(ctx, p.A.Context, envelope, payload)
		if err != nil {
			t.Fatalf("delivery %d: %v", i+1, err)
		}
		ids = append(ids, article.ArticleId)
	}
	if ids[0] != ids[1] || ids[1] != ids[2] {
		t.Fatalf("three deliveries produced three articles: %v", ids)
	}
	page, err := plat.content.ListByState(ctx, p.A.Context, "", "DRAFT", cntapp.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("three deliveries left %d articles", len(page.Items))
	}
	// The message was claimed once, with the article it produced; the two
	// redeliveries were recorded no-ops that wrote nothing (ADR-0004 clause 6).
	claims := 0
	for _, row := range plat.contentRepo.Rows() {
		if strings.Contains(row, "#INBOX#") {
			claims++
		}
	}
	if claims != 1 {
		t.Fatalf("three deliveries of one message left %d inbox claims", claims)
	}
}

// A collected item whose bytes do not match the hash the receipt recorded is
// refused. The receipt is evidence only because the hash was taken at the
// moment of reading; normalizing anything else would make the article's origin
// a claim nobody checked.
func TestASubstitutedCollectedItemIsRefused(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	plat := wire(t)

	envelope, payload := plat.collectOne(t, ctx, p.A)
	plat.objects.bodies[payload.RawItemId] = []byte(`{"headline":"Something else","body":"Not what was collected.","locale":"en"}`)

	if _, err := plat.normalizer.Handle(ctx, p.A.Context, envelope, payload); !errors.Is(err, cntin.ErrUntrustedBody) {
		t.Fatalf("a substituted body was normalized: %v", err)
	}
}

// --- helpers -------------------------------------------------------------------

func registerCommand(tenant string) acqapp.RegisterPrivateSourceCommand {
	return acqapp.RegisterPrivateSourceCommand{
		AssertedTenant: tenant,
		Key:            "ev-freight-wire",
		Method:         "feed",
		Endpoint:       "https://feeds.example.com/ev-freight.xml",
		SourceType:     "official",
		Compliance: acqapp.ComplianceInput{
			FetchIntervalSeconds: 300,
			RequestsPerHour:      12,
			UserAgent:            "daily-ev-news/1.0 (+https://example.com/bot; bot@example.com)",
		},
	}
}

// collect records one item against a run and stores its body where the content
// normalizer will look for it.
func (p *platform) collect(t *testing.T, ctx context.Context, tctx sk.TenantContext, runId string, expected uint64, rawItemId, sourceItemId, headline, body string) acqapp.RunResult {
	t.Helper()
	raw, err := json.Marshal(cntin.RawItem{Headline: headline, Body: body, Locale: "en"})
	if err != nil {
		t.Fatal(err)
	}
	p.objects.bodies[rawItemId] = raw

	out, err := p.acquisition.RecordItem(ctx, tctx, acqapp.RecordItemCommand{
		RunId: runId, ExpectedVersion: expected, RawItemId: rawItemId, SourceItemId: sourceItemId,
		ContentHash: sk.ContentHashOf(raw).String(), ObjectClass: "raw-item", FetchedAt: at,
	})
	if err != nil {
		t.Fatalf("RecordItem %s: %v", sourceItemId, err)
	}
	return out
}

// collectOne runs a minimal collection and returns the fact it published, as
// the commit rendered it, without dispatching it.
func (p *platform) collectOne(t *testing.T, ctx context.Context, fixture tenanttest.Fixture) (events.Envelope, events.RawItemAcceptedV1) {
	t.Helper()
	policy, err := p.acquisition.RegisterPrivateSource(ctx, fixture.Context, registerCommand(fixture.Tenant.String()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.acquisition.Enable(ctx, fixture.Context, acqapp.PolicyStateCommand{
		SourcePolicyId: policy.SourcePolicyId, ExpectedVersion: policy.Version,
	}); err != nil {
		t.Fatal(err)
	}
	run, err := p.acquisition.StartRun(ctx, fixture.Context, acqapp.StartRunCommand{
		SourcePolicyId: policy.SourcePolicyId, BatchLimit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	p.collect(t, ctx, fixture.Context, run.RunId, run.Version, "raw_2m9q4x7k3b8vn5htgpr61z", "item-1",
		"Corridor opens", "The corridor opens in March.")

	for _, pending := range p.pendingAcquisitionFacts(t, ctx, fixture) {
		if pending.message.Envelope.EventType == events.RawItemAccepted {
			return pending.message.Envelope, pending.payload(t)
		}
	}
	t.Fatal("no collection fact was published")
	return events.Envelope{}, events.RawItemAcceptedV1{}
}

// pendingAcquisitionFact is one of a tenant's pending acquisition facts,
// reloaded under the tenant its index entry names.
type pendingAcquisitionFact struct {
	fact    acqout.PendingFact
	message acqout.OutboxMessage
}

func (f pendingAcquisitionFact) payload(t *testing.T) events.RawItemAcceptedV1 {
	t.Helper()
	payload, err := events.DecodePayload[events.RawItemAcceptedV1](f.message.Envelope)
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

// pendingAcquisitionFacts is the discovery half of the relay contract, as
// FN-EVT-01/02 will do it: read the worker-only pending index for the test
// clock's day, keep this tenant's entries, and reload each row under the
// tenant it names. It dispatches nothing.
func (p *platform) pendingAcquisitionFacts(t *testing.T, ctx context.Context, fixture tenanttest.Fixture) []pendingAcquisitionFact {
	t.Helper()
	bucket, err := acqout.PendingOutboxBucket(at)
	if err != nil {
		t.Fatal(err)
	}
	shards, err := acqout.PendingOutboxShards()
	if err != nil {
		t.Fatal(err)
	}
	var out []pendingAcquisitionFact
	for _, shard := range shards {
		after := ""
		for {
			page, err := p.acqStore.PendingOutbox(ctx, acqout.PendingPageRequest{Bucket: bucket, Shard: shard, After: after})
			if err != nil {
				t.Fatal(err)
			}
			for _, fact := range page.Facts {
				if !fact.Tenant.Equal(fixture.Tenant) {
					continue
				}
				msg, err := p.acqStore.LoadPending(ctx, fact.Scope(), fact.Key)
				if err != nil {
					t.Fatalf("reloading %s: %v", fact.EventId, err)
				}
				out = append(out, pendingAcquisitionFact{fact: fact, message: msg})
			}
			if page.NextCursor == "" {
				break
			}
			after = page.NextCursor
		}
	}
	return out
}

// relayAcquisition is Acquisition's outbox relay, standing in for the
// deployable that does not exist yet, and it follows the relay contract:
// discover, reload, deliver the message the commit rendered, then mark the row
// dispatched. It delivers every raw item fact twice on purpose, each time
// reloaded from the row, so the redelivery carries the same event id, the one
// the row derives (EventIdFor): Content's inbox claims by it, so the second
// delivery is a recorded no-op rather than a second message.
func (p *platform) relayAcquisition(t *testing.T, ctx context.Context, fixture tenanttest.Fixture, want int) []string {
	t.Helper()
	seen := map[string]struct{}{}
	for _, pending := range p.pendingAcquisitionFacts(t, ctx, fixture) {
		derived, err := acqout.EventIdFor(pending.fact.Key)
		if err != nil {
			t.Fatal(err)
		}
		if pending.message.Envelope.EventId != derived {
			t.Fatalf("fact %s carries event id %s, not the one its row derives", pending.fact.EventId, pending.message.Envelope.EventId)
		}
		if pending.message.Envelope.EventType == events.RawItemAccepted {
			for delivery := 0; delivery < 2; delivery++ {
				msg, err := p.acqStore.LoadPending(ctx, pending.fact.Scope(), pending.fact.Key)
				if err != nil {
					t.Fatalf("reloading %s (delivery %d): %v", pending.fact.EventId, delivery+1, err)
				}
				if msg.Envelope.EventId != derived {
					t.Fatalf("a redelivery of %s carries event id %s", derived, msg.Envelope.EventId)
				}
				payload := pendingAcquisitionFact{message: msg}.payload(t)
				article, err := p.normalizer.Handle(ctx, fixture.Context, msg.Envelope, payload)
				if err != nil {
					t.Fatalf("normalizing %s (delivery %d): %v", payload.RawItemId, delivery+1, err)
				}
				seen[article.ArticleId] = struct{}{}
			}
		}
		if err := p.acqStore.MarkDispatched(ctx, pending.fact.Scope(), pending.fact.Key); err != nil {
			t.Fatalf("marking %s dispatched: %v", pending.fact.EventId, err)
		}
	}
	if left := p.pendingAcquisitionFacts(t, ctx, fixture); len(left) != 0 {
		t.Fatalf("the relay left %d acquisition facts pending", len(left))
	}
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	if len(out) != want {
		t.Fatalf("the relay produced %d articles, want %d", len(out), want)
	}
	return out
}

// relayContent is Content's outbox relay, standing in for FN-EVT-01/02, and
// it follows the relay contract: discover through the worker-only pending
// index, take only this tenant's entries, reload each row under the tenant
// its entry names, deliver the message the commit rendered, then mark the row
// dispatched. Normalization facts go to Duplicate resolution, twice each on
// purpose: the first delivery is applied and claimed by its eventId, the
// second is reported as already consumed and applies nothing. A fact nobody
// here subscribes to is dispatched to nobody, as a bus
// with no matching rule would. It checks how many normalization facts it
// delivered.
func (p *platform) relayContent(t *testing.T, ctx context.Context, fixture tenanttest.Fixture, want int) {
	t.Helper()
	bucket, err := cntout.PendingOutboxBucket(at)
	if err != nil {
		t.Fatal(err)
	}
	shards, err := cntout.PendingOutboxShards()
	if err != nil {
		t.Fatal(err)
	}
	delivered := 0
	for _, shard := range shards {
		after := ""
		for {
			page, err := p.contentRepo.PendingOutbox(ctx, cntout.PendingPageRequest{Bucket: bucket, Shard: shard, After: after})
			if err != nil {
				t.Fatal(err)
			}
			for _, fact := range page.Facts {
				if !fact.Tenant.Equal(fixture.Tenant) {
					continue
				}
				msg, err := p.contentRepo.LoadPending(ctx, fact.Scope(), fact.Key)
				if err != nil {
					t.Fatalf("reloading %s: %v", fact.EventId, err)
				}
				if msg.Envelope.EventType == events.ArticleNormalized {
					payload, err := events.DecodePayload[events.ArticleNormalizedV1](msg.Envelope)
					if err != nil {
						t.Fatal(err)
					}
					if err := p.projector.Handle(ctx, fixture.Context, msg.Envelope, payload); err != nil {
						t.Fatalf("projecting %s: %v", payload.ArticleId, err)
					}
					if err := p.projector.Handle(ctx, fixture.Context, msg.Envelope, payload); !errors.Is(err, dedapp.ErrAlreadyConsumed) {
						t.Fatalf("the redelivery of %s = %v, want ErrAlreadyConsumed", payload.ArticleId, err)
					}
					delivered++
				}
				if err := p.contentRepo.MarkDispatched(ctx, fact.Scope(), fact.Key); err != nil {
					t.Fatalf("marking %s dispatched: %v", fact.EventId, err)
				}
			}
			if page.NextCursor == "" {
				break
			}
			after = page.NextCursor
		}
	}
	if delivered != want {
		t.Fatalf("content published %d normalization facts, want %d", delivered, want)
	}
}

// approve moves one article from DRAFT to APPROVED through the real use cases.
func (p *platform) approve(t *testing.T, ctx context.Context, fixture tenanttest.Fixture, articleId string) cntapp.ArticleResult {
	t.Helper()
	article, err := p.content.GetArticle(ctx, fixture.Context, "", articleId)
	if err != nil {
		t.Fatal(err)
	}
	submitted, err := p.content.SubmitForReview(ctx, fixture.Context, cntapp.SubmitForReviewCommand{
		ArticleId: articleId, ExpectedVersion: article.Version,
	})
	if err != nil {
		t.Fatalf("SubmitForReview: %v", err)
	}
	// An approval names a cover asset the Media context has validated. Here
	// that validation is seeded directly; in production it is a call.
	cover, err := cntoutCover(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.media.Validate(fixture.Scope, cover); err != nil {
		t.Fatal(err)
	}
	approved, err := p.content.Approve(ctx, fixture.Context, cntapp.ApproveCommand{
		ArticleId: articleId, ExpectedVersion: submitted.Version,
		Revision: submitted.CurrentRevision, ContentHash: submitted.ContentHash,
		CoverAsset: coverRaw,
	})
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	return approved
}

// recordsItsOrigin asks the store whether the article still carries the raw
// item it was normalized from, which is the end of the chain this test
// follows: the drafting row its commit wrote names the origin, whether or not
// the relay has dispatched it since.
func recordsItsOrigin(t *testing.T, ctx context.Context, plat *platform, fixture tenanttest.Fixture, articleId string) bool {
	t.Helper()
	id, err := cntdomain.ParseArticleId(articleId)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := plat.contentRepo.OutboxOf(ctx, fixture.Scope, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.EventName != cntdomain.EventArticleDrafted || row.Message == "" {
			continue
		}
		envelope, err := events.Decode([]byte(row.Message))
		if err != nil {
			t.Fatal(err)
		}
		payload, err := events.DecodePayload[events.ArticleNormalizedV1](envelope)
		if err != nil {
			t.Fatal(err)
		}
		if payload.ArticleId == articleId && payload.RawItemId != "" && payload.SourceHash != "" {
			return true
		}
	}
	return false
}

// objectStore stands in for the bucket a collected body lives in.
type objectStore struct{ bodies map[string][]byte }

func (o *objectStore) Fetch(ctx context.Context, scope sk.DataScope, rawItemId string) ([]byte, error) {
	body, ok := o.bodies[rawItemId]
	if !ok {
		return nil, errors.New("no such raw item")
	}
	return body, nil
}

// articleTexts reads an article's text back out of Content for comparison. It
// goes through the use case rather than the repository, so the scope check
// applies to it like any other reader.
type articleTexts struct{ service *cntapp.Service }

func (a *articleTexts) Text(ctx context.Context, scope sk.DataScope, articleId string, revision uint64) (string, string, string, error) {
	tctx, err := sk.NewSystemTenantContext(sk.ServiceReconciler, scope)
	if err != nil {
		return "", "", "", err
	}
	view, err := a.service.GetArticle(ctx, tctx, "", articleId)
	if err != nil {
		return "", "", "", err
	}
	return view.Headline, view.Body, "", nil
}
