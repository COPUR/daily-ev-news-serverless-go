package domain

import (
	"errors"
	"strings"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// requestHashWidth is the hex width of the accepted request-hash algorithm.
const requestHashWidth = 64

// Errors for provisioning.
var (
	// ErrInvalidProvisioningRequest rejects a request without an
	// idempotency hash or a prospective tenant identifier.
	ErrInvalidProvisioningRequest = errors.New("tenantmanagement: invalid provisioning request")
	// ErrInvalidProvisioningTransition rejects a transition that is not
	// legal from the request's current state.
	ErrInvalidProvisioningTransition = errors.New("tenantmanagement: invalid provisioning transition")
	// ErrTenantIdNotReusable refuses a prospective identifier the DATA-16
	// erasure ledger already holds a reservation for, whether that tenant is
	// live or tombstoned. A TenantId is never reused (ADR-0013 clause 8).
	ErrTenantIdNotReusable = errors.New("tenantmanagement: tenant id is reserved and is never reused")
	// ErrInvalidTenantIdStanding rejects a ledger answer that names no
	// tenant, names another tenant than the one checked, or holds a
	// tombstone without the reservation it must follow.
	ErrInvalidTenantIdStanding = errors.New("tenantmanagement: invalid tenant id standing")
)

// TenantIdStanding is what the DATA-16 erasure ledger holds for one tenant
// identifier: nothing, the never-reuse reservation the bootstrap transaction
// created, or that reservation and the tombstone the terminal transaction
// appended. It is the answer the exact tenant-id condition check reads, and
// the answer admission reads as a second authority beside the account.
//
// The zero value names no tenant and permits nothing.
type TenantIdStanding struct {
	scope      sk.DataScope
	reserved   bool
	tombstoned bool
}

// NewTenantIdStanding records what the ledger holds for the scope's tenant.
// A tombstone without a reservation is refused: the tombstone is appended to
// a reservation, never written in its place.
func NewTenantIdStanding(scope sk.DataScope, reserved, tombstoned bool) (TenantIdStanding, error) {
	if err := scope.Validate(); err != nil {
		return TenantIdStanding{}, err
	}
	if _, ok := scope.TenantId(); !ok {
		return TenantIdStanding{}, ErrInvalidTenantIdStanding
	}
	if tombstoned && !reserved {
		return TenantIdStanding{}, ErrInvalidTenantIdStanding
	}
	return TenantIdStanding{scope: scope, reserved: reserved, tombstoned: tombstoned}, nil
}

// Scope returns the tenant scope the standing is for.
func (s TenantIdStanding) Scope() sk.DataScope { return s.scope }

// IsZero reports whether the standing was never read.
func (s TenantIdStanding) IsZero() bool { return s.scope.Validate() != nil }

// IsReserved reports whether the identifier has ever been provisioned.
func (s TenantIdStanding) IsReserved() bool { return s.reserved }

// IsTombstoned reports whether the identifier's tenant reached its terminal
// transaction.
func (s TenantIdStanding) IsTombstoned() bool { return s.tombstoned }

// PermitsProvisioning reports whether the identifier may be reserved: only an
// identifier the ledger has never seen. Reserved and tombstoned both refuse,
// because a reserved identifier is a tenant that exists or existed.
func (s TenantIdStanding) PermitsProvisioning() bool { return !s.IsZero() && !s.reserved }

// PermitsAdmission reports whether the ledger lets anyone be admitted to the
// tenant: reserved and not tombstoned. An account under an identifier the
// ledger never reserved was not created by the bootstrap transaction, and an
// account under a tombstoned one is a resurrection; both fail closed.
func (s TenantIdStanding) PermitsAdmission() bool {
	return !s.IsZero() && s.reserved && !s.tombstoned
}

// RequestHash is the idempotency hash of a provisioning request: the same
// request retried carries the same hash and creates no second tenant.
type RequestHash struct {
	value string
}

// ParseRequestHash reads the canonical "sha256:<64 hex>" form, folding case
// so that one request cannot present as two.
func ParseRequestHash(raw string) (RequestHash, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	algorithm, digest, found := strings.Cut(value, ":")
	if !found || algorithm != "sha256" || len(digest) != requestHashWidth {
		return RequestHash{}, ErrInvalidProvisioningRequest
	}
	for _, r := range digest {
		switch {
		case r >= '0' && r <= '9':
		case r >= 'a' && r <= 'f':
		default:
			return RequestHash{}, ErrInvalidProvisioningRequest
		}
	}
	return RequestHash{value: value}, nil
}

// String returns the canonical hash.
func (h RequestHash) String() string { return h.value }

// IsZero reports whether the hash was never parsed.
func (h RequestHash) IsZero() bool { return h.value == "" }

// Equal compares two hashes by value.
func (h RequestHash) Equal(other RequestHash) bool { return h.value == other.value }

// ProvisioningState is where a provisioning request stands.
type ProvisioningState uint8

const (
	// ProvisioningUnknown is the zero value.
	ProvisioningUnknown ProvisioningState = iota
	// ProvisioningRequested has a prospective identifier and nothing else.
	ProvisioningRequested
	// ProvisioningReserved passed the exact tenant-id condition check.
	ProvisioningReserved
	// ProvisioningCompleted is the only state that yields a tenant scope.
	ProvisioningCompleted
	// ProvisioningRejected is terminal and creates nothing.
	ProvisioningRejected
)

func (s ProvisioningState) String() string {
	switch s {
	case ProvisioningRequested:
		return "requested"
	case ProvisioningReserved:
		return "reserved"
	case ProvisioningCompleted:
		return "completed"
	case ProvisioningRejected:
		return "rejected"
	default:
		return "unknown"
	}
}

// TenantProvisioningRequest is the PlatformScope record of a request to create
// a tenant. It exists before the tenant it would create, which is why it is
// platform-scoped: there is no tenant scope for it to be in yet.
//
// It yields no TenantScope until it completes. A prospective identifier is
// not a tenant, and a reservation is not a tenant: only the bootstrap receipt,
// issued after the exact tenant-id condition check, turns one into the other.
// AdmittedScope answers no in every other state, so no caller can obtain a
// scope for a tenant that does not exist.
type TenantProvisioningRequest struct {
	scope       sk.DataScope
	hash        RequestHash
	prospective sk.TenantId
	state       ProvisioningState
}

// RequestProvisioning records a request in platform scope. The scope is not a
// parameter because there is exactly one correct value.
func RequestProvisioning(hash RequestHash, prospective sk.TenantId) (TenantProvisioningRequest, error) {
	if hash.IsZero() || prospective.IsZero() {
		return TenantProvisioningRequest{}, ErrInvalidProvisioningRequest
	}
	return TenantProvisioningRequest{
		scope:       sk.PlatformScope(),
		hash:        hash,
		prospective: prospective,
		state:       ProvisioningRequested,
	}, nil
}

// Scope returns PlatformScope. A provisioning request never carries a tenant
// scope, not even the one it would create.
func (r TenantProvisioningRequest) Scope() sk.DataScope { return r.scope }

// RequestHash returns the idempotency hash.
func (r TenantProvisioningRequest) RequestHash() RequestHash { return r.hash }

// ProspectiveTenantId returns the identifier the request would reserve.
func (r TenantProvisioningRequest) ProspectiveTenantId() sk.TenantId { return r.prospective }

// State returns where the request stands.
func (r TenantProvisioningRequest) State() ProvisioningState { return r.state }

// AdmittedScope returns the tenant scope this request created, and false
// until it has created one.
func (r TenantProvisioningRequest) AdmittedScope() (sk.DataScope, bool) {
	if r.state != ProvisioningCompleted {
		return sk.DataScope{}, false
	}
	return sk.TenantScope(r.prospective), true
}

// ReserveTenantId records that the exact tenant-id condition check passed,
// against the DATA-16 ledger's standing for the prospective identifier. It
// refuses with ErrTenantIdNotReusable when the ledger holds a reservation,
// tombstoned or not, and with ErrInvalidTenantIdStanding when the standing
// is for another identifier or was never read, so the check it records is
// one somebody performed for this identifier.
//
// It creates no tenant scope and no tenant-scoped record. The reservation
// itself is created later, by the bootstrap transaction, under an
// attribute_not_exists condition; this check lets a request that would lose
// that race be rejected before a bootstrap receipt is spent on it.
func (r TenantProvisioningRequest) ReserveTenantId(standing TenantIdStanding) (TenantProvisioningRequest, error) {
	if r.state != ProvisioningRequested {
		return TenantProvisioningRequest{}, ErrInvalidProvisioningTransition
	}
	if standing.IsZero() || !standing.Scope().Equal(sk.TenantScope(r.prospective)) {
		return TenantProvisioningRequest{}, ErrInvalidTenantIdStanding
	}
	if !standing.PermitsProvisioning() {
		return TenantProvisioningRequest{}, ErrTenantIdNotReusable
	}
	r.state = ProvisioningReserved
	return r, nil
}

// Complete consumes the bootstrap receipt and creates the tenant. The receipt
// must have been issued for the prospective tenant: another tenant's receipt
// cannot bring this one into existence.
func (r TenantProvisioningRequest) Complete(receipt SecurityReceipt) (TenantProvisioningRequest, error) {
	if r.state != ProvisioningReserved {
		return TenantProvisioningRequest{}, ErrInvalidProvisioningTransition
	}
	if receipt.IsZero() {
		return TenantProvisioningRequest{}, ErrInvalidReceipt
	}
	if receipt.Kind() != ReceiptTenantBootstrap {
		return TenantProvisioningRequest{}, ErrReceiptKindMismatch
	}
	expected := sk.TenantScope(r.prospective)
	if !receipt.Scope().Equal(expected) {
		return TenantProvisioningRequest{}, ErrReceiptScopeMismatch
	}
	r.state = ProvisioningCompleted
	return r, nil
}

// Reject ends the request without creating anything.
func (r TenantProvisioningRequest) Reject() (TenantProvisioningRequest, error) {
	if r.state != ProvisioningRequested && r.state != ProvisioningReserved {
		return TenantProvisioningRequest{}, ErrInvalidProvisioningTransition
	}
	r.state = ProvisioningRejected
	return r, nil
}
