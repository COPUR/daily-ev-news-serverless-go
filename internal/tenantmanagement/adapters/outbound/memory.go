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
// dynamodb:LeadingKeys can keep API roles out of authority data, and DATA-16,
// the erasure ledger, is a third:
//
//	ORCH     TENANT#<tenantId>#ORCH#<TYPE>#<id>, PLATFORM#ORCH#<TYPE>#<id>   orch.go
//	AUTH     TENANT#<tenantId>#AUTH#<TYPE>#<id>                            auth.go
//	ERASURE  TENANT#<tenantId>#ERASURE#<TYPE>#<id>   (DATA-16)             ledger.go
//
// Each namespace has its own key type, its own memtable.Table and its own file
// (data key design slice DKP-20): memtable enforces ADR-0003's item and
// transaction budgets, scope-owned keys, conditional writes, sparse INCLUDE
// indexes and bounded pages on every one of them, and every record is a
// persistence record (records.go) rather than a domain value. Every
// tenant-owned AUTH item carries the ADR-0003 clause 9 inventory pair; the
// index and its worker-side reader are in inventory.go.
// The orchestration path, accountRegistry, holds only the ORCH namespace and
// cannot obtain, build or write an AUTH or ledger key. MemoryStore owns the
// three tables and is the protected writer's path over them: in the proposed
// deployment that is FN-WRK-29, the sole raw writer of AUTH and of the DATA-16
// ledger, which also completes ORCH. The ledger is written by two
// transactions only, the bootstrap and the terminal one, and neither ever
// updates or deletes a ledger item; the only removal is commit's undo of the
// item a refused transaction had just created (table.go).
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
	"encoding/json"
	"errors"
	"strings"
	"sync"

	kg "github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/memtable"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// ErrUnscoped refuses an operation on a scope nobody set. It is not
// application.ErrNotFound on purpose: a forgotten scope parameter must read as
// a defect on this side, never as an absent record the caller may create.
var ErrUnscoped = errors.New("tenantmanagement/outbound: no data scope was supplied")

// MemoryStore is DATA-11 and DATA-16 in memory, safely across goroutines: one
// lock over three tables, so the bootstrap and terminal transactions that
// span them are each one critical section, and every read-check-write below
// is serial with every other. It implements the seven ports admission
// declares, the two administration declares and the bootstrap and terminal
// ports (ledger.go); the accessors hand each port out as its own narrow
// interface, so a composition root that wires only admission cannot reach a
// write.
type MemoryStore struct {
	mu     sync.RWMutex
	log    *accessLog
	orch   *orchNamespace
	auth   *authNamespace
	ledger *ledgerNamespace
}

// NewMemoryStore builds an empty store.
func NewMemoryStore() *MemoryStore {
	log := &accessLog{}
	return &MemoryStore{log: log, orch: newOrchNamespace(log), auth: newAuthNamespace(log), ledger: newLedgerNamespace(log)}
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

// loadAuth reads the META item of one protected partition, decodes it into
// the record type its key promises and maps it to the aggregate. The caller
// holds at least the read lock.
func loadAuth[R any, T any](s *MemoryStore, scope sk.DataScope, pk kg.AuthPartitionKey, toDomain func(R, sk.DataScope) (T, error)) (T, error) {
	var zero T
	var record R
	found, err := s.auth.get(pk, kg.Meta(), &record)
	if err != nil {
		return zero, err
	}
	if !found {
		return zero, application.ErrNotFound
	}
	return toDomain(record, scope)
}

func (s *MemoryStore) loadAccount(scope sk.DataScope, pk kg.AuthPartitionKey) (domain.TenantAccount, error) {
	return loadAuth(s, scope, pk, accountRecord.domain)
}

func (s *MemoryStore) loadMembership(scope sk.DataScope, pk kg.AuthPartitionKey) (domain.TenantMembership, error) {
	return loadAuth(s, scope, pk, membershipRecord.domain)
}

// bootstrapTransition is the harness's TENANT_BOOTSTRAP_TRANSITION, the one
// mixed-scope transaction ADR-0003 clause 7 and Pool section 3 invariant 2
// permit. In one critical section it condition-creates the tenant's DATA-16
// never-reuse reservation, the platform registry entry for the same tenant
// identifier and the tenant's AUTH account, or writes none of them.
//
// It is create-only (ADR-0013 clause 8). It refuses with
// application.ErrTenantIdNotReusable when the ledger holds a reservation or a
// tombstone for the identifier, or an account is already filed under it: an
// identifier is provisioned once, and a tombstoned one is never provisioned
// again. It never replaces an account; a later account write is
// administration.Save, conditioned on the tenant epoch, and touches the
// tenant's AUTH partition alone.
//
// Every key is rendered and every condition checked before anything is
// written, the AUTH account's inventory pair included, so a refusal writes
// nothing. The reservation and the account are created under
// attribute_not_exists as well, so memtable refuses them again as they are
// written, and commit undoes whatever was written if a later write is
// refused (table.go). The registry entry is platform scope and carries no
// inventory pair; the reservation is ledger and carries none either
// (ledger.go). It binds exactly one tenant: every item's identity is the
// scope's tenant, and the account and the reservation must both carry that
// scope.
func (s *MemoryStore) bootstrapTransition(scope sk.DataScope, account domain.TenantAccount, reservation domain.TenantErasureRecord) error {
	tenant, err := requireTenant(scope)
	if err != nil {
		return err
	}
	pk, err := accountKey(scope)
	if err != nil {
		return err
	}
	if err := checkRecord(scope, account.Scope()); err != nil {
		return err
	}
	if err := checkRecord(scope, reservation.Scope()); err != nil {
		return err
	}
	// A bootstrap creates an account in provisioning and a reservation with
	// nothing appended. Anything further along did not come from a bootstrap
	// receipt, and filing it here would skip the transitions that lead to it.
	if account.State() != domain.LifecycleProvisioning || reservation.IsTombstoned() || reservation.LastSequence() != 0 {
		return application.ErrIllegalTransition
	}
	reservationPK, err := reservationKey(scope)
	if err != nil {
		return err
	}
	tombstonePK, err := tombstoneKey(scope)
	if err != nil {
		return err
	}
	registryPK, registrySK, err := s.registry().entryKeys(sk.PlatformScope(), tenant)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ledgerPK := range []kg.ErasurePartitionKey{reservationPK, tombstonePK} {
		held, err := s.ledger.held(ledgerPK)
		if err != nil {
			return err
		}
		if held {
			return application.ErrTenantIdNotReusable
		}
	}
	var existing accountRecord
	exists, err := s.auth.get(pk, kg.Meta(), &existing)
	if err != nil && !errors.Is(err, errStoredRecord) {
		return err
	}
	if exists {
		return application.ErrTenantIdNotReusable
	}
	stagedReservation, err := s.ledger.stage(reservationPK, kg.Meta(), reservationRecordOf(reservation))
	if err != nil {
		return err
	}
	stagedEntry, err := s.registry().stageEntry(registryPK, registrySK, tenant)
	if err != nil {
		return err
	}
	stagedAccount, err := s.auth.stage(pk, kg.Meta(), accountRecordOf(account), memtable.Condition{IfAbsent: true}, nil)
	if err != nil {
		return err
	}
	return commit(s.log, stagedReservation, stagedEntry, stagedAccount)
}

// PutMembership files the membership under its subject, replacing any
// earlier record for that subject.
func (s *MemoryStore) PutMembership(scope sk.DataScope, membership domain.TenantMembership) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.putMembership(scope, membership, memtable.Condition{})
}

// putMembership writes a membership and its listing-index entry under a
// condition. The caller holds the lock.
func (s *MemoryStore) putMembership(scope sk.DataScope, membership domain.TenantMembership, cond memtable.Condition) error {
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
	item, err := s.auth.stage(pk, kg.Meta(), membershipRecordOf(membership), cond, &listingEntry{pk: ipk, sortKey: isk})
	if err != nil {
		return err
	}
	return commit(s.log, item)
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
	return s.auth.put(pk, kg.Meta(), placementRecordOf(placement))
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
	return s.auth.put(pk, kg.Meta(), entitlementRecordOf(profile))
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
	return s.auth.put(pk, kg.Meta(), authorityRecordOf(binding))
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
	return s.auth.put(pk, sortKey, serviceGrantRecordOf(scope, service, commandFamily))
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
	pk, err := accountKey(scope)
	if err != nil {
		return domain.TenantAccount{}, err
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.loadAccount(scope, pk)
}

func (m memberships) Load(_ context.Context, scope sk.DataScope, subject string) (domain.TenantMembership, error) {
	pk, _, err := membershipKey(scope, subject)
	if err != nil {
		return domain.TenantMembership{}, notFoundIfUnkeyable(err)
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.loadMembership(scope, pk)
}

func (p placements) Load(_ context.Context, scope sk.DataScope) (domain.TenantPlacement, error) {
	pk, err := placementKey(scope)
	if err != nil {
		return domain.TenantPlacement{}, err
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return loadAuth(p.MemoryStore, scope, pk, placementRecord.domain)
}

func (e entitlements) Load(_ context.Context, scope sk.DataScope) (domain.EntitlementProfile, error) {
	pk, err := entitlementKey(scope)
	if err != nil {
		return domain.EntitlementProfile{}, err
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	return loadAuth(e.MemoryStore, scope, pk, entitlementRecord.domain)
}

func (a authorities) Load(_ context.Context, scope sk.DataScope, boundedContext domain.BoundedContext) (domain.TenantAuthorityBinding, error) {
	pk, err := authorityKey(scope, boundedContext)
	if err != nil {
		return domain.TenantAuthorityBinding{}, notFoundIfUnkeyable(err)
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return loadAuth(a.MemoryStore, scope, pk, authorityRecord.domain)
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
	var record serviceGrantRecord
	found, err := l.auth.get(pk, sortKey, &record)
	if err != nil || !found {
		return false, err
	}
	return record.grants(scope, service, commandFamily)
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
		tenantScope := sk.TenantScope(tenant)
		pk, err := accountKey(tenantScope)
		if err != nil {
			return application.AccountPage{}, err
		}
		account, err := a.loadAccount(tenantScope, pk)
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
// holding the same epoch cannot both succeed, and the write is conditioned on
// the same epoch, so memtable refuses it again if the stored one moved. It
// writes the tenant's partition alone.
//
// It never writes the terminal state, and never writes over it. A tombstoned
// account is written only by the terminal transaction, together with the
// ledger tombstone (ledger.go), so an account cannot reach its tombstone
// without the ledger recording it; and a tenant whose tombstone the ledger
// holds, or whose stored account is tombstoned, takes no further write, so
// no save can put a living account back under a tombstoned identifier.
func (a administration) Save(_ context.Context, scope sk.DataScope, account domain.TenantAccount, expectedTenantEpoch uint64) error {
	pk, err := accountKey(scope)
	if err != nil {
		return err
	}
	if err := checkRecord(scope, account.Scope()); err != nil {
		return err
	}
	if account.IsTombstoned() {
		return application.ErrIllegalTransition
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	tombstoned, err := a.tombstoned(scope)
	if err != nil {
		return err
	}
	if tombstoned {
		return application.ErrTenantTombstoned
	}
	stored, err := a.loadAccount(scope, pk)
	if errors.Is(err, application.ErrNotFound) {
		return application.ErrTenantNotFound
	}
	if err != nil {
		return err
	}
	if stored.IsTombstoned() {
		return application.ErrTenantTombstoned
	}
	if stored.TenantEpoch() != expectedTenantEpoch {
		return application.ErrVersionConflict
	}
	item, err := a.auth.stage(pk, kg.Meta(), accountRecordOf(account),
		memtable.Condition{VersionAttr: accountVersionAttr, Version: expectedTenantEpoch}, nil)
	if err != nil {
		return err
	}
	return commit(a.log, item)
}

func (m membershipAdministration) Load(ctx context.Context, scope sk.DataScope, subject string) (domain.TenantMembership, error) {
	return memberships{m.MemoryStore}.Load(ctx, scope, subject)
}

// List reads one page of a tenant's memberships from the tenant's MEMBERSHIP
// index, every bucket of its scheme, merged. The index is ordered by subject
// digest, so a page is in that order, not the subjects'. The cursor a caller
// sees is a subject, never the store's key; it is digested the way the index
// sort key was, so the next page starts after it. The index projects the
// membership record, so the listing reads no base item.
func (m membershipAdministration) List(_ context.Context, scope sk.DataScope, page application.PageRequest) (application.MembershipPage, error) {
	if _, err := requireTenant(scope); err != nil {
		return application.MembershipPage{}, err
	}
	buckets, err := membershipIndex.Buckets()
	if err != nil {
		return application.MembershipPage{}, err
	}
	after, err := membershipCursorSortKey(scope, page.Cursor)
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
		found, err := m.auth.queryIndex(ipk, after, page.Limit+1)
		if err != nil {
			return application.MembershipPage{}, err
		}
		rows = append(rows, found...)
	}
	window, more := firstRows(rows, page.Limit)
	items := make([]application.MembershipSummary, 0, len(window))
	for _, found := range window {
		var record membershipRecord
		if err := json.Unmarshal(found.record, &record); err != nil {
			return application.MembershipPage{}, errStoredRecord
		}
		membership, err := record.domain(scope)
		if err != nil {
			return application.MembershipPage{}, err
		}
		items = append(items, application.MembershipSummaryOf(membership))
	}
	next := ""
	if more && len(items) > 0 {
		next = items[len(items)-1].Subject
	}
	return application.MembershipPage{Items: items, NextCursor: next}, nil
}

// Create files a membership only if the subject has none. The write is
// conditioned on attribute_not_exists as well.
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
	var existing membershipRecord
	exists, err := m.auth.get(pk, kg.Meta(), &existing)
	if err != nil && !errors.Is(err, errStoredRecord) {
		return err
	}
	if exists {
		return application.ErrMembershipExists
	}
	return m.putMembership(scope, membership, memtable.Condition{IfAbsent: true})
}

// Save writes the membership only if the stored one still carries the
// expected version, and conditions the write on that version.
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
	stored, err := m.loadMembership(scope, pk)
	if errors.Is(err, application.ErrNotFound) {
		return application.ErrMembershipNotFound
	}
	if err != nil {
		return err
	}
	if stored.Version() != expectedVersion {
		return application.ErrVersionConflict
	}
	return m.putMembership(scope, membership, memtable.Condition{VersionAttr: membershipVersionAttr, Version: expectedVersion})
}
