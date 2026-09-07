package sharedkernel

import (
	"errors"
	"testing"
)

func TestScopes(t *testing.T) {
	t.Parallel()
	a, err := NewTenantScope(MustParseTenantId(validA))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := NewTenantScope(MustParseTenantId(validB))
	platform := NewPlatformScope()

	if _, err := NewTenantScope(TenantId{}); !errors.Is(err, ErrInvalidScope) {
		t.Fatal("zero tenant id must not form a scope")
	}
	cases := []struct {
		name string
		x, y DataScope
		same bool
	}{
		{"A equals A", a, a, true},
		{"A differs from B", a, b, false},
		{"tenant is never platform", a, platform, false},
		{"platform equals platform", platform, NewPlatformScope(), true},
		{"zero tenant scope never matches", TenantScope{}, TenantScope{}, false},
		{"zero platform scope never matches", PlatformScope{}, PlatformScope{}, false},
		{"nil never matches", nil, platform, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := SameScope(tc.x, tc.y); got != tc.same {
				t.Fatalf("SameScope=%v want %v", got, tc.same)
			}
		})
	}
	if a.String() != "tenant:"+validA || platform.String() != "platform" {
		t.Fatalf("string forms: %q %q", a.String(), platform.String())
	}
	if (TenantScope{}).String() != "invalid" || (PlatformScope{}).String() != "invalid" {
		t.Fatal("zero scopes must read as invalid")
	}
	if (TenantScope{}).Kind() != 0 || (PlatformScope{}).Kind() != 0 {
		t.Fatal("zero scopes must have no kind")
	}
	if ValidateScope(nil) == nil || ValidateScope(TenantScope{}) == nil || ValidateScope(PlatformScope{}) == nil {
		t.Fatal("invalid scopes must fail validation")
	}
	if ScopeKindTenant.String() != "tenant" || ScopeKindPlatform.String() != "platform" || ScopeKind(9).String() != "invalid" {
		t.Fatal("scope kind names")
	}
}
