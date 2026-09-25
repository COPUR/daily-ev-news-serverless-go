package inbound

import (
	"errors"
	"net/http"
	"sort"
	"strings"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

// statusFor is the closed refusal set. Every use-case and domain error the
// design names lands on one code, the domain causes the use case wraps under a
// broader code are still named, and anything unrecognised is an internal error
// rather than a guess.
func TestStatusForCoversTheClosedRefusalSet(t *testing.T) {
	// The shapes translate produces: a use-case code wrapping a domain cause.
	wrapped := func(code error, cause error) error { return errors.Join(code, cause) }

	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"nil", nil, http.StatusOK, ""},

		{"not admitted", application.ErrNotAdmitted, http.StatusForbidden, codeNotAdmitted},
		{"scope mismatch", sk.ErrScopeMismatch, http.StatusForbidden, codeNotAdmitted},
		{"not admitted wrapping a scope mismatch", wrapped(application.ErrNotAdmitted, sk.ErrScopeMismatch), http.StatusForbidden, codeNotAdmitted},
		{"invalid scope from the domain", domain.ErrInvalidScope, http.StatusForbidden, codeNotAdmitted},

		{"not found", application.ErrNotFound, http.StatusNotFound, codeRunNotFound},

		{"version conflict", application.ErrVersionConflict, http.StatusConflict, codeVersionConflict},
		{"stored version conflict", domain.ErrVersionConflict, http.StatusConflict, codeVersionConflict},
		{"version conflict wrapping the stored one", wrapped(application.ErrVersionConflict, domain.ErrVersionConflict), http.StatusConflict, codeVersionConflict},

		{"illegal transition", domain.ErrIllegalTransition, http.StatusConflict, codeIllegalTransition},
		{"illegal transition wrapped as a version conflict", wrapped(application.ErrVersionConflict, domain.ErrIllegalTransition), http.StatusConflict, codeIllegalTransition},
		{"stage not monotonic wrapped as a version conflict", wrapped(application.ErrVersionConflict, domain.ErrStageNotMonotonic), http.StatusConflict, codeIllegalTransition},

		{"retry exhausted", domain.ErrRetryExhausted, http.StatusConflict, codeRetryExhausted},
		{"retry exhausted wrapped as refused", wrapped(application.ErrRefused, domain.ErrRetryExhausted), http.StatusConflict, codeRetryExhausted},

		{"idempotency mismatch", application.ErrIdempotencyMismatch, http.StatusConflict, codeIdempotencyConflict},
		{"idempotency mismatch from the domain", domain.ErrIdempotencyMismatch, http.StatusConflict, codeIdempotencyConflict},
		{"idempotency mismatch wrapping the domain's", wrapped(application.ErrIdempotencyMismatch, domain.ErrIdempotencyMismatch), http.StatusConflict, codeIdempotencyConflict},

		{"reason required", domain.ErrInvalidReason, http.StatusUnprocessableEntity, codeReasonRequired},
		{"reason required wrapped as refused", wrapped(application.ErrRefused, domain.ErrInvalidReason), http.StatusUnprocessableEntity, codeReasonRequired},

		{"invalid command", application.ErrInvalidCommand, http.StatusBadRequest, codeInvalidRequest},
		{"invalid id", domain.ErrInvalidId, http.StatusBadRequest, codeInvalidRequest},
		{"invalid command wrapping an invalid id", wrapped(application.ErrInvalidCommand, domain.ErrInvalidId), http.StatusBadRequest, codeInvalidRequest},

		{"idempotency mismatch", application.ErrIdempotencyMismatch, http.StatusConflict, codeIdempotencyConflict},
		{"idempotency mismatch from the domain", domain.ErrIdempotencyMismatch, http.StatusConflict, codeIdempotencyConflict},
		{"idempotency mismatch wrapping the domain one", wrapped(application.ErrIdempotencyMismatch, domain.ErrIdempotencyMismatch), http.StatusConflict, codeIdempotencyConflict},

		{"a port failure wrapped as refused", wrapped(application.ErrRefused, errors.New("the table is on fire")), http.StatusInternalServerError, codeInternalError},
		{"refused alone", application.ErrRefused, http.StatusInternalServerError, codeInternalError},
		{"misconfigured", application.ErrMisconfigured, http.StatusInternalServerError, codeInternalError},
		{"already exists", application.ErrAlreadyExists, http.StatusInternalServerError, codeInternalError},
		{"invalid actor: a wiring defect, not an operator mistake", domain.ErrInvalidActor, http.StatusInternalServerError, codeInternalError},
		{"invalid stage from storage", domain.ErrInvalidStage, http.StatusInternalServerError, codeInternalError},
		{"unknown state from storage", domain.ErrUnknownState, http.StatusInternalServerError, codeInternalError},
		{"anything else", errors.New("something nobody named"), http.StatusInternalServerError, codeInternalError},
	}

	seen := map[string]string{}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, p := statusFor(tc.err)
			if status != tc.wantStatus || p.Code != tc.wantCode {
				t.Fatalf("statusFor = %d %q, want %d %q", status, p.Code, tc.wantStatus, tc.wantCode)
			}
			if tc.err == nil {
				return
			}
			if p.Message == "" {
				t.Error("a refusal carries no message")
			}
			if strings.Contains(p.Message, tc.err.Error()) || strings.Contains(p.Message, "workflow_") {
				t.Errorf("the message repeats the cause: %q", p.Message)
			}
			// One code, one message: a code is never reworded.
			if prior, ok := seen[p.Code]; ok && prior != p.Message {
				t.Errorf("code %q has two messages: %q and %q", p.Code, prior, p.Message)
			}
			seen[p.Code] = p.Message
		})
	}

	// The set statusFor produces is exactly the design's, less the two codes
	// the transport raises before a use case runs.
	var produced []string
	for code := range seen {
		produced = append(produced, code)
	}
	sort.Strings(produced)
	want := []string{codeIdempotencyConflict, codeIllegalTransition, codeInternalError, codeInvalidRequest, codeNotAdmitted, codeReasonRequired, codeRetryExhausted, codeRunNotFound, codeVersionConflict}
	sort.Strings(want)
	if strings.Join(produced, ",") != strings.Join(want, ",") {
		t.Errorf("statusFor produces %v, want %v", produced, want)
	}
}

// decodeCause classifies a decoder failure into a fixed cause so the log never
// carries a fragment of the body: no field name, no offending character.
func TestDecodeCauseNeverRepeatsTheBody(t *testing.T) {
	bodyCauses := []error{
		errors.New(`json: unknown field "secretField"`),
		errors.New("invalid character 'z' looking for beginning of value"),
	}
	for _, cause := range bodyCauses {
		status, classified := decodeCause(cause)
		if status != http.StatusBadRequest {
			t.Errorf("%v: status %d", cause, status)
		}
		for _, leak := range []string{"secretField", "'z'"} {
			if strings.Contains(classified.Error(), leak) {
				t.Errorf("the classified cause repeats the body: %v", classified)
			}
		}
	}
	if status, classified := decodeCause(&http.MaxBytesError{Limit: 4}); status != http.StatusRequestEntityTooLarge || classified != errBodyTooLarge {
		t.Errorf("an oversized body classified as %d %v", status, classified)
	}
}
