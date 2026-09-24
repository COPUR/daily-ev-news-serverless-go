// Package outbound implements the Content and editorial application ports:
// persistence records, key construction, mapping, and the transactional outbox.
//
// Everything about storage lives here. The domain has no tags and no knowledge
// of a table; the application has no knowledge of a key.
package outbound

import (
	"errors"
	"fmt"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The single-table layout (ADR-0003 clauses 2 and 11). An article is its own
// partition: the root item holds its state and a summary of its current
// revision, and every revision is a child item, so an edit adds one small item
// instead of growing one large one. Every key is tenant-leading and rendered by
// internal/platform/keygrammar.
//
//	article      PK = TENANT#<tenantId>#ARTICLE#<articleId>  SK = META
//	revision     PK = TENANT#<tenantId>#ARTICLE#<articleId>  SK = REV#<020d number>
//	state index  PK = TENANT#<tenantId>#STATE#<state>        SK = UPDATED#<key time>#ARTICLE#<articleId>
//	outbox       PK = TENANT#<tenantId>#OUTBOX               SK = SEQ#<020d>#<eventName>
//
// The state index has no day bucket yet. Pool section 6 files it by day, which
// turns "list a state" into a time-windowed query; that changes the listing
// port and the API, and is its own slice. The outbox keeps its tenant-wide
// partition and sequence until plan slice DKP-10 co-locates it with the
// aggregate (ADR-0004 clause 5); until then this context stays in archcheck's
// pending key-grammar list.
//
// Keys are built by these functions from a scope plus a domain identity.
// A caller never supplies a key, a prefix or a partition: a caller that can name
// a key can name someone else's.
var (
	articleType   = keygrammar.MustSegment("ARTICLE")
	revisionChild = keygrammar.MustSegment("REV")
	stateKind     = keygrammar.MustSegment("STATE")
)

const (
	outboxPrefix = "#OUTBOX"
	// schemaVersion 2 is the per-aggregate layout: META plus REV# children.
	// Version 1 kept every revision inside one tenant-wide item.
	schemaVersion = 2
	// outboxSchemaVersion is the outbox row's own version: its shape did not
	// change with the article's. DKP-10 changes it.
	outboxSchemaVersion = 1
)

// ErrUnscoped is returned by every key builder when it is handed a scope nobody
// set. It exists so a missing scope surfaces as a refusal at the storage edge
// rather than as a key that happens to look plausible.
var ErrUnscoped = &KeyError{detail: "no usable data scope was supplied to a key builder"}

// KeyError is a typed key-construction failure.
type KeyError struct{ detail string }

func (e *KeyError) Error() string { return "editorial_key_unscoped: " + e.detail }
func (e *KeyError) Is(target error) bool {
	_, ok := target.(*KeyError)
	return ok
}

// keyErr keeps this package's error contract over keygrammar's: an unset scope
// is ErrUnscoped and any other refusal is a KeyError.
func keyErr(err error, detail string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, sk.ErrScopeMissing) {
		return ErrUnscoped
	}
	return &KeyError{detail: detail}
}

// scopeToken renders the scope's partition token for the outbox, refusing
// anything unset. It goes when DKP-10 moves the outbox into the aggregate.
func scopeToken(scope sk.DataScope) (string, error) {
	if err := scope.Validate(); err != nil {
		return "", ErrUnscoped
	}
	if !scope.IsTenant() {
		return "", &KeyError{detail: "editorial rows are tenant-owned; the platform scope has no editorial partition"}
	}
	return scope.String(), nil // TENANT#<tenantId>
}

// ArticlePartitionKey is one article's partition.
func ArticlePartitionKey(scope sk.DataScope, id domain.ArticleId) (string, error) {
	if id.IsZero() {
		if err := scope.Validate(); err != nil {
			return "", ErrUnscoped
		}
		return "", &KeyError{detail: "an article partition needs an article id"}
	}
	pk, err := keygrammar.TenantAggregate(scope, articleType, id)
	return pk, keyErr(err, "editorial rows are tenant-owned; the platform scope has no editorial partition")
}

// MetaSortKey is the sort key of an article's root item.
func MetaSortKey() string { return keygrammar.Meta() }

// RevisionSortKey is the sort key of one revision's child item.
func RevisionSortKey(number domain.RevisionNumber) (string, error) {
	key, err := keygrammar.Child(revisionChild, number.Uint())
	return key, keyErr(err, "a revision sort key needs a revision number")
}

// revisionPrefix selects every revision child of one article.
func revisionPrefix() string { return revisionChild.String() + "#" }

// StateIndexPartitionKey is the state index partition: still tenant-leading, so
// the index cannot be read across tenants.
func StateIndexPartitionKey(scope sk.DataScope, state domain.EditorialState) (string, error) {
	if _, err := domain.ParseEditorialState(string(state)); err != nil {
		if err := scope.Validate(); err != nil {
			return "", ErrUnscoped
		}
		return "", &KeyError{detail: "a state index key needs a known editorial state"}
	}
	pk, err := keygrammar.TenantIndex(scope, stateKind, string(state))
	return pk, keyErr(err, "editorial rows are tenant-owned; the platform scope has no editorial partition")
}

// StateIndexSortKey orders a tenant's articles within one state by last
// change. The time is keygrammar's fixed-width key time, so byte order is time
// order and a page boundary never skips or repeats a row (DKB-06).
func StateIndexSortKey(updatedAt time.Time, id domain.ArticleId) (string, error) {
	if id.IsZero() {
		return "", &KeyError{detail: "a state index sort key needs an article id"}
	}
	at, err := keygrammar.KeyTime(updatedAt)
	if err != nil {
		return "", &KeyError{detail: "a state index sort key needs an update time"}
	}
	return "UPDATED#" + at + "#" + articleType.String() + "#" + id.String(), nil
}

// OutboxPartitionKey is the outbox partition for a scope. The outbox is
// tenant-leading too: a relay reads one tenant's pending facts at a time, and
// an application batch never mixes scopes.
func OutboxPartitionKey(scope sk.DataScope) (string, error) {
	token, err := scopeToken(scope)
	if err != nil {
		return "", err
	}
	return token + outboxPrefix, nil
}

// OutboxSortKey orders a scope's pending facts. The sequence is zero-padded so
// lexical order is chronological order.
func OutboxSortKey(sequence uint64, eventName string) (string, error) {
	if eventName == "" {
		return "", &KeyError{detail: "an outbox sort key needs an event name"}
	}
	return fmt.Sprintf("SEQ#%020d#%s", sequence, eventName), nil
}
