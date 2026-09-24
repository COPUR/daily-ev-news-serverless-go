package outbound_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// One import id, product id and source digest, shared by both tenants on
// purpose: only the scope may tell their keys apart.
const importRaw = "imp_2m9q4x7k3b8vn5htgpr61z"

func mustImportId(t *testing.T) domain.ImportId {
	t.Helper()
	id, err := domain.ParseImportId(importRaw)
	if err != nil {
		t.Fatalf("ParseImportId: %v", err)
	}
	return id
}

func mustProductId(t *testing.T, raw string) domain.ProductId {
	t.Helper()
	sku, err := domain.ParseSku(raw)
	if err != nil {
		t.Fatalf("ParseSku: %v", err)
	}
	return domain.ProductIdFor(sku)
}

func mustHash(t *testing.T) sk.ContentHash {
	t.Helper()
	hash, err := sk.ParseContentHash(sourceHashOf(0, 1))
	if err != nil {
		t.Fatalf("ParseContentHash: %v", err)
	}
	return hash
}

func firstBucket(t *testing.T) keygrammar.FixedBucket {
	t.Helper()
	bucket, err := keygrammar.BucketSchemeV1.Bucket(0)
	if err != nil {
		t.Fatalf("Bucket: %v", err)
	}
	return bucket
}

// renderings is every key this context builds, for one scope, from the shared
// identities above.
func renderings(t *testing.T, scope sk.DataScope) map[string]func() (string, error) {
	t.Helper()
	id, product, hash, bucket := mustImportId(t), mustProductId(t, "EV-1"), mustHash(t), firstBucket(t)
	return map[string]func() (string, error){
		"import partition": func() (string, error) {
			k, err := outbound.ImportPartitionKey(scope, id)
			return k.String(), err
		},
		"source claim partition": func() (string, error) {
			k, err := outbound.SourcePartitionKey(scope, hash)
			return k.String(), err
		},
		"catalogue partition": func() (string, error) {
			k, err := outbound.CatalogPartitionKey(scope)
			return k.String(), err
		},
		"import listing partition": func() (string, error) {
			k, err := outbound.ImportListPartition(scope, bucket)
			return k.String(), err
		},
		"inventory entry of a product": func() (string, error) {
			pk, err := outbound.ImportPartitionKey(scope, id)
			if err != nil {
				return "", err
			}
			sortKey, err := outbound.ProductSortKey(product)
			if err != nil {
				return "", err
			}
			invPK, invSK, err := keygrammar.InventoryEntry(scope, keygrammar.BucketSchemeV1, pk, sortKey)
			return invPK.String() + "|" + invSK.String(), err
		},
	}
}

// The layout is pinned literally. A change here is a change to what every
// stored item is called, and is reviewed as one.
func TestEveryKeyHasTheClauseTwoShape(t *testing.T) {
	p := tenanttest.Paired(t)
	a := tenanttest.TenantARaw
	id, product, hash := mustImportId(t), mustProductId(t, "EV-1"), mustHash(t)
	at := time.Date(2026, 3, 1, 9, 0, 0, 500_000_000, time.UTC)

	importPK, err := outbound.ImportPartitionKey(p.A.Scope, id)
	if err != nil {
		t.Fatal(err)
	}
	chunkSK, err := outbound.ChunkSortKey(1)
	if err != nil {
		t.Fatal(err)
	}
	productSK, err := outbound.ProductSortKey(product)
	if err != nil {
		t.Fatal(err)
	}
	sourcePK, err := outbound.SourcePartitionKey(p.A.Scope, hash)
	if err != nil {
		t.Fatal(err)
	}
	catalogPK, err := outbound.CatalogPartitionKey(p.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	activationSK, err := outbound.ActivationSortKey(3)
	if err != nil {
		t.Fatal(err)
	}
	listPK, err := outbound.ImportListPartition(p.A.Scope, firstBucket(t))
	if err != nil {
		t.Fatal(err)
	}
	listSK, err := outbound.ImportListSortKey(at, id)
	if err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct{ name, got, want string }{
		{"import", importPK.String(), "TENANT#" + a + "#IMPORT#" + importRaw},
		{"chunk", chunkSK.String(), "CHUNK#00000000000000000001"},
		{"product", productSK.String(), "PRODUCT#" + product.String()},
		{"source claim", sourcePK.String(), "TENANT#" + a + "#IMPORT_SOURCE#" + hash.String()},
		{"catalogue", catalogPK.String(), "TENANT#" + a + "#CATALOG#" + a},
		{"activation", activationSK.String(), "ACTIVATION#00000000000000000003"},
		{"listing partition", listPK.String(), "TENANT#" + a + "#IMPORTS#000"},
		{"listing sort key", listSK.String(), "REQUESTED#2026-03-01T09:00:00.500000000Z#IMPORT#" + importRaw},
	} {
		if c.got != c.want {
			t.Errorf("%s key = %q, want %q", c.name, c.got, c.want)
		}
	}
}

// TestTenantIsolationIdenticalIdsRenderDistinctKeys renders every key from the
// same import, product and digest under Tenant A and Tenant B.
func TestTenantIsolationIdenticalIdsRenderDistinctKeys(t *testing.T) {
	p := tenanttest.Paired(t)
	forA, forB := renderings(t, p.A.Scope), renderings(t, p.B.Scope)
	for name, renderA := range forA {
		a, err := renderA()
		if err != nil {
			t.Fatalf("%s for tenant A: %v", name, err)
		}
		b, err := forB[name]()
		if err != nil {
			t.Fatalf("%s for tenant B: %v", name, err)
		}
		if a == b {
			t.Errorf("%s: tenants A and B render the same key %q", name, a)
		}
		if want := "TENANT#" + tenanttest.TenantARaw + "#"; len(a) < len(want) || a[:len(want)] != want {
			t.Errorf("%s for tenant A does not lead with its tenant: %q", name, a)
		}
		if want := "TENANT#" + tenanttest.TenantBRaw + "#"; len(b) < len(want) || b[:len(want)] != want {
			t.Errorf("%s for tenant B does not lead with its tenant: %q", name, b)
		}
	}
}

// TestTenantIsolationEveryBuilderRefusesThePlatformScope: the catalogue is
// tenant-owned and has no platform fact, so the platform scope, and a scope
// nobody set, has no key here at all.
func TestTenantIsolationEveryBuilderRefusesThePlatformScope(t *testing.T) {
	p := tenanttest.Paired(t)
	for _, c := range []struct {
		name  string
		scope sk.DataScope
		want  error
	}{
		{"platform", p.Platform.Scope, keygrammar.ErrScopeWrong},
		{"unset", sk.DataScope{}, keygrammar.ErrScopeMissing},
	} {
		for name, render := range renderings(t, c.scope) {
			if key, err := render(); !errors.Is(err, c.want) {
				t.Errorf("%s scope, %s: got %q, %v; want %v", c.name, name, key, err, c.want)
			}
		}
	}
}

// TestTenantIsolationEveryPortRefusesThePlatformScope drives the same refusal
// through the adapters, where a missed check would reach storage.
func TestTenantIsolationEveryPortRefusesThePlatformScope(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	ctx := context.Background()
	id, product, hash := mustImportId(t), mustProductId(t, "EV-1"), mustHash(t)
	for _, scope := range []sk.DataScope{p.Platform.Scope, {}} {
		for name, call := range map[string]func() error{
			"load an import": func() error { _, err := store.Imports().Load(ctx, scope, id); return err },
			"load by source": func() error { _, err := store.Imports().LoadBySource(ctx, scope, hash); return err },
			"list imports": func() error {
				_, err := store.Imports().List(ctx, scope, application.PageRequest{Limit: 10})
				return err
			},
			"load the catalogue": func() error { _, err := store.Catalogs().Load(ctx, scope); return err },
			"read a product":     func() error { _, err := store.Products().Product(ctx, scope, id, product); return err },
			"list products": func() error {
				_, err := store.Products().Products(ctx, scope, id, application.PageRequest{Limit: 10})
				return err
			},
			"enumerate the inventory": func() error { _, err := store.Inventory(ctx, scope); return err },
		} {
			err := call()
			if !errors.Is(err, keygrammar.ErrScopeWrong) && !errors.Is(err, keygrammar.ErrScopeMissing) {
				t.Errorf("%s under %v: got %v, want a key scope refusal", name, scope, err)
			}
		}
	}
}

func TestChildOrdinalsStartAtOne(t *testing.T) {
	if _, err := outbound.ChunkSortKey(0); !errors.Is(err, keygrammar.ErrOrdinalInvalid) {
		t.Errorf("chunk zero: %v", err)
	}
	if _, err := outbound.ActivationSortKey(0); !errors.Is(err, keygrammar.ErrOrdinalInvalid) {
		t.Errorf("activation zero: %v", err)
	}
	if _, err := outbound.ImportPartitionKey(tenanttest.Paired(t).A.Scope, domain.ImportId{}); !errors.Is(err, keygrammar.ErrIdentifierInvalid) {
		t.Errorf("an unset import id rendered a key: %v", err)
	}
}
