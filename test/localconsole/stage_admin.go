package main

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
)

// The Administration stage is Tenant Management's platform family: the tenant
// accounts an operator governs and the memberships that admit anyone to them.
// It is the other half of the Session stage. Session asks "may this subject
// act in this tenant"; Administration decides what that answer will be, over
// the same in-memory store, so a suspension made here is refused at every
// other stage on the next request. That is the point of the page and the
// reason it shares the store rather than seeding its own.
//
// Its verbs come from application.StepsFrom, which filters the use case's
// operator step table by the account's current state. Three of
// TenantAccount's fifteen transitions are in that table; the rest are the
// broker's, four of them gated on a security receipt the recovery journal
// issues. The page therefore offers an active tenant one verb and a
// suspending tenant none, and says why rather than showing a disabled button.
//
// What the page is not:
//
//   - It is not a platform operator's console. No platform principal exists:
//     httpauth derives tenant contexts only, and the kernel's one
//     platform-scoped constructor takes an allowlisted SystemService. The
//     stage therefore acts as sk.ServiceReconciler, the one allowlisted
//     service whose job is to read and repair tenant control records. That is
//     a stand-in and is labelled as one on the page; allocating a service
//     identity, or a human platform principal, for tenant administration is a
//     shared-kernel change and the owner's (WP-0.3, surface document §9).
//   - It is not evidence that the routes are homed. No BOM row carries this
//     family; the catalogue puts its reads on FN-API-01 `query-api` as NEW
//     and leaves its commands unhomed.
//   - It does not offer provisioning, entitlement revision, placement change,
//     export or offboarding decisions. Each needs a receipt lane or a
//     step-up authentication this slice has neither of, so the page shows
//     placement and entitlements read-only and offers no verb for them.

type adminStage struct {
	handler *inbound.AdministrationHandler
	log     *slog.Logger
}

// newAdminStage builds the stage over the SAME store admission reads, so that
// what an operator changes here is what every other stage is admitted
// against. A separate store would make the page a simulation.
func newAdminStage(adm *admissions, log *slog.Logger) (*adminStage, error) {
	if adm == nil || adm.store == nil {
		return nil, errors.New("localconsole: the administration stage needs the seeded admission store")
	}
	svc, err := application.NewAdministrationService(
		adm.store.Administration(),
		adm.store.MembershipAdministration(),
		adm.store.Placements(),
		adm.store.Entitlements(),
	)
	if err != nil {
		return nil, err
	}
	contexts, err := newAdminPlatformContexts()
	if err != nil {
		return nil, err
	}
	handler, err := inbound.NewAdministrationHandler(svc, httpauth.RequestContextPrincipals{}, inbound.AdministrationOptions{
		Contexts: contexts, Logger: log,
	})
	if err != nil {
		return nil, err
	}
	return &adminStage{handler: handler, log: log}, nil
}

func (s *adminStage) Slug() string      { return "admin" }
func (s *adminStage) Name() string      { return "Administration" }
func (s *adminStage) Templates() string { return adminTemplates }
func (s *adminStage) Summary() string {
	return "Tenant Management's platform family: the tenant accounts an operator governs and the memberships that admit anyone to them. A lifecycle step is a request — the transition it opens is finished by a security receipt the broker consumes, never by this page — and the three steps offered are the only ones the aggregate lets an operator take."
}

// Mount attaches the platform family. Both patterns are needed: the listing
// and everything under one tenant.
func (s *adminStage) Mount(mux *http.ServeMux) {
	routes := s.handler.PlatformRoutes()
	mux.Handle(inbound.PlatformTenantsPath, routes)
	mux.Handle(inbound.PlatformTenantsPath+"/", routes)
}

func (s *adminStage) Pages(mux *http.ServeMux, c *Console) {
	mux.HandleFunc("GET /admin", func(w http.ResponseWriter, r *http.Request) { s.list(w, r, c) })
	mux.HandleFunc("GET /admin/tenants/{tenantId}", func(w http.ResponseWriter, r *http.Request) { s.detail(w, r, c) })
	mux.HandleFunc("POST /admin/tenants/{tenantId}/lifecycle", func(w http.ResponseWriter, r *http.Request) { s.lifecycle(w, r, c) })
	mux.HandleFunc("POST /admin/tenants/{tenantId}/memberships", func(w http.ResponseWriter, r *http.Request) { s.membership(w, r, c) })
}

// RefusalCopy is the operator's words for the codes the platform family
// raises. Four of them were reserved in this context's register with no
// producer; this family is their producer, and the copy says what each means
// on a screen that can act, which is different from what the same word means
// where nothing can be done about it.
func (s *adminStage) RefusalCopy() map[string]string {
	return map[string]string{
		"tenant_not_found":     "No tenant with that identifier. On this family that is a plain answer: a platform operator can already list every tenant, so hiding a typo behind a 403 would only cost them the correction.",
		"membership_not_found": "This tenant has no membership for that subject. A subject with a membership in another tenant reads the same way here.",
		"membership_exists":    "That subject already has a membership in this tenant. Change its grants instead; granting a second membership would restart the version at 1 and un-fence every context issued against the first.",
		"version_conflict":     "This record moved since the page was drawn — someone else acted, or an earlier step of yours completed. Reload; the page will show the current state and offer only the verbs it allows. Your unsent grant list is not re-sent automatically.",
		"illegal_transition":   "The record's state does not allow this any more. For a tenant that means the lifecycle moved on: the receipt-gated steps between states are the broker's, not yours. For a membership it means it is already revoked — a revoked membership is not changed and not revoked twice.",
		"invalid_request":      "The route refused the command. A membership keeps at least one grant: to remove all access, revoke it instead. A lifecycle step names a reason and one of the steps the page offered.",
		"not_admitted":         "The platform family answered no. In this harness that means the operator's credential was not verified, or the process was started without the platform seam wired; on the platform it would also mean the operator holds no platform grant, and none is declared yet.",
	}
}

// adminPlatformContexts is the stage's implementation of the adapter's
// AdministrationContextSource: one system context built in process, under the
// platform scope, for the reconciler.
//
// The operator's own credential is verified by the adapter before this seam is
// asked, and the seam refuses an unverified principal again rather than trust
// that order.
type adminPlatformContexts struct {
	ctx sk.TenantContext
}

var _ inbound.AdministrationContextSource = (*adminPlatformContexts)(nil)

func newAdminPlatformContexts() (*adminPlatformContexts, error) {
	ctx, err := sk.NewSystemTenantContext(sk.ServiceReconciler, sk.PlatformScope())
	if err != nil {
		return nil, fmt.Errorf("localconsole: building the administration platform context: %w", err)
	}
	return &adminPlatformContexts{ctx: ctx}, nil
}

func (p *adminPlatformContexts) PlatformContext(_ *http.Request, principal sk.Principal) (sk.TenantContext, error) {
	if !principal.Verified || principal.Subject == "" {
		return sk.TenantContext{}, errors.New("localconsole: the administration family needs a verified operator")
	}
	return p.ctx, nil
}

// --- the wire contract, as this client reads it --------------------------------

type adminAccountWire struct {
	TenantId            string   `json:"tenantId"`
	State               string   `json:"state"`
	KernelLifecycle     string   `json:"kernelLifecycle"`
	MayAdmit            bool     `json:"mayAdmit"`
	TenantEpoch         uint64   `json:"tenantEpoch"`
	RecoveryAuthEpoch   uint64   `json:"recoveryAuthEpoch"`
	LastReceiptSequence uint64   `json:"lastReceiptSequence"`
	Regions             []string `json:"regions"`
}

type adminAccountListWire struct {
	Items      []adminAccountWire `json:"items"`
	NextCursor string             `json:"nextCursor,omitempty"`
}

type adminMembershipWire struct {
	TenantId string   `json:"tenantId"`
	Subject  string   `json:"subject"`
	Grants   []string `json:"grants"`
	Version  uint64   `json:"version"`
	Active   bool     `json:"active"`
}

type adminMembershipListWire struct {
	Items      []adminMembershipWire `json:"items"`
	NextCursor string                `json:"nextCursor,omitempty"`
}

type adminPlacementWire struct {
	Cell       string `json:"cell"`
	Region     string `json:"region"`
	State      string `json:"state"`
	Epoch      uint64 `json:"epoch"`
	TargetCell string `json:"targetCell,omitempty"`
}

type adminQuotaWire struct {
	Feature string `json:"feature"`
	Quota   uint64 `json:"quota"`
}

type adminEntitlementsWire struct {
	PolicyVersion uint64           `json:"policyVersion"`
	BudgetPolicy  string           `json:"budgetPolicy"`
	Quotas        []adminQuotaWire `json:"quotas"`
}

type adminStepWire struct {
	Step    string `json:"step"`
	Reaches string `json:"reaches"`
}

type adminTenantWire struct {
	Account      adminAccountWire       `json:"account"`
	Placement    *adminPlacementWire    `json:"placement"`
	Entitlements *adminEntitlementsWire `json:"entitlements"`
	Steps        []adminStepWire        `json:"steps"`
}

// --- verbs from the step table --------------------------------------------------

// adminStepLabels are the operator's words for each step the use case's table
// names. A step with no label shows its own name, so a step added to the table
// is never hidden by a missing entry here.
var adminStepLabels = map[string]string{
	string(application.StepRequestSuspension):   "Request suspension",
	string(application.StepRequestReactivation): "Request reactivation",
	string(application.StepRequestOffboarding):  "Request offboarding",
}

// adminStepNotes say what each step does and, as importantly, what it does
// not do. Every one of them opens a path that a receipt finishes.
var adminStepNotes = map[string]string{
	string(application.StepRequestSuspension):   "The tenant keeps serving until the lifecycle start fence receipt. This does not suspend it.",
	string(application.StepRequestReactivation): "The explicit path back. The tenant does not admit anyone again until reactivation completes.",
	string(application.StepRequestOffboarding):  "The terminal path, reachable from suspended only. Nothing destructive happens before the erasure start fence receipt.",
}

// adminVerb is one offered step with its label, the state it reaches and the
// note. The set is the use case's; the words are the console's.
type adminVerb struct {
	Step    string
	Label   string
	Reaches string
	Note    string
}

func adminVerbsFrom(steps []adminStepWire) []adminVerb {
	out := make([]adminVerb, 0, len(steps))
	for _, step := range steps {
		label, ok := adminStepLabels[step.Step]
		if !ok {
			label = step.Step
		}
		out = append(out, adminVerb{Step: step.Step, Label: label, Reaches: step.Reaches, Note: adminStepNotes[step.Step]})
	}
	return out
}

// adminKnownGrants is the grant register the paired fixtures keep, offered as
// checkboxes so a grant is chosen and never typed. A grant this console does
// not know cannot be granted from the page, which is the register doing its
// job rather than a limitation to work around.
func adminKnownGrants() []string {
	out := make([]string, 0, len(tenanttest.FullGrants))
	for _, grant := range tenanttest.FullGrants {
		out = append(out, string(grant))
	}
	return out
}

// --- pages ----------------------------------------------------------------------

type adminListData struct {
	Items      []adminAccountWire
	NextCursor string
	Acting     string
	Notice     string
}

type adminMembershipRow struct {
	adminMembershipWire
	Held map[string]bool
}

type adminDetailData struct {
	Tenant      adminTenantWire
	Verbs       []adminVerb
	Memberships []adminMembershipRow
	NextCursor  string
	KnownGrants []string
	Acting      bool
	Notice      string
}

func (s *adminStage) view() *stageView {
	return &stageView{Slug: s.Slug(), Name: s.Name(), Summary: s.Summary(), Current: true}
}

// adminNotices are the outcomes a redirect-after-POST carries back, keyed on
// the flag in the query. The words say what the route answered, never more.
var adminNotices = map[string]string{
	"suspension_requested":   "Suspension requested. The tenant is in lifecycle_start_receipt_pending and still serving: it stops admitting when the start fence receipt is applied, which this console has no lane to issue.",
	"reactivation_requested": "Reactivation requested. The tenant is in reactivating and does not admit anyone until it completes.",
	"offboarding_requested":  "Offboarding requested. The tenant is in offboarding_requested; nothing destructive happens before the erasure start fence receipt.",
	"membership_granted":     "Membership granted at version 1. The subject can act in this tenant from its next request.",
	"grants_changed":         "Grants changed. The membership version moved, which fences every context issued against the old one.",
	"membership_revoked":     "Membership revoked. The version moved, so a context issued before it is refused at every stage.",
}

func adminNotice(r *http.Request) string { return adminNotices[r.URL.Query().Get("ok")] }

// requireOperator refuses the page to a visitor with no credential. This
// family needs no tenant selection — it lists every tenant — so, unlike a
// tenant-scoped stage, only the operator has to be chosen.
func (s *adminStage) requireOperator(w http.ResponseWriter, r *http.Request, c *Console) bool {
	if c.operators.credential(r) == "" {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return false
	}
	return true
}

func (s *adminStage) list(w http.ResponseWriter, r *http.Request, c *Console) {
	if !s.requireOperator(w, r, c) {
		return
	}
	path := inbound.PlatformTenantsPath + "?limit=" + strconv.Itoa(adminPageLimit)
	if cursor := strings.TrimSpace(r.URL.Query().Get("cursor")); cursor != "" {
		path += "&cursor=" + url.QueryEscape(cursor)
	}
	rep := c.call(r, http.MethodGet, path, nil)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/admin")
		return
	}
	var listing adminAccountListWire
	if err := rep.Decode(&listing); err != nil {
		c.refused(w, r, s, adminUnexpected(err), "/admin")
		return
	}
	c.render(w, r, http.StatusOK, "admin_list", page{
		Title: "Tenants", Stage: s.view(),
		Data: adminListData{
			Items: listing.Items, NextCursor: listing.NextCursor,
			Acting: c.operators.tenant(r), Notice: adminNotice(r),
		},
	})
}

func (s *adminStage) detail(w http.ResponseWriter, r *http.Request, c *Console) {
	if !s.requireOperator(w, r, c) {
		return
	}
	tenantId := r.PathValue("tenantId")
	back := "/admin/tenants/" + url.PathEscape(tenantId)

	rep := c.call(r, http.MethodGet, adminTenantPath(tenantId), nil)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/admin")
		return
	}
	var tenant adminTenantWire
	if err := rep.Decode(&tenant); err != nil {
		c.refused(w, r, s, adminUnexpected(err), "/admin")
		return
	}

	memberships := c.call(r, http.MethodGet, adminTenantPath(tenantId)+"/memberships?limit="+strconv.Itoa(adminPageLimit), nil)
	if !memberships.OK() {
		c.refused(w, r, s, memberships, back)
		return
	}
	var listing adminMembershipListWire
	if err := memberships.Decode(&listing); err != nil {
		c.refused(w, r, s, adminUnexpected(err), back)
		return
	}

	rows := make([]adminMembershipRow, 0, len(listing.Items))
	for _, item := range listing.Items {
		held := make(map[string]bool, len(item.Grants))
		for _, grant := range item.Grants {
			held[grant] = true
		}
		rows = append(rows, adminMembershipRow{adminMembershipWire: item, Held: held})
	}

	c.render(w, r, http.StatusOK, "admin_detail", page{
		Title: "Tenant", Stage: s.view(),
		Data: adminDetailData{
			Tenant:      tenant,
			Verbs:       adminVerbsFrom(tenant.Steps),
			Memberships: rows,
			NextCursor:  listing.NextCursor,
			KnownGrants: adminKnownGrants(),
			Acting:      c.operators.tenant(r) == tenant.Account.TenantId,
			Notice:      adminNotice(r),
		},
	})
}

// lifecycle posts one step. The page sends the epoch it was drawn from, so an
// operator acting on a stale screen is answered version_conflict rather than
// silently acting on a tenant that has moved.
func (s *adminStage) lifecycle(w http.ResponseWriter, r *http.Request, c *Console) {
	if !s.requireOperator(w, r, c) {
		return
	}
	tenantId := r.PathValue("tenantId")
	back := "/admin/tenants/" + url.PathEscape(tenantId)
	values, err := form(r)
	if err != nil {
		c.refused(w, r, s, adminUnexpected(err), back)
		return
	}
	epoch, err := strconv.ParseUint(strings.TrimSpace(values.Get("expectedTenantEpoch")), 10, 64)
	if err != nil {
		c.refused(w, r, s, reply{
			Status: http.StatusBadRequest, Code: "invalid_request",
			Message: "the page did not carry the tenant epoch it was drawn from",
		}, back)
		return
	}
	step := strings.TrimSpace(values.Get("step"))
	rep := c.call(r, http.MethodPost, adminTenantPath(tenantId)+"/lifecycle", map[string]any{
		"step":                step,
		"expectedTenantEpoch": epoch,
		"reason":              strings.TrimSpace(values.Get("reason")),
	})
	if !rep.OK() {
		c.refused(w, r, s, rep, back)
		return
	}
	http.Redirect(w, r, back+"?ok="+url.QueryEscape(adminLifecycleFlags[step]), http.StatusSeeOther)
}

// adminLifecycleFlags map a step to the notice the redirect carries. A step
// with no flag redirects with none, which shows the page and no claim.
var adminLifecycleFlags = map[string]string{
	string(application.StepRequestSuspension):   "suspension_requested",
	string(application.StepRequestReactivation): "reactivation_requested",
	string(application.StepRequestOffboarding):  "offboarding_requested",
}

// membership posts one of the three membership changes. Which one is the
// form's `change` field and never inferred from an empty grant list: a
// revocation is a decision, not the absence of one.
func (s *adminStage) membership(w http.ResponseWriter, r *http.Request, c *Console) {
	if !s.requireOperator(w, r, c) {
		return
	}
	tenantId := r.PathValue("tenantId")
	back := "/admin/tenants/" + url.PathEscape(tenantId)
	values, err := form(r)
	if err != nil {
		c.refused(w, r, s, adminUnexpected(err), back)
		return
	}
	change := strings.TrimSpace(values.Get("change"))
	body := map[string]any{
		"change":  change,
		"subject": strings.TrimSpace(values.Get("subject")),
		"grants":  adminGrantsFrom(values["grants"]),
	}
	if change != "grant" {
		version, err := strconv.ParseUint(strings.TrimSpace(values.Get("expectedVersion")), 10, 64)
		if err != nil {
			c.refused(w, r, s, reply{
				Status: http.StatusBadRequest, Code: "invalid_request",
				Message: "the page did not carry the membership version it was drawn from",
			}, back)
			return
		}
		body["expectedVersion"] = version
	}
	rep := c.call(r, http.MethodPost, adminTenantPath(tenantId)+"/memberships", body)
	if !rep.OK() {
		c.refused(w, r, s, rep, back)
		return
	}
	http.Redirect(w, r, back+"?ok="+url.QueryEscape(adminMembershipFlags[change]), http.StatusSeeOther)
}

var adminMembershipFlags = map[string]string{
	"grant":         "membership_granted",
	"change_grants": "grants_changed",
	"revoke":        "membership_revoked",
}

// adminGrantsFrom cleans the checkbox values. An empty list is sent as an
// empty list and refused by the route, which is what says a membership keeps
// at least one grant; the page does not decide that on the route's behalf.
func adminGrantsFrom(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// adminPageLimit is what the pages ask for. It is under the use case's
// maximum, so the clamp is never what decides the page size here.
const adminPageLimit = 50

func adminTenantPath(tenantId string) string {
	return inbound.PlatformTenantsPath + "/" + url.PathEscape(tenantId)
}

func adminUnexpected(err error) reply {
	return reply{Status: http.StatusInternalServerError, Code: "unexpected_response", Message: err.Error()}
}

const adminTemplates = `
{{define "admin_list"}}{{template "layout_head" .}}
<h1>Tenants</h1>
<p class="muted">{{.Stage.Summary}}</p>
{{with .Data.Notice}}<div class="ok">{{.}}</div>{{end}}
<div class="harness-only">
<strong>Read under a borrowed identity.</strong> No platform principal exists: the shared kernel builds a platform-scoped context only for an allowlisted system service, and none is allocated for tenant administration. This page acts as <span class="id">reconciler</span>, the service whose job is to read and repair tenant control records. Allocating an identity — a service or a human platform operator — and the <span class="id">platform:tenants:*</span> grants is the owner's (WP-0.3).
</div>
{{if .Data.Items}}
<table>
<tr><th>Tenant</th><th>Lifecycle</th><th>What admission sees</th><th>Admits</th><th>Tenant epoch</th><th>Recovery epoch</th><th>Receipt</th><th>Residency</th></tr>
{{range .Data.Items}}<tr>
<td><a class="id" href="/admin/tenants/{{.TenantId}}">{{.TenantId}}</a>{{if eq .TenantId $.Data.Acting}} <span class="muted">· acting</span>{{end}}</td>
<td><span class="state">{{.State}}</span></td>
<td><span class="state">{{.KernelLifecycle}}</span></td>
<td>{{if .MayAdmit}}yes{{else}}<span class="muted">no</span>{{end}}</td>
<td>{{.TenantEpoch}}</td><td>{{.RecoveryAuthEpoch}}</td><td>{{.LastReceiptSequence}}</td>
<td class="muted">{{join .Regions ", "}}</td>
</tr>{{end}}
</table>
<p class="muted">Two lifecycles are shown because they answer different questions. <em>Lifecycle</em> is the account's own fifteen-state position and is what an operator acts on; <em>what admission sees</em> is the four-state projection every other context receives. A tenant that is suspending and one that is suspended read the same to admission and are not the same tenant to you.</p>
{{if .Data.NextCursor}}<p><a href="/admin?cursor={{.Data.NextCursor}}">Next page</a></p>{{end}}
{{else}}<div class="empty">No tenants. The console seeds one account per configured tenant at start; an empty list means the process was started with none.</div>{{end}}
{{template "layout_foot" .}}{{end}}

{{define "admin_detail"}}{{template "layout_head" .}}
{{$t := .Data.Tenant}}
<h1><span class="id">{{$t.Account.TenantId}}</span></h1>
<p class="muted"><a href="/admin">All tenants</a>{{if .Data.Acting}} · this is the tenant you are acting in at every other stage{{end}}</p>
{{with .Data.Notice}}<div class="ok">{{.}}</div>{{end}}

<div class="panel">
<p><strong>Lifecycle</strong> <span class="state">{{$t.Account.State}}</span> · admission sees <span class="state">{{$t.Account.KernelLifecycle}}</span> · {{if $t.Account.MayAdmit}}admits principals{{else}}admits nobody{{end}}</p>
<p class="muted">Tenant epoch {{$t.Account.TenantEpoch}} · recovery-auth epoch {{$t.Account.RecoveryAuthEpoch}} · last receipt sequence {{$t.Account.LastReceiptSequence}} · residency {{join $t.Account.Regions ", "}}</p>
</div>

<h2>Lifecycle</h2>
{{if .Data.Verbs}}
<p class="muted">Each of these is a request. The transition it opens is finished by a security receipt the recovery journal issues and the broker consumes — never by this page — so the state you land in is the waiting one, not the destination.</p>
{{range .Data.Verbs}}
<form method="post" action="/admin/tenants/{{$t.Account.TenantId}}/lifecycle" class="panel">
<input type="hidden" name="step" value="{{.Step}}">
<input type="hidden" name="expectedTenantEpoch" value="{{$t.Account.TenantEpoch}}">
<strong>{{.Label}}</strong> <span class="muted">→ <span class="state">{{.Reaches}}</span></span>
<p class="muted">{{.Note}}</p>
<label>Reason <input name="reason" required maxlength="500"></label>
<div class="verbs"><button class="primary">{{.Label}}</button></div>
</form>
{{end}}
{{else}}
<div class="empty">This tenant's state offers an operator no step. The transitions out of <span class="state">{{$t.Account.State}}</span> are the broker's: they either consume a security receipt or are steps of a suspension or an offboarding that a worker drives. Six disabled buttons would be a worse answer than none.</div>
{{end}}

<h2>Placement</h2>
{{with $t.Placement}}
<div class="panel">
<p>Cell <span class="id">{{.Cell}}</span> in <span class="id">{{.Region}}</span> · <span class="state">{{.State}}</span> · placement epoch {{.Epoch}}{{with .TargetCell}} · moving to <span class="id">{{.}}</span>{{end}}</p>
<p class="muted">Read-only here. A placement change is gated on a placement start fence receipt, and this slice has no lane that issues one.</p>
</div>
{{else}}<div class="empty">No placement. An account that has never been placed serves from no cell, and admission refuses every principal until one exists.</div>{{end}}

<h2>Entitlements</h2>
{{with $t.Entitlements}}
<div class="panel">
<p>Policy version {{.PolicyVersion}} · budget policy <span class="id">{{.BudgetPolicy}}</span></p>
{{if .Quotas}}
<table>
<tr><th>Feature</th><th>Quota</th></tr>
{{range .Quotas}}<tr><td class="id">{{.Feature}}</td><td>{{.Quota}}</td></tr>{{end}}
</table>
{{else}}<p class="muted">The profile entitles no feature, so it permits nothing.</p>{{end}}
<p class="muted">Read-only here. Revising a profile compares an expected policy version this slice has no use case for; the budget reference is named and its amount is not this context's fact.</p>
</div>
{{else}}<div class="empty">No entitlement profile. Admission refuses a tenant whose profile it cannot read.</div>{{end}}

<h2>Memberships</h2>
<p class="muted">A membership is the only thing that says a subject belongs here. Admission asks this and nothing else, so a tenant with no membership admits nobody however healthy its account.</p>
{{if .Data.Memberships}}
{{range .Data.Memberships}}
<div class="panel">
<p><strong class="id">{{.Subject}}</strong> · version {{.Version}} · {{if .Active}}<span class="state">active</span>{{else}}<span class="state">revoked</span>{{end}}</p>
<p class="muted">Grants: {{if .Grants}}{{join .Grants ", "}}{{else}}none{{end}}</p>
{{if .Active}}
<form method="post" action="/admin/tenants/{{$t.Account.TenantId}}/memberships">
<input type="hidden" name="change" value="change_grants">
<input type="hidden" name="subject" value="{{.Subject}}">
<input type="hidden" name="expectedVersion" value="{{.Version}}">
{{$held := .Held}}
{{range $.Data.KnownGrants}}<label class="check"><input type="checkbox" name="grants" value="{{.}}"{{if index $held .}} checked{{end}}> <span class="id">{{.}}</span></label>{{end}}
<div class="verbs"><button>Change grants</button></div>
</form>
<form method="post" action="/admin/tenants/{{$t.Account.TenantId}}/memberships">
<input type="hidden" name="change" value="revoke">
<input type="hidden" name="subject" value="{{.Subject}}">
<input type="hidden" name="expectedVersion" value="{{.Version}}">
<div class="verbs"><button>Revoke</button></div>
</form>
<p class="muted">Changing grants and revoking both move the version, which fences every context already issued against the old one. Removing every grant is refused: to remove all access, revoke.</p>
{{else}}
<p class="muted">Revoked. It is not changed again and not revoked twice: either would advance the version and tell you something happened when nothing did.</p>
{{end}}
</div>
{{end}}
{{if .Data.NextCursor}}<p><a href="/admin/tenants/{{$t.Account.TenantId}}?cursor={{.Data.NextCursor}}">Next page</a></p>{{end}}
{{else}}<div class="empty">No memberships in this tenant. A tenant with no membership admits nobody.</div>{{end}}

<h2>Grant a membership</h2>
<form method="post" action="/admin/tenants/{{$t.Account.TenantId}}/memberships" class="panel">
<input type="hidden" name="change" value="grant">
<label>Subject <input name="subject" required maxlength="200"></label>
{{range .Data.KnownGrants}}<label class="check"><input type="checkbox" name="grants" value="{{.}}"> <span class="id">{{.}}</span></label>{{end}}
<p class="muted">The grants offered are the paired fixtures' register. A grant this console does not know cannot be granted from here, which is the register doing its job.</p>
<div class="verbs"><button class="primary">Grant membership</button></div>
</form>
{{template "layout_foot" .}}{{end}}
`
