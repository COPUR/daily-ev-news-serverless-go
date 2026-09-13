// Package inbound maps HTTP requests onto Content and editorial use cases.
//
// It translates and nothing else: it decodes a bounded, strict request body,
// derives a verified tenant context, calls the application, and maps the answer
// back. It never touches a repository, and it holds no business rule — an
// editorial decision made here would be invisible to every other entry point.
package inbound

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// DefaultMaxBodyBytes bounds a request before anything is decoded.
const DefaultMaxBodyBytes int64 = 512 << 10

// PrincipalSource yields the verified principal for a request.
//
// The implementation reads what the token verifier or the API Gateway authorizer
// established — never a header the client could have written. An implementation
// that trusts a request header is the confused-deputy hole this interface exists
// to keep out of the handler.
type PrincipalSource interface {
	Principal(r *http.Request) (sk.Principal, error)
}

// AdmissionSource is the port to Tenant Management.
//
// requestedTenant says which admission question to ask; the returned decision is
// the answer, and the answer is the only source of tenant identity. A decision
// for a tenant the caller did not request is still checked, because the handler
// re-asserts the path value against the admitted context afterwards.
type AdmissionSource interface {
	Admit(r *http.Request, principal sk.Principal, requestedTenant string) (sk.AdmissionDecision, error)
}

// Handler serves the editorial API.
type Handler struct {
	svc          *application.Service
	principals   PrincipalSource
	admission    AdmissionSource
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
func NewHandler(svc *application.Service, principals PrincipalSource, admission AdmissionSource, clock sk.Clock, opts Options) (*Handler, error) {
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
	const base = "/v1/tenants/{tenantId}/articles"

	mux.HandleFunc("POST "+base, h.draft)
	mux.HandleFunc("GET "+base, h.list)
	mux.HandleFunc("GET "+base+"/{articleId}", h.get)
	mux.HandleFunc("POST "+base+"/{articleId}/revisions", h.revise)
	mux.HandleFunc("POST "+base+"/{articleId}/submit-for-review", h.submitForReview)
	mux.HandleFunc("POST "+base+"/{articleId}/rejection", h.reject)
	mux.HandleFunc("POST "+base+"/{articleId}/approval", h.approve)
	mux.HandleFunc("DELETE "+base+"/{articleId}/approval", h.withdrawApproval)
	mux.HandleFunc("POST "+base+"/{articleId}/publication", h.publish)
	mux.HandleFunc("POST "+base+"/{articleId}/archival", h.archive)
	mux.HandleFunc("POST "+base+"/{articleId}/enrichments", h.proposeEnrichment)
	return mux
}

// contextFor derives the verified tenant context for one request. Every failure
// is the same refusal to the caller: whether a principal was unverified, a
// membership was revoked or a tenant was suspended is not the client's business.
func (h *Handler) contextFor(w http.ResponseWriter, r *http.Request) (sk.TenantContext, string, bool) {
	assertedTenant := r.PathValue("tenantId")

	principal, err := h.principals.Principal(r)
	if err != nil {
		h.refuse(w, r, http.StatusUnauthorized, "unauthenticated", "the request carries no verified principal", err)
		return sk.TenantContext{}, "", false
	}
	decision, err := h.admission.Admit(r, principal, assertedTenant)
	if err != nil {
		h.refuse(w, r, http.StatusForbidden, "not_admitted", "the principal is not admitted to this tenant", err)
		return sk.TenantContext{}, "", false
	}
	tctx, err := sk.NewTenantContext(principal, decision, h.clock.Now(), h.maxStaleness)
	if err != nil {
		h.refuse(w, r, http.StatusForbidden, "not_admitted", "the principal is not admitted to this tenant", err)
		return sk.TenantContext{}, "", false
	}
	return tctx, assertedTenant, true
}

// --- request bodies ------------------------------------------------------------

type draftRequest struct {
	ArticleId string     `json:"articleId"`
	Headline  string     `json:"headline"`
	Body      string     `json:"body"`
	Locale    string     `json:"locale"`
	ActorId   string     `json:"actorId"`
	Model     *modelBody `json:"model"`
}

type reviseRequest struct {
	ExpectedVersion uint64     `json:"expectedVersion"`
	Headline        string     `json:"headline"`
	Body            string     `json:"body"`
	Locale          string     `json:"locale"`
	ActorId         string     `json:"actorId"`
	Model           *modelBody `json:"model"`
}

type actorRequest struct {
	ExpectedVersion uint64 `json:"expectedVersion"`
	ActorId         string `json:"actorId"`
	Reason          string `json:"reason"`
}

type approveRequest struct {
	ExpectedVersion uint64 `json:"expectedVersion"`
	Revision        uint64 `json:"revision"`
	ContentHash     string `json:"contentHash"`
	CoverAsset      string `json:"coverAsset"`
	ActorId         string `json:"actorId"`
}

type publishRequest struct {
	ExpectedVersion uint64    `json:"expectedVersion"`
	PublishAt       time.Time `json:"publishAt"`
	ActorId         string    `json:"actorId"`
}

type enrichmentRequest struct {
	ExpectedVersion uint64    `json:"expectedVersion"`
	Proposal        string    `json:"proposal"`
	Model           modelBody `json:"model"`
}

type modelBody struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Mode     string `json:"mode"`
}

func (m *modelBody) attribution() application.ModelAttribution {
	if m == nil {
		return application.ModelAttribution{}
	}
	return application.ModelAttribution{Provider: m.Provider, Model: m.Model, Mode: m.Mode}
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

// --- handlers ------------------------------------------------------------------

func (h *Handler) draft(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body draftRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.Draft(r.Context(), tctx, application.DraftCommand{
		AssertedTenant: asserted, ArticleId: body.ArticleId, Headline: body.Headline,
		Body: body.Body, Locale: body.Locale, ActorId: body.ActorId, Model: body.Model.attribution(),
	})
	h.respondArticle(w, r, http.StatusCreated, res, err)
}

func (h *Handler) revise(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body reviseRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.Revise(r.Context(), tctx, application.ReviseCommand{
		AssertedTenant: asserted, ArticleId: r.PathValue("articleId"), ExpectedVersion: body.ExpectedVersion,
		Headline: body.Headline, Body: body.Body, Locale: body.Locale, ActorId: body.ActorId,
		Model: body.Model.attribution(),
	})
	h.respondArticle(w, r, http.StatusOK, res, err)
}

func (h *Handler) submitForReview(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body actorRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.SubmitForReview(r.Context(), tctx, application.SubmitForReviewCommand{
		AssertedTenant: asserted, ArticleId: r.PathValue("articleId"),
		ExpectedVersion: body.ExpectedVersion, ActorId: body.ActorId,
	})
	h.respondArticle(w, r, http.StatusOK, res, err)
}

func (h *Handler) reject(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body actorRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.Reject(r.Context(), tctx, application.RejectCommand{
		AssertedTenant: asserted, ArticleId: r.PathValue("articleId"),
		ExpectedVersion: body.ExpectedVersion, ActorId: body.ActorId, Reason: body.Reason,
	})
	h.respondArticle(w, r, http.StatusOK, res, err)
}

func (h *Handler) approve(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body approveRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.Approve(r.Context(), tctx, application.ApproveCommand{
		AssertedTenant: asserted, ArticleId: r.PathValue("articleId"), ExpectedVersion: body.ExpectedVersion,
		Revision: body.Revision, ContentHash: body.ContentHash, CoverAsset: body.CoverAsset, ActorId: body.ActorId,
	})
	h.respondArticle(w, r, http.StatusOK, res, err)
}

func (h *Handler) withdrawApproval(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body actorRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.WithdrawApproval(r.Context(), tctx, application.WithdrawApprovalCommand{
		AssertedTenant: asserted, ArticleId: r.PathValue("articleId"),
		ExpectedVersion: body.ExpectedVersion, ActorId: body.ActorId,
	})
	h.respondArticle(w, r, http.StatusOK, res, err)
}

func (h *Handler) publish(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body publishRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.Publish(r.Context(), tctx, application.PublishCommand{
		AssertedTenant: asserted, ArticleId: r.PathValue("articleId"),
		ExpectedVersion: body.ExpectedVersion, PublishAt: body.PublishAt, ActorId: body.ActorId,
	})
	// Publication is an irreversible external effect, so the response is a
	// receipt of the committed intent rather than a claim about the outside
	// world: 202 after the atomic commit.
	h.respondArticle(w, r, http.StatusAccepted, res, err)
}

func (h *Handler) archive(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body actorRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.Archive(r.Context(), tctx, application.ArchiveCommand{
		AssertedTenant: asserted, ArticleId: r.PathValue("articleId"),
		ExpectedVersion: body.ExpectedVersion, ActorId: body.ActorId,
	})
	h.respondArticle(w, r, http.StatusOK, res, err)
}

func (h *Handler) proposeEnrichment(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body enrichmentRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.ProposeEnrichment(r.Context(), tctx, application.ProposeEnrichmentCommand{
		AssertedTenant: asserted, ArticleId: r.PathValue("articleId"), ExpectedVersion: body.ExpectedVersion,
		Proposal: body.Proposal, Model: body.Model.attribution(),
	})
	h.respondArticle(w, r, http.StatusOK, res, err)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	view, err := h.svc.GetArticle(r.Context(), tctx, asserted, r.PathValue("articleId"))
	if err != nil {
		h.respond(w, r, http.StatusOK, nil, err)
		return
	}
	h.write(w, r, http.StatusOK, toArticleViewResponse(view))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	page, err := h.svc.ListByState(r.Context(), tctx, asserted, r.URL.Query().Get("state"),
		application.PageRequest{Limit: atoiOrZero(r.URL.Query().Get("limit")), Cursor: r.URL.Query().Get("cursor")})
	if err != nil {
		h.respond(w, r, http.StatusOK, nil, err)
		return
	}
	h.respond(w, r, http.StatusOK, toListResponse(page), nil)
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

type listResponse struct {
	Items      []summaryResponse `json:"items"`
	NextCursor string            `json:"nextCursor,omitempty"`
}

type summaryResponse struct {
	ArticleId       string `json:"articleId"`
	Headline        string `json:"headline"`
	Locale          string `json:"locale"`
	State           string `json:"state"`
	Version         uint64 `json:"version"`
	CurrentRevision uint64 `json:"currentRevision"`
	ContentHash     string `json:"contentHash"`
}

func toListResponse(page application.SummaryPage) listResponse {
	out := listResponse{Items: make([]summaryResponse, 0, len(page.Items)), NextCursor: page.NextCursor}
	for _, item := range page.Items {
		out.Items = append(out.Items, summaryResponse{
			ArticleId: item.Id.String(), Headline: item.Headline.String(), Locale: item.Locale.String(),
			State: item.State.String(), Version: item.Version.Uint(),
			CurrentRevision: item.CurrentRevision.Uint(), ContentHash: item.ContentHash.String(),
		})
	}
	return out
}
