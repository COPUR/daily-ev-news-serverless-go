package domain

import (
	"errors"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// reservationIdBodyLength is the fixed width of a reservation id body.
const reservationIdBodyLength = 16

// Errors for the reservation lifecycle.
var (
	// ErrInvalidReservation rejects a reservation without an identity or an
	// amount, and a settlement of nothing.
	ErrInvalidReservation = errors.New("tenantmanagement: invalid usage reservation")
	// ErrReservationNotOpen rejects a transition on a reservation that has
	// already settled or been released.
	ErrReservationNotOpen = errors.New("tenantmanagement: usage reservation is not open")
	// ErrReservationConflict rejects a second settlement for a different
	// amount: two answers about what one piece of work cost cannot both be
	// evidence.
	ErrReservationConflict = errors.New("tenantmanagement: usage reservation settled for a different amount")
)

// ReservationId is the idempotent identity of one reservation: the caller's
// key for the accepted work, so a redelivered reserve is the same
// reservation rather than a second claim on the quota.
type ReservationId struct {
	value string
}

// ParseReservationId validates a reservation identity against the shared
// prefixed-identity grammar: "rsv_" and sixteen lowercase alphanumerics.
func ParseReservationId(raw string) (ReservationId, error) {
	value, ok := parsePrefixedId(raw, "rsv")
	if !ok {
		return ReservationId{}, ErrInvalidReservation
	}
	return ReservationId{value: value}, nil
}

// String returns the identity.
func (i ReservationId) String() string { return i.value }

// IsZero reports whether the identity was never parsed.
func (i ReservationId) IsZero() bool { return i.value == "" }

// Equal compares two identities by value.
func (i ReservationId) Equal(other ReservationId) bool { return i.value == other.value }

// ReservationState is a reservation's outcome.
type ReservationState uint8

const (
	// ReservationUnknown is the zero value.
	ReservationUnknown ReservationState = iota
	// ReservationOpen holds an amount against the tenant's quota.
	ReservationOpen
	// ReservationSettled recorded what the work actually used.
	ReservationSettled
	// ReservationReleased freed the amount without using any of it.
	ReservationReleased
)

func (s ReservationState) String() string {
	switch s {
	case ReservationOpen:
		return "open"
	case ReservationSettled:
		return "settled"
	case ReservationReleased:
		return "released"
	default:
		return "unknown"
	}
}

// TenantUsageReservation is the evidence that a limited or expensive piece of
// accepted work was claimed against a tenant's quota, and what it finally
// used.
//
// Its scope is inherited from the profile that entitled it, the same way a
// run's scope is inherited from its source: there is no constructor that
// takes a scope, so a reservation in a tenant that did not entitle it is
// unrepresentable rather than forbidden.
type TenantUsageReservation struct {
	scope    sk.DataScope
	id       ReservationId
	feature  FeatureKey
	version  uint64
	reserved uint64
	settled  uint64
	state    ReservationState
}

// Reserve claims an amount for one feature against a tenant's entitlements.
func Reserve(profile EntitlementProfile, id ReservationId, feature FeatureKey, amount uint64) (TenantUsageReservation, error) {
	if err := profile.TenantScope().Validate(); err != nil {
		return TenantUsageReservation{}, err
	}
	if id.IsZero() {
		return TenantUsageReservation{}, ErrInvalidReservation
	}
	if err := profile.PermitsAmount(feature, amount); err != nil {
		return TenantUsageReservation{}, err
	}
	return TenantUsageReservation{
		scope:    profile.TenantScope(),
		id:       id,
		feature:  feature,
		version:  profile.PolicyVersion(),
		reserved: amount,
		state:    ReservationOpen,
	}, nil
}

// Scope returns the DataScope inherited from the entitling profile.
func (r TenantUsageReservation) Scope() sk.DataScope { return r.scope }

// TenantScope returns the owning scope in its concrete type.
func (r TenantUsageReservation) TenantScope() sk.DataScope { return r.scope }

// Id returns the idempotent reservation identity.
func (r TenantUsageReservation) Id() ReservationId { return r.id }

// Feature returns the feature the amount was claimed for.
func (r TenantUsageReservation) Feature() FeatureKey { return r.feature }

// PolicyVersion returns the entitlement policy version the claim was taken
// under, so a settlement can be read against the rules that allowed it.
func (r TenantUsageReservation) PolicyVersion() uint64 { return r.version }

// Reserved returns the claimed amount.
func (r TenantUsageReservation) Reserved() uint64 { return r.reserved }

// State returns the reservation's outcome.
func (r TenantUsageReservation) State() ReservationState { return r.state }

// Settled returns what the work used, and false until it has settled.
func (r TenantUsageReservation) Settled() (uint64, bool) {
	if r.state != ReservationSettled {
		return 0, false
	}
	return r.settled, true
}

// Settle records what the work actually used.
//
// Accepted work is delivered at least once, so the settle arrives more than
// once: settling again for the same amount returns the same reservation.
// Settling for a different amount is a conflict rather than an overwrite.
func (r TenantUsageReservation) Settle(actual uint64) (TenantUsageReservation, error) {
	if r.state == ReservationSettled {
		if r.settled != actual {
			return TenantUsageReservation{}, ErrReservationConflict
		}
		return r, nil
	}
	if r.state != ReservationOpen {
		return TenantUsageReservation{}, ErrReservationNotOpen
	}
	if actual == 0 {
		return TenantUsageReservation{}, ErrInvalidReservation
	}
	if actual > r.reserved {
		return TenantUsageReservation{}, ErrQuotaExceeded
	}
	r.settled = actual
	r.state = ReservationSettled
	return r, nil
}

// Release frees the claim without using any of it. It is idempotent for the
// same reason Settle is.
func (r TenantUsageReservation) Release() (TenantUsageReservation, error) {
	if r.state == ReservationReleased {
		return r, nil
	}
	if r.state != ReservationOpen {
		return TenantUsageReservation{}, ErrReservationNotOpen
	}
	r.state = ReservationReleased
	return r, nil
}
