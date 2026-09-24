package outbound_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// sizeFixtureRevisions is the revision count of the maximum-size fixture. The
// item budget binds per item, so the count proves that META does not grow with
// history and that no item carries more than one body; fifty is enough to show
// both and to exceed the old single-item layout 38 times over.
const sizeFixtureRevisions = 50

// maxSizeArticle builds and stores a Tenant A article at every domain bound:
// a 200,000-byte body in every revision, a 200-rune headline of 4-byte runes,
// 200-byte actors, and model provenance at 64/128/64 bytes on every other
// revision; then approves and publishes it.
func maxSizeArticle(t *testing.T, repo *outbound.MemoryArticleRepository, scope sk.DataScope, at time.Time) (*domain.Article, []int) {
	t.Helper()
	ctx := context.Background()
	headline := mustHeadline(t, strings.Repeat("\U0001D538", domain.MaxHeadlineRunes))
	if len(headline.String()) != 4*domain.MaxHeadlineRunes {
		t.Fatalf("headline is %d bytes, want %d", len(headline.String()), 4*domain.MaxHeadlineRunes)
	}
	actor := mustActor(t, strings.Repeat("a", domain.MaxActorIdBytes))
	human, err := domain.HumanProvenance(actor)
	if err != nil {
		t.Fatalf("HumanProvenance: %v", err)
	}
	model, err := domain.ModelProvenance(strings.Repeat("p", domain.MaxModelProviderBytes),
		strings.Repeat("m", domain.MaxModelNameBytes), strings.Repeat("d", domain.MaxModelModeBytes))
	if err != nil {
		t.Fatalf("ModelProvenance: %v", err)
	}
	body := func(i int) domain.Body {
		prefix := fmt.Sprintf("%04d ", i)
		return mustBody(t, prefix+strings.Repeat("x", domain.MaxBodyBytes-len(prefix)))
	}
	metaSizes := make([]int, 0, sizeFixtureRevisions)
	measureMeta := func(a *domain.Article) {
		items, err := outbound.ToArticleItems(scope, a)
		if err != nil {
			t.Fatalf("ToArticleItems: %v", err)
		}
		metaSizes = append(metaSizes, outbound.ItemBytes(items.Meta))
	}

	article, events, err := domain.DraftArticle(scope, mustArticleId(t, articleARaw), headline, body(1),
		mustLocale(t, "en"), model, at)
	if err != nil {
		t.Fatalf("DraftArticle: %v", err)
	}
	if err := repo.Create(ctx, scope, testFences, article, events); err != nil {
		t.Fatalf("Create at the maximum size: %v", err)
	}
	measureMeta(article)
	for i := 2; i <= sizeFixtureRevisions; i++ {
		provenance := human
		if i%2 == 1 {
			provenance = model
		}
		expected := article.Version()
		at = at.Add(time.Second)
		events, err := article.Revise(headline, body(i), mustLocale(t, "tr"), provenance, expected, at)
		if err != nil {
			t.Fatalf("Revise %d: %v", i, err)
		}
		if err := repo.Save(ctx, scope, testFences, article, expected, events); err != nil {
			t.Fatalf("Save of revision %d at the maximum size: %v", i, err)
		}
		measureMeta(article)
	}
	steps := []func(domain.Version, time.Time) ([]domain.Event, error){
		func(v domain.Version, now time.Time) ([]domain.Event, error) {
			return article.SubmitForReview(actor, v, now)
		},
		func(v domain.Version, now time.Time) ([]domain.Event, error) {
			rev := article.CurrentRevision()
			return article.Approve(actor, rev.Number(), rev.ContentHash(), mustCover(t), v, now)
		},
		func(v domain.Version, now time.Time) ([]domain.Event, error) {
			return article.Publish(actor, now, v, now)
		},
	}
	for _, step := range steps {
		expected := article.Version()
		at = at.Add(time.Second)
		events, err := step(expected, at)
		if err != nil {
			t.Fatalf("editorial step: %v", err)
		}
		if err := repo.Save(ctx, scope, testFences, article, expected, events); err != nil {
			t.Fatalf("Save at the maximum size: %v", err)
		}
	}
	return article, metaSizes
}

// NFR-CAP-001 and ADR-0003 clauses 11.1 and 11.2: every item of an article at
// every domain bound stays within the 262,144-byte item budget, measured two
// ways, and META does not grow with history.
func TestMaximumSizeArticleItemsStayWithinTheItemBudget(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := newRepo(t)
	article, metaSizes := maxSizeArticle(t, repo, p.A.Scope, p.Now)

	items, err := outbound.ToArticleItems(p.A.Scope, article)
	if err != nil {
		t.Fatalf("ToArticleItems: %v", err)
	}
	if len(items.Revisions) != sizeFixtureRevisions {
		t.Fatalf("mapped %d revisions, want %d", len(items.Revisions), sizeFixtureRevisions)
	}
	measure := func(name string, record any) (int, int) {
		attribute := outbound.ItemBytes(record)
		encoded, err := json.Marshal(record)
		if err != nil {
			t.Fatalf("marshal %s: %v", name, err)
		}
		if attribute > outbound.MaxItemBytes || len(encoded) > outbound.MaxItemBytes {
			t.Errorf("%s is %d attribute bytes, %d JSON bytes; the budget is %d", name, attribute, len(encoded), outbound.MaxItemBytes)
		}
		return attribute, len(encoded)
	}
	metaAttr, metaJSON := measure("META", items.Meta)
	largestAttr, largestJSON, largestAt := 0, 0, 0
	for _, rev := range items.Revisions {
		attr, js := measure(rev.SK, rev)
		if attr > largestAttr {
			largestAttr, largestJSON, largestAt = attr, js, int(rev.Number)
		}
	}
	t.Logf("%d revisions; largest REV item (revision %d, model provenance) %d attribute bytes, %d JSON bytes; META %d attribute bytes, %d JSON bytes; budget %d",
		sizeFixtureRevisions, largestAt, largestAttr, largestJSON, metaAttr, metaJSON, outbound.MaxItemBytes)
	if largestAttr < domain.MaxBodyBytes {
		t.Errorf("the largest revision item is %d bytes, below its own body; the fixture is not at the maximum", largestAttr)
	}

	// META is a summary: its size after the fiftieth revision differs from its
	// size after the first only by the width of two counters.
	first, last := metaSizes[0], metaSizes[len(metaSizes)-1]
	if last-first > 8 || last < first {
		t.Errorf("META grew from %d to %d bytes over %d revisions", first, last, sizeFixtureRevisions)
	}

	// The stored article is the one that was built, and it reloads.
	rows := repo.Rows()
	pk, _ := outbound.ArticlePartitionKey(p.A.Scope, article.Id())
	count := 0
	for _, row := range rows {
		// The outbox rows share the partition (DKP-10) and are measured by
		// their own fixture.
		if strings.HasPrefix(row, pk.String()+" ") && !strings.Contains(row, " | OUTBOX#") {
			count++
		}
	}
	if count != sizeFixtureRevisions+1 {
		t.Errorf("stored %d article items, want META plus %d revisions", count, sizeFixtureRevisions)
	}
	reloaded, err := repo.Load(context.Background(), p.A.Scope, article.Id())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if reloaded.State() != domain.StatePublished || len(reloaded.Revisions()) != sizeFixtureRevisions {
		t.Errorf("reloaded %s with %d revisions", reloaded.State(), len(reloaded.Revisions()))
	}
}

// The same maximum article is refused in the platform scope, and Tenant B
// sees none of the Tenant A items it produced.
func TestTenantIsolationMaximumSizeArticleStaysInItsScope(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := newRepo(t)
	article, _ := maxSizeArticle(t, repo, p.A.Scope, p.Now)

	if _, err := repo.Load(context.Background(), p.B.Scope, article.Id()); err == nil {
		t.Error("tenant B loaded the maximum-size article of tenant A")
	}
	if _, err := repo.Load(context.Background(), sk.PlatformScope(), article.Id()); err == nil {
		t.Error("the platform scope loaded a tenant article")
	}
	if _, _, err := domain.DraftArticle(sk.PlatformScope(), article.Id(), article.CurrentRevision().Headline(),
		article.CurrentRevision().Body(), article.CurrentRevision().Locale(), article.CurrentRevision().Provenance(), p.Now); err == nil {
		t.Error("an article was drafted in the platform scope")
	}
	tenantB, _ := p.B.Scope.TenantId()
	for _, row := range repo.Rows() {
		if strings.Contains(row, tenantB.String()) {
			t.Errorf("a tenant A write produced a tenant B row %q", row)
		}
	}
}
