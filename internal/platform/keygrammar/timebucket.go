package keygrammar

import (
	"time"
)

// TimeBucketScheme is a schema-versioned time-bucket width: how much time one
// <timeBucket> segment of a worker-only discovery index covers (ADR-0003
// clauses 3 and 11.5, ADR-0004 clause 5). It is the time counterpart of
// BucketScheme and follows the same rule: the segment is present from the
// first schema version, the width is a closed constant rather than a number a
// caller supplies, and a different width arrives as a new scheme, so items
// written under the old one still enumerate. Changing the width is therefore a
// constant change plus an ADR-0003 amendment, never a key-shape change: the
// segment count of every key that carries one stays the same.
//
// A table records the scheme it was written under beside its schemaVersion.
type TimeBucketScheme uint8

// TimeBucketSchemeV1 is the first scheme: one UTC calendar day, rendered
// YYYY-MM-DD (DayBucketLayout). It is the width of the pending outbox index
// CELL#<cellId>#OUTBOX#<timeBucket>#<fixedShard>, decided for data key design
// slice DKP-10 and recorded in ADR-0003 clause 11.5 before any fixture
// measured it (P-04).
const TimeBucketSchemeV1 TimeBucketScheme = 1

// TimeBucketWidthV1 is TimeBucketSchemeV1's width.
const TimeBucketWidthV1 = 24 * time.Hour

// Width is the scheme's width, or zero for a scheme that does not exist.
func (s TimeBucketScheme) Width() time.Duration {
	switch s {
	case TimeBucketSchemeV1:
		return TimeBucketWidthV1
	default:
		return 0
	}
}

// BucketOf returns the bucket of the scheme that contains t, in UTC. It
// refuses the zero time, which is a forgotten one, and years outside
// 0000..9999, exactly as KeyTime does.
func (s TimeBucketScheme) BucketOf(t time.Time) (TimeBucket, error) {
	if s.Width() == 0 {
		return TimeBucket{}, newError(CodeBucketInvalid, "unknown time bucket scheme")
	}
	u, err := keyInstant(t)
	if err != nil {
		return TimeBucket{}, err
	}
	// One scheme exists, and its bucket is the UTC calendar day. A narrower
	// scheme adds its own truncation here.
	return TimeBucket{scheme: s, start: time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)}, nil
}

// TimeBucket is one bucket of one time-bucket scheme. The zero value belongs to
// no scheme and every builder refuses it, so a forgotten bucket fails closed.
type TimeBucket struct {
	scheme TimeBucketScheme
	start  time.Time
}

// String renders the bucket, YYYY-MM-DD under TimeBucketSchemeV1, or "" for the
// zero value.
func (b TimeBucket) String() string {
	if b.scheme.Width() == 0 {
		return ""
	}
	return b.start.Format(DayBucketLayout)
}

// IsZero reports whether the bucket was never built.
func (b TimeBucket) IsZero() bool { return b.scheme.Width() == 0 }

// Scheme is the scheme the bucket belongs to.
func (b TimeBucket) Scheme() TimeBucketScheme { return b.scheme }

// Start is the first instant the bucket covers, in UTC.
func (b TimeBucket) Start() time.Time { return b.start }

// End is the first instant after the bucket, in UTC.
func (b TimeBucket) End() time.Time {
	if b.IsZero() {
		return time.Time{}
	}
	return b.start.Add(b.scheme.Width())
}

// Contains reports whether t falls in the bucket.
func (b TimeBucket) Contains(t time.Time) bool {
	if b.IsZero() || t.IsZero() {
		return false
	}
	u := t.UTC()
	return !u.Before(b.start) && u.Before(b.End())
}

// Next is the following bucket of the same scheme. A discovery sweep walks a
// bounded horizon with it; the horizon is the caller's, never this package's.
func (b TimeBucket) Next() (TimeBucket, error) {
	if b.IsZero() {
		return TimeBucket{}, newError(CodeBucketInvalid, "a time bucket from a known scheme is required")
	}
	return b.scheme.BucketOf(b.End())
}

func (b TimeBucket) render() (string, error) {
	if b.IsZero() || b.start.IsZero() {
		return "", newError(CodeBucketInvalid, "a time bucket from a known scheme is required")
	}
	return b.String(), nil
}
