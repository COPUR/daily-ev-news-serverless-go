package cursor

// Code is a stable, machine-readable cursor error code. Codes are part of the
// contract and are never reworded.
type Code string

// The codes. A caller compares with errors.Is against the sentinels below,
// which match on Code alone.
const (
	// CodeMalformed: the token is empty, too long, not canonical base64url,
	// of an unknown version, or too short to carry a key id, a cursor and a
	// MAC.
	CodeMalformed Code = "cursor_malformed"
	// CodeUnknownKey: the token names a key the ring no longer verifies with,
	// for example one that has been rotated out.
	CodeUnknownKey Code = "cursor_unknown_key"
	// CodeSignatureInvalid: the MAC does not verify. A forged token, one
	// presented under another scope, and one presented for another listing or
	// filter all end here.
	CodeSignatureInvalid Code = "cursor_signature_invalid"
	// CodeScopeInvalid: the scope was never set.
	CodeScopeInvalid Code = "cursor_scope_invalid"
	// CodeBindingInvalid: the listing is empty or out of bounds, or a filter
	// has too many values or a value out of bounds.
	CodeBindingInvalid Code = "cursor_binding_invalid"
	// CodeInnerInvalid: the inner cursor to seal is empty or too long.
	CodeInnerInvalid Code = "cursor_inner_invalid"
	// CodeKeyInvalid: a key id outside the grammar, or key material that is
	// too short or too long.
	CodeKeyInvalid Code = "cursor_key_invalid"
	// CodeKeyRingInvalid: a ring with no signing key, a repeated key id or
	// more previous keys than the bound; or a ring that could not answer.
	CodeKeyRingInvalid Code = "cursor_key_ring_invalid"
	// CodeKeyMissing: a development key source was asked for and its variable
	// is unset.
	CodeKeyMissing Code = "cursor_key_missing"
	// CodeDeployedRuntime: the development key source was asked for in a
	// deployed runtime.
	CodeDeployedRuntime Code = "cursor_key_source_in_deployed_runtime"
)

// Error is a cursor failure. Its Detail is safe to log: it never contains a
// token, an inner cursor, a filter value or key material.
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

// Is matches by Code, so errors.Is(err, ErrSignatureInvalid) holds for any
// detail.
func (e *Error) Is(target error) bool {
	other, ok := target.(*Error)
	return ok && other.Code == e.Code
}

func newError(code Code, detail string) *Error { return &Error{Code: code, Detail: detail} }

// Sentinels for errors.Is.
var (
	ErrMalformed        = &Error{Code: CodeMalformed}
	ErrUnknownKey       = &Error{Code: CodeUnknownKey}
	ErrSignatureInvalid = &Error{Code: CodeSignatureInvalid}
	ErrScopeInvalid     = &Error{Code: CodeScopeInvalid}
	ErrBindingInvalid   = &Error{Code: CodeBindingInvalid}
	ErrInnerInvalid     = &Error{Code: CodeInnerInvalid}
	ErrKeyInvalid       = &Error{Code: CodeKeyInvalid}
	ErrKeyRingInvalid   = &Error{Code: CodeKeyRingInvalid}
	ErrKeyMissing       = &Error{Code: CodeKeyMissing}
	ErrDeployedRuntime  = &Error{Code: CodeDeployedRuntime}
)
