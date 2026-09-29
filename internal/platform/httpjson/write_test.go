package httpjson

import (
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWriteSetsTheSecurityHeaders(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		payload  any
		wantBody string
	}{
		{"a payload", http.StatusCreated, map[string]string{"code": "c", "message": "m"}, "{\"code\":\"c\",\"message\":\"m\"}\n"},
		{"no payload", http.StatusNoContent, nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			if err := Write(rec, tc.status, tc.payload); err != nil {
				t.Fatal(err)
			}
			if rec.Code != tc.status {
				t.Errorf("status %d, want %d", rec.Code, tc.status)
			}
			for header, want := range map[string]string{
				"Content-Type":           "application/json; charset=utf-8",
				"Cache-Control":          "no-store",
				"X-Content-Type-Options": "nosniff",
			} {
				if got := rec.Header().Get(header); got != want {
					t.Errorf("%s = %q, want %q", header, got, want)
				}
			}
			if rec.Body.String() != tc.wantBody {
				t.Errorf("body = %q, want %q", rec.Body.String(), tc.wantBody)
			}
		})
	}
}

// An encoding failure is returned for the caller to log, and what the caller
// logs through Cause is the kind of failure, not the value that failed.
func TestWriteReturnsAnEncodingFailure(t *testing.T) {
	rec := httptest.NewRecorder()
	err := Write(rec, http.StatusOK, map[string]float64{"zzzCallerKey": math.Inf(1)})
	if err == nil {
		t.Fatal("an unencodable payload was written")
	}
	if got := Cause(err, nil); got != "*json.UnsupportedValueError" || strings.Contains(got, "zzzCallerKey") {
		t.Errorf("Cause = %q", got)
	}
}
