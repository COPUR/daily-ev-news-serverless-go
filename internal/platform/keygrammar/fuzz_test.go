package keygrammar_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	kg "github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The partition forms the injectivity fuzz ranges over. Each form, scope,
// token and identifier is part of the input; two different inputs must never
// render one key, whichever forms they went through.
const (
	formAggregate uint8 = iota
	formPlatform
	formTenantOrch
	formTenantAuth
	formPlatformOrch
	formTenantInbox
	formPlatformInbox
	formIdempotency
	formCount
)

// hashCount is the number of '#' each accepted form renders: a fixed segment
// count per form is half of the injectivity argument, the other half being
// that no segment contains a '#'.
var hashCount = map[uint8]int{
	formAggregate: 3, formPlatform: 2, formTenantOrch: 4, formTenantAuth: 4,
	formPlatformOrch: 3, formTenantInbox: 5, formPlatformInbox: 4, formIdempotency: 4,
}

// fuzzScope maps a selector and entropy onto the unset scope, the platform,
// the fixture Tenant A, or a tenant generated from the entropy.
func fuzzScope(t *testing.T, selector uint8, entropy []byte) (sk.DataScope, string) {
	switch selector % 4 {
	case 0:
		return sk.DataScope{}, "unset"
	case 1:
		return sk.PlatformScope(), "platform"
	case 2:
		return sk.TenantScope(tenanttest.TenantA()), tenanttest.TenantARaw
	default:
		padded := make([]byte, 10)
		copy(padded, entropy)
		id, err := sk.GenerateTenantId(sk.NewFixedClock(time.Date(2026, 9, 24, 0, 0, 0, 0, time.UTC)), bytes.NewReader(padded))
		if err != nil {
			t.Fatalf("generating a tenant: %v", err)
		}
		return sk.TenantScope(id), id.String()
	}
}

func render(scope sk.DataScope, form uint8, token, id string) (string, error) {
	ident := stringer(id)
	switch form % formCount {
	case formAggregate:
		k, err := kg.TenantPartition(scope, kg.AggregateType(token), ident)
		return k.String(), err
	case formPlatform:
		k, err := kg.PlatformPartition(scope, kg.AggregateType(token), ident)
		return k.String(), err
	case formTenantOrch:
		k, err := kg.TenantOrchPartition(scope, kg.AggregateType(token), ident)
		return k.String(), err
	case formTenantAuth:
		k, err := kg.TenantAuthPartition(scope, kg.AggregateType(token), ident)
		return k.String(), err
	case formPlatformOrch:
		k, err := kg.PlatformOrchPartition(scope, kg.AggregateType(token), ident)
		return k.String(), err
	case formTenantInbox:
		k, err := kg.TenantInboxPartition(scope, kg.Consumer(token), kg.InboxFact, ident)
		return k.String(), err
	case formPlatformInbox:
		k, err := kg.PlatformInboxPartition(scope, kg.Consumer(token), kg.InboxFact, ident)
		return k.String(), err
	default:
		k, err := kg.TenantIdempotencyPartition(scope, kg.Operation(token), ident)
		return k.String(), err
	}
}

func FuzzDistinctInputsRenderDistinctKeys(f *testing.F) {
	shared := tenanttest.SharedAggregateId
	seeds := []struct {
		f1, s1 uint8
		e1     []byte
		t1, i1 string
		f2, s2 uint8
		e2     []byte
		t2, i2 string
	}{
		{formAggregate, 2, nil, "ARTICLE", shared, formAggregate, 3, []byte{1}, "ARTICLE", shared},
		{formAggregate, 2, nil, "ARTICLE", shared, formPlatform, 1, nil, "ARTICLE", shared},
		{formTenantOrch, 2, nil, "ACCOUNT", "a", formTenantAuth, 2, nil, "ACCOUNT", "a"},
		{formAggregate, 2, nil, "ORCH", "ACCOUNT#a", formTenantOrch, 2, nil, "ACCOUNT", "a"},
		{formAggregate, 2, nil, "A", "B#C", formAggregate, 2, nil, "A#B", "C"},
		{formPlatform, 1, nil, "ORCH", "X", formPlatformOrch, 1, nil, "X", "Y"},
		{formTenantInbox, 2, nil, "C", "m", formIdempotency, 2, nil, "C", "m"},
		{formPlatformInbox, 1, nil, "C", "m", formPlatformOrch, 1, nil, "INBOX", "C"},
		{formAggregate, 0, nil, "ARTICLE", shared, formAggregate, 2, nil, "ARTICLE", shared},
		{formAggregate, 2, nil, "article", "x y", formAggregate, 2, nil, "ARTICLE", "x"},
	}
	for _, s := range seeds {
		f.Add(s.f1, s.s1, s.e1, s.t1, s.i1, s.f2, s.s2, s.e2, s.t2, s.i2)
	}
	f.Fuzz(func(t *testing.T, f1, s1 uint8, e1 []byte, t1, i1 string, f2, s2 uint8, e2 []byte, t2, i2 string) {
		scope1, who1 := fuzzScope(t, s1, e1)
		scope2, who2 := fuzzScope(t, s2, e2)
		k1, err1 := render(scope1, f1, t1, i1)
		k2, err2 := render(scope2, f2, t2, i2)
		for _, c := range []struct {
			key  string
			err  error
			form uint8
			who  string
			id   string
		}{{k1, err1, f1 % formCount, who1, i1}, {k2, err2, f2 % formCount, who2, i2}} {
			if c.err != nil {
				if c.key != "" {
					t.Fatalf("a refused input still rendered %q", c.key)
				}
				continue
			}
			if got := strings.Count(c.key, "#"); got != hashCount[c.form] {
				t.Fatalf("form %d rendered %d separators in %q, want %d", c.form, got, c.key, hashCount[c.form])
			}
			if !strings.HasSuffix(c.key, "#"+c.id) {
				t.Fatalf("key %q does not end with its identifier", c.key)
			}
			switch c.who {
			case "platform":
				if !strings.HasPrefix(c.key, "PLATFORM#") {
					t.Fatalf("a platform key %q does not lead with PLATFORM#", c.key)
				}
			case "unset":
				t.Fatalf("an unset scope rendered %q", c.key)
			default:
				if !strings.HasPrefix(c.key, "TENANT#"+c.who+"#") {
					t.Fatalf("a tenant key %q does not lead with its own tenant", c.key)
				}
			}
		}
		if err1 != nil || err2 != nil {
			return
		}
		same := f1%formCount == f2%formCount && who1 == who2 && t1 == t2 && i1 == i2
		if same != (k1 == k2) {
			t.Fatalf("injectivity broken:\n  (%d,%s,%q,%q) -> %q\n  (%d,%s,%q,%q) -> %q",
				f1%formCount, who1, t1, i1, k1, f2%formCount, who2, t2, i2, k2)
		}
	})
}

// The instants a key time can render: years 0000..9999 in UTC.
const (
	minKeySecond int64 = -62167219200 // 0000-01-01T00:00:00Z
	maxKeySecond int64 = 253402300799 // 9999-12-31T23:59:59Z
)

func fuzzInstant(sec, nsec int64, offset int32) time.Time {
	span := maxKeySecond - minKeySecond + 1
	s := minKeySecond + ((sec%span)+span)%span
	n := ((nsec % 1e9) + 1e9) % 1e9
	zone := time.FixedZone("fuzz", int(offset%(14*3600)))
	return time.Unix(s, n).In(zone)
}

func FuzzKeyTimeSortsAsTime(f *testing.F) {
	base := time.Date(2026, 9, 24, 10, 0, 0, 0, time.UTC)
	f.Add(base.Unix(), int64(0), base.Unix(), int64(500_000_000), int32(0))
	f.Add(base.Unix(), int64(999_999_999), base.Unix()+1, int64(0), int32(3600))
	f.Add(minKeySecond, int64(1), maxKeySecond, int64(999_999_999), int32(-18000))
	f.Add(int64(0), int64(0), int64(-1), int64(999_999_999), int32(0))
	f.Fuzz(func(t *testing.T, s1, n1, s2, n2 int64, offset int32) {
		a := fuzzInstant(s1, n1, offset)
		b := fuzzInstant(s2, n2, -offset)
		ka, errA := kg.KeyTime(a)
		kb, errB := kg.KeyTime(b)
		if a.IsZero() || b.IsZero() {
			return // the zero instant is refused by design
		}
		if errA != nil || errB != nil {
			t.Fatalf("an in-range instant was refused: %v, %v", errA, errB)
		}
		if len(ka) != kg.KeyTimeBytes || len(kb) != kg.KeyTimeBytes {
			t.Fatalf("width changed: %q, %q", ka, kb)
		}
		if got, want := strings.Compare(ka, kb), a.Compare(b); got != want {
			t.Fatalf("byte order %d != time order %d for %q and %q", got, want, ka, kb)
		}
		back, err := kg.ParseKeyTime(ka)
		if err != nil || !back.Equal(a) {
			t.Fatalf("round trip of %q: %v, %v", ka, back, err)
		}
		if day, err := kg.DayBucket(a); err != nil || day != ka[:10] {
			t.Fatalf("day bucket %q disagrees with key time %q: %v", day, ka, err)
		}
	})
}
