package outbound_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// Every key this context builds leads with the tenant, and no key can be built
// without one. That is what makes a cross-tenant query unwritable rather than
// merely discouraged.
func TestEveryKeyLeadsWithTheTenantAndNoneCanBeBuiltWithoutOne(t *testing.T) {
	p := tenanttest.Paired(t)
	prefix := p.A.Scope.String()

	pk, err := outbound.PartitionKey(p.A.Scope)
	if err != nil {
		t.Fatalf("PartitionKey: %v", err)
	}
	outboxPk, err := outbound.OutboxPartitionKey(p.A.Scope)
	if err != nil {
		t.Fatalf("OutboxPartitionKey: %v", err)
	}
	for name, key := range map[string]string{"base": pk, "outbox": outboxPk} {
		if !strings.HasPrefix(key, prefix) {
			t.Errorf("the %s partition %q does not lead with the tenant", name, key)
		}
	}
	if pk == outboxPk {
		t.Error("the outbox shares a partition with the decisions")
	}

	// Tenant B builds different keys from the same call.
	otherPk, err := outbound.PartitionKey(p.B.Scope)
	if err != nil {
		t.Fatal(err)
	}
	if otherPk == pk {
		t.Error("two tenants build the same partition key")
	}

	// No scope, and the platform scope, build nothing.
	for name, scope := range map[string]sk.DataScope{"unset": {}, "platform": sk.PlatformScope()} {
		if _, err := outbound.PartitionKey(scope); err == nil {
			t.Errorf("the %s scope built a partition key", name)
		}
		if _, err := outbound.OutboxPartitionKey(scope); err == nil {
			t.Errorf("the %s scope built an outbox partition key", name)
		}
	}
	if _, err := outbound.PartitionKey(sk.DataScope{}); !errors.Is(err, outbound.ErrUnscoped) {
		t.Error("an unset scope did not report itself as unscoped")
	}
	unscoped := outbound.ErrUnscoped.Error()
	if !strings.Contains(unscoped, "dedup_key_unscoped") {
		t.Errorf("the key error does not name its code: %q", unscoped)
	}
}

// A sort key needs the identity it names, in the grammar it was defined with.
func TestASortKeyNeedsTheIdentityItNames(t *testing.T) {
	runId, err := domain.ParseRunId("drn_4k7m2q9x3b8vn5htgpr61z")
	if err != nil {
		t.Fatal(err)
	}
	clusterId, err := domain.ParseClusterId("dcl_2m9q4x7k3b8vn5htgpr61z")
	if err != nil {
		t.Fatal(err)
	}

	for name, build := range map[string]func() (string, error){
		"run":      func() (string, error) { return outbound.RunSortKey(runId) },
		"cluster":  func() (string, error) { return outbound.ClusterSortKey(clusterId) },
		"proposal": func() (string, error) { return outbound.ProposalSortKey(clusterId) },
		"member":   func() (string, error) { return outbound.MemberSortKey(article(t, 1)) },
		"outbox":   func() (string, error) { return outbound.OutboxSortKey(3, "dedup.run.completed.v1") },
	} {
		key, err := build()
		if err != nil || key == "" {
			t.Errorf("the %s sort key was not built: %q %v", name, key, err)
		}
	}

	for name, build := range map[string]func() (string, error){
		"run with no id":      func() (string, error) { return outbound.RunSortKey(domain.RunId{}) },
		"cluster with no id":  func() (string, error) { return outbound.ClusterSortKey(domain.ClusterId{}) },
		"proposal with no id": func() (string, error) { return outbound.ProposalSortKey(domain.ClusterId{}) },
		"member with no id":   func() (string, error) { return outbound.MemberSortKey("") },
		"member not an article": func() (string, error) {
			return outbound.MemberSortKey("dcl_2m9q4x7k3b8vn5htgpr61z")
		},
		"outbox with no event": func() (string, error) { return outbound.OutboxSortKey(1, "") },
	} {
		if _, err := build(); err == nil {
			t.Errorf("a %s was accepted", name)
		} else if !errors.Is(err, &outbound.KeyError{}) {
			t.Errorf("a %s failed with an untyped error: %v", name, err)
		}
	}

	// The sequence is zero-padded so lexical order is chronological order.
	ninth, _ := outbound.OutboxSortKey(9, "e")
	tenth, _ := outbound.OutboxSortKey(10, "e")
	if !(ninth < tenth) {
		t.Errorf("the outbox does not order chronologically: %q then %q", ninth, tenth)
	}
}

// A cluster read back is rebuilt through the aggregate, so storage cannot hand
// back a decision the domain would refuse to make.
func TestAStoredClusterIsReadBackThroughTheAggregate(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	first := candidate(t, 1, "https://news.example/corridor", "Corridor opens", "One.", at)
	second := candidate(t, 2, "https://news.example/corridor?ref=x", "Corridor opens", "Two.", at.Add(1))

	id, err := domain.ParseClusterId("dcl_2m9q4x7k3b8vn5htgpr61z")
	if err != nil {
		t.Fatal(err)
	}
	cluster, err := domain.NewCluster(p.A.Scope, id, []domain.Candidate{first, second}, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Clusters().SaveAll(context.Background(), p.A.Scope, []domain.DuplicateCluster{cluster}); err != nil {
		t.Fatalf("SaveAll: %v", err)
	}

	back, err := store.Clusters().Load(context.Background(), p.A.Scope, id)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if back.Size() != 2 || !back.Primary().Equal(cluster.Primary()) || !back.Scope().Equal(p.A.Scope) {
		t.Errorf("the stored decision came back as %+v", back)
	}

	// Tenant B knows the id and still finds nothing.
	if _, err := store.Clusters().Load(context.Background(), p.B.Scope, id); !application.IsNotFound(err) {
		t.Errorf("tenant B loaded tenant A's cluster: %v", err)
	}

	// An article already spoken for cannot be claimed by a second cluster.
	otherId, err := domain.ParseClusterId("dcl_7h3k9m2q4x8vn5btgpr61z")
	if err != nil {
		t.Fatal(err)
	}
	third := candidate(t, 3, "https://news.example/corridor?utm_id=y", "Corridor opens", "Three.", at.Add(2))
	overlapping, err := domain.NewCluster(p.A.Scope, otherId, []domain.Candidate{second, third}, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Clusters().SaveAll(context.Background(), p.A.Scope, []domain.DuplicateCluster{overlapping}); !errors.Is(err, application.ErrAlreadyExists) {
		t.Errorf("an article was claimed by a second cluster: %v", err)
	}

	// A cluster from another scope cannot be written here even by a direct call.
	theirs, err := domain.NewCluster(p.B.Scope, otherId, []domain.Candidate{first, second}, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Clusters().SaveAll(context.Background(), p.A.Scope, []domain.DuplicateCluster{theirs}); err == nil {
		t.Error("tenant B's cluster was written into tenant A's partition")
	}
}

// A run that was never created cannot be saved, and one saved against a stale
// version is a conflict rather than a silent overwrite.
func TestAStoredRunIsWrittenOnlyAgainstTheVersionItWasRead(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	id, err := domain.ParseRunId("drn_4k7m2q9x3b8vn5htgpr61z")
	if err != nil {
		t.Fatal(err)
	}
	threshold, err := domain.NewThreshold(domain.DefaultThresholdBits)
	if err != nil {
		t.Fatal(err)
	}
	run, accepted, err := domain.AcceptRun(p.A.Scope, id, threshold, at)
	if err != nil {
		t.Fatal(err)
	}

	if err := store.Runs().Save(context.Background(), p.A.Scope, run, 1, accepted); !application.IsNotFound(err) {
		t.Errorf("a run that was never created was saved: %v", err)
	}
	if err := store.Runs().Create(context.Background(), p.A.Scope, run, accepted); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := store.Runs().Create(context.Background(), p.A.Scope, run, accepted); !errors.Is(err, application.ErrAlreadyExists) {
		t.Errorf("the same run was created twice: %v", err)
	}

	started, err := run.Start(2, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Runs().Save(context.Background(), p.A.Scope, run, 99, started); !errors.Is(err, application.ErrVersionConflict) {
		t.Errorf("a stale write was accepted: %v", err)
	}
	if err := store.Runs().Save(context.Background(), p.A.Scope, run, run.Version()-1, started); err != nil {
		t.Fatalf("Save: %v", err)
	}
	back, err := store.Runs().Load(context.Background(), p.A.Scope, id)
	if err != nil || back.State() != domain.StateClustering {
		t.Fatalf("the stored run came back as %+v %v", back, err)
	}
	if _, err := store.Runs().Load(context.Background(), p.B.Scope, id); !application.IsNotFound(err) {
		t.Errorf("tenant B loaded tenant A's run: %v", err)
	}
}
