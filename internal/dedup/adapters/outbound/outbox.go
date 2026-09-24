package outbound

import (
	"fmt"
	"sort"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The outbox keeps the shape it had before the re-key, and this file is the
// only one in the package that still spells a key by hand:
//
//	outbox  PK = TENANT#<tenantId>#DEDUP#OUTBOX  SK = SEQ#<020d>#<eventName>
//
// It is left alone on purpose. Slice DKP-14 of the data key design plan
// (backlog DKB-07) moves it into the aggregate's own partition as
// OUTBOX#V#<020d aggregateVersion>#<03d ordinal> with the ADR-0004 clause 5
// sparse pending-index attributes, and removes the process-local sequence
// counter below. Until then the rows here carry no inventory attribute either
// (ADR-0003 clause 11.7): they are the one tenant-owned item a Tenant A
// inventory read does not list, and DKP-14 closes that gap by construction,
// because a co-located outbox row is built from the aggregate's own key.
// tools/config/architecture-boundaries.json names this file as Duplicate
// resolution's only remaining key-literal exemption.
const (
	legacyContextSegment = "#DEDUP"
	legacyOutboxSegment  = "#OUTBOX"
	legacyOutboxSortKey  = "SEQ#%020d#%s"
)

// legacyScopeToken renders the scope's legacy partition token, refusing
// anything unset and the platform scope.
func legacyScopeToken(scope sk.DataScope) (string, error) {
	if err := scope.Validate(); err != nil {
		return "", ErrUnscoped
	}
	if !scope.IsTenant() {
		return "", refuseKey("duplicate decisions are tenant-owned; the platform scope has no dedup outbox")
	}
	return scope.String() + legacyContextSegment, nil
}

// OutboxPartitionKey is the outbox partition for a scope. The outbox is
// tenant-leading too: a relay reads one tenant's pending facts at a time, and
// an application batch never mixes scopes.
func OutboxPartitionKey(scope sk.DataScope) (string, error) {
	token, err := legacyScopeToken(scope)
	if err != nil {
		return "", err
	}
	return token + legacyOutboxSegment, nil
}

// OutboxSortKey orders a scope's pending facts. The sequence is zero-padded so
// lexical order is chronological order.
func OutboxSortKey(sequence uint64, eventName string) (string, error) {
	if eventName == "" {
		return "", refuseKey("an outbox sort key needs an event name")
	}
	return fmt.Sprintf(legacyOutboxSortKey, sequence, eventName), nil
}

// stageOutbox builds the outbox writes for a commit without touching the
// store, numbering them after the last sequence applied. A fact from another
// scope refuses the whole commit before any item lands. The caller holds the
// lock and applies the writes in the same transaction as the aggregate's,
// which is what "committed with the decision" means here.
func (s *Store) stageOutbox(scope sk.DataScope, events []domain.Event) ([]write, error) {
	pk, err := OutboxPartitionKey(scope)
	if err != nil {
		return nil, err
	}
	tenant, err := tenantOf(scope)
	if err != nil {
		return nil, err
	}
	staged := make([]write, 0, len(events))
	sequence := s.sequence
	for _, e := range events {
		if !e.Scope().Equal(scope) {
			return nil, refuseKey("a fact belonging to another scope cannot be written to this outbox")
		}
		sequence++
		sortKey, err := OutboxSortKey(sequence, e.EventName())
		if err != nil {
			return nil, err
		}
		record := OutboxRecord{
			SchemaVersion: schemaVersion, TenantId: tenant, Sequence: sequence,
			EventName: e.EventName(), AggregateType: e.AggregateType(), AggregateId: e.AggregateId(),
			Version: e.AggregateVersion(), OccurredAt: e.OccurredAt(), Event: e,
		}
		staged = append(staged, put(item{pk: pk, sk: sortKey, scope: scope, outbox: &record}, mustNotExist("outbox row")))
	}
	return staged, nil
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
	for _, found := range s.queryBase(pk) {
		if found.outbox != nil {
			out = append(out, *found.outbox)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Sequence < out[j].Sequence })
	return out, nil
}
