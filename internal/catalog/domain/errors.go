// Package domain holds the Product catalog context's aggregates and the
// vocabulary they are written in.
//
// Product catalog is a Supporting subdomain: it is not what the platform
// competes on, but the rest of the platform is wrong without it. It owns three
// facts and no others — what a product is, what a catalogue import did, and
// what a reclassification changed and how to undo it. Vendors, categories and
// warehouses are reference values it holds by reference and never creates, so
// importing a catalogue cannot quietly make this context the authority for a
// fact another context states (P-01).
//
// Everything here is scope-first. A Product is minted inside a scope and no
// constructor accepts one from a caller, so a cross-tenant product is not
// forbidden by a rule — it is unrepresentable.
package domain

import "fmt"

// Code is the stable reason this domain refused. A caller tests the code, not
// the wording, so the prose can be improved without breaking anyone.
type Code string

const (
	CodeInvalidId         Code = "catalog_invalid_id"
	CodeInvalidSku        Code = "catalog_invalid_sku"
	CodeInvalidReference  Code = "catalog_invalid_reference"
	CodeInvalidInventory  Code = "catalog_invalid_inventory"
	CodeInvalidObjectRef  Code = "catalog_invalid_object_ref"
	CodeInvalidProduct    Code = "catalog_invalid_product"
	CodeInvalidPrice      Code = "catalog_invalid_price"
	CodeInvalidTransition Code = "catalog_invalid_transition"
	CodeVersionConflict   Code = "catalog_version_conflict"
	CodeInvalidImport     Code = "catalog_invalid_import"
	CodeHashMismatch      Code = "catalog_hash_mismatch"
	CodeInvalidMigration  Code = "catalog_invalid_migration"
	CodeNothingToRollBack Code = "catalog_nothing_to_roll_back"
	CodeAlreadyRolledBack Code = "catalog_already_rolled_back"
	CodeScopeMismatch     Code = "catalog_scope_mismatch"
	CodeInvalidActor      Code = "catalog_invalid_actor"
	CodeInvalidReason     Code = "catalog_invalid_reason"
)

// Error is a typed refusal.
type Error struct {
	Code   Code
	Detail string
}

func (e *Error) Error() string { return string(e.Code) + ": " + e.Detail }

// Is matches on the code so errors.Is tests the reason.
func (e *Error) Is(target error) bool {
	other, ok := target.(*Error)
	return ok && other.Code == e.Code
}

func newError(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Detail: fmt.Sprintf(format, args...)}
}

// Sentinels for errors.Is.
var (
	ErrInvalidId         = &Error{Code: CodeInvalidId}
	ErrInvalidSku        = &Error{Code: CodeInvalidSku}
	ErrInvalidReference  = &Error{Code: CodeInvalidReference}
	ErrInvalidInventory  = &Error{Code: CodeInvalidInventory}
	ErrInvalidObjectRef  = &Error{Code: CodeInvalidObjectRef}
	ErrInvalidProduct    = &Error{Code: CodeInvalidProduct}
	ErrInvalidPrice      = &Error{Code: CodeInvalidPrice}
	ErrInvalidTransition = &Error{Code: CodeInvalidTransition}
	ErrVersionConflict   = &Error{Code: CodeVersionConflict}
	ErrInvalidImport     = &Error{Code: CodeInvalidImport}
	ErrHashMismatch      = &Error{Code: CodeHashMismatch}
	ErrInvalidMigration  = &Error{Code: CodeInvalidMigration}
	ErrNothingToRollBack = &Error{Code: CodeNothingToRollBack}
	ErrAlreadyRolledBack = &Error{Code: CodeAlreadyRolledBack}
	ErrScopeMismatch     = &Error{Code: CodeScopeMismatch}
	ErrInvalidActor      = &Error{Code: CodeInvalidActor}
	ErrInvalidReason     = &Error{Code: CodeInvalidReason}
)
