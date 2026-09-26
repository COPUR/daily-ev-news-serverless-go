package keygrammar

import (
	"strings"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// IndexKey is a rendered GSI partition key. Tenant-facing ones lead with
// TENANT#<tenantId># and platform ones with PLATFORM# (ADR-0003 clause 3).
// The zero value is not a key.
type IndexKey struct {
	value    string
	tenant   sk.TenantId
	platform bool
}

// String is the rendered key.
func (k IndexKey) String() string { return k.value }

// IsZero reports whether the key was never built.
func (k IndexKey) IsZero() bool { return k.value == "" }

// Scope is the scope the key was built for.
func (k IndexKey) Scope() sk.DataScope { return scopeOf(k.tenant, k.platform) }

// MaxQualifiers bounds the qualifier segments of one listing key.
const MaxQualifiers = 4

// Qualifier is one segment that narrows a named listing: a value such as an
// editorial state, or a UTC day bucket. It is built by By or OnDay; the zero
// Qualifier is refused. A query name fixes what each qualifier position
// means.
type Qualifier struct {
	value string
	err   error
}

// By qualifies a listing by an identifier-shaped value.
func By(value Identifier) Qualifier {
	rendered, err := identifier(value)
	return Qualifier{value: rendered, err: err}
}

// OnDay qualifies a listing by the UTC day bucket of t.
func OnDay(t time.Time) Qualifier {
	rendered, err := DayBucket(t)
	return Qualifier{value: rendered, err: err}
}

// TenantIndexPartition renders a tenant-leading GSI partition for a named
// listing, TENANT#<tenantId>#<QUERY>[#<qualifier>...]#<fixedBucket>. The
// bucket is always the last segment and always present (ADR-0003 clause
// 11.6). Pool section 6's state list is
//
//	TenantIndexPartition(scope, "STATE", bucket, By(state), OnDay(updatedAt))
//	=> TENANT#<t>#STATE#<state>#<YYYY-MM-DD>#<bucket>
//
// and its membership projection inventory is
//
//	TenantIndexPartition(scope, "MEMBERSHIP", bucket)
//	=> TENANT#<t>#MEMBERSHIP#<bucket>
func TenantIndexPartition(scope sk.DataScope, query Query, bucket FixedBucket, qualifiers ...Qualifier) (IndexKey, error) {
	prefix, tenant, err := tenantPrefix(scope)
	if err != nil {
		return IndexKey{}, err
	}
	return indexKey(IndexKey{tenant: tenant}, prefix, query, bucket, qualifiers)
}

// PlatformIndexPartition renders a platform GSI partition,
// PLATFORM#<QUERY>[#<qualifier>...]#<fixedBucket>.
func PlatformIndexPartition(scope sk.DataScope, query Query, bucket FixedBucket, qualifiers ...Qualifier) (IndexKey, error) {
	if err := requirePlatform(scope); err != nil {
		return IndexKey{}, err
	}
	return indexKey(IndexKey{platform: true}, platformSegment, query, bucket, qualifiers)
}

func indexKey(key IndexKey, prefix string, query Query, bucket FixedBucket, qualifiers []Qualifier) (IndexKey, error) {
	q, err := token("a query", string(query), reservedQueries)
	if err != nil {
		return IndexKey{}, err
	}
	if len(qualifiers) > MaxQualifiers {
		return IndexKey{}, newError(CodeKeyInvalid, "a listing key has at most 4 qualifiers")
	}
	parts := []string{prefix, q}
	for _, qualifier := range qualifiers {
		if qualifier.err != nil {
			return IndexKey{}, qualifier.err
		}
		if qualifier.value == "" {
			return IndexKey{}, newError(CodeKeyInvalid, "a listing qualifier was never built")
		}
		parts = append(parts, qualifier.value)
	}
	b, err := bucket.render()
	if err != nil {
		return IndexKey{}, err
	}
	return index(key, append(parts, b))
}

// InventoryPartition renders TENANT#<tenantId>#INVENTORY#<fixedBucket>, one
// value of the clause 9 inventory index. Restore, export and offboarding read
// it for every bucket of the table's scheme.
func InventoryPartition(scope sk.DataScope, bucket FixedBucket) (IndexKey, error) {
	prefix, tenant, err := tenantPrefix(scope)
	if err != nil {
		return IndexKey{}, err
	}
	b, err := bucket.render()
	if err != nil {
		return IndexKey{}, err
	}
	return index(IndexKey{tenant: tenant}, []string{prefix, inventorySegment, b})
}

// InventoryEntry renders the inventory attribute pair every tenant-owned item
// carries from its first write (ADR-0003 clause 11.7, Pool section 6):
//
//	INVPK = TENANT#<tenantId>#INVENTORY#<fixedBucket>
//	INVSK = <TYPE>#<aggregateId>#<basePK>#<baseSK>
//
// TYPE and aggregateId are read from the base key rather than restated, and
// the bucket is the scheme's bucket for the base partition, so every item of
// one aggregate shares a bucket. It refuses a platform key and a base key of
// another tenant than scope.
func InventoryEntry(scope sk.DataScope, scheme BucketScheme, pk BaseKey, baseSK SortKey) (IndexKey, SortKey, error) {
	_, tenant, err := tenantPrefix(scope)
	if err != nil {
		return IndexKey{}, SortKey{}, err
	}
	if pk == nil || pk.base().IsZero() {
		return IndexKey{}, SortKey{}, newError(CodeKeyInvalid, "an inventory entry needs a base partition key")
	}
	if baseSK.IsZero() {
		return IndexKey{}, SortKey{}, newError(CodeKeyInvalid, "an inventory entry needs a base sort key")
	}
	base := pk.base()
	if base.platform || !base.tenant.Equal(tenant) {
		return IndexKey{}, SortKey{}, newError(CodeScopeMismatch, "an inventory entry lists only its own tenant's items")
	}
	bucket, err := scheme.BucketFor(base)
	if err != nil {
		return IndexKey{}, SortKey{}, err
	}
	invPK, err := InventoryPartition(scope, bucket)
	if err != nil {
		return IndexKey{}, SortKey{}, err
	}
	invSK, err := sortKey(strings.Join([]string{base.typ, base.id, base.value, baseSK.value}, separator))
	if err != nil {
		return IndexKey{}, SortKey{}, err
	}
	return invPK, invSK, nil
}

func index(key IndexKey, parts []string) (IndexKey, error) {
	value := strings.Join(parts, separator)
	if len(value) > MaxPartitionKeyBytes {
		return IndexKey{}, newError(CodeKeyTooLong, "an index partition key exceeds its bound")
	}
	key.value = value
	return key, nil
}
