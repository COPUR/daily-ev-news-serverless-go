package outbound_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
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

	// The tenant directory is the tenant identifier itself.
	path := filepath.Join(root, tenanttest.TenantARaw, id.String()+".json")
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

// Every way the store fails past the scope check is a RawItemStoreError with
// its own reason (N-67). The reason's detail is what a log carries, and it
// names neither the tenant nor the raw item, which the filesystem's own
// error does: it is the path.
func TestRawItemStoreNamesEachFailure(t *testing.T) {
	pair := tenanttest.Paired(t)
	id := rawItemId(t, "raw_0000000000000000000007")
	put := func(store *outbound.FileRawItemStore) error {
		return store.Put(context.Background(), pair.A.Context.Scope(), id, application.RawItem{Body: []byte("body")})
	}
	get := func(store *outbound.FileRawItemStore) error {
		_, err := store.Get(context.Background(), pair.A.Context.Scope(), id)
		return err
	}
	itemPath := func(root string) string { return filepath.Join(root, tenanttest.TenantARaw, id.String()+".json") }
	plant := func(t *testing.T, path string, content []byte) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name    string
		arrange func(t *testing.T, root string)
		act     func(*outbound.FileRawItemStore) error
		reason  application.RawItemStoreReason
	}{
		{
			// A file where the tenant's directory belongs: the directory
			// cannot be made, whoever the process runs as.
			name:    "the tenant partition cannot be made",
			arrange: func(t *testing.T, root string) { plant(t, filepath.Join(root, tenanttest.TenantARaw), []byte("x")) },
			act:     put,
			reason:  application.RawItemWriteFailed,
		},
		{
			// A directory where the committed file belongs: the rename fails.
			name: "the body cannot be committed",
			arrange: func(t *testing.T, root string) {
				if err := os.MkdirAll(filepath.Join(itemPath(root), "occupied"), 0o700); err != nil {
					t.Fatal(err)
				}
			},
			act:    put,
			reason: application.RawItemWriteFailed,
		},
		{
			name: "the body cannot be read",
			arrange: func(t *testing.T, root string) {
				if err := os.MkdirAll(itemPath(root), 0o700); err != nil {
					t.Fatal(err)
				}
			},
			act:    get,
			reason: application.RawItemReadFailed,
		},
		{
			name:    "the stored object does not decode",
			arrange: func(t *testing.T, root string) { plant(t, itemPath(root), []byte("not json at all")) },
			act:     get,
			reason:  application.RawItemUnreadable,
		},
		{
			name: "the stored object carries no usable hash",
			arrange: func(t *testing.T, root string) {
				plant(t, itemPath(root), []byte(`{"contentHash":"sha1:nope","body":""}`))
			},
			act:    get,
			reason: application.RawItemUnreadable,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store, root := newRawStore(t)
			tc.arrange(t, root)
			failure := requireStoreFailure(t, tc.act(store), tc.reason)
			for _, forbidden := range []string{tenanttest.TenantARaw, id.String(), root} {
				if strings.Contains(failure.Detail(), forbidden) {
					t.Errorf("Detail() %q carries %q", failure.Detail(), forbidden)
				}
			}
		})
	}
	if !errors.Is(outbound.ErrUnsafeIdentifier, application.NewRawItemStoreError(application.RawItemUnsafeIdentifier, nil)) {
		t.Error("ErrUnsafeIdentifier is not a RawItemStoreError with its reason")
	}
}

// Tenant A, Tenant B and the platform scope. A failure in Tenant A's
// partition names neither tenant and leaves Tenant B's writes untouched; the
// platform scope is refused before the store is asked, as an unscoped key,
// not as a store failure.
func TestTenantIsolationRawItemStoreFailuresStayInTheirPartition(t *testing.T) {
	pair := tenanttest.Paired(t)
	store, root := newRawStore(t)
	id := rawItemId(t, "raw_0000000000000000000008")
	if err := os.WriteFile(filepath.Join(root, tenanttest.TenantARaw), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := store.Put(context.Background(), pair.A.Context.Scope(), id, application.RawItem{Body: []byte("A")})
	failure := requireStoreFailure(t, err, application.RawItemWriteFailed)
	for _, forbidden := range []string{tenanttest.TenantARaw, tenanttest.TenantBRaw, id.String()} {
		if strings.Contains(failure.Detail(), forbidden) {
			t.Errorf("Detail() %q carries %q", failure.Detail(), forbidden)
		}
	}
	if err := store.Put(context.Background(), pair.B.Context.Scope(), id, application.RawItem{Body: []byte("B")}); err != nil {
		t.Fatalf("Tenant B's write failed with Tenant A's partition: %v", err)
	}
	if got, err := store.Get(context.Background(), pair.B.Context.Scope(), id); err != nil || string(got.Body) != "B" {
		t.Fatalf("Tenant B reads %q, %v", got.Body, err)
	}

	err = store.Put(context.Background(), sk.PlatformScope(), id, application.RawItem{Body: []byte("P")})
	var storeFailure *application.RawItemStoreError
	if errors.As(err, &storeFailure) || !errors.Is(err, outbound.ErrUnscoped) {
		t.Fatalf("platform scope: err = %v, want the unscoped key refusal", err)
	}
}

func requireStoreFailure(t *testing.T, err error, reason application.RawItemStoreReason) *application.RawItemStoreError {
	t.Helper()
	var failure *application.RawItemStoreError
	if !errors.As(err, &failure) {
		t.Fatalf("err = %v (%T), want an application.RawItemStoreError", err, err)
	}
	if failure.Reason != reason {
		t.Fatalf("reason = %q, want %q (err = %v)", failure.Reason, reason, err)
	}
	return failure
}
