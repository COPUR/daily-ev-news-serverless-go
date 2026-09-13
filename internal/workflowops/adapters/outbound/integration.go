package outbound

import (
	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

// This file is the boundary between what Workflow operations says to itself and
// what it says to other contexts.
//
// Two of its three facts are catalogued: EVT-WFL-001 and EVT-WFL-002. The
// acceptance of a run stays local, because a run that has been admitted and has
// done nothing is not yet news.

// Publication is one fact ready for the bus: the envelope and its payload.
type Publication struct {
	Envelope events.Envelope
	Payload  any
}

// Origin is the provenance a fact needs and an aggregate does not hold.
type Origin struct {
	Placement      string
	AuthorityEpoch uint64
	TenantEpoch    uint64
}

// ToIntegrationEvent translates one domain event into the integration fact it
// implies, if any.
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

	base := func(eventType, idempotencyKey string) events.Envelope {
		return events.Envelope{
			EventId:       eventId,
			EventType:     eventType,
			SchemaVersion: events.SchemaVersion,
			Scope: events.Scope{
				Kind: "tenant", TenantId: tenant.String(), TenantEpoch: origin.TenantEpoch,
			},
			Authority:          events.Authority{Context: "workflow", Epoch: origin.AuthorityEpoch},
			Routing:            events.Routing{ProducerCellId: origin.Placement},
			AggregateType:      domain.AggregatePipelineRun,
			AggregateId:        e.AggregateId(),
			AggregateVersion:   e.AggregateVersion(),
			OccurredAt:         e.OccurredAt().UTC(),
			Producer:           "workflow",
			IdempotencyKey:     idempotencyKey,
			DataClassification: "internal",
		}
	}

	switch v := e.(type) {
	case domain.RunProgressed:
		// The aggregate version is monotonic, so run plus version identifies
		// this movement: a redelivery is the same fact, not a second move.
		return Publication{
			Envelope: base(events.PipelineRunProgressed, v.AggregateId()+"#"+itoa(v.AggregateVersion())),
			Payload: events.PipelineRunProgressedV1{
				RunId: v.AggregateId(), From: v.From.String(), To: v.To.String(),
				State: v.State.String(), Attempt: v.Attempt, Retry: v.Retry,
			},
		}, true, nil

	case domain.RunTerminated:
		// A run ends once, so the run id alone identifies the fact.
		return Publication{
			Envelope: base(events.PipelineRunTerminated, v.AggregateId()),
			Payload: events.PipelineRunTerminatedV1{
				RunId: v.AggregateId(), Outcome: v.Outcome.String(),
				LastStage: v.LastStage.String(), Reason: v.Reason, EndedBy: v.EndedBy,
			},
		}, true, nil
	}
	return Publication{}, false, nil
}

// itoa renders a version without pulling in a formatting dependency for one call.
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
