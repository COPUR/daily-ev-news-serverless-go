package application

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	tt "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// The administration fakes are the same registry the admission tests use,
// widened by a listing and a compare-and-set write. They key on the scope
// they were handed, so a use case that passed the wrong scope reads nothing
// rather than reading someone else's record.

type adminAccounts struct{ *registry }
type adminMemberships struct{ *registry }

func (a adminAccounts) Load(ctx context.Context, scope sk.DataScope) (domain.TenantAccount, error) {
	return a.registry.LoadAccount(ctx, scope)
}

func (a adminAccounts) List(_ context.Context, scope sk.DataScope, page PageRequest) (AccountPage, error) {
	if a.err != nil {
		return AccountPage{}, a.err
	}
	if scope.Validate() != nil || !scope.IsPlatform() {
		return AccountPage{}, ErrScopeMismatch
	}
	keys := make([]string, 0, len(a.accounts))
	for key := range a.accounts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	items := make([]AccountSummary, 0, len(keys))
	for _, key := range keys {
		if page.Cursor != "" && key <= page.Cursor {
			continue
		}
		if len(items) == page.Limit {
			return AccountPage{Items: items, NextCursor: items[len(items)-1].TenantId}, nil
		}
		items = append(items, AccountSummaryOf(a.accounts[key]))
	}
	return AccountPage{Items: items}, nil
}

func (a adminAccounts) Save(_ context.Context, scope sk.DataScope, account domain.TenantAccount, expectedTenantEpoch uint64) error {
	if a.err != nil {
		return a.err
	}
	if !account.Scope().Equal(scope) {
		return ErrScopeMismatch
	}
	stored, ok := a.accounts[scope.String()]
	if !ok {
		return ErrTenantNotFound
	}
	if stored.TenantEpoch() != expectedTenantEpoch {
		return ErrVersionConflict
	}
	a.accounts[scope.String()] = account
	return nil
}

func (m adminMemberships) Load(ctx context.Context, scope sk.DataScope, subject string) (domain.TenantMembership, error) {
	return m.registry.LoadMembership(ctx, scope, subject)
}

func (m adminMemberships) List(_ context.Context, scope sk.DataScope, page PageRequest) (MembershipPage, error) {
	if m.err != nil {
		return MembershipPage{}, m.err
	}
	prefix := scope.String() + "|"
	keys := make([]string, 0, len(m.memberships))
	for key := range m.memberships {
		if strings.HasPrefix(key, prefix) {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	items := make([]MembershipSummary, 0, len(keys))
	for _, key := range keys {
		if len(items) == page.Limit {
			break
		}
		items = append(items, MembershipSummaryOf(m.memberships[key]))
	}
	return MembershipPage{Items: items}, nil
}

func (m adminMemberships) Create(_ context.Context, scope sk.DataScope, membership domain.TenantMembership) error {
	if m.err != nil {
		return m.err
	}
	if !membership.Scope().Equal(scope) {
		return ErrScopeMismatch
	}
	key := scope.String() + "|" + membership.Subject()
	if _, exists := m.memberships[key]; exists {
		return ErrMembershipExists
	}
	m.memberships[key] = membership
	return nil
}

func (m adminMemberships) Save(_ context.Context, scope sk.DataScope, membership domain.TenantMembership, expectedVersion uint64) error {
	if m.err != nil {
		return m.err
	}
	if !membership.Scope().Equal(scope) {
		return ErrScopeMismatch
	}
	key := scope.String() + "|" + membership.Subject()
	stored, ok := m.memberships[key]
	if !ok {
		return ErrMembershipNotFound
	}
	if stored.Version() != expectedVersion {
		return ErrVersionConflict
	}
	m.memberships[key] = membership
	return nil
}

func newAdministration(t *testing.T) (*AdministrationService, *registry) {
	t.Helper()
	reg := newRegistry()
	svc, err := NewAdministrationService(adminAccounts{reg}, adminMemberships{reg}, placements{reg}, entitlements{reg})
	if err != nil {
		t.Fatal(err)
	}
	return svc, reg
}

// platformContext is the only context administration answers: a system
// context under the platform scope, for an allowlisted service.
func platformContext(t *testing.T) sk.TenantContext {
	t.Helper()
	ctx, err := sk.NewSystemTenantContext(sk.ServiceReconciler, sk.PlatformScope())
	if err != nil {
		t.Fatal(err)
	}
	return ctx
}

func TestNewAdministrationServiceRefusesAMissingPort(t *testing.T) {
	reg := newRegistry()
	for name, build := range map[string]func() (*AdministrationService, error){
		"no accounts": func() (*AdministrationService, error) {
			return NewAdministrationService(nil, adminMemberships{reg}, placements{reg}, entitlements{reg})
		},
		"no memberships": func() (*AdministrationService, error) {
			return NewAdministrationService(adminAccounts{reg}, nil, placements{reg}, entitlements{reg})
		},
		"no placements": func() (*AdministrationService, error) {
			return NewAdministrationService(adminAccounts{reg}, adminMemberships{reg}, nil, entitlements{reg})
		},
		"no entitlements": func() (*AdministrationService, error) {
			return NewAdministrationService(adminAccounts{reg}, adminMemberships{reg}, placements{reg}, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := build(); !errors.Is(err, ErrMissingPort) {
				t.Fatalf("err = %v, want ErrMissingPort", err)
			}
		})
	}
}

// Every read and every command refuses a context that is not a system context
// in the platform scope. This is the check that keeps a tenant from reading
// its neighbour through administration, so it is asserted on every entry
// point rather than on one of them.
func TestAdministrationRefusesEveryContextButAPlatformSystemOne(t *testing.T) {
	svc, reg := newAdministration(t)
	scope := seed(t, reg, tt.TenantA(), "op-editor")
	_ = scope
	pair := tt.Paired(t)

	refused := map[string]sk.TenantContext{
		"the zero context": {},
		"a tenant context": pair.A.Context,
	}
	for name, tctx := range refused {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			checks := map[string]error{}
			_, err := svc.ListTenants(ctx, tctx, PageRequest{})
			checks["ListTenants"] = err
			_, err = svc.GetTenant(ctx, tctx, tt.TenantARaw)
			checks["GetTenant"] = err
			_, err = svc.ListMemberships(ctx, tctx, tt.TenantARaw, PageRequest{})
			checks["ListMemberships"] = err
			_, err = svc.ChangeLifecycle(ctx, tctx, tt.TenantARaw, StepRequestSuspension, 2)
			checks["ChangeLifecycle"] = err
			_, err = svc.GrantMembership(ctx, tctx, tt.TenantARaw, "op-new", []string{"news:read"})
			checks["GrantMembership"] = err
			_, err = svc.ChangeGrants(ctx, tctx, tt.TenantARaw, "op-editor", []string{"news:read"}, 1)
			checks["ChangeGrants"] = err
			_, err = svc.RevokeMembership(ctx, tctx, tt.TenantARaw, "op-editor", 1)
			checks["RevokeMembership"] = err
			for use, err := range checks {
				if !errors.Is(err, ErrNotPlatformScoped) {
					t.Errorf("%s: err = %v, want ErrNotPlatformScoped", use, err)
				}
			}
		})
	}
}

// A system context under a TENANT scope is refused too. It is a separate case
// because it is the one an over-eager composition root would produce: a
// worker acting for one tenant, handed to a use case that reads across all of
// them.
func TestAdministrationRefusesASystemContextInATenantScope(t *testing.T) {
	svc, reg := newAdministration(t)
	scope := seed(t, reg, tt.TenantA(), "op-editor")
	tctx, err := sk.NewSystemTenantContext(sk.ServiceReconciler, scope)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ListTenants(context.Background(), tctx, PageRequest{}); !errors.Is(err, ErrNotPlatformScoped) {
		t.Fatalf("err = %v, want ErrNotPlatformScoped", err)
	}
}

func TestListTenantsReadsEverySeededAccount(t *testing.T) {
	svc, reg := newAdministration(t)
	seed(t, reg, tt.TenantA(), "op-editor")
	seed(t, reg, tt.TenantB(), "op-editor")

	page, err := svc.ListTenants(context.Background(), platformContext(t), PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(page.Items))
	}
	for _, item := range page.Items {
		if item.State != "active" || !item.MayAdmit {
			t.Errorf("%s: state %q mayAdmit %v, want an active account that admits", item.TenantId, item.State, item.MayAdmit)
		}
		if item.KernelLifecycle != string(sk.LifecycleActive) {
			t.Errorf("%s: kernel lifecycle %q", item.TenantId, item.KernelLifecycle)
		}
	}
}

// The limit is clamped by the service and never by the port, so a caller
// cannot ask for an unbounded scan and a caller that asks for nothing gets a
// page rather than an error.
func TestListTenantsClampsTheLimit(t *testing.T) {
	svc, reg := newAdministration(t)
	seed(t, reg, tt.TenantA(), "op-editor")

	for name, asked := range map[string]int{"none": 0, "negative": -5, "over the maximum": MaxPageLimit + 1000} {
		t.Run(name, func(t *testing.T) {
			if _, err := svc.ListTenants(context.Background(), platformContext(t), PageRequest{Limit: asked}); err != nil {
				t.Fatalf("err = %v", err)
			}
		})
	}
	if got := clampPage(PageRequest{Limit: 0}).Limit; got != DefaultPageLimit {
		t.Errorf("default limit = %d, want %d", got, DefaultPageLimit)
	}
	if got := clampPage(PageRequest{Limit: MaxPageLimit + 1}).Limit; got != MaxPageLimit {
		t.Errorf("clamped limit = %d, want %d", got, MaxPageLimit)
	}
}

func TestGetTenantCarriesTheAccountPlacementEntitlementsAndSteps(t *testing.T) {
	svc, reg := newAdministration(t)
	seed(t, reg, tt.TenantA(), "op-editor")

	detail, err := svc.GetTenant(context.Background(), platformContext(t), tt.TenantARaw)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Account.TenantId != tt.TenantARaw {
		t.Errorf("tenant = %q, want %q", detail.Account.TenantId, tt.TenantARaw)
	}
	if !detail.PlacementKnown || detail.Placement.State != "settled" {
		t.Errorf("placement = %+v known=%v, want a settled placement", detail.Placement, detail.PlacementKnown)
	}
	if !detail.EntitlementsKnown {
		t.Errorf("the seeded tenant has an entitlement profile and the detail says it has none")
	}
	if len(detail.Steps) != 1 || detail.Steps[0] != StepRequestSuspension {
		t.Errorf("steps = %v, want exactly [request_suspension] for an active account", detail.Steps)
	}
}

// An account with no placement and no profile is a state provisioning
// legitimately reaches. It reads as absent and does not fail the read: a zero
// cell rendered as a cell would be worse than saying there is none.
func TestGetTenantReportsAnAbsentPlacementAndProfileRatherThanFailing(t *testing.T) {
	svc, reg := newAdministration(t)
	scope := scopeOf(t, tt.TenantA())
	region, err := domain.ParseRegion("eu-central-1")
	if err != nil {
		t.Fatal(err)
	}
	residency, err := domain.NewResidencyEligibility(region)
	if err != nil {
		t.Fatal(err)
	}
	account, err := domain.ProvisionAccount(scope, residency)
	if err != nil {
		t.Fatal(err)
	}
	reg.accounts[scope.String()] = account

	detail, err := svc.GetTenant(context.Background(), platformContext(t), tt.TenantARaw)
	if err != nil {
		t.Fatal(err)
	}
	if detail.PlacementKnown || detail.EntitlementsKnown {
		t.Errorf("placement known %v, entitlements known %v: both are absent", detail.PlacementKnown, detail.EntitlementsKnown)
	}
	if len(detail.Steps) != 0 {
		t.Errorf("steps = %v, want none: provisioning offers an operator nothing", detail.Steps)
	}
}

func TestGetTenantRefusesAnUnknownTenantAsNotFound(t *testing.T) {
	svc, _ := newAdministration(t)
	if _, err := svc.GetTenant(context.Background(), platformContext(t), tt.TenantARaw); !errors.Is(err, ErrTenantNotFound) {
		t.Fatalf("err = %v, want ErrTenantNotFound", err)
	}
}

func TestGetTenantRefusesAMalformedTenantId(t *testing.T) {
	svc, _ := newAdministration(t)
	for _, raw := range []string{"", "   ", "not-a-tenant", strings.Repeat("t", 200)} {
		if _, err := svc.GetTenant(context.Background(), platformContext(t), raw); !errors.Is(err, ErrMalformedRequest) {
			t.Errorf("%q: err = %v, want ErrMalformedRequest", raw, err)
		}
	}
}

// The step table is the aggregate's, checked against the aggregate rather
// than restated. A step the table offers from a state must be one the
// aggregate performs from that state, and a step it does not offer must be
// one the aggregate refuses.
func TestTheStepTableMatchesTheAggregate(t *testing.T) {
	scope := scopeOf(t, tt.TenantA())
	region, err := domain.ParseRegion("eu-central-1")
	if err != nil {
		t.Fatal(err)
	}
	residency, err := domain.NewResidencyEligibility(region)
	if err != nil {
		t.Fatal(err)
	}
	provisioned, err := domain.ProvisionAccount(scope, residency)
	if err != nil {
		t.Fatal(err)
	}
	active, err := provisioned.Activate()
	if err != nil {
		t.Fatal(err)
	}

	states := map[domain.LifecycleState]domain.TenantAccount{
		domain.LifecycleProvisioning: provisioned,
		domain.LifecycleActive:       active,
	}
	for state, account := range states {
		offered := map[LifecycleStep]bool{}
		for _, step := range StepsFrom(state) {
			offered[step] = true
		}
		for _, row := range lifecycleStepTable {
			next, err := row.apply(account)
			switch {
			case offered[row.step] && err != nil:
				t.Errorf("%v: the table offers %s and the aggregate refused it: %v", state, row.step, err)
			case offered[row.step] && next.State() != row.to:
				t.Errorf("%v: %s reached %v, the table says %v", state, row.step, next.State(), row.to)
			case !offered[row.step] && err == nil:
				t.Errorf("%v: the table withholds %s and the aggregate performed it", state, row.step)
			}
		}
	}
	// And what a screen is told a step reaches is what the table says.
	for _, row := range lifecycleStepTable {
		reaches, ok := StepReaches(row.step)
		if !ok || reaches != row.to.String() {
			t.Errorf("%s reaches %q (%v), want %q", row.step, reaches, ok, row.to.String())
		}
	}
	if _, ok := StepReaches("not_a_step"); ok {
		t.Errorf("a step outside the table reported a destination")
	}
}

func TestParseLifecycleStepAcceptsOnlyTheTable(t *testing.T) {
	for _, raw := range []string{"request_suspension", " request_reactivation ", "request_offboarding"} {
		if _, err := ParseLifecycleStep(raw); err != nil {
			t.Errorf("%q: err = %v", raw, err)
		}
	}
	for _, raw := range []string{"", "activate", "apply_lifecycle_start_fence", "tombstone"} {
		if _, err := ParseLifecycleStep(raw); !errors.Is(err, ErrMalformedRequest) {
			t.Errorf("%q: err = %v, want ErrMalformedRequest", raw, err)
		}
	}
}

// A suspension request moves the account to the waiting state and not to
// suspended, and the answer says so. This is the assertion that keeps a screen
// from reporting a suspension that has not happened.
func TestChangeLifecycleRequestsAndDoesNotComplete(t *testing.T) {
	svc, reg := newAdministration(t)
	scope := seed(t, reg, tt.TenantA(), "op-editor")
	before := reg.accounts[scope.String()]

	summary, err := svc.ChangeLifecycle(context.Background(), platformContext(t), tt.TenantARaw, StepRequestSuspension, before.TenantEpoch())
	if err != nil {
		t.Fatal(err)
	}
	if summary.State != domain.LifecycleStartReceiptPending.String() {
		t.Errorf("state = %q, want %q", summary.State, domain.LifecycleStartReceiptPending.String())
	}
	if summary.MayAdmit {
		t.Errorf("a tenant waiting for its start fence still admits: %+v", summary)
	}
	if summary.TenantEpoch != before.TenantEpoch()+1 {
		t.Errorf("tenant epoch = %d, want %d", summary.TenantEpoch, before.TenantEpoch()+1)
	}
	if stored := reg.accounts[scope.String()]; stored.State() != domain.LifecycleStartReceiptPending {
		t.Errorf("stored state = %v, the command did not persist", stored.State())
	}
}

func TestChangeLifecycleRefusesAStaleEpoch(t *testing.T) {
	svc, reg := newAdministration(t)
	scope := seed(t, reg, tt.TenantA(), "op-editor")
	current := reg.accounts[scope.String()].TenantEpoch()

	if _, err := svc.ChangeLifecycle(context.Background(), platformContext(t), tt.TenantARaw, StepRequestSuspension, current-1); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("err = %v, want ErrVersionConflict", err)
	}
	if stored := reg.accounts[scope.String()]; stored.TenantEpoch() != current {
		t.Errorf("a refused command moved the epoch to %d", stored.TenantEpoch())
	}
}

// A step that is not legal from the current state is an illegal transition
// and not a malformed request, so the operator is sent to re-read rather than
// to fix their input.
func TestChangeLifecycleRefusesAStepThatIsNotLegalHere(t *testing.T) {
	svc, reg := newAdministration(t)
	scope := seed(t, reg, tt.TenantA(), "op-editor")
	epoch := reg.accounts[scope.String()].TenantEpoch()

	if _, err := svc.ChangeLifecycle(context.Background(), platformContext(t), tt.TenantARaw, StepRequestOffboarding, epoch); !errors.Is(err, ErrIllegalTransition) {
		t.Fatalf("err = %v, want ErrIllegalTransition", err)
	}
}

func TestChangeLifecycleRefusesAStepOutsideTheTable(t *testing.T) {
	svc, reg := newAdministration(t)
	scope := seed(t, reg, tt.TenantA(), "op-editor")
	epoch := reg.accounts[scope.String()].TenantEpoch()

	if _, err := svc.ChangeLifecycle(context.Background(), platformContext(t), tt.TenantARaw, LifecycleStep("tombstone"), epoch); !errors.Is(err, ErrMalformedRequest) {
		t.Fatalf("err = %v, want ErrMalformedRequest", err)
	}
}

func TestGrantMembershipCreatesAtVersionOne(t *testing.T) {
	svc, reg := newAdministration(t)
	seed(t, reg, tt.TenantA(), "op-editor")

	summary, err := svc.GrantMembership(context.Background(), platformContext(t), tt.TenantARaw, " op-new ", []string{"news:read", "", "news:write"})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Subject != "op-new" || summary.Version != 1 || !summary.Active {
		t.Errorf("summary = %+v, want an active op-new at version 1", summary)
	}
	if strings.Join(summary.Grants, ",") != "news:read,news:write" {
		t.Errorf("grants = %v, want the two non-blank names, sorted", summary.Grants)
	}
	if summary.TenantId != tt.TenantARaw {
		t.Errorf("tenant = %q, want %q", summary.TenantId, tt.TenantARaw)
	}
}

func TestGrantMembershipRefusesASecondMembershipForTheSameSubject(t *testing.T) {
	svc, reg := newAdministration(t)
	seed(t, reg, tt.TenantA(), "op-editor")

	if _, err := svc.GrantMembership(context.Background(), platformContext(t), tt.TenantARaw, "op-editor", []string{"news:read"}); !errors.Is(err, ErrMembershipExists) {
		t.Fatalf("err = %v, want ErrMembershipExists", err)
	}
}

func TestGrantMembershipRefusesAnEmptyGrantSetAndAnUnknownTenant(t *testing.T) {
	svc, reg := newAdministration(t)
	seed(t, reg, tt.TenantA(), "op-editor")
	ctx, platform := context.Background(), platformContext(t)

	if _, err := svc.GrantMembership(ctx, platform, tt.TenantARaw, "op-new", []string{" ", ""}); !errors.Is(err, ErrMalformedRequest) {
		t.Errorf("empty grants: err = %v, want ErrMalformedRequest", err)
	}
	if _, err := svc.GrantMembership(ctx, platform, tt.TenantBRaw, "op-new", []string{"news:read"}); !errors.Is(err, ErrTenantNotFound) {
		t.Errorf("unknown tenant: err = %v, want ErrTenantNotFound", err)
	}
	if _, err := svc.GrantMembership(ctx, platform, tt.TenantARaw, "  ", []string{"news:read"}); err == nil {
		t.Errorf("a blank subject was accepted")
	}
}

func TestChangeGrantsAdvancesTheVersion(t *testing.T) {
	svc, reg := newAdministration(t)
	scope := seed(t, reg, tt.TenantA(), "op-editor")
	key := scope.String() + "|op-editor"
	before := reg.memberships[key].Version()

	summary, err := svc.ChangeGrants(context.Background(), platformContext(t), tt.TenantARaw, "op-editor", []string{"news:read"}, before)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Version != before+1 {
		t.Errorf("version = %d, want %d", summary.Version, before+1)
	}
	if strings.Join(summary.Grants, ",") != "news:read" {
		t.Errorf("grants = %v", summary.Grants)
	}
}

func TestMembershipCommandsRefuseAStaleVersion(t *testing.T) {
	svc, reg := newAdministration(t)
	scope := seed(t, reg, tt.TenantA(), "op-editor")
	current := reg.memberships[scope.String()+"|op-editor"].Version()
	ctx, platform := context.Background(), platformContext(t)

	if _, err := svc.ChangeGrants(ctx, platform, tt.TenantARaw, "op-editor", []string{"news:read"}, current+7); !errors.Is(err, ErrVersionConflict) {
		t.Errorf("change grants: err = %v, want ErrVersionConflict", err)
	}
	if _, err := svc.RevokeMembership(ctx, platform, tt.TenantARaw, "op-editor", current+7); !errors.Is(err, ErrVersionConflict) {
		t.Errorf("revoke: err = %v, want ErrVersionConflict", err)
	}
}

// The guard the operator surface document recorded as owed: the aggregate
// allows ChangeGrants and a second Revoke on a revoked membership and would
// advance the version each time. Both are refused here, so an operator is
// never told they changed something that was already gone.
func TestMembershipCommandsRefuseARevokedMembership(t *testing.T) {
	svc, reg := newAdministration(t)
	scope := seed(t, reg, tt.TenantA(), "op-editor")
	key := scope.String() + "|op-editor"
	ctx, platform := context.Background(), platformContext(t)

	revoked, err := svc.RevokeMembership(ctx, platform, tt.TenantARaw, "op-editor", reg.memberships[key].Version())
	if err != nil {
		t.Fatal(err)
	}
	if revoked.Active {
		t.Fatalf("a revoked membership reads active: %+v", revoked)
	}
	after := reg.memberships[key].Version()

	if _, err := svc.ChangeGrants(ctx, platform, tt.TenantARaw, "op-editor", []string{"news:read"}, after); !errors.Is(err, ErrIllegalTransition) {
		t.Errorf("change grants on a revoked membership: err = %v, want ErrIllegalTransition", err)
	}
	if _, err := svc.RevokeMembership(ctx, platform, tt.TenantARaw, "op-editor", after); !errors.Is(err, ErrIllegalTransition) {
		t.Errorf("second revoke: err = %v, want ErrIllegalTransition", err)
	}
	if now := reg.memberships[key].Version(); now != after {
		t.Errorf("a refused command moved the version from %d to %d", after, now)
	}
}

func TestMembershipCommandsRefuseAnAbsentMembership(t *testing.T) {
	svc, reg := newAdministration(t)
	seed(t, reg, tt.TenantA(), "op-editor")
	ctx, platform := context.Background(), platformContext(t)

	if _, err := svc.ChangeGrants(ctx, platform, tt.TenantARaw, "nobody", []string{"news:read"}, 1); !errors.Is(err, ErrMembershipNotFound) {
		t.Errorf("err = %v, want ErrMembershipNotFound", err)
	}
	if _, err := svc.RevokeMembership(ctx, platform, tt.TenantARaw, "  ", 1); !errors.Is(err, ErrMalformedRequest) {
		t.Errorf("blank subject: err = %v, want ErrMalformedRequest", err)
	}
}

func TestListMembershipsAnswersNoSuchTenantRatherThanAnEmptyPage(t *testing.T) {
	svc, reg := newAdministration(t)
	seed(t, reg, tt.TenantA(), "op-editor")
	ctx, platform := context.Background(), platformContext(t)

	page, err := svc.ListMemberships(ctx, platform, tt.TenantARaw, PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].Subject != "op-editor" {
		t.Errorf("items = %+v, want one membership for op-editor", page.Items)
	}
	if _, err := svc.ListMemberships(ctx, platform, tt.TenantBRaw, PageRequest{}); !errors.Is(err, ErrTenantNotFound) {
		t.Errorf("unknown tenant: err = %v, want ErrTenantNotFound", err)
	}
}

// Tenant A, Tenant B and the platform scope, positive and negative. Reading
// or changing one tenant never reaches the other, and a record filed under
// the wrong scope is refused rather than answered.
func TestTenantIsolationAdministrationNeverCrossesATenant(t *testing.T) {
	svc, reg := newAdministration(t)
	seed(t, reg, tt.TenantA(), "op-a")
	seed(t, reg, tt.TenantB(), "op-b")
	ctx, platform := context.Background(), platformContext(t)

	// Positive: each tenant reads its own membership.
	for tenant, subject := range map[string]string{tt.TenantARaw: "op-a", tt.TenantBRaw: "op-b"} {
		page, err := svc.ListMemberships(ctx, platform, tenant, PageRequest{})
		if err != nil {
			t.Fatalf("%s: %v", tenant, err)
		}
		if len(page.Items) != 1 || page.Items[0].Subject != subject {
			t.Errorf("%s: items = %+v, want only %s", tenant, page.Items, subject)
		}
	}

	// Negative: Tenant A's subject is not a member of Tenant B.
	if _, err := svc.ChangeGrants(ctx, platform, tt.TenantBRaw, "op-a", []string{"news:read"}, 1); !errors.Is(err, ErrMembershipNotFound) {
		t.Errorf("op-a in Tenant B: err = %v, want ErrMembershipNotFound", err)
	}

	// Negative: a suspension of Tenant A leaves Tenant B untouched.
	scopeA, scopeB := scopeOf(t, tt.TenantA()), scopeOf(t, tt.TenantB())
	epochB := reg.accounts[scopeB.String()].TenantEpoch()
	if _, err := svc.ChangeLifecycle(ctx, platform, tt.TenantARaw, StepRequestSuspension, reg.accounts[scopeA.String()].TenantEpoch()); err != nil {
		t.Fatal(err)
	}
	if got := reg.accounts[scopeB.String()]; got.TenantEpoch() != epochB || !got.MayAdmit() {
		t.Errorf("Tenant B moved when Tenant A was suspended: epoch %d, admits %v", got.TenantEpoch(), got.MayAdmit())
	}

	// Negative: a record carrying another tenant's scope is a cross-tenant
	// read and refuses rather than being answered.
	reg.accounts[scopeB.String()] = reg.accounts[scopeA.String()]
	if _, err := svc.GetTenant(ctx, platform, tt.TenantBRaw); !errors.Is(err, ErrScopeMismatch) {
		t.Errorf("a foreign account: err = %v, want ErrScopeMismatch", err)
	}
}

// A port that cannot answer is an internal failure, never an absent record:
// one is this side's defect and the other is the caller's typo.
func TestAdministrationPassesAPortFailureThroughUntouched(t *testing.T) {
	svc, reg := newAdministration(t)
	seed(t, reg, tt.TenantA(), "op-editor")
	boom := errors.New("the store is unreachable")
	reg.err = boom
	ctx, platform := context.Background(), platformContext(t)

	for name, err := range map[string]error{
		"list": firstErr(func() error { _, e := svc.ListTenants(ctx, platform, PageRequest{}); return e }),
		"get":  firstErr(func() error { _, e := svc.GetTenant(ctx, platform, tt.TenantARaw); return e }),
		"change": firstErr(func() error {
			_, e := svc.ChangeLifecycle(ctx, platform, tt.TenantARaw, StepRequestSuspension, 2)
			return e
		}),
	} {
		if !errors.Is(err, boom) {
			t.Errorf("%s: err = %v, want the port's own error", name, err)
		}
		if errors.Is(err, ErrTenantNotFound) {
			t.Errorf("%s: a port failure was reported as an absent record", name)
		}
	}
}

func firstErr(run func() error) error { return run() }

// scopeOf is the tenant scope a fixture's identifier names.
func scopeOf(t *testing.T, tenant sk.TenantId) sk.DataScope {
	t.Helper()
	scope, err := requested(t, tenant).LookupScope()
	if err != nil {
		t.Fatal(err)
	}
	return scope
}
