package application

import (
	"context"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Grants this context requires. They follow the kernel's
// `<context>:<capability>` grammar and match the operation inventory: reading
// the catalogue and administering it are separate capabilities, because the
// people who look up a product are not the people who rewrite a category.
const (
	GrantCatalogRead  sk.Grant = "catalog:read"
	GrantCatalogAdmin sk.Grant = "catalog:admin"
)

// CommandFamilyCatalogImport is CMD-CAT-001, the command family a system actor
// must be allowlisted for to drive an import to completion.
const CommandFamilyCatalogImport = "CMD-CAT-001"

// ProductRepository is the authority for products.
//
// Create and Save take the aggregate together with the events it produced and
// commit them in one atomic write: the decision and the fact that announces it
// cannot diverge, because there is no second write to fail. Delivery is at
// least once and consumers are idempotent; this port never promises otherwise.
type ProductRepository interface {
	Load(ctx context.Context, scope sk.DataScope, id domain.ProductId) (*domain.Product, error)
	Create(ctx context.Context, scope sk.DataScope, product *domain.Product, events []domain.Event) error
	Save(ctx context.Context, scope sk.DataScope, product *domain.Product, expected uint64, events []domain.Event) error
	// ListByCategory returns the products in one category. It takes the scope
	// explicitly and returns only that tenant's rows; a reclassification uses it
	// to find what it is about to move.
	ListByCategory(ctx context.Context, scope sk.DataScope, category domain.ReferenceRef, limit int) ([]*domain.Product, error)
}

// ImportRepository is the authority for import runs.
type ImportRepository interface {
	Load(ctx context.Context, scope sk.DataScope, id domain.ImportId) (*domain.CatalogImport, error)
	Create(ctx context.Context, scope sk.DataScope, run *domain.CatalogImport, events []domain.Event) error
	Save(ctx context.Context, scope sk.DataScope, run *domain.CatalogImport, expected uint64, events []domain.Event) error
}

// MigrationRepository is the authority for reclassification runs.
type MigrationRepository interface {
	Load(ctx context.Context, scope sk.DataScope, id domain.MigrationRunId) (*domain.ReclassificationRun, error)
	Create(ctx context.Context, scope sk.DataScope, run *domain.ReclassificationRun, events []domain.Event) error
	Save(ctx context.Context, scope sk.DataScope, run *domain.ReclassificationRun, expected uint64, events []domain.Event) error
}

// ObjectValidator answers whether an uploaded object has passed the platform's
// validation chain and what hash it settled on.
//
// The catalogue never reads the bytes itself and never names a storage key. It
// asks this port about a reference the upload flow issued, and the hash that
// comes back is what the import is bound to.
type ObjectValidator interface {
	// Validated returns the accepted content hash for an object reference, and
	// ErrNotFound when the object is unknown or has not passed validation.
	Validated(ctx context.Context, scope sk.DataScope, objectRef string) (sk.ContentHash, error)
}

// IdGenerator mints the opaque identifiers this context assigns.
//
// It is a port because an identifier has to be predictable in a test and
// unguessable in production, and those are different implementations.
type IdGenerator interface {
	NewId() string
}
