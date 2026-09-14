package domain

import (
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Event is a fact this context produces.
//
// Every event carries its scope, so a consumer never infers which tenant a fact
// belongs to from a queue it happens to trust. Delivery is at least once and
// consumers are idempotent; nothing here promises otherwise.
type Event interface {
	EventName() string
	Scope() sk.DataScope
	AggregateType() string
	AggregateId() string
	AggregateVersion() uint64
	OccurredAt() time.Time
}

type eventBase struct {
	name          string
	scope         sk.DataScope
	aggregateType string
	aggregate     string
	version       uint64
	at            time.Time
}

func (e eventBase) EventName() string        { return e.name }
func (e eventBase) Scope() sk.DataScope      { return e.scope }
func (e eventBase) AggregateType() string    { return e.aggregateType }
func (e eventBase) AggregateId() string      { return e.aggregate }
func (e eventBase) AggregateVersion() uint64 { return e.version }
func (e eventBase) OccurredAt() time.Time    { return e.at }

// Aggregate names carried on every fact so one stream stays readable.
const (
	AggregateProduct      = "Product"
	AggregateImport       = "CatalogImport"
	AggregateMigrationRun = "ReclassificationRun"
)

// Event names. Adding a field is a minor change; removing or re-meaning one
// needs a new major version and a new name.
//
// EventProductChanged is EVT-CAT-001 as the bill of materials names it. The
// others are this context's own, and none of them leaves the platform: a
// consumer that needs "something about this product changed" subscribes to
// EVT-CAT-001 and does not have to learn this context's internal vocabulary.
const (
	EventProductChanged      = "catalog.product.changed.v1"
	EventProductCreated      = "catalog.product.created.v1"
	EventProductReclassified = "catalog.product.reclassified.v1"
	EventProductRepriced     = "catalog.product.repriced.v1"
	EventProductRestocked    = "catalog.product.restocked.v1"
	EventProductDiscontinued = "catalog.product.discontinued.v1"
	EventImportAccepted      = "catalog.import.accepted.v1"
	EventImportApplied       = "catalog.import.applied.v1"
	EventImportRejected      = "catalog.import.rejected.v1"
	EventMigrationApplied    = "catalog.migration.applied.v1"
	EventMigrationRolledBack = "catalog.migration.rolled-back.v1"
)

func productEvent(name string, p *Product, at time.Time) Event {
	return eventBase{
		name:          name,
		scope:         p.scope,
		aggregateType: AggregateProduct,
		aggregate:     p.id.String(),
		version:       p.version,
		at:            at.UTC(),
	}
}
