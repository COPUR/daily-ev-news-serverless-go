package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	acqout "github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/adapters/outbound"
	acqdom "github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	cntin "github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/inbound"
	cntout "github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	cntapp "github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	dedin "github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/adapters/inbound"
	dedout "github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/adapters/outbound"
	dedapp "github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The Relay stage is the harness's stand-in for the outbox relay deployables
// (FN-EVT-01 and FN-EVT-02), which do not exist yet. Without it the console's
// contexts are islands: a collected item never becomes a draft, and a
// normalized article never reaches the candidate pool a dedup pass compares.
// With it, the console runs the business story end to end on a laptop, which
// is what ADR-0033 decision 4 and P-32 ask of the harness.
//
// It is harness-only and says so on its page: no BOM row serves it, and it is
// not a route of any context. A relay is a worker, not an API, and the only
// thing the console adds is a button where a schedule would be. What it does
// when pressed is the relay contract the stores define (DKP-10, DKP-13), as
// cmd/pipeline-worker and test/pipeline run it inline:
//
//  1. discover pending facts through the worker-only pending outbox index of
//     each producing context, one day bucket and one fixed shard at a time, a
//     bounded page at a time;
//  2. take only the admitted tenant's entries — another tenant's facts are
//     that tenant's relay's to send, and are not read here;
//  3. reload each row under the tenant its entry names, checked against the
//     admitted context, and deliver the message the commit rendered, with the
//     event id the commit derived, never one minted here;
//  4. mark the row dispatched, conditional on it still being pending.
//
// Delivery is at least once with idempotent effects: a redelivered fact is
// reported by the consumer's inbox claim as already consumed and applies
// nothing, and a fact whose delivery was refused is left pending, with the
// refusal in its receipt, so the next press finds it again. The page is the
// only place that says what happened: the console keeps a bounded memory of
// receipts per tenant, gone when the process ends.
//
// The tenant context the relay acts under is derived exactly as a route
// derives it — the verified principal behind the console's verifier, the
// operator's chosen tenant as an assertion, and Tenant Management's answer for
// Content — so an operator who is not admitted is refused here with the same
// status and code every route gives. In the target the relay is a system
// principal; here the operator's own grants apply, which is why a reader's
// press leaves every fact pending with Content's refusal on it.

// relayNormalizerId is the identity normalization is recorded under: a
// service, never a person, because nobody wrote the article (P-23). It is the
// identity cmd/pipeline-worker and test/pipeline record.
const relayNormalizerId = "svc_content_normalizer"

// relayReceiptLimit bounds the console's memory of deliveries per tenant.
const relayReceiptLimit = 200

// The two hops, named as the page names them.
const (
	hopNormalize = "Acquisition → Content"
	hopProject   = "Content → Duplicate resolution"
)

type relayStage struct {
	admission httpauth.AdmissionSource
	clock     sk.Clock
	log       *slog.Logger

	acquisition *acqout.Store
	content     *cntout.MemoryArticleRepository
	normalizer  *cntin.RawItemNormalizer
	projector   *dedin.ArticleProjector

	// since is the relay's horizon: the first day bucket a pending fact can
	// be in is the one this process started in, because every store it reads
	// is in memory and began empty with it.
	since time.Time

	// receipts is what each press delivered, by tenant, newest first. It is
	// written only from a delivery made under a context admitted to that
	// tenant and shown only to an operator admitted to it on this request.
	mu       sync.Mutex
	receipts map[string][]relayReceipt
}

// relayReceipt is one fact the relay handled and what became of it.
type relayReceipt struct {
	At         time.Time
	Hop        string
	EventType  string
	EventId    string
	Subject    string
	Outcome    string
	Dispatched bool
}

// newRelayStage wires Content's normalizer and Duplicate resolution's
// projector over the same stores and use cases the Acquire, Review and
// Deduplicate stages serve, the way cmd/pipeline-worker composes them.
func newRelayStage(
	admission httpauth.AdmissionSource, clock sk.Clock, log *slog.Logger,
	acquisition *acqout.Store, rawItems *acqout.FileRawItemStore,
	content *cntout.MemoryArticleRepository, editorial *cntapp.Service,
	dedup *dedout.Store,
) (*relayStage, error) {
	switch {
	case admission == nil, clock == nil, log == nil:
		return nil, errors.New("localconsole: the relay needs an admission source, a clock and a logger")
	case acquisition == nil, rawItems == nil:
		return nil, errors.New("localconsole: the relay reads Acquisition's outbox and its raw item store")
	case content == nil, editorial == nil:
		return nil, errors.New("localconsole: the relay reads Content's outbox and delivers into its editorial service")
	case dedup == nil:
		return nil, errors.New("localconsole: the relay delivers into Duplicate resolution's candidate pool")
	}
	normalizer, err := cntin.NewRawItemNormalizer(editorial, rawItemBodies{store: rawItems}, relayNormalizerId)
	if err != nil {
		return nil, err
	}
	projector, err := dedin.NewArticleProjector(dedup.Candidates(), &articleTexts{content: editorial}, clock)
	if err != nil {
		return nil, err
	}
	return &relayStage{
		admission: admission, clock: clock, log: log,
		acquisition: acquisition, content: content, normalizer: normalizer, projector: projector,
		since: clock.Now(), receipts: map[string][]relayReceipt{},
	}, nil
}

func (s *relayStage) Slug() string      { return "relay" }
func (s *relayStage) Name() string      { return "Relay" }
func (s *relayStage) Templates() string { return relayTemplates }
func (s *relayStage) Summary() string {
	return "Outbox relay, harness only: delivers the facts Acquisition committed to Content's normalizer, and the facts Content committed to Duplicate resolution's projector, at least once with idempotent effects, under the operator's admitted tenant. In the target FN-EVT-01 and FN-EVT-02 do this on a schedule; here a button does."
}

// Mount attaches nothing: a relay has no route in any context. It is a
// worker, and the console drives it from a page where the target has a
// schedule.
func (s *relayStage) Mount(*http.ServeMux) {}

// Pages sit behind the console's verifier, as the /v1 routes do, because the
// relay derives its tenant context from the verified principal the way a
// route would: there is no route for it to call.
func (s *relayStage) Pages(mux *http.ServeMux, c *Console) {
	mux.Handle("GET /relay", c.authenticate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.show(w, r, c) })))
	mux.Handle("POST /relay/deliver", c.authenticate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.deliver(w, r, c) })))
}

func (s *relayStage) view() *stageView {
	return &stageView{Slug: s.Slug(), Name: s.Name(), Summary: s.Summary(), Current: true}
}

// --- the page ---------------------------------------------------------------------

type relayHopView struct {
	Name       string
	Subscriber string
	Pending    int
}

type relayData struct {
	Tenant   string
	Since    time.Time
	Hops     []relayHopView
	Receipts []relayReceipt
	Notice   string
}

// admit derives the tenant context the relay acts under, exactly as a route
// does: the verified principal from the request, the operator's chosen
// tenant as an assertion, and Tenant Management's answer for Content. A
// refusal is rendered with the status and code a route would have answered.
func (s *relayStage) admit(w http.ResponseWriter, r *http.Request, c *Console) (sk.TenantContext, bool) {
	tenant := c.operators.tenant(r)
	if tenant == "" {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return sk.TenantContext{}, false
	}
	tctx, refusal := httpauth.TenantContextFor(r, httpauth.RequestContextPrincipals{}, s.admission, s.clock, admissionStaleness, tenant)
	if refusal != nil {
		c.refused(w, r, s, reply{Status: refusal.Status, Code: refusal.Code, Message: refusal.Message}, "/relay")
		return sk.TenantContext{}, false
	}
	return tctx, true
}

func (s *relayStage) show(w http.ResponseWriter, r *http.Request, c *Console) {
	tctx, ok := s.admit(w, r, c)
	if !ok {
		return
	}
	tenant, _ := tctx.TenantId()
	pendingCollection, err := s.countAcquisition(r.Context(), tenant)
	if err == nil {
		var pendingNormalization int
		pendingNormalization, err = s.countContent(r.Context(), tenant)
		if err == nil {
			data := relayData{
				Tenant: tenant.String(), Since: s.since,
				Hops: []relayHopView{
					{Name: hopNormalize, Subscriber: events.RawItemAccepted + " → Content's raw item normalizer; any other fact → nobody", Pending: pendingCollection},
					{Name: hopProject, Subscriber: events.ArticleNormalized + " → Duplicate resolution's article projector; any other fact → nobody", Pending: pendingNormalization},
				},
				Receipts: s.receiptsFor(tenant), Notice: relayNotice(r),
			}
			c.render(w, r, http.StatusOK, "relay", page{Title: "Relay", Stage: s.view(), Data: data})
			return
		}
	}
	s.log.Error("localconsole: relay: reading the pending indexes", slog.String("error", err.Error()))
	c.refused(w, r, s, reply{Status: http.StatusInternalServerError, Code: "internal_error", Message: "the pending outbox indexes could not be read"}, "/")
}

func (s *relayStage) deliver(w http.ResponseWriter, r *http.Request, c *Console) {
	tctx, ok := s.admit(w, r, c)
	if !ok {
		return
	}
	// A press is remembered like a command, because what it delivers makes
	// records — a normalized article, a candidate — that a replay has to make
	// again, under the identities the first press was given. It is remembered
	// even when it stopped part-way: what it delivered before stopping was
	// committed, one fact at a time, and a replay has to deliver it again.
	tenant, _ := tctx.TenantId()
	var delivered int
	var failure error
	c.journaled(r, journalEntry{Kind: entryRelay, Tenant: tenant.String()}, func() reply {
		delivered, failure = s.relay(r.Context(), tctx)
		return reply{Status: http.StatusOK}
	})
	if failure != nil {
		s.log.Error("localconsole: relay: delivering", slog.String("error", failure.Error()))
		c.refused(w, r, s, reply{Status: http.StatusInternalServerError, Code: "internal_error", Message: "the relay stopped: " + failure.Error()}, "/relay")
		return
	}
	http.Redirect(w, r, "/relay?ok=delivered&n="+strconv.Itoa(delivered), http.StatusSeeOther)
}

// extendHorizon moves the relay's first day bucket back to since, for a
// replay whose facts are stamped with the instants their commands were first
// sent, before this process started.
func (s *relayStage) extendHorizon(since time.Time) {
	if since.Before(s.since) {
		s.since = since
	}
}

// replayPress presses the relay for a tenant during a journal replay. The
// tenant context is derived exactly as a press from the page derives it —
// the verified principal behind the console's verifier, the tenant as an
// assertion, Tenant Management's answer for Content — because a replay is a
// press, not a shortcut past admission.
func (s *relayStage) replayPress(c *Console, credential, tenant string) reply {
	var out reply
	reached := false
	press := c.authenticate(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		reached = true
		tctx, refusal := httpauth.TenantContextFor(r, httpauth.RequestContextPrincipals{}, s.admission, s.clock, admissionStaleness, tenant)
		if refusal != nil {
			out = reply{Status: refusal.Status, Code: refusal.Code, Message: refusal.Message}
			return
		}
		if _, err := s.relay(r.Context(), tctx); err != nil {
			out = reply{Status: http.StatusInternalServerError, Code: "internal_error", Message: "the relay stopped: " + err.Error()}
			return
		}
		out = reply{Status: http.StatusOK}
	}))
	req := httptest.NewRequest(http.MethodPost, "/relay/deliver", nil)
	req.Header.Set("Authorization", credential)
	rec := httptest.NewRecorder()
	press.ServeHTTP(rec, req)
	if !reached {
		// The verifier answered before the press ran: its refusal is the
		// answer, as it would be for a press from the page.
		return replyFrom(rec)
	}
	return out
}

// relayNotice is the operator's words for what the last press did.
func relayNotice(r *http.Request) string {
	if r.URL.Query().Get("ok") != "delivered" {
		return ""
	}
	n, _ := strconv.Atoi(r.URL.Query().Get("n"))
	return fmt.Sprintf("Dispatched %d fact(s). Each receipt below says where its fact went; a fact left pending stays counted above until it is delivered.", n)
}

// --- the relay --------------------------------------------------------------------

// relay runs both hops in pipeline order, so a collection delivered to
// Content in this press is projected to Duplicate resolution in the same one.
func (s *relayStage) relay(ctx context.Context, tctx sk.TenantContext) (int, error) {
	n, err := s.relayAcquisition(ctx, tctx)
	if err != nil {
		return n, err
	}
	m, err := s.relayContent(ctx, tctx)
	return n + m, err
}

// relayAcquisition delivers Acquisition's pending facts: EVT-ACQ-001 to
// Content's normalizer, anything else to nobody.
func (s *relayStage) relayAcquisition(ctx context.Context, tctx sk.TenantContext) (int, error) {
	tenant, ok := tctx.TenantId()
	if !ok {
		return 0, errors.New("the relay acts for one tenant; this context names none")
	}
	dispatched := 0
	err := s.walkAcquisition(ctx, tenant, func(fact acqout.PendingFact) error {
		if err := tctx.AssertTenant(fact.Tenant.String()); err != nil {
			return fmt.Errorf("a pending fact names a tenant the relay is not admitted to: %w", err)
		}
		msg, err := s.acquisition.LoadPending(ctx, tctx.Scope(), fact.Key)
		if errors.Is(err, acqout.ErrNotPending) {
			// Sent between the page and the reload.
			return nil
		}
		if err != nil {
			return fmt.Errorf("reloading %s: %w", fact.EventId, err)
		}
		receipt := relayReceipt{At: s.clock.Now(), Hop: hopNormalize, EventType: msg.Envelope.EventType, EventId: fact.EventId, Subject: fact.Key.AggregateId()}
		if msg.Envelope.EventType == events.RawItemAccepted {
			payload, err := events.DecodePayload[events.RawItemAcceptedV1](msg.Envelope)
			if err != nil {
				receipt.Outcome = "left pending: the payload is not EVT-ACQ-001's shape: " + err.Error()
				s.remember(tenant, receipt)
				return nil
			}
			receipt.Subject = payload.RawItemId
			article, err := s.normalizer.Handle(ctx, tctx, msg.Envelope, payload)
			switch {
			case err == nil:
				receipt.Outcome = "normalized into article " + article.ArticleId + " (" + article.State + ")"
			case errors.Is(err, cntapp.ErrAlreadyConsumed):
				receipt.Outcome = "already consumed: a redelivery, recorded as a no-op"
			default:
				receipt.Outcome = "left pending: Content refused it: " + err.Error()
				s.remember(tenant, receipt)
				return nil
			}
		} else {
			receipt.Outcome = "dispatched to nobody: no subscriber in this harness"
		}
		if err := s.acquisition.MarkDispatched(ctx, tctx.Scope(), fact.Key); err != nil && !errors.Is(err, acqout.ErrNotPending) {
			return fmt.Errorf("marking %s dispatched: %w", fact.EventId, err)
		}
		receipt.Dispatched = true
		dispatched++
		s.remember(tenant, receipt)
		return nil
	})
	return dispatched, err
}

// relayContent delivers Content's pending facts: EVT-CNT-001 to Duplicate
// resolution's projector, anything else to nobody.
func (s *relayStage) relayContent(ctx context.Context, tctx sk.TenantContext) (int, error) {
	tenant, ok := tctx.TenantId()
	if !ok {
		return 0, errors.New("the relay acts for one tenant; this context names none")
	}
	dispatched := 0
	err := s.walkContent(ctx, tenant, func(fact cntout.PendingFact) error {
		if err := tctx.AssertTenant(fact.Tenant.String()); err != nil {
			return fmt.Errorf("a pending fact names a tenant the relay is not admitted to: %w", err)
		}
		msg, err := s.content.LoadPending(ctx, tctx.Scope(), fact.Key)
		if errors.Is(err, cntout.ErrNotPending) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("reloading %s: %w", fact.EventId, err)
		}
		receipt := relayReceipt{At: s.clock.Now(), Hop: hopProject, EventType: msg.Envelope.EventType, EventId: fact.EventId, Subject: fact.Key.ArticleId().String()}
		if msg.Envelope.EventType == events.ArticleNormalized {
			payload, err := events.DecodePayload[events.ArticleNormalizedV1](msg.Envelope)
			if err != nil {
				receipt.Outcome = "left pending: the payload is not EVT-CNT-001's shape: " + err.Error()
				s.remember(tenant, receipt)
				return nil
			}
			receipt.Subject = payload.ArticleId
			err = s.projector.Handle(ctx, tctx, msg.Envelope, payload)
			switch {
			case err == nil:
				receipt.Outcome = fmt.Sprintf("offered revision %d to the candidate pool", payload.Revision)
			case errors.Is(err, dedapp.ErrAlreadyConsumed):
				receipt.Outcome = "already consumed: a redelivery, recorded as a no-op"
			default:
				receipt.Outcome = "left pending: Duplicate resolution refused it: " + err.Error()
				s.remember(tenant, receipt)
				return nil
			}
		} else {
			receipt.Outcome = "dispatched to nobody: no subscriber in this harness"
		}
		if err := s.content.MarkDispatched(ctx, tctx.Scope(), fact.Key); err != nil && !errors.Is(err, cntout.ErrNotPending) {
			return fmt.Errorf("marking %s dispatched: %w", fact.EventId, err)
		}
		receipt.Dispatched = true
		dispatched++
		s.remember(tenant, receipt)
		return nil
	})
	return dispatched, err
}

// horizon is the day buckets from the process's start to now, inclusive.
func (s *relayStage) horizon(bucketOf func(time.Time) (keygrammar.TimeBucket, error)) (first, last keygrammar.TimeBucket, err error) {
	now := s.clock.Now()
	since := s.since
	if since.IsZero() || since.After(now) {
		since = now
	}
	if first, err = bucketOf(since); err != nil {
		return first, last, err
	}
	last, err = bucketOf(now)
	return first, last, err
}

// walkAcquisition visits one tenant's entries of Acquisition's pending index
// over the horizon, a page at a time.
func (s *relayStage) walkAcquisition(ctx context.Context, tenant sk.TenantId, visit func(acqout.PendingFact) error) error {
	bucket, last, err := s.horizon(acqout.PendingOutboxBucket)
	if err != nil {
		return err
	}
	shards, err := acqout.PendingOutboxShards()
	if err != nil {
		return err
	}
	for {
		for _, shard := range shards {
			after := ""
			for {
				page, err := s.acquisition.PendingOutbox(ctx, acqout.PendingPageRequest{Bucket: bucket, Shard: shard, After: after})
				if err != nil {
					return fmt.Errorf("reading the pending acquisition outbox: %w", err)
				}
				for _, fact := range page.Facts {
					if !fact.Tenant.Equal(tenant) {
						continue
					}
					if err := visit(fact); err != nil {
						return err
					}
				}
				if page.NextCursor == "" {
					break
				}
				after = page.NextCursor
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

// walkContent is walkAcquisition over Content's pending index.
func (s *relayStage) walkContent(ctx context.Context, tenant sk.TenantId, visit func(cntout.PendingFact) error) error {
	bucket, last, err := s.horizon(cntout.PendingOutboxBucket)
	if err != nil {
		return err
	}
	shards, err := cntout.PendingOutboxShards()
	if err != nil {
		return err
	}
	for {
		for _, shard := range shards {
			after := ""
			for {
				page, err := s.content.PendingOutbox(ctx, cntout.PendingPageRequest{Bucket: bucket, Shard: shard, After: after})
				if err != nil {
					return fmt.Errorf("reading the pending content outbox: %w", err)
				}
				for _, fact := range page.Facts {
					if !fact.Tenant.Equal(tenant) {
						continue
					}
					if err := visit(fact); err != nil {
						return err
					}
				}
				if page.NextCursor == "" {
					break
				}
				after = page.NextCursor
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

func (s *relayStage) countAcquisition(ctx context.Context, tenant sk.TenantId) (int, error) {
	n := 0
	err := s.walkAcquisition(ctx, tenant, func(acqout.PendingFact) error { n++; return nil })
	return n, err
}

func (s *relayStage) countContent(ctx context.Context, tenant sk.TenantId) (int, error) {
	n := 0
	err := s.walkContent(ctx, tenant, func(cntout.PendingFact) error { n++; return nil })
	return n, err
}

// --- the console's memory of deliveries -------------------------------------------

func (s *relayStage) remember(tenant sk.TenantId, receipt relayReceipt) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := tenant.String()
	list := append([]relayReceipt{receipt}, s.receipts[key]...)
	if len(list) > relayReceiptLimit {
		list = list[:relayReceiptLimit]
	}
	s.receipts[key] = list
}

func (s *relayStage) receiptsFor(tenant sk.TenantId) []relayReceipt {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]relayReceipt(nil), s.receipts[tenant.String()]...)
}

// --- ports with no adapter yet ------------------------------------------------------

// rawItemBodies satisfies Content's RawItemBodies port over Acquisition's
// file-backed raw item store: the bytes the Acquire stage kept under the
// tenant that collected them, read back under the scope the fact names and
// checked against the hash they were stored with. In the target the port is
// an object-store read (S3-09); here it is the harness's directory. The
// normalizer checks the bytes against the receipt's hash again before it
// builds anything from them.
type rawItemBodies struct{ store *acqout.FileRawItemStore }

func (b rawItemBodies) Fetch(ctx context.Context, scope sk.DataScope, rawItemId string) ([]byte, error) {
	id, err := acqdom.ParseRawItemId(rawItemId)
	if err != nil {
		return nil, err
	}
	item, err := b.store.Get(ctx, scope, id)
	if err != nil {
		return nil, err
	}
	return item.Body, nil
}

// articleTexts reads an article's text back out of Content for comparison,
// through the use case rather than the repository so the scope check applies
// to it like any other reader. It is the lift cmd/pipeline-worker makes, for
// the same reason: Duplicate resolution declares the port and no outbound
// adapter implements it yet.
type articleTexts struct{ content *cntapp.Service }

// errRevisionNotCurrent is the answer when the text asked for belongs to a
// revision that is not the article's current one: Content's read model
// exposes only the current revision, and text from another revision would be
// fingerprinted under the wrong one.
var errRevisionNotCurrent = errors.New("localconsole: the requested revision is not the article's current revision")

func (a *articleTexts) Text(ctx context.Context, scope sk.DataScope, articleId string, revision uint64) (headline, body, url string, err error) {
	tctx, err := sk.NewSystemTenantContext(sk.ServiceReconciler, scope)
	if err != nil {
		return "", "", "", err
	}
	view, err := a.content.GetArticle(ctx, tctx, "", articleId)
	if err != nil {
		return "", "", "", err
	}
	if view.CurrentRevision != revision {
		return "", "", "", fmt.Errorf("%w: asked for revision %d, the article is at revision %d", errRevisionNotCurrent, revision, view.CurrentRevision)
	}
	// The canonical URL is left absent: Content records no source URL on a
	// revision, and guessing one would merge two articles never compared.
	return view.Headline, view.Body, "", nil
}

const relayTemplates = `
{{define "relay"}}{{template "layout_head" .}}
<h1>Relay <span class="state">harness only</span></h1>
<p class="muted">{{.Stage.Summary}}</p>
<p class="muted">No BOM row serves this page. In the target FN-EVT-01 and FN-EVT-02 relay each context's outbox to the bus, and a subscribing context's inbox claims each fact by its event id; here the console delivers in process, the way <code>cmd/pipeline-worker</code> and <code>test/pipeline</code> do, under the operator's admission to Content. A fact another tenant committed is that tenant's to relay and is not read here. Delivery is at least once: a redelivered fact is reported as already consumed and applies nothing, and a fact whose delivery was refused stays pending, with the refusal in its receipt, until it is delivered or the process ends.</p>
{{with .Data.Notice}}<div class="ok">{{.}}</div>{{end}}
<h2>Pending for <code>{{.Data.Tenant}}</code></h2>
<table>
<tr><th>Hop</th><th>Subscriber</th><th>Pending facts</th></tr>
{{range .Data.Hops}}<tr><td>{{.Name}}</td><td class="muted">{{.Subscriber}}</td><td>{{.Pending}}</td></tr>{{end}}
</table>
<p class="muted">Counted over the day buckets from this process's start ({{.Data.Since.UTC.Format "2006-01-02T15:04:05Z07:00"}}) to now: the stores are in memory and began empty with it.</p>
<form method="post" action="/relay/deliver" class="panel">
<strong>Deliver pending facts</strong> <span class="muted">Acquisition → Content first, then Content → Duplicate resolution, so an item normalized now is also offered to the candidate pool now.</span>
<button class="primary">Deliver now</button>
</form>
<h2>Receipts</h2>
{{if .Data.Receipts}}
<table>
<tr><th>At</th><th>Hop</th><th>Fact</th><th>Subject</th><th>Outcome</th></tr>
{{range .Data.Receipts}}<tr><td>{{.At.UTC.Format "15:04:05.000"}}</td><td>{{.Hop}}</td><td><code>{{.EventType}}</code><br><span class="muted">{{.EventId}}</span></td><td><span class="id">{{.Subject}}</span></td><td>{{if .Dispatched}}<span class="state">dispatched</span>{{else}}<span class="state">pending</span>{{end}} {{.Outcome}}</td></tr>{{end}}
</table>
{{else}}<div class="empty">Nothing has been relayed for this tenant in this process.</div>{{end}}
<p><a href="/acquire">Acquire</a> · <a href="/review">Review</a> · <a href="/dedup">Deduplicate</a></p>
{{template "layout_foot" .}}{{end}}
`
