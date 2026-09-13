package outbound

import (
	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// This file is the boundary between what Newsletter says to itself and what it
// says to other contexts.
//
// The context produces six domain events. The integration catalogue gives it
// one fact: a version was created. Drafting, approval, supersession, sending
// and archival all stay local, and that is a deliberate reading rather than an
// omission: who approved an issue and when is the tenant's own record, and a
// context that consumed it would be making an editorial judgement its own
// dependency.

// Publication is one fact ready for the bus: the envelope and its payload.
type Publication struct {
	Envelope events.Envelope
	Payload  any
}

// Origin is the provenance a fact needs and an aggregate does not hold: which
// cell produced it and at which context authority epoch.
type Origin struct {
	Placement      string
	AuthorityEpoch uint64
	TenantEpoch    uint64
}

// ToIntegrationEvent translates one domain event into the integration fact it
// implies, if any. The second return is false for an event that stays local,
// which is the normal case and not an error.
//
// The scope is the one the row was stored under and is checked against the
// event's own, because a fact published into the wrong tenant is the defect
// this layer exists to prevent.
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
		return Publication{}, false, nil
	}
	if eventId == "" {
		return Publication{}, false, &KeyError{detail: "an integration fact needs a stable event id"}
	}
	if origin.Placement == "" {
		return Publication{}, false, &KeyError{detail: "an integration fact names the cell that produced it"}
	}

	created, ok := e.(domain.VersionCreated)
	if !ok {
		return Publication{}, false, nil
	}
	return Publication{
		Envelope: events.Envelope{
			EventId:       eventId,
			EventType:     events.NewsletterVersionCreated,
			SchemaVersion: events.SchemaVersion,
			Scope: events.Scope{
				Kind: "tenant", TenantId: tenant.String(), TenantEpoch: origin.TenantEpoch,
			},
			Authority:        events.Authority{Context: "newsletter", Epoch: origin.AuthorityEpoch},
			Routing:          events.Routing{ProducerCellId: origin.Placement},
			AggregateType:    domain.AggregateNewsletter,
			AggregateId:      created.AggregateId(),
			AggregateVersion: created.AggregateVersion(),
			OccurredAt:       created.OccurredAt().UTC(),
			Producer:         "newsletter",
			// A version number is unique within a document and versions are
			// immutable, so the pair identifies the fact: a redelivery is the
			// same fact, not a second one.
			IdempotencyKey:     created.AggregateId() + "#" + itoa(created.Version.Number),
			DataClassification: "internal",
		},
		Payload: events.NewsletterVersionCreatedV1{
			NewsletterId: created.AggregateId(),
			Version:      created.Version.Number,
			ContentHash:  created.Version.Hash,
			ItemCount:    created.Version.ItemCount,
			Actor:        created.Version.Actor,
			Model:        created.Version.Model,
			ByModel:      created.Version.ByModel,
			DerivedFrom:  created.Version.DerivedFrom,
		},
	}, true, nil
}

// itoa renders a version number without pulling in a formatting dependency for
// one call.
func itoa(n uint64) string {
	if n == 0 {
		return "0"
	}
	var digits [20]byte
	i := len(digits)
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits[i:])
}
