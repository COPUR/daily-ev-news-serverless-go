package outbound

import (
	"fmt"
	"sort"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

// The legacy outbox. This file is the one place in the context that still
// spells a key by hand, and tools/config/architecture-boundaries.json names it
// as the pending key-literal migration of slice DKP-11:
//
//	outbox  PK = TENANT#<tenantId>#WORKFLOW#OUTBOX  SK = SEQ#<020d>#<eventName>
//
// DKP-11 moves these rows into the run's own partition as
// OUTBOX#V#<020d aggregateVersion>#<03d ordinal> (ADR-0003 clause 11.5), drops
// the adapter-held sequence counter, gives each row its inventory attribute,
// and stages every event before writing any: today appendOutbox writes the
// earlier events before it checks a later one's scope, so a refused batch can
// leave a partial outbox (DKB-07). Until then outbox rows carry no inventory
// attribute, because keygrammar.InventoryEntry takes only a key keygrammar
// rendered.
const (
	contextPrefix = "#WORKFLOW"
	outboxPrefix  = "#OUTBOX"
	outboxSchema  = 1
)

func scopeToken(scope sk.DataScope) (string, error) {
	if err := scope.Validate(); err != nil {
		return "", ErrUnscoped
	}
	if !scope.IsTenant() {
		return "", &KeyError{detail: "pipeline runs are tenant-owned; the platform scope has no workflow partition"}
	}
	return scope.String() + contextPrefix, nil
}

// OutboxPartitionKey is the outbox partition for a scope.
func OutboxPartitionKey(scope sk.DataScope) (string, error) {
	token, err := scopeToken(scope)
	if err != nil {
		return "", err
	}
	return token + outboxPrefix, nil
}

// OutboxSortKey orders a scope's pending facts, zero-padded so lexical order is
// chronological order.
func OutboxSortKey(sequence uint64, eventName string) (string, error) {
	if eventName == "" {
		return "", &KeyError{detail: "an outbox sort key needs an event name"}
	}
	return fmt.Sprintf("SEQ#%020d#%s", sequence, eventName), nil
}

// OutboxRecord is one fact awaiting relay, committed with the change that made
// it true.
//
// Event is the domain event the row announces, carried in memory only. A durable
// outbox stores the rendered envelope and payload at commit time instead; that
// belongs with the storage adapter (ADR-0003/0004, ADR-0026).
type OutboxRecord struct {
	Event         domain.Event
	SchemaVersion int
	TenantId      string
	Sequence      uint64
	EventName     string
	AggregateId   string
	Version       uint64
	OccurredAt    time.Time
}

// appendOutbox writes the facts in the same critical section as the aggregate.
// The caller holds the lock.
func (s *Store) appendOutbox(scope sk.DataScope, events []domain.Event) error {
	pk, err := OutboxPartitionKey(scope)
	if err != nil {
		return err
	}
	tenant, err := tenantOf(scope)
	if err != nil {
		return err
	}
	for _, e := range events {
		if !e.Scope().Equal(scope) {
			return &KeyError{detail: "a fact belonging to another scope cannot be written to this outbox"}
		}
		s.sequence++
		sortKey, err := OutboxSortKey(s.sequence, e.EventName())
		if err != nil {
			return err
		}
		record := OutboxRecord{
			Event: e, SchemaVersion: outboxSchema, TenantId: tenant, Sequence: s.sequence,
			EventName: e.EventName(), AggregateId: e.AggregateId(),
			Version: e.AggregateVersion(), OccurredAt: e.OccurredAt(),
		}
		s.items[itemKey(pk, sortKey)] = item{pk: pk, sk: sortKey, outbox: &record}
	}
	return nil
}

// PendingFacts returns one scope's outbox in sequence order.
func (s *Store) PendingFacts(scope sk.DataScope) ([]OutboxRecord, error) {
	pk, err := OutboxPartitionKey(scope)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]OutboxRecord, 0)
	for _, it := range s.items {
		if it.pk == pk && it.outbox != nil {
			out = append(out, *it.outbox)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Sequence < out[j].Sequence })
	return out, nil
}
