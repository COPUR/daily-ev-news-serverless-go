package outbound_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func origin() outbound.Origin {
	return outbound.Origin{Placement: tenanttest.CellPrimary, AuthorityEpoch: 5, TenantEpoch: 2}
}

// Only the two facts in the integration catalogue leave this context. The other
// seven domain events stay local: exporting an internal step makes it another
// context's dependency.
func TestOnlyCataloguedFactsAreExported(t *testing.T) {
	p := tenanttest.Paired(t)
	h := newEventHarness(t, p.A.Scope)

	exported, local := 0, 0
	for _, e := range h.allEvents() {
		pub, ok, err := outbound.ToIntegrationEvent(p.A.Scope, origin(), "evt_1", e)
		if err != nil {
			t.Fatalf("%s: %v", e.EventName(), err)
		}
		if !ok {
			local++
			continue
		}
		exported++
		if pub.Envelope.EventType != events.ArticleReviewStateChanged {
			t.Errorf("%s exported as %q, which is not in the catalogue", e.EventName(), pub.Envelope.EventType)
		}
	}
	if exported == 0 || local == 0 {
		t.Fatalf("exported=%d local=%d; the split is not being exercised", exported, local)
	}
	// Drafted, revised and enrichment-proposed are the three that stay local.
	if local != 3 {
		t.Errorf("local events = %d, want 3 (drafted, revised, enrichment proposed)", local)
	}
}

// The envelope a consumer receives must be valid, carry the transition, and
// survive a round trip through the contract's own strict decoder.
func TestExportedFactIsAValidEnvelopeAndRoundTrips(t *testing.T) {
	p := tenanttest.Paired(t)
	h := newEventHarness(t, p.A.Scope)
	submitted := h.submit()

	pub, ok, err := outbound.ToIntegrationEvent(p.A.Scope, origin(), "evt_0000000000000001", submitted)
	if err != nil || !ok {
		t.Fatalf("ToIntegrationEvent: ok=%v err=%v", ok, err)
	}
	raw, err := events.Encode(pub.Envelope, pub.Payload)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	decoded, err := events.Decode(raw)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if decoded.Scope.TenantId != tenanttest.TenantARaw || decoded.Scope.Kind != "tenant" {
		t.Errorf("scope = %+v, want tenant A", decoded.Scope)
	}
	if decoded.Authority.Context != "content" || decoded.Producer != "content" {
		t.Errorf("authority/producer = %q/%q", decoded.Authority.Context, decoded.Producer)
	}
	payload, err := events.DecodePayload[events.ArticleReviewStateChangedV1](decoded)
	if err != nil {
		t.Fatalf("DecodePayload: %v", err)
	}
	if payload.From != string(domain.StateDraft) || payload.To != string(domain.StateUnderReview) {
		t.Errorf("transition = %s -> %s, want DRAFT -> UNDER_REVIEW", payload.From, payload.To)
	}
	if payload.ArticleId != submitted.AggregateId().String() || payload.Revision == 0 {
		t.Errorf("payload identity = %+v", payload)
	}
	// The body must not carry anything the catalogue does not name.
	var loose map[string]any
	if err := json.Unmarshal(decoded.Payload, &loose); err != nil {
		t.Fatal(err)
	}
	for key := range loose {
		switch key {
		case "articleId", "revision", "from", "to", "reason":
		default:
			t.Errorf("the payload carries %q, which the contract does not name", key)
		}
	}
}

// A redelivery of the same transition carries the same idempotency key, so a
// consumer can drop it without reading a clock. Two different transitions never
// share one.
func TestIdempotencyKeyIsStablePerTransition(t *testing.T) {
	p := tenanttest.Paired(t)
	h := newEventHarness(t, p.A.Scope)
	submitted := h.submit()
	approved := h.approve()

	first, _, err := outbound.ToIntegrationEvent(p.A.Scope, origin(), "evt_1", submitted)
	if err != nil {
		t.Fatal(err)
	}
	again, _, err := outbound.ToIntegrationEvent(p.A.Scope, origin(), "evt_2", submitted)
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := outbound.ToIntegrationEvent(p.A.Scope, origin(), "evt_3", approved)
	if err != nil {
		t.Fatal(err)
	}
	if first.Envelope.IdempotencyKey != again.Envelope.IdempotencyKey {
		t.Error("the same transition produced two idempotency keys")
	}
	if first.Envelope.IdempotencyKey == other.Envelope.IdempotencyKey {
		t.Error("two different transitions share an idempotency key")
	}
}

// A fact published into the wrong tenant is the defect this layer exists to
// prevent, so the event's own scope is checked rather than trusted.
func TestTenantIsolationAFactIsNeverPublishedUnderAForeignScope(t *testing.T) {
	p := tenanttest.Paired(t)
	h := newEventHarness(t, p.A.Scope)
	submitted := h.submit()

	if _, _, err := outbound.ToIntegrationEvent(p.B.Scope, origin(), "evt_1", submitted); err == nil {
		t.Fatal("tenant A's fact was published under tenant B's scope")
	}
	if _, _, err := outbound.ToIntegrationEvent(sk.DataScope{}, origin(), "evt_1", submitted); !errors.Is(err, outbound.ErrUnscoped) {
		t.Fatalf("an unset scope was accepted: %v", err)
	}
	if _, _, err := outbound.ToIntegrationEvent(sk.PlatformScope(), origin(), "evt_1", submitted); err == nil {
		t.Fatal("an editorial fact was published under the platform scope")
	}
	// The envelope must never be built without the provenance a consumer needs.
	for _, bad := range []struct {
		name    string
		origin  outbound.Origin
		eventId string
	}{
		{"no cell", outbound.Origin{AuthorityEpoch: 5}, "evt_1"},
		{"no event id", origin(), ""},
	} {
		if _, _, err := outbound.ToIntegrationEvent(p.A.Scope, bad.origin, bad.eventId, submitted); err == nil {
			t.Errorf("%s was accepted", bad.name)
		}
	}
}

// --- harness -----------------------------------------------------------------

type eventHarness struct {
	t       *testing.T
	article *domain.Article
	actor   domain.ActorId
	cover   domain.MediaCorrelationId
	now     time.Time
	drafted []domain.Event
}

func newEventHarness(t *testing.T, scope sk.DataScope) *eventHarness {
	t.Helper()
	h := &eventHarness{t: t, now: time.Date(2026, 9, 13, 9, 0, 0, 0, time.UTC)}

	actor, err := domain.ParseActorId("editor-7")
	if err != nil {
		t.Fatal(err)
	}
	h.actor = actor
	cover, err := domain.ParseMediaCorrelationId("mca_2m9q4x7k3b8vn5htgpr61z")
	if err != nil {
		t.Fatal(err)
	}
	h.cover = cover
	prov, err := domain.HumanProvenance(actor)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := domain.ParseArticleId(tenanttest.SharedAggregateId)
	headline, _ := domain.ParseHeadline("A corridor opens across four provinces")
	body, _ := domain.ParseBody("The corridor spans four provinces and opens in spring.")
	locale, _ := domain.ParseLocale("en")

	article, drafted, err := domain.DraftArticle(scope, id, headline, body, locale, prov, h.now)
	if err != nil {
		t.Fatal(err)
	}
	h.article, h.drafted = article, drafted
	return h
}

func (h *eventHarness) tick() time.Time { h.now = h.now.Add(time.Minute); return h.now }

func (h *eventHarness) submit() domain.Event {
	h.t.Helper()
	ev, err := h.article.SubmitForReview(h.actor, h.article.Version(), h.tick())
	if err != nil {
		h.t.Fatal(err)
	}
	return ev[len(ev)-1]
}

func (h *eventHarness) approve() domain.Event {
	h.t.Helper()
	rev := h.article.CurrentRevision()
	ev, err := h.article.Approve(h.actor, rev.Number(), rev.ContentHash(), h.cover, h.article.Version(), h.tick())
	if err != nil {
		h.t.Fatal(err)
	}
	return ev[len(ev)-1]
}

// allEvents drives the aggregate through every command so the split between
// exported and local events is exercised over all nine.
func (h *eventHarness) allEvents() []domain.Event {
	h.t.Helper()
	all := append([]domain.Event{}, h.drafted...)

	prov, _ := domain.ModelProvenance("local", "qwen", "draft")
	proposed, err := h.article.ProposeEnrichment(prov, "consider naming the four provinces", h.article.Version(), h.tick())
	if err != nil {
		h.t.Fatal(err)
	}
	all = append(all, proposed...)

	humanProv, _ := domain.HumanProvenance(h.actor)
	headline, _ := domain.ParseHeadline("A corridor opens across four named provinces")
	body, _ := domain.ParseBody("The corridor spans Ankara, Konya, Izmir and Bursa.")
	locale, _ := domain.ParseLocale("en")
	revised, err := h.article.Revise(headline, body, locale, humanProv, h.article.Version(), h.tick())
	if err != nil {
		h.t.Fatal(err)
	}
	all = append(all, revised...)

	all = append(all, h.submit())
	rejected, err := h.article.Reject(h.actor, "needs a source", h.article.Version(), h.tick())
	if err != nil {
		h.t.Fatal(err)
	}
	all = append(all, rejected...)

	all = append(all, h.submit(), h.approve())

	withdrawn, err := h.article.WithdrawApproval(h.actor, h.article.Version(), h.tick())
	if err != nil {
		h.t.Fatal(err)
	}
	all = append(all, withdrawn...)

	all = append(all, h.submit(), h.approve())
	published, err := h.article.Publish(h.actor, h.tick(), h.article.Version(), h.now)
	if err != nil {
		h.t.Fatal(err)
	}
	all = append(all, published...)

	archived, err := h.article.Archive(h.actor, h.article.Version(), h.tick())
	if err != nil {
		h.t.Fatal(err)
	}
	all = append(all, archived...)

	names := map[string]bool{}
	for _, e := range all {
		names[e.EventName()] = true
	}
	if len(names) != 9 {
		h.t.Fatalf("drove %d of the 9 domain events: %v", len(names), strings.Join(keys(names), ", "))
	}
	return all
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
