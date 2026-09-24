package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// Admission in the console is Tenant Management's real use case over its
// in-memory store (ADR-0033 decision 4). Nothing here decides who may act
// where: the store is seeded from the process's configuration, and every
// route asks the use case on every request, the way a deployed adapter asks
// FN-API-11. A membership the seed did not write is a 403 at every stage.
//
// The seed is the harness's one liberty, and it is written down here so that
// what an operator can do in the console is never mistaken for what a tenant
// can do on the platform: every configured subject is a member of every
// configured tenant, with every grant the paired fixtures know, or with the
// read-only subset when its name says "reader".

const (
	// seedRegion is the residency every seeded tenant is eligible for, and
	// where its cell is placed. One region: the console is one process.
	seedRegion = "eu-central-1"
	// seedWriter is the writer that holds authority for every context in the
	// seeded tenants. The console is that writer: it is the process that
	// composes every context's adapter.
	seedWriter = "localconsole"
	// seedBudget is the budget policy the seeded entitlement profile names.
	seedBudget = "budget-local"
	// seedPolicyVersion is the entitlement policy version every decision
	// carries. Proposed, like everything the harness seeds.
	seedPolicyVersion = 1
	// seedFeature is the one feature the seeded profile entitles, with the
	// quota below. A profile entitles nothing by default, so it must name
	// something; no stage reads the profile yet, so the name is the harness's.
	seedFeature = "localconsole-pages"
	seedQuota   = 1000
	// seedBootstrapReceipt is the identity of the bootstrap receipt each
	// seeded tenant is provisioned against. The console has no security
	// journal; the receipt is the harness's, like the rest of the seed.
	seedBootstrapReceipt = "sjr-localconsole-bootstrap"
)

// admissions is the seeded store and the use case over it. For yields the
// admission source a stage hands its adapter: one per bounded context,
// because a selection is per context and the store holds one authority
// binding per tenant and context.
type admissions struct {
	store *outbound.MemoryStore
	svc   *application.AdmissionService
	ids   sk.IdGenerator
}

// newAdmissions seeds every tenant with every subject for every bounded
// context named, and builds the use case over the result.
func newAdmissions(tenants, subjects []string, placement string, contexts []string, clock sk.Clock, ids sk.IdGenerator) (*admissions, error) {
	if len(tenants) == 0 || len(subjects) == 0 || len(contexts) == 0 {
		return nil, errors.New("localconsole: admission needs at least one tenant, one subject and one bounded context")
	}
	if ids == nil {
		ids = sk.RandomIdGenerator{}
	}
	store := outbound.NewMemoryStore()
	for _, tenant := range tenants {
		if err := seedTenant(store, tenant, subjects, placement, contexts); err != nil {
			return nil, err
		}
	}
	svc, err := application.NewAdmissionService(
		store.Accounts(), store.Memberships(), store.Placements(), store.Entitlements(), store.Authorities(), store.Allowlist(),
		store.Ledger(), clock,
	)
	if err != nil {
		return nil, err
	}
	return &admissions{store: store, svc: svc, ids: ids}, nil
}

// For is the admission source for one bounded context.
func (a *admissions) For(boundedContext string) (httpauth.AdmissionSource, error) {
	return inbound.NewInProcessAdmission(a.svc, boundedContext, a.ids)
}

// seedTenant writes one admissible tenant: an account filed by the bootstrap
// transaction with its never-reuse reservation and then activated, a
// placement in the console's cell inside its residency, an entitlement
// profile, an authority binding per context, and one membership per subject.
// A tenant named twice is refused, as re-provisioning an identifier is.
func seedTenant(store *outbound.MemoryStore, tenant string, subjects []string, placement string, contexts []string) error {
	requested, err := domain.ParseRequestedTenant(tenant)
	if err != nil {
		return fmt.Errorf("localconsole: CONSOLE_TENANTS entry %q: %w", tenant, err)
	}
	scope, err := requested.LookupScope()
	if err != nil {
		return err
	}
	region, err := domain.ParseRegion(seedRegion)
	if err != nil {
		return err
	}
	residency, err := domain.NewResidencyEligibility(region)
	if err != nil {
		return err
	}
	provisioned, err := domain.ProvisionAccount(scope, residency)
	if err != nil {
		return err
	}
	account, err := provisioned.Activate()
	if err != nil {
		return err
	}
	placed, err := domain.PlaceTenant(scope, domain.CellId(placement), region)
	if err != nil {
		return fmt.Errorf("localconsole: CONSOLE_PLACEMENT %q: %w", placement, err)
	}
	budget, err := domain.ParseBudgetPolicyRef(seedBudget)
	if err != nil {
		return err
	}
	feature, err := domain.ParseFeatureKey(seedFeature)
	if err != nil {
		return err
	}
	profile, err := domain.GrantEntitlements(scope, seedPolicyVersion, budget, map[domain.FeatureKey]uint64{feature: seedQuota})
	if err != nil {
		return err
	}
	writer, err := domain.ParseWriterId(seedWriter)
	if err != nil {
		return err
	}
	bootstrap, err := domain.NewSecurityReceipt(scope, domain.ReceiptTenantBootstrap, 1, seedBootstrapReceipt)
	if err != nil {
		return err
	}
	reservation, err := domain.ReserveErasureRecord(scope, bootstrap)
	if err != nil {
		return err
	}
	ctx := context.Background()
	if err := store.Bootstrapper().Bootstrap(ctx, scope, provisioned, reservation); err != nil {
		return fmt.Errorf("localconsole: CONSOLE_TENANTS entry %q: %w", tenant, err)
	}
	steps := []error{
		store.Administration().Save(ctx, scope, account, provisioned.TenantEpoch()),
		store.PutPlacement(scope, placed),
		store.PutEntitlements(scope, profile),
	}
	for _, name := range contexts {
		boundedContext, err := domain.ParseBoundedContext(name)
		if err != nil {
			return fmt.Errorf("localconsole: bounded context %q: %w", name, err)
		}
		binding, err := domain.BindAuthority(scope, boundedContext, writer)
		if err != nil {
			return err
		}
		steps = append(steps, store.PutAuthority(scope, binding))
	}
	for _, subject := range subjects {
		grants, err := sk.NewGrantSet(grantsFor(subject)...)
		if err != nil {
			return err
		}
		membership, err := domain.GrantMembership(scope, subject, grants)
		if err != nil {
			return fmt.Errorf("localconsole: CONSOLE_SUBJECTS entry %q: %w", subject, err)
		}
		steps = append(steps, store.PutMembership(scope, membership))
	}
	return errors.Join(steps...)
}

// grantsFor is the seed's one rule: a subject whose name says reader holds
// only the read grants; every other subject holds every grant the paired
// fixtures know. The grants themselves are the fixtures' register, so a grant
// a context adds without registering it there is one the console cannot
// exercise — which is the register doing its job.
func grantsFor(subject string) []sk.Grant {
	if !strings.Contains(strings.ToLower(subject), "reader") {
		return tenanttest.FullGrants
	}
	var out []sk.Grant
	for _, g := range tenanttest.FullGrants {
		if strings.HasSuffix(string(g), ":read") {
			out = append(out, g)
		}
	}
	return out
}
