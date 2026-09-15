package domain

import (
	"errors"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Errors for the holding registry.
var (
	// ErrInvalidHolding rejects a registry entry that does not say who holds
	// the copy, where, why, under which authority phase and epochs, or for
	// how long.
	ErrInvalidHolding = errors.New("tenantmanagement: invalid data holding")
	// ErrHoldingConflict rejects closing a holding to a disposition other
	// than the one it already closed to: a copy cannot have been both erased
	// and retained.
	ErrHoldingConflict = errors.New("tenantmanagement: data holding closed to a different disposition")
)

// ParticipantRef names the service or component that holds a copy.
type ParticipantRef struct{ value string }

// ParseParticipantRef canonicalises and validates a participant reference.
func ParseParticipantRef(raw string) (ParticipantRef, error) {
	value, ok := parseSlug(raw, maxNameLength)
	if !ok {
		return ParticipantRef{}, ErrInvalidHolding
	}
	return ParticipantRef{value: value}, nil
}

// String returns the canonical reference.
func (p ParticipantRef) String() string { return p.value }

// IsZero reports whether the reference was never parsed.
func (p ParticipantRef) IsZero() bool { return p.value == "" }

// LocationRef names where a copy lives: a table family, a bucket family, a
// queue. It is a reference and not an ARN, because this aggregate records
// that a copy exists and not how to reach it.
type LocationRef struct{ value string }

// ParseLocationRef canonicalises and validates a location reference.
func ParseLocationRef(raw string) (LocationRef, error) {
	value, ok := parseSlug(raw, maxNameLength)
	if !ok {
		return LocationRef{}, ErrInvalidHolding
	}
	return LocationRef{value: value}, nil
}

// String returns the canonical reference.
func (l LocationRef) String() string { return l.value }

// IsZero reports whether the reference was never parsed.
func (l LocationRef) IsZero() bool { return l.value == "" }

// RetentionRef names the retention policy the copy is held under.
type RetentionRef struct{ value string }

// ParseRetentionRef canonicalises and validates a retention reference.
func ParseRetentionRef(raw string) (RetentionRef, error) {
	value, ok := parseSlug(raw, maxNameLength)
	if !ok {
		return RetentionRef{}, ErrInvalidHolding
	}
	return RetentionRef{value: value}, nil
}

// String returns the canonical reference.
func (r RetentionRef) String() string { return r.value }

// IsZero reports whether the reference was never parsed.
func (r RetentionRef) IsZero() bool { return r.value == "" }

// HoldingPurpose says why a copy exists. The set is the one the Pool document
// lists, and it is closed: a copy made for a reason not on this list has no
// registry entry, and a copy with no registry entry is the thing this
// aggregate exists to make impossible.
type HoldingPurpose uint8

const (
	// HoldingAuthoritative is the authority for the facts it holds.
	HoldingAuthoritative HoldingPurpose = iota + 1
	// HoldingShadow is a non-authoritative copy during migration.
	HoldingShadow
	// HoldingQuarantine holds material pending a safety decision.
	HoldingQuarantine
	// HoldingStaging holds material in transit between steps.
	HoldingStaging
	// HoldingRollbackExport holds an export or rollback artefact.
	HoldingRollbackExport
	// HoldingLegacyRetention holds material kept only for retention.
	HoldingLegacyRetention
)

func (p HoldingPurpose) String() string {
	switch p {
	case HoldingAuthoritative:
		return "authoritative"
	case HoldingShadow:
		return "shadow"
	case HoldingQuarantine:
		return "quarantine"
	case HoldingStaging:
		return "staging"
	case HoldingRollbackExport:
		return "rollback-export"
	case HoldingLegacyRetention:
		return "legacy-retention"
	default:
		return "invalid"
	}
}

// HoldingDisposition is what finally happened to the copy.
type HoldingDisposition uint8

const (
	// HoldingOpen means the copy may exist.
	HoldingOpen HoldingDisposition = iota
	// HoldingErased means the copy was destroyed.
	HoldingErased
	// HoldingRetainedOnLegalHold means it was kept under legal hold.
	HoldingRetainedOnLegalHold
)

func (d HoldingDisposition) String() string {
	switch d {
	case HoldingOpen:
		return "open"
	case HoldingErased:
		return "erased"
	case HoldingRetainedOnLegalHold:
		return "retained-on-legal-hold"
	default:
		return "unknown"
	}
}

// HoldingKey identifies a holding within a tenant by what makes it distinct:
// who holds it, where, and why. It is what an offboarding run freezes.
type HoldingKey struct {
	participant ParticipantRef
	location    LocationRef
	purpose     HoldingPurpose
}

// String returns the composite key.
func (k HoldingKey) String() string {
	return k.participant.String() + "/" + k.location.String() + "/" + k.purpose.String()
}

// Equal compares two keys by their three parts.
func (k HoldingKey) Equal(other HoldingKey) bool { return k == other }

// TenantDataHolding is the registry entry that must exist before any copy of
// a tenant's data does — authoritative, shadow, quarantine, staging, rollback
// or export, or legacy retention alike.
//
// It is what makes offboarding provable. A tenant is erased when every
// holding registered for it is closed, and a copy nobody registered is a copy
// nobody can promise to erase.
type TenantDataHolding struct {
	scope          sk.DataScope
	participant    ParticipantRef
	location       LocationRef
	purpose        HoldingPurpose
	phase          AuthorityPhase
	tenantEpoch    uint64
	authorityEpoch uint64
	retention      RetentionRef
	disposition    HoldingDisposition
	closed         bool
}

// RegisterHolding records a holding before the copy it describes is made.
func RegisterHolding(
	scope sk.DataScope,
	participant ParticipantRef,
	location LocationRef,
	purpose HoldingPurpose,
	phase AuthorityPhase,
	tenantEpoch uint64,
	authorityEpoch uint64,
	retention RetentionRef,
) (TenantDataHolding, error) {
	if err := scope.Validate(); err != nil {
		return TenantDataHolding{}, err
	}
	if participant.IsZero() || location.IsZero() || retention.IsZero() {
		return TenantDataHolding{}, ErrInvalidHolding
	}
	if purpose.String() == "invalid" || phase.String() == "unknown" {
		return TenantDataHolding{}, ErrInvalidHolding
	}
	if tenantEpoch == 0 || authorityEpoch == 0 {
		return TenantDataHolding{}, ErrInvalidHolding
	}
	return TenantDataHolding{
		scope:          scope,
		participant:    participant,
		location:       location,
		purpose:        purpose,
		phase:          phase,
		tenantEpoch:    tenantEpoch,
		authorityEpoch: authorityEpoch,
		retention:      retention,
		disposition:    HoldingOpen,
	}, nil
}

// Scope returns the holding's DataScope.
func (h TenantDataHolding) Scope() sk.DataScope { return h.scope }

// TenantScope returns the owning scope in its concrete type.
func (h TenantDataHolding) TenantScope() sk.DataScope { return h.scope }

// Participant returns who holds the copy.
func (h TenantDataHolding) Participant() ParticipantRef { return h.participant }

// Location returns where the copy lives.
func (h TenantDataHolding) Location() LocationRef { return h.location }

// Purpose returns why the copy exists.
func (h TenantDataHolding) Purpose() HoldingPurpose { return h.purpose }

// AuthorityPhase returns the authority phase the copy was registered under.
func (h TenantDataHolding) AuthorityPhase() AuthorityPhase { return h.phase }

// TenantEpoch returns the tenant epoch at registration.
func (h TenantDataHolding) TenantEpoch() uint64 { return h.tenantEpoch }

// AuthorityEpoch returns the authority epoch at registration.
func (h TenantDataHolding) AuthorityEpoch() uint64 { return h.authorityEpoch }

// Retention returns the retention policy reference.
func (h TenantDataHolding) Retention() RetentionRef { return h.retention }

// Disposition returns what finally happened to the copy.
func (h TenantDataHolding) Disposition() HoldingDisposition { return h.disposition }

// Key returns the holding's identity within its tenant.
func (h TenantDataHolding) Key() HoldingKey {
	return HoldingKey{participant: h.participant, location: h.location, purpose: h.purpose}
}

// MayHoldCopy reports whether the copy this entry describes may exist. It is
// false for an unregistered holding and for a closed one, so a copy is
// legitimate only between registration and closure.
func (h TenantDataHolding) MayHoldCopy() bool {
	return !h.closed && !h.participant.IsZero() && h.scope.Validate() == nil
}

// Close records what finally happened to the copy. Closing again to the same
// disposition is a no-op, because closure is reported at least once; closing
// to a different one is a conflict, because a copy cannot have been both
// erased and retained.
func (h TenantDataHolding) Close(disposition HoldingDisposition) (TenantDataHolding, error) {
	if disposition != HoldingErased && disposition != HoldingRetainedOnLegalHold {
		return TenantDataHolding{}, ErrInvalidHolding
	}
	if h.closed {
		if h.disposition != disposition {
			return TenantDataHolding{}, ErrHoldingConflict
		}
		return h, nil
	}
	if err := h.scope.Validate(); err != nil {
		return TenantDataHolding{}, ErrInvalidHolding
	}
	h.disposition = disposition
	h.closed = true
	return h, nil
}
