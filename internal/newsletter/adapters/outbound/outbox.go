package outbound

import (
	"fmt"
	"sort"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The outbox keeps its legacy form until data key design slice DKP-15, which
// moves it into the document's own partition as
// OUTBOX#V#<020d aggregateVersion>#<03d ordinal> (ADR-0003 clause 11.5,
// ADR-0004 clause 5) and removes the process-local sequence below. It is the
// one place in this package that still spells a key by hand, and
// tools/config/architecture-boundaries.json names this file, and only this
// file, as pending that migration.
//
//	outbox  PK = TENANT#<tenantId>#NEWSLETTER#OUTBOX  SK = SEQ#<020d>#<eventName>
//
// The partition has the shape of a document partition whose id is OUTBOX. No
// document can have that id, because a NewsletterId is an nws_ identifier, but
// a key condition written on the document prefix would also match it; that is
// one more reason the form is temporary.
const (
	contextPrefix = "#NEWSLETTER"
	outboxPrefix  = "#OUTBOX"
)

// OutboxRecord is one fact awaiting relay, committed with the change that made
// it true.
type OutboxRecord struct {
	SchemaVersion int
	TenantId      string
	Sequence      uint64
	EventName     string
	AggregateType string
	AggregateId   string
	Version       uint64
	OccurredAt    time.Time
	Event         domain.Event
}

// OutboxPartitionKey is the outbox partition for a scope. The outbox is
// tenant-leading too: a relay reads one tenant's pending facts at a time, and
// an application batch never mixes scopes.
func OutboxPartitionKey(scope sk.DataScope) (string, error) {
	if err := scope.Validate(); err != nil {
		return "", ErrUnscoped
	}
	if !scope.IsTenant() {
		return "", &KeyError{detail: "newsletters are tenant-owned; the platform scope has no newsletter outbox"}
	}
	return scope.String() + contextPrefix + outboxPrefix, nil
}

// OutboxSortKey orders a scope's pending facts. The sequence is zero-padded so
// lexical order is chronological order.
func OutboxSortKey(sequence uint64, eventName string) (string, error) {
	if eventName == "" {
		return "", &KeyError{detail: "an outbox sort key needs an event name"}
	}
	return fmt.Sprintf("SEQ#%020d#%s", sequence, eventName), nil
}

// stageOutbox renders one write per fact without writing any, so a fact that
// belongs to another scope refuses the whole transaction rather than leaving
// the facts before it behind. The caller holds the lock and, once the
// transaction commits, advances the sequence to the value returned.
func (s *Store) stageOutbox(scope sk.DataScope, events []domain.Event) ([]write, uint64, error) {
	pk, err := OutboxPartitionKey(scope)
	if err != nil {
		return nil, 0, err
	}
	tenant, err := tenantOf(scope)
	if err != nil {
		return nil, 0, err
	}
	sequence := s.sequence
	writes := make([]write, 0, len(events))
	for _, e := range events {
		if !e.Scope().Equal(scope) {
			return nil, 0, &KeyError{detail: "a fact belonging to another scope cannot be written to this outbox"}
		}
		sequence++
		sortKey, err := OutboxSortKey(sequence, e.EventName())
		if err != nil {
			return nil, 0, err
		}
		record := OutboxRecord{
			SchemaVersion: outboxSchemaVersion, TenantId: tenant, Sequence: sequence,
			EventName: e.EventName(), AggregateType: e.AggregateType(), AggregateId: e.AggregateId(),
			Version: e.AggregateVersion(), OccurredAt: e.OccurredAt(), Event: e,
		}
		writes = append(writes, write{
			key: rowKey(pk, sortKey), row: row{pk: pk, sk: sortKey, kind: kindOutbox, outbox: &record}, absent: true,
		})
	}
	return writes, sequence, nil
}

// PendingFacts returns one scope's outbox in sequence order. A relay reads one
// tenant at a time; it cannot ask for everyone's.
func (s *Store) PendingFacts(scope sk.DataScope) ([]OutboxRecord, error) {
	pk, err := OutboxPartitionKey(scope)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]OutboxRecord, 0)
	for _, r := range s.rows {
		if r.outbox != nil && r.pk == pk {
			s.reads[r.kind]++
			out = append(out, *r.outbox)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Sequence < out[j].Sequence })
	return out, nil
}
