// Package application holds the Product catalog use cases and the ports they
// need.
//
// Ports are declared here, where they are consumed. Every tenant-owned method
// takes an explicit scope or the tenant context it was admitted under, so the
// compiler asks which tenant on every call (P-06).
//
// One rule in this context is worth stating up front. The current platform's
// catalogue routes accept an `X-Catalog-Actor-Id` header as an alternative to
// the operator session, which is recorded as finding A-1: a caller-supplied
// header naming the actor is the confused-deputy pattern. Nothing here takes an
// actor from a command. Every use case reads the subject from the verified
// tenant context, and the command types have no field one could be put in.
package application

import "fmt"

// Code is the stable reason a use case refused.
type Code string

const (
	CodeNotFound        Code = "catalog_not_found"
	CodeAlreadyExists   Code = "catalog_already_exists"
	CodeVersionConflict Code = "catalog_version_conflict"
	CodeNotAdmitted     Code = "catalog_not_admitted"
	CodeForbidden       Code = "catalog_forbidden"
	CodeInvalidCommand  Code = "catalog_invalid_command"
	CodeMisconfigured   Code = "catalog_service_misconfigured"
	CodeRefused         Code = "catalog_refused"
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
	ErrNotFound        = &Error{Code: CodeNotFound}
	ErrAlreadyExists   = &Error{Code: CodeAlreadyExists}
	ErrVersionConflict = &Error{Code: CodeVersionConflict}
	ErrNotAdmitted     = &Error{Code: CodeNotAdmitted}
	ErrForbidden       = &Error{Code: CodeForbidden}
	ErrInvalidCommand  = &Error{Code: CodeInvalidCommand}
	ErrMisconfigured   = &Error{Code: CodeMisconfigured}
	ErrRefused         = &Error{Code: CodeRefused}
)
