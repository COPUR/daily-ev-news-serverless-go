package domain

import (
	"errors"
	"strings"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	tt "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func mustFeature(t *testing.T, raw string) FeatureKey {
	t.Helper()
	feature, err := ParseFeatureKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	return feature
}

func mustBudget(t *testing.T, raw string) BudgetPolicyRef {
	t.Helper()
	ref, err := ParseBudgetPolicyRef(raw)
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

func profileOf(t *testing.T) EntitlementProfile {
	t.Helper()
	profile, err := GrantEntitlements(
		scopeOf(t, tt.TenantA()),
		4,
		mustBudget(t, "budget-standard"),
		map[FeatureKey]uint64{
			mustFeature(t, "acquisition-runs"): 20,
			mustFeature(t, "model-tasks"):      5,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	return profile
}

func TestParseFeatureKeyAndBudgetRef(t *testing.T) {
	t.Parallel()
	if mustFeature(t, "  Acquisition-Runs  ").String() != "acquisition-runs" {
		t.Fatal("a feature key is canonical lowercase")
	}
	if mustBudget(t, " Budget-Standard ").String() != "budget-standard" {
		t.Fatal("a budget reference is canonical lowercase")
	}
	for _, raw := range []string{"", "  ", "-runs", "runs-", "acq_runs", "acq runs", strings.Repeat("a", 65)} {
		if _, err := ParseFeatureKey(raw); !errors.Is(err, ErrInvalidEntitlement) {
			t.Fatalf("feature %q: want ErrInvalidEntitlement, got %v", raw, err)
		}
		if _, err := ParseBudgetPolicyRef(raw); !errors.Is(err, ErrInvalidEntitlement) {
			t.Fatalf("budget %q: want ErrInvalidEntitlement, got %v", raw, err)
		}
	}
	if !(FeatureKey{}).IsZero() || !(BudgetPolicyRef{}).IsZero() {
		t.Fatal("the zero values are zero")
	}
	if !mustFeature(t, "model-tasks").Equal(mustFeature(t, "model-tasks")) {
		t.Fatal("equal keys compare equal")
	}
}

// A profile lists what a tenant may do and how much of it. Anything not
// listed is not entitled: the absence of a quota is a refusal, never an
// unlimited allowance.
func TestEntitlementProfilePermitsOnlyWhatItLists(t *testing.T) {
	t.Parallel()
	profile := profileOf(t)

	if !profile.Permits(mustFeature(t, "acquisition-runs")) {
		t.Fatal("a listed feature is entitled")
	}
	if profile.Permits(mustFeature(t, "publishing")) {
		t.Fatal("an unlisted feature is not entitled")
	}
	if profile.Permits(FeatureKey{}) {
		t.Fatal("the zero feature is never entitled")
	}
	if (EntitlementProfile{}).Permits(mustFeature(t, "acquisition-runs")) {
		t.Fatal("the zero profile entitles nothing")
	}

	quota, ok := profile.QuotaFor(mustFeature(t, "model-tasks"))
	if !ok || quota != 5 {
		t.Fatalf("quota: got %d %v", quota, ok)
	}
	if _, ok := profile.QuotaFor(mustFeature(t, "publishing")); ok {
		t.Fatal("an unlisted feature has no quota")
	}

	if profile.PolicyVersion() != 4 {
		t.Fatalf("policy version: got %d", profile.PolicyVersion())
	}
	if !profile.BudgetPolicy().Equal(mustBudget(t, "budget-standard")) {
		t.Fatalf("budget: got %q", profile.BudgetPolicy())
	}
	if !profile.Scope().Equal(profile.TenantScope()) {
		t.Fatal("both scope accessors must agree")
	}
	if got := profile.Features(); len(got) != 2 || !got[0].Equal(mustFeature(t, "acquisition-runs")) {
		t.Fatalf("features must be sorted and complete, got %v", got)
	}
}

// PermitsAmount is the per-request cap: a single reservation may not exceed
// the feature's quota, and zero is not a request.
func TestEntitlementProfilePermitsAmount(t *testing.T) {
	t.Parallel()
	profile := profileOf(t)
	feature := mustFeature(t, "model-tasks")

	cases := map[string]struct {
		feature FeatureKey
		amount  uint64
		want    error
	}{
		"within the quota": {feature, 5, nil},
		"under the quota":  {feature, 1, nil},
		"over the quota":   {feature, 6, ErrQuotaExceeded},
		"zero":             {feature, 0, ErrInvalidReservation},
		"unlisted feature": {mustFeature(t, "publishing"), 1, ErrFeatureNotEntitled},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := profile.PermitsAmount(tc.feature, tc.amount)
			if tc.want == nil {
				if err != nil {
					t.Fatalf("want no error, got %v", err)
				}
				return
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("want %v, got %v", tc.want, err)
			}
		})
	}
}

// A revision only ever moves the policy version forward, because the version
// is what an admission decision carries and what a stale one is fenced by.
func TestEntitlementProfileRevisionMovesForward(t *testing.T) {
	t.Parallel()
	profile := profileOf(t)
	quotas := map[FeatureKey]uint64{mustFeature(t, "acquisition-runs"): 50}

	revised, err := profile.Revise(5, mustBudget(t, "budget-large"), quotas)
	if err != nil {
		t.Fatal(err)
	}
	if revised.PolicyVersion() != 5 {
		t.Fatalf("version: got %d", revised.PolicyVersion())
	}
	if revised.Permits(mustFeature(t, "model-tasks")) {
		t.Fatal("a revision replaces the entitlement set")
	}
	if !profile.Permits(mustFeature(t, "model-tasks")) {
		t.Fatal("Revise must not mutate the receiver")
	}

	for _, backwards := range []uint64{0, 4, 3} {
		if _, err := profile.Revise(backwards, mustBudget(t, "budget-large"), quotas); !errors.Is(err, ErrInvalidEntitlement) {
			t.Fatalf("version %d: want ErrInvalidEntitlement, got %v", backwards, err)
		}
	}
}

func TestGrantEntitlementsRejectsIncompleteInput(t *testing.T) {
	t.Parallel()
	scope := scopeOf(t, tt.TenantA())
	quotas := map[FeatureKey]uint64{mustFeature(t, "acquisition-runs"): 20}

	cases := map[string]struct {
		scope   sk.DataScope
		version uint64
		budget  BudgetPolicyRef
		quotas  map[FeatureKey]uint64
		want    error
	}{
		"no scope":        {sk.DataScope{}, 1, mustBudget(t, "budget-standard"), quotas, sk.ErrScopeMissing},
		"zero version":    {scope, 0, mustBudget(t, "budget-standard"), quotas, ErrInvalidEntitlement},
		"no budget":       {scope, 1, BudgetPolicyRef{}, quotas, ErrInvalidEntitlement},
		"no quotas":       {scope, 1, mustBudget(t, "budget-standard"), map[FeatureKey]uint64{}, ErrInvalidEntitlement},
		"zero feature":    {scope, 1, mustBudget(t, "budget-standard"), map[FeatureKey]uint64{{}: 1}, ErrInvalidEntitlement},
		"zero quota":      {scope, 1, mustBudget(t, "budget-standard"), map[FeatureKey]uint64{mustFeature(t, "model-tasks"): 0}, ErrInvalidEntitlement},
		"nil quota table": {scope, 1, mustBudget(t, "budget-standard"), nil, ErrInvalidEntitlement},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := GrantEntitlements(tc.scope, tc.version, tc.budget, tc.quotas); !errors.Is(err, tc.want) {
				t.Fatalf("want %v, got %v", tc.want, err)
			}
		})
	}

	// The quota table is copied, so a caller cannot edit the profile after
	// it is built.
	mutable := map[FeatureKey]uint64{mustFeature(t, "model-tasks"): 5}
	profile, err := GrantEntitlements(scope, 1, mustBudget(t, "budget-standard"), mutable)
	if err != nil {
		t.Fatal(err)
	}
	mutable[mustFeature(t, "model-tasks")] = 9999
	if quota, _ := profile.QuotaFor(mustFeature(t, "model-tasks")); quota != 5 {
		t.Fatalf("the quota table must be copied, got %d", quota)
	}
}
