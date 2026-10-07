package domain

import (
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// PlatformSourceDefinition is a source the platform operates on every tenant's
// behalf: a licensed feed, a public register, a shared API.
//
// It is PlatformScope and tenant-immutable. A tenant does not edit it; a tenant
// subscribes to an exact version of it, so that changing the definition never
// silently changes what a tenant agreed to collect.
type PlatformSourceDefinition struct {
	scope      sk.DataScope
	id         PlatformSourceDefinitionId
	key        SourceKey
	method     Method
	endpoint   Endpoint
	sourceType SourceType
	compliance Compliance
	language   SourceLanguage
	enabled    bool
	version    uint64
	createdAt  time.Time
	updatedAt  time.Time
}

// DefinePlatformSource creates a definition. It starts disabled: nothing is
// collected because a definition exists, only because someone enabled it.
func DefinePlatformSource(
	scope sk.DataScope,
	id PlatformSourceDefinitionId,
	key SourceKey,
	method Method,
	endpoint Endpoint,
	sourceType SourceType,
	compliance Compliance,
	now time.Time,
	opts ...SourceOption,
) (*PlatformSourceDefinition, []Event, error) {
	if !scope.IsPlatform() {
		return nil, nil, newError(CodeInvalidScope,
			"a platform source definition is platform-owned; a tenant subscribes to one rather than defining it")
	}
	if id.IsZero() || key.IsZero() || endpoint.IsZero() || compliance.IsZero() {
		return nil, nil, newError(CodeInvalidId, "a platform source definition needs an id, key, endpoint and compliance")
	}
	if _, err := ParseMethod(string(method)); err != nil {
		return nil, nil, err
	}
	if _, err := ParseSourceType(string(sourceType)); err != nil {
		return nil, nil, err
	}
	at := now.UTC()
	d := &PlatformSourceDefinition{
		scope: scope, id: id, key: key, method: method, endpoint: endpoint,
		sourceType: sourceType, compliance: compliance, language: applySourceOptions(opts).language,
		enabled: false, version: 1, createdAt: at, updatedAt: at,
	}
	return d, []Event{PlatformSourceDefined{
		eventBase: eventBase{name: EventPlatformSourceDefined, scope: scope, aggregateType: "PlatformSourceDefinition", aggregate: id.String(), version: 1, at: at},
		Key:       key, Method: method, SourceType: sourceType,
	}}, nil
}

// RehydratePlatformSourceDefinition rebuilds a definition from storage.
func RehydratePlatformSourceDefinition(
	scope sk.DataScope, id PlatformSourceDefinitionId, key SourceKey, method Method, endpoint Endpoint,
	sourceType SourceType, compliance Compliance, enabled bool, version uint64, createdAt, updatedAt time.Time,
	opts ...SourceOption,
) (*PlatformSourceDefinition, error) {
	if !scope.IsPlatform() {
		return nil, newError(CodeInvalidScope, "a platform source definition is platform-owned")
	}
	if version == 0 {
		return nil, newError(CodeVersionConflict, "a stored definition has a version")
	}
	return &PlatformSourceDefinition{
		scope: scope, id: id, key: key, method: method, endpoint: endpoint, sourceType: sourceType,
		compliance: compliance, language: applySourceOptions(opts).language, enabled: enabled, version: version,
		createdAt: createdAt.UTC(), updatedAt: updatedAt.UTC(),
	}, nil
}

func (d *PlatformSourceDefinition) Scope() sk.DataScope            { return d.scope }
func (d *PlatformSourceDefinition) Id() PlatformSourceDefinitionId { return d.id }
func (d *PlatformSourceDefinition) Key() SourceKey                 { return d.key }
func (d *PlatformSourceDefinition) Method() Method                 { return d.method }
func (d *PlatformSourceDefinition) Endpoint() Endpoint             { return d.endpoint }
func (d *PlatformSourceDefinition) SourceType() SourceType         { return d.sourceType }
func (d *PlatformSourceDefinition) Compliance() Compliance         { return d.compliance }
func (d *PlatformSourceDefinition) Language() SourceLanguage       { return d.language }
func (d *PlatformSourceDefinition) Enabled() bool                  { return d.enabled }
func (d *PlatformSourceDefinition) Version() uint64                { return d.version }
func (d *PlatformSourceDefinition) CreatedAt() time.Time           { return d.createdAt }
func (d *PlatformSourceDefinition) UpdatedAt() time.Time           { return d.updatedAt }

// Enable turns the definition on, re-checking the promises at the moment it
// happens. Compliance recorded a day ago is not compliance now.
func (d *PlatformSourceDefinition) Enable(expected uint64, now time.Time) ([]Event, error) {
	if err := d.guard(expected); err != nil {
		return nil, err
	}
	if d.enabled {
		return nil, newError(CodeIllegalTransition, "the definition is already enabled; a repeated command is refused rather than ignored")
	}
	if err := d.recheck(now); err != nil {
		return nil, err
	}
	d.enabled = true
	return d.commit(now, EventPlatformSourceEnabled), nil
}

// Disable turns it off. It never re-checks: stopping is always allowed.
func (d *PlatformSourceDefinition) Disable(expected uint64, now time.Time) ([]Event, error) {
	if err := d.guard(expected); err != nil {
		return nil, err
	}
	if !d.enabled {
		return nil, newError(CodeIllegalTransition, "the definition is already disabled")
	}
	d.enabled = false
	return d.commit(now, EventPlatformSourceDisabled), nil
}

// ReviseCompliance records a new set of promises, for instance after re-reading
// robots.txt. An enabled definition whose new promises do not hold is disabled
// by the same command rather than left running under promises it fails.
func (d *PlatformSourceDefinition) ReviseCompliance(c Compliance, expected uint64, now time.Time) ([]Event, error) {
	if err := d.guard(expected); err != nil {
		return nil, err
	}
	if c.IsZero() {
		return nil, newError(CodeInvalidRateLimit, "revised compliance is still compliance")
	}
	d.compliance = c
	events := d.commit(now, EventPlatformSourceComplianceRevised)
	if d.enabled {
		if err := d.recheck(now); err != nil {
			d.enabled = false
			return append(events, d.commit(now, EventPlatformSourceDisabled)...), nil
		}
	}
	return events, nil
}

// recheck re-applies the compliance rules as they stand now.
func (d *PlatformSourceDefinition) recheck(now time.Time) error {
	_, err := NewCompliance(
		d.compliance.RateLimit(), d.compliance.UserAgent(), d.compliance.Robots(),
		d.method, d.compliance.RequiresCredential(), true, now,
	)
	return err
}

func (d *PlatformSourceDefinition) guard(expected uint64) error {
	if expected != d.version {
		return newError(CodeVersionConflict,
			"the definition has moved on; reload it and decide again rather than retrying blindly")
	}
	return nil
}

func (d *PlatformSourceDefinition) commit(now time.Time, name string) []Event {
	at := now.UTC()
	d.version++
	d.updatedAt = at
	return []Event{PlatformSourceChanged{
		eventBase: eventBase{name: name, scope: d.scope, aggregateType: "PlatformSourceDefinition", aggregate: d.id.String(), version: d.version, at: at},
		Key:       d.key, Enabled: d.enabled,
	}}
}
