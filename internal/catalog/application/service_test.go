package application

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	tt "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

var fixtureNow = time.Date(2026, 9, 14, 9, 0, 0, 0, time.UTC)

// store keys everything by the scope it was handed, exactly as a tenant-leading
// partition key does. Both tenants share one store on purpose: two stores would
// prove nothing about isolation.
type store struct {
	mu         sync.Mutex
	products   map[string]*domain.Product
	imports    map[string]*domain.CatalogImport
	migrations map[string]*domain.ReclassificationRun
	hashes     map[string]sk.ContentHash
	saved      []string
	err        error
}

func newStore() *store {
	return &store{
		products:   map[string]*domain.Product{},
		imports:    map[string]*domain.CatalogImport{},
		migrations: map[string]*domain.ReclassificationRun{},
		hashes:     map[string]sk.ContentHash{},
	}
}

func key(scope sk.DataScope, id string) string { return scope.String() + "|" + id }

func (s *store) Load(_ context.Context, scope sk.DataScope, id domain.ProductId) (*domain.Product, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	product, ok := s.products[key(scope, id.String())]
	if !ok {
		return nil, ErrNotFound
	}
	return product, nil
}

func (s *store) Create(_ context.Context, scope sk.DataScope, p *domain.Product, _ []domain.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	s.products[key(scope, p.Id().String())] = p
	return nil
}

func (s *store) Save(_ context.Context, scope sk.DataScope, p *domain.Product, expected uint64, _ []domain.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	current, ok := s.products[key(scope, p.Id().String())]
	if !ok {
		return ErrNotFound
	}
	if current.Version() != expected {
		return ErrVersionConflict
	}
	s.products[key(scope, p.Id().String())] = p
	s.saved = append(s.saved, key(scope, p.Id().String()))
	return nil
}

func (s *store) ListByCategory(_ context.Context, scope sk.DataScope, category domain.ReferenceRef, _ int) ([]*domain.Product, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	var out []*domain.Product
	for stored, product := range s.products {
		if stored == key(scope, product.Id().String()) && product.Category().Equal(category) {
			out = append(out, product)
		}
	}
	return out, nil
}

func (s *store) LoadImport(_ context.Context, scope sk.DataScope, id domain.ImportId) (*domain.CatalogImport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run, ok := s.imports[key(scope, id.String())]
	if !ok {
		return nil, ErrNotFound
	}
	return run, nil
}

func (s *store) CreateImport(_ context.Context, scope sk.DataScope, r *domain.CatalogImport, _ []domain.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	s.imports[key(scope, r.Id().String())] = r
	return nil
}

func (s *store) SaveImport(_ context.Context, scope sk.DataScope, r *domain.CatalogImport, _ uint64, _ []domain.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.imports[key(scope, r.Id().String())] = r
	return nil
}

func (s *store) LoadMigration(_ context.Context, scope sk.DataScope, id domain.MigrationRunId) (*domain.ReclassificationRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run, ok := s.migrations[key(scope, id.String())]
	if !ok {
		return nil, ErrNotFound
	}
	return run, nil
}

func (s *store) CreateMigration(_ context.Context, scope sk.DataScope, r *domain.ReclassificationRun, _ []domain.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	s.migrations[key(scope, r.Id().String())] = r
	return nil
}

func (s *store) SaveMigration(_ context.Context, scope sk.DataScope, r *domain.ReclassificationRun, _ uint64, _ []domain.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.migrations[key(scope, r.Id().String())] = r
	return nil
}

func (s *store) Validated(_ context.Context, scope sk.DataScope, ref string) (sk.ContentHash, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	hash, ok := s.hashes[key(scope, ref)]
	if !ok {
		return sk.ContentHash{}, ErrNotFound
	}
	return hash, nil
}

// Adapters onto the separate ports, so the service sees ports rather than one
// object that happens to satisfy everything.
type products struct{ *store }
type imports struct{ *store }
type migrations struct{ *store }

func (i imports) Load(ctx context.Context, scope sk.DataScope, id domain.ImportId) (*domain.CatalogImport, error) {
	return i.store.LoadImport(ctx, scope, id)
}
func (i imports) Create(ctx context.Context, scope sk.DataScope, r *domain.CatalogImport, e []domain.Event) error {
	return i.store.CreateImport(ctx, scope, r, e)
}
func (i imports) Save(ctx context.Context, scope sk.DataScope, r *domain.CatalogImport, v uint64, e []domain.Event) error {
	return i.store.SaveImport(ctx, scope, r, v, e)
}
func (m migrations) Load(ctx context.Context, scope sk.DataScope, id domain.MigrationRunId) (*domain.ReclassificationRun, error) {
	return m.store.LoadMigration(ctx, scope, id)
}
func (m migrations) Create(ctx context.Context, scope sk.DataScope, r *domain.ReclassificationRun, e []domain.Event) error {
	return m.store.CreateMigration(ctx, scope, r, e)
}
func (m migrations) Save(ctx context.Context, scope sk.DataScope, r *domain.ReclassificationRun, v uint64, e []domain.Event) error {
	return m.store.SaveMigration(ctx, scope, r, v, e)
}

type ids struct {
	mu   sync.Mutex
	next []string
}

func (g *ids) NewId() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.next) == 0 {
		return "bad"
	}
	out := g.next[0]
	g.next = g.next[1:]
	return out
}

func newService(t *testing.T, generated ...string) (*Service, *store) {
	t.Helper()
	st := newStore()
	service, err := NewService(products{st}, imports{st}, migrations{st}, st, &ids{next: generated}, sk.NewFixedClock(fixtureNow))
	if err != nil {
		t.Fatal(err)
	}
	return service, st
}

func admin(t *testing.T, fixture tt.Fixture) sk.TenantContext {
	t.Helper()
	return fixture.WithGrants(t, GrantCatalogAdmin, GrantCatalogRead)
}

func seedProduct(t *testing.T, st *store, scope sk.DataScope, category string) *domain.Product {
	t.Helper()
	sku, err := domain.ParseSku("ACME-WIDGET-001")
	if err != nil {
		t.Fatal(err)
	}
	name, err := domain.ParseName("Acme Widget")
	if err != nil {
		t.Fatal(err)
	}
	vendor, err := domain.ParseVendorRef("acme-supplies")
	if err != nil {
		t.Fatal(err)
	}
	cat, err := domain.ParseCategoryRef(category)
	if err != nil {
		t.Fatal(err)
	}
	price, err := sk.ParseMoneyDecimal("19.99", "EUR")
	if err != nil {
		t.Fatal(err)
	}
	id, err := domain.ParseProductId("prd_2m9q4x7k3b8vn5htgpr61z")
	if err != nil {
		t.Fatal(err)
	}
	product, events, err := domain.NewProduct(scope, id, domain.ProductDraft{
		Sku: sku, Name: name, Vendor: vendor, Category: cat, Price: price,
	}, fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Create(context.Background(), scope, product, events); err != nil {
		t.Fatal(err)
	}
	return product
}

// Nothing in this context takes an actor from a command. The command types have
// no field for one, and the subject the run is attributed to is the one
// admission issued — which is the whole of the fix for finding A-1.
func TestReclassificationIsAttributedToTheAdmittedSubjectOnly(t *testing.T) {
	t.Parallel()
	pair := tt.Paired(t)
	service, st := newService(t, "mig_9r4t6v8x2z5b7d1f3h5j7k")
	scope := pair.A.Scope
	seedProduct(t, st, scope, "chargers")

	run, err := service.Reclassify(context.Background(), admin(t, pair.A), ReclassifyCommand{
		From: "chargers", To: "cables", Reason: "supplier reclassified", ExpectedTotal: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if run.Actor() != pair.A.Principal.Subject {
		t.Fatalf("the run is attributed to the admitted subject, got %q", run.Actor())
	}
	if run.Actor() == "" {
		t.Fatal("a run is never unattributed")
	}
}

// A bulk command written against a catalogue that has since changed is refused.
// The caller states what it expected to move, and a different number means the
// command no longer means what its author meant.
func TestReclassifyRefusesWhenTheCatalogueMovedUnderTheCommand(t *testing.T) {
	t.Parallel()
	pair := tt.Paired(t)
	service, st := newService(t, "mig_9r4t6v8x2z5b7d1f3h5j7k")
	seedProduct(t, st, pair.A.Scope, "chargers")

	_, err := service.Reclassify(context.Background(), admin(t, pair.A), ReclassifyCommand{
		From: "chargers", To: "cables", Reason: "why", ExpectedTotal: 5,
	})
	if !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("want a version conflict, got %v", err)
	}
	if _, err := service.Reclassify(context.Background(), admin(t, pair.A), ReclassifyCommand{
		From: "adapters", To: "cables", Reason: "why", ExpectedTotal: 0,
	}); !errors.Is(err, ErrInvalidCommand) {
		t.Fatalf("an empty category is refused: %v", err)
	}
}

// The rollback restores exactly what the run moved, and the run is then closed.
func TestRollbackRestoresTheRunsOwnProducts(t *testing.T) {
	t.Parallel()
	pair := tt.Paired(t)
	service, st := newService(t, "mig_9r4t6v8x2z5b7d1f3h5j7k")
	scope := pair.A.Scope
	seedProduct(t, st, scope, "chargers")
	ctx := context.Background()

	run, err := service.Reclassify(ctx, admin(t, pair.A), ReclassifyCommand{
		From: "chargers", To: "cables", Reason: "supplier reclassified", ExpectedTotal: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	moved, err := service.GetProduct(ctx, admin(t, pair.A), run.Products()[0])
	if err != nil {
		t.Fatal(err)
	}
	if moved.Category().String() != "cables" {
		t.Fatalf("the product moved: %q", moved.Category())
	}

	rolled, err := service.RollbackReclassification(ctx, admin(t, pair.A), RollbackCommand{
		RunId: run.Id().String(), Reason: "wrong line",
	})
	if err != nil {
		t.Fatal(err)
	}
	if rolled.State() != domain.MigrationRolledBack {
		t.Fatalf("run state: %q", rolled.State())
	}
	restored, err := service.GetProduct(ctx, admin(t, pair.A), run.Products()[0])
	if err != nil {
		t.Fatal(err)
	}
	if restored.Category().String() != "chargers" {
		t.Fatalf("the product was restored: %q", restored.Category())
	}
	if _, ok := restored.LastReclassification(); ok {
		t.Fatal("a restored product has nothing left to roll back")
	}
}

// Both tenants hold a product with the same id. A command from one never
// reaches the other's row, and a read of the other's id reports absent rather
// than forbidden.
func TestTenantIsolationAProductIsReachableOnlyInItsOwnScope(t *testing.T) {
	t.Parallel()
	pair := tt.Paired(t)
	service, st := newService(t, "mig_9r4t6v8x2z5b7d1f3h5j7k", "mig_1f3h5j7k9r4t6v8x2z5b7d")
	ctx := context.Background()

	a := seedProduct(t, st, pair.A.Scope, "chargers")
	b := seedProduct(t, st, pair.B.Scope, "chargers")
	if !a.Id().Equal(b.Id()) {
		t.Fatal("the fixtures must share an identifier")
	}

	// Tenant A reclassifies. Tenant B's identical product must not move.
	if _, err := service.Reclassify(ctx, admin(t, pair.A), ReclassifyCommand{
		From: "chargers", To: "cables", Reason: "supplier reclassified", ExpectedTotal: 1,
	}); err != nil {
		t.Fatal(err)
	}
	stillB, err := service.GetProduct(ctx, admin(t, pair.B), b.Id())
	if err != nil {
		t.Fatal(err)
	}
	if stillB.Category().String() != "chargers" {
		t.Fatalf("tenant B's product moved: %q", stillB.Category())
	}
	for _, saved := range st.saved {
		if saved == key(pair.B.Scope, b.Id().String()) {
			t.Fatal("tenant A's command wrote to tenant B's row")
		}
	}
}

// Every refusal the boundary owes, from both principal directions.
func TestAdmissionRefusals(t *testing.T) {
	t.Parallel()
	pair := tt.Paired(t)
	ctx := context.Background()
	id, err := domain.ParseProductId("prd_2m9q4x7k3b8vn5htgpr61z")
	if err != nil {
		t.Fatal(err)
	}
	systemCtx, err := sk.NewSystemTenantContext(sk.ServiceScheduler, pair.A.Scope)
	if err != nil {
		t.Fatal(err)
	}

	cases := map[string]struct {
		caller sk.TenantContext
		want   error
	}{
		"no context":                        {sk.TenantContext{}, ErrNotAdmitted},
		"a membership without the grant":    {pair.A.WithGrants(t, "news:read"), ErrForbidden},
		"a system actor in a person's seat": {systemCtx, ErrForbidden},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			service, _ := newService(t)
			if _, err := service.GetProduct(ctx, tc.caller, id); !errors.Is(err, tc.want) {
				t.Errorf("get: want %v, got %v", tc.want, err)
			}
			if _, err := service.Reclassify(ctx, tc.caller, ReclassifyCommand{From: "a", To: "b", Reason: "r", ExpectedTotal: 1}); !errors.Is(err, tc.want) {
				t.Errorf("reclassify: want %v, got %v", tc.want, err)
			}
			if _, err := service.ImportCatalog(ctx, tc.caller, ImportCatalogCommand{ObjectRef: "obj_2m9q4x7k3b8vn5htgpr61z"}); !errors.Is(err, tc.want) {
				t.Errorf("import: want %v, got %v", tc.want, err)
			}
		})
	}

	t.Run("an actor cannot apply an import", func(t *testing.T) {
		t.Parallel()
		service, _ := newService(t)
		importId, err := domain.ParseImportId("imp_7k3b8vn5htgpr61z2m9q4x")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.ApplyImport(ctx, admin(t, pair.A), importId, sk.ContentHashOf([]byte("x")), 1); !errors.Is(err, ErrForbidden) {
			t.Fatalf("CMD-CAT-001 names services as its issuers: %v", err)
		}
		if _, err := service.ApplyImport(ctx, sk.TenantContext{}, importId, sk.ContentHashOf([]byte("x")), 1); !errors.Is(err, ErrNotAdmitted) {
			t.Fatalf("no context: %v", err)
		}
	})
}

// An import binds to the hash the validation chain settled on, and the worker
// has to present the same bytes to apply it.
func TestImportBindsToTheValidatedHash(t *testing.T) {
	t.Parallel()
	pair := tt.Paired(t)
	service, st := newService(t, "imp_7k3b8vn5htgpr61z2m9q4x")
	ctx := context.Background()
	body := []byte("sku,name\nA-1,Widget\n")
	ref := "obj_2m9q4x7k3b8vn5htgpr61z"
	st.hashes[key(pair.A.Scope, ref)] = sk.ContentHashOf(body)

	run, err := service.ImportCatalog(ctx, admin(t, pair.A), ImportCatalogCommand{ObjectRef: ref})
	if err != nil {
		t.Fatal(err)
	}
	if !run.Object().Hash().Equal(sk.ContentHashOf(body)) {
		t.Fatal("the import is bound to the validated hash")
	}
	if run.Actor() != pair.A.Principal.Subject {
		t.Fatalf("attributed to the admitted subject, got %q", run.Actor())
	}

	systemCtx, err := sk.NewSystemTenantContext(sk.ServiceScheduler, pair.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.ApplyImport(ctx, systemCtx, run.Id(), sk.ContentHashOf([]byte("different")), 3); !errors.Is(err, ErrRefused) {
		t.Fatalf("a hash mismatch is refused: %v", err)
	}
	applied, err := service.ApplyImport(ctx, systemCtx, run.Id(), sk.ContentHashOf(body), 3)
	if err != nil {
		t.Fatal(err)
	}
	if applied.State() != domain.ImportApplied || applied.ProductsAffected() != 3 {
		t.Fatalf("applied: %q affected %d", applied.State(), applied.ProductsAffected())
	}

	// An object that never passed validation is refused before anything else.
	if _, err := service.ImportCatalog(ctx, admin(t, pair.A), ImportCatalogCommand{ObjectRef: "obj_1f3h5j7k9r4t6v8x2z5b7d"}); !errors.Is(err, ErrInvalidCommand) {
		t.Fatalf("an unvalidated object is refused: %v", err)
	}
}

// A service built without a port refuses to exist, rather than failing on the
// first call that happens to reach the missing one.
func TestNewServiceRequiresEveryPort(t *testing.T) {
	t.Parallel()
	st := newStore()
	clock := sk.NewFixedClock(fixtureNow)
	generator := &ids{}
	cases := map[string]func() (*Service, error){
		"products":   func() (*Service, error) { return NewService(nil, imports{st}, migrations{st}, st, generator, clock) },
		"imports":    func() (*Service, error) { return NewService(products{st}, nil, migrations{st}, st, generator, clock) },
		"migrations": func() (*Service, error) { return NewService(products{st}, imports{st}, nil, st, generator, clock) },
		"objects": func() (*Service, error) {
			return NewService(products{st}, imports{st}, migrations{st}, nil, generator, clock)
		},
		"ids": func() (*Service, error) { return NewService(products{st}, imports{st}, migrations{st}, st, nil, clock) },
		"clock": func() (*Service, error) {
			return NewService(products{st}, imports{st}, migrations{st}, st, generator, nil)
		},
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := build(); !errors.Is(err, ErrMisconfigured) {
				t.Fatalf("want ErrMisconfigured, got %v", err)
			}
		})
	}
}

// Malformed commands are refused before any port is touched.
func TestMalformedCommandsAreRefusedBeforeAnyPortIsTouched(t *testing.T) {
	t.Parallel()
	pair := tt.Paired(t)
	ctx := context.Background()
	service, st := newService(t, "mig_9r4t6v8x2z5b7d1f3h5j7k")
	st.err = errors.New("no port may be called")

	cases := map[string]ReclassifyCommand{
		"no source": {From: "", To: "cables", Reason: "why", ExpectedTotal: 1},
		"no target": {From: "chargers", To: "", Reason: "why", ExpectedTotal: 1},
		"no reason": {From: "chargers", To: "cables", Reason: "  ", ExpectedTotal: 1},
	}
	for name, command := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := service.Reclassify(ctx, admin(t, pair.A), command); !errors.Is(err, ErrInvalidCommand) {
				t.Fatalf("want ErrInvalidCommand, got %v", err)
			}
		})
	}

	if _, err := service.RollbackReclassification(ctx, admin(t, pair.A), RollbackCommand{RunId: "nope", Reason: "why"}); !errors.Is(err, ErrInvalidCommand) {
		t.Fatalf("a malformed run id: %v", err)
	}
	if _, err := service.RollbackReclassification(ctx, admin(t, pair.A), RollbackCommand{RunId: "mig_9r4t6v8x2z5b7d1f3h5j7k", Reason: ""}); !errors.Is(err, ErrInvalidCommand) {
		t.Fatalf("a missing reason: %v", err)
	}
}

// An absent row, and one belonging to another tenant, are both reported as
// absent. Telling a caller that a product exists but is not theirs is how a
// catalogue gets enumerated across tenants.
func TestTenantIsolationAnotherTenantsProductReadsAsAbsent(t *testing.T) {
	t.Parallel()
	pair := tt.Paired(t)
	service, st := newService(t)
	ctx := context.Background()
	b := seedProduct(t, st, pair.B.Scope, "chargers")

	_, err := service.GetProduct(ctx, admin(t, pair.A), b.Id())
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if _, err := service.RollbackReclassification(ctx, admin(t, pair.A), RollbackCommand{
		RunId: "mig_9r4t6v8x2z5b7d1f3h5j7k", Reason: "why",
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an unknown run: %v", err)
	}
}

// The service clock is the one instant a use case reasons about.
func TestServiceExposesItsClock(t *testing.T) {
	t.Parallel()
	service, _ := newService(t)
	if !service.Now().Equal(fixtureNow) {
		t.Fatalf("now: %v", service.Now())
	}
}
