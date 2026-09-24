package keygrammar

import (
	"fmt"
	"hash/fnv"
	"time"
)

// KeyTimeLayout is the one layout a time takes inside a key (ADR-0003 clause
// 11.4). It is fixed width — 30 bytes, nine fractional digits always present —
// so byte order is time order. time.RFC3339Nano is not a key format: it drops
// trailing zeros, and "...:00Z" then sorts after "...:00.5Z".
const KeyTimeLayout = "2006-01-02T15:04:05.000000000Z"

// DayBucketLayout is the UTC day segment of a time-bucketed index key.
const DayBucketLayout = "2006-01-02"

// FirstBucketCount is the count every fixed bucket segment starts with: one,
// which is no application sharding (ADR-0003 clauses 10 and 11.6). The segment
// is present from the first schema version so that a measured, amended higher
// count changes a constant rather than a key shape.
const FirstBucketCount = 1

const maxBucketCount = 100

// checkKeyTime refuses a zero time and any year outside 0001..9999, where the
// layout's four-digit year would stop sorting.
func checkKeyTime(t time.Time) error {
	if t.IsZero() {
		return fail(CodeTimeInvalid, "a key time must be set")
	}
	if y := t.UTC().Year(); y < 1 || y > 9999 {
		return fail(CodeTimeInvalid, "a key time is within years 0001 to 9999")
	}
	return nil
}

// KeyTime renders t in UTC with KeyTimeLayout.
func KeyTime(t time.Time) (string, error) {
	if err := checkKeyTime(t); err != nil {
		return "", err
	}
	return t.UTC().Format(KeyTimeLayout), nil
}

// DayBucket renders t's UTC day with DayBucketLayout.
func DayBucket(t time.Time) (string, error) {
	if err := checkKeyTime(t); err != nil {
		return "", err
	}
	return t.UTC().Format(DayBucketLayout), nil
}

// FixedBucket deterministically assigns discriminator to one of count buckets
// and renders it as two digits, 00..99. The same discriminator always lands in
// the same bucket for a given count, which keeps inventory, export and erasure
// enumeration deterministic (ADR-0003 clause 10). With FirstBucketCount every
// discriminator lands in "00".
func FixedBucket(count int, discriminator string) (string, error) {
	if count < 1 || count > maxBucketCount {
		return "", fail(CodeBucketInvalid, "a bucket count is 1 to %d", maxBucketCount)
	}
	if err := checkValue(discriminator); err != nil {
		return "", err
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(discriminator)) // hash.Hash.Write never returns an error
	return fmt.Sprintf("%02d", h.Sum32()%uint32(count)), nil
}

func checkBucket(bucket string) error {
	if len(bucket) != 2 || bucket[0] < '0' || bucket[0] > '9' || bucket[1] < '0' || bucket[1] > '9' {
		return fail(CodeBucketInvalid, "a bucket is two digits, as FixedBucket renders it")
	}
	return nil
}
