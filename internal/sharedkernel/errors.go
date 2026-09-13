package sharedkernel

import "fmt"

// Code is a stable, machine-readable error code. Codes are part of the
// contract: they appear in responses and logs and are never reworded.
type Code string

// Codes owned by the shared kernel.
const (
	CodeTenantIdInvalid      Code = "tenant_id_invalid"
	CodeScopeMissing         Code = "scope_missing"
	CodeScopeMismatch        Code = "scope_mismatch"
	CodeAdmissionDenied      Code = "admission_denied"
	CodeMembershipStale      Code = "membership_stale"
	CodeTenantSuspended      Code = "tenant_suspended"
	CodePlacementMismatch    Code = "placement_mismatch"
	CodeAdmissionStale       Code = "admission_stale"
	CodePrincipalUnverified  Code = "principal_unverified"
	CodeSystemActorForbidden Code = "system_actor_forbidden"
	// CodeOpaqueIdInvalid rejects an aggregate identifier that does not match
	// the opaque grammar.
	CodeOpaqueIdInvalid Code = "opaque_id_invalid"
	// CodeGrantInvalid rejects a malformed grant name.
	CodeGrantInvalid Code = "grant_invalid"
)

// Error carries a stable Code and a detail that is safe to log.
//
// The detail must never contain untrusted input: no rejected identifier, token,
// prompt, payload or article body. Callers compare with errors.Is against the
// exported sentinels, which match on Code alone.
type Error struct {
	Code   Code
	Detail string
}

func (e *Error) Error() string {
	if e.Detail == "" {
		return string(e.Code)
	}
	return string(e.Code) + ": " + e.Detail
}

// Is matches by Code so errors.Is(err, ErrScopeMissing) holds for any detail.
func (e *Error) Is(target error) bool {
	other, ok := target.(*Error)
	return ok && other.Code == e.Code
}

func newError(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Detail: fmt.Sprintf(format, args...)}
}

// Sentinels for errors.Is. Match on Code; the Detail is not compared.
var (
	ErrTenantIdInvalid      = &Error{Code: CodeTenantIdInvalid}
	ErrScopeMissing         = &Error{Code: CodeScopeMissing}
	ErrScopeMismatch        = &Error{Code: CodeScopeMismatch}
	ErrAdmissionDenied      = &Error{Code: CodeAdmissionDenied}
	ErrMembershipStale      = &Error{Code: CodeMembershipStale}
	ErrTenantSuspended      = &Error{Code: CodeTenantSuspended}
	ErrPlacementMismatch    = &Error{Code: CodePlacementMismatch}
	ErrAdmissionStale       = &Error{Code: CodeAdmissionStale}
	ErrPrincipalUnverified  = &Error{Code: CodePrincipalUnverified}
	ErrSystemActorForbidden = &Error{Code: CodeSystemActorForbidden}
	// ErrOpaqueIdInvalid matches any invalid aggregate identifier.
	ErrOpaqueIdInvalid = &Error{Code: CodeOpaqueIdInvalid}
	// ErrGrantInvalid matches any malformed grant name.
	ErrGrantInvalid = &Error{Code: CodeGrantInvalid}
)
