package domain

import "strings"

// SourceLanguage is the language a source publishes in, as the tenant (for a
// private source) or the platform (for a definition) declares it: a BCP 47
// tag such as "tr" or "en-GB" (ADR-0035).
//
// It is a fact about the source, stated when the source is registered, and
// not a fact about any one item. A feed entry rarely names its language, and
// a normalizer that guessed one, or took a process-wide default, would give
// every tenant's sources the same language whatever they publish in. The run
// snapshots it when it is accepted, the way it snapshots the batch limit, and
// every receipt the run issues carries it on EVT-ACQ-001.
//
// The zero value means "not declared". A source registered before the
// language existed has none, and its collected items reach Content without
// one; Content then uses the language an entry states itself, or refuses.
type SourceLanguage struct{ value string }

// MaxSourceLanguageBytes bounds a tag. BCP 47 allows long private-use tags;
// a source's language does not need one.
const MaxSourceLanguageBytes = 35

// ParseSourceLanguage validates a BCP 47 tag of the shape language[-subtag]*:
// a primary subtag of 2 or 3 letters, then subtags of 1 to 8 letters or
// digits. It canonicalises case the way BCP 47 recommends — the primary
// subtag lower-case, a two-letter region upper-case, a four-letter script
// title-case — so "TR-tr" and "tr-TR" are one language. Empty is refused: an
// absent language is the zero value, never a parsed one.
func ParseSourceLanguage(raw string) (SourceLanguage, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > MaxSourceLanguageBytes {
		return SourceLanguage{}, newError(CodeInvalidLanguage, "a source language is a BCP 47 tag of at most %d bytes", MaxSourceLanguageBytes)
	}
	parts := strings.Split(strings.ReplaceAll(raw, "_", "-"), "-")
	for i, part := range parts {
		if !asciiAlnum(part) {
			return SourceLanguage{}, newError(CodeInvalidLanguage, "a language subtag holds letters and digits only")
		}
		switch {
		case i == 0:
			if len(part) < 2 || len(part) > 3 || !asciiLetters(part) {
				return SourceLanguage{}, newError(CodeInvalidLanguage, "a language tag starts with a 2- or 3-letter language subtag")
			}
			parts[i] = strings.ToLower(part)
		case len(part) < 1 || len(part) > 8:
			return SourceLanguage{}, newError(CodeInvalidLanguage, "a language subtag is 1 to 8 characters")
		case len(part) == 2 && asciiLetters(part):
			parts[i] = strings.ToUpper(part)
		case len(part) == 4 && asciiLetters(part):
			parts[i] = strings.ToUpper(part[:1]) + strings.ToLower(part[1:])
		default:
			parts[i] = strings.ToLower(part)
		}
	}
	return SourceLanguage{value: strings.Join(parts, "-")}, nil
}

func (l SourceLanguage) String() string { return l.value }
func (l SourceLanguage) IsZero() bool   { return l.value == "" }

func asciiAlnum(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

func asciiLetters(s string) bool {
	for i := range len(s) {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return false
		}
	}
	return true
}

// SourceOption sets what a source may declare beyond its required facts. It
// is an option rather than a parameter because the language arrived after the
// constructors existed, and a source registered without one is still valid.
type SourceOption func(*sourceOptions)

type sourceOptions struct {
	language SourceLanguage
}

// WithLanguage declares the language a source publishes in. A zero language
// is the same as not passing the option.
func WithLanguage(language SourceLanguage) SourceOption {
	return func(o *sourceOptions) { o.language = language }
}

func applySourceOptions(opts []SourceOption) sourceOptions {
	var o sourceOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	return o
}
