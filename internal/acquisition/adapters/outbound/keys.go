// Package outbound implements the Acquisition application ports: key
// construction, persistence records, the transactional outbox and the
// translation onto the integration catalogue.
//
// Everything about storage lives here. The domain has no tags and no knowledge
// of a table; the application has no knowledge of a key.
package outbound

import (
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The layout (ADR-0003 clauses 1, 2 and 11; data key design slice DKP-05).
// Every key is rendered by internal/platform/keygrammar; nothing here spells
// one.
//
// The tenant business-authority table holds one partition per aggregate:
//
//	source policy   PK = TENANT#<t>#SOURCE_POLICY#<policyId>     SK = META
//	acquisition run PK = TENANT#<t>#ACQUISITION_RUN#<runId>      SK = META
//	raw item receipt PK = TENANT#<t>#ACQUISITION_RUN#<runId>     SK = RECEIPT#<020d ordinal>
//
// and every one of those items carries the clause 9 inventory attribute pair
//
//	INVPK = TENANT#<t>#INVENTORY#<fixedBucket>
//	INVSK = <TYPE>#<aggregateId>#<PK>#<SK>
//
// so restore, export and offboarding enumerate a tenant without knowing these
// shapes, and a receipt is reachable without listing runs first.
//
// The acquisition-reference table (DATA-13) is a separate store with its own
// port adapter, so no tenant-table role can reach a platform definition:
//
//	platform source PK = PLATFORM#SOURCE#<definitionId>          SK = META
//	catalogue index GSI1PK = PLATFORM#SOURCE_CATALOGUE#<bucket>  GSI1SK = SOURCE#<definitionId>
//
// Both outboxes are co-located in their aggregate partitions as
// SK=OUTBOX#V#<020d version>#<03d ordinal> (DKP-13, outbox.go): the tenant
// outbox in the policy and run partitions, with a worker-only pending index
// per cell, and the platform outbox in the definition partitions, with the
// platform pending index PLATFORM#OUTBOX#<day>#<shard>.
const (
	// sourcePolicyType, acquisitionRunType and platformSourceType are the
	// aggregate TYPE tokens, named after the context's language: a tenant's
	// SourcePolicy, its AcquisitionRun, and the platform's source definition.
	sourcePolicyType   keygrammar.AggregateType = "SOURCE_POLICY"
	acquisitionRunType keygrammar.AggregateType = "ACQUISITION_RUN"
	platformSourceType keygrammar.AggregateType = "SOURCE"

	// receiptLabel is the child label of a run's receipts.
	receiptLabel keygrammar.Label = "RECEIPT"

	// catalogueQuery and catalogueLabel name the platform catalogue listing.
	catalogueQuery keygrammar.Query = "SOURCE_CATALOGUE"
	catalogueLabel keygrammar.Label = "SOURCE"

	// bucketScheme is the fixed-bucket scheme of the inventory and the
	// catalogue index. Its count is one: no application sharding (clause 11.6).
	bucketScheme = keygrammar.BucketSchemeV1

	// schemaVersion is the stored shape of policy, run, receipt and definition
	// items. Version 2 is the aggregate-partition layout with receipts as child
	// items; version 1 filed a tenant under one partition with receipts inline.
	schemaVersion = 2
)

// PolicyPartitionKey is a source policy's aggregate partition,
// TENANT#<t>#SOURCE_POLICY#<policyId>. It refuses the platform scope and an
// unset scope.
func PolicyPartitionKey(scope sk.DataScope, id domain.SourcePolicyId) (keygrammar.PartitionKey, error) {
	return keygrammar.TenantPartition(scope, sourcePolicyType, id)
}

// RunPartitionKey is an acquisition run's aggregate partition,
// TENANT#<t>#ACQUISITION_RUN#<runId>. The run's receipts are child items in
// the same partition, so a run and the evidence it collected commit together
// in one single-scope transaction (clause 7).
func RunPartitionKey(scope sk.DataScope, id domain.RunId) (keygrammar.PartitionKey, error) {
	return keygrammar.TenantPartition(scope, acquisitionRunType, id)
}

// ReceiptSortKey is the sort key of a run's ordinal-th receipt,
// RECEIPT#<020d>, counted from one in the order the run accepted them. The
// ordinal is the position the run holds the receipt at, so the partition reads
// back in acceptance order without a sort attribute, and an ordinal is never
// reused because a run's receipts only grow.
func ReceiptSortKey(ordinal uint64) (keygrammar.SortKey, error) {
	if ordinal == 0 {
		return keygrammar.SortKey{}, keygrammar.ErrOrdinalInvalid
	}
	return keygrammar.ChildSortKey(receiptLabel, ordinal)
}

// DefinitionPartitionKey is a platform source definition's partition in the
// acquisition-reference table, PLATFORM#SOURCE#<definitionId>. It refuses a
// tenant scope and an unset scope: a tenant never writes platform scope.
func DefinitionPartitionKey(scope sk.DataScope, id domain.PlatformSourceDefinitionId) (keygrammar.PartitionKey, error) {
	return keygrammar.PlatformPartition(scope, platformSourceType, id)
}

// CataloguePartitionKey is one bucket of the platform catalogue listing,
// PLATFORM#SOURCE_CATALOGUE#<bucket>. It refuses a tenant scope.
func CataloguePartitionKey(scope sk.DataScope, bucket keygrammar.FixedBucket) (keygrammar.IndexKey, error) {
	return keygrammar.PlatformIndexPartition(scope, catalogueQuery, bucket)
}

// catalogueEntry renders a definition's catalogue index attributes. The
// bucket is the scheme's bucket for the definition's base partition, so a
// definition never moves between buckets while the scheme holds.
func catalogueEntry(scope sk.DataScope, pk keygrammar.PartitionKey, id domain.PlatformSourceDefinitionId) (keygrammar.IndexKey, keygrammar.SortKey, error) {
	bucket, err := bucketScheme.BucketFor(pk)
	if err != nil {
		return keygrammar.IndexKey{}, keygrammar.SortKey{}, err
	}
	gsiPK, err := CataloguePartitionKey(scope, bucket)
	if err != nil {
		return keygrammar.IndexKey{}, keygrammar.SortKey{}, err
	}
	gsiSK, err := keygrammar.SortKeyOf(keygrammar.IdPart(catalogueLabel, id))
	if err != nil {
		return keygrammar.IndexKey{}, keygrammar.SortKey{}, err
	}
	return gsiPK, gsiSK, nil
}

// inventoryEntry renders the clause 9 inventory attributes of one tenant-owned
// item. keygrammar refuses a base key of another tenant than scope.
func inventoryEntry(scope sk.DataScope, pk keygrammar.PartitionKey, sortKey keygrammar.SortKey) (keygrammar.IndexKey, keygrammar.SortKey, error) {
	return keygrammar.InventoryEntry(scope, bucketScheme, pk, sortKey)
}

// ErrUnscoped is returned by the outbox readers and the integration mapper
// when handed a scope nobody set, so a missing scope
// surfaces as a refusal at the storage edge rather than as a key that happens
// to look plausible. The aggregate key builders above fail with keygrammar's
// ErrScopeMissing instead.
var ErrUnscoped = &KeyError{detail: "no usable data scope was supplied to a key builder"}

// KeyError is a typed failure at the storage edge: a record read or written
// under a scope it does not belong to, or stored bytes that do not rebuild an
// aggregate. Aggregate key construction fails with keygrammar's own *Error.
type KeyError struct{ detail string }

func (e *KeyError) Error() string { return "acquisition_key_unscoped: " + e.detail }

// Is matches any *KeyError, so a caller can test for the family.
func (e *KeyError) Is(target error) bool {
	_, ok := target.(*KeyError)
	return ok
}

// CauseCode and CauseDetail let a log line name a key refusal by its code and
// detail (httpjson.Coded, N-67). KeyError is declared here, in adapters/outbound,
// where no inbound adapter's typedCause can name it. The code is the one Error()
// leads with, and the detail is written at each construction site from constants.
func (e *KeyError) CauseCode() string   { return "acquisition_key_unscoped" }
func (e *KeyError) CauseDetail() string { return e.detail }
