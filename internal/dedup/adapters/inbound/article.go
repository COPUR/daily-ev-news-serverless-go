// Package inbound turns facts other contexts publish into this context's own
// state.
//
// Duplicate resolution compares articles it has been told about. It does not
// query Content: a context that read another context's storage would make the
// other's schema part of its own contract, and the two would stop being
// separable. What it keeps instead is its own small projection, built from the
// facts Content publishes and holding only what a comparison uses.
package inbound

import (
	"context"
	"errors"
	"fmt"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// ArticleTexts reads the text a comparison is made on.
//
// The normalization fact carries hashes rather than text, deliberately: a
// cryptographic hash says whether two articles are byte-identical and nothing
// about whether they are the same story. So the text is fetched to compute a
// similarity fingerprint, and this port is the one place that happens.
type ArticleTexts interface {
	Text(ctx context.Context, scope sk.DataScope, articleId string, revision uint64) (headline, body, url string, err error)
}

// ArticleProjector turns EVT-CNT-001 into a candidate.
type ArticleProjector struct {
	pool  application.CandidatePool
	texts ArticleTexts
	clock sk.Clock
}

// NewArticleProjector wires the adapter.
func NewArticleProjector(pool application.CandidatePool, texts ArticleTexts, clock sk.Clock) (*ArticleProjector, error) {
	switch {
	case pool == nil:
		return nil, errors.New("dedup: the candidate pool is not wired")
	case texts == nil:
		return nil, errors.New("dedup: the article text port is not wired")
	case clock == nil:
		return nil, errors.New("dedup: no clock was injected")
	}
	return &ArticleProjector{pool: pool, texts: texts, clock: clock}, nil
}

// Handle offers one normalized article to this tenant's candidate pool.
//
// The envelope's eventId is the message id the delivery is claimed under
// (ADR-0004 clause 6): the claim commits with the candidate, so a redelivered
// fact returns an error satisfying errors.Is(err,
// application.ErrAlreadyConsumed) and writes nothing. That error is a recorded
// no-op, not a failure: a caller acknowledges the message rather than
// retrying it. The same event id in another tenant is another tenant's claim.
func (p *ArticleProjector) Handle(ctx context.Context, tctx sk.TenantContext, envelope events.Envelope, payload events.ArticleNormalizedV1) error {
	if envelope.EventType != events.ArticleNormalized {
		return fmt.Errorf("dedup: %w: this handler accepts only %s", events.ErrInvalidEnvelope, events.ArticleNormalized)
	}
	claim, err := application.NewInboxClaim(application.ConsumerArticleProjector, envelope.EventId)
	if err != nil {
		return fmt.Errorf("dedup: %w: the fact carries no event id to claim it by", events.ErrInvalidEnvelope)
	}
	// The envelope names the tenant the fact belongs to. It is checked against
	// the admitted context rather than used to select one: a fact is data, and
	// a handler that took its scope from the payload would let a fact choose
	// whose data it becomes.
	if err := tctx.AssertTenant(envelope.Scope.TenantId); err != nil {
		return fmt.Errorf("dedup: the fact names a tenant the handler is not admitted to: %w", err)
	}
	scope := tctx.Scope()

	ref, err := domain.NewArticleRef(payload.ArticleId, payload.Revision)
	if err != nil {
		return fmt.Errorf("dedup: the fact names no usable article: %w", err)
	}
	headline, body, rawUrl, err := p.texts.Text(ctx, scope, payload.ArticleId, payload.Revision)
	if err != nil {
		return fmt.Errorf("dedup: the article's text could not be read: %w", err)
	}

	// A URL that will not canonicalize is left absent rather than guessed at.
	// A candidate with only a fingerprint is still comparable; one with a
	// wrongly canonicalized URL would merge two articles that were never
	// compared.
	var canonical domain.CanonicalUrl
	if rawUrl != "" {
		if parsed, err := domain.Canonicalize(rawUrl); err == nil {
			canonical = parsed
		}
	}

	// The publication time is the moment this platform learned of the article,
	// taken from the fact rather than from a source's own claim about when it
	// published. It decides which of two duplicates is the primary, so a source
	// that back-dated its stories could otherwise take over every cluster.
	learnedAt := envelope.OccurredAt
	if learnedAt.IsZero() {
		learnedAt = p.clock.Now()
	}

	candidate, err := domain.NewCandidate(ref, canonical, domain.ComputeFingerprint(headline, body), learnedAt)
	if err != nil {
		return fmt.Errorf("dedup: the article offers nothing to compare: %w", err)
	}
	return p.pool.Offer(ctx, scope, claim, candidate)
}
