package domain

import (
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Event is a fact this context produces. Every event carries its scope, so a
// consumer never infers which tenant, or whether the platform, a fact belongs
// to from a queue or a payload field it happens to trust.
//
// The aggregate id is a string here rather than a typed identifier, because
// this context has four aggregates and one event stream: the type is named
// alongside it.
type Event interface {
	EventName() string
	Scope() sk.DataScope
	AggregateType() string
	AggregateId() string
	AggregateVersion() uint64
	OccurredAt() time.Time
}

type eventBase struct {
	name          string
	scope         sk.DataScope
	aggregateType string
	aggregate     string
	version       uint64
	at            time.Time
}

func (e eventBase) EventName() string        { return e.name }
func (e eventBase) Scope() sk.DataScope      { return e.scope }
func (e eventBase) AggregateType() string    { return e.aggregateType }
func (e eventBase) AggregateId() string      { return e.aggregate }
func (e eventBase) AggregateVersion() uint64 { return e.version }
func (e eventBase) OccurredAt() time.Time    { return e.at }

// Event names. Adding a field is a minor change; removing or re-meaning one
// needs a new major version and a new name.
const (
	EventPlatformSourceDefined           = "acquisition.platform_source.defined.v1"
	EventPlatformSourceEnabled           = "acquisition.platform_source.enabled.v1"
	EventPlatformSourceDisabled          = "acquisition.platform_source.disabled.v1"
	EventPlatformSourceComplianceRevised = "acquisition.platform_source.compliance_revised.v1"

	EventSourcePolicyRegistered        = "acquisition.source_policy.registered.v1"
	EventSourcePolicyEnabled           = "acquisition.source_policy.enabled.v1"
	EventSourcePolicyDisabled          = "acquisition.source_policy.disabled.v1"
	EventSourcePolicyComplianceRevised = "acquisition.source_policy.compliance_revised.v1"

	EventRunAccepted  = "acquisition.run.accepted.v1"
	EventRunStarted   = "acquisition.run.started.v1"
	EventRunCompleted = "acquisition.run.completed.v1"
	EventRunFailed    = "acquisition.run.failed.v1"

	EventRawItemAccepted = "acquisition.raw_item.accepted.v1"
)

// PlatformSourceDefined records a new platform definition.
type PlatformSourceDefined struct {
	eventBase
	Key        SourceKey
	Method     Method
	SourceType SourceType
}

// PlatformSourceChanged records a change to a platform definition, carrying the
// enabled flag because that is what a subscriber's fan-out depends on.
type PlatformSourceChanged struct {
	eventBase
	Key     SourceKey
	Enabled bool
}

// SourcePolicyRegistered records a tenant's policy for a source.
type SourcePolicyRegistered struct {
	eventBase
	Key    SourceKey
	Method Method
}

// SourcePolicyChanged records a change to a tenant's policy.
type SourcePolicyChanged struct {
	eventBase
	Key     SourceKey
	Enabled bool
}

// RunAccepted records an admitted run before anything is read.
type RunAccepted struct {
	eventBase
	PolicyId      SourcePolicyId
	PolicyVersion uint64
	BatchLimit    uint32
}

// RunStarted records the moment reading began.
type RunStarted struct {
	eventBase
	PolicyId SourcePolicyId
}

// RunFinished records a terminal run. Outcome is the state it reached, and
// TerminalReason is why, which is empty only for a completed run.
type RunFinished struct {
	eventBase
	PolicyId       SourcePolicyId
	PolicyVersion  uint64
	Outcome        RunState
	ItemCount      uint32
	TerminalReason string
}

// RawItemAccepted records one item this platform collected: what it was, where
// it came from, and the hash of exactly the bytes that were read.
//
// The hash is provenance. It is what lets a later context say that the article
// it holds came from these bytes and no others.
type RawItemAccepted struct {
	eventBase
	// The aggregate is the run; the item is named here, because a fact about
	// an item that does not name the item is not usable by a consumer.
	RawItemId    RawItemId
	RunId        RunId
	PolicyId     SourcePolicyId
	SourceItemId string
	ContentHash  sk.ContentHash
	ObjectClass  string
	FetchedAt    time.Time
	// Language is the source's declared language as the run snapshotted it;
	// zero when the source declared none (ADR-0035).
	Language SourceLanguage
}
