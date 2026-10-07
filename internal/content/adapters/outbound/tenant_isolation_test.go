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
	bucket := firstStateBucket(t)

	pkA, err := outbound.ArticlePartitionKey(p.A.Scope, id)
	if err != nil {
		t.Fatalf("ArticlePartitionKey: %v", err)
	}
	pkB, err := outbound.ArticlePartitionKey(p.B.Scope, id)
	if err != nil {
		t.Fatalf("ArticlePartitionKey: %v", err)
	}
	if pkA.String() == pkB.String() {
		t.Fatal("two tenants share an article partition for the same article id")
	}
	// The partition is the article, never the tenant (ADR-0003 clause 2).
	if want := "TENANT#" + tenanttest.TenantARaw + "#ARTICLE#" + articleARaw; pkA.String() != want {
		t.Errorf("article partition = %q, want %q", pkA, want)
	}
	if want := "TENANT#" + tenanttest.TenantBRaw + "#ARTICLE#" + articleARaw; pkB.String() != want {
		t.Errorf("article partition = %q, want %q", pkB, want)
	}

	// The sort keys are the same for both tenants: that is the point. Only the
	// partition separates them, and it always does.
	if got := outbound.MetaSortKey().String(); got != "META" {
		t.Errorf("META sort key = %q", got)
	}
	rev, err := outbound.RevisionSortKey(domain.FirstRevision())
	if err != nil {
		t.Fatalf("RevisionSortKey: %v", err)
	}
	if rev.String() != "REV#00000000000000000001" {
		t.Errorf("revision sort key = %q", rev)
	}
	if _, err := outbound.RevisionSortKey(domain.RevisionNumber{}); err == nil {
		t.Error("a revision key was rendered for revision zero")
	}

	idxA, err := outbound.StateIndexPartitionKey(p.A.Scope, domain.StateDraft, p.Now, bucket)
	if err != nil {
		t.Fatalf("StateIndexPartitionKey: %v", err)
	}
	idxB, err := outbound.StateIndexPartitionKey(p.B.Scope, domain.StateDraft, p.Now, bucket)
	if err != nil {
		t.Fatalf("StateIndexPartitionKey: %v", err)
	}
	if idxA.String() == idxB.String() {
		t.Errorf("state index is shared across tenants: %q", idxA)
	}
	if want := "TENANT#" + tenanttest.TenantARaw + "#STATE#DRAFT#2026-09-12#000"; idxA.String() != want {
		t.Errorf("state index partition = %q, want %q", idxA, want)
	}
	sortA, err := outbound.StateIndexSortKey(p.Now, id)
	if err != nil {
		t.Fatalf("StateIndexSortKey: %v", err)
	}
	if want := "UPDATED#2026-09-12T08:00:30.000000000Z#ARTICLE#" + articleARaw; sortA.String() != want {
		t.Errorf("state index sort key = %q, want %q", sortA, want)
	}

	// The outbox lives in the article partition (ADR-0003 clause 11.5): its
	// sort key is the same for both tenants and its partition is not.
	out, err := outbound.OutboxSortKey(3, 1)
	if err != nil {
		t.Fatalf("OutboxSortKey: %v", err)
	}
	if out.String() != "OUTBOX#V#00000000000000000003#001" {
		t.Errorf("outbox sort key = %q", out)
	}
	if _, err := outbound.OutboxSortKey(0, 0); err == nil {
		t.Error("an outbox key was rendered for version zero")
	}
}

// Every builder path, and every repository operation that reaches one, refuses
// an unset scope with ErrUnscoped and the platform scope with an error, and a
// refused write leaves nothing behind. Editorial rows are tenant-owned; the
// platform scope has no partition here, so it cannot be used as a master key.
func TestTenantIsolationKeyBuildersRefuseAnUnusableScope(t *testing.T) {
	p := tenanttest.Paired(t)
	id := mustArticleId(t, articleARaw)
	bucket := firstStateBucket(t)
	ctx := context.Background()
	repo := newRepo(t)
	articleOfA, events, err := domain.DraftArticle(p.A.Scope, id, mustHeadline(t, "A"), mustBody(t, "A"),
		mustLocale(t, "en"), mustHumanProvenance(t, "editor-a"), p.Now)
	if err != nil {
		t.Fatalf("DraftArticle: %v", err)
	}
	itemsOfA, err := outbound.ToArticleItems(p.A.Scope, articleOfA)
	if err != nil {
		t.Fatalf("ToArticleItems: %v", err)
	}
	window := application.PageRequest{Limit: 10, Since: p.Now, Until: p.Now}
	outboxKeyOfA := mustOutboxKey(t, articleOfA.Id(), 1, 0)

	paths := map[string]func(sk.DataScope) error{
		"article partition": func(s sk.DataScope) error { _, err := outbound.ArticlePartitionKey(s, id); return err },
		"state index": func(s sk.DataScope) error {
			_, err := outbound.StateIndexPartitionKey(s, domain.StateDraft, p.Now, bucket)
			return err
		},
		"outbox rows": func(s sk.DataScope) error {
			_, err := outbound.ToOutboxRecords(s, testCell(t), testFences, articleOfA, 0, events)
			return err
		},
		"outbox of":       func(s sk.DataScope) error { _, err := repo.OutboxOf(ctx, s, id); return err },
		"load pending":    func(s sk.DataScope) error { _, err := repo.LoadPending(ctx, s, outboxKeyOfA); return err },
		"mark dispatched": func(s sk.DataScope) error { return repo.MarkDispatched(ctx, s, outboxKeyOfA) },
		"create with claim": func(s sk.DataScope) error {
			return repo.CreateWithClaim(ctx, s, testFences, mustClaim(t, "evt_1"), articleOfA, events)
		},
		"article items": func(s sk.DataScope) error { _, err := outbound.ToArticleItems(s, articleOfA); return err },
		"from items":    func(s sk.DataScope) error { _, err := outbound.FromArticleItems(s, itemsOfA); return err },
		"load":          func(s sk.DataScope) error { _, err := repo.Load(ctx, s, id); return err },
		"load revision": func(s sk.DataScope) error {
			_, err := repo.LoadRevision(ctx, s, id, domain.FirstRevision())
			return err
		},
		"create": func(s sk.DataScope) error { return repo.Create(ctx, s, testFences, articleOfA, events) },
		"save":   func(s sk.DataScope) error { return repo.Save(ctx, s, testFences, articleOfA, 1, events) },
		"list": func(s sk.DataScope) error {
			_, err := repo.ListByState(ctx, s, domain.StateDraft, window)
			return err
		},
	}
	for name, path := range paths {
		t.Run(name+" unset", func(t *testing.T) {
			if err := path(sk.DataScope{}); !errors.Is(err, outbound.ErrUnscoped) {
				t.Errorf("err = %v, want ErrUnscoped", err)
			}
		})
		t.Run(name+" platform", func(t *testing.T) {
			if err := path(sk.PlatformScope()); err == nil {
				t.Error("the platform scope was accepted by an editorial key path")
			}
		})
	}
	if rows := repo.Rows(); len(rows) != 0 {
		t.Errorf("refused writes left rows behind: %v", rows)
	}
	if rows := repo.IndexRows(); len(rows) != 0 {
		t.Errorf("refused writes left index entries behind: %v", rows)
	}
}

func TestTenantIsolationTheSameArticleIdIsStoredTwiceWithoutCollision(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := newRepo(t)
	ctx := context.Background()

	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		article, events, err := domain.DraftArticle(who.Scope, mustArticleId(t, articleARaw),
			mustHeadline(t, "Headline for "+who.Name), mustBody(t, "Body for "+who.Name),
			mustLocale(t, "en"), mustHumanProvenance(t, "editor-"+who.Name), p.Now)
		if err != nil {
			t.Fatalf("DraftArticle for %s: %v", who.Name, err)
		}
		if err := repo.Create(ctx, who.Scope, testFences, article, events); err != nil {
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
	repo := newRepo(t)
	ctx := context.Background()

	article, events, err := domain.DraftArticle(p.A.Scope, mustArticleId(t, articleARaw),
		mustHeadline(t, "A's headline"), mustBody(t, "A's body"), mustLocale(t, "en"),
		mustHumanProvenance(t, "editor-a"), p.Now)
	if err != nil {
		t.Fatalf("DraftArticle: %v", err)
	}
	if err := repo.Create(ctx, p.A.Scope, testFences, article, events); err != nil {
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
	repo := newRepo(t)
	ctx := context.Background()

	articleOfA, events, err := domain.DraftArticle(p.A.Scope, mustArticleId(t, articleARaw),
		mustHeadline(t, "A's headline"), mustBody(t, "A's body"), mustLocale(t, "en"),
		mustHumanProvenance(t, "editor-a"), p.Now)
	if err != nil {
		t.Fatalf("DraftArticle: %v", err)
	}

	if err := repo.Create(ctx, p.B.Scope, testFences, articleOfA, events); err == nil {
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
	repo := newRepo(t)
	ctx := context.Background()

	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		article, events, err := domain.DraftArticle(who.Scope, mustArticleId(t, articleARaw),
			mustHeadline(t, "Headline for "+who.Name), mustBody(t, "Body for "+who.Name),
			mustLocale(t, "en"), mustHumanProvenance(t, "editor-"+who.Name), p.Now)
		if err != nil {
			t.Fatalf("DraftArticle: %v", err)
		}
		if err := repo.Create(ctx, who.Scope, testFences, article, events); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}

	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		rows, err := repo.OutboxOf(ctx, who.Scope, mustArticleId(t, articleARaw))
		if err != nil {
			t.Fatalf("OutboxOf for %s: %v", who.Name, err)
		}
		if len(rows) != 1 {
			t.Fatalf("%s has %d outbox rows, want 1", who.Name, len(rows))
		}
		tenant, _ := who.Scope.TenantId()
		if rows[0].TenantId != tenant.String() || !strings.HasPrefix(rows[0].PK, "TENANT#"+tenant.String()+"#ARTICLE#") {
			t.Errorf("%s read an outbox row belonging to %s under %q", who.Name, rows[0].TenantId, rows[0].PK)
		}
	}
}

func TestTenantIsolationListingNeverCrossesScope(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := newRepo(t)
	ctx := context.Background()

	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		article, events, err := domain.DraftArticle(who.Scope, mustArticleId(t, articleARaw),
			mustHeadline(t, "Headline for "+who.Name), mustBody(t, "Body for "+who.Name),
			mustLocale(t, "en"), mustHumanProvenance(t, "editor-"+who.Name), p.Now)
		if err != nil {
			t.Fatalf("DraftArticle: %v", err)
		}
		if err := repo.Create(ctx, who.Scope, testFences, article, events); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}

	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		page, err := repo.ListByState(ctx, who.Scope, domain.StateDraft, application.PageRequest{Limit: 50, Since: p.Now, Until: p.Now})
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
	repo := newRepo(t)
	ctx := context.Background()

	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		article, events, err := domain.DraftArticle(who.Scope, mustArticleId(t, articleARaw),
			mustHeadline(t, "Headline for "+who.Name), mustBody(t, "Body for "+who.Name),
			mustLocale(t, "en"), mustHumanProvenance(t, "editor-"+who.Name), p.Now)
		if err != nil {
			t.Fatalf("DraftArticle: %v", err)
		}
		if err := repo.Create(ctx, who.Scope, testFences, article, events); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}

	rows := repo.Rows()
	if len(rows) != 6 { // per tenant: META, one revision, one outbox row
		t.Fatalf("stored %d rows, want 6: %v", len(rows), rows)
	}
	for _, row := range append(rows, repo.IndexRows()...) {
		if !strings.HasPrefix(row, "TENANT#") {
			t.Errorf("row %q is not addressed by a tenant-leading key", row)
		}
	}
	if index := repo.IndexRows(); len(index) != 2 {
		t.Errorf("the state index holds %d entries, want one per article: %v", len(index), index)
	}
}
