package inbound

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// This is the seam between Acquisition and Content: a raw item that was
// collected becomes an article that can be edited.
//
// It is an inbound adapter rather than a use case because everything it does is
// translation. The decision of what an article is stays in the domain, and the
// decision of who may create one stays in the use case.

// RawItemBodies reads the bytes a collection receipt refers to.
//
// The receipt carries a hash, not a body: a large or untrusted body lives in
// object storage, and what makes the receipt evidence is that the hash was
// taken at the moment of reading. This port fetches those bytes so they can be
// checked against that hash before anything is built from them.
type RawItemBodies interface {
	Fetch(ctx context.Context, scope sk.DataScope, rawItemId string) ([]byte, error)
}

// RawItem is the shape a collected item is expected to have once fetched.
//
// It is deliberately small. Whatever a source published, what reaches the
// editorial domain is a headline, a body and a locale, and anything else is
// dropped here rather than carried through the aggregate as an untyped bag.
type RawItem struct {
	Headline string `json:"headline"`
	Body     string `json:"body"`
	Locale   string `json:"locale"`
}

// ErrUntrustedBody is returned when the fetched bytes do not hash to what the
// collection receipt recorded.
var ErrUntrustedBody = errors.New("content: the fetched raw item does not match the hash the receipt recorded")

// RawItemNormalizer turns EVT-ACQ-001 into an article.
type RawItemNormalizer struct {
	service *application.Service
	bodies  RawItemBodies
	// actorId is the identity the normalization is recorded under. It is a
	// service identity, not a person: a person did not write this article, and
	// recording one would be a lie in the provenance field.
	actorId string
}

// NewRawItemNormalizer wires the adapter.
func NewRawItemNormalizer(service *application.Service, bodies RawItemBodies, actorId string) (*RawItemNormalizer, error) {
	switch {
	case service == nil:
		return nil, errors.New("content: the editorial service is not wired")
	case bodies == nil:
		return nil, errors.New("content: the raw item body port is not wired")
	case actorId == "":
		return nil, errors.New("content: normalization records the service identity it ran under")
	}
	return &RawItemNormalizer{service: service, bodies: bodies, actorId: actorId}, nil
}

// Handle normalizes one collected item.
//
// Delivery is at least once, so this is called more than once for the same
// item. It is idempotent through the use case, which derives the article's
// identity from the raw item's rather than minting a new one.
func (n *RawItemNormalizer) Handle(ctx context.Context, tctx sk.TenantContext, envelope events.Envelope, payload events.RawItemAcceptedV1) (application.ArticleResult, error) {
	if envelope.EventType != events.RawItemAccepted {
		return application.ArticleResult{}, fmt.Errorf("content: %w: this handler accepts only %s",
			events.ErrInvalidEnvelope, events.RawItemAccepted)
	}
	// The envelope names the tenant the fact belongs to. It is checked against
	// the admitted context rather than used to select one: a fact is data, and
	// a handler that took its scope from the payload would let a fact choose
	// whose data it becomes.
	if err := tctx.AssertTenant(envelope.Scope.TenantId); err != nil {
		return application.ArticleResult{}, fmt.Errorf("content: the fact names a tenant the handler is not admitted to: %w", err)
	}

	recorded, err := sk.ParseContentHash(payload.ContentHash)
	if err != nil {
		return application.ArticleResult{}, fmt.Errorf("content: the receipt carries no usable content hash: %w", err)
	}
	body, err := n.bodies.Fetch(ctx, tctx.Scope(), payload.RawItemId)
	if err != nil {
		return application.ArticleResult{}, fmt.Errorf("content: the collected item could not be read: %w", err)
	}
	// The bytes are checked against the hash the collector took. Without this
	// the article's recorded origin would assert a link that was never verified.
	if !sk.ContentHashOf(body).Equal(recorded) {
		return application.ArticleResult{}, ErrUntrustedBody
	}

	var item RawItem
	if err := json.Unmarshal(body, &item); err != nil {
		return application.ArticleResult{}, fmt.Errorf("content: the collected item is not in a shape this platform normalizes: %w", err)
	}

	return n.service.NormalizeRawItem(ctx, tctx, application.NormalizeRawItemCommand{
		AssertedTenant: envelope.Scope.TenantId,
		RawItemId:      payload.RawItemId,
		SourcePolicyId: payload.SourcePolicyId,
		SourceHash:     payload.ContentHash,
		Headline:       item.Headline,
		Body:           item.Body,
		Locale:         item.Locale,
		ActorId:        n.actorId,
	})
}
