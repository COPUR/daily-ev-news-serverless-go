package main

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// admissionStaleness is how long an admission decision may be reused. Minutes,
// never a session: a stale decision is a revoked membership still acting.
const admissionStaleness = 2 * time.Minute

// pendingAdmission is the seam Tenant Management's in-process adapter fills.
// Until it does, every route refuses with the one answer admission gives when
// it cannot decide. The console says so on its operator page rather than
// admitting anyone by default.
type pendingAdmission struct{}

var errAdmissionPending = errors.New("localconsole: admission is Tenant Management's answer, and its in-process adapter is not wired yet")

func (pendingAdmission) Admit(*http.Request, sk.Principal, string) (sk.AdmissionDecision, error) {
	return sk.AdmissionDecision{}, errAdmissionPending
}

// wireStages composes every stage over its in-memory adapters, in pipeline
// order. Each stage's constructor owns its own wiring; this only orders them
// and hands each the same admission source, so that the tenant an operator is
// admitted to is the same tenant at every stage.
func wireStages(cfg config, clock sk.Clock, log *slog.Logger) ([]Stage, error) {
	var admission httpauth.AdmissionSource = pendingAdmission{}

	review, err := newReviewStage(admission, clock, log, splitList(cfg.coverAssets))
	if err != nil {
		return nil, err
	}
	return []Stage{review}, nil
}

// newContentHandler builds Content's real adapter over its in-memory ports,
// the way cmd/content-editorial-api does, minus the process.
func newContentHandler(admission httpauth.AdmissionSource, clock sk.Clock, log *slog.Logger, coverAssets []string) (*inbound.Handler, *application.Service, error) {
	articles := outbound.NewMemoryArticleRepository()
	var media application.MediaGateway = outbound.NewStaticMediaGateway()
	if len(coverAssets) > 0 {
		development, err := outbound.NewDevelopmentMediaGateway(coverAssets...)
		if err != nil {
			return nil, nil, err
		}
		media = development
	}
	svc, err := application.NewService(articles, media, clock, sk.RandomIdGenerator{})
	if err != nil {
		return nil, nil, err
	}
	handler, err := inbound.NewHandler(svc, inbound.RequestContextPrincipals{}, admission, clock, inbound.Options{
		MaxStaleness: admissionStaleness, Logger: log,
	})
	if err != nil {
		return nil, nil, err
	}
	return handler, svc, nil
}
