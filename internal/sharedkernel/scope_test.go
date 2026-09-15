package sharedkernel_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

const (
	tenantARaw = "tnt_01JBQZ3F7K29QD8M4XZ6B1VN5H"
	tenantBRaw = "tnt_01JBQZ9W2MD6K4Z8QX3B7V1N5H"
)

func TestParseTenantIdAcceptsTheGrammar(t *testing.T) {
	for _, raw := range []string{tenantARaw, tenantBRaw} {
		got, err := sk.ParseTenantId(raw)
		if err != nil {
			t.Fatalf("ParseTenantId(%q) = %v, want no error", raw, err)
		}
		if got.String() != raw {
			t.Errorf("round trip = %q, want %q", got.String(), raw)
		}
		if got.IsZero() {
			t.Error("parsed id reports IsZero")
		}
	}
}

// P-06: no null, default, "global", "public" or fabricated platform tenant.
func TestParseTenantIdRejectsSentinelsAndMalformedInput(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"empty", ""},
		{"whitespace", "   "},
		{"global sentinel", "global"},
		{"public sentinel", "public"},
		{"platform sentinel", "platform"},
		{"default sentinel", "default"},
		{"prefixed global", "tnt_global"},
		{"prefixed platform", "tnt_platform"},
		{"partition literal", "TENANT#platform"},
		{"no prefix", "01JBQZ3F7K29QD8M4XZ6B1VN5H"},
		{"wrong prefix", "ten_01JBQZ3F7K29QD8M4XZ6B1VN5H"},
		{"too short", "tnt_01JBQZ3F7K29QD8M4XZ6B1VN5"},
		{"too long", "tnt_01JBQZ3F7K29QD8M4XZ6B1VN5HX"},
		{"lowercase", "tnt_01jbqz3f7k29qd8m4xz6b1vn5h"},
		{"ambiguous glyph I", "tnt_01JBQZ3F7K29QD8M4XZ6B1VN5I"},
		{"ambiguous glyph L", "tnt_01JBQZ3F7K29QD8M4XZ6B1VN5L"},
		{"ambiguous glyph O", "tnt_01JBQZ3F7K29QD8M4XZ6B1VN5O"},
		{"ambiguous glyph U", "tnt_01JBQZ3F7K29QD8M4XZ6B1VN5U"},
		{"leading character overflows 128 bits", "tnt_81JBQZ3F7K29QD8M4XZ6B1VN5H"},
		{"path traversal", "tnt_../../etc/passwd"},
		{"key injection", "tnt_01JBQZ3F7K29QD8M4XZ6B1VN5#"},
		{"upper-case sentinel", "GLOBAL"},
		{"wildcard", "*"},
		{"bare prefix", "tnt_"},
		{"prefixed wildcard", "tnt_*"},
		{"platform partition literal", "TENANT#global"},
		{"trailing slash", "tnt_01JBQZ3F7K29QD8M4XZ6B1VN5H/"},
		{"leading slash", "/tnt_01JBQZ3F7K29QD8M4XZ6B1VN5H"},
		{"object key prefix", "tenant/tnt_01JBQZ3F7K29QD8M4XZ6B1VN5H/media/"},
		{"aws account id", "123456789012"},
		{"e-mail address", "user@example.invalid"},
		{"customer name", "Tenant A"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := sk.ParseTenantId(tc.raw)
			if err == nil {
				t.Fatalf("ParseTenantId(%q) = %v, want an error", tc.raw, got)
			}
			if !errors.Is(err, sk.ErrTenantIdInvalid) {
				t.Errorf("error = %v, want ErrTenantIdInvalid", err)
			}
			if !got.IsZero() {
				t.Error("failed parse returned a usable TenantId")
			}
		})
	}
}

// Errors must not echo untrusted input back into logs (P-25).
func TestParseTenantIdErrorNeverEchoesTheInput(t *testing.T) {
	secretish := "tnt_DEADBEEFCAFE8M4XZ6B1VN5HTGQ"
	_, err := sk.ParseTenantId(secretish)
	if err == nil {
		t.Fatal("want an error for an over-long id")
	}
	if strings.Contains(err.Error(), secretish) || strings.Contains(err.Error(), "DEADBEEF") {
		t.Errorf("error %q echoes the rejected input", err.Error())
	}
}

func TestZeroTenantIdIsUnusable(t *testing.T) {
	var zero sk.TenantId
	if !zero.IsZero() {
		t.Error("zero TenantId does not report IsZero")
	}
	if zero.String() != "" {
		t.Errorf("zero TenantId renders as %q, want empty", zero.String())
	}
}

func TestGenerateTenantIdProducesParseableIds(t *testing.T) {
	id, err := sk.GenerateTenantId(sk.NewFixedClock(time.Date(2026, 9, 13, 8, 0, 0, 0, time.UTC)),
		bytes.NewReader([]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}))
	if err != nil {
		t.Fatalf("GenerateTenantId: %v", err)
	}
	if _, err := sk.ParseTenantId(id.String()); err != nil {
		t.Errorf("generated id %q does not parse: %v", id.String(), err)
	}
}

func TestTenantScopeAndPlatformScopeAreDistinct(t *testing.T) {
	a := mustTenant(t, tenantARaw)
	ts := sk.TenantScope(a)
	ps := sk.PlatformScope()

	if !ts.IsTenant() || ts.IsPlatform() {
		t.Error("TenantScope must report IsTenant only")
	}
	if !ps.IsPlatform() || ps.IsTenant() {
		t.Error("PlatformScope must report IsPlatform only")
	}
	if ts.Equal(ps) {
		t.Error("a tenant scope must never equal the platform scope")
	}
	got, ok := ts.TenantId()
	if !ok || got != a {
		t.Errorf("TenantId() = %v,%v want %v,true", got, ok, a)
	}
	if _, ok := ps.TenantId(); ok {
		t.Error("PlatformScope must not yield a TenantId")
	}
}

func TestScopesOfDifferentTenantsAreNeverEqual(t *testing.T) {
	a := sk.TenantScope(mustTenant(t, tenantARaw))
	b := sk.TenantScope(mustTenant(t, tenantBRaw))
	if a.Equal(b) {
		t.Fatal("two tenants share a scope; isolation is impossible")
	}
}

// The zero DataScope is the "someone forgot the scope" case and must fail closed.
func TestZeroDataScopeIsInvalid(t *testing.T) {
	var zero sk.DataScope
	if err := zero.Validate(); !errors.Is(err, sk.ErrScopeMissing) {
		t.Fatalf("zero scope Validate() = %v, want ErrScopeMissing", err)
	}
	if zero.IsTenant() || zero.IsPlatform() {
		t.Error("zero scope claims a kind")
	}
	if _, ok := zero.TenantId(); ok {
		t.Error("zero scope yielded a TenantId")
	}
}

func TestTenantScopeOfZeroTenantIdIsInvalid(t *testing.T) {
	var zero sk.TenantId
	s := sk.TenantScope(zero)
	if err := s.Validate(); !errors.Is(err, sk.ErrScopeMissing) {
		t.Fatalf("Validate() = %v, want ErrScopeMissing", err)
	}
}

func TestValidScopesValidate(t *testing.T) {
	if err := sk.TenantScope(mustTenant(t, tenantARaw)).Validate(); err != nil {
		t.Errorf("tenant scope Validate() = %v", err)
	}
	if err := sk.PlatformScope().Validate(); err != nil {
		t.Errorf("platform scope Validate() = %v", err)
	}
}

// Scope renders for keys and logs without ever becoming a parseable sentinel.
func TestScopeStringIsStableAndNotASentinel(t *testing.T) {
	if got := sk.PlatformScope().String(); got != "PLATFORM" {
		t.Errorf("PlatformScope().String() = %q, want %q", got, "PLATFORM")
	}
	a := mustTenant(t, tenantARaw)
	if got := sk.TenantScope(a).String(); got != "TENANT#"+tenantARaw {
		t.Errorf("TenantScope().String() = %q", got)
	}
	var zero sk.DataScope
	if got := zero.String(); got != "UNSCOPED" {
		t.Errorf("zero scope String() = %q, want UNSCOPED", got)
	}
}

func mustTenant(t *testing.T, raw string) sk.TenantId {
	t.Helper()
	id, err := sk.ParseTenantId(raw)
	if err != nil {
		t.Fatalf("ParseTenantId(%q): %v", raw, err)
	}
	return id
}

// A scope kind needs a rendering of its own, separate from DataScope.String.
// A view that labels which kind of scope produced it must not repeat the
// tenant identity in its body, so it cannot render the scope itself; and the
// unset kind must render as neither tenant nor platform, or a forgotten scope
// would be labelled as a platform read.
func TestScopeKindStringNamesEachKindAndNeverGuessesTheUnsetOne(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		kind sk.ScopeKind
		want string
	}{
		"a tenant scope":  {sk.TenantScope(sk.MustParseTenantId("tnt_01JBQZ3F7K29QD8M4XZ6B1VN5H")).Kind(), "tenant"},
		"the platform":    {sk.PlatformScope().Kind(), "platform"},
		"the zero scope":  {sk.DataScope{}.Kind(), "unset"},
		"an unknown kind": {sk.ScopeKind(9), "unset"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := tc.kind.String(); got != tc.want {
				t.Fatalf("want %q, got %q", tc.want, got)
			}
		})
	}
}
