// Package commands holds the versioned command contracts. A command has one
// target owner, a stable command ID and an idempotency key, and carries a
// discriminated principal: an actor reference or an allowlisted system
// service. Types use primitive fields only.
package commands

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// Command type identifiers.
const (
	ContentProcessRequested = "content.process.requested.v1"
	AcquisitionRunRequested = "acquisition.run.requested.v1"

	SchemaVersion    = 1
	MaxEnvelopeBytes = 256 * 1024
)

// ErrInvalidCommand is returned for a malformed command envelope.
var ErrInvalidCommand = errors.New("commands: invalid command")

// Scope identifies the target scope.
type Scope struct {
	Kind        string `json:"kind"`
	TenantId    string `json:"tenantId,omitempty"`
	TenantEpoch uint64 `json:"tenantEpoch,omitempty"`
}

// Authority names the target context and its authority epoch.
type Authority struct {
	Context string `json:"context"`
	Epoch   uint64 `json:"epoch"`
}

// Routing names the target cell and expected placement epoch.
type Routing struct {
	TargetCellId   string `json:"targetCellId"`
	PlacementEpoch uint64 `json:"placementEpoch"`
}

// Principal is the discriminated acting principal.
type Principal struct {
	Kind          string `json:"kind"`
	SubjectId     string `json:"subjectId,omitempty"`
	ClientId      string `json:"clientId,omitempty"`
	AuthnVersion  uint64 `json:"authnVersion,omitempty"`
	ServiceId     string `json:"serviceId,omitempty"`
	PolicyVersion uint64 `json:"policyVersion,omitempty"`
}

// Causation is the fact or command that caused this command.
type Causation struct {
	Kind string `json:"kind"`
	Id   string `json:"id"`
}

// Envelope is the canonical command envelope.
type Envelope struct {
	CommandId          string          `json:"commandId"`
	CommandType        string          `json:"commandType"`
	SchemaVersion      int             `json:"schemaVersion"`
	Scope              Scope           `json:"scope"`
	Authority          Authority       `json:"authority"`
	Routing            Routing         `json:"routing"`
	Principal          Principal       `json:"principal"`
	CorrelationId      string          `json:"correlationId"`
	Causation          Causation       `json:"causation"`
	IdempotencyKey     string          `json:"idempotencyKey"`
	DataClassification string          `json:"dataClassification"`
	Payload            json.RawMessage `json:"payload"`
}

// Validate checks the closed envelope shape.
func (e Envelope) Validate() error {
	switch {
	case e.CommandId == "", e.CommandType == "", e.IdempotencyKey == "", e.DataClassification == "":
		return fmt.Errorf("%w: missing required field", ErrInvalidCommand)
	case e.SchemaVersion != SchemaVersion:
		return fmt.Errorf("%w: schemaVersion %d", ErrInvalidCommand, e.SchemaVersion)
	case e.Scope.Kind == "tenant" && e.Scope.TenantId == "":
		return fmt.Errorf("%w: tenant scope without tenantId", ErrInvalidCommand)
	case e.Scope.Kind != "tenant" && e.Scope.Kind != "platform":
		return fmt.Errorf("%w: scope kind %q", ErrInvalidCommand, e.Scope.Kind)
	case e.Principal.Kind == "actor" && (e.Principal.SubjectId == "" || e.Principal.ClientId == ""):
		return fmt.Errorf("%w: actor principal needs subject and client", ErrInvalidCommand)
	case e.Principal.Kind == "system" && e.Principal.ServiceId == "":
		return fmt.Errorf("%w: system principal needs serviceId", ErrInvalidCommand)
	case e.Principal.Kind != "actor" && e.Principal.Kind != "system":
		return fmt.Errorf("%w: principal kind %q", ErrInvalidCommand, e.Principal.Kind)
	case e.Routing.TargetCellId == "":
		return fmt.Errorf("%w: missing targetCellId", ErrInvalidCommand)
	}
	return nil
}

// Encode serializes a command with its payload.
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

// Decode parses strictly with a size bound.
func Decode(data []byte) (Envelope, error) {
	if len(data) > MaxEnvelopeBytes {
		return Envelope{}, fmt.Errorf("%w: oversized", ErrInvalidCommand)
	}
	var env Envelope
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&env); err != nil {
		return Envelope{}, fmt.Errorf("%w: %v", ErrInvalidCommand, err)
	}
	return env, env.Validate()
}

// DecodePayload decodes the payload strictly into the contract type.
func DecodePayload[T any](env Envelope) (T, error) {
	var out T
	dec := json.NewDecoder(bytes.NewReader(env.Payload))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return out, fmt.Errorf("%w: payload: %v", ErrInvalidCommand, err)
	}
	return out, nil
}

// ContentProcessRequestedV1 is CMD-CNT-001.
type ContentProcessRequestedV1 struct {
	RawItemId      string `json:"rawItemId"`
	SourcePolicyId string `json:"sourcePolicyId"`
	ContentHash    string `json:"contentHash"`
	Locale         string `json:"locale"`
}

// AcquisitionRunRequestedV1 is CMD-ACQ-002.
type AcquisitionRunRequestedV1 struct {
	SourcePolicyId string `json:"sourcePolicyId"`
	BatchLimit     uint32 `json:"batchLimit"`
}
