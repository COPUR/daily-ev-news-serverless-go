package inbound

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpjson"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

// problem is the error contract. It carries a stable code and a fixed message.
//
// The message is chosen here, from a closed set — it never contains the cause's
// text, the rejected input, an idempotency key, a reason a caller wrote or a
// storage key. The cause goes to the log with the tenant as an attribute; the
// client gets the code.
type problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// The closed refusal set. One code, one message; a code is never reworded. The
// two admission codes and their messages are httpauth's and are not restated
// here: contextFor writes the Refusal it is handed.
const (
	codeNotAdmitted         = "not_admitted"
	codeRunNotFound         = "run_not_found"
	codeDuplicate           = "duplicate"
	codeVersionConflict     = "version_conflict"
	codeIdempotencyConflict = "idempotency_conflict"
	codeIllegalTransition   = "illegal_transition"
	codeRetryExhausted      = "retry_exhausted"
	codeReasonRequired      = "reason_required"
	codeInvalidRequest      = "invalid_request"
	codeInvalidRequestBody  = "invalid_request_body"
	codeInternalError       = "internal_error"

	messageNotAdmitted         = "the principal is not admitted to act on this resource"
	messageRunNotFound         = "no such run"
	messageDuplicate           = "a run with that identifier already exists"
	messageVersionConflict     = "the run has changed since the version this request names"
	messageIdempotencyConflict = "this idempotency key was already used for a different run; a new run needs a new key"
	messageIllegalTransition   = "the run's state does not allow this operation"
	messageRetryExhausted      = "the stage has used its attempt budget; end the run"
	messageReasonRequired      = "failing a stage or a run records why"
	messageInvalidRequest      = "the request is not a valid pipeline command"
	messageInvalidRequestBody  = "the request body could not be read as this operation's contract"
	messageInternalError       = "the request could not be completed"
)

// statusFor maps a use-case or domain error to a status and a stable code.
//
// Every admission failure collapses to one answer: the client learns that it was
// refused, not why. Whether the run exists for someone else, the membership
// lacks the grant, the path named the wrong tenant or the context was a
// platform one are all the same 403 or 404.
//
// The domain causes are matched before the use-case codes that wrap them. The
// use case reports an illegal transition, a non-monotonic stage move and a
// stale version all as its version-conflict code, and an exhausted retry budget
// and a missing reason both as a generic refusal; its errors expose the cause
// through Unwrap, so the sentinel is still reachable, and matching it first is
// what keeps every illegal transition from collapsing into version_conflict and
// every refused command into an internal error.
func statusFor(err error) (int, problem) {
	switch {
	case err == nil:
		return http.StatusOK, problem{}

	case errors.Is(err, application.ErrNotAdmitted), errors.Is(err, sk.ErrScopeMismatch), errors.Is(err, domain.ErrInvalidScope):
		return http.StatusForbidden, problem{codeNotAdmitted, messageNotAdmitted}

	case errors.Is(err, application.ErrNotFound):
		return http.StatusNotFound, problem{codeRunNotFound, messageRunNotFound}

	case errors.Is(err, application.ErrAlreadyExists):
		return http.StatusConflict, problem{codeDuplicate, messageDuplicate}

	case errors.Is(err, domain.ErrIllegalTransition), errors.Is(err, domain.ErrStageNotMonotonic):
		return http.StatusConflict, problem{codeIllegalTransition, messageIllegalTransition}

	case errors.Is(err, domain.ErrRetryExhausted):
		return http.StatusConflict, problem{codeRetryExhausted, messageRetryExhausted}

	case errors.Is(err, domain.ErrInvalidReason):
		return http.StatusUnprocessableEntity, problem{codeReasonRequired, messageReasonRequired}

	case errors.Is(err, application.ErrVersionConflict), errors.Is(err, domain.ErrVersionConflict):
		return http.StatusConflict, problem{codeVersionConflict, messageVersionConflict}

	// The catalogue's code for a replayed key carrying a different intent. The
	// message names neither run nor the key: the key is the caller's, and the
	// run it already holds is not the caller's business to learn from a refusal.
	case errors.Is(err, application.ErrIdempotencyMismatch), errors.Is(err, domain.ErrIdempotencyMismatch):
		return http.StatusConflict, problem{codeIdempotencyConflict, messageIdempotencyConflict}

	case errors.Is(err, application.ErrInvalidCommand), errors.Is(err, domain.ErrInvalidId):
		return http.StatusBadRequest, problem{codeInvalidRequest, messageInvalidRequest}
	}

	// Everything else is not the caller's mistake: a port failure the use case
	// refused, a misconfiguration, a wiring defect (an empty actor cannot come
	// from an admitted context) or a stored row the domain would not rehydrate.
	// The detail stays in the log.
	return http.StatusInternalServerError, problem{codeInternalError, messageInternalError}
}

// refuseFor maps a use-case error onto the closed set and writes it. The
// admitted tenant rides along so the refusal is logged against it.
func (h *Handler) refuseFor(w http.ResponseWriter, r *http.Request, tctx sk.TenantContext, err error) {
	status, p := statusFor(err)
	tenant := ""
	if id, ok := tctx.TenantId(); ok {
		tenant = id.String()
	}
	h.refuse(w, r, status, p.Code, p.Message, err, tenant)
}

func (h *Handler) write(w http.ResponseWriter, r *http.Request, status int, payload any) {
	if err := httpjson.Write(w, status, payload); err != nil {
		h.log.ErrorContext(r.Context(), "workflowops: writing the response failed", slog.String("cause", causeFor(err)))
	}
}

// refuse writes the problem to the client and the cause to the log. The tenant
// is a log attribute; it is never a metric dimension, and it is never in the
// body of a refusal. The cause is a typed error's text, which by construction
// carries no input; the body of the request is never logged.
func (h *Handler) refuse(w http.ResponseWriter, r *http.Request, status int, code, message string, cause error, tenant string) {
	attrs := []any{
		slog.Int("status", status),
		slog.String("errorCode", code),
		slog.String("method", r.Method),
		slog.String("route", r.Pattern),
	}
	if tenant != "" {
		attrs = append(attrs, slog.String("tenantId", tenant))
	}
	if cause != nil {
		attrs = append(attrs, slog.String("cause", causeFor(cause)))
	}
	h.log.WarnContext(r.Context(), "workflowops: request refused", attrs...)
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
