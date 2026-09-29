package outbound

import (
	"context"
	"encoding/json"
	"errors"

	kg "github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/memtable"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// This file is DATA-16, the tenant-erasure-ledger (BILL_OF_MATERIALS.md row
// DATA-16; ADR-0013 clause 8): the never-reuse authority for a TenantId. It is
// its own table in the proposed deployment and its own namespace here,
// TENANT#<tenantId>#ERASURE#<TYPE>#<id>, rendered only by
// kg.TenantErasurePartition into kg.ErasurePartitionKey, which only
// ledgerNamespace accepts:
//
//	RESERVATION  TENANT#<t>#ERASURE#RESERVATION#<t>  SK=META   bootstrap transaction
//	TOMBSTONE    TENANT#<t>#ERASURE#TOMBSTONE#<t>    SK=META   terminal transaction
//
// Both are keyed by the tenant, so each exists at most once per identifier,
// and both are created under attribute_not_exists and never updated or
// deleted: ledgerNamespace stages a create and reads, and nothing else. FN-WRK-29
// is the sole raw writer, and real credentials cannot put, update or delete a
// ledger item (DATA-16); MemoryStore stands in for that broker here, and its
// only two paths to this file are bootstrapTransition and termination.
//
// Why a ledger item carries no inventory pair. Every tenant-owned AUTH item
// carries the ADR-0003 clause 9 inventory attribute (inventory.go), because
// restore, export and offboarding enumerate a tenant through it, and the
// erasure workers delete what that enumeration yields. ADR-0013 clause 8
// excludes the reservation and the tombstone from every tenant deletion role
// and requires them to outlive the tenant's data, and ADR-0003 clause 9
// replays the ledger from an independently retained copy rather than
// restoring it with the tenant. An inventory entry for a ledger item would
// hand it to exactly the workers that must never reach it, and to a restore
// that must not take it from the recovery point under repair. So the ledger
// is outside the inventory by construction: kg.ErasurePartitionKey is not a
// kg.BaseKey, so kg.InventoryEntry cannot be called with one, and
// ledgerNamespace holds no index. The ledger is reached by its exact key,
// which only the tenant identifier determines.
//
// orch.go holds no reference to this namespace, and authNamespace and the
// inventory index hold none either (TestTenantIsolationLedgerIsUnreachable).

// The ledger's item types. The aggregate is the partition: one reservation
// and at most one tombstone per tenant identifier.
const (
	reservationType kg.AggregateType = "RESERVATION"
	tombstoneType   kg.AggregateType = "TOMBSTONE"
)

// errNoReservation refuses a terminal transaction for an identifier that
// holds no reservation. Every tenant's reservation is created with its
// account, so this is a storage defect, never a caller's mistake.
var errNoReservation = errors.New("tenantmanagement/outbound: the tenant id holds no never-reuse reservation")

// spaceErasure names the ledger namespace in the access log.
const spaceErasure keySpace = "erasure"

// ledgerPartition renders TENANT#<t>#ERASURE#<TYPE>#<t>.
func ledgerPartition(scope sk.DataScope, typ kg.AggregateType) (kg.ErasurePartitionKey, error) {
	tenant, err := requireTenant(scope)
	if err != nil {
		return kg.ErasurePartitionKey{}, err
	}
	pk, err := kg.TenantErasurePartition(scope, typ, tenant)
	if err != nil {
		return kg.ErasurePartitionKey{}, tenantKeyError(err)
	}
	return pk, nil
}

func reservationKey(scope sk.DataScope) (kg.ErasurePartitionKey, error) {
	return ledgerPartition(scope, reservationType)
}

func tombstoneKey(scope sk.DataScope) (kg.ErasurePartitionKey, error) {
	return ledgerPartition(scope, tombstoneType)
}

// ledgerNamespace is the table whose partition keys are DATA-16 ledger keys.
// It stages a create and reads: no method replaces or removes an item, and
// every staged item is conditioned on attribute_not_exists, so memtable
// refuses a second one even if a caller checked nothing first. A staged item
// is written only by commit, inside the bootstrap or terminal transaction. Like the other
// namespaces it does not lock; the store holds its one lock around every
// call, so the bootstrap and terminal transactions are one critical section
// across tables.
type ledgerNamespace struct {
	log   *accessLog
	table *memtable.Table
}

func newLedgerNamespace(log *accessLog) *ledgerNamespace {
	table, err := memtable.New()
	if err != nil {
		panic(err) // a table with no index cannot be refused
	}
	return &ledgerNamespace{log: log, table: table}
}

// stage renders one ledger item for commit. The condition is always
// attribute_not_exists: the namespace's only write is a create.
func (n *ledgerNamespace) stage(pk kg.ErasurePartitionKey, sortKey kg.SortKey, record any) (staged, error) {
	if pk.IsZero() || sortKey.IsZero() {
		return staged{}, errKeyNotBuilt
	}
	put := memtable.Put{Item: memtable.Item{PK: pk.String(), SK: sortKey.String(), Record: record}, Condition: memtable.Condition{IfAbsent: true}}
	return stage(n.table, spaceErasure, pk.Scope(), put)
}

// get reads one ledger item into dst.
func (n *ledgerNamespace) get(pk kg.ErasurePartitionKey, sortKey kg.SortKey, dst any) (bool, error) {
	return getInto(n.table, n.log, spaceErasure, pk.Scope(), pk.String(), sortKey.String(), dst)
}

// held reports whether a ledger item exists, whatever it holds.
func (n *ledgerNamespace) held(pk kg.ErasurePartitionKey) (bool, error) {
	var ignored json.RawMessage
	return n.get(pk, kg.Meta(), &ignored)
}

// standing reads what the ledger holds for one tenant identifier. The caller
// holds at least the read lock.
func (s *MemoryStore) standing(scope sk.DataScope, reservation, tombstone kg.ErasurePartitionKey) (domain.TenantIdStanding, error) {
	reserved, err := s.ledger.held(reservation)
	if err != nil {
		return domain.TenantIdStanding{}, err
	}
	tombstoned, err := s.ledger.held(tombstone)
	if err != nil {
		return domain.TenantIdStanding{}, err
	}
	return domain.NewTenantIdStanding(scope, reserved, tombstoned)
}

// tombstoned reports whether the ledger holds the tenant's tombstone. The
// caller holds at least the read lock.
func (s *MemoryStore) tombstoned(scope sk.DataScope) (bool, error) {
	pk, err := tombstoneKey(scope)
	if err != nil {
		return false, err
	}
	return s.ledger.held(pk)
}

// Ledger is the store as the never-reuse standing port admission and
// provisioning read.
func (s *MemoryStore) Ledger() application.TenantIdLedger { return ledger{s} }

// Bootstrapper is the store as the TENANT_BOOTSTRAP_TRANSITION port.
func (s *MemoryStore) Bootstrapper() application.TenantBootstrap { return bootstrapper{s} }

// Termination is the store as the terminal transaction port.
func (s *MemoryStore) Termination() application.TenantTermination { return termination{s} }

type ledger struct{ *MemoryStore }
type bootstrapper struct{ *MemoryStore }
type termination struct{ *MemoryStore }

// Standing answers what the ledger holds for the scope's tenant identifier.
// An identifier with no reservation is an unseen standing, not ErrNotFound.
func (l ledger) Standing(_ context.Context, scope sk.DataScope) (domain.TenantIdStanding, error) {
	reservation, err := reservationKey(scope)
	if err != nil {
		return domain.TenantIdStanding{}, err
	}
	tombstone, err := tombstoneKey(scope)
	if err != nil {
		return domain.TenantIdStanding{}, err
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.standing(scope, reservation, tombstone)
}

// Bootstrap runs TENANT_BOOTSTRAP_TRANSITION (memory.go).
func (b bootstrapper) Bootstrap(_ context.Context, scope sk.DataScope, account domain.TenantAccount, reservation domain.TenantErasureRecord) error {
	return b.bootstrapTransition(scope, account, reservation)
}

// Reservation reads the reservation the bootstrap transaction created.
func (t termination) Reservation(_ context.Context, scope sk.DataScope) (domain.TenantErasureRecord, error) {
	pk, err := reservationKey(scope)
	if err != nil {
		return domain.TenantErasureRecord{}, err
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	var record reservationRecord
	found, err := t.ledger.get(pk, kg.Meta(), &record)
	if err != nil {
		return domain.TenantErasureRecord{}, err
	}
	if !found {
		return domain.TenantErasureRecord{}, application.ErrNotFound
	}
	return record.domain(scope)
}

// Terminate is the terminal transaction: the tombstoned account, conditioned
// on the tenant epoch, and the unique tombstone, conditioned on
// attribute_not_exists, in one critical section. Every key is rendered and
// every condition checked before anything is written, so a refusal writes
// nothing; memtable checks both conditions again as it writes, and commit
// undoes the tombstone if the account write were refused. It writes the
// tenant's AUTH account and its ledger and nothing else; it does not reach
// platform scope.
func (t termination) Terminate(_ context.Context, scope sk.DataScope, account domain.TenantAccount, record domain.TenantErasureRecord, entry domain.ErasureEntry, expectedTenantEpoch uint64) error {
	pk, err := accountKey(scope)
	if err != nil {
		return err
	}
	for _, recordScope := range []sk.DataScope{account.Scope(), record.Scope(), entry.Scope()} {
		if err := checkRecord(scope, recordScope); err != nil {
			return err
		}
	}
	if !account.IsTombstoned() || !record.IsTombstoned() || entry.Kind() != domain.ErasureTombstone || entry.Sequence() != record.LastSequence() {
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
	t.mu.Lock()
	defer t.mu.Unlock()
	tombstoned, err := t.ledger.held(tombstonePK)
	if err != nil {
		return err
	}
	if tombstoned {
		return application.ErrTenantTombstoned
	}
	reserved, err := t.ledger.held(reservationPK)
	if err != nil {
		return err
	}
	if !reserved {
		return errNoReservation
	}
	stored, err := t.loadAccount(scope, pk)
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
	stagedTombstone, err := t.ledger.stage(tombstonePK, kg.Meta(), tombstoneRecordOf(record, entry))
	if err != nil {
		return err
	}
	stagedAccount, err := t.auth.stage(pk, kg.Meta(), accountRecordOf(account),
		memtable.Condition{VersionAttr: accountVersionAttr, Version: expectedTenantEpoch}, nil)
	if err != nil {
		return err
	}
	return commit(t.log, stagedTombstone, stagedAccount)
}
