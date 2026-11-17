package application

import (
	"context"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// DedupRunRepository is the authority for passes.
//
// Create and Save take the aggregate together with the events it produced and
// commit them in one atomic write: the decision and the fact that announces it
// cannot diverge, because there is no second write to fail. Delivery is at
// least once and consumers are idempotent; this port never promises otherwise.
type DedupRunRepository interface {
	Load(ctx context.Context, scope sk.DataScope, id domain.RunId) (*domain.DedupRun, error)
	Create(ctx context.Context, scope sk.DataScope, run *domain.DedupRun, events []domain.Event) error
	Save(ctx context.Context, scope sk.DataScope, run *domain.DedupRun, expected uint64, events []domain.Event) error
}

// ClusterRepository is the authority for recorded decisions.
//
// SaveAll writes a pass's clusters together, because a half-written set of
// clusters is a state where one article is in a cluster and its duplicate is
// not: the reader then sees both.
type ClusterRepository interface {
	Load(ctx context.Context, scope sk.DataScope, id domain.ClusterId) (domain.DuplicateCluster, error)
	SaveAll(ctx context.Context, scope sk.DataScope, clusters []domain.DuplicateCluster) error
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

// ClusterMember is one article revision inside a recorded duplicate cluster.
type ClusterMember struct {
	ArticleId string
	Revision  uint64
}

// ClusterView is the single-cluster read model returned by GetCluster.
type ClusterView struct {
	Id        string
	RunId     string
	Primary   ClusterMember
	Members   []ClusterMember
	MemberIds []string
	Size      int
	DecidedAt time.Time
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
