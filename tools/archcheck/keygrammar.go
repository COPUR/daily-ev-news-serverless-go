package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"sort"
	"strconv"
	"strings"
)

// keyGrammarRules mirrors the keyGrammar block of the rules file.
//
// The rule enforces ADR-0003 clauses 2 and 11: one package renders keys. It
// fires on two shapes, which between them are how every context built its own
// keys before internal/platform/keygrammar existed:
//
//   - a string literal starting with a scope prefix ("TENANT#", "PLATFORM#"),
//     anywhere outside the owner packages and tests;
//   - a DataScope rendered with String() inside an outbound adapter, which is
//     how a partition was spelled as scope.String() + "#SUFFIX".
//
// The second shape is found syntactically, without type information: a name is
// treated as a DataScope when this file declares it with that type, as a
// parameter, a variable or a struct field, and a call to TenantScope(...) or
// PlatformScope() is one by construction. A name reused for another type in the
// same file could draw a false finding; a scope obtained without a declaration
// in the file, such as a function's return value, is not seen. Both are
// accepted costs of an analyzer that needs no build.
//
// PendingContexts is not an allowlist of files. It names the bounded contexts
// that had not been re-keyed when the rule was introduced, each with the
// reason, and it can only shrink: a listed context whose outbound adapter no
// longer draws a finding is itself a finding, so an entry is removed by the
// same change that migrates the context. A context that is not listed, which
// includes every new one, is enforced from its first line.
type keyGrammarRules struct {
	Prefixes        []string `json:"prefixes"`
	OwnerPackages   []string `json:"ownerPackages"`
	ExemptSuffixes  []string `json:"exemptSuffixes"`
	PendingContexts []struct {
		Context string `json:"context"`
		Reason  string `json:"reason"`
	} `json:"pendingContexts"`
	Reason string `json:"reason"`
}

// keyGrammarState carries what the rule needs across files: findings withheld
// for pending contexts, and which pending contexts were seen at all.
type keyGrammarState struct {
	pending map[string]bool
	// seen marks a pending context whose outbound adapter was scanned.
	seen map[string]bool
	// withheld counts findings suppressed for a pending context.
	withheld map[string]int
}

func newKeyGrammarState(cfg keyGrammarRules) *keyGrammarState {
	s := &keyGrammarState{pending: map[string]bool{}, seen: map[string]bool{}, withheld: map[string]int{}}
	for _, p := range cfg.PendingContexts {
		s.pending[p.Context] = true
	}
	return s
}

func isKeyGrammarOwner(dir string, cfg keyGrammarRules) bool {
	for _, pkg := range cfg.OwnerPackages {
		if dir == pkg || strings.HasPrefix(dir, pkg+"/") {
			return true
		}
	}
	return false
}

// checkKeyGrammar runs the rule over one file. Findings for a pending context
// are counted rather than returned.
func checkKeyGrammar(rel, dir, layer, context string, cfg keyGrammarRules, state *keyGrammarState, file *ast.File, line func(token.Pos) int) []finding {
	if len(cfg.Prefixes) == 0 || isKeyGrammarOwner(dir, cfg) {
		return nil
	}
	for _, suffix := range cfg.ExemptSuffixes {
		if strings.HasSuffix(rel, suffix) {
			return nil
		}
	}
	if layer == "adapters/outbound" && state.pending[context] {
		state.seen[context] = true
	}

	var out []finding
	report := func(pos token.Pos, detail string) {
		if context != "" && state.pending[context] {
			state.withheld[context]++
			return
		}
		out = append(out, finding{rule: "key-grammar", file: rel, line: line(pos), detail: detail, reason: cfg.Reason})
	}

	ast.Inspect(file, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		value, err := strconv.Unquote(lit.Value)
		if err != nil {
			return true
		}
		for _, prefix := range cfg.Prefixes {
			if strings.HasPrefix(value, prefix) {
				report(lit.Pos(), fmt.Sprintf("the string literal %q spells a key prefix; render it with internal/platform/keygrammar", value))
				break
			}
		}
		return true
	})

	if layer == "adapters/outbound" {
		scopes := dataScopeNames(file)
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "String" {
				return true
			}
			if isDataScopeExpr(sel.X, scopes) {
				report(call.Pos(), "a DataScope is rendered with String() in an outbound adapter; build the key with internal/platform/keygrammar")
			}
			return true
		})
	}
	return out
}

// staleKeyGrammarPending reports a pending context whose outbound adapter was
// scanned and drew nothing: its entry has outlived its reason.
func staleKeyGrammarPending(cfg keyGrammarRules, state *keyGrammarState) []finding {
	var names []string
	for name := range state.seen {
		if state.withheld[name] == 0 {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	out := make([]finding, 0, len(names))
	for _, name := range names {
		out = append(out, finding{
			rule: "key-grammar-stale", file: "tools/config/architecture-boundaries.json", line: 1,
			detail: fmt.Sprintf("context %q is listed in keyGrammar.pendingContexts but its outbound adapter no longer builds a key by hand", name),
			reason: "The pending list only shrinks. Remove the entry in the change that migrated the context, so the rule enforces it from now on.",
		})
	}
	return out
}

// dataScopeNames collects the names this file declares with a DataScope type:
// parameters, results, variables and struct fields.
func dataScopeNames(file *ast.File) map[string]bool {
	names := map[string]bool{}
	addFields := func(fields *ast.FieldList) {
		if fields == nil {
			return
		}
		for _, f := range fields.List {
			if isDataScopeType(f.Type) {
				for _, n := range f.Names {
					names[n.Name] = true
				}
			}
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.FuncType:
			addFields(v.Params)
			addFields(v.Results)
		case *ast.StructType:
			addFields(v.Fields)
		case *ast.ValueSpec:
			if isDataScopeType(v.Type) {
				for _, n := range v.Names {
					names[n.Name] = true
				}
			}
		}
		return true
	})
	return names
}

func isDataScopeType(expr ast.Expr) bool {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name == "DataScope"
	case *ast.SelectorExpr:
		return t.Sel.Name == "DataScope"
	case *ast.StarExpr:
		return isDataScopeType(t.X)
	}
	return false
}

// isDataScopeExpr reports whether expr denotes a DataScope: a declared name, a
// field of that name (x.scope), or a call to a scope constructor.
func isDataScopeExpr(expr ast.Expr, names map[string]bool) bool {
	switch e := expr.(type) {
	case *ast.Ident:
		return names[e.Name]
	case *ast.SelectorExpr:
		return names[e.Sel.Name]
	case *ast.ParenExpr:
		return isDataScopeExpr(e.X, names)
	case *ast.CallExpr:
		switch fn := e.Fun.(type) {
		case *ast.Ident:
			return fn.Name == "TenantScope" || fn.Name == "PlatformScope"
		case *ast.SelectorExpr:
			return fn.Sel.Name == "TenantScope" || fn.Sel.Name == "PlatformScope"
		}
	}
	return false
}
