package domain_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func enabledPolicy(t *testing.T, scope sk.DataScope) *domain.SourcePolicy {
	t.Helper()
	p := privatePolicy(t, scope)
	if _, err := p.Enable(p.Version(), t0); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	return p
}

func acceptRun(t *testing.T, policy *domain.SourcePolicy, limit uint32) *domain.AcquisitionRun {
	t.Helper()
	id, err := domain.ParseRunId(runIdRaw)
	if err != nil {
		t.Fatal(err)
	}
	run, _, err := domain.AcceptRun(id, policy, nil, limit, t0)
	if err != nil {
		t.Fatalf("AcceptRun: %v", err)
	}
	return run
}

func itemId(t *testing.T, n int) domain.RawItemId {
	t.Helper()
	// 22 lower-case Crockford characters, varying in the last position.
	raw := fmt.Sprintf("raw_%019dq%02d", 0, n)[:26]
	id, err := domain.ParseRawItemId(raw)
	if err != nil {
		t.Fatalf("item id %q: %v", raw, err)
	}
	return id
}

// The run lifecycle is the table and nothing else, including the refusal of
// every self-transition: a retried command is refused rather than absorbed.
func TestTheRunTransitionTableIsExhaustive(t *testing.T) {
	legal := map[string]bool{
		"ACCEPTED->FETCHING": true, "ACCEPTED->FAILED": true,
		"FETCHING->COMPLETED": true, "FETCHING->FAILED": true,
	}
	states := domain.AllRunStates()
	if len(states) != 4 {
		t.Fatalf("states = %d, want 4", len(states))
	}
	for _, from := range states {
		for _, to := range states {
			pair := string(from) + "->" + string(to)
			err := domain.CheckRunTransition(from, to)
			if legal[pair] != (err == nil) {
				t.Errorf("%s: legal=%v err=%v", pair, legal[pair], err)
			}
			if from == to && err == nil {
				t.Errorf("%s: a self-transition is legal, so a repeated command would be absorbed", pair)
			}
		}
	}
	for _, terminal := range []domain.RunState{domain.StateCompleted, domain.StateFailed} {
		if !terminal.IsTerminal() {
			t.Errorf("%s does not report terminal", terminal)
		}
		for _, to := range states {
			if err := domain.CheckRunTransition(terminal, to); err == nil {
				t.Errorf("%s is not terminal: it moves to %s", terminal, to)
			}
		}
	}
}

// A run inherits its scope from the policy. It is not a place a tenant is chosen.
func TestTenantIsolationARunInheritsItsScopeFromThePolicy(t *testing.T) {
	p := tenanttest.Paired(t)
	policy := enabledPolicy(t, p.A.Scope)
	run := acceptRun(t, policy, 10)
	if !run.Scope().Equal(p.A.Scope) {
		t.Fatalf("run scope = %s, want the policy's", run.Scope())
	}
	if run.Scope().Equal(p.B.Scope) {
		t.Fatal("the run is readable under another tenant's scope")
	}
}

// A disabled policy collects nothing, checked at the last point before an
// outbound request where the decision is still reversible.
func TestARunIsRefusedForADisabledPolicy(t *testing.T) {
	p := tenanttest.Paired(t)
	policy := privatePolicy(t, p.A.Scope)
	id, _ := domain.ParseRunId(runIdRaw)
	if _, _, err := domain.AcceptRun(id, policy, nil, 10, t0); !errors.Is(err, domain.ErrPolicyDisabled) {
		t.Fatalf("a disabled policy admitted a run: %v", err)
	}
}

// The batch limit is fixed when the run is accepted, so a policy change
// mid-run cannot turn a bounded read into a crawl.
func TestTheBatchLimitIsFixedAtAcceptance(t *testing.T) {
	p := tenanttest.Paired(t)
	policy := enabledPolicy(t, p.A.Scope)

	id, _ := domain.ParseRunId(runIdRaw)
	if _, _, err := domain.AcceptRun(id, policy, nil, 0, t0); !errors.Is(err, domain.ErrInvalidBatchLimit) {
		t.Errorf("an unbounded run was admitted: %v", err)
	}
	if _, _, err := domain.AcceptRun(id, policy, nil, domain.MaxBatchLimit+1, t0); !errors.Is(err, domain.ErrInvalidBatchLimit) {
		t.Errorf("a run above the ceiling was admitted: %v", err)
	}

	run := acceptRun(t, policy, 2)
	if _, err := run.Start(run.Version(), t0); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := run.AcceptItem(itemId(t, i), fmt.Sprintf("item-%d", i),
			sk.ContentHashOf([]byte(fmt.Sprintf("body %d", i))), "raw", t0, run.Version(), t0); err != nil {
			t.Fatalf("item %d: %v", i, err)
		}
	}
	_, err := run.AcceptItem(itemId(t, 2), "item-2", sk.ContentHashOf([]byte("body 2")), "raw", t0, run.Version(), t0)
	if !errors.Is(err, domain.ErrBatchLimitExceeded) {
		t.Fatalf("the run exceeded the limit fixed at acceptance: %v", err)
	}
	if run.ItemCount() != 2 {
		t.Errorf("item count = %d, want 2", run.ItemCount())
	}
}

// The same source item is never recorded twice in one run.
func TestTheSameSourceItemIsAcceptedOnce(t *testing.T) {
	p := tenanttest.Paired(t)
	run := acceptRun(t, enabledPolicy(t, p.A.Scope), 10)
	if _, err := run.Start(run.Version(), t0); err != nil {
		t.Fatal(err)
	}
	hash := sk.ContentHashOf([]byte("the same bytes"))
	if _, err := run.AcceptItem(itemId(t, 1), "item-1", hash, "raw", t0, run.Version(), t0); err != nil {
		t.Fatal(err)
	}
	if _, err := run.AcceptItem(itemId(t, 2), "item-1", hash, "raw", t0, run.Version(), t0); !errors.Is(err, domain.ErrDuplicateItem) {
		t.Fatalf("the same source item was accepted twice: %v", err)
	}
}

// A receipt without the hash of what was read is not evidence.
func TestAReceiptCarriesTheHashOfWhatWasRead(t *testing.T) {
	p := tenanttest.Paired(t)
	run := acceptRun(t, enabledPolicy(t, p.A.Scope), 10)
	if _, err := run.Start(run.Version(), t0); err != nil {
		t.Fatal(err)
	}
	if _, err := run.AcceptItem(itemId(t, 1), "item-1", sk.ContentHash{}, "raw", t0, run.Version(), t0); !errors.Is(err, domain.ErrInvalidReceipt) {
		t.Fatalf("a receipt with no content hash was accepted: %v", err)
	}
}

// Items are accepted while fetching, and a failed run keeps what it collected:
// what was read was read.
func TestAFailedRunKeepsItsReceiptsAndRecordsWhy(t *testing.T) {
	p := tenanttest.Paired(t)
	run := acceptRun(t, enabledPolicy(t, p.A.Scope), 10)

	if _, err := run.AcceptItem(itemId(t, 1), "item-1", sk.ContentHashOf([]byte("x")), "raw", t0, run.Version(), t0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Errorf("an item was accepted before the run started: %v", err)
	}
	if _, err := run.Start(run.Version(), t0); err != nil {
		t.Fatal(err)
	}
	if _, err := run.AcceptItem(itemId(t, 1), "item-1", sk.ContentHashOf([]byte("x")), "raw", t0, run.Version(), t0); err != nil {
		t.Fatal(err)
	}
	if _, err := run.Fail("", run.Version(), t0); !errors.Is(err, domain.ErrInvalidReason) {
		t.Errorf("a failure with no reason was accepted: %v", err)
	}
	if _, err := run.Fail("the source returned 503 twice", run.Version(), t0); err != nil {
		t.Fatal(err)
	}
	if run.State() != domain.StateFailed || run.ItemCount() != 1 {
		t.Errorf("state=%s items=%d; a failed run should keep what it collected", run.State(), run.ItemCount())
	}
	// Terminal means terminal.
	if _, err := run.Complete(run.Version(), t0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Errorf("a failed run was completed: %v", err)
	}
}

// The receipts handed to a caller are a copy: a run's evidence is not something
// a caller can append to.
func TestTheReceiptsAreNotAliasedToTheCaller(t *testing.T) {
	p := tenanttest.Paired(t)
	run := acceptRun(t, enabledPolicy(t, p.A.Scope), 10)
	if _, err := run.Start(run.Version(), t0); err != nil {
		t.Fatal(err)
	}
	if _, err := run.AcceptItem(itemId(t, 1), "item-1", sk.ContentHashOf([]byte("x")), "raw", t0, run.Version(), t0); err != nil {
		t.Fatal(err)
	}
	got := run.Receipts()
	got = append(got, domain.RawItemReceipt{})
	if len(run.Receipts()) != 1 || run.ItemCount() != 1 {
		t.Error("appending to the returned slice changed the run")
	}
	_ = got
}

// Rehydration refuses storage that contradicts the invariants the aggregate
// enforces in memory.
func TestRehydrateRunRefusesImpossibleStorage(t *testing.T) {
	p := tenanttest.Paired(t)
	runId, _ := domain.ParseRunId(runIdRaw)
	policyId, _ := domain.ParseSourcePolicyId(policyIdRaw)
	receipt, err := domain.RehydrateRawItemReceipt(itemId(t, 1), "item-1", sk.ContentHashOf([]byte("x")), "raw", t0)
	if err != nil {
		t.Fatal(err)
	}
	dup := []domain.RawItemReceipt{receipt, receipt}

	if _, err := domain.RehydrateRun(p.A.Scope, runId, policyId, 1, domain.StateFetching, 10, dup, "", 3, t0, t0); !errors.Is(err, domain.ErrDuplicateItem) {
		t.Errorf("storage holding the same source item twice was accepted: %v", err)
	}
	if _, err := domain.RehydrateRun(p.A.Scope, runId, policyId, 1, domain.StateFetching, 1, dup, "", 3, t0, t0); err == nil {
		t.Error("storage holding more receipts than the batch limit was accepted")
	}
	if _, err := domain.RehydrateRun(p.A.Scope, runId, policyId, 1, domain.StateFailed, 10, nil, "", 3, t0, t0); !errors.Is(err, domain.ErrInvalidReason) {
		t.Errorf("a stored failed run with no reason was accepted: %v", err)
	}
	if _, err := domain.RehydrateRun(sk.PlatformScope(), runId, policyId, 1, domain.StateFetching, 10, nil, "", 3, t0, t0); !errors.Is(err, domain.ErrInvalidScope) {
		t.Errorf("a run was rehydrated under the platform scope: %v", err)
	}
	if _, err := domain.RehydrateRun(p.A.Scope, runId, policyId, 1, "MIDWAY", 10, nil, "", 3, t0, t0); !errors.Is(err, domain.ErrUnknownState) {
		t.Errorf("an unknown state was rehydrated: %v", err)
	}
}

var _ = time.Minute
