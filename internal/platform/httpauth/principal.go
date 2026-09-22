package httpauth

import (
	"context"
	"errors"
	"net/http"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// PrincipalSource yields the verified principal for a request.
//
// The implementation reads what the token verifier or the API Gateway authorizer
// established — never a header the client could have written. An implementation
// that trusts a request header is the confused-deputy hole this interface exists
// to keep out of every handler.
type PrincipalSource interface {
	Principal(r *http.Request) (sk.Principal, error)
}

// AdmissionSource is the port to Tenant Management.
//
// requestedTenant says which admission question to ask; the returned decision is
// the answer, and the answer is the only source of tenant identity. A decision
// for a tenant the caller did not request is still checked, because the handler
// re-asserts the path value against the admitted context afterwards.
type AdmissionSource interface {
	Admit(r *http.Request, principal sk.Principal, requestedTenant string) (sk.AdmissionDecision, error)
}

// principalKey is unexported, so only a transport in this package's confidence
// — a verifier calling WithVerifiedPrincipal — can place a principal in a
// request context, and no handler or middleware elsewhere can forge one.
type principalKey struct{}

// ErrNoVerifiedPrincipal is returned when a request arrives without one.
var ErrNoVerifiedPrincipal = errors.New("httpauth: the request carries no verified principal")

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
