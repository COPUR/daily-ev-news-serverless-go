package outbound_test

import (
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// Regenerate the golden file with:
//
//	go test ./internal/tenantmanagement/adapters/outbound/ -run TestGolden -update
//
// A golden change is a change to the key shape DATA-11's LeadingKeys policy
// will match (DKB-05); review it as one.
var update = flag.Bool("update", false, "rewrite the golden files")

// The LeadingKeys conditions DATA-11 names (BOM DATA-11; Pool §6), written as
// the IAM StringLike patterns a role policy would carry. Tenant-tagged STS
// sessions are Conditional (ADR-0012), so the tenant segment is a wildcard:
// one role serves every tenant, and the only thing that keeps it out of the
// other namespace is the key shape these tests pin. The policies themselves
// are cloud tier and are not written before G0; these are the patterns they
// will have to match.
var (
	orchestrationRole = []string{"PLATFORM#ORCH#*", "TENANT#*#ORCH#*"}
	authorityRole     = []string{"TENANT#*#AUTH#*"}
)

// likeMatch is IAM's StringLike: '*' matches any run of characters, '#'
// included, and '?' matches one character.
func likeMatch(pattern, value string) bool {
	if pattern == "" {
		return value == ""
	}
	switch pattern[0] {
	case '*':
		for i := 0; i <= len(value); i++ {
			if likeMatch(pattern[1:], value[i:]) {
				return true
			}
		}
		return false
	case '?':
		return value != "" && likeMatch(pattern[1:], value[1:])
	default:
		return value != "" && pattern[0] == value[0] && likeMatch(pattern[1:], value[1:])
	}
}

func matchesAny(patterns []string, key string) bool {
	for _, pattern := range patterns {
		if likeMatch(pattern, key) {
			return true
		}
	}
	return false
}

// authorityKeys renders every AUTH key the store files one tenant's records
// under, for the given subject, service and command family.
func authorityKeys(t *testing.T, scope sk.DataScope, subject string, service sk.SystemService, family string) map[string]string {
	t.Helper()
	context := boundedContext(t)
	keys := map[string]string{}
	for name, render := range map[string]func() (string, error){
		"account":      func() (string, error) { return outbound.AccountKey(scope) },
		"membership":   func() (string, error) { return outbound.MembershipKey(scope, subject) },
		"placement":    func() (string, error) { return outbound.PlacementKey(scope) },
		"entitlements": func() (string, error) { return outbound.EntitlementsKey(scope) },
		"authority":    func() (string, error) { return outbound.AuthorityBindingKey(scope, context) },
		"allowlist":    func() (string, error) { return outbound.AllowlistKey(scope, service, family) },
	} {
		key, err := render()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		keys[name] = key
	}
	return keys
}

// The negative fixture DKB-05 asks for: a role holding only the orchestration
// LeadingKeys cannot address any authority item, for Tenant A or Tenant B,
// and the authority role cannot address the platform registry. Subjects and
// allowlist values that spell a namespace are included on purpose; they are
// carried as digests, so they cannot move a key into the other namespace.
func TestAnOrchestrationRoleCannotAddressAnAuthorityKey(t *testing.T) {
	p := tenanttest.Paired(t)
	for _, subject := range []string{p.A.Principal.Subject, "x#ORCH#y", "#ORCH#", "op AUTH"} {
		for _, tenant := range []sk.TenantId{p.A.Tenant, p.B.Tenant} {
			scope := sk.TenantScope(tenant)
			for name, key := range authorityKeys(t, scope, subject, sk.SystemService("svc#ORCH#"), "#ORCH#fam") {
				if !matchesAny(authorityRole, key) {
					t.Errorf("%s %s: %q is outside the authority namespace", tenant, name, key)
				}
				if matchesAny(orchestrationRole, key) {
					t.Errorf("%s %s: an orchestration role can address %q", tenant, name, key)
				}
			}
		}
	}
	for _, tenant := range []sk.TenantId{p.A.Tenant, p.B.Tenant} {
		registry, err := outbound.RegistryKey(sk.PlatformScope(), tenant)
		if err != nil {
			t.Fatal(err)
		}
		if !matchesAny(orchestrationRole, registry) || matchesAny(authorityRole, registry) {
			t.Errorf("registry %q is not an orchestration-only key", registry)
		}
		// The listing index is read, never written through a base key; it
		// belongs to neither role's write namespace.
		list, err := outbound.MembershipListKey(sk.TenantScope(tenant))
		if err != nil {
			t.Fatal(err)
		}
		if matchesAny(orchestrationRole, list) || matchesAny(authorityRole, list) {
			t.Errorf("list index %q falls inside a write namespace", list)
		}
	}
}

// The StringLike matcher the fixture above relies on has to be right, or the
// fixture proves nothing.
func TestLikeMatchIsIAMStringLike(t *testing.T) {
	for _, tc := range []struct {
		pattern, value string
		want           bool
	}{
		{"TENANT#*#ORCH#*", "TENANT#t#ORCH#X#1", true},
		{"TENANT#*#ORCH#*", "TENANT#t#AUTH#ORCH#1", true}, // '*' spans '#': why a TYPE may never be ORCH
		{"TENANT#*#ORCH#*", "TENANT#t#AUTH#X#1", false},
		{"TENANT#*#ORCH#*", "TENANT#t#ORCH", false},
		{"PLATFORM#ORCH#*", "PLATFORM#ORCH#TENANTS#00", true},
		{"PLATFORM#ORCH#*", "PLATFORM#AUTH#X", false},
		{"a?c", "abc", true},
		{"a?c", "ac", false},
	} {
		if got := likeMatch(tc.pattern, tc.value); got != tc.want {
			t.Errorf("likeMatch(%q, %q) = %v, want %v", tc.pattern, tc.value, got, tc.want)
		}
	}
}

// FuzzAuthorityKeysStayInTheirNamespace: whatever an identity provider issues
// as a subject, and whatever a service and command family are called, the key
// stays in the authority namespace, out of every orchestration pattern, and
// Tenant A's key is never Tenant B's.
func FuzzAuthorityKeysStayInTheirNamespace(f *testing.F) {
	f.Add("op-editor", "scheduler", "CMD-ACQ-002")
	f.Add("x#ORCH#y", "svc#AUTH#", "#ORCH#")
	f.Add("ORCH", "ORCH", "AUTH")
	f.Add("user name with spaces", "outbox-relay", "CMD TEN 001")
	f.Add("éè#", "réconciler", "\x00")
	f.Fuzz(func(t *testing.T, subject, service, family string) {
		a := sk.TenantScope(tenanttest.TenantA())
		b := sk.TenantScope(tenanttest.TenantB())
		for _, render := range []func(sk.DataScope) (string, error){
			func(s sk.DataScope) (string, error) { return outbound.MembershipKey(s, subject) },
			func(s sk.DataScope) (string, error) {
				return outbound.AllowlistKey(s, sk.SystemService(service), family)
			},
		} {
			keyA, errA := render(a)
			keyB, errB := render(b)
			if (errA == nil) != (errB == nil) {
				t.Fatalf("Tenant A and Tenant B disagree on whether the value is usable: %v / %v", errA, errB)
			}
			if errA != nil {
				continue
			}
			for _, key := range []string{keyA, keyB} {
				if !matchesAny(authorityRole, key) || matchesAny(orchestrationRole, key) {
					t.Fatalf("%q left the authority namespace", key)
				}
				if strings.Count(key, "#") != 4 {
					t.Fatalf("%q is not TENANT#<t>#AUTH#<TYPE>#<id>", key)
				}
			}
			if keyA == keyB {
				t.Fatalf("Tenant A and Tenant B share a key: %q", keyA)
			}
		}
	})
}

// Every builder refuses an unset scope as a defect and the platform scope as
// having no tenant partition, and renders distinct keys for Tenant A and
// Tenant B even when every other input is the same. The registry is the
// mirror image: it needs the platform scope and refuses a tenant's.
func TestTenantIsolationTenantManagementKeys(t *testing.T) {
	p := tenanttest.Paired(t)
	context := boundedContext(t)
	builders := map[string]func(sk.DataScope) (string, error){
		"account":      outbound.AccountKey,
		"membership":   func(s sk.DataScope) (string, error) { return outbound.MembershipKey(s, "op-shared") },
		"placement":    outbound.PlacementKey,
		"entitlements": outbound.EntitlementsKey,
		"authority":    func(s sk.DataScope) (string, error) { return outbound.AuthorityBindingKey(s, context) },
		"allowlist": func(s sk.DataScope) (string, error) {
			return outbound.AllowlistKey(s, sk.ServiceScheduler, fixtureFamily)
		},
		"membership list": outbound.MembershipListKey,
	}
	for name, build := range builders {
		keyA, err := build(p.A.Scope)
		if err != nil {
			t.Fatalf("%s for Tenant A: %v", name, err)
		}
		keyB, err := build(p.B.Scope)
		if err != nil {
			t.Fatalf("%s for Tenant B: %v", name, err)
		}
		if keyA == keyB || strings.Contains(keyA, tenanttest.TenantBRaw) || strings.Contains(keyB, tenanttest.TenantARaw) {
			t.Errorf("%s: Tenant A %q and Tenant B %q are not apart", name, keyA, keyB)
		}
		if _, err := build(sk.DataScope{}); !errors.Is(err, outbound.ErrUnscoped) {
			t.Errorf("%s: an unset scope: err = %v, want ErrUnscoped", name, err)
		}
		if _, err := build(p.Platform.Scope); err == nil || errors.Is(err, outbound.ErrUnscoped) {
			t.Errorf("%s: the platform scope: err = %v, want a refusal that is not ErrUnscoped", name, err)
		}
	}

	registryA, errA := outbound.RegistryKey(p.Platform.Scope, p.A.Tenant)
	registryB, errB := outbound.RegistryKey(p.Platform.Scope, p.B.Tenant)
	if errA != nil || errB != nil {
		t.Fatalf("registry: %v / %v", errA, errB)
	}
	// One bucket (ADR-0003 clause 11.6): both tenants share the registry
	// partition and are told apart by the sort key, their tenant id.
	if registryA != registryB {
		t.Errorf("registry partitions differ with one bucket: %q, %q", registryA, registryB)
	}
	if _, err := outbound.RegistryKey(p.A.Scope, p.A.Tenant); !errors.Is(err, application.ErrScopeMismatch) {
		t.Errorf("registry under Tenant A's scope: err = %v, want ErrScopeMismatch", err)
	}
	if _, err := outbound.RegistryKey(sk.DataScope{}, p.A.Tenant); !errors.Is(err, outbound.ErrUnscoped) {
		t.Errorf("registry under an unset scope: err = %v, want ErrUnscoped", err)
	}
	if _, err := outbound.RegistryKey(p.Platform.Scope, sk.TenantId{}); err == nil {
		t.Error("registry entry for no tenant was rendered")
	}
}

// Values the grammar cannot carry are refused, never rendered into a key that
// names nothing.
func TestKeyBuildersRefuseBlankParts(t *testing.T) {
	p := tenanttest.Paired(t)
	for name, err := range map[string]error{
		"blank subject": func() error { _, err := outbound.MembershipKey(p.A.Scope, " "); return err }(),
		"zero context": func() error {
			_, err := outbound.AuthorityBindingKey(p.A.Scope, domain.BoundedContext{})
			return err
		}(),
		"blank service": func() error { _, err := outbound.AllowlistKey(p.A.Scope, " ", fixtureFamily); return err }(),
		"blank family": func() error {
			_, err := outbound.AllowlistKey(p.A.Scope, sk.ServiceScheduler, "")
			return err
		}(),
	} {
		if err == nil {
			t.Errorf("%s: rendered a key", name)
		}
	}
}

type keySet struct {
	Tenant     string            `json:"tenant"`
	Authority  map[string]string `json:"authority"`
	Registry   string            `json:"registry"`
	Membership string            `json:"membershipList"`
}

// TestGoldenTenantManagementKeys pins every key shape this context renders
// for Tenant A and Tenant B, beside the LeadingKeys patterns they are proved
// against. It is the exit evidence DKP-04 names.
func TestGoldenTenantManagementKeys(t *testing.T) {
	p := tenanttest.Paired(t)
	sets := make([]keySet, 0, 2)
	for _, id := range []sk.TenantId{p.A.Tenant, p.B.Tenant} {
		scope := sk.TenantScope(id)
		registry, err := outbound.RegistryKey(p.Platform.Scope, id)
		if err != nil {
			t.Fatal(err)
		}
		list, err := outbound.MembershipListKey(scope)
		if err != nil {
			t.Fatal(err)
		}
		sets = append(sets, keySet{
			Tenant:     id.String(),
			Authority:  authorityKeys(t, scope, "op-editor", sk.ServiceScheduler, fixtureFamily),
			Registry:   registry,
			Membership: list,
		})
	}
	golden := struct {
		SortKey     string              `json:"authoritySortKey"`
		LeadingKeys map[string][]string `json:"leadingKeys"`
		Tenants     []keySet            `json:"tenants"`
	}{
		SortKey:     "META",
		LeadingKeys: map[string][]string{"orchestration": orchestrationRole, "authority": authorityRole},
		Tenants:     sets,
	}
	got, err := json.MarshalIndent(golden, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	path := filepath.Join("testdata", "keys.golden.json")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatalf("writing golden: %v", err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading golden (run with -update to create it): %v", err)
	}
	if string(want) != string(got) {
		t.Errorf("the key shape changed; review and regenerate with -update.\n--- want\n%s\n--- got\n%s", want, got)
	}
}
