package outbound_test

import (
	"context"
	"errors"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

const (
	firstRun  = "drn_4k7m2q9x3b8vn5htgpr61z"
	secondRun = "drn_7h3k9m2q4x8vn5btgpr61z"
)

func runIdOf(t *testing.T, raw string) domain.RunId {
	t.Helper()
	id, err := domain.ParseRunId(raw)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func defaultThreshold(t *testing.T) domain.Threshold {
	t.Helper()
	threshold, err := domain.NewThreshold(domain.DefaultThresholdBits)
	if err != nil {
		t.Fatal(err)
	}
	return threshold
}

// clustering stores a pass that has started comparing, ready to complete.
func clustering(t *testing.T, store *outbound.Store, scope sk.DataScope, raw string, candidates uint32) *domain.DedupRun {
	t.Helper()
	ctx := context.Background()
	run, accepted, err := domain.AcceptRun(scope, runIdOf(t, raw), defaultThreshold(t), at)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Runs().Create(ctx, scope, testFences, run, accepted); err != nil {
		t.Fatalf("Create: %v", err)
	}
	started, err := run.Start(candidates, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Runs().Save(ctx, scope, testFences, run, run.Version()-1, started); err != nil {
		t.Fatalf("Save: %v", err)
	}
	return run
}

// formed is the ordinal-th cluster a run forms, under the id the run derives.
func formed(t *testing.T, scope sk.DataScope, runRaw string, ordinal int, members ...domain.Candidate) domain.DuplicateCluster {
	t.Helper()
	id, err := domain.ClusterIdFor(runIdOf(t, runRaw), ordinal)
	if err != nil {
		t.Fatal(err)
	}
	cluster, err := domain.NewCluster(scope, id, members, at)
	if err != nil {
		t.Fatal(err)
	}
	return cluster
}

// complete closes the run in memory and commits the completion.
func complete(t *testing.T, store *outbound.Store, scope sk.DataScope, run *domain.DedupRun, clusters ...domain.DuplicateCluster) error {
	t.Helper()
	events, err := run.Complete(clusters, at)
	if err != nil {
		t.Fatal(err)
	}
	return store.Runs().SaveCompleted(context.Background(), scope, testFences, run, run.Version()-1, clusters, events)
}

// completedAs rebuilds a completed pass that records the given clusters,
// bypassing the aggregate's own checks so the adapter's can be exercised.
func completedAs(t *testing.T, scope sk.DataScope, raw string, version uint64, candidates uint32, clusters ...domain.DuplicateCluster) *domain.DedupRun {
	t.Helper()
	ids := make([]domain.ClusterId, 0, len(clusters))
	for _, c := range clusters {
		ids = append(ids, c.Id())
	}
	run, err := domain.RehydrateRun(scope, runIdOf(t, raw), domain.StateCompleted, defaultThreshold(t),
		candidates, ids, uint32(len(clusters)), "", version, at, at)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

// observed is what one scope's partition holds: its clusters, its facts, and
// the state of one pass ("" when there is none).
type observed struct {
	clusters int
	facts    int
	state    domain.RunState
}

func observe(t *testing.T, store *outbound.Store, scope sk.DataScope, runRaw string) observed {
	t.Helper()
	ctx := context.Background()
	page, err := store.Clusters().List(ctx, scope, application.PageRequest{Limit: application.MaxPageLimit})
	if err != nil {
		t.Fatal(err)
	}
	out := observed{clusters: len(page.Items), facts: len(outboxRows(t, store, scope))}
	run, err := store.Runs().Load(ctx, scope, runIdOf(t, runRaw))
	switch {
	case application.IsNotFound(err):
	case err != nil:
		t.Fatal(err)
	default:
		out.state = run.State()
	}
	return out
}

// A completion lands whole: the run is completed, every cluster is readable,
// each cluster's ClusterFormed sits in that cluster's own partition and the
// RunCompleted in the run's, all from the one call.
func TestACompletionIsCommittedWholeWithItsFacts(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	a1 := candidate(t, 1, "https://news.example/corridor", "Corridor opens", "One.", at)
	a2 := candidate(t, 2, "https://news.example/corridor?ref=x", "Corridor opens", "Two.", at.Add(1))
	a3 := candidate(t, 3, "https://news.example/battery", "Battery plant", "Three.", at)
	a4 := candidate(t, 4, "https://news.example/battery?ref=y", "Battery plant", "Four.", at.Add(1))

	run := clustering(t, store, p.A.Scope, firstRun, 4)
	before := observe(t, store, p.A.Scope, firstRun)
	c1 := formed(t, p.A.Scope, firstRun, 1, a1, a2)
	c2 := formed(t, p.A.Scope, firstRun, 2, a3, a4)
	if err := complete(t, store, p.A.Scope, run, c1, c2); err != nil {
		t.Fatalf("SaveCompleted: %v", err)
	}

	after := observe(t, store, p.A.Scope, firstRun)
	if after.state != domain.StateCompleted || after.clusters != 2 {
		t.Fatalf("the completion stored %+v", after)
	}
	if got, want := after.facts-before.facts, 3; got != want {
		t.Errorf("the completion recorded %d facts, want %d (two ClusterFormed and the RunCompleted)", got, want)
	}
	ctx := context.Background()
	for _, c := range []domain.DuplicateCluster{c1, c2} {
		if _, err := store.Clusters().Load(ctx, p.A.Scope, c.Id()); err != nil {
			t.Errorf("cluster %s was not stored: %v", c.Id(), err)
		}
		rows, err := store.OutboxOf(ctx, p.A.Scope, domain.AggregateCluster, c.Id().String())
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].EventName != domain.EventClusterFormed || rows[0].AggregateVersion != 1 {
			t.Errorf("cluster %s was stored with outbox rows %+v, want its one ClusterFormed", c.Id(), rows)
		}
	}
	rows, err := store.OutboxOf(ctx, p.A.Scope, domain.AggregateRun, firstRun)
	if err != nil {
		t.Fatal(err)
	}
	if last := rows[len(rows)-1]; last.EventName != domain.EventRunCompleted || last.AggregateVersion != run.Version() || !last.Pending() {
		t.Errorf("the commit closes the run with %s at version %d, want its pending completion", last.EventName, last.AggregateVersion)
	}
}

// Every way a completion can be refused stores nothing at all: no cluster, no
// member reservation, no fact, and the pass still reads as CLUSTERING rather
// than completed.
func TestARefusedCompletionStoresNothing(t *testing.T) {
	p := tenanttest.Paired(t)
	a1 := candidate(t, 1, "https://news.example/corridor", "Corridor opens", "One.", at)
	a2 := candidate(t, 2, "https://news.example/corridor?ref=x", "Corridor opens", "Two.", at.Add(1))
	a3 := candidate(t, 3, "https://news.example/battery", "Battery plant", "Three.", at)
	a4 := candidate(t, 4, "https://news.example/battery?ref=y", "Battery plant", "Four.", at.Add(1))
	a5 := candidate(t, 5, "https://news.example/corridor?ref=z", "Corridor opens", "Five.", at.Add(2))
	ctx := context.Background()

	for _, tc := range []struct {
		name    string
		arrange func(t *testing.T, store *outbound.Store)
		commit  func(t *testing.T, store *outbound.Store, run *domain.DedupRun) error
		want    error
	}{
		{
			name: "a stale version",
			commit: func(t *testing.T, store *outbound.Store, run *domain.DedupRun) error {
				clusters := []domain.DuplicateCluster{formed(t, p.A.Scope, firstRun, 1, a1, a2), formed(t, p.A.Scope, firstRun, 2, a3, a4)}
				events, err := run.Complete(clusters, at)
				if err != nil {
					t.Fatal(err)
				}
				return store.Runs().SaveCompleted(ctx, p.A.Scope, testFences, run, 99, clusters, events)
			},
			want: application.ErrVersionConflict,
		},
		{
			// Another pass already decided that article 2 is part of another
			// story. The whole commit is refused, including the cluster of
			// articles 3 and 4 that conflicts with nothing.
			name: "an article already in another cluster",
			arrange: func(t *testing.T, store *outbound.Store) {
				other := clustering(t, store, p.A.Scope, secondRun, 2)
				if err := complete(t, store, p.A.Scope, other, formed(t, p.A.Scope, secondRun, 1, a2, a5)); err != nil {
					t.Fatal(err)
				}
			},
			commit: func(t *testing.T, store *outbound.Store, run *domain.DedupRun) error {
				return complete(t, store, p.A.Scope, run, formed(t, p.A.Scope, firstRun, 1, a1, a2), formed(t, p.A.Scope, firstRun, 2, a3, a4))
			},
			want: application.ErrAlreadyExists,
		},
		{
			name: "a fact from another scope, last in the commit",
			commit: func(t *testing.T, store *outbound.Store, run *domain.DedupRun) error {
				clusters := []domain.DuplicateCluster{formed(t, p.A.Scope, firstRun, 1, a1, a2)}
				events, err := run.Complete(clusters, at)
				if err != nil {
					t.Fatal(err)
				}
				_, foreign, err := domain.AcceptRun(p.B.Scope, runIdOf(t, firstRun), defaultThreshold(t), at)
				if err != nil {
					t.Fatal(err)
				}
				return store.Runs().SaveCompleted(ctx, p.A.Scope, testFences, run, run.Version()-1, clusters, append(events, foreign...))
			},
			want: outbound.ErrUnscoped,
		},
		{
			name: "a cluster the pass does not record",
			commit: func(t *testing.T, store *outbound.Store, run *domain.DedupRun) error {
				recorded := formed(t, p.A.Scope, firstRun, 1, a1, a2)
				events, err := run.Complete([]domain.DuplicateCluster{recorded}, at)
				if err != nil {
					t.Fatal(err)
				}
				extra := formed(t, p.A.Scope, firstRun, 2, a3, a4)
				return store.Runs().SaveCompleted(ctx, p.A.Scope, testFences, run, run.Version()-1,
					[]domain.DuplicateCluster{recorded, extra}, events)
			},
			want: application.ErrRefused,
		},
		{
			name: "a cluster the pass records but the commit leaves out",
			commit: func(t *testing.T, store *outbound.Store, run *domain.DedupRun) error {
				c1, c2 := formed(t, p.A.Scope, firstRun, 1, a1, a2), formed(t, p.A.Scope, firstRun, 2, a3, a4)
				events, err := run.Complete([]domain.DuplicateCluster{c1, c2}, at)
				if err != nil {
					t.Fatal(err)
				}
				return store.Runs().SaveCompleted(ctx, p.A.Scope, testFences, run, run.Version()-1, []domain.DuplicateCluster{c1, c1}, events)
			},
			want: application.ErrRefused,
		},
		{
			name: "a pass that has not completed",
			commit: func(t *testing.T, store *outbound.Store, run *domain.DedupRun) error {
				return store.Runs().SaveCompleted(ctx, p.A.Scope, testFences, run, run.Version(),
					[]domain.DuplicateCluster{formed(t, p.A.Scope, firstRun, 1, a1, a2)}, nil)
			},
			want: application.ErrRefused,
		},
		{
			name: "one article claimed by two clusters in one commit",
			commit: func(t *testing.T, store *outbound.Store, run *domain.DedupRun) error {
				c1, c2 := formed(t, p.A.Scope, firstRun, 1, a1, a2), formed(t, p.A.Scope, firstRun, 2, a2, a3)
				forged := completedAs(t, p.A.Scope, firstRun, run.Version()+1, 4, c1, c2)
				return store.Runs().SaveCompleted(ctx, p.A.Scope, testFences, forged, run.Version(), []domain.DuplicateCluster{c1, c2}, nil)
			},
			want: application.ErrAlreadyExists,
		},
		{
			name: "a cluster from another scope under a recorded id",
			commit: func(t *testing.T, store *outbound.Store, run *domain.DedupRun) error {
				theirs := formed(t, p.B.Scope, firstRun, 1, a1, a2)
				forged := completedAs(t, p.A.Scope, firstRun, run.Version()+1, 4, theirs)
				return store.Runs().SaveCompleted(ctx, p.A.Scope, testFences, forged, run.Version(), []domain.DuplicateCluster{theirs}, nil)
			},
			want: outbound.ErrUnscoped,
		},
		{
			name: "a pass that was never created",
			commit: func(t *testing.T, store *outbound.Store, run *domain.DedupRun) error {
				c1 := formed(t, p.A.Scope, secondRun, 1, a1, a2)
				stranger := completedAs(t, p.A.Scope, secondRun, 3, 2, c1)
				return store.Runs().SaveCompleted(ctx, p.A.Scope, testFences, stranger, 2, []domain.DuplicateCluster{c1}, nil)
			},
			want: application.ErrNotFound,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newStore(t)
			run := clustering(t, store, p.A.Scope, firstRun, 4)
			if tc.arrange != nil {
				tc.arrange(t, store)
			}
			before := observe(t, store, p.A.Scope, firstRun)

			err := tc.commit(t, store, run)
			if !errors.Is(err, tc.want) {
				t.Fatalf("the commit returned %v, want %v", err, tc.want)
			}
			if after := observe(t, store, p.A.Scope, firstRun); after != before {
				t.Errorf("a refused commit changed the partition from %+v to %+v", before, after)
			}
			if before.state != domain.StateClustering {
				t.Errorf("the pass reads as %s, want CLUSTERING", before.state)
			}
			for ordinal := 1; ordinal <= 2; ordinal++ {
				id, err := domain.ClusterIdFor(runIdOf(t, firstRun), ordinal)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := store.Clusters().Load(ctx, p.A.Scope, id); !application.IsNotFound(err) {
					t.Errorf("cluster %d of the refused pass was stored: %v", ordinal, err)
				}
			}
		})
	}
}

// Creating a pass with a fact from another scope refuses the whole write, not
// just the fact: the run is not stored and nothing reaches the outbox.
func TestARefusedCreateStoresNeitherTheRunNorItsFacts(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	run, accepted, err := domain.AcceptRun(p.A.Scope, runIdOf(t, firstRun), defaultThreshold(t), at)
	if err != nil {
		t.Fatal(err)
	}
	_, foreign, err := domain.AcceptRun(p.B.Scope, runIdOf(t, firstRun), defaultThreshold(t), at)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Runs().Create(context.Background(), p.A.Scope, testFences, run, append(accepted, foreign...)); err == nil {
		t.Fatal("a pass carrying another tenant's fact was created")
	}
	if got := observe(t, store, p.A.Scope, firstRun); got != (observed{}) {
		t.Errorf("a refused create left %+v behind", got)
	}
}

// TestTenantIsolationACompletionLandsOnlyInItsOwnTenant gives Tenant A and
// Tenant B the same run id, the same article ids and so the same derived
// cluster ids. Only scope separates them, and A's commit never lands in B.
func TestTenantIsolationACompletionLandsOnlyInItsOwnTenant(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	a1 := candidate(t, 1, "https://news.example/corridor", "Corridor opens", "One.", at)
	a2 := candidate(t, 2, "https://news.example/corridor?ref=x", "Corridor opens", "Two.", at.Add(1))

	runA := clustering(t, store, p.A.Scope, firstRun, 2)
	runB := clustering(t, store, p.B.Scope, firstRun, 2)
	clusterA := formed(t, p.A.Scope, firstRun, 1, a1, a2)
	clusterB := formed(t, p.B.Scope, firstRun, 1, a1, a2)
	if clusterA.Id() != clusterB.Id() {
		t.Fatal("the fixture needs identical cluster ids so that only scope can separate them")
	}
	bBefore := observe(t, store, p.B.Scope, firstRun)

	eventsA, err := runA.Complete([]domain.DuplicateCluster{clusterA}, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Runs().SaveCompleted(ctx, p.A.Scope, testFences, runA, runA.Version()-1, []domain.DuplicateCluster{clusterA}, eventsA); err != nil {
		t.Fatalf("tenant A's completion: %v", err)
	}
	if got := observe(t, store, p.B.Scope, firstRun); got != bBefore {
		t.Errorf("tenant A's completion changed tenant B's partition from %+v to %+v", bBefore, got)
	}
	if _, err := store.Clusters().Load(ctx, p.B.Scope, clusterA.Id()); !application.IsNotFound(err) {
		t.Errorf("tenant B loaded tenant A's cluster by its id: %v", err)
	}

	// A's completion replayed under B's scope is refused whole, although B
	// holds a run with that id at the version A's completion expects.
	if err := store.Runs().SaveCompleted(ctx, p.B.Scope, testFences, runA, runA.Version()-1, []domain.DuplicateCluster{clusterA}, eventsA); err == nil {
		t.Error("tenant A's completion was committed under tenant B's scope")
	}
	if got := observe(t, store, p.B.Scope, firstRun); got != bBefore {
		t.Errorf("a refused cross-tenant commit changed tenant B's partition to %+v", got)
	}

	// B's own identical completion lands in B: A's member reservations are
	// A's, not a global claim on the article ids.
	aAfter := observe(t, store, p.A.Scope, firstRun)
	if err := complete(t, store, p.B.Scope, runB, clusterB); err != nil {
		t.Fatalf("tenant B's completion: %v", err)
	}
	if got := observe(t, store, p.B.Scope, firstRun); got.state != domain.StateCompleted || got.clusters != 1 {
		t.Errorf("tenant B's partition holds %+v after its own completion", got)
	}
	if got := observe(t, store, p.A.Scope, firstRun); got != aAfter {
		t.Errorf("tenant B's completion changed tenant A's partition from %+v to %+v", aAfter, got)
	}
}

// TestTenantIsolationAPlatformContextCannotCommitACompletion: the platform
// scope, and no scope at all, have no dedup partition, so a completion under
// either is refused and the tenant's pass is untouched.
func TestTenantIsolationAPlatformContextCannotCommitACompletion(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	a1 := candidate(t, 1, "https://news.example/corridor", "Corridor opens", "One.", at)
	a2 := candidate(t, 2, "https://news.example/corridor?ref=x", "Corridor opens", "Two.", at.Add(1))

	run := clustering(t, store, p.A.Scope, firstRun, 2)
	before := observe(t, store, p.A.Scope, firstRun)
	cluster := formed(t, p.A.Scope, firstRun, 1, a1, a2)
	events, err := run.Complete([]domain.DuplicateCluster{cluster}, at)
	if err != nil {
		t.Fatal(err)
	}

	for name, scope := range map[string]sk.DataScope{"platform": p.Platform.Scope, "unset": {}} {
		err := store.Runs().SaveCompleted(ctx, scope, testFences, run, run.Version()-1, []domain.DuplicateCluster{cluster}, events)
		if !errors.Is(err, outbound.ErrUnscoped) {
			t.Errorf("a completion under the %s scope returned %v, want a key refusal", name, err)
		}
	}
	if got := observe(t, store, p.A.Scope, firstRun); got != before {
		t.Errorf("a refused platform commit changed tenant A's partition from %+v to %+v", before, got)
	}
}
