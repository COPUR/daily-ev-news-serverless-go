package outbound

import (
	"fmt"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// This file is the boundary between what this context says to itself and what
// it says to other contexts.
//
// Content produces nine domain events. They are local: they commit with the
// state they announce and name this context's own vocabulary. The integration
// catalogue gives Content exactly two facts, and only those cross a context
// boundary. Exporting the nine would make every internal step another
// context's dependency, which is the coupling the small catalogue exists to
// prevent.
//
// EVT-CNT-001 `article.normalized.v1` is now emittable for an article that was
// normalized from a collected raw item: the aggregate carries that origin from
// the moment it is drafted (ADR-0026). An article a person typed has no origin
// and produces no such fact, because there is nothing it was normalized from.
// Its drafting stays local, as it always did.

// Publication is one fact ready for the bus: the envelope and its payload.
type Publication struct {
	Envelope events.Envelope
	Payload  any
}

// Origin is the provenance a fact needs and an aggregate does not hold: which
// cell produced it and at which context authority epoch. The outbox renders it
// at commit from the store's cell, which the composition root names, and from
// the fences the command was admitted under (ToOutboxRecords), never from a
// caller and never from the relay that later sends the fact.
//
// Placement is the cell, named as the shared kernel names it. It is routing
// metadata and never business authority.
type Origin struct {
	Placement      string
	AuthorityEpoch uint64
	TenantEpoch    uint64
}

// ToIntegrationEvent translates one domain event into the integration fact it
// implies, if any. The second return is false for an event that stays local,
// which is most of them; that is the normal case and not an error.
//
// The scope is the one the row was stored under. It is checked against the
// event's own scope rather than trusted, because a fact published into the
// wrong tenant is the defect this whole layer exists to prevent.
func ToIntegrationEvent(scope sk.DataScope, origin Origin, eventId string, e domain.Event) (Publication, bool, error) {
	if err := scope.Validate(); err != nil {
		return Publication{}, false, ErrUnscoped
	}
	if !e.Scope().Equal(scope) {
		return Publication{}, false, &KeyError{
			detail: "the event belongs to a different scope than the one it is being published under",
		}
	}
	tenant, ok := scope.TenantId()
	if !ok {
		return Publication{}, false, &KeyError{detail: "editorial facts are tenant-owned"}
	}
	if eventId == "" {
		return Publication{}, false, &KeyError{detail: "an integration fact needs a stable event id"}
	}
	if origin.Placement == "" {
		return Publication{}, false, &KeyError{detail: "an integration fact names the cell that produced it"}
	}

	if drafted, ok := e.(domain.ArticleDrafted); ok {
		return normalizedFact(tenant, origin, eventId, drafted)
	}

	change, ok := e.(interface{ Change() domain.StateChange })
	if !ok {
		// Revision and enrichment-proposal stay local. A revision of an article
		// is not a new normalization of a raw item, and a model proposal is
		// advisory and authorises nothing.
		return Publication{}, false, nil
	}
	transition := change.Change()
	if err := domain.CheckTransition(transition.From, transition.To); err != nil {
		return Publication{}, false, fmt.Errorf("refusing to publish an illegal transition: %w", err)
	}

	envelope := events.Envelope{
		EventId:       eventId,
		EventType:     events.ArticleReviewStateChanged,
		SchemaVersion: events.SchemaVersion,
		Scope: events.Scope{
			Kind:        "tenant",
			TenantId:    tenant.String(),
			TenantEpoch: origin.TenantEpoch,
		},
		Authority:        events.Authority{Context: "content", Epoch: origin.AuthorityEpoch},
		Routing:          events.Routing{ProducerCellId: origin.Placement},
		AggregateType:    "Article",
		AggregateId:      e.AggregateId().String(),
		AggregateVersion: e.AggregateVersion().Uint(),
		OccurredAt:       e.OccurredAt().UTC(),
		Producer:         "content",
		// The idempotency key is the aggregate and the version that produced
		// the fact. A redelivery of the same transition carries the same key,
		// and a consumer that has seen it can drop it without reading a clock.
		IdempotencyKey:     e.AggregateId().String() + "#" + fmt.Sprint(e.AggregateVersion().Uint()),
		DataClassification: "internal",
	}

	payload := events.ArticleReviewStateChangedV1{
		ArticleId: e.AggregateId().String(),
		Revision:  revisionOf(e),
		From:      string(transition.From),
		To:        string(transition.To),
		Reason:    reasonOf(e),
	}
	return Publication{Envelope: envelope, Payload: payload}, true, nil
}

// revisionOf reports the revision a state change applied to, where the event
// names one. Publication and archival of an article whose events omit it fall
// back to zero rather than guessing.
func revisionOf(e domain.Event) uint64 {
	if r, ok := e.(interface{ RevisionNumber() domain.RevisionNumber }); ok {
		return r.RevisionNumber().Uint()
	}
	switch v := e.(type) {
	case domain.ArticleSubmittedForReview:
		return v.Revision.Uint()
	case domain.ArticleRejected:
		return v.Revision.Uint()
	case domain.ArticleRevisionApproved:
		return v.Revision.Uint()
	case domain.ArticleApprovalWithdrawn:
		return v.Revision.Uint()
	case domain.ArticlePublished:
		return v.Revision.Uint()
	}
	return 0
}

// reasonOf carries a rejection's recorded reason. No other transition has one,
// and nothing else from the aggregate is put in its place.
func reasonOf(e domain.Event) string {
	if v, ok := e.(domain.ArticleRejected); ok {
		return v.Reason
	}
	return ""
}

// normalizedFact renders EVT-CNT-001 for an article that came from a collected
// item. An article with no origin was typed by a person: there is nothing it
// was normalized from, so no such fact exists and none is invented.
func normalizedFact(tenant sk.TenantId, origin Origin, eventId string, drafted domain.ArticleDrafted) (Publication, bool, error) {
	articleOrigin := drafted.Origin
	if articleOrigin.IsZero() {
		return Publication{}, false, nil
	}
	return Publication{
		Envelope: events.Envelope{
			EventId:       eventId,
			EventType:     events.ArticleNormalized,
			SchemaVersion: events.SchemaVersion,
			Scope: events.Scope{
				Kind: "tenant", TenantId: tenant.String(), TenantEpoch: origin.TenantEpoch,
			},
			Authority:        events.Authority{Context: "content", Epoch: origin.AuthorityEpoch},
			Routing:          events.Routing{ProducerCellId: origin.Placement},
			AggregateType:    "Article",
			AggregateId:      drafted.AggregateId().String(),
			AggregateVersion: uint64(drafted.AggregateVersion()),
			OccurredAt:       drafted.OccurredAt().UTC(),
			Producer:         "content",
			// One raw item normalizes to one article, so the raw item id
			// identifies the fact: a redelivery is the same fact, not a second
			// article.
			IdempotencyKey:     articleOrigin.RawItemId(),
			DataClassification: "internal",
		},
		Payload: events.ArticleNormalizedV1{
			ArticleId:      drafted.AggregateId().String(),
			Revision:       drafted.Revision.Uint(),
			RawItemId:      articleOrigin.RawItemId(),
			SourceHash:     articleOrigin.SourceHash().String(),
			NormalizedHash: drafted.Hash.String(),
			Locale:         drafted.Locale.String(),
		},
	}, true, nil
}
