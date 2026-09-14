package domain

import (
	"strings"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Identifiers are opaque and server-generated. A product id that a caller could
// guess, or that carried a vendor's own SKU, would let one tenant's catalogue
// be enumerated from another's.
func TestParseProductIdAcceptsOnlyTheOpaqueGrammar(t *testing.T) {
	t.Parallel()
	valid := "prd_2m9q4x7k3b8vn5htgpr61z"
	id, err := ParseProductId(valid)
	if err != nil {
		t.Fatalf("a well-formed id parses: %v", err)
	}
	if id.String() != valid || id.IsZero() {
		t.Fatalf("round trip: got %q", id.String())
	}

	for name, raw := range map[string]string{
		"empty":           "",
		"blank":           "   ",
		"wrong prefix":    "sku_2m9q4x7k3b8vn5htgpr61z",
		"no prefix":       "2m9q4x7k3b8vn5htgpr61z",
		"too short":       "prd_2m9q4x7k3b8vn5htgpr6",
		"too long":        "prd_2m9q4x7k3b8vn5htgpr61zz",
		"ambiguous glyph": "prd_2m9q4x7k3b8vn5htgpr6li",
		"uppercase":       "prd_2M9Q4X7K3B8VN5HTGPR61Z",
		"a vendor sku":    "prd_ACME-WIDGET-001",
	} {
		if _, err := ParseProductId(raw); err == nil {
			t.Errorf("%s (%q) must not parse", name, raw)
		}
	}
}

// A SKU is the vendor's identifier, not ours. It is carried so a human can
// reconcile against a supplier, and it is deliberately NOT the product's
// identity: two tenants may legitimately stock the same vendor SKU.
func TestParseSkuIsTheVendorsIdentifierAndNotOurs(t *testing.T) {
	t.Parallel()
	sku, err := ParseSku("  ACME-WIDGET-001  ")
	if err != nil {
		t.Fatal(err)
	}
	if sku.String() != "ACME-WIDGET-001" {
		t.Fatalf("a SKU is trimmed but otherwise preserved: got %q", sku.String())
	}

	for name, raw := range map[string]string{
		"empty":    "",
		"blank":    "  ",
		"newline":  "ACME\nWIDGET",
		"nul byte": "ACME\x00WIDGET",
		"too long": strings.Repeat("A", MaxSkuLength+1),
	} {
		if _, err := ParseSku(raw); err == nil {
			t.Errorf("%s must not parse", name)
		}
	}
}

// Vendors, categories and warehouses are reference values, not aggregates this
// context owns. They are held by reference so a catalogue import cannot
// silently create a vendor, and so this context never becomes the authority
// for a fact another context states (P-01).
func TestReferenceValuesAreHeldByReferenceOnly(t *testing.T) {
	t.Parallel()
	for name, fn := range map[string]func(string) (ReferenceRef, error){
		"vendor":    ParseVendorRef,
		"category":  ParseCategoryRef,
		"warehouse": ParseWarehouseRef,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ref, err := fn("acme-supplies")
			if err != nil {
				t.Fatal(err)
			}
			if ref.String() != "acme-supplies" || ref.IsZero() {
				t.Fatalf("round trip: got %q", ref.String())
			}
			for _, bad := range []string{"", "   ", "Acme Supplies", "acme/supplies", strings.Repeat("a", MaxReferenceLength+1)} {
				if _, err := fn(bad); err == nil {
					t.Errorf("%q must not parse as a %s reference", bad, name)
				}
			}
		})
	}
}

// Inventory is a quantity at one warehouse. Negative stock is not a smaller
// number, it is a different fact that this domain refuses to record.
func TestInventoryLevelRefusesNegativeStock(t *testing.T) {
	t.Parallel()
	warehouse, err := ParseWarehouseRef("ist-01")
	if err != nil {
		t.Fatal(err)
	}
	level, err := NewInventoryLevel(warehouse, 12)
	if err != nil {
		t.Fatal(err)
	}
	if level.OnHand() != 12 || !level.Warehouse().Equal(warehouse) {
		t.Fatalf("round trip: %+v", level)
	}
	if _, err := NewInventoryLevel(warehouse, -1); err == nil {
		t.Fatal("negative stock must be refused")
	}
	if _, err := NewInventoryLevel(ReferenceRef{}, 1); err == nil {
		t.Fatal("stock must name a warehouse")
	}
	if _, err := NewInventoryLevel(warehouse, MaxOnHand+1); err == nil {
		t.Fatal("an implausible quantity is a data error, not a very large number")
	}
}

// An object reference names an upload this context did not receive directly.
// A caller never names an S3 key, so the reference is opaque here too.
func TestObjectRefIsOpaqueAndHashBound(t *testing.T) {
	t.Parallel()
	hash := sk.ContentHashOf([]byte("catalogue rows"))
	ref, err := NewObjectRef("obj_2m9q4x7k3b8vn5htgpr61z", hash)
	if err != nil {
		t.Fatal(err)
	}
	if ref.Hash() != hash || ref.IsZero() {
		t.Fatal("an object reference carries the hash it was accepted under")
	}
	if _, err := NewObjectRef("s3://bucket/key", hash); err == nil {
		t.Fatal("a storage key is not an object reference")
	}
	if _, err := NewObjectRef("obj_2m9q4x7k3b8vn5htgpr61z", sk.ContentHash{}); err == nil {
		t.Fatal("an object reference without a hash cannot be verified later")
	}
}
