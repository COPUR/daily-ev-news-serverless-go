package inbound

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpjson"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// problem is the error contract. It carries a stable code and a fixed message.
//
// The message is chosen here, from a closed set — it never contains the cause's
// text, the rejected input, a key, a prompt, a token or an article body. The
// cause goes to the log with the tenant as an attribute; the client gets the
// code.
type problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// statusFor maps a use-case or domain error to a status and a stable code.
//
// Every admission failure collapses to one answer: the client learns that it was
// refused, not why. Whether the article exists for someone else, the membership
// was revoked, the tenant is suspended or the token was minted for another cell
// are all the same 403 or 404.
func statusFor(err error) (int, problem) {
	switch {
	case err == nil:
		return http.StatusOK, problem{}

	case errors.Is(err, application.ErrNotAdmitted), errors.Is(err, sk.ErrScopeMismatch):
		return http.StatusForbidden, problem{"not_admitted", "the principal is not admitted to act on this resource"}

	case errors.Is(err, application.ErrNotFound):
		return http.StatusNotFound, problem{"article_not_found", "no such article"}

	case errors.Is(err, application.ErrAlreadyExists):
		return http.StatusConflict, problem{"article_already_exists", "an article with that identifier already exists"}

	case errors.Is(err, application.ErrVersionConflict), errors.Is(err, domain.ErrVersionConflict):
		return http.StatusConflict, problem{"version_conflict", "the article has changed since the version this request names"}

	case errors.Is(err, domain.ErrIllegalTransition):
		return http.StatusConflict, problem{"illegal_transition", "the article's editorial state does not allow this operation"}

	case errors.Is(err, domain.ErrNotEditable):
		return http.StatusConflict, problem{"not_editable", "only a draft can be revised"}

	case errors.Is(err, domain.ErrModelMayNotDecide):
		return http.StatusConflict, problem{"model_may_not_decide", "an approved article takes no further model proposals"}

	case errors.Is(err, domain.ErrRevisionMismatch):
		return http.StatusConflict, problem{"revision_mismatch", "the revision or content hash named does not match the article"}

	case errors.Is(err, application.ErrCoverNotValid), errors.Is(err, domain.ErrCoverAssetRequired):
		return http.StatusUnprocessableEntity, problem{"cover_asset_required", "a validated cover asset is required before approval"}

	case errors.Is(err, domain.ErrPublishTimeRequired):
		return http.StatusUnprocessableEntity, problem{"publish_time_required", "publication requires an explicit timestamp at or after the approval"}

	case errors.Is(err, application.ErrMediaUnavailable):
		return http.StatusServiceUnavailable, problem{"media_unavailable", "the media gateway could not be reached"}

	// Article readings (ADR-0034).
	case errors.Is(err, application.ErrReadingNotFound):
		return http.StatusNotFound, problem{"reading_not_found", "no such reading of this article"}

	case errors.Is(err, application.ErrNoRendering):
		return http.StatusNotFound, problem{"reading_has_no_rendering", "the reading holds no rendering yet"}

	case errors.Is(err, application.ErrReadingLimit):
		return http.StatusConflict, problem{"reading_limit_reached", "the article holds as many readings as it may"}

	case errors.Is(err, domain.ErrReadingRequiresApproval):
		return http.StatusConflict, problem{"reading_requires_approval", "an article is read aloud once a person has approved it"}

	case errors.Is(err, domain.ErrRenderingNotCurrent):
		return http.StatusConflict, problem{"rendering_not_current", "the rendering named is not the reading's current one"}

	case errors.Is(err, domain.ErrReadingIllegalTransition):
		return http.StatusConflict, problem{"reading_illegal_transition", "the reading's state does not allow this operation"}

	case errors.Is(err, application.ErrUnsupportedVoice):
		return http.StatusUnprocessableEntity, problem{"unsupported_voice", "the voice is not one the synthesizer answers for"}

	case errors.Is(err, application.ErrSpeechUnavailable):
		return http.StatusServiceUnavailable, problem{"speech_unavailable", "the speech synthesizer could not render the script; nothing was recorded"}

	case errors.Is(err, application.ErrAudioUnavailable):
		return http.StatusServiceUnavailable, problem{"audio_unavailable", "the rendering's bytes could not be stored or read"}

	case errors.Is(err, domain.ErrInvalidScript):
		return http.StatusBadRequest, problem{"invalid_script", "the script is empty, too long or not valid text"}

	case errors.Is(err, domain.ErrInvalidSynthesisSettings):
		return http.StatusBadRequest, problem{"invalid_synthesis_settings", "the voice or speed is outside what a reading accepts"}

	case errors.Is(err, domain.ErrInvalidReadingDecision):
		return http.StatusBadRequest, problem{"invalid_reading_decision", "a rejection records a bounded reason"}

	case errors.Is(err, application.ErrInvalidCommand):
		return http.StatusBadRequest, problem{"invalid_request", "the request is not a valid editorial command"}

	case errors.Is(err, application.ErrMisconfigured):
		return http.StatusInternalServerError, problem{"internal_error", "the request could not be completed"}
	}

	// An unrecognised domain validation failure is still the caller's mistake,
	// but the detail stays in the log.
	var domainErr *domain.Error
	if errors.As(err, &domainErr) {
		return http.StatusBadRequest, problem{"invalid_request", "the request is not a valid editorial command"}
	}
	return http.StatusInternalServerError, problem{"internal_error", "the request could not be completed"}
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

func (h *Handler) write(w http.ResponseWriter, r *http.Request, status int, payload any) {
	if err := httpjson.Write(w, status, payload); err != nil {
		h.log.ErrorContext(r.Context(), "editorial: writing the response failed", slog.String("cause", causeFor(err)))
	}
}

// refuse writes the problem to the client and the cause to the log. The tenant
// is a log attribute; it is never a metric dimension, and it is never in the
// body of a refusal.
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
	h.log.WarnContext(r.Context(), "editorial: request refused", attrs...)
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
	case credentialRefusal:
		return "local_credential_refused", string(typed), true
	}
	return "", "", false
}
