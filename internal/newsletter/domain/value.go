package domain

import (
	"strings"
	"time"
	"unicode/utf8"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Bounds. A newsletter is a document a person reads, not a data dump, and every
// bound here is what keeps one version reviewable by the person approving it.
const (
	// MaxItemsPerVersion bounds one issue. An approver has to be able to read
	// what they are approving.
	MaxItemsPerVersion = 50
	// MaxTitleLength bounds the document title.
	MaxTitleLength = 200
	// MaxVersionsPerDocument bounds the history one document accumulates.
	MaxVersionsPerDocument = 200
)

// NewsletterId identifies a document.
type NewsletterId struct{ value string }

// ParseNewsletterId validates a document identifier.
func ParseNewsletterId(raw string) (NewsletterId, error) {
	if err := sk.ValidateOpaqueId("nws", raw); err != nil {
		return NewsletterId{}, newError(CodeInvalidId, "a newsletter id is an nws_ identifier in the opaque grammar")
	}
	return NewsletterId{value: raw}, nil
}

func (n NewsletterId) String() string { return n.value }
func (n NewsletterId) IsZero() bool   { return n.value == "" }

// Title is the document's human name.
type Title struct{ value string }

// ParseTitle validates a title.
func ParseTitle(raw string) (Title, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Title{}, newError(CodeInvalidTitle, "a newsletter has a title")
	}
	if utf8.RuneCountInString(trimmed) > MaxTitleLength {
		return Title{}, newError(CodeInvalidTitle, "a newsletter title is at most %d characters", MaxTitleLength)
	}
	if strings.ContainsAny(trimmed, "\n\r\x00") {
		return Title{}, newError(CodeInvalidTitle, "a newsletter title is a single line")
	}
	return Title{value: trimmed}, nil
}

func (t Title) String() string { return t.value }
func (t Title) IsZero() bool   { return t.value == "" }

// ItemRef names one article and the exact revision that was included.
//
// The revision is what makes an approval mean something: an article that was
// revised after the issue was approved is not the article that was approved.
type ItemRef struct {
	articleId string
	revision  uint64
}

// NewItemRef validates an item reference.
func NewItemRef(articleId string, revision uint64) (ItemRef, error) {
	if err := sk.ValidateOpaqueId("art", articleId); err != nil {
		return ItemRef{}, newError(CodeInvalidItem, "a newsletter item names an article by its opaque id")
	}
	if revision == 0 {
		return ItemRef{}, newError(CodeInvalidItem,
			"a newsletter item names the exact article revision it included, so an approval cannot outlive the text it approved")
	}
	return ItemRef{articleId: articleId, revision: revision}, nil
}

func (i ItemRef) ArticleId() string { return i.articleId }
func (i ItemRef) Revision() uint64  { return i.revision }
func (i ItemRef) IsZero() bool      { return i.articleId == "" }

// Equal compares two references. A different revision is a different item.
func (i ItemRef) Equal(other ItemRef) bool {
	return i.articleId != "" && i.articleId == other.articleId && i.revision == other.revision
}

// Authorship records who or what produced a version.
//
// A model may write a version; the distinction is kept on the version itself so
// an approver can see what they are approving before they approve it, rather
// than discovering afterwards that a machine wrote it.
type Authorship struct {
	actor   string
	model   string
	byModel bool
}

// ByPerson records a version a named person wrote.
func ByPerson(actor string) (Authorship, error) {
	if actor == "" {
		return Authorship{}, newError(CodeInvalidActor, "a version names the person who wrote it")
	}
	return Authorship{actor: actor}, nil
}

// ByModel records a version a model produced, naming both the model and the
// person who asked for it. A model never acts unasked.
func ByModel(model, requestedBy string) (Authorship, error) {
	if model == "" {
		return Authorship{}, newError(CodeInvalidActor, "a model-written version names the model")
	}
	if requestedBy == "" {
		return Authorship{}, newError(CodeInvalidActor,
			"a model-written version names the person who asked for it; a model never acts unasked")
	}
	return Authorship{actor: requestedBy, model: model, byModel: true}, nil
}

// RehydrateAuthorship rebuilds stored authorship.
func RehydrateAuthorship(actor, model string, byModel bool) (Authorship, error) {
	if byModel {
		return ByModel(model, actor)
	}
	return ByPerson(actor)
}

func (a Authorship) Actor() string { return a.actor }
func (a Authorship) Model() string { return a.model }
func (a Authorship) ByModel() bool { return a.byModel }
func (a Authorship) IsZero() bool  { return a.actor == "" }

// Version is one immutable draft of a document.
//
// It holds the hash of the rendered content rather than the content, because
// what an approval binds is exact bytes, and because the body belongs in object
// storage rather than in a row that is read on every list.
type Version struct {
	number      uint64
	contentHash sk.ContentHash
	items       []ItemRef
	authorship  Authorship
	derivedFrom uint64
	createdAt   time.Time
}

// NewVersion builds one version. It is never mutated afterwards; a change is
// another version.
func NewVersion(number uint64, hash sk.ContentHash, items []ItemRef, by Authorship, derivedFrom uint64, at time.Time) (Version, error) {
	if number == 0 {
		return Version{}, newError(CodeInvalidVersion, "a version is numbered from one")
	}
	if hash.IsZero() {
		return Version{}, newError(CodeInvalidVersion,
			"a version records the hash of exactly the content it holds; without it an approval binds nothing")
	}
	if by.IsZero() {
		return Version{}, newError(CodeInvalidActor, "a version names who produced it")
	}
	if len(items) == 0 {
		return Version{}, newError(CodeEmptyVersion, "a newsletter version holds at least one article")
	}
	if len(items) > MaxItemsPerVersion {
		return Version{}, newError(CodeEmptyVersion,
			"a newsletter version holds at most %d articles, because an approver has to be able to read it", MaxItemsPerVersion)
	}
	if derivedFrom >= number {
		return Version{}, newError(CodeInvalidVersion, "a version can only be derived from an earlier one")
	}
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		if item.IsZero() {
			return Version{}, newError(CodeInvalidItem, "a newsletter version holds no unset item")
		}
		if _, twice := seen[item.articleId]; twice {
			return Version{}, newError(CodeDuplicateItem, "an article appears twice in one newsletter version")
		}
		seen[item.articleId] = struct{}{}
	}
	return Version{
		number: number, contentHash: hash, items: append([]ItemRef{}, items...),
		authorship: by, derivedFrom: derivedFrom, createdAt: at.UTC(),
	}, nil
}

func (v Version) Number() uint64              { return v.number }
func (v Version) ContentHash() sk.ContentHash { return v.contentHash }
func (v Version) Authorship() Authorship      { return v.authorship }
func (v Version) DerivedFrom() uint64         { return v.derivedFrom }
func (v Version) CreatedAt() time.Time        { return v.createdAt }
func (v Version) ItemCount() int              { return len(v.items) }
func (v Version) IsZero() bool                { return v.number == 0 }

// Items returns a copy, so a caller cannot add an article to a version that was
// already approved.
func (v Version) Items() []ItemRef { return append([]ItemRef{}, v.items...) }

// HoldsExactly reports whether this version holds these items at these exact
// revisions, in any order. It is what an approval checks against.
func (v Version) HoldsExactly(items []ItemRef) bool {
	if len(items) != len(v.items) {
		return false
	}
	mine := make(map[string]uint64, len(v.items))
	for _, item := range v.items {
		mine[item.articleId] = item.revision
	}
	for _, item := range items {
		revision, ok := mine[item.articleId]
		if !ok || revision != item.revision {
			return false
		}
	}
	return true
}
