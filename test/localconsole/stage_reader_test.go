package main

import (
	"encoding/json"
	"errors"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The Reader page (ADR-0034) through the routes, against a speech model the
// test serves on loopback — the one kind of host the adapter accepts, so
// nothing is relaxed to reach it.

const (
	readerCover    = "mca_2m9q4x7k3b8vn5htgpr61z"
	readerHeadline = "Türkiye'de hızlı şarj ağı 2026'da iki katına çıkıyor"
	readerBody     = "Enerji Bakanlığı, otoyol koridorlarındaki DC hızlı şarj istasyonu sayısının yıl sonuna kadar iki katına çıkarılacağını açıkladı."
	readerWav      = "RIFF\x24\x00\x00\x00WAVEfmt console test pcm"
)

var readingIdPattern = regexp.MustCompile(`reading=(ard_[0-9a-z]{22})`)

// fakeSpeechModel is the developer's local wrapper, as the test sees it.
type fakeSpeechModel struct {
	mu   sync.Mutex
	last map[string]any
	hits int
}

func (m *fakeSpeechModel) serve(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		m.last, m.hits = body, m.hits+1
		m.mu.Unlock()
		w.Header().Set("Content-Type", "audio/wav")
		w.Header().Set("X-Sample-Rate", "48000")
		w.Header().Set("X-Duration-Ms", "2400")
		w.Header().Set("X-Model", "ema-lightning")
		_, _ = io.WriteString(w, readerWav)
	}))
	t.Cleanup(server.Close)
	return server
}

// readerHarness builds the Review stage, with a speech model when one is given.
func readerHarness(t *testing.T, model *fakeSpeechModel) *stageHarness {
	t.Helper()
	t.Setenv("CONSOLE_DATA_DIR", t.TempDir())
	var opts []stageOption
	if model != nil {
		synthesizer, err := outbound.NewLocalSpeechSynthesizer(model.serve(t).URL+"/tts", outbound.LocalSpeechOptions{})
		if err != nil {
			t.Fatal(err)
		}
		opts = append(opts, withSpeech(synthesizer, synthesizer.Voices()))
	}
	return newStageHarness(t, func(adm *admissions, clock sk.Clock, log *slog.Logger) []Stage {
		admission, err := adm.For("content")
		if err != nil {
			t.Fatal(err)
		}
		review, err := newReviewStage(admission, clock, log, []string{readerCover}, tenanttest.CellPrimary, testCursorKeys(t), opts...)
		if err != nil {
			t.Fatal(err)
		}
		return []Stage{review}
	})
}

// approvedThroughThePages drafts, submits and approves a Turkish article.
func approvedThroughThePages(t *testing.T, h *stageHarness, as []*http.Cookie) string {
	t.Helper()
	rec := h.post(as, "/review/draft", url.Values{"headline": {readerHeadline}, "body": {readerBody}, "locale": {"tr"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("draft: %d %s", rec.Code, head(rec, 400))
	}
	article := location(t, rec)
	if rec := h.post(as, article+"/submit_for_review", url.Values{"expectedVersion": {"1"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("submit: %d %s", rec.Code, head(rec, 400))
	}
	hash := regexp.MustCompile(`name="contentHash" value="([0-9a-f]+)"`).FindStringSubmatch(h.get(as, article).Body.String())
	if hash == nil {
		t.Fatal("no content hash on the article page")
	}
	if rec := h.post(as, article+"/approve", url.Values{"expectedVersion": {"2"}, "revision": {"1"}, "contentHash": {hash[1]}, "coverAsset": {readerCover}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("approve: %d %s", rec.Code, head(rec, 600))
	}
	return strings.TrimPrefix(article, "/review/")
}

// startReading starts a reading through the page and returns its id.
func startReading(t *testing.T, h *stageHarness, as []*http.Cookie, articleId string) string {
	t.Helper()
	rec := h.post(as, "/review/"+articleId+"/reader/create", url.Values{"script": {""}, "voice": {"default"}, "speedPerMille": {"1000"}})
	if rec.Code != http.StatusSeeOther || !strings.HasSuffix(rec.Header().Get("Location"), "&ok=reading_created") {
		t.Fatalf("create: %d %q %s", rec.Code, rec.Header().Get("Location"), head(rec, 600))
	}
	m := readingIdPattern.FindStringSubmatch(rec.Header().Get("Location"))
	if m == nil {
		t.Fatalf("create redirected to %q", rec.Header().Get("Location"))
	}
	return m[1]
}

func TestTheReaderTakesAnApprovedArticleFromScriptToAnAcceptedReading(t *testing.T) {
	model := &fakeSpeechModel{}
	h := readerHarness(t, model)
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	id := approvedThroughThePages(t, h, asA)
	reader := "/review/" + id + "/reader"

	if body := h.get(asA, "/review/"+id).Body.String(); !strings.Contains(body, `href="`+reader+`"`) {
		t.Fatal("the article page does not link to its reader")
	}
	rec := h.get(asA, reader)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "No reading requested") || !strings.Contains(body, `action="`+reader+`/create"`) {
		t.Fatalf("empty reader: %d %s", rec.Code, head(rec, 3000))
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "media-src 'self'") || !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("CSP = %q", csp)
	}
	if strings.Contains(body, "No speech model is connected") {
		t.Fatal("the page says no model is connected while one is")
	}

	readingId := startReading(t, h, asA, id)
	page := reader + "?reading=" + readingId
	body = h.get(asA, page).Body.String()
	for _, want := range []string{`<span class="state">SCRIPT</span>`, html.EscapeString(readerHeadline), `/` + readingId + `/synthesize"`, `/` + readingId + `/script"`, `name="expectedVersion" value="1"`} {
		if !strings.Contains(body, want) {
			t.Errorf("SCRIPT reading lacks %q", want)
		}
	}
	if strings.Contains(body, `/`+readingId+`/accept"`) {
		t.Fatal("a reading with no rendering offers acceptance")
	}

	edited := "Merhaba. Bugün Türkiye'de hızlı şarj ağı genişliyor."
	if rec := h.post(asA, reader+"/"+readingId+"/script", url.Values{"expectedVersion": {"1"}, "script": {edited}, "voice": {"default"}, "speedPerMille": {"1100"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("edit script: %d %s", rec.Code, head(rec, 600))
	}
	if rec := h.post(asA, reader+"/"+readingId+"/synthesize", url.Values{"expectedVersion": {"2"}}); rec.Code != http.StatusSeeOther || !strings.HasSuffix(rec.Header().Get("Location"), "ok=reading_synthesize") {
		t.Fatalf("synthesize: %d %q %s", rec.Code, rec.Header().Get("Location"), head(rec, 600))
	}
	model.mu.Lock()
	sent := model.last
	model.mu.Unlock()
	if len(sent) != 4 || sent["text"] != edited || sent["locale"] != "tr" || sent["voice"] != "default" || sent["speed"] != 1.1 {
		t.Fatalf("the model was sent %v", sent)
	}

	audioHash := sk.ContentHashOf([]byte(readerWav)).String()
	body = h.get(asA, page).Body.String()
	for _, want := range []string{
		`<span class="state">PROPOSED</span>`, "Model-generated reading — not reviewed",
		`<audio controls preload="none" src="` + reader + `/` + readingId + `/audio"></audio>`,
		"ema-lightning", "48000 Hz", "2.4 s", audioHash, `name="audioHash" value="` + audioHash + `"`, `/` + readingId + `/reject"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("PROPOSED reading lacks %q", want)
		}
	}
	if strings.Contains(body, `/`+readingId+`/synthesize"`) || strings.Contains(body, `/`+readingId+`/script"`) {
		t.Fatal("a proposal awaiting a decision offers another synthesis or a script edit")
	}

	audio := h.get(asA, reader+"/"+readingId+"/audio")
	if audio.Code != http.StatusOK || audio.Body.String() != readerWav || audio.Header().Get("Content-Type") != "audio/wav" ||
		audio.Header().Get("X-Content-Type-Options") != "nosniff" || audio.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("audio: %d %q %v", audio.Code, audio.Header().Get("Content-Type"), audio.Header())
	}

	// Accepting other bytes than the ones on the page is the route's refusal.
	rec = h.post(asA, reader+"/"+readingId+"/accept", url.Values{"expectedVersion": {"3"}, "audioHash": {sk.ContentHashOf([]byte("x")).String()}})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `class="code">rendering_not_current<`) ||
		!strings.Contains(rec.Body.String(), html.EscapeString(readerRefusalCopy["rendering_not_current"])) {
		t.Fatalf("accepting other bytes: %d %s", rec.Code, head(rec, 800))
	}
	if rec := h.post(asA, reader+"/"+readingId+"/accept", url.Values{"expectedVersion": {"3"}, "audioHash": {audioHash}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("accept: %d %s", rec.Code, head(rec, 600))
	}
	body = h.get(asA, page).Body.String()
	for _, want := range []string{`<span class="state">ACCEPTED</span>`, "<strong>Accepted</strong> by <code>" + h.pair.A.Principal.Subject + "</code>", "An accepted reading is final", `action="` + reader + `/create"`} {
		if !strings.Contains(body, want) {
			t.Errorf("ACCEPTED reading lacks %q", want)
		}
	}
	for _, absent := range []string{`/` + readingId + `/accept"`, `/` + readingId + `/reject"`, `/` + readingId + `/synthesize"`, `/` + readingId + `/script"`, "not reviewed"} {
		if strings.Contains(body, absent) {
			t.Errorf("ACCEPTED reading still shows %q", absent)
		}
	}
}

func TestTheReaderShowsAReaderTheRoutesRefusal(t *testing.T) {
	h := readerHarness(t, &fakeSpeechModel{})
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	id := approvedThroughThePages(t, h, asA)
	readingId := startReading(t, h, asA, id)
	asReader := h.as("op-reader", tenanttest.TenantARaw)

	if rec := h.get(asReader, "/review/"+id+"/reader?reading="+readingId); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), readingId) {
		t.Fatalf("a reader could not see the reading: %d %s", rec.Code, head(rec, 600))
	}
	for action, values := range map[string]url.Values{
		"synthesize": {"expectedVersion": {"1"}},
		"script":     {"expectedVersion": {"1"}, "script": {"Başka."}},
	} {
		rec := h.post(asReader, "/review/"+id+"/reader/"+readingId+"/"+action, values)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `class="code">not_admitted<`) {
			t.Fatalf("a reader's %s: %d %s", action, rec.Code, head(rec, 600))
		}
	}
	if rec := h.post(asReader, "/review/"+id+"/reader/create", url.Values{}); rec.Code != http.StatusForbidden {
		t.Fatalf("a reader started a reading: %d", rec.Code)
	}
	if rec := h.post(asA, "/review/"+id+"/reader/"+readingId+"/nonsense", url.Values{"expectedVersion": {"1"}}); rec.Code != http.StatusNotFound {
		t.Fatalf("an unknown action: %d", rec.Code)
	}
	if rec := h.post(asA, "/review/"+id+"/reader/"+readingId+"/synthesize", url.Values{}); rec.Code != http.StatusBadRequest {
		t.Fatalf("a form that lost its version: %d", rec.Code)
	}
}

func TestTheReaderKeepsTenantAsReadingsFromTenantB(t *testing.T) {
	h := readerHarness(t, &fakeSpeechModel{})
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	id := approvedThroughThePages(t, h, asA)
	readingId := startReading(t, h, asA, id)
	if rec := h.post(asA, "/review/"+id+"/reader/"+readingId+"/synthesize", url.Values{"expectedVersion": {"1"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("synthesize: %d", rec.Code)
	}
	asB := h.as(h.pair.B.Principal.Subject, tenanttest.TenantBRaw)
	for _, path := range []string{"/review/" + id + "/reader", "/review/" + id + "/reader/" + readingId + "/audio"} {
		rec := h.get(asB, path)
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `class="code">article_not_found<`) || strings.Contains(rec.Body.String(), readerWav) {
			t.Fatalf("tenant B at %s: %d %s", path, rec.Code, head(rec, 600))
		}
	}
	if rec := h.post(asB, "/review/"+id+"/reader/"+readingId+"/accept", url.Values{"expectedVersion": {"2"}, "audioHash": {sk.ContentHashOf([]byte(readerWav)).String()}}); rec.Code != http.StatusNotFound {
		t.Fatalf("tenant B accepted tenant A's reading: %d", rec.Code)
	}
	if rec := h.get(nil, "/review/"+id+"/reader"); rec.Code != http.StatusSeeOther {
		t.Fatalf("no operator: %d", rec.Code)
	}
}

func TestTheReaderSaysSoWhenNoSpeechModelIsConnected(t *testing.T) {
	h := readerHarness(t, nil)
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	id := approvedThroughThePages(t, h, asA)
	if body := h.get(asA, "/review/"+id+"/reader").Body.String(); !strings.Contains(body, "No speech model is connected") {
		t.Fatal("the page does not say no speech model is connected")
	}
	readingId := startReading(t, h, asA, id)
	rec := h.post(asA, "/review/"+id+"/reader/"+readingId+"/synthesize", url.Values{"expectedVersion": {"1"}})
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `class="code">speech_unavailable<`) ||
		!strings.Contains(rec.Body.String(), html.EscapeString(readerRefusalCopy["speech_unavailable"])) {
		t.Fatalf("synthesis with no model: %d %s", rec.Code, head(rec, 800))
	}
	if body := h.get(asA, "/review/"+id+"/reader?reading="+readingId).Body.String(); !strings.Contains(body, `<span class="state">SCRIPT</span>`) {
		t.Fatal("a refused synthesis changed the reading")
	}
}

func TestTheReaderMarksAReadingStaleWhenTheArticleMovesOn(t *testing.T) {
	h := readerHarness(t, &fakeSpeechModel{})
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	id := approvedThroughThePages(t, h, asA)
	readingId := startReading(t, h, asA, id)
	if rec := h.post(asA, "/review/"+id+"/withdraw_approval", url.Values{"expectedVersion": {"3"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("withdraw: %d %s", rec.Code, head(rec, 600))
	}
	if rec := h.post(asA, "/review/"+id+"/revise", url.Values{"expectedVersion": {"4"}, "headline": {readerHeadline}, "body": {readerBody + " Güncellendi."}, "locale": {"tr"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("revise: %d %s", rec.Code, head(rec, 600))
	}
	body := h.get(asA, "/review/"+id+"/reader?reading="+readingId).Body.String()
	if !strings.Contains(body, "<strong>Stale.</strong>") || !strings.Contains(body, `<span class="state">stale</span>`) {
		t.Fatalf("the reading is not marked stale: %s", body[:min(3000, len(body))])
	}
	if strings.Contains(body, `action="/review/`+id+`/reader/create"`) || !strings.Contains(body, "this article is <span class=\"state\">DRAFT</span>") {
		t.Fatal("the page offers a reading of a draft")
	}
	rec := h.post(asA, "/review/"+id+"/reader/create", url.Values{})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `class="code">reading_requires_approval<`) {
		t.Fatalf("a reading of a draft through the route: %d %s", rec.Code, head(rec, 600))
	}
}

func TestTheReaderOffersExactlyTheReadingTablesVerbs(t *testing.T) {
	for _, state := range domain.ReadingStates() {
		v := readerVerbsFor(string(state))
		next := map[domain.ReadingState]bool{}
		for _, to := range domain.ReadingTransitionsFrom(state) {
			next[to] = true
		}
		if v.Synthesize != next[domain.ReadingProposed] {
			t.Errorf("%s: synthesize offered %v, table %v", state, v.Synthesize, next[domain.ReadingProposed])
		}
		if v.Decide != (next[domain.ReadingAccepted] && next[domain.ReadingRejected]) {
			t.Errorf("%s: decide offered %v", state, v.Decide)
		}
		if v.Script != (state == domain.ReadingScript || next[domain.ReadingScript]) {
			t.Errorf("%s: script offered %v", state, v.Script)
		}
	}
	if v := readerVerbsFor("NOT_A_STATE"); v.Script || v.Synthesize || v.Decide {
		t.Fatal("an unknown state offered a verb")
	}
}

func TestTheConsoleRefusesASpeechEndpointThatIsNotLoopback(t *testing.T) {
	cfg, err := loadConfig(func(name string) string {
		switch name {
		case "CONSOLE_TENANTS":
			return tenanttest.TenantARaw
		case "CONSOLE_TTS_ENDPOINT":
			return "https://tts.example.com/tts"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ttsEndpoint != "https://tts.example.com/tts" {
		t.Fatalf("ttsEndpoint = %q", cfg.ttsEndpoint)
	}
	t.Setenv("CONSOLE_DATA_DIR", t.TempDir())
	if _, err := wireStages(cfg, sk.SystemClock{}, slog.New(slog.NewTextHandler(io.Discard, nil)), nil); !errors.Is(err, outbound.ErrSpeechEndpointNotLoopback) {
		t.Fatalf("a public speech endpoint: %v", err)
	}
}
