package outbound

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// LocalSpeechSynthesizer is the one implementation of the SpeechSynthesizer
// port (ADR-0034 decision 5): a loopback HTTP client to a speech model the
// developer runs on their own machine, in the development-only class of AI-05
// and ADR-0029.
//
// It is bounded the way the admission client is (admission.go): one endpoint,
// a bounded deadline, a bounded response, no redirects. It is narrower in one
// way the admission client is not — the host must be loopback, so this adapter
// cannot be pointed at anything but the developer's machine — and it goes
// through no proxy for the same reason. No deployable reads its endpoint
// variable, which is how it stays absent from a deployed configuration.
//
// The request carries the script, its locale and the settings and nothing
// else (decision 6); the response is bytes of one declared media type with the
// provider's claims in headers, which are recorded as claims. The bytes are
// never decoded here. After PauseAfterConsecutiveFailures failures the adapter
// pauses itself for PauseDuration (decision 8), answering unavailable without
// a call, and resumes on the first success afterwards.
//
// The wire contract (docs/LOCAL_DEVELOPMENT.md): POST <endpoint> with a JSON
// body {"text","locale","voice","speed"}; 200 with Content-Type audio/wav and
// the optional headers X-Sample-Rate (Hz), X-Duration-Ms and X-Model.

// Bounds fixed by ADR-0034 decision 11 before any measurement (P-04).
const (
	// DefaultSynthesisTimeout is one call's deadline.
	DefaultSynthesisTimeout = 180 * time.Second
	// PauseAfterConsecutiveFailures is how many failures in a row pause the
	// adapter.
	PauseAfterConsecutiveFailures = 3
	// PauseDuration is how long it stays paused.
	PauseDuration = 30 * time.Second
	// DefaultSpeechModel is the model name recorded when the wrapper names
	// none.
	DefaultSpeechModel = "ema-lightning"
	// DefaultVoice is the one voice the model this is built against has.
	DefaultVoice = application.DefaultVoice
)

// SpeechError is a typed failure of the synthesizer, logged by its code.
type SpeechError struct {
	Code   string
	detail string
	cause  error
}

func (e *SpeechError) Error() string {
	if e.cause == nil {
		return e.Code + ": " + e.detail
	}
	return e.Code + ": " + e.detail + ": " + e.cause.Error()
}

// Is matches another SpeechError by code.
func (e *SpeechError) Is(target error) bool {
	other, ok := target.(*SpeechError)
	return ok && other.Code == e.Code
}

func (e *SpeechError) Unwrap() error { return e.cause }

// The synthesizer's failures.
var (
	ErrSpeechEndpointNotLoopback = &SpeechError{Code: "speech_endpoint_not_loopback", detail: "the speech endpoint must be a loopback address"}
	ErrSpeechEndpointInvalid     = &SpeechError{Code: "speech_endpoint_invalid", detail: "the speech endpoint is not an http or https URL with a host"}
	ErrSpeechPaused              = &SpeechError{Code: "speech_paused", detail: "the synthesizer is paused after repeated failures"}
	ErrSpeechResponseTooLarge    = &SpeechError{Code: "speech_response_too_large", detail: "the synthesizer answered with more bytes than a rendering may hold"}
	ErrSpeechStatus              = &SpeechError{Code: "speech_status", detail: "the synthesizer answered with a status other than 200"}
	ErrSpeechTransport           = &SpeechError{Code: "speech_transport", detail: "the synthesizer could not be reached"}
	ErrSpeechContract            = &SpeechError{Code: "speech_contract", detail: "the synthesizer answered outside the rendering contract"}
	ErrSpeechUnsupportedVoice    = &SpeechError{Code: "speech_unsupported_voice", detail: "the voice is not one this synthesizer answers for", cause: application.ErrUnsupportedVoice}
)

// LocalSpeechOptions configure the adapter. Zero values take the defaults.
type LocalSpeechOptions struct {
	Timeout  time.Duration
	Voices   []string
	Model    string
	MaxBytes int64
	Clock    sk.Clock
}

// LocalSpeechSynthesizer is the adapter.
type LocalSpeechSynthesizer struct {
	endpoint *url.URL
	client   *http.Client
	voices   map[string]struct{}
	model    string
	maxBytes int64
	clock    sk.Clock

	mu          sync.Mutex
	failures    int
	pausedUntil time.Time
}

var _ application.SpeechSynthesizer = (*LocalSpeechSynthesizer)(nil)

// NewLocalSpeechSynthesizer builds the adapter, refusing any endpoint that is
// not loopback.
func NewLocalSpeechSynthesizer(endpoint string, opts LocalSpeechOptions) (*LocalSpeechSynthesizer, error) {
	u, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, ErrSpeechEndpointInvalid
	}
	if !isLoopbackHost(u.Hostname()) {
		return nil, ErrSpeechEndpointNotLoopback
	}
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultSynthesisTimeout
	}
	if opts.MaxBytes <= 0 {
		opts.MaxBytes = domain.MaxAudioBytes
	}
	if opts.Model == "" {
		opts.Model = DefaultSpeechModel
	}
	if opts.Clock == nil {
		opts.Clock = sk.SystemClock{}
	}
	voices := map[string]struct{}{}
	for _, voice := range opts.Voices {
		if trimmed := strings.TrimSpace(voice); trimmed != "" {
			voices[trimmed] = struct{}{}
		}
	}
	if len(voices) == 0 {
		voices[DefaultVoice] = struct{}{}
	}
	return &LocalSpeechSynthesizer{
		endpoint: u,
		client: &http.Client{
			Timeout: opts.Timeout,
			// Loopback never goes through a proxy; a proxy would be a second
			// host this adapter does not name.
			Transport: &http.Transport{Proxy: nil},
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return errors.New("the speech client does not follow redirects")
			},
		},
		voices: voices, model: opts.Model, maxBytes: opts.MaxBytes, clock: opts.Clock,
	}, nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Voices lists the closed voice list, sorted, for a page or a startup log.
func (s *LocalSpeechSynthesizer) Voices() []string {
	out := make([]string, 0, len(s.voices))
	for voice := range s.voices {
		out = append(out, voice)
	}
	sort.Strings(out)
	return out
}

// Model is the model name recorded on a rendering when the wrapper names none.
func (s *LocalSpeechSynthesizer) Model() string { return s.model }

// Paused reports whether the adapter is pausing after repeated failures, and
// until when.
func (s *LocalSpeechSynthesizer) Paused() (bool, time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock.Now()
	return now.Before(s.pausedUntil), s.pausedUntil
}

type speechRequestBody struct {
	Text   string  `json:"text"`
	Locale string  `json:"locale"`
	Voice  string  `json:"voice"`
	Speed  float64 `json:"speed"`
}

// Synthesize makes one bounded call.
func (s *LocalSpeechSynthesizer) Synthesize(ctx context.Context, scope sk.DataScope, req application.SynthesisRequest) (application.SynthesisResult, error) {
	if scope.Validate() != nil {
		return application.SynthesisResult{}, ErrUnscoped
	}
	if _, ok := s.voices[req.Voice]; !ok {
		return application.SynthesisResult{}, ErrSpeechUnsupportedVoice
	}
	if paused, _ := s.Paused(); paused {
		return application.SynthesisResult{}, ErrSpeechPaused
	}
	speed := req.SpeedPerMille
	if speed == 0 {
		speed = domain.DefaultSpeedPerMille
	}
	encoded, err := json.Marshal(speechRequestBody{Text: req.Script, Locale: req.Locale, Voice: req.Voice, Speed: float64(speed) / 1000})
	if err != nil {
		return application.SynthesisResult{}, &SpeechError{Code: ErrSpeechContract.Code, detail: "the request could not be encoded", cause: err}
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint.String(), bytes.NewReader(encoded))
	if err != nil {
		return application.SynthesisResult{}, &SpeechError{Code: ErrSpeechTransport.Code, detail: ErrSpeechTransport.detail, cause: err}
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "audio/wav")

	resp, err := s.client.Do(httpReq)
	if err != nil {
		return application.SynthesisResult{}, s.failed(&SpeechError{Code: ErrSpeechTransport.Code, detail: ErrSpeechTransport.detail, cause: err})
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// The body is not read: an error body is the wrapper's text, not
		// something to carry into a log.
		return application.SynthesisResult{}, s.failed(&SpeechError{Code: ErrSpeechStatus.Code, detail: "the synthesizer answered " + strconv.Itoa(resp.StatusCode)})
	}
	mediaType, err := domain.ParseAudioMediaType(resp.Header.Get("Content-Type"))
	if err != nil {
		return application.SynthesisResult{}, s.failed(&SpeechError{Code: ErrSpeechContract.Code, detail: "the synthesizer answered with a media type outside the closed list", cause: err})
	}
	audio, err := io.ReadAll(io.LimitReader(resp.Body, s.maxBytes+1))
	if err != nil {
		return application.SynthesisResult{}, s.failed(&SpeechError{Code: ErrSpeechTransport.Code, detail: "the synthesizer's answer could not be read", cause: err})
	}
	if int64(len(audio)) > s.maxBytes {
		return application.SynthesisResult{}, s.failed(ErrSpeechResponseTooLarge)
	}
	if len(audio) == 0 {
		return application.SynthesisResult{}, s.failed(&SpeechError{Code: ErrSpeechContract.Code, detail: "the synthesizer answered with no bytes"})
	}
	result := application.SynthesisResult{Audio: audio, MediaType: mediaType, Model: s.model}
	if rate, err := strconv.ParseUint(strings.TrimSpace(resp.Header.Get("X-Sample-Rate")), 10, 32); err == nil {
		result.SampleRateHz = uint32(rate)
	}
	if duration, err := strconv.ParseUint(strings.TrimSpace(resp.Header.Get("X-Duration-Ms")), 10, 64); err == nil {
		result.DurationMs = duration
	}
	if model := strings.TrimSpace(resp.Header.Get("X-Model")); model != "" && len(model) <= domain.MaxModelNameBytes {
		result.Model = model
	}
	s.succeeded()
	return result, nil
}

// failed counts a failure and pauses the adapter at the bound.
func (s *LocalSpeechSynthesizer) failed(err error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failures++
	if s.failures >= PauseAfterConsecutiveFailures {
		s.pausedUntil = s.clock.Now().Add(PauseDuration)
		s.failures = 0
	}
	return err
}

func (s *LocalSpeechSynthesizer) succeeded() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failures = 0
	s.pausedUntil = time.Time{}
}
