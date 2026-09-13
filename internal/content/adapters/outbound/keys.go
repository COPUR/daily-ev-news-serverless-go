// Package outbound implements the Content and editorial application ports:
// persistence records, key construction, mapping, and the transactional outbox.
//
// Everything about storage lives here. The domain has no tags and no knowledge
// of a table; the application has no knowledge of a key.
package outbound

import (
	"fmt"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The single-table layout. Both the base table and the state index are
// tenant-leading: the tenant is part of the identity of the row, so a query that
// forgets the scope cannot be written — it has nothing to build a key from.
//
//	base table   PK = TENANT#<tenantId>            SK = ARTICLE#<articleId>
//	state index  PK = TENANT#<tenantId>#STATE#<s>  SK = UPDATED#<rfc3339>#ARTICLE#<articleId>
//	outbox       PK = TENANT#<tenantId>#OUTBOX     SK = SEQ#<020d>#<eventName>
//
// Keys are built by these functions from a scope plus a domain identity.
// A caller never supplies a key, a prefix or a partition: a caller that can name
// a key can name someone else's.
const (
	articlePrefix = "ARTICLE#"
	statePrefix   = "#STATE#"
	outboxPrefix  = "#OUTBOX"
	schemaVersion = 1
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

// scopeToken renders the scope's partition token, refusing anything unset.
func scopeToken(scope sk.DataScope) (string, error) {
	if err := scope.Validate(); err != nil {
		return "", ErrUnscoped
	}
	if !scope.IsTenant() {
		return "", &KeyError{detail: "editorial rows are tenant-owned; the platform scope has no editorial partition"}
	}
	return scope.String(), nil // TENANT#<tenantId>
}

// ArticlePartitionKey is the base-table partition for a scope.
func ArticlePartitionKey(scope sk.DataScope) (string, error) {
	return scopeToken(scope)
}

// ArticleSortKey is the base-table sort key for one article.
func ArticleSortKey(id domain.ArticleId) (string, error) {
	if id.IsZero() {
		return "", &KeyError{detail: "an article sort key needs an article id"}
	}
	return articlePrefix + id.String(), nil
}

// StateIndexPartitionKey is the state index partition: still tenant-leading, so
// the index cannot be scanned across tenants.
func StateIndexPartitionKey(scope sk.DataScope, state domain.EditorialState) (string, error) {
	token, err := scopeToken(scope)
	if err != nil {
		return "", err
	}
	if _, err := domain.ParseEditorialState(string(state)); err != nil {
		return "", &KeyError{detail: "a state index key needs a known editorial state"}
	}
	return token + statePrefix + string(state), nil
}

// StateIndexSortKey orders a tenant's articles within one state by last change.
func StateIndexSortKey(updatedAtRFC3339 string, id domain.ArticleId) (string, error) {
	sk_, err := ArticleSortKey(id)
	if err != nil {
		return "", err
	}
	if updatedAtRFC3339 == "" {
		return "", &KeyError{detail: "a state index sort key needs an update timestamp"}
	}
	return "UPDATED#" + updatedAtRFC3339 + "#" + sk_, nil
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
