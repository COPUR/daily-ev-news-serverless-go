package outbound_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func seed(t *testing.T, repo *outbound.MemoryArticleRepository, scope sk.DataScope, at time.Time) *domain.Article {
	t.Helper()
	article, events, err := domain.DraftArticle(scope, mustArticleId(t, articleARaw),
		mustHeadline(t, "Charging corridor opens"), mustBody(t, "The corridor spans four provinces."),
		mustLocale(t, "en"), mustHumanProvenance(t, "editor-17"), at)
	if err != nil {
		t.Fatalf("DraftArticle: %v", err)
	}
	if err := repo.Create(context.Background(), scope, testFences, article, events); err != nil {
		t.Fatalf("Create: %v", err)
	}
	return article
}

func TestCreateRefusesADuplicateAndSaveRequiresTheStoredVersion(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := newRepo(t)
	ctx := context.Background()
	article := seed(t, repo, p.A.Scope, p.Now)

	if err := repo.Create(ctx, p.A.Scope, testFences, article, nil); !errors.Is(err, application.ErrAlreadyExists) {
		t.Errorf("duplicate Create = %v, want ErrAlreadyExists", err)
	}

	events, err := article.SubmitForReview(mustActor(t, "editor-17"), article.Version(), p.Now.Add(time.Minute))
	if err != nil {
		t.Fatalf("SubmitForReview: %v", err)
	}
	if err := repo.Save(ctx, p.A.Scope, testFences, article, 99, events); !errors.Is(err, application.ErrVersionConflict) {
		t.Errorf("Save with a stale version = %v, want ErrVersionConflict", err)
	}
	if err := repo.Save(ctx, p.A.Scope, testFences, article, 1, events); err != nil {
		t.Fatalf("Save: %v", err)
	}

	reloaded, err := repo.Load(ctx, p.A.Scope, article.Id())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if reloaded.State() != domain.StateUnderReview || reloaded.Version() != 2 {
		t.Errorf("reloaded %s v%d", reloaded.State(), reloaded.Version())
	}
}

func TestSaveOfAnUnknownArticleIsNotFound(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := newRepo(t)
	article, events, err := domain.DraftArticle(p.A.Scope, mustArticleId(t, articleARaw),
		mustHeadline(t, "h"), mustBody(t, "b"), mustLocale(t, "en"), mustHumanProvenance(t, "e"), p.Now)
	if err != nil {
		t.Fatalf("DraftArticle: %v", err)
	}
	if err := repo.Save(context.Background(), p.A.Scope, testFences, article, 1, events); !errors.Is(err, application.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

// The whole stack, wired the way cmd wires it: real repository, real gateway.
func TestServiceOverTheRealRepositoryRunsTheWorkflow(t *testing.T) {
	p := tenanttest.Paired(t)
	repo, gw := newRepo(t), outbound.NewStaticMediaGateway()
	if err := gw.Validate(p.A.Scope, mustCover(t)); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	clock := sk.NewFixedClock(p.Now)
	svc, err := application.NewService(repo, gw, clock, sk.NewCountingIdGenerator("2m9q4x7k3b8vn5htgpr61z"))
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	ctx := context.Background()

	res, err := svc.Draft(ctx, p.A.Context, application.DraftCommand{
		Headline: "Charging corridor opens", Body: "The corridor spans four provinces.",
		Locale: "en"})
	if err != nil {
		t.Fatalf("Draft: %v", err)
	}
	clock.Advance(time.Minute)
	res, err = svc.SubmitForReview(ctx, p.A.Context, application.SubmitForReviewCommand{
		ArticleId: res.ArticleId, ExpectedVersion: res.Version})
	if err != nil {
		t.Fatalf("SubmitForReview: %v", err)
	}
	clock.Advance(time.Minute)
	res, err = svc.Approve(ctx, p.A.Context, application.ApproveCommand{
		ArticleId: res.ArticleId, ExpectedVersion: res.Version, Revision: res.CurrentRevision,
		ContentHash: res.ContentHash, CoverAsset: coverRaw})
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	clock.Advance(time.Minute)
	res, err = svc.Publish(ctx, p.A.Context, application.PublishCommand{
		ArticleId: res.ArticleId, ExpectedVersion: res.Version, PublishAt: clock.Now()})
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if res.State != "PUBLISHED" {
		t.Fatalf("state = %s", res.State)
	}

	// Every committed event has a row in the article's partition, in version
	// order; the ones that cross the boundary are pending. A person typed
	// this article, so its drafting stays local (ADR-0026 decision 2).
	id := mustArticleId(t, res.ArticleId)
	rows, err := repo.OutboxOf(ctx, p.A.Scope, id)
	if err != nil {
		t.Fatalf("OutboxOf: %v", err)
	}
	want := []struct {
		name    string
		pending bool
	}{
		{domain.EventArticleDrafted, false},
		{domain.EventArticleSubmittedForReview, true},
		{domain.EventArticleRevisionApproved, true},
		{domain.EventArticlePublished, true},
	}
	if len(rows) != len(want) {
		t.Fatalf("outbox rows = %d, want %d", len(rows), len(want))
	}
	for i, w := range want {
		if rows[i].EventName != w.name || rows[i].Pending() != w.pending || (rows[i].Message != "") != w.pending {
			t.Errorf("row %d = %q pending=%v, want %q pending=%v", i, rows[i].EventName, rows[i].Pending(), w.name, w.pending)
		}
		if rows[i].AggregateVersion != uint64(i+1) || rows[i].Ordinal != 0 {
			t.Errorf("row %d is at version %d ordinal %d, want %d and 0", i, rows[i].AggregateVersion, rows[i].Ordinal, i+1)
		}
	}
	facts := allPending(t, repo, p.Now)
	if len(facts) != 3 {
		t.Fatalf("pending facts = %d, want 3", len(facts))
	}

	// Tenant B sees none of it.
	if _, err := svc.GetArticle(ctx, p.B.Context, "", res.ArticleId); !application.IsNotFound(err) {
		t.Errorf("tenant B read tenant A's published article: %v", err)
	}
	bRows, err := repo.OutboxOf(ctx, p.B.Scope, id)
	if err != nil {
		t.Fatalf("OutboxOf for B: %v", err)
	}
	if len(bRows) != 0 {
		t.Errorf("tenant B's partition holds %d outbox rows from tenant A's work", len(bRows))
	}
	for _, fact := range facts {
		if !fact.Tenant.Equal(p.A.Tenant) {
			t.Errorf("a pending fact of tenant A's work names %s", fact.Tenant)
		}
	}
}

func TestListingPagesWithinOneScope(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := newRepo(t)
	ctx := context.Background()
	at := p.Now

	ids := []string{"art_2m9q4x7k3b8vn5htgpr61z", "art_3m9q4x7k3b8vn5htgpr61z", "art_4m9q4x7k3b8vn5htgpr61z"}
	for i, raw := range ids {
		at = at.Add(time.Duration(i+1) * time.Minute)
		article, events, err := domain.DraftArticle(p.A.Scope, mustArticleId(t, raw),
			mustHeadline(t, "Headline "+raw), mustBody(t, "Body"), mustLocale(t, "en"),
			mustHumanProvenance(t, "editor-17"), at)
		if err != nil {
			t.Fatalf("DraftArticle: %v", err)
		}
		if err := repo.Create(ctx, p.A.Scope, testFences, article, events); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}

	first, err := repo.ListByState(ctx, p.A.Scope, domain.StateDraft, application.PageRequest{Limit: 2, Since: p.Now, Until: p.Now})
	if err != nil {
		t.Fatalf("ListByState: %v", err)
	}
	if len(first.Items) != 2 || first.NextCursor == "" {
		t.Fatalf("first page = %d items, cursor %q", len(first.Items), first.NextCursor)
	}
	second, err := repo.ListByState(ctx, p.A.Scope, domain.StateDraft, application.PageRequest{Limit: 2, Cursor: first.NextCursor, Since: p.Now, Until: p.Now})
	if err != nil {
		t.Fatalf("ListByState: %v", err)
	}
	if len(second.Items) != 1 || second.NextCursor != "" {
		t.Fatalf("second page = %d items, cursor %q", len(second.Items), second.NextCursor)
	}

	seen := map[string]bool{}
	for _, item := range append(first.Items, second.Items...) {
		if seen[item.Id.String()] {
			t.Errorf("%s appeared on both pages", item.Id)
		}
		seen[item.Id.String()] = true
	}
	if len(seen) != len(ids) {
		t.Errorf("paged through %d articles, want %d", len(seen), len(ids))
	}
}
