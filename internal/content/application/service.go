package application

import (
	"context"
	"errors"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// DefaultPageLimit and MaxPageLimit bound every listing, so a caller cannot ask
// for an unbounded scan of a tenant's articles.
const (
	DefaultPageLimit = 25
	MaxPageLimit     = 100
)

// The grants this context requires, from the grant register in the tenant
// access implementation plan. A read grant never implies a write grant.
//
// The register gives Content one write grant, so every editorial mutation
// requires the same one. Whether approval and publication deserve a narrower
// grant than drafting is a WP-0.3 question; inventing one here would add to
// the register without its owner.
const (
	// GrantRead is required to read articles and listings.
	GrantRead sk.Grant = "news:read"
	// GrantEditorial is required for every editorial mutation.
	GrantEditorial sk.Grant = "editorial:review"
)

// Service is the Content and editorial use-case layer. It orchestrates; the
// decisions live in the aggregate.
type Service struct {
	articles ArticleRepository
	media    MediaGateway
	clock    sk.Clock
	ids      sk.IdGenerator

	// The reading ports (ADR-0034) are optional: a composition root that
	// wires none serves articles exactly as before, and every reading
	// command answers misconfigured. speech may be nil even when readings
	// are wired; synthesis then answers unavailable, and the rest of the
	// reading's lifecycle — its script, its listing — still works.
	readings ReadingRepository
	audio    AudioObjectStore
	speech   SpeechSynthesizer
}

// Option configures a Service beyond its required ports.
type Option func(*Service) error

// WithReadings wires the article-reading ports (ADR-0034 decisions 5 and 9).
// The repository and the audio store are required together; the synthesizer
// may be nil, in which case a synthesis request answers ErrSpeechUnavailable
// and nothing else about readings changes.
func WithReadings(readings ReadingRepository, audio AudioObjectStore, speech SpeechSynthesizer) Option {
	return func(s *Service) error {
		switch {
		case readings == nil:
			return newError(CodeMisconfigured, "the reading repository port is not wired")
		case audio == nil:
			return newError(CodeMisconfigured, "the audio object store port is not wired")
		}
		s.readings, s.audio, s.speech = readings, audio, speech
		return nil
	}
}

// NewService wires the ports. Nothing request-, user-, tenant- or
// secret-specific is held here: one Service serves every tenant, and the scope
// arrives with each call.
func NewService(articles ArticleRepository, media MediaGateway, clock sk.Clock, ids sk.IdGenerator, opts ...Option) (*Service, error) {
	switch {
	case articles == nil:
		return nil, newError(CodeMisconfigured, "the article repository port is not wired")
	case media == nil:
		return nil, newError(CodeMisconfigured, "the media gateway port is not wired")
	case clock == nil:
		return nil, newError(CodeMisconfigured, "no clock was injected")
	case ids == nil:
		return nil, newError(CodeMisconfigured, "no id generator was injected")
	}
	s := &Service{articles: articles, media: media, clock: clock, ids: ids}
	for _, opt := range opts {
		if opt == nil {
			return nil, newError(CodeMisconfigured, "a nil option was passed")
		}
		if err := opt(s); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// scopeFor derives the scope for one call and checks the grant it needs. It is
// the only place a scope enters the use cases, and it refuses anything but an
// admitted tenant context carrying that grant.
//
// A missing grant is refused exactly like a failed admission. The caller learns
// that it was refused, not which check refused it: distinguishing "you are not
// in this tenant" from "you are, but you lack this capability" tells an
// unauthorized caller which tenants it is a member of.
func (s *Service) scopeFor(tctx sk.TenantContext, asserted string, required sk.Grant) (sk.DataScope, error) {
	scope := tctx.Scope()
	if err := scope.Validate(); err != nil {
		return sk.DataScope{}, wrapError(CodeNotAdmitted, err, "the request carries no admitted tenant context")
	}
	if !scope.IsTenant() {
		return sk.DataScope{}, newError(CodeNotAdmitted, "editorial work is tenant-owned; a platform context cannot act here")
	}
	if asserted != "" {
		if err := tctx.AssertTenant(asserted); err != nil {
			return sk.DataScope{}, wrapError(CodeNotAdmitted, err, "the tenant asserted by the caller does not match the admitted tenant")
		}
	}
	// A system principal has no membership, so it has no grants. Its authority
	// is its service allowlist and the one command family it may issue, not a
	// grant it could never hold. It is still confined to the scope it names,
	// which is what TestTenantIsolationSystemContextIsConfinedToTheScopeItNames
	// proves; narrowing it to a command family is not yet implemented here.
	if !tctx.IsSystem() && !tctx.HasGrant(required) {
		return sk.DataScope{}, newError(CodeNotAdmitted,
			"the admitted membership does not carry the %s grant", required)
	}
	return scope, nil
}

// provenanceFor records who wrote a draft or a revision.
//
// A model attribution records model provenance. Otherwise the author is the
// admitted subject, and whether that subject is a person or a platform service
// is read from the context, never declared by the caller: a service principal
// is recorded as a service, so its text can never be mistaken for a person's
// (P-23).
func provenanceFor(tctx sk.TenantContext, model ModelAttribution) (domain.Provenance, error) {
	if model.IsSet() {
		return modelProvenance(model)
	}
	actor, err := domain.ParseActorId(tctx.Subject())
	if err != nil {
		return domain.Provenance{}, wrapError(CodeNotAdmitted, err, "the admitted context names no author")
	}
	if tctx.IsSystem() {
		return serviceProvenance(actor)
	}
	p, err := domain.HumanProvenance(actor)
	if err != nil {
		return domain.Provenance{}, wrapError(CodeNotAdmitted, err, "the admitted context names no author")
	}
	return p, nil
}

func modelProvenance(model ModelAttribution) (domain.Provenance, error) {
	p, err := domain.ModelProvenance(model.Provider, model.Model, model.Mode)
	if err != nil {
		return domain.Provenance{}, wrapError(CodeInvalidCommand, err, "model attribution is incomplete")
	}
	return p, nil
}

func serviceProvenance(service domain.ActorId) (domain.Provenance, error) {
	p, err := domain.ServiceProvenance(service)
	if err != nil {
		return domain.Provenance{}, wrapError(CodeInvalidCommand, err, "the service identity is not a valid actor")
	}
	return p, nil
}

func result(a *domain.Article) ArticleResult {
	rev := a.CurrentRevision()
	return ArticleResult{
		ArticleId:       a.Id().String(),
		State:           a.State().String(),
		Version:         a.Version().Uint(),
		CurrentRevision: rev.Number().Uint(),
		ContentHash:     rev.ContentHash().String(),
	}
}

// Draft creates a new article. When the command carries no id the service mints
// one from the injected generator, so the caller cannot choose an identifier
// that collides with, or probes for, another article.
func (s *Service) Draft(ctx context.Context, tctx sk.TenantContext, cmd DraftCommand) (ArticleResult, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantEditorial)
	if err != nil {
		return ArticleResult{}, err
	}

	raw := cmd.ArticleId
	if raw == "" {
		raw = "art_" + s.ids.NewId()
	}
	id, err := domain.ParseArticleId(raw)
	if err != nil {
		return ArticleResult{}, wrapError(CodeInvalidCommand, err, "the command names no valid article id")
	}
	headline, body, locale, err := parseContent(cmd.Headline, cmd.Body, cmd.Locale)
	if err != nil {
		return ArticleResult{}, err
	}
	provenance, err := provenanceFor(tctx, cmd.Model)
	if err != nil {
		return ArticleResult{}, err
	}

	article, events, err := domain.DraftArticle(scope, id, headline, body, locale, provenance, s.clock.Now())
	if err != nil {
		return ArticleResult{}, err
	}
	if err := s.articles.Create(ctx, scope, tctx.Epochs(), article, events); err != nil {
		return ArticleResult{}, err
	}
	return result(article), nil
}

// NormalizeRawItem turns one collected raw item into an article.
//
// It is idempotent twice over, because delivery of the collection fact is at
// least once and an article per delivery would give a tenant three copies of
// one story:
//
//   - The message. The inbox claim of the fact that delivered the item commits
//     in the same transaction as the article (ADR-0003 clause 7, ADR-0004
//     clause 6). A redelivery of that message loses the claim's conditional
//     write, writes nothing, and is answered with the article it produced.
//   - The item. The article's identity is derived from the raw item's
//     (ADR-0026 decision 3), so the same item arriving in a different message
//     collides on a key that already exists, and the existing article is
//     returned if it came from the same place.
func (s *Service) NormalizeRawItem(ctx context.Context, tctx sk.TenantContext, cmd NormalizeRawItemCommand) (ArticleResult, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantEditorial)
	if err != nil {
		return ArticleResult{}, err
	}
	claim, err := NewInboxClaim(ConsumerRawItemNormalizer, cmd.MessageId)
	if err != nil {
		return ArticleResult{}, err
	}
	sourceHash, err := sk.ParseContentHash(cmd.SourceHash)
	if err != nil {
		return ArticleResult{}, wrapError(CodeInvalidCommand, err, "the command carries no usable source hash")
	}
	origin, err := domain.NewOrigin(cmd.RawItemId, cmd.SourcePolicyId, sourceHash)
	if err != nil {
		return ArticleResult{}, wrapError(CodeInvalidCommand, err, "the command does not say where the article came from")
	}
	id, err := domain.ParseArticleId(articleIdFor(cmd.RawItemId))
	if err != nil {
		return ArticleResult{}, wrapError(CodeInvalidCommand, err, "the raw item id does not derive a valid article id")
	}
	headline, body, locale, err := parseContent(cmd.Headline, cmd.Body, cmd.Locale)
	if err != nil {
		return ArticleResult{}, err
	}
	// Normalization is a platform service translating what was collected; no
	// person wrote the result, whoever's context the run was admitted under. So
	// the provenance is the service's by construction of this use case, not by
	// what the caller declares.
	provenance, err := normalizationProvenance(cmd)
	if err != nil {
		return ArticleResult{}, err
	}

	article, events, err := domain.DraftArticleFrom(scope, id, headline, body, locale, provenance, origin, s.clock.Now())
	if err != nil {
		return ArticleResult{}, err
	}
	err = s.articles.CreateWithClaim(ctx, scope, tctx.Epochs(), claim, article, events)
	switch {
	case err == nil:
		return result(article), nil
	case errors.Is(err, ErrAlreadyConsumed), errors.Is(err, ErrAlreadyExists):
		// Either this message was applied before, or this item was normalized
		// under another message. Nothing was written; the caller asked for
		// this raw item to be an article, and it is.
	default:
		return ArticleResult{}, err
	}
	existing, loadErr := s.articles.Load(ctx, scope, id)
	if loadErr != nil {
		return ArticleResult{}, loadErr
	}
	if !existing.Origin().Equal(origin) {
		// The article derived from this raw item exists but came from somewhere
		// else. That is a collision, not a redelivery, and returning the other
		// article would attribute it to the wrong source.
		return ArticleResult{}, newError(CodeAlreadyExists,
			"an article already exists at the identity this raw item derives, with a different origin")
	}
	return result(existing), nil
}

func normalizationProvenance(cmd NormalizeRawItemCommand) (domain.Provenance, error) {
	if cmd.Model.IsSet() {
		return modelProvenance(cmd.Model)
	}
	service, err := domain.ParseActorId(cmd.NormalizedBy)
	if err != nil {
		return domain.Provenance{}, wrapError(CodeInvalidCommand, err, "the command names no normalizing service")
	}
	return serviceProvenance(service)
}

// articleIdFor derives an article identity from a raw item identity.
//
// Both grammars are a three-letter prefix over the same 22-character body, so
// the derivation is a prefix substitution and nothing else: it is total,
// reversible by inspection, and cannot collide for two different raw items.
func articleIdFor(rawItemId string) string {
	if len(rawItemId) < 4 || rawItemId[:4] != "raw_" {
		return rawItemId
	}
	return "art_" + rawItemId[4:]
}

func parseContent(rawHeadline, rawBody, rawLocale string) (domain.Headline, domain.Body, domain.Locale, error) {
	headline, err := domain.ParseHeadline(rawHeadline)
	if err != nil {
		return domain.Headline{}, domain.Body{}, domain.Locale{}, wrapError(CodeInvalidCommand, err, "the headline is not acceptable")
	}
	body, err := domain.ParseBody(rawBody)
	if err != nil {
		return domain.Headline{}, domain.Body{}, domain.Locale{}, wrapError(CodeInvalidCommand, err, "the body is not acceptable")
	}
	locale, err := domain.ParseLocale(rawLocale)
	if err != nil {
		return domain.Headline{}, domain.Body{}, domain.Locale{}, wrapError(CodeInvalidCommand, err, "the locale is not supported")
	}
	return headline, body, locale, nil
}

// mutate is the shared shape of every state-changing use case: derive the
// scope, load within it, apply the aggregate's own method, and save under the
// expected version together with the events it produced.
func (s *Service) mutate(
	ctx context.Context,
	tctx sk.TenantContext,
	asserted, rawId string,
	expected uint64,
	apply func(a *domain.Article, scope sk.DataScope) ([]domain.Event, error),
) (ArticleResult, error) {
	scope, err := s.scopeFor(tctx, asserted, GrantEditorial)
	if err != nil {
		return ArticleResult{}, err
	}
	id, err := domain.ParseArticleId(rawId)
	if err != nil {
		return ArticleResult{}, wrapError(CodeInvalidCommand, err, "the command names no valid article id")
	}

	article, err := s.articles.Load(ctx, scope, id)
	if err != nil {
		return ArticleResult{}, err
	}
	// Defence in depth: an adapter that returned another tenant's aggregate is a
	// bug, and this turns it into a refusal rather than a leak.
	if !article.Scope().Equal(scope) {
		return ArticleResult{}, newError(CodeNotFound, "the loaded article does not belong to the admitted scope")
	}
	if article.Version().Uint() != expected {
		return ArticleResult{}, newError(CodeVersionConflict,
			"expected version %d, the article is at version %d", expected, article.Version().Uint())
	}

	events, err := apply(article, scope)
	if err != nil {
		return ArticleResult{}, err
	}
	if err := s.articles.Save(ctx, scope, tctx.Epochs(), article, domain.Version(expected), events); err != nil {
		return ArticleResult{}, err
	}
	return result(article), nil
}

// person returns the admitted subject as the actor of an editorial decision,
// refusing a service principal.
//
// The actor is never a command field. A command that named its own actor would
// let one member record a decision as another, and the approval and its fact
// would name someone who never made it (P-07, P-21; ADR-0025 decision 7 states
// the same rule for Newsletter). Submission, rejection, approval, withdrawal,
// publication and archival are decisions about what readers receive, so a
// machine may draft here but may not decide (P-23).
//
// A service principal is refused exactly like a failed admission, for the same
// reason scopeFor collapses its refusals.
func person(tctx sk.TenantContext) (domain.ActorId, error) {
	if tctx.IsSystem() {
		return domain.ActorId{}, newError(CodeNotAdmitted,
			"an editorial decision is a person's; a service principal cannot make it")
	}
	actor, err := domain.ParseActorId(tctx.Subject())
	if err != nil {
		return domain.ActorId{}, wrapError(CodeNotAdmitted, err, "the admitted context names nobody who could make this decision")
	}
	return actor, nil
}

// Revise appends a revision to a draft.
func (s *Service) Revise(ctx context.Context, tctx sk.TenantContext, cmd ReviseCommand) (ArticleResult, error) {
	return s.mutate(ctx, tctx, cmd.AssertedTenant, cmd.ArticleId, cmd.ExpectedVersion,
		func(a *domain.Article, _ sk.DataScope) ([]domain.Event, error) {
			headline, body, locale, err := parseContent(cmd.Headline, cmd.Body, cmd.Locale)
			if err != nil {
				return nil, err
			}
			provenance, err := provenanceFor(tctx, cmd.Model)
			if err != nil {
				return nil, err
			}
			return a.Revise(headline, body, locale, provenance, a.Version(), s.clock.Now())
		})
}

// SubmitForReview moves a draft to review.
func (s *Service) SubmitForReview(ctx context.Context, tctx sk.TenantContext, cmd SubmitForReviewCommand) (ArticleResult, error) {
	return s.mutate(ctx, tctx, cmd.AssertedTenant, cmd.ArticleId, cmd.ExpectedVersion,
		func(a *domain.Article, _ sk.DataScope) ([]domain.Event, error) {
			actor, err := person(tctx)
			if err != nil {
				return nil, err
			}
			return a.SubmitForReview(actor, a.Version(), s.clock.Now())
		})
}

// Reject returns an article under review to draft.
func (s *Service) Reject(ctx context.Context, tctx sk.TenantContext, cmd RejectCommand) (ArticleResult, error) {
	return s.mutate(ctx, tctx, cmd.AssertedTenant, cmd.ArticleId, cmd.ExpectedVersion,
		func(a *domain.Article, _ sk.DataScope) ([]domain.Event, error) {
			actor, err := person(tctx)
			if err != nil {
				return nil, err
			}
			return a.Reject(actor, cmd.Reason, a.Version(), s.clock.Now())
		})
}

// Approve records a human decision. The cover asset is checked with Media and
// Documents first, in the same scope: Content requires a cover, and Media is the
// authority on whether that correlation is a validated asset.
func (s *Service) Approve(ctx context.Context, tctx sk.TenantContext, cmd ApproveCommand) (ArticleResult, error) {
	return s.mutate(ctx, tctx, cmd.AssertedTenant, cmd.ArticleId, cmd.ExpectedVersion,
		func(a *domain.Article, scope sk.DataScope) ([]domain.Event, error) {
			actor, err := person(tctx)
			if err != nil {
				return nil, err
			}
			revision, err := domain.ParseRevisionNumber(cmd.Revision)
			if err != nil {
				return nil, wrapError(CodeInvalidCommand, err, "the approval names no valid revision")
			}
			hash, err := domain.ParseContentHash(cmd.ContentHash)
			if err != nil {
				return nil, wrapError(CodeInvalidCommand, err, "the approval names no valid content hash")
			}
			cover, err := domain.ParseMediaCorrelationId(cmd.CoverAsset)
			if err != nil {
				return nil, wrapError(CodeInvalidCommand, err, "the approval names no valid cover asset")
			}

			validated, err := s.media.IsCoverAssetValidated(ctx, scope, cover)
			if err != nil {
				return nil, wrapError(CodeMediaUnavailable, err, "the media gateway could not confirm the cover asset")
			}
			if !validated {
				return nil, newError(CodeCoverNotValid, "the cover asset is not a validated asset in this scope")
			}
			return a.Approve(actor, revision, hash, cover, a.Version(), s.clock.Now())
		})
}

// WithdrawApproval invalidates an approval.
func (s *Service) WithdrawApproval(ctx context.Context, tctx sk.TenantContext, cmd WithdrawApprovalCommand) (ArticleResult, error) {
	return s.mutate(ctx, tctx, cmd.AssertedTenant, cmd.ArticleId, cmd.ExpectedVersion,
		func(a *domain.Article, _ sk.DataScope) ([]domain.Event, error) {
			actor, err := person(tctx)
			if err != nil {
				return nil, err
			}
			return a.WithdrawApproval(actor, a.Version(), s.clock.Now())
		})
}

// Publish records the public act.
func (s *Service) Publish(ctx context.Context, tctx sk.TenantContext, cmd PublishCommand) (ArticleResult, error) {
	return s.mutate(ctx, tctx, cmd.AssertedTenant, cmd.ArticleId, cmd.ExpectedVersion,
		func(a *domain.Article, _ sk.DataScope) ([]domain.Event, error) {
			actor, err := person(tctx)
			if err != nil {
				return nil, err
			}
			return a.Publish(actor, cmd.PublishAt, a.Version(), s.clock.Now())
		})
}

// Archive takes an article out of circulation.
func (s *Service) Archive(ctx context.Context, tctx sk.TenantContext, cmd ArchiveCommand) (ArticleResult, error) {
	return s.mutate(ctx, tctx, cmd.AssertedTenant, cmd.ArticleId, cmd.ExpectedVersion,
		func(a *domain.Article, _ sk.DataScope) ([]domain.Event, error) {
			actor, err := person(tctx)
			if err != nil {
				return nil, err
			}
			return a.Archive(actor, a.Version(), s.clock.Now())
		})
}

// ProposeEnrichment records an advisory model proposal. It changes no editorial
// state and can never approve, publish or archive.
func (s *Service) ProposeEnrichment(ctx context.Context, tctx sk.TenantContext, cmd ProposeEnrichmentCommand) (ArticleResult, error) {
	return s.mutate(ctx, tctx, cmd.AssertedTenant, cmd.ArticleId, cmd.ExpectedVersion,
		func(a *domain.Article, _ sk.DataScope) ([]domain.Event, error) {
			if !cmd.Model.IsSet() {
				return nil, newError(CodeInvalidCommand, "an enrichment names the model that produced it")
			}
			provenance, err := domain.ModelProvenance(cmd.Model.Provider, cmd.Model.Model, cmd.Model.Mode)
			if err != nil {
				return nil, wrapError(CodeInvalidCommand, err, "model attribution is incomplete")
			}
			return a.ProposeEnrichment(provenance, cmd.Proposal, a.Version(), s.clock.Now())
		})
}

// GetArticle is the single-article query.
func (s *Service) GetArticle(ctx context.Context, tctx sk.TenantContext, assertedTenant, rawId string) (ArticleView, error) {
	scope, err := s.scopeFor(tctx, assertedTenant, GrantRead)
	if err != nil {
		return ArticleView{}, err
	}
	id, err := domain.ParseArticleId(rawId)
	if err != nil {
		return ArticleView{}, wrapError(CodeInvalidCommand, err, "the query names no valid article id")
	}
	article, err := s.articles.Load(ctx, scope, id)
	if err != nil {
		return ArticleView{}, err
	}
	if !article.Scope().Equal(scope) {
		return ArticleView{}, newError(CodeNotFound, "the loaded article does not belong to the admitted scope")
	}

	rev := article.CurrentRevision()
	view := ArticleView{
		ArticleResult: result(article),
		Headline:      rev.Headline().String(),
		Body:          rev.Body().String(),
		Locale:        rev.Locale().String(),
		CreatedAt:     article.CreatedAt(),
		UpdatedAt:     article.UpdatedAt(),
		RevisionCount: len(article.Revisions()),
	}
	if approval, ok := article.Approval(); ok {
		view.Approved = true
		view.ApprovedAt = approval.DecidedAt()
		view.CoverAsset = approval.CoverAsset().String()
	}
	if pub, ok := article.Publication(); ok {
		view.Published = true
		view.PublishedAt = pub.PublishedAt()
		view.CoverAsset = pub.CoverAsset().String()
	}
	return view, nil
}

// ListByState is the listing query. The limit is clamped here, not trusted from
// the caller, and an unset window becomes the ListWindowDays days ending on the
// day the injected clock reads.
func (s *Service) ListByState(ctx context.Context, tctx sk.TenantContext, assertedTenant, rawState string, page PageRequest) (SummaryPage, error) {
	scope, err := s.scopeFor(tctx, assertedTenant, GrantRead)
	if err != nil {
		return SummaryPage{}, err
	}
	state, err := domain.ParseEditorialState(rawState)
	if err != nil {
		return SummaryPage{}, wrapError(CodeInvalidCommand, err, "the query names no known editorial state")
	}
	if page.Limit <= 0 {
		page.Limit = DefaultPageLimit
	}
	if page.Limit > MaxPageLimit {
		page.Limit = MaxPageLimit
	}
	if page.Until.IsZero() {
		page.Until = s.clock.Now()
	}
	if page.Since.IsZero() {
		page.Since = page.Until.AddDate(0, 0, -(ListWindowDays - 1))
	}
	if _, err := page.Days(); err != nil {
		return SummaryPage{}, err
	}
	return s.articles.ListByState(ctx, scope, state, page)
}

// IsNotFound reports the not-found condition without the caller having to
// depend on how an adapter spells it.
func IsNotFound(err error) bool { return errors.Is(err, ErrNotFound) }
