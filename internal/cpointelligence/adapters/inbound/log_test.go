package inbound_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// SR-2: a query refused for a key or a value the caller wrote is logged with
// its typed code, and never with the key or the value (P-25).
func TestTheRefusalLogCarriesNoCallerText(t *testing.T) {
	const marker = "zzzCallerChoseThis"
	list := tenantStations(tenanttest.TenantARaw)
	for name, path := range map[string]string{
		"unknown query key":  list + "?limit=10&" + marker + "=1",
		"limit":              list + "?limit=" + marker,
		"availableOnly":      list + "?limit=10&availableOnly=" + marker,
		"socket type":        list + "?limit=10&socketType=" + marker,
		"operator":           list + "?limit=10&operator=epdk:" + marker + "%20x",
		"station id":         list + "/epdk:" + marker + "%20x",
		"repeated query key": list + "?limit=10&operator=epdk:" + marker + "&operator=epdk:" + marker,
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			resp, raw := r.get(path)
			expectProblem(t, resp, raw, http.StatusBadRequest, "invalid_request")
			logged := r.logs.String()
			if !strings.Contains(logged, `"errorCode":"invalid_request"`) || !strings.Contains(logged, "cpo.") {
				t.Errorf("the refusal was not logged with its code: %s", logged)
			}
			if strings.Contains(logged, marker) {
				t.Errorf("the log carries the caller's text: %s", logged)
			}
		})
	}
}
