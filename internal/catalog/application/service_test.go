package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func newService(t *testing.T, imports application.ImportRepository, catalogs application.CatalogRepository, products application.ProductReader) *application.Service {
	t.Helper()
	svc, err := application.NewService(imports, catalogs, products, sk.NewFixedClock(time.Now()), sk.NewSequentialIdGenerator())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return svc
}

// A half-wired service refuses to exist rather than failing on the first
// request that happens to reach the missing port.
func TestAHalfWiredServiceRefusesToExist(t *testing.T) {
	imports, catalogs, products := stubImports{}, stubCatalogs{}, stubProducts{}
	clock, ids := sk.NewFixedClock(time.Now()), sk.NewSequentialIdGenerator()

	for name, build := range map[string]func() (*application.Service, error){
		"no imports": func() (*application.Service, error) {
			return application.NewService(nil, catalogs, products, clock, ids)
		},
		"no catalogs": func() (*application.Service, error) {
			return application.NewService(imports, nil, products, clock, ids)
		},
		"no products": func() (*application.Service, error) {
			return application.NewService(imports, catalogs, nil, clock, ids)
		},
		"no clock": func() (*application.Service, error) {
			return application.NewService(imports, catalogs, products, nil, ids)
		},
		"no ids": func() (*application.Service, error) {
			return application.NewService(imports, catalogs, products, clock, nil)
		},
	} {
		if svc, err := build(); !errors.Is(err, application.ErrMisconfigured) || svc != nil {
			t.Errorf("a service with %s was built: %v", name, err)
		}
	}
}

// A malformed command is refused before anything is written.
func TestAMalformedCommandIsRefused(t *testing.T) {
	p := tenanttest.Paired(t)
	svc := newService(t, stubImports{}, stubCatalogs{}, stubProducts{})
	ctx := context.Background()
	hash := sk.ContentHashOf([]byte("file")).String()

	for name, cmd := range map[string]application.RequestImportCommand{
		"a bad id":   {ImportId: "nope", SourceHash: hash, Vendor: "Acme", ChunkCount: 1},
		"no vendor":  {SourceHash: hash, Vendor: "  ", ChunkCount: 1},
		"a bad hash": {SourceHash: "nope", Vendor: "Acme", ChunkCount: 1},
	} {
		if _, err := svc.RequestImport(ctx, p.A.Context, cmd); !errors.Is(err, application.ErrInvalidCommand) {
			t.Errorf("an import with %s was accepted: %v", name, err)
		}
	}
	// No chunks is refused by the aggregate, not the command shape.
	if _, err := svc.RequestImport(ctx, p.A.Context, application.RequestImportCommand{
		SourceHash: hash, Vendor: "Acme", ChunkCount: 0,
	}); !errors.Is(err, application.ErrRefused) {
		t.Error("an import declaring no chunks was accepted")
	}

	for name, call := range map[string]func() error{
		"validate": func() error {
			_, err := svc.ValidateImport(ctx, p.A.Context, application.ImportCommand{ImportId: "nope"})
			return err
		},
		"reject": func() error {
			_, err := svc.RejectImport(ctx, p.A.Context, application.ImportCommand{ImportId: "nope", Reason: "r"})
			return err
		},
		"activate": func() error {
			_, err := svc.ActivateImport(ctx, p.A.Context, application.ImportCommand{ImportId: "nope"})
			return err
		},
		"fail chunk": func() error {
			_, err := svc.FailChunk(ctx, p.A.Context, application.FailChunkCommand{ImportId: "nope", Chunk: 1, Problem: "p"})
			return err
		},
		"read chunk": func() error {
			_, err := svc.ReadChunk(ctx, p.A.Context, application.ReadChunkCommand{ImportId: "nope", Chunk: 1})
			return err
		},
		"get product": func() error { _, err := svc.GetProduct(ctx, p.A.Context, "", "nope"); return err },
	} {
		if err := call(); !errors.Is(err, application.ErrInvalidCommand) {
			t.Errorf("%s with a malformed id was accepted: %v", name, err)
		}
	}

	// A governed command with no reason is refused before any preview.
	if _, _, err := svc.RollBack(ctx, p.A.Context, application.RollBackCommand{To: "imp_2m9q4x7k3b8vn5htgpr61z"}); !errors.Is(err, application.ErrInvalidCommand) {
		t.Error("a rollback with no reason was previewed")
	}
	if _, _, err := svc.Reclassify(ctx, p.A.Context, application.ReclassifyCommand{From: "a", To: "b"}); !errors.Is(err, application.ErrInvalidCommand) {
		t.Error("a reclassification with no reason was previewed")
	}
	if _, _, err := svc.Reclassify(ctx, p.A.Context, application.ReclassifyCommand{
		GovernedCommand: application.GovernedCommand{Reason: "r"}, From: "Same", To: "Same",
	}); !errors.Is(err, application.ErrInvalidCommand) {
		t.Error("a reclassification between one category and itself was accepted")
	}
	if _, _, err := svc.RollBack(ctx, p.A.Context, application.RollBackCommand{
		GovernedCommand: application.GovernedCommand{Reason: "r"}, To: "nope",
	}); !errors.Is(err, application.ErrInvalidCommand) {
		t.Error("a rollback to a malformed id was accepted")
	}
}

// A chunk whose products are not well formed is refused before the chunk is
// recorded, so a bad row cannot be half-read.
func TestAChunkWithAMalformedProductIsRefused(t *testing.T) {
	p := tenanttest.Paired(t)
	imp := importFor(t, p.A.Scope)
	svc := newService(t, stubImports{imp: imp}, stubCatalogs{}, stubProducts{})
	ctx := context.Background()

	for name, product := range map[string]application.ProductInput{
		"no vendor key":   {Name: "A", Vendor: "Acme"},
		"a bad key":       {Sku: "EV 1", Name: "A", Vendor: "Acme"},
		"no name":         {Sku: "EV-1", Vendor: "Acme"},
		"no vendor":       {Sku: "EV-1", Name: "A"},
		"a bad category":  {Sku: "EV-1", Name: "A", Vendor: "Acme", Category: "a\nb"},
		"a bad warehouse": {Sku: "EV-1", Name: "A", Vendor: "Acme", Warehouse: "a\nb"},
	} {
		if _, err := svc.ReadChunk(ctx, p.A.Context, application.ReadChunkCommand{
			ImportId: imp.Id().String(), Chunk: 1, Products: []application.ProductInput{product},
		}); !errors.Is(err, application.ErrInvalidCommand) {
			t.Errorf("a chunk with %s was accepted: %v", name, err)
		}
	}
}

// A storage failure becomes a refusal, never a leaked storage detail.
func TestAStorageFailureBecomesARefusal(t *testing.T) {
	p := tenanttest.Paired(t)
	boom := errors.New("the table is on fire")
	svc := newService(t, stubImports{createErr: boom}, stubCatalogs{}, stubProducts{})

	_, err := svc.RequestImport(context.Background(), p.A.Context, application.RequestImportCommand{
		SourceHash: sk.ContentHashOf([]byte("f")).String(), Vendor: "Acme", ChunkCount: 1,
	})
	if !errors.Is(err, application.ErrRefused) {
		t.Fatalf("a storage failure did not refuse: %v", err)
	}
	if !errors.Is(err, boom) {
		t.Error("the cause is not reachable through errors.Is")
	}
	if !application.IsNotFound(application.ErrNotFound) || application.IsNotFound(boom) {
		t.Error("IsNotFound does not answer correctly")
	}
	if application.ErrRefused.Unwrap() != nil || application.ErrNotFound.Error() == "" {
		t.Error("the error type does not report itself")
	}

	// A failing source lookup is surfaced rather than read as "no such file",
	// which would create a duplicate import.
	lookupFails := newService(t, stubImports{loadBySourceErr: boom}, stubCatalogs{}, stubProducts{})
	if _, err := lookupFails.RequestImport(context.Background(), p.A.Context, application.RequestImportCommand{
		SourceHash: sk.ContentHashOf([]byte("f")).String(), Vendor: "Acme", ChunkCount: 1,
	}); !errors.Is(err, application.ErrRefused) {
		t.Errorf("a failed source lookup created an import anyway: %v", err)
	}
}

// An import or catalogue loaded from a foreign scope is refused by the use case
// even if an adapter returned it. Defence in depth.
func TestForeignStateIsRefusedEvenIfStorageReturnsIt(t *testing.T) {
	p := tenanttest.Paired(t)
	theirs := importFor(t, p.B.Scope)
	svc := newService(t, stubImports{imp: theirs}, stubCatalogs{}, stubProducts{})
	ctx := context.Background()

	if _, err := svc.ValidateImport(ctx, p.A.Context, application.ImportCommand{
		ImportId: theirs.Id().String(),
	}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Fatalf("a foreign import was acted on by tenant A: %v", err)
	}

	foreignCatalog, err := domain.NewCatalog(p.B.Scope, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	withCatalog := newService(t, stubImports{imp: theirs}, stubCatalogs{catalog: foreignCatalog}, stubProducts{})
	if _, err := withCatalog.GetCatalogState(ctx, p.A.Context, ""); !errors.Is(err, application.ErrNotAdmitted) {
		t.Fatalf("a foreign catalogue was returned to tenant A: %v", err)
	}
}

// Listings are bounded by the service, not by the caller.
func TestAListingIsBoundedByTheServiceNotTheCaller(t *testing.T) {
	p := tenanttest.Paired(t)
	imports := &recordingImports{}
	catalog, err := domain.NewCatalog(p.A.Scope, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	products := &recordingProducts{}
	svc := newService(t, imports, stubCatalogs{catalog: catalog}, products)
	ctx := context.Background()

	for _, asked := range []int{0, -5, 10, 1000} {
		if _, err := svc.ListImports(ctx, p.A.Context, "", application.PageRequest{Limit: asked}); err != nil {
			t.Fatal(err)
		}
		if imports.seen.Limit <= 0 || imports.seen.Limit > application.MaxPageLimit {
			t.Errorf("asking for %d reached the import port as %d", asked, imports.seen.Limit)
		}
	}
	// A catalogue with no live version refuses a product listing rather than
	// clamping a page nobody can be served.
	if _, err := svc.ListProducts(ctx, p.A.Context, "", application.PageRequest{Limit: 10}); !application.IsNotFound(err) {
		t.Errorf("a catalogue with no live version listed products: %v", err)
	}
}

// --- fixtures ------------------------------------------------------------------

func importFor(t *testing.T, scope sk.DataScope) *domain.CatalogImport {
	t.Helper()
	id, err := domain.ParseImportId("imp_2m9q4x7k3b8vn5htgpr61z")
	if err != nil {
		t.Fatal(err)
	}
	vendor, err := domain.ParseReference("Acme Charging")
	if err != nil {
		t.Fatal(err)
	}
	imp, _, err := domain.RequestImport(scope, id, sk.ContentHashOf([]byte("file")), vendor, 1, "ops-7", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return imp
}

type stubImports struct {
	imp             *domain.CatalogImport
	createErr       error
	loadBySourceErr error
}

func (s stubImports) Load(context.Context, sk.DataScope, domain.ImportId) (*domain.CatalogImport, error) {
	if s.imp == nil {
		return nil, application.ErrNotFound
	}
	return s.imp, nil
}
func (s stubImports) LoadBySource(context.Context, sk.DataScope, sk.ContentHash) (*domain.CatalogImport, error) {
	if s.loadBySourceErr != nil {
		return nil, s.loadBySourceErr
	}
	return nil, application.ErrNotFound
}
func (s stubImports) Create(context.Context, sk.DataScope, sk.Epochs, *domain.CatalogImport, []domain.Event) error {
	return s.createErr
}
func (s stubImports) Save(context.Context, sk.DataScope, sk.Epochs, *domain.CatalogImport, uint64, []domain.Event) error {
	return nil
}
func (s stubImports) List(context.Context, sk.DataScope, application.PageRequest) (application.ImportPage, error) {
	return application.ImportPage{}, nil
}

type recordingImports struct {
	stubImports
	seen application.PageRequest
}

func (r *recordingImports) List(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.ImportPage, error) {
	r.seen = page
	return application.ImportPage{}, nil
}

type stubCatalogs struct{ catalog *domain.Catalog }

func (s stubCatalogs) Load(context.Context, sk.DataScope) (*domain.Catalog, error) {
	if s.catalog == nil {
		return nil, application.ErrNotFound
	}
	return s.catalog, nil
}
func (s stubCatalogs) SaveWithImport(context.Context, sk.DataScope, sk.Epochs, *domain.Catalog, uint64, *domain.CatalogImport, uint64, []domain.Event) error {
	return nil
}
func (s stubCatalogs) Save(context.Context, sk.DataScope, sk.Epochs, *domain.Catalog, uint64, []domain.Event) error {
	return nil
}

type stubProducts struct{}

func (stubProducts) Product(context.Context, sk.DataScope, domain.ImportId, domain.ProductId) (domain.CatalogProduct, error) {
	return domain.CatalogProduct{}, application.ErrNotFound
}
func (stubProducts) Products(context.Context, sk.DataScope, domain.ImportId, application.PageRequest) (application.ProductPage, error) {
	return application.ProductPage{}, nil
}

type recordingProducts struct {
	stubProducts
	seen application.PageRequest
}

func (r *recordingProducts) Products(ctx context.Context, scope sk.DataScope, active domain.ImportId, page application.PageRequest) (application.ProductPage, error) {
	r.seen = page
	return application.ProductPage{}, nil
}
