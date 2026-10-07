package application

import "time"

// Commands are the application's input contract. They carry primitives because
// they arrive from a transport; the service parses them into domain value
// objects through the domain's own constructors, so validation lives in one
// place and an invalid command never reaches an aggregate.
//
// AssertedTenant is whatever tenant value the transport carried — a path
// segment, a header, a message attribute. It is checked against the admitted
// context and can only ever cause a rejection. It never selects a tenant.
//
// No command a transport can reach names its actor. The actor of a draft,
// a revision or a decision is the admitted subject, so one member cannot record
// work or a decision as another.

// DraftCommand creates a new article in DRAFT.
type DraftCommand struct {
	AssertedTenant string
	ArticleId      string // optional; the service mints one when empty
	Headline       string
	Body           string
	Locale         string
	Model          ModelAttribution // set when a model produced the draft
}

// NormalizeRawItemCommand turns one collected raw item into an article.
//
// It carries the raw item's identity, the policy it was collected under and the
// hash of exactly the bytes that were read, so the article records where it
// came from in a way a later reader can check. The article id is derived from
// the raw item id rather than minted, which is what makes redelivery of the
// same collected item produce one article instead of many.
type NormalizeRawItemCommand struct {
	AssertedTenant string
	// MessageId is the identity of the fact that delivered the raw item, the
	// envelope's eventId. It keys the inbox claim that commits with the
	// article, so a redelivery of the same message is a recorded no-op. It is
	// required: a normalization is always the consumption of one message.
	MessageId      string
	RawItemId      string
	SourcePolicyId string
	SourceHash     string
	Headline       string
	Body           string
	Locale         string
	// NormalizedBy is the platform service identity the article's service
	// provenance names. The composition root configures it; no transport
	// reaches this command, and it is never recorded as a person.
	NormalizedBy string
	Model        ModelAttribution // set when a model performed the normalization
}

// ReviseCommand appends a new revision to a DRAFT.
type ReviseCommand struct {
	AssertedTenant  string
	ArticleId       string
	ExpectedVersion uint64
	Headline        string
	Body            string
	Locale          string
	Model           ModelAttribution
}

// SubmitForReviewCommand moves a DRAFT to UNDER_REVIEW.
type SubmitForReviewCommand struct {
	AssertedTenant  string
	ArticleId       string
	ExpectedVersion uint64
}

// RejectCommand sends an article under review back to DRAFT.
type RejectCommand struct {
	AssertedTenant  string
	ArticleId       string
	ExpectedVersion uint64
	Reason          string
}

// ApproveCommand binds a human decision to an exact revision, hash and cover.
type ApproveCommand struct {
	AssertedTenant  string
	ArticleId       string
	ExpectedVersion uint64
	Revision        uint64
	ContentHash     string
	CoverAsset      string
}

// WithdrawApprovalCommand invalidates an approval before it is acted on.
type WithdrawApprovalCommand struct {
	AssertedTenant  string
	ArticleId       string
	ExpectedVersion uint64
}

// PublishCommand records the public act.
type PublishCommand struct {
	AssertedTenant  string
	ArticleId       string
	ExpectedVersion uint64
	PublishAt       time.Time
}

// ArchiveCommand takes an article out of circulation.
type ArchiveCommand struct {
	AssertedTenant  string
	ArticleId       string
	ExpectedVersion uint64
}

// ProposeEnrichmentCommand records an advisory model proposal.
type ProposeEnrichmentCommand struct {
	AssertedTenant  string
	ArticleId       string
	ExpectedVersion uint64
	Proposal        string
	Model           ModelAttribution
}

// ModelAttribution names the provider, model and mode behind model-produced
// content. All three are required together or none of them.
type ModelAttribution struct {
	Provider string
	Model    string
	Mode     string
}

// IsSet reports whether a model was attributed.
func (m ModelAttribution) IsSet() bool {
	return m.Provider != "" || m.Model != "" || m.Mode != ""
}

// ArticleResult is what a command returns: enough for the caller to render a
// response and to name the version in its next command.
type ArticleResult struct {
	ArticleId       string
	State           string
	Version         uint64
	CurrentRevision uint64
	ContentHash     string
}

// ArticleView is the single-article read model.
type ArticleView struct {
	ArticleResult
	Headline      string
	Body          string
	Locale        string
	CreatedAt     time.Time
	UpdatedAt     time.Time
	Approved      bool
	ApprovedAt    time.Time
	Published     bool
	PublishedAt   time.Time
	CoverAsset    string
	RevisionCount int
}
