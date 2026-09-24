package main

import (
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The Catalog stage's tests drive its pages the way a browser would, over the
// seeded admission store. Nothing here reaches the service or the store: what
// a page shows is what the mounted routes answered.

func newCatalogHarness(t *testing.T) *stageHarness {
	t.Helper()
	return newStageHarness(t, func(adm *admissions, clock sk.Clock, log *slog.Logger) []Stage {
		source, err := adm.For("catalog")
		if err != nil {
			t.Fatal(err)
		}
		stage, err := newCatalogStage(source, clock, log, tenanttest.CellPrimary)
		if err != nil {
			t.Fatal(err)
		}
		return []Stage{stage}
	})
}

// digestOf is a chunk's digest: the hash of the bytes named by seed.
func catalogDigest(seed string) string { return sk.ContentHashOf([]byte(seed)).String() }

// catalogSource is the digest a caller declares for a file whose chunks have
// these digests. The rule is the domain's, read here as a fixture would read
// it — the test is the caller who chunked the file, and the page never
// computes it for the operator.
func catalogSource(t *testing.T, digests ...string) string {
	t.Helper()
	chunks := make([]domain.ChunkDigest, 0, len(digests))
	for i, raw := range digests {
		h, err := sk.ParseContentHash(raw)
		if err != nil {
			t.Fatal(err)
		}
		chunks = append(chunks, domain.ChunkDigest{Number: uint32(i + 1), Digest: h})
	}
	return domain.SourceDigestOf(chunks).String()
}

var (
	catalogLocationRe = regexp.MustCompile(`^/catalog/imports/(imp_[0-9a-z]+)\?ok=(\w+)$`)
	catalogVersionRe  = regexp.MustCompile(`name="expectedVersion" value="(\d+)"`)
	catalogPhraseRe   = regexp.MustCompile(`Type the phrase <code>([a-z]+-[0-9a-f]{12})</code>`)
)

// requestImport catalogOffers a one-file import through the page and returns the
// import id the redirect named.
func catalogRequest(t *testing.T, h *stageHarness, cookies []*http.Cookie, source string, chunks int) string {
	t.Helper()
	rec := h.post(cookies, "/catalog/imports/request", url.Values{
		"vendor": {"Vendor Co"}, "sourceHash": {source}, "chunkCount": {strconv.Itoa(chunks)},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("request import: %d %s", rec.Code, head(rec, 400))
	}
	m := catalogLocationRe.FindStringSubmatch(rec.Header().Get("Location"))
	if m == nil || m[2] != "requested" {
		t.Fatalf("request import redirected to %q", rec.Header().Get("Location"))
	}
	return m[1]
}

// versionOn reads the expectedVersion the import page would send.
func catalogVersionOn(t *testing.T, body string) string {
	t.Helper()
	m := catalogVersionRe.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("the page carries no expectedVersion: %s", body[:min(600, len(body))])
	}
	return m[1]
}

// act sends one verb from the import page and expects the redirect that
// names it.
func catalogAct(t *testing.T, h *stageHarness, cookies []*http.Cookie, id, action string, values url.Values) {
	t.Helper()
	rec := h.post(cookies, "/catalog/imports/"+id+"/"+action, values)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/catalog/imports/"+id+"?ok="+action {
		t.Fatalf("%s: %d %q %s", action, rec.Code, rec.Header().Get("Location"), head(rec, 400))
	}
}

// goLive walks one one-chunk file through the pages to ACTIVATED and returns
// its id.
func catalogGoLive(t *testing.T, h *stageHarness, cookies []*http.Cookie, seed, products string) string {
	t.Helper()
	hash := catalogDigest(seed)
	id := catalogRequest(t, h, cookies, catalogSource(t, hash), 1)
	page := h.get(cookies, "/catalog/imports/"+id)
	catalogAct(t, h, cookies, id, "read_chunk", url.Values{
		"expectedVersion": {catalogVersionOn(t, page.Body.String())}, "chunk": {"1"}, "chunkHash": {hash},
		"vendor": {"Vendor Co"}, "products": {products},
	})
	page = h.get(cookies, "/catalog/imports/"+id)
	catalogAct(t, h, cookies, id, "validate", url.Values{"expectedVersion": {catalogVersionOn(t, page.Body.String())}})
	page = h.get(cookies, "/catalog/imports/"+id)
	catalogAct(t, h, cookies, id, "activate", url.Values{"expectedVersion": {catalogVersionOn(t, page.Body.String())}})
	return id
}

func catalogOffers(t *testing.T, body, what string) {
	t.Helper()
	if !strings.Contains(body, what) {
		t.Errorf("the page does not offer %q:\n%s", what, body[:min(1200, len(body))])
	}
}

func hides(t *testing.T, body, what string) {
	t.Helper()
	if strings.Contains(body, what) {
		t.Errorf("the page catalogOffers %q and must not", what)
	}
}

// --- (a) the story ---------------------------------------------------------------

func TestCatalogStoryThroughThePages(t *testing.T) {
	h := newCatalogHarness(t)
	a := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)

	// An unused catalogue reads as empty, not absent, and catalogOffers no governed
	// command: there is nothing to reclassify and nothing to roll back to.
	rec := h.get(a, "/catalog")
	if rec.Code != http.StatusOK {
		t.Fatalf("catalog page: %d %s", rec.Code, head(rec, 400))
	}
	body := rec.Body.String()
	catalogOffers(t, body, "No version has been activated yet")
	hides(t, body, `action="/catalog/migration"`)
	hides(t, body, `action="/catalog/rollback"`)

	rec = h.get(a, "/catalog/imports")
	body = rec.Body.String()
	catalogOffers(t, body, "No import has been offered")
	catalogOffers(t, body, `action="/catalog/imports/request"`)

	// Offer a two-chunk file. 202 is a receipt, and the page says so.
	first, second := catalogDigest("file-1/1"), catalogDigest("file-1/2")
	id := catalogRequest(t, h, a, catalogSource(t, first, second), 2)
	rec = h.get(a, "/catalog/imports/"+id+"?ok=requested")
	body = rec.Body.String()
	catalogOffers(t, body, "202 Accepted, a receipt of committed intent")
	catalogOffers(t, body, `<span class="state">RECEIVED</span>`)
	// From RECEIVED the table allows rejection and, through the reader, the
	// move into VALIDATING. Validate and Activate are not offered.
	catalogOffers(t, body, `action="/catalog/imports/`+id+`/reject"`)
	catalogOffers(t, body, "Harness only: play the reader")
	catalogOffers(t, body, `action="/catalog/imports/`+id+`/read_chunk"`)
	catalogOffers(t, body, `action="/catalog/imports/`+id+`/fail_chunk"`)
	hides(t, body, `/validate"`)
	hides(t, body, `/activate"`)
	if v := catalogVersionOn(t, body); v != "1" {
		t.Fatalf("a requested import is at version 1, page says %s", v)
	}

	// The reader reports chunk 1. VALIDATING catalogOffers Validate and Reject and
	// still takes chunks.
	catalogAct(t, h, a, id, "read_chunk", url.Values{
		"expectedVersion": {"1"}, "chunk": {"1"}, "chunkHash": {first}, "vendor": {"Vendor Co"},
		"products": {"SKU-1|Wallbox One|chargers|WH-1|3\nSKU-2|Cable Two|cables|WH-1|9"},
	})
	rec = h.get(a, "/catalog/imports/"+id)
	body = rec.Body.String()
	catalogOffers(t, body, `<span class="state">VALIDATING</span>`)
	catalogOffers(t, body, "1 of 2 chunks")
	catalogOffers(t, body, `/validate"`)
	catalogOffers(t, body, `/reject"`)
	catalogOffers(t, body, "Harness only: play the reader")
	catalogOffers(t, body, `name="chunk" value="2"`)
	hides(t, body, `/activate"`)

	// Validating a partial file is offered by the table and refused by the
	// route: the page shows the real refusal with its code.
	rec = h.post(a, "/catalog/imports/"+id+"/validate", url.Values{"expectedVersion": {"2"}})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `class="code">validation_incomplete<`) {
		t.Fatalf("validating a partial file: %d %s", rec.Code, head(rec, 600))
	}

	catalogAct(t, h, a, id, "read_chunk", url.Values{
		"expectedVersion": {"2"}, "chunk": {"2"}, "chunkHash": {second}, "vendor": {"Vendor Co"},
		"products": {"SKU-3|Adapter Three|chargers|WH-2|1"},
	})
	catalogAct(t, h, a, id, "validate", url.Values{"expectedVersion": {"3"}})
	rec = h.get(a, "/catalog/imports/"+id+"?ok=validate")
	body = rec.Body.String()
	catalogOffers(t, body, `<span class="state">VALIDATED</span>`)
	catalogOffers(t, body, "Nobody outside this context can see it yet")
	catalogOffers(t, body, `/activate"`)
	catalogOffers(t, body, `/reject"`)
	hides(t, body, `/validate"`)
	// A validated import takes no more chunks: the reader's panel is gone.
	hides(t, body, "play the reader")

	// Nothing is visible before activation: the products route refuses.
	rec = h.get(a, "/catalog/products")
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `class="code">product_not_found<`) {
		t.Fatalf("products before activation: %d %s", rec.Code, head(rec, 600))
	}

	catalogAct(t, h, a, id, "activate", url.Values{"expectedVersion": {"4"}})
	rec = h.get(a, "/catalog/imports/"+id+"?ok=activate")
	body = rec.Body.String()
	catalogOffers(t, body, `<span class="state">ACTIVATED</span>`)
	catalogOffers(t, body, "<strong>live</strong>")
	catalogOffers(t, body, "is terminal; the table allows no transition from it")
	hides(t, body, `<form method="post" action="/catalog/imports/`+id)

	// The catalogue now points at it, lists what it says, and catalogOffers a
	// migration but no rollback: no other version has been served.
	rec = h.get(a, "/catalog")
	body = rec.Body.String()
	catalogOffers(t, body, "Live version <a class=\"id\" href=\"/catalog/imports/"+id+"\">")
	catalogOffers(t, body, "Wallbox One")
	catalogOffers(t, body, "Adapter Three")
	catalogOffers(t, body, `action="/catalog/migration"`)
	hides(t, body, `action="/catalog/rollback"`)
	catalogOffers(t, body, "Nothing to roll back to")

	// A product page names the version that stated it.
	rec = h.get(a, "/catalog/products")
	body = rec.Body.String()
	productRe := regexp.MustCompile(`href="/catalog/products/(prd_[0-9a-z]+)"`)
	m := productRe.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("the products page links no product: %s", body[:min(800, len(body))])
	}
	rec = h.get(a, "/catalog/products/"+m[1])
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `href="/catalog/imports/`+id+`"`) {
		t.Fatalf("product page: %d %s", rec.Code, head(rec, 600))
	}

	// A second file goes live; the first becomes a rollback target.
	other := catalogGoLive(t, h, a, "file-2", "SKU-9|Nine|cables|WH-1|2")
	rec = h.get(a, "/catalog")
	body = rec.Body.String()
	catalogOffers(t, body, "Live version <a class=\"id\" href=\"/catalog/imports/"+other+"\">")
	catalogOffers(t, body, `<input type="hidden" name="to" value="`+id+`">`)
	hides(t, body, `<input type="hidden" name="to" value="`+other+`">`)

	// The rollback preview changes nothing and names the phrase; the typed
	// phrase is the one mutation.
	rec = h.get(a, "/catalog/rollback?"+url.Values{"reason": {"the second file was wrong"}, "to": {id}}.Encode())
	if rec.Code != http.StatusOK {
		t.Fatalf("rollback preview: %d %s", rec.Code, head(rec, 600))
	}
	body = rec.Body.String()
	catalogOffers(t, body, "Nothing has changed")
	pm := catalogPhraseRe.FindStringSubmatch(body)
	if pm == nil || !strings.HasPrefix(pm[1], "rollback-") {
		t.Fatalf("the preview names no phrase: %s", body[:min(1200, len(body))])
	}
	rec = h.get(a, "/catalog")
	catalogOffers(t, rec.Body.String(), "Live version <a class=\"id\" href=\"/catalog/imports/"+other+"\">")

	rec = h.post(a, "/catalog/rollback", url.Values{"reason": {"the second file was wrong"}, "to": {id}, "confirmation": {pm[1]}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/catalog?ok=rolled_back" {
		t.Fatalf("rollback confirm: %d %q %s", rec.Code, rec.Header().Get("Location"), head(rec, 600))
	}
	rec = h.get(a, "/catalog?ok=rolled_back")
	body = rec.Body.String()
	catalogOffers(t, body, "Rolled back: the catalogue points at the version named")
	catalogOffers(t, body, "Live version <a class=\"id\" href=\"/catalog/imports/"+id+"\">")
	catalogOffers(t, body, `<input type="hidden" name="to" value="`+other+`">`)
	catalogOffers(t, body, "Wallbox One")

	// A migration: preview, then a confirmation, then a validated import that
	// still needs a person to activate it. 202 is a receipt.
	rec = h.get(a, "/catalog/migration?"+url.Values{"reason": {"the vendor renamed the category"}, "from": {"chargers"}, "to": {"wallboxes"}}.Encode())
	if rec.Code != http.StatusOK {
		t.Fatalf("migration preview: %d %s", rec.Code, head(rec, 600))
	}
	body = rec.Body.String()
	catalogOffers(t, body, "move 2 products from chargers to wallboxes")
	pm = catalogPhraseRe.FindStringSubmatch(body)
	if pm == nil || !strings.HasPrefix(pm[1], "reclassify-") {
		t.Fatalf("the preview names no phrase: %s", body[:min(1200, len(body))])
	}
	// A category nobody is in previews with nothing affected and catalogOffers no
	// confirmation, because the route would refuse one.
	rec = h.get(a, "/catalog/migration?"+url.Values{"reason": {"probe"}, "from": {"nowhere"}, "to": {"elsewhere"}}.Encode())
	body = rec.Body.String()
	catalogOffers(t, body, "would change nothing")
	hides(t, body, `name="confirmation"`)

	rec = h.post(a, "/catalog/migration", url.Values{
		"reason": {"the vendor renamed the category"}, "from": {"chargers"}, "to": {"wallboxes"}, "confirmation": {pm[1]},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("migration confirm: %d %s", rec.Code, head(rec, 600))
	}
	lm := catalogLocationRe.FindStringSubmatch(rec.Header().Get("Location"))
	if lm == nil || lm[2] != "migration_accepted" {
		t.Fatalf("migration confirm redirected to %q", rec.Header().Get("Location"))
	}
	rec = h.get(a, rec.Header().Get("Location"))
	body = rec.Body.String()
	catalogOffers(t, body, "Migration accepted: 202, a receipt of committed intent")
	catalogOffers(t, body, `<span class="state">VALIDATED</span>`)
	catalogOffers(t, body, `/activate"`)
	hides(t, body, "<strong>live</strong>")

	// The live catalogue is untouched until that second decision.
	rec = h.get(a, "/catalog")
	catalogOffers(t, rec.Body.String(), "Live version <a class=\"id\" href=\"/catalog/imports/"+id+"\">")
}

// --- (b) no tenant ---------------------------------------------------------------

func TestCatalogPagesRedirectWhenNoTenantIsChosen(t *testing.T) {
	h := newCatalogHarness(t)
	for _, path := range []string{"/catalog", "/catalog/imports", "/catalog/imports/imp_0000000000000000000001",
		"/catalog/products", "/catalog/products/prd_0000000000000000000001", "/catalog/migration", "/catalog/rollback"} {
		rec := h.get(nil, path)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/console/operator" {
			t.Errorf("GET %s with no operator: %d → %q", path, rec.Code, rec.Header().Get("Location"))
		}
	}
	for _, path := range []string{"/catalog/imports/request", "/catalog/imports/imp_0000000000000000000001/validate",
		"/catalog/migration", "/catalog/rollback"} {
		rec := h.post(nil, path, url.Values{})
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/console/operator" {
			t.Errorf("POST %s with no operator: %d → %q", path, rec.Code, rec.Header().Get("Location"))
		}
	}
}

// --- (c) a read-only membership ----------------------------------------------------

func TestCatalogReaderIsRefusedOnEveryMutation(t *testing.T) {
	h := newCatalogHarness(t)
	a := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	id := catalogGoLive(t, h, a, "file-1", "SKU-1|One|chargers|WH-1|1")

	reader := h.as("op-reader", tenanttest.TenantARaw)
	// Reads are admitted: the reader sees the catalogue and the import.
	rec := h.get(reader, "/catalog")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), id) {
		t.Fatalf("reader on the catalogue page: %d %s", rec.Code, head(rec, 400))
	}
	if rec := h.get(reader, "/catalog/imports/"+id); rec.Code != http.StatusOK {
		t.Fatalf("reader on the import page: %d %s", rec.Code, head(rec, 400))
	}

	// Every mutation is the adapter's one flat refusal for a missing grant.
	hash := catalogDigest("file-2")
	for _, attempt := range []struct {
		path   string
		values url.Values
	}{
		{"/catalog/imports/request", url.Values{"vendor": {"Vendor Co"}, "sourceHash": {catalogSource(t, hash)}, "chunkCount": {"1"}}},
		{"/catalog/imports/" + id + "/reject", url.Values{"expectedVersion": {"1"}, "reason": {"no"}}},
		{"/catalog/imports/" + id + "/read_chunk", url.Values{"expectedVersion": {"1"}, "chunk": {"1"}, "chunkHash": {hash}}},
		{"/catalog/rollback", url.Values{"reason": {"r"}, "to": {id}, "confirmation": {"rollback-000000000000"}}},
		{"/catalog/migration", url.Values{"reason": {"r"}, "from": {"a"}, "to": {"b"}, "confirmation": {"reclassify-000000000000"}}},
	} {
		rec := h.post(reader, attempt.path, attempt.values)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `class="code">not_admitted<`) {
			t.Errorf("reader POST %s: %d %s", attempt.path, rec.Code, head(rec, 600))
		}
	}
	// The previews are the same routes with an empty confirmation, and they
	// need the admin grant too: a reader is refused before anything is
	// previewed.
	rec = h.get(reader, "/catalog/rollback?"+url.Values{"reason": {"r"}, "to": {id}}.Encode())
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `class="code">not_admitted<`) {
		t.Errorf("reader rollback preview: %d %s", rec.Code, head(rec, 600))
	}
}

// --- (d) Tenant A and Tenant B ------------------------------------------------------

func TestCatalogTenantBSeesNothingOfTenantA(t *testing.T) {
	h := newCatalogHarness(t)
	a := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	id := catalogGoLive(t, h, a, "file-1", "SKU-1|One|chargers|WH-1|1")

	b := h.as(h.pair.B.Principal.Subject, tenanttest.TenantBRaw)
	rec := h.get(b, "/catalog/imports")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), id) || !strings.Contains(rec.Body.String(), "No import has been offered") {
		t.Fatalf("B's imports page: %d %s", rec.Code, head(rec, 600))
	}
	rec = h.get(b, "/catalog")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), id) || !strings.Contains(rec.Body.String(), "No version has been activated yet") {
		t.Fatalf("B's catalogue page: %d %s", rec.Code, head(rec, 600))
	}
	rec = h.get(b, "/catalog/imports/"+id)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `class="code">import_not_found<`) {
		t.Fatalf("B on A's import: %d %s", rec.Code, head(rec, 600))
	}
	rec = h.post(b, "/catalog/imports/"+id+"/reject", url.Values{"expectedVersion": {"1"}, "reason": {"not mine"}})
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `class="code">import_not_found<`) {
		t.Fatalf("B rejecting A's import: %d %s", rec.Code, head(rec, 600))
	}
	// A's operator cannot reach B's catalogue by asserting it either: the
	// cookie is an assertion the route re-checks.
	crossed := h.as(h.pair.A.Principal.Subject, tenanttest.TenantBRaw)
	rec = h.get(crossed, "/catalog")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), id) {
		t.Fatalf("A's subject in B's tenant sees A's catalogue: %d %s", rec.Code, head(rec, 600))
	}
}

// --- (e) a stale page --------------------------------------------------------------

func TestCatalogStalePageGetsTheRealConflict(t *testing.T) {
	h := newCatalogHarness(t)
	a := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	hash := catalogDigest("file-1")
	id := catalogRequest(t, h, a, catalogSource(t, hash), 1)
	catalogAct(t, h, a, id, "read_chunk", url.Values{
		"expectedVersion": {"1"}, "chunk": {"1"}, "chunkHash": {hash}, "vendor": {"Vendor Co"}, "products": {"SKU-1|One|c|w|1"},
	})
	// The page that offered version 1 is stale: the import is at 2.
	rec := h.post(a, "/catalog/imports/"+id+"/validate", url.Values{"expectedVersion": {"1"}})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `class="code">version_conflict<`) {
		t.Fatalf("stale validate: %d %s", rec.Code, head(rec, 600))
	}
	if !strings.Contains(rec.Body.String(), `href="/catalog/imports/`+id+`"`) {
		t.Error("the refusal page catalogOffers no way back to the import")
	}
	// Re-reading a chunk from a refreshed page is the domain's own refusal,
	// not a version conflict: the chunk is already accounted for.
	rec = h.post(a, "/catalog/imports/"+id+"/read_chunk", url.Values{
		"expectedVersion": {"2"}, "chunk": {"1"}, "chunkHash": {hash}, "vendor": {"Vendor Co"}, "products": {"SKU-1|One|c|w|1"},
	})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `class="code">duplicate_chunk<`) {
		t.Fatalf("re-read chunk: %d %s", rec.Code, head(rec, 600))
	}
}

func TestCatalogWrongPhraseIsRefusedAndNothingMoves(t *testing.T) {
	h := newCatalogHarness(t)
	a := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	first := catalogGoLive(t, h, a, "file-1", "SKU-1|One|chargers|WH-1|1")
	second := catalogGoLive(t, h, a, "file-2", "SKU-2|Two|chargers|WH-1|1")

	rec := h.post(a, "/catalog/rollback", url.Values{"reason": {"r"}, "to": {first}, "confirmation": {"rollback-000000000000"}})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `class="code">confirmation_required<`) {
		t.Fatalf("wrong phrase: %d %s", rec.Code, head(rec, 600))
	}
	// The way back is the preview, never a resubmission.
	if !strings.Contains(rec.Body.String(), `href="/catalog/rollback?`) {
		t.Error("the refusal page does not lead back to the preview")
	}
	rec = h.get(a, "/catalog")
	catalogOffers(t, rec.Body.String(), "Live version <a class=\"id\" href=\"/catalog/imports/"+second+"\">")

	// A version never served is not a target, and the route says so.
	rec = h.get(a, "/catalog/rollback?"+url.Values{"reason": {"r"}, "to": {"imp_0000000000000000000001"}}.Encode())
	if rec.Code != http.StatusOK {
		t.Fatalf("a preview of an unserved target: %d %s", rec.Code, head(rec, 600))
	}
	pm := catalogPhraseRe.FindStringSubmatch(rec.Body.String())
	if pm == nil {
		t.Fatal("the preview names no phrase")
	}
	rec = h.post(a, "/catalog/rollback", url.Values{"reason": {"r"}, "to": {"imp_0000000000000000000001"}, "confirmation": {pm[1]}})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `class="code">not_activated<`) {
		t.Fatalf("rollback to an unserved version: %d %s", rec.Code, head(rec, 600))
	}
}

// --- the verbs are the table's ----------------------------------------------------

// TestCatalogVerbsEqualTheTransitionTable is the ADR-0033 proof for this
// stage: for every state, the actions the page catalogOffers are exactly the legal
// pairs of the domain's table, and the reader's panel is offered exactly
// where the import still takes chunks.
func TestCatalogVerbsEqualTheTransitionTable(t *testing.T) {
	for _, from := range domain.AllImportStates() {
		var want []string
		for _, to := range domain.AllImportStates() {
			if domain.CheckTransition(from, to) == nil {
				want = append(want, catalogActionTo[to])
			}
		}
		var got []string
		for _, v := range catalogVerbsFor(string(from)) {
			got = append(got, v.Action)
			if _, routed := catalogVerbRoutes[v.Action]; !routed {
				t.Errorf("%s: verb %q has no route", from, v.Action)
			}
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s: page catalogOffers %v, table allows %v", from, got, want)
		}
		for _, v := range catalogOperatorVerbs(string(from)) {
			if v.Action == "read_chunk" {
				t.Errorf("%s: the reader's report is offered as an operator verb", from)
			}
		}
		reader := from == domain.StateValidating || domain.CheckTransition(from, domain.StateValidating) == nil
		if catalogReaderMayReport(string(from)) != reader {
			t.Errorf("%s: reader panel offered = %v, want %v", from, !reader, reader)
		}
		if from.IsTerminal() && (len(got) != 0 || catalogReaderMayReport(string(from))) {
			t.Errorf("%s is terminal and the page catalogOffers %v", from, got)
		}
	}
	if catalogVerbsFor("NOT_A_STATE") != nil || catalogReaderMayReport("NOT_A_STATE") {
		t.Error("an unknown state catalogOffers verbs")
	}
	for action := range catalogVerbRoutes {
		if _, labelled := catalogVerbLabels[action]; !labelled {
			t.Errorf("action %q has a route and no label", action)
		}
	}
}

func TestCatalogProductLinesReachTheRouteAsProducts(t *testing.T) {
	got := catalogProductsFrom("Vendor Co", "SKU-1 | One | chargers | WH-1 | 3\n\n  SKU-2|Two|||x\n")
	if len(got) != 2 {
		t.Fatalf("parsed %d products, want 2", len(got))
	}
	if got[0]["sku"] != "SKU-1" || got[0]["name"] != "One" || got[0]["category"] != "chargers" || got[0]["warehouse"] != "WH-1" || got[0]["unitCount"] != uint64(3) || got[0]["vendor"] != "Vendor Co" {
		t.Errorf("first product = %v", got[0])
	}
	if got[1]["category"] != "" || got[1]["unitCount"] != uint64(0) {
		t.Errorf("second product = %v", got[1])
	}
	if n := len(catalogProductsFrom("Vendor Co", "")); n != 0 {
		t.Errorf("empty lines parsed as %d products", n)
	}
}
