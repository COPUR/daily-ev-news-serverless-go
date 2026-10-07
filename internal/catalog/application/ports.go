package application

import (
	"context"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// ImportRepository is the authority for imports.
//
// LoadBySource is what makes an import idempotent. The same vendor file offered
// twice is the same import, and only storage can answer that atomically with
// the write that would otherwise create a duplicate.
//
// Create and Save take the aggregate together with the events it produced and
// commit them in one atomic write: the transactional outbox. Delivery is at
// least once, and consumers are idempotent; this port never promises exactly
// once. Every write also takes the fences the command was admitted under, so
// a fact the outbox renders at commit names the authority and tenant epochs
// of the transaction that made it true, not those of whichever process relays
// it later (ADR-0026 decision 8).
type ImportRepository interface {
	Load(ctx context.Context, scope sk.DataScope, id domain.ImportId) (*domain.CatalogImport, error)
	LoadBySource(ctx context.Context, scope sk.DataScope, hash sk.ContentHash) (*domain.CatalogImport, error)
	Create(ctx context.Context, scope sk.DataScope, fences sk.Epochs, imp *domain.CatalogImport, events []domain.Event) error
	Save(ctx context.Context, scope sk.DataScope, fences sk.Epochs, imp *domain.CatalogImport, expected uint64, events []domain.Event) error
	List(ctx context.Context, scope sk.DataScope, page PageRequest) (ImportPage, error)
}

// CatalogRepository is the authority for the active version pointer.
//
// SaveWithImport commits the catalogue and the import it activated in one
// write. They are two aggregates and one decision: a catalogue pointing at an
// import that storage does not record as activated is a state no reader can
// make sense of. Both writes take the admitted fences, as ImportRepository
// does, and commit the events with the catalogue.
type CatalogRepository interface {
	Load(ctx context.Context, scope sk.DataScope) (*domain.Catalog, error)
	SaveWithImport(ctx context.Context, scope sk.DataScope, fences sk.Epochs, catalog *domain.Catalog, expectedCatalog uint64,
		imp *domain.CatalogImport, expectedImport uint64, events []domain.Event) error
	Save(ctx context.Context, scope sk.DataScope, fences sk.Epochs, catalog *domain.Catalog, expected uint64, events []domain.Event) error
}

// ProductReader answers what the catalogue currently says.
//
// It reads the active version only. A reader that could name a version would
// let a caller read a draft nobody activated, which is the visibility rule the
// import aggregate exists to keep.
type ProductReader interface {
	Product(ctx context.Context, scope sk.DataScope, active domain.ImportId, id domain.ProductId) (domain.CatalogProduct, error)
	Products(ctx context.Context, scope sk.DataScope, active domain.ImportId, page PageRequest) (ProductPage, error)
}

// PageRequest bounds a listing. The limit is clamped by the service, so a
// caller cannot ask for an unbounded scan.
type PageRequest struct {
	Limit  int
	Cursor string
}

// ImportPage is one page of import summaries.
type ImportPage struct {
	Items      []ImportSummary
	NextCursor string
}

// ImportSummary is the read projection of an import. It omits the products: a
// listing is an inventory of attempts, not a way to read every catalogue.
type ImportSummary struct {
	ImportId     string
	Vendor       string
	State        string
	ChunkCount   uint32
	ChunksRead   int
	ProductCount int
	Reason       string
	Version      uint64
	Live         bool
}

// ProductPage is one page of what the catalogue says.
type ProductPage struct {
	Items      []ProductSummary
	NextCursor string
}

// ProductSummary is one product as a reader sees it, with the import that
// stated it, so provenance travels with the answer.
type ProductSummary struct {
	ProductId string
	Sku       string
	Name      string
	Vendor    string
	Category  string
	Warehouse string
	UnitCount uint32
	StatedBy  string
}

// CatalogState is where the catalogue is.
type CatalogState struct {
	ActiveImportId string
	Activations    int
	Version        uint64
}

// Preview is what a governed command will do, and the phrase required to
// confirm it.
//
// It is returned before anything changes. An operator confirms a specific
// preview, not a category of action, which is why the phrase is derived from
// the preview's own digest.
type Preview struct {
	Action        string
	Summary       string
	AffectedCount int
	Digest        string
	Confirmation  string
}
