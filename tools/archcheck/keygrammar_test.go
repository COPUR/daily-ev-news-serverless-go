package main

import (
	"strings"
	"testing"
)

const kernelFile = "package sharedkernel\n\ntype DataScope struct{}\n\nfunc (DataScope) String() string { return \"\" }\n\nfunc PlatformScope() DataScope { return DataScope{} }\n"

func kernelImport() string { return "import sk \"" + testModule + "/internal/sharedkernel\"\n\n" }

func countRule(found []finding, rule string) int {
	n := 0
	for _, f := range found {
		if f.rule == rule {
			n++
		}
	}
	return n
}

func TestKeyGrammarFiresOnAHandBuiltKey(t *testing.T) {
	for name, body := range map[string]string{
		"tenant prefix literal": "package outbound\n\nconst pk = \"TENANT#\"\n",
		"platform key literal":  "package outbound\n\nconst pk = \"PLATFORM#SOURCE\"\n",
		"scope parameter": "package outbound\n\n" + kernelImport() +
			"func PK(scope sk.DataScope) string { return scope.String() + \"#OUTBOX\" }\n",
		"scope pointer parameter": "package outbound\n\n" + kernelImport() +
			"func PK(scope *sk.DataScope) string { return scope.String() }\n",
		"scope struct field": "package outbound\n\n" + kernelImport() +
			"type repo struct{ scope sk.DataScope }\n\nfunc (r repo) pk() string { return r.scope.String() }\n",
		"scope variable": "package outbound\n\n" + kernelImport() +
			"func pk() string {\n\tvar s sk.DataScope\n\treturn (s).String()\n}\n",
		"scope constructor": "package outbound\n\n" + kernelImport() +
			"func pk() string { return sk.PlatformScope().String() }\n",
	} {
		t.Run(name, func(t *testing.T) {
			found := run(t, map[string]string{
				"internal/sharedkernel/scope.go":          kernelFile,
				"internal/news/adapters/outbound/keys.go": body,
			})
			assertRule(t, found, "key-grammar")
		})
	}
}

// A literal is a literal in every layer; the DataScope.String() shape is an
// outbound-adapter rule, because rendering a scope for a log line or a problem
// response is legitimate elsewhere.
func TestKeyGrammarLiteralRuleCoversEveryLayer(t *testing.T) {
	found := run(t, map[string]string{
		"internal/news/application/service.go": "package application\n\nconst pk = \"TENANT#x\"\n",
		"cmd/news-api/main.go":                 "package main\n\nconst pk = \"PLATFORM#x\"\n\nfunc main() {}\n",
	})
	if got := countRule(found, "key-grammar"); got != 2 {
		t.Fatalf("key-grammar fired %d times, want 2; findings %v", got, summarise(found))
	}
}

func TestKeyGrammarIsQuietWhereKeysMayBeSpelled(t *testing.T) {
	found := run(t, map[string]string{
		"internal/sharedkernel/scope.go":               kernelFile + "\nconst tenantPrefix = \"TENANT#\"\n",
		"internal/sharedkernel/tenanttest/paired.go":   "package tenanttest\n\nconst want = \"TENANT#x\"\n",
		"internal/platform/keygrammar/keys.go":         "package keygrammar\n\nconst p = \"PLATFORM#\"\n",
		"internal/news/adapters/outbound/keys_test.go": "package outbound\n\nconst want = \"TENANT#x#ARTICLE#y\"\n",
		"internal/news/adapters/inbound/problem.go": "package inbound\n\n" + kernelImport() +
			"func attr(scope sk.DataScope) string { return scope.String() }\n",
		"internal/news/adapters/outbound/other.go": "package outbound\n\ntype name string\n\nfunc (n name) String() string { return string(n) }\n\nfunc label(n name) string { return n.String() }\n",
	})
	for _, f := range found {
		if strings.HasPrefix(f.rule, "key-grammar") {
			t.Errorf("%s fired in %s: %s", f.rule, f.file, f.detail)
		}
	}
}

func TestKeyGrammarWithholdsFindingsForAPendingContext(t *testing.T) {
	cfg := loadRealRules(t)
	pending := map[string]bool{}
	for _, p := range cfg.KeyGrammar.PendingContexts {
		if p.Reason == "" {
			t.Errorf("pending context %q has no reason", p.Context)
		}
		pending[p.Context] = true
	}
	if !pending["content"] {
		t.Skip("content has been migrated; this test needs a pending context to exercise")
	}
	found := run(t, map[string]string{
		"internal/sharedkernel/scope.go": kernelFile,
		"internal/content/adapters/outbound/keys.go": "package outbound\n\n" + kernelImport() +
			"func PK(scope sk.DataScope) string { return scope.String() }\n",
	})
	for _, f := range found {
		if strings.HasPrefix(f.rule, "key-grammar") {
			t.Errorf("%s fired for a pending context: %s", f.rule, f.detail)
		}
	}
}

// The list only shrinks: a pending context whose adapter no longer builds a
// key by hand must be removed, and saying so is the analyzer's job.
func TestKeyGrammarReportsAStalePendingContext(t *testing.T) {
	found := run(t, map[string]string{
		"internal/content/adapters/outbound/keys.go": "package outbound\n\nfunc PK() string { return \"\" }\n",
	})
	assertRule(t, found, "key-grammar-stale")
	for _, f := range found {
		if f.rule == "key-grammar-stale" && !strings.Contains(f.detail, `"content"`) {
			t.Errorf("stale finding names the wrong context: %s", f.detail)
		}
	}
}

// A pending context with no outbound adapter in the scanned tree says nothing
// about whether it was migrated, so it is not reported.
func TestKeyGrammarIgnoresAPendingContextThatIsAbsent(t *testing.T) {
	found := run(t, map[string]string{
		"internal/content/application/service.go": "package application\n",
	})
	if n := countRule(found, "key-grammar-stale"); n != 0 {
		t.Fatalf("key-grammar-stale fired %d times for an absent adapter", n)
	}
}

// A context that is not listed, which includes every new one, is enforced from
// its first line even though other contexts are still pending.
func TestKeyGrammarEnforcesAContextThatIsNotPending(t *testing.T) {
	found := run(t, map[string]string{
		"internal/sharedkernel/scope.go": kernelFile,
		"internal/content/adapters/outbound/keys.go": "package outbound\n\n" + kernelImport() +
			"func PK(scope sk.DataScope) string { return scope.String() }\n",
		"internal/billing/adapters/outbound/keys.go": "package outbound\n\n" + kernelImport() +
			"func PK(scope sk.DataScope) string { return scope.String() }\n",
	})
	if got := countRule(found, "key-grammar"); got != 1 {
		t.Fatalf("key-grammar fired %d times, want 1 (billing only); findings %v", got, summarise(found))
	}
}
