package outbound

import (
	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// This file is the boundary between what Acquisition says to itself and what it
// says to other contexts.
//
// The context produces thirteen domain events. The integration catalogue gives
// it two facts, and only those cross a context boundary: a raw item was
// accepted, and a run finished. Everything else, including every policy change,
// stays local: what a tenant decided about a source is that tenant's business,
// and exporting it would make an administrative step another context's
// dependency.
//
// Unlike Content, both catalogued facts are emittable here, because the
// aggregates hold everything the payloads name.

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
		// Platform facts about source definitions are not in the catalogue:
		// a tenant learns a definition changed by re-subscribing, deliberately.
		return Publication{}, false, nil
	}
	if eventId == "" {
		return Publication{}, false, &KeyError{detail: "an integration fact needs a stable event id"}
	}
	if origin.Placement == "" {
		return Publication{}, false, &KeyError{detail: "an integration fact names the cell that produced it"}
	}

	base := func(eventType, aggregateType, idempotencyKey string) events.Envelope {
		return events.Envelope{
			EventId:       eventId,
			EventType:     eventType,
			SchemaVersion: events.SchemaVersion,
			Scope: events.Scope{
				Kind: "tenant", TenantId: tenant.String(), TenantEpoch: origin.TenantEpoch,
			},
			Authority:          events.Authority{Context: "acquisition", Epoch: origin.AuthorityEpoch},
			Routing:            events.Routing{ProducerCellId: origin.Placement},
			AggregateType:      aggregateType,
			AggregateId:        e.AggregateId(),
			AggregateVersion:   e.AggregateVersion(),
			OccurredAt:         e.OccurredAt().UTC(),
			Producer:           "acquisition",
			IdempotencyKey:     idempotencyKey,
			DataClassification: "internal",
		}
	}

	switch v := e.(type) {
	case domain.RawItemAccepted:
		// The idempotency key is the run and the source item: the same item
		// collected in the same run is the same fact however often it is
		// redelivered, and the source's own id is what makes it identifiable.
		return Publication{
			Envelope: base(events.RawItemAccepted, "RawItemReceipt", v.RunId.String()+"#"+v.SourceItemId),
			Payload: events.RawItemAcceptedV1{
				RawItemId:      v.RawItemId.String(),
				RunId:          v.RunId.String(),
				SourcePolicyId: v.PolicyId.String(),
				SourceItemId:   v.SourceItemId,
				ContentHash:    v.ContentHash.String(),
				ObjectClass:    v.ObjectClass,
				FetchedAt:      v.FetchedAt.UTC(),
				Locale:         v.Language.String(),
			},
		}, true, nil

	case domain.RunFinished:
		return Publication{
			Envelope: base(events.AcquisitionRunCompleted, "AcquisitionRun", v.AggregateId()+"#"+v.Outcome.String()),
			Payload: events.AcquisitionRunCompletedV1{
				RunId:          v.AggregateId(),
				SourcePolicyId: v.PolicyId.String(),
				PolicyVersion:  v.PolicyVersion,
				ItemCount:      v.ItemCount,
				Outcome:        v.Outcome.String(),
				TerminalReason: v.TerminalReason,
			},
		}, true, nil
	}
	return Publication{}, false, nil
}
