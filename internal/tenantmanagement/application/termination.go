package application

import (
	"context"
	"errors"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// TenantTermination is the terminal transaction of ADR-0013 clauses 7 and 8:
// the account's tombstoned state and the unique TenantErasureRecord tombstone,
// appended to the tenant's DATA-16 ledger, in one write.
type TenantTermination interface {
	// Reservation returns the never-reuse reservation the bootstrap
	// transaction opened. It returns ErrNotFound when there is none.
	Reservation(ctx context.Context, scope sk.DataScope) (domain.TenantErasureRecord, error)
	// Terminate writes the tombstoned account, only if the stored one still
	// carries the expected tenant epoch, and appends the tombstone, only if
	// none exists. It returns ErrVersionConflict for a moved epoch and
	// ErrTenantTombstoned when the tombstone is already there; the account
	// and the tombstone are written together or not at all.
	Terminate(ctx context.Context, scope sk.DataScope, account domain.TenantAccount, record domain.TenantErasureRecord, tombstone domain.ErasureEntry, expectedTenantEpoch uint64) error
}

// TerminationService is the use case the broker's terminal alias runs once
// the exact FN-WRK-18B continuation has claimed the ERASURE_TERMINAL_INTENT
// receipt: it tombstones the account and appends the ledger tombstone.
//
// The target tenant is the receipt's scope, not a parameter: the receipt was
// issued in that tenant's journal and is the only authority naming it.
type TerminationService struct {
	accounts    AccountRepository
	termination TenantTermination
}

// NewTerminationService wires the service to its ports.
func NewTerminationService(accounts AccountRepository, termination TenantTermination) (*TerminationService, error) {
	if accounts == nil || termination == nil {
		return nil, ErrMissingPort
	}
	return &TerminationService{accounts: accounts, termination: termination}, nil
}

// ApplyErasureTerminalIntent tombstones the receipt's tenant against the
// tenant epoch the caller read. A tenant already tombstoned is refused with
// ErrTenantTombstoned: the tombstone is written once.
func (s *TerminationService) ApplyErasureTerminalIntent(ctx context.Context, platform sk.TenantContext, receipt domain.SecurityReceipt, expectedTenantEpoch uint64) (domain.TenantAccount, error) {
	if _, err := platformScopeOf(platform); err != nil {
		return domain.TenantAccount{}, err
	}
	scope := receipt.Scope()
	if _, ok := scope.TenantId(); !ok || scope.Validate() != nil {
		return domain.TenantAccount{}, ErrMalformedRequest
	}
	account, err := s.accounts.Load(ctx, scope)
	if err != nil {
		return domain.TenantAccount{}, notFoundAs(err, ErrTenantNotFound)
	}
	if err := requireScope(account.Scope(), scope); err != nil {
		return domain.TenantAccount{}, err
	}
	if account.IsTombstoned() {
		return domain.TenantAccount{}, ErrTenantTombstoned
	}
	if account.TenantEpoch() != expectedTenantEpoch {
		return domain.TenantAccount{}, ErrVersionConflict
	}
	next, err := account.ApplyErasureTerminalIntent(receipt)
	if errors.Is(err, domain.ErrInvalidLifecycleTransition) {
		return domain.TenantAccount{}, ErrIllegalTransition
	}
	if err != nil {
		return domain.TenantAccount{}, err
	}
	reservation, err := s.termination.Reservation(ctx, scope)
	if err != nil {
		return domain.TenantAccount{}, err
	}
	if err := requireScope(reservation.Scope(), scope); err != nil {
		return domain.TenantAccount{}, err
	}
	record, tombstone, err := reservation.Tombstone(receipt)
	if errors.Is(err, domain.ErrErasureRecordTombstoned) {
		return domain.TenantAccount{}, ErrTenantTombstoned
	}
	if err != nil {
		return domain.TenantAccount{}, err
	}
	if err := s.termination.Terminate(ctx, scope, next, record, tombstone, expectedTenantEpoch); err != nil {
		return domain.TenantAccount{}, err
	}
	return next, nil
}
