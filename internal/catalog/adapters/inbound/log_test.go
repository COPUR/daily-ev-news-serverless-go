package inbound_test

import (
	"bytes"
	"encoding/json"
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
		body     json.RawMessage
		wantCode string
	}{
		{"unknown field", json.RawMessage(`{"` + marker + `":1}`), "request_body_unknown_field"},
		{"unknown field beside known ones", json.RawMessage(`{"vendor":"v","` + marker + `":{"k":"v"}}`), "request_body_unknown_field"},
		{"a second document", json.RawMessage(`{"vendor":"v"} {"` + marker + `":1}`), "request_body_second_document"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			r := newRigLogging(t, &logs)
			resp, raw := r.do(http.MethodPost, importsPath(tenanttest.TenantARaw), tc.body)
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("status %d (%s)", resp.StatusCode, raw)
			}
			logged := logs.String()
			for where, text := range map[string]string{"log": logged, "body": string(raw)} {
				if strings.Contains(text, marker) {
					t.Errorf("the %s carries the caller's text: %s", where, text)
				}
			}
			if !strings.Contains(logged, `"errorCode":"invalid_request_body"`) || !strings.Contains(logged, tc.wantCode) {
				t.Errorf("the refusal was not logged with its code: %s", logged)
			}
		})
	}
}
