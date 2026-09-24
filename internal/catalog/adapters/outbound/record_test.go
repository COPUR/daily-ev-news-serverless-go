package outbound_test

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// Regenerate the golden files with:
//
//	go test ./internal/catalog/adapters/outbound/ -run TestGolden -update
//
// A golden change without a schema-version change is a defect: the stored
// shape is a contract with everything that has already been written.
var update = flag.Bool("update", false, "rewrite the golden files")

var goldenAt = time.Date(2026, 9, 12, 8, 0, 0, 0, time.UTC)

func mustProduct(t *testing.T, raw, category string, importId domain.ImportId, chunk uint32) domain.CatalogProduct {
	t.Helper()
	sku, err := domain.ParseSku(raw)
	if err != nil {
		t.Fatal(err)
	}
	name, err := domain.ParseName("Wallbox " + raw)
	if err != nil {
		t.Fatal(err)
	}
	vendor, err := domain.ParseReference("Acme Charging")
	if err != nil {
		t.Fatal(err)
	}
	cat, err := domain.ParseReference(category)
	if err != nil {
		t.Fatal(err)
	}
	warehouse, err := domain.ParseReference("Rotterdam")
	if err != nil {
		t.Fatal(err)
	}
	p, err := domain.NewProduct(sku, name, vendor, cat, warehouse, 10, importId, chunk)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// buildActivated produces a deterministic, activated two-chunk import and the
// catalogue that activated it, in the given scope.
func buildActivated(t *testing.T, scope sk.DataScope) (*domain.CatalogImport, *domain.Catalog) {
	t.Helper()
	id := mustImportId(t)
	d1, d2 := sk.ContentHashOf(chunkBytesOf(0, 1)), sk.ContentHashOf(chunkBytesOf(0, 2))
	source := domain.SourceDigestOf([]domain.ChunkDigest{{Number: 1, Digest: d1}, {Number: 2, Digest: d2}})
	vendor, err := domain.ParseReference("Acme Charging")
	if err != nil {
		t.Fatal(err)
	}
	imp, _, err := domain.RequestImport(scope, id, source, vendor, 2, "operator-7", goldenAt)
	if err != nil {
		t.Fatalf("RequestImport: %v", err)
	}
	at := goldenAt.Add(time.Minute)
	if _, err := imp.ReadChunk(1, []domain.CatalogProduct{
		mustProduct(t, "EV-2", "Chargers", id, 1), mustProduct(t, "EV-1", "Chargers", id, 1),
	}, d1, at); err != nil {
		t.Fatalf("ReadChunk 1: %v", err)
	}
	at = at.Add(time.Minute)
	if _, err := imp.ReadChunk(2, []domain.CatalogProduct{mustProduct(t, "EV-3", "Home chargers", id, 2)}, d2, at); err != nil {
		t.Fatalf("ReadChunk 2: %v", err)
	}
	at = at.Add(time.Minute)
	if _, err := imp.MarkValidated(at); err != nil {
		t.Fatalf("MarkValidated: %v", err)
	}
	catalog, err := domain.NewCatalog(scope, goldenAt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Activate(imp, "operator-7", at.Add(time.Minute)); err != nil {
		t.Fatalf("Activate: %v", err)
	}
	return imp, catalog
}

func TestGoldenImportItems(t *testing.T) {
	p := tenanttest.Paired(t)
	imp, _ := buildActivated(t, p.A.Scope)
	items, err := outbound.ToImportItems(p.A.Scope, imp)
	if err != nil {
		t.Fatalf("ToImportItems: %v", err)
	}
	assertGolden(t, "import_items.golden.json", items)
}

func TestGoldenSourceItem(t *testing.T) {
	p := tenanttest.Paired(t)
	imp, _ := buildActivated(t, p.A.Scope)
	item, err := outbound.ToSourceItem(p.A.Scope, imp)
	if err != nil {
		t.Fatalf("ToSourceItem: %v", err)
	}
	assertGolden(t, "source_item.golden.json", item)
}

func TestGoldenCatalogItems(t *testing.T) {
	p := tenanttest.Paired(t)
	_, catalog := buildActivated(t, p.A.Scope)
	items, err := outbound.ToCatalogItems(p.A.Scope, catalog)
	if err != nil {
		t.Fatalf("ToCatalogItems: %v", err)
	}
	assertGolden(t, "catalog_items.golden.json", items)
}

// No item is written without its inventory attribute, and each names its own
// base key, whatever the item.
func TestEveryItemCarriesItsInventoryEntry(t *testing.T) {
	p := tenanttest.Paired(t)
	imp, catalog := buildActivated(t, p.A.Scope)
	items, err := outbound.ToImportItems(p.A.Scope, imp)
	if err != nil {
		t.Fatal(err)
	}
	source, err := outbound.ToSourceItem(p.A.Scope, imp)
	if err != nil {
		t.Fatal(err)
	}
	catalogItems, err := outbound.ToCatalogItems(p.A.Scope, catalog)
	if err != nil {
		t.Fatal(err)
	}
	all := append(append(items, source), catalogItems...)
	if len(all) != 1+2+3+1+1+1 {
		t.Fatalf("%d items; want META, two chunks, three products, a claim, a catalogue META and one activation", len(all))
	}
	for _, it := range all {
		wantPK := "TENANT#" + tenanttest.TenantARaw + "#INVENTORY#000"
		if it.InvPK != wantPK {
			t.Errorf("%s/%s: inventory partition %q, want %q", it.PK, it.SK, it.InvPK, wantPK)
		}
		suffix := "#" + it.PK + "#" + it.SK
		if len(it.InvSK) < len(suffix) || it.InvSK[len(it.InvSK)-len(suffix):] != suffix {
			t.Errorf("%s/%s: inventory sort key %q does not name its base key", it.PK, it.SK, it.InvSK)
		}
	}
}

// A platform scope, or another tenant's, renders no item.
func TestTenantIsolationItemsRefuseAForeignScope(t *testing.T) {
	p := tenanttest.Paired(t)
	imp, catalog := buildActivated(t, p.A.Scope)
	for _, scope := range []sk.DataScope{p.Platform.Scope, {}} {
		if _, err := outbound.ToImportItems(scope, imp); err == nil {
			t.Errorf("import items rendered under %v", scope)
		}
		if _, err := outbound.ToSourceItem(scope, imp); err == nil {
			t.Errorf("a source claim rendered under %v", scope)
		}
		if _, err := outbound.ToCatalogItems(scope, catalog); err == nil {
			t.Errorf("catalogue items rendered under %v", scope)
		}
	}
}

func assertGolden(t *testing.T, name string, value any) {
	t.Helper()
	got, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	got = append(got, '\n')
	path := filepath.Join("testdata", name)

	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatalf("creating testdata: %v", err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatalf("writing golden: %v", err)
		}
		t.Logf("rewrote %s", path)
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading golden (run with -update to create it): %v", err)
	}
	if string(got) != string(want) {
		t.Errorf("stored shape changed.\n--- want ---\n%s\n--- got ---\n%s", want, got)
	}
}
