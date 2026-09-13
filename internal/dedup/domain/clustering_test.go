package domain_test

import (
	"errors"
	"fmt"
	"math/rand"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

var t0 = time.Date(2026, 9, 13, 9, 0, 0, 0, time.UTC)

// articleId builds a distinct opaque article id for index n.
func articleId(n int) string { return fmt.Sprintf("art_%018dq%03d", 0, n)[:26] }

func idSource(t *testing.T) func() (domain.ClusterId, error) {
	t.Helper()
	n := 0
	return func() (domain.ClusterId, error) {
		n++
		return domain.ParseClusterId(fmt.Sprintf("dcl_%018dc%03d", 0, n)[:26])
	}
}

func candidate(t *testing.T, n int, url, title, body string, published time.Time) domain.Candidate {
	t.Helper()
	ref, err := domain.NewArticleRef(articleId(n), 1)
	if err != nil {
		t.Fatalf("ref %d: %v", n, err)
	}
	var canonical domain.CanonicalUrl
	if url != "" {
		canonical, err = domain.Canonicalize(url)
		if err != nil {
			t.Fatalf("url %d: %v", n, err)
		}
	}
	c, err := domain.NewCandidate(ref, canonical, domain.ComputeFingerprint(title, body), published)
	if err != nil {
		t.Fatalf("candidate %d: %v", n, err)
	}
	return c
}

func threshold(t *testing.T) domain.Threshold {
	t.Helper()
	th, err := domain.NewThreshold(domain.DefaultThresholdBits)
	if err != nil {
		t.Fatal(err)
	}
	return th
}

// The decision does not depend on the order the candidates arrived in. This is
// the property the context exists to have: an editor who asks why two articles
// were merged, from a replay a week later, gets the same answer.
func TestClusteringIsIndependentOfInputOrder(t *testing.T) {
	p := tenanttest.Paired(t)
	th := threshold(t)

	base := []domain.Candidate{
		candidate(t, 1, "https://a.example.com/charging-corridor", "Charging corridor opens", "The corridor spans four provinces and opens in spring.", t0),
		candidate(t, 2, "https://b.example.com/story?utm_source=x", "Charging corridor opens", "The corridor spans four provinces and opens in spring.", t0.Add(time.Hour)),
		candidate(t, 3, "https://c.example.com/unrelated", "Tariffs fall in three cities", "Three operators cut their per-kilowatt-hour price this week.", t0.Add(2*time.Hour)),
		candidate(t, 4, "https://d.example.com/story-again", "Charging corridor opens across provinces", "The corridor spans four provinces and opens in spring.", t0.Add(3*time.Hour)),
	}

	want, err := domain.Cluster(p.A.Scope, base, th, idSource(t), t0)
	if err != nil {
		t.Fatalf("Cluster: %v", err)
	}
	if len(want) == 0 {
		t.Fatal("the fixture produced no clusters, so this proves nothing")
	}

	rng := rand.New(rand.NewSource(1))
	for attempt := 0; attempt < 40; attempt++ {
		shuffled := append([]domain.Candidate{}, base...)
		rng.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })

		got, err := domain.Cluster(p.A.Scope, shuffled, th, idSource(t), t0)
		if err != nil {
			t.Fatalf("attempt %d: %v", attempt, err)
		}
		if len(got) != len(want) {
			t.Fatalf("attempt %d produced %d clusters, want %d", attempt, len(got), len(want))
		}
		for i := range got {
			if got[i].Primary() != want[i].Primary() {
				t.Fatalf("attempt %d cluster %d chose a different primary", attempt, i)
			}
			gm, wm := got[i].Members(), want[i].Members()
			if len(gm) != len(wm) {
				t.Fatalf("attempt %d cluster %d has %d members, want %d", attempt, i, len(gm), len(wm))
			}
			for j := range gm {
				if gm[j] != wm[j] {
					t.Fatalf("attempt %d cluster %d member %d differs", attempt, i, j)
				}
			}
		}
	}
}

// The primary is the oldest member, with the lowest article id breaking a tie.
// The rule is stated, not chosen per cluster.
func TestThePrimaryIsTheOldestMember(t *testing.T) {
	p := tenanttest.Paired(t)
	same := "Charging corridor opens"
	body := "The corridor spans four provinces and opens in spring."

	later := candidate(t, 9, "https://a.example.com/one", same, body, t0.Add(time.Hour))
	earlier := candidate(t, 5, "https://b.example.com/two", same, body, t0)

	clusters, err := domain.Cluster(p.A.Scope, []domain.Candidate{later, earlier}, threshold(t), idSource(t), t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(clusters) != 1 {
		t.Fatalf("clusters = %d, want 1", len(clusters))
	}
	if clusters[0].Primary().Id() != earlier.Ref().Id() {
		t.Errorf("primary = %s, want the older article", clusters[0].Primary().Id())
	}

	// A tie on time is broken by id, so the answer is still the same twice.
	tieA := candidate(t, 2, "https://a.example.com/x", same, body, t0)
	tieB := candidate(t, 1, "https://b.example.com/y", same, body, t0)
	tied, err := domain.Cluster(p.A.Scope, []domain.Candidate{tieA, tieB}, threshold(t), idSource(t), t0)
	if err != nil {
		t.Fatal(err)
	}
	if tied[0].Primary().Id() != articleId(1) {
		t.Errorf("tie-break primary = %s, want the lowest id", tied[0].Primary().Id())
	}
}

// An article is in at most one cluster, even when the matches only chain
// together: A matches B and B matches C makes one story, not two overlapping
// pairs with no rule to say which is real.
func TestGroupingIsTransitiveSoAnArticleIsInOneCluster(t *testing.T) {
	p := tenanttest.Paired(t)
	// Three texts, each close to its neighbour, the ends further apart.
	a := candidate(t, 1, "https://a.example.com/1", "Charging corridor opens across four provinces", "Opens in spring with sixty chargers on the route.", t0)
	b := candidate(t, 2, "https://b.example.com/2", "Charging corridor opens across four provinces", "Opens in spring with sixty chargers on the route today.", t0.Add(time.Hour))
	c := candidate(t, 3, "https://c.example.com/3", "Charging corridor opens across four provinces", "Opens in spring with sixty chargers on the route today and tomorrow.", t0.Add(2*time.Hour))

	clusters, err := domain.Cluster(p.A.Scope, []domain.Candidate{a, b, c}, threshold(t), idSource(t), t0)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, cluster := range clusters {
		for _, m := range cluster.Members() {
			seen[m.Id()]++
		}
	}
	for id, count := range seen {
		if count > 1 {
			t.Errorf("article %s is in %d clusters", id, count)
		}
	}
}

// The same address is the same article, whatever the text does. That is what
// makes a link shared on three channels one article rather than three.
func TestTheSameCanonicalUrlIsAlwaysOneArticle(t *testing.T) {
	p := tenanttest.Paired(t)
	// Same article, three ways of linking to it, and deliberately different text.
	one := candidate(t, 1, "https://www.Example.com/story/", "Corridor opens", "First wire copy.", t0)
	two := candidate(t, 2, "https://example.com/story?utm_source=newsletter&utm_campaign=daily", "Something else entirely", "A completely different body of text about tariffs.", t0.Add(time.Hour))
	three := candidate(t, 3, "http://example.com/story#section-2", "Third headline", "Yet another unrelated body about chargers.", t0.Add(2*time.Hour))

	clusters, err := domain.Cluster(p.A.Scope, []domain.Candidate{one, two, three}, threshold(t), idSource(t), t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(clusters) != 1 || clusters[0].Size() != 3 {
		t.Fatalf("clusters = %d; the same address was read as different articles", len(clusters))
	}
}

// Unrelated stories are left alone: a deduplicator that merges everything is
// worse than none, because it hides articles rather than tidying them.
func TestUnrelatedStoriesAreNotMerged(t *testing.T) {
	p := tenanttest.Paired(t)
	a := candidate(t, 1, "https://a.example.com/1", "Charging corridor opens across four provinces", "Sixty chargers along the route open in spring.", t0)
	b := candidate(t, 2, "https://b.example.com/2", "Battery plant announced in the north", "A manufacturer will build cells near the port from next year.", t0.Add(time.Hour))
	c := candidate(t, 3, "https://c.example.com/3", "Tariffs fall in three cities", "Three operators cut their per-kilowatt-hour price this week.", t0.Add(2*time.Hour))

	clusters, err := domain.Cluster(p.A.Scope, []domain.Candidate{a, b, c}, threshold(t), idSource(t), t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(clusters) != 0 {
		t.Errorf("three unrelated stories produced %d clusters", len(clusters))
	}
}

// A single article is not a duplicate of anything, so it is not a decision
// anyone has to read.
func TestASingleArticleIsNotACluster(t *testing.T) {
	p := tenanttest.Paired(t)
	only := candidate(t, 1, "https://a.example.com/1", "Corridor opens", "Body text.", t0)
	clusters, err := domain.Cluster(p.A.Scope, []domain.Candidate{only}, threshold(t), idSource(t), t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(clusters) != 0 {
		t.Errorf("a lone article produced %d clusters", len(clusters))
	}
	if _, err := domain.Cluster(p.A.Scope, nil, threshold(t), idSource(t), t0); err != nil {
		t.Errorf("an empty run failed rather than producing nothing: %v", err)
	}
}

// Duplicate decisions are tenant-owned.
func TestTenantIsolationClusteringIsTenantOwned(t *testing.T) {
	one := candidate(t, 1, "https://a.example.com/1", "Corridor opens", "Body.", t0)
	two := candidate(t, 2, "https://a.example.com/1", "Corridor opens", "Body.", t0)
	for name, scope := range map[string]sk.DataScope{"platform": sk.PlatformScope(), "unset": {}} {
		t.Run(name, func(t *testing.T) {
			if _, err := domain.Cluster(scope, []domain.Candidate{one, two}, threshold(t), idSource(t), t0); !errors.Is(err, domain.ErrInvalidScope) {
				t.Errorf("clustering ran under the %s scope: %v", name, err)
			}
		})
	}
}

// The same article offered twice to one run is a caller error, not something to
// silently absorb into a cluster with itself.
func TestAnArticleOfferedTwiceIsRefused(t *testing.T) {
	p := tenanttest.Paired(t)
	one := candidate(t, 1, "https://a.example.com/1", "Corridor opens", "Body.", t0)
	if _, err := domain.Cluster(p.A.Scope, []domain.Candidate{one, one}, threshold(t), idSource(t), t0); !errors.Is(err, domain.ErrDuplicateMember) {
		t.Errorf("the same article was offered twice and accepted: %v", err)
	}
}
