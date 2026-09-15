package domain

import "fmt"

// ErrorCode is the stable, machine-readable code of a domain error
// (development plan section 7.4). Codes never change once released.
type ErrorCode string

const (
	// CodeInvalidId is a malformed identifier.
	CodeInvalidId ErrorCode = "cpo.id.invalid"
	// CodeInvalidProvenance is an incomplete or malformed provenance.
	CodeInvalidProvenance ErrorCode = "cpo.provenance.invalid"
	// CodeInvalidStation is a station snapshot that breaks an invariant.
	CodeInvalidStation ErrorCode = "cpo.station.invalid"
	// CodeInvalidSocket is a socket that breaks an invariant.
	CodeInvalidSocket ErrorCode = "cpo.socket.invalid"
	// CodeInvalidTariff is a tariff snapshot that breaks an invariant.
	CodeInvalidTariff ErrorCode = "cpo.tariff.invalid"
	// CodeInvalidOperator is an operator profile that breaks an invariant.
	CodeInvalidOperator ErrorCode = "cpo.operator.invalid"
	// CodeInvalidWatch is a watch reference that breaks an invariant.
	CodeInvalidWatch ErrorCode = "cpo.watch.invalid"
	// CodeRevisionConflict is a correction that does not follow the current
	// revision or does not change the observed content.
	CodeRevisionConflict ErrorCode = "cpo.revision.conflict"
	// CodeCurrencyMismatch is money in two currencies inside one fact.
	CodeCurrencyMismatch ErrorCode = "cpo.currency.mismatch"
)

// Error is a typed domain error. Detail names the rule, never a payload.
type Error struct {
	Code   ErrorCode
	Field  string
	Detail string
}

func (e *Error) Error() string {
	if e.Field == "" {
		return fmt.Sprintf("cpointelligence: %s: %s", e.Code, e.Detail)
	}
	return fmt.Sprintf("cpointelligence: %s: %s: %s", e.Code, e.Field, e.Detail)
}

// Is matches on the error code so that errors.Is(err, ErrInvalidStation)
// holds for every station invariant.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

// Sentinels for errors.Is.
var (
	ErrInvalidId         = &Error{Code: CodeInvalidId}
	ErrInvalidProvenance = &Error{Code: CodeInvalidProvenance}
	ErrInvalidStation    = &Error{Code: CodeInvalidStation}
	ErrInvalidSocket     = &Error{Code: CodeInvalidSocket}
	ErrInvalidTariff     = &Error{Code: CodeInvalidTariff}
	ErrInvalidOperator   = &Error{Code: CodeInvalidOperator}
	ErrInvalidWatch      = &Error{Code: CodeInvalidWatch}
	ErrRevisionConflict  = &Error{Code: CodeRevisionConflict}
	ErrCurrencyMismatch  = &Error{Code: CodeCurrencyMismatch}
)

func invalid(code ErrorCode, field, detail string) error {
	return &Error{Code: code, Field: field, Detail: detail}
}
