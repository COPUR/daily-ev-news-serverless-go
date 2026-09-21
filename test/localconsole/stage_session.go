package main

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/adapters/inbound"
)

// The Session stage is Tenant Management as the operator sees it: the tenant
// switcher. Its one page asks the real selection route (session.tenant.select,
// BOM FN-API-10) whether the operator may act in the tenant they chose, for
// the bounded context they name, and shows exactly what came back — the
// lifecycle, the versions and the grants on a 200, or the one flat refusal.
//
// The internal decision route (FN-API-11) is not mounted: a composition root
// binds it to a private listener, and the console's other stages reach the
// use case in process instead, which is the same answer without the hop.

type sessionStage struct {
	handler *inbound.Handler
	log     *slog.Logger
	ids     sk.IdGenerator
}

func newSessionStage(adm *admissions, clock sk.Clock, log *slog.Logger) (*sessionStage, error) {
	// The selection route holds its own admission source for the decision
	// route it does not mount here; the bootstrap route asks the use case
	// directly. The context it is bound to is Tenant Management's own.
	source, err := adm.For("tenantmanagement")
	if err != nil {
		return nil, err
	}
	handler, err := inbound.NewHandler(adm.svc, httpauth.RequestContextPrincipals{}, source, clock, inbound.Options{
		MaxStaleness: admissionStaleness, Logger: log,
	})
	if err != nil {
		return nil, err
	}
	return &sessionStage{handler: handler, log: log, ids: adm.ids}, nil
}

func (s *sessionStage) Slug() string { return "session" }
func (s *sessionStage) Name() string { return "Session" }
func (s *sessionStage) Summary() string {
	return "Tenant Management: which tenant this operator may act in, with which grants, right now. Every other stage asks the same question on every request; this page shows the answer."
}
func (s *sessionStage) Templates() string { return sessionTemplates }

func (s *sessionStage) Mount(mux *http.ServeMux) {
	mux.Handle("/v1/session/", s.handler.Routes())
}

func (s *sessionStage) Pages(mux *http.ServeMux, c *Console) {
	mux.HandleFunc("GET /session", func(w http.ResponseWriter, r *http.Request) { s.show(w, r, c) })
}

// selectionWire is the selection result as this client reads it.
type selectionWire struct {
	TenantId           string    `json:"tenantId"`
	Subject            string    `json:"subject"`
	Lifecycle          string    `json:"lifecycle"`
	MembershipVersion  uint64    `json:"membershipVersion"`
	EntitlementVersion uint64    `json:"entitlementVersion"`
	DecidedAt          time.Time `json:"decidedAt"`
	Grants             []string  `json:"grants"`
}

type sessionData struct {
	Context   string
	Contexts  []string
	Selection *selectionWire
	Refusal   *refusalView
}

func (s *sessionStage) view() *stageView {
	return &stageView{Slug: s.Slug(), Name: s.Name(), Summary: s.Summary(), Current: true}
}

// show posts the operator's chosen tenant to the selection route for the
// context asked for, and renders the answer. A refusal is rendered on this
// page rather than on the refusal page, because here the refusal is the
// content: the operator came to see whether they are admitted.
func (s *sessionStage) show(w http.ResponseWriter, r *http.Request, c *Console) {
	tenant := c.operators.tenant(r)
	if tenant == "" {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	boundedContext := r.URL.Query().Get("context")
	if boundedContext == "" {
		boundedContext = "content"
	}
	data := sessionData{Context: boundedContext, Contexts: stageContexts}
	rep := c.call(r, http.MethodPost, inbound.SessionTenantSelectionsPath, map[string]any{
		"tenantId": tenant, "nonce": s.ids.NewId(), "context": boundedContext,
	})
	if rep.OK() {
		var selection selectionWire
		if err := rep.Decode(&selection); err != nil {
			c.refused(w, r, s, reply{Status: 500, Code: "unexpected_response", Message: err.Error()}, "/session")
			return
		}
		data.Selection = &selection
	} else {
		data.Refusal = &refusalView{Status: rep.Status, Code: rep.Code, Message: rep.Message, Copy: c.copyFor(s.Slug(), rep.Code)}
	}
	c.render(w, r, http.StatusOK, "session", page{Title: "Session", Stage: s.view(), Data: data})
}

const sessionTemplates = `
{{define "session"}}{{template "layout_head" .}}
<h1>Session</h1>
<p class="muted">{{.Stage.Summary}}</p>
<form method="get" action="/session">
<fieldset><legend>Ask for a bounded context</legend>
<label>Context <select name="context">{{range .Data.Contexts}}<option value="{{.}}"{{if eq . $.Data.Context}} selected{{end}}>{{.}}</option>{{end}}</select></label>
<p class="muted">A selection is per context: Tenant Management reads the tenant's authority binding for the context named, and a tenant with no binding for it is not admitted to it.</p>
</fieldset>
<button class="primary">Ask Tenant Management</button>
</form>
{{with .Data.Selection}}
<div class="ok">Admitted to <code>{{.TenantId}}</code> as <code>{{.Subject}}</code> for <code>{{$.Data.Context}}</code>.</div>
<table>
<tr><th>Lifecycle</th><th>Membership version</th><th>Entitlement version</th><th>Decided at</th></tr>
<tr><td><span class="state">{{.Lifecycle}}</span></td><td>{{.MembershipVersion}}</td><td>{{.EntitlementVersion}}</td><td>{{.DecidedAt}}</td></tr>
</table>
<h2>Grants on this membership</h2>
{{if .Grants}}<ul>{{range .Grants}}<li><code>{{.}}</code></li>{{end}}</ul>
{{else}}<div class="empty">An admitted membership with no grants can read nothing and change nothing.</div>{{end}}
<p class="muted">The decision is dated and is reused for minutes, never for a session: every stage asks again on every request.</p>
{{end}}
{{with .Data.Refusal}}
<div class="refusal"><strong>{{.Status}}</strong> <span class="code">{{.Code}}</span><br>{{.Copy}}<br><span class="muted">{{.Message}}</span></div>
<p class="muted">Every admission failure is this one answer. Whether the membership is missing, the tenant suspended or the decision stale is not said here; it is in Tenant Management's log.</p>
{{end}}
{{template "layout_foot" .}}{{end}}
`
