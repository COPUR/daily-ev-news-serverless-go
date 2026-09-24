package outbound_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// These are the phase 4 fixtures of the data key design plan for Duplicate
// resolution (slice DKP-14): the co-located outbox, its sparse pending index,
// the relay contract over it, and the inbox claim the candidate pool commits
// with its effect.

// --- helpers ---------------------------------------------------------------------

// testFences are the fences every test commit is admitted under; they are the
// paired fixtures' admitted epochs.
var testFences = sk.Epochs{Lifecycle: 2, Authority: 5, Placement: 1}

func testCell(t testing.TB) keygrammar.CellId {
	t.Helper()
	cell, err := keygrammar.ParseCellId(tenanttest.CellPrimary)
	if err != nil {
		t.Fatal(err)
	}
	return cell
}

func newStore(t testing.TB) *outbound.Store {
	t.Helper()
	store, err := outbound.NewStore(testCell(t))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	return store
}

// claimFor is the claim of the message that delivered one revision of one
// article: the same candidate is the same message, a new revision a new one.
func claimFor(t testing.TB, c domain.Candidate) application.InboxClaim {
	t.Helper()
	return mustClaim(t, fmt.Sprintf("evt_%s_%d", strings.TrimPrefix(c.Ref().Id(), "art_"), c.Ref().Revision()))
}

func mustClaim(t testing.TB, messageId string) application.InboxClaim {
	t.Helper()
	claim, err := application.NewInboxClaim(application.ConsumerArticleProjector, messageId)
	if err != nil {
		t.Fatalf("NewInboxClaim: %v", err)
	}
	return claim
}

// offer delivers one candidate under the claim of its own message.
func offer(t testing.TB, pool outbound.Candidates, ctx context.Context, scope sk.DataScope, c domain.Candidate) error {
	t.Helper()
	return pool.Offer(ctx, scope, claimFor(t, c), c)
}

// outboxRows reads every outbox row one tenant holds the way an export would:
// its inventory names the rows, and each aggregate partition is then read for
// its outbox children. The rows are ordered by aggregate, version and ordinal.
func outboxRows(t testing.TB, store *outbound.Store, scope sk.DataScope) []outbound.OutboxRecord {
	t.Helper()
	ctx := context.Background()
	entries, err := store.Inventory(ctx, scope)
	if err != nil {
		t.Fatalf("Inventory: %v", err)
	}
	types := map[string]string{"RUN": domain.AggregateRun, "CLUSTER": domain.AggregateCluster, "PROPOSAL": domain.AggregateProposal}
	seen := map[string]bool{}
	var out []outbound.OutboxRecord
	for _, entry := range entries {
		if !strings.HasPrefix(entry.SortKey, "OUTBOX#") || seen[entry.PartitionKey] {
			continue
		}
		seen[entry.PartitionKey] = true
		parts := strings.Split(entry.PartitionKey, "#")
		if len(parts) != 4 || types[parts[2]] == "" {
			t.Fatalf("an outbox row sits in partition %q, which is no aggregate's", entry.PartitionKey)
		}
		rows, err := store.OutboxOf(ctx, scope, types[parts[2]], parts[3])
		if err != nil {
			t.Fatalf("OutboxOf: %v", err)
		}
		out = append(out, rows...)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.AggregateType != b.AggregateType {
			return a.AggregateType < b.AggregateType
		}
		if a.AggregateId != b.AggregateId {
			return a.AggregateId < b.AggregateId
		}
		if a.AggregateVersion != b.AggregateVersion {
			return a.AggregateVersion < b.AggregateVersion
		}
		return a.Ordinal < b.Ordinal
	})
	return out
}

// allPending reads every page of every shard of the pending index for the
// time bucket holding at.
func allPending(t testing.TB, store *outbound.Store, at time.Time) []outbound.PendingFact {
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

// relayFor is the relay contract, as FN-EVT-01/02 and every stand-in for them
// follow it: discover through the index, skip what is not this relay's to
// send, reload each row under the tenant its entry names, send, then mark it
// dispatched. It returns what it sent.
func relayFor(t testing.TB, store *outbound.Store, tenant sk.TenantId, at time.Time) []outbound.OutboxMessage {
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

// completedPass stores a pass of the given candidates that completes at
// completedAt with the given clusters, each formed from the candidates at
// the positions named.
func completedPass(t testing.TB, store *outbound.Store, scope sk.DataScope, runRaw string, candidates uint32, completedAt time.Time, clusters ...[]domain.Candidate) *domain.DedupRun {
	t.Helper()
	ctx := context.Background()
	id, err := domain.ParseRunId(runRaw)
	if err != nil {
		t.Fatal(err)
	}
	threshold, err := domain.NewThreshold(domain.DefaultThresholdBits)
	if err != nil {
		t.Fatal(err)
	}
	run, accepted, err := domain.AcceptRun(scope, id, threshold, completedAt)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Runs().Create(ctx, scope, testFences, run, accepted); err != nil {
		t.Fatalf("Create: %v", err)
	}
	started, err := run.Start(candidates, completedAt)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Runs().Save(ctx, scope, testFences, run, run.Version()-1, started); err != nil {
		t.Fatalf("Save: %v", err)
	}
	formed := make([]domain.DuplicateCluster, 0, len(clusters))
	for i, members := range clusters {
		cid, err := domain.ClusterIdFor(id, i+1)
		if err != nil {
			t.Fatal(err)
		}
		cluster, err := domain.NewCluster(scope, cid, members, completedAt)
		if err != nil {
			t.Fatal(err)
		}
		formed = append(formed, cluster)
	}
	completed, err := run.Complete(formed, completedAt)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Runs().SaveCompleted(ctx, scope, testFences, run, run.Version()-1, formed, completed); err != nil {
		t.Fatalf("SaveCompleted: %v", err)
	}
	return run
}

// runRaws are distinct run ids in the opaque grammar.
var runRaws = []string{
	"drn_4k7m2q9x3b8vn5htgpr61z", "drn_5k7m2q9x3b8vn5htgpr61z", "drn_6k7m2q9x3b8vn5htgpr61z",
	"drn_7k7m2q9x3b8vn5htgpr61z", "drn_8k7m2q9x3b8vn5htgpr61z", "drn_9k7m2q9x3b8vn5htgpr61z",
}

// --- the co-located outbox ----------------------------------------------------------

// Phase 4 fixture: concurrent commits on different aggregates of Tenant A all
// land, with no key collision. There is no counter to race on: each row is
// keyed by its own aggregate, version and ordinal. Run under -race.
func TestConcurrentCommitsOnDifferentAggregatesOfOneTenantAllLand(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	var wg sync.WaitGroup
	for _, raw := range runRaws {
		wg.Add(1)
		go func() {
			defer wg.Done()
			completedPass(t, store, p.A.Scope, raw, 0, at)
		}()
	}
	wg.Wait()

	want := []string{"OUTBOX#V#00000000000000000001#000", "OUTBOX#V#00000000000000000002#000", "OUTBOX#V#00000000000000000003#000"}
	for _, raw := range runRaws {
		pk, err := outbound.RunKey(p.A.Scope, runIdOf(t, raw))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, it := range store.ItemsUnder(pk.String()) {
			if it.Kind == "outbox" {
				got = append(got, it.SK)
			}
		}
		if strings.Join(got, ";") != strings.Join(want, ";") {
			t.Errorf("run %s holds outbox rows %v, want %v", raw, got, want)
		}
	}
	if got := len(allPending(t, store, at)); got != len(runRaws) {
		t.Errorf("the pending index holds %d entries, want one completion per pass, %d", got, len(runRaws))
	}
}

// Phase 4 fixture: a duplicate commit of the same aggregate version is
// refused, and leaves nothing behind.
func TestADuplicateCommitOfOneAggregateVersionIsRefused(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	threshold, _ := domain.NewThreshold(domain.DefaultThresholdBits)
	run, accepted, err := domain.AcceptRun(p.A.Scope, runIdOf(t, firstRun), threshold, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Runs().Create(ctx, p.A.Scope, testFences, run, accepted); err != nil {
		t.Fatal(err)
	}
	if err := store.Runs().Create(ctx, p.A.Scope, testFences, run, accepted); !errors.Is(err, application.ErrAlreadyExists) {
		t.Fatalf("a second create of version 1 = %v, want ErrAlreadyExists", err)
	}
	started, err := run.Start(0, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Runs().Save(ctx, p.A.Scope, testFences, run, 1, started); err != nil {
		t.Fatal(err)
	}
	before := store.ItemsUnder("")
	if err := store.Runs().Save(ctx, p.A.Scope, testFences, run, 1, started); !errors.Is(err, application.ErrVersionConflict) {
		t.Fatalf("a second commit of version 2 = %v, want ErrVersionConflict", err)
	}
	// An event announcing a version the commit does not make has no row to be
	// written to.
	if err := store.Runs().Save(ctx, p.A.Scope, testFences, run, 2, started); !errors.Is(err, application.ErrRefused) {
		t.Errorf("an event of an earlier version = %v, want ErrRefused", err)
	}
	if after := store.ItemsUnder(""); len(after) != len(before) {
		t.Errorf("a refused commit changed the table from %d to %d items", len(before), len(after))
	}
}

// Every event of a commit gets a row in the partition of the aggregate it
// announces; the one catalogued fact carries its message and the pending
// attributes, rendered from the store's cell and the commit's fences, and
// every local event carries neither.
func TestOutboxRowsRenderTheirEventAndOnlyTheCataloguedFactPends(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	a1 := candidate(t, 1, "https://news.example/corridor", "Corridor opens", "One.", at)
	a2 := candidate(t, 2, "https://news.example/corridor?ref=x", "Corridor opens", "Two.", at.Add(1))
	completedPass(t, store, p.A.Scope, firstRun, 2, at, []domain.Candidate{a1, a2})

	runRows, err := store.OutboxOf(ctx, p.A.Scope, domain.AggregateRun, firstRun)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{domain.EventRunAccepted, domain.EventRunStarted, domain.EventRunCompleted}
	if len(runRows) != len(names) {
		t.Fatalf("the run partition holds %d outbox rows, want %d", len(runRows), len(names))
	}
	for i, row := range runRows {
		if row.EventName != names[i] || row.AggregateVersion != uint64(i+1) || row.Ordinal != 0 || row.SchemaVersion != 2 {
			t.Errorf("run row %d is %s v%d #%d schema %d", i, row.EventName, row.AggregateVersion, row.Ordinal, row.SchemaVersion)
		}
		if crosses := row.EventName == domain.EventRunCompleted; row.Pending() != crosses || (row.Message != "") != crosses {
			t.Errorf("run row %s pending=%v message=%dB; only the completion crosses", row.EventName, row.Pending(), len(row.Message))
		}
	}
	completion := runRows[2]
	env, err := events.Decode([]byte(completion.Message))
	if err != nil {
		t.Fatalf("the stored message does not decode: %v", err)
	}
	if env.EventType != events.DedupRunCompleted || env.EventId != completion.EventId ||
		env.Routing.ProducerCellId != tenanttest.CellPrimary || env.Scope.TenantId != p.A.Tenant.String() ||
		env.Authority.Epoch != testFences.Authority || env.Scope.TenantEpoch != testFences.Lifecycle {
		t.Errorf("the message was not rendered from the commit's cell and fences: %+v", env)
	}
	payload, err := events.DecodePayload[events.DedupRunCompletedV1](env)
	if err != nil || payload.RunId != firstRun || payload.ClusterCount != 1 || payload.DuplicateCount != 1 {
		t.Errorf("payload = %+v, %v", payload, err)
	}
	if !completion.NextAttemptAt.Equal(at) {
		t.Errorf("the completion is first due at %s, want when it occurred", completion.NextAttemptAt)
	}

	cid, err := domain.ClusterIdFor(runIdOf(t, firstRun), 1)
	if err != nil {
		t.Fatal(err)
	}
	clusterRows, err := store.OutboxOf(ctx, p.A.Scope, domain.AggregateCluster, cid.String())
	if err != nil {
		t.Fatal(err)
	}
	if len(clusterRows) != 1 {
		t.Fatalf("the cluster partition holds %d outbox rows, want its ClusterFormed", len(clusterRows))
	}
	formedRow := clusterRows[0]
	if formedRow.EventName != domain.EventClusterFormed || formedRow.Pending() || formedRow.Message != "" ||
		formedRow.Event.RunId != firstRun || len(formedRow.Event.Members) != 2 || formedRow.Event.Primary == nil {
		t.Errorf("the ClusterFormed row is %+v", formedRow)
	}
	pk, _ := outbound.ClusterKey(p.A.Scope, cid)
	for _, it := range store.ItemsUnder(pk.String()) {
		if it.Kind == "outbox" && (it.InventoryPK == "" || it.OpsPK != "") {
			t.Errorf("the ClusterFormed item is filed as %+v", it)
		}
	}
}

// The event id is derived from the row, so a reconstruction yields the same
// one; it is opaque, it differs by aggregate type, version and ordinal, and
// the same row in two tenants carries the same id.
func TestEventIdsAreDerivedFromTheRow(t *testing.T) {
	key := func(typ, id string, version uint64, ordinal int) outbound.OutboxKey {
		t.Helper()
		k, err := outbound.NewOutboxKey(typ, id, version, ordinal)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	first, err := outbound.EventIdFor(key(domain.AggregateCluster, someCluster, 1, 0))
	if err != nil {
		t.Fatal(err)
	}
	again, _ := outbound.EventIdFor(key(domain.AggregateCluster, someCluster, 1, 0))
	other, _ := outbound.EventIdFor(key(domain.AggregateCluster, someCluster, 1, 1))
	next, _ := outbound.EventIdFor(key(domain.AggregateCluster, someCluster, 2, 0))
	proposal, _ := outbound.EventIdFor(key(domain.AggregateProposal, someCluster, 1, 0))
	if first != again || first == other || first == next || first == proposal || other == next {
		t.Fatalf("event ids %s %s %s %s %s", first, again, other, next, proposal)
	}
	if err := sk.ValidateOpaqueId("evt", first); err != nil {
		t.Fatalf("%s is not an opaque id: %v", first, err)
	}
	for name, bad := range map[string]func() error{
		"version 0":           func() error { _, err := outbound.NewOutboxKey(domain.AggregateRun, someRun, 0, 0); return err },
		"ordinal -1":          func() error { _, err := outbound.NewOutboxKey(domain.AggregateRun, someRun, 1, -1); return err },
		"ordinal 1000":        func() error { _, err := outbound.NewOutboxKey(domain.AggregateRun, someRun, 1, 1000); return err },
		"unknown aggregate":   func() error { _, err := outbound.NewOutboxKey("Article", someRun, 1, 0); return err },
		"run id of a cluster": func() error { _, err := outbound.NewOutboxKey(domain.AggregateRun, someCluster, 1, 0); return err },
		"no key":              func() error { _, err := outbound.EventIdFor(outbound.OutboxKey{}); return err },
	} {
		if err := bad(); !errors.Is(err, outbound.ErrUnscoped) {
			t.Errorf("%s was accepted or refused untyped: %v", name, err)
		}
	}
}

// NFR-CAP-001 and ADR-0004 clause 12: the one message this context renders,
// EVT-DED-001, is a fixed set of counts, far inside the 64 KiB budget the
// commit enforces. The size is logged so a change to the contract that grows
// it is visible here first.
func TestTheCompletionMessageIsFarInsideTheEventContractBudget(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	completedPass(t, store, p.A.Scope, firstRun, 0, at)
	rows, err := store.OutboxOf(context.Background(), p.A.Scope, domain.AggregateRun, firstRun)
	if err != nil || len(rows) != 3 {
		t.Fatalf("rows = %d, %v", len(rows), err)
	}
	size := len(rows[2].Message)
	t.Logf("EVT-DED-001 renders to %d bytes; the budget is %d", size, outbound.MaxMessageBytes)
	if size == 0 || size > outbound.MaxMessageBytes {
		t.Errorf("the completion message is %d bytes", size)
	}
}

// --- the pending index and the relay ------------------------------------------------

// Phase 4 fixture: the relay finds Tenant A's pending facts through the
// sparse index, reloads each under Tenant A's scope, and reads no Tenant B
// item doing it. Tenant A and Tenant B complete the same run id, so every
// event id and every key but the tenant is identical: only scope separates
// them.
func TestTenantIsolationTheRelayFindsATenantsPendingFactsThroughTheIndexOnly(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		completedPass(t, store, who.Scope, firstRun, 0, at)
	}
	// The index is cell routing: both tenants' entries share its partition,
	// each naming its own tenant.
	facts := allPending(t, store, at)
	if len(facts) != 2 || facts[0].EventId != facts[1].EventId {
		t.Fatalf("pending = %+v", facts)
	}

	store.StartAccessLog()
	sent := relayFor(t, store, p.A.Tenant, at)
	if len(sent) != 1 || sent[0].Envelope.Scope.TenantId != p.A.Tenant.String() || sent[0].Envelope.EventType != events.DedupRunCompleted {
		t.Fatalf("the relay for tenant A sent %+v", sent)
	}
	partition := "CELL#" + tenanttest.CellPrimary + "#OUTBOX#2026-03-01#000"
	for _, access := range store.Accesses() {
		switch access.Operation {
		case outbound.OperationQuery:
			if access.Index != outbound.IndexPending || access.PartitionKey != partition {
				t.Errorf("the relay queried %+v", access)
			}
		case outbound.OperationGetItem, outbound.OperationUpdate:
			if !strings.HasPrefix(access.PartitionKey, "TENANT#"+tenanttest.TenantARaw+"#") {
				t.Errorf("the relay for tenant A touched base item %+v", access)
			}
		default:
			t.Errorf("the relay made %+v", access)
		}
	}

	// After dispatch Tenant A's fact is no longer pending; Tenant B's is.
	remaining := allPending(t, store, at)
	if len(remaining) != 1 || !remaining[0].Tenant.Equal(p.B.Tenant) {
		t.Fatalf("pending after tenant A's relay = %+v", remaining)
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
	for name, scope := range map[string]sk.DataScope{"platform": p.Platform.Scope, "unset": {}} {
		if _, err := store.LoadPending(ctx, scope, key); !errors.Is(err, outbound.ErrUnscoped) {
			t.Errorf("the %s scope reloaded a tenant outbox row: %v", name, err)
		}
		if err := store.MarkDispatched(ctx, scope, key); !errors.Is(err, outbound.ErrUnscoped) {
			t.Errorf("the %s scope dispatched a tenant outbox row: %v", name, err)
		}
	}
}

// Phase 4 fixture: a dispatch of a row that is no longer pending is a
// conflict, not a second send. A relay that lost the race reloads nothing to
// send, and a row that never carried a message cannot be dispatched at all.
func TestADispatchOfARowNoLongerPendingIsAConflictNotASecondSend(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	completedPass(t, store, p.A.Scope, firstRun, 0, at)

	facts := allPending(t, store, at)
	if len(facts) != 1 {
		t.Fatalf("pending = %+v; the local facts must not pend", facts)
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
	local, err := outbound.NewOutboxKey(domain.AggregateRun, firstRun, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.MarkDispatched(ctx, p.A.Scope, local); !errors.Is(err, outbound.ErrNotPending) {
		t.Errorf("dispatching a local row = %v, want ErrNotPending", err)
	}
	missing, _ := outbound.NewOutboxKey(domain.AggregateRun, firstRun, 9, 0)
	if _, err := store.LoadPending(ctx, p.A.Scope, missing); !application.IsNotFound(err) {
		t.Errorf("reloading a row that does not exist = %v, want not found", err)
	}
	if err := store.MarkDispatched(ctx, p.A.Scope, missing); !application.IsNotFound(err) {
		t.Errorf("dispatching a row that does not exist = %v, want not found", err)
	}
	// The dispatched row is still the record of what was committed.
	rows, err := store.OutboxOf(ctx, p.A.Scope, domain.AggregateRun, firstRun)
	if err != nil || len(rows) != 3 || rows[2].Message == "" || rows[2].Pending() {
		t.Errorf("rows after dispatch = %+v, %v", rows, err)
	}
}

// The index is read a bounded page at a time in due order, and a cursor this
// index did not issue is refused.
func TestThePendingIndexPagesInDueOrderAndRefusesAForeignCursor(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	raws := runRaws[:3]
	for i, raw := range raws {
		completedPass(t, store, p.A.Scope, raw, 0, at.Add(time.Duration(len(raws)-i)*time.Second))
	}
	facts := allPending(t, store, at)
	if len(facts) != len(raws) {
		t.Fatalf("paged %d facts, want %d", len(facts), len(raws))
	}
	for i := 1; i < len(facts); i++ {
		if facts[i].NextAttempt.Before(facts[i-1].NextAttempt) {
			t.Errorf("fact %d is due before fact %d", i, i-1)
		}
	}
	if facts[0].Key.AggregateId() != raws[len(raws)-1] {
		t.Errorf("the first fact due is %s", facts[0].Key.AggregateId())
	}
	bucket, _ := outbound.PendingOutboxBucket(at)
	shards, _ := outbound.PendingOutboxShards()
	for _, cursor := range []string{"not-a-key", "CLUSTER#" + someCluster} {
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
	if _, err := outbound.NewStore(keygrammar.CellId{}); err == nil {
		t.Error("a store with no cell was built")
	}
	if got := store.Cell(); got != testCell(t) {
		t.Errorf("the store commits in %s, want %s", got, testCell(t))
	}
}

// --- the inbox ------------------------------------------------------------------------

// Phase 4 fixture: a redelivered fact is claimed once and its effect applied
// once; identical message ids in Tenant A and Tenant B are independent claims;
// the platform scope and an unset scope claim nothing.
func TestTenantIsolationARedeliveredFactIsClaimedOnceAndAppliedOnce(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	pool := store.Candidates()
	c := candidateRev(t, 1, 1, "One.", at)
	claim := mustClaim(t, "evt_2m9q4x7k3b8vn5htgpr61z")

	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		if err := pool.Offer(ctx, who.Scope, claim, c); err != nil {
			t.Fatalf("%s: the first delivery: %v", who.Name, err)
		}
	}
	before := store.ItemsUnder("")
	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		if err := pool.Offer(ctx, who.Scope, claim, c); !errors.Is(err, application.ErrAlreadyConsumed) {
			t.Fatalf("%s: the redelivery = %v, want ErrAlreadyConsumed", who.Name, err)
		}
	}
	after := store.ItemsUnder("")
	if fmt.Sprint(after) != fmt.Sprint(before) {
		t.Fatalf("a redelivery wrote:\n%v\n%v", before, after)
	}

	// One claim per tenant, each in its own tenant's partition and inventory,
	// and one candidate per tenant.
	var claims []string
	for _, it := range before {
		if it.Kind == "claim" {
			claims = append(claims, it.PK+" | "+it.SK)
		}
	}
	want := []string{
		"TENANT#" + tenanttest.TenantARaw + "#INBOX#DEDUP_PROJECTOR#FACT#evt_2m9q4x7k3b8vn5htgpr61z | META",
		"TENANT#" + tenanttest.TenantBRaw + "#INBOX#DEDUP_PROJECTOR#FACT#evt_2m9q4x7k3b8vn5htgpr61z | META",
	}
	if strings.Join(claims, ";") != strings.Join(want, ";") {
		t.Fatalf("claims = %v, want %v", claims, want)
	}
	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		entries, err := store.Inventory(ctx, who.Scope)
		if err != nil {
			t.Fatal(err)
		}
		found := 0
		for _, e := range entries {
			if strings.Contains(e.PartitionKey, "#INBOX#") {
				found++
				if !strings.HasPrefix(e.PartitionKey, "TENANT#"+who.Tenant.String()+"#") {
					t.Errorf("%s's inventory lists %s", who.Name, e.PartitionKey)
				}
			}
		}
		if found != 1 {
			t.Errorf("%s's inventory lists %d claims, want 1", who.Name, found)
		}
		if revisions, _ := held(t, store, who.Scope, 1); len(revisions) != 1 {
			t.Errorf("%s holds %d candidates of the article, want 1", who.Name, len(revisions))
		}
	}

	// The platform scope and an unset scope claim nothing, and a claim is
	// named, in the grammar of a key.
	for name, scope := range map[string]sk.DataScope{"platform": p.Platform.Scope, "unset": {}} {
		if err := pool.Offer(ctx, scope, mustClaim(t, "evt_other"), c); !errors.Is(err, outbound.ErrUnscoped) {
			t.Errorf("the %s scope claimed a message: %v", name, err)
		}
		if _, err := outbound.InboxPartitionKey(scope, claim); !errors.Is(err, outbound.ErrUnscoped) {
			t.Errorf("the %s scope rendered a claim key: %v", name, err)
		}
	}
	if err := pool.Offer(ctx, p.A.Scope, application.InboxClaim{}, c); !errors.Is(err, outbound.ErrUnscoped) {
		t.Errorf("an offer with no claim = %v", err)
	}
	if _, err := outbound.InboxPartitionKey(p.A.Scope, mustClaim(t, "evt#1")); err == nil {
		t.Error("a message id carrying a separator became a key")
	}
	if got := len(store.ItemsUnder("")); got != len(before) {
		t.Errorf("a refused claim changed the table from %d to %d items", len(before), got)
	}
}

// --- the size budget -------------------------------------------------------------------

// Phase 4 maximum-size fixture (NFR-CAP-001, ADR-0003 clause 7). The largest
// row whose size the domain bounds is a ClusterFormed of one cluster holding
// every candidate a pass may compare (domain.MaxCandidatesPerRun), each at the
// largest revision a uint64 holds. It stays within the 262,144-byte item
// budget measured as JSON, which overstates what DynamoDB counts. The message
// row is logged beside it. A MergeProposed row is not measured: its model name
// and rationale have no domain byte bound, and none is invented here (P-04).
func TestMaximumSizeOutboxRowStaysWithinTheItemBudget(t *testing.T) {
	const itemBudget = 262_144
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	members := make([]domain.Candidate, 0, domain.MaxCandidatesPerRun)
	gen := sk.NewSequentialIdGenerator()
	for i := 0; i < domain.MaxCandidatesPerRun; i++ {
		ref, err := domain.NewArticleRef("art_"+gen.NewId(), math.MaxUint64)
		if err != nil {
			t.Fatal(err)
		}
		c, err := domain.NewCandidate(ref, domain.CanonicalUrl{}, domain.ComputeFingerprint("Corridor opens", "Body."), at)
		if err != nil {
			t.Fatal(err)
		}
		members = append(members, c)
	}
	completedPass(t, store, p.A.Scope, firstRun, domain.MaxCandidatesPerRun, at, members)

	cid, err := domain.ClusterIdFor(runIdOf(t, firstRun), 1)
	if err != nil {
		t.Fatal(err)
	}
	clusterRows, err := store.OutboxOf(ctx, p.A.Scope, domain.AggregateCluster, cid.String())
	if err != nil || len(clusterRows) != 1 || len(clusterRows[0].Event.Members) != domain.MaxCandidatesPerRun {
		t.Fatalf("cluster rows = %d, %v", len(clusterRows), err)
	}
	runRows, err := store.OutboxOf(ctx, p.A.Scope, domain.AggregateRun, firstRun)
	if err != nil || len(runRows) != 3 {
		t.Fatalf("run rows = %d, %v", len(runRows), err)
	}
	for name, row := range map[string]outbound.OutboxRecord{"ClusterFormed": clusterRows[0], "RunCompleted": runRows[2]} {
		encoded, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("maximum %s row: %d JSON bytes; budget %d", name, len(encoded), itemBudget)
		if len(encoded) > itemBudget {
			t.Errorf("the %s row renders to %d JSON bytes, over the %d-byte budget", name, len(encoded), itemBudget)
		}
	}
}
