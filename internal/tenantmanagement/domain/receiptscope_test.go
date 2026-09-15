package domain

import (
	"errors"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	tt "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// A receipt is issued by one tenant's journal and fences one tenant's gate.
// Without a scope on the receipt itself, a receipt from Tenant B at a high
// enough sequence would open Tenant A's gate: the sequence check alone cannot
// tell them apart, because the two journals count independently.
func TestTenantIsolationAReceiptFromAnotherTenantDoesNotOpenAGate(t *testing.T) {
	t.Parallel()
	scopeA, scopeB := scopeOf(t, tt.TenantA()), scopeOf(t, tt.TenantB())

	// Tenant A's account, waiting at its lifecycle gate.
	accountA, err := ProvisionAccount(scopeA, mustEligibility(t, "eu-central-1"))
	if err != nil {
		t.Fatal(err)
	}
	activeA, err := accountA.Activate()
	if err != nil {
		t.Fatal(err)
	}
	pendingA, err := activeA.RequestSuspension()
	if err != nil {
		t.Fatal(err)
	}

	// Tenant B's journal issues a receipt of exactly the right kind.
	journalB, err := OpenRecoveryJournal(scopeB)
	if err != nil {
		t.Fatal(err)
	}
	_, _, foreign, err := journalB.IssueReceipt(TransitionLifecycle, "acc_0000000000000001", ReceiptLifecycleStartFence)
	if err != nil {
		t.Fatal(err)
	}
	if !foreign.Scope().Equal(scopeB) {
		t.Fatal("a receipt carries the scope of the journal that issued it")
	}

	if _, err := pendingA.ApplyLifecycleStartFence(foreign); !errors.Is(err, ErrReceiptScopeMismatch) {
		t.Fatalf("want ErrReceiptScopeMismatch, got %v", err)
	}

	// Tenant A's own journal opens it.
	journalA, err := OpenRecoveryJournal(scopeA)
	if err != nil {
		t.Fatal(err)
	}
	_, _, own, err := journalA.IssueReceipt(TransitionLifecycle, "acc_0000000000000001", ReceiptLifecycleStartFence)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pendingA.ApplyLifecycleStartFence(own); err != nil {
		t.Fatalf("the tenant's own receipt must open its gate, got %v", err)
	}
}

// The same rule on the placement fence: a placement receipt is one tenant's.
func TestTenantIsolationAForeignReceiptDoesNotOpenAPlacementFence(t *testing.T) {
	t.Parallel()
	scopeA, scopeB := scopeOf(t, tt.TenantA()), scopeOf(t, tt.TenantB())

	placement, err := PlaceTenant(scopeA, "cell-01", mustRegion(t, "eu-central-1"))
	if err != nil {
		t.Fatal(err)
	}
	fencing, err := placement.BeginPlacementChange("cell-02", mustRegion(t, "eu-west-1"))
	if err != nil {
		t.Fatal(err)
	}

	journalB, err := OpenRecoveryJournal(scopeB)
	if err != nil {
		t.Fatal(err)
	}
	_, _, foreign, err := journalB.IssueReceipt(TransitionPlacement, "plc_0000000000000001", ReceiptPlacementStartFence)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fencing.ApplyPlacementStartFence(foreign); !errors.Is(err, ErrReceiptScopeMismatch) {
		t.Fatalf("want ErrReceiptScopeMismatch, got %v", err)
	}

	journalA, err := OpenRecoveryJournal(scopeA)
	if err != nil {
		t.Fatal(err)
	}
	_, _, own, err := journalA.IssueReceipt(TransitionPlacement, "plc_0000000000000001", ReceiptPlacementStartFence)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fencing.ApplyPlacementStartFence(own); err != nil {
		t.Fatalf("the tenant's own receipt must open its fence, got %v", err)
	}
}

// A receipt cannot be built without a scope at all, so there is no way to
// construct one that fits every tenant.
func TestNewSecurityReceiptRequiresAScope(t *testing.T) {
	t.Parallel()
	if _, err := NewSecurityReceipt(sk.DataScope{}, ReceiptLifecycleStartFence, 1, "rcp_1"); !errors.Is(err, sk.ErrScopeMissing) {
		t.Fatalf("want ErrInvalidScope, got %v", err)
	}
	receipt, err := NewSecurityReceipt(scopeOf(t, tt.TenantA()), ReceiptLifecycleStartFence, 1, "rcp_1")
	if err != nil {
		t.Fatal(err)
	}
	if !receipt.Scope().Equal(scopeOf(t, tt.TenantA())) {
		t.Fatal("the receipt carries the scope it was issued in")
	}
	// The kernel's scope is a struct, so "no scope" is the unset scope
	// rather than a nil interface. It has to fail Validate, or a zero
	// receipt would carry something a caller could present.
	if err := (SecurityReceipt{}).Scope().Validate(); err == nil {
		t.Fatal("the zero receipt holds no usable scope")
	}
}
