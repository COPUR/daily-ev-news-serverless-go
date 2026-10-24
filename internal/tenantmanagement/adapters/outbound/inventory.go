package outbound

import (
	"context"
	"strings"

	kg "github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/memtable"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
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
//   - In this harness the index is an index of the AUTH table, maintained by
//     memtable with every write as a GSI is by DynamoDB, and its reader is a
//     method of MemoryStore. accountRegistry holds only the ORCH table, so the
//     orchestration path can neither write nor read the inventory
//     (TestTenantIsolationOrchPathHoldsNoAuthPath).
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
var errInventoryEntry = application.NewStoreError(application.StoreInventoryEntryInvalid, nil)

// Inventory enumerates every AUTH item one tenant owns, through every fixed
// bucket of the inventory scheme, in inventory order. It reads the inventory
// index only, in bounded pages. It is not an application port: it is the
// restore, export and offboarding worker's read (ADR-0003 clauses 9 and
// 11.7), and it refuses the platform scope (errPlatformScope) and an unset
// scope (ErrUnscoped).
//
// It uses the base key each entry was projected from, never a key parsed back
// out of INVSK, and refuses an entry whose INVSK does not end in that base
// key, so a forged INVSK cannot point it elsewhere.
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
		q := memtable.Query{Index: inventoryIndexName, PK: ipk.String(), Limit: memtable.MaxPageSize}
		for {
			s.log.record(opQuery, spaceInventoryIndex, ipk.String())
			page, err := s.auth.table.Query(scope, q)
			if err != nil {
				return nil, err
			}
			for _, item := range page.Items {
				if item.Index.PK != ipk.String() || !strings.HasSuffix(item.Index.SK, "#"+item.PK+"#"+item.SK) {
					return nil, errInventoryEntry
				}
				out = append(out, InventoryEntry{InventoryPK: item.Index.PK, InventorySK: item.Index.SK, PK: item.PK, SK: item.SK})
			}
			if page.Next == "" {
				break
			}
			q.After = page.Next
		}
	}
	return out, nil
}
