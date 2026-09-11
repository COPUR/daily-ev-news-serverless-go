package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var (
	// Branch standard from the development plan section 3.1.
	branchRe = regexp.MustCompile(`^(feature|bugfix|hotfix|release|chore|docs|refactor|test|claude|codex|dependabot|infra|contract|ci|adr)/[a-z0-9]+([._/-][a-z0-9]+)*$`)

	textSuffixes = map[string]bool{
		".go": true, ".md": true, ".py": true, ".sh": true, ".yml": true, ".yaml": true,
		".json": true, ".txt": true, ".mod": true, ".sum": true, ".toml": true, ".puml": true,
	}
	textNames = map[string]bool{"Makefile": true, ".tool-versions": true, ".gitignore": true, ".editorconfig": true, "CODEOWNERS": true}

	hygienePatterns = []struct {
		name string
		re   *regexp.Regexp
	}{
		{"user-home path literal", regexp.MustCompile(`(?:^|[^A-Za-z0-9_])(?:/Users|/home)/[A-Za-z][A-Za-z0-9._-]*/`)},
		{"windows user path literal", regexp.MustCompile(`[A-Za-z]:\\Users\\`)},
		{"private key", regexp.MustCompile(`-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----`)},
		{"AWS access key id", regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`)},
		{"AWS secret assignment", regexp.MustCompile(`(?i)aws_secret_access_key\s*[:=]\s*["']?[A-Za-z0-9/+=]{30,}`)},
		{"GitHub token", regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{30,}\b`)},
		{"Slack token", regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{20,}\b`)},
		{"presigned URL signature", regexp.MustCompile(`X-Amz-Signature=[0-9a-f]{16,}`)},
	}
	emailRe            = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}`)
	allowedEmailSuffix = []string{"@example.com", "@example.invalid", "@example.org", "@users.noreply.github.com"}
	tenantIdLiteralRe  = regexp.MustCompile(`tnt_[0-7][0-9A-HJKMNP-TV-Z]{25}`)

	// builtinForbiddenModules applies even when the inventory file is absent.
	builtinForbiddenModules = []string{
		"github.com/aws/aws-sdk-go",      // v1
		"github.com/aws/aws-xray-sdk-go", // X-Ray SDK
	}
	requireRe = regexp.MustCompile(`^\s*([A-Za-z0-9._~/-]+)\s+v[0-9][^\s]*(\s+//\s*indirect)?\s*$`)
)

// CheckBranchName validates a branch against the repository standard. `main`
// is the only long-lived branch.
func CheckBranchName(name string) error {
	if name == "main" {
		return nil
	}
	if name == "master" || name == "develop" {
		return fmt.Errorf("branch %q is not used in this repository; the trunk is main", name)
	}
	if !branchRe.MatchString(name) {
		return fmt.Errorf("branch %q does not match <prefix>/<lower-kebab-slug> with an allowed prefix", name)
	}
	return nil
}

func isTextFile(name string) bool {
	return textNames[name] || textSuffixes[strings.ToLower(filepath.Ext(name))]
}

// CheckHygiene scans text files for anonymity, secret and hard-coded tenant
// identifier findings. Documentation may show the tenant id grammar; Go
// production code may not carry a concrete id.
func CheckHygiene(root string) ([]string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	var findings []string
	err = filepath.WalkDir(root, func(fullPath string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, _ := filepath.Rel(root, fullPath)
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			base := entry.Name()
			if fullPath != root && (base == ".git" || base == "build" || base == "vendor" || base == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !isTextFile(entry.Name()) || rel == "ARTIFACT_MANIFEST.sha256" || strings.HasPrefix(rel, "tools/repocheck/") {
			return nil
		}
		content, err := os.ReadFile(fullPath)
		if err != nil {
			return err
		}
		text := string(content)
		for _, pattern := range hygienePatterns {
			if loc := pattern.re.FindStringIndex(text); loc != nil {
				findings = append(findings, fmt.Sprintf("%s:%d: %s", rel, lineOf(text, loc[0]), pattern.name))
			}
		}
		for _, match := range emailRe.FindAllStringIndex(text, -1) {
			address := text[match[0]:match[1]]
			if !allowedEmail(address) {
				findings = append(findings, fmt.Sprintf("%s:%d: external e-mail literal", rel, lineOf(text, match[0])))
			}
		}
		if strings.HasSuffix(rel, ".go") && !strings.HasSuffix(rel, "_test.go") && !strings.Contains(rel, "/tenanttest/") && !strings.HasPrefix(rel, "test/") {
			if loc := tenantIdLiteralRe.FindStringIndex(text); loc != nil {
				findings = append(findings, fmt.Sprintf("%s:%d: hard-coded tenant id in production code", rel, lineOf(text, loc[0])))
			}
		}
		return nil
	})
	return findings, err
}

func allowedEmail(address string) bool {
	lowered := strings.ToLower(address)
	for _, suffix := range allowedEmailSuffix {
		if strings.HasSuffix(lowered, suffix) {
			return true
		}
	}
	return false
}

func lineOf(text string, offset int) int {
	return strings.Count(text[:offset], "\n") + 1
}

// inventory mirrors tools/config/dependency-inventory.json.
type inventory struct {
	SchemaVersion    int              `json:"schemaVersion"`
	Modules          []inventoryEntry `json:"modules"`
	ForbiddenModules []forbiddenEntry `json:"forbiddenModules"`
}

type inventoryEntry struct {
	Module     string   `json:"module"`
	Owner      string   `json:"owner"`
	AdmittedBy string   `json:"admittedBy"`
	Usage      []string `json:"usage"`
	Rationale  string   `json:"rationale"`
}

type forbiddenEntry struct {
	Module string `json:"module"`
	Reason string `json:"reason"`
}

// CheckDependencies reads go.mod and tools/config/dependency-inventory.json.
// Every required module needs an inventory entry with owner, admittedBy,
// usage and rationale; an entry without a matching requirement is stale; a
// forbidden module fails regardless of inventory. An absent inventory admits
// nothing.
func CheckDependencies(root string) ([]string, error) {
	required, err := readRequirements(filepath.Join(root, "go.mod"))
	if err != nil {
		return nil, err
	}
	if required == nil {
		return nil, nil
	}
	inv, err := readInventory(filepath.Join(root, "tools", "config", "dependency-inventory.json"))
	if err != nil {
		return nil, err
	}
	forbidden := map[string]string{}
	for _, module := range builtinForbiddenModules {
		forbidden[module] = "built-in policy"
	}
	entries := map[string]inventoryEntry{}
	if inv != nil {
		for _, entry := range inv.ForbiddenModules {
			forbidden[entry.Module] = entry.Reason
		}
		for _, entry := range inv.Modules {
			entries[entry.Module] = entry
		}
	}
	var findings []string
	for _, module := range required {
		for forbiddenModule, reason := range forbidden {
			if module == forbiddenModule || strings.HasPrefix(module, forbiddenModule+"/") {
				findings = append(findings, fmt.Sprintf("go.mod: %s is a forbidden dependency (%s)", module, reason))
			}
		}
		entry, ok := entries[module]
		if !ok {
			findings = append(findings, fmt.Sprintf("go.mod: %s has no entry in tools/config/dependency-inventory.json (NFR-MNT-004 admission required)", module))
			continue
		}
		if entry.Owner == "" || entry.AdmittedBy == "" || len(entry.Usage) == 0 || entry.Rationale == "" {
			findings = append(findings, fmt.Sprintf("dependency-inventory: %s needs owner, admittedBy, usage and rationale", module))
		}
	}
	requiredSet := map[string]bool{}
	for _, module := range required {
		requiredSet[module] = true
	}
	for module := range entries {
		if !requiredSet[module] {
			findings = append(findings, fmt.Sprintf("dependency-inventory: %s is listed but go.mod does not require it (stale entry)", module))
		}
	}
	sort.Strings(findings)
	return findings, nil
}

// readRequirements returns the modules required by go.mod, or nil when the
// file does not exist.
func readRequirements(goModPath string) ([]string, error) {
	goMod, err := os.Open(goModPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer goMod.Close()
	required := []string{}
	scanner := bufio.NewScanner(goMod)
	inRequire := false
	for scanner.Scan() {
		trimmed := strings.TrimSpace(scanner.Text())
		switch {
		case strings.HasPrefix(trimmed, "require ("):
			inRequire = true
			continue
		case inRequire && trimmed == ")":
			inRequire = false
			continue
		case strings.HasPrefix(trimmed, "require "):
			trimmed = strings.TrimPrefix(trimmed, "require ")
		case !inRequire:
			continue
		}
		if match := requireRe.FindStringSubmatch(trimmed); match != nil {
			required = append(required, match[1])
		}
	}
	return required, scanner.Err()
}

func readInventory(path string) (*inventory, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var inv inventory
	if err := json.Unmarshal(data, &inv); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &inv, nil
}
