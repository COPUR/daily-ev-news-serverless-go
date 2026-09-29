package main

import (
	"go/ast"
	"go/token"
	"strings"
)

// loggerMethods are the *slog.Logger methods that write a record. A call to
// one of them with at least one argument is a log call whatever the receiver
// is named; with none it is not, which is what tells `log.Error("…")` from
// `err.Error()`.
var loggerMethods = map[string]bool{
	"Debug": true, "Info": true, "Warn": true, "Error": true,
	"DebugContext": true, "InfoContext": true, "WarnContext": true, "ErrorContext": true,
	"Log": true, "LogAttrs": true,
}

// checkLoggedCauses finds an error's own text on its way into a log record
// (rule log-cause). It reads syntax, not types, so it names two shapes:
//
//   - an Error() call anywhere in a log call's arguments —
//     slog.String("cause", err.Error()), or fmt.Sprint(err.Error()) inside one;
//   - an error-named value (err, cause, or a name ending in Err) handed to a
//     log call, or to fmt inside one, which renders it through Error() —
//     slog.Any("error", err), log.Warn("refused", "cause", cause).
//
// A value passed to any other function first is not flagged: causeFor(err) is
// exactly how a cause is meant to reach a log.
func checkLoggedCauses(rel, reason string, file *ast.File, line func(token.Pos) int) []finding {
	var out []finding
	flag := func(pos token.Pos, detail string) {
		out = append(out, finding{rule: "log-cause", file: rel, line: line(pos), detail: detail, reason: reason})
	}
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || !isLogCall(call) {
			return true
		}
		for _, arg := range call.Args {
			inspectLoggedValue(arg, true, flag)
		}
		// The arguments were walked above, nested log calls included; walking
		// them again would report one defect twice.
		return false
	})
	return out
}

// inspectLoggedValue walks one argument of a log call. direct says whether a
// bare identifier here is itself rendered into the record.
func inspectLoggedValue(expr ast.Expr, direct bool, flag func(token.Pos, string)) {
	switch x := expr.(type) {
	case *ast.Ident:
		if direct && isErrorName(x.Name) {
			flag(x.Pos(), "the error "+x.Name+" is written to a log, which renders its Error() text; log causeFor("+x.Name+")")
		}
	case *ast.CallExpr:
		if sel, ok := x.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Error" && len(x.Args) == 0 {
			flag(x.Pos(), "an error's Error() text is written to a log; log causeFor(err)")
			return
		}
		// A nested log call (slog.String inside WarnContext) and fmt's
		// formatting both render what they are given; any other function is
		// the one deciding what reaches the record.
		renders := isLogCall(x) || isFmtCall(x)
		for _, arg := range x.Args {
			inspectLoggedValue(arg, renders, flag)
		}
	case *ast.UnaryExpr:
		inspectLoggedValue(x.X, direct, flag)
	case *ast.ParenExpr:
		inspectLoggedValue(x.X, direct, flag)
	case *ast.CompositeLit:
		for _, elt := range x.Elts {
			inspectLoggedValue(elt, direct, flag)
		}
	case *ast.KeyValueExpr:
		inspectLoggedValue(x.Value, direct, flag)
	case *ast.BinaryExpr:
		inspectLoggedValue(x.X, false, flag)
		inspectLoggedValue(x.Y, false, flag)
	}
}

func isLogCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "slog" {
		return true
	}
	return loggerMethods[sel.Sel.Name] && len(call.Args) > 0
}

func isFmtCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "fmt"
}

func isErrorName(name string) bool {
	return name == "err" || name == "cause" || strings.HasSuffix(name, "Err")
}
