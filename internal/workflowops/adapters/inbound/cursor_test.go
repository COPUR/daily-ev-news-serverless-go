package inbound_test

import (
	"encoding/base64"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/cursor"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/adapters/inbound"
)

// The runs.list cursor over HTTP (NFR-CAP-009, data key design slice DKP-17,
// backlog DKB-12). The cursor a caller sees is sealed; an incoming one opens
// only under the scope and listing it was issued for and the ring's current or
// previous key. Every refusal is the context's existing invalid_request.

// withCursorKeys serves the same service and admission behind a second
// handler with another key ring, as a redeployment after a rotation would.
func (r *rig) withCursorKeys(ring cursor.KeyRing) string {
	r.t.Helper()
	handler, err := inbound.NewHandler(r.svc, r.principals, r.admission, r.clock, inbound.Options{
		MaxStaleness: tenanttest.AdmissionStaleness,
		MaxBodyBytes: 4 << 10,
		Logger:       slog.New(slog.NewJSONHandler(io.Discard, nil)),
		CursorKeys:   ring,
	})
	if err != nil {
		r.t.Fatalf("NewHandler: %v", err)
	}
	server := httptest.NewServer(handler.Routes())
	r.t.Cleanup(server.Close)
	return server.URL
}

func (r *rig) getAt(base, path string) (int, string, []byte) {
	r.t.Helper()
	resp, err := http.Get(base + path)
	if err != nil {
		r.t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		r.t.Fatalf("read: %v", err)
	}
	code := ""
	if resp.StatusCode != http.StatusOK {
		code = problemCode(r.t, raw)
	}
	return resp.StatusCode, code, raw
}

func TestTheRunListingPagesEveryRowExactlyOnceThroughSealedCursors(t *testing.T) {
	r := newRig(t)
	a := tenanttest.TenantARaw
	want := map[string]bool{}
	for _, key := range []string{"k-1", "k-2", "k-3", "k-4", "k-5", "k-6", "k-7"} {
		want[r.startRun(a, startBody(key)).RunId] = true
	}
	seen := map[string]int{}
	path, pages := runsPath(a)+"?limit=3", 0
	for {
		page := r.page(path)
		pages++
		for _, item := range page.Items {
			seen[item.RunId]++
		}
		if page.NextCursor == nil {
			break
		}
		if strings.Contains(*page.NextCursor, "#") || strings.Contains(*page.NextCursor, "run_") {
			t.Fatalf("a cursor shows the port's key: %q", *page.NextCursor)
		}
		if pages > 10 {
			t.Fatal("the listing did not end")
		}
		path = runsPath(a) + "?limit=3&cursor=" + url.QueryEscape(*page.NextCursor)
	}
	if pages != 3 {
		t.Errorf("seven runs in pages of three took %d pages, want 3", pages)
	}
	if len(seen) != len(want) {
		t.Fatalf("saw %d runs, want %d", len(seen), len(want))
	}
	for id, n := range seen {
		if !want[id] || n != 1 {
			t.Errorf("run %s seen %d times", id, n)
		}
	}
}

func TestAForgedTruncatedOrRawRunCursorIsRefusedAsAnInvalidRequest(t *testing.T) {
	r := newRig(t)
	a := tenanttest.TenantARaw
	for _, key := range []string{"k-1", "k-2", "k-3"} {
		r.startRun(a, startBody(key))
	}
	first := r.page(runsPath(a) + "?limit=1")
	if first.NextCursor == nil {
		t.Fatal("no cursor")
	}
	sealed := *first.NextCursor
	raw, err := base64.RawURLEncoding.DecodeString(sealed)
	if err != nil {
		t.Fatalf("the cursor is not base64url: %v", err)
	}
	inner := string(raw[2+int(raw[1]) : len(raw)-32])
	edited := append([]byte(nil), raw...)
	edited[len(raw)-33] ^= 0x01 // the last byte of the inner cursor, MAC kept

	before := r.store.lastPage()
	for name, candidate := range map[string]string{
		"an edited inner key":     base64.RawURLEncoding.EncodeToString(edited),
		"truncated":               sealed[:len(sealed)-3],
		"garbage":                 "not-a-cursor",
		"the raw sort key itself": inner,
		"padded":                  sealed + "=",
	} {
		status, code, body := r.getAt(r.server.URL, runsPath(a)+"?limit=1&cursor="+url.QueryEscape(candidate))
		if status != http.StatusBadRequest || code != "invalid_request" {
			t.Errorf("%s: %d %s, want 400 invalid_request", name, status, body)
		}
		if strings.Contains(string(body), candidate) {
			t.Errorf("%s: the refusal repeats the cursor", name)
		}
	}
	if after := r.store.lastPage(); after != before {
		t.Errorf("a refused cursor reached the port: %+v", after)
	}
	if logs := r.logs.String(); strings.Contains(logs, sealed[:len(sealed)-3]) || strings.Contains(logs, inner) {
		t.Error("the log carries a presented cursor")
	}
}

// A cursor from another listing does not open here, even under the same
// tenant and key: the listing name is bound into the MAC.
func TestACursorFromAnotherListingIsRefused(t *testing.T) {
	r := newRig(t)
	a := tenanttest.TenantARaw
	r.startRun(a, startBody("k-1"))
	r.startRun(a, startBody("k-2"))
	sealer, err := cursor.NewSealer(cursorKeys(t, cursorKey(t, "k1", "one")))
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := sealer.Seal(r.pair.A.Scope, cursor.Binding{Listing: "content.articles.list", Filter: []string{"DRAFT"}}, []byte("RUN#"+namedRun))
	if err != nil {
		t.Fatal(err)
	}
	status, code, body := r.getAt(r.server.URL, runsPath(a)+"?limit=1&cursor="+url.QueryEscape(foreign))
	if status != http.StatusBadRequest || code != "invalid_request" {
		t.Fatalf("another listing's cursor: %d %s", status, body)
	}
}

func TestARunCursorSignedByARetiredKeyIsRefusedAndOneByThePreviousKeyOpens(t *testing.T) {
	r := newRig(t)
	a := tenanttest.TenantARaw
	for _, key := range []string{"k-1", "k-2", "k-3"} {
		r.startRun(a, startBody(key))
	}
	first := r.page(runsPath(a) + "?limit=1")
	signedByK1 := *first.NextCursor
	k1, k2, k3 := cursorKey(t, "k1", "one"), cursorKey(t, "k2", "two"), cursorKey(t, "k3", "three")

	rotated := r.withCursorKeys(cursorKeys(t, k2, k1))
	status, _, body := r.getAt(rotated, runsPath(a)+"?limit=1&cursor="+url.QueryEscape(signedByK1))
	if status != http.StatusOK {
		t.Fatalf("a cursor signed by the previous key: %d %s", status, body)
	}
	var page runPage
	mustJSON(t, body, &page)
	if page.NextCursor == nil {
		t.Fatal("no next cursor after rotation")
	}
	signedByK2 := *page.NextCursor

	retired := r.withCursorKeys(cursorKeys(t, k3, k2))
	if status, code, body := r.getAt(retired, runsPath(a)+"?limit=1&cursor="+url.QueryEscape(signedByK1)); status != http.StatusBadRequest || code != "invalid_request" {
		t.Fatalf("a cursor signed by a retired key: %d %s", status, body)
	}
	if status, _, body := r.getAt(retired, runsPath(a)+"?limit=1&cursor="+url.QueryEscape(signedByK2)); status != http.StatusOK {
		t.Fatalf("a cursor signed by the still-verifying key: %d %s", status, body)
	}
}
