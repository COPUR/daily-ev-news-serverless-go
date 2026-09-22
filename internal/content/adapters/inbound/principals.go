package inbound

import (
	"context"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The transport's principal and admission ports, and the request-context key
// a verifier attaches the principal under, live in internal/platform/httpauth.
//
// They started here, and moved because a second context's adapter needs the
// same key: a principal attached under one package's unexported key is
// invisible to another package's reader, so one process serving two contexts
// behind one verifier could never work while this package owned it. These
// names stay so that nothing written against this package changes.
type (
	PrincipalSource          = httpauth.PrincipalSource
	AdmissionSource          = httpauth.AdmissionSource
	RequestContextPrincipals = httpauth.RequestContextPrincipals
)

// ErrNoVerifiedPrincipal is returned when a request arrives without one.
var ErrNoVerifiedPrincipal = httpauth.ErrNoVerifiedPrincipal

// WithVerifiedPrincipal attaches a principal a token verifier has already
// checked. See httpauth.WithVerifiedPrincipal.
func WithVerifiedPrincipal(ctx context.Context, p sk.Principal) context.Context {
	return httpauth.WithVerifiedPrincipal(ctx, p)
}
