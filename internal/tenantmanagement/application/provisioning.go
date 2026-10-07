package application

import (
	"context"
	"errors"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// TenantBootstrap is TENANT_BOOTSTRAP_TRANSITION, the one mixed-scope write
// ADR-0003 clause 7 and Pool section 3 invariant 2 permit: in one
// transaction it condition-creates the tenant's DATA-16 never-reuse
// reservation, its TenantAccount and the platform account registry entry for
// the same identifier, or writes none of them.
//
// It is create-only. Bootstrap returns ErrTenantIdNotReusable when the ledger
// already holds a reservation for the identifier, tombstoned or not, or an
// account already exists under it; it never replaces either. A later account
// write is AccountAdministration.Save, conditioned on the tenant epoch.
type TenantBootstrap interface {
	Bootstrap(ctx context.Context, scope sk.DataScope, account domain.TenantAccount, reservation domain.TenantErasureRecord) error
}

// ProvisioningService is the provisioning use case the broker's bootstrap
// alias (FN-WRK-29, invoked by FN-WRK-27) runs: the exact tenant-id condition
// check against the DATA-16 ledger, and the bootstrap transaction that
// creates the tenant with its never-reuse reservation.
//
// The provisioning request itself is a PlatformScope record no port stores
// yet; this use case moves it through its states and hands it back.
type ProvisioningService struct {
	ledger    TenantIdLedger
	bootstrap TenantBootstrap
}

// NewProvisioningService wires the service to its ports.
func NewProvisioningService(ledger TenantIdLedger, bootstrap TenantBootstrap) (*ProvisioningService, error) {
	if ledger == nil || bootstrap == nil {
		return nil, ErrMissingPort
	}
	return &ProvisioningService{ledger: ledger, bootstrap: bootstrap}, nil
}

// ReserveTenantId performs the exact tenant-id condition check: it reads the
// ledger's standing for the request's prospective identifier and reserves the
// request only if the ledger has never seen it. An identifier whose tenant is
// live or tombstoned is refused with ErrTenantIdNotReusable, and the request
// is not moved.
func (s *ProvisioningService) ReserveTenantId(ctx context.Context, platform sk.TenantContext, request domain.TenantProvisioningRequest) (domain.TenantProvisioningRequest, error) {
	if _, err := platformScopeOf(platform); err != nil {
		return domain.TenantProvisioningRequest{}, err
	}
	prospective := request.ProspectiveTenantId()
	if prospective.IsZero() {
		return domain.TenantProvisioningRequest{}, ErrMalformedRequest
	}
	standing, err := s.ledger.Standing(ctx, sk.TenantScope(prospective))
	if err != nil {
		return domain.TenantProvisioningRequest{}, err
	}
	reserved, err := request.ReserveTenantId(standing)
	if errors.Is(err, domain.ErrTenantIdNotReusable) {
		return domain.TenantProvisioningRequest{}, &Error{Code: CodeTenantIdNotReusable, Detail: "the ledger holds this tenant id", cause: err}
	}
	if err != nil {
		return domain.TenantProvisioningRequest{}, err
	}
	return reserved, nil
}

// Bootstrap completes a reserved request against its bootstrap receipt and
// runs TENANT_BOOTSTRAP_TRANSITION: the account in provisioning and the
// never-reuse reservation opened against the same receipt, written together.
// A reservation that appeared since the check, the race the condition
// exists for, is refused with ErrTenantIdNotReusable and nothing is written.
func (s *ProvisioningService) Bootstrap(
	ctx context.Context,
	platform sk.TenantContext,
	request domain.TenantProvisioningRequest,
	receipt domain.SecurityReceipt,
	residency domain.ResidencyEligibility,
) (domain.TenantProvisioningRequest, domain.TenantAccount, error) {
	if _, err := platformScopeOf(platform); err != nil {
		return domain.TenantProvisioningRequest{}, domain.TenantAccount{}, err
	}
	completed, err := request.Complete(receipt)
	if err != nil {
		return domain.TenantProvisioningRequest{}, domain.TenantAccount{}, err
	}
	scope, ok := completed.AdmittedScope()
	if !ok {
		return domain.TenantProvisioningRequest{}, domain.TenantAccount{}, ErrMalformedRequest
	}
	account, err := domain.ProvisionAccount(scope, residency)
	if err != nil {
		return domain.TenantProvisioningRequest{}, domain.TenantAccount{}, err
	}
	reservation, err := domain.ReserveErasureRecord(scope, receipt)
	if err != nil {
		return domain.TenantProvisioningRequest{}, domain.TenantAccount{}, err
	}
	if err := s.bootstrap.Bootstrap(ctx, scope, account, reservation); err != nil {
		return domain.TenantProvisioningRequest{}, domain.TenantAccount{}, err
	}
	return completed, account, nil
}
