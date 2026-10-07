package outbound

import (
	"context"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// One store holds the items; three thin adapters satisfy the three repository
// ports. They are separate types because each port declares its own Load, and a
// single type cannot answer all three: the compiler asking which aggregate is
// the point.
type (
	// Runs satisfies DedupRunRepository.
	Runs struct{ store *Store }
	// Clusters satisfies ClusterRepository.
	Clusters struct{ store *Store }
	// Proposals satisfies MergeProposalRepository.
	Proposals struct{ store *Store }
)

var (
	_ application.DedupRunRepository      = Runs{}
	_ application.ClusterRepository       = Clusters{}
	_ application.MergeProposalRepository = Proposals{}
)

// Runs returns the run port backed by this store.
func (s *Store) Runs() Runs { return Runs{store: s} }

// Clusters returns the cluster port backed by this store.
func (s *Store) Clusters() Clusters { return Clusters{store: s} }

// Proposals returns the proposal port backed by this store.
func (s *Store) Proposals() Proposals { return Proposals{store: s} }

// notFound is what every port returns for an aggregate that does not exist in
// this scope. One that exists for another tenant is not found here, and the
// difference is never observable.
func notFound(what string) error {
	return &application.Error{
		Code:   application.CodeNotFound,
		Detail: "no " + what + " with that id in this scope",
	}
}

func conflict(what string) error {
	return &application.Error{
		Code:   application.CodeVersionConflict,
		Detail: "the stored " + what + " moved on since it was read",
	}
}

// --- runs ----------------------------------------------------------------------

func (r Runs) Load(ctx context.Context, scope sk.DataScope, id domain.RunId) (*domain.DedupRun, error) {
	pk, err := RunKey(scope, id)
	if err != nil {
		return nil, err
	}
	r.store.mu.Lock()
	defer r.store.mu.Unlock()
	found, ok := r.store.get(pk.String(), keygrammar.Meta().String())
	if !ok || found.run == nil {
		return nil, notFound("dedup run")
	}
	return fromRunRecord(scope, *found.run)
}

// runItem builds a run's META item.
func runItem(scope sk.DataScope, run *domain.DedupRun) (item, error) {
	pk, err := RunKey(scope, run.Id())
	if err != nil {
		return item{}, err
	}
	record, err := toRunRecord(scope, run)
	if err != nil {
		return item{}, err
	}
	it, err := newItem(scope, pk, keygrammar.Meta())
	if err != nil {
		return item{}, err
	}
	it.run = &record
	return it, nil
}

// atVersion is the run's optimistic-concurrency condition: the item exists
// and holds the version the caller read.
func atVersion(expected uint64) func(item, bool) error {
	return func(existing item, found bool) error {
		if !found || existing.run == nil {
			return notFound("dedup run")
		}
		if existing.run.Version != expected {
			return conflict("dedup run")
		}
		return nil
	}
}

// runWrite is what a commit of run writes of it: the versions after expected
// up to the one it now holds.
func runWrite(run *domain.DedupRun, expected uint64) aggregateWrite {
	return aggregateWrite{typ: domain.AggregateRun, id: run.Id().String(), after: expected, upTo: run.Version()}
}

// Create stores a new pass and its outbox rows in one transaction, only if
// neither the pass nor any of its rows exists yet.
func (r Runs) Create(ctx context.Context, scope sk.DataScope, fences sk.Epochs, run *domain.DedupRun, events []domain.Event) error {
	it, err := runItem(scope, run)
	if err != nil {
		return err
	}
	outbox, err := r.store.stageOutbox(scope, fences, []aggregateWrite{runWrite(run, 0)}, events)
	if err != nil {
		return err
	}
	r.store.mu.Lock()
	defer r.store.mu.Unlock()
	return r.store.transact(scope, append([]write{put(it, mustNotExist("dedup run"))}, outbox...))
}

// Save stores a changed pass and its outbox rows in one transaction, only if
// the stored pass is still at expected and none of the rows exists yet. The
// version is checked before the rows are rendered, so a stale caller hears a
// version conflict rather than a complaint about its events.
func (r Runs) Save(ctx context.Context, scope sk.DataScope, fences sk.Epochs, run *domain.DedupRun, expected uint64, events []domain.Event) error {
	it, err := runItem(scope, run)
	if err != nil {
		return err
	}
	r.store.mu.Lock()
	defer r.store.mu.Unlock()
	stored := put(it, atVersion(expected))
	if err := r.store.precheck(stored); err != nil {
		return err
	}
	outbox, err := r.store.stageOutbox(scope, fences, []aggregateWrite{runWrite(run, expected)}, events)
	if err != nil {
		return err
	}
	return r.store.transact(scope, append([]write{stored}, outbox...))
}

// SaveCompleted commits a pass's end as one write: the run's completion, every
// cluster it decided, each member's reservation, and the facts, each in the
// partition of the aggregate it announces: a ClusterFormed row in its
// cluster's partition, the RunCompleted row in the run's.
//
// Its action count is 1 (the run) + C (clusters) + M (member reservations) +
// C + 1 (outbox rows), with M at most domain.MaxCandidatesPerRun and C at
// most half of it: 1,002 actions for a pass of 500 candidates in 250 pairs.
// That exceeds the ADR-0003 clause 7 budget of 50 actions and the service
// limit of 100 alike, as the legacy outbox did before DKP-14; co-locating
// the rows neither adds nor removes an action. The budget question is open
// and is not answered here.
//
// Everything is validated and staged before anything is applied, and the
// store applies it as one transaction, which is what a single conditional
// TransactWriteItems does in a real table: the run's version condition, each
// member reservation's condition, and each fact's scope either all hold and
// every item lands, or one fails and no item does. A refused commit leaves the
// store exactly as it was.
//
// The member reservation is what enforces "an article is in at most one
// cluster" in storage rather than only in the aggregate: a cluster claiming an
// article already spoken for by another cluster is refused here, where a real
// conditional write would refuse it. A reservation held under the same cluster
// id is that cluster's own and is not a conflict; because cluster ids derive
// from the run, no other pass can present that id.
func (r Runs) SaveCompleted(ctx context.Context, scope sk.DataScope, fences sk.Epochs, run *domain.DedupRun, expected uint64,
	clusters []domain.DuplicateCluster, events []domain.Event) error {
	it, err := runItem(scope, run)
	if err != nil {
		return err
	}
	if !run.Scope().Equal(scope) {
		return refuseKey("a pass belonging to another scope cannot be committed here")
	}
	if run.State() != domain.StateCompleted {
		return &application.Error{Code: application.CodeRefused, Detail: "only a completed pass commits clusters"}
	}
	staged, err := stageClusters(scope, run, clusters)
	if err != nil {
		return err
	}

	owners := make([]aggregateWrite, 0, len(clusters)+1)
	owners = append(owners, runWrite(run, expected))
	for _, c := range clusters {
		owners = append(owners, aggregateWrite{typ: domain.AggregateCluster, id: c.Id().String(), after: 0, upTo: 1})
	}

	r.store.mu.Lock()
	defer r.store.mu.Unlock()
	// The run's condition is first, so a stale or missing pass is reported as
	// that rather than as whatever else the commit would also have hit.
	stored := put(it, atVersion(expected))
	if err := r.store.precheck(stored); err != nil {
		return err
	}
	outbox, err := r.store.stageOutbox(scope, fences, owners, events)
	if err != nil {
		return err
	}
	writes := append([]write{stored}, staged...)
	return r.store.transact(scope, append(writes, outbox...))
}

// reservedFor is the reservation's condition: the article is unclaimed, or
// already claimed by this same cluster.
func reservedFor(owner string) func(item, bool) error {
	return func(existing item, found bool) error {
		if found && (existing.reservation == nil || existing.reservation.ClusterId != owner) {
			return &application.Error{
				Code:   application.CodeAlreadyExists,
				Detail: "an article already belongs to another cluster in this scope",
			}
		}
		return nil
	}
}

// stageClusters builds the cluster and reservation writes of one completion
// without touching the store. The clusters must be exactly the ones the run
// records, in its scope, and no article may be claimed twice within the
// commit.
func stageClusters(scope sk.DataScope, run *domain.DedupRun, clusters []domain.DuplicateCluster) ([]write, error) {
	mismatch := &application.Error{Code: application.CodeRefused, Detail: "the clusters committed are not the ones the pass recorded"}
	recorded := make(map[string]struct{}, len(clusters))
	for _, id := range run.Clusters() {
		recorded[id.String()] = struct{}{}
	}
	staged := make([]write, 0, len(clusters)*3)
	owners := make(map[string]string)
	for _, cluster := range clusters {
		if !cluster.Scope().Equal(scope) {
			return nil, refuseKey("a cluster belonging to another scope cannot be written here")
		}
		owner := cluster.Id().String()
		if _, ok := recorded[owner]; !ok {
			return nil, mismatch
		}
		delete(recorded, owner)
		clusterItem, err := clusterItemOf(scope, cluster)
		if err != nil {
			return nil, err
		}
		staged = append(staged, put(clusterItem, nil))
		for _, m := range cluster.Members() {
			if claimed, twice := owners[m.Id()]; twice && claimed != owner {
				return nil, &application.Error{
					Code:   application.CodeAlreadyExists,
					Detail: "one commit claims an article for two clusters",
				}
			}
			owners[m.Id()] = owner
			reservation, err := reservationItem(scope, m.Id(), owner)
			if err != nil {
				return nil, err
			}
			staged = append(staged, put(reservation, reservedFor(owner)))
		}
	}
	if len(recorded) != 0 {
		return nil, mismatch
	}
	return staged, nil
}

// clusterItemOf builds a cluster's META item, filed under the clusters
// listing.
func clusterItemOf(scope sk.DataScope, cluster domain.DuplicateCluster) (item, error) {
	pk, err := ClusterKey(scope, cluster.Id())
	if err != nil {
		return item{}, err
	}
	idxSK, err := ClusterIndexSortKey(cluster.Id())
	if err != nil {
		return item{}, err
	}
	record, err := toClusterRecord(scope, cluster)
	if err != nil {
		return item{}, err
	}
	it, err := newItem(scope, pk, keygrammar.Meta())
	if err != nil {
		return item{}, err
	}
	if it, err = it.listedAs(clustersQuery, pk, idxSK); err != nil {
		return item{}, err
	}
	it.cluster = &record
	return it, nil
}

// reservationItem builds the uniqueness item that reserves one article for
// one cluster.
func reservationItem(scope sk.DataScope, articleId, owner string) (item, error) {
	pk, err := MemberKey(scope, articleId)
	if err != nil {
		return item{}, err
	}
	tenant, err := tenantOf(scope)
	if err != nil {
		return item{}, err
	}
	it, err := newItem(scope, pk, keygrammar.Meta())
	if err != nil {
		return item{}, err
	}
	it.reservation = &reservationRecord{SchemaVersion: schemaVersion, TenantId: tenant, ArticleId: articleId, ClusterId: owner}
	return it, nil
}

// --- clusters ------------------------------------------------------------------

func (c Clusters) Load(ctx context.Context, scope sk.DataScope, id domain.ClusterId) (domain.DuplicateCluster, error) {
	pk, err := ClusterKey(scope, id)
	if err != nil {
		return domain.DuplicateCluster{}, err
	}
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	found, ok := c.store.get(pk.String(), keygrammar.Meta().String())
	if !ok || found.cluster == nil {
		return domain.DuplicateCluster{}, notFound("cluster")
	}
	return fromClusterRecord(scope, *found.cluster)
}

// List reads the clusters listing of the listing index. The cursor is the
// listing sort key of the last item returned.
func (c Clusters) List(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.ClusterPage, error) {
	partitions, err := listingPartitions(scope, clustersQuery)
	if err != nil {
		return application.ClusterPage{}, err
	}
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	found := c.store.queryIndex(IndexListing, partitions, page.Cursor)

	out := application.ClusterPage{}
	var last string
	for _, it := range found {
		if it.cluster == nil {
			continue
		}
		if len(out.Items) == page.Limit {
			out.NextCursor = last
			break
		}
		members := make([]string, 0, len(it.cluster.Members))
		for _, m := range it.cluster.Members {
			members = append(members, m.ArticleId)
		}
		out.Items = append(out.Items, application.ClusterSummary{
			Id: it.cluster.ClusterId, PrimaryId: it.cluster.PrimaryId, MemberIds: members, Size: len(members),
		})
		last = it.idxSK
	}
	return out, nil
}

// --- proposals -----------------------------------------------------------------

func (p Proposals) Load(ctx context.Context, scope sk.DataScope, id domain.ClusterId) (*domain.MergeProposal, error) {
	pk, err := ProposalKey(scope, id)
	if err != nil {
		return nil, err
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	found, ok := p.store.get(pk.String(), keygrammar.Meta().String())
	if !ok || found.proposal == nil {
		return nil, notFound("merge proposal")
	}
	return fromProposalRecord(scope, *found.proposal)
}

// proposalItem builds a proposal's META item, filed under the proposals
// listing.
func proposalItem(scope sk.DataScope, proposal *domain.MergeProposal) (item, error) {
	pk, err := ProposalKey(scope, proposal.Id())
	if err != nil {
		return item{}, err
	}
	idxSK, err := ProposalIndexSortKey(proposal.Id())
	if err != nil {
		return item{}, err
	}
	record, err := toProposalRecord(scope, proposal)
	if err != nil {
		return item{}, err
	}
	it, err := newItem(scope, pk, keygrammar.Meta())
	if err != nil {
		return item{}, err
	}
	if it, err = it.listedAs(proposalsQuery, pk, idxSK); err != nil {
		return item{}, err
	}
	it.proposal = &record
	return it, nil
}

// A proposal is written twice in its life: asked at version 1 and answered at
// version 2 (domain.NewMergeProposed, domain.NewMergeAnswered).
func proposalWrite(proposal *domain.MergeProposal, after uint64) aggregateWrite {
	return aggregateWrite{typ: domain.AggregateProposal, id: proposal.Id().String(), after: after, upTo: after + 1}
}

func (p Proposals) Create(ctx context.Context, scope sk.DataScope, fences sk.Epochs, proposal *domain.MergeProposal, events []domain.Event) error {
	it, err := proposalItem(scope, proposal)
	if err != nil {
		return err
	}
	outbox, err := p.store.stageOutbox(scope, fences, []aggregateWrite{proposalWrite(proposal, 0)}, events)
	if err != nil {
		return err
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	return p.store.transact(scope, append([]write{put(it, mustNotExist("proposal"))}, outbox...))
}

// stillOpen is a proposal's answer condition: the proposal exists and nobody
// has answered it yet.
func stillOpen(existing item, found bool) error {
	if !found || existing.proposal == nil {
		return notFound("merge proposal")
	}
	if existing.proposal.State != string(domain.ProposalOpen) {
		return conflict("merge proposal")
	}
	return nil
}

// Save records an answer. A proposal that has already been answered in storage
// is refused, so two editors answering at once produce a conflict rather than a
// silent overwrite of the first answer.
func (p Proposals) Save(ctx context.Context, scope sk.DataScope, fences sk.Epochs, proposal *domain.MergeProposal, events []domain.Event) error {
	it, err := proposalItem(scope, proposal)
	if err != nil {
		return err
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	stored := put(it, stillOpen)
	if err := p.store.precheck(stored); err != nil {
		return err
	}
	outbox, err := p.store.stageOutbox(scope, fences, []aggregateWrite{proposalWrite(proposal, 1)}, events)
	if err != nil {
		return err
	}
	return p.store.transact(scope, append([]write{stored}, outbox...))
}

// List reads the proposals listing of the listing index. The cursor is the
// listing sort key of the last item returned.
func (p Proposals) List(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.ProposalPage, error) {
	partitions, err := listingPartitions(scope, proposalsQuery)
	if err != nil {
		return application.ProposalPage{}, err
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	found := p.store.queryIndex(IndexListing, partitions, page.Cursor)

	out := application.ProposalPage{}
	var last string
	for _, it := range found {
		if it.proposal == nil {
			continue
		}
		if len(out.Items) == page.Limit {
			out.NextCursor = last
			break
		}
		record := it.proposal
		out.Items = append(out.Items, application.ProposalSummary{
			Id: record.ProposalId, LeftId: record.LeftId, RightId: record.RightId,
			Model: record.Model, Rationale: record.Rationale, State: record.State, DecidedBy: record.DecidedBy,
		})
		last = it.idxSK
	}
	return out, nil
}
