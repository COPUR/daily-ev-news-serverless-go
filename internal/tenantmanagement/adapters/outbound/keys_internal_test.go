package outbound

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	kg "github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/memtable/memtabletest"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// Regenerate the golden file with:
//
//	go test ./internal/tenantmanagement/adapters/outbound/ -run TestGoldenData11Keys -update
//
// The golden pins the DATA-11 key shapes and the leading-key prefixes a
// future dynamodb:LeadingKeys condition will match. A change to it is a
// change to what an IAM policy grants, and is reviewed as one.
var update = flag.Bool("update", false, "rewrite the golden files")

// Identities both tenants share on purpose (tenanttest): if two keys differ,
// the scope is what differed.
const (
	sharedSubject = "sub-shared-1"
	sharedContext = "acquisition"
	sharedFamily  = "CMD-ACQ-002"
	sharedWriter  = "acquisition-api"
	sharedRegion  = "eu-central-1"
	sharedBudget  = "budget-standard"
	sharedFeature = "acquisition-runs"
)

// The namespaces as a LeadingKeys condition sees them. The tenant forms are
// templates over the tenant identifier.
const (
	tenantOrchTemplate = "TENANT#{tenantId}#ORCH#"
	tenantAuthTemplate = "TENANT#{tenantId}#AUTH#"
	platformOrchPrefix = "PLATFORM#ORCH#"
	// The clause 9 inventory index partition. It is no LeadingKeys prefix
	// an API role holds: only the restore, export and offboarding workers
	// read it (inventory.go).
	tenantInventoryTemplate = "TENANT#{tenantId}#INVENTORY#"
)

func prefixFor(template string, tenant sk.TenantId) string {
	return strings.Replace(template, "{tenantId}", tenant.String(), 1)
}

func mustOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func boundedContextOf(t *testing.T) domain.BoundedContext {
	t.Helper()
	bc, err := domain.ParseBoundedContext(sharedContext)
	mustOK(t, err)
	return bc
}

// seed files one admissible tenant's complete record set through the
// store's own writers.
func seed(t *testing.T, store *MemoryStore, scope sk.DataScope) {
	t.Helper()
	region, err := domain.ParseRegion(sharedRegion)
	mustOK(t, err)
	residency, err := domain.NewResidencyEligibility(region)
	mustOK(t, err)
	grants, err := sk.NewGrantSet(tenanttest.FullGrants...)
	mustOK(t, err)
	membership, err := domain.GrantMembership(scope, sharedSubject, grants)
	mustOK(t, err)
	placement, err := domain.PlaceTenant(scope, domain.CellId(tenanttest.CellPrimary), region)
	mustOK(t, err)
	budget, err := domain.ParseBudgetPolicyRef(sharedBudget)
	mustOK(t, err)
	feature, err := domain.ParseFeatureKey(sharedFeature)
	mustOK(t, err)
	profile, err := domain.GrantEntitlements(scope, 1, budget, map[domain.FeatureKey]uint64{feature: 20})
	mustOK(t, err)
	writer, err := domain.ParseWriterId(sharedWriter)
	mustOK(t, err)
	binding, err := domain.BindAuthority(scope, boundedContextOf(t), writer)
	mustOK(t, err)

	bootstrapActive(t, store, scope, residency)
	mustOK(t, store.PutMembership(scope, membership))
	mustOK(t, store.PutPlacement(scope, placement))
	mustOK(t, store.PutEntitlements(scope, profile))
	mustOK(t, store.PutAuthority(scope, binding))
	mustOK(t, store.Allow(scope, sk.ServiceScheduler, sharedFamily))
}

// keyPair is one item's base-table key pair, or an index key pair, as the
// golden records it.
func keyPair(pk, sortKey fmt.Stringer) map[string]string {
	out := map[string]string{}
	out["pk"] = pk.String()
	out["sk"] = sortKey.String()
	return out
}

// withInventory adds the clause 9 inventory pair an AUTH item carries,
// rendered by the builder the store's writer uses.
func withInventory(t *testing.T, pair map[string]string, pk kg.AuthPartitionKey, sortKey kg.SortKey) map[string]string {
	t.Helper()
	invPK, invSK, err := authInventoryKeys(pk, sortKey)
	mustOK(t, err)
	pair["invpk"] = invPK.String()
	pair["invsk"] = invSK.String()
	return pair
}

// tenantKeys renders every key Tenant Management files one tenant's records
// under, through the same builders the store uses, with the inventory pair
// of every AUTH item.
func tenantKeys(t *testing.T, scope sk.DataScope) map[string]map[string]string {
	t.Helper()
	account, err := accountKey(scope)
	mustOK(t, err)
	membership, subject, err := membershipKey(scope, sharedSubject)
	mustOK(t, err)
	ipk, isk, err := membershipIndexKeys(scope, subject)
	mustOK(t, err)
	placement, err := placementKey(scope)
	mustOK(t, err)
	entitlement, err := entitlementKey(scope)
	mustOK(t, err)
	authority, err := authorityKey(scope, boundedContextOf(t))
	mustOK(t, err)
	grant, family, err := serviceGrantKeys(scope, sk.ServiceScheduler, sharedFamily)
	mustOK(t, err)
	out := map[string]map[string]string{}
	out["auth.account"] = withInventory(t, keyPair(account, kg.Meta()), account, kg.Meta())
	out["auth.membership"] = withInventory(t, keyPair(membership, kg.Meta()), membership, kg.Meta())
	out["auth.placement"] = withInventory(t, keyPair(placement, kg.Meta()), placement, kg.Meta())
	out["auth.entitlement"] = withInventory(t, keyPair(entitlement, kg.Meta()), entitlement, kg.Meta())
	out["auth.authority"] = withInventory(t, keyPair(authority, kg.Meta()), authority, kg.Meta())
	out["auth.serviceGrant"] = withInventory(t, keyPair(grant, family), grant, family)
	out["index.membershipList"] = keyPair(ipk, isk)
	return out
}

// registryKeys renders the registry item of each tenant named.
func registryKeys(t *testing.T, tenants ...sk.TenantId) map[string]map[string]string {
	t.Helper()
	out := map[string]map[string]string{}
	for i, tenant := range tenants {
		pk, sortKey, err := accountRegistry{}.entryKeys(sk.PlatformScope(), tenant)
		mustOK(t, err)
		out["orch.accountRegistry."+string(rune('A'+i))] = keyPair(pk, sortKey)
	}
	return out
}

func TestGoldenData11Keys(t *testing.T) {
	p := tenanttest.Paired(t)
	prefixes := map[string]string{}
	prefixes["tenantOrch"] = tenantOrchTemplate
	prefixes["tenantAuth"] = tenantAuthTemplate
	prefixes["platformOrch"] = platformOrchPrefix
	prefixes["tenantInventoryIndex"] = tenantInventoryTemplate
	golden := map[string]any{}
	golden["leadingKeyPrefixes"] = prefixes
	golden["tenantA"] = tenantKeys(t, p.A.Scope)
	golden["tenantB"] = tenantKeys(t, p.B.Scope)
	golden["platform"] = registryKeys(t, p.A.Tenant, p.B.Tenant)
	got, err := json.MarshalIndent(golden, "", "  ")
	mustOK(t, err)
	got = append(got, '\n')
	path := filepath.Join("testdata", "data11_keys.golden.json")
	if *update {
		mustOK(t, os.MkdirAll("testdata", 0o755))
		mustOK(t, os.WriteFile(path, got, 0o644))
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s (regenerate with -update): %v", path, err)
	}
	if string(got) != string(want) {
		t.Fatalf("the DATA-11 keys changed; review the diff, then regenerate with -update\n got: %s\nwant: %s", got, want)
	}
}

// Every AUTH key a tenant's records render starts with that tenant's AUTH
// prefix and never with an ORCH prefix, and every registry key starts with
// the platform ORCH prefix. That is the property a LeadingKeys condition on
// the ORCH prefixes relies on to keep API roles out of AUTH.
func TestTenantIsolationLeadingKeyPrefixesSeparateTheNamespaces(t *testing.T) {
	p := tenanttest.Paired(t)
	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		orch := prefixFor(tenantOrchTemplate, f.Tenant)
		auth := prefixFor(tenantAuthTemplate, f.Tenant)
		for name, key := range tenantKeys(t, f.Scope) {
			pk := key["pk"]
			if strings.HasPrefix(pk, orch) || strings.HasPrefix(pk, platformOrchPrefix) {
				t.Errorf("%s %s: a protected record renders an ORCH key %q", f.Name, name, pk)
			}
			if strings.HasPrefix(name, "auth.") && !strings.HasPrefix(pk, auth) {
				t.Errorf("%s %s: %q is not under %q", f.Name, name, pk, auth)
			}
			if strings.HasPrefix(name, "index.") && !strings.HasPrefix(pk, "TENANT#"+f.Tenant.String()+"#") {
				t.Errorf("%s %s: a tenant-facing index %q does not lead with its tenant", f.Name, name, pk)
			}
		}
	}
	for name, key := range registryKeys(t, p.A.Tenant, p.B.Tenant) {
		if !strings.HasPrefix(key["pk"], platformOrchPrefix) {
			t.Errorf("%s: %q is not under %q", name, key["pk"], platformOrchPrefix)
		}
	}
}

// --- the ORCH writer cannot address AUTH ---------------------------------------

// The orchestration namespace's writer is typed on kg.OrchPartitionKey.
// These method expressions stop compiling if any of them is widened to take
// another key type.
var (
	_ func(*orchNamespace, kg.OrchPartitionKey, kg.SortKey, any) (staged, error)          = (*orchNamespace).stage
	_ func(*orchNamespace, kg.OrchPartitionKey, kg.SortKey, any) error                    = (*orchNamespace).put
	_ func(*orchNamespace, kg.OrchPartitionKey, kg.SortKey, any) (bool, error)            = (*orchNamespace).get
	_ func(*orchNamespace, kg.OrchPartitionKey, string, int) ([]row, error)               = (*orchNamespace).query
	_ func(accountRegistry, kg.OrchPartitionKey, kg.SortKey, sk.TenantId) (staged, error) = accountRegistry.stageEntry
)

// reachableTypes walks every type a value of t can reach through its fields,
// pointers, maps, slices, arrays and channels.
func reachableTypes(t reflect.Type, seen map[reflect.Type]bool) {
	if seen[t] {
		return
	}
	seen[t] = true
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Chan:
		reachableTypes(t.Elem(), seen)
	case reflect.Map:
		reachableTypes(t.Key(), seen)
		reachableTypes(t.Elem(), seen)
	case reflect.Struct:
		for i := 0; i < t.NumField(); i++ {
			reachableTypes(t.Field(i).Type, seen)
		}
	}
}

// Structurally, the orchestration path holds nothing from which the
// protected namespace can be reached: not the AUTH namespace or its table,
// not the store that owns it, not an AUTH key. Each namespace is its own
// memtable.Table, so the ORCH table reaches no AUTH item or index. And orch.go, the file that is the ORCH
// namespace, never names an AUTH builder, key type or namespace.
func TestTenantIsolationOrchPathHoldsNoAuthPath(t *testing.T) {
	forbidden := map[reflect.Type]string{}
	forbidden[reflect.TypeOf(authNamespace{})] = "the AUTH namespace"
	forbidden[reflect.TypeOf(MemoryStore{})] = "the store that owns the AUTH namespace"
	forbidden[reflect.TypeOf(kg.AuthPartitionKey{})] = "an AUTH partition key"
	forbidden[reflect.TypeOf(listingEntry{})] = "a membership listing entry"
	forbidden[reflect.TypeOf(ledgerNamespace{})] = "the DATA-16 ledger namespace"
	forbidden[reflect.TypeOf(kg.ErasurePartitionKey{})] = "a DATA-16 ledger key"
	for _, root := range []reflect.Type{reflect.TypeOf(accountRegistry{}), reflect.TypeOf(orchNamespace{})} {
		seen := map[reflect.Type]bool{}
		reachableTypes(root, seen)
		for typ := range seen {
			if what, bad := forbidden[typ]; bad {
				t.Errorf("%s reaches %s (%s)", root, what, typ)
			}
		}
	}

	file, err := parser.ParseFile(token.NewFileSet(), "orch.go", nil, 0)
	mustOK(t, err)
	names := map[string]bool{}
	for _, name := range strings.Fields("TenantAuthPartition AuthPartitionKey authNamespace authPartition singletonKey " +
		"MemoryStore accountKey membershipKey placementKey entitlementKey authorityKey serviceGrantKeys requireTenant " +
		"listingEntry inventoryIndexName membershipIndexName authInventoryKeys InventoryEntry InventoryPartition Inventory " +
		"TenantErasurePartition ErasurePartitionKey ledgerNamespace reservationKey tombstoneKey accountRecordOf") {
		names[name] = true
	}
	ast.Inspect(file, func(n ast.Node) bool {
		if ident, ok := n.(*ast.Ident); ok && names[ident.Name] {
			t.Errorf("orch.go names %s: the ORCH namespace must not reach AUTH", ident.Name)
		}
		return true
	})
}

func hasAnyPrefix(key string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}

// Behaviourally, for Tenant A and for Tenant B: what the ORCH writer writes
// lands under that tenant's ORCH prefix and nowhere in AUTH, even when the
// TYPE and identity are exactly those of a protected record.
func TestTenantIsolationOrchWriterCannotAddressAuthKeys(t *testing.T) {
	p := tenanttest.Paired(t)
	store := NewMemoryStore()
	seed(t, store, p.A.Scope)
	seed(t, store, p.B.Scope)
	store.log.enabled = true

	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		// The protected account's own TYPE and identity, offered to the
		// orchestration builder: it renders an ORCH key, never the AUTH one.
		orchKey, err := kg.TenantOrchPartition(f.Scope, accountType, f.Tenant)
		mustOK(t, err)
		authKey, err := accountKey(f.Scope)
		mustOK(t, err)
		if orchKey.String() == authKey.String() {
			t.Fatalf("%s: the ORCH and AUTH builders rendered one key %q", f.Name, orchKey)
		}
		mustOK(t, store.orch.put(orchKey, kg.Meta(), map[string]string{"state": "pending"}))

		account, err := store.Accounts().Load(context.Background(), f.Scope)
		if err != nil || account.State() != domain.LifecycleActive {
			t.Errorf("%s: an ORCH write changed the protected account: %v %v", f.Name, account.State(), err)
		}
	}

	orchPrefixes := []string{platformOrchPrefix, prefixFor(tenantOrchTemplate, p.A.Tenant), prefixFor(tenantOrchTemplate, p.B.Tenant)}
	authPrefixes := []string{prefixFor(tenantAuthTemplate, p.A.Tenant), prefixFor(tenantAuthTemplate, p.B.Tenant)}
	writes := 0
	for _, a := range store.log.entries {
		if a.space == spaceOrch && a.op == opPut {
			writes++
			if !hasAnyPrefix(a.partition, orchPrefixes) || hasAnyPrefix(a.partition, authPrefixes) {
				t.Errorf("the ORCH writer wrote %q", a.partition)
			}
		}
	}
	if writes != 2 {
		t.Errorf("ORCH writes = %d, want one for Tenant A and one for Tenant B", writes)
	}
	// And at rest: every item in each namespace is under that namespace's
	// prefixes, whoever wrote it, the bootstrap registry entries included.
	for _, item := range memtabletest.Items(t, store.orch.table) {
		if !hasAnyPrefix(item.PK, orchPrefixes) {
			t.Errorf("the ORCH namespace holds %q", item.PK)
		}
	}
	for _, item := range memtabletest.Items(t, store.auth.table) {
		if !hasAnyPrefix(item.PK, authPrefixes) {
			t.Errorf("the AUTH namespace holds %q", item.PK)
		}
	}
}

// --- the account registry ------------------------------------------------------

// The listing returns Tenant A and Tenant B through the registry: one query
// on the registry partition, then an exact-key read of each listed account.
// It queries no tenant partition and reads no account the registry does not
// name. An account filed in AUTH without a registry entry, which only a
// write bypassing the bootstrap transition can produce, is not listed: that
// is what proves the listing reads the registry rather than the tenants.
func TestTenantIsolationAccountListingReadsTheRegistryNotTenantPartitions(t *testing.T) {
	p := tenanttest.Paired(t)
	store := NewMemoryStore()
	seed(t, store, p.A.Scope)
	seed(t, store, p.B.Scope)

	unregistered, err := sk.ParseTenantId("tnt_01JBR00000000000000000000Z")
	mustOK(t, err)
	unregisteredScope := sk.TenantScope(unregistered)
	region, err := domain.ParseRegion(sharedRegion)
	mustOK(t, err)
	residency, err := domain.NewResidencyEligibility(region)
	mustOK(t, err)
	stray, err := domain.ProvisionAccount(unregisteredScope, residency)
	mustOK(t, err)
	strayKey, err := accountKey(unregisteredScope)
	mustOK(t, err)
	mustOK(t, store.auth.put(strayKey, kg.Meta(), accountRecordOf(stray)))

	store.log.enabled = true
	page, err := store.Administration().List(context.Background(), sk.PlatformScope(), application.PageRequest{Limit: 10})
	mustOK(t, err)
	got := map[string]bool{}
	for _, item := range page.Items {
		got[item.TenantId] = true
	}
	if len(got) != 2 || !got[p.A.Tenant.String()] || !got[p.B.Tenant.String()] {
		t.Fatalf("listed %v, want exactly Tenant A and Tenant B", got)
	}

	registry, _, err := accountRegistry{}.entryKeys(sk.PlatformScope(), p.A.Tenant)
	mustOK(t, err)
	wantGets := map[string]bool{}
	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		key, err := accountKey(f.Scope)
		mustOK(t, err)
		wantGets[key.String()] = true
	}
	queries := 0
	for _, a := range store.log.entries {
		switch {
		case a.op == opPut:
			t.Errorf("a listing wrote %s %q", a.space, a.partition)
		case a.op == opQuery && (a.space != spaceOrch || a.partition != registry.String()):
			t.Errorf("a listing queried %s %q; only the registry partition may be queried", a.space, a.partition)
		case a.op == opQuery:
			queries++
		case a.op == opGet && (a.space != spaceAuth || !wantGets[a.partition]):
			t.Errorf("a listing read %s %q, which the registry did not name", a.space, a.partition)
		}
	}
	if queries != registryScheme.Count() {
		t.Errorf("registry queries = %d, want one per bucket (%d)", queries, registryScheme.Count())
	}
}

// A platform-scope registry read refuses a tenant scope and an unset one,
// and a registry entry cannot be rendered under a tenant scope.
func TestTenantIsolationRegistryRefusesATenantScope(t *testing.T) {
	p := tenanttest.Paired(t)
	store := NewMemoryStore()
	seed(t, store, p.A.Scope)
	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		if _, _, err := store.registry().page(f.Scope, "", 10); !errors.Is(err, application.ErrScopeMismatch) {
			t.Errorf("%s: a tenant-scoped registry read: err = %v, want ErrScopeMismatch", f.Name, err)
		}
		if _, _, err := store.registry().entryKeys(f.Scope, f.Tenant); !errors.Is(err, application.ErrScopeMismatch) {
			t.Errorf("%s: a tenant-scoped registry key: err = %v, want ErrScopeMismatch", f.Name, err)
		}
	}
	if _, _, err := store.registry().page(sk.DataScope{}, "", 10); !errors.Is(err, ErrUnscoped) {
		t.Errorf("an unset scope: err = %v, want ErrUnscoped", err)
	}
	if _, _, err := store.registry().page(sk.PlatformScope(), "not a cursor", 10); !errors.Is(err, application.ErrMalformedRequest) {
		t.Errorf("a cursor that was never issued: err = %v, want ErrMalformedRequest", err)
	}
}

// --- identity and scope --------------------------------------------------------

// Tenant A and Tenant B hold records under identical subjects, bounded
// contexts, services and command families. Every key still differs, because
// the tenant leads it; and the platform registry renders the two tenants as
// two distinct items of one platform partition.
func TestTenantIsolationIdenticalIdsRenderDistinctKeys(t *testing.T) {
	p := tenanttest.Paired(t)
	a := tenantKeys(t, p.A.Scope)
	b := tenantKeys(t, p.B.Scope)
	seen := map[string]string{}
	for name := range a {
		if a[name]["pk"] == b[name]["pk"] {
			t.Errorf("%s: Tenant A and Tenant B share the key %q", name, a[name]["pk"])
		}
		for who, key := range map[string]string{"A": a[name]["pk"], "B": b[name]["pk"]} {
			if other, dup := seen[key]; dup {
				t.Errorf("%s %s renders %q, already rendered by %s", who, name, key, other)
			}
			seen[key] = who + " " + name
		}
	}
	registry := registryKeys(t, p.A.Tenant, p.B.Tenant)
	ra, rb := registry["orch.accountRegistry.A"], registry["orch.accountRegistry.B"]
	if ra["pk"] != rb["pk"] || ra["sk"] == rb["sk"] {
		t.Errorf("the registry renders A as %v and B as %v; want one partition, two items", ra, rb)
	}
}

// Every protected builder refuses the platform scope and an unset scope; the
// platform registry refuses a tenant scope. Neither refusal reads as absent.
func TestTenantIsolationEachNamespaceRefusesTheWrongScopeKind(t *testing.T) {
	bc := boundedContextOf(t)
	builders := map[string]func(sk.DataScope) error{}
	builders["account"] = func(s sk.DataScope) error { _, err := accountKey(s); return err }
	builders["placement"] = func(s sk.DataScope) error { _, err := placementKey(s); return err }
	builders["entitlement"] = func(s sk.DataScope) error { _, err := entitlementKey(s); return err }
	builders["membership"] = func(s sk.DataScope) error { _, _, err := membershipKey(s, sharedSubject); return err }
	builders["authority"] = func(s sk.DataScope) error { _, err := authorityKey(s, bc); return err }
	builders["serviceGrant"] = func(s sk.DataScope) error {
		_, _, err := serviceGrantKeys(s, sk.ServiceScheduler, sharedFamily)
		return err
	}
	for name, build := range builders {
		if err := build(sk.PlatformScope()); !errors.Is(err, errPlatformScope) {
			t.Errorf("%s under the platform scope: err = %v, want errPlatformScope", name, err)
		}
		if err := build(sk.DataScope{}); !errors.Is(err, ErrUnscoped) {
			t.Errorf("%s under an unset scope: err = %v, want ErrUnscoped", name, err)
		}
	}
	p := tenanttest.Paired(t)
	if _, _, err := membershipIndexKeys(sk.PlatformScope(), kg.Id{}); err == nil {
		t.Error("the membership index rendered a platform partition")
	}
	if _, _, err := (accountRegistry{}).entryKeys(p.A.Scope, p.A.Tenant); !errors.Is(err, application.ErrScopeMismatch) {
		t.Errorf("a registry entry under Tenant A: err = %v, want ErrScopeMismatch", err)
	}
}

// A subject, a service and a command family are free text, so each is keyed
// by its digest (#59): a value holding '#', white space, a namespace spelling
// or more than a segment's bytes is stored and read back, and never appears
// in a key. A blank value is the one that cannot be keyed, and reads as
// absent: nothing can have been filed under it.
func TestFreeTextIdentitiesAreKeyedByTheirDigest(t *testing.T) {
	p := tenanttest.Paired(t)
	store := NewMemoryStore()
	seed(t, store, p.A.Scope)
	ctx := context.Background()
	grants, err := sk.NewGrantSet(tenanttest.FullGrants...)
	mustOK(t, err)

	adversarial := []string{
		"a#b",
		"first last",
		"TENANT#" + p.B.Tenant.String() + "#ORCH#ACCOUNT#x",
		"PLATFORM#ORCH#TENANTS#000",
		strings.Repeat("s", 300),
	}
	for _, subject := range adversarial {
		membership, err := domain.GrantMembership(p.A.Scope, subject, grants)
		mustOK(t, err)
		if err := store.MembershipAdministration().Create(ctx, p.A.Scope, membership); err != nil {
			t.Fatalf("creating the subject %.40q: %v", subject, err)
		}
		got, err := store.Memberships().Load(ctx, p.A.Scope, subject)
		if err != nil || got.Subject() != subject {
			t.Errorf("the subject %.40q read back as %.40q, %v", subject, got.Subject(), err)
		}
		// Tenant B's identical subject was never filed.
		if _, err := store.Memberships().Load(ctx, p.B.Scope, subject); !errors.Is(err, application.ErrNotFound) {
			t.Errorf("tenant B read tenant A's subject %.40q: %v", subject, err)
		}
	}
	for _, family := range []string{"CMD ACQ", "CMD#ACQ", strings.Repeat("f", 300)} {
		if err := store.Allow(p.A.Scope, sk.ServiceScheduler, family); err != nil {
			t.Fatalf("allowlisting %.40q: %v", family, err)
		}
		if allowed, err := store.Allowlist().Allows(ctx, p.A.Scope, sk.ServiceScheduler, family); !allowed || err != nil {
			t.Errorf("the family %.40q: %v %v, want allowed", family, allowed, err)
		}
		if allowed, _ := store.Allowlist().Allows(ctx, p.B.Scope, sk.ServiceScheduler, family); allowed {
			t.Errorf("tenant B is allowlisted for tenant A's family %.40q", family)
		}
	}
	if allowed, _ := store.Allowlist().Allows(ctx, p.A.Scope, sk.ServiceScheduler, "CMD ACQ "); allowed {
		t.Error("a family differing by a trailing space matched another family's entry")
	}

	// No stored key spells a value: every AUTH partition and sort key, and
	// every membership index key, is the grammar's tokens and fixed-width hex.
	var keys []string
	for _, item := range memtabletest.Items(t, store.auth.table) {
		keys = append(keys, item.PK+"|"+item.SK)
		for _, index := range item.Indexes {
			keys = append(keys, index.PK+"|"+index.SK)
		}
	}
	for _, key := range keys {
		for _, value := range append(adversarial, "CMD ACQ", "CMD#ACQ", string(sk.ServiceScheduler)) {
			if value != "" && strings.Contains(key, value) {
				t.Errorf("the key %.80q spells the value %.40q", key, value)
			}
		}
		if strings.Contains(key, "#ORCH#") || strings.HasPrefix(key, "PLATFORM#") {
			t.Errorf("an AUTH key reaches another namespace: %.80q", key)
		}
	}

	if _, err := store.Memberships().Load(ctx, p.A.Scope, "  "); !errors.Is(err, application.ErrNotFound) {
		t.Errorf("a blank subject: err = %v, want ErrNotFound", err)
	}
	if allowed, err := store.Allowlist().Allows(ctx, p.A.Scope, sk.ServiceScheduler, " "); allowed || err != nil {
		t.Errorf("a blank family: %v %v, want false and no error", allowed, err)
	}
	if _, err := store.MembershipAdministration().List(ctx, p.A.Scope, application.PageRequest{Limit: 1, Cursor: "  "}); !errors.Is(err, application.ErrMalformedRequest) {
		t.Errorf("a blank membership cursor: err = %v, want ErrMalformedRequest", err)
	}
}

// --- the bootstrap transition --------------------------------------------------

func writesOf(log *accessLog) []access {
	var out []access
	for _, a := range log.entries {
		if a.op == opPut {
			out = append(out, a)
		}
	}
	return out
}

// Filing a tenant's first account is the one transaction that touches both
// scopes: the tenant's DATA-16 never-reuse reservation, its AUTH account and
// the platform registry entry for the same tenant. Every later account write,
// an administration save, touches the tenant's AUTH partition alone.
func TestTenantIsolationOnlyTheBootstrapTransitionReachesPlatformScope(t *testing.T) {
	p := tenanttest.Paired(t)
	store := NewMemoryStore()
	store.log.enabled = true
	residency := residencyOf(t)
	ctx := context.Background()

	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		provisioned, err := domain.ProvisionAccount(f.Scope, residency)
		mustOK(t, err)
		authKey, err := accountKey(f.Scope)
		mustOK(t, err)
		ledgerKey, err := reservationKey(f.Scope)
		mustOK(t, err)
		registry, _, err := accountRegistry{}.entryKeys(sk.PlatformScope(), f.Tenant)
		mustOK(t, err)

		store.log.entries = nil
		mustOK(t, store.Bootstrapper().Bootstrap(ctx, f.Scope, provisioned, reservationFor(t, f.Scope)))
		writes := writesOf(store.log)
		if len(writes) != 3 || writes[0].space != spaceErasure || writes[0].partition != ledgerKey.String() ||
			writes[1].space != spaceOrch || writes[1].partition != registry.String() ||
			writes[2].space != spaceAuth || writes[2].partition != authKey.String() {
			t.Fatalf("%s bootstrap wrote %+v, want the reservation, the registry entry and the AUTH account", f.Name, writes)
		}

		active, err := provisioned.Activate()
		mustOK(t, err)
		store.log.entries = nil
		mustOK(t, store.Administration().Save(ctx, f.Scope, active, provisioned.TenantEpoch()))
		suspending, err := active.RequestSuspension()
		mustOK(t, err)
		mustOK(t, store.Administration().Save(ctx, f.Scope, suspending, active.TenantEpoch()))
		for _, w := range writesOf(store.log) {
			if w.space != spaceAuth || w.partition != authKey.String() {
				t.Errorf("%s: a later account write reached %s %q", f.Name, w.space, w.partition)
			}
		}
	}

	// A refused bootstrap writes nothing, in any namespace or scope.
	store.log.entries = nil
	foreign, err := domain.ProvisionAccount(p.A.Scope, residency)
	mustOK(t, err)
	own, err := domain.ProvisionAccount(p.B.Scope, residency)
	mustOK(t, err)
	activeB, err := own.Activate()
	mustOK(t, err)
	fresh := NewMemoryStore()
	fresh.log.enabled = true
	bootstrap := fresh.Bootstrapper().Bootstrap
	for name, attempt := range map[string]func() error{
		"a zero account":             func() error { return bootstrap(ctx, p.B.Scope, domain.TenantAccount{}, reservationFor(t, p.B.Scope)) },
		"another tenant account":     func() error { return bootstrap(ctx, p.B.Scope, foreign, reservationFor(t, p.B.Scope)) },
		"a zero reservation":         func() error { return bootstrap(ctx, p.B.Scope, own, domain.TenantErasureRecord{}) },
		"another tenant reservation": func() error { return bootstrap(ctx, p.B.Scope, own, reservationFor(t, p.A.Scope)) },
		"an account past provisioning": func() error {
			return bootstrap(ctx, p.B.Scope, activeB, reservationFor(t, p.B.Scope))
		},
		"the platform scope": func() error { return bootstrap(ctx, sk.PlatformScope(), foreign, reservationFor(t, p.A.Scope)) },
		"an unset scope":     func() error { return bootstrap(ctx, sk.DataScope{}, foreign, reservationFor(t, p.A.Scope)) },
	} {
		if err := attempt(); err == nil {
			t.Errorf("%s: the bootstrap was accepted", name)
		}
	}
	if writes := writesOf(fresh.log); len(writes) != 0 {
		t.Errorf("refused bootstraps wrote %+v", writes)
	}
	if len(memtabletest.Items(t, fresh.orch.table)) != 0 || len(memtabletest.Items(t, fresh.auth.table)) != 0 || len(memtabletest.Items(t, fresh.ledger.table)) != 0 {
		t.Errorf("refused bootstraps left items behind")
	}
}

// The membership index is ordered by subject digest, and the cursor a caller
// holds is a subject: paging through a tenant's memberships two at a time
// returns each exactly once, the same set one unpaged listing returns, and
// never a Tenant B membership.
func TestMembershipPagesCoverEverySubjectOnceUnderDigestOrder(t *testing.T) {
	p := tenanttest.Paired(t)
	store := NewMemoryStore()
	seed(t, store, p.A.Scope)
	seed(t, store, p.B.Scope)
	ctx := context.Background()
	grants, err := sk.NewGrantSet(tenanttest.FullGrants...)
	mustOK(t, err)
	for _, subject := range []string{"sub-1", "sub-2", "sub-3", "a#b", "first last", "sub-6", "sub-7"} {
		for _, scope := range []sk.DataScope{p.A.Scope, p.B.Scope} {
			membership, err := domain.GrantMembership(scope, subject, grants)
			mustOK(t, err)
			mustOK(t, store.MembershipAdministration().Create(ctx, scope, membership))
		}
	}
	all, err := store.MembershipAdministration().List(ctx, p.A.Scope, application.PageRequest{Limit: 100})
	mustOK(t, err)
	want := map[string]bool{}
	for _, item := range all.Items {
		want[item.Subject] = true
	}
	if len(want) < 7 || all.NextCursor != "" {
		t.Fatalf("the unpaged listing holds %d subjects, next %q", len(want), all.NextCursor)
	}
	seen := map[string]int{}
	cursor := ""
	for pages := 0; ; pages++ {
		if pages > len(want) {
			t.Fatalf("paging did not end after %d pages", pages)
		}
		page, err := store.MembershipAdministration().List(ctx, p.A.Scope, application.PageRequest{Limit: 2, Cursor: cursor})
		mustOK(t, err)
		for _, item := range page.Items {
			seen[item.Subject]++
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	for subject := range want {
		if seen[subject] != 1 {
			t.Errorf("the subject %q was listed %d times across pages", subject, seen[subject])
		}
	}
	if len(seen) != len(want) {
		t.Errorf("paging listed %d subjects, the unpaged listing %d", len(seen), len(want))
	}
}
