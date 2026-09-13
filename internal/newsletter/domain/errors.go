// Package domain is Newsletter: assembling a tenant's approved articles into a
// document that gets sent to readers.
//
// Two rules shape everything here. A version is immutable once created, so a
// rollback is a new version derived from an old one rather than a mutation of
// history. And an approval binds the exact version and the exact article
// revisions it was given, so a document that changed after approval is not an
// approved document.
package domain

import "fmt"

// Code is a stable, machine-readable reason. It never carries the value that
// was rejected.
type Code string

const (
	CodeInvalidScope       Code = "newsletter_invalid_scope"
	CodeInvalidId          Code = "newsletter_invalid_id"
	CodeInvalidTitle       Code = "newsletter_invalid_title"
	CodeInvalidItem        Code = "newsletter_invalid_item"
	CodeDuplicateItem      Code = "newsletter_duplicate_item"
	CodeEmptyVersion       Code = "newsletter_empty_version"
	CodeInvalidVersion     Code = "newsletter_invalid_version"
	CodeVersionImmutable   Code = "newsletter_version_immutable"
	CodeVersionConflict    Code = "newsletter_version_conflict"
	CodeIllegalTransition  Code = "newsletter_illegal_transition"
	CodeUnknownState       Code = "newsletter_unknown_state"
	CodeNotApproved        Code = "newsletter_not_approved"
	CodeApprovalStale      Code = "newsletter_approval_stale"
	CodeModelMayNotApprove Code = "newsletter_model_may_not_approve"
	CodeInvalidActor       Code = "newsletter_invalid_actor"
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
	ErrInvalidScope       = &Error{Code: CodeInvalidScope}
	ErrInvalidId          = &Error{Code: CodeInvalidId}
	ErrInvalidTitle       = &Error{Code: CodeInvalidTitle}
	ErrInvalidItem        = &Error{Code: CodeInvalidItem}
	ErrDuplicateItem      = &Error{Code: CodeDuplicateItem}
	ErrEmptyVersion       = &Error{Code: CodeEmptyVersion}
	ErrInvalidVersion     = &Error{Code: CodeInvalidVersion}
	ErrVersionImmutable   = &Error{Code: CodeVersionImmutable}
	ErrVersionConflict    = &Error{Code: CodeVersionConflict}
	ErrIllegalTransition  = &Error{Code: CodeIllegalTransition}
	ErrUnknownState       = &Error{Code: CodeUnknownState}
	ErrNotApproved        = &Error{Code: CodeNotApproved}
	ErrApprovalStale      = &Error{Code: CodeApprovalStale}
	ErrModelMayNotApprove = &Error{Code: CodeModelMayNotApprove}
	ErrInvalidActor       = &Error{Code: CodeInvalidActor}
)
