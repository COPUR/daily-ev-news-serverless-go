package outbound_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

// These are the phase 4 fixtures of the data key design plan for Workflow
// operations (slice DKP-11, backlog DKB-07): the co-located outbox, its sparse
// pending index and the relay contract over it. Workflow operations consumes
// no message, so it holds no inbox and this file has no inbox fixture.

// testFences are the fences every commit in these tests is admitted under.
var testFences = sk.Epochs{Lifecycle: 2, Authority: 5}

// maxItemBytes is the NFR-CAP-001 item budget ADR-0003 clause 7 records.
const maxItemBytes = 262_144

const runARaw = "run_2m9q4x7k3b8vn5htgpr61z"

var anyRequest = domain.StartRunFingerprint(domain.RunId{})

// accepted admits a run in scope at when. Its acceptance fact stays local, so
// its first outbox row carries no message.
func accepted(t *testing.T, scope sk.DataScope, runRaw string, when time.Time) (*domain.PipelineRun, []domain.Event) {
	t.Helper()
	run, evts, err := domain.AcceptRun(scope, mustRunId(t, runRaw), mustKey(t, "k-"+runRaw), when)
	if err != nil {
		t.Fatalf("AcceptRun: %v", err)
	}
	return run, evts
}

// begun admits a run, commits it, and begins its first stage, committing the
// progress fact, which crosses the boundary as EVT-WFL-001 and pends.
func begun(t *testing.T, store *outbound.Store, scope sk.DataScope, runRaw string, when time.Time) *domain.PipelineRun {
	t.Helper()
	ctx := context.Background()
	run, evts := accepted(t, scope, runRaw, when)
	if err := store.Create(ctx, scope, testFences, run, anyRequest, evts); err != nil {
		t.Fatalf("Create: %v", err)
	}
	expected := run.Version()
	next, err := run.Begin(when)
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	if err := store.Save(ctx, scope, testFences, run, expected, next); err != nil {
		t.Fatalf("Save: %v", err)
	}
	return run
}

func mustOutboxKey(t *testing.T, id domain.RunId, version uint64, ordinal int) outbound.OutboxKey {
	t.Helper()
	key, err := outbound.NewOutboxKey(id, version, ordinal)
	if err != nil {
		t.Fatalf("NewOutboxKey: %v", err)
	}
	return key
}

// allPending reads every page of every shard of the pending index for the
// time bucket holding when.
func allPending(t *testing.T, store *outbound.Store, when time.Time) []outbound.PendingFact {
	t.Helper()
	bucket, err := outbound.PendingOutboxBucket(when)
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

// relayAll is the relay contract, as FN-EVT-01/02 and every stand-in for them
// follow it: discover through the index, skip what is not this relay's to
// send, reload each row under the tenant its entry names, send, then mark it
// dispatched. It returns what it sent.
func relayAll(t *testing.T, store *outbound.Store, tenant sk.TenantId, when time.Time) []outbound.OutboxMessage {
	t.Helper()
	ctx := context.Background()
	var sent []outbound.OutboxMessage
	for _, fact := range allPending(t, store, when) {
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

// --- the co-located outbox ----------------------------------------------------------

// Phase 4 fixture: two concurrent commits on different runs of Tenant A both
// land, with no key collision. There is no counter to race on: each row is
// keyed by its own run, version and ordinal. Run under -race.
func TestConcurrentCommitsOnDifferentRunsOfOneTenantBothLand(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	ids := []string{"run_2m9q4x7k3b8vn5htgpr61z", "run_3m9q4x7k3b8vn5htgpr61z", "run_4m9q4x7k3b8vn5htgpr61z",
		"run_5m9q4x7k3b8vn5htgpr61z", "run_6m9q4x7k3b8vn5htgpr61z", "run_7m9q4x7k3b8vn5htgpr61z"}

	var wg sync.WaitGroup
	errs := make(chan error, 2*len(ids))
	for _, raw := range ids {
		run, evts := accepted(t, p.A.Scope, raw, at)
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := store.Create(ctx, p.A.Scope, testFences, run, anyRequest, evts); err != nil {
				errs <- fmt.Errorf("create %s: %w", raw, err)
				return
			}
			expected := run.Version()
			next, err := run.Begin(at.Add(time.Minute))
			if err != nil {
				errs <- err
				return
			}
			if err := store.Save(ctx, p.A.Scope, testFences, run, expected, next); err != nil {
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
		rows, err := store.OutboxOf(ctx, p.A.Scope, mustRunId(t, raw))
		if err != nil {
			t.Fatal(err)
		}
		pk, _ := outbound.RunPartitionKey(p.A.Scope, mustRunId(t, raw))
		want := []string{"OUTBOX#V#00000000000000000001#000", "OUTBOX#V#00000000000000000002#000"}
		if len(rows) != len(want) {
			t.Fatalf("%s holds %d outbox rows, want %d", raw, len(rows), len(want))
		}
		for i, row := range rows {
			if row.PK != pk.String() || row.SK != want[i] {
				t.Errorf("%s row %d is %s | %s, want %s | %s", raw, i, row.PK, row.SK, pk, want[i])
			}
		}
	}
	// Acceptance stays local; each run's progress fact pends once.
	if got := len(allPending(t, store, at)); got != len(ids) {
		t.Errorf("the pending index holds %d entries, want %d", got, len(ids))
	}
}

// Phase 4 fixture: a duplicate commit of the same aggregate version is
// refused, and leaves nothing behind.
func TestADuplicateCommitOfOneRunVersionIsRefused(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	run, evts := accepted(t, p.A.Scope, runARaw, at)
	if err := store.Create(ctx, p.A.Scope, testFences, run, anyRequest, evts); err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, p.A.Scope, testFences, run, anyRequest, evts); !errors.Is(err, application.ErrAlreadyExists) {
		t.Fatalf("a second create of version 1 = %v, want ErrAlreadyExists", err)
	}
	expected := run.Version()
	next, err := run.Begin(at.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(ctx, p.A.Scope, testFences, run, expected, next); err != nil {
		t.Fatal(err)
	}
	before := store.Rows()
	if err := store.Save(ctx, p.A.Scope, testFences, run, expected, next); !errors.Is(err, application.ErrVersionConflict) {
		t.Fatalf("a second commit of version 2 = %v, want ErrVersionConflict", err)
	}
	if after := store.Rows(); strings.Join(after, ";") != strings.Join(before, ";") {
		t.Errorf("a refused commit changed the rows:\n%v\n%v", before, after)
	}
	// An event announcing a version the commit did not make has no row to
	// be written to.
	if err := store.Save(ctx, p.A.Scope, testFences, run, run.Version(), next); !errors.Is(err, outbound.ErrIncompleteChange) {
		t.Errorf("an event of an earlier version = %v, want ErrIncompleteChange", err)
	}
}

// DKB-07: the legacy appendOutbox wrote the earlier events of a batch before
// it checked a later event's scope, so a refused batch left a partial outbox.
// Every row is now staged, and every condition checked, before any is
// written: a batch carrying one foreign-scope event writes no row at all,
// whichever position the foreign event holds, on a create and on a save.
func TestTenantIsolationABatchWithAForeignScopeEventWritesNoRow(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	// Tenant B's run has the same id, so its events differ from Tenant A's
	// in scope alone.
	mine, mineEvts := accepted(t, p.A.Scope, runARaw, at)
	_, theirEvts := accepted(t, p.B.Scope, runARaw, at)

	for name, batch := range map[string][]domain.Event{
		"foreign last":  {mineEvts[0], theirEvts[0]},
		"foreign first": {theirEvts[0], mineEvts[0]},
	} {
		if err := store.Create(ctx, p.A.Scope, testFences, mine, anyRequest, batch); !errors.Is(err, outbound.ErrUnscoped) {
			t.Errorf("create, %s: %v, want a scope refusal", name, err)
		}
		if rows := store.Rows(); len(rows) != 0 {
			t.Fatalf("create, %s: a refused batch left rows %v", name, rows)
		}
	}

	if err := store.Create(ctx, p.A.Scope, testFences, mine, anyRequest, mineEvts); err != nil {
		t.Fatal(err)
	}
	theirs, _ := accepted(t, p.B.Scope, runARaw, at)
	theirNext, err := theirs.Begin(at.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	expected := mine.Version()
	myNext, err := mine.Begin(at.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	before, pendingBefore := store.Rows(), store.PendingIndexRows()
	for name, batch := range map[string][]domain.Event{
		"foreign last":  {myNext[0], theirNext[0]},
		"foreign first": {theirNext[0], myNext[0]},
	} {
		if err := store.Save(ctx, p.A.Scope, testFences, mine, expected, batch); !errors.Is(err, outbound.ErrUnscoped) {
			t.Errorf("save, %s: %v, want a scope refusal", name, err)
		}
		if after := store.Rows(); strings.Join(after, ";") != strings.Join(before, ";") {
			t.Errorf("save, %s: a refused batch changed the rows:\n%v\n%v", name, before, after)
		}
		if after := store.PendingIndexRows(); strings.Join(after, ";") != strings.Join(pendingBefore, ";") {
			t.Errorf("save, %s: a refused batch changed the pending index: %v", name, after)
		}
	}
	stored, err := store.Load(ctx, p.A.Scope, mine.Id())
	if err != nil || stored.Version() != expected {
		t.Errorf("a refused batch moved META: %v, %v", stored, err)
	}
	// Nothing was written under Tenant B's scope either.
	if rows, err := store.OutboxOf(ctx, p.B.Scope, mine.Id()); err != nil || len(rows) != 0 {
		t.Errorf("tenant B holds %d outbox rows after tenant A's refused batches: %v", len(rows), err)
	}
}

// Every event of a commit gets a row, numbered within its version in the
// order the aggregate produced them; a row that crosses carries its message,
// rendered from the commit's cell and fences, and the pending attributes, and
// one that stays local carries neither.
func TestOutboxRowsRenderTheirEventAndOnlyCataloguedFactsPend(t *testing.T) {
	p := tenanttest.Paired(t)
	cell, err := keygrammar.ParseCellId(tenanttest.CellPrimary)
	if err != nil {
		t.Fatal(err)
	}
	run, evts := accepted(t, p.A.Scope, runARaw, at)
	next, err := run.Begin(at.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := outbound.ToOutboxRecords(p.A.Scope, cell, testFences, run, 0, append(evts, next...))
	if err != nil {
		t.Fatalf("ToOutboxRecords: %v", err)
	}
	if len(rows) != 2 || rows[0].SK != "OUTBOX#V#00000000000000000001#000" || rows[1].SK != "OUTBOX#V#00000000000000000002#000" {
		t.Fatalf("rows = %+v", rows)
	}
	acceptance, progress := rows[0], rows[1]
	if acceptance.Pending() || acceptance.Message != "" || acceptance.Event.IdempotencyKey != "k-"+runARaw || acceptance.Event.FirstStage != "ACQUIRE" {
		t.Fatalf("the local acceptance pends or lost its content: %+v", acceptance)
	}
	if !progress.Pending() || progress.Message == "" || progress.NextAttemptAt == "" || progress.InvPK == "" {
		t.Fatalf("EVT-WFL-001 did not pend: %+v", progress)
	}
	env, err := events.Decode([]byte(progress.Message))
	if err != nil {
		t.Fatalf("the stored message does not decode: %v", err)
	}
	if env.EventType != events.PipelineRunProgressed || env.EventId != progress.EventId ||
		env.Routing.ProducerCellId != tenanttest.CellPrimary ||
		env.Authority.Epoch != testFences.Authority || env.Scope.TenantEpoch != testFences.Lifecycle ||
		env.AggregateId != runARaw || env.AggregateVersion != 2 {
		t.Errorf("the message was not rendered from the commit's cell, fences and row: %+v", env)
	}
	payload, err := events.DecodePayload[events.PipelineRunProgressedV1](env)
	if err != nil || payload.RunId != runARaw || payload.Attempt != 1 {
		t.Errorf("payload = %+v, %v", payload, err)
	}

	// Two events of one version are two ordinals, in order.
	twice := []domain.Event{next[0], next[0]}
	both, err := outbound.ToOutboxRecords(p.A.Scope, cell, testFences, run, 1, twice)
	if err != nil {
		t.Fatal(err)
	}
	if both[0].SK != "OUTBOX#V#00000000000000000002#000" || both[1].SK != "OUTBOX#V#00000000000000000002#001" || both[0].EventId == both[1].EventId {
		t.Errorf("ordinals within one version: %s (%s), %s (%s)", both[0].SK, both[0].EventId, both[1].SK, both[1].EventId)
	}
	if _, err := outbound.ToOutboxRecords(p.A.Scope, cell, testFences, run, 0, []domain.Event{nil}); err == nil {
		t.Error("a nil event was mapped")
	}
	other, otherEvts := accepted(t, p.A.Scope, "run_3m9q4x7k3b8vn5htgpr61z", at)
	if _, err := outbound.ToOutboxRecords(p.A.Scope, cell, testFences, run, 0, otherEvts); err == nil {
		t.Errorf("an event of run %s was mapped onto run %s", other.Id(), run.Id())
	}
	if _, err := outbound.ToOutboxRecords(p.A.Scope, keygrammar.CellId{}, testFences, run, 0, evts); err == nil {
		t.Error("a row was rendered with no cell")
	}
	if _, err := outbound.NewStore(keygrammar.CellId{}); err == nil {
		t.Error("a store was composed with no cell")
	}
}

// The event id is derived from the row, so a reconstruction yields the same
// one; it is opaque, and the same row in two tenants carries the same id.
func TestEventIdsAreDerivedFromTheRow(t *testing.T) {
	id := mustRunId(t, runARaw)
	first, err := outbound.EventIdFor(id, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := outbound.EventIdFor(id, 1, 0)
	other, _ := outbound.EventIdFor(id, 1, 1)
	next, _ := outbound.EventIdFor(id, 2, 0)
	if first != again || first == other || first == next || other == next {
		t.Fatalf("event ids %s %s %s %s", first, again, other, next)
	}
	if err := sk.ValidateOpaqueId("evt", first); err != nil {
		t.Fatalf("%s is not an opaque id: %v", first, err)
	}
	for _, bad := range []struct {
		version uint64
		ordinal int
	}{{0, 0}, {1, -1}, {1, 1000}} {
		if _, err := outbound.EventIdFor(id, bad.version, bad.ordinal); err == nil {
			t.Errorf("an event id was derived for version %d ordinal %d", bad.version, bad.ordinal)
		}
	}
	if _, err := outbound.EventIdFor(domain.RunId{}, 1, 0); err == nil {
		t.Error("an event id was derived for no run")
	}
}

// NFR-CAP-001 and ADR-0004 clause 12: a fact whose message would exceed the
// 64 KiB event contract budget is refused at commit, and nothing is written.
func TestAMessageOverTheEventContractBudgetIsRefusedAtCommit(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	run, evts := accepted(t, p.A.Scope, runARaw, at)
	if err := store.Create(ctx, p.A.Scope, testFences, run, anyRequest, evts); err != nil {
		t.Fatal(err)
	}
	expected := run.Version()
	ended, err := run.Abandon("operator-a", strings.Repeat("r", outbound.MaxMessageBytes), at.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	before := store.Rows()
	if err := store.Save(ctx, p.A.Scope, testFences, run, expected, ended); !errors.Is(err, outbound.ErrOverBudget) {
		t.Fatalf("an oversized fact = %v, want ErrOverBudget", err)
	}
	if after := store.Rows(); strings.Join(after, ";") != strings.Join(before, ";") {
		t.Errorf("a refused commit changed the rows:\n%v\n%v", before, after)
	}
	if stored, err := store.Load(ctx, p.A.Scope, run.Id()); err != nil || stored.Version() != expected {
		t.Errorf("a refused commit moved META: %v, %v", stored, err)
	}
}

// --- the pending index and the relay ------------------------------------------------

// Phase 4 fixture: the relay finds Tenant A's pending facts through the
// sparse index, reloads each under Tenant A's scope, and reads no Tenant B
// row doing it. Tenant A and Tenant B share the run id, so every event id and
// every sort key but the tenant is identical: only scope separates them.
func TestTenantIsolationTheRelayFindsATenantsPendingFactsThroughTheIndexOnly(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		begun(t, store, who.Scope, runARaw, at)
	}
	// The index is cell routing: both tenants' entries share its partition,
	// each naming its own tenant.
	index := store.PendingIndexRows()
	if len(index) != 2 {
		t.Fatalf("pending index = %v", index)
	}
	for _, row := range index {
		if !strings.HasPrefix(row, "CELL#"+tenanttest.CellPrimary+"#OUTBOX#2026-03-01#000 | ") {
			t.Errorf("pending entry %q is not in the cell's day partition", row)
		}
	}

	store.ResetReads()
	sent := relayAll(t, store, p.A.Tenant, at)
	if len(sent) != 1 || sent[0].Envelope.Scope.TenantId != p.A.Tenant.String() || sent[0].Envelope.EventType != events.PipelineRunProgressed {
		t.Fatalf("the relay for tenant A sent %+v", sent)
	}
	var baseReads int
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
		t.Errorf("the relay reloaded %d base items to send one fact", baseReads)
	}

	// After dispatch Tenant A's fact is no longer pending; Tenant B's is.
	remaining := allPending(t, store, at)
	if len(remaining) != 1 || !remaining[0].Tenant.Equal(p.B.Tenant) {
		t.Fatalf("pending after tenant A's relay = %+v", remaining)
	}
	for _, row := range store.PendingIndexRows() {
		if strings.Contains(row, tenanttest.TenantARaw) {
			t.Errorf("a dispatched row is still indexed: %s", row)
		}
	}

	// Tenant A's key presented under Tenant B's scope addresses Tenant B's
	// own row, never Tenant A's; the platform and unset scopes address nothing.
	key := remaining[0].Key
	msg, err := store.LoadPending(ctx, p.B.Scope, key)
	if err != nil || msg.Envelope.Scope.TenantId != p.B.Tenant.String() {
		t.Fatalf("tenant B's reload = %+v, %v", msg.Envelope.Scope, err)
	}
	if _, err := store.LoadPending(ctx, p.A.Scope, key); !errors.Is(err, outbound.ErrNotPending) {
		t.Errorf("tenant A's dispatched row reloads as %v, want ErrNotPending", err)
	}
	if _, err := store.LoadPending(ctx, p.Platform.Scope, key); err == nil {
		t.Error("the platform scope reloaded a tenant outbox row")
	}
	if err := store.MarkDispatched(ctx, p.Platform.Scope, key); err == nil {
		t.Error("the platform scope dispatched a tenant outbox row")
	}
	if _, err := store.LoadPending(ctx, sk.DataScope{}, key); !errors.Is(err, outbound.ErrUnscoped) {
		t.Errorf("an unscoped reload = %v, want ErrUnscoped", err)
	}
}

// Phase 4 fixture: a dispatch of a row that is no longer pending is a
// conflict, not a second send. A relay that lost the race reloads nothing to
// send, and a row that never carried a message cannot be dispatched at all.
func TestADispatchOfARowNoLongerPendingIsAConflictNotASecondSend(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	run := begun(t, store, p.A.Scope, runARaw, at)

	facts := allPending(t, store, at)
	if len(facts) != 1 {
		t.Fatalf("pending = %+v; the local acceptance must not pend", facts)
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
		t.Fatalf("a reload after dispatch = %v, want ErrNotPending, so nothing is sent twice by this relay", err)
	}
	if got := allPending(t, store, at); len(got) != 0 {
		t.Fatalf("pending after dispatch = %+v", got)
	}
	local := mustOutboxKey(t, run.Id(), 1, 0)
	if err := store.MarkDispatched(ctx, p.A.Scope, local); !errors.Is(err, outbound.ErrNotPending) {
		t.Errorf("dispatching a local row = %v, want ErrNotPending", err)
	}
	if _, err := store.LoadPending(ctx, p.A.Scope, mustOutboxKey(t, run.Id(), 9, 0)); !application.IsNotFound(err) {
		t.Errorf("reloading a row that does not exist = %v, want not found", err)
	}
	if err := store.MarkDispatched(ctx, p.A.Scope, mustOutboxKey(t, run.Id(), 9, 0)); !application.IsNotFound(err) {
		t.Errorf("dispatching a row that does not exist = %v, want not found", err)
	}
	// The dispatched row is still the record of what was committed.
	rows, err := store.OutboxOf(ctx, p.A.Scope, run.Id())
	if err != nil || len(rows) != 2 || rows[1].Message == "" || rows[1].Pending() {
		t.Errorf("rows after dispatch = %+v, %v", rows, err)
	}
}

// The index is read a bounded page at a time in due order, and a cursor this
// index did not issue is refused.
func TestThePendingIndexPagesInDueOrderAndRefusesAForeignCursor(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	ids := []string{"run_2m9q4x7k3b8vn5htgpr61z", "run_3m9q4x7k3b8vn5htgpr61z", "run_4m9q4x7k3b8vn5htgpr61z"}
	for i, raw := range ids {
		begun(t, store, p.A.Scope, raw, at.Add(time.Duration(len(ids)-i)*time.Second))
	}
	facts := allPending(t, store, at)
	if len(facts) != len(ids) {
		t.Fatalf("paged %d facts, want %d", len(facts), len(ids))
	}
	for i := 1; i < len(facts); i++ {
		if facts[i].NextAttempt.Before(facts[i-1].NextAttempt) {
			t.Errorf("fact %d is due before fact %d", i, i-1)
		}
	}
	if facts[0].Key.RunId().String() != ids[len(ids)-1] {
		t.Errorf("the first fact due is %s", facts[0].Key.RunId())
	}
	bucket, _ := outbound.PendingOutboxBucket(at)
	shards, _ := outbound.PendingOutboxShards()
	for _, cursor := range []string{"not-a-key", "STARTED#2026-03-01T09:00:00.000000000Z#RUN#" + runARaw} {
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
		t.Errorf("the next day's partition = %+v, %v", page, err)
	}
}

// --- the size budget -------------------------------------------------------------------

// Phase 4 maximum-size fixture (NFR-CAP-001, ADR-0003 clause 7). The domain
// sets no byte bound on a termination's reason or on the actor who ended a
// run, and none is invented here (P-04): what bounds those fields on a row is
// the 64 KiB event contract budget of the message that carries them too. The
// fixture finds the largest reason that budget admits, as plain text and at
// the worst JSON escaping, shows one byte more is refused, and measures the
// resulting row against the 262,144-byte item budget.
func TestMaximumSizeOutboxRowStaysWithinTheItemBudget(t *testing.T) {
	p := tenanttest.Paired(t)
	cell, err := keygrammar.ParseCellId(tenanttest.CellPrimary)
	if err != nil {
		t.Fatal(err)
	}
	terminate := func(n int, unit string) ([]outbound.OutboxRecord, error) {
		t.Helper()
		run, evts := accepted(t, p.A.Scope, runARaw, at)
		ended, err := run.Abandon("operator-a", strings.Repeat(unit, n), at.Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		return outbound.ToOutboxRecords(p.A.Scope, cell, testFences, run, 0, append(evts, ended...))
	}
	for name, unit := range map[string]string{"plain": "r", "escaped": "\x01"} {
		admitted, refused := 0, outbound.MaxMessageBytes
		if _, err := terminate(refused, unit); !errors.Is(err, outbound.ErrOverBudget) {
			t.Fatalf("%s: a reason of %d units = %v, want ErrOverBudget", name, refused, err)
		}
		for refused-admitted > 1 {
			mid := (admitted + refused) / 2
			_, err := terminate(mid, unit)
			switch {
			case err == nil:
				admitted = mid
			case errors.Is(err, outbound.ErrOverBudget):
				refused = mid
			default:
				t.Fatalf("%s: %v", name, err)
			}
		}
		rows, err := terminate(admitted, unit)
		if err != nil || len(rows) != 2 {
			t.Fatalf("%s: the largest admitted termination: %d rows, %v", name, len(rows), err)
		}
		row := rows[1]
		if len(row.Event.Reason) != admitted || len(row.Message) > outbound.MaxMessageBytes {
			t.Fatalf("%s: the row carries a %d-byte reason and a %d-byte message", name, len(row.Event.Reason), len(row.Message))
		}
		encoded, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: largest admitted reason %d bytes; message %d bytes; row %d JSON bytes; budget %d",
			name, admitted, len(row.Message), len(encoded), maxItemBytes)
		if len(encoded) > maxItemBytes {
			t.Errorf("%s: the row renders to %d JSON bytes, over the %d-byte item budget", name, len(encoded), maxItemBytes)
		}
	}
}
