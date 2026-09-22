package main

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"os/exec"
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
		"wasm":             {0x00, 'a', 's', 'm', 0x01, 0x00, 0x00, 0x00},
		"ar archive":       []byte("!<arch>\n/               "),
		"pe":               pePreamble(),
	}
	for name, magic := range cases {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			// No extension, which is what a Go build output looks like.
			if err := os.WriteFile(filepath.Join(root, "archcheck"), magic, 0o755); err != nil {
				t.Fatalf("write: %v", err)
			}
			found, err := FindCompiledBinaries(root, realPolicy(t))
			if err != nil {
				t.Fatalf("check: %v", err)
			}
			if len(found) != 1 || found[0] != "archcheck" {
				t.Fatalf("expected the executable to be refused, got %v", found)
			}
		})
	}
}

// pePreamble builds a minimal DOS header whose e_lfanew points at a real PE
// signature, which is what distinguishes an executable from prose beginning
// "MZ".
func pePreamble() []byte {
	b := make([]byte, 0x40+4)
	b[0], b[1] = 'M', 'Z'
	binary.LittleEndian.PutUint32(b[0x3c:0x40], 0x40)
	copy(b[0x40:], []byte{'P', 'E', 0x00, 0x00})
	return b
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
		// "MZ" is the ISO 3166 code for Mozambique. Matching the two-byte DOS
		// prefix refused every one of these as a compiled executable, with no
		// waiver available, because the inline repocheck:allow comment is read
		// per line by the content scanner and this rule runs outside it.
		"countries.csv": []byte("MZ,Mozambique,Maputo\nMX,Mexico,Mexico City\n"),
		"notes.md":      []byte("MZ is the country code we normalise to.\n"),
		"blob.txt":      []byte("MZkYXRhOmltYWdlL3BuZztiYXNlNjQ=\n"),
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(root, name), body, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	found, err := FindCompiledBinaries(root, realPolicy(t))
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if len(found) != 0 {
		t.Fatalf("legitimate content was refused: %v", found)
	}
}

// TestCompiledBinaryRuleReadsCommittedDirectories is the regression for the
// blind spot the first form of this rule had: it skipped every dot-directory by
// name, so .github/ and .claude/ — whose contents are committed source — were
// exempt, as was any nested vendor/ or node_modules/ that no .gitignore covered.
func TestCompiledBinaryRuleReadsCommittedDirectories(t *testing.T) {
	root := t.TempDir()
	elf := []byte{0x7f, 'E', 'L', 'F', 0x02, 0x01, 0x01, 0x00}
	for _, dir := range []string{".github/actions/verify", ".claude/hooks", "internal/thing/vendor", "web/node_modules"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(root, dir, "evcheck"), elf, 0o755); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	found, err := FindCompiledBinaries(root, realPolicy(t))
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if len(found) != 4 {
		t.Fatalf("expected all four committable executables to be refused, got %v", found)
	}
}

// TestCompiledBinaryRuleSkipsGitInternals keeps the walk off git's own object
// store, which holds compressed objects the rule has no business reading.
func TestCompiledBinaryRuleSkipsGitInternals(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git", "objects"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "objects", "blob"), []byte{0x7f, 'E', 'L', 'F', 0x02}, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	found, err := FindCompiledBinaries(root, realPolicy(t))
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if len(found) != 0 {
		t.Fatalf(".git was scanned: %v", found)
	}
}

// TestCompiledBinaryRuleExemptsWhatGitIgnores is what makes building legal.
// The exemption is git's answer rather than a list of directory names, so a
// build output under an ignored path is left alone and one anywhere else is not.
func TestCompiledBinaryRuleExemptsWhatGitIgnores(t *testing.T) {
	root := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("git unavailable: %v: %s", err, out)
		}
	}
	run("init", "-q")
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("build/\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	elf := []byte{0x7f, 'E', 'L', 'F', 0x02, 0x01, 0x01, 0x00}
	if err := os.MkdirAll(filepath.Join(root, "build"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "build", "bootstrap"), elf, 0o755); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "committable"), elf, 0o755); err != nil {
		t.Fatalf("write: %v", err)
	}
	found, err := CheckNoCompiledBinaries(root, realPolicy(t))
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if len(found) != 1 || found[0] != "committable" {
		t.Fatalf("expected only the committable executable, got %v", found)
	}
}

// TestCompiledBinaryRuleSurvivesAwkwardFiles keeps an accident from turning the
// build red or hanging it. None of these is an executable and none may panic.
func TestCompiledBinaryRuleSurvivesAwkwardFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "target"), []byte("plain text\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.Symlink(filepath.Join(root, "target"), filepath.Join(root, "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.Symlink(filepath.Join(root, "nowhere"), filepath.Join(root, "broken")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	for name, body := range map[string][]byte{
		"one-byte":   {0x7f},
		"three-byte": {0x7f, 'E', 'L'},
		"zero":       {},
	} {
		if err := os.WriteFile(filepath.Join(root, name), body, 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	found, err := FindCompiledBinaries(root, realPolicy(t))
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if len(found) != 0 {
		t.Fatalf("awkward files were refused: %v", found)
	}
}

// TestAnExecutableBehindATextHeaderIsRefused closes N-39.
//
// The compiled-binary rule reads leading bytes, so a payload with a text
// header walks past it: a 31-byte shebang hid a 7.2 MB arm64 ELF from every
// gate in this repository. Reading further does not fix it, because a script
// may legitimately contain anything. What fixes it is the property this
// repository actually has — every committed file is text a reviewer can read —
// stated and enforced.
func TestAnExecutableBehindATextHeaderIsRefused(t *testing.T) {
	elf := append([]byte{0x7f, 'E', 'L', 'F', 0x02, 0x01, 0x01, 0x00}, make([]byte, 64)...)

	t.Run("a shebang with a payload behind it", func(t *testing.T) {
		root := t.TempDir()
		smuggler := append([]byte("#!/bin/sh\n# helper\nexit 0\n"), elf...)
		if err := os.WriteFile(filepath.Join(root, "helper.sh"), smuggler, 0o755); err != nil {
			t.Fatalf("write: %v", err)
		}
		found, err := FindNonTextFiles(root, realPolicy(t))
		if err != nil {
			t.Fatalf("check: %v", err)
		}
		if len(found) != 1 || found[0] != "helper.sh" {
			t.Fatalf("an executable behind a text header was accepted, got %v", found)
		}
	})

	t.Run("any text header, not just a shebang", func(t *testing.T) {
		root := t.TempDir()
		for name, header := range map[string]string{
			"notes.md":   "# Notes\n\nNothing to see.\n",
			"data.json":  "{\"ok\": true}\n",
			"config.yml": "ok: true\n",
		} {
			if err := os.WriteFile(filepath.Join(root, name), append([]byte(header), elf...), 0o644); err != nil {
				t.Fatalf("write %s: %v", name, err)
			}
		}
		found, err := FindNonTextFiles(root, realPolicy(t))
		if err != nil {
			t.Fatalf("check: %v", err)
		}
		if len(found) != 3 {
			t.Fatalf("expected all three smuggled payloads refused, got %v", found)
		}
	})

	t.Run("real text is left alone, including every alphabet", func(t *testing.T) {
		root := t.TempDir()
		files := map[string]string{
			"README.md":    "# Title\n\nProse with an em dash — and a curly quote's apostrophe.\n",
			"main.go":      "package main\n\nfunc main() {}\n",
			"diagram.svg":  "<svg xmlns=\"http://www.w3.org/2000/svg\"><text>ok</text></svg>\n",
			"turkish.md":   "Şarj istasyonu, İzmir, ğüöçı — EPDK.\n",
			"greek.md":     "Διαχείριση καταλόγου\n",
			"emoji.md":     "Status: ✅ shipped 🚀\n",
			"empty.md":     "",
			"one-byte.txt": "x",
			"script.sh":    "#!/bin/sh\nexec make verify\n",
		}
		for name, body := range files {
			if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
				t.Fatalf("write %s: %v", name, err)
			}
		}
		found, err := FindNonTextFiles(root, realPolicy(t))
		if err != nil {
			t.Fatalf("check: %v", err)
		}
		if len(found) != 0 {
			t.Fatalf("legitimate text was refused: %v", found)
		}
	})

	t.Run("a bare executable is reported as a compiled binary, not merely as non-text", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "archcheck"), elf, 0o755); err != nil {
			t.Fatalf("write: %v", err)
		}
		nonText, err := FindNonTextFiles(root, realPolicy(t))
		if err != nil {
			t.Fatalf("check: %v", err)
		}
		if len(nonText) != 0 {
			t.Fatalf("a build output should be reported by compiled-binary alone, got %v", nonText)
		}
		binaries, err := FindCompiledBinaries(root, realPolicy(t))
		if err != nil {
			t.Fatalf("check: %v", err)
		}
		if len(binaries) != 1 {
			t.Fatalf("compiled-binary did not report it: %v", binaries)
		}
	})

	t.Run("a named exception is honoured and nothing else is", func(t *testing.T) {
		root := t.TempDir()
		payload := append([]byte("# a legitimate binary one day\n"), elf...)
		for _, name := range []string{"allowed.bin", "other.bin"} {
			if err := os.WriteFile(filepath.Join(root, name), payload, 0o644); err != nil {
				t.Fatalf("write: %v", err)
			}
		}
		found, err := FindNonTextFiles(root, policyExcepting(t, "allowed.bin"))
		if err != nil {
			t.Fatalf("check: %v", err)
		}
		if len(found) != 1 || found[0] != "other.bin" {
			t.Fatalf("the exception list did not name exactly what it says, got %v", found)
		}
	})
}

// TestTheCompiledBinaryRuleConfirmsAGoEmittedPE closes N-48.
//
// isPE follows the DOS stub to the signature, but FindCompiledBinaries only
// ever read headerLength bytes, so a signature past byte 68 could not be
// reached — and every PE a Go toolchain emits puts it at 0x80. The file was
// then dropped by both rules: the non-text rule defers anything looksExecutable
// accepts to this one, and this one could not confirm it. pePreamble above put
// e_lfanew at 0x40 exactly, which is the one offset that fits, so the existing
// case passed while a real build output walked through.
func TestTheCompiledBinaryRuleConfirmsAGoEmittedPE(t *testing.T) {
	// goStylePE is what `GOOS=windows go build` produces: e_lfanew 0x80, well
	// past the header this rule reads.
	goStylePE := func() []byte {
		b := make([]byte, 0x200)
		b[0], b[1] = 'M', 'Z'
		binary.LittleEndian.PutUint32(b[0x3c:0x40], 0x80)
		copy(b[0x80:], []byte{'P', 'E', 0x00, 0x00})
		return b
	}

	t.Run("a signature past the header is still confirmed", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "tool.exe"), goStylePE(), 0o755); err != nil {
			t.Fatalf("write: %v", err)
		}
		found, err := FindCompiledBinaries(root, realPolicy(t))
		if err != nil {
			t.Fatalf("check: %v", err)
		}
		if len(found) != 1 || found[0] != "tool.exe" {
			t.Fatalf("a Go-emitted PE was accepted, got %v", found)
		}
	})

	t.Run("and the non-text rule still leaves it to this one", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "tool.exe"), goStylePE(), 0o755); err != nil {
			t.Fatalf("write: %v", err)
		}
		found, err := FindNonTextFiles(root, realPolicy(t))
		if err != nil {
			t.Fatalf("check: %v", err)
		}
		if len(found) != 0 {
			t.Fatalf("one file was put under two rules, got %v", found)
		}
	})

	t.Run("a signature the file does not reach is not a PE", func(t *testing.T) {
		root := t.TempDir()
		b := make([]byte, 0x80)
		b[0], b[1] = 'M', 'Z'
		binary.LittleEndian.PutUint32(b[0x3c:0x40], 0x4000)
		if err := os.WriteFile(filepath.Join(root, "truncated"), b, 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		found, err := FindCompiledBinaries(root, realPolicy(t))
		if err != nil {
			t.Fatalf("check: %v", err)
		}
		if len(found) != 0 {
			t.Fatalf("an unconfirmable offset was treated as a PE, got %v", found)
		}
	})

	t.Run("an offset that overflows a uint32 does not panic", func(t *testing.T) {
		// e_lfanew is a uint32 a crafted file chooses. `offset+4` in uint32
		// wraps to 3, which passes a length test and then slices [4294967295:3].
		// A guardrail that crashes on a file in the tree reports nothing at all.
		root := t.TempDir()
		b := make([]byte, 0x40+4)
		b[0], b[1] = 'M', 'Z'
		binary.LittleEndian.PutUint32(b[0x3c:0x40], 0xFFFFFFFF)
		if err := os.WriteFile(filepath.Join(root, "crafted"), b, 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		found, err := FindCompiledBinaries(root, realPolicy(t))
		if err != nil {
			t.Fatalf("check: %v", err)
		}
		if len(found) != 0 {
			t.Fatalf("a crafted offset was treated as a PE, got %v", found)
		}
		if isPE(b, realPolicy(t)) {
			t.Fatal("isPE confirmed a signature it never read")
		}
	})

	t.Run("prose beginning MZ is still left alone", func(t *testing.T) {
		root := t.TempDir()
		body := []byte("MZ is the country code we normalise to. " + strings.Repeat("Text. ", 40))
		if err := os.WriteFile(filepath.Join(root, "notes.md"), body, 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		found, err := FindCompiledBinaries(root, realPolicy(t))
		if err != nil {
			t.Fatalf("check: %v", err)
		}
		if len(found) != 0 {
			t.Fatalf("prose was refused, got %v", found)
		}
	})
}

// realPolicy loads the definition both this tool and scripts/verify_artifacts.py
// read. Tests use the committed file rather than a fixture on purpose: a policy
// this tool cannot load is a failure of the suite, not of one case, and a
// fixture would let the real one rot unnoticed.
func realPolicy(t *testing.T) contentPolicy {
	t.Helper()
	policy, err := loadContentPolicy(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("loading the committed-content policy: %v", err)
	}
	return policy
}

// policyFromFile loads a policy whose exception list is the given JSON entries,
// through the real loader, so a loader that dropped the list would be caught.
func policyFromFile(t *testing.T, entries ...string) contentPolicy {
	t.Helper()
	source, err := os.ReadFile(filepath.Join("..", "config", "committed-content.json"))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(source, &raw); err != nil {
		t.Fatalf("parse: %v", err)
	}
	raw["exceptions"] = json.RawMessage("[" + strings.Join(entries, ",") + "]")
	rewritten, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	root := t.TempDir()
	dir := filepath.Join(root, "tools", "config")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "committed-content.json"), rewritten, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	policy, err := loadContentPolicy(root)
	if err != nil {
		t.Fatalf("loading a policy with exceptions: %v", err)
	}
	return policy
}

// policyExcepting is the shared policy with one path allowed to hold something
// other than text, which is what an entry in the JSON's exceptions list does.
func policyExcepting(t *testing.T, paths ...string) contentPolicy {
	t.Helper()
	policy := realPolicy(t)
	policy.Exceptions = map[string]bool{}
	for _, path := range paths {
		policy.Exceptions[path] = true
	}
	return policy
}

// TestTheContentPolicyIsSharedRatherThanCopied is what closes N-47. The Go and
// Python gates cannot call each other — the artifact-integrity workflow
// installs no Go toolchain — so the only thing that keeps them from drifting is
// that neither holds these bytes privately.
func TestTheContentPolicyIsSharedRatherThanCopied(t *testing.T) {
	policy := realPolicy(t)
	if len(policy.Magic) == 0 {
		t.Fatal("the policy names no executable formats")
	}
	for _, magic := range policy.Magic {
		// Four bytes is the floor. Most of these begin with a byte no UTF-8
		// text can start with, but `!<arch>` does not, so length rather than
		// the leading byte is what keeps prose from matching.
		if len(magic) < 4 {
			t.Fatalf("magic %x is shorter than four bytes, so it can collide with prose", magic)
		}
	}
	if policy.LfanewOffset <= 0 || policy.LfanewLength <= 0 {
		t.Fatalf("the PE parameters are unusable: offset %d, length %d", policy.LfanewOffset, policy.LfanewLength)
	}
	if len(policy.DOSSignature) == 0 || len(policy.PESignature) == 0 {
		t.Fatal("the PE signatures are empty")
	}
}

// TestAnUnreadablePolicyIsLoudRatherThanPermissive keeps the shared file from
// becoming optional. Falling back to a built-in copy is exactly the private
// second definition this change removes, and a gate that quietly narrows itself
// when its rules go missing is worse than one that stops.
func TestAnUnreadablePolicyIsLoudRatherThanPermissive(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		if _, err := loadContentPolicy(t.TempDir()); err == nil {
			t.Fatal("a missing policy was accepted")
		}
	})
	for name, body := range map[string]string{
		"not json":                          "{",
		"no formats":                        `{"schemaVersion":1,"executableMagic":[],"portableExecutable":{"dosSignatureHex":"4d5a","lfanewOffset":60,"lfanewLength":4,"signatureHex":"50450000"},"exceptions":[]}`,
		"magic short enough to match prose": `{"schemaVersion":1,"executableMagic":[{"hex":"7f45"}],"portableExecutable":{"dosSignatureHex":"4d5a","lfanewOffset":60,"lfanewLength":4,"signatureHex":"50450000"},"exceptions":[]}`,
		"odd hex":                           `{"schemaVersion":1,"executableMagic":[{"hex":"7f454c4"}],"portableExecutable":{"dosSignatureHex":"4d5a","lfanewOffset":60,"lfanewLength":4,"signatureHex":"50450000"},"exceptions":[]}`,
		"unknown version":                   `{"schemaVersion":99,"executableMagic":[{"hex":"7f454c46"}],"portableExecutable":{"dosSignatureHex":"4d5a","lfanewOffset":60,"lfanewLength":4,"signatureHex":"50450000"},"exceptions":[]}`,
		"exception without a reason":        `{"schemaVersion":1,"executableMagic":[{"hex":"7f454c46"}],"portableExecutable":{"dosSignatureHex":"4d5a","lfanewOffset":60,"lfanewLength":4,"signatureHex":"50450000"},"exceptions":[{"path":"a.bin"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "tools", "config")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			if err := os.WriteFile(filepath.Join(dir, "committed-content.json"), []byte(body), 0o644); err != nil {
				t.Fatalf("write: %v", err)
			}
			if _, err := loadContentPolicy(root); err == nil {
				t.Fatalf("%s was accepted", name)
			}
		})
	}
}

// TestTheSharedPolicyDrivesTheRule proves the file is read rather than
// decorative: a format removed from it stops being refused, and one added to it
// starts being refused, with no code change either way.
func TestTheSharedPolicyDrivesTheRule(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "thing"), []byte("\x7fELF\x02\x01\x01\x00"), 0o755); err != nil {
		t.Fatalf("write: %v", err)
	}

	empty := contentPolicy{LfanewOffset: 60, LfanewLength: 4, DOSSignature: []byte("MZ"), PESignature: []byte{'P', 'E', 0, 0}}
	found, err := FindCompiledBinaries(root, empty)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if len(found) != 0 {
		t.Fatalf("a policy naming no formats still refused %v", found)
	}

	found, err = FindCompiledBinaries(root, realPolicy(t))
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if len(found) != 1 || found[0] != "thing" {
		t.Fatalf("the real policy did not refuse the ELF, got %v", found)
	}
}

// TestTheExceptionListComesFromTheSharedFile keeps the two gates' allowlists
// one list. Before this they were two empty lists that happened to agree.
func TestTheExceptionListComesFromTheSharedFile(t *testing.T) {
	policy := realPolicy(t)
	if len(policy.Exceptions) != 0 {
		t.Fatalf("the shipped exception list is not empty: %v", policy.Exceptions)
	}

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "odd.dat"), []byte{0x00, 0x01, 0x02}, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	found, err := FindNonTextFiles(root, policy)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if len(found) != 1 || found[0] != "odd.dat" {
		t.Fatalf("expected the non-text file to be refused, got %v", found)
	}

	// Loaded from a policy file rather than set on the struct, so this covers
	// the loader reading the list as well as the rule honouring it.
	policy = policyFromFile(t, `{"path":"odd.dat","reason":"the test needs one"}`)
	found, err = FindNonTextFiles(root, policy)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if len(found) != 0 {
		t.Fatalf("an exception from the shared file was not honoured, got %v", found)
	}

	// An exception never admits a build output: the compiled-binary rule
	// answers first and does not consult the list at all.
	if err := os.WriteFile(filepath.Join(root, "odd.dat"), []byte("\x7fELF\x02\x01\x01\x00"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	binaries, err := FindCompiledBinaries(root, policy)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if len(binaries) != 1 || binaries[0] != "odd.dat" {
		t.Fatalf("an exception admitted a compiled executable, got %v", binaries)
	}
}
