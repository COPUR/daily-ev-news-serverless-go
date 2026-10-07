package main

import (
	"log/slog"
	"time"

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

// wireStages composes every stage over its in-memory adapters, in pipeline
// order. Each stage's constructor owns its own wiring; this only orders them
// and hands each the admission source for its own bounded context, so that
// the tenant an operator is admitted to is the same tenant at every stage and
// the authority binding read is the stage's own.
func wireStages(cfg config, clock sk.Clock, log *slog.Logger) ([]Stage, error) {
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
	acquire, err := newAcquireStage(acquisitionAdmission, clock, log, cfg.placement)
	if err != nil {
		return nil, err
	}
	dedupAdmission, err := adm.For("dedup")
	if err != nil {
		return nil, err
	}
	dedup, err := newDedupStage(dedupAdmission, clock, log, cfg.placement)
	if err != nil {
		return nil, err
	}
	contentAdmission, err := adm.For("content")
	if err != nil {
		return nil, err
	}
	review, err := newReviewStage(contentAdmission, clock, log, splitList(cfg.coverAssets), cfg.placement, cfg.cursorKeys)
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
	assemble, err := newAssembleStage(newsletterAdmission, clock, log, cfg.placement)
	if err != nil {
		return nil, err
	}
	runsAdmission, err := adm.For("workflowops")
	if err != nil {
		return nil, err
	}
	runs, err := newRunsStage(runsAdmission, clock, log, cfg.placement, cfg.cursorKeys)
	if err != nil {
		return nil, err
	}
	catalogAdmission, err := adm.For("catalog")
	if err != nil {
		return nil, err
	}
	catalog, err := newCatalogStage(catalogAdmission, clock, log, cfg.placement)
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
func newContentHandler(admission httpauth.AdmissionSource, clock sk.Clock, log *slog.Logger, coverAssets []string, placement string, cursors cursor.KeyRing) (*inbound.Handler, *application.Service, *outbound.MemoryArticleRepository, error) {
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
	svc, err := application.NewService(articles, media, clock, sk.RandomIdGenerator{})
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
