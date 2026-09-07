// Package tenantisolation holds the paired Tenant A / Tenant B / Platform
// suite. Every test name starts with TestTenantIsolation so that
// `make test-tenant-isolation` selects the family.
package tenantisolation_test

import (
	"errors"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func TestTenantIsolationPairedScopesAreDistinct(t *testing.T) {
	t.Parallel()
	pair := tenanttest.Paired(t)
	if sharedkernel.SameScope(pair.A.Scope(), pair.B.Scope()) {
		t.Fatal("Tenant A and Tenant B scopes must differ although every shared identifier is identical")
	}
	if sharedkernel.SameScope(pair.A.Scope(), pair.Platform) || sharedkernel.SameScope(pair.B.Scope(), pair.Platform) {
		t.Fatal("a tenant scope must never equal the platform scope")
	}
	if !sharedkernel.SameScope(pair.A.Scope(), tenanttest.TenantA(t).Scope()) {
		t.Fatal("the same tenant must compare equal across fixture builds")
	}
	if pair.A.TenantId().Equal(pair.B.TenantId()) {
		t.Fatal("fixture tenant ids must be distinct")
	}
}

func TestTenantIsolationDecisionForOtherTenantCannotBuildContext(t *testing.T) {
	t.Parallel()
	// Tenant B's admission decision presented by Tenant A's actor.
	_, err := sharedkernel.NewTenantContext(tenanttest.Actor(t, tenanttest.SubjectA), tenanttest.Decision(t, tenanttest.TenantBId, tenanttest.SubjectB))
	if !errors.Is(err, sharedkernel.ErrPrincipalMismatch) {
		t.Fatalf("cross-tenant decision must be rejected, got %v", err)
	}
	// A denied decision for the right subject.
	denied := tenanttest.Decision(t, tenanttest.TenantAId, tenanttest.SubjectA)
	denied.Allowed = false
	if _, err := sharedkernel.NewTenantContext(tenanttest.Actor(t, tenanttest.SubjectA), denied); !errors.Is(err, sharedkernel.ErrAdmissionDenied) {
		t.Fatalf("denied decision must fail closed, got %v", err)
	}
}

func TestTenantIsolationRawValuesNeverBecomeScope(t *testing.T) {
	t.Parallel()
	// Values a client could place in a path, header, body, object key or
	// model output. None may parse into a tenant id.
	raw := []string{
		"", "global", "public", "platform", "GLOBAL", "*",
		"tnt_", "tnt_*", "tnt_global", "TENANT#global",
		tenanttest.TenantAId + "/", "/" + tenanttest.TenantAId,
		"tenant/" + tenanttest.TenantAId + "/media/",
		"123456789012", "user@example.invalid", "Tenant A",
	}
	for _, value := range raw {
		if _, err := sharedkernel.ParseTenantId(value); err == nil {
			t.Fatalf("raw value %q must not parse", value)
		}
	}
	var zero sharedkernel.TenantContext
	if !zero.IsZero() || zero.Scope().IsValid() || zero.HasGrant("content.read") {
		t.Fatal("zero context must grant nothing")
	}
	if sharedkernel.ValidateScope(sharedkernel.TenantScope{}) == nil {
		t.Fatal("zero tenant scope must be invalid")
	}
}

func TestTenantIsolationPlatformScopeIsNotATenant(t *testing.T) {
	t.Parallel()
	platform := tenanttest.Platform()
	if platform.Kind() != sharedkernel.ScopeKindPlatform || platform.String() != "platform" {
		t.Fatal("platform scope identity")
	}
	if _, ok := sharedkernel.DataScope(platform).(sharedkernel.TenantScope); ok {
		t.Fatal("platform scope must not be a tenant scope")
	}
}
