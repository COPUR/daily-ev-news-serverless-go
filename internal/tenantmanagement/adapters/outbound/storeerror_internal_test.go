package outbound

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
)

// Every refusal this adapter declares is an application.StoreError with its
// own reason (N-67), so a log line names it by reason and fixed detail rather
// than as *errors.errorString.
func TestEveryStoreRefusalHasItsReason(t *testing.T) {
	cases := map[application.StoreReason]error{
		application.StoreUnscoped:              ErrUnscoped,
		application.StorePlatformScope:         errPlatformScope,
		application.StoreUnkeyable:             errUnkeyable,
		application.StoreKeyNotBuilt:           errKeyNotBuilt,
		application.StoreRecordInvalid:         errStoredRecord,
		application.StoreRecordScope:           errRecordScope,
		application.StoreNoReservation:         errNoReservation,
		application.StoreInventoryEntryInvalid: errInventoryEntry,
	}
	for reason, sentinel := range cases {
		t.Run(string(reason), func(t *testing.T) {
			requireStoreReason(t, sentinel, reason)
		})
	}
}

// Tenant A, Tenant B and the platform scope. Each tenant's scope passes the
// scope check, and a refusal of the platform scope or of no scope names
// neither tenant. A blank allowlist entry under either tenant is refused by
// reason, with the same detail for both.
func TestTenantIsolationStoreRefusalsNameNoTenant(t *testing.T) {
	p := tenanttest.Paired(t)
	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		if tenant, err := requireTenant(f.Scope); err != nil || tenant != f.Tenant {
			t.Fatalf("%s: requireTenant = %v, %v", f.Name, tenant, err)
		}
	}
	_, err := requireTenant(p.Platform.Scope)
	platform := requireStoreReason(t, err, application.StorePlatformScope)
	_, err = requireTenant(sk.DataScope{})
	unscoped := requireStoreReason(t, err, application.StoreUnscoped)

	store := NewMemoryStore()
	var blank []string
	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		failure := requireStoreReason(t, store.Allow(f.Scope, sk.SystemService(" "), "content.drafts"), application.StoreAllowlistEntryBlank)
		blank = append(blank, failure.Detail())
	}
	if blank[0] != blank[1] {
		t.Errorf("the same refusal differs by tenant: %q, %q", blank[0], blank[1])
	}

	for _, detail := range append(blank, platform.Detail(), unscoped.Detail()) {
		for _, forbidden := range []string{tenanttest.TenantARaw, tenanttest.TenantBRaw, tenanttest.SubjectA, tenanttest.SubjectB} {
			if strings.Contains(detail, forbidden) {
				t.Errorf("Detail() %q carries %q", detail, forbidden)
			}
		}
	}
}

// The repeated-failure rule: untyped errors reached this adapter's log path
// once, after N-67's inventory had counted three of them. A new errors.New or
// fmt.Errorf in a non-test file of this package fails here rather than in an
// operator's log line.
func TestNoUntypedErrorIsConstructedInThisAdapter(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	checked := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		source, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		file, err := parser.ParseFile(fset, name, source, 0)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := selector.X.(*ast.Ident)
			if ok && ((pkg.Name == "errors" && selector.Sel.Name == "New") || (pkg.Name == "fmt" && selector.Sel.Name == "Errorf")) {
				t.Errorf("%s: %s.%s builds an untyped error; return an application.StoreError", fset.Position(call.Pos()), pkg.Name, selector.Sel.Name)
			}
			return true
		})
	}
	if checked == 0 {
		t.Fatal("no source files were read; the test is not reading this package")
	}
}

func requireStoreReason(t *testing.T, err error, reason application.StoreReason) *application.StoreError {
	t.Helper()
	var failure *application.StoreError
	if !errors.As(err, &failure) {
		t.Fatalf("err = %v (%T), want an application.StoreError", err, err)
	}
	if failure.Reason != reason {
		t.Fatalf("reason = %q, want %q", failure.Reason, reason)
	}
	return failure
}
