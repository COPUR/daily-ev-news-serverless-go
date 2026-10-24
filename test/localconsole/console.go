// Command localconsole is the local operator console: a developer harness that
// composes every context's inbound HTTP adapter in one process and serves
// plain HTML pages over them (ADR-0033).
//
// It sits at the integration-test position on purpose. test/ is the one place
// where wiring real adapters across contexts is permitted — test/pipeline does
// it — and tools/archcheck forbids shipped code from importing anything here.
// It has no BOM ID, is never built by `make build-arm64`, and is not the
// dashboard of DEVELOPMENT_PLAN.md §8.3. It refuses to start in a deployed
// runtime.
//
// Every page acts only by issuing a request to a mounted /v1 route. The console
// holds no business rule: what an operator sees is keyed on the status and the
// {code, message} a browser would receive, never on a shortcut past the route.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Stage is one pipeline component the console shows. Mount attaches the
// context's real routes; Pages attaches the console's HTML pages for it, which
// act only through those routes.
type Stage interface {
	Slug() string
	Name() string
	Summary() string
	// Templates returns the stage's own page templates, parsed after the
	// layout so that a stage can use the layout's blocks. Empty when the
	// stage's pages are in the shared set.
	Templates() string
	Mount(mux *http.ServeMux)
	Pages(mux *http.ServeMux, c *Console)
}

// Console is the harness: the stages in pipeline order, the templates, and the
// one mux both the /v1 routes and the pages hang off.
type Console struct {
	stages    []Stage
	templates *template.Template
	mux       *http.ServeMux
	routes    http.Handler
	operators *operators
	// authenticate is the verifier chain the /v1 routes sit behind, kept so a
	// page that must act under a verified principal without a route to call
	// — the relay, which stands in for a worker — sits behind the same one.
	authenticate func(http.Handler) http.Handler
	// copy is each stage's own refusal copy, by slug; the shared set is the
	// fallback. Per stage, because a generic code such as "refused" means
	// one thing at one route and another at the next, and the operator's
	// words for it must be the ones the stage that answered wrote.
	copy  map[string]map[string]string
	log   *slog.Logger
	clock func() time.Time
	// journal remembers the commands the pages send, and restored is what
	// replaying it did at start (journal.go). Both are nil when the console
	// remembers nothing, which is what every test builds unless it asks.
	journal  *journal
	restored *journalSummary
}

// refusalCopier is the optional half of a Stage: the operator's words for the
// refusal codes its context's register adds to the shared set. A stage that
// answers with a code nobody has copy for shows the generic line, so a new
// code is never hidden — it is just not yet explained.
type refusalCopier interface {
	RefusalCopy() map[string]string
}

// New builds the console. authenticate wraps the /v1 routes with the verifier
// that establishes the operator's principal; the pages carry the operator's
// credential into those routes on every call.
func New(stages []Stage, ops *operators, authenticate func(http.Handler) http.Handler, log *slog.Logger, clock func() time.Time) (*Console, error) {
	if len(stages) == 0 {
		return nil, errors.New("localconsole: no stages")
	}
	if ops == nil || authenticate == nil || log == nil || clock == nil {
		return nil, errors.New("localconsole: an operator source, a verifier, a logger and a clock are required")
	}
	tmpl, err := template.New("console").Funcs(template.FuncMap{
		"join": strings.Join,
		// perMille renders a speed as a multiple of the natural pace.
		"perMille": func(v uint32) string { return fmt.Sprintf("%.2f×", float64(v)/1000) },
		// millis renders a duration claim in seconds.
		"millis": func(v uint64) string { return fmt.Sprintf("%.1f s", float64(v)/1000) },
	}).Parse(templates)
	if err != nil {
		return nil, fmt.Errorf("localconsole: templates: %w", err)
	}
	for _, s := range stages {
		if s.Templates() == "" {
			continue
		}
		if _, err := tmpl.Parse(s.Templates()); err != nil {
			return nil, fmt.Errorf("localconsole: %s templates: %w", s.Slug(), err)
		}
	}

	c := &Console{stages: stages, templates: tmpl, mux: http.NewServeMux(), operators: ops, authenticate: authenticate, log: log, clock: clock, copy: map[string]map[string]string{}}
	for _, s := range stages {
		if copier, ok := s.(refusalCopier); ok {
			c.copy[s.Slug()] = copier.RefusalCopy()
		}
	}

	// The real routes, behind the real verifier. Mounted first so that a page
	// path can never shadow a route path: the routes are the contract.
	api := http.NewServeMux()
	for _, s := range stages {
		s.Mount(api)
	}
	c.routes = authenticate(api)
	c.mux.Handle("/v1/", c.routes)

	// The pages.
	c.mux.HandleFunc("GET /{$}", c.home)
	c.mux.HandleFunc("GET /console/operator", c.operatorPage)
	c.mux.HandleFunc("POST /console/operator", c.selectOperator)
	c.mux.HandleFunc("POST /console/operator/clear", c.clearOperator)
	for _, s := range stages {
		s.Pages(c.mux, c)
	}
	return c, nil
}

// Handler is the whole console.
func (c *Console) Handler() http.Handler { return c.mux }

// --- acting through the routes ---------------------------------------------

// reply is what a route answered, in the shape a browser would have received.
type reply struct {
	Status  int
	Body    []byte
	Code    string
	Message string
	// Header is what the route set, for a page that relays bytes rather than
	// rendering JSON (the reader's audio).
	Header http.Header
}

// OK reports a 2xx.
func (r reply) OK() bool { return r.Status >= 200 && r.Status < 300 }

// Decode reads a successful body into a wire type.
func (r reply) Decode(into any) error {
	if !r.OK() {
		return fmt.Errorf("localconsole: %d %s", r.Status, r.Code)
	}
	if len(r.Body) == 0 {
		return nil
	}
	return json.Unmarshal(r.Body, into)
}

// call issues a request to a mounted route on the operator's behalf. The
// operator's credential travels exactly as a browser's would — as the
// Authorization header the verifier reads — so the route admits or refuses the
// page the same way it would admit or refuse any client. A write the route
// accepts is remembered when the console keeps a journal.
func (c *Console) call(r *http.Request, method, path string, body any) reply {
	var raw []byte
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return reply{Status: http.StatusInternalServerError, Code: "internal_error", Message: "the request could not be encoded"}
		}
		raw = encoded
	}
	credential := c.operators.credential(r)
	send := func() reply { return c.send(r.Context(), credential, method, path, raw) }
	if !journalKeeps(method, path) {
		return send()
	}
	return c.journaled(r, journalEntry{Kind: entryRoute, Tenant: c.operators.tenant(r), Method: method, Path: path, Body: raw}, send)
}

// send issues one request to a mounted route under a credential, which is
// what both a page and a replay do.
func (c *Console) send(ctx context.Context, credential, method, path string, body []byte) reply {
	req := httptest.NewRequestWithContext(ctx, method, path, bytes.NewReader(body))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if credential != "" {
		req.Header.Set("Authorization", credential)
	}
	rec := httptest.NewRecorder()
	c.routes.ServeHTTP(rec, req)
	return replyFrom(rec)
}

// replyFrom reads what a handler answered into a reply, taking a refusal's
// stable code and fixed message from its {code, message} body.
func replyFrom(rec *httptest.ResponseRecorder) reply {
	out := reply{Status: rec.Code, Body: rec.Body.Bytes(), Header: rec.Header()}
	if !out.OK() {
		var problem struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		if json.Unmarshal(out.Body, &problem) == nil && problem.Code != "" {
			out.Code, out.Message = problem.Code, problem.Message
		} else {
			out.Code, out.Message = "unexpected_response", "the route answered with something that is not a refusal"
		}
	}
	return out
}

// --- rendering ----------------------------------------------------------------

// page is what every template receives.
type page struct {
	Title    string
	Harness  string
	Operator operatorView
	Stages   []stageView
	Stage    *stageView
	Refusal  *refusalView
	Data     any
	Now      time.Time
}

type stageView struct {
	Slug, Name, Summary string
	Current             bool
}

// refusalView presents a refusal keyed on its stable code. The copy comes from
// the code, never from the message string, which is why refusalCopy exists.
type refusalView struct {
	Status  int
	Code    string
	Message string
	Copy    string
	Path    string
}

// refusalCopy is what an operator is told for each code, in the operator's
// words rather than the protocol's. Keyed on the code because the message is a
// fixed string the route owns and may reword; the code is the contract.
var refusalCopy = map[string]string{
	"unauthenticated":      "No operator is selected, or the selection has expired. Pick an operator to continue.",
	"not_admitted":         "This operator is not admitted to act in this tenant right now. Tenant Management decides that; the console cannot override it.",
	"version_conflict":     "Something changed this record since the page was loaded. Reload it and decide again against the current version.",
	"illegal_transition":   "The record's state does not allow this action any more. The page you acted from was stale.",
	"invalid_request":      "The route refused the request as not a valid command.",
	"invalid_request_body": "The request body did not match the route's contract.",
	"internal_error":       "The route could not complete the request. Nothing was decided; the cause is in the console's log.",
}

func (c *Console) render(w http.ResponseWriter, r *http.Request, status int, name string, p page) {
	p.Harness = "local operator console — a developer harness, not the dashboard (ADR-0033)"
	p.Operator = c.operators.view(r, c.clock())
	p.Now = c.clock()
	for _, s := range c.stages {
		v := stageView{Slug: s.Slug(), Name: s.Name(), Summary: s.Summary()}
		if p.Stage != nil && p.Stage.Slug == v.Slug {
			v.Current = true
		}
		p.Stages = append(p.Stages, v)
	}
	if p.Refusal != nil && p.Refusal.Copy == "" {
		slug := ""
		if p.Stage != nil {
			slug = p.Stage.Slug
		}
		p.Refusal.Copy = c.copyFor(slug, p.Refusal.Code)
	}
	var buf bytes.Buffer
	if err := c.templates.ExecuteTemplate(&buf, name, p); err != nil {
		c.log.Error("localconsole: render", slog.String("template", name), slog.String("error", err.Error()))
		http.Error(w, "the page could not be rendered", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	// media-src 'self' admits the reader's <audio> element, whose bytes come
	// from the console's own relay of the tenant's authenticated route; every
	// other kind of resource stays refused.
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; media-src 'self'; form-action 'self'; base-uri 'none'")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

// copyFor is the operator's words for a code: the stage's own first, then the
// shared set, then a line that says only that the route refused.
func (c *Console) copyFor(slug, code string) string {
	if text, ok := c.copy[slug][code]; ok {
		return text
	}
	if text, ok := refusalCopy[code]; ok {
		return text
	}
	return "The route refused this action."
}

// refused renders a refusal for the page the operator acted from.
func (c *Console) refused(w http.ResponseWriter, r *http.Request, stage Stage, rep reply, backTo string) {
	var sv *stageView
	if stage != nil {
		sv = &stageView{Slug: stage.Slug(), Name: stage.Name(), Summary: stage.Summary()}
	}
	c.render(w, r, rep.Status, "refusal", page{
		Title: "Refused", Stage: sv,
		Refusal: &refusalView{Status: rep.Status, Code: rep.Code, Message: rep.Message, Path: backTo},
	})
}

func (c *Console) home(w http.ResponseWriter, r *http.Request) {
	p := page{Title: "Pipeline"}
	if c.restored != nil {
		p.Data = c.restored
	}
	c.render(w, r, http.StatusOK, "home", p)
}

// form reads a posted form, bounded. Pages post forms; routes receive JSON.
func form(r *http.Request) (url.Values, error) {
	r.Body = http.MaxBytesReader(nil, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		return nil, err
	}
	return r.PostForm, nil
}

// sortedKeys is for deterministic rendering of maps.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

var _ = io.EOF
