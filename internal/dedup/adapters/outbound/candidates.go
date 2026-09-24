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
// read and at most one transaction whatever the size of the pool.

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

// Offer records one article as comparable.
//
// It is idempotent on the article: delivery is at least once, and a
// redelivered fact, or an older revision arriving after a newer one, finds
// the pointer already at that revision or beyond and writes nothing. A newer
// revision replaces the earlier one rather than joining it, because an
// article is one candidate and a pass that held two revisions of it would
// cluster it with itself. The replacement is one transaction: the pointer,
// conditioned on still holding the revision that was read; the delete of that
// revision's candidate, by the exact key the pointer names; and the new
// candidate.
func (c Candidates) Offer(ctx context.Context, scope sk.DataScope, candidate domain.Candidate) error {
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
			// An out-of-order delivery must not move it backwards, and a
			// redelivery changes nothing.
			return nil
		}
		old := item{pk: current.pk, sk: current.pointer.CandidateSortKey, scope: scope}
		replaced = append(replaced, remove(old, nil))
	}
	writes := append([]write{put(pointer, pointerAt(held))}, replaced...)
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
