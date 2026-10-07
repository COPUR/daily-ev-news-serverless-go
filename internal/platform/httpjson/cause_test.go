package httpjson

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// contextError stands in for a bounded context's own typed error, which this
// package cannot import and reaches only through a Typed hook.
type contextError struct {
	code, detail string
	cause        error
}

func (e *contextError) Error() string { return e.code + ": " + e.detail + ": " + fmt.Sprint(e.cause) }
func (e *contextError) Unwrap() error { return e.cause }

func contextTyped(err error) (string, string, bool) {
	if t, ok := err.(*contextError); ok {
		return t.code, t.detail, true
	}
	return "", "", false
}

// selfish is an error whose Unwrap answers itself.
type selfish struct{}

func (s *selfish) Error() string { return "selfish" }
func (s *selfish) Unwrap() error { return s }

// What reaches the log is the chain of stable codes and rule details, and for
// anything untyped only what kind of error it was: a decode error names the
// caller's field, a hash error quotes the caller's value, and neither is ours
// to write down.
func TestCauseCarriesCodesNotCallerText(t *testing.T) {
	var unknownField error
	if err := strictDecode(`{"zzzCallerChoseThis": 1}`); err != nil {
		unknownField = err
	} else {
		t.Fatal("the decoder accepted an unknown field")
	}

	cases := []struct {
		name    string
		err     error
		typed   Typed
		want    []string
		forbid  []string
		exactly *string
	}{
		{
			name:    "nothing",
			err:     nil,
			exactly: ptr(""),
		},
		{
			name:    "a context's typed chain, through its hook",
			err:     fmt.Errorf("storing %q: %w", "callerValue", &contextError{code: "ctx_invalid_id", detail: "a run needs an id", cause: sk.ErrScopeMismatch}),
			typed:   contextTyped,
			exactly: ptr("*fmt.wrapError <- ctx_invalid_id: a run needs an id <- " + string(sk.CodeScopeMismatch)),
		},
		{
			name:    "a context's typed error with no hook is only its type",
			err:     &contextError{code: "ctx_invalid_id", detail: "d", cause: errors.New("callerValue")},
			exactly: ptr("*httpjson.contextError <- *errors.errorString"),
		},
		{
			name:    "kernel error with a detail",
			err:     &sk.Error{Code: sk.CodeTenantIdInvalid, Detail: "a tenant id has a fixed grammar"},
			exactly: ptr(string(sk.CodeTenantIdInvalid) + ": a tenant id has a fixed grammar"),
		},
		{
			name:    "transport refusal: the code, and its cause by the same rules",
			err:     refusal(t, fmt.Errorf("callerValue %w", sk.ErrScopeMismatch)),
			exactly: ptr(httpauth.CodeUnauthenticated + " <- *fmt.wrapError <- " + string(sk.CodeScopeMismatch)),
		},
		{
			name: "an admission failure: its reason and fixed detail, and its cause only by type",
			err: httpauth.NewAdmissionFailure(httpauth.AdmissionUnreachable, &url.Error{
				Op: "Get", URL: "https://admission.internal/v1?subject=callerValue&tenant=tnt_01JBQZ3F7K29QD8M4XZ6B1VN5H",
				Err: errors.New("dial tcp admission.internal:443: connection refused"),
			}),
			exactly: ptr(string(httpauth.AdmissionUnreachable) + ": the admission service did not answer <- *url.Error <- *errors.errorString"),
			forbid:  []string{"admission.internal", "tnt_01JBQZ3F7K29QD8M4XZ6B1VN5H", "connection refused"},
		},
		{
			name: "the transport's refusal over an admission failure names both",
			err: notAdmitted(t, func() error {
				f := httpauth.NewAdmissionFailure(httpauth.AdmissionAnsweredNonOK, nil)
				f.Status = 503
				return f
			}()),
			exactly: ptr(httpauth.CodeNotAdmitted + " <- " + string(httpauth.AdmissionAnsweredNonOK) + ": the admission service answered a status other than 200: 503"),
		},
		{
			name: "an admission answer off contract names the field and its kernel cause",
			err: func() error {
				f := httpauth.NewAdmissionFailure(httpauth.AdmissionOffContract, &sk.Error{Code: sk.CodeTenantIdInvalid, Detail: "a tenant id has a fixed grammar"})
				f.Field = httpauth.AdmissionFieldTenantId
				return f
			}(),
			exactly: ptr(string(httpauth.AdmissionOffContract) + ": the answer is not a tenant-admission v1 decision: tenantId <- " + string(sk.CodeTenantIdInvalid) + ": a tenant id has a fixed grammar"),
		},
		{
			name:    "hash error quoting the value",
			err:     fmt.Errorf("%w: %q", sk.ErrInvalidContentHash, "sha256:deadbeef"),
			exactly: ptr("*fmt.wrapError <- *errors.errorString"),
			forbid:  []string{"deadbeef"},
		},
		{
			name:    "the decoder's own unknown-field refusal",
			err:     unknownField,
			exactly: ptr("json: unknown field"),
		},
		{
			name:    "a decode refusal",
			err:     fmt.Errorf("decoding: %w", &DecodeError{Code: CodeBodyMalformed, Detail: "syntax error at byte 3"}),
			exactly: ptr("*fmt.wrapError <- request_body_malformed: syntax error at byte 3"),
		},
		{
			name:    "a joined error renders each branch",
			err:     errors.Join(sk.ErrScopeMissing, errors.New("callerValue")),
			exactly: ptr("*errors.joinError <- [" + string(sk.CodeScopeMissing) + " | *errors.errorString]"),
		},
		{
			name: "a chain that never ends is cut",
			err:  &selfish{},
			want: []string{"*httpjson.selfish", "…"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Cause(tc.err, tc.typed)
			if tc.exactly != nil && got != *tc.exactly {
				t.Fatalf("Cause = %q, want %q", got, *tc.exactly)
			}
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("%q lacks %q", got, w)
				}
			}
			for _, f := range append(tc.forbid, "callerValue", "zzzCallerChoseThis") {
				if strings.Contains(got, f) {
					t.Errorf("%q carries the caller's text %q", got, f)
				}
			}
		})
	}
}

func TestCauseBoundsTheWalk(t *testing.T) {
	got := Cause(&selfish{}, nil)
	if n := strings.Count(got, "*httpjson.selfish"); n != maxChain {
		t.Errorf("rendered %d links, want the bound %d", n, maxChain)
	}
}

// strictDecode is the decoder as a context would build it without Decode.
func strictDecode(body string) error {
	dec := json.NewDecoder(strings.NewReader(body))
	dec.DisallowUnknownFields()
	return dec.Decode(new(struct{}))
}

// refusal is the transport's refusal of a request whose principal could not
// be read for the reason cause gives.
func refusal(t *testing.T, cause error) error {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	_, refused := httpauth.TenantContextFor(r, failingPrincipals{cause}, nil, nil, 0, "")
	if refused == nil {
		t.Fatal("no refusal")
	}
	return refused
}

// notAdmitted is the transport's refusal of a verified principal whose
// admission source failed for the reason cause gives.
func notAdmitted(t *testing.T, cause error) error {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	_, refused := httpauth.TenantContextFor(r, verifiedPrincipals{}, failingAdmission{cause}, nil, 0, "")
	if refused == nil {
		t.Fatal("no refusal")
	}
	return refused
}

type verifiedPrincipals struct{}

func (verifiedPrincipals) Principal(*http.Request) (sk.Principal, error) {
	return sk.Principal{Subject: "sub-1042", Verified: true}, nil
}

type failingAdmission struct{ err error }

func (f failingAdmission) Admit(*http.Request, sk.Principal, string) (sk.AdmissionDecision, error) {
	return sk.AdmissionDecision{}, f.err
}

type failingPrincipals struct{ err error }

func (f failingPrincipals) Principal(*http.Request) (sk.Principal, error) {
	return sk.Principal{}, f.err
}

func ptr(s string) *string { return &s }
