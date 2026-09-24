package outbound

import (
	"fmt"
	"sort"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// This file is the legacy outbox, and the only place in the context that still
// spells a key by hand. It stays as it was on purpose: data key design slice
// DKP-12 (backlog DKB-07) moves it into the aggregate's own partition as
// OUTBOX#V#<020d aggregateVersion>#<03d ordinal>, drops the adapter-held
// sequence counter, and carries the inventory attribute its rows then need.
// Until then tools/config/architecture-boundaries.json exempts this one file
// from the key-literal rule, naming DKP-12.
//
//	outbox    PK = TENANT#<tenantId>#CATALOG#OUTBOX   SK = SEQ#<020d>#<eventName>
const (
	contextPrefix = "#CATALOG"
	outboxPrefix  = "#OUTBOX"
)

func scopeToken(scope sk.DataScope) (string, error) {
	if err := scope.Validate(); err != nil {
		return "", ErrUnscoped
	}
	if !scope.IsTenant() {
		return "", newKeyError("a product catalogue is tenant-owned; the platform scope has no catalogue partition")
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
		return "", newKeyError("an outbox sort key needs an event name")
	}
	return fmt.Sprintf("SEQ#%020d#%s", sequence, eventName), nil
}

// OutboxRecord is one fact awaiting relay, written with the change that made
// it true.
//
// Event is carried in memory only. A durable outbox stores the rendered
// envelope at write time instead; that belongs with the storage adapter
// (ADR-0003/0004, ADR-0026).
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

type outboxRow struct {
	pk, sk string
	record OutboxRecord
}

// stageOutbox renders every fact of one write before anything is stored, so a
// fact of another scope refuses the whole write rather than leaving part of it
// behind. The caller holds the lock and applies the rows with applyOutbox
// after every other condition of the write has passed.
func (s *Store) stageOutbox(scope sk.DataScope, events []domain.Event) ([]outboxRow, error) {
	pk, err := OutboxPartitionKey(scope)
	if err != nil {
		return nil, err
	}
	tenant, err := tenantOf(scope)
	if err != nil {
		return nil, err
	}
	rows := make([]outboxRow, 0, len(events))
	for i, e := range events {
		if !e.Scope().Equal(scope) {
			return nil, newKeyError("a fact belonging to another scope cannot be written to this outbox")
		}
		sequence := s.sequence + uint64(i) + 1
		sortKey, err := OutboxSortKey(sequence, e.EventName())
		if err != nil {
			return nil, err
		}
		rows = append(rows, outboxRow{pk: pk, sk: sortKey, record: OutboxRecord{
			Event: e, SchemaVersion: schemaVersion, TenantId: tenant, Sequence: sequence,
			EventName: e.EventName(), AggregateId: e.AggregateId(),
			Version: e.AggregateVersion(), OccurredAt: e.OccurredAt(),
		}})
	}
	return rows, nil
}

// applyOutbox stores staged rows. The caller holds the lock.
func (s *Store) applyOutbox(rows []outboxRow) {
	for _, r := range rows {
		s.outbox[rowKey(r.pk, r.sk)] = r
		s.sequence = r.record.Sequence
	}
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
	for _, r := range s.outbox {
		if r.pk == pk {
			out = append(out, r.record)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Sequence < out[j].Sequence })
	return out, nil
}
