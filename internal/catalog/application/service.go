package application

import (
	"context"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// MaxReclassificationScan bounds how many products one reclassification may
// move. It is the blast radius a single command can have, and it is smaller
// than the aggregate's own bound so the use case refuses before the domain has
// to.
const MaxReclassificationScan = 1000

// ImportCatalogCommand asks for a catalogue file to be imported.
//
// It names an object reference the upload flow issued, never a storage key, and
// it carries no actor: the subject comes from the verified tenant context, so
// there is no field in which a caller could nominate someone else (finding A-1).
type ImportCatalogCommand struct {
	ObjectRef string
}

// ReclassifyCommand moves every product in one category to another.
type ReclassifyCommand struct {
	From           string
	To             string
	Reason         string
	ExpectedTotal  int
	IdempotencyKey string
}

// RollbackCommand undoes one reclassification run.
type RollbackCommand struct {
	RunId  string
	Reason string
}

// Service is the Product catalog use-case surface.
type Service struct {
	products   ProductRepository
	imports    ImportRepository
	migrations MigrationRepository
	objects    ObjectValidator
	ids        IdGenerator
	clock      sk.Clock
}

// NewService wires the use cases to their ports.
func NewService(
	products ProductRepository,
	imports ImportRepository,
	migrations MigrationRepository,
	objects ObjectValidator,
	ids IdGenerator,
	clock sk.Clock,
) (*Service, error) {
	if products == nil || imports == nil || migrations == nil || objects == nil || ids == nil || clock == nil {
		return nil, newError(CodeMisconfigured, "every port is required")
	}
	return &Service{products: products, imports: imports, migrations: migrations, objects: objects, ids: ids, clock: clock}, nil
}

// admitActor establishes that a person may act for this tenant and returns the
// scope and the subject to attribute the act to.
//
// The subject is returned rather than taken from a command. That is the whole
// of the fix for finding A-1: an actor a caller could name is an actor a caller
// could impersonate, so the only source of one here is the context that
// admission issued.
func admitActor(caller sk.TenantContext, grant sk.Grant) (sk.DataScope, string, error) {
	if caller.IsZero() {
		return sk.DataScope{}, "", newError(CodeNotAdmitted, "a tenant context is required")
	}
	if err := caller.Scope().Validate(); err != nil {
		return sk.DataScope{}, "", wrapError(CodeNotAdmitted, err, "the caller's scope is not usable")
	}
	if caller.IsSystem() {
		return sk.DataScope{}, "", newError(CodeForbidden, "this is a person's act; a system actor holds no membership and no grant")
	}
	if !caller.HasGrant(grant) {
		return sk.DataScope{}, "", newError(CodeForbidden, "membership lacks %s", grant)
	}
	if caller.Subject() == "" {
		return sk.DataScope{}, "", newError(CodeNotAdmitted, "an admitted actor carries a subject")
	}
	return caller.Scope(), caller.Subject(), nil
}

// admitSystem establishes that an allowlisted service may act for this tenant.
//
// A service carries no membership and therefore no tenant grant, so asking it
// for one would refuse every scheduler the command family names. What it is
// checked for instead is that it is a system actor at all and that it holds a
// usable scope.
func admitSystem(caller sk.TenantContext) (sk.DataScope, error) {
	if caller.IsZero() {
		return sk.DataScope{}, newError(CodeNotAdmitted, "a tenant context is required")
	}
	if !caller.IsSystem() {
		return sk.DataScope{}, newError(CodeForbidden, "this step is queue-driven work, not a person's act")
	}
	if err := caller.Scope().Validate(); err != nil {
		return sk.DataScope{}, wrapError(CodeNotAdmitted, err, "the caller's scope is not usable")
	}
	return caller.Scope(), nil
}

// ImportCatalog accepts a catalogue file for import.
//
// It binds the import to the hash the validation chain settled on, so the
// worker that later reads the object can prove it read the bytes the tenant
// asked for. Nothing is parsed here: this use case accepts, it does not apply.
func (s *Service) ImportCatalog(ctx context.Context, caller sk.TenantContext, command ImportCatalogCommand) (*domain.CatalogImport, error) {
	scope, actor, err := admitActor(caller, GrantCatalogAdmin)
	if err != nil {
		return nil, err
	}
	hash, err := s.objects.Validated(ctx, scope, command.ObjectRef)
	if err != nil {
		return nil, wrapError(CodeInvalidCommand, err, "the object has not passed validation")
	}
	object, err := domain.NewObjectRef(command.ObjectRef, hash)
	if err != nil {
		return nil, wrapError(CodeInvalidCommand, err, "the object reference is not usable")
	}
	id, err := domain.ParseImportId(s.ids.NewId())
	if err != nil {
		return nil, wrapError(CodeMisconfigured, err, "the id generator produced an unusable import id")
	}

	run, events, err := domain.AcceptImport(scope, id, object, actor, s.clock.Now())
	if err != nil {
		return nil, wrapError(CodeRefused, err, "the import was refused")
	}
	if err := s.imports.Create(ctx, scope, run, events); err != nil {
		return nil, wrapError(CodeRefused, err, "the import could not be recorded")
	}
	return run, nil
}

// ApplyImport records that a worker ran an accepted import.
//
// It is the system branch: CMD-CAT-001 names services as the issuers, so an
// actor is refused here however many grants it holds, exactly as the actor
// branch refuses a service.
func (s *Service) ApplyImport(ctx context.Context, caller sk.TenantContext, id domain.ImportId, read sk.ContentHash, affected int) (*domain.CatalogImport, error) {
	scope, err := admitSystem(caller)
	if err != nil {
		return nil, err
	}
	run, err := s.loadImport(ctx, scope, id)
	if err != nil {
		return nil, err
	}
	applied, events, err := run.Apply(read, affected, run.Version(), s.clock.Now())
	if err != nil {
		return nil, wrapError(CodeRefused, err, "the import could not be applied")
	}
	if err := s.imports.Save(ctx, scope, applied, run.Version(), events); err != nil {
		return nil, wrapError(CodeRefused, err, "the import could not be saved")
	}
	return applied, nil
}

func (s *Service) loadImport(ctx context.Context, scope sk.DataScope, id domain.ImportId) (*domain.CatalogImport, error) {
	run, err := s.imports.Load(ctx, scope, id)
	if err != nil {
		return nil, wrapError(CodeNotFound, err, "no such import")
	}
	if run == nil {
		return nil, newError(CodeNotFound, "no such import")
	}
	if err := run.AssertScope(scope); err != nil {
		return nil, wrapError(CodeNotFound, err, "no such import")
	}
	return run, nil
}

// GetProduct reads one product.
//
// A product belonging to another tenant is reported as absent rather than as
// forbidden: telling a caller that a product exists but is not theirs is how a
// catalogue gets enumerated across tenants.
func (s *Service) GetProduct(ctx context.Context, caller sk.TenantContext, id domain.ProductId) (*domain.Product, error) {
	scope, _, err := admitActor(caller, GrantCatalogRead)
	if err != nil {
		return nil, err
	}
	product, err := s.products.Load(ctx, scope, id)
	if err != nil {
		return nil, wrapError(CodeNotFound, err, "no such product")
	}
	if product == nil {
		return nil, newError(CodeNotFound, "no such product")
	}
	if err := product.AssertScope(scope); err != nil {
		return nil, wrapError(CodeNotFound, err, "no such product")
	}
	return product, nil
}

// Reclassify moves every product in one category to another, as one governed
// run with the evidence a rollback needs.
//
// The caller states how many products it expects to move. A run that would move
// a different number is refused rather than applied: a bulk command written
// against a catalogue that has since changed is the case where "it did what I
// asked" and "it did what I meant" come apart, and the count is the cheapest
// way for the caller to say what it meant.
func (s *Service) Reclassify(ctx context.Context, caller sk.TenantContext, command ReclassifyCommand) (*domain.ReclassificationRun, error) {
	scope, actor, err := admitActor(caller, GrantCatalogAdmin)
	if err != nil {
		return nil, err
	}
	from, err := domain.ParseCategoryRef(command.From)
	if err != nil {
		return nil, wrapError(CodeInvalidCommand, err, "the source category is not usable")
	}
	to, err := domain.ParseCategoryRef(command.To)
	if err != nil {
		return nil, wrapError(CodeInvalidCommand, err, "the target category is not usable")
	}
	reason, err := domain.ParseReason(command.Reason)
	if err != nil {
		return nil, wrapError(CodeInvalidCommand, err, "the reason is not usable")
	}

	found, err := s.products.ListByCategory(ctx, scope, from, MaxReclassificationScan)
	if err != nil {
		return nil, wrapError(CodeRefused, err, "the catalogue could not be read")
	}
	if len(found) != command.ExpectedTotal {
		return nil, newError(CodeVersionConflict,
			"the command expected %d products in %s and found %d; the catalogue moved under it",
			command.ExpectedTotal, from, len(found))
	}
	if len(found) == 0 {
		return nil, newError(CodeInvalidCommand, "no product is in %s", from)
	}

	runId, err := domain.ParseMigrationRunId(s.ids.NewId())
	if err != nil {
		return nil, wrapError(CodeMisconfigured, err, "the id generator produced an unusable run id")
	}
	now := s.clock.Now()

	ids := make([]domain.ProductId, 0, len(found))
	for _, product := range found {
		if err := product.AssertScope(scope); err != nil {
			return nil, wrapError(CodeRefused, err, "the catalogue returned a product from another scope")
		}
		ids = append(ids, product.Id())
	}
	run, runEvents, err := domain.ApplyReclassification(scope, runId, from, to, ids, actor, reason, now)
	if err != nil {
		return nil, wrapError(CodeRefused, err, "the reclassification was refused")
	}

	// Each product is moved and stamped with the run, so the rollback can find
	// exactly what this run touched and no more.
	for _, product := range found {
		moved, events, err := product.Reclassify(to, actor, reason, product.Version(), now)
		if err != nil {
			return nil, wrapError(CodeRefused, err, "product %s could not be reclassified", product.Id())
		}
		stamped, err := moved.AttributeToRun(runId)
		if err != nil {
			return nil, wrapError(CodeRefused, err, "product %s could not be attributed to the run", product.Id())
		}
		if err := s.products.Save(ctx, scope, stamped, product.Version(), events); err != nil {
			return nil, wrapError(CodeRefused, err, "product %s could not be saved", product.Id())
		}
	}

	if err := s.migrations.Create(ctx, scope, run, runEvents); err != nil {
		return nil, wrapError(CodeRefused, err, "the run could not be recorded")
	}
	return run, nil
}

// RollbackReclassification undoes one run, restoring every product it moved.
//
// Each product is restored through RestoreCategory, which refuses unless the
// product's own evidence names this run and the value being restored. A run
// therefore cannot undo a change it did not make, even if a later run moved the
// same product somewhere else in the meantime.
func (s *Service) RollbackReclassification(ctx context.Context, caller sk.TenantContext, command RollbackCommand) (*domain.ReclassificationRun, error) {
	scope, actor, err := admitActor(caller, GrantCatalogAdmin)
	if err != nil {
		return nil, err
	}
	runId, err := domain.ParseMigrationRunId(command.RunId)
	if err != nil {
		return nil, wrapError(CodeInvalidCommand, err, "the run id is not usable")
	}
	reason, err := domain.ParseReason(command.Reason)
	if err != nil {
		return nil, wrapError(CodeInvalidCommand, err, "the reason is not usable")
	}

	run, err := s.migrations.Load(ctx, scope, runId)
	if err != nil {
		return nil, wrapError(CodeNotFound, err, "no such run")
	}
	if run == nil {
		return nil, newError(CodeNotFound, "no such run")
	}
	if err := run.AssertScope(scope); err != nil {
		return nil, wrapError(CodeNotFound, err, "no such run")
	}

	now := s.clock.Now()
	for _, id := range run.Products() {
		product, err := s.products.Load(ctx, scope, id)
		if err != nil || product == nil {
			return nil, wrapError(CodeRefused, err, "product %s could not be read back", id)
		}
		if err := product.AssertScope(scope); err != nil {
			return nil, wrapError(CodeRefused, err, "the catalogue returned a product from another scope")
		}
		restored, events, err := product.RestoreCategory(runId, run.From(), actor, reason, product.Version(), now)
		if err != nil {
			return nil, wrapError(CodeRefused, err, "product %s could not be restored", id)
		}
		if err := s.products.Save(ctx, scope, restored, product.Version(), events); err != nil {
			return nil, wrapError(CodeRefused, err, "product %s could not be saved", id)
		}
	}

	rolled, events, err := run.RollBack(actor, reason, run.Version(), now)
	if err != nil {
		return nil, wrapError(CodeRefused, err, "the run could not be rolled back")
	}
	if err := s.migrations.Save(ctx, scope, rolled, run.Version(), events); err != nil {
		return nil, wrapError(CodeRefused, err, "the run could not be saved")
	}
	return rolled, nil
}

// Now exposes the service clock for a caller that needs to reason about the
// same instant the service used.
func (s *Service) Now() time.Time { return s.clock.Now() }
