package domain

import (
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Variant is a localised rendering of one exact article revision.
//
// A variant is bound to the revision it was made from and is never re-pointed:
// there is deliberately no method to move its source. When the article moves on,
// the variant becomes stale — which is a fact an editor can see and act on —
// rather than silently claiming to be a translation of content it never saw.
type Variant struct {
	scope      sk.DataScope
	article    ArticleId
	sourceRev  RevisionNumber
	sourceHash ContentHash
	locale     Locale
	headline   Headline
	body       Body
	provenance Provenance
	createdAt  time.Time
}

// NewVariant binds a rendering to an exact source revision and hash.
func NewVariant(scope sk.DataScope, article ArticleId, sourceRev RevisionNumber, sourceHash ContentHash, locale Locale, headline Headline, body Body, provenance Provenance, now time.Time) (Variant, error) {
	if err := requireTenantScope(scope); err != nil {
		return Variant{}, err
	}
	if article.IsZero() {
		return Variant{}, newError(CodeInvalidArticleId, "a variant names the article it renders")
	}
	if sourceRev.IsZero() {
		return Variant{}, newError(CodeRevisionMismatch, "a variant names the exact revision it was made from")
	}
	if sourceHash.IsZero() {
		return Variant{}, newError(CodeInvalidContentHash, "a variant names the content hash it was made from")
	}
	if locale.IsZero() {
		return Variant{}, newError(CodeInvalidLocale, "a variant names its locale")
	}
	if headline.IsZero() || body.IsZero() {
		return Variant{}, newError(CodeInvalidHeadline, "a variant needs a headline and a body")
	}
	if provenance.IsZero() {
		return Variant{}, newError(CodeInvalidActor, "a variant needs provenance")
	}
	return Variant{
		scope: scope, article: article, sourceRev: sourceRev, sourceHash: sourceHash,
		locale: locale, headline: headline, body: body, provenance: provenance, createdAt: now.UTC(),
	}, nil
}

func (v Variant) Scope() sk.DataScope            { return v.scope }
func (v Variant) ArticleId() ArticleId           { return v.article }
func (v Variant) SourceRevision() RevisionNumber { return v.sourceRev }
func (v Variant) SourceContentHash() ContentHash { return v.sourceHash }
func (v Variant) Locale() Locale                 { return v.locale }
func (v Variant) Headline() Headline             { return v.headline }
func (v Variant) Body() Body                     { return v.body }
func (v Variant) Provenance() Provenance         { return v.provenance }
func (v Variant) CreatedAt() time.Time           { return v.createdAt }

// IsStaleFor reports whether the article has moved past what this variant
// renders.
func (v Variant) IsStaleFor(current RevisionNumber, currentHash ContentHash) bool {
	return v.sourceRev != current || v.sourceHash != currentHash
}
