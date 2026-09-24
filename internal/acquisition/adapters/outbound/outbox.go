package outbound

import (
	"fmt"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The legacy outbox keys. They predate ADR-0003's grammar and are the only
// hand-built keys left in this context. The key-literal rule's pendingMigration
// list exempts this one file until data key design slice DKP-13 co-locates each
// fact in its aggregate's partition as OUTBOX#V#<020d version>#<03d ordinal>,
// for the tenant and the platform outboxes separately.
//
//	tenant outbox   PK = TENANT#<tenantId>#OUTBOX     SK = SEQ#<020d>#<eventName>
//	platform outbox PK = PLATFORM#SOURCE#OUTBOX       SK = SEQ#<020d>#<eventName>
//
// Outbox rows therefore carry no inventory attribute yet: keygrammar derives
// one only from a base key it rendered, and DKP-13 is what renders these.
const (
	outboxSuffix         = "#OUTBOX"
	platformOutbox       = "PLATFORM#SOURCE#OUTBOX"
	outboxSchemaVersion  = 1
	outboxSequenceFormat = "SEQ#%020d#%s"
)

// OutboxPartitionKey is the outbox partition for a scope. A relay reads one
// scope's pending facts at a time, and an application batch never mixes
// scopes.
func OutboxPartitionKey(scope sk.DataScope) (string, error) {
	if scope.Validate() != nil {
		return "", ErrUnscoped
	}
	// Platform facts have their own outbox partition rather than borrowing a
	// tenant's, because they are not any tenant's to replay.
	if scope.IsPlatform() {
		return platformOutbox, nil
	}
	return scope.String() + outboxSuffix, nil // TENANT#<tenantId>#OUTBOX
}

// OutboxSortKey orders a scope's pending facts. The sequence is zero-padded so
// lexical order is chronological order.
func OutboxSortKey(sequence uint64, eventName string) (string, error) {
	if eventName == "" {
		return "", &KeyError{detail: "an outbox sort key needs an event name"}
	}
	return fmt.Sprintf(outboxSequenceFormat, sequence, eventName), nil
}
