package domain

import (
	"errors"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	tt "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func mustRegion(t *testing.T, raw string) Region {
	t.Helper()
	region, err := ParseRegion(raw)
	if err != nil {
		t.Fatal(err)
	}
	return region
}

func mustEligibility(t *testing.T, regions ...string) ResidencyEligibility {
	t.Helper()
	parsed := make([]Region, 0, len(regions))
	for _, raw := range regions {
		parsed = append(parsed, mustRegion(t, raw))
	}
	eligibility, err := NewResidencyEligibility(parsed...)
	if err != nil {
		t.Fatal(err)
	}
	return eligibility
}

func mustReceipt(t *testing.T, kind ReceiptKind, sequence uint64) SecurityReceipt {
	t.Helper()
	return mustScopedReceipt(t, scopeOf(t, tt.TenantA()), kind, sequence)
}

func mustScopedReceipt(t *testing.T, scope sk.DataScope, kind ReceiptKind, sequence uint64) SecurityReceipt {
	t.Helper()
	receipt, err := NewSecurityReceipt(scope, kind, sequence, "rcp_0000000000000001")
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

// provisioning builds a freshly provisioned account for Tenant A.
func provisioning(t *testing.T) TenantAccount {
	t.Helper()
	scope := sk.TenantScope(tt.TenantA())
	account, err := ProvisionAccount(scope, mustEligibility(t, "eu-central-1"))
	if err != nil {
		t.Fatal(err)
	}
	return account
}

// step is one named transition on the account.
type step struct {
	name  string
	apply func(TenantAccount) (TenantAccount, error)
}

// chain is the account lifecycle in the order the Pool document states it:
// provisioning -> active -> lifecycle_start_receipt_pending -> suspending ->
// final_security_receipt_pending -> suspended -> offboarding_requested ->
// fencing -> start_receipt_pending -> export_pending -> deleting ->
// verifying -> terminal_receipt_pending -> tombstoned. Reactivation branches
// off suspended and is covered separately.
func chain(t *testing.T) []step {
	t.Helper()
	// The sequence comes from the account itself, not from a counter in this
	// closure: the chain has to be usable from any state without carrying
	// state of its own, or the fixture and not the aggregate decides whether
	// a receipt is in sequence.
	receipt := func(a TenantAccount, kind ReceiptKind) SecurityReceipt {
		return mustReceipt(t, kind, a.LastReceiptSequence()+1)
	}
	return []step{
		{"Activate", func(a TenantAccount) (TenantAccount, error) { return a.Activate() }},
		{"RequestSuspension", func(a TenantAccount) (TenantAccount, error) { return a.RequestSuspension() }},
		{"ApplyLifecycleStartFence", func(a TenantAccount) (TenantAccount, error) {
			return a.ApplyLifecycleStartFence(receipt(a, ReceiptLifecycleStartFence))
		}},
		{"BeginFinalSecurityCheck", func(a TenantAccount) (TenantAccount, error) { return a.BeginFinalSecurityCheck() }},
		{"ApplySecurityNegative", func(a TenantAccount) (TenantAccount, error) {
			return a.ApplySecurityNegative(receipt(a, ReceiptSecurityNegative))
		}},
		{"RequestOffboarding", func(a TenantAccount) (TenantAccount, error) { return a.RequestOffboarding() }},
		{"BeginFencing", func(a TenantAccount) (TenantAccount, error) { return a.BeginFencing() }},
		{"AwaitErasureStartFence", func(a TenantAccount) (TenantAccount, error) { return a.AwaitErasureStartFence() }},
		{"ApplyErasureStartFence", func(a TenantAccount) (TenantAccount, error) {
			return a.ApplyErasureStartFence(receipt(a, ReceiptErasureStartFence))
		}},
		{"BeginDeletion", func(a TenantAccount) (TenantAccount, error) { return a.BeginDeletion() }},
		{"BeginVerification", func(a TenantAccount) (TenantAccount, error) { return a.BeginVerification() }},
		{"AwaitTerminalIntent", func(a TenantAccount) (TenantAccount, error) { return a.AwaitTerminalIntent() }},
		{"ApplyErasureTerminalIntent", func(a TenantAccount) (TenantAccount, error) {
			return a.ApplyErasureTerminalIntent(receipt(a, ReceiptErasureTerminalIntent))
		}},
	}
}

// The states the chain passes through, in order, starting at provisioning.
var chainStates = []LifecycleState{
	LifecycleProvisioning,
	LifecycleActive,
	LifecycleStartReceiptPending,
	LifecycleSuspending,
	LifecycleFinalSecurityReceiptPending,
	LifecycleSuspended,
	LifecycleOffboardingRequested,
	LifecycleFencing,
	LifecycleErasureStartReceiptPending,
	LifecycleExportPending,
	LifecycleDeleting,
	LifecycleVerifying,
	LifecycleTerminalReceiptPending,
	LifecycleTombstoned,
}

// The happy path walks the whole lifecycle and fences every step: each
// transition advances the tenant epoch, so a context issued before it is
// stale by construction rather than by convention.
func TestAccountWalksTheWholeLifecycle(t *testing.T) {
	t.Parallel()
	account := provisioning(t)
	if account.State() != LifecycleProvisioning {
		t.Fatalf("start: got %v", account.State())
	}

	for i, transition := range chain(t) {
		epochBefore := account.TenantEpoch()
		next, err := transition.apply(account)
		if err != nil {
			t.Fatalf("%s: %v", transition.name, err)
		}
		if next.State() != chainStates[i+1] {
			t.Fatalf("%s: want %v, got %v", transition.name, chainStates[i+1], next.State())
		}
		if next.TenantEpoch() <= epochBefore {
			t.Fatalf("%s: the tenant epoch must advance, %d then %d", transition.name, epochBefore, next.TenantEpoch())
		}
		if account.State() == next.State() {
			t.Fatalf("%s: the receiver must not be mutated", transition.name)
		}
		account = next
	}
	if !account.IsTombstoned() {
		t.Fatal("the chain ends tombstoned")
	}
}

// Every state against every transition. Exactly one transition is legal from
// each state and every other pair is a refusal, so a lifecycle cannot be
// skipped, repeated or reversed.
func TestAccountTransitionTableIsExhaustive(t *testing.T) {
	t.Parallel()

	// at walks the chain to the numbered state.
	at := func(t *testing.T, index int) TenantAccount {
		t.Helper()
		account := provisioning(t)
		for _, transition := range chain(t)[:index] {
			next, err := transition.apply(account)
			if err != nil {
				t.Fatal(err)
			}
			account = next
		}
		return account
	}

	for from := range chainStates {
		for candidate, transition := range chain(t) {
			name := chainStates[from].String() + "/" + transition.name
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				account := at(t, from)
				_, err := transition.apply(account)
				if candidate == from {
					if err != nil {
						t.Fatalf("must be legal: %v", err)
					}
					return
				}
				if !errors.Is(err, ErrInvalidLifecycleTransition) {
					t.Fatalf("want ErrInvalidLifecycleTransition, got %v", err)
				}
			})
		}
	}
}

// Reactivation is the branch off suspended: suspended -> reactivating ->
// active. It is reachable from suspended and from nowhere else.
func TestAccountReactivationBranch(t *testing.T) {
	t.Parallel()
	suspended := provisioning(t)
	for _, transition := range chain(t)[:5] {
		next, err := transition.apply(suspended)
		if err != nil {
			t.Fatal(err)
		}
		suspended = next
	}
	if suspended.State() != LifecycleSuspended {
		t.Fatalf("fixture: got %v", suspended.State())
	}

	reactivating, err := suspended.RequestReactivation()
	if err != nil {
		t.Fatal(err)
	}
	if reactivating.State() != LifecycleReactivating {
		t.Fatalf("got %v", reactivating.State())
	}
	active, err := reactivating.CompleteReactivation()
	if err != nil {
		t.Fatal(err)
	}
	if active.State() != LifecycleActive {
		t.Fatalf("got %v", active.State())
	}
	if active.TenantEpoch() <= suspended.TenantEpoch() {
		t.Fatal("reactivation advances the epoch too")
	}

	// Not reachable from anywhere else.
	if _, err := provisioning(t).RequestReactivation(); !errors.Is(err, ErrInvalidLifecycleTransition) {
		t.Fatalf("want ErrInvalidLifecycleTransition, got %v", err)
	}
	if _, err := suspended.CompleteReactivation(); !errors.Is(err, ErrInvalidLifecycleTransition) {
		t.Fatalf("want ErrInvalidLifecycleTransition, got %v", err)
	}
	// And an offboarding request is refused once reactivation has started.
	if _, err := reactivating.RequestOffboarding(); !errors.Is(err, ErrInvalidLifecycleTransition) {
		t.Fatalf("want ErrInvalidLifecycleTransition, got %v", err)
	}
}

// The receipt gates. The Pool document states that neither suspending nor a
// context fence is reachable before the start receipt, and that suspended is
// unreachable before the separate final negative receipt. A receipt of the
// wrong kind does not open a gate it was not issued for.
func TestAccountReceiptGatesRequireTheirOwnKind(t *testing.T) {
	t.Parallel()
	pending := provisioning(t)
	for _, transition := range chain(t)[:2] {
		next, err := transition.apply(pending)
		if err != nil {
			t.Fatal(err)
		}
		pending = next
	}
	if pending.State() != LifecycleStartReceiptPending {
		t.Fatalf("fixture: got %v", pending.State())
	}

	wrong := map[string]ReceiptKind{
		"the final negative receipt": ReceiptSecurityNegative,
		"an erasure start fence":     ReceiptErasureStartFence,
		"a terminal intent":          ReceiptErasureTerminalIntent,
		"a placement fence":          ReceiptPlacementStartFence,
	}
	for name, kind := range wrong {
		t.Run(name+" does not open the lifecycle gate", func(t *testing.T) {
			t.Parallel()
			if _, err := pending.ApplyLifecycleStartFence(mustReceipt(t, kind, 1)); !errors.Is(err, ErrReceiptKindMismatch) {
				t.Fatalf("want ErrReceiptKindMismatch, got %v", err)
			}
		})
	}
	if _, err := pending.ApplyLifecycleStartFence(SecurityReceipt{}); !errors.Is(err, ErrInvalidReceipt) {
		t.Fatalf("an unissued receipt: want ErrInvalidReceipt, got %v", err)
	}
}

// A receipt sequence is monotonic, so an old receipt replayed against a later
// gate is refused rather than reopening it.
func TestAccountReceiptSequenceIsMonotonic(t *testing.T) {
	t.Parallel()
	account := provisioning(t)
	for _, transition := range chain(t)[:2] {
		next, err := transition.apply(account)
		if err != nil {
			t.Fatal(err)
		}
		account = next
	}
	suspending, err := account.ApplyLifecycleStartFence(mustReceipt(t, ReceiptLifecycleStartFence, 7))
	if err != nil {
		t.Fatal(err)
	}
	if suspending.LastReceiptSequence() != 7 {
		t.Fatalf("sequence: got %d", suspending.LastReceiptSequence())
	}
	pendingFinal, err := suspending.BeginFinalSecurityCheck()
	if err != nil {
		t.Fatal(err)
	}

	for _, replayed := range []uint64{1, 7} {
		if _, err := pendingFinal.ApplySecurityNegative(mustReceipt(t, ReceiptSecurityNegative, replayed)); !errors.Is(err, ErrReceiptOutOfSequence) {
			t.Fatalf("sequence %d: want ErrReceiptOutOfSequence, got %v", replayed, err)
		}
	}
	if _, err := pendingFinal.ApplySecurityNegative(mustReceipt(t, ReceiptSecurityNegative, 8)); err != nil {
		t.Fatalf("a later sequence must be accepted, got %v", err)
	}
}

// Admissibility is the one question every business context asks of this
// aggregate, and only one state answers yes.
func TestAccountAdmitsOnlyWhileActive(t *testing.T) {
	t.Parallel()
	account := provisioning(t)
	for index, state := range chainStates {
		if got := account.MayAdmit(); got != (state == LifecycleActive) {
			t.Fatalf("%v: MayAdmit is %v", state, got)
		}
		if index == len(chainStates)-1 {
			break
		}
		next, err := chain(t)[index].apply(account)
		if err != nil {
			t.Fatal(err)
		}
		account = next
	}
	if account.MayAdmit() {
		t.Fatal("a tombstoned tenant admits nobody")
	}
	if (TenantAccount{}).MayAdmit() {
		t.Fatal("the zero account admits nobody")
	}
}

func TestProvisionAccountRejectsIncompleteInput(t *testing.T) {
	t.Parallel()
	scope := sk.TenantScope(tt.TenantA())
	if _, err := ProvisionAccount(sk.DataScope{}, mustEligibility(t, "eu-central-1")); !errors.Is(err, sk.ErrScopeMissing) {
		t.Fatalf("scope: want ErrInvalidScope, got %v", err)
	}
	if _, err := ProvisionAccount(scope, ResidencyEligibility{}); !errors.Is(err, ErrInvalidResidency) {
		t.Fatalf("residency: want ErrInvalidResidency, got %v", err)
	}
	_ = scope
}

func TestAccountAccessors(t *testing.T) {
	t.Parallel()
	account := provisioning(t)
	if account.TenantId().String() != tt.TenantA().String() {
		t.Fatalf("tenant: got %q", account.TenantId())
	}
	if !account.Scope().Equal(account.TenantScope()) {
		t.Fatal("both scope accessors must agree")
	}
	if !account.Residency().Permits(mustRegion(t, "eu-central-1")) {
		t.Fatal("the provisioned region must be permitted")
	}
	if account.Residency().Permits(mustRegion(t, "us-east-1")) {
		t.Fatal("an unlisted region is not permitted")
	}
	if account.TenantEpoch() != 1 {
		t.Fatalf("a provisioned account starts at epoch 1, got %d", account.TenantEpoch())
	}
}
