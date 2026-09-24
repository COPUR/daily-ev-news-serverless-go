// Package outbound implements the Newsletter application ports: persistence
// records, key construction, content storage, mapping and the transactional
// outbox.
//
// Everything about storage lives here. The domain has no tags and no knowledge
// of a table; the application has no knowledge of a key.
package outbound

import (
	"errors"
	"fmt"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The single-table layout (ADR-0003 clauses 2 and 11). A newsletter document is
// its own partition: the root item holds its state and a summary, and every
// version is a child item, so a revision adds one small item instead of growing
// one large one (DKB-04). Keys are tenant-leading and rendered by
// internal/platform/keygrammar.
//
//	document     PK = TENANT#<tenantId>#NEWSLETTER#<newsletterId>  SK = META
//	version      PK = TENANT#<tenantId>#NEWSLETTER#<newsletterId>  SK = VER#<020d number>
//	listing      PK = TENANT#<tenantId>#LIST#NEWSLETTER            SK = DOC#<newsletterId>
//	outbox       PK = TENANT#<tenantId>#NEWSLETTER#OUTBOX          SK = SEQ#<020d>#<eventName>
//
// The listing is the named query that replaces reading the whole tenant's
// partition: "a tenant's newsletters in id order", a tenant-leading index that
// projects the summary only (clauses 2, 3 and 11.3).
//
// Rendered bodies are not table items. A body may be MaxBodyBytes (256 KiB),
// which is the whole item budget before a single key is added, so they are
// content-addressed objects in the ContentStore, the S3-shaped port ADR-0005
// governs (P-17).
//
// The outbox keeps its tenant-wide partition and sequence until plan slice
// DKP-15 co-locates it with the aggregate (ADR-0004 clause 5); until then this
// context stays in archcheck's pending key-grammar list.
var (
	documentType  = keygrammar.MustSegment("NEWSLETTER")
	versionChild  = keygrammar.MustSegment("VER")
	listKind      = keygrammar.MustSegment("LIST")
	documentLabel = "DOC#"
)

const (
	outboxSuffix = "#NEWSLETTER#OUTBOX"
	// schemaVersion 2 is the per-aggregate layout: META plus VER# children.
	// Version 1 kept every version inside one tenant-wide item.
	schemaVersion = 2
	// outboxSchemaVersion is the outbox row's own version: its shape did not
	// change with the document's. DKP-15 changes it.
	outboxSchemaVersion = 1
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

const platformRefusal = "newsletters are tenant-owned; the platform scope has no newsletter partition"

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

// DocumentPartitionKey is one newsletter document's partition.
func DocumentPartitionKey(scope sk.DataScope, id domain.NewsletterId) (string, error) {
	if err := scope.Validate(); err != nil {
		return "", ErrUnscoped
	}
	if id.IsZero() {
		return "", &KeyError{detail: "a document partition needs a newsletter id"}
	}
	pk, err := keygrammar.TenantAggregate(scope, documentType, id)
	return pk, keyErr(err, platformRefusal)
}

// MetaSortKey is the sort key of a document's root item.
func MetaSortKey() string { return keygrammar.Meta() }

// VersionSortKey is the sort key of one version's child item.
func VersionSortKey(number uint64) (string, error) {
	key, err := keygrammar.Child(versionChild, number)
	return key, keyErr(err, "a version sort key needs a version number from one")
}

func versionPrefix() string { return versionChild.String() + "#" }

// ListPartitionKey is the tenant's listing index partition.
func ListPartitionKey(scope sk.DataScope) (string, error) {
	pk, err := keygrammar.TenantIndex(scope, listKind, documentType.String())
	return pk, keyErr(err, platformRefusal)
}

// ListSortKey orders a tenant's documents in the listing by id.
func ListSortKey(id domain.NewsletterId) (string, error) {
	if id.IsZero() {
		return "", &KeyError{detail: "a listing sort key needs a newsletter id"}
	}
	return documentLabel + id.String(), nil
}

// OutboxPartitionKey is the outbox partition for a scope. The outbox is
// tenant-leading too: a relay reads one tenant's pending facts at a time, and
// an application batch never mixes scopes. It goes when DKP-15 moves the
// outbox into the aggregate.
func OutboxPartitionKey(scope sk.DataScope) (string, error) {
	if err := scope.Validate(); err != nil {
		return "", ErrUnscoped
	}
	if !scope.IsTenant() {
		return "", &KeyError{detail: platformRefusal}
	}
	return scope.String() + outboxSuffix, nil
}

// OutboxSortKey orders a scope's pending facts. The sequence is zero-padded so
// lexical order is chronological order.
func OutboxSortKey(sequence uint64, eventName string) (string, error) {
	if eventName == "" {
		return "", &KeyError{detail: "an outbox sort key needs an event name"}
	}
	return fmt.Sprintf("SEQ#%020d#%s", sequence, eventName), nil
}
