package inbound

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The platform family is FN-API-12A `platform-source-api`: the platform
// reference plane of DIA-041, a separate deployable and role that reads the
// platform reference table and cannot reach a tenant table. It is a second
// handler in this package rather than a second package because the wire
// vocabulary and the refusal set are this context's; the deployable boundary
// is the composition root's, which mounts one handler or the other.
//
// Only `platform.sources.list` is served. `platform.sources.change`
// (CMD-ACQ-003) has no use case yet, and a definition is still put into the
// store by platform administration outside any route.
//
// There is no HTTP path to a platform-scoped context for a human: httpauth
// derives tenant contexts only, and the shared kernel's sole platform-scoped
// constructor is NewSystemTenantContext for an allowlisted service. The
// family therefore answers only when its composition root hands it a
// PlatformContextSource; with none wired, which is every deployable's
// default until the platform operator's client and grant exist, it refuses
// every request as not_admitted.

// PlatformContextSource yields the system context a platform request acts
// under. The one implementation today is the local console, which builds a
// context in process for an allowlisted service.
type PlatformContextSource interface {
	PlatformContext(r *http.Request, principal sk.Principal) (sk.TenantContext, error)
}

// PlatformSourcesPath is the catalogue route of `platform-source-api`.
const PlatformSourcesPath = "/v1/platform/sources"

// PlatformHandler serves the platform family.
type PlatformHandler struct {
	svc        *application.Service
	principals httpauth.PrincipalSource
	contexts   PlatformContextSource
	clock      sk.Clock
	log        *slog.Logger
}

// PlatformOptions configure a PlatformHandler. Contexts is nil in every
// deployable; only a harness sets it.
type PlatformOptions struct {
	Contexts PlatformContextSource
	Logger   *slog.Logger
}

var (
	errPlatformRouteUnwired      = errors.New("inbound: the platform routes have no context source; they answer only where a composition root wires one")
	errNotASystemPlatformContext = errors.New("inbound: the platform context source yielded something other than a system context under the platform scope")
	problemUnauthenticated       = problem{httpauth.CodeUnauthenticated, "the request carries no verified principal"}
)

// NewPlatformHandler wires the platform family. The operator's credential is
// still verified before the context source is asked, so the seam never sees
// an unverified principal.
func NewPlatformHandler(svc *application.Service, principals httpauth.PrincipalSource, clock sk.Clock, opts PlatformOptions) (*PlatformHandler, error) {
	switch {
	case svc == nil:
		return nil, errors.New("inbound: no application service")
	case principals == nil:
		return nil, errors.New("inbound: no principal source")
	case clock == nil:
		return nil, errors.New("inbound: no clock")
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	return &PlatformHandler{svc: svc, principals: principals, contexts: opts.Contexts, clock: clock, log: opts.Logger}, nil
}

// Routes returns the mux for the platform family.
func (h *PlatformHandler) Routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+PlatformSourcesPath, h.list)
	return mux
}

// platformContextFor verifies the principal, then asks the seam, then checks
// that what came back is a system context in the platform scope. Each step
// refuses on its own; none trusts the previous one.
func (h *PlatformHandler) platformContextFor(w http.ResponseWriter, r *http.Request) (sk.TenantContext, bool) {
	principal, err := h.principals.Principal(r)
	if err != nil {
		h.refuse(w, r, http.StatusUnauthorized, problemUnauthenticated, err)
		return sk.TenantContext{}, false
	}
	if h.contexts == nil {
		h.refuse(w, r, http.StatusForbidden, problemNotAdmitted, errPlatformRouteUnwired)
		return sk.TenantContext{}, false
	}
	tctx, err := h.contexts.PlatformContext(r, principal)
	if err != nil {
		h.refuse(w, r, http.StatusForbidden, problemNotAdmitted, err)
		return sk.TenantContext{}, false
	}
	if tctx.IsZero() || !tctx.IsSystem() || tctx.Scope().Validate() != nil || !tctx.Scope().IsPlatform() {
		h.refuse(w, r, http.StatusForbidden, problemNotAdmitted, errNotASystemPlatformContext)
		return sk.TenantContext{}, false
	}
	return tctx, true
}

func (h *PlatformHandler) list(w http.ResponseWriter, r *http.Request) {
	tctx, ok := h.platformContextFor(w, r)
	if !ok {
		return
	}
	page, err := h.svc.ListPlatformSourcesForPlatform(r.Context(), tctx, application.PageRequest{
		Limit: atoiOrZero(r.URL.Query().Get("limit")), Cursor: r.URL.Query().Get("cursor"),
	})
	if err != nil {
		status, p := statusFor(err, subscriptionResource)
		h.refuse(w, r, status, p, err)
		return
	}
	h.write(w, r, http.StatusOK, toDefinitionListResponse(page))
}

func (h *PlatformHandler) write(w http.ResponseWriter, r *http.Request, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		h.log.ErrorContext(r.Context(), "acquisition: writing the response failed", slog.String("cause", causeFor(err)))
	}
}

// refuse writes the problem and logs the cause. There is no tenant to
// attribute: the family is platform-scoped by construction.
func (h *PlatformHandler) refuse(w http.ResponseWriter, r *http.Request, status int, p problem, cause error) {
	attrs := []any{
		slog.Int("status", status),
		slog.String("errorCode", p.Code),
		slog.String("method", r.Method),
		slog.String("route", r.Pattern),
		slog.String("scope", "platform"),
	}
	if cause != nil {
		attrs = append(attrs, slog.String("cause", causeFor(cause)))
	}
	h.log.WarnContext(r.Context(), "acquisition: platform request refused", attrs...)
	h.write(w, r, status, p)
}
