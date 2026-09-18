// Package domain is Product catalog: loading a vendor's product file into this
// platform, checking it before anyone can see it, and being able to go back.
//
// Three rules shape everything here. The same file loaded twice is one import.
// Nothing becomes visible until every part of it has been checked. And a
// version that was once active never changes again, because a version that
// could change is not something you can roll back to.
package domain

import "fmt"

// Code is a stable, machine-readable reason. It never carries the value that
// was rejected.
type Code string

const (
	CodeInvalidScope  Code = "catalog_invalid_scope"
	CodeInvalidId     Code = "catalog_invalid_id"
	CodeInvalidSource Code = "catalog_invalid_source"
	CodeInvalidChunk  Code = "catalog_invalid_chunk"
	// CodeSourceMismatch is the digest declared up front disagreeing with the
	// chunks actually read. It is a refusal to activate a file nobody loaded.
	CodeSourceMismatch       Code = "catalog_source_mismatch"
	CodeChunkOutOfRange      Code = "catalog_chunk_out_of_range"
	CodeDuplicateChunk       Code = "catalog_duplicate_chunk"
	CodeValidationIncomplete Code = "catalog_validation_incomplete"
	CodeInvalidProduct       Code = "catalog_invalid_product"
	CodeDuplicateProduct     Code = "catalog_duplicate_product"
	CodeImmutableVersion     Code = "catalog_immutable_version"
	CodeIllegalTransition    Code = "catalog_illegal_transition"
	CodeUnknownState         Code = "catalog_unknown_state"
	CodeVersionConflict      Code = "catalog_version_conflict"
	CodeNotActivated         Code = "catalog_not_activated"
	CodeInvalidActor         Code = "catalog_invalid_actor"
	CodeInvalidReason        Code = "catalog_invalid_reason"
	CodeConfirmationMissing  Code = "catalog_confirmation_missing"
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
	ErrInvalidSource        = &Error{Code: CodeInvalidSource}
	ErrInvalidChunk         = &Error{Code: CodeInvalidChunk}
	ErrSourceMismatch       = &Error{Code: CodeSourceMismatch}
	ErrChunkOutOfRange      = &Error{Code: CodeChunkOutOfRange}
	ErrDuplicateChunk       = &Error{Code: CodeDuplicateChunk}
	ErrValidationIncomplete = &Error{Code: CodeValidationIncomplete}
	ErrInvalidProduct       = &Error{Code: CodeInvalidProduct}
	ErrDuplicateProduct     = &Error{Code: CodeDuplicateProduct}
	ErrImmutableVersion     = &Error{Code: CodeImmutableVersion}
	ErrIllegalTransition    = &Error{Code: CodeIllegalTransition}
	ErrUnknownState         = &Error{Code: CodeUnknownState}
	ErrVersionConflict      = &Error{Code: CodeVersionConflict}
	ErrNotActivated         = &Error{Code: CodeNotActivated}
	ErrInvalidActor         = &Error{Code: CodeInvalidActor}
	ErrInvalidReason        = &Error{Code: CodeInvalidReason}
	ErrConfirmationMissing  = &Error{Code: CodeConfirmationMissing}
)
