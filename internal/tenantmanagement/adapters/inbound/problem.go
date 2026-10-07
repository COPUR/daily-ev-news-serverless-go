package inbound

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpjson"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// problem is the error contract: a stable code and a fixed message. The
// message is chosen from the closed register below and never carries the
// cause's text, the tenant asked for, the subject, the nonce or a key. The
// cause goes to the log; the client gets the code.
type problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// refusal is one entry of the closed refusal set: the status it is answered
// at, the one message it carries, and whether it is reserved — named by the
// surface design for a route this adapter does not serve yet, so that a code
// is allocated once and never re-used with another meaning.
type refusal struct {
	Status   int
	Message  string
	Reserved bool
}

// refusals is the closed set. Every code this adapter can ever answer with is
// here, and TestRefusalSetIsClosed holds the adapter to it.
//
// The two admission codes carry the same messages as httpauth, so a caller
// that reaches this context through another context's adapter or directly
// sees the same refusal. Every admission failure is one 403: a caller learns
// that it was refused, never which check refused it (P-07).
var refusals = map[string]refusal{
	"unauthenticated":      {http.StatusUnauthorized, "the request carries no verified principal", false},
	"not_admitted":         {http.StatusForbidden, "the principal is not admitted to this tenant", false},
	"invalid_request":      {http.StatusBadRequest, "the request is not a valid tenant management command", false},
	"invalid_request_body": {http.StatusBadRequest, "the request body could not be read as this operation's contract", false},
	"internal_error":       {http.StatusInternalServerError, "the request could not be completed", false},

	// The platform administration family produces these. Each was reserved
	// here before a use case existed; the administration use case is that
	// use case, so they carry the meaning they were allocated with and not
	// a new one. They are answered on the platform family only: on the two
	// admission routes an absent record must stay one flat 403, because
	// there a 404 would tell an unauthorized caller which tenants exist.
	"illegal_transition":   {http.StatusConflict, "the tenant's current state does not allow this operation", false},
	"version_conflict":     {http.StatusConflict, "the record has changed since the version this request names", false},
	"tenant_not_found":     {http.StatusNotFound, "no such tenant", false},
	"membership_not_found": {http.StatusNotFound, "no such membership", false},
	"membership_exists":    {http.StatusConflict, "this subject already has a membership in this tenant", false},

	// Reserved for the placement, entitlement and offboarding routes the
	// surface design names and no use case serves yet.
	"legal_hold_already_decided": {http.StatusConflict, "the legal hold on this offboarding run has already been decided", true},
	"legal_hold_undecided":       {http.StatusUnprocessableEntity, "the legal hold on this offboarding run has not been decided", true},
	"run_not_found":              {http.StatusNotFound, "no such run", true},
}

// refuseWith looks a code up in the register. A code outside it is a defect
// in this package, so it answers as an internal error rather than inventing
// a message.
func refuseWith(code string) (int, problem) {
	r, ok := refusals[code]
	if !ok {
		r, code = refusals["internal_error"], "internal_error"
	}
	return r.Status, problem{Code: code, Message: r.Message}
}

// statusFor maps a use-case, domain or kernel error to a status and a stable
// code. A refusal from admission, whichever check it came from, is one code.
func statusFor(err error) (int, problem) {
	switch {
	case err == nil:
		return http.StatusOK, problem{}

	case errors.Is(err, httpauth.ErrNoVerifiedPrincipal),
		errors.Is(err, application.ErrUnverifiedPrincipal),
		errors.Is(err, sk.ErrPrincipalUnverified):
		return refuseWith("unauthenticated")

	case errors.Is(err, application.ErrNotAMember),
		errors.Is(err, application.ErrTenantNotAdmissible),
		errors.Is(err, application.ErrWrongCell),
		errors.Is(err, application.ErrResidencyViolation),
		errors.Is(err, application.ErrScopeMismatch),
		errors.Is(err, application.ErrNotFound),
		errors.Is(err, application.ErrServiceNotAllowlisted),
		errors.Is(err, application.ErrNotPlatformScoped),
		errors.Is(err, sk.ErrAdmissionDenied),
		errors.Is(err, sk.ErrTenantSuspended),
		errors.Is(err, sk.ErrMembershipStale),
		errors.Is(err, sk.ErrPlacementMismatch),
		errors.Is(err, sk.ErrAdmissionStale),
		errors.Is(err, sk.ErrScopeMismatch),
		errors.Is(err, sk.ErrSystemActorForbidden):
		return refuseWith("not_admitted")

	case errors.Is(err, application.ErrMalformedRequest),
		errors.Is(err, domain.ErrInvalidRequestedTenant),
		errors.Is(err, domain.ErrInvalidMembership),
		errors.Is(err, domain.ErrInvalidEntitlement),
		errors.Is(err, domain.ErrInvalidPlacement),
		errors.Is(err, domain.ErrInvalidRegion),
		errors.Is(err, domain.ErrInvalidResidency),
		errors.Is(err, domain.ErrInvalidBoundedContext),
		errors.Is(err, domain.ErrInvalidWriterId),
		errors.Is(err, domain.ErrInvalidProvisioningRequest),
		errors.Is(err, domain.ErrInvalidExportRun),
		errors.Is(err, domain.ErrInvalidOffboardingRun):
		return refuseWith("invalid_request")

	case errors.Is(err, application.ErrIllegalTransition),
		errors.Is(err, application.ErrTenantTombstoned),
		errors.Is(err, domain.ErrInvalidLifecycleTransition),
		errors.Is(err, domain.ErrInvalidPlacementTransition),
		errors.Is(err, domain.ErrOffboardingRunNotOpen):
		return refuseWith("illegal_transition")

	case errors.Is(err, application.ErrVersionConflict):
		return refuseWith("version_conflict")

	case errors.Is(err, application.ErrTenantNotFound):
		return refuseWith("tenant_not_found")

	case errors.Is(err, application.ErrMembershipNotFound):
		return refuseWith("membership_not_found")

	case errors.Is(err, application.ErrMembershipExists):
		return refuseWith("membership_exists")

	case errors.Is(err, domain.ErrLegalHoldAlreadyDecided):
		return refuseWith("legal_hold_already_decided")

	case errors.Is(err, domain.ErrLegalHoldUndecided):
		return refuseWith("legal_hold_undecided")
	}
	// A missing port, a repository that cannot answer, or anything nobody
	// mapped: the caller's request was fine, and the detail stays in the log.
	return refuseWith("internal_error")
}

// respond writes the success payload, or maps the error.
func (h *Handler) respond(w http.ResponseWriter, r *http.Request, status int, payload any, err error) {
	if err != nil {
		code, p := statusFor(err)
		h.refuse(w, r, code, p, err)
		return
	}
	h.write(w, r, status, payload)
}

func (h *Handler) write(w http.ResponseWriter, r *http.Request, status int, payload any) {
	if err := httpjson.Write(w, status, payload); err != nil {
		h.log.ErrorContext(r.Context(), "tenantmanagement: writing the response failed", slog.String("cause", causeFor(err)))
	}
}

// refuse writes the problem to the client and the cause to the log. Neither
// the tenant asked for nor the subject is in the body; the cause carries what
// the operator needs and the client does not.
func (h *Handler) refuse(w http.ResponseWriter, r *http.Request, status int, p problem, cause error) {
	attrs := []any{
		slog.Int("status", status),
		slog.String("errorCode", p.Code),
		slog.String("method", r.Method),
		slog.String("route", r.Pattern),
	}
	if cause != nil {
		attrs = append(attrs, slog.String("cause", causeFor(cause)))
	}
	h.log.WarnContext(r.Context(), "tenantmanagement: request refused", attrs...)
	h.write(w, r, status, p)
}

// causeFor renders an error chain for the log as the stable codes and rule
// details the typed errors carry, and as no more than the kind of error for
// anything untyped (httpjson.Cause, P-25): a decoder's refusal names the
// caller's field and a wrapped error may quote the caller's value, and neither
// belongs in a log line. This context's own typed errors are the ones the
// platform package cannot name, so they are recognised here.
func causeFor(err error) string { return httpjson.Cause(err, typedCause) }

func typedCause(err error) (string, string, bool) {
	if typed, ok := err.(*application.Error); ok {
		return string(typed.Code), typed.Detail, true
	}
	if typed, ok := err.(*application.StoreError); ok {
		return string(typed.Reason), typed.Detail(), true
	}
	for _, sentinel := range domainRefusals {
		if err == sentinel {
			return "tenantmanagement_domain", sentinel.Error(), true
		}
	}
	return "", "", false
}

// domainRefusals are the domain's errors. The domain declares each with
// errors.New, so none carries a code; each is matched here by identity, never
// by its text, and its text is a constant the domain wrote, which is what lets
// causeFor log it. TestEveryDomainRefusalIsRenderedByName holds this list to
// the domain's declarations.
var domainRefusals = []error{
	domain.ErrAcknowledgementsOutstanding,
	domain.ErrErasureRecordTombstoned,
	domain.ErrExportRunNotOpen,
	domain.ErrFeatureNotEntitled,
	domain.ErrHoldingConflict,
	domain.ErrInvalidAuthorityTransition,
	domain.ErrInvalidBoundedContext,
	domain.ErrInvalidEntitlement,
	domain.ErrInvalidErasureEntry,
	domain.ErrInvalidExportRun,
	domain.ErrInvalidHolding,
	domain.ErrInvalidJournalEntry,
	domain.ErrInvalidLifecycleTransition,
	domain.ErrInvalidMembership,
	domain.ErrInvalidOffboardingRun,
	domain.ErrInvalidPlacement,
	domain.ErrInvalidPlacementTransition,
	domain.ErrInvalidProvisioningRequest,
	domain.ErrInvalidProvisioningTransition,
	domain.ErrInvalidReceipt,
	domain.ErrInvalidRegion,
	domain.ErrInvalidRequestedTenant,
	domain.ErrInvalidReservation,
	domain.ErrInvalidResidency,
	domain.ErrInvalidStoredRecord,
	domain.ErrInvalidTenantIdStanding,
	domain.ErrInvalidWriterId,
	domain.ErrLegalHoldAlreadyDecided,
	domain.ErrLegalHoldApplies,
	domain.ErrLegalHoldUndecided,
	domain.ErrNotInFrozenSet,
	domain.ErrOffboardingRunNotOpen,
	domain.ErrQuotaExceeded,
	domain.ErrReceiptKindMismatch,
	domain.ErrReceiptOutOfSequence,
	domain.ErrReceiptScopeMismatch,
	domain.ErrReservationConflict,
	domain.ErrReservationNotOpen,
	domain.ErrTenantIdNotReusable,
}
