// Package inbound maps HTTP requests onto the CPO intelligence read pilot's
// station queries (WP-3.2; DIA section 6 rows cpo.stations.list and
// cpo.stations.get).
//
// It translates and nothing else: it derives a verified tenant context, checks
// the closed query contract, calls the application and maps the answer back.
// It never touches a repository and holds no business rule; the platform fact
// and the tenant overlay are joined by the use case, never here.
//
// Two route families are mounted. The tenant family under
// /v1/tenants/{tenantId}/cpo/stations is the target surface: every request
// derives its tenant from admission through httpauth, and the path tenant is an
// assertion re-checked against that context, never the thing that selects it
// (P-07). The platform family under /v1/platform/cpo/stations is harness-only:
// DIA section 6 names no platform station-read operation, no BOM row serves
// one, and no human principal can reach the platform scope through admission,
// because the shared kernel builds a platform-scoped context only for an
// allowlisted system service. The family answers only when a harness — the
// local console — hands the adapter such a context in-process through
// PlatformContextSource; with no source wired, which is the default, it refuses
// every request as not_admitted.
//
// Everything here is Proposed.
package inbound

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// PlatformContextSource is the harness-only seam behind the two platform
// routes: it yields the system context a request acts under. There is no HTTP
// path to such a context — httpauth derives tenant contexts only, and the
// shared kernel's sole platform-scoped constructor is NewSystemTenantContext for
// an allowlisted service — so the only implementation is a harness that builds
// one in-process. A context that is not a system context under the platform
// scope is refused by the adapter and again by the use case.
//
// It is never an operator surface. A deployable wires nothing here.
type PlatformContextSource interface {
	PlatformContext(r *http.Request, principal sk.Principal) (sk.TenantContext, error)
}

// Handler serves the CPO station read API.
type Handler struct {
	queries          *application.StationQueries
	principals       httpauth.PrincipalSource
	admission        httpauth.AdmissionSource
	platformContexts PlatformContextSource
	clock            sk.Clock
	log              *slog.Logger
	maxStaleness     time.Duration
}

// Options configure a Handler. MaxStaleness bounds how long an admission
// decision may be reused; it is minutes, not a session. PlatformContexts is
// nil in every deployable; only a harness sets it.
type Options struct {
	MaxStaleness     time.Duration
	Logger           *slog.Logger
	PlatformContexts PlatformContextSource
}

// NewHandler wires the transport. Nothing request-, user-, tenant- or
// secret-specific is held on the Handler: one Handler serves every tenant.
func NewHandler(queries *application.StationQueries, principals httpauth.PrincipalSource, admission httpauth.AdmissionSource, clock sk.Clock, opts Options) (*Handler, error) {
	switch {
	case queries == nil:
		return nil, errors.New("inbound: no station queries")
	case principals == nil:
		return nil, errors.New("inbound: no principal source")
	case admission == nil:
		return nil, errors.New("inbound: no admission source")
	case clock == nil:
		return nil, errors.New("inbound: no clock")
	case opts.MaxStaleness <= 0:
		return nil, errors.New("inbound: admission staleness bound must be positive")
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	return &Handler{
		queries: queries, principals: principals, admission: admission, platformContexts: opts.PlatformContexts,
		clock: clock, log: opts.Logger, maxStaleness: opts.MaxStaleness,
	}, nil
}

// Routes returns the mux. The tenant appears in the path because the API is
// addressable per tenant; it is an assertion checked against the admitted
// context, never the thing that selects the tenant. The path family follows
// ADR-0022 decision 3 and ADR-0033 decision 2; the catalogue's untenanted
// /v1/cpo/stations family (API catalogue 4.13, cpo.stations.list and
// cpo.stations.get) is reported as a divergence in the operator surface
// (operator-surfaces/cpointelligence.md, section 5), not served.
func (h *Handler) Routes() *http.ServeMux {
	mux := http.NewServeMux()
	const tenant = "/v1/tenants/{tenantId}/cpo/stations"
	const platform = "/v1/platform/cpo/stations"

	mux.HandleFunc("GET "+tenant, h.listForTenant)
	mux.HandleFunc("GET "+tenant+"/{stationId}", h.stationForTenant)
	mux.HandleFunc("GET "+platform, h.listForPlatform)
	mux.HandleFunc("GET "+platform+"/{stationId}", h.stationForPlatform)
	return mux
}

// Causes for the log. None carries a request value: a query key, a rejected
// value or a body is caller-supplied data, and a log line that repeats it has
// published it. They are an adapterCause rather than errors.New, so causeFor
// logs their text: an untyped error is logged only as its type.
var (
	errUnexpectedBody            = adapterCause("inbound: the request carries a body on a route whose contract has none")
	errUnknownQueryParameter     = adapterCause("inbound: the query carries a parameter outside the operation's contract")
	errRepeatedQueryParameter    = adapterCause("inbound: a single-valued query parameter was repeated")
	errInvalidAvailableOnly      = adapterCause("inbound: availableOnly is not a boolean")
	errInvalidLimit              = adapterCause("inbound: limit is not an integer")
	errPlatformRouteUnwired      = adapterCause("inbound: the platform routes have no context source; they answer only inside a harness")
	errNotASystemPlatformContext = adapterCause("inbound: the platform context source yielded something other than a system context under the platform scope")
)

// tenantContextFor derives the verified tenant context for one request and
// re-asserts the path tenant against it. Every admission failure is the same
// refusal to the caller; the derivation and the collapse live in httpauth, so
// every context's adapter refuses identically and the property is proven once.
// The path value is passed to admission as the question and checked afterwards
// as data: it can only ever reject, never grant (P-07).
func (h *Handler) tenantContextFor(w http.ResponseWriter, r *http.Request) (sk.TenantContext, bool) {
	asserted := r.PathValue("tenantId")
	tctx, refusal := httpauth.TenantContextFor(r, h.principals, h.admission, h.clock, h.maxStaleness, asserted)
	if refusal != nil {
		h.refuse(w, r, sk.DataScope{}, refusal.Status, problem{Code: refusal.Code, Message: refusal.Message}, refusal)
		return sk.TenantContext{}, false
	}
	if err := tctx.AssertTenant(asserted); err != nil {
		h.respond(w, r, tctx.Scope(), 0, nil, err)
		return sk.TenantContext{}, false
	}
	return tctx, true
}

// platformContextFor is the harness-only counterpart. The principal is still
// verified first, so an unauthenticated caller learns nothing about whether the
// family is wired; then the seam is asked, and what it yields is admitted only
// if it is a system context under the platform scope. The use case re-checks
// the scope on its own.
func (h *Handler) platformContextFor(w http.ResponseWriter, r *http.Request) (sk.TenantContext, bool) {
	principal, err := h.principals.Principal(r)
	if err != nil {
		h.refuse(w, r, sk.DataScope{}, http.StatusUnauthorized, problemUnauthenticated, err)
		return sk.TenantContext{}, false
	}
	if h.platformContexts == nil {
		h.refuse(w, r, sk.DataScope{}, http.StatusForbidden, problemNotAdmitted, errPlatformRouteUnwired)
		return sk.TenantContext{}, false
	}
	tctx, err := h.platformContexts.PlatformContext(r, principal)
	if err != nil {
		h.refuse(w, r, sk.DataScope{}, http.StatusForbidden, problemNotAdmitted, err)
		return sk.TenantContext{}, false
	}
	if tctx.IsZero() || !tctx.IsSystem() || tctx.Scope().Validate() != nil || !tctx.Scope().IsPlatform() {
		h.refuse(w, r, sk.DataScope{}, http.StatusForbidden, problemNotAdmitted, errNotASystemPlatformContext)
		return sk.TenantContext{}, false
	}
	return tctx, true
}

// --- the request contract ------------------------------------------------------------

// listQueryKeys is the closed query contract of a station list. A key nobody
// recognises is a mistake or an attack, not something to skip — and a
// continuation token silently ignored would hand the caller page one again.
var listQueryKeys = map[string]bool{"socketType": true, "availableOnly": true, "operator": true, "limit": true}

// noBody refuses a body on a route whose contract has none. The probe reads
// one byte and nothing more: no body is ever decoded here, whatever its size.
func (h *Handler) noBody(w http.ResponseWriter, r *http.Request, scope sk.DataScope) bool {
	if r.Body == nil || r.Body == http.NoBody {
		return true
	}
	var probe [1]byte
	if n, _ := io.ReadFull(r.Body, probe[:]); n > 0 {
		h.refuse(w, r, scope, http.StatusBadRequest, problemInvalidRequest, errUnexpectedBody)
		return false
	}
	return true
}

// noQuery refuses any query on a route whose contract has none.
func (h *Handler) noQuery(w http.ResponseWriter, r *http.Request, scope sk.DataScope) bool {
	if len(r.URL.Query()) == 0 {
		return true
	}
	h.refuse(w, r, scope, http.StatusBadRequest, problemInvalidRequest, errUnknownQueryParameter)
	return false
}

// stationId parses the path station identifier. It is source-qualified and
// navigational by link, never typed; a malformed one is the caller's mistake
// and the value stays out of the refusal and the log.
func (h *Handler) stationId(w http.ResponseWriter, r *http.Request, scope sk.DataScope) (domain.StationId, bool) {
	id, err := domain.ParseStationId(r.PathValue("stationId"))
	if err != nil {
		h.refuse(w, r, scope, http.StatusBadRequest, problemInvalidRequest, err)
		return "", false
	}
	return id, true
}

// listQuery parses the list filter and page bound. The bound itself is the
// application's: it refuses 0 and anything over MaxPageSize, so the client
// always sends an explicit value from a bounded set.
func (h *Handler) listQuery(w http.ResponseWriter, r *http.Request, scope sk.DataScope) (application.StationFilter, int, bool) {
	filter, limit, err := parseListQuery(r.URL.Query())
	if err != nil {
		h.refuse(w, r, scope, http.StatusBadRequest, problemInvalidRequest, err)
		return application.StationFilter{}, 0, false
	}
	return filter, limit, true
}

func parseListQuery(values url.Values) (application.StationFilter, int, error) {
	for key := range values {
		if !listQueryKeys[key] {
			return application.StationFilter{}, 0, errUnknownQueryParameter
		}
	}
	var filter application.StationFilter
	for _, raw := range values["socketType"] {
		socketType, err := domain.ParseSocketType(raw)
		if err != nil {
			return application.StationFilter{}, 0, err
		}
		filter.SocketTypes = append(filter.SocketTypes, socketType)
	}
	if raw, present, err := single(values, "availableOnly"); err != nil {
		return application.StationFilter{}, 0, err
	} else if present {
		availableOnly, err := strconv.ParseBool(raw)
		if err != nil {
			return application.StationFilter{}, 0, errInvalidAvailableOnly
		}
		filter.AvailableOnly = availableOnly
	}
	if raw, present, err := single(values, "operator"); err != nil {
		return application.StationFilter{}, 0, err
	} else if present {
		operator, err := domain.ParseCpoOperatorId(raw)
		if err != nil {
			return application.StationFilter{}, 0, err
		}
		filter.Operator = operator
	}
	limit := 0
	if raw, present, err := single(values, "limit"); err != nil {
		return application.StationFilter{}, 0, err
	} else if present {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return application.StationFilter{}, 0, errInvalidLimit
		}
		limit = n
	}
	return filter, limit, nil
}

// single reads a query parameter that may appear at most once.
func single(values url.Values, key string) (string, bool, error) {
	raws, present := values[key]
	if !present {
		return "", false, nil
	}
	if len(raws) != 1 {
		return "", true, errRepeatedQueryParameter
	}
	return raws[0], true, nil
}

// --- handlers -------------------------------------------------------------------------

func (h *Handler) listForTenant(w http.ResponseWriter, r *http.Request) {
	tctx, ok := h.tenantContextFor(w, r)
	if !ok {
		return
	}
	scope := tctx.Scope()
	if !h.noBody(w, r, scope) {
		return
	}
	filter, limit, ok := h.listQuery(w, r, scope)
	if !ok {
		return
	}
	list, err := h.queries.ListForTenant(r.Context(), tctx, filter, limit)
	if err != nil {
		h.respond(w, r, scope, 0, nil, err)
		return
	}
	h.write(w, r, http.StatusOK, toStationListResponse(list))
}

func (h *Handler) stationForTenant(w http.ResponseWriter, r *http.Request) {
	tctx, ok := h.tenantContextFor(w, r)
	if !ok {
		return
	}
	scope := tctx.Scope()
	if !h.noBody(w, r, scope) || !h.noQuery(w, r, scope) {
		return
	}
	id, ok := h.stationId(w, r, scope)
	if !ok {
		return
	}
	view, err := h.queries.StationForTenant(r.Context(), tctx, id)
	if err != nil {
		h.respond(w, r, scope, 0, nil, err)
		return
	}
	h.write(w, r, http.StatusOK, toStationViewResponse(view))
}

func (h *Handler) listForPlatform(w http.ResponseWriter, r *http.Request) {
	tctx, ok := h.platformContextFor(w, r)
	if !ok {
		return
	}
	scope := tctx.Scope()
	if !h.noBody(w, r, scope) {
		return
	}
	filter, limit, ok := h.listQuery(w, r, scope)
	if !ok {
		return
	}
	list, err := h.queries.ListForPlatform(r.Context(), scope, filter, limit)
	if err != nil {
		h.respond(w, r, scope, 0, nil, err)
		return
	}
	h.write(w, r, http.StatusOK, toStationListResponse(list))
}

func (h *Handler) stationForPlatform(w http.ResponseWriter, r *http.Request) {
	tctx, ok := h.platformContextFor(w, r)
	if !ok {
		return
	}
	scope := tctx.Scope()
	if !h.noBody(w, r, scope) || !h.noQuery(w, r, scope) {
		return
	}
	id, ok := h.stationId(w, r, scope)
	if !ok {
		return
	}
	view, err := h.queries.StationForPlatform(r.Context(), scope, id)
	if err != nil {
		h.respond(w, r, scope, 0, nil, err)
		return
	}
	h.write(w, r, http.StatusOK, toStationViewResponse(view))
}
