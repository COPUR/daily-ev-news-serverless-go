package outbound_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
)

// The administration ports are the same records under a listing and a
// compare-and-set write. The listing is the one operation here that is not
// tenant-leading, so what it refuses matters as much as what it returns.

func seededStore(t *testing.T) (*outbound.MemoryStore, records, records) {
	t.Helper()
	store := outbound.NewMemoryStore()
	a := fixtures(t, tenanttest.TenantA(), "op-a")
	b := fixtures(t, tenanttest.TenantB(), "op-b")
	put(t, store, a)
	put(t, store, b)
	return store, a, b
}

func TestAccountListingReadsUnderThePlatformScopeOnly(t *testing.T) {
	store, a, _ := seededStore(t)
	admin := store.Administration()
	ctx := context.Background()

	page, err := admin.List(ctx, sk.PlatformScope(), application.PageRequest{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 {
		t.Fatalf("items = %d, want both seeded tenants", len(page.Items))
	}
	if page.NextCursor != "" {
		t.Errorf("next cursor = %q on a page that held everything", page.NextCursor)
	}

	// A tenant scope is a tenant reading its neighbours; an unset scope is a
	// forgotten parameter. Neither is an empty page.
	if _, err := admin.List(ctx, a.scope, application.PageRequest{Limit: 10}); !errors.Is(err, application.ErrScopeMismatch) {
		t.Errorf("tenant scope: err = %v, want ErrScopeMismatch", err)
	}
	if _, err := admin.List(ctx, sk.DataScope{}, application.PageRequest{Limit: 10}); !errors.Is(err, outbound.ErrUnscoped) {
		t.Errorf("unset scope: err = %v, want ErrUnscoped", err)
	}
}

// The cursor is the last tenant id returned, the registry's own sort key, so it
// pages the registry without telling a caller how accounts are filed. Two
// pages of one each must cover both tenants exactly once.
func TestAccountListingPagesWithoutRepeatingOrSkipping(t *testing.T) {
	store, _, _ := seededStore(t)
	admin := store.Administration()
	ctx := context.Background()

	seen := map[string]int{}
	cursor := ""
	for pages := 0; pages < 5; pages++ {
		page, err := admin.List(ctx, sk.PlatformScope(), application.PageRequest{Limit: 1, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Items {
			seen[item.TenantId]++
		}
		if page.NextCursor == "" {
			break
		}
		if strings.Contains(page.NextCursor, "#") {
			t.Errorf("the cursor %q exposes a store key", page.NextCursor)
		}
		cursor = page.NextCursor
	}
	if len(seen) != 2 {
		t.Fatalf("saw %d tenants across the pages, want 2: %v", len(seen), seen)
	}
	for tenant, count := range seen {
		if count != 1 {
			t.Errorf("%s appeared %d times", tenant, count)
		}
	}
}

func TestAccountSaveComparesTheTenantEpoch(t *testing.T) {
	store, a, _ := seededStore(t)
	admin := store.Administration()
	ctx := context.Background()

	next, err := a.account.RequestSuspension()
	if err != nil {
		t.Fatal(err)
	}
	if err := admin.Save(ctx, a.scope, next, a.account.TenantEpoch()+1); !errors.Is(err, application.ErrVersionConflict) {
		t.Errorf("a wrong epoch: err = %v, want ErrVersionConflict", err)
	}
	if err := admin.Save(ctx, a.scope, next, a.account.TenantEpoch()); err != nil {
		t.Fatalf("the expected epoch: %v", err)
	}
	stored, err := admin.Load(ctx, a.scope)
	if err != nil {
		t.Fatal(err)
	}
	if stored.TenantEpoch() != next.TenantEpoch() {
		t.Errorf("stored epoch = %d, want %d", stored.TenantEpoch(), next.TenantEpoch())
	}
	// And the same write is refused a second time: the epoch has moved.
	if err := admin.Save(ctx, a.scope, next, a.account.TenantEpoch()); !errors.Is(err, application.ErrVersionConflict) {
		t.Errorf("a replayed write: err = %v, want ErrVersionConflict", err)
	}
}

func TestAccountSaveRefusesAnAbsentTenantAndAForeignRecord(t *testing.T) {
	store, a, b := seededStore(t)
	admin := store.Administration()
	ctx := context.Background()

	empty := outbound.NewMemoryStore().Administration()
	if err := empty.Save(ctx, a.scope, a.account, a.account.TenantEpoch()); !errors.Is(err, application.ErrTenantNotFound) {
		t.Errorf("absent tenant: err = %v, want ErrTenantNotFound", err)
	}
	// Tenant A's account filed under Tenant B's partition is a cross-tenant
	// write and is refused before any comparison is made.
	if err := admin.Save(ctx, b.scope, a.account, a.account.TenantEpoch()); !errors.Is(err, application.ErrScopeMismatch) {
		t.Errorf("a foreign account: err = %v, want ErrScopeMismatch", err)
	}
}

func TestMembershipListingStaysInsideOneTenant(t *testing.T) {
	store, a, b := seededStore(t)
	admin := store.MembershipAdministration()
	ctx := context.Background()

	for _, f := range []records{a, b} {
		page, err := admin.List(ctx, f.scope, application.PageRequest{Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Items) != 1 || page.Items[0].Subject != f.subject {
			t.Errorf("%s: items = %+v, want only %s", f.scope, page.Items, f.subject)
		}
	}
	// The platform scope has no tenant partition, so a memberships listing
	// under it addresses nothing.
	if _, err := admin.List(ctx, sk.PlatformScope(), application.PageRequest{Limit: 10}); err == nil {
		t.Errorf("the platform scope listed memberships")
	}
}

func TestMembershipCreateRefusesASecondMembershipAndAForeignRecord(t *testing.T) {
	store, a, b := seededStore(t)
	admin := store.MembershipAdministration()
	ctx := context.Background()

	if err := admin.Create(ctx, a.scope, a.membership); !errors.Is(err, application.ErrMembershipExists) {
		t.Errorf("a second create: err = %v, want ErrMembershipExists", err)
	}
	if err := admin.Create(ctx, b.scope, a.membership); !errors.Is(err, application.ErrScopeMismatch) {
		t.Errorf("a foreign membership: err = %v, want ErrScopeMismatch", err)
	}
	fresh := membershipWith(t, a.scope, "op-new", sk.Grant("news:read"))
	if err := admin.Create(ctx, a.scope, fresh); err != nil {
		t.Fatalf("a new subject: %v", err)
	}
	page, err := admin.List(ctx, a.scope, application.PageRequest{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 {
		t.Errorf("items = %d after a create, want 2", len(page.Items))
	}
}

func TestMembershipSaveComparesTheVersion(t *testing.T) {
	store, a, _ := seededStore(t)
	admin := store.MembershipAdministration()
	ctx := context.Background()

	revoked := a.membership.Revoke()
	if err := admin.Save(ctx, a.scope, revoked, a.membership.Version()+5); !errors.Is(err, application.ErrVersionConflict) {
		t.Errorf("a wrong version: err = %v, want ErrVersionConflict", err)
	}
	if err := admin.Save(ctx, a.scope, revoked, a.membership.Version()); err != nil {
		t.Fatalf("the expected version: %v", err)
	}
	stored, err := admin.Load(ctx, a.scope, a.subject)
	if err != nil {
		t.Fatal(err)
	}
	if stored.IsActive() {
		t.Errorf("the stored membership is still active")
	}
	absent := membershipWith(t, a.scope, "nobody", sk.Grant("news:read"))
	if err := admin.Save(ctx, a.scope, absent, 1); !errors.Is(err, application.ErrMembershipNotFound) {
		t.Errorf("an absent membership: err = %v, want ErrMembershipNotFound", err)
	}
}

// The administration ports and the read-only admission ports are the same
// records: a change made through one is what the other reads. That is what
// makes a suspension made on the administration page a refusal at every
// other route, rather than a change to a second copy.
func TestAdministrationAndAdmissionShareTheSameRecords(t *testing.T) {
	store, a, _ := seededStore(t)
	ctx := context.Background()

	suspending, err := a.account.RequestSuspension()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Administration().Save(ctx, a.scope, suspending, a.account.TenantEpoch()); err != nil {
		t.Fatal(err)
	}
	read, err := store.Accounts().Load(ctx, a.scope)
	if err != nil {
		t.Fatal(err)
	}
	if read.MayAdmit() {
		t.Errorf("admission still reads an admissible account after the administration write")
	}
}
