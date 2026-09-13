package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

var t0 = time.Date(2026, 9, 12, 9, 0, 0, 0, time.UTC)

type harness struct {
	t       *testing.T
	scope   sk.DataScope
	article *domain.Article
	actor   domain.ActorId
	cover   domain.MediaCorrelationId
	now     time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	p := tenanttest.Paired(t)
	h := &harness{t: t, scope: p.A.Scope, actor: mustActor(t, "editor-17"), now: t0}

	cover, err := domain.ParseMediaCorrelationId(coverRaw)
	if err != nil {
		t.Fatalf("cover: %v", err)
	}
	h.cover = cover

	prov, err := domain.HumanProvenance(h.actor)
	if err != nil {
		t.Fatalf("provenance: %v", err)
	}
	art, events, err := domain.DraftArticle(h.scope, mustArticleId(t), mustHeadline(t, "Charging corridor opens"),
		mustBody(t, "The corridor spans four provinces."), mustLocale(t, "en"), prov, h.now)
	if err != nil {
		t.Fatalf("DraftArticle: %v", err)
	}
	assertEvents(t, events, "content.article.drafted.v1")
	h.article = art
	return h
}

func (h *harness) tick() time.Time {
	h.now = h.now.Add(time.Minute)
	return h.now
}

func (h *harness) toApproved() {
	h.t.Helper()
	a := h.article
	if _, err := a.SubmitForReview(h.actor, a.Version(), h.tick()); err != nil {
		h.t.Fatalf("SubmitForReview: %v", err)
	}
	rev := a.CurrentRevision()
	if _, err := a.Approve(h.actor, rev.Number(), rev.ContentHash(), h.cover, a.Version(), h.tick()); err != nil {
		h.t.Fatalf("Approve: %v", err)
	}
}

func TestDraftArticleStartsInDraftAtVersionOne(t *testing.T) {
	h := newHarness(t)
	a := h.article

	if a.State() != domain.StateDraft {
		t.Errorf("state = %s, want DRAFT", a.State())
	}
	if a.Version() != 1 {
		t.Errorf("version = %d, want 1", a.Version())
	}
	if a.CurrentRevision().Number().Uint() != 1 {
		t.Errorf("revision = %d, want 1", a.CurrentRevision().Number().Uint())
	}
	if !a.Scope().Equal(h.scope) {
		t.Error("article does not carry the scope it was drafted in")
	}
	if _, ok := a.Approval(); ok {
		t.Error("a fresh draft reports an approval")
	}
	if _, ok := a.Publication(); ok {
		t.Error("a fresh draft reports a publication")
	}
}

func TestDraftArticleRefusesAnUnusableScope(t *testing.T) {
	prov, _ := domain.HumanProvenance(mustActor(t, "editor-17"))
	_, _, err := domain.DraftArticle(sk.DataScope{}, mustArticleId(t), mustHeadline(t, "h"),
		mustBody(t, "b"), mustLocale(t, "en"), prov, t0)
	if !errors.Is(err, domain.ErrInvalidScope) {
		t.Fatalf("error = %v, want ErrInvalidScope", err)
	}
}

// P-06 again, at the aggregate: platform scope is not a place to keep a tenant's
// editorial work.
func TestDraftArticleRefusesPlatformScope(t *testing.T) {
	prov, _ := domain.HumanProvenance(mustActor(t, "editor-17"))
	_, _, err := domain.DraftArticle(sk.PlatformScope(), mustArticleId(t), mustHeadline(t, "h"),
		mustBody(t, "b"), mustLocale(t, "en"), prov, t0)
	if !errors.Is(err, domain.ErrInvalidScope) {
		t.Fatalf("error = %v, want ErrInvalidScope", err)
	}
}

func TestHappyPathDraftToPublished(t *testing.T) {
	h := newHarness(t)
	a := h.article

	events, err := a.SubmitForReview(h.actor, a.Version(), h.tick())
	if err != nil {
		t.Fatalf("SubmitForReview: %v", err)
	}
	assertEvents(t, events, "content.article.submitted_for_review.v1")
	if a.State() != domain.StateUnderReview || a.Version() != 2 {
		t.Fatalf("state=%s version=%d", a.State(), a.Version())
	}

	rev := a.CurrentRevision()
	events, err = a.Approve(h.actor, rev.Number(), rev.ContentHash(), h.cover, a.Version(), h.tick())
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	assertEvents(t, events, "content.article.revision_approved.v1")

	approval, ok := a.Approval()
	if !ok {
		t.Fatal("no approval recorded")
	}
	if approval.Revision() != rev.Number() || approval.ContentHash() != rev.ContentHash() {
		t.Error("approval is not bound to the exact revision and hash")
	}
	if approval.CoverAsset() != h.cover {
		t.Error("approval did not bind the cover asset")
	}

	publishAt := h.tick()
	events, err = a.Publish(h.actor, publishAt, a.Version(), publishAt)
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	assertEvents(t, events, "content.article.published.v1")

	pub, ok := a.Publication()
	if !ok {
		t.Fatal("no publication recorded")
	}
	if pub.Revision() != rev.Number() || pub.ContentHash() != rev.ContentHash() || pub.CoverAsset() != h.cover {
		t.Error("publication is not bound to the approved revision, hash and cover")
	}
	if !pub.PublishedAt().Equal(publishAt) {
		t.Errorf("publishedAt = %v, want %v", pub.PublishedAt(), publishAt)
	}
	if a.State() != domain.StatePublished {
		t.Errorf("state = %s, want PUBLISHED", a.State())
	}
}

// Every state change names the version it expects.
func TestEveryCommandEnforcesTheExpectedVersion(t *testing.T) {
	h := newHarness(t)
	a := h.article
	stale := a.Version() - 1
	ahead := a.Version() + 1

	for name, call := range map[string]func(domain.Version) error{
		"SubmitForReview": func(v domain.Version) error { _, err := a.SubmitForReview(h.actor, v, h.tick()); return err },
		"Archive":         func(v domain.Version) error { _, err := a.Archive(h.actor, v, h.tick()); return err },
	} {
		t.Run(name+" stale", func(t *testing.T) {
			if err := call(stale); !errors.Is(err, domain.ErrVersionConflict) {
				t.Errorf("error = %v, want ErrVersionConflict", err)
			}
		})
		t.Run(name+" ahead", func(t *testing.T) {
			if err := call(ahead); !errors.Is(err, domain.ErrVersionConflict) {
				t.Errorf("error = %v, want ErrVersionConflict", err)
			}
		})
	}
	if a.Version() != 1 || a.State() != domain.StateDraft {
		t.Errorf("a refused command mutated the aggregate: state=%s version=%d", a.State(), a.Version())
	}
}

func TestIllegalTransitionsAreRefusedAndLeaveTheAggregateUntouched(t *testing.T) {
	h := newHarness(t)
	a := h.article

	// DRAFT cannot approve, publish or be rejected.
	rev := a.CurrentRevision()
	if _, err := a.Approve(h.actor, rev.Number(), rev.ContentHash(), h.cover, a.Version(), h.tick()); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Errorf("Approve from DRAFT = %v, want ErrIllegalTransition", err)
	}
	if _, err := a.Publish(h.actor, h.tick(), a.Version(), h.tick()); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Errorf("Publish from DRAFT = %v, want ErrIllegalTransition", err)
	}
	if _, err := a.Reject(h.actor, "not ready", a.Version(), h.tick()); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Errorf("Reject from DRAFT = %v, want ErrIllegalTransition", err)
	}
	if a.State() != domain.StateDraft || a.Version() != 1 {
		t.Errorf("refused commands mutated the aggregate: state=%s version=%d", a.State(), a.Version())
	}
}

// A repeated command is refused, not silently absorbed.
func TestRepeatedCommandIsRefusedRatherThanIgnored(t *testing.T) {
	h := newHarness(t)
	a := h.article
	if _, err := a.SubmitForReview(h.actor, a.Version(), h.tick()); err != nil {
		t.Fatalf("SubmitForReview: %v", err)
	}
	_, err := a.SubmitForReview(h.actor, a.Version(), h.tick())
	if !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("second SubmitForReview = %v, want ErrIllegalTransition", err)
	}
}

func TestApprovalMustNameTheCurrentRevisionAndHash(t *testing.T) {
	h := newHarness(t)
	a := h.article
	if _, err := a.SubmitForReview(h.actor, a.Version(), h.tick()); err != nil {
		t.Fatalf("SubmitForReview: %v", err)
	}
	rev := a.CurrentRevision()
	otherHash := domain.ComputeContentHash(mustHeadline(t, "different"), mustBody(t, "different"), mustLocale(t, "en"))

	if _, err := a.Approve(h.actor, rev.Number(), otherHash, h.cover, a.Version(), h.tick()); !errors.Is(err, domain.ErrRevisionMismatch) {
		t.Errorf("approval of a foreign hash = %v, want ErrRevisionMismatch", err)
	}
	if _, err := a.Approve(h.actor, rev.Number().Next(), rev.ContentHash(), h.cover, a.Version(), h.tick()); !errors.Is(err, domain.ErrRevisionMismatch) {
		t.Errorf("approval of a future revision = %v, want ErrRevisionMismatch", err)
	}
}

// The business invariant from the newsroom: no cover asset, no publication.
func TestApprovalRequiresACoverAsset(t *testing.T) {
	h := newHarness(t)
	a := h.article
	if _, err := a.SubmitForReview(h.actor, a.Version(), h.tick()); err != nil {
		t.Fatalf("SubmitForReview: %v", err)
	}
	rev := a.CurrentRevision()
	_, err := a.Approve(h.actor, rev.Number(), rev.ContentHash(), domain.MediaCorrelationId{}, a.Version(), h.tick())
	if !errors.Is(err, domain.ErrCoverAssetRequired) {
		t.Fatalf("error = %v, want ErrCoverAssetRequired", err)
	}
}

func TestPublishRequiresAnExplicitTimestampNotBeforeApproval(t *testing.T) {
	h := newHarness(t)
	h.toApproved()
	a := h.article

	if _, err := a.Publish(h.actor, time.Time{}, a.Version(), h.tick()); !errors.Is(err, domain.ErrPublishTimeRequired) {
		t.Errorf("zero publish time = %v, want ErrPublishTimeRequired", err)
	}
	approval, _ := a.Approval()
	if _, err := a.Publish(h.actor, approval.DecidedAt().Add(-time.Second), a.Version(), h.tick()); !errors.Is(err, domain.ErrPublishTimeRequired) {
		t.Errorf("publish time before approval = %v, want ErrPublishTimeRequired", err)
	}
}

// Withdrawal invalidates the approval: an approval never authorises a second act.
func TestWithdrawApprovalDiscardsTheApproval(t *testing.T) {
	h := newHarness(t)
	h.toApproved()
	a := h.article

	events, err := a.WithdrawApproval(h.actor, a.Version(), h.tick())
	if err != nil {
		t.Fatalf("WithdrawApproval: %v", err)
	}
	assertEvents(t, events, "content.article.approval_withdrawn.v1")
	if a.State() != domain.StateDraft {
		t.Errorf("state = %s, want DRAFT", a.State())
	}
	if _, ok := a.Approval(); ok {
		t.Fatal("the approval survived withdrawal")
	}
}

// A new revision after approval must not inherit that approval.
func TestRevisingAfterWithdrawalInvalidatesTheOldDecision(t *testing.T) {
	h := newHarness(t)
	h.toApproved()
	a := h.article
	if _, err := a.WithdrawApproval(h.actor, a.Version(), h.tick()); err != nil {
		t.Fatalf("WithdrawApproval: %v", err)
	}

	prov, _ := domain.HumanProvenance(h.actor)
	events, err := a.Revise(mustHeadline(t, "Corrected headline"), mustBody(t, "Corrected body."), mustLocale(t, "en"), prov, a.Version(), h.tick())
	if err != nil {
		t.Fatalf("Revise: %v", err)
	}
	assertEvents(t, events, "content.article.revised.v1")
	if a.CurrentRevision().Number().Uint() != 2 {
		t.Errorf("revision = %d, want 2", a.CurrentRevision().Number().Uint())
	}
	if len(a.Revisions()) != 2 {
		t.Errorf("history has %d revisions, want 2", len(a.Revisions()))
	}
	if _, ok := a.Approval(); ok {
		t.Error("a new revision inherited the withdrawn approval")
	}
}

// Revisions are immutable: the history returned to a caller cannot be edited.
func TestRevisionHistoryIsNotAliasedToTheCaller(t *testing.T) {
	h := newHarness(t)
	a := h.article
	before := a.Revisions()
	before[0] = domain.Revision{}
	if a.CurrentRevision().Number().IsZero() {
		t.Fatal("mutating the returned slice changed the aggregate")
	}
}

func TestReviseIsRefusedOutsideDraft(t *testing.T) {
	h := newHarness(t)
	a := h.article
	if _, err := a.SubmitForReview(h.actor, a.Version(), h.tick()); err != nil {
		t.Fatalf("SubmitForReview: %v", err)
	}
	prov, _ := domain.HumanProvenance(h.actor)
	_, err := a.Revise(mustHeadline(t, "x"), mustBody(t, "y"), mustLocale(t, "en"), prov, a.Version(), h.tick())
	if !errors.Is(err, domain.ErrNotEditable) {
		t.Fatalf("error = %v, want ErrNotEditable", err)
	}
}

// P-23: a model can populate a draft; it can never decide.
func TestModelProvenanceMayDraftButNeverDecide(t *testing.T) {
	h := newHarness(t)
	a := h.article
	model, err := domain.ModelProvenance("bedrock", "claude-x", "localise")
	if err != nil {
		t.Fatalf("ModelProvenance: %v", err)
	}

	if _, err := a.Revise(mustHeadline(t, "Model headline"), mustBody(t, "Model body."), mustLocale(t, "en"), model, a.Version(), h.tick()); err != nil {
		t.Fatalf("a model must be allowed to populate a draft: %v", err)
	}
	if a.State() != domain.StateDraft {
		t.Fatalf("a model revision moved the state to %s", a.State())
	}
	if !a.CurrentRevision().Provenance().IsModel() {
		t.Error("revision lost its model provenance")
	}
}

// No model call happens after approval.
func TestEnrichmentIsRefusedOnceApproved(t *testing.T) {
	h := newHarness(t)
	a := h.article
	model, _ := domain.ModelProvenance("bedrock", "claude-x", "summarise")

	events, err := a.ProposeEnrichment(model, "A two-line summary.", a.Version(), h.tick())
	if err != nil {
		t.Fatalf("ProposeEnrichment in DRAFT: %v", err)
	}
	assertEvents(t, events, "content.article.enrichment_proposed.v1")
	if a.State() != domain.StateDraft {
		t.Fatal("an enrichment moved the state")
	}

	h.toApproved()
	if _, err := a.ProposeEnrichment(model, "Another summary.", a.Version(), h.tick()); !errors.Is(err, domain.ErrModelMayNotDecide) {
		t.Fatalf("enrichment after approval = %v, want ErrModelMayNotDecide", err)
	}
}

func TestArchivedIsTerminalAtTheAggregate(t *testing.T) {
	h := newHarness(t)
	a := h.article
	if _, err := a.Archive(h.actor, a.Version(), h.tick()); err != nil {
		t.Fatalf("Archive: %v", err)
	}
	if a.State() != domain.StateArchived {
		t.Fatalf("state = %s", a.State())
	}
	if _, err := a.SubmitForReview(h.actor, a.Version(), h.tick()); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Errorf("SubmitForReview after archive = %v, want ErrIllegalTransition", err)
	}
}

// Events carry the scope and the version they were produced at, so a consumer
// never has to guess which tenant a fact belongs to.
func TestEventsCarryScopeIdentityAndVersion(t *testing.T) {
	h := newHarness(t)
	a := h.article
	events, err := a.SubmitForReview(h.actor, a.Version(), h.tick())
	if err != nil {
		t.Fatalf("SubmitForReview: %v", err)
	}
	for _, e := range events {
		if !e.Scope().Equal(h.scope) {
			t.Errorf("%s: scope = %v", e.EventName(), e.Scope())
		}
		if e.AggregateId() != a.Id() {
			t.Errorf("%s: aggregate id mismatch", e.EventName())
		}
		if e.AggregateVersion() != a.Version() {
			t.Errorf("%s: version = %d, want %d", e.EventName(), e.AggregateVersion(), a.Version())
		}
		if e.OccurredAt().IsZero() || e.OccurredAt().Location() != time.UTC {
			t.Errorf("%s: occurredAt = %v, want a UTC instant", e.EventName(), e.OccurredAt())
		}
	}
}

// A variant is bound to an exact revision and locale and is never re-pointed.
func TestVariantIsBoundToItsSourceRevision(t *testing.T) {
	h := newHarness(t)
	a := h.article
	rev := a.CurrentRevision()

	model, _ := domain.ModelProvenance("bedrock", "claude-x", "translate")
	v, err := domain.NewVariant(h.scope, a.Id(), rev.Number(), rev.ContentHash(), mustLocale(t, "tr"),
		mustHeadline(t, "Şarj koridoru açıldı"), mustBody(t, "Koridor dört ili kapsıyor."), model, h.tick())
	if err != nil {
		t.Fatalf("NewVariant: %v", err)
	}
	if v.SourceRevision() != rev.Number() || v.SourceContentHash() != rev.ContentHash() {
		t.Error("variant is not bound to its source")
	}
	if v.IsStaleFor(rev.Number(), rev.ContentHash()) {
		t.Error("variant reports stale against its own source")
	}

	prov, _ := domain.HumanProvenance(h.actor)
	if _, err := a.Revise(mustHeadline(t, "Moved on"), mustBody(t, "New body."), mustLocale(t, "en"), prov, a.Version(), h.tick()); err != nil {
		t.Fatalf("Revise: %v", err)
	}
	next := a.CurrentRevision()
	if !v.IsStaleFor(next.Number(), next.ContentHash()) {
		t.Error("variant did not go stale when the revision moved")
	}
}

func TestNewVariantRefusesAMismatchedSourceOrForeignScope(t *testing.T) {
	h := newHarness(t)
	a := h.article
	rev := a.CurrentRevision()
	model, _ := domain.ModelProvenance("bedrock", "claude-x", "translate")

	if _, err := domain.NewVariant(sk.DataScope{}, a.Id(), rev.Number(), rev.ContentHash(), mustLocale(t, "tr"),
		mustHeadline(t, "h"), mustBody(t, "b"), model, h.tick()); !errors.Is(err, domain.ErrInvalidScope) {
		t.Errorf("unscoped variant accepted: %v", err)
	}
	if _, err := domain.NewVariant(h.scope, a.Id(), domain.RevisionNumber{}, rev.ContentHash(), mustLocale(t, "tr"),
		mustHeadline(t, "h"), mustBody(t, "b"), model, h.tick()); !errors.Is(err, domain.ErrRevisionMismatch) {
		t.Errorf("variant without a source revision accepted: %v", err)
	}
}

func mustArticleId(t *testing.T) domain.ArticleId {
	t.Helper()
	id, err := domain.ParseArticleId(articleARaw)
	if err != nil {
		t.Fatalf("ParseArticleId: %v", err)
	}
	return id
}

func assertEvents(t *testing.T, events []domain.Event, want ...string) {
	t.Helper()
	if len(events) != len(want) {
		t.Fatalf("got %d events, want %d", len(events), len(want))
	}
	for i, name := range want {
		if events[i].EventName() != name {
			t.Errorf("event %d = %q, want %q", i, events[i].EventName(), name)
		}
	}
}
