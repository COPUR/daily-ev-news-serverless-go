package outbound_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

const definitionIdRaw = "psd_2m9q4x7k3b8vn5htgpr61z"

func (r *rig) putDefinition(enabled bool) *domain.PlatformSourceDefinition {
	r.t.Helper()
	id, err := domain.ParsePlatformSourceDefinitionId(definitionIdRaw)
	if err != nil {
		r.t.Fatal(err)
	}
	key, _ := domain.ParseSourceKey("epdk")
	endpoint, _ := domain.ParseEndpoint("https://example.com/register")
	rateLimit, _ := domain.NewRateLimit(time.Minute, 30)
	agent, _ := domain.ParseUserAgent("daily-ev-news/1.0 (+https://example.com/bot)")
	robots, _ := domain.NewRobotsDecision(true, r.now.Add(-time.Hour))
	c, err := domain.NewCompliance(rateLimit, agent, robots, domain.MethodAPI, false, false, r.now)
	if err != nil {
		r.t.Fatal(err)
	}
	def, _, err := domain.DefinePlatformSource(sk.PlatformScope(), id, key, domain.MethodAPI, endpoint, domain.SourceOfficial, c, r.now)
	if err != nil {
		r.t.Fatal(err)
	}
	if enabled {
		if _, err := def.Enable(def.Version(), r.now); err != nil {
			r.t.Fatal(err)
		}
	}
	if err := r.store.PutDefinition(sk.PlatformScope(), def); err != nil {
		r.t.Fatal(err)
	}
	return def
}

// A tenant subscribes to a platform definition, and the subscription binds the
// exact version it saw. A definition that moves on stops the run rather than
// silently changing what the tenant agreed to.
func TestSubscribingBindsTheVersionTheTenantSaw(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	tenant := tenanttest.TenantARaw
	def := r.putDefinition(true)

	policy, err := r.svc.Subscribe(ctx, r.pair.A.Context, application.SubscribeCommand{
		AssertedTenant: tenant, SourcePolicyId: policyIdRaw, DefinitionId: definitionIdRaw,
	})
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	enabled, err := r.svc.Enable(ctx, r.pair.A.Context, application.PolicyStateCommand{
		AssertedTenant: tenant, SourcePolicyId: policy.SourcePolicyId, ExpectedVersion: policy.Version,
	})
	if err != nil {
		t.Fatalf("Enable: %v", err)
	}
	if _, err := r.svc.StartRun(ctx, r.pair.A.Context, application.StartRunCommand{
		AssertedTenant: tenant, SourcePolicyId: enabled.SourcePolicyId, RunId: runIdRaw, BatchLimit: 5,
	}); err != nil {
		t.Fatalf("a current subscription could not run: %v", err)
	}

	// The platform revises the definition. The subscriber stops.
	rateLimit, _ := domain.NewRateLimit(2*time.Minute, 20)
	agent, _ := domain.ParseUserAgent("daily-ev-news/2.0 (+https://example.com/bot)")
	robots, _ := domain.NewRobotsDecision(true, r.now)
	revised, err := domain.NewCompliance(rateLimit, agent, robots, domain.MethodAPI, false, false, r.now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := def.ReviseCompliance(revised, def.Version(), r.now); err != nil {
		t.Fatal(err)
	}
	if err := r.store.PutDefinition(sk.PlatformScope(), def); err != nil {
		t.Fatal(err)
	}
	_, err = r.svc.StartRun(ctx, r.pair.A.Context, application.StartRunCommand{
		AssertedTenant: tenant, SourcePolicyId: enabled.SourcePolicyId, RunId: "run_9r4t6v8x2z5b7d1f3h5j7k", BatchLimit: 5,
	})
	if !errors.Is(err, application.ErrRefused) {
		t.Fatalf("a stale subscription ran: %v", err)
	}
}

// A subscription follows the definition's promises and cannot edit them.
func TestASubscriptionCannotEditThePromisesItInherits(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.putDefinition(true)
	policy, err := r.svc.Subscribe(ctx, r.pair.A.Context, application.SubscribeCommand{
		AssertedTenant: tenanttest.TenantARaw, SourcePolicyId: policyIdRaw, DefinitionId: definitionIdRaw,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.svc.ReviseCompliance(ctx, r.pair.A.Context, application.ReviseComplianceCommand{
		AssertedTenant: tenanttest.TenantARaw, SourcePolicyId: policy.SourcePolicyId,
		ExpectedVersion: policy.Version, Compliance: r.compliance(),
	})
	if !errors.Is(err, application.ErrRefused) {
		t.Fatalf("a subscription edited its inherited promises: %v", err)
	}
}

// Disabling stops the collection, and a disabled policy admits no run.
func TestDisablingStopsTheCollection(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	tenant := tenanttest.TenantARaw
	enabled := r.registerAndEnable(ctx, r.pair.A.Context, tenant)

	disabled, err := r.svc.Disable(ctx, r.pair.A.Context, application.PolicyStateCommand{
		AssertedTenant: tenant, SourcePolicyId: enabled.SourcePolicyId, ExpectedVersion: enabled.Version,
	})
	if err != nil {
		t.Fatalf("Disable: %v", err)
	}
	if disabled.Enabled {
		t.Error("the policy is still enabled")
	}
	if _, err := r.svc.StartRun(ctx, r.pair.A.Context, application.StartRunCommand{
		AssertedTenant: tenant, SourcePolicyId: enabled.SourcePolicyId, RunId: runIdRaw, BatchLimit: 5,
	}); !errors.Is(err, application.ErrRefused) {
		t.Errorf("a disabled policy admitted a run: %v", err)
	}
}

// Revising promises that no longer hold stops the collection in the same
// command, and the change is durable.
func TestRevisingPromisesThroughTheUseCaseStopsTheCollection(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	tenant := tenanttest.TenantARaw

	registered, err := r.svc.RegisterPrivateSource(ctx, r.pair.A.Context, application.RegisterPrivateSourceCommand{
		AssertedTenant: tenant, SourcePolicyId: policyIdRaw, Key: "zes", Method: "scrape",
		Endpoint: "https://example.com/list", SourceType: "official", Compliance: r.compliance(),
	})
	if err != nil {
		t.Fatalf("RegisterPrivateSource: %v", err)
	}
	enabled, err := r.svc.Enable(ctx, r.pair.A.Context, application.PolicyStateCommand{
		AssertedTenant: tenant, SourcePolicyId: registered.SourcePolicyId, ExpectedVersion: registered.Version,
	})
	if err != nil {
		t.Fatal(err)
	}

	// robots.txt now says no. The use case refuses to record promises that
	// would let the collection continue.
	refused := r.compliance()
	refused.RobotsAllowed = false
	if _, err := r.svc.ReviseCompliance(ctx, r.pair.A.Context, application.ReviseComplianceCommand{
		AssertedTenant: tenant, SourcePolicyId: enabled.SourcePolicyId,
		ExpectedVersion: enabled.Version, Compliance: refused,
	}); !errors.Is(err, application.ErrRefused) {
		t.Fatalf("promises that say the source refuses were recorded as usable: %v", err)
	}
}

// A failed run records why, and a completed one refuses a reason, so the two
// outcomes cannot be confused after the fact.
func TestFailingARunRecordsWhy(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	tenant := tenanttest.TenantARaw
	policy := r.registerAndEnable(ctx, r.pair.A.Context, tenant)
	run, err := r.svc.StartRun(ctx, r.pair.A.Context, application.StartRunCommand{
		AssertedTenant: tenant, SourcePolicyId: policy.SourcePolicyId, RunId: runIdRaw, BatchLimit: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.CompleteRun(ctx, r.pair.A.Context, application.FinishRunCommand{
		AssertedTenant: tenant, RunId: run.RunId, ExpectedVersion: run.Version, Reason: "why would a success have one",
	}); !errors.Is(err, application.ErrInvalidCommand) {
		t.Errorf("a completed run accepted a failure reason: %v", err)
	}
	if _, err := r.svc.FailRun(ctx, r.pair.A.Context, application.FinishRunCommand{
		AssertedTenant: tenant, RunId: run.RunId, ExpectedVersion: run.Version,
	}); !errors.Is(err, application.ErrRefused) {
		t.Errorf("a failure with no reason was accepted: %v", err)
	}
	failed, err := r.svc.FailRun(ctx, r.pair.A.Context, application.FinishRunCommand{
		AssertedTenant: tenant, RunId: run.RunId, ExpectedVersion: run.Version, Reason: "the source returned 503 twice",
	})
	if err != nil {
		t.Fatalf("FailRun: %v", err)
	}
	if failed.State != domain.StateFailed.String() || failed.TerminalReason == "" {
		t.Errorf("failed run = %+v", failed)
	}
}

// A command naming a stale version changes nothing, and says so by name so the
// caller reloads rather than retrying blindly.
func TestAStaleVersionIsNamedAsSuch(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	tenant := tenanttest.TenantARaw
	policy := r.registerAndEnable(ctx, r.pair.A.Context, tenant)

	_, err := r.svc.Disable(ctx, r.pair.A.Context, application.PolicyStateCommand{
		AssertedTenant: tenant, SourcePolicyId: policy.SourcePolicyId, ExpectedVersion: policy.Version + 5,
	})
	if !errors.Is(err, application.ErrVersionConflict) {
		t.Fatalf("a stale version was not named: %v", err)
	}
}

// A policy or run that does not exist in this scope is not found, and the
// wording never distinguishes "absent" from "another tenant's".
func TestWhatIsNotInThisScopeIsNotFound(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if _, err := r.svc.Enable(ctx, r.pair.A.Context, application.PolicyStateCommand{
		AssertedTenant: tenanttest.TenantARaw, SourcePolicyId: policyIdRaw, ExpectedVersion: 1,
	}); !errors.Is(err, application.ErrNotFound) {
		t.Errorf("a missing policy was not reported as not found: %v", err)
	}
	if _, err := r.svc.CompleteRun(ctx, r.pair.A.Context, application.FinishRunCommand{
		AssertedTenant: tenanttest.TenantARaw, RunId: runIdRaw, ExpectedVersion: 1,
	}); !errors.Is(err, application.ErrNotFound) {
		t.Errorf("a missing run was not reported as not found: %v", err)
	}
	if _, err := r.svc.Subscribe(ctx, r.pair.A.Context, application.SubscribeCommand{
		AssertedTenant: tenanttest.TenantARaw, SourcePolicyId: policyIdRaw, DefinitionId: definitionIdRaw,
	}); !errors.Is(err, application.ErrNotFound) {
		t.Errorf("a missing definition was not reported as not found: %v", err)
	}
}

// The receipt and definition key builders refuse an unusable scope, like every
// other key builder here.
func TestTenantIsolationTheRemainingKeyBuildersRefuseAnUnusableScope(t *testing.T) {
	p := tenanttest.Paired(t)
	runId, _ := domain.ParseRunId(runIdRaw)
	itemId, _ := domain.ParseRawItemId(itemIdRaw)
	defId, _ := domain.ParsePlatformSourceDefinitionId(definitionIdRaw)

	if _, err := outbound.ReceiptPartitionKey(sk.DataScope{}, runId); !errors.Is(err, outbound.ErrUnscoped) {
		t.Error("a receipt partition was built from no scope")
	}
	if _, err := outbound.ReceiptPartitionKey(sk.PlatformScope(), runId); err == nil {
		t.Error("a receipt partition was built under the platform scope")
	}
	if _, err := outbound.ReceiptPartitionKey(p.A.Scope, domain.RunId{}); err == nil {
		t.Error("a receipt partition was built with no run")
	}
	if _, err := outbound.ReceiptSortKey(domain.RawItemId{}); err == nil {
		t.Error("a receipt sort key was built with no item")
	}
	if key, err := outbound.ReceiptSortKey(itemId); err != nil || key == "" {
		t.Errorf("a valid receipt sort key was refused: %v", err)
	}
	if _, err := outbound.DefinitionPartitionKey(p.A.Scope); err == nil {
		t.Error("a definition partition was built under a tenant scope")
	}
	if _, err := outbound.DefinitionPartitionKey(sk.DataScope{}); !errors.Is(err, outbound.ErrUnscoped) {
		t.Error("a definition partition was built from no scope")
	}
	if _, err := outbound.DefinitionSortKey(domain.PlatformSourceDefinitionId{}); err == nil {
		t.Error("a definition sort key was built with no id")
	}
	if key, err := outbound.DefinitionSortKey(defId); err != nil || key == "" {
		t.Errorf("a valid definition sort key was refused: %v", err)
	}
}

// A definition round-trips through storage, and is never readable as a tenant's.
func TestTenantIsolationADefinitionIsPlatformOwnedInStorage(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	original := r.putDefinition(true)

	restored, err := r.store.LoadDefinition(ctx, sk.PlatformScope(), original.Id())
	if err != nil {
		t.Fatalf("LoadDefinition: %v", err)
	}
	if restored.Id().String() != original.Id().String() || restored.Enabled() != original.Enabled() ||
		restored.Version() != original.Version() || restored.Key().String() != original.Key().String() {
		t.Error("the restored definition differs from the stored one")
	}
	if _, err := r.store.LoadDefinition(ctx, r.pair.A.Scope, original.Id()); err == nil {
		t.Error("a tenant read a platform definition under its own scope")
	}
	if err := r.store.PutDefinition(r.pair.A.Scope, original); err == nil {
		t.Error("a platform definition was written under a tenant scope")
	}
}

// Marking a fact delivered removes it from the pending set, which is how a
// relay avoids publishing it twice.
func TestDeliveredFactsLeaveThePendingSet(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.registerAndEnable(ctx, r.pair.A.Context, tenanttest.TenantARaw)

	pending, err := r.store.PendingOutbox(r.pair.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) == 0 {
		t.Fatal("nothing pending after registering and enabling")
	}
	if err := r.store.MarkDelivered(r.pair.A.Scope, pending[0].SK); err != nil {
		t.Fatalf("MarkDelivered: %v", err)
	}
	after, err := r.store.PendingOutbox(r.pair.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(pending)-1 {
		t.Errorf("pending = %d, want %d after one delivery", len(after), len(pending)-1)
	}
	if err := r.store.MarkDelivered(r.pair.A.Scope, "SEQ#00000000000000000099#nope"); err == nil {
		t.Error("a fact that does not exist was marked delivered")
	}
}
