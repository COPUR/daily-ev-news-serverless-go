// Package inbound maps HTTP requests onto Product catalog use cases.
//
// It translates and nothing else: it decodes a bounded, strict request body,
// derives a verified tenant context, calls the application, and maps the answer
// back. It never touches a repository, and it holds no business rule — a
// catalogue decision made here would be invisible to every other entry point,
// and the worker that reads chunks in the target (FN-WRK-10) is one of them.
//
// Everything here is Proposed. Two routes are harness-only: reading and failing
// a chunk are the file reader's reports, and in the target they arrive from the
// catalog worker, never over the synchronous API. They are mounted so the local
// console can play the reader over the in-memory store (ADR-0033 decision 4).
package inbound

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// DefaultMaxBodyBytes bounds a request before anything is decoded. A chunk of
// a thousand products fits; a vendor file does not, and is not meant to.
const DefaultMaxBodyBytes int64 = 512 << 10

// Handler serves the catalogue API.
type Handler struct {
	svc          *application.Service
	principals   httpauth.PrincipalSource
	admission    httpauth.AdmissionSource
	clock        sk.Clock
	log          *slog.Logger
	maxStaleness time.Duration
	maxBodyBytes int64
}

// Options configure a Handler. MaxStaleness bounds how long an admission
// decision may be reused; it is minutes, not a session.
type Options struct {
	MaxStaleness time.Duration
	MaxBodyBytes int64
	Logger       *slog.Logger
}

// NewHandler wires the transport. Nothing request-, user-, tenant- or
// secret-specific is held on the Handler: one Handler serves every tenant.
func NewHandler(svc *application.Service, principals httpauth.PrincipalSource, admission httpauth.AdmissionSource, clock sk.Clock, opts Options) (*Handler, error) {
	switch {
	case svc == nil:
		return nil, errors.New("inbound: no application service")
	case principals == nil:
		return nil, errors.New("inbound: no principal source")
	case admission == nil:
		return nil, errors.New("inbound: no admission source")
	case clock == nil:
		return nil, errors.New("inbound: no clock")
	case opts.MaxStaleness <= 0:
		return nil, errors.New("inbound: admission staleness bound must be positive")
	}
	if opts.MaxBodyBytes <= 0 {
		opts.MaxBodyBytes = DefaultMaxBodyBytes
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	return &Handler{
		svc: svc, principals: principals, admission: admission, clock: clock,
		log: opts.Logger, maxStaleness: opts.MaxStaleness, maxBodyBytes: opts.MaxBodyBytes,
	}, nil
}

// Routes returns the mux. The tenant appears in the path because the API is
// addressable per tenant; it is an assertion checked against the admitted
// context, never the thing that selects the tenant.
func (h *Handler) Routes() *http.ServeMux {
	mux := http.NewServeMux()
	const base = "/v1/tenants/{tenantId}/catalog"
	const one = base + "/imports/{importId}"

	mux.HandleFunc("GET "+base, h.state)
	mux.HandleFunc("GET "+base+"/imports", h.listImports)
	mux.HandleFunc("POST "+base+"/imports", h.requestImport)
	// Harness-only: the reader's reports. See the package comment.
	mux.HandleFunc("POST "+one+"/chunks", h.readChunk)
	mux.HandleFunc("POST "+one+"/chunk-failures", h.failChunk)
	mux.HandleFunc("POST "+one+"/validation", h.validate)
	mux.HandleFunc("POST "+one+"/rejection", h.reject)
	mux.HandleFunc("POST "+one+"/activation", h.activate)
	mux.HandleFunc("POST "+base+"/migrations", h.reclassify)
	mux.HandleFunc("POST "+base+"/rollbacks", h.rollBack)
	mux.HandleFunc("GET "+base+"/products", h.listProducts)
	mux.HandleFunc("GET "+base+"/products/{productId}", h.getProduct)
	return mux
}

// contextFor derives the verified tenant context for one request. Every failure
// is the same refusal to the caller: whether a principal was unverified, a
// membership was revoked or a tenant was suspended is not the client's business.
// The derivation and the collapse live in httpauth, so every context's adapter
// refuses identically and the property is proven once.
//
// The path value comes back as the assertion every use case re-checks against
// the context it was admitted under; it is never what selects the tenant.
func (h *Handler) contextFor(w http.ResponseWriter, r *http.Request) (sk.TenantContext, string, bool) {
	assertedTenant := r.PathValue("tenantId")
	tctx, refusal := httpauth.TenantContextFor(r, h.principals, h.admission, h.clock, h.maxStaleness, assertedTenant)
	if refusal != nil {
		h.refuse(w, r, refusal.Status, refusal.Code, refusal.Message, refusal)
		return sk.TenantContext{}, "", false
	}
	return tctx, assertedTenant, true
}

// --- request bodies ------------------------------------------------------------
//
// Each is this operation's closed contract. None carries a tenant: the tenant
// is the path assertion checked against the admitted context, and a field for
// it here would be a second place a caller could write one.

type requestImportRequest struct {
	ImportId   string `json:"importId"`
	Vendor     string `json:"vendor"`
	SourceHash string `json:"sourceHash"`
	ChunkCount uint32 `json:"chunkCount"`
}

type productBody struct {
	Sku       string `json:"sku"`
	Name      string `json:"name"`
	Vendor    string `json:"vendor"`
	Category  string `json:"category"`
	Warehouse string `json:"warehouse"`
	UnitCount uint32 `json:"unitCount"`
}

type readChunkRequest struct {
	ExpectedVersion uint64        `json:"expectedVersion"`
	Chunk           uint32        `json:"chunk"`
	ChunkHash       string        `json:"chunkHash"`
	Products        []productBody `json:"products"`
}

type failChunkRequest struct {
	ExpectedVersion uint64 `json:"expectedVersion"`
	Chunk           uint32 `json:"chunk"`
	Problem         string `json:"problem"`
}

type versionRequest struct {
	ExpectedVersion uint64 `json:"expectedVersion"`
}

type rejectRequest struct {
	ExpectedVersion uint64 `json:"expectedVersion"`
	Reason          string `json:"reason"`
}

type migrationRequest struct {
	Reason       string `json:"reason"`
	From         string `json:"from"`
	To           string `json:"to"`
	Confirmation string `json:"confirmation"`
	ImportId     string `json:"importId"`
}

type rollbackRequest struct {
	Reason       string `json:"reason"`
	To           string `json:"to"`
	Confirmation string `json:"confirmation"`
}

func toProductInputs(in []productBody) []application.ProductInput {
	out := make([]application.ProductInput, 0, len(in))
	for _, p := range in {
		out = append(out, application.ProductInput{
			Sku: p.Sku, Name: p.Name, Vendor: p.Vendor, Category: p.Category, Warehouse: p.Warehouse, UnitCount: p.UnitCount,
		})
	}
	return out
}

// decode reads a bounded body and rejects unknown fields: contracts are closed,
// so a field nobody recognises is a mistake or an attack, not something to skip.
func (h *Handler) decode(w http.ResponseWriter, r *http.Request, into any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, h.maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(into); err != nil {
		status := http.StatusBadRequest
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		h.refuse(w, r, status, "invalid_request_body", "the request body could not be read as this operation's contract", err)
		return false
	}
	if err := dec.Decode(new(struct{})); !errors.Is(err, io.EOF) {
		h.refuse(w, r, http.StatusBadRequest, "invalid_request_body", "the request body carries more than one document", nil)
		return false
	}
	return true
}

// pageFrom reads the listing bounds. The limit is clamped by the application,
// so a caller cannot ask for an unbounded scan; the cursor is opaque and is
// handed back exactly as the previous page named it.
func pageFrom(r *http.Request) application.PageRequest {
	q := r.URL.Query()
	return application.PageRequest{Limit: atoiOrZero(q.Get("limit")), Cursor: q.Get("cursor")}
}

func atoiOrZero(raw string) int {
	n := 0
	for i := range len(raw) {
		c := raw[i]
		if c < '0' || c > '9' || n > 1_000_000 {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// --- handlers ------------------------------------------------------------------

func (h *Handler) requestImport(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body requestImportRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.RequestImport(r.Context(), tctx, application.RequestImportCommand{
		AssertedTenant: asserted, ImportId: body.ImportId, SourceHash: body.SourceHash,
		Vendor: body.Vendor, ChunkCount: body.ChunkCount,
	})
	// The import is received with its chunks still to be read, so the answer
	// is a receipt of the accepted offer rather than a loaded catalogue: 202.
	// The same declared digest offered again answers 202 with the existing
	// import; the wire does not say which.
	h.respondImport(w, r, http.StatusAccepted, res, err)
}

func (h *Handler) readChunk(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body readChunkRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.ReadChunk(r.Context(), tctx, application.ReadChunkCommand{
		AssertedTenant: asserted, ImportId: r.PathValue("importId"), ExpectedVersion: body.ExpectedVersion,
		Chunk: body.Chunk, ChunkHash: body.ChunkHash, Products: toProductInputs(body.Products),
	})
	h.respondImport(w, r, http.StatusOK, res, err)
}

func (h *Handler) failChunk(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body failChunkRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.FailChunk(r.Context(), tctx, application.FailChunkCommand{
		AssertedTenant: asserted, ImportId: r.PathValue("importId"), ExpectedVersion: body.ExpectedVersion,
		Chunk: body.Chunk, Problem: body.Problem,
	})
	h.respondImport(w, r, http.StatusOK, res, err)
}

func (h *Handler) validate(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body versionRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.ValidateImport(r.Context(), tctx, application.ImportCommand{
		AssertedTenant: asserted, ImportId: r.PathValue("importId"), ExpectedVersion: body.ExpectedVersion,
	})
	h.respondImport(w, r, http.StatusOK, res, err)
}

func (h *Handler) reject(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body rejectRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.RejectImport(r.Context(), tctx, application.ImportCommand{
		AssertedTenant: asserted, ImportId: r.PathValue("importId"), ExpectedVersion: body.ExpectedVersion, Reason: body.Reason,
	})
	h.respondImport(w, r, http.StatusOK, res, err)
}

func (h *Handler) activate(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body versionRequest
	if !h.decode(w, r, &body) {
		return
	}
	state, err := h.svc.ActivateImport(r.Context(), tctx, application.ImportCommand{
		AssertedTenant: asserted, ImportId: r.PathValue("importId"), ExpectedVersion: body.ExpectedVersion,
	})
	// The catalogue and the import commit in one write and the answer is the
	// catalogue's own state, so 200: this is an internal pointer switch, not an
	// external effect. What projections say about it is eventual and is not
	// claimed here.
	h.respondCatalogState(w, r, http.StatusOK, state, err)
}

func (h *Handler) reclassify(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body migrationRequest
	if !h.decode(w, r, &body) {
		return
	}
	preview, summary, err := h.svc.Reclassify(r.Context(), tctx, application.ReclassifyCommand{
		GovernedCommand: application.GovernedCommand{AssertedTenant: asserted, Reason: body.Reason, Confirmation: body.Confirmation},
		ImportId:        body.ImportId, From: body.From, To: body.To,
	})
	if err != nil {
		h.respond(w, r, http.StatusOK, nil, absentImport, err)
		return
	}
	// A preview changes nothing and answers 200 with what would happen. A
	// confirmed migration is a validated import that is accepted, not
	// complete: someone still has to activate it, a second decision, so 202.
	status := http.StatusAccepted
	if body.Confirmation == "" {
		status = http.StatusOK
	}
	h.write(w, r, status, toMigrationResponse(preview, summary))
}

func (h *Handler) rollBack(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body rollbackRequest
	if !h.decode(w, r, &body) {
		return
	}
	preview, state, err := h.svc.RollBack(r.Context(), tctx, application.RollBackCommand{
		GovernedCommand: application.GovernedCommand{AssertedTenant: asserted, Reason: body.Reason, Confirmation: body.Confirmation},
		To:              body.To,
	})
	if err != nil {
		h.respond(w, r, http.StatusOK, nil, absentImport, err)
		return
	}
	// A confirmed rollback commits the pointer switch in one write and answers
	// with the catalogue's new state, so 200 rather than the 202 the current
	// platform's asynchronous rollback answers; which one the target keeps is
	// gap G-35's decision. A preview answers 200 too, with nothing written.
	h.write(w, r, http.StatusOK, toRollbackResponse(preview, state))
}

func (h *Handler) state(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	state, err := h.svc.GetCatalogState(r.Context(), tctx, asserted)
	// Never 404: a tenant has exactly one catalogue, and one nobody has used
	// yet reads as empty rather than absent.
	h.respondCatalogState(w, r, http.StatusOK, state, err)
}

func (h *Handler) listImports(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	page, err := h.svc.ListImports(r.Context(), tctx, asserted, pageFrom(r))
	if err != nil {
		h.respond(w, r, http.StatusOK, nil, absentImport, err)
		return
	}
	h.write(w, r, http.StatusOK, toImportListResponse(page))
}

func (h *Handler) listProducts(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	page, err := h.svc.ListProducts(r.Context(), tctx, asserted, pageFrom(r))
	if err != nil {
		// A catalogue with no live version is refused rather than answered
		// with an empty page: an empty page would read as "no products".
		h.respond(w, r, http.StatusOK, nil, absentProduct, err)
		return
	}
	h.write(w, r, http.StatusOK, toProductListResponse(page))
}

func (h *Handler) getProduct(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	product, err := h.svc.GetProduct(r.Context(), tctx, asserted, r.PathValue("productId"))
	if err != nil {
		h.respond(w, r, http.StatusOK, nil, absentProduct, err)
		return
	}
	h.write(w, r, http.StatusOK, toProductResponse(product))
}
