package outbound

import (
	"fmt"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The legacy outbox layout, kept unchanged by DKP-02 and replaced by DKP-10:
//
//	outbox  PK = TENANT#<tenantId>#OUTBOX  SK = SEQ#<020d>#<eventName>
//
// It predates internal/platform/keygrammar: it renders its partition from
// DataScope.String and a process-local sequence counter, which ADR-0003 clause
// 11.5 replaces with OUTBOX#V#<020d aggregateVersion>#<03d ordinal> in the
// article's own partition. This file is the only one in the package that still
// spells a key by hand, and the architecture-boundaries keyLiterals
// pendingMigration entry names it alone; DKP-10 deletes both.
const (
	outboxPrefix        = "#OUTBOX"
	outboxSchemaVersion = 1
)

func scopeToken(scope sk.DataScope) (string, error) {
	if err := requireTenant(scope); err != nil {
		return "", err
	}
	return scope.String(), nil // TENANT#<tenantId>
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
