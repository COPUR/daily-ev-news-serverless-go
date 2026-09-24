package outbound_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

const (
	someRun     = "drn_4k7m2q9x3b8vn5htgpr61z"
	someCluster = "dcl_2m9q4x7k3b8vn5htgpr61z"
)

// partitionBuilders is every partition key builder this context has, each
// called with the same identity whatever the scope, so only the scope can
// separate what two tenants render.
func partitionBuilders(t *testing.T) map[string]func(sk.DataScope) (string, error) {
	t.Helper()
	runId := runIdOf(t, someRun)
	clusterId, err := domain.ParseClusterId(someCluster)
	if err != nil {
		t.Fatal(err)
	}
	articleId := article(t, 1)
	str := func(k keygrammar.PartitionKey, err error) (string, error) { return k.String(), err }
	return map[string]func(sk.DataScope) (string, error){
		"run":      func(s sk.DataScope) (string, error) { return str(outbound.RunKey(s, runId)) },
		"cluster":  func(s sk.DataScope) (string, error) { return str(outbound.ClusterKey(s, clusterId)) },
		"proposal": func(s sk.DataScope) (string, error) { return str(outbound.ProposalKey(s, clusterId)) },
		"member":   func(s sk.DataScope) (string, error) { return str(outbound.MemberKey(s, articleId)) },
		"article":  func(s sk.DataScope) (string, error) { return str(outbound.ArticleKey(s, articleId)) },
		"inbox": func(s sk.DataScope) (string, error) {
			return str(outbound.InboxPartitionKey(s, mustClaim(t, someEvent)))
		},
	}
}

const someEvent = "evt_2m9q4x7k3b8vn5htgpr61z"

// Every partition is the aggregate's own, in the ADR-0003 clause 2 grammar,
// and leads with the tenant. The shapes are pinned here so a change to one is
// a reviewed change to this test, not a side effect.
func TestEveryPartitionIsTheAggregatesOwnAndLeadsWithTheTenant(t *testing.T) {
	p := tenanttest.Paired(t)
	tenant := "TENANT#" + tenanttest.TenantARaw
	want := map[string]string{
		"run":      tenant + "#RUN#" + someRun,
		"cluster":  tenant + "#CLUSTER#" + someCluster,
		"proposal": tenant + "#PROPOSAL#" + someCluster,
		"member":   tenant + "#MEMBER#" + article(t, 1),
		"article":  tenant + "#ARTICLE#" + article(t, 1),
		// An inbox claim is a partition of its own (ADR-0004 clause 6); outbox
		// rows are children of the run, cluster and proposal partitions above.
		"inbox": tenant + "#INBOX#DEDUP_PROJECTOR#FACT#" + someEvent,
	}
	seen := map[string]string{}
	for name, build := range partitionBuilders(t) {
		got, err := build(p.A.Scope)
		if err != nil {
			t.Fatalf("the %s partition: %v", name, err)
		}
		if got != want[name] {
			t.Errorf("the %s partition is %q, want %q", name, got, want[name])
		}
		if other, twice := seen[got]; twice {
			t.Errorf("the %s and %s partitions are the same key %q", name, other, got)
		}
		seen[got] = name
	}
}

// TestTenantIsolationIdenticalIdsRenderDistinctKeysForTenantAAndB builds every
// key from identical identities for Tenant A and Tenant B. Only the scope
// differs, and every key differs with it.
func TestTenantIsolationIdenticalIdsRenderDistinctKeysForTenantAAndB(t *testing.T) {
	p := tenanttest.Paired(t)
	for name, build := range partitionBuilders(t) {
		a, errA := build(p.A.Scope)
		b, errB := build(p.B.Scope)
		if errA != nil || errB != nil {
			t.Fatalf("the %s partition: %v %v", name, errA, errB)
		}
		if a == b {
			t.Errorf("tenants A and B render the same %s partition %q", name, a)
		}
		if !strings.HasPrefix(a, "TENANT#"+tenanttest.TenantARaw+"#") || !strings.HasPrefix(b, "TENANT#"+tenanttest.TenantBRaw+"#") {
			t.Errorf("the %s partitions do not lead with their own tenant: %q %q", name, a, b)
		}
	}
}

// TestTenantIsolationEveryKeyBuilderRefusesThePlatformScope: duplicate
// decisions are tenant-owned. The platform scope, and no scope at all, build
// no key, so no platform or unscoped item can exist in this table.
func TestTenantIsolationEveryKeyBuilderRefusesThePlatformScope(t *testing.T) {
	p := tenanttest.Paired(t)
	for name, build := range partitionBuilders(t) {
		for scopeName, scope := range map[string]sk.DataScope{"platform": p.Platform.Scope, "unset": {}} {
			key, err := build(scope)
			if err == nil || key != "" {
				t.Errorf("the %s scope built a %s partition %q", scopeName, name, key)
				continue
			}
			if !errors.Is(err, outbound.ErrUnscoped) {
				t.Errorf("the %s scope refused a %s key with an untyped error: %v", scopeName, name, err)
			}
			if scopeName == "platform" && !errors.Is(err, keygrammar.ErrScopeWrong) {
				t.Errorf("the platform scope refusal of a %s key does not come from the key grammar: %v", name, err)
			}
		}
	}
	if !strings.Contains(outbound.ErrUnscoped.Error(), "dedup_key_unscoped") {
		t.Errorf("the key error does not name its code: %q", outbound.ErrUnscoped.Error())
	}
}

// A key needs the identity it names, in the grammar it was defined with.
func TestAKeyNeedsTheIdentityItNames(t *testing.T) {
	p := tenanttest.Paired(t)
	scope := p.A.Scope
	for name, build := range map[string]func() error{
		"run with no id": func() error { _, err := outbound.RunKey(scope, domain.RunId{}); return err },
		"cluster with no id": func() error {
			_, err := outbound.ClusterKey(scope, domain.ClusterId{})
			return err
		},
		"proposal with no id": func() error {
			_, err := outbound.ProposalKey(scope, domain.ClusterId{})
			return err
		},
		"member with no id":       func() error { _, err := outbound.MemberKey(scope, ""); return err },
		"member not an article":   func() error { _, err := outbound.MemberKey(scope, someCluster); return err },
		"article not an article":  func() error { _, err := outbound.ArticleKey(scope, someRun); return err },
		"candidate at revision 0": func() error { _, err := outbound.CandidateSortKey(0); return err },
		"candidate with no article": func() error {
			_, err := outbound.CandidateIndexSortKey(domain.Candidate{})
			return err
		},
		"cluster listing with no id": func() error {
			_, err := outbound.ClusterIndexSortKey(domain.ClusterId{})
			return err
		},
		"proposal listing with no id": func() error {
			_, err := outbound.ProposalIndexSortKey(domain.ClusterId{})
			return err
		},
		"outbox at version 0": func() error { _, err := outbound.OutboxSortKey(0, 0); return err },
		"outbox ordinal 1000": func() error { _, err := outbound.OutboxSortKey(1, 1000); return err },
		"inbox with no claim": func() error {
			_, err := outbound.InboxPartitionKey(scope, application.InboxClaim{})
			return err
		},
	} {
		if err := build(); err == nil {
			t.Errorf("a %s was accepted", name)
		} else if !errors.Is(err, &outbound.KeyError{}) {
			t.Errorf("a %s failed with an untyped error: %v", name, err)
		}
	}

	// The outbox version is zero-padded so lexical order is version order.
	ninth, _ := outbound.OutboxSortKey(9, 0)
	tenth, _ := outbound.OutboxSortKey(10, 0)
	if !(ninth.String() < tenth.String()) || tenth.String() != "OUTBOX#V#00000000000000000010#000" {
		t.Errorf("the outbox does not order by version: %q then %q", ninth, tenth)
	}
}

// The sort keys: a candidate is a revision-ordinal child, and the candidate
// listing orders by the fixed-width key time, so a whole second sorts before
// the half second after it (the defect time.RFC3339Nano would introduce).
func TestTheSortKeysUseTheChildFormAndTheFixedWidthKeyTime(t *testing.T) {
	child, err := outbound.CandidateSortKey(7)
	if err != nil || child.String() != "CANDIDATE#00000000000000000007" {
		t.Errorf("the candidate child key is %q %v", child, err)
	}
	whole := candidate(t, 1, "https://news.example/a", "A", "One.", at)
	half := candidate(t, 1, "https://news.example/a", "A", "One.", at.Add(500*time.Millisecond))
	wholeKey, err := outbound.CandidateIndexSortKey(whole)
	if err != nil {
		t.Fatal(err)
	}
	halfKey, err := outbound.CandidateIndexSortKey(half)
	if err != nil {
		t.Fatal(err)
	}
	if want := "LEARNED#2026-03-01T09:00:00.000000000Z#ARTICLE#" + article(t, 1); wholeKey.String() != want {
		t.Errorf("the candidate listing key is %q, want %q", wholeKey, want)
	}
	if !(wholeKey.String() < halfKey.String()) {
		t.Errorf("the candidate listing does not sort as time: %q then %q", wholeKey, halfKey)
	}
	clusterId, err := domain.ParseClusterId(someCluster)
	if err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string]func() (keygrammar.SortKey, error){
		"CLUSTER#" + someCluster:  func() (keygrammar.SortKey, error) { return outbound.ClusterIndexSortKey(clusterId) },
		"PROPOSAL#" + someCluster: func() (keygrammar.SortKey, error) { return outbound.ProposalIndexSortKey(clusterId) },
	} {
		// These are also the listing cursors the inbound adapter passes
		// through verbatim, so they must not move.
		if key, err := got(); err != nil || key.String() != name {
			t.Errorf("a listing sort key is %q %v, want %q", key, err, name)
		}
	}
}
