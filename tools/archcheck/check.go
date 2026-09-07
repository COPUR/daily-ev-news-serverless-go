package main

import (
	"bufio"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Violation is one broken rule at one file.
type Violation struct {
	File   string
	Rule   string
	Detail string
}

// layerKind is the architectural position of a package.
type layerKind int

const (
	layerUnknown layerKind = iota
	layerKernel
	layerPlatform
	layerDomain
	layerApplication
	layerInbound
	layerOutbound
	layerCmd
	layerTool
	layerTest
	layerContracts
	layerOther
)

type layer struct {
	kind    layerKind
	context string // bounded context for domain/application/adapter layers
	name    string // deployable or tool name
}

var (
	forbiddenPackageNames = map[string]bool{
		"utils": true, "util": true, "helpers": true, "helper": true, "common": true,
		"models": true, "services": true, "misc": true, "shared": true, "base": true, "lib": true,
	}
	globallyForbiddenImportPrefixes = []string{
		"github.com/aws/aws-sdk-go/",     // AWS SDK v1
		"github.com/aws/aws-xray-sdk-go", // X-Ray SDK
	}
	platformAllowedThirdParty = []string{
		"github.com/aws/aws-sdk-go-v2/",
		"github.com/aws/aws-lambda-go/",
		"go.opentelemetry.io/",
	}
	inboundAllowedThirdParty  = []string{"github.com/aws/aws-lambda-go/"}
	outboundAllowedThirdParty = []string{"github.com/aws/aws-sdk-go-v2/", "go.opentelemetry.io/"}
	cmdAllowedThirdParty      = []string{"github.com/aws/aws-lambda-go/"}
	transportStdlib           = []string{"net/http", "net/http/"}

	sentinelLiteralRe = regexp.MustCompile(`(?i)^(global|public)$|^tenant#(global|public|platform)\b|^tnt_[0-9a-z]{26}$`)
	moduleLineRe      = regexp.MustCompile(`^module\s+(\S+)`)
)

// Check analyses every Go package under root.
func Check(root string) ([]Violation, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	modulePath, err := readModulePath(filepath.Join(root, "go.mod"))
	if err != nil {
		return nil, err
	}
	cfg, err := loadRepoConfig(root)
	if err != nil {
		return nil, err
	}
	var violations []Violation
	fset := token.NewFileSet()
	err = filepath.WalkDir(root, func(fullPath string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			base := entry.Name()
			if fullPath != root && (base == ".git" || base == "testdata" || base == "vendor" || base == "build" || strings.HasPrefix(base, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(entry.Name(), ".go") {
			return nil
		}
		rel, _ := filepath.Rel(root, fullPath)
		rel = filepath.ToSlash(rel)
		violations = append(violations, checkFile(fset, fullPath, rel, modulePath, cfg)...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return violations, nil
}

func readModulePath(goMod string) (string, error) {
	file, err := os.Open(goMod)
	if err != nil {
		return "", fmt.Errorf("go.mod: %w", err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		if m := moduleLineRe.FindStringSubmatch(scanner.Text()); m != nil {
			return m[1], nil
		}
	}
	return "", errors.New("go.mod has no module line")
}

func classify(rel string) layer {
	parts := strings.Split(rel, "/")
	switch parts[0] {
	case "internal":
		if len(parts) < 2 {
			return layer{kind: layerOther}
		}
		switch parts[1] {
		case "sharedkernel":
			return layer{kind: layerKernel}
		case "platform":
			return layer{kind: layerPlatform}
		}
		ctx := parts[1]
		if len(parts) < 3 {
			return layer{kind: layerUnknown, context: ctx}
		}
		switch parts[2] {
		case "domain":
			return layer{kind: layerDomain, context: ctx}
		case "application":
			return layer{kind: layerApplication, context: ctx}
		case "adapters":
			if len(parts) >= 4 {
				switch parts[3] {
				case "inbound":
					return layer{kind: layerInbound, context: ctx}
				case "outbound":
					return layer{kind: layerOutbound, context: ctx}
				}
			}
		}
		return layer{kind: layerUnknown, context: ctx}
	case "cmd":
		if len(parts) >= 2 {
			return layer{kind: layerCmd, name: parts[1]}
		}
		return layer{kind: layerUnknown}
	case "tools":
		if len(parts) >= 2 {
			return layer{kind: layerTool, name: parts[1]}
		}
		return layer{kind: layerUnknown}
	case "test":
		return layer{kind: layerTest}
	case "contracts":
		return layer{kind: layerContracts}
	}
	return layer{kind: layerOther}
}

func isStdlib(importPath string) bool {
	first := importPath
	if i := strings.Index(importPath, "/"); i >= 0 {
		first = importPath[:i]
	}
	return !strings.Contains(first, ".")
}

func hasPrefixAny(value string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(value, prefix) {
			return true
		}
	}
	return false
}

func checkFile(fset *token.FileSet, fullPath, rel, modulePath string, cfg repoConfig) []Violation {
	var out []Violation
	file, err := parser.ParseFile(fset, fullPath, nil, 0)
	if err != nil {
		return []Violation{{File: rel, Rule: "parse", Detail: err.Error()}}
	}
	dir := path.Dir(rel)
	own := classify(dir)
	isTest := strings.HasSuffix(rel, "_test.go") || strings.Contains(dir, "/tenanttest")

	if own.kind == layerUnknown {
		out = append(out, Violation{File: rel, Rule: "layer", Detail: fmt.Sprintf("package %s is not a recognised layer (domain, application, adapters/inbound, adapters/outbound, sharedkernel, platform, cmd, tools, test)", dir)})
	}
	if forbiddenPackageNames[path.Base(dir)] {
		out = append(out, Violation{File: rel, Rule: "package-name", Detail: fmt.Sprintf("package name %q is an ownerless dumping ground (P-12)", path.Base(dir))})
	}

	contextsImported := map[string]bool{}
	for _, spec := range file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		if importPath == "C" {
			out = append(out, Violation{File: rel, Rule: "cgo", Detail: "cgo requires an ADR (P-24)"})
			continue
		}
		if hasPrefixAny(importPath, globallyForbiddenImportPrefixes) {
			out = append(out, Violation{File: rel, Rule: "forbidden-dependency", Detail: importPath + " is banned (AWS SDK v1 / X-Ray SDK)"})
			continue
		}
		switch {
		case importPath == modulePath || strings.HasPrefix(importPath, modulePath+"/"):
			targetDir := strings.TrimPrefix(strings.TrimPrefix(importPath, modulePath), "/")
			target := classify(targetDir)
			if target.context != "" {
				contextsImported[target.context] = true
			}
			out = append(out, checkInternalImport(rel, own, target, importPath, isTest)...)
			out = append(out, cfg.checkBoundaryRules(rel, dir+"/", targetDir+"/")...)
		case isStdlib(importPath):
			if (own.kind == layerDomain || own.kind == layerApplication) && hasPrefixAny(importPath, transportStdlib) {
				out = append(out, Violation{File: rel, Rule: "transport-in-core", Detail: importPath + " is transport; domain and application must not import it (P-12)"})
			}
		default:
			out = append(out, checkThirdParty(rel, own, importPath, isTest)...)
			if !isTest {
				out = append(out, cfg.checkInventoryUsage(rel, dir+"/", importPath)...)
			}
		}
	}
	if own.kind == layerCmd && len(contextsImported) > 1 {
		names := make([]string, 0, len(contextsImported))
		for name := range contextsImported {
			names = append(names, name)
		}
		out = append(out, Violation{File: rel, Rule: "one-context-per-deployable", Detail: fmt.Sprintf("cmd/%s imports %d contexts %v; one deployable serves one context (P-13)", own.name, len(names), names)})
	}
	if !isTest && own.kind != layerTool && own.kind != layerTest {
		out = append(out, checkLiterals(file, rel)...)
	}
	return out
}

func checkInternalImport(rel string, own, target layer, importPath string, isTest bool) []Violation {
	v := func(rule, detail string) []Violation {
		return []Violation{{File: rel, Rule: rule, Detail: detail}}
	}
	if !isTest && strings.Contains(importPath, "/sharedkernel/tenanttest") {
		return v("test-helper-in-production", importPath+" is a test helper and may be imported only by tests")
	}
	switch own.kind {
	case layerKernel:
		if target.kind != layerKernel {
			return v("kernel-imports", "sharedkernel may import only the standard library and itself")
		}
	case layerPlatform:
		if target.kind != layerKernel && target.kind != layerPlatform {
			return v("platform-imports", "internal/platform may not import a business context")
		}
	case layerDomain:
		if target.kind != layerKernel {
			return v("domain-imports", "domain may import only the standard library and sharedkernel (P-12)")
		}
	case layerApplication:
		if target.kind == layerKernel {
			return nil
		}
		if target.context != own.context {
			return v("cross-context", fmt.Sprintf("context %q imports context %q; use a contract or port (P-11)", own.context, target.context))
		}
		if target.kind != layerDomain && target.kind != layerApplication {
			return v("application-imports", "application may import only its own domain, its own application packages and sharedkernel")
		}
	case layerInbound, layerOutbound:
		if target.kind == layerKernel || target.kind == layerPlatform || target.kind == layerContracts {
			return nil
		}
		if target.context != own.context {
			return v("cross-context", fmt.Sprintf("context %q imports context %q; use a contract or port (P-11)", own.context, target.context))
		}
		if own.kind == layerInbound && target.kind == layerOutbound {
			return v("inbound-imports-outbound", "inbound adapters must not depend on outbound adapter internals")
		}
		if own.kind == layerOutbound && target.kind == layerInbound {
			return v("outbound-imports-inbound", "outbound adapters must not depend on inbound adapters")
		}
	case layerCmd:
		if target.kind == layerKernel || target.kind == layerPlatform || target.kind == layerContracts {
			return nil
		}
		if target.kind == layerDomain {
			return v("cmd-imports-domain", "composition roots contain no business logic; wire through inbound adapters (P-13)")
		}
	case layerTool:
		return v("tool-imports", "repository tools import only the standard library")
	case layerContracts:
		if target.kind != layerKernel {
			return v("contracts-imports", "contracts use primitive or contract types, never domain objects")
		}
	}
	return nil
}

func checkThirdParty(rel string, own layer, importPath string, isTest bool) []Violation {
	v := func(rule, detail string) []Violation {
		return []Violation{{File: rel, Rule: rule, Detail: detail}}
	}
	switch own.kind {
	case layerKernel, layerDomain, layerApplication, layerContracts:
		return v("third-party-in-core", importPath+" is not permitted in this layer (P-12)")
	case layerPlatform:
		if !hasPrefixAny(importPath, platformAllowedThirdParty) {
			return v("dependency-admission", importPath+" is outside the platform allowlist (NFR-MNT-004)")
		}
	case layerInbound:
		if !hasPrefixAny(importPath, inboundAllowedThirdParty) {
			return v("dependency-admission", importPath+" is outside the inbound-adapter allowlist")
		}
	case layerOutbound:
		if !hasPrefixAny(importPath, outboundAllowedThirdParty) {
			return v("dependency-admission", importPath+" is outside the outbound-adapter allowlist")
		}
	case layerCmd:
		if !hasPrefixAny(importPath, cmdAllowedThirdParty) {
			return v("dependency-admission", importPath+" is outside the composition-root allowlist")
		}
	case layerTool:
		return v("tool-imports", "repository tools import only the standard library")
	case layerTest:
		if !isTest && !hasPrefixAny(importPath, platformAllowedThirdParty) {
			return v("dependency-admission", importPath+" is outside the test allowlist")
		}
	}
	return nil
}

func checkLiterals(file *ast.File, rel string) []Violation {
	var out []Violation
	ast.Inspect(file, func(node ast.Node) bool {
		lit, ok := node.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		value, err := strconv.Unquote(lit.Value)
		if err != nil {
			return true
		}
		if sentinelLiteralRe.MatchString(value) {
			out = append(out, Violation{File: rel, Rule: "sentinel-tenant", Detail: fmt.Sprintf("literal %q is a forbidden tenant sentinel or hard-coded tenant id (P-06)", value)})
		}
		return true
	})
	return out
}
