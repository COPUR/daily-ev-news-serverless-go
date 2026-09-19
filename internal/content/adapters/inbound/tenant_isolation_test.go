package inbound_test

import (
	"encoding/json"
	"testing"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The isolation property of the local development principal source is that it
// adds no authority. It establishes a subject and nothing else, so no value a
// caller can put in a credential can select a tenant, carry a grant or claim a
// cell. These tests fail if that ever stops being true.

// TestTenantIsolationALocalCredentialCannotCarryTenantIdentity proves a
// credential naming a tenant is refused outright rather than having the claim
// ignored. Ignoring it would be enough today, but it would leave a field that a
// later change could start reading.
func TestTenantIsolationALocalCredentialCannotCarryTenantIdentity(t *testing.T) {
	key := testKey(0x2b)
	pair := tenanttest.Paired(t)
	verifier := newVerifier(t, key, sk.NewFixedClock(tokenNow), tenanttest.CellPrimary)

	for _, claim := range []string{"tenantId", "tenant_id", "tnt", "tenant"} {
		t.Run(claim, func(t *testing.T) {
			raw, err := json.Marshal(map[string]any{
				"sub": pair.A.Principal.Subject, "sid": "ses-local-1",
				"iat": tokenNow.Unix(), "exp": tokenNow.Add(5 * time.Minute).Unix(),
				claim: tenanttest.TenantARaw,
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, admitted := serve(t, verifier, "Local "+signRaw(key, raw)); admitted {
				t.Fatalf("a credential carrying %q was admitted", claim)
			}
		})
	}
}

// TestTenantIsolationALocalCredentialCannotCarryGrants proves authorization
// cannot arrive in the credential. Grants are Tenant Management's to state on
// the admission decision; a grant in a token is a copy of that fact at best.
func TestTenantIsolationALocalCredentialCannotCarryGrants(t *testing.T) {
	key := testKey(0x2b)
	pair := tenanttest.Paired(t)
	verifier := newVerifier(t, key, sk.NewFixedClock(tokenNow), tenanttest.CellPrimary)

	for _, claim := range []string{"grants", "scope", "permissions", "membershipVersion"} {
		t.Run(claim, func(t *testing.T) {
			raw, err := json.Marshal(map[string]any{
				"sub": pair.A.Principal.Subject, "sid": "ses-local-1",
				"iat": tokenNow.Unix(), "exp": tokenNow.Add(5 * time.Minute).Unix(),
				claim: []string{"editorial:review"},
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, admitted := serve(t, verifier, "Local "+signRaw(key, raw)); admitted {
				t.Fatalf("a credential carrying %q was admitted", claim)
			}
		})
	}
}

// TestTenantIsolationALocalCredentialCannotChooseItsPlacement proves placement
// is what the runtime observed, not what the caller said. A caller that could
// name its cell could defeat the placement fence in NewTenantContext.
func TestTenantIsolationALocalCredentialCannotChooseItsPlacement(t *testing.T) {
	key := testKey(0x2b)
	pair := tenanttest.Paired(t)
	verifier := newVerifier(t, key, sk.NewFixedClock(tokenNow), tenanttest.CellPrimary)

	// A placement claim is refused rather than read.
	raw, err := json.Marshal(map[string]any{
		"sub": pair.A.Principal.Subject, "sid": "ses-local-1",
		"iat": tokenNow.Unix(), "exp": tokenNow.Add(5 * time.Minute).Unix(),
		"placement": tenanttest.CellSecondary,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, admitted := serve(t, verifier, "Local "+signRaw(key, raw)); admitted {
		t.Fatal("a credential naming its own placement was admitted")
	}

	// And the placement the principal carries is the configured one.
	principal, admitted := serve(t, verifier, "Local "+sign(t, key, pair.A.Principal.Subject, "ses-local-1", tokenNow, 5*time.Minute))
	if !admitted {
		t.Fatal("a valid credential was refused")
	}
	if principal.Placement != tenanttest.CellPrimary {
		t.Fatalf("placement = %q, want the runtime's %q", principal.Placement, tenanttest.CellPrimary)
	}
}

// TestTenantIsolationLocalCredentialKeysAreNotInterchangeable proves one
// deployment's key does not verify another's credential. Without this, every
// developer holding any key could mint a principal for every other environment
// that enabled this source.
func TestTenantIsolationLocalCredentialKeysAreNotInterchangeable(t *testing.T) {
	keyA, keyB := testKey(0x2b), testKey(0x5c)
	pair := tenanttest.Paired(t)
	clock := sk.NewFixedClock(tokenNow)

	tokenA := sign(t, keyA, pair.A.Principal.Subject, "ses-local-a", tokenNow, 5*time.Minute)
	tokenB := sign(t, keyB, pair.B.Principal.Subject, "ses-local-b", tokenNow, 5*time.Minute)

	verifierA := newVerifier(t, keyA, clock, tenanttest.CellPrimary)
	verifierB := newVerifier(t, keyB, clock, tenanttest.CellSecondary)

	if _, admitted := serve(t, verifierA, "Local "+tokenB); admitted {
		t.Error("the credential minted for the other key was admitted")
	}
	if _, admitted := serve(t, verifierB, "Local "+tokenA); admitted {
		t.Error("the credential minted for the other key was admitted")
	}

	// Each verifier still accepts its own, so the refusals above are the key
	// separating them rather than both credentials being invalid.
	if principal, admitted := serve(t, verifierA, "Local "+tokenA); !admitted || principal.Subject != pair.A.Principal.Subject {
		t.Errorf("verifier A did not admit its own credential: admitted=%v subject=%q", admitted, principal.Subject)
	}
	if principal, admitted := serve(t, verifierB, "Local "+tokenB); !admitted || principal.Subject != pair.B.Principal.Subject {
		t.Errorf("verifier B did not admit its own credential: admitted=%v subject=%q", admitted, principal.Subject)
	}
}

// TestTenantIsolationALocalCredentialEstablishesOnlySubjectAndSession is the
// positive statement of the same rule: what a verified credential produces is
// a Principal with a subject, a session and the runtime's placement, and every
// other field of the shared kernel's tenancy model is left for admission.
func TestTenantIsolationALocalCredentialEstablishesOnlySubjectAndSession(t *testing.T) {
	key := testKey(0x2b)
	pair := tenanttest.Paired(t)
	verifier := newVerifier(t, key, sk.NewFixedClock(tokenNow), tenanttest.CellPrimary)

	principal, admitted := serve(t, verifier, "Local "+sign(t, key, pair.A.Principal.Subject, "ses-local-1", tokenNow, 5*time.Minute))
	if !admitted {
		t.Fatal("a valid credential was refused")
	}
	if principal.Subject != pair.A.Principal.Subject || principal.SessionId != "ses-local-1" {
		t.Fatalf("principal = %+v, want subject %q and session %q", principal, pair.A.Principal.Subject, "ses-local-1")
	}
	if !principal.Verified {
		t.Error("the principal was not marked verified by WithVerifiedPrincipal")
	}

	// A principal alone admits nothing: deriving a context from it without an
	// admission decision still fails closed.
	if _, err := sk.NewTenantContext(principal, sk.AdmissionDecision{}, tokenNow, tenanttest.AdmissionStaleness); err == nil {
		t.Fatal("a principal with no admission decision produced a usable tenant context")
	}
}
