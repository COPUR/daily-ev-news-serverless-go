package outbound_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// These are the phase 4 fixtures of the data key design plan for Product
// catalog (slice DKP-12): the co-located outbox in the import and catalogue
// partitions, its sparse pending index, and the relay contract over it. The
// context consumes no message, so it has no inbox and no inbox fixture.

// testFences are the fences a direct repository call commits under.
var testFences = sk.Epochs{Lifecycle: 4, Authority: 9, Placement: 2, Recovery: 1}

// --- helpers ---------------------------------------------------------------------

// newStore is a store composed with the primary fixture cell, as a composition
// root composes it with its configured one.
func newStore(t *testing.T) *outbound.Store {
	t.Helper()
	store, err := outbound.NewStore(testCell(t))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	return store
}

func testCell(t *testing.T) keygrammar.CellId {
	t.Helper()
	cell, err := keygrammar.ParseCellId(tenanttest.CellPrimary)
	if err != nil {
		t.Fatalf("ParseCellId: %v", err)
	}
	return cell
}

// outboxRows reads every outbox row of the catalogue of the scope and of the
// named imports, catalogue first.
func outboxRows(t *testing.T, store *outbound.Store, scope sk.DataScope, importIds ...string) []outbound.Item {
	t.Helper()
	ctx := context.Background()
	rows, err := store.CatalogOutbox(ctx, scope)
	if err != nil {
		t.Fatalf("CatalogOutbox: %v", err)
	}
	for _, raw := range importIds {
		id, err := domain.ParseImportId(raw)
		if err != nil {
			t.Fatal(err)
		}
		more, err := store.ImportOutbox(ctx, scope, id)
		if err != nil {
			t.Fatalf("ImportOutbox: %v", err)
		}
		rows = append(rows, more...)
	}
	return rows
}

// allPending reads every page of every shard of the pending index for the
// time bucket holding at.
func allPending(t *testing.T, store *outbound.Store, at time.Time) []outbound.PendingFact {
	t.Helper()
	bucket, err := outbound.PendingOutboxBucket(at)
	if err != nil {
		t.Fatalf("PendingOutboxBucket: %v", err)
	}
	shards, err := outbound.PendingOutboxShards()
	if err != nil {
		t.Fatalf("PendingOutboxShards: %v", err)
	}
	var out []outbound.PendingFact
	for _, shard := range shards {
		after := ""
		for {
			page, err := store.PendingOutbox(context.Background(), outbound.PendingPageRequest{Bucket: bucket, Shard: shard, Limit: 2, After: after})
			if err != nil {
				t.Fatalf("PendingOutbox: %v", err)
			}
			out = append(out, page.Facts...)
			if page.NextCursor == "" {
				break
			}
			after = page.NextCursor
		}
	}
	return out
}

// relayFor is the relay contract: discover through the index, skip what is not
// this relay to send, reload each row under the tenant its entry names, send,
// then mark it dispatched. It returns what it sent.
func relayFor(t *testing.T, store *outbound.Store, tenant sk.TenantId, at time.Time) []outbound.OutboxMessage {
	t.Helper()
	ctx := context.Background()
	var sent []outbound.OutboxMessage
	for _, fact := range allPending(t, store, at) {
		if !fact.Tenant.Equal(tenant) {
			continue
		}
		msg, err := store.LoadPending(ctx, fact.Scope(), fact.Key)
		if err != nil {
			t.Fatalf("LoadPending: %v", err)
		}
		sent = append(sent, msg)
		if err := store.MarkDispatched(ctx, fact.Scope(), fact.Key); err != nil {
			t.Fatalf("MarkDispatched: %v", err)
		}
	}
	return sent
}

// requested offers a one-chunk file directly to the domain, with an import id
// and a file of its own.
func requested(t *testing.T, scope sk.DataScope, rawId string, n int) (*domain.CatalogImport, []domain.Event) {
	t.Helper()
	id, err := domain.ParseImportId(rawId)
	if err != nil {
		t.Fatal(err)
	}
	source, err := sk.ParseContentHash(sourceHashOf(n, 1))
	if err != nil {
		t.Fatal(err)
	}
	vendor, err := domain.ParseReference("Acme Charging")
	if err != nil {
		t.Fatal(err)
	}
	imp, evts, err := domain.RequestImport(scope, id, source, vendor, 1, "operator-7", at)
	if err != nil {
		t.Fatalf("RequestImport: %v", err)
	}
	return imp, evts
}

// --- the co-located outbox ----------------------------------------------------------

// Phase 4 fixture: two concurrent commits on different aggregates of Tenant A
// both land, with no key collision. There is no counter to race on: each row
// is keyed by its own import, version and ordinal. Run under -race.
func TestConcurrentCommitsOnDifferentImportsOfOneTenantBothLand(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	ids := []string{"imp_2m9q4x7k3b8vn5htgpr61z", "imp_3m9q4x7k3b8vn5htgpr61z", "imp_4m9q4x7k3b8vn5htgpr61z",
		"imp_5m9q4x7k3b8vn5htgpr61z", "imp_6m9q4x7k3b8vn5htgpr61z", "imp_7m9q4x7k3b8vn5htgpr61z"}

	var wg sync.WaitGroup
	errs := make(chan error, 2*len(ids))
	for n, raw := range ids {
		imp, evts := requested(t, p.A.Scope, raw, n)
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := store.Imports().Create(ctx, p.A.Scope, testFences, imp, evts); err != nil {
				errs <- fmt.Errorf("create %s: %w", raw, err)
				return
			}
			expected := imp.Version()
			failed, err := imp.FailChunk(1, "the reader could not parse the chunk", at.Add(time.Minute))
			if err != nil {
				errs <- err
				return
			}
			if err := store.Imports().Save(ctx, p.A.Scope, testFences, imp, expected, failed); err != nil {
				errs <- fmt.Errorf("save %s: %w", raw, err)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	for _, raw := range ids {
		id, _ := domain.ParseImportId(raw)
		rows, err := store.ImportOutbox(ctx, p.A.Scope, id)
		if err != nil {
			t.Fatal(err)
		}
		pk, _ := outbound.ImportPartitionKey(p.A.Scope, id)
		want := []string{"OUTBOX#V#00000000000000000001#000", "OUTBOX#V#00000000000000000002#000"}
		if len(rows) != len(want) {
			t.Fatalf("%s holds %d outbox rows, want %d", raw, len(rows), len(want))
		}
		for i, row := range rows {
			if row.PK != pk.String() || row.SK != want[i] {
				t.Errorf("%s row %d is %s | %s, want %s | %s", raw, i, row.PK, row.SK, pk, want[i])
			}
			if row.InvPK == "" || row.Pending() {
				t.Errorf("%s row %d: an import event is local and carries the inventory pair: %+v", raw, i, row.Keys)
			}
		}
	}
	// Import events stay local: nothing pends.
	if got := store.PendingIndexRows(); len(got) != 0 {
		t.Errorf("local import events pend: %v", got)
	}
}

// Phase 4 fixture: a duplicate commit of the same aggregate version is
// refused, and leaves nothing behind. It holds for both aggregates.
func TestADuplicateCommitOfOneAggregateVersionIsRefused(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	imp, evts := requested(t, p.A.Scope, "imp_2m9q4x7k3b8vn5htgpr61z", 0)
	if err := store.Imports().Create(ctx, p.A.Scope, testFences, imp, evts); err != nil {
		t.Fatal(err)
	}
	if err := store.Imports().Create(ctx, p.A.Scope, testFences, imp, evts); !errors.Is(err, application.ErrAlreadyExists) {
		t.Fatalf("a second create of version 1 = %v, want ErrAlreadyExists", err)
	}
	expected := imp.Version()
	failed, err := imp.FailChunk(1, "unreadable", at.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Imports().Save(ctx, p.A.Scope, testFences, imp, expected, failed); err != nil {
		t.Fatal(err)
	}
	before := store.Rows()
	if err := store.Imports().Save(ctx, p.A.Scope, testFences, imp, expected, failed); !errors.Is(err, application.ErrVersionConflict) {
		t.Fatalf("a second commit of version 2 = %v, want ErrVersionConflict", err)
	}
	if after := store.Rows(); strings.Join(after, ";") != strings.Join(before, ";") {
		t.Errorf("a refused commit changed the rows:\n%v\n%v", before, after)
	}
	// An event announcing a version the commit did not make has no row.
	if err := store.Imports().Save(ctx, p.A.Scope, testFences, imp, imp.Version(), failed); !errors.Is(err, outbound.ErrIncompleteChange) {
		t.Errorf("an event of an earlier version = %v, want ErrIncompleteChange", err)
	}

	// The catalogue: activating the same catalogue version twice.
	svc := service(t, store)
	live := load(t, svc, p.A.Context, 3, "Chargers", "EV-1")
	catalog, err := store.Catalogs().Load(ctx, p.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := store.CatalogOutbox(ctx, p.A.Scope)
	if err != nil || len(rows) != 1 || rows[0].SK != "OUTBOX#V#00000000000000000002#000" {
		t.Fatalf("catalogue rows = %+v, %v", rows, err)
	}
	liveId, _ := domain.ParseImportId(live.ImportId)
	previous := catalog.Version()
	// A second activation commits version 3; replaying the same commit of
	// version 3 is refused and writes nothing.
	next := validated(t, svc, p.A.Context, 4)
	candidate, err := store.Imports().Load(ctx, p.A.Scope, next)
	if err != nil {
		t.Fatal(err)
	}
	expectedImport := candidate.Version()
	activated, err := catalog.Activate(candidate, "operator-7", at)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Catalogs().SaveWithImport(ctx, p.A.Scope, testFences, catalog, previous, candidate, expectedImport, activated); err != nil {
		t.Fatal(err)
	}
	before = store.Rows()
	if err := store.Catalogs().SaveWithImport(ctx, p.A.Scope, testFences, catalog, previous, candidate, expectedImport, activated); !errors.Is(err, application.ErrVersionConflict) {
		t.Fatalf("a second commit of catalogue version 3 = %v, want ErrVersionConflict", err)
	}
	if after := store.Rows(); strings.Join(after, ";") != strings.Join(before, ";") {
		t.Errorf("a refused catalogue commit changed the rows")
	}
	// The activation row went to the catalogue partition; the import it
	// activated gained META only.
	if rows, _ := store.CatalogOutbox(ctx, p.A.Scope); len(rows) != 2 || rows[1].SK != "OUTBOX#V#00000000000000000003#000" {
		t.Errorf("catalogue rows after the second activation = %+v", rows)
	}
	if rows, _ := store.ImportOutbox(ctx, p.A.Scope, next); len(rows) != 3 {
		t.Errorf("the activated import holds %d outbox rows, want its own three", len(rows))
	}
	if liveId.Equal(next) {
		t.Fatal("the fixture activated one import twice")
	}
}

// validated offers file n with one chunk through the service, reads it and
// validates it, and returns the import id.
func validated(t *testing.T, svc *application.Service, tctx sk.TenantContext, n int) domain.ImportId {
	t.Helper()
	ctx := context.Background()
	imp, err := svc.RequestImport(ctx, tctx, application.RequestImportCommand{
		SourceHash: sourceHashOf(n, 1), Vendor: "Acme Charging", ChunkCount: 1,
	})
	if err != nil {
		t.Fatalf("RequestImport: %v", err)
	}
	read, err := svc.ReadChunk(ctx, tctx, application.ReadChunkCommand{
		ImportId: imp.ImportId, ExpectedVersion: imp.Version, Chunk: 1, ChunkHash: chunkHashOf(n, 1),
		Products: products("Chargers", "EV-9"),
	})
	if err != nil {
		t.Fatalf("ReadChunk: %v", err)
	}
	done, err := svc.ValidateImport(ctx, tctx, application.ImportCommand{ImportId: read.ImportId, ExpectedVersion: read.Version})
	if err != nil {
		t.Fatalf("ValidateImport: %v", err)
	}
	id, err := domain.ParseImportId(done.ImportId)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// --- the pending index and the relay ------------------------------------------------

// Phase 4 fixture: the relay finds the pending facts of Tenant A through the
// sparse index, reloads each under the scope of Tenant A, and reads no base
// item of Tenant B doing it. The two tenants load the same file with the same
// import id, so every event id and every sort key but the tenant is
// identical: only scope separates them.
func TestTenantIsolationTheRelayFindsATenantsPendingFactsThroughTheIndexOnly(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	mine := load(t, service(t, store), p.A.Context, 0, "Chargers", "EV-1")
	theirs := load(t, service(t, store), p.B.Context, 0, "Chargers", "EV-1")
	if mine.ImportId != theirs.ImportId {
		t.Fatal("the fixture gave the two tenants different import ids, so this proves nothing")
	}
	// The index is cell routing: the entries of both tenants share its
	// partition, each naming its own tenant.
	index := store.PendingIndexRows()
	if len(index) != 2 {
		t.Fatalf("pending index = %v", index)
	}
	for _, row := range index {
		if !strings.HasPrefix(row, "CELL#"+tenanttest.CellPrimary+"#OUTBOX#2026-03-01#000 | ") {
			t.Errorf("pending entry %q is not in the day partition of the cell", row)
		}
	}

	store.ResetReads()
	sent := relayFor(t, store, p.A.Tenant, at)
	if len(sent) != 1 || sent[0].Envelope.Scope.TenantId != p.A.Tenant.String() || sent[0].Envelope.EventType != events.CatalogImportActivated {
		t.Fatalf("the relay for tenant A sent %+v", sent)
	}
	if sent[0].Key.AggregateType() != domain.AggregateCatalog || sent[0].Envelope.Routing.ProducerCellId != tenanttest.CellPrimary {
		t.Errorf("the fact was not read from the catalogue partition of this cell: %+v", sent[0])
	}
	baseReads := 0
	for _, read := range store.Reads() {
		if read.Index {
			continue
		}
		baseReads++
		if !strings.HasPrefix(read.PK, "TENANT#"+tenanttest.TenantARaw+"#") {
			t.Errorf("the relay for tenant A read base item %s", read)
		}
	}
	if baseReads != 1 {
		t.Errorf("the relay read %d base items, want the one row it sent", baseReads)
	}

	// After dispatch the fact of Tenant A is no longer pending; that of
	// Tenant B is.
	remaining := allPending(t, store, at)
	if len(remaining) != 1 || !remaining[0].Tenant.Equal(p.B.Tenant) {
		t.Fatalf("pending after the relay for tenant A = %+v", remaining)
	}
	for _, row := range store.PendingIndexRows() {
		if strings.Contains(row, tenanttest.TenantARaw) {
			t.Errorf("a dispatched row is still indexed: %s", row)
		}
	}
	if remaining[0].EventId != sent[0].Envelope.EventId {
		t.Errorf("the same row in two tenants carries two event ids: %s and %s", remaining[0].EventId, sent[0].Envelope.EventId)
	}

	// The key presented under the scope of Tenant B addresses its own row,
	// never that of Tenant A; the platform and unset scopes address nothing.
	key := remaining[0].Key
	msg, err := store.LoadPending(ctx, p.B.Scope, key)
	if err != nil || msg.Envelope.Scope.TenantId != p.B.Tenant.String() {
		t.Fatalf("the reload of tenant B = %+v, %v", msg.Envelope.Scope, err)
	}
	if _, err := store.LoadPending(ctx, p.A.Scope, key); !errors.Is(err, outbound.ErrNotPending) {
		t.Errorf("the dispatched row of tenant A reloads as %v, want ErrNotPending", err)
	}
	if _, err := store.LoadPending(ctx, p.Platform.Scope, key); err == nil {
		t.Error("the platform scope reloaded a tenant outbox row")
	}
	if err := store.MarkDispatched(ctx, p.Platform.Scope, key); err == nil {
		t.Error("the platform scope dispatched a tenant outbox row")
	}
	if _, err := store.LoadPending(ctx, sk.DataScope{}, key); err == nil {
		t.Error("an unscoped reload was accepted")
	}
}

// Phase 4 fixture: a dispatch of a row that is no longer pending is a
// conflict, not a second send. A relay that lost the race reloads nothing to
// send, and a row that never carried a message cannot be dispatched at all.
func TestADispatchOfARowNoLongerPendingIsAConflictNotASecondSend(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	live := load(t, service(t, store), p.A.Context, 0, "Chargers", "EV-1")

	facts := allPending(t, store, at)
	if len(facts) != 1 {
		t.Fatalf("pending = %+v; only the activation may pend", facts)
	}
	fact := facts[0]
	first, err := store.LoadPending(ctx, fact.Scope(), fact.Key)
	if err != nil {
		t.Fatal(err)
	}
	// A second relay read the same entry before the first marked it.
	second, err := store.LoadPending(ctx, fact.Scope(), fact.Key)
	if err != nil {
		t.Fatal(err)
	}
	if string(first.Encoded) != string(second.Encoded) {
		t.Fatal("two reloads of one row returned different bytes; the message is not decided by the commit")
	}
	if err := store.MarkDispatched(ctx, fact.Scope(), fact.Key); err != nil {
		t.Fatalf("the first dispatch: %v", err)
	}
	if err := store.MarkDispatched(ctx, fact.Scope(), fact.Key); !errors.Is(err, outbound.ErrNotPending) {
		t.Fatalf("the second dispatch = %v, want ErrNotPending", err)
	}
	if _, err := store.LoadPending(ctx, fact.Scope(), fact.Key); !errors.Is(err, outbound.ErrNotPending) {
		t.Fatalf("a reload after dispatch = %v, want ErrNotPending, so this relay sends nothing twice", err)
	}
	if got := allPending(t, store, at); len(got) != 0 {
		t.Fatalf("pending after dispatch = %+v", got)
	}
	id, _ := domain.ParseImportId(live.ImportId)
	local, err := outbound.NewImportOutboxKey(id, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.MarkDispatched(ctx, p.A.Scope, local); !errors.Is(err, outbound.ErrNotPending) {
		t.Errorf("dispatching a local row = %v, want ErrNotPending", err)
	}
	if _, err := store.LoadPending(ctx, p.A.Scope, local); !errors.Is(err, outbound.ErrNotPending) {
		t.Errorf("reloading a local row = %v, want ErrNotPending", err)
	}
	missing, _ := outbound.NewCatalogOutboxKey(9, 0)
	if _, err := store.LoadPending(ctx, p.A.Scope, missing); !application.IsNotFound(err) {
		t.Errorf("reloading a row that does not exist = %v, want not found", err)
	}
	if err := store.MarkDispatched(ctx, p.A.Scope, missing); !application.IsNotFound(err) {
		t.Errorf("dispatching a row that does not exist = %v, want not found", err)
	}
	if err := store.MarkDispatched(ctx, p.A.Scope, outbound.OutboxKey{}); err == nil {
		t.Error("a key nobody built was dispatched")
	}
	// The dispatched row is still the record of what was committed.
	rows, err := store.CatalogOutbox(ctx, p.A.Scope)
	if err != nil || len(rows) != 1 || rows[0].Outbox.Message == "" || rows[0].Pending() || rows[0].Outbox.NextAttemptAt != nil {
		t.Errorf("rows after dispatch = %+v, %v", rows, err)
	}
}

// The index is read a bounded page at a time in due order, and a cursor this
// index did not issue is refused.
func TestThePendingIndexPagesInDueOrderAndRefusesAForeignCursor(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	clock := sk.NewFixedClock(at)
	svc, err := application.NewService(store.Imports(), store.Catalogs(), store.Products(), clock, sk.NewSequentialIdGenerator())
	if err != nil {
		t.Fatal(err)
	}
	for n := 0; n < 3; n++ {
		load(t, svc, p.A.Context, n, "Chargers", "EV-1")
		clock.Advance(time.Second)
	}
	facts := allPending(t, store, at)
	if len(facts) != 3 {
		t.Fatalf("paged %d facts, want 3", len(facts))
	}
	for i := 1; i < len(facts); i++ {
		if !facts[i].NextAttempt.After(facts[i-1].NextAttempt) {
			t.Errorf("fact %d is not due after fact %d", i, i-1)
		}
		if facts[i].Key.AggregateVersion() != facts[i-1].Key.AggregateVersion()+1 {
			t.Errorf("fact %d is catalogue version %d", i, facts[i].Key.AggregateVersion())
		}
	}
	bucket, _ := outbound.PendingOutboxBucket(at)
	shards, _ := outbound.PendingOutboxShards()
	for _, cursor := range []string{"not-a-key", "REQUESTED#2026-03-01T09:00:00.000000000Z#IMPORT#imp_2m9q4x7k3b8vn5htgpr61z"} {
		if _, err := store.PendingOutbox(ctx, outbound.PendingPageRequest{Bucket: bucket, Shard: shards[0], After: cursor}); !errors.Is(err, application.ErrInvalidCommand) {
			t.Errorf("cursor %q = %v, want ErrInvalidCommand", cursor, err)
		}
	}
	if _, err := store.PendingOutbox(ctx, outbound.PendingPageRequest{Shard: shards[0]}); err == nil {
		t.Error("a page with no time bucket was read")
	}
	if _, err := store.PendingOutbox(ctx, outbound.PendingPageRequest{Bucket: bucket}); err == nil {
		t.Error("a page with no shard was read")
	}
	next, _ := bucket.Next()
	if page, err := store.PendingOutbox(ctx, outbound.PendingPageRequest{Bucket: next, Shard: shards[0]}); err != nil || len(page.Facts) != 0 {
		t.Errorf("the partition of the next day = %+v, %v", page, err)
	}
}

// --- rendering, goldens and budgets ---------------------------------------------------

// activatedWith builds a one-chunk import of file 0 under the given vendor and
// activates it by the given actor, returning the catalogue and the events of
// the activation, and the import with the events that made it.
func activatedWith(t *testing.T, scope sk.DataScope, vendorRaw, actor string) (*domain.Catalog, []domain.Event, *domain.CatalogImport, []domain.Event) {
	t.Helper()
	id := mustImportId(t)
	d1 := sk.ContentHashOf(chunkBytesOf(0, 1))
	source := domain.SourceDigestOf([]domain.ChunkDigest{{Number: 1, Digest: d1}})
	vendor, err := domain.ParseReference(vendorRaw)
	if err != nil {
		t.Fatal(err)
	}
	imp, evts, err := domain.RequestImport(scope, id, source, vendor, 1, "operator-7", goldenAt)
	if err != nil {
		t.Fatalf("RequestImport: %v", err)
	}
	read, err := imp.ReadChunk(1, []domain.CatalogProduct{mustProduct(t, "EV-1", "Chargers", id, 1)}, d1, goldenAt.Add(time.Minute))
	if err != nil {
		t.Fatalf("ReadChunk: %v", err)
	}
	valid, err := imp.MarkValidated(goldenAt.Add(2 * time.Minute))
	if err != nil {
		t.Fatalf("MarkValidated: %v", err)
	}
	catalog, err := domain.NewCatalog(scope, goldenAt)
	if err != nil {
		t.Fatal(err)
	}
	activated, err := catalog.Activate(imp, actor, goldenAt.Add(3*time.Minute))
	if err != nil {
		t.Fatalf("Activate: %v", err)
	}
	return catalog, activated, imp, append(append(evts, read...), valid...)
}

// The stored shape of the outbox rows of both aggregates. Regenerate with
//
//	go test ./internal/catalog/adapters/outbound/ -run TestGolden -update
func TestGoldenOutboxRows(t *testing.T) {
	p := tenanttest.Paired(t)
	catalog, activated, imp, importEvents := activatedWith(t, p.A.Scope, "Acme Charging", "operator-7")
	importRows, err := outbound.ToImportOutboxItems(p.A.Scope, testCell(t), testFences, imp, 0, importEvents)
	if err != nil {
		t.Fatalf("ToImportOutboxItems: %v", err)
	}
	catalogRows, err := outbound.ToCatalogOutboxItems(p.A.Scope, testCell(t), testFences, catalog, 1, activated)
	if err != nil {
		t.Fatalf("ToCatalogOutboxItems: %v", err)
	}
	assertGolden(t, "outbox_rows.golden.json", append(importRows, catalogRows...))
}

// Every event of a commit gets a row, numbered within its version in the
// order the aggregate produced them; only the catalogued fact carries a
// message and the pending attributes, rendered from the cell and fences of
// the commit.
func TestOutboxRowsRenderTheirEventAndOnlyTheCataloguedFactPends(t *testing.T) {
	p := tenanttest.Paired(t)
	catalog, activated, imp, importEvents := activatedWith(t, p.A.Scope, "Acme Charging", "operator-7")
	rows, err := outbound.ToImportOutboxItems(p.A.Scope, testCell(t), testFences, imp, 0, importEvents)
	if err != nil {
		t.Fatal(err)
	}
	pk, _ := outbound.ImportPartitionKey(p.A.Scope, imp.Id())
	for i, row := range rows {
		want := fmt.Sprintf("OUTBOX#V#%020d#000", i+1)
		if row.PK != pk.String() || row.SK != want || row.Pending() || row.Outbox.Message != "" {
			t.Errorf("import row %d = %s | %s pending=%v", i, row.PK, row.SK, row.Pending())
		}
		if row.Outbox.Event.Name != importEvents[i].EventName() {
			t.Errorf("import row %d renders %s, want %s", i, row.Outbox.Event.Name, importEvents[i].EventName())
		}
	}
	catalogRows, err := outbound.ToCatalogOutboxItems(p.A.Scope, testCell(t), testFences, catalog, 1, activated)
	if err != nil || len(catalogRows) != 1 {
		t.Fatalf("catalogue rows = %v, %v", catalogRows, err)
	}
	row := catalogRows[0]
	catalogPK, _ := outbound.CatalogPartitionKey(p.A.Scope)
	if row.PK != catalogPK.String() || row.SK != "OUTBOX#V#00000000000000000002#000" || !row.Pending() {
		t.Fatalf("the activation row is %s | %s pending=%v", row.PK, row.SK, row.Pending())
	}
	env, err := events.Decode([]byte(row.Outbox.Message))
	if err != nil {
		t.Fatal(err)
	}
	if env.EventId != row.Outbox.EventId || env.Routing.ProducerCellId != tenanttest.CellPrimary ||
		env.Authority.Epoch != testFences.Authority || env.Scope.TenantEpoch != testFences.Lifecycle {
		t.Errorf("the message was not rendered from the cell and fences of the commit: %+v", env)
	}
	if !row.Outbox.NextAttemptAt.Equal(goldenAt.Add(3 * time.Minute)) {
		t.Errorf("the first attempt is due at %v, want when the fact occurred", row.Outbox.NextAttemptAt)
	}

	// Two events of one version are two ordinals, in order, with two ids.
	twice, err := outbound.ToCatalogOutboxItems(p.A.Scope, testCell(t), testFences, catalog, 1, []domain.Event{activated[0], activated[0]})
	if err != nil {
		t.Fatal(err)
	}
	if twice[0].SK != "OUTBOX#V#00000000000000000002#000" || twice[1].SK != "OUTBOX#V#00000000000000000002#001" || twice[0].Outbox.EventId == twice[1].Outbox.EventId {
		t.Errorf("ordinals within one version: %s, %s", twice[0].SK, twice[1].SK)
	}
	// An event goes to the partition of the aggregate that produced it and
	// nowhere else.
	if _, err := outbound.ToCatalogOutboxItems(p.A.Scope, testCell(t), testFences, catalog, 1, importEvents[:1]); err == nil {
		t.Error("an import event was written to the catalogue partition")
	}
	if _, err := outbound.ToImportOutboxItems(p.A.Scope, testCell(t), testFences, imp, 0, activated); err == nil {
		t.Error("a catalogue event was written to an import partition")
	}
	for name, bad := range map[string][]domain.Event{"no event": {nil}} {
		if _, err := outbound.ToImportOutboxItems(p.A.Scope, testCell(t), testFences, imp, 0, bad); err == nil {
			t.Errorf("%s was mapped", name)
		}
	}
	if _, err := outbound.ToImportOutboxItems(p.A.Scope, keygrammar.CellId{}, testFences, imp, 0, importEvents); err == nil {
		t.Error("a row was rendered with no cell")
	}
	if _, err := outbound.NewStore(keygrammar.CellId{}); err == nil {
		t.Error("a store was composed with no cell")
	}
}

// The event id is derived from the row, so a reconstruction yields the same
// one; it is opaque, the two aggregates never share one, and the tenant is not
// an input even for the catalogue, whose identity is its tenant.
func TestEventIdsAreDerivedFromTheRow(t *testing.T) {
	id := mustImportId(t)
	key := func(v uint64, o int) outbound.OutboxKey {
		k, err := outbound.NewImportOutboxKey(id, v, o)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	catalogKey, err := outbound.NewCatalogOutboxKey(1, 0)
	if err != nil {
		t.Fatal(err)
	}
	first, err := outbound.EventIdFor(key(1, 0))
	if err != nil {
		t.Fatal(err)
	}
	again, _ := outbound.EventIdFor(key(1, 0))
	other, _ := outbound.EventIdFor(key(1, 1))
	next, _ := outbound.EventIdFor(key(2, 0))
	catalog, _ := outbound.EventIdFor(catalogKey)
	seen := map[string]bool{}
	for _, v := range []string{first, other, next, catalog} {
		if seen[v] {
			t.Fatalf("two rows share the event id %s", v)
		}
		seen[v] = true
		if err := sk.ValidateOpaqueId("evt", v); err != nil {
			t.Fatalf("%s is not an opaque id: %v", v, err)
		}
	}
	if first != again {
		t.Fatalf("one row derived two ids: %s, %s", first, again)
	}
	for _, bad := range []struct {
		version uint64
		ordinal int
	}{{0, 0}, {1, -1}, {1, 1000}} {
		if _, err := outbound.NewImportOutboxKey(id, bad.version, bad.ordinal); err == nil {
			t.Errorf("a key was built for version %d ordinal %d", bad.version, bad.ordinal)
		}
		if _, err := outbound.NewCatalogOutboxKey(bad.version, bad.ordinal); err == nil {
			t.Errorf("a catalogue key was built for version %d ordinal %d", bad.version, bad.ordinal)
		}
	}
	if _, err := outbound.NewImportOutboxKey(domain.ImportId{}, 1, 0); err == nil {
		t.Error("a key was built for no import")
	}
	if _, err := outbound.EventIdFor(outbound.OutboxKey{}); err == nil {
		t.Error("an event id was derived for a key nobody built")
	}
}

// Phase 4 maximum-size fixture (NFR-CAP-001, ADR-0003 clause 7). The one row
// that carries a message is the activation. Its vendor is bounded by the
// domain (MaxReferenceLength characters); the actor who activated it is not:
// the admitted subject has no byte bound, and none is invented here (P-04).
// What bounds the row is the 64 KiB message cap: the actor is grown until the
// message is refused, and the largest row the commit admits, rendered at its
// worst (every character one that JSON escapes in the event, in the message
// and again in the row), stays within the 262,144-byte item budget.
func TestMaximumSizeOutboxRowStaysWithinTheItemBudget(t *testing.T) {
	p := tenanttest.Paired(t)
	worst := strings.Repeat("\\", domain.MaxReferenceLength)
	render := func(n int) (outbound.Item, error) {
		catalog, activated, _, _ := activatedWith(t, p.A.Scope, worst, strings.Repeat("\\", n))
		rows, err := outbound.ToCatalogOutboxItems(p.A.Scope, testCell(t), testFences, catalog, 1, activated)
		if err != nil {
			return outbound.Item{}, err
		}
		return rows[0], nil
	}
	lo, hi := 1, outbound.MaxMessageBytes
	if _, err := render(lo); err != nil {
		t.Fatalf("a one-character actor was refused: %v", err)
	}
	if _, err := render(hi); !errors.Is(err, outbound.ErrOverBudget) {
		t.Fatalf("an actor of %d escaped characters = %v, want ErrOverBudget", hi, err)
	}
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		if _, err := render(mid); err == nil {
			lo = mid
		} else if errors.Is(err, outbound.ErrOverBudget) {
			hi = mid
		} else {
			t.Fatalf("render(%d): %v", mid, err)
		}
	}
	row, err := render(lo)
	if err != nil {
		t.Fatal(err)
	}
	size := outbound.ItemBytes(row)
	t.Logf("largest admitted activation row: actor of %d characters, message %d bytes (cap %d), row %d bytes (budget %d)",
		lo, len(row.Outbox.Message), outbound.MaxMessageBytes, size, outbound.MaxItemBytes)
	if size > outbound.MaxItemBytes {
		t.Errorf("the largest admitted row is %d bytes, over the %d-byte budget", size, outbound.MaxItemBytes)
	}
	if len(row.Outbox.Message) < outbound.MaxMessageBytes-64 {
		t.Errorf("the fixture is not at the message cap: %d bytes", len(row.Outbox.Message))
	}
}

// The gap the maximum-size fixture cannot close: a chunk problem, a rejection
// or rollback reason and an actor reach local rows, which carry no message,
// and the domain bounds none of them in bytes. The commit refuses such a row
// against the item budget rather than store it, and writes nothing.
func TestALocalRowOverTheItemBudgetIsRefusedAtCommit(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	imp, evts := requested(t, p.A.Scope, "imp_2m9q4x7k3b8vn5htgpr61z", 0)
	if err := store.Imports().Create(ctx, p.A.Scope, testFences, imp, evts); err != nil {
		t.Fatal(err)
	}
	expected := imp.Version()
	failed, err := imp.FailChunk(1, strings.Repeat("p", outbound.MaxItemBytes), at.Add(time.Minute))
	if err != nil {
		t.Fatalf("the domain refused the problem: %v", err)
	}
	before := store.Rows()
	if err := store.Imports().Save(ctx, p.A.Scope, testFences, imp, expected, failed); !errors.Is(err, outbound.ErrOverBudget) {
		t.Fatalf("an oversized local row = %v, want ErrOverBudget", err)
	}
	if after := store.Rows(); strings.Join(after, ";") != strings.Join(before, ";") {
		t.Error("a refused commit wrote something")
	}
}

// The transaction budget, measured rather than assumed. The outbox rows of an
// aggregate commit in the transaction that writes its META, so they add to
// its action count. The largest write is a reclassification: one Create of a
// derived import of one chunk holding up to MaxProductsPerChunk products,
// with the three events that made it (requested, chunk read, validated).
// Without its product items it is six actions; with them it exceeds the
// 50-action DynamoDB transaction budget, which is the exception repository.go
// records for a durable adapter to settle (WP-2.1). The outbox rows are not
// part of that exception.
func TestTheLargestTransactionCarriesItsOutboxRowsWithMeta(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	id := mustImportId(t)
	d1 := sk.ContentHashOf(chunkBytesOf(7, 1))
	source := domain.SourceDigestOf([]domain.ChunkDigest{{Number: 1, Digest: d1}})
	vendor, _ := domain.ParseReference("Acme Charging")
	imp, evts, err := domain.RequestImport(p.A.Scope, id, source, vendor, 1, "operator-7", at)
	if err != nil {
		t.Fatal(err)
	}
	chunk := make([]domain.CatalogProduct, 0, domain.MaxProductsPerChunk)
	for n := 0; n < domain.MaxProductsPerChunk; n++ {
		chunk = append(chunk, mustProduct(t, fmt.Sprintf("EV-%04d", n), "Chargers", id, 1))
	}
	read, err := imp.ReadChunk(1, chunk, d1, at)
	if err != nil {
		t.Fatal(err)
	}
	valid, err := imp.MarkValidated(at)
	if err != nil {
		t.Fatal(err)
	}
	all := append(append(evts, read...), valid...)

	items, err := outbound.ToImportItems(p.A.Scope, imp)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := outbound.ToImportOutboxItems(p.A.Scope, testCell(t), testFences, imp, 0, all)
	if err != nil {
		t.Fatal(err)
	}
	products := domain.MaxProductsPerChunk
	withoutProducts := len(items) - products + 1 + len(rows)
	t.Logf("largest transaction: META + source claim + chunk + %d outbox rows = %d actions; with its %d product items %d actions (DynamoDB budget 50)",
		len(rows), withoutProducts, products, withoutProducts+products)
	if len(rows) != 3 || withoutProducts != 6 {
		t.Errorf("the largest transaction without products is %d actions with %d rows, want 6 with 3", withoutProducts, len(rows))
	}

	before := len(store.Rows())
	if err := store.Imports().Create(ctx, p.A.Scope, testFences, imp, all); err != nil {
		t.Fatal(err)
	}
	if written := len(store.Rows()) - before; written != withoutProducts+products {
		t.Errorf("the commit wrote %d items, want %d", written, withoutProducts+products)
	}
	stored, err := store.ImportOutbox(ctx, p.A.Scope, id)
	if err != nil || len(stored) != 3 {
		t.Fatalf("the outbox rows did not commit with META: %d, %v", len(stored), err)
	}
}

// No partial outbox: every row is rendered and every condition checked before
// any is written, so an event the mapper refuses, anywhere in the list, leaves
// no row, no META and no claim behind.
func TestAnOutboxIsStagedWholeOrNotAtAll(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	imp, evts := requested(t, p.A.Scope, "imp_2m9q4x7k3b8vn5htgpr61z", 0)
	_, foreign := requested(t, p.B.Scope, "imp_2m9q4x7k3b8vn5htgpr61z", 0)
	for name, bad := range map[string][]domain.Event{
		"a nil second event":          {evts[0], nil},
		"a foreign second event":      {evts[0], foreign[0]},
		"an event of a later version": {evts[0], versionOf(evts[0], 2)},
	} {
		if err := store.Imports().Create(ctx, p.A.Scope, testFences, imp, bad); err == nil {
			t.Errorf("%s was committed", name)
		}
		if rows := store.Rows(); len(rows) != 0 {
			t.Fatalf("%s left %v", name, rows)
		}
	}
	if err := store.Imports().Create(ctx, p.A.Scope, testFences, imp, evts); err != nil {
		t.Fatalf("the whole commit was refused after the partial ones: %v", err)
	}
}

// versionOf is an event that claims another version than the one it was
// produced at.
type reversioned struct {
	domain.Event
	version uint64
}

func (r reversioned) AggregateVersion() uint64 { return r.version }

func versionOf(e domain.Event, version uint64) domain.Event {
	return reversioned{Event: e, version: version}
}
