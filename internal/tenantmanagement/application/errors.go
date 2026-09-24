package application

import "fmt"

// Code is the stable reason admission refused. Every refusal names one, so a
// caller can tell a malformed request from a denied one without reading prose
// and without learning anything about the tenant it asked for.
type Code string

const (
	CodeMisconfigured        Code = "tenantmanagement_service_misconfigured"
	CodeInvalidCommand       Code = "tenantmanagement_invalid_command"
	CodeUnverifiedPrincipal  Code = "tenantmanagement_unverified_principal"
	CodeNotFound             Code = "tenantmanagement_not_found"
	CodeScopeMismatch        Code = "tenantmanagement_scope_mismatch"
	CodeNotAdmissible        Code = "tenantmanagement_tenant_not_admissible"
	CodeNotAMember           Code = "tenantmanagement_not_a_member"
	CodeWrongCell            Code = "tenantmanagement_wrong_cell"
	CodeResidencyViolation   Code = "tenantmanagement_residency_violation"
	CodeServiceNotAllowlised Code = "tenantmanagement_service_not_allowlisted"
)

// Error is a typed refusal carrying its cause without exposing it to a caller.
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

// Is matches on the code, so a caller tests the reason and not the wording.
func (e *Error) Is(target error) bool {
	other, ok := target.(*Error)
	return ok && other.Code == e.Code
}

// Unwrap exposes the cause to errors.Is and errors.As, not to a response.
func (e *Error) Unwrap() error { return e.cause }

func newError(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Detail: fmt.Sprintf(format, args...)}
}

// Sentinels for errors.Is.
var (
	// ErrMissingPort rejects a service constructed without a port.
	ErrMissingPort = &Error{Code: CodeMisconfigured}
	// ErrMalformedRequest rejects a request with no asserted tenant, no
	// bounded context or no nonce.
	ErrMalformedRequest = &Error{Code: CodeInvalidCommand}
	// ErrUnverifiedPrincipal rejects a request whose principal was never
	// verified upstream.
	ErrUnverifiedPrincipal = &Error{Code: CodeUnverifiedPrincipal}
	// ErrNotFound is what a repository returns for an absent record, and what
	// admission returns when a record it needs is absent.
	ErrNotFound = &Error{Code: CodeNotFound}
	// ErrScopeMismatch rejects a record that belongs to another tenant.
	ErrScopeMismatch = &Error{Code: CodeScopeMismatch}
	// ErrTenantNotAdmissible rejects a tenant in any lifecycle state but
	// active.
	ErrTenantNotAdmissible = &Error{Code: CodeNotAdmissible}
	// ErrNotAMember rejects a subject with no live membership of the tenant.
	ErrNotAMember = &Error{Code: CodeNotAMember}
	// ErrWrongCell rejects a cell assertion that does not match the current
	// placement.
	ErrWrongCell = &Error{Code: CodeWrongCell}
	// ErrResidencyViolation rejects a tenant placed outside its own residency
	// eligibility.
	ErrResidencyViolation = &Error{Code: CodeResidencyViolation}
	// ErrServiceNotAllowlisted rejects a system service that is not
	// allowlisted for this tenant and command family.
	ErrServiceNotAllowlisted = &Error{Code: CodeServiceNotAllowlised}
)

// Codes the administration use case adds. They are separate from admission's
// because they answer a different question: admission asks whether a caller
// may act at all and collapses every refusal onto one answer, while
// administration acts for a platform principal who already holds a
// platform-scope system context and is entitled to be told which record was
// missing or which version moved.
const (
	CodeNotPlatformScoped  Code = "tenantmanagement_not_platform_scoped"
	CodeTenantNotFound     Code = "tenantmanagement_tenant_not_found"
	CodeMembershipNotFound Code = "tenantmanagement_membership_not_found"
	CodeMembershipExists   Code = "tenantmanagement_membership_exists"
	CodeVersionConflict    Code = "tenantmanagement_version_conflict"
	CodeIllegalTransition  Code = "tenantmanagement_illegal_transition"
)

// Sentinels the administration use case adds.
var (
	// ErrNotPlatformScoped rejects an administration call that does not
	// carry a system context in the platform scope. Administration reads and
	// writes across tenants, so the one context that may drive it is the one
	// the kernel mints for an allowlisted service under PlatformScope; a
	// tenant context, however well granted, is refused before any port is
	// touched.
	ErrNotPlatformScoped = &Error{Code: CodeNotPlatformScoped}
	// ErrTenantNotFound reports that no account exists for the tenant named.
	// It is distinct from ErrNotFound on purpose: on the admission routes an
	// absent record must not tell an unauthorized caller which tenants
	// exist, so it collapses to not_admitted; here the caller can already
	// list every tenant, so withholding it would hide a typo and reveal
	// nothing.
	ErrTenantNotFound = &Error{Code: CodeTenantNotFound}
	// ErrMembershipNotFound reports that the tenant has no membership for
	// the subject named.
	ErrMembershipNotFound = &Error{Code: CodeMembershipNotFound}
	// ErrMembershipExists rejects granting a membership to a subject that
	// already has one. The second grant would silently reset the version to
	// 1, which would un-fence every context issued against the first.
	ErrMembershipExists = &Error{Code: CodeMembershipExists}
	// ErrVersionConflict rejects a command whose expected version or epoch
	// is not the record's current one. It is raised before the aggregate is
	// asked to transition, so staleness never reaches a screen dressed as a
	// malformed request.
	ErrVersionConflict = &Error{Code: CodeVersionConflict}
	// ErrIllegalTransition rejects a command the record's current state does
	// not allow. It has two producers, and both are guards the aggregates do
	// not perform themselves. A lifecycle step is refused when the account
	// has left the state the step is legal from. A membership command is
	// refused when the membership is revoked: the aggregate allows both
	// ChangeGrants and a second Revoke and would advance the version each
	// time (membership.go), which the operator surface document recorded as
	// a guard a use case owes, so that an operator is never told they
	// changed something that was already gone.
	ErrIllegalTransition = &Error{Code: CodeIllegalTransition}
)

// Codes the never-reuse ledger adds (ADR-0013 clause 8). Neither is answered
// on any HTTP route yet: provisioning and the terminal transaction are the
// broker's (FN-WRK-29) aliases, which have no inbound adapter here.
const (
	CodeTenantIdNotReusable Code = "tenantmanagement_tenant_id_not_reusable"
	CodeTenantTombstoned    Code = "tenantmanagement_tenant_tombstoned"
)

// Sentinels the never-reuse ledger adds.
var (
	// ErrTenantIdNotReusable refuses provisioning a tenant identifier the
	// DATA-16 ledger already holds a reservation for, whether its tenant is
	// live or tombstoned. It is what the exact tenant-id condition check
	// and the bootstrap transaction's attribute_not_exists condition both
	// answer, so a caller cannot tell which of the two refused it.
	ErrTenantIdNotReusable = &Error{Code: CodeTenantIdNotReusable}
	// ErrTenantTombstoned refuses any write to a tenant whose terminal
	// transaction has committed: a second terminal attempt, or an account
	// save over the tombstone. The tombstone is appended once and nothing
	// follows it.
	ErrTenantTombstoned = &Error{Code: CodeTenantTombstoned}
)
