package domain

// DocumentState is where a newsletter sits.
//
// The table below is the whole specification: a pair absent from it is illegal,
// including every self-transition, so a retried command is refused rather than
// absorbed and an editor never believes an issue advanced when it did not.
type DocumentState string

const (
	// StateDraft is being written. New versions are welcome here.
	StateDraft DocumentState = "DRAFT"
	// StateApproved has a person's approval bound to one exact version.
	StateApproved DocumentState = "APPROVED"
	// StateSent went to readers. What readers received cannot be unsent.
	StateSent DocumentState = "SENT"
	// StateArchived is withdrawn from use. Its versions remain readable,
	// because deleting the record of what was sent would destroy the evidence.
	StateArchived DocumentState = "ARCHIVED"
)

// AllDocumentStates returns every state in lifecycle order.
func AllDocumentStates() []DocumentState {
	return []DocumentState{StateDraft, StateApproved, StateSent, StateArchived}
}

var transitions = map[DocumentState]map[DocumentState]struct{}{
	StateDraft: {
		StateApproved: {},
		StateArchived: {},
	},
	StateApproved: {
		// A new version after approval returns the document to drafting. The
		// approval does not carry over to content nobody approved.
		StateDraft:    {},
		StateSent:     {},
		StateArchived: {},
	},
	// Sent is terminal except for archival. What readers received cannot be
	// unsent, and a correction is a new issue.
	StateSent: {
		StateArchived: {},
	},
	StateArchived: {},
}

// IsTerminal reports whether a document has left circulation.
func (s DocumentState) IsTerminal() bool { return s == StateArchived }

// CheckTransition returns a typed error for an illegal pair, naming both states
// so a reviewer can see what was attempted.
func CheckTransition(from, to DocumentState) error {
	if _, ok := transitions[from][to]; !ok {
		return newError(CodeIllegalTransition, "a newsletter cannot move from %s to %s", from, to)
	}
	return nil
}

// ParseDocumentState validates a state read back from storage or a contract.
func ParseDocumentState(raw string) (DocumentState, error) {
	s := DocumentState(raw)
	if _, ok := transitions[s]; !ok {
		return "", newError(CodeUnknownState, "a newsletter state is not one of the four known states")
	}
	return s, nil
}

func (s DocumentState) String() string { return string(s) }
