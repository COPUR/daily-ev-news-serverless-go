package inbound

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// problem is the error contract. It carries a stable code and a fixed message.
//
// The message is chosen here, from a closed set — it never contains the cause's
// text, the rejected input, a key, an endpoint, a user agent or a hash. The
// cause goes to the log with the tenant as an attribute; the client gets the
// code.
type problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// The closed refusal set. A code is added here and in the design in the same
// change; nothing else in this package invents one.
var (
	problemNotAdmitted       = problem{"not_admitted", "the principal is not admitted to act on this resource"}
	problemInvalidBody       = problem{"invalid_request_body", "the request body could not be read as this operation's contract"}
	problemInvalidRequest    = problem{"invalid_request", "the request is not a valid acquisition command"}
	problemInvalidId         = problem{"invalid_id", "an identifier is not in the opaque grammar"}
	problemInvalidSourceKey  = problem{"invalid_source_key", "the source key is not in canonical form"}
	problemInvalidMethod     = problem{"invalid_method", "the method is not one of feed, api or scrape"}
	problemInvalidEndpoint   = problem{"invalid_endpoint", "the endpoint is not a usable HTTPS host"}
	problemInvalidSourceType = problem{"invalid_source_type", "the source type is not one of official, aggregator or community"}
	problemInvalidRateLimit  = problem{"invalid_rate_limit", "the stated pace is not one this platform will promise"}
	problemInvalidUserAgent  = problem{"invalid_user_agent", "the stated identification is not honest or not contactable"}
	problemRobotsStale       = problem{"robots_stale", "a scrape policy needs a robots.txt decision no older than 24 hours"}
	problemRobotsDisallowed  = problem{"robots_disallowed", "robots.txt refuses this path; a source that says no is not read"}
	problemAccessWallBypass  = problem{"access_wall_bypass", "the source is behind a paywall or login and has issued no credential for this use"}
	problemInvalidBatchLimit = problem{"invalid_batch_limit", "a batch limit is between 1 and 500 items"}
	problemInvalidReceipt    = problem{"invalid_receipt", "a receipt needs an item id, a source item id, an object class, the hash of the bytes read and the time they were read"}
	problemInvalidReason     = problem{"invalid_reason", "a failed run records why"}
	problemVersionConflict   = problem{"version_conflict", "the source policy or run has changed since the version this request names"}
	problemIllegalTransition = problem{"illegal_transition", "the current state does not allow this operation"}
	problemPolicyDisabled    = problem{"policy_disabled", "the policy, or the platform definition it follows, is disabled; a disabled policy collects nothing"}

	// Connector outcomes. A source this platform tried and could not use is
	// never an internal error: the request was understood, the read was
	// attempted, and the outcome is the answer. One code per reason the
	// connector reports, because each one is a different thing for an
	// operator to do about it.
	problemSourceRefused      = problem{"source_refused", "the source answered and refused this platform; that refusal is recorded and never worked around"}
	problemSourceUnreachable  = problem{"source_unreachable", "the source could not be reached: it did not resolve, did not answer, or could not be trusted"}
	problemSourceRateLimited  = problem{"source_rate_limited", "the source asked for a slower pace; read it again later rather than harder"}
	problemSourceUnreadable   = problem{"source_unreadable", "the source answered with something this method cannot read; check the endpoint and the method"}
	problemSourceTooLarge     = problem{"source_too_large", "the source answered with more than this connector reads in one pass"}
	problemSourceTimedOut     = problem{"source_timed_out", "the source did not answer within the time this connector waits"}
	problemSubscriptionStale  = problem{"subscription_stale", "the policy follows a platform definition; re-subscribe to take its current promises rather than editing or running against a stale set"}
	problemDuplicateItem      = problem{"duplicate_item", "this run already accepted that source item"}
	problemBatchLimitExceeded = problem{"batch_limit_exceeded", "the run reached the batch limit fixed when it was accepted"}
	problemInternal           = problem{"internal_error", "the request could not be completed"}
)

// resource names what a route loads and what it creates, so that one port
// answer — not found, already exists — is reported by the name the caller
// used. The use case has one not-found and one already-exists; which aggregate
// they were about is the route's knowledge.
type resource struct {
	notFound      problem
	alreadyExists problem
}

var (
	// policyResource: the listing, a private registration and the three
	// changes load or create a source policy.
	policyResource = resource{
		notFound:      problem{"source_policy_not_found", "no such source policy"},
		alreadyExists: problem{"source_policy_already_exists", "a source policy with that identifier already exists"},
	}
	// subscriptionResource: a subscription loads the platform definition it
	// names, and creates a policy.
	subscriptionResource = resource{
		notFound:      problem{"platform_source_not_found", "no such platform source definition"},
		alreadyExists: policyResource.alreadyExists,
	}
	// runStartResource: starting a run loads the policy (and, for a
	// subscription, its definition — which the adapter cannot tell apart from
	// a missing policy) and creates a run.
	runStartResource = resource{
		notFound:      policyResource.notFound,
		alreadyExists: problem{"run_already_exists", "an acquisition run with that identifier already exists"},
	}
	// runResource: items, completion and failure load a run.
	runResource = resource{
		notFound:      problem{"run_not_found", "no such acquisition run"},
		alreadyExists: runStartResource.alreadyExists,
	}
)

// statusFor maps a use-case or domain error to a status and a stable code.
//
// Every admission failure collapses to one answer: the client learns that it
// was refused, not why. Whether the policy exists for someone else, the
// membership lacks the grant, the context was the platform's or the asserted
// tenant did not match are all the same 403 or 404.
//
// The domain's own refusals are matched before the application's wrappers,
// because the application wraps a domain cause under one of two broad codes
// (refused, invalid command) and the finer domain code is what a caller can
// act on.
func statusFor(err error, which resource) (int, problem) {
	switch {
	case err == nil:
		return http.StatusOK, problem{}

	case errors.Is(err, application.ErrNotAdmitted), errors.Is(err, sk.ErrScopeMismatch), errors.Is(err, domain.ErrInvalidScope):
		return http.StatusForbidden, problemNotAdmitted

	// A connector refusal carries the reason the port reported. It is checked
	// before the generic codes so that a read this platform attempted is never
	// reported as an internal error.
	case application.ReasonOf(err) != "":
		return sourceProblem(application.ReasonOf(err))

	case errors.Is(err, application.ErrNotFound):
		return http.StatusNotFound, which.notFound

	case errors.Is(err, application.ErrAlreadyExists):
		return http.StatusConflict, which.alreadyExists

	case errors.Is(err, application.ErrVersionConflict), errors.Is(err, domain.ErrVersionConflict):
		return http.StatusConflict, problemVersionConflict

	case errors.Is(err, domain.ErrIllegalTransition):
		return http.StatusConflict, problemIllegalTransition

	case errors.Is(err, domain.ErrPolicyDisabled):
		return http.StatusConflict, problemPolicyDisabled

	case errors.Is(err, domain.ErrSubscriptionStale):
		return http.StatusConflict, problemSubscriptionStale

	case errors.Is(err, domain.ErrDuplicateItem):
		return http.StatusConflict, problemDuplicateItem

	case errors.Is(err, domain.ErrBatchLimitExceeded):
		return http.StatusConflict, problemBatchLimitExceeded

	case errors.Is(err, domain.ErrInvalidRateLimit):
		return http.StatusUnprocessableEntity, problemInvalidRateLimit

	case errors.Is(err, domain.ErrInvalidUserAgent):
		return http.StatusUnprocessableEntity, problemInvalidUserAgent

	case errors.Is(err, domain.ErrRobotsStale):
		return http.StatusUnprocessableEntity, problemRobotsStale

	case errors.Is(err, domain.ErrRobotsDisallowed):
		return http.StatusUnprocessableEntity, problemRobotsDisallowed

	case errors.Is(err, domain.ErrAccessWallBypass):
		return http.StatusUnprocessableEntity, problemAccessWallBypass

	case errors.Is(err, domain.ErrInvalidBatchLimit):
		return http.StatusUnprocessableEntity, problemInvalidBatchLimit

	case errors.Is(err, domain.ErrInvalidReceipt):
		return http.StatusUnprocessableEntity, problemInvalidReceipt

	case errors.Is(err, domain.ErrInvalidReason):
		return http.StatusUnprocessableEntity, problemInvalidReason

	case errors.Is(err, domain.ErrInvalidSourceKey):
		return http.StatusBadRequest, problemInvalidSourceKey

	case errors.Is(err, domain.ErrInvalidEndpoint):
		return http.StatusBadRequest, problemInvalidEndpoint

	case errors.Is(err, domain.ErrInvalidMethod):
		return http.StatusBadRequest, problemInvalidMethod

	case errors.Is(err, domain.ErrInvalidSourceType):
		return http.StatusBadRequest, problemInvalidSourceType

	case errors.Is(err, domain.ErrInvalidId):
		return http.StatusBadRequest, problemInvalidId

	// A stored record that no longer parses is never the caller's doing.
	case errors.Is(err, domain.ErrUnknownState):
		return http.StatusInternalServerError, problemInternal

	case errors.Is(err, application.ErrInvalidCommand):
		return http.StatusBadRequest, problemInvalidRequest

	case errors.Is(err, application.ErrMisconfigured):
		return http.StatusInternalServerError, problemInternal
	}

	// An unrecognised domain validation failure is still the caller's mistake,
	// but the detail stays in the log. Anything else — a port that could not
	// be reached, a key that could not be built — is ours.
	var domainErr *domain.Error
	if errors.As(err, &domainErr) {
		return http.StatusBadRequest, problemInvalidRequest
	}
	return http.StatusInternalServerError, problemInternal
}

// causeFor renders an error chain for the log as the stable codes and rule
// details the typed errors carry, and as no more than the kind of error for
// anything untyped.
//
// It exists because the untyped errors this adapter meets carry the caller's
// text: a decode error names the unknown field, a hash error quotes the value
// it refused. Neither belongs in a log line, and the typed errors' details are
// written by this repository never to include the input they rejected.
func causeFor(err error) string {
	var parts []string
	for e := err; e != nil; e = errors.Unwrap(e) {
		switch typed := e.(type) {
		case *application.Error:
			parts = append(parts, string(typed.Code)+": "+typed.Detail)
		case *domain.Error:
			parts = append(parts, string(typed.Code)+": "+typed.Detail)
		case *sk.Error:
			parts = append(parts, string(typed.Code)+": "+typed.Detail)
		case *httpauth.Refusal:
			parts = append(parts, typed.Code)
		default:
			// The one untyped shape worth naming: the decoder's refusal of a
			// field the contract does not have. Its prefix is fixed; what
			// follows it is the caller's.
			if strings.HasPrefix(e.Error(), "json: unknown field") {
				parts = append(parts, "json: unknown field")
				continue
			}
			parts = append(parts, fmt.Sprintf("%T", e))
		}
	}
	return strings.Join(parts, " <- ")
}

// respond writes the success payload, or maps the error.
func (h *Handler) respond(w http.ResponseWriter, r *http.Request, tctx sk.TenantContext, status int, payload any, err error, which resource) {
	if err != nil {
		code, p := statusFor(err, which)
		h.refuse(w, r, code, p.Code, p.Message, err, tenantAttrs(tctx)...)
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
		h.log.ErrorContext(r.Context(), "acquisition: writing the response failed", slog.String("cause", causeFor(err)))
	}
}

// refuse writes the problem to the client and the cause to the log. The tenant
// is a log attribute; it is never a metric dimension, and it is never in the
// body of a refusal.
func (h *Handler) refuse(w http.ResponseWriter, r *http.Request, status int, code, message string, cause error, extra ...slog.Attr) {
	attrs := []any{
		slog.Int("status", status),
		slog.String("errorCode", code),
		slog.String("method", r.Method),
		slog.String("route", r.Pattern),
	}
	if cause != nil {
		attrs = append(attrs, slog.String("cause", causeFor(cause)))
	}
	for _, a := range extra {
		attrs = append(attrs, a)
	}
	h.log.WarnContext(r.Context(), "acquisition: request refused", attrs...)
	h.write(w, r, status, problem{Code: code, Message: message})
}

// tenantAttrs names the admitted tenant for the log, when there is one. A
// refusal before admission has no tenant to name, and the asserted path value
// is the caller's claim, which is not written down as if it were a fact.
func tenantAttrs(tctx sk.TenantContext) []slog.Attr {
	if id, ok := tctx.TenantId(); ok {
		return []slog.Attr{slog.String("tenantId", id.String())}
	}
	return nil
}

// sourceProblem maps a connector reason onto the status and code a caller
// sees. The statuses say whose problem it is: 502 and 504 for an upstream that
// did not answer usefully, 503 when it asked for a slower pace, and 422 when
// what came back cannot be read as the method promised, which is the caller's
// endpoint or method to fix.
func sourceProblem(reason application.FetchReason) (int, problem) {
	switch reason {
	case application.FetchRefused:
		return http.StatusBadGateway, problemSourceRefused
	case application.FetchRateLimited:
		return http.StatusServiceUnavailable, problemSourceRateLimited
	case application.FetchUnreadable:
		return http.StatusUnprocessableEntity, problemSourceUnreadable
	case application.FetchTooLarge:
		return http.StatusRequestEntityTooLarge, problemSourceTooLarge
	case application.FetchTimedOut:
		return http.StatusGatewayTimeout, problemSourceTimedOut
	case application.FetchRefusedLocally:
		// This platform declined to make the request: the caller's to fix.
		return http.StatusBadRequest, problemInvalidRequest
	default:
		return http.StatusBadGateway, problemSourceUnreachable
	}
}
