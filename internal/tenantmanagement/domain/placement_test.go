package domain

import (
	"errors"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	tt "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func placementOf(t *testing.T) TenantPlacement {
	t.Helper()
	placement, err := PlaceTenant(scopeOf(t, tt.TenantA()), "cell-01", mustRegion(t, "eu-central-1"))
	if err != nil {
		t.Fatal(err)
	}
	return placement
}

func TestPlaceTenant(t *testing.T) {
	t.Parallel()
	placement := placementOf(t)
	if placement.Cell() != CellId("cell-01") {
		t.Fatalf("cell: got %q", placement.Cell())
	}
	if !placement.Region().Equal(mustRegion(t, "eu-central-1")) {
		t.Fatalf("region: got %q", placement.Region())
	}
	if placement.PlacementEpoch() != 1 {
		t.Fatalf("epoch: got %d", placement.PlacementEpoch())
	}
	if placement.State() != PlacementSettled {
		t.Fatalf("state: got %v", placement.State())
	}
	if !placement.IsSettled() {
		t.Fatal("a new placement is settled")
	}
	if !placement.Scope().Equal(placement.TenantScope()) {
		t.Fatal("both scope accessors must agree")
	}
	if !placement.Scope().Equal(scopeOf(t, tt.TenantA())) {
		t.Fatal("a placement carries its tenant's scope")
	}
}

// A move to nowhere, or to a region that does not parse, is refused before
// the placement leaves settled.
func TestBeginPlacementChangeRejectsIncompleteInput(t *testing.T) {
	t.Parallel()
	placement := placementOf(t)
	if _, err := placement.BeginPlacementChange("  ", mustRegion(t, "eu-west-1")); !errors.Is(err, ErrInvalidPlacement) {
		t.Fatalf("cell: want ErrInvalidPlacement, got %v", err)
	}
	if _, err := placement.BeginPlacementChange("cell-02", Region{}); !errors.Is(err, ErrInvalidRegion) {
		t.Fatalf("region: want ErrInvalidRegion, got %v", err)
	}
	if !placement.IsSettled() {
		t.Fatal("a refused change leaves the placement settled")
	}
}

func TestPlaceTenantRejectsIncompleteInput(t *testing.T) {
	t.Parallel()
	scope := scopeOf(t, tt.TenantA())
	if _, err := PlaceTenant(sk.DataScope{}, "cell-01", mustRegion(t, "eu-central-1")); !errors.Is(err, sk.ErrScopeMissing) {
		t.Fatalf("scope: want ErrInvalidScope, got %v", err)
	}
	if _, err := PlaceTenant(scope, "  ", mustRegion(t, "eu-central-1")); !errors.Is(err, ErrInvalidPlacement) {
		t.Fatalf("cell: want ErrInvalidPlacement, got %v", err)
	}
	if _, err := PlaceTenant(scope, "cell-01", Region{}); !errors.Is(err, ErrInvalidRegion) {
		t.Fatalf("region: want ErrInvalidRegion, got %v", err)
	}
}

// A placement change is fenced: the tenant stops being settled, waits for its
// own start-fence receipt, and only then migrates. Nothing serves from two
// cells at once, because the epoch advances on arrival and fences every
// context issued against the old cell.
func TestPlacementChangeIsFenced(t *testing.T) {
	t.Parallel()
	placement := placementOf(t)
	target := mustRegion(t, "eu-west-1")

	fencing, err := placement.BeginPlacementChange("cell-02", target)
	if err != nil {
		t.Fatal(err)
	}
	if fencing.State() != PlacementFencing || fencing.IsSettled() {
		t.Fatalf("state: got %v", fencing.State())
	}
	if fencing.Cell() != CellId("cell-01") {
		t.Fatal("the tenant is still served from the old cell while fencing")
	}
	targetCell, ok := fencing.TargetCell()
	if !ok || targetCell != CellId("cell-02") {
		t.Fatalf("target: got %q %v", targetCell, ok)
	}

	migrating, err := fencing.ApplyPlacementStartFence(mustReceipt(t, ReceiptPlacementStartFence, 1))
	if err != nil {
		t.Fatal(err)
	}
	if migrating.State() != PlacementMigrating {
		t.Fatalf("state: got %v", migrating.State())
	}
	if migrating.PlacementEpoch() != placement.PlacementEpoch() {
		t.Fatal("the epoch advances on arrival, not on departure")
	}

	settled, err := migrating.CompleteMigration()
	if err != nil {
		t.Fatal(err)
	}
	if settled.Cell() != CellId("cell-02") || !settled.Region().Equal(target) {
		t.Fatalf("arrival: cell %q region %q", settled.Cell(), settled.Region())
	}
	if settled.PlacementEpoch() != placement.PlacementEpoch()+1 {
		t.Fatalf("epoch: got %d", settled.PlacementEpoch())
	}
	if _, ok := settled.TargetCell(); ok {
		t.Fatal("a settled placement has no target")
	}
}

// Every illegal placement transition, enumerated.
func TestPlacementTransitionTable(t *testing.T) {
	t.Parallel()
	settled := placementOf(t)
	fencing, err := settled.BeginPlacementChange("cell-02", mustRegion(t, "eu-west-1"))
	if err != nil {
		t.Fatal(err)
	}
	migrating, err := fencing.ApplyPlacementStartFence(mustReceipt(t, ReceiptPlacementStartFence, 1))
	if err != nil {
		t.Fatal(err)
	}

	states := map[string]TenantPlacement{
		"settled":   settled,
		"fencing":   fencing,
		"migrating": migrating,
		"zero":      {},
	}
	transitions := map[string]func(TenantPlacement) (TenantPlacement, error){
		"begin": func(p TenantPlacement) (TenantPlacement, error) {
			return p.BeginPlacementChange("cell-03", mustRegion(t, "eu-west-1"))
		},
		"fence": func(p TenantPlacement) (TenantPlacement, error) {
			return p.ApplyPlacementStartFence(mustReceipt(t, ReceiptPlacementStartFence, 2))
		},
		"complete": func(p TenantPlacement) (TenantPlacement, error) { return p.CompleteMigration() },
	}
	legal := map[string]bool{"settled/begin": true, "fencing/fence": true, "migrating/complete": true}

	for stateName, state := range states {
		for transitionName, apply := range transitions {
			name := stateName + "/" + transitionName
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				_, err := apply(state)
				if legal[name] {
					if err != nil {
						t.Fatalf("must be legal, got %v", err)
					}
					return
				}
				if !errors.Is(err, ErrInvalidPlacementTransition) {
					t.Fatalf("want ErrInvalidPlacementTransition, got %v", err)
				}
			})
		}
	}
}

// The placement fence takes its own receipt kind and no other.
func TestPlacementFenceRequiresItsOwnReceiptKind(t *testing.T) {
	t.Parallel()
	fencing, err := placementOf(t).BeginPlacementChange("cell-02", mustRegion(t, "eu-west-1"))
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []ReceiptKind{ReceiptLifecycleStartFence, ReceiptSecurityNegative, ReceiptErasureStartFence, ReceiptErasureTerminalIntent} {
		if _, err := fencing.ApplyPlacementStartFence(mustReceipt(t, kind, 1)); !errors.Is(err, ErrReceiptKindMismatch) {
			t.Fatalf("%v: want ErrReceiptKindMismatch, got %v", kind, err)
		}
	}
	if _, err := fencing.ApplyPlacementStartFence(SecurityReceipt{}); !errors.Is(err, ErrInvalidReceipt) {
		t.Fatalf("want ErrInvalidReceipt, got %v", err)
	}
}

func TestPlacementStateString(t *testing.T) {
	t.Parallel()
	cases := map[PlacementState]string{
		PlacementSettled:   "settled",
		PlacementFencing:   "fencing",
		PlacementMigrating: "migrating",
		PlacementState(0):  "unknown",
		PlacementState(99): "unknown",
	}
	for state, want := range cases {
		if got := state.String(); got != want {
			t.Errorf("state %d: want %q, got %q", state, want, got)
		}
	}
}
