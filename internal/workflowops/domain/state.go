package domain

// RunState is where a pipeline run sits.
//
// The table below is the whole specification: a pair absent from it is illegal,
// including every self-transition, so a retried command is refused rather than
// absorbed.
//
// The table also carries a property the transitions alone do not: from every
// non-terminal state a terminal state is reachable. A run that could reach a
// state with no way out would be a run an operator has to go and kill by hand,
// and the documented invariant is that every run reaches a terminal or review
// state. `TestEveryRunCanReachATerminalState` checks it over the whole table
// rather than trusting the reading.
type RunState string

const (
	// StateAccepted is admitted and has not started.
	StateAccepted RunState = "ACCEPTED"
	// StateRunning is working on its current stage.
	StateRunning RunState = "RUNNING"
	// StateAwaitingReview is resting at a stage that needs a person. This is a
	// resting state, not a stuck one.
	StateAwaitingReview RunState = "AWAITING_REVIEW"
	// StateStalled is a stage attempt that did not succeed, with attempts left.
	// It exists so that a retry is a transition somebody can see rather than a
	// loop inside a stage that nothing records.
	StateStalled RunState = "STALLED"
	// StateCompleted finished every stage.
	StateCompleted RunState = "COMPLETED"
	// StateFailed stopped for a recorded reason.
	StateFailed RunState = "FAILED"
	// StateAbandoned was ended by a person without finishing. It is distinct
	// from failure: nothing went wrong, someone decided to stop.
	StateAbandoned RunState = "ABANDONED"
)

// AllRunStates returns every state in lifecycle order.
func AllRunStates() []RunState {
	return []RunState{StateAccepted, StateRunning, StateStalled, StateAwaitingReview, StateCompleted, StateFailed, StateAbandoned}
}

var transitions = map[RunState]map[RunState]struct{}{
	StateAccepted: {
		StateRunning:   {},
		StateFailed:    {},
		StateAbandoned: {},
	},
	StateRunning: {
		StateAwaitingReview: {},
		StateStalled:        {},
		StateCompleted:      {},
		StateFailed:         {},
		StateAbandoned:      {},
	},
	StateStalled: {
		// Retry, or end. There is no third option, which is what keeps a
		// stalled run from becoming a run nobody is told about.
		StateRunning:   {},
		StateFailed:    {},
		StateAbandoned: {},
	},
	StateAwaitingReview: {
		// A person's decision resumes the run, or ends it. Both are explicit.
		StateRunning:   {},
		StateAbandoned: {},
		StateFailed:    {},
	},
	// All terminal. A finished run is evidence; another attempt is another run.
	StateCompleted: {},
	StateFailed:    {},
	StateAbandoned: {},
}

// IsTerminal reports whether a run has ended.
func (s RunState) IsTerminal() bool {
	return s == StateCompleted || s == StateFailed || s == StateAbandoned
}

// CheckTransition returns a typed error for an illegal pair, naming both states
// so a reviewer can see what was attempted.
func CheckTransition(from, to RunState) error {
	if _, ok := transitions[from][to]; !ok {
		return newError(CodeIllegalTransition, "a pipeline run cannot move from %s to %s", from, to)
	}
	return nil
}

// ParseRunState validates a state read back from storage or a contract.
func ParseRunState(raw string) (RunState, error) {
	s := RunState(raw)
	if _, ok := transitions[s]; !ok {
		return "", newError(CodeUnknownState, "a pipeline run state is not one of the %d known states", len(transitions))
	}
	return s, nil
}

// ReachableFrom returns the states one transition away. It is exported so the
// reachability property can be checked from outside the package, over the same
// table the aggregate uses rather than a copy of it.
func ReachableFrom(s RunState) []RunState {
	out := make([]RunState, 0, len(transitions[s]))
	for _, candidate := range AllRunStates() {
		if _, ok := transitions[s][candidate]; ok {
			out = append(out, candidate)
		}
	}
	return out
}

func (s RunState) String() string { return string(s) }
