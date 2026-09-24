// Package outbound implements the Newsletter application ports: persistence
// records, key construction, content storage, mapping and the transactional
// outbox.
//
// Everything about storage lives here. The domain has no tags and no knowledge
// of a table; the application has no knowledge of a key.
package outbound

import (
	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The single-table layout (ADR-0003 clauses 2 and 11). Every key is rendered by
// internal/platform/keygrammar from the scope and a typed identifier; this file
// declares tokens and never spells a key. The partition is the aggregate, never
// the tenant or the tenant's context, so no partition grows with the number of
// documents a tenant keeps.
//
//	document  PK = TENANT#<tenantId>#NEWSLETTER#<newsletterId>  SK = META
//	version   PK = TENANT#<tenantId>#NEWSLETTER#<newsletterId>  SK = VER#<020d number>
//	listing   GSI1PK = TENANT#<tenantId>#NEWSLETTERS#<bucket>  GSI1SK = NEWSLETTER#<newsletterId>
//	body      PK = TENANT#<tenantId>#BODY#<sha256:...>         SK = META
//	inventory INVPK = TENANT#<tenantId>#INVENTORY#<bucket>     INVSK = <TYPE>#<id>#<PK>#<SK>
//	outbox    PK = TENANT#<tenantId>#NEWSLETTER#<newsletterId>  SK = OUTBOX#V#<020d version>#<03d ordinal>
//	pending   OPSPK = CELL#<cellId>#OUTBOX#<YYYY-MM-DD>#<shard>  (see outbox.go)
//
// NEWSLETTER is the context's own word for the aggregate: the NewsletterDocument
// is identified by a NewsletterId (nws_), and a document is what a tenant calls
// "a newsletter". META carries the document's state, aggregate version,
// approval and the head of its history (the latest version's number and hash),
// so a command reload and a listing read no version. Each version is its own
// immutable child item, written once with attribute_not_exists and never
// rewritten.
//
// Only META items carry the listing index attributes, so the index is sparse:
// a listing cannot reach a version item even by accident. Its partition has
// the fixed bucket segment from the first schema version, with one bucket
// (clause 11.6), and it projects the summary attributes only (clause 11.3).
//
// Every base item above, META, each VER child, each outbox row and each body,
// carries the ADR-0003 clause 9 inventory attribute from its first write
// (clause 11.7; data key design slices DKP-09 and DKP-15), so restore, export
// and offboarding enumerate a tenant's newsletters without knowing this
// layout. The listing and pending outbox index entries are projections, not
// items, and carry none.
//
// A body is addressed by the hash of its own bytes, which makes storing it
// idempotent: two versions with identical content, in one document or in two
// of the same tenant's documents, are one stored body, and a body can never be
// silently replaced under a hash that no longer describes it. It is addressed
// per tenant, never across tenants (ADR-0025), and its partition is that one
// body rather than the tenant's collection of bodies, which clause 2 refuses.
const (
	newsletterType keygrammar.AggregateType = "NEWSLETTER"
	bodyType       keygrammar.AggregateType = "BODY"
	versionLabel   keygrammar.Label         = "VER"
	listQuery      keygrammar.Query         = "NEWSLETTERS"
	listLabel      keygrammar.Label         = "NEWSLETTER"
)

// Record schema versions. The document, version and body records took their
// aggregate-partition shape in DKP-03 and the inventory attribute in DKP-09,
// so they are version 2. The outbox row has its own version: it moved from 1
// to 2 in DKP-15, when it left the tenant-wide TENANT#<t>#NEWSLETTER#OUTBOX
// partition for the document partition, lost its sequence and its stored
// domain event, and began to carry the rendered event record, the inventory
// attribute, the message and the pending-index attributes.
const (
	schemaVersion       = 2
	outboxSchemaVersion = 2
)

// listBuckets is the listing index's bucket scheme. Its count is one; raising
// it is an ADR-0003 clause 10 amendment made after measured evidence.
const listBuckets = keygrammar.BucketSchemeV1

// inventoryBuckets is the clause 9 inventory index's bucket scheme. Its count
// is one (clause 11.6); a larger count arrives as a new scheme, never as a
// change to this one.
const inventoryBuckets = keygrammar.BucketSchemeV1

// ErrUnscoped is returned when a record or a fact is handed a scope nobody
// set. It exists so a missing scope surfaces as a refusal at the storage edge
// rather than as a record that happens to look plausible. The key builders
// themselves refuse with keygrammar's typed errors.
var ErrUnscoped = &KeyError{detail: "no usable data scope was supplied to the newsletter store"}

// KeyError is a typed storage-edge refusal.
type KeyError struct{ detail string }

func (e *KeyError) Error() string { return "newsletter_key_unscoped: " + e.detail }
func (e *KeyError) Is(target error) bool {
	_, ok := target.(*KeyError)
	return ok
}

// DocumentPartitionKey is the partition of one document: its META item and
// every one of its versions. It refuses the platform scope and an unset scope.
func DocumentPartitionKey(scope sk.DataScope, id domain.NewsletterId) (keygrammar.PartitionKey, error) {
	return keygrammar.TenantPartition(scope, newsletterType, id)
}

// DocumentSortKey is the sort key of a document's own item.
func DocumentSortKey() keygrammar.SortKey { return keygrammar.Meta() }

// VersionSortKey is the sort key of one version under its document's
// partition. Twenty digits keep text order equal to version order.
func VersionSortKey(number uint64) (keygrammar.SortKey, error) {
	if number == 0 {
		return keygrammar.SortKey{}, &KeyError{detail: "a version is numbered from one"}
	}
	return keygrammar.ChildSortKey(versionLabel, number)
}

// ListPartitionKey is one bucket of a tenant's document listing. It refuses
// the platform scope and an unset scope.
func ListPartitionKey(scope sk.DataScope, bucket keygrammar.FixedBucket) (keygrammar.IndexKey, error) {
	return keygrammar.TenantIndexPartition(scope, listQuery, bucket)
}

// ListSortKey orders a tenant's listing by document id.
func ListSortKey(id domain.NewsletterId) (keygrammar.SortKey, error) {
	return keygrammar.SortKeyOf(keygrammar.IdPart(listLabel, id))
}

// listKeys renders both listing attributes a document's META item carries.
func listKeys(scope sk.DataScope, id domain.NewsletterId) (keygrammar.IndexKey, keygrammar.SortKey, error) {
	bucket, err := listBuckets.BucketFor(id)
	if err != nil {
		return keygrammar.IndexKey{}, keygrammar.SortKey{}, err
	}
	pk, err := ListPartitionKey(scope, bucket)
	if err != nil {
		return keygrammar.IndexKey{}, keygrammar.SortKey{}, err
	}
	sortKey, err := ListSortKey(id)
	if err != nil {
		return keygrammar.IndexKey{}, keygrammar.SortKey{}, err
	}
	return pk, sortKey, nil
}

// BodyPartitionKey is the partition of one tenant's body with this hash. It
// refuses the platform scope and an unset scope.
func BodyPartitionKey(scope sk.DataScope, hash sk.ContentHash) (keygrammar.PartitionKey, error) {
	return keygrammar.TenantPartition(scope, bodyType, hash)
}

// BodySortKey is the sort key of a body's one item.
func BodySortKey() keygrammar.SortKey { return keygrammar.Meta() }

// inventoryKeys renders the clause 9 inventory pair one base item carries:
// INVPK = TENANT#<t>#INVENTORY#<bucket>, INVSK = <TYPE>#<id>#<PK>#<SK>. The
// bucket is derived from the base partition, so every item of one document
// shares it and it never moves. It refuses the platform scope, an unset scope
// and a base key of another tenant.
func inventoryKeys(scope sk.DataScope, pk keygrammar.PartitionKey, sortKey keygrammar.SortKey) (string, string, error) {
	invPK, invSK, err := keygrammar.InventoryEntry(scope, inventoryBuckets, pk, sortKey)
	if err != nil {
		return "", "", err
	}
	return invPK.String(), invSK.String(), nil
}

// InventoryPartitionKeys returns every partition of one tenant's inventory,
// one per fixed bucket, in order. It refuses the platform scope and an unset
// scope.
func InventoryPartitionKeys(scope sk.DataScope) ([]keygrammar.IndexKey, error) {
	buckets, err := inventoryBuckets.Buckets()
	if err != nil {
		return nil, err
	}
	out := make([]keygrammar.IndexKey, 0, len(buckets))
	for _, bucket := range buckets {
		key, err := keygrammar.InventoryPartition(scope, bucket)
		if err != nil {
			return nil, err
		}
		out = append(out, key)
	}
	return out, nil
}
