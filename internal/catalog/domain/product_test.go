package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// A product's identity is stable across imports because it is derived from the
// vendor's key, and a vendor's several spellings of one key are one product.
func TestAProductKeepsOneIdentityAcrossImportsAndSpellings(t *testing.T) {
	first := product(t, "EV-1234", "Wallbox 11kW", "Chargers", firstImport(t), 1)
	later := product(t, "ev-1234", "Wallbox 11 kW", "Home chargers", secondImport(t), 3)

	if first.Id() != later.Id() {
		t.Fatalf("one vendor key produced two identities: %s and %s", first.Id(), later.Id())
	}
	if first.Sku() != later.Sku() {
		t.Errorf("the vendor key was not canonicalised: %q and %q", first.Sku(), later.Sku())
	}
	if err := sk.ValidateOpaqueId("prd", first.Id().String()); err != nil {
		t.Errorf("a derived product id failed its own grammar: %v", err)
	}
	// Different keys are different products.
	other := product(t, "EV-5678", "Wallbox 22kW", "Chargers", firstImport(t), 1)
	if other.Id() == first.Id() {
		t.Error("two vendor keys produced one identity")
	}

	// Provenance says which import and chunk stated it, and the two statements
	// differ because they came from different imports.
	if first.ImportId() != firstImport(t) || first.Chunk() != 1 {
		t.Errorf("the provenance is %s chunk %d", first.ImportId(), first.Chunk())
	}
	if first.SameFactsAs(later) {
		t.Error("two different statements about one product compare as the same facts")
	}
	same := product(t, "EV-1234", "Wallbox 11kW", "Chargers", secondImport(t), 9)
	if !first.SameFactsAs(same) {
		t.Error("the same facts stated by two imports do not compare equal")
	}
	var zero domain.CatalogProduct
	if !zero.IsZero() || !domain.ProductIdFor(domain.Sku{}).IsZero() {
		t.Error("an unset product or key produces a usable identity")
	}
}

// A reclassification supersedes rather than edits. That is what keeps the
// version it came from usable as a rollback target.
func TestAReclassificationSupersedesRatherThanEdits(t *testing.T) {
	original := product(t, "EV-1234", "Wallbox 11kW", "Chargers", firstImport(t), 1)

	if _, err := original.WithCategory(reference(t, "Home chargers"), firstImport(t), 1); !errors.Is(err, domain.ErrImmutableVersion) {
		t.Fatal("a product was reclassified by the import that stated it")
	}
	if _, err := original.WithCategory(domain.Reference{}, secondImport(t), 1); !errors.Is(err, domain.ErrInvalidProduct) {
		t.Error("a reclassification named no category")
	}
	if _, err := original.WithCategory(reference(t, "Home chargers"), domain.ImportId{}, 1); !errors.Is(err, domain.ErrInvalidProduct) {
		t.Error("a reclassification named no import")
	}
	if _, err := original.WithCategory(reference(t, "Home chargers"), secondImport(t), 0); !errors.Is(err, domain.ErrInvalidProduct) {
		t.Error("a reclassification named no chunk")
	}

	moved, err := original.WithCategory(reference(t, "Home chargers"), secondImport(t), 2)
	if err != nil {
		t.Fatalf("WithCategory: %v", err)
	}
	if moved.Id() != original.Id() || moved.Sku() != original.Sku() || moved.Name() != original.Name() {
		t.Error("a reclassification changed more than the category")
	}
	if moved.Category().String() != "Home chargers" || !moved.ImportId().Equal(secondImport(t)) || moved.Chunk() != 2 {
		t.Errorf("the reclassified product is %+v", moved)
	}
	// The original is untouched, which is the whole point.
	if original.Category().String() != "Chargers" || !original.ImportId().Equal(firstImport(t)) {
		t.Errorf("the original was changed: %+v", original)
	}
}

// A product that is not well formed does not exist.
func TestAProductIsWellFormedOrItDoesNotExist(t *testing.T) {
	sku, err := domain.ParseSku("EV-1")
	if err != nil {
		t.Fatal(err)
	}
	name, err := domain.ParseName("Wallbox")
	if err != nil {
		t.Fatal(err)
	}
	vendor := reference(t, "Acme")
	id := firstImport(t)

	for label, call := range map[string]func() error{
		"no vendor key": func() error {
			_, err := domain.NewProduct(domain.Sku{}, name, vendor, vendor, vendor, 1, id, 1)
			return err
		},
		"no name": func() error {
			_, err := domain.NewProduct(sku, domain.Name{}, vendor, vendor, vendor, 1, id, 1)
			return err
		},
		"no vendor": func() error {
			_, err := domain.NewProduct(sku, name, domain.Reference{}, vendor, vendor, 1, id, 1)
			return err
		},
		"no import": func() error {
			_, err := domain.NewProduct(sku, name, vendor, vendor, vendor, 1, domain.ImportId{}, 1)
			return err
		},
		"no chunk": func() error {
			_, err := domain.NewProduct(sku, name, vendor, vendor, vendor, 1, id, 0)
			return err
		},
	} {
		if err := call(); !errors.Is(err, domain.ErrInvalidProduct) {
			t.Errorf("a product with %s was built: %v", label, err)
		}
	}
}

// The value types refuse what would make one thing look like two, or two like
// one.
func TestTheValueTypesRefuseAmbiguity(t *testing.T) {
	for label, raw := range map[string]string{
		"empty":            "",
		"blank":            "   ",
		"with a space":     "EV 1234",
		"with a slash":     "EV/1234",
		"with punctuation": "EV#1234",
		"too long":         strings.Repeat("a", 65),
	} {
		if _, err := domain.ParseSku(raw); !errors.Is(err, domain.ErrInvalidProduct) {
			t.Errorf("a vendor key %s was accepted", label)
		}
	}
	if got, err := domain.ParseSku("  EV-1234.A_b  "); err != nil || got.String() != "ev-1234.a_b" {
		t.Errorf("a padded mixed-case key became %q: %v", got, err)
	}

	// Each type has its own length bound, so the oversize case is checked
	// against the bound that actually applies to it.
	for label, raw := range map[string]string{
		"empty":     "",
		"blank":     "  ",
		"multiline": "Acme\nCharging",
	} {
		if _, err := domain.ParseReference(raw); !errors.Is(err, domain.ErrInvalidProduct) {
			t.Errorf("a reference %s was accepted", label)
		}
		if _, err := domain.ParseName(raw); !errors.Is(err, domain.ErrInvalidProduct) {
			t.Errorf("a name %s was accepted", label)
		}
	}
	if _, err := domain.ParseReference(strings.Repeat("a", domain.MaxReferenceLength+1)); !errors.Is(err, domain.ErrInvalidProduct) {
		t.Error("an oversize reference was accepted")
	}
	if _, err := domain.ParseName(strings.Repeat("a", domain.MaxNameLength+1)); !errors.Is(err, domain.ErrInvalidProduct) {
		t.Error("an oversize name was accepted")
	}
	if _, err := domain.ParseName(strings.Repeat("a", domain.MaxNameLength)); err != nil {
		t.Errorf("a name at exactly the bound was refused: %v", err)
	}

	var zeroRef domain.Reference
	if !zeroRef.IsZero() || zeroRef.Equal(zeroRef) {
		t.Error("an unset reference is usable and equal to itself")
	}
	var zeroName domain.Name
	if !zeroName.IsZero() || zeroName.String() != "" {
		t.Error("an unset name is usable")
	}
	for _, bad := range []string{"", "imp", "imp_short", "prd_2m9q4x7k3b8vn5htgpr61z"} {
		if _, err := domain.ParseImportId(bad); !errors.Is(err, domain.ErrInvalidId) {
			t.Errorf("ParseImportId(%q) was accepted", bad)
		}
	}
	for _, bad := range []string{"", "prd", "prd_short", "imp_2m9q4x7k3b8vn5htgpr61z"} {
		if _, err := domain.ParseProductId(bad); !errors.Is(err, domain.ErrInvalidId) {
			t.Errorf("ParseProductId(%q) was accepted", bad)
		}
	}
	var zeroImport domain.ImportId
	if !zeroImport.IsZero() || zeroImport.Equal(zeroImport) {
		t.Error("an unset import id is usable and equal to itself")
	}
}

// A confirmation phrase is about one specific change, so it cannot be learned
// once and reused, or captured from one request and replayed against another.
func TestAConfirmationPhraseIsBoundToWhatItConfirms(t *testing.T) {
	reclassify := sk.ContentHashOf([]byte("move 40 products from Chargers to Home chargers"))
	rollback := sk.ContentHashOf([]byte("return the catalogue to import one"))

	phrase, err := domain.ConfirmationFor("reclassify", reclassify)
	if err != nil {
		t.Fatalf("ConfirmationFor: %v", err)
	}
	if !phrase.Matches(phrase.String()) || !phrase.Matches("  "+phrase.String()+"  ") {
		t.Error("a phrase does not match itself")
	}
	if phrase.Matches("") || phrase.Matches("reclassify") || phrase.Matches("yes") {
		t.Error("a phrase matched something generic")
	}

	// A different change needs a different phrase.
	other, err := domain.ConfirmationFor("reclassify", rollback)
	if err != nil {
		t.Fatal(err)
	}
	if phrase.Matches(other.String()) {
		t.Error("a phrase for one change confirmed another")
	}
	// So does a different action over the same change.
	differentAction, err := domain.ConfirmationFor("rollback", reclassify)
	if err != nil {
		t.Fatal(err)
	}
	if phrase.Matches(differentAction.String()) {
		t.Error("a phrase for one action confirmed another")
	}
	if !strings.HasPrefix(phrase.String(), "reclassify-") {
		t.Errorf("a phrase does not name its action: %q", phrase)
	}

	for label, call := range map[string]func() error{
		"no action": func() error { _, err := domain.ConfirmationFor("", reclassify); return err },
		"no digest": func() error { _, err := domain.ConfirmationFor("reclassify", sk.ContentHash{}); return err },
	} {
		if err := call(); !errors.Is(err, domain.ErrConfirmationMissing) {
			t.Errorf("a phrase with %s was derived", label)
		}
	}
	var zero domain.ConfirmationPhrase
	if !zero.IsZero() || zero.Matches("") {
		t.Error("an unset phrase confirms something")
	}
}

// An import records who asked for it and what it supersedes, and refuses to
// supersede itself.
func TestAnImportRecordsItsProvenance(t *testing.T) {
	p := tenanttest.Paired(t)
	id := firstImport(t)
	hash := sourceOf(1)

	for label, call := range map[string]func() error{
		"no id": func() error {
			_, _, err := domain.RequestImport(p.A.Scope, domain.ImportId{}, hash, reference(t, "Acme"), 1, "ops", t0)
			return err
		},
		"no source hash": func() error {
			_, _, err := domain.RequestImport(p.A.Scope, id, sk.ContentHash{}, reference(t, "Acme"), 1, "ops", t0)
			return err
		},
		"no vendor": func() error {
			_, _, err := domain.RequestImport(p.A.Scope, id, hash, domain.Reference{}, 1, "ops", t0)
			return err
		},
		"no requester": func() error {
			_, _, err := domain.RequestImport(p.A.Scope, id, hash, reference(t, "Acme"), 1, "", t0)
			return err
		},
		"no chunks": func() error {
			_, _, err := domain.RequestImport(p.A.Scope, id, hash, reference(t, "Acme"), 0, "ops", t0)
			return err
		},
		"too many chunks": func() error {
			_, _, err := domain.RequestImport(p.A.Scope, id, hash, reference(t, "Acme"), domain.MaxChunksPerImport+1, "ops", t0)
			return err
		},
	} {
		if err := call(); err == nil {
			t.Errorf("an import with %s was requested", label)
		}
	}

	imp, _, err := domain.RequestImport(p.A.Scope, id, hash, reference(t, "Acme"), 1, "ops-7", t0)
	if err != nil {
		t.Fatal(err)
	}
	if imp.RequestedBy() != "ops-7" || !imp.SourceHash().Equal(hash) || imp.Vendor().String() != "Acme" ||
		imp.ChunkCount() != 1 || imp.RequestedAt().IsZero() || imp.UpdatedAt().IsZero() {
		t.Errorf("an import does not report itself: %+v", imp)
	}
	if err := imp.DerivedFrom(id); !errors.Is(err, domain.ErrInvalidId) {
		t.Error("an import superseded itself")
	}
	if err := imp.DerivedFrom(secondImport(t)); err != nil {
		t.Fatalf("DerivedFrom: %v", err)
	}
	if !imp.Supersedes().Equal(secondImport(t)) {
		t.Errorf("the import supersedes %s", imp.Supersedes())
	}

	// Once validated it can no longer change what it supersedes.
	if _, err := imp.ReadChunk(1, []domain.CatalogProduct{product(t, "EV-1", "A", "C", id, 1)}, chunkDigest(1), t0); err != nil {
		t.Fatal(err)
	}
	if _, err := imp.MarkValidated(t0); err != nil {
		t.Fatal(err)
	}
	if err := imp.DerivedFrom(thirdImport(t)); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Error("a validated import changed what it supersedes")
	}
	if _, err := imp.FailChunk(1, "late", t0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Error("a validated import failed a chunk afterwards")
	}

	// A rejected import records why and stays rejected.
	other, _, err := domain.RequestImport(p.A.Scope, secondImport(t), hash, reference(t, "Acme"), 1, "ops-7", t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Reject("", t0); !errors.Is(err, domain.ErrInvalidReason) {
		t.Error("an import was rejected for no reason")
	}
	if _, err := other.Reject("the vendor withdrew the file", t0); err != nil {
		t.Fatal(err)
	}
	if other.State() != domain.StateRejected || other.Reason() == "" {
		t.Errorf("the rejected import is %+v", other)
	}
	if _, err := other.ReadChunk(1, nil, chunkDigest(1), t0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Error("a rejected import took a chunk")
	}

	// Chunk bookkeeping is reported.
	chunks := imp.Chunks()
	if len(chunks) != 1 || !chunks[0].Validated() || chunks[0].ProductCount() != 1 ||
		chunks[0].Number() != 1 || chunks[0].Problem() != "" || len(chunks[0].Products()) != 1 {
		t.Errorf("the chunk is %+v", chunks[0])
	}
	if imp.ProductCount() != 1 || len(imp.Products()) != 1 {
		t.Errorf("the import states %d products", imp.ProductCount())
	}
}
