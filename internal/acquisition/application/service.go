package application

import (
	"context"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Listings are bounded here, not trusted from the caller.
const (
	DefaultPageLimit = 25
	MaxPageLimit     = 100
)

// The grants this context requires, from the grant register in the tenant
// access implementation plan. A read grant never implies a write grant.
const (
	// GrantRead lists and reads source policies.
	GrantRead sk.Grant = "sources:read"
	// GrantAdmin registers, changes and runs them.
	GrantAdmin sk.Grant = "sources:admin"
)

// Service is the Acquisition use-case layer. It orchestrates; the decisions
// live in the aggregates.
type Service struct {
	policies    SourcePolicyRepository
	definitions PlatformSourceRepository
	runs        AcquisitionRunRepository
	clock       sk.Clock
	ids         sk.IdGenerator
	// fetcher and rawItems are the connector seam. They are nil unless a
	// composition root wires one, and the two use cases that read a source
	// refuse while they are: a deployable that does not collect is built
	// without a connector rather than with one it never calls.
	fetcher  SourceFetcher
	rawItems RawItemStore
}

// Option configures a Service beyond its required ports.
type Option func(*Service)

// WithConnector wires the seam that lets this service read a source and keep
// what it read. Both are required together: a fetcher with nowhere to put the
// bytes could collect only receipts, which is evidence for nothing.
func WithConnector(fetcher SourceFetcher, rawItems RawItemStore) Option {
	return func(s *Service) {
		s.fetcher, s.rawItems = fetcher, rawItems
	}
}

// NewService wires the ports. Nothing request-, user- or tenant-specific is
// held here: one Service serves every tenant and the scope arrives per call.
func NewService(policies SourcePolicyRepository, definitions PlatformSourceRepository, runs AcquisitionRunRepository, clock sk.Clock, ids sk.IdGenerator, options ...Option) (*Service, error) {
	switch {
	case policies == nil:
		return nil, newError(CodeMisconfigured, "the source policy repository port is not wired")
	case definitions == nil:
		return nil, newError(CodeMisconfigured, "the platform source repository port is not wired")
	case runs == nil:
		return nil, newError(CodeMisconfigured, "the run repository port is not wired")
	case clock == nil:
		return nil, newError(CodeMisconfigured, "no clock was injected")
	case ids == nil:
		return nil, newError(CodeMisconfigured, "no id generator was injected")
	}
	service := &Service{policies: policies, definitions: definitions, runs: runs, clock: clock, ids: ids}
	for _, option := range options {
		option(service)
	}
	return service, nil
}

// scopeFor derives the scope for one call and checks the grant it needs. It is
// the only place a scope enters the use cases.
//
// A missing grant is refused exactly like a failed admission, so a caller
// cannot tell "you are not in this tenant" from "you are, but you lack this
// capability" and learn its own membership by comparing errors.
func (s *Service) scopeFor(tctx sk.TenantContext, asserted string, required sk.Grant) (sk.DataScope, error) {
	scope := tctx.Scope()
	if err := scope.Validate(); err != nil {
		return sk.DataScope{}, wrapError(CodeNotAdmitted, err, "the request carries no admitted tenant context")
	}
	if !scope.IsTenant() {
		return sk.DataScope{}, newError(CodeNotAdmitted, "a source policy is tenant-owned; a platform context cannot act here")
	}
	if asserted != "" {
		if err := tctx.AssertTenant(asserted); err != nil {
			return sk.DataScope{}, wrapError(CodeNotAdmitted, err, "the tenant asserted by the caller does not match the admitted tenant")
		}
	}
	// A system principal holds no membership and so no grant; its authority is
	// the service allowlist. It is still confined to the scope it names.
	if !tctx.IsSystem() && !tctx.HasGrant(required) {
		return sk.DataScope{}, newError(CodeNotAdmitted, "the admitted membership does not carry the %s grant", required)
	}
	return scope, nil
}

// compliance assembles and checks the promises. The method matters, because a
// scrape answers for robots.txt and a feed does not.
func (s *Service) compliance(in ComplianceInput, method domain.Method, now time.Time) (domain.Compliance, error) {
	rate, err := domain.NewRateLimit(time.Duration(in.FetchIntervalSeconds)*time.Second, in.RequestsPerHour)
	if err != nil {
		return domain.Compliance{}, wrapError(CodeRefused, err, "the stated pace is not one this platform will promise")
	}
	agent, err := domain.ParseUserAgent(in.UserAgent)
	if err != nil {
		return domain.Compliance{}, wrapError(CodeRefused, err, "the stated identification is not honest or not contactable")
	}
	var robots domain.RobotsDecision
	if !in.RobotsCheckedAt.IsZero() {
		robots, err = domain.NewRobotsDecision(in.RobotsAllowed, in.RobotsCheckedAt)
		if err != nil {
			return domain.Compliance{}, wrapError(CodeRefused, err, "the robots decision is not usable")
		}
	}
	c, err := domain.NewCompliance(rate, agent, robots, method, in.RequiresCredential, in.HasIssuedCredential, now)
	if err != nil {
		return domain.Compliance{}, wrapError(CodeRefused, err, "the stated promises do not permit collecting from this source")
	}
	return c, nil
}

// RegisterPrivateSource records a tenant's own source. It starts disabled.
func (s *Service) RegisterPrivateSource(ctx context.Context, tctx sk.TenantContext, cmd RegisterPrivateSourceCommand) (PolicyResult, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantAdmin)
	if err != nil {
		return PolicyResult{}, err
	}
	now := s.clock.Now()

	raw := cmd.SourcePolicyId
	if raw == "" {
		raw = "src_" + s.ids.NewId()
	}
	id, err := domain.ParseSourcePolicyId(raw)
	if err != nil {
		return PolicyResult{}, wrapError(CodeInvalidCommand, err, "the command names no valid source policy id")
	}
	key, err := domain.ParseSourceKey(cmd.Key)
	if err != nil {
		return PolicyResult{}, wrapError(CodeInvalidCommand, err, "the command names no canonical source key")
	}
	method, err := domain.ParseMethod(cmd.Method)
	if err != nil {
		return PolicyResult{}, wrapError(CodeInvalidCommand, err, "the command names no known method")
	}
	endpoint, err := domain.ParseEndpoint(cmd.Endpoint)
	if err != nil {
		return PolicyResult{}, wrapError(CodeInvalidCommand, err, "the command names no usable endpoint")
	}
	sourceType, err := domain.ParseSourceType(cmd.SourceType)
	if err != nil {
		return PolicyResult{}, wrapError(CodeInvalidCommand, err, "the command names no known source type")
	}
	c, err := s.compliance(cmd.Compliance, method, now)
	if err != nil {
		return PolicyResult{}, err
	}

	var language domain.SourceLanguage
	if cmd.Language != "" {
		if language, err = domain.ParseSourceLanguage(cmd.Language); err != nil {
			return PolicyResult{}, wrapError(CodeInvalidCommand, err, "the command names no usable language")
		}
	}
	policy, events, err := domain.RegisterPrivateSourcePolicy(scope, id, key, method, endpoint, sourceType, c, now, domain.WithLanguage(language))
	if err != nil {
		return PolicyResult{}, wrapError(CodeRefused, err, "the source policy was refused")
	}
	if err := s.policies.Create(ctx, scope, tctx.Epochs(), policy, events); err != nil {
		return PolicyResult{}, storeError(err, "storing the source policy")
	}
	return policyResult(policy), nil
}

// Subscribe binds a tenant to the current version of a platform definition.
func (s *Service) Subscribe(ctx context.Context, tctx sk.TenantContext, cmd SubscribeCommand) (PolicyResult, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantAdmin)
	if err != nil {
		return PolicyResult{}, err
	}
	definitionId, err := domain.ParsePlatformSourceDefinitionId(cmd.DefinitionId)
	if err != nil {
		return PolicyResult{}, wrapError(CodeInvalidCommand, err, "the command names no valid platform definition id")
	}
	// A platform reference is read under the platform scope, explicitly. A
	// tenant transaction never writes it.
	definition, err := s.definitions.Load(ctx, sk.PlatformScope(), definitionId)
	if err != nil {
		return PolicyResult{}, storeError(err, "reading the platform source definition")
	}
	raw := cmd.SourcePolicyId
	if raw == "" {
		raw = "src_" + s.ids.NewId()
	}
	id, err := domain.ParseSourcePolicyId(raw)
	if err != nil {
		return PolicyResult{}, wrapError(CodeInvalidCommand, err, "the command names no valid source policy id")
	}
	policy, events, err := domain.SubscribeToPlatformSource(scope, id, definition, s.clock.Now())
	if err != nil {
		return PolicyResult{}, wrapError(CodeRefused, err, "the subscription was refused")
	}
	if err := s.policies.Create(ctx, scope, tctx.Epochs(), policy, events); err != nil {
		return PolicyResult{}, storeError(err, "storing the subscription")
	}
	return policyResult(policy), nil
}

// Enable turns a policy on, re-checking its promises at that moment.
func (s *Service) Enable(ctx context.Context, tctx sk.TenantContext, cmd PolicyStateCommand) (PolicyResult, error) {
	return s.mutatePolicy(ctx, tctx, cmd, func(p *domain.SourcePolicy, now time.Time) ([]domain.Event, error) {
		return p.Enable(cmd.ExpectedVersion, now)
	})
}

// Disable turns a policy off. Stopping is always allowed.
func (s *Service) Disable(ctx context.Context, tctx sk.TenantContext, cmd PolicyStateCommand) (PolicyResult, error) {
	return s.mutatePolicy(ctx, tctx, cmd, func(p *domain.SourcePolicy, now time.Time) ([]domain.Event, error) {
		return p.Disable(cmd.ExpectedVersion, now)
	})
}

// ReviseCompliance records new promises, which may stop the collection.
func (s *Service) ReviseCompliance(ctx context.Context, tctx sk.TenantContext, cmd ReviseComplianceCommand) (PolicyResult, error) {
	state := PolicyStateCommand{AssertedTenant: cmd.AssertedTenant, SourcePolicyId: cmd.SourcePolicyId, ExpectedVersion: cmd.ExpectedVersion}
	return s.mutatePolicy(ctx, tctx, state, func(p *domain.SourcePolicy, now time.Time) ([]domain.Event, error) {
		c, err := s.compliance(cmd.Compliance, p.Method(), now)
		if err != nil {
			return nil, err
		}
		return p.ReviseCompliance(c, cmd.ExpectedVersion, now)
	})
}

func (s *Service) mutatePolicy(
	ctx context.Context, tctx sk.TenantContext, cmd PolicyStateCommand,
	apply func(*domain.SourcePolicy, time.Time) ([]domain.Event, error),
) (PolicyResult, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantAdmin)
	if err != nil {
		return PolicyResult{}, err
	}
	id, err := domain.ParseSourcePolicyId(cmd.SourcePolicyId)
	if err != nil {
		return PolicyResult{}, wrapError(CodeInvalidCommand, err, "the command names no valid source policy id")
	}
	policy, err := s.policies.Load(ctx, scope, id)
	if err != nil {
		return PolicyResult{}, storeError(err, "loading the source policy")
	}
	// Defence in depth: even if an adapter returned a foreign aggregate, the
	// use case refuses it.
	if !policy.Scope().Equal(scope) {
		return PolicyResult{}, newError(CodeNotAdmitted, "the stored policy belongs to another scope")
	}
	events, err := apply(policy, s.clock.Now())
	if err != nil {
		return PolicyResult{}, refusal(err)
	}
	if err := s.policies.Save(ctx, scope, tctx.Epochs(), policy, cmd.ExpectedVersion, events); err != nil {
		return PolicyResult{}, storeError(err, "storing the source policy")
	}
	return policyResult(policy), nil
}

// StartRun admits and starts one bounded run against an enabled policy.
func (s *Service) StartRun(ctx context.Context, tctx sk.TenantContext, cmd StartRunCommand) (RunResult, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantAdmin)
	if err != nil {
		return RunResult{}, err
	}
	policyId, err := domain.ParseSourcePolicyId(cmd.SourcePolicyId)
	if err != nil {
		return RunResult{}, wrapError(CodeInvalidCommand, err, "the command names no valid source policy id")
	}
	policy, err := s.policies.Load(ctx, scope, policyId)
	if err != nil {
		return RunResult{}, storeError(err, "loading the source policy")
	}
	if !policy.Scope().Equal(scope) {
		return RunResult{}, newError(CodeNotAdmitted, "the stored policy belongs to another scope")
	}

	// A subscription is authorised against the definition it names, so a
	// definition that moved on or was disabled stops the run here.
	var definition *domain.PlatformSourceDefinition
	if policy.IsSubscription() {
		definition, err = s.definitions.Load(ctx, sk.PlatformScope(), policy.Subscription().Definition())
		if err != nil {
			return RunResult{}, storeError(err, "reading the platform source definition")
		}
	}

	raw := cmd.RunId
	if raw == "" {
		raw = "run_" + s.ids.NewId()
	}
	runId, err := domain.ParseRunId(raw)
	if err != nil {
		return RunResult{}, wrapError(CodeInvalidCommand, err, "the command names no valid run id")
	}
	now := s.clock.Now()
	run, accepted, err := domain.AcceptRun(runId, policy, definition, cmd.BatchLimit, now)
	if err != nil {
		return RunResult{}, refusal(err)
	}
	started, err := run.Start(run.Version(), now)
	if err != nil {
		return RunResult{}, refusal(err)
	}
	if err := s.runs.Create(ctx, scope, tctx.Epochs(), run, append(accepted, started...)); err != nil {
		return RunResult{}, storeError(err, "storing the run")
	}
	return runResult(run), nil
}

// RecordItem records one collected item against a run.
func (s *Service) RecordItem(ctx context.Context, tctx sk.TenantContext, cmd RecordItemCommand) (RunResult, error) {
	return s.mutateRun(ctx, tctx, cmd.AssertedTenant, cmd.RunId, cmd.ExpectedVersion, func(r *domain.AcquisitionRun, now time.Time) ([]domain.Event, error) {
		itemId, err := domain.ParseRawItemId(cmd.RawItemId)
		if err != nil {
			return nil, wrapError(CodeInvalidCommand, err, "the command names no valid raw item id")
		}
		hash, err := sk.ParseContentHash(cmd.ContentHash)
		if err != nil {
			return nil, wrapError(CodeInvalidCommand, err, "the command carries no usable content hash")
		}
		return r.AcceptItem(itemId, cmd.SourceItemId, hash, cmd.ObjectClass, cmd.FetchedAt, cmd.ExpectedVersion, now)
	})
}

// CompleteRun ends a run successfully.
func (s *Service) CompleteRun(ctx context.Context, tctx sk.TenantContext, cmd FinishRunCommand) (RunResult, error) {
	if cmd.Reason != "" {
		return RunResult{}, newError(CodeInvalidCommand, "a completed run carries no failure reason; fail it instead")
	}
	return s.mutateRun(ctx, tctx, cmd.AssertedTenant, cmd.RunId, cmd.ExpectedVersion, func(r *domain.AcquisitionRun, now time.Time) ([]domain.Event, error) {
		return r.Complete(cmd.ExpectedVersion, now)
	})
}

// FailRun ends a run with a recorded reason.
func (s *Service) FailRun(ctx context.Context, tctx sk.TenantContext, cmd FinishRunCommand) (RunResult, error) {
	return s.mutateRun(ctx, tctx, cmd.AssertedTenant, cmd.RunId, cmd.ExpectedVersion, func(r *domain.AcquisitionRun, now time.Time) ([]domain.Event, error) {
		return r.Fail(cmd.Reason, cmd.ExpectedVersion, now)
	})
}

func (s *Service) mutateRun(
	ctx context.Context, tctx sk.TenantContext, asserted, rawRunId string, expected uint64,
	apply func(*domain.AcquisitionRun, time.Time) ([]domain.Event, error),
) (RunResult, error) {
	scope, err := s.scopeFor(tctx, asserted, GrantAdmin)
	if err != nil {
		return RunResult{}, err
	}
	runId, err := domain.ParseRunId(rawRunId)
	if err != nil {
		return RunResult{}, wrapError(CodeInvalidCommand, err, "the command names no valid run id")
	}
	run, err := s.runs.Load(ctx, scope, runId)
	if err != nil {
		return RunResult{}, storeError(err, "loading the run")
	}
	if !run.Scope().Equal(scope) {
		return RunResult{}, newError(CodeNotAdmitted, "the stored run belongs to another scope")
	}
	events, err := apply(run, s.clock.Now())
	if err != nil {
		return RunResult{}, refusal(err)
	}
	if err := s.runs.Save(ctx, scope, tctx.Epochs(), run, expected, events); err != nil {
		return RunResult{}, storeError(err, "storing the run")
	}
	return runResult(run), nil
}

// ListPolicies is the inventory query. The limit is clamped here.
func (s *Service) ListPolicies(ctx context.Context, tctx sk.TenantContext, asserted string, page PageRequest) (PolicyPage, error) {
	scope, err := s.scopeFor(tctx, asserted, GrantRead)
	if err != nil {
		return PolicyPage{}, err
	}
	if page.Limit <= 0 {
		page.Limit = DefaultPageLimit
	}
	if page.Limit > MaxPageLimit {
		page.Limit = MaxPageLimit
	}
	out, err := s.policies.List(ctx, scope, page)
	if err != nil {
		return PolicyPage{}, storeError(err, "listing the source policies")
	}
	return out, nil
}

// ListPlatformSources is the catalogue a tenant may subscribe from.
//
// The caller is admitted to a tenant and holds the read grant; the read is of
// the platform scope, said explicitly, because a definition is platform-owned
// and a tenant transaction never writes it. This is the same read Subscribe
// performs for one definition, offered as a page, so a tenant can discover a
// definition id rather than type one. In the target it is served by
// FN-API-02 `source-api`, whose role already reads DATA-13 definitions for a
// subscription (DIA-041: source-api reads the platform reference table and
// writes only its own).
func (s *Service) ListPlatformSources(ctx context.Context, tctx sk.TenantContext, asserted string, page PageRequest) (DefinitionPage, error) {
	if _, err := s.scopeFor(tctx, asserted, GrantRead); err != nil {
		return DefinitionPage{}, err
	}
	return s.listDefinitions(ctx, sk.PlatformScope(), page)
}

// ListPlatformSourcesForPlatform is `platform.sources.list` on FN-API-12A
// `platform-source-api`: the catalogue read under the platform scope by a
// platform principal. The shared kernel builds a platform-scoped context only
// for an allowlisted system service, so this is what a platform deployable
// or a harness acts under; a tenant context, or a context that is not a
// system context, is refused before any port is read.
func (s *Service) ListPlatformSourcesForPlatform(ctx context.Context, platform sk.TenantContext, page PageRequest) (DefinitionPage, error) {
	if platform.IsZero() || !platform.IsSystem() || platform.Scope().Validate() != nil || !platform.Scope().IsPlatform() {
		return DefinitionPage{}, newError(CodeNotAdmitted, "the platform catalogue is read under a system context in the platform scope")
	}
	return s.listDefinitions(ctx, platform.Scope(), page)
}

// listDefinitions reads the catalogue under the scope named. Only the
// platform scope holds definitions; any other is refused here rather than
// trusted to the port.
func (s *Service) listDefinitions(ctx context.Context, scope sk.DataScope, page PageRequest) (DefinitionPage, error) {
	if scope.Validate() != nil || !scope.IsPlatform() {
		return DefinitionPage{}, newError(CodeNotAdmitted, "platform source definitions are read under the platform scope only")
	}
	if page.Limit <= 0 {
		page.Limit = DefaultPageLimit
	}
	if page.Limit > MaxPageLimit {
		page.Limit = MaxPageLimit
	}
	out, err := s.definitions.List(ctx, scope, page)
	if err != nil {
		return DefinitionPage{}, storeError(err, "listing the platform source definitions")
	}
	return out, nil
}

// --- translation ---------------------------------------------------------------

func policyResult(p *domain.SourcePolicy) PolicyResult {
	return PolicyResult{SourcePolicyId: p.Id().String(), Key: p.Key().String(), Enabled: p.Enabled(), Version: p.Version()}
}

func runResult(r *domain.AcquisitionRun) RunResult {
	return RunResult{
		RunId: r.Id().String(), SourcePolicyId: r.PolicyId().String(), State: r.State().String(),
		Language: r.Language().String(), ItemCount: r.ItemCount(), BatchLimit: r.BatchLimit(), Version: r.Version(), TerminalReason: r.TerminalReason(),
	}
}

// refusal translates a domain refusal without leaking its wording to a caller
// that did not need it. A version conflict is called by its name, because the
// caller's correct response is to reload and decide again.
func refusal(err error) error {
	var domainErr *domain.Error
	if asDomainError(err, &domainErr) && domainErr.Code == domain.CodeVersionConflict {
		return wrapError(CodeVersionConflict, err, "the aggregate has moved on")
	}
	if already, ok := err.(*Error); ok {
		return already
	}
	return wrapError(CodeRefused, err, "the command was refused")
}

// storeError keeps a port's not-found distinguishable, because a caller's
// correct response differs, and leaves everything else opaque.
func storeError(err error, doing string) error {
	if IsNotFound(err) {
		return wrapError(CodeNotFound, err, "%s", doing)
	}
	if already, ok := err.(*Error); ok {
		return already
	}
	return wrapError(CodeRefused, err, "%s", doing)
}
