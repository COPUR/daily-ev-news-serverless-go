package httpauth

import (
	"net/http"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Refusal is why a request did not get a tenant context, in the shape every
// adapter answers with: the status and the stable code, and a fixed message
// that carries none of the cause. The cause is kept for the log.
//
// It is a type rather than two return values so that the collapse of every
// admission failure into one answer is a property of this package, proven once,
// rather than of each handler's copy of the same switch.
type Refusal struct {
	Status  int
	Code    string
	Message string
	cause   error
}

// Error names the code and the cause. It is for logs, never for a response
// body: the body gets Code and Message and nothing else.
func (r *Refusal) Error() string {
	if r.cause == nil {
		return r.Code
	}
	return r.Code + ": " + r.cause.Error()
}

// Unwrap exposes the cause so errors.Is still works on it.
func (r *Refusal) Unwrap() error { return r.cause }

// The two refusals. The messages are the ones the first adapter shipped and are
// kept verbatim so no client's error handling changes.
const (
	CodeUnauthenticated = "unauthenticated"
	CodeNotAdmitted     = "not_admitted"

	messageUnauthenticated = "the request carries no verified principal"
	messageNotAdmitted     = "the principal is not admitted to this tenant"
)

// TenantContextFor derives the verified tenant context for one request.
//
// assertedTenant is what the caller claimed — a path value, usually — and is an
// assertion to be checked, not a source of authority: it is passed to admission
// as the question, and the context that comes back is what the use case acts
// under. A caller must still re-assert it against the context afterwards.
//
// Every failure is the same refusal to the caller. Whether a principal was
// unverified is a 401; whether a membership was revoked, a tenant was suspended,
// the decision was stale or the placement was wrong is one 403, indistinguishable
// from the outside. Which of those it was goes to the log through the cause.
func TenantContextFor(
	r *http.Request,
	principals PrincipalSource,
	admission AdmissionSource,
	clock sk.Clock,
	maxStaleness time.Duration,
	assertedTenant string,
) (sk.TenantContext, *Refusal) {
	principal, err := principals.Principal(r)
	if err != nil {
		return sk.TenantContext{}, &Refusal{
			Status: http.StatusUnauthorized, Code: CodeUnauthenticated, Message: messageUnauthenticated, cause: err,
		}
	}
	decision, err := admission.Admit(r, principal, assertedTenant)
	if err != nil {
		return sk.TenantContext{}, &Refusal{
			Status: http.StatusForbidden, Code: CodeNotAdmitted, Message: messageNotAdmitted, cause: err,
		}
	}
	tctx, err := sk.NewTenantContext(principal, decision, clock.Now(), maxStaleness)
	if err != nil {
		return sk.TenantContext{}, &Refusal{
			Status: http.StatusForbidden, Code: CodeNotAdmitted, Message: messageNotAdmitted, cause: err,
		}
	}
	return tctx, nil
}
