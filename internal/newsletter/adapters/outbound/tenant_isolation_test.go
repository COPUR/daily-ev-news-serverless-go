package outbound

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// TestTenantIsolationIdenticalIdsRenderDistinctKeys gives both tenants the
// same newsletter id and the same body hash. Only the scope separates them,
// and every key it renders does.
func TestTenantIsolationIdenticalIdsRenderDistinctKeys(t *testing.T) {
	p := tenanttest.Paired(t)
	id := mustId(t, goldenNewsletter)
	hash := sk.ContentHashOf([]byte("identical bytes"))

	render := func(scope sk.DataScope) map[string]string {
		t.Helper()
		doc, err := DocumentPartitionKey(scope, id)
		if err != nil {
			t.Fatal(err)
		}
		listPK, listSK, err := listKeys(scope, id)
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range []interface{ Scope() sk.DataScope }{doc, listPK} {
			if !key.Scope().Equal(scope) {
				t.Errorf("a key rendered under %s reports the scope %s", scope, key.Scope())
			}
		}
		return map[string]string{"document": doc.String(), "listing": listPK.String() + "|" + listSK.String()}
	}
	a, b := render(p.A.Scope), render(p.B.Scope)
	for name := range a {
		if a[name] == b[name] {
			t.Errorf("tenant A and tenant B render the same %s key %q", name, a[name])
		}
		tenantA, _ := p.A.Scope.TenantId()
		if !strings.HasPrefix(a[name], "TENANT#"+tenantA.String()+"#") {
			t.Errorf("the %s key %q does not lead with tenant A", name, a[name])
		}
	}
	// The document partition is the aggregate, never the tenant's context: two
	// documents of one tenant never share a partition.
	other, err := DocumentPartitionKey(p.A.Scope, mustId(t, "nws_9k2m9q4x7b3vn8htgpr61z"))
	if err != nil {
		t.Fatal(err)
	}
	if other.String() == a["document"] {
		t.Error("two documents of one tenant share a partition")
	}
	// The same body is two objects, each under its own tenant's prefix.
	bodyA, errA := BodyObjectKey(p.A.Scope, hash)
	bodyB, errB := BodyObjectKey(p.B.Scope, hash)
	if errA != nil || errB != nil {
		t.Fatalf("BodyObjectKey: %v, %v", errA, errB)
	}
	for _, c := range []struct {
		key     string
		fixture tenanttest.Fixture
	}{{bodyA, p.A}, {bodyB, p.B}} {
		if !strings.HasPrefix(c.key, "tenant/"+c.fixture.Tenant.String()+"/newsletter/body/") {
			t.Errorf("the body object key %q does not lead with %s", c.key, c.fixture.Name)
		}
	}
	if bodyA == bodyB {
		t.Errorf("tenant A and tenant B address the same body object %q", bodyA)
	}
}

// TestTenantIsolationEveryKeyPathRefusesThePlatformScope refuses the platform
// scope and an unset scope on every builder, every record mapper and every
// port method. A newsletter is one tenant's document; the platform has none.
func TestTenantIsolationEveryKeyPathRefusesThePlatformScope(t *testing.T) {
	p := tenanttest.Paired(t)
	id := mustId(t, goldenNewsletter)
	hash := sk.ContentHashOf([]byte("identical bytes"))
	bucket, err := listBuckets.BucketFor(id)
	if err != nil {
		t.Fatal(err)
	}

	builders := map[string]func(sk.DataScope) error{
		"document partition": func(s sk.DataScope) error { _, err := DocumentPartitionKey(s, id); return err },
		"listing partition":  func(s sk.DataScope) error { _, err := ListPartitionKey(s, bucket); return err },
		"listing keys":       func(s sk.DataScope) error { _, _, err := listKeys(s, id); return err },
		"body object key":    func(s sk.DataScope) error { _, err := BodyObjectKey(s, hash); return err },
	}
	for name, build := range builders {
		if err := build(p.Platform.Scope); !errors.Is(err, keygrammar.ErrScopeWrong) {
			t.Errorf("the %s builder accepted the platform scope: %v", name, err)
		}
		if err := build(sk.DataScope{}); !errors.Is(err, keygrammar.ErrScopeMissing) {
			t.Errorf("the %s builder accepted an unset scope: %v", name, err)
		}
		if err := build(p.A.Scope); err != nil {
			t.Errorf("the %s builder refused tenant A: %v", name, err)
		}
	}

	doc := goldenDocument(t, p.A.Scope)
	store := newStore(t)
	ctx := context.Background()
	paths := map[string]func(sk.DataScope) error{
		"document record": func(s sk.DataScope) error { _, err := toDocumentRecord(s, doc); return err },
		"version record":  func(s sk.DataScope) error { _, err := toVersionRecord(s, id, latestOf(t, doc)); return err },
		"body put":        func(s sk.DataScope) error { return store.Bodies().Put(ctx, s, hash, []byte("identical bytes")) },
		"body get":        func(s sk.DataScope) error { _, err := store.Bodies().Get(ctx, s, hash); return err },
		"outbox rows": func(s sk.DataScope) error {
			_, err := ToOutboxRecords(s, testCell(t), testFences, doc, 0, nil)
			return err
		},
		"load":         func(s sk.DataScope) error { _, err := store.Documents().Load(ctx, s, id); return err },
		"load version": func(s sk.DataScope) error { _, err := store.Documents().LoadVersion(ctx, s, id, 1); return err },
		"create":       func(s sk.DataScope) error { return store.Documents().Create(ctx, s, testFences, doc, nil) },
		"save":         func(s sk.DataScope) error { return store.Documents().Save(ctx, s, testFences, doc, 1, nil) },
		"list": func(s sk.DataScope) error {
			_, err := store.Documents().List(ctx, s, application.PageRequest{Limit: 10})
			return err
		},
		"put body":  func(s sk.DataScope) error { return store.Bodies().Put(ctx, s, hash, []byte("identical bytes")) },
		"get body":  func(s sk.DataScope) error { _, err := store.Bodies().Get(ctx, s, hash); return err },
		"outbox of": func(s sk.DataScope) error { _, err := store.OutboxOf(ctx, s, id); return err },
		"load pending": func(s sk.DataScope) error {
			_, err := store.LoadPending(ctx, s, mustOutboxKey(t, goldenNewsletter, 1, 1))
			return err
		},
		"mark dispatched": func(s sk.DataScope) error {
			return store.MarkDispatched(ctx, s, mustOutboxKey(t, goldenNewsletter, 1, 1))
		},
	}
	for name, call := range paths {
		if err := call(p.Platform.Scope); err == nil {
			t.Errorf("%s accepted the platform scope", name)
		}
		if err := call(sk.DataScope{}); err == nil {
			t.Errorf("%s accepted an unset scope", name)
		}
	}
	if len(snapshot(store)) != 0 {
		t.Error("a refused scope wrote an item")
	}
}

// TestTenantIsolationTenantBCannotReachTenantAsDocumentByIdenticalIds stores a
// document for Tenant A and asks for it, and each of its versions, under
// Tenant B with the very same ids. Tenant B finds nothing; then Tenant B's own
// document under the same id is its own and nobody else's.
func TestTenantIsolationTenantBCannotReachTenantAsDocumentByIdenticalIds(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	mine := goldenDocument(t, p.A.Scope)
	if err := store.Documents().Create(ctx, p.A.Scope, testFences, mine, nil); err != nil {
		t.Fatalf("Create: %v", err)
	}
	body := []byte("the corridor opens in March")
	hash := sk.ContentHashOf(body)
	if err := store.Bodies().Put(ctx, p.A.Scope, hash, body); err != nil {
		t.Fatal(err)
	}

	if _, err := store.Documents().Load(ctx, p.B.Scope, mine.Id()); !application.IsNotFound(err) {
		t.Errorf("tenant B loaded tenant A's document: %v", err)
	}
	for _, v := range mine.NewVersions() {
		if _, err := store.Documents().LoadVersion(ctx, p.B.Scope, mine.Id(), v.Number()); !application.IsNotFound(err) {
			t.Errorf("tenant B loaded version %d of tenant A's document: %v", v.Number(), err)
		}
		if _, err := store.Documents().LoadVersion(ctx, p.A.Scope, mine.Id(), v.Number()); err != nil {
			t.Errorf("tenant A cannot load its own version %d: %v", v.Number(), err)
		}
	}
	if _, err := store.Bodies().Get(ctx, p.B.Scope, hash); !application.IsNotFound(err) {
		t.Errorf("tenant B read tenant A's body by its hash: %v", err)
	}
	if page, err := store.Documents().List(ctx, p.B.Scope, application.PageRequest{Limit: 10}); err != nil || len(page.Items) != 0 {
		t.Errorf("tenant B's listing shows %+v: %v", page.Items, err)
	}

	// Tenant B's own document under the identical id is a separate aggregate.
	theirs := goldenDocument(t, p.B.Scope)
	if err := store.Documents().Create(ctx, p.B.Scope, testFences, theirs, nil); err != nil {
		t.Fatalf("tenant B could not create under an id tenant A also uses: %v", err)
	}
	for _, fixture := range []tenanttest.Fixture{p.A, p.B} {
		loaded, err := store.Documents().Load(ctx, fixture.Scope, mine.Id())
		if err != nil || !loaded.Scope().Equal(fixture.Scope) {
			t.Errorf("%s loaded %v: %v", fixture.Name, loaded, err)
		}
		page, err := store.Documents().List(ctx, fixture.Scope, application.PageRequest{Limit: 10})
		if err != nil || len(page.Items) != 1 {
			t.Errorf("%s lists %d documents: %v", fixture.Name, len(page.Items), err)
		}
	}

	// A record planted under Tenant B's key that names Tenant A is refused on
	// read rather than returned.
	planted, err := toDocumentRecord(p.A.Scope, mine)
	if err != nil {
		t.Fatal(err)
	}
	pkB, err := DocumentPartitionKey(p.B.Scope, mine.Id())
	if err != nil {
		t.Fatal(err)
	}
	store.mu.Lock()
	store.rows[rowKey(pkB.String(), DocumentSortKey().String())] = row{pk: pkB.String(), sk: DocumentSortKey().String(), kind: kindDocument, document: &planted}
	store.mu.Unlock()
	if _, err := store.Documents().Load(ctx, p.B.Scope, mine.Id()); err == nil {
		t.Error("a record naming tenant A was returned to tenant B")
	}
}
