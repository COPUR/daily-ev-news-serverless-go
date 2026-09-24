package outbound_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// These are the fixtures data key plan slice DKP-02 names. The item budget is
// enforced by internal/platform/memtable, so a layout that let an item grow
// past 256 KiB would fail here, as it would on DynamoDB (DKB-03).

// TestAnArticleAtMaximumSizeStaysEditable is the defect DKB-03 found: with every
// revision inside one item, the third maximum-size revision made the article
// unwritable. As child items, each revision is its own item under the budget.
func TestAnArticleAtMaximumSizeStaysEditable(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := outbound.NewMemoryArticleRepository()
	ctx := context.Background()

	// Every bounded field at its bound. A four-byte rune makes the headline's
	// 200 runes 800 bytes, the most a headline can cost.
	headline := mustHeadline(t, strings.Repeat("\U0001D538", domain.MaxHeadlineRunes))
	body := func(fill string) domain.Body {
		return mustBody(t, strings.Repeat(fill, domain.MaxBodyBytes))
	}
	model, err := domain.ModelProvenance(strings.Repeat("p", domain.MaxModelFieldBytes),
		strings.Repeat("m", domain.MaxModelFieldBytes), strings.Repeat("o", domain.MaxModelFieldBytes))
	if err != nil {
		t.Fatalf("ModelProvenance: %v", err)
	}

	article, events, err := domain.DraftArticle(p.A.Scope, mustArticleId(t, articleARaw),
		headline, body("a"), mustLocale(t, "en"), model, p.Now)
	if err != nil {
		t.Fatalf("DraftArticle: %v", err)
	}
	if err := repo.Create(ctx, p.A.Scope, article, events); err != nil {
		t.Fatalf("Create at maximum size: %v", err)
	}
	for i, fill := range []string{"b", "c", "d"} {
		expected := article.Version()
		events, err := article.Revise(headline, body(fill), mustLocale(t, "en"), model, expected, p.Now.Add(time.Duration(i+1)*time.Minute))
		if err != nil {
			t.Fatalf("Revise %d: %v", i+2, err)
		}
		if err := repo.Save(ctx, p.A.Scope, article, expected, events); err != nil {
			t.Fatalf("Save of maximum-size revision %d: %v", i+2, err)
		}
	}

	reloaded, err := repo.Load(ctx, p.A.Scope, article.Id())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if n := len(reloaded.Revisions()); n != 4 {
		t.Fatalf("reloaded %d revisions, want 4", n)
	}
	if got := reloaded.CurrentRevision().Body().String(); got != strings.Repeat("d", domain.MaxBodyBytes) {
		t.Fatal("the newest revision's body did not survive storage")
	}
}

// TestSaveWritesOnlyTheNewRevision: revision items are append-only, so a save
// that re-wrote an existing one would fail its attribute_not_exists condition.
func TestSaveWritesOnlyTheNewRevision(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := outbound.NewMemoryArticleRepository()
	ctx := context.Background()
	article := seed(t, repo, p.A.Scope, p.Now)
	before := len(repo.Rows())

	expected := article.Version()
	events, err := article.Revise(mustHeadline(t, "Corridor opens early"), mustBody(t, "A week early."),
		mustLocale(t, "en"), mustHumanProvenance(t, "editor-17"), expected, p.Now.Add(time.Minute))
	if err != nil {
		t.Fatalf("Revise: %v", err)
	}
	if err := repo.Save(ctx, p.A.Scope, article, expected, events); err != nil {
		t.Fatalf("Save: %v", err)
	}
	// One new revision item plus one outbox fact; the root item is rewritten.
	if got := len(repo.Rows()) - before; got != 2 {
		t.Fatalf("a revision added %d rows, want 2: %v", got, repo.Rows())
	}
}

// TestAStaleSaveNeverLands covers both halves of the version check: the one
// read before the write, and the condition on the write itself.
func TestAStaleSaveNeverLands(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := outbound.NewMemoryArticleRepository()
	ctx := context.Background()
	seed(t, repo, p.A.Scope, p.Now)

	first, err := repo.Load(ctx, p.A.Scope, mustArticleId(t, articleARaw))
	if err != nil {
		t.Fatal(err)
	}
	second, err := repo.Load(ctx, p.A.Scope, mustArticleId(t, articleARaw))
	if err != nil {
		t.Fatal(err)
	}
	for i, a := range []*domain.Article{first, second} {
		expected := a.Version()
		events, err := a.SubmitForReview(mustActor(t, "editor-17"), expected, p.Now.Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		err = repo.Save(ctx, p.A.Scope, a, expected, events)
		if i == 0 && err != nil {
			t.Fatalf("the first save failed: %v", err)
		}
		if i == 1 && !errors.Is(err, application.ErrVersionConflict) {
			t.Fatalf("the second save of the same version = %v, want ErrVersionConflict", err)
		}
	}
}

// TestListingPagesAcrossASubSecondBoundary is the defect DKB-06 found: with
// RFC3339Nano in the index key, "...:00Z" sorted after "...:00.5Z", so a page
// boundary between them skipped or repeated a row.
func TestListingPagesAcrossASubSecondBoundary(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := outbound.NewMemoryArticleRepository()
	ctx := context.Background()
	whole := time.Date(2026, 9, 24, 12, 0, 0, 0, time.UTC)
	times := map[string]time.Time{
		"art_2m9q4x7k3b8vn5htgpr61z": whole,
		"art_3m9q4x7k3b8vn5htgpr61z": whole.Add(500 * time.Millisecond),
		"art_4m9q4x7k3b8vn5htgpr61z": whole.Add(time.Second),
	}
	for raw, at := range times {
		article, events, err := domain.DraftArticle(p.A.Scope, mustArticleId(t, raw),
			mustHeadline(t, "Headline "+raw), mustBody(t, "Body"), mustLocale(t, "en"),
			mustHumanProvenance(t, "editor-17"), at)
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.Create(ctx, p.A.Scope, article, events); err != nil {
			t.Fatal(err)
		}
	}

	var order []string
	page := application.PageRequest{Limit: 1}
	for i := 0; ; i++ {
		if i > 5 {
			t.Fatal("paging did not terminate")
		}
		got, err := repo.ListByState(ctx, p.A.Scope, domain.StateDraft, page)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range got.Items {
			order = append(order, item.Id.String())
		}
		if got.NextCursor == "" {
			break
		}
		page.Cursor = got.NextCursor
	}
	want := "art_2m9q4x7k3b8vn5htgpr61z,art_3m9q4x7k3b8vn5htgpr61z,art_4m9q4x7k3b8vn5htgpr61z"
	if got := strings.Join(order, ","); got != want {
		t.Fatalf("paged in the order %s, want time order %s", got, want)
	}
}

func TestListingRefusesACursorItDidNotIssue(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := outbound.NewMemoryArticleRepository()
	_, err := repo.ListByState(context.Background(), p.A.Scope, domain.StateDraft, application.PageRequest{Limit: 1, Cursor: "not base64!"})
	if !errors.Is(err, application.ErrInvalidCommand) {
		t.Fatalf("got %v; want ErrInvalidCommand", err)
	}
}

// TestTenantIsolationListingAndRevisionsStayInTheirScope: the paired tenants
// share an article id, and neither's listing or load ever returns the other's.
func TestTenantIsolationListingAndRevisionsStayInTheirScope(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := outbound.NewMemoryArticleRepository()
	ctx := context.Background()
	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		article, events, err := domain.DraftArticle(who.Scope, mustArticleId(t, articleARaw),
			mustHeadline(t, "Headline of "+who.Name), mustBody(t, "Body of "+who.Name),
			mustLocale(t, "en"), mustHumanProvenance(t, "editor-"+who.Name), p.Now)
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.Create(ctx, who.Scope, article, events); err != nil {
			t.Fatal(err)
		}
	}
	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		page, err := repo.ListByState(ctx, who.Scope, domain.StateDraft, application.PageRequest{Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Items) != 1 || page.Items[0].Headline.String() != "Headline of "+who.Name {
			t.Fatalf("%s listed %+v; want only its own article", who.Name, page.Items)
		}
		loaded, err := repo.Load(ctx, who.Scope, mustArticleId(t, articleARaw))
		if err != nil {
			t.Fatal(err)
		}
		if got := loaded.CurrentRevision().Body().String(); got != "Body of "+who.Name {
			t.Fatalf("%s loaded the revision %q", who.Name, got)
		}
	}
	if _, err := repo.ListByState(ctx, p.Platform.Scope, domain.StateDraft, application.PageRequest{Limit: 10}); err == nil {
		t.Fatal("the platform scope listed editorial articles")
	}
}
