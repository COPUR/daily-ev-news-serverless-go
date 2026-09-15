// Package application holds the Content and editorial use cases and the port
// interfaces they need.
//
// Ports are declared here, where they are consumed, not in the adapters that
// implement them. Every tenant-owned port method takes an explicit
// [sharedkernel.DataScope], so the compiler asks which tenant on every call.
//
// This package imports its own domain and the shared kernel. It never imports a
// transport, an AWS SDK or an adapter.
package application

import (
	"context"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// ArticleRepository is the authority for editorial articles.
//
// Create and Save take the aggregate together with the events it produced, and
// commit them in one atomic write. That is the transactional outbox: the intent
// and the fact that announces it cannot diverge, because there is no second
// write to fail. Delivery is at least once, and consumers are idempotent — this
// port never promises exactly once.
type ArticleRepository interface {
	// Load returns the article, or an error satisfying errors.Is(err, ErrNotFound)
	// when no article with that id exists *in this scope*. An article that
	// exists for another tenant is not found here, and the difference is never
	// observable.
	Load(ctx context.Context, scope sk.DataScope, id domain.ArticleId) (*domain.Article, error)

	// Create stores a new article and its events atomically. It fails with
	// ErrAlreadyExists if the id is taken in this scope.
	Create(ctx context.Context, scope sk.DataScope, article *domain.Article, events []domain.Event) error

	// Save stores a changed article and its events atomically, only if the
	// stored version still matches expected. It fails with ErrVersionConflict
	// otherwise; the caller reloads and decides, it never retries blindly.
	Save(ctx context.Context, scope sk.DataScope, article *domain.Article, expected domain.Version, events []domain.Event) error

	// ListByState returns a page of summaries for one editorial state.
	ListByState(ctx context.Context, scope sk.DataScope, state domain.EditorialState, page PageRequest) (SummaryPage, error)
}

// MediaGateway is the port to Media and Documents. Content never validates
// bytes or names an object key: it asks whether a correlation is a validated
// asset in this scope, and Media answers.
type MediaGateway interface {
	IsCoverAssetValidated(ctx context.Context, scope sk.DataScope, cover domain.MediaCorrelationId) (bool, error)
}

// PageRequest bounds a listing. Limit is clamped by the service, so a caller
// cannot ask for an unbounded scan.
type PageRequest struct {
	Limit  int
	Cursor string
}

// SummaryPage is one page of article summaries.
type SummaryPage struct {
	Items      []ArticleSummary
	NextCursor string
}

// ArticleSummary is the read projection this context exposes. It deliberately
// omits the body: a listing is not a way to read every article's content.
type ArticleSummary struct {
	Id              domain.ArticleId
	Headline        domain.Headline
	Locale          domain.Locale
	State           domain.EditorialState
	Version         domain.Version
	CurrentRevision domain.RevisionNumber
	ContentHash     domain.ContentHash
}
