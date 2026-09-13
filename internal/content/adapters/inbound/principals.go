package inbound

import (
	"context"
	"errors"
	"net/http"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// principalKey is unexported, so only the transport that verified the token can
// place a principal in a request context, and no other package can forge one.
type principalKey struct{}

// ErrNoVerifiedPrincipal is returned when a request arrives without one.
var ErrNoVerifiedPrincipal = errors.New("inbound: the request carries no verified principal")

// WithVerifiedPrincipal attaches a principal that a token verifier has already
// checked — signature, audience, expiry — to a request context.
//
// This is called by the Lambda authorizer adapter or the local token middleware,
// never by a handler, and never from a request header: a header is caller-supplied
// data at some hop, and treating it as authority is the confused-deputy hole.
func WithVerifiedPrincipal(ctx context.Context, p sk.Principal) context.Context {
	p.Verified = true
	return context.WithValue(ctx, principalKey{}, p)
}

// RequestContextPrincipals reads the principal the verifier established.
//
// The principal is the one thing that legitimately rides in the context: it is
// established once per request by the transport and is meaningless outside it.
// Scope is not — scope travels as an explicit argument, because work that runs
// outside the request would inherit nothing.
type RequestContextPrincipals struct{}

var _ PrincipalSource = RequestContextPrincipals{}

// Principal returns the verified principal, or an error.
func (RequestContextPrincipals) Principal(r *http.Request) (sk.Principal, error) {
	p, ok := r.Context().Value(principalKey{}).(sk.Principal)
	if !ok || !p.Verified || p.Subject == "" {
		return sk.Principal{}, ErrNoVerifiedPrincipal
	}
	return p, nil
}
