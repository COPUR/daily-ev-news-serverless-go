// Package application holds the Tenant Management context's use cases and the
// ports they need. Its one job is admission: turning a verified principal and
// an asserted tenant into a sk.AdmissionDecision that every other
// context derives its TenantContext from.
//
// Admission is the single place in the platform that reads tenant records
// before a scope has been verified, because it is the step that verifies one.
// That makes it the single place that must check every record it reads back
// against the scope it asked for, and the single place allowed to build a
// lookup scope from an assertion. Nothing else may do either (P-07).
//
// Everything here fails closed. A malformed request, an unverified principal,
// a tenant in any state but active, a missing or revoked membership, a cell
// that does not match, a placement outside the tenant's residency, a record
// belonging to another tenant, or a port that cannot answer — each is a
// refusal. No path produces a decision by default (Pool section 3, rule 4).
package application

import (
	"context"
	"strings"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// MaxNonceLength bounds the request nonce admission requires.
//
// The nonce is a request-shape requirement and no longer travels on the
// decision: the shared kernel's AdmissionDecision has no field for one, and
// bounds reuse by dating the decision instead — NewTenantContext refuses a
// decision older than the caller's staleness bound, or dated in the future.
// Requiring the nonce still costs nothing and keeps a caller from asking for
// admission without a correlatable request, but it is not what makes a
// decision single-use. Staleness is.
const MaxNonceLength = 64

// AccountRepository reads the tenant account whose lifecycle decides whether
// anyone may be admitted.
type AccountRepository interface {
	// Load returns ErrNotFound when no account exists for the scope.
	Load(ctx context.Context, scope sk.DataScope) (domain.TenantAccount, error)
}

// MembershipRepository reads the membership that binds one subject to one
// tenant.
type MembershipRepository interface {
	// Load returns ErrNotFound when the subject has no membership record.
	Load(ctx context.Context, scope sk.DataScope, subject string) (domain.TenantMembership, error)
}

// PlacementRepository reads which cell currently serves a tenant.
type PlacementRepository interface {
	// Load returns ErrNotFound when the tenant has no placement.
	Load(ctx context.Context, scope sk.DataScope) (domain.TenantPlacement, error)
}

// EntitlementRepository reads what a tenant is approved to do. The decision
// carries its policy version, so a caller acts under the entitlements a
// reviewer approved rather than whatever the profile says later.
type EntitlementRepository interface {
	// Load returns ErrNotFound when the tenant has no profile.
	Load(ctx context.Context, scope sk.DataScope) (domain.EntitlementProfile, error)
}

// AuthorityRepository reads which writer holds authority for a tenant and
// bounded context.
type AuthorityRepository interface {
	// Load returns ErrNotFound when the context has no binding.
	Load(ctx context.Context, scope sk.DataScope, boundedContext domain.BoundedContext) (domain.TenantAuthorityBinding, error)
}

// ServiceAllowlist answers whether an internal service may act for a tenant
// under one command family. A service principal has no membership, so this is
// the only thing that binds it to a tenant.
type ServiceAllowlist interface {
	Allows(ctx context.Context, scope sk.DataScope, service sk.SystemService, commandFamily string) (bool, error)
}

// TenantIdLedger reads the DATA-16 erasure ledger's standing for one tenant
// identifier: never reserved, reserved by its bootstrap transaction, or
// reserved and tombstoned. An identifier with no reservation is an unseen
// standing, never ErrNotFound: absence is the answer, not a failure.
//
// Admission reads it as a second authority beside the account, so an account
// record that is somehow present under a tombstoned identifier, or under one
// no bootstrap reserved, still admits nobody. Provisioning reads it for the
// exact tenant-id condition check.
type TenantIdLedger interface {
	Standing(ctx context.Context, scope sk.DataScope) (domain.TenantIdStanding, error)
}

// ActorAdmissionRequest is one human or M2M actor asking to act for a tenant.
type ActorAdmissionRequest struct {
	// Actor is the principal a verifying edge established. Admission does
	// not authenticate; it decides what an authenticated principal may
	// reach, and refuses outright anything the edge did not mark verified.
	Actor sk.Principal
	// Requested is the tenant the caller named. It is an assertion.
	Requested domain.RequestedTenant
	// Context is the bounded context the caller intends to act in, which
	// selects the authority binding the decision carries.
	Context domain.BoundedContext
	// Nonce binds the decision to this request.
	Nonce string
	// AssertedCell is an optional consistency assertion from the edge. When
	// present it must match the current placement; it never selects one.
	AssertedCell domain.CellId
}

// ServiceAdmissionRequest is one allowlisted internal service asking to act
// for a tenant.
// The kernel models a system actor as an allowlisted service name rather than
// as a principal with a subject, because a service holds no membership and can
// therefore carry no tenant grants. CommandFamily is still named here: the
// allowlist binds a service to a tenant for one family of commands, so a relay
// allowlisted to replay facts cannot issue a lifecycle command as well.
type ServiceAdmissionRequest struct {
	Service       sk.SystemService
	CommandFamily string
	Requested     domain.RequestedTenant
	Context       domain.BoundedContext
	Nonce         string
	AssertedCell  domain.CellId
}

// AdmissionService is the internal tenant-admission use case. It reads the
// account, the never-reuse ledger's standing, the membership, placement and
// authority binding for one tenant and returns a short-lived decision bound
// to the request.
type AdmissionService struct {
	accounts     AccountRepository
	memberships  MembershipRepository
	placements   PlacementRepository
	entitlements EntitlementRepository
	authorities  AuthorityRepository
	allowlist    ServiceAllowlist
	ledger       TenantIdLedger
	clock        sk.Clock
}

// NewAdmissionService wires the service to its ports.
//
// The clock is a port like the rest. A decision is dated, and the kernel
// refuses one that is older than the caller's staleness bound or dated in the
// future, so the thing that dates it has to be substitutable in a test.
func NewAdmissionService(
	accounts AccountRepository,
	memberships MembershipRepository,
	placements PlacementRepository,
	entitlements EntitlementRepository,
	authorities AuthorityRepository,
	allowlist ServiceAllowlist,
	ledger TenantIdLedger,
	clock sk.Clock,
) (*AdmissionService, error) {
	if accounts == nil || memberships == nil || placements == nil || entitlements == nil || authorities == nil ||
		allowlist == nil || ledger == nil || clock == nil {
		return nil, ErrMissingPort
	}
	return &AdmissionService{
		accounts:     accounts,
		memberships:  memberships,
		placements:   placements,
		entitlements: entitlements,
		authorities:  authorities,
		allowlist:    allowlist,
		ledger:       ledger,
		clock:        clock,
	}, nil
}

// AdmitActor decides whether a verified actor may act for the asserted
// tenant, and returns the decision a TenantContext is built from.
func (s *AdmissionService) AdmitActor(ctx context.Context, request ActorAdmissionRequest) (sk.AdmissionDecision, error) {
	if !request.Actor.Verified || strings.TrimSpace(request.Actor.Subject) == "" {
		return sk.AdmissionDecision{}, ErrUnverifiedPrincipal
	}
	scope, decision, err := s.resolve(ctx, request.Requested, request.Context, request.Nonce, request.AssertedCell)
	if err != nil {
		return sk.AdmissionDecision{}, err
	}

	membership, err := s.memberships.Load(ctx, scope, request.Actor.Subject)
	if err != nil {
		return sk.AdmissionDecision{}, err
	}
	if !membership.Binds(request.Actor.Subject, scope) {
		return sk.AdmissionDecision{}, ErrNotAMember
	}

	decision.Subject = request.Actor.Subject
	decision.MembershipVersion = membership.Version()
	decision.TenantGrants = membership.Grants()
	return decision, nil
}

// AdmitService decides whether an allowlisted internal service may act for
// the asserted tenant, and returns the system context it may act under.
//
// It returns a context and not a decision because the two principals are
// admitted on different evidence. An actor is admitted on a membership, so its
// decision carries a subject, a membership version and that subject's grants,
// and the kernel refuses to build a context without them. A service holds no
// membership and can hold no tenant grants, so there is nothing for those
// fields to say; the kernel therefore mints a system context directly from the
// service name and the scope. Routing a service through an admission decision
// would mean inventing a subject and a membership version for it, which is the
// one thing that would let a worker be mistaken for a member.
//
// The tenant checks are the same ones an actor faces. A service still only
// reaches a tenant whose account admits, whose placement matches any asserted
// cell and lies inside its residency, and which has a readable entitlement
// profile and authority binding — and then only if the allowlist binds this
// service to this tenant for this command family.
func (s *AdmissionService) AdmitService(ctx context.Context, request ServiceAdmissionRequest) (sk.TenantContext, error) {
	if strings.TrimSpace(string(request.Service)) == "" || strings.TrimSpace(request.CommandFamily) == "" {
		return sk.TenantContext{}, ErrUnverifiedPrincipal
	}
	scope, _, err := s.resolve(ctx, request.Requested, request.Context, request.Nonce, request.AssertedCell)
	if err != nil {
		return sk.TenantContext{}, err
	}

	allowed, err := s.allowlist.Allows(ctx, scope, request.Service, request.CommandFamily)
	if err != nil {
		return sk.TenantContext{}, err
	}
	if !allowed {
		return sk.TenantContext{}, ErrServiceNotAllowlisted
	}

	// The kernel checks the service against its own allowlist as well. Both
	// checks must pass: ours says this service may act for this tenant, the
	// kernel's says it is a service at all.
	systemContext, err := sk.NewSystemTenantContext(request.Service, scope)
	if err != nil {
		return sk.TenantContext{}, newError(CodeServiceNotAllowlised, "kernel refused the system actor: %v", err)
	}
	return systemContext, nil
}

// requireScope checks a loaded record against the scope it was asked for.
//
// The two failures are told apart because they mean different things. A
// record carrying no valid scope is a repository that returned nothing
// usable, which is a defect on this side; a record carrying another tenant's
// scope is a defect that would have been a cross-tenant read. Both refuse,
// and neither is reported as the other.
func requireScope(got sk.DataScope, want sk.DataScope) error {
	if err := got.Validate(); err != nil {
		return ErrNotFound
	}
	if !got.Equal(want) {
		return ErrScopeMismatch
	}
	return nil
}

// resolve performs the checks common to both branches, in the order that
// touches the fewest ports before refusing: the request shape first, then the
// account, then the DATA-16 ledger's standing for the identifier, then the
// placement, the entitlements and the authority binding.
//
// It returns the verified scope and the decision fields that do not depend on
// which principal is asking. Those are named in the signature rather than
// hidden in a private struct because this helper is part of admission: it is
// what derives a scope, so what it produces is the thing worth reading.
func (s *AdmissionService) resolve(
	ctx context.Context,
	request domain.RequestedTenant,
	boundedContext domain.BoundedContext,
	nonce string,
	assertedCell domain.CellId,
) (sk.DataScope, sk.AdmissionDecision, error) {
	trimmedNonce := strings.TrimSpace(nonce)
	if request.IsZero() || boundedContext.IsZero() || trimmedNonce == "" || len(trimmedNonce) > MaxNonceLength {
		return sk.DataScope{}, sk.AdmissionDecision{}, ErrMalformedRequest
	}
	scope, err := request.LookupScope()
	if err != nil {
		return sk.DataScope{}, sk.AdmissionDecision{}, ErrMalformedRequest
	}

	account, err := s.accounts.Load(ctx, scope)
	if err != nil {
		return sk.DataScope{}, sk.AdmissionDecision{}, err
	}
	if err := requireScope(account.Scope(), scope); err != nil {
		return sk.DataScope{}, sk.AdmissionDecision{}, err
	}
	if !account.MayAdmit() {
		return sk.DataScope{}, sk.AdmissionDecision{}, ErrTenantNotAdmissible
	}

	// The ledger is read after the account, so a tenant the account already
	// refuses costs no second read, and before anything else, so an account
	// under an identifier the ledger tombstoned or never reserved reaches no
	// placement, profile or binding. Defence in depth: the terminal
	// transaction writes the tombstone and the terminal account state
	// together, so the two disagree only if something wrote around it.
	standing, err := s.ledger.Standing(ctx, scope)
	if err != nil {
		return sk.DataScope{}, sk.AdmissionDecision{}, err
	}
	if err := requireScope(standing.Scope(), scope); err != nil {
		return sk.DataScope{}, sk.AdmissionDecision{}, err
	}
	if !standing.PermitsAdmission() {
		return sk.DataScope{}, sk.AdmissionDecision{}, ErrTenantNotAdmissible
	}

	placement, err := s.placements.Load(ctx, scope)
	if err != nil {
		return sk.DataScope{}, sk.AdmissionDecision{}, err
	}
	if err := requireScope(placement.Scope(), scope); err != nil {
		return sk.DataScope{}, sk.AdmissionDecision{}, err
	}
	if assertedCell != "" && assertedCell != placement.Cell() {
		return sk.DataScope{}, sk.AdmissionDecision{}, ErrWrongCell
	}
	if !account.Residency().Permits(placement.Region()) {
		return sk.DataScope{}, sk.AdmissionDecision{}, ErrResidencyViolation
	}

	profile, err := s.entitlements.Load(ctx, scope)
	if err != nil {
		return sk.DataScope{}, sk.AdmissionDecision{}, err
	}
	if err := requireScope(profile.Scope(), scope); err != nil {
		return sk.DataScope{}, sk.AdmissionDecision{}, err
	}

	binding, err := s.authorities.Load(ctx, scope, boundedContext)
	if err != nil {
		return sk.DataScope{}, sk.AdmissionDecision{}, err
	}
	if err := requireScope(binding.Scope(), scope); err != nil {
		return sk.DataScope{}, sk.AdmissionDecision{}, err
	}

	return scope, sk.AdmissionDecision{
		Admitted:           true,
		Tenant:             account.TenantId(),
		EntitlementVersion: profile.PolicyVersion(),
		Lifecycle:          account.KernelLifecycle(),
		Epochs: sk.Epochs{
			Lifecycle: account.TenantEpoch(),
			Authority: binding.AuthorityEpoch(),
			Placement: placement.PlacementEpoch(),
			Recovery:  account.RecoveryAuthEpoch(),
		},
		Placement: placement.Cell().String(),
		DecidedAt: s.clock.Now().UTC(),
	}, nil
}
