package domain_test

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

var t0 = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

// chunkDigest is the digest a reader would report for one chunk's raw bytes.
func chunkDigest(number uint32) sk.ContentHash {
	return sk.ContentHashOf([]byte("chunk-bytes-" + strconv.FormatUint(uint64(number), 10)))
}

// sourceOf is the digest a caller declares for a file of count chunks, computed
// by the rule the import checks against. A test that declared some other value
// would be declaring a file it never loads, which is now refused.
func sourceOf(count uint32) sk.ContentHash {
	digests := make([]domain.ChunkDigest, 0, count)
	for n := uint32(1); n <= count; n++ {
		digests = append(digests, domain.ChunkDigest{Number: n, Digest: chunkDigest(n)})
	}
	return domain.SourceDigestOf(digests)
}

func importId(t *testing.T, body string) domain.ImportId {
	t.Helper()
	id, err := domain.ParseImportId("imp_" + body)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func firstImport(t *testing.T) domain.ImportId  { return importId(t, "2m9q4x7k3b8vn5htgpr61z") }
func secondImport(t *testing.T) domain.ImportId { return importId(t, "7h3k9m2q4x8vn5btgpr61z") }
func thirdImport(t *testing.T) domain.ImportId  { return importId(t, "4k7m2q9x3b8vn5htgpr61z") }

func reference(t *testing.T, raw string) domain.Reference {
	t.Helper()
	r, err := domain.ParseReference(raw)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// product states one product for an import and chunk.
func product(t *testing.T, sku, name, category string, id domain.ImportId, chunk uint32) domain.CatalogProduct {
	t.Helper()
	parsedSku, err := domain.ParseSku(sku)
	if err != nil {
		t.Fatal(err)
	}
	parsedName, err := domain.ParseName(name)
	if err != nil {
		t.Fatal(err)
	}
	p, err := domain.NewProduct(parsedSku, parsedName, reference(t, "Acme Charging"),
		reference(t, category), reference(t, "Rotterdam"), 12, id, chunk)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// validated builds a complete, checked import of one chunk.
func validated(t *testing.T, scope sk.DataScope, id domain.ImportId, category string) *domain.CatalogImport {
	t.Helper()
	imp, _, err := domain.RequestImport(scope, id, sourceOf(1),
		reference(t, "Acme Charging"), 1, "ops-7", t0)
	if err != nil {
		t.Fatalf("RequestImport: %v", err)
	}
	if _, err := imp.ReadChunk(1, []domain.CatalogProduct{
		product(t, "EV-1234", "Wallbox 11kW", category, id, 1),
		product(t, "EV-5678", "Wallbox 22kW", category, id, 1),
	}, chunkDigest(1), t0); err != nil {
		t.Fatalf("ReadChunk: %v", err)
	}
	if _, err := imp.MarkValidated(t0); err != nil {
		t.Fatalf("MarkValidated: %v", err)
	}
	return imp
}

// Nothing becomes visible until every declared chunk has been read and checked.
// A missing chunk and a failed chunk are both incomplete.
func TestNothingIsVisibleUntilEveryChunkHasBeenChecked(t *testing.T) {
	p := tenanttest.Paired(t)
	id := firstImport(t)

	imp, events, err := domain.RequestImport(p.A.Scope, id, sourceOf(3),
		reference(t, "Acme Charging"), 3, "ops-7", t0)
	if err != nil {
		t.Fatalf("RequestImport: %v", err)
	}
	if imp.State() != domain.StateReceived || len(events) != 1 {
		t.Fatalf("a new import is %s with facts %v", imp.State(), names(events))
	}

	// Two of three chunks read: still incomplete.
	for _, chunk := range []uint32{1, 2} {
		if _, err := imp.ReadChunk(chunk, []domain.CatalogProduct{
			product(t, "EV-000"+string(rune('0'+chunk)), "Wallbox", "Chargers", id, chunk),
		}, chunkDigest(chunk), t0); err != nil {
			t.Fatalf("ReadChunk %d: %v", chunk, err)
		}
	}
	if imp.State() != domain.StateValidating {
		t.Fatalf("a partly read import is %s", imp.State())
	}
	if _, err := imp.MarkValidated(t0); !errors.Is(err, domain.ErrValidationIncomplete) {
		t.Fatalf("a partial file was validated: %v", err)
	}

	// The third chunk fails. Complete in count, still not checked.
	if _, err := imp.FailChunk(3, "the vendor file ended mid-record", t0); err != nil {
		t.Fatalf("FailChunk: %v", err)
	}
	if _, err := imp.MarkValidated(t0); !errors.Is(err, domain.ErrValidationIncomplete) {
		t.Fatalf("a file with a failed chunk was validated: %v", err)
	}

	// And it cannot be activated either, which is the rule that matters.
	catalog, err := domain.NewCatalog(p.A.Scope, t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Activate(imp, "ops-7", t0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("an unvalidated import was activated: %v", err)
	}
	if !catalog.Active().IsZero() {
		t.Error("a refused activation moved the catalogue")
	}
}

// An activated version never changes again, which is what makes it something
// you can roll back to.
func TestAnActivatedVersionIsFrozenAndIsTheOnlyRollbackTarget(t *testing.T) {
	p := tenanttest.Paired(t)
	catalog, err := domain.NewCatalog(p.A.Scope, t0)
	if err != nil {
		t.Fatal(err)
	}
	first := validated(t, p.A.Scope, firstImport(t), "Chargers")
	second := validated(t, p.A.Scope, secondImport(t), "Home chargers")

	if _, err := catalog.Activate(first, "ops-7", t0); err != nil {
		t.Fatalf("Activate: %v", err)
	}
	if !catalog.Active().Equal(first.Id()) || first.State() != domain.StateActivated {
		t.Fatalf("the catalogue is on %s with the import in %s", catalog.Active(), first.State())
	}

	// The activated import takes no more chunks and cannot be rejected.
	if _, err := first.ReadChunk(1, nil, chunkDigest(1), t0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Error("an activated import accepted another chunk")
	}
	if _, err := first.Reject("changed my mind", t0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Error("an activated import was rejected afterwards")
	}

	// A second activation supersedes without touching the first.
	before := first.Version()
	if _, err := catalog.Activate(second, "ops-9", t0.Add(time.Hour)); err != nil {
		t.Fatalf("Activate second: %v", err)
	}
	if first.Version() != before || first.State() != domain.StateActivated {
		t.Error("superseding an import changed it")
	}
	if !catalog.Active().Equal(second.Id()) {
		t.Fatalf("the catalogue is on %s", catalog.Active())
	}

	// Rolling back to the first is allowed; to a merely validated one is not.
	third := validated(t, p.A.Scope, thirdImport(t), "Fast chargers")
	if _, err := catalog.RollBackTo(third.Id(), "ops-7", "the new prices were wrong", t0); !errors.Is(err, domain.ErrNotActivated) {
		t.Errorf("the catalogue rolled back to a version nobody ever saw: %v", err)
	}
	if _, err := catalog.RollBackTo(second.Id(), "ops-7", "r", t0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Error("the catalogue rolled back to the version it is already on")
	}
	if _, err := catalog.RollBackTo(first.Id(), "", "r", t0); !errors.Is(err, domain.ErrInvalidActor) {
		t.Error("a rollback by nobody was accepted")
	}
	if _, err := catalog.RollBackTo(first.Id(), "ops-7", "", t0); !errors.Is(err, domain.ErrInvalidReason) {
		t.Error("a rollback with no recorded reason was accepted")
	}

	events, err := catalog.RollBackTo(first.Id(), "ops-7", "the new prices were wrong", t0.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("RollBackTo: %v", err)
	}
	if !catalog.Active().Equal(first.Id()) {
		t.Fatalf("after rollback the catalogue is on %s", catalog.Active())
	}
	if len(events) != 2 || events[0].EventName() != domain.EventRolledBack || events[1].EventName() != domain.EventImportActivated {
		t.Fatalf("a rollback produced %v", names(events))
	}
	activated, ok := events[1].(domain.ImportActivated)
	if !ok || !activated.Rollback || activated.Replaced != second.Id().String() {
		t.Errorf("the activation fact is %+v", events[1])
	}
	// The history records it, and the rolled-back-from version is still a
	// target, because it too was once live.
	history := catalog.History()
	if len(history) != 3 || !history[2].WasRollback() || history[2].ActivatedBy() != "ops-7" {
		t.Errorf("the history is %+v", history)
	}
	if !catalog.HasActivated(second.Id()) {
		t.Error("a version that was live is no longer a rollback target")
	}
}

// The pointer switch is one write on one aggregate, so there is no moment with
// no active version or two.
func TestTheActiveVersionSwitchesInOneWrite(t *testing.T) {
	p := tenanttest.Paired(t)
	catalog, err := domain.NewCatalog(p.A.Scope, t0)
	if err != nil {
		t.Fatal(err)
	}
	first := validated(t, p.A.Scope, firstImport(t), "Chargers")

	before := catalog.Version()
	if _, err := catalog.Activate(first, "ops-7", t0); err != nil {
		t.Fatal(err)
	}
	// One version increment means one write: the import's own transition and
	// the pointer moved together.
	if catalog.Version() != before+1 {
		t.Errorf("activation took %d catalogue writes", catalog.Version()-before)
	}
	if first.State() != domain.StateActivated {
		t.Error("the import was not activated by the same call that moved the pointer")
	}

	// Activating the same import again is refused rather than absorbed.
	if _, err := catalog.Activate(first, "ops-7", t0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Error("the live version was activated again")
	}
	if _, err := catalog.Activate(nil, "ops-7", t0); !errors.Is(err, domain.ErrInvalidId) {
		t.Error("activation with no import was accepted")
	}
	if _, err := catalog.Activate(validated(t, p.A.Scope, secondImport(t), "x"), "", t0); !errors.Is(err, domain.ErrInvalidActor) {
		t.Error("activation by nobody was accepted")
	}
}

// TestTenantIsolationACatalogueNeverActivatesAnotherTenantsImport keeps the
// scope on the aggregate rather than on the caller's word.
func TestTenantIsolationACatalogueNeverActivatesAnotherTenantsImport(t *testing.T) {
	p := tenanttest.Paired(t)
	mine, err := domain.NewCatalog(p.A.Scope, t0)
	if err != nil {
		t.Fatal(err)
	}
	theirs := validated(t, p.B.Scope, firstImport(t), "Chargers")

	if _, err := mine.Activate(theirs, "ops-7", t0); !errors.Is(err, domain.ErrInvalidScope) {
		t.Fatalf("tenant A's catalogue activated tenant B's import: %v", err)
	}
	if !mine.Active().IsZero() || theirs.State() == domain.StateActivated {
		t.Error("the refused activation had an effect")
	}

	for name, scope := range map[string]sk.DataScope{"platform": sk.PlatformScope(), "unset": {}} {
		if _, err := domain.NewCatalog(scope, t0); !errors.Is(err, domain.ErrInvalidScope) {
			t.Errorf("a catalogue was created under the %s scope", name)
		}
		if _, _, err := domain.RequestImport(scope, firstImport(t), sourceOf(1),
			reference(t, "Acme"), 1, "ops-7", t0); !errors.Is(err, domain.ErrInvalidScope) {
			t.Errorf("an import was requested under the %s scope", name)
		}
	}

	own := validated(t, p.A.Scope, secondImport(t), "Chargers")
	events, err := mine.Activate(own, "ops-7", t0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if !e.Scope().Equal(p.A.Scope) || e.Scope().Equal(p.B.Scope) {
			t.Errorf("a fact escaped its scope: %+v", e)
		}
	}
}

// A chunk is accounted for once, and a product appears once across the file.
func TestAChunkIsReadOnceAndAProductAppearsOnce(t *testing.T) {
	p := tenanttest.Paired(t)
	id := firstImport(t)
	imp, _, err := domain.RequestImport(p.A.Scope, id, sourceOf(2),
		reference(t, "Acme"), 2, "ops-7", t0)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := imp.ReadChunk(1, []domain.CatalogProduct{product(t, "EV-1", "A", "C", id, 1)}, chunkDigest(1), t0); err != nil {
		t.Fatal(err)
	}
	if _, err := imp.ReadChunk(1, []domain.CatalogProduct{product(t, "EV-2", "B", "C", id, 1)}, chunkDigest(1), t0); !errors.Is(err, domain.ErrDuplicateChunk) {
		t.Error("a chunk was read twice")
	}
	if _, err := imp.FailChunk(1, "late failure", t0); !errors.Is(err, domain.ErrDuplicateChunk) {
		t.Error("a chunk already read was then failed")
	}
	for _, bad := range []uint32{0, 3, 99} {
		if _, err := imp.ReadChunk(bad, nil, chunkDigest(bad), t0); !errors.Is(err, domain.ErrChunkOutOfRange) {
			t.Errorf("chunk %d outside the declared range was accepted", bad)
		}
	}
	// One chunk stating the same product twice.
	if _, err := imp.ReadChunk(2, []domain.CatalogProduct{
		product(t, "EV-9", "A", "C", id, 2), product(t, "EV-9", "A", "C", id, 2),
	}, chunkDigest(2), t0); !errors.Is(err, domain.ErrDuplicateProduct) {
		t.Error("one chunk stated the same product twice")
	}
	// Two chunks stating the same product: caught at completeness, because no
	// single chunk is wrong.
	if _, err := imp.ReadChunk(2, []domain.CatalogProduct{product(t, "EV-1", "A", "C", id, 2)}, chunkDigest(2), t0); err != nil {
		t.Fatal(err)
	}
	if _, err := imp.MarkValidated(t0); !errors.Is(err, domain.ErrDuplicateProduct) {
		t.Errorf("two chunks stated the same product and it validated: %v", err)
	}

	// A product belonging to another import or naming another chunk is refused.
	other, _, err := domain.RequestImport(p.A.Scope, secondImport(t), sourceOf(2),
		reference(t, "Acme"), 1, "ops-7", t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.ReadChunk(1, []domain.CatalogProduct{product(t, "EV-1", "A", "C", id, 1)}, chunkDigest(1), t0); !errors.Is(err, domain.ErrInvalidProduct) {
		t.Error("an import accepted another import's product")
	}
	if _, err := other.ReadChunk(1, []domain.CatalogProduct{product(t, "EV-1", "A", "C", other.Id(), 2)}, chunkDigest(1), t0); !errors.Is(err, domain.ErrInvalidProduct) {
		t.Error("a product naming another chunk was accepted")
	}
}

// The state table is the specification, self-transitions included.
func TestTheImportStateTableIsTheSpecification(t *testing.T) {
	legal := map[string]bool{
		"RECEIVED>VALIDATING": true, "RECEIVED>REJECTED": true,
		"VALIDATING>VALIDATED": true, "VALIDATING>REJECTED": true,
		"VALIDATED>ACTIVATED": true, "VALIDATED>REJECTED": true,
	}
	states := domain.AllImportStates()
	if len(states) != 5 {
		t.Fatalf("there are %d states", len(states))
	}
	for _, from := range states {
		for _, to := range states {
			k := from.String() + ">" + to.String()
			err := domain.CheckTransition(from, to)
			if legal[k] && err != nil {
				t.Errorf("%s is refused: %v", k, err)
			}
			if !legal[k] && err == nil {
				t.Errorf("%s is allowed", k)
			}
		}
	}
	if !domain.StateActivated.IsTerminal() || !domain.StateRejected.IsTerminal() {
		t.Error("the terminal states are wrong")
	}
	if !domain.StateActivated.IsVisible() || domain.StateValidated.IsVisible() {
		t.Error("a validated import is visible, or an activated one is not")
	}
	for _, bad := range []string{"", "received", "LIVE", "ACTIVE"} {
		if _, err := domain.ParseImportState(bad); !errors.Is(err, domain.ErrUnknownState) {
			t.Errorf("ParseImportState(%q) was accepted", bad)
		}
	}
}

// A stored import or catalogue is re-checked when it is read back.
func TestStoredStateIsRecheckedWhenItIsReadBack(t *testing.T) {
	p := tenanttest.Paired(t)
	id := firstImport(t)
	hash := sk.ContentHashOf([]byte("f"))
	vendor := reference(t, "Acme")
	good := []domain.Chunk{}

	// A stored import claiming to be validated with no chunks is refused.
	if _, err := domain.RehydrateImport(p.A.Scope, id, hash, vendor, domain.StateValidated,
		2, good, "", domain.ImportId{}, "ops-7", 1, t0, t0); !errors.Is(err, domain.ErrValidationIncomplete) {
		t.Error("a stored import claimed validation it did not have")
	}
	for name, call := range map[string]func() error{
		"platform scope": func() error {
			_, err := domain.RehydrateImport(sk.PlatformScope(), id, hash, vendor, domain.StateReceived, 1, nil, "", domain.ImportId{}, "ops-7", 1, t0, t0)
			return err
		},
		"no source hash": func() error {
			_, err := domain.RehydrateImport(p.A.Scope, id, sk.ContentHash{}, vendor, domain.StateReceived, 1, nil, "", domain.ImportId{}, "ops-7", 1, t0, t0)
			return err
		},
		"no version": func() error {
			_, err := domain.RehydrateImport(p.A.Scope, id, hash, vendor, domain.StateReceived, 1, nil, "", domain.ImportId{}, "ops-7", 0, t0, t0)
			return err
		},
		"unknown state": func() error {
			_, err := domain.RehydrateImport(p.A.Scope, id, hash, vendor, domain.ImportState("LIVE"), 1, nil, "", domain.ImportId{}, "ops-7", 1, t0, t0)
			return err
		},
		"rejected with no reason": func() error {
			_, err := domain.RehydrateImport(p.A.Scope, id, hash, vendor, domain.StateRejected, 1, nil, "", domain.ImportId{}, "ops-7", 1, t0, t0)
			return err
		},
		"an out-of-range chunk count": func() error {
			_, err := domain.RehydrateImport(p.A.Scope, id, hash, vendor, domain.StateReceived, domain.MaxChunksPerImport+1, nil, "", domain.ImportId{}, "ops-7", 1, t0, t0)
			return err
		},
	} {
		if err := call(); err == nil {
			t.Errorf("a stored import with %s was accepted", name)
		}
	}

	// A stored catalogue whose pointer disagrees with its history is refused.
	activation := []domain.Activation{}
	if _, err := domain.RehydrateCatalog(p.A.Scope, id, activation, 1, t0, t0); !errors.Is(err, domain.ErrNotActivated) {
		t.Error("a stored catalogue had an active version it never activated")
	}
	if _, err := domain.RehydrateCatalog(sk.PlatformScope(), domain.ImportId{}, nil, 1, t0, t0); !errors.Is(err, domain.ErrInvalidScope) {
		t.Error("a catalogue rebuilt under the platform scope")
	}
	if _, err := domain.RehydrateCatalog(p.A.Scope, domain.ImportId{}, nil, 0, t0, t0); !errors.Is(err, domain.ErrVersionConflict) {
		t.Error("a stored catalogue with no version was accepted")
	}
	empty, err := domain.RehydrateCatalog(p.A.Scope, domain.ImportId{}, nil, 1, t0, t0)
	if err != nil || !empty.Active().IsZero() || len(empty.History()) != 0 {
		t.Errorf("an empty catalogue did not rebuild: %+v %v", empty, err)
	}
}

func names(events []domain.Event) []string {
	out := make([]string, 0, len(events))
	for _, e := range events {
		out = append(out, e.EventName())
	}
	return out
}
