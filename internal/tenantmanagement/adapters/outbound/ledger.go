package outbound

import (
	"context"
	"errors"

	kg "github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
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
// deleted: ledgerNamespace has a create and a read and nothing else. FN-WRK-29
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

// errLedgerItemExists refuses a second create of a ledger item. Nothing in
// this namespace is ever written twice.
var errLedgerItemExists = errors.New("tenantmanagement/outbound: a ledger item is created once and never rewritten")

// errNoReservation refuses a terminal transaction for an identifier that
// holds no reservation. Every tenant's reservation is created with its
// account, so this is a storage defect, never a caller's mistake.
var errNoReservation = errors.New("tenantmanagement/outbound: the tenant id holds no never-reuse reservation")

// spaceErasure names the ledger namespace in the access log.
const spaceErasure keySpace = "erasure"

// idReservation is the reservation item: the erasure record as the bootstrap
// receipt opened it. It is never rewritten, so what it holds is the record at
// reservation.
type idReservation struct {
	record domain.TenantErasureRecord
}

// erasureTombstone is the tombstone item: the record after its unique
// terminal line, and that line.
type erasureTombstone struct {
	record domain.TenantErasureRecord
	entry  domain.ErasureEntry
}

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

// ledgerNamespace holds the items whose partition key is a DATA-16 ledger
// key. It has a create and a read: no method replaces or removes an item.
// Like the other namespaces it does not lock; the store holds the table's
// one lock around every call, so the bootstrap and terminal transactions are
// one critical section across namespaces.
type ledgerNamespace struct {
	log   *accessLog
	items map[string]map[string]any
}

func newLedgerNamespace(log *accessLog) *ledgerNamespace {
	return &ledgerNamespace{log: log, items: map[string]map[string]any{}}
}

// stagedLedger is one ledger item rendered and not yet written.
type stagedLedger struct {
	pk      kg.ErasurePartitionKey
	sortKey kg.SortKey
	record  any
}

func stageLedger(pk kg.ErasurePartitionKey, sortKey kg.SortKey, record any) (stagedLedger, error) {
	if pk.IsZero() || sortKey.IsZero() {
		return stagedLedger{}, errKeyNotBuilt
	}
	return stagedLedger{pk: pk, sortKey: sortKey, record: record}, nil
}

// create writes a staged item only if no item holds its key: DynamoDB's
// attribute_not_exists(PK) condition. It is the namespace's only write.
func (n *ledgerNamespace) create(staged stagedLedger) error {
	pk, sortKey := staged.pk.String(), staged.sortKey.String()
	if _, held := n.items[pk][sortKey]; held {
		return errLedgerItemExists
	}
	n.log.record(opPut, spaceErasure, pk)
	partition, ok := n.items[pk]
	if !ok {
		partition = map[string]any{}
		n.items[pk] = partition
	}
	partition[sortKey] = staged.record
	return nil
}

func (n *ledgerNamespace) get(pk kg.ErasurePartitionKey, sortKey kg.SortKey) (any, bool) {
	n.log.record(opGet, spaceErasure, pk.String())
	record, ok := n.items[pk.String()][sortKey.String()]
	return record, ok
}

// standing reads what the ledger holds for one tenant identifier. The caller
// holds at least the read lock.
func (s *MemoryStore) standing(scope sk.DataScope, reservation, tombstone kg.ErasurePartitionKey) (domain.TenantIdStanding, error) {
	_, reserved := s.ledger.get(reservation, kg.Meta())
	_, tombstoned := s.ledger.get(tombstone, kg.Meta())
	return domain.NewTenantIdStanding(scope, reserved, tombstoned)
}

// tombstoned reports whether the ledger holds the tenant's tombstone. The
// caller holds at least the read lock.
func (s *MemoryStore) tombstoned(scope sk.DataScope) (bool, error) {
	pk, err := tombstoneKey(scope)
	if err != nil {
		return false, err
	}
	_, held := s.ledger.get(pk, kg.Meta())
	return held, nil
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
	stored, ok := t.ledger.get(pk, kg.Meta())
	if !ok {
		return domain.TenantErasureRecord{}, application.ErrNotFound
	}
	item, ok := stored.(idReservation)
	if !ok {
		return domain.TenantErasureRecord{}, errors.New("tenantmanagement/outbound: a reservation item holds another record type")
	}
	return item.record, nil
}

// Terminate is the terminal transaction: the tombstoned account, conditioned
// on the tenant epoch, and the unique tombstone, conditioned on
// attribute_not_exists, in one critical section. Every key is rendered and
// every condition checked before anything is written, so a refusal writes
// nothing. It writes the tenant's AUTH account and its ledger and nothing
// else; it does not reach platform scope.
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
	stagedAccount, err := stageAuth(pk, kg.Meta(), account)
	if err != nil {
		return err
	}
	stagedTombstone, err := stageLedger(tombstonePK, kg.Meta(), erasureTombstone{record: record, entry: entry})
	if err != nil {
		return err
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	if _, held := t.ledger.get(tombstonePK, kg.Meta()); held {
		return application.ErrTenantTombstoned
	}
	if _, held := t.ledger.get(reservationPK, kg.Meta()); !held {
		return errNoReservation
	}
	stored, err := loadMeta[domain.TenantAccount](t.MemoryStore, pk)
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
	if err := t.ledger.create(stagedTombstone); err != nil {
		return err
	}
	t.auth.apply(stagedAccount)
	return nil
}
