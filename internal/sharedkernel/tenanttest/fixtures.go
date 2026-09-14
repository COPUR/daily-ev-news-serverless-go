// Package tenanttest builds the paired Tenant A, Tenant B and Platform
// fixtures that every behavioural boundary must be tested with. The two
// tenants share identical aggregate, idempotency, event and content-hash
// identifiers so that a test proves isolation by scope alone.
//
// The package is a test helper: it may be imported only from _test.go files
// and from the test/ tree.
package tenanttest

import (
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Fixture identifiers. They are valid canonical values and differ only in
// their last character so that a prefix-based mistake is caught.
const (
	TenantAId = "tnt_01J8ZQ5X6M2N4P8R9S0T1V2W3X"
	TenantBId = "tnt_01J8ZQ5X6M2N4P8R9S0T1V2W3Y"

	SubjectA = "subject-a"
	SubjectB = "subject-b"
	ClientId = "client-dashboard"
	CellA    = "cell-01"
	CellB    = "cell-01"

	// SharedAggregateId, SharedIdempotencyKey, SharedEventId and
	// SharedContentHash are deliberately identical across the two tenants.
	SharedAggregateId    = "agg_0000000000000001"
	SharedIdempotencyKey = "idem_0000000000000001"
	SharedEventId        = "evt_0000000000000001"
	SharedContentHash    = "sha256:0000000000000000000000000000000000000000000000000000000000000001"
)

// Pair holds the paired fixtures.
type Pair struct {
	A        sharedkernel.TenantContext
	B        sharedkernel.TenantContext
	Platform sharedkernel.PlatformScope
}

// Grants used by the fixture memberships.
var Grants = []sharedkernel.Grant{"content.read", "content.write"}

// Decision returns an allowed actor-branch admission decision for the tenant
// and subject.
func Decision(tb testing.TB, tenant, subject string) sharedkernel.AdmissionDecision {
	tb.Helper()
	grants, err := sharedkernel.NewGrantSet(Grants...)
	if err != nil {
		tb.Fatalf("grant set: %v", err)
	}
	return sharedkernel.AdmissionDecision{
		DecisionId:               "dec_" + subject,
		Allowed:                  true,
		Subject:                  sharedkernel.ActorSubjectId(subject),
		TenantId:                 sharedkernel.MustParseTenantId(tenant),
		MembershipVersion:        1,
		TenantGrants:             grants,
		TenantEpoch:              1,
		AuthorityEpoch:           1,
		PlacementEpoch:           1,
		RecoveryAuthEpoch:        1,
		EntitlementPolicyVersion: 1,
		CellId:                   CellA,
	}
}

// Actor returns an actor principal for the subject.
func Actor(tb testing.TB, subject string) sharedkernel.ActorPrincipal {
	tb.Helper()
	actor, err := sharedkernel.NewActorPrincipal(sharedkernel.ActorSubjectId(subject), ClientId, 1, sharedkernel.GrantSet{})
	if err != nil {
		tb.Fatalf("actor: %v", err)
	}
	return actor
}

// Context builds a tenant context for the tenant and subject.
func Context(tb testing.TB, tenant, subject string) sharedkernel.TenantContext {
	tb.Helper()
	ctx, err := sharedkernel.NewTenantContext(Actor(tb, subject), Decision(tb, tenant, subject))
	if err != nil {
		tb.Fatalf("tenant context: %v", err)
	}
	return ctx
}

// TenantA returns Tenant A's context.
func TenantA(tb testing.TB) sharedkernel.TenantContext { return Context(tb, TenantAId, SubjectA) }

// TenantB returns Tenant B's context.
func TenantB(tb testing.TB) sharedkernel.TenantContext { return Context(tb, TenantBId, SubjectB) }

// Platform returns the platform scope.
func Platform() sharedkernel.PlatformScope { return sharedkernel.NewPlatformScope() }

// Paired returns Tenant A, Tenant B and the platform scope together.
func Paired(tb testing.TB) Pair {
	tb.Helper()
	return Pair{A: TenantA(tb), B: TenantB(tb), Platform: Platform()}
}
