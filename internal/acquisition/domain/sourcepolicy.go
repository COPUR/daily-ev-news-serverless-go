package domain

import (
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Subscription binds a tenant's policy to an exact version of a platform
// definition.
//
// It binds the version, not just the identity, so that changing a platform
// definition never silently changes what a tenant agreed to collect. A tenant
// re-subscribes deliberately, which is the moment someone looks at what
// changed.
type Subscription struct {
	definition PlatformSourceDefinitionId
	version    uint64
}

// NewSubscription binds an exact definition version.
func NewSubscription(id PlatformSourceDefinitionId, version uint64) (Subscription, error) {
	if id.IsZero() || version == 0 {
		return Subscription{}, newError(CodeSubscriptionStale,
			"a subscription binds an exact platform definition and version")
	}
	return Subscription{definition: id, version: version}, nil
}

func (s Subscription) Definition() PlatformSourceDefinitionId { return s.definition }
func (s Subscription) Version() uint64                        { return s.version }
func (s Subscription) IsZero() bool                           { return s.definition.IsZero() }

// Matches reports whether the subscription still names this exact definition
// version. A definition that has moved on does not match, and a run under a
// stale subscription is refused rather than run against something the tenant
// did not agree to.
func (s Subscription) Matches(d *PlatformSourceDefinition) bool {
	return !s.IsZero() && d != nil && s.definition.String() == d.Id().String() && s.version == d.Version()
}

// SourcePolicy is a tenant's decision to collect from one source.
//
// It is either private, carrying its own endpoint and promises, or a
// subscription to a platform definition. Both shapes are tenant-owned: the
// decision to collect, and the obligation that comes with it, belong to the
// tenant whose platform does the collecting.
type SourcePolicy struct {
	scope        sk.DataScope
	id           SourcePolicyId
	key          SourceKey
	method       Method
	endpoint     Endpoint
	sourceType   SourceType
	compliance   Compliance
	subscription Subscription
	language     SourceLanguage
	enabled      bool
	version      uint64
	createdAt    time.Time
	updatedAt    time.Time
}

// RegisterPrivateSourcePolicy records a tenant's own source. It starts
// disabled: a policy existing is not a decision to collect.
func RegisterPrivateSourcePolicy(
	scope sk.DataScope, id SourcePolicyId, key SourceKey, method Method,
	endpoint Endpoint, sourceType SourceType, compliance Compliance, now time.Time, opts ...SourceOption,
) (*SourcePolicy, []Event, error) {
	if err := requireTenantScope(scope); err != nil {
		return nil, nil, err
	}
	if id.IsZero() || key.IsZero() || endpoint.IsZero() || compliance.IsZero() {
		return nil, nil, newError(CodeInvalidId, "a source policy needs an id, key, endpoint and compliance")
	}
	if _, err := ParseMethod(string(method)); err != nil {
		return nil, nil, err
	}
	if _, err := ParseSourceType(string(sourceType)); err != nil {
		return nil, nil, err
	}
	at := now.UTC()
	p := &SourcePolicy{
		scope: scope, id: id, key: key, method: method, endpoint: endpoint,
		sourceType: sourceType, compliance: compliance, language: applySourceOptions(opts).language,
		enabled: false, version: 1, createdAt: at, updatedAt: at,
	}
	return p, []Event{SourcePolicyRegistered{
		eventBase: p.base(EventSourcePolicyRegistered, at),
		Key:       key, Method: method,
	}}, nil
}

// SubscribeToPlatformSource records a tenant's subscription to an exact
// version of a platform definition. The tenant inherits the definition's
// method, endpoint, language and promises; it does not restate them, because
// restating them is how the two drift apart.
func SubscribeToPlatformSource(
	scope sk.DataScope, id SourcePolicyId, d *PlatformSourceDefinition, now time.Time,
) (*SourcePolicy, []Event, error) {
	if err := requireTenantScope(scope); err != nil {
		return nil, nil, err
	}
	if id.IsZero() || d == nil {
		return nil, nil, newError(CodeInvalidId, "a subscription needs a policy id and a definition")
	}
	if !d.Scope().IsPlatform() {
		return nil, nil, newError(CodeInvalidScope, "a subscription names a platform definition")
	}
	sub, err := NewSubscription(d.Id(), d.Version())
	if err != nil {
		return nil, nil, err
	}
	at := now.UTC()
	p := &SourcePolicy{
		scope: scope, id: id, key: d.Key(), method: d.Method(), endpoint: d.Endpoint(),
		sourceType: d.SourceType(), compliance: d.Compliance(), subscription: sub, language: d.Language(),
		enabled: false, version: 1, createdAt: at, updatedAt: at,
	}
	return p, []Event{SourcePolicyRegistered{
		eventBase: p.base(EventSourcePolicyRegistered, at),
		Key:       d.Key(), Method: d.Method(),
	}}, nil
}

// RehydrateSourcePolicy rebuilds a policy from storage.
func RehydrateSourcePolicy(
	scope sk.DataScope, id SourcePolicyId, key SourceKey, method Method, endpoint Endpoint,
	sourceType SourceType, compliance Compliance, subscription Subscription,
	enabled bool, version uint64, createdAt, updatedAt time.Time, opts ...SourceOption,
) (*SourcePolicy, error) {
	if err := requireTenantScope(scope); err != nil {
		return nil, err
	}
	if version == 0 {
		return nil, newError(CodeVersionConflict, "a stored policy has a version")
	}
	return &SourcePolicy{
		scope: scope, id: id, key: key, method: method, endpoint: endpoint, sourceType: sourceType,
		compliance: compliance, subscription: subscription, language: applySourceOptions(opts).language,
		enabled: enabled, version: version, createdAt: createdAt.UTC(), updatedAt: updatedAt.UTC(),
	}, nil
}

func (p *SourcePolicy) Scope() sk.DataScope        { return p.scope }
func (p *SourcePolicy) Id() SourcePolicyId         { return p.id }
func (p *SourcePolicy) Key() SourceKey             { return p.key }
func (p *SourcePolicy) Method() Method             { return p.method }
func (p *SourcePolicy) Endpoint() Endpoint         { return p.endpoint }
func (p *SourcePolicy) SourceType() SourceType     { return p.sourceType }
func (p *SourcePolicy) Compliance() Compliance     { return p.compliance }
func (p *SourcePolicy) Subscription() Subscription { return p.subscription }
func (p *SourcePolicy) Language() SourceLanguage   { return p.language }
func (p *SourcePolicy) Enabled() bool              { return p.enabled }
func (p *SourcePolicy) Version() uint64            { return p.version }
func (p *SourcePolicy) CreatedAt() time.Time       { return p.createdAt }
func (p *SourcePolicy) UpdatedAt() time.Time       { return p.updatedAt }

// IsSubscription reports whether this policy follows a platform definition.
func (p *SourcePolicy) IsSubscription() bool { return !p.subscription.IsZero() }

// Enable turns the policy on, re-checking the promises at that moment.
func (p *SourcePolicy) Enable(expected uint64, now time.Time) ([]Event, error) {
	if err := p.guard(expected); err != nil {
		return nil, err
	}
	if p.enabled {
		return nil, newError(CodeIllegalTransition, "the policy is already enabled; a repeated command is refused rather than ignored")
	}
	if _, err := NewCompliance(
		p.compliance.RateLimit(), p.compliance.UserAgent(), p.compliance.Robots(),
		p.method, p.compliance.RequiresCredential(), true, now,
	); err != nil {
		return nil, err
	}
	p.enabled = true
	return p.commit(now, EventSourcePolicyEnabled), nil
}

// Disable turns the policy off. Stopping is always allowed.
func (p *SourcePolicy) Disable(expected uint64, now time.Time) ([]Event, error) {
	if err := p.guard(expected); err != nil {
		return nil, err
	}
	if !p.enabled {
		return nil, newError(CodeIllegalTransition, "the policy is already disabled")
	}
	p.enabled = false
	return p.commit(now, EventSourcePolicyDisabled), nil
}

// ReviseCompliance records new promises for a private policy. A subscription
// does not have its own: it follows the definition, and re-subscribing is how
// it takes a newer one.
func (p *SourcePolicy) ReviseCompliance(c Compliance, expected uint64, now time.Time) ([]Event, error) {
	if err := p.guard(expected); err != nil {
		return nil, err
	}
	if p.IsSubscription() {
		return nil, newError(CodeSubscriptionStale,
			"a subscription follows its definition's promises; re-subscribe to take a newer set rather than editing them here")
	}
	if c.IsZero() {
		return nil, newError(CodeInvalidRateLimit, "revised compliance is still compliance")
	}
	p.compliance = c
	events := p.commit(now, EventSourcePolicyComplianceRevised)
	if p.enabled {
		if _, err := NewCompliance(c.RateLimit(), c.UserAgent(), c.Robots(), p.method, c.RequiresCredential(), true, now); err != nil {
			p.enabled = false
			return append(events, p.commit(now, EventSourcePolicyDisabled)...), nil
		}
	}
	return events, nil
}

// AuthoriseRun reports whether this policy may be run right now against the
// definition it follows, if any.
//
// This is the check that stands between a stored decision and an outbound
// request, so every reason to refuse is here: a disabled policy, a stale
// subscription, a platform definition that has itself been disabled, and
// promises that no longer hold.
func (p *SourcePolicy) AuthoriseRun(d *PlatformSourceDefinition, now time.Time) error {
	if !p.enabled {
		return newError(CodePolicyDisabled, "the policy is disabled; a disabled policy collects nothing and receives no fan-out")
	}
	if p.IsSubscription() {
		if d == nil {
			return newError(CodeSubscriptionStale, "the policy follows a platform definition that was not supplied")
		}
		if !p.subscription.Matches(d) {
			return newError(CodeSubscriptionStale,
				"the platform definition has moved on; re-subscribe rather than run against something the tenant did not agree to")
		}
		if !d.Enabled() {
			return newError(CodePolicyDisabled, "the platform definition is disabled, so its subscribers collect nothing")
		}
	} else if d != nil {
		return newError(CodeSubscriptionStale, "a private policy is not run against a platform definition")
	}
	if _, err := NewCompliance(
		p.compliance.RateLimit(), p.compliance.UserAgent(), p.compliance.Robots(),
		p.method, p.compliance.RequiresCredential(), true, now,
	); err != nil {
		return err
	}
	return nil
}

func (p *SourcePolicy) guard(expected uint64) error {
	if expected != p.version {
		return newError(CodeVersionConflict,
			"the policy has moved on; reload it and decide again rather than retrying blindly")
	}
	return nil
}

func (p *SourcePolicy) base(name string, at time.Time) eventBase {
	return eventBase{name: name, scope: p.scope, aggregateType: "SourcePolicy", aggregate: p.id.String(), version: p.version, at: at}
}

func (p *SourcePolicy) commit(now time.Time, name string) []Event {
	at := now.UTC()
	p.version++
	p.updatedAt = at
	return []Event{SourcePolicyChanged{eventBase: p.base(name, at), Key: p.key, Enabled: p.enabled}}
}

// requireTenantScope refuses the platform scope for tenant-owned work. A
// platform context is not a master key over a tenant's decisions.
func requireTenantScope(scope sk.DataScope) error {
	if err := scope.Validate(); err != nil {
		return newError(CodeInvalidScope, "no usable data scope was supplied")
	}
	if !scope.IsTenant() {
		return newError(CodeInvalidScope, "a source policy is tenant-owned; the platform scope is not a master key over it")
	}
	return nil
}
