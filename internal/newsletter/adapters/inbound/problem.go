package inbound

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpjson"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// problem is the error contract. It carries a stable code and a fixed message.
//
// The message is chosen here, from a closed set — it never contains the cause's
// text, the rejected input, a key, a hash, a token or a newsletter body. The
// cause goes to the log with the tenant as an attribute; the client gets the
// code.
type problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// The closed refusal set. unauthenticated and not_admitted before admission
// come from httpauth with their own fixed messages; everything below is what
// a use case or the decoder can answer once a context exists.
const (
	codeNotAdmitted        = httpauth.CodeNotAdmitted
	codeModelMayNotApprove = "model_may_not_approve"
	codeNotFound           = "newsletter_not_found"
	codeAlreadyExists      = "newsletter_already_exists"
	codeVersionConflict    = "version_conflict"
	codeIllegalTransition  = "illegal_transition"
	codeVersionImmutable   = "version_immutable"
	codeApprovalStale      = "approval_stale"
	codeNotApproved        = "not_approved"
	codeInvalidVersion     = "invalid_version"
	codeInvalidRequest     = "invalid_request"
	codeInvalidRequestBody = "invalid_request_body"
	codeInternalError      = "internal_error"

	messageInvalidRequestBody = "the request body could not be read as this operation's contract"
	messageSecondDocument     = "the request body carries more than one document"
)

// statusFor maps a use-case or domain error to a status and a stable code.
//
// Every admission failure collapses to one answer: the client learns that it was
// refused, not why. Whether the newsletter exists for someone else, the
// membership was revoked, the grant is missing or the context is the platform's
// are all the same 403 or 404.
//
// The domain sentinels for a moved-on document are matched before the
// application's version-conflict code on purpose: the service wraps
// illegal_transition, approval_stale and version_immutable under that code and
// exposes the cause through Unwrap, so matching the outer code first would
// swallow the reason a caller can act on.
func statusFor(err error) (int, problem) {
	switch {
	case err == nil:
		return http.StatusOK, problem{}

	case errors.Is(err, application.ErrNotAdmitted), errors.Is(err, sk.ErrScopeMismatch), errors.Is(err, domain.ErrInvalidScope):
		return http.StatusForbidden, problem{codeNotAdmitted, "the principal is not admitted to act on this resource"}

	case errors.Is(err, application.ErrModelMayNotApprove), errors.Is(err, domain.ErrModelMayNotApprove):
		// 403 rather than not_admitted: it is not a missing capability but one
		// that does not exist. A distinct code leaks nothing about tenants.
		return http.StatusForbidden, problem{codeModelMayNotApprove, "deciding what readers receive is a person's decision; no service principal holds that capability"}

	case errors.Is(err, application.ErrNotFound):
		return http.StatusNotFound, problem{codeNotFound, "no such newsletter in this scope"}

	case errors.Is(err, application.ErrAlreadyExists):
		return http.StatusConflict, problem{codeAlreadyExists, "a newsletter with that identifier already exists"}

	case errors.Is(err, domain.ErrIllegalTransition):
		return http.StatusConflict, problem{codeIllegalTransition, "the newsletter's state does not allow this operation"}

	case errors.Is(err, domain.ErrVersionImmutable):
		return http.StatusConflict, problem{codeVersionImmutable, "a sent or archived newsletter takes no new versions; a correction is a new issue"}

	case errors.Is(err, domain.ErrApprovalStale):
		return http.StatusConflict, problem{codeApprovalStale, "the version, content hash or items named are not what this newsletter holds"}

	case errors.Is(err, domain.ErrNotApproved):
		return http.StatusConflict, problem{codeNotApproved, "an unapproved newsletter cannot be recorded as sent"}

	case errors.Is(err, application.ErrVersionConflict), errors.Is(err, domain.ErrVersionConflict):
		return http.StatusConflict, problem{codeVersionConflict, "the newsletter has changed since the version this request names"}

	case errors.Is(err, domain.ErrInvalidVersion):
		// 422 on a command; the version read answers 404 for the same code.
		return http.StatusUnprocessableEntity, problem{codeInvalidVersion, "the version named does not exist, is already the latest, or the newsletter can hold no more versions"}

	case errors.Is(err, application.ErrInvalidCommand),
		errors.Is(err, domain.ErrInvalidId), errors.Is(err, domain.ErrInvalidTitle), errors.Is(err, domain.ErrInvalidItem),
		errors.Is(err, domain.ErrEmptyVersion), errors.Is(err, domain.ErrDuplicateItem), errors.Is(err, domain.ErrInvalidActor):
		return http.StatusBadRequest, problem{codeInvalidRequest, "the request is not a valid newsletter command"}
	}

	// ErrMisconfigured, ErrRefused with no caller-attributable cause, a stored
	// record in an unknown state, and anything unmatched: the detail stays in
	// the log.
	return http.StatusInternalServerError, problem{codeInternalError, "the request could not be completed"}
}

// respond writes the success payload, or maps the error.
func (h *Handler) respond(w http.ResponseWriter, r *http.Request, status int, payload any, err error) {
	if err != nil {
		code, p := statusFor(err)
		h.refuse(w, r, code, p.Code, p.Message, err)
		return
	}
	h.write(w, r, status, payload)
}

// write sets the headers every answer carries. Nothing this API answers is
// cacheable: a document's state and an admission decision both move.
func (h *Handler) write(w http.ResponseWriter, r *http.Request, status int, payload any) {
	if err := httpjson.Write(w, status, payload); err != nil {
		h.log.ErrorContext(r.Context(), "newsletter: writing the response failed", slog.String("cause", causeFor(err)))
	}
}

// refuse writes the problem to the client and the cause to the log. The tenant
// is a log attribute when the path names a well-formed one; it is never a
// metric dimension, and it is never in the body of a refusal. A malformed
// path segment is caller text and is not logged at all.
func (h *Handler) refuse(w http.ResponseWriter, r *http.Request, status int, code, message string, cause error) {
	attrs := []any{
		slog.Int("status", status),
		slog.String("errorCode", code),
		slog.String("method", r.Method),
		slog.String("route", r.Pattern),
	}
	if id, err := sk.ParseTenantId(r.PathValue("tenantId")); err == nil {
		attrs = append(attrs, slog.String("tenantId", id.String()))
	}
	if cause != nil {
		attrs = append(attrs, slog.String("cause", causeFor(cause)))
	}
	h.log.WarnContext(r.Context(), "newsletter: request refused", attrs...)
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
