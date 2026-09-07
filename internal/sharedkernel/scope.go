package sharedkernel

import "errors"

// ErrInvalidScope is returned when a scope is zero or malformed. A zero scope
// never grants authority and every consumer fails closed on it.
var ErrInvalidScope = errors.New("sharedkernel: invalid data scope")

// ScopeKind discriminates the two closed data scopes.
type ScopeKind uint8

const (
	// ScopeKindTenant is TenantScope(TenantId).
	ScopeKindTenant ScopeKind = iota + 1
	// ScopeKindPlatform is PlatformScope: reference facts owned by the
	// platform (EPDK observations, approved public sources, glossary).
	ScopeKindPlatform
)

func (k ScopeKind) String() string {
	switch k {
	case ScopeKindTenant:
		return "tenant"
	case ScopeKindPlatform:
		return "platform"
	default:
		return "invalid"
	}
}

// DataScope says what authority is read or changed: exactly one tenant, or
// the platform. There is no null, default, "global", "public" or fabricated
// platform tenant; the interface is sealed so no third implementation exists.
type DataScope interface {
	Kind() ScopeKind
	String() string
	sealedScope()
}

// TenantScope is the scope of one tenant's data.
type TenantScope struct {
	id TenantId
}

// NewTenantScope builds a tenant scope from a non-zero TenantId.
func NewTenantScope(id TenantId) (TenantScope, error) {
	if id.IsZero() {
		return TenantScope{}, ErrInvalidScope
	}
	return TenantScope{id: id}, nil
}

// TenantId returns the owning tenant.
func (s TenantScope) TenantId() TenantId { return s.id }

// Kind returns ScopeKindTenant, or 0 for the invalid zero value.
func (s TenantScope) Kind() ScopeKind {
	if s.id.IsZero() {
		return 0
	}
	return ScopeKindTenant
}

// IsValid reports whether the scope names a tenant.
func (s TenantScope) IsValid() bool { return !s.id.IsZero() }

func (s TenantScope) String() string {
	if s.id.IsZero() {
		return "invalid"
	}
	return "tenant:" + s.id.String()
}

func (TenantScope) sealedScope() {}

// PlatformScope is the distinct scope of platform-owned reference facts. It
// is not a tenant and never shares a key space, cache, transaction or event
// partition with tenant data.
type PlatformScope struct {
	valid bool
}

// NewPlatformScope returns the platform scope. The zero PlatformScope{} is
// invalid so that an uninitialised field can never read platform data.
func NewPlatformScope() PlatformScope { return PlatformScope{valid: true} }

// Kind returns ScopeKindPlatform, or 0 for the invalid zero value.
func (s PlatformScope) Kind() ScopeKind {
	if !s.valid {
		return 0
	}
	return ScopeKindPlatform
}

// IsValid reports whether the value was constructed with NewPlatformScope.
func (s PlatformScope) IsValid() bool { return s.valid }

func (s PlatformScope) String() string {
	if !s.valid {
		return "invalid"
	}
	return "platform"
}

func (PlatformScope) sealedScope() {}

// ValidateScope fails closed on nil, zero or unknown scopes.
func ValidateScope(scope DataScope) error {
	switch s := scope.(type) {
	case TenantScope:
		if !s.IsValid() {
			return ErrInvalidScope
		}
		return nil
	case PlatformScope:
		if !s.IsValid() {
			return ErrInvalidScope
		}
		return nil
	default:
		return ErrInvalidScope
	}
}

// SameScope reports whether two scopes are identical. An invalid scope is
// never the same as anything, including itself.
func SameScope(a, b DataScope) bool {
	if ValidateScope(a) != nil || ValidateScope(b) != nil {
		return false
	}
	if a.Kind() != b.Kind() {
		return false
	}
	if a.Kind() == ScopeKindPlatform {
		return true
	}
	return a.(TenantScope).TenantId().Equal(b.(TenantScope).TenantId())
}
