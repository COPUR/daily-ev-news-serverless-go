package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func proposal(t *testing.T, scope sk.DataScope) *domain.MergeProposal {
	t.Helper()
	id, err := domain.ParseClusterId("dcl_2m9q4x7k3b8vn5htgpr61z")
	if err != nil {
		t.Fatal(err)
	}
	left, err := domain.NewArticleRef(articleId(1), 1)
	if err != nil {
		t.Fatal(err)
	}
	right, err := domain.NewArticleRef(articleId(2), 1)
	if err != nil {
		t.Fatal(err)
	}
	p, err := domain.ProposeMerge(scope, id, left, right, "local/qwen", "both describe the same corridor opening", t0)
	if err != nil {
		t.Fatalf("ProposeMerge: %v", err)
	}
	return p
}

// A model proposes; a human decides. There is deliberately no path from a
// suggestion to a cluster that does not pass through a person's answer.
func TestAModelMayProposeButNeverDecide(t *testing.T) {
	p := tenanttest.Paired(t)
	left := candidate(t, 1, "https://a.example.com/1", "Corridor opens", "Body one.", t0)
	right := candidate(t, 2, "https://b.example.com/2", "Corridor opens", "Body two.", t0.Add(time.Hour))

	open := proposal(t, p.A.Scope)
	if open.State() != domain.ProposalOpen {
		t.Fatalf("state = %s, want OPEN", open.State())
	}
	if _, err := open.AsCluster(left, right, t0); !errors.Is(err, domain.ErrModelMayNotDecide) {
		t.Errorf("an unanswered proposal became a cluster: %v", err)
	}
	if err := open.Confirm("", t0); !errors.Is(err, domain.ErrModelMayNotDecide) {
		t.Errorf("a merge was confirmed by nobody: %v", err)
	}
	if err := open.Confirm("editor-7", t0); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if open.DecidedBy() != "editor-7" || open.State() != domain.ProposalConfirmed || open.DecidedAt().IsZero() {
		t.Errorf("the confirmation was not recorded: %+v", open)
	}
	cluster, err := open.AsCluster(left, right, t0)
	if err != nil {
		t.Fatalf("AsCluster: %v", err)
	}
	if cluster.Size() != 2 || cluster.Primary().Id() != left.Ref().Id() {
		t.Errorf("the confirmed cluster is wrong: size=%d primary=%s", cluster.Size(), cluster.Primary().Id())
	}
}

// A rejected proposal stays rejected, and an answered one is never answered
// twice: a second answer would quietly overwrite the first.
func TestAnAnsweredProposalIsNotAnsweredAgain(t *testing.T) {
	p := tenanttest.Paired(t)
	rejected := proposal(t, p.A.Scope)
	if err := rejected.Reject("editor-7", t0); err != nil {
		t.Fatal(err)
	}
	if err := rejected.Confirm("editor-9", t0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Errorf("a rejected proposal was confirmed: %v", err)
	}
	left := candidate(t, 1, "https://a.example.com/1", "Corridor opens", "Body one.", t0)
	right := candidate(t, 2, "https://b.example.com/2", "Corridor opens", "Body two.", t0.Add(time.Hour))
	if _, err := rejected.AsCluster(left, right, t0); !errors.Is(err, domain.ErrModelMayNotDecide) {
		t.Errorf("a rejected proposal became a cluster: %v", err)
	}
	if err := rejected.Reject("", t0); err == nil {
		t.Error("a rejection by nobody was accepted")
	}
}

// A confirmation is bound to the exact revisions it was made about. An article
// that moved on is a different question.
func TestAConfirmationIsBoundToTheRevisionsItAnswered(t *testing.T) {
	p := tenanttest.Paired(t)
	confirmed := proposal(t, p.A.Scope)
	if err := confirmed.Confirm("editor-7", t0); err != nil {
		t.Fatal(err)
	}
	movedOn, err := domain.NewArticleRef(articleId(1), 2)
	if err != nil {
		t.Fatal(err)
	}
	revised, err := domain.NewCandidate(movedOn, mustUrl(t, "https://a.example.com/1"), domain.ComputeFingerprint("Corridor opens", "Body one."), t0)
	if err != nil {
		t.Fatal(err)
	}
	right := candidate(t, 2, "https://b.example.com/2", "Corridor opens", "Body two.", t0.Add(time.Hour))
	if _, err := confirmed.AsCluster(revised, right, t0); !errors.Is(err, domain.ErrInvalidMember) {
		t.Errorf("a confirmation was applied to a revision it did not answer: %v", err)
	}
}

// A proposal names the model that made it and two distinct articles, and is
// tenant-owned like every other decision here.
func TestAProposalIsWellFormedAndTenantOwned(t *testing.T) {
	p := tenanttest.Paired(t)
	id, _ := domain.ParseClusterId("dcl_2m9q4x7k3b8vn5htgpr61z")
	left, _ := domain.NewArticleRef(articleId(1), 1)
	right, _ := domain.NewArticleRef(articleId(2), 1)

	if _, err := domain.ProposeMerge(p.A.Scope, id, left, right, "", "because", t0); !errors.Is(err, domain.ErrModelMayNotDecide) {
		t.Error("a proposal with no model was accepted")
	}
	if _, err := domain.ProposeMerge(p.A.Scope, id, left, left, "local/qwen", "because", t0); !errors.Is(err, domain.ErrInvalidMember) {
		t.Error("a proposal merging an article with itself was accepted")
	}
	if _, err := domain.ProposeMerge(sk.PlatformScope(), id, left, right, "local/qwen", "because", t0); !errors.Is(err, domain.ErrInvalidScope) {
		t.Error("a proposal was made under the platform scope")
	}
	if _, err := domain.ProposeMerge(p.A.Scope, domain.ClusterId{}, left, right, "local/qwen", "because", t0); !errors.Is(err, domain.ErrInvalidId) {
		t.Error("a proposal with no id was accepted")
	}
	good := proposal(t, p.A.Scope)
	if good.Model() != "local/qwen" || good.Rationale() == "" || good.Scope().Equal(p.B.Scope) ||
		good.Left().Id() == good.Right().Id() || good.ProposedAt().IsZero() || good.Id().IsZero() {
		t.Errorf("a well-formed proposal does not report itself: %+v", good)
	}
}

func mustUrl(t *testing.T, raw string) domain.CanonicalUrl {
	t.Helper()
	u, err := domain.Canonicalize(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}
