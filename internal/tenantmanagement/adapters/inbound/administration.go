package inbound

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpjson"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
)

// The platform family is tenant administration: the routes DIA §6 and the
// route disposition name under `/v1/platform/tenants`, backed by the
// administration use case. It is a second handler in this package rather than
// a second package because the wire vocabulary and the refusal register are
// this context's; which deployable carries it is the composition root's, and
// no BOM row is allocated for one. The reads the catalogue puts on FN-API-01
// `query-api` (marked NEW) and the commands it leaves unhomed are both served
// here, so a screen can be built and reviewed before that allocation is made.
// Calling this family deployed, or treating it as evidence that FN-API-01
// covers it, would be wrong on both counts.
//
// Three of the eleven owed operations are served: `platform.tenants.list`,
// `platform.tenants.get` and `tenants.lifecycle.change`, plus the
// tenant-member `tenants.memberships.change` and a memberships listing.
// Provisioning, entitlement revision, placement change, exports and
// offboarding decisions are not: each needs either a receipt lane this slice
// has none of, or a step-up authentication this harness cannot perform.
//
// As in the Acquisition platform family, there is no HTTP path to a
// platform-scoped context for a human: httpauth derives tenant contexts only,
// and the kernel's sole platform-scoped constructor is
// NewSystemTenantContext for an allowlisted service. The family therefore
// answers only where a composition root hands it an AdministrationContextSource;
// with none wired, which is every deployable's default until the platform
// operator's client and the `platform:tenants:*` grants exist (WP-0.3), it
// refuses every request as not_admitted.
//
// Two divergences from the catalogue are deliberate and recorded in the
// operator surface document rather than hidden here:
//
//  1. A membership change answers 200 whether it adds or reduces. The
//     catalogue's 202-for-a-reduction is about the receipt that fences an
//     operator's loss of access (ADR-0013 decision 2); this slice has no lane
//     that issues one, so a 202 would promise a fence that is never applied.
//  2. A lifecycle change answers 202 with no command status URL. The 202 is
//     honest — the transition genuinely does not complete without the
//     broker's receipt — but `commands.get` (UX-001) has no producer here, so
//     the answer carries the state the aggregate reached and nothing to poll.

// AdministrationContextSource yields the system context a platform
// administration request acts under. The one implementation today is the
// local console, which builds a context in process for an allowlisted
// service.
type AdministrationContextSource interface {
	PlatformContext(r *http.Request, principal sk.Principal) (sk.TenantContext, error)
}

// Routes of the platform administration family.
const (
	// PlatformTenantsPath lists tenant accounts.
	PlatformTenantsPath = "/v1/platform/tenants"
	// PlatformTenantPath reads one tenant account with its placement,
	// entitlements and the lifecycle steps its state allows.
	PlatformTenantPath = "/v1/platform/tenants/{tenantId}"
	// PlatformTenantLifecyclePath requests one operator lifecycle step.
	PlatformTenantLifecyclePath = "/v1/platform/tenants/{tenantId}/lifecycle"
	// PlatformTenantMembershipsPath lists a tenant's memberships and
	// changes one.
	PlatformTenantMembershipsPath = "/v1/platform/tenants/{tenantId}/memberships"
)

// AdministrationHandler serves the platform administration family.
type AdministrationHandler struct {
	svc          *application.AdministrationService
	principals   httpauth.PrincipalSource
	contexts     AdministrationContextSource
	log          *slog.Logger
	maxBodyBytes int64
}

// AdministrationOptions configure an AdministrationHandler. Contexts is nil
// in every deployable; only a harness sets it.
type AdministrationOptions struct {
	Contexts     AdministrationContextSource
	MaxBodyBytes int64
	Logger       *slog.Logger
}

var (
	errAdministrationUnwired     = errors.New("inbound: the platform administration routes have no context source; they answer only where a composition root wires one")
	errNotASystemPlatformContext = errors.New("inbound: the context source yielded something other than a system context under the platform scope")
)

// NewAdministrationHandler wires the family. The operator's credential is
// verified before the context source is asked, so the seam never sees an
// unverified principal.
func NewAdministrationHandler(svc *application.AdministrationService, principals httpauth.PrincipalSource, opts AdministrationOptions) (*AdministrationHandler, error) {
	switch {
	case svc == nil:
		return nil, errors.New("inbound: no administration service")
	case principals == nil:
		return nil, errors.New("inbound: no principal source")
	}
	if opts.MaxBodyBytes <= 0 {
		opts.MaxBodyBytes = DefaultMaxBodyBytes
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	return &AdministrationHandler{svc: svc, principals: principals, contexts: opts.Contexts, log: opts.Logger, maxBodyBytes: opts.MaxBodyBytes}, nil
}

// PlatformRoutes returns the mux for the platform administration family. A
// composition root mounts it on the platform operator's listener, never on a
// tenant one.
func (h *AdministrationHandler) PlatformRoutes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+PlatformTenantsPath, h.listTenants)
	mux.HandleFunc("GET "+PlatformTenantPath, h.getTenant)
	mux.HandleFunc("POST "+PlatformTenantLifecyclePath, h.changeLifecycle)
	mux.HandleFunc("GET "+PlatformTenantMembershipsPath, h.listMemberships)
	mux.HandleFunc("POST "+PlatformTenantMembershipsPath, h.changeMembership)
	return mux
}

// --- request bodies ------------------------------------------------------------

// lifecycleRequest is the body of `tenants.lifecycle.change`. The step names
// one row of the use case's operator step table; the epoch is the one the
// operator's screen was rendered from.
//
// The reason the catalogue requires is accepted and not stored: no field on
// TenantAccount holds it and no journal entry is written here, so recording
// it would mean inventing a place to put it. It is refused when blank so that
// a client written against the catalogue is not silently accepted while
// sending nothing.
type lifecycleRequest struct {
	Step                string `json:"step"`
	ExpectedTenantEpoch uint64 `json:"expectedTenantEpoch"`
	Reason              string `json:"reason"`
}

// membershipRequest is the body of `tenants.memberships.change`. One route
// covers the three changes the catalogue names as one operation; `change`
// says which, so that a client cannot revoke by sending an empty grant list.
type membershipRequest struct {
	Change          string   `json:"change"`
	Subject         string   `json:"subject"`
	Grants          []string `json:"grants"`
	ExpectedVersion uint64   `json:"expectedVersion"`
}

// maxReasonLength bounds the reason a lifecycle command carries.
const maxReasonLength = 500

// --- handlers ------------------------------------------------------------------

// platformContextFor verifies the principal, then asks the seam, then checks
// that what came back is a system context in the platform scope. Each step
// refuses on its own; none trusts the previous one.
func (h *AdministrationHandler) platformContextFor(w http.ResponseWriter, r *http.Request) (sk.TenantContext, bool) {
	principal, err := h.principals.Principal(r)
	if err == nil && (!principal.Verified || strings.TrimSpace(principal.Subject) == "") {
		err = application.ErrUnverifiedPrincipal
	}
	if err != nil {
		status, p := statusFor(err)
		h.refuse(w, r, status, p, err)
		return sk.TenantContext{}, false
	}
	if h.contexts == nil {
		status, p := refuseWith("not_admitted")
		h.refuse(w, r, status, p, errAdministrationUnwired)
		return sk.TenantContext{}, false
	}
	tctx, err := h.contexts.PlatformContext(r, principal)
	if err != nil {
		status, p := refuseWith("not_admitted")
		h.refuse(w, r, status, p, err)
		return sk.TenantContext{}, false
	}
	if tctx.IsZero() || !tctx.IsSystem() || tctx.Scope().Validate() != nil || !tctx.Scope().IsPlatform() {
		status, p := refuseWith("not_admitted")
		h.refuse(w, r, status, p, errNotASystemPlatformContext)
		return sk.TenantContext{}, false
	}
	return tctx, true
}

func (h *AdministrationHandler) listTenants(w http.ResponseWriter, r *http.Request) {
	tctx, ok := h.platformContextFor(w, r)
	if !ok {
		return
	}
	page, err := h.svc.ListTenants(r.Context(), tctx, pageRequestOf(r))
	if err != nil {
		h.respondAdministration(w, r, 0, nil, err)
		return
	}
	h.write(w, r, http.StatusOK, toAccountListResponse(page))
}

func (h *AdministrationHandler) getTenant(w http.ResponseWriter, r *http.Request) {
	tctx, ok := h.platformContextFor(w, r)
	if !ok {
		return
	}
	detail, err := h.svc.GetTenant(r.Context(), tctx, r.PathValue("tenantId"))
	if err != nil {
		h.respondAdministration(w, r, 0, nil, err)
		return
	}
	h.write(w, r, http.StatusOK, toTenantDetailResponse(detail))
}

func (h *AdministrationHandler) listMemberships(w http.ResponseWriter, r *http.Request) {
	tctx, ok := h.platformContextFor(w, r)
	if !ok {
		return
	}
	page, err := h.svc.ListMemberships(r.Context(), tctx, r.PathValue("tenantId"), pageRequestOf(r))
	if err != nil {
		h.respondAdministration(w, r, 0, nil, err)
		return
	}
	h.write(w, r, http.StatusOK, toMembershipListResponse(page))
}

// changeLifecycle answers 202: the step is accepted and the transition it
// opens is not finished. The body carries the state the aggregate actually
// reached, which is never the state the operator asked for in plain words —
// a requested suspension reaches `lifecycle_start_receipt_pending`, not
// `suspended`.
func (h *AdministrationHandler) changeLifecycle(w http.ResponseWriter, r *http.Request) {
	tctx, ok := h.platformContextFor(w, r)
	if !ok {
		return
	}
	var body lifecycleRequest
	if !h.decodeAdministration(w, r, &body) {
		return
	}
	reason := strings.TrimSpace(body.Reason)
	if reason == "" || len(reason) > maxReasonLength {
		h.respondAdministration(w, r, 0, nil, application.ErrMalformedRequest)
		return
	}
	step, err := application.ParseLifecycleStep(body.Step)
	if err != nil {
		h.respondAdministration(w, r, 0, nil, err)
		return
	}
	summary, err := h.svc.ChangeLifecycle(r.Context(), tctx, r.PathValue("tenantId"), step, body.ExpectedTenantEpoch)
	if err != nil {
		h.respondAdministration(w, r, 0, nil, err)
		return
	}
	h.write(w, r, http.StatusAccepted, toAccountResponse(summary))
}

// changeMembership serves the three membership changes as the one operation
// the catalogue names. All three answer 200; see the divergence note above.
func (h *AdministrationHandler) changeMembership(w http.ResponseWriter, r *http.Request) {
	tctx, ok := h.platformContextFor(w, r)
	if !ok {
		return
	}
	var body membershipRequest
	if !h.decodeAdministration(w, r, &body) {
		return
	}
	tenantId := r.PathValue("tenantId")
	var (
		summary application.MembershipSummary
		err     error
	)
	switch strings.TrimSpace(body.Change) {
	case "grant":
		summary, err = h.svc.GrantMembership(r.Context(), tctx, tenantId, body.Subject, body.Grants)
	case "change_grants":
		summary, err = h.svc.ChangeGrants(r.Context(), tctx, tenantId, body.Subject, body.Grants, body.ExpectedVersion)
	case "revoke":
		summary, err = h.svc.RevokeMembership(r.Context(), tctx, tenantId, body.Subject, body.ExpectedVersion)
	default:
		err = application.ErrMalformedRequest
	}
	if err != nil {
		h.respondAdministration(w, r, 0, nil, err)
		return
	}
	h.write(w, r, http.StatusOK, toMembershipResponse(summary))
}

// --- plumbing ------------------------------------------------------------------

// pageRequestOf reads the two listing parameters. A limit that is not a
// number is zero, which the use case reads as "the default": a client that
// sends nonsense gets a page, not a refusal, because the alternative is a
// refusal that tells it nothing it can act on.
func pageRequestOf(r *http.Request) application.PageRequest {
	return application.PageRequest{Limit: httpjson.PageLimit(r.URL.Query().Get("limit")), Cursor: strings.TrimSpace(r.URL.Query().Get("cursor"))}
}

// decodeAdministration reads a bounded, strict body. It is the same decoder
// the admission routes use, reached through a handler of this type.
func (h *AdministrationHandler) decodeAdministration(w http.ResponseWriter, r *http.Request, into any) bool {
	return decodeStrict(w, r, into, h.maxBodyBytes, h.refuse)
}

func (h *AdministrationHandler) respondAdministration(w http.ResponseWriter, r *http.Request, status int, payload any, err error) {
	if err != nil {
		code, p := statusFor(err)
		h.refuse(w, r, code, p, err)
		return
	}
	h.write(w, r, status, payload)
}

func (h *AdministrationHandler) write(w http.ResponseWriter, r *http.Request, status int, payload any) {
	if err := httpjson.Write(w, status, payload); err != nil {
		h.log.ErrorContext(r.Context(), "tenantmanagement: writing the response failed", slog.String("cause", causeFor(err)))
	}
}

// refuse writes the problem and logs the cause. There is no tenant attribute
// on the log line: the family is platform-scoped, and the tenant a command
// named is in the route pattern rather than in a header the operator set.
func (h *AdministrationHandler) refuse(w http.ResponseWriter, r *http.Request, status int, p problem, cause error) {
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
	h.log.WarnContext(r.Context(), "tenantmanagement: platform administration request refused", attrs...)
	h.write(w, r, status, p)
}
