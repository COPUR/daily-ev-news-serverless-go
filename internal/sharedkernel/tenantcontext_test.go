package sharedkernel_test

import (
	"errors"
	"testing"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

var (
	admittedAt   = time.Date(2026, 9, 12, 8, 0, 0, 0, time.UTC)
	requestAt    = admittedAt.Add(30 * time.Second)
	maxStaleness = 2 * time.Minute
)

func verifiedPrincipal() sk.Principal {
	return sk.Principal{Subject: "sub-1042", SessionId: "ses-7", Verified: true, Placement: "cell-01"}
}

func admission(tenant sk.TenantId) sk.AdmissionDecision {
	return sk.AdmissionDecision{
		Admitted:           true,
		Tenant:             tenant,
		Subject:            "sub-1042",
		MembershipVersion:  9,
		EntitlementVersion: 3,
		Lifecycle:          sk.LifecycleActive,
		Epochs:             sk.Epochs{Lifecycle: 2, Authority: 5, Placement: 1, Recovery: 0},
		Placement:          "cell-01",
		DecidedAt:          admittedAt,
	}
}

func TestNewTenantContextAdmitsAVerifiedPrincipal(t *testing.T) {
	a := mustTenant(t, tenantARaw)
	ctx, err := sk.NewTenantContext(verifiedPrincipal(), admission(a), requestAt, maxStaleness)
	if err != nil {
		t.Fatalf("NewTenantContext: %v", err)
	}
	if !ctx.Scope().Equal(sk.TenantScope(a)) {
		t.Errorf("scope = %v, want tenant scope of A", ctx.Scope())
	}
	if got, ok := ctx.TenantId(); !ok || got != a {
		t.Errorf("TenantId() = %v,%v", got, ok)
	}
	if ctx.Subject() != "sub-1042" {
		t.Errorf("Subject() = %q", ctx.Subject())
	}
	if ctx.MembershipVersion() != 9 || ctx.EntitlementVersion() != 3 {
		t.Errorf("versions = %d,%d want 9,3", ctx.MembershipVersion(), ctx.EntitlementVersion())
	}
	if ctx.IsSystem() {
		t.Error("an actor context must not report IsSystem")
	}
}

// P-07: every one of these must fail closed. They are the mandatory negatives.
func TestNewTenantContextFailsClosed(t *testing.T) {
	a := mustTenant(t, tenantARaw)

	cases := []struct {
		name    string
		mutate  func(*sk.Principal, *sk.AdmissionDecision)
		at      time.Time
		wantErr error
	}{
		{
			name:    "missing admission",
			mutate:  func(_ *sk.Principal, d *sk.AdmissionDecision) { *d = sk.AdmissionDecision{} },
			wantErr: sk.ErrAdmissionDenied,
		},
		{
			name:    "not admitted",
			mutate:  func(_ *sk.Principal, d *sk.AdmissionDecision) { d.Admitted = false },
			wantErr: sk.ErrAdmissionDenied,
		},
		{
			name:    "forged: principal not verified",
			mutate:  func(p *sk.Principal, _ *sk.AdmissionDecision) { p.Verified = false },
			wantErr: sk.ErrPrincipalUnverified,
		},
		{
			name:    "forged: anonymous subject",
			mutate:  func(p *sk.Principal, _ *sk.AdmissionDecision) { p.Subject = "" },
			wantErr: sk.ErrPrincipalUnverified,
		},
		{
			name:    "replayed: decision belongs to another subject",
			mutate:  func(_ *sk.Principal, d *sk.AdmissionDecision) { d.Subject = "sub-9999" },
			wantErr: sk.ErrAdmissionDenied,
		},
		{
			name:    "decision carries no tenant",
			mutate:  func(_ *sk.Principal, d *sk.AdmissionDecision) { d.Tenant = sk.TenantId{} },
			wantErr: sk.ErrAdmissionDenied,
		},
		{
			name:    "suspended tenant",
			mutate:  func(_ *sk.Principal, d *sk.AdmissionDecision) { d.Lifecycle = sk.LifecycleSuspended },
			wantErr: sk.ErrTenantSuspended,
		},
		{
			name:    "offboarding tenant",
			mutate:  func(_ *sk.Principal, d *sk.AdmissionDecision) { d.Lifecycle = sk.LifecycleOffboarding },
			wantErr: sk.ErrTenantSuspended,
		},
		{
			name:    "unknown lifecycle",
			mutate:  func(_ *sk.Principal, d *sk.AdmissionDecision) { d.Lifecycle = sk.Lifecycle("whatever") },
			wantErr: sk.ErrAdmissionDenied,
		},
		{
			name:    "stale: membership never established",
			mutate:  func(_ *sk.Principal, d *sk.AdmissionDecision) { d.MembershipVersion = 0 },
			wantErr: sk.ErrMembershipStale,
		},
		{
			name:    "wrong placement: token minted for another cell",
			mutate:  func(p *sk.Principal, _ *sk.AdmissionDecision) { p.Placement = "cell-02" },
			wantErr: sk.ErrPlacementMismatch,
		},
		{
			name:    "stale: decision older than the staleness bound",
			at:      admittedAt.Add(5 * time.Minute),
			wantErr: sk.ErrAdmissionStale,
		},
		{
			name:    "decision dated in the future",
			at:      admittedAt.Add(-time.Minute),
			wantErr: sk.ErrAdmissionStale,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, d := verifiedPrincipal(), admission(a)
			if tc.mutate != nil {
				tc.mutate(&p, &d)
			}
			at := tc.at
			if at.IsZero() {
				at = requestAt
			}
			ctx, err := sk.NewTenantContext(p, d, at, maxStaleness)
			if err == nil {
				t.Fatalf("NewTenantContext succeeded, want %v", tc.wantErr)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("error = %v, want %v", err, tc.wantErr)
			}
			if err := ctx.Scope().Validate(); !errors.Is(err, sk.ErrScopeMissing) {
				t.Error("a rejected context returned a usable scope")
			}
		})
	}
}

func TestNewTenantContextRequiresABoundedStaleness(t *testing.T) {
	a := mustTenant(t, tenantARaw)
	for _, bound := range []time.Duration{0, -time.Second} {
		if _, err := sk.NewTenantContext(verifiedPrincipal(), admission(a), requestAt, bound); !errors.Is(err, sk.ErrAdmissionStale) {
			t.Errorf("staleness bound %v: error = %v, want ErrAdmissionStale", bound, err)
		}
	}
}

func TestZeroTenantContextIsUnusable(t *testing.T) {
	var zero sk.TenantContext
	if !zero.IsZero() {
		t.Error("zero context does not report IsZero")
	}
	if err := zero.Scope().Validate(); !errors.Is(err, sk.ErrScopeMissing) {
		t.Errorf("zero context scope Validate() = %v, want ErrScopeMissing", err)
	}
	if _, ok := zero.TenantId(); ok {
		t.Error("zero context yielded a TenantId")
	}
}

// A tenant value in a path or header is an assertion, never a source of truth.
func TestAssertTenantChecksTheAssertionAgainstTheAdmittedContext(t *testing.T) {
	a := mustTenant(t, tenantARaw)
	ctx, err := sk.NewTenantContext(verifiedPrincipal(), admission(a), requestAt, maxStaleness)
	if err != nil {
		t.Fatalf("NewTenantContext: %v", err)
	}

	if err := ctx.AssertTenant(tenantARaw); err != nil {
		t.Errorf("matching assertion rejected: %v", err)
	}
	for _, bad := range []string{tenantBRaw, "", "global", "tnt_notarealtenantidentifier", "TENANT#" + tenantARaw} {
		if err := ctx.AssertTenant(bad); !errors.Is(err, sk.ErrScopeMismatch) {
			t.Errorf("AssertTenant(%q) = %v, want ErrScopeMismatch", bad, err)
		}
	}
}

// Mixed scope: work carrying one tenant's scope must not run in another's context.
func TestAssertScopeRejectsMixedScope(t *testing.T) {
	a, b := mustTenant(t, tenantARaw), mustTenant(t, tenantBRaw)
	ctx, err := sk.NewTenantContext(verifiedPrincipal(), admission(a), requestAt, maxStaleness)
	if err != nil {
		t.Fatalf("NewTenantContext: %v", err)
	}
	if err := ctx.AssertScope(sk.TenantScope(a)); err != nil {
		t.Errorf("own scope rejected: %v", err)
	}
	for name, scope := range map[string]sk.DataScope{
		"other tenant": sk.TenantScope(b),
		"platform":     sk.PlatformScope(),
		"unset":        {},
	} {
		if err := ctx.AssertScope(scope); !errors.Is(err, sk.ErrScopeMismatch) {
			t.Errorf("AssertScope(%s) = %v, want ErrScopeMismatch", name, err)
		}
	}
}

// Revocation: a token that was genuine a minute ago is not authority now.
func TestEnsureMembershipCurrentRejectsARevokedMembership(t *testing.T) {
	a := mustTenant(t, tenantARaw)
	ctx, err := sk.NewTenantContext(verifiedPrincipal(), admission(a), requestAt, maxStaleness)
	if err != nil {
		t.Fatalf("NewTenantContext: %v", err)
	}
	if err := ctx.EnsureMembershipCurrent(9); err != nil {
		t.Errorf("current membership rejected: %v", err)
	}
	if err := ctx.EnsureMembershipCurrent(10); !errors.Is(err, sk.ErrMembershipStale) {
		t.Errorf("revoked membership = %v, want ErrMembershipStale", err)
	}
}

// Any epoch moving fences every context derived before it.
func TestEnsureEpochsCurrentFencesOnEveryEpoch(t *testing.T) {
	a := mustTenant(t, tenantARaw)
	ctx, err := sk.NewTenantContext(verifiedPrincipal(), admission(a), requestAt, maxStaleness)
	if err != nil {
		t.Fatalf("NewTenantContext: %v", err)
	}
	current := sk.Epochs{Lifecycle: 2, Authority: 5, Placement: 1, Recovery: 0}
	if err := ctx.EnsureEpochsCurrent(current); err != nil {
		t.Errorf("matching epochs rejected: %v", err)
	}
	for name, moved := range map[string]sk.Epochs{
		"lifecycle": {Lifecycle: 3, Authority: 5, Placement: 1, Recovery: 0},
		"authority": {Lifecycle: 2, Authority: 6, Placement: 1, Recovery: 0},
		"placement": {Lifecycle: 2, Authority: 5, Placement: 2, Recovery: 0},
		"recovery":  {Lifecycle: 2, Authority: 5, Placement: 1, Recovery: 1},
	} {
		if err := ctx.EnsureEpochsCurrent(moved); !errors.Is(err, sk.ErrAdmissionStale) {
			t.Errorf("%s epoch moved: err = %v, want ErrAdmissionStale", name, err)
		}
	}
}

func TestNewSystemTenantContextIsAllowlisted(t *testing.T) {
	ctx, err := sk.NewSystemTenantContext(sk.ServiceOutboxRelay, sk.PlatformScope())
	if err != nil {
		t.Fatalf("NewSystemTenantContext: %v", err)
	}
	if !ctx.IsSystem() || !ctx.Scope().IsPlatform() {
		t.Errorf("system context = system:%v scope:%v", ctx.IsSystem(), ctx.Scope())
	}
	if ctx.Subject() != string(sk.ServiceOutboxRelay) {
		t.Errorf("Subject() = %q", ctx.Subject())
	}
	if ctx.CommandFamily() != "" {
		t.Errorf("NewSystemTenantContext CommandFamily() = %q, want empty", ctx.CommandFamily())
	}
	if (sk.TenantContext{}).CommandFamily() != "" {
		t.Errorf("zero TenantContext CommandFamily() = %q, want empty", (sk.TenantContext{}).CommandFamily())
	}
}

func TestNewSystemTenantContextRefusesUnknownServicesAndUnsetScope(t *testing.T) {
	if _, err := sk.NewSystemTenantContext(sk.SystemService("whatever"), sk.PlatformScope()); !errors.Is(err, sk.ErrSystemActorForbidden) {
		t.Errorf("unknown service accepted: %v", err)
	}
	if _, err := sk.NewSystemTenantContext(sk.ServiceOutboxRelay, sk.DataScope{}); !errors.Is(err, sk.ErrScopeMissing) {
		t.Errorf("unset scope accepted: %v", err)
	}
}

func TestNewSystemTenantContextWithFamilyCarriesTrimmedFamilyAndRefusesEmpty(t *testing.T) {
	tenantScope := sk.TenantScope(sk.MustParseTenantId("tnt_01JBQZ3F7K29QD8M4XZ6B1VN5H"))
	for _, tc := range []struct {
		name   string
		scope  sk.DataScope
		isPlat bool
	}{
		{name: "tenant", scope: tenantScope, isPlat: false},
		{name: "platform", scope: sk.PlatformScope(), isPlat: true},
	} {
		ctx, err := sk.NewSystemTenantContextWithFamily(sk.ServiceReconciler, tc.scope, "  CMD-CNT-001  ")
		if err != nil {
			t.Fatalf("%s: NewSystemTenantContextWithFamily: %v", tc.name, err)
		}
		if !ctx.IsSystem() || ctx.Scope().IsPlatform() != tc.isPlat || !ctx.Scope().Equal(tc.scope) {
			t.Errorf("%s: context mismatch system=%v scope=%v", tc.name, ctx.IsSystem(), ctx.Scope())
		}
		if ctx.Subject() != string(sk.ServiceReconciler) {
			t.Errorf("%s: Subject() = %q", tc.name, ctx.Subject())
		}
		if got := ctx.CommandFamily(); got != "CMD-CNT-001" {
			t.Errorf("%s: CommandFamily() = %q, want %q", tc.name, got, "CMD-CNT-001")
		}
	}

	for _, empty := range []string{"", "   ", "\t\n"} {
		if ctx, err := sk.NewSystemTenantContextWithFamily(sk.ServiceReconciler, tenantScope, empty); !errors.Is(err, sk.ErrSystemActorForbidden) {
			t.Errorf("empty family %q: err = %v, want %v", empty, err, sk.ErrSystemActorForbidden)
		} else if !ctx.IsZero() {
			t.Errorf("empty family %q returned usable context %+v", empty, ctx)
		}
	}
	if _, err := sk.NewSystemTenantContextWithFamily(sk.SystemService("whatever"), tenantScope, "CMD-CNT-001"); !errors.Is(err, sk.ErrSystemActorForbidden) {
		t.Errorf("unknown service accepted: %v", err)
	}
	if _, err := sk.NewSystemTenantContextWithFamily(sk.ServiceReconciler, sk.DataScope{}, "CMD-CNT-001"); !errors.Is(err, sk.ErrScopeMissing) {
		t.Errorf("unset scope accepted: %v", err)
	}
}
