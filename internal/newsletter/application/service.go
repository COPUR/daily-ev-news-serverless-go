package application

import (
	"context"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Listings are bounded here, not trusted from the caller.
const (
	DefaultPageLimit = 25
	MaxPageLimit     = 100
)

// The grants this context requires, from the grant register in the tenant
// access implementation plan. A read grant never implies a write grant, and
// editing never implies approving.
const (
	// GrantRead lists and reads issues and their versions.
	GrantRead sk.Grant = "newsletter:read"
	// GrantEdit drafts, revises and rolls back.
	GrantEdit sk.Grant = "newsletter:edit"
	// GrantApprove binds a name to an issue and records that it was sent.
	// Drafting and approving are deliberately separate capabilities: the whole
	// value of an approval is that someone other than the drafter can be
	// required to give it.
	GrantApprove sk.Grant = "newsletter:approve"
)

// Service is the Newsletter use-case layer. It orchestrates; the decisions live
// in the aggregate.
type Service struct {
	documents NewsletterRepository
	content   ContentStore
	clock     sk.Clock
	ids       sk.IdGenerator
}

// NewService wires the ports. Nothing request-, user- or tenant-specific is
// held here: one Service serves every tenant and the scope arrives per call.
func NewService(documents NewsletterRepository, content ContentStore, clock sk.Clock, ids sk.IdGenerator) (*Service, error) {
	switch {
	case documents == nil:
		return nil, newError(CodeMisconfigured, "the newsletter repository port is not wired")
	case content == nil:
		return nil, newError(CodeMisconfigured, "the content store port is not wired")
	case clock == nil:
		return nil, newError(CodeMisconfigured, "no clock was injected")
	case ids == nil:
		return nil, newError(CodeMisconfigured, "no id generator was injected")
	}
	return &Service{documents: documents, content: content, clock: clock, ids: ids}, nil
}

// scopeFor derives the scope for one call and checks the grant it needs. It is
// the only place a scope enters the use cases.
//
// A missing grant is refused exactly like a failed admission, so a caller
// cannot tell "you are not in this tenant" from "you are, but you lack this
// capability" and learn its own membership by comparing errors.
func (s *Service) scopeFor(tctx sk.TenantContext, asserted string, required sk.Grant) (sk.DataScope, error) {
	scope := tctx.Scope()
	if err := scope.Validate(); err != nil {
		return sk.DataScope{}, wrapError(CodeNotAdmitted, err, "the request carries no admitted tenant context")
	}
	if !scope.IsTenant() {
		return sk.DataScope{}, newError(CodeNotAdmitted, "newsletters are tenant-owned; a platform context cannot act here")
	}
	if asserted != "" {
		if err := tctx.AssertTenant(asserted); err != nil {
			return sk.DataScope{}, wrapError(CodeNotAdmitted, err, "the tenant asserted by the caller does not match the admitted tenant")
		}
	}
	// A system principal holds no membership and so no grant; its authority is
	// the service allowlist. It is still confined to the scope it names.
	if !tctx.IsSystem() && !tctx.HasGrant(required) {
		return sk.DataScope{}, newError(CodeNotAdmitted, "the admitted membership does not carry the %s grant", required)
	}
	return scope, nil
}

// person returns the admitted subject, refusing a service principal.
//
// Every decision that ends with readers receiving something passes through
// here. A machine may draft; it may not decide what is sent.
func (s *Service) person(tctx sk.TenantContext) (string, error) {
	if tctx.IsSystem() {
		return "", newError(CodeModelMayNotApprove,
			"deciding what readers receive is a person's decision; a service principal has no grant that permits it")
	}
	if tctx.Subject() == "" {
		return "", newError(CodeModelMayNotApprove,
			"this decision names the person who made it; the admitted context names nobody")
	}
	return tctx.Subject(), nil
}

// CreateNewsletter starts a document with its first version.
func (s *Service) CreateNewsletter(ctx context.Context, tctx sk.TenantContext, cmd CreateNewsletterCommand) (DocumentResult, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantEdit)
	if err != nil {
		return DocumentResult{}, err
	}
	actor, err := s.person(tctx)
	if err != nil {
		return DocumentResult{}, err
	}
	now := s.clock.Now()

	raw := cmd.NewsletterId
	if raw == "" {
		raw = "nws_" + s.ids.NewId()
	}
	id, err := domain.ParseNewsletterId(raw)
	if err != nil {
		return DocumentResult{}, wrapError(CodeInvalidCommand, err, "the command names no valid newsletter id")
	}
	title, err := domain.ParseTitle(cmd.Title)
	if err != nil {
		return DocumentResult{}, wrapError(CodeInvalidCommand, err, "the command carries no usable title")
	}
	hash, items, by, err := s.versionInputs(cmd.Body, cmd.Items, cmd.Model, actor)
	if err != nil {
		return DocumentResult{}, err
	}

	doc, events, err := domain.Draft(scope, id, title, hash, items, by, now)
	if err != nil {
		return DocumentResult{}, s.translate(err, "the newsletter was refused")
	}
	if err := s.content.Put(ctx, scope, hash, cmd.Body); err != nil {
		return DocumentResult{}, s.translate(err, "the body could not be stored")
	}
	if err := s.documents.Create(ctx, scope, tctx.Epochs(), doc, events); err != nil {
		return DocumentResult{}, s.translate(err, "the newsletter could not be recorded")
	}
	return resultOf(doc), nil
}

// AddVersion appends a new draft.
func (s *Service) AddVersion(ctx context.Context, tctx sk.TenantContext, cmd AddVersionCommand) (DocumentResult, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantEdit)
	if err != nil {
		return DocumentResult{}, err
	}
	actor, err := s.person(tctx)
	if err != nil {
		return DocumentResult{}, err
	}
	doc, err := s.load(ctx, scope, cmd.NewsletterId, cmd.ExpectedVersion)
	if err != nil {
		return DocumentResult{}, err
	}
	hash, items, by, err := s.versionInputs(cmd.Body, cmd.Items, cmd.Model, actor)
	if err != nil {
		return DocumentResult{}, err
	}

	events, err := doc.AddVersion(hash, items, by, s.clock.Now())
	if err != nil {
		return DocumentResult{}, s.translate(err, "the version was refused")
	}
	if err := s.content.Put(ctx, scope, hash, cmd.Body); err != nil {
		return DocumentResult{}, s.translate(err, "the body could not be stored")
	}
	return s.commit(ctx, tctx, scope, doc, cmd.ExpectedVersion, events)
}

// RollBack creates a new version holding what an earlier one held.
func (s *Service) RollBack(ctx context.Context, tctx sk.TenantContext, cmd RollBackCommand) (DocumentResult, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantEdit)
	if err != nil {
		return DocumentResult{}, err
	}
	actor, err := s.person(tctx)
	if err != nil {
		return DocumentResult{}, err
	}
	doc, err := s.load(ctx, scope, cmd.NewsletterId, cmd.ExpectedVersion)
	if err != nil {
		return DocumentResult{}, err
	}
	by, err := domain.ByPerson(actor)
	if err != nil {
		return DocumentResult{}, s.translate(err, "the rollback names nobody")
	}
	// A number the document does not have is the aggregate's refusal to give,
	// after its own state check, so it is handed a zero version rather than
	// the store being asked for something that cannot exist.
	var source domain.Version
	if doc.RequireVersion(cmd.ToVersion) == nil {
		if source, err = s.loadVersion(ctx, scope, doc, cmd.ToVersion); err != nil {
			return DocumentResult{}, err
		}
	}
	events, err := doc.RollBackTo(source, by, s.clock.Now())
	if err != nil {
		return DocumentResult{}, s.translate(err, "the rollback was refused")
	}
	return s.commit(ctx, tctx, scope, doc, cmd.ExpectedVersion, events)
}

// Approve binds a person's approval to one exact version.
func (s *Service) Approve(ctx context.Context, tctx sk.TenantContext, cmd ApproveCommand) (DocumentResult, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantApprove)
	if err != nil {
		return DocumentResult{}, err
	}
	actor, err := s.person(tctx)
	if err != nil {
		return DocumentResult{}, err
	}
	doc, err := s.load(ctx, scope, cmd.NewsletterId, cmd.ExpectedVersion)
	if err != nil {
		return DocumentResult{}, err
	}
	hash, err := sk.ParseContentHash(cmd.ContentHash)
	if err != nil {
		return DocumentResult{}, wrapError(CodeInvalidCommand, err, "the approval names no usable content hash")
	}
	items, err := itemsOf(cmd.Items)
	if err != nil {
		return DocumentResult{}, err
	}
	// Only the latest version can be approved, so that is the one version
	// this command reads.
	current, err := s.loadVersion(ctx, scope, doc, doc.Latest().Number())
	if err != nil {
		return DocumentResult{}, err
	}

	events, err := doc.Approve(actor, current, cmd.VersionNumber, hash, items, s.clock.Now())
	if err != nil {
		return DocumentResult{}, s.translate(err, "the approval was refused")
	}
	return s.commit(ctx, tctx, scope, doc, cmd.ExpectedVersion, events)
}

// MarkSent records that readers received the approved version.
func (s *Service) MarkSent(ctx context.Context, tctx sk.TenantContext, cmd MarkSentCommand) (DocumentResult, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantApprove)
	if err != nil {
		return DocumentResult{}, err
	}
	actor, err := s.person(tctx)
	if err != nil {
		return DocumentResult{}, err
	}
	doc, err := s.load(ctx, scope, cmd.NewsletterId, cmd.ExpectedVersion)
	if err != nil {
		return DocumentResult{}, err
	}
	events, err := doc.MarkSent(actor, s.clock.Now())
	if err != nil {
		return DocumentResult{}, s.translate(err, "the send was refused")
	}
	return s.commit(ctx, tctx, scope, doc, cmd.ExpectedVersion, events)
}

// Archive withdraws a document from use.
func (s *Service) Archive(ctx context.Context, tctx sk.TenantContext, cmd ArchiveCommand) (DocumentResult, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantEdit)
	if err != nil {
		return DocumentResult{}, err
	}
	actor, err := s.person(tctx)
	if err != nil {
		return DocumentResult{}, err
	}
	doc, err := s.load(ctx, scope, cmd.NewsletterId, cmd.ExpectedVersion)
	if err != nil {
		return DocumentResult{}, err
	}
	events, err := doc.Archive(actor, cmd.Reason, s.clock.Now())
	if err != nil {
		return DocumentResult{}, s.translate(err, "the archival was refused")
	}
	return s.commit(ctx, tctx, scope, doc, cmd.ExpectedVersion, events)
}

// GetNewsletter reads one document.
func (s *Service) GetNewsletter(ctx context.Context, tctx sk.TenantContext, assertedTenant, id string) (DocumentResult, error) {
	scope, err := s.scopeFor(tctx, assertedTenant, GrantRead)
	if err != nil {
		return DocumentResult{}, err
	}
	doc, err := s.load(ctx, scope, id, 0)
	if err != nil {
		return DocumentResult{}, err
	}
	return resultOf(doc), nil
}

// GetVersion reads one version of the history, with its body.
func (s *Service) GetVersion(ctx context.Context, tctx sk.TenantContext, assertedTenant, id string, number uint64) (VersionResult, []byte, error) {
	scope, err := s.scopeFor(tctx, assertedTenant, GrantRead)
	if err != nil {
		return VersionResult{}, nil, err
	}
	doc, err := s.load(ctx, scope, id, 0)
	if err != nil {
		return VersionResult{}, nil, err
	}
	if err := doc.RequireVersion(number); err != nil {
		return VersionResult{}, nil, s.translate(err, "this newsletter has no such version")
	}
	version, err := s.loadVersion(ctx, scope, doc, number)
	if err != nil {
		return VersionResult{}, nil, err
	}
	body, err := s.content.Get(ctx, scope, version.ContentHash())
	if err != nil {
		return VersionResult{}, nil, s.translate(err, "the body could not be read")
	}
	// The body is re-hashed on the way out. A store that returned the wrong
	// bytes would otherwise let a reader see content the approval never bound.
	if !sk.ContentHashOf(body).Equal(version.ContentHash()) {
		return VersionResult{}, nil, newError(CodeRefused,
			"the stored body does not hash to what this version records; it is not the content that was approved")
	}
	return versionResultOf(version), body, nil
}

// ListNewsletters pages a tenant's documents.
func (s *Service) ListNewsletters(ctx context.Context, tctx sk.TenantContext, assertedTenant string, page PageRequest) (DocumentPage, error) {
	scope, err := s.scopeFor(tctx, assertedTenant, GrantRead)
	if err != nil {
		return DocumentPage{}, err
	}
	out, err := s.documents.List(ctx, scope, clamp(page))
	if err != nil {
		return DocumentPage{}, s.translate(err, "the newsletters could not be listed")
	}
	return out, nil
}

// load reads a document and checks the caller's expected version against it.
//
// It also re-checks the loaded aggregate's scope. Defence in depth: even an
// adapter that returned a foreign document is refused here.
func (s *Service) load(ctx context.Context, scope sk.DataScope, rawId string, expected uint64) (*domain.NewsletterDocument, error) {
	id, err := domain.ParseNewsletterId(rawId)
	if err != nil {
		return nil, wrapError(CodeInvalidCommand, err, "the request names no valid newsletter id")
	}
	doc, err := s.documents.Load(ctx, scope, id)
	if err != nil {
		return nil, s.translate(err, "the newsletter could not be read")
	}
	if !doc.Scope().Equal(scope) {
		return nil, newError(CodeNotAdmitted, "the stored newsletter belongs to a different scope than the request")
	}
	if expected != 0 && doc.Version() != expected {
		return nil, newError(CodeVersionConflict,
			"the newsletter moved on since it was read; re-read it and decide again")
	}
	return doc, nil
}

// loadVersion reads one version of a loaded document and checks it is the one
// asked for, so a store that answered with another version is refused rather
// than compared against.
func (s *Service) loadVersion(ctx context.Context, scope sk.DataScope, doc *domain.NewsletterDocument, number uint64) (domain.Version, error) {
	version, err := s.documents.LoadVersion(ctx, scope, doc.Id(), number)
	if err != nil {
		return domain.Version{}, s.translate(err, "the version could not be read")
	}
	if version.Number() != number {
		return domain.Version{}, newError(CodeRefused, "the stored version is not the one that was asked for")
	}
	return version, nil
}

func (s *Service) commit(ctx context.Context, tctx sk.TenantContext, scope sk.DataScope, doc *domain.NewsletterDocument, expected uint64, events []domain.Event) (DocumentResult, error) {
	if expected == 0 {
		// A change is one step of the aggregate however many facts it
		// produces: a new version after approval is two facts of one step.
		expected = doc.Version() - 1
	}
	if err := s.documents.Save(ctx, scope, tctx.Epochs(), doc, expected, events); err != nil {
		return DocumentResult{}, s.translate(err, "the change could not be recorded")
	}
	return resultOf(doc), nil
}

// versionInputs validates a body and its items and hashes the body here, so the
// hash is taken at the moment of writing rather than supplied by a caller.
func (s *Service) versionInputs(body []byte, in []ItemInput, model, actor string) (sk.ContentHash, []domain.ItemRef, domain.Authorship, error) {
	if len(body) == 0 {
		return sk.ContentHash{}, nil, domain.Authorship{}, newError(CodeInvalidCommand, "a newsletter version carries a body")
	}
	if len(body) > MaxBodyBytes {
		return sk.ContentHash{}, nil, domain.Authorship{}, newError(CodeInvalidCommand,
			"a newsletter version is at most %d bytes", MaxBodyBytes)
	}
	items, err := itemsOf(in)
	if err != nil {
		return sk.ContentHash{}, nil, domain.Authorship{}, err
	}
	var by domain.Authorship
	if model != "" {
		by, err = domain.ByModel(model, actor)
	} else {
		by, err = domain.ByPerson(actor)
	}
	if err != nil {
		return sk.ContentHash{}, nil, domain.Authorship{}, wrapError(CodeInvalidCommand, err, "the authorship of this version is not recordable")
	}
	return sk.ContentHashOf(body), items, by, nil
}

func itemsOf(in []ItemInput) ([]domain.ItemRef, error) {
	items := make([]domain.ItemRef, 0, len(in))
	for _, raw := range in {
		ref, err := domain.NewItemRef(raw.ArticleId, raw.Revision)
		if err != nil {
			return nil, wrapError(CodeInvalidCommand, err, "the command names an item that is not an article at a revision")
		}
		items = append(items, ref)
	}
	return items, nil
}

func clamp(page PageRequest) PageRequest {
	if page.Limit <= 0 {
		page.Limit = DefaultPageLimit
	}
	if page.Limit > MaxPageLimit {
		page.Limit = MaxPageLimit
	}
	return page
}

func resultOf(doc *domain.NewsletterDocument) DocumentResult {
	latest := doc.Latest()
	return DocumentResult{
		Id: doc.Id().String(), Title: doc.Title().String(), State: doc.State().String(),
		LatestVersion: latest.Number(), LatestHash: latest.ContentHash().String(),
		VersionCount:    doc.VersionCount(),
		ApprovedVersion: doc.Approval().VersionNumber(), ApprovedBy: doc.Approval().ApprovedBy(),
		Version: doc.Version(),
	}
}

func versionResultOf(v domain.Version) VersionResult {
	items := make([]ItemResult, 0, v.ItemCount())
	for _, item := range v.Items() {
		items = append(items, ItemResult{ArticleId: item.ArticleId(), Revision: item.Revision()})
	}
	return VersionResult{
		Number: v.Number(), Hash: v.ContentHash().String(), Items: items,
		Actor: v.Authorship().Actor(), Model: v.Authorship().Model(),
		ByModel: v.Authorship().ByModel(), DerivedFrom: v.DerivedFrom(),
	}
}

// translate turns a domain refusal or a port failure into a use-case error. A
// refusal keeps its reason; anything else becomes a generic refusal rather than
// leaking a storage detail to a caller.
func (s *Service) translate(err error, detail string) error {
	var applicationError *Error
	if asError(err, &applicationError) {
		return err
	}
	var domainError *domain.Error
	if asDomainError(err, &domainError) {
		switch domainError.Code {
		case domain.CodeModelMayNotApprove:
			return wrapError(CodeModelMayNotApprove, err, "%s", detail)
		case domain.CodeVersionConflict, domain.CodeApprovalStale, domain.CodeIllegalTransition, domain.CodeVersionImmutable:
			// Each of these means the document moved on since the caller read
			// it. A caller retrying a stale intent deserves a conflict rather
			// than a generic refusal.
			return wrapError(CodeVersionConflict, err, "%s", detail)
		case domain.CodeInvalidScope:
			return wrapError(CodeNotAdmitted, err, "%s", detail)
		default:
			return wrapError(CodeRefused, err, "%s", detail)
		}
	}
	return wrapError(CodeRefused, err, "%s", detail)
}
