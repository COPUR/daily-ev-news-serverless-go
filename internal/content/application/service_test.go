package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

const (
	coverRaw    = "mca_7k3b8vn5htgpr61z2m9q4x"
	idSeed      = "2m9q4x7k3b8vn5htgpr61z"
	sharedIdRaw = "art_" + idSeed
)

// --- test doubles for the ports ------------------------------------------------
//
// The doubles live here, in the application's own test package: a use-case test
// never reaches for an adapter, and an adapter is never a dependency of this
// layer.

type call struct {
	op    string
	scope sk.DataScope
}

type stubRepo struct {
	stored   map[string]*domain.Article
	events   map[string][]domain.Event
	claims   map[string]bool
	fences   []sk.Epochs
	calls    []call
	lastPage application.PageRequest
	loadErr  error
	saveErr  error
}

func newStubRepo() *stubRepo {
	return &stubRepo{stored: map[string]*domain.Article{}, events: map[string][]domain.Event{}, claims: map[string]bool{}}
}

// key is scope-leading on purpose: it is the same shape the real adapter builds,
// so a scope the service forgot to pass cannot address a stored article.
func key(scope sk.DataScope, id domain.ArticleId) string {
	return scope.String() + "|ARTICLE#" + id.String()
}

func (r *stubRepo) Load(_ context.Context, scope sk.DataScope, id domain.ArticleId) (*domain.Article, error) {
	r.calls = append(r.calls, call{"load", scope})
	if r.loadErr != nil {
		return nil, r.loadErr
	}
	a, ok := r.stored[key(scope, id)]
	if !ok {
		return nil, application.ErrNotFound
	}
	return a, nil
}

func (r *stubRepo) Create(_ context.Context, scope sk.DataScope, fences sk.Epochs, a *domain.Article, events []domain.Event) error {
	r.calls = append(r.calls, call{"create", scope})
	r.fences = append(r.fences, fences)
	k := key(scope, a.Id())
	if _, exists := r.stored[k]; exists {
		return application.ErrAlreadyExists
	}
	r.stored[k] = a
	r.events[k] = append(r.events[k], events...)
	return nil
}

// CreateWithClaim models the one transaction: the claim is checked first, and
// neither the claim nor the article is written unless both conditions hold.
func (r *stubRepo) CreateWithClaim(_ context.Context, scope sk.DataScope, fences sk.Epochs, claim application.InboxClaim, a *domain.Article, events []domain.Event) error {
	r.calls = append(r.calls, call{"create-with-claim", scope})
	r.fences = append(r.fences, fences)
	c := scope.String() + "|INBOX|" + string(claim.Consumer()) + "|" + claim.MessageId()
	if r.claims[c] {
		return application.ErrAlreadyConsumed
	}
	k := key(scope, a.Id())
	if _, exists := r.stored[k]; exists {
		return application.ErrAlreadyExists
	}
	r.claims[c] = true
	r.stored[k] = a
	r.events[k] = append(r.events[k], events...)
	return nil
}

func (r *stubRepo) Save(_ context.Context, scope sk.DataScope, fences sk.Epochs, a *domain.Article, expected domain.Version, events []domain.Event) error {
	r.calls = append(r.calls, call{"save", scope})
	r.fences = append(r.fences, fences)
	if r.saveErr != nil {
		return r.saveErr
	}
	k := key(scope, a.Id())
	if _, exists := r.stored[k]; !exists {
		return application.ErrNotFound
	}
	r.stored[k] = a
	r.events[k] = append(r.events[k], events...)
	return nil
}

func (r *stubRepo) ListByState(_ context.Context, scope sk.DataScope, state domain.EditorialState, page application.PageRequest) (application.SummaryPage, error) {
	r.calls = append(r.calls, call{"list", scope})
	r.lastPage = page
	out := application.SummaryPage{}
	for k, a := range r.stored {
		if k[:len(scope.String())] != scope.String() || a.State() != state {
			continue
		}
		rev := a.CurrentRevision()
		out.Items = append(out.Items, application.ArticleSummary{
			Id: a.Id(), Headline: rev.Headline(), Locale: rev.Locale(), State: a.State(),
			Version: a.Version(), CurrentRevision: rev.Number(), ContentHash: rev.ContentHash(),
		})
		if len(out.Items) == page.Limit {
			break
		}
	}
	return out, nil
}

type stubMedia struct {
	validated bool
	err       error
	askedWith []sk.DataScope
}

func (m *stubMedia) IsCoverAssetValidated(_ context.Context, scope sk.DataScope, _ domain.MediaCorrelationId) (bool, error) {
	m.askedWith = append(m.askedWith, scope)
	return m.validated, m.err
}

// --- harness -------------------------------------------------------------------

type fixture struct {
	t     *testing.T
	svc   *application.Service
	repo  *stubRepo
	media *stubMedia
	clock *sk.FixedClock
	pair  tenanttest.Pair
	ctx   context.Context
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	p := tenanttest.Paired(t)
	repo, media := newStubRepo(), &stubMedia{validated: true}
	clock := sk.NewFixedClock(p.Now)
	svc, err := application.NewService(repo, media, clock, sk.NewCountingIdGenerator(idSeed))
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return &fixture{t: t, svc: svc, repo: repo, media: media, clock: clock, pair: p, ctx: context.Background()}
}

func (f *fixture) draft(who tenanttest.Fixture, articleId string) application.ArticleResult {
	f.t.Helper()
	res, err := f.svc.Draft(f.ctx, who.Context, application.DraftCommand{
		ArticleId: articleId,
		Headline:  "Charging corridor opens",
		Body:      "The corridor spans four provinces.",
		Locale:    "en",
	})
	if err != nil {
		f.t.Fatalf("Draft for %s: %v", who.Name, err)
	}
	return res
}

// --- use-case behaviour ---------------------------------------------------------

func TestDraftStoresUnderTheAdmittedScope(t *testing.T) {
	f := newFixture(t)
	res := f.draft(f.pair.A, sharedIdRaw)

	if res.ArticleId != sharedIdRaw || res.State != "DRAFT" || res.Version != 1 || res.CurrentRevision != 1 {
		t.Fatalf("result = %+v", res)
	}
	if len(f.repo.calls) != 1 || f.repo.calls[0].op != "create" {
		t.Fatalf("calls = %+v", f.repo.calls)
	}
	if !f.repo.calls[0].scope.Equal(f.pair.A.Scope) {
		t.Errorf("create used scope %v, want tenant A", f.repo.calls[0].scope)
	}
}

func TestDraftMintsAnIdWhenTheCallerSuppliesNone(t *testing.T) {
	f := newFixture(t)
	res := f.draft(f.pair.A, "")
	if res.ArticleId != sharedIdRaw {
		t.Fatalf("minted id = %q, want %q", res.ArticleId, sharedIdRaw)
	}
}

// The aggregate and the events it produced reach storage in one call: there is
// no second write to fail, so intent and announcement cannot diverge.
func TestEventsAreCommittedWithTheAggregate(t *testing.T) {
	f := newFixture(t)
	res := f.draft(f.pair.A, sharedIdRaw)
	k := key(f.pair.A.Scope, mustArticleId(t, res.ArticleId))

	if names := eventNames(f.repo.events[k]); len(names) != 1 || names[0] != domain.EventArticleDrafted {
		t.Fatalf("events after draft = %v", names)
	}
	if _, err := f.svc.SubmitForReview(f.ctx, f.pair.A.Context, application.SubmitForReviewCommand{
		ArticleId: res.ArticleId, ExpectedVersion: res.Version,
	}); err != nil {
		t.Fatalf("SubmitForReview: %v", err)
	}
	names := eventNames(f.repo.events[k])
	if len(names) != 2 || names[1] != domain.EventArticleSubmittedForReview {
		t.Fatalf("events after submit = %v", names)
	}
}

func TestFullEditorialWorkflowThroughTheService(t *testing.T) {
	f := newFixture(t)
	a := f.pair.A
	res := f.draft(a, sharedIdRaw)

	res, err := f.svc.SubmitForReview(f.ctx, a.Context, application.SubmitForReviewCommand{
		ArticleId: res.ArticleId, ExpectedVersion: res.Version})
	if err != nil {
		t.Fatalf("SubmitForReview: %v", err)
	}
	res, err = f.svc.Approve(f.ctx, a.Context, application.ApproveCommand{
		ArticleId: res.ArticleId, ExpectedVersion: res.Version, Revision: res.CurrentRevision,
		ContentHash: res.ContentHash, CoverAsset: coverRaw})
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if res.State != "APPROVED" {
		t.Fatalf("state = %s", res.State)
	}
	res, err = f.svc.Publish(f.ctx, a.Context, application.PublishCommand{
		ArticleId: res.ArticleId, ExpectedVersion: res.Version, PublishAt: f.clock.Now().Add(time.Minute)})
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if res.State != "PUBLISHED" {
		t.Fatalf("state = %s", res.State)
	}

	view, err := f.svc.GetArticle(f.ctx, a.Context, "", res.ArticleId)
	if err != nil {
		t.Fatalf("GetArticle: %v", err)
	}
	if !view.Approved || !view.Published || view.CoverAsset != coverRaw || view.RevisionCount != 1 {
		t.Errorf("view = %+v", view)
	}
	if view.Headline != "Charging corridor opens" || view.Locale != "en" {
		t.Errorf("view content = %+v", view)
	}
}

func TestApproveAsksMediaInTheSameScopeAndRefusesAnUnvalidatedCover(t *testing.T) {
	f := newFixture(t)
	a := f.pair.A
	res := f.draft(a, sharedIdRaw)
	res, err := f.svc.SubmitForReview(f.ctx, a.Context, application.SubmitForReviewCommand{
		ArticleId: res.ArticleId, ExpectedVersion: res.Version})
	if err != nil {
		t.Fatalf("SubmitForReview: %v", err)
	}

	approve := application.ApproveCommand{
		ArticleId: res.ArticleId, ExpectedVersion: res.Version, Revision: res.CurrentRevision,
		ContentHash: res.ContentHash, CoverAsset: coverRaw}

	f.media.validated = false
	if _, err := f.svc.Approve(f.ctx, a.Context, approve); !errors.Is(err, application.ErrCoverNotValid) {
		t.Fatalf("err = %v, want ErrCoverNotValid", err)
	}
	if len(f.media.askedWith) != 1 || !f.media.askedWith[0].Equal(a.Scope) {
		t.Errorf("media was asked with %v, want tenant A's scope", f.media.askedWith)
	}

	f.media.err = errors.New("gateway down")
	if _, err := f.svc.Approve(f.ctx, a.Context, approve); !errors.Is(err, application.ErrMediaUnavailable) {
		t.Fatalf("err = %v, want ErrMediaUnavailable", err)
	}
}

func TestExpectedVersionIsCheckedBeforeTheAggregateIsTouched(t *testing.T) {
	f := newFixture(t)
	res := f.draft(f.pair.A, sharedIdRaw)

	_, err := f.svc.SubmitForReview(f.ctx, f.pair.A.Context, application.SubmitForReviewCommand{
		ArticleId: res.ArticleId, ExpectedVersion: res.Version + 1})
	if !errors.Is(err, application.ErrVersionConflict) {
		t.Fatalf("err = %v, want ErrVersionConflict", err)
	}
	view, err := f.svc.GetArticle(f.ctx, f.pair.A.Context, "", res.ArticleId)
	if err != nil {
		t.Fatalf("GetArticle: %v", err)
	}
	if view.State != "DRAFT" || view.Version != 1 {
		t.Errorf("a refused command changed the article: %+v", view.ArticleResult)
	}
}

func TestListingClampsTheCallersLimit(t *testing.T) {
	f := newFixture(t)
	f.draft(f.pair.A, sharedIdRaw)

	for _, limit := range []int{0, -5, application.MaxPageLimit + 500} {
		page, err := f.svc.ListByState(f.ctx, f.pair.A.Context, "", "DRAFT", application.PageRequest{Limit: limit})
		if err != nil {
			t.Fatalf("ListByState(%d): %v", limit, err)
		}
		if len(page.Items) != 1 {
			t.Errorf("limit %d returned %d items", limit, len(page.Items))
		}
	}
	if _, err := f.svc.ListByState(f.ctx, f.pair.A.Context, "", "LIVE", application.PageRequest{}); !errors.Is(err, application.ErrInvalidCommand) {
		t.Error("an unknown state was accepted")
	}
}

// The state index is walked one UTC day at a time, so every listing reaches
// the repository with a bounded window: by default the ListWindowDays days
// ending on the day the clock reads, and never a longer or inverted one.
func TestListingIsBoundedToAWindowOfDays(t *testing.T) {
	f := newFixture(t)
	f.draft(f.pair.A, sharedIdRaw)
	now := f.clock.Now()

	if _, err := f.svc.ListByState(f.ctx, f.pair.A.Context, "", "DRAFT", application.PageRequest{}); err != nil {
		t.Fatalf("ListByState: %v", err)
	}
	got := f.repo.lastPage
	if !got.Until.Equal(now) || !got.Since.Equal(now.AddDate(0, 0, -(application.ListWindowDays-1))) {
		t.Errorf("default window = %s..%s, want the %d days ending %s", got.Since, got.Until, application.ListWindowDays, now)
	}
	days, err := got.Days()
	if err != nil || len(days) != application.ListWindowDays {
		t.Errorf("default window walks %d days (%v), want %d", len(days), err, application.ListWindowDays)
	}

	refused := map[string]application.PageRequest{
		"too long": {Since: now.AddDate(0, 0, -application.ListWindowDays), Until: now},
		"inverted": {Since: now, Until: now.AddDate(0, 0, -1)},
	}
	for name, page := range refused {
		t.Run(name, func(t *testing.T) {
			calls := len(f.repo.calls)
			if _, err := f.svc.ListByState(f.ctx, f.pair.A.Context, "", "DRAFT", page); !errors.Is(err, application.ErrInvalidCommand) {
				t.Errorf("err = %v, want ErrInvalidCommand", err)
			}
			if len(f.repo.calls) != calls {
				t.Error("a refused window reached the repository")
			}
		})
	}
	if _, err := (application.PageRequest{}).Days(); !errors.Is(err, application.ErrInvalidCommand) {
		t.Errorf("an unset window = %v, want ErrInvalidCommand", err)
	}
}

func TestNewServiceRefusesAnIncompleteWiring(t *testing.T) {
	repo, media, clock, ids := newStubRepo(), &stubMedia{}, sk.NewFixedClock(time.Now()), sk.NewCountingIdGenerator(idSeed)
	cases := map[string]func() (*application.Service, error){
		"no repository": func() (*application.Service, error) { return application.NewService(nil, media, clock, ids) },
		"no media":      func() (*application.Service, error) { return application.NewService(repo, nil, clock, ids) },
		"no clock":      func() (*application.Service, error) { return application.NewService(repo, media, nil, ids) },
		"no ids":        func() (*application.Service, error) { return application.NewService(repo, media, clock, nil) },
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := build(); !errors.Is(err, application.ErrMisconfigured) {
				t.Errorf("err = %v, want ErrMisconfigured", err)
			}
		})
	}
}

func TestInvalidCommandsAreRefusedWithoutTouchingStorage(t *testing.T) {
	f := newFixture(t)
	a := f.pair.A

	cases := map[string]func() error{
		"bad article id": func() error {
			_, err := f.svc.Draft(f.ctx, a.Context, application.DraftCommand{ArticleId: "nope", Headline: "h", Body: "b", Locale: "en"})
			return err
		},
		"empty headline": func() error {
			_, err := f.svc.Draft(f.ctx, a.Context, application.DraftCommand{Headline: "", Body: "b", Locale: "en"})
			return err
		},
		"unsupported locale": func() error {
			_, err := f.svc.Draft(f.ctx, a.Context, application.DraftCommand{Headline: "h", Body: "b", Locale: "de"})
			return err
		},
		"partial model attribution": func() error {
			_, err := f.svc.Draft(f.ctx, a.Context, application.DraftCommand{Headline: "h", Body: "b", Locale: "en",
				Model: application.ModelAttribution{Provider: "bedrock"}})
			return err
		},
	}
	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			if err := run(); !errors.Is(err, application.ErrInvalidCommand) {
				t.Errorf("err = %v, want ErrInvalidCommand", err)
			}
		})
	}
	if len(f.repo.stored) != 0 {
		t.Errorf("an invalid command reached storage: %d articles", len(f.repo.stored))
	}
}

func TestProposeEnrichmentNeedsAModelAndNeverDecides(t *testing.T) {
	f := newFixture(t)
	a := f.pair.A
	res := f.draft(a, sharedIdRaw)

	if _, err := f.svc.ProposeEnrichment(f.ctx, a.Context, application.ProposeEnrichmentCommand{
		ArticleId: res.ArticleId, ExpectedVersion: res.Version, Proposal: "summary"}); !errors.Is(err, application.ErrInvalidCommand) {
		t.Errorf("an unattributed enrichment was accepted: %v", err)
	}
	out, err := f.svc.ProposeEnrichment(f.ctx, a.Context, application.ProposeEnrichmentCommand{
		ArticleId: res.ArticleId, ExpectedVersion: res.Version, Proposal: "summary",
		Model: application.ModelAttribution{Provider: "bedrock", Model: "claude-x", Mode: "summarise"}})
	if err != nil {
		t.Fatalf("ProposeEnrichment: %v", err)
	}
	if out.State != "DRAFT" {
		t.Errorf("an enrichment moved the state to %s", out.State)
	}
}

func TestIsNotFoundRecognisesTheNotFoundCondition(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.GetArticle(f.ctx, f.pair.A.Context, "", sharedIdRaw)
	if !application.IsNotFound(err) {
		t.Fatalf("err = %v, want a not-found condition", err)
	}
}

func eventNames(events []domain.Event) []string {
	out := make([]string, 0, len(events))
	for _, e := range events {
		out = append(out, e.EventName())
	}
	return out
}

func mustArticleId(t *testing.T, raw string) domain.ArticleId {
	t.Helper()
	id, err := domain.ParseArticleId(raw)
	if err != nil {
		t.Fatalf("ParseArticleId(%q): %v", raw, err)
	}
	return id
}
