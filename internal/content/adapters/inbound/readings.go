package inbound

import (
	"net/http"
	"strconv"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
)

// Article readings (ADR-0034 decision 10), under the articles family. The
// tenant in the path is an assertion checked against the admitted context, as
// everywhere else; no body names its actor.
//
// The audio route serves bytes and is harness-only: FN-API-16 serves no bytes,
// and the target reads a rendering through the object-read family of
// ADR-0017. It is here so the local console's player has something to play.
func (h *Handler) mountReadings(mux *http.ServeMux, base string) {
	readings := base + "/{articleId}/readings"
	mux.HandleFunc("POST "+readings, h.createReading)
	mux.HandleFunc("GET "+readings, h.listReadings)
	mux.HandleFunc("GET "+readings+"/{readingId}", h.getReading)
	mux.HandleFunc("POST "+readings+"/{readingId}/script", h.editReadingScript)
	mux.HandleFunc("POST "+readings+"/{readingId}/synthesis", h.requestSynthesis)
	mux.HandleFunc("POST "+readings+"/{readingId}/acceptance", h.acceptReading)
	mux.HandleFunc("POST "+readings+"/{readingId}/rejection", h.rejectReading)
	mux.HandleFunc("GET "+readings+"/{readingId}/audio", h.readingAudio)
}

// --- request bodies ---------------------------------------------------------------

type createReadingRequest struct {
	Script        string `json:"script"`
	Voice         string `json:"voice"`
	SpeedPerMille uint32 `json:"speedPerMille"`
}

type editReadingScriptRequest struct {
	ExpectedVersion uint64 `json:"expectedVersion"`
	Script          string `json:"script"`
	Voice           string `json:"voice"`
	SpeedPerMille   uint32 `json:"speedPerMille"`
}

type readingVersionRequest struct {
	ExpectedVersion uint64 `json:"expectedVersion"`
}

type acceptReadingRequest struct {
	ExpectedVersion uint64 `json:"expectedVersion"`
	AudioHash       string `json:"audioHash"`
}

type rejectReadingRequest struct {
	ExpectedVersion uint64 `json:"expectedVersion"`
	Reason          string `json:"reason"`
}

// --- responses ----------------------------------------------------------------------

type renderingResponse struct {
	AudioHash     string    `json:"audioHash"`
	MediaType     string    `json:"mediaType"`
	ByteCount     uint64    `json:"byteCount"`
	SampleRateHz  uint32    `json:"sampleRateHz,omitempty"`
	DurationMs    uint64    `json:"durationMs,omitempty"`
	Model         string    `json:"model"`
	SynthesizedAt time.Time `json:"synthesizedAt"`
}

type readingDecisionResponse struct {
	Actor     string    `json:"actor"`
	DecidedAt time.Time `json:"decidedAt"`
	Reason    string    `json:"reason,omitempty"`
}

type readingResponse struct {
	ReadingId         string                   `json:"readingId"`
	ArticleId         string                   `json:"articleId"`
	State             string                   `json:"state"`
	Version           uint64                   `json:"version"`
	SourceRevision    uint64                   `json:"sourceRevision"`
	SourceContentHash string                   `json:"sourceContentHash"`
	Locale            string                   `json:"locale"`
	Script            string                   `json:"script"`
	ScriptHash        string                   `json:"scriptHash"`
	ScriptBy          string                   `json:"scriptBy"`
	Voice             string                   `json:"voice"`
	SpeedPerMille     uint32                   `json:"speedPerMille"`
	SettingsHash      string                   `json:"settingsHash"`
	Stale             bool                     `json:"stale"`
	Rendering         *renderingResponse       `json:"rendering,omitempty"`
	Decision          *readingDecisionResponse `json:"decision,omitempty"`
	CreatedAt         time.Time                `json:"createdAt"`
	UpdatedAt         time.Time                `json:"updatedAt"`
}

type readingListResponse struct {
	Items []readingResponse `json:"items"`
}

func toReadingResponse(view application.ReadingView) readingResponse {
	out := readingResponse{
		ReadingId: view.ReadingId, ArticleId: view.ArticleId, State: view.State, Version: view.Version,
		SourceRevision: view.SourceRevision, SourceContentHash: view.SourceContentHash, Locale: view.Locale,
		Script: view.Script, ScriptHash: view.ScriptHash, ScriptBy: view.ScriptBy,
		Voice: view.Voice, SpeedPerMille: view.SpeedPerMille, SettingsHash: view.SettingsHash, Stale: view.Stale,
		CreatedAt: view.CreatedAt, UpdatedAt: view.UpdatedAt,
	}
	if view.Rendering != nil {
		out.Rendering = &renderingResponse{
			AudioHash: view.Rendering.AudioHash, MediaType: view.Rendering.MediaType, ByteCount: view.Rendering.ByteCount,
			SampleRateHz: view.Rendering.SampleRateHz, DurationMs: view.Rendering.DurationMs, Model: view.Rendering.Model,
			SynthesizedAt: view.Rendering.SynthesizedAt,
		}
	}
	if view.Decision != nil {
		out.Decision = &readingDecisionResponse{Actor: view.Decision.Actor, DecidedAt: view.Decision.DecidedAt, Reason: view.Decision.Reason}
	}
	return out
}

func (h *Handler) respondReading(w http.ResponseWriter, r *http.Request, status int, view application.ReadingView, err error) {
	if err != nil {
		h.respond(w, r, status, nil, err)
		return
	}
	h.write(w, r, status, toReadingResponse(view))
}

// --- handlers -----------------------------------------------------------------------

func (h *Handler) createReading(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body createReadingRequest
	if !h.decode(w, r, &body) {
		return
	}
	view, err := h.svc.CreateReading(r.Context(), tctx, application.CreateReadingCommand{
		AssertedTenant: asserted, ArticleId: r.PathValue("articleId"),
		Script: body.Script, Voice: body.Voice, SpeedPerMille: body.SpeedPerMille,
	})
	h.respondReading(w, r, http.StatusCreated, view, err)
}

func (h *Handler) listReadings(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	views, err := h.svc.ListReadings(r.Context(), tctx, asserted, r.PathValue("articleId"))
	if err != nil {
		h.respond(w, r, http.StatusOK, nil, err)
		return
	}
	out := readingListResponse{Items: make([]readingResponse, 0, len(views))}
	for _, view := range views {
		out.Items = append(out.Items, toReadingResponse(view))
	}
	h.write(w, r, http.StatusOK, out)
}

func (h *Handler) getReading(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	view, err := h.svc.GetReading(r.Context(), tctx, asserted, r.PathValue("articleId"), r.PathValue("readingId"))
	h.respondReading(w, r, http.StatusOK, view, err)
}

func (h *Handler) editReadingScript(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body editReadingScriptRequest
	if !h.decode(w, r, &body) {
		return
	}
	view, err := h.svc.EditReadingScript(r.Context(), tctx, application.EditReadingScriptCommand{
		AssertedTenant: asserted, ArticleId: r.PathValue("articleId"), ReadingId: r.PathValue("readingId"),
		ExpectedVersion: body.ExpectedVersion, Script: body.Script, Voice: body.Voice, SpeedPerMille: body.SpeedPerMille,
	})
	h.respondReading(w, r, http.StatusOK, view, err)
}

func (h *Handler) requestSynthesis(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body readingVersionRequest
	if !h.decode(w, r, &body) {
		return
	}
	view, err := h.svc.RequestSynthesis(r.Context(), tctx, application.RequestSynthesisCommand{
		AssertedTenant: asserted, ArticleId: r.PathValue("articleId"), ReadingId: r.PathValue("readingId"),
		ExpectedVersion: body.ExpectedVersion,
	})
	h.respondReading(w, r, http.StatusOK, view, err)
}

func (h *Handler) acceptReading(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body acceptReadingRequest
	if !h.decode(w, r, &body) {
		return
	}
	view, err := h.svc.AcceptReading(r.Context(), tctx, application.AcceptReadingCommand{
		AssertedTenant: asserted, ArticleId: r.PathValue("articleId"), ReadingId: r.PathValue("readingId"),
		ExpectedVersion: body.ExpectedVersion, AudioHash: body.AudioHash,
	})
	h.respondReading(w, r, http.StatusOK, view, err)
}

func (h *Handler) rejectReading(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body rejectReadingRequest
	if !h.decode(w, r, &body) {
		return
	}
	view, err := h.svc.RejectReading(r.Context(), tctx, application.RejectReadingCommand{
		AssertedTenant: asserted, ArticleId: r.PathValue("articleId"), ReadingId: r.PathValue("readingId"),
		ExpectedVersion: body.ExpectedVersion, Reason: body.Reason,
	})
	h.respondReading(w, r, http.StatusOK, view, err)
}

// readingAudio serves a rendering's bytes to the tenant's own client: the exact
// bytes the hash names, with a fixed media type, never sniffed, never cached
// (ADR-0034 decision 6). It is harness-only; see mountReadings.
func (h *Handler) readingAudio(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	audio, err := h.svc.OpenReadingAudio(r.Context(), tctx, asserted, r.PathValue("articleId"), r.PathValue("readingId"))
	if err != nil {
		h.respond(w, r, http.StatusOK, nil, err)
		return
	}
	w.Header().Set("Content-Type", audio.MediaType)
	w.Header().Set("Content-Length", strconv.Itoa(len(audio.Bytes)))
	w.Header().Set("Content-Disposition", `inline; filename="reading.wav"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(audio.Bytes)
}
