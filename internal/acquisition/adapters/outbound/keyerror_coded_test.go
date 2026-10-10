package outbound_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpjson"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// KeyError is declared where no inbound adapter's typedCause can name it, so
// it reaches a log line through httpjson.Coded (N-67).
var _ httpjson.Coded = (*outbound.KeyError)(nil)

// A key refusal logs as its code and detail, under whatever wraps it, and
// never as *outbound.KeyError.
func TestAKeyRefusalIsLoggedByCodeAndDetail(t *testing.T) {
	got := httpjson.Cause(fmt.Errorf("storing: %w", outbound.ErrUnscoped), nil)
	if want := "*fmt.wrapError <- " + outbound.ErrUnscoped.Error(); got != want {
		t.Errorf("Cause = %q, want %q", got, want)
	}
}

// Tenant A and Tenant B each get their own key. The platform scope and no
// scope are refused, and the refusal's log line leads with a code, names
// neither tenant, and is never a bare type name.
func TestTenantIsolationKeyRefusalsAreLoggedByCodeAndNameNoTenant(t *testing.T) {
	p := tenanttest.Paired(t)
	id, err := domain.ParseSourcePolicyId("src_0000000000000000000001")
	if err != nil {
		t.Fatal(err)
	}
	build := func(scope sk.DataScope) (string, error) {
		key, err := outbound.PolicyPartitionKey(scope, id)
		return fmt.Sprint(key), err
	}
	keyA, errA := build(p.A.Scope)
	keyB, errB := build(p.B.Scope)
	if errA != nil || errB != nil || keyA == keyB {
		t.Fatalf("A: %q %v; B: %q %v", keyA, errA, keyB, errB)
	}
	for _, refusal := range []struct {
		name  string
		scope sk.DataScope
		code  string
	}{
		{"platform", p.Platform.Scope, "key_scope_wrong"},
		{"no scope", sk.DataScope{}, "key_scope_missing"},
	} {
		t.Run(refusal.name, func(t *testing.T) {
			_, err := build(refusal.scope)
			if err == nil {
				t.Fatal("refused nothing")
			}
			var coded httpjson.Coded
			if !errors.As(err, &coded) {
				t.Fatalf("%T is not httpjson.Coded", err)
			}
			rendered := httpjson.Cause(err, nil)
			if !strings.HasPrefix(rendered, refusal.code) {
				t.Errorf("rendered %q, want it to lead with %q", rendered, refusal.code)
			}
			for _, forbidden := range []string{tenanttest.TenantARaw, tenanttest.TenantBRaw, "*outbound.KeyError", "*keygrammar.Error"} {
				if strings.Contains(rendered, forbidden) {
					t.Errorf("rendered %q carries %q", rendered, forbidden)
				}
			}
		})
	}
}
