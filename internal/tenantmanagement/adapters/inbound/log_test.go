package inbound_test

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
// name (P-25). Before the adapter moved onto httpjson both families logged
// cause.Error(), which is `json: unknown field "<the caller's text>"`.
func TestTheRefusalLogCarriesNoCallerText(t *testing.T) {
	const marker = "zzzCallerChoseThisName"
	check := func(t *testing.T, logs *lockedBuffer, resp *http.Response, raw []byte) {
		t.Helper()
		assertRefusal(t, resp, raw, http.StatusBadRequest, "invalid_request_body")
		logged := logs.String()
		if strings.Contains(logged, marker) || strings.Contains(string(raw), marker) {
			t.Errorf("the caller's text reached the log or the body: %s / %s", logged, raw)
		}
		if !strings.Contains(logged, "request_body_unknown_field") {
			t.Errorf("the refusal was not logged with its code: %s", logged)
		}
	}

	t.Run("the admission family", func(t *testing.T) {
		var logs lockedBuffer
		r := newRigLogging(t, 0, 0, &logs)
		resp, raw := r.selectTenant(tenanttest.TenantARaw, func(b map[string]any) { b[marker] = 1 })
		check(t, &logs, resp, raw)
	})
	t.Run("the platform administration family", func(t *testing.T) {
		var logs lockedBuffer
		r := newAdminRigLogging(t, platformSeam(t), &logs)
		resp, raw := r.do(http.MethodPost, r.tenantPath(tenanttest.TenantARaw)+"/lifecycle", map[string]any{
			"step": "request_suspension", "expectedTenantEpoch": 2, "reason": "why", marker: true,
		})
		check(t, &logs, resp, raw)
	})
}
