package inbound_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// SR-2: a body that names a field with the caller's text is refused, and the
// log line recording the refusal carries the decoder's typed code, never the
// name (P-25). Before the adapter moved onto httpjson it logged
// cause.Error(), which is `json: unknown field "<the caller's text>"`.
func TestTheRefusalLogCarriesNoCallerText(t *testing.T) {
	const marker = "zzzCallerChoseThisName"
	cases := []struct {
		name     string
		path     string
		body     string
		wantCode string
	}{
		{"unknown field on a required body", proposalsPath(tenanttest.TenantARaw), `{"proposalId":"","` + marker + `":1}`, "request_body_unknown_field"},
		{"unknown field on an optional body", runsPath(tenanttest.TenantARaw), `{"` + marker + `":1}`, "request_body_unknown_field"},
		{"a second document on an optional body", runsPath(tenanttest.TenantARaw), `{} {"` + marker + `":1}`, "request_body_second_document"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			resp, raw := r.doRaw(http.MethodPost, tc.path, []byte(tc.body))
			expectRefusal(t, resp, raw, http.StatusBadRequest, "invalid_request_body")
			logged := r.logs.String()
			if strings.Contains(logged, marker) || strings.Contains(string(raw), marker) {
				t.Errorf("the caller's text reached the log or the body: %s / %s", logged, raw)
			}
			if !strings.Contains(logged, tc.wantCode) {
				t.Errorf("the refusal was not logged with its code: %s", logged)
			}
		})
	}
}
