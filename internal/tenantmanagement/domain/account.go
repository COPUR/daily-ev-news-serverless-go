package domain

import (
	"errors"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Errors for the account lifecycle.
var (
	// ErrInvalidLifecycleTransition rejects a transition that is not legal
	// from the account's current state.
	ErrInvalidLifecycleTransition = errors.New("tenantmanagement: invalid lifecycle transition")
	// ErrReceiptKindMismatch rejects a receipt issued for a different gate.
	// A receipt opens the gate it was issued for and no other.
	ErrReceiptKindMismatch = errors.New("tenantmanagement: security receipt is for another gate")
	// ErrReceiptOutOfSequence rejects a receipt at or below the last one
	// applied, so a replayed receipt cannot reopen a gate.
	ErrReceiptOutOfSequence = errors.New("tenantmanagement: security receipt is out of sequence")
	// ErrReceiptScopeMismatch rejects a receipt issued in another tenant's
	// scope. Sequences are per tenant, so this is what the sequence check
	// cannot catch on its own.
	ErrReceiptScopeMismatch = errors.New("tenantmanagement: security receipt was issued for another tenant")
)

// LifecycleState is the tenant account's position in its lifecycle. The
// states and their spellings are the Pool document's, section 4.
type LifecycleState uint8

const (
	// LifecycleUnknown is the zero value: not a state an account can be in.
	LifecycleUnknown LifecycleState = iota
	// LifecycleProvisioning is the account before it has ever been active.
	LifecycleProvisioning
	// LifecycleActive is the only state that admits a principal.
	LifecycleActive
	// LifecycleStartReceiptPending is a requested suspension waiting for its
	// start fence. Neither suspending nor a context fence is reachable
	// before that receipt.
	LifecycleStartReceiptPending
	// LifecycleSuspending is the suspension in progress.
	LifecycleSuspending
	// LifecycleFinalSecurityReceiptPending waits for the separate final
	// negative receipt.
	LifecycleFinalSecurityReceiptPending
	// LifecycleSuspended admits nobody and is the branch point for
	// reactivation or offboarding.
	LifecycleSuspended
	// LifecycleReactivating is the explicit path back to active.
	LifecycleReactivating
	// LifecycleOffboardingRequested begins the terminal path.
	LifecycleOffboardingRequested
	// LifecycleFencing closes the tenant to new work.
	LifecycleFencing
	// LifecycleErasureStartReceiptPending waits for the erasure start fence
	// before anything destructive may begin.
	LifecycleErasureStartReceiptPending
	// LifecycleExportPending is the export window.
	LifecycleExportPending
	// LifecycleDeleting is the erasure itself.
	LifecycleDeleting
	// LifecycleVerifying checks that erasure completed.
	LifecycleVerifying
	// LifecycleTerminalReceiptPending waits for the terminal intent receipt.
	LifecycleTerminalReceiptPending
	// LifecycleTombstoned is terminal and irreversible.
	LifecycleTombstoned
)

func (s LifecycleState) String() string {
	switch s {
	case LifecycleProvisioning:
		return "provisioning"
	case LifecycleActive:
		return "active"
	case LifecycleStartReceiptPending:
		return "lifecycle_start_receipt_pending"
	case LifecycleSuspending:
		return "suspending"
	case LifecycleFinalSecurityReceiptPending:
		return "final_security_receipt_pending"
	case LifecycleSuspended:
		return "suspended"
	case LifecycleReactivating:
		return "reactivating"
	case LifecycleOffboardingRequested:
		return "offboarding_requested"
	case LifecycleFencing:
		return "fencing"
	case LifecycleErasureStartReceiptPending:
		return "start_receipt_pending"
	case LifecycleExportPending:
		return "export_pending"
	case LifecycleDeleting:
		return "deleting"
	case LifecycleVerifying:
		return "verifying"
	case LifecycleTerminalReceiptPending:
		return "terminal_receipt_pending"
	case LifecycleTombstoned:
		return "tombstoned"
	default:
		return "unknown"
	}
}

// TenantAccount is the authority on whether a tenant exists and may be
// admitted to. Everything else in the platform reads that answer; nothing
// else decides it.
//
// It is a value: every transition returns a new account, and every transition
// advances the tenant epoch. That epoch is what fences a context issued
// before the change, so a caller holding a TenantContext from one instant
// cannot use it across a suspension by construction rather than by
// convention.
type TenantAccount struct {
	scope        sk.DataScope
	state        LifecycleState
	residency    ResidencyEligibility
	tenantEpoch  uint64
	recoveryAuth uint64
	lastSequence uint64
}

// ProvisionAccount creates an account in provisioning. It is not admissible
// and no business scope exists for it until it is activated.
//
// It carries no entitlement policy version. That fact belongs to
// EntitlementProfile, and an account that also held it would be a second
// authority on what a tenant is approved for (P-01).
func ProvisionAccount(scope sk.DataScope, residency ResidencyEligibility) (TenantAccount, error) {
	if err := scope.Validate(); err != nil {
		return TenantAccount{}, err
	}
	if residency.IsZero() {
		return TenantAccount{}, ErrInvalidResidency
	}
	return TenantAccount{
		scope:        scope,
		state:        LifecycleProvisioning,
		residency:    residency,
		tenantEpoch:  1,
		recoveryAuth: 1,
	}, nil
}

// Scope returns the account's DataScope.
func (a TenantAccount) Scope() sk.DataScope { return a.scope }

// TenantScope returns the owning scope in its concrete type.
func (a TenantAccount) TenantScope() sk.DataScope { return a.scope }

// TenantId returns the tenant this account is for. An account is never
// constructed without a valid tenant scope, so the scope's optional answer is
// always present here.
func (a TenantAccount) TenantId() sk.TenantId {
	id, _ := a.scope.TenantId()
	return id
}

// State returns the lifecycle position.
func (a TenantAccount) State() LifecycleState { return a.state }

// Residency returns the eligible regions.
func (a TenantAccount) Residency() ResidencyEligibility { return a.residency }

// TenantEpoch returns the epoch that fences contexts issued before the last
// lifecycle transition.
func (a TenantAccount) TenantEpoch() uint64 { return a.tenantEpoch }

// RecoveryAuthEpoch returns the epoch that fences tokens issued before the
// last identity recovery. It is separate from the lifecycle epoch, because a
// recovery is not a suspension and must not read as one.
func (a TenantAccount) RecoveryAuthEpoch() uint64 { return a.recoveryAuth }

// RecoverIdentity advances the recovery-auth epoch, invalidating every token
// issued before it. It is an act on a living tenant and moves no lifecycle
// state.
func (a TenantAccount) RecoverIdentity() (TenantAccount, error) {
	if a.state != LifecycleActive {
		return TenantAccount{}, ErrInvalidLifecycleTransition
	}
	a.recoveryAuth++
	return a, nil
}

// LastReceiptSequence returns the highest receipt sequence applied.
func (a TenantAccount) LastReceiptSequence() uint64 { return a.lastSequence }

// IsTombstoned reports whether the account reached its terminal state.
func (a TenantAccount) IsTombstoned() bool { return a.state == LifecycleTombstoned }

// MayAdmit reports whether a principal may be admitted to this tenant. Only
// active answers yes; every other state, the zero account included, fails
// closed (Pool section 3, rule 4).
func (a TenantAccount) MayAdmit() bool { return a.state == LifecycleActive }

// Activate completes provisioning.
func (a TenantAccount) Activate() (TenantAccount, error) {
	return a.advance(LifecycleProvisioning, LifecycleActive)
}

// RequestSuspension opens a suspension. It does not suspend: the account
// waits for its start fence, because neither suspending nor a context fence
// is reachable before that receipt.
func (a TenantAccount) RequestSuspension() (TenantAccount, error) {
	return a.advance(LifecycleActive, LifecycleStartReceiptPending)
}

// ApplyLifecycleStartFence consumes the start fence and begins suspending.
func (a TenantAccount) ApplyLifecycleStartFence(receipt SecurityReceipt) (TenantAccount, error) {
	return a.advanceOnReceipt(LifecycleStartReceiptPending, LifecycleSuspending, ReceiptLifecycleStartFence, receipt)
}

// BeginFinalSecurityCheck moves a suspending account to wait for its separate
// final negative receipt.
func (a TenantAccount) BeginFinalSecurityCheck() (TenantAccount, error) {
	return a.advance(LifecycleSuspending, LifecycleFinalSecurityReceiptPending)
}

// ApplySecurityNegative consumes the final negative receipt. It is the only
// way to reach suspended.
func (a TenantAccount) ApplySecurityNegative(receipt SecurityReceipt) (TenantAccount, error) {
	return a.advanceOnReceipt(LifecycleFinalSecurityReceiptPending, LifecycleSuspended, ReceiptSecurityNegative, receipt)
}

// RequestReactivation begins the explicit path back from suspended.
func (a TenantAccount) RequestReactivation() (TenantAccount, error) {
	return a.advance(LifecycleSuspended, LifecycleReactivating)
}

// CompleteReactivation returns the account to active.
func (a TenantAccount) CompleteReactivation() (TenantAccount, error) {
	return a.advance(LifecycleReactivating, LifecycleActive)
}

// RequestOffboarding begins the terminal path. It is reachable from suspended
// only: a tenant is never offboarded straight from service.
func (a TenantAccount) RequestOffboarding() (TenantAccount, error) {
	return a.advance(LifecycleSuspended, LifecycleOffboardingRequested)
}

// BeginFencing closes the tenant to new work.
func (a TenantAccount) BeginFencing() (TenantAccount, error) {
	return a.advance(LifecycleOffboardingRequested, LifecycleFencing)
}

// AwaitErasureStartFence waits for the receipt that gates destructive
// progress.
func (a TenantAccount) AwaitErasureStartFence() (TenantAccount, error) {
	return a.advance(LifecycleFencing, LifecycleErasureStartReceiptPending)
}

// ApplyErasureStartFence consumes the erasure start fence and opens export.
func (a TenantAccount) ApplyErasureStartFence(receipt SecurityReceipt) (TenantAccount, error) {
	return a.advanceOnReceipt(LifecycleErasureStartReceiptPending, LifecycleExportPending, ReceiptErasureStartFence, receipt)
}

// BeginDeletion starts erasure once export has finished.
func (a TenantAccount) BeginDeletion() (TenantAccount, error) {
	return a.advance(LifecycleExportPending, LifecycleDeleting)
}

// BeginVerification checks that erasure completed.
func (a TenantAccount) BeginVerification() (TenantAccount, error) {
	return a.advance(LifecycleDeleting, LifecycleVerifying)
}

// AwaitTerminalIntent waits for the receipt that gates the tombstone.
func (a TenantAccount) AwaitTerminalIntent() (TenantAccount, error) {
	return a.advance(LifecycleVerifying, LifecycleTerminalReceiptPending)
}

// ApplyErasureTerminalIntent consumes the terminal intent receipt and
// tombstones the tenant. The tombstone is appended, never a rewrite: no
// transition leaves it.
func (a TenantAccount) ApplyErasureTerminalIntent(receipt SecurityReceipt) (TenantAccount, error) {
	return a.advanceOnReceipt(LifecycleTerminalReceiptPending, LifecycleTombstoned, ReceiptErasureTerminalIntent, receipt)
}

// advance performs an ungated transition and fences the previous epoch.
func (a TenantAccount) advance(from, to LifecycleState) (TenantAccount, error) {
	if a.state != from {
		return TenantAccount{}, ErrInvalidLifecycleTransition
	}
	a.state = to
	a.tenantEpoch++
	return a, nil
}

// advanceOnReceipt performs a transition that a receipt gates. The kind must
// match the gate and the sequence must exceed every receipt already applied,
// so neither a receipt for another gate nor a replayed one opens this one.
func (a TenantAccount) advanceOnReceipt(from, to LifecycleState, required ReceiptKind, receipt SecurityReceipt) (TenantAccount, error) {
	if a.state != from {
		return TenantAccount{}, ErrInvalidLifecycleTransition
	}
	if receipt.IsZero() {
		return TenantAccount{}, ErrInvalidReceipt
	}
	if receipt.Kind() != required {
		return TenantAccount{}, ErrReceiptKindMismatch
	}
	if !receipt.Scope().Equal(a.scope) {
		return TenantAccount{}, ErrReceiptScopeMismatch
	}
	if receipt.Sequence() <= a.lastSequence {
		return TenantAccount{}, ErrReceiptOutOfSequence
	}
	a.state = to
	a.lastSequence = receipt.Sequence()
	a.tenantEpoch++
	return a, nil
}

// KernelLifecycle projects the account's fifteen-state lifecycle onto the four
// coarse states the shared kernel puts on an admission decision.
//
// The projection is deliberately lossy and deliberately conservative. The
// kernel only needs to know whether a context may be built, so every state
// that is not plainly active collapses onto the nearest refusing state: each
// step of a suspension reads as suspended, and every step of the terminal path
// — fencing, export, erasure, verification and the tombstone itself — reads as
// offboarding. LifecycleUnknown maps to the empty lifecycle, which the kernel
// treats as inadmissible rather than as any named state, so a zero account
// cannot be projected into one that admits.
func (a TenantAccount) KernelLifecycle() sk.Lifecycle {
	switch a.state {
	case LifecycleProvisioning:
		return sk.LifecycleProvisioning
	case LifecycleActive:
		return sk.LifecycleActive
	case LifecycleStartReceiptPending,
		LifecycleSuspending,
		LifecycleFinalSecurityReceiptPending,
		LifecycleSuspended,
		LifecycleReactivating:
		return sk.LifecycleSuspended
	case LifecycleOffboardingRequested,
		LifecycleFencing,
		LifecycleErasureStartReceiptPending,
		LifecycleExportPending,
		LifecycleDeleting,
		LifecycleVerifying,
		LifecycleTerminalReceiptPending,
		LifecycleTombstoned:
		return sk.LifecycleOffboarding
	default:
		return sk.Lifecycle("")
	}
}
