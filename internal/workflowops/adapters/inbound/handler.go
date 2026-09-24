// Package inbound maps HTTP requests onto the Workflow operations use cases.
//
// It translates and nothing else: it decodes a bounded, strict request body,
// derives a verified tenant context, calls the application, and maps the answer
// back. It never touches a repository, and it holds no rule of its own about a
// run — a decision made here would be invisible to every other entry point,
// and the process manager's rules live in its aggregate.
//
// Status: Proposed. The whole adapter is harness material for the local
// operator console (ADR-0033) and candidate gate evidence; nothing here is
// deployed. Its routes are named per operation in the design that produced
// it. The ones that answer FN-API-08 `operations-api` are runs.start,
// runs.get, runs.retry-stage and the two proposed recovery operations
// (resumption, abandonment); runs.list serves gap G-41 from the context's own
// repository. The remaining four — a person failing a run, and the three
// machine reports that begin, complete and fail a stage — are harness-only: in
// the target they are the pipeline starter's and the Step Functions command
// adapter's acts, and no HTTP operation exists for them. They are mounted so a
// developer can step a run by hand exactly as test/pipeline's drive loop does.
package inbound

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/cursor"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/application"
)

// DefaultMaxBodyBytes bounds a request before anything is decoded.
const DefaultMaxBodyBytes int64 = 512 << 10

// Handler serves the Workflow operations API.
type Handler struct {
	svc          *application.Service
	principals   httpauth.PrincipalSource
	admission    httpauth.AdmissionSource
	clock        sk.Clock
	cursors      *cursor.Sealer
	log          *slog.Logger
	maxStaleness time.Duration
	maxBodyBytes int64
}

// Options configure a Handler. MaxStaleness bounds how long an admission
// decision may be reused; it is minutes, not a session.
//
// CursorKeys is required: runs.list hands out no cursor it cannot sign
// (NFR-CAP-009, DKP-17), so a composition without a key ring does not start
// rather than serving raw sort keys.
type Options struct {
	MaxStaleness time.Duration
	MaxBodyBytes int64
	Logger       *slog.Logger
	CursorKeys   cursor.KeyRing
}

// NewHandler wires the transport. Nothing request-, user-, tenant- or
// secret-specific is held on the Handler: one Handler serves every tenant.
func NewHandler(svc *application.Service, principals httpauth.PrincipalSource, admission httpauth.AdmissionSource, clock sk.Clock, opts Options) (*Handler, error) {
	switch {
	case svc == nil:
		return nil, errors.New("workflowops inbound: no application service")
	case principals == nil:
		return nil, errors.New("workflowops inbound: no principal source")
	case admission == nil:
		return nil, errors.New("workflowops inbound: no admission source")
	case clock == nil:
		return nil, errors.New("workflowops inbound: no clock")
	case opts.MaxStaleness <= 0:
		return nil, errors.New("workflowops inbound: admission staleness bound must be positive")
	case opts.CursorKeys == nil:
		return nil, errors.New("workflowops inbound: no cursor key ring")
	}
	cursors, err := cursor.NewSealer(opts.CursorKeys)
	if err != nil {
		return nil, errors.New("workflowops inbound: the cursor key ring has no usable signing key")
	}
	if opts.MaxBodyBytes <= 0 {
		opts.MaxBodyBytes = DefaultMaxBodyBytes
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	return &Handler{
		svc: svc, principals: principals, admission: admission, clock: clock, cursors: cursors,
		log: opts.Logger, maxStaleness: opts.MaxStaleness, maxBodyBytes: opts.MaxBodyBytes,
	}, nil
}

// Routes returns the mux. The tenant appears in the path because the API is
// addressable per tenant; it is an assertion checked against the admitted
// context, never the thing that selects the tenant.
//
// One sub-resource per transition on a run, so the verb is visible in the route
// pattern the log records rather than hidden in a body field. The status each
// answers follows the command's effect: 202 where the run is left with work
// outstanding and the outcome arrives later as a fact (EVT-WFL-001/002), 200
// where the command's own effect is the whole effect.
func (h *Handler) Routes() *http.ServeMux {
	mux := http.NewServeMux()
	const runs = "/v1/tenants/{tenantId}/runs"
	const run = runs + "/{runId}"

	mux.HandleFunc("POST "+runs, h.startRun)                          // runs.start (202)
	mux.HandleFunc("GET "+runs, h.listRuns)                           // runs.list (gap G-41)
	mux.HandleFunc("GET "+run, h.getRun)                              // runs.get
	mux.HandleFunc("POST "+run+"/stage-retries", h.retryStage)        // runs.retry-stage (202)
	mux.HandleFunc("POST "+run+"/resumption", h.resumeRun)            // runs.resume — proposed (202)
	mux.HandleFunc("POST "+run+"/abandonment", h.abandonRun)          // runs.abandon — proposed
	mux.HandleFunc("POST "+run+"/failure", h.failRun)                 // harness-only
	mux.HandleFunc("POST "+run+"/stage-attempts", h.beginStage)       // harness-only (202)
	mux.HandleFunc("POST "+run+"/stage-completions", h.completeStage) // harness-only
	mux.HandleFunc("POST "+run+"/stage-failures", h.failStage)        // harness-only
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

// startRunRequest is runs.start's closed contract. The idempotency key is
// required and is the caller's: only the caller knows whether two requests are
// the same intent. The run id is optional; when absent the use case mints one,
// and the console never offers the field. There is no expectedVersion, because
// a create names no prior version.
//
// The catalogue carries the key as an Idempotency-Key header; the command
// struct takes it as a field, and so does this body. Reported as a divergence,
// not resolved here.
type startRunRequest struct {
	IdempotencyKey string `json:"idempotencyKey"`
	RunId          string `json:"runId"`
}

// versionRequest is the closed contract of a command that names only the
// version the caller read: retry, resume, begin and complete. Zero is
// "unchecked" at the use case; the console always sends the version it read,
// and a repeated retry is refused by the version it names rather than by an
// idempotency key it does not carry.
//
// There is no actorId: the actor is the admitted subject, never a body field
// (ADR-0027 decision 8).
type versionRequest struct {
	ExpectedVersion uint64 `json:"expectedVersion"`
}

// reasonRequest is the closed contract of a command that records why: the
// reason is required when a stage or a run fails and optional when a run is
// abandoned, and the aggregate is what enforces which.
type reasonRequest struct {
	ExpectedVersion uint64 `json:"expectedVersion"`
	Reason          string `json:"reason"`
}

// The causes a decoder failure is classified into. They are fixed so the log
// never carries a fragment of the body: the decoder's own errors name the
// unknown field or quote the offending character, and either is body text.
var (
	errBodyEmpty          = errors.New("the request carries no body")
	errBodyTruncated      = errors.New("the request body ended before the document did")
	errBodyMalformed      = errors.New("the request body is not a JSON document")
	errBodyUnknownField   = errors.New("the request body carries a field this operation's contract does not name")
	errBodyWrongType      = errors.New("a field in the request body has the wrong type")
	errBodyTooLarge       = errors.New("the request body exceeds the bound")
	errBodySecondDocument = errors.New("the request body carries more than one document")
)

// decodeCause maps a decoder error to a status and a fixed cause.
func decodeCause(err error) (int, error) {
	var tooLarge *http.MaxBytesError
	var syntax *json.SyntaxError
	var wrongType *json.UnmarshalTypeError
	switch {
	case errors.As(err, &tooLarge):
		return http.StatusRequestEntityTooLarge, errBodyTooLarge
	case errors.Is(err, io.EOF):
		return http.StatusBadRequest, errBodyEmpty
	case errors.Is(err, io.ErrUnexpectedEOF):
		return http.StatusBadRequest, errBodyTruncated
	case errors.As(err, &syntax):
		return http.StatusBadRequest, errBodyMalformed
	case errors.As(err, &wrongType):
		return http.StatusBadRequest, errBodyWrongType
	case strings.HasPrefix(err.Error(), "json: unknown field"):
		return http.StatusBadRequest, errBodyUnknownField
	}
	return http.StatusBadRequest, errBodyMalformed
}

// decode reads a bounded body and rejects unknown fields: contracts are closed,
// so a field nobody recognises is a mistake or an attack, not something to skip.
// A body is required on every command: an absent one is refused rather than
// read as "every field at its zero value".
func (h *Handler) decode(w http.ResponseWriter, r *http.Request, into any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, h.maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(into); err != nil {
		status, cause := decodeCause(err)
		h.refuse(w, r, status, codeInvalidRequestBody, messageInvalidRequestBody, cause, "")
		return false
	}
	if err := dec.Decode(new(struct{})); !errors.Is(err, io.EOF) {
		h.refuse(w, r, http.StatusBadRequest, codeInvalidRequestBody, messageInvalidRequestBody, errBodySecondDocument, "")
		return false
	}
	return true
}

// --- handlers ------------------------------------------------------------------

// startRun admits a run, or returns the run an earlier identical request
// already started, with reused set. Both are 202: a run is admitted and has
// done nothing, and its acceptance fact is local (ADR-0027 decision 9).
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
		AssertedTenant: asserted, RunId: body.RunId, IdempotencyKey: body.IdempotencyKey,
	})
	h.respondRun(w, r, tctx, http.StatusAccepted, res, err)
}

func (h *Handler) getRun(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	res, err := h.svc.GetRun(r.Context(), tctx, asserted, r.PathValue("runId"))
	h.respondRun(w, r, tctx, http.StatusOK, res, err)
}

// runsListing names the runs.list query in every cursor it issues, so a
// cursor from another listing never opens here. The listing has no filter, so
// the binding is the listing and the admitted scope alone.
var runsListing = cursor.Binding{Listing: "workflowops.runs.list"}

// listRuns pages a tenant's runs in sort-key order. There is no state filter:
// the port's page request is a limit and a cursor, so a "needs a person" inbox
// is a client-side filter over pages, not a query. A tenant with no runs gets an
// empty page, never a not-found.
//
// The cursor a caller sees is sealed (NFR-CAP-009, DKP-17): the store's own
// cursor, the runs index sort key, never leaves this adapter as it is. An
// incoming cursor is opened under the admitted scope before the use case is
// called, so one issued to another tenant or listing, signed by a retired key,
// forged or truncated is refused as invalid_request and never reaches the
// store.
func (h *Handler) listRuns(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	page := pageRequest(r)
	if page.Cursor != "" {
		opened, err := h.cursors.Open(tctx.Scope(), runsListing, page.Cursor)
		if err != nil {
			// The cursor's own error names its code and never the token, so it
			// is safe to carry into the log.
			h.refuseFor(w, r, tctx, &application.Error{Code: application.CodeInvalidCommand, Detail: "the page cursor does not open for this tenant and listing: " + err.Error()})
			return
		}
		page.Cursor = string(opened)
	}
	runs, err := h.svc.ListRuns(r.Context(), tctx, asserted, page)
	if err != nil {
		h.refuseFor(w, r, tctx, err)
		return
	}
	next := ""
	if runs.NextCursor != "" {
		next, err = h.cursors.Seal(tctx.Scope(), runsListing, []byte(runs.NextCursor))
		if err != nil {
			h.refuseFor(w, r, tctx, err)
			return
		}
	}
	h.write(w, r, http.StatusOK, toRunListResponse(runs, next))
}

// runUseCase is the shared shape of every state-changing use case on a named
// run, so the handlers below differ only in the contract they decode, the
// status they answer and the use case they call.
type runUseCase func(context.Context, sk.TenantContext, application.RunCommand) (application.RunResult, error)

// versioned serves a command whose closed contract is versionRequest.
func (h *Handler) versioned(w http.ResponseWriter, r *http.Request, status int, use runUseCase) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body versionRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := use(r.Context(), tctx, application.RunCommand{
		AssertedTenant: asserted, RunId: r.PathValue("runId"), ExpectedVersion: body.ExpectedVersion,
	})
	h.respondRun(w, r, tctx, status, res, err)
}

// reasoned serves a command whose closed contract is reasonRequest.
func (h *Handler) reasoned(w http.ResponseWriter, r *http.Request, status int, use runUseCase) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body reasonRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := use(r.Context(), tctx, application.RunCommand{
		AssertedTenant: asserted, RunId: r.PathValue("runId"), ExpectedVersion: body.ExpectedVersion, Reason: body.Reason,
	})
	h.respondRun(w, r, tctx, status, res, err)
}

// retryStage begins a stalled stage again. 202: the retry delegates to Begin and
// leaves the run RUNNING with the stage's work outstanding. The DIA row asks for
// a failed stage identity, an actor, a reason and an idempotency key; the use
// case takes none of them — the stage is the run's current stage and the
// expected version is what makes a repeated retry refuse. Reported as a
// divergence.
func (h *Handler) retryStage(w http.ResponseWriter, r *http.Request) {
	h.versioned(w, r, http.StatusAccepted, h.svc.RetryStage)
}

// resumeRun restarts a run resting at REVIEW. The person is the admitted
// subject; a system principal is refused by the use case.
func (h *Handler) resumeRun(w http.ResponseWriter, r *http.Request) {
	h.versioned(w, r, http.StatusAccepted, h.svc.ResumeRun)
}

// abandonRun ends a run because a person decided to. It is not failure: a
// separate state and a separate outcome on the termination fact. 200: the
// command's own effect is the whole effect.
func (h *Handler) abandonRun(w http.ResponseWriter, r *http.Request) {
	h.reasoned(w, r, http.StatusOK, h.svc.AbandonRun)
}

// failRun records a run as failed for a reason. Harness-only: no target
// operation names a person failing a run; in the target, failure is reported by
// the pipeline starter. The console offers it as an incident record, distinct
// from abandoning.
func (h *Handler) failRun(w http.ResponseWriter, r *http.Request) {
	h.reasoned(w, r, http.StatusOK, h.svc.FailRun)
}

// beginStage starts work on the run's current stage. Harness-only: in the
// target this is the pipeline starter's act, never an operator's over HTTP. A
// second begin on a running run is refused, not absorbed.
func (h *Handler) beginStage(w http.ResponseWriter, r *http.Request) {
	h.versioned(w, r, http.StatusAccepted, h.svc.BeginStage)
}

// completeStage is the machine's report that a stage finished. Harness-only.
// Arriving at REVIEW rests the run in AWAITING_REVIEW by the pipeline's own
// shape; arriving past ASSEMBLE completes it.
func (h *Handler) completeStage(w http.ResponseWriter, r *http.Request) {
	h.versioned(w, r, http.StatusOK, h.svc.CompleteStage)
}

// failStage is the machine's report that an attempt failed. Harness-only. With
// attempts left the run stalls; with the budget spent it is failed here rather
// than left stalled.
func (h *Handler) failStage(w http.ResponseWriter, r *http.Request) {
	h.reasoned(w, r, http.StatusOK, h.svc.FailStage)
}

// pageRequest reads the listing bounds. The limit is clamped by the use case,
// not trusted from here; the cursor is the sealed token, which listRuns opens
// before the use case sees it.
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
