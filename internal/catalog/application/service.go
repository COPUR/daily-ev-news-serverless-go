package application

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Listings are bounded here, not trusted from the caller.
const (
	DefaultPageLimit = 25
	MaxPageLimit     = 100
)

// The grants this context requires, from the grant register in the tenant
// access implementation plan.
const (
	// GrantRead reads what the catalogue says.
	GrantRead sk.Grant = "catalog:read"
	// GrantAdmin loads a file, activates a version, reclassifies and rolls back.
	GrantAdmin sk.Grant = "catalog:admin"
)

// Service is the Product catalog use-case layer.
type Service struct {
	imports  ImportRepository
	catalogs CatalogRepository
	products ProductReader
	clock    sk.Clock
	ids      sk.IdGenerator
}

// NewService wires the ports.
func NewService(imports ImportRepository, catalogs CatalogRepository, products ProductReader, clock sk.Clock, ids sk.IdGenerator) (*Service, error) {
	switch {
	case imports == nil:
		return nil, newError(CodeMisconfigured, "the import repository port is not wired")
	case catalogs == nil:
		return nil, newError(CodeMisconfigured, "the catalogue repository port is not wired")
	case products == nil:
		return nil, newError(CodeMisconfigured, "the product reader port is not wired")
	case clock == nil:
		return nil, newError(CodeMisconfigured, "no clock was injected")
	case ids == nil:
		return nil, newError(CodeMisconfigured, "no id generator was injected")
	}
	return &Service{imports: imports, catalogs: catalogs, products: products, clock: clock, ids: ids}, nil
}

// scopeFor derives the scope for one call and checks the grant it needs.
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
		return sk.DataScope{}, newError(CodeNotAdmitted, "a product catalogue is tenant-owned; a platform context cannot act here")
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

// operator returns the admitted subject, refusing a service principal.
//
// Activating a catalogue, reclassifying it and rolling it back all change what
// every reader sees. A worker doing that unattended is how a bad vendor file
// becomes everybody's problem at three in the morning.
func (s *Service) operator(tctx sk.TenantContext) (string, error) {
	if tctx.IsSystem() {
		return "", newError(CodeNotAdmitted,
			"changing what the catalogue says is a person's decision; a service principal has no grant that permits it")
	}
	if tctx.Subject() == "" {
		return "", newError(CodeNotAdmitted, "this decision names the person who made it; the admitted context names nobody")
	}
	return tctx.Subject(), nil
}

// RequestImport offers a vendor file, or returns the import an earlier
// identical offer already created.
func (s *Service) RequestImport(ctx context.Context, tctx sk.TenantContext, cmd RequestImportCommand) (ImportSummary, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantAdmin)
	if err != nil {
		return ImportSummary{}, err
	}
	actor, err := s.operator(tctx)
	if err != nil {
		return ImportSummary{}, err
	}
	hash, err := sk.ParseContentHash(cmd.SourceHash)
	if err != nil {
		return ImportSummary{}, wrapError(CodeInvalidCommand, err, "the command carries no usable source hash")
	}

	if existing, err := s.imports.LoadBySource(ctx, scope, hash); err == nil {
		return summaryOf(existing, domain.ImportId{}), nil
	} else if !IsNotFound(err) {
		return ImportSummary{}, s.translate(err, "the import could not be read")
	}

	vendor, err := domain.ParseReference(cmd.Vendor)
	if err != nil {
		return ImportSummary{}, wrapError(CodeInvalidCommand, err, "the command names no usable vendor")
	}
	raw := cmd.ImportId
	if raw == "" {
		raw = "imp_" + s.ids.NewId()
	}
	id, err := domain.ParseImportId(raw)
	if err != nil {
		return ImportSummary{}, wrapError(CodeInvalidCommand, err, "the command names no valid import id")
	}

	imp, events, err := domain.RequestImport(scope, id, hash, vendor, cmd.ChunkCount, actor, s.clock.Now())
	if err != nil {
		return ImportSummary{}, s.translate(err, "the import was refused")
	}
	err = s.imports.Create(ctx, scope, tctx.Epochs(), imp, events)
	if err == nil {
		return summaryOf(imp, domain.ImportId{}), nil
	}
	if !errors.Is(err, ErrAlreadyExists) {
		return ImportSummary{}, s.translate(err, "the import could not be recorded")
	}
	existing, loadErr := s.imports.LoadBySource(ctx, scope, hash)
	if loadErr != nil {
		return ImportSummary{}, s.translate(loadErr, "the import could not be read")
	}
	return summaryOf(existing, domain.ImportId{}), nil
}

// ReadChunk records one part of an import file.
func (s *Service) ReadChunk(ctx context.Context, tctx sk.TenantContext, cmd ReadChunkCommand) (ImportSummary, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantAdmin)
	if err != nil {
		return ImportSummary{}, err
	}
	imp, err := s.loadImport(ctx, scope, cmd.ImportId, cmd.ExpectedVersion)
	if err != nil {
		return ImportSummary{}, err
	}
	products, err := productsOf(cmd.Products, imp.Id(), cmd.Chunk)
	if err != nil {
		return ImportSummary{}, err
	}
	chunkHash, err := sk.ParseContentHash(cmd.ChunkHash)
	if err != nil {
		return ImportSummary{}, wrapError(CodeInvalidCommand, err,
			"the command carries no usable digest for the bytes this chunk was read from")
	}
	expected := imp.Version()
	events, err := imp.ReadChunk(cmd.Chunk, products, chunkHash, s.clock.Now())
	if err != nil {
		return ImportSummary{}, s.translate(err, "the chunk was refused")
	}
	if err := s.imports.Save(ctx, scope, tctx.Epochs(), imp, expected, events); err != nil {
		return ImportSummary{}, s.translate(err, "the chunk could not be recorded")
	}
	return summaryOf(imp, domain.ImportId{}), nil
}

// FailChunk records one part that could not be read.
func (s *Service) FailChunk(ctx context.Context, tctx sk.TenantContext, cmd FailChunkCommand) (ImportSummary, error) {
	return s.mutateImport(ctx, tctx, ImportCommand{
		AssertedTenant: cmd.AssertedTenant, ImportId: cmd.ImportId, ExpectedVersion: cmd.ExpectedVersion,
	}, func(imp *domain.CatalogImport) ([]domain.Event, error) {
		return imp.FailChunk(cmd.Chunk, cmd.Problem, s.clock.Now())
	})
}

// ValidateImport declares a file complete and well formed.
func (s *Service) ValidateImport(ctx context.Context, tctx sk.TenantContext, cmd ImportCommand) (ImportSummary, error) {
	return s.mutateImport(ctx, tctx, cmd, func(imp *domain.CatalogImport) ([]domain.Event, error) {
		return imp.MarkValidated(s.clock.Now())
	})
}

// RejectImport stops an import for a recorded reason.
func (s *Service) RejectImport(ctx context.Context, tctx sk.TenantContext, cmd ImportCommand) (ImportSummary, error) {
	return s.mutateImport(ctx, tctx, cmd, func(imp *domain.CatalogImport) ([]domain.Event, error) {
		return imp.Reject(cmd.Reason, s.clock.Now())
	})
}

// ActivateImport makes a validated import the live catalogue.
//
// The catalogue and the import commit together. They are two aggregates and one
// decision: a catalogue pointing at an import that storage does not record as
// activated is a state no reader can make sense of.
func (s *Service) ActivateImport(ctx context.Context, tctx sk.TenantContext, cmd ImportCommand) (CatalogState, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantAdmin)
	if err != nil {
		return CatalogState{}, err
	}
	actor, err := s.operator(tctx)
	if err != nil {
		return CatalogState{}, err
	}
	imp, err := s.loadImport(ctx, scope, cmd.ImportId, cmd.ExpectedVersion)
	if err != nil {
		return CatalogState{}, err
	}
	catalog, err := s.loadCatalog(ctx, scope)
	if err != nil {
		return CatalogState{}, err
	}
	expectedCatalog, expectedImport := catalog.Version(), imp.Version()

	events, err := catalog.Activate(imp, actor, s.clock.Now())
	if err != nil {
		return CatalogState{}, s.translate(err, "the activation was refused")
	}
	if err := s.catalogs.SaveWithImport(ctx, scope, tctx.Epochs(), catalog, expectedCatalog, imp, expectedImport, events); err != nil {
		return CatalogState{}, s.translate(err, "the activation could not be recorded")
	}
	return catalogStateOf(catalog), nil
}

// RollBack returns the catalogue to a version that was live before.
//
// With no confirmation it previews and changes nothing. The preview's digest
// covers the exact versions involved, so a confirmation cannot be replayed once
// the catalogue has moved on.
func (s *Service) RollBack(ctx context.Context, tctx sk.TenantContext, cmd RollBackCommand) (Preview, CatalogState, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantAdmin)
	if err != nil {
		return Preview{}, CatalogState{}, err
	}
	actor, err := s.operator(tctx)
	if err != nil {
		return Preview{}, CatalogState{}, err
	}
	if cmd.Reason == "" {
		return Preview{}, CatalogState{}, newError(CodeInvalidCommand, "a rollback records why")
	}
	target, err := domain.ParseImportId(cmd.To)
	if err != nil {
		return Preview{}, CatalogState{}, wrapError(CodeInvalidCommand, err, "the command names no valid version to return to")
	}
	catalog, err := s.loadCatalog(ctx, scope)
	if err != nil {
		return Preview{}, CatalogState{}, err
	}

	preview, phrase, err := previewFor("rollback",
		fmt.Sprintf("return the catalogue from %s to %s", catalog.Active(), target), 1,
		catalog.Active().String()+">"+target.String())
	if err != nil {
		return Preview{}, CatalogState{}, err
	}
	if cmd.Confirmation == "" {
		return preview, catalogStateOf(catalog), nil
	}
	if err := confirm(phrase, cmd.Confirmation); err != nil {
		return preview, CatalogState{}, err
	}

	expected := catalog.Version()
	events, err := catalog.RollBackTo(target, actor, cmd.Reason, s.clock.Now())
	if err != nil {
		return preview, CatalogState{}, s.translate(err, "the rollback was refused")
	}
	if err := s.catalogs.Save(ctx, scope, tctx.Epochs(), catalog, expected, events); err != nil {
		return preview, CatalogState{}, s.translate(err, "the rollback could not be recorded")
	}
	return preview, catalogStateOf(catalog), nil
}

// Reclassify moves every product in one category to another.
//
// It builds a new import derived from the live one and leaves it validated but
// not activated. Someone still has to activate it, which means a migration is
// two decisions rather than one, and the version it came from is untouched and
// still a rollback target.
func (s *Service) Reclassify(ctx context.Context, tctx sk.TenantContext, cmd ReclassifyCommand) (Preview, ImportSummary, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantAdmin)
	if err != nil {
		return Preview{}, ImportSummary{}, err
	}
	actor, err := s.operator(tctx)
	if err != nil {
		return Preview{}, ImportSummary{}, err
	}
	if cmd.Reason == "" {
		return Preview{}, ImportSummary{}, newError(CodeInvalidCommand, "a reclassification records why")
	}
	from, err := domain.ParseReference(cmd.From)
	if err != nil {
		return Preview{}, ImportSummary{}, wrapError(CodeInvalidCommand, err, "the command names no usable category to move from")
	}
	to, err := domain.ParseReference(cmd.To)
	if err != nil {
		return Preview{}, ImportSummary{}, wrapError(CodeInvalidCommand, err, "the command names no usable category to move to")
	}
	if from.Equal(to) {
		return Preview{}, ImportSummary{}, newError(CodeInvalidCommand, "a reclassification moves products between two different categories")
	}

	catalog, err := s.loadCatalog(ctx, scope)
	if err != nil {
		return Preview{}, ImportSummary{}, err
	}
	if catalog.Active().IsZero() {
		return Preview{}, ImportSummary{}, newError(CodeRefused, "a catalogue with no live version has nothing to reclassify")
	}
	live, err := s.imports.Load(ctx, scope, catalog.Active())
	if err != nil {
		return Preview{}, ImportSummary{}, s.translate(err, "the live version could not be read")
	}

	affected := 0
	for _, p := range live.Products() {
		if p.Category().Equal(from) {
			affected++
		}
	}
	preview, phrase, err := previewFor("reclassify",
		fmt.Sprintf("move %d products from %s to %s in version %s", affected, from, to, live.Id()),
		affected, live.Id().String()+":"+from.String()+">"+to.String())
	if err != nil {
		return Preview{}, ImportSummary{}, err
	}
	if cmd.Confirmation == "" {
		return preview, summaryOf(live, catalog.Active()), nil
	}
	if err := confirm(phrase, cmd.Confirmation); err != nil {
		return preview, ImportSummary{}, err
	}
	if affected == 0 {
		return preview, ImportSummary{}, newError(CodeRefused,
			"no product in the live version is in that category, so this migration would change nothing")
	}

	_, summary, err := s.deriveReclassified(ctx, scope, tctx.Epochs(), live, from, to, cmd.ImportId, actor)
	if err != nil {
		return preview, ImportSummary{}, err
	}
	return preview, summary, nil
}

// deriveReclassified builds the superseding import and stores it validated,
// under the fences the command was admitted with.
func (s *Service) deriveReclassified(ctx context.Context, scope sk.DataScope, fences sk.Epochs, live *domain.CatalogImport,
	from, to domain.Reference, rawId, actor string) (*domain.CatalogImport, ImportSummary, error) {
	now := s.clock.Now()
	raw := rawId
	if raw == "" {
		raw = "imp_" + s.ids.NewId()
	}
	id, err := domain.ParseImportId(raw)
	if err != nil {
		return nil, ImportSummary{}, wrapError(CodeInvalidCommand, err, "the command names no valid import id")
	}
	// A derived import read no file, so there are no bytes to digest. Its one
	// chunk's digest names exactly what produced it — the version it came from
	// and the move — and its source digest is built from that by the same rule
	// a file's is, so the check in requireComplete asks one question of every
	// import rather than exempting these. Two identical migrations remain one
	// import, because the same origin and move give the same digest.
	chunkHash := sk.ContentHashOf([]byte("reclassify:" + live.Id().String() + ":" + from.String() + ">" + to.String()))
	sourceHash := domain.SourceDigestOf([]domain.ChunkDigest{{Number: 1, Digest: chunkHash}})

	derived, events, err := domain.RequestImport(scope, id, sourceHash, live.Vendor(), 1, actor, now)
	if err != nil {
		return nil, ImportSummary{}, s.translate(err, "the derived import was refused")
	}
	if err := derived.DerivedFrom(live.Id()); err != nil {
		return nil, ImportSummary{}, s.translate(err, "the derived import could not name what it supersedes")
	}

	restated := make([]domain.CatalogProduct, 0, live.ProductCount())
	for _, p := range live.Products() {
		if !p.Category().Equal(from) {
			moved, err := p.WithCategory(p.Category(), derived.Id(), 1)
			if err != nil {
				return nil, ImportSummary{}, s.translate(err, "a product could not be restated")
			}
			restated = append(restated, moved)
			continue
		}
		moved, err := p.WithCategory(to, derived.Id(), 1)
		if err != nil {
			return nil, ImportSummary{}, s.translate(err, "a product could not be reclassified")
		}
		restated = append(restated, moved)
	}
	sort.Slice(restated, func(i, j int) bool { return restated[i].Sku().String() < restated[j].Sku().String() })

	readEvents, err := derived.ReadChunk(1, restated, chunkHash, now)
	if err != nil {
		return nil, ImportSummary{}, s.translate(err, "the derived import could not be assembled")
	}
	validateEvents, err := derived.MarkValidated(now)
	if err != nil {
		return nil, ImportSummary{}, s.translate(err, "the derived import did not validate")
	}
	all := append(append(events, readEvents...), validateEvents...)
	if err := s.imports.Create(ctx, scope, fences, derived, all); err != nil {
		if errors.Is(err, ErrAlreadyExists) {
			existing, loadErr := s.imports.LoadBySource(ctx, scope, sourceHash)
			if loadErr != nil {
				return nil, ImportSummary{}, s.translate(loadErr, "the derived import could not be read")
			}
			return existing, summaryOf(existing, domain.ImportId{}), nil
		}
		return nil, ImportSummary{}, s.translate(err, "the derived import could not be recorded")
	}
	return derived, summaryOf(derived, domain.ImportId{}), nil
}

// GetProduct reads one product from the live version.
func (s *Service) GetProduct(ctx context.Context, tctx sk.TenantContext, assertedTenant, productId string) (ProductSummary, error) {
	scope, err := s.scopeFor(tctx, assertedTenant, GrantRead)
	if err != nil {
		return ProductSummary{}, err
	}
	id, err := domain.ParseProductId(productId)
	if err != nil {
		return ProductSummary{}, wrapError(CodeInvalidCommand, err, "the request names no valid product id")
	}
	active, err := s.activeVersion(ctx, scope)
	if err != nil {
		return ProductSummary{}, err
	}
	product, err := s.products.Product(ctx, scope, active, id)
	if err != nil {
		return ProductSummary{}, s.translate(err, "the product could not be read")
	}
	return productSummaryOf(product), nil
}

// ListProducts pages what the catalogue currently says.
func (s *Service) ListProducts(ctx context.Context, tctx sk.TenantContext, assertedTenant string, page PageRequest) (ProductPage, error) {
	scope, err := s.scopeFor(tctx, assertedTenant, GrantRead)
	if err != nil {
		return ProductPage{}, err
	}
	active, err := s.activeVersion(ctx, scope)
	if err != nil {
		return ProductPage{}, err
	}
	out, err := s.products.Products(ctx, scope, active, clamp(page))
	if err != nil {
		return ProductPage{}, s.translate(err, "the catalogue could not be listed")
	}
	return out, nil
}

// ListImports pages a tenant's imports.
func (s *Service) ListImports(ctx context.Context, tctx sk.TenantContext, assertedTenant string, page PageRequest) (ImportPage, error) {
	scope, err := s.scopeFor(tctx, assertedTenant, GrantRead)
	if err != nil {
		return ImportPage{}, err
	}
	out, err := s.imports.List(ctx, scope, clamp(page))
	if err != nil {
		return ImportPage{}, s.translate(err, "the imports could not be listed")
	}
	return out, nil
}

// GetCatalogState reports where the catalogue is.
func (s *Service) GetCatalogState(ctx context.Context, tctx sk.TenantContext, assertedTenant string) (CatalogState, error) {
	scope, err := s.scopeFor(tctx, assertedTenant, GrantRead)
	if err != nil {
		return CatalogState{}, err
	}
	catalog, err := s.loadCatalog(ctx, scope)
	if err != nil {
		return CatalogState{}, err
	}
	return catalogStateOf(catalog), nil
}

// activeVersion refuses a read against a catalogue nobody has activated, rather
// than returning an empty page that reads as "no products".
func (s *Service) activeVersion(ctx context.Context, scope sk.DataScope) (domain.ImportId, error) {
	catalog, err := s.loadCatalog(ctx, scope)
	if err != nil {
		return domain.ImportId{}, err
	}
	if catalog.Active().IsZero() {
		return domain.ImportId{}, newError(CodeNotFound,
			"this catalogue has no live version; nothing has been activated")
	}
	return catalog.Active(), nil
}

func (s *Service) mutateImport(ctx context.Context, tctx sk.TenantContext, cmd ImportCommand,
	apply func(*domain.CatalogImport) ([]domain.Event, error)) (ImportSummary, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantAdmin)
	if err != nil {
		return ImportSummary{}, err
	}
	imp, err := s.loadImport(ctx, scope, cmd.ImportId, cmd.ExpectedVersion)
	if err != nil {
		return ImportSummary{}, err
	}
	expected := imp.Version()
	events, err := apply(imp)
	if err != nil {
		return ImportSummary{}, s.translate(err, "the command was refused")
	}
	if err := s.imports.Save(ctx, scope, tctx.Epochs(), imp, expected, events); err != nil {
		return ImportSummary{}, s.translate(err, "the change could not be recorded")
	}
	return summaryOf(imp, domain.ImportId{}), nil
}

func (s *Service) loadImport(ctx context.Context, scope sk.DataScope, rawId string, expected uint64) (*domain.CatalogImport, error) {
	id, err := domain.ParseImportId(rawId)
	if err != nil {
		return nil, wrapError(CodeInvalidCommand, err, "the request names no valid import id")
	}
	imp, err := s.imports.Load(ctx, scope, id)
	if err != nil {
		return nil, s.translate(err, "the import could not be read")
	}
	if !imp.Scope().Equal(scope) {
		return nil, newError(CodeNotAdmitted, "the stored import belongs to a different scope than the request")
	}
	if expected != 0 && imp.Version() != expected {
		return nil, newError(CodeVersionConflict, "the import moved on since it was read; re-read it and decide again")
	}
	return imp, nil
}

// loadCatalog reads a tenant's catalogue, creating an empty one the first time.
// A tenant has exactly one, so an absent row is a catalogue nobody has used
// rather than a missing aggregate.
func (s *Service) loadCatalog(ctx context.Context, scope sk.DataScope) (*domain.Catalog, error) {
	catalog, err := s.catalogs.Load(ctx, scope)
	if err == nil {
		if !catalog.Scope().Equal(scope) {
			return nil, newError(CodeNotAdmitted, "the stored catalogue belongs to a different scope than the request")
		}
		return catalog, nil
	}
	if !IsNotFound(err) {
		return nil, s.translate(err, "the catalogue could not be read")
	}
	fresh, err := domain.NewCatalog(scope, s.clock.Now())
	if err != nil {
		return nil, s.translate(err, "a catalogue could not be started")
	}
	return fresh, nil
}

// previewFor derives what a governed command will do and the phrase confirming
// it requires.
//
// The phrase comes from a digest of the material the command acts on, so a
// confirmation cannot be reused for a different change, nor replayed once the
// catalogue has moved on and the material differs.
func previewFor(action, summary string, affected int, material string) (Preview, domain.ConfirmationPhrase, error) {
	digest := sk.ContentHashOf([]byte(action + ":" + material))
	phrase, err := domain.ConfirmationFor(action, digest)
	if err != nil {
		return Preview{}, domain.ConfirmationPhrase{}, wrapError(CodeInvalidCommand, err, "the command could not be previewed")
	}
	return Preview{
		Action: action, Summary: summary, AffectedCount: affected,
		Digest: digest.String(), Confirmation: phrase.String(),
	}, phrase, nil
}

// confirm checks what an operator typed against the phrase this exact change
// requires. The comparison is the domain's, so the trimming rule lives in one
// place rather than at every call site.
func confirm(phrase domain.ConfirmationPhrase, typed string) error {
	if !phrase.Matches(typed) {
		return newError(CodeConfirmationRequired,
			"the confirmation does not match this change; re-read the preview and confirm the phrase it names")
	}
	return nil
}

func productsOf(in []ProductInput, importId domain.ImportId, chunk uint32) ([]domain.CatalogProduct, error) {
	out := make([]domain.CatalogProduct, 0, len(in))
	for _, raw := range in {
		sku, err := domain.ParseSku(raw.Sku)
		if err != nil {
			return nil, wrapError(CodeInvalidCommand, err, "a product carries no usable vendor key")
		}
		name, err := domain.ParseName(raw.Name)
		if err != nil {
			return nil, wrapError(CodeInvalidCommand, err, "a product carries no usable name")
		}
		vendor, err := domain.ParseReference(raw.Vendor)
		if err != nil {
			return nil, wrapError(CodeInvalidCommand, err, "a product names no usable vendor")
		}
		var category, warehouse domain.Reference
		if raw.Category != "" {
			if category, err = domain.ParseReference(raw.Category); err != nil {
				return nil, wrapError(CodeInvalidCommand, err, "a product names no usable category")
			}
		}
		if raw.Warehouse != "" {
			if warehouse, err = domain.ParseReference(raw.Warehouse); err != nil {
				return nil, wrapError(CodeInvalidCommand, err, "a product names no usable warehouse")
			}
		}
		product, err := domain.NewProduct(sku, name, vendor, category, warehouse, raw.UnitCount, importId, chunk)
		if err != nil {
			return nil, wrapError(CodeInvalidCommand, err, "a product is not well formed")
		}
		out = append(out, product)
	}
	return out, nil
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

func summaryOf(imp *domain.CatalogImport, active domain.ImportId) ImportSummary {
	return ImportSummary{
		ImportId: imp.Id().String(), Vendor: imp.Vendor().String(), State: imp.State().String(),
		ChunkCount: imp.ChunkCount(), ChunksRead: len(imp.Chunks()), ProductCount: imp.ProductCount(),
		Reason: imp.Reason(), Version: imp.Version(), Live: imp.Id().Equal(active),
	}
}

func productSummaryOf(p domain.CatalogProduct) ProductSummary {
	return ProductSummary{
		ProductId: p.Id().String(), Sku: p.Sku().String(), Name: p.Name().String(),
		Vendor: p.Vendor().String(), Category: p.Category().String(), Warehouse: p.Warehouse().String(),
		UnitCount: p.UnitCount(), StatedBy: p.ImportId().String(),
	}
}

func catalogStateOf(c *domain.Catalog) CatalogState {
	return CatalogState{
		ActiveImportId: c.Active().String(), Activations: len(c.History()), Version: c.Version(),
	}
}

// translate turns a domain refusal or a port failure into a use-case error.
func (s *Service) translate(err error, detail string) error {
	var applicationError *Error
	if asError(err, &applicationError) {
		return err
	}
	var domainError *domain.Error
	if asDomainError(err, &domainError) {
		switch domainError.Code {
		case domain.CodeVersionConflict, domain.CodeIllegalTransition, domain.CodeImmutableVersion, domain.CodeDuplicateChunk:
			// Each means the aggregate moved on since the caller read it, so a
			// caller retrying a stale intent deserves a conflict.
			return wrapError(CodeVersionConflict, err, "%s", detail)
		case domain.CodeInvalidScope:
			return wrapError(CodeNotAdmitted, err, "%s", detail)
		default:
			return wrapError(CodeRefused, err, "%s", detail)
		}
	}
	return wrapError(CodeRefused, err, "%s", detail)
}
