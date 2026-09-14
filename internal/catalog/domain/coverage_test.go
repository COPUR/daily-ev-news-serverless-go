package domain

import (
	"errors"
	"strings"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// A typed refusal reads as its code and its detail, and errors.Is matches on
// the code alone so the prose can change without breaking a caller.
func TestErrorCarriesItsCodeAndMatchesOnIt(t *testing.T) {
	t.Parallel()
	err := newError(CodeInvalidSku, "a SKU is at most %d characters", 5)
	if got := err.Error(); !strings.Contains(got, string(CodeInvalidSku)) || !strings.Contains(got, "at most 5") {
		t.Fatalf("message: %q", got)
	}
	if !errors.Is(err, ErrInvalidSku) {
		t.Fatal("errors.Is matches on the code")
	}
	if errors.Is(err, ErrInvalidPrice) {
		t.Fatal("a different code does not match")
	}
	if errors.Is(err, errors.New("catalog_invalid_sku")) {
		t.Fatal("a plain error with the same text is not the same error")
	}
}

// Every fact carries enough to place it: which aggregate, which instance,
// which version and when.
func TestEventCarriesItsFullAddress(t *testing.T) {
	t.Parallel()
	product := newProduct(t, scopeA(t))
	event := productEvent(EventProductChanged, product, fixtureNow)

	if event.AggregateType() != AggregateProduct {
		t.Fatalf("aggregate type: %q", event.AggregateType())
	}
	if event.AggregateId() != product.Id().String() {
		t.Fatalf("aggregate id: %q", event.AggregateId())
	}
	if event.AggregateVersion() != product.Version() {
		t.Fatalf("version: %d", event.AggregateVersion())
	}
	if !event.OccurredAt().Equal(fixtureNow) {
		t.Fatalf("occurred at: %v", event.OccurredAt())
	}
	if !event.Scope().Equal(product.Scope()) {
		t.Fatal("a fact carries the scope that produced it")
	}
}

// The product's read surface answers about the draft it was minted from.
func TestProductExposesWhatItWasMintedFrom(t *testing.T) {
	t.Parallel()
	product := newProduct(t, scopeA(t))
	source := draft(t)

	if product.Name().String() != source.Name.String() {
		t.Fatalf("name: %q", product.Name())
	}
	if !product.Vendor().Equal(source.Vendor) {
		t.Fatalf("vendor: %q", product.Vendor())
	}
	if product.Sku().IsZero() {
		t.Fatal("a minted product carries a SKU")
	}
	if len(product.Inventory()) != 0 {
		t.Fatal("a new product is stocked nowhere")
	}

	// Inventory is returned as a copy: a caller that mutates what it got back
	// must not be able to change the aggregate.
	ist, err := ParseWarehouseRef("ist-01")
	if err != nil {
		t.Fatal(err)
	}
	level, err := NewInventoryLevel(ist, 5)
	if err != nil {
		t.Fatal(err)
	}
	stocked, _, err := product.SetInventory([]InventoryLevel{level}, 1, fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	handed := stocked.Inventory()
	handed[0] = InventoryLevel{}
	if got, ok := stocked.OnHandAt(ist); !ok || got != 5 {
		t.Fatal("the aggregate's own stock is unaffected by what a caller does with the copy")
	}
	if _, ok := stocked.OnHandAt(mustWarehouse(t, "nowhere-9")); ok {
		t.Fatal("a warehouse the product is not stocked in reports absent, not zero")
	}
}

func mustWarehouse(t *testing.T, raw string) ReferenceRef {
	t.Helper()
	ref, err := ParseWarehouseRef(raw)
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

// The refusal branches that the happy-path tests do not reach. Each one is a
// way a caller could otherwise record something untrue.
func TestProductRefusalBranches(t *testing.T) {
	t.Parallel()
	product := newProduct(t, scopeA(t))
	reason := reasonOf(t, "because")
	ist := mustWarehouse(t, "ist-01")
	level, err := NewInventoryLevel(ist, 1)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("stale version on every governed command", func(t *testing.T) {
		t.Parallel()
		if _, _, err := product.SetInventory([]InventoryLevel{level}, 99, fixtureNow); !errors.Is(err, ErrVersionConflict) {
			t.Errorf("set inventory: %v", err)
		}
		if _, _, err := product.Discontinue("sub-a-1042", reason, 99, fixtureNow); !errors.Is(err, ErrVersionConflict) {
			t.Errorf("discontinue: %v", err)
		}
		if _, _, err := product.RestoreCategory(runId(t), product.Category(), "sub-a-1042", reason, 99, fixtureNow); !errors.Is(err, ErrVersionConflict) {
			t.Errorf("restore: %v", err)
		}
	})

	t.Run("an unattributed or unexplained command", func(t *testing.T) {
		t.Parallel()
		if _, _, err := product.Discontinue("  ", reason, 1, fixtureNow); !errors.Is(err, ErrInvalidActor) {
			t.Errorf("discontinue without an actor: %v", err)
		}
		if _, _, err := product.Discontinue("sub-a-1042", Reason{}, 1, fixtureNow); !errors.Is(err, ErrInvalidReason) {
			t.Errorf("discontinue without a reason: %v", err)
		}
		if _, _, err := product.RestoreCategory(runId(t), product.Category(), "", reason, 1, fixtureNow); !errors.Is(err, ErrInvalidActor) {
			t.Errorf("restore without an actor: %v", err)
		}
		if _, _, err := product.RestoreCategory(runId(t), product.Category(), "sub-a-1042", Reason{}, 1, fixtureNow); !errors.Is(err, ErrInvalidReason) {
			t.Errorf("restore without a reason: %v", err)
		}
	})

	t.Run("malformed inventory", func(t *testing.T) {
		t.Parallel()
		if _, _, err := product.SetInventory([]InventoryLevel{{}}, 1, fixtureNow); !errors.Is(err, ErrInvalidInventory) {
			t.Errorf("a zero level: %v", err)
		}
		tooMany := make([]InventoryLevel, MaxInventoryLevels+1)
		if _, _, err := product.SetInventory(tooMany, 1, fixtureNow); !errors.Is(err, ErrInvalidInventory) {
			t.Errorf("too many warehouses: %v", err)
		}
	})

	t.Run("a reclassification with no target", func(t *testing.T) {
		t.Parallel()
		if _, _, err := product.Reclassify(ReferenceRef{}, "sub-a-1042", reason, 1, fixtureNow); !errors.Is(err, ErrInvalidReference) {
			t.Errorf("no target category: %v", err)
		}
	})

	t.Run("attributing a run to a product that has not moved", func(t *testing.T) {
		t.Parallel()
		if _, err := product.AttributeToRun(runId(t)); !errors.Is(err, ErrInvalidMigration) {
			t.Errorf("nothing to attribute: %v", err)
		}
		moved, _, err := product.Reclassify(mustCategory(t, "cables"), "sub-a-1042", reason, 1, fixtureNow)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := moved.AttributeToRun(MigrationRunId{}); !errors.Is(err, ErrInvalidMigration) {
			t.Errorf("an attribution names its run: %v", err)
		}
	})

	t.Run("a discontinued product refuses stock and price changes", func(t *testing.T) {
		t.Parallel()
		gone, _, err := product.Discontinue("sub-a-1042", reason, 1, fixtureNow)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := gone.SetInventory([]InventoryLevel{level}, 2, fixtureNow); !errors.Is(err, ErrInvalidTransition) {
			t.Errorf("restocking a withdrawn line: %v", err)
		}
		cheaper, err := sk.ParseMoneyDecimal("1.00", "EUR")
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := gone.Reprice(cheaper, 2, fixtureNow); !errors.Is(err, ErrInvalidTransition) {
			t.Errorf("repricing a withdrawn line: %v", err)
		}
	})

	t.Run("a price with no currency", func(t *testing.T) {
		t.Parallel()
		if _, _, err := product.Reprice(sk.Money{}, 1, fixtureNow); !errors.Is(err, ErrInvalidPrice) {
			t.Errorf("an unset price: %v", err)
		}
	})
}

func mustCategory(t *testing.T, raw string) ReferenceRef {
	t.Helper()
	ref, err := ParseCategoryRef(raw)
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

// Both run aggregates expose their identity and refuse a foreign scope, which
// is what a repository relies on when it checks a row it just read.
func TestTenantIsolationRunAggregatesRefuseAForeignScope(t *testing.T) {
	t.Parallel()
	imported, _, err := AcceptImport(scopeA(t), importId(t), objectRef(t, "rows"), "sub-a-1042", fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	if imported.Id().String() != importId(t).String() || imported.Actor() != "sub-a-1042" {
		t.Fatalf("import identity: %+v", imported)
	}
	if imported.Object().IsZero() {
		t.Fatal("an import names its object")
	}
	if err := imported.AssertScope(scopeB(t)); err == nil {
		t.Fatal("an import refuses another tenant's scope")
	}
	if err := imported.AssertScope(sk.DataScope{}); err == nil {
		t.Fatal("an import refuses the unset scope")
	}
	if err := imported.AssertScope(scopeA(t)); err != nil {
		t.Fatalf("its own scope is accepted: %v", err)
	}

	run, _, err := ApplyReclassification(scopeA(t), runId(t), mustCategory(t, "chargers"), mustCategory(t, "cables"),
		[]ProductId{productId(t)}, "sub-a-1042", reasonOf(t, "why"), fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	if !run.Scope().Equal(scopeA(t)) || run.Id().String() != runId(t).String() {
		t.Fatalf("run identity: %+v", run)
	}
	if run.Reason().String() != "why" {
		t.Fatalf("reason: %q", run.Reason())
	}
	if err := run.AssertScope(scopeB(t)); err == nil {
		t.Fatal("a run refuses another tenant's scope")
	}
	if err := run.AssertScope(sk.DataScope{}); err == nil {
		t.Fatal("a run refuses the unset scope")
	}
	if err := run.AssertScope(scopeA(t)); err != nil {
		t.Fatalf("its own scope is accepted: %v", err)
	}

	// A caller that mutates the product list it was handed must not change the
	// run's own record of what it touched.
	handed := run.Products()
	handed[0] = ProductId{}
	if run.Products()[0].IsZero() {
		t.Fatal("the run's evidence is its own")
	}
}

// The run refusal branches the happy path does not reach.
func TestRunRefusalBranches(t *testing.T) {
	t.Parallel()
	reason := reasonOf(t, "because")
	ref := objectRef(t, "rows")

	t.Run("import version and shape", func(t *testing.T) {
		t.Parallel()
		run, _, err := AcceptImport(scopeA(t), importId(t), ref, "sub-a-1042", fixtureNow)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := run.Apply(ref.Hash(), 1, 99, fixtureNow); !errors.Is(err, ErrVersionConflict) {
			t.Errorf("stale apply: %v", err)
		}
		if _, _, err := run.Reject(reason, 99, fixtureNow); !errors.Is(err, ErrVersionConflict) {
			t.Errorf("stale reject: %v", err)
		}
		if _, _, err := run.Reject(Reason{}, 1, fixtureNow); !errors.Is(err, ErrInvalidReason) {
			t.Errorf("a rejection says why: %v", err)
		}
		if _, _, err := run.Apply(ref.Hash(), -1, 1, fixtureNow); !errors.Is(err, ErrInvalidImport) {
			t.Errorf("a negative count: %v", err)
		}
		applied, _, err := run.Apply(ref.Hash(), 3, 1, fixtureNow)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := applied.Reject(reason, 2, fixtureNow); !errors.Is(err, ErrInvalidTransition) {
			t.Errorf("an applied import cannot be rejected: %v", err)
		}
	})

	t.Run("migration shape", func(t *testing.T) {
		t.Parallel()
		from, to := mustCategory(t, "chargers"), mustCategory(t, "cables")
		if _, _, err := ApplyReclassification(sk.DataScope{}, runId(t), from, to, []ProductId{productId(t)}, "sub-a-1042", reason, fixtureNow); !errors.Is(err, ErrInvalidMigration) {
			t.Errorf("no scope: %v", err)
		}
		if _, _, err := ApplyReclassification(scopeA(t), MigrationRunId{}, from, to, []ProductId{productId(t)}, "sub-a-1042", reason, fixtureNow); !errors.Is(err, ErrInvalidId) {
			t.Errorf("no identity: %v", err)
		}
		if _, _, err := ApplyReclassification(scopeA(t), runId(t), ReferenceRef{}, to, []ProductId{productId(t)}, "sub-a-1042", reason, fixtureNow); !errors.Is(err, ErrInvalidReference) {
			t.Errorf("no source category: %v", err)
		}
		if _, _, err := ApplyReclassification(scopeA(t), runId(t), from, to, []ProductId{productId(t)}, "sub-a-1042", Reason{}, fixtureNow); !errors.Is(err, ErrInvalidReason) {
			t.Errorf("no reason: %v", err)
		}
		if _, _, err := ApplyReclassification(scopeA(t), runId(t), from, to, []ProductId{{}}, "sub-a-1042", reason, fixtureNow); !errors.Is(err, ErrInvalidId) {
			t.Errorf("a zero product id: %v", err)
		}
		tooMany := make([]ProductId, MaxProductsPerRun+1)
		for i := range tooMany {
			tooMany[i] = productId(t)
		}
		if _, _, err := ApplyReclassification(scopeA(t), runId(t), from, to, tooMany, "sub-a-1042", reason, fixtureNow); !errors.Is(err, ErrInvalidMigration) {
			t.Errorf("too many products: %v", err)
		}
	})

	t.Run("rollback attribution", func(t *testing.T) {
		t.Parallel()
		run, _, err := ApplyReclassification(scopeA(t), runId(t), mustCategory(t, "chargers"), mustCategory(t, "cables"),
			[]ProductId{productId(t)}, "sub-a-1042", reason, fixtureNow)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := run.RollBack("   ", reason, 1, fixtureNow); !errors.Is(err, ErrInvalidActor) {
			t.Errorf("a rollback is attributed: %v", err)
		}
		if _, _, err := run.RollBack("sub-a-1042", Reason{}, 1, fixtureNow); !errors.Is(err, ErrInvalidReason) {
			t.Errorf("a rollback says why: %v", err)
		}
	})
}

// The state tables are the specification, so they are asserted directly rather
// than only through the methods that consult them.
func TestStateTablesAllowOnlyTheNamedTransitions(t *testing.T) {
	t.Parallel()
	if len(AllProductStates()) != 2 {
		t.Fatalf("product states: %v", AllProductStates())
	}
	if !StateActive.canMoveTo(StateDiscontinued) {
		t.Error("active may be discontinued")
	}
	for _, state := range AllProductStates() {
		if state.canMoveTo(state) {
			t.Errorf("%s must have no self-transition", state)
		}
	}
	if StateDiscontinued.canMoveTo(StateActive) {
		t.Error("discontinued is terminal")
	}
	if !ImportAccepted.canMoveTo(ImportApplied) || !ImportAccepted.canMoveTo(ImportRejected) {
		t.Error("an accepted import may be applied or rejected")
	}
	if ImportApplied.canMoveTo(ImportRejected) || ImportRejected.canMoveTo(ImportApplied) {
		t.Error("a finished import is terminal")
	}
	if !MigrationApplied.canMoveTo(MigrationRolledBack) || MigrationRolledBack.canMoveTo(MigrationApplied) {
		t.Error("a rollback is one-way")
	}
}
