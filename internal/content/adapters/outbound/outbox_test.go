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
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// These are the phase 4 fixtures of the data key design plan for Content
// (slice DKP-10): the co-located outbox, its sparse pending index, the relay
// contract over it, and the inbox claim that commits with its effect.

// --- helpers ---------------------------------------------------------------------

func mustOutboxKey(t *testing.T, id domain.ArticleId, version domain.Version, ordinal int) outbound.OutboxKey {
	t.Helper()
	key, err := outbound.NewOutboxKey(id, version, ordinal)
	if err != nil {
		t.Fatalf("NewOutboxKey: %v", err)
	}
	return key
}

func mustClaim(t *testing.T, messageId string) application.InboxClaim {
	t.Helper()
	claim, err := application.NewInboxClaim(application.ConsumerRawItemNormalizer, messageId)
	if err != nil {
		t.Fatalf("NewInboxClaim: %v", err)
	}
	return claim
}

// normalized drafts an article from a collected raw item, whose drafting fact
// crosses the boundary as EVT-CNT-001, so its first outbox row is pending.
func normalized(t *testing.T, scope sk.DataScope, articleRaw string, at time.Time) (*domain.Article, []domain.Event) {
	t.Helper()
	origin, err := domain.NewOrigin("raw_"+strings.TrimPrefix(articleRaw, "art_"), "src_2m9q4x7k3b8vn5htgpr61z",
		sk.ContentHashOf([]byte("collected bytes of "+articleRaw)))
	if err != nil {
		t.Fatalf("NewOrigin: %v", err)
	}
	service, err := domain.ServiceProvenance(mustActor(t, "svc_content_normalizer"))
	if err != nil {
		t.Fatalf("ServiceProvenance: %v", err)
	}
	article, evts, err := domain.DraftArticleFrom(scope, mustArticleId(t, articleRaw),
		mustHeadline(t, "Corridor opens"), mustBody(t, "The corridor opens in March."), mustLocale(t, "en"),
		service, origin, at)
	if err != nil {
		t.Fatalf("DraftArticleFrom: %v", err)
	}
	return article, evts
}

// allPending reads every page of every shard of the pending index for the
// time bucket holding at.
func allPending(t *testing.T, repo *outbound.MemoryArticleRepository, at time.Time) []outbound.PendingFact {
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
			page, err := repo.PendingOutbox(context.Background(), outbound.PendingPageRequest{Bucket: bucket, Shard: shard, Limit: 2, After: after})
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
func relayFor(t *testing.T, repo *outbound.MemoryArticleRepository, tenant sk.TenantId, at time.Time) []outbound.OutboxMessage {
	t.Helper()
	ctx := context.Background()
	var sent []outbound.OutboxMessage
	for _, fact := range allPending(t, repo, at) {
		if !fact.Tenant.Equal(tenant) {
			continue
		}
		msg, err := repo.LoadPending(ctx, fact.Scope(), fact.Key)
		if err != nil {
			t.Fatalf("LoadPending: %v", err)
		}
		sent = append(sent, msg)
		if err := repo.MarkDispatched(ctx, fact.Scope(), fact.Key); err != nil {
			t.Fatalf("MarkDispatched: %v", err)
		}
	}
	return sent
}

// --- the co-located outbox ----------------------------------------------------------

// Phase 4 fixture: two concurrent commits on different aggregates of Tenant A
// both land, with no key collision. There is no counter to race on: each row
// is keyed by its own article, version and ordinal. Run under -race.
func TestConcurrentCommitsOnDifferentArticlesOfOneTenantBothLand(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := newRepo(t)
	ctx := context.Background()
	ids := []string{"art_2m9q4x7k3b8vn5htgpr61z", "art_3m9q4x7k3b8vn5htgpr61z", "art_4m9q4x7k3b8vn5htgpr61z",
		"art_5m9q4x7k3b8vn5htgpr61z", "art_6m9q4x7k3b8vn5htgpr61z", "art_7m9q4x7k3b8vn5htgpr61z"}

	actor := mustActor(t, "editor-a")
	var wg sync.WaitGroup
	errs := make(chan error, 2*len(ids))
	for _, raw := range ids {
		article, evts := normalized(t, p.A.Scope, raw, p.Now)
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := repo.Create(ctx, p.A.Scope, testFences, article, evts); err != nil {
				errs <- fmt.Errorf("create %s: %w", raw, err)
				return
			}
			expected := article.Version()
			next, err := article.SubmitForReview(actor, expected, p.Now.Add(time.Minute))
			if err != nil {
				errs <- err
				return
			}
			if err := repo.Save(ctx, p.A.Scope, testFences, article, expected, next); err != nil {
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
		rows, err := repo.OutboxOf(ctx, p.A.Scope, mustArticleId(t, raw))
		if err != nil {
			t.Fatal(err)
		}
		pk, _ := outbound.ArticlePartitionKey(p.A.Scope, mustArticleId(t, raw))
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
	if got := len(allPending(t, repo, p.Now)); got != 2*len(ids) {
		t.Errorf("the pending index holds %d entries, want %d", got, 2*len(ids))
	}
}

// Phase 4 fixture: a duplicate commit of the same aggregate version is
// refused, and leaves nothing behind.
func TestADuplicateCommitOfOneAggregateVersionIsRefused(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := newRepo(t)
	ctx := context.Background()
	article, evts := normalized(t, p.A.Scope, articleARaw, p.Now)
	if err := repo.Create(ctx, p.A.Scope, testFences, article, evts); err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(ctx, p.A.Scope, testFences, article, evts); !errors.Is(err, application.ErrAlreadyExists) {
		t.Fatalf("a second create of version 1 = %v, want ErrAlreadyExists", err)
	}
	expected := article.Version()
	submitted, err := article.SubmitForReview(mustActor(t, "editor-a"), expected, p.Now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, p.A.Scope, testFences, article, expected, submitted); err != nil {
		t.Fatal(err)
	}
	before := repo.Rows()
	if err := repo.Save(ctx, p.A.Scope, testFences, article, expected, submitted); !errors.Is(err, application.ErrVersionConflict) {
		t.Fatalf("a second commit of version 2 = %v, want ErrVersionConflict", err)
	}
	if after := repo.Rows(); strings.Join(after, ";") != strings.Join(before, ";") {
		t.Errorf("a refused commit changed the rows:\n%v\n%v", before, after)
	}
	// An event announcing a version the commit did not make has no row to
	// be written to.
	if err := repo.Save(ctx, p.A.Scope, testFences, article, article.Version(), submitted); !errors.Is(err, outbound.ErrIncompleteChange) {
		t.Errorf("an event of an earlier version = %v, want ErrIncompleteChange", err)
	}
}

// Every event of a commit gets a row, numbered within its version in the
// order the aggregate produced them; a row that crosses carries its message
// and the pending attributes, and one that stays local carries neither.
func TestOutboxRowsRenderTheirEventAndOnlyCataloguedFactsPend(t *testing.T) {
	p := tenanttest.Paired(t)
	article, evts := normalized(t, p.A.Scope, articleARaw, p.Now)
	model, err := domain.ModelProvenance("bedrock", "claude-x", "summarise")
	if err != nil {
		t.Fatal(err)
	}
	proposed, err := article.ProposeEnrichment(model, "Name the four provinces.", article.Version(), p.Now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := outbound.ToOutboxRecords(p.A.Scope, testCell(t), testFences, article, 0, append(evts, proposed...))
	if err != nil {
		t.Fatalf("ToOutboxRecords: %v", err)
	}
	if len(rows) != 2 || rows[0].SK != "OUTBOX#V#00000000000000000001#000" || rows[1].SK != "OUTBOX#V#00000000000000000002#000" {
		t.Fatalf("rows = %+v", rows)
	}
	drafted, proposal := rows[0], rows[1]
	if !drafted.Pending() || drafted.Message == "" || drafted.NextAttemptAt == "" {
		t.Fatal("EVT-CNT-001 did not pend")
	}
	if proposal.Pending() || proposal.Message != "" || proposal.Event.Proposal != "Name the four provinces." {
		t.Fatalf("a local proposal pends or lost its text: %+v", proposal)
	}
	env, err := events.Decode([]byte(drafted.Message))
	if err != nil {
		t.Fatalf("the stored message does not decode: %v", err)
	}
	if env.EventType != events.ArticleNormalized || env.EventId != drafted.EventId ||
		env.Routing.ProducerCellId != tenanttest.CellPrimary ||
		env.Authority.Epoch != testFences.Authority || env.Scope.TenantEpoch != testFences.Lifecycle {
		t.Errorf("the message was not rendered from the commit's cell and fences: %+v", env)
	}
	payload, err := events.DecodePayload[events.ArticleNormalizedV1](env)
	if err != nil || payload.ArticleId != articleARaw {
		t.Errorf("payload = %+v, %v", payload, err)
	}

	// Two events of one version are two ordinals, in order.
	twice := []domain.Event{evts[0], evts[0]}
	both, err := outbound.ToOutboxRecords(p.A.Scope, testCell(t), testFences, article, 0, twice)
	if err != nil {
		t.Fatal(err)
	}
	if both[0].SK != "OUTBOX#V#00000000000000000001#000" || both[1].SK != "OUTBOX#V#00000000000000000001#001" || both[0].EventId == both[1].EventId {
		t.Errorf("ordinals within one version: %s (%s), %s (%s)", both[0].SK, both[0].EventId, both[1].SK, both[1].EventId)
	}
	if _, err := outbound.ToOutboxRecords(p.A.Scope, testCell(t), testFences, article, 0, []domain.Event{nil}); err == nil {
		t.Error("a nil event was mapped")
	}
}

// The event id is derived from the row, so a reconstruction yields the same
// one; it is opaque, and the same row in two tenants carries the same id.
func TestEventIdsAreDerivedFromTheRow(t *testing.T) {
	id := mustArticleId(t, articleARaw)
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
		version domain.Version
		ordinal int
	}{{0, 0}, {1, -1}, {1, 1000}} {
		if _, err := outbound.EventIdFor(id, bad.version, bad.ordinal); err == nil {
			t.Errorf("an event id was derived for version %d ordinal %d", bad.version, bad.ordinal)
		}
	}
	if _, err := outbound.EventIdFor(domain.ArticleId{}, 1, 0); err == nil {
		t.Error("an event id was derived for no article")
	}
}

// NFR-CAP-001 and ADR-0004 clause 12: a fact whose message would exceed the
// 64 KiB event contract budget is refused at commit, and nothing is written.
func TestAMessageOverTheEventContractBudgetIsRefusedAtCommit(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := newRepo(t)
	ctx := context.Background()
	article, evts := normalized(t, p.A.Scope, articleARaw, p.Now)
	if err := repo.Create(ctx, p.A.Scope, testFences, article, evts); err != nil {
		t.Fatal(err)
	}
	expected := article.Version()
	submitted, err := article.SubmitForReview(mustActor(t, "editor-a"), expected, p.Now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, p.A.Scope, testFences, article, expected, submitted); err != nil {
		t.Fatal(err)
	}
	expected = article.Version()
	rejected, err := article.Reject(mustActor(t, "chief-3"), strings.Repeat("r", outbound.MaxMessageBytes), expected, p.Now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	before := repo.Rows()
	if err := repo.Save(ctx, p.A.Scope, testFences, article, expected, rejected); !errors.Is(err, outbound.ErrOverBudget) {
		t.Fatalf("an oversized fact = %v, want ErrOverBudget", err)
	}
	if after := repo.Rows(); len(after) != len(before) {
		t.Errorf("a refused commit left %d rows, had %d", len(after), len(before))
	}
}

// --- the pending index and the relay ------------------------------------------------

// Phase 4 fixture: the relay finds Tenant A's pending facts through the
// sparse index, reloads each under Tenant A's scope, and reads no Tenant B
// row doing it. Tenant A and Tenant B share the article id, so every event id
// and every sort key but the tenant is identical: only scope separates them.
func TestTenantIsolationTheRelayFindsATenantsPendingFactsThroughTheIndexOnly(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := newRepo(t)
	ctx := context.Background()
	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		article, evts := normalized(t, who.Scope, articleARaw, p.Now)
		if err := repo.Create(ctx, who.Scope, testFences, article, evts); err != nil {
			t.Fatal(err)
		}
	}
	// The index is cell routing: both tenants' entries share its partition,
	// each naming its own tenant.
	index := repo.PendingIndexRows()
	if len(index) != 2 {
		t.Fatalf("pending index = %v", index)
	}
	for _, row := range index {
		if !strings.HasPrefix(row, "CELL#"+tenanttest.CellPrimary+"#OUTBOX#2026-09-12#000 | ") {
			t.Errorf("pending entry %q is not in the cell's day partition", row)
		}
	}

	repo.ResetReads()
	sent := relayFor(t, repo, p.A.Tenant, p.Now)
	if len(sent) != 1 || sent[0].Envelope.Scope.TenantId != p.A.Tenant.String() || sent[0].Envelope.EventType != events.ArticleNormalized {
		t.Fatalf("the relay for tenant A sent %+v", sent)
	}
	for _, read := range repo.Reads() {
		if read.Index {
			continue
		}
		if !strings.HasPrefix(read.PK, "TENANT#"+tenanttest.TenantARaw+"#") {
			t.Errorf("the relay for tenant A read base item %s", read)
		}
	}

	// After dispatch Tenant A's fact is no longer pending; Tenant B's is.
	remaining := allPending(t, repo, p.Now)
	if len(remaining) != 1 || !remaining[0].Tenant.Equal(p.B.Tenant) {
		t.Fatalf("pending after tenant A's relay = %+v", remaining)
	}
	for _, row := range repo.PendingIndexRows() {
		if strings.Contains(row, tenanttest.TenantARaw) {
			t.Errorf("a dispatched row is still indexed: %s", row)
		}
	}

	// Tenant A's key presented under Tenant B's scope addresses Tenant B's own
	// row, never Tenant A's; the platform and unset scopes address nothing.
	key := remaining[0].Key
	msg, err := repo.LoadPending(ctx, p.B.Scope, key)
	if err != nil || msg.Envelope.Scope.TenantId != p.B.Tenant.String() {
		t.Fatalf("tenant B's reload = %+v, %v", msg.Envelope.Scope, err)
	}
	if _, err := repo.LoadPending(ctx, p.A.Scope, key); !errors.Is(err, outbound.ErrNotPending) {
		t.Errorf("tenant A's dispatched row reloads as %v, want ErrNotPending", err)
	}
	if _, err := repo.LoadPending(ctx, p.Platform.Scope, key); err == nil {
		t.Error("the platform scope reloaded a tenant outbox row")
	}
	if err := repo.MarkDispatched(ctx, p.Platform.Scope, key); err == nil {
		t.Error("the platform scope dispatched a tenant outbox row")
	}
	if _, err := repo.LoadPending(ctx, sk.DataScope{}, key); !errors.Is(err, outbound.ErrUnscoped) {
		t.Errorf("an unscoped reload = %v, want ErrUnscoped", err)
	}
}

// Phase 4 fixture: a dispatch of a row that is no longer pending is a
// conflict, not a second send. A relay that lost the race reloads nothing to
// send, and a row that never carried a message cannot be dispatched at all.
func TestADispatchOfARowNoLongerPendingIsAConflictNotASecondSend(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := newRepo(t)
	ctx := context.Background()
	article, evts := normalized(t, p.A.Scope, articleARaw, p.Now)
	if err := repo.Create(ctx, p.A.Scope, testFences, article, evts); err != nil {
		t.Fatal(err)
	}
	model, _ := domain.ModelProvenance("bedrock", "claude-x", "summarise")
	expected := article.Version()
	proposed, err := article.ProposeEnrichment(model, "A summary.", expected, p.Now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, p.A.Scope, testFences, article, expected, proposed); err != nil {
		t.Fatal(err)
	}

	facts := allPending(t, repo, p.Now)
	if len(facts) != 1 {
		t.Fatalf("pending = %+v; the local proposal must not pend", facts)
	}
	fact := facts[0]
	first, err := repo.LoadPending(ctx, fact.Scope(), fact.Key)
	if err != nil {
		t.Fatal(err)
	}
	// A second relay read the same entry before the first marked it.
	second, err := repo.LoadPending(ctx, fact.Scope(), fact.Key)
	if err != nil {
		t.Fatal(err)
	}
	if string(first.Encoded) != string(second.Encoded) {
		t.Fatal("two reloads of one row returned different bytes; the message is not decided by the commit")
	}
	if err := repo.MarkDispatched(ctx, fact.Scope(), fact.Key); err != nil {
		t.Fatalf("the first dispatch: %v", err)
	}
	if err := repo.MarkDispatched(ctx, fact.Scope(), fact.Key); !errors.Is(err, outbound.ErrNotPending) {
		t.Fatalf("the second dispatch = %v, want ErrNotPending", err)
	}
	if _, err := repo.LoadPending(ctx, fact.Scope(), fact.Key); !errors.Is(err, outbound.ErrNotPending) {
		t.Fatalf("a reload after dispatch = %v, want ErrNotPending, so nothing is sent twice by this relay", err)
	}
	if got := allPending(t, repo, p.Now); len(got) != 0 {
		t.Fatalf("pending after dispatch = %+v", got)
	}
	local := mustOutboxKey(t, article.Id(), 2, 0)
	if err := repo.MarkDispatched(ctx, p.A.Scope, local); !errors.Is(err, outbound.ErrNotPending) {
		t.Errorf("dispatching a local row = %v, want ErrNotPending", err)
	}
	if _, err := repo.LoadPending(ctx, p.A.Scope, mustOutboxKey(t, article.Id(), 9, 0)); !errors.Is(err, application.ErrNotFound) {
		t.Errorf("reloading a row that does not exist = %v, want ErrNotFound", err)
	}
	if err := repo.MarkDispatched(ctx, p.A.Scope, mustOutboxKey(t, article.Id(), 9, 0)); !errors.Is(err, application.ErrNotFound) {
		t.Errorf("dispatching a row that does not exist = %v, want ErrNotFound", err)
	}
	// The dispatched row is still the record of what was committed.
	rows, err := repo.OutboxOf(ctx, p.A.Scope, article.Id())
	if err != nil || len(rows) != 2 || rows[0].Message == "" || rows[0].Pending() {
		t.Errorf("rows after dispatch = %+v, %v", rows, err)
	}
}

// The index is read a bounded page at a time in due order, and a cursor this
// index did not issue is refused.
func TestThePendingIndexPagesInDueOrderAndRefusesAForeignCursor(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := newRepo(t)
	ctx := context.Background()
	ids := []string{"art_2m9q4x7k3b8vn5htgpr61z", "art_3m9q4x7k3b8vn5htgpr61z", "art_4m9q4x7k3b8vn5htgpr61z"}
	for i, raw := range ids {
		article, evts := normalized(t, p.A.Scope, raw, p.Now.Add(time.Duration(len(ids)-i)*time.Second))
		if err := repo.Create(ctx, p.A.Scope, testFences, article, evts); err != nil {
			t.Fatal(err)
		}
	}
	facts := allPending(t, repo, p.Now)
	if len(facts) != len(ids) {
		t.Fatalf("paged %d facts, want %d", len(facts), len(ids))
	}
	for i := 1; i < len(facts); i++ {
		if facts[i].NextAttempt.Before(facts[i-1].NextAttempt) {
			t.Errorf("fact %d is due before fact %d", i, i-1)
		}
	}
	if facts[0].Key.ArticleId().String() != ids[len(ids)-1] {
		t.Errorf("the first fact due is %s", facts[0].Key.ArticleId())
	}
	bucket, _ := outbound.PendingOutboxBucket(p.Now)
	shards, _ := outbound.PendingOutboxShards()
	for _, cursor := range []string{"not-a-key", "UPDATED#2026-09-12T08:00:30.000000000Z#ARTICLE#" + articleARaw} {
		if _, err := repo.PendingOutbox(ctx, outbound.PendingPageRequest{Bucket: bucket, Shard: shards[0], After: cursor}); !errors.Is(err, application.ErrInvalidCommand) {
			t.Errorf("cursor %q = %v, want ErrInvalidCommand", cursor, err)
		}
	}
	if _, err := repo.PendingOutbox(ctx, outbound.PendingPageRequest{Shard: shards[0]}); err == nil {
		t.Error("a page with no time bucket was read")
	}
	if _, err := repo.PendingOutbox(ctx, outbound.PendingPageRequest{Bucket: bucket}); err == nil {
		t.Error("a page with no shard was read")
	}
	next, _ := bucket.Next()
	if page, err := repo.PendingOutbox(ctx, outbound.PendingPageRequest{Bucket: next, Shard: shards[0]}); err != nil || len(page.Facts) != 0 {
		t.Errorf("the next day's partition = %+v, %v", page, err)
	}
}

// --- the inbox ------------------------------------------------------------------------

// Phase 4 fixture: a redelivered fact is claimed once and its effect applied
// once; identical message ids in Tenant A and Tenant B are independent claims;
// the platform scope has no inbox here.
func TestTenantIsolationARedeliveredFactIsClaimedOnceAndAppliedOnce(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := newRepo(t)
	ctx := context.Background()
	claim := mustClaim(t, "evt_2m9q4x7k3b8vn5htgpr61z")

	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		article, evts := normalized(t, who.Scope, articleARaw, p.Now)
		if err := repo.CreateWithClaim(ctx, who.Scope, testFences, claim, article, evts); err != nil {
			t.Fatalf("%s: the first delivery: %v", who.Name, err)
		}
	}
	before := repo.Rows()
	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		article, evts := normalized(t, who.Scope, articleARaw, p.Now)
		if err := repo.CreateWithClaim(ctx, who.Scope, testFences, claim, article, evts); !errors.Is(err, application.ErrAlreadyConsumed) {
			t.Fatalf("%s: the redelivery = %v, want ErrAlreadyConsumed", who.Name, err)
		}
	}
	if after := repo.Rows(); strings.Join(after, ";") != strings.Join(before, ";") {
		t.Fatalf("a redelivery wrote:\n%v\n%v", before, after)
	}

	// One claim per tenant, each in its own tenant's partition, and each in
	// its own tenant's inventory.
	var claims []string
	for _, row := range before {
		if strings.Contains(row, "#INBOX#") {
			claims = append(claims, row)
		}
	}
	want := []string{
		"TENANT#" + tenanttest.TenantARaw + "#INBOX#CONTENT_NORMALIZER#FACT#evt_2m9q4x7k3b8vn5htgpr61z | META",
		"TENANT#" + tenanttest.TenantBRaw + "#INBOX#CONTENT_NORMALIZER#FACT#evt_2m9q4x7k3b8vn5htgpr61z | META",
	}
	if strings.Join(claims, ";") != strings.Join(want, ";") {
		t.Fatalf("claims = %v, want %v", claims, want)
	}
	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		entries, err := repo.Inventory(ctx, who.Scope)
		if err != nil {
			t.Fatal(err)
		}
		found := 0
		for _, e := range entries {
			if strings.Contains(e.PK, "#INBOX#") {
				found++
				if !strings.HasPrefix(e.PK, "TENANT#"+who.Tenant.String()+"#") {
					t.Errorf("%s's inventory lists %s", who.Name, e.PK)
				}
			}
		}
		if found != 1 {
			t.Errorf("%s's inventory lists %d claims, want 1", who.Name, found)
		}
	}

	// The platform scope and an unset scope claim nothing.
	article, evts := normalized(t, p.A.Scope, "art_3m9q4x7k3b8vn5htgpr61z", p.Now)
	if err := repo.CreateWithClaim(ctx, p.Platform.Scope, testFences, mustClaim(t, "evt_other"), article, evts); err == nil {
		t.Error("the platform scope claimed a message")
	}
	if err := repo.CreateWithClaim(ctx, sk.DataScope{}, testFences, mustClaim(t, "evt_other"), article, evts); !errors.Is(err, outbound.ErrUnscoped) {
		t.Errorf("an unscoped claim = %v, want ErrUnscoped", err)
	}
	if err := repo.CreateWithClaim(ctx, p.A.Scope, testFences, application.InboxClaim{}, article, evts); err == nil {
		t.Error("a claimed create with no claim was accepted")
	}
	if _, err := outbound.InboxPartitionKey(p.A.Scope, mustClaim(t, "evt#1")); err == nil {
		t.Error("a message id carrying a separator became a key")
	}
}

// A claim is written only with its effect. A new message whose article
// already exists writes neither, so the claim never records an effect that
// did not happen.
func TestAClaimIsWrittenOnlyWithItsEffect(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := newRepo(t)
	ctx := context.Background()
	article, evts := normalized(t, p.A.Scope, articleARaw, p.Now)
	if err := repo.CreateWithClaim(ctx, p.A.Scope, testFences, mustClaim(t, "evt_one"), article, evts); err != nil {
		t.Fatal(err)
	}
	before := repo.Rows()
	if err := repo.CreateWithClaim(ctx, p.A.Scope, testFences, mustClaim(t, "evt_two"), article, evts); !errors.Is(err, application.ErrAlreadyExists) {
		t.Fatalf("a new message for an existing article = %v, want ErrAlreadyExists", err)
	}
	if after := repo.Rows(); strings.Join(after, ";") != strings.Join(before, ";") {
		t.Fatalf("a refused effect left a claim:\n%v\n%v", before, after)
	}
}

// --- the size budget -------------------------------------------------------------------

// Phase 4 maximum-size fixture (NFR-CAP-001, ADR-0003 clause 7): an outbox row
// carrying an enrichment proposal at domain.MaxProposalBytes stays within the
// 262,144-byte item budget together with the largest integration message a
// row may carry. The proposal is chosen so JSON escapes every byte sixfold,
// which is the worst rendering the row can have.
func TestMaximumSizeOutboxRowStaysWithinTheItemBudget(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := newRepo(t)
	ctx := context.Background()
	article, evts := normalized(t, p.A.Scope, articleARaw, p.Now)
	if err := repo.Create(ctx, p.A.Scope, testFences, article, evts); err != nil {
		t.Fatal(err)
	}
	model, err := domain.ModelProvenance(strings.Repeat("p", domain.MaxModelProviderBytes),
		strings.Repeat("m", domain.MaxModelNameBytes), strings.Repeat("o", domain.MaxModelModeBytes))
	if err != nil {
		t.Fatal(err)
	}
	proposal := strings.Repeat("\x01", domain.MaxProposalBytes)
	expected := article.Version()
	proposed, err := article.ProposeEnrichment(model, proposal, expected, p.Now.Add(time.Minute))
	if err != nil {
		t.Fatalf("a proposal at the bound was refused: %v", err)
	}
	if err := repo.Save(ctx, p.A.Scope, testFences, article, expected, proposed); err != nil {
		t.Fatalf("Save at the maximum size: %v", err)
	}
	rows, err := repo.OutboxOf(ctx, p.A.Scope, article.Id())
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows = %d, %v", len(rows), err)
	}
	row := rows[1]
	if row.Event.Proposal != proposal {
		t.Fatal("the stored proposal is not the one proposed")
	}
	encoded, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	attribute := outbound.ItemBytes(row)
	t.Logf("maximum proposal row: %d attribute bytes, %d JSON bytes; with the largest message %d attribute bytes; budget %d",
		attribute, len(encoded), attribute+outbound.MaxMessageBytes, outbound.MaxItemBytes)
	if len(encoded) > outbound.MaxItemBytes {
		t.Errorf("the row renders to %d JSON bytes, over the %d-byte budget", len(encoded), outbound.MaxItemBytes)
	}
	if len(encoded) < 6*domain.MaxProposalBytes {
		t.Errorf("the fixture is not at its worst rendering: %d JSON bytes", len(encoded))
	}
	// The same row carrying the largest message a commit admits, as DynamoDB
	// counts it: every attribute's name plus its UTF-8 bytes.
	withMessage := row
	withMessage.Message = strings.Repeat("m", outbound.MaxMessageBytes)
	if n := outbound.ItemBytes(withMessage); n > outbound.MaxItemBytes {
		t.Errorf("a maximum proposal row with the largest message is %d bytes, over the %d-byte budget", n, outbound.MaxItemBytes)
	}
}
