// Command repocheck enforces repository hygiene: no secret-shaped literals, no
// absolute developer paths, no real contact addresses, no committed compiled
// binaries and nothing else that is not text, no untracked file sync duplicates,
// a branch name that says what the change carries, and no dependency
// outside the inventory. Formatting is not checked here; `make fmt-check` runs
// gofmt as its own gate.
//
// It reads only the working tree and needs no network and no cloud credential.
package main

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type finding struct {
	file   string
	line   int
	rule   string
	detail string
	reason string
}

var (
	// A token with two dots and three long segments is a JWT whatever it is
	// called; one committed once is one rotated forever.
	jwtLike = regexp.MustCompile(`\b[A-Za-z0-9_-]{16,}\.[A-Za-z0-9_-]{16,}\.[A-Za-z0-9_-]{16,}\b`)
	// An assignment of a long opaque value to a secret-shaped name.
	secretAssign = regexp.MustCompile(`(?i)\b(secret|password|passwd|api[_-]?key|access[_-]?key|private[_-]?key|token)\b\s*[:=]\s*["'][A-Za-z0-9/+=_.-]{12,}["']`)
	// Someone's laptop. A path like this means the build is not reproducible.
	homePath = regexp.MustCompile(`(?i)/(Users|home)/[a-z][a-z0-9._-]*/`)

	// remoteURL matches an http(s) URL so the home-path rule can ignore its
	// path. A remote endpoint may legitimately have a /users/ or /home/
	// segment — an API catalogue that documents one is not naming anybody's
	// machine. file: URLs are deliberately not matched: a file URL into a
	// home directory is a path to one machine however it is spelled.
	remoteURL = regexp.MustCompile(`(?i)\bhttps?://\S+`)
	emailish  = regexp.MustCompile(`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b`)
	awsKey    = regexp.MustCompile(`\b(AKIA|ASIA)[0-9A-Z]{16}\b`)
	// A forge or chat token, and a signed URL. All three are bearer material.
	forgeToken = regexp.MustCompile(`\b(gh[pousr]_[A-Za-z0-9]{30,}|xox[baprs]-[A-Za-z0-9-]{20,})\b`)
	signedURL  = regexp.MustCompile(`X-Amz-Signature=[0-9a-f]{16,}`)

	// An inline waiver, used by the guardrails' own negative fixtures and by the
	// rare line that genuinely has to look like the thing being banned. It names
	// the rule and must carry a justification on the same line, so the reviewer
	// sees the reason at the site instead of in a config file somewhere else.
	allowPragma = regexp.MustCompile(`repocheck:allow\s+([a-z-]+)\s+--\s+\S+`)
)

// waivedRules returns the rules this line waives. A line may waive more than
// one, and each waiver names its rule and carries a justification.
func waivedRules(line string) map[string]bool {
	matches := allowPragma.FindAllStringSubmatch(line, -1)
	if matches == nil {
		return nil
	}
	out := make(map[string]bool, len(matches))
	for _, m := range matches {
		out[m[1]] = true
	}
	return out
}

// Addresses that are reserved for documentation cannot reach anyone.
var allowedEmailHosts = []string{
	"example.com", "example.org", "example.net", "example.test",
	"localhost", "local", "invalid", "noreply.github.com",
}

var scannedExtensions = map[string]bool{
	".go": true, ".md": true, ".json": true, ".yaml": true, ".yml": true,
	".toml": true, ".sh": true, ".mk": true, ".tf": true, ".env": true,
}

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	findings, err := scan(root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "repocheck: %v\n", err)
		os.Exit(2)
	}

	// The branch standard and the dependency inventory are repository rules
	// rather than properties of a line, so they are checked separately and
	// reported in the same list.
	if name := branchName(root); name == "" {
		fmt.Println("repocheck: detached HEAD, branch naming not checked")
	} else if err := CheckBranchName(name); err != nil {
		findings = append(findings, finding{file: "HEAD", rule: "branch-name", detail: err.Error(),
			reason: "Development plan section 3.1: main is the only long-lived branch, and a branch name says which kind of change it carries."})
	}
	policy, err := loadContentPolicy(root)
	if err != nil {
		// No fallback. A built-in copy of these bytes is the second definition
		// this file exists to remove, and a gate that narrows itself when its
		// rules go missing is worse than one that stops.
		fmt.Fprintf(os.Stderr, "repocheck: %v\n", err)
		os.Exit(2)
	}
	binaries, err := CheckNoCompiledBinaries(root, policy)
	if err != nil {
		fmt.Fprintf(os.Stderr, "repocheck: %v\n", err)
		os.Exit(2)
	}
	for _, b := range binaries {
		findings = append(findings, finding{file: b, rule: "compiled-binary",
			detail: "this file is a compiled executable",
			reason: "A build output is platform-specific, stale the moment its source changes, and unreadable by review. It is built on demand by the Makefile and belongs in build/ or nowhere."})
	}
	nonText, err := CheckNoNonTextFiles(root, policy)
	if err != nil {
		fmt.Fprintf(os.Stderr, "repocheck: %v\n", err)
		os.Exit(2)
	}
	for _, f := range nonText {
		findings = append(findings, finding{file: f, rule: "non-text-file",
			detail: "this file is not text",
			reason: "Everything this repository commits is text a reviewer can read. Content that is not is either a build output, which belongs in build/ or nowhere, or something whose presence is a design question rather than a file."})
	}
	duplicates, err := CheckNoSyncDuplicates(root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "repocheck: %v\n", err)
		os.Exit(2)
	}
	for _, f := range duplicates {
		findings = append(findings, finding{file: f, rule: "sync-duplicate",
			detail: "this path is an untracked copy carrying a file sync tool's index",
			reason: "P-32: verification runs on a clean clone, and this file is in nobody's clone but this one. A duplicate of a .go file gives its directory a second package clause and `go build ./...` compiles nothing; a duplicate of a document is counted twice by every gate that walks the filesystem. Delete it — .gitignore would only hide it, since neither the Go loader nor a filesystem walk reads .gitignore."})
	}
	deps, err := CheckDependencies(root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "repocheck: %v\n", err)
		os.Exit(2)
	}
	for _, d := range deps {
		findings = append(findings, finding{file: "go.mod", rule: "dependency-inventory", detail: d,
			reason: "NFR-MNT-004: every module is admitted by a record naming its owner, the decision that admitted it, where it may be used and why the standard library is insufficient."})
	}
	if len(findings) == 0 {
		fmt.Println("repocheck: clean")
		return
	}
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].file != findings[j].file {
			return findings[i].file < findings[j].file
		}
		return findings[i].line < findings[j].line
	})
	for _, f := range findings {
		fmt.Printf("%s:%d: [%s] %s\n    reason: %s\n", f.file, f.line, f.rule, f.detail, f.reason)
	}
	fmt.Fprintf(os.Stderr, "\nrepocheck: %d finding(s)\n", len(findings))
	os.Exit(1)
}

// branchName resolves the branch under test: the CI head ref when there is
// one, otherwise the checked-out branch. A detached HEAD has no name.
func branchName(root string) string {
	if ref := os.Getenv("GITHUB_HEAD_REF"); ref != "" {
		return ref
	}
	out, err := exec.Command("git", "-C", root, "symbolic-ref", "--quiet", "--short", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// stripRemoteURLs blanks out http(s) URLs so a path-shaped rule sees only the
// parts of a line that could be a filesystem path.
func stripRemoteURLs(line string) string {
	return remoteURL.ReplaceAllString(line, " ")
}

func scan(root string) ([]finding, error) {
	var out []finding
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "build" || name == "vendor" || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !scannedExtensions[strings.ToLower(filepath.Ext(path))] {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)

		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(raw), "\n") {
			out = append(out, checkLine(rel, i+1, line)...)
		}
		return nil
	})
	return out, err
}

func checkLine(file string, number int, line string) []finding {
	var out []finding
	waived := waivedRules(line)
	add := func(rule, detail, reason string) {
		if waived[rule] {
			return
		}
		// The finding names the rule and the location, never the matched text:
		// a report that quotes a secret has published it a second time.
		out = append(out, finding{file: file, line: number, rule: rule, detail: detail, reason: reason})
	}

	if jwtLike.MatchString(line) {
		add("jwt-literal", "a JWT-shaped literal appears here",
			"P-20: secrets never travel in source. A token committed once is a token rotated forever, and an example is indistinguishable from a live one.")
	}
	if awsKey.MatchString(line) {
		add("aws-key", "an AWS access key id appears here",
			"P-20: credentials come from Secrets Manager or an execution role; exposure means rotation.")
	}
	if forgeToken.MatchString(line) {
		add("forge-token", "a GitHub or Slack token appears here",
			"P-20: a bearer token in source is live until it is revoked at the provider; deleting the line does not revoke it.")
	}
	if signedURL.MatchString(line) {
		add("signed-url", "a signed URL signature appears here",
			"P-17, P-20: a presigned URL is a capability. Committing one grants it to everyone who can read the repository until it expires.")
	}
	if secretAssign.MatchString(line) {
		add("secret-literal", "a secret-shaped name is assigned a long literal",
			"P-20: only names, paths and configuration keys belong in source — never values.")
	}
	if m := homePath.FindString(stripRemoteURLs(line)); m != "" {
		add("absolute-home-path", "an absolute path into a developer's home directory appears here",
			"P-32: verification runs on a clean clone. A path to one machine makes the build that person's build.")
	}
	for _, address := range emailish.FindAllString(line, -1) {
		host := address[strings.LastIndex(address, "@")+1:]
		if !allowedHost(host) {
			add("external-email", "an address outside the documentation domains appears here",
				"P-25: private by default. Reserved documentation domains cannot reach a person; a real address can.")
		}
	}
	return out
}

func allowedHost(host string) bool {
	host = strings.ToLower(host)
	for _, allowed := range allowedEmailHosts {
		if host == allowed || strings.HasSuffix(host, "."+allowed) {
			return true
		}
	}
	return false
}
