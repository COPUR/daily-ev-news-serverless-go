package application

import (
	"context"
	"fmt"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// GrantCpoRead is the tenant-level grant a member needs to read CPO facts
// and the tenant's own overlay (route catalogue scope `cpo:read`).
const GrantCpoRead sharedkernel.Grant = "cpo.read"

// MaxPageSize bounds every list query. Opaque, scope-bound continuation
// tokens arrive with the query API work package (WP-3.3); until then a list
// is a single bounded page.
const MaxPageSize = 50

// ErrorCode is the stable code of an application error.
type ErrorCode string

const (
	// CodeScopeRequired means the caller passed a zero or invalid scope.
	CodeScopeRequired ErrorCode = "cpo.query.scope_required"
	// CodeForbidden means the tenant context lacks the required grant.
	CodeForbidden ErrorCode = "cpo.query.forbidden"
	// CodeNotFound means the platform reference family holds no such fact.
	CodeNotFound ErrorCode = "cpo.query.not_found"
	// CodeInvalidQuery means the filter, limit or identity is malformed.
	CodeInvalidQuery ErrorCode = "cpo.query.invalid"
	// CodeReadFailed means a port failed; the cause is wrapped.
	CodeReadFailed ErrorCode = "cpo.query.read_failed"
)

// Error is a typed application error.
type Error struct {
	Code   ErrorCode
	Detail string
	cause  error
}

func (e *Error) Error() string {
	if e.cause != nil {
		return fmt.Sprintf("cpointelligence/application: %s: %s: %v", e.Code, e.Detail, e.cause)
	}
	return fmt.Sprintf("cpointelligence/application: %s: %s", e.Code, e.Detail)
}

// Unwrap exposes the port failure.
func (e *Error) Unwrap() error { return e.cause }

// Is matches on the code.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

// Sentinels for errors.Is. Adapters return ErrNotFound for a missing fact.
var (
	ErrScopeRequired = &Error{Code: CodeScopeRequired}
	ErrForbidden     = &Error{Code: CodeForbidden}
	ErrNotFound      = &Error{Code: CodeNotFound, Detail: "no such platform fact"}
	ErrInvalidQuery  = &Error{Code: CodeInvalidQuery}
	ErrReadFailed    = &Error{Code: CodeReadFailed}
)

// Freshness says how current a platform projection is (solution
// architecture section 7 "Queries use versioned eventual projections and
// display freshness").
type Freshness struct {
	// ObservedAt is when the source was observed (the snapshot provenance).
	ObservedAt time.Time
	// ProjectedAt is when the read model last applied the revision.
	ProjectedAt time.Time
	// SourceRevision is the opaque upstream revision marker.
	SourceRevision string
}

// StationRecord is a platform station snapshot with projection freshness.
type StationRecord struct {
	Snapshot  domain.StationSnapshot
	Freshness Freshness
}

// StationFilter narrows a list query. Every field is optional; an empty
// filter lists the platform's stations.
type StationFilter struct {
	// SocketTypes keeps stations offering at least one of the types.
	SocketTypes []domain.SocketType
	// AvailableOnly keeps stations with a free socket at query time.
	AvailableOnly bool
	// Operator keeps stations resolved to the operator.
	Operator domain.CpoOperatorId
}

// Validate checks the filter's value objects.
func (f StationFilter) Validate() error {
	for _, socketType := range f.SocketTypes {
		if !socketType.IsValid() {
			return &Error{Code: CodeInvalidQuery, Detail: "invalid socket type in filter"}
		}
	}
	if !f.Operator.IsZero() && !f.Operator.IsValid() {
		return &Error{Code: CodeInvalidQuery, Detail: "invalid operator in filter"}
	}
	return nil
}

// PlatformStationReader is the driven port for platform reference facts.
// The PlatformScope parameter is explicit so that no call can reach the
// reference family without naming it; an adapter rejects an invalid scope.
type PlatformStationReader interface {
	// Station returns the latest accepted revision, or ErrNotFound.
	Station(ctx context.Context, scope sharedkernel.PlatformScope, id domain.StationId) (StationRecord, error)
	// ListStations returns at most limit records matching the filter, in
	// station-id order.
	ListStations(ctx context.Context, scope sharedkernel.PlatformScope, filter StationFilter, limit int) ([]StationRecord, error)
}

// TenantWatchReader is the driven port for one tenant's watch overlay. The
// adapter derives its partition from tenant.Scope(); it never receives a
// tenant identity from anywhere else and never returns another tenant's
// watches.
type TenantWatchReader interface {
	// Watches returns the tenant's watch references that may target the
	// stations (station watches on them, operator watches on their
	// operators). Inactive watches may be returned; the query hides them.
	Watches(ctx context.Context, tenant sharedkernel.TenantContext, stations []domain.StationId) ([]domain.WatchRef, error)
}
