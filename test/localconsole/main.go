package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/cursor"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// deployedRuntimeMarkers are set by the Lambda runtime. This harness must never
// run there; asking it to is a startup failure rather than a warning.
var deployedRuntimeMarkers = []string{"AWS_LAMBDA_FUNCTION_NAME", "AWS_EXECUTION_ENV", "AWS_LAMBDA_RUNTIME_API"}

// errDeployedRuntime is the refusal.
var errDeployedRuntime = errors.New("localconsole: this is a developer harness and refuses to start in a deployed runtime (ADR-0033)")

type config struct {
	addr        string
	key         []byte
	subjects    []string
	tenants     []string
	placement   string
	coverAssets string
	// cursorKeys sign the page cursors every mounted route hands out
	// (NFR-CAP-009, DKP-17).
	cursorKeys *cursor.StaticKeyRing
	// The speech synthesizer for article readings (ADR-0034): a loopback URL
	// the developer's local wrapper listens on, the voices it answers for and
	// the model name it reports. Unset, no model is called.
	ttsEndpoint string
	ttsVoices   string
	ttsModel    string
	// journalDir is where the console remembers what the pages did, so that
	// the next start replays it (journal.go): the data directory, unless
	// CONSOLE_JOURNAL is off. Empty, the console remembers nothing.
	journalDir string
}

// The console's page-cursor key variables, in the development key source's
// <keyId>:<hex material> form. Unset, the console generates a per-process
// key, as it does for CONSOLE_LOCAL_KEY: a cursor lives as long as the
// process, and a key that is never written down cannot be committed.
const (
	consoleCursorKeyVariable         = "CONSOLE_CURSOR_KEY"
	consoleCursorPreviousKeyVariable = "CONSOLE_CURSOR_PREVIOUS_KEYS"
	consoleGeneratedCursorKeyId      = "console-process"
)

// loadConfig reads the environment. The signing key is generated per process
// when none is given: the credential it signs lives as long as the process,
// and a key that is never written down cannot be committed (ADR-0029).
func loadConfig(getenv func(string) string) (config, error) {
	for _, marker := range deployedRuntimeMarkers {
		if getenv(marker) != "" {
			return config{}, errDeployedRuntime
		}
	}
	cfg := config{
		addr:      getenv("CONSOLE_ADDR"),
		subjects:  splitList(getenv("CONSOLE_SUBJECTS")),
		tenants:   splitList(getenv("CONSOLE_TENANTS")),
		placement: getenv("CONSOLE_PLACEMENT"),
		// Cover assets the development Media gateway validates. Without any,
		// approval is unreachable, exactly as in cmd/content-editorial-api.
		coverAssets: getenv("CONSOLE_COVER_ASSETS"),
		ttsEndpoint: getenv("CONSOLE_TTS_ENDPOINT"),
		ttsVoices:   getenv("CONSOLE_TTS_VOICES"),
		ttsModel:    getenv("CONSOLE_TTS_MODEL"),
	}
	// The journal lives in the data directory, because a memory of commands
	// is only useful beside the collected bodies those commands refer to.
	switch strings.TrimSpace(getenv("CONSOLE_JOURNAL")) {
	case "", "on":
		cfg.journalDir = strings.TrimSpace(getenv("CONSOLE_DATA_DIR"))
	case "off":
	default:
		return config{}, errors.New("CONSOLE_JOURNAL is on or off")
	}
	if cfg.addr == "" {
		cfg.addr = "127.0.0.1:8090"
	}
	if raw := getenv("CONSOLE_LOCAL_KEY"); raw != "" {
		key, err := inbound.ParseLocalTokenKey(raw)
		if err != nil {
			return config{}, errors.New("CONSOLE_LOCAL_KEY must be at least 32 hex-encoded bytes")
		}
		cfg.key = key
	} else {
		cfg.key = make([]byte, 32)
		if _, err := rand.Read(cfg.key); err != nil {
			return config{}, err
		}
	}
	if getenv(consoleCursorKeyVariable) != "" || getenv(consoleCursorPreviousKeyVariable) != "" {
		keys, err := cursor.LoadDevelopmentKeyRing(getenv, consoleCursorKeyVariable, consoleCursorPreviousKeyVariable)
		if err != nil {
			return config{}, err
		}
		cfg.cursorKeys = keys
	} else {
		material := make([]byte, cursor.MinKeyBytes)
		if _, err := rand.Read(material); err != nil {
			return config{}, err
		}
		key, err := cursor.NewKey(consoleGeneratedCursorKeyId, material)
		if err != nil {
			return config{}, err
		}
		if cfg.cursorKeys, err = cursor.NewStaticKeyRing(key); err != nil {
			return config{}, err
		}
	}
	if len(cfg.subjects) == 0 {
		cfg.subjects = []string{"op-editor", "op-chief", "op-reader"}
	}
	if len(cfg.tenants) == 0 {
		return config{}, errors.New("CONSOLE_TENANTS names at least one tenant id the in-memory Tenant Management store holds")
	}
	if cfg.placement == "" {
		cfg.placement = "cell-local"
	}
	return cfg, nil
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(log)
	if err := run(log); err != nil {
		log.Error("localconsole: exiting", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		return err
	}
	// With a journal, every component reads the journal's clock, which is the
	// machine's except while a remembered command is replayed (journal.go).
	var clock sk.Clock = sk.SystemClock{}
	var j *journal
	if cfg.journalDir != "" {
		if j, err = openJournal(cfg.journalDir, clock, log); err != nil {
			return err
		}
		defer func() { _ = j.close() }()
		clock = j.clock()
	}
	now := clock.Now

	// The operator's credential and the verifier that reads it. The verifier
	// is ADR-0029's, unchanged: the console adds a cookie in front of it and
	// nothing else.
	ops := newOperators(cfg.key, cfg.subjects, cfg.tenants, now)
	verifier, err := inbound.NewLocalTokenVerifier(cfg.key, clock, inbound.LocalTokenOptions{Placement: cfg.placement, Logger: log})
	if err != nil {
		return err
	}
	authenticate := func(next http.Handler) http.Handler { return ops.asHeaderMiddleware(verifier.Middleware(next)) }

	// The stages, in pipeline order, over the in-memory adapters. Each stage
	// owns its wiring; the console only orders them.
	stages, err := wireStages(cfg, clock, log, j)
	if err != nil {
		return err
	}

	console, err := New(stages, ops, authenticate, log, now)
	if err != nil {
		return err
	}
	if j != nil {
		console.journal = j
		summary, err := console.replayJournal(context.Background())
		if err != nil {
			return err
		}
		console.restored = &summary
		log.Info("localconsole: remembering what the pages do", slog.String("journal", summary.Path),
			slog.Int("remembered", summary.Entries), slog.Int("replayed", summary.Replayed),
			slog.Int("refused", summary.Refused), slog.Int("unfaithful", summary.Unfaithful))
	}
	log.Warn("localconsole: this is a developer harness over in-memory adapters; nothing here is deployed, the signing key dies with the process, and only the journal under the data directory outlives it")
	if len(os.Getenv("CONSOLE_LOCAL_KEY")) == 0 {
		log.Info("localconsole: generated a per-process signing key", slog.String("keyHexPrefix", hex.EncodeToString(cfg.key[:4])))
	}

	server := &http.Server{
		Addr:              cfg.addr,
		Handler:           console.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errs := make(chan error, 1)
	go func() {
		log.Info("localconsole: listening", slog.String("addr", cfg.addr))
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errs <- err
		}
	}()
	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return server.Shutdown(shutdownCtx)
}
