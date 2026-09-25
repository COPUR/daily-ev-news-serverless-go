package outbound_test

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

// sharedRun is used by both tenants on purpose, with tenanttest's shared
// idempotency key: if the store tells the two apart it is because it carried
// the scope.
const sharedRun = "run_7h3k9m2q4x8vn5btgpr61z"

func mustRunId(t *testing.T, raw string) domain.RunId {
	t.Helper()
	id, err := domain.ParseRunId(raw)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func mustKey(t *testing.T, raw string) domain.IdempotencyKey {
	t.Helper()
	key, err := domain.ParseIdempotencyKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// baseKeys renders the base keys of the two items a run's creation writes.
func baseKeys(t *testing.T, scope sk.DataScope, id domain.RunId, key domain.IdempotencyKey) []outbound.InventoryItem {
	t.Helper()
	runPK, err := outbound.RunPartitionKey(scope, id)
	if err != nil {
		t.Fatal(err)
	}
	claimPK, err := outbound.IdempotencyPartitionKey(scope, key)
	if err != nil {
		t.Fatal(err)
	}
	meta := keygrammar.Meta().String()
	return []outbound.InventoryItem{
		{PK: runPK.String(), SK: meta},
		{PK: claimPK.String(), SK: meta},
	}
}

// outboxKeys renders the base keys of a run's outbox rows, one per version
// named, each the single event of its version.
func outboxKeys(t *testing.T, scope sk.DataScope, id domain.RunId, versions ...uint64) []outbound.InventoryItem {
	t.Helper()
	runPK, err := outbound.RunPartitionKey(scope, id)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]outbound.InventoryItem, 0, len(versions))
	for _, v := range versions {
		sortKey, err := outbound.OutboxSortKey(v, 0)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, outbound.InventoryItem{PK: runPK.String(), SK: sortKey.String()})
	}
	return out
}

func sameItems(got, want []outbound.InventoryItem) bool {
	render := func(items []outbound.InventoryItem) string {
		out := make([]string, 0, len(items))
		for _, i := range items {
			out = append(out, i.PK+"|"+i.SK)
		}
		sort.Strings(out)
		return strings.Join(out, ",")
	}
	return render(got) == render(want)
}

// TestTenantIsolationInventoryEnumeratesOneTenant is ADR-0003 clause 9's
// fixture: enumerating Tenant A's inventory returns every item Tenant A owns
// and no item of Tenant B, whose run ids and idempotency keys are identical,
// and the platform scope has no inventory here at all.
func TestTenantIsolationInventoryEnumeratesOneTenant(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	svc := service(t, store)
	ctx := context.Background()

	want := map[string][]outbound.InventoryItem{}
	for _, fixture := range []tenanttest.Fixture{p.A, p.B} {
		named, err := svc.StartRun(ctx, fixture.Context, application.StartRunCommand{
			IdempotencyKey: tenanttest.SharedIdempotencyKey,
			RunId:          sharedRun,
		})
		if err != nil {
			t.Fatalf("%s: %v", fixture.Name, err)
		}
		minted, err := svc.StartRun(ctx, fixture.Context, application.StartRunCommand{
			IdempotencyKey: "nightly-2026-09-12",
		})
		if err != nil {
			t.Fatalf("%s: %v", fixture.Name, err)
		}
		// A run that has moved has written outbox rows and saved its META
		// again; neither may add a foreign or a duplicate inventory entry.
		if _, err := svc.BeginStage(ctx, fixture.Context, application.RunCommand{
			RunId:           named.RunId,
			ExpectedVersion: named.Version,
		}); err != nil {
			t.Fatal(err)
		}
		// Outbox rows are tenant-owned base items too (DKP-11): the named run
		// has the rows of versions 1 and 2, the minted run the row of version 1.
		items := baseKeys(t, fixture.Scope, mustRunId(t, named.RunId), mustKey(t, named.IdempotencyKey))
		items = append(items, outboxKeys(t, fixture.Scope, mustRunId(t, named.RunId), 1, 2)...)
		items = append(items, baseKeys(t, fixture.Scope, mustRunId(t, minted.RunId), mustKey(t, minted.IdempotencyKey))...)
		items = append(items, outboxKeys(t, fixture.Scope, mustRunId(t, minted.RunId), 1)...)
		want[fixture.Name] = items
	}

	for _, fixture := range []tenanttest.Fixture{p.A, p.B} {
		got, err := store.Inventory(fixture.Scope)
		if err != nil {
			t.Fatalf("%s inventory: %v", fixture.Name, err)
		}
		if !sameItems(got, want[fixture.Name]) {
			t.Errorf("%s inventory is %v, want %v", fixture.Name, got, want[fixture.Name])
		}
		prefix := "TENANT#" + fixture.Tenant.String() + "#"
		for _, entry := range got {
			if !strings.HasPrefix(entry.PK, prefix) {
				t.Errorf("%s inventory lists %s, which is not its own", fixture.Name, entry.PK)
			}
		}
	}

	scopes := map[string]sk.DataScope{}
	scopes["platform"] = p.Platform.Scope
	scopes["unset"] = sk.DataScope{}
	for name, scope := range scopes {
		if got, err := store.Inventory(scope); err == nil || len(got) != 0 {
			t.Errorf("the %s scope enumerated %d workflow items: %v", name, len(got), err)
		}
	}
	if _, err := store.Inventory(p.Platform.Scope); !errors.Is(err, keygrammar.ErrScopeWrong) {
		t.Errorf("the platform scope was not refused as the wrong scope: %v", err)
	}
}

// TestTenantIsolationIdenticalIdsAndKeysAreIndependent: the same run id and
// the same idempotency key in Tenant A and Tenant B are two runs and two
// claims, and one tenant's replay, or refused reuse, of the key says nothing
// about the other's.
func TestTenantIsolationIdenticalIdsAndKeysAreIndependent(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	svc := service(t, store)
	ctx := context.Background()
	sameBody := application.StartRunCommand{
		IdempotencyKey: tenanttest.SharedIdempotencyKey,
		RunId:          sharedRun,
	}
	// Another run id under the same key is another intent (#58's rule).
	otherBody := application.StartRunCommand{
		IdempotencyKey: tenanttest.SharedIdempotencyKey,
		RunId:          firstRun,
	}

	for _, fixture := range []tenanttest.Fixture{p.A, p.B} {
		first, err := svc.StartRun(ctx, fixture.Context, sameBody)
		if err != nil || first.Reused || first.RunId != sharedRun {
			t.Fatalf("%s could not start the shared run id under the shared key: %+v, %v", fixture.Name, first, err)
		}
	}
	for _, fixture := range []tenanttest.Fixture{p.A, p.B} {
		// Same key, same body: the same run, reported as a replay.
		again, err := svc.StartRun(ctx, fixture.Context, sameBody)
		if err != nil || !again.Reused || again.RunId != sharedRun {
			t.Errorf("%s: the same key and body did not return the same run: %+v, %v", fixture.Name, again, err)
		}
		// Same key, another run id: refused, and no second run is started.
		if _, err := svc.StartRun(ctx, fixture.Context, otherBody); !errors.Is(err, application.ErrIdempotencyMismatch) {
			t.Errorf("%s: a key reused for a different request was not refused: %v", fixture.Name, err)
		}
		page, err := svc.ListRuns(ctx, fixture.Context, "", application.PageRequest{})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Items) != 1 {
			t.Errorf("%s holds %d runs, want 1", fixture.Name, len(page.Items))
		}
		run, err := store.Load(ctx, fixture.Scope, mustRunId(t, sharedRun))
		if err != nil || !run.Scope().Equal(fixture.Scope) {
			t.Errorf("%s shared run id loaded as %v, %v", fixture.Name, run, err)
		}
	}

	// A claim Tenant A makes on a new key is not visible under Tenant B, and
	// Tenant B may make its own claim on it with a different body.
	if _, err := svc.StartRun(ctx, p.A.Context, application.StartRunCommand{IdempotencyKey: "fresh-key"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadByKey(ctx, p.B.Scope, mustKey(t, "fresh-key")); !application.IsNotFound(err) {
		t.Errorf("Tenant A claim on a key is visible to Tenant B: %v", err)
	}
	bFresh := application.StartRunCommand{
		IdempotencyKey: "fresh-key",
		RunId:          "run_9c4d6f8g2h3j5k7m1n2p4q",
	}
	if res, err := svc.StartRun(ctx, p.B.Context, bFresh); err != nil || res.Reused {
		t.Errorf("Tenant B new key was judged against Tenant A claim: %+v, %v", res, err)
	}
}

// Every key builder, and every store method, refuses the platform scope and a
// scope nobody set: a pipeline run is tenant-owned.
func TestEveryBuilderRefusesThePlatformAndTheUnsetScope(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	store := newStore(t)
	id, key := mustRunId(t, sharedRun), mustKey(t, tenanttest.SharedIdempotencyKey)
	bucket, err := keygrammar.BucketSchemeV1.Bucket(0)
	if err != nil {
		t.Fatal(err)
	}
	run, events, err := domain.AcceptRun(p.A.Scope, id, key, at)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := domain.StartRunFingerprint(domain.RunId{})
	outboxKey, err := outbound.NewOutboxKey(id, 1, 0)
	if err != nil {
		t.Fatal(err)
	}

	scopes := map[string]sk.DataScope{}
	scopes["platform"] = p.Platform.Scope
	scopes["unset"] = sk.DataScope{}
	for name, scope := range scopes {
		calls := map[string]func() error{}
		calls["RunPartitionKey"] = func() error {
			_, err := outbound.RunPartitionKey(scope, id)
			return err
		}
		calls["IdempotencyPartitionKey"] = func() error {
			_, err := outbound.IdempotencyPartitionKey(scope, key)
			return err
		}
		calls["RunsIndexPartitionKey"] = func() error {
			_, err := outbound.RunsIndexPartitionKey(scope, bucket)
			return err
		}
		calls["Load"] = func() error {
			_, err := store.Load(ctx, scope, id)
			return err
		}
		calls["LoadByKey"] = func() error {
			_, err := store.LoadByKey(ctx, scope, key)
			return err
		}
		calls["Create"] = func() error {
			return store.Create(ctx, scope, testFences, run, fingerprint, events)
		}
		calls["Save"] = func() error {
			return store.Save(ctx, scope, testFences, run, 1, nil)
		}
		calls["List"] = func() error {
			_, err := store.List(ctx, scope, application.PageRequest{Limit: 10})
			return err
		}
		calls["Inventory"] = func() error {
			_, err := store.Inventory(scope)
			return err
		}
		calls["LoadPending"] = func() error {
			_, err := store.LoadPending(ctx, scope, outboxKey)
			return err
		}
		calls["MarkDispatched"] = func() error {
			return store.MarkDispatched(ctx, scope, outboxKey)
		}
		calls["OutboxOf"] = func() error {
			_, err := store.OutboxOf(ctx, scope, id)
			return err
		}
		calls["ToOutboxRecords"] = func() error {
			_, err := outbound.ToOutboxRecords(scope, store.Cell(), testFences, run, 0, events)
			return err
		}
		for call, do := range calls {
			if err := do(); !errors.Is(err, outbound.ErrUnscoped) {
				t.Errorf("%s under the %s scope: %v", call, name, err)
			}
		}
	}
	if _, err := outbound.RunPartitionKey(p.Platform.Scope, id); !errors.Is(err, keygrammar.ErrScopeWrong) {
		t.Errorf("the keygrammar cause is not reachable: %v", err)
	}
	if _, err := outbound.RunPartitionKey(p.A.Scope, domain.RunId{}); !errors.Is(err, outbound.ErrUnscoped) {
		t.Errorf("a run partition was built with no run id: %v", err)
	}
	if _, err := outbound.IdempotencyPartitionKey(p.A.Scope, domain.IdempotencyKey{}); !errors.Is(err, outbound.ErrUnscoped) {
		t.Errorf("an idempotency partition was built with no key: %v", err)
	}
	if _, err := outbound.RunsIndexSortKey(at, domain.RunId{}); !errors.Is(err, outbound.ErrUnscoped) {
		t.Errorf("a runs index sort key was built with no run id: %v", err)
	}
	if _, err := outbound.RunsIndexSortKey(time.Time{}, id); !errors.Is(err, keygrammar.ErrTimeInvalid) {
		t.Errorf("a runs index sort key was built with no start time: %v", err)
	}
	if err := store.Create(ctx, p.A.Scope, testFences, run, domain.RequestFingerprint{}, events); !errors.Is(err, outbound.ErrUnscoped) {
		t.Errorf("a run was created with no request fingerprint: %v", err)
	}
}

// The shapes, for Tenant A, as ADR-0003 clause 2 and Pool section 6 name them.
func TestTheKeysAreTheClauseTwoGrammar(t *testing.T) {
	p := tenanttest.Paired(t)
	tenant := "TENANT#" + p.A.Tenant.String()
	runPK, err := outbound.RunPartitionKey(p.A.Scope, mustRunId(t, sharedRun))
	if err != nil {
		t.Fatal(err)
	}
	if want := tenant + "#PIPELINE_RUN#" + sharedRun; runPK.String() != want {
		t.Errorf("run partition %s, want %s", runPK, want)
	}
	claimPK, err := outbound.IdempotencyPartitionKey(p.A.Scope, mustKey(t, "a#b"))
	if err != nil {
		t.Fatal(err)
	}
	if want := tenant + "#IDEMPOTENCY#START_RUN#YSNi"; claimPK.String() != want {
		t.Errorf("idempotency partition %s, want %s", claimPK, want)
	}
	bucket, err := keygrammar.BucketSchemeV1.Bucket(0)
	if err != nil {
		t.Fatal(err)
	}
	runsPK, err := outbound.RunsIndexPartitionKey(p.A.Scope, bucket)
	if err != nil {
		t.Fatal(err)
	}
	if want := tenant + "#RUNS#000"; runsPK.String() != want {
		t.Errorf("runs index partition %s, want %s", runsPK, want)
	}
	half := time.Date(2026, 9, 12, 8, 0, 0, 500_000_000, time.UTC)
	runsSK, err := outbound.RunsIndexSortKey(half, mustRunId(t, sharedRun))
	if err != nil {
		t.Fatal(err)
	}
	if want := "STARTED#2026-09-12T08:00:00.500000000Z#RUN#" + sharedRun; runsSK.String() != want {
		t.Errorf("runs index sort key %s, want %s", runsSK, want)
	}
}

// A key may carry the separator, which no key segment may. It is encoded, so
// it can neither add a segment nor collide with the keys it would otherwise
// spell.
func TestAKeyCarryingTheSeparatorIsItsOwnClaim(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	svc := service(t, store)
	ctx := context.Background()
	runs := map[string]string{}
	for _, raw := range []string{"a#b", "a", "b", "a#b#c", "ab"} {
		res, err := svc.StartRun(ctx, p.A.Context, application.StartRunCommand{IdempotencyKey: raw})
		if err != nil || res.Reused {
			t.Fatalf("%q: %+v, %v", raw, res, err)
		}
		runs[raw] = res.RunId
		pk, err := outbound.IdempotencyPartitionKey(p.A.Scope, mustKey(t, raw))
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(pk.String(), "#"); n != 4 {
			t.Errorf("%q renders a claim key with %d separators, want 4: %s", raw, n, pk)
		}
	}
	again, err := svc.StartRun(ctx, p.A.Context, application.StartRunCommand{IdempotencyKey: "a#b"})
	if err != nil || !again.Reused || again.RunId != runs["a#b"] {
		t.Errorf("a key carrying the separator did not replay its own run: %+v, %v", again, err)
	}
}

// The listing is ordered by start time, rendered at fixed width, across a
// page boundary with ...:00Z and ...:00.5Z on either side: every run is
// returned once and in the order it started, whatever its id says.
func TestTheRunsListingIsOrderedByStartTimeAcrossAPage(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	clock := sk.NewFixedClock(time.Date(2026, 9, 12, 8, 0, 0, 0, time.UTC))
	svc, err := application.NewService(store, clock, sk.NewSequentialIdGenerator())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	// Ids that sort against their start order, so an id-ordered listing fails.
	started := []string{
		"run_zzzzzzzzzzzzzzzzzzzzzz",
		"run_mmmmmmmmmmmmmmmmmmmmmm",
		"run_aaaaaaaaaaaaaaaaaaaaaa",
	}
	for i, id := range started {
		cmd := application.StartRunCommand{IdempotencyKey: "k-" + id, RunId: id}
		if _, err := svc.StartRun(ctx, p.A.Context, cmd); err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
		clock.Advance(500 * time.Millisecond)
	}
	// Tenant B's identical runs never enter Tenant A's pages.
	for _, id := range started {
		cmd := application.StartRunCommand{IdempotencyKey: "k-" + id, RunId: id}
		if _, err := svc.StartRun(ctx, p.B.Context, cmd); err != nil {
			t.Fatal(err)
		}
	}

	var seen []string
	cursor := ""
	for pages := 0; pages < 5; pages++ {
		page, err := svc.ListRuns(ctx, p.A.Context, "", application.PageRequest{Limit: 2, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Items {
			seen = append(seen, item.RunId)
		}
		if page.NextCursor == "" {
			break
		}
		if !strings.HasPrefix(page.NextCursor, "STARTED#2026-09-12T08:00:00.500000000Z#RUN#") {
			t.Errorf("the first page ends at %q", page.NextCursor)
		}
		cursor = page.NextCursor
	}
	if strings.Join(seen, ",") != strings.Join(started, ",") {
		t.Errorf("the listing returned %v, want %v in start order", seen, started)
	}
}
