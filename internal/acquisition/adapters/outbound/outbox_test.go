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
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// These are the phase 4 fixtures of the data key design plan for Acquisition
// (slice DKP-13): the co-located tenant outbox, its sparse pending index, and
// the relay contract over it. The platform outbox has its own fixtures in
// platform_outbox_internal_test.go. Acquisition consumes no message, so it
// has no inbox and no inbox fixture.

// testFences are the fences a commit made directly against the store is
// admitted under; the use cases pass the admitted context's own.
var testFences = sk.Epochs{Lifecycle: 2, Authority: 5}

// allPending reads every page of every shard of the tenant pending index for
// the time bucket holding at.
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

// relayFor is the relay contract as every stand-in for FN-EVT-01/02 follows
// it: discover through the index, skip what is not this relay's to send,
// reload each row under the tenant its entry names, send, then mark it
// dispatched. It returns what it sent.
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

// startedRun admits and starts a run against the rig's enabled policy in the
// domain, without storing it, so a test can commit it directly.
func (r *rig) startedRun(scope sk.DataScope, runRaw string) (*domain.AcquisitionRun, []domain.Event) {
	r.t.Helper()
	policy, err := r.store.LoadPolicy(context.Background(), scope, mustPolicyId(r.t))
	if err != nil {
		r.t.Fatal(err)
	}
	id, err := domain.ParseRunId(runRaw)
	if err != nil {
		r.t.Fatal(err)
	}
	run, accepted, err := domain.AcceptRun(id, policy, nil, 5, r.now)
	if err != nil {
		r.t.Fatal(err)
	}
	started, err := run.Start(run.Version(), r.now)
	if err != nil {
		r.t.Fatal(err)
	}
	return run, append(accepted, started...)
}

// acceptItem records one item on a run in the domain, without storing it.
func (r *rig) acceptItem(run *domain.AcquisitionRun, itemRaw, sourceItemId string) []domain.Event {
	r.t.Helper()
	id, err := domain.ParseRawItemId(itemRaw)
	if err != nil {
		r.t.Fatal(err)
	}
	evts, err := run.AcceptItem(id, sourceItemId, sk.ContentHashOf([]byte(itemRaw)), "raw", r.now, run.Version(), r.now)
	if err != nil {
		r.t.Fatal(err)
	}
	return evts
}

// --- the co-located outbox ----------------------------------------------------------

// Phase 4 fixture: two concurrent commits on different aggregates of Tenant A
// both land, with no key collision. There is no counter to race on: each row
// is keyed by its own run, version and ordinal. Run under -race.
func TestConcurrentCommitsOnDifferentRunsOfOneTenantBothLand(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	tenant := tenanttest.TenantARaw
	policy := r.registerAndEnable(ctx, r.pair.A.Context, tenant)
	ids := []string{"run_2m9q4x7k3b8vn5htgpr61z", "run_3m9q4x7k3b8vn5htgpr61z", "run_4m9q4x7k3b8vn5htgpr61z",
		"run_5m9q4x7k3b8vn5htgpr61z", "run_6m9q4x7k3b8vn5htgpr61z", "run_7m9q4x7k3b8vn5htgpr61z"}

	var wg sync.WaitGroup
	errs := make(chan error, len(ids))
	for i, raw := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			run, err := r.svc.StartRun(ctx, r.pair.A.Context, application.StartRunCommand{
				AssertedTenant: tenant, SourcePolicyId: policy.SourcePolicyId, RunId: raw, BatchLimit: 5,
			})
			if err != nil {
				errs <- fmt.Errorf("start %s: %w", raw, err)
				return
			}
			if _, err := r.svc.RecordItem(ctx, r.pair.A.Context, application.RecordItemCommand{
				AssertedTenant: tenant, RunId: raw, ExpectedVersion: run.Version,
				RawItemId: fmt.Sprintf("raw_%dm9q4x7k3b8vn5htgpr61z", i+2), SourceItemId: "item-1",
				ContentHash: sk.ContentHashOf([]byte(raw)).String(), ObjectClass: "raw", FetchedAt: r.now,
			}); err != nil {
				errs <- fmt.Errorf("record %s: %w", raw, err)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	for _, raw := range ids {
		id, _ := domain.ParseRunId(raw)
		rows, err := r.store.RunOutbox(ctx, r.pair.A.Scope, id)
		if err != nil {
			t.Fatal(err)
		}
		pk, _ := outbound.RunPartitionKey(r.pair.A.Scope, id)
		want := []string{"OUTBOX#V#00000000000000000001#000", "OUTBOX#V#00000000000000000002#000", "OUTBOX#V#00000000000000000003#000"}
		if len(rows) != len(want) {
			t.Fatalf("%s holds %d outbox rows, want %d", raw, len(rows), len(want))
		}
		for i, row := range rows {
			if row.PK != pk.String() || row.SK != want[i] {
				t.Errorf("%s row %d is %s | %s, want %s | %s", raw, i, row.PK, row.SK, pk, want[i])
			}
		}
	}
	if got := len(allPending(t, r.store, r.now)); got != len(ids) {
		t.Errorf("the pending index holds %d entries, want one raw item fact per run, %d", got, len(ids))
	}
}

// Phase 4 fixture: a duplicate commit of the same aggregate version is
// refused, and leaves nothing behind.
func TestADuplicateCommitOfOneAggregateVersionIsRefused(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.registerAndEnable(ctx, r.pair.A.Context, tenanttest.TenantARaw)
	run, started := r.startedRun(r.pair.A.Scope, runIdRaw)
	if err := r.store.CreateRun(ctx, r.pair.A.Scope, testFences, run, started); err != nil {
		t.Fatal(err)
	}
	if err := r.store.CreateRun(ctx, r.pair.A.Scope, testFences, run, started); !errors.Is(err, application.ErrAlreadyExists) {
		t.Fatalf("a second create of versions 1 and 2 = %v, want ErrAlreadyExists", err)
	}
	expected := run.Version()
	accepted := r.acceptItem(run, itemIdRaw, "item-1")
	if err := r.store.SaveRun(ctx, r.pair.A.Scope, testFences, run, expected, accepted); err != nil {
		t.Fatal(err)
	}
	before := r.store.Rows()
	if err := r.store.SaveRun(ctx, r.pair.A.Scope, testFences, run, expected, accepted); !errors.Is(err, application.ErrVersionConflict) {
		t.Fatalf("a second commit of version 3 = %v, want ErrVersionConflict", err)
	}
	if after := r.store.Rows(); strings.Join(after, ";") != strings.Join(before, ";") {
		t.Errorf("a refused commit changed the rows:\n%v\n%v", before, after)
	}
	// An event announcing a version the commit did not make has no row to be
	// written to, and one of another aggregate or scope is refused outright.
	if err := r.store.SaveRun(ctx, r.pair.A.Scope, testFences, run, run.Version(), accepted); !errors.Is(err, outbound.ErrIncompleteChange) {
		t.Errorf("an event of an earlier version = %v, want ErrIncompleteChange", err)
	}
	other, otherEvents := r.startedRun(r.pair.A.Scope, "run_3m9q4x7k3b8vn5htgpr61z")
	if err := r.store.CreateRun(ctx, r.pair.A.Scope, testFences, other, started); err == nil {
		t.Error("a run was committed with another run's events")
	}
	if err := r.store.CreateRun(ctx, r.pair.A.Scope, testFences, other, append(otherEvents, nil)); err == nil {
		t.Error("a nil event was committed")
	}
	if after := r.store.Rows(); strings.Join(after, ";") != strings.Join(before, ";") {
		t.Errorf("a refused commit left a partial outbox:\n%v\n%v", before, after)
	}
}

// The event id is derived from the row, so a reconstruction and every
// redelivery carry the same one; it is opaque, distinct per row, and the same
// row in two tenants carries the same id, so only scope separates them.
func TestEventIdsAreDerivedFromTheRow(t *testing.T) {
	run, policy := mustRunId(t), mustPolicyId(t)
	key := func(k outbound.OutboxKey, err error) outbound.OutboxKey {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	first, err := outbound.EventIdFor(key(outbound.NewRunOutboxKey(run, 3, 0)))
	if err != nil {
		t.Fatal(err)
	}
	again, _ := outbound.EventIdFor(key(outbound.NewRunOutboxKey(run, 3, 0)))
	other, _ := outbound.EventIdFor(key(outbound.NewRunOutboxKey(run, 3, 1)))
	next, _ := outbound.EventIdFor(key(outbound.NewRunOutboxKey(run, 4, 0)))
	policyRow, _ := outbound.EventIdFor(key(outbound.NewPolicyOutboxKey(policy, 3, 0)))
	if first != again || first == other || first == next || other == next || policyRow == first {
		t.Fatalf("event ids %s %s %s %s %s", first, again, other, next, policyRow)
	}
	if err := sk.ValidateOpaqueId("evt", first); err != nil {
		t.Fatalf("%s is not an opaque id: %v", first, err)
	}
	for _, bad := range []struct {
		version uint64
		ordinal int
	}{{0, 0}, {1, -1}, {1, 1000}} {
		if _, err := outbound.NewRunOutboxKey(run, bad.version, bad.ordinal); err == nil {
			t.Errorf("a key was built for version %d ordinal %d", bad.version, bad.ordinal)
		}
	}
	if _, err := outbound.EventIdFor(outbound.OutboxKey{}); err == nil {
		t.Error("an event id was derived for no row")
	}
	if _, err := outbound.NewRunOutboxKey(domain.RunId{}, 1, 0); err == nil {
		t.Error("a key was built for no run")
	}
}

// NFR-CAP-001 and ADR-0004 clause 12: a fact whose message would exceed the
// 64 KiB event contract budget is refused at commit, through the use case, and
// nothing is written: not the receipt, not the run, not a row.
func TestAMessageOverTheEventContractBudgetIsRefusedAtCommit(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	tenant := tenanttest.TenantARaw
	policy := r.registerAndEnable(ctx, r.pair.A.Context, tenant)
	run, err := r.svc.StartRun(ctx, r.pair.A.Context, application.StartRunCommand{
		AssertedTenant: tenant, SourcePolicyId: policy.SourcePolicyId, RunId: runIdRaw, BatchLimit: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	before := r.store.Rows()
	_, err = r.svc.RecordItem(ctx, r.pair.A.Context, application.RecordItemCommand{
		AssertedTenant: tenant, RunId: run.RunId, ExpectedVersion: run.Version,
		RawItemId: itemIdRaw, SourceItemId: strings.Repeat("s", outbound.MaxMessageBytes),
		ContentHash: sk.ContentHashOf([]byte("x")).String(), ObjectClass: "raw", FetchedAt: r.now,
	})
	if !errors.Is(err, outbound.ErrOverBudget) {
		t.Fatalf("an oversized fact = %v, want ErrOverBudget", err)
	}
	if after := r.store.Rows(); strings.Join(after, ";") != strings.Join(before, ";") {
		t.Errorf("a refused commit changed the rows:\n%v\n%v", before, after)
	}
}

// --- the pending index and the relay ------------------------------------------------

// Phase 4 fixture: the relay finds Tenant A's pending facts through the
// sparse index, reloads each under Tenant A's scope, and reads no Tenant B
// row doing it. Tenant A and Tenant B share the policy, run and raw item ids,
// so every event id and every sort key but the tenant is identical: only
// scope separates them.
func TestTenantIsolationTheRelayFindsATenantsPendingFactsThroughTheIndexOnly(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.collect(ctx, r.pair.A.Context, tenanttest.TenantARaw, itemIdRaw)
	r.collect(ctx, r.pair.B.Context, tenanttest.TenantBRaw, itemIdRaw)

	// The index is cell routing: both tenants' entries share its partition,
	// each naming its own tenant, and only the raw item facts pend.
	index := r.store.PendingIndexRows()
	if len(index) != 2 {
		t.Fatalf("pending index = %v", index)
	}
	for _, row := range index {
		if !strings.HasPrefix(row, "CELL#"+tenanttest.CellPrimary+"#OUTBOX#2026-09-12#000 | ") {
			t.Errorf("pending entry %q is not in the cell's day partition", row)
		}
	}

	r.store.ResetReads()
	sent := relayFor(t, r.store, r.pair.A.Tenant, r.now)
	if len(sent) != 1 || sent[0].Envelope.Scope.TenantId != tenanttest.TenantARaw || sent[0].Envelope.EventType != events.RawItemAccepted {
		t.Fatalf("the relay for tenant A sent %+v", sent)
	}
	payload, err := events.DecodePayload[events.RawItemAcceptedV1](sent[0].Envelope)
	if err != nil || payload.RawItemId != itemIdRaw || payload.RunId != runIdRaw {
		t.Fatalf("the sent payload = %+v, %v", payload, err)
	}
	for _, read := range r.store.Reads() {
		if read.Index {
			continue
		}
		if !strings.HasPrefix(read.PK, "TENANT#"+tenanttest.TenantARaw+"#") {
			t.Errorf("the relay for tenant A read base item %s", read)
		}
	}

	// After dispatch Tenant A's fact is no longer pending; Tenant B's is.
	remaining := allPending(t, r.store, r.now)
	if len(remaining) != 1 || !remaining[0].Tenant.Equal(r.pair.B.Tenant) {
		t.Fatalf("pending after tenant A's relay = %+v", remaining)
	}
	for _, row := range r.store.PendingIndexRows() {
		if strings.Contains(row, tenanttest.TenantARaw) {
			t.Errorf("a dispatched row is still indexed: %s", row)
		}
	}

	// Tenant B's key presented under Tenant A's scope addresses Tenant A's own
	// row, never Tenant B's; the platform and unset scopes address nothing.
	key := remaining[0].Key
	msg, err := r.store.LoadPending(ctx, r.pair.B.Scope, key)
	if err != nil || msg.Envelope.Scope.TenantId != tenanttest.TenantBRaw {
		t.Fatalf("tenant B's reload = %+v, %v", msg.Envelope.Scope, err)
	}
	if msg.Envelope.EventId != sent[0].Envelope.EventId {
		t.Error("the same row in two tenants carries two event ids; only scope may separate them")
	}
	if _, err := r.store.LoadPending(ctx, r.pair.A.Scope, key); !errors.Is(err, outbound.ErrNotPending) {
		t.Errorf("tenant A's dispatched row reloads as %v, want ErrNotPending", err)
	}
	if _, err := r.store.LoadPending(ctx, r.pair.Platform.Scope, key); err == nil {
		t.Error("the platform scope reloaded a tenant outbox row")
	}
	if err := r.store.MarkDispatched(ctx, r.pair.Platform.Scope, key); err == nil {
		t.Error("the platform scope dispatched a tenant outbox row")
	}
	if _, err := r.store.LoadPending(ctx, sk.DataScope{}, key); !errors.Is(err, outbound.ErrUnscoped) {
		t.Errorf("an unscoped reload = %v, want ErrUnscoped", err)
	}
	platformKey, err := outbound.NewDefinitionOutboxKey(mustDefinitionId(t, definitionIdRaw), 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.LoadPending(ctx, r.pair.A.Scope, platformKey); err == nil {
		t.Error("the tenant table answered for a platform outbox row")
	}
}

// Phase 4 fixture: a dispatch of a row that is no longer pending is a
// conflict, not a second send. A relay that lost the race reloads nothing to
// send, a row that never carried a message cannot be dispatched at all, and
// the dispatched row is still the record of what was committed. A reload
// before dispatch returns the same bytes, and so the same event id, every
// time: a redelivery is the same message to Content's inbox.
func TestADispatchOfARowNoLongerPendingIsAConflictNotASecondSend(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.collect(ctx, r.pair.A.Context, tenanttest.TenantARaw, itemIdRaw)

	facts := allPending(t, r.store, r.now)
	if len(facts) != 1 {
		t.Fatalf("pending = %+v; only the raw item fact crosses", facts)
	}
	fact := facts[0]
	first, err := r.store.LoadPending(ctx, fact.Scope(), fact.Key)
	if err != nil {
		t.Fatal(err)
	}
	second, err := r.store.LoadPending(ctx, fact.Scope(), fact.Key)
	if err != nil {
		t.Fatal(err)
	}
	if string(first.Encoded) != string(second.Encoded) || first.Envelope.EventId != fact.EventId {
		t.Fatal("two reloads of one row differ; the message is not decided by the commit")
	}
	if err := r.store.MarkDispatched(ctx, fact.Scope(), fact.Key); err != nil {
		t.Fatalf("the first dispatch: %v", err)
	}
	if err := r.store.MarkDispatched(ctx, fact.Scope(), fact.Key); !errors.Is(err, outbound.ErrNotPending) {
		t.Fatalf("the second dispatch = %v, want ErrNotPending", err)
	}
	if _, err := r.store.LoadPending(ctx, fact.Scope(), fact.Key); !errors.Is(err, outbound.ErrNotPending) {
		t.Fatalf("a reload after dispatch = %v, want ErrNotPending, so nothing is sent twice by this relay", err)
	}
	if got := allPending(t, r.store, r.now); len(got) != 0 {
		t.Fatalf("pending after dispatch = %+v", got)
	}
	local, err := outbound.NewPolicyOutboxKey(mustPolicyId(t), 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.store.MarkDispatched(ctx, r.pair.A.Scope, local); !errors.Is(err, outbound.ErrNotPending) {
		t.Errorf("dispatching a local row = %v, want ErrNotPending", err)
	}
	missing, _ := outbound.NewRunOutboxKey(mustRunId(t), 9, 0)
	if _, err := r.store.LoadPending(ctx, r.pair.A.Scope, missing); !errors.Is(err, application.ErrNotFound) {
		t.Errorf("reloading a row that does not exist = %v, want ErrNotFound", err)
	}
	if err := r.store.MarkDispatched(ctx, r.pair.A.Scope, missing); !errors.Is(err, application.ErrNotFound) {
		t.Errorf("dispatching a row that does not exist = %v, want ErrNotFound", err)
	}
	rows, err := r.store.RunOutbox(ctx, r.pair.A.Scope, mustRunId(t))
	if err != nil || len(rows) != 3 || rows[2].Message == "" || rows[2].Pending() || rows[2].EventId != fact.EventId {
		t.Errorf("rows after dispatch = %+v, %v", rows, err)
	}
}

// The index is read a bounded page at a time in due order, a cursor this index
// did not issue is refused, and a page names its bucket and shard.
func TestThePendingIndexPagesInDueOrderAndRefusesAForeignCursor(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.collect(ctx, r.pair.A.Context, tenanttest.TenantARaw, itemIdRaw, secondItemIdRaw, "raw_4m9q4x7k3b8vn5htgpr61z")
	facts := allPending(t, r.store, r.now)
	if len(facts) != 3 {
		t.Fatalf("paged %d facts, want 3", len(facts))
	}
	for i := 1; i < len(facts); i++ {
		if facts[i].NextAttempt.Before(facts[i-1].NextAttempt) {
			t.Errorf("fact %d is due before fact %d", i, i-1)
		}
	}
	bucket, _ := outbound.PendingOutboxBucket(r.now)
	shards, _ := outbound.PendingOutboxShards()
	for _, cursor := range []string{"not-a-key", "2026-09-12T08:00:00.000000000Z#evt_2m9q4x7k3b8vn5htgpr61z"} {
		if _, err := r.store.PendingOutbox(ctx, outbound.PendingPageRequest{Bucket: bucket, Shard: shards[0], After: cursor}); !errors.Is(err, application.ErrInvalidCommand) {
			t.Errorf("cursor %q = %v, want ErrInvalidCommand", cursor, err)
		}
	}
	if _, err := r.store.PendingOutbox(ctx, outbound.PendingPageRequest{Shard: shards[0]}); err == nil {
		t.Error("a page with no time bucket was read")
	}
	if _, err := r.store.PendingOutbox(ctx, outbound.PendingPageRequest{Bucket: bucket}); err == nil {
		t.Error("a page with no shard was read")
	}
	next, _ := bucket.Next()
	if page, err := r.store.PendingOutbox(ctx, outbound.PendingPageRequest{Bucket: next, Shard: shards[0]}); err != nil || len(page.Facts) != 0 {
		t.Errorf("the next day's partition = %+v, %v", page, err)
	}
}

// A store is composed with the cell it commits in; the zero cell is refused,
// because every fact a store renders names the cell that committed it.
func TestAStoreNamesTheCellItCommitsIn(t *testing.T) {
	if _, err := outbound.NewStore(keygrammar.CellId{}); err == nil {
		t.Error("a tenant store was built with no cell")
	}
	if _, err := outbound.NewReferenceStore(keygrammar.CellId{}); err == nil {
		t.Error("a reference store was built with no cell")
	}
	store, _ := newStores(t)
	if store.Cell().String() != tenanttest.CellPrimary {
		t.Errorf("the store commits in %q", store.Cell())
	}
}
