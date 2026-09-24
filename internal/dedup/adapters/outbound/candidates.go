package outbound

import (
	"context"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The candidate pool is this context's own projection of the articles it has
// been told about. Each article has its own partition (keys.go):
//
//	pointer    PK = TENANT#<t>#ARTICLE#<articleId>  SK = META
//	candidate  PK = TENANT#<t>#ARTICLE#<articleId>  SK = CANDIDATE#<020d revision>
//	           GSI1PK = TENANT#<t>#CANDIDATES#<bucket>  GSI1SK = LEARNED#<keyTime>#ARTICLE#<articleId>
//
// A pass reads the listing index oldest first, because the oldest candidates
// are the ones a new article might duplicate; that order is unchanged by the
// re-key. Offer never reads the listing: it finds the article by the
// pointer's exact key (backlog DKB-10), so recording one article costs one
// read and at most one transaction whatever the size of the pool. That
// transaction also carries the inbox claim of the message that delivered the
// article (inbox.go), so a redelivery is refused by the claim's own
// condition and applies nothing.

// Candidates satisfies both the CandidatePool a projection writes to and the
// CandidateSource a pass reads from. They are one type because they are one
// table: what a projection writes is exactly what a pass reads.
type Candidates struct{ store *Store }

var (
	_ application.CandidatePool   = Candidates{}
	_ application.CandidateSource = Candidates{}
)

// Candidates returns the candidate pool backed by this store.
func (s *Store) Candidates() Candidates { return Candidates{store: s} }

// Offer records one article as comparable, as the effect of one message.
//
// The claim of that message is the first action of the transaction and is
// conditioned on being absent, so a redelivery fails with
// application.ErrAlreadyConsumed and writes nothing, whatever else the
// transaction would have found.
//
// It is idempotent on the article too: a fact about a revision the pool
// already holds, or an older revision arriving after a newer one, finds the
// pointer already at that revision or beyond and moves nothing; its claim is
// committed with a condition check on the pointer and records the outcome as
// superseded. A newer revision replaces the earlier one rather than joining
// it, because an article is one candidate and a pass that held two revisions
// of it would cluster it with itself. The replacement is one transaction: the
// claim; the pointer, conditioned on still holding the revision that was
// read; the delete of that revision's candidate, by the exact key the pointer
// names; and the new candidate.
func (c Candidates) Offer(ctx context.Context, scope sk.DataScope, claim application.InboxClaim, candidate domain.Candidate) error {
	if claim.IsZero() {
		return refuseKey("an offer is the effect of a message and names the claim it commits with")
	}
	articleId := candidate.Ref().Id()
	revision := candidate.Ref().Revision()
	pk, err := ArticleKey(scope, articleId)
	if err != nil {
		return err
	}
	childSK, err := CandidateSortKey(revision)
	if err != nil {
		return err
	}
	idxSK, err := CandidateIndexSortKey(candidate)
	if err != nil {
		return err
	}
	tenant, err := tenantOf(scope)
	if err != nil {
		return err
	}
	pointer, err := newItem(scope, pk, keygrammar.Meta())
	if err != nil {
		return err
	}
	pointer.pointer = &pointerRecord{
		SchemaVersion: schemaVersion, TenantId: tenant, ArticleId: articleId,
		Revision: revision, CandidateSortKey: childSK.String(), LearnedAt: candidate.PublishedAt(),
	}
	child, err := newItem(scope, pk, childSK)
	if err != nil {
		return err
	}
	if child, err = child.listedAs(candidatesQuery, pk, idxSK); err != nil {
		return err
	}
	stored := candidate
	child.candidate = &stored
	offered, err := claimItem(scope, claim, articleId, revision, ClaimOffered)
	if err != nil {
		return err
	}

	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	current, found := c.store.get(pointer.pk, pointer.sk)
	var held uint64
	var replaced []write
	if found {
		if current.pointer == nil || current.pointer.TenantId != tenant {
			return refuseKey("a stored candidate pointer names a different tenant than the scope it was read under")
		}
		held = current.pointer.Revision
		if held >= revision {
			// The article is already known at this revision or a later one.
			// An out-of-order delivery must not move it backwards; the claim
			// records that this message decided nothing, under the condition
			// that the pointer is still where it was found.
			superseded := offered
			record := *offered.claim
			record.Outcome = ClaimSuperseded
			superseded.claim = &record
			return c.store.transact(scope, []write{put(superseded, unclaimed), conditionCheck(pointer, pointerAtLeast(revision))})
		}
		old := item{pk: current.pk, sk: current.pointer.CandidateSortKey, scope: scope}
		replaced = append(replaced, remove(old, nil))
	}
	writes := append([]write{put(offered, unclaimed), put(pointer, pointerAt(held))}, replaced...)
	writes = append(writes, put(child, mustNotExist("candidate")))
	return c.store.transact(scope, writes)
}

// pointerAt is the pointer's condition: absent when nothing was read, and
// otherwise still at the revision that was read. A concurrent Offer that
// moved it first turns this one into a retryable conflict, never into a
// second current candidate.
func pointerAt(held uint64) func(item, bool) error {
	return func(existing item, found bool) error {
		switch {
		case held == 0 && !found:
			return nil
		case held != 0 && found && existing.pointer != nil && existing.pointer.Revision == held:
			return nil
		default:
			return conflict("candidate pointer")
		}
	}
}

// pointerAtLeast is the condition a superseded delivery is claimed under: the
// pointer still exists and holds this revision or a later one.
func pointerAtLeast(revision uint64) func(item, bool) error {
	return func(existing item, found bool) error {
		if found && existing.pointer != nil && existing.pointer.Revision >= revision {
			return nil
		}
		return conflict("candidate pointer")
	}
}

// Candidates returns up to limit of this tenant's candidates, oldest first.
func (c Candidates) Candidates(ctx context.Context, scope sk.DataScope, limit int) ([]domain.Candidate, error) {
	partitions, err := listingPartitions(scope, candidatesQuery)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > domain.MaxCandidatesPerRun {
		limit = domain.MaxCandidatesPerRun
	}
	c.store.mu.Lock()
	defer c.store.mu.Unlock()

	found := c.store.queryIndex(IndexListing, partitions, "")
	out := make([]domain.Candidate, 0, min(limit, len(found)))
	for _, it := range found {
		if len(out) == limit {
			break
		}
		if it.candidate != nil {
			out = append(out, *it.candidate)
		}
	}
	return out, nil
}
