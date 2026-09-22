// Package inbound maps HTTP requests onto the Newsletter use cases.
//
// It translates and nothing else: it decodes a bounded, strict request body,
// derives a verified tenant context, calls the application, and maps the answer
// back. It never touches a repository, and it holds no business rule — a
// decision about what readers receive made here would be invisible to every
// other entry point.
//
// Everything here is Proposed. The routes are the slice's tenant-addressable
// family (ADR-0022 decision 3, ADR-0033 decision 2); where a route diverges
// from the target API catalogue the surface document says so, and the
// synchronous create is harness-only: the target's build is a command onto a
// queue, and no Go type exists for it yet.
package inbound

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// DefaultMaxBodyBytes bounds a request before anything is decoded. It is
// larger than one version's body bound (application.MaxBodyBytes) so that an
// oversized version is normally refused as an invalid command at 400, and only
// a request that exceeds this bound is cut off at 413.
const DefaultMaxBodyBytes int64 = 512 << 10

// Handler serves the newsletter API.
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
//
// One command, one sub-resource: a rollback is not a version with a flag, an
// approval is singular because the aggregate holds one, and sending and
// archival are recorded lifecycle facts rather than verbs on the document.
func (h *Handler) Routes() *http.ServeMux {
	mux := http.NewServeMux()
	const base = "/v1/tenants/{tenantId}/newsletters"

	mux.HandleFunc("POST "+base, h.create) // harness-only; see the package comment
	mux.HandleFunc("GET "+base, h.list)
	mux.HandleFunc("GET "+base+"/{newsletterId}", h.get)
	mux.HandleFunc("GET "+base+"/{newsletterId}/versions/{number}", h.getVersion)
	mux.HandleFunc("POST "+base+"/{newsletterId}/versions", h.addVersion)
	mux.HandleFunc("POST "+base+"/{newsletterId}/rollbacks", h.rollBack)
	mux.HandleFunc("POST "+base+"/{newsletterId}/approval", h.approve)
	mux.HandleFunc("POST "+base+"/{newsletterId}/sending", h.markSent)
	mux.HandleFunc("POST "+base+"/{newsletterId}/archival", h.archive)
	return mux
}

// contextFor derives the verified tenant context for one request. Every failure
// is the same refusal to the caller: whether a principal was unverified, a
// membership was revoked or a tenant was suspended is not the client's business.
// The derivation and the collapse live in httpauth, so every context's adapter
// refuses identically and the property is proven once. The path tenant is
// handed on as the assertion every use case re-checks against the context.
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
// No command carries an actor: the actor is the admitted subject, so one
// person cannot record a decision as another and a worker cannot record one as
// a person (ADR-0025 decision 7). No command carries a tenant either.

type itemBody struct {
	ArticleId string `json:"articleId"`
	Revision  uint64 `json:"revision"`
}

type createRequest struct {
	NewsletterId string     `json:"newsletterId"`
	Title        string     `json:"title"`
	Body         string     `json:"body"`
	Items        []itemBody `json:"items"`
	Model        string     `json:"model"`
}

type addVersionRequest struct {
	ExpectedVersion uint64     `json:"expectedVersion"`
	Body            string     `json:"body"`
	Items           []itemBody `json:"items"`
	Model           string     `json:"model"`
}

type rollBackRequest struct {
	ExpectedVersion uint64 `json:"expectedVersion"`
	ToVersion       uint64 `json:"toVersion"`
}

type approveRequest struct {
	ExpectedVersion uint64     `json:"expectedVersion"`
	VersionNumber   uint64     `json:"versionNumber"`
	ContentHash     string     `json:"contentHash"`
	Items           []itemBody `json:"items"`
}

type versionRequest struct {
	ExpectedVersion uint64 `json:"expectedVersion"`
}

type archiveRequest struct {
	ExpectedVersion uint64 `json:"expectedVersion"`
	Reason          string `json:"reason"`
}

func toItemInputs(items []itemBody) []application.ItemInput {
	out := make([]application.ItemInput, 0, len(items))
	for _, item := range items {
		out = append(out, application.ItemInput{ArticleId: item.ArticleId, Revision: item.Revision})
	}
	return out
}

// errUnreadableBody is the cause every decoding failure is logged under. The
// decoder's own text can repeat a field name a caller wrote, so the cause is
// rebuilt from what the error says structurally and never from its message.
var errUnreadableBody = errors.New("inbound: the request body could not be read as this operation's contract")

func decodeCause(err error) error {
	var (
		tooLarge *http.MaxBytesError
		syntax   *json.SyntaxError
		typed    *json.UnmarshalTypeError
	)
	switch {
	case errors.As(err, &tooLarge):
		return fmt.Errorf("%w: the body exceeds the request bound of %d bytes", errUnreadableBody, tooLarge.Limit)
	case errors.As(err, &syntax):
		return fmt.Errorf("%w: syntax error at byte %d", errUnreadableBody, syntax.Offset)
	case errors.As(err, &typed):
		return fmt.Errorf("%w: field %s is not %s", errUnreadableBody, typed.Field, typed.Type)
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return fmt.Errorf("%w: the body is empty or truncated", errUnreadableBody)
	case strings.HasPrefix(err.Error(), "json: unknown field"):
		return fmt.Errorf("%w: the body names a field this contract does not have", errUnreadableBody)
	default:
		return errUnreadableBody
	}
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
		h.refuse(w, r, status, codeInvalidRequestBody, messageInvalidRequestBody, decodeCause(err))
		return false
	}
	if err := dec.Decode(new(struct{})); !errors.Is(err, io.EOF) {
		h.refuse(w, r, http.StatusBadRequest, codeInvalidRequestBody, messageSecondDocument, nil)
		return false
	}
	return true
}

// --- handlers ------------------------------------------------------------------

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body createRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.CreateNewsletter(r.Context(), tctx, application.CreateNewsletterCommand{
		AssertedTenant: asserted, NewsletterId: body.NewsletterId, Title: body.Title,
		Body: []byte(body.Body), Items: toItemInputs(body.Items), Model: body.Model,
	})
	// 201: a document and its version 1 are created in one call, and a
	// document never exists without a version.
	h.respondDocument(w, r, http.StatusCreated, res, err)
}

func (h *Handler) addVersion(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body addVersionRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.AddVersion(r.Context(), tctx, application.AddVersionCommand{
		AssertedTenant: asserted, NewsletterId: r.PathValue("newsletterId"), ExpectedVersion: body.ExpectedVersion,
		Body: []byte(body.Body), Items: toItemInputs(body.Items), Model: body.Model,
	})
	h.respondDocument(w, r, http.StatusCreated, res, err)
}

func (h *Handler) rollBack(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body rollBackRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.RollBack(r.Context(), tctx, application.RollBackCommand{
		AssertedTenant: asserted, NewsletterId: r.PathValue("newsletterId"),
		ExpectedVersion: body.ExpectedVersion, ToVersion: body.ToVersion,
	})
	// A rollback creates a version and never removes one, so it is a 201 too.
	h.respondDocument(w, r, http.StatusCreated, res, err)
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
		AssertedTenant: asserted, NewsletterId: r.PathValue("newsletterId"), ExpectedVersion: body.ExpectedVersion,
		VersionNumber: body.VersionNumber, ContentHash: body.ContentHash, Items: toItemInputs(body.Items),
	})
	h.respondDocument(w, r, http.StatusOK, res, err)
}

func (h *Handler) markSent(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body versionRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.MarkSent(r.Context(), tctx, application.MarkSentCommand{
		AssertedTenant: asserted, NewsletterId: r.PathValue("newsletterId"), ExpectedVersion: body.ExpectedVersion,
	})
	// 200, not 202: nothing is performed. Sending is recorded, not done; the
	// commit is complete when this answers.
	h.respondDocument(w, r, http.StatusOK, res, err)
}

func (h *Handler) archive(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body archiveRequest
	if !h.decode(w, r, &body) {
		return
	}
	res, err := h.svc.Archive(r.Context(), tctx, application.ArchiveCommand{
		AssertedTenant: asserted, NewsletterId: r.PathValue("newsletterId"),
		ExpectedVersion: body.ExpectedVersion, Reason: body.Reason,
	})
	h.respondDocument(w, r, http.StatusOK, res, err)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	res, err := h.svc.GetNewsletter(r.Context(), tctx, asserted, r.PathValue("newsletterId"))
	h.respondDocument(w, r, http.StatusOK, res, err)
}

func (h *Handler) getVersion(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	number := parseVersionNumber(r.PathValue("number"))
	version, body, err := h.svc.GetVersion(r.Context(), tctx, asserted, r.PathValue("newsletterId"), number)
	if err != nil {
		status, p := statusFor(err)
		// On a read, "no such version" is the only cause of invalid_version,
		// and a thing that does not exist is a 404: one code, two statuses.
		if p.Code == codeInvalidVersion {
			status = http.StatusNotFound
		}
		h.refuse(w, r, status, p.Code, p.Message, err)
		return
	}
	h.write(w, r, http.StatusOK, toVersionResponse(version, body))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	page, err := h.svc.ListNewsletters(r.Context(), tctx, asserted,
		application.PageRequest{Limit: atoiOrZero(query.Get("limit")), Cursor: query.Get("cursor")})
	if err != nil {
		h.respond(w, r, http.StatusOK, nil, err)
		return
	}
	h.respond(w, r, http.StatusOK, toListResponse(page), nil)
}

// parseVersionNumber reads a path segment as a version number. Anything that
// is not a plain decimal decodes as 0, which the aggregate refuses as a version
// that does not exist.
func parseVersionNumber(raw string) uint64 {
	n, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// atoiOrZero reads a page limit. Anything that is not a plain non-negative
// decimal decodes as 0, which the use case replaces with its default.
func atoiOrZero(raw string) int {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0
	}
	return n
}
