package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// ADR-0003 clause 2, DKB-02: a key spelled by hand outside the key grammar is
// refused. Each case is a shape one of the six contexts actually used.
func TestKeyLiteralsAreRefusedInShippedCode(t *testing.T) {
	cases := map[string]map[string]string{
		"a tenant prefix": {
			"internal/news/adapters/outbound/keys.go": "package outbound\n\nconst partition = \"TENANT#\"\n",
		},
		"a platform partition": {
			"internal/news/adapters/outbound/keys.go": "package outbound\n\nconst sources = \"PLATFORM#SOURCE\"\n",
		},
		"a suffix appended to the scope": {
			"internal/news/adapters/outbound/keys.go": "package outbound\n\nconst outbox = \"#OUTBOX\"\n",
		},
		"a sort key prefix": {
			"internal/news/adapters/outbound/keys.go": "package outbound\n\nconst article = \"ARTICLE#\"\n",
		},
		"a format string": {
			"internal/news/adapters/outbound/keys.go": "package outbound\n\nimport \"fmt\"\n\nfunc seq(n int) string { return fmt.Sprintf(\"SEQ#%020d#%s\", n, \"x\") }\n",
		},
		"a literal concatenation": {
			"internal/news/adapters/outbound/keys.go": "package outbound\n\nconst partition = \"TEN\" + \"ANT\" + \"#x\"\n",
		},
		"a segment inside an expression": {
			"internal/news/adapters/outbound/keys.go": "package outbound\n\nfunc key(scope, id string) string { return scope + \"#RAWITEM#\" + id }\n",
		},
		"a composition root": {
			"cmd/news-api/main.go": "package main\n\nfunc main() { _ = \"#STATE#\" }\n",
		},
		"an application package": {
			"internal/news/application/service.go": "package application\n\nconst k = \"RUN#\"\n",
		},
		"a tool": {
			"tools/seed/main.go": "package main\n\nfunc main() { _ = \"PLATFORM#DUE\" }\n",
		},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			assertRule(t, run(t, files), "key-literal")
		})
	}
}

func TestKeyLiteralsOneFindingPerSpelling(t *testing.T) {
	found := run(t, map[string]string{
		"internal/news/adapters/outbound/keys.go": "package outbound\n\nconst k = (\"TENANT#\" + \"a\") + \"#OUTBOX\"\n",
	})
	count := 0
	for _, f := range found {
		if f.rule == "key-literal" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("a folded concatenation should be one finding, got %d: %v", count, summarise(found))
	}
}

// The renderer, the kernel's DataScope rendering and every test may spell a
// key; ordinary uses of '#' are not keys.
func TestKeyLiteralsAreAllowedWhereTheyBelong(t *testing.T) {
	found := run(t, map[string]string{
		"internal/platform/keygrammar/partition.go":  "package keygrammar\n\nconst tenant = \"TENANT\" + \"#\"\nconst p = \"PLATFORM#\"\n",
		"internal/sharedkernel/scope.go":             "package sharedkernel\n\nconst prefix = \"TENANT#\"\n",
		"internal/news/adapters/outbound/db_test.go": "package outbound\n\nconst golden = \"TENANT#tnt_x#ARTICLE#art_1\"\n",
		"internal/news/adapters/outbound/db.go": `package outbound

import "strings"

const (
	sep      = "#"
	fragment = "a#b"
	anchor   = "?#"
	lang     = "C#"
	issue    = "issue #42"
	lower    = "tenant#x"
	digits   = "#1"
)

func key(a, b string) string { return a + "#" + b }

func unsafe(p string) bool { return strings.ContainsAny(p, "/?#") }
`,
	})
	assertQuiet(t, found, "key-literal")
	assertQuiet(t, found, "key-literal-exemption-stale")
}

// A subpackage of an exempt package is not exempt: the exemption names the
// renderer, not a directory tree to hide keys in.
func TestKeyLiteralExemptPackagesAreExact(t *testing.T) {
	found := run(t, map[string]string{
		"internal/platform/keygrammar/extra/k.go": "package extra\n\nconst k = \"TENANT#\"\n",
	})
	assertRule(t, found, "key-literal")
}

func withPendingMigration(t *testing.T, entries ...keyLiteralExemption) rules {
	t.Helper()
	cfg := loadRealRules(t)
	cfg.KeyLiterals.PendingMigration = entries
	return cfg
}

func checkWith(t *testing.T, cfg rules, files map[string]string) []finding {
	t.Helper()
	root := fixture(t, files)
	writeRules(t, root, cfg)
	found, err := check(root, cfg)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	return found
}

func TestKeyLiteralPendingMigrationIsPerPathAndShrinks(t *testing.T) {
	legacy := "package outbound\n\nconst outbox = \"#OUTBOX\"\n"
	entry := keyLiteralExemption{Path: "internal/news/adapters/outbound", RemovedBy: []string{"DKP-99"}, Reason: "fixture"}

	t.Run("the named package is exempt and its neighbour is not", func(t *testing.T) {
		found := checkWith(t, withPendingMigration(t, entry), map[string]string{
			"internal/news/adapters/outbound/keys.go":  legacy,
			"internal/media/adapters/outbound/keys.go": legacy,
		})
		for _, f := range found {
			if f.rule == "key-literal" && strings.HasPrefix(f.file, "internal/news/") {
				t.Errorf("an exempt package was flagged: %s", f.file)
			}
		}
		assertRule(t, found, "key-literal")
		assertQuiet(t, found, "key-literal-exemption-stale")
	})

	t.Run("an exemption may name one file", func(t *testing.T) {
		file := keyLiteralExemption{Path: "internal/news/adapters/outbound/outbox.go", RemovedBy: []string{"DKP-99"}, Reason: "fixture"}
		found := checkWith(t, withPendingMigration(t, file), map[string]string{
			"internal/news/adapters/outbound/outbox.go": legacy,
			"internal/news/adapters/outbound/keys.go":   "package outbound\n\nconst k = \"ARTICLE#\"\n",
		})
		for _, f := range found {
			if f.rule == "key-literal" && f.file != "internal/news/adapters/outbound/keys.go" {
				t.Errorf("the exempt file was flagged: %s", f.file)
			}
		}
		assertRule(t, found, "key-literal")
	})

	t.Run("an exemption that no longer covers a literal is stale", func(t *testing.T) {
		found := checkWith(t, withPendingMigration(t, entry), map[string]string{
			"internal/news/adapters/outbound/keys.go": "package outbound\n\nconst ok = \"migrated\"\n",
		})
		assertRule(t, found, "key-literal-exemption-stale")
	})

	t.Run("an exemption for a path that is not in the tree is left to the real-tree test", func(t *testing.T) {
		found := checkWith(t, withPendingMigration(t, entry), map[string]string{
			"internal/other/adapters/outbound/keys.go": "package outbound\n",
		})
		assertQuiet(t, found, "key-literal-exemption-stale")
	})

	t.Run("an exemption without its slice or reason is a configuration error", func(t *testing.T) {
		for _, bad := range []keyLiteralExemption{
			{Path: "internal/news/adapters/outbound", Reason: "no slice"},
			{Path: "internal/news/adapters/outbound", RemovedBy: []string{"DKP-99"}},
			{RemovedBy: []string{"DKP-99"}, Reason: "no path"},
		} {
			cfg := withPendingMigration(t, bad)
			root := fixture(t, map[string]string{"internal/news/adapters/outbound/keys.go": legacy})
			if _, err := check(root, cfg); err == nil {
				t.Errorf("an incomplete exemption %+v was accepted", bad)
			}
		}
	})

	t.Run("an invalid segment pattern is a configuration error", func(t *testing.T) {
		cfg := loadRealRules(t)
		cfg.KeyLiterals.SegmentPattern = "["
		root := fixture(t, map[string]string{"internal/news/adapters/outbound/keys.go": legacy})
		if _, err := check(root, cfg); err == nil {
			t.Error("an invalid segment pattern was accepted")
		}
	})
}

// The real configuration against the real tree: the rule is clean, every
// exemption names a path that exists and still holds a key literal, and each
// names the plan slices that remove it. A deleted package cannot leave an
// inert entry behind.
func TestTheRealTreeHonoursTheKeyLiteralRule(t *testing.T) {
	root := filepath.Join("..", "..")
	raw, err := os.ReadFile(filepath.Join(root, "tools", "config", "architecture-boundaries.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg rules
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.KeyLiterals.Literals) == 0 || cfg.KeyLiterals.SegmentPattern == "" || cfg.KeyLiterals.Reason == "" {
		t.Fatal("the keyLiterals rule is not configured")
	}
	slice := regexp.MustCompile(`^DKP-\d{2}$`)
	for _, entry := range cfg.KeyLiterals.PendingMigration {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(entry.Path))); err != nil {
			t.Errorf("the exemption for %s names a path that does not exist", entry.Path)
		}
		for _, s := range entry.RemovedBy {
			if !slice.MatchString(s) {
				t.Errorf("the exemption for %s names %q, which is not a data key design plan slice", entry.Path, s)
			}
		}
	}
	found, err := check(root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range found {
		if strings.HasPrefix(f.rule, "key-literal") {
			t.Errorf("%s:%d [%s] %s", f.file, f.line, f.rule, f.detail)
		}
	}
}
