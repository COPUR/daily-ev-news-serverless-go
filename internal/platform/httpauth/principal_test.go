package httpauth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

func TestRequestContextPrincipalsReadsOnlyWhatTheVerifierEstablished(t *testing.T) {
	source := httpauth.RequestContextPrincipals{}

	bare := httptest.NewRequest(http.MethodGet, "/v1/tenants/x/articles", nil)
	if _, err := source.Principal(bare); err == nil {
		t.Error("a request with no verified principal was accepted")
	}

	// A header cannot put a principal in the context: only the transport that
	// verified the token can, through WithVerifiedPrincipal.
	spoofed := httptest.NewRequest(http.MethodGet, "/v1/tenants/x/articles", nil)
	spoofed.Header.Set("X-Subject", "sub-1042")
	spoofed.Header.Set("X-Verified", "true")
	if _, err := source.Principal(spoofed); err == nil {
		t.Error("headers were read as a principal")
	}

	verified := bare.WithContext(httpauth.WithVerifiedPrincipal(context.Background(),
		sk.Principal{Subject: "sub-1042", SessionId: "ses-7", Placement: "cell-01"}))
	got, err := source.Principal(verified)
	if err != nil {
		t.Fatalf("Principal: %v", err)
	}
	if !got.Verified || got.Subject != "sub-1042" || got.Placement != "cell-01" {
		t.Errorf("principal = %+v", got)
	}

	// An anonymous principal is not a principal, even placed by the transport.
	anonymous := bare.WithContext(httpauth.WithVerifiedPrincipal(context.Background(), sk.Principal{}))
	if _, err := source.Principal(anonymous); err == nil {
		t.Error("an anonymous principal was accepted")
	}
}

// TestAPrincipalPlacedUnderAnotherKeyIsNotRead is the reason this package
// exists. A verifier and a handler in different packages must agree on the key,
// and the only way two packages can is for one package to own it.
func TestAPrincipalPlacedUnderAnotherKeyIsNotRead(t *testing.T) {
	type otherKey struct{}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r = r.WithContext(context.WithValue(r.Context(), otherKey{}, sk.Principal{Subject: "sub-1", Verified: true}))
	if _, err := (httpauth.RequestContextPrincipals{}).Principal(r); err == nil {
		t.Fatal("a principal under a foreign key was read as verified")
	}
}
