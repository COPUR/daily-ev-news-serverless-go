package domain

import (
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// MaxProductsPerRun bounds one reclassification run.
//
// It is a blast-radius bound rather than a storage one: a run larger than this
// is a filter that matched more than its author meant, and the rollback for it
// would be just as large.
const MaxProductsPerRun = 10_000

// CatalogImport is one catalogue import run.
//
// It never holds the rows. The payload arrives through the bounded upload flow
// and this aggregate holds only the object reference and the hash it was
// accepted under, which is what lets the worker prove later that the bytes it
// read are the bytes the tenant asked to import. A file swapped after
// acceptance is caught rather than imported.
type CatalogImport struct {
	scope    sk.DataScope
	id       ImportId
	object   ObjectRef
	actor    string
	state    ImportState
	affected int
	reason   Reason
	version  uint64
}

// AcceptImport records that an import was accepted for one object.
func AcceptImport(scope sk.DataScope, id ImportId, object ObjectRef, actor string, at time.Time) (*CatalogImport, []Event, error) {
	if err := scope.Validate(); err != nil {
		return nil, nil, newError(CodeInvalidImport, "an import is accepted inside a scope: %v", err)
	}
	if id.IsZero() {
		return nil, nil, newError(CodeInvalidId, "an import needs an identity")
	}
	if object.IsZero() {
		return nil, nil, newError(CodeInvalidObjectRef, "an import names the object it will read")
	}
	trimmed, err := requireActor(actor)
	if err != nil {
		return nil, nil, err
	}

	run := &CatalogImport{
		scope:   scope,
		id:      id,
		object:  object,
		actor:   trimmed,
		state:   ImportAccepted,
		version: 1,
	}
	return run, []Event{run.event(EventImportAccepted, at)}, nil
}

func (r *CatalogImport) event(name string, at time.Time) Event {
	return eventBase{
		name:          name,
		scope:         r.scope,
		aggregateType: AggregateImport,
		aggregate:     r.id.String(),
		version:       r.version,
		at:            at.UTC(),
	}
}

// Scope returns the scope this import belongs to.
func (r *CatalogImport) Scope() sk.DataScope { return r.scope }

// Id returns the import identity.
func (r *CatalogImport) Id() ImportId { return r.id }

// Object returns the reference and hash the import was accepted for.
func (r *CatalogImport) Object() ObjectRef { return r.object }

// Actor returns the subject that requested the import.
func (r *CatalogImport) Actor() string { return r.actor }

// State returns the run's position.
func (r *CatalogImport) State() ImportState { return r.state }

// ProductsAffected returns how many products the run changed.
func (r *CatalogImport) ProductsAffected() int { return r.affected }

// RejectionReason returns why a rejected import was rejected.
func (r *CatalogImport) RejectionReason() Reason { return r.reason }

// Version returns the aggregate version.
func (r *CatalogImport) Version() uint64 { return r.version }

// AssertScope refuses any scope but this import's own.
func (r *CatalogImport) AssertScope(scope sk.DataScope) error {
	if err := scope.Validate(); err != nil {
		return newError(CodeScopeMismatch, "the asserted scope is not usable: %v", err)
	}
	if !r.scope.Equal(scope) {
		return newError(CodeScopeMismatch, "this import belongs to another scope")
	}
	return nil
}

func (r *CatalogImport) copy() *CatalogImport {
	next := *r
	next.version = r.version + 1
	return &next
}

// Apply records that the import ran and what it changed.
//
// The caller passes the hash of the bytes it actually read. It has to match the
// hash the import was accepted under, or this is a different file than the one
// the tenant approved.
func (r *CatalogImport) Apply(read sk.ContentHash, affected int, expected uint64, at time.Time) (*CatalogImport, []Event, error) {
	if r.version != expected {
		return nil, nil, newError(CodeVersionConflict, "import is at version %d, command expected %d", r.version, expected)
	}
	if !r.state.canMoveTo(ImportApplied) {
		return nil, nil, newError(CodeInvalidTransition, "an import in %s cannot be applied", r.state)
	}
	if !r.object.Hash().Equal(read) {
		return nil, nil, newError(CodeHashMismatch, "the bytes read are not the bytes this import was accepted for")
	}
	if affected < 0 {
		return nil, nil, newError(CodeInvalidImport, "an import cannot affect a negative number of products")
	}

	next := r.copy()
	next.state = ImportApplied
	next.affected = affected
	return next, []Event{next.event(EventImportApplied, at)}, nil
}

// Reject records that the import was refused and changed nothing.
func (r *CatalogImport) Reject(reason Reason, expected uint64, at time.Time) (*CatalogImport, []Event, error) {
	if r.version != expected {
		return nil, nil, newError(CodeVersionConflict, "import is at version %d, command expected %d", r.version, expected)
	}
	if !r.state.canMoveTo(ImportRejected) {
		return nil, nil, newError(CodeInvalidTransition, "an import in %s cannot be rejected", r.state)
	}
	if reason.IsZero() {
		return nil, nil, newError(CodeInvalidReason, "a rejected import says why")
	}

	next := r.copy()
	next.state = ImportRejected
	next.reason = reason
	next.affected = 0
	return next, []Event{next.event(EventImportRejected, at)}, nil
}

// ReclassificationRun is one governed bulk category change and the evidence
// needed to undo it.
//
// It names both ends, the actor, the reason and every product it touched. The
// product list is what makes the rollback exact: without it a rollback would
// have to re-run the filter, and a filter re-run later matches a different set.
type ReclassificationRun struct {
	scope    sk.DataScope
	id       MigrationRunId
	from     ReferenceRef
	to       ReferenceRef
	products []ProductId
	actor    string
	reason   Reason
	state    MigrationState
	version  uint64
}

// ApplyReclassification records a bulk category change.
func ApplyReclassification(
	scope sk.DataScope,
	id MigrationRunId,
	from, to ReferenceRef,
	products []ProductId,
	actor string,
	reason Reason,
	at time.Time,
) (*ReclassificationRun, []Event, error) {
	if err := scope.Validate(); err != nil {
		return nil, nil, newError(CodeInvalidMigration, "a run is applied inside a scope: %v", err)
	}
	if id.IsZero() {
		return nil, nil, newError(CodeInvalidId, "a run needs an identity")
	}
	if from.IsZero() || to.IsZero() {
		return nil, nil, newError(CodeInvalidReference, "a run names both categories")
	}
	if from.Equal(to) {
		return nil, nil, newError(CodeInvalidMigration, "a run from a category to itself changes nothing")
	}
	trimmed, err := requireActor(actor)
	if err != nil {
		return nil, nil, err
	}
	if reason.IsZero() {
		return nil, nil, newError(CodeInvalidReason, "a run records why it was issued")
	}
	if len(products) == 0 {
		return nil, nil, newError(CodeInvalidMigration, "a run that moved nothing is a filter that matched nothing")
	}
	if len(products) > MaxProductsPerRun {
		return nil, nil, newError(CodeInvalidMigration, "a run touches at most %d products", MaxProductsPerRun)
	}
	seen := make(map[string]struct{}, len(products))
	for _, product := range products {
		if product.IsZero() {
			return nil, nil, newError(CodeInvalidId, "a run names each product it touched")
		}
		if _, duplicate := seen[product.String()]; duplicate {
			return nil, nil, newError(CodeInvalidMigration, "product %s appears twice in one run", product)
		}
		seen[product.String()] = struct{}{}
	}

	run := &ReclassificationRun{
		scope:    scope,
		id:       id,
		from:     from,
		to:       to,
		products: append([]ProductId(nil), products...),
		actor:    trimmed,
		reason:   reason,
		state:    MigrationApplied,
		version:  1,
	}
	return run, []Event{run.event(EventMigrationApplied, at)}, nil
}

func (m *ReclassificationRun) event(name string, at time.Time) Event {
	return eventBase{
		name:          name,
		scope:         m.scope,
		aggregateType: AggregateMigrationRun,
		aggregate:     m.id.String(),
		version:       m.version,
		at:            at.UTC(),
	}
}

// Scope returns the scope this run belongs to.
func (m *ReclassificationRun) Scope() sk.DataScope { return m.scope }

// Id returns the run identity.
func (m *ReclassificationRun) Id() MigrationRunId { return m.id }

// From returns the category the run moved products out of.
func (m *ReclassificationRun) From() ReferenceRef { return m.from }

// To returns the category the run moved products into.
func (m *ReclassificationRun) To() ReferenceRef { return m.to }

// Products returns a copy of the products the run touched.
func (m *ReclassificationRun) Products() []ProductId {
	return append([]ProductId(nil), m.products...)
}

// Actor returns the subject that issued the run.
func (m *ReclassificationRun) Actor() string { return m.actor }

// Reason returns why the run was issued.
func (m *ReclassificationRun) Reason() Reason { return m.reason }

// State returns whether the run is still in force.
func (m *ReclassificationRun) State() MigrationState { return m.state }

// Version returns the aggregate version.
func (m *ReclassificationRun) Version() uint64 { return m.version }

// AssertScope refuses any scope but this run's own.
func (m *ReclassificationRun) AssertScope(scope sk.DataScope) error {
	if err := scope.Validate(); err != nil {
		return newError(CodeScopeMismatch, "the asserted scope is not usable: %v", err)
	}
	if !m.scope.Equal(scope) {
		return newError(CodeScopeMismatch, "this run belongs to another scope")
	}
	return nil
}

// RollBack marks the run undone.
//
// Rolling back a rollback is refused: the evidence trail has to stay
// unambiguous about which classification is in force, and a second reversal
// would make "rolled back" mean two different things depending on how many
// times it had happened.
func (m *ReclassificationRun) RollBack(actor string, reason Reason, expected uint64, at time.Time) (*ReclassificationRun, []Event, error) {
	if m.version != expected {
		return nil, nil, newError(CodeVersionConflict, "run is at version %d, command expected %d", m.version, expected)
	}
	if m.state == MigrationRolledBack {
		return nil, nil, newError(CodeAlreadyRolledBack, "this run has already been rolled back")
	}
	if !m.state.canMoveTo(MigrationRolledBack) {
		return nil, nil, newError(CodeInvalidTransition, "a run in %s cannot be rolled back", m.state)
	}
	if _, err := requireActor(actor); err != nil {
		return nil, nil, err
	}
	if reason.IsZero() {
		return nil, nil, newError(CodeInvalidReason, "a rollback records why it was issued")
	}

	next := *m
	next.products = append([]ProductId(nil), m.products...)
	next.version = m.version + 1
	next.state = MigrationRolledBack
	return &next, []Event{next.event(EventMigrationRolledBack, at)}, nil
}
