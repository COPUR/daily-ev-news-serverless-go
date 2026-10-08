package main

import (
	"log/slog"
	"net/http"
	"net/url"
	"strconv"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The Deduplicate stage is the Duplicate resolution context: the DEDUPLICATE
// position of the pipeline, where a bounded pass decides deterministically
// which articles are one story, and where a model's suggestion is put to a
// person. Its pages are derived from internal/dedup/domain — a run has no
// operator verb in any state because every run transition happens inside one
// use case (run.go's table is walked by RunDedup alone, and COMPLETED and
// FAILED are terminal); a proposal's verbs are exactly the answers its decide
// guard accepts (proposal.go) — and from the wire contract in
// internal/dedup/adapters/inbound.
//
// The saved surface design lists a cluster detail and a proposal detail
// screen rendered from a list item; the code has no single-cluster or
// single-proposal read, so this stage renders each item in full on its list
// row instead of a page that could only repeat it. It also holds no
// "session's last run" server side: the start redirects to the run's own page
// by the id the route answered with, which is the same fact without state.

type dedupStage struct {
	handler *inbound.Handler
	log     *slog.Logger
	ids     sk.IdGenerator
	// store is the context's in-memory store behind the handler, kept so the
	// relay stage can offer candidates to the same pool a pass compares. No
	// page reads it.
	store *outbound.Store
}

// newDedupStage builds Duplicate resolution's real adapter over its in-memory
// store, the way the adapter's own tests and test/pipeline do: one Store, its
// three repository ports and its candidate pool behind one Service. The pool
// starts empty — no page offers a candidate, because offering one is the
// ArticleProjector's job over Content's facts — and is filled by the Relay
// stage, which delivers those facts to the projector in process. A pass
// started from the console compares whatever has been offered, which before
// the relay has run is nothing, and says so. The console's placement is the
// cell the store commits in, as it is Content's.
func newDedupStage(admission httpauth.AdmissionSource, clock sk.Clock, log *slog.Logger, placement string, opts ...stageOption) (*dedupStage, error) {
	cfg := newStageConfig(opts)
	cell, err := keygrammar.ParseCellId(placement)
	if err != nil {
		return nil, err
	}
	store, err := outbound.NewStore(cell)
	if err != nil {
		return nil, err
	}
	svc, err := application.NewService(store.Runs(), store.Clusters(), store.Proposals(), store.Candidates(), clock, cfg.ids)
	if err != nil {
		return nil, err
	}
	handler, err := inbound.NewHandler(svc, httpauth.RequestContextPrincipals{}, admission, clock, inbound.Options{
		MaxStaleness: admissionStaleness, Logger: log,
	})
	if err != nil {
		return nil, err
	}
	// The page's own proposals (a pass id rendered into the start form) come
	// from a generator of their own: a page renders them on a read, and they
	// reach the route inside the command, which is what a replay re-sends.
	return &dedupStage{handler: handler, log: log, ids: sk.RandomIdGenerator{}, store: store}, nil
}

func (s *dedupStage) Slug() string      { return "dedup" }
func (s *dedupStage) Name() string      { return "Deduplicate" }
func (s *dedupStage) Templates() string { return dedupTemplates }
func (s *dedupStage) Summary() string {
	return "Duplicate resolution: a bounded pass compares a tenant's candidates under a recorded threshold and records which articles are one story. A model may propose a merge; only a named person answers, OPEN → CONFIRMED or REJECTED."
}

// Mount attaches Duplicate resolution's real routes: the run collection and
// its members, the cluster collection, the proposal collection and its
// members' answer sub-resources.
func (s *dedupStage) Mount(mux *http.ServeMux) {
	routes := s.handler.Routes()
	mux.Handle("/v1/tenants/{tenantId}/dedup-runs", routes)
	mux.Handle("/v1/tenants/{tenantId}/dedup-runs/", routes)
	mux.Handle("/v1/tenants/{tenantId}/clusters", routes)
	mux.Handle("/v1/tenants/{tenantId}/merge-proposals", routes)
	mux.Handle("/v1/tenants/{tenantId}/merge-proposals/", routes)
}

func (s *dedupStage) Pages(mux *http.ServeMux, c *Console) {
	mux.HandleFunc("GET /dedup", func(w http.ResponseWriter, r *http.Request) { s.runs(w, r, c) })
	mux.HandleFunc("GET /dedup/runs", func(w http.ResponseWriter, r *http.Request) { s.lookupRun(w, r, c) })
	mux.HandleFunc("POST /dedup/runs", func(w http.ResponseWriter, r *http.Request) { s.startRun(w, r, c) })
	mux.HandleFunc("GET /dedup/runs/{runId}", func(w http.ResponseWriter, r *http.Request) { s.run(w, r, c) })
	mux.HandleFunc("GET /dedup/clusters", func(w http.ResponseWriter, r *http.Request) { s.clusters(w, r, c) })
	mux.HandleFunc("GET /dedup/proposals", func(w http.ResponseWriter, r *http.Request) { s.proposals(w, r, c) })
	mux.HandleFunc("POST /dedup/proposals", func(w http.ResponseWriter, r *http.Request) { s.propose(w, r, c) })
	mux.HandleFunc("POST /dedup/proposals/{proposalId}/{action}", func(w http.ResponseWriter, r *http.Request) { s.answer(w, r, c) })
}

// RefusalCopy is the operator's words for the codes this context's register
// adds to the shared set. Codes the shared set already explains are left to
// it, because the console's copy map is one map keyed on the code.
func (s *dedupStage) RefusalCopy() map[string]string {
	return map[string]string{
		"run_not_found":           "No pass with that id exists in this tenant. An id that exists for another tenant looks exactly the same.",
		"proposal_not_found":      "No proposal with that id exists in this tenant. An id that exists for another tenant looks exactly the same.",
		"run_already_exists":      "A pass with this identity was already started. Read it by its id; nothing was started twice.",
		"proposal_already_exists": "A proposal with this identity already exists. Nothing was recorded twice.",
		"invalid_threshold":       "The threshold must be 0 to 16 bits. The default is 3; a wider one is a calibration decision, not a bigger number.",
		"invalid_member":          "A proposal names two different articles, each by its opaque id and a revision above zero.",
		"model_may_not_decide":    "A proposal names the model that made it; without a model name it cannot be recorded. Only a named person can answer one; a service principal cannot.",
		"refused":                 "The route could not complete this and nothing was decided. A pass that stopped is recorded FAILED with its reason and can be read by its id; it cannot be resumed.",
	}
}

// --- the wire contract, as this client reads it -------------------------------

type runWire struct {
	RunId          string `json:"runId"`
	State          string `json:"state"`
	ThresholdBits  int    `json:"thresholdBits"`
	CandidateCount uint32 `json:"candidateCount"`
	ClusterCount   uint32 `json:"clusterCount"`
	DuplicateCount uint32 `json:"duplicateCount"`
}

type clusterWire struct {
	ClusterId string   `json:"clusterId"`
	PrimaryId string   `json:"primaryId"`
	MemberIds []string `json:"memberIds"`
	Size      int      `json:"size"`
}

type clusterListWire struct {
	Items      []clusterWire `json:"items"`
	NextCursor string        `json:"nextCursor,omitempty"`
}

type proposalWire struct {
	ProposalId string `json:"proposalId"`
	LeftId     string `json:"leftId"`
	RightId    string `json:"rightId"`
	Model      string `json:"model"`
	Rationale  string `json:"rationale"`
	State      string `json:"state"`
	DecidedBy  string `json:"decidedBy"`
}

type proposalListWire struct {
	Items      []proposalWire `json:"items"`
	NextCursor string         `json:"nextCursor,omitempty"`
}

// --- verbs from the domain -------------------------------------------------------

// proposalVerb is one answer legal from a proposal's state, with the state it
// leads to.
type proposalVerb struct {
	Action string
	To     string
	Label  string
}

// proposalVerbsFor is the only place the console decides what to offer on a
// proposal, and it decides nothing itself. MergeProposal keeps no transition
// table: its one guard, decide in proposal.go, accepts an answer only from
// ProposalOpen and refuses every other state as already answered. So the verbs
// are read from the state constants — an OPEN proposal takes the two answers,
// CONFIRMED and REJECTED take none — and the test proves that against the
// aggregate itself.
func proposalVerbsFor(state string) []proposalVerb {
	if domain.ProposalState(state) != domain.ProposalOpen {
		return nil
	}
	return []proposalVerb{
		{Action: "confirm", To: string(domain.ProposalConfirmed), Label: "Confirm"},
		{Action: "reject", To: string(domain.ProposalRejected), Label: "Reject"},
	}
}

// runVerbsFor is deliberately empty for every state. run.go's table has
// ACCEPTED → CLUSTERING → COMPLETED with FAILED reachable from both, but no
// use case exposes a step: RunDedup walks the whole table in one call and the
// two ends are terminal. A page that offered "complete" or "fail" would be
// offering a route that does not exist.
func runVerbsFor(state string) []proposalVerb {
	if _, err := domain.ParseRunState(state); err != nil {
		return nil
	}
	return nil
}

// answerRoutes is the transport mapping from an answer to its sub-resource.
// The verb set is the domain's; this is only where each verb is sent.
var answerRoutes = map[string]string{
	"confirm": "/confirmation",
	"reject":  "/rejection",
}

// --- pages ----------------------------------------------------------------------

type dedupRunsData struct {
	RunId            string
	DefaultThreshold int
	Notice           string
}

type dedupRunData struct {
	Run      runWire
	Verbs    []proposalVerb
	Terminal bool
	Empty    bool
	Notice   string
}

type dedupClustersData struct {
	Items      []clusterWire
	NextCursor string
	Cursor     string
}

type dedupProposalRow struct {
	Proposal proposalWire
	Verbs    []proposalVerb
}

type dedupProposalsData struct {
	Rows       []dedupProposalRow
	NextCursor string
	Cursor     string
	Notice     string
	ActorId    string
}

func (s *dedupStage) view() *stageView {
	return &stageView{Slug: s.Slug(), Name: s.Name(), Summary: s.Summary(), Current: true}
}

func (s *dedupStage) tenantBase(c *Console, r *http.Request) (string, bool) {
	tenant := c.operators.tenant(r)
	if tenant == "" {
		return "", false
	}
	return "/v1/tenants/" + url.PathEscape(tenant), true
}

// runs is the stage panel: the one run command, and a way to read a pass by
// the id its start answered with. There is no run listing on the route, so
// there is none here.
func (s *dedupStage) runs(w http.ResponseWriter, r *http.Request, c *Console) {
	if _, ok := s.tenantBase(c, r); !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	c.render(w, r, http.StatusOK, "dedup_runs", page{Title: "Deduplicate", Stage: s.view(), Data: dedupRunsData{
		// The page mints the pass's idempotency identity so the operator never
		// types one and a double submit collides as run_already_exists rather
		// than starting a second pass.
		RunId: "drn_" + s.ids.NewId(), DefaultThreshold: domain.DefaultThresholdBits, Notice: dedupNotice(r),
	}})
}

// lookupRun turns the "read a pass" form into the pass's own page.
func (s *dedupStage) lookupRun(w http.ResponseWriter, r *http.Request, c *Console) {
	if _, ok := s.tenantBase(c, r); !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	id := r.URL.Query().Get("runId")
	if id == "" {
		http.Redirect(w, r, "/dedup", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/dedup/runs/"+url.PathEscape(id), http.StatusSeeOther)
}

func (s *dedupStage) startRun(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.tenantBase(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	values, err := form(r)
	if err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	runId := values.Get("runId")
	body := map[string]any{}
	if runId != "" {
		body["runId"] = runId
	}
	// Absent and zero differ on the wire: an empty field is left out so the
	// route applies its default; a value is sent as typed, so a number outside
	// the policy gets the route's invalid_threshold and text gets its
	// invalid_request_body, never a correction made here.
	if raw := values.Get("thresholdBits"); raw != "" {
		body["thresholdBits"] = numberOrText(raw)
	}
	if raw := values.Get("candidateLimit"); raw != "" {
		body["candidateLimit"] = numberOrText(raw)
	}
	rep := c.call(r, http.MethodPost, base+"/dedup-runs", body)
	if !rep.OK() {
		backTo := "/dedup"
		if rep.Code == "refused" && runId != "" {
			// A pass that stopped without deciding is recorded FAILED under
			// the id the page named, and is readable there.
			backTo = "/dedup/runs/" + url.PathEscape(runId)
		}
		c.refused(w, r, s, rep, backTo)
		return
	}
	var started runWire
	if err := rep.Decode(&started); err != nil {
		c.refused(w, r, s, reply{Status: 500, Code: "unexpected_response", Message: err.Error()}, "/dedup")
		return
	}
	http.Redirect(w, r, "/dedup/runs/"+url.PathEscape(started.RunId)+"?ok=started", http.StatusSeeOther)
}

func (s *dedupStage) run(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.tenantBase(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	id := r.PathValue("runId")
	rep := c.call(r, http.MethodGet, base+"/dedup-runs/"+url.PathEscape(id), nil)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/dedup")
		return
	}
	var run runWire
	if err := rep.Decode(&run); err != nil {
		c.refused(w, r, s, reply{Status: 500, Code: "unexpected_response", Message: err.Error()}, "/dedup")
		return
	}
	c.render(w, r, http.StatusOK, "dedup_run", page{Title: "Deduplicate · pass", Stage: s.view(), Data: dedupRunData{
		Run: run, Verbs: runVerbsFor(run.State), Terminal: domain.RunState(run.State).IsTerminal(),
		Empty: run.CandidateCount == 0, Notice: dedupNotice(r),
	}})
}

// clusters lists the tenant's recorded decisions. The cursor is the route's
// and travels back verbatim; the page never reads it.
func (s *dedupStage) clusters(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.tenantBase(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	cursor := r.URL.Query().Get("cursor")
	rep := c.call(r, http.MethodGet, base+"/clusters?limit="+strconv.Itoa(application.MaxPageLimit)+"&cursor="+url.QueryEscape(cursor), nil)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/dedup")
		return
	}
	var pageWire clusterListWire
	if err := rep.Decode(&pageWire); err != nil {
		c.refused(w, r, s, reply{Status: 500, Code: "unexpected_response", Message: err.Error()}, "/dedup")
		return
	}
	c.render(w, r, http.StatusOK, "dedup_clusters", page{Title: "Deduplicate · clusters", Stage: s.view(), Data: dedupClustersData{
		Items: pageWire.Items, NextCursor: pageWire.NextCursor, Cursor: cursor,
	}})
}

// proposals lists every proposal the route pages, whatever its state, with
// the answers the domain allows from each one, and the harness-only form that
// stands in for the model gateway.
func (s *dedupStage) proposals(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.tenantBase(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	cursor := r.URL.Query().Get("cursor")
	rep := c.call(r, http.MethodGet, base+"/merge-proposals?limit="+strconv.Itoa(application.MaxPageLimit)+"&cursor="+url.QueryEscape(cursor), nil)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/dedup")
		return
	}
	var pageWire proposalListWire
	if err := rep.Decode(&pageWire); err != nil {
		c.refused(w, r, s, reply{Status: 500, Code: "unexpected_response", Message: err.Error()}, "/dedup")
		return
	}
	rows := make([]dedupProposalRow, 0, len(pageWire.Items))
	for _, item := range pageWire.Items {
		rows = append(rows, dedupProposalRow{Proposal: item, Verbs: proposalVerbsFor(item.State)})
	}
	c.render(w, r, http.StatusOK, "dedup_proposals", page{Title: "Deduplicate · proposals", Stage: s.view(), Data: dedupProposalsData{
		Rows: rows, NextCursor: pageWire.NextCursor, Cursor: cursor, Notice: dedupNotice(r),
		ActorId: c.operators.view(r, c.clock()).Subject,
	}})
}

// propose is the harness stand-in for the model gateway: it records a
// suggestion through the route the gateway would use. It merges nothing.
func (s *dedupStage) propose(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.tenantBase(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	values, err := form(r)
	if err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	// A revision that does not parse is sent as zero, which the route refuses
	// as invalid_member: the page corrects nothing on the operator's behalf.
	leftRevision, _ := strconv.ParseUint(values.Get("leftRevision"), 10, 64)
	rightRevision, _ := strconv.ParseUint(values.Get("rightRevision"), 10, 64)
	body := map[string]any{
		"proposalId": values.Get("proposalId"),
		"leftId":     values.Get("leftId"), "leftRevision": leftRevision,
		"rightId": values.Get("rightId"), "rightRevision": rightRevision,
		"model": values.Get("model"), "rationale": values.Get("rationale"),
	}
	rep := c.call(r, http.MethodPost, base+"/merge-proposals", body)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/dedup/proposals")
		return
	}
	http.Redirect(w, r, "/dedup/proposals?ok=proposed", http.StatusSeeOther)
}

// answer sends one answer to its sub-resource. The verb must be one the domain
// allows from the proposal's state as the page saw it; the route re-checks
// against the stored state, and a stale page gets the real refusal — a
// proposal answered since the page loaded is version_conflict, and the first
// answer stands.
func (s *dedupStage) answer(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.tenantBase(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	id, action := r.PathValue("proposalId"), r.PathValue("action")
	suffix, known := answerRoutes[action]
	if !known {
		http.NotFound(w, r)
		return
	}
	if _, err := form(r); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	// The answer's contract is closed and empty: no expectedVersion (a
	// proposal has no version; the store refuses a second answer by state)
	// and no actorId (the actor is the admitted subject, never a field).
	rep := c.call(r, http.MethodPost, base+"/merge-proposals/"+url.PathEscape(id)+suffix, nil)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/dedup/proposals")
		return
	}
	http.Redirect(w, r, "/dedup/proposals?ok="+action, http.StatusSeeOther)
}

// numberOrText sends a typed number as a number and anything else as the text
// typed, so the route — not the page — says what is wrong with it.
func numberOrText(raw string) any {
	if n, err := strconv.Atoi(raw); err == nil {
		return n
	}
	return raw
}

// dedupNotices are the operator's words for what just happened, keyed on the
// flag the redirect carried.
var dedupNotices = map[string]string{
	"started":  "Pass recorded. What is shown is its terminal state: the route runs the whole pass before answering.",
	"proposed": "Suggestion recorded, with the model that made it. Nothing was merged: it is a question until a person answers.",
	"confirm":  "Confirmed under your name. This records the answer; no cluster is formed by a confirmation in this code.",
	"reject":   "Rejected under your name. The first answer stands; a second is refused rather than overwriting it.",
}

func dedupNotice(r *http.Request) string {
	return dedupNotices[r.URL.Query().Get("ok")]
}

const dedupTemplates = `
{{define "dedup_nav"}}<nav class="stages"><a href="/dedup"{{if eq . "runs"}} class="current"{{end}}>Passes</a><a href="/dedup/clusters"{{if eq . "clusters"}} class="current"{{end}}>Clusters</a><a href="/dedup/proposals"{{if eq . "proposals"}} class="current"{{end}}>Merge proposals</a></nav>{{end}}

{{define "dedup_runs"}}{{template "layout_head" .}}
<h1>Deduplicate</h1>
<p class="muted">{{.Stage.Summary}}</p>
{{template "dedup_nav" "runs"}}
{{with .Data.Notice}}<div class="ok">{{.}}</div>{{end}}
<h2>Start a pass</h2>
<p class="muted">A pass is a constructor, not a transition: it is offered whatever any earlier pass did, because another attempt is another pass with its own identity and its own recorded threshold. The route runs the whole pass and answers <code>201</code> with its terminal state. A pass that stops without deciding is answered as a refusal and is recorded <span class="state">FAILED</span> under the id below.</p>
<form method="post" action="/dedup/runs">
<input type="hidden" name="runId" value="{{.Data.RunId}}">
<fieldset><legend>One bounded pass over this tenant's candidates</legend>
<p class="muted">Pass identity <span class="id">{{.Data.RunId}}</span> — minted by this page so a second submit of this form collides as <code>run_already_exists</code> instead of starting twice.</p>
<label>Threshold in bits <span class="muted">(0 to 16; empty means the default, {{.Data.DefaultThreshold}}. Recorded on the pass, never re-read from later policy)</span> <input name="thresholdBits" inputmode="numeric" placeholder="{{.Data.DefaultThreshold}}"></label>
<label>Candidate limit <span class="muted">(empty means the default; the route bounds it)</span> <input name="candidateLimit" inputmode="numeric"></label>
</fieldset>
<button class="primary">Start a pass</button>
</form>
<h2>Read a pass</h2>
<p class="muted">There is no run listing on the route, so there is none here: a pass is reachable only by the id its start answered with.</p>
<form method="get" action="/dedup/runs">
<label>Pass id <input name="runId" placeholder="drn_ followed by 22 characters" required></label>
<button>Read</button>
</form>
{{template "layout_foot" .}}{{end}}

{{define "dedup_run"}}{{template "layout_head" .}}
{{$r := .Data.Run}}
<h1>Pass <span class="id">{{$r.RunId}}</span></h1>
{{template "dedup_nav" "runs"}}
{{with .Data.Notice}}<div class="ok">{{.}}</div>{{end}}
<p><span class="state">{{$r.State}}</span> <span class="muted">— the pass's own state, not an article's editorial state and not a workflow run's</span></p>
<table>
<tr><th>Threshold (bits)</th><th>Candidates compared</th><th>Clusters formed</th><th>Duplicates found</th></tr>
<tr><td>{{$r.ThresholdBits}}</td><td>{{$r.CandidateCount}}</td><td>{{$r.ClusterCount}}</td><td>{{$r.DuplicateCount}}</td></tr>
</table>
{{if .Data.Empty}}<div class="empty">This pass compared nothing: no candidate had been offered to this tenant's pool when it ran. Candidates are offered by the projection over Content's facts, not by a page; the <a href="/relay">Relay</a> delivers those facts here once a collection has been normalized, and until it has run the pool is empty and a pass decides nothing.</div>{{end}}
<h2>What can happen next</h2>
{{if .Data.Verbs}}<div class="verbs">{{range .Data.Verbs}}<span>{{.Label}} → {{.To}}</span>{{end}}</div>
{{else}}<div class="empty">Nothing. A pass has no operator verb in any state: every step from ACCEPTED through CLUSTERING to COMPLETED, or to FAILED, happens inside the one start call, and {{if .Data.Terminal}}<span class="state">{{$r.State}}</span> is terminal{{else}}a pass still shown as <span class="state">{{$r.State}}</span> after its start has answered stopped without a terminal record and cannot be resumed{{end}}. Another attempt is another pass.</div>{{end}}
<p class="muted">The reason a failed pass stopped, its timestamps and the ids of the clusters it formed are on the aggregate but not on the wire; this page cannot show them. The clusters themselves are in <a href="/dedup/clusters">the cluster list</a>.</p>
<p><a href="/dedup">Back to passes</a></p>
{{template "layout_foot" .}}{{end}}

{{define "dedup_clusters"}}{{template "layout_head" .}}
<h1>Clusters</h1>
<p class="muted">Each row is one recorded decision: which articles are one story, and which is the one to use. The primary is chosen by a fixed rule — oldest first, then lowest id — not by anyone. A cluster has no state and no verbs: it cannot be edited, split or unmerged from here.</p>
{{template "dedup_nav" "clusters"}}
{{if .Data.Items}}
<table>
<tr><th>Cluster</th><th>Primary</th><th>Members</th><th>Size</th></tr>
{{range .Data.Items}}<tr>
<td><span class="id">{{.ClusterId}}</span></td>
<td><span class="id">{{.PrimaryId}}</span></td>
<td>{{range .MemberIds}}<span class="id">{{.}}</span> {{end}}</td>
<td>{{.Size}}</td>
</tr>{{end}}
</table>
{{else}}<div class="empty">No duplicate decisions have been recorded for this tenant{{if .Data.Cursor}} beyond this point{{end}}. A cluster is formed only by a completed pass over offered candidates; <a href="/dedup">start one</a>.</div>{{end}}
{{if .Data.NextCursor}}<p><a href="/dedup/clusters?cursor={{.Data.NextCursor}}">Next page</a> <span class="muted">— the route's cursor, passed back as it came.</span></p>{{end}}
{{template "layout_foot" .}}{{end}}

{{define "dedup_proposals"}}{{template "layout_head" .}}
<h1>Merge proposals</h1>
<p class="muted">A model's suggestion that two articles are one story, put to a person. Every row names the model that made it, and its rationale is model output shown as text. The listing carries every state — there is no state filter on the route — so an answered proposal stays here beside the open ones.</p>
{{template "dedup_nav" "proposals"}}
{{with .Data.Notice}}<div class="ok">{{.}}</div>{{end}}
{{if .Data.Rows}}
{{range .Data.Rows}}{{$p := .Proposal}}
<div class="panel">
<p><span class="id">{{$p.ProposalId}}</span> · <span class="state">{{$p.State}}</span> · proposed by model <code>{{$p.Model}}</code>{{if $p.DecidedBy}} · answered by <code>{{$p.DecidedBy}}</code>{{end}}</p>
<p>Articles <span class="id">{{$p.LeftId}}</span> and <span class="id">{{$p.RightId}}</span> <span class="muted">— the exact revisions the question is about are on the aggregate but not on the wire.</span></p>
{{if $p.Rationale}}<pre style="white-space: pre-wrap">{{$p.Rationale}}</pre>{{else}}<p class="muted">No rationale was given.</p>{{end}}
{{if .Verbs}}
<p class="muted">Answers the domain allows from <span class="state">{{$p.State}}</span>, recorded under <code>{{$.Data.ActorId}}</code>. Whether this operator holds <code>editorial:review</code> is the route's to decide; an answer it refuses is shown as its refusal.</p>
<div class="verbs">
{{range .Verbs}}<form method="post" action="/dedup/proposals/{{$p.ProposalId}}/{{.Action}}" class="inline"><button class="primary">{{.Label}}</button> <span class="muted">→ {{.To}}</span></form>{{end}}
</div>
{{else}}<p class="muted">No answer is possible: <span class="state">{{$p.State}}</span> is final, and a second answer is refused rather than overwriting the first.</p>{{end}}
</div>
{{end}}
{{else}}<div class="empty">No model has proposed a merge for this tenant{{if .Data.Cursor}} beyond this point{{end}}. Proposals are recorded by the model gateway, which is not built; on this harness the form below records one so the answer routes can be exercised.</div>{{end}}
{{if .Data.NextCursor}}<p><a href="/dedup/proposals?cursor={{.Data.NextCursor}}">Next page</a> <span class="muted">— the route's cursor, passed back as it came.</span></p>{{end}}
<h2>Record a model's proposal <span class="state">harness only</span></h2>
<p class="muted">A stand-in for the model gateway, which is not built: this form records a suggestion through the route the gateway would use, under <code>pipeline:run</code>. It merges nothing.</p>
<form method="post" action="/dedup/proposals">
<fieldset><legend>A suggestion, 201 on success</legend>
<label>Proposal id <span class="muted">(optional; the route mints one)</span> <input name="proposalId" placeholder="dcl_ followed by 22 characters"></label>
<label>First article id <input name="leftId" placeholder="art_ followed by 22 characters" required></label>
<label>First article revision <input name="leftRevision" inputmode="numeric" value="1" required></label>
<label>Second article id <input name="rightId" placeholder="art_ followed by 22 characters" required></label>
<label>Second article revision <input name="rightRevision" inputmode="numeric" value="1" required></label>
<label>Model <span class="muted">(mandatory provenance: the route refuses a proposal that names no model)</span> <input name="model" required></label>
<label>Rationale <textarea name="rationale"></textarea></label>
</fieldset>
<button class="primary">Record the suggestion</button>
</form>
{{template "layout_foot" .}}{{end}}
`
