package keygrammar

import (
	"fmt"
	"hash/fnv"
)

// BucketScheme is a schema-versioned fixed bucket count (ADR-0003 clauses 10
// and 11.6). Every fixed bucket or shard segment Pool section 6 names is
// present in the key from the first schema version, so that raising the
// count later changes a constant, not a key shape. A table records the scheme
// it was written under beside its schemaVersion.
//
// It is a closed set of constants rather than a number a caller supplies,
// because a runtime-variable bucket count is exactly what clause 10 forbids.
type BucketScheme uint8

// BucketSchemeV1 is the first scheme. Its count is one, which is no
// application sharding.
const BucketSchemeV1 BucketScheme = 1

// BucketCountV1 is BucketSchemeV1's count. A count above one is a clause 10
// amendment made after measured evidence, never a change to this constant: it
// arrives as a new scheme, so items written under V1 still enumerate.
const BucketCountV1 = 1

// bucketDigits is the fixed width of a rendered bucket. Three digits hold any
// count up to 1000 without changing the key's shape.
const bucketDigits = 3

// Count is the scheme's bucket count, or zero for a scheme that does not
// exist.
func (s BucketScheme) Count() int {
	switch s {
	case BucketSchemeV1:
		return BucketCountV1
	default:
		return 0
	}
}

// Bucket returns the bucket at index, which must lie in [0, Count).
func (s BucketScheme) Bucket(index int) (FixedBucket, error) {
	count := s.Count()
	if count == 0 {
		return FixedBucket{}, newError(CodeBucketInvalid, "unknown bucket scheme")
	}
	if index < 0 || index >= count {
		return FixedBucket{}, newError(CodeBucketInvalid, "bucket index outside the scheme's count")
	}
	return FixedBucket{scheme: s, index: uint16(index)}, nil
}

// Buckets enumerates every bucket of the scheme in order. Restore, export
// and offboarding read every one of them (ADR-0003 clause 9).
func (s BucketScheme) Buckets() ([]FixedBucket, error) {
	count := s.Count()
	if count == 0 {
		return nil, newError(CodeBucketInvalid, "unknown bucket scheme")
	}
	out := make([]FixedBucket, count)
	for i := range out {
		out[i] = FixedBucket{scheme: s, index: uint16(i)}
	}
	return out, nil
}

// BucketFor places an identity in a bucket deterministically: FNV-1a over
// the identity's rendering, modulo the count. The identity is hashed, never
// rendered, so it may be a rendered key. Under BucketSchemeV1 every identity
// lands in bucket 000.
func (s BucketScheme) BucketFor(identity Identifier) (FixedBucket, error) {
	count := s.Count()
	if count == 0 {
		return FixedBucket{}, newError(CodeBucketInvalid, "unknown bucket scheme")
	}
	if identity == nil {
		return FixedBucket{}, newError(CodeIdentifierInvalid, "a bucket needs an identity")
	}
	value := identity.String()
	if value == "" {
		return FixedBucket{}, newError(CodeIdentifierInvalid, "a bucket needs an identity")
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(value))
	return FixedBucket{scheme: s, index: uint16(h.Sum64() % uint64(count))}, nil
}

// FixedBucket is one bucket of one scheme. The zero value belongs to no
// scheme and every builder refuses it, so a forgotten bucket fails closed.
type FixedBucket struct {
	scheme BucketScheme
	index  uint16
}

// String renders the bucket as a fixed-width decimal index, or "" for the
// zero value.
func (b FixedBucket) String() string {
	if b.scheme.Count() == 0 {
		return ""
	}
	return fmt.Sprintf("%0*d", bucketDigits, b.index)
}

// Scheme is the scheme the bucket belongs to.
func (b FixedBucket) Scheme() BucketScheme { return b.scheme }

// Index is the bucket's position in its scheme.
func (b FixedBucket) Index() int { return int(b.index) }

func (b FixedBucket) render() (string, error) {
	count := b.scheme.Count()
	if count == 0 || int(b.index) >= count {
		return "", newError(CodeBucketInvalid, "a fixed bucket from a known scheme is required")
	}
	return b.String(), nil
}
