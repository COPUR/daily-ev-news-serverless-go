package main

import (
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The Assemble stage is the Newsletter context: the ASSEMBLE step of the
// pipeline, where approved articles are assembled into an issue, versioned,
// approved by a person and recorded as sent. Its pages are derived from
// internal/newsletter/domain/state.go — the lifecycle verbs a page offers are
// exactly the pairs legal from the document's state, read from the table at
// request time — and from the wire contract in
// internal/newsletter/adapters/inbound. Two verbs are not table pairs: a new
// version and a rollback leave the document in DRAFT, and their legality is
// the aggregate's guard (document.go, AddVersion and RollBackTo refuse a SENT
// or ARCHIVED document with version_immutable). assembleVersionable derives
// them from the same table, and the test checks it against the guard.
//
// The saved surface design (scratchpad fleet/design-newsletter.json) predates
// the adapter and says "no inbound adapter exists" and "admission answered by
// pendingAdmission": both are stale at this HEAD, where the adapter is real
// and admission is Tenant Management's use case. Everything else in the
// design matches the code; where this file departs from it, a comment says so.

type assembleStage struct {
	handler *inbound.Handler
	log     *slog.Logger
}

// newAssembleStage builds Newsletter's real adapter over its in-memory store
// the way the adapter's own tests do: one outbound.Store satisfies both the
// NewsletterRepository and the ContentStore ports (Documents and Bodies), the
// application service is wired over them, and the handler admits through the
// source the integrator hands it for the "newsletter" bounded context. No
// extra harness input is needed beyond the console placement, which is the
// cell the store commits in, as it is for the Content stage: no
// cmd/newsletter-* composition root exists and the context has no gateway to
// another context.
func newAssembleStage(admission httpauth.AdmissionSource, clock sk.Clock, log *slog.Logger, placement string, opts ...stageOption) (*assembleStage, error) {
	cfg := newStageConfig(opts)
	cell, err := keygrammar.ParseCellId(placement)
	if err != nil {
		return nil, err
	}
	store, err := outbound.NewStore(cell)
	if err != nil {
		return nil, err
	}
	svc, err := application.NewService(store.Documents(), store.Bodies(), clock, cfg.ids)
	if err != nil {
		return nil, err
	}
	handler, err := inbound.NewHandler(svc, httpauth.RequestContextPrincipals{}, admission, clock, inbound.Options{
		MaxStaleness: admissionStaleness, Logger: log,
	})
	if err != nil {
		return nil, err
	}
	return &assembleStage{handler: handler, log: log}, nil
}

func (s *assembleStage) Slug() string      { return "assemble" }
func (s *assembleStage) Name() string      { return "Assemble" }
func (s *assembleStage) Templates() string { return assembleTemplates }
func (s *assembleStage) Summary() string {
	return "Newsletter: approved articles are assembled into an issue, versioned, approved by a person against exact bytes, and recorded as sent. DRAFT → APPROVED → SENT → ARCHIVED; a new version or a rollback after approval returns to DRAFT and drops the approval; archival is terminal and keeps every version readable."
}

// RefusalCopy is the operator's words for the codes Newsletter's problem.go
// answers that the shared set lacks. Keyed on the code, never the message.
func (s *assembleStage) RefusalCopy() map[string]string {
	return map[string]string{
		"newsletter_not_found":      "There is no newsletter with that identifier in this tenant.",
		"newsletter_already_exists": "A newsletter with that identifier already exists in this tenant. Leave the identifier empty and the route mints one.",
		"version_immutable":         "A sent or archived newsletter takes no new versions, so it cannot be revised or rolled back. A correction is a new issue.",
		"approval_stale":            "The version, content hash or items named are not what this newsletter holds now. Read the latest version again and decide again.",
		"not_approved":              "This newsletter carries no approval, so it cannot be recorded as sent.",
		"invalid_version":           "The version named does not exist, is already the latest (a rollback to it would change nothing), or the newsletter has reached its limit of " + strconv.Itoa(domain.MaxVersionsPerDocument) + " versions and needs to become a new issue.",
		"model_may_not_approve":     "Deciding what readers receive is a person's decision. The route refused because the acting principal is not a person; no grant lets a machine decide.",
	}
}

// Mount attaches Newsletter's real routes. Both patterns are needed: the
// collection and everything under it.
func (s *assembleStage) Mount(mux *http.ServeMux) {
	routes := s.handler.Routes()
	mux.Handle("/v1/tenants/{tenantId}/newsletters", routes)
	mux.Handle("/v1/tenants/{tenantId}/newsletters/", routes)
}

func (s *assembleStage) Pages(mux *http.ServeMux, c *Console) {
	mux.HandleFunc("GET /assemble", func(w http.ResponseWriter, r *http.Request) { s.list(w, r, c) })
	mux.HandleFunc("POST /assemble/create", func(w http.ResponseWriter, r *http.Request) { s.create(w, r, c) })
	mux.HandleFunc("GET /assemble/{newsletterId}", func(w http.ResponseWriter, r *http.Request) { s.detail(w, r, c) })
	mux.HandleFunc("GET /assemble/{newsletterId}/versions/{number}", func(w http.ResponseWriter, r *http.Request) { s.version(w, r, c) })
	mux.HandleFunc("POST /assemble/{newsletterId}/{action}", func(w http.ResponseWriter, r *http.Request) { s.act(w, r, c) })
}

// --- the wire contract, as this client reads it -------------------------------

type newsletterWire struct {
	NewsletterId    string `json:"newsletterId"`
	Title           string `json:"title"`
	State           string `json:"state"`
	LatestVersion   uint64 `json:"latestVersion"`
	LatestHash      string `json:"latestHash"`
	VersionCount    int    `json:"versionCount"`
	ApprovedVersion uint64 `json:"approvedVersion"`
	ApprovedBy      string `json:"approvedBy"`
	Version         uint64 `json:"version"`
}

// newsletterSummaryWire is one row of a listing: no body, no items.
type newsletterSummaryWire struct {
	NewsletterId  string `json:"newsletterId"`
	Title         string `json:"title"`
	State         string `json:"state"`
	LatestVersion uint64 `json:"latestVersion"`
	VersionCount  int    `json:"versionCount"`
	ApprovedBy    string `json:"approvedBy"`
	Version       uint64 `json:"version"`
}

type newsletterListWire struct {
	Items      []newsletterSummaryWire `json:"items"`
	NextCursor string                  `json:"nextCursor,omitempty"`
}

// newsletterItemWire is one article and the exact revision an issue included.
// It is both what the version route answers and what every command sends.
type newsletterItemWire struct {
	ArticleId string `json:"articleId"`
	Revision  uint64 `json:"revision"`
}

type newsletterVersionWire struct {
	Number      uint64               `json:"number"`
	ContentHash string               `json:"contentHash"`
	Items       []newsletterItemWire `json:"items"`
	Actor       string               `json:"actor"`
	Model       string               `json:"model"`
	ByModel     bool                 `json:"byModel"`
	DerivedFrom uint64               `json:"derivedFrom"`
	Body        string               `json:"body"`
}

// --- verbs from the table -------------------------------------------------------

// assembleVerb is one lifecycle action legal from a state, with the state it
// leads to.
type assembleVerb struct {
	Action string
	To     string
	Label  string
}

// assembleActions maps the state a table pair leads to onto the command that
// causes it. The table names no actions of its own; each target state is
// reached by exactly one command, so the target is the key. DRAFT is absent
// on purpose: APPROVED → DRAFT is the effect of a new version or a rollback,
// which assembleVersionable offers, and never a command of its own.
var assembleActions = map[domain.DocumentState]string{
	domain.StateApproved: "approve",
	domain.StateSent:     "mark_sent",
	domain.StateArchived: "archive",
}

// assembleVerbsFor reads the transition table. It is the only place the
// console decides which lifecycle verbs to offer, and it decides nothing
// itself: a pair domain.CheckTransition refuses is absent from the page.
func assembleVerbsFor(state string) []assembleVerb {
	from, err := domain.ParseDocumentState(state)
	if err != nil {
		return nil
	}
	var out []assembleVerb
	for _, to := range domain.AllDocumentStates() {
		if domain.CheckTransition(from, to) != nil {
			continue
		}
		action, ok := assembleActions[to]
		if !ok {
			continue
		}
		out = append(out, assembleVerb{Action: action, To: string(to), Label: assembleVerbLabels[action]})
	}
	return out
}

// assembleVersionable says whether a new version or a rollback is offered.
// Neither is a table pair: both leave the document in DRAFT, so they are
// offered where DRAFT is the current state or the table reaches DRAFT from
// it. That is the aggregate's guard read from the table — AddVersion and
// RollBackTo refuse exactly SENT and ARCHIVED (version_immutable) — and the
// stage test holds the two sources together.
func assembleVersionable(state string) bool {
	from, err := domain.ParseDocumentState(state)
	if err != nil {
		return false
	}
	return from == domain.StateDraft || domain.CheckTransition(from, domain.StateDraft) == nil
}

// assembleVerbLabels are the operator's words for each action. An action with
// no label shows its name, so a new transition is never hidden by a missing
// entry.
var assembleVerbLabels = map[string]string{
	"approve":   "Approve",
	"mark_sent": "Record as sent",
	"archive":   "Archive",
}

// assembleVerbRoutes is the transport mapping from an action to Newsletter's
// sub-resource. This is not the verb set — the set is the table's and the
// guard's — it is where each verb is sent. Every one is a POST.
var assembleVerbRoutes = map[string]string{
	"approve":     "/approval",
	"mark_sent":   "/sending",
	"archive":     "/archival",
	"new_version": "/versions",
	"roll_back":   "/rollbacks",
}

// --- pages ----------------------------------------------------------------------

// assembleBounds are the domain's and the application's limits, shown on the
// forms from the constants so that the copy cannot drift from them.
type assembleBounds struct {
	Title, Items, Body, Versions int
}

func assembleBoundsNow() assembleBounds {
	return assembleBounds{
		Title: domain.MaxTitleLength, Items: domain.MaxItemsPerVersion,
		Body: application.MaxBodyBytes, Versions: domain.MaxVersionsPerDocument,
	}
}

// assemblePageSizes is the bounded choice a list offers; the route clamps
// anything else and the page never takes free text.
var assemblePageSizes = []int{25, 50, 100}

type assembleListData struct {
	Items      []newsletterSummaryWire
	Limit      int
	Limits     []int
	Cursor     string
	NextCursor string
	Notice     string
	Bounds     assembleBounds
}

type assembleDetailData struct {
	Doc         newsletterWire
	Latest      newsletterVersionWire
	Verbs       []assembleVerb
	Versionable bool
	RollBackTo  []uint64
	History     []uint64
	NextNumber  uint64
	Items       string
	Notice      string
	Bounds      assembleBounds
}

type assembleVersionData struct {
	Doc          newsletterWire
	Version      newsletterVersionWire
	RollBackable bool
	WhyNot       string
	NextNumber   uint64
	Notice       string
}

func (s *assembleStage) view() *stageView {
	return &stageView{Slug: s.Slug(), Name: s.Name(), Summary: s.Summary(), Current: true}
}

func (s *assembleStage) collection(c *Console, r *http.Request) (string, bool) {
	tenant := c.operators.tenant(r)
	if tenant == "" {
		return "", false
	}
	return "/v1/tenants/" + url.PathEscape(tenant) + "/newsletters", true
}

// readDocument reads one newsletter through its route.
func (s *assembleStage) readDocument(c *Console, r *http.Request, base, id string) (newsletterWire, reply) {
	var doc newsletterWire
	rep := c.call(r, http.MethodGet, base+"/"+url.PathEscape(id), nil)
	if !rep.OK() {
		return doc, rep
	}
	if err := rep.Decode(&doc); err != nil {
		return doc, reply{Status: http.StatusInternalServerError, Code: "unexpected_response", Message: err.Error()}
	}
	return doc, rep
}

// readVersion reads one version through its route. The number is passed
// through as the page received it: the route decides what it names.
func (s *assembleStage) readVersion(c *Console, r *http.Request, base, id, number string) (newsletterVersionWire, reply) {
	var version newsletterVersionWire
	rep := c.call(r, http.MethodGet, base+"/"+url.PathEscape(id)+"/versions/"+url.PathEscape(number), nil)
	if !rep.OK() {
		return version, rep
	}
	if err := rep.Decode(&version); err != nil {
		return version, reply{Status: http.StatusInternalServerError, Code: "unexpected_response", Message: err.Error()}
	}
	return version, rep
}

func (s *assembleStage) list(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.collection(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	limit := 50
	if asked, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil {
		for _, size := range assemblePageSizes {
			if asked == size {
				limit = asked
			}
		}
	}
	// The cursor goes back verbatim: it is the route's, and the page neither
	// reads it nor renders it as text.
	cursor := r.URL.Query().Get("cursor")
	query := "?limit=" + strconv.Itoa(limit)
	if cursor != "" {
		query += "&cursor=" + url.QueryEscape(cursor)
	}
	rep := c.call(r, http.MethodGet, base+query, nil)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/assemble")
		return
	}
	var pageWire newsletterListWire
	if err := rep.Decode(&pageWire); err != nil {
		c.refused(w, r, s, reply{Status: http.StatusInternalServerError, Code: "unexpected_response", Message: err.Error()}, "/assemble")
		return
	}
	c.render(w, r, http.StatusOK, "assemble_list", page{Title: "Assemble", Stage: s.view(), Data: assembleListData{
		Items: pageWire.Items, Limit: limit, Limits: assemblePageSizes, Cursor: cursor, NextCursor: pageWire.NextCursor,
		Notice: assembleNotice(r), Bounds: assembleBoundsNow(),
	}})
}

func (s *assembleStage) detail(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.collection(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	id := r.PathValue("newsletterId")
	doc, rep := s.readDocument(c, r, base, id)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/assemble")
		return
	}
	latest, rep := s.readVersion(c, r, base, id, strconv.FormatUint(doc.LatestVersion, 10))
	if !rep.OK() {
		c.refused(w, r, s, rep, "/assemble")
		return
	}
	versionable := assembleVersionable(doc.State)
	var rollBackTo []uint64
	if versionable {
		// Rolling back to the latest would change nothing and the aggregate
		// refuses it, so the targets are every earlier version; a document
		// with one version has none and the form is not offered.
		for n := uint64(1); n < doc.LatestVersion; n++ {
			rollBackTo = append(rollBackTo, n)
		}
	}
	var history []uint64
	for n := uint64(1); n <= uint64(doc.VersionCount); n++ {
		history = append(history, n)
	}
	c.render(w, r, http.StatusOK, "assemble_detail", page{Title: "Assemble · " + doc.Title, Stage: s.view(), Data: assembleDetailData{
		Doc: doc, Latest: latest, Verbs: assembleVerbsFor(doc.State), Versionable: versionable,
		RollBackTo: rollBackTo, History: history, NextNumber: doc.LatestVersion + 1,
		Items: assembleItemsText(latest.Items), Notice: assembleNotice(r), Bounds: assembleBoundsNow(),
	}})
}

func (s *assembleStage) version(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.collection(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	id, number := r.PathValue("newsletterId"), r.PathValue("number")
	doc, rep := s.readDocument(c, r, base, id)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/assemble")
		return
	}
	version, rep := s.readVersion(c, r, base, id, number)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/assemble/"+url.PathEscape(id))
		return
	}
	data := assembleVersionData{Doc: doc, Version: version, NextNumber: doc.LatestVersion + 1, Notice: assembleNotice(r)}
	switch {
	case !assembleVersionable(doc.State):
		data.WhyNot = "A " + doc.State + " newsletter takes no new versions, so it cannot be rolled back. A correction is a new issue."
	case version.Number >= doc.LatestVersion:
		data.WhyNot = "This is the latest version. Rolling back to it would change nothing, and the route would refuse it."
	default:
		data.RollBackable = true
	}
	c.render(w, r, http.StatusOK, "assemble_version", page{
		Title: "Assemble · " + doc.Title + " · version " + strconv.FormatUint(version.Number, 10), Stage: s.view(), Data: data,
	})
}

// create sends the harness-only create. The route mints the identifier when
// the form leaves it empty; a create names no prior version, so the form
// carries none.
func (s *assembleStage) create(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.collection(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	values, err := form(r)
	if err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	body := map[string]any{
		"newsletterId": values.Get("newsletterId"), "title": values.Get("title"), "body": values.Get("body"),
		"items": assembleItems(values), "model": values.Get("model"),
	}
	rep := c.call(r, http.MethodPost, base, body)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/assemble")
		return
	}
	var created newsletterWire
	_ = rep.Decode(&created)
	http.Redirect(w, r, "/assemble/"+url.PathEscape(created.NewsletterId)+"?ok=created", http.StatusSeeOther)
}

// act sends one verb to its route. The verb must be one the table or the
// guard allows from the document's state as the page saw it; the route
// re-checks that against the current state, and a stale page gets the real
// refusal.
func (s *assembleStage) act(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.collection(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	id, action := r.PathValue("newsletterId"), r.PathValue("action")
	suffix, known := assembleVerbRoutes[action]
	if !known {
		http.NotFound(w, r)
		return
	}
	values, err := form(r)
	if err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	expected, err := strconv.ParseUint(values.Get("expectedVersion"), 10, 64)
	if err != nil || expected == 0 {
		// In this application expectedVersion 0 means "whatever is there
		// now" (the use case skips the check and derives the value on
		// commit). The page never sends it: every form carries the version it
		// read, and a form that lost it would attach the operator's decision
		// to a document they did not see. This is a check on the page's own
		// form, not a rule about the newsletter; whether the route should
		// refuse 0 is the context owner's contract question.
		http.Error(w, "bad form: the page lost the version it read; reload the newsletter and decide again", http.StatusBadRequest)
		return
	}
	body := map[string]any{"expectedVersion": expected}
	switch action {
	case "new_version":
		body["body"], body["items"], body["model"] = values.Get("body"), assembleItems(values), values.Get("model")
	case "roll_back":
		to, _ := strconv.ParseUint(values.Get("toVersion"), 10, 64)
		body["toVersion"] = to
	case "approve":
		// Approve what was read: the version number, hash and items came
		// from the version route and go back as they were.
		number, _ := strconv.ParseUint(values.Get("versionNumber"), 10, 64)
		body["versionNumber"], body["contentHash"], body["items"] = number, values.Get("contentHash"), assembleItems(values)
	case "archive":
		body["reason"] = values.Get("reason")
	}
	rep := c.call(r, http.MethodPost, base+"/"+url.PathEscape(id)+suffix, body)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/assemble/"+url.PathEscape(id))
		return
	}
	http.Redirect(w, r, "/assemble/"+url.PathEscape(id)+"?ok="+action, http.StatusSeeOther)
}

// assembleItems reads the items a form carries: one per line in a textarea
// named items, or one per hidden input named item, each "articleId revision".
// A line the grammar cannot read is sent as the route would see it — an id
// with revision 0 — so the route's own refusal is what the operator gets.
func assembleItems(values url.Values) []newsletterItemWire {
	lines := append([]string{}, values["item"]...)
	lines = append(lines, strings.Split(values.Get("items"), "\n")...)
	out := []newsletterItemWire{}
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		item := newsletterItemWire{ArticleId: fields[0]}
		if len(fields) > 1 {
			item.Revision, _ = strconv.ParseUint(fields[1], 10, 64)
		}
		out = append(out, item)
	}
	return out
}

// assembleItemsText writes items in the form grammar, to seed a new-version
// form from the version the operator is reading.
func assembleItemsText(items []newsletterItemWire) string {
	lines := make([]string, 0, len(items))
	for _, item := range items {
		lines = append(lines, item.ArticleId+" "+strconv.FormatUint(item.Revision, 10))
	}
	return strings.Join(lines, "\n")
}

// assembleNotices are the operator's words for what just happened, keyed on
// the flag the redirect carried.
var assembleNotices = map[string]string{
	"created":     "Created: a newsletter and its version 1 in one call, through the harness-only route.",
	"new_version": "A new version was appended. The newsletter is in DRAFT; an approval it carried was dropped, because content nobody approved must not inherit somebody's name.",
	"roll_back":   "Rolled back: a new version holding what the earlier one held. Nothing was removed.",
	"approve":     "Approved. The approval binds this exact version, content hash and item set to your name.",
	"mark_sent":   "Recorded as sent. Nothing was performed: the route records the fact and answered when the record was committed.",
	"archive":     "Archived. This is terminal; the versions stay readable.",
}

func assembleNotice(r *http.Request) string {
	return assembleNotices[r.URL.Query().Get("ok")]
}

const assembleTemplates = `
{{define "assemble_list"}}{{template "layout_head" .}}
<h1>Assemble</h1>
<p class="muted">{{.Stage.Summary}}</p>
{{with .Data.Notice}}<div class="ok">{{.}}</div>{{end}}
{{if .Data.Items}}
<table>
<tr><th>Newsletter</th><th>Title</th><th>State</th><th>Latest version</th><th>Approved by</th><th>Version</th></tr>
{{range .Data.Items}}<tr>
<td><a class="id" href="/assemble/{{.NewsletterId}}">{{.NewsletterId}}</a></td>
<td>{{.Title}}</td>
<td><span class="state">{{.State}}</span></td>
<td>{{.LatestVersion}} of {{.VersionCount}}</td>
<td>{{if .ApprovedBy}}<code>{{.ApprovedBy}}</code>{{else}}<span class="muted">none</span>{{end}}</td>
<td>{{.Version}}</td>
</tr>{{end}}
</table>
{{else}}<div class="empty">No newsletters in this tenant{{if .Data.Cursor}} beyond this page{{end}}. A newsletter is created together with its first version; there is no empty newsletter. A newsletter that belongs to another tenant is simply not here.</div>{{end}}
<p class="muted">Every state on one page: the route offers no state filter, and rows are in identifier order, not time order. Rows offer no verbs: every command needs the version of a freshly read newsletter, and an approval needs the items only the version read carries.</p>
<form method="get" action="/assemble" class="inline">
<label>Page size <select name="limit">{{range .Data.Limits}}<option value="{{.}}"{{if eq . $.Data.Limit}} selected{{end}}>{{.}}</option>{{end}}</select></label>
<button>Show</button>
</form>
{{if .Data.NextCursor}}<p><a href="/assemble?limit={{.Data.Limit}}&amp;cursor={{.Data.NextCursor}}">Next page</a></p>{{end}}

<h2>Create a newsletter <span class="state">harness only</span></h2>
<div class="panel">
<p class="muted">This synchronous create is a harness route, not a target route: the target's build is a command onto a queue with no Go type yet, and this is the only way to seed a document over the in-memory adapters. A newsletter is created together with its version 1; the route answers 201.</p>
<form method="post" action="/assemble/create">
<fieldset><legend>A newsletter and its version 1</legend>
<label>Newsletter id <span class="muted">(optional; the route mints one)</span> <input name="newsletterId" placeholder="nws_ followed by 22 characters of 0-9 a-z without i, l, o, u"></label>
<label>Title <span class="muted">(one line, at most {{.Data.Bounds.Title}} characters)</span> <input name="title" required></label>
<label>Items <span class="muted">(one per line: an article id, a space, the exact revision it included; 1 to {{.Data.Bounds.Items}}, no article twice)</span> <textarea name="items" required placeholder="art_ followed by 22 characters, a space, a revision above 0"></textarea></label>
<label>Body <span class="muted">(the rendered content, 1 to {{.Data.Bounds.Body}} bytes; the route hashes it)</span> <textarea name="body" required></textarea></label>
<label>Model <span class="muted">(optional; names the model that wrote the body and records you as the person who asked; leave empty when a person wrote it)</span> <input name="model"></label>
</fieldset>
<button class="primary">Create newsletter</button>
</form>
</div>
{{template "layout_foot" .}}{{end}}

{{define "assemble_detail"}}{{template "layout_head" .}}
{{$d := .Data.Doc}}{{$v := .Data.Latest}}
<h1>{{$d.Title}}</h1>
<p><span class="id">{{$d.NewsletterId}}</span> · <span class="state">{{$d.State}}</span> · version {{$d.Version}} · latest version {{$d.LatestVersion}} of {{$d.VersionCount}}{{if $d.ApprovedVersion}} · version {{$d.ApprovedVersion}} approved by <code>{{$d.ApprovedBy}}</code>{{end}}</p>
{{with .Data.Notice}}<div class="ok">{{.}}</div>{{end}}
<div class="panel">
<h2>Latest version {{$v.Number}}</h2>
<p class="muted">Content hash <code>{{$v.ContentHash}}</code> · {{if $v.ByModel}}model-written, requested by <code>{{$v.Actor}}</code>{{else}}written by <code>{{$v.Actor}}</code>{{end}}{{if $v.DerivedFrom}} · a rollback to version {{$v.DerivedFrom}}{{end}}</p>
<table>
<tr><th>Article</th><th>Revision</th></tr>
{{range $v.Items}}<tr><td><a class="id" href="/review/{{.ArticleId}}">{{.ArticleId}}</a></td><td>{{.Revision}}</td></tr>{{end}}
</table>
<pre style="white-space: pre-wrap">{{$v.Body}}</pre>
<p class="muted">Versions are append-only; nothing edits one in place. A change is a new version with its own provenance.</p>
</div>

<h2>History</h2>
<p>{{range .Data.History}}<a href="/assemble/{{$d.NewsletterId}}/versions/{{.}}">version {{.}}</a> {{end}}</p>
<p class="muted">No route lists versions; each link reads one.</p>

<h2>What can happen next</h2>
{{if or .Data.Verbs .Data.Versionable}}
<p class="muted">These are the transitions the table allows from <span class="state">{{$d.State}}</span>, and the version verbs the aggregate does not refuse in it. An action the route would refuse by state is not offered. A grant the membership lacks is not visible here: the route answers <code>not_admitted</code>, the same as for any other admission failure.</p>
{{range .Data.Verbs}}
<form method="post" action="/assemble/{{$d.NewsletterId}}/{{.Action}}" class="panel">
<input type="hidden" name="expectedVersion" value="{{$d.Version}}">
<strong>{{if .Label}}{{.Label}}{{else}}{{.Action}}{{end}}</strong> <span class="muted">→ {{.To}}</span>
{{if eq .Action "approve"}}
<input type="hidden" name="versionNumber" value="{{$v.Number}}">
<input type="hidden" name="contentHash" value="{{$v.ContentHash}}">
{{range $v.Items}}<input type="hidden" name="item" value="{{.ArticleId}} {{.Revision}}">{{end}}
<p class="muted">Approve what you just read: the approval binds version {{$v.Number}}, hash <code>{{$v.ContentHash}}</code> and the {{len $v.Items}} items above to your name. If a newer version exists, the route refuses and nothing is rebound.</p>
{{end}}
{{if eq .Action "mark_sent"}}<p class="muted">Records that the approved version went to readers. The route performs nothing and answers 200 when the record is committed.</p>{{end}}
{{if eq .Action "archive"}}<label>Reason <input name="reason"></label>
<p class="muted">Terminal. An archived newsletter gets no verbs at all; its versions stay readable.</p>{{end}}
<button class="primary">{{if .Label}}{{.Label}}{{else}}{{.Action}}{{end}}</button>
</form>
{{end}}
{{if .Data.Versionable}}
<form method="post" action="/assemble/{{$d.NewsletterId}}/new_version" class="panel">
<input type="hidden" name="expectedVersion" value="{{$d.Version}}">
<strong>New version</strong> <span class="muted">→ DRAFT</span>
{{if $d.ApprovedVersion}}<p class="muted">This newsletter is approved. A new version returns it to DRAFT and drops the approval: content nobody approved must not inherit somebody's name.</p>{{end}}
<label>Items <span class="muted">(one per line: an article id, a space, the exact revision; 1 to {{$.Data.Bounds.Items}}, no article twice)</span> <textarea name="items" required>{{$.Data.Items}}</textarea></label>
<label>Body <span class="muted">(1 to {{$.Data.Bounds.Body}} bytes)</span> <textarea name="body" required>{{$v.Body}}</textarea></label>
<label>Model <span class="muted">(optional; names the model that wrote the body and records you as the person who asked)</span> <input name="model"></label>
<button>Append as version {{$.Data.NextNumber}}</button>
</form>
{{if .Data.RollBackTo}}
<form method="post" action="/assemble/{{$d.NewsletterId}}/roll_back" class="panel">
<input type="hidden" name="expectedVersion" value="{{$d.Version}}">
<strong>Roll back</strong> <span class="muted">→ DRAFT</span>
{{if $d.ApprovedVersion}}<p class="muted">This newsletter is approved. A rollback returns it to DRAFT and drops the approval.</p>{{end}}
<label>To version <select name="toVersion">{{range .Data.RollBackTo}}<option value="{{.}}">version {{.}}</option>{{end}}</select></label>
<p class="muted">A rollback is a new version {{$.Data.NextNumber}} holding what the earlier one held; nothing is removed. Rolling back to the latest would change nothing and is not offered.</p>
<button>Roll back</button>
</form>
{{else}}<p class="muted">Nothing to roll back to: version {{$d.LatestVersion}} is the only version.</p>{{end}}
{{else}}<p class="muted">A <span class="state">{{$d.State}}</span> newsletter takes no new versions and no rollback: what readers received cannot be unsent, and a correction is a new issue.</p>{{end}}
{{else}}<div class="empty">Nothing. <span class="state">{{$d.State}}</span> is terminal; the table allows no transition from it. The versions stay readable above, because deleting the record of what was sent would destroy the evidence.</div>{{end}}
<p><a href="/assemble">Back to newsletters</a></p>
{{template "layout_foot" .}}{{end}}

{{define "assemble_version"}}{{template "layout_head" .}}
{{$d := .Data.Doc}}{{$v := .Data.Version}}
<h1>{{$d.Title}} · version {{$v.Number}}</h1>
<p><a class="id" href="/assemble/{{$d.NewsletterId}}">{{$d.NewsletterId}}</a> · <span class="state">{{$d.State}}</span> · latest version {{$d.LatestVersion}} of {{$d.VersionCount}}{{if eq $v.Number $d.ApprovedVersion}} · this version is approved by <code>{{$d.ApprovedBy}}</code>{{end}}</p>
{{with .Data.Notice}}<div class="ok">{{.}}</div>{{end}}
<div class="panel">
<p class="muted">Content hash <code>{{$v.ContentHash}}</code> · {{if $v.ByModel}}model-written, requested by <code>{{$v.Actor}}</code>{{else}}written by <code>{{$v.Actor}}</code>{{end}}{{if $v.DerivedFrom}} · a rollback to version {{$v.DerivedFrom}}{{end}}</p>
<table>
<tr><th>Article</th><th>Revision</th></tr>
{{range $v.Items}}<tr><td><a class="id" href="/review/{{.ArticleId}}">{{.ArticleId}}</a></td><td>{{.Revision}}</td></tr>{{end}}
</table>
<pre style="white-space: pre-wrap">{{$v.Body}}</pre>
</div>
{{if .Data.RollBackable}}
<form method="post" action="/assemble/{{$d.NewsletterId}}/roll_back" class="panel">
<input type="hidden" name="expectedVersion" value="{{$d.Version}}">
<input type="hidden" name="toVersion" value="{{$v.Number}}">
<strong>Roll back to this version</strong> <span class="muted">→ DRAFT</span>
{{if $d.ApprovedVersion}}<p class="muted">This newsletter is approved. A rollback returns it to DRAFT and drops the approval.</p>{{end}}
<p class="muted">A new version {{$.Data.NextNumber}} holding what version {{$v.Number}} held; nothing is removed.</p>
<button class="primary">Roll back to version {{$v.Number}}</button>
</form>
{{else}}<p class="muted">{{.Data.WhyNot}}</p>{{end}}
<p><a href="/assemble/{{$d.NewsletterId}}">Back to the newsletter</a></p>
{{template "layout_foot" .}}{{end}}
`
