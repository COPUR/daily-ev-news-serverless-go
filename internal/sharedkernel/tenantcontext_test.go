package sharedkernel

import (
	"errors"
	"testing"
)

func decisionFor(t *testing.T, tenant, subject string) AdmissionDecision {
	t.Helper()
	grants, err := NewGrantSet("content.write", "content.read", "content.read")
	if err != nil {
		t.Fatal(err)
	}
	return AdmissionDecision{
		DecisionId:               "dec_1",
		Allowed:                  true,
		Subject:                  ActorSubjectId(subject),
		TenantId:                 MustParseTenantId(tenant),
		MembershipVersion:        3,
		TenantGrants:             grants,
		TenantEpoch:              1,
		AuthorityEpoch:           2,
		PlacementEpoch:           3,
		RecoveryAuthEpoch:        4,
		EntitlementPolicyVersion: 5,
		CellId:                   "cell-01",
	}
}

func actorFor(t *testing.T, subject string) ActorPrincipal {
	t.Helper()
	actor, err := NewActorPrincipal(ActorSubjectId(subject), "client-web", 1, GrantSet{})
	if err != nil {
		t.Fatal(err)
	}
	return actor
}

func TestNewTenantContext(t *testing.T) {
	t.Parallel()
	actor := actorFor(t, "subject-a")
	ctx, err := NewTenantContext(actor, decisionFor(t, validA, "subject-a"))
	if err != nil {
		t.Fatalf("valid context: %v", err)
	}
	if ctx.IsZero() || ctx.TenantId().String() != validA || ctx.Scope().String() != "tenant:"+validA {
		t.Fatal("context must carry the admitted tenant")
	}
	if ctx.MembershipVersion() != 3 || ctx.TenantEpoch() != 1 || ctx.AuthorityEpoch() != 2 ||
		ctx.PlacementEpoch() != 3 || ctx.RecoveryAuthEpoch() != 4 || ctx.EntitlementPolicyVersion() != 5 ||
		ctx.CellId() != "cell-01" || ctx.DecisionId() != "dec_1" {
		t.Fatal("epochs, cell and decision must be copied from the decision")
	}
	if !ctx.HasGrant("content.read") || ctx.HasGrant("media.read") || ctx.TenantGrants().Len() != 2 {
		t.Fatal("tenant grants")
	}
	if ctx.Principal().PrincipalKind() != PrincipalKindActor {
		t.Fatal("principal kind")
	}
	grants := ctx.TenantGrants().Grants()
	grants[0] = "mutated"
	if ctx.HasGrant("mutated") {
		t.Fatal("grant set must be immutable")
	}

	mutate := func(fn func(*AdmissionDecision)) AdmissionDecision {
		d := decisionFor(t, validA, "subject-a")
		fn(&d)
		return d
	}
	cases := []struct {
		name     string
		actor    ActorPrincipal
		decision AdmissionDecision
		want     error
	}{
		{"zero decision denies", actor, AdmissionDecision{}, ErrAdmissionDenied},
		{"explicit denial", actor, mutate(func(d *AdmissionDecision) { d.Allowed = false }), ErrAdmissionDenied},
		{"decision for another subject", actor, decisionFor(t, validA, "subject-b"), ErrPrincipalMismatch},
		{"decision for a service", actor, mutate(func(d *AdmissionDecision) { d.Service = "svc" }), ErrPrincipalMismatch},
		{"zero tenant", actor, mutate(func(d *AdmissionDecision) { d.TenantId = TenantId{} }), ErrInvalidAdmissionDecision},
		{"missing cell", actor, mutate(func(d *AdmissionDecision) { d.CellId = "" }), ErrInvalidAdmissionDecision},
		{"missing decision id", actor, mutate(func(d *AdmissionDecision) { d.DecisionId = "" }), ErrInvalidAdmissionDecision},
		{"zero membership version", actor, mutate(func(d *AdmissionDecision) { d.MembershipVersion = 0 }), ErrInvalidAdmissionDecision},
		{"zero actor", ActorPrincipal{}, decisionFor(t, validA, ""), ErrInvalidPrincipal},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, err := NewTenantContext(tc.actor, tc.decision)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
			if !ctx.IsZero() || ctx.Scope().IsValid() {
				t.Fatal("failed construction must yield a zero context")
			}
		})
	}
}

func TestNewSystemTenantContext(t *testing.T) {
	t.Parallel()
	system, err := NewSystemPrincipal("outbox-dispatcher", 2, "outbox.dispatch")
	if err != nil {
		t.Fatal(err)
	}
	base := AdmissionDecision{DecisionId: "dec_s", Allowed: true, Service: "outbox-dispatcher", TenantId: MustParseTenantId(validA), CellId: "cell-01"}
	ctx, err := NewSystemTenantContext(system, base)
	if err != nil || ctx.IsZero() || ctx.Principal().PrincipalKind() != PrincipalKindSystem || ctx.MembershipVersion() != 0 {
		t.Fatalf("system context: %v", err)
	}
	withMembership := base
	withMembership.MembershipVersion = 1
	if _, err := NewSystemTenantContext(system, withMembership); !errors.Is(err, ErrInvalidAdmissionDecision) {
		t.Fatal("system principal cannot inherit a membership")
	}
	withGrants := base
	withGrants.TenantGrants, _ = NewGrantSet("content.write")
	if _, err := NewSystemTenantContext(system, withGrants); !errors.Is(err, ErrInvalidAdmissionDecision) {
		t.Fatal("system principal cannot carry tenant grants")
	}
	otherService := base
	otherService.Service = "projection-worker"
	if _, err := NewSystemTenantContext(system, otherService); !errors.Is(err, ErrPrincipalMismatch) {
		t.Fatal("decision for another service must be rejected")
	}
	actorDecision := base
	actorDecision.Subject = "subject-a"
	if _, err := NewSystemTenantContext(system, actorDecision); !errors.Is(err, ErrPrincipalMismatch) {
		t.Fatal("actor decision must not admit a service")
	}
	if _, err := NewSystemTenantContext(SystemPrincipal{}, base); !errors.Is(err, ErrInvalidPrincipal) {
		t.Fatal("zero system principal")
	}
}

func TestPrincipals(t *testing.T) {
	t.Parallel()
	if _, err := NewActorPrincipal("", "client", 1, GrantSet{}); !errors.Is(err, ErrInvalidPrincipal) {
		t.Fatal("empty subject")
	}
	if _, err := NewActorPrincipal("sub", "", 1, GrantSet{}); !errors.Is(err, ErrInvalidPrincipal) {
		t.Fatal("empty client")
	}
	if _, err := NewSystemPrincipal("", 1, "family"); !errors.Is(err, ErrInvalidPrincipal) {
		t.Fatal("empty service")
	}
	if _, err := NewSystemPrincipal("svc", 1, ""); !errors.Is(err, ErrInvalidPrincipal) {
		t.Fatal("empty command family")
	}
	if _, err := NewGrantSet("a", ""); !errors.Is(err, ErrInvalidPrincipal) {
		t.Fatal("empty grant")
	}
	grants, _ := NewGrantSet("b", "a", "b")
	if got := grants.Grants(); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("sorted unique grants: %v", got)
	}
	actor, _ := NewActorPrincipal("sub", "client", 7, grants)
	if actor.Subject() != "sub" || actor.Client() != "client" || actor.AuthnVersion() != 7 || !actor.Grants().Has("a") {
		t.Fatal("actor accessors")
	}
	system, _ := NewSystemPrincipal("svc", 3, "family")
	if system.Service() != "svc" || system.PolicyVersion() != 3 || system.CommandFamily() != "family" {
		t.Fatal("system accessors")
	}
}

func TestClocks(t *testing.T) {
	t.Parallel()
	if loc := (SystemClock{}).Now().Location(); loc != nil && loc.String() != "UTC" {
		t.Fatalf("system clock must be UTC, got %s", loc)
	}
}
