package domain_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The reading's invariants (ADR-0034): it binds to an approved revision and
// never re-points, its rendering is a proposal only a person answers, a
// rendering of other text is refused, and every bound is a refusal.

// must unwraps a constructor's result in a fixture. A fixture that cannot be
// built is a broken test, so it panics rather than carrying a *testing.T
// through every value.
func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

const (
	readingHeadline = "Türkiye'de hızlı şarj ağı 2026'da iki katına çıkıyor"
	readingBody     = "Enerji Bakanlığı, otoyol koridorlarındaki DC hızlı şarj istasyonu sayısının yıl sonuna kadar iki katına çıkarılacağını açıkladı."
)

func readingActor(t *testing.T) domain.ActorId {
	return must(domain.ParseActorId("editor-17"))
}

// draftArticleFor is a Turkish draft in the scope.
func draftArticleFor(t *testing.T, scope sk.DataScope, now time.Time) *domain.Article {
	t.Helper()
	actor := readingActor(t)
	article, _, err := domain.DraftArticle(scope,
		must(domain.ParseArticleId("art_2m9q4x7k3b8vn5htgpr61z")),
		must(domain.ParseHeadline(readingHeadline)),
		must(domain.ParseBody(readingBody)),
		must(domain.ParseLocale("tr")),
		must(domain.HumanProvenance(actor)), now)
	if err != nil {
		t.Fatalf("DraftArticle: %v", err)
	}
	return article
}

// approvedArticleFor walks the draft to APPROVED through the aggregate.
func approvedArticleFor(t *testing.T, scope sk.DataScope, now time.Time) *domain.Article {
	t.Helper()
	article := draftArticleFor(t, scope, now)
	actor := readingActor(t)
	if _, err := article.SubmitForReview(actor, article.Version(), now); err != nil {
		t.Fatalf("SubmitForReview: %v", err)
	}
	rev := article.CurrentRevision()
	cover := must(domain.ParseMediaCorrelationId("mca_2m9q4x7k3b8vn5htgpr61z"))
	if _, err := article.Approve(actor, rev.Number(), rev.ContentHash(), cover, article.Version(), now); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	return article
}

func newReading(t *testing.T, article *domain.Article, now time.Time) *domain.ArticleReading {
	t.Helper()
	script := must(domain.DefaultScript(article.CurrentRevision()))
	settings := must(domain.NewSynthesisSettings("default", 0))
	return must(domain.NewArticleReading(article.Scope(), must(domain.ParseReadingId("ard_2m9q4x7k3b8vn5htgpr61z")), article, script, settings, readingActor(t), now))
}

func renderingOf(t *testing.T, reading *domain.ArticleReading, bytes string, now time.Time) domain.Rendering {
	t.Helper()
	return must(domain.NewRendering(sk.ContentHashOf([]byte(bytes)), "audio/wav", uint64(len(bytes)), 48000, 1234, "ema-lightning",
		reading.Script(), reading.Settings(), now))
}

func TestAReadingBindsToTheApprovedRevisionAndDefaultsItsScript(t *testing.T) {
	p := tenanttest.Paired(t)
	article := approvedArticleFor(t, p.A.Scope, p.Now)
	reading := newReading(t, article, p.Now)

	rev := article.CurrentRevision()
	if reading.State() != domain.ReadingScript || reading.Version() != 1 {
		t.Fatalf("new reading is %s v%d, want SCRIPT v1", reading.State(), reading.Version())
	}
	if reading.SourceRevision() != rev.Number() || reading.SourceContentHash() != rev.ContentHash() || reading.Locale() != rev.Locale() {
		t.Fatal("the reading is not bound to the approved revision, its hash and its locale")
	}
	if want := readingHeadline + "\n\n" + readingBody; reading.Script().Text() != want {
		t.Fatalf("default script = %q, want the headline, a blank line and the body", reading.Script().Text())
	}
	if reading.Settings().Voice() != "default" || reading.Settings().SpeedPerMille() != domain.DefaultSpeedPerMille {
		t.Fatal("default settings are not the default voice at the default pace")
	}
	if reading.IsStaleFor(rev.Number(), rev.ContentHash()) {
		t.Fatal("a reading of the current revision reports stale")
	}
	other := must(domain.ParseRevisionNumber(2))
	if !reading.IsStaleFor(other, rev.ContentHash()) || !reading.IsStaleFor(rev.Number(), domain.ContentHash{}) {
		t.Fatal("a reading of another revision or hash does not report stale")
	}
	if _, ok := reading.Rendering(); ok {
		t.Fatal("a new reading holds a rendering")
	}
}

func TestAReadingRefusesAnArticleNobodyApproved(t *testing.T) {
	p := tenanttest.Paired(t)
	script := must(domain.ParseScript("Okunacak metin."))
	settings := must(domain.NewSynthesisSettings("default", 0))
	id := must(domain.ParseReadingId("ard_2m9q4x7k3b8vn5htgpr61z"))

	draft := draftArticleFor(t, p.A.Scope, p.Now)
	if _, err := domain.NewArticleReading(p.A.Scope, id, draft, script, settings, readingActor(t), p.Now); !errors.Is(err, domain.ErrReadingRequiresApproval) {
		t.Fatalf("a DRAFT was read: %v", err)
	}
	if _, err := draft.SubmitForReview(readingActor(t), draft.Version(), p.Now); err != nil {
		t.Fatal(err)
	}
	if _, err := domain.NewArticleReading(p.A.Scope, id, draft, script, settings, readingActor(t), p.Now); !errors.Is(err, domain.ErrReadingRequiresApproval) {
		t.Fatalf("an article UNDER_REVIEW was read: %v", err)
	}
	// Another tenant's approved article is refused by scope, not by state.
	approved := approvedArticleFor(t, p.B.Scope, p.Now)
	if _, err := domain.NewArticleReading(p.A.Scope, id, approved, script, settings, readingActor(t), p.Now); !errors.Is(err, domain.ErrInvalidScope) {
		t.Fatalf("a reading in A of B's article: %v, want invalid scope", err)
	}
	if _, err := domain.NewArticleReading(p.Platform.Scope, id, approved, script, settings, readingActor(t), p.Now); err == nil {
		t.Fatal("a reading in the platform scope was created")
	}
}

func TestAReadingsRenderingIsAProposalOnlyAPersonAnswers(t *testing.T) {
	p := tenanttest.Paired(t)
	article := approvedArticleFor(t, p.A.Scope, p.Now)
	reading := newReading(t, article, p.Now)
	actor := readingActor(t)
	later := p.Now.Add(time.Minute)

	// Nothing but a proposal leaves SCRIPT.
	if err := reading.Accept(actor, sk.ContentHashOf([]byte("x")), reading.Version(), later); !errors.Is(err, domain.ErrReadingIllegalTransition) {
		t.Fatalf("accept from SCRIPT: %v", err)
	}
	rendering := renderingOf(t, reading, "RIFF....WAVE", later)
	if err := reading.Propose(rendering, 99, later); !errors.Is(err, domain.ErrVersionConflict) {
		t.Fatalf("propose with a stale version: %v", err)
	}
	if err := reading.Propose(rendering, reading.Version(), later); err != nil {
		t.Fatalf("Propose: %v", err)
	}
	if reading.State() != domain.ReadingProposed || reading.Version() != 2 {
		t.Fatalf("after the proposal the reading is %s v%d", reading.State(), reading.Version())
	}
	held, ok := reading.Rendering()
	if !ok || held.AudioHash() != rendering.AudioHash() || held.Model() != "ema-lightning" || held.MediaType() != "audio/wav" {
		t.Fatal("the proposal was not held as made")
	}

	// A proposal is answered before its script changes, and a second
	// proposal does not replace the first.
	script := must(domain.ParseScript("Başka bir metin."))
	if err := reading.EditScript(script, reading.Settings(), actor, reading.Version(), later); !errors.Is(err, domain.ErrReadingIllegalTransition) {
		t.Fatalf("edit while PROPOSED: %v", err)
	}
	if err := reading.Propose(rendering, reading.Version(), later); !errors.Is(err, domain.ErrReadingIllegalTransition) {
		t.Fatalf("second proposal: %v", err)
	}

	// Acceptance names the audio the person heard.
	if err := reading.Accept(actor, sk.ContentHashOf([]byte("other bytes")), reading.Version(), later); !errors.Is(err, domain.ErrRenderingNotCurrent) {
		t.Fatalf("accepting other bytes: %v", err)
	}
	if err := reading.Accept(domain.ActorId{}, rendering.AudioHash(), reading.Version(), later); !errors.Is(err, domain.ErrInvalidActor) {
		t.Fatalf("accepting as nobody: %v", err)
	}
	if err := reading.Accept(actor, rendering.AudioHash(), reading.Version(), later); err != nil {
		t.Fatalf("Accept: %v", err)
	}
	decision, ok := reading.Decision()
	if reading.State() != domain.ReadingAccepted || !ok || decision.Actor() != actor || !decision.DecidedAt().Equal(later.UTC()) {
		t.Fatal("the acceptance is not recorded under the person who made it")
	}
	if !reading.State().IsTerminal() {
		t.Fatal("ACCEPTED is not terminal")
	}
	if err := reading.EditScript(script, reading.Settings(), actor, reading.Version(), later); !errors.Is(err, domain.ErrReadingIllegalTransition) {
		t.Fatalf("editing an accepted reading: %v", err)
	}
	if err := reading.Reject(actor, "too fast", reading.Version(), later); !errors.Is(err, domain.ErrReadingIllegalTransition) {
		t.Fatalf("rejecting an accepted reading: %v", err)
	}
}

func TestARejectedReadingReturnsToScriptWhenItsScriptChanges(t *testing.T) {
	p := tenanttest.Paired(t)
	article := approvedArticleFor(t, p.A.Scope, p.Now)
	reading := newReading(t, article, p.Now)
	actor := readingActor(t)
	later := p.Now.Add(time.Minute)

	first := renderingOf(t, reading, "first bytes", later)
	if err := reading.Propose(first, reading.Version(), later); err != nil {
		t.Fatal(err)
	}
	if err := reading.Reject(actor, "", reading.Version(), later); !errors.Is(err, domain.ErrInvalidReadingDecision) {
		t.Fatalf("a rejection without a reason: %v", err)
	}
	if err := reading.Reject(actor, strings.Repeat("x", domain.MaxReadingReasonBytes+1), reading.Version(), later); !errors.Is(err, domain.ErrInvalidReadingDecision) {
		t.Fatalf("a rejection with an oversized reason: %v", err)
	}
	if err := reading.Reject(actor, "the stress falls wrong", reading.Version(), later); err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if reading.State() != domain.ReadingRejected {
		t.Fatalf("after rejection the reading is %s", reading.State())
	}
	if _, ok := reading.Rendering(); !ok {
		t.Fatal("the rejected rendering is not kept as the record of what was refused")
	}
	// A second proposal of the same script is not a new reading of it.
	if err := reading.Propose(first, reading.Version(), later); !errors.Is(err, domain.ErrReadingIllegalTransition) {
		t.Fatalf("proposing to a rejected reading: %v", err)
	}
	// Editing the script returns to SCRIPT and drops the rendering and the
	// decision, because they answered text that no longer exists.
	script := must(domain.ParseScript("Vurgusu düzeltilmiş metin."))
	settings := must(domain.NewSynthesisSettings("default", 900))
	if err := reading.EditScript(script, settings, actor, reading.Version(), later); err != nil {
		t.Fatalf("EditScript: %v", err)
	}
	if reading.State() != domain.ReadingScript || reading.Script() != script || reading.Settings().SpeedPerMille() != 900 {
		t.Fatal("the edit did not return the reading to SCRIPT with the new script and settings")
	}
	if _, ok := reading.Rendering(); ok {
		t.Fatal("the old rendering survived the edit")
	}
	if _, ok := reading.Decision(); ok {
		t.Fatal("the old decision survived the edit")
	}
	// A rendering of the old script is refused; one of the new script is not.
	if err := reading.Propose(first, reading.Version(), later); !errors.Is(err, domain.ErrRenderingNotCurrent) {
		t.Fatalf("a rendering of the old script: %v", err)
	}
	second := renderingOf(t, reading, "second bytes", later)
	if err := reading.Propose(second, reading.Version(), later); err != nil {
		t.Fatalf("Propose of the new script: %v", err)
	}
}

func TestTheReadingTableIsTheSpecification(t *testing.T) {
	allowed := map[domain.ReadingState][]domain.ReadingState{
		domain.ReadingScript:   {domain.ReadingProposed},
		domain.ReadingProposed: {domain.ReadingAccepted, domain.ReadingRejected},
		domain.ReadingRejected: {domain.ReadingScript},
		domain.ReadingAccepted: {},
	}
	for _, from := range domain.ReadingStates() {
		got := domain.ReadingTransitionsFrom(from)
		if len(got) != len(allowed[from]) {
			t.Errorf("%s: transitions %v, want %v", from, got, allowed[from])
		}
		for _, to := range domain.ReadingStates() {
			err := domain.CheckReadingTransition(from, to)
			want := false
			for _, ok := range allowed[from] {
				want = want || ok == to
			}
			if (err == nil) != want {
				t.Errorf("%s → %s: err=%v, want allowed=%v", from, to, err, want)
			}
			if err != nil && !errors.Is(err, domain.ErrReadingIllegalTransition) {
				t.Errorf("%s → %s refused with %v, want the reading's own code", from, to, err)
			}
		}
	}
	if err := domain.CheckReadingTransition("NOT_A_STATE", domain.ReadingScript); !errors.Is(err, domain.ErrUnknownState) {
		t.Errorf("an unknown state: %v", err)
	}
	if domain.ReadingProposed.IsTerminal() || domain.ReadingRejected.IsTerminal() || !domain.ReadingAccepted.IsTerminal() {
		t.Error("only ACCEPTED is terminal")
	}
}

func TestEveryReadingBoundIsARefusal(t *testing.T) {
	if _, err := domain.ParseScript("   "); !errors.Is(err, domain.ErrInvalidScript) {
		t.Errorf("an empty script: %v", err)
	}
	if _, err := domain.ParseScript(strings.Repeat("a", domain.MaxScriptBytes+1)); !errors.Is(err, domain.ErrInvalidScript) {
		t.Errorf("an oversized script: %v", err)
	}
	if _, err := domain.ParseScript("ok\xff"); !errors.Is(err, domain.ErrInvalidScript) {
		t.Errorf("invalid UTF-8: %v", err)
	}
	if _, err := domain.ParseReadingId("art_2m9q4x7k3b8vn5htgpr61z"); !errors.Is(err, domain.ErrInvalidReadingId) {
		t.Errorf("an article id as a reading id: %v", err)
	}
	for _, bad := range []struct {
		voice string
		speed uint32
	}{{"", 0}, {"a voice", 0}, {strings.Repeat("v", domain.MaxVoiceBytes+1), 0}, {"default", domain.MinSpeedPerMille - 1}, {"default", domain.MaxSpeedPerMille + 1}} {
		if _, err := domain.NewSynthesisSettings(bad.voice, bad.speed); !errors.Is(err, domain.ErrInvalidSynthesisSettings) {
			t.Errorf("settings %q/%d: %v", bad.voice, bad.speed, err)
		}
	}
	settings := must(domain.NewSynthesisSettings("default", 0))
	other := must(domain.NewSynthesisSettings("default", 1500))
	if settings.Hash() == other.Hash() {
		t.Error("two different settings hash alike")
	}
	script := must(domain.ParseScript("metin"))
	hash := sk.ContentHashOf([]byte("bytes"))
	now := time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC)
	for name, attempt := range map[string]func() error{
		"no hash": func() error {
			_, err := domain.NewRendering(sk.ContentHash{}, "audio/wav", 5, 0, 0, "m", script, settings, now)
			return err
		},
		"mp3": func() error {
			_, err := domain.NewRendering(hash, "audio/mpeg", 5, 0, 0, "m", script, settings, now)
			return err
		},
		"empty": func() error {
			_, err := domain.NewRendering(hash, "audio/wav", 0, 0, 0, "m", script, settings, now)
			return err
		},
		"oversized": func() error {
			_, err := domain.NewRendering(hash, "audio/wav", domain.MaxAudioBytes+1, 0, 0, "m", script, settings, now)
			return err
		},
		"no model": func() error {
			_, err := domain.NewRendering(hash, "audio/wav", 5, 0, 0, " ", script, settings, now)
			return err
		},
		"unbound script": func() error {
			_, err := domain.NewRendering(hash, "audio/wav", 5, 0, 0, "m", domain.Script{}, settings, now)
			return err
		},
	} {
		if err := attempt(); !errors.Is(err, domain.ErrInvalidRendering) {
			t.Errorf("rendering %s: %v", name, err)
		}
	}
	if typ, err := domain.ParseAudioMediaType("Audio/WAV; charset=binary"); err != nil || typ != "audio/wav" {
		t.Errorf("media type normalisation: %q %v", typ, err)
	}
}

func TestRestoreArticleReadingValidatesWhatItIsGiven(t *testing.T) {
	p := tenanttest.Paired(t)
	article := approvedArticleFor(t, p.A.Scope, p.Now)
	reading := newReading(t, article, p.Now)
	rendering := renderingOf(t, reading, "bytes", p.Now)
	if err := reading.Propose(rendering, reading.Version(), p.Now); err != nil {
		t.Fatal(err)
	}
	restore := func(state domain.ReadingState, r *domain.Rendering, d *domain.ReadingDecision) error {
		_, err := domain.RestoreArticleReading(reading.Scope(), reading.Id(), reading.ArticleId(), reading.SourceRevision(), reading.SourceContentHash(), reading.Locale(),
			reading.Script(), reading.Settings(), reading.ScriptBy(), r, d, state, reading.Version(), reading.CreatedAt(), reading.UpdatedAt())
		return err
	}
	if err := restore(domain.ReadingProposed, nil, nil); !errors.Is(err, domain.ErrInvalidRendering) {
		t.Errorf("PROPOSED without a rendering: %v", err)
	}
	if err := restore(domain.ReadingAccepted, &rendering, nil); !errors.Is(err, domain.ErrInvalidReadingDecision) {
		t.Errorf("ACCEPTED without a decision: %v", err)
	}
	if err := restore("NOT_A_STATE", &rendering, nil); !errors.Is(err, domain.ErrUnknownState) {
		t.Errorf("an unknown state: %v", err)
	}
	decision := must(domain.NewReadingDecision(readingActor(t), p.Now, "ok"))
	if err := restore(domain.ReadingAccepted, &rendering, &decision); err != nil {
		t.Errorf("a consistent restore: %v", err)
	}
	if _, err := domain.NewReadingDecision(domain.ActorId{}, p.Now, ""); !errors.Is(err, domain.ErrInvalidReadingDecision) {
		t.Errorf("a decision by nobody: %v", err)
	}
}
