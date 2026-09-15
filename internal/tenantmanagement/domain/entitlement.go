package domain

import (
	"errors"
	"sort"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Errors for entitlements and reservations.
var (
	// ErrInvalidEntitlement rejects a profile without a version, a budget
	// reference or any entitlement, and a revision that moves backwards.
	ErrInvalidEntitlement = errors.New("tenantmanagement: invalid entitlement profile")
	// ErrFeatureNotEntitled rejects work for a feature the profile does not
	// list. Absence is a refusal, never an unlimited allowance.
	ErrFeatureNotEntitled = errors.New("tenantmanagement: feature is not entitled")
	// ErrQuotaExceeded rejects an amount above the feature's quota, and a
	// settlement above what was reserved.
	ErrQuotaExceeded = errors.New("tenantmanagement: quota exceeded")
)

// FeatureKey names one entitled capability, for example "acquisition-runs".
type FeatureKey struct {
	value string
}

// ParseFeatureKey canonicalises and validates a feature key.
func ParseFeatureKey(raw string) (FeatureKey, error) {
	value, ok := parseSlug(raw, maxNameLength)
	if !ok {
		return FeatureKey{}, ErrInvalidEntitlement
	}
	return FeatureKey{value: value}, nil
}

// String returns the canonical key.
func (f FeatureKey) String() string { return f.value }

// IsZero reports whether the key was never parsed.
func (f FeatureKey) IsZero() bool { return f.value == "" }

// Equal compares two keys by canonical value.
func (f FeatureKey) Equal(other FeatureKey) bool { return f.value == other.value }

// BudgetPolicyRef names the budget policy a tenant's spend is governed by.
//
// It is a reference and not an amount. The money lives in the policy the
// reference names, which is reviewed and versioned on its own; carrying a
// figure here would make this aggregate a second authority on what a tenant
// may spend.
type BudgetPolicyRef struct {
	value string
}

// ParseBudgetPolicyRef canonicalises and validates a budget reference.
func ParseBudgetPolicyRef(raw string) (BudgetPolicyRef, error) {
	value, ok := parseSlug(raw, maxNameLength)
	if !ok {
		return BudgetPolicyRef{}, ErrInvalidEntitlement
	}
	return BudgetPolicyRef{value: value}, nil
}

// String returns the canonical reference.
func (b BudgetPolicyRef) String() string { return b.value }

// IsZero reports whether the reference was never parsed.
func (b BudgetPolicyRef) IsZero() bool { return b.value == "" }

// Equal compares two references by canonical value.
func (b BudgetPolicyRef) Equal(other BudgetPolicyRef) bool { return b.value == other.value }

// EntitlementProfile is what one tenant is approved to do and how much of it:
// the entitled features with their quotas, the budget policy governing spend,
// and the policy version an admission decision carries.
//
// A feature the profile does not list is not entitled. The absence of a quota
// is a refusal and never an unlimited allowance, which is what stops a
// missing row from becoming a way to bypass fairness (P-19).
type EntitlementProfile struct {
	scope   sk.DataScope
	version uint64
	budget  BudgetPolicyRef
	quotas  map[FeatureKey]uint64
}

// GrantEntitlements builds a profile. The quota table is copied, so a caller
// cannot edit the profile after it is built.
func GrantEntitlements(scope sk.DataScope, version uint64, budget BudgetPolicyRef, quotas map[FeatureKey]uint64) (EntitlementProfile, error) {
	if err := scope.Validate(); err != nil {
		return EntitlementProfile{}, err
	}
	if version == 0 || budget.IsZero() || len(quotas) == 0 {
		return EntitlementProfile{}, ErrInvalidEntitlement
	}
	copied := make(map[FeatureKey]uint64, len(quotas))
	for feature, quota := range quotas {
		if feature.IsZero() || quota == 0 {
			return EntitlementProfile{}, ErrInvalidEntitlement
		}
		copied[feature] = quota
	}
	return EntitlementProfile{scope: scope, version: version, budget: budget, quotas: copied}, nil
}

// Scope returns the profile's DataScope.
func (p EntitlementProfile) Scope() sk.DataScope { return p.scope }

// TenantScope returns the owning scope in its concrete type.
func (p EntitlementProfile) TenantScope() sk.DataScope { return p.scope }

// PolicyVersion returns the version an admission decision carries.
func (p EntitlementProfile) PolicyVersion() uint64 { return p.version }

// BudgetPolicy returns the budget policy reference.
func (p EntitlementProfile) BudgetPolicy() BudgetPolicyRef { return p.budget }

// Permits reports whether the feature is entitled at all.
func (p EntitlementProfile) Permits(feature FeatureKey) bool {
	if feature.IsZero() {
		return false
	}
	_, listed := p.quotas[feature]
	return listed
}

// QuotaFor returns the feature's quota, and false when it is not entitled.
func (p EntitlementProfile) QuotaFor(feature FeatureKey) (uint64, bool) {
	quota, listed := p.quotas[feature]
	return quota, listed
}

// Features returns the entitled features in sorted order.
func (p EntitlementProfile) Features() []FeatureKey {
	out := make([]FeatureKey, 0, len(p.quotas))
	for feature := range p.quotas {
		out = append(out, feature)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].value < out[j].value })
	return out
}

// PermitsAmount checks one request against the profile: the feature must be
// entitled and the amount must not exceed its quota. Zero is not a request.
func (p EntitlementProfile) PermitsAmount(feature FeatureKey, amount uint64) error {
	if amount == 0 {
		return ErrInvalidReservation
	}
	quota, listed := p.QuotaFor(feature)
	if !listed {
		return ErrFeatureNotEntitled
	}
	if amount > quota {
		return ErrQuotaExceeded
	}
	return nil
}

// Revise replaces the entitlements and moves the policy version forward. The
// version only ever increases, because it is what an admission decision
// carries and what a stale decision is fenced by.
func (p EntitlementProfile) Revise(version uint64, budget BudgetPolicyRef, quotas map[FeatureKey]uint64) (EntitlementProfile, error) {
	if version <= p.version {
		return EntitlementProfile{}, ErrInvalidEntitlement
	}
	return GrantEntitlements(p.scope, version, budget, quotas)
}
