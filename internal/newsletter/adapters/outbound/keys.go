// Package outbound implements the Newsletter application ports: persistence
// records, key construction, content storage, mapping and the transactional
// outbox.
//
// Everything about storage lives here. The domain has no tags and no knowledge
// of a table; the application has no knowledge of a key.
package outbound

import (
	"fmt"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The single-table layout. Every partition is tenant-leading: the tenant is
// part of the identity of the row, so a query that forgets the scope cannot be
// written — it has nothing to build a key from.
//
//	documents  PK = TENANT#<tenantId>#NEWSLETTER          SK = DOC#<newsletterId>
//	bodies     PK = TENANT#<tenantId>#NEWSLETTER#BODY     SK = HASH#<sha256:...>
//	outbox     PK = TENANT#<tenantId>#NEWSLETTER#OUTBOX   SK = SEQ#<020d>#<eventName>
//
// The body is addressed by its own hash, which makes storing it idempotent: two
// versions with identical content are one stored body, and a body can never be
// silently replaced under a hash that no longer describes it.
const (
	contextPrefix  = "#NEWSLETTER"
	bodyPrefix     = "#BODY"
	outboxPrefix   = "#OUTBOX"
	documentPrefix = "DOC#"
	hashPrefix     = "HASH#"
	schemaVersion  = 1
)

// ErrUnscoped is returned by every key builder when it is handed a scope nobody
// set. It exists so a missing scope surfaces as a refusal at the storage edge
// rather than as a key that happens to look plausible.
var ErrUnscoped = &KeyError{detail: "no usable data scope was supplied to a key builder"}

// KeyError is a typed key-construction failure.
type KeyError struct{ detail string }

func (e *KeyError) Error() string { return "newsletter_key_unscoped: " + e.detail }
func (e *KeyError) Is(target error) bool {
	_, ok := target.(*KeyError)
	return ok
}

func scopeToken(scope sk.DataScope) (string, error) {
	if err := scope.Validate(); err != nil {
		return "", ErrUnscoped
	}
	if !scope.IsTenant() {
		return "", &KeyError{detail: "newsletters are tenant-owned; the platform scope has no newsletter partition"}
	}
	return scope.String() + contextPrefix, nil
}

// DocumentPartitionKey is the partition every document of one tenant shares.
func DocumentPartitionKey(scope sk.DataScope) (string, error) { return scopeToken(scope) }

// DocumentSortKey is the sort key for one document.
func DocumentSortKey(id domain.NewsletterId) (string, error) {
	if id.IsZero() {
		return "", &KeyError{detail: "a document sort key needs a newsletter id"}
	}
	return documentPrefix + id.String(), nil
}

// BodyPartitionKey is the partition a tenant's rendered bodies share. It is
// separate from the documents so a listing never reads a body.
func BodyPartitionKey(scope sk.DataScope) (string, error) {
	token, err := scopeToken(scope)
	if err != nil {
		return "", err
	}
	return token + bodyPrefix, nil
}

// BodySortKey addresses one body by the hash of its own bytes.
func BodySortKey(hash sk.ContentHash) (string, error) {
	if hash.IsZero() {
		return "", &KeyError{detail: "a body is addressed by the hash of its own bytes"}
	}
	return hashPrefix + hash.String(), nil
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
