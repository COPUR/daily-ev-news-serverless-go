package sharedkernel

// ScopeKind enumerates the sealed alternatives of a DataScope. The zero value
// is deliberately "unset" so a forgotten scope is a distinguishable state
// rather than an accidental platform read.
type ScopeKind uint8

const (
	scopeUnset ScopeKind = iota
	// ScopeTenant is data owned by exactly one tenant.
	ScopeTenant
	// ScopePlatform is data owned by the platform: reference facts that every
	// tenant may read through an immutable, version-bound reference.
	ScopePlatform
)

// String renders the kind alone, without any tenant identity.
//
// It is separate from DataScope.String because a caller that wants to label
// which kind of scope produced something must be able to do so without
// repeating the tenant in the label. The unset and any unknown kind both render
// as "unset" rather than defaulting to a named kind, so a forgotten scope is
// never presented as a platform read.
func (k ScopeKind) String() string {
	switch k {
	case ScopeTenant:
		return "tenant"
	case ScopePlatform:
		return "platform"
	default:
		return "unset"
	}
}

// DataScope is the sealed sum type TenantScope(TenantId) | PlatformScope.
//
// It is a value, not an interface, so no package outside the shared kernel can
// add a third alternative, and a switch on Kind stays exhaustive.
type DataScope struct {
	kind   ScopeKind
	tenant TenantId
}

// TenantScope scopes data to one tenant.
func TenantScope(id TenantId) DataScope {
	return DataScope{kind: ScopeTenant, tenant: id}
}

// PlatformScope scopes data to the platform. It is not a tenant: a tenant
// transaction never writes platform scope.
func PlatformScope() DataScope {
	return DataScope{kind: ScopePlatform}
}

// Kind reports which alternative this is.
func (s DataScope) Kind() ScopeKind { return s.kind }

// IsTenant reports whether this is a tenant scope with a usable identifier.
func (s DataScope) IsTenant() bool { return s.kind == ScopeTenant && !s.tenant.IsZero() }

// IsPlatform reports whether this is the platform scope.
func (s DataScope) IsPlatform() bool { return s.kind == ScopePlatform }

// TenantId yields the tenant identifier, and false for the platform scope or
// for an unset scope.
func (s DataScope) TenantId() (TenantId, bool) {
	if !s.IsTenant() {
		return TenantId{}, false
	}
	return s.tenant, true
}

// Validate fails closed on a scope nobody set, which is what a caller that
// forgot the parameter produces.
func (s DataScope) Validate() error {
	switch s.kind {
	case ScopeTenant:
		if s.tenant.IsZero() {
			return newError(CodeScopeMissing, "tenant scope carries no tenant id")
		}
		return nil
	case ScopePlatform:
		return nil
	default:
		return newError(CodeScopeMissing, "no data scope was supplied")
	}
}

// Equal compares two scopes. Two different tenants are never equal, and a
// tenant is never equal to the platform. Two unset scopes are never equal
// either: an unset scope identifies nothing, so claiming it matches another
// unset scope would let a forgotten parameter satisfy a scope check.
func (s DataScope) Equal(other DataScope) bool {
	if s.kind != other.kind {
		return false
	}
	switch s.kind {
	case ScopePlatform:
		return true
	case ScopeTenant:
		return s.tenant.Equal(other.tenant)
	default:
		return false
	}
}

// String renders the scope for keys and log attributes. The rendering is
// stable, and none of its forms parse back as a TenantId.
func (s DataScope) String() string {
	switch s.kind {
	case ScopeTenant:
		if s.tenant.IsZero() {
			return "UNSCOPED"
		}
		return "TENANT#" + s.tenant.String()
	case ScopePlatform:
		return "PLATFORM"
	default:
		return "UNSCOPED"
	}
}
