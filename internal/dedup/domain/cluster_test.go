package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func clusterId(t *testing.T) domain.ClusterId {
	t.Helper()
	id, err := domain.ParseClusterId("dcl_2m9q4x7k3b8vn5htgpr61z")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// A recorded decision is not editable by whoever asks it a question. Handing
// out the member list must not hand out the cluster.
func TestARecordedClusterCannotBeChangedByItsReaders(t *testing.T) {
	p := tenanttest.Paired(t)
	first := candidate(t, 1, "https://a.example.com/1", "Corridor opens", "Body one.", t0.Add(time.Hour))
	second := candidate(t, 2, "https://b.example.com/2", "Corridor opens", "Body two.", t0)

	cluster, err := domain.NewCluster(p.A.Scope, clusterId(t), []domain.Candidate{first, second}, t0)
	if err != nil {
		t.Fatalf("NewCluster: %v", err)
	}
	if !cluster.Scope().Equal(p.A.Scope) || cluster.Id().String() == "" || cluster.DecidedAt().IsZero() {
		t.Errorf("a cluster does not report itself: %+v", cluster)
	}
	// The oldest member is the primary, whichever order it was offered in.
	if cluster.Primary().Id() != second.Ref().Id() {
		t.Errorf("primary = %s, want the oldest member", cluster.Primary().Id())
	}
	if !cluster.Contains(first.Ref().Id()) || !cluster.Contains(second.Ref().Id()) || cluster.Contains(articleId(9)) {
		t.Error("Contains does not answer membership correctly")
	}

	members := cluster.Members()
	members[0] = domain.ArticleRef{}
	if cluster.Members()[0].IsZero() || cluster.Size() != 2 {
		t.Error("mutating the returned members changed the cluster")
	}
}

// Every way of asserting a decision the evidence does not support is refused.
func TestAClusterRefusesWhatTheEvidenceDoesNotSupport(t *testing.T) {
	p := tenanttest.Paired(t)
	one := candidate(t, 1, "https://a.example.com/1", "Corridor opens", "Body one.", t0)
	two := candidate(t, 2, "https://b.example.com/2", "Corridor opens", "Body two.", t0.Add(time.Hour))
	pair := []domain.Candidate{one, two}

	if _, err := domain.NewCluster(sk.PlatformScope(), clusterId(t), pair, t0); !errors.Is(err, domain.ErrInvalidScope) {
		t.Error("a cluster was recorded under the platform scope")
	}
	if _, err := domain.NewCluster(sk.DataScope{}, clusterId(t), pair, t0); !errors.Is(err, domain.ErrInvalidScope) {
		t.Error("a cluster was recorded under no scope at all")
	}
	if _, err := domain.NewCluster(p.A.Scope, domain.ClusterId{}, pair, t0); !errors.Is(err, domain.ErrInvalidId) {
		t.Error("a cluster with no id was recorded")
	}
	if _, err := domain.NewCluster(p.A.Scope, clusterId(t), []domain.Candidate{one}, t0); !errors.Is(err, domain.ErrClusterTooSmall) {
		t.Error("one article was recorded as a cluster")
	}
	if _, err := domain.NewCluster(p.A.Scope, clusterId(t), nil, t0); !errors.Is(err, domain.ErrClusterTooSmall) {
		t.Error("an empty cluster was recorded")
	}
	if _, err := domain.NewCluster(p.A.Scope, clusterId(t), []domain.Candidate{one, one}, t0); !errors.Is(err, domain.ErrDuplicateMember) {
		t.Error("an article was clustered with itself")
	}

	for _, bad := range []string{"", "dcl", "dcl_", "dcl_short", "DCL_2m9q4x7k3b8vn5htgpr61z", "art_2m9q4x7k3b8vn5htgpr61z"} {
		if _, err := domain.ParseClusterId(bad); !errors.Is(err, domain.ErrInvalidId) {
			t.Errorf("ParseClusterId(%q) was accepted", bad)
		}
	}
	var zero domain.ClusterId
	if !zero.IsZero() || zero.String() != "" {
		t.Error("the zero cluster id is usable")
	}
}

// A stored decision is re-checked when it is read back. Storage is not trusted
// to have preserved what the constructor guaranteed.
func TestAStoredClusterIsRecheckedWhenItIsReadBack(t *testing.T) {
	p := tenanttest.Paired(t)
	first, err := domain.NewArticleRef(articleId(1), 1)
	if err != nil {
		t.Fatal(err)
	}
	second, err := domain.NewArticleRef(articleId(2), 3)
	if err != nil {
		t.Fatal(err)
	}
	members := []domain.ArticleRef{first, second}

	stored, err := domain.RehydrateCluster(p.A.Scope, clusterId(t), first, members, t0)
	if err != nil {
		t.Fatalf("RehydrateCluster: %v", err)
	}
	if stored.Size() != 2 || !stored.Primary().Equal(first) || stored.Members()[1].Revision() != 3 {
		t.Errorf("a stored cluster did not rebuild: %+v", stored)
	}

	outsider, err := domain.NewArticleRef(articleId(7), 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := domain.RehydrateCluster(p.A.Scope, clusterId(t), outsider, members, t0); !errors.Is(err, domain.ErrNoPrimary) {
		t.Error("a stored primary outside the membership was accepted")
	}
	if _, err := domain.RehydrateCluster(p.A.Scope, clusterId(t), first, []domain.ArticleRef{first, first}, t0); !errors.Is(err, domain.ErrDuplicateMember) {
		t.Error("a stored cluster holding one article twice was accepted")
	}
	if _, err := domain.RehydrateCluster(p.A.Scope, clusterId(t), first, []domain.ArticleRef{first}, t0); !errors.Is(err, domain.ErrClusterTooSmall) {
		t.Error("a stored cluster of one was accepted")
	}
	if _, err := domain.RehydrateCluster(sk.PlatformScope(), clusterId(t), first, members, t0); !errors.Is(err, domain.ErrInvalidScope) {
		t.Error("a stored cluster rebuilt under the platform scope")
	}
}

// A candidate is only as good as what it offers the decision: an article, a
// revision, something to compare and a publication time to order by.
func TestACandidateOffersEnoughToDecideOn(t *testing.T) {
	ref, err := domain.NewArticleRef(articleId(1), 1)
	if err != nil {
		t.Fatal(err)
	}
	url := mustUrl(t, "https://news.example/a")
	print := domain.ComputeFingerprint("Corridor opens", "The corridor opens in March.")

	good, err := domain.NewCandidate(ref, url, print, t0)
	if err != nil {
		t.Fatalf("NewCandidate: %v", err)
	}
	if good.Ref().Revision() != 1 || !good.Url().Equal(url) || good.Fingerprint().IsZero() || !good.PublishedAt().Equal(t0.UTC()) {
		t.Errorf("a candidate does not report itself: %+v", good)
	}
	// A URL alone is enough; so is a fingerprint alone. Neither is not.
	if _, err := domain.NewCandidate(ref, url, domain.Fingerprint{}, t0); err != nil {
		t.Errorf("a candidate with only a url was refused: %v", err)
	}
	if _, err := domain.NewCandidate(ref, domain.CanonicalUrl{}, print, t0); err != nil {
		t.Errorf("a candidate with only a fingerprint was refused: %v", err)
	}
	if _, err := domain.NewCandidate(ref, domain.CanonicalUrl{}, domain.Fingerprint{}, t0); !errors.Is(err, domain.ErrInvalidFingerprint) {
		t.Error("a candidate with nothing to compare was accepted")
	}
	if _, err := domain.NewCandidate(domain.ArticleRef{}, url, print, t0); !errors.Is(err, domain.ErrInvalidMember) {
		t.Error("a candidate naming no article was accepted")
	}
	if _, err := domain.NewCandidate(ref, url, print, time.Time{}); !errors.Is(err, domain.ErrInvalidMember) {
		t.Error("a candidate with no publication time was accepted")
	}

	for _, bad := range []struct {
		id       string
		revision uint64
	}{
		{"", 1}, {"art_short", 1}, {articleId(1), 0}, {"dcl_2m9q4x7k3b8vn5htgpr61z", 1},
	} {
		if _, err := domain.NewArticleRef(bad.id, bad.revision); !errors.Is(err, domain.ErrInvalidMember) {
			t.Errorf("NewArticleRef(%q, %d) was accepted", bad.id, bad.revision)
		}
	}
	var zero domain.ArticleRef
	if !zero.IsZero() || zero.Equal(zero) {
		t.Error("an unset article reference is usable and equal to itself")
	}
}

// An unset threshold merges nothing on fingerprints, but an identical URL is
// still decisive: the address is the article.
func TestAnUnsetThresholdStillHonoursAnIdenticalUrl(t *testing.T) {
	same := candidate(t, 1, "https://news.example/a", "Corridor opens", "One.", t0)
	republished := candidate(t, 2, "https://news.example/a?utm_source=x", "Corridor opens", "Two.", t0)
	elsewhere := candidate(t, 3, "https://other.example/b", "Corridor opens", "One.", t0)

	var unset domain.Threshold
	if !unset.Similar(same, republished) {
		t.Error("the same address was not decisive")
	}
	if unset.Similar(same, elsewhere) {
		t.Error("an unset threshold merged two addresses on their text")
	}
}

// A pass's cluster ids derive from the run: the same run names the same
// clusters every time, each ordinal names a different one, and the result is in
// the grammar every other cluster id is checked against.
func TestAClusterIdDerivesFromItsRunAndOrdinal(t *testing.T) {
	run := runId(t)
	first, err := domain.ClusterIdFor(run, 1)
	if err != nil {
		t.Fatalf("ClusterIdFor: %v", err)
	}
	again, err := domain.ClusterIdFor(run, 1)
	if err != nil || again != first {
		t.Errorf("the same run and ordinal derived %s then %s", first, again)
	}
	if _, err := domain.ParseClusterId(first.String()); err != nil {
		t.Errorf("a derived id is outside the grammar: %v", err)
	}
	second, err := domain.ClusterIdFor(run, 2)
	if err != nil || second == first {
		t.Errorf("two ordinals of one run derived %s and %s", first, second)
	}
	other, err := domain.ParseRunId("drn_7h3k9m2q4x8vn5btgpr61z")
	if err != nil {
		t.Fatal(err)
	}
	if elsewhere, err := domain.ClusterIdFor(other, 1); err != nil || elsewhere == first {
		t.Errorf("two runs derived the same first cluster id %s", elsewhere)
	}

	// The supplier counts from one and starts again on every call, so
	// clustering the same inputs twice for one run names the same clusters.
	for round := 0; round < 2; round++ {
		next := domain.ClusterIdsFor(run)
		for ordinal, want := range []domain.ClusterId{first, second} {
			got, err := next()
			if err != nil || got != want {
				t.Errorf("round %d, ordinal %d: got %s (%v), want %s", round, ordinal+1, got, err, want)
			}
		}
	}

	if _, err := domain.ClusterIdFor(domain.RunId{}, 1); !errors.Is(err, domain.ErrInvalidId) {
		t.Errorf("an id was derived from no run: %v", err)
	}
	if _, err := domain.ClusterIdFor(run, 0); !errors.Is(err, domain.ErrInvalidId) {
		t.Errorf("an id was derived for ordinal zero: %v", err)
	}
}
