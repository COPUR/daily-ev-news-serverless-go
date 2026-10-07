package outbound_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The loopback speech adapter (ADR-0034 decisions 5, 6 and 8). httptest
// servers listen on 127.0.0.1, which is exactly the one kind of host the
// adapter accepts, so these tests reach a real HTTP server without relaxing
// anything.

const wavBody = "RIFF\x24\x00\x00\x00WAVEfmt test pcm"

func speechRequest() application.SynthesisRequest {
	return application.SynthesisRequest{Script: "Merhaba, bugün hızlı şarj haberleri var.", Locale: "tr", Voice: "default", SpeedPerMille: 1100}
}

func TestTheLocalSynthesizerIsLoopbackOnly(t *testing.T) {
	for _, endpoint := range []string{"https://example.com/tts", "http://10.0.0.5:8765/tts", "http://192.168.1.10:8765", "ftp://127.0.0.1/tts", "not a url", "http:///tts", ""} {
		if _, err := outbound.NewLocalSpeechSynthesizer(endpoint, outbound.LocalSpeechOptions{}); err == nil {
			t.Errorf("endpoint %q was accepted", endpoint)
		}
	}
	if _, err := outbound.NewLocalSpeechSynthesizer("https://example.com/tts", outbound.LocalSpeechOptions{}); !errors.Is(err, outbound.ErrSpeechEndpointNotLoopback) {
		t.Errorf("a public host: %v", err)
	}
	for _, endpoint := range []string{"http://127.0.0.1:8765/tts", "http://localhost:8765", "http://[::1]:8765/"} {
		s, err := outbound.NewLocalSpeechSynthesizer(endpoint, outbound.LocalSpeechOptions{})
		if err != nil {
			t.Errorf("loopback endpoint %q refused: %v", endpoint, err)
			continue
		}
		if voices := s.Voices(); len(voices) != 1 || voices[0] != outbound.DefaultVoice || s.Model() != outbound.DefaultSpeechModel {
			t.Errorf("defaults = %v %q", voices, s.Model())
		}
	}
}

func TestTheLocalSynthesizerSpeaksTheWireContract(t *testing.T) {
	var got map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/tts" || r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		w.Header().Set("X-Sample-Rate", "48000")
		w.Header().Set("X-Duration-Ms", "2400")
		w.Header().Set("X-Model", "ema-lightning-1.0.1")
		_, _ = w.Write([]byte(wavBody))
	}))
	defer server.Close()
	s, err := outbound.NewLocalSpeechSynthesizer(server.URL+"/tts", outbound.LocalSpeechOptions{})
	if err != nil {
		t.Fatal(err)
	}
	p := tenanttest.Paired(t)
	result, err := s.Synthesize(context.Background(), p.A.Scope, speechRequest())
	if err != nil {
		t.Fatalf("Synthesize: %v", err)
	}
	if string(result.Audio) != wavBody || result.MediaType != "audio/wav" || result.SampleRateHz != 48000 || result.DurationMs != 2400 || result.Model != "ema-lightning-1.0.1" {
		t.Fatalf("result = %q %+v", result.Audio, result)
	}
	// Exactly the script, its locale and the settings left the process: no
	// tenant, no subject, no article.
	if len(got) != 4 || got["text"] != speechRequest().Script || got["locale"] != "tr" || got["voice"] != "default" || got["speed"] != 1.1 {
		t.Fatalf("request body = %v", got)
	}
}

func TestTheLocalSynthesizerRefusesWhatItWasNotPromised(t *testing.T) {
	var redirected atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/fail", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "model crashed: secret detail", http.StatusInternalServerError)
	})
	mux.HandleFunc("/html", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<script>alert(1)</script>"))
	})
	mux.HandleFunc("/empty", func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Content-Type", "audio/wav") })
	mux.HandleFunc("/big", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write([]byte("0123456789"))
	})
	mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/elsewhere", http.StatusFound) })
	mux.HandleFunc("/elsewhere", func(w http.ResponseWriter, _ *http.Request) {
		redirected.Add(1)
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write([]byte(wavBody))
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	p := tenanttest.Paired(t)
	cases := map[string]struct {
		path string
		want error
	}{
		"a failed status":       {"/fail", outbound.ErrSpeechStatus},
		"html":                  {"/html", outbound.ErrSpeechContract},
		"no bytes":              {"/empty", outbound.ErrSpeechContract},
		"more bytes than bound": {"/big", outbound.ErrSpeechResponseTooLarge},
		"a redirect":            {"/redirect", outbound.ErrSpeechTransport},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s, err := outbound.NewLocalSpeechSynthesizer(server.URL+c.path, outbound.LocalSpeechOptions{MaxBytes: 8})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Synthesize(context.Background(), p.A.Scope, speechRequest()); !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
		})
	}
	if redirected.Load() != 0 {
		t.Fatal("the adapter followed a redirect")
	}
}

func TestTheLocalSynthesizerRefusesAVoiceAndAScopeBeforeCalling(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits.Add(1) }))
	defer server.Close()
	s, err := outbound.NewLocalSpeechSynthesizer(server.URL, outbound.LocalSpeechOptions{Voices: []string{"default", " "}})
	if err != nil {
		t.Fatal(err)
	}
	p := tenanttest.Paired(t)
	req := speechRequest()
	req.Voice = "someone-else"
	if _, err := s.Synthesize(context.Background(), p.A.Scope, req); !errors.Is(err, application.ErrUnsupportedVoice) {
		t.Fatalf("an unknown voice: %v", err)
	}
	if _, err := s.Synthesize(context.Background(), sk.DataScope{}, speechRequest()); !errors.Is(err, outbound.ErrUnscoped) {
		t.Fatalf("no scope: %v", err)
	}
	if hits.Load() != 0 {
		t.Fatal("the model was called for a request that was refused")
	}
}

func TestTheLocalSynthesizerPausesAfterRepeatedFailures(t *testing.T) {
	var hits atomic.Int32
	var healthy atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		if !healthy.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write([]byte(wavBody))
	}))
	defer server.Close()
	clock := sk.NewFixedClock(time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC))
	s, err := outbound.NewLocalSpeechSynthesizer(server.URL, outbound.LocalSpeechOptions{Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	p := tenanttest.Paired(t)
	ctx := context.Background()
	for i := range outbound.PauseAfterConsecutiveFailures {
		if _, err := s.Synthesize(ctx, p.A.Scope, speechRequest()); !errors.Is(err, outbound.ErrSpeechStatus) {
			t.Fatalf("failure %d: %v", i+1, err)
		}
	}
	if paused, until := s.Paused(); !paused || !until.Equal(clock.Now().Add(outbound.PauseDuration)) {
		t.Fatalf("paused = %v until %v", paused, until)
	}
	if _, err := s.Synthesize(ctx, p.A.Scope, speechRequest()); !errors.Is(err, outbound.ErrSpeechPaused) {
		t.Fatalf("while paused: %v", err)
	}
	if hits.Load() != int32(outbound.PauseAfterConsecutiveFailures) {
		t.Fatalf("the model was called %d times; a paused adapter does not call it", hits.Load())
	}
	healthy.Store(true)
	clock.Advance(outbound.PauseDuration + time.Second)
	if _, err := s.Synthesize(ctx, p.A.Scope, speechRequest()); err != nil {
		t.Fatalf("after the pause: %v", err)
	}
	if paused, _ := s.Paused(); paused {
		t.Fatal("a success did not clear the pause")
	}
}

func TestTheLocalSynthesizerHonoursItsDeadline(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer server.Close()
	defer close(release)
	s, err := outbound.NewLocalSpeechSynthesizer(server.URL, outbound.LocalSpeechOptions{Timeout: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	p := tenanttest.Paired(t)
	if _, err := s.Synthesize(context.Background(), p.A.Scope, speechRequest()); !errors.Is(err, outbound.ErrSpeechTransport) {
		t.Fatalf("a slow model: %v", err)
	}
}
