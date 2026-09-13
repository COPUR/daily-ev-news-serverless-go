package application

// Commands are the shape of an intent, validated by the use case rather than
// trusted from the edge. None of them carries a scope: the scope comes from the
// admitted tenant context, never from the request body.

// RunDedupCommand asks for one pass over a tenant's candidates.
//
// The threshold is optional: an absent one means the default policy. A caller
// that names one still cannot name an unbounded one, because the domain bounds
// it.
type RunDedupCommand struct {
	AssertedTenant string
	RunId          string
	ThresholdBits  int
	HasThreshold   bool
	CandidateLimit int
}

// ProposeMergeCommand records a model's suggestion that two articles the rules
// left apart are one story. It names the model, which is not optional.
type ProposeMergeCommand struct {
	AssertedTenant string
	ProposalId     string
	LeftId         string
	LeftRevision   uint64
	RightId        string
	RightRevision  uint64
	Model          string
	Rationale      string
}

// AnswerProposalCommand is a human's answer to a suggestion.
//
// It carries no actor field: the actor is the admitted subject. A command that
// could name its own actor would let one person record a decision as another,
// and would let a worker record one as a person.
type AnswerProposalCommand struct {
	AssertedTenant string
	ProposalId     string
	Confirm        bool
}
