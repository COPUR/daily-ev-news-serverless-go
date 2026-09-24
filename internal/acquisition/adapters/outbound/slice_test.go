package outbound_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

const (
	policyIdRaw = "src_2m9q4x7k3b8vn5htgpr61z"
	runIdRaw    = "run_2m9q4x7k3b8vn5htgpr61z"
	itemIdRaw   = "raw_2m9q4x7k3b8vn5htgpr61z"
)

type rig struct {
	t     *testing.T
	pair  tenanttest.Pair
	store *outbound.Store
	refs  *outbound.ReferenceStore
	svc   *application.Service
	now   time.Time
}

func newRig(t *testing.T) *rig {
	t.Helper()
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	refs := outbound.NewReferenceStore()
	svc, err := application.NewService(store.Policies(), refs.Definitions(), store.Runs(), p.Clock, p.Ids)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return &rig{t: t, pair: p, store: store, refs: refs, svc: svc, now: p.Now}
}

func (r *rig) compliance() application.ComplianceInput {
	return application.ComplianceInput{
		FetchIntervalSeconds: 60,
		RequestsPerHour:      30,
		UserAgent:            "daily-ev-news/1.0 (+https://example.com/bot)",
		RobotsAllowed:        true,
		RobotsCheckedAt:      r.now.Add(-time.Hour),
	}
}

func (r *rig) registerAndEnable(ctx context.Context, tctx sk.TenantContext, tenant string) application.PolicyResult {
	r.t.Helper()
	registered, err := r.svc.RegisterPrivateSource(ctx, tctx, application.RegisterPrivateSourceCommand{
		AssertedTenant: tenant, SourcePolicyId: policyIdRaw, Key: "zes", Method: "feed",
		Endpoint: "https://example.com/feed", SourceType: "official", Compliance: r.compliance(),
	})
	if err != nil {
		r.t.Fatalf("RegisterPrivateSource: %v", err)
	}
	if registered.Enabled {
		r.t.Fatal("a newly registered policy is already collecting")
	}
	enabled, err := r.svc.Enable(ctx, tctx, application.PolicyStateCommand{
		AssertedTenant: tenant, SourcePolicyId: registered.SourcePolicyId, ExpectedVersion: registered.Version,
	})
	if err != nil {
		r.t.Fatalf("Enable: %v", err)
	}
	return enabled
}

// The whole slice, through the real store: register, enable, run, collect,
// complete, and the two catalogued facts on the outbox in order.
func TestTheSliceCollectsAndAnnouncesWhatItCollected(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	tenant := tenanttest.TenantARaw
	tctx := r.pair.A.Context

	policy := r.registerAndEnable(ctx, tctx, tenant)

	run, err := r.svc.StartRun(ctx, tctx, application.StartRunCommand{
		AssertedTenant: tenant, SourcePolicyId: policy.SourcePolicyId, RunId: runIdRaw, BatchLimit: 5,
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	if run.State != domain.StateFetching.String() {
		t.Fatalf("run state = %s, want FETCHING", run.State)
	}

	hash := sk.ContentHashOf([]byte("the bytes that were read"))
	afterItem, err := r.svc.RecordItem(ctx, tctx, application.RecordItemCommand{
		AssertedTenant: tenant, RunId: run.RunId, ExpectedVersion: run.Version,
		RawItemId: itemIdRaw, SourceItemId: "item-1", ContentHash: hash.String(),
		ObjectClass: "raw", FetchedAt: r.now,
	})
	if err != nil {
		t.Fatalf("RecordItem: %v", err)
	}
	if afterItem.ItemCount != 1 {
		t.Fatalf("item count = %d, want 1", afterItem.ItemCount)
	}

	done, err := r.svc.CompleteRun(ctx, tctx, application.FinishRunCommand{
		AssertedTenant: tenant, RunId: run.RunId, ExpectedVersion: afterItem.Version,
	})
	if err != nil {
		t.Fatalf("CompleteRun: %v", err)
	}
	if done.State != domain.StateCompleted.String() {
		t.Fatalf("final state = %s", done.State)
	}

	// The outbox holds every fact in order, and exactly two of them are in the
	// integration catalogue.
	pending, err := r.store.PendingOutbox(r.pair.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) < 5 {
		t.Fatalf("outbox holds %d facts, want the policy, run and item facts", len(pending))
	}
	for i := 1; i < len(pending); i++ {
		if pending[i-1].Sequence >= pending[i].Sequence {
			t.Fatal("the outbox is not in order, so a replay would reorder the facts")
		}
	}

	origin := outbound.Origin{Placement: tenanttest.CellPrimary, AuthorityEpoch: 5, TenantEpoch: 2}
	exported := map[string]int{}
	for _, e := range r.replayEvents(ctx, tctx, tenant) {
		pub, ok, err := outbound.ToIntegrationEvent(r.pair.A.Scope, origin, "evt_0000000000000001", e)
		if err != nil {
			t.Fatalf("%s: %v", e.EventName(), err)
		}
		if !ok {
			continue
		}
		exported[pub.Envelope.EventType]++
		raw, err := events.Encode(pub.Envelope, pub.Payload)
		if err != nil {
			t.Fatalf("encoding %s: %v", pub.Envelope.EventType, err)
		}
		decoded, err := events.Decode(raw)
		if err != nil {
			t.Fatalf("decoding %s: %v", pub.Envelope.EventType, err)
		}
		if decoded.Scope.TenantId != tenant || decoded.Authority.Context != "acquisition" {
			t.Errorf("%s carries the wrong provenance: %+v", pub.Envelope.EventType, decoded.Scope)
		}
	}
	if exported[events.RawItemAccepted] != 1 || exported[events.AcquisitionRunCompleted] != 1 {
		t.Errorf("exported facts = %v, want one of each catalogued fact", exported)
	}
}

// replayEvents drives the aggregate again to get the domain events, because the
// outbox stores records rather than the events themselves.
func (r *rig) replayEvents(ctx context.Context, tctx sk.TenantContext, tenant string) []domain.Event {
	r.t.Helper()
	policy, err := r.store.LoadPolicy(ctx, r.pair.A.Scope, mustPolicyId(r.t))
	if err != nil {
		r.t.Fatal(err)
	}
	runId, err := domain.ParseRunId(runIdRaw)
	if err != nil {
		r.t.Fatal(err)
	}
	run, err := r.store.LoadRun(ctx, r.pair.A.Scope, runId)
	if err != nil {
		r.t.Fatal(err)
	}
	itemId, err := domain.ParseRawItemId(itemIdRaw)
	if err != nil {
		r.t.Fatal(err)
	}
	// Rebuild an equivalent run so the events can be observed directly.
	fresh, accepted, err := domain.AcceptRun(runId, policy, nil, run.BatchLimit(), r.now)
	if err != nil {
		r.t.Fatal(err)
	}
	started, err := fresh.Start(fresh.Version(), r.now)
	if err != nil {
		r.t.Fatal(err)
	}
	item, err := fresh.AcceptItem(itemId, "item-1", sk.ContentHashOf([]byte("the bytes that were read")), "raw", r.now, fresh.Version(), r.now)
	if err != nil {
		r.t.Fatal(err)
	}
	finished, err := fresh.Complete(fresh.Version(), r.now)
	if err != nil {
		r.t.Fatal(err)
	}
	return append(append(append(accepted, started...), item...), finished...)
}

func mustPolicyId(t *testing.T) domain.SourcePolicyId {
	t.Helper()
	id, err := domain.ParseSourcePolicyId(policyIdRaw)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// Two tenants hold the same policy id without colliding, and neither can read
// the other's row.
func TestTenantIsolationTwoTenantsHoldTheSamePolicyId(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()

	a := r.registerAndEnable(ctx, r.pair.A.Context, tenanttest.TenantARaw)
	b := r.registerAndEnable(ctx, r.pair.B.Context, tenanttest.TenantBRaw)
	if a.SourcePolicyId != b.SourcePolicyId {
		t.Fatal("the fixtures no longer share an id, so this proves nothing")
	}

	// Tenant B's context cannot read tenant A's policy, and the refusal is a
	// not-found: the existence of another tenant's row is not observable.
	if _, err := r.svc.ListPolicies(ctx, r.pair.B.Context, tenanttest.TenantARaw, application.PageRequest{}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("tenant B listed tenant A's policies: %v", err)
	}
	page, err := r.svc.ListPolicies(ctx, r.pair.B.Context, tenanttest.TenantBRaw, application.PageRequest{})
	if err != nil {
		t.Fatalf("tenant B could not list its own: %v", err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("tenant B sees %d policies, want only its own", len(page.Items))
	}
}

// Every stored key leads with the scope that owns the row, so a query that
// forgot its scope has nothing to build a key from.
func TestTenantIsolationEveryStoredKeyLeadsWithItsScope(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.registerAndEnable(ctx, r.pair.A.Context, tenanttest.TenantARaw)
	r.registerAndEnable(ctx, r.pair.B.Context, tenanttest.TenantBRaw)

	rows := r.store.Rows()
	if len(rows) == 0 {
		t.Fatal("no rows were stored")
	}
	for _, row := range rows {
		if !strings.HasPrefix(row, "TENANT#") && !strings.HasPrefix(row, "PLATFORM#") {
			t.Errorf("row %q does not lead with a scope", row)
		}
	}
	// And the two tenants' rows are in different partitions.
	var aRows, bRows int
	for _, row := range rows {
		switch {
		case strings.HasPrefix(row, "TENANT#"+tenanttest.TenantARaw):
			aRows++
		case strings.HasPrefix(row, "TENANT#"+tenanttest.TenantBRaw):
			bRows++
		}
	}
	if aRows == 0 || bRows == 0 || aRows != bRows {
		t.Errorf("partitions are uneven: A=%d B=%d", aRows, bRows)
	}
}

// A grant the membership lacks is refused, the same way a foreign tenant is.
func TestTenantIsolationAcquisitionRequiresItsGrants(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	readOnly := r.pair.A.WithGrants(t, application.GrantRead)
	none := r.pair.A.WithGrants(t)

	_, err := r.svc.RegisterPrivateSource(ctx, readOnly, application.RegisterPrivateSourceCommand{
		AssertedTenant: tenanttest.TenantARaw, Key: "zes", Method: "feed",
		Endpoint: "https://example.com/feed", SourceType: "official", Compliance: r.compliance(),
	})
	if !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("a read grant registered a source: %v", err)
	}
	if _, err := r.svc.ListPolicies(ctx, none, tenanttest.TenantARaw, application.PageRequest{}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("a membership with no grants listed policies: %v", err)
	}
	if _, err := r.svc.ListPolicies(ctx, readOnly, tenanttest.TenantARaw, application.PageRequest{}); err != nil {
		t.Errorf("the read grant could not read: %v", err)
	}
}

// The compliance refusals reach the caller through the use case, not only the
// aggregate: an entry point cannot collect from a source that said no.
func TestTheUseCaseRefusesASourceThatSaidNo(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	bad := r.compliance()
	bad.RobotsAllowed = false

	_, err := r.svc.RegisterPrivateSource(ctx, r.pair.A.Context, application.RegisterPrivateSourceCommand{
		AssertedTenant: tenanttest.TenantARaw, SourcePolicyId: policyIdRaw, Key: "zes", Method: "scrape",
		Endpoint: "https://example.com/list", SourceType: "official", Compliance: bad,
	})
	if !errors.Is(err, application.ErrRefused) {
		t.Fatalf("a scrape of a source that said no was registered: %v", err)
	}

	impersonating := r.compliance()
	impersonating.UserAgent = "Mozilla/5.0 daily-ev-news (+https://example.com)"
	if _, err := r.svc.RegisterPrivateSource(ctx, r.pair.A.Context, application.RegisterPrivateSourceCommand{
		AssertedTenant: tenanttest.TenantARaw, SourcePolicyId: policyIdRaw, Key: "zes", Method: "feed",
		Endpoint: "https://example.com/feed", SourceType: "official", Compliance: impersonating,
	}); !errors.Is(err, application.ErrRefused) {
		t.Errorf("a policy imitating a browser was registered: %v", err)
	}
}
