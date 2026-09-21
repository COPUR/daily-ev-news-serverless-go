// Package inbound maps HTTP requests onto Tenant Management's admission use
// case.
//
// It serves two route families that a composition root mounts separately. The
// bootstrap family (Routes) is the one route a browser reaches before it
// holds a tenant: session.tenant.select, BOM FN-API-10. The internal family
// (InternalRoutes) is the decision route another context's adapter calls,
// BOM FN-API-11, answering contracts/tenant-admission.v1.json; a root binds it
// to loopback or a private listener only, never behind the public edge.
//
// It translates and nothing else: it decodes a bounded, strict body or query,
// checks the principal the verifier attached, calls the use case, and maps
// the answer back. The tenant a caller names is the question asked, never the
// authority: what comes back is what admission decided, and both routes run
// the decision through the kernel before relaying it, so nothing the kernel
// would refuse ever leaves this context as a yes.
package inbound

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

const (
	// SessionTenantSelectionsPath is the bootstrap route a browser posts a
	// tenant selection to. It carries no tenant in the path: the caller has
	// none yet, which is why it is here.
	SessionTenantSelectionsPath = "/v1/session/tenant-selections"

	// InternalTenantAdmissionsPath is the decision route a consuming context
	// asks about one subject and one tenant.
	InternalTenantAdmissionsPath = "/v1/internal/tenant-admissions"

	// DefaultMaxBodyBytes bounds a request before anything is decoded. A
	// selection is three short strings, so the default is small.
	DefaultMaxBodyBytes int64 = 16 << 10

	// maxSubjectLength is the contract's bound on a subject
	// (contracts/tenant-admission.v1.json, subject.maxLength).
	maxSubjectLength = 200
)

// Handler serves the admission API.
type Handler struct {
	svc          *application.AdmissionService
	principals   httpauth.PrincipalSource
	admission    httpauth.AdmissionSource
	clock        sk.Clock
	log          *slog.Logger
	maxStaleness time.Duration
	maxBodyBytes int64
}

// Options configure a Handler. MaxStaleness bounds how old a decision may be
// when this transport relays it; it is minutes, not a session, and it has no
// default because a wrong bound here silently widens every other context's.
type Options struct {
	MaxStaleness time.Duration
	MaxBodyBytes int64
	Logger       *slog.Logger
}

// NewHandler wires the transport. The admission source is a port even though
// the use case is in the same process: the decision route relays whatever
// source it is given, so the guard that runs the answer through the kernel is
// proven against a source that lies, not only against the real one.
func NewHandler(svc *application.AdmissionService, principals httpauth.PrincipalSource, admission httpauth.AdmissionSource, clock sk.Clock, opts Options) (*Handler, error) {
	switch {
	case svc == nil:
		return nil, errors.New("inbound: no admission service")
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

// Routes returns the bootstrap family: the routes a principal reaches before
// it holds a tenant. Only the selection exists; the memberships list the
// surface design names has no use case yet and is not mounted, so it is a
// 404 and not a promise.
func (h *Handler) Routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+SessionTenantSelectionsPath, h.selectTenant)
	return mux
}

// InternalRoutes returns the decision family. A composition root mounts it
// on its own listener, never the public one.
func (h *Handler) InternalRoutes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+InternalTenantAdmissionsPath, h.decide)
	return mux
}

// --- request bodies ------------------------------------------------------------

// selectionRequest is the body of session.tenant.select. The contract is
// closed: a field nobody recognises is refused, not skipped.
type selectionRequest struct {
	TenantId string `json:"tenantId"`
	Nonce    string `json:"nonce"`
	Context  string `json:"context"`
}

// decode reads a bounded body and rejects unknown fields and trailing
// documents.
func (h *Handler) decode(w http.ResponseWriter, r *http.Request, into any) bool {
	return decodeStrict(w, r, into, h.maxBodyBytes, h.refuse)
}

// refuseFunc is how a handler answers a refusal. Both handlers in this
// package have one, and the decoder takes it rather than a handler, so the
// bounded strict decode is written once and neither family can drift into a
// laxer one.
type refuseFunc func(w http.ResponseWriter, r *http.Request, status int, p problem, cause error)

// decodeStrict reads a bounded body and rejects unknown fields and trailing
// documents. A body over the bound is 413; everything else the decoder
// refuses is 400, with the cause in the log and never in the answer.
func decodeStrict(w http.ResponseWriter, r *http.Request, into any, maxBodyBytes int64, refuse refuseFunc) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(into); err != nil {
		status, p := refuseWith("invalid_request_body")
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		refuse(w, r, status, p, err)
		return false
	}
	if err := dec.Decode(new(struct{})); !errors.Is(err, io.EOF) {
		status, p := refuseWith("invalid_request_body")
		refuse(w, r, status, p, errors.New("the request body carries more than one document"))
		return false
	}
	return true
}

// verifiedPrincipal reads the principal the verifier attached and refuses one
// it did not mark verified, before any port is touched. The platform fixture
// and a forged principal are the same 401.
func (h *Handler) verifiedPrincipal(w http.ResponseWriter, r *http.Request) (sk.Principal, bool) {
	principal, err := h.principals.Principal(r)
	if err == nil && (!principal.Verified || strings.TrimSpace(principal.Subject) == "") {
		err = application.ErrUnverifiedPrincipal
	}
	if err != nil {
		h.respond(w, r, 0, nil, err)
		return sk.Principal{}, false
	}
	return principal, true
}

// --- session.tenant.select ------------------------------------------------------

// selectTenant admits the verified principal to the tenant the body names,
// for the bounded context it names, and answers the selection result.
//
// The body's tenantId is the only tenant value read. A tenant header, if the
// edge or a proxy adds one, is not consulted (P-07). The decision is run
// through the kernel at this transport's clock before it is answered: a
// decision the service dated outside the staleness bound is refused here,
// not relayed to a browser that would present it later.
func (h *Handler) selectTenant(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.verifiedPrincipal(w, r)
	if !ok {
		return
	}
	var body selectionRequest
	if !h.decode(w, r, &body) {
		return
	}
	requested, err := domain.ParseRequestedTenant(body.TenantId)
	if err != nil {
		h.respond(w, r, 0, nil, err)
		return
	}
	nonce := strings.TrimSpace(body.Nonce)
	if nonce == "" || len(nonce) > application.MaxNonceLength {
		h.respond(w, r, 0, nil, application.ErrMalformedRequest)
		return
	}
	boundedContext, err := domain.ParseBoundedContext(body.Context)
	if err != nil {
		h.respond(w, r, 0, nil, err)
		return
	}

	decision, err := h.svc.AdmitActor(r.Context(), application.ActorAdmissionRequest{
		Actor:        principal,
		Requested:    requested,
		Context:      boundedContext,
		Nonce:        nonce,
		AssertedCell: domain.CellId(principal.Placement),
	})
	if err != nil {
		h.respond(w, r, 0, nil, err)
		return
	}
	if err := h.relayable(principal, decision, requested.String()); err != nil {
		h.respond(w, r, 0, nil, err)
		return
	}
	h.write(w, r, http.StatusOK, toSelectionResponse(decision))
}

// --- the FN-API-11 decision route ---------------------------------------------------

// decide answers whether one subject may act in one tenant, in the v1
// contract. The caller is another context's adapter, which verified the
// principal itself; this route trusts its private listener for that and
// re-checks everything else.
//
// The query is parsed in full before admission is asked, so a port is never
// consulted about a tenant that cannot exist. The decision that comes back is
// then run through the kernel exactly as the consumer will run it: a decision
// the kernel would refuse is refused here as one 403, never relayed.
func (h *Handler) decide(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	subject := strings.TrimSpace(query.Get("subject"))
	if subject == "" {
		h.respond(w, r, 0, nil, application.ErrUnverifiedPrincipal)
		return
	}
	if len(subject) > maxSubjectLength {
		h.respond(w, r, 0, nil, application.ErrMalformedRequest)
		return
	}
	requested, err := domain.ParseRequestedTenant(query.Get("tenant"))
	if err != nil {
		h.respond(w, r, 0, nil, err)
		return
	}

	// The consumer's principal is the subject it asked about. Its placement
	// does not travel on the contract, so no cell is asserted here; the
	// consumer's own kernel check holds the decision's placement against the
	// cell that served it.
	principal := sk.Principal{Subject: subject, Verified: true}
	decision, err := h.admission.Admit(r, principal, requested.String())
	if err != nil {
		h.respond(w, r, 0, nil, err)
		return
	}
	if err := h.relayable(principal, decision, requested.String()); err != nil {
		h.respond(w, r, 0, nil, err)
		return
	}
	h.write(w, r, http.StatusOK, toDecisionResponse(decision))
}

// relayable proves a decision is one the kernel accepts for this principal and
// this tenant, at this transport's clock. It is the guard both routes share:
// nothing is answered as admitted unless a TenantContext could be built from
// it, and unless that context lands in the tenant that was asked about.
func (h *Handler) relayable(principal sk.Principal, decision sk.AdmissionDecision, requestedTenant string) error {
	tctx, err := sk.NewTenantContext(principal, decision, h.clock.Now(), h.maxStaleness)
	if err != nil {
		return err
	}
	return tctx.AssertTenant(requestedTenant)
}
