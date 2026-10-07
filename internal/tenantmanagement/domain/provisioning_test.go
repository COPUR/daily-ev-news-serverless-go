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

// unseen is the ledger's answer for an identifier it has never reserved.
func unseen(t *testing.T, tenant sk.TenantId) TenantIdStanding {
	t.Helper()
	standing, err := NewTenantIdStanding(sk.TenantScope(tenant), false, false)
	if err != nil {
		t.Fatal(err)
	}
	return standing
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

	reserved, err := request.ReserveTenantId(unseen(t, tt.TenantA()))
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
	reserved, err := requestOf(t).ReserveTenantId(unseen(t, tt.TenantA()))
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
	reserved, err := requested.ReserveTenantId(unseen(t, tt.TenantA()))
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
		"reserve": func(r TenantProvisioningRequest) (TenantProvisioningRequest, error) {
			return r.ReserveTenantId(unseen(t, tt.TenantA()))
		},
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

// The ledger's standing decides whether an identifier may be reserved. Only
// an identifier the ledger has never seen may; a reserved one (Tenant A is
// live) and a tombstoned one are both refused with the same typed error, and
// neither refusal moves the request. Tenant B's standing cannot be offered
// for Tenant A's request, and neither can a standing nobody read.
func TestTenantIsolationReserveTenantIdFollowsTheLedger(t *testing.T) {
	t.Parallel()
	scopeA := sk.TenantScope(tt.TenantA())
	reserved, err := NewTenantIdStanding(scopeA, true, false)
	if err != nil {
		t.Fatal(err)
	}
	tombstoned, err := NewTenantIdStanding(scopeA, true, true)
	if err != nil {
		t.Fatal(err)
	}
	request := requestOf(t)
	for name, standing := range map[string]TenantIdStanding{"reserved": reserved, "tombstoned": tombstoned} {
		if _, err := request.ReserveTenantId(standing); !errors.Is(err, ErrTenantIdNotReusable) {
			t.Errorf("%s: want ErrTenantIdNotReusable, got %v", name, err)
		}
	}
	if request.State() != ProvisioningRequested {
		t.Fatalf("a refused check moved the request to %v", request.State())
	}
	for name, standing := range map[string]TenantIdStanding{
		"tenant B's standing": unseen(t, tt.TenantB()),
		"a zero standing":     {},
	} {
		if _, err := request.ReserveTenantId(standing); !errors.Is(err, ErrInvalidTenantIdStanding) {
			t.Errorf("%s: want ErrInvalidTenantIdStanding, got %v", name, err)
		}
	}
	if _, err := request.ReserveTenantId(unseen(t, tt.TenantA())); err != nil {
		t.Fatalf("an unseen identifier: %v", err)
	}
}

func TestTenantIdStanding(t *testing.T) {
	t.Parallel()
	scopeA := sk.TenantScope(tt.TenantA())
	cases := []struct {
		name                   string
		reserved, tombstoned   bool
		provisioning, admitted bool
	}{
		{"unseen", false, false, true, false},
		{"reserved", true, false, false, true},
		{"tombstoned", true, true, false, false},
	}
	for _, c := range cases {
		standing, err := NewTenantIdStanding(scopeA, c.reserved, c.tombstoned)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if standing.IsZero() || !standing.Scope().Equal(scopeA) || standing.IsReserved() != c.reserved || standing.IsTombstoned() != c.tombstoned {
			t.Errorf("%s: the standing does not say what it was built from", c.name)
		}
		if standing.PermitsProvisioning() != c.provisioning || standing.PermitsAdmission() != c.admitted {
			t.Errorf("%s: provisioning %v admission %v, want %v %v", c.name,
				standing.PermitsProvisioning(), standing.PermitsAdmission(), c.provisioning, c.admitted)
		}
	}
	if _, err := NewTenantIdStanding(scopeA, false, true); !errors.Is(err, ErrInvalidTenantIdStanding) {
		t.Errorf("a tombstone without a reservation: want ErrInvalidTenantIdStanding, got %v", err)
	}
	if _, err := NewTenantIdStanding(sk.PlatformScope(), false, false); !errors.Is(err, ErrInvalidTenantIdStanding) {
		t.Errorf("the platform scope: want ErrInvalidTenantIdStanding, got %v", err)
	}
	if _, err := NewTenantIdStanding(sk.DataScope{}, false, false); !errors.Is(err, sk.ErrScopeMissing) {
		t.Errorf("an unset scope: want ErrScopeMissing, got %v", err)
	}
	var zero TenantIdStanding
	if !zero.IsZero() || zero.PermitsProvisioning() || zero.PermitsAdmission() {
		t.Error("the zero standing permits something")
	}
}
