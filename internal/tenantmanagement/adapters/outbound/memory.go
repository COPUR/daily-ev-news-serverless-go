// Package outbound holds Tenant Management's driven adapters: the
// implementations of the repository, allowlist and administration ports the
// admission and administration use cases declare.
//
// Only an in-memory store exists here. It is the developer-harness store the
// local console admits through (ADR-0033 decision 4) and the substitute a
// composition root binds until Gate G0 opens the cloud tier; a DynamoDB store
// against DATA-11 (tenant control) and DATA-12 (tenant usage) is Proposed and
// not written. The partition key it files under is the one that store would
// use. The seam is wider than the key: DATA-11 keeps the orchestration and
// the protected authority namespaces physically apart, with one designated
// raw writer for the protected one (ADR-0010), and this store has one writer
// and one namespace. That split is the real store's, not the harness's.
package outbound

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// ErrUnscoped refuses an operation on a scope nobody set. It is not
// application.ErrNotFound on purpose: a forgotten scope parameter must read as
// a defect on this side, never as an absent record the caller may create.
var ErrUnscoped = errors.New("tenantmanagement/outbound: no data scope was supplied")

// errPlatformScope refuses the platform scope. Every record this context
// stores is tenant-owned and files under a tenant-leading partition; the
// platform has no partition here, so a platform-scoped read or write
// addresses nothing.
var errPlatformScope = errors.New("tenantmanagement/outbound: the platform scope has no tenant partition")

// TenantPartitionKey renders the tenant-leading partition every record of this
// context files under: TENANT#<tenant id>. It refuses the platform scope and an
// unset scope, so nothing tenant-owned is ever filed anywhere but under its
// tenant (P-07).
func TenantPartitionKey(scope sk.DataScope) (string, error) {
	if err := scope.Validate(); err != nil {
		return "", ErrUnscoped
	}
	if !scope.IsTenant() {
		return "", errPlatformScope
	}
	return scope.String(), nil
}

// MemoryStore holds one tenant's records per partition, in memory, safely
// across goroutines. It implements the six ports admission declares and the
// two administration declares; the accessors hand each port out as its own
// narrow interface, so a composition root that wires only admission cannot
// reach a write.
type MemoryStore struct {
	mu           sync.RWMutex
	accounts     map[string]domain.TenantAccount
	memberships  map[string]domain.TenantMembership
	placements   map[string]domain.TenantPlacement
	entitlements map[string]domain.EntitlementProfile
	authorities  map[string]domain.TenantAuthorityBinding
	allowlist    map[string]struct{}
}

// NewMemoryStore builds an empty store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		accounts:     map[string]domain.TenantAccount{},
		memberships:  map[string]domain.TenantMembership{},
		placements:   map[string]domain.TenantPlacement{},
		entitlements: map[string]domain.EntitlementProfile{},
		authorities:  map[string]domain.TenantAuthorityBinding{},
		allowlist:    map[string]struct{}{},
	}
}

// partitionFor checks that a record may be filed under the partition named:
// the partition must be usable, and the record must carry that same scope. A
// record carrying no valid scope, or another tenant's, is refused as a scope
// mismatch rather than filed where it does not belong.
func partitionFor(scope sk.DataScope, recordScope sk.DataScope) (string, error) {
	key, err := TenantPartitionKey(scope)
	if err != nil {
		return "", err
	}
	if recordScope.Validate() != nil || !recordScope.Equal(scope) {
		return "", application.ErrScopeMismatch
	}
	return key, nil
}

func membershipKey(partition, subject string) string { return partition + "|" + subject }

func authorityKey(partition string, boundedContext domain.BoundedContext) string {
	return partition + "|" + boundedContext.String()
}

func allowKey(partition string, service sk.SystemService, family string) string {
	return partition + "|" + string(service) + "|" + family
}

// PutAccount files the account under the tenant's partition, replacing any
// earlier record.
func (s *MemoryStore) PutAccount(scope sk.DataScope, account domain.TenantAccount) error {
	key, err := partitionFor(scope, account.Scope())
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.accounts[key] = account
	return nil
}

// PutMembership files the membership under the tenant's partition and the
// subject it binds, replacing any earlier record for that subject.
func (s *MemoryStore) PutMembership(scope sk.DataScope, membership domain.TenantMembership) error {
	key, err := partitionFor(scope, membership.Scope())
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.memberships[membershipKey(key, membership.Subject())] = membership
	return nil
}

// PutPlacement files the placement under the tenant's partition.
func (s *MemoryStore) PutPlacement(scope sk.DataScope, placement domain.TenantPlacement) error {
	key, err := partitionFor(scope, placement.Scope())
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.placements[key] = placement
	return nil
}

// PutEntitlements files the entitlement profile under the tenant's partition.
func (s *MemoryStore) PutEntitlements(scope sk.DataScope, profile domain.EntitlementProfile) error {
	key, err := partitionFor(scope, profile.Scope())
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entitlements[key] = profile
	return nil
}

// PutAuthority files the authority binding under the tenant's partition and
// the bounded context it binds.
func (s *MemoryStore) PutAuthority(scope sk.DataScope, binding domain.TenantAuthorityBinding) error {
	key, err := partitionFor(scope, binding.Scope())
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.authorities[authorityKey(key, binding.Context())] = binding
	return nil
}

// Allow allowlists one service for one command family under the tenant's
// partition. A blank service or family is refused: an entry that names
// nothing would bind nothing, or everything.
func (s *MemoryStore) Allow(scope sk.DataScope, service sk.SystemService, commandFamily string) error {
	key, err := TenantPartitionKey(scope)
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(service)) == "" || strings.TrimSpace(commandFamily) == "" {
		return errors.New("tenantmanagement/outbound: an allowlist entry names a service and a command family")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.allowlist[allowKey(key, service, commandFamily)] = struct{}{}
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
	key, err := TenantPartitionKey(scope)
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
	key, err := TenantPartitionKey(scope)
	if err != nil {
		return domain.TenantMembership{}, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	membership, ok := m.memberships[membershipKey(key, subject)]
	if !ok {
		return domain.TenantMembership{}, application.ErrNotFound
	}
	return membership, nil
}

func (p placements) Load(_ context.Context, scope sk.DataScope) (domain.TenantPlacement, error) {
	key, err := TenantPartitionKey(scope)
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
	key, err := TenantPartitionKey(scope)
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
	key, err := TenantPartitionKey(scope)
	if err != nil {
		return domain.TenantAuthorityBinding{}, err
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	binding, ok := a.authorities[authorityKey(key, boundedContext)]
	if !ok {
		return domain.TenantAuthorityBinding{}, application.ErrNotFound
	}
	return binding, nil
}

func (l allowlist) Allows(_ context.Context, scope sk.DataScope, service sk.SystemService, commandFamily string) (bool, error) {
	key, err := TenantPartitionKey(scope)
	if err != nil {
		return false, err
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	_, ok := l.allowlist[allowKey(key, service, commandFamily)]
	return ok, nil
}

// --- administration ------------------------------------------------------------
//
// The administration ports are the same records under a second, wider set of
// operations: a listing across tenants and a compare-and-set write. They are
// handed out as their own types for the same reason the read-only ports are,
// so a composition root that wires only admission cannot reach a write.
//
// The listing is the one operation here that is not tenant-leading. It reads
// under the platform scope, and it is the operation the proposed DynamoDB
// store (DATA-11) would serve from an index rather than from the tenant
// partitions; no index row is allocated for it, so what this store does — walk
// its own keys in order — stands in for a decision the data architect has not
// taken. The cursor is the last partition key returned, which is exactly what
// a key-ordered index would page on and is therefore the one part of this
// that is not harness-shaped.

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

// List reads one page of accounts in partition-key order.
func (a administration) List(_ context.Context, scope sk.DataScope, page application.PageRequest) (application.AccountPage, error) {
	if err := platformListingScope(scope); err != nil {
		return application.AccountPage{}, err
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	keys := make([]string, 0, len(a.accounts))
	for key := range a.accounts {
		keys = append(keys, key)
	}
	window, next := pageOf(keys, page)
	items := make([]application.AccountSummary, 0, len(window))
	for _, key := range window {
		items = append(items, application.AccountSummaryOf(a.accounts[key]))
	}
	return application.AccountPage{Items: items, NextCursor: next}, nil
}

// Save writes the account only if the stored one still carries the expected
// tenant epoch. The compare and the write are under one lock, so two callers
// holding the same epoch cannot both succeed.
func (a administration) Save(_ context.Context, scope sk.DataScope, account domain.TenantAccount, expectedTenantEpoch uint64) error {
	key, err := partitionFor(scope, account.Scope())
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

// List reads one page of a tenant's memberships in subject order.
func (m membershipAdministration) List(_ context.Context, scope sk.DataScope, page application.PageRequest) (application.MembershipPage, error) {
	partition, err := TenantPartitionKey(scope)
	if err != nil {
		return application.MembershipPage{}, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	prefix := partition + "|"
	keys := make([]string, 0, len(m.memberships))
	for key := range m.memberships {
		if strings.HasPrefix(key, prefix) {
			keys = append(keys, key)
		}
	}
	window, next := pageOf(keys, application.PageRequest{Limit: page.Limit, Cursor: cursorKey(prefix, page.Cursor)})
	items := make([]application.MembershipSummary, 0, len(window))
	for _, key := range window {
		items = append(items, application.MembershipSummaryOf(m.memberships[key]))
	}
	return application.MembershipPage{Items: items, NextCursor: strings.TrimPrefix(next, prefix)}, nil
}

// cursorKey turns a subject cursor back into a partition-qualified key, and
// leaves an empty cursor empty. The cursor a caller sees is a subject, never
// the store's key: a key would tell a caller how this store files things.
func cursorKey(prefix, cursor string) string {
	if cursor == "" {
		return ""
	}
	return prefix + cursor
}

// Create files a membership only if the subject has none.
func (m membershipAdministration) Create(_ context.Context, scope sk.DataScope, membership domain.TenantMembership) error {
	partition, err := partitionFor(scope, membership.Scope())
	if err != nil {
		return err
	}
	key := membershipKey(partition, membership.Subject())
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.memberships[key]; exists {
		return application.ErrMembershipExists
	}
	m.memberships[key] = membership
	return nil
}

// Save writes the membership only if the stored one still carries the
// expected version.
func (m membershipAdministration) Save(_ context.Context, scope sk.DataScope, membership domain.TenantMembership, expectedVersion uint64) error {
	partition, err := partitionFor(scope, membership.Scope())
	if err != nil {
		return err
	}
	key := membershipKey(partition, membership.Subject())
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
