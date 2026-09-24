package keygrammar_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// id stands in for a context's typed identifier.
type id string

func (i id) String() string { return string(i) }
func (i id) IsZero() bool   { return i == "" }

var (
	article = keygrammar.MustSegment("ARTICLE")
	orch    = keygrammar.MustSegment("ORCH")
	auth    = keygrammar.MustSegment("AUTH")
	account = keygrammar.MustSegment("ACCOUNT")
	state   = keygrammar.MustSegment("STATE")
	source  = keygrammar.MustSegment("SOURCE")
	rev     = keygrammar.MustSegment("REV")
)

func TestNewSegment(t *testing.T) {
	for name, tc := range map[string]struct {
		raw string
		ok  bool
	}{
		"type constant":         {"ARTICLE", true},
		"digits and underscore": {"REV_2", true},
		"one letter":            {"V", true},
		"empty":                 {"", false},
		"lower case":            {"article", false},
		"leading digit":         {"2REV", false},
		"leading underscore":    {"_REV", false},
		"separator":             {"REV#1", false},
		"space":                 {"RE V", false},
		"too long":              {strings.Repeat("A", 33), false},
		"reserved tenant":       {"TENANT", false},
		"reserved platform":     {"PLATFORM", false},
		"reserved meta":         {"META", false},
	} {
		t.Run(name, func(t *testing.T) {
			s, err := keygrammar.NewSegment(tc.raw)
			if tc.ok {
				if err != nil || s.String() != tc.raw {
					t.Fatalf("NewSegment(%q) = %q, %v; want the segment", tc.raw, s, err)
				}
				return
			}
			if !errors.Is(err, keygrammar.ErrSegmentInvalid) {
				t.Fatalf("NewSegment(%q) error = %v; want %v", tc.raw, err, keygrammar.ErrSegmentInvalid)
			}
		})
	}
}

func TestMustSegmentPanicsOnAnInvalidConstant(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("MustSegment accepted an invalid constant")
		}
	}()
	keygrammar.MustSegment("not-a-segment")
}

func TestBuildersRenderTheRecordedForms(t *testing.T) {
	p := tenanttest.Paired(t)
	tA := tenanttest.TenantARaw
	for name, tc := range map[string]struct {
		build func() (string, error)
		want  string
	}{
		"base partition": {
			func() (string, error) { return keygrammar.TenantAggregate(p.A.Scope, article, id("art_1")) },
			"TENANT#" + tA + "#ARTICLE#art_1",
		},
		"namespaced partition": {
			func() (string, error) {
				return keygrammar.TenantNamespacedAggregate(p.A.Scope, auth, account, id("acc_1"))
			},
			"TENANT#" + tA + "#AUTH#ACCOUNT#acc_1",
		},
		"platform partition": {
			func() (string, error) { return keygrammar.PlatformAggregate(p.Platform.Scope, source, id("src_1")) },
			"PLATFORM#SOURCE#src_1",
		},
		"tenant index": {
			func() (string, error) {
				return keygrammar.TenantIndex(p.A.Scope, state, "PUBLISHED", "2026-09-24", "00")
			},
			"TENANT#" + tA + "#STATE#PUBLISHED#2026-09-24#00",
		},
		"platform index": {
			func() (string, error) { return keygrammar.PlatformIndex(p.Platform.Scope, orch, "TENANTS", "00") },
			"PLATFORM#ORCH#TENANTS#00",
		},
		"inventory": {
			func() (string, error) { return keygrammar.Inventory(p.A.Scope, "00") },
			"TENANT#" + tA + "#INVENTORY#00",
		},
		"child": {
			func() (string, error) { return keygrammar.Child(rev, 3) },
			"REV#00000000000000000003",
		},
		"outbox": {
			func() (string, error) { return keygrammar.Outbox(7, 0) },
			"OUTBOX#V#00000000000000000007#000",
		},
		"meta": {
			func() (string, error) { return keygrammar.Meta(), nil },
			"META",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := tc.build()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestBuildersRefuseInvalidParts(t *testing.T) {
	p := tenanttest.Paired(t)
	var zero keygrammar.Segment
	for name, tc := range map[string]struct {
		build func() (string, error)
		want  error
	}{
		"zero type":               {func() (string, error) { return keygrammar.TenantAggregate(p.A.Scope, zero, id("a")) }, keygrammar.ErrSegmentInvalid},
		"nil identifier":          {func() (string, error) { return keygrammar.TenantAggregate(p.A.Scope, article, nil) }, keygrammar.ErrValueInvalid},
		"zero identifier":         {func() (string, error) { return keygrammar.TenantAggregate(p.A.Scope, article, id("")) }, keygrammar.ErrValueInvalid},
		"separator in identifier": {func() (string, error) { return keygrammar.TenantAggregate(p.A.Scope, article, id("a#b")) }, keygrammar.ErrValueInvalid},
		"space in identifier":     {func() (string, error) { return keygrammar.TenantAggregate(p.A.Scope, article, id("a b")) }, keygrammar.ErrValueInvalid},
		"non-ASCII identifier":    {func() (string, error) { return keygrammar.TenantAggregate(p.A.Scope, article, id("aé")) }, keygrammar.ErrValueInvalid},
		"oversized identifier": {func() (string, error) {
			return keygrammar.TenantAggregate(p.A.Scope, article, id(strings.Repeat("a", 257)))
		}, keygrammar.ErrValueInvalid},
		"zero namespace": {func() (string, error) {
			return keygrammar.TenantNamespacedAggregate(p.A.Scope, zero, account, id("a"))
		}, keygrammar.ErrSegmentInvalid},
		"namespaced zero type": {func() (string, error) {
			return keygrammar.TenantNamespacedAggregate(p.A.Scope, auth, zero, id("a"))
		}, keygrammar.ErrSegmentInvalid},
		"namespaced bad identifier": {func() (string, error) {
			return keygrammar.TenantNamespacedAggregate(p.A.Scope, auth, account, id("a#b"))
		}, keygrammar.ErrValueInvalid},
		"platform zero type":      {func() (string, error) { return keygrammar.PlatformAggregate(p.Platform.Scope, zero, id("a")) }, keygrammar.ErrSegmentInvalid},
		"platform bad identifier": {func() (string, error) { return keygrammar.PlatformAggregate(p.Platform.Scope, source, id("")) }, keygrammar.ErrValueInvalid},
		"index without values":    {func() (string, error) { return keygrammar.TenantIndex(p.A.Scope, state) }, keygrammar.ErrValueInvalid},
		"index zero kind":         {func() (string, error) { return keygrammar.TenantIndex(p.A.Scope, zero, "x") }, keygrammar.ErrSegmentInvalid},
		"index separator value":   {func() (string, error) { return keygrammar.TenantIndex(p.A.Scope, state, "a#b") }, keygrammar.ErrValueInvalid},
		"index empty value":       {func() (string, error) { return keygrammar.TenantIndex(p.A.Scope, state, "ok", "") }, keygrammar.ErrValueInvalid},
		"inventory bad bucket":    {func() (string, error) { return keygrammar.Inventory(p.A.Scope, "0") }, keygrammar.ErrBucketInvalid},
		"inventory letter bucket": {func() (string, error) { return keygrammar.Inventory(p.A.Scope, "0a") }, keygrammar.ErrBucketInvalid},
		"child zero ordinal":      {func() (string, error) { return keygrammar.Child(rev, 0) }, keygrammar.ErrOrdinalInvalid},
		"child zero kind":         {func() (string, error) { return keygrammar.Child(zero, 1) }, keygrammar.ErrSegmentInvalid},
		"child as outbox":         {func() (string, error) { return keygrammar.Child(keygrammar.MustSegment("OUTBOX"), 1) }, keygrammar.ErrSegmentInvalid},
		"outbox zero version":     {func() (string, error) { return keygrammar.Outbox(0, 0) }, keygrammar.ErrOrdinalInvalid},
		"outbox negative ordinal": {func() (string, error) { return keygrammar.Outbox(1, -1) }, keygrammar.ErrOrdinalInvalid},
		"outbox ordinal too high": {func() (string, error) { return keygrammar.Outbox(1, 1000) }, keygrammar.ErrOrdinalInvalid},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := tc.build()
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %q, %v; want %v", got, err, tc.want)
			}
			if got != "" {
				t.Fatalf("a refused key still rendered %q", got)
			}
		})
	}
}

func TestSortKeysOrderAsNumbers(t *testing.T) {
	c9, _ := keygrammar.Child(rev, 9)
	c10, _ := keygrammar.Child(rev, 10)
	if !(c9 < c10) {
		t.Fatalf("child 9 %q does not sort before child 10 %q", c9, c10)
	}
	o9, _ := keygrammar.Outbox(9, 1)
	o10, _ := keygrammar.Outbox(10, 0)
	if !(o9 < o10) {
		t.Fatalf("outbox version 9 %q does not sort before version 10 %q", o9, o10)
	}
	o10a, _ := keygrammar.Outbox(10, 1)
	if !(o10 < o10a) {
		t.Fatalf("outbox ordinal 0 %q does not sort before ordinal 1 %q", o10, o10a)
	}
}

// TestTenantIsolationKeygrammar proves isolation by scope alone: the paired
// tenants share an aggregate identifier on purpose, so only the scope can
// separate their keys, and no builder renders one scope's form for another.
func TestTenantIsolationKeygrammar(t *testing.T) {
	p := tenanttest.Paired(t)
	shared := id(tenanttest.SharedAggregateId)

	t.Run("identical identifiers in two tenants render different keys", func(t *testing.T) {
		builders := map[string]func(sk.DataScope) (string, error){
			"base": func(s sk.DataScope) (string, error) { return keygrammar.TenantAggregate(s, article, shared) },
			"namespaced": func(s sk.DataScope) (string, error) {
				return keygrammar.TenantNamespacedAggregate(s, orch, account, shared)
			},
			"index":     func(s sk.DataScope) (string, error) { return keygrammar.TenantIndex(s, state, shared.String()) },
			"inventory": func(s sk.DataScope) (string, error) { return keygrammar.Inventory(s, "00") },
		}
		for name, build := range builders {
			a, errA := build(p.A.Scope)
			b, errB := build(p.B.Scope)
			if errA != nil || errB != nil {
				t.Fatalf("%s: %v, %v", name, errA, errB)
			}
			if a == b {
				t.Fatalf("%s: Tenant A and Tenant B rendered the same key %q", name, a)
			}
			if !strings.HasPrefix(a, "TENANT#"+tenanttest.TenantARaw+"#") || !strings.HasPrefix(b, "TENANT#"+tenanttest.TenantBRaw+"#") {
				t.Fatalf("%s: a key does not lead with its own tenant: %q, %q", name, a, b)
			}
		}
	})

	t.Run("tenant forms refuse the platform scope and an unset scope", func(t *testing.T) {
		for name, scope := range map[string]struct {
			s    sk.DataScope
			want error
		}{
			"platform": {p.Platform.Scope, sk.ErrScopeMismatch},
			"unset":    {sk.DataScope{}, sk.ErrScopeMissing},
		} {
			for form, build := range map[string]func() (string, error){
				"base":       func() (string, error) { return keygrammar.TenantAggregate(scope.s, article, shared) },
				"namespaced": func() (string, error) { return keygrammar.TenantNamespacedAggregate(scope.s, auth, account, shared) },
				"index":      func() (string, error) { return keygrammar.TenantIndex(scope.s, state, "x") },
				"inventory":  func() (string, error) { return keygrammar.Inventory(scope.s, "00") },
			} {
				got, err := build()
				if !errors.Is(err, scope.want) || got != "" {
					t.Errorf("%s scope, %s form: got %q, %v; want %v", name, form, got, err, scope.want)
				}
			}
		}
	})

	t.Run("platform forms refuse a tenant scope and an unset scope", func(t *testing.T) {
		for name, scope := range map[string]struct {
			s    sk.DataScope
			want error
		}{
			"tenant A": {p.A.Scope, sk.ErrScopeMismatch},
			"tenant B": {p.B.Scope, sk.ErrScopeMismatch},
			"unset":    {sk.DataScope{}, sk.ErrScopeMissing},
		} {
			for form, build := range map[string]func() (string, error){
				"partition": func() (string, error) { return keygrammar.PlatformAggregate(scope.s, source, shared) },
				"index":     func() (string, error) { return keygrammar.PlatformIndex(scope.s, orch, "TENANTS", "00") },
			} {
				got, err := build()
				if !errors.Is(err, scope.want) || got != "" {
					t.Errorf("%s scope, %s form: got %q, %v; want %v", name, form, got, err, scope.want)
				}
			}
		}
	})

	t.Run("the ORCH and AUTH namespaces never render the same key", func(t *testing.T) {
		o, _ := keygrammar.TenantNamespacedAggregate(p.A.Scope, orch, account, shared)
		a, _ := keygrammar.TenantNamespacedAggregate(p.A.Scope, auth, account, shared)
		prefixAuth := "TENANT#" + tenanttest.TenantARaw + "#AUTH#"
		if o == a || strings.HasPrefix(o, prefixAuth) || !strings.HasPrefix(a, prefixAuth) {
			t.Fatalf("an ORCH key %q reaches the AUTH namespace %q", o, a)
		}
	})
}
