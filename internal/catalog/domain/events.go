package domain

import (
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Event is a fact this context produces. Every event carries its scope, so a
// consumer never infers which tenant a fact belongs to from a queue it happens
// to trust.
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

// Aggregate type names, carried on every fact so one stream stays readable.
const (
	AggregateImport  = "CatalogImport"
	AggregateCatalog = "Catalog"
)

// Event names.
const (
	EventImportRequested = "catalog.import.requested.v1"
	EventChunkRead       = "catalog.import.chunk_read.v1"
	EventChunkFailed     = "catalog.import.chunk_failed.v1"
	EventImportValidated = "catalog.import.validated.v1"
	EventImportRejected  = "catalog.import.rejected.v1"

	EventImportActivated = "catalog.import.activated.v1"
	EventRolledBack      = "catalog.version.rolled_back.v1"
)

// ImportRequested records a vendor file offered for loading.
type ImportRequested struct {
	eventBase
	Vendor      string
	SourceHash  string
	ChunkCount  uint32
	RequestedBy string
}

// ChunkRead records one part read and checked, and how many remain.
type ChunkRead struct {
	eventBase
	Chunk        uint32
	ProductCount int
	Remaining    uint32
}

// ChunkFailed records one part that could not be read, and why.
type ChunkFailed struct {
	eventBase
	Chunk   uint32
	Problem string
}

// ImportValidated records a file complete and well formed. It is not visible
// yet: that is the catalogue's decision.
type ImportValidated struct {
	eventBase
	ProductCount int
	ChunkCount   uint32
}

// ImportRejected records an import that will never be activated.
type ImportRejected struct {
	eventBase
	Reason string
}

// ImportActivated is EVT-CAT-001: this import is now what the catalogue says.
//
// It carries counts and the version it replaced, not the products. A consumer
// that needs the products reads them; putting a whole catalogue on the bus
// would make an unbounded payload out of a fact whose purpose is to say that
// the catalogue changed.
type ImportActivated struct {
	eventBase
	ImportId     string
	Vendor       string
	ProductCount int
	SourceHash   string
	Replaced     string
	ActivatedBy  string
	// Rollback is true when this activation restored an earlier version rather
	// than promoting a new one. The two mean different things to anyone
	// watching, so the fact keeps them apart.
	Rollback bool
}

// RolledBack records the catalogue being returned to an earlier version, as a
// separate local fact alongside the activation the outside world sees.
type RolledBack struct {
	eventBase
	To      string
	From    string
	Reason  string
	ActedBy string
}
