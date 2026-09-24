package outbound_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// Regenerate the golden file with:
//
//	go test ./internal/dedup/adapters/outbound/ -run TestGoldenItemKeys -update
//
// The golden file pins every key a tenant's items are written under. A change
// to it is a change to the persisted-item contract: review it key by key.
var update = flag.Bool("update", false, "rewrite the golden files")

// populate gives one scope every kind of item this context writes: candidates
// (one replaced by a newer revision) with the inbox claims of the messages
// that delivered them, a completed pass with its cluster and reservations, a
// proposal, and the outbox rows of every fact, each in its aggregate's
// partition.
func populate(t *testing.T, store *outbound.Store, scope sk.DataScope) {
	t.Helper()
	ctx := context.Background()
	pool := store.Candidates()
	a1 := candidate(t, 1, "https://news.example/corridor", "Corridor opens", "One.", at)
	a2 := candidate(t, 2, "https://news.example/corridor?ref=x", "Corridor opens", "Two.", at.Add(time.Minute))
	for _, c := range []domain.Candidate{a1, a2, candidateRev(t, 1, 2, "One, revised.", at.Add(time.Hour))} {
		if err := offer(t, pool, ctx, scope, c); err != nil {
			t.Fatalf("Offer: %v", err)
		}
	}
	run := clustering(t, store, scope, firstRun, 2)
	if err := complete(t, store, scope, run, formed(t, scope, firstRun, 1, a1, a2)); err != nil {
		t.Fatalf("SaveCompleted: %v", err)
	}
	id, err := domain.ParseClusterId(someCluster)
	if err != nil {
		t.Fatal(err)
	}
	proposal, err := domain.ProposeMerge(scope, id, a1.Ref(), a2.Ref(), "local/qwen", "the same corridor", at)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Proposals().Create(ctx, scope, testFences, proposal, []domain.Event{domain.NewMergeProposed(proposal, at)}); err != nil {
		t.Fatalf("Create proposal: %v", err)
	}
}

func tenantPrefix(raw string) string { return "TENANT#" + raw + "#" }

// TestTenantIsolationTheInventoryOfTenantAHoldsEveryItemOfAAndNoOther gives
// Tenant A and Tenant B identical items under identical ids. Reading Tenant
// A's inventory (ADR-0003 clause 9) returns every item of A that the table
// holds and nothing of B's, through the inventory index alone; the platform
// scope has no inventory at all.
func TestTenantIsolationTheInventoryOfTenantAHoldsEveryItemOfAAndNoOther(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	store.StartAccessLog()
	ctx := context.Background()
	populate(t, store, p.A.Scope)
	populate(t, store, p.B.Scope)

	before := len(store.Accesses())
	inventory, err := store.Inventory(ctx, p.A.Scope)
	if err != nil {
		t.Fatalf("Inventory: %v", err)
	}
	for _, access := range store.Accesses()[before:] {
		if access.Operation != outbound.OperationQuery || access.Index != outbound.IndexInventory {
			t.Errorf("the inventory read made %+v, want only Queries of the inventory index", access)
		}
	}

	listed := map[string]bool{}
	for _, entry := range inventory {
		listed[entry.PartitionKey+"|"+entry.SortKey] = true
		if entry.InventoryPartition != tenantPrefix(tenanttest.TenantARaw)+"INVENTORY#000" {
			t.Errorf("an entry is filed under %q", entry.InventoryPartition)
		}
		if !strings.HasPrefix(entry.PartitionKey, tenantPrefix(tenanttest.TenantARaw)) ||
			strings.Contains(entry.PartitionKey+entry.InventorySortKey, tenanttest.TenantBRaw) {
			t.Errorf("Tenant A's inventory lists %+v", entry)
		}
	}

	// Every item of A the table holds is listed, read independently of the
	// index, with no exception: since DKP-14 moved the outbox into the
	// aggregate partitions, outbox rows carry the inventory attribute from
	// their first write, and so do inbox claims (ADR-0003 clause 11.7).
	kinds := map[string]int{}
	for _, it := range store.ItemsUnder(tenantPrefix(tenanttest.TenantARaw)) {
		kinds[it.Kind]++
		if !listed[it.PK+"|"+it.SK] {
			t.Errorf("Tenant A's %s item %s|%s is missing from its inventory", it.Kind, it.PK, it.SK)
		}
		delete(listed, it.PK+"|"+it.SK)
	}
	if len(listed) != 0 {
		t.Errorf("the inventory lists items the table does not hold: %v", listed)
	}
	for _, kind := range []string{"run", "cluster", "reservation", "proposal", "pointer", "candidate", "outbox", "claim"} {
		if kinds[kind] == 0 {
			t.Errorf("the fixture wrote no %s item, so the inventory was not tested on one", kind)
		}
	}

	// Tenant B's inventory is the same size and entirely its own.
	other, err := store.Inventory(ctx, p.B.Scope)
	if err != nil {
		t.Fatal(err)
	}
	if len(other) != len(inventory) {
		t.Errorf("Tenant B's inventory has %d entries, Tenant A's %d, over identical items", len(other), len(inventory))
	}
	for _, entry := range other {
		if !strings.HasPrefix(entry.PartitionKey, tenantPrefix(tenanttest.TenantBRaw)) {
			t.Errorf("Tenant B's inventory lists %+v", entry)
		}
	}

	for name, scope := range map[string]sk.DataScope{"platform": p.Platform.Scope, "unset": {}} {
		if got, err := store.Inventory(ctx, scope); !errors.Is(err, outbound.ErrUnscoped) || got != nil {
			t.Errorf("the %s scope read an inventory: %v %v", name, got, err)
		}
	}
}

// TestGoldenItemKeys pins the keys of every item one tenant writes, including
// the listing and inventory index attributes.
func TestGoldenItemKeys(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	store.StartAccessLog()
	populate(t, store, p.A.Scope)

	got, err := json.MarshalIndent(store.ItemsUnder(tenantPrefix(tenanttest.TenantARaw)), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	path := filepath.Join("testdata", "item_keys.golden.json")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the golden file (run with -update to create it): %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("the item keys differ from %s; review the change and rerun with -update:\n%s", path, got)
	}
}

// TestGoldenOutboxAndClaimRecords pins the stored shape of every outbox row
// and inbox claim one tenant writes: the rendered events, the one message
// rendered at commit from the cell and fences, and the claim outcomes. A
// change to it is a change to the persisted-item contract. Regenerate with:
//
//	go test ./internal/dedup/adapters/outbound/ -run TestGoldenOutboxAndClaimRecords -update
func TestGoldenOutboxAndClaimRecords(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	populate(t, store, p.A.Scope)

	got, err := json.MarshalIndent(struct {
		Outbox []outbound.OutboxRecord
		Claims []outbound.InboxClaimRecord
	}{outboxRows(t, store, p.A.Scope), store.ClaimsUnder(tenantPrefix(tenanttest.TenantARaw))}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	path := filepath.Join("testdata", "outbox_records.golden.json")
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the golden file (run with -update to create it): %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("the outbox and claim records differ from %s; review the change and rerun with -update:\n%s", path, got)
	}
}
