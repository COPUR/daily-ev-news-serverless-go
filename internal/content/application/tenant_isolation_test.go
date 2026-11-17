package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// These tests are the release gate. They are named TestTenantIsolation... so
// `make test-tenant-isolation` selects them, and a failure here is a security
// incident, never a flake to quarantine.
//
// Tenant A and tenant B use the same article id throughout. If a test passes, it
// is because the scope separated them and not because the data happened to
// differ.

func TestTenantIsolationTheSameArticleIdIsTwoDifferentArticles(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	for _, who := range []tenanttest.Fixture{f.pair.A, f.pair.B} {
		if _, err := f.svc.Draft(ctx, who.Context, application.DraftCommand{
			ArticleId: sharedIdRaw,
			Headline:  "Headline for " + who.Name,
			Body:      "Body for " + who.Name,
			Locale:    "en",
			ActorId:   "editor-" + who.Name,
		}); err != nil {
			t.Fatalf("Draft for %s: %v", who.Name, err)
		}
	}

	for _, who := range []tenanttest.Fixture{f.pair.A, f.pair.B} {
		view, err := f.svc.GetArticle(ctx, who.Context, "", sharedIdRaw)
		if err != nil {
			t.Fatalf("GetArticle for %s: %v", who.Name, err)
		}
		if want := "Headline for " + who.Name; view.Headline != want {
			t.Errorf("%s read %q, want %q — content crossed the tenant boundary", who.Name, view.Headline, want)
		}
	}
}

func TestTenantIsolationAnotherTenantsArticleIsNotFound(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.draft(f.pair.A, sharedIdRaw)

	// B holds no article at all; the id it is asking for exists, for A.
	_, err := f.svc.GetArticle(ctx, f.pair.B.Context, "", sharedIdRaw)
	if !application.IsNotFound(err) {
		t.Fatalf("tenant B got %v for tenant A's article, want not found", err)
	}

	// Mutating it must fail the same way: existence is never observable.
	_, err = f.svc.SubmitForReview(ctx, f.pair.B.Context, application.SubmitForReviewCommand{
		ArticleId: sharedIdRaw, ExpectedVersion: 1, ActorId: "editor-b"})
	if !application.IsNotFound(err) {
		t.Fatalf("tenant B submitted tenant A's article: %v", err)
	}
}

// P-07: a tenant value in the request is an assertion, never a selector.
func TestTenantIsolationAssertedTenantCannotOverrideAdmission(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.draft(f.pair.A, sharedIdRaw)
	before := len(f.repo.calls)

	_, err := f.svc.GetArticle(ctx, f.pair.B.Context, tenanttest.TenantARaw, sharedIdRaw)
	if !errors.Is(err, application.ErrNotAdmitted) {
		t.Fatalf("err = %v, want ErrNotAdmitted", err)
	}
	if len(f.repo.calls) != before {
		t.Error("a mismatched assertion reached a storage port")
	}

	// Even asserting one's own tenant in a well-formed but foreign spelling is
	// rejected rather than normalised.
	if _, err := f.svc.GetArticle(ctx, f.pair.A.Context, "TENANT#"+tenanttest.TenantARaw, sharedIdRaw); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("a scope rendering was accepted as a tenant assertion: %v", err)
	}
	// The matching assertion is accepted.
	if _, err := f.svc.GetArticle(ctx, f.pair.A.Context, tenanttest.TenantARaw, sharedIdRaw); err != nil {
		t.Errorf("tenant A's own assertion was rejected: %v", err)
	}
}

// The mandatory negatives: every one must be refused before any port is called.
func TestTenantIsolationRefusedContextsNeverReachAStoragePort(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	for _, n := range f.pair.Negatives() {
		t.Run(n.Name, func(t *testing.T) {
			refused, buildErr := n.Build()
			if buildErr == nil {
				t.Fatalf("negative %q produced a usable context", n.Name)
			}
			before := len(f.repo.calls)

			if _, err := f.svc.Draft(ctx, refused, application.DraftCommand{
				Headline: "h", Body: "b", Locale: "en", ActorId: "e"}); !errors.Is(err, application.ErrNotAdmitted) {
				t.Errorf("Draft = %v, want ErrNotAdmitted", err)
			}
			if _, err := f.svc.GetArticle(ctx, refused, "", sharedIdRaw); !errors.Is(err, application.ErrNotAdmitted) {
				t.Errorf("GetArticle = %v, want ErrNotAdmitted", err)
			}
			if _, err := f.svc.SubmitForReview(ctx, refused, application.SubmitForReviewCommand{
				ArticleId: sharedIdRaw, ExpectedVersion: 1, ActorId: "e"}); !errors.Is(err, application.ErrNotAdmitted) {
				t.Errorf("SubmitForReview = %v, want ErrNotAdmitted", err)
			}
			if len(f.repo.calls) != before {
				t.Errorf("a refused context produced %d storage calls", len(f.repo.calls)-before)
			}
		})
	}
}

// Editorial work is tenant-owned. A platform context is not a master key.
func TestTenantIsolationPlatformContextCannotActOnEditorialWork(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.draft(f.pair.A, sharedIdRaw)
	before := len(f.repo.calls)

	if _, err := f.svc.GetArticle(ctx, f.pair.Platform.Context, "", sharedIdRaw); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("platform read = %v, want ErrNotAdmitted", err)
	}
	if _, err := f.svc.Draft(ctx, f.pair.Platform.Context, application.DraftCommand{
		Headline: "h", Body: "b", Locale: "en", ActorId: "operator"}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("platform draft = %v, want ErrNotAdmitted", err)
	}
	if len(f.repo.calls) != before {
		t.Error("a platform context reached a storage port")
	}
}

// A worker runs outside a request, so it names the scope it intends to act in
// and is confined to it exactly like an actor.
func TestTenantIsolationSystemContextIsConfinedToTheScopeItNames(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.draft(f.pair.A, sharedIdRaw)

	forA, err := sk.NewSystemTenantContext(sk.ServiceReconciler, f.pair.A.Scope)
	if err != nil {
		t.Fatalf("NewSystemTenantContext: %v", err)
	}
	if _, err := f.svc.GetArticle(ctx, forA, "", sharedIdRaw); err != nil {
		t.Fatalf("a reconciler scoped to A could not read A: %v", err)
	}

	forB, err := sk.NewSystemTenantContext(sk.ServiceReconciler, f.pair.B.Scope)
	if err != nil {
		t.Fatalf("NewSystemTenantContext: %v", err)
	}
	if _, err := f.svc.GetArticle(ctx, forB, "", sharedIdRaw); !application.IsNotFound(err) {
		t.Fatalf("a reconciler scoped to B read A's article: %v", err)
	}
}

func TestTenantIsolationSystemCommandFamilyIsEnforced(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.draft(f.pair.A, sharedIdRaw)

	sp := tenanttest.PairedSystem(t, sk.ServiceReconciler, application.CommandFamilyContent)

	// Allowed family succeeds for Tenant A and Tenant B separately and stays confined.
	if _, err := f.svc.Draft(ctx, sp.B.Context, application.DraftCommand{
		ArticleId: sharedIdRaw, Headline: "Tenant B", Body: "Body B", Locale: "en", ActorId: "reconciler",
	}); err != nil {
		t.Fatalf("Draft with CMD-CNT-001 for Tenant B: %v", err)
	}
	gotA, err := f.svc.GetArticle(ctx, sp.A.Context, "", sharedIdRaw)
	if err != nil || gotA.Headline == "Tenant B" {
		t.Fatalf("Tenant A read mismatch: got=%+v err=%v", gotA, err)
	}
	gotB, err := f.svc.GetArticle(ctx, sp.B.Context, "", sharedIdRaw)
	if err != nil || gotB.Headline != "Tenant B" {
		t.Fatalf("Tenant B read mismatch: got=%+v err=%v", gotB, err)
	}

	// Platform scope with CMD-CNT-001 is still refused with ErrNotAdmitted.
	beforeCalls := len(f.repo.calls)
	if _, err := f.svc.Draft(ctx, sp.Platform.Context, application.DraftCommand{
		Headline: "Platform", Body: "Body", Locale: "en", ActorId: "reconciler",
	}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("platform system context Draft = %v, want ErrNotAdmitted", err)
	}
	if _, err := f.svc.GetArticle(ctx, sp.Platform.Context, "", sharedIdRaw); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("platform system context GetArticle = %v, want ErrNotAdmitted", err)
	}

	// Legacy system context with empty family and foreign-family system contexts
	// must be refused with ErrNotAdmitted before any storage call.
	noFamilyA, err := sk.NewSystemTenantContext(sk.ServiceReconciler, f.pair.A.Scope)
	if err != nil {
		t.Fatalf("NewSystemTenantContext: %v", err)
	}
	wrongFamilyA := f.pair.A.SystemContext(t, sk.ServiceScheduler, "CMD-ACQ-002")
	wrongFamilyB := f.pair.B.SystemContext(t, sk.ServiceOutboxRelay, "CMD-DED-001")

	refusedCommands := func(t *testing.T, label string, actor sk.TenantContext) {
		t.Helper()
		checks := []struct {
			name string
			run  func() error
		}{
			{"Draft", func() error {
				_, err := f.svc.Draft(ctx, actor, application.DraftCommand{
					Headline: "h", Body: "b", Locale: "en", ActorId: "sys",
				})
				return err
			}},
			{"NormalizeRawItem", func() error {
				_, err := f.svc.NormalizeRawItem(ctx, actor, application.NormalizeRawItemCommand{
					RawItemId: "raw_2m9q4x7k3b8vn5htgpr61z", SourcePolicyId: "pol_1", SourceHash: tenanttest.SharedContentHash,
					Headline: "h", Body: "b", Locale: "en", ActorId: "sys",
				})
				return err
			}},
			{"Revise", func() error {
				_, err := f.svc.Revise(ctx, actor, application.ReviseCommand{
					ArticleId: sharedIdRaw, ExpectedVersion: 1, Headline: "h", Body: "b", Locale: "en", ActorId: "sys",
				})
				return err
			}},
			{"SubmitForReview", func() error {
				_, err := f.svc.SubmitForReview(ctx, actor, application.SubmitForReviewCommand{
					ArticleId: sharedIdRaw, ExpectedVersion: 1, ActorId: "sys",
				})
				return err
			}},
			{"Reject", func() error {
				_, err := f.svc.Reject(ctx, actor, application.RejectCommand{
					ArticleId: sharedIdRaw, ExpectedVersion: 1, ActorId: "sys", Reason: "no",
				})
				return err
			}},
			{"Approve", func() error {
				_, err := f.svc.Approve(ctx, actor, application.ApproveCommand{
					ArticleId: sharedIdRaw, ExpectedVersion: 1, Revision: 1, ContentHash: tenanttest.SharedContentHash,
					CoverAsset: coverRaw, ActorId: "sys",
				})
				return err
			}},
			{"WithdrawApproval", func() error {
				_, err := f.svc.WithdrawApproval(ctx, actor, application.WithdrawApprovalCommand{
					ArticleId: sharedIdRaw, ExpectedVersion: 1, ActorId: "sys",
				})
				return err
			}},
			{"Publish", func() error {
				_, err := f.svc.Publish(ctx, actor, application.PublishCommand{
					ArticleId: sharedIdRaw, ExpectedVersion: 1, PublishAt: f.pair.Now, ActorId: "sys",
				})
				return err
			}},
			{"Archive", func() error {
				_, err := f.svc.Archive(ctx, actor, application.ArchiveCommand{
					ArticleId: sharedIdRaw, ExpectedVersion: 1, ActorId: "sys",
				})
				return err
			}},
			{"ProposeEnrichment", func() error {
				_, err := f.svc.ProposeEnrichment(ctx, actor, application.ProposeEnrichmentCommand{
					ArticleId: sharedIdRaw, ExpectedVersion: 1, Proposal: "p",
					Model: application.ModelAttribution{Provider: "openai", Model: "gpt-4o", Mode: "assist"},
				})
				return err
			}},
		}
		for _, tc := range checks {
			if err := tc.run(); !errors.Is(err, application.ErrNotAdmitted) {
				t.Errorf("%s %s = %v, want ErrNotAdmitted", label, tc.name, err)
			}
		}
	}

	refusedCommands(t, "no-family", noFamilyA)
	refusedCommands(t, "wrong-family-A", wrongFamilyA)
	refusedCommands(t, "wrong-family-B", wrongFamilyB)

	for _, tc := range []struct {
		name  string
		actor sk.TenantContext
	}{
		{"wrong-family-A", wrongFamilyA},
		{"wrong-family-B", wrongFamilyB},
	} {
		if _, err := f.svc.GetArticle(ctx, tc.actor, "", sharedIdRaw); !errors.Is(err, application.ErrNotAdmitted) {
			t.Errorf("%s GetArticle = %v, want ErrNotAdmitted", tc.name, err)
		}
		if _, err := f.svc.ListByState(ctx, tc.actor, "", string(domain.StateDraft), application.PageRequest{}); !errors.Is(err, application.ErrNotAdmitted) {
			t.Errorf("%s ListByState = %v, want ErrNotAdmitted", tc.name, err)
		}
	}

	if len(f.repo.calls) != beforeCalls {
		t.Errorf("refused system contexts reached storage (%d new calls)", len(f.repo.calls)-beforeCalls)
	}
}

// Every outbound port is asked in the caller's scope, not a shared one.
func TestTenantIsolationEveryPortCallCarriesTheCallersScope(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	for _, who := range []tenanttest.Fixture{f.pair.A, f.pair.B} {
		res, err := f.svc.Draft(ctx, who.Context, application.DraftCommand{
			ArticleId: sharedIdRaw, Headline: "h", Body: "b", Locale: "en", ActorId: "editor"})
		if err != nil {
			t.Fatalf("Draft for %s: %v", who.Name, err)
		}
		res, err = f.svc.SubmitForReview(ctx, who.Context, application.SubmitForReviewCommand{
			ArticleId: res.ArticleId, ExpectedVersion: res.Version, ActorId: "editor"})
		if err != nil {
			t.Fatalf("SubmitForReview for %s: %v", who.Name, err)
		}
		if _, err := f.svc.Approve(ctx, who.Context, application.ApproveCommand{
			ArticleId: res.ArticleId, ExpectedVersion: res.Version, Revision: res.CurrentRevision,
			ContentHash: res.ContentHash, CoverAsset: coverRaw, ActorId: "chief"}); err != nil {
			t.Fatalf("Approve for %s: %v", who.Name, err)
		}
	}

	if len(f.media.askedWith) != 2 {
		t.Fatalf("media was asked %d times, want 2", len(f.media.askedWith))
	}
	if !f.media.askedWith[0].Equal(f.pair.A.Scope) || !f.media.askedWith[1].Equal(f.pair.B.Scope) {
		t.Errorf("media scopes = %v, want A then B", f.media.askedWith)
	}
	for _, c := range f.repo.calls {
		if !c.scope.IsTenant() {
			t.Errorf("%s was called without a tenant scope", c.op)
		}
	}
}

// Defence in depth: if an adapter ever hands back a foreign aggregate, the use
// case refuses rather than serving it.
func TestTenantIsolationAForeignAggregateFromAnAdapterIsRefused(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()

	foreign, _, err := domain.DraftArticle(p.B.Scope, mustArticleId(t, sharedIdRaw),
		mustHeadlineFor(t, "tenant B secret"), mustBodyFor(t, "tenant B body"), mustLocaleFor(t, "en"),
		mustHumanProvenance(t, "editor-b"), p.Now)
	if err != nil {
		t.Fatalf("DraftArticle: %v", err)
	}

	svc, err := application.NewService(&leakyRepo{article: foreign}, &stubMedia{validated: true},
		sk.NewFixedClock(p.Now), sk.NewCountingIdGenerator(idSeed))
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	if _, err := svc.GetArticle(ctx, p.A.Context, "", sharedIdRaw); !application.IsNotFound(err) {
		t.Errorf("GetArticle served a foreign aggregate: %v", err)
	}
	if _, err := svc.SubmitForReview(ctx, p.A.Context, application.SubmitForReviewCommand{
		ArticleId: sharedIdRaw, ExpectedVersion: 1, ActorId: "editor-a"}); !application.IsNotFound(err) {
		t.Errorf("SubmitForReview acted on a foreign aggregate: %v", err)
	}
}

// leakyRepo is the adapter defect this test exists to catch: it ignores scope.
type leakyRepo struct{ article *domain.Article }

func (r *leakyRepo) Load(context.Context, sk.DataScope, domain.ArticleId) (*domain.Article, error) {
	return r.article, nil
}
func (r *leakyRepo) Create(context.Context, sk.DataScope, *domain.Article, []domain.Event) error {
	return nil
}
func (r *leakyRepo) Save(context.Context, sk.DataScope, *domain.Article, domain.Version, []domain.Event) error {
	return nil
}
func (r *leakyRepo) ListByState(context.Context, sk.DataScope, domain.EditorialState, application.PageRequest) (application.SummaryPage, error) {
	return application.SummaryPage{}, nil
}

func mustHeadlineFor(t *testing.T, s string) domain.Headline {
	t.Helper()
	h, err := domain.ParseHeadline(s)
	if err != nil {
		t.Fatalf("ParseHeadline: %v", err)
	}
	return h
}

func mustBodyFor(t *testing.T, s string) domain.Body {
	t.Helper()
	b, err := domain.ParseBody(s)
	if err != nil {
		t.Fatalf("ParseBody: %v", err)
	}
	return b
}

func mustLocaleFor(t *testing.T, s string) domain.Locale {
	t.Helper()
	l, err := domain.ParseLocale(s)
	if err != nil {
		t.Fatalf("ParseLocale: %v", err)
	}
	return l
}

func mustHumanProvenance(t *testing.T, actor string) domain.Provenance {
	t.Helper()
	a, err := domain.ParseActorId(actor)
	if err != nil {
		t.Fatalf("ParseActorId: %v", err)
	}
	p, err := domain.HumanProvenance(a)
	if err != nil {
		t.Fatalf("HumanProvenance: %v", err)
	}
	return p
}
