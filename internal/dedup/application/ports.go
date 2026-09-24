package application

import (
	"context"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// DedupRunRepository is the authority for passes, and the only writer of the
// clusters a pass decides.
//
// Every write takes the aggregate together with the events it produced and
// commits them in one atomic write: the decision and the fact that announces it
// cannot diverge, because there is no second write to fail. Delivery is at
// least once and consumers are idempotent; this port never promises otherwise.
//
// SaveCompleted is that rule applied to a pass's end. The run's transition to
// COMPLETED, every cluster it decided with each member's reservation, and the
// events (each ClusterFormed and the RunCompleted) are one write, checked
// against the version the run was read at. An implementation validates all of
// it before it applies any of it: on any refusal nothing is stored, so a
// cluster never exists without the fact that announces it, and a pass never
// looks completed without the clusters it names. A cluster is never written any
// other way.
type DedupRunRepository interface {
	Load(ctx context.Context, scope sk.DataScope, id domain.RunId) (*domain.DedupRun, error)
	Create(ctx context.Context, scope sk.DataScope, run *domain.DedupRun, events []domain.Event) error
	Save(ctx context.Context, scope sk.DataScope, run *domain.DedupRun, expected uint64, events []domain.Event) error
	SaveCompleted(ctx context.Context, scope sk.DataScope, run *domain.DedupRun, expected uint64,
		clusters []domain.DuplicateCluster, events []domain.Event) error
}

// ClusterRepository reads recorded decisions.
//
// It has no write. A pass's clusters are committed by
// [DedupRunRepository.SaveCompleted] together with the run that decided them
// and the facts that announce them, because a set of clusters written on its
// own is a decision that no fact announces and no completed pass explains.
type ClusterRepository interface {
	Load(ctx context.Context, scope sk.DataScope, id domain.ClusterId) (domain.DuplicateCluster, error)
	List(ctx context.Context, scope sk.DataScope, page PageRequest) (ClusterPage, error)
}

// MergeProposalRepository is the authority for a model's open questions.
type MergeProposalRepository interface {
	Load(ctx context.Context, scope sk.DataScope, id domain.ClusterId) (*domain.MergeProposal, error)
	Create(ctx context.Context, scope sk.DataScope, proposal *domain.MergeProposal, events []domain.Event) error
	Save(ctx context.Context, scope sk.DataScope, proposal *domain.MergeProposal, events []domain.Event) error
	List(ctx context.Context, scope sk.DataScope, page PageRequest) (ProposalPage, error)
}

// CandidatePool is where this context keeps the articles it may compare.
//
// Offer is idempotent on the article: delivery is at least once, and the same
// article offered twice is one candidate, not two that would trivially cluster
// with each other.
//
// It is declared here rather than in the inbound adapter that calls it, because
// an outbound adapter implements it. Two sibling adapters that imported each
// other would be one adapter with two entry points.
type CandidatePool interface {
	Offer(ctx context.Context, scope sk.DataScope, candidate domain.Candidate) error
}

// CandidateSource supplies the articles one pass compares.
//
// It is a port rather than a query this context writes, because the articles
// belong to Content. This context reads a projection of them reduced to what
// the decision uses, and it takes a bounded count so a pass stays a pass.
type CandidateSource interface {
	Candidates(ctx context.Context, scope sk.DataScope, limit int) ([]domain.Candidate, error)
}

// PageRequest bounds a listing. The limit is clamped by the service, so a
// caller cannot ask for an unbounded scan.
type PageRequest struct {
	Limit  int
	Cursor string
}

// ClusterPage is one page of recorded decisions.
type ClusterPage struct {
	Items      []ClusterSummary
	NextCursor string
}

// ClusterSummary is the read projection of a decision: which articles are one
// story, and which is the one to use.
type ClusterSummary struct {
	Id        string
	PrimaryId string
	MemberIds []string
	Size      int
}

// ProposalPage is one page of open questions.
type ProposalPage struct {
	Items      []ProposalSummary
	NextCursor string
}

// ProposalSummary is a model's suggestion as an editor sees it. The model and
// the state are on it so a reader never mistakes a suggestion for a decision.
type ProposalSummary struct {
	Id        string
	LeftId    string
	RightId   string
	Model     string
	Rationale string
	State     string
	DecidedBy string
}

// RunResult is what a completed pass reports back.
type RunResult struct {
	RunId          string
	State          string
	ThresholdBits  int
	CandidateCount uint32
	ClusterCount   uint32
	DuplicateCount uint32
}
