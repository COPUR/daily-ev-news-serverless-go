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

// AggregateNewsletter is carried on every fact so one stream stays readable.
const AggregateNewsletter = "NewsletterDocument"

// Event names. Adding a field is a minor change; removing or re-meaning one
// needs a new major version and a new name.
const (
	EventDrafted            = "newsletter.drafted.v1"
	EventVersionCreated     = "newsletter.version.created.v1"
	EventApproved           = "newsletter.approved.v1"
	EventApprovalSuperseded = "newsletter.approval.superseded.v1"
	EventSent               = "newsletter.sent.v1"
	EventArchived           = "newsletter.archived.v1"
)

// VersionFact is the part of a version a fact carries: enough to identify it
// and to see who produced it, never the content.
type VersionFact struct {
	Number      uint64
	Hash        string
	ItemCount   int
	Actor       string
	Model       string
	ByModel     bool
	DerivedFrom uint64
}

func versionFactOf(v Version) VersionFact {
	return VersionFact{
		Number: v.Number(), Hash: v.ContentHash().String(), ItemCount: v.ItemCount(),
		Actor: v.Authorship().Actor(), Model: v.Authorship().Model(),
		ByModel: v.Authorship().ByModel(), DerivedFrom: v.DerivedFrom(),
	}
}

// Drafted records a new document.
type Drafted struct {
	eventBase
	Title string
}

// VersionCreated is the fact other contexts consume: EVT-NWS-001. It names the
// version and who produced it, including whether a model did.
type VersionCreated struct {
	eventBase
	Version VersionFact
}

// Approved records a person binding their name to one exact version.
type Approved struct {
	eventBase
	Version    uint64
	ApprovedBy string
	Hash       string
}

// ApprovalSuperseded records an approval dropped because a newer draft arrived.
// It is a fact rather than a silent reset, because "who approved this and when
// did that stop being true" is a question an audit asks.
type ApprovalSuperseded struct {
	eventBase
	Version    uint64
	ApprovedBy string
}

// Sent records that readers received the approved version.
type Sent struct {
	eventBase
	Version uint64
	SentBy  string
	Hash    string
}

// Archived records a document withdrawn from use.
type Archived struct {
	eventBase
	ArchivedBy string
	Reason     string
}
