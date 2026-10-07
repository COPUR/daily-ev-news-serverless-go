package domain

import (
	"strconv"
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
	// MaxItemsBytes bounds the rendered item list of one version (see
	// Version.ItemsBytes) at 64 KiB. ADR-0003 clause 11.1 gives every list
	// attribute a byte bound as well as a count bound, so the stored version
	// item provably stays inside clause 7's 256 KiB budget (NFR-CAP-001)
	// whatever the article id grammar later admits.
	MaxItemsBytes = 64 * 1024
	// MaxItemFieldBytes bounds any single field of an item reference. The
	// opaque article id grammar is far shorter today; the size budget relies
	// on this bound, not on the grammar.
	MaxItemFieldBytes = 256
	// MaxActorBytes bounds the person named on a version or an approval.
	MaxActorBytes = 256
	// MaxModelBytes bounds the model named on a model-written version.
	MaxModelBytes = 256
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
	if len(articleId) > MaxItemFieldBytes {
		return ItemRef{}, newError(CodeInvalidItem, "a newsletter item's article id is at most %d bytes", MaxItemFieldBytes)
	}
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

// renderedBytes is the item's share of Version.ItemsBytes: its article id, its
// revision in decimal, and one separator byte.
func (i ItemRef) renderedBytes() int {
	return len(i.articleId) + len(strconv.FormatUint(i.revision, 10)) + 1
}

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
	if len(actor) > MaxActorBytes {
		return Authorship{}, newError(CodeInvalidActor, "the person named on a version is at most %d bytes", MaxActorBytes)
	}
	return Authorship{actor: actor}, nil
}

// ByModel records a version a model produced, naming both the model and the
// person who asked for it. A model never acts unasked.
func ByModel(model, requestedBy string) (Authorship, error) {
	if model == "" {
		return Authorship{}, newError(CodeInvalidActor, "a model-written version names the model")
	}
	if len(model) > MaxModelBytes {
		return Authorship{}, newError(CodeInvalidActor, "the model named on a version is at most %d bytes", MaxModelBytes)
	}
	if requestedBy == "" {
		return Authorship{}, newError(CodeInvalidActor,
			"a model-written version names the person who asked for it; a model never acts unasked")
	}
	if len(requestedBy) > MaxActorBytes {
		return Authorship{}, newError(CodeInvalidActor, "the person named on a version is at most %d bytes", MaxActorBytes)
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
// storage rather than in a row that is read on every list. It is stored as its
// own item, never inside the document's, so the history can grow to its bound
// without a command or a listing reading it.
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
	if err := checkItemsBytes(items); err != nil {
		return Version{}, err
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

// checkItemsBytes refuses an item list whose rendering exceeds MaxItemsBytes.
func checkItemsBytes(items []ItemRef) error {
	if renderedItemsBytes(items) > MaxItemsBytes {
		return newError(CodeInvalidItem, "a newsletter version's item list renders to at most %d bytes", MaxItemsBytes)
	}
	return nil
}

func (v Version) Number() uint64              { return v.number }
func (v Version) ContentHash() sk.ContentHash { return v.contentHash }
func (v Version) Authorship() Authorship      { return v.authorship }
func (v Version) DerivedFrom() uint64         { return v.derivedFrom }
func (v Version) CreatedAt() time.Time        { return v.createdAt }
func (v Version) ItemCount() int              { return len(v.items) }
func (v Version) IsZero() bool                { return v.number == 0 }

// Head is the summary of this version that its document carries.
func (v Version) Head() VersionHead {
	return VersionHead{number: v.number, contentHash: v.contentHash}
}

// ItemsBytes is the rendered size of the item list: for each item, its article
// id, its revision in decimal and one separator byte. NewVersion keeps it at
// most MaxItemsBytes. A stored form adds a fixed framing per item on top,
// which is bounded because the count is.
func (v Version) ItemsBytes() int { return renderedItemsBytes(v.items) }

func renderedItemsBytes(items []ItemRef) int {
	total := 0
	for _, item := range items {
		total += item.renderedBytes()
	}
	return total
}

// Items returns a copy, so a caller cannot add an article to a version that was
// already approved.
func (v Version) Items() []ItemRef { return append([]ItemRef{}, v.items...) }

// VersionHead is what a document carries about its current version: its number
// and the hash of exactly its content. That is enough to number the next
// version, to check that an approval still binds and to answer a listing, so
// neither a command reload nor a listing reads the history to do those things
// (ADR-0003 clause 11.1). The items live only on the version itself.
type VersionHead struct {
	number      uint64
	contentHash sk.ContentHash
}

// NewVersionHead rebuilds a stored head.
func NewVersionHead(number uint64, hash sk.ContentHash) (VersionHead, error) {
	if number == 0 {
		return VersionHead{}, newError(CodeInvalidVersion, "a version is numbered from one")
	}
	if number > MaxVersionsPerDocument {
		return VersionHead{}, newError(CodeInvalidVersion, "a newsletter holds at most %d versions", MaxVersionsPerDocument)
	}
	if hash.IsZero() {
		return VersionHead{}, newError(CodeInvalidVersion, "a version records the hash of exactly the content it holds")
	}
	return VersionHead{number: number, contentHash: hash}, nil
}

func (h VersionHead) Number() uint64              { return h.number }
func (h VersionHead) ContentHash() sk.ContentHash { return h.contentHash }
func (h VersionHead) IsZero() bool                { return h.number == 0 }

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
