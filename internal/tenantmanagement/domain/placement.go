package domain

import (
	"errors"
	"strings"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Errors for placement.
var (
	// ErrInvalidPlacement rejects a placement without a cell.
	ErrInvalidPlacement = errors.New("tenantmanagement: invalid placement")
	// ErrInvalidPlacementTransition rejects a placement change that is not
	// legal from the current state.
	ErrInvalidPlacementTransition = errors.New("tenantmanagement: invalid placement transition")
)

// PlacementState is where a tenant's placement stands.
type PlacementState uint8

const (
	// PlacementUnknown is the zero value.
	PlacementUnknown PlacementState = iota
	// PlacementSettled is one cell serving the tenant.
	PlacementSettled
	// PlacementFencing has a target chosen and waits for the start fence.
	PlacementFencing
	// PlacementMigrating is the move in progress; the old cell still serves.
	PlacementMigrating
)

func (s PlacementState) String() string {
	switch s {
	case PlacementSettled:
		return "settled"
	case PlacementFencing:
		return "fencing"
	case PlacementMigrating:
		return "migrating"
	default:
		return "unknown"
	}
}

// TenantPlacement is the cell currently serving a tenant, the epoch that
// fences contexts issued against a previous cell, and the state of any move.
//
// The epoch advances on arrival and not on departure. A context issued for
// the old cell stays valid while the move is in flight, which is what lets a
// migration run without a window in which nothing serves the tenant.
type TenantPlacement struct {
	scope        sk.DataScope
	cell         CellId
	region       Region
	state        PlacementState
	epoch        uint64
	targetCell   CellId
	targetRegion Region
}

// PlaceTenant settles a tenant in its first cell at epoch 1.
func PlaceTenant(scope sk.DataScope, cell CellId, region Region) (TenantPlacement, error) {
	if err := scope.Validate(); err != nil {
		return TenantPlacement{}, err
	}
	if strings.TrimSpace(string(cell)) == "" {
		return TenantPlacement{}, ErrInvalidPlacement
	}
	if region.IsZero() {
		return TenantPlacement{}, ErrInvalidRegion
	}
	return TenantPlacement{
		scope:  scope,
		cell:   cell,
		region: region,
		state:  PlacementSettled,
		epoch:  1,
	}, nil
}

// Scope returns the placement's DataScope.
func (p TenantPlacement) Scope() sk.DataScope { return p.scope }

// TenantScope returns the owning scope in its concrete type.
func (p TenantPlacement) TenantScope() sk.DataScope { return p.scope }

// Cell returns the cell currently serving the tenant.
func (p TenantPlacement) Cell() CellId { return p.cell }

// Region returns the region the serving cell is in.
func (p TenantPlacement) Region() Region { return p.region }

// State returns the placement state.
func (p TenantPlacement) State() PlacementState { return p.state }

// IsSettled reports whether no move is in flight.
func (p TenantPlacement) IsSettled() bool { return p.state == PlacementSettled }

// PlacementEpoch returns the epoch that fences a context issued against a
// previous cell.
func (p TenantPlacement) PlacementEpoch() uint64 { return p.epoch }

// TargetCell returns the cell a move is heading for, and false when none is.
func (p TenantPlacement) TargetCell() (CellId, bool) {
	if p.state == PlacementSettled || p.state == PlacementUnknown {
		return "", false
	}
	return p.targetCell, true
}

// TargetRegion returns the region of the move in flight, if any.
func (p TenantPlacement) TargetRegion() (Region, bool) {
	if p.state == PlacementSettled || p.state == PlacementUnknown {
		return Region{}, false
	}
	return p.targetRegion, true
}

// BeginPlacementChange chooses a target and starts fencing. The tenant is
// still served from the current cell.
func (p TenantPlacement) BeginPlacementChange(target CellId, region Region) (TenantPlacement, error) {
	if p.state != PlacementSettled {
		return TenantPlacement{}, ErrInvalidPlacementTransition
	}
	if strings.TrimSpace(string(target)) == "" {
		return TenantPlacement{}, ErrInvalidPlacement
	}
	if region.IsZero() {
		return TenantPlacement{}, ErrInvalidRegion
	}
	p.state = PlacementFencing
	p.targetCell = target
	p.targetRegion = region
	return p, nil
}

// ApplyPlacementStartFence consumes the placement start fence and begins the
// move. Nothing destructive happens before this receipt.
func (p TenantPlacement) ApplyPlacementStartFence(receipt SecurityReceipt) (TenantPlacement, error) {
	if p.state != PlacementFencing {
		return TenantPlacement{}, ErrInvalidPlacementTransition
	}
	if receipt.IsZero() {
		return TenantPlacement{}, ErrInvalidReceipt
	}
	if receipt.Kind() != ReceiptPlacementStartFence {
		return TenantPlacement{}, ErrReceiptKindMismatch
	}
	if !receipt.Scope().Equal(p.scope) {
		return TenantPlacement{}, ErrReceiptScopeMismatch
	}
	p.state = PlacementMigrating
	return p, nil
}

// CompleteMigration settles the tenant in the target cell and advances the
// placement epoch, which is the moment every context issued against the old
// cell becomes stale.
func (p TenantPlacement) CompleteMigration() (TenantPlacement, error) {
	if p.state != PlacementMigrating {
		return TenantPlacement{}, ErrInvalidPlacementTransition
	}
	p.cell = p.targetCell
	p.region = p.targetRegion
	p.targetCell = ""
	p.targetRegion = Region{}
	p.state = PlacementSettled
	p.epoch++
	return p, nil
}
