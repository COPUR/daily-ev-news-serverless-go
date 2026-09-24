package outbound

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// These are the phase 4 fixtures of the data key design plan for Newsletter
// (slice DKP-15): the co-located outbox, its sparse pending index and the
// relay contract over it. Newsletter consumes no message, so it has no inbox
// and no inbox fixture: its one inbound adapter is the HTTP handler, whose
// commands are admitted requests rather than delivered facts.

// testFences are the admitted fences every test commit names.
var testFences = sk.Epochs{Lifecycle: 2, Authority: 5}

// testCell is the cell every test store commits in.
func testCell(t *testing.T) keygrammar.CellId {
	t.Helper()
	cell, err := keygrammar.ParseCellId(tenanttest.CellPrimary)
	if err != nil {
		t.Fatalf("ParseCellId: %v", err)
	}
	return cell
}

// newStore is an empty store in the primary cell of the fixtures.
func newStore(t *testing.T) *Store {
	t.Helper()
	store, err := NewStore(testCell(t))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	return store
}

// lifecycleCommit is one committed change of a document: the version it
// started from and the events it produced.
type lifecycleCommit struct {
	expected uint64
	events   []domain.Event
}

// lifecycle drives a document through every event this context produces, one
// change at a time, without a store: drafted with a first version, a model
// version, approved, a new version that supersedes the approval, approved
// again, sent, archived. Seven changes, versions 1 to 7, eight events.
func lifecycle(t *testing.T, scope sk.DataScope, raw string, at time.Time) (*domain.NewsletterDocument, []lifecycleCommit) {
	t.Helper()
	editor, err := domain.ByPerson("editor-7")
	if err != nil {
		t.Fatal(err)
	}
	model, err := domain.ByModel("local/qwen", "editor-7")
	if err != nil {
		t.Fatal(err)
	}
	doc, evts, err := domain.Draft(scope, mustId(t, raw), mustTitle(t, "EV Weekly, issue 12"),
		sk.ContentHashOf([]byte("one")), mustItems(t, articleOne+"@1"), editor, at)
	if err != nil {
		t.Fatalf("Draft: %v", err)
	}
	commits := []lifecycleCommit{{expected: 0, events: evts}}
	step := func(name string, change func() ([]domain.Event, error)) {
		t.Helper()
		expected := doc.Version()
		evts, err := change()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		commits = append(commits, lifecycleCommit{expected: expected, events: evts})
	}
	step("a model version", func() ([]domain.Event, error) {
		return doc.AddVersion(sk.ContentHashOf([]byte("two")), mustItems(t, articleOne+"@2", articleTwo+"@1"), model, at.Add(time.Minute))
	})
	approve := func(at time.Time) func() ([]domain.Event, error) {
		return func() ([]domain.Event, error) {
			current := latestOf(t, doc)
			return doc.Approve("chief-3", current, current.Number(), current.ContentHash(), current.Items(), at)
		}
	}
	step("an approval", approve(at.Add(2*time.Minute)))
	step("a version after approval", func() ([]domain.Event, error) {
		return doc.AddVersion(sk.ContentHashOf([]byte("three")), mustItems(t, articleThree+"@1"), editor, at.Add(3*time.Minute))
	})
	step("a second approval", approve(at.Add(4*time.Minute)))
	step("the send", func() ([]domain.Event, error) { return doc.MarkSent("chief-3", at.Add(5*time.Minute)) })
	step("the archival", func() ([]domain.Event, error) {
		return doc.Archive("editor-7", "superseded by issue 13", at.Add(6*time.Minute))
	})
	return doc, commits
}

// rowsOf maps every commit of a lifecycle to its outbox rows.
func rowsOf(t *testing.T, scope sk.DataScope, doc *domain.NewsletterDocument, commits []lifecycleCommit) []OutboxRecord {
	t.Helper()
	var out []OutboxRecord
	for _, c := range commits {
		rows, err := ToOutboxRecords(scope, testCell(t), testFences, doc, c.expected, c.events)
		if err != nil {
			t.Fatalf("ToOutboxRecords after version %d: %v", c.expected, err)
		}
		out = append(out, rows...)
	}
	return out
}

// drafted commits a new document through the store and returns it reloaded,
// as the service would hold it for its next change.
func drafted(t *testing.T, store *Store, scope sk.DataScope, raw string, at time.Time) *domain.NewsletterDocument {
	t.Helper()
	editor, err := domain.ByPerson("editor-7")
	if err != nil {
		t.Fatal(err)
	}
	doc, evts, err := domain.Draft(scope, mustId(t, raw), mustTitle(t, "EV Weekly"),
		sk.ContentHashOf([]byte("one")), mustItems(t, articleOne+"@1"), editor, at)
	if err != nil {
		t.Fatalf("Draft: %v", err)
	}
	if err := store.Documents().Create(context.Background(), scope, testFences, doc, evts); err != nil {
		t.Fatalf("Create: %v", err)
	}
	return reload(t, store, scope, doc.Id())
}

func reload(t *testing.T, store *Store, scope sk.DataScope, id domain.NewsletterId) *domain.NewsletterDocument {
	t.Helper()
	doc, err := store.Documents().Load(context.Background(), scope, id)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return doc
}

// revise commits a new version of a reloaded document.
func revise(t *testing.T, store *Store, scope sk.DataScope, doc *domain.NewsletterDocument, body string, at time.Time) error {
	t.Helper()
	editor, err := domain.ByPerson("editor-9")
	if err != nil {
		t.Fatal(err)
	}
	expected := doc.Version()
	evts, err := doc.AddVersion(sk.ContentHashOf([]byte(body)), mustItems(t, articleTwo+"@1"), editor, at)
	if err != nil {
		t.Fatal(err)
	}
	return store.Documents().Save(context.Background(), scope, testFences, doc, expected, evts)
}

func mustOutboxKey(t *testing.T, raw string, version uint64, ordinal int) OutboxKey {
	t.Helper()
	key, err := NewOutboxKey(mustId(t, raw), version, ordinal)
	if err != nil {
		t.Fatalf("NewOutboxKey: %v", err)
	}
	return key
}

// allPending reads every page of every shard of the pending index for the
// time bucket holding at.
func allPending(t *testing.T, store *Store, at time.Time) []PendingFact {
	t.Helper()
	bucket, err := PendingOutboxBucket(at)
	if err != nil {
		t.Fatalf("PendingOutboxBucket: %v", err)
	}
	shards, err := PendingOutboxShards()
	if err != nil {
		t.Fatalf("PendingOutboxShards: %v", err)
	}
	var out []PendingFact
	for _, shard := range shards {
		after := ""
		for {
			page, err := store.PendingOutbox(context.Background(), PendingPageRequest{Bucket: bucket, Shard: shard, Limit: 2, After: after})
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
// follow it: discover through the index, skip what is not this relay to send,
// reload each row under the tenant its entry names, send, then mark it
// dispatched. It returns what it sent.
func relayFor(t *testing.T, store *Store, tenant sk.TenantId, at time.Time) []OutboxMessage {
	t.Helper()
	ctx := context.Background()
	var sent []OutboxMessage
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

func rowKeys(s *Store) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys := make([]string, 0, len(s.rows))
	for _, r := range s.rows {
		keys = append(keys, r.pk+" | "+r.sk)
	}
	sort.Strings(keys)
	return fmt.Sprint(keys)
}

// --- the co-located outbox ------------------------------------------------------

// The golden rows of every event this context produces, and the pending index
// entry of the one fact that crosses. A change to either is a change to the
// stored shape and needs a new outboxSchemaVersion.
func TestGoldenOutboxRecords(t *testing.T) {
	p := tenanttest.Paired(t)
	doc, commits := lifecycle(t, p.A.Scope, goldenNewsletter, goldenAt)
	rows := rowsOf(t, p.A.Scope, doc, commits)
	assertGolden(t, "outbox_records_every_event.golden.json", rows)
	entry, ok := ProjectPendingIndex(rows[1])
	if !ok {
		t.Fatal("the first version fact does not pend")
	}
	assertGolden(t, "pending_index_entry.golden.json", entry)
}

// Every event of a commit gets a row in the document partition, numbered
// within its version in the order the aggregate produced them. Only
// EVT-NWS-001 carries a message and the pending attributes (ADR-0025
// decision 9); drafting, approval, supersession, sending and archival rows
// carry neither.
func TestOutboxRowsRenderEveryEventAndOnlyTheVersionFactPends(t *testing.T) {
	p := tenanttest.Paired(t)
	doc, commits := lifecycle(t, p.A.Scope, goldenNewsletter, goldenAt)
	rows := rowsOf(t, p.A.Scope, doc, commits)
	pk, err := DocumentPartitionKey(p.A.Scope, doc.Id())
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		sk, name string
	}{
		{"OUTBOX#V#00000000000000000001#000", domain.EventDrafted},
		{"OUTBOX#V#00000000000000000001#001", domain.EventVersionCreated},
		{"OUTBOX#V#00000000000000000002#000", domain.EventVersionCreated},
		{"OUTBOX#V#00000000000000000003#000", domain.EventApproved},
		{"OUTBOX#V#00000000000000000004#000", domain.EventApprovalSuperseded},
		{"OUTBOX#V#00000000000000000004#001", domain.EventVersionCreated},
		{"OUTBOX#V#00000000000000000005#000", domain.EventApproved},
		{"OUTBOX#V#00000000000000000006#000", domain.EventSent},
		{"OUTBOX#V#00000000000000000007#000", domain.EventArchived},
	}
	if len(rows) != len(want) {
		t.Fatalf("%d rows, want %d", len(rows), len(want))
	}
	ids := map[string]bool{}
	for i, row := range rows {
		if row.PK != pk.String() || row.SK != want[i].sk || row.EventName != want[i].name || row.Event.Name != want[i].name {
			t.Errorf("row %d is %s | %s (%s), want %s | %s (%s)", i, row.PK, row.SK, row.EventName, pk, want[i].sk, want[i].name)
		}
		if ids[row.EventId] {
			t.Errorf("event id %s is used twice", row.EventId)
		}
		ids[row.EventId] = true
		if row.SchemaVersion != 2 || row.InvPK == "" || row.InvSK == "" {
			t.Errorf("row %s: schema %d, inventory %q | %q", row.SK, row.SchemaVersion, row.InvPK, row.InvSK)
		}
		crosses := row.EventName == domain.EventVersionCreated
		if row.Pending() != crosses || (row.Message != "") != crosses || (row.NextAttemptAt != nil) != crosses {
			t.Errorf("row %s (%s): pending=%v message=%d bytes; only the version fact pends", row.SK, row.EventName, row.Pending(), len(row.Message))
		}
		if !crosses {
			continue
		}
		env, err := events.Decode([]byte(row.Message))
		if err != nil {
			t.Fatalf("the stored message of %s does not decode: %v", row.SK, err)
		}
		if env.EventType != events.NewsletterVersionCreated || env.EventId != row.EventId ||
			env.AggregateId != doc.Id().String() || env.AggregateVersion != row.AggregateVersion ||
			env.Routing.ProducerCellId != tenanttest.CellPrimary ||
			env.Authority.Epoch != testFences.Authority || env.Scope.TenantEpoch != testFences.Lifecycle ||
			env.Scope.TenantId != p.A.Tenant.String() {
			t.Errorf("the message was not rendered from the commit, its cell and its fences: %+v", env)
		}
		payload, err := events.DecodePayload[events.NewsletterVersionCreatedV1](env)
		if err != nil || payload.NewsletterId != doc.Id().String() || payload.Version != row.Event.Version || payload.ContentHash != row.Event.ContentHash {
			t.Errorf("payload = %+v, %v", payload, err)
		}
	}
	// The rows of the local facts still record them.
	if rows[3].Event.ApprovedBy != "chief-3" || rows[4].Event.ApprovedBy != "chief-3" || rows[4].Event.Version != 2 ||
		rows[7].Event.Actor != "chief-3" || rows[8].Event.Reason != "superseded by issue 13" || rows[0].Event.Title != "EV Weekly, issue 12" {
		t.Errorf("a local fact lost its content: %+v", rows)
	}
}

// The mapper refuses what it cannot place: no event, an event of another
// scope or another document, and an event of a version the commit did not
// make.
func TestTheOutboxMapperRefusesAnEventItCannotPlace(t *testing.T) {
	p := tenanttest.Paired(t)
	doc, commits := lifecycle(t, p.A.Scope, goldenNewsletter, goldenAt)
	other, _ := lifecycle(t, p.A.Scope, secondNewsletter, goldenAt)
	foreign, foreignCommits := lifecycle(t, p.B.Scope, goldenNewsletter, goldenAt)
	cell := testCell(t)
	cases := map[string]func() error{
		"no event": func() error {
			_, err := ToOutboxRecords(p.A.Scope, cell, testFences, doc, 0, []domain.Event{nil})
			return err
		},
		"another scope": func() error {
			_, err := ToOutboxRecords(p.A.Scope, cell, testFences, doc, 0, foreignCommits[0].events)
			return err
		},
		"another document": func() error {
			_, err := ToOutboxRecords(p.A.Scope, cell, testFences, other, 0, commits[0].events)
			return err
		},
		"an earlier version": func() error {
			_, err := ToOutboxRecords(p.A.Scope, cell, testFences, doc, 1, commits[0].events)
			return err
		},
		"no cell": func() error {
			_, err := ToOutboxRecords(p.A.Scope, keygrammar.CellId{}, testFences, doc, 0, commits[0].events)
			return err
		},
		"the platform scope": func() error {
			_, err := ToOutboxRecords(p.Platform.Scope, cell, testFences, doc, 0, nil)
			return err
		},
	}
	for name, call := range cases {
		if err := call(); err == nil {
			t.Errorf("%s was mapped", name)
		}
	}
	if _, err := ToOutboxRecords(p.A.Scope, cell, testFences, doc, 1, commits[0].events); !errors.Is(err, ErrIncompleteChange) {
		t.Errorf("an event of an earlier version = %v, want ErrIncompleteChange", err)
	}
	_ = foreign
}

// The event id is derived from the row, so a reconstruction yields the same
// one. It is opaque, and the same row in two tenants carries the same id.
func TestEventIdsAreDerivedFromTheRow(t *testing.T) {
	id := mustId(t, goldenNewsletter)
	first, err := EventIdFor(id, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := EventIdFor(id, 1, 0)
	other, _ := EventIdFor(id, 1, 1)
	next, _ := EventIdFor(id, 2, 0)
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
		if _, err := EventIdFor(id, bad.version, bad.ordinal); err == nil {
			t.Errorf("an event id was derived for version %d ordinal %d", bad.version, bad.ordinal)
		}
	}
	if _, err := EventIdFor(domain.NewsletterId{}, 1, 0); err == nil {
		t.Error("an event id was derived for no document")
	}
	p := tenanttest.Paired(t)
	docA, commitsA := lifecycle(t, p.A.Scope, goldenNewsletter, goldenAt)
	docB, commitsB := lifecycle(t, p.B.Scope, goldenNewsletter, goldenAt)
	rowsA, rowsB := rowsOf(t, p.A.Scope, docA, commitsA), rowsOf(t, p.B.Scope, docB, commitsB)
	for i := range rowsA {
		if rowsA[i].EventId != rowsB[i].EventId || rowsA[i].SK != rowsB[i].SK || rowsA[i].PK == rowsB[i].PK {
			t.Errorf("row %d: A %s %s, B %s %s", i, rowsA[i].PK, rowsA[i].EventId, rowsB[i].PK, rowsB[i].EventId)
		}
	}
}

// Phase 4 fixture: two concurrent commits on different aggregates of Tenant A
// both land, with no key collision. There is no counter to race on: each row
// is keyed by its own document, version and ordinal. Run under -race.
func TestConcurrentCommitsOnDifferentDocumentsOfOneTenantBothLand(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	ids := []string{"nws_2k2m9q4x7b3vn8htgpr61z", "nws_3k2m9q4x7b3vn8htgpr61z", "nws_4k2m9q4x7b3vn8htgpr61z",
		"nws_5k2m9q4x7b3vn8htgpr61z", "nws_6k2m9q4x7b3vn8htgpr61z", "nws_7k2m9q4x7b3vn8htgpr61z"}

	var wg sync.WaitGroup
	errs := make(chan error, len(ids))
	for _, raw := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			editor, _ := domain.ByPerson("editor-7")
			doc, evts, err := domain.Draft(p.A.Scope, mustId(t, raw), mustTitle(t, "EV Weekly"),
				sk.ContentHashOf([]byte(raw)), mustItems(t, articleOne+"@1"), editor, goldenAt)
			if err != nil {
				errs <- err
				return
			}
			if err := store.Documents().Create(ctx, p.A.Scope, testFences, doc, evts); err != nil {
				errs <- fmt.Errorf("create %s: %w", raw, err)
				return
			}
			loaded, err := store.Documents().Load(ctx, p.A.Scope, doc.Id())
			if err != nil {
				errs <- err
				return
			}
			expected := loaded.Version()
			next, err := loaded.AddVersion(sk.ContentHashOf([]byte(raw+" two")), mustItems(t, articleTwo+"@1"), editor, goldenAt.Add(time.Minute))
			if err != nil {
				errs <- err
				return
			}
			if err := store.Documents().Save(ctx, p.A.Scope, testFences, loaded, expected, next); err != nil {
				errs <- fmt.Errorf("save %s: %w", raw, err)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	want := []string{"OUTBOX#V#00000000000000000001#000", "OUTBOX#V#00000000000000000001#001", "OUTBOX#V#00000000000000000002#000"}
	for _, raw := range ids {
		rows, err := store.OutboxOf(ctx, p.A.Scope, mustId(t, raw))
		if err != nil {
			t.Fatal(err)
		}
		pk, _ := DocumentPartitionKey(p.A.Scope, mustId(t, raw))
		if len(rows) != len(want) {
			t.Fatalf("%s holds %d outbox rows, want %d", raw, len(rows), len(want))
		}
		for i, row := range rows {
			if row.PK != pk.String() || row.SK != want[i] {
				t.Errorf("%s row %d is %s | %s, want %s | %s", raw, i, row.PK, row.SK, pk, want[i])
			}
		}
	}
	// Two version facts per document pend: the first version and the second.
	if got := len(allPending(t, store, goldenAt)); got != 2*len(ids) {
		t.Errorf("the pending index holds %d entries, want %d", got, 2*len(ids))
	}
}

// Phase 4 fixture: a duplicate commit of the same aggregate version is
// refused, and leaves nothing behind. The outbox row carries its own
// condition, so a row already at a version refuses the commit even when META
// would have let it through.
func TestADuplicateCommitOfOneAggregateVersionIsRefused(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	editor, _ := domain.ByPerson("editor-7")
	doc, evts, err := domain.Draft(p.A.Scope, mustId(t, goldenNewsletter), mustTitle(t, "EV Weekly"),
		sk.ContentHashOf([]byte("one")), mustItems(t, articleOne+"@1"), editor, goldenAt)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Documents().Create(ctx, p.A.Scope, testFences, doc, evts); err != nil {
		t.Fatal(err)
	}
	before := rowKeys(store)
	if err := store.Documents().Create(ctx, p.A.Scope, testFences, doc, evts); !errors.Is(err, application.ErrAlreadyExists) {
		t.Fatalf("a second create of version 1 = %v, want ErrAlreadyExists", err)
	}
	if after := rowKeys(store); after != before {
		t.Errorf("a refused create changed the rows:\n%v\n%v", before, after)
	}

	// The same approval committed twice: the second commit of version 2 is
	// refused by the stored version.
	loaded := reload(t, store, p.A.Scope, doc.Id())
	current, err := store.Documents().LoadVersion(ctx, p.A.Scope, doc.Id(), 1)
	if err != nil {
		t.Fatal(err)
	}
	expected := loaded.Version()
	approved, err := loaded.Approve("chief-3", current, 1, current.ContentHash(), current.Items(), goldenAt.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Documents().Save(ctx, p.A.Scope, testFences, loaded, expected, approved); err != nil {
		t.Fatal(err)
	}
	before = rowKeys(store)
	if err := store.Documents().Save(ctx, p.A.Scope, testFences, loaded, expected, approved); !errors.Is(err, application.ErrVersionConflict) {
		t.Fatalf("a second commit of version 2 = %v, want ErrVersionConflict", err)
	}
	// The events of version 2 presented as a change after version 2 have no
	// row to be written to.
	if err := store.Documents().Save(ctx, p.A.Scope, testFences, loaded, loaded.Version(), approved); !errors.Is(err, ErrIncompleteChange) {
		t.Errorf("an event of an earlier version = %v, want ErrIncompleteChange", err)
	}
	if after := rowKeys(store); after != before {
		t.Errorf("a refused commit changed the rows:\n%v\n%v", before, after)
	}

	// Another writer already holds the outbox row of version 3, as after a
	// race the META condition alone did not see: the row condition refuses
	// the commit, and nothing of it is written.
	fresh := reload(t, store, p.A.Scope, doc.Id())
	pk, _ := DocumentPartitionKey(p.A.Scope, doc.Id())
	sortKey, _ := OutboxSortKey(3, 0)
	store.mu.Lock()
	store.rows[rowKey(pk.String(), sortKey.String())] = row{pk: pk.String(), sk: sortKey.String(), kind: kindOutbox, outbox: &OutboxRecord{}}
	store.mu.Unlock()
	before = rowKeys(store)
	archived, err := fresh.Archive("editor-7", "withdrawn", goldenAt.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Documents().Save(ctx, p.A.Scope, testFences, fresh, 2, archived); !errors.Is(err, application.ErrVersionConflict) {
		t.Fatalf("a commit over an existing outbox row = %v, want ErrVersionConflict", err)
	}
	if after := rowKeys(store); after != before {
		t.Errorf("a refused commit changed the rows:\n%v\n%v", before, after)
	}
	if again := reload(t, store, p.A.Scope, doc.Id()); again.Version() != 2 || again.State() != domain.StateApproved {
		t.Errorf("a refused commit moved the document to version %d, %s", again.Version(), again.State())
	}
}

// NFR-CAP-001 and ADR-0004 clause 12: a fact whose message would exceed the
// 64 KiB event contract budget is refused when it is rendered. No field of
// EVT-NWS-001 can reach that size through the domain (every field it carries
// is bounded), so the refusal is exercised on the renderer directly.
func TestAMessageOverTheEventContractBudgetIsRefused(t *testing.T) {
	p := tenanttest.Paired(t)
	doc, commits := lifecycle(t, p.A.Scope, goldenNewsletter, goldenAt)
	rows := rowsOf(t, p.A.Scope, doc, commits[:1])
	created := commits[0].events[1]
	publication, crosses, err := ToIntegrationEvent(p.A.Scope, Origin{Placement: tenanttest.CellPrimary, AuthorityEpoch: 5, TenantEpoch: 2}, rows[1].EventId, created)
	if err != nil || !crosses {
		t.Fatalf("ToIntegrationEvent: %v, %v", crosses, err)
	}
	payload := publication.Payload.(events.NewsletterVersionCreatedV1)
	payload.Actor = strings.Repeat("a", MaxMessageBytes)
	publication.Payload = payload
	row := rows[1]
	row.Message, row.OpsPK, row.OpsSK, row.NextAttemptAt = "", "", "", nil
	if err := row.pend(p.A.Scope, testCell(t), publication, goldenAt); !errors.Is(err, ErrOverBudget) {
		t.Fatalf("an oversized message = %v, want ErrOverBudget", err)
	}
	if row.Pending() || row.Message != "" {
		t.Error("a refused message was stored on the row")
	}
}

// An archival reason has no byte bound in the domain, and this slice does not
// invent one (P-04). Its row is held to the 256 KiB item budget at commit
// instead: a reason that would push the row over it refuses the whole change,
// and nothing is written.
func TestAnOutboxRowOverTheItemBudgetRefusesTheCommit(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	doc := drafted(t, store, p.A.Scope, goldenNewsletter, goldenAt)
	before := rowKeys(store)
	expected := doc.Version()
	archived, err := doc.Archive("editor-7", strings.Repeat("r", MaxItemBytes), goldenAt.Add(time.Minute))
	if err != nil {
		t.Fatalf("the domain refused the reason: %v", err)
	}
	if err := store.Documents().Save(ctx, p.A.Scope, testFences, doc, expected, archived); !errors.Is(err, ErrOverBudget) {
		t.Fatalf("an oversized archival row = %v, want ErrOverBudget", err)
	}
	if after := rowKeys(store); after != before {
		t.Errorf("a refused commit changed the rows:\n%v\n%v", before, after)
	}
	if again := reload(t, store, p.A.Scope, doc.Id()); again.State() != domain.StateDraft {
		t.Errorf("a refused archival moved the document to %s", again.State())
	}
}

// --- the pending index and the relay ------------------------------------------------

// Phase 4 fixture: the relay finds the pending facts of Tenant A through the
// sparse index, reloads each under the scope of Tenant A, and reads no Tenant
// B row doing it. Tenant A and Tenant B share the document id, so every event
// id and every sort key but the tenant is identical: only scope separates
// them.
func TestTenantIsolationTheRelayFindsATenantsPendingFactsThroughTheIndexOnly(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		drafted(t, store, who.Scope, goldenNewsletter, goldenAt)
	}
	// The index is cell routing: the entries of both tenants share its
	// partition, each naming its own tenant. Only the version facts are in it.
	index := store.PendingIndexRows()
	if len(index) != 2 {
		t.Fatalf("pending index = %v", index)
	}
	for _, row := range index {
		if !strings.HasPrefix(row, "CELL#"+tenanttest.CellPrimary+"#OUTBOX#2026-09-12#000 | ") {
			t.Errorf("pending entry %q is not in the day partition of the cell", row)
		}
	}

	store.ResetReads()
	sent := relayFor(t, store, p.A.Tenant, goldenAt)
	if len(sent) != 1 || sent[0].Envelope.Scope.TenantId != p.A.Tenant.String() || sent[0].Envelope.EventType != events.NewsletterVersionCreated {
		t.Fatalf("the relay for tenant A sent %+v", sent)
	}
	for _, read := range store.Reads() {
		if read.Index {
			if !strings.HasPrefix(read.PK, "CELL#") {
				t.Errorf("the relay read index entry %s", read)
			}
			continue
		}
		if !strings.HasPrefix(read.PK, "TENANT#"+tenanttest.TenantARaw+"#") {
			t.Errorf("the relay for tenant A read base item %s", read)
		}
	}

	// After dispatch the fact of Tenant A is no longer pending, and the one of
	// Tenant B still is.
	remaining := allPending(t, store, goldenAt)
	if len(remaining) != 1 || !remaining[0].Tenant.Equal(p.B.Tenant) {
		t.Fatalf("pending after the relay of tenant A = %+v", remaining)
	}
	for _, row := range store.PendingIndexRows() {
		if strings.Contains(row, tenanttest.TenantARaw) {
			t.Errorf("a dispatched row is still indexed: %s", row)
		}
	}

	// The key of Tenant A presented under the scope of Tenant B addresses the
	// own row of Tenant B, never the row of Tenant A. The platform and unset
	// scopes address nothing.
	key := remaining[0].Key
	msg, err := store.LoadPending(ctx, p.B.Scope, key)
	if err != nil || msg.Envelope.Scope.TenantId != p.B.Tenant.String() {
		t.Fatalf("the reload of tenant B = %+v, %v", msg.Envelope.Scope, err)
	}
	if _, err := store.LoadPending(ctx, p.A.Scope, key); !errors.Is(err, ErrNotPending) {
		t.Errorf("the dispatched row of tenant A reloads as %v, want ErrNotPending", err)
	}
	if _, err := store.LoadPending(ctx, p.Platform.Scope, key); !errors.Is(err, keygrammar.ErrScopeWrong) {
		t.Errorf("the platform scope reloaded a tenant outbox row: %v", err)
	}
	if err := store.MarkDispatched(ctx, p.Platform.Scope, key); !errors.Is(err, keygrammar.ErrScopeWrong) {
		t.Errorf("the platform scope dispatched a tenant outbox row: %v", err)
	}
	if _, err := store.LoadPending(ctx, sk.DataScope{}, key); !errors.Is(err, keygrammar.ErrScopeMissing) {
		t.Errorf("an unscoped reload = %v, want ErrScopeMissing", err)
	}
	if _, err := store.OutboxOf(ctx, p.Platform.Scope, key.NewsletterId()); err == nil {
		t.Error("the platform scope read an outbox")
	}
	// A row planted under the partition of Tenant B that names Tenant A is
	// refused on reload rather than sent.
	rowsA, err := store.OutboxOf(ctx, p.A.Scope, key.NewsletterId())
	if err != nil {
		t.Fatal(err)
	}
	planted := rowsA[1]
	pkB, _ := DocumentPartitionKey(p.B.Scope, key.NewsletterId())
	planted.PK = pkB.String()
	planted.OpsPK, planted.OpsSK = "CELL#x", "x"
	store.mu.Lock()
	store.rows[rowKey(pkB.String(), planted.SK)] = row{pk: pkB.String(), sk: planted.SK, kind: kindOutbox, outbox: &planted}
	store.mu.Unlock()
	if _, err := store.LoadPending(ctx, p.B.Scope, key); err == nil || errors.Is(err, ErrNotPending) {
		t.Errorf("a row naming tenant A was reloaded under tenant B: %v", err)
	}
}

// Phase 4 fixture: a dispatch of a row that is no longer pending is a
// conflict, not a second send. A relay that lost the race reloads nothing to
// send, and a row that never carried a message cannot be dispatched at all.
func TestADispatchOfARowNoLongerPendingIsAConflictNotASecondSend(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	drafted(t, store, p.A.Scope, goldenNewsletter, goldenAt)

	facts := allPending(t, store, goldenAt)
	if len(facts) != 1 {
		t.Fatalf("pending = %+v, and the drafting fact must not pend", facts)
	}
	fact := facts[0]
	if fact.Key.AggregateVersion() != 1 || fact.Key.Ordinal() != 1 {
		t.Fatalf("the pending fact is %+v", fact.Key)
	}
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
		t.Fatal("two reloads of one row returned different bytes, so the message is not decided by the commit")
	}
	if err := store.MarkDispatched(ctx, fact.Scope(), fact.Key); err != nil {
		t.Fatalf("the first dispatch: %v", err)
	}
	if err := store.MarkDispatched(ctx, fact.Scope(), fact.Key); !errors.Is(err, ErrNotPending) {
		t.Fatalf("the second dispatch = %v, want ErrNotPending", err)
	}
	if _, err := store.LoadPending(ctx, fact.Scope(), fact.Key); !errors.Is(err, ErrNotPending) {
		t.Fatalf("a reload after dispatch = %v, want ErrNotPending, so nothing is sent twice by this relay", err)
	}
	if got := allPending(t, store, goldenAt); len(got) != 0 {
		t.Fatalf("pending after dispatch = %+v", got)
	}
	local := mustOutboxKey(t, goldenNewsletter, 1, 0)
	if err := store.MarkDispatched(ctx, p.A.Scope, local); !errors.Is(err, ErrNotPending) {
		t.Errorf("dispatching the local drafting row = %v, want ErrNotPending", err)
	}
	if _, err := store.LoadPending(ctx, p.A.Scope, local); !errors.Is(err, ErrNotPending) {
		t.Errorf("reloading the local drafting row = %v, want ErrNotPending", err)
	}
	missing := mustOutboxKey(t, goldenNewsletter, 9, 0)
	if _, err := store.LoadPending(ctx, p.A.Scope, missing); !errors.Is(err, application.ErrNotFound) {
		t.Errorf("reloading a row that does not exist = %v, want ErrNotFound", err)
	}
	if err := store.MarkDispatched(ctx, p.A.Scope, missing); !errors.Is(err, application.ErrNotFound) {
		t.Errorf("dispatching a row that does not exist = %v, want ErrNotFound", err)
	}
	if _, err := store.LoadPending(ctx, p.A.Scope, OutboxKey{}); err == nil {
		t.Error("a zero key was reloaded")
	}
	// The dispatched row is still the record of what was committed.
	rows, err := store.OutboxOf(ctx, p.A.Scope, mustId(t, goldenNewsletter))
	if err != nil || len(rows) != 2 || rows[1].Message == "" || rows[1].Pending() || rows[1].NextAttemptAt != nil {
		t.Errorf("rows after dispatch = %+v, %v", rows, err)
	}
}

// The index is read a bounded page at a time in due order, and a cursor this
// index did not issue is refused.
func TestThePendingIndexPagesInDueOrderAndRefusesAForeignCursor(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	ctx := context.Background()
	ids := []string{"nws_2k2m9q4x7b3vn8htgpr61z", "nws_3k2m9q4x7b3vn8htgpr61z", "nws_4k2m9q4x7b3vn8htgpr61z"}
	for i, raw := range ids {
		drafted(t, store, p.A.Scope, raw, goldenAt.Add(time.Duration(len(ids)-i)*time.Second))
	}
	facts := allPending(t, store, goldenAt)
	if len(facts) != len(ids) {
		t.Fatalf("paged %d facts, want %d", len(facts), len(ids))
	}
	for i := 1; i < len(facts); i++ {
		if facts[i].NextAttempt.Before(facts[i-1].NextAttempt) {
			t.Errorf("fact %d is due before fact %d", i, i-1)
		}
	}
	if facts[0].Key.NewsletterId().String() != ids[len(ids)-1] {
		t.Errorf("the first fact due is %s", facts[0].Key.NewsletterId())
	}
	bucket, _ := PendingOutboxBucket(goldenAt)
	shards, _ := PendingOutboxShards()
	for _, cursor := range []string{"not-a-key", "NEWSLETTER#" + goldenNewsletter} {
		if _, err := store.PendingOutbox(ctx, PendingPageRequest{Bucket: bucket, Shard: shards[0], After: cursor}); !errors.Is(err, application.ErrInvalidCommand) {
			t.Errorf("cursor %q = %v, want ErrInvalidCommand", cursor, err)
		}
	}
	if _, err := store.PendingOutbox(ctx, PendingPageRequest{Shard: shards[0]}); err == nil {
		t.Error("a page with no time bucket was read")
	}
	if _, err := store.PendingOutbox(ctx, PendingPageRequest{Bucket: bucket}); err == nil {
		t.Error("a page with no shard was read")
	}
	next, _ := bucket.Next()
	if page, err := store.PendingOutbox(ctx, PendingPageRequest{Bucket: next, Shard: shards[0]}); err != nil || len(page.Facts) != 0 {
		t.Errorf("the partition of the next day = %+v, %v", page, err)
	}
}

// --- the size budget ---------------------------------------------------------------

// Phase 4 maximum-size fixture (NFR-CAP-001, ADR-0003 clause 7): every outbox
// row whose fields have a domain byte bound stays within the 262,144-byte item
// budget with every such field at its bound. The fields are chosen so JSON
// escapes every byte sixfold, and the message is embedded in the row as a
// string, so its escapes are escaped again: the worst rendering a row can
// have. The rows are the drafting fact with a title at its bound, the version
// fact with its author, model and item count at their bounds and its message,
// and the approval and supersession facts with the approver at the bound.
//
// The send and archival facts carry who recorded them and, for an archival,
// why. Neither the recorder nor the reason has a byte bound in the domain, so
// no maximum row exists for them: they are held to the item budget at commit
// (TestAnOutboxRowOverTheItemBudgetRefusesTheCommit), and the bound itself is
// left to the domain owner rather than invented here (P-04).
func TestMaximumSizeOutboxRowStaysWithinTheItemBudget(t *testing.T) {
	p := tenanttest.Paired(t)
	worst := strings.Repeat("\x01", domain.MaxActorBytes)
	model := strings.Repeat("\x01", domain.MaxModelBytes)
	by, err := domain.ByModel(model, worst)
	if err != nil {
		t.Fatal(err)
	}
	ids := sk.NewSequentialIdGenerator()
	items := make([]domain.ItemRef, 0, domain.MaxItemsPerVersion)
	for len(items) < domain.MaxItemsPerVersion {
		item, err := domain.NewItemRef("art_"+ids.NewId(), 1)
		if err != nil {
			t.Fatal(err)
		}
		items = append(items, item)
	}
	title := mustTitle(t, strings.Repeat("\x01", domain.MaxTitleLength))
	doc, drafts, err := domain.Draft(p.A.Scope, mustId(t, goldenNewsletter), title, sk.ContentHashOf([]byte("one")), items, by, goldenAt)
	if err != nil {
		t.Fatalf("Draft at the bounds: %v", err)
	}
	current := latestOf(t, doc)
	expected := doc.Version()
	approved, err := doc.Approve(worst, current, 1, current.ContentHash(), current.Items(), goldenAt)
	if err != nil {
		t.Fatalf("Approve at the bounds: %v", err)
	}
	superseding, err := doc.AddVersion(sk.ContentHashOf([]byte("two")), items, by, goldenAt)
	if err != nil {
		t.Fatal(err)
	}
	commits := []lifecycleCommit{{expected: 0, events: drafts}, {expected: expected, events: approved}, {expected: expected + 1, events: superseding}}
	var rows []OutboxRecord
	for _, c := range commits {
		out, err := ToOutboxRecords(p.A.Scope, testCell(t), testFences, doc, c.expected, c.events)
		if err != nil {
			t.Fatalf("a row at the bounds was refused: %v", err)
		}
		rows = append(rows, out...)
	}
	if len(rows) != 5 {
		t.Fatalf("%d rows, want 5", len(rows))
	}
	floor := 6*domain.MaxActorBytes + 6*domain.MaxModelBytes
	largest := 0
	for _, row := range rows {
		raw, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		largest = max(largest, len(raw))
		if len(raw) > MaxItemBytes {
			t.Errorf("the %s row renders to %d bytes, over the %d-byte budget", row.EventName, len(raw), MaxItemBytes)
		}
		if row.EventName != domain.EventVersionCreated {
			continue
		}
		if row.Message == "" || len(raw) < floor {
			t.Errorf("the version fixture is not at its worst rendering: %d bytes", len(raw))
		}
	}
	// The same row carrying the largest message a commit admits, made of the
	// character the row escapes most. The message is encoded JSON, which holds
	// no raw control character, so a quotation mark, escaped to two bytes, is
	// the worst any of its bytes can render to.
	withMessage := rows[1]
	withMessage.Message = strings.Repeat("\"", MaxMessageBytes)
	raw, err := json.Marshal(withMessage)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > MaxItemBytes {
		t.Errorf("a version row with the largest message renders to %d bytes, over the %d-byte budget", len(raw), MaxItemBytes)
	}
	t.Logf("largest bounded outbox row %d JSON bytes, with the largest message %d, budget %d", largest, len(raw), MaxItemBytes)
}
