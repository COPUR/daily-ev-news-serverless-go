package application

import (
	"context"
	"errors"
	"strings"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	tt "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// bootstrapCall is one TENANT_BOOTSTRAP_TRANSITION the fake was asked for.
type bootstrapCall struct {
	scope       sk.DataScope
	account     domain.TenantAccount
	reservation domain.TenantErasureRecord
}

// bootstraps is the bootstrap port, faked: it records what it was handed and
// answers err.
type bootstraps struct {
	calls []bootstrapCall
	err   error
}

func (b *bootstraps) Bootstrap(_ context.Context, scope sk.DataScope, account domain.TenantAccount, reservation domain.TenantErasureRecord) error {
	b.calls = append(b.calls, bootstrapCall{scope: scope, account: account, reservation: reservation})
	return b.err
}

func newProvisioning(t *testing.T) (*ProvisioningService, *registry, *bootstraps) {
	t.Helper()
	reg, boot := newRegistry(), &bootstraps{}
	svc, err := NewProvisioningService(reg, boot)
	if err != nil {
		t.Fatal(err)
	}
	return svc, reg, boot
}

func provisioningRequestFor(t *testing.T, tenant sk.TenantId) domain.TenantProvisioningRequest {
	t.Helper()
	hash, err := domain.ParseRequestHash("sha256:" + strings.Repeat("cd", 32))
	if err != nil {
		t.Fatal(err)
	}
	request, err := domain.RequestProvisioning(hash, tenant)
	if err != nil {
		t.Fatal(err)
	}
	return request
}

func receiptFor(t *testing.T, scope sk.DataScope, kind domain.ReceiptKind, sequence uint64) domain.SecurityReceipt {
	t.Helper()
	r, err := domain.NewSecurityReceipt(scope, kind, sequence, "sjr-"+kind.String())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func residencyFor(t *testing.T) domain.ResidencyEligibility {
	t.Helper()
	region, err := domain.ParseRegion("eu-central-1")
	if err != nil {
		t.Fatal(err)
	}
	residency, err := domain.NewResidencyEligibility(region)
	if err != nil {
		t.Fatal(err)
	}
	return residency
}

func standingFor(t *testing.T, scope sk.DataScope, reserved, tombstoned bool) domain.TenantIdStanding {
	t.Helper()
	standing, err := domain.NewTenantIdStanding(scope, reserved, tombstoned)
	if err != nil {
		t.Fatal(err)
	}
	return standing
}

func TestNewProvisioningServiceRefusesAMissingPort(t *testing.T) {
	t.Parallel()
	if _, err := NewProvisioningService(nil, &bootstraps{}); !errors.Is(err, ErrMissingPort) {
		t.Errorf("no ledger: %v", err)
	}
	if _, err := NewProvisioningService(newRegistry(), nil); !errors.Is(err, ErrMissingPort) {
		t.Errorf("no bootstrap: %v", err)
	}
}

// The exact tenant-id check reserves only an identifier the ledger has never
// seen. Tenant A reserved (live) and Tenant A tombstoned are both refused with
// the one typed error; Tenant B, unseen, is reserved; a ledger that cannot
// answer, or answers for another tenant, refuses; and only the platform may
// ask.
func TestTenantIsolationReserveTenantIdIsTheLedgerCheck(t *testing.T) {
	t.Parallel()
	ctx, platform := context.Background(), platformContext(t)
	scopeA, scopeB := sk.TenantScope(tt.TenantA()), sk.TenantScope(tt.TenantB())
	for name, standing := range map[string]domain.TenantIdStanding{
		"reserved":   standingFor(t, scopeA, true, false),
		"tombstoned": standingFor(t, scopeA, true, true),
	} {
		svc, reg, _ := newProvisioning(t)
		reg.standings[scopeA.String()] = standing
		request := provisioningRequestFor(t, tt.TenantA())
		_, err := svc.ReserveTenantId(ctx, platform, request)
		if !errors.Is(err, ErrTenantIdNotReusable) || !errors.Is(err, domain.ErrTenantIdNotReusable) {
			t.Errorf("%s: want ErrTenantIdNotReusable, got %v", name, err)
		}
		reserved, err := svc.ReserveTenantId(ctx, platform, provisioningRequestFor(t, tt.TenantB()))
		if err != nil || reserved.State() != domain.ProvisioningReserved {
			t.Errorf("%s: tenant B beside it: %v %v", name, reserved.State(), err)
		}
	}

	svc, reg, _ := newProvisioning(t)
	reg.standings[scopeA.String()] = standingFor(t, scopeB, false, false)
	if _, err := svc.ReserveTenantId(ctx, platform, provisioningRequestFor(t, tt.TenantA())); !errors.Is(err, domain.ErrInvalidTenantIdStanding) {
		t.Errorf("another tenant's standing: want ErrInvalidTenantIdStanding, got %v", err)
	}
	boom := errors.New("ledger unavailable")
	reg.err = boom
	if _, err := svc.ReserveTenantId(ctx, platform, provisioningRequestFor(t, tt.TenantB())); !errors.Is(err, boom) {
		t.Errorf("a ledger that cannot answer: want its error, got %v", err)
	}
	reg.err = errors.New("no port may be called")
	if _, err := svc.ReserveTenantId(ctx, tt.Paired(t).A.Context, provisioningRequestFor(t, tt.TenantB())); !errors.Is(err, ErrNotPlatformScoped) {
		t.Errorf("a tenant context: want ErrNotPlatformScoped, got %v", err)
	}
	if _, err := svc.ReserveTenantId(ctx, platform, domain.TenantProvisioningRequest{}); !errors.Is(err, ErrMalformedRequest) {
		t.Errorf("a zero request: want ErrMalformedRequest, got %v", err)
	}
}

// Bootstrap completes a reserved request against its own bootstrap receipt
// and hands the port exactly one tenant's account, in provisioning, and its
// reservation opened against the same receipt. Every refusal before the port
// writes nothing, and the port's own refusal is the caller's answer.
func TestTenantIsolationBootstrapHandsThePortOneTenantsCohort(t *testing.T) {
	t.Parallel()
	ctx, platform := context.Background(), platformContext(t)
	scopeA, scopeB := sk.TenantScope(tt.TenantA()), sk.TenantScope(tt.TenantB())
	svc, _, boot := newProvisioning(t)
	reserved, err := svc.ReserveTenantId(ctx, platform, provisioningRequestFor(t, tt.TenantA()))
	if err != nil {
		t.Fatal(err)
	}

	refusals := map[string]struct {
		request domain.TenantProvisioningRequest
		receipt domain.SecurityReceipt
		want    error
	}{
		"an unreserved request":  {provisioningRequestFor(t, tt.TenantA()), receiptFor(t, scopeA, domain.ReceiptTenantBootstrap, 1), domain.ErrInvalidProvisioningTransition},
		"another gate's receipt": {reserved, receiptFor(t, scopeA, domain.ReceiptLifecycleStartFence, 1), domain.ErrReceiptKindMismatch},
		"tenant B's receipt":     {reserved, receiptFor(t, scopeB, domain.ReceiptTenantBootstrap, 1), domain.ErrReceiptScopeMismatch},
	}
	for name, c := range refusals {
		if _, _, err := svc.Bootstrap(ctx, platform, c.request, c.receipt, residencyFor(t)); !errors.Is(err, c.want) {
			t.Errorf("%s: want %v, got %v", name, c.want, err)
		}
	}
	if _, _, err := svc.Bootstrap(ctx, platform, reserved, receiptFor(t, scopeA, domain.ReceiptTenantBootstrap, 1), domain.ResidencyEligibility{}); !errors.Is(err, domain.ErrInvalidResidency) {
		t.Errorf("no residency: %v", err)
	}
	if _, _, err := svc.Bootstrap(ctx, tt.Paired(t).A.Context, reserved, receiptFor(t, scopeA, domain.ReceiptTenantBootstrap, 1), residencyFor(t)); !errors.Is(err, ErrNotPlatformScoped) {
		t.Errorf("a tenant context: %v", err)
	}
	if len(boot.calls) != 0 {
		t.Fatalf("refused bootstraps reached the port: %+v", boot.calls)
	}

	completed, account, err := svc.Bootstrap(ctx, platform, reserved, receiptFor(t, scopeA, domain.ReceiptTenantBootstrap, 1), residencyFor(t))
	if err != nil {
		t.Fatal(err)
	}
	if completed.State() != domain.ProvisioningCompleted || account.State() != domain.LifecycleProvisioning || !account.Scope().Equal(scopeA) {
		t.Fatalf("completed %v, account %v in %v", completed.State(), account.State(), account.Scope())
	}
	if len(boot.calls) != 1 {
		t.Fatalf("the port was called %d times", len(boot.calls))
	}
	call := boot.calls[0]
	if !call.scope.Equal(scopeA) || !call.account.Scope().Equal(scopeA) || !call.reservation.Scope().Equal(scopeA) ||
		call.reservation.IsTombstoned() || call.reservation.LastSequence() != 0 {
		t.Fatalf("the port was handed %+v", call)
	}

	boot.err = ErrTenantIdNotReusable
	if _, _, err := svc.Bootstrap(ctx, platform, reserved, receiptFor(t, scopeA, domain.ReceiptTenantBootstrap, 1), residencyFor(t)); !errors.Is(err, ErrTenantIdNotReusable) {
		t.Errorf("the port's refusal: want ErrTenantIdNotReusable, got %v", err)
	}
}
