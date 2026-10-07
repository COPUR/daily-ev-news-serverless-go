// Command content-editorial-api serves the Content and editorial context.
//
// This is a composition root and nothing else: it reads configuration, builds
// the clients, transports and handler once, and starts serving. It contains no
// business rule, it composes exactly one context, and it does not import that
// context's domain — if a decision has to be made here, it belongs in an
// aggregate instead.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/cursor"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(log)

	if err := run(log); err != nil {
		log.Error("content-editorial-api: exiting", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

type config struct {
	addr               string
	admissionEndpoint  string
	admissionTimeout   time.Duration
	admissionStaleness time.Duration
	maxBodyBytes       int64
	shutdownGrace      time.Duration
	localPrincipal     bool
	localPrincipalKey  []byte
	localPlacement     string
	localCoverAssets   []string
	// cell is the cell this process commits in. Every fact the article store
	// renders at commit names it as its producer, and it keys the worker-only
	// pending outbox index (ADR-0003 clause 11.5), so the store cannot be
	// composed without it.
	cell keygrammar.CellId
	// cursorKeys sign and verify the listing's page cursors (NFR-CAP-009,
	// DKP-17). There is no default: a process without a key does not start.
	cursorKeys *cursor.StaticKeyRing
}

// The cursor key variables. The first holds the signing key and the second
// the previous keys that still verify during a rotation, each written
// <keyId>:<hex material> with at least 32 bytes of material. Their values are
// never committed and never logged; only key ids are.
const (
	cursorKeyVariable         = "CONTENT_API_CURSOR_KEY"
	cursorPreviousKeyVariable = "CONTENT_API_CURSOR_PREVIOUS_KEYS"
)

// localPrincipalEnabled is the exact and only spelling that turns the local
// development principal source on. It is compared literally: "1", "true",
// "yes" and "ENABLED" all leave it off, so no truthy-parsing habit from
// another system can switch it on by accident.
const localPrincipalEnabled = "enabled"

// deployedRuntimeMarkers are set by the Lambda runtime. This deployable is an
// HTTP server and does not run there today, so this check is a cheap tripwire
// rather than the fence: the fence is that the feature is off unless it is
// explicitly named, and that it cannot start without a key no deployed
// configuration carries.
var deployedRuntimeMarkers = []string{"AWS_LAMBDA_FUNCTION_NAME", "AWS_EXECUTION_ENV", "AWS_LAMBDA_RUNTIME_API"}

// loadConfig reads the environment. Every value is named, and a missing
// security-relevant value is a startup failure rather than a permissive default:
// deny by default means the process does not start, not that it starts open.
func loadConfig() (config, error) {
	cfg := config{
		addr:               envOr("CONTENT_API_ADDR", ":8080"),
		admissionEndpoint:  os.Getenv("TENANT_ADMISSION_ENDPOINT"),
		admissionTimeout:   envDuration("TENANT_ADMISSION_TIMEOUT", 2*time.Second),
		admissionStaleness: envDuration("TENANT_ADMISSION_MAX_STALENESS", 60*time.Second),
		maxBodyBytes:       int64(envInt("CONTENT_API_MAX_BODY_BYTES", int(inbound.DefaultMaxBodyBytes))),
		shutdownGrace:      envDuration("CONTENT_API_SHUTDOWN_GRACE", 10*time.Second),
		localPlacement:     os.Getenv("CONTENT_API_LOCAL_PLACEMENT"),
	}
	if cfg.admissionEndpoint == "" {
		return config{}, errors.New("TENANT_ADMISSION_ENDPOINT is required: there is no local fallback for tenant admission")
	}
	cell, err := keygrammar.ParseCellId(os.Getenv("CONTENT_API_CELL_ID"))
	if err != nil {
		return config{}, errors.New("CONTENT_API_CELL_ID is required: a committed fact names the cell that produced it, and this process cannot infer one")
	}
	cfg.cell = cell
	// An admission decision may be reused for minutes, never for a session.
	if cfg.admissionStaleness <= 0 || cfg.admissionStaleness > 5*time.Minute {
		return config{}, errors.New("TENANT_ADMISSION_MAX_STALENESS must be positive and at most 5m")
	}

	// The local development principal source. With the variable unset this
	// whole block is skipped and the composition is what it was: no verifier,
	// and every request refused. Enabling it is a deliberate act that fails
	// loudly rather than a default that fails open.
	principalRequested := os.Getenv("CONTENT_API_LOCAL_PRINCIPAL") != ""
	coversRequested := os.Getenv("CONTENT_API_LOCAL_COVER_ASSETS") != ""

	// One guard for every development-only mechanism: none of them may run in a
	// deployed runtime, and asking for one there is a startup failure rather
	// than a warning somebody scrolls past.
	if principalRequested || coversRequested {
		for _, marker := range deployedRuntimeMarkers {
			if os.Getenv(marker) != "" {
				return config{}, errors.New("a development-only source is enabled in a deployed runtime: ADR-0006's authorizer and the Media context are the only sources there")
			}
		}
	}

	if principalRequested {
		if raw := os.Getenv("CONTENT_API_LOCAL_PRINCIPAL"); raw != localPrincipalEnabled {
			return config{}, errors.New("CONTENT_API_LOCAL_PRINCIPAL is set to something other than \"enabled\": it is refused rather than guessed at")
		}
		key, err := inbound.ParseLocalTokenKey(os.Getenv("CONTENT_API_LOCAL_PRINCIPAL_KEY"))
		if err != nil {
			return config{}, errors.New("CONTENT_API_LOCAL_PRINCIPAL_KEY must be at least 32 hex-encoded bytes when the local principal source is enabled")
		}
		cfg.localPrincipal, cfg.localPrincipalKey = true, key
	}

	// The development cover-asset allowlist. Media and Documents is WP-7A.4, so
	// without this nothing validates a cover and approval is unreachable.
	if coversRequested {
		cfg.localCoverAssets = outbound.ParseDevelopmentCoverAssets(os.Getenv("CONTENT_API_LOCAL_COVER_ASSETS"))
		if len(cfg.localCoverAssets) == 0 {
			return config{}, errors.New("CONTENT_API_LOCAL_COVER_ASSETS is set but names no cover asset")
		}
	}

	// The page-cursor keys. The environment is the development key source,
	// and it refuses to run in a deployed runtime: a deployed function reads
	// its keys from a secret store, and that key ring is not written yet, so
	// in a deployed runtime this process does not start. Locally a missing,
	// short or malformed key is a startup failure, never a default key.
	keys, err := cursor.LoadDevelopmentKeyRing(os.Getenv, cursorKeyVariable, cursorPreviousKeyVariable)
	if err != nil {
		return config{}, err
	}
	cfg.cursorKeys = keys
	return cfg, nil
}

func run(log *slog.Logger) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	// Ports. The repository here is the in-memory implementation, which is the
	// one this work package owns; the table-backed implementation arrives with
	// its own IaC, execution role and access-pattern fixtures.
	articles, err := outbound.NewMemoryArticleRepository(cfg.cell)
	if err != nil {
		return err
	}

	// The cover-asset port. Media and Documents does not exist yet, so the
	// default is the empty gateway that validates nothing and therefore refuses
	// every approval; development may name an allowlist instead.
	var media application.MediaGateway = outbound.NewStaticMediaGateway()
	if len(cfg.localCoverAssets) > 0 {
		development, err := outbound.NewDevelopmentMediaGateway(cfg.localCoverAssets...)
		if err != nil {
			return err
		}
		media = development
		log.Warn("content-editorial-api: development cover assets are validated without Media; this is not the Media and Documents context",
			slog.Any("coverAssets", development.CoverAssets()))
	}

	admission, err := outbound.NewHTTPAdmission(cfg.admissionEndpoint, cfg.admissionTimeout)
	if err != nil {
		return err
	}

	svc, err := application.NewService(articles, media, sk.SystemClock{}, sk.RandomIdGenerator{})
	if err != nil {
		return err
	}

	handler, err := inbound.NewHandler(svc, inbound.RequestContextPrincipals{}, admission, sk.SystemClock{}, inbound.Options{
		MaxStaleness: cfg.admissionStaleness,
		MaxBodyBytes: cfg.maxBodyBytes,
		Logger:       log,
		CursorKeys:   cfg.cursorKeys,
	})
	if err != nil {
		return err
	}
	log.Warn("content-editorial-api: page cursors are signed with keys from the environment; this is the development key source, not a secret store",
		slog.Any("cursorKeyIds", cfg.cursorKeys.KeyIds()))

	// The routes are wrapped only when the local development principal source
	// is enabled. Unwrapped, the handler finds no principal and refuses every
	// request, which is the production-shaped behaviour until ADR-0006's
	// authorizer adapter exists.
	var routes http.Handler = handler.Routes()
	if cfg.localPrincipal {
		verifier, err := inbound.NewLocalTokenVerifier(cfg.localPrincipalKey, sk.SystemClock{}, inbound.LocalTokenOptions{
			Placement: cfg.localPlacement,
			Logger:    log,
		})
		if err != nil {
			return err
		}
		routes = verifier.Middleware(routes)
		log.Warn("content-editorial-api: the local development principal source is enabled; this is not an authorizer and must never serve a tenant")
	}

	server := &http.Server{
		Addr:              cfg.addr,
		Handler:           routes,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errs := make(chan error, 1)
	go func() {
		log.Info("content-editorial-api: listening", slog.String("addr", cfg.addr))
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errs <- err
		}
	}()

	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.shutdownGrace)
	defer cancel()
	return server.Shutdown(shutdownCtx)
}

func envOr(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func envInt(name string, fallback int) int {
	v, err := strconv.Atoi(os.Getenv(name))
	if err != nil || v <= 0 {
		return fallback
	}
	return v
}

func envDuration(name string, fallback time.Duration) time.Duration {
	d, err := time.ParseDuration(os.Getenv(name))
	if err != nil || d <= 0 {
		return fallback
	}
	return d
}
