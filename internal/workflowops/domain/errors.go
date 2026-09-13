// Package domain is Workflow operations: the process manager that runs the
// editorial pipeline as one observable, resumable thing.
//
// It coordinates; it decides nothing about content. Its own invariants are
// narrow and checkable: a command applied twice does what it did once, a run's
// stages only move forward, and no run can reach a state from which it can
// neither advance nor end.
package domain

import "fmt"

// Code is a stable, machine-readable reason. It never carries the value that
// was rejected.
type Code string

const (
	CodeInvalidScope        Code = "workflow_invalid_scope"
	CodeInvalidId           Code = "workflow_invalid_id"
	CodeInvalidStage        Code = "workflow_invalid_stage"
	CodeStageNotMonotonic   Code = "workflow_stage_not_monotonic"
	CodeIllegalTransition   Code = "workflow_illegal_transition"
	CodeUnknownState        Code = "workflow_unknown_state"
	CodeVersionConflict     Code = "workflow_version_conflict"
	CodeInvalidReason       Code = "workflow_invalid_reason"
	CodeInvalidActor        Code = "workflow_invalid_actor"
	CodeRetryExhausted      Code = "workflow_retry_exhausted"
	CodeIdempotencyMismatch Code = "workflow_idempotency_mismatch"
)

// Error is a typed refusal explaining the rule, never the input.
type Error struct {
	Code   Code
	Detail string
}

func (e *Error) Error() string { return string(e.Code) + ": " + e.Detail }

// Is matches on the code.
func (e *Error) Is(target error) bool {
	other, ok := target.(*Error)
	return ok && other.Code == e.Code
}

func newError(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Detail: fmt.Sprintf(format, args...)}
}

// Sentinels for errors.Is.
var (
	ErrInvalidScope        = &Error{Code: CodeInvalidScope}
	ErrInvalidId           = &Error{Code: CodeInvalidId}
	ErrInvalidStage        = &Error{Code: CodeInvalidStage}
	ErrStageNotMonotonic   = &Error{Code: CodeStageNotMonotonic}
	ErrIllegalTransition   = &Error{Code: CodeIllegalTransition}
	ErrUnknownState        = &Error{Code: CodeUnknownState}
	ErrVersionConflict     = &Error{Code: CodeVersionConflict}
	ErrInvalidReason       = &Error{Code: CodeInvalidReason}
	ErrInvalidActor        = &Error{Code: CodeInvalidActor}
	ErrRetryExhausted      = &Error{Code: CodeRetryExhausted}
	ErrIdempotencyMismatch = &Error{Code: CodeIdempotencyMismatch}
)
