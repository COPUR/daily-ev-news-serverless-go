package keygrammar_test

import (
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// FuzzTenantKeyRoundTrip holds the property the whole grammar rests on: a key
// splits on '#' into exactly the parts it was built from. That is what makes
// the builders injective — two different inputs cannot render one key — and
// what makes a Tenant A key unreachable from Tenant B's scope.
func FuzzTenantKeyRoundTrip(f *testing.F) {
	f.Add(true, "ARTICLE", "art_2m9q4x7k3b8vn5htgpr61z", "PUBLISHED")
	f.Add(false, "REV_2", "a", "2026-09-24")
	f.Add(true, "A", "x#y", "z")
	f.Add(false, "article", "id", "")
	f.Add(true, "TENANT", "TENANT#tnt_x", "PLATFORM")
	f.Fuzz(func(t *testing.T, tenantA bool, typ, ident, value string) {
		p := tenanttest.Paired(t)
		scope, raw := p.B.Scope, tenanttest.TenantBRaw
		if tenantA {
			scope, raw = p.A.Scope, tenanttest.TenantARaw
		}
		seg, err := keygrammar.NewSegment(typ)
		if err != nil {
			return
		}

		key, err := keygrammar.TenantAggregate(scope, seg, id(ident))
		if err == nil {
			want := []string{"TENANT", raw, typ, ident}
			if got := strings.Split(key, "#"); !equal(got, want) {
				t.Fatalf("TenantAggregate %q splits to %q, want %q", key, got, want)
			}
		} else if ident != "" && !strings.ContainsAny(ident, "# ") && len(ident) <= 256 && printable(ident) {
			t.Fatalf("TenantAggregate refused a valid identifier: %v", err)
		}

		idx, err := keygrammar.TenantIndex(scope, seg, ident, value)
		if err == nil {
			want := []string{"TENANT", raw, typ, ident, value}
			if got := strings.Split(idx, "#"); !equal(got, want) {
				t.Fatalf("TenantIndex %q splits to %q, want %q", idx, got, want)
			}
		}

		// The other tenant's scope can never produce this tenant's key.
		other := p.A.Scope
		if tenantA {
			other = p.B.Scope
		}
		if key != "" {
			if theirs, err := keygrammar.TenantAggregate(other, seg, id(ident)); err == nil && theirs == key {
				t.Fatalf("both tenants rendered %q", key)
			}
		}
		if got, err := keygrammar.TenantAggregate(sk.PlatformScope(), seg, id(ident)); err == nil {
			t.Fatalf("the platform scope rendered a tenant key %q", got)
		}
	})
}

// FuzzKeyTimeSortsAsTime holds clause 11.4: byte order of rendered key times is
// time order, for every representable instant in years 0001..9999.
func FuzzKeyTimeSortsAsTime(f *testing.F) {
	whole := time.Date(2026, 9, 24, 12, 0, 0, 0, time.UTC).UnixNano()
	f.Add(whole, whole+500_000_000)
	f.Add(whole, whole+1)
	f.Add(int64(0), int64(1))
	f.Add(int64(-1), int64(0))
	f.Fuzz(func(t *testing.T, a, b int64) {
		ta, tb := time.Unix(0, a).UTC(), time.Unix(0, b).UTC()
		ka, errA := keygrammar.KeyTime(ta)
		kb, errB := keygrammar.KeyTime(tb)
		if errA != nil || errB != nil {
			return
		}
		switch {
		case ta.Before(tb) && !(ka < kb):
			t.Fatalf("%v before %v but %q >= %q", ta, tb, ka, kb)
		case ta.Equal(tb) && ka != kb:
			t.Fatalf("equal instants rendered %q and %q", ka, kb)
		case ta.After(tb) && !(ka > kb):
			t.Fatalf("%v after %v but %q <= %q", ta, tb, ka, kb)
		}
	})
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func printable(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] <= ' ' || s[i] > '~' {
			return false
		}
	}
	return true
}
