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

// TestCompiledBinariesAreRefused pins the rule that caught the four executables
// the consolidation found at the repository root. Each fixture is written by
// magic bytes rather than by name, because a compiled binary has no extension
// and the name is exactly what the earlier scanner trusted.
func TestCompiledBinariesAreRefused(t *testing.T) {
	cases := map[string][]byte{
		"elf":              {0x7f, 'E', 'L', 'F', 0x02, 0x01, 0x01, 0x00},
		"mach-o 64 le":     {0xcf, 0xfa, 0xed, 0xfe, 0x0c, 0x00, 0x00, 0x01},
		"mach-o 32 le":     {0xce, 0xfa, 0xed, 0xfe, 0x07, 0x00, 0x00, 0x00},
		"mach-o 64 be":     {0xfe, 0xed, 0xfa, 0xcf, 0x00, 0x00, 0x00, 0x0c},
		"mach-o 32 be":     {0xfe, 0xed, 0xfa, 0xce, 0x00, 0x00, 0x00, 0x07},
		"mach-o universal": {0xca, 0xfe, 0xba, 0xbe, 0x00, 0x00, 0x00, 0x02},
		"pe":               {'M', 'Z', 0x90, 0x00, 0x03, 0x00, 0x00, 0x00},
	}
	for name, magic := range cases {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			// No extension, which is what a Go build output looks like.
			if err := os.WriteFile(filepath.Join(root, "archcheck"), magic, 0o755); err != nil {
				t.Fatalf("write: %v", err)
			}
			found, err := CheckNoCompiledBinaries(root)
			if err != nil {
				t.Fatalf("check: %v", err)
			}
			if len(found) != 1 || found[0] != "archcheck" {
				t.Fatalf("expected the executable to be refused, got %v", found)
			}
		})
	}
}

// TestCompiledBinaryRuleLeavesContentAlone keeps the rule narrow. A rule that
// flagged legitimate content is one a reviewer learns to skip, and skipping is
// how the four binaries survived the checks that were already here.
func TestCompiledBinaryRuleLeavesContentAlone(t *testing.T) {
	root := t.TempDir()
	files := map[string][]byte{
		"README.md":     []byte("# Title\n\nProse.\n"),
		"main.go":       []byte("package main\n\nfunc main() {}\n"),
		"diagram.svg":   []byte("<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>\n"),
		"logo.png":      {0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a},
		"photo.jpg":     {0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F'},
		"archive.zip":   {'P', 'K', 0x03, 0x04, 0x14, 0x00, 0x00, 0x00},
		"font.woff2":    {'w', 'O', 'F', '2', 0x00, 0x01, 0x00, 0x00},
		"empty":         {},
		"two-bytes.txt": []byte("hi"),
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(root, name), body, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	found, err := CheckNoCompiledBinaries(root)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if len(found) != 0 {
		t.Fatalf("legitimate content was refused: %v", found)
	}
}

// TestCompiledBinaryRuleSkipsBuildOutput keeps build/ usable. The rule refuses
// an executable somewhere it would be committed, not the act of building one.
func TestCompiledBinaryRuleSkipsBuildOutput(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"build", "vendor", "node_modules", ".git"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(root, dir, "bootstrap"), []byte{0x7f, 'E', 'L', 'F', 0x02}, 0o755); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	found, err := CheckNoCompiledBinaries(root)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if len(found) != 0 {
		t.Fatalf("ignored directories were scanned: %v", found)
	}
}
