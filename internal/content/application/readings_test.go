package application_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The reading use cases (ADR-0034), over doubles of the three reading ports.
// Tenant A and tenant B hold the same article id throughout, so a test that
// passes does so because the scope separated them.

const (
	readingHeadline = "Hızlı şarj ağı genişliyor"
	readingBody     = "Otoyol koridorlarındaki istasyon sayısı yıl sonuna kadar ikiye katlanıyor."
	wavBytes        = "RIFF\x24\x00\x00\x00WAVEfmt fake pcm"
)

// --- doubles ------------------------------------------------------------------------

func cloneReading(r *domain.ArticleReading) *domain.ArticleReading {
	var rendering *domain.Rendering
	if rr, ok := r.Rendering(); ok {
		rendering = &rr
	}
	var decision *domain.ReadingDecision
	if d, ok := r.Decision(); ok {
		decision = &d
	}
	out, err := domain.RestoreArticleReading(r.Scope(), r.Id(), r.ArticleId(), r.SourceRevision(), r.SourceContentHash(), r.Locale(),
		r.Script(), r.Settings(), r.ScriptBy(), rendering, decision, r.State(), r.Version(), r.CreatedAt(), r.UpdatedAt())
	if err != nil {
		panic(err)
	}
	return out
}

type stubReadings struct {
	stored map[string]*domain.ArticleReading
	order  []string
	calls  []call
}

func newStubReadings() *stubReadings {
	return &stubReadings{stored: map[string]*domain.ArticleReading{}}
}

// readingKey is scope-leading, as the adapter's key is.
func readingKey(scope sk.DataScope, article domain.ArticleId, id domain.ReadingId) string {
	return scope.String() + "|ARTICLE#" + article.String() + "|READING#" + id.String()
}

func (r *stubReadings) Load(_ context.Context, scope sk.DataScope, article domain.ArticleId, id domain.ReadingId) (*domain.ArticleReading, error) {
	r.calls = append(r.calls, call{"load-reading", scope})
	stored, ok := r.stored[readingKey(scope, article, id)]
	if !ok {
		return nil, application.ErrReadingNotFound
	}
	return cloneReading(stored), nil
}

func (r *stubReadings) Create(_ context.Context, scope sk.DataScope, _ sk.Epochs, reading *domain.ArticleReading) error {
	r.calls = append(r.calls, call{"create-reading", scope})
	k := readingKey(scope, reading.ArticleId(), reading.Id())
	if _, exists := r.stored[k]; exists {
		return application.ErrAlreadyExists
	}
	r.stored[k] = cloneReading(reading)
	r.order = append(r.order, k)
	return nil
}

func (r *stubReadings) Save(_ context.Context, scope sk.DataScope, _ sk.Epochs, reading *domain.ArticleReading, expected domain.Version) error {
	r.calls = append(r.calls, call{"save-reading", scope})
	k := readingKey(scope, reading.ArticleId(), reading.Id())
	stored, exists := r.stored[k]
	if !exists {
		return application.ErrReadingNotFound
	}
	if stored.Version() != expected {
		return application.ErrVersionConflict
	}
	r.stored[k] = cloneReading(reading)
	return nil
}

func (r *stubReadings) ListByArticle(_ context.Context, scope sk.DataScope, article domain.ArticleId) ([]*domain.ArticleReading, error) {
	r.calls = append(r.calls, call{"list-readings", scope})
	prefix := scope.String() + "|ARTICLE#" + article.String() + "|"
	var out []*domain.ArticleReading
	for _, k := range r.order {
		if strings.HasPrefix(k, prefix) {
			out = append(out, cloneReading(r.stored[k]))
		}
	}
	return out, nil
}

type stubAudio struct {
	objects map[string]application.AudioObject
	scopes  []sk.DataScope
	tamper  bool
}

func (a *stubAudio) key(scope sk.DataScope, reading domain.ReadingId, hash sk.ContentHash) string {
	return scope.String() + "|" + reading.String() + "|" + hash.String()
}

func (a *stubAudio) Put(_ context.Context, scope sk.DataScope, reading domain.ReadingId, hash sk.ContentHash, mediaType string, audio []byte) error {
	a.scopes = append(a.scopes, scope)
	a.objects[a.key(scope, reading, hash)] = application.AudioObject{MediaType: mediaType, Bytes: append([]byte(nil), audio...)}
	return nil
}

func (a *stubAudio) Open(_ context.Context, scope sk.DataScope, reading domain.ReadingId, hash sk.ContentHash) (application.AudioObject, error) {
	a.scopes = append(a.scopes, scope)
	object, ok := a.objects[a.key(scope, reading, hash)]
	if !ok {
		return application.AudioObject{}, application.ErrNoRendering
	}
	if a.tamper {
		object.Bytes = []byte("other bytes")
	}
	return object, nil
}

type stubSpeech struct {
	result application.SynthesisResult
	err    error
	asked  []application.SynthesisRequest
	scopes []sk.DataScope
}

func (s *stubSpeech) Synthesize(_ context.Context, scope sk.DataScope, req application.SynthesisRequest) (application.SynthesisResult, error) {
	s.asked = append(s.asked, req)
	s.scopes = append(s.scopes, scope)
	if s.err != nil {
		return application.SynthesisResult{}, s.err
	}
	return s.result, nil
}

// --- harness ------------------------------------------------------------------------

type readingFixture struct {
	*fixture
	readings *stubReadings
	audio    *stubAudio
	speech   *stubSpeech
}

func newReadingFixture(t *testing.T, withSpeech bool) *readingFixture {
	t.Helper()
	return newReadingFixtureWith(t, withSpeech, sk.NewCountingIdGenerator(idSeed))
}

// newReadingFixtureWith takes the id generator. The counting generator repeats
// after ten identifiers (its eleventh shares the second's suffix), so a test
// that mints more readings than that uses random ones.
func newReadingFixtureWith(t *testing.T, withSpeech bool, ids sk.IdGenerator) *readingFixture {
	t.Helper()
	p := tenanttest.Paired(t)
	repo, media := newStubRepo(), &stubMedia{validated: true}
	clock := sk.NewFixedClock(p.Now)
	readings, audio := newStubReadings(), &stubAudio{objects: map[string]application.AudioObject{}}
	stub := &stubSpeech{result: application.SynthesisResult{Audio: []byte(wavBytes), MediaType: "audio/wav", SampleRateHz: 48000, DurationMs: 2400, Model: "ema-lightning"}}
	var speech application.SpeechSynthesizer
	if withSpeech {
		speech = stub
	}
	svc, err := application.NewService(repo, media, clock, ids, application.WithReadings(readings, audio, speech))
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return &readingFixture{
		fixture:  &fixture{t: t, svc: svc, repo: repo, media: media, clock: clock, pair: p, ctx: context.Background()},
		readings: readings, audio: audio, speech: stub,
	}
}

// approved drafts, submits and approves the shared article for one tenant.
func (f *readingFixture) approved(who tenanttest.Fixture) application.ArticleResult {
	f.t.Helper()
	drafted, err := f.svc.Draft(f.ctx, who.Context, application.DraftCommand{ArticleId: sharedIdRaw, Headline: readingHeadline, Body: readingBody, Locale: "tr"})
	if err != nil {
		f.t.Fatalf("Draft for %s: %v", who.Name, err)
	}
	submitted, err := f.svc.SubmitForReview(f.ctx, who.Context, application.SubmitForReviewCommand{ArticleId: sharedIdRaw, ExpectedVersion: drafted.Version})
	if err != nil {
		f.t.Fatalf("SubmitForReview for %s: %v", who.Name, err)
	}
	approved, err := f.svc.Approve(f.ctx, who.Context, application.ApproveCommand{
		ArticleId: sharedIdRaw, ExpectedVersion: submitted.Version, Revision: 1, ContentHash: submitted.ContentHash, CoverAsset: coverRaw,
	})
	if err != nil {
		f.t.Fatalf("Approve for %s: %v", who.Name, err)
	}
	return approved
}

func (f *readingFixture) create(who tenanttest.Fixture) application.ReadingView {
	f.t.Helper()
	view, err := f.svc.CreateReading(f.ctx, who.Context, application.CreateReadingCommand{ArticleId: sharedIdRaw})
	if err != nil {
		f.t.Fatalf("CreateReading for %s: %v", who.Name, err)
	}
	return view
}

func (f *readingFixture) synthesize(who tenanttest.Fixture, reading application.ReadingView) application.ReadingView {
	f.t.Helper()
	view, err := f.svc.RequestSynthesis(f.ctx, who.Context, application.RequestSynthesisCommand{
		ArticleId: sharedIdRaw, ReadingId: reading.ReadingId, ExpectedVersion: reading.Version,
	})
	if err != nil {
		f.t.Fatalf("RequestSynthesis for %s: %v", who.Name, err)
	}
	return view
}

// --- behaviour ----------------------------------------------------------------------

func TestAReadingStartsFromTheApprovedRevisionWithTheDefaultScript(t *testing.T) {
	f := newReadingFixture(t, true)
	approved := f.approved(f.pair.A)
	view := f.create(f.pair.A)

	if view.State != "SCRIPT" || view.Version != 1 || view.ArticleId != sharedIdRaw {
		t.Fatalf("new reading = %s v%d of %s", view.State, view.Version, view.ArticleId)
	}
	if !strings.HasPrefix(view.ReadingId, "ard_") {
		t.Fatalf("reading id %q is not in the ard_ grammar", view.ReadingId)
	}
	if view.SourceRevision != 1 || view.SourceContentHash != approved.ContentHash || view.Locale != "tr" {
		t.Fatal("the reading is not bound to the approved revision, its hash and its locale")
	}
	if view.Script != readingHeadline+"\n\n"+readingBody || view.ScriptHash != sk.ContentHashOf([]byte(view.Script)).String() {
		t.Fatalf("default script = %q (%s)", view.Script, view.ScriptHash)
	}
	if view.ScriptBy != f.pair.A.Principal.Subject || view.Voice != application.DefaultVoice || view.SpeedPerMille != domain.DefaultSpeedPerMille {
		t.Fatalf("script by %q, voice %q, speed %d", view.ScriptBy, view.Voice, view.SpeedPerMille)
	}
	if view.Stale || view.Rendering != nil || view.Decision != nil {
		t.Fatal("a new reading is stale, or holds a rendering or a decision")
	}
	listed, err := f.svc.ListReadings(f.ctx, f.pair.A.Context, "", sharedIdRaw)
	if err != nil || len(listed) != 1 || listed[0].ReadingId != view.ReadingId {
		t.Fatalf("ListReadings = %v, %v", listed, err)
	}
	got, err := f.svc.GetReading(f.ctx, f.pair.A.Context, tenanttest.TenantARaw, sharedIdRaw, view.ReadingId)
	if err != nil || got.ScriptHash != view.ScriptHash {
		t.Fatalf("GetReading = %v, %v", got, err)
	}
}

func TestAReadingIsRefusedForAnArticleNobodyApproved(t *testing.T) {
	f := newReadingFixture(t, true)
	f.draft(f.pair.A, sharedIdRaw)
	if _, err := f.svc.CreateReading(f.ctx, f.pair.A.Context, application.CreateReadingCommand{ArticleId: sharedIdRaw}); !errors.Is(err, domain.ErrReadingRequiresApproval) {
		t.Fatalf("a reading of a draft: %v", err)
	}
	if len(f.readings.stored) != 0 {
		t.Fatal("a refused reading was stored")
	}
}

func TestSynthesisRecordsTheModelsProposalAndKeepsTheBytesUnderTheScope(t *testing.T) {
	f := newReadingFixture(t, true)
	f.approved(f.pair.A)
	created := f.create(f.pair.A)
	edited, err := f.svc.EditReadingScript(f.ctx, f.pair.A.Context, application.EditReadingScriptCommand{
		ArticleId: sharedIdRaw, ReadingId: created.ReadingId, ExpectedVersion: created.Version,
		Script: "Otoyollarda hızlı şarj ikiye katlanıyor.", Voice: application.DefaultVoice, SpeedPerMille: 1100,
	})
	if err != nil {
		t.Fatalf("EditReadingScript: %v", err)
	}
	proposed := f.synthesize(f.pair.A, edited)

	if proposed.State != "PROPOSED" || proposed.Rendering == nil {
		t.Fatalf("after synthesis the reading is %s with rendering %v", proposed.State, proposed.Rendering)
	}
	r := proposed.Rendering
	if r.AudioHash != sk.ContentHashOf([]byte(wavBytes)).String() || r.ByteCount != uint64(len(wavBytes)) || r.MediaType != "audio/wav" ||
		r.SampleRateHz != 48000 || r.DurationMs != 2400 || r.Model != "ema-lightning" {
		t.Fatalf("rendering = %+v", *r)
	}
	// What left the process: the script, its locale and the settings. The
	// request type has no field a tenant or a subject could travel in.
	asked := f.speech.asked[0]
	if asked.Script != "Otoyollarda hızlı şarj ikiye katlanıyor." || asked.Locale != "tr" || asked.Voice != application.DefaultVoice || asked.SpeedPerMille != 1100 {
		t.Fatalf("synthesis request = %+v", asked)
	}
	if !f.speech.scopes[0].Equal(f.pair.A.Scope) || len(f.audio.scopes) != 1 || !f.audio.scopes[0].Equal(f.pair.A.Scope) {
		t.Fatal("the synthesizer or the audio store was not addressed under the admitted scope")
	}
	audio, err := f.svc.OpenReadingAudio(f.ctx, f.pair.A.Context, "", sharedIdRaw, proposed.ReadingId)
	if err != nil || string(audio.Bytes) != wavBytes || audio.MediaType != "audio/wav" {
		t.Fatalf("OpenReadingAudio = %q %q, %v", audio.MediaType, audio.Bytes, err)
	}
}

func TestASynthesisThatFailsLeavesTheReadingAsItWas(t *testing.T) {
	cases := map[string]struct {
		speech func(*stubSpeech)
		want   error
	}{
		"the model is down":         {func(s *stubSpeech) { s.err = errors.New("connection refused") }, application.ErrSpeechUnavailable},
		"a voice it does not have":  {func(s *stubSpeech) { s.err = application.ErrUnsupportedVoice }, application.ErrUnsupportedVoice},
		"no bytes":                  {func(s *stubSpeech) { s.result.Audio = nil }, application.ErrSpeechUnavailable},
		"a media type off the list": {func(s *stubSpeech) { s.result.MediaType = "text/html" }, application.ErrSpeechUnavailable},
		"no model name":             {func(s *stubSpeech) { s.result.Model = "" }, application.ErrSpeechUnavailable},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newReadingFixture(t, true)
			f.approved(f.pair.A)
			created := f.create(f.pair.A)
			c.speech(f.speech)
			_, err := f.svc.RequestSynthesis(f.ctx, f.pair.A.Context, application.RequestSynthesisCommand{
				ArticleId: sharedIdRaw, ReadingId: created.ReadingId, ExpectedVersion: created.Version,
			})
			if !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
			after, err := f.svc.GetReading(f.ctx, f.pair.A.Context, "", sharedIdRaw, created.ReadingId)
			if err != nil || after.State != "SCRIPT" || after.Version != created.Version || after.Rendering != nil {
				t.Fatalf("after a failed synthesis the reading is %s v%d with %v (%v)", after.State, after.Version, after.Rendering, err)
			}
			if len(f.audio.objects) != 0 {
				t.Fatal("bytes were stored for a failed synthesis")
			}
		})
	}
}

func TestWithNoSynthesizerSynthesisIsUnavailableAndNothingElseChanges(t *testing.T) {
	f := newReadingFixture(t, false)
	f.approved(f.pair.A)
	created := f.create(f.pair.A)
	if _, err := f.svc.RequestSynthesis(f.ctx, f.pair.A.Context, application.RequestSynthesisCommand{
		ArticleId: sharedIdRaw, ReadingId: created.ReadingId, ExpectedVersion: created.Version,
	}); !errors.Is(err, application.ErrSpeechUnavailable) {
		t.Fatalf("synthesis with no synthesizer: %v", err)
	}
	if _, err := f.svc.EditReadingScript(f.ctx, f.pair.A.Context, application.EditReadingScriptCommand{
		ArticleId: sharedIdRaw, ReadingId: created.ReadingId, ExpectedVersion: created.Version, Script: "Kısa metin.",
	}); err != nil {
		t.Fatalf("the script could not be edited without a synthesizer: %v", err)
	}
}

func TestOnlyANamedPersonAcceptsOrRejectsAReading(t *testing.T) {
	f := newReadingFixture(t, true)
	f.approved(f.pair.A)
	proposed := f.synthesize(f.pair.A, f.create(f.pair.A))
	system, err := sk.NewSystemTenantContext(sk.ServiceReconciler, f.pair.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AcceptReading(f.ctx, system, application.AcceptReadingCommand{
		ArticleId: sharedIdRaw, ReadingId: proposed.ReadingId, ExpectedVersion: proposed.Version, AudioHash: proposed.Rendering.AudioHash,
	}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Fatalf("a service principal accepted a reading: %v", err)
	}
	if _, err := f.svc.RejectReading(f.ctx, system, application.RejectReadingCommand{
		ArticleId: sharedIdRaw, ReadingId: proposed.ReadingId, ExpectedVersion: proposed.Version, Reason: "machine says no",
	}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Fatalf("a service principal rejected a reading: %v", err)
	}
	if _, err := f.svc.CreateReading(f.ctx, system, application.CreateReadingCommand{ArticleId: sharedIdRaw}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Fatalf("a service principal opened a reading: %v", err)
	}
	// A reader may look and may not decide.
	reader := f.pair.A.WithGrants(t, application.GrantRead)
	if _, err := f.svc.GetReading(f.ctx, reader, "", sharedIdRaw, proposed.ReadingId); err != nil {
		t.Fatalf("a reader could not read the reading: %v", err)
	}
	if _, err := f.svc.AcceptReading(f.ctx, reader, application.AcceptReadingCommand{
		ArticleId: sharedIdRaw, ReadingId: proposed.ReadingId, ExpectedVersion: proposed.Version, AudioHash: proposed.Rendering.AudioHash,
	}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Fatalf("a reader accepted a reading: %v", err)
	}
	// The person accepts the bytes they heard, and only those.
	if _, err := f.svc.AcceptReading(f.ctx, f.pair.A.Context, application.AcceptReadingCommand{
		ArticleId: sharedIdRaw, ReadingId: proposed.ReadingId, ExpectedVersion: proposed.Version, AudioHash: sk.ContentHashOf([]byte("x")).String(),
	}); !errors.Is(err, domain.ErrRenderingNotCurrent) {
		t.Fatalf("accepting other bytes: %v", err)
	}
	if _, err := f.svc.AcceptReading(f.ctx, f.pair.A.Context, application.AcceptReadingCommand{
		ArticleId: sharedIdRaw, ReadingId: proposed.ReadingId, ExpectedVersion: proposed.Version, AudioHash: "not a hash",
	}); !errors.Is(err, application.ErrInvalidCommand) {
		t.Fatalf("accepting a malformed hash: %v", err)
	}
	accepted, err := f.svc.AcceptReading(f.ctx, f.pair.A.Context, application.AcceptReadingCommand{
		ArticleId: sharedIdRaw, ReadingId: proposed.ReadingId, ExpectedVersion: proposed.Version, AudioHash: proposed.Rendering.AudioHash,
	})
	if err != nil {
		t.Fatalf("AcceptReading: %v", err)
	}
	if accepted.State != "ACCEPTED" || accepted.Decision == nil || accepted.Decision.Actor != f.pair.A.Principal.Subject {
		t.Fatalf("accepted = %s by %v", accepted.State, accepted.Decision)
	}
}

func TestARejectionIsRecordedAndAnEditStartsOver(t *testing.T) {
	f := newReadingFixture(t, true)
	f.approved(f.pair.A)
	proposed := f.synthesize(f.pair.A, f.create(f.pair.A))
	rejected, err := f.svc.RejectReading(f.ctx, f.pair.A.Context, application.RejectReadingCommand{
		ArticleId: sharedIdRaw, ReadingId: proposed.ReadingId, ExpectedVersion: proposed.Version, Reason: "vurgu yanlış",
	})
	if err != nil {
		t.Fatalf("RejectReading: %v", err)
	}
	if rejected.State != "REJECTED" || rejected.Decision == nil || rejected.Decision.Reason != "vurgu yanlış" || rejected.Rendering == nil {
		t.Fatalf("rejected = %+v", rejected)
	}
	if _, err := f.svc.RequestSynthesis(f.ctx, f.pair.A.Context, application.RequestSynthesisCommand{
		ArticleId: sharedIdRaw, ReadingId: rejected.ReadingId, ExpectedVersion: rejected.Version,
	}); !errors.Is(err, domain.ErrReadingIllegalTransition) {
		t.Fatalf("synthesizing a rejected reading: %v", err)
	}
	if len(f.speech.asked) != 1 {
		t.Fatal("the model was called for a reading that could not take a proposal")
	}
	edited, err := f.svc.EditReadingScript(f.ctx, f.pair.A.Context, application.EditReadingScriptCommand{
		ArticleId: sharedIdRaw, ReadingId: rejected.ReadingId, ExpectedVersion: rejected.Version, Script: "Vurgusu düzeltilmiş metin.",
	})
	if err != nil || edited.State != "SCRIPT" || edited.Rendering != nil || edited.Decision != nil {
		t.Fatalf("after the edit = %+v, %v", edited, err)
	}
	// A stale page names the version it read.
	if _, err := f.svc.EditReadingScript(f.ctx, f.pair.A.Context, application.EditReadingScriptCommand{
		ArticleId: sharedIdRaw, ReadingId: rejected.ReadingId, ExpectedVersion: rejected.Version, Script: "Yine.",
	}); !errors.Is(err, application.ErrVersionConflict) {
		t.Fatalf("a stale edit: %v", err)
	}
}

func TestAReadingIsStaleOnceTheArticleMovesOn(t *testing.T) {
	f := newReadingFixture(t, true)
	approved := f.approved(f.pair.A)
	reading := f.create(f.pair.A)
	withdrawn, err := f.svc.WithdrawApproval(f.ctx, f.pair.A.Context, application.WithdrawApprovalCommand{ArticleId: sharedIdRaw, ExpectedVersion: approved.Version})
	if err != nil {
		t.Fatalf("WithdrawApproval: %v", err)
	}
	if _, err := f.svc.Revise(f.ctx, f.pair.A.Context, application.ReviseCommand{
		ArticleId: sharedIdRaw, ExpectedVersion: withdrawn.Version, Headline: readingHeadline, Body: readingBody + " Güncellendi.", Locale: "tr",
	}); err != nil {
		t.Fatalf("Revise: %v", err)
	}
	got, err := f.svc.GetReading(f.ctx, f.pair.A.Context, "", sharedIdRaw, reading.ReadingId)
	if err != nil || !got.Stale || got.SourceRevision != 1 {
		t.Fatalf("after a new revision the reading = stale %v, source revision %d (%v)", got.Stale, got.SourceRevision, err)
	}
	// A draft is not read aloud, so the stale reading is not replaced here.
	if _, err := f.svc.CreateReading(f.ctx, f.pair.A.Context, application.CreateReadingCommand{ArticleId: sharedIdRaw}); !errors.Is(err, domain.ErrReadingRequiresApproval) {
		t.Fatalf("a reading of the new draft revision: %v", err)
	}
}

func TestAnArticleHoldsABoundedNumberOfReadings(t *testing.T) {
	f := newReadingFixtureWith(t, true, sk.RandomIdGenerator{})
	f.approved(f.pair.A)
	for range domain.MaxReadingsPerArticle {
		f.create(f.pair.A)
	}
	if _, err := f.svc.CreateReading(f.ctx, f.pair.A.Context, application.CreateReadingCommand{ArticleId: sharedIdRaw}); !errors.Is(err, application.ErrReadingLimit) {
		t.Fatalf("reading %d: %v", domain.MaxReadingsPerArticle+1, err)
	}
}

func TestTheAudioIsCheckedAgainstItsHashWhenItIsRead(t *testing.T) {
	f := newReadingFixture(t, true)
	f.approved(f.pair.A)
	created := f.create(f.pair.A)
	if _, err := f.svc.OpenReadingAudio(f.ctx, f.pair.A.Context, "", sharedIdRaw, created.ReadingId); !errors.Is(err, application.ErrNoRendering) {
		t.Fatalf("audio of a reading with no rendering: %v", err)
	}
	proposed := f.synthesize(f.pair.A, created)
	f.audio.tamper = true
	if _, err := f.svc.OpenReadingAudio(f.ctx, f.pair.A.Context, "", sharedIdRaw, proposed.ReadingId); !errors.Is(err, application.ErrAudioUnavailable) {
		t.Fatalf("tampered audio: %v", err)
	}
}

func TestReadingsThatAreNotWiredAreMisconfigured(t *testing.T) {
	f := newFixture(t)
	if _, err := f.svc.CreateReading(f.ctx, f.pair.A.Context, application.CreateReadingCommand{ArticleId: sharedIdRaw}); !errors.Is(err, application.ErrMisconfigured) {
		t.Fatalf("a reading with no reading ports: %v", err)
	}
	if _, err := application.NewService(newStubRepo(), &stubMedia{}, sk.NewFixedClock(f.pair.Now), sk.NewCountingIdGenerator(idSeed),
		application.WithReadings(nil, &stubAudio{}, nil)); !errors.Is(err, application.ErrMisconfigured) {
		t.Fatalf("readings without a repository: %v", err)
	}
	if _, err := application.NewService(newStubRepo(), &stubMedia{}, sk.NewFixedClock(f.pair.Now), sk.NewCountingIdGenerator(idSeed), nil); !errors.Is(err, application.ErrMisconfigured) {
		t.Fatalf("a nil option: %v", err)
	}
}

// --- the release gate ---------------------------------------------------------------

func TestTenantIsolationAReadingIsTenantOwnedEndToEnd(t *testing.T) {
	f := newReadingFixture(t, true)
	f.approved(f.pair.A)
	f.approved(f.pair.B)
	proposed := f.synthesize(f.pair.A, f.create(f.pair.A))

	// B holds the same article id, approved; A's reading is not B's.
	if _, err := f.svc.GetReading(f.ctx, f.pair.B.Context, "", sharedIdRaw, proposed.ReadingId); !errors.Is(err, application.ErrReadingNotFound) {
		t.Fatalf("tenant B read tenant A's reading: %v", err)
	}
	if _, err := f.svc.AcceptReading(f.ctx, f.pair.B.Context, application.AcceptReadingCommand{
		ArticleId: sharedIdRaw, ReadingId: proposed.ReadingId, ExpectedVersion: proposed.Version, AudioHash: proposed.Rendering.AudioHash,
	}); !errors.Is(err, application.ErrReadingNotFound) {
		t.Fatalf("tenant B accepted tenant A's reading: %v", err)
	}
	if _, err := f.svc.OpenReadingAudio(f.ctx, f.pair.B.Context, "", sharedIdRaw, proposed.ReadingId); !errors.Is(err, application.ErrReadingNotFound) {
		t.Fatalf("tenant B opened tenant A's audio: %v", err)
	}
	listed, err := f.svc.ListReadings(f.ctx, f.pair.B.Context, "", sharedIdRaw)
	if err != nil || len(listed) != 0 {
		t.Fatalf("tenant B lists %d readings of its own article (%v)", len(listed), err)
	}
	// Asserting A's tenant while admitted to B is refused, not redirected.
	if _, err := f.svc.GetReading(f.ctx, f.pair.B.Context, tenanttest.TenantARaw, sharedIdRaw, proposed.ReadingId); !errors.Is(err, application.ErrNotAdmitted) {
		t.Fatalf("tenant B asserting tenant A: %v", err)
	}
	for _, scope := range append(append([]sk.DataScope{}, f.speech.scopes...), f.audio.scopes...) {
		if !scope.Equal(f.pair.A.Scope) {
			t.Fatalf("a reading port was addressed under %v while only tenant A synthesized", scope)
		}
	}
}

func TestTenantIsolationThePlatformScopeHoldsNoReadings(t *testing.T) {
	f := newReadingFixture(t, true)
	f.approved(f.pair.A)
	created := f.create(f.pair.A)
	if _, err := f.svc.CreateReading(f.ctx, f.pair.Platform.Context, application.CreateReadingCommand{ArticleId: sharedIdRaw}); !errors.Is(err, application.ErrNotAdmitted) {
		t.Fatalf("a platform context opened a reading: %v", err)
	}
	if _, err := f.svc.ListReadings(f.ctx, f.pair.Platform.Context, "", sharedIdRaw); !errors.Is(err, application.ErrNotAdmitted) {
		t.Fatalf("a platform context listed readings: %v", err)
	}
	if _, err := f.svc.GetReading(f.ctx, f.pair.Platform.Context, "", sharedIdRaw, created.ReadingId); !errors.Is(err, application.ErrNotAdmitted) {
		t.Fatalf("a platform context read a reading: %v", err)
	}
}
