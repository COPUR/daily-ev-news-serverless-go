package domain

import "fmt"

// Code is a stable, machine-readable error code owned by this context.
type Code string

const (
	CodeIllegalTransition   Code = "editorial_illegal_transition"
	CodeUnknownState        Code = "editorial_unknown_state"
	CodeVersionConflict     Code = "editorial_version_conflict"
	CodeInvalidArticleId    Code = "editorial_invalid_article_id"
	CodeInvalidHeadline     Code = "editorial_invalid_headline"
	CodeInvalidBody         Code = "editorial_invalid_body"
	CodeInvalidLocale       Code = "editorial_invalid_locale"
	CodeInvalidContentHash  Code = "editorial_invalid_content_hash"
	CodeInvalidActor        Code = "editorial_invalid_actor"
	CodeInvalidCorrelation  Code = "editorial_invalid_correlation"
	CodeInvalidScope        Code = "editorial_invalid_scope"
	CodeRevisionMismatch    Code = "editorial_revision_mismatch"
	CodeCoverAssetRequired  Code = "editorial_cover_asset_required"
	CodePublishTimeRequired Code = "editorial_publish_time_required"
	CodeApprovalRequired    Code = "editorial_approval_required"
	CodeModelMayNotDecide   Code = "editorial_model_may_not_decide"
	CodeNotEditable         Code = "editorial_not_editable"
	CodeVariantRepointed    Code = "editorial_variant_repointed"
	CodeInvalidProposal     Code = "editorial_invalid_proposal"

	// Article readings (ADR-0034).
	CodeInvalidReadingId         Code = "editorial_invalid_reading_id"
	CodeInvalidScript            Code = "editorial_invalid_script"
	CodeInvalidSynthesisSettings Code = "editorial_invalid_synthesis_settings"
	CodeInvalidRendering         Code = "editorial_invalid_rendering"
	CodeInvalidReadingDecision   Code = "editorial_invalid_reading_decision"
	CodeReadingRequiresApproval  Code = "editorial_reading_requires_approval"
	CodeRenderingNotCurrent      Code = "editorial_rendering_not_current"
	CodeReadingIllegalTransition Code = "editorial_reading_illegal_transition"
)

// Error carries a stable Code and a detail safe to log: never an article body,
// a prompt, a token or any other payload.
type Error struct {
	Code   Code
	Detail string
}

func (e *Error) Error() string {
	if e.Detail == "" {
		return string(e.Code)
	}
	return string(e.Code) + ": " + e.Detail
}

// Is matches by Code, so errors.Is works against the sentinels below.
func (e *Error) Is(target error) bool {
	other, ok := target.(*Error)
	return ok && other.Code == e.Code
}

func newError(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Detail: fmt.Sprintf(format, args...)}
}

// Sentinels for errors.Is.
var (
	ErrIllegalTransition   = &Error{Code: CodeIllegalTransition}
	ErrUnknownState        = &Error{Code: CodeUnknownState}
	ErrVersionConflict     = &Error{Code: CodeVersionConflict}
	ErrInvalidArticleId    = &Error{Code: CodeInvalidArticleId}
	ErrInvalidHeadline     = &Error{Code: CodeInvalidHeadline}
	ErrInvalidBody         = &Error{Code: CodeInvalidBody}
	ErrInvalidLocale       = &Error{Code: CodeInvalidLocale}
	ErrInvalidContentHash  = &Error{Code: CodeInvalidContentHash}
	ErrInvalidActor        = &Error{Code: CodeInvalidActor}
	ErrInvalidCorrelation  = &Error{Code: CodeInvalidCorrelation}
	ErrInvalidScope        = &Error{Code: CodeInvalidScope}
	ErrRevisionMismatch    = &Error{Code: CodeRevisionMismatch}
	ErrCoverAssetRequired  = &Error{Code: CodeCoverAssetRequired}
	ErrPublishTimeRequired = &Error{Code: CodePublishTimeRequired}
	ErrApprovalRequired    = &Error{Code: CodeApprovalRequired}
	ErrModelMayNotDecide   = &Error{Code: CodeModelMayNotDecide}
	ErrNotEditable         = &Error{Code: CodeNotEditable}
	ErrVariantRepointed    = &Error{Code: CodeVariantRepointed}
	ErrInvalidProposal     = &Error{Code: CodeInvalidProposal}

	ErrInvalidReadingId         = &Error{Code: CodeInvalidReadingId}
	ErrInvalidScript            = &Error{Code: CodeInvalidScript}
	ErrInvalidSynthesisSettings = &Error{Code: CodeInvalidSynthesisSettings}
	ErrInvalidRendering         = &Error{Code: CodeInvalidRendering}
	ErrInvalidReadingDecision   = &Error{Code: CodeInvalidReadingDecision}
	ErrReadingRequiresApproval  = &Error{Code: CodeReadingRequiresApproval}
	ErrRenderingNotCurrent      = &Error{Code: CodeRenderingNotCurrent}
	ErrReadingIllegalTransition = &Error{Code: CodeReadingIllegalTransition}
)
