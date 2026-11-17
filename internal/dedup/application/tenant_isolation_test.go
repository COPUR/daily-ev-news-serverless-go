package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func TestTenantIsolationGetClusterSeparatesTenantsWithIdenticalClusterIds(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()

	sharedClusterId, err := domain.ParseClusterId("dcl_2m9q4x7k3b8vn5htgpr61z")
	if err != nil {
		t.Fatalf("ParseClusterId: %v", err)
	}
	runA, err := domain.ParseRunId("drn_2m9q4x7k3b8vn5htgpr61z")
	if err != nil {
		t.Fatalf("ParseRunId A: %v", err)
	}
	runB, err := domain.ParseRunId("drn_4k7m2q9x3b8vn5htgpr61z")
	if err != nil {
		t.Fatalf("ParseRunId B: %v", err)
	}
	onlyBId, err := domain.ParseClusterId("dcl_4k7m2q9x3b8vn5htgpr61z")
	if err != nil {
		t.Fatalf("ParseClusterId onlyB: %v", err)
	}

	gen := sk.NewSequentialIdGenerator()
	art1 := "art_" + gen.NewId()
	art2 := "art_" + gen.NewId()
	art3 := "art_" + gen.NewId()

	clusterA := buildCluster(t, p.A.Scope, sharedClusterId, runA, art1, art2, p.Now)
	clusterB := buildCluster(t, p.B.Scope, sharedClusterId, runB, art2, art1, p.Now)
	onlyB := buildCluster(t, p.B.Scope, onlyBId, runB, art1, art3, p.Now)

	clusters := &scopedClusters{
		rows: map[string]domain.DuplicateCluster{
			p.A.Scope.String() + "|" + sharedClusterId.String(): clusterA,
			p.B.Scope.String() + "|" + sharedClusterId.String(): clusterB,
			p.B.Scope.String() + "|" + onlyBId.String():         onlyB,
		},
	}
	svc, err := application.NewService(stubRuns{}, clusters, stubProposals{}, stubCandidates{}, p.Clock, p.Ids)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	gotA, err := svc.GetCluster(ctx, p.A.Context, p.A.Tenant.String(), sharedClusterId.String())
	if err != nil {
		t.Fatalf("Tenant A GetCluster: %v", err)
	}
	if gotA.Id != sharedClusterId.String() || gotA.RunId != runA.String() || gotA.Primary.ArticleId != clusterA.Primary().Id() || len(gotA.Members) != 2 {
		t.Fatalf("Tenant A cluster view = %+v", gotA)
	}

	gotB, err := svc.GetCluster(ctx, p.B.Context, p.B.Tenant.String(), sharedClusterId.String())
	if err != nil {
		t.Fatalf("Tenant B GetCluster: %v", err)
	}
	if gotB.Id != sharedClusterId.String() || gotB.RunId != runB.String() || gotB.Primary.ArticleId != clusterB.Primary().Id() || len(gotB.Members) != 2 {
		t.Fatalf("Tenant B cluster view = %+v", gotB)
	}
	if gotA.Primary.ArticleId == gotB.Primary.ArticleId || gotA.RunId == gotB.RunId {
		t.Fatalf("Tenant A and Tenant B shared cluster payload: A=%+v B=%+v", gotA, gotB)
	}

	// Missing in A while existing in B must fail with ErrNotFound.
	if _, err := svc.GetCluster(ctx, p.A.Context, "", onlyBId.String()); !errors.Is(err, application.ErrNotFound) {
		t.Errorf("Tenant A read Tenant B's cluster = %v, want ErrNotFound", err)
	}

	// Tenant A asserting Tenant B is refused flat before reading storage.
	beforeCalls := clusters.loads
	if _, err := svc.GetCluster(ctx, p.A.Context, p.B.Tenant.String(), sharedClusterId.String()); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("Tenant A asserted Tenant B = %v, want ErrNotAdmitted", err)
	}
	// Missing pipeline:read grant is refused flat before reading storage.
	for _, actor := range []sk.TenantContext{
		p.A.WithGrants(t),
		p.A.WithGrants(t, application.GrantRun),
		p.A.WithGrants(t, application.GrantReview),
		p.Platform.Context,
	} {
		if _, err := svc.GetCluster(ctx, actor, "", sharedClusterId.String()); !errors.Is(err, application.ErrNotAdmitted) {
			t.Errorf("actor %v GetCluster = %v, want ErrNotAdmitted", actor.Subject(), err)
		}
	}
	if _, err := svc.GetCluster(ctx, p.A.Context, "", "bad-id"); !errors.Is(err, application.ErrInvalidCommand) {
		t.Errorf("malformed clusterId = %v, want ErrInvalidCommand", err)
	}
	if clusters.loads != beforeCalls {
		t.Errorf("refused calls reached ClusterRepository.Load %d times", clusters.loads-beforeCalls)
	}
}

func TestTenantIsolationGetClusterRefusesCrossTenantAdapterLeak(t *testing.T) {
	p := tenanttest.Paired(t)
	clusterId, err := domain.ParseClusterId("dcl_2m9q4x7k3b8vn5htgpr61z")
	if err != nil {
		t.Fatalf("ParseClusterId: %v", err)
	}
	runB, err := domain.ParseRunId("drn_4k7m2q9x3b8vn5htgpr61z")
	if err != nil {
		t.Fatalf("ParseRunId: %v", err)
	}
	gen := sk.NewSequentialIdGenerator()
	foreign := buildCluster(t, p.B.Scope, clusterId, runB, "art_"+gen.NewId(), "art_"+gen.NewId(), p.Now)

	svc, err := application.NewService(stubRuns{}, &leakyClusters{cluster: foreign}, stubProposals{}, stubCandidates{}, p.Clock, p.Ids)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	if _, err := svc.GetCluster(context.Background(), p.A.Context, "", clusterId.String()); !errors.Is(err, application.ErrNotFound) {
		t.Errorf("GetCluster served a leaked foreign cluster: %v", err)
	}
}

func buildCluster(t *testing.T, scope sk.DataScope, id domain.ClusterId, runId domain.RunId, primaryId, duplicateId string, at time.Time) domain.DuplicateCluster {
	t.Helper()
	ref1, err := domain.NewArticleRef(primaryId, 1)
	if err != nil {
		t.Fatalf("NewArticleRef 1: %v", err)
	}
	ref2, err := domain.NewArticleRef(duplicateId, 1)
	if err != nil {
		t.Fatalf("NewArticleRef 2: %v", err)
	}
	fp := domain.ComputeFingerprint("Shared EV headline", "Shared EV story body.")
	c1, err := domain.NewCandidate(ref1, domain.CanonicalUrl{}, fp, at)
	if err != nil {
		t.Fatalf("NewCandidate 1: %v", err)
	}
	c2, err := domain.NewCandidate(ref2, domain.CanonicalUrl{}, fp, at.Add(time.Minute))
	if err != nil {
		t.Fatalf("NewCandidate 2: %v", err)
	}
	cluster, err := domain.NewCluster(scope, id, []domain.Candidate{c1, c2}, at)
	if err != nil {
		t.Fatalf("NewCluster: %v", err)
	}
	withRun, err := cluster.WithRunId(runId)
	if err != nil {
		t.Fatalf("WithRunId: %v", err)
	}
	return withRun
}

type scopedClusters struct {
	stubClusters
	rows  map[string]domain.DuplicateCluster
	loads int
}

func (s *scopedClusters) Load(_ context.Context, scope sk.DataScope, id domain.ClusterId) (domain.DuplicateCluster, error) {
	s.loads++
	c, ok := s.rows[scope.String()+"|"+id.String()]
	if !ok {
		return domain.DuplicateCluster{}, application.ErrNotFound
	}
	return c, nil
}

type leakyClusters struct {
	stubClusters
	cluster domain.DuplicateCluster
}

func (l *leakyClusters) Load(context.Context, sk.DataScope, domain.ClusterId) (domain.DuplicateCluster, error) {
	return l.cluster, nil
}
