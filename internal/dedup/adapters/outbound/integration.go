package outbound

import (
	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// This file is the boundary between what Duplicate resolution says to itself
// and what it says to other contexts.
//
// The context produces eight domain events. The integration catalogue gives it
// one fact: a pass finished, as COMPLETED or FAILED (EVT-DED-001). Both terminal
// events map to it; everything else stays local, and that is a deliberate
// reading of the catalogue rather than an omission.
//
// In particular a model's proposal is not published. A suggestion that crossed
// a context boundary would be acted on somewhere, and the whole point of this
// context is that a machine's opinion is a question put to a person, not an
// input another service may consume.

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

	var payload events.DedupRunCompletedV1
	switch fact := e.(type) {
	case domain.RunCompleted:
		payload = events.DedupRunCompletedV1{
			RunId:          fact.AggregateId(),
			ThresholdBits:  fact.ThresholdBits,
			CandidateCount: fact.CandidateCount,
			ClusterCount:   fact.ClusterCount,
			DuplicateCount: fact.DuplicateCount,
			Outcome:        domain.StateCompleted.String(),
		}
	case domain.RunFailed:
		// A failed pass decided nothing, so its cluster and duplicate counts
		// are zero. The reason is validated against the closed domain enum
		// (never input or article text), which is why it may travel under the
		// "internal" classification.
		if !fact.Reason.IsValid() {
			return Publication{}, false, &KeyError{
				detail: "a failed dedup fact carries a reason outside the closed failure vocabulary",
			}
		}
		payload = events.DedupRunCompletedV1{
			RunId:          fact.AggregateId(),
			ThresholdBits:  fact.ThresholdBits,
			CandidateCount: fact.CandidateCount,
			Outcome:        domain.StateFailed.String(),
			TerminalReason: fact.Reason.String(),
		}
	default:
		return Publication{}, false, nil
	}
	return Publication{
		Envelope: events.Envelope{
			EventId:       eventId,
			EventType:     events.DedupRunCompleted,
			SchemaVersion: events.SchemaVersion,
			Scope: events.Scope{
				Kind: "tenant", TenantId: tenant.String(), TenantEpoch: origin.TenantEpoch,
			},
			Authority:        events.Authority{Context: "dedup", Epoch: origin.AuthorityEpoch},
			Routing:          events.Routing{ProducerCellId: origin.Placement},
			AggregateType:    domain.AggregateRun,
			AggregateId:      e.AggregateId(),
			AggregateVersion: e.AggregateVersion(),
			OccurredAt:       e.OccurredAt().UTC(),
			Producer:         "dedup",
			// A pass ends once, as completed or as failed and never both (the
			// run's transition table), so the run id alone identifies the fact:
			// a redelivered ending is the same fact, not a second one.
			IdempotencyKey:     e.AggregateId(),
			DataClassification: "internal",
		},
		Payload: payload,
	}, true, nil
}
