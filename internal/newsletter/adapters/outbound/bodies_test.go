package outbound

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// A body at application.MaxBodyBytes is the whole item budget before a key is
// added, so as a table item it could never be written (DKB-04). It is an
// object: it round-trips at full size and adds no item to the table.
func TestAMaximumSizeBodyIsAnObjectNotATableItem(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	body := bytes.Repeat([]byte("a"), application.MaxBodyBytes)
	hash := sk.ContentHashOf(body)

	store.mu.Lock()
	rowsBefore := len(store.rows)
	store.mu.Unlock()
	if err := store.Bodies().Put(ctx, p.A.Scope, hash, body); err != nil {
		t.Fatalf("a maximum-size body was refused: %v", err)
	}
	got, err := store.Bodies().Get(ctx, p.A.Scope, hash)
	if err != nil || !bytes.Equal(got, body) {
		t.Fatalf("the body did not round-trip: %d bytes, %v", len(got), err)
	}
	store.mu.Lock()
	rowsAfter := len(store.rows)
	store.mu.Unlock()
	if rowsAfter != rowsBefore {
		t.Errorf("storing a body added %d table items", rowsAfter-rowsBefore)
	}
	key, err := BodyObjectKey(p.A.Scope, hash)
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.TrimPrefix(hash.String(), "sha256:"); !strings.HasSuffix(key, "/newsletter/body/sha256/"+want) {
		t.Errorf("the object key %q is not addressed by the body's hash", key)
	}
	// Writing the same bytes again is the same object.
	if err := store.Bodies().Put(ctx, p.A.Scope, hash, body); err != nil {
		t.Fatalf("a second write of the same body was refused: %v", err)
	}
	prefix, err := BodyObjectPrefix(p.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	if objects := store.ObjectsUnder(prefix); len(objects) != 1 || objects[0] != key {
		t.Errorf("tenant A's prefix holds %v, want only %s", objects, key)
	}
}

// A body is stored only under the hash of its own bytes.
func TestABodyOfferedUnderAnotherHashIsRefused(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	err := store.Bodies().Put(ctx, p.A.Scope, sk.ContentHashOf([]byte("what was approved")), []byte("something else"))
	var keyErr *KeyError
	if !errors.As(err, &keyErr) {
		t.Fatalf("a mismatched body was stored: %v", err)
	}
	prefix, _ := BodyObjectPrefix(p.A.Scope)
	if objects := store.ObjectsUnder(prefix); len(objects) != 0 {
		t.Errorf("a refused write left objects: %v", objects)
	}
}

// TestTenantIsolationABodyIsReachableOnlyUnderItsOwnTenant: identical bytes
// stored by Tenant A are not readable by Tenant B, identical bytes stored by
// both are two objects, each tenant's prefix lists only its own, and the
// platform scope can neither store nor read a body.
func TestTenantIsolationABodyIsReachableOnlyUnderItsOwnTenant(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	shared := []byte("the corridor opens in March")
	hash := sk.ContentHashOf(shared)

	if err := store.Bodies().Put(ctx, p.A.Scope, hash, shared); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Bodies().Get(ctx, p.B.Scope, hash); !application.IsNotFound(err) {
		t.Errorf("tenant B read tenant A's body: %v", err)
	}
	if err := store.Bodies().Put(ctx, p.B.Scope, hash, shared); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []tenanttest.Fixture{p.A, p.B} {
		prefix, err := BodyObjectPrefix(fixture.Scope)
		if err != nil {
			t.Fatal(err)
		}
		objects := store.ObjectsUnder(prefix)
		if len(objects) != 1 {
			t.Errorf("%s's prefix holds %v, want one object", fixture.Name, objects)
		}
		for _, other := range []tenanttest.Fixture{p.A, p.B} {
			if other.Name != fixture.Name && len(objects) == 1 && strings.Contains(objects[0], other.Tenant.String()) {
				t.Errorf("%s's prefix lists %s's object %s", fixture.Name, other.Name, objects[0])
			}
		}
		got, err := store.Bodies().Get(ctx, fixture.Scope, hash)
		if err != nil || !bytes.Equal(got, shared) {
			t.Errorf("%s could not read its own body: %q, %v", fixture.Name, got, err)
		}
	}

	if err := store.Bodies().Put(ctx, p.Platform.Scope, hash, shared); !errors.Is(err, keygrammar.ErrScopeWrong) {
		t.Errorf("the platform scope stored a body: %v", err)
	}
	if _, err := store.Bodies().Get(ctx, p.Platform.Scope, hash); !errors.Is(err, keygrammar.ErrScopeWrong) {
		t.Errorf("the platform scope read a body: %v", err)
	}
	if _, err := BodyObjectPrefix(sk.DataScope{}); !errors.Is(err, keygrammar.ErrScopeMissing) {
		t.Errorf("an unset scope has a body prefix: %v", err)
	}
}
