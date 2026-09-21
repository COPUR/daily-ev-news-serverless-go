package inbound

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The refusal set is closed, and this is its table: every error the use cases
// can hand the adapter, the status and code it becomes, and the proof that no
// message ever carries the cause. The routes prove reachability over the wire;
// this proves the mapping itself, including the branches a wired service never
// reaches.

// wrapped stands in for the application's wrapping of a domain cause: the outer
// error answers errors.Is by code, and the cause is reachable through Unwrap.
type wrapped struct{ outer, cause error }

func (w wrapped) Error() string        { return w.outer.Error() + ": " + w.cause.Error() }
func (w wrapped) Is(target error) bool { return errors.Is(w.outer, target) }
func (w wrapped) Unwrap() error        { return w.cause }
func wrap(outer, cause error) error    { return wrapped{outer: outer, cause: cause} }
func withDetail(code application.Code) error {
	return &application.Error{Code: code, Detail: "DETAIL-THAT-MUST-STAY-IN-THE-LOG"}
}

func TestStatusForMapsEveryUseCaseErrorToAStableCode(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		res        resource
		wantStatus int
		wantCode   string
	}{
		{"nil is success", nil, runResource, http.StatusOK, ""},

		{"not admitted", withDetail(application.CodeNotAdmitted), runResource, http.StatusForbidden, "not_admitted"},
		{"a scope mismatch from the kernel", sk.ErrScopeMismatch, runResource, http.StatusForbidden, "not_admitted"},
		{"an invalid scope translated by the use case", wrap(application.ErrNotAdmitted, domain.ErrInvalidScope), runResource, http.StatusForbidden, "not_admitted"},

		{"a run that does not exist", withDetail(application.CodeNotFound), runResource, http.StatusNotFound, "run_not_found"},
		{"a proposal that does not exist", withDetail(application.CodeNotFound), answerResource, http.StatusNotFound, "proposal_not_found"},
		{"a proposal id that collides", withDetail(application.CodeAlreadyExists), proposalResource, http.StatusConflict, "proposal_already_exists"},
		{"a run id that collides", withDetail(application.CodeAlreadyExists), runResource, http.StatusConflict, "run_already_exists"},

		{"a stale expected version", withDetail(application.CodeVersionConflict), runResource, http.StatusConflict, "version_conflict"},
		{"a proposal already answered", wrap(application.ErrVersionConflict, domain.ErrIllegalTransition), answerResource, http.StatusConflict, "version_conflict"},
		{"a stored run without a version", wrap(application.ErrVersionConflict, domain.ErrVersionConflict), runResource, http.StatusConflict, "version_conflict"},

		{"a threshold outside the policy", wrap(application.ErrInvalidCommand, domain.ErrInvalidThreshold), runResource, http.StatusUnprocessableEntity, "invalid_threshold"},
		{"a member the command cannot name", wrap(application.ErrInvalidCommand, domain.ErrInvalidMember), proposalResource, http.StatusUnprocessableEntity, "invalid_member"},
		{"one article named twice, refused by the domain", wrap(application.ErrRefused, domain.ErrInvalidMember), proposalResource, http.StatusUnprocessableEntity, "invalid_member"},
		{"a corrupt stored proposal on an answer route stays a refusal", wrap(application.ErrRefused, domain.ErrInvalidMember), answerResource, http.StatusServiceUnavailable, "refused"},
		{"a corrupt stored run threshold stays a refusal", wrap(application.ErrRefused, domain.ErrInvalidThreshold), runResource, http.StatusServiceUnavailable, "refused"},

		{"a machine answering", withDetail(application.CodeModelMayNotDecide), answerResource, http.StatusUnprocessableEntity, "model_may_not_decide"},
		{"a proposal naming no model", wrap(application.ErrModelMayNotDecide, domain.ErrModelMayNotDecide), proposalResource, http.StatusUnprocessableEntity, "model_may_not_decide"},

		{"a malformed command", withDetail(application.CodeInvalidCommand), runResource, http.StatusBadRequest, "invalid_request"},
		{"a bare domain error nobody recognises", domain.ErrClusterTooSmall, runResource, http.StatusBadRequest, "invalid_request"},

		{"a pass that stopped without deciding", withDetail(application.CodeRefused), runResource, http.StatusServiceUnavailable, "refused"},
		{"a port failure", wrap(application.ErrRefused, errors.New("the table is on fire")), runResource, http.StatusServiceUnavailable, "refused"},
		{"a rehydration failure with no route path", wrap(application.ErrRefused, domain.ErrNoPrimary), runResource, http.StatusServiceUnavailable, "refused"},

		{"a misconfigured service", withDetail(application.CodeMisconfigured), runResource, http.StatusInternalServerError, "internal_error"},
		{"an error no case recognises", errors.New("something nobody expected"), runResource, http.StatusInternalServerError, "internal_error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, p := statusFor(tc.err, tc.res)
			if status != tc.wantStatus || p.Code != tc.wantCode {
				t.Fatalf("statusFor = %d %q, want %d %q", status, p.Code, tc.wantStatus, tc.wantCode)
			}
			if tc.err == nil {
				return
			}
			if p.Message == "" {
				t.Error("a refusal carries no message")
			}
			if strings.Contains(p.Message, "DETAIL-THAT-MUST-STAY-IN-THE-LOG") || strings.Contains(p.Message, "on fire") || strings.Contains(p.Message, "nobody expected") {
				t.Errorf("the message carries the cause: %q", p.Message)
			}
		})
	}
}

// One code, one message: two errors that map to the same code answer with the
// same fixed text, so a client cannot tell them apart by reading the body.
func TestRefusalMessagesAreFixedPerCode(t *testing.T) {
	seen := map[string]string{}
	for _, err := range []error{
		withDetail(application.CodeNotAdmitted), sk.ErrScopeMismatch,
		withDetail(application.CodeVersionConflict), wrap(application.ErrVersionConflict, domain.ErrIllegalTransition),
		withDetail(application.CodeInvalidCommand), domain.ErrClusterTooSmall,
		withDetail(application.CodeRefused), wrap(application.ErrRefused, errors.New("boom")),
		withDetail(application.CodeMisconfigured), errors.New("boom"),
	} {
		_, p := statusFor(err, runResource)
		if prior, ok := seen[p.Code]; ok && prior != p.Message {
			t.Errorf("code %q answers with two messages: %q and %q", p.Code, prior, p.Message)
		}
		seen[p.Code] = p.Message
	}
}
