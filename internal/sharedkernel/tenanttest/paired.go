// Package tenanttest provides the paired Tenant A / Tenant B / Platform
// fixtures that every behavioural boundary ships with.
//
// The two tenants deliberately share identical aggregate identifiers,
// idempotency keys and content hashes. That is the whole point: if a repository
// method, a key builder, a cache entry or a projection can tell the two apart,
// it is because it carried the scope, not because the data happened to differ.
// A test that passes with distinct IDs proves nothing about isolation.
package tenanttest

import (
	"testing"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Canonical fixture identifiers. These are test data; tools/archcheck rejects
// literals of this shape outside _test.go files and this package.
const (
	TenantARaw = "tnt_01JBQZ3F7K29QD8M4XZ6B1VN5H"
	TenantBRaw = "tnt_01JBQZ9W2MD6K4Z8QX3B7V1N5H"

	// Shared across both tenants on purpose.
	SharedAggregateId    = "art_2m9q4x7k3b8vn5htgpr61z"
	SharedIdempotencyKey = "idem_7k3b8vn5htgpr61z2m9q4x"
	SharedContentHash    = "9f2c6b1d84a7e530cf19b4d62a8e07153c9fd4ba61e872035dc4a9f7b18e6d20"

	// Cells. Placement is routing metadata, never authority.
	CellPrimary   = "cell-01"
	CellSecondary = "cell-02"

	// Subjects. Exported because a context that consumes these fixtures has
	// to build its own tenant-side records — a membership, an allowlist
	// entry — for the same subject the fixture admits, and deriving that
	// subject from Principal.Subject is only possible where a *testing.T is
	// already in hand.
	SubjectA = "sub-a-1042"
	SubjectB = "sub-b-2317"
)

// AdmissionStaleness is the bound the fixtures admit under. It is minutes, not
// a session: caching an admission decision for a session defeats revocation.
const AdmissionStaleness = 2 * time.Minute

// Fixture is one admitted party.
type Fixture struct {
	Name      string
	Tenant    sk.TenantId
	Scope     sk.DataScope
	Principal sk.Principal
	Admission sk.AdmissionDecision
	Context   sk.TenantContext
}

// Pair is the Tenant A / Tenant B / Platform set plus the deterministic clock
// and identifier generator they were built with.
type Pair struct {
	A        Fixture
	B        Fixture
	Platform Fixture

	Clock *sk.FixedClock
	Ids   *sk.CountingIdGenerator
	Now   time.Time
}

// Negative is a construction that must fail closed, with the error it must fail
// with. Range over [Pair.Negatives] at every boundary that builds a context.
type Negative struct {
	Name      string
	Principal sk.Principal
	Admission sk.AdmissionDecision
	At        time.Time
	WantErr   error
}

var baseNow = time.Date(2026, 9, 12, 8, 0, 0, 0, time.UTC)

// Paired builds the fixtures. It fails the test rather than returning an error,
// because a fixture that cannot be built is a broken test, not a test case.
func Paired(t testing.TB) Pair {
	t.Helper()

	decidedAt := baseNow
	now := baseNow.Add(30 * time.Second)

	p := Pair{
		Clock: sk.NewFixedClock(now),
		Ids:   sk.NewCountingIdGenerator("9r4t6v8x2z5b7d1f3h5j7k"),
		Now:   now,
	}
	p.A = tenantFixture(t, "tenant-a", TenantARaw, SubjectA, decidedAt)
	p.B = tenantFixture(t, "tenant-b", TenantBRaw, SubjectB, decidedAt)

	platformCtx, err := sk.NewSystemTenantContext(sk.ServiceReconciler, sk.PlatformScope())
	if err != nil {
		t.Fatalf("tenanttest: building the platform context: %v", err)
	}
	p.Platform = Fixture{Name: "platform", Scope: sk.PlatformScope(), Context: platformCtx}

	return p
}

func tenantFixture(t testing.TB, name, raw, subject string, decidedAt time.Time) Fixture {
	t.Helper()

	id, err := sk.ParseTenantId(raw)
	if err != nil {
		t.Fatalf("tenanttest: parsing %s: %v", name, err)
	}
	principal := sk.Principal{Subject: subject, SessionId: "ses-" + name, Verified: true, Placement: CellPrimary}
	grants, err := sk.NewGrantSet(FullGrants...)
	if err != nil {
		t.Fatalf("tenanttest: building the grant set: %v", err)
	}
	admission := sk.AdmissionDecision{
		Admitted:           true,
		Tenant:             id,
		Subject:            subject,
		MembershipVersion:  9,
		EntitlementVersion: 3,
		Lifecycle:          sk.LifecycleActive,
		Epochs:             sk.Epochs{Lifecycle: 2, Authority: 5, Placement: 1},
		Placement:          CellPrimary,
		DecidedAt:          decidedAt,
		TenantGrants:       grants,
	}
	ctx, err := sk.NewTenantContext(principal, admission, decidedAt.Add(30*time.Second), AdmissionStaleness)
	if err != nil {
		t.Fatalf("tenanttest: admitting %s: %v", name, err)
	}
	return Fixture{Name: name, Tenant: id, Scope: sk.TenantScope(id), Principal: principal, Admission: admission, Context: ctx}
}

// FullGrants is what the paired fixtures' memberships carry: every grant the
// platform's contexts require, so a happy path is not blocked by a fixture.
// A boundary that needs to prove it refuses a missing grant uses WithGrants to
// build a membership without it.
//
// A context that adds a grant adds it here too. The alternative is a fixture
// that silently stops exercising the path it was written for.
var FullGrants = []sk.Grant{
	"news:read", "editorial:review",
	"sources:read", "sources:admin",
	"pipeline:read", "pipeline:run", "pipeline:recover",
	"newsletter:read", "newsletter:edit", "newsletter:approve",
	"cpo:read",
	"catalog:read", "catalog:admin",
}

// SystemPair is the Tenant A / Tenant B / Platform set for an allowlisted
// system service confined to one command family.
type SystemPair struct {
	A        Fixture
	B        Fixture
	Platform Fixture
}

// PairedSystem builds paired Tenant A, Tenant B and Platform system fixtures
// for an allowlisted service and command family.
func PairedSystem(t testing.TB, service sk.SystemService, commandFamily string) SystemPair {
	t.Helper()
	p := Paired(t)
	return SystemPair{
		A:        Fixture{Name: p.A.Name, Tenant: p.A.Tenant, Scope: p.A.Scope, Context: p.A.SystemContext(t, service, commandFamily)},
		B:        Fixture{Name: p.B.Name, Tenant: p.B.Tenant, Scope: p.B.Scope, Context: p.B.SystemContext(t, service, commandFamily)},
		Platform: Fixture{Name: p.Platform.Name, Scope: p.Platform.Scope, Context: p.Platform.SystemContext(t, service, commandFamily)},
	}
}

// SystemContext builds a system context confined to this fixture's scope and
// the given command family.
func (f Fixture) SystemContext(t testing.TB, service sk.SystemService, commandFamily string) sk.TenantContext {
	t.Helper()
	ctx, err := sk.NewSystemTenantContextWithFamily(service, f.Scope, commandFamily)
	if err != nil {
		t.Fatalf("tenanttest: building system context for %s (%s): %v", f.Name, commandFamily, err)
	}
	return ctx
}

// WithGrants returns the fixture's context carrying exactly these grants, so a
// test can prove that a capability the membership does not have is refused.
// Everything else about the admission is unchanged, which is the point: the
// only difference between the happy path and the refusal is the grant.
func (f Fixture) WithGrants(t testing.TB, grants ...sk.Grant) sk.TenantContext {
	t.Helper()
	set, err := sk.NewGrantSet(grants...)
	if err != nil {
		t.Fatalf("tenanttest: building the grant set: %v", err)
	}
	admission := f.Admission
	admission.TenantGrants = set
	ctx, err := sk.NewTenantContext(f.Principal, admission, admission.DecidedAt.Add(30*time.Second), AdmissionStaleness)
	if err != nil {
		t.Fatalf("tenanttest: admitting %s with %v: %v", f.Name, grants, err)
	}
	return ctx
}

// CurrentEpochs is what Tenant Management currently reports for the fixtures, so
// a boundary can call EnsureEpochsCurrent in its happy path.
func (p Pair) CurrentEpochs() sk.Epochs {
	return p.A.Admission.Epochs
}

// Negatives are the mandatory failures: missing, forged, stale, suspended,
// wrong-placement and mixed-scope. Every boundary that derives a context must
// prove it refuses all of them.
func (p Pair) Negatives() []Negative {
	at := p.Now

	missing := Negative{Name: "missing", Principal: p.A.Principal, Admission: sk.AdmissionDecision{}, At: at, WantErr: sk.ErrAdmissionDenied}

	forged := p.A
	forged.Principal.Verified = false

	stale := p.A

	suspended := p.A
	suspended.Admission.Lifecycle = sk.LifecycleSuspended

	wrongCell := p.A
	wrongCell.Principal.Placement = CellSecondary

	// Mixed scope: tenant A's principal presented with tenant B's decision.
	mixed := p.A
	mixed.Admission.Tenant = p.B.Tenant
	mixed.Admission.Subject = p.B.Principal.Subject

	return []Negative{
		missing,
		{Name: "forged", Principal: forged.Principal, Admission: forged.Admission, At: at, WantErr: sk.ErrPrincipalUnverified},
		{Name: "stale", Principal: stale.Principal, Admission: stale.Admission, At: stale.Admission.DecidedAt.Add(AdmissionStaleness + time.Second), WantErr: sk.ErrAdmissionStale},
		{Name: "suspended", Principal: suspended.Principal, Admission: suspended.Admission, At: at, WantErr: sk.ErrTenantSuspended},
		{Name: "wrong-placement", Principal: wrongCell.Principal, Admission: wrongCell.Admission, At: at, WantErr: sk.ErrPlacementMismatch},
		{Name: "mixed-scope", Principal: mixed.Principal, Admission: mixed.Admission, At: at, WantErr: sk.ErrAdmissionDenied},
	}
}

// Build derives the context for a negative case. It returns the error the case
// is asserting.
func (n Negative) Build() (sk.TenantContext, error) {
	return sk.NewTenantContext(n.Principal, n.Admission, n.At, AdmissionStaleness)
}

// TenantA and TenantB parse the canonical fixture tenant identifiers.
//
// They exist alongside the raw constants because most consumers want the
// parsed identifier and have no *testing.T at the point they want it — a
// package-level fixture record, a table entry. Parsing a constant this package
// controls cannot fail, so the panic is unreachable and no test can be written
// that observes it.
func TenantA() sk.TenantId { return sk.MustParseTenantId(TenantARaw) }

// TenantB is TenantA's counterpart, identical in every respect but identity.
func TenantB() sk.TenantId { return sk.MustParseTenantId(TenantBRaw) }
