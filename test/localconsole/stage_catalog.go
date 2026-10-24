package main

import (
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The Catalog stage is the Product catalog context: a vendor file is offered,
// read in declared chunks, checked whole, and made the live catalogue by a
// person. Its pages are derived from internal/catalog/domain/state.go — the
// verbs an import page offers are exactly the transitions legal from its
// state, read from the table at request time — and from the wire contract in
// internal/catalog/adapters/inbound. The Catalog aggregate itself has no
// table: its two governed commands are offered from the guards its methods
// state, and the code says so where it does.
//
// Two of the routes it mounts are harness-only (the adapter's package comment
// names them): reading and failing a chunk are the file reader's reports,
// which in the target arrive from the catalog worker, never over the API. The
// import page offers them in a panel labelled as such, so a developer can play
// the reader over the in-memory store.
//
// The saved surface design for this context was derived before the inbound
// adapter existed and says so; where it and the adapter differ the adapter
// wins, and each such place is noted below.

type catalogStage struct {
	handler *inbound.Handler
	log     *slog.Logger
}

// newCatalogStage builds the stage over the context's in-memory store, the
// way the adapter's own tests do: one Store answers all three ports. The
// console's placement is the cell the store commits in, which every fact it
// renders names as its producer (DKP-12).
func newCatalogStage(admission httpauth.AdmissionSource, clock sk.Clock, log *slog.Logger, placement string, opts ...stageOption) (*catalogStage, error) {
	cfg := newStageConfig(opts)
	cell, err := keygrammar.ParseCellId(placement)
	if err != nil {
		return nil, err
	}
	store, err := outbound.NewStore(cell)
	if err != nil {
		return nil, err
	}
	svc, err := application.NewService(store.Imports(), store.Catalogs(), store.Products(), clock, cfg.ids)
	if err != nil {
		return nil, err
	}
	handler, err := inbound.NewHandler(svc, httpauth.RequestContextPrincipals{}, admission, clock, inbound.Options{
		MaxStaleness: admissionStaleness, Logger: log,
	})
	if err != nil {
		return nil, err
	}
	return &catalogStage{handler: handler, log: log}, nil
}

func (s *catalogStage) Slug() string      { return "catalog" }
func (s *catalogStage) Name() string      { return "Catalog" }
func (s *catalogStage) Templates() string { return catalogTemplates }
func (s *catalogStage) Summary() string {
	return "Product catalog: a vendor file is offered, read in declared chunks, checked whole, and activated by a person. RECEIVED → VALIDATING → VALIDATED → ACTIVATED, with rejection from the first three; ACTIVATED and REJECTED are terminal. The catalogue points at one live version and can be rolled back to any version it has served."
}

// Mount attaches the context's real routes. Both patterns are needed: the
// catalogue itself and everything under it.
func (s *catalogStage) Mount(mux *http.ServeMux) {
	routes := s.handler.Routes()
	mux.Handle("/v1/tenants/{tenantId}/catalog", routes)
	mux.Handle("/v1/tenants/{tenantId}/catalog/", routes)
}

func (s *catalogStage) Pages(mux *http.ServeMux, c *Console) {
	mux.HandleFunc("GET /catalog", func(w http.ResponseWriter, r *http.Request) { s.state(w, r, c) })
	mux.HandleFunc("GET /catalog/imports", func(w http.ResponseWriter, r *http.Request) { s.imports(w, r, c) })
	mux.HandleFunc("POST /catalog/imports/request", func(w http.ResponseWriter, r *http.Request) { s.request(w, r, c) })
	mux.HandleFunc("GET /catalog/imports/{importId}", func(w http.ResponseWriter, r *http.Request) { s.detail(w, r, c) })
	mux.HandleFunc("POST /catalog/imports/{importId}/{action}", func(w http.ResponseWriter, r *http.Request) { s.act(w, r, c) })
	mux.HandleFunc("GET /catalog/products", func(w http.ResponseWriter, r *http.Request) { s.products(w, r, c) })
	mux.HandleFunc("GET /catalog/products/{productId}", func(w http.ResponseWriter, r *http.Request) { s.product(w, r, c) })
	mux.HandleFunc("GET /catalog/migration", func(w http.ResponseWriter, r *http.Request) { s.migrationPreview(w, r, c) })
	mux.HandleFunc("POST /catalog/migration", func(w http.ResponseWriter, r *http.Request) { s.migrationConfirm(w, r, c) })
	mux.HandleFunc("GET /catalog/rollback", func(w http.ResponseWriter, r *http.Request) { s.rollbackPreview(w, r, c) })
	mux.HandleFunc("POST /catalog/rollback", func(w http.ResponseWriter, r *http.Request) { s.rollbackConfirm(w, r, c) })
}

// RefusalCopy is the operator's words for the codes the catalogue's register
// adds to the shared set. Keyed on the code; the message is the route's.
func (s *catalogStage) RefusalCopy() map[string]string {
	return map[string]string{
		"import_not_found":      "No such import in this catalogue. An import that exists only for another tenant reads the same way.",
		"product_not_found":     "No such product in the live catalogue, or the catalogue has no live version: nothing is visible until a validated import is activated.",
		"confirmation_required": "The phrase does not confirm this change. Re-read the preview and type the phrase it names; a phrase confirms one specific change, and the catalogue may have moved on since the preview.",
		"duplicate_chunk":       "That chunk has already been accounted for in this import. Re-reading it would change what an earlier check approved.",
		"immutable_version":     "This catalogue holds as many activations as one catalogue may accumulate; it cannot activate or roll back to another version.",
		"not_activated":         "That version was never the live catalogue, so it is not frozen and not a rollback target; or nothing has been activated yet.",
		"validation_incomplete": "Not every declared chunk has been read and checked, or a chunk failed its read. A failed chunk cannot be re-read; the way forward is to reject this import.",
		"source_mismatch":       "The digest declared for this file does not match the chunks actually read: one of them is not the file that was loaded. Reject this import and offer the file again under its real digest.",
		"duplicate_product":     "The same product is stated more than once in this import. A file that says one thing twice cannot become the catalogue.",
		"chunk_out_of_range":    "The chunk number or chunk count is outside what this import declared. An import declares its chunk count up front; a chunk outside that range is a different file.",
		"invalid_chunk":         "A chunk carries the digest of the bytes it was read from and at most as many products as one chunk may hold.",
		"invalid_reason":        "This decision records why. Give a reason.",
		"refused":               "The catalogue's current state does not allow this command. For a migration that means it has no live version, or no product in the live version is in that category; otherwise the route could not record the change.",
	}
}

// --- the wire contract, as this client reads it -------------------------------

type catalogImportWire struct {
	ImportId     string `json:"importId"`
	Vendor       string `json:"vendor"`
	State        string `json:"state"`
	ChunkCount   uint32 `json:"chunkCount"`
	ChunksRead   int    `json:"chunksRead"`
	ProductCount int    `json:"productCount"`
	Reason       string `json:"reason"`
	Version      uint64 `json:"version"`
	Live         bool   `json:"live"`
}

type catalogImportListWire struct {
	Items      []catalogImportWire `json:"items"`
	NextCursor string              `json:"nextCursor,omitempty"`
}

type catalogStateWire struct {
	ActiveImportId string `json:"activeImportId"`
	Activations    int    `json:"activations"`
	Version        uint64 `json:"version"`
}

type catalogProductWire struct {
	ProductId string `json:"productId"`
	Sku       string `json:"sku"`
	Name      string `json:"name"`
	Vendor    string `json:"vendor"`
	Category  string `json:"category"`
	Warehouse string `json:"warehouse"`
	UnitCount uint32 `json:"unitCount"`
	StatedBy  string `json:"statedBy"`
}

type catalogProductListWire struct {
	Items      []catalogProductWire `json:"items"`
	NextCursor string               `json:"nextCursor,omitempty"`
}

type catalogPreviewWire struct {
	Action        string `json:"action"`
	Summary       string `json:"summary"`
	AffectedCount int    `json:"affectedCount"`
	Digest        string `json:"digest"`
	Confirmation  string `json:"confirmation"`
}

type catalogMigrationWire struct {
	Preview catalogPreviewWire `json:"preview"`
	Import  catalogImportWire  `json:"import"`
}

type catalogRollbackWire struct {
	Preview catalogPreviewWire `json:"preview"`
	Catalog catalogStateWire   `json:"catalog"`
}

// --- verbs from the table -------------------------------------------------------

// catalogVerb is one action legal from an import's state, with the state it
// leads to.
type catalogVerb struct {
	Action string
	To     string
	Label  string
}

// catalogActionTo names the command that takes an import into each state. The
// table is keyed on state pairs; the route is keyed on the command; this is
// the one-to-one between them. An import enters VALIDATING by having a chunk
// read, which is the reader's report and not an operator's decision, so that
// entry is the harness panel's rather than a verb button.
var catalogActionTo = map[domain.ImportState]string{
	domain.StateValidating: "read_chunk",
	domain.StateValidated:  "validate",
	domain.StateRejected:   "reject",
	domain.StateActivated:  "activate",
}

// catalogVerbsFor reads the transition table. It is the only place the console
// decides what to offer an import, and it decides nothing itself: a pair
// absent from domain's table is absent from the page.
func catalogVerbsFor(state string) []catalogVerb {
	from, err := domain.ParseImportState(state)
	if err != nil {
		return nil
	}
	var out []catalogVerb
	for _, to := range domain.AllImportStates() {
		if domain.CheckTransition(from, to) != nil {
			continue
		}
		action := catalogActionTo[to]
		out = append(out, catalogVerb{Action: action, To: string(to), Label: catalogVerbLabels[action]})
	}
	return out
}

// catalogOperatorVerbs is the table's verbs minus the reader's: the ones a
// person sends from the import page.
func catalogOperatorVerbs(state string) []catalogVerb {
	var out []catalogVerb
	for _, v := range catalogVerbsFor(state) {
		if v.Action != "read_chunk" {
			out = append(out, v)
		}
	}
	return out
}

// catalogReaderMayReport says whether the harness panel is offered: the
// reader may report a chunk while the table allows the import into
// VALIDATING, and while it is in VALIDATING. The second half is not a
// transition — self-transitions are deliberately absent from the table — but
// the guard ReadChunk and FailChunk state in import.go, mirrored here as the
// one guard the console reads beyond the table, and named as such.
func catalogReaderMayReport(state string) bool {
	from, err := domain.ParseImportState(state)
	if err != nil {
		return false
	}
	return from == domain.StateValidating || domain.CheckTransition(from, domain.StateValidating) == nil
}

// catalogVerbLabels are the operator's words for each action. An action with
// no label shows its name, so a new transition is never hidden by a missing
// entry.
var catalogVerbLabels = map[string]string{
	"read_chunk": "Read a chunk",
	"fail_chunk": "Fail a chunk",
	"validate":   "Validate",
	"reject":     "Reject",
	"activate":   "Activate",
}

// catalogVerbRoutes is the transport mapping from an action to the sub-resource
// under one import. This is not the verb set — the set is the table's — it is
// where each verb is sent.
var catalogVerbRoutes = map[string]string{
	"read_chunk": "/chunks",
	"fail_chunk": "/chunk-failures",
	"validate":   "/validation",
	"reject":     "/rejection",
	"activate":   "/activation",
}

// --- pages ----------------------------------------------------------------------

type catalogStateData struct {
	State        catalogStateWire
	Live         *catalogImportWire
	Products     []catalogProductWire
	MoreProducts bool
	// Targets are the imports the catalogue has served and is not on: the
	// ones RollBackTo accepts (catalog.go: HasActivated and not the active
	// one). The state route does not carry the history, so they are derived
	// from the imports listing: ACTIVATED is reached only by having been the
	// catalogue, and live says whether it still is.
	Targets []catalogImportWire
	Notice  string
}

type catalogImportsData struct {
	Items      []catalogImportWire
	NextCursor string
	Notice     string
}

type catalogImportData struct {
	Import catalogImportWire
	Verbs  []catalogVerb
	Reader bool
	// NextChunk is a hint only: the wire carries how many chunks were read,
	// not which, so the page cannot list the unread numbers the design asked
	// for. The route decides; a number already accounted for is refused.
	NextChunk uint32
	Notice    string
}

type catalogProductsData struct {
	Active     string
	Items      []catalogProductWire
	NextCursor string
}

type catalogMigrationData struct {
	Reason, From, To string
	Preview          catalogPreviewWire
	Import           catalogImportWire
}

type catalogRollbackData struct {
	Reason, To string
	Preview    catalogPreviewWire
	Catalog    catalogStateWire
}

func (s *catalogStage) view() *stageView {
	return &stageView{Slug: s.Slug(), Name: s.Name(), Summary: s.Summary(), Current: true}
}

func (s *catalogStage) base(c *Console, r *http.Request) (string, bool) {
	tenant := c.operators.tenant(r)
	if tenant == "" {
		return "", false
	}
	return "/v1/tenants/" + url.PathEscape(tenant) + "/catalog", true
}

// listImports reads one page of the imports listing.
func (s *catalogStage) listImports(c *Console, r *http.Request, base, cursor string, limit int) (catalogImportListWire, reply) {
	path := base + "/imports?limit=" + strconv.Itoa(limit)
	if cursor != "" {
		path += "&cursor=" + url.QueryEscape(cursor)
	}
	rep := c.call(r, http.MethodGet, path, nil)
	if !rep.OK() {
		return catalogImportListWire{}, rep
	}
	var listing catalogImportListWire
	if err := rep.Decode(&listing); err != nil {
		return catalogImportListWire{}, reply{Status: 500, Code: "unexpected_response", Message: err.Error()}
	}
	return listing, rep
}

// findImport pages the listing until the id is found. The adapter has no
// single-import read — its Routes() list, request and act on imports, and
// read products — so the detail page is the listing's row. A refusal is the
// listing's; an id on no page is answered with the listing's own 404 code
// and a message that says that is what was checked.
func (s *catalogStage) findImport(c *Console, r *http.Request, base, id string) (catalogImportWire, reply) {
	cursor := ""
	for pages := 0; pages < 50; pages++ {
		listing, rep := s.listImports(c, r, base, cursor, 100)
		if !rep.OK() {
			return catalogImportWire{}, rep
		}
		for _, item := range listing.Items {
			if item.ImportId == id {
				return item, rep
			}
		}
		if listing.NextCursor == "" {
			break
		}
		cursor = listing.NextCursor
	}
	return catalogImportWire{}, reply{Status: http.StatusNotFound, Code: "import_not_found", Message: "no page of this catalogue's imports listing names that import"}
}

func (s *catalogStage) state(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.base(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	rep := c.call(r, http.MethodGet, base, nil)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/catalog")
		return
	}
	data := catalogStateData{Notice: catalogNotice(r)}
	if err := rep.Decode(&data.State); err != nil {
		c.refused(w, r, s, reply{Status: 500, Code: "unexpected_response", Message: err.Error()}, "/catalog")
		return
	}
	imports, rep := s.listImports(c, r, base, "", 100)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/catalog")
		return
	}
	for _, item := range imports.Items {
		item := item
		switch {
		case item.Live:
			data.Live = &item
		case item.State == string(domain.StateActivated):
			data.Targets = append(data.Targets, item)
		}
	}
	// A catalogue with no live version is refused by the products route
	// rather than answered with an empty page, so the page does not ask.
	if data.State.ActiveImportId != "" {
		rep := c.call(r, http.MethodGet, base+"/products?limit=25", nil)
		if !rep.OK() {
			c.refused(w, r, s, rep, "/catalog")
			return
		}
		var listing catalogProductListWire
		if err := rep.Decode(&listing); err != nil {
			c.refused(w, r, s, reply{Status: 500, Code: "unexpected_response", Message: err.Error()}, "/catalog")
			return
		}
		data.Products, data.MoreProducts = listing.Items, listing.NextCursor != ""
	}
	c.render(w, r, http.StatusOK, "catalog_state", page{Title: "Catalog", Stage: s.view(), Data: data})
}

func (s *catalogStage) imports(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.base(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	list, rep := s.listImports(c, r, base, r.URL.Query().Get("cursor"), 50)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/catalog/imports")
		return
	}
	c.render(w, r, http.StatusOK, "catalog_imports", page{Title: "Catalog · imports", Stage: s.view(), Data: catalogImportsData{
		Items: list.Items, NextCursor: list.NextCursor, Notice: catalogNotice(r),
	}})
}

func (s *catalogStage) request(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.base(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	values, err := form(r)
	if err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	chunkCount, _ := strconv.ParseUint(values.Get("chunkCount"), 10, 32)
	body := map[string]any{
		"importId": values.Get("importId"), "vendor": values.Get("vendor"),
		"sourceHash": values.Get("sourceHash"), "chunkCount": chunkCount,
	}
	rep := c.call(r, http.MethodPost, base+"/imports", body)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/catalog/imports")
		return
	}
	var created catalogImportWire
	_ = rep.Decode(&created)
	// 202: a receipt of the accepted offer, with the chunks still to be read.
	http.Redirect(w, r, "/catalog/imports/"+url.PathEscape(created.ImportId)+"?ok=requested", http.StatusSeeOther)
}

func (s *catalogStage) detail(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.base(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	id := r.PathValue("importId")
	imp, rep := s.findImport(c, r, base, id)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/catalog/imports")
		return
	}
	c.render(w, r, http.StatusOK, "catalog_import", page{Title: "Catalog · " + imp.ImportId, Stage: s.view(), Data: catalogImportData{
		Import: imp, Verbs: catalogOperatorVerbs(imp.State), Reader: catalogReaderMayReport(imp.State),
		NextChunk: uint32(imp.ChunksRead) + 1, Notice: catalogNotice(r),
	}})
}

// act sends one verb to its sub-resource. The verb must be one the table
// allows from the import's state as the page saw it; the route re-checks that
// against the current state and version, and a stale page gets the real
// refusal.
func (s *catalogStage) act(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.base(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	id, action := r.PathValue("importId"), r.PathValue("action")
	suffix, known := catalogVerbRoutes[action]
	if !known {
		http.NotFound(w, r)
		return
	}
	values, err := form(r)
	if err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	expected, _ := strconv.ParseUint(values.Get("expectedVersion"), 10, 64)
	body := map[string]any{"expectedVersion": expected}
	switch action {
	case "reject":
		body["reason"] = values.Get("reason")
	case "read_chunk":
		chunk, _ := strconv.ParseUint(values.Get("chunk"), 10, 32)
		body["chunk"], body["chunkHash"] = chunk, values.Get("chunkHash")
		body["products"] = catalogProductsFrom(values.Get("vendor"), values.Get("products"))
	case "fail_chunk":
		chunk, _ := strconv.ParseUint(values.Get("chunk"), 10, 32)
		body["chunk"], body["problem"] = chunk, values.Get("problem")
	}
	rep := c.call(r, http.MethodPost, base+"/imports/"+url.PathEscape(id)+suffix, body)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/catalog/imports/"+url.PathEscape(id))
		return
	}
	http.Redirect(w, r, "/catalog/imports/"+url.PathEscape(id)+"?ok="+action, http.StatusSeeOther)
}

// catalogProductsFrom reads the harness panel's product lines into the
// route's product bodies: one product a line, five fields split on "|" —
// sku|name|category|warehouse|unitCount — and the panel's one vendor for all.
// Nothing is validated here: an unusable line reaches the route as an
// unusable product, and the route answers.
func catalogProductsFrom(vendor, raw string) []map[string]any {
	out := []map[string]any{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := make([]string, 5)
		for i, f := range strings.SplitN(line, "|", 5) {
			fields[i] = strings.TrimSpace(f)
		}
		units, _ := strconv.ParseUint(fields[4], 10, 32)
		out = append(out, map[string]any{
			"sku": fields[0], "name": fields[1], "vendor": vendor,
			"category": fields[2], "warehouse": fields[3], "unitCount": units,
		})
	}
	return out
}

func (s *catalogStage) products(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.base(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	rep := c.call(r, http.MethodGet, base, nil)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/catalog")
		return
	}
	var state catalogStateWire
	_ = rep.Decode(&state)
	path := base + "/products?limit=50"
	if cursor := r.URL.Query().Get("cursor"); cursor != "" {
		path += "&cursor=" + url.QueryEscape(cursor)
	}
	rep = c.call(r, http.MethodGet, path, nil)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/catalog")
		return
	}
	var listing catalogProductListWire
	if err := rep.Decode(&listing); err != nil {
		c.refused(w, r, s, reply{Status: 500, Code: "unexpected_response", Message: err.Error()}, "/catalog")
		return
	}
	c.render(w, r, http.StatusOK, "catalog_products", page{Title: "Catalog · products", Stage: s.view(), Data: catalogProductsData{
		Active: state.ActiveImportId, Items: listing.Items, NextCursor: listing.NextCursor,
	}})
}

func (s *catalogStage) product(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.base(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	rep := c.call(r, http.MethodGet, base+"/products/"+url.PathEscape(r.PathValue("productId")), nil)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/catalog/products")
		return
	}
	var product catalogProductWire
	if err := rep.Decode(&product); err != nil {
		c.refused(w, r, s, reply{Status: 500, Code: "unexpected_response", Message: err.Error()}, "/catalog/products")
		return
	}
	c.render(w, r, http.StatusOK, "catalog_product", page{Title: "Catalog · " + product.Sku, Stage: s.view(), Data: product})
}

// --- the governed commands: preview, then a typed confirmation ------------------
//
// Both routes change nothing when the confirmation is empty and answer 200
// with a preview, so the preview is a GET page that posts the empty
// confirmation on the operator's behalf. The confirmation itself is the one
// mutation, redirect-after-POST like every other.

func (s *catalogStage) migrationPreview(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.base(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	q := r.URL.Query()
	data := catalogMigrationData{Reason: q.Get("reason"), From: q.Get("from"), To: q.Get("to")}
	rep := c.call(r, http.MethodPost, base+"/migrations", map[string]any{
		"reason": data.Reason, "from": data.From, "to": data.To, "confirmation": "",
	})
	if !rep.OK() {
		c.refused(w, r, s, rep, "/catalog")
		return
	}
	var out catalogMigrationWire
	if err := rep.Decode(&out); err != nil {
		c.refused(w, r, s, reply{Status: 500, Code: "unexpected_response", Message: err.Error()}, "/catalog")
		return
	}
	data.Preview, data.Import = out.Preview, out.Import
	c.render(w, r, http.StatusOK, "catalog_migration", page{Title: "Catalog · migration preview", Stage: s.view(), Data: data})
}

func (s *catalogStage) migrationConfirm(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.base(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	values, err := form(r)
	if err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	preview := "/catalog/migration?" + url.Values{
		"reason": {values.Get("reason")}, "from": {values.Get("from")}, "to": {values.Get("to")},
	}.Encode()
	rep := c.call(r, http.MethodPost, base+"/migrations", map[string]any{
		"reason": values.Get("reason"), "from": values.Get("from"), "to": values.Get("to"),
		"confirmation": values.Get("confirmation"), "importId": values.Get("importId"),
	})
	if !rep.OK() {
		c.refused(w, r, s, rep, preview)
		return
	}
	if rep.Status != http.StatusAccepted {
		// 200 is the preview again: nothing was typed, so nothing was done.
		http.Redirect(w, r, preview, http.StatusSeeOther)
		return
	}
	var out catalogMigrationWire
	_ = rep.Decode(&out)
	// 202: the derived import is validated and accepted, not live. Activating
	// it is a second decision, taken from its own page.
	http.Redirect(w, r, "/catalog/imports/"+url.PathEscape(out.Import.ImportId)+"?ok=migration_accepted", http.StatusSeeOther)
}

func (s *catalogStage) rollbackPreview(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.base(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	q := r.URL.Query()
	data := catalogRollbackData{Reason: q.Get("reason"), To: q.Get("to")}
	rep := c.call(r, http.MethodPost, base+"/rollbacks", map[string]any{
		"reason": data.Reason, "to": data.To, "confirmation": "",
	})
	if !rep.OK() {
		c.refused(w, r, s, rep, "/catalog")
		return
	}
	var out catalogRollbackWire
	if err := rep.Decode(&out); err != nil {
		c.refused(w, r, s, reply{Status: 500, Code: "unexpected_response", Message: err.Error()}, "/catalog")
		return
	}
	data.Preview, data.Catalog = out.Preview, out.Catalog
	c.render(w, r, http.StatusOK, "catalog_rollback", page{Title: "Catalog · rollback preview", Stage: s.view(), Data: data})
}

func (s *catalogStage) rollbackConfirm(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.base(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	values, err := form(r)
	if err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	preview := "/catalog/rollback?" + url.Values{"reason": {values.Get("reason")}, "to": {values.Get("to")}}.Encode()
	if values.Get("confirmation") == "" {
		// The route would preview again; nothing typed is nothing done.
		http.Redirect(w, r, preview, http.StatusSeeOther)
		return
	}
	rep := c.call(r, http.MethodPost, base+"/rollbacks", map[string]any{
		"reason": values.Get("reason"), "to": values.Get("to"), "confirmation": values.Get("confirmation"),
	})
	if !rep.OK() {
		c.refused(w, r, s, rep, preview)
		return
	}
	// 200: the pointer switch committed in one write and the answer is the
	// catalogue's new state. What projections say about it is eventual.
	http.Redirect(w, r, "/catalog?ok=rolled_back", http.StatusSeeOther)
}

// catalogNotices are the operator's words for what just happened, keyed on
// the flag the redirect carried.
var catalogNotices = map[string]string{
	"requested":          "Import recorded: 202 Accepted, a receipt of committed intent with the chunks still to be read. If this file was offered before, this is that import; the route does not say which.",
	"read_chunk":         "Chunk recorded as read and checked.",
	"fail_chunk":         "Chunk recorded as failed, with its problem. It cannot be re-read, so this import can no longer validate.",
	"validate":           "Validated: every declared chunk is read and checked. Nobody outside this context can see it yet.",
	"reject":             "Rejected, with the reason recorded. This is terminal.",
	"activate":           "Activated: this import is the live catalogue. What projections say about it is eventual and is not claimed here.",
	"migration_accepted": "Migration accepted: 202, a receipt of committed intent. This derived import is validated, not live; activating it is a second decision.",
	"rolled_back":        "Rolled back: the catalogue points at the version named. The version it left is untouched and remains a rollback target.",
}

func catalogNotice(r *http.Request) string {
	return catalogNotices[r.URL.Query().Get("ok")]
}

const catalogTemplates = `
{{define "catalog_state"}}{{template "layout_head" .}}
<h1>Catalog</h1>
<p class="muted">{{.Stage.Summary}}</p>
{{with .Data.Notice}}<div class="ok">{{.}}</div>{{end}}
<p><a href="/catalog/imports">Imports</a> · <a href="/catalog/products">Products</a></p>
{{if .Data.State.ActiveImportId}}
<div class="panel">
<p>Live version <a class="id" href="/catalog/imports/{{.Data.State.ActiveImportId}}">{{.Data.State.ActiveImportId}}</a> · {{.Data.State.Activations}} activation{{if ne .Data.State.Activations 1}}s{{end}} · catalogue version {{.Data.State.Version}}</p>
{{with .Data.Live}}<p class="muted">Vendor {{.Vendor}} · {{.ProductCount}} products in {{.ChunkCount}} chunks · <span class="state">{{.State}}</span></p>{{end}}
</div>
<h2>What the live version says</h2>
{{if .Data.Products}}
<table>
<tr><th>SKU</th><th>Name</th><th>Category</th><th>Warehouse</th><th>Units</th><th>Stated by</th></tr>
{{range .Data.Products}}<tr>
<td><a class="id" href="/catalog/products/{{.ProductId}}">{{.Sku}}</a></td><td>{{.Name}}</td><td>{{.Category}}</td><td class="muted">{{.Warehouse}}</td><td>{{.UnitCount}}</td><td><span class="id">{{.StatedBy}}</span></td>
</tr>{{end}}
</table>
{{if .Data.MoreProducts}}<p><a href="/catalog/products">All products</a></p>{{end}}
{{else}}<div class="empty">The live version states no products.</div>{{end}}
<h2>Reclassify a category</h2>
<p class="muted">A migration derives a new import from the live version with every product in one category moved to another, and leaves it validated but not live. Preview first; the preview names the phrase that confirms exactly that change.</p>
<form method="get" action="/catalog/migration" class="panel">
<label>Reason <input name="reason" required></label>
<label>From category <input name="from" required></label>
<label>To category <input name="to" required></label>
<button class="primary">Preview the migration</button>
</form>
<h2>Roll back</h2>
{{if .Data.Targets}}
<p class="muted">Only a version this catalogue has served can be returned to: an activated import is terminal, so what it says is exactly what it said when it was live.</p>
{{range .Data.Targets}}
<form method="get" action="/catalog/rollback" class="panel">
<input type="hidden" name="to" value="{{.ImportId}}">
<strong>Return to <span class="id">{{.ImportId}}</span></strong> <span class="muted">· {{.Vendor}} · {{.ProductCount}} products</span>
<label>Reason <input name="reason" required></label>
<button>Preview the rollback</button>
</form>
{{end}}
{{else}}<div class="empty">Nothing to roll back to: no other version has been the live catalogue.</div>{{end}}
{{else}}
<div class="empty">No version has been activated yet. Nothing is visible to readers until a validated import is activated: <a href="/catalog/imports">offer a vendor file</a>, or activate a VALIDATED import from the imports list. There is nothing to reclassify and nothing to roll back to.</div>
{{end}}
{{template "layout_foot" .}}{{end}}

{{define "catalog_imports"}}{{template "layout_head" .}}
<h1>Imports</h1>
<p class="muted">Every import this tenant has offered, with its state and progress. <a href="/catalog">Back to the catalogue</a></p>
{{with .Data.Notice}}<div class="ok">{{.}}</div>{{end}}
{{if .Data.Items}}
<table>
<tr><th>Import</th><th>Vendor</th><th>State</th><th>Chunks</th><th>Products</th><th>Version</th><th>Live</th></tr>
{{range .Data.Items}}<tr>
<td><a class="id" href="/catalog/imports/{{.ImportId}}">{{.ImportId}}</a></td>
<td>{{.Vendor}}</td><td><span class="state">{{.State}}</span></td>
<td>{{.ChunksRead}} of {{.ChunkCount}}</td><td>{{.ProductCount}}</td><td>{{.Version}}</td>
<td>{{if .Live}}live{{else}}<span class="muted">—</span>{{end}}</td>
</tr>{{end}}
</table>
{{if .Data.NextCursor}}<p><a href="/catalog/imports?cursor={{.Data.NextCursor}}">Next page</a></p>{{end}}
{{else}}<div class="empty">No import has been offered to this catalogue yet.</div>{{end}}
<h2>Offer a vendor file</h2>
<form method="post" action="/catalog/imports/request">
<fieldset><legend>A new import, 202 on success</legend>
<label>Vendor <input name="vendor" required></label>
<label>Declared digest <span class="muted">(sha256:&lt;64 hex&gt;: the digest of the lines "&lt;chunk&gt;:&lt;chunk digest&gt;" in chunk order, which is what the chunks read are checked against)</span> <input name="sourceHash" required placeholder="sha256:…"></label>
<label>Chunk count <span class="muted">(declared up front so completeness is answerable)</span> <input name="chunkCount" value="1" required></label>
<label>Import id <span class="muted">(optional; the route mints one)</span> <input name="importId" placeholder="imp_…"></label>
<p class="muted">The route answers <code>202 Accepted</code>: a receipt of committed intent, with the chunks still to be read. The same digest offered again answers with the existing import.</p>
</fieldset>
<button class="primary">Offer the file</button>
</form>
{{template "layout_foot" .}}{{end}}

{{define "catalog_import"}}{{template "layout_head" .}}
{{$i := .Data.Import}}
<h1><span class="id">{{$i.ImportId}}</span></h1>
<p><span class="state">{{$i.State}}</span> · {{$i.Vendor}} · {{$i.ChunksRead}} of {{$i.ChunkCount}} chunks · {{$i.ProductCount}} products · version {{$i.Version}}{{if $i.Live}} · <strong>live</strong>{{end}}</p>
{{with .Data.Notice}}<div class="ok">{{.}}</div>{{end}}
{{if $i.Reason}}<div class="panel"><strong>Reason recorded:</strong> {{$i.Reason}}</div>{{end}}

<h2>What can happen next</h2>
{{if .Data.Verbs}}
<p class="muted">These are the transitions the table allows from <span class="state">{{$i.State}}</span>. An action the route would refuse is not offered; the route re-checks state and version and answers a stale page with the real refusal.</p>
{{range .Data.Verbs}}
<form method="post" action="/catalog/imports/{{$i.ImportId}}/{{.Action}}" class="panel">
<input type="hidden" name="expectedVersion" value="{{$i.Version}}">
<strong>{{if .Label}}{{.Label}}{{else}}{{.Action}}{{end}}</strong> <span class="muted">→ {{.To}}</span>
{{if eq .Action "validate"}}<p class="muted">Declares the file complete and well formed. Until every declared chunk is read and checked, and the chunks combine to the declared digest, the route answers <code>validation_incomplete</code> or <code>source_mismatch</code>.</p>{{end}}
{{if eq .Action "reject"}}<label>Reason <input name="reason" required></label><p class="muted">Terminal. A rejected import records why.</p>{{end}}
{{if eq .Action "activate"}}<p class="muted">Makes this import the live catalogue in one write with the pointer switch, and answers with the catalogue's state (200). Terminal for the import: an activated version is frozen, which is what makes it a rollback target.</p>{{end}}
<button class="primary">{{if .Label}}{{.Label}}{{else}}{{.Action}}{{end}}</button>
</form>
{{end}}
{{else}}<div class="empty">Nothing. <span class="state">{{$i.State}}</span> is terminal; the table allows no transition from it.{{if eq $i.State "ACTIVATED"}}{{if not $i.Live}} This version has been served and is not live, so it is a rollback target on the <a href="/catalog">catalogue page</a>.{{end}}{{end}}</div>{{end}}

{{if .Data.Reader}}
<h2>Harness only: play the reader</h2>
<div class="panel">
<p class="muted">Reading and failing a chunk are the file reader's reports. In the target they arrive from the catalog worker, never over the API; the console mounts the two routes so a developer can play the reader over the in-memory store. The wire says how many chunks were read, not which, so the chunk number below is a suggestion the route checks.</p>
<form method="post" action="/catalog/imports/{{$i.ImportId}}/read_chunk">
<fieldset><legend>Read a chunk</legend>
<input type="hidden" name="expectedVersion" value="{{$i.Version}}">
<label>Chunk number <input name="chunk" value="{{$.Data.NextChunk}}" required></label>
<label>Chunk digest <span class="muted">(sha256:&lt;64 hex&gt; of the bytes it was read from)</span> <input name="chunkHash" required placeholder="sha256:…"></label>
<label>Vendor <input name="vendor" value="{{$i.Vendor}}" required></label>
<label>Products <span class="muted">(one a line: sku|name|category|warehouse|unitCount)</span> <textarea name="products"></textarea></label>
</fieldset>
<button>Read a chunk</button>
</form>
<form method="post" action="/catalog/imports/{{$i.ImportId}}/fail_chunk">
<fieldset><legend>Fail a chunk</legend>
<input type="hidden" name="expectedVersion" value="{{$i.Version}}">
<label>Chunk number <input name="chunk" value="{{$.Data.NextChunk}}" required></label>
<label>Problem <input name="problem" required></label>
<p class="muted">Recorded rather than dropped, so "why did this import never validate" is answerable. A failed chunk cannot be re-read.</p>
</fieldset>
<button>Fail a chunk</button>
</form>
</div>
{{end}}
<p><a href="/catalog/imports">Back to imports</a></p>
{{template "layout_foot" .}}{{end}}

{{define "catalog_products"}}{{template "layout_head" .}}
<h1>Products</h1>
<p class="muted">What the live version <span class="id">{{.Data.Active}}</span> says. Read-only: a product is never edited; a correction is a new import or a migration. <a href="/catalog">Back to the catalogue</a></p>
{{if .Data.Items}}
<table>
<tr><th>SKU</th><th>Name</th><th>Vendor</th><th>Category</th><th>Warehouse</th><th>Units</th><th>Stated by</th></tr>
{{range .Data.Items}}<tr>
<td><a class="id" href="/catalog/products/{{.ProductId}}">{{.Sku}}</a></td><td>{{.Name}}</td><td class="muted">{{.Vendor}}</td><td>{{.Category}}</td><td class="muted">{{.Warehouse}}</td><td>{{.UnitCount}}</td><td><span class="id">{{.StatedBy}}</span></td>
</tr>{{end}}
</table>
{{if .Data.NextCursor}}<p><a href="/catalog/products?cursor={{.Data.NextCursor}}">Next page</a></p>{{end}}
{{else}}<div class="empty">The live version states no products.</div>{{end}}
{{template "layout_foot" .}}{{end}}

{{define "catalog_product"}}{{template "layout_head" .}}
<h1>{{.Data.Name}}</h1>
<p><span class="id">{{.Data.ProductId}}</span> · SKU <code>{{.Data.Sku}}</code></p>
<table>
<tr><th>Vendor</th><th>Category</th><th>Warehouse</th><th>Units</th><th>Stated by</th></tr>
<tr><td>{{.Data.Vendor}}</td><td>{{.Data.Category}}</td><td>{{.Data.Warehouse}}</td><td>{{.Data.UnitCount}}</td><td><a class="id" href="/catalog/imports/{{.Data.StatedBy}}">{{.Data.StatedBy}}</a></td></tr>
</table>
<p class="muted">Stated by names the version that made this statement. After a rollback or an activation the same product may read differently under a different version; nothing here is edited in place.</p>
<p><a href="/catalog/products">Back to products</a></p>
{{template "layout_foot" .}}{{end}}

{{define "catalog_migration"}}{{template "layout_head" .}}
<h1>Migration preview</h1>
<p class="muted">Nothing has changed. The route answered <code>200</code> with what a confirmed migration would do.</p>
<div class="panel">
<p><strong>{{.Data.Preview.Summary}}</strong></p>
<p class="muted">Action <code>{{.Data.Preview.Action}}</code> · {{.Data.Preview.AffectedCount}} affected · live version <span class="id">{{.Data.Import.ImportId}}</span> · digest <code>{{.Data.Preview.Digest}}</code></p>
</div>
{{if gt .Data.Preview.AffectedCount 0}}
<form method="post" action="/catalog/migration">
<input type="hidden" name="reason" value="{{.Data.Reason}}">
<input type="hidden" name="from" value="{{.Data.From}}">
<input type="hidden" name="to" value="{{.Data.To}}">
<fieldset><legend>Confirm exactly this change</legend>
<p>Type the phrase <code>{{.Data.Preview.Confirmation}}</code>. It is derived from this change's digest, so it confirms this migration and no other, and it stops matching once the catalogue moves on.</p>
<label>Confirmation <input name="confirmation" required autocomplete="off"></label>
<label>Import id for the derived version <span class="muted">(optional; the route mints one)</span> <input name="importId" placeholder="imp_…"></label>
<p class="muted">A confirmed migration answers <code>202 Accepted</code>: a receipt of committed intent. The derived import is validated, not live; activating it is a second decision.</p>
</fieldset>
<button class="primary">Confirm the migration</button>
</form>
{{else}}<div class="empty">No product in the live version is in that category, so this migration would change nothing; the route would refuse a confirmation, so none is offered.</div>{{end}}
<p><a href="/catalog">Back to the catalogue</a></p>
{{template "layout_foot" .}}{{end}}

{{define "catalog_rollback"}}{{template "layout_head" .}}
<h1>Rollback preview</h1>
<p class="muted">Nothing has changed. The route answered <code>200</code> with what a confirmed rollback would do.</p>
<div class="panel">
<p><strong>{{.Data.Preview.Summary}}</strong></p>
<p class="muted">Action <code>{{.Data.Preview.Action}}</code> · catalogue on <span class="id">{{.Data.Catalog.ActiveImportId}}</span> at version {{.Data.Catalog.Version}} · digest <code>{{.Data.Preview.Digest}}</code></p>
</div>
<form method="post" action="/catalog/rollback">
<input type="hidden" name="reason" value="{{.Data.Reason}}">
<input type="hidden" name="to" value="{{.Data.To}}">
<fieldset><legend>Confirm exactly this change</legend>
<p>Type the phrase <code>{{.Data.Preview.Confirmation}}</code>. It is derived from the versions involved, so it confirms this rollback and no other, and it stops matching once the catalogue moves on.</p>
<label>Confirmation <input name="confirmation" required autocomplete="off"></label>
<p class="muted">A confirmed rollback commits the pointer switch in one write and answers <code>200</code> with the catalogue's new state. The version it leaves stays a rollback target.</p>
</fieldset>
<button class="primary">Confirm the rollback</button>
</form>
<p><a href="/catalog">Back to the catalogue</a></p>
{{template "layout_foot" .}}{{end}}
`
