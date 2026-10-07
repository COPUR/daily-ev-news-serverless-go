package domain

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// ArticleReading is a spoken rendering of one exact article revision
// (ADR-0034). It is to the article what a Variant is: bound at creation to the
// article, the revision, that revision's content hash and its locale, and
// never re-pointed. When the article moves on the reading is stale, which an
// editor can see; a new revision gets a new reading.
//
// What a person controls is the script — the text that is read, defaulting to
// the revision's headline and body and edited freely without touching the
// article — and the synthesis settings. What the model produces is a
// rendering, and a rendering is a proposal: the reading moves to PROPOSED when
// one arrives and only a named person moves it on, to ACCEPTED or REJECTED.
// The rendering is bound to the exact script and settings it was made from,
// so nobody can accept audio of text they did not read, and an acceptance
// names the audio hash the person heard. A machine may render; a person
// decides (P-23).
//
// The reading has no outbox events of its own: no consumer is named for a
// reading yet, and an integration fact is allocated only when one is
// (ADR-0034 decision 12).

// Bounds fixed by ADR-0034 decision 11 before any measurement (P-04). Each is
// a refusal, never a truncation, and each is recorded in the NFR register
// (NFR-CAP-010); changing one is a register change.
const (
	// MaxScriptBytes bounds the text one reading may read: about ten minutes
	// spoken.
	MaxScriptBytes = 12_000
	// MaxAudioBytes bounds one rendering. Ten minutes of 48 kHz 16-bit mono
	// WAV is about 58 MiB.
	MaxAudioBytes = 96 << 20
	// MaxReadingsPerArticle bounds the readings one article holds, so a
	// listing is bounded without a cursor.
	MaxReadingsPerArticle = 20
	// Speed is in per mille of the model's natural pace.
	MinSpeedPerMille     uint32 = 500
	MaxSpeedPerMille     uint32 = 2_000
	DefaultSpeedPerMille uint32 = 1_000
	// MaxVoiceBytes bounds a voice name; the closed list is the adapter's.
	MaxVoiceBytes = 64
	// MaxReadingReasonBytes bounds the reason a rejection records.
	MaxReadingReasonBytes = 1_000
)

// ReadingState is where a reading is in its lifecycle.
type ReadingState string

const (
	// ReadingScript: a person's script, no rendering awaiting a decision.
	ReadingScript ReadingState = "SCRIPT"
	// ReadingProposed: the model's rendering awaits a person's decision.
	ReadingProposed ReadingState = "PROPOSED"
	// ReadingAccepted: a named person accepted the rendering. Terminal.
	ReadingAccepted ReadingState = "ACCEPTED"
	// ReadingRejected: a named person rejected it; editing the script returns
	// the reading to SCRIPT.
	ReadingRejected ReadingState = "REJECTED"
)

func (s ReadingState) String() string { return string(s) }

// IsTerminal reports whether no transition leaves the state.
func (s ReadingState) IsTerminal() bool {
	return len(readingTransitions[s]) == 0 && s == ReadingAccepted
}

// readingTransitions is the table. A pair absent from it is refused, and a
// page derives the verbs it offers from it rather than from an opinion.
var readingTransitions = map[ReadingState][]ReadingState{
	ReadingScript:   {ReadingProposed},
	ReadingProposed: {ReadingAccepted, ReadingRejected},
	ReadingRejected: {ReadingScript},
	ReadingAccepted: {},
}

// ReadingStates lists every state, in lifecycle order.
func ReadingStates() []ReadingState {
	return []ReadingState{ReadingScript, ReadingProposed, ReadingAccepted, ReadingRejected}
}

// ReadingTransitionsFrom returns the states reachable from one state.
func ReadingTransitionsFrom(from ReadingState) []ReadingState {
	return append([]ReadingState(nil), readingTransitions[from]...)
}

// CheckReadingTransition reports whether the table allows from → to.
func CheckReadingTransition(from, to ReadingState) error {
	allowed, known := readingTransitions[from]
	if !known {
		return newError(CodeUnknownState, "%q is not a reading state", string(from))
	}
	for _, s := range allowed {
		if s == to {
			return nil
		}
	}
	return newError(CodeReadingIllegalTransition, "a reading in %s does not move to %s", from, to)
}

// ReadingId identifies a reading: ard_ and 22 lower-case Crockford characters
// (ADR-0022 decision 5).
type ReadingId struct{ value string }

// ParseReadingId validates a reading identifier.
func ParseReadingId(raw string) (ReadingId, error) {
	v, err := parsePrefixedId(raw, "ard_", CodeInvalidReadingId, "reading id")
	return ReadingId{value: v}, err
}

func (i ReadingId) String() string { return i.value }
func (i ReadingId) IsZero() bool   { return i.value == "" }

// Script is the text a reading reads, with the hash a rendering is bound to.
type Script struct {
	text string
	hash sk.ContentHash
}

// ParseScript validates a script: text to read, bounded, valid UTF-8.
func ParseScript(raw string) (Script, error) {
	if strings.TrimSpace(raw) == "" {
		return Script{}, newError(CodeInvalidScript, "a script has text to read")
	}
	if len(raw) > MaxScriptBytes {
		return Script{}, newError(CodeInvalidScript, "script is %d bytes, maximum %d", len(raw), MaxScriptBytes)
	}
	if !utf8.ValidString(raw) {
		return Script{}, newError(CodeInvalidScript, "script is not valid UTF-8")
	}
	return Script{text: raw, hash: sk.ContentHashOf([]byte(raw))}, nil
}

// DefaultScript is the revision's headline, a blank line and its body: what a
// reading reads unless a person edits it. A revision whose text exceeds the
// script bound yields a refusal, never a truncated script; the person then
// writes the script to read.
func DefaultScript(rev Revision) (Script, error) {
	return ParseScript(rev.Headline().String() + "\n\n" + rev.Body().String())
}

func (s Script) Text() string            { return s.text }
func (s Script) Hash() sk.ContentHash    { return s.hash }
func (s Script) IsZero() bool            { return s.hash.IsZero() }
func (s Script) Equal(other Script) bool { return s.hash.Equal(other.hash) }

// SynthesisSettings is how a reading is to be rendered: a voice from the
// adapter's closed list, and a speed. The hash binds a rendering to them.
type SynthesisSettings struct {
	voice         string
	speedPerMille uint32
	hash          sk.ContentHash
}

// NewSynthesisSettings validates the shape of the settings. Which voices exist
// is the synthesizer's closed list, checked where the call is made; the domain
// holds the name to a safe shape and the speed to its range. A zero speed is
// the default pace.
func NewSynthesisSettings(voice string, speedPerMille uint32) (SynthesisSettings, error) {
	voice = strings.TrimSpace(voice)
	if voice == "" {
		return SynthesisSettings{}, newError(CodeInvalidSynthesisSettings, "a voice is named")
	}
	if len(voice) > MaxVoiceBytes {
		return SynthesisSettings{}, newError(CodeInvalidSynthesisSettings, "voice name is %d bytes, maximum %d", len(voice), MaxVoiceBytes)
	}
	for i := range len(voice) {
		c := voice[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_', c == '.':
		default:
			return SynthesisSettings{}, newError(CodeInvalidSynthesisSettings, "voice name has a character outside the allowed set at position %d", i)
		}
	}
	if speedPerMille == 0 {
		speedPerMille = DefaultSpeedPerMille
	}
	if speedPerMille < MinSpeedPerMille || speedPerMille > MaxSpeedPerMille {
		return SynthesisSettings{}, newError(CodeInvalidSynthesisSettings, "speed is %d per mille, range %d–%d", speedPerMille, MinSpeedPerMille, MaxSpeedPerMille)
	}
	hash := sk.ContentHashOf([]byte(voice + "\x00" + strconv.FormatUint(uint64(speedPerMille), 10)))
	return SynthesisSettings{voice: voice, speedPerMille: speedPerMille, hash: hash}, nil
}

func (s SynthesisSettings) Voice() string         { return s.voice }
func (s SynthesisSettings) SpeedPerMille() uint32 { return s.speedPerMille }
func (s SynthesisSettings) Hash() sk.ContentHash  { return s.hash }
func (s SynthesisSettings) IsZero() bool          { return s.hash.IsZero() }

// audioMediaTypes is the closed list a rendering may declare (ADR-0034
// decision 6). The server never decodes the bytes; the type is what it will
// serve them as.
var audioMediaTypes = map[string]struct{}{"audio/wav": {}}

// ParseAudioMediaType admits one of the closed list, normalised.
func ParseAudioMediaType(raw string) (string, error) {
	normalised := strings.ToLower(strings.TrimSpace(raw))
	if i := strings.IndexByte(normalised, ';'); i >= 0 {
		normalised = strings.TrimSpace(normalised[:i])
	}
	if _, ok := audioMediaTypes[normalised]; !ok {
		return "", newError(CodeInvalidRendering, "media type is not one a rendering may declare")
	}
	return normalised, nil
}

// AudioMediaTypes lists the closed list, for a page or a contract.
func AudioMediaTypes() []string { return []string{"audio/wav"} }

// Rendering is what the model produced: the hash and size of inert bytes the
// server never decodes, the provider's claims about them, the model that made
// them, and the exact script and settings they were made from.
type Rendering struct {
	audioHash     sk.ContentHash
	mediaType     string
	byteCount     uint64
	sampleRateHz  uint32
	durationMs    uint64
	model         string
	scriptHash    sk.ContentHash
	settingsHash  sk.ContentHash
	synthesizedAt time.Time
}

// NewRendering validates a rendering. Sample rate and duration are the
// provider's claims and may be absent; the hash, the media type, the byte
// count within bound and the model name are required.
func NewRendering(audioHash sk.ContentHash, mediaType string, byteCount uint64, sampleRateHz uint32, durationMs uint64, model string, script Script, settings SynthesisSettings, now time.Time) (Rendering, error) {
	if audioHash.IsZero() {
		return Rendering{}, newError(CodeInvalidRendering, "a rendering is identified by the hash of its bytes")
	}
	typ, err := ParseAudioMediaType(mediaType)
	if err != nil {
		return Rendering{}, err
	}
	if byteCount == 0 || byteCount > MaxAudioBytes {
		return Rendering{}, newError(CodeInvalidRendering, "rendering is %d bytes, range 1–%d", byteCount, MaxAudioBytes)
	}
	model = strings.TrimSpace(model)
	if model == "" || len(model) > MaxModelNameBytes {
		return Rendering{}, newError(CodeInvalidRendering, "a rendering names the model that made it, in at most %d bytes", MaxModelNameBytes)
	}
	if script.IsZero() || settings.IsZero() {
		return Rendering{}, newError(CodeInvalidRendering, "a rendering is bound to the script and settings it was made from")
	}
	return Rendering{
		audioHash: audioHash, mediaType: typ, byteCount: byteCount, sampleRateHz: sampleRateHz, durationMs: durationMs,
		model: model, scriptHash: script.hash, settingsHash: settings.hash, synthesizedAt: now.UTC(),
	}, nil
}

func (r Rendering) AudioHash() sk.ContentHash    { return r.audioHash }
func (r Rendering) MediaType() string            { return r.mediaType }
func (r Rendering) ByteCount() uint64            { return r.byteCount }
func (r Rendering) SampleRateHz() uint32         { return r.sampleRateHz }
func (r Rendering) DurationMs() uint64           { return r.durationMs }
func (r Rendering) Model() string                { return r.model }
func (r Rendering) ScriptHash() sk.ContentHash   { return r.scriptHash }
func (r Rendering) SettingsHash() sk.ContentHash { return r.settingsHash }
func (r Rendering) SynthesizedAt() time.Time     { return r.synthesizedAt }

// ReadingDecision is a named person's answer to a rendering.
type ReadingDecision struct {
	actor     ActorId
	decidedAt time.Time
	reason    string
}

func (d ReadingDecision) Actor() ActorId       { return d.actor }
func (d ReadingDecision) DecidedAt() time.Time { return d.decidedAt }
func (d ReadingDecision) Reason() string       { return d.reason }

// ArticleReading is the aggregate.
type ArticleReading struct {
	scope      sk.DataScope
	id         ReadingId
	article    ArticleId
	sourceRev  RevisionNumber
	sourceHash ContentHash
	locale     Locale
	script     Script
	settings   SynthesisSettings
	scriptBy   ActorId
	rendering  *Rendering
	decision   *ReadingDecision
	state      ReadingState
	version    Version
	createdAt  time.Time
	updatedAt  time.Time
}

// NewArticleReading binds a reading to the article's current revision.
//
// Only an approved or published article can be read: a draft changes, and a
// reading of unreviewed text would put a model artefact nobody approved beside
// text nobody approved (ADR-0034 decision 2). The revision bound is the one the
// approval or publication binds, which is the current one, and the hash is
// cross-checked rather than trusted.
func NewArticleReading(scope sk.DataScope, id ReadingId, article *Article, script Script, settings SynthesisSettings, actor ActorId, now time.Time) (*ArticleReading, error) {
	if err := requireTenantScope(scope); err != nil {
		return nil, err
	}
	if id.IsZero() {
		return nil, newError(CodeInvalidReadingId, "a reading has an identity")
	}
	if article == nil {
		return nil, newError(CodeInvalidArticleId, "a reading names the article it reads")
	}
	if !article.Scope().Equal(scope) {
		return nil, newError(CodeInvalidScope, "a reading belongs to the tenant its article belongs to")
	}
	if article.State() != StateApproved && article.State() != StatePublished {
		return nil, newError(CodeReadingRequiresApproval, "an article is read aloud once a person has approved it; this one is %s", article.State())
	}
	rev := article.CurrentRevision()
	if approval, ok := article.Approval(); ok && (approval.Revision() != rev.Number() || approval.ContentHash() != rev.ContentHash()) {
		return nil, newError(CodeRevisionMismatch, "the approval does not bind the article's current revision")
	}
	if publication, ok := article.Publication(); ok && (publication.Revision() != rev.Number() || publication.ContentHash() != rev.ContentHash()) {
		return nil, newError(CodeRevisionMismatch, "the publication does not bind the article's current revision")
	}
	if script.IsZero() {
		return nil, newError(CodeInvalidScript, "a reading has a script")
	}
	if settings.IsZero() {
		return nil, newError(CodeInvalidSynthesisSettings, "a reading has synthesis settings")
	}
	if actor.IsZero() {
		return nil, newError(CodeInvalidActor, "a reading names the person who wrote its script")
	}
	at := now.UTC()
	return &ArticleReading{
		scope: scope, id: id, article: article.Id(), sourceRev: rev.Number(), sourceHash: rev.ContentHash(), locale: rev.Locale(),
		script: script, settings: settings, scriptBy: actor, state: ReadingScript, version: 1, createdAt: at, updatedAt: at,
	}, nil
}

// RestoreArticleReading rebuilds a reading from stored fields, for an outbound
// adapter mapping its record back. It validates what it can: the scope, the
// identities, the state and the consistency of the rendering with the script
// and settings. It is not a constructor for new readings.
func RestoreArticleReading(scope sk.DataScope, id ReadingId, article ArticleId, sourceRev RevisionNumber, sourceHash ContentHash, locale Locale, script Script, settings SynthesisSettings, scriptBy ActorId, rendering *Rendering, decision *ReadingDecision, state ReadingState, version Version, createdAt, updatedAt time.Time) (*ArticleReading, error) {
	if err := requireTenantScope(scope); err != nil {
		return nil, err
	}
	if id.IsZero() || article.IsZero() || sourceRev.IsZero() || sourceHash.IsZero() || locale.IsZero() || script.IsZero() || settings.IsZero() || scriptBy.IsZero() {
		return nil, newError(CodeInvalidReadingId, "a stored reading is missing one of its identities")
	}
	if _, known := readingTransitions[state]; !known {
		return nil, newError(CodeUnknownState, "%q is not a reading state", string(state))
	}
	if version == 0 {
		return nil, newError(CodeVersionConflict, "a stored reading has a version")
	}
	if (state == ReadingProposed || state == ReadingAccepted) && rendering == nil {
		return nil, newError(CodeInvalidRendering, "a reading in %s holds a rendering", state)
	}
	if (state == ReadingAccepted || state == ReadingRejected) && decision == nil {
		return nil, newError(CodeInvalidReadingDecision, "a reading in %s holds a decision", state)
	}
	var copied *Rendering
	if rendering != nil {
		r := *rendering
		copied = &r
	}
	var decided *ReadingDecision
	if decision != nil {
		d := *decision
		decided = &d
	}
	return &ArticleReading{
		scope: scope, id: id, article: article, sourceRev: sourceRev, sourceHash: sourceHash, locale: locale,
		script: script, settings: settings, scriptBy: scriptBy, rendering: copied, decision: decided,
		state: state, version: version, createdAt: createdAt.UTC(), updatedAt: updatedAt.UTC(),
	}, nil
}

// NewReadingDecision builds a decision for an adapter restoring one.
func NewReadingDecision(actor ActorId, decidedAt time.Time, reason string) (ReadingDecision, error) {
	if actor.IsZero() {
		return ReadingDecision{}, newError(CodeInvalidReadingDecision, "a decision names the person who made it")
	}
	return ReadingDecision{actor: actor, decidedAt: decidedAt.UTC(), reason: reason}, nil
}

func (r *ArticleReading) Scope() sk.DataScope            { return r.scope }
func (r *ArticleReading) Id() ReadingId                  { return r.id }
func (r *ArticleReading) ArticleId() ArticleId           { return r.article }
func (r *ArticleReading) SourceRevision() RevisionNumber { return r.sourceRev }
func (r *ArticleReading) SourceContentHash() ContentHash { return r.sourceHash }
func (r *ArticleReading) Locale() Locale                 { return r.locale }
func (r *ArticleReading) Script() Script                 { return r.script }
func (r *ArticleReading) Settings() SynthesisSettings    { return r.settings }
func (r *ArticleReading) ScriptBy() ActorId              { return r.scriptBy }
func (r *ArticleReading) State() ReadingState            { return r.state }
func (r *ArticleReading) Version() Version               { return r.version }
func (r *ArticleReading) CreatedAt() time.Time           { return r.createdAt }
func (r *ArticleReading) UpdatedAt() time.Time           { return r.updatedAt }

// Rendering returns the model's proposal, when one is held.
func (r *ArticleReading) Rendering() (Rendering, bool) {
	if r.rendering == nil {
		return Rendering{}, false
	}
	return *r.rendering, true
}

// Decision returns the person's answer, when one was made.
func (r *ArticleReading) Decision() (ReadingDecision, bool) {
	if r.decision == nil {
		return ReadingDecision{}, false
	}
	return *r.decision, true
}

// IsStaleFor reports whether the article has moved past what this reading
// reads.
func (r *ArticleReading) IsStaleFor(current RevisionNumber, currentHash ContentHash) bool {
	return r.sourceRev != current || r.sourceHash != currentHash
}

func (r *ArticleReading) guard(expected Version, to ReadingState) error {
	if expected != r.version {
		return newError(CodeVersionConflict, "expected version %d, reading is at version %d", expected.Uint(), r.version.Uint())
	}
	if to != "" {
		return CheckReadingTransition(r.state, to)
	}
	return nil
}

func (r *ArticleReading) commit(to ReadingState, at time.Time) {
	if to != "" {
		r.state = to
	}
	r.version = r.version.Next()
	r.updatedAt = at
}

// EditScript replaces the script and the settings. In SCRIPT the reading stays
// where it is; in REJECTED it returns to SCRIPT and the rendering and decision
// are dropped, because they answered text that no longer exists. A proposal is
// answered before its script changes, and an accepted reading is never edited:
// a later edit is a new reading.
func (r *ArticleReading) EditScript(script Script, settings SynthesisSettings, actor ActorId, expected Version, now time.Time) error {
	if script.IsZero() {
		return newError(CodeInvalidScript, "a reading has a script")
	}
	if settings.IsZero() {
		return newError(CodeInvalidSynthesisSettings, "a reading has synthesis settings")
	}
	if actor.IsZero() {
		return newError(CodeInvalidActor, "a script edit names the person who made it")
	}
	switch r.state {
	case ReadingScript:
		if err := r.guard(expected, ""); err != nil {
			return err
		}
	case ReadingRejected:
		if err := r.guard(expected, ReadingScript); err != nil {
			return err
		}
	default:
		if err := r.guard(expected, ""); err != nil {
			return err
		}
		return newError(CodeReadingIllegalTransition, "a reading in %s does not have its script edited", r.state)
	}
	r.script, r.settings, r.scriptBy = script, settings, actor
	r.rendering, r.decision = nil, nil
	r.commit(ReadingScript, now.UTC())
	return nil
}

// Propose records the model's rendering: SCRIPT → PROPOSED. The rendering must
// be of the reading's current script and settings; one of anything else is
// refused rather than rebound.
func (r *ArticleReading) Propose(rendering Rendering, expected Version, now time.Time) error {
	if err := r.guard(expected, ReadingProposed); err != nil {
		return err
	}
	if !rendering.scriptHash.Equal(r.script.hash) || !rendering.settingsHash.Equal(r.settings.hash) {
		return newError(CodeRenderingNotCurrent, "the rendering was made from another script or other settings than the reading's current ones")
	}
	copied := rendering
	r.rendering = &copied
	r.decision = nil
	r.commit(ReadingProposed, now.UTC())
	return nil
}

// Accept is a named person's acceptance of the rendering they heard, named by
// its audio hash: PROPOSED → ACCEPTED, terminal.
func (r *ArticleReading) Accept(actor ActorId, audioHash sk.ContentHash, expected Version, now time.Time) error {
	if actor.IsZero() {
		return newError(CodeInvalidActor, "an acceptance names the person who made it")
	}
	if err := r.guard(expected, ReadingAccepted); err != nil {
		return err
	}
	if r.rendering == nil || !r.rendering.audioHash.Equal(audioHash) {
		return newError(CodeRenderingNotCurrent, "the acceptance names a rendering that is not this reading's")
	}
	at := now.UTC()
	r.decision = &ReadingDecision{actor: actor, decidedAt: at}
	r.commit(ReadingAccepted, at)
	return nil
}

// Reject is a named person's refusal of the rendering, with the reason:
// PROPOSED → REJECTED. The rendering is kept as the record of what was
// refused until the script is edited.
func (r *ArticleReading) Reject(actor ActorId, reason string, expected Version, now time.Time) error {
	if actor.IsZero() {
		return newError(CodeInvalidActor, "a rejection names the person who made it")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return newError(CodeInvalidReadingDecision, "a rejection records why")
	}
	if len(reason) > MaxReadingReasonBytes {
		return newError(CodeInvalidReadingDecision, "reason is %d bytes, maximum %d", len(reason), MaxReadingReasonBytes)
	}
	if err := r.guard(expected, ReadingRejected); err != nil {
		return err
	}
	at := now.UTC()
	r.decision = &ReadingDecision{actor: actor, decidedAt: at, reason: reason}
	r.commit(ReadingRejected, at)
	return nil
}
