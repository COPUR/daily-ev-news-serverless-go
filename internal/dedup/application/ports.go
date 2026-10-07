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
// Every write also takes the fences the command was admitted under. A stored
// fact names the authority and tenant epochs of the transaction that made it
// true, and the outbox renders it at commit, so what is sent is decided by the
// transaction rather than by whichever process relays it later (ADR-0026
// decision 8). A relay's own fences are not the commit's.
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
	Create(ctx context.Context, scope sk.DataScope, fences sk.Epochs, run *domain.DedupRun, events []domain.Event) error
	Save(ctx context.Context, scope sk.DataScope, fences sk.Epochs, run *domain.DedupRun, expected uint64, events []domain.Event) error
	SaveCompleted(ctx context.Context, scope sk.DataScope, fences sk.Epochs, run *domain.DedupRun, expected uint64,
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

// MergeProposalRepository is the authority for a model's open questions. Its
// writes take the admitted fences for the same reason the run's do.
type MergeProposalRepository interface {
	Load(ctx context.Context, scope sk.DataScope, id domain.ClusterId) (*domain.MergeProposal, error)
	Create(ctx context.Context, scope sk.DataScope, fences sk.Epochs, proposal *domain.MergeProposal, events []domain.Event) error
	Save(ctx context.Context, scope sk.DataScope, fences sk.Epochs, proposal *domain.MergeProposal, events []domain.Event) error
	List(ctx context.Context, scope sk.DataScope, page PageRequest) (ProposalPage, error)
}

// CandidatePool is where this context keeps the articles it may compare.
//
// Every offer is the effect of one consumed message, and it commits the inbox
// claim of that message in the same transaction as the candidate and pointer
// it writes (ADR-0003 clause 7, ADR-0004 clause 6). A second delivery of the
// message loses the claim's condition, writes nothing, and fails with
// ErrAlreadyConsumed: a recorded no-op, never a second effect. The claim is
// what makes a redelivery harmless; a broker acknowledgement is not.
//
// Offer is also idempotent on the article: the same article offered under two
// messages is one candidate, not two that would trivially cluster with each
// other, and an older revision arriving after a newer one moves nothing. Such
// an offer is still claimed, because what it decided (nothing: the pool is
// already at that revision or beyond) is final.
//
// It is declared here rather than in the inbound adapter that calls it, because
// an outbound adapter implements it. Two sibling adapters that imported each
// other would be one adapter with two entry points.
type CandidatePool interface {
	Offer(ctx context.Context, scope sk.DataScope, claim InboxClaim, candidate domain.Candidate) error
}

// Consumer names one of this context's message handlers. An inbox claim is per
// consumer, so two handlers of one message claim it independently, and a
// message one handler applied is not thereby applied by another.
type Consumer string

// ConsumerArticleProjector is the handler that turns Content's normalization
// fact, EVT-CNT-001, into a candidate. It is the one message Duplicate
// resolution consumes today.
const ConsumerArticleProjector Consumer = "article-projector"

// InboxClaim is the durable record that one consumer applied one message in
// one scope (ADR-0004 clause 6). It commits in the same transaction as the
// effect, so a second delivery of the message loses the conditional write and
// performs no second effect.
//
// The message id is the envelope's eventId for a fact. It is compared, never
// trusted for anything else: the scope the claim is written under is the
// admitted one, so the same message id in two tenants is two claims.
type InboxClaim struct {
	consumer  Consumer
	messageId string
}

// NewInboxClaim names a claim. It refuses a consumer this context does not
// have and an empty message id; the storage adapter holds the id to its key
// grammar.
func NewInboxClaim(consumer Consumer, messageId string) (InboxClaim, error) {
	switch {
	case consumer != ConsumerArticleProjector:
		return InboxClaim{}, newError(CodeInvalidCommand, "the inbox claim names a consumer this context does not have")
	case messageId == "":
		return InboxClaim{}, newError(CodeInvalidCommand, "an inbox claim names the message it consumed")
	}
	return InboxClaim{consumer: consumer, messageId: messageId}, nil
}

// Consumer is the handler that claimed the message.
func (c InboxClaim) Consumer() Consumer { return c.consumer }

// MessageId is the consumed message's identity.
func (c InboxClaim) MessageId() string { return c.messageId }

// IsZero reports a claim nobody named.
func (c InboxClaim) IsZero() bool { return c.consumer == "" && c.messageId == "" }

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
