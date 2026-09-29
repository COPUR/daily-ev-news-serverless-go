package httpjson

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// DecodeCode names why a request body was refused. The set is closed.
type DecodeCode string

const (
	CodeBodyTooLarge       DecodeCode = "request_body_too_large"
	CodeBodyEmpty          DecodeCode = "request_body_empty"
	CodeBodyTruncated      DecodeCode = "request_body_truncated"
	CodeBodyMalformed      DecodeCode = "request_body_malformed"
	CodeBodyWrongType      DecodeCode = "request_body_wrong_type"
	CodeBodyUnknownField   DecodeCode = "request_body_unknown_field"
	CodeBodySecondDocument DecodeCode = "request_body_second_document"
)

// DecodeError is Decode's refusal. It carries a code and a detail written
// here, from numbers and fixed text only; it deliberately does not wrap the
// decoder's own error, whose text names the caller's field or quotes the
// caller's bytes, so no walk of the chain can reach them.
type DecodeError struct {
	Code   DecodeCode
	Detail string
}

func (e *DecodeError) Error() string { return codeAndDetail(string(e.Code), e.Detail) }

// Is matches by Code, so errors.Is(err, ErrBodyEmpty) holds for any detail.
func (e *DecodeError) Is(target error) bool {
	other, ok := target.(*DecodeError)
	return ok && other.Code == e.Code
}

// Sentinels for errors.Is. Match on Code; the Detail is not compared.
var (
	ErrBodyTooLarge       = &DecodeError{Code: CodeBodyTooLarge}
	ErrBodyEmpty          = &DecodeError{Code: CodeBodyEmpty}
	ErrBodyTruncated      = &DecodeError{Code: CodeBodyTruncated}
	ErrBodyMalformed      = &DecodeError{Code: CodeBodyMalformed}
	ErrBodyWrongType      = &DecodeError{Code: CodeBodyWrongType}
	ErrBodyUnknownField   = &DecodeError{Code: CodeBodyUnknownField}
	ErrBodySecondDocument = &DecodeError{Code: CodeBodySecondDocument}
)

// Decode reads exactly one JSON document of at most maxBytes bytes from the
// request body into into, refusing a field the contract does not have (P-14:
// closed contracts are decoded strictly, and sizes are bounded before
// decoding).
//
// On success it answers 0 and nil. On refusal it answers the status the
// transport owes — 413 for a body over the bound, 400 for everything else —
// and a *DecodeError. The caller chooses the problem it answers with and
// passes the error to its log through Cause; the error never names what the
// caller sent.
//
// A body that is empty or only whitespace is ErrBodyEmpty, which a route
// whose body is optional may accept. Anything after the first document other
// than whitespace is ErrBodySecondDocument.
func Decode(w http.ResponseWriter, r *http.Request, into any, maxBytes int64) (int, error) {
	if r.Body == nil {
		return http.StatusBadRequest, &DecodeError{Code: CodeBodyEmpty, Detail: "the request has no body"}
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(into); err != nil {
		refusal := classify(err)
		if refusal.Code == CodeBodyTooLarge {
			return http.StatusRequestEntityTooLarge, refusal
		}
		return http.StatusBadRequest, refusal
	}
	if err := dec.Decode(new(struct{})); !errors.Is(err, io.EOF) {
		return http.StatusBadRequest, &DecodeError{Code: CodeBodySecondDocument, Detail: "the request body carries more than one document"}
	}
	return 0, nil
}

// classify turns the decoder's error into a refusal that keeps its kind and
// drops its text. A type error's Field is not kept either: under a map-typed
// contract field it is a path through keys the caller chose.
func classify(err error) *DecodeError {
	var (
		tooLarge  *http.MaxBytesError
		syntax    *json.SyntaxError
		wrongType *json.UnmarshalTypeError
	)
	switch {
	case errors.As(err, &tooLarge):
		return &DecodeError{Code: CodeBodyTooLarge, Detail: fmt.Sprintf("the body exceeds the bound of %d bytes", tooLarge.Limit)}
	case errors.Is(err, io.EOF):
		return &DecodeError{Code: CodeBodyEmpty, Detail: "the body is empty"}
	case errors.Is(err, io.ErrUnexpectedEOF):
		return &DecodeError{Code: CodeBodyTruncated, Detail: "the body ends inside a document"}
	case errors.As(err, &syntax):
		return &DecodeError{Code: CodeBodyMalformed, Detail: fmt.Sprintf("syntax error at byte %d", syntax.Offset)}
	case errors.As(err, &wrongType):
		return &DecodeError{Code: CodeBodyWrongType, Detail: "a value has a JSON type the contract does not accept"}
	case strings.HasPrefix(err.Error(), unknownFieldPrefix):
		return &DecodeError{Code: CodeBodyUnknownField, Detail: "the body names a field this contract does not have"}
	}
	return &DecodeError{Code: CodeBodyMalformed, Detail: "the body could not be read as this contract"}
}
