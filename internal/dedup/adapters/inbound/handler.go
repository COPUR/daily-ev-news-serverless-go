package inbound

// The HTTP side of this package maps requests onto the Duplicate resolution use
// cases. It translates and nothing else: it decodes a bounded, strict request
// body, derives a verified tenant context, calls the application, and maps the
// answer back. It never touches a repository and holds no rule of its own — a
// decision made here would be invisible to every other entry point.
//
// Status: Proposed. The whole adapter is WP-1.6 harness material and G1
// candidate evidence (ADR-0024 decision 10, ADR-0033 decision 2). Its routes
// are named per operation in the design that produced it; the ones with no
// deployable in the bill of materials are harness-only and say so there.

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// DefaultMaxBodyBytes bounds a request before anything is decoded.
const DefaultMaxBodyBytes int64 = 512 << 10

// Handler serves the dedup API.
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
		return nil, errors.New("dedup inbound: no application service")
	case principals == nil:
		return nil, errors.New("dedup inbound: no principal source")
	case admission == nil:
		return nil, errors.New("dedup inbound: no admission source")
	case clock == nil:
		return nil, errors.New("dedup inbound: no clock")
	case opts.MaxStaleness <= 0:
		return nil, errors.New("dedup inbound: admission staleness bound must be positive")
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
//
// One sub-resource per transition on a proposal, so the verb is visible in the
// route pattern the log records rather than hidden in a body boolean. There is
// no GET /clusters/{clusterId}: no use case reads one cluster, so a detail view
// renders the list item it already holds.
func (h *Handler) Routes() *http.ServeMux {
	mux := http.NewServeMux()
	const base = "/v1/tenants/{tenantId}"

	mux.HandleFunc("POST "+base+"/dedup-runs", h.startRun)                                       // dedup.runs.start
	mux.HandleFunc("GET "+base+"/dedup-runs/{runId}", h.getRun)                                  // dedup.runs.get
	mux.HandleFunc("GET "+base+"/clusters", h.listClusters)                                      // dedup.clusters.list
	mux.HandleFunc("GET "+base+"/merge-proposals", h.listProposals)                              // dedup.proposals.list
	mux.HandleFunc("POST "+base+"/merge-proposals", h.proposeMerge)                              // dedup.proposals.propose
	mux.HandleFunc("POST "+base+"/merge-proposals/{proposalId}/confirmation", h.confirmProposal) // dedup.proposals.confirm
	mux.HandleFunc("POST "+base+"/merge-proposals/{proposalId}/rejection", h.rejectProposal)     // dedup.proposals.reject
	return mux
}

// contextFor derives the verified tenant context for one request. Every failure
// is the same refusal to the caller: whether a principal was unverified, a
// membership was revoked or a tenant was suspended is not the client's business.
// The derivation and the collapse live in httpauth, so every context's adapter
// refuses identically and the property is proven once.
//
// The path tenant is returned alongside the context as the assertion every use
// case re-checks against it. It is never the thing that selected the tenant.
func (h *Handler) contextFor(w http.ResponseWriter, r *http.Request) (sk.TenantContext, string, bool) {
	assertedTenant := r.PathValue("tenantId")
	tctx, refusal := httpauth.TenantContextFor(r, h.principals, h.admission, h.clock, h.maxStaleness, assertedTenant)
	if refusal != nil {
		h.refuse(w, r, refusal.Status, refusal.Code, refusal.Message, refusal, "")
		return sk.TenantContext{}, "", false
	}
	return tctx, assertedTenant, true
}

// --- request bodies ------------------------------------------------------------

// startRunRequest is CMD-DED-001's acceptance shape. ThresholdBits is a pointer
// because zero and absent differ: zero is a policy, absent is the default one.
// There is no expectedVersion (a create names no prior version) and no actorId
// (the command carries none).
type startRunRequest struct {
	RunId          string `json:"runId"`
	ThresholdBits  *int   `json:"thresholdBits"`
	CandidateLimit int    `json:"candidateLimit"`
}

// proposeMergeRequest records a model's suggestion. The model is mandatory
// provenance; the use case refuses its absence.
type proposeMergeRequest struct {
	ProposalId    string `json:"proposalId"`
	LeftId        string `json:"leftId"`
	LeftRevision  uint64 `json:"leftRevision"`
	RightId       string `json:"rightId"`
	RightRevision uint64 `json:"rightRevision"`
	Model         string `json:"model"`
	Rationale     string `json:"rationale"`
}

// emptyRequest is the closed contract of an answer: no expectedVersion, because
// a proposal has no version and the store refuses a second answer by state; no
// actorId, because the actor is the admitted subject.
type emptyRequest struct{}

// decode reads a bounded body and rejects unknown fields: contracts are closed,
// so a field nobody recognises is a mistake or an attack, not something to skip.
//
// allowEmpty accepts a request with no body at all, for the operations whose
// every field is optional. A truncated document is not an empty one and is
// still refused.
func (h *Handler) decode(w http.ResponseWriter, r *http.Request, into any, allowEmpty bool) bool {
	r.Body = http.MaxBytesReader(w, r.Body, h.maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(into); err != nil {
		if allowEmpty && errors.Is(err, io.EOF) {
			return true
		}
		status := http.StatusBadRequest
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		h.refuse(w, r, status, codeInvalidRequestBody, messageInvalidRequestBody, err, "")
		return false
	}
	if err := dec.Decode(new(struct{})); !errors.Is(err, io.EOF) {
		h.refuse(w, r, http.StatusBadRequest, codeInvalidRequestBody, messageInvalidRequestBody, errors.New("the request body carries more than one document"), "")
		return false
	}
	return true
}

// --- handlers ------------------------------------------------------------------

// startRun answers 201 with the terminal state of a synchronous pass. The
// target contract is a queued command answering 202; see the design note in
// Routes. A pass that stopped without deciding is answered as a refusal, not as
// a run body, and is readable afterwards only by the id the client named.
func (h *Handler) startRun(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body startRunRequest
	if !h.decode(w, r, &body, true) {
		return
	}
	cmd := application.RunDedupCommand{AssertedTenant: asserted, RunId: body.RunId, CandidateLimit: body.CandidateLimit}
	if body.ThresholdBits != nil {
		cmd.ThresholdBits, cmd.HasThreshold = *body.ThresholdBits, true
	}
	res, err := h.svc.RunDedup(r.Context(), tctx, cmd)
	if err != nil {
		h.refuseFor(w, r, tctx, runResource, err)
		return
	}
	h.write(w, r, http.StatusCreated, toRunResponse(res))
}

func (h *Handler) getRun(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	res, err := h.svc.GetRun(r.Context(), tctx, asserted, r.PathValue("runId"))
	if err != nil {
		h.refuseFor(w, r, tctx, runResource, err)
		return
	}
	h.write(w, r, http.StatusOK, toRunResponse(res))
}

func (h *Handler) listClusters(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	page, err := h.svc.ListClusters(r.Context(), tctx, asserted, pageRequest(r))
	if err != nil {
		h.refuseFor(w, r, tctx, runResource, err)
		return
	}
	h.write(w, r, http.StatusOK, toClusterListResponse(page))
}

func (h *Handler) listProposals(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	page, err := h.svc.ListProposals(r.Context(), tctx, asserted, pageRequest(r))
	if err != nil {
		h.refuseFor(w, r, tctx, proposalResource, err)
		return
	}
	h.write(w, r, http.StatusOK, toProposalListResponse(page))
}

// proposeMerge is the model gateway's act, taken over HTTP because the harness
// has no gateway. It records a suggestion; it merges nothing.
func (h *Handler) proposeMerge(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body proposeMergeRequest
	if !h.decode(w, r, &body, false) {
		return
	}
	res, err := h.svc.ProposeMerge(r.Context(), tctx, application.ProposeMergeCommand{
		AssertedTenant: asserted, ProposalId: body.ProposalId,
		LeftId: body.LeftId, LeftRevision: body.LeftRevision,
		RightId: body.RightId, RightRevision: body.RightRevision,
		Model: body.Model, Rationale: body.Rationale,
	})
	if err != nil {
		h.refuseFor(w, r, tctx, proposalResource, err)
		return
	}
	h.write(w, r, http.StatusCreated, toProposalResponse(res))
}

func (h *Handler) confirmProposal(w http.ResponseWriter, r *http.Request) {
	h.answerProposal(w, r, true)
}

func (h *Handler) rejectProposal(w http.ResponseWriter, r *http.Request) {
	h.answerProposal(w, r, false)
}

// answerProposal records a person's answer. Confirming records the answer only:
// no cluster is formed by a confirmation in this code, so nothing here says
// "merged".
func (h *Handler) answerProposal(w http.ResponseWriter, r *http.Request, confirm bool) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body emptyRequest
	if !h.decode(w, r, &body, true) {
		return
	}
	res, err := h.svc.AnswerProposal(r.Context(), tctx, application.AnswerProposalCommand{
		AssertedTenant: asserted, ProposalId: r.PathValue("proposalId"), Confirm: confirm,
	})
	if err != nil {
		h.refuseFor(w, r, tctx, answerResource, err)
		return
	}
	h.write(w, r, http.StatusOK, toProposalResponse(res))
}

// pageRequest reads the listing bounds. The limit is clamped by the use case,
// not trusted from here; the cursor passes through verbatim and is never
// interpreted by the transport.
func pageRequest(r *http.Request) application.PageRequest {
	q := r.URL.Query()
	return application.PageRequest{Limit: atoiOrZero(q.Get("limit")), Cursor: q.Get("cursor")}
}

// atoiOrZero parses a small non-negative decimal; anything else is zero, which
// the use case reads as "the default".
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
