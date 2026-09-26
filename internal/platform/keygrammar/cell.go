package keygrammar

import (
	"strconv"
	"strings"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The worker-only cell indexes (ADR-0003 clause 3, Pool section 6). A cell
// index is routing, never PlatformScope: its partition names a cell rather
// than a scope, and every entry carries the tenant it belongs to in its sort
// key, so the worker that reads it can strongly reload that tenant's
// tenant-leading base item before any effect. It is read only by a named
// worker role, never by a tenant-facing adapter.
//
// One cell index is rendered here, the pending outbox index of ADR-0003
// clause 11.5 and ADR-0004 clause 5:
//
//	OPSPK = CELL#<cellId>#OUTBOX#<timeBucket>#<fixedShard>
//	OPSSK = <next attempt key time>#TENANT#<tenantId>#<eventId>
//
// The work segment is fixed rather than a caller's token, so no caller can
// render another cell index through this function. A future due-work index
// (CELL#<cellId>#DUE#...) gets its own function in the slice that needs it.

// MaxCellIdBytes bounds a cell identifier. It is a grammar bound chosen here,
// before any measurement, like MaxTokenBytes.
const MaxCellIdBytes = 64

const (
	cellSegment       = "CELL"
	cellOutboxSegment = "OUTBOX"
)

// CellId names the cell a deployment runs in. It is platform-generated routing
// metadata (ADR-0004 clause 2): it grants no access and selects no tenant. It
// exists only through ParseCellId, so a composition root parses its configured
// cell once and every key built from it is validated.
type CellId struct{ value string }

// ParseCellId validates a cell identifier: an identifier segment (non-empty,
// valid UTF-8, free of '#', control characters and white space) of at most
// MaxCellIdBytes.
func ParseCellId(value string) (CellId, error) {
	if len(value) > MaxCellIdBytes {
		return CellId{}, newError(CodeIdentifierInvalid, "a cell id must be 1.."+strconv.Itoa(MaxCellIdBytes)+" bytes")
	}
	if err := checkIdentifier(value); err != nil {
		return CellId{}, err
	}
	return CellId{value: value}, nil
}

// String returns the cell id, or "" for the zero CellId.
func (c CellId) String() string { return c.value }

// IsZero reports whether the CellId was never parsed.
func (c CellId) IsZero() bool { return c.value == "" }

// CellIndexKey is a rendered worker-only cell index partition key. It is its
// own type, with no Scope method, so it cannot be passed where a tenant or
// platform IndexKey is expected: a cell is not a scope. The zero value is not
// a key.
type CellIndexKey struct {
	value string
	cell  CellId
}

// String is the rendered key.
func (k CellIndexKey) String() string { return k.value }

// IsZero reports whether the key was never built.
func (k CellIndexKey) IsZero() bool { return k.value == "" }

// Cell is the cell the key routes to.
func (k CellIndexKey) Cell() CellId { return k.cell }

// CellOutboxPartition renders the pending outbox index partition,
// CELL#<cellId>#OUTBOX#<timeBucket>#<fixedShard>. The time bucket is the
// bucket of the entry's next attempt; the shard is a FixedBucket of a known
// scheme, present from the first schema version with a count of one (clause
// 11.6). A zero cell, time bucket or shard is refused.
func CellOutboxPartition(cell CellId, bucket TimeBucket, shard FixedBucket) (CellIndexKey, error) {
	if cell.IsZero() {
		return CellIndexKey{}, newError(CodeIdentifierInvalid, "a cell index needs a cell id")
	}
	day, err := bucket.render()
	if err != nil {
		return CellIndexKey{}, err
	}
	s, err := shard.render()
	if err != nil {
		return CellIndexKey{}, err
	}
	value := strings.Join([]string{cellSegment, cell.value, cellOutboxSegment, day, s}, separator)
	if len(value) > MaxPartitionKeyBytes {
		return CellIndexKey{}, newError(CodeKeyTooLong, "a cell index partition key exceeds its bound")
	}
	return CellIndexKey{value: value, cell: cell}, nil
}

// CellOutboxSortKey renders the pending outbox index sort key,
// <KeyTime(nextAttempt)>#TENANT#<tenantId>#<eventId>. Leading with the next
// attempt makes one partition a due-order queue; the tenant it carries is what
// the reading worker reloads under, and the event id makes the key unique. It
// refuses the platform scope and an unset scope: the context semantic outbox
// is tenant-owned, and a cell index is never PlatformScope.
func CellOutboxSortKey(nextAttempt time.Time, scope sk.DataScope, eventId Identifier) (SortKey, error) {
	prefix, _, err := tenantPrefix(scope)
	if err != nil {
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
	return sortKey(strings.Join([]string{at, prefix, id}, separator))
}

// CellOutboxEntry is what a pending outbox index sort key says: when the entry
// is next due, whose it is, and which event it announces. The tenant is
// routing, read back from the key; a worker reloads the tenant-leading base
// item under TenantScope(Tenant) and checks it before any effect.
type CellOutboxEntry struct {
	NextAttempt time.Time
	Tenant      sk.TenantId
	EventId     Id
}

// Scope is the tenant scope the entry names.
func (e CellOutboxEntry) Scope() sk.DataScope { return sk.TenantScope(e.Tenant) }

// ParseCellOutboxSortKey reads a pending outbox index sort key back. Only a
// rendering CellOutboxSortKey would have produced is accepted: the time must
// be a canonical key time and the tenant a canonical TenantId.
func ParseCellOutboxSortKey(value string) (CellOutboxEntry, error) {
	invalid := newError(CodeKeyInvalid, "not a pending outbox index sort key")
	parts := strings.Split(value, separator)
	if len(parts) != 4 || parts[1] != tenantSegment {
		return CellOutboxEntry{}, invalid
	}
	at, err := ParseKeyTime(parts[0])
	if err != nil {
		return CellOutboxEntry{}, err
	}
	tenant, err := sk.ParseTenantId(parts[2])
	if err != nil {
		return CellOutboxEntry{}, invalid
	}
	id, err := ParseId(parts[3])
	if err != nil {
		return CellOutboxEntry{}, err
	}
	entry := CellOutboxEntry{NextAttempt: at, Tenant: tenant, EventId: id}
	again, err := CellOutboxSortKey(at, entry.Scope(), id)
	if err != nil || again.value != value {
		return CellOutboxEntry{}, invalid
	}
	return entry, nil
}
