package outbound

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The platform outbox fixtures of DKP-13. They are internal because no
// platform event is in the integration catalogue, so the only way to prove
// the platform pending index end to end is to stand in a catalogued platform
// fact through the store's translator; everything else runs the shipped path.

const platformFixtureDefinition = "psd_2m9q4x7k3b8vn5htgpr61z"

var platformFences = sk.Epochs{Authority: 7}

func mustInternalCell(t *testing.T) keygrammar.CellId {
	t.Helper()
	cell, err := keygrammar.ParseCellId(tenanttest.CellPrimary)
	if err != nil {
		t.Fatal(err)
	}
	return cell
}

func newInternalReferenceStore(t *testing.T) *ReferenceStore {
	t.Helper()
	refs, err := NewReferenceStore(mustInternalCell(t))
	if err != nil {
		t.Fatal(err)
	}
	return refs
}

// definedSource defines a platform source in the domain, without storing it.
func definedSource(t *testing.T, raw string, now time.Time) (*domain.PlatformSourceDefinition, []domain.Event) {
	t.Helper()
	id, err := domain.ParsePlatformSourceDefinitionId(raw)
	if err != nil {
		t.Fatal(err)
	}
	key, _ := domain.ParseSourceKey("epdk")
	endpoint, _ := domain.ParseEndpoint("https://example.com/register")
	rate, _ := domain.NewRateLimit(time.Minute, 30)
	agent, _ := domain.ParseUserAgent("daily-ev-news/1.0 (+https://example.com/bot)")
	robots, _ := domain.NewRobotsDecision(true, now.Add(-time.Hour))
	c, err := domain.NewCompliance(rate, agent, robots, domain.MethodAPI, false, false, now)
	if err != nil {
		t.Fatal(err)
	}
	d, evts, err := domain.DefinePlatformSource(sk.PlatformScope(), id, key, domain.MethodAPI, endpoint, domain.SourceOfficial, c, now)
	if err != nil {
		t.Fatal(err)
	}
	return d, evts
}

// standInPlatformFact renders every platform event as a platform-scoped
// envelope, as the first catalogued platform fact would. It is not a contract:
// the event type is the domain event name, and nothing outside this test sees
// it.
func standInPlatformFact(scope sk.DataScope, origin Origin, eventId string, e domain.Event) (Publication, bool, error) {
	if !scope.IsPlatform() {
		return ToIntegrationEvent(scope, origin, eventId, e)
	}
	return Publication{
		Envelope: events.Envelope{
			EventId: eventId, EventType: e.EventName(), SchemaVersion: events.SchemaVersion,
			Scope:         events.Scope{Kind: "platform"},
			Authority:     events.Authority{Context: "acquisition", Epoch: origin.AuthorityEpoch},
			Routing:       events.Routing{ProducerCellId: origin.Placement},
			AggregateType: e.AggregateType(), AggregateId: e.AggregateId(), AggregateVersion: e.AggregateVersion(),
			OccurredAt: e.OccurredAt().UTC(), Producer: "acquisition",
			IdempotencyKey: e.AggregateId() + "#" + e.EventName(), DataClassification: "internal",
		},
		Payload: map[string]string{"definitionId": e.AggregateId()},
	}, true, nil
}

// The shipped path: a definition's transition and one row per event commit in
// one platform-scope transaction, in the definition's own partition, with no
// tenant and no inventory attribute, and, since no platform fact is
// catalogued, nothing pends. A duplicate commit of one version is refused, and
// no tenant scope writes, reads or lists anything here.
func TestTenantIsolationPlatformOutboxRowsAreColocatedAndCarryNoTenant(t *testing.T) {
	p := tenanttest.Paired(t)
	refs := newInternalReferenceStore(t)
	ctx := context.Background()
	d, defined := definedSource(t, platformFixtureDefinition, p.Now)
	if err := refs.CreateDefinition(ctx, sk.PlatformScope(), platformFences, d, defined); err != nil {
		t.Fatal(err)
	}
	if err := refs.CreateDefinition(ctx, sk.PlatformScope(), platformFences, d, defined); !errors.Is(err, application.ErrAlreadyExists) {
		t.Fatalf("a second create = %v, want ErrAlreadyExists", err)
	}
	expected := d.Version()
	enabled, err := d.Enable(expected, p.Now)
	if err != nil {
		t.Fatal(err)
	}
	if err := refs.SaveDefinition(ctx, sk.PlatformScope(), platformFences, d, expected, enabled); err != nil {
		t.Fatal(err)
	}
	before := refs.Rows()
	if err := refs.SaveDefinition(ctx, sk.PlatformScope(), platformFences, d, expected, enabled); !errors.Is(err, application.ErrVersionConflict) {
		t.Fatalf("a second commit of version 2 = %v, want ErrVersionConflict", err)
	}
	if err := refs.SaveDefinition(ctx, sk.PlatformScope(), platformFences, d, d.Version(), enabled); !errors.Is(err, ErrIncompleteChange) {
		t.Fatalf("an event of an earlier version = %v, want ErrIncompleteChange", err)
	}
	if after := refs.Rows(); strings.Join(after, ";") != strings.Join(before, ";") {
		t.Fatalf("a refused commit changed the rows:\n%v\n%v", before, after)
	}
	pk := "PLATFORM#SOURCE#" + platformFixtureDefinition
	want := []string{pk + " | META", pk + " | OUTBOX#V#00000000000000000001#000", pk + " | OUTBOX#V#00000000000000000002#000"}
	if strings.Join(before, ";") != strings.Join(want, ";") {
		t.Fatalf("reference rows = %v, want %v", before, want)
	}
	rows, err := refs.DefinitionOutbox(ctx, sk.PlatformScope(), d.Id())
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
	for _, row := range rows {
		encoded, _ := json.Marshal(row)
		if row.Pending() || row.Message != "" || strings.Contains(string(encoded), "TENANT#") ||
			strings.Contains(string(encoded), "tenantId") || strings.Contains(string(encoded), "INVPK") {
			t.Errorf("a platform row pends, names a tenant or carries an inventory attribute: %s", encoded)
		}
	}
	if rows[1].Event.Enabled == nil || !*rows[1].Event.Enabled || rows[1].EventName != domain.EventPlatformSourceEnabled {
		t.Errorf("the enable row did not record its event: %+v", rows[1].Event)
	}
	if len(refs.PendingIndexRows()) != 0 {
		t.Fatalf("an uncatalogued platform event pends: %v", refs.PendingIndexRows())
	}

	// No tenant scope writes, reads or lists the platform outbox.
	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		other, evts := definedSource(t, "psd_3m9q4x7k3b8vn5htgpr61z", p.Now)
		if err := refs.CreateDefinition(ctx, who.Scope, platformFences, other, evts); err == nil {
			t.Errorf("%s created a platform definition", who.Name)
		}
		if _, err := refs.DefinitionOutbox(ctx, who.Scope, d.Id()); !errors.Is(err, keygrammar.ErrScopeWrong) {
			t.Errorf("%s read the platform outbox: %v", who.Name, err)
		}
		bucket, _ := PendingOutboxBucket(p.Now)
		shards, _ := PendingOutboxShards()
		if _, err := refs.PendingPlatformOutbox(ctx, who.Scope, PendingPageRequest{Bucket: bucket, Shard: shards[0]}); !errors.Is(err, keygrammar.ErrScopeWrong) {
			t.Errorf("%s read the platform pending index: %v", who.Name, err)
		}
	}
	if err := refs.CreateDefinition(ctx, sk.DataScope{}, platformFences, d, defined); err == nil {
		t.Error("an unset scope created a platform definition")
	}
	if strings.Join(refs.Rows(), ";") != strings.Join(want, ";") {
		t.Fatalf("a refused tenant write changed the reference rows: %v", refs.Rows())
	}
}

// With a catalogued platform fact stood in, a platform row pends in
// PLATFORM#OUTBOX#<day>#<shard> and nowhere else, the platform relay finds it
// under the platform scope only, reloads the message the commit rendered, and
// a second dispatch is a conflict, not a second send. The tenant cell index
// never sees it.
func TestTenantIsolationThePlatformPendingIndexHoldsPlatformFactsOnly(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	refs := newInternalReferenceStore(t)
	refs.translate = standInPlatformFact
	tenantStore, err := NewStore(mustInternalCell(t))
	if err != nil {
		t.Fatal(err)
	}
	d, defined := definedSource(t, platformFixtureDefinition, p.Now)
	if err := refs.CreateDefinition(ctx, sk.PlatformScope(), platformFences, d, defined); err != nil {
		t.Fatal(err)
	}
	index := refs.PendingIndexRows()
	due, err := keygrammar.KeyTime(p.Now)
	if err != nil {
		t.Fatal(err)
	}
	if len(index) != 1 || !strings.HasPrefix(index[0], "PLATFORM#OUTBOX#2026-09-12#000 | "+due+"#evt_") {
		t.Fatalf("platform pending index = %v", index)
	}
	if strings.Contains(index[0], "TENANT#") || strings.Contains(index[0], "CELL#") {
		t.Fatalf("a platform pending entry names a tenant or a cell: %s", index[0])
	}
	if rows := tenantStore.PendingIndexRows(); len(rows) != 0 {
		t.Fatalf("the tenant cell index holds %v", rows)
	}

	bucket, _ := PendingOutboxBucket(p.Now)
	shards, _ := PendingOutboxShards()
	page, err := refs.PendingPlatformOutbox(ctx, sk.PlatformScope(), PendingPageRequest{Bucket: bucket, Shard: shards[0]})
	if err != nil || len(page.Facts) != 1 {
		t.Fatalf("platform page = %+v, %v", page, err)
	}
	fact := page.Facts[0]
	if !fact.Scope().IsPlatform() || !fact.Key.IsPlatform() || fact.Key.AggregateId() != platformFixtureDefinition {
		t.Fatalf("platform fact = %+v", fact)
	}
	if want, _ := EventIdFor(fact.Key); fact.EventId != want {
		t.Fatalf("platform event id %s, want the derived %s", fact.EventId, want)
	}
	msg, err := refs.LoadPending(ctx, fact.Scope(), fact.Key)
	if err != nil {
		t.Fatal(err)
	}
	if msg.Envelope.Scope.Kind != "platform" || msg.Envelope.Scope.TenantId != "" ||
		msg.Envelope.Authority.Epoch != platformFences.Authority || msg.Envelope.Routing.ProducerCellId != tenanttest.CellPrimary {
		t.Fatalf("the platform message was not rendered from the commit: %+v", msg.Envelope)
	}
	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		if _, err := refs.LoadPending(ctx, who.Scope, fact.Key); err == nil {
			t.Errorf("%s reloaded a platform outbox row", who.Name)
		}
		if err := refs.MarkDispatched(ctx, who.Scope, fact.Key); err == nil {
			t.Errorf("%s dispatched a platform outbox row", who.Name)
		}
		if _, err := tenantStore.LoadPending(ctx, who.Scope, fact.Key); err == nil {
			t.Errorf("the tenant table answered %s for a platform row", who.Name)
		}
	}
	if _, err := refs.LoadPending(ctx, sk.DataScope{}, fact.Key); !errors.Is(err, ErrUnscoped) {
		t.Errorf("an unscoped reload = %v, want ErrUnscoped", err)
	}
	if err := refs.MarkDispatched(ctx, sk.PlatformScope(), fact.Key); err != nil {
		t.Fatal(err)
	}
	if err := refs.MarkDispatched(ctx, sk.PlatformScope(), fact.Key); !errors.Is(err, ErrNotPending) {
		t.Fatalf("a second dispatch = %v, want ErrNotPending", err)
	}
	if _, err := refs.LoadPending(ctx, sk.PlatformScope(), fact.Key); !errors.Is(err, ErrNotPending) {
		t.Fatalf("a reload after dispatch = %v, want ErrNotPending", err)
	}
	if len(refs.PendingIndexRows()) != 0 {
		t.Fatalf("a dispatched platform row is still indexed: %v", refs.PendingIndexRows())
	}
	if _, err := refs.PendingPlatformOutbox(ctx, sk.PlatformScope(), PendingPageRequest{Bucket: bucket, Shard: shards[0], After: "not-a-key"}); !errors.Is(err, application.ErrInvalidCommand) {
		t.Errorf("a foreign cursor = %v, want ErrInvalidCommand", err)
	}
}

// A translator that hands a platform row a tenant-scoped message is refused
// at commit, and so is a tenant row handed a platform one: a row never
// carries a message of another kind of scope than its own.
func TestAMessageOfAnotherScopeKindIsRefusedAtCommit(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	refs := newInternalReferenceStore(t)
	refs.translate = func(scope sk.DataScope, origin Origin, eventId string, e domain.Event) (Publication, bool, error) {
		pub, ok, err := standInPlatformFact(scope, origin, eventId, e)
		pub.Envelope.Scope = events.Scope{Kind: "tenant", TenantId: tenanttest.TenantARaw}
		return pub, ok, err
	}
	d, defined := definedSource(t, platformFixtureDefinition, p.Now)
	if err := refs.CreateDefinition(ctx, sk.PlatformScope(), platformFences, d, defined); err == nil {
		t.Fatal("a platform row was committed with a tenant message")
	}
	if len(refs.Rows()) != 0 {
		t.Fatalf("a refused platform commit wrote %v", refs.Rows())
	}
	if _, _, err := renderMessage(Publication{Envelope: events.Envelope{Scope: events.Scope{Kind: "platform"}}}, "tenant", p.Now); err == nil {
		t.Error("a tenant row accepted a platform message")
	}
}

// maxItemBytes is ADR-0003 clause 7's 256 KiB item budget (NFR-CAP-001).
const maxItemBytes = 262_144

var internalFences = sk.Epochs{Lifecycle: 2, Authority: 5}

// startedInternalRun registers and enables a policy and starts a run through
// the use cases, and returns the store and the stored run.
func startedInternalRun(t *testing.T, p tenanttest.Pair) (*Store, *domain.AcquisitionRun) {
	t.Helper()
	ctx := context.Background()
	store, err := NewStore(mustInternalCell(t))
	if err != nil {
		t.Fatal(err)
	}
	refs := newInternalReferenceStore(t)
	svc, err := application.NewService(store.Policies(), refs.Definitions(), store.Runs(), p.Clock, p.Ids)
	if err != nil {
		t.Fatal(err)
	}
	policy, err := svc.RegisterPrivateSource(ctx, p.A.Context, application.RegisterPrivateSourceCommand{
		SourcePolicyId: "src_2m9q4x7k3b8vn5htgpr61z", Key: "zes", Method: "feed",
		Endpoint: "https://example.com/feed", SourceType: "official",
		Compliance: application.ComplianceInput{
			FetchIntervalSeconds: 60, RequestsPerHour: 30, UserAgent: "daily-ev-news/1.0 (+https://example.com/bot)",
			RobotsAllowed: true, RobotsCheckedAt: p.Now.Add(-time.Hour),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Enable(ctx, p.A.Context, application.PolicyStateCommand{SourcePolicyId: policy.SourcePolicyId, ExpectedVersion: policy.Version}); err != nil {
		t.Fatal(err)
	}
	started, err := svc.StartRun(ctx, p.A.Context, application.StartRunCommand{
		SourcePolicyId: policy.SourcePolicyId, RunId: "run_2m9q4x7k3b8vn5htgpr61z", BatchLimit: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := domain.ParseRunId(started.RunId)
	run, err := store.LoadRun(ctx, p.A.Scope, id)
	if err != nil {
		t.Fatal(err)
	}
	return store, run
}

func acceptInternalItem(t *testing.T, run *domain.AcquisitionRun, sourceItemId string, now time.Time) []domain.Event {
	t.Helper()
	id, _ := domain.ParseRawItemId("raw_2m9q4x7k3b8vn5htgpr61z")
	evts, err := run.AcceptItem(id, sourceItemId, sk.ContentHashOf([]byte(sourceItemId)), "raw-source-item", now, run.Version(), now)
	if err != nil {
		t.Fatal(err)
	}
	return evts
}

// The attribute_not_exists condition on an outbox row is what refuses a
// second commit of one aggregate version, independently of META: here the
// row a SaveRun would write already exists while META still says the version
// is free, as it would after a writer that committed the row and then lost its
// META update to a restore. The save is refused and nothing moves.
func TestAnExistingOutboxRowRefusesTheCommitThatWouldRewriteIt(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	store, run := startedInternalRun(t, p)
	expected := run.Version()
	accepted := acceptInternalItem(t, run, "item-1", p.Now)
	ref, err := runRef(p.A.Scope, run)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := toOutboxRecords(p.A.Scope, store.cell, internalFences, ref, expected, accepted)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %v, %v", rows, err)
	}
	store.mu.Lock()
	store.put(outboxItem(rows[0]))
	store.mu.Unlock()
	before := store.Rows()

	if err := store.SaveRun(ctx, p.A.Scope, internalFences, run, expected, accepted); !errors.Is(err, application.ErrVersionConflict) {
		t.Fatalf("a commit over an existing outbox row = %v, want ErrVersionConflict", err)
	}
	if after := store.Rows(); strings.Join(after, ";") != strings.Join(before, ";") {
		t.Errorf("a refused commit changed the rows")
	}
	stored, err := store.LoadRun(ctx, p.A.Scope, run.Id())
	if err != nil || stored.Version() != expected || stored.ItemCount() != 0 {
		t.Errorf("a refused commit moved META or wrote a receipt: %v, %v", stored, err)
	}
}

// Phase 4 maximum-size fixture (NFR-CAP-001, ADR-0003 clause 7). The domain
// bounds no byte length of a source item id, an object class or a terminal
// reason, and this slice does not invent one (P-04). What bounds them in a row
// is the 64 KiB event contract budget: each reaches its row only through a
// fact that crosses, so the largest admissible row is the raw item fact whose
// source item id fills its message. That row, message and rendered event
// together, stays within the 262,144-byte item budget, and one byte more is
// refused at commit.
func TestMaximumSizeOutboxRowStaysWithinTheItemBudget(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	fits := func(n int) bool {
		t.Helper()
		store, run := startedInternalRun(t, p)
		expected := run.Version()
		accepted := acceptInternalItem(t, run, strings.Repeat("s", n), p.Now)
		ref, err := runRef(p.A.Scope, run)
		if err != nil {
			t.Fatal(err)
		}
		_, err = toOutboxRecords(p.A.Scope, store.cell, internalFences, ref, expected, accepted)
		if err != nil && !errors.Is(err, ErrOverBudget) {
			t.Fatalf("a source item id of %d bytes: %v", n, err)
		}
		return err == nil
	}
	lo, hi := 1, MaxMessageBytes
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if fits(mid) {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	largest := lo

	store, run := startedInternalRun(t, p)
	expected := run.Version()
	accepted := acceptInternalItem(t, run, strings.Repeat("s", largest), p.Now)
	if err := store.SaveRun(ctx, p.A.Scope, internalFences, run, expected, accepted); err != nil {
		t.Fatalf("a commit at the largest admissible fact: %v", err)
	}
	rows, err := store.RunOutbox(ctx, p.A.Scope, run.Id())
	if err != nil || len(rows) != 3 {
		t.Fatalf("rows = %d, %v", len(rows), err)
	}
	row := rows[2]
	encoded, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("largest source item id %d bytes: message %d bytes, row %d JSON bytes; budget %d",
		largest, len(row.Message), len(encoded), maxItemBytes)
	if len(row.Message) > MaxMessageBytes || len(row.Message) < MaxMessageBytes-64 {
		t.Errorf("the fixture is not at the message budget: %d bytes", len(row.Message))
	}
	if len(encoded) > maxItemBytes {
		t.Errorf("the row renders to %d JSON bytes, over the %d-byte item budget", len(encoded), maxItemBytes)
	}
	if fits(largest + 1) {
		t.Errorf("a source item id one byte past the largest admissible fact was admitted")
	}
}
