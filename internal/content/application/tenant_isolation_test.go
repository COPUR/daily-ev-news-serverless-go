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
		ArticleId: sharedIdRaw, ExpectedVersion: 1})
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
				Headline: "h", Body: "b", Locale: "en"}); !errors.Is(err, application.ErrNotAdmitted) {
				t.Errorf("Draft = %v, want ErrNotAdmitted", err)
			}
			if _, err := f.svc.GetArticle(ctx, refused, "", sharedIdRaw); !errors.Is(err, application.ErrNotAdmitted) {
				t.Errorf("GetArticle = %v, want ErrNotAdmitted", err)
			}
			if _, err := f.svc.SubmitForReview(ctx, refused, application.SubmitForReviewCommand{
				ArticleId: sharedIdRaw, ExpectedVersion: 1}); !errors.Is(err, application.ErrNotAdmitted) {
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
		Headline: "h", Body: "b", Locale: "en"}); !errors.Is(err, application.ErrNotAdmitted) {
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

// Every outbound port is asked in the caller's scope, not a shared one.
func TestTenantIsolationEveryPortCallCarriesTheCallersScope(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	for _, who := range []tenanttest.Fixture{f.pair.A, f.pair.B} {
		res, err := f.svc.Draft(ctx, who.Context, application.DraftCommand{
			ArticleId: sharedIdRaw, Headline: "h", Body: "b", Locale: "en"})
		if err != nil {
			t.Fatalf("Draft for %s: %v", who.Name, err)
		}
		res, err = f.svc.SubmitForReview(ctx, who.Context, application.SubmitForReviewCommand{
			ArticleId: res.ArticleId, ExpectedVersion: res.Version})
		if err != nil {
			t.Fatalf("SubmitForReview for %s: %v", who.Name, err)
		}
		if _, err := f.svc.Approve(ctx, who.Context, application.ApproveCommand{
			ArticleId: res.ArticleId, ExpectedVersion: res.Version, Revision: res.CurrentRevision,
			ContentHash: res.ContentHash, CoverAsset: coverRaw}); err != nil {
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
		ArticleId: sharedIdRaw, ExpectedVersion: 1}); !application.IsNotFound(err) {
		t.Errorf("SubmitForReview acted on a foreign aggregate: %v", err)
	}
}

// leakyRepo is the adapter defect this test exists to catch: it ignores scope.
type leakyRepo struct{ article *domain.Article }

func (r *leakyRepo) Load(context.Context, sk.DataScope, domain.ArticleId) (*domain.Article, error) {
	return r.article, nil
}
func (r *leakyRepo) Create(context.Context, sk.DataScope, sk.Epochs, *domain.Article, []domain.Event) error {
	return nil
}
func (r *leakyRepo) CreateWithClaim(context.Context, sk.DataScope, sk.Epochs, application.InboxClaim, *domain.Article, []domain.Event) error {
	return nil
}
func (r *leakyRepo) Save(context.Context, sk.DataScope, sk.Epochs, *domain.Article, domain.Version, []domain.Event) error {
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

// actorsOf returns the actor every decision fact on one article names, in the
// order the facts were committed.
func actorsOf(t *testing.T, f *fixture, scope sk.DataScope) []string {
	t.Helper()
	id, err := domain.ParseArticleId(sharedIdRaw)
	if err != nil {
		t.Fatal(err)
	}
	var actors []string
	for _, e := range f.repo.events[key(scope, id)] {
		switch fact := e.(type) {
		case domain.ArticleSubmittedForReview:
			actors = append(actors, fact.Actor.String())
		case domain.ArticleRevisionApproved:
			actors = append(actors, fact.Actor.String())
		case domain.ArticlePublished:
			actors = append(actors, fact.Actor.String())
		}
	}
	return actors
}

// The actor of a draft and of every decision is the subject the context
// admitted. No command carries an actor, so a member holding the editorial
// grant cannot record an approval or a publication as somebody else.
func TestTenantIsolationDecisionsAreRecordedUnderTheAdmittedSubject(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	for _, who := range []tenanttest.Fixture{f.pair.A, f.pair.B} {
		res := f.draft(who, sharedIdRaw)
		res, err := f.svc.SubmitForReview(ctx, who.Context, application.SubmitForReviewCommand{
			ArticleId: res.ArticleId, ExpectedVersion: res.Version})
		if err != nil {
			t.Fatalf("SubmitForReview for %s: %v", who.Name, err)
		}
		res, err = f.svc.Approve(ctx, who.Context, application.ApproveCommand{
			ArticleId: res.ArticleId, ExpectedVersion: res.Version, Revision: res.CurrentRevision,
			ContentHash: res.ContentHash, CoverAsset: coverRaw})
		if err != nil {
			t.Fatalf("Approve for %s: %v", who.Name, err)
		}
		if _, err := f.svc.Publish(ctx, who.Context, application.PublishCommand{
			ArticleId: res.ArticleId, ExpectedVersion: res.Version, PublishAt: f.clock.Now()}); err != nil {
			t.Fatalf("Publish for %s: %v", who.Name, err)
		}
	}

	for _, who := range []tenanttest.Fixture{f.pair.A, f.pair.B} {
		want := who.Principal.Subject
		id, _ := domain.ParseArticleId(sharedIdRaw)
		article := f.repo.stored[key(who.Scope, id)]

		if got := article.Revisions()[0].Provenance().Actor().String(); got != want {
			t.Errorf("%s: the draft is authored by %q, want the admitted subject %q", who.Name, got, want)
		}
		approval, ok := article.Approval()
		if !ok || approval.Actor().String() != want {
			t.Errorf("%s: the approval names %q, want the admitted subject %q", who.Name, approval.Actor(), want)
		}
		publication, ok := article.Publication()
		if !ok || publication.Actor().String() != want {
			t.Errorf("%s: the publication names %q, want the admitted subject %q", who.Name, publication.Actor(), want)
		}
		actors := actorsOf(t, f, who.Scope)
		if len(actors) != 3 {
			t.Fatalf("%s: %d decision facts, want submit, approve and publish", who.Name, len(actors))
		}
		for _, got := range actors {
			if got != want {
				t.Errorf("%s: a decision fact names %q, want the admitted subject %q", who.Name, got, want)
			}
		}
	}
	if f.pair.A.Principal.Subject == f.pair.B.Principal.Subject {
		t.Fatal("the fixture subjects are identical, so this test could not tell them apart")
	}
}

// A service principal may read and may draft in the scope it names, but an
// editorial decision is a person's. Every decision is refused before the
// aggregate, the Media gateway or the store is asked; B's reconciler cannot
// even find A's article, and a platform context is not admitted at all.
func TestTenantIsolationNoServiceOrPlatformPrincipalMakesAnEditorialDecision(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	res := f.draft(f.pair.A, sharedIdRaw)
	res, err := f.svc.SubmitForReview(ctx, f.pair.A.Context, application.SubmitForReviewCommand{
		ArticleId: res.ArticleId, ExpectedVersion: res.Version})
	if err != nil {
		t.Fatalf("SubmitForReview: %v", err)
	}

	reconcilerA, err := sk.NewSystemTenantContext(sk.ServiceReconciler, f.pair.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	reconcilerB, err := sk.NewSystemTenantContext(sk.ServiceReconciler, f.pair.B.Scope)
	if err != nil {
		t.Fatal(err)
	}
	relayA, err := sk.NewSystemTenantContext(sk.ServiceOutboxRelay, f.pair.A.Scope)
	if err != nil {
		t.Fatal(err)
	}

	decisions := map[string]func(sk.TenantContext) error{
		"submit": func(c sk.TenantContext) error {
			_, err := f.svc.SubmitForReview(ctx, c, application.SubmitForReviewCommand{
				ArticleId: sharedIdRaw, ExpectedVersion: res.Version})
			return err
		},
		"reject": func(c sk.TenantContext) error {
			_, err := f.svc.Reject(ctx, c, application.RejectCommand{
				ArticleId: sharedIdRaw, ExpectedVersion: res.Version, Reason: "r"})
			return err
		},
		"approve": func(c sk.TenantContext) error {
			_, err := f.svc.Approve(ctx, c, application.ApproveCommand{
				ArticleId: sharedIdRaw, ExpectedVersion: res.Version, Revision: res.CurrentRevision,
				ContentHash: res.ContentHash, CoverAsset: coverRaw})
			return err
		},
		"withdraw": func(c sk.TenantContext) error {
			_, err := f.svc.WithdrawApproval(ctx, c, application.WithdrawApprovalCommand{
				ArticleId: sharedIdRaw, ExpectedVersion: res.Version})
			return err
		},
		"publish": func(c sk.TenantContext) error {
			_, err := f.svc.Publish(ctx, c, application.PublishCommand{
				ArticleId: sharedIdRaw, ExpectedVersion: res.Version, PublishAt: f.clock.Now()})
			return err
		},
		"archive": func(c sk.TenantContext) error {
			_, err := f.svc.Archive(ctx, c, application.ArchiveCommand{
				ArticleId: sharedIdRaw, ExpectedVersion: res.Version})
			return err
		},
	}
	principals := []struct {
		name    string
		context sk.TenantContext
		want    func(error) bool
	}{
		{"reconciler scoped to A", reconcilerA, func(err error) bool { return errors.Is(err, application.ErrNotAdmitted) }},
		{"outbox relay scoped to A", relayA, func(err error) bool { return errors.Is(err, application.ErrNotAdmitted) }},
		{"reconciler scoped to B", reconcilerB, application.IsNotFound},
		{"tenant B member", f.pair.B.Context, application.IsNotFound},
		{"platform", f.pair.Platform.Context, func(err error) bool { return errors.Is(err, application.ErrNotAdmitted) }},
	}

	for _, p := range principals {
		for name, decide := range decisions {
			t.Run(p.name+"/"+name, func(t *testing.T) {
				saves := 0
				for _, c := range f.repo.calls {
					if c.op == "save" {
						saves++
					}
				}
				asked := len(f.media.askedWith)

				if err := decide(p.context); !p.want(err) {
					t.Fatalf("err = %v", err)
				}
				for _, c := range f.repo.calls {
					if c.op == "save" {
						saves--
					}
				}
				if saves != 0 {
					t.Error("a refused decision reached the store")
				}
				if len(f.media.askedWith) != asked {
					t.Error("a refused decision asked the Media gateway")
				}
			})
		}
	}

	id, _ := domain.ParseArticleId(sharedIdRaw)
	article := f.repo.stored[key(f.pair.A.Scope, id)]
	if article.State() != domain.StateUnderReview || article.Version().Uint() != res.Version {
		t.Errorf("A's article moved to %s at version %d; every decision was refused", article.State(), article.Version().Uint())
	}
	if _, approved := article.Approval(); approved {
		t.Error("A's article carries an approval no person made")
	}
}

// Normalization is a platform service translating a collected item, so the
// article is recorded as the service's in every tenant, whoever's context the
// run was admitted under. Neither the admitted person nor the configured name
// can turn it into human authorship.
func TestTenantIsolationNormalizationIsRecordedAsTheServiceNeverAPerson(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	const normalizer = "svc_content_normalizer"
	normalize := func(c sk.TenantContext) (application.ArticleResult, error) {
		return f.svc.NormalizeRawItem(ctx, c, application.NormalizeRawItemCommand{
			MessageId: "evt_" + idSeed,
			RawItemId: "raw_" + idSeed, SourcePolicyId: "src_" + idSeed,
			SourceHash: sk.ContentHashOf([]byte("collected bytes")).String(),
			Headline:   "Charging corridor opens", Body: "The corridor spans four provinces.", Locale: "en",
			NormalizedBy: normalizer,
		})
	}

	for _, who := range []tenanttest.Fixture{f.pair.A, f.pair.B} {
		res, err := normalize(who.Context)
		if err != nil {
			t.Fatalf("NormalizeRawItem for %s: %v", who.Name, err)
		}
		if res.ArticleId != sharedIdRaw {
			t.Fatalf("%s: the article id %q was not derived from the raw item", who.Name, res.ArticleId)
		}
		id, _ := domain.ParseArticleId(sharedIdRaw)
		prov := f.repo.stored[key(who.Scope, id)].Revisions()[0].Provenance()
		if !prov.IsService() || prov.IsHuman() {
			t.Errorf("%s: normalization is recorded as kind %d, want the service's", who.Name, prov.Kind())
		}
		if got := prov.Actor().String(); got != normalizer || got == who.Principal.Subject {
			t.Errorf("%s: normalization names %q, want the service %q", who.Name, got, normalizer)
		}
	}

	if _, err := normalize(f.pair.Platform.Context); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("platform normalization = %v, want ErrNotAdmitted", err)
	}
	if _, err := f.svc.NormalizeRawItem(ctx, f.pair.A.Context, application.NormalizeRawItemCommand{
		MessageId: "evt_other", RawItemId: "raw_" + idSeed, SourcePolicyId: "src_" + idSeed,
		SourceHash: sk.ContentHashOf([]byte("collected bytes")).String(),
		Headline:   "h", Body: "b", Locale: "en"}); !errors.Is(err, application.ErrInvalidCommand) {
		t.Errorf("a normalization naming no service = %v, want ErrInvalidCommand", err)
	}
}

// Whether an author is a person or a service is read from the admitted
// context. A service principal's draft is the service's, in the scope it names.
func TestTenantIsolationAServiceDraftIsRecordedAsTheService(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	for _, who := range []tenanttest.Fixture{f.pair.A, f.pair.B} {
		scheduler, err := sk.NewSystemTenantContext(sk.ServiceScheduler, who.Scope)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.svc.Draft(ctx, scheduler, application.DraftCommand{
			ArticleId: sharedIdRaw, Headline: "h", Body: "b", Locale: "en"}); err != nil {
			t.Fatalf("Draft by the scheduler in %s: %v", who.Name, err)
		}
		id, _ := domain.ParseArticleId(sharedIdRaw)
		prov := f.repo.stored[key(who.Scope, id)].Revisions()[0].Provenance()
		if !prov.IsService() || prov.Actor().String() != string(sk.ServiceScheduler) {
			t.Errorf("%s: a scheduler's draft is recorded as kind %d by %q", who.Name, prov.Kind(), prov.Actor())
		}
	}

	res := f.draft(f.pair.A, "art_7h3k9m2q4x8vn5btgpr61z")
	id, _ := domain.ParseArticleId(res.ArticleId)
	if prov := f.repo.stored[key(f.pair.A.Scope, id)].Revisions()[0].Provenance(); !prov.IsHuman() {
		t.Errorf("a member's draft is recorded as kind %d, want a person's", prov.Kind())
	}
}
