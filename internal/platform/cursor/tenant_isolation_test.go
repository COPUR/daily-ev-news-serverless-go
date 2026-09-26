package cursor_test

import (
	"errors"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/cursor"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// A cursor is bound to the scope it was issued under. The two tenants page
// the same listing with the same filter and the same inner key, so only the
// scope can tell their cursors apart.
func TestTenantIsolationACursorOpensOnlyUnderTheScopeItWasSealedFor(t *testing.T) {
	p := tenanttest.Paired(t)
	s := sealer(t, ring(t, fixedKey(t, "k1", "one")))
	scopes := map[string]sk.DataScope{"tenant A": p.A.Scope, "tenant B": p.B.Scope, "platform": p.Platform.Scope}
	for issuedName, issued := range scopes {
		sealed := mustSeal(t, s, issued, drafts, inner)
		for presentedName, presented := range scopes {
			_, err := s.Open(presented, drafts, sealed)
			if issuedName == presentedName {
				if err != nil {
					t.Errorf("%s's own cursor was refused: %v", issuedName, err)
				}
				continue
			}
			if !errors.Is(err, cursor.ErrSignatureInvalid) {
				t.Errorf("%s's cursor presented under %s: %v, want signature invalid", issuedName, presentedName, err)
			}
		}
	}
}

// Identical inputs under two tenants seal to two different tokens, so a
// token observed under one tenant says nothing about the other's.
func TestTenantIsolationIdenticalInputsSealToDifferentTokensPerTenant(t *testing.T) {
	p := tenanttest.Paired(t)
	s := sealer(t, ring(t, fixedKey(t, "k1", "one")))
	a := mustSeal(t, s, p.A.Scope, drafts, inner)
	b := mustSeal(t, s, p.B.Scope, drafts, inner)
	platform := mustSeal(t, s, p.Platform.Scope, drafts, inner)
	if a == b || a == platform || b == platform {
		t.Fatal("two scopes sealed the same inputs to the same token")
	}
}
