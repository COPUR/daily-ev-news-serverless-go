package domain

// EditorialState is where an article sits in the editorial workflow.
//
// The lifecycle is DRAFT -> UNDER_REVIEW -> APPROVED -> PUBLISHED -> ARCHIVED,
// with rejection and withdrawal returning to DRAFT. It is expressed as a table
// rather than as conditionals spread through the aggregate's methods, so the
// legal set can be read in one place and tested exhaustively.
type EditorialState string

const (
	StateDraft       EditorialState = "DRAFT"
	StateUnderReview EditorialState = "UNDER_REVIEW"
	StateApproved    EditorialState = "APPROVED"
	StatePublished   EditorialState = "PUBLISHED"
	StateArchived    EditorialState = "ARCHIVED"
)

// EditorialAction is the command that effects a transition.
type EditorialAction string

const (
	ActionSubmitForReview  EditorialAction = "submit_for_review"
	ActionReject           EditorialAction = "reject"
	ActionApprove          EditorialAction = "approve"
	ActionWithdrawApproval EditorialAction = "withdraw_approval"
	ActionPublish          EditorialAction = "publish"
	ActionArchive          EditorialAction = "archive"
)

// AllEditorialStates returns every state, in lifecycle order.
func AllEditorialStates() []EditorialState {
	return []EditorialState{StateDraft, StateUnderReview, StateApproved, StatePublished, StateArchived}
}

// transitions is the specification. A pair absent from this table is illegal,
// including every self-transition: a repeated command is refused rather than
// absorbed, so an operator or a retry never believes it did something it did
// not do.
var transitions = map[EditorialState]map[EditorialState]EditorialAction{
	StateDraft: {
		StateUnderReview: ActionSubmitForReview,
		StateArchived:    ActionArchive,
	},
	StateUnderReview: {
		StateDraft:    ActionReject,
		StateApproved: ActionApprove,
	},
	StateApproved: {
		// Withdrawal is the only way back, and it invalidates the approval:
		// an approval binds an exact revision and cannot outlive it.
		StateDraft:     ActionWithdrawApproval,
		StatePublished: ActionPublish,
	},
	StatePublished: {
		StateArchived: ActionArchive,
	},
	// ARCHIVED is terminal. A published article that needs changing gets a new
	// revision with its own provenance; it is never edited in place.
	StateArchived: {},
}

// Transition reports the action that moves from one state to another, and
// whether the pair is legal at all.
func Transition(from, to EditorialState) (EditorialAction, bool) {
	action, ok := transitions[from][to]
	return action, ok
}

// CheckTransition returns a typed error for an illegal pair. The error names
// both states so a reviewer can see what was attempted.
func CheckTransition(from, to EditorialState) error {
	if _, ok := Transition(from, to); !ok {
		return newError(CodeIllegalTransition, "editorial state cannot move from %s to %s", from, to)
	}
	return nil
}

// ParseEditorialState validates a state read back from storage or a contract.
func ParseEditorialState(raw string) (EditorialState, error) {
	s := EditorialState(raw)
	if _, ok := transitions[s]; !ok {
		return "", newError(CodeUnknownState, "editorial state is not one of the five known states")
	}
	return s, nil
}

// String renders the state.
func (s EditorialState) String() string { return string(s) }

// String renders the action.
func (a EditorialAction) String() string { return string(a) }
