package outbound

import (
	"context"
	"errors"
	"sort"
	"strings"

	kg "github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The ADR-0003 clause 9 inventory of DATA-11 (clause 11.7; data key design
// slice DKP-09, the record half of DKB-08):
//
//	INVPK = TENANT#<tenantId>#INVENTORY#<fixedBucket>
//	INVSK = <TYPE>#<id>#TENANT#<tenantId>#AUTH#<TYPE>#<id>#<SK>
//
// Every tenant-owned AUTH item carries the pair from its first write, so
// restore, export and offboarding enumerate a tenant's authority records
// without knowing this context's partition shapes. The platform account
// registry, PLATFORM#ORCH#TENANTS#<bucket>, is platform scope and carries
// none: a tenant inventory lists only what the tenant owns.
//
// Why the index lives inside the AUTH namespace, and why the reader is on
// MemoryStore. An INVSK names its base item's key, so reading this index
// tells the reader every AUTH key a tenant has, and the membership subjects
// with them. That is not a path to writing one: a write still needs a raw
// write under TENANT#<t>#AUTH#, which only FN-WRK-29 holds. But it is a
// disclosure an API role has no use for. Reading the inventory is a
// restore, export and offboarding worker concern (clause 9), so:
//
//   - The inventory partition is TENANT#<t>#INVENTORY#..., which neither the
//     ORCH nor the AUTH leading-key prefix matches, and INVENTORY is a
//     reserved keygrammar token, so no generic builder renders it. A future
//     LeadingKeys condition granting API roles TENANT#<t>#ORCH# does not
//     match it; the index is also its own resource (table/<t>/index/<name>),
//     and the proposed API and continuation roles are granted no Query on
//     it. Only the worker roles named by clause 9 are.
//   - A reader uses the base PK and SK the index projects, never a key
//     parsed back out of INVSK, and refuses an entry whose INVSK does not
//     end in its own base key, so a forged INVSK cannot point it elsewhere.
//   - In this harness the index is a field of authNamespace, and its reader
//     is a method of MemoryStore. accountRegistry holds only the ORCH
//     namespace, so the orchestration path can neither write nor read the
//     inventory (TestTenantIsolationOrchPathHoldsNoAuthPath).
//
// When tenant-scoped ORCH records arrive they carry the attribute too, into
// the same per-tenant inventory. They will be staged by the protected
// writer's path, not by orchNamespace, so the ORCH path still holds no
// reference to this index.

// inventoryScheme is the inventory index's fixed bucket scheme. Its count is
// one (clause 11.6); a larger count arrives as a new scheme, never as a
// change to this one.
const inventoryScheme = kg.BucketSchemeV1

// spaceInventoryIndex names the inventory index in the access log.
const spaceInventoryIndex keySpace = "inventory-index"

// authItem is one stored AUTH item: the record and the inventory pair it
// carries. An AUTH item cannot be stored without the pair, because the only
// way to build one is stageAuth.
type authItem struct {
	record       any
	invPK, invSK string
}

// baseRef is where an inventory entry points: one base-table item.
type baseRef struct{ pk, sk string }

// inventoryIndex is the sparse clause 9 index: INVPK, then INVSK, to the base
// item. It is maintained in the same critical section as the base write, as a
// GSI is by the table.
type inventoryIndex struct {
	entries map[string]map[string]baseRef
}

func newInventoryIndex() inventoryIndex {
	return inventoryIndex{entries: map[string]map[string]baseRef{}}
}

func (x inventoryIndex) add(invPK, invSK string, ref baseRef) {
	if invPK == "" {
		return
	}
	if x.entries[invPK] == nil {
		x.entries[invPK] = map[string]baseRef{}
	}
	x.entries[invPK][invSK] = ref
}

func (x inventoryIndex) remove(invPK, invSK string) {
	if invPK == "" {
		return
	}
	delete(x.entries[invPK], invSK)
	if len(x.entries[invPK]) == 0 {
		delete(x.entries, invPK)
	}
}

// authInventoryKeys renders the inventory pair of one AUTH item from its typed
// key. The scope is the key's own, so the pair cannot name another tenant.
func authInventoryKeys(pk kg.AuthPartitionKey, sortKey kg.SortKey) (kg.IndexKey, kg.SortKey, error) {
	invPK, invSK, err := kg.InventoryEntry(pk.Scope(), inventoryScheme, pk, sortKey)
	if err != nil {
		return kg.IndexKey{}, kg.SortKey{}, tenantKeyError(err)
	}
	return invPK, invSK, nil
}

// InventoryEntry is one entry of the clause 9 inventory index: the inventory
// key pair a base item carries, and the base-table key it points at.
type InventoryEntry struct {
	InventoryPK string
	InventorySK string
	PK          string
	SK          string
}

// errInventoryEntry is an inventory entry that does not describe the item it
// points at. It is a storage defect, never a caller's mistake.
var errInventoryEntry = errors.New("tenantmanagement/outbound: an inventory entry does not describe its base item")

// Inventory enumerates every AUTH item one tenant owns, through every fixed
// bucket of the inventory scheme, in inventory order. It reads the inventory
// index only. It is not an application port: it is the restore, export and
// offboarding worker's read (ADR-0003 clauses 9 and 11.7), and it refuses the
// platform scope (errPlatformScope) and an unset scope (ErrUnscoped).
func (s *MemoryStore) Inventory(_ context.Context, scope sk.DataScope) ([]InventoryEntry, error) {
	if _, err := requireTenant(scope); err != nil {
		return nil, err
	}
	buckets, err := inventoryScheme.Buckets()
	if err != nil {
		return nil, err
	}
	partitions := make([]kg.IndexKey, 0, len(buckets))
	for _, bucket := range buckets {
		ipk, err := kg.InventoryPartition(scope, bucket)
		if err != nil {
			return nil, tenantKeyError(err)
		}
		partitions = append(partitions, ipk)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]InventoryEntry, 0)
	for _, ipk := range partitions {
		s.log.record(opQuery, spaceInventoryIndex, ipk.String())
		entries := s.auth.inventory.entries[ipk.String()]
		keys := make([]string, 0, len(entries))
		for key := range entries {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			ref := entries[key]
			stored, ok := s.auth.items[ref.pk][ref.sk]
			if !ok || stored.invPK != ipk.String() || stored.invSK != key || !strings.HasSuffix(key, "#"+ref.pk+"#"+ref.sk) {
				return nil, errInventoryEntry
			}
			out = append(out, InventoryEntry{InventoryPK: ipk.String(), InventorySK: key, PK: ref.pk, SK: ref.sk})
		}
	}
	return out, nil
}
