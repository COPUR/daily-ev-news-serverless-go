// Package outbound implements the Acquisition application ports: key
// construction, persistence records, the transactional outbox and the
// translation onto the integration catalogue.
//
// Everything about storage lives here. The domain has no tags and no knowledge
// of a table; the application has no knowledge of a key.
package outbound

import (
	"fmt"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The layout. Tenant rows are tenant-leading and platform rows are platform-
// leading, so the two never share a partition and a query that forgot its scope
// has nothing to build a key from.
//
//	policy     PK = TENANT#<tenantId>            SK = POLICY#<policyId>
//	run        PK = TENANT#<tenantId>            SK = RUN#<runId>
//	receipt    PK = TENANT#<tenantId>#RUN#<id>   SK = ITEM#<rawItemId>
//	outbox     PK = TENANT#<tenantId>#OUTBOX     SK = SEQ#<020d>#<eventName>
//	definition PK = PLATFORM#SOURCE              SK = DEFINITION#<definitionId>
const (
	policyPrefix     = "POLICY#"
	runPrefix        = "RUN#"
	itemPrefix       = "ITEM#"
	outboxSuffix     = "#OUTBOX"
	definitionPrefix = "DEFINITION#"
	platformSources  = "PLATFORM#SOURCE"
	schemaVersion    = 1
)

// ErrUnscoped is returned by every key builder handed a scope nobody set, so a
// missing scope surfaces as a refusal at the storage edge rather than as a key
// that happens to look plausible.
var ErrUnscoped = &KeyError{detail: "no usable data scope was supplied to a key builder"}

// KeyError is a typed key-construction failure.
type KeyError struct{ detail string }

func (e *KeyError) Error() string { return "acquisition_key_unscoped: " + e.detail }
func (e *KeyError) Is(target error) bool {
	_, ok := target.(*KeyError)
	return ok
}

// tenantToken renders the tenant partition token, refusing anything else.
func tenantToken(scope sk.DataScope) (string, error) {
	if err := scope.Validate(); err != nil {
		return "", ErrUnscoped
	}
	if !scope.IsTenant() {
		return "", &KeyError{detail: "source policies and runs are tenant-owned; the platform scope has no partition here"}
	}
	return scope.String(), nil // TENANT#<tenantId>
}

// PolicyPartitionKey is the base-table partition for a tenant.
func PolicyPartitionKey(scope sk.DataScope) (string, error) { return tenantToken(scope) }

// PolicySortKey is the sort key for one policy.
func PolicySortKey(id domain.SourcePolicyId) (string, error) {
	if id.IsZero() {
		return "", &KeyError{detail: "a policy sort key needs a policy id"}
	}
	return policyPrefix + id.String(), nil
}

// RunSortKey is the sort key for one run.
func RunSortKey(id domain.RunId) (string, error) {
	if id.IsZero() {
		return "", &KeyError{detail: "a run sort key needs a run id"}
	}
	return runPrefix + id.String(), nil
}

// ReceiptPartitionKey is the partition holding one run's receipts. It is still
// tenant-leading: a run's evidence belongs to the tenant that collected it.
func ReceiptPartitionKey(scope sk.DataScope, run domain.RunId) (string, error) {
	token, err := tenantToken(scope)
	if err != nil {
		return "", err
	}
	if run.IsZero() {
		return "", &KeyError{detail: "a receipt partition needs a run id"}
	}
	return token + "#" + runPrefix + run.String(), nil
}

// ReceiptSortKey is the sort key for one receipt.
func ReceiptSortKey(id domain.RawItemId) (string, error) {
	if id.IsZero() {
		return "", &KeyError{detail: "a receipt sort key needs a raw item id"}
	}
	return itemPrefix + id.String(), nil
}

// OutboxPartitionKey is the outbox partition for a scope. It is tenant-leading
// too: a relay reads one tenant's pending facts at a time, and an application
// batch never mixes scopes.
func OutboxPartitionKey(scope sk.DataScope) (string, error) {
	if err := scope.Validate(); err != nil {
		return "", ErrUnscoped
	}
	// Platform facts have their own outbox partition rather than borrowing a
	// tenant's, because they are not any tenant's to replay.
	if scope.IsPlatform() {
		return platformSources + outboxSuffix, nil
	}
	token, err := tenantToken(scope)
	if err != nil {
		return "", err
	}
	return token + outboxSuffix, nil
}

// OutboxSortKey orders a scope's pending facts. The sequence is zero-padded so
// lexical order is chronological order.
func OutboxSortKey(sequence uint64, eventName string) (string, error) {
	if eventName == "" {
		return "", &KeyError{detail: "an outbox sort key needs an event name"}
	}
	return fmt.Sprintf("SEQ#%020d#%s", sequence, eventName), nil
}

// DefinitionPartitionKey is the platform partition for source definitions.
func DefinitionPartitionKey(scope sk.DataScope) (string, error) {
	if err := scope.Validate(); err != nil {
		return "", ErrUnscoped
	}
	if !scope.IsPlatform() {
		return "", &KeyError{detail: "a platform source definition is platform-owned; a tenant has no partition for one"}
	}
	return platformSources, nil
}

// DefinitionSortKey is the sort key for one definition.
func DefinitionSortKey(id domain.PlatformSourceDefinitionId) (string, error) {
	if id.IsZero() {
		return "", &KeyError{detail: "a definition sort key needs a definition id"}
	}
	return definitionPrefix + id.String(), nil
}
