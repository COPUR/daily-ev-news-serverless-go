package domain

// ProductState is where a product sits in its life.
//
// The table below is the whole specification: a pair absent from it is illegal,
// including every self-transition. A retried command is therefore refused
// rather than absorbed, so a caller never believes a product moved when it did
// not — and a bulk reclassification cannot produce rollback evidence that would
// restore a value the product already had.
type ProductState string

const (
	// StateActive is sold and stocked. Everything is permitted here.
	StateActive ProductState = "ACTIVE"
	// StateDiscontinued is withdrawn from sale. Its record and its history stay
	// readable, because a catalogue that forgets what it used to sell cannot
	// answer a question about an order that was placed.
	StateDiscontinued ProductState = "DISCONTINUED"
)

// AllProductStates returns every state in lifecycle order.
func AllProductStates() []ProductState { return []ProductState{StateActive, StateDiscontinued} }

var productTransitions = map[ProductState]map[ProductState]struct{}{
	StateActive: {
		StateDiscontinued: {},
	},
	// Discontinued is terminal. Reinstating a withdrawn line is a new product
	// with its own identity rather than a resurrection, because the thing being
	// sold again is rarely the thing that was withdrawn.
	StateDiscontinued: {},
}

func (s ProductState) canMoveTo(next ProductState) bool {
	_, ok := productTransitions[s][next]
	return ok
}

// ImportState is where a catalogue import run sits.
type ImportState string

const (
	// ImportAccepted has a validated object reference and has not yet run.
	ImportAccepted ImportState = "ACCEPTED"
	// ImportApplied finished and names what it changed.
	ImportApplied ImportState = "APPLIED"
	// ImportRejected failed validation and changed nothing.
	ImportRejected ImportState = "REJECTED"
)

var importTransitions = map[ImportState]map[ImportState]struct{}{
	ImportAccepted: {
		ImportApplied:  {},
		ImportRejected: {},
	},
	ImportApplied:  {},
	ImportRejected: {},
}

func (s ImportState) canMoveTo(next ImportState) bool {
	_, ok := importTransitions[s][next]
	return ok
}

// MigrationState is where a reclassification run sits.
type MigrationState string

const (
	// MigrationApplied has changed products and can still be rolled back.
	MigrationApplied MigrationState = "APPLIED"
	// MigrationRolledBack has been undone. It is terminal: rolling back a
	// rollback would make the evidence trail ambiguous about what is in force.
	MigrationRolledBack MigrationState = "ROLLED_BACK"
)

var migrationTransitions = map[MigrationState]map[MigrationState]struct{}{
	MigrationApplied:    {MigrationRolledBack: {}},
	MigrationRolledBack: {},
}

func (s MigrationState) canMoveTo(next MigrationState) bool {
	_, ok := migrationTransitions[s][next]
	return ok
}
