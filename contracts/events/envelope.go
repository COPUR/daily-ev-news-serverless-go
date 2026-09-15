// Package events holds the versioned integration-event contracts published on
// the custom bus. Types carry the contract major version in their name, use
// primitive fields only, and decode strictly. Domain objects never appear here.
package events

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Event type identifiers (owner-qualified, past tense, major version).
const (
	RawItemAccepted           = "raw.item.accepted.v1"
	AcquisitionRunCompleted   = "acquisition.run.completed.v1"
	ArticleNormalized         = "article.normalized.v1"
	ArticleReviewStateChanged = "article.review.state.changed.v1"
	DedupRunCompleted         = "dedup.run.completed.v1"
	NewsletterVersionCreated  = "newsletter.version.created.v1"
	PipelineRunProgressed     = "pipeline.run.progressed.v1"
	PipelineRunTerminated     = "pipeline.run.terminated.v1"
	CatalogImportActivated    = "catalog.import.activated.v1"

	// SchemaVersion is the envelope schema version; it never means the
	// aggregate version.
	SchemaVersion = 1
	// MaxEnvelopeBytes bounds a decoded envelope.
	MaxEnvelopeBytes = 256 * 1024
)

// ErrInvalidEnvelope is returned for a malformed or oversized envelope.
var ErrInvalidEnvelope = errors.New("events: invalid envelope")

// Scope identifies the data scope of the fact: exactly one tenant, or the
// platform. There is no default.
type Scope struct {
	Kind        string `json:"kind"`
	TenantId    string `json:"tenantId,omitempty"`
	TenantEpoch uint64 `json:"tenantEpoch,omitempty"`
}

// Authority names the context whose transaction made the fact true.
type Authority struct {
	Context string `json:"context"`
	Epoch   uint64 `json:"epoch"`
}

// Routing carries the immutable producing cell.
type Routing struct {
	ProducerCellId string `json:"producerCellId"`
}

// Causation is the direct cause of the fact.
type Causation struct {
	Kind string `json:"kind"`
	Id   string `json:"id"`
}

// Envelope is the canonical integration envelope (domain document section 8).
type Envelope struct {
	EventId            string          `json:"eventId"`
	EventType          string          `json:"eventType"`
	SchemaVersion      int             `json:"schemaVersion"`
	Scope              Scope           `json:"scope"`
	Authority          Authority       `json:"authority"`
	Routing            Routing         `json:"routing"`
	AggregateType      string          `json:"aggregateType"`
	AggregateId        string          `json:"aggregateId"`
	AggregateVersion   uint64          `json:"aggregateVersion"`
	OccurredAt         time.Time       `json:"occurredAt"`
	Producer           string          `json:"producer"`
	CorrelationId      string          `json:"correlationId"`
	Causation          Causation       `json:"causation"`
	IdempotencyKey     string          `json:"idempotencyKey"`
	DataClassification string          `json:"dataClassification"`
	Payload            json.RawMessage `json:"payload"`
}

// Validate checks the closed envelope shape.
func (e Envelope) Validate() error {
	switch {
	case e.EventId == "", e.EventType == "", e.AggregateType == "", e.AggregateId == "",
		e.Producer == "", e.IdempotencyKey == "", e.DataClassification == "":
		return fmt.Errorf("%w: missing required field", ErrInvalidEnvelope)
	case e.SchemaVersion != SchemaVersion:
		return fmt.Errorf("%w: schemaVersion %d", ErrInvalidEnvelope, e.SchemaVersion)
	case e.Scope.Kind == "tenant" && e.Scope.TenantId == "":
		return fmt.Errorf("%w: tenant scope without tenantId", ErrInvalidEnvelope)
	case e.Scope.Kind == "platform" && e.Scope.TenantId != "":
		return fmt.Errorf("%w: platform scope carries a tenantId", ErrInvalidEnvelope)
	case e.Scope.Kind != "tenant" && e.Scope.Kind != "platform":
		return fmt.Errorf("%w: scope kind %q", ErrInvalidEnvelope, e.Scope.Kind)
	case e.Authority.Context == "", e.Routing.ProducerCellId == "":
		return fmt.Errorf("%w: missing authority or routing", ErrInvalidEnvelope)
	case e.OccurredAt.IsZero():
		return fmt.Errorf("%w: missing occurredAt", ErrInvalidEnvelope)
	}
	return nil
}

// Encode serializes an envelope with the payload.
func Encode(env Envelope, payload any) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	env.Payload = body
	if err := env.Validate(); err != nil {
		return nil, err
	}
	return json.Marshal(env)
}

// Decode parses an envelope strictly: unknown fields are rejected and the
// size is bounded before decoding.
func Decode(data []byte) (Envelope, error) {
	if len(data) > MaxEnvelopeBytes {
		return Envelope{}, fmt.Errorf("%w: %d bytes exceeds %d", ErrInvalidEnvelope, len(data), MaxEnvelopeBytes)
	}
	var env Envelope
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&env); err != nil {
		return Envelope{}, fmt.Errorf("%w: %v", ErrInvalidEnvelope, err)
	}
	if err := env.Validate(); err != nil {
		return Envelope{}, err
	}
	return env, nil
}

// DecodePayload decodes the payload strictly into the contract type.
func DecodePayload[T any](env Envelope) (T, error) {
	var out T
	dec := json.NewDecoder(bytes.NewReader(env.Payload))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return out, fmt.Errorf("%w: payload: %v", ErrInvalidEnvelope, err)
	}
	return out, nil
}
