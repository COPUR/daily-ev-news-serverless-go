package outbound_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// TestTenantIsolationInventoryEnumeratesOnlyTheTenantsOwnItems loads the same
// vendor file into both tenants, with the same import and product ids, and
// enumerates each tenant through the clause 9 inventory index.
func TestTenantIsolationInventoryEnumeratesOnlyTheTenantsOwnItems(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	// One generator per tenant, so both tenants mint identical import ids.
	svcA, svcB := service(t, store), service(t, store)

	first := load(t, svcA, p.A.Context, 0, "Chargers", "EV-1", "EV-2")
	load(t, svcA, p.A.Context, 1, "Home chargers", "EV-1")
	theirs := load(t, svcB, p.B.Context, 0, "Chargers", "EV-1", "EV-2")
	if theirs.ImportId != first.ImportId {
		t.Fatal("the fixture gave the two tenants different import ids, so this proves nothing")
	}

	entriesA, err := store.Inventory(ctx, p.A.Scope)
	if err != nil {
		t.Fatalf("Inventory A: %v", err)
	}
	entriesB, err := store.Inventory(ctx, p.B.Scope)
	if err != nil {
		t.Fatalf("Inventory B: %v", err)
	}

	// Tenant A holds two imports (META, one chunk, one or two products, and
	// three outbox rows each: requested, chunk read, validated), two source
	// claims, and a catalogue with two activations and their two outbox rows.
	// Outbox rows are tenant-owned base items and in the inventory (DKP-12).
	if want := (1 + 1 + 2 + 3) + (1 + 1 + 1 + 3) + 2 + (1 + 2 + 2); len(entriesA) != want {
		t.Errorf("tenant A's inventory has %d entries, want %d", len(entriesA), want)
	}
	// Tenant B holds one import of two products with its three rows, its
	// claim, and a catalogue with one activation and its row.
	if want := (1 + 1 + 2 + 3) + 1 + (1 + 1 + 1); len(entriesB) != want {
		t.Errorf("tenant B's inventory has %d entries, want %d", len(entriesB), want)
	}

	ownA := "TENANT#" + tenanttest.TenantARaw + "#"
	ownB := "TENANT#" + tenanttest.TenantBRaw + "#"
	seen := map[string]bool{}
	for _, e := range entriesA {
		if !strings.HasPrefix(e.PK, ownA) || !strings.HasPrefix(e.InventoryPK, ownA) {
			t.Errorf("tenant A's inventory lists %s / %s", e.InventoryPK, e.PK)
		}
		if strings.Contains(e.PK+e.InventoryPK+e.InventorySK, tenanttest.TenantBRaw) {
			t.Errorf("tenant A's inventory names tenant B: %+v", e)
		}
		if strings.HasPrefix(e.PK, "PLATFORM#") {
			t.Errorf("tenant A's inventory lists a platform item: %+v", e)
		}
		seen[e.PK+"|"+e.SK] = true
	}
	for _, e := range entriesB {
		if !strings.HasPrefix(e.PK, ownB) || seen[e.PK+"|"+e.SK] {
			t.Errorf("tenant B's inventory lists %s / %s", e.PK, e.SK)
		}
	}

	// Every item tenant A's first import consists of is in the inventory.
	id, err := domain.ParseImportId(first.ImportId)
	if err != nil {
		t.Fatal(err)
	}
	pk, err := outbound.ImportPartitionKey(p.A.Scope, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, sortKey := range []string{"META", "CHUNK#00000000000000000001",
		"PRODUCT#" + mustProductId(t, "EV-1").String(), "PRODUCT#" + mustProductId(t, "EV-2").String()} {
		if !seen[pk.String()+"|"+sortKey] {
			t.Errorf("tenant A's inventory misses %s / %s", pk, sortKey)
		}
	}
}

// TestTenantIsolationIdenticalImportIdsInTwoTenantsStayApart: two tenants
// mint the same import id for the same file and neither collides with, reads
// or lists the other's.
func TestTenantIsolationIdenticalImportIdsInTwoTenantsStayApart(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	svcA, svcB := service(t, store), service(t, store)

	mine := load(t, svcA, p.A.Context, 0, "Chargers", "EV-1", "EV-2")
	theirs := load(t, svcB, p.B.Context, 0, "Home chargers", "EV-1")
	if mine.ImportId != theirs.ImportId {
		t.Fatal("the fixture gave the two tenants different import ids, so this proves nothing")
	}
	for _, c := range []struct {
		fixture  tenanttest.Fixture
		svc      *application.Service
		products int
		category string
	}{{p.A, svcA, 2, "Chargers"}, {p.B, svcB, 1, "Home chargers"}} {
		page, err := c.svc.ListProducts(ctx, c.fixture.Context, "", application.PageRequest{})
		if err != nil {
			t.Fatalf("%s: ListProducts: %v", c.fixture.Name, err)
		}
		if len(page.Items) != c.products {
			t.Errorf("%s sees %d products, want %d", c.fixture.Name, len(page.Items), c.products)
		}
		for _, item := range page.Items {
			if item.Category != c.category {
				t.Errorf("%s reads another tenant's product: %+v", c.fixture.Name, item)
			}
		}
		imports, err := c.svc.ListImports(ctx, c.fixture.Context, "", application.PageRequest{})
		if err != nil {
			t.Fatalf("%s: ListImports: %v", c.fixture.Name, err)
		}
		if len(imports.Items) != 1 || !imports.Items[0].Live {
			t.Errorf("%s lists %+v", c.fixture.Name, imports.Items)
		}
	}
	// The same key read under the other scope is the other tenant's item, or
	// nothing: never this one.
	id, err := domain.ParseImportId(mine.ImportId)
	if err != nil {
		t.Fatal(err)
	}
	loadedA, err := store.Imports().Load(ctx, p.A.Scope, id)
	if err != nil {
		t.Fatal(err)
	}
	loadedB, err := store.Imports().Load(ctx, p.B.Scope, id)
	if err != nil {
		t.Fatal(err)
	}
	if loadedA.ProductCount() != 2 || loadedB.ProductCount() != 1 {
		t.Errorf("one import id resolved across tenants: A has %d products, B has %d", loadedA.ProductCount(), loadedB.ProductCount())
	}
	if !loadedA.Scope().Equal(p.A.Scope) || !loadedB.Scope().Equal(p.B.Scope) {
		t.Error("a loaded import carries the wrong scope")
	}
}

// descendingIds mints identifier bodies in falling order, so a listing that
// sorted by id instead of by request time would come back reversed.
type descendingIds struct{ n int }

func (d *descendingIds) NewId() string {
	d.n++
	return strings.Repeat("0", 21) + string(rune('9'-d.n))
}

// Listing is in request-time order, whatever the ids say, and a page
// boundary returns every import once.
func TestImportListingPagesInRequestOrder(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	clock := sk.NewFixedClock(at)
	svc, err := application.NewService(store.Imports(), store.Catalogs(), store.Products(), clock, &descendingIds{})
	if err != nil {
		t.Fatal(err)
	}
	var requested []string
	for n := 0; n < 3; n++ {
		imp, err := svc.RequestImport(ctx, p.A.Context, application.RequestImportCommand{
			SourceHash: sourceHashOf(n, 1), Vendor: "Acme Charging", ChunkCount: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		requested = append(requested, imp.ImportId)
		clock.Advance(time.Second)
	}
	var listed []string
	cursor := ""
	for pages := 0; pages < 5; pages++ {
		page, err := store.Imports().List(ctx, p.A.Scope, application.PageRequest{Limit: 2, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Items {
			listed = append(listed, item.ImportId)
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	if strings.Join(listed, ",") != strings.Join(requested, ",") {
		t.Errorf("listed %v, want %v", listed, requested)
	}
}
