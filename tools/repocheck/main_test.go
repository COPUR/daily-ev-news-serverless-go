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
