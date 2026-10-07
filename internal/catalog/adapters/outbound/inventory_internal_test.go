package outbound

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// This test reads the table itself, which only this package can, so that the
// inventory is checked against everything that was written rather than
// against a list the test would have to keep in step with the store.

func exercise(t *testing.T, store *Store, tctx sk.TenantContext) {
	t.Helper()
	ctx := context.Background()
	svc, err := application.NewService(store.Imports(), store.Catalogs(), store.Products(),
		sk.NewFixedClock(time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)), sk.NewSequentialIdGenerator())
	if err != nil {
		t.Fatal(err)
	}
	var live []string
	for n, category := range []string{"Chargers", "Home chargers"} {
		digest := sk.ContentHashOf([]byte{byte(n)})
		source := domain.SourceDigestOf([]domain.ChunkDigest{{Number: 1, Digest: digest}})
		imp, err := svc.RequestImport(ctx, tctx, application.RequestImportCommand{
			SourceHash: source.String(), Vendor: "Acme Charging", ChunkCount: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		read, err := svc.ReadChunk(ctx, tctx, application.ReadChunkCommand{
			ImportId: imp.ImportId, ExpectedVersion: imp.Version, Chunk: 1, ChunkHash: digest.String(),
			Products: []application.ProductInput{
				{Sku: "EV-1", Name: "Wallbox", Vendor: "Acme Charging", Category: category, UnitCount: 1},
				{Sku: "EV-2", Name: "Wallbox", Vendor: "Acme Charging", Category: category, UnitCount: 1},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		validated, err := svc.ValidateImport(ctx, tctx, application.ImportCommand{ImportId: read.ImportId, ExpectedVersion: read.Version})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.ActivateImport(ctx, tctx, application.ImportCommand{ImportId: validated.ImportId, ExpectedVersion: validated.Version}); err != nil {
			t.Fatal(err)
		}
		live = append(live, validated.ImportId)
	}
	// A rollback and a reclassification add history and a derived import.
	preview, _, err := svc.RollBack(ctx, tctx, application.RollBackCommand{
		GovernedCommand: application.GovernedCommand{Reason: "wrong prices"}, To: live[0],
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.RollBack(ctx, tctx, application.RollBackCommand{
		GovernedCommand: application.GovernedCommand{Reason: "wrong prices", Confirmation: preview.Confirmation}, To: live[0],
	}); err != nil {
		t.Fatal(err)
	}
	preview, _, err = svc.Reclassify(ctx, tctx, application.ReclassifyCommand{
		GovernedCommand: application.GovernedCommand{Reason: "renamed"}, From: "Chargers", To: "Fast chargers",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Reclassify(ctx, tctx, application.ReclassifyCommand{
		GovernedCommand: application.GovernedCommand{Reason: "renamed", Confirmation: preview.Confirmation}, From: "Chargers", To: "Fast chargers",
	}); err != nil {
		t.Fatal(err)
	}
}

// TestTenantIsolationEveryStoredItemIsInItsOwnTenantsInventory: after every
// kind of write, each item in the table is in its own tenant's inventory, in
// no other, and no item is a platform item.
func TestTenantIsolationEveryStoredItemIsInItsOwnTenantsInventory(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newTestStore(t)
	exercise(t, store, p.A.Context)
	exercise(t, store, p.B.Context)
	ctx := context.Background()

	inventories := map[string]map[string]bool{}
	for _, fixture := range []tenanttest.Fixture{p.A, p.B} {
		entries, err := store.Inventory(ctx, fixture.Scope)
		if err != nil {
			t.Fatalf("%s: Inventory: %v", fixture.Name, err)
		}
		listed := map[string]bool{}
		for _, e := range entries {
			if listed[e.PK+"|"+e.SK] {
				t.Errorf("%s: %s / %s is listed twice", fixture.Name, e.PK, e.SK)
			}
			listed[e.PK+"|"+e.SK] = true
		}
		inventories[fixture.Tenant.String()] = listed
	}

	total := 0
	for pk, partition := range store.table.partitions {
		for sortKey, it := range partition {
			total++
			if !strings.HasPrefix(pk, "TENANT#") {
				t.Errorf("%s / %s is not a tenant item", pk, sortKey)
				continue
			}
			if it.InvPK == "" || it.InvSK == "" {
				t.Errorf("%s / %s carries no inventory attribute", pk, sortKey)
			}
			for tenant, listed := range inventories {
				owned := strings.HasPrefix(pk, "TENANT#"+tenant+"#")
				if listed[pk+"|"+sortKey] != owned {
					t.Errorf("%s / %s: listed in %s's inventory = %v, owned = %v", pk, sortKey, tenant, !owned, owned)
				}
			}
		}
	}
	if listed := len(inventories[p.A.Tenant.String()]) + len(inventories[p.B.Tenant.String()]); listed != total || total == 0 {
		t.Errorf("the inventories list %d items and the table holds %d", listed, total)
	}
	// The platform scope has no inventory in this context.
	if _, err := store.Inventory(ctx, p.Platform.Scope); err == nil {
		t.Error("the platform scope enumerated a tenant inventory")
	}
}

// A refused write leaves nothing behind: not an item, not an index entry, not
// a fact.
func TestARefusedWriteLeavesNothingBehind(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newTestStore(t)
	exercise(t, store, p.A.Context)
	ctx := context.Background()

	count := func() (int, int, int, int) {
		i, l, v, o := 0, 0, 0, 0
		for _, partition := range store.table.partitions {
			i += len(partition)
		}
		for _, entries := range store.table.list {
			l += len(entries)
		}
		for _, entries := range store.table.inventory {
			v += len(entries)
		}
		for _, entries := range store.table.pending {
			o += len(entries)
		}
		return i, l, v, o
	}
	items, indexed, inventoried, pending := count()

	catalog, err := store.Catalogs().Load(ctx, p.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	// A stale expected version refuses the write.
	if err := store.Catalogs().Save(ctx, p.A.Scope, p.A.Context.Epochs(), catalog, catalog.Version()+1, nil); err == nil {
		t.Fatal("a stale catalogue write was accepted")
	}
	// A fact of another scope refuses the whole write, including the items.
	imp, err := store.Imports().Load(ctx, p.A.Scope, mustImportIdFor(t, catalog.Active().String()))
	if err != nil {
		t.Fatal(err)
	}
	_, foreign, err := domain.RequestImport(p.B.Scope, imp.Id(), imp.SourceHash(), imp.Vendor(), 1, "operator", imp.UpdatedAt())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Imports().Save(ctx, p.A.Scope, p.A.Context.Epochs(), imp, imp.Version(), foreign); err == nil {
		t.Fatal("a write carrying another tenant's fact was accepted")
	}
	if i, l, v, o := count(); i != items || l != indexed || v != inventoried || o != pending {
		t.Errorf("a refused write changed the table: items %d->%d, listing %d->%d, inventory %d->%d, pending %d->%d",
			items, i, indexed, l, inventoried, v, pending, o)
	}
}

// A stored child item is never rewritten: a write that would change one is
// refused, because chunks, products and activations are history.
func TestAStoredChildIsNeverRewritten(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newTestStore(t)
	exercise(t, store, p.A.Context)
	ctx := context.Background()
	catalog, err := store.Catalogs().Load(ctx, p.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	imp, err := store.Imports().Load(ctx, p.A.Scope, mustImportIdFor(t, catalog.Active().String()))
	if err != nil {
		t.Fatal(err)
	}
	items, err := ToImportItems(p.A.Scope, imp)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Product != nil {
			edited := *it.Product
			edited.UnitCount++
			it.Product = &edited
			if err := store.checkChildren([]Item{it}); err == nil {
				t.Error("an edited product item would have been written over the stored one")
			}
			return
		}
	}
	t.Fatal("the live import has no product item")
}

// newTestStore is a store composed with the primary fixture cell, as a
// composition root composes it with its configured one.
func newTestStore(t *testing.T) *Store {
	t.Helper()
	cell, err := keygrammar.ParseCellId(tenanttest.CellPrimary)
	if err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(cell)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func mustImportIdFor(t *testing.T, raw string) domain.ImportId {
	t.Helper()
	id, err := domain.ParseImportId(raw)
	if err != nil {
		t.Fatal(err)
	}
	return id
}
