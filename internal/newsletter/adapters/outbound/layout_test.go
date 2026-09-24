package outbound

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/memtable"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// These are the fixtures data key plan slice DKP-03 names. The item budget is
// enforced by internal/platform/memtable, so a layout that let a document grow
// past 256 KiB would fail here, as it would on DynamoDB (DKB-04).
//
// Regenerate the golden files with:
//
//	go test ./internal/newsletter/adapters/outbound/ -run TestGolden -update
//
// A golden change without a schema-version change is a defect.
var update = flag.Bool("update", false, "rewrite the golden files")

var layoutAt = time.Date(2026, 9, 24, 9, 0, 0, 0, time.UTC)

func mustDocId(t *testing.T) domain.NewsletterId {
	t.Helper()
	id, err := domain.ParseNewsletterId("nws_2m9q4x7k3b8vn5htgpr61z")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// fullItems is MaxItemsPerVersion references, each at the largest revision
// number the record can hold, so the version item is as large as it gets.
func fullItems(t *testing.T) []domain.ItemRef {
	t.Helper()
	gen := sk.NewSequentialIdGenerator()
	out := make([]domain.ItemRef, 0, domain.MaxItemsPerVersion)
	for range domain.MaxItemsPerVersion {
		ref, err := domain.NewItemRef("art_"+gen.NewId(), ^uint64(0))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, ref)
	}
	return out
}

func draftDoc(t *testing.T, scope sk.DataScope, items []domain.ItemRef) (*domain.NewsletterDocument, []domain.Event) {
	t.Helper()
	title, err := domain.ParseTitle("Weekly corridor digest")
	if err != nil {
		t.Fatal(err)
	}
	by, err := domain.ByPerson("editor-17")
	if err != nil {
		t.Fatal(err)
	}
	doc, events, err := domain.Draft(scope, mustDocId(t), title, sk.ContentHashOf([]byte("v1")), items, by, layoutAt)
	if err != nil {
		t.Fatal(err)
	}
	return doc, events
}

// TestADocumentAtMaximumHistoryStaysWritable is the defect DKB-04 found: with
// every version inside one item, a document at MaxVersionsPerDocument versions
// of MaxItemsPerVersion items was far past the item budget. As child items,
// each version is its own small item.
func TestADocumentAtMaximumHistoryStaysWritable(t *testing.T) {
	p := tenanttest.Paired(t)
	store := NewStore()
	ctx := context.Background()
	items := fullItems(t)
	by, _ := domain.ByPerson("editor-17")

	doc, events := draftDoc(t, p.A.Scope, items)
	if err := store.Documents().Create(ctx, p.A.Scope, doc, events); err != nil {
		t.Fatalf("Create: %v", err)
	}
	for n := 2; n <= domain.MaxVersionsPerDocument; n++ {
		expected := doc.Version()
		events, err := doc.AddVersion(sk.ContentHashOf([]byte(fmt.Sprintf("v%d", n))), items, by, layoutAt.Add(time.Duration(n)*time.Minute))
		if err != nil {
			t.Fatalf("AddVersion %d: %v", n, err)
		}
		if err := store.Documents().Save(ctx, p.A.Scope, doc, expected, events); err != nil {
			t.Fatalf("Save of version %d: %v", n, err)
		}
	}

	reloaded, err := store.Documents().Load(ctx, p.A.Scope, doc.Id())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := reloaded.VersionCount(); got != domain.MaxVersionsPerDocument {
		t.Fatalf("reloaded %d versions, want %d", got, domain.MaxVersionsPerDocument)
	}

	// The same history in one item — the version 1 layout — is refused by
	// the table's budget, which is the regression this slice exists for.
	stored, err := toDocumentItems(p.A.Scope, reloaded)
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(struct {
		Meta     documentRecord
		Versions []versionItem
	}{stored.Meta, stored.Versions})
	if size, _ := memtable.EstimateItemSize("pk", "sk", nil, encoded); size <= memtable.MaxItemBytes {
		t.Fatalf("the whole history is %d bytes, within the budget; the fixture no longer proves DKB-04", size)
	}
}

func TestGoldenNewsletterItems(t *testing.T) {
	p := tenanttest.Paired(t)
	gen := sk.NewSequentialIdGenerator()
	ref, _ := domain.NewItemRef("art_"+gen.NewId(), 3)
	doc, _ := draftDoc(t, p.A.Scope, []domain.ItemRef{ref})
	stored, err := toDocumentItems(p.A.Scope, doc)
	if err != nil {
		t.Fatal(err)
	}
	assertGolden(t, "document_record.golden.json", stored.Meta)
	assertGolden(t, "version_items.golden.json", stored.Versions)

	pk, _ := DocumentPartitionKey(p.A.Scope, doc.Id())
	listPK, _ := ListPartitionKey(p.A.Scope)
	vsk, _ := VersionSortKey(1)
	assertGolden(t, "keys.golden.json", map[string]string{
		"document": pk, "meta": MetaSortKey(), "version": vsk, "listing": listPK,
	})
}

func assertGolden(t *testing.T, name string, value any) {
	t.Helper()
	got, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading golden (run with -update to create it): %v", err)
	}
	if string(got) != string(want) {
		t.Errorf("stored shape changed.\n--- want ---\n%s\n--- got ---\n%s", want, got)
	}
}

func TestFromDocumentItemsRefusesCorruptStorage(t *testing.T) {
	p := tenanttest.Paired(t)
	gen := sk.NewSequentialIdGenerator()
	ref, _ := domain.NewItemRef("art_"+gen.NewId(), 3)
	doc, _ := draftDoc(t, p.A.Scope, []domain.ItemRef{ref})
	good, err := toDocumentItems(p.A.Scope, doc)
	if err != nil {
		t.Fatal(err)
	}
	clone := func() documentItems {
		raw, _ := json.Marshal(good)
		var out documentItems
		_ = json.Unmarshal(raw, &out)
		return out
	}
	for name, corrupt := range map[string]func(documentItems) documentItems{
		"foreign tenant":            func(d documentItems) documentItems { d.Meta.TenantId = tenanttest.TenantBRaw; return d },
		"old schema":                func(d documentItems) documentItems { d.Meta.SchemaVersion = 1; return d },
		"missing version item":      func(d documentItems) documentItems { d.Versions = nil; return d },
		"version of another tenant": func(d documentItems) documentItems { d.Versions[0].TenantId = tenanttest.TenantBRaw; return d },
		"version of another document": func(d documentItems) documentItems {
			d.Versions[0].NewsletterId = "nws_zzzzzzzzzzzzzzzzzzzzzz"
			return d
		},
		"summary behind its newest version": func(d documentItems) documentItems { d.Meta.LatestHash = "x"; return d },
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := fromDocumentItems(p.A.Scope, corrupt(clone())); err == nil {
				t.Fatal("corrupt storage was accepted")
			}
		})
	}
	if _, err := fromDocumentItems(p.A.Scope, clone()); err != nil {
		t.Fatalf("the unmodified items were refused: %v", err)
	}
}

func TestListingRefusesACursorItDidNotIssue(t *testing.T) {
	p := tenanttest.Paired(t)
	_, err := NewStore().Documents().List(context.Background(), p.A.Scope, application.PageRequest{Limit: 1, Cursor: "not base64!"})
	if !errors.Is(err, application.ErrInvalidCommand) {
		t.Fatalf("got %v; want ErrInvalidCommand", err)
	}
}

// TestTenantIsolationNewsletterLayout: the paired tenants share a newsletter id
// and a body hash, and neither ever reaches the other's items or body.
func TestTenantIsolationNewsletterLayout(t *testing.T) {
	p := tenanttest.Paired(t)
	store := NewStore()
	ctx := context.Background()
	gen := sk.NewSequentialIdGenerator()
	ref, _ := domain.NewItemRef("art_"+gen.NewId(), 1)
	body := []byte("<p>the same issue, byte for byte</p>")
	hash := sk.ContentHashOf(body)

	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		doc, events := draftDoc(t, who.Scope, []domain.ItemRef{ref})
		if err := store.Documents().Create(ctx, who.Scope, doc, events); err != nil {
			t.Fatalf("%s: %v", who.Name, err)
		}
	}
	if err := store.Bodies().Put(ctx, p.A.Scope, hash, body); err != nil {
		t.Fatal(err)
	}

	t.Run("each tenant lists only its own document", func(t *testing.T) {
		for _, who := range []tenanttest.Fixture{p.A, p.B} {
			page, err := store.Documents().List(ctx, who.Scope, application.PageRequest{Limit: 10})
			if err != nil || len(page.Items) != 1 {
				t.Fatalf("%s listed %d documents (%v); want its own one", who.Name, len(page.Items), err)
			}
		}
	})

	t.Run("a body stored by Tenant A is not found for Tenant B under the same hash", func(t *testing.T) {
		if _, err := store.Bodies().Get(ctx, p.B.Scope, hash); !errors.Is(err, application.ErrNotFound) {
			t.Fatalf("Tenant B read Tenant A's body: %v", err)
		}
		if got, err := store.Bodies().Get(ctx, p.A.Scope, hash); err != nil || string(got) != string(body) {
			t.Fatalf("Tenant A could not read its own body: %v", err)
		}
	})

	t.Run("the platform scope reaches no newsletter storage", func(t *testing.T) {
		if _, err := store.Documents().List(ctx, p.Platform.Scope, application.PageRequest{Limit: 10}); err == nil {
			t.Error("the platform scope listed newsletters")
		}
		if _, err := store.Documents().Load(ctx, p.Platform.Scope, mustDocId(t)); err == nil {
			t.Error("the platform scope loaded a newsletter")
		}
		if err := store.Bodies().Put(ctx, p.Platform.Scope, hash, body); err == nil {
			t.Error("the platform scope stored a body")
		}
	})

	t.Run("an unset scope is refused", func(t *testing.T) {
		var unset sk.DataScope
		if _, err := store.Documents().Load(ctx, unset, mustDocId(t)); !errors.Is(err, ErrUnscoped) {
			t.Errorf("Load: %v", err)
		}
		if _, err := store.Bodies().Get(ctx, unset, hash); !errors.Is(err, ErrUnscoped) {
			t.Errorf("Bodies.Get: %v", err)
		}
	})
}
