package domain_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

var t0 = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

func articleId(t *testing.T, n int) string {
	t.Helper()
	gen := sk.NewSequentialIdGenerator()
	var last string
	for i := 0; i < n; i++ {
		last = gen.NewId()
	}
	return "art_" + last
}

func item(t *testing.T, n int, revision uint64) domain.ItemRef {
	t.Helper()
	ref, err := domain.NewItemRef(articleId(t, n), revision)
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

func newsletterId(t *testing.T) domain.NewsletterId {
	t.Helper()
	id, err := domain.ParseNewsletterId("nws_5k2m9q4x7b3vn8htgpr61z")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func title(t *testing.T) domain.Title {
	t.Helper()
	got, err := domain.ParseTitle("EV Weekly, issue 12")
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func person(t *testing.T, name string) domain.Authorship {
	t.Helper()
	by, err := domain.ByPerson(name)
	if err != nil {
		t.Fatal(err)
	}
	return by
}

func draft(t *testing.T, scope sk.DataScope) *domain.NewsletterDocument {
	t.Helper()
	d, events, err := domain.Draft(scope, newsletterId(t), title(t),
		sk.ContentHashOf([]byte("issue twelve")), []domain.ItemRef{item(t, 1, 1), item(t, 2, 1)},
		person(t, "editor-7"), t0)
	if err != nil {
		t.Fatalf("Draft: %v", err)
	}
	if len(events) != 2 || events[0].EventName() != domain.EventDrafted || events[1].EventName() != domain.EventVersionCreated {
		t.Fatalf("drafting produced %v", names(events))
	}
	return d
}

// An approval binds one exact version, its exact bytes and its exact article
// revisions. A caller working from a stale view is refused rather than having
// their name attached to whatever is there now.
func TestAnApprovalBindsOneExactVersionAndItsExactRevisions(t *testing.T) {
	p := tenanttest.Paired(t)
	d := draft(t, p.A.Scope)
	hash := sk.ContentHashOf([]byte("issue twelve"))
	items := []domain.ItemRef{item(t, 1, 1), item(t, 2, 1)}

	// A model cannot approve, because there is no actor to name.
	if _, err := d.Approve("", current(t, d), 1, hash, items, t0); !errors.Is(err, domain.ErrModelMayNotApprove) {
		t.Errorf("an issue was approved by nobody: %v", err)
	}
	// Wrong bytes, wrong items and wrong revisions are each refused.
	for name, call := range map[string]func() error{
		"different content": func() error {
			_, err := d.Approve("editor-7", current(t, d), 1, sk.ContentHashOf([]byte("something else")), items, t0)
			return err
		},
		"no content hash": func() error {
			_, err := d.Approve("editor-7", current(t, d), 1, sk.ContentHash{}, items, t0)
			return err
		},
		"an item that is not there": func() error {
			_, err := d.Approve("editor-7", current(t, d), 1, hash, []domain.ItemRef{item(t, 1, 1), item(t, 9, 1)}, t0)
			return err
		},
		"a revision that moved on": func() error {
			_, err := d.Approve("editor-7", current(t, d), 1, hash, []domain.ItemRef{item(t, 1, 2), item(t, 2, 1)}, t0)
			return err
		},
		"fewer items than the version holds": func() error {
			_, err := d.Approve("editor-7", current(t, d), 1, hash, []domain.ItemRef{item(t, 1, 1)}, t0)
			return err
		},
	} {
		if err := call(); !errors.Is(err, domain.ErrApprovalStale) {
			t.Errorf("approving with %s was accepted: %v", name, err)
		}
	}
	if d.State() != domain.StateDraft {
		t.Fatalf("a refused approval moved the document to %s", d.State())
	}

	events, err := d.Approve("editor-7", current(t, d), 1, hash, items, t0.Add(time.Hour))
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if d.State() != domain.StateApproved || d.Approval().ApprovedBy() != "editor-7" ||
		d.Approval().VersionNumber() != 1 || d.Approval().ApprovedAt().IsZero() {
		t.Errorf("the approval is %+v", d.Approval())
	}
	if len(events) != 1 || events[0].EventName() != domain.EventApproved {
		t.Fatalf("approving produced %v", names(events))
	}
}

// A new version after approval returns the document to drafting and says so.
// Content nobody approved must not inherit somebody's name.
func TestANewVersionAfterApprovalDropsTheApproval(t *testing.T) {
	p := tenanttest.Paired(t)
	d := draft(t, p.A.Scope)
	hash := sk.ContentHashOf([]byte("issue twelve"))
	items := []domain.ItemRef{item(t, 1, 1), item(t, 2, 1)}
	if _, err := d.Approve("editor-7", current(t, d), 1, hash, items, t0); err != nil {
		t.Fatal(err)
	}

	events, err := d.AddVersion(sk.ContentHashOf([]byte("issue twelve, revised")),
		[]domain.ItemRef{item(t, 1, 2), item(t, 2, 1), item(t, 3, 1)}, person(t, "editor-9"), t0.Add(time.Hour))
	if err != nil {
		t.Fatalf("AddVersion: %v", err)
	}
	if d.State() != domain.StateDraft || !d.Approval().IsZero() {
		t.Fatalf("the approval survived a new version: state=%s approval=%+v", d.State(), d.Approval())
	}
	if len(events) != 2 || events[0].EventName() != domain.EventApprovalSuperseded || events[1].EventName() != domain.EventVersionCreated {
		t.Fatalf("adding a version after approval produced %v", names(events))
	}
	superseded, ok := events[0].(domain.ApprovalSuperseded)
	if !ok || superseded.ApprovedBy != "editor-7" || superseded.Version != 1 {
		t.Errorf("the superseded fact is %+v", events[0])
	}
	// Both facts are one change, so both announce the version it made: the
	// outbox keys its rows by that version, and a supersession stamped with
	// the approval's version would collide with the approval's own row.
	for _, e := range events {
		if e.AggregateVersion() != d.Version() || !e.OccurredAt().Equal(d.UpdatedAt()) {
			t.Errorf("%s announces version %d at %s; the change made version %d at %s",
				e.EventName(), e.AggregateVersion(), e.OccurredAt(), d.Version(), d.UpdatedAt())
		}
	}

	// Approving the old version now is refused: a newer draft exists.
	if _, err := d.Approve("editor-7", current(t, d), 1, hash, items, t0); !errors.Is(err, domain.ErrApprovalStale) {
		t.Errorf("a superseded version was approved: %v", err)
	}
	// An unapproved document is never sent.
	if _, err := d.MarkSent("editor-7", t0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Errorf("an unapproved issue was sent: %v", err)
	}
}

// A rollback is a new version derived from an old one. Nothing is removed,
// because the history is the evidence of what readers were sent.
func TestARollbackAddsHistoryRatherThanRemovingIt(t *testing.T) {
	p := tenanttest.Paired(t)
	d := draft(t, p.A.Scope)
	first := current(t, d)

	if _, err := d.AddVersion(sk.ContentHashOf([]byte("a worse draft")),
		[]domain.ItemRef{item(t, 5, 1)}, person(t, "editor-9"), t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if d.VersionCount() != 2 {
		t.Fatalf("the document holds %d versions", d.VersionCount())
	}

	if _, err := d.RollBackTo(version(t, d, 2), person(t, "editor-7"), t0); !errors.Is(err, domain.ErrInvalidVersion) {
		t.Error("rolling back to the latest version was accepted")
	}
	beyond, err := domain.NewVersion(9, first.ContentHash(), first.Items(), person(t, "editor-7"), 0, t0)
	if err != nil {
		t.Fatal(err)
	}
	for name, source := range map[string]domain.Version{"a number the document does not have": beyond, "no version at all": {}} {
		if _, err := d.RollBackTo(source, person(t, "editor-7"), t0); !errors.Is(err, domain.ErrInvalidVersion) {
			t.Errorf("rolling back to %s was accepted", name)
		}
	}
	if _, err := d.RollBackTo(version(t, d, 1), domain.Authorship{}, t0); !errors.Is(err, domain.ErrInvalidActor) {
		t.Error("a rollback by nobody was accepted")
	}

	if _, err := d.RollBackTo(version(t, d, 1), person(t, "editor-7"), t0.Add(2*time.Hour)); err != nil {
		t.Fatalf("RollBackTo: %v", err)
	}
	if d.VersionCount() != 3 {
		t.Fatalf("a rollback changed the history to %d versions", d.VersionCount())
	}
	restored := current(t, d)
	if restored.Number() != 3 || restored.DerivedFrom() != 1 {
		t.Errorf("the rolled-back version is %+v", restored)
	}
	if !restored.ContentHash().Equal(first.ContentHash()) || !restored.HoldsExactly(first.Items()) {
		t.Error("the rolled-back version does not hold what the version it names held")
	}
	// The version it replaced is still part of the history.
	if err := d.RequireVersion(2); err != nil || version(t, d, 2).ItemCount() != 1 || len(d.NewVersions()) != 3 {
		t.Errorf("the superseded version is no longer part of the history: %v", err)
	}
	if !d.Latest().ContentHash().Equal(restored.ContentHash()) || d.Latest().Number() != 3 {
		t.Errorf("the head does not name the rolled-back version: %+v", d.Latest())
	}
}

// The document reaches readers only through an approval that still binds, and
// what was sent cannot be unsent.
func TestWhatReadersReceivedCannotBeUnsent(t *testing.T) {
	p := tenanttest.Paired(t)
	d := draft(t, p.A.Scope)
	hash := sk.ContentHashOf([]byte("issue twelve"))
	items := []domain.ItemRef{item(t, 1, 1), item(t, 2, 1)}
	if _, err := d.Approve("editor-7", current(t, d), 1, hash, items, t0); err != nil {
		t.Fatal(err)
	}

	if _, err := d.MarkSent("", t0); !errors.Is(err, domain.ErrInvalidActor) {
		t.Error("a send was recorded by nobody")
	}
	events, err := d.MarkSent("editor-7", t0.Add(time.Hour))
	if err != nil {
		t.Fatalf("MarkSent: %v", err)
	}
	if d.State() != domain.StateSent || d.SentAt().IsZero() {
		t.Fatalf("a sent document is %+v", d)
	}
	sent, ok := events[0].(domain.Sent)
	if !ok || sent.Version != 1 || sent.Hash != hash.String() || sent.SentBy != "editor-7" {
		t.Errorf("the send fact is %+v", events[0])
	}

	// A correction is a new issue, not a new version of this one.
	if _, err := d.AddVersion(hash, items, person(t, "editor-7"), t0); !errors.Is(err, domain.ErrVersionImmutable) {
		t.Errorf("a sent issue took a new version: %v", err)
	}
	if _, err := d.RollBackTo(version(t, d, 1), person(t, "editor-7"), t0); !errors.Is(err, domain.ErrVersionImmutable) {
		t.Errorf("a sent issue was rolled back: %v", err)
	}
	if _, err := d.MarkSent("editor-7", t0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Errorf("an issue was sent twice: %v", err)
	}

	// Archiving keeps the history readable.
	if _, err := d.Archive("editor-7", "superseded by issue 13", t0.Add(2*time.Hour)); err != nil {
		t.Fatalf("Archive: %v", err)
	}
	if d.State() != domain.StateArchived || d.VersionCount() != 1 {
		t.Errorf("archiving changed the history: %+v", d)
	}
	if _, err := d.Archive("editor-7", "", t0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Error("an archived document was archived again")
	}
}

// The state table is the specification, self-transitions included.
func TestTheDocumentStateTableIsTheSpecification(t *testing.T) {
	legal := map[string]bool{
		"DRAFT>APPROVED": true, "DRAFT>ARCHIVED": true,
		"APPROVED>DRAFT": true, "APPROVED>SENT": true, "APPROVED>ARCHIVED": true,
		"SENT>ARCHIVED": true,
	}
	states := domain.AllDocumentStates()
	if len(states) != 4 {
		t.Fatalf("there are %d states", len(states))
	}
	for _, from := range states {
		for _, to := range states {
			key := from.String() + ">" + to.String()
			err := domain.CheckTransition(from, to)
			if legal[key] && err != nil {
				t.Errorf("%s is refused: %v", key, err)
			}
			if !legal[key] && err == nil {
				t.Errorf("%s is allowed", key)
			}
		}
	}
	if !domain.StateArchived.IsTerminal() || domain.StateSent.IsTerminal() {
		t.Error("the terminal state is wrong")
	}
	for _, bad := range []string{"", "draft", "PUBLISHED", "DELETED"} {
		if _, err := domain.ParseDocumentState(bad); !errors.Is(err, domain.ErrUnknownState) {
			t.Errorf("ParseDocumentState(%q) was accepted", bad)
		}
	}
}

// A stored document is re-checked when it is read back, including whether its
// approval still binds the version it names.
func TestAStoredDocumentIsRecheckedWhenItIsReadBack(t *testing.T) {
	p := tenanttest.Paired(t)
	d := draft(t, p.A.Scope)
	hash := sk.ContentHashOf([]byte("issue twelve"))
	if _, err := d.Approve("editor-7", current(t, d), 1, hash, []domain.ItemRef{item(t, 1, 1), item(t, 2, 1)}, t0); err != nil {
		t.Fatal(err)
	}

	back, err := domain.Rehydrate(p.A.Scope, d.Id(), d.Title(), d.State(), d.Latest(), d.Approval(),
		time.Time{}, d.Version(), d.CreatedAt(), d.UpdatedAt())
	if err != nil {
		t.Fatalf("Rehydrate: %v", err)
	}
	if back.State() != domain.StateApproved || back.Approval().ApprovedBy() != "editor-7" || back.VersionCount() != 1 {
		t.Errorf("a stored document did not rebuild: %+v", back)
	}

	// An approval naming a version that is not the head, or naming a hash that
	// is not the head's, is refused rather than returned.
	otherHead, err := domain.NewVersionHead(1, sk.ContentHashOf([]byte("different")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := domain.Rehydrate(p.A.Scope, d.Id(), d.Title(), domain.StateApproved,
		otherHead, d.Approval(), time.Time{}, 2, t0, t0); !errors.Is(err, domain.ErrApprovalStale) {
		t.Error("a stored approval whose hash does not match its version was accepted")
	}
	laterHead, err := domain.NewVersionHead(2, hash)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := domain.Rehydrate(p.A.Scope, d.Id(), d.Title(), domain.StateApproved,
		laterHead, d.Approval(), time.Time{}, 3, t0, t0); !errors.Is(err, domain.ErrApprovalStale) {
		t.Error("a stored approval naming a version older than the head was accepted")
	}
	for name, head := range map[string]func() (domain.VersionHead, error){
		"version zero": func() (domain.VersionHead, error) { return domain.NewVersionHead(0, hash) },
		"beyond the bound": func() (domain.VersionHead, error) {
			return domain.NewVersionHead(domain.MaxVersionsPerDocument+1, hash)
		},
		"with no content hash": func() (domain.VersionHead, error) { return domain.NewVersionHead(1, sk.ContentHash{}) },
	} {
		if _, err := head(); !errors.Is(err, domain.ErrInvalidVersion) {
			t.Errorf("a stored head %s was accepted: %v", name, err)
		}
	}

	for name, call := range map[string]func() error{
		"platform scope": func() error {
			_, err := domain.Rehydrate(sk.PlatformScope(), d.Id(), d.Title(), domain.StateDraft, d.Latest(), domain.Approval{}, time.Time{}, 1, t0, t0)
			return err
		},
		"no versions": func() error {
			_, err := domain.Rehydrate(p.A.Scope, d.Id(), d.Title(), domain.StateDraft, domain.VersionHead{}, domain.Approval{}, time.Time{}, 1, t0, t0)
			return err
		},
		"no aggregate version": func() error {
			_, err := domain.Rehydrate(p.A.Scope, d.Id(), d.Title(), domain.StateDraft, d.Latest(), domain.Approval{}, time.Time{}, 0, t0, t0)
			return err
		},
		"unknown state": func() error {
			_, err := domain.Rehydrate(p.A.Scope, d.Id(), d.Title(), domain.DocumentState("DELETED"), d.Latest(), domain.Approval{}, time.Time{}, 1, t0, t0)
			return err
		},
		"approved with no approval": func() error {
			_, err := domain.Rehydrate(p.A.Scope, d.Id(), d.Title(), domain.StateApproved, d.Latest(), domain.Approval{}, time.Time{}, 1, t0, t0)
			return err
		},
		"sent with no timestamp": func() error {
			_, err := domain.Rehydrate(p.A.Scope, d.Id(), d.Title(), domain.StateSent, d.Latest(), d.Approval(), time.Time{}, 1, t0, t0)
			return err
		},
		"a version behind its own history": func() error {
			third, _ := domain.NewVersionHead(3, hash)
			_, err := domain.Rehydrate(p.A.Scope, d.Id(), d.Title(), domain.StateDraft,
				third, domain.Approval{}, time.Time{}, 2, t0, t0)
			return err
		},
		"an approval by a name beyond its bound": func() error {
			_, err := domain.RehydrateApproval(1, hash, strings.Repeat("a", domain.MaxActorBytes+1), t0)
			return err
		},
	} {
		if err := call(); err == nil {
			t.Errorf("a stored document with %s was accepted", name)
		}
	}
}

// TestTenantIsolationANewsletterIsOwnedByOneTenant keeps the scope on the
// aggregate rather than on the caller's word.
func TestTenantIsolationANewsletterIsOwnedByOneTenant(t *testing.T) {
	p := tenanttest.Paired(t)
	hash := sk.ContentHashOf([]byte("issue twelve"))
	items := []domain.ItemRef{item(t, 1, 1)}

	for name, scope := range map[string]sk.DataScope{"platform": sk.PlatformScope(), "unset": {}} {
		if _, _, err := domain.Draft(scope, newsletterId(t), title(t), hash, items, person(t, "editor-7"), t0); !errors.Is(err, domain.ErrInvalidScope) {
			t.Errorf("a newsletter was drafted under the %s scope: %v", name, err)
		}
	}

	mine := draft(t, p.A.Scope)
	if _, err := mine.Approve("editor-7", current(t, mine), 1, sk.ContentHashOf([]byte("issue twelve")),
		[]domain.ItemRef{item(t, 1, 1), item(t, 2, 1)}, t0); err != nil {
		t.Fatal(err)
	}
	events, err := mine.MarkSent("editor-7", t0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if !e.Scope().Equal(p.A.Scope) || e.Scope().Equal(p.B.Scope) {
			t.Errorf("a fact escaped its scope: %+v", e)
		}
	}
}

// A version is well formed or it does not exist, and a title is a single line
// of bounded length.
func TestAVersionAndATitleAreWellFormedOrTheyDoNotExist(t *testing.T) {
	hash := sk.ContentHashOf([]byte("body"))
	by := person(t, "editor-7")
	one := []domain.ItemRef{item(t, 1, 1)}

	for name, call := range map[string]func() error{
		"version zero":    func() error { _, err := domain.NewVersion(0, hash, one, by, 0, t0); return err },
		"no content hash": func() error { _, err := domain.NewVersion(1, sk.ContentHash{}, one, by, 0, t0); return err },
		"no author":       func() error { _, err := domain.NewVersion(1, hash, one, domain.Authorship{}, 0, t0); return err },
		"no items":        func() error { _, err := domain.NewVersion(1, hash, nil, by, 0, t0); return err },
		"an unset item":   func() error { _, err := domain.NewVersion(1, hash, []domain.ItemRef{{}}, by, 0, t0); return err },
		"a repeated item": func() error {
			_, err := domain.NewVersion(1, hash, []domain.ItemRef{item(t, 1, 1), item(t, 1, 2)}, by, 0, t0)
			return err
		},
		"derived from itself": func() error { _, err := domain.NewVersion(2, hash, one, by, 2, t0); return err },
		"derived from later":  func() error { _, err := domain.NewVersion(2, hash, one, by, 5, t0); return err },
		"too many items": func() error {
			many := make([]domain.ItemRef, 0, domain.MaxItemsPerVersion+1)
			for i := 1; i <= domain.MaxItemsPerVersion+1; i++ {
				many = append(many, item(t, i, 1))
			}
			_, err := domain.NewVersion(1, hash, many, by, 0, t0)
			return err
		},
	} {
		if err := call(); err == nil {
			t.Errorf("a version with %s was built", name)
		}
	}

	for name, raw := range map[string]string{
		"empty":     "",
		"blank":     "   ",
		"multiline": "EV Weekly\nissue 12",
		"too long":  strings.Repeat("a", domain.MaxTitleLength+1),
	} {
		if _, err := domain.ParseTitle(raw); !errors.Is(err, domain.ErrInvalidTitle) {
			t.Errorf("a %s title was accepted", name)
		}
	}
	if got, err := domain.ParseTitle("  EV Weekly  "); err != nil || got.String() != "EV Weekly" {
		t.Errorf("a padded title became %q: %v", got, err)
	}

	for _, bad := range []string{"", "nws", "nws_short", "art_5k2m9q4x7b3vn8htgpr61z"} {
		if _, err := domain.ParseNewsletterId(bad); !errors.Is(err, domain.ErrInvalidId) {
			t.Errorf("ParseNewsletterId(%q) was accepted", bad)
		}
	}
	if _, err := domain.NewItemRef("art_5k2m9q4x7b3vn8htgpr61z", 0); !errors.Is(err, domain.ErrInvalidItem) {
		t.Error("an item with no revision was accepted")
	}
	if _, err := domain.NewItemRef("nope", 1); !errors.Is(err, domain.ErrInvalidItem) {
		t.Error("an item naming no article was accepted")
	}
	var zero domain.ItemRef
	if !zero.IsZero() || zero.Equal(zero) {
		t.Error("an unset item is usable and equal to itself")
	}
}

// A model may write a version, and the version says so, so an approver sees
// what they are approving before they approve it.
func TestAModelMayWriteAVersionAndTheVersionSaysSo(t *testing.T) {
	p := tenanttest.Paired(t)
	d := draft(t, p.A.Scope)

	byModel, err := domain.ByModel("local/qwen", "editor-7")
	if err != nil {
		t.Fatal(err)
	}
	refined := sk.ContentHashOf([]byte("a tighter draft"))
	events, err := d.AddVersion(refined, []domain.ItemRef{item(t, 1, 1)}, byModel, t0.Add(time.Hour))
	if err != nil {
		t.Fatalf("AddVersion: %v", err)
	}
	created, ok := events[len(events)-1].(domain.VersionCreated)
	if !ok || !created.Version.ByModel || created.Version.Model != "local/qwen" || created.Version.Actor != "editor-7" {
		t.Fatalf("the version fact is %+v", events[len(events)-1])
	}
	if !current(t, d).Authorship().ByModel() {
		t.Error("the stored version does not record that a model wrote it")
	}

	// A model still cannot approve its own draft: approval needs a person.
	if _, err := d.Approve("", current(t, d), 2, refined, []domain.ItemRef{item(t, 1, 1)}, t0); !errors.Is(err, domain.ErrModelMayNotApprove) {
		t.Errorf("a model-written version approved itself: %v", err)
	}
	if _, err := domain.ByModel("local/qwen", ""); !errors.Is(err, domain.ErrInvalidActor) {
		t.Error("a model acted unasked")
	}
	if _, err := domain.ByModel("", "editor-7"); !errors.Is(err, domain.ErrInvalidActor) {
		t.Error("an anonymous model wrote a version")
	}
	if _, err := domain.ByPerson(""); !errors.Is(err, domain.ErrInvalidActor) {
		t.Error("a version was written by nobody")
	}
	rebuilt, err := domain.RehydrateAuthorship("editor-7", "local/qwen", true)
	if err != nil || !rebuilt.ByModel() || rebuilt.Actor() != "editor-7" {
		t.Errorf("stored authorship did not rebuild: %+v %v", rebuilt, err)
	}
}

// current is the latest version of a document drafted in this test, whose
// whole history is still unsaved and so still held by the document.
func current(t *testing.T, d *domain.NewsletterDocument) domain.Version {
	t.Helper()
	created := d.NewVersions()
	if len(created) == 0 {
		t.Fatal("the document created no version in this test")
	}
	return created[len(created)-1]
}

// version is one version of a document drafted in this test.
func version(t *testing.T, d *domain.NewsletterDocument, number uint64) domain.Version {
	t.Helper()
	created := d.NewVersions()
	if number == 0 || number > uint64(len(created)) {
		t.Fatalf("the document created no version %d in this test", number)
	}
	return created[number-1]
}

func names(events []domain.Event) []string {
	out := make([]string, 0, len(events))
	for _, e := range events {
		out = append(out, e.EventName())
	}
	return out
}

// Every field a stored version or document carries is bounded in bytes, so the
// size fixture in the outbound adapter can prove each item fits its budget
// (ADR-0003 clause 11.1, NFR-CAP-001). Each bound is inclusive.
func TestEveryStoredFieldIsBoundedInBytes(t *testing.T) {
	p := tenanttest.Paired(t)
	long := strings.Repeat("a", domain.MaxActorBytes)
	tooLong := long + "a"

	if _, err := domain.ByPerson(long); err != nil {
		t.Errorf("a name at the bound was refused: %v", err)
	}
	if _, err := domain.ByModel(strings.Repeat("m", domain.MaxModelBytes), long); err != nil {
		t.Errorf("a model and a name at their bounds were refused: %v", err)
	}
	for name, call := range map[string]func() error{
		"a person":             func() error { _, err := domain.ByPerson(tooLong); return err },
		"the person who asked": func() error { _, err := domain.ByModel("local/qwen", tooLong); return err },
		"a model": func() error {
			_, err := domain.ByModel(strings.Repeat("m", domain.MaxModelBytes+1), "editor-7")
			return err
		},
		"an approver": func() error {
			d := draft(t, p.A.Scope)
			_, err := d.Approve(tooLong, current(t, d), 1, current(t, d).ContentHash(), current(t, d).Items(), t0)
			return err
		},
		"an article id": func() error {
			_, err := domain.NewItemRef("art_"+strings.Repeat("a", domain.MaxItemFieldBytes), 1)
			return err
		},
	} {
		if err := call(); err == nil {
			t.Errorf("%s one byte beyond the bound was accepted", name)
		}
	}

	// A full version renders well inside its item-list bound; the bound is what
	// the size budget relies on, not today's article id grammar.
	many := make([]domain.ItemRef, 0, domain.MaxItemsPerVersion)
	for i := 1; i <= domain.MaxItemsPerVersion; i++ {
		many = append(many, item(t, i, ^uint64(0)))
	}
	full, err := domain.NewVersion(1, sk.ContentHashOf([]byte("full")), many, person(t, long), 0, t0)
	if err != nil {
		t.Fatalf("a version at the item count bound was refused: %v", err)
	}
	if got := full.ItemsBytes(); got <= 0 || got > domain.MaxItemsBytes {
		t.Errorf("a full version renders %d item bytes, bound %d", got, domain.MaxItemsBytes)
	}
}

// A document holds at most MaxVersionsPerDocument versions, and a rollback is
// held to that bound as much as a revision is: both add a version.
func TestADocumentStopsAtItsVersionBound(t *testing.T) {
	p := tenanttest.Paired(t)
	d := draft(t, p.A.Scope)
	one := []domain.ItemRef{item(t, 1, 1)}
	for n := 2; n <= domain.MaxVersionsPerDocument; n++ {
		if _, err := d.AddVersion(sk.ContentHashOf([]byte{byte(n), byte(n >> 8)}), one, person(t, "editor-7"), t0); err != nil {
			t.Fatalf("version %d: %v", n, err)
		}
	}
	if d.VersionCount() != domain.MaxVersionsPerDocument {
		t.Fatalf("the document holds %d versions", d.VersionCount())
	}
	if _, err := d.AddVersion(sk.ContentHashOf([]byte("one more")), one, person(t, "editor-7"), t0); !errors.Is(err, domain.ErrInvalidVersion) {
		t.Errorf("a version beyond the bound was added: %v", err)
	}
	if _, err := d.RollBackTo(version(t, d, 1), person(t, "editor-7"), t0); !errors.Is(err, domain.ErrInvalidVersion) {
		t.Errorf("a rollback beyond the bound was added: %v", err)
	}
}

// The version handed to Approve is checked against the document's own head
// before anything is compared with it, so a store that answered with another
// version cannot have an approval bound to it.
func TestAnApprovalIsCheckedAgainstTheHeadNotTheVersionItWasHanded(t *testing.T) {
	p := tenanttest.Paired(t)
	d := draft(t, p.A.Scope)
	impostor, err := domain.NewVersion(1, sk.ContentHashOf([]byte("not what was drafted")),
		[]domain.ItemRef{item(t, 1, 1), item(t, 2, 1)}, person(t, "editor-7"), 0, t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Approve("editor-7", impostor, 1, impostor.ContentHash(), impostor.Items(), t0); !errors.Is(err, domain.ErrApprovalStale) {
		t.Errorf("an approval was bound to a version that is not the head: %v", err)
	}
	if _, err := d.Approve("editor-7", domain.Version{}, 1, current(t, d).ContentHash(), current(t, d).Items(), t0); !errors.Is(err, domain.ErrApprovalStale) {
		t.Errorf("an approval was bound to no version at all: %v", err)
	}
	if d.State() != domain.StateDraft {
		t.Errorf("a refused approval moved the document to %s", d.State())
	}
}
