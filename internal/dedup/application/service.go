package application

import (
	"context"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Listings and passes are bounded here, not trusted from the caller.
const (
	DefaultPageLimit      = 25
	MaxPageLimit          = 100
	DefaultCandidateLimit = 200
)

// The grants this context requires, from the grant register in the tenant
// access implementation plan. A read grant never implies a write grant.
const (
	// GrantRead lists recorded decisions and open questions.
	GrantRead sk.Grant = "pipeline:read"
	// GrantRun starts a pass and records a model's suggestion. Both are machine
	// work: neither decides anything a person has to stand behind.
	GrantRun sk.Grant = "pipeline:run"
	// GrantReview answers a suggestion. Merging two articles changes what
	// readers see, so it is an editorial act and carries the editorial grant.
	GrantReview sk.Grant = "editorial:review"
)

// Service is the Duplicate resolution use-case layer. It orchestrates; the
// decisions live in the aggregates.
type Service struct {
	runs       DedupRunRepository
	clusters   ClusterRepository
	proposals  MergeProposalRepository
	candidates CandidateSource
	clock      sk.Clock
	ids        sk.IdGenerator
}

// NewService wires the ports. Nothing request-, user- or tenant-specific is
// held here: one Service serves every tenant and the scope arrives per call.
func NewService(
	runs DedupRunRepository, clusters ClusterRepository, proposals MergeProposalRepository,
	candidates CandidateSource, clock sk.Clock, ids sk.IdGenerator,
) (*Service, error) {
	switch {
	case runs == nil:
		return nil, newError(CodeMisconfigured, "the run repository port is not wired")
	case clusters == nil:
		return nil, newError(CodeMisconfigured, "the cluster repository port is not wired")
	case proposals == nil:
		return nil, newError(CodeMisconfigured, "the merge proposal repository port is not wired")
	case candidates == nil:
		return nil, newError(CodeMisconfigured, "the candidate source port is not wired")
	case clock == nil:
		return nil, newError(CodeMisconfigured, "no clock was injected")
	case ids == nil:
		return nil, newError(CodeMisconfigured, "no id generator was injected")
	}
	return &Service{runs: runs, clusters: clusters, proposals: proposals, candidates: candidates, clock: clock, ids: ids}, nil
}

// scopeFor derives the scope for one call and checks the grant it needs. It is
// the only place a scope enters the use cases.
//
// A missing grant is refused exactly like a failed admission, so a caller
// cannot tell "you are not in this tenant" from "you are, but you lack this
// capability" and learn its own membership by comparing errors.
func (s *Service) scopeFor(tctx sk.TenantContext, asserted string, required sk.Grant) (sk.DataScope, error) {
	scope := tctx.Scope()
	if err := scope.Validate(); err != nil {
		return sk.DataScope{}, wrapError(CodeNotAdmitted, err, "the request carries no admitted tenant context")
	}
	if !scope.IsTenant() {
		return sk.DataScope{}, newError(CodeNotAdmitted, "duplicate decisions are tenant-owned; a platform context cannot act here")
	}
	if asserted != "" {
		if err := tctx.AssertTenant(asserted); err != nil {
			return sk.DataScope{}, wrapError(CodeNotAdmitted, err, "the tenant asserted by the caller does not match the admitted tenant")
		}
	}
	// A system principal holds no membership and so no grant; its authority is
	// the service allowlist. It is still confined to the scope it names.
	if !tctx.IsSystem() && !tctx.HasGrant(required) {
		return sk.DataScope{}, newError(CodeNotAdmitted, "the admitted membership does not carry the %s grant", required)
	}
	return scope, nil
}

// RunDedup performs one bounded pass and records what it decided.
//
// The clustering itself is a pure function of the candidates and the threshold,
// so two passes over the same inputs produce the same clusters and the same
// primaries. This method's job is to fix the inputs, bound them, and commit the
// result with the facts in one write.
func (s *Service) RunDedup(ctx context.Context, tctx sk.TenantContext, cmd RunDedupCommand) (RunResult, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantRun)
	if err != nil {
		return RunResult{}, err
	}
	now := s.clock.Now()

	threshold, err := s.threshold(cmd)
	if err != nil {
		return RunResult{}, err
	}
	raw := cmd.RunId
	if raw == "" {
		raw = "drn_" + s.ids.NewId()
	}
	id, err := domain.ParseRunId(raw)
	if err != nil {
		return RunResult{}, wrapError(CodeInvalidCommand, err, "the command names no valid run id")
	}

	run, events, err := domain.AcceptRun(scope, id, threshold, now)
	if err != nil {
		return RunResult{}, s.translate(err, "the pass was not admitted")
	}
	if err := s.runs.Create(ctx, scope, run, events); err != nil {
		return RunResult{}, s.translate(err, "the pass could not be recorded")
	}

	limit := cmd.CandidateLimit
	if limit <= 0 || limit > domain.MaxCandidatesPerRun {
		limit = DefaultCandidateLimit
	}
	loaded, err := s.candidates.Candidates(ctx, scope, limit)
	if err != nil {
		return s.abandon(ctx, scope, run, domain.FailureCandidatesUnreadable, now)
	}
	started, err := run.Start(uint32(len(loaded)), now)
	if err != nil {
		return RunResult{}, s.translate(err, "the pass could not begin")
	}
	if err := s.runs.Save(ctx, scope, run, run.Version()-1, started); err != nil {
		return RunResult{}, s.translate(err, "the pass could not be recorded")
	}

	clusters, err := domain.Cluster(scope, loaded, threshold, s.clusterIds, now)
	if err != nil {
		return s.abandon(ctx, scope, run, domain.FailureCompareFailed, now)
	}
	for i := range clusters {
		withRun, err := clusters[i].WithRunId(run.Id())
		if err != nil {
			return s.abandon(ctx, scope, run, domain.FailureCompareFailed, now)
		}
		clusters[i] = withRun
	}
	if err := s.clusters.SaveAll(ctx, scope, clusters); err != nil {
		return s.abandon(ctx, scope, run, domain.FailureStoreFailed, now)
	}

	completed, err := run.Complete(clusters, now)
	if err != nil {
		return RunResult{}, s.translate(err, "the pass could not be closed")
	}
	if err := s.runs.Save(ctx, scope, run, run.Version()-1, completed); err != nil {
		return RunResult{}, s.translate(err, "the pass could not be closed")
	}
	return resultOf(run), nil
}

// abandon closes a pass that decided nothing, recording why. A pass that simply
// stopped, leaving no terminal record, would look indistinguishable from one
// still running.
func (s *Service) abandon(ctx context.Context, scope sk.DataScope, run *domain.DedupRun, reason domain.FailureReason, now time.Time) (RunResult, error) {
	events, err := run.Fail(reason, now)
	if err != nil {
		return RunResult{}, s.translate(err, "the pass could not be closed")
	}
	if err := s.runs.Save(ctx, scope, run, run.Version()-1, events); err != nil {
		return RunResult{}, s.translate(err, "the failure could not be recorded")
	}
	return resultOf(run), newError(CodeRefused, "the pass stopped without deciding: %s", reason)
}

func (s *Service) threshold(cmd RunDedupCommand) (domain.Threshold, error) {
	bits := domain.DefaultThresholdBits
	if cmd.HasThreshold {
		bits = cmd.ThresholdBits
	}
	threshold, err := domain.NewThreshold(bits)
	if err != nil {
		return domain.Threshold{}, wrapError(CodeInvalidCommand, err, "the requested threshold is not one this platform will decide under")
	}
	return threshold, nil
}

// GetRun reads one pass.
func (s *Service) GetRun(ctx context.Context, tctx sk.TenantContext, assertedTenant, runId string) (RunResult, error) {
	scope, err := s.scopeFor(tctx, assertedTenant, GrantRead)
	if err != nil {
		return RunResult{}, err
	}
	id, err := domain.ParseRunId(runId)
	if err != nil {
		return RunResult{}, wrapError(CodeInvalidCommand, err, "the request names no valid run id")
	}
	run, err := s.runs.Load(ctx, scope, id)
	if err != nil {
		return RunResult{}, s.translate(err, "the pass could not be read")
	}
	return resultOf(run), nil
}

// ListClusters pages a tenant's recorded decisions.
func (s *Service) ListClusters(ctx context.Context, tctx sk.TenantContext, assertedTenant string, page PageRequest) (ClusterPage, error) {
	scope, err := s.scopeFor(tctx, assertedTenant, GrantRead)
	if err != nil {
		return ClusterPage{}, err
	}
	out, err := s.clusters.List(ctx, scope, clamp(page))
	if err != nil {
		return ClusterPage{}, s.translate(err, "the decisions could not be listed")
	}
	return out, nil
}

// GetCluster reads one recorded decision.
func (s *Service) GetCluster(ctx context.Context, tctx sk.TenantContext, assertedTenant, clusterId string) (ClusterView, error) {
	scope, err := s.scopeFor(tctx, assertedTenant, GrantRead)
	if err != nil {
		return ClusterView{}, err
	}
	id, err := domain.ParseClusterId(clusterId)
	if err != nil {
		return ClusterView{}, wrapError(CodeInvalidCommand, err, "the request names no valid cluster id")
	}
	cluster, err := s.clusters.Load(ctx, scope, id)
	if err != nil {
		return ClusterView{}, s.translate(err, "the cluster could not be read")
	}
	// Defence in depth: refuse an adapter that returned another tenant's cluster.
	if !cluster.Scope().Equal(scope) {
		return ClusterView{}, newError(CodeNotFound, "the loaded cluster does not belong to the admitted scope")
	}
	return viewOf(cluster), nil
}

// ListProposals pages the questions a model has left open.
func (s *Service) ListProposals(ctx context.Context, tctx sk.TenantContext, assertedTenant string, page PageRequest) (ProposalPage, error) {
	scope, err := s.scopeFor(tctx, assertedTenant, GrantRead)
	if err != nil {
		return ProposalPage{}, err
	}
	out, err := s.proposals.List(ctx, scope, clamp(page))
	if err != nil {
		return ProposalPage{}, s.translate(err, "the proposals could not be listed")
	}
	return out, nil
}

// ProposeMerge records a model's suggestion. It is explicitly not a merge.
func (s *Service) ProposeMerge(ctx context.Context, tctx sk.TenantContext, cmd ProposeMergeCommand) (ProposalSummary, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantRun)
	if err != nil {
		return ProposalSummary{}, err
	}
	now := s.clock.Now()

	raw := cmd.ProposalId
	if raw == "" {
		raw = "dcl_" + s.ids.NewId()
	}
	id, err := domain.ParseClusterId(raw)
	if err != nil {
		return ProposalSummary{}, wrapError(CodeInvalidCommand, err, "the command names no valid proposal id")
	}
	left, err := domain.NewArticleRef(cmd.LeftId, cmd.LeftRevision)
	if err != nil {
		return ProposalSummary{}, wrapError(CodeInvalidCommand, err, "the command names no valid first article")
	}
	right, err := domain.NewArticleRef(cmd.RightId, cmd.RightRevision)
	if err != nil {
		return ProposalSummary{}, wrapError(CodeInvalidCommand, err, "the command names no valid second article")
	}

	proposal, err := domain.ProposeMerge(scope, id, left, right, cmd.Model, cmd.Rationale, now)
	if err != nil {
		return ProposalSummary{}, s.translate(err, "the suggestion was refused")
	}
	events := []domain.Event{domain.NewMergeProposed(proposal, now)}
	if err := s.proposals.Create(ctx, scope, proposal, events); err != nil {
		return ProposalSummary{}, s.translate(err, "the suggestion could not be recorded")
	}
	return summaryOf(proposal), nil
}

// AnswerProposal records a person's answer and, on a confirmation, the merge.
//
// A system principal is refused here, and that refusal is the rule the whole
// context exists to keep: a machine may propose, and only a person may answer.
// The actor is the admitted subject rather than a field in the command, so a
// worker cannot record an answer as though a person gave it.
func (s *Service) AnswerProposal(ctx context.Context, tctx sk.TenantContext, cmd AnswerProposalCommand) (ProposalSummary, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantReview)
	if err != nil {
		return ProposalSummary{}, err
	}
	if tctx.IsSystem() {
		return ProposalSummary{}, newError(CodeModelMayNotDecide,
			"answering a merge proposal is a person's decision; a service principal has no grant that permits it")
	}
	actor := tctx.Subject()
	if actor == "" {
		return ProposalSummary{}, newError(CodeModelMayNotDecide,
			"answering a merge proposal names the person who answered; this context names nobody")
	}
	now := s.clock.Now()

	id, err := domain.ParseClusterId(cmd.ProposalId)
	if err != nil {
		return ProposalSummary{}, wrapError(CodeInvalidCommand, err, "the command names no valid proposal id")
	}
	proposal, err := s.proposals.Load(ctx, scope, id)
	if err != nil {
		return ProposalSummary{}, s.translate(err, "the proposal could not be read")
	}

	if cmd.Confirm {
		err = proposal.Confirm(actor, now)
	} else {
		err = proposal.Reject(actor, now)
	}
	if err != nil {
		return ProposalSummary{}, s.translate(err, "the answer was refused")
	}

	events := []domain.Event{domain.NewMergeAnswered(proposal, now)}
	if err := s.proposals.Save(ctx, scope, proposal, events); err != nil {
		return ProposalSummary{}, s.translate(err, "the answer could not be recorded")
	}
	return summaryOf(proposal), nil
}

// clusterIds mints identifiers for the clusters one pass forms. It is a method
// rather than a closure over the generator so the grammar is asserted in one
// place: a cluster id that failed its own grammar would be a key nobody can
// look up.
func (s *Service) clusterIds() (domain.ClusterId, error) {
	id, err := domain.ParseClusterId("dcl_" + s.ids.NewId())
	if err != nil {
		return domain.ClusterId{}, wrapError(CodeRefused, err, "the id generator produced an identifier outside the grammar")
	}
	return id, nil
}

func clamp(page PageRequest) PageRequest {
	if page.Limit <= 0 {
		page.Limit = DefaultPageLimit
	}
	if page.Limit > MaxPageLimit {
		page.Limit = MaxPageLimit
	}
	return page
}

func resultOf(run *domain.DedupRun) RunResult {
	return RunResult{
		RunId:          run.Id().String(),
		State:          run.State().String(),
		ThresholdBits:  run.Threshold().Bits(),
		CandidateCount: run.CandidateCount(),
		ClusterCount:   run.ClusterCount(),
		DuplicateCount: run.DuplicateCount(),
	}
}

func viewOf(c domain.DuplicateCluster) ClusterView {
	rawMembers := c.Members()
	members := make([]ClusterMember, 0, len(rawMembers))
	memberIds := make([]string, 0, len(rawMembers))
	for _, m := range rawMembers {
		members = append(members, ClusterMember{ArticleId: m.Id(), Revision: m.Revision()})
		memberIds = append(memberIds, m.Id())
	}
	return ClusterView{
		Id:        c.Id().String(),
		RunId:     c.RunId().String(),
		Primary:   ClusterMember{ArticleId: c.Primary().Id(), Revision: c.Primary().Revision()},
		Members:   members,
		MemberIds: memberIds,
		Size:      c.Size(),
		DecidedAt: c.DecidedAt(),
	}
}

func summaryOf(p *domain.MergeProposal) ProposalSummary {
	return ProposalSummary{
		Id:        p.Id().String(),
		LeftId:    p.Left().Id(),
		RightId:   p.Right().Id(),
		Model:     p.Model(),
		Rationale: p.Rationale(),
		State:     string(p.State()),
		DecidedBy: p.DecidedBy(),
	}
}

// translate turns a domain refusal or a port failure into a use-case error.
// A refusal keeps its reason; anything else becomes a generic refusal rather
// than leaking a storage detail to a caller.
func (s *Service) translate(err error, detail string) error {
	var applicationError *Error
	if asError(err, &applicationError) {
		return err
	}
	var domainError *domain.Error
	if asDomainError(err, &domainError) {
		switch domainError.Code {
		case domain.CodeModelMayNotDecide:
			return wrapError(CodeModelMayNotDecide, err, "%s", detail)
		case domain.CodeVersionConflict:
			return wrapError(CodeVersionConflict, err, "%s", detail)
		case domain.CodeIllegalTransition:
			// Every illegal transition in this context means the aggregate
			// moved on since the caller read it: a proposal already answered,
			// a pass already closed. A caller retrying a stale intent deserves
			// a conflict rather than a generic refusal.
			return wrapError(CodeVersionConflict, err, "%s", detail)
		case domain.CodeInvalidScope:
			return wrapError(CodeNotAdmitted, err, "%s", detail)
		default:
			return wrapError(CodeRefused, err, "%s", detail)
		}
	}
	return wrapError(CodeRefused, err, "%s", detail)
}
