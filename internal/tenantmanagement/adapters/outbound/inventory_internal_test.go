package outbound

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"

	kg "github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The clause 9 inventory attribute on every tenant-owned AUTH item (ADR-0003
// clause 11.7; data key design slice DKP-09, the record half of DKB-08).
// These tests read the namespaces directly, so the inventory is checked
// against everything that was stored rather than against a list the test
// keeps in step with the store.

// authGaps compares every stored item with the tenants' inventories and
// describes each disagreement: an AUTH item without the pair, one missing
// from its owner's inventory or listed in another's, a platform item that is
// listed, an entry pointing at nothing, and an entry listed twice.
func authGaps(t *testing.T, store *MemoryStore, fixtures ...tenanttest.Fixture) []string {
	t.Helper()
	var gaps []string
	listed := map[string]string{}
	for _, f := range fixtures {
		entries, err := store.Inventory(context.Background(), f.Scope)
		if err != nil {
			t.Fatalf("%s: Inventory: %v", f.Name, err)
		}
		for _, e := range entries {
			key := e.PK + "|" + e.SK
			if owner, twice := listed[key]; twice {
				gaps = append(gaps, key+" is listed by "+owner+" and "+f.Tenant.String())
			}
			listed[key] = f.Tenant.String()
		}
	}
	store.mu.RLock()
	defer store.mu.RUnlock()
	stored := map[string]bool{}
	for pk, partition := range store.auth.items {
		for sortKey, item := range partition {
			key := pk + "|" + sortKey
			stored[key] = true
			if item.invPK == "" || item.invSK == "" {
				gaps = append(gaps, key+" carries no inventory attribute")
			}
			owner, ok := listed[key]
			switch {
			case !ok:
				gaps = append(gaps, key+" is in no inventory")
			case !strings.HasPrefix(pk, "TENANT#"+owner+"#AUTH#"):
				gaps = append(gaps, key+" is listed in the inventory of "+owner)
			}
		}
	}
	for pk, partition := range store.orch.items {
		for sortKey := range partition {
			if _, ok := listed[pk+"|"+sortKey]; ok {
				gaps = append(gaps, pk+"|"+sortKey+" is an ORCH item and is inventoried")
			}
		}
	}
	for pk, partition := range store.ledger.items {
		for sortKey := range partition {
			if _, ok := listed[pk+"|"+sortKey]; ok {
				gaps = append(gaps, pk+"|"+sortKey+" is a DATA-16 ledger item and is inventoried")
			}
		}
	}
	for key := range listed {
		if !stored[key] {
			gaps = append(gaps, key+" is listed but not stored")
		}
	}
	return gaps
}

// TestTenantIsolationInventoryEnumeratesOnlyTheTenantsOwnAuthItems gives
// Tenant A and Tenant B the identical subject, bounded context, service and
// command family. Each tenant's inventory lists exactly its six AUTH items,
// the platform registry entries (which both tenants' bootstrap wrote) are in
// neither, and the platform and unset scopes have no inventory at all.
func TestTenantIsolationInventoryEnumeratesOnlyTheTenantsOwnAuthItems(t *testing.T) {
	p := tenanttest.Paired(t)
	store := NewMemoryStore()
	seed(t, store, p.A.Scope)
	seed(t, store, p.B.Scope)
	ctx := context.Background()

	if gaps := authGaps(t, store, p.A, p.B); len(gaps) != 0 {
		t.Errorf("the inventory disagrees with the table:\n%s", strings.Join(gaps, "\n"))
	}
	if len(store.orch.items) == 0 {
		t.Fatal("the fixture wrote no registry entry, so its absence was not tested")
	}

	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		store.log.entries = nil
		store.log.enabled = true
		entries, err := store.Inventory(ctx, f.Scope)
		store.log.enabled = false
		mustOK(t, err)
		for _, a := range store.log.entries {
			if a.op != opQuery || a.space != spaceInventoryIndex {
				t.Errorf("%s: the inventory read made %+v, want only queries of the inventory index", f.Name, a)
			}
		}
		var got, want []string
		for _, e := range entries {
			got = append(got, e.PK+"|"+e.SK+"|"+e.InventoryPK+"|"+e.InventorySK)
		}
		for name, key := range tenantKeys(t, f.Scope) {
			if strings.HasPrefix(name, "auth.") {
				want = append(want, key["pk"]+"|"+key["sk"]+"|"+key["invpk"]+"|"+key["invsk"])
			}
		}
		sort.Strings(got)
		sort.Strings(want)
		if len(want) != 6 || strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("%s: the inventory lists\n%s\nwant\n%s", f.Name, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		for _, other := range []tenanttest.Fixture{p.A, p.B} {
			if other.Name == f.Name {
				continue
			}
			for _, line := range got {
				if strings.Contains(line, other.Tenant.String()) || strings.Contains(line, "PLATFORM#") {
					t.Errorf("%s: the inventory lists %s", f.Name, line)
				}
			}
		}
	}

	if got, err := store.Inventory(ctx, p.Platform.Scope); !errors.Is(err, errPlatformScope) || got != nil {
		t.Errorf("the platform scope read an inventory: %v, %v", got, err)
	}
	if got, err := store.Inventory(ctx, sk.DataScope{}); !errors.Is(err, ErrUnscoped) || got != nil {
		t.Errorf("an unset scope read an inventory: %v, %v", got, err)
	}
}

// TestTenantIsolationAnAuthItemStrippedOfItsInventoryAttributeIsDetected
// proves the check above can fail: one Tenant A AUTH item stored without the
// pair, whether the index keeps a stale entry or (as a sparse DynamoDB index
// would) drops it, is reported, and nothing else is. A stale entry is also
// refused by the reader itself, which never trusts INVSK over the item.
func TestTenantIsolationAnAuthItemStrippedOfItsInventoryAttributeIsDetected(t *testing.T) {
	for _, stale := range []bool{false, true} {
		for _, name := range []string{"auth.account", "auth.membership", "auth.serviceGrant"} {
			label := name + ", dropped from the index"
			if stale {
				label = name + ", stale index entry"
			}
			t.Run(label, func(t *testing.T) {
				p := tenanttest.Paired(t)
				store := NewMemoryStore()
				seed(t, store, p.A.Scope)
				seed(t, store, p.B.Scope)
				key := tenantKeys(t, p.A.Scope)[name]
				item, ok := store.auth.items[key["pk"]][key["sk"]]
				if !ok {
					t.Fatalf("the fixture stored no %s", name)
				}
				if !stale {
					store.auth.inventory.remove(item.invPK, item.invSK)
				}
				item.invPK, item.invSK = "", ""
				store.auth.items[key["pk"]][key["sk"]] = item

				if stale {
					if _, err := store.Inventory(context.Background(), p.A.Scope); !errors.Is(err, errInventoryEntry) {
						t.Fatalf("a stale inventory entry was served: %v", err)
					}
					if _, err := store.Inventory(context.Background(), p.B.Scope); err != nil {
						t.Fatalf("Tenant A's stale entry broke Tenant B's inventory: %v", err)
					}
					return
				}
				gaps := authGaps(t, store, p.A, p.B)
				if len(gaps) == 0 {
					t.Fatal("an item without its inventory attribute went unnoticed")
				}
				for _, gap := range gaps {
					if !strings.HasPrefix(gap, key["pk"]+"|"+key["sk"]+" ") {
						t.Errorf("a gap names another item than the stripped one: %s", gap)
					}
				}
			})
		}
	}
}

// The inventory partition sits outside both leading-key namespaces for Tenant
// A and Tenant B, so a LeadingKeys condition on an ORCH prefix cannot match
// it, and every INVSK names an AUTH base key of its own tenant only. The
// platform scope renders no inventory pair for any AUTH key.
func TestTenantIsolationInventoryPartitionIsOutsideBothLeadingKeyNamespaces(t *testing.T) {
	p := tenanttest.Paired(t)
	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		orch := prefixFor(tenantOrchTemplate, f.Tenant)
		auth := prefixFor(tenantAuthTemplate, f.Tenant)
		inventory := prefixFor(tenantInventoryTemplate, f.Tenant)
		for name, key := range tenantKeys(t, f.Scope) {
			if !strings.HasPrefix(name, "auth.") {
				continue
			}
			invPK := key["invpk"]
			if !strings.HasPrefix(invPK, inventory) || hasAnyPrefix(invPK, []string{orch, auth, platformOrchPrefix}) {
				t.Errorf("%s %s: the inventory partition %q is not its own namespace", f.Name, name, invPK)
			}
			if !strings.HasSuffix(key["invsk"], "#"+key["pk"]+"#"+key["sk"]) || !strings.HasPrefix(key["pk"], auth) {
				t.Errorf("%s %s: the inventory sort key %q does not name its own AUTH item", f.Name, name, key["invsk"])
			}
		}
	}
	// A key rendered for Tenant A cannot be filed in Tenant B's inventory:
	// the pair is rendered from the key's own scope.
	keyA, err := accountKey(p.A.Scope)
	mustOK(t, err)
	if _, _, err := kg.InventoryEntry(p.B.Scope, inventoryScheme, keyA, kg.Meta()); !errors.Is(err, kg.ErrScopeMismatch) {
		t.Errorf("Tenant A's key was filed in Tenant B's inventory: %v", err)
	}
	if _, _, err := kg.InventoryEntry(sk.PlatformScope(), inventoryScheme, keyA, kg.Meta()); err == nil {
		t.Error("the platform scope rendered an inventory pair")
	}
	if _, _, err := authInventoryKeys(kg.AuthPartitionKey{}, kg.Meta()); err == nil {
		t.Error("a key that was never built rendered an inventory pair")
	}
}
