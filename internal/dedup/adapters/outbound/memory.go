package outbound

import (
	"context"
	"sort"
	"sync"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The in-memory store exists so the use cases and their isolation can be proven
// on a developer machine with no cloud credential. It stores records under the
// real keys rather than aggregates in a map, so the key layout is exercised by
// every test that touches it: a store that kept aggregates would prove nothing
// about the thing that actually separates tenants.

type row struct {
	pk, sk    string
	run       *runRecord
	cluster   *clusterRecord
	member    *string
	proposal  *proposalRecord
	candidate *domain.Candidate
	outbox    *OutboxRecord
}

func rowKey(pk, sk string) string { return pk + "\x00" + sk }

// Store is an in-memory implementation of every Duplicate resolution port.
type Store struct {
	mu       sync.Mutex
	rows     map[string]row
	sequence uint64
}

// NewStore returns an empty store.
func NewStore() *Store { return &Store{rows: map[string]row{}} }

// One store holds the rows; three thin adapters satisfy the three repository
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
	pk, sortKey, err := runKeys(scope, id)
	if err != nil {
		return nil, err
	}
	r.store.mu.Lock()
	defer r.store.mu.Unlock()
	found, ok := r.store.rows[rowKey(pk, sortKey)]
	if !ok || found.run == nil {
		return nil, notFound("dedup run")
	}
	return fromRunRecord(scope, *found.run)
}

func (r Runs) Create(ctx context.Context, scope sk.DataScope, run *domain.DedupRun, events []domain.Event) error {
	pk, sortKey, err := runKeys(scope, run.Id())
	if err != nil {
		return err
	}
	record, err := toRunRecord(scope, run)
	if err != nil {
		return err
	}
	r.store.mu.Lock()
	defer r.store.mu.Unlock()
	if _, exists := r.store.rows[rowKey(pk, sortKey)]; exists {
		return &application.Error{Code: application.CodeAlreadyExists, Detail: "a dedup run with that id already exists in this scope"}
	}
	if err := r.store.appendOutbox(scope, events); err != nil {
		return err
	}
	r.store.rows[rowKey(pk, sortKey)] = row{pk: pk, sk: sortKey, run: &record}
	return nil
}

func (r Runs) Save(ctx context.Context, scope sk.DataScope, run *domain.DedupRun, expected uint64, events []domain.Event) error {
	pk, sortKey, err := runKeys(scope, run.Id())
	if err != nil {
		return err
	}
	record, err := toRunRecord(scope, run)
	if err != nil {
		return err
	}
	r.store.mu.Lock()
	defer r.store.mu.Unlock()
	existing, ok := r.store.rows[rowKey(pk, sortKey)]
	if !ok || existing.run == nil {
		return notFound("dedup run")
	}
	if existing.run.Version != expected {
		return conflict("dedup run")
	}
	if err := r.store.appendOutbox(scope, events); err != nil {
		return err
	}
	r.store.rows[rowKey(pk, sortKey)] = row{pk: pk, sk: sortKey, run: &record}
	return nil
}

func runKeys(scope sk.DataScope, id domain.RunId) (string, string, error) {
	pk, err := PartitionKey(scope)
	if err != nil {
		return "", "", err
	}
	sortKey, err := RunSortKey(id)
	if err != nil {
		return "", "", err
	}
	return pk, sortKey, nil
}

// --- clusters ------------------------------------------------------------------

func (c Clusters) Load(ctx context.Context, scope sk.DataScope, id domain.ClusterId) (domain.DuplicateCluster, error) {
	pk, err := PartitionKey(scope)
	if err != nil {
		return domain.DuplicateCluster{}, err
	}
	sortKey, err := ClusterSortKey(id)
	if err != nil {
		return domain.DuplicateCluster{}, err
	}
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	found, ok := c.store.rows[rowKey(pk, sortKey)]
	if !ok || found.cluster == nil {
		return domain.DuplicateCluster{}, notFound("cluster")
	}
	return fromClusterRecord(scope, *found.cluster)
}

// SaveAll writes a pass's clusters together, reserving each article as it goes.
//
// The member reservation is what enforces "an article is in at most one
// cluster" in storage rather than only in the aggregate: a second cluster
// claiming an article already spoken for is refused here, where a real
// conditional write would refuse it.
func (c Clusters) SaveAll(ctx context.Context, scope sk.DataScope, clusters []domain.DuplicateCluster) error {
	pk, err := PartitionKey(scope)
	if err != nil {
		return err
	}
	staged := make(map[string]row, len(clusters)*3)
	for _, cluster := range clusters {
		if !cluster.Scope().Equal(scope) {
			return &KeyError{detail: "a cluster belonging to another scope cannot be written here"}
		}
		sortKey, err := ClusterSortKey(cluster.Id())
		if err != nil {
			return err
		}
		record, err := toClusterRecord(scope, cluster)
		if err != nil {
			return err
		}
		staged[rowKey(pk, sortKey)] = row{pk: pk, sk: sortKey, cluster: &record}
		for _, m := range cluster.Members() {
			memberKey, err := MemberSortKey(m.Id())
			if err != nil {
				return err
			}
			owner := cluster.Id().String()
			staged[rowKey(pk, memberKey)] = row{pk: pk, sk: memberKey, member: &owner}
		}
	}

	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	for key, staging := range staged {
		existing, exists := c.store.rows[key]
		if !exists || staging.member == nil {
			continue
		}
		if existing.member != nil && *existing.member != *staging.member {
			return &application.Error{
				Code:   application.CodeAlreadyExists,
				Detail: "an article already belongs to another cluster in this scope",
			}
		}
	}
	for key, staging := range staged {
		c.store.rows[key] = staging
	}
	return nil
}

func (c Clusters) List(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.ClusterPage, error) {
	pk, err := PartitionKey(scope)
	if err != nil {
		return application.ClusterPage{}, err
	}
	c.store.mu.Lock()
	defer c.store.mu.Unlock()

	keys := make([]string, 0, len(c.store.rows))
	for key, r := range c.store.rows {
		if r.pk == pk && r.cluster != nil && r.sk > page.Cursor {
			keys = append(keys, key)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return c.store.rows[keys[i]].sk < c.store.rows[keys[j]].sk })

	out := application.ClusterPage{}
	for _, key := range keys {
		if len(out.Items) == page.Limit {
			out.NextCursor = c.store.rows[keys[len(out.Items)-1]].sk
			break
		}
		record := c.store.rows[key].cluster
		members := make([]string, 0, len(record.Members))
		for _, m := range record.Members {
			members = append(members, m.ArticleId)
		}
		out.Items = append(out.Items, application.ClusterSummary{
			Id: record.ClusterId, PrimaryId: record.PrimaryId, MemberIds: members, Size: len(members),
		})
	}
	return out, nil
}

// --- proposals -----------------------------------------------------------------

func (p Proposals) Load(ctx context.Context, scope sk.DataScope, id domain.ClusterId) (*domain.MergeProposal, error) {
	pk, sortKey, err := proposalKeys(scope, id)
	if err != nil {
		return nil, err
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	found, ok := p.store.rows[rowKey(pk, sortKey)]
	if !ok || found.proposal == nil {
		return nil, notFound("merge proposal")
	}
	return fromProposalRecord(scope, *found.proposal)
}

func (p Proposals) Create(ctx context.Context, scope sk.DataScope, proposal *domain.MergeProposal, events []domain.Event) error {
	pk, sortKey, err := proposalKeys(scope, proposal.Id())
	if err != nil {
		return err
	}
	record, err := toProposalRecord(scope, proposal)
	if err != nil {
		return err
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	if _, exists := p.store.rows[rowKey(pk, sortKey)]; exists {
		return &application.Error{Code: application.CodeAlreadyExists, Detail: "a proposal with that id already exists in this scope"}
	}
	if err := p.store.appendOutbox(scope, events); err != nil {
		return err
	}
	p.store.rows[rowKey(pk, sortKey)] = row{pk: pk, sk: sortKey, proposal: &record}
	return nil
}

// Save records an answer. A proposal that has already been answered in storage
// is refused, so two editors answering at once produce a conflict rather than a
// silent overwrite of the first answer.
func (p Proposals) Save(ctx context.Context, scope sk.DataScope, proposal *domain.MergeProposal, events []domain.Event) error {
	pk, sortKey, err := proposalKeys(scope, proposal.Id())
	if err != nil {
		return err
	}
	record, err := toProposalRecord(scope, proposal)
	if err != nil {
		return err
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	existing, ok := p.store.rows[rowKey(pk, sortKey)]
	if !ok || existing.proposal == nil {
		return notFound("merge proposal")
	}
	if existing.proposal.State != string(domain.ProposalOpen) {
		return conflict("merge proposal")
	}
	if err := p.store.appendOutbox(scope, events); err != nil {
		return err
	}
	p.store.rows[rowKey(pk, sortKey)] = row{pk: pk, sk: sortKey, proposal: &record}
	return nil
}

func (p Proposals) List(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.ProposalPage, error) {
	pk, err := PartitionKey(scope)
	if err != nil {
		return application.ProposalPage{}, err
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()

	keys := make([]string, 0, len(p.store.rows))
	for key, r := range p.store.rows {
		if r.pk == pk && r.proposal != nil && r.sk > page.Cursor {
			keys = append(keys, key)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return p.store.rows[keys[i]].sk < p.store.rows[keys[j]].sk })

	out := application.ProposalPage{}
	for _, key := range keys {
		if len(out.Items) == page.Limit {
			out.NextCursor = p.store.rows[keys[len(out.Items)-1]].sk
			break
		}
		record := p.store.rows[key].proposal
		out.Items = append(out.Items, application.ProposalSummary{
			Id: record.ProposalId, LeftId: record.LeftId, RightId: record.RightId,
			Model: record.Model, Rationale: record.Rationale, State: record.State, DecidedBy: record.DecidedBy,
		})
	}
	return out, nil
}

func proposalKeys(scope sk.DataScope, id domain.ClusterId) (string, string, error) {
	pk, err := PartitionKey(scope)
	if err != nil {
		return "", "", err
	}
	sortKey, err := ProposalSortKey(id)
	if err != nil {
		return "", "", err
	}
	return pk, sortKey, nil
}

// --- outbox --------------------------------------------------------------------

// appendOutbox writes the facts in the same critical section as the aggregate,
// which is what "committed with the decision" means here. The caller holds the
// lock.
func (s *Store) appendOutbox(scope sk.DataScope, events []domain.Event) error {
	pk, err := OutboxPartitionKey(scope)
	if err != nil {
		return err
	}
	tenant, err := tenantOf(scope)
	if err != nil {
		return err
	}
	for _, e := range events {
		if !e.Scope().Equal(scope) {
			return &KeyError{detail: "a fact belonging to another scope cannot be written to this outbox"}
		}
		s.sequence++
		sortKey, err := OutboxSortKey(s.sequence, e.EventName())
		if err != nil {
			return err
		}
		record := OutboxRecord{
			SchemaVersion: schemaVersion, TenantId: tenant, Sequence: s.sequence,
			EventName: e.EventName(), AggregateType: e.AggregateType(), AggregateId: e.AggregateId(),
			Version: e.AggregateVersion(), OccurredAt: e.OccurredAt(), Event: e,
		}
		s.rows[rowKey(pk, sortKey)] = row{pk: pk, sk: sortKey, outbox: &record}
	}
	return nil
}

// PendingFacts returns one scope's outbox in sequence order. A relay reads one
// tenant at a time; it cannot ask for everyone's.
func (s *Store) PendingFacts(scope sk.DataScope) ([]OutboxRecord, error) {
	pk, err := OutboxPartitionKey(scope)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]OutboxRecord, 0)
	for _, r := range s.rows {
		if r.pk == pk && r.outbox != nil {
			out = append(out, *r.outbox)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Sequence < out[j].Sequence })
	return out, nil
}
