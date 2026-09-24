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
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The article partition, its META and REV children, and the day-bucketed
// state index (data key design slice DKP-02: DKB-03 and DKB-06).

func firstStateBucket(t *testing.T) keygrammar.FixedBucket {
	t.Helper()
	buckets, err := outbound.StateIndexBuckets()
	if err != nil || len(buckets) == 0 {
		t.Fatalf("StateIndexBuckets: %v", err)
	}
	return buckets[0]
}

// draftAndRevise creates an article with two revisions in one scope.
func draftAndRevise(t *testing.T, repo *outbound.MemoryArticleRepository, who tenanttest.Fixture, at time.Time) *domain.Article {
	t.Helper()
	ctx := context.Background()
	article, events, err := domain.DraftArticle(who.Scope, mustArticleId(t, articleARaw),
		mustHeadline(t, "First headline for "+who.Name), mustBody(t, "First body for "+who.Name),
		mustLocale(t, "en"), mustHumanProvenance(t, "editor-"+who.Name), at)
	if err != nil {
		t.Fatalf("DraftArticle: %v", err)
	}
	if err := repo.Create(ctx, who.Scope, testFences, article, events); err != nil {
		t.Fatalf("Create: %v", err)
	}
	expected := article.Version()
	events, err = article.Revise(mustHeadline(t, "Second headline for "+who.Name), mustBody(t, "Second body for "+who.Name),
		mustLocale(t, "en"), mustHumanProvenance(t, "editor-"+who.Name), expected, at.Add(time.Second))
	if err != nil {
		t.Fatalf("Revise: %v", err)
	}
	if err := repo.Save(ctx, who.Scope, testFences, article, expected, events); err != nil {
		t.Fatalf("Save: %v", err)
	}
	return article
}

// Tenant B cannot read the revision of Tenant A by the identical article id
// and revision number, before or after Tenant B holds an article with that id.
func TestTenantIsolationTenantBCannotLoadTenantARevisionByIdenticalId(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := newRepo(t)
	ctx := context.Background()
	id := mustArticleId(t, articleARaw)
	draftAndRevise(t, repo, p.A, p.Now)

	for _, number := range []uint64{1, 2} {
		n, _ := domain.ParseRevisionNumber(number)
		if _, err := repo.LoadRevision(ctx, p.B.Scope, id, n); !errors.Is(err, application.ErrNotFound) {
			t.Errorf("tenant B loaded revision %d of tenant A: %v", number, err)
		}
		got, err := repo.LoadRevision(ctx, p.A.Scope, id, n)
		if err != nil {
			t.Fatalf("tenant A LoadRevision(%d): %v", number, err)
		}
		if !strings.HasSuffix(got.Headline().String(), "for "+p.A.Name) {
			t.Errorf("tenant A read %q", got.Headline())
		}
	}
	if _, err := repo.Load(ctx, p.B.Scope, id); !errors.Is(err, application.ErrNotFound) {
		t.Errorf("tenant B loaded the article of tenant A: %v", err)
	}

	// Tenant B now drafts the same id. It reads its own first revision, and
	// the second revision of A is still not there for it.
	article, events, err := domain.DraftArticle(p.B.Scope, id, mustHeadline(t, "Only headline for B"),
		mustBody(t, "Only body for B"), mustLocale(t, "en"), mustHumanProvenance(t, "editor-B"), p.Now)
	if err != nil {
		t.Fatalf("DraftArticle: %v", err)
	}
	if err := repo.Create(ctx, p.B.Scope, testFences, article, events); err != nil {
		t.Fatalf("Create for B: %v", err)
	}
	got, err := repo.LoadRevision(ctx, p.B.Scope, id, domain.FirstRevision())
	if err != nil {
		t.Fatalf("tenant B LoadRevision: %v", err)
	}
	if got.Headline().String() != "Only headline for B" {
		t.Errorf("tenant B read %q through its own key", got.Headline())
	}
	second, _ := domain.ParseRevisionNumber(2)
	if _, err := repo.LoadRevision(ctx, p.B.Scope, id, second); !errors.Is(err, application.ErrNotFound) {
		t.Errorf("tenant B reached the second revision of tenant A: %v", err)
	}
	loaded, err := repo.Load(ctx, p.B.Scope, id)
	if err != nil {
		t.Fatalf("Load for B: %v", err)
	}
	if len(loaded.Revisions()) != 1 {
		t.Errorf("tenant B loaded %d revisions, want its own one", len(loaded.Revisions()))
	}
}

// A listing reads index entries only: no META, and above all no revision.
// A command reload reads META and the REV children of that one article.
func TestTenantIsolationListingReadsNoRevisionItem(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := newRepo(t)
	ctx := context.Background()
	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		draftAndRevise(t, repo, who, p.Now)
	}

	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		repo.ResetReads()
		page, err := repo.ListByState(ctx, who.Scope, domain.StateDraft, application.PageRequest{Limit: 10, Since: p.Now, Until: p.Now})
		if err != nil {
			t.Fatalf("ListByState for %s: %v", who.Name, err)
		}
		if len(page.Items) != 1 || page.Items[0].Headline.String() != "Second headline for "+who.Name {
			t.Fatalf("%s listed %+v", who.Name, page.Items)
		}
		reads := repo.Reads()
		if len(reads) == 0 {
			t.Fatal("the listing recorded no read; the access log is not wired")
		}
		tenant, _ := who.Scope.TenantId()
		for _, read := range reads {
			if !read.Index {
				t.Errorf("%s listing read a base item: %s", who.Name, read)
			}
			if strings.Contains(read.SK, "REV#") || strings.Contains(read.PK, "REV#") {
				t.Errorf("%s listing read a revision: %s", who.Name, read)
			}
			if !strings.HasPrefix(read.PK, "TENANT#"+tenant.String()+"#") {
				t.Errorf("%s listing read an entry of another scope: %s", who.Name, read)
			}
		}

		repo.ResetReads()
		if _, err := repo.Load(ctx, who.Scope, mustArticleId(t, articleARaw)); err != nil {
			t.Fatalf("Load for %s: %v", who.Name, err)
		}
		pk, _ := outbound.ArticlePartitionKey(who.Scope, mustArticleId(t, articleARaw))
		want := []string{
			"table " + pk.String() + " | META",
			"table " + pk.String() + " | REV#00000000000000000001",
			"table " + pk.String() + " | REV#00000000000000000002",
		}
		got := repo.Reads()
		if len(got) != len(want) {
			t.Fatalf("%s reload read %v, want %v", who.Name, got, want)
		}
		for i := range want {
			if got[i].String() != want[i] {
				t.Errorf("%s reload read %d = %q, want %q", who.Name, i, got[i], want[i])
			}
		}
	}
}

// Save writes META and one new REV child, conditional on the stored version
// and on the child being new; the other children are left as they were.
func TestSaveWritesOneRevisionChildPerRevisedEvent(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := newRepo(t)
	ctx := context.Background()
	article := draftAndRevise(t, repo, p.A, p.Now)
	pk, _ := outbound.ArticlePartitionKey(p.A.Scope, article.Id())

	want := []string{
		pk.String() + " | META",
		pk.String() + " | REV#00000000000000000001",
		pk.String() + " | REV#00000000000000000002",
	}
	var got []string
	for _, row := range repo.Rows() {
		// The outbox rows share the partition (DKP-10); this test is about
		// META and the revision children.
		if strings.HasPrefix(row, pk.String()+" ") && !strings.Contains(row, " | OUTBOX#") {
			got = append(got, row)
		}
	}
	if strings.Join(got, ";") != strings.Join(want, ";") {
		t.Errorf("article items = %v, want %v", got, want)
	}

	// A revision the events do not announce cannot be written: a table
	// adapter would not know which child to put.
	expected := article.Version()
	if _, err := article.Revise(mustHeadline(t, "Third"), mustBody(t, "Third body"), mustLocale(t, "en"),
		mustHumanProvenance(t, "editor-A"), expected, p.Now.Add(time.Minute)); err != nil {
		t.Fatalf("Revise: %v", err)
	}
	before := len(repo.Rows())
	if err := repo.Save(ctx, p.A.Scope, testFences, article, expected, nil); !errors.Is(err, outbound.ErrIncompleteChange) {
		t.Errorf("a revision without its event = %v, want ErrIncompleteChange", err)
	}
	if after := len(repo.Rows()); after != before {
		t.Errorf("a refused save changed the row count from %d to %d", before, after)
	}
}

// Every write is held to the NFR-CAP-001 transaction budget, and a refused
// write leaves nothing behind.
func TestWritesAreHeldToTheTransactionBudget(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := newRepo(t)
	article, events, err := domain.DraftArticle(p.A.Scope, mustArticleId(t, articleARaw),
		mustHeadline(t, "h"), mustBody(t, "b"), mustLocale(t, "en"), mustHumanProvenance(t, "e"), p.Now)
	if err != nil {
		t.Fatalf("DraftArticle: %v", err)
	}
	many := make([]domain.Event, 0, outbound.MaxTransactionItems)
	for range outbound.MaxTransactionItems {
		many = append(many, events[0])
	}
	// META, one revision and fifty outbox rows is fifty-two actions.
	if err := repo.Create(context.Background(), p.A.Scope, testFences, article, many); !errors.Is(err, outbound.ErrOverBudget) {
		t.Fatalf("an over-budget transaction = %v, want ErrOverBudget", err)
	}
	if rows := repo.Rows(); len(rows) != 0 {
		t.Errorf("a refused transaction left %v", rows)
	}
}
