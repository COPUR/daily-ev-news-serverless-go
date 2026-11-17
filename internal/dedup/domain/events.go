package domain

import (
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Event is a fact this context produces. Every event carries its scope, so a
// consumer never infers which tenant a fact belongs to from a queue it happens
// to trust.
type Event interface {
	EventName() string
	Scope() sk.DataScope
	AggregateType() string
	AggregateId() string
	AggregateVersion() uint64
	OccurredAt() time.Time
}

type eventBase struct {
	name          string
	scope         sk.DataScope
	aggregateType string
	aggregate     string
	version       uint64
	at            time.Time
}

func (e eventBase) EventName() string        { return e.name }
func (e eventBase) Scope() sk.DataScope      { return e.scope }
func (e eventBase) AggregateType() string    { return e.aggregateType }
func (e eventBase) AggregateId() string      { return e.aggregate }
func (e eventBase) AggregateVersion() uint64 { return e.version }
func (e eventBase) OccurredAt() time.Time    { return e.at }

// Event names. Adding a field is a minor change; removing or re-meaning one
// needs a new major version and a new name.
const (
	EventRunAccepted  = "dedup.run.accepted.v1"
	EventRunStarted   = "dedup.run.started.v1"
	EventRunCompleted = "dedup.run.completed.v1"
	EventRunFailed    = "dedup.run.failed.v1"

	EventClusterFormed  = "dedup.cluster.formed.v1"
	EventMergeProposed  = "dedup.merge.proposed.v1"
	EventMergeConfirmed = "dedup.merge.confirmed.v1"
	EventMergeRejected  = "dedup.merge.rejected.v1"
)

// Aggregate type names, carried on every fact so one stream stays readable.
const (
	AggregateRun      = "DedupRun"
	AggregateCluster  = "DuplicateCluster"
	AggregateProposal = "MergeProposal"
)

// RunAccepted records a pass admitted under a stated threshold. The threshold
// is on the fact because a cluster is only reproducible if the policy that
// produced it is recorded alongside it.
type RunAccepted struct {
	eventBase
	ThresholdBits int
}

// RunStarted records that comparison began.
type RunStarted struct {
	eventBase
}

// RunCompleted is the fact other contexts consume: EVT-DED-001. It carries
// counts rather than membership, because a consumer that needs the membership
// reads the clusters it names.
type RunCompleted struct {
	eventBase
	ThresholdBits  int
	CandidateCount uint32
	ClusterCount   uint32
	DuplicateCount uint32
}

// RunFailed records a pass that stopped, and why. It carries the threshold the
// pass was admitted under and the candidates it had loaded (0 if it stopped
// before loading any), so a failure is announced with the same policy record
// as a completion. It decided nothing, so it carries no cluster counts.
type RunFailed struct {
	eventBase
	Reason         FailureReason
	ThresholdBits  int
	CandidateCount uint32
}

// ClusterFormed records one decision: these articles are one story and this is
// the one to use.
type ClusterFormed struct {
	eventBase
	RunId   string
	Primary ArticleRef
	Members []ArticleRef
}

// MergeProposed records that a model suggested a merge the rules did not make.
// It is explicitly a question, not a decision, and names the model that asked.
type MergeProposed struct {
	eventBase
	Model     string
	Rationale string
	Left      ArticleRef
	Right     ArticleRef
}

// MergeAnswered records a human's answer to a proposal. The actor is on the
// fact because "who decided this" is the question an audit asks first.
type MergeAnswered struct {
	eventBase
	Confirmed bool
	DecidedBy string
	Left      ArticleRef
	Right     ArticleRef
}

// NewMergeProposed builds the fact that a model asked a question. The version
// is one: a proposal is answered, never revised.
func NewMergeProposed(p *MergeProposal, at time.Time) MergeProposed {
	return MergeProposed{
		eventBase: eventBase{
			name: EventMergeProposed, scope: p.Scope(), aggregateType: AggregateProposal,
			aggregate: p.Id().String(), version: 1, at: at.UTC(),
		},
		Model: p.Model(), Rationale: p.Rationale(), Left: p.Left(), Right: p.Right(),
	}
}

// NewMergeAnswered builds the fact that a person answered. The name on it is
// the person's, which is the point: an audit asks who decided before it asks
// what was decided.
func NewMergeAnswered(p *MergeProposal, at time.Time) MergeAnswered {
	name := EventMergeRejected
	if p.State() == ProposalConfirmed {
		name = EventMergeConfirmed
	}
	return MergeAnswered{
		eventBase: eventBase{
			name: name, scope: p.Scope(), aggregateType: AggregateProposal,
			aggregate: p.Id().String(), version: 2, at: at.UTC(),
		},
		Confirmed: p.State() == ProposalConfirmed, DecidedBy: p.DecidedBy(),
		Left: p.Left(), Right: p.Right(),
	}
}
