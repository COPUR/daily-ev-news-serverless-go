package outbound

import (
	"errors"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

const tableArticle = "art_2m9q4x7k3b8vn5htgpr61z"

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
	store := NewStore()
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
	store := NewStore()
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
