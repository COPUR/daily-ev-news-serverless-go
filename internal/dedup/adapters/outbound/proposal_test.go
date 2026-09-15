package outbound_test

import (
	"context"
	"errors"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func proposeCommand(t *testing.T) application.ProposeMergeCommand {
	t.Helper()
	return application.ProposeMergeCommand{
		ProposalId:    "dcl_2m9q4x7k3b8vn5htgpr61z",
		LeftId:        article(t, 1),
		LeftRevision:  1,
		RightId:       article(t, 2),
		RightRevision: 1,
		Model:         "local/qwen",
		Rationale:     "both describe the same corridor opening",
	}
}

// The rule the context exists for, at the layer where a request arrives: a
// service principal may record a model's suggestion and may not answer it.
//
// This is not a missing capability. There is no grant that lets a machine
// answer, which is why the refusal has its own code rather than reusing the
// admission one.
func TestTheServiceThatProposesAMergeCannotAnswerIt(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	svc := service(t, store, candidates{})

	worker, err := sk.NewSystemTenantContext(sk.ServiceScheduler, p.A.Scope)
	if err != nil {
		t.Fatalf("NewSystemTenantContext: %v", err)
	}

	proposed, err := svc.ProposeMerge(context.Background(), worker, proposeCommand(t))
	if err != nil {
		t.Fatalf("a worker could not record a suggestion: %v", err)
	}
	if proposed.State != string(domain.ProposalOpen) || proposed.Model != "local/qwen" || proposed.DecidedBy != "" {
		t.Fatalf("the recorded suggestion is %+v", proposed)
	}

	_, err = svc.AnswerProposal(context.Background(), worker, application.AnswerProposalCommand{
		ProposalId: proposed.Id, Confirm: true,
	})
	if !errors.Is(err, application.ErrModelMayNotDecide) {
		t.Fatalf("a service principal answered a merge proposal: %v", err)
	}

	// The proposal is untouched, so a person still has a question to answer.
	page, err := svc.ListProposals(context.Background(), p.A.Context, p.A.Tenant.String(), application.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].State != string(domain.ProposalOpen) {
		t.Fatalf("the refused answer changed the proposal: %+v", page.Items)
	}
}

// A person answers, the answer records who gave it, and a second answer is
// refused rather than overwriting the first.
func TestAPersonAnswersOnceAndTheAnswerNamesThem(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	svc := service(t, store, candidates{})

	proposed, err := svc.ProposeMerge(context.Background(), p.A.Context, proposeCommand(t))
	if err != nil {
		t.Fatalf("ProposeMerge: %v", err)
	}

	answered, err := svc.AnswerProposal(context.Background(), p.A.Context, application.AnswerProposalCommand{
		AssertedTenant: p.A.Tenant.String(), ProposalId: proposed.Id, Confirm: true,
	})
	if err != nil {
		t.Fatalf("AnswerProposal: %v", err)
	}
	if answered.State != string(domain.ProposalConfirmed) {
		t.Fatalf("the answer is %+v", answered)
	}
	if answered.DecidedBy != p.A.Context.Subject() || answered.DecidedBy == "" {
		t.Errorf("the answer names %q, want the admitted subject", answered.DecidedBy)
	}

	// A second answer, even the same one, is a conflict.
	if _, err := svc.AnswerProposal(context.Background(), p.A.Context, application.AnswerProposalCommand{
		ProposalId: proposed.Id, Confirm: false,
	}); !errors.Is(err, application.ErrVersionConflict) {
		t.Errorf("a second answer overwrote the first: %v", err)
	}

	// The facts: the suggestion, then the confirmation. Neither leaves the
	// context, because a machine's opinion is not another service's input.
	pending, err := store.PendingFacts(p.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 2 ||
		pending[0].EventName != domain.EventMergeProposed ||
		pending[1].EventName != domain.EventMergeConfirmed {
		t.Fatalf("the facts are %+v", pending)
	}
	for _, record := range pending {
		publication, crosses, err := outbound.ToIntegrationEvent(p.A.Scope,
			outbound.Origin{Placement: "eu-west-1a", AuthorityEpoch: 1, TenantEpoch: 1}, "evt_1", record.Event)
		if err != nil {
			t.Fatalf("ToIntegrationEvent: %v", err)
		}
		if crosses {
			t.Errorf("a proposal fact was published to other contexts: %+v", publication.Envelope)
		}
	}
}

// TestTenantIsolationAProposalIsAnsweredOnlyInsideItsOwnTenant keeps the answer
// inside the tenant that was asked.
func TestTenantIsolationAProposalIsAnsweredOnlyInsideItsOwnTenant(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	svc := service(t, store, candidates{})

	proposed, err := svc.ProposeMerge(context.Background(), p.A.Context, proposeCommand(t))
	if err != nil {
		t.Fatalf("ProposeMerge: %v", err)
	}

	// Tenant B holds the same grants and knows the id. It still finds nothing.
	if _, err := svc.AnswerProposal(context.Background(), p.B.Context, application.AnswerProposalCommand{
		ProposalId: proposed.Id, Confirm: true,
	}); !application.IsNotFound(err) {
		t.Fatalf("tenant B answered tenant A's proposal: %v", err)
	}
	page, err := svc.ListProposals(context.Background(), p.B.Context, p.B.Tenant.String(), application.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 0 {
		t.Fatalf("tenant B sees %d of tenant A's proposals", len(page.Items))
	}

	// And tenant A's own answer still works, so the refusal above was isolation
	// rather than the proposal being broken.
	if _, err := svc.AnswerProposal(context.Background(), p.A.Context, application.AnswerProposalCommand{
		ProposalId: proposed.Id, Confirm: true,
	}); err != nil {
		t.Fatalf("tenant A could not answer its own proposal: %v", err)
	}
}
