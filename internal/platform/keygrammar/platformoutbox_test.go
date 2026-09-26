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

// ADR-0003 clause 11.5 as amended for DKP-13: a platform-scope outbox row
// pends in PLATFORM#OUTBOX#<day>#<shard>, never in a cell index, and the
// platform index takes no tenant. Tenant A, Tenant B and the platform share
// the event id and the instant, so only scope decides which form renders.
func TestTenantIsolationThePlatformPendingOutboxRefusesEveryTenant(t *testing.T) {
	p := tenanttest.Paired(t)
	id := sharedId(t)
	at := time.Date(2026, 9, 24, 10, 0, 0, 0, time.UTC)

	pk, err := kg.PlatformOutboxPartition(p.Platform.Scope, dayBucket(t, at), bucket0(t))
	if err != nil {
		t.Fatal(err)
	}
	if pk.String() != "PLATFORM#OUTBOX#2026-09-24#000" || !pk.Scope().IsPlatform() || pk.IsZero() {
		t.Fatalf("platform pending partition = %q (%v)", pk, pk.Scope())
	}
	sortKey, err := kg.PlatformOutboxSortKey(at, p.Platform.Scope, id)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := kg.ParsePlatformOutboxSortKey(sortKey.String())
	if err != nil {
		t.Fatalf("ParsePlatformOutboxSortKey(%q): %v", sortKey, err)
	}
	if !entry.NextAttempt.Equal(at) || entry.EventId.String() != id.String() || !entry.Scope().IsPlatform() {
		t.Fatalf("%q read back as %+v", sortKey, entry)
	}

	// Tenant A and Tenant B have no platform pending entry, and an unset scope
	// has none at all.
	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		_, err := kg.PlatformOutboxPartition(who.Scope, dayBucket(t, at), bucket0(t))
		wantCode(t, err, kg.ErrScopeWrong)
		_, err = kg.PlatformOutboxSortKey(at, who.Scope, id)
		wantCode(t, err, kg.ErrScopeWrong)
	}
	_, err = kg.PlatformOutboxPartition(sk.DataScope{}, dayBucket(t, at), bucket0(t))
	wantCode(t, err, kg.ErrScopeMissing)
	_, err = kg.PlatformOutboxSortKey(at, sk.DataScope{}, id)
	wantCode(t, err, kg.ErrScopeMissing)
	if !errors.Is(err, sk.ErrScopeMissing) {
		t.Fatalf("an unset scope must also match the kernel's ErrScopeMissing: %v", err)
	}

	// The two indexes cannot read each other's entries: a tenant entry does
	// not parse as a platform one, nor a platform entry as a tenant one.
	tenantKey, err := kg.CellOutboxSortKey(at, p.A.Scope, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := kg.ParsePlatformOutboxSortKey(tenantKey.String()); err == nil {
		t.Fatalf("a tenant pending entry parsed as a platform one: %q", tenantKey)
	}
	if _, err := kg.ParseCellOutboxSortKey(sortKey.String()); err == nil {
		t.Fatalf("a platform pending entry parsed as a tenant one: %q", sortKey)
	}
}

func TestPlatformPendingOutboxKeysRefuseWhatIsMissing(t *testing.T) {
	p := tenanttest.Paired(t)
	at := time.Date(2026, 9, 24, 10, 0, 0, 0, time.UTC)

	_, err := kg.PlatformOutboxPartition(p.Platform.Scope, kg.TimeBucket{}, bucket0(t))
	wantCode(t, err, kg.ErrBucketInvalid)
	_, err = kg.PlatformOutboxPartition(p.Platform.Scope, dayBucket(t, at), kg.FixedBucket{})
	wantCode(t, err, kg.ErrBucketInvalid)

	_, err = kg.PlatformOutboxSortKey(time.Time{}, p.Platform.Scope, sharedId(t))
	wantCode(t, err, kg.ErrTimeInvalid)
	_, err = kg.PlatformOutboxSortKey(at, p.Platform.Scope, stringer("evt#1"))
	wantCode(t, err, kg.ErrIdentifierInvalid)
	_, err = kg.PlatformOutboxSortKey(at, p.Platform.Scope, nil)
	wantCode(t, err, kg.ErrIdentifierInvalid)
	_, err = kg.PlatformOutboxSortKey(at, p.Platform.Scope, p.Platform.Scope)
	wantCode(t, err, kg.ErrIdentifierInvalid)

	good, err := kg.PlatformOutboxSortKey(at, p.Platform.Scope, sharedId(t))
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{
		"empty":            "",
		"time only":        good.String()[:kg.KeyTimeBytes],
		"empty event id":   good.String()[:kg.KeyTimeBytes+1],
		"RFC 3339 time":    "2026-09-24T10:00:00Z" + good.String()[kg.KeyTimeBytes:],
		"extra segment":    good.String() + "#x",
		"platform segment": good.String()[:kg.KeyTimeBytes] + "#PLATFORM" + good.String()[kg.KeyTimeBytes:],
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := kg.ParsePlatformOutboxSortKey(value); err == nil {
				t.Fatalf("a non-canonical sort key was accepted: %q", value)
			}
		})
	}
}

// Within the platform queue a later next attempt sorts later, so one
// partition is a due-order queue, as the cell index is.
func TestPlatformPendingOutboxSortKeysSortByNextAttempt(t *testing.T) {
	p := tenanttest.Paired(t)
	id := sharedId(t)
	whole := time.Date(2026, 9, 24, 10, 0, 0, 0, time.UTC)
	prev := ""
	for _, at := range []time.Time{whole, whole.Add(500 * time.Millisecond), whole.Add(time.Second), whole.Add(time.Hour)} {
		k, err := kg.PlatformOutboxSortKey(at, p.Platform.Scope, id)
		if err != nil {
			t.Fatal(err)
		}
		if k.String() <= prev {
			t.Fatalf("%q does not sort after %q", k, prev)
		}
		if strings.Contains(k.String(), "TENANT") {
			t.Fatalf("a platform pending entry names a tenant: %q", k)
		}
		prev = k.String()
	}
}
