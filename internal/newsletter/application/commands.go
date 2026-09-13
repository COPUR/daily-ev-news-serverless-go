package application

// Commands are the shape of an intent, validated by the use case rather than
// trusted from the edge. None carries a scope: the scope comes from the
// admitted tenant context, never from the request body.

// MaxBodyBytes bounds one version's rendered content. A newsletter is a
// document a person reads.
const MaxBodyBytes = 256 * 1024

// ItemInput names one article and the revision being included.
type ItemInput struct {
	ArticleId string
	Revision  uint64
}

// CreateNewsletterCommand starts a document with its first version.
//
// It carries the body rather than a hash: the hash is computed here, at the
// moment of writing, so what an approval binds is exactly what was stored.
type CreateNewsletterCommand struct {
	AssertedTenant string
	NewsletterId   string
	Title          string
	Body           []byte
	Items          []ItemInput
	// Model names the model that produced the body, empty when a person wrote
	// it. A model-written version still records the person who asked.
	Model string
}

// AddVersionCommand appends a new draft to an existing document.
type AddVersionCommand struct {
	AssertedTenant  string
	NewsletterId    string
	ExpectedVersion uint64
	Body            []byte
	Items           []ItemInput
	Model           string
}

// RollBackCommand creates a new version holding what an earlier one held.
type RollBackCommand struct {
	AssertedTenant  string
	NewsletterId    string
	ExpectedVersion uint64
	ToVersion       uint64
}

// ApproveCommand binds a person's approval to one exact version.
//
// It carries no actor field: the actor is the admitted subject. A command that
// could name its own actor would let one person record a decision as another,
// and would let a worker record one as a person.
type ApproveCommand struct {
	AssertedTenant  string
	NewsletterId    string
	ExpectedVersion uint64
	// VersionNumber, ContentHash and Items are what the approver saw. All three
	// are checked against what is stored, so an approval given against a stale
	// view is refused rather than applied to whatever is there now.
	VersionNumber uint64
	ContentHash   string
	Items         []ItemInput
}

// MarkSentCommand records that the approved version went to readers.
type MarkSentCommand struct {
	AssertedTenant  string
	NewsletterId    string
	ExpectedVersion uint64
}

// ArchiveCommand withdraws a document from use, keeping its versions readable.
type ArchiveCommand struct {
	AssertedTenant  string
	NewsletterId    string
	ExpectedVersion uint64
	Reason          string
}
