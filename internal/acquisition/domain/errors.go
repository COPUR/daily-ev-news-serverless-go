// Package domain is the Acquisition context: the policy under which this
// platform is allowed to collect from a source, and the immutable receipt of
// what it collected.
//
// Collection is done as a polite, identifiable, policy-respecting client. That
// is a business rule, not an operational preference, so it lives in the
// aggregate where no entry point can skip it: robots.txt is honoured, the user
// agent is honest, a paywall or an authentication wall is never bypassed, and
// an unavailable provider API is an unconfigured connector rather than a
// target for a workaround.
package domain

import "fmt"

// Code is a stable, machine-readable reason. It never carries the value that
// was rejected.
type Code string

const (
	CodeInvalidScope       Code = "acquisition_invalid_scope"
	CodeInvalidSourceKey   Code = "acquisition_invalid_source_key"
	CodeInvalidId          Code = "acquisition_invalid_id"
	CodeInvalidEndpoint    Code = "acquisition_invalid_endpoint"
	CodeInvalidMethod      Code = "acquisition_invalid_method"
	CodeInvalidRateLimit   Code = "acquisition_invalid_rate_limit"
	CodeInvalidUserAgent   Code = "acquisition_invalid_user_agent"
	CodeInvalidSourceType  Code = "acquisition_invalid_source_type"
	CodeRobotsDisallowed   Code = "acquisition_robots_disallowed"
	CodeRobotsStale        Code = "acquisition_robots_stale"
	CodeAccessWallBypass   Code = "acquisition_access_wall_bypass"
	CodeVersionConflict    Code = "acquisition_version_conflict"
	CodeIllegalTransition  Code = "acquisition_illegal_transition"
	CodeUnknownState       Code = "acquisition_unknown_state"
	CodePolicyDisabled     Code = "acquisition_policy_disabled"
	CodeSubscriptionStale  Code = "acquisition_subscription_stale"
	CodeInvalidBatchLimit  Code = "acquisition_invalid_batch_limit"
	CodeBatchLimitExceeded Code = "acquisition_batch_limit_exceeded"
	CodeDuplicateItem      Code = "acquisition_duplicate_item"
	CodeInvalidReceipt     Code = "acquisition_invalid_receipt"
	CodeInvalidReason      Code = "acquisition_invalid_reason"
	CodeInvalidLanguage    Code = "acquisition_invalid_language"
)

// Error is a typed refusal. The detail explains the rule, never the input.
type Error struct {
	Code   Code
	Detail string
}

func (e *Error) Error() string { return string(e.Code) + ": " + e.Detail }

// Is matches on the code, so a caller can test for a kind of refusal without
// depending on the wording.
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
	ErrInvalidSourceKey   = &Error{Code: CodeInvalidSourceKey}
	ErrInvalidId          = &Error{Code: CodeInvalidId}
	ErrInvalidEndpoint    = &Error{Code: CodeInvalidEndpoint}
	ErrInvalidMethod      = &Error{Code: CodeInvalidMethod}
	ErrInvalidRateLimit   = &Error{Code: CodeInvalidRateLimit}
	ErrInvalidUserAgent   = &Error{Code: CodeInvalidUserAgent}
	ErrInvalidSourceType  = &Error{Code: CodeInvalidSourceType}
	ErrRobotsDisallowed   = &Error{Code: CodeRobotsDisallowed}
	ErrRobotsStale        = &Error{Code: CodeRobotsStale}
	ErrAccessWallBypass   = &Error{Code: CodeAccessWallBypass}
	ErrVersionConflict    = &Error{Code: CodeVersionConflict}
	ErrIllegalTransition  = &Error{Code: CodeIllegalTransition}
	ErrUnknownState       = &Error{Code: CodeUnknownState}
	ErrPolicyDisabled     = &Error{Code: CodePolicyDisabled}
	ErrSubscriptionStale  = &Error{Code: CodeSubscriptionStale}
	ErrInvalidBatchLimit  = &Error{Code: CodeInvalidBatchLimit}
	ErrBatchLimitExceeded = &Error{Code: CodeBatchLimitExceeded}
	ErrDuplicateItem      = &Error{Code: CodeDuplicateItem}
	ErrInvalidReceipt     = &Error{Code: CodeInvalidReceipt}
	ErrInvalidReason      = &Error{Code: CodeInvalidReason}
	ErrInvalidLanguage    = &Error{Code: CodeInvalidLanguage}
)
