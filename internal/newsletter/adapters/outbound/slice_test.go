package outbound_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

var at = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

func article(t *testing.T, n int) string {
	t.Helper()
	gen := sk.NewSequentialIdGenerator()
	var last string
	for i := 0; i < n; i++ {
		last = gen.NewId()
	}
	return "art_" + last
}

func items(t *testing.T, ns ...int) []application.ItemInput {
	t.Helper()
	out := make([]application.ItemInput, 0, len(ns))
	for _, n := range ns {
		out = append(out, application.ItemInput{ArticleId: article(t, n), Revision: 1})
	}
	return out
}

func service(t *testing.T, store *outbound.Store) *application.Service {
	t.Helper()
	svc, err := application.NewService(store.Documents(), store.Bodies(), sk.NewFixedClock(at), sk.NewSequentialIdGenerator())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return svc
}

func create(t *testing.T, svc *application.Service, tctx sk.TenantContext) application.DocumentResult {
	t.Helper()
	out, err := svc.CreateNewsletter(context.Background(), tctx, application.CreateNewsletterCommand{
		Title: "EV Weekly, issue 12",
		Body:  []byte("the corridor opens in March"),
		Items: items(t, 1, 2),
	})
	if err != nil {
		t.Fatalf("CreateNewsletter: %v", err)
	}
	return out
}

// The whole slice: draft, revise, approve, send, and a fact in the outbox for
// each version that maps to EVT-NWS-001.
func TestAnIssueIsDraftedRevisedApprovedAndSent(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	svc := service(t, store)
	ctx := context.Background()

	created := create(t, svc, p.A.Context)
	if created.State != domain.StateDraft.String() || created.LatestVersion != 1 || created.VersionCount != 1 {
		t.Fatalf("a new issue is %+v", created)
	}

	revised, err := svc.AddVersion(ctx, p.A.Context, application.AddVersionCommand{
		AssertedTenant: p.A.Tenant.String(), NewsletterId: created.Id, ExpectedVersion: created.Version,
		Body: []byte("the corridor opens in March, with forty bays"), Items: items(t, 1, 2, 3),
	})
	if err != nil {
		t.Fatalf("AddVersion: %v", err)
	}
	if revised.LatestVersion != 2 || revised.VersionCount != 2 {
		t.Fatalf("the revised issue is %+v", revised)
	}

	// Approving needs the exact version, hash and revisions the approver saw.
	if _, err := svc.Approve(ctx, p.A.Context, application.ApproveCommand{
		NewsletterId: created.Id, ExpectedVersion: revised.Version,
		VersionNumber: 1, ContentHash: created.LatestHash, Items: items(t, 1, 2),
	}); !errors.Is(err, application.ErrVersionConflict) {
		t.Errorf("a superseded version was approved: %v", err)
	}
	approved, err := svc.Approve(ctx, p.A.Context, application.ApproveCommand{
		NewsletterId: created.Id, ExpectedVersion: revised.Version,
		VersionNumber: 2, ContentHash: revised.LatestHash, Items: items(t, 1, 2, 3),
	})
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if approved.State != domain.StateApproved.String() || approved.ApprovedBy != p.A.Context.Subject() {
		t.Fatalf("the approved issue is %+v", approved)
	}

	sent, err := svc.MarkSent(ctx, p.A.Context, application.MarkSentCommand{
		NewsletterId: created.Id, ExpectedVersion: approved.Version,
	})
	if err != nil {
		t.Fatalf("MarkSent: %v", err)
	}
	if sent.State != domain.StateSent.String() {
		t.Fatalf("the sent issue is %+v", sent)
	}

	// The body round-trips and is re-hashed on the way out.
	version, body, err := svc.GetVersion(ctx, p.A.Context, "", created.Id, 2)
	if err != nil {
		t.Fatalf("GetVersion: %v", err)
	}
	if string(body) != "the corridor opens in March, with forty bays" || len(version.Items) != 3 {
		t.Errorf("the stored version is %+v with body %q", version, body)
	}

	// Two versions were created, so two facts cross the boundary; the approval
	// and the send stay local.
	pending, err := store.PendingFacts(p.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	var crossings int
	for _, record := range pending {
		if record.TenantId != p.A.Tenant.String() {
			t.Errorf("a fact in tenant A's outbox names %s", record.TenantId)
		}
		publication, ok, err := outbound.ToIntegrationEvent(p.A.Scope,
			outbound.Origin{Placement: "eu-west-1a", AuthorityEpoch: 1, TenantEpoch: 1}, "evt_1", record.Event)
		if err != nil {
			t.Fatalf("ToIntegrationEvent: %v", err)
		}
		if !ok {
			continue
		}
		crossings++
		if publication.Envelope.EventType != events.NewsletterVersionCreated ||
			publication.Envelope.Scope.TenantId != p.A.Tenant.String() {
			t.Errorf("the published fact is %+v", publication.Envelope)
		}
		payload, ok := publication.Payload.(events.NewsletterVersionCreatedV1)
		if !ok || payload.NewsletterId != created.Id || payload.ContentHash == "" || payload.ByModel {
			t.Errorf("the published payload is %+v", publication.Payload)
		}
	}
	if crossings != 2 {
		t.Errorf("%d facts crossed the context boundary, want 2", crossings)
	}
	if len(pending) < 5 {
		t.Errorf("the local facts were not recorded: %d rows", len(pending))
	}
}

// A model may draft an issue; only a person may approve one, and a service
// principal is refused at the boundary rather than in the aggregate alone.
func TestAModelMayDraftAnIssueButNeverApproveOne(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	svc := service(t, store)
	ctx := context.Background()

	created, err := svc.CreateNewsletter(ctx, p.A.Context, application.CreateNewsletterCommand{
		Title: "EV Weekly, issue 12", Body: []byte("a model wrote this"),
		Items: items(t, 1), Model: "local/qwen",
	})
	if err != nil {
		t.Fatalf("CreateNewsletter: %v", err)
	}
	version, _, err := svc.GetVersion(ctx, p.A.Context, "", created.Id, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !version.ByModel || version.Model != "local/qwen" || version.Actor != p.A.Context.Subject() {
		t.Fatalf("the model-written version is %+v", version)
	}

	worker, err := sk.NewSystemTenantContext(sk.ServiceScheduler, p.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	for name, call := range map[string]func() error{
		"approve": func() error {
			_, err := svc.Approve(ctx, worker, application.ApproveCommand{
				NewsletterId: created.Id, VersionNumber: 1, ContentHash: created.LatestHash, Items: items(t, 1),
			})
			return err
		},
		"send": func() error {
			_, err := svc.MarkSent(ctx, worker, application.MarkSentCommand{NewsletterId: created.Id})
			return err
		},
		"draft": func() error {
			_, err := svc.AddVersion(ctx, worker, application.AddVersionCommand{
				NewsletterId: created.Id, Body: []byte("x"), Items: items(t, 1),
			})
			return err
		},
	} {
		if err := call(); !errors.Is(err, application.ErrModelMayNotApprove) {
			t.Errorf("a service principal could %s: %v", name, err)
		}
	}

	// The document is untouched.
	back, err := svc.GetNewsletter(ctx, p.A.Context, "", created.Id)
	if err != nil {
		t.Fatal(err)
	}
	if back.State != domain.StateDraft.String() || back.VersionCount != 1 {
		t.Errorf("the refused calls changed the document: %+v", back)
	}
}

// TestTenantIsolationANewsletterIsReadableOnlyInsideItsOwnTenant gives both
// tenants a document and checks neither can reach the other's.
func TestTenantIsolationANewsletterIsReadableOnlyInsideItsOwnTenant(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	svc := service(t, store)
	ctx := context.Background()

	mine := create(t, svc, p.A.Context)
	theirs := create(t, svc, p.B.Context)
	if mine.Id == theirs.Id {
		t.Fatal("the fixture gave both tenants the same id, so this proves nothing")
	}

	// Tenant B knows A's id and still finds nothing.
	if _, err := svc.GetNewsletter(ctx, p.B.Context, "", mine.Id); !application.IsNotFound(err) {
		t.Errorf("tenant B read tenant A's newsletter: %v", err)
	}
	if _, _, err := svc.GetVersion(ctx, p.B.Context, "", mine.Id, 1); !application.IsNotFound(err) {
		t.Errorf("tenant B read a version of tenant A's newsletter: %v", err)
	}
	if _, err := svc.Archive(ctx, p.B.Context, application.ArchiveCommand{NewsletterId: mine.Id}); !application.IsNotFound(err) {
		t.Errorf("tenant B archived tenant A's newsletter: %v", err)
	}
	if _, err := svc.GetNewsletter(ctx, p.A.Context, p.B.Tenant.String(), theirs.Id); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("tenant A asserted tenant B: %v", err)
	}

	// Each tenant sees exactly its own.
	for _, fixture := range []tenanttest.Fixture{p.A, p.B} {
		page, err := svc.ListNewsletters(ctx, fixture.Context, fixture.Tenant.String(), application.PageRequest{})
		if err != nil {
			t.Fatalf("%s: ListNewsletters: %v", fixture.Name, err)
		}
		if len(page.Items) != 1 {
			t.Errorf("%s sees %d newsletters, want 1", fixture.Name, len(page.Items))
		}
	}

	// The bodies are identical, so an address-by-hash store that ignored the
	// scope would hand one tenant the other's body. It must not.
	hash := sk.ContentHashOf([]byte("the corridor opens in March"))
	if _, err := store.Bodies().Get(ctx, p.A.Scope, hash); err != nil {
		t.Fatalf("tenant A cannot read its own body: %v", err)
	}
	if _, err := store.Bodies().Get(ctx, sk.PlatformScope(), hash); err == nil {
		t.Error("a body was readable under the platform scope")
	}
}

// Drafting and approving are separate capabilities, which is the whole value of
// an approval: someone other than the drafter can be required to give it.
func TestDraftingAndApprovingAreSeparateCapabilities(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	svc := service(t, store)
	ctx := context.Background()
	created := create(t, svc, p.A.Context)

	drafter := p.A.WithGrants(t, application.GrantRead, application.GrantEdit)
	if _, err := svc.Approve(ctx, drafter, application.ApproveCommand{
		NewsletterId: created.Id, VersionNumber: 1, ContentHash: created.LatestHash, Items: items(t, 1, 2),
	}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("a drafter approved their own issue: %v", err)
	}
	if _, err := svc.MarkSent(ctx, drafter, application.MarkSentCommand{NewsletterId: created.Id}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("a drafter sent an issue: %v", err)
	}

	approver := p.A.WithGrants(t, application.GrantRead, application.GrantApprove)
	if _, err := svc.AddVersion(ctx, approver, application.AddVersionCommand{
		NewsletterId: created.Id, Body: []byte("x"), Items: items(t, 1),
	}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("an approver drafted a version: %v", err)
	}

	reader := p.A.WithGrants(t, application.GrantRead)
	if _, err := svc.GetNewsletter(ctx, reader, "", created.Id); err != nil {
		t.Errorf("a reader could not read: %v", err)
	}
	none := p.A.WithGrants(t)
	if _, err := svc.ListNewsletters(ctx, none, "", application.PageRequest{}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("a membership with no grants listed newsletters: %v", err)
	}
}

// An optimistic write refuses a stale caller rather than overwriting the change
// they did not see.
func TestAStaleWriterIsRefusedRatherThanOverwritingWhatTheyDidNotSee(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	svc := service(t, store)
	ctx := context.Background()
	created := create(t, svc, p.A.Context)

	if _, err := svc.AddVersion(ctx, p.A.Context, application.AddVersionCommand{
		NewsletterId: created.Id, ExpectedVersion: created.Version,
		Body: []byte("a second draft"), Items: items(t, 1),
	}); err != nil {
		t.Fatal(err)
	}
	// A caller still holding the first version's number is refused.
	if _, err := svc.AddVersion(ctx, p.A.Context, application.AddVersionCommand{
		NewsletterId: created.Id, ExpectedVersion: created.Version,
		Body: []byte("a competing draft"), Items: items(t, 2),
	}); !errors.Is(err, application.ErrVersionConflict) {
		t.Errorf("a stale writer overwrote a change they did not see: %v", err)
	}
	back, err := svc.GetNewsletter(ctx, p.A.Context, "", created.Id)
	if err != nil {
		t.Fatal(err)
	}
	if back.VersionCount != 2 {
		t.Errorf("the refused write landed anyway: %+v", back)
	}
}
