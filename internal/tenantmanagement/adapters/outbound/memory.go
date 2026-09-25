// Package outbound holds Tenant Management's driven adapters: the
// implementations of the repository, allowlist and administration ports the
// admission and administration use cases declare.
//
// Only an in-memory store exists here. It is the developer-harness store the
// local console admits through (ADR-0033 decision 4) and the substitute a
// composition root binds until Gate G0 opens the cloud tier; a DynamoDB store
// against DATA-11 (tenant control) and DATA-12 (tenant usage) is Proposed and
// not written. It files every record under the key that store would use
// (keys.go): current authority in the tenant's AUTH namespace and the tenant
// registry in the platform ORCH namespace. What it does not have is the
// writer split those namespaces exist for. DATA-11 gives API and continuation
// roles the ORCH namespace alone and FN-WRK-29 sole raw write on AUTH
// (ADR-0010); this store has one writer, which stands in for both, so the
// split this package proves is the key shape a LeadingKeys policy will match,
// not the policy.
package outbound

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// MemoryStore holds each tenant's records under their AUTH keys, in memory,
// safely across goroutines. It implements the six ports admission declares and
// the two administration declares; the accessors hand each port out as its own
// narrow interface, so a composition root that wires only admission cannot
// reach a write.
//
// The two listings read an index, never the base records: accounts through
// the platform tenant registry and memberships through the tenant's
// membership list index. Each map below is one keyed item family, and each is
// read only by exact key or by one index partition.
type MemoryStore struct {
	mu           sync.RWMutex
	accounts     map[string]domain.TenantAccount
	memberships  map[string]domain.TenantMembership
	placements   map[string]domain.TenantPlacement
	entitlements map[string]domain.EntitlementProfile
	authorities  map[string]domain.TenantAuthorityBinding
	allowlist    map[string]struct{}
	// registry is PLATFORM#ORCH#TENANTS#<bucket> → tenant id → tenant.
	registry map[string]map[string]sk.TenantId
	// membershipIndex is TENANT#<t>#LIST#MEMBERSHIP → subject → membership key.
	membershipIndex map[string]map[string]string
}

// NewMemoryStore builds an empty store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		accounts:        map[string]domain.TenantAccount{},
		memberships:     map[string]domain.TenantMembership{},
		placements:      map[string]domain.TenantPlacement{},
		entitlements:    map[string]domain.EntitlementProfile{},
		authorities:     map[string]domain.TenantAuthorityBinding{},
		allowlist:       map[string]struct{}{},
		registry:        map[string]map[string]sk.TenantId{},
		membershipIndex: map[string]map[string]string{},
	}
}

// fileUnder checks that a record may be filed under the scope named and
// renders its key: the scope must be usable, and the record must carry that
// same scope. A record carrying no valid scope, or another tenant's, is
// refused as a scope mismatch rather than filed where it does not belong.
func fileUnder(scope sk.DataScope, recordScope sk.DataScope, key func() (string, error)) (string, error) {
	if _, err := tenantOf(scope); err != nil {
		return "", err
	}
	if recordScope.Validate() != nil || !recordScope.Equal(scope) {
		return "", application.ErrScopeMismatch
	}
	return key()
}

// lookup renders a key for a read. A key part the grammar cannot carry, such
// as a blank subject, addresses no record, so it reads as not found; a scope
// that is unusable stays the defect it is.
func lookup(key string, err error) (string, bool, error) {
	if errors.Is(err, errKey) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return key, true, nil
}

// indexMembership files the membership's listing entry beside it. The caller
// holds the lock.
func (s *MemoryStore) indexMembership(scope sk.DataScope, key string, membership domain.TenantMembership) error {
	list, err := MembershipListKey(scope)
	if err != nil {
		return err
	}
	if s.membershipIndex[list] == nil {
		s.membershipIndex[list] = map[string]string{}
	}
	s.membershipIndex[list][membership.Subject()] = key
	return nil
}

// PutAccount files the account under its AUTH key, replacing any earlier
// record, and enters the tenant in the platform registry.
//
// The two are separate writes in the store this stands in for: the registry
// entry is platform-scoped and the account is tenant-scoped, and one
// transaction never spans two scopes (ADR-0003 clause 7). The registry entry
// comes first, as provisioning binds it before any authority exists, so a
// listing can meet a registered tenant whose account is not written yet and
// skips it; it can never meet an account the registry does not hold.
func (s *MemoryStore) PutAccount(scope sk.DataScope, account domain.TenantAccount) error {
	key, err := fileUnder(scope, account.Scope(), func() (string, error) { return AccountKey(scope) })
	if err != nil {
		return err
	}
	tenant, _ := scope.TenantId() // fileUnder has proved it is a tenant scope
	entry, err := RegistryKey(sk.PlatformScope(), tenant)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.registry[entry] == nil {
		s.registry[entry] = map[string]sk.TenantId{}
	}
	s.registry[entry][tenant.String()] = tenant
	s.accounts[key] = account
	return nil
}

// PutMembership files the membership under the key of the subject it binds,
// replacing any earlier record for that subject, with its listing entry.
func (s *MemoryStore) PutMembership(scope sk.DataScope, membership domain.TenantMembership) error {
	key, err := fileUnder(scope, membership.Scope(), func() (string, error) {
		return MembershipKey(scope, membership.Subject())
	})
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.indexMembership(scope, key, membership); err != nil {
		return err
	}
	s.memberships[key] = membership
	return nil
}

// PutPlacement files the placement under its AUTH key.
func (s *MemoryStore) PutPlacement(scope sk.DataScope, placement domain.TenantPlacement) error {
	key, err := fileUnder(scope, placement.Scope(), func() (string, error) { return PlacementKey(scope) })
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.placements[key] = placement
	return nil
}

// PutEntitlements files the entitlement profile under its AUTH key.
func (s *MemoryStore) PutEntitlements(scope sk.DataScope, profile domain.EntitlementProfile) error {
	key, err := fileUnder(scope, profile.Scope(), func() (string, error) { return EntitlementsKey(scope) })
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entitlements[key] = profile
	return nil
}

// PutAuthority files the authority binding under the key of the bounded
// context it binds.
func (s *MemoryStore) PutAuthority(scope sk.DataScope, binding domain.TenantAuthorityBinding) error {
	key, err := fileUnder(scope, binding.Scope(), func() (string, error) {
		return AuthorityBindingKey(scope, binding.Context())
	})
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.authorities[key] = binding
	return nil
}

// Allow allowlists one service for one command family under the tenant's
// AUTH namespace. A blank service or family is refused: an entry that names
// nothing would bind nothing, or everything.
func (s *MemoryStore) Allow(scope sk.DataScope, service sk.SystemService, commandFamily string) error {
	key, err := AllowlistKey(scope, service, commandFamily)
	if errors.Is(err, errKey) {
		return errors.New("tenantmanagement/outbound: an allowlist entry names a service and a command family")
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.allowlist[key] = struct{}{}
	return nil
}

// Accounts is the store as the account repository port.
func (s *MemoryStore) Accounts() application.AccountRepository { return accounts{s} }

// Memberships is the store as the membership repository port.
func (s *MemoryStore) Memberships() application.MembershipRepository { return memberships{s} }

// Placements is the store as the placement repository port.
func (s *MemoryStore) Placements() application.PlacementRepository { return placements{s} }

// Entitlements is the store as the entitlement repository port.
func (s *MemoryStore) Entitlements() application.EntitlementRepository { return entitlements{s} }

// Authorities is the store as the authority repository port.
func (s *MemoryStore) Authorities() application.AuthorityRepository { return authorities{s} }

// Allowlist is the store as the service allowlist port.
func (s *MemoryStore) Allowlist() application.ServiceAllowlist { return allowlist{s} }

// The ports are handed out as separate unexported types rather than by
// making *MemoryStore satisfy all six, so that a composition root passes each
// port explicitly and a test double can replace one without the others.

type accounts struct{ *MemoryStore }
type memberships struct{ *MemoryStore }
type placements struct{ *MemoryStore }
type entitlements struct{ *MemoryStore }
type authorities struct{ *MemoryStore }
type allowlist struct{ *MemoryStore }

func (a accounts) Load(_ context.Context, scope sk.DataScope) (domain.TenantAccount, error) {
	key, err := AccountKey(scope)
	if err != nil {
		return domain.TenantAccount{}, err
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	account, ok := a.accounts[key]
	if !ok {
		return domain.TenantAccount{}, application.ErrNotFound
	}
	return account, nil
}

func (m memberships) Load(_ context.Context, scope sk.DataScope, subject string) (domain.TenantMembership, error) {
	key, usable, err := lookup(MembershipKey(scope, subject))
	if err != nil {
		return domain.TenantMembership{}, err
	}
	if !usable {
		return domain.TenantMembership{}, application.ErrNotFound
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	membership, ok := m.memberships[key]
	if !ok {
		return domain.TenantMembership{}, application.ErrNotFound
	}
	return membership, nil
}

func (p placements) Load(_ context.Context, scope sk.DataScope) (domain.TenantPlacement, error) {
	key, err := PlacementKey(scope)
	if err != nil {
		return domain.TenantPlacement{}, err
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	placement, ok := p.placements[key]
	if !ok {
		return domain.TenantPlacement{}, application.ErrNotFound
	}
	return placement, nil
}

func (e entitlements) Load(_ context.Context, scope sk.DataScope) (domain.EntitlementProfile, error) {
	key, err := EntitlementsKey(scope)
	if err != nil {
		return domain.EntitlementProfile{}, err
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	profile, ok := e.entitlements[key]
	if !ok {
		return domain.EntitlementProfile{}, application.ErrNotFound
	}
	return profile, nil
}

func (a authorities) Load(_ context.Context, scope sk.DataScope, boundedContext domain.BoundedContext) (domain.TenantAuthorityBinding, error) {
	key, usable, err := lookup(AuthorityBindingKey(scope, boundedContext))
	if err != nil {
		return domain.TenantAuthorityBinding{}, err
	}
	if !usable {
		return domain.TenantAuthorityBinding{}, application.ErrNotFound
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	binding, ok := a.authorities[key]
	if !ok {
		return domain.TenantAuthorityBinding{}, application.ErrNotFound
	}
	return binding, nil
}

func (l allowlist) Allows(_ context.Context, scope sk.DataScope, service sk.SystemService, commandFamily string) (bool, error) {
	key, usable, err := lookup(AllowlistKey(scope, service, commandFamily))
	if err != nil || !usable {
		return false, err
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	_, ok := l.allowlist[key]
	return ok, nil
}

// --- administration ------------------------------------------------------------
//
// The administration ports are the same records under a second, wider set of
// operations: a listing across tenants and a compare-and-set write. They are
// handed out as their own types for the same reason the read-only ports are,
// so a composition root that wires only admission cannot reach a write.
//
// The account listing is the one operation here that is not tenant-leading.
// It reads under the platform scope, and it reads the platform tenant registry
// (PLATFORM#ORCH#TENANTS#<bucket>), never the tenant partitions: it pages the
// registry in tenant-id order and loads each account by its exact AUTH key.
// The cursor is the last tenant id returned, which is the registry's own sort
// key and says nothing about how accounts are filed.

// Administration is the store as the account administration port.
func (s *MemoryStore) Administration() application.AccountAdministration { return administration{s} }

// MembershipAdministration is the store as the membership administration port.
func (s *MemoryStore) MembershipAdministration() application.MembershipAdministration {
	return membershipAdministration{s}
}

type administration struct{ *MemoryStore }
type membershipAdministration struct{ *MemoryStore }

// platformListingScope refuses anything but the platform scope. A listing
// across tenants under a tenant scope would be a tenant reading its
// neighbours, so it is refused here as well as by the use case.
func platformListingScope(scope sk.DataScope) error {
	if scope.Validate() != nil {
		return ErrUnscoped
	}
	if !scope.IsPlatform() {
		return application.ErrScopeMismatch
	}
	return nil
}

// pageOf walks a sorted key slice from just after the cursor and returns at
// most limit keys and the cursor to continue from. An empty next cursor means
// the page was the last one.
func pageOf(keys []string, page application.PageRequest) ([]string, string) {
	sort.Strings(keys)
	start := 0
	if page.Cursor != "" {
		start = sort.SearchStrings(keys, page.Cursor)
		for start < len(keys) && keys[start] <= page.Cursor {
			start++
		}
	}
	end := start + page.Limit
	if page.Limit <= 0 || end > len(keys) {
		end = len(keys)
	}
	out := keys[start:end]
	if end < len(keys) && len(out) > 0 {
		return out, out[len(out)-1]
	}
	return out, ""
}

func (a administration) Load(ctx context.Context, scope sk.DataScope) (domain.TenantAccount, error) {
	return accounts{a.MemoryStore}.Load(ctx, scope)
}

// List reads one page of accounts in tenant-id order from the registry. A
// registered tenant whose account is not written yet is skipped; see
// PutAccount.
func (a administration) List(_ context.Context, scope sk.DataScope, page application.PageRequest) (application.AccountPage, error) {
	if err := platformListingScope(scope); err != nil {
		return application.AccountPage{}, err
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	registered := map[string]sk.TenantId{}
	for bucket := 0; bucket < registryBuckets; bucket++ {
		partition, err := registryPartition(scope, fmt.Sprintf("%02d", bucket))
		if err != nil {
			return application.AccountPage{}, err
		}
		for raw, tenant := range a.registry[partition] {
			registered[raw] = tenant
		}
	}
	ids := make([]string, 0, len(registered))
	for raw := range registered {
		ids = append(ids, raw)
	}
	window, next := pageOf(ids, page)
	items := make([]application.AccountSummary, 0, len(window))
	for _, raw := range window {
		key, err := AccountKey(sk.TenantScope(registered[raw]))
		if err != nil {
			return application.AccountPage{}, err
		}
		if account, ok := a.accounts[key]; ok {
			items = append(items, application.AccountSummaryOf(account))
		}
	}
	return application.AccountPage{Items: items, NextCursor: next}, nil
}

// Save writes the account only if the stored one still carries the expected
// tenant epoch. The compare and the write are under one lock, so two callers
// holding the same epoch cannot both succeed.
func (a administration) Save(_ context.Context, scope sk.DataScope, account domain.TenantAccount, expectedTenantEpoch uint64) error {
	key, err := fileUnder(scope, account.Scope(), func() (string, error) { return AccountKey(scope) })
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	stored, ok := a.accounts[key]
	if !ok {
		return application.ErrTenantNotFound
	}
	if stored.TenantEpoch() != expectedTenantEpoch {
		return application.ErrVersionConflict
	}
	a.accounts[key] = account
	return nil
}

func (m membershipAdministration) Load(ctx context.Context, scope sk.DataScope, subject string) (domain.TenantMembership, error) {
	return memberships{m.MemoryStore}.Load(ctx, scope, subject)
}

// List reads one page of a tenant's memberships in subject order from the
// tenant's membership list index. The cursor a caller sees is a subject, the
// index's own sort key, never a store key.
func (m membershipAdministration) List(_ context.Context, scope sk.DataScope, page application.PageRequest) (application.MembershipPage, error) {
	list, err := MembershipListKey(scope)
	if err != nil {
		return application.MembershipPage{}, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	entries := m.membershipIndex[list]
	subjects := make([]string, 0, len(entries))
	for subject := range entries {
		subjects = append(subjects, subject)
	}
	window, next := pageOf(subjects, page)
	items := make([]application.MembershipSummary, 0, len(window))
	for _, subject := range window {
		items = append(items, application.MembershipSummaryOf(m.memberships[entries[subject]]))
	}
	return application.MembershipPage{Items: items, NextCursor: next}, nil
}

// Create files a membership only if the subject has none.
func (m membershipAdministration) Create(_ context.Context, scope sk.DataScope, membership domain.TenantMembership) error {
	key, err := fileUnder(scope, membership.Scope(), func() (string, error) {
		return MembershipKey(scope, membership.Subject())
	})
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.memberships[key]; exists {
		return application.ErrMembershipExists
	}
	if err := m.indexMembership(scope, key, membership); err != nil {
		return err
	}
	m.memberships[key] = membership
	return nil
}

// Save writes the membership only if the stored one still carries the
// expected version.
func (m membershipAdministration) Save(_ context.Context, scope sk.DataScope, membership domain.TenantMembership, expectedVersion uint64) error {
	key, err := fileUnder(scope, membership.Scope(), func() (string, error) {
		return MembershipKey(scope, membership.Subject())
	})
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	stored, ok := m.memberships[key]
	if !ok {
		return application.ErrMembershipNotFound
	}
	if stored.Version() != expectedVersion {
		return application.ErrVersionConflict
	}
	m.memberships[key] = membership
	return nil
}
