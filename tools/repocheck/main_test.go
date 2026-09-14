package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// exampleAWSKey is AWS's documentation example key, assembled at run time.
// Written as one literal it would be indistinguishable from a live credential
// to every scanner that reads this file, including the repository integrity
// check, so the guardrail's own negative fixture would trip the guardrail.
var exampleAWSKey = "AKIA" + "IOSFODNN7EXAMPLE"

func scanContent(t *testing.T, name, body string) []finding {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	found, err := scan(root)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	return found
}

func TestHygieneRulesFire(t *testing.T) {
	cases := map[string]struct {
		body string
		rule string
	}{
		"jwt literal": {
			"package main\n\nconst t = \"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dBjftJeZ4CVPmB92K27uhbUJU1p1r_wW1gFWFOEjXk\"\n", // repocheck:allow jwt-literal -- the guardrail's own negative fixture
			"jwt-literal",
		},
		"aws access key": {
			"package main\n\nconst k = \"" + exampleAWSKey + "\"\n",
			"aws-key",
		},
		"secret assignment": {
			"package main\n\nvar password = \"hunter2hunter2hunter2\"\n",
			"secret-literal",
		},
		"developer home path": {
			"# Build\n\nRun /home/someone/go/bin/thing\n", // repocheck:allow absolute-home-path -- the guardrail's own negative fixture
			"absolute-home-path",
		},
		"external email": {
			"# Contact\n\nWrite to someone@realcompany.io\n", // repocheck:allow external-email -- the guardrail's own negative fixture
			"external-email",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ext := ".go"
			if strings.Contains(tc.body, "# ") {
				ext = ".md"
			}
			found := scanContent(t, "sample"+ext, tc.body)
			for _, f := range found {
				if f.rule == tc.rule {
					if strings.Contains(f.detail, "AKIA") || strings.Contains(f.detail, "hunter2") || strings.Contains(f.detail, "eyJ") {
						t.Errorf("the finding quotes the secret back: %q", f.detail)
					}
					return
				}
			}
			t.Fatalf("rule %q did not fire; got %v", tc.rule, found)
		})
	}
}

func TestDocumentationAddressesAndOrdinaryCodeAreClean(t *testing.T) {
	found := scanContent(t, "readme.md",
		"Contact ops@example.com or noreply@example.org. Endpoint: https://tenant-admission.example.com/v1/admit\n")
	if len(found) != 0 {
		t.Fatalf("clean documentation produced findings: %v", found)
	}
}

// The waiver is deliberate and narrow: it names one rule and carries a reason.
func TestInlineWaiverAppliesOnlyToTheRuleItNames(t *testing.T) {
	body := "package main\n\nconst k = \"" + exampleAWSKey + "\" // repocheck:allow aws-key -- documented example key\n"
	if found := scanContent(t, "sample.go", body); len(found) != 0 {
		t.Errorf("a waived line still reported: %v", found)
	}

	wrongRule := "package main\n\nconst k = \"" + exampleAWSKey + "\" // repocheck:allow jwt-literal -- wrong rule\n"
	if found := scanContent(t, "sample.go", wrongRule); len(found) == 0 {
		t.Error("a waiver for a different rule suppressed the finding")
	}

	noReason := "package main\n\nconst k = \"" + exampleAWSKey + "\" // repocheck:allow aws-key\n"
	if found := scanContent(t, "sample.go", noReason); len(found) == 0 {
		t.Error("a waiver with no justification was honoured")
	}
}

// The home-path rule looks for a filesystem path on one developer's machine.
// A remote URL whose path happens to contain a /users/ segment is not one, and
// an API catalogue that documents such an endpoint must not be told to rewrite
// it. What the rule must keep catching is a home path that really is a home
// path, including one written as a file: URL, which is a path to one machine
// however it is spelled.
func TestHomePathRuleDistinguishesURLsFromFilesystemPaths(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		body string
		want bool
	}{
		"a remote endpoint with a users segment": {
			"# API\n\nGET https://api.example.com/2/users/by/username/:handle\n", false,
		},
		"a remote endpoint with a home segment": {
			"# API\n\nGET https://api.example.com/home/someone/feed\n", false,
		},
		"a developer's home directory": {
			"# Build\n\nRun /home/someone/go/bin/thing\n", true, // repocheck:allow absolute-home-path -- the guardrail's own negative fixture
		},
		"a home directory written as a file URL": {
			"# Build\n\nOpen file:///home/someone/out/report.html\n", true, // repocheck:allow absolute-home-path -- the guardrail's own negative fixture
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var got bool
			for _, f := range scanContent(t, "sample.md", tc.body) {
				if f.rule == "absolute-home-path" {
					got = true
				}
			}
			if got != tc.want {
				t.Fatalf("absolute-home-path: want %v, got %v", tc.want, got)
			}
		})
	}
}

// The branch standard lists the prefixes the repository actually uses. An
// agent working under the Claude Code integration pushes to claude/<slug>, and
// CI reads the head ref through repocheck before it reaches any content — so a
// prefix missing from this list fails the build for a reason that has nothing
// to do with the change under review.
func TestBranchStandardAdmitsTheAgentPrefixes(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{
		"main":                     true,
		"claude/sharp-cerf-luemdj": true,
		"codex/add-the-scope-rule": true,
		"feature/workflow-ops":     true,
		"docs/package-review":      true,
		"master":                   false,
		"develop":                  false,
		"Claude/Sharp-Cerf":        false,
		"nosuchprefix/some-change": false,
		"claude/":                  false,
	}
	for name, want := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := CheckBranchName(name) == nil
			if got != want {
				t.Fatalf("branch %q: want accepted=%v, got %v", name, want, got)
			}
		})
	}
}
