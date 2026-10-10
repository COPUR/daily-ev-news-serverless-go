package keygrammar

// Code is a stable, machine-readable key-construction error code. Codes are
// part of the contract and are never reworded.
type Code string

// The codes. A caller compares with errors.Is against the sentinels below,
// which match on Code alone.
const (
	// CodeScopeMissing: the scope was never set, or is a tenant scope with no
	// tenant.
	CodeScopeMissing Code = "key_scope_missing"
	// CodeScopeWrong: a tenant builder was handed the platform scope, or a
	// platform builder a tenant scope.
	CodeScopeWrong Code = "key_scope_wrong"
	// CodeScopeMismatch: two inputs name different scopes, for example a base
	// key of Tenant A offered to Tenant B's inventory.
	CodeScopeMismatch Code = "key_scope_mismatch"
	// CodeTokenInvalid: a TYPE, label, query, operation or consumer is not an
	// upper-case token.
	CodeTokenInvalid Code = "key_token_invalid"
	// CodeTokenReserved: the token opens a structural form and cannot be used
	// by a generic builder.
	CodeTokenReserved Code = "key_token_reserved"
	// CodeIdentifierInvalid: an identifier is empty, too long, not UTF-8, or
	// carries '#', a control character or white space.
	CodeIdentifierInvalid Code = "key_identifier_invalid"
	// CodeOrdinalInvalid: an ordinal is out of its fixed-width range.
	CodeOrdinalInvalid Code = "key_ordinal_invalid"
	// CodeTimeInvalid: a time is zero or outside years 0000..9999, or a key
	// time does not parse canonically.
	CodeTimeInvalid Code = "key_time_invalid"
	// CodeBucketInvalid: an unknown bucket scheme, or a bucket that scheme
	// does not contain.
	CodeBucketInvalid Code = "key_bucket_invalid"
	// CodeKeyTooLong: the rendered key exceeds the key attribute bound.
	CodeKeyTooLong Code = "key_too_long"
	// CodeKeyInvalid: a zero key value was supplied where a rendered key is
	// required.
	CodeKeyInvalid Code = "key_invalid"
)

// Error is a key-construction failure. Its Detail is safe to log: it never
// contains the rejected input.
type Error struct {
	Code   Code
	Detail string
	cause  error
}

func (e *Error) Error() string {
	if e.Detail == "" {
		return string(e.Code)
	}
	return string(e.Code) + ": " + e.Detail
}

// Is matches by Code, so errors.Is(err, ErrScopeWrong) holds for any detail.
func (e *Error) Is(target error) bool {
	other, ok := target.(*Error)
	return ok && other.Code == e.Code
}

// Unwrap yields the kernel's own error for an unset scope, so a caller may
// also match sharedkernel.ErrScopeMissing.
func (e *Error) Unwrap() error { return e.cause }

// CauseCode and CauseDetail let a log line name a key refusal by its code and
// detail (httpjson.Coded, N-67). A context's key builders return this type
// across their own package boundary, where no inbound adapter's hook can name
// it. The detail is the one documented above as safe to log.
func (e *Error) CauseCode() string   { return string(e.Code) }
func (e *Error) CauseDetail() string { return e.Detail }

func newError(code Code, detail string) *Error { return &Error{Code: code, Detail: detail} }

// Sentinels for errors.Is.
var (
	ErrScopeMissing      = &Error{Code: CodeScopeMissing}
	ErrScopeWrong        = &Error{Code: CodeScopeWrong}
	ErrScopeMismatch     = &Error{Code: CodeScopeMismatch}
	ErrTokenInvalid      = &Error{Code: CodeTokenInvalid}
	ErrTokenReserved     = &Error{Code: CodeTokenReserved}
	ErrIdentifierInvalid = &Error{Code: CodeIdentifierInvalid}
	ErrOrdinalInvalid    = &Error{Code: CodeOrdinalInvalid}
	ErrTimeInvalid       = &Error{Code: CodeTimeInvalid}
	ErrBucketInvalid     = &Error{Code: CodeBucketInvalid}
	ErrKeyTooLong        = &Error{Code: CodeKeyTooLong}
	ErrKeyInvalid        = &Error{Code: CodeKeyInvalid}
)
