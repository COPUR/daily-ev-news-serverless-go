package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// boundariesConfig mirrors tools/config/architecture-boundaries.json.
type boundariesConfig struct {
	SchemaVersion    int             `json:"schemaVersion"`
	ForbiddenImports []forbiddenRule `json:"forbiddenImports"`
}

type forbiddenRule struct {
	FromPrefix string `json:"fromPrefix"`
	ToPrefix   string `json:"toPrefix"`
	Reason     string `json:"reason"`
}

// inventoryConfig mirrors tools/config/dependency-inventory.json; only the
// fields archcheck needs are decoded here.
type inventoryConfig struct {
	SchemaVersion int              `json:"schemaVersion"`
	Modules       []inventoryEntry `json:"modules"`
}

type inventoryEntry struct {
	Module string   `json:"module"`
	Usage  []string `json:"usage"`
}

type repoConfig struct {
	boundaries *boundariesConfig
	inventory  *inventoryConfig
}

func loadRepoConfig(root string) (repoConfig, error) {
	var cfg repoConfig
	boundariesPath := filepath.Join(root, "tools", "config", "architecture-boundaries.json")
	if data, err := os.ReadFile(boundariesPath); err == nil {
		var b boundariesConfig
		if err := json.Unmarshal(data, &b); err != nil {
			return cfg, fmt.Errorf("%s: %w", boundariesPath, err)
		}
		for i, rule := range b.ForbiddenImports {
			if rule.FromPrefix == "" || rule.ToPrefix == "" || rule.Reason == "" {
				return cfg, fmt.Errorf("%s: forbiddenImports[%d] needs fromPrefix, toPrefix and reason", boundariesPath, i)
			}
		}
		cfg.boundaries = &b
	} else if !errors.Is(err, fs.ErrNotExist) {
		return cfg, err
	}
	inventoryPath := filepath.Join(root, "tools", "config", "dependency-inventory.json")
	if data, err := os.ReadFile(inventoryPath); err == nil {
		var inv inventoryConfig
		if err := json.Unmarshal(data, &inv); err != nil {
			return cfg, fmt.Errorf("%s: %w", inventoryPath, err)
		}
		cfg.inventory = &inv
	} else if !errors.Is(err, fs.ErrNotExist) {
		return cfg, err
	}
	return cfg, nil
}

// prefixMatches reports whether path starts with prefix, where a "*" path
// segment in prefix matches exactly one directory name.
func prefixMatches(prefix, path string) bool {
	if !strings.Contains(prefix, "*") {
		return strings.HasPrefix(path, prefix)
	}
	pattern := "^" + strings.ReplaceAll(regexp.QuoteMeta(prefix), `\*`, `[^/]+`)
	return regexp.MustCompile(pattern).MatchString(path)
}

// checkBoundaryRules applies the named forbidden-import rules. importerDir and
// targetDir are repository-relative package directories with a trailing slash.
func (c repoConfig) checkBoundaryRules(rel, importerDir, targetDir string) []Violation {
	if c.boundaries == nil {
		return nil
	}
	var out []Violation
	for _, rule := range c.boundaries.ForbiddenImports {
		if prefixMatches(rule.FromPrefix, importerDir) && prefixMatches(rule.ToPrefix, targetDir) {
			out = append(out, Violation{File: rel, Rule: "boundary", Detail: fmt.Sprintf("%s -> %s is forbidden: %s", rule.FromPrefix, rule.ToPrefix, rule.Reason)})
		}
	}
	return out
}

// checkInventoryUsage requires a third-party import to be admitted in the
// inventory and to come from one of the entry's usage prefixes.
func (c repoConfig) checkInventoryUsage(rel, importerDir, importPath string) []Violation {
	if c.inventory == nil {
		return nil
	}
	var best *inventoryEntry
	for i := range c.inventory.Modules {
		entry := &c.inventory.Modules[i]
		if importPath == entry.Module || strings.HasPrefix(importPath, entry.Module+"/") {
			if best == nil || len(entry.Module) > len(best.Module) {
				best = entry
			}
		}
	}
	if best == nil {
		return []Violation{{File: rel, Rule: "dependency-admission", Detail: importPath + " has no entry in tools/config/dependency-inventory.json (NFR-MNT-004)"}}
	}
	for _, prefix := range best.Usage {
		if prefixMatches(prefix, importerDir) {
			return nil
		}
	}
	return []Violation{{File: rel, Rule: "dependency-usage", Detail: fmt.Sprintf("%s may be imported only from %v per the dependency inventory", best.Module, best.Usage)}}
}
