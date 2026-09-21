package inbound

import (
	"errors"
	"net/http"
	"strings"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// InProcessAdmission is the admission use case as an httpauth.AdmissionSource.
//
// A consuming context's adapter asks admission through that seam and cannot
// tell this source from the HTTP client that calls FN-API-11: both hand back
// the shared kernel's decision. This one is for the process that hosts Tenant
// Management itself — the local console (ADR-0033 decision 4) and this
// context's own decision route — where a loopback HTTP hop would only add a
// place for the answer to be forged.
//
// The seam carries a request, a principal and an asserted tenant. The use case
// needs a bounded context and a nonce as well. The context is fixed at
// construction, because a selection is per context and the process that
// builds this source knows which one it serves; the nonce is minted per call
// from the identifier generator, so no caller supplies one.
type InProcessAdmission struct {
	svc     *application.AdmissionService
	context domain.BoundedContext
	ids     sk.IdGenerator
}

var _ httpauth.AdmissionSource = (*InProcessAdmission)(nil)

// NewInProcessAdmission binds the use case to one bounded context. The
// context is parsed here, so a name outside the slug grammar is refused at
// wiring time rather than on every request.
func NewInProcessAdmission(svc *application.AdmissionService, boundedContext string, ids sk.IdGenerator) (*InProcessAdmission, error) {
	if svc == nil {
		return nil, errors.New("inbound: no admission service")
	}
	if ids == nil {
		return nil, errors.New("inbound: no identifier generator")
	}
	parsed, err := domain.ParseBoundedContext(boundedContext)
	if err != nil {
		return nil, err
	}
	return &InProcessAdmission{svc: svc, context: parsed, ids: ids}, nil
}

// Admit decides whether the principal may act for the asserted tenant in the
// bounded context this source was built for.
//
// The principal and the assertion are checked before any port is touched: a
// principal the edge did not verify, or a tenant that cannot exist, is refused
// without a read. The principal's placement — the cell the runtime observed
// serving the request — travels as the asserted cell, where it can only
// refuse; the decision carries the tenant's placement, never the caller's.
func (a *InProcessAdmission) Admit(r *http.Request, principal sk.Principal, requestedTenant string) (sk.AdmissionDecision, error) {
	if !principal.Verified || strings.TrimSpace(principal.Subject) == "" {
		return sk.AdmissionDecision{}, application.ErrUnverifiedPrincipal
	}
	requested, err := domain.ParseRequestedTenant(requestedTenant)
	if err != nil {
		return sk.AdmissionDecision{}, err
	}
	return a.svc.AdmitActor(r.Context(), application.ActorAdmissionRequest{
		Actor:        principal,
		Requested:    requested,
		Context:      a.context,
		Nonce:        a.ids.NewId(),
		AssertedCell: domain.CellId(principal.Placement),
	})
}
