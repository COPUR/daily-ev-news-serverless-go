package sharedkernel_test

import (
	"errors"
	"testing"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

func TestSystemClockIsUTC(t *testing.T) {
	now := sk.SystemClock{}.Now()
	if now.Location() != time.UTC {
		t.Errorf("SystemClock.Now() location = %v, want UTC", now.Location())
	}
	if now.IsZero() {
		t.Error("SystemClock.Now() returned the zero time")
	}
}

func TestFixedClockHoldsAndAdvances(t *testing.T) {
	start := time.Date(2026, 9, 12, 8, 0, 0, 0, time.FixedZone("x", 3*3600))
	c := sk.NewFixedClock(start)

	if c.Now().Location() != time.UTC {
		t.Error("FixedClock did not normalise to UTC")
	}
	if !c.Now().Equal(c.Now()) {
		t.Error("FixedClock moved on its own")
	}
	before := c.Now()
	c.Advance(90 * time.Second)
	if got := c.Now().Sub(before); got != 90*time.Second {
		t.Errorf("Advance moved the clock by %v, want 90s", got)
	}
}

// Concurrent use: the fixtures are shared by race tests.
func TestFixedClockIsSafeForConcurrentUse(t *testing.T) {
	c := sk.NewFixedClock(time.Date(2026, 9, 12, 8, 0, 0, 0, time.UTC))
	done := make(chan struct{})
	for range 8 {
		go func() {
			for range 100 {
				c.Advance(time.Millisecond)
				_ = c.Now()
			}
			done <- struct{}{}
		}()
	}
	for range 8 {
		<-done
	}
}

func TestCountingIdGeneratorIsDeterministicAndDistinct(t *testing.T) {
	g := sk.NewCountingIdGenerator("3f7k29qd8m4xz6b1vn5htgprwc")
	seen := map[string]bool{}
	for range 12 {
		id := g.NewId()
		if seen[id] {
			t.Fatalf("generator repeated %q", id)
		}
		seen[id] = true
	}
	if sk.NewCountingIdGenerator("abc").NewId() != "abc" {
		t.Error("the first id is not the seed")
	}
	short := sk.NewCountingIdGenerator("a")
	short.NewId()
	if got := short.NewId(); got != "1" {
		t.Errorf("overflowing seed = %q, want %q", got, "1")
	}
}

func TestGenerateTenantIdNeedsAClockAndEntropy(t *testing.T) {
	if _, err := sk.GenerateTenantId(nil, nil); !errors.Is(err, sk.ErrTenantIdInvalid) {
		t.Errorf("err = %v, want ErrTenantIdInvalid", err)
	}
}

func TestBareSentinelRendersAsItsCode(t *testing.T) {
	if got := sk.ErrScopeMissing.Error(); got != "scope_missing" {
		t.Errorf("bare sentinel = %q", got)
	}
}

func TestTenantContextCarriesItsAdmissionMetadata(t *testing.T) {
	a := mustTenant(t, tenantARaw)
	ctx, err := sk.NewTenantContext(verifiedPrincipal(), admission(a), requestAt, maxStaleness)
	if err != nil {
		t.Fatalf("NewTenantContext: %v", err)
	}
	if ctx.SessionId() != "ses-7" {
		t.Errorf("SessionId = %q", ctx.SessionId())
	}
	if ctx.Placement() != "cell-01" {
		t.Errorf("Placement = %q", ctx.Placement())
	}
	if !ctx.AdmittedAt().Equal(admittedAt) || ctx.AdmittedAt().Location() != time.UTC {
		t.Errorf("AdmittedAt = %v", ctx.AdmittedAt())
	}
	if ctx.Epochs() != (sk.Epochs{Lifecycle: 2, Authority: 5, Placement: 1}) {
		t.Errorf("Epochs = %+v", ctx.Epochs())
	}
}

// A system context has no tenant to assert against, and says so rather than
// matching anything.
func TestAssertTenantOnAPlatformContextAlwaysFails(t *testing.T) {
	ctx, err := sk.NewSystemTenantContext(sk.ServiceScheduler, sk.PlatformScope())
	if err != nil {
		t.Fatalf("NewSystemTenantContext: %v", err)
	}
	if err := ctx.AssertTenant(tenantARaw); !errors.Is(err, sk.ErrScopeMismatch) {
		t.Errorf("err = %v, want ErrScopeMismatch", err)
	}
}

func TestAssertScopeOnAZeroContextFails(t *testing.T) {
	var zero sk.TenantContext
	a := mustTenant(t, tenantARaw)
	if err := zero.AssertScope(sk.TenantScope(a)); !errors.Is(err, sk.ErrScopeMismatch) {
		t.Errorf("err = %v, want ErrScopeMismatch", err)
	}
}

func TestTenantScopeOfZeroIdRendersUnscoped(t *testing.T) {
	var zero sk.TenantId
	if got := sk.TenantScope(zero).String(); got != "UNSCOPED" {
		t.Errorf("String() = %q, want UNSCOPED", got)
	}
}
