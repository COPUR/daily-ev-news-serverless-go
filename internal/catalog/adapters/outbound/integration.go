package outbound

import (
	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// This file is the boundary between what Product catalog says to itself and
// what it says to other contexts.
//
// The context produces seven domain events. The integration catalogue gives it
// one fact: an import became the live catalogue. Requesting, chunking,
// validating and rejecting all stay local, because they are steps toward a
// catalogue rather than a catalogue.
//
// The access plan also lists a per-product `catalog.product.changed` fact. It is
// deliberately not emitted here, and ADR-0028 records why: a fact per product
// for a whole import is an unbounded fan-out of internal steps, and an
// activation already tells a read model everything changed. The plan's row is
// amended rather than left contradicting the integration catalogue.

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

	activated, ok := e.(domain.ImportActivated)
	if !ok {
		return Publication{}, false, nil
	}
	return Publication{
		Envelope: events.Envelope{
			EventId:       eventId,
			EventType:     events.CatalogImportActivated,
			SchemaVersion: events.SchemaVersion,
			Scope: events.Scope{
				Kind: "tenant", TenantId: tenant.String(), TenantEpoch: origin.TenantEpoch,
			},
			Authority:        events.Authority{Context: "catalog", Epoch: origin.AuthorityEpoch},
			Routing:          events.Routing{ProducerCellId: origin.Placement},
			AggregateType:    domain.AggregateCatalog,
			AggregateId:      activated.AggregateId(),
			AggregateVersion: activated.AggregateVersion(),
			OccurredAt:       activated.OccurredAt().UTC(),
			Producer:         "catalog",
			// The catalogue's version is monotonic and one activation moves it
			// once, so the pair identifies this activation. The import id alone
			// would not: rolling back to a version activates it a second time.
			IdempotencyKey:     activated.AggregateId() + "#" + itoa(activated.AggregateVersion()),
			DataClassification: "internal",
		},
		Payload: events.CatalogImportActivatedV1{
			ImportId:     activated.ImportId,
			Vendor:       activated.Vendor,
			ProductCount: activated.ProductCount,
			SourceHash:   activated.SourceHash,
			Replaced:     activated.Replaced,
			ActivatedBy:  activated.ActivatedBy,
			Rollback:     activated.Rollback,
		},
	}, true, nil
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
