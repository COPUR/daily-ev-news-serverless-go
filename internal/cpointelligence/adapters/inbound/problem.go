package inbound

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// problem is the error contract. It carries a stable code and a fixed message.
//
// The message is chosen here, from a closed set — it never contains the cause's
// text, the rejected input, a key, a token or a tenant. The cause goes to the
// log with the scope as an attribute; the client gets the code.
type problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// The closed refusal set. Six codes; nothing else is ever written.
//
// unauthenticated and not_admitted are httpauth's codes, so a client written
// against Content's adapter reads the same two here. not_admitted collapses a
// failed admission, a path tenant that disagrees with the context, a zero or
// foreign scope and a membership without cpo:read: a caller must not be able to
// tell "you are not in this tenant" from "you are, but you lack this
// capability". read_failed is the one refusal that earns a retry: the
// projection, not the request, is what could not be read.
var (
	problemUnauthenticated = problem{httpauth.CodeUnauthenticated, "the request carries no verified principal"}
	problemNotAdmitted     = problem{httpauth.CodeNotAdmitted, "the principal is not admitted to act on this resource"}
	problemStationNotFound = problem{"station_not_found", "no such station"}
	problemInvalidRequest  = problem{"invalid_request", "the request is not a valid CPO station query"}
	problemReadFailed      = problem{"read_failed", "the station projection could not be read"}
	problemInternalError   = problem{"internal_error", "the request could not be completed"}
)

// statusFor maps a use-case or domain error to a status and a stable code.
func statusFor(err error) (int, problem) {
	switch {
	case err == nil:
		return http.StatusOK, problem{}

	case errors.Is(err, sk.ErrScopeMismatch),
		errors.Is(err, application.ErrScopeRequired),
		errors.Is(err, application.ErrForbidden):
		return http.StatusForbidden, problemNotAdmitted

	case errors.Is(err, application.ErrNotFound):
		return http.StatusNotFound, problemStationNotFound

	case errors.Is(err, application.ErrInvalidQuery):
		return http.StatusBadRequest, problemInvalidRequest

	case errors.Is(err, application.ErrReadFailed):
		return http.StatusServiceUnavailable, problemReadFailed
	}

	// An unrecognised domain validation failure is still the caller's mistake,
	// but the detail stays in the log.
	var domainErr *domain.Error
	if errors.As(err, &domainErr) {
		return http.StatusBadRequest, problemInvalidRequest
	}
	return http.StatusInternalServerError, problemInternalError
}

// respond writes the success payload, or maps the error.
func (h *Handler) respond(w http.ResponseWriter, r *http.Request, scope sk.DataScope, status int, payload any, err error) {
	if err != nil {
		code, p := statusFor(err)
		h.refuse(w, r, scope, code, p, err)
		return
	}
	h.write(w, r, status, payload)
}

func (h *Handler) write(w http.ResponseWriter, r *http.Request, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if payload == nil {
		return
	}
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		h.log.ErrorContext(r.Context(), "cpo: writing the response failed", slog.String("error", err.Error()))
	}
}

// refuse writes the problem to the client and the cause to the log. The scope
// — and so the tenant — is a log attribute when one was derived; it is never a
// metric dimension, and it is never in the body of a refusal.
func (h *Handler) refuse(w http.ResponseWriter, r *http.Request, scope sk.DataScope, status int, p problem, cause error) {
	attrs := []any{
		slog.Int("status", status),
		slog.String("errorCode", p.Code),
		slog.String("method", r.Method),
		slog.String("route", r.Pattern),
	}
	if scope.Validate() == nil {
		attrs = append(attrs, slog.String("scope", scope.String()))
	}
	if cause != nil {
		attrs = append(attrs, slog.String("cause", cause.Error()))
	}
	h.log.WarnContext(r.Context(), "cpo: request refused", attrs...)
	h.write(w, r, status, p)
}
