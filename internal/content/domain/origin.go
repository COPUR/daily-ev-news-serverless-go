package domain

import (
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Origin records which collected item an article was normalized from.
//
// It is set when the article is created and never afterwards. An origin that
// could be attached later would be a claim about where content came from made
// by whoever attached it, which is the opposite of provenance.
//
// An article typed by a person has no origin, and that is a legitimate state
// rather than a missing field: it did not come from anywhere this platform
// collected.
type Origin struct {
	rawItemId      string
	sourcePolicyId string
	sourceHash     sk.ContentHash
}

// NewOrigin records the raw item, the policy it was collected under and the
// hash of exactly the bytes that were read.
//
// The source hash is what makes the link checkable rather than decorative: a
// reader can ask whether this article was normalized from those bytes, and the
// answer does not depend on the collector still being available.
func NewOrigin(rawItemId, sourcePolicyId string, sourceHash sk.ContentHash) (Origin, error) {
	if err := sk.ValidateOpaqueId("raw", rawItemId); err != nil {
		return Origin{}, newError(CodeInvalidArticleId, "an origin names the raw item by its opaque id")
	}
	if err := sk.ValidateOpaqueId("src", sourcePolicyId); err != nil {
		return Origin{}, newError(CodeInvalidArticleId, "an origin names the source policy the item was collected under")
	}
	if sourceHash.IsZero() {
		return Origin{}, newError(CodeInvalidContentHash,
			"an origin carries the hash of exactly the bytes that were collected; without it the link is decorative")
	}
	return Origin{rawItemId: rawItemId, sourcePolicyId: sourcePolicyId, sourceHash: sourceHash}, nil
}

func (o Origin) RawItemId() string          { return o.rawItemId }
func (o Origin) SourcePolicyId() string     { return o.sourcePolicyId }
func (o Origin) SourceHash() sk.ContentHash { return o.sourceHash }
func (o Origin) IsZero() bool               { return o.rawItemId == "" }

// Equal compares two origins. Two absent origins are never equal: an article
// that came from nowhere is not the same article as another that came from
// nowhere.
func (o Origin) Equal(other Origin) bool {
	return o.rawItemId != "" && o.rawItemId == other.rawItemId &&
		o.sourcePolicyId == other.sourcePolicyId && o.sourceHash.Equal(other.sourceHash)
}
