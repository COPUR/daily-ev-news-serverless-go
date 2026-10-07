package domain_test

import (
	"errors"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// A source's declared language (ADR-0035): parsed to one canonical tag,
// carried from the policy (or the definition it subscribes to) onto the run
// when the run is accepted, and from the run onto every receipt.

func mustLanguage(t *testing.T, raw string) domain.SourceLanguage {
	t.Helper()
	l, err := domain.ParseSourceLanguage(raw)
	if err != nil {
		t.Fatalf("ParseSourceLanguage(%q): %v", raw, err)
	}
	return l
}

func TestASourceLanguageIsOneCanonicalBCP47Tag(t *testing.T) {
	for raw, want := range map[string]string{
		"tr": "tr", "TR": "tr", "tr-TR": "tr-TR", "TR-tr": "tr-TR", "tr_tr": "tr-TR",
		" en-gb ": "en-GB", "zh-hant-tw": "zh-Hant-TW", "es-419": "es-419", "ast": "ast",
	} {
		if got := mustLanguage(t, raw).String(); got != want {
			t.Errorf("%q canonicalised to %q, want %q", raw, got, want)
		}
	}
	for _, bad := range []string{"", " ", "t", "turkish", "tr-", "-tr", "tr--TR", "t1", "tr-TOOLONGSUB", "tr TR", "tr-TR-ü"} {
		if _, err := domain.ParseSourceLanguage(bad); !errors.Is(err, domain.ErrInvalidLanguage) {
			t.Errorf("%q: %v, want ErrInvalidLanguage", bad, err)
		}
	}
}

func TestTheRunCarriesThePolicysLanguageOntoEveryReceipt(t *testing.T) {
	p := tenanttest.Paired(t)
	id, _ := domain.ParseSourcePolicyId(policyIdRaw)
	policy, _, err := domain.RegisterPrivateSourcePolicy(p.A.Scope, id, mustKey(t, "zes"), domain.MethodFeed,
		mustEndpoint(t), domain.SourceOfficial, compliance(t, domain.MethodFeed), t0, domain.WithLanguage(mustLanguage(t, "tr")))
	if err != nil {
		t.Fatal(err)
	}
	if policy.Language().String() != "tr" {
		t.Fatalf("policy language = %q", policy.Language())
	}
	if _, err := policy.Enable(policy.Version(), t0); err != nil {
		t.Fatal(err)
	}
	run := acceptRun(t, policy, 5)
	if run.Language().String() != "tr" {
		t.Fatalf("run language = %q, want the policy's", run.Language())
	}
	if _, err := run.Start(run.Version(), t0); err != nil {
		t.Fatal(err)
	}
	itemId, _ := domain.ParseRawItemId("raw_2m9q4x7k3b8vn5htgpr61z")
	evts, err := run.AcceptItem(itemId, "item-1", sk.ContentHashOf([]byte("x")), "raw", t0, run.Version(), t0)
	if err != nil {
		t.Fatal(err)
	}
	accepted, ok := evts[0].(domain.RawItemAccepted)
	if !ok || accepted.Language.String() != "tr" {
		t.Fatalf("the receipt fact does not carry the run's language: %+v", evts[0])
	}
	// A policy registered without a language issues receipts without one.
	bare := enabledPolicy(t, p.A.Scope)
	if acceptRun(t, bare, 5).Language().IsZero() == false {
		t.Fatal("a run of a policy with no language has one")
	}
}

func TestASubscriptionInheritsItsDefinitionsLanguage(t *testing.T) {
	p := tenanttest.Paired(t)
	defId, _ := domain.ParsePlatformSourceDefinitionId(defIdRaw)
	def, _, err := domain.DefinePlatformSource(sk.PlatformScope(), defId, mustKey(t, "epdk"), domain.MethodAPI,
		mustEndpoint(t), domain.SourceOfficial, compliance(t, domain.MethodAPI), t0, domain.WithLanguage(mustLanguage(t, "tr")))
	if err != nil {
		t.Fatal(err)
	}
	if def.Language().String() != "tr" {
		t.Fatalf("definition language = %q", def.Language())
	}
	id, _ := domain.ParseSourcePolicyId(policyIdRaw)
	sub, _, err := domain.SubscribeToPlatformSource(p.A.Scope, id, def, t0)
	if err != nil {
		t.Fatal(err)
	}
	if sub.Language() != def.Language() {
		t.Fatalf("subscription language = %q, want the definition's", sub.Language())
	}
}

func TestRehydrationKeepsTheLanguage(t *testing.T) {
	p := tenanttest.Paired(t)
	policy := privatePolicy(t, p.A.Scope)
	tr := mustLanguage(t, "tr-TR")
	restored, err := domain.RehydrateSourcePolicy(policy.Scope(), policy.Id(), policy.Key(), policy.Method(), policy.Endpoint(),
		policy.SourceType(), policy.Compliance(), policy.Subscription(), policy.Enabled(), policy.Version(),
		policy.CreatedAt(), policy.UpdatedAt(), domain.WithLanguage(tr))
	if err != nil || restored.Language() != tr {
		t.Fatalf("restored policy language = %q (%v)", restored.Language(), err)
	}
	def := platformDefinition(t)
	restoredDef, err := domain.RehydratePlatformSourceDefinition(def.Scope(), def.Id(), def.Key(), def.Method(), def.Endpoint(),
		def.SourceType(), def.Compliance(), def.Enabled(), def.Version(), def.CreatedAt(), def.UpdatedAt(), domain.WithLanguage(tr))
	if err != nil || restoredDef.Language() != tr {
		t.Fatalf("restored definition language = %q (%v)", restoredDef.Language(), err)
	}
	run := acceptRun(t, enabledPolicy(t, p.A.Scope), 5)
	restoredRun, err := domain.RehydrateRun(run.Scope(), run.Id(), run.PolicyId(), run.PolicyVersion(), run.State(), run.BatchLimit(),
		run.Receipts(), run.TerminalReason(), run.Version(), run.AcceptedAt(), run.UpdatedAt(), domain.WithLanguage(tr), nil)
	if err != nil || restoredRun.Language() != tr {
		t.Fatalf("restored run language = %q (%v)", restoredRun.Language(), err)
	}
}
