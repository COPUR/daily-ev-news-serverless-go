package domain

import (
	"errors"
	"strings"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	tt "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func mustRequestHash(t *testing.T, raw string) RequestHash {
	t.Helper()
	hash, err := ParseRequestHash(raw)
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

const provisioningHash = "sha256:" + "00000000000000000000000000000000000000000000000000000000000000ab"

func requestOf(t *testing.T) TenantProvisioningRequest {
	t.Helper()
	request, err := RequestProvisioning(
		mustRequestHash(t, provisioningHash),
		tt.TenantA(),
	)
	if err != nil {
		t.Fatal(err)
	}
	return request
}

func TestParseRequestHash(t *testing.T) {
	t.Parallel()
	hash := mustRequestHash(t, "  SHA256:"+strings.Repeat("AB", 32)+"  ")
	if hash.String() != "sha256:"+strings.Repeat("ab", 32) {
		t.Fatalf("case must fold and space must trim, got %q", hash)
	}
	for _, raw := range []string{"", "  ", strings.Repeat("0", 64), "md5:" + strings.Repeat("0", 32), "sha256:" + strings.Repeat("0", 63), "sha256:" + strings.Repeat("g", 64)} {
		if _, err := ParseRequestHash(raw); !errors.Is(err, ErrInvalidProvisioningRequest) {
			t.Fatalf("%q: want ErrInvalidProvisioningRequest, got %v", raw, err)
		}
	}
	if !(RequestHash{}).IsZero() {
		t.Fatal("the zero hash is zero")
	}
	if !hash.Equal(mustRequestHash(t, "sha256:"+strings.Repeat("ab", 32))) {
		t.Fatal("equal hashes compare equal")
	}
}

// A provisioning request is PlatformScope by construction: it exists before
// the tenant it would create, so there is no tenant scope for it to be in.
func TestRequestProvisioningIsPlatformScoped(t *testing.T) {
	t.Parallel()
	request := requestOf(t)

	if request.Scope().Kind() != sk.ScopePlatform {
		t.Fatalf("scope: got %v", request.Scope())
	}
	if request.State() != ProvisioningRequested {
		t.Fatalf("state: got %v", request.State())
	}
	if !request.ProspectiveTenantId().Equal(tt.TenantA()) {
		t.Fatalf("prospective id: got %q", request.ProspectiveTenantId())
	}
	if !request.RequestHash().Equal(mustRequestHash(t, provisioningHash)) {
		t.Fatalf("hash: got %q", request.RequestHash())
	}
	// The whole point: no tenant scope exists yet.
	if _, ok := request.AdmittedScope(); ok {
		t.Fatal("a requested provisioning has created no tenant scope")
	}
}

// The tenant scope appears only after the exact tenant-id reservation is
// condition-checked and the bootstrap receipt is applied. Every earlier state
// answers no, so a caller cannot obtain a scope for a tenant that does not
// exist yet.
func TestProvisioningYieldsNoScopeBeforeItCompletes(t *testing.T) {
	t.Parallel()
	request := requestOf(t)

	reserved, err := request.ReserveTenantId()
	if err != nil {
		t.Fatal(err)
	}
	if reserved.State() != ProvisioningReserved {
		t.Fatalf("state: got %v", reserved.State())
	}
	if _, ok := reserved.AdmittedScope(); ok {
		t.Fatal("a reservation is not a tenant")
	}

	journal, err := OpenRecoveryJournal(scopeOf(t, tt.TenantA()))
	if err != nil {
		t.Fatal(err)
	}
	_, _, receipt, err := journal.IssueReceipt(TransitionLifecycle, "prv_0000000000000001", ReceiptTenantBootstrap)
	if err != nil {
		t.Fatal(err)
	}

	completed, err := reserved.Complete(receipt)
	if err != nil {
		t.Fatal(err)
	}
	if completed.State() != ProvisioningCompleted {
		t.Fatalf("state: got %v", completed.State())
	}
	scope, ok := completed.AdmittedScope()
	if !ok {
		t.Fatal("a completed provisioning yields its tenant scope")
	}
	if !scope.Equal(scopeOf(t, tt.TenantA())) {
		t.Fatal("and it is the scope of the prospective id")
	}
	if _, ok := requestOf(t).AdmittedScope(); ok {
		t.Fatal("Complete must not have changed the earlier value")
	}
}

// The bootstrap gate takes its own receipt kind, issued for the prospective
// tenant and no other.
func TestProvisioningCompletionRequiresItsOwnReceipt(t *testing.T) {
	t.Parallel()
	reserved, err := requestOf(t).ReserveTenantId()
	if err != nil {
		t.Fatal(err)
	}

	journalA, err := OpenRecoveryJournal(scopeOf(t, tt.TenantA()))
	if err != nil {
		t.Fatal(err)
	}
	_, _, wrongKind, err := journalA.IssueReceipt(TransitionLifecycle, "prv_1", ReceiptLifecycleStartFence)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reserved.Complete(wrongKind); !errors.Is(err, ErrReceiptKindMismatch) {
		t.Fatalf("want ErrReceiptKindMismatch, got %v", err)
	}

	journalB, err := OpenRecoveryJournal(scopeOf(t, tt.TenantB()))
	if err != nil {
		t.Fatal(err)
	}
	_, _, foreign, err := journalB.IssueReceipt(TransitionLifecycle, "prv_1", ReceiptTenantBootstrap)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reserved.Complete(foreign); !errors.Is(err, ErrReceiptScopeMismatch) {
		t.Fatalf("another tenant's bootstrap receipt: want ErrReceiptScopeMismatch, got %v", err)
	}
	if _, err := reserved.Complete(SecurityReceipt{}); !errors.Is(err, ErrInvalidReceipt) {
		t.Fatalf("want ErrInvalidReceipt, got %v", err)
	}
}

func TestProvisioningTransitionTable(t *testing.T) {
	t.Parallel()
	requested := requestOf(t)
	reserved, err := requested.ReserveTenantId()
	if err != nil {
		t.Fatal(err)
	}
	journal, err := OpenRecoveryJournal(scopeOf(t, tt.TenantA()))
	if err != nil {
		t.Fatal(err)
	}
	journal, _, bootstrap, err := journal.IssueReceipt(TransitionLifecycle, "prv_1", ReceiptTenantBootstrap)
	if err != nil {
		t.Fatal(err)
	}
	completed, err := reserved.Complete(bootstrap)
	if err != nil {
		t.Fatal(err)
	}
	rejected, err := requested.Reject()
	if err != nil {
		t.Fatal(err)
	}
	_, _, second, err := journal.IssueReceipt(TransitionLifecycle, "prv_1", ReceiptTenantBootstrap)
	if err != nil {
		t.Fatal(err)
	}

	states := map[string]TenantProvisioningRequest{
		"requested": requested,
		"reserved":  reserved,
		"completed": completed,
		"rejected":  rejected,
		"zero":      {},
	}
	transitions := map[string]func(TenantProvisioningRequest) (TenantProvisioningRequest, error){
		"reserve":  func(r TenantProvisioningRequest) (TenantProvisioningRequest, error) { return r.ReserveTenantId() },
		"complete": func(r TenantProvisioningRequest) (TenantProvisioningRequest, error) { return r.Complete(second) },
		"reject":   func(r TenantProvisioningRequest) (TenantProvisioningRequest, error) { return r.Reject() },
	}
	legal := map[string]bool{
		"requested/reserve": true,
		"requested/reject":  true,
		"reserved/complete": true,
		"reserved/reject":   true,
	}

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
				if !errors.Is(err, ErrInvalidProvisioningTransition) {
					t.Fatalf("want ErrInvalidProvisioningTransition, got %v", err)
				}
			})
		}
	}
}

func TestRequestProvisioningRejectsIncompleteInput(t *testing.T) {
	t.Parallel()
	if _, err := RequestProvisioning(RequestHash{}, tt.TenantA()); !errors.Is(err, ErrInvalidProvisioningRequest) {
		t.Fatalf("hash: want ErrInvalidProvisioningRequest, got %v", err)
	}
	if _, err := RequestProvisioning(mustRequestHash(t, provisioningHash), sk.TenantId{}); !errors.Is(err, ErrInvalidProvisioningRequest) {
		t.Fatalf("prospective id: want ErrInvalidProvisioningRequest, got %v", err)
	}
}

func TestProvisioningStateString(t *testing.T) {
	t.Parallel()
	cases := map[ProvisioningState]string{
		ProvisioningRequested:  "requested",
		ProvisioningReserved:   "reserved",
		ProvisioningCompleted:  "completed",
		ProvisioningRejected:   "rejected",
		ProvisioningState(0):   "unknown",
		ProvisioningState(200): "unknown",
	}
	for state, want := range cases {
		if got := state.String(); got != want {
			t.Errorf("state %d: want %q, got %q", state, want, got)
		}
	}
}
