package domain

import (
	"errors"
	"testing"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	tt "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

var fixtureNow = time.Date(2026, 9, 14, 9, 0, 0, 0, time.UTC)

func scopeA(t *testing.T) sk.DataScope { t.Helper(); return sk.TenantScope(tt.TenantA()) }
func scopeB(t *testing.T) sk.DataScope { t.Helper(); return sk.TenantScope(tt.TenantB()) }

func draft(t *testing.T) ProductDraft {
	t.Helper()
	sku, err := ParseSku("ACME-WIDGET-001")
	if err != nil {
		t.Fatal(err)
	}
	name, err := ParseName("Acme Widget")
	if err != nil {
		t.Fatal(err)
	}
	vendor, err := ParseVendorRef("acme-supplies")
	if err != nil {
		t.Fatal(err)
	}
	category, err := ParseCategoryRef("chargers")
	if err != nil {
		t.Fatal(err)
	}
	price, err := sk.ParseMoneyDecimal("19.99", "EUR")
	if err != nil {
		t.Fatal(err)
	}
	return ProductDraft{Sku: sku, Name: name, Vendor: vendor, Category: category, Price: price}
}

func productId(t *testing.T) ProductId {
	t.Helper()
	id, err := ParseProductId("prd_2m9q4x7k3b8vn5htgpr61z")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func newProduct(t *testing.T, scope sk.DataScope) *Product {
	t.Helper()
	product, _, err := NewProduct(scope, productId(t), draft(t), fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	return product
}

// A product is minted inside a scope. There is no constructor that accepts a
// scope from a caller after the fact, so a product belonging to one tenant
// cannot be re-pointed at another.
func TestNewProductIsMintedInsideItsScope(t *testing.T) {
	t.Parallel()
	scope := scopeA(t)
	product, events, err := NewProduct(scope, productId(t), draft(t), fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	if !product.Scope().Equal(scope) {
		t.Fatal("a product carries the scope it was minted in")
	}
	if product.Version() != 1 {
		t.Fatalf("a new product is at version 1, got %d", product.Version())
	}
	if product.State() != StateActive {
		t.Fatalf("a new product is active, got %q", product.State())
	}
	if len(events) != 1 || events[0].EventName() != EventProductCreated {
		t.Fatalf("creation announces itself: %+v", events)
	}
	if !events[0].Scope().Equal(scope) || events[0].AggregateVersion() != 1 {
		t.Fatal("the fact carries the scope and version it was produced at")
	}
}

// Two tenants may hold the same product id, the same SKU and the same vendor.
// Only the scope separates them, which is exactly what the pooled model has to
// survive.
func TestTenantIsolationTwoTenantsHoldIdenticalProducts(t *testing.T) {
	t.Parallel()
	a := newProduct(t, scopeA(t))
	b := newProduct(t, scopeB(t))

	if !a.Id().Equal(b.Id()) || a.Sku().String() != b.Sku().String() {
		t.Fatal("the fixtures must be identical in everything but scope")
	}
	if a.Scope().Equal(b.Scope()) {
		t.Fatal("the scopes must differ")
	}
	if err := a.AssertScope(scopeB(t)); err == nil {
		t.Fatal("tenant A's product must refuse tenant B's scope")
	}
	if err := a.AssertScope(scopeA(t)); err != nil {
		t.Fatalf("its own scope is accepted: %v", err)
	}
	if err := a.AssertScope(sk.PlatformScope()); err == nil {
		t.Fatal("a tenant product is not platform-owned")
	}
	if err := a.AssertScope(sk.DataScope{}); err == nil {
		t.Fatal("the unset scope matches nothing")
	}
}

// Reclassification is version-checked, actor-bound and evidence-producing. It
// records what the category was, because a rollback that cannot say what to
// restore is not a rollback.
func TestReclassifyIsVersionCheckedAndKeepsRollbackEvidence(t *testing.T) {
	t.Parallel()
	product := newProduct(t, scopeA(t))
	target, err := ParseCategoryRef("cables")
	if err != nil {
		t.Fatal(err)
	}
	reason, err := ParseReason("supplier reclassified the line")
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := product.Reclassify(target, "sub-a-1042", reason, 99, fixtureNow); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("a stale expected version is refused: %v", err)
	}
	if _, _, err := product.Reclassify(target, "  ", reason, 1, fixtureNow); !errors.Is(err, ErrInvalidActor) {
		t.Fatalf("an unattributed reclassification is refused: %v", err)
	}
	if _, _, err := product.Reclassify(target, "sub-a-1042", Reason{}, 1, fixtureNow); !errors.Is(err, ErrInvalidReason) {
		t.Fatalf("a reclassification without a reason is refused: %v", err)
	}

	was := product.Category()
	moved, events, err := product.Reclassify(target, "sub-a-1042", reason, 1, fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	if !moved.Category().Equal(target) || moved.Version() != 2 {
		t.Fatalf("the move applied: category %q version %d", moved.Category(), moved.Version())
	}
	if !product.Category().Equal(was) || product.Version() != 1 {
		t.Fatal("the original value is unchanged: these aggregates are copy-on-write")
	}
	if len(events) != 1 || events[0].EventName() != EventProductReclassified {
		t.Fatalf("events: %+v", events)
	}
	evidence, ok := moved.LastReclassification()
	if !ok {
		t.Fatal("a reclassified product carries its rollback evidence")
	}
	if !evidence.From.Equal(was) || !evidence.To.Equal(target) {
		t.Fatalf("evidence names both ends: %+v", evidence)
	}
	if evidence.Actor != "sub-a-1042" || evidence.Reason.String() != reason.String() {
		t.Fatalf("evidence is actor-bound and carries the reason: %+v", evidence)
	}

	// Reclassifying to the category it already has is refused rather than
	// absorbed: a no-op that reports success hides a caller's mistake and
	// produces rollback evidence that would restore nothing.
	if _, _, err := moved.Reclassify(target, "sub-a-1042", reason, 2, fixtureNow); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("a self-reclassification is refused: %v", err)
	}
}

// Inventory lives inside the aggregate, so a stock change and the product it
// counts commit together.
func TestInventoryIsHeldInsideTheAggregate(t *testing.T) {
	t.Parallel()
	product := newProduct(t, scopeA(t))
	ist, err := ParseWarehouseRef("ist-01")
	if err != nil {
		t.Fatal(err)
	}
	ank, err := ParseWarehouseRef("ank-02")
	if err != nil {
		t.Fatal(err)
	}
	first, err := NewInventoryLevel(ist, 10)
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewInventoryLevel(ank, 4)
	if err != nil {
		t.Fatal(err)
	}

	stocked, _, err := product.SetInventory([]InventoryLevel{first, second}, 1, fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	if stocked.TotalOnHand() != 14 {
		t.Fatalf("total on hand: got %d", stocked.TotalOnHand())
	}
	if got, ok := stocked.OnHandAt(ist); !ok || got != 10 {
		t.Fatalf("per-warehouse lookup: got %d ok=%v", got, ok)
	}
	if _, ok := stocked.OnHandAt(ReferenceRef{}); ok {
		t.Fatal("an unset warehouse holds nothing")
	}
	if product.TotalOnHand() != 0 {
		t.Fatal("the original is unchanged")
	}

	// The same warehouse twice is a broken import, not a sum.
	duplicate, err := NewInventoryLevel(ist, 3)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := product.SetInventory([]InventoryLevel{first, duplicate}, 1, fixtureNow); !errors.Is(err, ErrInvalidInventory) {
		t.Fatalf("a repeated warehouse is refused: %v", err)
	}
}

// Discontinuing is a lifecycle change, and a discontinued product refuses the
// changes that only make sense for something still sold.
func TestDiscontinuedProductRefusesFurtherChange(t *testing.T) {
	t.Parallel()
	product := newProduct(t, scopeA(t))
	reason, err := ParseReason("line withdrawn")
	if err != nil {
		t.Fatal(err)
	}
	gone, events, err := product.Discontinue("sub-a-1042", reason, 1, fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	if gone.State() != StateDiscontinued || gone.Version() != 2 {
		t.Fatalf("state %q version %d", gone.State(), gone.Version())
	}
	if len(events) != 1 || events[0].EventName() != EventProductDiscontinued {
		t.Fatalf("events: %+v", events)
	}
	if _, _, err := gone.Discontinue("sub-a-1042", reason, 2, fixtureNow); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("discontinuing twice is refused: %v", err)
	}
	target, err := ParseCategoryRef("cables")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := gone.Reclassify(target, "sub-a-1042", reason, 2, fixtureNow); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("a discontinued product is not reclassified: %v", err)
	}
}

// Repricing carries money through the shared kernel's type, so a currency
// change cannot be smuggled in as a price change.
func TestRepriceRefusesACurrencyChange(t *testing.T) {
	t.Parallel()
	product := newProduct(t, scopeA(t))
	cheaper, err := sk.ParseMoneyDecimal("14.99", "EUR")
	if err != nil {
		t.Fatal(err)
	}
	repriced, events, err := product.Reprice(cheaper, 1, fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	if !repriced.Price().Equal(cheaper) || repriced.Version() != 2 {
		t.Fatalf("price %v version %d", repriced.Price(), repriced.Version())
	}
	if len(events) != 1 || events[0].EventName() != EventProductRepriced {
		t.Fatalf("events: %+v", events)
	}
	other, err := sk.ParseMoneyDecimal("14.99", "USD")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := product.Reprice(other, 1, fixtureNow); !errors.Is(err, ErrInvalidPrice) {
		t.Fatalf("a currency change is not a price change: %v", err)
	}
	negative, err := sk.NewMoneyMicro(-1, "EUR")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := product.Reprice(negative, 1, fixtureNow); !errors.Is(err, ErrInvalidPrice) {
		t.Fatalf("a negative price is refused: %v", err)
	}
}

// A draft missing any required field does not become a product.
func TestNewProductRefusesAnIncompleteDraft(t *testing.T) {
	t.Parallel()
	scope := scopeA(t)
	id := productId(t)
	full := draft(t)

	cases := map[string]func(ProductDraft) ProductDraft{
		"no sku":      func(d ProductDraft) ProductDraft { d.Sku = Sku{}; return d },
		"no name":     func(d ProductDraft) ProductDraft { d.Name = Name{}; return d },
		"no vendor":   func(d ProductDraft) ProductDraft { d.Vendor = ReferenceRef{}; return d },
		"no category": func(d ProductDraft) ProductDraft { d.Category = ReferenceRef{}; return d },
		"no price":    func(d ProductDraft) ProductDraft { d.Price = sk.Money{}; return d },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, _, err := NewProduct(scope, id, mutate(full), fixtureNow); err == nil {
				t.Fatal("an incomplete draft must not become a product")
			}
		})
	}
	if _, _, err := NewProduct(sk.DataScope{}, id, full, fixtureNow); err == nil {
		t.Fatal("a product cannot be minted without a scope")
	}
	if _, _, err := NewProduct(scope, ProductId{}, full, fixtureNow); err == nil {
		t.Fatal("a product cannot be minted without an identity")
	}
}
