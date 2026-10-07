// Package application holds the Duplicate resolution use cases and the ports
// they need.
//
// Ports are declared here, where they are consumed. Every tenant-owned method
// takes an explicit [sharedkernel.DataScope], so the compiler asks which tenant
// on every call.
package application

import (
	"errors"
	"fmt"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
)

// Code is the stable reason a use case refused.
type Code string

const (
	CodeNotFound        Code = "dedup_not_found"
	CodeAlreadyExists   Code = "dedup_already_exists"
	CodeVersionConflict Code = "dedup_version_conflict"
	CodeNotAdmitted     Code = "dedup_not_admitted"
	CodeInvalidCommand  Code = "dedup_invalid_command"
	CodeMisconfigured   Code = "dedup_service_misconfigured"
	CodeRefused         Code = "dedup_refused"
	// CodeModelMayNotDecide is separate from CodeNotAdmitted on purpose. It is
	// not that the caller lacks a capability; it is that no capability exists
	// which lets a machine answer this question.
	CodeModelMayNotDecide Code = "dedup_model_may_not_decide"
	// CodeAlreadyConsumed: an inbox claim for this consumer and message
	// already exists in this scope, so the delivery is a redelivery and
	// nothing was written.
	CodeAlreadyConsumed Code = "dedup_message_already_consumed"
)

// Error is a typed refusal carrying the cause without exposing it to a caller.
type Error struct {
	Code   Code
	Detail string
	cause  error
}

func (e *Error) Error() string {
	if e.cause != nil {
		return string(e.Code) + ": " + e.Detail + ": " + e.cause.Error()
	}
	return string(e.Code) + ": " + e.Detail
}

// Is matches on the code.
func (e *Error) Is(target error) bool {
	other, ok := target.(*Error)
	return ok && other.Code == e.Code
}

// Unwrap exposes the cause to errors.Is and errors.As, not to a response.
func (e *Error) Unwrap() error { return e.cause }

func newError(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Detail: fmt.Sprintf(format, args...)}
}

func wrapError(code Code, cause error, format string, args ...any) *Error {
	return &Error{Code: code, Detail: fmt.Sprintf(format, args...), cause: cause}
}

// Sentinels for errors.Is.
var (
	ErrNotFound          = &Error{Code: CodeNotFound}
	ErrAlreadyExists     = &Error{Code: CodeAlreadyExists}
	ErrVersionConflict   = &Error{Code: CodeVersionConflict}
	ErrNotAdmitted       = &Error{Code: CodeNotAdmitted}
	ErrInvalidCommand    = &Error{Code: CodeInvalidCommand}
	ErrMisconfigured     = &Error{Code: CodeMisconfigured}
	ErrRefused           = &Error{Code: CodeRefused}
	ErrModelMayNotDecide = &Error{Code: CodeModelMayNotDecide}
	ErrAlreadyConsumed   = &Error{Code: CodeAlreadyConsumed}
)

func asError(err error, target **Error) bool { return errors.As(err, target) }

func asDomainError(err error, target **domain.Error) bool { return errors.As(err, target) }

// IsNotFound reports whether a port said the aggregate does not exist in this
// scope. An aggregate that exists for another tenant is not found here, and the
// difference is never observable.
func IsNotFound(err error) bool {
	var e *Error
	if ok := asError(err, &e); ok {
		return e.Code == CodeNotFound
	}
	return false
}
