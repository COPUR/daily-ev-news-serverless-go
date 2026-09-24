package outbound_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The data-level half of the release gate. Tenant A and tenant B use the same
// article id throughout, so nothing here can pass by accident of the data.

func TestTenantIsolationKeysAreTenantLeadingAndNeverCollide(t *testing.T) {
	p := tenanttest.Paired(t)
	id := mustArticleId(t, articleARaw)

	pkA, err := outbound.ArticlePartitionKey(p.A.Scope, id)
	if err != nil {
		t.Fatalf("ArticlePartitionKey: %v", err)
	}
	pkB, err := outbound.ArticlePartitionKey(p.B.Scope, id)
	if err != nil {
		t.Fatalf("ArticlePartitionKey: %v", err)
	}
	// The article id is the same for both tenants: that is the point. Only the
	// tenant segment separates the partitions, and it always does.
	if pkA == pkB {
		t.Fatal("two tenants share a partition")
	}
	for who, pk := range map[string]string{tenanttest.TenantARaw: pkA, tenanttest.TenantBRaw: pkB} {
		if want := "TENANT#" + who + "#ARTICLE#" + id.String(); pk != want {
			t.Errorf("partition key %q, want the per-aggregate form %q (ADR-0003 clause 2)", pk, want)
		}
	}
	if outbound.MetaSortKey() != "META" {
		t.Errorf("root sort key %q, want META", outbound.MetaSortKey())
	}

	idxA, err := outbound.StateIndexPartitionKey(p.A.Scope, domain.StateDraft)
	if err != nil {
		t.Fatalf("StateIndexPartitionKey: %v", err)
	}
	idxB, _ := outbound.StateIndexPartitionKey(p.B.Scope, domain.StateDraft)
	if idxA == idxB || !strings.HasPrefix(idxA, "TENANT#") {
		t.Errorf("state index is not tenant-leading: %q vs %q", idxA, idxB)
	}

	outA, err := outbound.OutboxPartitionKey(p.A.Scope)
	if err != nil {
		t.Fatalf("OutboxPartitionKey: %v", err)
	}
	outB, _ := outbound.OutboxPartitionKey(p.B.Scope)
	if outA == outB || !strings.HasPrefix(outA, "TENANT#") {
		t.Errorf("outbox is not tenant-leading: %q vs %q", outA, outB)
	}
}

// A key builder handed no scope must refuse, not improvise.
func TestTenantIsolationKeyBuildersRefuseAnUnusableScope(t *testing.T) {
	p := tenanttest.Paired(t)
	var unset sk.DataScope

	builders := map[string]func(sk.DataScope) (string, error){
		"article partition": func(s sk.DataScope) (string, error) {
			return outbound.ArticlePartitionKey(s, mustArticleId(t, articleARaw))
		},
		"state index":      func(s sk.DataScope) (string, error) { return outbound.StateIndexPartitionKey(s, domain.StateDraft) },
		"outbox partition": outbound.OutboxPartitionKey,
	}
	for name, build := range builders {
		t.Run(name+" unset", func(t *testing.T) {
			if _, err := build(unset); !errors.Is(err, outbound.ErrUnscoped) {
				t.Errorf("err = %v, want ErrUnscoped", err)
			}
		})
		// Editorial rows are tenant-owned; the platform scope has no partition
		// here, so it cannot be used as a master key.
		t.Run(name+" platform", func(t *testing.T) {
			if _, err := build(sk.PlatformScope()); err == nil {
				t.Error("the platform scope produced an editorial key")
			}
		})
	}
	_ = p
}

func TestTenantIsolationTheSameArticleIdIsStoredTwiceWithoutCollision(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := outbound.NewMemoryArticleRepository()
	ctx := context.Background()

	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		article, events, err := domain.DraftArticle(who.Scope, mustArticleId(t, articleARaw),
			mustHeadline(t, "Headline for "+who.Name), mustBody(t, "Body for "+who.Name),
			mustLocale(t, "en"), mustHumanProvenance(t, "editor-"+who.Name), p.Now)
		if err != nil {
			t.Fatalf("DraftArticle for %s: %v", who.Name, err)
		}
		if err := repo.Create(ctx, who.Scope, article, events); err != nil {
			t.Fatalf("Create for %s: %v", who.Name, err)
		}
	}

	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		got, err := repo.Load(ctx, who.Scope, mustArticleId(t, articleARaw))
		if err != nil {
			t.Fatalf("Load for %s: %v", who.Name, err)
		}
		if want := "Headline for " + who.Name; got.CurrentRevision().Headline().String() != want {
			t.Errorf("%s read %q, want %q", who.Name, got.CurrentRevision().Headline().String(), want)
		}
		if !got.Scope().Equal(who.Scope) {
			t.Errorf("%s loaded an article scoped to %v", who.Name, got.Scope())
		}
	}
}

func TestTenantIsolationLoadUnderAForeignScopeIsNotFound(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := outbound.NewMemoryArticleRepository()
	ctx := context.Background()

	article, events, err := domain.DraftArticle(p.A.Scope, mustArticleId(t, articleARaw),
		mustHeadline(t, "A's headline"), mustBody(t, "A's body"), mustLocale(t, "en"),
		mustHumanProvenance(t, "editor-a"), p.Now)
	if err != nil {
		t.Fatalf("DraftArticle: %v", err)
	}
	if err := repo.Create(ctx, p.A.Scope, article, events); err != nil {
		t.Fatalf("Create: %v", err)
	}

	if _, err := repo.Load(ctx, p.B.Scope, mustArticleId(t, articleARaw)); !errors.Is(err, application.ErrNotFound) {
		t.Errorf("tenant B loaded tenant A's row: %v", err)
	}
	var unset sk.DataScope
	if _, err := repo.Load(ctx, unset, mustArticleId(t, articleARaw)); !errors.Is(err, outbound.ErrUnscoped) {
		t.Errorf("a scope-less load = %v, want ErrUnscoped", err)
	}
}

// An aggregate belonging to one tenant cannot be written into another's
// partition, even if a use case asks for it.
func TestTenantIsolationWritingAForeignAggregateIsRefused(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := outbound.NewMemoryArticleRepository()
	ctx := context.Background()

	articleOfA, events, err := domain.DraftArticle(p.A.Scope, mustArticleId(t, articleARaw),
		mustHeadline(t, "A's headline"), mustBody(t, "A's body"), mustLocale(t, "en"),
		mustHumanProvenance(t, "editor-a"), p.Now)
	if err != nil {
		t.Fatalf("DraftArticle: %v", err)
	}

	if err := repo.Create(ctx, p.B.Scope, articleOfA, events); err == nil {
		t.Fatal("tenant A's article was created in tenant B's partition")
	}
	if _, err := outbound.ToArticleItems(p.B.Scope, articleOfA); err == nil {
		t.Fatal("mapping produced a row for the wrong scope")
	}
	if len(repo.Rows()) != 0 {
		t.Errorf("a refused write left %d rows behind", len(repo.Rows()))
	}
}

func TestTenantIsolationOutboxRowsStayInTheirScope(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := outbound.NewMemoryArticleRepository()
	ctx := context.Background()

	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		article, events, err := domain.DraftArticle(who.Scope, mustArticleId(t, articleARaw),
			mustHeadline(t, "Headline for "+who.Name), mustBody(t, "Body for "+who.Name),
			mustLocale(t, "en"), mustHumanProvenance(t, "editor-"+who.Name), p.Now)
		if err != nil {
			t.Fatalf("DraftArticle: %v", err)
		}
		if err := repo.Create(ctx, who.Scope, article, events); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}

	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		pending, err := repo.PendingOutbox(who.Scope)
		if err != nil {
			t.Fatalf("PendingOutbox for %s: %v", who.Name, err)
		}
		if len(pending) != 1 {
			t.Fatalf("%s has %d pending facts, want 1", who.Name, len(pending))
		}
		tenant, _ := who.Scope.TenantId()
		if pending[0].TenantId != tenant.String() {
			t.Errorf("%s read a fact belonging to %s", who.Name, pending[0].TenantId)
		}
	}
}

func TestTenantIsolationListingNeverCrossesScope(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := outbound.NewMemoryArticleRepository()
	ctx := context.Background()

	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		article, events, err := domain.DraftArticle(who.Scope, mustArticleId(t, articleARaw),
			mustHeadline(t, "Headline for "+who.Name), mustBody(t, "Body for "+who.Name),
			mustLocale(t, "en"), mustHumanProvenance(t, "editor-"+who.Name), p.Now)
		if err != nil {
			t.Fatalf("DraftArticle: %v", err)
		}
		if err := repo.Create(ctx, who.Scope, article, events); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}

	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		page, err := repo.ListByState(ctx, who.Scope, domain.StateDraft, application.PageRequest{Limit: 50})
		if err != nil {
			t.Fatalf("ListByState for %s: %v", who.Name, err)
		}
		if len(page.Items) != 1 {
			t.Fatalf("%s listed %d articles, want only its own", who.Name, len(page.Items))
		}
		if want := "Headline for " + who.Name; page.Items[0].Headline.String() != want {
			t.Errorf("%s listed %q", who.Name, page.Items[0].Headline.String())
		}
	}
}

func TestTenantIsolationMediaGatewayAnswersOnlyForTheScopeItIsAsked(t *testing.T) {
	p := tenanttest.Paired(t)
	gw := outbound.NewStaticMediaGateway()
	ctx := context.Background()
	cover := mustCover(t)

	if err := gw.Validate(p.A.Scope, cover); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	okA, err := gw.IsCoverAssetValidated(ctx, p.A.Scope, cover)
	if err != nil || !okA {
		t.Fatalf("A: %v, %v", okA, err)
	}
	okB, err := gw.IsCoverAssetValidated(ctx, p.B.Scope, cover)
	if err != nil {
		t.Fatalf("B: %v", err)
	}
	if okB {
		t.Fatal("tenant B's cover asset was validated by tenant A's record")
	}
	var unset sk.DataScope
	if _, err := gw.IsCoverAssetValidated(ctx, unset, cover); !errors.Is(err, outbound.ErrUnscoped) {
		t.Errorf("a scope-less media question = %v, want ErrUnscoped", err)
	}
}

// Whatever else changes, every row that reaches storage is addressed by a
// tenant-leading key.
func TestTenantIsolationEveryStoredRowKeyIsTenantLeading(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := outbound.NewMemoryArticleRepository()
	ctx := context.Background()

	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		article, events, err := domain.DraftArticle(who.Scope, mustArticleId(t, articleARaw),
			mustHeadline(t, "Headline for "+who.Name), mustBody(t, "Body for "+who.Name),
			mustLocale(t, "en"), mustHumanProvenance(t, "editor-"+who.Name), p.Now)
		if err != nil {
			t.Fatalf("DraftArticle: %v", err)
		}
		if err := repo.Create(ctx, who.Scope, article, events); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}

	rows := repo.Rows()
	if len(rows) != 6 { // per tenant: the root item, one revision item, one outbox fact
		t.Fatalf("stored %d rows, want 6: %v", len(rows), rows)
	}
	for _, row := range rows {
		if !strings.HasPrefix(row, "TENANT#") {
			t.Errorf("row %q is not addressed by a tenant-leading key", row)
		}
	}
}
