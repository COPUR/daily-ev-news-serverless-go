// Package tenantisolation holds the kernel-level half of the paired Tenant A /
// Tenant B / Platform suite: the properties that are about a scope itself
// rather than about any one context's use of one. Every test name starts with
// TestTenantIsolation so that `make test-tenant-isolation` selects the family.
//
// The two properties that used to live here about fixture distinctness and
// about a decision failing closed are now the shared kernel's own tests —
// TestTenantIsolationFixturesDifferOnlyByScope and
// TestTenantIsolationNegativesAllFailClosed — and are not repeated.
package tenantisolation_test

import (
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// No value a client controls may become a scope. These are the shapes that
// arrive in a path, a header, a body, an object key or a model's output.
func TestTenantIsolationRawValuesNeverBecomeScope(t *testing.T) {
	t.Parallel()
	raw := []string{
		"", "global", "public", "platform", "GLOBAL", "*",
		"tnt_", "tnt_*", "tnt_global", "TENANT#global",
		tenanttest.TenantARaw + "/", "/" + tenanttest.TenantARaw,
		"tenant/" + tenanttest.TenantARaw + "/media/",
		"123456789012", "user@example.invalid", "Tenant A",
	}
	for _, value := range raw {
		if _, err := sharedkernel.ParseTenantId(value); err == nil {
			t.Errorf("raw value %q must not parse", value)
		}
	}

	var zero sharedkernel.TenantContext
	if !zero.IsZero() || zero.Scope().Validate() == nil || zero.HasGrant("news:read") {
		t.Fatal("the zero context must hold no scope and grant nothing")
	}
	if (sharedkernel.DataScope{}).Validate() == nil {
		t.Fatal("the zero scope must be invalid")
	}
}

// The platform scope is not a tenant, and asking it for a tenant says so.
//
// This matters more under the struct kernel than it did before. Both scopes
// are now one type, so nothing in a signature distinguishes them and the only
// thing standing between a platform-owned read and a tenant's data is that
// these predicates answer honestly.
func TestTenantIsolationPlatformScopeIsNotATenant(t *testing.T) {
	t.Parallel()
	platform := sharedkernel.PlatformScope()
	if platform.Kind() != sharedkernel.ScopePlatform || !platform.IsPlatform() {
		t.Fatal("the platform scope must report itself as the platform")
	}
	if platform.IsTenant() {
		t.Fatal("the platform scope must not report itself as a tenant")
	}
	if _, ok := platform.TenantId(); ok {
		t.Fatal("the platform scope must yield no tenant id")
	}
	if err := platform.Validate(); err != nil {
		t.Fatalf("the platform scope must be valid: %v", err)
	}

	tenant := tenanttest.Paired(t).A.Scope
	if tenant.IsPlatform() || !tenant.IsTenant() {
		t.Fatal("a tenant scope must not report itself as the platform")
	}
	if tenant.Equal(platform) || platform.Equal(tenant) {
		t.Fatal("a tenant scope and the platform scope must never compare equal")
	}
}
