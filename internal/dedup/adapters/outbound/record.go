package outbound

import (
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Records are the storage shape. They hold primitives only: an aggregate is
// never stored, because a stored aggregate is one whose invariants were checked
// once, at write time, by whatever version of the code wrote it.
//
// Every record carries its tenant as a field as well as in its key. The field
// is not how a row is found; it is what a read asserts against, so a row that
// somehow arrived under the wrong key is refused rather than returned.

type runRecord struct {
	SchemaVersion  int
	TenantId       string
	RunId          string
	State          string
	ThresholdBits  int
	CandidateCount uint32
	ClusterIds     []string
	DuplicateCount uint32
	TerminalReason string
	Version        uint64
	AcceptedAt     time.Time
	UpdatedAt      time.Time
}

type memberRecord struct {
	ArticleId string
	Revision  uint64
}

type clusterRecord struct {
	SchemaVersion int
	TenantId      string
	ClusterId     string
	PrimaryId     string
	PrimaryRev    uint64
	Members       []memberRecord
	DecidedAt     time.Time
}

type proposalRecord struct {
	SchemaVersion int
	TenantId      string
	ProposalId    string
	LeftId        string
	LeftRevision  uint64
	RightId       string
	RightRevision uint64
	Model         string
	Rationale     string
	State         string
	DecidedBy     string
	ProposedAt    time.Time
	DecidedAt     time.Time
}

// reservationRecord is the uniqueness item that reserves one article for one
// cluster. It holds the owning cluster so that a commit re-presenting the
// same cluster is recognised as that cluster's own claim.
type reservationRecord struct {
	SchemaVersion int
	TenantId      string
	ArticleId     string
	ClusterId     string
}

// pointerRecord is an article's candidate pointer (backlog DKB-10): the
// revision whose candidate is current, and the sort key of that candidate's
// child item, so a newer revision can replace it by exact key.
type pointerRecord struct {
	SchemaVersion    int
	TenantId         string
	ArticleId        string
	Revision         uint64
	CandidateSortKey string
	LearnedAt        time.Time
}

// OutboxRecord is one fact awaiting relay, committed with the decision that
// made it true.
type OutboxRecord struct {
	SchemaVersion int
	TenantId      string
	Sequence      uint64
	EventName     string
	AggregateType string
	AggregateId   string
	Version       uint64
	OccurredAt    time.Time
	Event         domain.Event
}

func tenantOf(scope sk.DataScope) (string, error) {
	id, ok := scope.TenantId()
	if !ok {
		return "", ErrUnscoped
	}
	return id.String(), nil
}

func toRunRecord(scope sk.DataScope, run *domain.DedupRun) (runRecord, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return runRecord{}, err
	}
	ids := make([]string, 0, run.ClusterCount())
	for _, c := range run.Clusters() {
		ids = append(ids, c.String())
	}
	return runRecord{
		SchemaVersion: schemaVersion, TenantId: tenant, RunId: run.Id().String(),
		State: run.State().String(), ThresholdBits: run.Threshold().Bits(),
		CandidateCount: run.CandidateCount(), ClusterIds: ids, DuplicateCount: run.DuplicateCount(),
		TerminalReason: run.TerminalReason(), Version: run.Version(),
		AcceptedAt: run.AcceptedAt(), UpdatedAt: run.UpdatedAt(),
	}, nil
}

func fromRunRecord(scope sk.DataScope, r runRecord) (*domain.DedupRun, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return nil, err
	}
	if r.TenantId != tenant {
		return nil, &KeyError{detail: "a stored run names a different tenant than the scope it was read under"}
	}
	id, err := domain.ParseRunId(r.RunId)
	if err != nil {
		return nil, err
	}
	state, err := domain.ParseRunState(r.State)
	if err != nil {
		return nil, err
	}
	threshold, err := domain.NewThreshold(r.ThresholdBits)
	if err != nil {
		return nil, err
	}
	clusters := make([]domain.ClusterId, 0, len(r.ClusterIds))
	for _, raw := range r.ClusterIds {
		c, err := domain.ParseClusterId(raw)
		if err != nil {
			return nil, err
		}
		clusters = append(clusters, c)
	}
	return domain.RehydrateRun(scope, id, state, threshold, r.CandidateCount, clusters,
		r.DuplicateCount, r.TerminalReason, r.Version, r.AcceptedAt, r.UpdatedAt)
}

func toClusterRecord(scope sk.DataScope, c domain.DuplicateCluster) (clusterRecord, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return clusterRecord{}, err
	}
	members := make([]memberRecord, 0, c.Size())
	for _, m := range c.Members() {
		members = append(members, memberRecord{ArticleId: m.Id(), Revision: m.Revision()})
	}
	return clusterRecord{
		SchemaVersion: schemaVersion, TenantId: tenant, ClusterId: c.Id().String(),
		PrimaryId: c.Primary().Id(), PrimaryRev: c.Primary().Revision(),
		Members: members, DecidedAt: c.DecidedAt(),
	}, nil
}

func fromClusterRecord(scope sk.DataScope, r clusterRecord) (domain.DuplicateCluster, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return domain.DuplicateCluster{}, err
	}
	if r.TenantId != tenant {
		return domain.DuplicateCluster{}, &KeyError{detail: "a stored cluster names a different tenant than the scope it was read under"}
	}
	id, err := domain.ParseClusterId(r.ClusterId)
	if err != nil {
		return domain.DuplicateCluster{}, err
	}
	primary, err := domain.NewArticleRef(r.PrimaryId, r.PrimaryRev)
	if err != nil {
		return domain.DuplicateCluster{}, err
	}
	members := make([]domain.ArticleRef, 0, len(r.Members))
	for _, m := range r.Members {
		ref, err := domain.NewArticleRef(m.ArticleId, m.Revision)
		if err != nil {
			return domain.DuplicateCluster{}, err
		}
		members = append(members, ref)
	}
	return domain.RehydrateCluster(scope, id, primary, members, r.DecidedAt)
}

func toProposalRecord(scope sk.DataScope, p *domain.MergeProposal) (proposalRecord, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return proposalRecord{}, err
	}
	return proposalRecord{
		SchemaVersion: schemaVersion, TenantId: tenant, ProposalId: p.Id().String(),
		LeftId: p.Left().Id(), LeftRevision: p.Left().Revision(),
		RightId: p.Right().Id(), RightRevision: p.Right().Revision(),
		Model: p.Model(), Rationale: p.Rationale(), State: string(p.State()),
		DecidedBy: p.DecidedBy(), ProposedAt: p.ProposedAt(), DecidedAt: p.DecidedAt(),
	}, nil
}

// fromProposalRecord rebuilds a proposal, replaying the answer it already
// carries. The answer is replayed through Confirm/Reject rather than assigned,
// so a stored proposal cannot come back in a state the aggregate would refuse
// to reach.
func fromProposalRecord(scope sk.DataScope, r proposalRecord) (*domain.MergeProposal, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return nil, err
	}
	if r.TenantId != tenant {
		return nil, &KeyError{detail: "a stored proposal names a different tenant than the scope it was read under"}
	}
	id, err := domain.ParseClusterId(r.ProposalId)
	if err != nil {
		return nil, err
	}
	left, err := domain.NewArticleRef(r.LeftId, r.LeftRevision)
	if err != nil {
		return nil, err
	}
	right, err := domain.NewArticleRef(r.RightId, r.RightRevision)
	if err != nil {
		return nil, err
	}
	p, err := domain.ProposeMerge(scope, id, left, right, r.Model, r.Rationale, r.ProposedAt)
	if err != nil {
		return nil, err
	}
	switch domain.ProposalState(r.State) {
	case domain.ProposalOpen:
		return p, nil
	case domain.ProposalConfirmed:
		return p, p.Confirm(r.DecidedBy, r.DecidedAt)
	case domain.ProposalRejected:
		return p, p.Reject(r.DecidedBy, r.DecidedAt)
	default:
		return nil, &KeyError{detail: "a stored proposal is in no known state"}
	}
}
