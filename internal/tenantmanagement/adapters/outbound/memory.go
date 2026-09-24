// Package outbound holds Tenant Management's driven adapters: the
// implementations of the repository, allowlist and administration ports the
// admission and administration use cases declare.
//
// Only an in-memory store exists here. It is the developer-harness store the
// local console admits through (ADR-0033 decision 4) and the substitute a
// composition root binds until Gate G0 opens the cloud tier; a DynamoDB store
// against DATA-11 (tenant control) and DATA-12 (tenant usage) is Proposed and
// not written. The keys it files under are the ones that store would use, and
// they are rendered only by internal/platform/keygrammar (data key design plan
// slice DKP-04, backlog DKB-05).
//
// DATA-11 keeps two physically distinct partition-key namespaces so that
// dynamodb:LeadingKeys can keep API roles out of authority data:
//
//	ORCH  TENANT#<tenantId>#ORCH#<TYPE>#<id>, PLATFORM#ORCH#<TYPE>#<id>   orch.go
//	AUTH  TENANT#<tenantId>#AUTH#<TYPE>#<id>                            auth.go
//
// Each namespace has its own key type, its own item map and its own file.
// Every tenant-owned AUTH item carries the ADR-0003 clause 9 inventory pair;
// the index and its worker-side reader are in inventory.go.
// The orchestration path, accountRegistry, holds only the ORCH namespace and
// cannot obtain, build or write an AUTH key. MemoryStore is the table itself
// and the protected writer's path over it: in the proposed deployment that is
// FN-WRK-29, the sole raw writer of AUTH, which also completes ORCH.
//
// What remains harness-shaped: the administration write ports below write
// AUTH records directly, standing in for the broker aliases the operator
// verbs will invoke. In the proposed deployment FN-API-09 commits an ORCH
// pending record and invokes an exact FN-WRK-29 alias; a DynamoDB adapter for
// the API role built from these ports would be refused by its own
// LeadingKeys condition, which is the point of the split.
package outbound

import (
	"context"
	"errors"
	"strings"
	"sync"

	kg "github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// ErrUnscoped refuses an operation on a scope nobody set. It is not
// application.ErrNotFound on purpose: a forgotten scope parameter must read as
// a defect on this side, never as an absent record the caller may create.
var ErrUnscoped = errors.New("tenantmanagement/outbound: no data scope was supplied")

// MemoryStore is DATA-11 in memory, safely across goroutines: one table, one
// lock, two namespaces. It implements the six ports admission declares and
// the two administration declares; the accessors hand each port out as its
// own narrow interface, so a composition root that wires only admission
// cannot reach a write.
type MemoryStore struct {
	mu   sync.RWMutex
	log  *accessLog
	orch *orchNamespace
	auth *authNamespace
}

// NewMemoryStore builds an empty store.
func NewMemoryStore() *MemoryStore {
	log := &accessLog{}
	return &MemoryStore{log: log, orch: newOrchNamespace(log), auth: newAuthNamespace(log)}
}

// registry is the store's orchestration path: the platform account
// registry, over the ORCH namespace alone.
func (s *MemoryStore) registry() accountRegistry { return accountRegistry{orch: s.orch} }

// checkRecord refuses a record that carries no valid scope, or another
// scope than the partition named, rather than filing it where it does not
// belong.
func checkRecord(scope sk.DataScope, recordScope sk.DataScope) error {
	if recordScope.Validate() != nil || !recordScope.Equal(scope) {
		return application.ErrScopeMismatch
	}
	return nil
}

// notFoundIfUnkeyable answers not-found for an identity that cannot be a key
// segment on a read: nothing can have been filed under it.
func notFoundIfUnkeyable(err error) error {
	if errors.Is(err, errUnkeyable) {
		return application.ErrNotFound
	}
	return err
}

// PutAccount files the account in the protected namespace, replacing any
// earlier record.
//
// Filing a tenant's first account is TENANT_BOOTSTRAP_TRANSITION, the one
// mixed-scope transaction ADR-0003 clause 7 and Pool section 3 invariant 2
// permit: the tenant's AUTH account and the platform registry entry for the
// same tenant identifier are written in one critical section, or neither is.
// No other write reaches platform scope, and a later account write touches
// the tenant's partition alone, because the registry entry holds nothing a
// later write changes.
func (s *MemoryStore) PutAccount(scope sk.DataScope, account domain.TenantAccount) error {
	pk, err := accountKey(scope)
	if err != nil {
		return err
	}
	if err := checkRecord(scope, account.Scope()); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.auth.get(pk, kg.Meta()); exists {
		return s.auth.put(pk, kg.Meta(), account)
	}
	return s.bootstrapTransition(scope, pk, account)
}

// bootstrapTransition is the harness's TENANT_BOOTSTRAP_TRANSITION. Every key
// is rendered before anything is written, the AUTH account's inventory pair
// included, so a refusal writes nothing. The registry entry is platform scope
// and carries no inventory pair. It binds exactly one tenant: the registry
// entry's identity is the account's own tenant, read from the scope the
// account was checked against.
//
// The caller holds the lock.
func (s *MemoryStore) bootstrapTransition(scope sk.DataScope, pk kg.AuthPartitionKey, account domain.TenantAccount) error {
	tenant, err := requireTenant(scope)
	if err != nil {
		return err
	}
	registryPK, registrySK, err := s.registry().entryKeys(sk.PlatformScope(), tenant)
	if err != nil {
		return err
	}
	staged, err := stageAuth(pk, kg.Meta(), account)
	if err != nil {
		return err
	}
	if err := s.registry().register(registryPK, registrySK, tenant); err != nil {
		return err
	}
	s.auth.apply(staged)
	return nil
}

// PutMembership files the membership under its subject, replacing any
// earlier record for that subject.
func (s *MemoryStore) PutMembership(scope sk.DataScope, membership domain.TenantMembership) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.putMembership(scope, membership)
}

// putMembership writes a membership and its listing-index entry. The caller
// holds the lock.
func (s *MemoryStore) putMembership(scope sk.DataScope, membership domain.TenantMembership) error {
	if _, err := requireTenant(scope); err != nil {
		return err
	}
	if err := checkRecord(scope, membership.Scope()); err != nil {
		return err
	}
	pk, subject, err := membershipKey(scope, membership.Subject())
	if err != nil {
		return err
	}
	ipk, isk, err := membershipIndexKeys(scope, subject)
	if err != nil {
		return err
	}
	return s.auth.putIndexed(pk, kg.Meta(), membership, ipk, isk)
}

// PutPlacement files the placement in the protected namespace.
func (s *MemoryStore) PutPlacement(scope sk.DataScope, placement domain.TenantPlacement) error {
	pk, err := placementKey(scope)
	if err != nil {
		return err
	}
	if err := checkRecord(scope, placement.Scope()); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.auth.put(pk, kg.Meta(), placement)
}

// PutEntitlements files the entitlement profile in the protected namespace.
func (s *MemoryStore) PutEntitlements(scope sk.DataScope, profile domain.EntitlementProfile) error {
	pk, err := entitlementKey(scope)
	if err != nil {
		return err
	}
	if err := checkRecord(scope, profile.Scope()); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.auth.put(pk, kg.Meta(), profile)
}

// PutAuthority files the authority binding under the bounded context it
// binds.
func (s *MemoryStore) PutAuthority(scope sk.DataScope, binding domain.TenantAuthorityBinding) error {
	if _, err := requireTenant(scope); err != nil {
		return err
	}
	if err := checkRecord(scope, binding.Scope()); err != nil {
		return err
	}
	pk, err := authorityKey(scope, binding.Context())
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.auth.put(pk, kg.Meta(), binding)
}

// Allow allowlists one service for one command family. A blank service or
// family is refused: an entry that names nothing would bind nothing, or
// everything.
func (s *MemoryStore) Allow(scope sk.DataScope, service sk.SystemService, commandFamily string) error {
	if _, err := requireTenant(scope); err != nil {
		return err
	}
	if strings.TrimSpace(string(service)) == "" || strings.TrimSpace(commandFamily) == "" {
		return errors.New("tenantmanagement/outbound: an allowlist entry names a service and a command family")
	}
	pk, sortKey, err := serviceGrantKeys(scope, service, commandFamily)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.auth.put(pk, sortKey, struct{}{})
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

// loadMeta reads the META item of one protected partition and checks it holds
// the record type expected. The caller holds at least the read lock.
func loadMeta[T any](s *MemoryStore, pk kg.AuthPartitionKey) (T, error) {
	var zero T
	stored, ok := s.auth.get(pk, kg.Meta())
	if !ok {
		return zero, application.ErrNotFound
	}
	record, ok := stored.(T)
	if !ok {
		return zero, errors.New("tenantmanagement/outbound: a protected item holds another record type")
	}
	return record, nil
}

func (a accounts) Load(_ context.Context, scope sk.DataScope) (domain.TenantAccount, error) {
	pk, err := accountKey(scope)
	if err != nil {
		return domain.TenantAccount{}, err
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return loadMeta[domain.TenantAccount](a.MemoryStore, pk)
}

func (m memberships) Load(_ context.Context, scope sk.DataScope, subject string) (domain.TenantMembership, error) {
	pk, _, err := membershipKey(scope, subject)
	if err != nil {
		return domain.TenantMembership{}, notFoundIfUnkeyable(err)
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return loadMeta[domain.TenantMembership](m.MemoryStore, pk)
}

func (p placements) Load(_ context.Context, scope sk.DataScope) (domain.TenantPlacement, error) {
	pk, err := placementKey(scope)
	if err != nil {
		return domain.TenantPlacement{}, err
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return loadMeta[domain.TenantPlacement](p.MemoryStore, pk)
}

func (e entitlements) Load(_ context.Context, scope sk.DataScope) (domain.EntitlementProfile, error) {
	pk, err := entitlementKey(scope)
	if err != nil {
		return domain.EntitlementProfile{}, err
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	return loadMeta[domain.EntitlementProfile](e.MemoryStore, pk)
}

func (a authorities) Load(_ context.Context, scope sk.DataScope, boundedContext domain.BoundedContext) (domain.TenantAuthorityBinding, error) {
	pk, err := authorityKey(scope, boundedContext)
	if err != nil {
		return domain.TenantAuthorityBinding{}, notFoundIfUnkeyable(err)
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return loadMeta[domain.TenantAuthorityBinding](a.MemoryStore, pk)
}

func (l allowlist) Allows(_ context.Context, scope sk.DataScope, service sk.SystemService, commandFamily string) (bool, error) {
	pk, sortKey, err := serviceGrantKeys(scope, service, commandFamily)
	if errors.Is(err, errUnkeyable) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	_, ok := l.auth.get(pk, sortKey)
	return ok, nil
}

// --- administration ------------------------------------------------------------
//
// The administration ports are the same records under a second, wider set of
// operations: a listing and a compare-and-set write. They are handed out as
// their own types for the same reason the read-only ports are, so a
// composition root that wires only admission cannot reach a write.
//
// The account listing is the one operation here that is not tenant-leading.
// It reads the platform account registry under the platform scope, then each
// listed account by its exact key: a bounded read of the page it returns,
// never a walk of tenant partitions.

// Administration is the store as the account administration port.
func (s *MemoryStore) Administration() application.AccountAdministration { return administration{s} }

// MembershipAdministration is the store as the membership administration port.
func (s *MemoryStore) MembershipAdministration() application.MembershipAdministration {
	return membershipAdministration{s}
}

type administration struct{ *MemoryStore }
type membershipAdministration struct{ *MemoryStore }

func (a administration) Load(ctx context.Context, scope sk.DataScope) (domain.TenantAccount, error) {
	return accounts{a.MemoryStore}.Load(ctx, scope)
}

// List reads one page of accounts in tenant-identifier order through the
// registry. A registry entry whose account is absent is skipped: the
// registry is orchestration, the account is the authority, and the listing
// shows only what admission would read.
func (a administration) List(_ context.Context, scope sk.DataScope, page application.PageRequest) (application.AccountPage, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	tenants, next, err := a.registry().page(scope, page.Cursor, page.Limit)
	if err != nil {
		return application.AccountPage{}, err
	}
	items := make([]application.AccountSummary, 0, len(tenants))
	for _, tenant := range tenants {
		pk, err := accountKey(sk.TenantScope(tenant))
		if err != nil {
			return application.AccountPage{}, err
		}
		account, err := loadMeta[domain.TenantAccount](a.MemoryStore, pk)
		if errors.Is(err, application.ErrNotFound) {
			continue
		}
		if err != nil {
			return application.AccountPage{}, err
		}
		items = append(items, application.AccountSummaryOf(account))
	}
	return application.AccountPage{Items: items, NextCursor: next}, nil
}

// Save writes the account only if the stored one still carries the expected
// tenant epoch. The compare and the write are under one lock, so two callers
// holding the same epoch cannot both succeed. It writes the tenant's
// partition alone.
func (a administration) Save(_ context.Context, scope sk.DataScope, account domain.TenantAccount, expectedTenantEpoch uint64) error {
	pk, err := accountKey(scope)
	if err != nil {
		return err
	}
	if err := checkRecord(scope, account.Scope()); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	stored, err := loadMeta[domain.TenantAccount](a.MemoryStore, pk)
	if errors.Is(err, application.ErrNotFound) {
		return application.ErrTenantNotFound
	}
	if err != nil {
		return err
	}
	if stored.TenantEpoch() != expectedTenantEpoch {
		return application.ErrVersionConflict
	}
	return a.auth.put(pk, kg.Meta(), account)
}

func (m membershipAdministration) Load(ctx context.Context, scope sk.DataScope, subject string) (domain.TenantMembership, error) {
	return memberships{m.MemoryStore}.Load(ctx, scope, subject)
}

// List reads one page of a tenant's memberships in subject order from the
// tenant's MEMBERSHIP index, every bucket of its scheme, merged. The cursor
// a caller sees is a subject, never the store's key.
func (m membershipAdministration) List(_ context.Context, scope sk.DataScope, page application.PageRequest) (application.MembershipPage, error) {
	if _, err := requireTenant(scope); err != nil {
		return application.MembershipPage{}, err
	}
	buckets, err := membershipIndex.Buckets()
	if err != nil {
		return application.MembershipPage{}, err
	}
	after, err := cursorSortKey(subjectLabel, page.Cursor)
	if err != nil {
		return application.MembershipPage{}, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	var rows []row
	for _, bucket := range buckets {
		ipk, err := kg.TenantIndexPartition(scope, membershipQuery, bucket)
		if err != nil {
			return application.MembershipPage{}, tenantKeyError(err)
		}
		rows = append(rows, m.auth.queryIndex(ipk, after, page.Limit+1)...)
	}
	window, more := firstRows(rows, page.Limit)
	items := make([]application.MembershipSummary, 0, len(window))
	for _, found := range window {
		membership, ok := found.record.(domain.TenantMembership)
		if !ok {
			return application.MembershipPage{}, errors.New("tenantmanagement/outbound: a membership index entry holds another record type")
		}
		items = append(items, application.MembershipSummaryOf(membership))
	}
	next := ""
	if more && len(items) > 0 {
		next = items[len(items)-1].Subject
	}
	return application.MembershipPage{Items: items, NextCursor: next}, nil
}

// Create files a membership only if the subject has none.
func (m membershipAdministration) Create(_ context.Context, scope sk.DataScope, membership domain.TenantMembership) error {
	if _, err := requireTenant(scope); err != nil {
		return err
	}
	if err := checkRecord(scope, membership.Scope()); err != nil {
		return err
	}
	pk, _, err := membershipKey(scope, membership.Subject())
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.auth.get(pk, kg.Meta()); exists {
		return application.ErrMembershipExists
	}
	return m.putMembership(scope, membership)
}

// Save writes the membership only if the stored one still carries the
// expected version.
func (m membershipAdministration) Save(_ context.Context, scope sk.DataScope, membership domain.TenantMembership, expectedVersion uint64) error {
	if _, err := requireTenant(scope); err != nil {
		return err
	}
	if err := checkRecord(scope, membership.Scope()); err != nil {
		return err
	}
	pk, _, err := membershipKey(scope, membership.Subject())
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	stored, err := loadMeta[domain.TenantMembership](m.MemoryStore, pk)
	if errors.Is(err, application.ErrNotFound) {
		return application.ErrMembershipNotFound
	}
	if err != nil {
		return err
	}
	if stored.Version() != expectedVersion {
		return application.ErrVersionConflict
	}
	return m.putMembership(scope, membership)
}
