package inbound

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpjson"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// problem is the error contract. It carries a stable code and a fixed message.
//
// The message is chosen here, from a closed set — it never contains the cause's
// text, the rejected input, a key, a digest or a product name. The cause goes
// to the log with the route as an attribute; the client gets the code.
type problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// The 404 a route family answers with. An import route says no such import; a
// product route says no such product, which covers both a product absent from
// the live version and a catalogue with no live version, because the
// application reports both as not found and a reader pre-empts the second by
// reading the catalogue's state first.
var (
	absentImport  = problem{"import_not_found", "no such import"}
	absentProduct = problem{"product_not_found", "no such product in the live catalogue, or the catalogue has no live version"}
)

// statusFor maps a use-case or domain error to a status and a stable code.
//
// Every admission failure collapses to one answer: the client learns that it
// was refused, not why. Whether the import exists for someone else, the
// membership lacks the grant, the tenant is suspended or the token was minted
// for another cell are all the same 403 or 404.
//
// The domain refusals are tested before the application codes they arrive
// under. The application wraps an illegal transition, a duplicate chunk and an
// exhausted activation bound as a version conflict, and the completeness,
// digest, range and reason refusals as a generic refusal, keeping the cause;
// each is a distinct thing the caller can act on, so each keeps its own code.
func statusFor(err error, absent problem) (int, problem) {
	switch {
	case err == nil:
		return http.StatusOK, problem{}

	case errors.Is(err, application.ErrNotAdmitted), errors.Is(err, sk.ErrScopeMismatch), errors.Is(err, domain.ErrInvalidScope):
		return http.StatusForbidden, problem{"not_admitted", "the principal is not admitted to act on this resource"}

	case errors.Is(err, application.ErrConfirmationRequired):
		return http.StatusUnprocessableEntity, problem{"confirmation_required", "the confirmation does not match this change; re-read the preview and confirm the phrase it names"}

	case errors.Is(err, domain.ErrIllegalTransition):
		return http.StatusConflict, problem{"illegal_transition", "the import's or catalogue's state does not allow this operation"}

	case errors.Is(err, domain.ErrDuplicateChunk):
		return http.StatusConflict, problem{"duplicate_chunk", "that chunk has already been accounted for in this import"}

	case errors.Is(err, domain.ErrImmutableVersion):
		return http.StatusConflict, problem{"immutable_version", "this catalogue holds as many activations as one catalogue may accumulate"}

	case errors.Is(err, domain.ErrNotActivated):
		return http.StatusConflict, problem{"not_activated", "the catalogue has never been activated, or that version was never the live catalogue and is not a rollback target"}

	case errors.Is(err, domain.ErrValidationIncomplete):
		return http.StatusUnprocessableEntity, problem{"validation_incomplete", "not every declared chunk has been read and checked; a partial file is not a catalogue"}

	case errors.Is(err, domain.ErrSourceMismatch):
		return http.StatusUnprocessableEntity, problem{"source_mismatch", "the digest declared for this import does not match the chunks actually read"}

	case errors.Is(err, domain.ErrDuplicateProduct):
		return http.StatusUnprocessableEntity, problem{"duplicate_product", "the same product is stated more than once in this import"}

	case errors.Is(err, domain.ErrChunkOutOfRange):
		return http.StatusBadRequest, problem{"chunk_out_of_range", "the chunk number or chunk count is outside what this import declared"}

	case errors.Is(err, domain.ErrInvalidChunk):
		return http.StatusBadRequest, problem{"invalid_chunk", "the chunk carries no usable digest or more products than one chunk may hold"}

	case errors.Is(err, domain.ErrInvalidReason):
		return http.StatusBadRequest, problem{"invalid_reason", "this decision records why; the request names no reason"}

	case errors.Is(err, application.ErrVersionConflict), errors.Is(err, domain.ErrVersionConflict):
		return http.StatusConflict, problem{"version_conflict", "the import or catalogue has changed since the version this request names"}

	case errors.Is(err, application.ErrNotFound):
		return http.StatusNotFound, absent

	case errors.Is(err, application.ErrInvalidCommand):
		return http.StatusBadRequest, problem{"invalid_request", "the request is not a valid catalogue command"}

	case errors.Is(err, application.ErrMisconfigured):
		return http.StatusInternalServerError, problem{"internal_error", "the request could not be completed"}
	}

	// An unrecognised domain validation failure is still the caller's mistake,
	// but the detail stays in the log.
	var domainErr *domain.Error
	if errors.As(err, &domainErr) {
		return http.StatusBadRequest, problem{"invalid_request", "the request is not a valid catalogue command"}
	}
	// What is left under the application's generic refusal is its own answer —
	// nothing to reclassify, nothing that would move — and a port failure it
	// wrapped the same way. The two share a code, and this adapter cannot
	// split them without reading the detail; splitting is the context owner's
	// result-shape decision, not a transport's.
	if errors.Is(err, application.ErrRefused) {
		return http.StatusConflict, problem{"refused", "the catalogue's current state does not allow this command"}
	}
	return http.StatusInternalServerError, problem{"internal_error", "the request could not be completed"}
}

// respond writes the success payload, or maps the error; absent is the 404 the
// route answers with when the application reports not found.
func (h *Handler) respond(w http.ResponseWriter, r *http.Request, status int, payload any, absent problem, err error) {
	if err != nil {
		code, p := statusFor(err, absent)
		h.refuse(w, r, code, p.Code, p.Message, err)
		return
	}
	h.write(w, r, status, payload)
}

func (h *Handler) write(w http.ResponseWriter, r *http.Request, status int, payload any) {
	if err := httpjson.Write(w, status, payload); err != nil {
		h.log.ErrorContext(r.Context(), "catalog: writing the response failed", slog.String("cause", causeFor(err)))
	}
}

// refuse writes the problem to the client and the cause to the log. The cause
// is a log attribute and nothing else: it is never a metric dimension, and it
// is never in the body of a refusal.
func (h *Handler) refuse(w http.ResponseWriter, r *http.Request, status int, code, message string, cause error) {
	attrs := []any{
		slog.Int("status", status),
		slog.String("errorCode", code),
		slog.String("method", r.Method),
		slog.String("route", r.Pattern),
	}
	if cause != nil {
		attrs = append(attrs, slog.String("cause", causeFor(cause)))
	}
	h.log.WarnContext(r.Context(), "catalog: request refused", attrs...)
	h.write(w, r, status, problem{Code: code, Message: message})
}

// causeFor renders an error chain for the log as the stable codes and rule
// details the typed errors carry, and as no more than the kind of error for
// anything untyped (httpjson.Cause, P-25): a decoder's refusal names the
// caller's field and a wrapped error may quote the caller's value, and neither
// belongs in a log line. This context's own typed errors are the ones the
// platform package cannot name, so they are recognised here.
func causeFor(err error) string { return httpjson.Cause(err, typedCause) }

func typedCause(err error) (string, string, bool) {
	switch typed := err.(type) {
	case *application.Error:
		return string(typed.Code), typed.Detail, true
	case *domain.Error:
		return string(typed.Code), typed.Detail, true
	}
	return "", "", false
}
