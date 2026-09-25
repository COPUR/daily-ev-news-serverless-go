package outbound

import (
	"context"
	"errors"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

func activeAccount(t *testing.T, scope sk.DataScope) domain.TenantAccount {
	t.Helper()
	region, err := domain.ParseRegion("eu-central-1")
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
	return account
}

// These tests reach inside the store on purpose: what they prove is where the
// account listing reads from, which no port exposes. DKB-05 found the listing
// walking every tenant's records; it must read the platform registry and load
// each account by its exact key instead.
func TestTenantIsolationAccountListingReadsTheRegistry(t *testing.T) {
	p := tenanttest.Paired(t)
	store := NewMemoryStore()
	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		if err := store.PutAccount(f.Scope, activeAccount(t, f.Scope)); err != nil {
			t.Fatal(err)
		}
	}
	list := func() []string {
		t.Helper()
		page, err := store.Administration().List(context.Background(), p.Platform.Scope, application.PageRequest{Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		out := make([]string, 0, len(page.Items))
		for _, item := range page.Items {
			out = append(out, item.TenantId)
		}
		return out
	}

	if got := list(); len(got) != 2 || got[0] != tenanttest.TenantARaw || got[1] != tenanttest.TenantBRaw {
		t.Fatalf("listing = %v, want Tenant A then Tenant B", got)
	}
	registry, err := RegistryKey(p.Platform.Scope, p.A.Tenant)
	if err != nil {
		t.Fatal(err)
	}
	if len(store.registry) != 1 || len(store.registry[registry]) != 2 {
		t.Fatalf("registry = %v, want one partition holding both tenants", store.registry)
	}

	// An account the registry does not hold is not listed, even though its
	// record is present: the listing never walks the account records.
	delete(store.registry[registry], tenanttest.TenantBRaw)
	if got := list(); len(got) != 1 || got[0] != tenanttest.TenantARaw {
		t.Errorf("listing without Tenant B's registry entry = %v, want only Tenant A", got)
	}

	// A registered tenant whose account is not written yet is skipped rather
	// than listed empty or refused: provisioning writes the registry first.
	store.registry[registry][tenanttest.TenantBRaw] = p.B.Tenant
	keyB, err := AccountKey(p.B.Scope)
	if err != nil {
		t.Fatal(err)
	}
	delete(store.accounts, keyB)
	if got := list(); len(got) != 1 || got[0] != tenanttest.TenantARaw {
		t.Errorf("listing with Tenant B registered but unwritten = %v, want only Tenant A", got)
	}

	// The registry is platform-owned: a tenant scope is refused, not handed
	// an empty page.
	if _, err := store.Administration().List(context.Background(), p.A.Scope, application.PageRequest{Limit: 10}); !errors.Is(err, application.ErrScopeMismatch) {
		t.Errorf("Tenant A listing the registry: err = %v, want ErrScopeMismatch", err)
	}
	if _, err := registryPartition(p.B.Scope, "00"); !errors.Is(err, application.ErrScopeMismatch) {
		t.Errorf("registry partition under Tenant B: err = %v, want ErrScopeMismatch", err)
	}
}

// Memberships are listed from the tenant's own index partition, so Tenant A's
// listing cannot see Tenant B's membership even for a shared subject.
func TestTenantIsolationMembershipListingReadsTheIndex(t *testing.T) {
	p := tenanttest.Paired(t)
	store := NewMemoryStore()
	grants, err := sk.NewGrantSet(tenanttest.FullGrants...)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		membership, err := domain.GrantMembership(f.Scope, "op-shared", grants)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.PutMembership(f.Scope, membership); err != nil {
			t.Fatal(err)
		}
	}
	if len(store.membershipIndex) != 2 {
		t.Fatalf("index partitions = %d, want one per tenant", len(store.membershipIndex))
	}
	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		page, err := store.MembershipAdministration().List(context.Background(), f.Scope, application.PageRequest{Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Items) != 1 || page.Items[0].TenantId != f.Tenant.String() {
			t.Errorf("%s listing = %+v, want only its own membership", f.Name, page.Items)
		}
	}
}
