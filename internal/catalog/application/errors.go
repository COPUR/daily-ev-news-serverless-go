// Package application holds the Product catalog use cases and the ports they
// need.
//
// Ports are declared here, where they are consumed. Every method takes an
// explicit [sharedkernel.DataScope], so the compiler asks which tenant on every
// call.
package application

import (
	"errors"
	"fmt"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
)

// Code is the stable reason a use case refused.
type Code string

const (
	CodeNotFound        Code = "catalog_not_found"
	CodeAlreadyExists   Code = "catalog_already_exists"
	CodeVersionConflict Code = "catalog_version_conflict"
	CodeNotAdmitted     Code = "catalog_not_admitted"
	CodeInvalidCommand  Code = "catalog_invalid_command"
	CodeMisconfigured   Code = "catalog_service_misconfigured"
	CodeRefused         Code = "catalog_refused"
	// CodeConfirmationRequired is separate from CodeInvalidCommand on purpose.
	// The command is well formed; what is missing is the operator's answer to
	// a specific question, and the response has to say which question.
	CodeConfirmationRequired Code = "catalog_confirmation_required"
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
	ErrNotFound             = &Error{Code: CodeNotFound}
	ErrAlreadyExists        = &Error{Code: CodeAlreadyExists}
	ErrVersionConflict      = &Error{Code: CodeVersionConflict}
	ErrNotAdmitted          = &Error{Code: CodeNotAdmitted}
	ErrInvalidCommand       = &Error{Code: CodeInvalidCommand}
	ErrMisconfigured        = &Error{Code: CodeMisconfigured}
	ErrRefused              = &Error{Code: CodeRefused}
	ErrConfirmationRequired = &Error{Code: CodeConfirmationRequired}
)

func asError(err error, target **Error) bool { return errors.As(err, target) }

func asDomainError(err error, target **domain.Error) bool { return errors.As(err, target) }

// IsNotFound reports whether a port said the aggregate does not exist in this
// scope. One that exists for another tenant is not found here, and the
// difference is never observable.
func IsNotFound(err error) bool {
	var e *Error
	if ok := asError(err, &e); ok {
		return e.Code == CodeNotFound
	}
	return false
}
