package outbound_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

var at = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

func service(t *testing.T, store *outbound.Store) *application.Service {
	t.Helper()
	svc, err := application.NewService(store.Imports(), store.Catalogs(), store.Products(),
		sk.NewFixedClock(at), sk.NewSequentialIdGenerator())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return svc
}

func file(n int) string { return "vendor-file-" + string(rune('a'+n)) }

// chunkBytesOf stands in for the raw bytes of one chunk of file n. A real
// reader has the file; these tests have a deterministic stand-in, which is
// enough to exercise the rule that the declared digest must be what the chunks
// actually read combine to.
func chunkBytesOf(n int, chunk uint32) []byte {
	return []byte(file(n) + ":chunk-" + strconv.FormatUint(uint64(chunk), 10))
}

// chunkHashOf is what a reader reports alongside the products it parsed.
func chunkHashOf(n int, chunk uint32) string {
	return sk.ContentHashOf(chunkBytesOf(n, chunk)).String()
}

// sourceHashOf is the digest a caller declares for a file of chunkCount chunks,
// computed by the rule the import checks it against.
func sourceHashOf(n int, chunkCount uint32) string {
	digests := make([]domain.ChunkDigest, 0, chunkCount)
	for c := uint32(1); c <= chunkCount; c++ {
		digests = append(digests, domain.ChunkDigest{Number: c, Digest: sk.ContentHashOf(chunkBytesOf(n, c))})
	}
	return domain.SourceDigestOf(digests).String()
}

func products(category string, skus ...string) []application.ProductInput {
	out := make([]application.ProductInput, 0, len(skus))
	for _, sku := range skus {
		out = append(out, application.ProductInput{
			Sku: sku, Name: "Wallbox " + sku, Vendor: "Acme Charging",
			Category: category, Warehouse: "Rotterdam", UnitCount: 10,
		})
	}
	return out
}

// load offers a file, reads its one chunk, validates it and activates it.
func load(t *testing.T, svc *application.Service, tctx sk.TenantContext, n int, category string, skus ...string) application.ImportSummary {
	t.Helper()
	ctx := context.Background()
	imp, err := svc.RequestImport(ctx, tctx, application.RequestImportCommand{
		SourceHash: sourceHashOf(n, 1), Vendor: "Acme Charging", ChunkCount: 1,
	})
	if err != nil {
		t.Fatalf("RequestImport: %v", err)
	}
	read, err := svc.ReadChunk(ctx, tctx, application.ReadChunkCommand{
		ImportId: imp.ImportId, ExpectedVersion: imp.Version, Chunk: 1, ChunkHash: chunkHashOf(n, 1),
		Products: products(category, skus...),
	})
	if err != nil {
		t.Fatalf("ReadChunk: %v", err)
	}
	validatedImport, err := svc.ValidateImport(ctx, tctx, application.ImportCommand{
		ImportId: read.ImportId, ExpectedVersion: read.Version,
	})
	if err != nil {
		t.Fatalf("ValidateImport: %v", err)
	}
	if _, err := svc.ActivateImport(ctx, tctx, application.ImportCommand{
		ImportId: validatedImport.ImportId, ExpectedVersion: validatedImport.Version,
	}); err != nil {
		t.Fatalf("ActivateImport: %v", err)
	}
	return validatedImport
}

// A vendor file becomes the live catalogue, and only after every chunk is read.
func TestAFileBecomesTheCatalogueOnlyAfterItIsWholeAndChecked(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	svc := service(t, store)
	ctx := context.Background()

	imp, err := svc.RequestImport(ctx, p.A.Context, application.RequestImportCommand{
		AssertedTenant: p.A.Tenant.String(),
		SourceHash:     sourceHashOf(0, 2), Vendor: "Acme Charging", ChunkCount: 2,
	})
	if err != nil {
		t.Fatalf("RequestImport: %v", err)
	}
	if imp.State != domain.StateReceived.String() || imp.ChunkCount != 2 {
		t.Fatalf("a new import is %+v", imp)
	}

	// Nothing is readable before an activation, and a listing does not lie by
	// returning an empty page.
	if _, err := svc.ListProducts(ctx, p.A.Context, "", application.PageRequest{}); !application.IsNotFound(err) {
		t.Errorf("a catalogue with no live version listed products: %v", err)
	}

	read, err := svc.ReadChunk(ctx, p.A.Context, application.ReadChunkCommand{
		ImportId: imp.ImportId, ExpectedVersion: imp.Version, Chunk: 1, ChunkHash: chunkHashOf(0, 1),
		Products: products("Chargers", "EV-1", "EV-2"),
	})
	if err != nil {
		t.Fatalf("ReadChunk: %v", err)
	}
	// One of two chunks read: activation is refused.
	if _, err := svc.ValidateImport(ctx, p.A.Context, application.ImportCommand{
		ImportId: read.ImportId, ExpectedVersion: read.Version,
	}); !errors.Is(err, application.ErrRefused) {
		t.Errorf("a partial file validated: %v", err)
	}

	read, err = svc.ReadChunk(ctx, p.A.Context, application.ReadChunkCommand{
		ImportId: read.ImportId, ExpectedVersion: read.Version, Chunk: 2, ChunkHash: chunkHashOf(0, 2),
		Products: products("Chargers", "EV-3"),
	})
	if err != nil {
		t.Fatalf("ReadChunk 2: %v", err)
	}
	validatedImport, err := svc.ValidateImport(ctx, p.A.Context, application.ImportCommand{
		ImportId: read.ImportId, ExpectedVersion: read.Version,
	})
	if err != nil {
		t.Fatalf("ValidateImport: %v", err)
	}
	if validatedImport.ProductCount != 3 {
		t.Fatalf("the validated import states %d products", validatedImport.ProductCount)
	}
	// Validated is still not visible.
	if _, err := svc.ListProducts(ctx, p.A.Context, "", application.PageRequest{}); !application.IsNotFound(err) {
		t.Errorf("a validated but unactivated version was readable: %v", err)
	}

	state, err := svc.ActivateImport(ctx, p.A.Context, application.ImportCommand{
		ImportId: validatedImport.ImportId, ExpectedVersion: validatedImport.Version,
	})
	if err != nil {
		t.Fatalf("ActivateImport: %v", err)
	}
	if state.ActiveImportId != validatedImport.ImportId || state.Activations != 1 {
		t.Fatalf("the catalogue is %+v", state)
	}

	page, err := svc.ListProducts(ctx, p.A.Context, "", application.PageRequest{})
	if err != nil {
		t.Fatalf("ListProducts: %v", err)
	}
	if len(page.Items) != 3 {
		t.Fatalf("the live catalogue holds %d products", len(page.Items))
	}
	for _, item := range page.Items {
		if item.StatedBy != validatedImport.ImportId || item.Vendor != "Acme Charging" {
			t.Errorf("a product does not carry its provenance: %+v", item)
		}
	}
	single, err := svc.GetProduct(ctx, p.A.Context, "", page.Items[0].ProductId)
	if err != nil || single.Sku == "" {
		t.Fatalf("GetProduct: %+v %v", single, err)
	}

	// EVT-CAT-001 is the only fact that crosses the boundary. Every event has
	// a row, in the partition of the aggregate that produced it; only the
	// activation row carries a message.
	rows := outboxRows(t, store, p.A.Scope, validatedImport.ImportId)
	var crossings int
	for _, row := range rows {
		if row.Outbox.TenantId != p.A.Tenant.String() {
			t.Errorf("a fact in the outbox of tenant A names %s", row.Outbox.TenantId)
		}
		if row.Outbox.Message == "" {
			continue
		}
		crossings++
		env, err := events.Decode([]byte(row.Outbox.Message))
		if err != nil {
			t.Fatalf("the stored message does not decode: %v", err)
		}
		if env.EventType != events.CatalogImportActivated {
			t.Errorf("the published fact is %s", env.EventType)
		}
		payload, err := events.DecodePayload[events.CatalogImportActivatedV1](env)
		if err != nil || payload.ImportId != validatedImport.ImportId || payload.ProductCount != 3 || payload.Rollback {
			t.Errorf("the published payload is %+v, %v", payload, err)
		}
		// The message names the fences the command was admitted under.
		if env.Authority.Epoch != p.A.Context.Epochs().Authority || env.Scope.TenantEpoch != p.A.Context.Epochs().Lifecycle {
			t.Errorf("the message names fences %d/%d, want the admitted %+v", env.Authority.Epoch, env.Scope.TenantEpoch, p.A.Context.Epochs())
		}
	}
	if crossings != 1 {
		t.Errorf("%d facts crossed the context boundary, want 1", crossings)
	}
	// Requested, two chunks read and validated on the import; one activation
	// on the catalogue.
	if len(rows) != 5 {
		t.Errorf("the local facts were not recorded: %d rows, want 5", len(rows))
	}
}

// The same vendor file offered twice is one import, however many times a caller
// retries.
func TestTheSameFileOfferedTwiceIsOneImport(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	svc := service(t, store)
	ctx := context.Background()
	cmd := application.RequestImportCommand{
		SourceHash: sourceHashOf(0, 1), Vendor: "Acme Charging", ChunkCount: 1,
	}

	first, err := svc.RequestImport(ctx, p.A.Context, cmd)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		again, err := svc.RequestImport(ctx, p.A.Context, cmd)
		if err != nil {
			t.Fatalf("retry %d: %v", i+1, err)
		}
		if again.ImportId != first.ImportId {
			t.Fatalf("retry %d created a second import: %s then %s", i+1, first.ImportId, again.ImportId)
		}
	}
	page, err := svc.ListImports(ctx, p.A.Context, "", application.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("four identical offers produced %d imports", len(page.Items))
	}

	// A different file is a different import.
	other, err := svc.RequestImport(ctx, p.A.Context, application.RequestImportCommand{
		SourceHash: sourceHashOf(1, 1), Vendor: "Acme Charging", ChunkCount: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if other.ImportId == first.ImportId {
		t.Error("a different file reused an existing import")
	}
	if _, err := svc.RequestImport(ctx, p.A.Context, application.RequestImportCommand{
		SourceHash: "not-a-hash", Vendor: "Acme", ChunkCount: 1,
	}); !errors.Is(err, application.ErrInvalidCommand) {
		t.Error("an unusable source hash was accepted")
	}
}

// A version that was live stays exactly as it was, and rolling back to it
// restores what it said.
func TestAnEarlierVersionIsUnchangedAndRollingBackRestoresIt(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	svc := service(t, store)
	ctx := context.Background()

	first := load(t, svc, p.A.Context, 0, "Chargers", "EV-1", "EV-2")
	second := load(t, svc, p.A.Context, 1, "Home chargers", "EV-1", "EV-2", "EV-3")

	live, err := svc.ListProducts(ctx, p.A.Context, "", application.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(live.Items) != 3 || live.Items[0].Category != "Home chargers" {
		t.Fatalf("the live catalogue is %+v", live.Items)
	}

	// Rolling back requires a preview and then the phrase that preview names.
	preview, _, err := svc.RollBack(ctx, p.A.Context, application.RollBackCommand{
		GovernedCommand: application.GovernedCommand{Reason: "the new prices were wrong"},
		To:              first.ImportId,
	})
	if err != nil {
		t.Fatalf("RollBack preview: %v", err)
	}
	if preview.Confirmation == "" || preview.Action != "rollback" {
		t.Fatalf("the preview is %+v", preview)
	}
	// The preview changed nothing.
	if state, err := svc.GetCatalogState(ctx, p.A.Context, ""); err != nil || state.ActiveImportId != second.ImportId {
		t.Fatalf("the preview moved the catalogue: %+v %v", state, err)
	}
	if _, _, err := svc.RollBack(ctx, p.A.Context, application.RollBackCommand{
		GovernedCommand: application.GovernedCommand{Reason: "r", Confirmation: "yes"},
		To:              first.ImportId,
	}); !errors.Is(err, application.ErrConfirmationRequired) {
		t.Error("a generic confirmation was accepted")
	}

	_, state, err := svc.RollBack(ctx, p.A.Context, application.RollBackCommand{
		GovernedCommand: application.GovernedCommand{Reason: "the new prices were wrong", Confirmation: preview.Confirmation},
		To:              first.ImportId,
	})
	if err != nil {
		t.Fatalf("RollBack: %v", err)
	}
	if state.ActiveImportId != first.ImportId || state.Activations != 3 {
		t.Fatalf("after rollback the catalogue is %+v", state)
	}

	restored, err := svc.ListProducts(ctx, p.A.Context, "", application.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(restored.Items) != 2 {
		t.Fatalf("the restored catalogue holds %d products, want 2", len(restored.Items))
	}
	for _, item := range restored.Items {
		if item.Category != "Chargers" || item.StatedBy != first.ImportId {
			t.Errorf("a restored product is %+v", item)
		}
	}

	// The rollback is published as an activation that says it was one, from
	// the catalogue partition, next to the local rollback fact.
	rows, err := store.CatalogOutbox(ctx, p.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	var rollbacks int
	for _, row := range rows {
		if row.Outbox.Message == "" {
			continue
		}
		env, err := events.Decode([]byte(row.Outbox.Message))
		if err != nil {
			t.Fatal(err)
		}
		payload, err := events.DecodePayload[events.CatalogImportActivatedV1](env)
		if err != nil {
			t.Fatal(err)
		}
		if payload.Rollback {
			rollbacks++
		}
	}
	// Two activations and a rollback: three commits, four rows.
	if len(rows) != 4 {
		t.Errorf("the catalogue holds %d outbox rows, want 4", len(rows))
	}
	if rollbacks != 1 {
		t.Errorf("%d activations reported themselves as rollbacks, want 1", rollbacks)
	}
}

// A reclassification supersedes the live version with a new one and leaves the
// old one exactly as it was, so it is still somewhere to go back to.
func TestAReclassificationSupersedesAndLeavesTheOldVersionIntact(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	svc := service(t, store)
	ctx := context.Background()
	original := load(t, svc, p.A.Context, 0, "Chargers", "EV-1", "EV-2")

	preview, _, err := svc.Reclassify(ctx, p.A.Context, application.ReclassifyCommand{
		GovernedCommand: application.GovernedCommand{Reason: "the vendor renamed the range"},
		From:            "Chargers", To: "Home chargers",
	})
	if err != nil {
		t.Fatalf("Reclassify preview: %v", err)
	}
	if preview.AffectedCount != 2 || preview.Confirmation == "" {
		t.Fatalf("the preview is %+v", preview)
	}
	// The preview changed nothing.
	if state, _ := svc.GetCatalogState(ctx, p.A.Context, ""); state.Activations != 1 {
		t.Fatalf("the preview activated something: %+v", state)
	}

	_, derived, err := svc.Reclassify(ctx, p.A.Context, application.ReclassifyCommand{
		GovernedCommand: application.GovernedCommand{Reason: "the vendor renamed the range", Confirmation: preview.Confirmation},
		From:            "Chargers", To: "Home chargers",
	})
	if err != nil {
		t.Fatalf("Reclassify: %v", err)
	}
	if derived.State != domain.StateValidated.String() || derived.ImportId == original.ImportId {
		t.Fatalf("the derived import is %+v", derived)
	}

	// It is not live until somebody activates it: a migration is two decisions.
	live, err := svc.ListProducts(ctx, p.A.Context, "", application.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if live.Items[0].Category != "Chargers" {
		t.Fatalf("the reclassification went live without an activation: %+v", live.Items)
	}

	if _, err := svc.ActivateImport(ctx, p.A.Context, application.ImportCommand{
		ImportId: derived.ImportId, ExpectedVersion: derived.Version,
	}); err != nil {
		t.Fatalf("ActivateImport: %v", err)
	}
	moved, err := svc.ListProducts(ctx, p.A.Context, "", application.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(moved.Items) != 2 {
		t.Fatalf("the reclassified catalogue holds %d products", len(moved.Items))
	}
	for _, item := range moved.Items {
		if item.Category != "Home chargers" || item.StatedBy != derived.ImportId {
			t.Errorf("a reclassified product is %+v", item)
		}
	}

	// A migration that would change nothing is refused rather than run.
	empty, _, err := svc.Reclassify(ctx, p.A.Context, application.ReclassifyCommand{
		GovernedCommand: application.GovernedCommand{Reason: "again"},
		From:            "Chargers", To: "Fast chargers",
	})
	if err != nil {
		t.Fatal(err)
	}
	if empty.AffectedCount != 0 {
		t.Fatalf("the preview claims %d affected", empty.AffectedCount)
	}
	if _, _, err := svc.Reclassify(ctx, p.A.Context, application.ReclassifyCommand{
		GovernedCommand: application.GovernedCommand{Reason: "again", Confirmation: empty.Confirmation},
		From:            "Chargers", To: "Fast chargers",
	}); !errors.Is(err, application.ErrRefused) {
		t.Errorf("a migration that changes nothing was run: %v", err)
	}
}

// TestTenantIsolationACatalogueIsReadableOnlyInsideItsOwnTenant gives both
// tenants the same vendor file and checks neither reaches the other's.
func TestTenantIsolationACatalogueIsReadableOnlyInsideItsOwnTenant(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	svc := service(t, store)
	ctx := context.Background()

	mine := load(t, svc, p.A.Context, 0, "Chargers", "EV-1", "EV-2")
	// The identical file in tenant B is a separate import, because the source
	// index is tenant-leading.
	theirs := load(t, svc, p.B.Context, 0, "Home chargers", "EV-1")
	if mine.ImportId == theirs.ImportId {
		t.Fatal("one vendor file produced one import across two tenants")
	}

	if _, err := svc.ListImports(ctx, p.A.Context, p.B.Tenant.String(), application.PageRequest{}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("tenant A asserted tenant B: %v", err)
	}
	if _, err := svc.ValidateImport(ctx, p.B.Context, application.ImportCommand{ImportId: mine.ImportId}); !application.IsNotFound(err) {
		t.Errorf("tenant B acted on tenant A's import: %v", err)
	}

	// Each tenant sees only its own catalogue.
	for _, fixture := range []tenanttest.Fixture{p.A, p.B} {
		page, err := svc.ListImports(ctx, fixture.Context, fixture.Tenant.String(), application.PageRequest{})
		if err != nil {
			t.Fatalf("%s: ListImports: %v", fixture.Name, err)
		}
		if len(page.Items) != 1 {
			t.Errorf("%s sees %d imports, want 1", fixture.Name, len(page.Items))
		}
	}
	aProducts, err := svc.ListProducts(ctx, p.A.Context, "", application.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	bProducts, err := svc.ListProducts(ctx, p.B.Context, "", application.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(aProducts.Items) != 2 || len(bProducts.Items) != 1 {
		t.Fatalf("tenant A sees %d products and tenant B sees %d", len(aProducts.Items), len(bProducts.Items))
	}
	// The same vendor key derives the same product id in both tenants, so this
	// only stays separate because the rows are tenant-leading.
	if aProducts.Items[0].ProductId != bProducts.Items[0].ProductId {
		t.Fatal("the fixture gave the two tenants different product ids, so this proves nothing")
	}
	if _, err := svc.GetProduct(ctx, p.B.Context, "", aProducts.Items[1].ProductId); !application.IsNotFound(err) {
		t.Errorf("tenant B read a product only tenant A has: %v", err)
	}
}

// Reading and administering are separate capabilities, and a service principal
// cannot change what every reader sees.
func TestChangingTheCatalogueIsAnOperatorsDecision(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	svc := service(t, store)
	ctx := context.Background()
	imp := load(t, svc, p.A.Context, 0, "Chargers", "EV-1")

	worker, err := sk.NewSystemTenantContext(sk.ServiceScheduler, p.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	for name, call := range map[string]func() error{
		"offer a file": func() error {
			_, err := svc.RequestImport(ctx, worker, application.RequestImportCommand{
				SourceHash: sourceHashOf(5, 1), Vendor: "Acme", ChunkCount: 1,
			})
			return err
		},
		"activate": func() error {
			_, err := svc.ActivateImport(ctx, worker, application.ImportCommand{ImportId: imp.ImportId})
			return err
		},
		"roll back": func() error {
			_, _, err := svc.RollBack(ctx, worker, application.RollBackCommand{
				GovernedCommand: application.GovernedCommand{Reason: "r"}, To: imp.ImportId,
			})
			return err
		},
		"reclassify": func() error {
			_, _, err := svc.Reclassify(ctx, worker, application.ReclassifyCommand{
				GovernedCommand: application.GovernedCommand{Reason: "r"}, From: "Chargers", To: "Other",
			})
			return err
		},
	} {
		if err := call(); !errors.Is(err, application.ErrNotAdmitted) {
			t.Errorf("a service principal could %s: %v", name, err)
		}
	}

	reader := p.A.WithGrants(t, application.GrantRead)
	if _, err := svc.ListProducts(ctx, reader, "", application.PageRequest{}); err != nil {
		t.Errorf("a reader could not read: %v", err)
	}
	if _, err := svc.ActivateImport(ctx, reader, application.ImportCommand{ImportId: imp.ImportId}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("a read grant activated a version: %v", err)
	}
	admin := p.A.WithGrants(t, application.GrantAdmin)
	if _, err := svc.ListProducts(ctx, admin, "", application.PageRequest{}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("an admin grant read the catalogue without a read grant: %v", err)
	}
	none := p.A.WithGrants(t)
	if _, err := svc.ListImports(ctx, none, "", application.PageRequest{}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("a membership with no grants listed imports: %v", err)
	}
}

// TestADeclaredFileMustBeTheFileActuallyLoaded is the slice-level regression
// for N-37, written from the two probes that established it.
//
// Before this, the declared source digest was a caller's word: a fabricated one
// was accepted and activated, and one file's chunks could be loaded under
// another's declared digest. Both are refused now, at validation, which is
// before anything becomes visible.
func TestADeclaredFileMustBeTheFileActuallyLoaded(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()

	validate := func(t *testing.T, declared, chunkHash string) error {
		t.Helper()
		svc := service(t, newStore(t))
		imp, err := svc.RequestImport(ctx, p.A.Context, application.RequestImportCommand{
			SourceHash: declared, Vendor: "Acme Charging", ChunkCount: 1,
		})
		if err != nil {
			t.Fatalf("RequestImport: %v", err)
		}
		read, err := svc.ReadChunk(ctx, p.A.Context, application.ReadChunkCommand{
			ImportId: imp.ImportId, ExpectedVersion: imp.Version, Chunk: 1,
			ChunkHash: chunkHash, Products: products("Chargers", "EV-1"),
		})
		if err != nil {
			t.Fatalf("ReadChunk: %v", err)
		}
		_, err = svc.ValidateImport(ctx, p.A.Context, application.ImportCommand{
			ImportId: read.ImportId, ExpectedVersion: read.Version,
		})
		return err
	}

	t.Run("a digest naming no file anyone read is refused", func(t *testing.T) {
		fabricated := "sha256:" + strings.Repeat("a", 64)
		if err := validate(t, fabricated, chunkHashOf(0, 1)); !errors.Is(err, application.ErrRefused) {
			t.Fatalf("a fabricated digest was activated: %v", err)
		}
	})

	t.Run("one file's chunk cannot be loaded under another's declared digest", func(t *testing.T) {
		if err := validate(t, sourceHashOf(0, 1), chunkHashOf(1, 1)); !errors.Is(err, application.ErrRefused) {
			t.Fatalf("a second file's chunk was activated under the first's digest: %v", err)
		}
	})

	t.Run("the file that was declared validates", func(t *testing.T) {
		if err := validate(t, sourceHashOf(0, 1), chunkHashOf(0, 1)); err != nil {
			t.Fatalf("an honest import was refused: %v", err)
		}
	})
}
