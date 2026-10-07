package httpauth

import "strconv"

// AdmissionFailure is an AdmissionSource that could not produce a decision:
// the admission service was not asked, did not answer, or answered with
// something that is not a decision. It is the port's own typed error, declared
// beside the port, so that every source fails in one vocabulary and a log line
// can say which failure it was without saying anything the far side or the
// caller wrote (P-25, NFR-OBS-001; N-67).
//
// A refusal is not a failure. A decision that says "not admitted" is an answer,
// and the shared kernel's own errors name why it was refused.
type AdmissionFailure struct {
	Reason AdmissionFailureReason

	// Status is the status the admission service answered, for
	// AdmissionAnsweredNonOK only. It is a number from a closed range, never the
	// body that came with it.
	Status int

	// Field names the part of the answer that broke the contract, for
	// AdmissionOffContract only. It is one of the AdmissionField constants,
	// written by the source, never a name taken from the wire.
	Field AdmissionField

	cause error
}

// AdmissionFailureReason is the closed set of ways an admission source fails.
type AdmissionFailureReason string

const (
	// AdmissionPrincipalUnverified is a source asked about a principal the edge
	// did not verify. It is refused before anything is sent.
	AdmissionPrincipalUnverified AdmissionFailureReason = "admission_principal_unverified"
	// AdmissionRequestInvalid is a request the source could not build.
	AdmissionRequestInvalid AdmissionFailureReason = "admission_request_invalid"
	// AdmissionUnreachable is an admission service that did not answer: a
	// refused connection, a reset, a name that did not resolve.
	AdmissionUnreachable AdmissionFailureReason = "admission_unreachable"
	// AdmissionTimedOut is an admission service that did not answer within the
	// source's deadline.
	AdmissionTimedOut AdmissionFailureReason = "admission_timed_out"
	// AdmissionCanceled is a request whose caller went away before the
	// admission service answered.
	AdmissionCanceled AdmissionFailureReason = "admission_canceled"
	// AdmissionRedirectRefused is an admission service that answered with a
	// redirect. A redirect is never followed: it would let the far side move
	// where the request is sent.
	AdmissionRedirectRefused AdmissionFailureReason = "admission_redirect_refused"
	// AdmissionAnsweredNonOK is an answer whose status was not 200.
	AdmissionAnsweredNonOK AdmissionFailureReason = "admission_answered_non_ok"
	// AdmissionOffContract is an answer that is not a decision under the
	// tenant-admission v1 contract.
	AdmissionOffContract AdmissionFailureReason = "admission_off_contract"
)

// AdmissionField is the part of an admission answer a source found off
// contract.
type AdmissionField string

const (
	AdmissionFieldBody      AdmissionField = "body"
	AdmissionFieldTenantId  AdmissionField = "tenantId"
	AdmissionFieldDecidedAt AdmissionField = "decidedAt"
	AdmissionFieldGrants    AdmissionField = "grants"
)

var admissionDetails = map[AdmissionFailureReason]string{
	AdmissionPrincipalUnverified: "admission was asked about a principal the edge did not verify",
	AdmissionRequestInvalid:      "the admission request could not be built",
	AdmissionUnreachable:         "the admission service did not answer",
	AdmissionTimedOut:            "the admission service did not answer within the deadline",
	AdmissionCanceled:            "the request was cancelled before the admission service answered",
	AdmissionRedirectRefused:     "the admission service answered with a redirect, which is not followed",
	AdmissionAnsweredNonOK:       "the admission service answered a status other than 200",
	AdmissionOffContract:         "the answer is not a tenant-admission v1 decision",
}

// NewAdmissionFailure builds a failure. The cause is kept for errors.Is and
// errors.As; it is never rendered into a log line, because its text is
// whatever a transport or a decoder wrote and may carry the request's URL.
func NewAdmissionFailure(reason AdmissionFailureReason, cause error) *AdmissionFailure {
	return &AdmissionFailure{Reason: reason, cause: cause}
}

// Detail is the failure's fixed rule text: the reason's sentence, with the
// status for AdmissionAnsweredNonOK and the field for AdmissionOffContract. It
// is built only from constants and a bounded number, which is why a log may
// carry it.
func (f *AdmissionFailure) Detail() string {
	detail, ok := admissionDetails[f.Reason]
	if !ok {
		return "the admission source failed"
	}
	switch f.Reason {
	case AdmissionAnsweredNonOK:
		if f.Status >= 100 && f.Status <= 599 {
			detail += ": " + strconv.Itoa(f.Status)
		}
	case AdmissionOffContract:
		switch f.Field {
		case AdmissionFieldBody, AdmissionFieldTenantId, AdmissionFieldDecidedAt, AdmissionFieldGrants:
			detail += ": " + string(f.Field)
		}
	}
	return detail
}

// Error is for errors.Is and a developer's debugger, never for a log line or
// a response: it appends the cause's text.
func (f *AdmissionFailure) Error() string {
	if f.cause == nil {
		return "httpauth: " + string(f.Reason) + ": " + f.Detail()
	}
	return "httpauth: " + string(f.Reason) + ": " + f.Detail() + ": " + f.cause.Error()
}

// Unwrap exposes the cause to errors.Is and errors.As.
func (f *AdmissionFailure) Unwrap() error { return f.cause }
