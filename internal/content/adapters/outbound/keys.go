// Package outbound implements the Content and editorial application ports:
// persistence records, key construction, mapping, and the transactional outbox.
//
// Everything about storage lives here. The domain has no tags and no knowledge
// of a table; the application has no knowledge of a key.
package outbound

import (
	"errors"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The table layout (ADR-0003 clauses 2, 3 and 11; data key design slice
// DKP-02). The partition is the article, never the tenant: one partition holds
// one aggregate and its history, so one busy tenant is many partitions and an
// article's history cannot grow inside one item.
//
//	article META  PK = TENANT#<t>#ARTICLE#<articleId>  SK = META
//	revision      PK = TENANT#<t>#ARTICLE#<articleId>  SK = REV#<020d revision>
//	state index   GSI1PK = TENANT#<t>#STATE#<state>#<YYYY-MM-DD>#<bucket>
//	              GSI1SK = UPDATED#<key time>#ARTICLE#<articleId>
//	outbox row    PK = TENANT#<t>#ARTICLE#<articleId>  SK = OUTBOX#V#<020d version>#<03d ordinal>
//	pending idx   OPSPK = CELL#<cellId>#OUTBOX#<YYYY-MM-DD>#<shard>   (worker-only, sparse)
//	              OPSSK = <next attempt key time>#TENANT#<t>#<eventId>
//	inbox claim   PK = TENANT#<t>#INBOX#CONTENT_NORMALIZER#FACT#<messageId>  SK = META
//	inventory     INVPK = TENANT#<t>#INVENTORY#<bucket>
//	              INVSK = <TYPE>#<id>#<PK>#<SK>  (META, every REV and OUTBOX child, every claim)
//
// The outbox and the pending index are described in outbox.go (data key design
// slice DKP-10), the inbox in inbox.go.
//
// META carries the state, the expected version, approval, publication, origin
// and a summary of the current revision, so a listing never reads a revision.
// Each revision is its own item with its body inline (clause 11.2).
//
// The state index is written only by META. Its day is the UTC day of the
// article's last change (updatedAt), the same instant its sort key renders at
// fixed width, so an entry lives in exactly one day partition and byte order
// within a day is time order (clause 11.4). The bucket is the first schema
// version's fixed bucket (clause 11.6): one bucket, present in the key so that
// a later count changes a constant, not a shape. The index projects the
// summary attributes of StateIndexEntry only (INCLUDE, clause 11.3).
//
// META, every REV child, every outbox row and every inbox claim carry the
// ADR-0003 clause 9 inventory attribute from their first write (clause 11.7;
// data key design slices DKP-09 and DKP-10), so restore, export and
// offboarding enumerate a tenant's items without knowing this layout. The
// state index and pending outbox index entries are not base items: each is
// DynamoDB's projection of a base item, rebuilt by the index itself, and
// neither carries nor needs the inventory attribute.
//
// Every key is rendered by internal/platform/keygrammar from a scope and typed
// segments. A caller never supplies a key, a prefix or a partition: a caller
// that can name a key can name someone else's.
const (
	articleType   keygrammar.AggregateType = "ARTICLE"
	revisionLabel keygrammar.Label         = "REV"
	stateQuery    keygrammar.Query         = "STATE"
	updatedLabel  keygrammar.Label         = "UPDATED"
	articleLabel  keygrammar.Label         = "ARTICLE"

	// articleSchemaVersion is the stored shape of META and REV items. It
	// moved from 1 to 2 when articles were re-keyed from one tenant partition
	// holding a revision list to an article partition with revision children.
	articleSchemaVersion = 2

	// stateIndexBuckets is the fixed bucket scheme of the state index.
	stateIndexBuckets = keygrammar.BucketSchemeV1

	// inventoryBuckets is the fixed bucket scheme of the clause 9 inventory
	// index. Its count is one (clause 11.6); a larger count arrives as a new
	// scheme, never as a change to this one.
	inventoryBuckets = keygrammar.BucketSchemeV1
)

// ErrUnscoped is returned by every key builder when it is handed a scope nobody
// set. It exists so a missing scope surfaces as a refusal at the storage edge
// rather than as a key that happens to look plausible.
var ErrUnscoped = &KeyError{detail: "no usable data scope was supplied to a key builder"}

// KeyError is a typed key-construction failure.
type KeyError struct {
	detail string
	cause  error
}

func (e *KeyError) Error() string { return "editorial_key_unscoped: " + e.detail }
func (e *KeyError) Is(target error) bool {
	_, ok := target.(*KeyError)
	return ok
}

// CauseCode and CauseDetail let a log line name a key refusal by its code and
// detail (httpjson.Coded, N-67). KeyError is declared here, in adapters/outbound,
// where no inbound adapter's typedCause can name it. The code is the one Error()
// leads with, and the detail is written at each construction site from constants.
func (e *KeyError) CauseCode() string   { return "editorial_key_unscoped" }
func (e *KeyError) CauseDetail() string { return e.detail }

// Unwrap exposes a key grammar cause, so errors.Is against a keygrammar
// sentinel still holds.
func (e *KeyError) Unwrap() error { return e.cause }

// requireTenant refuses an unset scope with ErrUnscoped and the platform scope
// with a KeyError, before any key is rendered.
func requireTenant(scope sk.DataScope) error {
	if err := scope.Validate(); err != nil {
		return ErrUnscoped
	}
	if !scope.IsTenant() {
		return &KeyError{detail: "editorial rows are tenant-owned; the platform scope has no editorial partition"}
	}
	return nil
}

// keyFailure wraps a key grammar refusal in this adapter's error type. The
// grammar never repeats its input, and neither does this.
func keyFailure(what string, err error) error {
	var ke *KeyError
	if errors.As(err, &ke) {
		return err
	}
	return &KeyError{detail: what, cause: err}
}

// ArticlePartitionKey is the aggregate partition of one article in one scope:
// TENANT#<t>#ARTICLE#<articleId>. The same article id in two tenants renders
// two partitions.
func ArticlePartitionKey(scope sk.DataScope, id domain.ArticleId) (keygrammar.PartitionKey, error) {
	if err := requireTenant(scope); err != nil {
		return keygrammar.PartitionKey{}, err
	}
	if id.IsZero() {
		return keygrammar.PartitionKey{}, &KeyError{detail: "an article partition needs an article id"}
	}
	pk, err := keygrammar.TenantPartition(scope, articleType, id)
	if err != nil {
		return keygrammar.PartitionKey{}, keyFailure("an article partition could not be rendered", err)
	}
	return pk, nil
}

// MetaSortKey is SK=META, the article's state and current-revision summary.
func MetaSortKey() keygrammar.SortKey { return keygrammar.Meta() }

// RevisionSortKey is SK=REV#<020d>, one revision child. Twenty digits keep
// text order equal to revision order.
func RevisionSortKey(number domain.RevisionNumber) (keygrammar.SortKey, error) {
	if number.IsZero() {
		return keygrammar.SortKey{}, &KeyError{detail: "a revision key needs a revision number"}
	}
	key, err := keygrammar.ChildSortKey(revisionLabel, number.Uint())
	if err != nil {
		return keygrammar.SortKey{}, keyFailure("a revision key could not be rendered", err)
	}
	return key, nil
}

// StateIndexBuckets returns every fixed bucket of the state index, in order.
// A listing reads all of them for each day it covers.
func StateIndexBuckets() ([]keygrammar.FixedBucket, error) {
	buckets, err := stateIndexBuckets.Buckets()
	if err != nil {
		return nil, keyFailure("the state index bucket scheme is unknown", err)
	}
	return buckets, nil
}

// stateIndexBucketFor places one article in a state index bucket. Under the
// first scheme every article lands in bucket 000.
func stateIndexBucketFor(id domain.ArticleId) (keygrammar.FixedBucket, error) {
	bucket, err := stateIndexBuckets.BucketFor(id)
	if err != nil {
		return keygrammar.FixedBucket{}, keyFailure("an article could not be placed in a state index bucket", err)
	}
	return bucket, nil
}

// StateIndexPartitionKey is the state index partition for one state, one UTC
// day and one fixed bucket: TENANT#<t>#STATE#<state>#<YYYY-MM-DD>#<bucket>. It
// is tenant-leading, so the index cannot be read across tenants.
func StateIndexPartitionKey(scope sk.DataScope, state domain.EditorialState, day time.Time, bucket keygrammar.FixedBucket) (keygrammar.IndexKey, error) {
	if err := requireTenant(scope); err != nil {
		return keygrammar.IndexKey{}, err
	}
	if _, err := domain.ParseEditorialState(string(state)); err != nil {
		return keygrammar.IndexKey{}, &KeyError{detail: "a state index key needs a known editorial state"}
	}
	key, err := keygrammar.TenantIndexPartition(scope, stateQuery, bucket, keygrammar.By(state), keygrammar.OnDay(day))
	if err != nil {
		return keygrammar.IndexKey{}, keyFailure("a state index key could not be rendered", err)
	}
	return key, nil
}

// StateIndexSortKey orders one day's entries by last change at fixed width,
// then by article id: UPDATED#<2006-01-02T15:04:05.000000000Z>#ARTICLE#<id>.
// Byte order is time order, so "...:00Z" sorts before "...:00.5Z" (DKB-06).
func StateIndexSortKey(updatedAt time.Time, id domain.ArticleId) (keygrammar.SortKey, error) {
	if id.IsZero() {
		return keygrammar.SortKey{}, &KeyError{detail: "a state index sort key needs an article id"}
	}
	key, err := keygrammar.SortKeyOf(keygrammar.TimePart(updatedLabel, updatedAt), keygrammar.IdPart(articleLabel, id))
	if err != nil {
		return keygrammar.SortKey{}, keyFailure("a state index sort key could not be rendered", err)
	}
	return key, nil
}

// inventoryKeys renders the clause 9 inventory pair of one base item:
// INVPK = TENANT#<t>#INVENTORY#<bucket>, INVSK = ARTICLE#<id>#<PK>#<SK>. The
// bucket is derived from the article partition, so every item of one article
// shares it and it never moves.
func inventoryKeys(scope sk.DataScope, pk keygrammar.PartitionKey, sortKey keygrammar.SortKey) (string, string, error) {
	if err := requireTenant(scope); err != nil {
		return "", "", err
	}
	invPK, invSK, err := keygrammar.InventoryEntry(scope, inventoryBuckets, pk, sortKey)
	if err != nil {
		return "", "", keyFailure("an inventory entry could not be rendered", err)
	}
	return invPK.String(), invSK.String(), nil
}

// InventoryPartitionKeys returns every partition of one tenant's inventory,
// one per fixed bucket, in order. Restore, export and offboarding read all of
// them. It refuses the platform scope and an unset scope.
func InventoryPartitionKeys(scope sk.DataScope) ([]keygrammar.IndexKey, error) {
	if err := requireTenant(scope); err != nil {
		return nil, err
	}
	buckets, err := inventoryBuckets.Buckets()
	if err != nil {
		return nil, keyFailure("the inventory bucket scheme is unknown", err)
	}
	out := make([]keygrammar.IndexKey, 0, len(buckets))
	for _, bucket := range buckets {
		key, err := keygrammar.InventoryPartition(scope, bucket)
		if err != nil {
			return nil, keyFailure("an inventory partition could not be rendered", err)
		}
		out = append(out, key)
	}
	return out, nil
}
