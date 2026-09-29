package outbound

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	kg "github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/memtable"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/memtable/memtabletest"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// What the store inherits from memtable (data key design slice DKP-20): the
// item budget of ADR-0003 clause 7 and the all-or-nothing commit that stands
// in for one TransactWriteItems across tables and scopes.

// tables is every item of every namespace, so two readings compare.
func tables(t *testing.T, store *MemoryStore) map[string][]memtabletest.Item {
	t.Helper()
	store.mu.RLock()
	defer store.mu.RUnlock()
	return map[string][]memtabletest.Item{
		"orch":   memtabletest.Items(t, store.orch.table),
		"auth":   memtabletest.Items(t, store.auth.table),
		"ledger": memtabletest.Items(t, store.ledger.table),
	}
}

// A subject, a service and a command family are kept verbatim in their
// records (#59), so free text can grow an item past the 256 KiB budget
// (NFR-CAP-001). The store refuses such an item as it is written, for Tenant A
// and for Tenant B, and writes nothing; one just inside the budget is stored.
// The hand-rolled table this replaces measured nothing and accepted both.
func TestTenantIsolationAnItemOverTheBudgetIsRefusedAndWritesNothing(t *testing.T) {
	p := tenanttest.Paired(t)
	store := NewMemoryStore()
	seed(t, store, p.A.Scope)
	seed(t, store, p.B.Scope)
	ctx := context.Background()
	grants, err := sk.NewGrantSet(tenanttest.FullGrants...)
	mustOK(t, err)
	oversized := strings.Repeat("s", memtable.MaxItemBytes)

	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		before := tables(t, store)
		membership, err := domain.GrantMembership(f.Scope, oversized, grants)
		mustOK(t, err)
		if err := store.MembershipAdministration().Create(ctx, f.Scope, membership); !errors.Is(err, memtable.ErrItemTooLarge) {
			t.Errorf("%s: an oversized membership = %v, want ErrItemTooLarge", f.Name, err)
		}
		if err := store.Allow(f.Scope, sk.ServiceScheduler, oversized); !errors.Is(err, memtable.ErrItemTooLarge) {
			t.Errorf("%s: an oversized service grant = %v, want ErrItemTooLarge", f.Name, err)
		}
		if !reflect.DeepEqual(before, tables(t, store)) {
			t.Errorf("%s: a refused oversized item changed the store", f.Name)
		}
		if _, err := store.Memberships().Load(ctx, f.Scope, oversized); !errors.Is(err, application.ErrNotFound) {
			t.Errorf("%s: the oversized subject reads back: %v", f.Name, err)
		}

		fits := strings.Repeat("f", memtable.MaxItemBytes/2)
		mustOK(t, store.Allow(f.Scope, sk.ServiceScheduler, fits))
		if allowed, err := store.Allowlist().Allows(ctx, f.Scope, sk.ServiceScheduler, fits); !allowed || err != nil {
			t.Errorf("%s: a family inside the budget: %v %v, want allowed", f.Name, allowed, err)
		}
	}
}

// commit is all-or-nothing across tables and scopes. A transaction whose last
// write memtable refuses leaves every earlier write undone: a created item
// removed, a replaced item restored byte for byte with the index keys it
// carried, and nothing of Tenant B or the platform registry touched.
func TestTenantIsolationARefusedCommitUndoesEveryEarlierWrite(t *testing.T) {
	p := tenanttest.Paired(t)
	store := NewMemoryStore()
	seed(t, store, p.A.Scope)
	seed(t, store, p.B.Scope)
	before := tables(t, store)

	store.mu.Lock()
	// A new ORCH item of Tenant A, a replacement of Tenant A's stored
	// membership (so the undo must restore its listing and inventory keys),
	// and a create of Tenant A's account, which exists, so memtable refuses
	// it as the last write.
	orchKey, err := kg.TenantOrchPartition(p.A.Scope, accountType, p.A.Tenant)
	mustOK(t, err)
	created, err := store.orch.stage(orchKey, kg.Meta(), map[string]string{"state": "pending"})
	mustOK(t, err)
	grants, err := sk.NewGrantSet(tenanttest.FullGrants...)
	mustOK(t, err)
	replacement, err := domain.GrantMembership(p.A.Scope, sharedSubject, grants)
	mustOK(t, err)
	membershipPK, subject, err := membershipKey(p.A.Scope, sharedSubject)
	mustOK(t, err)
	ipk, isk, err := membershipIndexKeys(p.A.Scope, subject)
	mustOK(t, err)
	record := membershipRecordOf(replacement)
	record.Active = false
	replaced, err := store.auth.stage(membershipPK, kg.Meta(), record, memtable.Condition{}, &listingEntry{pk: ipk, sortKey: isk})
	mustOK(t, err)
	accountPK, err := accountKey(p.A.Scope)
	mustOK(t, err)
	provisioned, err := domain.ProvisionAccount(p.A.Scope, residencyOf(t))
	mustOK(t, err)
	refused, err := store.auth.stage(accountPK, kg.Meta(), accountRecordOf(provisioned), memtable.Condition{IfAbsent: true}, nil)
	mustOK(t, err)
	store.log.enabled = true
	err = commit(store.log, created, replaced, refused)
	store.log.enabled = false
	store.mu.Unlock()

	if !errors.Is(err, memtable.ErrConditionFailed) {
		t.Fatalf("the refused commit = %v, want ErrConditionFailed", err)
	}
	if writes := writesOf(store.log); len(writes) != 0 {
		t.Errorf("a refused commit logged writes %+v", writes)
	}
	if after := tables(t, store); !reflect.DeepEqual(before, after) {
		t.Errorf("a refused commit left the store changed:\nbefore %+v\nafter  %+v", before, after)
	}
	membership, err := store.Memberships().Load(context.Background(), p.A.Scope, sharedSubject)
	mustOK(t, err)
	if !membership.IsActive() {
		t.Error("the undone replacement is still visible")
	}
}
