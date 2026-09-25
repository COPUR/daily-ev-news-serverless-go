package outbound

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The clause 9 inventory attribute on every newsletter base item (ADR-0003
// clause 11.7; data key design slice DKP-09, the record half of DKB-08, and
// DKP-15, which brought the outbox rows into the document partition).
// These tests read the store's rows directly, so the inventory is checked
// against everything that was stored rather than against a list the test
// keeps in step with the store.

const secondNewsletter = "nws_9k2m9q4x7b3vn8htgpr61z"

// populateNewsletters gives one tenant the golden document id with three
// versions and, for Tenant A, a second document. Every version renders a
// body, so the store holds META, VER, OUTBOX and BODY items.
func populateNewsletters(t *testing.T, store *Store, who tenanttest.Fixture, second bool) {
	t.Helper()
	svc := newService(t, store)
	seed(t, svc, who.Context, goldenNewsletter, 3)
	if second {
		seed(t, svc, who.Context, secondNewsletter, 1)
	}
}

// inventoryGaps compares every stored row with the tenants' inventories and
// describes each disagreement: a base item without the attribute, one missing
// from its owner's inventory or listed in another's, an entry that points at
// nothing, and an entry listed twice. Outbox rows are base items like any
// other.
func inventoryGaps(t *testing.T, store *Store, fixtures ...tenanttest.Fixture) []string {
	t.Helper()
	var gaps []string
	listed := map[string]string{}
	for _, fixture := range fixtures {
		entries, err := store.Inventory(context.Background(), fixture.Scope)
		if err != nil {
			t.Fatalf("%s: Inventory: %v", fixture.Name, err)
		}
		for _, e := range entries {
			key := e.PK + "|" + e.SK
			if owner, twice := listed[key]; twice {
				gaps = append(gaps, key+" is listed by "+owner+" and "+fixture.Tenant.String())
			}
			listed[key] = fixture.Tenant.String()
		}
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	stored := map[string]bool{}
	for _, r := range store.rows {
		key := r.pk + "|" + r.sk
		stored[key] = true
		owner, ok := listed[key]
		if invPK, invSK := r.inventoryKeys(); invPK == "" || invSK == "" {
			gaps = append(gaps, key+" carries no inventory attribute")
		}
		switch {
		case !ok:
			gaps = append(gaps, key+" is in no inventory")
		case !strings.HasPrefix(r.pk, "TENANT#"+owner+"#"):
			gaps = append(gaps, key+" is listed in the inventory of "+owner)
		}
	}
	for key := range listed {
		if !stored[key] {
			gaps = append(gaps, key+" is listed but not stored")
		}
	}
	return gaps
}

// TestTenantIsolationInventoryEnumeratesOnlyTheTenantsOwnNewsletterItems
// gives Tenant A and Tenant B the identical document id, identical version
// numbers and identical body hashes. Each tenant's inventory lists exactly
// its own META, VER, OUTBOX and BODY items, and the platform and unset scopes
// have no inventory at all.
func TestTenantIsolationInventoryEnumeratesOnlyTheTenantsOwnNewsletterItems(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	populateNewsletters(t, store, p.A, true)
	populateNewsletters(t, store, p.B, false)
	ctx := context.Background()

	if gaps := inventoryGaps(t, store, p.A, p.B); len(gaps) != 0 {
		t.Errorf("the inventory disagrees with the table:\n%s", strings.Join(gaps, "\n"))
	}

	// Tenant A: two documents (META + 3 VER, META + 1 VER). Tenant B: one
	// document (META + 3 VER). Bodies are objects, not items, so the inventory
	// lists none; they are checked under the tenant's object prefix below. Each document
	// has one outbox row per event: a draft is two (drafted, version created)
	// and each further version one, so 4 + 2 for Tenant A and 4 for Tenant B.
	for _, c := range []struct {
		fixture tenanttest.Fixture
		want    map[string]int
	}{
		{p.A, map[string]int{kindDocument: 2, kindVersion: 4, kindOutbox: 6}},
		{p.B, map[string]int{kindDocument: 1, kindVersion: 3, kindOutbox: 4}},
	} {
		entries, err := store.Inventory(ctx, c.fixture.Scope)
		if err != nil {
			t.Fatal(err)
		}
		own := "TENANT#" + c.fixture.Tenant.String() + "#"
		got := map[string]int{}
		for _, e := range entries {
			store.mu.Lock()
			got[store.rows[rowKey(e.PK, e.SK)].kind]++
			store.mu.Unlock()
			if e.InventoryPK != own+"INVENTORY#000" || !strings.HasPrefix(e.PK, own) ||
				!strings.HasSuffix(e.InventorySK, "#"+e.PK+"#"+e.SK) {
				t.Errorf("%s: the inventory lists %+v", c.fixture.Name, e)
			}
			for _, other := range []tenanttest.Fixture{p.A, p.B} {
				if other.Name != c.fixture.Name && strings.Contains(e.InventoryPK+e.InventorySK+e.PK, other.Tenant.String()) {
					t.Errorf("%s: the inventory names %s: %+v", c.fixture.Name, other.Name, e)
				}
			}
		}
		for kind, n := range c.want {
			if got[kind] != n {
				t.Errorf("%s: the inventory lists %d %s items, want %d", c.fixture.Name, got[kind], kind, n)
			}
		}
		if len(got) != len(c.want) {
			t.Errorf("%s: the inventory lists kinds %v, want %v", c.fixture.Name, got, c.want)
		}
		// Three bodies each: Tenant A's second document's body is its first
		// document's first body, one object. An erasure lane finds them under
		// the tenant's own prefix and nowhere else.
		prefix, err := BodyObjectPrefix(c.fixture.Scope)
		if err != nil {
			t.Fatal(err)
		}
		if objects := store.ObjectsUnder(prefix); len(objects) != 3 {
			t.Errorf("%s: %d body objects under %s, want 3: %v", c.fixture.Name, len(objects), prefix, objects)
		}
	}

	for name, c := range map[string]struct {
		scope sk.DataScope
		want  error
	}{
		"platform": {p.Platform.Scope, keygrammar.ErrScopeWrong},
		"unset":    {sk.DataScope{}, keygrammar.ErrScopeMissing},
	} {
		if got, err := store.Inventory(ctx, c.scope); !errors.Is(err, c.want) || got != nil {
			t.Errorf("the %s scope read an inventory: %v, %v", name, got, err)
		}
	}
}

// TestTenantIsolationANewsletterItemStrippedOfItsInventoryAttributeIsDetected
// proves the check above can fail: one Tenant A item of each kind written
// without the attribute, whether the index keeps a stale entry or (as a
// sparse DynamoDB index would) drops it, is reported, and nothing else is.
func TestTenantIsolationANewsletterItemStrippedOfItsInventoryAttributeIsDetected(t *testing.T) {
	for _, kind := range []string{kindDocument, kindVersion, kindOutbox} {
		for _, stale := range []bool{false, true} {
			name := kind + ", dropped from the index"
			if stale {
				name = kind + ", stale index entry"
			}
			t.Run(name, func(t *testing.T) {
				p := tenanttest.Paired(t)
				store := newStore(t)
				populateNewsletters(t, store, p.A, true)
				populateNewsletters(t, store, p.B, false)

				own := "TENANT#" + p.A.Tenant.String() + "#"
				var stripped string
				store.mu.Lock()
				for key, r := range store.rows {
					if r.kind != kind || !strings.HasPrefix(r.pk, own) {
						continue
					}
					switch {
					case r.document != nil:
						record := *r.document
						record.InvPK, record.InvSK = "", ""
						r.document = &record
					case r.version != nil:
						record := *r.version
						record.InvPK, record.InvSK = "", ""
						r.version = &record
					case r.outbox != nil:
						record := *r.outbox
						record.InvPK, record.InvSK = "", ""
						r.outbox = &record
					}
					if stale {
						store.rows[key] = r
					} else {
						store.put(key, r)
					}
					stripped = r.pk + "|" + r.sk
					break
				}
				store.mu.Unlock()
				if stripped == "" {
					t.Fatalf("the fixture stored no %s item", kind)
				}

				gaps := inventoryGaps(t, store, p.A, p.B)
				if len(gaps) == 0 {
					t.Fatal("an item without its inventory attribute went unnoticed")
				}
				for _, gap := range gaps {
					if !strings.HasPrefix(gap, stripped+" ") {
						t.Errorf("a gap names another item than the stripped one: %s", gap)
					}
				}
			})
		}
	}
}
