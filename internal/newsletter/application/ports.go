package application

import (
	"context"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// NewsletterRepository is the authority for documents.
//
// A document and each of its versions are separate records. Load reads the
// document's own record, which carries its state, its approval and the head of
// its history, and never the history; LoadVersion reads one version. A command
// reload therefore reads the document plus the one version it needs, and a
// listing reads no version at all (ADR-0003 clause 11.1).
//
// Create and Save take the aggregate together with the events it produced and
// commit them in one atomic write: the document, every version it created and
// the facts that announce them cannot diverge, because there is no second write
// to fail. A version is written only where none exists. Delivery is at least
// once and consumers are idempotent; this port never promises otherwise.
//
// Every write also takes the fences the command was admitted under. A stored
// fact names the authority and tenant epochs of the transaction that made it
// true, and the outbox renders it at commit, so what is sent is decided by the
// transaction rather than by whichever process relays it later (ADR-0026
// decision 8). A relay's own fences are not the commit's.
type NewsletterRepository interface {
	Load(ctx context.Context, scope sk.DataScope, id domain.NewsletterId) (*domain.NewsletterDocument, error)
	LoadVersion(ctx context.Context, scope sk.DataScope, id domain.NewsletterId, number uint64) (domain.Version, error)
	Create(ctx context.Context, scope sk.DataScope, fences sk.Epochs, doc *domain.NewsletterDocument, events []domain.Event) error
	Save(ctx context.Context, scope sk.DataScope, fences sk.Epochs, doc *domain.NewsletterDocument, expected uint64, events []domain.Event) error
	List(ctx context.Context, scope sk.DataScope, page PageRequest) (DocumentPage, error)
}

// ContentStore holds the rendered body of each version.
//
// The body lives here rather than in the aggregate's row because it is large,
// it is read only when someone opens one version, and what the approval binds
// is its hash rather than its bytes. The hash is computed by the use case at
// the moment of writing, so the store is never asked to be trusted about it.
type ContentStore interface {
	Put(ctx context.Context, scope sk.DataScope, hash sk.ContentHash, body []byte) error
	Get(ctx context.Context, scope sk.DataScope, hash sk.ContentHash) ([]byte, error)
}

// PageRequest bounds a listing. The limit is clamped by the service, so a
// caller cannot ask for an unbounded scan.
type PageRequest struct {
	Limit  int
	Cursor string
}

// DocumentPage is one page of document summaries.
type DocumentPage struct {
	Items      []DocumentSummary
	NextCursor string
}

// DocumentSummary is the read projection this context exposes. It omits the
// body and the item list: a listing is an index, not a way to read every issue.
type DocumentSummary struct {
	Id            string
	Title         string
	State         string
	LatestVersion uint64
	VersionCount  int
	ApprovedBy    string
	Version       uint64
}

// DocumentResult is one document as a caller sees it after acting on it.
type DocumentResult struct {
	Id              string
	Title           string
	State           string
	LatestVersion   uint64
	LatestHash      string
	VersionCount    int
	ApprovedVersion uint64
	ApprovedBy      string
	Version         uint64
}

// VersionResult is one version of the history.
type VersionResult struct {
	Number      uint64
	Hash        string
	Items       []ItemResult
	Actor       string
	Model       string
	ByModel     bool
	DerivedFrom uint64
}

// ItemResult names one article and the revision the issue included.
type ItemResult struct {
	ArticleId string
	Revision  uint64
}
