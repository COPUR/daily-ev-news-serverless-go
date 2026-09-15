package domain

import (
	"sort"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Cluster groups candidates into duplicate sets, deterministically.
//
// The result does not depend on the order the candidates arrive in. That is the
// property the whole context exists to have: an editor who asks why two
// articles were merged, a week later and from a replay, has to get the same
// answer. Everything below serves it.
//
// The grouping is transitive by construction: if A matches B and B matches C,
// all three are one story even when A and C are not directly similar. That is a
// deliberate choice rather than an accident of the loop, because the alternative
// leaves an article in two clusters and no rule to say which one is real.
//
// ids supplies cluster identifiers in call order, so a caller with a
// deterministic generator gets deterministic ids too.
func Cluster(scope sk.DataScope, candidates []Candidate, threshold Threshold, ids func() (ClusterId, error), now time.Time) ([]DuplicateCluster, error) {
	if err := requireTenantScope(scope); err != nil {
		return nil, err
	}
	if ids == nil {
		return nil, newError(CodeInvalidId, "clustering needs a source of cluster ids")
	}
	ordered := sortCandidates(candidates)

	// Every candidate is checked against every other, so the comparison is
	// symmetric and no candidate's position decides its fate. At the corpus
	// size one run reads, being obviously correct is worth more than being
	// clever; the batch bound is what keeps that true.
	parent := make([]int, len(ordered))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	union := func(a, b int) {
		ra, rb := find(a), find(b)
		if ra == rb {
			return
		}
		// The lower index wins, and the order is already the decision order, so
		// the representative of a group is always its oldest member.
		if ra < rb {
			parent[rb] = ra
		} else {
			parent[ra] = rb
		}
	}

	seen := make(map[string]struct{}, len(ordered))
	for i, c := range ordered {
		if _, duplicate := seen[c.ref.id]; duplicate {
			return nil, newError(CodeDuplicateMember, "an article was offered to one run twice")
		}
		seen[c.ref.id] = struct{}{}
		for j := i + 1; j < len(ordered); j++ {
			if threshold.Similar(c, ordered[j]) {
				union(i, j)
			}
		}
	}

	groups := map[int][]Candidate{}
	var roots []int
	for i, c := range ordered {
		root := find(i)
		if _, started := groups[root]; !started {
			roots = append(roots, root)
		}
		groups[root] = append(groups[root], c)
	}
	sort.Ints(roots)

	out := make([]DuplicateCluster, 0, len(roots))
	for _, root := range roots {
		members := groups[root]
		if len(members) < MinimumClusterSize {
			continue
		}
		id, err := ids()
		if err != nil {
			return nil, err
		}
		cluster, err := NewCluster(scope, id, members, now)
		if err != nil {
			return nil, err
		}
		out = append(out, cluster)
	}
	return out, nil
}
