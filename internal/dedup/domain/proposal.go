package domain

import (
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// A model is useful here precisely where the deterministic rules are weakest:
// two articles that are plainly the same story to a reader and six bits apart
// to a fingerprint. So a model may look at the pairs the rules left alone and
// say so.
//
// It may not merge them. The deterministic clusters are the decision; a
// proposal is a question put to a human, and it becomes a cluster only when one
// answers. That is why Confirm takes an actor and there is no method that turns
// a proposal into a cluster without one.

// ProposalState is where a model's suggestion sits.
type ProposalState string

const (
	// ProposalOpen has been made and not yet answered.
	ProposalOpen ProposalState = "OPEN"
	// ProposalConfirmed was accepted by a human.
	ProposalConfirmed ProposalState = "CONFIRMED"
	// ProposalRejected was declined by a human.
	ProposalRejected ProposalState = "REJECTED"
)

// MergeProposal is a model's suggestion that two articles are one story.
type MergeProposal struct {
	scope      sk.DataScope
	id         ClusterId
	left       ArticleRef
	right      ArticleRef
	model      string
	rationale  string
	state      ProposalState
	decidedBy  string
	proposedAt time.Time
	decidedAt  time.Time
}

// ProposeMerge records a model's suggestion.
//
// The two articles must be distinct, and the proposal names the model that made
// it, so a later reader can tell a machine's opinion from a person's.
func ProposeMerge(scope sk.DataScope, id ClusterId, left, right ArticleRef, model, rationale string, now time.Time) (*MergeProposal, error) {
	if err := requireTenantScope(scope); err != nil {
		return nil, err
	}
	if id.IsZero() {
		return nil, newError(CodeInvalidId, "a proposal needs an id")
	}
	if left.IsZero() || right.IsZero() {
		return nil, newError(CodeInvalidMember, "a proposal names two articles")
	}
	if left.Id() == right.Id() {
		return nil, newError(CodeInvalidMember, "a proposal names two distinct articles")
	}
	if model == "" {
		return nil, newError(CodeModelMayNotDecide,
			"a proposal names the model that made it, so a later reader can tell a machine's opinion from a person's")
	}
	return &MergeProposal{
		scope: scope, id: id, left: left, right: right, model: model, rationale: rationale,
		state: ProposalOpen, proposedAt: now.UTC(),
	}, nil
}

func (p *MergeProposal) Scope() sk.DataScope   { return p.scope }
func (p *MergeProposal) Id() ClusterId         { return p.id }
func (p *MergeProposal) Left() ArticleRef      { return p.left }
func (p *MergeProposal) Right() ArticleRef     { return p.right }
func (p *MergeProposal) Model() string         { return p.model }
func (p *MergeProposal) Rationale() string     { return p.rationale }
func (p *MergeProposal) State() ProposalState  { return p.state }
func (p *MergeProposal) DecidedBy() string     { return p.decidedBy }
func (p *MergeProposal) ProposedAt() time.Time { return p.proposedAt }
func (p *MergeProposal) DecidedAt() time.Time  { return p.decidedAt }

// Confirm accepts the proposal. It takes the human who accepted it, because a
// proposal that could be confirmed without naming one would be a model
// deciding through a longer route.
func (p *MergeProposal) Confirm(actor string, now time.Time) error {
	if actor == "" {
		return newError(CodeModelMayNotDecide,
			"confirming a merge names the human who confirmed it; without one this is a model deciding")
	}
	return p.decide(ProposalConfirmed, actor, now)
}

// Reject declines the proposal, also by a named human.
func (p *MergeProposal) Reject(actor string, now time.Time) error {
	if actor == "" {
		return newError(CodeModelMayNotDecide, "rejecting a merge names the human who rejected it")
	}
	return p.decide(ProposalRejected, actor, now)
}

func (p *MergeProposal) decide(to ProposalState, actor string, now time.Time) error {
	if p.state != ProposalOpen {
		return newError(CodeIllegalTransition,
			"the proposal was already answered; a second answer is refused rather than overwriting the first")
	}
	p.state = to
	p.decidedBy = actor
	p.decidedAt = now.UTC()
	return nil
}

// AsCluster turns a confirmed proposal into a cluster.
//
// It refuses an open or rejected one. There is deliberately no path from a
// proposal to a cluster that does not pass through a human's answer.
func (p *MergeProposal) AsCluster(left, right Candidate, now time.Time) (DuplicateCluster, error) {
	if p.state != ProposalConfirmed {
		return DuplicateCluster{}, newError(CodeModelMayNotDecide,
			"only a confirmed proposal becomes a cluster; a model's suggestion is not a decision")
	}
	if !left.Ref().Equal(p.left) || !right.Ref().Equal(p.right) {
		return DuplicateCluster{}, newError(CodeInvalidMember,
			"the candidates are not the exact revisions the proposal was confirmed about")
	}
	return NewCluster(p.scope, p.id, []Candidate{left, right}, now)
}
