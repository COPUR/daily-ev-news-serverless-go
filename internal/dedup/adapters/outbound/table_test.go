package outbound

import (
	"context"
	"errors"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

const tableArticle = "art_2m9q4x7k3b8vn5htgpr61z"

func testStore(t *testing.T) *Store {
	t.Helper()
	cell, err := keygrammar.ParseCellId(tenanttest.CellPrimary)
	if err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(cell)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func pointerItem(t *testing.T, scopeOf tenanttest.Fixture, revision uint64) item {
	t.Helper()
	pk, err := ArticleKey(scopeOf.Scope, tableArticle)
	if err != nil {
		t.Fatal(err)
	}
	it, err := newItem(scopeOf.Scope, pk, keygrammar.Meta())
	if err != nil {
		t.Fatal(err)
	}
	it.pointer = &pointerRecord{TenantId: scopeOf.Tenant.String(), ArticleId: tableArticle, Revision: revision}
	return it
}

// TestTenantIsolationOneTransactionNeverWritesTwoScopes models ADR-0003
// clause 7 in the store itself: a transaction that stages an item of Tenant
// B beside Tenant A's is refused whole, as is one that touches an item
// twice, and a refused transaction leaves the table as it was.
func TestTenantIsolationOneTransactionNeverWritesTwoScopes(t *testing.T) {
	p := tenanttest.Paired(t)
	store := testStore(t)
	mine, theirs := pointerItem(t, p.A, 1), pointerItem(t, p.B, 1)

	for name, writes := range map[string][]write{
		"two scopes":          {put(mine, nil), put(theirs, nil)},
		"one item twice":      {put(mine, nil), remove(mine, nil)},
		"a foreign item only": {put(theirs, nil)},
	} {
		if err := store.transact(p.A.Scope, writes); !errors.Is(err, ErrUnscoped) {
			t.Errorf("a transaction with %s returned %v, want a key refusal", name, err)
		}
	}
	if len(store.items) != 0 {
		t.Errorf("a refused transaction left %d items", len(store.items))
	}
}

// The pointer condition turns a concurrent move of the pointer into a
// retryable conflict, never a second current candidate.
func TestThePointerConditionRefusesAPointerThatMoved(t *testing.T) {
	p := tenanttest.Paired(t)
	store := testStore(t)
	if err := store.transact(p.A.Scope, []write{put(pointerItem(t, p.A, 2), pointerAt(0))}); err != nil {
		t.Fatal(err)
	}
	for name, held := range map[string]uint64{"read as absent": 0, "read at an older revision": 1} {
		err := store.transact(p.A.Scope, []write{put(pointerItem(t, p.A, 3), pointerAt(held))})
		if !errors.Is(err, application.ErrVersionConflict) {
			t.Errorf("a pointer %s was overwritten: %v", name, err)
		}
	}
	if got := store.items[itemKey(pointerItem(t, p.A, 2).pk, "META")].pointer.Revision; got != 2 {
		t.Errorf("the pointer moved to revision %d", got)
	}
}

// The outbox row condition holds on its own: a commit whose run condition
// passes still loses to an outbox row already stored under the version it
// would write, and writes nothing. A second commit of one aggregate version is
// refused by the row's own attribute_not_exists, whatever META says.
func TestAnExistingOutboxRowRefusesTheCommitThatWouldRewriteIt(t *testing.T) {
	p := tenanttest.Paired(t)
	store := testStore(t)
	ctx := context.Background()
	id, err := domain.ParseRunId("drn_4k7m2q9x3b8vn5htgpr61z")
	if err != nil {
		t.Fatal(err)
	}
	threshold, _ := domain.NewThreshold(domain.DefaultThresholdBits)
	run, accepted, err := domain.AcceptRun(p.A.Scope, id, threshold, p.Now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Runs().Create(ctx, p.A.Scope, sk.Epochs{}, run, accepted); err != nil {
		t.Fatal(err)
	}
	started, err := run.Start(0, p.Now)
	if err != nil {
		t.Fatal(err)
	}
	planted, err := store.stageOutbox(p.A.Scope, sk.Epochs{}, []aggregateWrite{runWrite(run, 1)}, started)
	if err != nil || len(planted) != 1 {
		t.Fatalf("staging the planted row: %d, %v", len(planted), err)
	}
	store.items[itemKey(planted[0].pk, planted[0].sk)] = *planted[0].put
	before := len(store.items)

	if err := store.Runs().Save(ctx, p.A.Scope, sk.Epochs{}, run, 1, started); !errors.Is(err, application.ErrAlreadyExists) {
		t.Fatalf("a commit over an existing outbox row = %v, want ErrAlreadyExists", err)
	}
	if got := len(store.items); got != before {
		t.Errorf("a refused commit changed the table from %d to %d items", before, got)
	}
	stored, err := store.Runs().Load(ctx, p.A.Scope, id)
	if err != nil || stored.Version() != 1 {
		t.Errorf("the run moved to version %d: %v", stored.Version(), err)
	}
}

// A claim is written only with its effect. When the offer it belongs to is
// refused, here because another delivery moved the pointer between the read
// and the write, the claim is refused with it, so a retry of the same message
// is still applied rather than suppressed.
func TestAClaimIsWrittenOnlyWithItsEffect(t *testing.T) {
	p := tenanttest.Paired(t)
	store := testStore(t)
	claim, err := application.NewInboxClaim(application.ConsumerArticleProjector, "evt_one")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.transact(p.A.Scope, []write{put(pointerItem(t, p.A, 2), pointerAt(0))}); err != nil {
		t.Fatal(err)
	}
	claimed, err := claimItem(p.A.Scope, claim, tableArticle, 3, ClaimOffered)
	if err != nil {
		t.Fatal(err)
	}
	// The offer read the pointer at revision 1; it has moved to 2 since.
	err = store.transact(p.A.Scope, []write{put(claimed, unclaimed), put(pointerItem(t, p.A, 3), pointerAt(1))})
	if !errors.Is(err, application.ErrVersionConflict) {
		t.Fatalf("a stale offer = %v, want ErrVersionConflict", err)
	}
	if _, stored := store.items[itemKey(claimed.pk, claimed.sk)]; stored {
		t.Error("a refused offer left its claim behind")
	}
	// The retry lands, claim and all.
	if err := store.transact(p.A.Scope, []write{put(claimed, unclaimed), put(pointerItem(t, p.A, 3), pointerAt(2))}); err != nil {
		t.Fatalf("the retried offer: %v", err)
	}
	if _, stored := store.items[itemKey(claimed.pk, claimed.sk)]; !stored {
		t.Error("the retried offer stored no claim")
	}
}
