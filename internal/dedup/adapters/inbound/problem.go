package inbound

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpjson"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// problem is the error contract. It carries a stable code and a fixed message.
//
// The message is chosen here, from a closed set — it never contains the cause's
// text, the rejected input, a key, a model's rationale or an article body. The
// cause goes to the log with the tenant as an attribute; the client gets the
// code.
type problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// The closed refusal set. One code, one message; a code is never reworded.
const (
	codeNotAdmitted           = "not_admitted"
	codeRunNotFound           = "run_not_found"
	codeProposalNotFound      = "proposal_not_found"
	codeRunAlreadyExists      = "run_already_exists"
	codeProposalAlreadyExists = "proposal_already_exists"
	codeVersionConflict       = "version_conflict"
	codeInvalidThreshold      = "invalid_threshold"
	codeInvalidMember         = "invalid_member"
	codeModelMayNotDecide     = "model_may_not_decide"
	codeInvalidRequest        = "invalid_request"
	codeInvalidRequestBody    = "invalid_request_body"
	codeRefused               = "refused"
	codeInternalError         = "internal_error"

	messageNotAdmitted           = "the principal is not admitted to act on this resource"
	messageRunNotFound           = "no such dedup run"
	messageProposalNotFound      = "no such merge proposal"
	messageRunAlreadyExists      = "a dedup run with that identifier already exists"
	messageProposalAlreadyExists = "a merge proposal with that identifier already exists"
	messageVersionConflict       = "the record has changed since it was read; read it again before deciding"
	messageInvalidThreshold      = "a similarity threshold is 0 to 16 bits"
	messageInvalidMember         = "a proposal names two distinct articles, each by an opaque article id and a revision above zero"
	messageModelMayNotDecide     = "a model may propose a merge; only a named person may answer one, and a proposal names the model that made it"
	messageInvalidRequest        = "the request is not a valid dedup command"
	messageInvalidRequestBody    = "the request body could not be read as this operation's contract"
	messageRefused               = "the request could not be completed; nothing was decided"
	messageInternalError         = "the request could not be completed"
)

// resource names which aggregate a route acts on, so a not-found or a
// collision can be named without parsing the use case's detail text.
//
// proposalResource is the create route, where the domain may refuse a member;
// answerResource is a transition on a stored proposal, where the same domain
// code can only mean a corrupt row and stays a refusal.
type resource uint8

const (
	runResource resource = iota
	proposalResource
	answerResource
)

// statusFor maps a use-case or domain error to a status and a stable code.
//
// Every admission failure collapses to one answer: the client learns that it was
// refused, not why. Whether the run exists for someone else, the membership
// lacks the grant, the path named the wrong tenant or the context was a
// platform one are all the same 403 or 404.
//
// The domain causes are matched through Unwrap before the application code
// that wraps them, so a field the caller can correct in place is named.
func statusFor(err error, res resource) (int, problem) {
	switch {
	case err == nil:
		return http.StatusOK, problem{}

	case errors.Is(err, application.ErrNotAdmitted), errors.Is(err, sk.ErrScopeMismatch):
		return http.StatusForbidden, problem{codeNotAdmitted, messageNotAdmitted}

	case errors.Is(err, application.ErrModelMayNotDecide), errors.Is(err, domain.ErrModelMayNotDecide):
		return http.StatusUnprocessableEntity, problem{codeModelMayNotDecide, messageModelMayNotDecide}

	case errors.Is(err, application.ErrInvalidCommand) && errors.Is(err, domain.ErrInvalidThreshold):
		return http.StatusUnprocessableEntity, problem{codeInvalidThreshold, messageInvalidThreshold}

	case errors.Is(err, domain.ErrInvalidMember) && (errors.Is(err, application.ErrInvalidCommand) || res == proposalResource):
		return http.StatusUnprocessableEntity, problem{codeInvalidMember, messageInvalidMember}

	case errors.Is(err, application.ErrNotFound):
		if res == runResource {
			return http.StatusNotFound, problem{codeRunNotFound, messageRunNotFound}
		}
		return http.StatusNotFound, problem{codeProposalNotFound, messageProposalNotFound}

	case errors.Is(err, application.ErrAlreadyExists):
		if res == runResource {
			return http.StatusConflict, problem{codeRunAlreadyExists, messageRunAlreadyExists}
		}
		return http.StatusConflict, problem{codeProposalAlreadyExists, messageProposalAlreadyExists}

	case errors.Is(err, application.ErrVersionConflict), errors.Is(err, domain.ErrVersionConflict), errors.Is(err, domain.ErrIllegalTransition):
		return http.StatusConflict, problem{codeVersionConflict, messageVersionConflict}

	case errors.Is(err, application.ErrInvalidCommand):
		return http.StatusBadRequest, problem{codeInvalidRequest, messageInvalidRequest}

	case errors.Is(err, application.ErrRefused):
		return http.StatusServiceUnavailable, problem{codeRefused, messageRefused}

	case errors.Is(err, application.ErrMisconfigured):
		return http.StatusInternalServerError, problem{codeInternalError, messageInternalError}
	}

	// An unrecognised domain validation failure is still the caller's mistake,
	// but the detail stays in the log.
	var domainErr *domain.Error
	if errors.As(err, &domainErr) {
		return http.StatusBadRequest, problem{codeInvalidRequest, messageInvalidRequest}
	}
	return http.StatusInternalServerError, problem{codeInternalError, messageInternalError}
}

// refuseFor maps a use-case error onto the closed set and writes it. The
// admitted tenant rides along so the refusal is logged against it.
func (h *Handler) refuseFor(w http.ResponseWriter, r *http.Request, tctx sk.TenantContext, res resource, err error) {
	status, p := statusFor(err, res)
	tenant := ""
	if id, ok := tctx.TenantId(); ok {
		tenant = id.String()
	}
	h.refuse(w, r, status, p.Code, p.Message, err, tenant)
}

func (h *Handler) write(w http.ResponseWriter, r *http.Request, status int, payload any) {
	if err := httpjson.Write(w, status, payload); err != nil {
		h.log.ErrorContext(r.Context(), "dedup: writing the response failed", slog.String("cause", causeFor(err)))
	}
}

// refuse writes the problem to the client and the cause to the log. The tenant
// is a log attribute; it is never a metric dimension, and it is never in the
// body of a refusal. The cause is the typed error's text, which by construction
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
	h.log.WarnContext(r.Context(), "dedup: request refused", attrs...)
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
