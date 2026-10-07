package application

import "fmt"

// Code is a stable, machine-readable error code for use-case failures.
type Code string

const (
	CodeNotFound         Code = "editorial_article_not_found"
	CodeAlreadyExists    Code = "editorial_article_already_exists"
	CodeVersionConflict  Code = "editorial_version_conflict"
	CodeNotAdmitted      Code = "editorial_not_admitted"
	CodeCoverNotValid    Code = "editorial_cover_asset_not_validated"
	CodeMediaUnavailable Code = "editorial_media_gateway_unavailable"
	CodeInvalidCommand   Code = "editorial_invalid_command"
	CodeMisconfigured    Code = "editorial_service_misconfigured"
	// CodeAlreadyConsumed: an inbox claim for this consumer and message
	// already exists in this scope, so the delivery is a redelivery.
	CodeAlreadyConsumed Code = "editorial_message_already_consumed"

	// Article readings (ADR-0034).
	CodeReadingNotFound   Code = "editorial_reading_not_found"
	CodeNoRendering       Code = "editorial_reading_has_no_rendering"
	CodeReadingLimit      Code = "editorial_reading_limit_reached"
	CodeSpeechUnavailable Code = "editorial_speech_unavailable"
	CodeUnsupportedVoice  Code = "editorial_unsupported_voice"
	CodeAudioUnavailable  Code = "editorial_audio_store_unavailable"

	// Tenant Management's admission answer, as the outbound admission client
	// reports a failure to get one (N-67). A refusal to the caller is the same
	// 403 whichever it was; the code is for the log.
	CodeAdmissionUnverified  Code = "editorial_admission_principal_unverified"
	CodeAdmissionUnavailable Code = "editorial_admission_unavailable"
	CodeAdmissionRefused     Code = "editorial_admission_refused"
	CodeAdmissionMalformed   Code = "editorial_admission_malformed"
)

// portDetails is the fixed detail for each code an outbound adapter reports
// through a port. The detail is chosen by the code and never by the adapter,
// so no key, tenant id, URL, path or upstream text can reach a log line
// through it (P-25, NFR-OBS-001).
var portDetails = map[Code]string{
	CodeAdmissionUnverified:  "admission was asked for an unverified principal",
	CodeAdmissionUnavailable: "tenant management did not answer",
	CodeAdmissionRefused:     "tenant management answered other than 200",
	CodeAdmissionMalformed:   "the admission answer is outside the v1 contract",
}

// Error carries a stable Code and a detail safe to log.
type Error struct {
	Code   Code
	Detail string
	cause  error
}

func (e *Error) Error() string {
	if e.Detail == "" {
		return string(e.Code)
	}
	return string(e.Code) + ": " + e.Detail
}

// Is matches by Code.
func (e *Error) Is(target error) bool {
	other, ok := target.(*Error)
	return ok && other.Code == e.Code
}

// Unwrap exposes the cause for errors.Is against a domain or kernel sentinel,
// without putting the cause's text into this error's message.
func (e *Error) Unwrap() error { return e.cause }

func newError(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Detail: fmt.Sprintf(format, args...)}
}

func wrapError(code Code, cause error, format string, args ...any) *Error {
	return &Error{Code: code, Detail: fmt.Sprintf(format, args...), cause: cause}
}

// PortError is how an outbound adapter reports a failure through a port. The
// detail is the code's fixed detail, and the cause stays reachable through
// errors.Is and errors.As without its text entering this error's message.
func PortError(code Code, cause error) *Error {
	return &Error{Code: code, Detail: portDetails[code], cause: cause}
}

// Sentinels for errors.Is.
var (
	ErrNotFound         = &Error{Code: CodeNotFound}
	ErrAlreadyExists    = &Error{Code: CodeAlreadyExists}
	ErrVersionConflict  = &Error{Code: CodeVersionConflict}
	ErrNotAdmitted      = &Error{Code: CodeNotAdmitted}
	ErrCoverNotValid    = &Error{Code: CodeCoverNotValid}
	ErrMediaUnavailable = &Error{Code: CodeMediaUnavailable}
	ErrInvalidCommand   = &Error{Code: CodeInvalidCommand}
	ErrMisconfigured    = &Error{Code: CodeMisconfigured}
	ErrAlreadyConsumed  = &Error{Code: CodeAlreadyConsumed}

	ErrReadingNotFound   = &Error{Code: CodeReadingNotFound}
	ErrNoRendering       = &Error{Code: CodeNoRendering}
	ErrReadingLimit      = &Error{Code: CodeReadingLimit}
	ErrSpeechUnavailable = &Error{Code: CodeSpeechUnavailable}
	ErrUnsupportedVoice  = &Error{Code: CodeUnsupportedVoice}
	ErrAudioUnavailable  = &Error{Code: CodeAudioUnavailable}

	ErrAdmissionUnverified  = &Error{Code: CodeAdmissionUnverified}
	ErrAdmissionUnavailable = &Error{Code: CodeAdmissionUnavailable}
	ErrAdmissionRefused     = &Error{Code: CodeAdmissionRefused}
	ErrAdmissionMalformed   = &Error{Code: CodeAdmissionMalformed}
)
