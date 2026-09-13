package editorial_test

import (
	"context"
	"errors"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// These two live in the integration position rather than beside the use cases
// they exercise, because they wire the real in-memory adapter to the real
// service. The layer table allows that only here, where the permission is
// visible: an application package that imported its own adapter would make its
// ports fictional.

// A capability the membership does not carry is refused, and it is refused the
// same way a foreign tenant is: a caller must not be able to tell "you are not
// in this tenant" from "you are, but you lack this capability", because the
// difference tells an unauthorized caller which tenants it belongs to.
func TestTenantIsolationAGrantTheMembershipLacksIsRefused(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := outbound.NewMemoryArticleRepository()
	media := outbound.NewStaticMediaGateway()
	svc, err := application.NewService(repo, media, p.Clock, p.Ids)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// Seed one article with a fully granted membership.
	seeded, err := svc.Draft(ctx, p.A.Context, application.DraftCommand{
		AssertedTenant: tenanttest.TenantARaw,
		Headline:       "A headline that is long enough",
		Body:           "A body with enough text in it to be a body.",
		Locale:         "en",
		ActorId:        "editor-1",
	})
	if err != nil {
		t.Fatalf("seeding: %v", err)
	}

	readOnly := p.A.WithGrants(t, application.GrantRead)
	writeOnly := p.A.WithGrants(t, application.GrantEditorial)
	none := p.A.WithGrants(t)

	t.Run("a read grant does not imply a write grant", func(t *testing.T) {
		_, err := svc.Draft(ctx, readOnly, application.DraftCommand{
			AssertedTenant: tenanttest.TenantARaw,
			Headline:       "Another headline that is long enough",
			Body:           "Another body with enough text in it.",
			Locale:         "en",
			ActorId:        "editor-1",
		})
		if !errors.Is(err, application.ErrNotAdmitted) {
			t.Fatalf("drafting with only %s was allowed: %v", application.GrantRead, err)
		}
		_, err = svc.SubmitForReview(ctx, readOnly, application.SubmitForReviewCommand{
			AssertedTenant: tenanttest.TenantARaw, ArticleId: seeded.ArticleId,
			ExpectedVersion: seeded.Version, ActorId: "editor-1",
		})
		if !errors.Is(err, application.ErrNotAdmitted) {
			t.Fatalf("submitting with only %s was allowed: %v", application.GrantRead, err)
		}
	})

	t.Run("a write grant does not imply a read grant", func(t *testing.T) {
		if _, err := svc.GetArticle(ctx, writeOnly, tenanttest.TenantARaw, seeded.ArticleId); !errors.Is(err, application.ErrNotAdmitted) {
			t.Fatalf("reading with only %s was allowed: %v", application.GrantEditorial, err)
		}
		if _, err := svc.ListByState(ctx, writeOnly, tenanttest.TenantARaw, "DRAFT", application.PageRequest{}); !errors.Is(err, application.ErrNotAdmitted) {
			t.Fatalf("listing with only %s was allowed: %v", application.GrantEditorial, err)
		}
	})

	t.Run("a membership with no grants can do nothing", func(t *testing.T) {
		if _, err := svc.GetArticle(ctx, none, tenanttest.TenantARaw, seeded.ArticleId); !errors.Is(err, application.ErrNotAdmitted) {
			t.Fatalf("reading with no grant was allowed: %v", err)
		}
		if _, err := svc.Draft(ctx, none, application.DraftCommand{
			AssertedTenant: tenanttest.TenantARaw, Headline: "Yet another headline here",
			Body: "Yet another body with text.", Locale: "en", ActorId: "editor-1",
		}); !errors.Is(err, application.ErrNotAdmitted) {
			t.Fatalf("drafting with no grant was allowed: %v", err)
		}
	})

	t.Run("the refusal does not say which check refused it", func(t *testing.T) {
		_, missingGrant := svc.GetArticle(ctx, none, tenanttest.TenantARaw, seeded.ArticleId)
		// Tenant B's context asserting tenant A: admitted, but to another tenant.
		_, foreignTenant := svc.GetArticle(ctx, p.B.Context, tenanttest.TenantARaw, seeded.ArticleId)
		if missingGrant == nil || foreignTenant == nil {
			t.Fatal("one of the two refusals did not happen")
		}
		var a, b *application.Error
		if !errors.As(missingGrant, &a) || !errors.As(foreignTenant, &b) || a.Code != b.Code {
			t.Errorf("a missing grant and a foreign tenant are distinguishable: %v vs %v", missingGrant, foreignTenant)
		}
	})
}

// A system principal holds no membership, so it can hold no grant. Its
// authority is the service allowlist, and it stays confined to its scope.
func TestTenantIsolationASystemContextNeedsNoMembershipGrant(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := outbound.NewMemoryArticleRepository()
	svc, err := application.NewService(repo, outbound.NewStaticMediaGateway(), p.Clock, p.Ids)
	if err != nil {
		t.Fatal(err)
	}
	system, err := sk.NewSystemTenantContext(sk.ServiceReconciler, p.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	if system.HasGrant(application.GrantRead) {
		t.Error("a system context reports a membership grant it cannot hold")
	}
	if _, err := svc.ListByState(context.Background(), system, "", "DRAFT", application.PageRequest{}); err != nil {
		t.Fatalf("a reconciler scoped to A could not read A: %v", err)
	}
}
