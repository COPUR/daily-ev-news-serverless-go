package application

import (
	"context"
	"errors"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The connector seam: how this context actually reads a source, and where the
// bytes it read are kept.
//
// Until now Acquisition modelled the policy under which a source may be read
// and recorded receipts for items somebody else claimed to have collected.
// Nothing fetched anything. These two ports are what make a run real, and they
// are deliberately separate:
//
//   - SourceFetcher reads. It is given the promises the policy states and is
//     expected to keep them; it holds no tenant data and decides no authority.
//   - RawItemStore keeps what was read. The receipt on the run is evidence
//     that bytes were collected; this is where the bytes themselves live.
//
// The split matters because the receipt and the body have different lifetimes
// and different trust. A receipt is immutable evidence a run produced. A body
// is untrusted input from outside the platform (P-13): it is stored as bytes,
// hashed, and never interpreted, executed, rendered as markup at rest, or
// trusted to describe itself. In the target the body lands in the S3-09
// quarantine prefix and a separate validation path decides whether anything
// may read it; DATA and S3 rows for that are Proposed and not allocated here,
// so the local adapter stands in for one and says so.

// FetchRequest is one read of one source, under that source's own promises.
//
// The user agent is passed rather than defaulted because it is a promise the
// tenant's policy made to the source, not a property of the connector: two
// policies reading the same host may identify themselves differently, and a
// connector that substituted its own would break the promise the policy
// records (P-31).
type FetchRequest struct {
	// Endpoint is the absolute HTTPS URL the policy names.
	Endpoint string
	// Method is how the source is read. A connector that does not implement
	// the method refuses rather than falling back to another one.
	Method domain.Method
	// UserAgent is the honest identification the policy promises.
	UserAgent string
	// MaxItems bounds what one read may return. It is the run's batch limit,
	// so a source that suddenly publishes ten thousand items cannot make a
	// run unbounded.
	MaxItems uint32
}

// FetchedItem is one item a connector read.
//
// SourceItemId is the source's own identifier for the item — a feed's GUID or
// entry id. It is what makes a re-read idempotent: the same item read twice
// carries the same id, and a run refuses the second. An item that offers no
// stable id is refused by the connector rather than given a synthetic one,
// because a synthetic id would make every re-read a new item.
type FetchedItem struct {
	SourceItemId string
	Title        string
	Link         string
	PublishedAt  time.Time
	// Body is exactly the bytes that were read for this item, unmodified.
	Body []byte
	// MediaType is what the source said the bytes are. It is recorded, not
	// believed: nothing downstream may treat it as a licence to interpret
	// the body.
	MediaType string
}

// FetchResult is one read's outcome.
//
// Warnings are for an operator and never for a machine: they are the things a
// person should see before trusting a source — an item without a date, a feed
// that declared more items than it returned — that are not reasons to refuse.
// A reason to refuse is an error.
type FetchResult struct {
	Items    []FetchedItem
	Warnings []string
	// ItemsDropped counts items the connector read and did not return,
	// because the batch limit was reached or because they carried no stable
	// id. A silent drop would make a short page look like a short feed.
	ItemsDropped int
}

// SourceFetcher reads one source.
//
// The scope is explicit although a fetch reads nothing tenant-owned: the read
// is performed on one tenant's behalf, under that tenant's policy, and the
// evidence is filed under that tenant. A port that did not say whose read it
// was would be a port that could be called with the wrong one (P-06).
type SourceFetcher interface {
	Fetch(ctx context.Context, scope sk.DataScope, request FetchRequest) (FetchResult, error)
}

// RawItem is a stored body and what is known about it without opening it.
type RawItem struct {
	ContentHash sk.ContentHash
	MediaType   string
	Body        []byte
}

// RawItemStore keeps the bytes a run collected, under the tenant that
// collected them.
//
// Put is content-addressed by the hash the caller computed, which is the same
// hash the receipt carries: a body whose stored hash does not match its
// receipt is not the body that receipt is evidence for, and Get refuses it
// rather than returning something that looks right.
type RawItemStore interface {
	Put(ctx context.Context, scope sk.DataScope, id domain.RawItemId, item RawItem) error
	Get(ctx context.Context, scope sk.DataScope, id domain.RawItemId) (RawItem, error)
}

// Connector refusals. They are plain sentinels rather than typed Errors
// because a connector is an adapter: it reports what went wrong on its side,
// and the use case decides what that means for the run and which code reaches
// an operator.
var (
	// ErrScopeRequired refuses a fetch with no tenant scope. A read performed
	// for nobody would file its evidence nowhere.
	ErrScopeRequired = errors.New("acquisition: a fetch is performed under a tenant scope")
	// ErrNoUserAgent refuses a fetch that would not identify this platform.
	// The user agent is a promise the policy made to the source (P-31), and a
	// blank one is a connector pretending to be a browser.
	ErrNoUserAgent = errors.New("acquisition: a fetch states how this platform identifies itself")
	// ErrEndpointNotHTTPS refuses anything but HTTPS. There is no plaintext
	// path and no downgrade.
	ErrEndpointNotHTTPS = errors.New("acquisition: a source endpoint is an https URL with a host")
	// ErrEndpointHasQuery refuses an endpoint whose identity depends on a
	// query string; the policy's endpoint is the document itself.
	ErrEndpointHasQuery = errors.New("acquisition: a source endpoint carries no query string")
)

// ErrRawItemHashMismatch refuses a stored body that is not the body its
// receipt is evidence for. It is a RawItemStoreError rather than a plain
// sentinel so that a log line names it by reason; errors.Is still matches it,
// because a RawItemStoreError matches on its reason.
var ErrRawItemHashMismatch = &RawItemStoreError{Reason: RawItemHashMismatch}

// FetchReason is why a read did not produce items, in this context's own
// words.
//
// The vocabulary is deliberately not HTTP's. A use case that switched on a
// status code would be a use case that knows its connector is a web client,
// and the next connector — a file drop, a partner API, a queue — would have to
// pretend to be one. What Acquisition needs to know is narrower than what the
// transport saw: could this be read, was the refusal the source's, and is
// reading again later worth doing.
type FetchReason string

const (
	// FetchUnreachable is a source that could not be reached at all.
	FetchUnreachable FetchReason = "unreachable"
	// FetchRefused is a source that answered and said no. It is recorded and
	// never worked around (AGENTS.md, SEC-EPDK-001).
	FetchRefused FetchReason = "refused_by_source"
	// FetchRateLimited is a source asking for a slower pace.
	FetchRateLimited FetchReason = "rate_limited"
	// FetchUnreadable is a source that answered with something this connector
	// cannot read as the method promised: the wrong media type, or a document
	// that is not a feed.
	FetchUnreadable FetchReason = "unreadable"
	// FetchTooLarge is a response beyond the bound the connector reads.
	FetchTooLarge FetchReason = "too_large"
	// FetchTimedOut is a source that did not answer within the budget.
	FetchTimedOut FetchReason = "timed_out"
	// FetchRefusedLocally is a request this platform declined to make: an
	// endpoint the policy would not allow, a redirect, a disallowed method.
	// It is the caller's to fix and not the source's fault.
	FetchRefusedLocally FetchReason = "refused_locally"
)

// FetchError is a connector's refusal.
//
// Retryable is the connector's judgement and not the use case's: only the
// adapter knows whether what it met was weather or a wall. A run's terminal
// reason carries the reason, never the cause, because an error message from
// outside the platform is untrusted input and a terminal reason is evidence.
type FetchError struct {
	Reason    FetchReason
	Retryable bool
	cause     error
}

// NewFetchError builds a connector refusal.
func NewFetchError(reason FetchReason, retryable bool, cause error) *FetchError {
	return &FetchError{Reason: reason, Retryable: retryable, cause: cause}
}

func (e *FetchError) Error() string {
	if e.cause != nil {
		return "acquisition: fetch " + string(e.Reason) + ": " + e.cause.Error()
	}
	return "acquisition: fetch " + string(e.Reason)
}

// Unwrap exposes the cause to errors.Is for a log, never to a response.
func (e *FetchError) Unwrap() error { return e.cause }

// Is matches on the reason, so a test names the outcome and not the wording.
func (e *FetchError) Is(target error) bool {
	other, ok := target.(*FetchError)
	return ok && other.Reason == e.Reason
}

// ReasonOf returns a connector refusal's reason, or "" for any other error.
func ReasonOf(err error) FetchReason {
	var fetchErr *FetchError
	if errors.As(err, &fetchErr) {
		return fetchErr.Reason
	}
	return ""
}
