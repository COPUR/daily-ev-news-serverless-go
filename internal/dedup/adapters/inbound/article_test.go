package inbound_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

var at = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

const (
	someArticle = "art_2m9q4x7k3b8vn5htgpr61z"
	someEvent   = "evt_2m9q4x7k3b8vn5htgpr61z"
)

type pool struct {
	got    []domain.Candidate
	claims []application.InboxClaim
	err    error
}

func (p *pool) Offer(ctx context.Context, scope sk.DataScope, claim application.InboxClaim, candidate domain.Candidate) error {
	if p.err != nil {
		return p.err
	}
	p.claims = append(p.claims, claim)
	p.got = append(p.got, candidate)
	return nil
}

type texts struct {
	headline, body, url string
	err                 error
}

func (t texts) Text(context.Context, sk.DataScope, string, uint64) (string, string, string, error) {
	return t.headline, t.body, t.url, t.err
}

func envelopeFor(tenant string, occurred time.Time) events.Envelope {
	return events.Envelope{
		EventId:    someEvent,
		EventType:  events.ArticleNormalized,
		Scope:      events.Scope{Kind: "tenant", TenantId: tenant},
		OccurredAt: occurred,
	}
}

func payload() events.ArticleNormalizedV1 {
	return events.ArticleNormalizedV1{ArticleId: someArticle, Revision: 1, RawItemId: "raw_x", Locale: "en"}
}

// A normalized article becomes a candidate this context can compare, carrying
// the moment the platform learned of it rather than a source's own claim.
func TestANormalizedArticleBecomesAComparableCandidate(t *testing.T) {
	p := tenanttest.Paired(t)
	sink := &pool{}
	projector, err := inbound.NewArticleProjector(sink,
		texts{headline: "Corridor opens", body: "The corridor opens in March.", url: "https://news.example/a?utm_source=x"},
		sk.NewFixedClock(at))
	if err != nil {
		t.Fatal(err)
	}

	if err := projector.Handle(context.Background(), p.A.Context, envelopeFor(p.A.Tenant.String(), at), payload()); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if len(sink.got) != 1 {
		t.Fatalf("the projection offered %d candidates", len(sink.got))
	}
	candidate := sink.got[0]
	if candidate.Ref().Id() != someArticle || candidate.Ref().Revision() != 1 {
		t.Errorf("the candidate names %+v", candidate.Ref())
	}
	if candidate.Fingerprint().IsZero() {
		t.Error("the candidate has nothing to compare")
	}
	if got := candidate.Url().String(); !strings.Contains(got, "news.example/a") || strings.Contains(got, "utm_source") {
		t.Errorf("the candidate's url is %q; it was not canonicalized", got)
	}
	if !candidate.PublishedAt().Equal(at) {
		t.Errorf("the candidate is dated %s, want the moment the fact occurred", candidate.PublishedAt())
	}
	// The offer is claimed under the fact's own event id, by this consumer.
	if len(sink.claims) != 1 || sink.claims[0].MessageId() != someEvent ||
		sink.claims[0].Consumer() != application.ConsumerArticleProjector {
		t.Errorf("the offer was claimed as %+v", sink.claims)
	}
}

// A fact with no event id cannot be claimed, so it is refused before anything
// is read or offered: an unclaimed effect is one a redelivery would repeat.
func TestAFactWithNoEventIdIsRefused(t *testing.T) {
	p := tenanttest.Paired(t)
	sink := &pool{}
	projector, err := inbound.NewArticleProjector(sink,
		texts{headline: "Corridor opens", body: "The corridor opens in March."}, sk.NewFixedClock(at))
	if err != nil {
		t.Fatal(err)
	}
	anonymous := envelopeFor(p.A.Tenant.String(), at)
	anonymous.EventId = ""
	if err := projector.Handle(context.Background(), p.A.Context, anonymous, payload()); !errors.Is(err, events.ErrInvalidEnvelope) {
		t.Fatalf("a fact with no event id = %v, want ErrInvalidEnvelope", err)
	}
	if len(sink.got) != 0 {
		t.Error("an unclaimable fact was offered")
	}
}

// A redelivery the pool reports as already consumed reaches the caller as
// that, so a relay can acknowledge it rather than retry it.
func TestARedeliveryIsReportedAsAlreadyConsumed(t *testing.T) {
	p := tenanttest.Paired(t)
	projector, err := inbound.NewArticleProjector(&pool{err: application.ErrAlreadyConsumed},
		texts{headline: "Corridor opens", body: "The corridor opens in March."}, sk.NewFixedClock(at))
	if err != nil {
		t.Fatal(err)
	}
	if err := projector.Handle(context.Background(), p.A.Context, envelopeFor(p.A.Tenant.String(), at), payload()); !errors.Is(err, application.ErrAlreadyConsumed) {
		t.Fatalf("a redelivery = %v, want ErrAlreadyConsumed", err)
	}
}

// A URL that will not canonicalize is left absent rather than guessed at. The
// article is still comparable on its text.
func TestAnUnusableUrlLeavesTheCandidateComparableOnItsText(t *testing.T) {
	p := tenanttest.Paired(t)
	sink := &pool{}
	projector, err := inbound.NewArticleProjector(sink,
		texts{headline: "Corridor opens", body: "The corridor opens in March.", url: "not a url at all"},
		sk.NewFixedClock(at))
	if err != nil {
		t.Fatal(err)
	}
	if err := projector.Handle(context.Background(), p.A.Context, envelopeFor(p.A.Tenant.String(), at), payload()); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if !sink.got[0].Url().IsZero() {
		t.Errorf("an unusable url was guessed at: %q", sink.got[0].Url())
	}

	// An article with neither a usable url nor any text offers nothing, and is
	// refused rather than stored as a candidate that matches everything.
	empty := &pool{}
	blank, err := inbound.NewArticleProjector(empty, texts{}, sk.NewFixedClock(at))
	if err != nil {
		t.Fatal(err)
	}
	if err := blank.Handle(context.Background(), p.A.Context, envelopeFor(p.A.Tenant.String(), at), payload()); err == nil {
		t.Error("an article with nothing to compare became a candidate")
	}
	if len(empty.got) != 0 {
		t.Error("a refused article was offered anyway")
	}
}

// TestTenantIsolationAFactIsProjectedOnlyIntoTheTenantItNames refuses a fact
// addressed to another tenant instead of writing it into this one.
func TestTenantIsolationAFactIsProjectedOnlyIntoTheTenantItNames(t *testing.T) {
	p := tenanttest.Paired(t)
	sink := &pool{}
	projector, err := inbound.NewArticleProjector(sink,
		texts{headline: "Corridor opens", body: "The corridor opens in March."}, sk.NewFixedClock(at))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	if err := projector.Handle(ctx, p.A.Context, envelopeFor(p.B.Tenant.String(), at), payload()); err == nil {
		t.Fatal("tenant B's fact was projected into tenant A")
	}
	if len(sink.got) != 0 {
		t.Fatalf("a refused fact was offered anyway: %d candidates", len(sink.got))
	}
	if err := projector.Handle(ctx, p.A.Context, envelopeFor(p.A.Tenant.String(), at), payload()); err != nil {
		t.Fatalf("tenant A could not project its own fact: %v", err)
	}
}

// A malformed fact, a wrong event type, an unreadable article and a failing
// pool each refuse rather than silently dropping the article.
func TestAFactThisHandlerCannotActOnIsRefused(t *testing.T) {
	p := tenanttest.Paired(t)
	good := texts{headline: "Corridor opens", body: "The corridor opens in March."}
	ctx := context.Background()

	projector, err := inbound.NewArticleProjector(&pool{}, good, sk.NewFixedClock(at))
	if err != nil {
		t.Fatal(err)
	}
	wrongType := envelopeFor(p.A.Tenant.String(), at)
	wrongType.EventType = events.RawItemAccepted
	if err := projector.Handle(ctx, p.A.Context, wrongType, payload()); !errors.Is(err, events.ErrInvalidEnvelope) {
		t.Errorf("a fact of another type was handled: %v", err)
	}

	bad := payload()
	bad.ArticleId = "not-an-article"
	if err := projector.Handle(ctx, p.A.Context, envelopeFor(p.A.Tenant.String(), at), bad); err == nil {
		t.Error("a fact naming no usable article was handled")
	}

	unreadable, err := inbound.NewArticleProjector(&pool{}, texts{err: errors.New("gone")}, sk.NewFixedClock(at))
	if err != nil {
		t.Fatal(err)
	}
	if err := unreadable.Handle(ctx, p.A.Context, envelopeFor(p.A.Tenant.String(), at), payload()); err == nil {
		t.Error("an article whose text could not be read was projected")
	}

	failing, err := inbound.NewArticleProjector(&pool{err: errors.New("full")}, good, sk.NewFixedClock(at))
	if err != nil {
		t.Fatal(err)
	}
	if err := failing.Handle(ctx, p.A.Context, envelopeFor(p.A.Tenant.String(), at), payload()); err == nil {
		t.Error("a pool that refused the candidate reported success")
	}

	// A fact with no timestamp falls back to the clock rather than to the zero
	// time, which would make every such article the oldest and so the primary.
	sink := &pool{}
	dated, err := inbound.NewArticleProjector(sink, good, sk.NewFixedClock(at))
	if err != nil {
		t.Fatal(err)
	}
	if err := dated.Handle(ctx, p.A.Context, envelopeFor(p.A.Tenant.String(), time.Time{}), payload()); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if !sink.got[0].PublishedAt().Equal(at) {
		t.Errorf("an undated fact produced a candidate dated %s", sink.got[0].PublishedAt())
	}
}

// A half-wired projector refuses to exist.
func TestAHalfWiredProjectorRefusesToExist(t *testing.T) {
	var sink application.CandidatePool = &pool{}
	good := texts{headline: "h", body: "b"}
	clock := sk.NewFixedClock(at)

	for name, build := range map[string]func() (*inbound.ArticleProjector, error){
		"no pool":  func() (*inbound.ArticleProjector, error) { return inbound.NewArticleProjector(nil, good, clock) },
		"no texts": func() (*inbound.ArticleProjector, error) { return inbound.NewArticleProjector(sink, nil, clock) },
		"no clock": func() (*inbound.ArticleProjector, error) { return inbound.NewArticleProjector(sink, good, nil) },
	} {
		if p, err := build(); err == nil || p != nil {
			t.Errorf("a projector with %s was built", name)
		}
	}
}
