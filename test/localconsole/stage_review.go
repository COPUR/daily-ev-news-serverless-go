package main

import (
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/cursor"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The Review stage is the Content and editorial context: the REVIEW step of
// the pipeline, where a person decides. Its pages are derived from
// internal/content/domain/state.go — the verbs a page offers for an article
// are exactly the transitions legal from its state, read from the table at
// request time — and from the wire contract in internal/content/adapters/inbound.

type reviewStage struct {
	handler *inbound.Handler
	log     *slog.Logger
	// articles and svc are the repository and the use case behind the
	// handler, kept so the relay stage can read the outbox the commits here
	// wrote and deliver into the same editorial service. No page reads them:
	// a page acts only through the routes.
	articles *outbound.MemoryArticleRepository
	svc      *application.Service
	// voices is the synthesizer's closed voice list for the reader's forms,
	// and speechReady says whether a synthesizer is connected at all.
	voices      []string
	speechReady bool
}

// reviewOption configures the Review stage beyond its required wiring.
type reviewOption func(*reviewConfig)

type reviewConfig struct {
	speech application.SpeechSynthesizer
	voices []string
}

// withSpeech connects a speech synthesizer to the article readings (ADR-0034)
// and names the voices it answers for.
func withSpeech(speech application.SpeechSynthesizer, voices []string) reviewOption {
	return func(c *reviewConfig) { c.speech, c.voices = speech, voices }
}

func newReviewStage(admission httpauth.AdmissionSource, clock sk.Clock, log *slog.Logger, coverAssets []string, placement string, cursors cursor.KeyRing, opts ...reviewOption) (*reviewStage, error) {
	var cfg reviewConfig
	for _, opt := range opts {
		opt(&cfg)
	}
	handler, svc, articles, err := newContentHandler(admission, clock, log, coverAssets, placement, cursors, cfg.speech)
	if err != nil {
		return nil, err
	}
	voices := cfg.voices
	if len(voices) == 0 {
		voices = []string{application.DefaultVoice}
	}
	return &reviewStage{handler: handler, log: log, articles: articles, svc: svc, voices: voices, speechReady: cfg.speech != nil}, nil
}

func (s *reviewStage) Slug() string      { return "review" }
func (s *reviewStage) Name() string      { return "Review" }
func (s *reviewStage) Templates() string { return readerTemplates }
func (s *reviewStage) Summary() string {
	return "Content and editorial: a draft is reviewed, approved, published and archived by a person. DRAFT → UNDER_REVIEW → APPROVED → PUBLISHED → ARCHIVED, with rejection and withdrawal returning to DRAFT."
}

// Mount attaches Content's real routes. Both patterns are needed: the
// collection and everything under it.
func (s *reviewStage) Mount(mux *http.ServeMux) {
	routes := s.handler.Routes()
	mux.Handle("/v1/tenants/{tenantId}/articles", routes)
	mux.Handle("/v1/tenants/{tenantId}/articles/", routes)
}

func (s *reviewStage) Pages(mux *http.ServeMux, c *Console) {
	mux.HandleFunc("GET /review", func(w http.ResponseWriter, r *http.Request) { s.list(w, r, c) })
	mux.HandleFunc("POST /review/draft", func(w http.ResponseWriter, r *http.Request) { s.draft(w, r, c) })
	mux.HandleFunc("GET /review/{articleId}", func(w http.ResponseWriter, r *http.Request) { s.detail(w, r, c) })
	mux.HandleFunc("POST /review/{articleId}/{action}", func(w http.ResponseWriter, r *http.Request) { s.act(w, r, c) })
	s.readerPages(mux, c)
}

// --- the wire contract, as this client reads it -------------------------------

type articleWire struct {
	ArticleId       string     `json:"articleId"`
	State           string     `json:"state"`
	Version         uint64     `json:"version"`
	CurrentRevision uint64     `json:"currentRevision"`
	ContentHash     string     `json:"contentHash"`
	Headline        string     `json:"headline"`
	Body            string     `json:"body"`
	Locale          string     `json:"locale"`
	RevisionCount   int        `json:"revisionCount"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
	Approved        bool       `json:"approved"`
	ApprovedAt      *time.Time `json:"approvedAt,omitempty"`
	Published       bool       `json:"published"`
	PublishedAt     *time.Time `json:"publishedAt,omitempty"`
	CoverAsset      string     `json:"coverAsset,omitempty"`
}

type listWire struct {
	Items      []articleWire `json:"items"`
	NextCursor string        `json:"nextCursor,omitempty"`
}

// --- verbs from the table -------------------------------------------------------

// verb is one action legal from a state, with the state it leads to.
type verb struct {
	Action string
	To     string
	Label  string
}

// verbsFor reads the transition table. It is the only place the console
// decides what to offer, and it decides nothing itself: an action absent from
// domain.Transition is absent from the page.
func verbsFor(state string) []verb {
	from, err := domain.ParseEditorialState(state)
	if err != nil {
		return nil
	}
	var out []verb
	for _, to := range domain.AllEditorialStates() {
		if action, ok := domain.Transition(from, to); ok {
			out = append(out, verb{Action: string(action), To: string(to), Label: verbLabels[string(action)]})
		}
	}
	return out
}

// verbLabels are the operator's words for each action. Keyed on the action
// the table names; an action with no label shows its name, so a new transition
// is never hidden by a missing entry.
var verbLabels = map[string]string{
	"submit_for_review": "Submit for review",
	"reject":            "Reject",
	"approve":           "Approve",
	"withdraw_approval": "Withdraw approval",
	"publish":           "Publish",
	"archive":           "Archive",
}

// verbRoutes is the transport mapping from an action to Content's route. This
// is not the verb set — the set is the table's — it is where each verb is sent.
var verbRoutes = map[string]struct{ method, suffix string }{
	"submit_for_review": {http.MethodPost, "/submit-for-review"},
	"reject":            {http.MethodPost, "/rejection"},
	"approve":           {http.MethodPost, "/approval"},
	"withdraw_approval": {http.MethodDelete, "/approval"},
	"publish":           {http.MethodPost, "/publication"},
	"archive":           {http.MethodPost, "/archival"},
	"revise":            {http.MethodPost, "/revisions"},
}

// --- pages ----------------------------------------------------------------------

type reviewListData struct {
	States    []string
	State     string
	Items     []articleWire
	Notice    string
	Draftable bool
}

type reviewDetailData struct {
	Article   articleWire
	Verbs     []verb
	Revisable bool
	Notice    string
	ActorId   string
	Now       string
}

func (s *reviewStage) view() *stageView {
	return &stageView{Slug: s.Slug(), Name: s.Name(), Summary: s.Summary(), Current: true}
}

func (s *reviewStage) collection(c *Console, r *http.Request) (string, bool) {
	tenant := c.operators.tenant(r)
	if tenant == "" {
		return "", false
	}
	return "/v1/tenants/" + url.PathEscape(tenant) + "/articles", true
}

func (s *reviewStage) list(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.collection(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	state := r.URL.Query().Get("state")
	if state == "" {
		state = string(domain.StateDraft)
	}
	rep := c.call(r, http.MethodGet, base+"?state="+url.QueryEscape(state)+"&limit=50", nil)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/review")
		return
	}
	var pageWire listWire
	if err := rep.Decode(&pageWire); err != nil {
		c.refused(w, r, s, reply{Status: 500, Code: "unexpected_response", Message: err.Error()}, "/review")
		return
	}
	var states []string
	for _, st := range domain.AllEditorialStates() {
		states = append(states, string(st))
	}
	c.render(w, r, http.StatusOK, "review_list", page{Title: "Review · " + state, Stage: s.view(), Data: reviewListData{
		States: states, State: state, Items: pageWire.Items, Notice: notice(r), Draftable: true,
	}})
}

func (s *reviewStage) detail(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.collection(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	id := r.PathValue("articleId")
	rep := c.call(r, http.MethodGet, base+"/"+url.PathEscape(id), nil)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/review")
		return
	}
	var article articleWire
	if err := rep.Decode(&article); err != nil {
		c.refused(w, r, s, reply{Status: 500, Code: "unexpected_response", Message: err.Error()}, "/review")
		return
	}
	c.render(w, r, http.StatusOK, "review_detail", page{Title: "Review · " + article.Headline, Stage: s.view(), Data: reviewDetailData{
		Article: article, Verbs: verbsFor(article.State),
		// Revision is not a transition: only a draft is revisable, and the
		// page names the state that made the text read-only.
		Revisable: article.State == string(domain.StateDraft),
		Notice:    notice(r), ActorId: c.operators.view(r, c.clock()).Subject,
		Now: c.clock().UTC().Format(time.RFC3339Nano),
	}})
}

func (s *reviewStage) draft(w http.ResponseWriter, r *http.Request, c *Console) {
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
		"articleId": values.Get("articleId"), "headline": values.Get("headline"), "body": values.Get("body"),
		"locale": values.Get("locale"),
	}
	rep := c.call(r, http.MethodPost, base, body)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/review")
		return
	}
	var created articleWire
	_ = rep.Decode(&created)
	http.Redirect(w, r, "/review/"+url.PathEscape(created.ArticleId)+"?ok=drafted", http.StatusSeeOther)
}

// act sends one verb to its route. The verb must be one the table allows from
// the article's current state as the page saw it; the route re-checks that
// against the current state, and a stale page gets the real refusal.
func (s *reviewStage) act(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.collection(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	id, action := r.PathValue("articleId"), r.PathValue("action")
	route, known := verbRoutes[action]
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
	// No actorId: the route records the admitted subject and refuses a body
	// that names one.
	body := map[string]any{"expectedVersion": expected}
	switch action {
	case "reject":
		body["reason"] = values.Get("reason")
	case "approve":
		revision, _ := strconv.ParseUint(values.Get("revision"), 10, 64)
		body["revision"], body["contentHash"], body["coverAsset"] = revision, values.Get("contentHash"), values.Get("coverAsset")
	case "publish":
		at, err := time.Parse(time.RFC3339, values.Get("publishAt"))
		if err != nil {
			at = c.clock()
		}
		body["publishAt"] = at.UTC().Format(time.RFC3339Nano)
	case "revise":
		body["headline"], body["body"], body["locale"] = values.Get("headline"), values.Get("body"), values.Get("locale")
	}
	rep := c.call(r, route.method, base+"/"+url.PathEscape(id)+route.suffix, body)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/review/"+url.PathEscape(id))
		return
	}
	flag := action
	if action == "publish" && rep.Status == http.StatusAccepted {
		// 202: a receipt of committed intent, not a claim about the outside
		// world. The page says accepted, never posted.
		flag = "publication_accepted"
	}
	http.Redirect(w, r, "/review/"+url.PathEscape(id)+"?ok="+flag, http.StatusSeeOther)
}

// notices are the operator's words for what just happened, keyed on the flag
// the redirect carried.
var notices = map[string]string{
	"drafted":              "Draft created.",
	"submit_for_review":    "Submitted for review.",
	"reject":               "Rejected; back to draft.",
	"approve":              "Approved. The approval binds this exact revision and content hash.",
	"withdraw_approval":    "Approval withdrawn; back to draft.",
	"publication_accepted": "Publication accepted. This is a receipt of committed intent; delivery is a separate fact.",
	"archive":              "Archived. This is terminal.",
	"revise":               "Revised: a new revision with its own provenance.",
}

func notice(r *http.Request) string {
	return notices[r.URL.Query().Get("ok")]
}
