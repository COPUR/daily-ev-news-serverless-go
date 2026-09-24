// Command archcheck enforces the layer positions, the import table and the
// tenancy literals described in tools/config/architecture-boundaries.json.
//
// It reads the module's own source; it needs no network and no cloud credential,
// so `make verify` means the same thing on a laptop and in CI.
//
// A finding is never resolved by adding the offending file to an allowlist.
// Either the import is wrong, or the boundary is wrong and the rule changes with
// an ADR in the same pull request.
//
// The key-grammar rule's pending contexts are not such an allowlist: they name
// whole bounded contexts awaiting a recorded migration, each with its reason,
// and the analyzer reports an entry that has outlived its reason, so the list
// can only shrink (keygrammar.go).
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

type rules struct {
	Module           string `json:"module"`
	ForbiddenImports []struct {
		FromPrefix string `json:"fromPrefix"`
		ToPrefix   string `json:"toPrefix"`
		Reason     string `json:"reason"`
	} `json:"forbiddenImports"`
	Layers map[string]struct {
		Pattern   string   `json:"pattern"`
		MayImport []string `json:"mayImport"`
		Reason    string   `json:"reason"`
	} `json:"layers"`
	ForbiddenPackageNames struct {
		Names  []string `json:"names"`
		Reason string   `json:"reason"`
	} `json:"forbiddenPackageNames"`
	ForbiddenDependencies []struct {
		Prefix string `json:"prefix"`
		Reason string `json:"reason"`
	} `json:"forbiddenDependencies"`
	TenantSentinels struct {
		Literals       []string `json:"literals"`
		IdPrefix       string   `json:"idPrefix"`
		ExemptSuffixes []string `json:"exemptSuffixes"`
		ExemptPackages []string `json:"exemptPackages"`
		Reason         string   `json:"reason"`
	} `json:"tenantSentinels"`
	DomainPurity struct {
		ForbiddenStructTags []string `json:"forbiddenStructTags"`
		Reason              string   `json:"reason"`
	} `json:"domainPurity"`
	KeyGrammar keyGrammarRules `json:"keyGrammar"`
}

type finding struct {
	rule   string
	file   string
	line   int
	detail string
	reason string
}

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	cfgPath := filepath.Join(root, "tools", "config", "architecture-boundaries.json")
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "archcheck: reading %s: %v\n", cfgPath, err)
		os.Exit(2)
	}
	var cfg rules
	if err := json.Unmarshal(raw, &cfg); err != nil {
		fmt.Fprintf(os.Stderr, "archcheck: parsing %s: %v\n", cfgPath, err)
		os.Exit(2)
	}

	findings, err := check(root, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "archcheck: %v\n", err)
		os.Exit(2)
	}
	if len(findings) == 0 {
		fmt.Println("archcheck: clean")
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
	fmt.Fprintf(os.Stderr, "\narchcheck: %d finding(s)\n", len(findings))
	os.Exit(1)
}

// layerOf classifies a package directory. An unrecognised position under
// internal/ or cmd/ is itself a finding: an unfamiliar directory is a design
// question, not a naming choice.
func layerOf(dir string) (layer, context string, ok bool) {
	parts := strings.Split(filepath.ToSlash(dir), "/")
	switch {
	case len(parts) >= 2 && parts[0] == "internal" && parts[1] == "sharedkernel":
		return "sharedkernel", "", true
	case len(parts) >= 2 && parts[0] == "internal" && parts[1] == "platform":
		return "platform", "", true
	case len(parts) == 3 && parts[0] == "internal" && (parts[2] == "domain" || parts[2] == "application"):
		return parts[2], parts[1], true
	case len(parts) == 4 && parts[0] == "internal" && parts[2] == "adapters" && (parts[3] == "inbound" || parts[3] == "outbound"):
		return "adapters/" + parts[3], parts[1], true
	case len(parts) >= 2 && parts[0] == "cmd":
		return "cmd", "", true
	case len(parts) >= 2 && parts[0] == "tools":
		return "tools", "", true
	case len(parts) >= 2 && parts[0] == "contracts":
		// Versioned transport contracts. They use primitive and contract types
		// so that two contexts can agree on a wire without sharing a model.
		return "contracts", "", true
	case len(parts) >= 1 && parts[0] == "test":
		// The integration-test position. It may wire real adapters to real use
		// cases, which is exactly what no shipped package is allowed to do, so
		// it lives outside internal/ where that permission is visible.
		return "test", "", true
	case dir == ".":
		return "root", "", true
	}
	return "", "", false
}

func check(root string, cfg rules) ([]finding, error) {
	var out []finding
	module := cfg.Module

	inv, err := loadInventory(root)
	if err != nil {
		return nil, err
	}
	keys := newKeyGrammarState(cfg.KeyGrammar)

	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			// The root is never skipped. It is commonly passed as "." or as a
			// path ending in one, and a dot-directory rule that also matched it
			// would skip the whole tree and report a clean run over nothing.
			if path == root {
				return nil
			}
			name := d.Name()
			if strings.HasPrefix(name, ".") || name == "build" || name == "testdata" || name == "vendor" || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}

		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		dir := filepath.ToSlash(filepath.Dir(rel))

		layer, context, known := layerOf(dir)
		if !known {
			out = append(out, finding{
				rule: "layer-position", file: rel, line: 1,
				detail: fmt.Sprintf("package directory %q is not an allowed layer position", dir),
				reason: "Allowed positions are internal/<context>/{domain,application,adapters/{inbound,outbound}}, internal/sharedkernel, internal/platform, cmd/<deployable> and tools/<tool>. An unfamiliar directory is a design question, not a naming choice.",
			})
			return nil
		}

		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return fmt.Errorf("parsing %s: %w", rel, err)
		}
		line := func(pos token.Pos) int { return fset.Position(pos).Line }

		out = append(out, checkPackageName(rel, file.Name.Name, cfg, line(file.Package))...)
		out = append(out, checkImports(rel, dir, layer, context, module, cfg, inv, strings.HasSuffix(rel, "_test.go"), file, line)...)
		if layer == "domain" {
			out = append(out, checkDomainPurity(rel, cfg, file, line)...)
		}
		isTest := strings.HasSuffix(rel, "_test.go")
		if layer == "application" && !isTest {
			out = append(out, checkScopeParameters(rel, file, line)...)
		}
		if (layer == "domain" || layer == "application") && !isTest {
			out = append(out, checkContextValues(rel, file, line)...)
		}
		out = append(out, checkTenantLiterals(rel, dir, cfg, file, line)...)
		out = append(out, checkKeyGrammar(rel, dir, layer, context, cfg.KeyGrammar, keys, file, line)...)
		return nil
	})
	if err != nil {
		return out, err
	}
	return append(out, staleKeyGrammarPending(cfg.KeyGrammar, keys)...), nil
}

func checkPackageName(rel, name string, cfg rules, line int) []finding {
	for _, forbidden := range cfg.ForbiddenPackageNames.Names {
		if name == forbidden {
			return []finding{{
				rule: "package-name", file: rel, line: line,
				detail: fmt.Sprintf("package %q is a forbidden name", name),
				reason: cfg.ForbiddenPackageNames.Reason,
			}}
		}
	}
	return nil
}

func checkImports(rel, dir, layer, context, module string, cfg rules, inv inventory, isTest bool, file *ast.File, line func(token.Pos) int) []finding {
	var out []finding
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		at := line(spec.Pos())

		for _, dep := range cfg.ForbiddenDependencies {
			if strings.HasPrefix(path, dep.Prefix) {
				out = append(out, finding{rule: "forbidden-dependency", file: rel, line: at,
					detail: fmt.Sprintf("imports %q", path), reason: dep.Reason})
			}
		}

		if !strings.HasPrefix(path, module+"/") {
			// Third-party imports in domain and application are refused outright;
			// elsewhere they go through dependency admission, not this check.
			if !isStdlib(path) && (layer == "domain" || layer == "application") {
				out = append(out, finding{rule: "third-party-in-core", file: rel, line: at,
					detail: fmt.Sprintf("%s imports the third-party package %q", layer, path),
					reason: "P-12: domain and application depend on the standard library and the shared kernel only."})
			} else if !isStdlib(path) && !isTest {
				out = append(out, checkDependencyAdmission(rel, dir, path, at, inv)...)
			}
			continue
		}
		target := strings.TrimPrefix(path, module+"/")

		out = append(out, checkLayerImport(rel, at, layer, context, target, cfg)...)
		for _, rule := range cfg.ForbiddenImports {
			if matchPrefix(rule.FromPrefix, dir) && matchPrefix(rule.ToPrefix, target) {
				out = append(out, finding{rule: "boundary", file: rel, line: at,
					detail: fmt.Sprintf("%s imports %s", dir, target), reason: rule.Reason})
			}
		}
	}
	return out
}

// checkLayerImport applies the import table: what each layer may reach.
func checkLayerImport(rel string, at int, layer, context, target string, cfg rules) []finding {
	targetLayer, targetContext, known := layerOf(target)
	if !known {
		return []finding{{rule: "layer-position", file: rel, line: at,
			detail: fmt.Sprintf("imports %q, which is not an allowed layer position", target),
			reason: "Every internal package sits at a named layer; an import of anything else means one of the two packages is misplaced."}}
	}

	if targetLayer == "test" && layer != "test" {
		return []finding{{rule: "layer", file: rel, line: at,
			detail: fmt.Sprintf("%s imports the integration-test position %q", layer, target),
			reason: "test/ wires real adapters to real use cases. Shipped code that depends on it inherits that permission."}}
	}

	// Cross-context imports: a context's internals are its own. Integration is a
	// port, a named command or a versioned event.
	if context != "" && targetContext != "" && context != targetContext {
		return []finding{{rule: "cross-context", file: rel, line: at,
			detail: fmt.Sprintf("context %q imports context %q", context, targetContext),
			reason: "P-11: bounded contexts own their language, aggregates and facts. Crossing one is a port, a named command to one consumer, or a versioned past-tense event under contracts/."}}
	}

	rule, known := cfg.Layers[layer]
	if !known {
		// A position with no rule would be silently unrestricted, which is the
		// opposite of what an analyzer is for.
		return []finding{{rule: "layer", file: rel, line: at,
			detail: fmt.Sprintf("layer %q has no entry in the layers table", layer),
			reason: "Every legal position carries the list of layers it may import. Adding a position without one is a rule nobody wrote."}}
	}
	allowed := rule.MayImport

	for _, a := range allowed {
		if a == "*" || targetLayer == a || (a == "self" && targetLayer == layer) {
			return nil
		}
	}
	return []finding{{rule: "layer", file: rel, line: at,
		detail: fmt.Sprintf("%s imports %s (%s)", layer, target, targetLayer),
		reason: rule.Reason}}
}

// matchPrefix matches a rule prefix where "*" stands for exactly one directory.
func matchPrefix(pattern, path string) bool {
	pp := strings.Split(pattern, "/")
	sp := strings.Split(path, "/")
	if len(sp) < len(pp) {
		return false
	}
	for i, want := range pp {
		if want != "*" && want != sp[i] {
			return false
		}
	}
	return true
}

func checkDomainPurity(rel string, cfg rules, file *ast.File, line func(token.Pos) int) []finding {
	var out []finding
	ast.Inspect(file, func(n ast.Node) bool {
		field, ok := n.(*ast.Field)
		if !ok || field.Tag == nil {
			return true
		}
		value, err := strconv.Unquote(field.Tag.Value)
		if err != nil {
			return true
		}
		tag := reflect.StructTag(value)
		for _, key := range cfg.DomainPurity.ForbiddenStructTags {
			if _, present := tag.Lookup(key); present {
				out = append(out, finding{rule: "domain-tags", file: rel, line: line(field.Pos()),
					detail: fmt.Sprintf("a domain field carries a %q struct tag", key),
					reason: cfg.DomainPurity.Reason})
			}
		}
		return true
	})
	return out
}

func checkTenantLiterals(rel, dir string, cfg rules, file *ast.File, line func(token.Pos) int) []finding {
	for _, suffix := range cfg.TenantSentinels.ExemptSuffixes {
		if strings.HasSuffix(rel, suffix) {
			return nil
		}
	}
	for _, pkg := range cfg.TenantSentinels.ExemptPackages {
		if dir == pkg {
			return nil
		}
	}

	var out []finding
	ast.Inspect(file, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		value, err := strconv.Unquote(lit.Value)
		if err != nil {
			return true
		}
		for _, sentinel := range cfg.TenantSentinels.Literals {
			if value == sentinel {
				out = append(out, finding{rule: "tenant-sentinel", file: rel, line: line(lit.Pos()),
					detail: fmt.Sprintf("the string literal %q is a tenant sentinel", value),
					reason: cfg.TenantSentinels.Reason})
			}
		}
		// A hard-coded tenant id, as opposed to the prefix constant itself.
		if p := cfg.TenantSentinels.IdPrefix; p != "" && strings.HasPrefix(value, p) && len(value) > len(p) {
			out = append(out, finding{rule: "tenant-sentinel", file: rel, line: line(lit.Pos()),
				detail: "a hard-coded tenant id appears in shipped code",
				reason: cfg.TenantSentinels.Reason})
		}
		return true
	})
	return out
}

// isStdlib reports whether an import path belongs to the standard library. The
// standard library has no dot in its first path element.
// inventory mirrors tools/config/dependency-inventory.json. Only the fields
// this tool needs are decoded; repocheck reads the rest.
type inventory struct {
	Modules []inventoryEntry `json:"modules"`
}

type inventoryEntry struct {
	Module string   `json:"module"`
	Usage  []string `json:"usage"`
}

// loadInventory reads the dependency inventory. A missing file admits nothing,
// which is the safe direction: an unrecorded dependency is refused.
func loadInventory(root string) (inventory, error) {
	var inv inventory
	raw, err := os.ReadFile(filepath.Join(root, "tools", "config", "dependency-inventory.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return inv, nil
	}
	if err != nil {
		return inv, err
	}
	if err := json.Unmarshal(raw, &inv); err != nil {
		return inv, fmt.Errorf("tools/config/dependency-inventory.json: %w", err)
	}
	return inv, nil
}

// checkDependencyAdmission refuses a third-party import that no inventory entry
// admits, and one used outside the entry's recorded usage prefixes. The entry
// is the record of who owns the dependency and why the standard library was
// not enough (NFR-MNT-004).
func checkDependencyAdmission(rel, dir, path string, at int, inv inventory) []finding {
	var best *inventoryEntry
	for i := range inv.Modules {
		entry := &inv.Modules[i]
		if path == entry.Module || strings.HasPrefix(path, entry.Module+"/") {
			if best == nil || len(entry.Module) > len(best.Module) {
				best = entry
			}
		}
	}
	if best == nil {
		return []finding{{rule: "dependency-admission", file: rel, line: at,
			detail: fmt.Sprintf("imports %q, which no entry in tools/config/dependency-inventory.json admits", path),
			reason: "NFR-MNT-004: a dependency is admitted by a record naming its owner, the decision that admitted it, where it may be used and why the standard library is insufficient."}}
	}
	for _, prefix := range best.Usage {
		if matchPrefix(prefix, dir) {
			return nil
		}
	}
	return []finding{{rule: "dependency-usage", file: rel, line: at,
		detail: fmt.Sprintf("imports %q from %s, which is outside its recorded usage", path, dir),
		reason: fmt.Sprintf("The inventory admits %s for %s only. Widening it is an inventory change, reviewed with the reason.", best.Module, strings.Join(best.Usage, ", "))}}
}

func isStdlib(path string) bool {
	first, _, _ := strings.Cut(path, "/")
	return !strings.Contains(first, ".")
}
