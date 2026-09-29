package inbound_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// --- port fakes ----------------------------------------------------------------

// memory implements the three catalogue ports inside the test package. The
// layer table forbids this adapter, tests included, from importing the outbound
// store: an inbound adapter that binds an outbound one has skipped the use case.
// So the tests carry their own store, and it behaves as storage does — a Load
// returns a rehydrated copy and a Save checks the version it was told — so a
// use case that mutates an aggregate and then fails to save it leaves nothing
// behind, exactly as it would against the real table.
type memory struct {
	mu       sync.Mutex
	imports  map[string]*domain.CatalogImport
	sources  map[string]string
	catalogs map[string]*domain.Catalog
	// fail, when set, is what every port answers. It is how a test reaches the
	// two answers a healthy store never gives: a typed misconfiguration and an
	// untyped failure.
	fail error
}

func newMemory() *memory {
	return &memory{
		imports:  map[string]*domain.CatalogImport{},
		sources:  map[string]string{},
		catalogs: map[string]*domain.Catalog{},
	}
}

func scopeKey(scope sk.DataScope) (string, error) {
	id, ok := scope.TenantId()
	if !ok {
		return "", errors.New("memory: a port was called without a tenant scope")
	}
	return id.String(), nil
}

func notFound(what string) error {
	return &application.Error{Code: application.CodeNotFound, Detail: "no " + what + " in this scope"}
}

func conflict(what string) error {
	return &application.Error{Code: application.CodeVersionConflict, Detail: "the stored " + what + " moved on since it was read"}
}

func alreadyExists(what string) error {
	return &application.Error{Code: application.CodeAlreadyExists, Detail: what + " already exists in this scope"}
}

func cloneImport(i *domain.CatalogImport) (*domain.CatalogImport, error) {
	return domain.RehydrateImport(i.Scope(), i.Id(), i.SourceHash(), i.Vendor(), i.State(), i.ChunkCount(),
		i.Chunks(), i.Reason(), i.Supersedes(), i.RequestedBy(), i.Version(), i.RequestedAt(), i.UpdatedAt())
}

func cloneCatalog(c *domain.Catalog) (*domain.Catalog, error) {
	return domain.RehydrateCatalog(c.Scope(), c.Active(), c.History(), c.Version(), c.CreatedAt(), c.UpdatedAt())
}

func summaryOf(imp *domain.CatalogImport, active string) application.ImportSummary {
	return application.ImportSummary{
		ImportId: imp.Id().String(), Vendor: imp.Vendor().String(), State: imp.State().String(),
		ChunkCount: imp.ChunkCount(), ChunksRead: len(imp.Chunks()), ProductCount: imp.ProductCount(),
		Reason: imp.Reason(), Version: imp.Version(), Live: active != "" && imp.Id().String() == active,
	}
}

type imports struct{ m *memory }

func (p imports) Load(_ context.Context, scope sk.DataScope, id domain.ImportId) (*domain.CatalogImport, error) {
	p.m.mu.Lock()
	defer p.m.mu.Unlock()
	if p.m.fail != nil {
		return nil, p.m.fail
	}
	k, err := scopeKey(scope)
	if err != nil {
		return nil, err
	}
	stored, ok := p.m.imports[k+"\x00"+id.String()]
	if !ok {
		return nil, notFound("import with that id")
	}
	return cloneImport(stored)
}

func (p imports) LoadBySource(_ context.Context, scope sk.DataScope, hash sk.ContentHash) (*domain.CatalogImport, error) {
	p.m.mu.Lock()
	defer p.m.mu.Unlock()
	if p.m.fail != nil {
		return nil, p.m.fail
	}
	k, err := scopeKey(scope)
	if err != nil {
		return nil, err
	}
	id, ok := p.m.sources[k+"\x00"+hash.String()]
	if !ok {
		return nil, notFound("import for that source")
	}
	return cloneImport(p.m.imports[k+"\x00"+id])
}

func (p imports) Create(_ context.Context, scope sk.DataScope, _ sk.Epochs, imp *domain.CatalogImport, _ []domain.Event) error {
	p.m.mu.Lock()
	defer p.m.mu.Unlock()
	if p.m.fail != nil {
		return p.m.fail
	}
	k, err := scopeKey(scope)
	if err != nil {
		return err
	}
	if _, exists := p.m.imports[k+"\x00"+imp.Id().String()]; exists {
		return alreadyExists("an import with that id")
	}
	if _, exists := p.m.sources[k+"\x00"+imp.SourceHash().String()]; exists {
		return alreadyExists("that source file")
	}
	stored, err := cloneImport(imp)
	if err != nil {
		return err
	}
	p.m.imports[k+"\x00"+imp.Id().String()] = stored
	p.m.sources[k+"\x00"+imp.SourceHash().String()] = imp.Id().String()
	return nil
}

func (p imports) Save(_ context.Context, scope sk.DataScope, _ sk.Epochs, imp *domain.CatalogImport, expected uint64, _ []domain.Event) error {
	p.m.mu.Lock()
	defer p.m.mu.Unlock()
	if p.m.fail != nil {
		return p.m.fail
	}
	k, err := scopeKey(scope)
	if err != nil {
		return err
	}
	stored, ok := p.m.imports[k+"\x00"+imp.Id().String()]
	if !ok {
		return notFound("import with that id")
	}
	if stored.Version() != expected {
		return conflict("import")
	}
	next, err := cloneImport(imp)
	if err != nil {
		return err
	}
	p.m.imports[k+"\x00"+imp.Id().String()] = next
	return nil
}

func (p imports) List(_ context.Context, scope sk.DataScope, page application.PageRequest) (application.ImportPage, error) {
	p.m.mu.Lock()
	defer p.m.mu.Unlock()
	if p.m.fail != nil {
		return application.ImportPage{}, p.m.fail
	}
	k, err := scopeKey(scope)
	if err != nil {
		return application.ImportPage{}, err
	}
	active := ""
	if c, ok := p.m.catalogs[k]; ok {
		active = c.Active().String()
	}
	// The same sort key the outbound store uses, so the cursor a client sees
	// here is the shape it will see there.
	var keys []string
	for key := range p.m.imports {
		if strings.HasPrefix(key, k+"\x00") {
			if sortKey := "IMPORT#" + strings.TrimPrefix(key, k+"\x00"); sortKey > page.Cursor {
				keys = append(keys, sortKey)
			}
		}
	}
	sort.Strings(keys)
	out := application.ImportPage{}
	for _, sortKey := range keys {
		if len(out.Items) == page.Limit {
			out.NextCursor = keys[len(out.Items)-1]
			break
		}
		out.Items = append(out.Items, summaryOf(p.m.imports[k+"\x00"+strings.TrimPrefix(sortKey, "IMPORT#")], active))
	}
	return out, nil
}

type catalogs struct{ m *memory }

func (p catalogs) Load(_ context.Context, scope sk.DataScope) (*domain.Catalog, error) {
	p.m.mu.Lock()
	defer p.m.mu.Unlock()
	if p.m.fail != nil {
		return nil, p.m.fail
	}
	k, err := scopeKey(scope)
	if err != nil {
		return nil, err
	}
	stored, ok := p.m.catalogs[k]
	if !ok {
		return nil, notFound("catalogue")
	}
	return cloneCatalog(stored)
}

// checkVersion treats an absent catalogue as version one, as the outbound
// store does: a tenant has exactly one and the first write creates it. The
// caller holds the lock.
func (p catalogs) checkVersion(k string, expected uint64) error {
	stored, ok := p.m.catalogs[k]
	if !ok {
		if expected != 1 {
			return conflict("catalogue")
		}
		return nil
	}
	if stored.Version() != expected {
		return conflict("catalogue")
	}
	return nil
}

func (p catalogs) SaveWithImport(_ context.Context, scope sk.DataScope, _ sk.Epochs, catalog *domain.Catalog, expectedCatalog uint64,
	imp *domain.CatalogImport, expectedImport uint64, _ []domain.Event) error {
	p.m.mu.Lock()
	defer p.m.mu.Unlock()
	if p.m.fail != nil {
		return p.m.fail
	}
	k, err := scopeKey(scope)
	if err != nil {
		return err
	}
	if err := p.checkVersion(k, expectedCatalog); err != nil {
		return err
	}
	stored, ok := p.m.imports[k+"\x00"+imp.Id().String()]
	if !ok {
		return notFound("import with that id")
	}
	if stored.Version() != expectedImport {
		return conflict("import")
	}
	nextCatalog, err := cloneCatalog(catalog)
	if err != nil {
		return err
	}
	nextImport, err := cloneImport(imp)
	if err != nil {
		return err
	}
	p.m.catalogs[k] = nextCatalog
	p.m.imports[k+"\x00"+imp.Id().String()] = nextImport
	return nil
}

func (p catalogs) Save(_ context.Context, scope sk.DataScope, _ sk.Epochs, catalog *domain.Catalog, expected uint64, _ []domain.Event) error {
	p.m.mu.Lock()
	defer p.m.mu.Unlock()
	if p.m.fail != nil {
		return p.m.fail
	}
	k, err := scopeKey(scope)
	if err != nil {
		return err
	}
	if err := p.checkVersion(k, expected); err != nil {
		return err
	}
	next, err := cloneCatalog(catalog)
	if err != nil {
		return err
	}
	p.m.catalogs[k] = next
	return nil
}

type products struct{ m *memory }

func (p products) Product(_ context.Context, scope sk.DataScope, active domain.ImportId, id domain.ProductId) (domain.CatalogProduct, error) {
	p.m.mu.Lock()
	defer p.m.mu.Unlock()
	if p.m.fail != nil {
		return domain.CatalogProduct{}, p.m.fail
	}
	k, err := scopeKey(scope)
	if err != nil {
		return domain.CatalogProduct{}, err
	}
	imp, ok := p.m.imports[k+"\x00"+active.String()]
	if !ok {
		return domain.CatalogProduct{}, notFound("live version")
	}
	for _, product := range imp.Products() {
		if product.Id() == id {
			return product, nil
		}
	}
	return domain.CatalogProduct{}, notFound("product in the live version")
}

func (p products) Products(_ context.Context, scope sk.DataScope, active domain.ImportId, page application.PageRequest) (application.ProductPage, error) {
	p.m.mu.Lock()
	defer p.m.mu.Unlock()
	if p.m.fail != nil {
		return application.ProductPage{}, p.m.fail
	}
	k, err := scopeKey(scope)
	if err != nil {
		return application.ProductPage{}, err
	}
	imp, ok := p.m.imports[k+"\x00"+active.String()]
	if !ok {
		return application.ProductPage{}, notFound("live version")
	}
	type keyed struct {
		key     string
		product domain.CatalogProduct
	}
	prefix := "IMPORT#" + active.String() + "#PRODUCT#"
	var rows []keyed
	for _, product := range imp.Products() {
		if key := prefix + product.Id().String(); key > page.Cursor {
			rows = append(rows, keyed{key: key, product: product})
		}
	}
	sort.Slice(rows, func(a, b int) bool { return rows[a].key < rows[b].key })
	out := application.ProductPage{}
	for _, row := range rows {
		if len(out.Items) == page.Limit {
			out.NextCursor = rows[len(out.Items)-1].key
			break
		}
		pr := row.product
		out.Items = append(out.Items, application.ProductSummary{
			ProductId: pr.Id().String(), Sku: pr.Sku().String(), Name: pr.Name().String(),
			Vendor: pr.Vendor().String(), Category: pr.Category().String(), Warehouse: pr.Warehouse().String(),
			UnitCount: pr.UnitCount(), StatedBy: pr.ImportId().String(),
		})
	}
	return out, nil
}

// seedCatalog stores a catalogue as storage would read it back, bypassing the
// use case. It exists for the one state no sequence of requests reaches
// quickly: a catalogue at MaxActivations.
func (m *memory) seedCatalog(t *testing.T, catalog *domain.Catalog) {
	t.Helper()
	k, err := scopeKey(catalog.Scope())
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.catalogs[k] = catalog
}

func (m *memory) importCount(scope sk.DataScope) int {
	k, _ := scopeKey(scope)
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for key := range m.imports {
		if strings.HasPrefix(key, k+"\x00") {
			n++
		}
	}
	return n
}

// importView reports an import's state and version as stored.
func (m *memory) importView(scope sk.DataScope, id string) (state string, version uint64, ok bool) {
	k, _ := scopeKey(scope)
	m.mu.Lock()
	defer m.mu.Unlock()
	imp, found := m.imports[k+"\x00"+id]
	if !found {
		return "", 0, false
	}
	return imp.State().String(), imp.Version(), true
}

// catalogView reports a catalogue's active version and version as stored.
func (m *memory) catalogView(scope sk.DataScope) (active string, version uint64, ok bool) {
	k, _ := scopeKey(scope)
	m.mu.Lock()
	defer m.mu.Unlock()
	c, found := m.catalogs[k]
	if !found {
		return "", 0, false
	}
	return c.Active().String(), c.Version(), true
}

// --- transport stubs -----------------------------------------------------------

// stubPrincipals stands in for the token verifier. It returns whatever the test
// configured, so the handler's own checks are what is under test.
type stubPrincipals struct {
	principal sk.Principal
	err       error
}

func (s *stubPrincipals) Principal(*http.Request) (sk.Principal, error) {
	return s.principal, s.err
}

// stubAdmission stands in for Tenant Management. It answers per subject, not per
// path: the path is a question, the decision is the answer.
type stubAdmission struct {
	bySubject map[string]sk.AdmissionDecision
	err       error
	asked     []string
}

func (s *stubAdmission) Admit(_ *http.Request, p sk.Principal, requestedTenant string) (sk.AdmissionDecision, error) {
	s.asked = append(s.asked, requestedTenant)
	if s.err != nil {
		return sk.AdmissionDecision{}, s.err
	}
	decision, ok := s.bySubject[p.Subject]
	if !ok {
		return sk.AdmissionDecision{}, errors.New("no admission for this subject")
	}
	return decision, nil
}

// admissionWith is the fixture's admission carrying exactly these grants, so a
// test can prove that a capability the membership lacks is refused and that
// the only difference from the happy path is the grant.
func admissionWith(t *testing.T, f tenanttest.Fixture, grants ...sk.Grant) sk.AdmissionDecision {
	t.Helper()
	set, err := sk.NewGrantSet(grants...)
	if err != nil {
		t.Fatalf("grant set: %v", err)
	}
	d := f.Admission
	d.TenantGrants = set
	return d
}

// --- rig -----------------------------------------------------------------------

type rig struct {
	t          *testing.T
	mux        http.Handler
	principals *stubPrincipals
	admission  *stubAdmission
	clock      *sk.FixedClock
	pair       tenanttest.Pair
	store      *memory
}

func newRig(t *testing.T) *rig {
	t.Helper()
	return newRigLogging(t, io.Discard)
}

// newRigLogging is newRig with the handler's JSON log written to logs.
func newRigLogging(t *testing.T, logs io.Writer) *rig {
	t.Helper()
	p := tenanttest.Paired(t)
	store := newMemory()
	// Sequential identifiers rather than the pair's counting seed: the counting
	// generator's suffix scheme can repeat a body for two different counts, and
	// one test below mints more than a hundred imports.
	svc, err := application.NewService(imports{store}, catalogs{store}, products{store}, p.Clock, sk.NewSequentialIdGenerator())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	principals := &stubPrincipals{principal: p.A.Principal}
	admission := &stubAdmission{bySubject: map[string]sk.AdmissionDecision{
		p.A.Principal.Subject: p.A.Admission,
		p.B.Principal.Subject: p.B.Admission,
	}}
	handler, err := inbound.NewHandler(svc, principals, admission, p.Clock, inbound.Options{
		MaxStaleness: tenanttest.AdmissionStaleness,
		Logger:       slog.New(slog.NewJSONHandler(logs, nil)),
	})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	return &rig{t: t, mux: handler.Routes(), principals: principals, admission: admission, clock: p.Clock, pair: p, store: store}
}

// do serves one request through the mux in process: no listener, no port and
// nothing to clean up. A json.RawMessage body is sent as given, so a test can
// send what no encoder would produce.
func (r *rig) do(method, path string, body any, headers ...[2]string) (*http.Response, []byte) {
	r.t.Helper()
	var reader io.Reader
	switch b := body.(type) {
	case nil:
	case json.RawMessage:
		reader = bytes.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			r.t.Fatalf("marshal: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	for _, h := range headers {
		req.Header.Set(h[0], h[1])
	}
	rec := httptest.NewRecorder()
	r.mux.ServeHTTP(rec, req)
	resp := rec.Result()
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		r.t.Fatalf("read body: %v", err)
	}
	return resp, raw
}

// expect serves a request that must succeed with the given status and returns
// the decoded body.
func (r *rig) expect(method, path string, body any, status int) map[string]any {
	r.t.Helper()
	resp, raw := r.do(method, path, body)
	if resp.StatusCode != status {
		r.t.Fatalf("%s %s: status %d, want %d (%s)", method, path, resp.StatusCode, status, raw)
	}
	var out map[string]any
	mustJSON(r.t, raw, &out)
	return out
}

func catalogPath(tenant string) string    { return "/v1/tenants/" + tenant + "/catalog" }
func importsPath(tenant string) string    { return catalogPath(tenant) + "/imports" }
func importPath(tenant, id string) string { return importsPath(tenant) + "/" + id }
func productsPath(tenant string) string   { return catalogPath(tenant) + "/products" }
func migrationsPath(tenant string) string { return catalogPath(tenant) + "/migrations" }
func rollbacksPath(tenant string) string  { return catalogPath(tenant) + "/rollbacks" }
func digestOf(seed string) string         { return sk.ContentHashOf([]byte(seed)).String() }

func num(out map[string]any, key string) int {
	v, _ := out[key].(float64)
	return int(v)
}

// sourceHashFor computes the digest a caller declares for a file whose chunks
// have these digests, by the rule the domain states.
func sourceHashFor(t *testing.T, digests ...string) string {
	t.Helper()
	chunks := make([]domain.ChunkDigest, 0, len(digests))
	for i, raw := range digests {
		h, err := sk.ParseContentHash(raw)
		if err != nil {
			t.Fatalf("digest %d: %v", i+1, err)
		}
		chunks = append(chunks, domain.ChunkDigest{Number: uint32(i + 1), Digest: h})
	}
	return domain.SourceDigestOf(chunks).String()
}

func product(sku, name, category string) map[string]any {
	return map[string]any{"sku": sku, "name": name, "vendor": "Vendor Co", "category": category, "warehouse": "WH-1", "unitCount": 3}
}

func importBody(source string, chunkCount int) map[string]any {
	return map[string]any{"vendor": "Vendor Co", "sourceHash": source, "chunkCount": chunkCount}
}

func (r *rig) requestImport(tenant, source string, chunkCount int) map[string]any {
	r.t.Helper()
	return r.expect(http.MethodPost, importsPath(tenant), importBody(source, chunkCount), http.StatusAccepted)
}

func (r *rig) readChunk(tenant, importId string, version, chunk int, hash string, products []map[string]any) map[string]any {
	r.t.Helper()
	return r.expect(http.MethodPost, importPath(tenant, importId)+"/chunks",
		map[string]any{"expectedVersion": version, "chunk": chunk, "chunkHash": hash, "products": products}, http.StatusOK)
}

func (r *rig) validate(tenant, importId string, version int) map[string]any {
	r.t.Helper()
	return r.expect(http.MethodPost, importPath(tenant, importId)+"/validation", map[string]any{"expectedVersion": version}, http.StatusOK)
}

func (r *rig) activate(tenant, importId string, version int) map[string]any {
	r.t.Helper()
	return r.expect(http.MethodPost, importPath(tenant, importId)+"/activation", map[string]any{"expectedVersion": version}, http.StatusOK)
}

// stageValidated loads a one-chunk file whose bytes are named by seed and
// leaves it validated but not live. It returns the import id and its version.
func (r *rig) stageValidated(tenant, seed string, products ...map[string]any) (string, int) {
	r.t.Helper()
	hash := digestOf(seed)
	created := r.requestImport(tenant, sourceHashFor(r.t, hash), 1)
	id := created["importId"].(string)
	read := r.readChunk(tenant, id, 1, 1, hash, products)
	validated := r.validate(tenant, id, num(read, "version"))
	return id, num(validated, "version")
}

// goLive loads a one-chunk file and activates it; it returns the import id.
func (r *rig) goLive(tenant, seed string, products ...map[string]any) string {
	r.t.Helper()
	id, version := r.stageValidated(tenant, seed, products...)
	r.activate(tenant, id, version)
	return id
}

func (r *rig) firstProductId(tenant string) string {
	r.t.Helper()
	page := r.expect(http.MethodGet, productsPath(tenant)+"?limit=1", nil, http.StatusOK)
	items := page["items"].([]any)
	if len(items) == 0 {
		r.t.Fatal("the live version lists no product")
	}
	return items[0].(map[string]any)["productId"].(string)
}

// rollbackPhrase previews a rollback and returns the phrase confirming it.
func (r *rig) rollbackPhrase(tenant, to string) string {
	r.t.Helper()
	out := r.expect(http.MethodPost, rollbacksPath(tenant), map[string]any{"reason": "probe", "to": to, "confirmation": ""}, http.StatusOK)
	return out["preview"].(map[string]any)["confirmation"].(string)
}

// migrationPhrase previews a reclassification and returns the phrase.
func (r *rig) migrationPhrase(tenant, from, to string) string {
	r.t.Helper()
	out := r.expect(http.MethodPost, migrationsPath(tenant), map[string]any{"reason": "probe", "from": from, "to": to, "confirmation": ""}, http.StatusOK)
	return out["preview"].(map[string]any)["confirmation"].(string)
}

func mustJSON(t *testing.T, raw []byte, into any) {
	t.Helper()
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatalf("unmarshal %s: %v", raw, err)
	}
}

func problemCode(t *testing.T, raw []byte) string {
	t.Helper()
	var p struct {
		Code string `json:"code"`
	}
	mustJSON(t, raw, &p)
	return p.Code
}

// --- transport behaviour --------------------------------------------------------

func TestRequestImportAnswers202WithTheImportResult(t *testing.T) {
	r := newRig(t)
	out := r.requestImport(tenanttest.TenantARaw, sourceHashFor(t, digestOf("file-1")), 3)

	if !strings.HasPrefix(out["importId"].(string), "imp_") {
		t.Errorf("importId = %v", out["importId"])
	}
	if out["vendor"] != "Vendor Co" || out["state"] != "RECEIVED" || num(out, "chunkCount") != 3 ||
		num(out, "chunksRead") != 0 || num(out, "productCount") != 0 || num(out, "version") != 1 || out["live"] != false {
		t.Fatalf("result = %v", out)
	}
	if _, present := out["reason"]; !present {
		t.Error("the import result omits the reason field; the contract always carries it")
	}
	// The path tenant reached admission as the question that was asked.
	if len(r.admission.asked) != 1 || r.admission.asked[0] != tenanttest.TenantARaw {
		t.Errorf("admission was asked about %v", r.admission.asked)
	}
}

func TestRequestImportIsIdempotentOnTheDeclaredDigest(t *testing.T) {
	r := newRig(t)
	source := sourceHashFor(t, digestOf("file-1"))
	first := r.requestImport(tenanttest.TenantARaw, source, 1)
	second := r.requestImport(tenanttest.TenantARaw, source, 1)
	if first["importId"] != second["importId"] {
		t.Fatalf("the same file was offered twice and became two imports: %v and %v", first["importId"], second["importId"])
	}
	if n := r.store.importCount(r.pair.A.Scope); n != 1 {
		t.Errorf("stored imports = %d, want 1", n)
	}
}

func TestImportLifecycleOverHttp(t *testing.T) {
	r := newRig(t)
	tenant := tenanttest.TenantARaw
	hashes := []string{digestOf("part-1"), digestOf("part-2")}
	created := r.requestImport(tenant, sourceHashFor(t, hashes...), 2)
	id := created["importId"].(string)

	read := r.readChunk(tenant, id, 1, 1, hashes[0], []map[string]any{product("EV-1", "Charger one", "chargers")})
	if read["state"] != "VALIDATING" || num(read, "chunksRead") != 1 || num(read, "productCount") != 1 || num(read, "version") != 2 {
		t.Fatalf("after chunk 1: %v", read)
	}

	// A validate before the last chunk is refused: a partial file is not a catalogue.
	resp, raw := r.do(http.MethodPost, importPath(tenant, id)+"/validation", map[string]any{"expectedVersion": 2})
	if resp.StatusCode != http.StatusUnprocessableEntity || problemCode(t, raw) != "validation_incomplete" {
		t.Fatalf("early validate: %d %s", resp.StatusCode, raw)
	}

	read = r.readChunk(tenant, id, 2, 2, hashes[1], []map[string]any{product("EV-2", "Charger two", "chargers")})
	validated := r.validate(tenant, id, num(read, "version"))
	if validated["state"] != "VALIDATED" || num(validated, "productCount") != 2 || num(validated, "chunksRead") != 2 {
		t.Fatalf("validated: %v", validated)
	}

	// Nothing is visible before activation: a validated import is not a catalogue anyone can read.
	resp, raw = r.do(http.MethodGet, productsPath(tenant), nil)
	if resp.StatusCode != http.StatusNotFound || problemCode(t, raw) != "product_not_found" {
		t.Fatalf("products before activation: %d %s", resp.StatusCode, raw)
	}

	state := r.activate(tenant, id, num(validated, "version"))
	if state["activeImportId"] != id || num(state, "activations") != 1 || num(state, "version") != 2 {
		t.Fatalf("activation: %v", state)
	}
	if got := r.expect(http.MethodGet, catalogPath(tenant), nil, http.StatusOK); got["activeImportId"] != id {
		t.Fatalf("catalogue state: %v", got)
	}

	page := r.expect(http.MethodGet, importsPath(tenant), nil, http.StatusOK)
	items := page["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("imports = %v", items)
	}
	if item := items[0].(map[string]any); item["importId"] != id || item["state"] != "ACTIVATED" || item["live"] != true {
		t.Fatalf("listed import: %v", item)
	}

	list := r.expect(http.MethodGet, productsPath(tenant)+"?limit=10", nil, http.StatusOK)
	listed := list["items"].([]any)
	if len(listed) != 2 {
		t.Fatalf("products = %v", listed)
	}
	first := listed[0].(map[string]any)
	one := r.expect(http.MethodGet, productsPath(tenant)+"/"+first["productId"].(string), nil, http.StatusOK)
	if one["statedBy"] != id || one["sku"] != first["sku"] || one["name"] != first["name"] || one["vendor"] != "Vendor Co" ||
		one["category"] != "chargers" || one["warehouse"] != "WH-1" || num(one, "unitCount") != 3 {
		t.Fatalf("product = %v", one)
	}
}

func TestFailChunkRecordsWhyAnImportNeverValidates(t *testing.T) {
	r := newRig(t)
	tenant := tenanttest.TenantARaw
	hashes := []string{digestOf("part-1"), digestOf("part-2")}
	created := r.requestImport(tenant, sourceHashFor(t, hashes...), 2)
	id := created["importId"].(string)

	failed := r.expect(http.MethodPost, importPath(tenant, id)+"/chunk-failures",
		map[string]any{"expectedVersion": 1, "chunk": 2, "problem": "row 14 is not UTF-8"}, http.StatusOK)
	if failed["state"] != "VALIDATING" || num(failed, "chunksRead") != 1 || num(failed, "version") != 2 {
		t.Fatalf("after the failure: %v", failed)
	}
	read := r.readChunk(tenant, id, 2, 1, hashes[0], []map[string]any{product("EV-1", "Charger one", "chargers")})

	resp, raw := r.do(http.MethodPost, importPath(tenant, id)+"/validation", map[string]any{"expectedVersion": num(read, "version")})
	if resp.StatusCode != http.StatusUnprocessableEntity || problemCode(t, raw) != "validation_incomplete" {
		t.Fatalf("validate with a failed chunk: %d %s", resp.StatusCode, raw)
	}
	rejected := r.expect(http.MethodPost, importPath(tenant, id)+"/rejection",
		map[string]any{"expectedVersion": num(read, "version"), "reason": "chunk 2 could not be read"}, http.StatusOK)
	if rejected["state"] != "REJECTED" || rejected["reason"] != "chunk 2 could not be read" {
		t.Fatalf("rejected: %v", rejected)
	}
}

func TestCatalogStateIsNeverAbsent(t *testing.T) {
	r := newRig(t)
	out := r.expect(http.MethodGet, catalogPath(tenanttest.TenantARaw), nil, http.StatusOK)
	if out["activeImportId"] != "" || num(out, "activations") != 0 || num(out, "version") != 1 {
		t.Fatalf("a fresh catalogue reads as %v", out)
	}
	if _, _, stored := r.store.catalogView(r.pair.A.Scope); stored {
		t.Error("reading the state wrote a catalogue row")
	}
}

func TestImportsListPagesInSortKeyOrderAndClampsTheLimit(t *testing.T) {
	r := newRig(t)
	tenant := tenanttest.TenantARaw
	for i := range application.MaxPageLimit + 1 {
		r.requestImport(tenant, sourceHashFor(t, digestOf(fmt.Sprintf("file-%d", i))), 1)
	}

	// A limit above the maximum is clamped, and the page says where to resume.
	page := r.expect(http.MethodGet, importsPath(tenant)+"?limit=1000", nil, http.StatusOK)
	items := page["items"].([]any)
	if len(items) != application.MaxPageLimit {
		t.Fatalf("limit=1000 returned %d items, want the clamp %d", len(items), application.MaxPageLimit)
	}
	cursor, _ := page["nextCursor"].(string)
	if cursor == "" {
		t.Fatal("a full page carries no nextCursor")
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.(map[string]any)["importId"].(string))
	}
	if !sort.StringsAreSorted(ids) {
		t.Error("the page is not in sort-key order")
	}

	rest := r.expect(http.MethodGet, importsPath(tenant)+"?limit=1000&cursor="+url.QueryEscape(cursor), nil, http.StatusOK)
	if left := rest["items"].([]any); len(left) != 1 || left[0].(map[string]any)["importId"].(string) <= ids[len(ids)-1] {
		t.Fatalf("resuming from the cursor returned %v", left)
	}
	if _, more := rest["nextCursor"]; more {
		t.Error("the last page carries a nextCursor")
	}

	// No limit is the default, not everything.
	if def := r.expect(http.MethodGet, importsPath(tenant), nil, http.StatusOK); len(def["items"].([]any)) != application.DefaultPageLimit {
		t.Errorf("no limit returned %d items, want %d", len(def["items"].([]any)), application.DefaultPageLimit)
	}
}

func TestProductsListPagesTheLiveVersionOnly(t *testing.T) {
	r := newRig(t)
	tenant := tenanttest.TenantARaw
	live := r.goLive(tenant, "v1", product("A-1", "One", "c"), product("A-2", "Two", "c"), product("A-3", "Three", "c"))
	// A later import that is validated but not activated changes nothing a reader sees.
	r.stageValidated(tenant, "v2", product("B-1", "Other", "c"))

	page := r.expect(http.MethodGet, productsPath(tenant)+"?limit=2", nil, http.StatusOK)
	items := page["items"].([]any)
	cursor, _ := page["nextCursor"].(string)
	if len(items) != 2 || cursor == "" {
		t.Fatalf("first page: %v", page)
	}
	seen := map[string]bool{}
	for _, item := range items {
		p := item.(map[string]any)
		if p["statedBy"] != live {
			t.Errorf("a product from a version that is not live was listed: %v", p)
		}
		seen[p["productId"].(string)] = true
	}
	rest := r.expect(http.MethodGet, productsPath(tenant)+"?limit=2&cursor="+url.QueryEscape(cursor), nil, http.StatusOK)
	left := rest["items"].([]any)
	if len(left) != 1 || seen[left[0].(map[string]any)["productId"].(string)] {
		t.Fatalf("second page: %v", rest)
	}
	if _, more := rest["nextCursor"]; more {
		t.Error("the last page carries a nextCursor")
	}
}

func TestMigrationPreviewsThenCreatesAValidatedImport(t *testing.T) {
	r := newRig(t)
	tenant := tenanttest.TenantARaw
	live := r.goLive(tenant, "v1", product("A-1", "One", "chargers"), product("A-2", "Two", "chargers"), product("A-3", "Three", "cables"))

	body := map[string]any{"reason": "the vendor renamed the category", "from": "chargers", "to": "wallboxes", "confirmation": ""}
	previewed := r.expect(http.MethodPost, migrationsPath(tenant), body, http.StatusOK)
	preview := previewed["preview"].(map[string]any)
	phrase, _ := preview["confirmation"].(string)
	if preview["action"] != "reclassify" || num(preview, "affectedCount") != 2 || !strings.HasPrefix(phrase, "reclassify-") || preview["digest"] == "" || preview["summary"] == "" {
		t.Fatalf("preview = %v", preview)
	}
	if imp := previewed["import"].(map[string]any); imp["importId"] != live || imp["live"] != true {
		t.Fatalf("a preview describes the live version; got %v", imp)
	}
	if n := r.store.importCount(r.pair.A.Scope); n != 1 {
		t.Fatalf("a preview wrote: %d imports stored", n)
	}

	body["confirmation"] = phrase
	confirmed := r.expect(http.MethodPost, migrationsPath(tenant), body, http.StatusAccepted)
	derived := confirmed["import"].(map[string]any)
	derivedId, _ := derived["importId"].(string)
	if derived["state"] != "VALIDATED" || derived["live"] != false || derivedId == live || derivedId == "" || num(derived, "productCount") != 3 {
		t.Fatalf("confirmed = %v", derived)
	}
	if confirmed["preview"].(map[string]any)["confirmation"] != phrase {
		t.Error("the confirmed response does not carry the preview it confirmed")
	}

	// The same migration again is the same import, not a second one.
	again := r.expect(http.MethodPost, migrationsPath(tenant), body, http.StatusAccepted)
	if again["import"].(map[string]any)["importId"] != derivedId {
		t.Errorf("re-running the migration minted another import: %v", again["import"])
	}
	if n := r.store.importCount(r.pair.A.Scope); n != 2 {
		t.Errorf("stored imports = %d, want the live one and the derived one", n)
	}

	// Accepted is not complete: the live version is untouched until the derived
	// import is activated, which is a second decision.
	if state := r.expect(http.MethodGet, catalogPath(tenant), nil, http.StatusOK); state["activeImportId"] != live {
		t.Fatalf("a migration changed the live version before activation: %v", state)
	}
	r.activate(tenant, derivedId, num(derived, "version"))
	list := r.expect(http.MethodGet, productsPath(tenant)+"?limit=10", nil, http.StatusOK)
	categories := map[string]int{}
	for _, item := range list["items"].([]any) {
		p := item.(map[string]any)
		categories[p["category"].(string)]++
		if p["statedBy"] != derivedId {
			t.Errorf("a product is still stated by %v after the derived import went live", p["statedBy"])
		}
	}
	if categories["wallboxes"] != 2 || categories["cables"] != 1 || categories["chargers"] != 0 {
		t.Errorf("categories after activation = %v", categories)
	}
}

func TestRollbackPreviewsThenReturnsToAServedVersion(t *testing.T) {
	r := newRig(t)
	tenant := tenanttest.TenantARaw
	first := r.goLive(tenant, "v1", product("A-1", "One", "c"))
	second := r.goLive(tenant, "v2", product("A-1", "One revised", "c"))

	body := map[string]any{"reason": "the second file was wrong", "to": first, "confirmation": ""}
	previewed := r.expect(http.MethodPost, rollbacksPath(tenant), body, http.StatusOK)
	preview := previewed["preview"].(map[string]any)
	phrase, _ := preview["confirmation"].(string)
	if preview["action"] != "rollback" || num(preview, "affectedCount") != 1 || !strings.HasPrefix(phrase, "rollback-") {
		t.Fatalf("preview = %v", preview)
	}
	if c := previewed["catalog"].(map[string]any); c["activeImportId"] != second {
		t.Fatalf("a preview changed the catalogue: %v", c)
	}

	body["confirmation"] = phrase
	done := r.expect(http.MethodPost, rollbacksPath(tenant), body, http.StatusOK)
	c := done["catalog"].(map[string]any)
	if c["activeImportId"] != first || num(c, "activations") != 3 {
		t.Fatalf("after rollback: %v", c)
	}
	one := r.expect(http.MethodGet, productsPath(tenant)+"/"+r.firstProductId(tenant), nil, http.StatusOK)
	if one["name"] != "One" || one["statedBy"] != first {
		t.Fatalf("readers see %v after the rollback", one)
	}

	// The phrase was minted for one move. Once the catalogue has moved on it
	// confirms nothing, so a replayed request is refused rather than re-applied.
	resp, raw := r.do(http.MethodPost, rollbacksPath(tenant), body)
	if resp.StatusCode != http.StatusUnprocessableEntity || problemCode(t, raw) != "confirmation_required" {
		t.Fatalf("replayed confirmation: %d %s", resp.StatusCode, raw)
	}
}

func TestContractsAreClosedAndBodiesAreBounded(t *testing.T) {
	r := newRig(t)
	path := importsPath(tenanttest.TenantARaw)
	source := sourceHashFor(t, digestOf("file-1"))
	cases := []struct {
		name       string
		body       json.RawMessage
		wantStatus int
	}{
		{"unknown field", json.RawMessage(`{"vendor":"v","sourceHash":"` + source + `","chunkCount":1,"tenantId":"` + tenanttest.TenantBRaw + `"}`), http.StatusBadRequest},
		{"second document", json.RawMessage(`{"vendor":"v","sourceHash":"` + source + `","chunkCount":1}{}`), http.StatusBadRequest},
		{"malformed", json.RawMessage(`{"vendor":`), http.StatusBadRequest},
		{"wrong type", json.RawMessage(`{"vendor":"v","sourceHash":"` + source + `","chunkCount":"one"}`), http.StatusBadRequest},
		{"empty body", json.RawMessage(``), http.StatusBadRequest},
		{"oversized", json.RawMessage(`{"vendor":"` + strings.Repeat("a", int(inbound.DefaultMaxBodyBytes)+1) + `"}`), http.StatusRequestEntityTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, raw := r.do(http.MethodPost, path, tc.body)
			if resp.StatusCode != tc.wantStatus {
				t.Fatalf("status %d, want %d (%s)", resp.StatusCode, tc.wantStatus, raw)
			}
			if code := problemCode(t, raw); code != "invalid_request_body" {
				t.Errorf("code = %q, want invalid_request_body", code)
			}
		})
	}
	if n := r.store.importCount(r.pair.A.Scope); n != 0 {
		t.Errorf("a refused body was stored: %d imports", n)
	}
}

// Every code in the refusal set is reachable over the wire, at the status the
// contract names. The order of the checks in statusFor is what several of these
// prove: a domain refusal the application wraps as a version conflict or a
// generic refusal keeps its own code.
func TestEveryRefusalCodeIsReachableAndStable(t *testing.T) {
	const tenant = tenanttest.TenantARaw
	type request struct {
		method string
		path   string
		body   any
	}
	unknownImport := importPath(tenant, "imp_0000000000000000000099")
	cases := []struct {
		name       string
		arrange    func(t *testing.T, r *rig) request
		wantStatus int
		wantCode   string
	}{
		{"unauthenticated: no verified principal", func(t *testing.T, r *rig) request {
			r.principals.err = errors.New("token verification failed")
			return request{http.MethodGet, catalogPath(tenant), nil}
		}, http.StatusUnauthorized, "unauthenticated"},
		{"not_admitted: admission denied", func(t *testing.T, r *rig) request {
			r.admission.err = errors.New("not a member")
			return request{http.MethodGet, catalogPath(tenant), nil}
		}, http.StatusForbidden, "not_admitted"},
		{"not_admitted: a read grant on an admin route", func(t *testing.T, r *rig) request {
			r.admission.bySubject[r.pair.A.Principal.Subject] = admissionWith(t, r.pair.A, application.GrantRead)
			return request{http.MethodPost, importsPath(tenant), importBody(sourceHashFor(t, digestOf("f")), 1)}
		}, http.StatusForbidden, "not_admitted"},
		{"not_admitted: an admin grant on a read route", func(t *testing.T, r *rig) request {
			r.admission.bySubject[r.pair.A.Principal.Subject] = admissionWith(t, r.pair.A, application.GrantAdmin)
			return request{http.MethodGet, catalogPath(tenant), nil}
		}, http.StatusForbidden, "not_admitted"},
		{"import_not_found: an import nobody requested", func(t *testing.T, r *rig) request {
			return request{http.MethodPost, unknownImport + "/validation", map[string]any{"expectedVersion": 0}}
		}, http.StatusNotFound, "import_not_found"},
		{"product_not_found: a catalogue with no live version", func(t *testing.T, r *rig) request {
			return request{http.MethodGet, productsPath(tenant), nil}
		}, http.StatusNotFound, "product_not_found"},
		{"product_not_found: a product absent from the live version", func(t *testing.T, r *rig) request {
			r.goLive(tenant, "v1", product("A-1", "One", "c"))
			return request{http.MethodGet, productsPath(tenant) + "/prd_0000000000000000000000", nil}
		}, http.StatusNotFound, "product_not_found"},
		{"invalid_request: an import id outside the grammar", func(t *testing.T, r *rig) request {
			return request{http.MethodPost, importPath(tenant, "not-an-id") + "/validation", map[string]any{"expectedVersion": 0}}
		}, http.StatusBadRequest, "invalid_request"},
		{"invalid_request: a source hash outside the grammar", func(t *testing.T, r *rig) request {
			return request{http.MethodPost, importsPath(tenant), importBody("deadbeef", 1)}
		}, http.StatusBadRequest, "invalid_request"},
		{"invalid_request: a product id outside the grammar", func(t *testing.T, r *rig) request {
			return request{http.MethodGet, productsPath(tenant) + "/deadbeef", nil}
		}, http.StatusBadRequest, "invalid_request"},
		{"invalid_request: a migration within one category", func(t *testing.T, r *rig) request {
			r.goLive(tenant, "v1", product("A-1", "One", "c"))
			return request{http.MethodPost, migrationsPath(tenant), map[string]any{"reason": "r", "from": "c", "to": "c", "confirmation": ""}}
		}, http.StatusBadRequest, "invalid_request"},
		{"invalid_request: a rollback without a reason", func(t *testing.T, r *rig) request {
			return request{http.MethodPost, rollbacksPath(tenant), map[string]any{"reason": "", "to": "imp_0000000000000000000001", "confirmation": ""}}
		}, http.StatusBadRequest, "invalid_request"},
		{"invalid_request: a rollback target outside the grammar", func(t *testing.T, r *rig) request {
			return request{http.MethodPost, rollbacksPath(tenant), map[string]any{"reason": "r", "to": "nope", "confirmation": ""}}
		}, http.StatusBadRequest, "invalid_request"},
		{"confirmation_required: a rollback with the wrong phrase", func(t *testing.T, r *rig) request {
			first := r.goLive(tenant, "v1", product("A-1", "One", "c"))
			r.goLive(tenant, "v2", product("A-1", "Two", "c"))
			return request{http.MethodPost, rollbacksPath(tenant), map[string]any{"reason": "r", "to": first, "confirmation": "rollback-000000000000"}}
		}, http.StatusUnprocessableEntity, "confirmation_required"},
		{"confirmation_required: a migration with the wrong phrase", func(t *testing.T, r *rig) request {
			r.goLive(tenant, "v1", product("A-1", "One", "c"))
			return request{http.MethodPost, migrationsPath(tenant), map[string]any{"reason": "r", "from": "c", "to": "d", "confirmation": "reclassify-000000000000"}}
		}, http.StatusUnprocessableEntity, "confirmation_required"},
		{"illegal_transition: validate before any chunk was read", func(t *testing.T, r *rig) request {
			created := r.requestImport(tenant, sourceHashFor(t, digestOf("f")), 1)
			return request{http.MethodPost, importPath(tenant, created["importId"].(string)) + "/validation", map[string]any{"expectedVersion": 1}}
		}, http.StatusConflict, "illegal_transition"},
		{"illegal_transition: activate the live import again", func(t *testing.T, r *rig) request {
			live := r.goLive(tenant, "v1", product("A-1", "One", "c"))
			return request{http.MethodPost, importPath(tenant, live) + "/activation", map[string]any{"expectedVersion": 0}}
		}, http.StatusConflict, "illegal_transition"},
		{"illegal_transition: reject a rejected import", func(t *testing.T, r *rig) request {
			created := r.requestImport(tenant, sourceHashFor(t, digestOf("f")), 1)
			path := importPath(tenant, created["importId"].(string)) + "/rejection"
			r.expect(http.MethodPost, path, map[string]any{"expectedVersion": 1, "reason": "a bad file"}, http.StatusOK)
			return request{http.MethodPost, path, map[string]any{"expectedVersion": 0, "reason": "again"}}
		}, http.StatusConflict, "illegal_transition"},
		{"illegal_transition: roll back to the live version", func(t *testing.T, r *rig) request {
			live := r.goLive(tenant, "v1", product("A-1", "One", "c"))
			return request{http.MethodPost, rollbacksPath(tenant), map[string]any{"reason": "r", "to": live, "confirmation": r.rollbackPhrase(tenant, live)}}
		}, http.StatusConflict, "illegal_transition"},
		{"duplicate_chunk: the same chunk twice", func(t *testing.T, r *rig) request {
			hashes := []string{digestOf("p1"), digestOf("p2")}
			created := r.requestImport(tenant, sourceHashFor(t, hashes...), 2)
			id := created["importId"].(string)
			r.readChunk(tenant, id, 1, 1, hashes[0], []map[string]any{product("A-1", "One", "c")})
			return request{http.MethodPost, importPath(tenant, id) + "/chunks", map[string]any{"expectedVersion": 0, "chunk": 1, "chunkHash": hashes[0], "products": []map[string]any{}}}
		}, http.StatusConflict, "duplicate_chunk"},
		{"immutable_version: a catalogue at its activation bound", func(t *testing.T, r *rig) request {
			id, version := r.stageValidated(tenant, "candidate", product("A-1", "One", "c"))
			served, err := domain.ParseImportId("imp_0000000000000000000900")
			if err != nil {
				t.Fatal(err)
			}
			history := make([]domain.Activation, 0, domain.MaxActivations)
			for i := range domain.MaxActivations {
				history = append(history, domain.RehydrateActivation(served, "operator", r.pair.Now, i > 0))
			}
			catalog, err := domain.RehydrateCatalog(r.pair.A.Scope, served, history, uint64(domain.MaxActivations+1), r.pair.Now, r.pair.Now)
			if err != nil {
				t.Fatal(err)
			}
			r.store.seedCatalog(t, catalog)
			return request{http.MethodPost, importPath(tenant, id) + "/activation", map[string]any{"expectedVersion": version}}
		}, http.StatusConflict, "immutable_version"},
		{"version_conflict: a stale expected version", func(t *testing.T, r *rig) request {
			created := r.requestImport(tenant, sourceHashFor(t, digestOf("f")), 1)
			return request{http.MethodPost, importPath(tenant, created["importId"].(string)) + "/validation", map[string]any{"expectedVersion": 99}}
		}, http.StatusConflict, "version_conflict"},
		{"not_activated: a rollback on a catalogue never activated", func(t *testing.T, r *rig) request {
			const target = "imp_0000000000000000000009"
			return request{http.MethodPost, rollbacksPath(tenant), map[string]any{"reason": "r", "to": target, "confirmation": r.rollbackPhrase(tenant, target)}}
		}, http.StatusConflict, "not_activated"},
		{"not_activated: a rollback to a version never served", func(t *testing.T, r *rig) request {
			r.goLive(tenant, "v1", product("A-1", "One", "c"))
			other, _ := r.stageValidated(tenant, "v2", product("A-1", "Two", "c"))
			return request{http.MethodPost, rollbacksPath(tenant), map[string]any{"reason": "r", "to": other, "confirmation": r.rollbackPhrase(tenant, other)}}
		}, http.StatusConflict, "not_activated"},
		{"validation_incomplete: a chunk that failed", func(t *testing.T, r *rig) request {
			hashes := []string{digestOf("p1"), digestOf("p2")}
			created := r.requestImport(tenant, sourceHashFor(t, hashes...), 2)
			id := created["importId"].(string)
			r.expect(http.MethodPost, importPath(tenant, id)+"/chunk-failures", map[string]any{"expectedVersion": 1, "chunk": 2, "problem": "unreadable"}, http.StatusOK)
			r.readChunk(tenant, id, 2, 1, hashes[0], []map[string]any{product("A-1", "One", "c")})
			return request{http.MethodPost, importPath(tenant, id) + "/validation", map[string]any{"expectedVersion": 0}}
		}, http.StatusUnprocessableEntity, "validation_incomplete"},
		{"source_mismatch: chunks that do not combine to the declared digest", func(t *testing.T, r *rig) request {
			created := r.requestImport(tenant, sourceHashFor(t, digestOf("declared")), 1)
			id := created["importId"].(string)
			r.readChunk(tenant, id, 1, 1, digestOf("actual"), []map[string]any{product("A-1", "One", "c")})
			return request{http.MethodPost, importPath(tenant, id) + "/validation", map[string]any{"expectedVersion": 0}}
		}, http.StatusUnprocessableEntity, "source_mismatch"},
		{"duplicate_product: one chunk states a product twice", func(t *testing.T, r *rig) request {
			hash := digestOf("p1")
			created := r.requestImport(tenant, sourceHashFor(t, hash), 1)
			return request{http.MethodPost, importPath(tenant, created["importId"].(string)) + "/chunks", map[string]any{
				"expectedVersion": 1, "chunk": 1, "chunkHash": hash,
				"products": []map[string]any{product("EV-1", "One", "c"), product("ev-1", "One again", "c")},
			}}
		}, http.StatusUnprocessableEntity, "duplicate_product"},
		{"duplicate_product: two chunks state the same product", func(t *testing.T, r *rig) request {
			hashes := []string{digestOf("p1"), digestOf("p2")}
			created := r.requestImport(tenant, sourceHashFor(t, hashes...), 2)
			id := created["importId"].(string)
			r.readChunk(tenant, id, 1, 1, hashes[0], []map[string]any{product("EV-1", "One", "c")})
			r.readChunk(tenant, id, 2, 2, hashes[1], []map[string]any{product("EV-1", "One again", "c")})
			return request{http.MethodPost, importPath(tenant, id) + "/validation", map[string]any{"expectedVersion": 0}}
		}, http.StatusUnprocessableEntity, "duplicate_product"},
		{"chunk_out_of_range: no chunks declared", func(t *testing.T, r *rig) request {
			return request{http.MethodPost, importsPath(tenant), importBody(sourceHashFor(t, digestOf("f")), 0)}
		}, http.StatusBadRequest, "chunk_out_of_range"},
		{"chunk_out_of_range: more chunks than one import may declare", func(t *testing.T, r *rig) request {
			return request{http.MethodPost, importsPath(tenant), importBody(sourceHashFor(t, digestOf("f")), domain.MaxChunksPerImport+1)}
		}, http.StatusBadRequest, "chunk_out_of_range"},
		{"chunk_out_of_range: a chunk outside the declared count", func(t *testing.T, r *rig) request {
			hash := digestOf("p1")
			created := r.requestImport(tenant, sourceHashFor(t, hash), 1)
			return request{http.MethodPost, importPath(tenant, created["importId"].(string)) + "/chunks", map[string]any{
				"expectedVersion": 1, "chunk": 5, "chunkHash": hash, "products": []map[string]any{product("A-1", "One", "c")}}}
		}, http.StatusBadRequest, "chunk_out_of_range"},
		{"invalid_chunk: more products than one chunk may hold", func(t *testing.T, r *rig) request {
			hash := digestOf("p1")
			created := r.requestImport(tenant, sourceHashFor(t, hash), 1)
			many := make([]map[string]any, 0, domain.MaxProductsPerChunk+1)
			for i := range domain.MaxProductsPerChunk + 1 {
				many = append(many, product(fmt.Sprintf("sku-%d", i), "Item", "c"))
			}
			return request{http.MethodPost, importPath(tenant, created["importId"].(string)) + "/chunks", map[string]any{
				"expectedVersion": 1, "chunk": 1, "chunkHash": hash, "products": many}}
		}, http.StatusBadRequest, "invalid_chunk"},
		{"invalid_reason: a rejection without a reason", func(t *testing.T, r *rig) request {
			created := r.requestImport(tenant, sourceHashFor(t, digestOf("f")), 1)
			return request{http.MethodPost, importPath(tenant, created["importId"].(string)) + "/rejection", map[string]any{"expectedVersion": 1, "reason": ""}}
		}, http.StatusBadRequest, "invalid_reason"},
		{"invalid_reason: a chunk failure without a problem", func(t *testing.T, r *rig) request {
			created := r.requestImport(tenant, sourceHashFor(t, digestOf("f")), 1)
			return request{http.MethodPost, importPath(tenant, created["importId"].(string)) + "/chunk-failures", map[string]any{"expectedVersion": 1, "chunk": 1, "problem": ""}}
		}, http.StatusBadRequest, "invalid_reason"},
		{"refused: a migration with no live version", func(t *testing.T, r *rig) request {
			return request{http.MethodPost, migrationsPath(tenant), map[string]any{"reason": "r", "from": "a", "to": "b", "confirmation": ""}}
		}, http.StatusConflict, "refused"},
		{"refused: a migration that would move nothing", func(t *testing.T, r *rig) request {
			r.goLive(tenant, "v1", product("A-1", "One", "c"))
			return request{http.MethodPost, migrationsPath(tenant), map[string]any{"reason": "r", "from": "x", "to": "y", "confirmation": r.migrationPhrase(tenant, "x", "y")}}
		}, http.StatusConflict, "refused"},
		// An untyped port failure shares the code with the two operator refusals
		// above: the application wraps it as catalog_refused, and the adapter
		// cannot split them without reading the detail. The design records this
		// collapse for the context owner; this case pins what the wire does today.
		{"refused: an untyped storage failure", func(t *testing.T, r *rig) request {
			r.store.fail = errors.New("the table is unreachable")
			return request{http.MethodGet, catalogPath(tenant), nil}
		}, http.StatusConflict, "refused"},
		{"internal_error: a misconfigured port", func(t *testing.T, r *rig) request {
			r.store.fail = application.ErrMisconfigured
			return request{http.MethodGet, catalogPath(tenant), nil}
		}, http.StatusInternalServerError, "internal_error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			req := tc.arrange(t, r)
			resp, raw := r.do(req.method, req.path, req.body)
			if resp.StatusCode != tc.wantStatus {
				t.Fatalf("status %d, want %d (%s)", resp.StatusCode, tc.wantStatus, raw)
			}
			if code := problemCode(t, raw); code != tc.wantCode {
				t.Errorf("code = %q, want %q", code, tc.wantCode)
			}
		})
	}
}

// A refusal says what happened, never why: no input echoed, no storage key, no
// internal code, no digest. And it is never cached.
func TestRefusalsCarryNoInternalDetailAndAreNotCached(t *testing.T) {
	r := newRig(t)
	tenant := tenanttest.TenantARaw
	const marker = "deadbeefcafe"
	cases := []struct {
		name   string
		method string
		path   string
		body   any
	}{
		{"unknown product", http.MethodGet, productsPath(tenant) + "/prd_" + marker + "0000000000", nil},
		{"malformed hash", http.MethodPost, importsPath(tenant), importBody(marker, 1)},
		{"unknown import", http.MethodPost, importPath(tenant, "imp_"+marker+"0000000000") + "/validation", map[string]any{"expectedVersion": 0}},
		{"foreign tenant", http.MethodGet, catalogPath(tenanttest.TenantBRaw), nil},
		{"unknown field", http.MethodPost, importsPath(tenant), json.RawMessage(`{"` + marker + `":1}`)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, raw := r.do(tc.method, tc.path, tc.body)
			if resp.StatusCode < 400 {
				t.Fatalf("status %d is not a refusal (%s)", resp.StatusCode, raw)
			}
			if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store", cc)
			}
			if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
				t.Errorf("Content-Type = %q", ct)
			}
			body := string(raw)
			for _, leak := range []string{marker, tenanttest.TenantARaw, tenanttest.TenantBRaw, "TENANT#", "IMPORT#", "PRODUCT#", "catalog_", "sha256:", "\\n"} {
				if strings.Contains(body, leak) {
					t.Errorf("refusal leaks %q: %s", leak, body)
				}
			}
			var p map[string]any
			mustJSON(t, raw, &p)
			if len(p) != 2 || p["code"] == "" || p["message"] == "" {
				t.Errorf("a refusal is a code and a message, nothing else: %s", body)
			}
		})
	}
}

func TestNewHandlerRefusesAnIncompleteWiring(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newMemory()
	svc, err := application.NewService(imports{store}, catalogs{store}, products{store}, p.Clock, p.Ids)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	principals, admission, clock := &stubPrincipals{}, &stubAdmission{}, sk.NewFixedClock(p.Now)
	good := inbound.Options{MaxStaleness: time.Minute}

	cases := map[string]func() (*inbound.Handler, error){
		"no service":    func() (*inbound.Handler, error) { return inbound.NewHandler(nil, principals, admission, clock, good) },
		"no principals": func() (*inbound.Handler, error) { return inbound.NewHandler(svc, nil, admission, clock, good) },
		"no admission":  func() (*inbound.Handler, error) { return inbound.NewHandler(svc, principals, nil, clock, good) },
		"no clock":      func() (*inbound.Handler, error) { return inbound.NewHandler(svc, principals, admission, nil, good) },
		"unbounded staleness": func() (*inbound.Handler, error) {
			return inbound.NewHandler(svc, principals, admission, clock, inbound.Options{})
		},
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := build(); err == nil {
				t.Error("an incomplete wiring was accepted")
			}
		})
	}
	if _, err := inbound.NewHandler(svc, principals, admission, clock, good); err != nil {
		t.Errorf("a complete wiring was refused: %v", err)
	}
}
