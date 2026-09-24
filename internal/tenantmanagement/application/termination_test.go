package application

import (
	"context"
	"errors"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	tt "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// terminateCall is one terminal transaction the fake was asked for.
type terminateCall struct {
	scope    sk.DataScope
	account  domain.TenantAccount
	record   domain.TenantErasureRecord
	entry    domain.ErasureEntry
	expected uint64
}

// terminations is the terminal port, faked over the admission registry's
// accounts: it holds the reservations and records every call.
type terminations struct {
	reg          *registry
	reservations map[string]domain.TenantErasureRecord
	calls        []terminateCall
	err          error
}

func (f *terminations) Reservation(_ context.Context, scope sk.DataScope) (domain.TenantErasureRecord, error) {
	record, ok := f.reservations[scope.String()]
	if !ok {
		return domain.TenantErasureRecord{}, ErrNotFound
	}
	return record, nil
}

func (f *terminations) Terminate(_ context.Context, scope sk.DataScope, account domain.TenantAccount, record domain.TenantErasureRecord, entry domain.ErasureEntry, expected uint64) error {
	f.calls = append(f.calls, terminateCall{scope: scope, account: account, record: record, entry: entry, expected: expected})
	if f.err != nil {
		return f.err
	}
	f.reg.accounts[scope.String()] = account
	return nil
}

// awaitingTerminalIntent seeds an admissible tenant, walks its account to
// terminal_receipt_pending, and opens its reservation.
func awaitingTerminalIntent(t *testing.T, reg *registry, f *terminations, tenant sk.TenantId) sk.DataScope {
	t.Helper()
	scope := seed(t, reg, tenant, "sub-"+tenant.String())
	account := reg.accounts[scope.String()]
	steps := []func(domain.TenantAccount) (domain.TenantAccount, error){
		domain.TenantAccount.RequestSuspension,
		func(a domain.TenantAccount) (domain.TenantAccount, error) {
			return a.ApplyLifecycleStartFence(receiptFor(t, scope, domain.ReceiptLifecycleStartFence, 2))
		},
		domain.TenantAccount.BeginFinalSecurityCheck,
		func(a domain.TenantAccount) (domain.TenantAccount, error) {
			return a.ApplySecurityNegative(receiptFor(t, scope, domain.ReceiptSecurityNegative, 3))
		},
		domain.TenantAccount.RequestOffboarding,
		domain.TenantAccount.BeginFencing,
		domain.TenantAccount.AwaitErasureStartFence,
		func(a domain.TenantAccount) (domain.TenantAccount, error) {
			return a.ApplyErasureStartFence(receiptFor(t, scope, domain.ReceiptErasureStartFence, 4))
		},
		domain.TenantAccount.BeginDeletion,
		domain.TenantAccount.BeginVerification,
		domain.TenantAccount.AwaitTerminalIntent,
	}
	for _, step := range steps {
		next, err := step(account)
		if err != nil {
			t.Fatal(err)
		}
		account = next
	}
	reg.accounts[scope.String()] = account
	reservation, err := domain.ReserveErasureRecord(scope, receiptFor(t, scope, domain.ReceiptTenantBootstrap, 1))
	if err != nil {
		t.Fatal(err)
	}
	f.reservations[scope.String()] = reservation
	return scope
}

func newTermination(t *testing.T) (*TerminationService, *registry, *terminations) {
	t.Helper()
	reg := newRegistry()
	f := &terminations{reg: reg, reservations: map[string]domain.TenantErasureRecord{}}
	svc, err := NewTerminationService(accounts{reg}, f)
	if err != nil {
		t.Fatal(err)
	}
	return svc, reg, f
}

func TestNewTerminationServiceRefusesAMissingPort(t *testing.T) {
	t.Parallel()
	reg := newRegistry()
	if _, err := NewTerminationService(nil, &terminations{reg: reg}); !errors.Is(err, ErrMissingPort) {
		t.Errorf("no accounts: %v", err)
	}
	if _, err := NewTerminationService(accounts{reg}, nil); !errors.Is(err, ErrMissingPort) {
		t.Errorf("no termination: %v", err)
	}
}

// The terminal transaction tombstones the receipt's tenant and appends its
// unique tombstone, once. Tenant A reaches it; a second attempt, with a fresh
// receipt, is refused and never reaches the port; Tenant B, waiting at the
// same step, is untouched by A's receipt; and only the platform may run it.
func TestTenantIsolationTheTerminalTransactionTombstonesOnce(t *testing.T) {
	t.Parallel()
	ctx, platform := context.Background(), platformContext(t)
	svc, reg, f := newTermination(t)
	scopeA := awaitingTerminalIntent(t, reg, f, tt.TenantA())
	scopeB := awaitingTerminalIntent(t, reg, f, tt.TenantB())
	pendingA, pendingB := reg.accounts[scopeA.String()], reg.accounts[scopeB.String()]
	terminal := receiptFor(t, scopeA, domain.ReceiptErasureTerminalIntent, 5)

	if _, err := svc.ApplyErasureTerminalIntent(ctx, tt.Paired(t).A.Context, terminal, pendingA.TenantEpoch()); !errors.Is(err, ErrNotPlatformScoped) {
		t.Errorf("a tenant context: want ErrNotPlatformScoped, got %v", err)
	}
	if _, err := svc.ApplyErasureTerminalIntent(ctx, platform, terminal, pendingA.TenantEpoch()+1); !errors.Is(err, ErrVersionConflict) {
		t.Errorf("a moved epoch: want ErrVersionConflict, got %v", err)
	}
	wrongGate := receiptFor(t, scopeA, domain.ReceiptErasureStartFence, 5)
	if _, err := svc.ApplyErasureTerminalIntent(ctx, platform, wrongGate, pendingA.TenantEpoch()); !errors.Is(err, domain.ErrReceiptKindMismatch) {
		t.Errorf("another gate's receipt: want ErrReceiptKindMismatch, got %v", err)
	}
	if _, err := svc.ApplyErasureTerminalIntent(ctx, platform, domain.SecurityReceipt{}, 1); !errors.Is(err, ErrMalformedRequest) {
		t.Errorf("a zero receipt: want ErrMalformedRequest, got %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("refusals reached the port: %+v", f.calls)
	}

	tombstoned, err := svc.ApplyErasureTerminalIntent(ctx, platform, terminal, pendingA.TenantEpoch())
	if err != nil {
		t.Fatal(err)
	}
	if !tombstoned.IsTombstoned() || len(f.calls) != 1 {
		t.Fatalf("tombstoned %v after %d calls", tombstoned.State(), len(f.calls))
	}
	call := f.calls[0]
	if !call.scope.Equal(scopeA) || !call.account.IsTombstoned() || !call.record.IsTombstoned() ||
		call.entry.Kind() != domain.ErasureTombstone || call.entry.Subject() != terminal.Identity() ||
		call.entry.Sequence() != call.record.LastSequence() || call.expected != pendingA.TenantEpoch() {
		t.Fatalf("the port was handed %+v", call)
	}

	again := receiptFor(t, scopeA, domain.ReceiptErasureTerminalIntent, 6)
	if _, err := svc.ApplyErasureTerminalIntent(ctx, platform, again, tombstoned.TenantEpoch()); !errors.Is(err, ErrTenantTombstoned) {
		t.Errorf("a second terminal attempt: want ErrTenantTombstoned, got %v", err)
	}
	if len(f.calls) != 1 {
		t.Fatalf("a second terminal attempt reached the port")
	}
	if got := reg.accounts[scopeB.String()]; got.State() != pendingB.State() || got.TenantEpoch() != pendingB.TenantEpoch() {
		t.Fatalf("tenant A's terminal transaction moved tenant B to %v", got.State())
	}
}

// Every other refusal: an absent tenant, a tenant not waiting for its
// terminal intent, a tenant with no reservation or with another tenant's, and
// a port that refuses.
func TestTerminationRefusals(t *testing.T) {
	t.Parallel()
	ctx, platform := context.Background(), platformContext(t)
	scopeA := sk.TenantScope(tt.TenantA())
	terminal := receiptFor(t, scopeA, domain.ReceiptErasureTerminalIntent, 5)

	svc, _, _ := newTermination(t)
	if _, err := svc.ApplyErasureTerminalIntent(ctx, platform, terminal, 1); !errors.Is(err, ErrTenantNotFound) {
		t.Errorf("an absent tenant: want ErrTenantNotFound, got %v", err)
	}

	svc, reg, _ := newTermination(t)
	seed(t, reg, tt.TenantA(), "sub-a")
	active := reg.accounts[scopeA.String()]
	if _, err := svc.ApplyErasureTerminalIntent(ctx, platform, terminal, active.TenantEpoch()); !errors.Is(err, ErrIllegalTransition) {
		t.Errorf("an active tenant: want ErrIllegalTransition, got %v", err)
	}

	svc, reg, f := newTermination(t)
	awaitingTerminalIntent(t, reg, f, tt.TenantA())
	scopeB := awaitingTerminalIntent(t, reg, f, tt.TenantB())
	pending := reg.accounts[scopeA.String()]
	delete(f.reservations, scopeA.String())
	if _, err := svc.ApplyErasureTerminalIntent(ctx, platform, terminal, pending.TenantEpoch()); !errors.Is(err, ErrNotFound) {
		t.Errorf("no reservation: want ErrNotFound, got %v", err)
	}
	f.reservations[scopeA.String()] = f.reservations[scopeB.String()]
	if _, err := svc.ApplyErasureTerminalIntent(ctx, platform, terminal, pending.TenantEpoch()); !errors.Is(err, ErrScopeMismatch) {
		t.Errorf("tenant B's reservation: want ErrScopeMismatch, got %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("refusals reached the port: %+v", f.calls)
	}

	reservation, err := domain.ReserveErasureRecord(scopeA, receiptFor(t, scopeA, domain.ReceiptTenantBootstrap, 1))
	if err != nil {
		t.Fatal(err)
	}
	f.reservations[scopeA.String()] = reservation
	f.err = ErrTenantTombstoned
	if _, err := svc.ApplyErasureTerminalIntent(ctx, platform, terminal, pending.TenantEpoch()); !errors.Is(err, ErrTenantTombstoned) {
		t.Errorf("the port's refusal: want ErrTenantTombstoned, got %v", err)
	}

	// An account some other path wrote under another tenant's scope is a
	// cross-tenant read, whichever use case made it.
	svc, reg, f = newTermination(t)
	awaitingTerminalIntent(t, reg, f, tt.TenantA())
	scopeB = awaitingTerminalIntent(t, reg, f, tt.TenantB())
	reg.accounts[scopeA.String()] = reg.accounts[scopeB.String()]
	if _, err := svc.ApplyErasureTerminalIntent(ctx, platform, terminal, pending.TenantEpoch()); !errors.Is(err, ErrScopeMismatch) {
		t.Errorf("a foreign account: want ErrScopeMismatch, got %v", err)
	}
	if _, err := svc.ApplyErasureTerminalIntent(ctx, platform, receiptFor(t, sk.PlatformScope(), domain.ReceiptErasureTerminalIntent, 5), 1); !errors.Is(err, ErrMalformedRequest) {
		t.Errorf("a platform-scope receipt: want ErrMalformedRequest, got %v", err)
	}
}
