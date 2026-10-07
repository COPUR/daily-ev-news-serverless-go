package httpauth_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
)

// Detail is what a log line carries, so it is built from constants and a
// bounded number only. Each reason has its own sentence; the status and the
// field appear only on the reason they belong to and only inside their range.
func TestAdmissionFailureDetailIsFixedText(t *testing.T) {
	answered := func(status int) *httpauth.AdmissionFailure {
		f := httpauth.NewAdmissionFailure(httpauth.AdmissionAnsweredNonOK, nil)
		f.Status = status
		return f
	}
	offContract := func(field httpauth.AdmissionField) *httpauth.AdmissionFailure {
		f := httpauth.NewAdmissionFailure(httpauth.AdmissionOffContract, nil)
		f.Field = field
		return f
	}
	cases := []struct {
		name    string
		failure *httpauth.AdmissionFailure
		want    string
	}{
		{"unverified", httpauth.NewAdmissionFailure(httpauth.AdmissionPrincipalUnverified, nil), "admission was asked about a principal the edge did not verify"},
		{"request invalid", httpauth.NewAdmissionFailure(httpauth.AdmissionRequestInvalid, nil), "the admission request could not be built"},
		{"unreachable", httpauth.NewAdmissionFailure(httpauth.AdmissionUnreachable, nil), "the admission service did not answer"},
		{"timed out", httpauth.NewAdmissionFailure(httpauth.AdmissionTimedOut, nil), "the admission service did not answer within the deadline"},
		{"canceled", httpauth.NewAdmissionFailure(httpauth.AdmissionCanceled, nil), "the request was cancelled before the admission service answered"},
		{"redirect", httpauth.NewAdmissionFailure(httpauth.AdmissionRedirectRefused, nil), "the admission service answered with a redirect, which is not followed"},
		{"status 503", answered(503), "the admission service answered a status other than 200: 503"},
		{"status below range", answered(42), "the admission service answered a status other than 200"},
		{"status above range", answered(600), "the admission service answered a status other than 200"},
		{"off contract at tenantId", offContract(httpauth.AdmissionFieldTenantId), "the answer is not a tenant-admission v1 decision: tenantId"},
		{"off contract at a field nobody declared", offContract(httpauth.AdmissionField("superpowers")), "the answer is not a tenant-admission v1 decision"},
		{"a status on the wrong reason", func() *httpauth.AdmissionFailure {
			f := httpauth.NewAdmissionFailure(httpauth.AdmissionUnreachable, nil)
			f.Status, f.Field = 503, httpauth.AdmissionFieldBody
			return f
		}(), "the admission service did not answer"},
		{"a reason nobody declared", httpauth.NewAdmissionFailure(httpauth.AdmissionFailureReason("made_up"), nil), "the admission source failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.failure.Detail(); got != tc.want {
				t.Errorf("Detail() = %q, want %q", got, tc.want)
			}
		})
	}
}

// The cause stays reachable for errors.Is and errors.As. Error() carries its
// text for a debugger; that is why a log renders Detail and never Error().
func TestAdmissionFailureKeepsItsCause(t *testing.T) {
	cause := errors.New(`Get "https://admission.internal/v1?subject=sub-1042": connection refused`)
	failure := httpauth.NewAdmissionFailure(httpauth.AdmissionUnreachable, cause)

	if !errors.Is(failure, cause) {
		t.Error("errors.Is cannot reach the cause")
	}
	var typed *httpauth.AdmissionFailure
	if !errors.As(error(failure), &typed) || typed.Reason != httpauth.AdmissionUnreachable {
		t.Errorf("errors.As = %+v", typed)
	}
	if !strings.Contains(failure.Error(), "connection refused") || !strings.HasPrefix(failure.Error(), "httpauth: admission_unreachable: ") {
		t.Errorf("Error() = %q", failure.Error())
	}
	if strings.Contains(failure.Detail(), "sub-1042") {
		t.Errorf("Detail() carries the cause: %q", failure.Detail())
	}
	if got := httpauth.NewAdmissionFailure(httpauth.AdmissionTimedOut, nil).Error(); got != "httpauth: admission_timed_out: the admission service did not answer within the deadline" {
		t.Errorf("Error() without a cause = %q", got)
	}
}
