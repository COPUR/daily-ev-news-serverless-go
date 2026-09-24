package outbound

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// Regenerate the golden files with:
//
//	go test ./internal/newsletter/adapters/outbound/ -run TestGolden -update
//
// A golden change without a schema-version change is a defect: the stored
// shape is a contract with everything that has already been written.
var update = flag.Bool("update", false, "rewrite the golden files")

// itemBudgetBytes is ADR-0003 clause 7's per-item budget, NFR-CAP-001's
// recorded 256 KiB. It was fixed before any measurement below.
const itemBudgetBytes = 256 * 1024

const (
	goldenNewsletter = "nws_5k2m9q4x7b3vn8htgpr61z"
	articleOne       = "art_2m9q4x7k3b8vn5htgpr61z"
	articleTwo       = "art_7k3b8vn5htgpr61z2m9q4x"
	articleThree     = "art_b8vn5htgpr61z2m9q4x7k3"
)

var goldenAt = time.Date(2026, 9, 12, 8, 0, 0, 0, time.UTC)

func mustId(t *testing.T, raw string) domain.NewsletterId {
	t.Helper()
	id, err := domain.ParseNewsletterId(raw)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func mustItems(t *testing.T, refs ...string) []domain.ItemRef {
	t.Helper()
	out := make([]domain.ItemRef, 0, len(refs))
	for _, ref := range refs {
		parts := strings.SplitN(ref, "@", 2)
		revision, err := strconv.ParseUint(parts[1], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		item, err := domain.NewItemRef(parts[0], revision)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, item)
	}
	return out
}

func mustTitle(t *testing.T, raw string) domain.Title {
	t.Helper()
	title, err := domain.ParseTitle(raw)
	if err != nil {
		t.Fatal(err)
	}
	return title
}

func latestOf(t *testing.T, doc *domain.NewsletterDocument) domain.Version {
	t.Helper()
	created := doc.NewVersions()
	if len(created) == 0 {
		t.Fatal("the document created no version in this test")
	}
	return created[len(created)-1]
}

// goldenDocument is a fully populated, deterministic document: a person's first
// version, a model's second, and an approval of the second.
func goldenDocument(t *testing.T, scope sk.DataScope) *domain.NewsletterDocument {
	t.Helper()
	editor, err := domain.ByPerson("editor-7")
	if err != nil {
		t.Fatal(err)
	}
	model, err := domain.ByModel("local/qwen", "editor-7")
	if err != nil {
		t.Fatal(err)
	}
	doc, _, err := domain.Draft(scope, mustId(t, goldenNewsletter), mustTitle(t, "EV Weekly, issue 12"),
		sk.ContentHashOf([]byte("the corridor opens in March")),
		mustItems(t, articleOne+"@1", articleTwo+"@1"), editor, goldenAt)
	if err != nil {
		t.Fatalf("Draft: %v", err)
	}
	if _, err := doc.AddVersion(sk.ContentHashOf([]byte("the corridor opens in March, with forty bays")),
		mustItems(t, articleOne+"@2", articleTwo+"@1", articleThree+"@1"), model, goldenAt.Add(time.Minute)); err != nil {
		t.Fatalf("AddVersion: %v", err)
	}
	current := latestOf(t, doc)
	if _, err := doc.Approve("chief-3", current, 2, current.ContentHash(), current.Items(), goldenAt.Add(2*time.Minute)); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	return doc
}

func TestGoldenNewsletterRecords(t *testing.T) {
	p := tenanttest.Paired(t)
	doc := goldenDocument(t, p.A.Scope)

	meta, err := toDocumentRecord(p.A.Scope, doc)
	if err != nil {
		t.Fatalf("toDocumentRecord: %v", err)
	}
	assertGolden(t, "document_meta.golden.json", meta)
	for _, v := range doc.NewVersions() {
		record, err := toVersionRecord(p.A.Scope, doc.Id(), v)
		if err != nil {
			t.Fatalf("toVersionRecord: %v", err)
		}
		assertGolden(t, "document_version_"+strconv.FormatUint(v.Number(), 10)+".golden.json", record)
	}
	body := []byte("the corridor opens in March")
	record, err := toBodyRecord(p.A.Scope, sk.ContentHashOf(body), body)
	if err != nil {
		t.Fatalf("toBodyRecord: %v", err)
	}
	assertGolden(t, "body.golden.json", record)
}

func assertGolden(t *testing.T, name string, value any) {
	t.Helper()
	got, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	got = append(got, byte(10))
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatalf("creating testdata: %v", err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatalf("writing golden: %v", err)
		}
		t.Logf("rewrote %s", path)
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading golden (run with -update to create it): %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from the golden file; a stored shape changed without a schema version change.\ngot:\n%s", name, got)
	}
}

// maxDocument is a Tenant A document at every bound at once: 200 versions of 50
// items each, every item at the largest revision, every name and model at its
// byte bound, a title of 200 four-byte characters, approved and sent.
func maxDocument(t *testing.T, scope sk.DataScope) *domain.NewsletterDocument {
	t.Helper()
	actor := strings.Repeat("a", domain.MaxActorBytes)
	by, err := domain.ByModel(strings.Repeat("m", domain.MaxModelBytes), actor)
	if err != nil {
		t.Fatal(err)
	}
	ids := sk.NewSequentialIdGenerator()
	items := make([]domain.ItemRef, 0, domain.MaxItemsPerVersion)
	for i := 0; i < domain.MaxItemsPerVersion; i++ {
		item, err := domain.NewItemRef("art_"+ids.NewId(), ^uint64(0))
		if err != nil {
			t.Fatal(err)
		}
		items = append(items, item)
	}
	title := mustTitle(t, strings.Repeat(string(rune(0x1D11E)), domain.MaxTitleLength))
	doc, _, err := domain.Draft(scope, mustId(t, goldenNewsletter), title,
		sk.ContentHashOf([]byte("version 1")), items, by, goldenAt)
	if err != nil {
		t.Fatalf("Draft: %v", err)
	}
	for n := 2; n <= domain.MaxVersionsPerDocument; n++ {
		if _, err := doc.AddVersion(sk.ContentHashOf([]byte("version "+strconv.Itoa(n))), items, by, goldenAt); err != nil {
			t.Fatalf("version %d: %v", n, err)
		}
	}
	current := latestOf(t, doc)
	if _, err := doc.Approve(actor, current, current.Number(), current.ContentHash(), current.Items(), goldenAt); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if _, err := doc.MarkSent(actor, goldenAt); err != nil {
		t.Fatalf("MarkSent: %v", err)
	}
	return doc
}

// A document at every bound keeps every one of its items, META and each
// version, inside the 256 KiB item budget (NFR-CAP-001). The measure is the
// marshalled record, keys included; JSON framing overstates DynamoDB's own
// item size (attribute names plus UTF-8 values), so passing here is the
// stricter test.
func TestADocumentAtItsBoundsFitsTheItemBudget(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	doc := maxDocument(t, p.A.Scope)
	if err := store.Documents().Create(context.Background(), p.A.Scope, testFences, doc, nil); err != nil {
		t.Fatalf("Create: %v", err)
	}
	pk, err := DocumentPartitionKey(p.A.Scope, doc.Id())
	if err != nil {
		t.Fatal(err)
	}

	var metas, versions, largestMeta, largestVersion int
	for _, r := range store.rows {
		if r.pk != pk.String() {
			continue
		}
		var record any
		switch {
		case r.document != nil:
			record = r.document
		case r.version != nil:
			record = r.version
		default:
			t.Fatalf("the document partition holds a %s item", r.kind)
		}
		raw, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		if len(raw) > itemBudgetBytes {
			t.Errorf("the %s item %s is %d bytes, over the %d-byte budget", r.kind, r.sk, len(raw), itemBudgetBytes)
		}
		if r.document != nil {
			metas++
			largestMeta = max(largestMeta, len(raw))
		} else {
			versions++
			largestVersion = max(largestVersion, len(raw))
		}
	}
	if metas != 1 || versions != domain.MaxVersionsPerDocument {
		t.Fatalf("the partition holds %d META and %d version items, want 1 and %d", metas, versions, domain.MaxVersionsPerDocument)
	}
	t.Logf("largest META item %d bytes, largest version item %d bytes, budget %d bytes", largestMeta, largestVersion, itemBudgetBytes)
}

// The item-list byte bound is what the version item's budget rests on, not the
// article id grammar. A version record whose list renders to exactly
// domain.MaxItemsBytes, with every other field at its bound, still fits.
func TestTheItemListByteBoundFitsTheVersionItemBudget(t *testing.T) {
	p := tenanttest.Paired(t)
	pk, err := DocumentPartitionKey(p.A.Scope, mustId(t, goldenNewsletter))
	if err != nil {
		t.Fatal(err)
	}
	sortKey, err := VersionSortKey(domain.MaxVersionsPerDocument)
	if err != nil {
		t.Fatal(err)
	}
	revision := ^uint64(0)
	perItem := len(strconv.FormatUint(revision, 10)) + 1
	items := make([]itemRecord, 0, domain.MaxItemsPerVersion)
	rendered := 0
	for i := 0; i < domain.MaxItemsPerVersion; i++ {
		size := domain.MaxItemsBytes/domain.MaxItemsPerVersion - perItem
		if i == domain.MaxItemsPerVersion-1 {
			size = domain.MaxItemsBytes - rendered - perItem
		}
		items = append(items, itemRecord{ArticleId: strings.Repeat("a", size), Revision: revision})
		rendered += size + perItem
	}
	if rendered != domain.MaxItemsBytes {
		t.Fatalf("the fixture renders %d item bytes, want exactly %d", rendered, domain.MaxItemsBytes)
	}
	invPK, invSK, err := inventoryKeys(p.A.Scope, pk, sortKey)
	if err != nil {
		t.Fatal(err)
	}
	tenant, _ := p.A.Scope.TenantId()
	record := versionRecord{
		PK: pk.String(), SK: sortKey.String(), InvPK: invPK, InvSK: invSK, SchemaVersion: schemaVersion,
		TenantId: tenant.String(), NewsletterId: goldenNewsletter, Number: domain.MaxVersionsPerDocument,
		ContentHash: sk.ContentHashOf(nil).String(), Items: items,
		Actor: strings.Repeat("a", domain.MaxActorBytes), Model: strings.Repeat("m", domain.MaxModelBytes),
		ByModel: true, DerivedFrom: domain.MaxVersionsPerDocument - 1, CreatedAt: goldenAt,
	}
	raw, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > itemBudgetBytes {
		t.Errorf("a version item at the item-list byte bound is %d bytes, over the %d-byte budget", len(raw), itemBudgetBytes)
	}
	t.Logf("a version item at the item-list byte bound is %d bytes, budget %d bytes", len(raw), itemBudgetBytes)
}

func resetReads(s *Store) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads = map[string]int{}
}

func readsOf(s *Store) map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]int, len(s.reads))
	for kind, n := range s.reads {
		out[kind] = n
	}
	return out
}

func newService(t *testing.T, store *Store) *application.Service {
	t.Helper()
	svc, err := application.NewService(store.Documents(), store.Bodies(), sk.NewFixedClock(goldenAt), sk.NewSequentialIdGenerator())
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

// seed creates a Tenant A document with the given number of versions through
// the service, as a caller would.
func seed(t *testing.T, svc *application.Service, tctx sk.TenantContext, raw string, versions int) application.DocumentResult {
	t.Helper()
	ctx := context.Background()
	doc, err := svc.CreateNewsletter(ctx, tctx, application.CreateNewsletterCommand{
		NewsletterId: raw, Title: "EV Weekly", Body: []byte("version 1"),
		Items: []application.ItemInput{{ArticleId: articleOne, Revision: 1}},
	})
	if err != nil {
		t.Fatalf("CreateNewsletter: %v", err)
	}
	for n := 2; n <= versions; n++ {
		if doc, err = svc.AddVersion(ctx, tctx, application.AddVersionCommand{
			NewsletterId: doc.Id, ExpectedVersion: doc.Version, Body: []byte("version " + strconv.Itoa(n)),
			Items: []application.ItemInput{{ArticleId: articleOne, Revision: uint64(n)}},
		}); err != nil {
			t.Fatalf("AddVersion: %v", err)
		}
	}
	return doc
}

// The listing reads document items through the sparse index and no version
// item at all, however long each document's history is (ADR-0003 clause 11.1).
func TestTheListingReadsNoVersionItem(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	svc := newService(t, store)
	for _, raw := range []string{"nws_1k2m9q4x7b3vn8htgpr61z", "nws_2k2m9q4x7b3vn8htgpr61z", "nws_3k2m9q4x7b3vn8htgpr61z"} {
		seed(t, svc, p.A.Context, raw, 5)
	}

	resetReads(store)
	page, err := svc.ListNewsletters(context.Background(), p.A.Context, "", application.PageRequest{})
	if err != nil {
		t.Fatalf("ListNewsletters: %v", err)
	}
	if len(page.Items) != 3 || page.Items[0].VersionCount != 5 || page.Items[0].LatestVersion != 5 {
		t.Fatalf("the listing is %+v", page)
	}
	reads := readsOf(store)
	if reads[kindVersion] != 0 || reads[kindBody] != 0 {
		t.Errorf("the listing read %d version and %d body items", reads[kindVersion], reads[kindBody])
	}
	if reads[kindDocument] != 3 {
		t.Errorf("the listing read %d document items, want 3", reads[kindDocument])
	}

	// A page boundary resumes after the last id, from an id, not a key.
	first, err := svc.ListNewsletters(context.Background(), p.A.Context, "", application.PageRequest{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Items) != 2 || first.NextCursor != first.Items[1].Id {
		t.Fatalf("the first page is %+v", first)
	}
	second, err := svc.ListNewsletters(context.Background(), p.A.Context, "", application.PageRequest{Limit: 2, Cursor: first.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Items) != 1 || second.Items[0].Id != "nws_3k2m9q4x7b3vn8htgpr61z" || second.NextCursor != "" {
		t.Fatalf("the second page is %+v", second)
	}
	if _, err := svc.ListNewsletters(context.Background(), p.A.Context, "", application.PageRequest{Cursor: "TENANT#x"}); !errors.Is(err, application.ErrInvalidCommand) {
		t.Error("a cursor this listing never issued was accepted")
	}
}

// A command reload reads the document item and, at most, the one version the
// command needs; a read of one version reads that version and nothing else of
// the history.
func TestACommandReloadReadsTheDocumentAndOnlyTheVersionItNeeds(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	svc := newService(t, store)
	ctx := context.Background()
	doc := seed(t, svc, p.A.Context, goldenNewsletter, 10)

	expect := func(name string, documents, versions int) {
		t.Helper()
		reads := readsOf(store)
		if reads[kindDocument] != documents || reads[kindVersion] != versions {
			t.Errorf("%s read %d document and %d version items, want %d and %d",
				name, reads[kindDocument], reads[kindVersion], documents, versions)
		}
		resetReads(store)
	}

	resetReads(store)
	if doc, _ = svc.AddVersion(ctx, p.A.Context, application.AddVersionCommand{
		NewsletterId: doc.Id, ExpectedVersion: doc.Version, Body: []byte("version 11"),
		Items: []application.ItemInput{{ArticleId: articleTwo, Revision: 1}},
	}); doc.LatestVersion != 11 {
		t.Fatalf("the new version is %+v", doc)
	}
	expect("a new version", 1, 0)

	if _, err := svc.GetNewsletter(ctx, p.A.Context, "", doc.Id); err != nil {
		t.Fatal(err)
	}
	expect("a document read", 1, 0)

	if _, _, err := svc.GetVersion(ctx, p.A.Context, "", doc.Id, 3); err != nil {
		t.Fatal(err)
	}
	expect("a version read", 1, 1)

	approved, err := svc.Approve(ctx, p.A.Context, application.ApproveCommand{
		NewsletterId: doc.Id, ExpectedVersion: doc.Version, VersionNumber: 11, ContentHash: doc.LatestHash,
		Items: []application.ItemInput{{ArticleId: articleTwo, Revision: 1}},
	})
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	expect("an approval", 1, 1)

	rolled, err := svc.RollBack(ctx, p.A.Context, application.RollBackCommand{
		NewsletterId: doc.Id, ExpectedVersion: approved.Version, ToVersion: 2,
	})
	if err != nil {
		t.Fatalf("RollBack: %v", err)
	}
	expect("a rollback", 1, 1)
	if rolled.VersionCount != 12 || rolled.ApprovedBy != "" {
		t.Errorf("the rolled-back document is %+v", rolled)
	}
}

// snapshot is every item key the store holds, so a refused write can be shown
// to have written nothing.
func snapshot(s *Store) map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]bool, len(s.rows))
	for key := range s.rows {
		out[key] = true
	}
	return out
}

func sameItems(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for key := range a {
		if !b[key] {
			return false
		}
	}
	return true
}

// A save is one single-scope transaction: META, the new version and the facts
// land together or not at all, under conditions checked before anything is
// written.
func TestASaveIsOneTransactionOrNothing(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	editor, err := domain.ByPerson("editor-7")
	if err != nil {
		t.Fatal(err)
	}
	fresh := func(store *Store) *domain.NewsletterDocument {
		t.Helper()
		doc, events, err := domain.Draft(p.A.Scope, mustId(t, goldenNewsletter), mustTitle(t, "EV Weekly"),
			sk.ContentHashOf([]byte("one")), mustItems(t, articleOne+"@1"), editor, goldenAt)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Documents().Create(ctx, p.A.Scope, testFences, doc, events); err != nil {
			t.Fatalf("Create: %v", err)
		}
		loaded, err := store.Documents().Load(ctx, p.A.Scope, doc.Id())
		if err != nil {
			t.Fatal(err)
		}
		return loaded
	}
	revise := func(doc *domain.NewsletterDocument) []domain.Event {
		t.Helper()
		events, err := doc.AddVersion(sk.ContentHashOf([]byte("two")), mustItems(t, articleTwo+"@1"), editor, goldenAt)
		if err != nil {
			t.Fatal(err)
		}
		return events
	}

	t.Run("a second create is refused", func(t *testing.T) {
		store := newStore(t)
		doc := fresh(store)
		before := snapshot(store)
		again, events, _ := domain.Draft(p.A.Scope, doc.Id(), doc.Title(), sk.ContentHashOf([]byte("one")),
			mustItems(t, articleOne+"@1"), editor, goldenAt)
		if err := store.Documents().Create(ctx, p.A.Scope, testFences, again, events); !isCode(err, application.CodeAlreadyExists) {
			t.Errorf("a second create was accepted: %v", err)
		}
		if !sameItems(before, snapshot(store)) {
			t.Error("a refused create wrote something")
		}
	})

	t.Run("a stale writer is refused", func(t *testing.T) {
		store := newStore(t)
		doc := fresh(store)
		stale := doc.Version()
		events := revise(doc)
		if err := store.Documents().Save(ctx, p.A.Scope, testFences, doc, stale, events); err != nil {
			t.Fatalf("Save: %v", err)
		}
		before := snapshot(store)
		again, err := store.Documents().Load(ctx, p.A.Scope, doc.Id())
		if err != nil {
			t.Fatal(err)
		}
		events = revise(again)
		if err := store.Documents().Save(ctx, p.A.Scope, testFences, again, stale, events); !isCode(err, application.CodeVersionConflict) {
			t.Errorf("a stale save was accepted: %v", err)
		}
		if !sameItems(before, snapshot(store)) {
			t.Error("a refused save wrote something")
		}
	})

	t.Run("a version that already exists is never overwritten", func(t *testing.T) {
		store := newStore(t)
		doc := fresh(store)
		expected := doc.Version()
		events := revise(doc)
		// Another writer's version 2 is already there, as it would be after a
		// race the META condition alone did not see.
		pk, _ := DocumentPartitionKey(p.A.Scope, doc.Id())
		sortKey, _ := VersionSortKey(2)
		store.mu.Lock()
		store.rows[rowKey(pk.String(), sortKey.String())] = row{pk: pk.String(), sk: sortKey.String(), kind: kindVersion, version: &versionRecord{}}
		store.mu.Unlock()
		before := snapshot(store)
		if err := store.Documents().Save(ctx, p.A.Scope, testFences, doc, expected, events); !isCode(err, application.CodeVersionConflict) {
			t.Errorf("a version was written over an existing one: %v", err)
		}
		if !sameItems(before, snapshot(store)) {
			t.Error("a refused save wrote something")
		}
		if loaded, err := store.Documents().Load(ctx, p.A.Scope, doc.Id()); err != nil || loaded.Version() != expected {
			t.Errorf("a refused save moved the document: %v", err)
		}
	})

	t.Run("a fact of another scope refuses the whole write", func(t *testing.T) {
		store := newStore(t)
		doc := fresh(store)
		expected := doc.Version()
		events := revise(doc)
		foreign, foreignEvents, err := domain.Draft(p.B.Scope, doc.Id(), doc.Title(), sk.ContentHashOf([]byte("one")),
			mustItems(t, articleOne+"@1"), editor, goldenAt)
		if err != nil || foreign == nil {
			t.Fatal(err)
		}
		before := snapshot(store)
		pending, err := store.OutboxOf(ctx, p.A.Scope, doc.Id())
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Documents().Save(ctx, p.A.Scope, testFences, doc, expected, append(events, foreignEvents...)); err == nil {
			t.Error("a fact of another scope was written to this outbox")
		}
		if !sameItems(before, snapshot(store)) {
			t.Error("a refused save left part of its write behind")
		}
		after, _ := store.OutboxOf(ctx, p.A.Scope, doc.Id())
		if len(after) != len(pending) || len(store.PendingIndexRows()) != 1 {
			t.Errorf("the outbox grew from %d to %d facts on a refused save", len(pending), len(after))
		}
	})

	t.Run("a head that disagrees with its versions is refused", func(t *testing.T) {
		store := newStore(t)
		doc := fresh(store)
		expected := doc.Version()
		revise(doc)
		// A reloaded document has no new versions but a head that moved: the
		// store refuses to record a head no version item backs.
		loaded, err := store.Documents().Load(ctx, p.A.Scope, doc.Id())
		if err != nil {
			t.Fatal(err)
		}
		moved, err := domain.Rehydrate(p.A.Scope, loaded.Id(), loaded.Title(), loaded.State(), doc.Latest(),
			loaded.Approval(), loaded.SentAt(), loaded.Version()+1, loaded.CreatedAt(), loaded.UpdatedAt())
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Documents().Save(ctx, p.A.Scope, testFences, moved, expected, nil); !isCode(err, application.CodeVersionConflict) {
			t.Errorf("a head with no version item behind it was written: %v", err)
		}
	})
}

func isCode(err error, code application.Code) bool {
	return errors.Is(err, &application.Error{Code: code})
}
