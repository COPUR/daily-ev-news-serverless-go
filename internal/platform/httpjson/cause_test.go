package httpjson

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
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

// coded stands in for an error declared where no Typed hook can name it, an
// outbound adapter's key error for instance. Its Error() carries text that
// must never reach a log; its code and detail are what Coded promises.
type coded struct {
	code, detail string
	cause        error
}

func (e *coded) Error() string       { return e.code + ": TENANT#callerValue: " + fmt.Sprint(e.cause) }
func (e *coded) Unwrap() error       { return e.cause }
func (e *coded) CauseCode() string   { return e.code }
func (e *coded) CauseDetail() string { return e.detail }

var _ Coded = (*coded)(nil)

// A key builder's refusal crosses a context's package boundary as
// keygrammar's own type, which no hook can name.
var _ Coded = (*keygrammar.Error)(nil)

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
			name:    "a coded error: its code and detail, never its Error()",
			err:     &coded{code: "ctx_key_unscoped", detail: "a tenant-owned record needs a tenant scope"},
			exactly: ptr("ctx_key_unscoped: a tenant-owned record needs a tenant scope"),
			forbid:  []string{"TENANT#"},
		},
		{
			name:    "a coded error under a wrap, its cause by the same rules",
			err:     fmt.Errorf("storing %q: %w", "callerValue", &coded{code: "ctx_key_unscoped", detail: "d", cause: errors.New("callerValue")}),
			exactly: ptr("*fmt.wrapError <- ctx_key_unscoped: d <- *errors.errorString"),
		},
		{
			name: "a context's hook wins over Coded for the same error",
			err:  &coded{code: "ctx_key_unscoped", detail: "d"},
			typed: func(err error) (string, string, bool) {
				if _, ok := err.(*coded); ok {
					return "hook_code", "hook detail", true
				}
				return "", "", false
			},
			exactly: ptr("hook_code: hook detail"),
		},
		{
			name:   "a key grammar refusal by its code and detail, and the kernel cause it wraps",
			err:    fmt.Errorf("building a key: %w", keygrammar.ErrScopeMissing),
			want:   []string{"*fmt.wrapError <- key_scope_missing"},
			forbid: []string{"*keygrammar.Error"},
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

type failingPrincipals struct{ err error }

func (f failingPrincipals) Principal(*http.Request) (sk.Principal, error) {
	return sk.Principal{}, f.err
}

func ptr(s string) *string { return &s }
