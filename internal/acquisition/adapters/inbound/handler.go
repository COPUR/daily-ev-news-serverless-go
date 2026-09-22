// Package inbound maps HTTP requests onto Acquisition use cases.
//
// It translates and nothing else: it decodes a bounded, strict request body,
// derives a verified tenant context, calls the application, and maps the answer
// back. It never touches a repository, and it holds no business rule — a
// compliance decision made here would be invisible to every other entry point,
// and the scheduled path (FN-WRK-02 emitting CMD-ACQ-002 to FN-WRK-03) reaches
// the same use cases with no HTTP in between.
//
// Everything here is Proposed. The routes under /sources answer the operations
// the DIA owes this context: sources.list (gap G-01), sources.create and the
// sources.change family, on FN-API-02 `source-api`. The routes under
// /acquisition-runs have no BOM row: in the target a run is started, fed and
// ended by FN-WRK-03 as a system principal, and the operator-facing fetch is
// `sources.probe`, which persists nothing and has no use case yet. They exist
// so the developer harness (ADR-0033) can move a story past ACQUIRE with no
// fetch worker, and they say so at the route.
package inbound

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// DefaultMaxBodyBytes bounds a request before anything is decoded.
const DefaultMaxBodyBytes int64 = 512 << 10

// Handler serves the source policy and acquisition run API.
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
	const sources = "/v1/tenants/{tenantId}/sources"
	const runs = "/v1/tenants/{tenantId}/acquisition-runs"

	// sources.list (DIA gap G-01) and sources.create, FN-API-02 `source-api`.
	// There is no single-policy read: the listing is an inventory, and the
	// context offers no use case that returns a policy's configuration.
	mux.HandleFunc("GET "+sources, h.list)
	mux.HandleFunc("POST "+sources, h.register)
	// The platform catalogue a tenant may subscribe from: a tenant-admitted
	// read of the platform scope, the same read Subscribe performs for one
	// definition. The catalogue names no operation for it (F-1 reports the
	// gap); `sources.definitions.list` is its Proposed name, on FN-API-02.
	mux.HandleFunc("GET "+sources+"/definitions", h.listDefinitions)
	// sources.create for a subscription. The literal segment can never collide
	// with a src_ identifier, so the pattern is unambiguous under the mux.
	mux.HandleFunc("POST "+sources+"/subscriptions", h.subscribe)
	// sources.change. Enablement is a resource — create it to enable, delete
	// it to disable — and a compliance revision states new promises. There is
	// no hard delete and no retire: a policy is provenance for every receipt
	// collected under it, so `sources.retire` has no route here.
	mux.HandleFunc("POST "+sources+"/{sourcePolicyId}/enablement", h.enable)
	mux.HandleFunc("DELETE "+sources+"/{sourcePolicyId}/enablement", h.disable)
	mux.HandleFunc("POST "+sources+"/{sourcePolicyId}/compliance-revisions", h.reviseCompliance)
	// Validation before registration (NEWS-002). It creates nothing, so it is
	// a POST that answers 200 and not 201; see collect.go.
	mux.HandleFunc("POST "+sources+"/validations", h.validateSource)

	// Harness-only (no BOM row): in the target FN-WRK-03 starts, feeds and
	// ends a run. The family is `acquisition-runs` so it never shadows
	// Workflow's `/v1/runs/{runId}`, which is a different aggregate. There is
	// no run listing: the repository has no List and gap G-02 is still open.
	mux.HandleFunc("POST "+runs, h.startRun)
	mux.HandleFunc("POST "+runs+"/{runId}/items", h.recordItem)
	mux.HandleFunc("POST "+runs+"/{runId}/completion", h.completeRun)
	mux.HandleFunc("POST "+runs+"/{runId}/failure", h.failRun)
	// One collection: start, read, record, end. The literal segment cannot
	// collide with a run_ identifier, and it is one segment where the item
	// routes are two, so the pattern is unambiguous.
	mux.HandleFunc("POST "+runs+"/collections", h.collect)
	return mux
}

// contextFor derives the verified tenant context for one request. Every failure
// is the same refusal to the caller: whether a principal was unverified, a
// membership was revoked or a tenant was suspended is not the client's business.
// The derivation and the collapse live in httpauth, so every context's adapter
// refuses identically and the property is proven once.
//
// The asserted tenant is returned alongside the context so that every use case
// receives it as the AssertedTenant it re-checks: the path is a claim, and the
// use case is where the claim meets the admitted scope.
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

// complianceBody is the promises a caller states. HasIssuedCredential is an
// assertion the operator makes and can be held to: not whether the source is
// paywalled, but whether it gave this platform a way in.
type complianceBody struct {
	FetchIntervalSeconds uint32    `json:"fetchIntervalSeconds"`
	RequestsPerHour      uint32    `json:"requestsPerHour"`
	UserAgent            string    `json:"userAgent"`
	RobotsAllowed        bool      `json:"robotsAllowed"`
	RobotsCheckedAt      time.Time `json:"robotsCheckedAt"`
	RequiresCredential   bool      `json:"requiresCredential"`
	HasIssuedCredential  bool      `json:"hasIssuedCredential"`
}

func (c complianceBody) input() application.ComplianceInput {
	return application.ComplianceInput{
		FetchIntervalSeconds: c.FetchIntervalSeconds, RequestsPerHour: c.RequestsPerHour,
		UserAgent: c.UserAgent, RobotsAllowed: c.RobotsAllowed, RobotsCheckedAt: c.RobotsCheckedAt,
		RequiresCredential: c.RequiresCredential, HasIssuedCredential: c.HasIssuedCredential,
	}
}

// registerRequest names no expected version: a create names no prior version.
type registerRequest struct {
	SourcePolicyId string         `json:"sourcePolicyId"`
	Key            string         `json:"key"`
	Method         string         `json:"method"`
	Endpoint       string         `json:"endpoint"`
	SourceType     string         `json:"sourceType"`
	Compliance     complianceBody `json:"compliance"`
}

type subscribeRequest struct {
	SourcePolicyId string `json:"sourcePolicyId"`
	DefinitionId   string `json:"definitionId"`
}

// versionRequest is the whole body of a guarded transition. A version of 0 is
// compared for equality like any other and is a deterministic conflict, never
// a wildcard.
type versionRequest struct {
	ExpectedVersion uint64 `json:"expectedVersion"`
}

type reviseComplianceRequest struct {
	ExpectedVersion uint64         `json:"expectedVersion"`
	Compliance      complianceBody `json:"compliance"`
}

// startRunRequest carries the policy in the body because it is the command's
// field, checked by the use case; a path segment the use case ignored would be
// a value nobody verified.
type startRunRequest struct {
	SourcePolicyId string `json:"sourcePolicyId"`
	RunId          string `json:"runId"`
	BatchLimit     uint32 `json:"batchLimit"`
}

// recordItemRequest carries the hash of exactly the bytes read, never the
// bytes. The raw item id is minted by the caller the way FN-WRK-03 would mint
// it, not typed by an operator.
type recordItemRequest struct {
	ExpectedVersion uint64    `json:"expectedVersion"`
	RawItemId       string    `json:"rawItemId"`
	SourceItemId    string    `json:"sourceItemId"`
	ContentHash     string    `json:"contentHash"`
	ObjectClass     string    `json:"objectClass"`
	FetchedAt       time.Time `json:"fetchedAt"`
}

type failRunRequest struct {
	ExpectedVersion uint64 `json:"expectedVersion"`
	Reason          string `json:"reason"`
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
		h.refuse(w, r, status, problemInvalidBody.Code, problemInvalidBody.Message, err)
		return false
	}
	if err := dec.Decode(new(struct{})); !errors.Is(err, io.EOF) {
		h.refuse(w, r, http.StatusBadRequest, problemInvalidBody.Code, problemInvalidBody.Message, errSecondDocument)
		return false
	}
	return true
}

var errSecondDocument = errors.New("the request body carries more than one document")

// --- source policy handlers ----------------------------------------------------

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	// The cursor is what the previous page said and nothing more: it is passed
	// back verbatim, never parsed, and it carries no tenant.
	page, err := h.svc.ListPolicies(r.Context(), tctx, asserted, application.PageRequest{
		Limit: atoiOrZero(r.URL.Query().Get("limit")), Cursor: r.URL.Query().Get("cursor"),
	})
	if err != nil {
		h.respond(w, r, tctx, http.StatusOK, nil, err, policyResource)
		return
	}
	h.respond(w, r, tctx, http.StatusOK, toListResponse(page), nil, policyResource)
}

// listDefinitions is the tenant-side catalogue read. The page bounds and the
// opaque cursor follow the inventory listing.
func (h *Handler) listDefinitions(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	page, err := h.svc.ListPlatformSources(r.Context(), tctx, asserted, application.PageRequest{
		Limit: atoiOrZero(r.URL.Query().Get("limit")), Cursor: r.URL.Query().Get("cursor"),
	})
	if err != nil {
		h.respond(w, r, tctx, http.StatusOK, nil, err, subscriptionResource)
		return
	}
	h.respond(w, r, tctx, http.StatusOK, toDefinitionListResponse(page), nil, subscriptionResource)
}

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body registerRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.RegisterPrivateSource(r.Context(), tctx, application.RegisterPrivateSourceCommand{
		AssertedTenant: asserted, SourcePolicyId: body.SourcePolicyId, Key: body.Key, Method: body.Method,
		Endpoint: body.Endpoint, SourceType: body.SourceType, Compliance: body.Compliance.input(),
	})
	h.respondPolicy(w, r, tctx, http.StatusCreated, res, err, policyResource)
}

func (h *Handler) subscribe(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body subscribeRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.Subscribe(r.Context(), tctx, application.SubscribeCommand{
		AssertedTenant: asserted, SourcePolicyId: body.SourcePolicyId, DefinitionId: body.DefinitionId,
	})
	h.respondPolicy(w, r, tctx, http.StatusCreated, res, err, subscriptionResource)
}

func (h *Handler) enable(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body versionRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.Enable(r.Context(), tctx, application.PolicyStateCommand{
		AssertedTenant: asserted, SourcePolicyId: r.PathValue("sourcePolicyId"), ExpectedVersion: body.ExpectedVersion,
	})
	h.respondPolicy(w, r, tctx, http.StatusOK, res, err, policyResource)
}

func (h *Handler) disable(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body versionRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.Disable(r.Context(), tctx, application.PolicyStateCommand{
		AssertedTenant: asserted, SourcePolicyId: r.PathValue("sourcePolicyId"), ExpectedVersion: body.ExpectedVersion,
	})
	h.respondPolicy(w, r, tctx, http.StatusOK, res, err, policyResource)
}

func (h *Handler) reviseCompliance(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body reviseComplianceRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.ReviseCompliance(r.Context(), tctx, application.ReviseComplianceCommand{
		AssertedTenant: asserted, SourcePolicyId: r.PathValue("sourcePolicyId"),
		ExpectedVersion: body.ExpectedVersion, Compliance: body.Compliance.input(),
	})
	h.respondPolicy(w, r, tctx, http.StatusOK, res, err, policyResource)
}

// --- run handlers --------------------------------------------------------------

func (h *Handler) startRun(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body startRunRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.StartRun(r.Context(), tctx, application.StartRunCommand{
		AssertedTenant: asserted, SourcePolicyId: body.SourcePolicyId, RunId: body.RunId, BatchLimit: body.BatchLimit,
	})
	// A run is a receipt of committed intent, not a claim that anything was
	// read: 202 after the atomic commit, as publication answers in Content.
	h.respondRun(w, r, tctx, http.StatusAccepted, res, err, runStartResource)
}

func (h *Handler) recordItem(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body recordItemRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.RecordItem(r.Context(), tctx, application.RecordItemCommand{
		AssertedTenant: asserted, RunId: r.PathValue("runId"), ExpectedVersion: body.ExpectedVersion,
		RawItemId: body.RawItemId, SourceItemId: body.SourceItemId, ContentHash: body.ContentHash,
		ObjectClass: body.ObjectClass, FetchedAt: body.FetchedAt,
	})
	h.respondRun(w, r, tctx, http.StatusOK, res, err, runResource)
}

func (h *Handler) completeRun(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	// The wire body has no reason field: with a closed contract a reason is
	// refused as an unknown field before the application can say "fail it
	// instead".
	var body versionRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.CompleteRun(r.Context(), tctx, application.FinishRunCommand{
		AssertedTenant: asserted, RunId: r.PathValue("runId"), ExpectedVersion: body.ExpectedVersion,
	})
	h.respondRun(w, r, tctx, http.StatusOK, res, err, runResource)
}

func (h *Handler) failRun(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body failRunRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.FailRun(r.Context(), tctx, application.FinishRunCommand{
		AssertedTenant: asserted, RunId: r.PathValue("runId"), ExpectedVersion: body.ExpectedVersion, Reason: body.Reason,
	})
	h.respondRun(w, r, tctx, http.StatusOK, res, err, runResource)
}

// atoiOrZero reads a small non-negative integer and answers 0 for anything
// else, so a limit is clamped by the use case rather than refused here.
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
