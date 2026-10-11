package inbound

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"sort"
	"strings"
	"syscall"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// wrapped stands in for the application's own wrapping, whose cause field is
// unexported: errors.Is walks fmt's %w the same way it walks Error.Unwrap.
func wrapped(err error) error { return fmt.Errorf("refused: %w", err) }

// The refusal set is closed. Every code below is one the design names, and
// every error the use cases can return lands on exactly one of them.
func TestStatusForMapsTheClosedRefusalSet(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		which      resource
		wantStatus int
		wantCode   string
	}{
		{"nil", nil, policyResource, http.StatusOK, ""},

		{"not admitted", application.ErrNotAdmitted, policyResource, http.StatusForbidden, "not_admitted"},
		{"scope mismatch", sk.ErrScopeMismatch, policyResource, http.StatusForbidden, "not_admitted"},
		{"invalid scope, wrapped", wrapped(domain.ErrInvalidScope), policyResource, http.StatusForbidden, "not_admitted"},

		{"policy not found", application.ErrNotFound, policyResource, http.StatusNotFound, "source_policy_not_found"},
		{"definition not found", application.ErrNotFound, subscriptionResource, http.StatusNotFound, "platform_source_not_found"},
		{"policy not found on a run start", application.ErrNotFound, runStartResource, http.StatusNotFound, "source_policy_not_found"},
		{"run not found", application.ErrNotFound, runResource, http.StatusNotFound, "run_not_found"},

		{"policy exists", application.ErrAlreadyExists, policyResource, http.StatusConflict, "source_policy_already_exists"},
		{"subscription exists", application.ErrAlreadyExists, subscriptionResource, http.StatusConflict, "source_policy_already_exists"},
		{"run exists on a start", application.ErrAlreadyExists, runStartResource, http.StatusConflict, "run_already_exists"},
		{"run exists", application.ErrAlreadyExists, runResource, http.StatusConflict, "run_already_exists"},

		{"version conflict", application.ErrVersionConflict, policyResource, http.StatusConflict, "version_conflict"},
		{"domain version conflict", wrapped(domain.ErrVersionConflict), runResource, http.StatusConflict, "version_conflict"},
		{"illegal transition", wrapped(domain.ErrIllegalTransition), runResource, http.StatusConflict, "illegal_transition"},
		{"policy disabled", wrapped(domain.ErrPolicyDisabled), runStartResource, http.StatusConflict, "policy_disabled"},

		// Connector outcomes. A read this platform attempted and could not use
		// is answered as what it was, never as an internal error.
		{"the source refused us", application.NewFetchError(application.FetchRefused, false, nil), policyResource, http.StatusBadGateway, "source_refused"},
		{"the source could not be reached", application.NewFetchError(application.FetchUnreachable, true, nil), policyResource, http.StatusBadGateway, "source_unreachable"},
		{"the source asked for a slower pace", application.NewFetchError(application.FetchRateLimited, true, nil), policyResource, http.StatusServiceUnavailable, "source_rate_limited"},
		{"the source is not readable as this method", application.NewFetchError(application.FetchUnreadable, false, nil), policyResource, http.StatusUnprocessableEntity, "source_unreadable"},
		{"the source answered with too much", application.NewFetchError(application.FetchTooLarge, false, nil), policyResource, http.StatusRequestEntityTooLarge, "source_too_large"},
		{"the source did not answer in time", application.NewFetchError(application.FetchTimedOut, true, nil), runResource, http.StatusGatewayTimeout, "source_timed_out"},
		{"this platform declined to make the request", application.NewFetchError(application.FetchRefusedLocally, false, nil), policyResource, http.StatusBadRequest, "invalid_request"},
		{"a connector refusal wrapped by a use case", wrapped(application.NewFetchError(application.FetchRefused, false, nil)), policyResource, http.StatusBadGateway, "source_refused"},
		{"subscription stale", wrapped(domain.ErrSubscriptionStale), policyResource, http.StatusConflict, "subscription_stale"},
		{"duplicate item", wrapped(domain.ErrDuplicateItem), runResource, http.StatusConflict, "duplicate_item"},
		{"batch limit exceeded", wrapped(domain.ErrBatchLimitExceeded), runResource, http.StatusConflict, "batch_limit_exceeded"},

		{"rate limit", wrapped(domain.ErrInvalidRateLimit), policyResource, http.StatusUnprocessableEntity, "invalid_rate_limit"},
		{"user agent", wrapped(domain.ErrInvalidUserAgent), policyResource, http.StatusUnprocessableEntity, "invalid_user_agent"},
		{"robots stale", wrapped(domain.ErrRobotsStale), policyResource, http.StatusUnprocessableEntity, "robots_stale"},
		{"robots disallowed", wrapped(domain.ErrRobotsDisallowed), policyResource, http.StatusUnprocessableEntity, "robots_disallowed"},
		{"access wall", wrapped(domain.ErrAccessWallBypass), policyResource, http.StatusUnprocessableEntity, "access_wall_bypass"},
		{"batch limit", wrapped(domain.ErrInvalidBatchLimit), runStartResource, http.StatusUnprocessableEntity, "invalid_batch_limit"},
		{"receipt", wrapped(domain.ErrInvalidReceipt), runResource, http.StatusUnprocessableEntity, "invalid_receipt"},
		{"reason", wrapped(domain.ErrInvalidReason), runResource, http.StatusUnprocessableEntity, "invalid_reason"},

		{"source key", wrapped(domain.ErrInvalidSourceKey), policyResource, http.StatusBadRequest, "invalid_source_key"},
		{"endpoint", wrapped(domain.ErrInvalidEndpoint), policyResource, http.StatusBadRequest, "invalid_endpoint"},
		{"method", wrapped(domain.ErrInvalidMethod), policyResource, http.StatusBadRequest, "invalid_method"},
		{"source type", wrapped(domain.ErrInvalidSourceType), policyResource, http.StatusBadRequest, "invalid_source_type"},
		{"id", wrapped(domain.ErrInvalidId), policyResource, http.StatusBadRequest, "invalid_id"},
		{"invalid command", application.ErrInvalidCommand, runResource, http.StatusBadRequest, "invalid_request"},
		{"a domain refusal nobody mapped", &domain.Error{Code: "acquisition_something_new"}, policyResource, http.StatusBadRequest, "invalid_request"},

		{"corrupt stored state", wrapped(domain.ErrUnknownState), runResource, http.StatusInternalServerError, "internal_error"},
		{"misconfigured", application.ErrMisconfigured, policyResource, http.StatusInternalServerError, "internal_error"},
		{"refused with no domain cause", application.ErrRefused, policyResource, http.StatusInternalServerError, "internal_error"},
		{"unscoped port call", sk.ErrScopeMissing, policyResource, http.StatusInternalServerError, "internal_error"},
		{"anything else", errors.New("the table is unreachable"), policyResource, http.StatusInternalServerError, "internal_error"},
	}
	produced := map[string]bool{}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, p := statusFor(tc.err, tc.which)
			if status != tc.wantStatus || p.Code != tc.wantCode {
				t.Fatalf("statusFor = %d %q, want %d %q", status, p.Code, tc.wantStatus, tc.wantCode)
			}
			if tc.err != nil && p.Message == "" {
				t.Error("a refusal carries a fixed message")
			}
			if tc.err != nil && strings.Contains(p.Message, tc.err.Error()) {
				t.Error("the fixed message repeats the cause")
			}
			produced[p.Code] = true
		})
	}

	// Two codes come from the transport itself, before any use case runs.
	produced["unauthenticated"] = true
	produced["invalid_request_body"] = true
	delete(produced, "")
	var got []string
	for code := range produced {
		got = append(got, code)
	}
	sort.Strings(got)
	want := []string{
		"access_wall_bypass", "batch_limit_exceeded", "duplicate_item", "illegal_transition",
		"internal_error", "invalid_batch_limit", "invalid_endpoint", "invalid_id", "invalid_method",
		"invalid_rate_limit", "invalid_reason", "invalid_receipt", "invalid_request", "invalid_request_body",
		"invalid_source_key", "invalid_source_type", "invalid_user_agent", "not_admitted",
		"platform_source_not_found", "policy_disabled", "robots_disallowed", "robots_stale",
		"run_already_exists", "run_not_found", "source_policy_already_exists", "source_policy_not_found",
		"source_rate_limited", "source_refused", "source_timed_out", "source_too_large",
		"source_unreachable", "source_unreadable",
		"subscription_stale", "unauthenticated", "version_conflict",
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("the refusal set is not the designed one:\n got %v\nwant %v", got, want)
	}
}

// Every way a scope can be wrong is the same answer: the caller learns that it
// was refused, never whether the tenant, the grant or the scope was at fault.
func TestTenantIsolationEveryScopeRefusalIsTheSameAnswer(t *testing.T) {
	first, firstProblem := statusFor(application.ErrNotAdmitted, policyResource)
	for name, err := range map[string]error{
		"scope mismatch":       sk.ErrScopeMismatch,
		"domain invalid scope": wrapped(domain.ErrInvalidScope),
		"foreign aggregate":    &application.Error{Code: application.CodeNotAdmitted, Detail: "the stored policy belongs to another scope"},
	} {
		status, p := statusFor(err, runResource)
		if status != first || p != firstProblem {
			t.Errorf("%s: %d %+v differs from %d %+v", name, status, p, first, firstProblem)
		}
	}
	if first != http.StatusForbidden || firstProblem.Code != "not_admitted" {
		t.Errorf("the scope refusal is %d %q", first, firstProblem.Code)
	}
}

// What reaches the log is the chain of stable codes and rule details, and for
// anything untyped only what kind of error it was: a decode error names the
// caller's field, a hash error quotes the caller's value, and neither is ours
// to write down.
func TestCauseForCarriesCodesNotCallerText(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		want    []string
		forbid  []string
		exactly string
	}{
		{
			name: "typed chain",
			err:  fmt.Errorf("storing: %w", &domain.Error{Code: domain.CodeInvalidId, Detail: "a run needs an id"}),
			want: []string{"acquisition_invalid_id: a run needs an id"},
		},
		{
			name: "kernel error",
			err:  sk.ErrScopeMismatch,
			want: []string{string(sk.CodeScopeMismatch)},
		},
		{
			name: "transport refusal",
			err:  &httpauth.Refusal{Code: httpauth.CodeNotAdmitted},
			want: []string{httpauth.CodeNotAdmitted},
		},
		{
			// What the collect use case logs when the raw item store cannot
			// write: its own refusal, then the store's reason. The store's
			// cause is the filesystem's, and its text is the path, which
			// names the tenant and the raw item.
			name: "a raw item store failure under a use-case refusal",
			err: wrapped(application.NewRawItemStoreError(application.RawItemWriteFailed, &fs.PathError{
				Op: "open", Path: "/var/raw/tnt_01JBQZ3F7K29QD8M4XZ6B1VN5H/raw_0000000000000000000009.json.partial", Err: syscall.ENOSPC,
			})),
			want:   []string{"raw_item_write_failed: the body could not be written to the raw item store", "*fs.PathError"},
			forbid: []string{"tnt_01JBQZ3F7K29QD8M4XZ6B1VN5H", "raw_0000000000000000000009", "/var/raw", "no space"},
		},
		{
			name:   "hash error quoting the value",
			err:    fmt.Errorf("%w: %q", sk.ErrInvalidContentHash, "sha256:deadbeef"),
			forbid: []string{"deadbeef"},
		},
		{
			name:   "unknown field naming the field",
			err:    fmt.Errorf("json: unknown field %q", "zzzsecretfield"),
			want:   []string{"json: unknown field"},
			forbid: []string{"zzzsecretfield"},
		},
		{
			name:    "nothing",
			err:     nil,
			exactly: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := causeFor(tc.err)
			if tc.err == nil && got != tc.exactly {
				t.Fatalf("causeFor(nil) = %q", got)
			}
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("%q lacks %q", got, w)
				}
			}
			for _, f := range tc.forbid {
				if strings.Contains(got, f) {
					t.Errorf("%q carries the caller's text %q", got, f)
				}
			}
		})
	}
}
