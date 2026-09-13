package outbound

import (
	"context"
	"sort"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The candidate pool is this context's own projection of the articles it has
// been told about. It is stored under the same tenant-leading partition as
// everything else here, so a pass cannot read another tenant's candidates even
// if it forgot to say whose it wanted.
//
//	candidates  PK = TENANT#<tenantId>#DEDUP#CANDIDATE  SK = LEARNED#<rfc3339>#ARTICLE#<articleId>
//
// The sort key leads with when the article was learned of, because that is the
// order a pass reads in: the oldest candidates are the ones a new article might
// duplicate.
const candidatePrefix = "#CANDIDATE"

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

// CandidatePartitionKey is the partition a tenant's candidates share.
func CandidatePartitionKey(scope sk.DataScope) (string, error) {
	token, err := scopeToken(scope)
	if err != nil {
		return "", err
	}
	return token + candidatePrefix, nil
}

// CandidateSortKey orders a tenant's candidates oldest first.
func CandidateSortKey(candidate domain.Candidate) (string, error) {
	if candidate.Ref().IsZero() {
		return "", &KeyError{detail: "a candidate sort key needs an article"}
	}
	return "LEARNED#" + candidate.PublishedAt().UTC().Format("2006-01-02T15:04:05.000000000Z07:00") +
		"#ARTICLE#" + candidate.Ref().Id(), nil
}

// Offer records one article as comparable.
//
// It is idempotent on the article: a redelivered fact writes the same row. A
// revision of an article replaces the earlier one rather than joining it,
// because an article is one candidate and a pass that held two revisions of it
// would cluster it with itself.
func (c Candidates) Offer(ctx context.Context, scope sk.DataScope, candidate domain.Candidate) error {
	pk, err := CandidatePartitionKey(scope)
	if err != nil {
		return err
	}
	sortKey, err := CandidateSortKey(candidate)
	if err != nil {
		return err
	}
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	for key, r := range c.store.rows {
		if r.pk == pk && r.candidate != nil && r.candidate.Ref().Id() == candidate.Ref().Id() {
			if r.candidate.Ref().Revision() > candidate.Ref().Revision() {
				// A later revision is already known. An out-of-order delivery
				// must not move the article backwards.
				return nil
			}
			delete(c.store.rows, key)
		}
	}
	stored := candidate
	c.store.rows[rowKey(pk, sortKey)] = row{pk: pk, sk: sortKey, candidate: &stored}
	return nil
}

// Candidates returns up to limit of this tenant's candidates, oldest first.
func (c Candidates) Candidates(ctx context.Context, scope sk.DataScope, limit int) ([]domain.Candidate, error) {
	pk, err := CandidatePartitionKey(scope)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > domain.MaxCandidatesPerRun {
		limit = domain.MaxCandidatesPerRun
	}
	c.store.mu.Lock()
	defer c.store.mu.Unlock()

	keys := make([]string, 0, len(c.store.rows))
	for key, r := range c.store.rows {
		if r.pk == pk && r.candidate != nil {
			keys = append(keys, key)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return c.store.rows[keys[i]].sk < c.store.rows[keys[j]].sk })

	out := make([]domain.Candidate, 0, len(keys))
	for _, key := range keys {
		if len(out) == limit {
			break
		}
		out = append(out, *c.store.rows[key].candidate)
	}
	return out, nil
}
