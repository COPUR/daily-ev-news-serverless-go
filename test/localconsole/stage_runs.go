package main

import (
	"log/slog"
	"net/http"
	"net/url"
	"strconv"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/cursor"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

// The Runs stage is Workflow operations: the process manager that records
// where one pass of the editorial pipeline is. Its pages are derived from
// internal/workflowops/domain/state.go — the verbs a page offers for a run
// are exactly the commands whose transition the table allows from its state,
// read from the table at request time through domain.CheckTransition, with
// each aggregate method's own state guard mirrored beside it — and from the
// wire contract in internal/workflowops/adapters/inbound.
//
// Two panels, because the adapter has two kinds of route. The recovery verbs
// (retry, resume, abandon; grant pipeline:recover) are an operator's
// decisions and answer FN-API-08 in the target. The driving verbs (begin,
// complete, fail a stage, fail the run; grant pipeline:run) are harness-only:
// in the target they are the pipeline starter's and the Step Functions
// command adapter's acts, and no HTTP operation exists for them. The console
// offers them in a panel that says so, so a developer can step a run by hand
// exactly as test/pipeline's drive loop does.

type runsStage struct {
	handler *inbound.Handler
	ids     sk.IdGenerator
	log     *slog.Logger
}

// newRunsStage builds Workflow operations' real adapter over its in-memory
// store, the way the adapter's own tests and test/pipeline construct the
// service. It needs the admission source for its own bounded context
// ("workflowops"), the clock, a logger, and the console's placement, which is
// the cell the run store commits in and every fact it renders names. cursors
// signs runs.list's page cursors (DKP-17).
func newRunsStage(admission httpauth.AdmissionSource, clock sk.Clock, log *slog.Logger, placement string, cursors cursor.KeyRing, opts ...stageOption) (*runsStage, error) {
	cfg := newStageConfig(opts)
	cell, err := keygrammar.ParseCellId(placement)
	if err != nil {
		return nil, err
	}
	store, err := outbound.NewStore(cell)
	if err != nil {
		return nil, err
	}
	svc, err := application.NewService(store, clock, cfg.ids)
	if err != nil {
		return nil, err
	}
	handler, err := inbound.NewHandler(svc, httpauth.RequestContextPrincipals{}, admission, clock, inbound.Options{
		MaxStaleness: admissionStaleness, Logger: log, CursorKeys: cursors,
	})
	if err != nil {
		return nil, err
	}
	// The idempotency key the start form proposes comes from the page's own
	// generator: it is rendered on a read and travels in the command.
	return &runsStage{handler: handler, ids: sk.RandomIdGenerator{}, log: log}, nil
}

func (s *runsStage) Slug() string      { return "runs" }
func (s *runsStage) Name() string      { return "Runs" }
func (s *runsStage) Templates() string { return runsTemplates }
func (s *runsStage) Summary() string {
	return "Workflow operations: one pass of the pipeline as a run through ACQUIRE → NORMALIZE → DEDUPLICATE → REVIEW → ASSEMBLE. ACCEPTED → RUNNING, resting at AWAITING_REVIEW for a person, STALLED after a failed attempt with attempts left, and ending COMPLETED, FAILED or ABANDONED."
}

// Mount attaches Workflow operations' real routes. Both patterns are needed:
// the collection and everything under it.
func (s *runsStage) Mount(mux *http.ServeMux) {
	routes := s.handler.Routes()
	mux.Handle("/v1/tenants/{tenantId}/runs", routes)
	mux.Handle("/v1/tenants/{tenantId}/runs/", routes)
}

func (s *runsStage) Pages(mux *http.ServeMux, c *Console) {
	mux.HandleFunc("GET /runs", func(w http.ResponseWriter, r *http.Request) { s.list(w, r, c) })
	mux.HandleFunc("POST /runs/start", func(w http.ResponseWriter, r *http.Request) { s.start(w, r, c) })
	mux.HandleFunc("GET /runs/{runId}", func(w http.ResponseWriter, r *http.Request) { s.detail(w, r, c) })
	mux.HandleFunc("POST /runs/{runId}/{action}", func(w http.ResponseWriter, r *http.Request) { s.act(w, r, c) })
}

// RefusalCopy is the operator's words for the codes Workflow operations'
// problem.go adds to the shared set. Keyed on the code, never the message.
func (s *runsStage) RefusalCopy() map[string]string {
	return map[string]string{
		"run_not_found":   "No run with that id exists for this tenant. A run another tenant owns looks exactly the same.",
		"retry_exhausted": "This stage has used all of its attempts. Retrying is not a plan: end the run, and start another if the work still matters.",
		"reason_required": "Failing a stage or a run records why. Give a reason, so a retry is a decision rather than a reflex.",
	}
}

// --- the wire contract, as this client reads it -------------------------------

type pipelineRunWire struct {
	RunId          string `json:"runId"`
	IdempotencyKey string `json:"idempotencyKey"`
	State          string `json:"state"`
	Stage          string `json:"stage"`
	Attempts       uint32 `json:"attempts"`
	NeedsAPerson   bool   `json:"needsAPerson"`
	Version        uint64 `json:"version"`
	Reason         string `json:"reason"`
	EndedBy        string `json:"endedBy"`
	Reused         bool   `json:"reused"`
}

type runListWire struct {
	Items      []pipelineRunWire `json:"items"`
	NextCursor string            `json:"nextCursor,omitempty"`
}

// --- verbs from the table -------------------------------------------------------

// runVerb is one command on a run, as the aggregate guards it. Only mirrors
// the method's own state guard, checked before it consults the table; empty
// means the table alone decides. target is where the method asks the table to
// move the run, computed from the run the way the method computes it.
type runVerb struct {
	Action  string
	Label   string
	Grant   sk.Grant
	Harness bool
	// Reason is "required" when the route's contract carries one the
	// aggregate insists on, "optional" when it carries one it does not, and
	// "" when the contract has no reason field at all.
	Reason string
	Only   []domain.RunState
	target func(stage domain.Stage, attempts uint32) domain.RunState
	// budgeted verbs go through the aggregate's Begin, which refuses once
	// the stage's attempts are spent.
	budgeted bool
	// stageMove marks the one verb whose target may equal the current state
	// without a transition: completing a machine stage leaves the run
	// RUNNING at the next stage, and the aggregate consults the table only
	// when the state changes. Every other verb with target == state is a
	// self-transition, which the table never allows.
	stageMove bool
}

// runVerbs is the command set, one per sub-resource route in Routes(). This is
// not the verb set a page offers — that is decided per run by pipelineRunVerbsFor against
// the table — it is what each command asks the table for and where it is sent.
var runVerbs = []runVerb{
	// Recovery: an operator's decisions (pipeline:recover). Retry and resume
	// re-enter RUNNING through Begin after their own guard.
	{Action: "retry_stage", Label: "Retry the stage", Grant: application.GrantRecover,
		Only: []domain.RunState{domain.StateStalled}, target: always(domain.StateRunning), budgeted: true},
	{Action: "resume_run", Label: "Resume the run", Grant: application.GrantRecover,
		Only: []domain.RunState{domain.StateAwaitingReview}, target: always(domain.StateRunning), budgeted: true},
	{Action: "abandon_run", Label: "Abandon the run", Grant: application.GrantRecover, Reason: "optional",
		target: always(domain.StateAbandoned)},

	// Driving: the pipeline starter's acts in the target, harness-only here
	// (pipeline:run). Begin consults the table alone, so the route would
	// also accept it from STALLED and AWAITING_REVIEW; the drive loop in
	// test/pipeline re-enters those through retry and resume, the recovery
	// decisions above, and this panel steps a run exactly as the loop does.
	// The narrowing is the harness's, written here so it is visible.
	{Action: "begin_stage", Label: "Begin the stage", Grant: application.GrantRun, Harness: true,
		Only: []domain.RunState{domain.StateAccepted}, target: always(domain.StateRunning), budgeted: true},
	// Completing a stage is a stage move when the next stage is a machine's:
	// the run stays RUNNING and no state transition is consulted, which is
	// the one place the no-self-transition rule does not apply (run.go).
	{Action: "complete_stage", Label: "Complete the stage", Grant: application.GrantRun, Harness: true,
		Only: []domain.RunState{domain.StateRunning}, target: completionTarget, stageMove: true},
	{Action: "fail_stage", Label: "Fail the attempt", Grant: application.GrantRun, Harness: true, Reason: "required",
		Only: []domain.RunState{domain.StateRunning}, target: stageFailureTarget},
	{Action: "fail_run", Label: "Fail the run", Grant: application.GrantRun, Harness: true, Reason: "required",
		target: always(domain.StateFailed)},
}

func always(to domain.RunState) func(domain.Stage, uint32) domain.RunState {
	return func(domain.Stage, uint32) domain.RunState { return to }
}

// completionTarget is where CompleteStage moves a RUNNING run: COMPLETED past
// the last stage, AWAITING_REVIEW when the next stage needs a person, and
// otherwise RUNNING at the next stage.
func completionTarget(stage domain.Stage, _ uint32) domain.RunState {
	next, more := stage.Next()
	switch {
	case !more:
		return domain.StateCompleted
	case next.NeedsAPerson():
		return domain.StateAwaitingReview
	}
	return domain.StateRunning
}

// stageFailureTarget is where StageFailed moves a RUNNING run: FAILED once the
// attempt budget is spent, STALLED while attempts remain.
func stageFailureTarget(_ domain.Stage, attempts uint32) domain.RunState {
	if attempts >= domain.MaxAttemptsPerStage {
		return domain.StateFailed
	}
	return domain.StateStalled
}

// offeredVerb is one verb legal for a run, with the state it leads to.
type offeredVerb struct {
	runVerb
	To string
}

// verbsFor reads the transition table for one run. It is the only place the
// console decides what to offer, and it decides nothing itself: a command
// whose guard or table pair the aggregate would refuse is absent from the
// page. Recovery verbs and harness verbs come back separately, because they
// go on different panels.
func pipelineRunVerbsFor(rawState, rawStage string, attempts uint32) (recovery, harness []offeredVerb) {
	state, err := domain.ParseRunState(rawState)
	if err != nil {
		return nil, nil
	}
	stage, err := domain.ParseStage(rawStage)
	if err != nil {
		return nil, nil
	}
	for _, v := range runVerbs {
		if len(v.Only) > 0 && !containsState(v.Only, state) {
			continue
		}
		if v.budgeted && attempts >= domain.MaxAttemptsPerStage {
			continue
		}
		to := v.target(stage, attempts)
		if to == state && v.stageMove {
			// The aggregate's one exception, mirrored: a stage move within
			// RUNNING consults no transition.
		} else if domain.CheckTransition(state, to) != nil {
			continue
		}
		out := offeredVerb{runVerb: v, To: string(to)}
		if v.Harness {
			harness = append(harness, out)
		} else {
			recovery = append(recovery, out)
		}
	}
	return recovery, harness
}

func containsState(list []domain.RunState, s domain.RunState) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// verbRoutes is the transport mapping from an action to Workflow operations'
// sub-resource, with the contract each decodes: reasoned routes take
// {expectedVersion, reason}, the rest {expectedVersion} and nothing else.
var runVerbRoutes = map[string]struct {
	suffix   string
	reasoned bool
}{
	"retry_stage":    {"/stage-retries", false},
	"resume_run":     {"/resumption", false},
	"abandon_run":    {"/abandonment", true},
	"fail_run":       {"/failure", true},
	"begin_stage":    {"/stage-attempts", false},
	"complete_stage": {"/stage-completions", false},
	"fail_stage":     {"/stage-failures", true},
}

// --- pages ----------------------------------------------------------------------

type runsListData struct {
	Items       []pipelineRunWire
	NextCursor  string
	Notice      string
	MintedKey   string
	MaxAttempts uint32
}

type pipelineStageView struct {
	Name    string
	Current bool
	Passed  bool
}

type runsDetailData struct {
	Run         pipelineRunWire
	Recovery    []offeredVerb
	Harness     []offeredVerb
	Stages      []pipelineStageView
	MaxAttempts uint32
	Terminal    bool
	Notice      string
}

func (s *runsStage) view() *stageView {
	return &stageView{Slug: s.Slug(), Name: s.Name(), Summary: s.Summary(), Current: true}
}

func (s *runsStage) collection(c *Console, r *http.Request) (string, bool) {
	tenant := c.operators.tenant(r)
	if tenant == "" {
		return "", false
	}
	return "/v1/tenants/" + url.PathEscape(tenant) + "/runs", true
}

// mintKey proposes an idempotency key for the start form: printable ASCII
// without spaces, as the domain requires, distinct per render so that two
// renders are two intents and one render submitted twice is one.
func (s *runsStage) mintKey(c *Console) string {
	return "console-" + c.clock().UTC().Format("20060102T150405Z") + "-" + s.ids.NewId()
}

func (s *runsStage) list(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.collection(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	query := "?limit=50"
	if next := r.URL.Query().Get("cursor"); next != "" {
		// The cursor is the route's sealed token (DKP-17) and goes back
		// verbatim; the page never reads it.
		query += "&cursor=" + url.QueryEscape(next)
	}
	rep := c.call(r, http.MethodGet, base+query, nil)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/runs")
		return
	}
	var pageWire runListWire
	if err := rep.Decode(&pageWire); err != nil {
		c.refused(w, r, s, reply{Status: 500, Code: "unexpected_response", Message: err.Error()}, "/runs")
		return
	}
	c.render(w, r, http.StatusOK, "runs_list", page{Title: "Runs", Stage: s.view(), Data: runsListData{
		Items: pageWire.Items, NextCursor: pageWire.NextCursor, Notice: runNotice(r),
		MintedKey: s.mintKey(c), MaxAttempts: domain.MaxAttemptsPerStage,
	}})
}

func (s *runsStage) detail(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.collection(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	id := r.PathValue("runId")
	rep := c.call(r, http.MethodGet, base+"/"+url.PathEscape(id), nil)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/runs")
		return
	}
	var run pipelineRunWire
	if err := rep.Decode(&run); err != nil {
		c.refused(w, r, s, reply{Status: 500, Code: "unexpected_response", Message: err.Error()}, "/runs")
		return
	}
	recovery, harness := pipelineRunVerbsFor(run.State, run.Stage, run.Attempts)
	c.render(w, r, http.StatusOK, "runs_detail", page{Title: "Run · " + run.RunId, Stage: s.view(), Data: runsDetailData{
		Run: run, Recovery: recovery, Harness: harness, Stages: stagesOf(run.Stage),
		MaxAttempts: domain.MaxAttemptsPerStage, Terminal: domain.RunState(run.State).IsTerminal(),
		Notice: runNotice(r),
	}})
}

// stagesOf draws the pipeline in the order the domain gives it, marking the
// run's current stage and the ones before it.
func stagesOf(current string) []pipelineStageView {
	var out []pipelineStageView
	passed := true
	for _, stage := range domain.AllStages() {
		if string(stage) == current {
			passed = false
			out = append(out, pipelineStageView{Name: string(stage), Current: true})
			continue
		}
		out = append(out, pipelineStageView{Name: string(stage), Passed: passed})
	}
	return out
}

// start posts the start form to the collection. The key is the operator's:
// only the caller knows whether two requests are the same intent, and the
// route answers the same run, marked reused, when it has seen the key before.
// There is no expectedVersion, because a create names no prior version, and
// no run id, because ids are opaque and the route mints one.
func (s *runsStage) start(w http.ResponseWriter, r *http.Request, c *Console) {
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
	rep := c.call(r, http.MethodPost, base, map[string]any{"idempotencyKey": values.Get("idempotencyKey")})
	if !rep.OK() {
		c.refused(w, r, s, rep, "/runs")
		return
	}
	var accepted pipelineRunWire
	if err := rep.Decode(&accepted); err != nil {
		c.refused(w, r, s, reply{Status: 500, Code: "unexpected_response", Message: err.Error()}, "/runs")
		return
	}
	flag := "started"
	if accepted.Reused {
		flag = "reused"
	}
	http.Redirect(w, r, "/runs/"+url.PathEscape(accepted.RunId)+"?ok="+flag, http.StatusSeeOther)
}

// act sends one verb to its route. The verb must be one the table allows from
// the run's state as the page saw it; the route re-checks that against the
// current state and version, and a stale page gets the real refusal.
func (s *runsStage) act(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.collection(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	id, action := r.PathValue("runId"), r.PathValue("action")
	route, known := runVerbRoutes[action]
	if !known {
		http.NotFound(w, r)
		return
	}
	values, err := form(r)
	if err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	expected, _ := strconv.ParseUint(values.Get("expectedVersion"), 10, 64)
	// The contract is closed: a reasoned route takes the reason field, and
	// no other route takes any field but the version. There is no actorId;
	// the actor is the admitted subject.
	body := map[string]any{"expectedVersion": expected}
	if route.reasoned {
		body["reason"] = values.Get("reason")
	}
	rep := c.call(r, http.MethodPost, base+"/"+url.PathEscape(id)+route.suffix, body)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/runs/"+url.PathEscape(id))
		return
	}
	flag := action
	if rep.Status == http.StatusAccepted {
		// 202: a receipt of committed intent, not a claim that the stage's
		// work happened. The notice says accepted and nothing more.
		flag = action + "_accepted"
	}
	http.Redirect(w, r, "/runs/"+url.PathEscape(id)+"?ok="+flag, http.StatusSeeOther)
}

// runNotices are the operator's words for what just happened, keyed on the
// flag the redirect carried. Every 202 is a receipt of committed intent: the
// run was left with work outstanding, and whether that work succeeds arrives
// later as a fact, never as this notice.
var runNotices = map[string]string{
	"started":              "Run accepted (202). This is a receipt of committed intent: the run is admitted at its first stage and has done nothing yet.",
	"reused":               "This idempotency key already names a run, so the route returned that run (202, reused) instead of starting a second one.",
	"retry_stage_accepted": "Retry accepted (202). A receipt of committed intent: the stage is being attempted again, and whether it succeeds is a later fact.",
	"resume_run_accepted":  "Resumption accepted (202). A receipt of committed intent: the run is running again at the stage that waited for you, under your name.",
	"begin_stage_accepted": "Attempt accepted (202). A receipt of committed intent: the stage is running, and nothing says yet whether it will complete or fail.",
	"abandon_run":          "Abandoned. A person ended the run on purpose; that is not failure, and it is terminal.",
	"fail_run":             "Failed, with the reason recorded. Terminal.",
	"complete_stage":       "Stage completed. The state and stage above say where the run went: the next stage, a rest for a person, or the end.",
	"fail_stage":           "Attempt failure recorded. With attempts left the run stalls and can be retried; with the budget spent it has failed.",
}

func runNotice(r *http.Request) string {
	return runNotices[r.URL.Query().Get("ok")]
}

const runsTemplates = `
{{define "runs_list"}}{{template "layout_head" .}}
<h1>Runs</h1>
<p class="muted">{{.Stage.Summary}}</p>
{{with .Data.Notice}}<div class="ok">{{.}}</div>{{end}}
{{if .Data.Items}}
<table>
<tr><th>Run</th><th>State</th><th>Stage</th><th>Attempts</th><th>Needs a person</th><th>Version</th><th>Idempotency key</th></tr>
{{range .Data.Items}}<tr>
<td><a class="id" href="/runs/{{.RunId}}">{{.RunId}}</a></td>
<td><span class="state">{{.State}}</span></td>
<td><span class="state">{{.Stage}}</span></td>
<td>{{.Attempts}} of {{$.Data.MaxAttempts}}</td>
<td>{{if .NeedsAPerson}}yes{{else}}<span class="muted">no</span>{{end}}</td>
<td>{{.Version}}</td>
<td class="muted"><code>{{.IdempotencyKey}}</code></td>
</tr>{{end}}
</table>
{{with .Data.NextCursor}}<p><a href="/runs?cursor={{.}}">More runs</a> <span class="muted">— the next page, from the cursor the route returned</span></p>{{end}}
<p class="muted">State and stage are two axes and stay two columns. There is no state filter on the route: a run that needs a person is found by its column, not by a query.</p>
{{else}}<div class="empty">No runs for this tenant. A run exists only once something starts one with an idempotency key; nothing is placed here directly.</div>{{end}}
<h2>Start a run</h2>
<form method="post" action="/runs/start">
<fieldset><legend>A new run, 202 on success</legend>
<label>Idempotency key <span class="muted">(1 to 128 printable characters without spaces; the same key is the same run)</span> <input name="idempotencyKey" value="{{.Data.MintedKey}}" required maxlength="128"></label>
<p class="muted">The route answers <code>202 Accepted</code>: a receipt of committed intent. The run is admitted at its first stage and has done nothing. A key the route has seen before returns that run, marked reused, instead of a second one. The run id is minted by the route; it is opaque and is not offered here.</p>
</fieldset>
<button class="primary">Start a run</button>
</form>
{{template "layout_foot" .}}{{end}}

{{define "runs_detail"}}{{template "layout_head" .}}
{{$run := .Data.Run}}
<h1><span class="id">{{$run.RunId}}</span></h1>
<p><span class="state">{{$run.State}}</span> at <span class="state">{{$run.Stage}}</span> · attempt {{$run.Attempts}} of {{.Data.MaxAttempts}} · version {{$run.Version}} · key <code>{{$run.IdempotencyKey}}</code></p>
{{with .Data.Notice}}<div class="ok">{{.}}</div>{{end}}
<div class="panel">
{{if $run.NeedsAPerson}}<p>Resting at <span class="state">{{$run.Stage}}</span>, waiting for a person. Arriving here is not an attempt; the attempt starts when someone resumes the run.</p>{{end}}
{{if $run.Reason}}<p>Reason recorded: <em>{{$run.Reason}}</em></p>{{end}}
{{if $run.EndedBy}}<p>Ended by <code>{{$run.EndedBy}}</code>.</p>{{end}}
{{if and (not $run.Reason) (not $run.EndedBy) (not $run.NeedsAPerson)}}<p class="muted">No reason and nobody has ended it: the run is where its state says.</p>{{end}}
</div>

<h2>What can happen next</h2>
{{if .Data.Recovery}}
<p class="muted">These are the recovery decisions the table allows from <span class="state">{{$run.State}}</span>. An action the route would refuse is not offered; whether this operator holds the grant each needs is the route's answer, not the page's.</p>
{{range .Data.Recovery}}
<form method="post" action="/runs/{{$run.RunId}}/{{.Action}}" class="panel">
<input type="hidden" name="expectedVersion" value="{{$run.Version}}">
<strong>{{.Label}}</strong> <span class="muted">→ {{.To}} · grant <code>{{.Grant}}</code></span>
{{if eq .Action "retry_stage"}}<p class="muted">Clears the stall and begins attempt {{$run.Attempts}} + 1 at <span class="state">{{$run.Stage}}</span>. The route answers <code>202 Accepted</code>: a receipt of committed intent, not a claim that the attempt succeeded.</p>{{end}}
{{if eq .Action "resume_run"}}<p class="muted">Resumes under your name as the admitted subject; there is no actor field to fill. The route answers <code>202 Accepted</code>: a receipt of committed intent.</p>{{end}}
{{if eq .Action "abandon_run"}}<label>Reason <span class="muted">(optional)</span> <input name="reason"></label>
<p class="muted">Ends the run because a person decided to. It is not failure and it is terminal.</p>{{end}}
<button class="primary">{{.Label}}</button>
</form>
{{end}}
{{else if .Data.Terminal}}<div class="empty">Nothing. <span class="state">{{$run.State}}</span> is terminal: a finished run is evidence, and another attempt is another run.</div>
{{else}}<div class="empty">No recovery decision applies while the run is <span class="state">{{$run.State}}</span>. It moves on when its stage completes or fails, below.</div>{{end}}

<h2>Step the run by hand <span class="state">harness only</span></h2>
<div class="panel">
<p class="muted">These routes exist for this harness. In the target they are the pipeline starter's and the Step Functions command adapter's acts, and no HTTP operation names them. They step a run exactly as <code>test/pipeline</code>'s drive loop does, and show no facts, logs or content.</p>
<p>{{range .Data.Stages}}{{if .Current}}<strong class="state">▶ {{.Name}}</strong>{{else}}<span class="state">{{if .Passed}}✓ {{end}}{{.Name}}</span>{{end}} {{end}}</p>
{{if .Data.Harness}}
{{range .Data.Harness}}
<form method="post" action="/runs/{{$run.RunId}}/{{.Action}}" class="panel">
<input type="hidden" name="expectedVersion" value="{{$run.Version}}">
<strong>{{.Label}}</strong> <span class="muted">→ {{.To}} · grant <code>{{.Grant}}</code></span>
{{if eq .Action "begin_stage"}}<p class="muted">Starts attempt {{$run.Attempts}} + 1 at <span class="state">{{$run.Stage}}</span>. The route answers <code>202 Accepted</code>: a receipt of committed intent. A second begin is refused, not absorbed.</p>{{end}}
{{if eq .Action "complete_stage"}}<p class="muted">The machine's report that the stage finished. The run moves to the next stage, rests when that stage needs a person, or completes past the last.</p>{{end}}
{{if eq .Action "fail_stage"}}<label>Reason <input name="reason" required></label>
<p class="muted">The machine's report that the attempt did not succeed. With attempts left the run stalls; at attempt {{$.Data.MaxAttempts}} it fails.</p>{{end}}
{{if eq .Action "fail_run"}}<label>Reason <input name="reason" required></label>
<p class="muted">An incident record, distinct from abandoning: something went wrong, and the reason says what. Terminal.</p>{{end}}
<button>{{.Label}}</button>
</form>
{{end}}
{{else}}<div class="empty">No stage is in progress. The run is <span class="state">{{$run.State}}</span> at <span class="state">{{$run.Stage}}</span>; the stages it passed are evidence and cannot be stepped again.</div>{{end}}
</div>
<p><a href="/runs">Back to runs</a></p>
{{template "layout_foot" .}}{{end}}
`
