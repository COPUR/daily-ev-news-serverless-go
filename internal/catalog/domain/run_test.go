package domain

import (
	"errors"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

func objectRef(t *testing.T, body string) ObjectRef {
	t.Helper()
	ref, err := NewObjectRef("obj_2m9q4x7k3b8vn5htgpr61z", sk.ContentHashOf([]byte(body)))
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

func importId(t *testing.T) ImportId {
	t.Helper()
	id, err := ParseImportId("imp_7k3b8vn5htgpr61z2m9q4x")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func runId(t *testing.T) MigrationRunId {
	t.Helper()
	id, err := ParseMigrationRunId("mig_9r4t6v8x2z5b7d1f3h5j7k")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func reasonOf(t *testing.T, text string) Reason {
	t.Helper()
	reason, err := ParseReason(text)
	if err != nil {
		t.Fatal(err)
	}
	return reason
}

// An import is bound to the exact bytes it was accepted for. The hash travels
// with the object reference, so a file swapped after acceptance is caught when
// the worker reads it rather than silently imported.
func TestImportIsBoundToTheBytesItWasAcceptedFor(t *testing.T) {
	t.Parallel()
	scope := scopeA(t)
	ref := objectRef(t, "sku,name\nA-1,Widget\n")

	run, events, err := AcceptImport(scope, importId(t), ref, "sub-a-1042", fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	if !run.Scope().Equal(scope) || run.State() != ImportAccepted || run.Version() != 1 {
		t.Fatalf("accepted import: scope ok=%v state %q version %d", run.Scope().Equal(scope), run.State(), run.Version())
	}
	if len(events) != 1 || events[0].EventName() != EventImportAccepted {
		t.Fatalf("events: %+v", events)
	}

	// The worker proves it read the bytes the import was accepted for.
	applied, events, err := run.Apply(ref.Hash(), 7, 1, fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	if applied.State() != ImportApplied || applied.ProductsAffected() != 7 {
		t.Fatalf("applied: state %q affected %d", applied.State(), applied.ProductsAffected())
	}
	if len(events) != 1 || events[0].EventName() != EventImportApplied {
		t.Fatalf("events: %+v", events)
	}

	// Different bytes under the same reference is a swap, not an import.
	if _, _, err := run.Apply(sk.ContentHashOf([]byte("something else")), 7, 1, fixtureNow); !errors.Is(err, ErrHashMismatch) {
		t.Fatalf("a hash mismatch is refused: %v", err)
	}
	// Applying twice is refused: the state table has no self-transition, so a
	// redelivered command cannot double-count what it changed.
	if _, _, err := applied.Apply(ref.Hash(), 7, 2, fixtureNow); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("applying twice is refused: %v", err)
	}
}

// A rejected import changed nothing and says why.
func TestRejectedImportChangesNothing(t *testing.T) {
	t.Parallel()
	run, _, err := AcceptImport(scopeA(t), importId(t), objectRef(t, "rows"), "sub-a-1042", fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	rejected, events, err := run.Reject(reasonOf(t, "column 3 is not a price"), 1, fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	if rejected.State() != ImportRejected || rejected.ProductsAffected() != 0 {
		t.Fatalf("rejected: state %q affected %d", rejected.State(), rejected.ProductsAffected())
	}
	if rejected.RejectionReason().String() != "column 3 is not a price" {
		t.Fatalf("reason: %q", rejected.RejectionReason())
	}
	if len(events) != 1 || events[0].EventName() != EventImportRejected {
		t.Fatalf("events: %+v", events)
	}
	if _, _, err := rejected.Apply(objectRef(t, "rows").Hash(), 1, 2, fixtureNow); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("a rejected import cannot then be applied: %v", err)
	}
}

// An import refuses a malformed construction outright.
func TestAcceptImportRefusesAnIncompleteRequest(t *testing.T) {
	t.Parallel()
	ref := objectRef(t, "rows")
	if _, _, err := AcceptImport(sk.DataScope{}, importId(t), ref, "sub-a-1042", fixtureNow); err == nil {
		t.Fatal("an import is accepted inside a scope")
	}
	if _, _, err := AcceptImport(scopeA(t), ImportId{}, ref, "sub-a-1042", fixtureNow); err == nil {
		t.Fatal("an import needs an identity")
	}
	if _, _, err := AcceptImport(scopeA(t), importId(t), ObjectRef{}, "sub-a-1042", fixtureNow); err == nil {
		t.Fatal("an import names the object it will read")
	}
	if _, _, err := AcceptImport(scopeA(t), importId(t), ref, "   ", fixtureNow); !errors.Is(err, ErrInvalidActor) {
		t.Fatal("an import is attributed to the actor that requested it")
	}
}

// A reclassification run records every product it moved, which is what makes
// the rollback possible at all.
func TestMigrationRunCarriesTheEvidenceItsRollbackNeeds(t *testing.T) {
	t.Parallel()
	scope := scopeA(t)
	from, err := ParseCategoryRef("chargers")
	if err != nil {
		t.Fatal(err)
	}
	to, err := ParseCategoryRef("cables")
	if err != nil {
		t.Fatal(err)
	}
	reason := reasonOf(t, "supplier reclassified the line")

	run, events, err := ApplyReclassification(scope, runId(t), from, to, []ProductId{productId(t)}, "sub-a-1042", reason, fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	if run.State() != MigrationApplied || run.Version() != 1 {
		t.Fatalf("applied run: state %q version %d", run.State(), run.Version())
	}
	if len(run.Products()) != 1 || !run.Products()[0].Equal(productId(t)) {
		t.Fatalf("the run names what it touched: %+v", run.Products())
	}
	if !run.From().Equal(from) || !run.To().Equal(to) {
		t.Fatal("the run names both ends")
	}
	if run.Actor() != "sub-a-1042" {
		t.Fatalf("actor: %q", run.Actor())
	}
	if len(events) != 1 || events[0].EventName() != EventMigrationApplied {
		t.Fatalf("events: %+v", events)
	}

	rolled, events, err := run.RollBack("sub-a-1042", reasonOf(t, "wrong line"), 1, fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	if rolled.State() != MigrationRolledBack {
		t.Fatalf("state: %q", rolled.State())
	}
	if len(events) != 1 || events[0].EventName() != EventMigrationRolledBack {
		t.Fatalf("events: %+v", events)
	}
	if _, _, err := rolled.RollBack("sub-a-1042", reason, 2, fixtureNow); !errors.Is(err, ErrAlreadyRolledBack) {
		t.Fatalf("rolling back twice is refused: %v", err)
	}
	if _, _, err := run.RollBack("sub-a-1042", reason, 99, fixtureNow); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("a stale expected version is refused: %v", err)
	}
}

// A run that moved nothing is refused. An empty migration is almost always a
// filter that matched nothing, and recording it as a success hides that.
func TestApplyReclassificationRefusesAnEmptyOrSelfDirectedRun(t *testing.T) {
	t.Parallel()
	scope := scopeA(t)
	from, err := ParseCategoryRef("chargers")
	if err != nil {
		t.Fatal(err)
	}
	to, err := ParseCategoryRef("cables")
	if err != nil {
		t.Fatal(err)
	}
	reason := reasonOf(t, "why")

	if _, _, err := ApplyReclassification(scope, runId(t), from, to, nil, "sub-a-1042", reason, fixtureNow); !errors.Is(err, ErrInvalidMigration) {
		t.Fatalf("an empty run is refused: %v", err)
	}
	if _, _, err := ApplyReclassification(scope, runId(t), from, from, []ProductId{productId(t)}, "sub-a-1042", reason, fixtureNow); !errors.Is(err, ErrInvalidMigration) {
		t.Fatalf("a run from a category to itself is refused: %v", err)
	}
	if _, _, err := ApplyReclassification(scope, runId(t), from, to, []ProductId{productId(t), productId(t)}, "sub-a-1042", reason, fixtureNow); !errors.Is(err, ErrInvalidMigration) {
		t.Fatalf("the same product twice in one run is refused: %v", err)
	}
	if _, _, err := ApplyReclassification(scope, runId(t), from, to, []ProductId{productId(t)}, "", reason, fixtureNow); !errors.Is(err, ErrInvalidActor) {
		t.Fatalf("an unattributed run is refused: %v", err)
	}
}

// The rollback path end to end: a run stamps its products, and each product
// will only accept a restore that matches its own evidence.
func TestRollbackRestoresOnlyWhatTheRunActuallyChanged(t *testing.T) {
	t.Parallel()
	product := newProduct(t, scopeA(t))
	to, err := ParseCategoryRef("cables")
	if err != nil {
		t.Fatal(err)
	}
	reason := reasonOf(t, "supplier reclassified the line")

	moved, _, err := product.Reclassify(to, "sub-a-1042", reason, 1, fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	stamped, err := moved.AttributeToRun(runId(t))
	if err != nil {
		t.Fatal(err)
	}

	// A restore quoting another run is refused even with the right value.
	otherRun, err := ParseMigrationRunId("mig_1f3h5j7k9r4t6v8x2z5b7d")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := stamped.RestoreCategory(otherRun, product.Category(), "sub-a-1042", reason, 2, fixtureNow); !errors.Is(err, ErrNothingToRollBack) {
		t.Fatalf("another run's rollback must not touch this product: %v", err)
	}
	// A restore quoting the right run but the wrong original is refused.
	wrong, err := ParseCategoryRef("adapters")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := stamped.RestoreCategory(runId(t), wrong, "sub-a-1042", reason, 2, fixtureNow); !errors.Is(err, ErrInvalidMigration) {
		t.Fatalf("a mismatched original is refused: %v", err)
	}

	restored, _, err := stamped.RestoreCategory(runId(t), product.Category(), "sub-a-1042", reason, 2, fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	if !restored.Category().Equal(product.Category()) || restored.Version() != 3 {
		t.Fatalf("restored: category %q version %d", restored.Category(), restored.Version())
	}
	if _, ok := restored.LastReclassification(); ok {
		t.Fatal("a restored product has nothing left to roll back")
	}
	// And a product that was never reclassified refuses a restore outright.
	if _, _, err := product.RestoreCategory(runId(t), product.Category(), "sub-a-1042", reason, 1, fixtureNow); !errors.Is(err, ErrNothingToRollBack) {
		t.Fatalf("an untouched product refuses a rollback: %v", err)
	}
}
