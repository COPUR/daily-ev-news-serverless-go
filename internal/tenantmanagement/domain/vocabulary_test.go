package domain

import (
	"errors"
	"strings"
	"testing"

	tt "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func TestParseRegion(t *testing.T) {
	t.Parallel()
	valid := map[string]string{
		"eu region":  "eu-central-1",
		"us region":  "us-east-1",
		"trimmed":    "  eu-west-1  ",
		"case folds": "EU-CENTRAL-1",
	}
	for name, raw := range valid {
		t.Run("valid "+name, func(t *testing.T) {
			t.Parallel()
			region, err := ParseRegion(raw)
			if err != nil {
				t.Fatal(err)
			}
			if region.String() != strings.ToLower(strings.TrimSpace(raw)) {
				t.Fatalf("got %q", region)
			}
		})
	}
	invalid := map[string]string{
		"empty":            "",
		"blank":            "   ",
		"leading hyphen":   "-eu-central-1",
		"trailing hyphen":  "eu-central-1-",
		"underscore":       "eu_central_1",
		"space inside":     "eu central 1",
		"non-ascii":        "eu-cëntral-1",
		"over the maximum": strings.Repeat("a", MaxRegionLength+1),
	}
	for name, raw := range invalid {
		t.Run("invalid "+name, func(t *testing.T) {
			t.Parallel()
			if _, err := ParseRegion(raw); !errors.Is(err, ErrInvalidRegion) {
				t.Fatalf("want ErrInvalidRegion for %q, got %v", raw, err)
			}
		})
	}
}

// Residency eligibility is a set: duplicates fold, order does not matter, and
// an empty set is a rejection rather than "anywhere".
func TestNewResidencyEligibility(t *testing.T) {
	t.Parallel()
	eligibility, err := NewResidencyEligibility(
		mustRegion(t, "eu-west-1"), mustRegion(t, "eu-central-1"), mustRegion(t, "eu-west-1"))
	if err != nil {
		t.Fatal(err)
	}
	if got := eligibility.Regions(); len(got) != 2 {
		t.Fatalf("duplicates must fold, got %v", got)
	}
	if got := eligibility.Regions(); got[0].String() != "eu-central-1" {
		t.Fatalf("regions must be sorted, got %v", got)
	}
	// The returned slice is a copy: a caller cannot edit the value object.
	eligibility.Regions()[0] = mustRegion(t, "us-east-1")
	if !eligibility.Permits(mustRegion(t, "eu-central-1")) {
		t.Fatal("Regions must return a copy")
	}

	if _, err := NewResidencyEligibility(); !errors.Is(err, ErrInvalidResidency) {
		t.Fatalf("empty: want ErrInvalidResidency, got %v", err)
	}
	if _, err := NewResidencyEligibility(Region{}); !errors.Is(err, ErrInvalidResidency) {
		t.Fatalf("zero region: want ErrInvalidResidency, got %v", err)
	}
	if (ResidencyEligibility{}).Permits(mustRegion(t, "eu-central-1")) {
		t.Fatal("the zero eligibility permits nothing")
	}
	if (ResidencyEligibility{}).IsZero() != true {
		t.Fatal("the zero eligibility is zero")
	}
}

func TestNewSecurityReceipt(t *testing.T) {
	t.Parallel()
	receipt, err := NewSecurityReceipt(scopeOf(t, tt.TenantA()), ReceiptLifecycleStartFence, 3, "  rcp_0000000000000001  ")
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Kind() != ReceiptLifecycleStartFence {
		t.Fatalf("kind: got %v", receipt.Kind())
	}
	if receipt.Sequence() != 3 {
		t.Fatalf("sequence: got %d", receipt.Sequence())
	}
	if receipt.Identity() != "rcp_0000000000000001" {
		t.Fatalf("identity must be trimmed, got %q", receipt.Identity())
	}
	if receipt.IsZero() {
		t.Fatal("a constructed receipt is not zero")
	}

	cases := map[string]struct {
		kind     ReceiptKind
		sequence uint64
		identity string
	}{
		"unknown kind":  {ReceiptKind(200), 1, "rcp_1"},
		"zero kind":     {ReceiptKind(0), 1, "rcp_1"},
		"zero sequence": {ReceiptLifecycleStartFence, 0, "rcp_1"},
		"no identity":   {ReceiptLifecycleStartFence, 1, "  "},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := NewSecurityReceipt(scopeOf(t, tt.TenantA()), tc.kind, tc.sequence, tc.identity); !errors.Is(err, ErrInvalidReceipt) {
				t.Fatalf("want ErrInvalidReceipt, got %v", err)
			}
		})
	}
}

func TestReceiptKindString(t *testing.T) {
	t.Parallel()
	cases := map[ReceiptKind]string{
		ReceiptTenantBootstrap:       "TENANT_BOOTSTRAP",
		ReceiptLifecycleStartFence:   "LIFECYCLE_START_FENCE",
		ReceiptSecurityNegative:      "SECURITY_NEGATIVE",
		ReceiptPlacementStartFence:   "PLACEMENT_START_FENCE",
		ReceiptErasureStartFence:     "ERASURE_START_FENCE",
		ReceiptErasureTerminalIntent: "ERASURE_TERMINAL_INTENT",
		ReceiptKind(0):               "invalid",
		ReceiptKind(200):             "invalid",
	}
	for kind, want := range cases {
		if got := kind.String(); got != want {
			t.Errorf("kind %d: want %q, got %q", kind, want, got)
		}
	}
}

// Every lifecycle state spells itself exactly as the Pool document does, so a
// record, a log line and the document read the same.
func TestLifecycleStateString(t *testing.T) {
	t.Parallel()
	cases := map[LifecycleState]string{
		LifecycleProvisioning:                "provisioning",
		LifecycleActive:                      "active",
		LifecycleStartReceiptPending:         "lifecycle_start_receipt_pending",
		LifecycleSuspending:                  "suspending",
		LifecycleFinalSecurityReceiptPending: "final_security_receipt_pending",
		LifecycleSuspended:                   "suspended",
		LifecycleReactivating:                "reactivating",
		LifecycleOffboardingRequested:        "offboarding_requested",
		LifecycleFencing:                     "fencing",
		LifecycleErasureStartReceiptPending:  "start_receipt_pending",
		LifecycleExportPending:               "export_pending",
		LifecycleDeleting:                    "deleting",
		LifecycleVerifying:                   "verifying",
		LifecycleTerminalReceiptPending:      "terminal_receipt_pending",
		LifecycleTombstoned:                  "tombstoned",
		LifecycleState(0):                    "unknown",
		LifecycleState(200):                  "unknown",
	}
	for state, want := range cases {
		if got := state.String(); got != want {
			t.Errorf("state %d: want %q, got %q", state, want, got)
		}
	}
}

// A requested tenant is an assertion. It parses or it does not; what it never
// does is confer authority, which is why it is a separate type from a scope.
func TestParseRequestedTenant(t *testing.T) {
	t.Parallel()
	requested, err := ParseRequestedTenant("  " + tt.TenantARaw + "  ")
	if err != nil {
		t.Fatal(err)
	}
	if requested.String() != tt.TenantA().String() {
		t.Fatalf("got %q", requested)
	}
	if requested.TenantId().String() != tt.TenantA().String() {
		t.Fatalf("id: got %q", requested.TenantId())
	}
	if requested.IsZero() {
		t.Fatal("a parsed assertion is not zero")
	}
	scope, err := requested.LookupScope()
	if err != nil {
		t.Fatal(err)
	}
	scopeTenant, ok := scope.TenantId()
	if !ok || scopeTenant.String() != tt.TenantA().String() {
		t.Fatalf("scope: got %v", scope)
	}

	invalid := map[string]string{
		"empty":            "",
		"blank":            "   ",
		"not a tenant id":  "tenant-a",
		"wrong prefix":     "tnx_01J8ZQ5X6M2N4P8R9S0T1V2W3X",
		"truncated":        "tnt_01J8ZQ5X6M2N4P8R9S0T1V2W3",
		"over the maximum": strings.Repeat("t", MaxRequestedTenantLength+1),
	}
	for name, raw := range invalid {
		t.Run("invalid "+name, func(t *testing.T) {
			t.Parallel()
			if _, err := ParseRequestedTenant(raw); !errors.Is(err, ErrInvalidRequestedTenant) {
				t.Fatalf("want ErrInvalidRequestedTenant for %q, got %v", raw, err)
			}
		})
	}
	if _, err := (RequestedTenant{}).LookupScope(); !errors.Is(err, ErrInvalidRequestedTenant) {
		t.Fatalf("zero: want ErrInvalidRequestedTenant, got %v", err)
	}
}
