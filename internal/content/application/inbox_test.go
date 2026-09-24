package application_test

import (
	"errors"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// normalizeCommand is one delivery of one collected item, identified by the
// message that carried it.
func normalizeCommand(messageId string) application.NormalizeRawItemCommand {
	return application.NormalizeRawItemCommand{
		MessageId: messageId,
		RawItemId: "raw_" + idSeed, SourcePolicyId: "src_" + idSeed,
		SourceHash: sk.ContentHashOf([]byte("collected bytes")).String(),
		Headline:   "Charging corridor opens", Body: "The corridor spans four provinces.", Locale: "en",
		NormalizedBy: "svc_content_normalizer",
	}
}

// ADR-0004 clause 6: the inbox claim commits with the article, so a
// redelivered message is answered with the article it produced and writes
// nothing. The effect is applied once.
func TestARedeliveredMessageIsClaimedOnceAndAppliedOnce(t *testing.T) {
	f := newFixture(t)
	first, err := f.svc.NormalizeRawItem(f.ctx, f.pair.A.Context, normalizeCommand("evt_"+idSeed))
	if err != nil {
		t.Fatalf("first delivery: %v", err)
	}
	again, err := f.svc.NormalizeRawItem(f.ctx, f.pair.A.Context, normalizeCommand("evt_"+idSeed))
	if err != nil {
		t.Fatalf("redelivery: %v", err)
	}
	if again != first {
		t.Fatalf("the redelivery answered %+v, the first delivery %+v", again, first)
	}
	if len(f.repo.claims) != 1 {
		t.Fatalf("%d claims were recorded for one message", len(f.repo.claims))
	}
	var events int
	for _, recorded := range f.repo.events {
		events += len(recorded)
	}
	if events != 1 {
		t.Fatalf("one message produced %d events", events)
	}
	ops := []string{}
	for _, c := range f.repo.calls {
		ops = append(ops, c.op)
	}
	if len(ops) != 3 || ops[0] != "create-with-claim" || ops[1] != "create-with-claim" || ops[2] != "load" {
		t.Fatalf("calls = %v; the claim and the article must be one write, and a redelivery writes nothing", ops)
	}
}

// The same item under a different message is not a new effect either: the
// article's identity is derived from the raw item (ADR-0026 decision 3).
func TestTheSameItemUnderAnotherMessageIsNotASecondArticle(t *testing.T) {
	f := newFixture(t)
	first, err := f.svc.NormalizeRawItem(f.ctx, f.pair.A.Context, normalizeCommand("evt_one"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.svc.NormalizeRawItem(f.ctx, f.pair.A.Context, normalizeCommand("evt_two"))
	if err != nil {
		t.Fatalf("the same item under another message: %v", err)
	}
	if second.ArticleId != first.ArticleId || len(f.repo.stored) != 1 {
		t.Fatalf("two messages for one item produced %d articles", len(f.repo.stored))
	}
	// Its claim was not written: the claim records an effect, and there was
	// none.
	if len(f.repo.claims) != 1 {
		t.Fatalf("%d claims; a refused effect must not leave one", len(f.repo.claims))
	}
}

func TestANormalizationNamesTheMessageThatDeliveredIt(t *testing.T) {
	f := newFixture(t)
	if _, err := f.svc.NormalizeRawItem(f.ctx, f.pair.A.Context, normalizeCommand("")); !errors.Is(err, application.ErrInvalidCommand) {
		t.Fatalf("a normalization naming no message = %v, want ErrInvalidCommand", err)
	}
	if len(f.repo.calls) != 0 {
		t.Fatalf("a refused command reached the repository: %+v", f.repo.calls)
	}
	if _, err := application.NewInboxClaim("dedup-projector", "evt_1"); !errors.Is(err, application.ErrInvalidCommand) {
		t.Fatalf("a consumer Content does not have = %v, want ErrInvalidCommand", err)
	}
	claim, err := application.NewInboxClaim(application.ConsumerRawItemNormalizer, "evt_1")
	if err != nil || claim.IsZero() || claim.MessageId() != "evt_1" || claim.Consumer() != application.ConsumerRawItemNormalizer {
		t.Fatalf("NewInboxClaim = %+v, %v", claim, err)
	}
	if !(application.InboxClaim{}).IsZero() {
		t.Fatal("the zero claim names something")
	}
}

// Identical message ids in Tenant A and Tenant B are two claims, because the
// claim is written under the admitted scope; the platform scope has no inbox
// here and is refused before anything is claimed.
func TestTenantIsolationIdenticalMessageIdsAreIndependentClaims(t *testing.T) {
	f := newFixture(t)
	for _, who := range []tenanttest.Fixture{f.pair.A, f.pair.B} {
		if _, err := f.svc.NormalizeRawItem(f.ctx, who.Context, normalizeCommand("evt_"+idSeed)); err != nil {
			t.Fatalf("%s: %v", who.Name, err)
		}
	}
	if len(f.repo.claims) != 2 || len(f.repo.stored) != 2 {
		t.Fatalf("two tenants delivering one message id left %d claims and %d articles", len(f.repo.claims), len(f.repo.stored))
	}
	before := len(f.repo.calls)
	if _, err := f.svc.NormalizeRawItem(f.ctx, f.pair.Platform.Context, normalizeCommand("evt_"+idSeed)); !errors.Is(err, application.ErrNotAdmitted) {
		t.Fatalf("platform normalization = %v, want ErrNotAdmitted", err)
	}
	if len(f.repo.calls) != before {
		t.Fatal("the platform scope reached the repository")
	}
}

// Every write carries the fences the command was admitted under, so the facts
// the outbox renders at commit name the commit's epochs, not a relay's.
func TestEveryWriteCarriesTheAdmittedFences(t *testing.T) {
	f := newFixture(t)
	res := f.draft(f.pair.A, sharedIdRaw)
	if _, err := f.svc.SubmitForReview(f.ctx, f.pair.A.Context, application.SubmitForReviewCommand{
		ArticleId: res.ArticleId, ExpectedVersion: res.Version}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.NormalizeRawItem(f.ctx, f.pair.B.Context, normalizeCommand("evt_1")); err != nil {
		t.Fatal(err)
	}
	want := []sk.Epochs{f.pair.A.Context.Epochs(), f.pair.A.Context.Epochs(), f.pair.B.Context.Epochs()}
	if len(f.repo.fences) != len(want) {
		t.Fatalf("fences = %+v", f.repo.fences)
	}
	for i := range want {
		if f.repo.fences[i] != want[i] {
			t.Errorf("write %d carried fences %+v, want %+v", i, f.repo.fences[i], want[i])
		}
	}
	if want[0] == (sk.Epochs{}) {
		t.Fatal("the fixture's admitted context carries no epochs; the test proves nothing")
	}
}
