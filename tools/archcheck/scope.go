package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// scopeTypeNames are the shared-kernel types that carry or confer a data
// scope. A function that takes one of these has said, in its signature, which
// scope it acts in.
//
// They are matched on the selector name, so an aliased import of the shared
// kernel does not defeat the rule. TenantScope and PlatformScope are absent on
// purpose: in this kernel they are constructors that return a DataScope, not
// types a parameter can have.
var scopeTypeNames = map[string]bool{
	"DataScope":         true,
	"TenantContext":     true,
	"AdmissionDecision": true,
}

// admissionResultNames are the return types that exempt a function from
// needing a scope parameter. Admission is where a scope comes from, so the
// function that produces one cannot already hold one (P-07).
//
// There are two because the platform admits two kinds of principal to
// different results. An actor is admitted to an AdmissionDecision, which the
// kernel then turns into a context against the principal that asked. A system
// actor holds no membership, so there is no subject and no membership version
// for a decision to carry and nothing for the kernel to check it against; it
// is admitted straight to a TenantContext instead. Exempting only the first
// would force the second to take the scope it exists to derive.
//
// The exemption stays narrow in the way that matters: it is keyed on
// producing one of these, and a function that produces a scope while taking
// none is admission by definition. Everything else in the application layer
// that holds a request context must still name its scope.
var admissionResultNames = map[string]bool{
	"AdmissionDecision": true,
	"TenantContext":     true,
}

// checkScopeParameters enforces the scope-first rule in the application layer:
// a function that takes a request context, and a port method that reaches an
// adapter, must also take the scope it acts in, as its own parameter.
//
// For a function the rule is keyed on context.Context rather than on being
// exported. A context parameter is what marks a function as serving one
// request, and a request-serving function without a scope is the scope-less
// overload the standard forbids — the shape a caller can invoke having
// forgotten which tenant it is acting for. A port method is held to more than
// that; see violatesPortRule.
//
// It applies to the application layer only. A domain function takes no request
// context at all, and an inbound adapter legitimately holds a context before it
// has built a scope: building one from the verified principal is its job.
func checkScopeParameters(rel string, file *ast.File, line func(token.Pos) int) []finding {
	var out []finding
	ctx := contextImportOf(file)
	report := func(detail string, pos token.Pos) {
		out = append(out, finding{
			rule: "scope-parameter", file: rel, line: line(pos), detail: detail,
			reason: "every tenant-owned entry point takes TenantContext or a DataScope as its own parameter (P-06)",
		})
	}
	ast.Inspect(file, func(node ast.Node) bool {
		switch decl := node.(type) {
		case *ast.FuncDecl:
			if violatesScopeRule(decl.Type, ctx) {
				report(fmt.Sprintf("function %s takes a context.Context but no explicit scope", decl.Name.Name), decl.Pos())
			}
		case *ast.InterfaceType:
			for _, method := range decl.Methods.List {
				signature, ok := method.Type.(*ast.FuncType)
				if !ok || len(method.Names) == 0 {
					continue
				}
				if violatesPortRule(signature, ctx) {
					report(fmt.Sprintf("port method %s takes no explicit scope", method.Names[0].Name), method.Pos())
				}
			}
		}
		return true
	})
	return out
}

// violatesScopeRule reports whether a signature serves a request without
// saying which scope it serves it in. The admission exemption is narrow by
// design: returning a scope while taking none is a lookup that crosses
// tenants, so only producing a decision qualifies.
func violatesScopeRule(signature *ast.FuncType, ctx contextImport) bool {
	if !takesContext(signature, ctx) || takesScope(signature) {
		return false
	}
	return !returnsAdmissionResult(signature)
}

// violatesPortRule reports whether a method of an interface declared in the
// application layer — a port — reaches an adapter without naming its scope.
//
// Whether the method takes a context.Context is not the test. A port that
// drops its context has not stopped reaching a store; it has only stopped
// being checked. So a port method must take a scope when it takes a context,
// when it is handed anything at all, or when it can fail: each of those is a
// call that reads, writes or selects something through an adapter.
//
// What is left is a method that is handed nothing and cannot fail — a clock's
// Now, an identifier source's New, a sealed interface's marker, a String.
// Those reach no tenant-owned data and are not held to the rule. A
// zero-argument, error-free method that nonetheless returns tenant-owned data
// is the known limit of reading signatures without types.
func violatesPortRule(signature *ast.FuncType, ctx contextImport) bool {
	if takesScope(signature) || returnsAdmissionResult(signature) {
		return false
	}
	if takesContext(signature, ctx) {
		return true
	}
	if signature.Params != nil && len(signature.Params.List) > 0 {
		return true
	}
	return returnsError(signature)
}

func returnsError(signature *ast.FuncType) bool {
	if signature == nil || signature.Results == nil {
		return false
	}
	for _, field := range signature.Results.List {
		if ident, ok := field.Type.(*ast.Ident); ok && ident.Name == "error" {
			return true
		}
	}
	return false
}

func returnsAdmissionResult(signature *ast.FuncType) bool {
	if signature == nil || signature.Results == nil {
		return false
	}
	for _, field := range signature.Results.List {
		expr := field.Type
		if star, ok := expr.(*ast.StarExpr); ok {
			expr = star.X
		}
		if selector, ok := expr.(*ast.SelectorExpr); ok && admissionResultNames[selector.Sel.Name] {
			return true
		}
	}
	return false
}

// contextImport records how one file refers to the standard library's context
// package. It is resolved from the import path, never from the local name: an
// import renamed to ctxpkg is still the context package, and an unrelated
// package imported under the name context is not.
type contextImport struct {
	names map[string]bool // local names bound to the path "context"
	dot   bool            // imported with ".", so Context and WithValue appear bare
}

func contextImportOf(file *ast.File) contextImport {
	ctx := contextImport{names: map[string]bool{}}
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil || path != "context" {
			continue
		}
		switch {
		case spec.Name == nil:
			ctx.names["context"] = true
		case spec.Name.Name == ".":
			ctx.dot = true
		case spec.Name.Name != "_":
			ctx.names[spec.Name.Name] = true
		}
	}
	return ctx
}

// member reports whether expr names the exported member name of the context
// package, however the file imported it.
func (ctx contextImport) member(expr ast.Expr, name string) bool {
	switch typed := expr.(type) {
	case *ast.SelectorExpr:
		pkg, ok := typed.X.(*ast.Ident)
		return ok && ctx.names[pkg.Name] && typed.Sel.Name == name
	case *ast.Ident:
		return ctx.dot && typed.Name == name
	}
	return false
}

// isContextType reports whether a type expression is context.Context.
func (ctx contextImport) isContextType(expr ast.Expr) bool {
	return ctx.member(expr, "Context")
}

func takesContext(signature *ast.FuncType, ctx contextImport) bool {
	if signature == nil || signature.Params == nil {
		return false
	}
	for _, field := range signature.Params.List {
		if ctx.isContextType(field.Type) {
			return true
		}
	}
	return false
}

func takesScope(signature *ast.FuncType) bool {
	return hasParameter(signature, func(selector *ast.SelectorExpr) bool {
		return scopeTypeNames[selector.Sel.Name]
	})
}

func hasParameter(signature *ast.FuncType, match func(*ast.SelectorExpr) bool) bool {
	if signature == nil || signature.Params == nil {
		return false
	}
	for _, field := range signature.Params.List {
		expr := field.Type
		for {
			switch typed := expr.(type) {
			case *ast.StarExpr:
				expr = typed.X
				continue
			case *ast.SelectorExpr:
				if match(typed) {
					return true
				}
			}
			break
		}
	}
	return false
}

// checkContextValues forbids carrying anything in a context.Context value
// inside the domain and application layers.
//
// Scope, tenant identity and the principal travel as parameters. A value a
// caller may omit is a value a caller will omit, and a value read out of a
// context cannot be seen in a signature, so nothing downstream can be reviewed
// for taking it.
//
// A Value call is a context read when it takes the single key argument
// Context.Value takes and its receiver is recognisably a context. Without type
// information, recognisably means one of: an identifier declared as a
// context.Context in this file (a parameter, a variable, or one assigned from
// another context expression); a struct field or package variable declared as
// one anywhere in the package; a call to a zero-argument Context() method, as
// on *http.Request; or a context-package constructor such as Background(). The
// receiver requirement keeps reflect.Value and user-defined Value methods out
// of it, and the one-argument requirement keeps driver.Valuer's Value() out.
func checkContextValues(rel string, file *ast.File, declared contextDeclarations, line func(token.Pos) int) []finding {
	var out []finding
	report := func(detail string, pos token.Pos) {
		out = append(out, finding{
			rule: "context-value", file: rel, line: line(pos), detail: detail,
			reason: "pass the scope, identity or principal as a parameter (P-06)",
		})
	}
	ctx := contextImportOf(file)
	locals := map[string]bool{}
	for name := range declared.variables {
		locals[name] = true
	}
	isContext := func(expr ast.Expr) bool { return isContextExpr(expr, ctx, locals, declared.fields) }
	// Collect first, so a Value call is judged against every declaration in
	// the file rather than only those above it.
	ast.Inspect(file, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.Field:
			if ctx.isContextType(typed.Type) {
				for _, name := range typed.Names {
					locals[name.Name] = true
				}
			}
		case *ast.ValueSpec:
			if typed.Type != nil && ctx.isContextType(typed.Type) {
				for _, name := range typed.Names {
					locals[name.Name] = true
				}
			}
		case *ast.AssignStmt:
			if len(typed.Lhs) != len(typed.Rhs) {
				return true
			}
			for i, rhs := range typed.Rhs {
				if ident, ok := typed.Lhs[i].(*ast.Ident); ok && isContext(rhs) {
					locals[ident.Name] = true
				}
			}
		}
		return true
	})
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if ctx.member(call.Fun, "WithValue") {
			report("context.WithValue hides what a signature should say", call.Pos())
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || selector.Sel.Name != "Value" || len(call.Args) != 1 {
			return true
		}
		if isContext(selector.X) {
			report(describe(selector.X)+".Value reads what a signature should say", call.Pos())
		}
		return true
	})
	return out
}

// contextConstructors are the context-package functions that return exactly
// one context.Context, so that a call to one can be a Value receiver directly.
var contextConstructors = []string{"Background", "TODO", "WithoutCancel", "WithValue"}

func isContextExpr(expr ast.Expr, ctx contextImport, locals, fields map[string]bool) bool {
	switch typed := expr.(type) {
	case *ast.ParenExpr:
		return isContextExpr(typed.X, ctx, locals, fields)
	case *ast.Ident:
		return locals[typed.Name]
	case *ast.SelectorExpr:
		return fields[typed.Sel.Name]
	case *ast.CallExpr:
		if selector, ok := typed.Fun.(*ast.SelectorExpr); ok && selector.Sel.Name == "Context" && len(typed.Args) == 0 {
			return true
		}
		for _, name := range contextConstructors {
			if ctx.member(typed.Fun, name) {
				return true
			}
		}
	}
	return false
}

// describe names a Value receiver for the finding.
func describe(expr ast.Expr) string {
	switch typed := expr.(type) {
	case *ast.Ident:
		return typed.Name
	case *ast.SelectorExpr:
		return describe(typed.X) + "." + typed.Sel.Name
	case *ast.CallExpr:
		return describe(typed.Fun) + "()"
	case *ast.ParenExpr:
		return describe(typed.X)
	}
	return "a context"
}

// contextDeclarations are the names a package declares as a context.Context
// outside any function body: struct fields, matched by the field name of a
// selector, and package-level variables, matched by identifier.
type contextDeclarations struct {
	fields    map[string]bool
	variables map[string]bool
}

// contextDeclarationsIn reads every non-test Go file in dir. Each file's own
// import of the context package decides what counts as context.Context in it.
func contextDeclarationsIn(dir string) (contextDeclarations, error) {
	declared := contextDeclarations{fields: map[string]bool{}, variables: map[string]bool{}}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return declared, err
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			return declared, err
		}
		ctx := contextImportOf(file)
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.VAR {
				continue
			}
			for _, spec := range gen.Specs {
				value, ok := spec.(*ast.ValueSpec)
				if !ok || value.Type == nil || !ctx.isContextType(value.Type) {
					continue
				}
				for _, ident := range value.Names {
					declared.variables[ident.Name] = true
				}
			}
		}
		ast.Inspect(file, func(node ast.Node) bool {
			structure, ok := node.(*ast.StructType)
			if !ok {
				return true
			}
			for _, field := range structure.Fields.List {
				if !ctx.isContextType(field.Type) {
					continue
				}
				for _, ident := range field.Names {
					declared.fields[ident.Name] = true
				}
				if len(field.Names) == 0 {
					// An embedded context.Context is reached as .Context.
					declared.fields["Context"] = true
				}
			}
			return true
		})
	}
	return declared, nil
}
