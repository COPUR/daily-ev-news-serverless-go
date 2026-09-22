package application

import (
	"context"
	"errors"
	"sort"
	"strings"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// Administration is the second use case of this context: reading and changing
// the tenant records that admission only ever reads.
//
// It is separated from admission by the principal it serves. Admission answers
// a tenant member about their own tenant and collapses every refusal onto one
// answer, because telling a caller which check refused would tell them which
// tenants exist. Administration answers a platform principal holding a
// system context in the platform scope, who reads across tenants by design;
// withholding which record was missing from them would hide a typo and reveal
// nothing. The two therefore have different refusal vocabularies on purpose,
// and no route may serve both (§6 of the operator surface document).
//
// Every command here is compare-and-set. The account's tenantEpoch is the
// guard for a lifecycle change and the membership's version for a membership
// change, because those are the values a context issued earlier is fenced
// against: a command that changed a record without naming the version it read
// would un-fence contexts an operator never saw.
//
// What this use case does NOT do is as important. It writes no outbox: Tenant
// Management declares no domain event type, so there is no fact to publish and
// P-15 is owed, not satisfied. It issues no security receipt: a receipt is the
// journal's to issue and the broker's to consume (ADR-0013 decisions 2 and 7),
// so the four receipt-gated transitions are reachable from here only as the
// request that precedes them. And it declares no grant constant:
// `platform:tenants:read`, `platform:tenants:admin` and
// `tenant:memberships:admin` are named in documents and allocated nowhere
// (WP-0.3), so authority here is the platform system context itself and
// nothing finer.

// Page bounds for every administration listing. They are written down here,
// before any measurement, because a limit chosen after a page was seen to be
// slow is not a limit (P-04).
const (
	// DefaultPageLimit is the page size when a caller names none.
	DefaultPageLimit = 25
	// MaxPageLimit is the largest page a caller may ask for. A caller cannot
	// ask for an unbounded scan.
	MaxPageLimit = 100
)

// PageRequest bounds a listing. The limit is clamped by the service, never by
// the port, so a port that is called directly in a test cannot be asked for
// more than a route could ask for.
type PageRequest struct {
	Limit  int
	Cursor string
}

// AccountSummary is the read projection of one tenant account.
//
// It carries the fifteen-state domain lifecycle AND the four-state kernel
// projection, because they answer different questions and an operator needs
// both: the domain state says where the tenant is, the kernel state says what
// admission will do about it. Neither is rendered instead of the other.
type AccountSummary struct {
	TenantId            string
	State               string
	KernelLifecycle     string
	MayAdmit            bool
	TenantEpoch         uint64
	RecoveryAuthEpoch   uint64
	LastReceiptSequence uint64
	Regions             []string
}

// AccountPage is one page of tenant accounts.
type AccountPage struct {
	Items      []AccountSummary
	NextCursor string
}

// MembershipSummary is the read projection of one membership.
type MembershipSummary struct {
	TenantId string
	Subject  string
	Grants   []string
	Version  uint64
	Active   bool
}

// MembershipPage is one page of a tenant's memberships.
type MembershipPage struct {
	Items      []MembershipSummary
	NextCursor string
}

// PlacementSummary is the read projection of a tenant's placement. It is
// read-only here: BeginPlacementChange is gated by a placement start fence
// this slice has no lane to issue, so the screen shows the state and offers
// no verb (§7.3).
type PlacementSummary struct {
	Cell       string
	Region     string
	State      string
	Epoch      uint64
	TargetCell string
}

// FeatureQuota is one entitled feature and its quota.
type FeatureQuota struct {
	Feature string
	Quota   uint64
}

// EntitlementSummary is the read projection of a tenant's entitlement
// profile. It carries the budget policy reference and never an amount: what a
// budget costs is not this context's fact (§7.4).
type EntitlementSummary struct {
	PolicyVersion uint64
	BudgetPolicy  string
	Quotas        []FeatureQuota
}

// TenantDetail is everything one tenant's administration screen reads, with
// the steps its current lifecycle state allows.
//
// Placement and entitlements are optional rather than required, because an
// account in provisioning legitimately has neither yet. An absent record is
// reported as absent; it is never rendered as a zero cell or a zero version.
type TenantDetail struct {
	Account           AccountSummary
	Placement         PlacementSummary
	PlacementKnown    bool
	Entitlements      EntitlementSummary
	EntitlementsKnown bool
	Steps             []LifecycleStep
}

// LifecycleStep names one lifecycle transition an operator may request.
//
// Only three of TenantAccount's fifteen transitions are here. The rest are
// the broker's: four consume a security receipt the journal issues, and the
// others are steps of a suspension or an offboarding that a worker drives.
// Offering an operator a button for one of those would be offering them a
// button that the aggregate refuses.
type LifecycleStep string

const (
	// StepRequestSuspension opens a suspension. The tenant keeps serving
	// until the start fence receipt; this does not suspend it.
	StepRequestSuspension LifecycleStep = "request_suspension"
	// StepRequestReactivation begins the explicit path back from suspended.
	StepRequestReactivation LifecycleStep = "request_reactivation"
	// StepRequestOffboarding begins the terminal path, from suspended only.
	StepRequestOffboarding LifecycleStep = "request_offboarding"
)

// lifecycleStep is one row of the operator step table: the step, the state it
// is legal from, the state it reaches, and the aggregate method that performs
// it. The table is the single place a screen derives its verbs from, so a
// screen cannot drift from the aggregate by keeping its own list.
type lifecycleStep struct {
	step  LifecycleStep
	from  domain.LifecycleState
	to    domain.LifecycleState
	apply func(domain.TenantAccount) (domain.TenantAccount, error)
}

var lifecycleStepTable = []lifecycleStep{
	{
		step: StepRequestSuspension,
		from: domain.LifecycleActive,
		to:   domain.LifecycleStartReceiptPending,
		apply: func(a domain.TenantAccount) (domain.TenantAccount, error) {
			return a.RequestSuspension()
		},
	},
	{
		step: StepRequestReactivation,
		from: domain.LifecycleSuspended,
		to:   domain.LifecycleReactivating,
		apply: func(a domain.TenantAccount) (domain.TenantAccount, error) {
			return a.RequestReactivation()
		},
	},
	{
		step: StepRequestOffboarding,
		from: domain.LifecycleSuspended,
		to:   domain.LifecycleOffboardingRequested,
		apply: func(a domain.TenantAccount) (domain.TenantAccount, error) {
			return a.RequestOffboarding()
		},
	},
}

// ParseLifecycleStep parses a step name. A name outside the table is refused
// here, so no unknown string ever reaches the aggregate.
func ParseLifecycleStep(raw string) (LifecycleStep, error) {
	trimmed := strings.TrimSpace(raw)
	for _, row := range lifecycleStepTable {
		if string(row.step) == trimmed {
			return row.step, nil
		}
	}
	return "", ErrMalformedRequest
}

// StepsFrom returns, in table order, the steps legal from a lifecycle state.
// A screen offers exactly these and nothing else; a state with no operator
// step yields an empty slice, which is a screen with no verbs rather than a
// screen with disabled ones.
func StepsFrom(state domain.LifecycleState) []LifecycleStep {
	out := make([]LifecycleStep, 0, len(lifecycleStepTable))
	for _, row := range lifecycleStepTable {
		if row.from == state {
			out = append(out, row.step)
		}
	}
	return out
}

// StepReaches returns the state a step moves an account to, and false for a
// step that is not in the table. It is what lets a screen say where a verb
// leads without restating the aggregate.
func StepReaches(step LifecycleStep) (string, bool) {
	for _, row := range lifecycleStepTable {
		if row.step == step {
			return row.to.String(), true
		}
	}
	return "", false
}

// AccountAdministration is the account port administration needs: the
// read-only Load admission already declares, a platform-scope listing across
// tenants, and a compare-and-set save.
//
// The listing takes the platform scope explicitly and not by assumption. In
// the proposed DynamoDB store (DATA-11, tenant control) it is an index read,
// not a scan of the tenant-leading partitions; which index, and what its key
// is, is the data architect's to allocate and no row exists for it yet.
type AccountAdministration interface {
	// Load returns ErrNotFound when no account exists for the scope.
	Load(ctx context.Context, scope sk.DataScope) (domain.TenantAccount, error)
	// List reads one bounded page of accounts under the platform scope.
	List(ctx context.Context, scope sk.DataScope, page PageRequest) (AccountPage, error)
	// Save writes the account only if its stored tenant epoch is still
	// expected. It returns ErrVersionConflict when it is not, so the
	// compare and the write cannot be separated by a caller.
	Save(ctx context.Context, scope sk.DataScope, account domain.TenantAccount, expectedTenantEpoch uint64) error
}

// MembershipAdministration is the membership port administration needs.
type MembershipAdministration interface {
	// Load returns ErrNotFound when the subject has no membership.
	Load(ctx context.Context, scope sk.DataScope, subject string) (domain.TenantMembership, error)
	// List reads one bounded page of a tenant's memberships.
	List(ctx context.Context, scope sk.DataScope, page PageRequest) (MembershipPage, error)
	// Create writes a membership only if the subject has none. It returns
	// ErrMembershipExists otherwise, because a second create would reset the
	// version to 1 and un-fence every context issued against the first.
	Create(ctx context.Context, scope sk.DataScope, membership domain.TenantMembership) error
	// Save writes the membership only if its stored version is still
	// expected.
	Save(ctx context.Context, scope sk.DataScope, membership domain.TenantMembership, expectedVersion uint64) error
}

// AdministrationService is the tenant administration use case.
type AdministrationService struct {
	accounts     AccountAdministration
	memberships  MembershipAdministration
	placements   PlacementRepository
	entitlements EntitlementRepository
}

// NewAdministrationService wires the service to its ports.
//
// Placement and entitlements are the read-only ports admission already
// declares, reused rather than widened: this use case shows both and changes
// neither, so giving it a save port for either would be giving it authority
// it must not have.
func NewAdministrationService(
	accounts AccountAdministration,
	memberships MembershipAdministration,
	placements PlacementRepository,
	entitlements EntitlementRepository,
) (*AdministrationService, error) {
	if accounts == nil || memberships == nil || placements == nil || entitlements == nil {
		return nil, ErrMissingPort
	}
	return &AdministrationService{
		accounts:     accounts,
		memberships:  memberships,
		placements:   placements,
		entitlements: entitlements,
	}, nil
}

// platformScopeOf checks that the caller holds a system context in the
// platform scope and returns that scope. Nothing here is reached with a
// tenant context: administration reads across tenants, and a tenant context
// that could do that would be a tenant that could read its neighbour.
func platformScopeOf(platform sk.TenantContext) (sk.DataScope, error) {
	if platform.IsZero() || !platform.IsSystem() || platform.Scope().Validate() != nil || !platform.Scope().IsPlatform() {
		return sk.DataScope{}, ErrNotPlatformScoped
	}
	return platform.Scope(), nil
}

// tenantScopeOf turns the tenant the caller named into the scope its records
// are filed under.
//
// This is the lookup-scope-from-an-assertion that RequestedTenant reserves to
// this context, and it is legitimate here for the same reason it is in
// admission: the assertion selects a record, it does not confer authority.
// Authority is the platform system context the caller already holds and which
// platformScopeOf checked before this runs. A caller with no such context
// never reaches this function.
func tenantScopeOf(rawTenantId string) (sk.DataScope, error) {
	requested, err := domain.ParseRequestedTenant(rawTenantId)
	if err != nil {
		return sk.DataScope{}, ErrMalformedRequest
	}
	scope, err := requested.LookupScope()
	if err != nil {
		return sk.DataScope{}, ErrMalformedRequest
	}
	return scope, nil
}

// clampPage bounds a page request. A caller asking for nothing gets the
// default; a caller asking for more than the maximum gets the maximum, never
// an error, because an over-large limit is a client that does not know the
// bound rather than a client doing something wrong.
func clampPage(page PageRequest) PageRequest {
	if page.Limit <= 0 {
		page.Limit = DefaultPageLimit
	}
	if page.Limit > MaxPageLimit {
		page.Limit = MaxPageLimit
	}
	return page
}

// notFoundAs translates a port's absent-record answer into the administration
// vocabulary, and passes every other error through untouched. A port failure
// must never be reported as an absent record: one is the caller's typo and
// the other is this side's defect.
func notFoundAs(err error, absent error) error {
	if errors.Is(err, ErrNotFound) {
		return absent
	}
	return err
}

// --- reads ----------------------------------------------------------------

// ListTenants reads one bounded page of tenant accounts.
func (s *AdministrationService) ListTenants(ctx context.Context, platform sk.TenantContext, page PageRequest) (AccountPage, error) {
	scope, err := platformScopeOf(platform)
	if err != nil {
		return AccountPage{}, err
	}
	out, err := s.accounts.List(ctx, scope, clampPage(page))
	if err != nil {
		return AccountPage{}, err
	}
	return out, nil
}

// GetTenant reads one tenant's account, placement and entitlements, and the
// steps its current state allows.
func (s *AdministrationService) GetTenant(ctx context.Context, platform sk.TenantContext, tenantId string) (TenantDetail, error) {
	if _, err := platformScopeOf(platform); err != nil {
		return TenantDetail{}, err
	}
	scope, err := tenantScopeOf(tenantId)
	if err != nil {
		return TenantDetail{}, err
	}
	account, err := s.loadAccount(ctx, scope)
	if err != nil {
		return TenantDetail{}, err
	}

	detail := TenantDetail{
		Account: accountSummary(account),
		Steps:   StepsFrom(account.State()),
	}

	// An absent placement or profile is a state the account can legitimately
	// be in, so it is reported and does not fail the read. A record carrying
	// another tenant's scope is not: that is a cross-tenant read and refuses.
	switch placement, err := s.placements.Load(ctx, scope); {
	case err == nil:
		if !placement.Scope().Equal(scope) {
			return TenantDetail{}, ErrScopeMismatch
		}
		detail.Placement, detail.PlacementKnown = placementSummary(placement), true
	case !errors.Is(err, ErrNotFound):
		return TenantDetail{}, err
	}

	switch profile, err := s.entitlements.Load(ctx, scope); {
	case err == nil:
		if !profile.Scope().Equal(scope) {
			return TenantDetail{}, ErrScopeMismatch
		}
		detail.Entitlements, detail.EntitlementsKnown = entitlementSummary(profile), true
	case !errors.Is(err, ErrNotFound):
		return TenantDetail{}, err
	}

	return detail, nil
}

// ListMemberships reads one bounded page of a tenant's memberships.
func (s *AdministrationService) ListMemberships(ctx context.Context, platform sk.TenantContext, tenantId string, page PageRequest) (MembershipPage, error) {
	if _, err := platformScopeOf(platform); err != nil {
		return MembershipPage{}, err
	}
	scope, err := tenantScopeOf(tenantId)
	if err != nil {
		return MembershipPage{}, err
	}
	// The account is read first so that a listing for a tenant that does not
	// exist answers "no such tenant" rather than an empty page. An empty page
	// means the tenant admits nobody, which is a different fact.
	if _, err := s.loadAccount(ctx, scope); err != nil {
		return MembershipPage{}, err
	}
	out, err := s.memberships.List(ctx, scope, clampPage(page))
	if err != nil {
		return MembershipPage{}, err
	}
	return out, nil
}

// --- commands -------------------------------------------------------------

// ChangeLifecycle performs one operator lifecycle step against the tenant
// epoch the caller read.
//
// It answers the account as it now stands, and the account it answers is not
// the end of the transition: every step here opens a path that a receipt the
// broker consumes has to finish. A caller that renders this answer as
// "suspended" would be wrong; the state name in the answer is the state the
// aggregate actually reached.
func (s *AdministrationService) ChangeLifecycle(ctx context.Context, platform sk.TenantContext, tenantId string, step LifecycleStep, expectedTenantEpoch uint64) (AccountSummary, error) {
	if _, err := platformScopeOf(platform); err != nil {
		return AccountSummary{}, err
	}
	scope, err := tenantScopeOf(tenantId)
	if err != nil {
		return AccountSummary{}, err
	}
	row, ok := stepRow(step)
	if !ok {
		return AccountSummary{}, ErrMalformedRequest
	}
	account, err := s.loadAccount(ctx, scope)
	if err != nil {
		return AccountSummary{}, err
	}
	// The epoch is compared before the aggregate is asked to transition, so a
	// stale caller is told the record moved rather than being told the
	// transition was illegal — which would be true but would send them to
	// re-read the wrong thing.
	if account.TenantEpoch() != expectedTenantEpoch {
		return AccountSummary{}, ErrVersionConflict
	}
	if account.State() != row.from {
		return AccountSummary{}, ErrIllegalTransition
	}
	next, err := row.apply(account)
	if err != nil {
		return AccountSummary{}, err
	}
	if err := s.accounts.Save(ctx, scope, next, expectedTenantEpoch); err != nil {
		return AccountSummary{}, err
	}
	return accountSummary(next), nil
}

// GrantMembership creates a membership for a subject that has none.
func (s *AdministrationService) GrantMembership(ctx context.Context, platform sk.TenantContext, tenantId string, subject string, grants []string) (MembershipSummary, error) {
	if _, err := platformScopeOf(platform); err != nil {
		return MembershipSummary{}, err
	}
	scope, err := tenantScopeOf(tenantId)
	if err != nil {
		return MembershipSummary{}, err
	}
	set, err := grantSetOf(grants)
	if err != nil {
		return MembershipSummary{}, err
	}
	// A membership in a tenant that does not exist would admit its subject
	// to nothing and would outlive nothing; it is refused rather than filed.
	if _, err := s.loadAccount(ctx, scope); err != nil {
		return MembershipSummary{}, err
	}
	membership, err := domain.GrantMembership(scope, strings.TrimSpace(subject), set)
	if err != nil {
		return MembershipSummary{}, err
	}
	if err := s.memberships.Create(ctx, scope, membership); err != nil {
		return MembershipSummary{}, err
	}
	return membershipSummary(membership), nil
}

// ChangeGrants replaces a membership's grants against the version the caller
// read.
//
// A revoked membership is refused. The aggregate allows the change and would
// advance the version again (membership.go); the operator surface document
// recorded that as a guard a use case owes, because an operator told their
// change succeeded on a membership that admits nobody has been told something
// untrue.
func (s *AdministrationService) ChangeGrants(ctx context.Context, platform sk.TenantContext, tenantId string, subject string, grants []string, expectedVersion uint64) (MembershipSummary, error) {
	membership, scope, err := s.loadMembershipForChange(ctx, platform, tenantId, subject, expectedVersion)
	if err != nil {
		return MembershipSummary{}, err
	}
	set, err := grantSetOf(grants)
	if err != nil {
		return MembershipSummary{}, err
	}
	next, err := membership.ChangeGrants(set)
	if err != nil {
		return MembershipSummary{}, err
	}
	if err := s.memberships.Save(ctx, scope, next, expectedVersion); err != nil {
		return MembershipSummary{}, err
	}
	return membershipSummary(next), nil
}

// RevokeMembership ends a membership against the version the caller read. A
// membership that is already revoked is refused rather than revoked twice,
// for the same reason ChangeGrants refuses it.
func (s *AdministrationService) RevokeMembership(ctx context.Context, platform sk.TenantContext, tenantId string, subject string, expectedVersion uint64) (MembershipSummary, error) {
	membership, scope, err := s.loadMembershipForChange(ctx, platform, tenantId, subject, expectedVersion)
	if err != nil {
		return MembershipSummary{}, err
	}
	next := membership.Revoke()
	if err := s.memberships.Save(ctx, scope, next, expectedVersion); err != nil {
		return MembershipSummary{}, err
	}
	return membershipSummary(next), nil
}

// loadMembershipForChange is the guard both membership commands share: the
// platform context, the tenant, the membership, the version it was read at,
// and that it has not been revoked. It is one helper because a check that
// only one of the two commands performed would be a check that one of them
// does not have.
func (s *AdministrationService) loadMembershipForChange(ctx context.Context, platform sk.TenantContext, tenantId string, subject string, expectedVersion uint64) (domain.TenantMembership, sk.DataScope, error) {
	if _, err := platformScopeOf(platform); err != nil {
		return domain.TenantMembership{}, sk.DataScope{}, err
	}
	scope, err := tenantScopeOf(tenantId)
	if err != nil {
		return domain.TenantMembership{}, sk.DataScope{}, err
	}
	trimmed := strings.TrimSpace(subject)
	if trimmed == "" {
		return domain.TenantMembership{}, sk.DataScope{}, ErrMalformedRequest
	}
	membership, err := s.memberships.Load(ctx, scope, trimmed)
	if err != nil {
		return domain.TenantMembership{}, sk.DataScope{}, notFoundAs(err, ErrMembershipNotFound)
	}
	if !membership.Scope().Equal(scope) || membership.Subject() != trimmed {
		return domain.TenantMembership{}, sk.DataScope{}, ErrScopeMismatch
	}
	if membership.Version() != expectedVersion {
		return domain.TenantMembership{}, sk.DataScope{}, ErrVersionConflict
	}
	if !membership.IsActive() {
		return domain.TenantMembership{}, sk.DataScope{}, ErrIllegalTransition
	}
	return membership, scope, nil
}

// loadAccount reads an account and checks it back against the scope it was
// asked for, exactly as admission does. A record carrying another tenant's
// scope is a cross-tenant read whichever use case performed it.
func (s *AdministrationService) loadAccount(ctx context.Context, scope sk.DataScope) (domain.TenantAccount, error) {
	account, err := s.accounts.Load(ctx, scope)
	if err != nil {
		return domain.TenantAccount{}, notFoundAs(err, ErrTenantNotFound)
	}
	if account.Scope().Validate() != nil {
		return domain.TenantAccount{}, ErrTenantNotFound
	}
	if !account.Scope().Equal(scope) {
		return domain.TenantAccount{}, ErrScopeMismatch
	}
	return account, nil
}

func stepRow(step LifecycleStep) (lifecycleStep, bool) {
	for _, row := range lifecycleStepTable {
		if row.step == step {
			return row, true
		}
	}
	return lifecycleStep{}, false
}

// grantSetOf parses the grant names a caller sent. An empty set is refused
// here rather than by the aggregate, so that the refusal an operator sees
// says what they must do instead: a membership keeps at least one grant, and
// removing all access is a revocation.
func grantSetOf(names []string) (sk.GrantSet, error) {
	out := make([]sk.Grant, 0, len(names))
	for _, name := range names {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" {
			continue
		}
		out = append(out, sk.Grant(trimmed))
	}
	if len(out) == 0 {
		return sk.GrantSet{}, ErrMalformedRequest
	}
	set, err := sk.NewGrantSet(out...)
	if err != nil {
		return sk.GrantSet{}, ErrMalformedRequest
	}
	return set, nil
}

// --- projections ----------------------------------------------------------

// AccountSummaryOf projects an account. It is exported because the store that
// answers a listing holds accounts and not summaries, and a store that
// projected them its own way would be a second projection to keep in step.
func AccountSummaryOf(account domain.TenantAccount) AccountSummary { return accountSummary(account) }

// MembershipSummaryOf projects a membership, for the same reason.
func MembershipSummaryOf(membership domain.TenantMembership) MembershipSummary {
	return membershipSummary(membership)
}

func accountSummary(account domain.TenantAccount) AccountSummary {
	regions := make([]string, 0)
	for _, region := range account.Residency().Regions() {
		regions = append(regions, region.String())
	}
	sort.Strings(regions)
	return AccountSummary{
		TenantId:            account.TenantId().String(),
		State:               account.State().String(),
		KernelLifecycle:     string(account.KernelLifecycle()),
		MayAdmit:            account.MayAdmit(),
		TenantEpoch:         account.TenantEpoch(),
		RecoveryAuthEpoch:   account.RecoveryAuthEpoch(),
		LastReceiptSequence: account.LastReceiptSequence(),
		Regions:             regions,
	}
}

func membershipSummary(membership domain.TenantMembership) MembershipSummary {
	grants := make([]string, 0, membership.Grants().Len())
	for _, grant := range membership.Grants().Grants() {
		grants = append(grants, string(grant))
	}
	sort.Strings(grants)
	tenantId, _ := membership.Scope().TenantId()
	return MembershipSummary{
		TenantId: tenantId.String(),
		Subject:  membership.Subject(),
		Grants:   grants,
		Version:  membership.Version(),
		Active:   membership.IsActive(),
	}
}

func placementSummary(placement domain.TenantPlacement) PlacementSummary {
	out := PlacementSummary{
		Cell:   placement.Cell().String(),
		Region: placement.Region().String(),
		State:  placement.State().String(),
		Epoch:  placement.PlacementEpoch(),
	}
	if target, ok := placement.TargetCell(); ok {
		out.TargetCell = target.String()
	}
	return out
}

func entitlementSummary(profile domain.EntitlementProfile) EntitlementSummary {
	features := profile.Features()
	quotas := make([]FeatureQuota, 0, len(features))
	for _, feature := range features {
		amount, _ := profile.QuotaFor(feature)
		quotas = append(quotas, FeatureQuota{Feature: feature.String(), Quota: amount})
	}
	sort.Slice(quotas, func(i, j int) bool { return quotas[i].Feature < quotas[j].Feature })
	return EntitlementSummary{
		PolicyVersion: profile.PolicyVersion(),
		BudgetPolicy:  profile.BudgetPolicy().String(),
		Quotas:        quotas,
	}
}
