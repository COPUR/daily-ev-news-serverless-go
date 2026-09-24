package outbound

import (
	"errors"

	kg "github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
)

// This file is DATA-11's orchestration namespace (BILL_OF_MATERIALS.md row
// DATA-11; ADR-0003 clause 2 as amended 2026-09-24): the partitions an API
// role may write under dynamodb:LeadingKeys, TENANT#<tenantId>#ORCH#... and
// PLATFORM#ORCH#.... Nothing in this file names, builds or accepts a key of
// the protected AUTH namespace, and nothing here holds a value from which one
// could be reached. auth.go is the other namespace. The two are separate
// files, separate key types and separate item maps on purpose: a builder that
// renders both namespaces from one function does not conform (ADR-0003
// clause 2), and a writer typed on kg.OrchPartitionKey cannot be handed an
// AUTH key.
//
// The one ORCH record Tenant Management stores today is the platform account
// registry. Tenant-scoped ORCH records (the pending requests FN-API-09 commits
// before a protected reduction) do not exist in this context yet; they arrive
// when the operator verbs are split into an ORCH pending record plus a broker
// alias, and they are written through orchNamespace like the registry is.

// The registry's key segments. PLATFORM#ORCH#TENANTS#<fixedBucket> is the
// partition; each tenant is one item, SK=ACCOUNT#<tenantId>.
const (
	registryType       kg.AggregateType = "TENANTS"
	registryEntryLabel kg.Label         = "ACCOUNT"
)

// registryScheme is the registry's fixed bucket scheme (ADR-0003 clause
// 11.6). Its count is one; a count above one is a clause 10 amendment made
// after measured heat, and arrives as a new scheme so V1 items still list.
const registryScheme = kg.BucketSchemeV1

// orchNamespace holds the items whose partition key is a DATA-11 ORCH key.
// Every method takes kg.OrchPartitionKey, so no call can address anything
// else. It does not lock: the store that owns it holds the table's one lock
// around every call, so a transaction spanning the two namespaces is one
// critical section.
type orchNamespace struct {
	log   *accessLog
	items map[string]map[string]any
}

func newOrchNamespace(log *accessLog) *orchNamespace {
	return &orchNamespace{log: log, items: map[string]map[string]any{}}
}

func (n *orchNamespace) put(pk kg.OrchPartitionKey, sortKey kg.SortKey, record any) error {
	if pk.IsZero() || sortKey.IsZero() {
		return errKeyNotBuilt
	}
	n.log.record(opPut, spaceOrch, pk.String())
	partition, ok := n.items[pk.String()]
	if !ok {
		partition = map[string]any{}
		n.items[pk.String()] = partition
	}
	partition[sortKey.String()] = record
	return nil
}

func (n *orchNamespace) get(pk kg.OrchPartitionKey, sortKey kg.SortKey) (any, bool) {
	n.log.record(opGet, spaceOrch, pk.String())
	record, ok := n.items[pk.String()][sortKey.String()]
	return record, ok
}

// query reads one partition in sort-key order, strictly after the sort key
// named, at most limit items. It is DynamoDB's Query with a key condition on
// the partition and SK > after; there is no scan.
func (n *orchNamespace) query(pk kg.OrchPartitionKey, after string, limit int) []row {
	n.log.record(opQuery, spaceOrch, pk.String())
	return pageRows(n.items[pk.String()], after, limit)
}

// accountRegistry is the platform account registry,
// PLATFORM#ORCH#TENANTS#<fixedBucket> with SK=ACCOUNT#<tenantId>: the named
// query behind the administration listing (DKB-05). It holds only the
// orchestration namespace. An entry carries the tenant's identifier and
// nothing else; what the tenant's account says is read from the account
// itself, so the registry never becomes a second, staler copy of authority,
// and no later account write has to reach platform scope to keep it current.
type accountRegistry struct {
	orch *orchNamespace
}

// registryEntry is the one record an entry holds.
type registryEntry struct {
	tenant sk.TenantId
}

// entryKeys renders a tenant's registry item. It refuses anything but the
// platform scope: the registry is a platform fact, and a tenant scope asking
// for it is a tenant reading its neighbours.
func (r accountRegistry) entryKeys(platform sk.DataScope, tenant sk.TenantId) (kg.OrchPartitionKey, kg.SortKey, error) {
	if tenant.IsZero() {
		return kg.OrchPartitionKey{}, kg.SortKey{}, errKeyNotBuilt
	}
	bucket, err := registryScheme.BucketFor(tenant)
	if err != nil {
		return kg.OrchPartitionKey{}, kg.SortKey{}, err
	}
	pk, err := registryPartition(platform, bucket)
	if err != nil {
		return kg.OrchPartitionKey{}, kg.SortKey{}, err
	}
	sortKey, err := kg.SortKeyOf(kg.IdPart(registryEntryLabel, tenant))
	if err != nil {
		return kg.OrchPartitionKey{}, kg.SortKey{}, err
	}
	return pk, sortKey, nil
}

// registryPartition renders PLATFORM#ORCH#TENANTS#<bucket>.
func registryPartition(platform sk.DataScope, bucket kg.FixedBucket) (kg.OrchPartitionKey, error) {
	pk, err := kg.PlatformOrchPartition(platform, registryType, bucket)
	if err != nil {
		return kg.OrchPartitionKey{}, platformKeyError(err)
	}
	return pk, nil
}

// register writes one tenant's entry. It is idempotent: the entry's key is
// the tenant, so a redelivered registration lands on the same item.
func (r accountRegistry) register(pk kg.OrchPartitionKey, sortKey kg.SortKey, tenant sk.TenantId) error {
	return r.orch.put(pk, sortKey, registryEntry{tenant: tenant})
}

// page reads one page of registered tenants in tenant-identifier order,
// strictly after the cursor. It queries every bucket of the scheme with the
// page's bound and merges, so it reads at most count x (limit+1) items and
// never a tenant partition. The cursor is the last tenant identifier
// returned, never a key.
func (r accountRegistry) page(platform sk.DataScope, cursor string, limit int) ([]sk.TenantId, string, error) {
	buckets, err := registryScheme.Buckets()
	if err != nil {
		return nil, "", err
	}
	// The scope is checked before the cursor, so a tenant scope is refused
	// as a scope, whatever cursor it brought.
	partitions := make([]kg.OrchPartitionKey, 0, len(buckets))
	for _, bucket := range buckets {
		pk, err := registryPartition(platform, bucket)
		if err != nil {
			return nil, "", err
		}
		partitions = append(partitions, pk)
	}
	after, err := cursorSortKey(registryEntryLabel, cursor)
	if err != nil {
		return nil, "", err
	}
	var rows []row
	for _, pk := range partitions {
		rows = append(rows, r.orch.query(pk, after, limit+1)...)
	}
	window, more := firstRows(rows, limit)
	out := make([]sk.TenantId, 0, len(window))
	for _, found := range window {
		entry, ok := found.record.(registryEntry)
		if !ok {
			return nil, "", errors.New("tenantmanagement/outbound: a registry item holds no registry entry")
		}
		out = append(out, entry.tenant)
	}
	next := ""
	if more && len(out) > 0 {
		next = out[len(out)-1].String()
	}
	return out, next, nil
}

// platformKeyError translates a platform-key refusal into this adapter's
// vocabulary: an unset scope is a forgotten parameter, and a tenant scope is
// a scope mismatch, the same answer the use case gives.
func platformKeyError(err error) error {
	switch {
	case errors.Is(err, kg.ErrScopeMissing):
		return ErrUnscoped
	case errors.Is(err, kg.ErrScopeWrong):
		return application.ErrScopeMismatch
	default:
		return err
	}
}
