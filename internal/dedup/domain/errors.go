// Package domain is Duplicate resolution: deciding, deterministically, which
// articles are the same story told twice.
//
// The decision is deterministic on purpose. Two runs over the same inputs
// produce the same clusters and the same primary, whatever order the inputs
// arrive in, because an editor who asks why two articles were merged has to be
// able to get the same answer twice. A model may propose; it never decides.
package domain

import "fmt"

// Code is a stable, machine-readable reason. It never carries the value that
// was rejected.
type Code string

const (
	CodeInvalidScope         Code = "dedup_invalid_scope"
	CodeInvalidId            Code = "dedup_invalid_id"
	CodeInvalidUrl           Code = "dedup_invalid_url"
	CodeInvalidTitle         Code = "dedup_invalid_title"
	CodeInvalidFingerprint   Code = "dedup_invalid_fingerprint"
	CodeInvalidMember        Code = "dedup_invalid_member"
	CodeDuplicateMember      Code = "dedup_duplicate_member"
	CodeClusterTooSmall      Code = "dedup_cluster_too_small"
	CodeNoPrimary            Code = "dedup_no_primary"
	CodeVersionConflict      Code = "dedup_version_conflict"
	CodeIllegalTransition    Code = "dedup_illegal_transition"
	CodeUnknownState         Code = "dedup_unknown_state"
	CodeInvalidFailureReason Code = "dedup_invalid_failure_reason"
	CodeModelMayNotDecide    Code = "dedup_model_may_not_decide"
	CodeRunImmutable         Code = "dedup_run_immutable"
	CodeInvalidThreshold     Code = "dedup_invalid_threshold"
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
	ErrInvalidScope         = &Error{Code: CodeInvalidScope}
	ErrInvalidId            = &Error{Code: CodeInvalidId}
	ErrInvalidUrl           = &Error{Code: CodeInvalidUrl}
	ErrInvalidTitle         = &Error{Code: CodeInvalidTitle}
	ErrInvalidFingerprint   = &Error{Code: CodeInvalidFingerprint}
	ErrInvalidMember        = &Error{Code: CodeInvalidMember}
	ErrDuplicateMember      = &Error{Code: CodeDuplicateMember}
	ErrClusterTooSmall      = &Error{Code: CodeClusterTooSmall}
	ErrNoPrimary            = &Error{Code: CodeNoPrimary}
	ErrVersionConflict      = &Error{Code: CodeVersionConflict}
	ErrIllegalTransition    = &Error{Code: CodeIllegalTransition}
	ErrUnknownState         = &Error{Code: CodeUnknownState}
	ErrInvalidFailureReason = &Error{Code: CodeInvalidFailureReason}
	ErrModelMayNotDecide    = &Error{Code: CodeModelMayNotDecide}
	ErrRunImmutable         = &Error{Code: CodeRunImmutable}
	ErrInvalidThreshold     = &Error{Code: CodeInvalidThreshold}
)
