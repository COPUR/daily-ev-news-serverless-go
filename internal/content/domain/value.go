package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"unicode"
)

// Bounds. Sizes are checked before anything is decoded or stored, so an
// oversized payload is refused rather than propagated.
const (
	MaxHeadlineRunes = 200
	MaxBodyBytes     = 200_000
	MaxActorIdBytes  = 200

	// Model provenance is stored beside the body in the revision's own item,
	// and ADR-0003 clause 11.2 keeps the body inline only because every other
	// attribute of that item is bounded in bytes. These three bounds were fixed
	// before the maximum-size fixture that relies on them was written (P-04):
	// with them, a revision item's attributes other than the body stay within
	// a few kilobytes, far inside the 62,144 bytes the 262,144-byte item budget
	// leaves beside a maximum body (NFR-CAP-001). Raising one is a clause 11.2
	// question, not a local edit.
	MaxModelProviderBytes = 64
	MaxModelNameBytes     = 128
	MaxModelModeBytes     = 64

	// MaxProposalBytes bounds one advisory enrichment proposal. The proposal
	// is model output, and it is stored in the outbox row its
	// EnrichmentProposed event commits, beside that row's keys and rendered
	// facts (ADR-0003 clause 11.5, ADR-0026 decision 8). 32,768 bytes was
	// fixed on 2026-09-24 for data key design slice DKP-10, before the
	// maximum-size outbox fixture that relies on it was written (P-04). As a
	// stored attribute a row at the bound stays inside the 262,144-byte item
	// budget even beside the largest, 65,536-byte, integration message a row
	// may carry (NFR-CAP-001); rendered as JSON with every byte escaped
	// sixfold it still fits on its own. Raising it is a clause 7 budget
	// question, not a local edit.
	MaxProposalBytes = 32_768

	idAlphabet = "0123456789abcdefghjkmnpqrstvwxyz"
	idBodyLen  = 22
)

func parsePrefixedId(raw, prefix string, code Code, what string) (string, error) {
	rest, ok := strings.CutPrefix(raw, prefix)
	if !ok {
		return "", newError(code, "%s lacks the %q prefix", what, prefix)
	}
	if len(rest) != idBodyLen {
		return "", newError(code, "%s body is %d characters, want %d", what, len(rest), idBodyLen)
	}
	for i := range len(rest) {
		if !strings.ContainsRune(idAlphabet, rune(rest[i])) {
			return "", newError(code, "%s body has a character outside the alphabet at position %d", what, i)
		}
	}
	return raw, nil
}

// ArticleId is the opaque identity of an article within one scope. Two tenants
// may legitimately hold the same identifier; only the scope separates them.
type ArticleId struct{ value string }

// ParseArticleId validates the identifier grammar. The error never echoes the
// rejected input.
func ParseArticleId(raw string) (ArticleId, error) {
	v, err := parsePrefixedId(raw, "art_", CodeInvalidArticleId, "article id")
	if err != nil {
		return ArticleId{}, err
	}
	return ArticleId{value: v}, nil
}

func (a ArticleId) String() string { return a.value }
func (a ArticleId) IsZero() bool   { return a.value == "" }

// MediaCorrelationId names a validated media asset held by Media and Documents.
// Content binds one as an article's cover; it never stores the bytes or a key.
type MediaCorrelationId struct{ value string }

func ParseMediaCorrelationId(raw string) (MediaCorrelationId, error) {
	v, err := parsePrefixedId(raw, "mca_", CodeInvalidCorrelation, "media correlation id")
	if err != nil {
		return MediaCorrelationId{}, err
	}
	return MediaCorrelationId{value: v}, nil
}

func (m MediaCorrelationId) String() string { return m.value }
func (m MediaCorrelationId) IsZero() bool   { return m.value == "" }

// ActorId is who decided. It is an identifier, never a name or an email.
type ActorId struct{ value string }

func ParseActorId(raw string) (ActorId, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return ActorId{}, newError(CodeInvalidActor, "actor id is empty")
	}
	if len(v) > MaxActorIdBytes {
		return ActorId{}, newError(CodeInvalidActor, "actor id is %d bytes, maximum %d", len(v), MaxActorIdBytes)
	}
	return ActorId{value: v}, nil
}

func (a ActorId) String() string { return a.value }
func (a ActorId) IsZero() bool   { return a.value == "" }

// Headline is a single-line, bounded, control-character-free title.
type Headline struct{ value string }

func ParseHeadline(raw string) (Headline, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return Headline{}, newError(CodeInvalidHeadline, "headline is empty")
	}
	if n := len([]rune(v)); n > MaxHeadlineRunes {
		return Headline{}, newError(CodeInvalidHeadline, "headline is %d runes, maximum %d", n, MaxHeadlineRunes)
	}
	for i, r := range v {
		if unicode.IsControl(r) {
			return Headline{}, newError(CodeInvalidHeadline, "headline has a control character at rune offset %d", i)
		}
	}
	return Headline{value: v}, nil
}

func (h Headline) String() string { return h.value }
func (h Headline) IsZero() bool   { return h.value == "" }

// Body is the article text. It is bounded before it is decoded or stored.
type Body struct{ value string }

func ParseBody(raw string) (Body, error) {
	if len(raw) > MaxBodyBytes {
		return Body{}, newError(CodeInvalidBody, "body is %d bytes, maximum %d", len(raw), MaxBodyBytes)
	}
	if strings.TrimSpace(raw) == "" {
		return Body{}, newError(CodeInvalidBody, "body is empty")
	}
	return Body{value: raw}, nil
}

func (b Body) String() string { return b.value }
func (b Body) IsZero() bool   { return b.value == "" }

// Locale is the rendering language of a revision or a variant. It is an
// allowlist, not a free-text tag: a variant is bound to a locale the newsroom
// actually publishes in.
type Locale struct{ value string }

var supportedLocales = map[string]struct{}{"en": {}, "tr": {}}

func ParseLocale(raw string) (Locale, error) {
	if _, ok := supportedLocales[raw]; !ok {
		return Locale{}, newError(CodeInvalidLocale, "locale is not one of the supported locales")
	}
	return Locale{value: raw}, nil
}

func (l Locale) String() string { return l.value }
func (l Locale) IsZero() bool   { return l.value == "" }

// ContentHash identifies exactly what was approved and published. An approval
// binds one, so content that changes cannot inherit an old decision.
type ContentHash struct{ value string }

// ComputeContentHash hashes the fields with an explicit length prefix per
// field, so no two different field splits can produce the same digest.
func ComputeContentHash(h Headline, b Body, l Locale) ContentHash {
	sum := sha256.New()
	for _, part := range []string{h.value, b.value, l.value} {
		sum.Write([]byte(strconv.Itoa(len(part))))
		sum.Write([]byte{':'})
		sum.Write([]byte(part))
		sum.Write([]byte{'|'})
	}
	return ContentHash{value: hex.EncodeToString(sum.Sum(nil))}
}

func ParseContentHash(raw string) (ContentHash, error) {
	if len(raw) != 64 {
		return ContentHash{}, newError(CodeInvalidContentHash, "content hash is %d characters, want 64", len(raw))
	}
	for i := range len(raw) {
		c := raw[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return ContentHash{}, newError(CodeInvalidContentHash, "content hash is not lower-case hexadecimal at position %d", i)
		}
	}
	return ContentHash{value: raw}, nil
}

func (c ContentHash) String() string { return c.value }
func (c ContentHash) IsZero() bool   { return c.value == "" }

// RevisionNumber is the position of a revision in an article's history. It
// starts at one and only advances; revisions are never renumbered.
type RevisionNumber struct{ n uint64 }

func FirstRevision() RevisionNumber { return RevisionNumber{n: 1} }

// ParseRevisionNumber validates a number read back from storage or a contract.
func ParseRevisionNumber(n uint64) (RevisionNumber, error) {
	if n == 0 {
		return RevisionNumber{}, newError(CodeRevisionMismatch, "revision numbers start at one")
	}
	return RevisionNumber{n: n}, nil
}

func (r RevisionNumber) Next() RevisionNumber { return RevisionNumber{n: r.n + 1} }
func (r RevisionNumber) Uint() uint64         { return r.n }
func (r RevisionNumber) IsZero() bool         { return r.n == 0 }

// Version is the aggregate's optimistic-concurrency version. Every state change
// names the version it expects, so two editors cannot both win.
type Version uint64

func (v Version) Uint() uint64  { return uint64(v) }
func (v Version) Next() Version { return v + 1 }

// ProvenanceKind distinguishes a person's work, a model's output and a
// platform service's translation from one another.
type ProvenanceKind uint8

const (
	provenanceUnset ProvenanceKind = iota
	ProvenanceHuman
	ProvenanceModel
	// ProvenanceService is text a platform service produced without a person
	// writing it and without a model generating it, such as the normalization
	// of a collected item. It names the service, never a person.
	ProvenanceService
)

// Provenance records where content came from.
//
// This is the type that makes "model output is advisory" checkable: an
// enrichment carries model provenance and can only propose, while every state
// transition requires a human actor. A model can populate a draft; it cannot
// approve, publish or archive.
type Provenance struct {
	kind     ProvenanceKind
	actor    ActorId
	provider string
	model    string
	mode     string
}

func HumanProvenance(actor ActorId) (Provenance, error) {
	if actor.IsZero() {
		return Provenance{}, newError(CodeInvalidActor, "human provenance needs an actor")
	}
	return Provenance{kind: ProvenanceHuman, actor: actor}, nil
}

// ServiceProvenance records that a named platform service produced the text.
// It is not a person's authorship, so it can never be read as one (P-23).
func ServiceProvenance(service ActorId) (Provenance, error) {
	if service.IsZero() {
		return Provenance{}, newError(CodeInvalidActor, "service provenance needs the service's identity")
	}
	return Provenance{kind: ProvenanceService, actor: service}, nil
}

// ModelProvenance records that a model produced the text. The provider, model
// and mode are each non-empty and bounded in bytes (MaxModelProviderBytes,
// MaxModelNameBytes, MaxModelModeBytes); the error names the field and the
// bound, never the rejected value.
func ModelProvenance(provider, model, mode string) (Provenance, error) {
	if provider == "" || model == "" || mode == "" {
		return Provenance{}, newError(CodeInvalidActor, "model provenance needs a provider, a model and a mode")
	}
	for _, field := range []struct {
		name  string
		value string
		max   int
	}{
		{"provider", provider, MaxModelProviderBytes},
		{"model", model, MaxModelNameBytes},
		{"mode", mode, MaxModelModeBytes},
	} {
		if len(field.value) > field.max {
			return Provenance{}, newError(CodeInvalidActor, "model provenance %s is %d bytes, maximum %d", field.name, len(field.value), field.max)
		}
	}
	return Provenance{kind: ProvenanceModel, provider: provider, model: model, mode: mode}, nil
}

func (p Provenance) Kind() ProvenanceKind { return p.kind }
func (p Provenance) IsHuman() bool        { return p.kind == ProvenanceHuman }
func (p Provenance) IsModel() bool        { return p.kind == ProvenanceModel }
func (p Provenance) IsService() bool      { return p.kind == ProvenanceService }
func (p Provenance) Actor() ActorId       { return p.actor }
func (p Provenance) Provider() string     { return p.provider }
func (p Provenance) Model() string        { return p.model }
func (p Provenance) Mode() string         { return p.mode }
func (p Provenance) IsZero() bool         { return p.kind == provenanceUnset }
