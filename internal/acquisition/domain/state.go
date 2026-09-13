package domain

// RunState is where an acquisition run sits.
//
// As with the editorial lifecycle, the table below is the whole specification:
// a pair absent from it is illegal, including every self-transition, so a
// retried command is refused rather than absorbed and an operator never
// believes a run advanced when it did not.
type RunState string

const (
	// StateAccepted is a run that has been admitted but has fetched nothing.
	StateAccepted RunState = "ACCEPTED"
	// StateFetching is a run that is reading from the source.
	StateFetching RunState = "FETCHING"
	// StateCompleted is a run that finished and whose receipts are final.
	StateCompleted RunState = "COMPLETED"
	// StateFailed is a run that stopped for a recorded reason. Its receipts up
	// to that point remain valid: what was collected was collected.
	StateFailed RunState = "FAILED"
)

// AllRunStates returns every state in lifecycle order.
func AllRunStates() []RunState {
	return []RunState{StateAccepted, StateFetching, StateCompleted, StateFailed}
}

// runTransitions is the specification.
var runTransitions = map[RunState]map[RunState]struct{}{
	StateAccepted: {
		StateFetching: {},
		// A run can fail before it reads anything: the source may be
		// unreachable, or its policy may have been disabled in between.
		StateFailed: {},
	},
	StateFetching: {
		StateCompleted: {},
		StateFailed:    {},
	},
	// Both terminal. A run is immutable evidence once it ends; another attempt
	// is another run with its own identity.
	StateCompleted: {},
	StateFailed:    {},
}

// IsTerminal reports whether a run has ended.
func (s RunState) IsTerminal() bool { return s == StateCompleted || s == StateFailed }

// CheckRunTransition returns a typed error for an illegal pair, naming both
// states so a reviewer can see what was attempted.
func CheckRunTransition(from, to RunState) error {
	if _, ok := runTransitions[from][to]; !ok {
		return newError(CodeIllegalTransition, "an acquisition run cannot move from %s to %s", from, to)
	}
	return nil
}

// ParseRunState validates a state read back from storage or a contract.
func ParseRunState(raw string) (RunState, error) {
	s := RunState(raw)
	if _, ok := runTransitions[s]; !ok {
		return "", newError(CodeUnknownState, "an acquisition run state is not one of the four known states")
	}
	return s, nil
}

func (s RunState) String() string { return string(s) }
