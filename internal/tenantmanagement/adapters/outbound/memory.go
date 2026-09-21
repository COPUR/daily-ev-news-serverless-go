// Package outbound holds Tenant Management's driven adapters: the
// implementations of the repository and allowlist ports the admission use case
// declares.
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
// across goroutines. It implements all six ports the admission use case
// declares; the accessors hand each port out as its own narrow interface.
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
