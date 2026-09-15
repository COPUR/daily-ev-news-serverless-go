package domain

// ImportState is where one import sits.
//
// The table below is the whole specification: a pair absent from it is illegal,
// including every self-transition, so a retried command is refused rather than
// absorbed.
type ImportState string

const (
	// StateReceived has a source file and no chunks read yet.
	StateReceived ImportState = "RECEIVED"
	// StateValidating is reading and checking the file's chunks.
	StateValidating ImportState = "VALIDATING"
	// StateValidated has every declared chunk read and checked. It is ready to
	// be activated and nobody can see it yet.
	StateValidated ImportState = "VALIDATED"
	// StateActivated has been the catalogue at least once. Its contents are
	// immutable from this point, which is what makes it a rollback target.
	StateActivated ImportState = "ACTIVATED"
	// StateRejected stopped for a recorded reason and will never be activated.
	StateRejected ImportState = "REJECTED"
)

// AllImportStates returns every state in lifecycle order.
func AllImportStates() []ImportState {
	return []ImportState{StateReceived, StateValidating, StateValidated, StateActivated, StateRejected}
}

var transitions = map[ImportState]map[ImportState]struct{}{
	StateReceived: {
		StateValidating: {},
		StateRejected:   {},
	},
	StateValidating: {
		StateValidated: {},
		StateRejected:  {},
	},
	StateValidated: {
		StateActivated: {},
		// A validated import can still be rejected: validation says the file is
		// well formed, not that anyone wants it live.
		StateRejected: {},
	},
	// Activated is terminal, and that is the point. An activated version is a
	// rollback target, and a target that could change is not one. Superseding
	// it is another import becoming active, which does not touch this one.
	StateActivated: {},
	StateRejected:  {},
}

// IsTerminal reports whether an import has reached its final state.
func (s ImportState) IsTerminal() bool { return s == StateActivated || s == StateRejected }

// IsVisible reports whether anyone outside this context can see the import's
// products. Only an activated import is visible, and only while it is the
// active version, which the catalogue decides rather than the import.
func (s ImportState) IsVisible() bool { return s == StateActivated }

// CheckTransition returns a typed error for an illegal pair, naming both states
// so a reviewer can see what was attempted.
func CheckTransition(from, to ImportState) error {
	if _, ok := transitions[from][to]; !ok {
		return newError(CodeIllegalTransition, "a catalogue import cannot move from %s to %s", from, to)
	}
	return nil
}

// ParseImportState validates a state read back from storage or a contract.
func ParseImportState(raw string) (ImportState, error) {
	s := ImportState(raw)
	if _, ok := transitions[s]; !ok {
		return "", newError(CodeUnknownState, "a catalogue import state is not one of the %d known states", len(transitions))
	}
	return s, nil
}

func (s ImportState) String() string { return string(s) }
