package main

import (
	"log/slog"
	"time"

	acqapp "github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/cursor"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// admissionStaleness is how long an admission decision may be reused. Minutes,
// never a session: a stale decision is a revoked membership still acting.
const admissionStaleness = 2 * time.Minute

// stageContexts are the bounded contexts the console seeds authority for, in
// pipeline order. Each is the Go package name of the context, which is the
// slug its authority binding is keyed on.
var stageContexts = []string{"tenantmanagement", "acquisition", "dedup", "content", "newsletter", "workflowops", "catalog", "cpointelligence"}

// stageOption configures a stage beyond its required wiring. Every stage
// constructor takes the same option type and reads only the fields that apply
// to it, so the composition root can hand one list to all of them.
type stageOption func(*stageConfig)

type stageConfig struct {
	// ids mints the identities a stage's use case assigns. The console's
	// journal (journal.go) hands every stage the same generator, so that a
	// replay assigns the identities the first run did. Unset, a random one.
	ids sk.IdGenerator
	// speech and voices connect the Review stage's readings to a speech
	// synthesizer (ADR-0034).
	speech application.SpeechSynthesizer
	voices []string
	// fetcher wraps the Acquire stage's connector. The journal keeps what a
	// collection read through it, so that a replay never reads a source again.
	fetcher func(acqapp.SourceFetcher) acqapp.SourceFetcher
}

func newStageConfig(opts []stageOption) stageConfig {
	var cfg stageConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if cfg.ids == nil {
		cfg.ids = sk.RandomIdGenerator{}
	}
	return cfg
}

// withIds hands a stage's use case the generator its identities come from.
func withIds(ids sk.IdGenerator) stageOption {
	return func(c *stageConfig) { c.ids = ids }
}

// withSpeech connects a speech synthesizer to the article readings (ADR-0034)
// and names the voices it answers for.
func withSpeech(speech application.SpeechSynthesizer, voices []string) stageOption {
	return func(c *stageConfig) { c.speech, c.voices = speech, voices }
}

// withFetcher wraps the connector the Acquire stage reads sources through.
func withFetcher(wrap func(acqapp.SourceFetcher) acqapp.SourceFetcher) stageOption {
	return func(c *stageConfig) { c.fetcher = wrap }
}

// wireStages composes every stage over its in-memory adapters, in pipeline
// order. Each stage's constructor owns its own wiring; this only orders them
// and hands each the admission source for its own bounded context, so that
// the tenant an operator is admitted to is the same tenant at every stage and
// the authority binding read is the stage's own.
//
// j is the console's journal, or nil when the console remembers nothing. With
// one, every stage's use case mints its identities from the journal, and what
// the connector reads and the speech model renders goes through it, so that
// a replay reproduces the records the first run made without reaching outside
// the console (journal.go).
func wireStages(cfg config, clock sk.Clock, log *slog.Logger, j *journal) ([]Stage, error) {
	var opts []stageOption
	if j != nil {
		opts = append(opts, withIds(j.ids()), withFetcher(j.fetcher))
	}
	adm, err := newAdmissions(cfg.tenants, cfg.subjects, cfg.placement, stageContexts, clock, nil)
	if err != nil {
		return nil, err
	}
	session, err := newSessionStage(adm, clock, log)
	if err != nil {
		return nil, err
	}
	acquisitionAdmission, err := adm.For("acquisition")
	if err != nil {
		return nil, err
	}
	acquire, err := newAcquireStage(acquisitionAdmission, clock, log, cfg.placement, opts...)
	if err != nil {
		return nil, err
	}
	dedupAdmission, err := adm.For("dedup")
	if err != nil {
		return nil, err
	}
	dedup, err := newDedupStage(dedupAdmission, clock, log, cfg.placement, opts...)
	if err != nil {
		return nil, err
	}
	contentAdmission, err := adm.For("content")
	if err != nil {
		return nil, err
	}
	reviewOptions := append([]stageOption(nil), opts...)
	if cfg.ttsEndpoint != "" {
		// The one model this harness calls (ADR-0034): a loopback endpoint the
		// developer runs, named exactly or not at all. Not reachable from any
		// deployable, whose configuration has no such variable.
		synthesizer, err := outbound.NewLocalSpeechSynthesizer(cfg.ttsEndpoint, outbound.LocalSpeechOptions{
			Voices: splitList(cfg.ttsVoices), Model: cfg.ttsModel,
		})
		if err != nil {
			return nil, err
		}
		log.Info("localconsole: speech synthesizer connected (development only, loopback)",
			slog.String("endpoint", cfg.ttsEndpoint), slog.Any("voices", synthesizer.Voices()), slog.String("model", synthesizer.Model()))
		var speech application.SpeechSynthesizer = synthesizer
		if j != nil {
			speech = j.synthesizer(synthesizer)
		}
		reviewOptions = append(reviewOptions, withSpeech(speech, synthesizer.Voices()))
	} else {
		log.Info("localconsole: no speech synthesizer connected; set CONSOLE_TTS_ENDPOINT to a loopback URL to read articles aloud")
	}
	review, err := newReviewStage(contentAdmission, clock, log, splitList(cfg.coverAssets), cfg.placement, cfg.cursorKeys, reviewOptions...)
	if err != nil {
		return nil, err
	}
	// The relay is the stand-in for the relay deployables and sits between
	// Acquire and Deduplicate in the order, because that is where the facts
	// flow: what Acquire committed goes to Content's normalizer, and what
	// that committed goes to Duplicate resolution's projector. It acts under
	// the operator's admission to Content, the context both hops write into
	// or read from.
	relay, err := newRelayStage(contentAdmission, clock, log, acquire.store, acquire.rawItems, review.articles, review.svc, dedup.store)
	if err != nil {
		return nil, err
	}
	newsletterAdmission, err := adm.For("newsletter")
	if err != nil {
		return nil, err
	}
	assemble, err := newAssembleStage(newsletterAdmission, clock, log, cfg.placement, opts...)
	if err != nil {
		return nil, err
	}
	runsAdmission, err := adm.For("workflowops")
	if err != nil {
		return nil, err
	}
	runs, err := newRunsStage(runsAdmission, clock, log, cfg.placement, cfg.cursorKeys, opts...)
	if err != nil {
		return nil, err
	}
	catalogAdmission, err := adm.For("catalog")
	if err != nil {
		return nil, err
	}
	catalog, err := newCatalogStage(catalogAdmission, clock, log, cfg.placement, opts...)
	if err != nil {
		return nil, err
	}
	cpoAdmission, err := adm.For("cpointelligence")
	if err != nil {
		return nil, err
	}
	cpo, err := newCpoStage(cpoAdmission, clock, log)
	if err != nil {
		return nil, err
	}
	// The station facts are platform-owned and seeded by the stage; a watch
	// is tenant-owned, so each configured tenant gets its own through the
	// watch seed's Put, and only then does the overlay have anything to say.
	for _, tenant := range cfg.tenants {
		if err := cpo.seedTenantWatches(tenant); err != nil {
			return nil, err
		}
	}
	// Administration is last because it is not a pipeline step. It shares the
	// admission store, so a lifecycle or membership change made there is what
	// every stage to its left is admitted against on the next request.
	admin, err := newAdminStage(adm, log)
	if err != nil {
		return nil, err
	}
	return []Stage{session, acquire, relay, dedup, review, assemble, runs, catalog, cpo, admin}, nil
}

// newContentHandler builds Content's real adapter over its in-memory ports,
// the way cmd/content-editorial-api does, minus the process. The console's
// placement is the cell the article store commits in, as CONTENT_API_CELL_ID
// is the deployable's. cursors signs the listing's page cursors, as
// CONTENT_API_CURSOR_KEY's ring does for the deployable.
//
// The repository is returned beside the handler and the use case because the
// relay stage reads the outbox the commits here wrote; no page touches it.
//
// Readings (ADR-0034) are always wired: an in-memory reading repository and a
// file-backed audio store under the console's data directory. speech is the
// synthesizer, or nil when no speech model is connected, in which case a
// synthesis request is refused with speech_unavailable and everything else
// about readings still works. ids mints the identities the use case assigns.
func newContentHandler(admission httpauth.AdmissionSource, clock sk.Clock, log *slog.Logger, coverAssets []string, placement string, cursors cursor.KeyRing, speech application.SpeechSynthesizer, ids sk.IdGenerator) (*inbound.Handler, *application.Service, *outbound.MemoryArticleRepository, error) {
	cell, err := keygrammar.ParseCellId(placement)
	if err != nil {
		return nil, nil, nil, err
	}
	articles, err := outbound.NewMemoryArticleRepository(cell)
	if err != nil {
		return nil, nil, nil, err
	}
	var media application.MediaGateway = outbound.NewStaticMediaGateway()
	if len(coverAssets) > 0 {
		development, err := outbound.NewDevelopmentMediaGateway(coverAssets...)
		if err != nil {
			return nil, nil, nil, err
		}
		media = development
	}
	audio, err := outbound.NewFileAudioObjectStore(consoleAudioRoot())
	if err != nil {
		return nil, nil, nil, err
	}
	svc, err := application.NewService(articles, media, clock, ids,
		application.WithReadings(outbound.NewMemoryReadingRepository(), audio, speech))
	if err != nil {
		return nil, nil, nil, err
	}
	handler, err := inbound.NewHandler(svc, inbound.RequestContextPrincipals{}, admission, clock, inbound.Options{
		MaxStaleness: admissionStaleness, Logger: log, CursorKeys: cursors,
	})
	if err != nil {
		return nil, nil, nil, err
	}
	return handler, svc, articles, nil
}
