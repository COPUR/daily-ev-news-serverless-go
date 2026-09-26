package keygrammar_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	kg "github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func mustCell(t *testing.T, value string) kg.CellId {
	t.Helper()
	cell, err := kg.ParseCellId(value)
	if err != nil {
		t.Fatalf("ParseCellId(%q): %v", value, err)
	}
	return cell
}

func dayBucket(t *testing.T, at time.Time) kg.TimeBucket {
	t.Helper()
	b, err := kg.TimeBucketSchemeV1.BucketOf(at)
	if err != nil {
		t.Fatalf("BucketOf: %v", err)
	}
	return b
}

// ADR-0003 clauses 3 and 11.5: the pending outbox index is one cell-wide
// routing partition per day and shard, and every entry names its own tenant.
// Tenant A and Tenant B share the event id and the instant on purpose, so the
// only thing that separates their entries is the tenant each carries.
func TestTenantIsolationPendingOutboxEntriesCarryTheirOwnTenant(t *testing.T) {
	p := tenanttest.Paired(t)
	id := sharedId(t)
	at := time.Date(2026, 9, 24, 10, 0, 0, 0, time.UTC)
	cell := mustCell(t, tenanttest.CellPrimary)

	pk, err := kg.CellOutboxPartition(cell, dayBucket(t, at), bucket0(t))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(pk.String(), "CELL#") || strings.Contains(pk.String(), "TENANT#") || strings.Contains(pk.String(), "PLATFORM#") {
		t.Fatalf("a cell index partition names a scope: %q", pk)
	}
	if pk.Cell() != cell || pk.IsZero() || !(kg.CellIndexKey{}).IsZero() {
		t.Fatal("a cell index key does not remember its cell")
	}

	skA, err := kg.CellOutboxSortKey(at, p.A.Scope, id)
	if err != nil {
		t.Fatal(err)
	}
	skB, err := kg.CellOutboxSortKey(at, p.B.Scope, id)
	if err != nil {
		t.Fatal(err)
	}
	if skA.String() == skB.String() {
		t.Fatal("Tenant A's and Tenant B's pending entries rendered one sort key")
	}
	for _, c := range []struct {
		key  kg.SortKey
		want tenanttest.Fixture
	}{{skA, p.A}, {skB, p.B}} {
		entry, err := kg.ParseCellOutboxSortKey(c.key.String())
		if err != nil {
			t.Fatalf("ParseCellOutboxSortKey(%q): %v", c.key, err)
		}
		if !entry.Tenant.Equal(c.want.Tenant) || !entry.Scope().Equal(c.want.Scope) {
			t.Errorf("entry %q reads back tenant %s, want %s", c.key, entry.Tenant, c.want.Tenant)
		}
		if !entry.NextAttempt.Equal(at) || entry.EventId.String() != id.String() {
			t.Errorf("entry %q reads back %v, %q", c.key, entry.NextAttempt, entry.EventId)
		}
	}

	// The platform scope has no pending tenant outbox entry, and an unset scope
	// has none at all: a cell index is routing, never PlatformScope.
	_, err = kg.CellOutboxSortKey(at, p.Platform.Scope, id)
	wantCode(t, err, kg.ErrScopeWrong)
	_, err = kg.CellOutboxSortKey(at, sk.DataScope{}, id)
	wantCode(t, err, kg.ErrScopeMissing)
	if !errors.Is(err, sk.ErrScopeMissing) {
		t.Fatalf("an unset scope must also match the kernel's ErrScopeMissing: %v", err)
	}
}

func TestPendingOutboxKeysRefuseWhatIsMissing(t *testing.T) {
	p := tenanttest.Paired(t)
	at := time.Date(2026, 9, 24, 10, 0, 0, 0, time.UTC)
	cell := mustCell(t, tenanttest.CellPrimary)

	_, err := kg.CellOutboxPartition(kg.CellId{}, dayBucket(t, at), bucket0(t))
	wantCode(t, err, kg.ErrIdentifierInvalid)
	_, err = kg.CellOutboxPartition(cell, kg.TimeBucket{}, bucket0(t))
	wantCode(t, err, kg.ErrBucketInvalid)
	_, err = kg.CellOutboxPartition(cell, dayBucket(t, at), kg.FixedBucket{})
	wantCode(t, err, kg.ErrBucketInvalid)

	_, err = kg.CellOutboxSortKey(time.Time{}, p.A.Scope, sharedId(t))
	wantCode(t, err, kg.ErrTimeInvalid)
	_, err = kg.CellOutboxSortKey(at, p.A.Scope, stringer("evt#1"))
	wantCode(t, err, kg.ErrIdentifierInvalid)
	_, err = kg.CellOutboxSortKey(at, p.A.Scope, nil)
	wantCode(t, err, kg.ErrIdentifierInvalid)

	good, err := kg.CellOutboxSortKey(at, p.A.Scope, sharedId(t))
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{
		"empty":            "",
		"three segments":   strings.Join(strings.Split(good.String(), "#")[:3], "#"),
		"not a tenant tag": strings.Replace(good.String(), "#TENANT#", "#PLATFORM#", 1),
		"lower-case tenant": strings.Replace(good.String(), tenanttest.TenantARaw,
			strings.ToLower(tenanttest.TenantARaw), 1),
		"RFC 3339 time":  "2026-09-24T10:00:00Z" + good.String()[kg.KeyTimeBytes:],
		"extra segment":  good.String() + "#x",
		"empty event id": good.String()[:strings.LastIndex(good.String(), "#")+1],
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := kg.ParseCellOutboxSortKey(value); err == nil {
				t.Fatalf("a non-canonical sort key was accepted: %q", value)
			}
		})
	}
}

func TestCellIdsAreBoundedIdentifiers(t *testing.T) {
	for _, ok := range []string{tenanttest.CellPrimary, "eu-west-1a", "cell-local", strings.Repeat("c", kg.MaxCellIdBytes)} {
		cell, err := kg.ParseCellId(ok)
		if err != nil || cell.String() != ok || cell.IsZero() {
			t.Errorf("ParseCellId(%q) = %v, %v", ok, cell, err)
		}
	}
	for name, bad := range map[string]string{
		"empty":     "",
		"separator": "cell#01",
		"space":     "cell 01",
		"control":   "cell\x0001",
		"too long":  strings.Repeat("c", kg.MaxCellIdBytes+1),
		"not UTF-8": "cell\xff",
	} {
		t.Run(name, func(t *testing.T) {
			cell, err := kg.ParseCellId(bad)
			wantCode(t, err, kg.ErrIdentifierInvalid)
			if !cell.IsZero() {
				t.Fatal("a refused cell id is not the zero value")
			}
		})
	}
}

// The pending outbox index's time bucket is one UTC day (DKP-10, ADR-0003
// clause 11.5), carried as a schema-versioned constant so a different width is
// a new scheme and never a new key shape.
func TestTimeBucketsAreOneUTCDayUnderTheFirstScheme(t *testing.T) {
	if kg.TimeBucketSchemeV1.Width() != 24*time.Hour || kg.TimeBucketWidthV1 != 24*time.Hour {
		t.Fatalf("the first time-bucket scheme is %v wide, want one day", kg.TimeBucketSchemeV1.Width())
	}
	late := time.Date(2026, 9, 24, 23, 30, 0, 0, time.FixedZone("UTC-5", -5*3600))
	b := dayBucket(t, late)
	if b.String() != "2026-09-25" || b.Scheme() != kg.TimeBucketSchemeV1 || b.IsZero() {
		t.Fatalf("23:30 at UTC-05:00 falls in %q, want the next UTC day", b)
	}
	if !b.Start().Equal(time.Date(2026, 9, 25, 0, 0, 0, 0, time.UTC)) || !b.End().Equal(time.Date(2026, 9, 26, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("bucket spans %v..%v", b.Start(), b.End())
	}
	if !b.Contains(late) || !b.Contains(b.Start()) || b.Contains(b.End()) || b.Contains(time.Time{}) {
		t.Fatal("Contains disagrees with the bucket's span")
	}
	next, err := b.Next()
	if err != nil || next.String() != "2026-09-26" {
		t.Fatalf("Next = %q, %v", next, err)
	}
	if day, err := kg.DayBucket(late); err != nil || day != b.String() {
		t.Fatalf("the V1 time bucket %q disagrees with DayBucket %q", b, day)
	}

	var zero kg.TimeBucket
	if !zero.IsZero() || zero.String() != "" || !zero.End().IsZero() {
		t.Fatal("the zero time bucket renders")
	}
	_, err = zero.Next()
	wantCode(t, err, kg.ErrBucketInvalid)
	unknown := kg.TimeBucketScheme(0)
	if unknown.Width() != 0 {
		t.Fatal("an unknown time-bucket scheme has a width")
	}
	_, err = unknown.BucketOf(late)
	wantCode(t, err, kg.ErrBucketInvalid)
	_, err = kg.TimeBucketSchemeV1.BucketOf(time.Time{})
	wantCode(t, err, kg.ErrTimeInvalid)
	last := dayBucket(t, time.Date(9999, 12, 31, 12, 0, 0, 0, time.UTC))
	_, err = last.Next()
	wantCode(t, err, kg.ErrTimeInvalid)
}

// Within one tenant and one event, a later next attempt sorts later, so one
// partition of the pending index is a due-order queue.
func TestPendingOutboxSortKeysSortByNextAttempt(t *testing.T) {
	p := tenanttest.Paired(t)
	id := sharedId(t)
	whole := time.Date(2026, 9, 24, 10, 0, 0, 0, time.UTC)
	prev := ""
	for _, at := range []time.Time{whole, whole.Add(500 * time.Millisecond), whole.Add(time.Second), whole.Add(time.Hour)} {
		k, err := kg.CellOutboxSortKey(at, p.A.Scope, id)
		if err != nil {
			t.Fatal(err)
		}
		if k.String() <= prev {
			t.Fatalf("%q does not sort after %q", k, prev)
		}
		prev = k.String()
	}
}
