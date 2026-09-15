package main

import (
	"fmt"
	"go/ast"
	"go/token"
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
// a function or port method that takes a request context must also take the
// scope that request was admitted to, as its own parameter.
//
// The rule is keyed on context.Context rather than on being exported. A
// context parameter is what marks a function as serving one request, and a
// request-serving function without a scope is the scope-less overload the
// standard forbids — the shape a caller can invoke having forgotten which
// tenant it is acting for.
//
// It applies to the application layer only. A domain function takes no request
// context at all, and an inbound adapter legitimately holds a context before it
// has built a scope: building one from the verified principal is its job.
func checkScopeParameters(rel string, file *ast.File, line func(token.Pos) int) []finding {
	var out []finding
	report := func(kind, name string, pos token.Pos) {
		out = append(out, finding{
			rule: "scope-parameter", file: rel, line: line(pos),
			detail: fmt.Sprintf("%s %s takes a context.Context but no explicit scope", kind, name),
			reason: "every tenant-owned entry point takes TenantContext or a DataScope as its own parameter (P-06)",
		})
	}
	ast.Inspect(file, func(node ast.Node) bool {
		switch decl := node.(type) {
		case *ast.FuncDecl:
			if violatesScopeRule(decl.Type) {
				report("function", decl.Name.Name, decl.Pos())
			}
		case *ast.InterfaceType:
			for _, method := range decl.Methods.List {
				signature, ok := method.Type.(*ast.FuncType)
				if !ok || len(method.Names) == 0 {
					continue
				}
				if violatesScopeRule(signature) {
					report("port method", method.Names[0].Name, method.Pos())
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
func violatesScopeRule(signature *ast.FuncType) bool {
	if !takesContext(signature) || takesScope(signature) {
		return false
	}
	return !returnsAdmissionResult(signature)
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

func takesContext(signature *ast.FuncType) bool {
	return hasParameter(signature, func(selector *ast.SelectorExpr) bool {
		pkg, ok := selector.X.(*ast.Ident)
		return ok && pkg.Name == "context" && selector.Sel.Name == "Context"
	})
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
func checkContextValues(rel string, file *ast.File, line func(token.Pos) int) []finding {
	var out []finding
	report := func(detail string, pos token.Pos) {
		out = append(out, finding{
			rule: "context-value", file: rel, line: line(pos), detail: detail,
			reason: "pass the scope, identity or principal as a parameter (P-06)",
		})
	}
	// Identifiers declared as context.Context parameters, so that a Value call
	// on an unrelated type is not mistaken for a context read.
	contexts := map[string]bool{}
	ast.Inspect(file, func(node ast.Node) bool {
		signature, ok := signatureOf(node)
		if !ok || signature.Params == nil {
			return true
		}
		for _, field := range signature.Params.List {
			selector, ok := field.Type.(*ast.SelectorExpr)
			if !ok {
				continue
			}
			pkg, ok := selector.X.(*ast.Ident)
			if !ok || pkg.Name != "context" || selector.Sel.Name != "Context" {
				continue
			}
			for _, name := range field.Names {
				contexts[name.Name] = true
			}
		}
		return true
	})
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		receiver, ok := selector.X.(*ast.Ident)
		if !ok {
			return true
		}
		switch {
		case receiver.Name == "context" && selector.Sel.Name == "WithValue":
			report("context.WithValue hides what a signature should say", call.Pos())
		case contexts[receiver.Name] && selector.Sel.Name == "Value":
			report(receiver.Name+".Value reads what a signature should say", call.Pos())
		}
		return true
	})
	return out
}

func signatureOf(node ast.Node) (*ast.FuncType, bool) {
	switch typed := node.(type) {
	case *ast.FuncDecl:
		return typed.Type, true
	case *ast.FuncLit:
		return typed.Type, true
	case *ast.Field:
		signature, ok := typed.Type.(*ast.FuncType)
		return signature, ok
	}
	return nil, false
}
