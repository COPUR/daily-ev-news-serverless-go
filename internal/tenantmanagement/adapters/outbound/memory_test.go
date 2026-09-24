package outbound_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

const (
	fixtureContext = "acquisition"
	fixtureRegion  = "eu-central-1"
	fixtureWriter  = "acquisition-api"
	fixtureBudget  = "budget-standard"
	fixtureFeature = "acquisition-runs"
	fixtureFamily  = "CMD-ACQ-002"
	fixtureNonce   = "req_0000000000000001"
	policyVersion  = 4
)

// records is one tenant's complete set of admissible records. The account
// is active; provisioned and reservation are what its bootstrap transaction
// filed before the activation was saved.
type records struct {
	scope       sk.DataScope
	subject     string
	provisioned domain.TenantAccount
	reservation domain.TenantErasureRecord
	account     domain.TenantAccount
	membership  domain.TenantMembership
	placement   domain.TenantPlacement
	profile     domain.EntitlementProfile
	binding     domain.TenantAuthorityBinding
}

func scopeOf(t *testing.T, tenant sk.TenantId) sk.DataScope {
	t.Helper()
	requested, err := domain.ParseRequestedTenant(tenant.String())
	if err != nil {
		t.Fatal(err)
	}
	scope, err := requested.LookupScope()
	if err != nil {
		t.Fatal(err)
	}
	return scope
}

func boundedContext(t *testing.T) domain.BoundedContext {
	t.Helper()
	parsed, err := domain.ParseBoundedContext(fixtureContext)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func membershipWith(t *testing.T, scope sk.DataScope, subject string, grants ...sk.Grant) domain.TenantMembership {
	t.Helper()
	if len(grants) == 0 {
		grants = tenanttest.FullGrants
	}
	set, err := sk.NewGrantSet(grants...)
	if err != nil {
		t.Fatal(err)
	}
	membership, err := domain.GrantMembership(scope, subject, set)
	if err != nil {
		t.Fatal(err)
	}
	return membership
}

// fixtures builds an admissible tenant: an active account, a settled
// placement inside its residency, a profile, a binding for the fixture
// context and one membership for the subject.
func fixtures(t *testing.T, tenant sk.TenantId, subject string) records {
	t.Helper()
	scope := scopeOf(t, tenant)
	region, err := domain.ParseRegion(fixtureRegion)
	if err != nil {
		t.Fatal(err)
	}
	residency, err := domain.NewResidencyEligibility(region)
	if err != nil {
		t.Fatal(err)
	}
	provisioned, err := domain.ProvisionAccount(scope, residency)
	if err != nil {
		t.Fatal(err)
	}
	account, err := provisioned.Activate()
	if err != nil {
		t.Fatal(err)
	}
	placement, err := domain.PlaceTenant(scope, domain.CellId(tenanttest.CellPrimary), region)
	if err != nil {
		t.Fatal(err)
	}
	budget, err := domain.ParseBudgetPolicyRef(fixtureBudget)
	if err != nil {
		t.Fatal(err)
	}
	feature, err := domain.ParseFeatureKey(fixtureFeature)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := domain.GrantEntitlements(scope, policyVersion, budget, map[domain.FeatureKey]uint64{feature: 20})
	if err != nil {
		t.Fatal(err)
	}
	writer, err := domain.ParseWriterId(fixtureWriter)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := domain.BindAuthority(scope, boundedContext(t), writer)
	if err != nil {
		t.Fatal(err)
	}
	bootstrap, err := domain.NewSecurityReceipt(scope, domain.ReceiptTenantBootstrap, 1, "sjr-bootstrap")
	if err != nil {
		t.Fatal(err)
	}
	reservation, err := domain.ReserveErasureRecord(scope, bootstrap)
	if err != nil {
		t.Fatal(err)
	}
	return records{
		scope: scope, subject: subject, provisioned: provisioned, reservation: reservation, account: account,
		membership: membershipWith(t, scope, subject), placement: placement, profile: profile, binding: binding,
	}
}

// bootstrap files the tenant's account through TENANT_BOOTSTRAP_TRANSITION,
// with its never-reuse reservation, and saves its activation.
func bootstrap(t *testing.T, store *outbound.MemoryStore, f records) {
	t.Helper()
	ctx := context.Background()
	if err := store.Bootstrapper().Bootstrap(ctx, f.scope, f.provisioned, f.reservation); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	if err := store.Administration().Save(ctx, f.scope, f.account, f.provisioned.TenantEpoch()); err != nil {
		t.Fatalf("activate: %v", err)
	}
}

// put bootstraps the tenant and files every other record under its own
// protected partitions.
func put(t *testing.T, store *outbound.MemoryStore, f records) {
	t.Helper()
	bootstrap(t, store, f)
	putRecords(t, store, f)
}

// putRecords files every record but the account. It may be repeated; the
// bootstrap may not.
func putRecords(t *testing.T, store *outbound.MemoryStore, f records) {
	t.Helper()
	steps := map[string]error{
		"membership":  store.PutMembership(f.scope, f.membership),
		"placement":   store.PutPlacement(f.scope, f.placement),
		"entitlement": store.PutEntitlements(f.scope, f.profile),
		"authority":   store.PutAuthority(f.scope, f.binding),
		"allowlist":   store.Allow(f.scope, sk.ServiceScheduler, fixtureFamily),
	}
	for name, err := range steps {
		if err != nil {
			t.Fatalf("put %s: %v", name, err)
		}
	}
}

func newAdmission(t *testing.T, store *outbound.MemoryStore, clock sk.Clock) *application.AdmissionService {
	t.Helper()
	svc, err := application.NewAdmissionService(
		store.Accounts(), store.Memberships(), store.Placements(), store.Entitlements(), store.Authorities(), store.Allowlist(),
		store.Ledger(), clock,
	)
	if err != nil {
		t.Fatalf("NewAdmissionService: %v", err)
	}
	return svc
}

func TestMemoryStoreRoundTripsEveryRecord(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewMemoryStore()
	f := fixtures(t, p.A.Tenant, p.A.Principal.Subject)
	put(t, store, f)
	ctx := context.Background()

	account, err := store.Accounts().Load(ctx, f.scope)
	if err != nil || account.State() != domain.LifecycleActive || !account.Scope().Equal(f.scope) {
		t.Fatalf("account: %+v %v", account, err)
	}
	membership, err := store.Memberships().Load(ctx, f.scope, f.subject)
	if err != nil || !membership.Binds(f.subject, f.scope) || membership.Version() != 1 {
		t.Fatalf("membership: %+v %v", membership, err)
	}
	placement, err := store.Placements().Load(ctx, f.scope)
	if err != nil || placement.Cell() != domain.CellId(tenanttest.CellPrimary) {
		t.Fatalf("placement: %+v %v", placement, err)
	}
	profile, err := store.Entitlements().Load(ctx, f.scope)
	if err != nil || profile.PolicyVersion() != policyVersion {
		t.Fatalf("profile: %+v %v", profile, err)
	}
	binding, err := store.Authorities().Load(ctx, f.scope, boundedContext(t))
	if err != nil || binding.Writer().String() != fixtureWriter {
		t.Fatalf("binding: %+v %v", binding, err)
	}
	allowed, err := store.Allowlist().Allows(ctx, f.scope, sk.ServiceScheduler, fixtureFamily)
	if err != nil || !allowed {
		t.Fatalf("allowlist: %v %v", allowed, err)
	}
	if allowed, _ := store.Allowlist().Allows(ctx, f.scope, sk.ServiceScheduler, "CMD-ACQ-001"); allowed {
		t.Error("the allowlist is per command family")
	}
	if allowed, _ := store.Allowlist().Allows(ctx, f.scope, sk.ServiceReconciler, fixtureFamily); allowed {
		t.Error("the allowlist is per service")
	}
}

func TestMemoryStoreAnswersNotFoundForAnAbsentRecord(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewMemoryStore()
	ctx := context.Background()
	scope := p.A.Scope

	loads := map[string]func() error{
		"account":     func() error { _, err := store.Accounts().Load(ctx, scope); return err },
		"membership":  func() error { _, err := store.Memberships().Load(ctx, scope, p.A.Principal.Subject); return err },
		"placement":   func() error { _, err := store.Placements().Load(ctx, scope); return err },
		"entitlement": func() error { _, err := store.Entitlements().Load(ctx, scope); return err },
		"authority":   func() error { _, err := store.Authorities().Load(ctx, scope, boundedContext(t)); return err },
	}
	for name, load := range loads {
		if err := load(); !errors.Is(err, application.ErrNotFound) {
			t.Errorf("%s: want ErrNotFound, got %v", name, err)
		}
	}
	if allowed, err := store.Allowlist().Allows(ctx, scope, sk.ServiceScheduler, fixtureFamily); allowed || err != nil {
		t.Errorf("an empty allowlist allows nothing: %v %v", allowed, err)
	}
}

// A put replaces: the store holds the current record, so a revocation or a
// version advance written through it is what admission reads next.
func TestMemoryStorePutReplacesTheRecord(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewMemoryStore()
	f := fixtures(t, p.A.Tenant, p.A.Principal.Subject)
	put(t, store, f)

	if err := store.PutMembership(f.scope, f.membership.Revoke()); err != nil {
		t.Fatal(err)
	}
	membership, err := store.Memberships().Load(context.Background(), f.scope, f.subject)
	if err != nil {
		t.Fatal(err)
	}
	if membership.IsActive() || membership.Version() != 2 {
		t.Errorf("the revocation was not stored: active %v version %d", membership.IsActive(), membership.Version())
	}
}

// A record that carries no valid scope of its own, or one that disagrees with
// the partition named, is refused rather than filed. Every put and every load
// on an unusable scope is refused too: the platform scope has no tenant
// partition, and an unset scope addresses nothing.
func TestMemoryStoreRefusesUnusableRecordsAndScopes(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewMemoryStore()
	f := fixtures(t, p.A.Tenant, p.A.Principal.Subject)

	t.Run("a zero record", func(t *testing.T) {
		ctx := context.Background()
		puts := map[string]error{
			"account":     store.Bootstrapper().Bootstrap(ctx, f.scope, domain.TenantAccount{}, f.reservation),
			"reservation": store.Bootstrapper().Bootstrap(ctx, f.scope, f.provisioned, domain.TenantErasureRecord{}),
			"membership":  store.PutMembership(f.scope, domain.TenantMembership{}),
			"placement":   store.PutPlacement(f.scope, domain.TenantPlacement{}),
			"entitlement": store.PutEntitlements(f.scope, domain.EntitlementProfile{}),
			"authority":   store.PutAuthority(f.scope, domain.TenantAuthorityBinding{}),
		}
		for name, err := range puts {
			if !errors.Is(err, application.ErrScopeMismatch) {
				t.Errorf("%s: want ErrScopeMismatch, got %v", name, err)
			}
		}
	})

	for name, scope := range map[string]sk.DataScope{"the platform scope": sk.PlatformScope(), "an unset scope": {}} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			ops := map[string]func() error{
				"bootstrap":        func() error { return store.Bootstrapper().Bootstrap(ctx, scope, f.provisioned, f.reservation) },
				"load standing":    func() error { _, err := store.Ledger().Standing(ctx, scope); return err },
				"load reservation": func() error { _, err := store.Termination().Reservation(ctx, scope); return err },
				"put membership":   func() error { return store.PutMembership(scope, f.membership) },
				"put placement":    func() error { return store.PutPlacement(scope, f.placement) },
				"put entitlements": func() error { return store.PutEntitlements(scope, f.profile) },
				"put authority":    func() error { return store.PutAuthority(scope, f.binding) },
				"allow":            func() error { return store.Allow(scope, sk.ServiceScheduler, fixtureFamily) },
				"load account":     func() error { _, err := store.Accounts().Load(ctx, scope); return err },
				"load membership":  func() error { _, err := store.Memberships().Load(ctx, scope, f.subject); return err },
				"load placement":   func() error { _, err := store.Placements().Load(ctx, scope); return err },
				"load entitlement": func() error { _, err := store.Entitlements().Load(ctx, scope); return err },
				"load authority":   func() error { _, err := store.Authorities().Load(ctx, scope, boundedContext(t)); return err },
			}
			for op, run := range ops {
				err := run()
				if err == nil {
					t.Errorf("%s: an unusable scope was accepted", op)
					continue
				}
				if errors.Is(err, application.ErrNotFound) {
					t.Errorf("%s: an unusable scope reads as not found rather than as a refusal", op)
				}
			}
			if allowed, err := store.Allowlist().Allows(ctx, scope, sk.ServiceScheduler, fixtureFamily); allowed || err == nil {
				t.Errorf("allows: %v %v, want a refusal", allowed, err)
			}
		})
	}
	if err := store.Allow(f.scope, sk.SystemService(" "), fixtureFamily); err == nil {
		t.Error("a blank service was allowlisted")
	}
	if err := store.Allow(f.scope, sk.ServiceScheduler, " "); err == nil {
		t.Error("a blank command family was allowlisted")
	}
}

// The end-to-end proof: the real use case admits an actor and a service over
// the store, so the store is a usable implementation of every port and not a
// friendlier second one.
func TestMemoryStoreAdmitsThroughTheRealUseCase(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewMemoryStore()
	f := fixtures(t, p.A.Tenant, p.A.Principal.Subject)
	put(t, store, f)
	svc := newAdmission(t, store, sk.NewFixedClock(p.Now))
	ctx := context.Background()

	requested, err := domain.ParseRequestedTenant(tenanttest.TenantARaw)
	if err != nil {
		t.Fatal(err)
	}
	decision, err := svc.AdmitActor(ctx, application.ActorAdmissionRequest{
		Actor: p.A.Principal, Requested: requested, Context: boundedContext(t), Nonce: fixtureNonce,
	})
	if err != nil {
		t.Fatalf("AdmitActor: %v", err)
	}
	built, err := sk.NewTenantContext(p.A.Principal, decision, p.Now, tenanttest.AdmissionStaleness)
	if err != nil || !built.Scope().Equal(f.scope) || !built.HasGrant("news:read") {
		t.Fatalf("the kernel must accept the decision: %v", err)
	}

	system, err := svc.AdmitService(ctx, application.ServiceAdmissionRequest{
		Service: sk.ServiceScheduler, CommandFamily: fixtureFamily, Requested: requested, Context: boundedContext(t), Nonce: fixtureNonce,
	})
	if err != nil || !system.IsSystem() || !system.Scope().Equal(f.scope) {
		t.Fatalf("AdmitService: %+v %v", system, err)
	}
}

func TestMemoryStoreIsSafeForConcurrentUse(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewMemoryStore()
	a := fixtures(t, p.A.Tenant, p.A.Principal.Subject)
	b := fixtures(t, p.B.Tenant, p.B.Principal.Subject)
	put(t, store, a)
	bootstrap(t, store, b)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			putRecords(t, store, b)
		}()
		go func() {
			defer wg.Done()
			ctx := context.Background()
			_, _ = store.Accounts().Load(ctx, a.scope)
			_, _ = store.Memberships().Load(ctx, a.scope, a.subject)
			_, _ = store.Placements().Load(ctx, b.scope)
			_, _ = store.Entitlements().Load(ctx, b.scope)
			_, _ = store.Authorities().Load(ctx, a.scope, boundedContext(t))
			_, _ = store.Allowlist().Allows(ctx, b.scope, sk.ServiceScheduler, fixtureFamily)
			_, _ = store.Ledger().Standing(ctx, a.scope)
		}()
	}
	wg.Wait()

	if _, err := store.Accounts().Load(context.Background(), b.scope); err != nil {
		t.Fatalf("B after concurrent puts: %v", err)
	}
}
