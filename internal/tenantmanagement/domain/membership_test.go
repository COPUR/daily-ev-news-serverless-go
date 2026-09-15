package domain

import (
	"errors"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	tt "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func scopeOf(t *testing.T, tenant sk.TenantId) sk.DataScope {
	t.Helper()
	scope := sk.TenantScope(tenant)
	if err := scope.Validate(); err != nil {
		t.Fatal(err)
	}
	return scope
}

func grantsOf(t *testing.T, names ...sk.Grant) sk.GrantSet {
	t.Helper()
	grants, err := sk.NewGrantSet(names...)
	if err != nil {
		t.Fatal(err)
	}
	return grants
}

func membershipOf(t *testing.T, tenant sk.TenantId, subject string) TenantMembership {
	t.Helper()
	membership, err := GrantMembership(scopeOf(t, tenant), string(subject), grantsOf(t, "news:read"))
	if err != nil {
		t.Fatal(err)
	}
	return membership
}

// A membership binds one subject to one tenant. It is the only thing that
// says a subject belongs anywhere, so it carries its own scope and a version
// that only ever increases.
func TestGrantMembership(t *testing.T) {
	t.Parallel()
	membership := membershipOf(t, tt.TenantA(), tt.SubjectA)

	if membership.Subject() != string(tt.SubjectA) {
		t.Fatalf("subject: got %q", membership.Subject())
	}
	if !membership.Scope().Equal(membership.TenantScope()) {
		t.Fatal("both scope accessors must agree")
	}
	if !membership.Scope().Equal(scopeOf(t, tt.TenantA())) {
		t.Fatal("a membership carries its tenant's scope")
	}
	if membership.Version() != 1 {
		t.Fatalf("a new membership starts at version 1, got %d", membership.Version())
	}
	if !membership.IsActive() {
		t.Fatal("a granted membership is active")
	}
	if !membership.Grants().Has("news:read") {
		t.Fatal("the granted permission must be present")
	}
	if !membership.Binds(string(tt.SubjectA), scopeOf(t, tt.TenantA())) {
		t.Fatal("the membership must bind its own subject and tenant")
	}
}

// Binds is the question admission asks, and it must answer no to every near
// miss: the same subject in another tenant, another subject in this one, and
// a revoked membership.
func TestMembershipBindsOnlyItsOwnSubjectAndTenant(t *testing.T) {
	t.Parallel()
	membership := membershipOf(t, tt.TenantA(), tt.SubjectA)

	cases := map[string]struct {
		subject string
		tenant  sk.TenantId
		want    bool
	}{
		"its own subject and tenant":     {tt.SubjectA, tt.TenantA(), true},
		"the same subject, other tenant": {tt.SubjectA, tt.TenantB(), false},
		"another subject, same tenant":   {tt.SubjectB, tt.TenantA(), false},
		"another subject and tenant":     {tt.SubjectB, tt.TenantB(), false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := membership.Binds(string(tc.subject), scopeOf(t, tc.tenant))
			if got != tc.want {
				t.Fatalf("want %v, got %v", tc.want, got)
			}
		})
	}

	revoked := membership.Revoke()
	if revoked.Binds(string(tt.SubjectA), scopeOf(t, tt.TenantA())) {
		t.Fatal("a revoked membership binds nobody")
	}
	if (TenantMembership{}).Binds(string(tt.SubjectA), scopeOf(t, tt.TenantA())) {
		t.Fatal("the zero membership binds nobody")
	}
}

// The version is monotonic across every change, because a stale context is
// fenced by comparing the version it was issued with against the current one.
func TestMembershipVersionOnlyIncreases(t *testing.T) {
	t.Parallel()
	membership := membershipOf(t, tt.TenantA(), tt.SubjectA)

	changed, err := membership.ChangeGrants(grantsOf(t, "news:read", "newsletter:edit"))
	if err != nil {
		t.Fatal(err)
	}
	if changed.Version() != 2 {
		t.Fatalf("version: got %d", changed.Version())
	}
	if membership.Version() != 1 {
		t.Fatal("ChangeGrants must not mutate the receiver")
	}
	revoked := changed.Revoke()
	if revoked.Version() != 3 {
		t.Fatalf("revoking is a change too, got version %d", revoked.Version())
	}
	if revoked.IsActive() {
		t.Fatal("a revoked membership is not active")
	}
	// Revoking twice is idempotent in effect but still advances the version,
	// so a context issued between the two is fenced by either.
	if again := revoked.Revoke(); again.Version() != 4 || again.IsActive() {
		t.Fatalf("got version %d active %v", again.Version(), again.IsActive())
	}
}

func TestGrantMembershipRejectsIncompleteInput(t *testing.T) {
	t.Parallel()
	scope := scopeOf(t, tt.TenantA())
	if _, err := GrantMembership(sk.DataScope{}, tt.SubjectA, grantsOf(t, "news:read")); !errors.Is(err, sk.ErrScopeMissing) {
		t.Fatalf("scope: want ErrInvalidScope, got %v", err)
	}
	if _, err := GrantMembership(scope, "  ", grantsOf(t, "news:read")); !errors.Is(err, ErrInvalidMembership) {
		t.Fatalf("subject: want ErrInvalidMembership, got %v", err)
	}
	if _, err := GrantMembership(scope, tt.SubjectA, sk.GrantSet{}); !errors.Is(err, ErrInvalidMembership) {
		t.Fatalf("grants: want ErrInvalidMembership, got %v", err)
	}
	membership := membershipOf(t, tt.TenantA(), tt.SubjectA)
	if _, err := membership.ChangeGrants(sk.GrantSet{}); !errors.Is(err, ErrInvalidMembership) {
		t.Fatalf("change: want ErrInvalidMembership, got %v", err)
	}
	if _, err := (TenantMembership{}).ChangeGrants(grantsOf(t, "news:read")); !errors.Is(err, sk.ErrScopeMissing) {
		t.Fatalf("zero membership: want ErrInvalidScope, got %v", err)
	}
}
