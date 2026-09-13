// Package application holds the Acquisition use cases and the ports they need.
//
// Ports are declared here, where they are consumed. Every tenant-owned method
// takes an explicit [sharedkernel.DataScope], so the compiler asks which tenant
// on every call.
package application

import "fmt"

// Code is the stable reason a use case refused.
type Code string

const (
	CodeNotFound        Code = "acquisition_not_found"
	CodeAlreadyExists   Code = "acquisition_already_exists"
	CodeVersionConflict Code = "acquisition_version_conflict"
	CodeNotAdmitted     Code = "acquisition_not_admitted"
	CodeInvalidCommand  Code = "acquisition_invalid_command"
	CodeMisconfigured   Code = "acquisition_service_misconfigured"
	CodeRefused         Code = "acquisition_refused"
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
	ErrInvalidCommand  = &Error{Code: CodeInvalidCommand}
	ErrMisconfigured   = &Error{Code: CodeMisconfigured}
	ErrRefused         = &Error{Code: CodeRefused}
)

// IsNotFound reports whether a port said the aggregate does not exist in this
// scope. An aggregate that exists for another tenant is not found here, and
// the difference is never observable.
func IsNotFound(err error) bool {
	var e *Error
	if ok := asError(err, &e); ok {
		return e.Code == CodeNotFound
	}
	return false
}
