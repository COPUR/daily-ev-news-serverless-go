package domain

import (
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Event is a fact this context produces. Every event carries its scope, so a
// consumer never infers which tenant a fact belongs to from a queue it happens
// to trust.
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

// AggregatePipelineRun is carried on every fact so one stream stays readable.
const AggregatePipelineRun = "PipelineRun"

// Event names.
const (
	EventRunAccepted   = "workflow.run.accepted.v1"
	EventRunProgressed = "workflow.run.progressed.v1"
	EventRunTerminated = "workflow.run.terminated.v1"
)

// RunAccepted records a run admitted under an idempotency key.
type RunAccepted struct {
	eventBase
	IdempotencyKey string
	FirstStage     Stage
}

// RunProgressed is EVT-WFL-001: the run moved. It names both stages, because a
// progress fact that named only where the run now is would not let a consumer
// tell a retry from an advance.
type RunProgressed struct {
	eventBase
	From    Stage
	To      Stage
	State   RunState
	Attempt uint32
	// Retry is true when the run stayed on the same stage rather than advancing.
	Retry bool
}

// RunTerminated is EVT-WFL-002: the run ended, and how.
//
// Completed, failed and abandoned are three different things and the fact keeps
// them apart. A run someone stopped on purpose is not an incident.
type RunTerminated struct {
	eventBase
	Outcome   RunState
	LastStage Stage
	Reason    string
	EndedBy   string
}
