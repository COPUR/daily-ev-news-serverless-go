package domain

import (
	"errors"
	"strings"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Rehydration rebuilds an aggregate from what an outbound adapter stored. It
// is for outbound adapters only. Each function checks the invariants the
// aggregate's own transitions keep, so a corrupt or hand-edited record is
// refused rather than becoming an account, a membership or a ledger line
// that no sequence of transitions could have produced.
//
// Nothing here is a transition: a rehydrated aggregate is the one that was
// stored, and it advances only through the methods above.

// ErrInvalidStoredRecord refuses stored state that no aggregate could hold: an
// unknown state name, a zero epoch, a transfer without a successor. It is a
// storage defect, never a caller's mistake.
var ErrInvalidStoredRecord = errors.New("tenantmanagement: a stored record does not describe a valid aggregate")

// ParseLifecycleState reads a lifecycle state back from its String form.
func ParseLifecycleState(raw string) (LifecycleState, error) {
	for s := LifecycleProvisioning; s <= LifecycleTombstoned; s++ {
		if s.String() == raw {
			return s, nil
		}
	}
	return LifecycleUnknown, ErrInvalidStoredRecord
}

// ParsePlacementState reads a placement state back from its String form.
func ParsePlacementState(raw string) (PlacementState, error) {
	for s := PlacementSettled; s <= PlacementMigrating; s++ {
		if s.String() == raw {
			return s, nil
		}
	}
	return PlacementUnknown, ErrInvalidStoredRecord
}

// ParseAuthorityPhase reads an authority phase back from its String form.
func ParseAuthorityPhase(raw string) (AuthorityPhase, error) {
	for p := AuthorityCurrent; p <= AuthorityTransferring; p++ {
		if p.String() == raw {
			return p, nil
		}
	}
	return AuthorityUnknown, ErrInvalidStoredRecord
}

// ParseErasureEntryKind reads an erasure entry kind back from its String
// form.
func ParseErasureEntryKind(raw string) (ErasureEntryKind, error) {
	for k := ErasureLegalHold; k <= ErasureTombstone; k++ {
		if k.String() == raw {
			return k, nil
		}
	}
	return 0, ErrInvalidStoredRecord
}

// RehydrateTenantAccount rebuilds a stored account. Both epochs start at one
// and only advance, and the state is one an account can be in.
func RehydrateTenantAccount(scope sk.DataScope, state LifecycleState, residency ResidencyEligibility, tenantEpoch, recoveryAuthEpoch, lastReceiptSequence uint64) (TenantAccount, error) {
	if err := scope.Validate(); err != nil {
		return TenantAccount{}, err
	}
	if _, err := ParseLifecycleState(state.String()); err != nil {
		return TenantAccount{}, err
	}
	if residency.IsZero() || tenantEpoch == 0 || recoveryAuthEpoch == 0 {
		return TenantAccount{}, ErrInvalidStoredRecord
	}
	return TenantAccount{
		scope:        scope,
		state:        state,
		residency:    residency,
		tenantEpoch:  tenantEpoch,
		recoveryAuth: recoveryAuthEpoch,
		lastSequence: lastReceiptSequence,
	}, nil
}

// RehydrateMembership rebuilds a stored membership. A revoked membership keeps
// its grants: revocation ends it without rewriting what it held.
func RehydrateMembership(scope sk.DataScope, subject string, grants sk.GrantSet, version uint64, active bool) (TenantMembership, error) {
	if err := scope.Validate(); err != nil {
		return TenantMembership{}, err
	}
	if strings.TrimSpace(subject) == "" || grants.Len() == 0 || version == 0 {
		return TenantMembership{}, ErrInvalidStoredRecord
	}
	return TenantMembership{scope: scope, subject: subject, grants: grants, version: version, active: active}, nil
}

// RehydratePlacement rebuilds a stored placement. A settled placement has no
// target; one fencing or migrating has both a target cell and a target
// region.
func RehydratePlacement(scope sk.DataScope, cell CellId, region Region, state PlacementState, epoch uint64, targetCell CellId, targetRegion Region) (TenantPlacement, error) {
	if err := scope.Validate(); err != nil {
		return TenantPlacement{}, err
	}
	if _, err := ParsePlacementState(state.String()); err != nil {
		return TenantPlacement{}, err
	}
	if cell.IsZero() || region.IsZero() || epoch == 0 {
		return TenantPlacement{}, ErrInvalidStoredRecord
	}
	settled := state == PlacementSettled
	if settled != (targetCell.IsZero() && targetRegion.IsZero()) || (!settled && (targetCell.IsZero() || targetRegion.IsZero())) {
		return TenantPlacement{}, ErrInvalidStoredRecord
	}
	return TenantPlacement{
		scope: scope, cell: cell, region: region, state: state, epoch: epoch,
		targetCell: targetCell, targetRegion: targetRegion,
	}, nil
}

// RehydrateAuthorityBinding rebuilds a stored binding. A current binding has
// no successor; a transferring one names a successor other than its writer.
func RehydrateAuthorityBinding(scope sk.DataScope, context BoundedContext, writer, incoming WriterId, phase AuthorityPhase, epoch uint64) (TenantAuthorityBinding, error) {
	if err := scope.Validate(); err != nil {
		return TenantAuthorityBinding{}, err
	}
	if _, err := ParseAuthorityPhase(phase.String()); err != nil {
		return TenantAuthorityBinding{}, err
	}
	if context.IsZero() || writer.IsZero() || epoch == 0 {
		return TenantAuthorityBinding{}, ErrInvalidStoredRecord
	}
	switch phase {
	case AuthorityCurrent:
		if !incoming.IsZero() {
			return TenantAuthorityBinding{}, ErrInvalidStoredRecord
		}
	case AuthorityTransferring:
		if incoming.IsZero() || incoming == writer {
			return TenantAuthorityBinding{}, ErrInvalidStoredRecord
		}
	}
	return TenantAuthorityBinding{scope: scope, context: context, writer: writer, incoming: incoming, phase: phase, epoch: epoch}, nil
}

// RehydrateErasureRecord rebuilds a stored erasure record. A tombstoned
// record holds at least its tombstone line.
func RehydrateErasureRecord(scope sk.DataScope, lastSequence uint64, tombstoned bool) (TenantErasureRecord, error) {
	if err := scope.Validate(); err != nil {
		return TenantErasureRecord{}, err
	}
	if tombstoned && lastSequence == 0 {
		return TenantErasureRecord{}, ErrInvalidStoredRecord
	}
	return TenantErasureRecord{scope: scope, lastSequence: lastSequence, tombstoned: tombstoned}, nil
}

// RehydrateErasureEntry rebuilds one stored erasure line, under the bounds
// Append and Tombstone write it with.
func RehydrateErasureEntry(scope sk.DataScope, sequence uint64, kind ErasureEntryKind, subject string) (ErasureEntry, error) {
	if err := scope.Validate(); err != nil {
		return ErasureEntry{}, err
	}
	if _, err := ParseErasureEntryKind(kind.String()); err != nil {
		return ErasureEntry{}, err
	}
	trimmed := strings.TrimSpace(subject)
	if sequence == 0 || trimmed == "" || trimmed != subject || len(trimmed) > MaxJournalSubjectLength {
		return ErasureEntry{}, ErrInvalidStoredRecord
	}
	return ErasureEntry{scope: scope, sequence: sequence, kind: kind, subject: subject}, nil
}
