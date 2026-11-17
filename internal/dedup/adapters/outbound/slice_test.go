package outbound_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

var at = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

// candidates is a fixed CandidateSource: the same articles for every scope,
// which is exactly what makes a tenant-isolation failure visible. If the store
// leaked, both tenants would see one another's clusters over identical inputs.
type candidates struct {
	items map[string][]domain.Candidate
	err   error
}

func (c candidates) Candidates(ctx context.Context, scope sk.DataScope, limit int) ([]domain.Candidate, error) {
	if c.err != nil {
		return nil, c.err
	}
	got := c.items[scope.String()]
	if limit < len(got) {
		got = got[:limit]
	}
	return got, nil
}

func article(t *testing.T, n int) string {
	t.Helper()
	gen := sk.NewSequentialIdGenerator()
	var last string
	for i := 0; i < n; i++ {
		last = gen.NewId()
	}
	return "art_" + last
}

func candidate(t *testing.T, n int, url, title, body string, published time.Time) domain.Candidate {
	t.Helper()
	ref, err := domain.NewArticleRef(article(t, n), 1)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := domain.Canonicalize(url)
	if err != nil {
		t.Fatal(err)
	}
	c, err := domain.NewCandidate(ref, canonical, domain.ComputeFingerprint(title, body), published)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func service(t *testing.T, store *outbound.Store, source application.CandidateSource) *application.Service {
	t.Helper()
	s, err := application.NewService(store.Runs(), store.Clusters(), store.Proposals(), source,
		sk.NewFixedClock(at), sk.NewSequentialIdGenerator())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return s
}

// The whole slice: a pass reads candidates, decides, stores the clusters, and
// leaves a fact in the outbox that maps to EVT-DED-001.
func TestAPassDecidesStoresAndAnnouncesItself(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	source := candidates{items: map[string][]domain.Candidate{
		p.A.Scope.String(): {
			candidate(t, 1, "https://news.example/corridor", "Corridor opens", "The corridor opens in March.", at),
			candidate(t, 2, "https://www.news.example/corridor?utm_source=x", "Corridor opens", "Different words entirely.", at.Add(time.Hour)),
			candidate(t, 3, "https://other.example/battery", "Battery plant delayed", "Construction slipped two quarters.", at.Add(2*time.Hour)),
		},
	}}
	svc := service(t, store, source)

	result, err := svc.RunDedup(context.Background(), p.A.Context, application.RunDedupCommand{
		AssertedTenant: p.A.Tenant.String(),
	})
	if err != nil {
		t.Fatalf("RunDedup: %v", err)
	}
	if result.State != domain.StateCompleted.String() || result.CandidateCount != 3 ||
		result.ClusterCount != 1 || result.DuplicateCount != 1 || result.ThresholdBits != domain.DefaultThresholdBits {
		t.Fatalf("the pass reported %+v", result)
	}

	page, err := svc.ListClusters(context.Background(), p.A.Context, p.A.Tenant.String(), application.PageRequest{})
	if err != nil {
		t.Fatalf("ListClusters: %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].Size != 2 || page.Items[0].PrimaryId != article(t, 1) {
		t.Fatalf("the stored decision is %+v", page.Items)
	}

	// The run is readable afterwards, and the facts are in the outbox.
	back, err := svc.GetRun(context.Background(), p.A.Context, p.A.Tenant.String(), result.RunId)
	if err != nil || back.ClusterCount != 1 {
		t.Fatalf("GetRun: %+v %v", back, err)
	}

	pending, err := store.PendingFacts(p.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	var completions int
	for _, record := range pending {
		if record.TenantId != p.A.Tenant.String() {
			t.Errorf("a fact in tenant A's outbox names %s", record.TenantId)
		}
		publication, ok, err := outbound.ToIntegrationEvent(p.A.Scope,
			outbound.Origin{Placement: "eu-west-1a", AuthorityEpoch: 1, TenantEpoch: 1}, "evt_1", record.Event)
		if err != nil {
			t.Fatalf("ToIntegrationEvent: %v", err)
		}
		if !ok {
			continue
		}
		completions++
		if publication.Envelope.EventType != events.DedupRunCompleted ||
			publication.Envelope.Scope.TenantId != p.A.Tenant.String() ||
			publication.Envelope.IdempotencyKey != result.RunId {
			t.Errorf("the published fact is %+v", publication.Envelope)
		}
		payload, ok := publication.Payload.(events.DedupRunCompletedV1)
		if !ok || payload.ClusterCount != 1 || payload.ThresholdBits != domain.DefaultThresholdBits {
			t.Errorf("the published payload is %+v", publication.Payload)
		}
	}
	// Exactly one fact crosses the boundary. The accepted, started and
	// cluster-formed facts stay local.
	if completions != 1 {
		t.Errorf("%d facts crossed the context boundary, want 1", completions)
	}
	if len(pending) < 4 {
		t.Errorf("the local facts were not recorded: %d rows", len(pending))
	}
}

// TestTenantIsolationOnePassNeverSeesAnotherTenantsArticles gives both tenants
// the same articles and checks each sees only its own decisions.
func TestTenantIsolationOnePassNeverSeesAnotherTenantsArticles(t *testing.T) {
	p := tenanttest.Paired(t)
	pair := []domain.Candidate{
		candidate(t, 1, "https://news.example/corridor", "Corridor opens", "The corridor opens in March.", at),
		candidate(t, 2, "https://news.example/corridor?ref=x", "Corridor opens", "Other words.", at.Add(time.Hour)),
	}
	store := outbound.NewStore()
	svc := service(t, store, candidates{items: map[string][]domain.Candidate{
		p.A.Scope.String(): pair,
		p.B.Scope.String(): pair,
	}})

	for _, fixture := range []tenanttest.Fixture{p.A, p.B} {
		if _, err := svc.RunDedup(context.Background(), fixture.Context, application.RunDedupCommand{
			AssertedTenant: fixture.Tenant.String(),
		}); err != nil {
			t.Fatalf("%s: RunDedup: %v", fixture.Name, err)
		}
	}

	// The same two articles are one cluster in each tenant, separately. If the
	// member reservation were global, the second pass would have been refused.
	for _, fixture := range []tenanttest.Fixture{p.A, p.B} {
		page, err := svc.ListClusters(context.Background(), fixture.Context, fixture.Tenant.String(), application.PageRequest{})
		if err != nil {
			t.Fatalf("%s: ListClusters: %v", fixture.Name, err)
		}
		if len(page.Items) != 1 {
			t.Fatalf("%s sees %d clusters, want 1", fixture.Name, len(page.Items))
		}
		view, err := svc.GetCluster(context.Background(), fixture.Context, fixture.Tenant.String(), page.Items[0].Id)
		if err != nil {
			t.Fatalf("%s: GetCluster: %v", fixture.Name, err)
		}
		if view.Primary.ArticleId != page.Items[0].PrimaryId || view.RunId == "" || len(view.Members) != 2 {
			t.Fatalf("%s: GetCluster view mismatch: %+v", fixture.Name, view)
		}
	}

	// Tenant A cannot assert tenant B, and cannot read B's run or cluster.
	if _, err := svc.ListClusters(context.Background(), p.A.Context, p.B.Tenant.String(), application.PageRequest{}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("tenant A listed tenant B's clusters: %v", err)
	}
	bPage, err := svc.ListClusters(context.Background(), p.B.Context, p.B.Tenant.String(), application.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetCluster(context.Background(), p.A.Context, "", bPage.Items[0].Id); !errors.Is(err, application.ErrNotFound) {
		t.Errorf("tenant A read tenant B's cluster: %v", err)
	}
	aRuns, err := store.Runs().Load(context.Background(), p.A.Scope, mustRunId(t, bPage.Items[0].Id))
	if err == nil {
		t.Errorf("tenant A loaded a run by tenant B's cluster id: %+v", aRuns)
	}
}

func mustRunId(t *testing.T, _ string) domain.RunId {
	t.Helper()
	id, err := domain.ParseRunId("drn_4k7m2q9x3b8vn5htgpr61z")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// A pass that cannot read its candidates closes as failed rather than
// disappearing, and decides nothing.
func TestAPassThatCannotReadItsCandidatesClosesAsFailed(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	svc := service(t, store, candidates{err: errors.New("the projection is unavailable")})

	result, err := svc.RunDedup(context.Background(), p.A.Context, application.RunDedupCommand{})
	if !errors.Is(err, application.ErrRefused) {
		t.Fatalf("a broken pass did not refuse: %v", err)
	}
	if result.State != domain.StateFailed.String() || result.ClusterCount != 0 {
		t.Errorf("a failed pass reported %+v", result)
	}
	page, err := svc.ListClusters(context.Background(), p.A.Context, "", application.PageRequest{})
	if err != nil || len(page.Items) != 0 {
		t.Errorf("a failed pass left %d clusters behind: %v", len(page.Items), err)
	}
}

// The grant register is enforced: reading, running and reviewing are separate
// capabilities, and holding one does not imply another.
func TestEachUseCaseRequiresItsOwnGrant(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	svc := service(t, store, candidates{})

	readOnly := p.A.WithGrants(t, application.GrantRead)
	if _, err := svc.RunDedup(context.Background(), readOnly, application.RunDedupCommand{}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("a read grant started a pass: %v", err)
	}
	if _, err := svc.ProposeMerge(context.Background(), readOnly, application.ProposeMergeCommand{}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("a read grant recorded a proposal: %v", err)
	}

	runOnly := p.A.WithGrants(t, application.GrantRun)
	if _, err := svc.ListClusters(context.Background(), runOnly, "", application.PageRequest{}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("a run grant listed clusters: %v", err)
	}
	if _, err := svc.AnswerProposal(context.Background(), runOnly, application.AnswerProposalCommand{}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("a run grant answered a proposal: %v", err)
	}

	none := p.A.WithGrants(t)
	if _, err := svc.GetRun(context.Background(), none, "", "drn_4k7m2q9x3b8vn5htgpr61z"); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("a membership with no grants read a run: %v", err)
	}
}
