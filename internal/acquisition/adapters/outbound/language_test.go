package outbound_test

import (
	"context"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The language a tenant declares for a source is stored on the policy and the
// run, and leaves on EVT-ACQ-001 as `locale` (ADR-0035). Tenant A declares
// Turkish and Tenant B declares nothing, for the same policy, run and item
// ids: each fact carries its own tenant's answer.
func TestTenantIsolationTheDeclaredLanguageTravelsFromRegistrationToTheFact(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	for _, who := range []struct {
		fixture  tenanttest.Fixture
		language string
	}{{r.pair.A, "TR-tr"}, {r.pair.B, ""}} {
		tenant := who.fixture.Tenant.String()
		registered, err := r.svc.RegisterPrivateSource(ctx, who.fixture.Context, application.RegisterPrivateSourceCommand{
			AssertedTenant: tenant, SourcePolicyId: policyIdRaw, Key: "zes", Method: "feed",
			Endpoint: "https://example.com/feed", SourceType: "official", Compliance: r.compliance(), Language: who.language,
		})
		if err != nil {
			t.Fatalf("register for %s: %v", who.fixture.Name, err)
		}
		if _, err := r.svc.Enable(ctx, who.fixture.Context, application.PolicyStateCommand{
			AssertedTenant: tenant, SourcePolicyId: registered.SourcePolicyId, ExpectedVersion: registered.Version,
		}); err != nil {
			t.Fatal(err)
		}
		run, err := r.svc.StartRun(ctx, who.fixture.Context, application.StartRunCommand{
			AssertedTenant: tenant, SourcePolicyId: registered.SourcePolicyId, RunId: runIdRaw, BatchLimit: 5,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.svc.RecordItem(ctx, who.fixture.Context, application.RecordItemCommand{
			AssertedTenant: tenant, RunId: run.RunId, ExpectedVersion: run.Version, RawItemId: itemIdRaw,
			SourceItemId: "item-1", ContentHash: sk.ContentHashOf([]byte("x")).String(), ObjectClass: "raw", FetchedAt: r.now,
		}); err != nil {
			t.Fatal(err)
		}
	}

	policyA, err := r.store.LoadPolicy(ctx, r.pair.A.Scope, mustPolicyId(t))
	if err != nil || policyA.Language().String() != "tr-TR" {
		t.Fatalf("tenant A's stored policy language = %q (%v)", policyA.Language(), err)
	}
	runA, err := r.store.LoadRun(ctx, r.pair.A.Scope, mustRunId(t))
	if err != nil || runA.Language().String() != "tr-TR" {
		t.Fatalf("tenant A's stored run language = %q (%v)", runA.Language(), err)
	}
	runB, err := r.store.LoadRun(ctx, r.pair.B.Scope, mustRunId(t))
	if err != nil || !runB.Language().IsZero() {
		t.Fatalf("tenant B's run has a language it never declared: %q (%v)", runB.Language(), err)
	}
	listed, err := r.svc.ListPolicies(ctx, r.pair.A.Context, tenanttest.TenantARaw, application.PageRequest{Limit: 10})
	if err != nil || len(listed.Items) != 1 || listed.Items[0].Language != "tr-TR" {
		t.Fatalf("tenant A's listing = %+v (%v)", listed.Items, err)
	}

	for _, who := range []struct {
		fixture tenanttest.Fixture
		locale  string
	}{{r.pair.A, "tr-TR"}, {r.pair.B, ""}} {
		sent := relayFor(t, r.store, who.fixture.Tenant, r.now)
		var found bool
		for _, msg := range sent {
			if msg.Envelope.EventType != events.RawItemAccepted {
				continue
			}
			payload, err := events.DecodePayload[events.RawItemAcceptedV1](msg.Envelope)
			if err != nil || payload.Locale != who.locale {
				t.Fatalf("%s's fact carries locale %q (%v), want %q", who.fixture.Name, payload.Locale, err, who.locale)
			}
			found = true
		}
		if !found {
			t.Fatalf("no raw item fact was sent for %s", who.fixture.Name)
		}
	}

	// A language that is not a tag is the caller's mistake, refused before
	// anything is stored.
	if _, err := r.svc.RegisterPrivateSource(ctx, r.pair.A.Context, application.RegisterPrivateSourceCommand{
		AssertedTenant: tenanttest.TenantARaw, Key: "other", Method: "feed", Endpoint: "https://example.com/other",
		SourceType: "official", Compliance: r.compliance(), Language: "Turkish",
	}); err == nil {
		t.Fatal("a language that is not a BCP 47 tag was accepted")
	}
}
