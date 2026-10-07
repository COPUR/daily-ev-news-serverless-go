package main

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
)

// The Reader is the Review stage's page for an article's audio readings
// (ADR-0034, the "sesli okuma"). It is derived from
// internal/content/domain/reading.go the way the review pages are derived from
// state.go: the verbs a reading offers are exactly the transitions its table
// allows from the state the route answered with, and the copy for a refusal
// is keyed on the route's code.
//
// The page's claims are the honest ones. A rendering is the model's proposal
// and says "model-generated, not reviewed" until a named person accepts it;
// the person accepts the audio they heard, named by its hash; a reading of a
// revision the article has moved past says it is stale and is not regenerated;
// and nothing here attaches a reading to a publication. A grant the membership
// lacks is not hidden: the route answers not_admitted, as on every other page.

// --- the wire contract, as this client reads it ---------------------------------

type renderingWire struct {
	AudioHash     string    `json:"audioHash"`
	MediaType     string    `json:"mediaType"`
	ByteCount     uint64    `json:"byteCount"`
	SampleRateHz  uint32    `json:"sampleRateHz"`
	DurationMs    uint64    `json:"durationMs"`
	Model         string    `json:"model"`
	SynthesizedAt time.Time `json:"synthesizedAt"`
}

type readingDecisionWire struct {
	Actor     string    `json:"actor"`
	DecidedAt time.Time `json:"decidedAt"`
	Reason    string    `json:"reason"`
}

type readingWire struct {
	ReadingId         string               `json:"readingId"`
	ArticleId         string               `json:"articleId"`
	State             string               `json:"state"`
	Version           uint64               `json:"version"`
	SourceRevision    uint64               `json:"sourceRevision"`
	SourceContentHash string               `json:"sourceContentHash"`
	Locale            string               `json:"locale"`
	Script            string               `json:"script"`
	ScriptHash        string               `json:"scriptHash"`
	ScriptBy          string               `json:"scriptBy"`
	Voice             string               `json:"voice"`
	SpeedPerMille     uint32               `json:"speedPerMille"`
	SettingsHash      string               `json:"settingsHash"`
	Stale             bool                 `json:"stale"`
	Rendering         *renderingWire       `json:"rendering"`
	Decision          *readingDecisionWire `json:"decision"`
	CreatedAt         time.Time            `json:"createdAt"`
	UpdatedAt         time.Time            `json:"updatedAt"`
}

type readingListWire struct {
	Items []readingWire `json:"items"`
}

// --- verbs from the table ---------------------------------------------------------

// readerVerbs is what a reading in one state offers. Each is read from the
// reading's transition table; none is decided here.
type readerVerbs struct {
	// Script: the script and settings may be saved. In SCRIPT that is not a
	// transition; from REJECTED it is the transition back to SCRIPT.
	Script bool
	// Synthesize: the model may be asked for a rendering, SCRIPT → PROPOSED.
	Synthesize bool
	// Decide: a person may accept or reject, PROPOSED → ACCEPTED | REJECTED.
	Decide bool
}

func readerVerbsFor(state string) readerVerbs {
	st := domain.ReadingState(state)
	return readerVerbs{
		Script:     st == domain.ReadingScript || domain.CheckReadingTransition(st, domain.ReadingScript) == nil,
		Synthesize: domain.CheckReadingTransition(st, domain.ReadingProposed) == nil,
		Decide:     domain.CheckReadingTransition(st, domain.ReadingAccepted) == nil && domain.CheckReadingTransition(st, domain.ReadingRejected) == nil,
	}
}

// readerSpeeds is the closed list the forms offer, inside the domain's range.
var readerSpeeds = []uint32{750, 900, 1000, 1100, 1250, 1500}

type speedOption struct {
	Value    uint32
	Selected bool
}

func speedOptions(selected uint32) []speedOption {
	if selected == 0 {
		selected = domain.DefaultSpeedPerMille
	}
	out := make([]speedOption, 0, len(readerSpeeds))
	for _, v := range readerSpeeds {
		out = append(out, speedOption{Value: v, Selected: v == selected})
	}
	return out
}

type readerData struct {
	Article        articleWire
	Readings       []readingWire
	Current        *readingWire
	Verbs          readerVerbs
	Creatable      bool
	AtLimit        bool
	Voices         []string
	Speeds         []speedOption
	NewSpeeds      []speedOption
	SpeechReady    bool
	Notice         string
	MaxScriptBytes int
}

var readerNotices = map[string]string{
	"reading_created":    "Reading started. The script below is what will be read; editing it never changes the article.",
	"reading_script":     "Script saved. Ask the model to read it when it says what you want said.",
	"reading_synthesize": "The model answered with a rendering. Listen to it before you decide: it is model-generated and unreviewed.",
	"reading_accept":     "Accepted under your name, bound to the audio you heard and the script it reads.",
	"reading_reject":     "Rejected, with your reason. Edit the script to start over; the rejected rendering stays on record until then.",
}

// readerRefusalCopy is the operator's words for the reading codes, keyed on
// the code Content's register maps them to.
var readerRefusalCopy = map[string]string{
	"article_not_found":          "No article with that id exists in this tenant. An id that exists for another tenant looks exactly the same.",
	"reading_not_found":          "No reading with that id exists for this article in this tenant.",
	"reading_has_no_rendering":   "This reading holds no rendering yet. Ask the model to read the script first.",
	"reading_limit_reached":      "This article holds as many readings as it may. An accepted reading is final; a rejected one can be edited and read again.",
	"reading_requires_approval":  "An article is read aloud once a person has approved it. Approve the revision first; a draft changes and is not read.",
	"rendering_not_current":      "The rendering you answered is not this reading's current one. Reload, listen again and decide again.",
	"reading_illegal_transition": "The reading's state does not allow this any more. The page you acted from was stale.",
	"unsupported_voice":          "The speech model does not have that voice. Pick one of the voices the form offers.",
	"speech_unavailable":         "The speech model could not be reached, or answered with something that is not a rendering. Nothing was recorded; the script is kept. Check the local wrapper and try again.",
	"audio_unavailable":          "The rendering's bytes could not be stored or read back intact. Nothing was decided.",
	"invalid_script":             "The script is empty, longer than a reading may be, or not valid text.",
	"invalid_synthesis_settings": "The voice or speed is outside what a reading accepts.",
	"invalid_reading_decision":   "A rejection records why, in at most a thousand bytes.",
}

// RefusalCopy is the Review stage's own copy: the reader's codes.
func (s *reviewStage) RefusalCopy() map[string]string { return readerRefusalCopy }

// consoleAudioRoot is where renderings are kept: under CONSOLE_DATA_DIR when
// the process names one, a temporary directory otherwise, like the collected
// raw items.
func consoleAudioRoot() string {
	if root := strings.TrimSpace(os.Getenv("CONSOLE_DATA_DIR")); root != "" {
		return filepath.Join(root, "audio")
	}
	return filepath.Join(os.TempDir(), "localconsole-audio")
}

func (s *reviewStage) readerPages(mux *http.ServeMux, c *Console) {
	mux.HandleFunc("GET /review/{articleId}/reader", func(w http.ResponseWriter, r *http.Request) { s.reader(w, r, c) })
	mux.HandleFunc("POST /review/{articleId}/reader/create", func(w http.ResponseWriter, r *http.Request) { s.createReading(w, r, c) })
	mux.HandleFunc("POST /review/{articleId}/reader/{readingId}/{action}", func(w http.ResponseWriter, r *http.Request) { s.actOnReading(w, r, c) })
	mux.HandleFunc("GET /review/{articleId}/reader/{readingId}/audio", func(w http.ResponseWriter, r *http.Request) { s.readerAudio(w, r, c) })
}

func readerPath(articleId string) string { return "/review/" + url.PathEscape(articleId) + "/reader" }

func (s *reviewStage) reader(w http.ResponseWriter, r *http.Request, c *Console) {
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
	rep = c.call(r, http.MethodGet, base+"/"+url.PathEscape(id)+"/readings", nil)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/review/"+url.PathEscape(id))
		return
	}
	var list readingListWire
	if err := rep.Decode(&list); err != nil {
		c.refused(w, r, s, reply{Status: 500, Code: "unexpected_response", Message: err.Error()}, "/review/"+url.PathEscape(id))
		return
	}
	// Newest first, and the one the operator chose, or the newest.
	readings := make([]readingWire, 0, len(list.Items))
	for i := len(list.Items) - 1; i >= 0; i-- {
		readings = append(readings, list.Items[i])
	}
	var current *readingWire
	chosen := r.URL.Query().Get("reading")
	for i := range readings {
		if readings[i].ReadingId == chosen {
			current = &readings[i]
		}
	}
	if current == nil && len(readings) > 0 {
		current = &readings[0]
	}
	data := readerData{
		Article: article, Readings: readings, Current: current,
		AtLimit: len(readings) >= domain.MaxReadingsPerArticle,
		Voices:  s.voices, NewSpeeds: speedOptions(0), SpeechReady: s.speechReady,
		Notice: readerNotices[r.URL.Query().Get("ok")], MaxScriptBytes: domain.MaxScriptBytes,
	}
	// A reading is started from an approved or published revision: the
	// route refuses anything else, so the page does not offer it.
	data.Creatable = (article.State == string(domain.StateApproved) || article.State == string(domain.StatePublished)) && !data.AtLimit
	if current != nil {
		data.Verbs = readerVerbsFor(current.State)
		data.Speeds = speedOptions(current.SpeedPerMille)
	}
	c.render(w, r, http.StatusOK, "review_reader", page{Title: "Reader · " + article.Headline, Stage: s.view(), Data: data})
}

func speedFrom(values url.Values) uint32 {
	v, err := strconv.ParseUint(values.Get("speedPerMille"), 10, 32)
	if err != nil {
		return 0
	}
	return uint32(v)
}

func (s *reviewStage) createReading(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.collection(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	id := r.PathValue("articleId")
	values, err := form(r)
	if err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	rep := c.call(r, http.MethodPost, base+"/"+url.PathEscape(id)+"/readings", map[string]any{
		"script": values.Get("script"), "voice": values.Get("voice"), "speedPerMille": speedFrom(values),
	})
	if !rep.OK() {
		c.refused(w, r, s, rep, readerPath(id))
		return
	}
	var created readingWire
	if err := rep.Decode(&created); err != nil {
		c.refused(w, r, s, reply{Status: 500, Code: "unexpected_response", Message: err.Error()}, readerPath(id))
		return
	}
	http.Redirect(w, r, readerPath(id)+"?reading="+url.QueryEscape(created.ReadingId)+"&ok=reading_created", http.StatusSeeOther)
}

// readerRoutes maps a page action to the route suffix it posts to.
var readerRoutes = map[string]string{
	"script":     "/script",
	"synthesize": "/synthesis",
	"accept":     "/acceptance",
	"reject":     "/rejection",
}

func (s *reviewStage) actOnReading(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.collection(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	id, readingId, action := r.PathValue("articleId"), r.PathValue("readingId"), r.PathValue("action")
	suffix, known := readerRoutes[action]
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
		http.Error(w, "bad form: the page lost the version it read; reload the reading and decide again", http.StatusBadRequest)
		return
	}
	// No actorId: the route records the admitted subject.
	body := map[string]any{"expectedVersion": expected}
	switch action {
	case "script":
		body["script"], body["voice"], body["speedPerMille"] = values.Get("script"), values.Get("voice"), speedFrom(values)
	case "accept":
		body["audioHash"] = values.Get("audioHash")
	case "reject":
		body["reason"] = values.Get("reason")
	}
	back := readerPath(id) + "?reading=" + url.QueryEscape(readingId)
	rep := c.call(r, http.MethodPost, base+"/"+url.PathEscape(id)+"/readings/"+url.PathEscape(readingId)+suffix, body)
	if !rep.OK() {
		c.refused(w, r, s, rep, back)
		return
	}
	http.Redirect(w, r, back+"&ok=reading_"+action, http.StatusSeeOther)
}

// readerAudio relays a rendering's bytes from the tenant's own route to the
// page's <audio> element: the same admission as every other request, the media
// type re-checked against the closed list, never sniffed, never cached.
func (s *reviewStage) readerAudio(w http.ResponseWriter, r *http.Request, c *Console) {
	base, ok := s.collection(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	id, readingId := r.PathValue("articleId"), r.PathValue("readingId")
	rep := c.call(r, http.MethodGet, base+"/"+url.PathEscape(id)+"/readings/"+url.PathEscape(readingId)+"/audio", nil)
	if !rep.OK() {
		c.refused(w, r, s, rep, readerPath(id))
		return
	}
	mediaType, err := domain.ParseAudioMediaType(rep.Header.Get("Content-Type"))
	if err != nil {
		c.refused(w, r, s, reply{Status: http.StatusBadGateway, Code: "unexpected_response", Message: "the route answered with a media type a rendering may not declare"}, readerPath(id))
		return
	}
	w.Header().Set("Content-Type", mediaType)
	w.Header().Set("Content-Length", strconv.Itoa(len(rep.Body)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(rep.Body)
}

const readerTemplates = `
{{define "review_reader"}}{{template "layout_head" .}}
{{$a := .Data.Article}}
<h1>Audio reader <span class="state">sesli okuma</span></h1>
<p><a href="/review/{{$a.ArticleId}}">{{$a.Headline}}</a> · <span class="id">{{$a.ArticleId}}</span> · <span class="state">{{$a.State}}</span> · revision {{$a.CurrentRevision}} of {{$a.RevisionCount}} · <span class="muted">{{$a.Locale}}</span></p>
<p class="muted">A reading is a spoken rendering of one exact approved revision, made by a speech model running on this machine (ADR-0034). The model's rendering is a proposal: it is model-generated and unreviewed until a named person listens to it and accepts it. Editing the script never changes the article, and publishing never attaches a reading. A grant your membership lacks is not hidden here: the route answers <code>not_admitted</code>.</p>
{{with .Data.Notice}}<div class="ok">{{.}}</div>{{end}}
{{if not .Data.SpeechReady}}<div class="refusal">No speech model is connected to this console, so asking for a reading is refused with <code>speech_unavailable</code>. Start the local wrapper and restart the console with <code>CONSOLE_TTS_ENDPOINT</code> set to its loopback URL (docs/LOCAL_DEVELOPMENT.md, "The audio reader").</div>{{end}}

{{with .Data.Current}}{{$r := .}}
{{if $r.Stale}}<div class="refusal"><strong>Stale.</strong> The article has moved past revision {{$r.SourceRevision}}, which this reading reads. It is shown as it was and is not regenerated; reading the new revision is a new reading, once that revision is approved.</div>{{end}}
<h2>Reading <span class="id">{{$r.ReadingId}}</span> <span class="state">{{$r.State}}</span></h2>
<table>
<tr><th>Reads</th><th>Script</th><th>Voice · speed</th><th>Version</th></tr>
<tr><td>revision {{$r.SourceRevision}} · {{$r.Locale}}<br><code>{{$r.SourceContentHash}}</code></td><td><code>{{$r.ScriptHash}}</code><br><span class="muted">written by <code>{{$r.ScriptBy}}</code></span></td><td>{{$r.Voice}} · {{perMille $r.SpeedPerMille}}</td><td>{{$r.Version}}</td></tr>
</table>
{{with $r.Rendering}}
<div class="panel">
{{if eq $r.State "ACCEPTED"}}<p><strong>Accepted</strong> by <code>{{$r.Decision.Actor}}</code> at {{$r.Decision.DecidedAt}}, bound to revision {{$r.SourceRevision}}, script <code>{{$r.ScriptHash}}</code> and audio <code>{{.AudioHash}}</code>.</p>
{{else if eq $r.State "REJECTED"}}<p><strong>Rejected</strong> by <code>{{$r.Decision.Actor}}</code> at {{$r.Decision.DecidedAt}}: {{$r.Decision.Reason}}</p>
{{else}}<p><strong>Model-generated reading — not reviewed.</strong> Listen to all of it before deciding; only a named person can accept or reject it.</p>{{end}}
<figure>
<audio controls preload="none" src="/review/{{$a.ArticleId}}/reader/{{$r.ReadingId}}/audio"></audio>
<figcaption class="muted">{{.Model}} · {{.MediaType}} · {{.ByteCount}} bytes{{if .SampleRateHz}} · {{.SampleRateHz}} Hz{{end}}{{if .DurationMs}} · {{millis .DurationMs}}{{end}} · synthesized {{.SynthesizedAt}} · audio <code>{{.AudioHash}}</code>. Sample rate and duration are the model's claims: the server never decodes the bytes.</figcaption>
</figure>
</div>
{{end}}

<h2>What can happen next</h2>
{{if $.Data.Verbs.Decide}}
<form method="post" action="/review/{{$a.ArticleId}}/reader/{{$r.ReadingId}}/accept" class="panel">
<input type="hidden" name="expectedVersion" value="{{$r.Version}}">
<input type="hidden" name="audioHash" value="{{$r.Rendering.AudioHash}}">
<strong>Accept this reading</strong> <span class="muted">→ ACCEPTED, final</span>
<p class="muted">Accept what you heard: the acceptance binds audio <code>{{$r.Rendering.AudioHash}}</code>, script <code>{{$r.ScriptHash}}</code> and revision {{$r.SourceRevision}} to your name. A later change is a new reading.</p>
<button class="primary">Accept</button>
</form>
<form method="post" action="/review/{{$a.ArticleId}}/reader/{{$r.ReadingId}}/reject" class="panel">
<input type="hidden" name="expectedVersion" value="{{$r.Version}}">
<strong>Reject this reading</strong> <span class="muted">→ REJECTED</span>
<label>Reason <span class="muted">(required: what is wrong with how it reads)</span> <input name="reason" required maxlength="1000"></label>
<button class="primary">Reject</button>
</form>
{{end}}
{{if $.Data.Verbs.Synthesize}}
<form method="post" action="/review/{{$a.ArticleId}}/reader/{{$r.ReadingId}}/synthesize" class="panel">
<input type="hidden" name="expectedVersion" value="{{$r.Version}}">
<strong>Ask the model to read the script</strong> <span class="muted">→ PROPOSED</span>
<p class="muted">One call to the local speech model with the script below, its locale, the voice and the speed, and nothing else. It may take a while for a long script; a failure records nothing and keeps the script.</p>
<button class="primary">Read aloud</button>
</form>
{{end}}
{{if $.Data.Verbs.Script}}
<form method="post" action="/review/{{$a.ArticleId}}/reader/{{$r.ReadingId}}/script" class="panel">
<input type="hidden" name="expectedVersion" value="{{$r.Version}}">
<strong>Edit the script</strong>{{if eq $r.State "REJECTED"}} <span class="muted">→ SCRIPT: saving drops the rejected rendering and starts over</span>{{end}}
<label>Script <span class="muted">(the exact text that is read; at most {{$.Data.MaxScriptBytes}} bytes; the article is not changed)</span> <textarea name="script" required rows="8">{{$r.Script}}</textarea></label>
<label>Voice <select name="voice">{{range $.Data.Voices}}<option value="{{.}}"{{if eq . $r.Voice}} selected{{end}}>{{.}}</option>{{end}}</select></label>
<label>Speed <select name="speedPerMille">{{range $.Data.Speeds}}<option value="{{.Value}}"{{if .Selected}} selected{{end}}>{{perMille .Value}}</option>{{end}}</select></label>
<button>Save script</button>
</form>
{{end}}
{{if eq $r.State "ACCEPTED"}}<div class="empty">Nothing. An accepted reading is final; a later change is a new reading.</div>{{end}}
{{if eq $r.State "PROPOSED"}}<p class="muted">The script cannot change while a rendering awaits a decision: answer the rendering first.</p>{{end}}
{{else}}
<div class="empty">No reading requested. The script defaults to the current revision's headline and body; editing it changes nothing on the article.</div>
{{end}}

{{if .Data.Creatable}}
<form method="post" action="/review/{{$a.ArticleId}}/reader/create" class="panel">
<strong>Start a new reading</strong> <span class="muted">of revision {{$a.CurrentRevision}}</span>
<label>Script <span class="muted">(leave empty to read the headline and body; at most {{.Data.MaxScriptBytes}} bytes)</span> <textarea name="script" rows="4"></textarea></label>
<label>Voice <select name="voice">{{range .Data.Voices}}<option value="{{.}}">{{.}}</option>{{end}}</select></label>
<label>Speed <select name="speedPerMille">{{range .Data.NewSpeeds}}<option value="{{.Value}}"{{if .Selected}} selected{{end}}>{{perMille .Value}}</option>{{end}}</select></label>
<button class="primary">Start reading</button>
</form>
{{else if .Data.AtLimit}}<p class="muted">This article holds as many readings as it may.</p>
{{else}}<p class="muted">A reading is started from an approved or published revision; this article is <span class="state">{{$a.State}}</span>.</p>{{end}}

<h2>History</h2>
{{if .Data.Readings}}
<table>
<tr><th>Reading</th><th>State</th><th>Reads</th><th>Voice · speed</th><th>Rendering</th><th>Decided</th></tr>
{{range .Data.Readings}}<tr>
<td><a class="id" href="/review/{{$a.ArticleId}}/reader?reading={{.ReadingId}}">{{.ReadingId}}</a></td>
<td><span class="state">{{.State}}</span>{{if .Stale}} <span class="state">stale</span>{{end}}</td>
<td>revision {{.SourceRevision}}</td>
<td>{{.Voice}} · {{perMille .SpeedPerMille}}</td>
<td>{{with .Rendering}}{{.Model}}{{if .DurationMs}} · {{millis .DurationMs}}{{end}}{{else}}<span class="muted">none</span>{{end}}</td>
<td>{{with .Decision}}<code>{{.Actor}}</code>{{else}}<span class="muted">—</span>{{end}}</td>
</tr>{{end}}
</table>
{{else}}<div class="empty">No readings of this article yet.</div>{{end}}
<p><a href="/review/{{$a.ArticleId}}">Back to the article</a></p>
{{template "layout_foot" .}}{{end}}
`
