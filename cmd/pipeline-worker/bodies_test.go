package main

import (
	"context"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The collected-body store holds every tenant's bytes in one map; the scope
// in the map key is all that separates them. Both tenants use the same raw
// item id, so only the scope can tell the two bodies apart.
func TestTenantIsolationACollectedBodyIsReachableOnlyInItsOwnScope(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	const rawItemId = "raw_2m9q4x7k3b8vn5htgpr61z"
	store := newRawItemBodies()

	if err := store.Put(p.A.Scope, rawItemId, []byte("tenant a")); err != nil {
		t.Fatalf("Tenant A put: %v", err)
	}
	got, err := store.Fetch(ctx, p.A.Scope, rawItemId)
	if err != nil || string(got) != "tenant a" {
		t.Fatalf("Tenant A reads its own body: %q, %v", got, err)
	}
	if _, err := store.Fetch(ctx, p.B.Scope, rawItemId); err == nil {
		t.Fatal("Tenant B read Tenant A's collected body")
	}
	if _, err := store.Fetch(ctx, p.Platform.Scope, rawItemId); err == nil {
		t.Fatal("the platform scope read Tenant A's collected body")
	}

	if err := store.Put(p.B.Scope, rawItemId, []byte("tenant b")); err != nil {
		t.Fatalf("Tenant B put: %v", err)
	}
	if got, _ := store.Fetch(ctx, p.A.Scope, rawItemId); string(got) != "tenant a" {
		t.Fatalf("Tenant B's write reached Tenant A's body: %q", got)
	}

	if err := store.Put(sk.DataScope{}, rawItemId, []byte("x")); err == nil {
		t.Fatal("an unset scope was accepted on write")
	}
	if _, err := store.Fetch(ctx, sk.DataScope{}, rawItemId); err == nil {
		t.Fatal("an unset scope was accepted on read")
	}
	if err := store.Put(p.A.Scope, "", []byte("x")); err == nil {
		t.Fatal("an empty raw item id was accepted")
	}
}
