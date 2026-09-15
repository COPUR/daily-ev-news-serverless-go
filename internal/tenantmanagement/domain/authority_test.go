package domain

import (
	"errors"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	tt "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func mustContext(t *testing.T, raw string) BoundedContext {
	t.Helper()
	parsed, err := ParseBoundedContext(raw)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func mustWriter(t *testing.T, raw string) WriterId {
	t.Helper()
	parsed, err := ParseWriterId(raw)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func bindingOf(t *testing.T) TenantAuthorityBinding {
	t.Helper()
	binding, err := BindAuthority(scopeOf(t, tt.TenantA()), mustContext(t, "acquisition"), mustWriter(t, "acquisition-api"))
	if err != nil {
		t.Fatal(err)
	}
	return binding
}

func TestParseBoundedContextAndWriterId(t *testing.T) {
	t.Parallel()
	if mustContext(t, "  Acquisition  ").String() != "acquisition" {
		t.Fatal("a context name is canonical lowercase")
	}
	if mustWriter(t, " Acquisition-API ").String() != "acquisition-api" {
		t.Fatal("a writer id is canonical lowercase")
	}
	for _, raw := range []string{"", "   ", "-acquisition", "acquisition-", "acq_isition", "acquisition context"} {
		if _, err := ParseBoundedContext(raw); !errors.Is(err, ErrInvalidBoundedContext) {
			t.Fatalf("context %q: want ErrInvalidBoundedContext, got %v", raw, err)
		}
		if _, err := ParseWriterId(raw); !errors.Is(err, ErrInvalidWriterId) {
			t.Fatalf("writer %q: want ErrInvalidWriterId, got %v", raw, err)
		}
	}
	if !mustContext(t, "acquisition").Equal(mustContext(t, "acquisition")) {
		t.Fatal("equal names compare equal")
	}
	if !(BoundedContext{}).IsZero() || !(WriterId{}).IsZero() {
		t.Fatal("the zero values are zero")
	}
}

// Exactly one writer holds authority for one tenant and one context, at every
// instant including mid-transfer. Physical co-location of rows never changes
// which writer that is.
func TestAuthorityBindingNamesExactlyOneWriter(t *testing.T) {
	t.Parallel()
	binding := bindingOf(t)

	if binding.Writer() != mustWriter(t, "acquisition-api") {
		t.Fatalf("writer: got %q", binding.Writer())
	}
	if binding.Context() != mustContext(t, "acquisition") {
		t.Fatalf("context: got %q", binding.Context())
	}
	if binding.AuthorityEpoch() != 1 {
		t.Fatalf("epoch: got %d", binding.AuthorityEpoch())
	}
	if binding.Phase() != AuthorityCurrent {
		t.Fatalf("phase: got %v", binding.Phase())
	}
	if !binding.Scope().Equal(binding.TenantScope()) {
		t.Fatal("both scope accessors must agree")
	}
	if !binding.IsWrittenBy(mustWriter(t, "acquisition-api")) {
		t.Fatal("the bound writer writes")
	}
	if binding.IsWrittenBy(mustWriter(t, "legacy-pipeline")) {
		t.Fatal("nobody else does")
	}

	transferring, err := binding.BeginTransfer(mustWriter(t, "acquisition-worker"))
	if err != nil {
		t.Fatal(err)
	}
	if transferring.Phase() != AuthorityTransferring {
		t.Fatalf("phase: got %v", transferring.Phase())
	}
	// Mid-transfer the old writer still holds authority: two writers is the
	// failure this aggregate exists to prevent.
	if !transferring.IsWrittenBy(mustWriter(t, "acquisition-api")) {
		t.Fatal("the outgoing writer keeps authority until the transfer completes")
	}
	if transferring.IsWrittenBy(mustWriter(t, "acquisition-worker")) {
		t.Fatal("the incoming writer does not hold authority yet")
	}
	if transferring.AuthorityEpoch() != binding.AuthorityEpoch() {
		t.Fatal("the epoch advances on arrival, not on departure")
	}

	completed, err := transferring.CompleteTransfer()
	if err != nil {
		t.Fatal(err)
	}
	if !completed.IsWrittenBy(mustWriter(t, "acquisition-worker")) {
		t.Fatal("the incoming writer now holds authority")
	}
	if completed.IsWrittenBy(mustWriter(t, "acquisition-api")) {
		t.Fatal("and the outgoing one no longer does")
	}
	if completed.AuthorityEpoch() != 2 || completed.Phase() != AuthorityCurrent {
		t.Fatalf("epoch %d phase %v", completed.AuthorityEpoch(), completed.Phase())
	}
}

func TestAuthorityTransitionTable(t *testing.T) {
	t.Parallel()
	current := bindingOf(t)
	transferring, err := current.BeginTransfer(mustWriter(t, "acquisition-worker"))
	if err != nil {
		t.Fatal(err)
	}

	states := map[string]TenantAuthorityBinding{
		"current":      current,
		"transferring": transferring,
		"zero":         {},
	}
	transitions := map[string]func(TenantAuthorityBinding) (TenantAuthorityBinding, error){
		"begin": func(b TenantAuthorityBinding) (TenantAuthorityBinding, error) {
			return b.BeginTransfer(mustWriter(t, "acquisition-worker"))
		},
		"complete": func(b TenantAuthorityBinding) (TenantAuthorityBinding, error) { return b.CompleteTransfer() },
	}
	legal := map[string]bool{"current/begin": true, "transferring/complete": true}

	for stateName, state := range states {
		for transitionName, apply := range transitions {
			name := stateName + "/" + transitionName
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				_, err := apply(state)
				if legal[name] {
					if err != nil {
						t.Fatalf("must be legal, got %v", err)
					}
					return
				}
				if !errors.Is(err, ErrInvalidAuthorityTransition) {
					t.Fatalf("want ErrInvalidAuthorityTransition, got %v", err)
				}
			})
		}
	}
}

func TestBindAuthorityRejectsIncompleteInput(t *testing.T) {
	t.Parallel()
	scope := scopeOf(t, tt.TenantA())
	if _, err := BindAuthority(sk.DataScope{}, mustContext(t, "acquisition"), mustWriter(t, "acquisition-api")); !errors.Is(err, sk.ErrScopeMissing) {
		t.Fatalf("scope: want ErrInvalidScope, got %v", err)
	}
	if _, err := BindAuthority(scope, BoundedContext{}, mustWriter(t, "acquisition-api")); !errors.Is(err, ErrInvalidBoundedContext) {
		t.Fatalf("context: want ErrInvalidBoundedContext, got %v", err)
	}
	if _, err := BindAuthority(scope, mustContext(t, "acquisition"), WriterId{}); !errors.Is(err, ErrInvalidWriterId) {
		t.Fatalf("writer: want ErrInvalidWriterId, got %v", err)
	}
	if _, err := bindingOf(t).BeginTransfer(WriterId{}); !errors.Is(err, ErrInvalidWriterId) {
		t.Fatalf("transfer target: want ErrInvalidWriterId, got %v", err)
	}
	// Transferring to the writer that already holds authority is a no-op
	// dressed as a change, so it is refused.
	if _, err := bindingOf(t).BeginTransfer(mustWriter(t, "acquisition-api")); !errors.Is(err, ErrInvalidWriterId) {
		t.Fatalf("self transfer: want ErrInvalidWriterId, got %v", err)
	}
}

func TestAuthorityPhaseString(t *testing.T) {
	t.Parallel()
	cases := map[AuthorityPhase]string{
		AuthorityCurrent:      "current",
		AuthorityTransferring: "transferring",
		AuthorityPhase(0):     "unknown",
		AuthorityPhase(99):    "unknown",
	}
	for phase, want := range cases {
		if got := phase.String(); got != want {
			t.Errorf("phase %d: want %q, got %q", phase, want, got)
		}
	}
}

// Identity recovery advances its own epoch, separately from the lifecycle
// epoch, so a recovered identity fences old tokens without a suspension.
func TestAccountIdentityRecoveryAdvancesItsOwnEpoch(t *testing.T) {
	t.Parallel()
	account := provisioning(t)
	active, err := account.Activate()
	if err != nil {
		t.Fatal(err)
	}
	if active.RecoveryAuthEpoch() != 1 {
		t.Fatalf("a provisioned account starts at recovery epoch 1, got %d", active.RecoveryAuthEpoch())
	}

	recovered, err := active.RecoverIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if recovered.RecoveryAuthEpoch() != 2 {
		t.Fatalf("recovery epoch: got %d", recovered.RecoveryAuthEpoch())
	}
	if recovered.TenantEpoch() != active.TenantEpoch() {
		t.Fatal("identity recovery is not a lifecycle transition")
	}
	if recovered.State() != LifecycleActive {
		t.Fatal("and it does not move the lifecycle")
	}

	// It is an act on a living tenant only.
	if _, err := provisioning(t).RecoverIdentity(); !errors.Is(err, ErrInvalidLifecycleTransition) {
		t.Fatalf("provisioning: want ErrInvalidLifecycleTransition, got %v", err)
	}
	if _, err := (TenantAccount{}).RecoverIdentity(); !errors.Is(err, ErrInvalidLifecycleTransition) {
		t.Fatalf("zero: want ErrInvalidLifecycleTransition, got %v", err)
	}
}
