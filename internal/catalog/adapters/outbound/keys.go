package outbound

import (
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The key layout (ADR-0003 clause 2 as amended 2026-09-24, clause 11; data key
// design plan slice DKP-08). Every key is rendered by internal/platform/keygrammar
// from the scope and a typed identity; nothing in this file spells one.
//
//	import     PK = TENANT#<t>#IMPORT#<importId>           SK = META
//	  chunk    PK = TENANT#<t>#IMPORT#<importId>           SK = CHUNK#<020d chunkNumber>
//	  product  PK = TENANT#<t>#IMPORT#<importId>           SK = PRODUCT#<productId>
//	  listing  GSI1PK = TENANT#<t>#IMPORTS#<bucket>        GSI1SK = REQUESTED#<keyTime>#IMPORT#<importId>  (META only)
//	source     PK = TENANT#<t>#IMPORT_SOURCE#<sha256:...>  SK = META
//	catalogue  PK = TENANT#<t>#CATALOG#<t>                 SK = META
//	  history  PK = TENANT#<t>#CATALOG#<t>                 SK = ACTIVATION#<020d ordinal>
//	outbox     PK = the import or catalogue partition      SK = OUTBOX#V#<020d version>#<03d ordinal>  (outbox.go, DKP-12)
//	inventory  INVPK = TENANT#<t>#INVENTORY#<bucket>       INVSK = <TYPE>#<id>#<PK>#<SK>  (every item above)
//
// Why each one has this shape:
//
//   - An import is an aggregate, so it is a partition. Its chunks are child
//     items numbered by the chunk's own ordinal, and its products are child
//     items keyed by product id: a vendor file of 500 chunks of 1000 products
//     cannot be one item, and clause 11.1 forbids a list bounded only by count.
//     Products stay import-first (ADR-0028 decision 7) because the import is
//     their partition: a newer version writes a different partition, never an
//     older one's items, so the immutability rule is still a key layout. The
//     live catalogue is read as one query within the active import's
//     partition, and one product is one GetItem.
//   - The source item is a uniqueness claim, not an aggregate: "one import per
//     declared source digest, per tenant" (ADR-0028 decision 1). DynamoDB
//     enforces uniqueness only through a conditional write on an item whose key
//     is the unique value, so the claim is its own partition keyed by the
//     digest, written with attribute_not_exists(PK) in the same one-tenant
//     transaction as the import's META (clause 7 admits a scoped claim of the
//     same invariant). It cannot be a sort key under the import, because the
//     question it answers is asked before the import id is known; it cannot be
//     a tenant-wide SOURCE partition, because that is the shape the clause 2
//     amendment forbids. Being tenant-leading, two tenants may load the same
//     file and collide on nothing.
//   - A tenant has exactly one catalogue (domain.NewCatalog), so the catalogue's
//     identity is its tenant. Rendering the aggregate id from the scope's
//     TenantId invents no singleton id and no sentinel. Its activation record
//     is history, so each activation is a child item; META carries the active
//     pointer, the version and the count, which is all a listing reads.
//   - Listing a tenant's imports is the one tenant-wide query this context
//     has. It goes through a tenant-leading index (clauses 3 and 5), projected
//     from META only, in request-time order with the import id breaking ties,
//     and never through the base table.
//   - Every tenant-owned item carries the clause 9 inventory attribute from its
//     first write (clause 11.7), so restore, export and offboarding enumerate
//     this context without knowing any of the shapes above.
//
// There is no platform fact in this context, so no PLATFORM# key exists here,
// and every builder below refuses the platform scope. The outbox rows and the
// worker-only pending outbox index are laid out in outbox.go (DKP-12); they
// too are rendered by keygrammar, so no key in this context is spelled by hand.

// The segment tokens. They are typed so a label cannot stand in for a type.
const (
	importType       keygrammar.AggregateType = "IMPORT"
	importSourceType keygrammar.AggregateType = "IMPORT_SOURCE"
	catalogType      keygrammar.AggregateType = "CATALOG"

	chunkLabel      keygrammar.Label = "CHUNK"
	productLabel    keygrammar.Label = "PRODUCT"
	activationLabel keygrammar.Label = "ACTIVATION"
	requestedLabel  keygrammar.Label = "REQUESTED"
	importLabel     keygrammar.Label = "IMPORT"

	importsQuery keygrammar.Query = "IMPORTS"
)

// bucketScheme is the scheme this context's table is written under. Its count
// is one (clause 11.6); a larger count arrives as a new scheme, never as a
// change to this one.
const bucketScheme = keygrammar.BucketSchemeV1

// ImportPartitionKey is one import's partition: its META, its chunks and the
// products it states.
func ImportPartitionKey(scope sk.DataScope, id domain.ImportId) (keygrammar.PartitionKey, error) {
	return keygrammar.TenantPartition(scope, importType, id)
}

// SourcePartitionKey is the uniqueness claim for one declared source digest.
func SourcePartitionKey(scope sk.DataScope, hash sk.ContentHash) (keygrammar.PartitionKey, error) {
	return keygrammar.TenantPartition(scope, importSourceType, hash)
}

// CatalogPartitionKey is the tenant's one catalogue. Its identity is the
// scope's own tenant, so a caller cannot name another.
func CatalogPartitionKey(scope sk.DataScope) (keygrammar.PartitionKey, error) {
	// For the platform or an unset scope the tenant is zero, and the builder
	// refuses the scope before it looks at the identity.
	tenant, _ := scope.TenantId()
	return keygrammar.TenantPartition(scope, catalogType, tenant)
}

// ChunkSortKey is one chunk of an import, numbered from one.
func ChunkSortKey(number uint32) (keygrammar.SortKey, error) {
	if number == 0 {
		return keygrammar.SortKey{}, &keygrammar.Error{Code: keygrammar.CodeOrdinalInvalid, Detail: "a chunk is numbered from one"}
	}
	return keygrammar.ChildSortKey(chunkLabel, uint64(number))
}

// ProductSortKey is one product under the import that stated it.
func ProductSortKey(id domain.ProductId) (keygrammar.SortKey, error) {
	return keygrammar.SortKeyOf(keygrammar.IdPart(productLabel, id))
}

// ActivationSortKey is the ordinal-th activation of the catalogue, from one.
func ActivationSortKey(ordinal uint64) (keygrammar.SortKey, error) {
	if ordinal == 0 {
		return keygrammar.SortKey{}, &keygrammar.Error{Code: keygrammar.CodeOrdinalInvalid, Detail: "an activation is numbered from one"}
	}
	return keygrammar.ChildSortKey(activationLabel, ordinal)
}

// ImportListPartition is one bucket of the tenant's import listing index.
func ImportListPartition(scope sk.DataScope, bucket keygrammar.FixedBucket) (keygrammar.IndexKey, error) {
	return keygrammar.TenantIndexPartition(scope, importsQuery, bucket)
}

// ImportListSortKey orders the listing by when an import was requested, in the
// fixed-width key time, with the import id breaking a tie.
func ImportListSortKey(requestedAt time.Time, id domain.ImportId) (keygrammar.SortKey, error) {
	return keygrammar.SortKeyOf(keygrammar.TimePart(requestedLabel, requestedAt), keygrammar.IdPart(importLabel, id))
}

// importListKeys places an import's META in the listing index. The bucket is
// derived from the import's own partition, so it never moves.
func importListKeys(scope sk.DataScope, pk keygrammar.PartitionKey, requestedAt time.Time, id domain.ImportId) (keygrammar.IndexKey, keygrammar.SortKey, error) {
	bucket, err := bucketScheme.BucketFor(pk)
	if err != nil {
		return keygrammar.IndexKey{}, keygrammar.SortKey{}, err
	}
	listPK, err := ImportListPartition(scope, bucket)
	if err != nil {
		return keygrammar.IndexKey{}, keygrammar.SortKey{}, err
	}
	listSK, err := ImportListSortKey(requestedAt, id)
	if err != nil {
		return keygrammar.IndexKey{}, keygrammar.SortKey{}, err
	}
	return listPK, listSK, nil
}
