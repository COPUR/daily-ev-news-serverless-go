package application

import (
	"context"
	"errors"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Article readings (ADR-0034): the ports, the commands, the views and the use
// cases for a spoken rendering of an approved article.
//
// The shape repeats the article's deliberately. Every port method takes the
// scope first; every command carries the tenant the transport asserted and the
// version the caller read; the actor is the admitted subject and never a
// field; a model's rendering enters as a proposal and only a named person
// moves the reading past it.

// --- ports ------------------------------------------------------------------------

// ReadingRepository is the authority for article readings. Readings live
// under their article's partition (ADR-0034 decision 9), so a listing is a
// bounded child query and never a scan.
type ReadingRepository interface {
	// Load returns the reading, or an error satisfying errors.Is(err,
	// ErrReadingNotFound) when no such reading of that article exists in this
	// scope. A reading another tenant holds is not found here.
	Load(ctx context.Context, scope sk.DataScope, article domain.ArticleId, id domain.ReadingId) (*domain.ArticleReading, error)
	// Create stores a new reading. It fails with ErrAlreadyExists if the id
	// is taken under this article in this scope.
	Create(ctx context.Context, scope sk.DataScope, fences sk.Epochs, reading *domain.ArticleReading) error
	// Save stores a changed reading only if the stored version still matches
	// expected, failing with ErrVersionConflict otherwise.
	Save(ctx context.Context, scope sk.DataScope, fences sk.Epochs, reading *domain.ArticleReading, expected domain.Version) error
	// ListByArticle returns the article's readings, oldest first. The
	// aggregate bounds how many there can be (domain.MaxReadingsPerArticle),
	// which is why there is no cursor.
	ListByArticle(ctx context.Context, scope sk.DataScope, article domain.ArticleId) ([]*domain.ArticleReading, error)
}

// SynthesisRequest is what leaves the process when a rendering is requested:
// the script, its locale and the settings, and nothing else — no tenant, no
// subject, no article identifier (ADR-0034 decision 6).
type SynthesisRequest struct {
	Script        string
	Locale        string
	Voice         string
	SpeedPerMille uint32
}

// SynthesisResult is what comes back: inert bytes of one declared media type,
// the provider's claims about them, and the model that made them. The
// service hashes the bytes; it never decodes them.
type SynthesisResult struct {
	Audio        []byte
	MediaType    string
	SampleRateHz uint32
	DurationMs   uint64
	Model        string
}

// SpeechSynthesizer is Content's face of the model task gateway (AI-01) for
// the task article.reading.synthesize.v1 (ADR-0034 decision 5). One call, one
// deadline, one result; a voice outside the adapter's closed list is refused
// with an error satisfying errors.Is(err, ErrUnsupportedVoice), and any other
// failure is the adapter's to describe and the service's to report as
// unavailable.
type SpeechSynthesizer interface {
	Synthesize(ctx context.Context, scope sk.DataScope, req SynthesisRequest) (SynthesisResult, error)
}

// AudioObject is a stored rendering's bytes with the media type they are
// served as.
type AudioObject struct {
	MediaType string
	Bytes     []byte
}

// AudioObjectStore keeps a rendering's bytes under the tenant's own scope,
// addressed by the reading and the hash of the bytes (ADR-0034 decision 9).
// A caller never names a storage key.
type AudioObjectStore interface {
	Put(ctx context.Context, scope sk.DataScope, reading domain.ReadingId, hash sk.ContentHash, mediaType string, audio []byte) error
	// Open returns the bytes, re-checked against the hash they were stored
	// under, or an error satisfying errors.Is(err, ErrNoRendering) when
	// nothing is stored there in this scope.
	Open(ctx context.Context, scope sk.DataScope, reading domain.ReadingId, hash sk.ContentHash) (AudioObject, error)
}

// --- commands and views -------------------------------------------------------------

// CreateReadingCommand starts a reading of an approved article. An empty
// Script takes the revision's default; an empty Voice takes the default
// voice; a zero speed takes the default pace.
type CreateReadingCommand struct {
	AssertedTenant string
	ArticleId      string
	Script         string
	Voice          string
	SpeedPerMille  uint32
}

// EditReadingScriptCommand replaces the script and the settings.
type EditReadingScriptCommand struct {
	AssertedTenant  string
	ArticleId       string
	ReadingId       string
	ExpectedVersion uint64
	Script          string
	Voice           string
	SpeedPerMille   uint32
}

// RequestSynthesisCommand asks the model for a rendering of the current
// script and settings.
type RequestSynthesisCommand struct {
	AssertedTenant  string
	ArticleId       string
	ReadingId       string
	ExpectedVersion uint64
}

// AcceptReadingCommand is a person's acceptance of the rendering they heard,
// named by its audio hash.
type AcceptReadingCommand struct {
	AssertedTenant  string
	ArticleId       string
	ReadingId       string
	ExpectedVersion uint64
	AudioHash       string
}

// RejectReadingCommand is a person's refusal, with the reason.
type RejectReadingCommand struct {
	AssertedTenant  string
	ArticleId       string
	ReadingId       string
	ExpectedVersion uint64
	Reason          string
}

// DefaultVoice is the voice a reading takes when none is named. The model this
// package is built against has one voice; the adapter's closed list says
// which names it answers for.
const DefaultVoice = "default"

// ReadingView is the read model of one reading.
type ReadingView struct {
	ReadingId         string
	ArticleId         string
	State             string
	Version           uint64
	SourceRevision    uint64
	SourceContentHash string
	Locale            string
	Script            string
	ScriptHash        string
	ScriptBy          string
	Voice             string
	SpeedPerMille     uint32
	SettingsHash      string
	// Stale reports that the article has moved past the revision this reading
	// reads. It is derived at read time, never stored.
	Stale     bool
	Rendering *RenderingView
	Decision  *ReadingDecisionView
	CreatedAt time.Time
	UpdatedAt time.Time
}

// RenderingView is the model's proposal as a reader sees it: hashes, claims
// and provenance, never bytes.
type RenderingView struct {
	AudioHash     string
	MediaType     string
	ByteCount     uint64
	SampleRateHz  uint32
	DurationMs    uint64
	Model         string
	SynthesizedAt time.Time
}

// ReadingDecisionView is the person's answer.
type ReadingDecisionView struct {
	Actor     string
	DecidedAt time.Time
	Reason    string
}

// --- use cases ----------------------------------------------------------------------

func (s *Service) readingsWired() error {
	if s.readings == nil || s.audio == nil {
		return newError(CodeMisconfigured, "the reading ports are not wired")
	}
	return nil
}

// loadArticle loads the article a reading belongs to under the admitted scope.
func (s *Service) loadArticle(ctx context.Context, scope sk.DataScope, rawId string) (*domain.Article, error) {
	id, err := domain.ParseArticleId(rawId)
	if err != nil {
		return nil, wrapError(CodeInvalidCommand, err, "the command names no valid article id")
	}
	article, err := s.articles.Load(ctx, scope, id)
	if err != nil {
		return nil, err
	}
	if !article.Scope().Equal(scope) {
		return nil, newError(CodeNotFound, "the loaded article does not belong to the admitted scope")
	}
	return article, nil
}

// loadReading loads a reading of an article under the admitted scope.
func (s *Service) loadReading(ctx context.Context, scope sk.DataScope, article *domain.Article, rawId string) (*domain.ArticleReading, error) {
	id, err := domain.ParseReadingId(rawId)
	if err != nil {
		return nil, wrapError(CodeInvalidCommand, err, "the command names no valid reading id")
	}
	reading, err := s.readings.Load(ctx, scope, article.Id(), id)
	if err != nil {
		return nil, err
	}
	// Defence in depth, as for articles: an adapter that returned another
	// tenant's or another article's reading is a bug turned into a refusal.
	if !reading.Scope().Equal(scope) || reading.ArticleId() != article.Id() {
		return nil, newError(CodeReadingNotFound, "the loaded reading does not belong to the admitted scope and article")
	}
	return reading, nil
}

func settingsFrom(voice string, speed uint32) (domain.SynthesisSettings, error) {
	if voice == "" {
		voice = DefaultVoice
	}
	return domain.NewSynthesisSettings(voice, speed)
}

func (s *Service) readingView(reading *domain.ArticleReading, article *domain.Article) ReadingView {
	current := article.CurrentRevision()
	view := ReadingView{
		ReadingId:         reading.Id().String(),
		ArticleId:         reading.ArticleId().String(),
		State:             reading.State().String(),
		Version:           reading.Version().Uint(),
		SourceRevision:    reading.SourceRevision().Uint(),
		SourceContentHash: reading.SourceContentHash().String(),
		Locale:            reading.Locale().String(),
		Script:            reading.Script().Text(),
		ScriptHash:        reading.Script().Hash().String(),
		ScriptBy:          reading.ScriptBy().String(),
		Voice:             reading.Settings().Voice(),
		SpeedPerMille:     reading.Settings().SpeedPerMille(),
		SettingsHash:      reading.Settings().Hash().String(),
		Stale:             reading.IsStaleFor(current.Number(), current.ContentHash()),
		CreatedAt:         reading.CreatedAt(),
		UpdatedAt:         reading.UpdatedAt(),
	}
	if rendering, ok := reading.Rendering(); ok {
		view.Rendering = &RenderingView{
			AudioHash: rendering.AudioHash().String(), MediaType: rendering.MediaType(), ByteCount: rendering.ByteCount(),
			SampleRateHz: rendering.SampleRateHz(), DurationMs: rendering.DurationMs(), Model: rendering.Model(),
			SynthesizedAt: rendering.SynthesizedAt(),
		}
	}
	if decision, ok := reading.Decision(); ok {
		view.Decision = &ReadingDecisionView{Actor: decision.Actor().String(), DecidedAt: decision.DecidedAt(), Reason: decision.Reason()}
	}
	return view
}

// CreateReading starts a reading of an approved or published article. The
// script is a person's text, so a service principal is refused here as it is
// on every editorial decision; a model does not open a reading of its own.
func (s *Service) CreateReading(ctx context.Context, tctx sk.TenantContext, cmd CreateReadingCommand) (ReadingView, error) {
	if err := s.readingsWired(); err != nil {
		return ReadingView{}, err
	}
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantEditorial)
	if err != nil {
		return ReadingView{}, err
	}
	actor, err := person(tctx)
	if err != nil {
		return ReadingView{}, err
	}
	article, err := s.loadArticle(ctx, scope, cmd.ArticleId)
	if err != nil {
		return ReadingView{}, err
	}
	settings, err := settingsFrom(cmd.Voice, cmd.SpeedPerMille)
	if err != nil {
		return ReadingView{}, err
	}
	var script domain.Script
	if cmd.Script == "" {
		script, err = domain.DefaultScript(article.CurrentRevision())
	} else {
		script, err = domain.ParseScript(cmd.Script)
	}
	if err != nil {
		return ReadingView{}, err
	}
	existing, err := s.readings.ListByArticle(ctx, scope, article.Id())
	if err != nil {
		return ReadingView{}, err
	}
	if len(existing) >= domain.MaxReadingsPerArticle {
		return ReadingView{}, newError(CodeReadingLimit, "the article holds %d readings, the maximum", len(existing))
	}
	id, err := domain.ParseReadingId("ard_" + s.ids.NewId())
	if err != nil {
		return ReadingView{}, wrapError(CodeMisconfigured, err, "the id generator produced an identifier outside the grammar")
	}
	reading, err := domain.NewArticleReading(scope, id, article, script, settings, actor, s.clock.Now())
	if err != nil {
		return ReadingView{}, err
	}
	if err := s.readings.Create(ctx, scope, tctx.Epochs(), reading); err != nil {
		return ReadingView{}, err
	}
	return s.readingView(reading, article), nil
}

// mutateReading is the shared shape of every reading mutation: admitted
// scope with the editorial grant, both aggregates loaded under it, the version
// the caller read checked, the change applied, the reading saved against that
// version.
func (s *Service) mutateReading(
	ctx context.Context, tctx sk.TenantContext, asserted, rawArticle, rawReading string, expected uint64,
	apply func(reading *domain.ArticleReading, article *domain.Article, scope sk.DataScope) error,
) (ReadingView, error) {
	if err := s.readingsWired(); err != nil {
		return ReadingView{}, err
	}
	scope, err := s.scopeFor(tctx, asserted, GrantEditorial)
	if err != nil {
		return ReadingView{}, err
	}
	article, err := s.loadArticle(ctx, scope, rawArticle)
	if err != nil {
		return ReadingView{}, err
	}
	reading, err := s.loadReading(ctx, scope, article, rawReading)
	if err != nil {
		return ReadingView{}, err
	}
	if reading.Version().Uint() != expected {
		return ReadingView{}, newError(CodeVersionConflict,
			"expected version %d, the reading is at version %d", expected, reading.Version().Uint())
	}
	if err := apply(reading, article, scope); err != nil {
		return ReadingView{}, err
	}
	if err := s.readings.Save(ctx, scope, tctx.Epochs(), reading, domain.Version(expected)); err != nil {
		return ReadingView{}, err
	}
	return s.readingView(reading, article), nil
}

// EditReadingScript replaces the script and the settings.
func (s *Service) EditReadingScript(ctx context.Context, tctx sk.TenantContext, cmd EditReadingScriptCommand) (ReadingView, error) {
	return s.mutateReading(ctx, tctx, cmd.AssertedTenant, cmd.ArticleId, cmd.ReadingId, cmd.ExpectedVersion,
		func(reading *domain.ArticleReading, _ *domain.Article, _ sk.DataScope) error {
			actor, err := person(tctx)
			if err != nil {
				return err
			}
			script, err := domain.ParseScript(cmd.Script)
			if err != nil {
				return err
			}
			settings, err := settingsFrom(cmd.Voice, cmd.SpeedPerMille)
			if err != nil {
				return err
			}
			return reading.EditScript(script, settings, actor, reading.Version(), s.clock.Now())
		})
}

// RequestSynthesis asks the synthesizer for a rendering of the current script
// and settings and records it as the model's proposal (ADR-0034 decisions 4
// to 8). One call, one deadline; a failure answers unavailable and leaves the
// reading as it was. The bytes are hashed on receipt and stored under the
// tenant's scope before the proposal is recorded, so a proposal never points
// at bytes that are not there.
func (s *Service) RequestSynthesis(ctx context.Context, tctx sk.TenantContext, cmd RequestSynthesisCommand) (ReadingView, error) {
	return s.mutateReading(ctx, tctx, cmd.AssertedTenant, cmd.ArticleId, cmd.ReadingId, cmd.ExpectedVersion,
		func(reading *domain.ArticleReading, _ *domain.Article, scope sk.DataScope) error {
			// The table is consulted before the model is called, so a reading
			// that cannot take a proposal costs no synthesis.
			if err := domain.CheckReadingTransition(reading.State(), domain.ReadingProposed); err != nil {
				return err
			}
			if s.speech == nil {
				return newError(CodeSpeechUnavailable, "no speech synthesizer is configured in this process")
			}
			result, err := s.speech.Synthesize(ctx, scope, SynthesisRequest{
				Script: reading.Script().Text(), Locale: reading.Locale().String(),
				Voice: reading.Settings().Voice(), SpeedPerMille: reading.Settings().SpeedPerMille(),
			})
			if err != nil {
				if errors.Is(err, ErrUnsupportedVoice) {
					return err
				}
				return wrapError(CodeSpeechUnavailable, err, "the speech synthesizer could not render the script")
			}
			if len(result.Audio) == 0 || len(result.Audio) > domain.MaxAudioBytes {
				return newError(CodeSpeechUnavailable, "the synthesizer answered with %d bytes, outside what a rendering may hold", len(result.Audio))
			}
			now := s.clock.Now()
			hash := sk.ContentHashOf(result.Audio)
			rendering, err := domain.NewRendering(hash, result.MediaType, uint64(len(result.Audio)), result.SampleRateHz, result.DurationMs,
				result.Model, reading.Script(), reading.Settings(), now)
			if err != nil {
				// The adapter answered outside the contract; that is not the
				// caller's mistake and is reported as the synthesizer's.
				return wrapError(CodeSpeechUnavailable, err, "the synthesizer answered outside the rendering contract")
			}
			if err := s.audio.Put(ctx, scope, reading.Id(), hash, rendering.MediaType(), result.Audio); err != nil {
				return wrapError(CodeAudioUnavailable, err, "the rendering could not be stored")
			}
			return reading.Propose(rendering, reading.Version(), now)
		})
}

// AcceptReading is a named person's acceptance of the rendering they heard.
func (s *Service) AcceptReading(ctx context.Context, tctx sk.TenantContext, cmd AcceptReadingCommand) (ReadingView, error) {
	return s.mutateReading(ctx, tctx, cmd.AssertedTenant, cmd.ArticleId, cmd.ReadingId, cmd.ExpectedVersion,
		func(reading *domain.ArticleReading, _ *domain.Article, _ sk.DataScope) error {
			actor, err := person(tctx)
			if err != nil {
				return err
			}
			hash, err := sk.ParseContentHash(cmd.AudioHash)
			if err != nil {
				return wrapError(CodeInvalidCommand, err, "the acceptance names no valid audio hash")
			}
			return reading.Accept(actor, hash, reading.Version(), s.clock.Now())
		})
}

// RejectReading is a named person's refusal of the rendering, with the reason.
func (s *Service) RejectReading(ctx context.Context, tctx sk.TenantContext, cmd RejectReadingCommand) (ReadingView, error) {
	return s.mutateReading(ctx, tctx, cmd.AssertedTenant, cmd.ArticleId, cmd.ReadingId, cmd.ExpectedVersion,
		func(reading *domain.ArticleReading, _ *domain.Article, _ sk.DataScope) error {
			actor, err := person(tctx)
			if err != nil {
				return err
			}
			return reading.Reject(actor, cmd.Reason, reading.Version(), s.clock.Now())
		})
}

// GetReading reads one reading of an article.
func (s *Service) GetReading(ctx context.Context, tctx sk.TenantContext, assertedTenant, rawArticle, rawReading string) (ReadingView, error) {
	if err := s.readingsWired(); err != nil {
		return ReadingView{}, err
	}
	scope, err := s.scopeFor(tctx, assertedTenant, GrantRead)
	if err != nil {
		return ReadingView{}, err
	}
	article, err := s.loadArticle(ctx, scope, rawArticle)
	if err != nil {
		return ReadingView{}, err
	}
	reading, err := s.loadReading(ctx, scope, article, rawReading)
	if err != nil {
		return ReadingView{}, err
	}
	return s.readingView(reading, article), nil
}

// ListReadings lists an article's readings, oldest first. The list is bounded
// by the aggregate, so there is no cursor.
func (s *Service) ListReadings(ctx context.Context, tctx sk.TenantContext, assertedTenant, rawArticle string) ([]ReadingView, error) {
	if err := s.readingsWired(); err != nil {
		return nil, err
	}
	scope, err := s.scopeFor(tctx, assertedTenant, GrantRead)
	if err != nil {
		return nil, err
	}
	article, err := s.loadArticle(ctx, scope, rawArticle)
	if err != nil {
		return nil, err
	}
	readings, err := s.readings.ListByArticle(ctx, scope, article.Id())
	if err != nil {
		return nil, err
	}
	out := make([]ReadingView, 0, len(readings))
	for _, reading := range readings {
		if !reading.Scope().Equal(scope) || reading.ArticleId() != article.Id() {
			return nil, newError(CodeReadingNotFound, "a listed reading does not belong to the admitted scope and article")
		}
		out = append(out, s.readingView(reading, article))
	}
	return out, nil
}

// OpenReadingAudio returns a rendering's bytes for the tenant's own
// authenticated route: the exact bytes the hash names, re-checked by the
// store, with the media type they are declared as (ADR-0034 decision 6).
func (s *Service) OpenReadingAudio(ctx context.Context, tctx sk.TenantContext, assertedTenant, rawArticle, rawReading string) (AudioObject, error) {
	if err := s.readingsWired(); err != nil {
		return AudioObject{}, err
	}
	scope, err := s.scopeFor(tctx, assertedTenant, GrantRead)
	if err != nil {
		return AudioObject{}, err
	}
	article, err := s.loadArticle(ctx, scope, rawArticle)
	if err != nil {
		return AudioObject{}, err
	}
	reading, err := s.loadReading(ctx, scope, article, rawReading)
	if err != nil {
		return AudioObject{}, err
	}
	rendering, ok := reading.Rendering()
	if !ok {
		return AudioObject{}, newError(CodeNoRendering, "the reading holds no rendering")
	}
	audio, err := s.audio.Open(ctx, scope, reading.Id(), rendering.AudioHash())
	if err != nil {
		if errors.Is(err, ErrNoRendering) {
			return AudioObject{}, err
		}
		return AudioObject{}, wrapError(CodeAudioUnavailable, err, "the rendering's bytes could not be read")
	}
	if !sk.ContentHashOf(audio.Bytes).Equal(rendering.AudioHash()) {
		return AudioObject{}, newError(CodeAudioUnavailable, "the stored bytes do not hash to the rendering they are kept for")
	}
	return audio, nil
}
