package httpjson

import (
	"errors"
	"fmt"
	"strings"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Typed recognises a bounded context's own typed errors — its application and
// domain Error types, which this package cannot import — and answers their
// stable code and rule detail. It reports false for anything else, which
// Cause then renders by the rules below.
//
// A context's details are written by this repository never to include the
// input they rejected, which is why the code and the detail may be logged and
// the error's Error() may not: Error() is whatever the error's author chose,
// and for an untyped error that is often the caller's text.
type Typed func(err error) (code, detail string, ok bool)

// Coded is an error that carries its own stable code and fixed detail, for
// an error no Typed hook can name: one declared in a context's
// adapters/outbound, which its inbound adapter may not import, or in any
// other package outside the hook's reach (N-67).
//
// Implementing it is a promise the Typed hook otherwise makes: CauseCode is
// stable, and CauseDetail is written in this repository from constants and
// never carries the input the error refused, a key, a path, a URL or anything
// a far side wrote. Cause logs both. It does not log Error(), and it renders
// whatever the error wraps by these same rules.
type Coded interface {
	error
	CauseCode() string
	CauseDetail() string
}

// unknownFieldPrefix is the fixed part of encoding/json's refusal of a field
// a strict decoder does not know. What follows it is the field name, which is
// the caller's.
const unknownFieldPrefix = "json: unknown field"

// maxChain bounds the walk. An error whose Unwrap answers itself, or a chain
// built in a loop, would otherwise hold the log line open forever.
const maxChain = 32

// Cause renders an error chain for a log line as the stable codes and rule
// details its typed errors carry, and as no more than the kind of error for
// anything untyped. It is the only rendering of an error an inbound adapter
// writes to a log (P-25: payloads never appear in logs).
//
// The walk follows errors.Unwrap, and a multi-error's branches. Each link is,
// in order: what typed recognises; a shared-kernel Error or a DecodeError as
// its code and detail; an httpauth Refusal as its code alone; a Coded error as
// its code and detail; the decoder's unknown-field refusal as its fixed
// prefix, without the field; and anything
// else as its Go type. Links are joined outermost first with " <- ". A nil
// error renders as the empty string.
func Cause(err error, typed Typed) string {
	depth := 0
	return strings.Join(chain(nil, err, typed, &depth), " <- ")
}

func chain(parts []string, err error, typed Typed, depth *int) []string {
	for e := err; e != nil; e = errors.Unwrap(e) {
		if *depth >= maxChain {
			return append(parts, "…")
		}
		*depth++
		parts = append(parts, link(e, typed))

		// errors.Unwrap answers nil for a multi-error, which ends this walk;
		// its branches are rendered here instead, each as its own chain.
		if multi, ok := e.(interface{ Unwrap() []error }); ok {
			var branches []string
			for _, branch := range multi.Unwrap() {
				branches = append(branches, strings.Join(chain(nil, branch, typed, depth), " <- "))
			}
			parts = append(parts, "["+strings.Join(branches, " | ")+"]")
		}
	}
	return parts
}

func link(e error, typed Typed) string {
	if typed != nil {
		if code, detail, ok := typed(e); ok {
			return codeAndDetail(code, detail)
		}
	}
	switch t := e.(type) {
	case *sk.Error:
		return codeAndDetail(string(t.Code), t.Detail)
	case *DecodeError:
		return codeAndDetail(string(t.Code), t.Detail)
	case *httpauth.Refusal:
		// The refusal's Error() appends its cause's text; the cause is the
		// next link and is rendered by these same rules.
		return t.Code
	case Coded:
		return codeAndDetail(t.CauseCode(), t.CauseDetail())
	}
	if strings.HasPrefix(e.Error(), unknownFieldPrefix) {
		return unknownFieldPrefix
	}
	return fmt.Sprintf("%T", e)
}

func codeAndDetail(code, detail string) string {
	if detail == "" {
		return code
	}
	return code + ": " + detail
}
