package domain

import (
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// MaxActivations bounds how much history one catalogue accumulates.
const MaxActivations = 200

// Activation is one entry in the record of what the catalogue has said.
type Activation struct {
	importId    ImportId
	activatedBy string
	at          time.Time
	rollback    bool
}

func (a Activation) ImportId() ImportId  { return a.importId }
func (a Activation) ActivatedBy() string { return a.activatedBy }
func (a Activation) At() time.Time       { return a.at }
func (a Activation) WasRollback() bool   { return a.rollback }

// RehydrateActivation rebuilds one stored entry of the record.
func RehydrateActivation(id ImportId, activatedBy string, at time.Time, rollback bool) Activation {
	return Activation{importId: id, activatedBy: activatedBy, at: at.UTC(), rollback: rollback}
}

// Catalog is one tenant's product catalogue: a pointer at the import that is
// currently live, and the record of every import that has ever been live.
//
// The pointer lives here rather than on the import for one reason: switching it
// has to be a single write. An import that could mark itself active would make
// activation two writes, and a catalogue with no active version, or two, is
// reachable between them.
type Catalog struct {
	scope     sk.DataScope
	active    ImportId
	history   []Activation
	version   uint64
	createdAt time.Time
	updatedAt time.Time
}

// NewCatalog starts an empty catalogue. A tenant has one.
func NewCatalog(scope sk.DataScope, now time.Time) (*Catalog, error) {
	if err := requireTenantScope(scope); err != nil {
		return nil, err
	}
	at := now.UTC()
	return &Catalog{scope: scope, version: 1, createdAt: at, updatedAt: at}, nil
}

// RehydrateCatalog rebuilds a catalogue from storage.
func RehydrateCatalog(scope sk.DataScope, active ImportId, history []Activation, version uint64, createdAt, updatedAt time.Time) (*Catalog, error) {
	if err := requireTenantScope(scope); err != nil {
		return nil, err
	}
	if version == 0 {
		return nil, newError(CodeVersionConflict, "a stored catalogue has a version")
	}
	if len(history) > MaxActivations {
		return nil, newError(CodeImmutableVersion, "a stored catalogue holds more activations than one catalogue may accumulate")
	}
	if active.IsZero() != (len(history) == 0) {
		return nil, newError(CodeNotActivated,
			"a stored catalogue has an active version exactly when it has been activated at least once")
	}
	if !active.IsZero() && !history[len(history)-1].importId.Equal(active) {
		return nil, newError(CodeNotActivated,
			"a stored catalogue's active version is not the last thing it activated")
	}
	return &Catalog{
		scope: scope, active: active, history: append([]Activation{}, history...),
		version: version, createdAt: createdAt.UTC(), updatedAt: updatedAt.UTC(),
	}, nil
}

func (c *Catalog) Scope() sk.DataScope  { return c.scope }
func (c *Catalog) Active() ImportId     { return c.active }
func (c *Catalog) Version() uint64      { return c.version }
func (c *Catalog) CreatedAt() time.Time { return c.createdAt }
func (c *Catalog) UpdatedAt() time.Time { return c.updatedAt }

// History returns a copy of every activation, oldest first.
func (c *Catalog) History() []Activation { return append([]Activation{}, c.history...) }

// HasActivated reports whether this import was ever the live catalogue. Only
// such an import is a rollback target, because only such an import is frozen.
func (c *Catalog) HasActivated(id ImportId) bool {
	for _, a := range c.history {
		if a.importId.Equal(id) {
			return true
		}
	}
	return false
}

// Activate makes a validated import the live catalogue.
//
// It takes the import rather than its id so that the completeness rule is
// checked here, at the moment of the switch, against the actual aggregate. An
// activation that trusted a stored state field would activate whatever storage
// happened to say was validated.
//
// The import's own transition and the pointer switch happen together: this
// method is the only path to StateActivated, and it is one write.
func (c *Catalog) Activate(candidate *CatalogImport, actor string, now time.Time) ([]Event, error) {
	if candidate == nil {
		return nil, newError(CodeInvalidId, "activation names the import to make live")
	}
	if !candidate.Scope().Equal(c.scope) {
		return nil, newError(CodeInvalidScope, "a catalogue cannot activate another tenant's import")
	}
	if actor == "" {
		return nil, newError(CodeInvalidActor, "activation names who did it")
	}
	if candidate.Id().Equal(c.active) {
		return nil, newError(CodeIllegalTransition, "this import is already the live catalogue")
	}
	if len(c.history) >= MaxActivations {
		return nil, newError(CodeImmutableVersion,
			"a catalogue holds at most %d activations; beyond that its history is a new catalogue", MaxActivations)
	}
	replaced := c.active
	if err := candidate.markActivated(now); err != nil {
		return nil, err
	}
	c.point(candidate.Id(), actor, false, now)

	return []Event{ImportActivated{
		eventBase:    c.base(EventImportActivated, c.updatedAt, candidate.Id()),
		ImportId:     candidate.Id().String(),
		Vendor:       candidate.Vendor().String(),
		ProductCount: candidate.ProductCount(),
		SourceHash:   candidate.SourceHash().String(),
		Replaced:     replaced.String(),
		ActivatedBy:  actor,
	}}, nil
}

// RollBackTo returns the catalogue to a version that was live before.
//
// The target must be an import this catalogue actually activated. That is what
// makes the target immutable: an activated import is terminal, so what it says
// is exactly what it said when it was live. Rolling back to something merely
// validated would point the catalogue at a version nobody ever saw.
func (c *Catalog) RollBackTo(target ImportId, actor, reason string, now time.Time) ([]Event, error) {
	if actor == "" {
		return nil, newError(CodeInvalidActor, "a rollback names who did it")
	}
	if reason == "" {
		return nil, newError(CodeInvalidReason,
			"a rollback records why, because it is the record of a decision taken under pressure")
	}
	if target.IsZero() {
		return nil, newError(CodeInvalidId, "a rollback names the version to return to")
	}
	if c.active.IsZero() {
		return nil, newError(CodeNotActivated, "a catalogue that has never been activated has nothing to roll back to")
	}
	if target.Equal(c.active) {
		return nil, newError(CodeIllegalTransition, "the catalogue is already on that version")
	}
	if !c.HasActivated(target) {
		return nil, newError(CodeNotActivated,
			"a rollback target is a version this catalogue actually served; anything else was never seen and is not frozen")
	}
	if len(c.history) >= MaxActivations {
		return nil, newError(CodeImmutableVersion, "a catalogue holds at most %d activations", MaxActivations)
	}
	from := c.active
	c.point(target, actor, true, now)

	return []Event{
		RolledBack{
			eventBase: c.base(EventRolledBack, c.updatedAt, target),
			To:        target.String(), From: from.String(), Reason: reason, ActedBy: actor,
		},
		ImportActivated{
			eventBase:   c.base(EventImportActivated, c.updatedAt, target),
			ImportId:    target.String(),
			Replaced:    from.String(),
			ActivatedBy: actor,
			Rollback:    true,
		},
	}, nil
}

func (c *Catalog) point(to ImportId, actor string, rollback bool, now time.Time) {
	at := now.UTC()
	c.active = to
	c.history = append(c.history, Activation{importId: to, activatedBy: actor, at: at, rollback: rollback})
	c.version++
	c.updatedAt = at
}

func (c *Catalog) base(name string, at time.Time, subject ImportId) eventBase {
	return eventBase{
		name: name, scope: c.scope, aggregateType: AggregateCatalog,
		aggregate: subject.String(), version: c.version, at: at,
	}
}
