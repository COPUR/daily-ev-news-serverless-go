package domain

import (
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Event is a fact this context publishes. Names are past tense and carry a
// major version, because a consumer binds to the name.
//
// Every event carries its scope, so a consumer never infers which tenant a fact
// belongs to from a queue, a topic or a payload field it happens to trust.
type Event interface {
	EventName() string
	Scope() sk.DataScope
	AggregateId() ArticleId
	AggregateVersion() Version
	OccurredAt() time.Time
}

type eventBase struct {
	name    string
	scope   sk.DataScope
	id      ArticleId
	version Version
	at      time.Time
}

func (e eventBase) EventName() string         { return e.name }
func (e eventBase) Scope() sk.DataScope       { return e.scope }
func (e eventBase) AggregateId() ArticleId    { return e.id }
func (e eventBase) AggregateVersion() Version { return e.version }
func (e eventBase) OccurredAt() time.Time     { return e.at }

// Event names. Adding a field to a payload is a minor change; removing or
// re-meaning one requires a new major version and a new name.
const (
	EventArticleDrafted            = "content.article.drafted.v1"
	EventArticleRevised            = "content.article.revised.v1"
	EventArticleSubmittedForReview = "content.article.submitted_for_review.v1"
	EventArticleRejected           = "content.article.rejected.v1"
	EventArticleRevisionApproved   = "content.article.revision_approved.v1"
	EventArticleApprovalWithdrawn  = "content.article.approval_withdrawn.v1"
	EventArticlePublished          = "content.article.published.v1"
	EventArticleArchived           = "content.article.archived.v1"
	EventEnrichmentProposed        = "content.article.enrichment_proposed.v1"
)

// StateChange is the transition an event announces.
//
// An event named for a state change that does not say which change it was
// forces every consumer to re-derive it from the event name, and one of the
// six transitions cannot be derived at all: ARCHIVED is reachable from DRAFT
// and from PUBLISHED. Carrying it here keeps the transition table the single
// specification instead of something each consumer reimplements.
type StateChange struct {
	From EditorialState
	To   EditorialState
}

// Change returns the transition. It exists so the six state-change events
// satisfy one interface a consumer can bind to, rather than each consumer
// type-switching over six concrete types.
func (c StateChange) Change() StateChange { return c }

// ArticleDrafted records a new article in DRAFT with its first revision.
type ArticleDrafted struct {
	eventBase
	Revision   RevisionNumber
	Locale     Locale
	Hash       ContentHash
	Provenance Provenance
	// Origin is where the article was normalized from, zero for one a person
	// typed. It is on the drafting fact because that is the only moment it is
	// established, and a later consumer has no other way to learn it.
	Origin Origin
}

// ArticleRevised records a new immutable revision. A correction is one of
// these, never an edit of an existing revision.
type ArticleRevised struct {
	eventBase
	Revision   RevisionNumber
	Locale     Locale
	Hash       ContentHash
	Provenance Provenance
}

// ArticleSubmittedForReview records that an editor asked for review.
type ArticleSubmittedForReview struct {
	eventBase
	StateChange
	Revision RevisionNumber
	Actor    ActorId
}

// ArticleRejected records a review that sent the article back to DRAFT.
type ArticleRejected struct {
	eventBase
	StateChange
	Revision RevisionNumber
	Actor    ActorId
	Reason   string
}

// ArticleRevisionApproved is the fact Publishing, Newsletter and Duplicate
// resolution consume. It names the exact revision, hash and cover asset that
// were approved.
type ArticleRevisionApproved struct {
	eventBase
	StateChange
	Revision   RevisionNumber
	Hash       ContentHash
	CoverAsset MediaCorrelationId
	Actor      ActorId
	DecidedAt  time.Time
}

// ArticleApprovalWithdrawn records that an approval was invalidated before it
// was acted on.
type ArticleApprovalWithdrawn struct {
	eventBase
	StateChange
	Revision RevisionNumber
	Actor    ActorId
}

// ArticlePublished records an immutable, attributable public act.
type ArticlePublished struct {
	eventBase
	StateChange
	Revision    RevisionNumber
	Hash        ContentHash
	CoverAsset  MediaCorrelationId
	Actor       ActorId
	PublishedAt time.Time
}

// ArticleArchived records that an article left circulation.
type ArticleArchived struct {
	eventBase
	StateChange
	Actor ActorId
}

// EnrichmentProposed records an advisory model proposal. It changes no state
// and authorises nothing; a human accepts it by revising the draft.
type EnrichmentProposed struct {
	eventBase
	Revision   RevisionNumber
	Provenance Provenance
	Proposal   string
}
