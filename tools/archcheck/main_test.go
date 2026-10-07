package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A guardrail that has never been shown to fire is a comment. These build a
// small module with each violation in it and assert that archcheck finds it.

const testModule = "example.com/fixture"

func loadRealRules(t *testing.T) rules {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "config", "architecture-boundaries.json"))
	if err != nil {
		t.Fatalf("reading the real rules: %v", err)
	}
	var cfg rules
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("parsing the real rules: %v", err)
	}
	cfg.Module = testModule
	return cfg
}

// fixture writes files into a temporary module root and returns it.
func fixture(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()

	cfg := loadRealRules(t)
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal rules: %v", err)
	}
	write(t, filepath.Join(root, "tools", "config", "architecture-boundaries.json"), string(raw))
	write(t, filepath.Join(root, "go.mod"), "module "+testModule+"\n\ngo 1.24\n")

	for name, body := range files {
		write(t, filepath.Join(root, filepath.FromSlash(name)), body)
	}
	return root
}

// writeRules replaces the fixture module's rule file, so a test can prove a
// rule change reaches the analyzer.
func writeRules(t *testing.T, root string, cfg rules) {
	t.Helper()
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal rules: %v", err)
	}
	write(t, filepath.Join(root, "tools", "config", "architecture-boundaries.json"), string(raw))
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func run(t *testing.T, files map[string]string) []finding {
	t.Helper()
	root := fixture(t, files)
	cfg := loadRealRules(t)
	found, err := check(root, cfg)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	return found
}

func assertRule(t *testing.T, found []finding, rule string) {
	t.Helper()
	for _, f := range found {
		if f.rule == rule {
			if f.reason == "" {
				t.Errorf("rule %q fired with no reason; the reason is what the reviewer reads", rule)
			}
			return
		}
	}
	t.Fatalf("rule %q did not fire; findings were %v", rule, summarise(found))
}

func summarise(found []finding) []string {
	out := make([]string, 0, len(found))
	for _, f := range found {
		out = append(out, f.rule+" @ "+f.file)
	}
	return out
}

func TestCleanModuleProducesNoFindings(t *testing.T) {
	found := run(t, map[string]string{
		"internal/sharedkernel/scope.go":        "package sharedkernel\n\ntype DataScope struct{}\n",
		"internal/news/domain/article.go":       "package domain\n\nimport sk \"" + testModule + "/internal/sharedkernel\"\n\ntype Article struct{ scope sk.DataScope }\n",
		"internal/news/application/service.go":  "package application\n\nimport \"" + testModule + "/internal/news/domain\"\n\ntype Service struct{ a domain.Article }\n",
		"internal/news/adapters/outbound/db.go": "package outbound\n\nimport \"" + testModule + "/internal/news/application\"\n\ntype Repo struct{ s application.Service }\n",
		"cmd/news-api/main.go":                  "package main\n\nimport \"" + testModule + "/internal/news/adapters/outbound\"\n\nfunc main() { _ = outbound.Repo{} }\n",
	})
	if len(found) != 0 {
		t.Fatalf("a clean module produced findings: %v", summarise(found))
	}
}

func TestDomainMayNotImportInfrastructureOrThirdParties(t *testing.T) {
	found := run(t, map[string]string{
		"internal/platform/aws/client.go": "package aws\n",
		"internal/news/domain/article.go": "package domain\n\nimport (\n\t_ \"" + testModule + "/internal/platform/aws\"\n\t_ \"github.com/aws/aws-sdk-go-v2/service/dynamodb\"\n)\n",
	})
	assertRule(t, found, "boundary")
	assertRule(t, found, "third-party-in-core")
}

func TestDomainTypesMayNotCarrySerializationTags(t *testing.T) {
	found := run(t, map[string]string{
		"internal/news/domain/article.go": "package domain\n\ntype Article struct {\n\tId string `json:\"id\" dynamodbav:\"id\"`\n}\n",
	})
	assertRule(t, found, "domain-tags")
}

func TestApplicationMayNotImportAnAdapter(t *testing.T) {
	found := run(t, map[string]string{
		"internal/news/adapters/outbound/db.go": "package outbound\n",
		"internal/news/application/service.go":  "package application\n\nimport _ \"" + testModule + "/internal/news/adapters/outbound\"\n",
	})
	assertRule(t, found, "boundary")
}

func TestInboundMayNotBindOutbound(t *testing.T) {
	found := run(t, map[string]string{
		"internal/news/adapters/outbound/db.go":     "package outbound\n",
		"internal/news/adapters/inbound/handler.go": "package inbound\n\nimport _ \"" + testModule + "/internal/news/adapters/outbound\"\n",
	})
	assertRule(t, found, "boundary")
}

func TestCompositionRootMayNotImportADomain(t *testing.T) {
	found := run(t, map[string]string{
		"internal/news/domain/article.go": "package domain\n",
		"cmd/news-api/main.go":            "package main\n\nimport _ \"" + testModule + "/internal/news/domain\"\n\nfunc main() {}\n",
	})
	assertRule(t, found, "boundary")
}

func TestOneContextMayNotImportAnother(t *testing.T) {
	found := run(t, map[string]string{
		"internal/media/domain/asset.go":       "package domain\n",
		"internal/news/application/service.go": "package application\n\nimport _ \"" + testModule + "/internal/media/domain\"\n",
	})
	assertRule(t, found, "cross-context")
}

func TestOwnerlessPackageNamesAreRefused(t *testing.T) {
	for _, name := range []string{"utils", "helpers", "common", "models", "services", "shared"} {
		t.Run(name, func(t *testing.T) {
			found := run(t, map[string]string{
				"internal/news/domain/" + name + ".go": "package " + name + "\n",
			})
			assertRule(t, found, "package-name")
		})
	}
}

func TestUnknownLayerPositionsAreRefused(t *testing.T) {
	found := run(t, map[string]string{
		"internal/news/infrastructure/db.go": "package infrastructure\n",
	})
	assertRule(t, found, "layer-position")
}

// P-06: a tenant sentinel or a hard-coded tenant id in shipped code is either a
// back door or a test that escaped.
func TestTenantSentinelsAndHardCodedIdsAreRefused(t *testing.T) {
	cases := map[string]string{
		"global sentinel":   "package application\n\nconst scope = \"global\"\n",
		"public sentinel":   "package application\n\nconst scope = \"public\"\n",
		"platform sentinel": "package application\n\nconst partition = \"TENANT#platform\"\n",
		"hard-coded id":     "package application\n\nconst tenant = \"tnt_3f7k29qd8m4xz6b1vn5htgprwc\"\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			found := run(t, map[string]string{"internal/news/application/service.go": body})
			assertRule(t, found, "tenant-sentinel")
		})
	}
}

// Tests and the fixtures package legitimately name tenants.
func TestTenantLiteralsAreAllowedInTestsAndFixtures(t *testing.T) {
	found := run(t, map[string]string{
		"internal/news/application/service_test.go":  "package application\n\nconst tenant = \"tnt_3f7k29qd8m4xz6b1vn5htgprwc\"\n",
		"internal/sharedkernel/tenanttest/paired.go": "package tenanttest\n\nconst TenantARaw = \"tnt_3f7k29qd8m4xz6b1vn5htgprwc\"\n",
	})
	for _, f := range found {
		if f.rule == "tenant-sentinel" {
			t.Errorf("tenant-sentinel fired in %s, where naming a tenant is the point", f.file)
		}
	}
}

func TestForbiddenDependenciesAreRefused(t *testing.T) {
	found := run(t, map[string]string{
		"internal/news/adapters/outbound/db.go": "package outbound\n\nimport _ \"github.com/aws/aws-sdk-go/aws/session\"\n",
	})
	assertRule(t, found, "forbidden-dependency")
	for _, f := range found {
		if f.rule == "forbidden-dependency" && !strings.Contains(f.reason, "v1") {
			t.Errorf("the reason does not say why v1 is refused: %q", f.reason)
		}
	}
}

// Nothing shipped may depend on the integration-test position.
func TestShippedCodeMayNotImportTheTestPosition(t *testing.T) {
	found := run(t, map[string]string{
		"test/editorial/helpers.go":            "package editorial\n",
		"internal/news/application/service.go": "package application\n\nimport _ \"" + testModule + "/test/editorial\"\n",
	})
	assertRule(t, found, "layer")
}

// The layers table in the config is the specification, not a description of
// one. These prove that editing it changes what the analyzer allows, which is
// the difference between a rule and a comment.
func TestTheLayerTableIsTheSpecification(t *testing.T) {
	t.Run("every position the classifier can return has a rule", func(t *testing.T) {
		cfg := loadRealRules(t)
		for _, dir := range []string{
			"internal/sharedkernel", "internal/platform", "internal/news/domain",
			"internal/news/application", "internal/news/adapters/inbound",
			"internal/news/adapters/outbound", "cmd/news-api", "tools/archcheck",
			"test/editorial", "contracts/events", ".",
		} {
			layer, _, ok := layerOf(dir)
			if !ok {
				t.Fatalf("%s is not a recognised position", dir)
			}
			if _, has := cfg.Layers[layer]; !has {
				t.Errorf("position %q (from %s) has no entry in the layers table", layer, dir)
			}
		}
	})

	t.Run("a position with no rule is refused rather than left unrestricted", func(t *testing.T) {
		root := fixture(t, map[string]string{
			"internal/news/domain/a.go": "package domain\n\nimport _ \"" + testModule + "/internal/sharedkernel\"\n",
		})
		cfg := loadRealRules(t)
		delete(cfg.Layers, "domain")
		writeRules(t, root, cfg)
		found, err := check(root, cfg)
		if err != nil {
			t.Fatal(err)
		}
		assertRule(t, found, "layer")
	})

	t.Run("narrowing the table narrows what is allowed", func(t *testing.T) {
		files := map[string]string{
			"internal/news/application/a.go": "package application\n\nimport _ \"" + testModule + "/internal/news/domain\"\n",
			"internal/news/domain/d.go":      "package domain\n",
		}
		cfg := loadRealRules(t)

		// As shipped, an application may import its own domain.
		root := fixture(t, files)
		found, err := check(root, cfg)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range found {
			if f.rule == "layer" {
				t.Fatalf("the shipped table refused a legal import: %s", f.detail)
			}
		}

		// Remove that permission and the same import is refused.
		narrowed := cfg.Layers["application"]
		narrowed.MayImport = []string{"sharedkernel"}
		cfg.Layers["application"] = narrowed
		found, err = check(root, cfg)
		if err != nil {
			t.Fatal(err)
		}
		assertRule(t, found, "layer")
	})
}

// The analyzer must scan when the root is given as ".", which is how the
// Makefile and CI invoke it.
//
// This test exists because it did not, and nothing noticed. The dot-directory
// skip that keeps the analyzer out of .git and .claude also matched the root
// entry itself, so the walk stopped before it started and every run reported a
// clean tree over zero files. Every other test here passes an absolute
// temporary directory, which is exactly why none of them caught it: a guardrail
// is only proven by the invocation that is actually used.
func TestTheAnalyzerScansWhenTheRootIsADot(t *testing.T) {
	root := fixture(t, map[string]string{
		"internal/news/adapters/outbound/db.go": "package outbound\n",
		"internal/news/application/service.go":  "package application\n\nimport _ \"" + testModule + "/internal/news/adapters/outbound\"\n",
		// A dot-directory inside the tree must still be skipped.
		".claude/worktrees/copy/internal/news/domain/x.go": "package domain\n\nimport _ \"" + testModule + "/internal/platform\"\n",
	})
	// The rules are loaded before changing directory, because loadRealRules
	// reads the repository's own config by a path relative to this package.
	cfg := loadRealRules(t)
	t.Chdir(root)

	found, err := check(".", cfg)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if len(found) == 0 {
		t.Fatal("the analyzer reported a clean tree from \".\"; it scanned nothing")
	}
	assertRule(t, found, "boundary")
	for _, f := range found {
		if strings.HasPrefix(f.file, ".claude/") {
			t.Errorf("the analyzer walked into a dot-directory: %s", f.file)
		}
	}
}

// An outbound adapter binding an inbound one is the same defect as the reverse,
// so the rule exists in both directions.
func TestOutboundMayNotBindInbound(t *testing.T) {
	found := run(t, map[string]string{
		"internal/news/adapters/inbound/handler.go": "package inbound\n",
		"internal/news/adapters/outbound/db.go":     "package outbound\n\nimport _ \"" + testModule + "/internal/news/adapters/inbound\"\n",
	})
	assertRule(t, found, "boundary")
}

// A context's own outbound adapter is not foreign to it. This is the positive
// half of TestOneContextMayNotImportAnother, and it exists because a rule that
// forbade the pair outright once stopped a process manager from persisting its
// own runs (ADR-0027).
func TestAContextMayImportItsOwnOutboundAdapter(t *testing.T) {
	found := run(t, map[string]string{
		"internal/news/adapters/outbound/db.go":      "package outbound\n",
		"internal/news/adapters/outbound/db_test.go": "package outbound_test\n\nimport _ \"" + testModule + "/internal/news/adapters/outbound\"\n",
	})
	if len(found) != 0 {
		t.Fatalf("a context importing its own outbound adapter was refused: %v", summarise(found))
	}
}

// The scope-first rule: an application function that serves a request says
// which scope it serves it in. These prove it fires, and — just as important —
// prove the shapes that must not fire do not.
func TestScopeParameterRuleFires(t *testing.T) {
	found := run(t, map[string]string{
		"internal/content/application/service.go": `package application

import "context"

type Service struct{}

func (Service) Read(ctx context.Context, id string) error { return nil }
`,
	})
	assertRule(t, found, "scope-parameter")
}

func TestScopeParameterRuleFiresOnAPortMethod(t *testing.T) {
	found := run(t, map[string]string{
		"internal/content/application/ports.go": `package application

import "context"

type Repository interface {
	Load(ctx context.Context, id string) error
}
`,
	})
	assertRule(t, found, "scope-parameter")
}

func TestScopeParameterRuleIsQuietWhenTheScopeIsThere(t *testing.T) {
	found := run(t, map[string]string{
		"internal/sharedkernel/k.go": "package sharedkernel\n",
		"internal/content/application/service.go": `package application

import (
	"context"

	sk "` + testModule + `/internal/sharedkernel"
)

type Service struct{}

func (Service) Read(ctx context.Context, scope sk.DataScope, id string) error { return nil }

type Repository interface {
	Load(ctx context.Context, caller sk.TenantContext, id string) error
}

func Describe(id string) string { return id }
`,
	})
	for _, f := range found {
		if f.rule == "scope-parameter" {
			t.Fatalf("rule fired on a compliant signature: %+v", f)
		}
	}
}

// Admission is the one function that may take a context without already
// holding a scope, because it is what produces one. The exemption is narrow:
// returning a scope while taking none is a lookup that crosses tenants.
func TestScopeParameterRuleExemptsAdmissionOnly(t *testing.T) {
	found := run(t, map[string]string{
		"internal/sharedkernel/k.go": "package sharedkernel\n",
		"internal/tenantmanagement/application/admission.go": `package application

import (
	"context"

	sk "` + testModule + `/internal/sharedkernel"
)

type Service struct{}

func (Service) Admit(ctx context.Context, subject string) (sk.AdmissionDecision, error) {
	return sk.AdmissionDecision{}, nil
}
`,
	})
	for _, f := range found {
		if f.rule == "scope-parameter" {
			t.Fatalf("admission must be exempt: %+v", f)
		}
	}

	// A system actor is admitted straight to a context rather than to a
	// decision: it holds no membership, so there is no subject or membership
	// version for a decision to carry, and the kernel mints its context from
	// the service name alone. That path admits exactly as much as the actor
	// path does, so the exemption has to cover it — otherwise the rule would
	// push admission into taking a scope it is supposed to be deriving.
	found = run(t, map[string]string{
		"internal/sharedkernel/k.go": "package sharedkernel\n",
		"internal/tenantmanagement/application/service.go": `package application

import (
	"context"

	sk "` + testModule + `/internal/sharedkernel"
)

type SystemService struct{}

func (SystemService) AdmitService(ctx context.Context, service string) (sk.TenantContext, error) {
	return sk.TenantContext{}, nil
}
`,
	})
	for _, f := range found {
		if f.rule == "scope-parameter" {
			t.Fatalf("admitting a system actor must be exempt too: %+v", f)
		}
	}

	found = run(t, map[string]string{
		"internal/sharedkernel/k.go": "package sharedkernel\n",
		"internal/content/application/lookup.go": `package application

import (
	"context"

	sk "` + testModule + `/internal/sharedkernel"
)

func ScopeFor(ctx context.Context, id string) (sk.DataScope, error) {
	return sk.DataScope{}, nil
}
`,
	})
	assertRule(t, found, "scope-parameter")
}

// Scope travels as a parameter, never as a context value.
func TestContextValueRuleFires(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"a read in application": {
			"internal/sharedkernel/k.go": "package sharedkernel\n",
			"internal/content/application/service.go": `package application

import (
	"context"

	sk "` + testModule + `/internal/sharedkernel"
)

func Read(ctx context.Context, scope sk.DataScope) any { return ctx.Value("tenant") }
`,
		},
		"a write in application": {
			"internal/sharedkernel/k.go": "package sharedkernel\n",
			"internal/content/application/with.go": `package application

import (
	"context"

	sk "` + testModule + `/internal/sharedkernel"
)

func With(parent context.Context, scope sk.DataScope) context.Context {
	return context.WithValue(parent, "k", 1)
}
`,
		},
		"a read in domain": {
			"internal/content/domain/read.go": `package domain

import "context"

func Read(ctx context.Context) any { return ctx.Value("tenant") }
`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			assertRule(t, run(t, files), "context-value")
		})
	}
}

// A Value method on something that is not a context is not a context read.
func TestContextValueRuleIsQuietOnUnrelatedValueMethods(t *testing.T) {
	found := run(t, map[string]string{
		"internal/content/domain/money.go": `package domain

type Money struct{}

func (Money) Value() int { return 0 }

func Read(m Money) int { return m.Value() }
`,
	})
	for _, f := range found {
		if f.rule == "context-value" {
			t.Fatalf("rule fired on an unrelated Value method: %+v", f)
		}
	}
}

// assertQuiet fails if rule fired; it is the negative half of assertRule.
func assertQuiet(t *testing.T, found []finding, rule string) {
	t.Helper()
	for _, f := range found {
		if f.rule == rule {
			t.Fatalf("rule %q fired on legitimate code: %s:%d %s", rule, f.file, f.line, f.detail)
		}
	}
}

// Being in the standard library is not the same as being inward. The import
// table names net/http among what domain and application must not import
// (DEVELOPMENT_PLAN §2.2, DOMAIN_AND_INTEGRATION_ARCHITECTURE §9).
func TestTransportFromTheStandardLibraryIsRefusedInCore(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"net/http in domain": {
			"internal/news/domain/article.go": "package domain\n\nimport _ \"net/http\"\n",
		},
		"net/http in application": {
			"internal/news/application/service.go": "package application\n\nimport _ \"net/http\"\n",
		},
		"a net/http subpackage in application": {
			"internal/news/application/service.go": "package application\n\nimport _ \"net/http/httputil\"\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			assertRule(t, run(t, files), "stdlib-in-core")
		})
	}
}

func TestTheRestOfTheStandardLibraryAndTransportInAdaptersAreAllowed(t *testing.T) {
	found := run(t, map[string]string{
		"internal/news/domain/article.go":           "package domain\n\nimport (\n\t_ \"errors\"\n\t_ \"strings\"\n\t_ \"time\"\n)\n",
		"internal/news/application/service.go":      "package application\n\nimport _ \"net/url\"\n",
		"internal/news/adapters/inbound/handler.go": "package inbound\n\nimport _ \"net/http\"\n",
		"internal/platform/httpclient/client.go":    "package httpclient\n\nimport _ \"net/http\"\n",
		"cmd/news-api/main.go":                      "package main\n\nimport _ \"net/http\"\n\nfunc main() {}\n",
	})
	assertQuiet(t, found, "stdlib-in-core")
}

// The context package is recognised by its import path, not its local name.
func TestScopeParameterRuleSeesThroughARenamedContextImport(t *testing.T) {
	for name, body := range map[string]string{
		"renamed": `package application

import ctxpkg "context"

type Service struct{}

func (Service) Read(c ctxpkg.Context, id string) error { return nil }
`,
		"dot-imported": `package application

import . "context"

type Service struct{}

func (Service) Read(c Context, id string) error { return nil }
`,
	} {
		t.Run(name, func(t *testing.T) {
			found := run(t, map[string]string{"internal/content/application/service.go": body})
			assertRule(t, found, "scope-parameter")
		})
	}
}

// A package that is not the standard library's context, imported under the
// name context, does not make a parameter a request context.
func TestScopeParameterRuleIgnoresAnUnrelatedPackageNamedContext(t *testing.T) {
	found := run(t, map[string]string{
		"internal/content/domain/context.go": "package domain\n\ntype Context struct{}\n",
		"internal/content/application/service.go": `package application

import context "` + testModule + `/internal/content/domain"

type Service struct{}

func (Service) Describe(c context.Context) string { return "" }
`,
	})
	assertQuiet(t, found, "scope-parameter")
}

// A port that drops its context has not stopped reaching a store; it has only
// stopped being checked.
func TestScopeParameterRuleFiresOnAPortMethodWithoutAContext(t *testing.T) {
	for name, method := range map[string]string{
		"handed an id":          "Load(id string) (string, error)",
		"handed a value only":   "Put(body []byte)",
		"handed nothing, fails": "All() ([]string, error)",
	} {
		t.Run(name, func(t *testing.T) {
			found := run(t, map[string]string{
				"internal/content/application/ports.go": "package application\n\ntype Repository interface {\n\t" + method + "\n}\n",
			})
			assertRule(t, found, "scope-parameter")
		})
	}
}

func TestScopeParameterRuleIsQuietOnScopedAndPureProviderPorts(t *testing.T) {
	found := run(t, map[string]string{
		"internal/sharedkernel/k.go": "package sharedkernel\n",
		"internal/content/application/ports.go": `package application

import (
	"time"

	sk "` + testModule + `/internal/sharedkernel"
)

type Repository interface {
	Load(scope sk.DataScope, id string) (string, error)
	Watch(caller *sk.TenantContext, id string) error
}

type Admission interface {
	Admit(subject string) (sk.AdmissionDecision, error)
}

type Clock interface{ Now() time.Time }

type Identifiers interface{ New() string }

type Event interface{ isEvent() }
`,
	})
	assertQuiet(t, found, "scope-parameter")
}

// Case and constant concatenation do not change what a sentinel is.
func TestTenantSentinelVariantsAreRefused(t *testing.T) {
	cases := map[string]string{
		"title case":            "package application\n\nconst scope = \"Global\"\n",
		"upper case":            "package application\n\nconst scope = \"GLOBAL\"\n",
		"mixed-case public":     "package application\n\nconst scope = \"Public\"\n",
		"mixed-case platform":   "package application\n\nconst partition = \"tenant#PLATFORM\"\n",
		"concatenated":          "package application\n\nconst scope = \"glo\" + \"bal\"\n",
		"concatenated in parts": "package application\n\nvar partition = (\"TENANT#\" + \"plat\") + \"form\"\n",
		"concatenated id":       "package application\n\nconst tenant = \"tnt_\" + \"3f7k29qd8m4xz6b1vn5htgprwc\"\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			found := run(t, map[string]string{"internal/news/application/service.go": body})
			assertRule(t, found, "tenant-sentinel")
		})
	}
}

func TestTenantSentinelMatchingIsNotASubstringMatch(t *testing.T) {
	found := run(t, map[string]string{
		"internal/news/application/service.go": `package application

const (
	adverb    = "Globally"
	noun      = "publicity"
	prefix    = "tnt_"
	partition = "TENANT#"
)

func key(id string) string { return partition + id }

func glob(suffix string) string { return "glo" + suffix }
`,
	})
	assertQuiet(t, found, "tenant-sentinel")
}

// A context read is a context read whatever expression holds the context.
func TestContextValueRuleFiresOnEveryRecognisableContext(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"a Context() call": {
			"internal/content/application/read.go": `package application

import "context"

type carrier interface{ Context() context.Context }

func read(r carrier) any { return r.Context().Value("tenant") }
`,
		},
		"a struct field declared in a sibling file": {
			"internal/content/application/handler.go": `package application

import "context"

type handler struct{ ctx context.Context }
`,
			"internal/content/application/read.go": `package application

func (h handler) read() any { return h.ctx.Value("tenant") }
`,
		},
		"a local assigned from a context": {
			"internal/content/application/read.go": `package application

import "context"

type carrier interface{ Context() context.Context }

func read(r carrier) any {
	c := r.Context()
	return c.Value("tenant")
}
`,
		},
		"a context-package constructor": {
			"internal/content/domain/read.go": `package domain

import "context"

func read() any { return context.Background().Value("tenant") }
`,
		},
		"a renamed import": {
			"internal/content/application/with.go": `package application

import ctxpkg "context"

func read(c ctxpkg.Context) any { return c.Value("tenant") }

func with(c ctxpkg.Context) ctxpkg.Context { return ctxpkg.WithValue(c, "k", 1) }
`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			assertRule(t, run(t, files), "context-value")
		})
	}
}

func TestContextValueRuleIsQuietOnValueMethodsOfOtherTypes(t *testing.T) {
	found := run(t, map[string]string{
		"internal/content/application/cache.go": `package application

import (
	"context"
	"reflect"
	"sync/atomic"
)

type Cache struct{}

func (Cache) Value(key string) string { return key }

type Nullable struct{}

func (Nullable) Value() (any, error) { return nil, nil }

type holder struct {
	ctx     context.Context
	cache   Cache
	current atomic.Value
}

func (h holder) read(n Nullable) any {
	_, _ = n.Value()
	_ = reflect.ValueOf(h).Field(0)
	_ = h.current.Load()
	return h.cache.Value("k")
}
`,
	})
	assertQuiet(t, found, "context-value")
}

// The tenant fixtures mint admitted contexts from fabricated decisions. Shipped
// code that imports them holds a way to a scope without admission.
func TestTheTenantFixturesAreTestOnly(t *testing.T) {
	importFixtures := "import _ \"" + testModule + "/internal/sharedkernel/tenanttest\"\n"
	for name, file := range map[string][2]string{
		"from application":        {"internal/content/application/service.go", "application"},
		"from an inbound adapter": {"internal/content/adapters/inbound/handler.go", "inbound"},
		"from a composition root": {"cmd/content-api/main.go", "main"},
		"from a tool":             {"tools/seed/main.go", "main"},
	} {
		t.Run(name, func(t *testing.T) {
			found := run(t, map[string]string{
				"internal/sharedkernel/tenanttest/paired.go": "package tenanttest\n",
				file[0]: "package " + file[1] + "\n\n" + importFixtures,
			})
			assertRule(t, found, "test-only-import")
		})
	}
}

// memtabletest reads a whole in-memory table. Shipped code that imports it
// holds the Scan ADR-0003 clause 4 rules out of every read path; a test may
// import it to audit what an adapter stored.
func TestTheTableAuditIsTestOnly(t *testing.T) {
	importAudit := "import _ \"" + testModule + "/internal/platform/memtable/memtabletest\"\n"
	pkg := map[string]string{"internal/platform/memtable/memtabletest/memtabletest.go": "package memtabletest\n"}
	with := func(path, body string) map[string]string {
		files := map[string]string{path: body}
		for k, v := range pkg {
			files[k] = v
		}
		return files
	}
	t.Run("from an outbound adapter", func(t *testing.T) {
		found := run(t, with("internal/tenantmanagement/adapters/outbound/memory.go", "package outbound\n\n"+importAudit))
		assertRule(t, found, "test-only-import")
	})
	t.Run("from an adapter's test", func(t *testing.T) {
		found := run(t, with("internal/tenantmanagement/adapters/outbound/memory_test.go", "package outbound\n\n"+importAudit))
		assertQuiet(t, found, "test-only-import")
	})
}

func TestTheTenantFixturesMayBeImportedByTests(t *testing.T) {
	importFixtures := "import _ \"" + testModule + "/internal/sharedkernel/tenanttest\"\n"
	found := run(t, map[string]string{
		"internal/sharedkernel/tenanttest/paired.go":        "package tenanttest\n",
		"internal/sharedkernel/tenanttest/paired_test.go":   "package tenanttest_test\n\n" + importFixtures,
		"internal/content/application/service_test.go":      "package application\n\n" + importFixtures,
		"internal/content/adapters/inbound/handler_test.go": "package inbound\n\n" + importFixtures,
		"test/localconsole/admission.go":                    "package localconsole\n\n" + importFixtures,
	})
	assertQuiet(t, found, "test-only-import")
}

// The log-cause rule (SR-2, P-25): an error's own text never reaches a log
// record from an inbound adapter. These prove each shape fires, and that the
// shapes a compliant adapter uses do not.
func TestLogCauseRuleFires(t *testing.T) {
	cases := map[string]string{
		"Error() in an attribute": `slog.String("cause", err.Error())`,
		"Error() under fmt":       `slog.String("cause", fmt.Sprintf("%s", err.Error()))`,
		"an error as an Any":      `slog.Any("error", err)`,
		"an error under fmt":      `slog.String("cause", fmt.Sprint(cause))`,
		"a key-value pair":        `"cause", readErr`,
	}
	for name, attr := range cases {
		t.Run(name, func(t *testing.T) {
			found := run(t, map[string]string{
				"internal/news/adapters/inbound/problem.go": `package inbound

import (
	"fmt"
	"log/slog"
)

var _ = fmt.Sprint

func refuse(log *slog.Logger, err, cause, readErr error) {
	log.Warn("refused", ` + attr + `)
}
`,
			})
			assertRule(t, found, "log-cause")
		})
	}
}

func TestLogCauseRuleFiresOnAnAttributeBuiltBeforeTheCall(t *testing.T) {
	found := run(t, map[string]string{
		"internal/news/adapters/inbound/problem.go": `package inbound

import "log/slog"

func refuse(log *slog.Logger, cause error) {
	attrs := []any{slog.Int("status", 400)}
	attrs = append(attrs, slog.String("cause", cause.Error()))
	log.Warn("refused", attrs...)
}
`,
	})
	assertRule(t, found, "log-cause")
}

func TestLogCauseRuleIsQuietOnARenderedCause(t *testing.T) {
	found := run(t, map[string]string{
		"internal/news/adapters/inbound/problem.go": `package inbound

import (
	"errors"
	"log/slog"
)

func causeFor(err error) string { return "code" }

func refuse(log *slog.Logger, err, cause error) {
	log.Error("refused", slog.String("cause", causeFor(cause)), slog.Int("status", 400))
	log.Error("encoding failed", "cause", causeFor(err))
	if err.Error() == "" {
		_ = errors.New("not a log call")
	}
}
`,
		// Outside the configured layer, and in a test, the rule does not apply.
		"internal/news/adapters/outbound/store.go": `package outbound

import "log/slog"

func fail(log *slog.Logger, err error) { log.Error("store", slog.String("error", err.Error())) }
`,
		"internal/news/adapters/inbound/problem_test.go": `package inbound

import "log/slog"

func logIt(log *slog.Logger, err error) { log.Error("t", slog.String("error", err.Error())) }
`,
	})
	for _, f := range found {
		if f.rule == "log-cause" {
			t.Fatalf("rule fired on a compliant shape: %+v", f)
		}
	}
}
