package tenanttest_test

import (
	"errors"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func TestPairedBuildsThreeUsableContexts(t *testing.T) {
	p := tenanttest.Paired(t)

	for _, f := range []tenanttest.Fixture{p.A, p.B, p.Platform} {
		if err := f.Context.Scope().Validate(); err != nil {
			t.Errorf("%s: scope Validate() = %v", f.Name, err)
		}
	}
	if !p.A.Context.Scope().IsTenant() || !p.B.Context.Scope().IsTenant() {
		t.Error("tenant fixtures must carry tenant scope")
	}
	if !p.Platform.Context.Scope().IsPlatform() || !p.Platform.Context.IsSystem() {
		t.Error("platform fixture must be a system context on platform scope")
	}
}

// The fixtures are only useful if scope is the single difference between them.
func TestTenantIsolationFixturesDifferOnlyByScope(t *testing.T) {
	p := tenanttest.Paired(t)

	if p.A.Scope.Equal(p.B.Scope) {
		t.Fatal("A and B share a scope")
	}
	if p.A.Admission.MembershipVersion != p.B.Admission.MembershipVersion {
		t.Error("membership versions differ; a test could pass on the version instead of the scope")
	}
	if p.A.Admission.EntitlementVersion != p.B.Admission.EntitlementVersion {
		t.Error("entitlement versions differ")
	}
	if p.A.Admission.Epochs != p.B.Admission.Epochs {
		t.Error("epochs differ")
	}
	if p.A.Context.Placement() != p.B.Context.Placement() {
		t.Error("placements differ")
	}
	if tenanttest.SharedAggregateId == "" || tenanttest.SharedIdempotencyKey == "" || tenanttest.SharedContentHash == "" {
		t.Error("the shared identifiers must be non-empty; they are what forces scope to do the separating")
	}
}

func TestTenantIsolationNegativesAllFailClosed(t *testing.T) {
	p := tenanttest.Paired(t)

	negatives := p.Negatives()
	want := map[string]bool{"missing": true, "forged": true, "stale": true, "suspended": true, "wrong-placement": true, "mixed-scope": true}
	if len(negatives) != len(want) {
		t.Fatalf("got %d negatives, want %d", len(negatives), len(want))
	}

	for _, n := range negatives {
		t.Run(n.Name, func(t *testing.T) {
			if !want[n.Name] {
				t.Fatalf("unexpected negative %q", n.Name)
			}
			ctx, err := n.Build()
			if err == nil {
				t.Fatalf("negative %q built a context", n.Name)
			}
			if !errors.Is(err, n.WantErr) {
				t.Errorf("error = %v, want %v", err, n.WantErr)
			}
			if err := ctx.Scope().Validate(); !errors.Is(err, sk.ErrScopeMissing) {
				t.Error("a refused negative returned a usable scope")
			}
		})
	}
}

func TestPairedHappyPathPassesTheEpochFence(t *testing.T) {
	p := tenanttest.Paired(t)
	if err := p.A.Context.EnsureEpochsCurrent(p.CurrentEpochs()); err != nil {
		t.Errorf("A: %v", err)
	}
	if err := p.B.Context.EnsureEpochsCurrent(p.CurrentEpochs()); err != nil {
		t.Errorf("B: %v", err)
	}
}

func TestTenantIsolationPairedSystemFixturesPreserveScopeAndCommandFamily(t *testing.T) {
	const family = "CMD-CNT-001"
	sp := tenanttest.PairedSystem(t, sk.ServiceReconciler, family)

	if sp.A.Scope.Equal(sp.B.Scope) {
		t.Fatal("A and B share a scope")
	}
	for _, f := range []tenanttest.Fixture{sp.A, sp.B} {
		if !f.Context.IsSystem() {
			t.Errorf("%s: IsSystem() = false", f.Name)
		}
		if !f.Context.Scope().IsTenant() || !f.Context.Scope().Equal(f.Scope) {
			t.Errorf("%s: scope = %v, want %v", f.Name, f.Context.Scope(), f.Scope)
		}
		if got := f.Context.CommandFamily(); got != family {
			t.Errorf("%s: CommandFamily() = %q, want %q", f.Name, got, family)
		}
	}
	if !sp.Platform.Context.IsSystem() || !sp.Platform.Context.Scope().IsPlatform() {
		t.Errorf("platform: system=%v scope=%v", sp.Platform.Context.IsSystem(), sp.Platform.Context.Scope())
	}
	if got := sp.Platform.Context.CommandFamily(); got != family {
		t.Errorf("platform: CommandFamily() = %q, want %q", got, family)
	}
}
