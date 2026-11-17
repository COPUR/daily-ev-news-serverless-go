package sharedkernel

import (
	"strings"
	"time"
)

// Lifecycle is a tenant account's state. A request for a tenant that is not
// active stops before any business code runs.
type Lifecycle string

const (
	LifecycleProvisioning Lifecycle = "provisioning"
	LifecycleActive       Lifecycle = "active"
	LifecycleSuspended    Lifecycle = "suspended"
	LifecycleOffboarding  Lifecycle = "offboarding"
)

// Epochs are monotonic fences. When lifecycle, authority, placement or identity
// recovery changes, the corresponding epoch moves and every context derived
// before it is stale.
type Epochs struct {
	Lifecycle uint64
	Authority uint64
	Placement uint64
	Recovery  uint64
}

// Principal is what authentication proved: which subject is making the request.
// It never says which tenant the subject may act in.
//
// Verified is set only by the token verifier that checked the signature,
// audience and expiry. A Principal that arrives with Verified false is
// indistinguishable from a forgery and is treated as one.
type Principal struct {
	Subject   string
	SessionId string
	Verified  bool
	// Placement is the cell that served this request, as observed by the
	// runtime — not a caller-supplied value.
	Placement string
}

// AdmissionDecision is Tenant Management's server-side answer that a principal
// may act in a tenant now. It is the only source of tenant identity in a
// request.
type AdmissionDecision struct {
	Admitted           bool
	Tenant             TenantId
	Subject            string
	MembershipVersion  uint64
	EntitlementVersion uint64
	Lifecycle          Lifecycle
	Epochs             Epochs
	Placement          string
	DecidedAt          time.Time
	// TenantGrants are the grants the membership carries. Authorization data
	// belongs with the admission decision, which is the only server-side
	// authority; a token-time grant claim is not one.
	TenantGrants GrantSet
}

// SystemService names an allowlisted non-actor caller.
type SystemService string

const (
	ServiceOutboxRelay      SystemService = "outbox-relay"
	ServiceScheduler        SystemService = "scheduler"
	ServiceReconciler       SystemService = "reconciler"
	ServiceRetentionSweeper SystemService = "retention-sweeper"
)

var allowlistedServices = map[SystemService]struct{}{
	ServiceOutboxRelay:      {},
	ServiceScheduler:        {},
	ServiceReconciler:       {},
	ServiceRetentionSweeper: {},
}

// TenantContext is a verified, admitted request context. It is produced only by
// [NewTenantContext] or [NewSystemTenantContext]; the zero value is unusable
// and its scope fails Validate.
type TenantContext struct {
	scope              DataScope
	subject            string
	sessionId          string
	membershipVersion  uint64
	entitlementVersion uint64
	epochs             Epochs
	placement          string
	admittedAt         time.Time
	system             bool
	commandFamily      string
	grants             GrantSet
}

// NewTenantContext derives a request context from a verified principal and an
// admission decision. Every check fails closed, and a rejected call returns the
// unusable zero context so a caller that ignores the error cannot proceed with
// a scope.
//
// maxStaleness bounds how long a decision may be reused. It must be positive:
// caching an admission decision for a whole session would defeat revocation,
// which is the reason the decision exists.
func NewTenantContext(p Principal, d AdmissionDecision, now time.Time, maxStaleness time.Duration) (TenantContext, error) {
	if !p.Verified {
		return TenantContext{}, newError(CodePrincipalUnverified, "principal was not verified by the token verifier")
	}
	if p.Subject == "" {
		return TenantContext{}, newError(CodePrincipalUnverified, "principal carries no subject")
	}
	if !d.Admitted {
		return TenantContext{}, newError(CodeAdmissionDenied, "tenant management did not admit the principal")
	}
	if d.Subject == "" || d.Subject != p.Subject {
		return TenantContext{}, newError(CodeAdmissionDenied, "admission decision was issued for a different subject")
	}
	if d.Tenant.IsZero() {
		return TenantContext{}, newError(CodeAdmissionDenied, "admission decision carries no tenant")
	}
	switch d.Lifecycle {
	case LifecycleActive:
	case LifecycleSuspended, LifecycleOffboarding:
		return TenantContext{}, newError(CodeTenantSuspended, "tenant lifecycle is %s", d.Lifecycle)
	default:
		return TenantContext{}, newError(CodeAdmissionDenied, "tenant lifecycle is not admissible")
	}
	if d.MembershipVersion == 0 {
		return TenantContext{}, newError(CodeMembershipStale, "admission decision carries no membership version")
	}
	if p.Placement != "" && d.Placement != "" && p.Placement != d.Placement {
		return TenantContext{}, newError(CodePlacementMismatch, "request was served by a cell the tenant is not placed in")
	}
	if maxStaleness <= 0 {
		return TenantContext{}, newError(CodeAdmissionStale, "admission staleness bound must be positive")
	}
	age := now.Sub(d.DecidedAt)
	if age < 0 {
		return TenantContext{}, newError(CodeAdmissionStale, "admission decision is dated in the future")
	}
	if age > maxStaleness {
		return TenantContext{}, newError(CodeAdmissionStale, "admission decision is older than the staleness bound")
	}

	return TenantContext{
		scope:              TenantScope(d.Tenant),
		subject:            p.Subject,
		sessionId:          p.SessionId,
		membershipVersion:  d.MembershipVersion,
		entitlementVersion: d.EntitlementVersion,
		epochs:             d.Epochs,
		placement:          d.Placement,
		admittedAt:         d.DecidedAt.UTC(),
		grants:             d.TenantGrants,
	}, nil
}

// NewSystemTenantContext builds a context for an allowlisted service that runs
// outside any request — a relay, a scheduler, a reconciler. The service names
// the scope it intends to act in, so a worker still cannot act scope-lessly.
func NewSystemTenantContext(service SystemService, scope DataScope) (TenantContext, error) {
	if _, ok := allowlistedServices[service]; !ok {
		return TenantContext{}, newError(CodeSystemActorForbidden, "service is not on the system actor allowlist")
	}
	if err := scope.Validate(); err != nil {
		return TenantContext{}, err
	}
	return TenantContext{scope: scope, subject: string(service), system: true}, nil
}

// NewSystemTenantContextWithFamily builds a system context for an allowlisted
// service confined to one admitted command family. It fails closed on an empty
// command family, leaving [NewSystemTenantContext] as the explicit legacy path
// for family-less system callers.
func NewSystemTenantContextWithFamily(service SystemService, scope DataScope, commandFamily string) (TenantContext, error) {
	ctx, err := NewSystemTenantContext(service, scope)
	if err != nil {
		return TenantContext{}, err
	}
	family := strings.TrimSpace(commandFamily)
	if family == "" {
		return TenantContext{}, newError(CodeSystemActorForbidden, "system command family is required")
	}
	ctx.commandFamily = family
	return ctx, nil
}

// Scope is the data scope every port call made under this context must carry.
func (c TenantContext) Scope() DataScope { return c.scope }

// TenantId yields the admitted tenant, and false under the platform scope.
func (c TenantContext) TenantId() (TenantId, bool) { return c.scope.TenantId() }

// Subject is the verified subject, or the service name for a system context.
func (c TenantContext) Subject() string { return c.subject }

// SessionId is the verified session, empty for a system context.
func (c TenantContext) SessionId() string { return c.sessionId }

// MembershipVersion is the version the context was admitted under.
func (c TenantContext) MembershipVersion() uint64 { return c.membershipVersion }

// EntitlementVersion is the entitlement policy version the context was admitted
// under; a command names it so a later policy change cannot be applied
// retroactively.
func (c TenantContext) EntitlementVersion() uint64 { return c.entitlementVersion }

// Epochs are the fences this context was derived under.
func (c TenantContext) Epochs() Epochs { return c.epochs }

// Placement is routing metadata, never business authority.
func (c TenantContext) Placement() string { return c.placement }

// AdmittedAt is when Tenant Management decided.
func (c TenantContext) AdmittedAt() time.Time { return c.admittedAt }

// IsSystem reports an allowlisted service rather than an actor.
func (c TenantContext) IsSystem() bool { return c.system }

// CommandFamily returns the command family the system context was admitted for,
// or empty for membership contexts, zero contexts, and legacy family-less
// system contexts.
func (c TenantContext) CommandFamily() string {
	if !c.system {
		return ""
	}
	return c.commandFamily
}

// IsZero reports the unusable zero context.
func (c TenantContext) IsZero() bool { return c.scope.Kind() == scopeUnset && c.subject == "" }

// TenantGrants returns the grants the admitted membership carries. A system
// context has none.
func (c TenantContext) TenantGrants() GrantSet { return c.grants }

// HasGrant reports whether the admitted membership carries the grant. A zero
// context, and a system context, carry none.
func (c TenantContext) HasGrant(grant Grant) bool { return c.grants.Has(grant) }

// AssertTenant checks a tenant value that arrived as data — a path segment, a
// header, a body field, an object key, a broker attribute — against the
// admitted context. It can only ever reject; it never grants.
func (c TenantContext) AssertTenant(asserted string) error {
	if asserted == "" {
		return newError(CodeScopeMismatch, "no tenant was asserted")
	}
	parsed, err := ParseTenantId(asserted)
	if err != nil {
		return newError(CodeScopeMismatch, "asserted tenant is not a well-formed tenant id")
	}
	admitted, ok := c.scope.TenantId()
	if !ok {
		return newError(CodeScopeMismatch, "context carries no tenant to assert against")
	}
	if !parsed.Equal(admitted) {
		return newError(CodeScopeMismatch, "asserted tenant does not match the admitted tenant")
	}
	return nil
}

// AssertScope checks that a scope carried by queued, retried or batched work
// matches this context. An application batch never mixes scopes.
func (c TenantContext) AssertScope(scope DataScope) error {
	if err := scope.Validate(); err != nil {
		return newError(CodeScopeMismatch, "work carries no usable scope")
	}
	if err := c.scope.Validate(); err != nil {
		return newError(CodeScopeMismatch, "context carries no usable scope")
	}
	if !c.scope.Equal(scope) {
		return newError(CodeScopeMismatch, "work scope does not match the context scope")
	}
	return nil
}

// EnsureMembershipCurrent rejects a context admitted under a membership version
// that has since moved: a token that was genuine a minute ago is not authority
// now.
func (c TenantContext) EnsureMembershipCurrent(current uint64) error {
	if c.membershipVersion < current {
		return newError(CodeMembershipStale, "context was admitted under a superseded membership version")
	}
	return nil
}

// EnsureEpochsCurrent rejects a context derived before any fence moved.
func (c TenantContext) EnsureEpochsCurrent(current Epochs) error {
	switch {
	case c.epochs.Lifecycle != current.Lifecycle:
		return newError(CodeAdmissionStale, "lifecycle epoch has moved since admission")
	case c.epochs.Authority != current.Authority:
		return newError(CodeAdmissionStale, "authority epoch has moved since admission")
	case c.epochs.Placement != current.Placement:
		return newError(CodeAdmissionStale, "placement epoch has moved since admission")
	case c.epochs.Recovery != current.Recovery:
		return newError(CodeAdmissionStale, "recovery epoch has moved since admission")
	}
	return nil
}
