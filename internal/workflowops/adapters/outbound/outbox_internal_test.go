package outbound

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

// internalFences are the fences the commits in these tests are admitted under.
var internalFences = sk.Epochs{Lifecycle: 2, Authority: 5}

func testCell(t *testing.T) keygrammar.CellId {
	t.Helper()
	cell, err := keygrammar.ParseCellId(tenanttest.CellPrimary)
	if err != nil {
		t.Fatal(err)
	}
	return cell
}

func goldenIdentity(t *testing.T) (domain.RunId, domain.IdempotencyKey) {
	t.Helper()
	id, err := domain.ParseRunId(goldenRunId)
	if err != nil {
		t.Fatal(err)
	}
	key, err := domain.ParseIdempotencyKey(goldenKey)
	if err != nil {
		t.Fatal(err)
	}
	return id, key
}

// The attribute_not_exists condition on an outbox row is what refuses a
// second commit of one aggregate version, independently of META: here the
// row a Save would write already exists while META still says the version is
// free, as it would after a writer that committed the row and then lost its
// META update to a restore. The Save is refused and nothing moves.
func TestAnExistingOutboxRowRefusesTheCommitThatWouldRewriteIt(t *testing.T) {
	p := tenanttest.Paired(t)
	store, err := NewStore(testCell(t))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	at := time.Date(2026, 9, 12, 8, 0, 0, 0, time.UTC)
	id, key := goldenIdentity(t)
	run, evts, err := domain.AcceptRun(p.A.Scope, id, key, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, p.A.Scope, internalFences, run, domain.StartRunFingerprint(domain.RunId{}), evts); err != nil {
		t.Fatal(err)
	}
	expected := run.Version()
	next, err := run.Begin(at.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := ToOutboxRecords(p.A.Scope, store.cell, internalFences, run, expected, next)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %v, %v", rows, err)
	}
	store.mu.Lock()
	store.items[itemKey(rows[0].PK, rows[0].SK)] = outboxItem(rows[0])
	store.mu.Unlock()
	before := store.Rows()

	if err := store.Save(ctx, p.A.Scope, internalFences, run, expected, next); !errors.Is(err, application.ErrVersionConflict) {
		t.Fatalf("a commit over an existing outbox row = %v, want ErrVersionConflict", err)
	}
	if after := store.Rows(); strings.Join(after, ";") != strings.Join(before, ";") {
		t.Errorf("a refused commit changed the rows")
	}
	stored, err := store.Load(ctx, p.A.Scope, id)
	if err != nil || stored.Version() != expected {
		t.Errorf("a refused commit moved META: %v, %v", stored, err)
	}
}

// The outbox row of every event type, and the pending index entry a crossing
// row projects, pinned. Regenerate with -update (record_test.go); a change
// here without an outboxSchemaVersion change is a defect.
func TestGoldenOutboxRecords(t *testing.T) {
	p := tenanttest.Paired(t)
	at := time.Date(2026, 9, 12, 8, 0, 0, 0, time.UTC)
	id, key := goldenIdentity(t)
	run, all, err := domain.AcceptRun(p.A.Scope, id, key, at)
	if err != nil {
		t.Fatal(err)
	}
	step := func(evts []domain.Event, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, evts...)
	}
	step(run.Begin(at.Add(time.Second)))
	step(run.StageFailed("the source was unreachable", at.Add(2*time.Second)))
	step(run.Abandon("operator-a", "the source was retired", at.Add(3*time.Second)))

	rows, err := ToOutboxRecords(p.A.Scope, testCell(t), internalFences, run, 0, all)
	if err != nil {
		t.Fatalf("ToOutboxRecords: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("%d rows for 4 events", len(rows))
	}
	assertGolden(t, "outbox_records_every_event.golden.json", rows)

	entry, ok := ProjectPendingIndex(rows[1])
	if !ok {
		t.Fatal("a progress row does not pend")
	}
	assertGolden(t, "pending_index_entry.golden.json", entry)

	// The entry routes back to its own row and nothing else.
	fact, err := toPendingFact(entry)
	if err != nil {
		t.Fatalf("toPendingFact: %v", err)
	}
	if !fact.Tenant.Equal(p.A.Tenant) || fact.Key.RunId() != id || fact.Key.AggregateVersion() != 2 || fact.Key.Ordinal() != 0 {
		t.Errorf("the entry routes to %+v", fact)
	}
	forged := entry
	forged.TenantId = p.B.Tenant.String()
	if _, err := toPendingFact(forged); err == nil {
		t.Error("an entry whose projection names another tenant than its sort key was routed")
	}
	msg, err := checkPendingRow(p.A.Scope, fact.Key, rows[1])
	if err != nil || msg.Envelope.EventId != rows[1].EventId {
		t.Errorf("the pending row does not revalidate: %+v, %v", msg.Envelope, err)
	}
	if _, err := checkPendingRow(p.B.Scope, fact.Key, rows[1]); err == nil {
		t.Error("tenant A's row revalidated under tenant B's scope")
	}
}
