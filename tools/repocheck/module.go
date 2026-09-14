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

// The branch standard and the dependency inventory are repository rules that
// are not about the content of a line, so they live beside the scanner rather
// than inside it.

var (
	// Branch standard from the development plan section 3.1.
	branchRe = regexp.MustCompile(`^(feature|bugfix|hotfix|release|chore|docs|refactor|test|codex|claude|dependabot|infra|contract|ci|adr)/[a-z0-9]+([._/-][a-z0-9]+)*$`)
	// builtinForbiddenModules apply even when the inventory file is absent.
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
