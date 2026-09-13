package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

const (
	policyIdRaw = "src_2m9q4x7k3b8vn5htgpr61z"
	defIdRaw    = "psd_2m9q4x7k3b8vn5htgpr61z"
	runIdRaw    = "run_2m9q4x7k3b8vn5htgpr61z"
	rawIdRaw    = "raw_2m9q4x7k3b8vn5htgpr61z"
)

func compliance(t *testing.T, method domain.Method) domain.Compliance {
	t.Helper()
	c, err := domain.NewCompliance(rate(t), agent(t), robotsAllow(t, t0), method, false, false, t0)
	if err != nil {
		t.Fatalf("compliance: %v", err)
	}
	return c
}

func mustKey(t *testing.T, raw string) domain.SourceKey {
	t.Helper()
	k, err := domain.ParseSourceKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func mustEndpoint(t *testing.T) domain.Endpoint {
	t.Helper()
	e, err := domain.ParseEndpoint("https://example.com/feed")
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func privatePolicy(t *testing.T, scope sk.DataScope) *domain.SourcePolicy {
	t.Helper()
	id, err := domain.ParseSourcePolicyId(policyIdRaw)
	if err != nil {
		t.Fatal(err)
	}
	p, _, err := domain.RegisterPrivateSourcePolicy(scope, id, mustKey(t, "zes"), domain.MethodFeed,
		mustEndpoint(t), domain.SourceOfficial, compliance(t, domain.MethodFeed), t0)
	if err != nil {
		t.Fatalf("RegisterPrivateSourcePolicy: %v", err)
	}
	return p
}

func platformDefinition(t *testing.T) *domain.PlatformSourceDefinition {
	t.Helper()
	id, err := domain.ParsePlatformSourceDefinitionId(defIdRaw)
	if err != nil {
		t.Fatal(err)
	}
	d, _, err := domain.DefinePlatformSource(sk.PlatformScope(), id, mustKey(t, "epdk"), domain.MethodAPI,
		mustEndpoint(t), domain.SourceOfficial, compliance(t, domain.MethodAPI), t0)
	if err != nil {
		t.Fatalf("DefinePlatformSource: %v", err)
	}
	if _, err := d.Enable(d.Version(), t0); err != nil {
		t.Fatalf("enabling the definition: %v", err)
	}
	return d
}

// Nothing is collected because a policy exists, only because someone enabled
// it. Default-off is the difference between a catalogue and a crawler.
func TestAPolicyStartsDisabled(t *testing.T) {
	p := tenanttest.Paired(t)
	policy := privatePolicy(t, p.A.Scope)
	if policy.Enabled() {
		t.Error("a newly registered policy is already collecting")
	}
	if err := policy.AuthoriseRun(nil, t0); !errors.Is(err, domain.ErrPolicyDisabled) {
		t.Errorf("a disabled policy authorised a run: %v", err)
	}
	if _, err := policy.Enable(policy.Version(), t0); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	if err := policy.AuthoriseRun(nil, t0); err != nil {
		t.Errorf("an enabled policy refused a run: %v", err)
	}
}

// Editorial work is tenant-owned, and so is the decision to collect. A platform
// context is not a master key over it.
func TestTenantIsolationAPolicyIsTenantOwned(t *testing.T) {
	id, _ := domain.ParseSourcePolicyId(policyIdRaw)
	for name, scope := range map[string]sk.DataScope{
		"platform": sk.PlatformScope(),
		"unset":    {},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := domain.RegisterPrivateSourcePolicy(scope, id, mustKey(t, "zes"), domain.MethodFeed,
				mustEndpoint(t), domain.SourceOfficial, compliance(t, domain.MethodFeed), t0)
			if !errors.Is(err, domain.ErrInvalidScope) {
				t.Errorf("a %s scope registered a tenant policy: %v", name, err)
			}
		})
	}
	// And the platform definition is the mirror image: tenants do not define one.
	defId, _ := domain.ParsePlatformSourceDefinitionId(defIdRaw)
	p := tenanttest.Paired(t)
	if _, _, err := domain.DefinePlatformSource(p.A.Scope, defId, mustKey(t, "epdk"), domain.MethodAPI,
		mustEndpoint(t), domain.SourceOfficial, compliance(t, domain.MethodAPI), t0); !errors.Is(err, domain.ErrInvalidScope) {
		t.Errorf("a tenant defined a platform source: %v", err)
	}
}

// A subscription binds an exact version, so changing a platform definition
// never silently changes what a tenant agreed to collect.
func TestASubscriptionBindsAnExactDefinitionVersion(t *testing.T) {
	p := tenanttest.Paired(t)
	def := platformDefinition(t)
	policyId, _ := domain.ParseSourcePolicyId(policyIdRaw)

	policy, _, err := domain.SubscribeToPlatformSource(p.A.Scope, policyId, def, t0)
	if err != nil {
		t.Fatalf("SubscribeToPlatformSource: %v", err)
	}
	if _, err := policy.Enable(policy.Version(), t0); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	if err := policy.AuthoriseRun(def, t0); err != nil {
		t.Fatalf("a current subscription refused a run: %v", err)
	}

	// The platform revises the definition. The subscription is now stale.
	if _, err := def.ReviseCompliance(compliance(t, domain.MethodAPI), def.Version(), t0.Add(time.Minute)); err != nil {
		t.Fatalf("ReviseCompliance: %v", err)
	}
	if err := policy.AuthoriseRun(def, t0); !errors.Is(err, domain.ErrSubscriptionStale) {
		t.Errorf("a stale subscription authorised a run: %v", err)
	}

	// A subscription does not carry its own promises.
	if _, err := policy.ReviseCompliance(compliance(t, domain.MethodAPI), policy.Version(), t0); !errors.Is(err, domain.ErrSubscriptionStale) {
		t.Errorf("a subscription edited the promises it inherits: %v", err)
	}
}

// A disabled platform definition stops its subscribers, without every tenant
// having to be told separately.
func TestADisabledDefinitionStopsItsSubscribers(t *testing.T) {
	p := tenanttest.Paired(t)
	def := platformDefinition(t)
	policyId, _ := domain.ParseSourcePolicyId(policyIdRaw)
	policy, _, err := domain.SubscribeToPlatformSource(p.A.Scope, policyId, def, t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := policy.Enable(policy.Version(), t0); err != nil {
		t.Fatal(err)
	}
	if _, err := def.Disable(def.Version(), t0); err != nil {
		t.Fatal(err)
	}
	// Re-subscribing to the current version is not enough: it is disabled.
	fresh, _, err := domain.SubscribeToPlatformSource(p.A.Scope, policyId, def, t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fresh.Enable(fresh.Version(), t0); err != nil {
		t.Fatal(err)
	}
	if err := fresh.AuthoriseRun(def, t0); !errors.Is(err, domain.ErrPolicyDisabled) {
		t.Errorf("a subscriber of a disabled definition authorised a run: %v", err)
	}
}

// Promises that stop holding stop the collection, in the same command that
// records them, rather than leaving a source being read under promises it fails.
func TestRevisingPromisesThatNoLongerHoldDisablesThePolicy(t *testing.T) {
	p := tenanttest.Paired(t)
	id, _ := domain.ParseSourcePolicyId(policyIdRaw)
	scrape := compliance(t, domain.MethodScrape)
	policy, _, err := domain.RegisterPrivateSourcePolicy(p.A.Scope, id, mustKey(t, "zes"), domain.MethodScrape,
		mustEndpoint(t), domain.SourceOfficial, scrape, t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := policy.Enable(policy.Version(), t0); err != nil {
		t.Fatal(err)
	}

	// robots.txt is re-read and now says no. The revision is recorded, and the
	// policy stops.
	disallowed, err := domain.NewRobotsDecision(false, t0.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	refused, err := domain.NewCompliance(rate(t), agent(t), disallowed, domain.MethodFeed, false, false, t0.Add(time.Hour))
	if err != nil {
		t.Fatalf("a feed compliance carrying a disallow should still assemble: %v", err)
	}
	if _, err := policy.ReviseCompliance(refused, policy.Version(), t0.Add(time.Hour)); err != nil {
		t.Fatalf("ReviseCompliance: %v", err)
	}
	if policy.Enabled() {
		t.Error("a policy whose source now says no is still enabled")
	}
}

// A command that names the wrong version changes nothing.
func TestAStaleVersionChangesNothing(t *testing.T) {
	p := tenanttest.Paired(t)
	policy := privatePolicy(t, p.A.Scope)
	before := policy.Version()
	if _, err := policy.Enable(before+1, t0); !errors.Is(err, domain.ErrVersionConflict) {
		t.Fatalf("a stale version was accepted: %v", err)
	}
	if policy.Enabled() || policy.Version() != before {
		t.Error("a refused command mutated the policy")
	}
}
