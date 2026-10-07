package pipeline_test

// Data key design plan slice DKP-16 (backlog DKB-09), closed by evidence.
//
// DKB-09 worried that a draft's idempotency comes from an identity derived
// from the raw item, so once an article is erased a replay of the same raw
// item would recreate it. That replay needs an erasure that removes one
// article and leaves its tenant able to act, and no such capability exists:
// no Content use case, requirement or ADR erases a single article. Erasure is
// a whole-tenant path (ADR-0013: offboarding, export, erasure, tombstone),
// and a tenant on that path is refused admission at every step, so a
// redelivered raw-item fact has no admitted context to be handled under.
//
// This file proves that through the real use cases: Tenant Management's
// admission and administration over its in-memory store, Acquisition's
// collection, and Content's raw-item normalizer. It does not prove that
// Content's rows are gone after erasure; the per-participant erasure workers
// (FN-EVT-06B) do not exist, so nothing here deletes them. What it proves is
// that the path which could recreate them is closed at admission, which holds
// whether the rows are gone or not.
//
// It also proves ADR-0013 clause 8's never-reuse rule, which the admission
// argument depends on: an erased tenant's identifier cannot be provisioned
// again, so no new tenant can inherit the identifier and be admitted to
// handle the replay. Tenant A reaches its tombstone through the terminal
// transaction, which appends the DATA-16 tombstone with the account's
// terminal state, and re-provisioning its identifier is then refused by the
// exact tenant-id check and by the bootstrap transaction alike.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	cntapp "github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	tmout "github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/adapters/outbound"
	tmapp "github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
	tmdomain "github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// The tenant control seed. Every value is harness data, Proposed like the
// store it is written to.
const (
	// controlRegion is the residency every seeded tenant is eligible for
	// and the region its cell is placed in.
	controlRegion = "eu-central-1"
	// controlContext is the bounded context the authority binding names.
	// The normalizer acts in Content, so admission is asked for Content.
	controlContext = "content"
	// controlWriter holds Content's authority for the seeded tenants.
	controlWriter = "content-worker"
	// controlFamily is the command family the relay is allowlisted for:
	// CMD-CNT-001, content.process.requested.v1.
	controlFamily  = "CMD-CNT-001"
	controlBudget  = "budget-pipeline"
	controlFeature = "pipeline-articles"
	// controlNonce binds each admission to a request.
	controlNonce = "dkp-16-replay"
)

// tenantControl is Tenant Management wired as a composition root would wire
// it: one store, the admission use case over it, the administration use case
// an operator's platform context drives lifecycle verbs through, and the
// provisioning and terminal use cases the broker's bootstrap and terminal
// aliases run.
type tenantControl struct {
	store        *tmout.MemoryStore
	admission    *tmapp.AdmissionService
	admin        *tmapp.AdministrationService
	provisioning *tmapp.ProvisioningService
	termination  *tmapp.TerminationService
	operator     sk.TenantContext
}

func wireTenantControl(t *testing.T, p tenanttest.Pair, tenants ...tenanttest.Fixture) *tenantControl {
	t.Helper()
	store := tmout.NewMemoryStore()
	admission, err := tmapp.NewAdmissionService(
		store.Accounts(), store.Memberships(), store.Placements(), store.Entitlements(), store.Authorities(), store.Allowlist(),
		store.Ledger(), sk.NewFixedClock(at),
	)
	if err != nil {
		t.Fatalf("admission: %v", err)
	}
	admin, err := tmapp.NewAdministrationService(store.Administration(), store.MembershipAdministration(), store.Placements(), store.Entitlements())
	if err != nil {
		t.Fatalf("administration: %v", err)
	}
	provisioning, err := tmapp.NewProvisioningService(store.Ledger(), store.Bootstrapper())
	if err != nil {
		t.Fatalf("provisioning: %v", err)
	}
	termination, err := tmapp.NewTerminationService(store.Accounts(), store.Termination())
	if err != nil {
		t.Fatalf("termination: %v", err)
	}
	control := &tenantControl{
		store: store, admission: admission, admin: admin, provisioning: provisioning, termination: termination,
		operator: p.Platform.Context,
	}
	for _, fixture := range tenants {
		control.seed(t, fixture)
	}
	return control
}

// seed provisions one admissible tenant through the provisioning use case,
// the exact tenant-id check and then the bootstrap transaction that files its
// account with its never-reuse reservation, activates it, and writes a
// placement in the fixture's cell inside its residency, an entitlement
// profile, Content's authority binding, the fixture subject's membership, and
// the relay's allowlist entry for one command family.
func (c *tenantControl) seed(t *testing.T, fixture tenanttest.Fixture) {
	t.Helper()
	region, err := tmdomain.ParseRegion(controlRegion)
	if err != nil {
		t.Fatal(err)
	}
	residency, err := tmdomain.NewResidencyEligibility(region)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	reserved, err := c.provisioning.ReserveTenantId(ctx, c.operator, provisioningRequest(t, fixture))
	if err != nil {
		t.Fatalf("reserving %s's id: %v", fixture.Name, err)
	}
	_, provisioned, err := c.provisioning.Bootstrap(ctx, c.operator, reserved, bootstrapReceipt(t, fixture.Scope), residency)
	if err != nil {
		t.Fatalf("bootstrapping %s: %v", fixture.Name, err)
	}
	account, err := provisioned.Activate()
	if err != nil {
		t.Fatal(err)
	}
	placed, err := tmdomain.PlaceTenant(fixture.Scope, tmdomain.CellId(tenanttest.CellPrimary), region)
	if err != nil {
		t.Fatal(err)
	}
	budget, err := tmdomain.ParseBudgetPolicyRef(controlBudget)
	if err != nil {
		t.Fatal(err)
	}
	feature, err := tmdomain.ParseFeatureKey(controlFeature)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := tmdomain.GrantEntitlements(fixture.Scope, 1, budget, map[tmdomain.FeatureKey]uint64{feature: 100})
	if err != nil {
		t.Fatal(err)
	}
	writer, err := tmdomain.ParseWriterId(controlWriter)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := tmdomain.BindAuthority(fixture.Scope, boundedContent(t), writer)
	if err != nil {
		t.Fatal(err)
	}
	grants, err := sk.NewGrantSet(tenanttest.FullGrants...)
	if err != nil {
		t.Fatal(err)
	}
	membership, err := tmdomain.GrantMembership(fixture.Scope, fixture.Principal.Subject, grants)
	if err != nil {
		t.Fatal(err)
	}
	writes := []error{
		c.store.Administration().Save(ctx, fixture.Scope, account, provisioned.TenantEpoch()),
		c.store.PutPlacement(fixture.Scope, placed),
		c.store.PutEntitlements(fixture.Scope, profile),
		c.store.PutAuthority(fixture.Scope, binding),
		c.store.PutMembership(fixture.Scope, membership),
		c.store.Allow(fixture.Scope, sk.ServiceOutboxRelay, controlFamily),
	}
	if err := errors.Join(writes...); err != nil {
		t.Fatalf("seeding %s: %v", fixture.Name, err)
	}
}

// provisioningRequest is the PlatformScope request to create the fixture's
// tenant. Both fixtures share the request hash on purpose: only the
// prospective identifier tells them apart.
func provisioningRequest(t *testing.T, fixture tenanttest.Fixture) tmdomain.TenantProvisioningRequest {
	t.Helper()
	hash, err := tmdomain.ParseRequestHash("sha256:" + strings.Repeat("16", 32))
	if err != nil {
		t.Fatal(err)
	}
	request, err := tmdomain.RequestProvisioning(hash, fixture.Tenant)
	if err != nil {
		t.Fatal(err)
	}
	return request
}

// bootstrapReceipt is the tenant's first security receipt, sequence 1; the
// terminal path's receipts follow it.
func bootstrapReceipt(t *testing.T, scope sk.DataScope) tmdomain.SecurityReceipt {
	t.Helper()
	r, err := tmdomain.NewSecurityReceipt(scope, tmdomain.ReceiptTenantBootstrap, 1, "sjr-dkp16-bootstrap")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func boundedContent(t *testing.T) tmdomain.BoundedContext {
	t.Helper()
	boundedContext, err := tmdomain.ParseBoundedContext(controlContext)
	if err != nil {
		t.Fatal(err)
	}
	return boundedContext
}

func requestedTenant(t *testing.T, fixture tenanttest.Fixture) tmdomain.RequestedTenant {
	t.Helper()
	requested, err := tmdomain.ParseRequestedTenant(fixture.Tenant.String())
	if err != nil {
		t.Fatal(err)
	}
	return requested
}

// admitActor is the human path: Tenant Management decides, and the kernel
// builds the context from that decision and nothing else.
func (c *tenantControl) admitActor(t *testing.T, ctx context.Context, fixture tenanttest.Fixture) (sk.TenantContext, sk.AdmissionDecision, error) {
	t.Helper()
	decision, err := c.admission.AdmitActor(ctx, tmapp.ActorAdmissionRequest{
		Actor:     fixture.Principal,
		Requested: requestedTenant(t, fixture),
		Context:   boundedContent(t),
		Nonce:     controlNonce,
	})
	if err != nil {
		return sk.TenantContext{}, sk.AdmissionDecision{}, err
	}
	tctx, err := sk.NewTenantContext(fixture.Principal, decision, at, tenanttest.AdmissionStaleness)
	return tctx, decision, err
}

// admitService is the relay's path: an allowlisted service asking to act for
// the tenant a fact names, for one command family.
func (c *tenantControl) admitService(t *testing.T, ctx context.Context, fixture tenanttest.Fixture) (sk.TenantContext, error) {
	t.Helper()
	return c.admission.AdmitService(ctx, tmapp.ServiceAdmissionRequest{
		Service:       sk.ServiceOutboxRelay,
		CommandFamily: controlFamily,
		Requested:     requestedTenant(t, fixture),
		Context:       boundedContent(t),
		Nonce:         controlNonce,
	})
}

func (c *tenantControl) account(t *testing.T, ctx context.Context, fixture tenanttest.Fixture) tmdomain.TenantAccount {
	t.Helper()
	account, err := c.store.Administration().Load(ctx, fixture.Scope)
	if err != nil {
		t.Fatalf("loading %s's account: %v", fixture.Name, err)
	}
	return account
}

// lifecycleMove is one step of the terminal path. An operator verb goes
// through the administration use case; the terminal intent goes through the
// terminal use case, which appends the DATA-16 tombstone with the account's
// terminal state; every other step is the broker's (FN-WRK-29), which does
// not exist yet, so it is the aggregate's own transition saved under the
// epoch it was read at.
type lifecycleMove struct {
	name     string
	operator tmapp.LifecycleStep
	broker   func(tmdomain.TenantAccount) (tmdomain.TenantAccount, error)
	terminal tmdomain.SecurityReceipt
	reaches  tmdomain.LifecycleState
}

func terminalPath(t *testing.T, scope sk.DataScope) []lifecycleMove {
	t.Helper()
	receipt := func(kind tmdomain.ReceiptKind, sequence uint64, identity string) tmdomain.SecurityReceipt {
		r, err := tmdomain.NewSecurityReceipt(scope, kind, sequence, identity)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	startFence := receipt(tmdomain.ReceiptLifecycleStartFence, 2, "sjr-dkp16-start")
	negative := receipt(tmdomain.ReceiptSecurityNegative, 3, "sjr-dkp16-negative")
	erasureStart := receipt(tmdomain.ReceiptErasureStartFence, 4, "sjr-dkp16-erasure-start")
	terminal := receipt(tmdomain.ReceiptErasureTerminalIntent, 5, "sjr-dkp16-terminal")
	return []lifecycleMove{
		{name: "request suspension", operator: tmapp.StepRequestSuspension, reaches: tmdomain.LifecycleStartReceiptPending},
		{name: "lifecycle start fence", broker: func(a tmdomain.TenantAccount) (tmdomain.TenantAccount, error) {
			return a.ApplyLifecycleStartFence(startFence)
		}, reaches: tmdomain.LifecycleSuspending},
		{name: "final security check", broker: tmdomain.TenantAccount.BeginFinalSecurityCheck, reaches: tmdomain.LifecycleFinalSecurityReceiptPending},
		{name: "security negative", broker: func(a tmdomain.TenantAccount) (tmdomain.TenantAccount, error) {
			return a.ApplySecurityNegative(negative)
		}, reaches: tmdomain.LifecycleSuspended},
		{name: "request offboarding", operator: tmapp.StepRequestOffboarding, reaches: tmdomain.LifecycleOffboardingRequested},
		{name: "begin fencing", broker: tmdomain.TenantAccount.BeginFencing, reaches: tmdomain.LifecycleFencing},
		{name: "await erasure start fence", broker: tmdomain.TenantAccount.AwaitErasureStartFence, reaches: tmdomain.LifecycleErasureStartReceiptPending},
		{name: "erasure start fence", broker: func(a tmdomain.TenantAccount) (tmdomain.TenantAccount, error) {
			return a.ApplyErasureStartFence(erasureStart)
		}, reaches: tmdomain.LifecycleExportPending},
		{name: "begin deletion", broker: tmdomain.TenantAccount.BeginDeletion, reaches: tmdomain.LifecycleDeleting},
		{name: "begin verification", broker: tmdomain.TenantAccount.BeginVerification, reaches: tmdomain.LifecycleVerifying},
		{name: "await terminal intent", broker: tmdomain.TenantAccount.AwaitTerminalIntent, reaches: tmdomain.LifecycleTerminalReceiptPending},
		{name: "erasure terminal intent", terminal: terminal, reaches: tmdomain.LifecycleTombstoned},
	}
}

func (c *tenantControl) apply(t *testing.T, ctx context.Context, fixture tenanttest.Fixture, move lifecycleMove) tmdomain.TenantAccount {
	t.Helper()
	before := c.account(t, ctx, fixture)
	switch {
	case move.operator != "":
		if _, err := c.admin.ChangeLifecycle(ctx, c.operator, fixture.Tenant.String(), move.operator, before.TenantEpoch()); err != nil {
			t.Fatalf("%s: %v", move.name, err)
		}
	case !move.terminal.IsZero():
		if _, err := c.termination.ApplyErasureTerminalIntent(ctx, c.operator, move.terminal, before.TenantEpoch()); err != nil {
			t.Fatalf("%s: %v", move.name, err)
		}
	default:
		next, err := move.broker(before)
		if err != nil {
			t.Fatalf("%s: %v", move.name, err)
		}
		if err := c.store.Administration().Save(ctx, fixture.Scope, next, before.TenantEpoch()); err != nil {
			t.Fatalf("%s: saving: %v", move.name, err)
		}
	}
	after := c.account(t, ctx, fixture)
	if after.State() != move.reaches {
		t.Fatalf("%s left the account %s, want %s", move.name, after.State(), move.reaches)
	}
	return after
}

// TestTenantIsolationAnErasedTenantsRawItemCannotBeReplayed is DKP-16's
// evidence. Tenant A normalizes a raw item, is taken through offboarding and
// erasure to its tombstone, and a redelivery of the very same fact (same
// envelope, same event id) finds no admitted context to be handled under:
// neither the human principal nor the allowlisted relay is admitted at any
// step of the path. Tenant B, holding the identical raw item id, is untouched
// and still normalizes. The platform scope cannot normalize at all.
func TestTenantIsolationAnErasedTenantsRawItemCannotBeReplayed(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	plat := wire(t)
	control := wireTenantControl(t, p, p.A, p.B)

	// 1. Tenant A is admitted by Tenant Management, as a person and as the
	//    relay, and every step below acts under those contexts only.
	actorA, decisionA, err := control.admitActor(t, ctx, p.A)
	if err != nil {
		t.Fatalf("tenant A's member was not admitted while active: %v", err)
	}
	relayA, err := control.admitService(t, ctx, p.A)
	if err != nil {
		t.Fatalf("the relay was not admitted to tenant A while active: %v", err)
	}
	admittedA := p.A
	admittedA.Context = actorA

	// 2. A raw item is collected and normalized; the relay's redelivery of the
	//    same fact is the idempotent no-op it has always been.
	envelope, payload := plat.collectOne(t, ctx, admittedA)
	first, err := plat.normalizer.Handle(ctx, actorA, envelope, payload)
	if err != nil {
		t.Fatalf("tenant A could not normalize its own raw item: %v", err)
	}
	again, err := plat.normalizer.Handle(ctx, relayA, envelope, payload)
	if err != nil {
		t.Fatalf("the relay's redelivery to active tenant A: %v", err)
	}
	if again.ArticleId != first.ArticleId {
		t.Fatalf("a redelivery while active made a second article: %s then %s", first.ArticleId, again.ArticleId)
	}

	// 3. Tenant A is taken to its tombstone. At every step, the first one
	//    included, admission refuses both principals: no state on the path
	//    between active and tombstoned admits anyone.
	var tombstoned tmdomain.TenantAccount
	for _, move := range terminalPath(t, p.A.Scope) {
		tombstoned = control.apply(t, ctx, p.A, move)
		if _, _, err := control.admitActor(t, ctx, p.A); !errors.Is(err, tmapp.ErrTenantNotAdmissible) {
			t.Fatalf("after %s (%s), admitting tenant A's member = %v, want ErrTenantNotAdmissible", move.name, tombstoned.State(), err)
		}
		if _, err := control.admitService(t, ctx, p.A); !errors.Is(err, tmapp.ErrTenantNotAdmissible) {
			t.Fatalf("after %s (%s), admitting the relay to tenant A = %v, want ErrTenantNotAdmissible", move.name, tombstoned.State(), err)
		}
	}
	if !tombstoned.IsTombstoned() {
		t.Fatalf("the terminal path ended in %s", tombstoned.State())
	}

	// 4. The same envelope is redelivered. A relay admits per delivery, so
	//    the handler is never reached, and nothing is written.
	rowsBefore := sortedRows(plat)
	redeliver := func(admit func() (sk.TenantContext, error)) error {
		tctx, err := admit()
		if err != nil {
			return err
		}
		_, err = plat.normalizer.Handle(ctx, tctx, envelope, payload)
		return err
	}
	asMember := func() (sk.TenantContext, error) {
		tctx, _, err := control.admitActor(t, ctx, p.A)
		return tctx, err
	}
	asRelay := func() (sk.TenantContext, error) {
		return control.admitService(t, ctx, p.A)
	}
	if err := redeliver(asMember); !errors.Is(err, tmapp.ErrTenantNotAdmissible) {
		t.Fatalf("a redelivery under tenant A's member after erasure = %v, want ErrTenantNotAdmissible", err)
	}
	if err := redeliver(asRelay); !errors.Is(err, tmapp.ErrTenantNotAdmissible) {
		t.Fatalf("a redelivery under the relay after erasure = %v, want ErrTenantNotAdmissible", err)
	}
	if after := sortedRows(plat); !slices.Equal(rowsBefore, after) {
		t.Fatalf("a refused redelivery wrote to Content:\nbefore %v\nafter  %v", rowsBefore, after)
	}

	// 5. Nor does anything admitted before the erasure carry over. The
	//    decision tenant A's member held is stale once its bound passes, a
	//    decision carrying the tombstoned account's lifecycle is refused by
	//    the kernel, and the context built before it is behind the fence.
	later := at.Add(tenanttest.AdmissionStaleness + time.Second)
	if _, err := sk.NewTenantContext(p.A.Principal, decisionA, later, tenanttest.AdmissionStaleness); !errors.Is(err, sk.ErrAdmissionStale) {
		t.Fatalf("the pre-erasure decision re-presented after its bound = %v, want ErrAdmissionStale", err)
	}
	projected := decisionA
	projected.Lifecycle = tombstoned.KernelLifecycle()
	if _, err := sk.NewTenantContext(p.A.Principal, projected, at, tenanttest.AdmissionStaleness); !errors.Is(err, sk.ErrTenantSuspended) {
		t.Fatalf("a decision carrying the tombstoned lifecycle = %v, want ErrTenantSuspended", err)
	}
	current := decisionA.Epochs
	current.Lifecycle = tombstoned.TenantEpoch()
	if err := actorA.EnsureEpochsCurrent(current); !errors.Is(err, sk.ErrAdmissionStale) {
		t.Fatalf("the pre-erasure context against the tombstoned epoch = %v, want ErrAdmissionStale", err)
	}

	// 6. The tombstone is terminal: no aggregate transition leaves it and no
	//    operator verb is offered from it.
	leaves := map[string]func(tmdomain.TenantAccount) (tmdomain.TenantAccount, error){
		"activate":              tmdomain.TenantAccount.Activate,
		"request reactivation":  tmdomain.TenantAccount.RequestReactivation,
		"complete reactivation": tmdomain.TenantAccount.CompleteReactivation,
		"request suspension":    tmdomain.TenantAccount.RequestSuspension,
		"request offboarding":   tmdomain.TenantAccount.RequestOffboarding,
		"recover identity":      tmdomain.TenantAccount.RecoverIdentity,
	}
	for name, leave := range leaves {
		if _, err := leave(tombstoned); !errors.Is(err, tmdomain.ErrInvalidLifecycleTransition) {
			t.Errorf("%s from the tombstone = %v, want ErrInvalidLifecycleTransition", name, err)
		}
	}
	if steps := tmapp.StepsFrom(tmdomain.LifecycleTombstoned); len(steps) != 0 {
		t.Errorf("an operator is offered %v from the tombstone", steps)
	}
	_, err = control.admin.ChangeLifecycle(ctx, control.operator, p.A.Tenant.String(), tmapp.StepRequestReactivation, tombstoned.TenantEpoch())
	if !errors.Is(err, tmapp.ErrIllegalTransition) {
		t.Errorf("an operator reactivating the tombstone = %v, want ErrIllegalTransition", err)
	}

	// 7. The platform scope cannot normalize: it is not a tenant, so the
	//    handler has nothing to check the fact's tenant against, and the use
	//    case refuses a platform context outright.
	if _, err := plat.normalizer.Handle(ctx, p.Platform.Context, envelope, payload); err == nil {
		t.Fatal("the platform scope normalized tenant A's raw item")
	}
	_, err = plat.content.NormalizeRawItem(ctx, p.Platform.Context, cntapp.NormalizeRawItemCommand{
		MessageId: envelope.EventId, RawItemId: payload.RawItemId, SourcePolicyId: payload.SourcePolicyId,
		SourceHash: payload.ContentHash, Headline: "Corridor opens", Body: "The corridor opens in March.",
		Locale: "en", NormalizedBy: "svc_content_normalizer",
	})
	if !errors.Is(err, cntapp.ErrNotAdmitted) {
		t.Fatalf("NormalizeRawItem under the platform scope = %v, want ErrNotAdmitted", err)
	}
	if after := sortedRows(plat); !slices.Equal(rowsBefore, after) {
		t.Fatal("a platform-scope attempt wrote to Content")
	}

	// 8. Tenant B holds the identical raw item id and is untouched by A's
	//    erasure: still admitted, it collects and normalizes to the same
	//    derived article id, in its own scope.
	actorB, _, err := control.admitActor(t, ctx, p.B)
	if err != nil {
		t.Fatalf("tenant B was refused after tenant A's erasure: %v", err)
	}
	relayB, err := control.admitService(t, ctx, p.B)
	if err != nil {
		t.Fatalf("the relay was refused tenant B after tenant A's erasure: %v", err)
	}
	admittedB := p.B
	admittedB.Context = actorB
	envelopeB, payloadB := plat.collectOne(t, ctx, admittedB)
	if payloadB.RawItemId != payload.RawItemId {
		t.Fatalf("tenant B's raw item is %s, tenant A's %s; the fixture must share it", payloadB.RawItemId, payload.RawItemId)
	}
	articleB, err := plat.normalizer.Handle(ctx, relayB, envelopeB, payloadB)
	if err != nil {
		t.Fatalf("tenant B could not normalize the shared raw item id: %v", err)
	}
	if articleB.ArticleId != first.ArticleId {
		t.Fatalf("tenant B derived %s from the raw item tenant A derived %s from", articleB.ArticleId, first.ArticleId)
	}
	page, err := plat.content.ListByState(ctx, actorB, "", "DRAFT", cntapp.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].Id.String() != articleB.ArticleId {
		t.Fatalf("tenant B holds %+v after normalizing one raw item", page.Items)
	}

	// 9. Tenant A's identifier is never provisioned again (ADR-0013 clause
	//    8), so no new tenant can inherit it and be admitted to handle the
	//    replay. The exact tenant-id check refuses it, and so does the
	//    bootstrap transaction itself, which writes nothing: A's account is
	//    still the tombstoned one, the ledger still holds A's tombstone, and
	//    admission still refuses. Tenant B's identifier, live and reserved, is
	//    refused as well, and the platform scope has no identifier to
	//    provision.
	rowsBeforeReprovisioning := sortedRows(plat)
	if _, err := control.provisioning.ReserveTenantId(ctx, control.operator, provisioningRequest(t, p.A)); !errors.Is(err, tmapp.ErrTenantIdNotReusable) {
		t.Fatalf("re-provisioning erased tenant A's id = %v, want ErrTenantIdNotReusable", err)
	}
	residency, err := tmdomain.NewResidencyEligibility(mustRegion(t))
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := tmdomain.ProvisionAccount(p.A.Scope, residency)
	if err != nil {
		t.Fatal(err)
	}
	reservation, err := tmdomain.ReserveErasureRecord(p.A.Scope, bootstrapReceipt(t, p.A.Scope))
	if err != nil {
		t.Fatal(err)
	}
	if err := control.store.Bootstrapper().Bootstrap(ctx, p.A.Scope, fresh, reservation); !errors.Is(err, tmapp.ErrTenantIdNotReusable) {
		t.Fatalf("a bootstrap transaction for erased tenant A's id = %v, want ErrTenantIdNotReusable", err)
	}
	if account := control.account(t, ctx, p.A); !account.IsTombstoned() {
		t.Fatalf("a refused re-provisioning left tenant A's account %s", account.State())
	}
	if standing, err := control.store.Ledger().Standing(ctx, p.A.Scope); err != nil || !standing.IsTombstoned() {
		t.Fatalf("tenant A's ledger standing after the refusal: %+v %v", standing, err)
	}
	if err := redeliver(asRelay); !errors.Is(err, tmapp.ErrTenantNotAdmissible) {
		t.Fatalf("a redelivery after the refused re-provisioning = %v, want ErrTenantNotAdmissible", err)
	}
	if _, err := control.provisioning.ReserveTenantId(ctx, control.operator, provisioningRequest(t, p.B)); !errors.Is(err, tmapp.ErrTenantIdNotReusable) {
		t.Fatalf("re-provisioning live tenant B's id = %v, want ErrTenantIdNotReusable", err)
	}
	if _, err := control.store.Ledger().Standing(ctx, p.Platform.Scope); err == nil {
		t.Fatal("the platform scope has a never-reuse standing")
	}
	if after := sortedRows(plat); !slices.Equal(rowsBeforeReprovisioning, after) {
		t.Fatal("a refused re-provisioning, or the redelivery after it, wrote to Content")
	}
}

func mustRegion(t *testing.T) tmdomain.Region {
	t.Helper()
	region, err := tmdomain.ParseRegion(controlRegion)
	if err != nil {
		t.Fatal(err)
	}
	return region
}

// sortedRows is every Content row key, in order, so two snapshots compare.
func sortedRows(plat *platform) []string {
	rows := plat.contentRepo.Rows()
	slices.Sort(rows)
	return rows
}
