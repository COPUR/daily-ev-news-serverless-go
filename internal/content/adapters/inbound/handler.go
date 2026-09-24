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
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/cursor"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// DefaultMaxBodyBytes bounds a request before anything is decoded.
const DefaultMaxBodyBytes int64 = 512 << 10

// Handler serves the editorial API.
type Handler struct {
	svc          *application.Service
	principals   PrincipalSource
	admission    AdmissionSource
	clock        sk.Clock
	cursors      *cursor.Sealer
	log          *slog.Logger
	maxStaleness time.Duration
	maxBodyBytes int64
}

// Options configure a Handler. MaxStaleness bounds how long an admission
// decision may be reused; it is minutes, not a session.
//
// CursorKeys is required: the listing hands out no cursor it cannot sign
// (NFR-CAP-009, DKP-17), so a composition root without a key ring does not
// start rather than serving raw sort keys.
type Options struct {
	MaxStaleness time.Duration
	MaxBodyBytes int64
	Logger       *slog.Logger
	CursorKeys   cursor.KeyRing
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
	case opts.CursorKeys == nil:
		return nil, errors.New("inbound: no cursor key ring")
	}
	cursors, err := cursor.NewSealer(opts.CursorKeys)
	if err != nil {
		return nil, errors.New("inbound: the cursor key ring has no usable signing key")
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
// The derivation and the collapse live in httpauth, so every context's adapter
// refuses identically and the property is proven once.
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
// No body names its actor. The actor is the admitted subject the use case takes
// from the tenant context, and a body carrying an actorId is refused as an
// unknown field rather than ignored: a caller that believes it chose the actor
// should learn that it did not.

type draftRequest struct {
	ArticleId string     `json:"articleId"`
	Headline  string     `json:"headline"`
	Body      string     `json:"body"`
	Locale    string     `json:"locale"`
	Model     *modelBody `json:"model"`
}

type reviseRequest struct {
	ExpectedVersion uint64     `json:"expectedVersion"`
	Headline        string     `json:"headline"`
	Body            string     `json:"body"`
	Locale          string     `json:"locale"`
	Model           *modelBody `json:"model"`
}

type decisionRequest struct {
	ExpectedVersion uint64 `json:"expectedVersion"`
	Reason          string `json:"reason"`
}

type approveRequest struct {
	ExpectedVersion uint64 `json:"expectedVersion"`
	Revision        uint64 `json:"revision"`
	ContentHash     string `json:"contentHash"`
	CoverAsset      string `json:"coverAsset"`
}

type publishRequest struct {
	ExpectedVersion uint64    `json:"expectedVersion"`
	PublishAt       time.Time `json:"publishAt"`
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
		Body: body.Body, Locale: body.Locale, Model: body.Model.attribution(),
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
		Headline: body.Headline, Body: body.Body, Locale: body.Locale,
		Model: body.Model.attribution(),
	})
	h.respondArticle(w, r, http.StatusOK, res, err)
}

func (h *Handler) submitForReview(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body decisionRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.SubmitForReview(r.Context(), tctx, application.SubmitForReviewCommand{
		AssertedTenant: asserted, ArticleId: r.PathValue("articleId"),
		ExpectedVersion: body.ExpectedVersion,
	})
	h.respondArticle(w, r, http.StatusOK, res, err)
}

func (h *Handler) reject(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body decisionRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.Reject(r.Context(), tctx, application.RejectCommand{
		AssertedTenant: asserted, ArticleId: r.PathValue("articleId"),
		ExpectedVersion: body.ExpectedVersion, Reason: body.Reason,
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
		Revision: body.Revision, ContentHash: body.ContentHash, CoverAsset: body.CoverAsset,
	})
	h.respondArticle(w, r, http.StatusOK, res, err)
}

func (h *Handler) withdrawApproval(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body decisionRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.WithdrawApproval(r.Context(), tctx, application.WithdrawApprovalCommand{
		AssertedTenant: asserted, ArticleId: r.PathValue("articleId"),
		ExpectedVersion: body.ExpectedVersion,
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
		ExpectedVersion: body.ExpectedVersion, PublishAt: body.PublishAt,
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
	var body decisionRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.Archive(r.Context(), tctx, application.ArchiveCommand{
		AssertedTenant: asserted, ArticleId: r.PathValue("articleId"),
		ExpectedVersion: body.ExpectedVersion,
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

// articlesListing names the articles.list query in every cursor it issues, so
// a cursor from another listing never opens here.
const articlesListing = "content.articles.list"

// list pages the articles in one editorial state.
//
// The cursor a caller sees is sealed (NFR-CAP-009, DKP-17): the repository's
// own cursor, a sort key, never leaves this adapter as it is. An incoming
// cursor is opened under the admitted scope and the requested state before
// the use case is called, so a cursor issued to another tenant, for another
// state, signed by a retired key, forged or truncated is refused as
// invalid_request and never reaches the repository. The page size is not
// bound: a caller may change it between pages.
func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	state := query.Get("state")
	binding := cursor.Binding{Listing: articlesListing, Filter: []string{state}}
	inner := ""
	if presented := query.Get("cursor"); presented != "" {
		opened, err := h.cursors.Open(tctx.Scope(), binding, presented)
		if err != nil {
			status, p := statusFor(application.ErrInvalidCommand)
			h.refuse(w, r, status, p.Code, p.Message, err)
			return
		}
		inner = string(opened)
	}
	page, err := h.svc.ListByState(r.Context(), tctx, asserted, state,
		application.PageRequest{Limit: atoiOrZero(query.Get("limit")), Cursor: inner})
	if err != nil {
		h.respond(w, r, http.StatusOK, nil, err)
		return
	}
	next := ""
	if page.NextCursor != "" {
		next, err = h.cursors.Seal(tctx.Scope(), binding, []byte(page.NextCursor))
		if err != nil {
			status, p := statusFor(application.ErrMisconfigured)
			h.refuse(w, r, status, p.Code, p.Message, err)
			return
		}
	}
	h.respond(w, r, http.StatusOK, toListResponse(page, next), nil)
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

// toListResponse maps a page. nextCursor is the sealed token, never the
// repository's cursor.
func toListResponse(page application.SummaryPage, nextCursor string) listResponse {
	out := listResponse{Items: make([]summaryResponse, 0, len(page.Items)), NextCursor: nextCursor}
	for _, item := range page.Items {
		out.Items = append(out.Items, summaryResponse{
			ArticleId: item.Id.String(), Headline: item.Headline.String(), Locale: item.Locale.String(),
			State: item.State.String(), Version: item.Version.Uint(),
			CurrentRevision: item.CurrentRevision.Uint(), ContentHash: item.ContentHash.String(),
		})
	}
	return out
}
