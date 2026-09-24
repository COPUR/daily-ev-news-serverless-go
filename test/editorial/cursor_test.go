package editorial_test

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The articles.list cursor over HTTP (NFR-CAP-009, data key design slice
// DKP-17, backlog DKB-12). The cursor a caller sees is sealed: the
// repository's sort key never leaves the adapter, and an incoming cursor opens
// only under the scope, listing and state it was issued for. Every refusal is
// the context's existing invalid_request.

type listPage struct {
	Items []struct {
		ArticleId string `json:"articleId"`
	} `json:"items"`
	NextCursor string `json:"nextCursor"`
}

func (r *rig) list(base, tenant, query string) (*http.Response, listPage, []byte) {
	r.t.Helper()
	req, err := http.NewRequest(http.MethodGet, base+r.articlesPath(tenant)+"?"+query, nil)
	if err != nil {
		r.t.Fatalf("NewRequest: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		r.t.Fatalf("read: %v", err)
	}
	var page listPage
	if resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal(raw, &page); err != nil {
			r.t.Fatalf("unmarshal: %v", err)
		}
	}
	return resp, page, raw
}

// firstCursor drafts n articles for tenant and returns the cursor of the
// first page of one article.
func (r *rig) firstCursor(tenant string, n int) string {
	r.t.Helper()
	for range n {
		r.draft(tenant)
	}
	resp, page, raw := r.list(r.server.URL, tenant, "state=DRAFT&limit=1")
	if resp.StatusCode != http.StatusOK || page.NextCursor == "" {
		r.t.Fatalf("first page: %d %s", resp.StatusCode, raw)
	}
	return page.NextCursor
}

func assertInvalidRequest(t *testing.T, what string, resp *http.Response, raw []byte) {
	t.Helper()
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(raw), `"code":"invalid_request"`) {
		t.Fatalf("%s: %d %s, want 400 invalid_request", what, resp.StatusCode, raw)
	}
}

// A round trip over several pages returns every article exactly once, and no
// cursor on the way shows a key.
func TestTheArticleListingPagesEveryRowExactlyOnceThroughSealedCursors(t *testing.T) {
	r := newRig(t)
	a := tenanttest.TenantARaw
	want := map[string]bool{}
	for range 7 {
		want[r.draft(a)["articleId"].(string)] = true
	}

	seen := map[string]int{}
	query, pages := "state=DRAFT&limit=2", 0
	for {
		resp, page, raw := r.list(r.server.URL, a, query)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("page %d: %d %s", pages, resp.StatusCode, raw)
		}
		pages++
		for _, item := range page.Items {
			seen[item.ArticleId]++
		}
		if page.NextCursor == "" {
			break
		}
		if strings.Contains(page.NextCursor, "#") || strings.Contains(page.NextCursor, "art_") {
			t.Fatalf("a cursor shows the repository's key: %q", page.NextCursor)
		}
		if pages > 10 {
			t.Fatal("the listing did not end")
		}
		query = "state=DRAFT&limit=2&cursor=" + url.QueryEscape(page.NextCursor)
	}
	if pages != 4 {
		t.Errorf("seven articles in pages of two took %d pages, want 4", pages)
	}
	if len(seen) != len(want) {
		t.Fatalf("saw %d articles, want %d", len(seen), len(want))
	}
	for id, n := range seen {
		if !want[id] || n != 1 {
			t.Errorf("article %s seen %d times", id, n)
		}
	}
}

func TestAForgedTruncatedOrRawCursorIsRefusedAsAnInvalidRequest(t *testing.T) {
	r := newRig(t)
	a := tenanttest.TenantARaw
	sealed := r.firstCursor(a, 3)
	raw, err := base64.RawURLEncoding.DecodeString(sealed)
	if err != nil {
		t.Fatalf("the cursor is not base64url: %v", err)
	}
	inner := raw[2+int(raw[1]) : len(raw)-32]
	flipped := append([]byte(nil), raw...)
	flipped[len(flipped)-1] ^= 0x01
	// The attacker's edit: the same token with one byte of the inner key
	// changed, keeping the MAC it cannot recompute.
	rewound := append([]byte(nil), raw...)
	rewound[2+int(raw[1])+len(inner)-1] ^= 0x01

	for name, candidate := range map[string]string{
		"a flipped MAC bit":       base64.RawURLEncoding.EncodeToString(flipped),
		"an edited inner key":     base64.RawURLEncoding.EncodeToString(rewound),
		"truncated":               sealed[:len(sealed)-4],
		"garbage":                 "not-a-cursor",
		"the raw sort key itself": string(inner),
	} {
		resp, _, body := r.list(r.server.URL, a, "state=DRAFT&limit=1&cursor="+url.QueryEscape(candidate))
		assertInvalidRequest(t, name, resp, body)
		if strings.Contains(string(body), candidate) {
			t.Errorf("%s: the refusal repeats the cursor", name)
		}
	}
}

// A cursor for one state is refused on another: the state is bound into the
// MAC, so a DRAFT cursor cannot position a PUBLISHED listing.
func TestACursorForOneStateIsRefusedOnAnother(t *testing.T) {
	r := newRig(t)
	a := tenanttest.TenantARaw
	sealed := r.firstCursor(a, 2)
	for _, state := range []string{"PUBLISHED", "UNDER_REVIEW", "draft"} {
		resp, _, body := r.list(r.server.URL, a, "state="+state+"&limit=1&cursor="+url.QueryEscape(sealed))
		assertInvalidRequest(t, state, resp, body)
	}
	resp, _, body := r.list(r.server.URL, a, "state=DRAFT&limit=1&cursor="+url.QueryEscape(sealed))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("the cursor was refused for the state it was issued for: %d %s", resp.StatusCode, body)
	}
}

// Rotation over HTTP: after the signing key rotates, a cursor signed by the
// previous key still opens; once that key is retired, it is refused.
func TestACursorSignedByARetiredKeyIsRefusedAndOneByThePreviousKeyOpens(t *testing.T) {
	r := newRig(t)
	a := tenanttest.TenantARaw
	signedByK1 := r.firstCursor(a, 3)
	k1, k2, k3 := cursorKey(t, "k1", "one"), cursorKey(t, "k2", "two"), cursorKey(t, "k3", "three")

	rotated := r.withCursorKeys(cursorKeys(t, k2, k1))
	resp, page, body := r.list(rotated, a, "state=DRAFT&limit=1&cursor="+url.QueryEscape(signedByK1))
	if resp.StatusCode != http.StatusOK || len(page.Items) != 1 {
		t.Fatalf("a cursor signed by the previous key: %d %s", resp.StatusCode, body)
	}
	signedByK2 := page.NextCursor

	retired := r.withCursorKeys(cursorKeys(t, k3, k2))
	resp, _, body = r.list(retired, a, "state=DRAFT&limit=1&cursor="+url.QueryEscape(signedByK1))
	assertInvalidRequest(t, "a cursor signed by a retired key", resp, body)
	resp, _, body = r.list(retired, a, "state=DRAFT&limit=1&cursor="+url.QueryEscape(signedByK2))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("a cursor signed by the still-verifying key was refused: %d %s", resp.StatusCode, body)
	}

	rekeyed := r.withCursorKeys(cursorKeys(t, cursorKey(t, "k1", "another")))
	resp, _, body = r.list(rekeyed, a, "state=DRAFT&limit=1&cursor="+url.QueryEscape(signedByK1))
	assertInvalidRequest(t, "a cursor under re-keyed material", resp, body)
}

// Tenant A's cursor presented by Tenant B, for the same listing and state,
// is refused as invalid_request. Both tenants hold articles, so a cursor that
// opened would have a page to position.
func TestTenantIsolationTenantAsCursorIsRefusedUnderTenantB(t *testing.T) {
	r := newRig(t)
	a, b := tenanttest.TenantARaw, tenanttest.TenantBRaw
	sealedForA := r.firstCursor(a, 3)

	r.principals.principal = r.pair.B.Principal
	r.draft(b)
	r.draft(b)
	resp, _, body := r.list(r.server.URL, b, "state=DRAFT&limit=1&cursor="+url.QueryEscape(sealedForA))
	assertInvalidRequest(t, "tenant A's cursor under tenant B", resp, body)

	// And the reverse: B's own cursor is refused under A.
	_, pageB, _ := r.list(r.server.URL, b, "state=DRAFT&limit=1")
	if pageB.NextCursor == "" {
		t.Fatal("tenant B has no second page")
	}
	if pageB.NextCursor == sealedForA {
		t.Fatal("two tenants were issued the same cursor")
	}
	r.principals.principal = r.pair.A.Principal
	resp, _, body = r.list(r.server.URL, a, "state=DRAFT&limit=1&cursor="+url.QueryEscape(pageB.NextCursor))
	assertInvalidRequest(t, "tenant B's cursor under tenant A", resp, body)

	// Each tenant's own cursor still opens for it.
	resp, _, body = r.list(r.server.URL, a, "state=DRAFT&limit=1&cursor="+url.QueryEscape(sealedForA))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tenant A's own cursor: %d %s", resp.StatusCode, body)
	}
}
