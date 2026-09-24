package keygrammar

import (
	"strings"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The platform pending outbox index (ADR-0003 clause 11.5 as amended for data
// key design slice DKP-13). A platform-scope outbox row, such as one of
// Acquisition's platform source definitions, is co-located in its platform
// aggregate partition exactly as a tenant row is, and while it waits for a
// relay it carries the sparse attributes
//
//	PK = PLATFORM#OUTBOX#<timeBucket>#<fixedShard>
//	SK = <next attempt key time>#<eventId>
//
// It is the platform counterpart of the cell index CELL#<cellId>#OUTBOX#...,
// and deliberately a separate form rather than a PlatformScope variant of it:
// a cell index is tenant routing and never PlatformScope (clause 3), and a
// platform fact is no tenant's to route. Its partition leads with PLATFORM#,
// like the platform due-work index PLATFORM#DUE#<timeBucket>#<bucket> of the
// domain document's access-pattern catalogue, so a role scoped to platform
// keys reads it and a tenant-leading key can never reach it. The time bucket
// and shard are the same schema-versioned schemes as the cell index's
// (TimeBucketSchemeV1, one UTC day; BucketSchemeV1, one shard). The work
// segment is fixed, and OUTBOX is a reserved query token, so the generic
// PlatformIndexPartition cannot render this form.

// PlatformOutboxPartition renders PLATFORM#OUTBOX#<timeBucket>#<fixedShard>.
// It refuses a tenant scope and an unset scope, and a zero time bucket or
// shard.
func PlatformOutboxPartition(scope sk.DataScope, bucket TimeBucket, shard FixedBucket) (IndexKey, error) {
	if err := requirePlatform(scope); err != nil {
		return IndexKey{}, err
	}
	day, err := bucket.render()
	if err != nil {
		return IndexKey{}, err
	}
	s, err := shard.render()
	if err != nil {
		return IndexKey{}, err
	}
	return index(IndexKey{platform: true}, []string{platformSegment, outboxSegment, day, s})
}

// PlatformOutboxSortKey renders <KeyTime(nextAttempt)>#<eventId>, the sort key
// of the platform pending outbox index. Leading with the next attempt makes a
// partition a due-order queue, and the event id makes the key unique. It
// carries no scope segment because its partition already names the only scope
// it can hold, and it refuses a tenant scope and an unset scope, so a tenant
// fact cannot be filed in the platform queue.
func PlatformOutboxSortKey(nextAttempt time.Time, scope sk.DataScope, eventId Identifier) (SortKey, error) {
	if err := requirePlatform(scope); err != nil {
		return SortKey{}, err
	}
	at, err := KeyTime(nextAttempt)
	if err != nil {
		return SortKey{}, err
	}
	id, err := identifier(eventId)
	if err != nil {
		return SortKey{}, err
	}
	return sortKey(at + separator + id)
}

// PlatformOutboxEntry is what a platform pending outbox index sort key says:
// when the entry is next due and which event it announces. Its scope is the
// platform scope, always.
type PlatformOutboxEntry struct {
	NextAttempt time.Time
	EventId     Id
}

// Scope is the platform scope, the only scope the index holds.
func (e PlatformOutboxEntry) Scope() sk.DataScope { return sk.PlatformScope() }

// ParsePlatformOutboxSortKey reads a platform pending outbox index sort key
// back. Only a rendering PlatformOutboxSortKey would have produced is
// accepted: a canonical key time and one identifier, nothing else. A tenant
// pending entry (<time>#TENANT#<t>#<eventId>) is refused.
func ParsePlatformOutboxSortKey(value string) (PlatformOutboxEntry, error) {
	invalid := newError(CodeKeyInvalid, "not a platform pending outbox index sort key")
	parts := strings.Split(value, separator)
	if len(parts) != 2 {
		return PlatformOutboxEntry{}, invalid
	}
	at, err := ParseKeyTime(parts[0])
	if err != nil {
		return PlatformOutboxEntry{}, err
	}
	id, err := ParseId(parts[1])
	if err != nil {
		return PlatformOutboxEntry{}, err
	}
	again, err := PlatformOutboxSortKey(at, sk.PlatformScope(), id)
	if err != nil || again.value != value {
		return PlatformOutboxEntry{}, invalid
	}
	return PlatformOutboxEntry{NextAttempt: at, EventId: id}, nil
}
