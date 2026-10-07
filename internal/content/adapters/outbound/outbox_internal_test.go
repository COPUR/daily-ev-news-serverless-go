package outbound

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The attribute_not_exists condition on an outbox row is what refuses a
// second commit of one aggregate version, independently of META: here the
// row a Save would write already exists while META still says the version is
// free, as it would after a writer that committed the row and then lost its
// META update to a restore. The Save is refused and nothing moves.
func TestAnExistingOutboxRowRefusesTheCommitThatWouldRewriteIt(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := newTestRepo(t)
	ctx := context.Background()
	id, _ := domain.ParseArticleId("art_2m9q4x7k3b8vn5htgpr61z")
	actor, _ := domain.ParseActorId("editor-a")
	human, _ := domain.HumanProvenance(actor)
	headline, _ := domain.ParseHeadline("Headline")
	body, _ := domain.ParseBody("Body")
	locale, _ := domain.ParseLocale("en")
	article, events, err := domain.DraftArticle(p.A.Scope, id, headline, body, locale, human, p.Now)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(ctx, p.A.Scope, testFences, article, events); err != nil {
		t.Fatal(err)
	}
	expected := article.Version()
	submitted, err := article.SubmitForReview(actor, expected, p.Now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := ToOutboxRecords(p.A.Scope, repo.cell, testFences, article, expected, submitted)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %v, %v", rows, err)
	}
	repo.mu.Lock()
	repo.outbox[rows[0].PK][rows[0].SK] = rows[0]
	repo.mu.Unlock()
	before := repo.Rows()
	metaBefore := repo.metas[rows[0].PK]

	if err := repo.Save(ctx, p.A.Scope, testFences, article, expected, submitted); !errors.Is(err, application.ErrVersionConflict) {
		t.Fatalf("a commit over an existing outbox row = %v, want ErrVersionConflict", err)
	}
	if after := repo.Rows(); strings.Join(after, ";") != strings.Join(before, ";") {
		t.Errorf("a refused commit changed the rows")
	}
	if repo.metas[rows[0].PK].Version != metaBefore.Version {
		t.Error("a refused commit moved META")
	}
}
