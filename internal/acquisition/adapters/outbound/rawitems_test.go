package outbound_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// unscopedCases are the scopes no tenant-owned operation may be performed
// under. They are shared by the connector and the store tests because both
// answer the same question: whose read or write is this?
func unscopedCases() map[string]sk.DataScope {
	return map[string]sk.DataScope{
		"no scope at all":    {},
		"the platform scope": sk.PlatformScope(),
	}
}

func rawItemId(t *testing.T, raw string) domain.RawItemId {
	t.Helper()
	id, err := domain.ParseRawItemId(raw)
	if err != nil {
		t.Fatalf("raw item id %q: %v", raw, err)
	}
	return id
}

func newRawStore(t *testing.T) (*outbound.FileRawItemStore, string) {
	t.Helper()
	root := t.TempDir()
	store, err := outbound.NewFileRawItemStore(root)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	return store, root
}

func TestRawItemStoreRoundTripsABody(t *testing.T) {
	pair := tenanttest.Paired(t)
	store, _ := newRawStore(t)
	id := rawItemId(t, "raw_0000000000000000000001")
	body := []byte("<item><title>Corridor opens</title></item>")

	err := store.Put(context.Background(), pair.A.Context.Scope(), id, application.RawItem{
		ContentHash: sk.ContentHashOf(body), MediaType: "application/rss+xml", Body: body,
	})
	if err != nil {
		t.Fatalf("put: %v", err)
	}
	got, err := store.Get(context.Background(), pair.A.Context.Scope(), id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if string(got.Body) != string(body) {
		t.Errorf("body = %q, want %q", got.Body, body)
	}
	if got.MediaType != "application/rss+xml" {
		t.Errorf("media type = %q", got.MediaType)
	}
	if !got.ContentHash.Equal(sk.ContentHashOf(body)) {
		t.Errorf("hash = %q", got.ContentHash)
	}
}

// The store is durable: a second store over the same root reads what the first
// one wrote. That is the whole difference between this and a map.
func TestRawItemStoreSurvivesTheProcessThatWroteIt(t *testing.T) {
	pair := tenanttest.Paired(t)
	store, root := newRawStore(t)
	id := rawItemId(t, "raw_0000000000000000000002")
	body := []byte("persisted")

	if err := store.Put(context.Background(), pair.A.Context.Scope(), id, application.RawItem{Body: body}); err != nil {
		t.Fatalf("put: %v", err)
	}
	reopened, err := outbound.NewFileRawItemStore(root)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	got, err := reopened.Get(context.Background(), pair.A.Context.Scope(), id)
	if err != nil {
		t.Fatalf("get after reopen: %v", err)
	}
	if string(got.Body) != string(body) {
		t.Errorf("body = %q after reopen", got.Body)
	}
}

// A body that no longer hashes to its recorded value is not the body its
// receipt is evidence for, and is refused rather than returned.
func TestRawItemStoreRefusesATamperedBody(t *testing.T) {
	pair := tenanttest.Paired(t)
	store, root := newRawStore(t)
	id := rawItemId(t, "raw_0000000000000000000003")
	if err := store.Put(context.Background(), pair.A.Context.Scope(), id, application.RawItem{Body: []byte("original")}); err != nil {
		t.Fatalf("put: %v", err)
	}

	partition, err := outbound.PolicyPartitionKey(pair.A.Context.Scope())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, partition, id.String()+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var stored map[string]any
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	stored["body"] = []byte("tampered")
	edited, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, edited, 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := store.Get(context.Background(), pair.A.Context.Scope(), id); !errors.Is(err, application.ErrRawItemHashMismatch) {
		t.Fatalf("err = %v, want ErrRawItemHashMismatch", err)
	}
}

// A caller that hashed different bytes than it is storing is refused at the
// write, so a body and its receipt cannot diverge through a mistake upstream.
func TestRawItemStoreRefusesAHashThatIsNotTheBodys(t *testing.T) {
	pair := tenanttest.Paired(t)
	store, _ := newRawStore(t)
	err := store.Put(context.Background(), pair.A.Context.Scope(), rawItemId(t, "raw_0000000000000000000004"), application.RawItem{
		ContentHash: sk.ContentHashOf([]byte("something else")),
		Body:        []byte("the actual bytes"),
	})
	if !errors.Is(err, application.ErrRawItemHashMismatch) {
		t.Fatalf("err = %v, want ErrRawItemHashMismatch", err)
	}
}

// Tenant A, Tenant B and the platform scope. A body collected by one tenant is
// not readable by another, and neither scope that owns no partition may store
// anything at all.
func TestTenantIsolationRawItemStoreKeepsBodiesApart(t *testing.T) {
	pair := tenanttest.Paired(t)
	store, _ := newRawStore(t)
	id := rawItemId(t, "raw_0000000000000000000005")
	body := []byte("tenant A collected this")

	if err := store.Put(context.Background(), pair.A.Context.Scope(), id, application.RawItem{Body: body}); err != nil {
		t.Fatalf("put for A: %v", err)
	}
	// Positive: A reads its own.
	if _, err := store.Get(context.Background(), pair.A.Context.Scope(), id); err != nil {
		t.Fatalf("A cannot read its own body: %v", err)
	}
	// Negative: B asks for the same identifier and finds nothing.
	if _, err := store.Get(context.Background(), pair.B.Context.Scope(), id); err == nil {
		t.Fatalf("Tenant B read Tenant A's body")
	}
	// Negative: neither unscoped alternative may read or write.
	for name, scope := range unscopedCases() {
		t.Run(name, func(t *testing.T) {
			if err := store.Put(context.Background(), scope, id, application.RawItem{Body: body}); err == nil {
				t.Errorf("a body was stored under %s", name)
			}
			if _, err := store.Get(context.Background(), scope, id); err == nil {
				t.Errorf("a body was read under %s", name)
			}
		})
	}
}

func TestRawItemStoreAnswersNotFoundForAnAbsentBody(t *testing.T) {
	pair := tenanttest.Paired(t)
	store, _ := newRawStore(t)
	_, err := store.Get(context.Background(), pair.A.Context.Scope(), rawItemId(t, "raw_0000000000000000000006"))
	var applicationErr *application.Error
	if !errors.As(err, &applicationErr) || applicationErr.Code != application.CodeNotFound {
		t.Fatalf("err = %v, want the port's not-found", err)
	}
}

func TestNewFileRawItemStoreRefusesNoRoot(t *testing.T) {
	if _, err := outbound.NewFileRawItemStore("   "); err == nil {
		t.Fatalf("a store was built with no root")
	}
}
