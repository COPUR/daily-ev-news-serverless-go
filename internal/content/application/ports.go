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
	"time"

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

// ListWindowDays bounds how many UTC days one state listing covers.
//
// The state index is partitioned by the UTC day of each article's last change
// (ADR-0003 clause 3; Pool section 6 names the query "time/page bounded"), so a
// listing is a walk over day partitions and has to say how many it may visit.
// Thirty-one days, one month of changes, was fixed in DKP-02 before any
// listing was measured (P-04). An older article is still reachable by naming
// an older window; a UI that needs every article in a state regardless of age
// reads a projection, which the access-pattern catalogue already prefers.
const ListWindowDays = 31

// PageRequest bounds a listing. Limit is clamped by the service, so a caller
// cannot ask for an unbounded scan; the window bounds which day partitions a
// listing may read, so a caller cannot ask for an unbounded walk either.
type PageRequest struct {
	Limit  int
	Cursor string
	// Since and Until name the first and last UTC day of the window,
	// inclusive. A listing returns the articles whose last change fell on one
	// of those days, oldest change first. The service fills a zero Until with
	// the time its clock reads and a zero Since with the day ListWindowDays-1
	// before Until; an inverted window or one longer than ListWindowDays is
	// refused.
	Since time.Time
	Until time.Time
}

// Days returns the UTC midnight of every day in the window, oldest first. It is
// the walk an adapter performs, and it refuses a window that is unset,
// inverted or longer than ListWindowDays, so no adapter has to decide what an
// unbounded listing means.
func (p PageRequest) Days() ([]time.Time, error) {
	if p.Since.IsZero() || p.Until.IsZero() {
		return nil, newError(CodeInvalidCommand, "a listing names the days it covers")
	}
	first, last := utcDay(p.Since), utcDay(p.Until)
	if last.Before(first) {
		return nil, newError(CodeInvalidCommand, "a listing window ends before it starts")
	}
	n := int(last.Sub(first)/(24*time.Hour)) + 1
	if n > ListWindowDays {
		return nil, newError(CodeInvalidCommand, "a listing window covers %d days, maximum %d", n, ListWindowDays)
	}
	days := make([]time.Time, n)
	for i := range days {
		days[i] = first.AddDate(0, 0, i)
	}
	return days, nil
}

func utcDay(t time.Time) time.Time {
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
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
