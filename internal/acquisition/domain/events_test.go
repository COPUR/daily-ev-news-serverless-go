package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// Every event carries its own scope, so a consumer never infers which tenant,
// or whether the platform, a fact belongs to from the queue it arrived on.
func TestTenantIsolationEveryEventCarriesItsOwnScope(t *testing.T) {
	p := tenanttest.Paired(t)

	policy := privatePolicy(t, p.A.Scope)
	enabled, err := policy.Enable(policy.Version(), t0)
	if err != nil {
		t.Fatal(err)
	}
	run := acceptRun(t, policy, 5)
	started, err := run.Start(run.Version(), t0)
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := run.AcceptItem(itemId(t, 1), "item-1", sk.ContentHashOf([]byte("x")), "raw", t0, run.Version(), t0)
	if err != nil {
		t.Fatal(err)
	}
	completed, err := run.Complete(run.Version(), t0)
	if err != nil {
		t.Fatal(err)
	}

	tenantEvents := append(append(append(enabled, started...), accepted...), completed...)
	for _, e := range tenantEvents {
		if !e.Scope().Equal(p.A.Scope) {
			t.Errorf("%s carries scope %s, want tenant A's", e.EventName(), e.Scope())
		}
		if e.Scope().Equal(p.B.Scope) {
			t.Errorf("%s is readable as tenant B's", e.EventName())
		}
		if e.AggregateId() == "" || e.AggregateType() == "" {
			t.Errorf("%s names no aggregate", e.EventName())
		}
		if e.AggregateVersion() == 0 {
			t.Errorf("%s carries no aggregate version, so a stale effect cannot be detected", e.EventName())
		}
		if e.OccurredAt().IsZero() || e.OccurredAt().Location() != time.UTC {
			t.Errorf("%s has no UTC timestamp", e.EventName())
		}
	}

	// A platform definition's events are platform-scoped, and are not a tenant's.
	def := platformDefinition(t)
	disabled, err := def.Disable(def.Version(), t0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range disabled {
		if !e.Scope().IsPlatform() {
			t.Errorf("%s is not platform-scoped", e.EventName())
		}
		if e.Scope().Equal(p.A.Scope) {
			t.Errorf("%s reads as a tenant's fact", e.EventName())
		}
	}
}

// The terminal event says which outcome it announces and how much was
// collected, because that is what a consumer acts on.
func TestTheTerminalEventCarriesTheOutcomeAndTheCount(t *testing.T) {
	p := tenanttest.Paired(t)
	run := acceptRun(t, enabledPolicy(t, p.A.Scope), 5)
	if _, err := run.Start(run.Version(), t0); err != nil {
		t.Fatal(err)
	}
	if _, err := run.AcceptItem(itemId(t, 1), "item-1", sk.ContentHashOf([]byte("x")), "raw", t0, run.Version(), t0); err != nil {
		t.Fatal(err)
	}
	events, err := run.Fail("the source returned 503 twice", run.Version(), t0)
	if err != nil {
		t.Fatal(err)
	}
	finished, ok := events[len(events)-1].(domain.RunFinished)
	if !ok {
		t.Fatalf("the terminal event is %T", events[len(events)-1])
	}
	if finished.Outcome != domain.StateFailed || finished.ItemCount != 1 || finished.TerminalReason == "" {
		t.Errorf("terminal event = %+v", finished)
	}
	if finished.EventName() != domain.EventRunFailed {
		t.Errorf("event name = %q, want the failed name", finished.EventName())
	}
}

// Storage is revalidated on the way back in, through the same constructors that
// guard the aggregate in memory.
func TestRehydrationGoesThroughTheSameGuards(t *testing.T) {
	p := tenanttest.Paired(t)
	original := enabledPolicy(t, p.A.Scope)

	restored, err := domain.RehydrateSourcePolicy(
		original.Scope(), original.Id(), original.Key(), original.Method(), original.Endpoint(),
		original.SourceType(), original.Compliance(), original.Subscription(),
		original.Enabled(), original.Version(), original.CreatedAt(), original.UpdatedAt(),
	)
	if err != nil {
		t.Fatalf("RehydrateSourcePolicy: %v", err)
	}
	if restored.Id().String() != original.Id().String() || restored.Key().String() != original.Key().String() ||
		restored.Enabled() != original.Enabled() || restored.Version() != original.Version() ||
		restored.Endpoint().Host() != original.Endpoint().Host() || restored.SourceType() != original.SourceType() ||
		restored.IsSubscription() != original.IsSubscription() {
		t.Error("the restored policy differs from the stored one")
	}
	if _, err := domain.RehydrateSourcePolicy(sk.PlatformScope(), original.Id(), original.Key(), original.Method(),
		original.Endpoint(), original.SourceType(), original.Compliance(), original.Subscription(),
		true, 1, t0, t0); !errors.Is(err, domain.ErrInvalidScope) {
		t.Error("a tenant policy was rehydrated under the platform scope")
	}
	if _, err := domain.RehydrateSourcePolicy(original.Scope(), original.Id(), original.Key(), original.Method(),
		original.Endpoint(), original.SourceType(), original.Compliance(), original.Subscription(),
		true, 0, t0, t0); !errors.Is(err, domain.ErrVersionConflict) {
		t.Error("a stored policy with no version was accepted")
	}

	def := platformDefinition(t)
	restoredDef, err := domain.RehydratePlatformSourceDefinition(
		def.Scope(), def.Id(), def.Key(), def.Method(), def.Endpoint(), def.SourceType(),
		def.Compliance(), def.Enabled(), def.Version(), def.CreatedAt(), def.UpdatedAt(),
	)
	if err != nil {
		t.Fatalf("RehydratePlatformSourceDefinition: %v", err)
	}
	if restoredDef.Id().String() != def.Id().String() || restoredDef.Enabled() != def.Enabled() ||
		restoredDef.Version() != def.Version() || restoredDef.Compliance().RateLimit().PerHour() == 0 {
		t.Error("the restored definition differs from the stored one")
	}
	if _, err := domain.RehydratePlatformSourceDefinition(p.A.Scope, def.Id(), def.Key(), def.Method(),
		def.Endpoint(), def.SourceType(), def.Compliance(), true, 1, t0, t0); !errors.Is(err, domain.ErrInvalidScope) {
		t.Error("a platform definition was rehydrated under a tenant scope")
	}

	// A receipt read back from storage is complete or it is refused.
	if _, err := domain.RehydrateRawItemReceipt(domain.RawItemId{}, "item-1",
		sk.ContentHashOf([]byte("x")), "raw", t0); !errors.Is(err, domain.ErrInvalidReceipt) {
		t.Error("an incomplete stored receipt was accepted")
	}
}

// A run's accessors report what it holds, including the evidence a later
// context needs to trace an article back to the bytes it came from.
func TestARunReportsItsProvenance(t *testing.T) {
	p := tenanttest.Paired(t)
	policy := enabledPolicy(t, p.A.Scope)
	run := acceptRun(t, policy, 5)
	if _, err := run.Start(run.Version(), t0); err != nil {
		t.Fatal(err)
	}
	hash := sk.ContentHashOf([]byte("the bytes that were read"))
	fetched := t0.Add(time.Second)
	if _, err := run.AcceptItem(itemId(t, 1), "item-1", hash, "raw", fetched, run.Version(), t0); err != nil {
		t.Fatal(err)
	}
	if run.Id().String() == "" || run.PolicyId().String() != policy.Id().String() ||
		run.PolicyVersion() != policy.Version() || run.BatchLimit() != 5 ||
		run.AcceptedAt().IsZero() || run.UpdatedAt().IsZero() || run.TerminalReason() != "" {
		t.Error("the run does not report what it holds")
	}
	receipts := run.Receipts()
	if len(receipts) != 1 {
		t.Fatalf("receipts = %d", len(receipts))
	}
	r := receipts[0]
	if r.Id().IsZero() || r.SourceItemId() != "item-1" || !r.ContentHash().Equal(hash) ||
		r.ObjectClass() != "raw" || !r.FetchedAt().Equal(fetched) {
		t.Errorf("the receipt does not carry its provenance: %+v", r)
	}
}

// The typed error explains the rule without echoing the value that broke it.
func TestTheErrorNamesTheRuleNotTheInput(t *testing.T) {
	secretish := "https://user:hunter2@example.com/feed"
	_, err := domain.ParseEndpoint(secretish)
	if err == nil {
		t.Fatal("an endpoint carrying credentials was accepted")
	}
	if got := err.Error(); got == "" || contains(got, "hunter2") || contains(got, secretish) {
		t.Errorf("the error echoes the rejected input: %q", got)
	}
	if !errors.Is(err, domain.ErrInvalidEndpoint) {
		t.Errorf("the error does not match its sentinel: %v", err)
	}
}

func contains(haystack, needle string) bool {
	return len(needle) > 0 && len(haystack) >= len(needle) && func() bool {
		for i := 0; i+len(needle) <= len(haystack); i++ {
			if haystack[i:i+len(needle)] == needle {
				return true
			}
		}
		return false
	}()
}

// Disabling is always allowed, and a subscription reports the exact definition
// version it is bound to. Both are read by the fan-out planner that decides
// which tenants a platform fact reaches.
func TestDisablingAndSubscriptionReporting(t *testing.T) {
	p := tenanttest.Paired(t)

	policy := enabledPolicy(t, p.A.Scope)
	if _, err := policy.Disable(policy.Version(), t0); err != nil {
		t.Fatalf("Disable: %v", err)
	}
	if policy.Enabled() {
		t.Error("the policy is still enabled after being disabled")
	}
	if _, err := policy.Disable(policy.Version(), t0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Errorf("disabling twice was absorbed rather than refused: %v", err)
	}

	def := platformDefinition(t)
	policyId, _ := domain.ParseSourcePolicyId(policyIdRaw)
	sub, _, err := domain.SubscribeToPlatformSource(p.A.Scope, policyId, def, t0)
	if err != nil {
		t.Fatal(err)
	}
	binding := sub.Subscription()
	if binding.Definition().String() != def.Id().String() || binding.Version() != def.Version() {
		t.Errorf("the subscription does not report its exact binding: %+v", binding)
	}
	// A private policy has no binding, and is not run against a definition.
	if !privatePolicy(t, p.A.Scope).Subscription().IsZero() {
		t.Error("a private policy reports a subscription")
	}
	private := enabledPolicy(t, p.A.Scope)
	if err := private.AuthoriseRun(def, t0); !errors.Is(err, domain.ErrSubscriptionStale) {
		t.Errorf("a private policy was run against a platform definition: %v", err)
	}
}

// The value objects render themselves for keys, logs and contracts, and none of
// those renderings is a place a secret or a raw input appears.
func TestValueObjectsRenderThemselves(t *testing.T) {
	p := tenanttest.Paired(t)
	policy := privatePolicy(t, p.A.Scope)

	if policy.Id().String() == "" || policy.Key().String() != "zes" ||
		policy.Method().String() != "feed" || policy.SourceType().String() != "official" ||
		policy.Endpoint().String() != "https://example.com/feed" {
		t.Error("a value object does not render itself")
	}
	if domain.StateAccepted.String() != "ACCEPTED" {
		t.Error("a run state does not render itself")
	}
	c := policy.Compliance()
	if c.RateLimit().Interval() != time.Minute || c.RateLimit().PerHour() != 30 ||
		c.UserAgent().String() == "" || c.RequiresCredential() {
		t.Error("the compliance promises do not report themselves")
	}
	if c.Robots().CheckedAt().IsZero() || !c.Robots().Allowed() {
		t.Error("the robots decision does not report itself")
	}
	if !c.Robots().FreshAt(t0) || c.Robots().FreshAt(t0.Add(domain.RobotsFreshness+time.Minute)) {
		t.Error("robots freshness does not expire")
	}
	// A decision from the future is not fresh either: a clock that ran backwards
	// is not evidence that a file was read.
	future, err := domain.NewRobotsDecision(true, t0.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if future.FreshAt(t0) {
		t.Error("a robots decision dated in the future counts as fresh")
	}
	if _, err := domain.NewRobotsDecision(true, time.Time{}); err == nil {
		t.Error("a robots decision with no timestamp was accepted")
	}
}
