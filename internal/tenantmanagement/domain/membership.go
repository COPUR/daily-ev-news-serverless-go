package domain

import (
	"errors"
	"strings"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// ErrInvalidMembership rejects a membership without a subject or without
// grants. A membership that grants nothing is not a membership; it is a
// revocation written the wrong way round.
var ErrInvalidMembership = errors.New("tenantmanagement: invalid membership")

// TenantMembership binds one subject to one tenant with a set of grants. It
// is the only thing in the platform that says a subject belongs anywhere:
// admission asks this aggregate and nothing else.
//
// The version is monotonic across every change, revocation included, because
// a context is fenced by comparing the membership version it was issued with
// against the current one. A change that left the version alone would leave
// an old context looking current.
type TenantMembership struct {
	scope   sk.DataScope
	subject string
	grants  sk.GrantSet
	version uint64
	active  bool
}

// GrantMembership creates an active membership at version 1.
func GrantMembership(scope sk.DataScope, subject string, grants sk.GrantSet) (TenantMembership, error) {
	if err := scope.Validate(); err != nil {
		return TenantMembership{}, err
	}
	if strings.TrimSpace(string(subject)) == "" {
		return TenantMembership{}, ErrInvalidMembership
	}
	if grants.Len() == 0 {
		return TenantMembership{}, ErrInvalidMembership
	}
	return TenantMembership{
		scope:   scope,
		subject: subject,
		grants:  grants,
		version: 1,
		active:  true,
	}, nil
}

// Scope returns the membership's DataScope.
func (m TenantMembership) Scope() sk.DataScope { return m.scope }

// TenantScope returns the owning scope in its concrete type.
func (m TenantMembership) TenantScope() sk.DataScope { return m.scope }

// Subject returns the bound subject.
func (m TenantMembership) Subject() string { return m.subject }

// Grants returns the tenant-level grants.
func (m TenantMembership) Grants() sk.GrantSet { return m.grants }

// Version returns the monotonic membership version.
func (m TenantMembership) Version() uint64 { return m.version }

// IsActive reports whether the membership has not been revoked.
func (m TenantMembership) IsActive() bool { return m.active && m.scope.Validate() == nil }

// Binds reports whether this membership admits exactly this subject to
// exactly this tenant. It is the question admission asks, and it answers no
// to every near miss: the same subject in another tenant, another subject in
// this one, and any revoked or uninitialised membership.
func (m TenantMembership) Binds(subject string, scope sk.DataScope) bool {
	return m.IsActive() && m.subject == subject && m.scope.Equal(scope)
}

// ChangeGrants replaces the grants and advances the version.
func (m TenantMembership) ChangeGrants(grants sk.GrantSet) (TenantMembership, error) {
	if err := m.scope.Validate(); err != nil {
		return TenantMembership{}, err
	}
	if grants.Len() == 0 {
		return TenantMembership{}, ErrInvalidMembership
	}
	m.grants = grants
	m.version++
	return m, nil
}

// Revoke ends the membership and advances the version. Revoking an already
// revoked membership advances it again, so a context issued between the two
// attempts is fenced by either.
func (m TenantMembership) Revoke() TenantMembership {
	m.active = false
	m.version++
	return m
}
