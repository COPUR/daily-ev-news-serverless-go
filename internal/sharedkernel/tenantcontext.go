package sharedkernel

import (
	"errors"
	"fmt"
)

// CellId is platform-controlled placement metadata. It is routing
// information, never business authority, and never client chosen.
type CellId string

var (
	// ErrAdmissionDenied is returned when Tenant Management did not admit the
	// principal to the tenant.
	ErrAdmissionDenied = errors.New("sharedkernel: tenant admission denied")
	// ErrPrincipalMismatch is returned when an admission decision was issued
	// for a different principal than the one presenting it.
	ErrPrincipalMismatch = errors.New("sharedkernel: admission decision does not match principal")
	// ErrInvalidAdmissionDecision is returned for an incomplete decision.
	ErrInvalidAdmissionDecision = errors.New("sharedkernel: invalid admission decision")
)

// AdmissionDecision is the server-side TenantAccessDecision returned by the
// Tenant Management admission port for one principal and one tenant. It is
// the only source of tenant identity for a TenantContext: a body, path,
// query, header, object key, broker payload or model output never is.
type AdmissionDecision struct {
	// DecisionId identifies the decision for audit.
	DecisionId string
	// Allowed is false for every denial; a zero value denies.
	Allowed bool
	// Subject is set on the actor branch and must equal the presenting actor.
	Subject ActorSubjectId
	// Service is set on the system branch and must equal the presenting
	// service.
	Service ServiceId
	// TenantId is the admitted tenant.
	TenantId TenantId
	// MembershipVersion is present only on the actor branch and must be
	// non-zero there.
	MembershipVersion uint64
	// TenantGrants are the tenant-level grants from the membership; present
	// only on the actor branch.
	TenantGrants GrantSet
	// TenantEpoch, AuthorityEpoch, PlacementEpoch and RecoveryAuthEpoch fence
	// stale contexts after lifecycle, authority, placement or identity
	// recovery changes.
	TenantEpoch       uint64
	AuthorityEpoch    uint64
	PlacementEpoch    uint64
	RecoveryAuthEpoch uint64
	// EntitlementPolicyVersion selects the admission and usage policy.
	EntitlementPolicyVersion uint64
	// CellId is the tenant's current placement.
	CellId CellId
}

// TenantContext is the immutable, request-local proof that a principal was
// admitted to exactly one tenant. It is constructed only by
// NewTenantContext or NewSystemTenantContext and is passed explicitly to
// every tenant-owned command, query, repository method, object reference,
// cache key and model task. The zero value IsZero and grants nothing.
type TenantContext struct {
	scope                    TenantScope
	principal                PrincipalContext
	membershipVersion        uint64
	tenantGrants             GrantSet
	tenantEpoch              uint64
	authorityEpoch           uint64
	placementEpoch           uint64
	recoveryAuthEpoch        uint64
	entitlementPolicyVersion uint64
	cell                     CellId
	decisionId               string
}

func validateDecision(decision AdmissionDecision) (TenantScope, error) {
	if !decision.Allowed {
		return TenantScope{}, ErrAdmissionDenied
	}
	if decision.DecisionId == "" {
		return TenantScope{}, fmt.Errorf("%w: missing decision id", ErrInvalidAdmissionDecision)
	}
	if decision.CellId == "" {
		return TenantScope{}, fmt.Errorf("%w: missing cell", ErrInvalidAdmissionDecision)
	}
	scope, err := NewTenantScope(decision.TenantId)
	if err != nil {
		return TenantScope{}, fmt.Errorf("%w: missing tenant", ErrInvalidAdmissionDecision)
	}
	return scope, nil
}

// NewTenantContext derives a tenant context for an actor from Tenant
// Management's admission decision. The decision must be allowed, complete,
// issued for this exact subject, and carry a non-zero membership version.
func NewTenantContext(actor ActorPrincipal, decision AdmissionDecision) (TenantContext, error) {
	if actor.IsZero() {
		return TenantContext{}, ErrInvalidPrincipal
	}
	scope, err := validateDecision(decision)
	if err != nil {
		return TenantContext{}, err
	}
	if decision.Service != "" || decision.Subject != actor.Subject() {
		return TenantContext{}, ErrPrincipalMismatch
	}
	if decision.MembershipVersion == 0 {
		return TenantContext{}, fmt.Errorf("%w: actor admission requires a membership version", ErrInvalidAdmissionDecision)
	}
	return TenantContext{
		scope:                    scope,
		principal:                actor,
		membershipVersion:        decision.MembershipVersion,
		tenantGrants:             decision.TenantGrants,
		tenantEpoch:              decision.TenantEpoch,
		authorityEpoch:           decision.AuthorityEpoch,
		placementEpoch:           decision.PlacementEpoch,
		recoveryAuthEpoch:        decision.RecoveryAuthEpoch,
		entitlementPolicyVersion: decision.EntitlementPolicyVersion,
		cell:                     decision.CellId,
		decisionId:               decision.DecisionId,
	}, nil
}

// NewSystemTenantContext derives a tenant context for an allowlisted system
// principal. A system principal has no membership and no tenant grants; it
// is authorized by its service, policy version and command family plus the
// current admission decision.
func NewSystemTenantContext(system SystemPrincipal, decision AdmissionDecision) (TenantContext, error) {
	if system.IsZero() {
		return TenantContext{}, ErrInvalidPrincipal
	}
	scope, err := validateDecision(decision)
	if err != nil {
		return TenantContext{}, err
	}
	if decision.Subject != "" || decision.Service != system.Service() {
		return TenantContext{}, ErrPrincipalMismatch
	}
	if decision.MembershipVersion != 0 || decision.TenantGrants.Len() != 0 {
		return TenantContext{}, fmt.Errorf("%w: system admission carries no membership or tenant grants", ErrInvalidAdmissionDecision)
	}
	return TenantContext{
		scope:                    scope,
		principal:                system,
		tenantEpoch:              decision.TenantEpoch,
		authorityEpoch:           decision.AuthorityEpoch,
		placementEpoch:           decision.PlacementEpoch,
		recoveryAuthEpoch:        decision.RecoveryAuthEpoch,
		entitlementPolicyVersion: decision.EntitlementPolicyVersion,
		cell:                     decision.CellId,
		decisionId:               decision.DecisionId,
	}, nil
}

// IsZero reports whether the context was not constructed by a constructor.
func (c TenantContext) IsZero() bool { return !c.scope.IsValid() }

// Scope returns the tenant scope; it is invalid for a zero context.
func (c TenantContext) Scope() TenantScope { return c.scope }

// TenantId returns the admitted tenant.
func (c TenantContext) TenantId() TenantId { return c.scope.TenantId() }

// Principal returns the acting principal.
func (c TenantContext) Principal() PrincipalContext { return c.principal }

// MembershipVersion returns the membership version, 0 on the system branch.
func (c TenantContext) MembershipVersion() uint64 { return c.membershipVersion }

// TenantGrants returns the tenant-level grant set.
func (c TenantContext) TenantGrants() GrantSet { return c.tenantGrants }

// HasGrant reports whether the tenant-level grant is present.
func (c TenantContext) HasGrant(grant Grant) bool { return c.tenantGrants.Has(grant) }

// TenantEpoch returns the lifecycle epoch.
func (c TenantContext) TenantEpoch() uint64 { return c.tenantEpoch }

// AuthorityEpoch returns the authority epoch.
func (c TenantContext) AuthorityEpoch() uint64 { return c.authorityEpoch }

// PlacementEpoch returns the placement epoch.
func (c TenantContext) PlacementEpoch() uint64 { return c.placementEpoch }

// RecoveryAuthEpoch returns the identity-recovery epoch.
func (c TenantContext) RecoveryAuthEpoch() uint64 { return c.recoveryAuthEpoch }

// EntitlementPolicyVersion returns the entitlement policy version.
func (c TenantContext) EntitlementPolicyVersion() uint64 { return c.entitlementPolicyVersion }

// CellId returns the placement cell.
func (c TenantContext) CellId() CellId { return c.cell }

// DecisionId returns the admission decision identifier for audit.
func (c TenantContext) DecisionId() string { return c.decisionId }
