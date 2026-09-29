package editorial_test

import (
	"bytes"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// lockedBuffer is written by the server's goroutine and read by the test's.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// SR-2: a body that names a field with the caller's text is refused, and the
// log line recording the refusal carries the decoder's typed code, never the
// name (P-25). Before the adapter moved onto httpjson it logged
// cause.Error(), which is `json: unknown field "<the caller's text>"`.
func TestTheRefusalLogCarriesNoCallerText(t *testing.T) {
	const marker = "zzzCallerChoseThisName"
	var logs lockedBuffer
	r := newRigLogging(t, &logs)

	resp, raw := r.do(http.MethodPost, r.articlesPath(tenanttest.TenantARaw), map[string]any{
		"headline": "h", "body": "b", "locale": "en", "actorId": "e", marker: "v"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status %d (%s)", resp.StatusCode, raw)
	}
	logged := logs.String()
	for where, text := range map[string]string{"log": logged, "body": string(raw)} {
		if strings.Contains(text, marker) {
			t.Errorf("the %s carries the caller's text: %s", where, text)
		}
	}
	if !strings.Contains(logged, `"errorCode":"invalid_request_body"`) || !strings.Contains(logged, "request_body_unknown_field") {
		t.Errorf("the refusal was not logged with its code: %s", logged)
	}
}
