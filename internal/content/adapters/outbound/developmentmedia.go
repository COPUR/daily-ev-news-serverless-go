package outbound

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The development cover-asset gateway.
//
// Approving an article binds a validated cover asset, and Content asks the
// MediaGateway port whether one correlation is validated in this scope
// (ADR-0022 decision 4). Media and Documents is WP-7A.4, so nothing implements
// that port outside a test: StaticMediaGateway starts empty and its Validate
// method has no production caller. The consequence is that approval — and
// therefore publication — cannot happen at all in the composed deployable, and
// the editorial lifecycle dead-ends at UNDER_REVIEW.
//
// This gateway stands in for Media in development only. It answers for an
// allowlisted set of correlations that the operator names at startup, which is
// what Media would answer once it exists. It is not a relaxation of the rule:
// it still refuses an unusable scope, so the scope argument stays load-bearing
// and a caller that forgot to pass one is still refused here.
type DevelopmentMediaGateway struct {
	validated map[string]struct{}
}

// ErrNoDevelopmentCoverAssets is returned when the gateway is built with none.
// An allowlist that allows nothing is a gateway that refuses every approval,
// which is the state this exists to fix — so it is a wiring error, not a
// permissive default.
var ErrNoDevelopmentCoverAssets = errors.New("content: the development media gateway was given no cover assets")

// NewDevelopmentMediaGateway builds the gateway from correlation identifiers.
//
// Each is parsed through the domain's own grammar rather than held as a string,
// so a malformed identifier is a startup failure and never a correlation that
// silently never matches.
func NewDevelopmentMediaGateway(covers ...string) (*DevelopmentMediaGateway, error) {
	validated := make(map[string]struct{}, len(covers))
	for _, raw := range covers {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		cover, err := domain.ParseMediaCorrelationId(trimmed)
		if err != nil {
			return nil, err
		}
		validated[cover.String()] = struct{}{}
	}
	if len(validated) == 0 {
		return nil, ErrNoDevelopmentCoverAssets
	}
	return &DevelopmentMediaGateway{validated: validated}, nil
}

// ParseDevelopmentCoverAssets splits a comma-separated configuration value.
func ParseDevelopmentCoverAssets(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

var _ application.MediaGateway = (*DevelopmentMediaGateway)(nil)

// IsCoverAssetValidated answers for the allowlist.
//
// The answer does not depend on the scope, and that is the honest difference
// from Media: Media validates an asset a tenant uploaded, so its answer is
// per-tenant. This one cannot know that, so it answers the same for every
// admitted tenant and says so rather than pretending to a per-tenant fact it
// does not have. The scope is still validated, so the port's contract — that a
// caller names the scope it is acting in — is unchanged.
func (g *DevelopmentMediaGateway) IsCoverAssetValidated(_ context.Context, scope sk.DataScope, cover domain.MediaCorrelationId) (bool, error) {
	if err := scope.Validate(); err != nil {
		return false, ErrUnscoped
	}
	if cover.IsZero() {
		return false, nil
	}
	_, ok := g.validated[cover.String()]
	return ok, nil
}

// CoverAssets returns the allowlist, sorted, so a startup log can state exactly
// what this process will accept.
func (g *DevelopmentMediaGateway) CoverAssets() []string {
	out := make([]string, 0, len(g.validated))
	for cover := range g.validated {
		out = append(out, cover)
	}
	sort.Strings(out)
	return out
}
