package domain

import (
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Approval is a person's decision about one exact version.
//
// It names the version number and repeats the content hash, so an approval read
// back from storage can be checked against the version it claims to approve
// rather than trusted to still match it.
type Approval struct {
	versionNumber uint64
	contentHash   sk.ContentHash
	approvedBy    string
	approvedAt    time.Time
}

func (a Approval) VersionNumber() uint64       { return a.versionNumber }
func (a Approval) ContentHash() sk.ContentHash { return a.contentHash }
func (a Approval) ApprovedBy() string          { return a.approvedBy }
func (a Approval) ApprovedAt() time.Time       { return a.approvedAt }
func (a Approval) IsZero() bool                { return a.versionNumber == 0 }

// RehydrateApproval rebuilds a stored approval. It is checked again against
// the version it names when the document is rehydrated, so a stored approval is
// never taken on trust.
func RehydrateApproval(number uint64, hash sk.ContentHash, approvedBy string, at time.Time) (Approval, error) {
	if number == 0 {
		return Approval{}, newError(CodeInvalidVersion, "a stored approval names the version it approved")
	}
	if hash.IsZero() {
		return Approval{}, newError(CodeApprovalStale, "a stored approval carries the hash of what it approved")
	}
	if approvedBy == "" {
		return Approval{}, newError(CodeModelMayNotApprove, "a stored approval names the person who gave it")
	}
	if at.IsZero() {
		return Approval{}, newError(CodeApprovalStale, "a stored approval records when it was given")
	}
	return Approval{versionNumber: number, contentHash: hash, approvedBy: approvedBy, approvedAt: at.UTC()}, nil
}

// NewsletterDocument is one tenant's newsletter and its whole version history.
//
// Versions are append-only. There is no method that edits one, because the
// thing an approval binds has to be unable to change underneath it.
type NewsletterDocument struct {
	scope     sk.DataScope
	id        NewsletterId
	title     Title
	state     DocumentState
	versions  []Version
	approval  Approval
	sentAt    time.Time
	version   uint64
	createdAt time.Time
	updatedAt time.Time
}

// Draft starts a document with its first version.
//
// A document never exists without a version: an empty newsletter is a row
// nobody can approve, list usefully or explain.
func Draft(scope sk.DataScope, id NewsletterId, title Title, hash sk.ContentHash, items []ItemRef, by Authorship, now time.Time) (*NewsletterDocument, []Event, error) {
	if err := requireTenantScope(scope); err != nil {
		return nil, nil, err
	}
	if id.IsZero() {
		return nil, nil, newError(CodeInvalidId, "a newsletter needs an id")
	}
	if title.IsZero() {
		return nil, nil, newError(CodeInvalidTitle, "a newsletter needs a title")
	}
	first, err := NewVersion(1, hash, items, by, 0, now)
	if err != nil {
		return nil, nil, err
	}
	at := now.UTC()
	d := &NewsletterDocument{
		scope: scope, id: id, title: title, state: StateDraft,
		versions: []Version{first}, version: 1, createdAt: at, updatedAt: at,
	}
	return d, []Event{
		Drafted{eventBase: d.base(EventDrafted, at), Title: title.String()},
		VersionCreated{eventBase: d.base(EventVersionCreated, at), Version: versionFactOf(first)},
	}, nil
}

// Rehydrate rebuilds a document from storage, re-checking what the constructors
// guaranteed. Storage is not trusted to have preserved them.
func Rehydrate(
	scope sk.DataScope, id NewsletterId, title Title, state DocumentState,
	versions []Version, approval Approval, sentAt time.Time, version uint64, createdAt, updatedAt time.Time,
) (*NewsletterDocument, error) {
	if err := requireTenantScope(scope); err != nil {
		return nil, err
	}
	if id.IsZero() || title.IsZero() {
		return nil, newError(CodeInvalidId, "a stored newsletter has an id and a title")
	}
	if _, err := ParseDocumentState(string(state)); err != nil {
		return nil, err
	}
	if version == 0 {
		return nil, newError(CodeVersionConflict, "a stored newsletter has a version")
	}
	if len(versions) == 0 {
		return nil, newError(CodeEmptyVersion, "a stored newsletter has at least one version")
	}
	if len(versions) > MaxVersionsPerDocument {
		return nil, newError(CodeInvalidVersion, "a stored newsletter holds more versions than one document may accumulate")
	}
	for i, v := range versions {
		if v.Number() != uint64(i+1) {
			return nil, newError(CodeInvalidVersion, "a stored newsletter's versions are not a gapless sequence from one")
		}
	}
	d := &NewsletterDocument{
		scope: scope, id: id, title: title, state: state,
		versions: append([]Version{}, versions...), approval: approval, sentAt: sentAt.UTC(),
		version: version, createdAt: createdAt.UTC(), updatedAt: updatedAt.UTC(),
	}
	if state == StateApproved || state == StateSent {
		if approval.IsZero() {
			return nil, newError(CodeNotApproved, "a stored newsletter in %s carries no approval", state)
		}
		if err := d.checkApprovalStillBinds(); err != nil {
			return nil, err
		}
	}
	if state == StateSent && sentAt.IsZero() {
		return nil, newError(CodeIllegalTransition, "a stored newsletter that was sent records when")
	}
	return d, nil
}

func (d *NewsletterDocument) Scope() sk.DataScope  { return d.scope }
func (d *NewsletterDocument) Id() NewsletterId     { return d.id }
func (d *NewsletterDocument) Title() Title         { return d.title }
func (d *NewsletterDocument) State() DocumentState { return d.state }
func (d *NewsletterDocument) Approval() Approval   { return d.approval }
func (d *NewsletterDocument) SentAt() time.Time    { return d.sentAt }
func (d *NewsletterDocument) Version() uint64      { return d.version }
func (d *NewsletterDocument) CreatedAt() time.Time { return d.createdAt }
func (d *NewsletterDocument) UpdatedAt() time.Time { return d.updatedAt }
func (d *NewsletterDocument) VersionCount() int    { return len(d.versions) }

// Versions returns a copy of the history.
func (d *NewsletterDocument) Versions() []Version { return append([]Version{}, d.versions...) }

// Latest is the most recent version. A document always has one.
func (d *NewsletterDocument) Latest() Version { return d.versions[len(d.versions)-1] }

// VersionNumbered returns one version of the history.
func (d *NewsletterDocument) VersionNumbered(number uint64) (Version, error) {
	if number == 0 || number > uint64(len(d.versions)) {
		return Version{}, newError(CodeInvalidVersion, "this newsletter has no such version")
	}
	return d.versions[number-1], nil
}

// AddVersion appends a new draft.
//
// A document already approved returns to drafting, because the approval was
// given for content that is no longer the latest. That is the rule the whole
// aggregate exists to keep: an approval names one version and never migrates.
func (d *NewsletterDocument) AddVersion(hash sk.ContentHash, items []ItemRef, by Authorship, now time.Time) ([]Event, error) {
	if d.state == StateSent || d.state == StateArchived {
		return nil, newError(CodeVersionImmutable,
			"a newsletter that was %s takes no new versions; a correction is a new issue", d.state)
	}
	if len(d.versions) >= MaxVersionsPerDocument {
		return nil, newError(CodeInvalidVersion,
			"a newsletter holds at most %d versions; beyond that it is a new document", MaxVersionsPerDocument)
	}
	next, err := NewVersion(uint64(len(d.versions))+1, hash, items, by, 0, now)
	if err != nil {
		return nil, err
	}
	return d.append(next, now), nil
}

// RollBackTo creates a new version holding what an earlier one held.
//
// It does not remove anything. Rolling back by deleting versions would destroy
// the record of what was approved and when, which is the evidence an editor
// needs when asked why readers got what they got.
func (d *NewsletterDocument) RollBackTo(number uint64, by Authorship, now time.Time) ([]Event, error) {
	if d.state == StateSent || d.state == StateArchived {
		return nil, newError(CodeVersionImmutable,
			"a newsletter that was %s takes no new versions; a correction is a new issue", d.state)
	}
	source, err := d.VersionNumbered(number)
	if err != nil {
		return nil, err
	}
	if number == uint64(len(d.versions)) {
		return nil, newError(CodeInvalidVersion, "rolling back to the latest version would change nothing")
	}
	if by.IsZero() {
		return nil, newError(CodeInvalidActor, "a rollback names who performed it")
	}
	next, err := NewVersion(uint64(len(d.versions))+1, source.ContentHash(), source.Items(), by, number, now)
	if err != nil {
		return nil, err
	}
	return d.append(next, now), nil
}

func (d *NewsletterDocument) append(next Version, now time.Time) []Event {
	d.versions = append(d.versions, next)
	events := []Event{}
	if d.state == StateApproved {
		// The approval is dropped rather than kept: content nobody approved
		// must not inherit somebody's name.
		withdrawn := d.approval
		d.approval = Approval{}
		d.state = StateDraft
		events = append(events, ApprovalSuperseded{
			eventBase:  d.base(EventApprovalSuperseded, now.UTC()),
			Version:    withdrawn.VersionNumber(),
			ApprovedBy: withdrawn.ApprovedBy(),
		})
	}
	d.touch(now)
	return append(events, VersionCreated{eventBase: d.base(EventVersionCreated, d.updatedAt), Version: versionFactOf(next)})
}

// Approve binds a person's approval to one exact version and its items.
//
// The caller states the version number, its content hash and the item revisions
// it expects. All three are checked, so an approval given against a stale view
// of the document is refused rather than applied to whatever is there now.
func (d *NewsletterDocument) Approve(actor string, number uint64, hash sk.ContentHash, items []ItemRef, now time.Time) ([]Event, error) {
	if actor == "" {
		return nil, newError(CodeModelMayNotApprove,
			"approving an issue names the person who approved it; without one this is a model deciding what readers receive")
	}
	if err := CheckTransition(d.state, StateApproved); err != nil {
		return nil, err
	}
	target, err := d.VersionNumbered(number)
	if err != nil {
		return nil, err
	}
	if number != uint64(len(d.versions)) {
		return nil, newError(CodeApprovalStale,
			"only the latest version can be approved; a newer draft exists that this approval did not see")
	}
	if hash.IsZero() || !target.ContentHash().Equal(hash) {
		return nil, newError(CodeApprovalStale,
			"the content approved is not the content stored for that version")
	}
	if !target.HoldsExactly(items) {
		return nil, newError(CodeApprovalStale,
			"the articles and revisions approved are not the ones this version holds")
	}
	d.approval = Approval{versionNumber: number, contentHash: hash, approvedBy: actor, approvedAt: now.UTC()}
	d.state = StateApproved
	d.touch(now)
	return []Event{Approved{
		eventBase:  d.base(EventApproved, d.updatedAt),
		Version:    number,
		ApprovedBy: actor,
		Hash:       hash.String(),
	}}, nil
}

// MarkSent records that the approved version went to readers.
//
// It re-checks the binding first. A document whose approval no longer matches
// its content is not an approved document, whatever its state field says.
func (d *NewsletterDocument) MarkSent(actor string, now time.Time) ([]Event, error) {
	if actor == "" {
		return nil, newError(CodeInvalidActor, "recording a send names who recorded it")
	}
	if err := CheckTransition(d.state, StateSent); err != nil {
		return nil, err
	}
	if d.approval.IsZero() {
		return nil, newError(CodeNotApproved, "an unapproved newsletter is never sent")
	}
	if err := d.checkApprovalStillBinds(); err != nil {
		return nil, err
	}
	d.state = StateSent
	d.sentAt = now.UTC()
	d.touch(now)
	return []Event{Sent{
		eventBase: d.base(EventSent, d.updatedAt),
		Version:   d.approval.VersionNumber(),
		SentBy:    actor,
		Hash:      d.approval.ContentHash().String(),
	}}, nil
}

// Archive withdraws a document from use, keeping its versions readable.
func (d *NewsletterDocument) Archive(actor, reason string, now time.Time) ([]Event, error) {
	if actor == "" {
		return nil, newError(CodeInvalidActor, "archiving a newsletter names who archived it")
	}
	if err := CheckTransition(d.state, StateArchived); err != nil {
		return nil, err
	}
	d.state = StateArchived
	d.touch(now)
	return []Event{Archived{
		eventBase:  d.base(EventArchived, d.updatedAt),
		ArchivedBy: actor,
		Reason:     reason,
	}}, nil
}

// checkApprovalStillBinds re-derives the binding rather than trusting it.
func (d *NewsletterDocument) checkApprovalStillBinds() error {
	target, err := d.VersionNumbered(d.approval.VersionNumber())
	if err != nil {
		return newError(CodeApprovalStale, "the approval names a version this newsletter does not have")
	}
	if !target.ContentHash().Equal(d.approval.ContentHash()) {
		return newError(CodeApprovalStale, "the approved content hash is not the hash of the version it names")
	}
	return nil
}

func (d *NewsletterDocument) touch(now time.Time) {
	d.version++
	d.updatedAt = now.UTC()
}

func (d *NewsletterDocument) base(name string, at time.Time) eventBase {
	return eventBase{
		name: name, scope: d.scope, aggregateType: AggregateNewsletter,
		aggregate: d.id.String(), version: d.version, at: at,
	}
}

// requireTenantScope refuses the platform scope. A newsletter is one tenant's
// document, sent to that tenant's readers.
func requireTenantScope(scope sk.DataScope) error {
	if err := scope.Validate(); err != nil {
		return newError(CodeInvalidScope, "no usable data scope was supplied")
	}
	if !scope.IsTenant() {
		return newError(CodeInvalidScope, "newsletters are tenant-owned; the platform scope has none")
	}
	return nil
}
