// Package domain holds the Content and editorial aggregates.
//
// An "article" means something different in each context it appears in: an
// untrusted observation in Acquisition, an immutable approved revision in
// Publishing. Here it is an editable aggregate with a state machine, and that
// difference is why this is a separate model rather than a shared type.
//
// This package imports only the standard library and the shared kernel. Its
// types carry no serialization tags and no persistence behaviour: mapping to
// records, DTOs and event contracts lives in the adapters, with golden tests.
package domain

import (
	"strings"
	"time"
	"unicode/utf8"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Revision is one immutable version of an article's content. Revisions are the
// unit everything downstream binds to: an approval, a hash, a media
// correlation, a newsletter item.
type Revision struct {
	number     RevisionNumber
	headline   Headline
	body       Body
	locale     Locale
	hash       ContentHash
	provenance Provenance
	createdAt  time.Time
}

func (r Revision) Number() RevisionNumber   { return r.number }
func (r Revision) Headline() Headline       { return r.headline }
func (r Revision) Body() Body               { return r.body }
func (r Revision) Locale() Locale           { return r.locale }
func (r Revision) ContentHash() ContentHash { return r.hash }
func (r Revision) Provenance() Provenance   { return r.provenance }
func (r Revision) CreatedAt() time.Time     { return r.createdAt }

// EditorialApproval records who decided, when, on which revision, and against
// which cover asset. It authorises exactly one publication of exactly that
// revision.
type EditorialApproval struct {
	revision   RevisionNumber
	hash       ContentHash
	coverAsset MediaCorrelationId
	actor      ActorId
	decidedAt  time.Time
}

func (a EditorialApproval) Revision() RevisionNumber       { return a.revision }
func (a EditorialApproval) ContentHash() ContentHash       { return a.hash }
func (a EditorialApproval) CoverAsset() MediaCorrelationId { return a.coverAsset }
func (a EditorialApproval) Actor() ActorId                 { return a.actor }
func (a EditorialApproval) DecidedAt() time.Time           { return a.decidedAt }

// Publication is the immutable record of the public act.
type Publication struct {
	revision    RevisionNumber
	hash        ContentHash
	coverAsset  MediaCorrelationId
	actor       ActorId
	publishedAt time.Time
}

func (p Publication) Revision() RevisionNumber       { return p.revision }
func (p Publication) ContentHash() ContentHash       { return p.hash }
func (p Publication) CoverAsset() MediaCorrelationId { return p.coverAsset }
func (p Publication) Actor() ActorId                 { return p.actor }
func (p Publication) PublishedAt() time.Time         { return p.publishedAt }

// Article is the editorial aggregate: identity, an append-only revision
// history, an editorial state, and at most one live approval.
//
// The owning scope is part of the aggregate's identity, not an ambient setting:
// two tenants may hold the same ArticleId, and an outbound adapter cross-checks
// the scope it was asked to write against the scope the aggregate carries.
type Article struct {
	scope       sk.DataScope
	id          ArticleId
	state       EditorialState
	version     Version
	revisions   []Revision
	approval    *EditorialApproval
	publication *Publication
	origin      Origin
	createdAt   time.Time
	updatedAt   time.Time
}

// DraftArticle creates an article in DRAFT with its first revision.
//
// Provenance may be a model: a model is allowed to populate a draft. It is the
// transitions that require a human.
func DraftArticle(scope sk.DataScope, id ArticleId, headline Headline, body Body, locale Locale, provenance Provenance, now time.Time) (*Article, []Event, error) {
	return DraftArticleFrom(scope, id, headline, body, locale, provenance, Origin{}, now)
}

// DraftArticleFrom creates an article that was normalized from a collected raw
// item, recording where it came from.
//
// The origin is fixed here and has no setter. An article that could be told
// afterwards where it came from would be making a claim on behalf of whoever
// told it.
func DraftArticleFrom(scope sk.DataScope, id ArticleId, headline Headline, body Body, locale Locale, provenance Provenance, origin Origin, now time.Time) (*Article, []Event, error) {
	if err := requireTenantScope(scope); err != nil {
		return nil, nil, err
	}
	if id.IsZero() {
		return nil, nil, newError(CodeInvalidArticleId, "article id is required")
	}
	if headline.IsZero() || body.IsZero() || locale.IsZero() {
		return nil, nil, newError(CodeInvalidHeadline, "a draft needs a headline, a body and a locale")
	}
	if provenance.IsZero() {
		return nil, nil, newError(CodeInvalidActor, "a draft needs provenance")
	}

	at := now.UTC()
	rev := Revision{
		number:     FirstRevision(),
		headline:   headline,
		body:       body,
		locale:     locale,
		hash:       ComputeContentHash(headline, body, locale),
		provenance: provenance,
		createdAt:  at,
	}
	a := &Article{
		scope:     scope,
		id:        id,
		state:     StateDraft,
		version:   1,
		revisions: []Revision{rev},
		origin:    origin,
		createdAt: at,
		updatedAt: at,
	}
	return a, []Event{ArticleDrafted{
		eventBase:  a.base(EventArticleDrafted, at),
		Revision:   rev.number,
		Locale:     locale,
		Hash:       rev.hash,
		Provenance: provenance,
		Origin:     origin,
	}}, nil
}

// RehydrateArticle rebuilds an aggregate from persisted state. It is for
// outbound adapters only, and it validates the invariants a record must satisfy
// so corrupt or hand-edited storage cannot produce an impossible article.
func RehydrateArticle(scope sk.DataScope, id ArticleId, state EditorialState, version Version, revisions []Revision, approval *EditorialApproval, publication *Publication, createdAt, updatedAt time.Time) (*Article, error) {
	return RehydrateArticleFrom(scope, id, state, version, revisions, approval, publication, Origin{}, createdAt, updatedAt)
}

// RehydrateArticleFrom rebuilds an article that records where it came from.
// It is the form outbound adapters use; the origin-less form above means an
// article with no recorded origin, not an unknown one.
func RehydrateArticleFrom(scope sk.DataScope, id ArticleId, state EditorialState, version Version, revisions []Revision, approval *EditorialApproval, publication *Publication, origin Origin, createdAt, updatedAt time.Time) (*Article, error) {
	if err := requireTenantScope(scope); err != nil {
		return nil, err
	}
	if id.IsZero() {
		return nil, newError(CodeInvalidArticleId, "article id is required")
	}
	if _, err := ParseEditorialState(string(state)); err != nil {
		return nil, err
	}
	if version == 0 {
		return nil, newError(CodeVersionConflict, "a stored article has a version of at least one")
	}
	if len(revisions) == 0 {
		return nil, newError(CodeRevisionMismatch, "a stored article has at least one revision")
	}
	for i, r := range revisions {
		if r.number.Uint() != uint64(i+1) {
			return nil, newError(CodeRevisionMismatch, "revision history is not contiguous from one at position %d", i)
		}
	}
	if state == StatePublished && publication == nil {
		return nil, newError(CodeApprovalRequired, "a published article has a publication record")
	}
	a := &Article{
		scope:       scope,
		id:          id,
		state:       state,
		version:     version,
		revisions:   append([]Revision(nil), revisions...),
		approval:    approval,
		publication: publication,
		origin:      origin,
		createdAt:   createdAt.UTC(),
		updatedAt:   updatedAt.UTC(),
	}
	return a, nil
}

// Origin is where this article was normalized from, zero for one a person
// typed.
func (a *Article) Origin() Origin { return a.origin }

func requireTenantScope(scope sk.DataScope) error {
	if err := scope.Validate(); err != nil {
		return newError(CodeInvalidScope, "an article needs a usable data scope")
	}
	if !scope.IsTenant() {
		return newError(CodeInvalidScope, "editorial work is tenant-owned and is never held in platform scope")
	}
	return nil
}

func (a *Article) base(name string, at time.Time) eventBase {
	return eventBase{name: name, scope: a.scope, id: a.id, version: a.version, at: at}
}

// Scope is the tenant this article belongs to.
func (a *Article) Scope() sk.DataScope { return a.scope }

// Id is the article's identity within its scope.
func (a *Article) Id() ArticleId { return a.id }

// State is the current editorial state.
func (a *Article) State() EditorialState { return a.state }

// Version is the optimistic-concurrency version. Every command names the
// version it expects.
func (a *Article) Version() Version { return a.version }

// CreatedAt and UpdatedAt are UTC instants from the injected clock.
func (a *Article) CreatedAt() time.Time { return a.createdAt }
func (a *Article) UpdatedAt() time.Time { return a.updatedAt }

// CurrentRevision is the latest revision.
func (a *Article) CurrentRevision() Revision { return a.revisions[len(a.revisions)-1] }

// Revisions returns a copy of the history; the aggregate's own slice is never
// handed out.
func (a *Article) Revisions() []Revision { return append([]Revision(nil), a.revisions...) }

// Approval is the live approval, if the article has one.
func (a *Article) Approval() (EditorialApproval, bool) {
	if a.approval == nil {
		return EditorialApproval{}, false
	}
	return *a.approval, true
}

// Publication is the publication record, if the article has been published.
func (a *Article) Publication() (Publication, bool) {
	if a.publication == nil {
		return Publication{}, false
	}
	return *a.publication, true
}

// guard runs the checks every command shares: the expected version, and the
// legality of the transition. It mutates nothing, so a refused command leaves
// the aggregate exactly as it was.
func (a *Article) guard(expected Version, to EditorialState) error {
	if expected != a.version {
		return newError(CodeVersionConflict, "expected version %d, aggregate is at version %d", expected.Uint(), a.version.Uint())
	}
	if to != "" {
		return CheckTransition(a.state, to)
	}
	return nil
}

func (a *Article) commit(to EditorialState, at time.Time) {
	if to != "" {
		a.state = to
	}
	a.version = a.version.Next()
	a.updatedAt = at
}

// Revise appends a new immutable revision. Only a DRAFT is editable: an
// approved or published revision is never edited in place, and any live
// approval is discarded because it was bound to the revision that just moved.
func (a *Article) Revise(headline Headline, body Body, locale Locale, provenance Provenance, expected Version, now time.Time) ([]Event, error) {
	if err := a.guard(expected, ""); err != nil {
		return nil, err
	}
	if a.state != StateDraft {
		return nil, newError(CodeNotEditable, "an article is editable only in DRAFT, this one is %s", a.state)
	}
	if headline.IsZero() || body.IsZero() || locale.IsZero() {
		return nil, newError(CodeInvalidHeadline, "a revision needs a headline, a body and a locale")
	}
	if provenance.IsZero() {
		return nil, newError(CodeInvalidActor, "a revision needs provenance")
	}

	at := now.UTC()
	rev := Revision{
		number:     a.CurrentRevision().number.Next(),
		headline:   headline,
		body:       body,
		locale:     locale,
		hash:       ComputeContentHash(headline, body, locale),
		provenance: provenance,
		createdAt:  at,
	}
	a.revisions = append(a.revisions, rev)
	a.approval = nil
	a.commit("", at)

	return []Event{ArticleRevised{
		eventBase:  a.base(EventArticleRevised, at),
		Revision:   rev.number,
		Locale:     locale,
		Hash:       rev.hash,
		Provenance: provenance,
	}}, nil
}

// SubmitForReview moves DRAFT to UNDER_REVIEW.
func (a *Article) SubmitForReview(actor ActorId, expected Version, now time.Time) ([]Event, error) {
	if err := a.guard(expected, StateUnderReview); err != nil {
		return nil, err
	}
	if actor.IsZero() {
		return nil, newError(CodeInvalidActor, "a submission names the editor who made it")
	}
	at := now.UTC()
	rev := a.CurrentRevision().number
	change := StateChange{From: a.state, To: StateUnderReview}
	a.commit(StateUnderReview, at)
	return []Event{ArticleSubmittedForReview{
		eventBase:   a.base(EventArticleSubmittedForReview, at),
		StateChange: change,
		Revision:    rev,
		Actor:       actor,
	}}, nil
}

// Reject sends an article under review back to DRAFT with a recorded reason.
func (a *Article) Reject(actor ActorId, reason string, expected Version, now time.Time) ([]Event, error) {
	if err := a.guard(expected, StateDraft); err != nil {
		return nil, err
	}
	if actor.IsZero() {
		return nil, newError(CodeInvalidActor, "a rejection names the reviewer who made it")
	}
	at := now.UTC()
	rev := a.CurrentRevision().number
	change := StateChange{From: a.state, To: StateDraft}
	a.approval = nil
	a.commit(StateDraft, at)
	return []Event{ArticleRejected{
		eventBase:   a.base(EventArticleRejected, at),
		StateChange: change,
		Revision:    rev,
		Actor:       actor,
		Reason:      reason,
	}}, nil
}

// Approve binds a human decision to an exact revision, its content hash and a
// validated cover asset.
//
// The caller states the revision and hash it believes it is approving; if the
// article has moved on, the approval is refused rather than silently rebound.
// The cover asset is a correlation owned by Media and Documents: this aggregate
// requires one to be named, and the application use case is what checks with
// Media that it is validated and belongs to the same scope.
func (a *Article) Approve(actor ActorId, revision RevisionNumber, hash ContentHash, cover MediaCorrelationId, expected Version, now time.Time) ([]Event, error) {
	if err := a.guard(expected, StateApproved); err != nil {
		return nil, err
	}
	if actor.IsZero() {
		return nil, newError(CodeInvalidActor, "an approval names the human who made it")
	}
	current := a.CurrentRevision()
	if revision != current.number {
		return nil, newError(CodeRevisionMismatch, "approval names revision %d, the article is at revision %d",
			revision.Uint(), current.number.Uint())
	}
	if hash != current.hash {
		return nil, newError(CodeRevisionMismatch, "approval names a content hash that is not this revision's")
	}
	if cover.IsZero() {
		return nil, newError(CodeCoverAssetRequired, "an article cannot be approved for publication without a cover asset")
	}

	at := now.UTC()
	approval := EditorialApproval{revision: revision, hash: hash, coverAsset: cover, actor: actor, decidedAt: at}
	a.approval = &approval
	change := StateChange{From: a.state, To: StateApproved}
	a.commit(StateApproved, at)

	return []Event{ArticleRevisionApproved{
		eventBase:   a.base(EventArticleRevisionApproved, at),
		StateChange: change,
		Revision:    revision,
		Hash:        hash,
		CoverAsset:  cover,
		Actor:       actor,
		DecidedAt:   at,
	}}, nil
}

// WithdrawApproval invalidates an approval before it has been acted on and
// returns the article to DRAFT. An approval never authorises a second action.
func (a *Article) WithdrawApproval(actor ActorId, expected Version, now time.Time) ([]Event, error) {
	if err := a.guard(expected, StateDraft); err != nil {
		return nil, err
	}
	if actor.IsZero() {
		return nil, newError(CodeInvalidActor, "a withdrawal names the human who made it")
	}
	at := now.UTC()
	rev := a.CurrentRevision().number
	change := StateChange{From: a.state, To: StateDraft}
	a.approval = nil
	a.commit(StateDraft, at)
	return []Event{ArticleApprovalWithdrawn{
		eventBase:   a.base(EventArticleApprovalWithdrawn, at),
		StateChange: change,
		Revision:    rev,
		Actor:       actor,
	}}, nil
}

// Publish records the immutable, attributable public act. It consumes the
// approval: the published revision, hash and cover are the approved ones, not
// whatever the article happens to hold now.
func (a *Article) Publish(actor ActorId, publishAt time.Time, expected Version, now time.Time) ([]Event, error) {
	if err := a.guard(expected, StatePublished); err != nil {
		return nil, err
	}
	if actor.IsZero() {
		return nil, newError(CodeInvalidActor, "a publication names the human who authorised it")
	}
	if a.approval == nil {
		return nil, newError(CodeApprovalRequired, "publication requires a live approval")
	}
	if publishAt.IsZero() {
		return nil, newError(CodePublishTimeRequired, "publication requires an explicit timestamp")
	}
	if publishAt.Before(a.approval.decidedAt) {
		return nil, newError(CodePublishTimeRequired, "publication timestamp precedes the approval it is bound to")
	}

	at := now.UTC()
	pub := Publication{
		revision:    a.approval.revision,
		hash:        a.approval.hash,
		coverAsset:  a.approval.coverAsset,
		actor:       actor,
		publishedAt: publishAt.UTC(),
	}
	a.publication = &pub
	change := StateChange{From: a.state, To: StatePublished}
	a.commit(StatePublished, at)

	return []Event{ArticlePublished{
		eventBase:   a.base(EventArticlePublished, at),
		StateChange: change,
		Revision:    pub.revision,
		Hash:        pub.hash,
		CoverAsset:  pub.coverAsset,
		Actor:       actor,
		PublishedAt: pub.publishedAt,
	}}, nil
}

// Archive takes an article out of circulation. ARCHIVED is terminal.
func (a *Article) Archive(actor ActorId, expected Version, now time.Time) ([]Event, error) {
	if err := a.guard(expected, StateArchived); err != nil {
		return nil, err
	}
	if actor.IsZero() {
		return nil, newError(CodeInvalidActor, "archiving names the human who did it")
	}
	at := now.UTC()
	change := StateChange{From: a.state, To: StateArchived}
	a.commit(StateArchived, at)
	return []Event{ArticleArchived{
		eventBase:   a.base(EventArticleArchived, at),
		StateChange: change,
		Actor:       actor,
	}}, nil
}

// ProposeEnrichment records an advisory model proposal against the current
// revision. It changes no editorial state and authorises nothing.
//
// Once an article is approved, no model call happens against it at all: the
// approved bytes are what a human decided on, and a later proposal against them
// has no one to accept it.
func (a *Article) ProposeEnrichment(provenance Provenance, proposal string, expected Version, now time.Time) ([]Event, error) {
	if err := a.guard(expected, ""); err != nil {
		return nil, err
	}
	if provenance.IsZero() {
		return nil, newError(CodeInvalidActor, "an enrichment names its provenance")
	}
	if err := checkProposal(proposal); err != nil {
		return nil, err
	}
	switch a.state {
	case StateDraft, StateUnderReview:
	default:
		return nil, newError(CodeModelMayNotDecide,
			"an article that is %s takes no further model proposals; model output is advisory and cannot revisit a human decision", a.state)
	}

	at := now.UTC()
	rev := a.CurrentRevision().number
	a.commit("", at)
	return []Event{EnrichmentProposed{
		eventBase:  a.base(EventEnrichmentProposed, at),
		Revision:   rev,
		Provenance: provenance,
		Proposal:   proposal,
	}}, nil
}

// checkProposal holds a proposal to MaxProposalBytes of valid UTF-8 and
// refuses an empty one: a proposal of nothing records nothing, and a proposal
// the outbox row cannot hold is refused here rather than at the storage edge.
// The error names the bound, never the proposal: it is model output.
func checkProposal(proposal string) error {
	switch {
	case strings.TrimSpace(proposal) == "":
		return newError(CodeInvalidProposal, "an enrichment proposal is empty")
	case len(proposal) > MaxProposalBytes:
		return newError(CodeInvalidProposal, "an enrichment proposal is %d bytes, maximum %d", len(proposal), MaxProposalBytes)
	case !utf8.ValidString(proposal):
		return newError(CodeInvalidProposal, "an enrichment proposal is not valid UTF-8")
	}
	return nil
}

// RehydrateRevision rebuilds a stored revision. It is for outbound adapters, and
// it takes only already-validated value objects, so a revision cannot be
// reconstructed from raw strings that bypassed the parsers.
func RehydrateRevision(number RevisionNumber, headline Headline, body Body, locale Locale, hash ContentHash, provenance Provenance, createdAt time.Time) (Revision, error) {
	switch {
	case number.IsZero():
		return Revision{}, newError(CodeRevisionMismatch, "a stored revision needs a number")
	case headline.IsZero() || body.IsZero() || locale.IsZero():
		return Revision{}, newError(CodeInvalidHeadline, "a stored revision needs a headline, a body and a locale")
	case hash.IsZero():
		return Revision{}, newError(CodeInvalidContentHash, "a stored revision needs a content hash")
	case provenance.IsZero():
		return Revision{}, newError(CodeInvalidActor, "a stored revision needs provenance")
	}
	// The stored hash must still describe the stored content: a row whose text
	// was edited underneath its hash would otherwise carry an approval that was
	// never given to it.
	if want := ComputeContentHash(headline, body, locale); want != hash {
		return Revision{}, newError(CodeInvalidContentHash, "the stored content hash does not match the stored content")
	}
	return Revision{number: number, headline: headline, body: body, locale: locale, hash: hash, provenance: provenance, createdAt: createdAt.UTC()}, nil
}

// RehydrateApproval rebuilds a stored approval.
func RehydrateApproval(revision RevisionNumber, hash ContentHash, cover MediaCorrelationId, actor ActorId, decidedAt time.Time) (EditorialApproval, error) {
	switch {
	case revision.IsZero():
		return EditorialApproval{}, newError(CodeRevisionMismatch, "a stored approval names a revision")
	case hash.IsZero():
		return EditorialApproval{}, newError(CodeInvalidContentHash, "a stored approval names a content hash")
	case cover.IsZero():
		return EditorialApproval{}, newError(CodeCoverAssetRequired, "a stored approval names a cover asset")
	case actor.IsZero():
		return EditorialApproval{}, newError(CodeInvalidActor, "a stored approval names the human who made it")
	case decidedAt.IsZero():
		return EditorialApproval{}, newError(CodeInvalidActor, "a stored approval names when it was made")
	}
	return EditorialApproval{revision: revision, hash: hash, coverAsset: cover, actor: actor, decidedAt: decidedAt.UTC()}, nil
}

// RehydratePublication rebuilds a stored publication.
func RehydratePublication(revision RevisionNumber, hash ContentHash, cover MediaCorrelationId, actor ActorId, publishedAt time.Time) (Publication, error) {
	switch {
	case revision.IsZero():
		return Publication{}, newError(CodeRevisionMismatch, "a stored publication names a revision")
	case hash.IsZero():
		return Publication{}, newError(CodeInvalidContentHash, "a stored publication names a content hash")
	case cover.IsZero():
		return Publication{}, newError(CodeCoverAssetRequired, "a stored publication names a cover asset")
	case actor.IsZero():
		return Publication{}, newError(CodeInvalidActor, "a stored publication names the human who authorised it")
	case publishedAt.IsZero():
		return Publication{}, newError(CodePublishTimeRequired, "a stored publication names when it happened")
	}
	return Publication{revision: revision, hash: hash, coverAsset: cover, actor: actor, publishedAt: publishedAt.UTC()}, nil
}
