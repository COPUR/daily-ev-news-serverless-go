package application

import (
	"context"
	"errors"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// StationQueries answers the read-only station queries of the pilot.
type StationQueries struct {
	platform PlatformStationReader
	watches  TenantWatchReader
	clock    sharedkernel.Clock
}

// NewStationQueries wires the query service. Every dependency is required.
func NewStationQueries(platform PlatformStationReader, watches TenantWatchReader, clock sharedkernel.Clock) (*StationQueries, error) {
	if platform == nil || watches == nil || clock == nil {
		return nil, &Error{Code: CodeInvalidQuery, Detail: "platform reader, watch reader and clock are required"}
	}
	return &StationQueries{platform: platform, watches: watches, clock: clock}, nil
}

// admit fails closed on a zero context and on a missing grant. The context
// is the only source of tenant identity (P-07).
func admit(tenant sharedkernel.TenantContext) error {
	if tenant.IsZero() || tenant.Scope().Validate() != nil {
		return &Error{Code: CodeScopeRequired, Detail: "tenant context is required"}
	}
	if !tenant.HasGrant(GrantCpoRead) {
		return &Error{Code: CodeForbidden, Detail: "membership lacks " + string(GrantCpoRead)}
	}
	return nil
}

// platformScopeFor requires a scope that is both valid and actually the
// platform scope.
//
// The kernel makes DataScope one type for both scopes, so the parameter can no
// longer say "platform" by itself the way a distinct PlatformScope type did.
// Checking IsPlatform here is what keeps that guarantee: without it a tenant
// scope would satisfy a parameter that exists to name the platform, and a
// platform-owned read would silently take a tenant's scope.
func platformScopeFor(scope sharedkernel.DataScope) (sharedkernel.DataScope, error) {
	if err := scope.Validate(); err != nil || !scope.IsPlatform() {
		return sharedkernel.DataScope{}, &Error{Code: CodeScopeRequired, Detail: "platform scope is required"}
	}
	return scope, nil
}

// StationForTenant returns the platform station fact merged with the
// tenant's own overlay. The platform fact is read under an explicit
// PlatformScope; the overlay under the tenant context; the two are joined
// only here, in memory, per request.
func (q *StationQueries) StationForTenant(ctx context.Context, tenant sharedkernel.TenantContext, id domain.StationId) (StationView, error) {
	if err := admit(tenant); err != nil {
		return StationView{}, err
	}
	if !id.IsValid() {
		return StationView{}, &Error{Code: CodeInvalidQuery, Detail: "invalid station id"}
	}
	record, err := q.readStation(ctx, sharedkernel.PlatformScope(), id)
	if err != nil {
		return StationView{}, err
	}
	watches, err := q.watches.Watches(ctx, tenant, []domain.StationId{id})
	if err != nil {
		return StationView{}, &Error{Code: CodeReadFailed, Detail: "tenant overlay read failed", cause: err}
	}
	overlay := overlayFor(record.Snapshot, watches)
	return SerializeStation(tenant.Scope(), record, &overlay, q.clock.Now()), nil
}

// StationForPlatform returns the platform station fact without any tenant
// overlay, for platform-administration and reference reads.
func (q *StationQueries) StationForPlatform(ctx context.Context, scope sharedkernel.DataScope, id domain.StationId) (StationView, error) {
	scope, err := platformScopeFor(scope)
	if err != nil {
		return StationView{}, err
	}
	if !id.IsValid() {
		return StationView{}, &Error{Code: CodeInvalidQuery, Detail: "invalid station id"}
	}
	record, err := q.readStation(ctx, scope, id)
	if err != nil {
		return StationView{}, err
	}
	return SerializeStation(scope, record, nil, q.clock.Now()), nil
}

// ListForTenant lists platform stations matching the filter with the
// tenant's overlay on each item.
func (q *StationQueries) ListForTenant(ctx context.Context, tenant sharedkernel.TenantContext, filter StationFilter, limit int) (StationListView, error) {
	if err := admit(tenant); err != nil {
		return StationListView{}, err
	}
	records, err := q.listStations(ctx, sharedkernel.PlatformScope(), filter, limit)
	if err != nil {
		return StationListView{}, err
	}
	ids := make([]domain.StationId, 0, len(records))
	for _, record := range records {
		ids = append(ids, record.Snapshot.Id())
	}
	var watches []domain.WatchRef
	if len(ids) > 0 {
		watches, err = q.watches.Watches(ctx, tenant, ids)
		if err != nil {
			return StationListView{}, &Error{Code: CodeReadFailed, Detail: "tenant overlay read failed", cause: err}
		}
	}
	now := q.clock.Now()
	items := make([]StationView, 0, len(records))
	for _, record := range records {
		overlay := overlayFor(record.Snapshot, watches)
		items = append(items, SerializeStation(tenant.Scope(), record, &overlay, now))
	}
	return StationListView{Kind: StationListViewKind, Scope: scopeLabel(tenant.Scope()), Items: items, Total: len(items), Limit: limit}, nil
}

// ListForPlatform lists platform stations without overlays.
func (q *StationQueries) ListForPlatform(ctx context.Context, scope sharedkernel.DataScope, filter StationFilter, limit int) (StationListView, error) {
	scope, err := platformScopeFor(scope)
	if err != nil {
		return StationListView{}, err
	}
	records, err := q.listStations(ctx, scope, filter, limit)
	if err != nil {
		return StationListView{}, err
	}
	now := q.clock.Now()
	items := make([]StationView, 0, len(records))
	for _, record := range records {
		items = append(items, SerializeStation(scope, record, nil, now))
	}
	return StationListView{Kind: StationListViewKind, Scope: scopeLabel(scope), Items: items, Total: len(items), Limit: limit}, nil
}

func (q *StationQueries) readStation(ctx context.Context, scope sharedkernel.DataScope, id domain.StationId) (StationRecord, error) {
	record, err := q.platform.Station(ctx, scope, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return StationRecord{}, ErrNotFound
		}
		return StationRecord{}, &Error{Code: CodeReadFailed, Detail: "platform station read failed", cause: err}
	}
	if record.Snapshot.IsZero() || record.Snapshot.Id() != id {
		return StationRecord{}, &Error{Code: CodeReadFailed, Detail: "platform reader returned a foreign or empty snapshot"}
	}
	return record, nil
}

func (q *StationQueries) listStations(ctx context.Context, scope sharedkernel.DataScope, filter StationFilter, limit int) ([]StationRecord, error) {
	if err := filter.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > MaxPageSize {
		return nil, &Error{Code: CodeInvalidQuery, Detail: "limit must be within [1, 50]"}
	}
	records, err := q.platform.ListStations(ctx, scope, filter, limit)
	if err != nil {
		return nil, &Error{Code: CodeReadFailed, Detail: "platform station list failed", cause: err}
	}
	if len(records) > limit {
		return nil, &Error{Code: CodeReadFailed, Detail: "platform reader exceeded the requested limit"}
	}
	for _, record := range records {
		if record.Snapshot.IsZero() {
			return nil, &Error{Code: CodeReadFailed, Detail: "platform reader returned an empty snapshot"}
		}
	}
	return records, nil
}

// overlayFor keeps the active watches that target the station. Inactive
// watches and watches on other targets never reach the view.
func overlayFor(station domain.StationSnapshot, watches []domain.WatchRef) TenantOverlay {
	overlay := TenantOverlay{Watches: []WatchView{}}
	for _, watch := range watches {
		if !watch.Matches(station) {
			continue
		}
		overlay.Watched = true
		overlay.Watches = append(overlay.Watches, WatchView{
			WatchId: string(watch.Id()),
			Version: watch.Version(),
			Target:  watch.Kind().String(),
			Active:  watch.Active(),
		})
	}
	return overlay
}
