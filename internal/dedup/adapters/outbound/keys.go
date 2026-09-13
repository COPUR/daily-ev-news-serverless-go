// Package outbound implements the Duplicate resolution application ports:
// persistence records, key construction, mapping, and the transactional outbox.
//
// Everything about storage lives here. The domain has no tags and no knowledge
// of a table; the application has no knowledge of a key.
package outbound

import (
	"fmt"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The single-table layout. Every partition is tenant-leading: the tenant is
// part of the identity of the row, so a query that forgets the scope cannot be
// written — it has nothing to build a key from.
//
//	runs       PK = TENANT#<tenantId>#DEDUP  SK = RUN#<runId>
//	clusters   PK = TENANT#<tenantId>#DEDUP  SK = CLUSTER#<clusterId>
//	members    PK = TENANT#<tenantId>#DEDUP  SK = MEMBER#<articleId>
//	proposals  PK = TENANT#<tenantId>#DEDUP  SK = PROPOSAL#<proposalId>
//	outbox     PK = TENANT#<tenantId>#DEDUP#OUTBOX  SK = SEQ#<020d>#<eventName>
//
// The member row is what makes "an article is in at most one cluster" a storage
// fact rather than a hope: a second cluster claiming the same article collides
// on a key that already exists.
const (
	contextPrefix  = "#DEDUP"
	runPrefix      = "RUN#"
	clusterPrefix  = "CLUSTER#"
	memberPrefix   = "MEMBER#"
	proposalPrefix = "PROPOSAL#"
	outboxPrefix   = "#OUTBOX"
	schemaVersion  = 1
)

// ErrUnscoped is returned by every key builder when it is handed a scope nobody
// set. It exists so a missing scope surfaces as a refusal at the storage edge
// rather than as a key that happens to look plausible.
var ErrUnscoped = &KeyError{detail: "no usable data scope was supplied to a key builder"}

// KeyError is a typed key-construction failure.
type KeyError struct{ detail string }

func (e *KeyError) Error() string { return "dedup_key_unscoped: " + e.detail }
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
		return "", &KeyError{detail: "duplicate decisions are tenant-owned; the platform scope has no dedup partition"}
	}
	return scope.String() + contextPrefix, nil
}

// PartitionKey is the partition every dedup row of one tenant shares.
func PartitionKey(scope sk.DataScope) (string, error) { return scopeToken(scope) }

// RunSortKey is the sort key for one pass.
func RunSortKey(id domain.RunId) (string, error) {
	if id.IsZero() {
		return "", &KeyError{detail: "a run sort key needs a run id"}
	}
	return runPrefix + id.String(), nil
}

// ClusterSortKey is the sort key for one recorded decision.
func ClusterSortKey(id domain.ClusterId) (string, error) {
	if id.IsZero() {
		return "", &KeyError{detail: "a cluster sort key needs a cluster id"}
	}
	return clusterPrefix + id.String(), nil
}

// MemberSortKey is the sort key that reserves an article for one cluster.
func MemberSortKey(articleId string) (string, error) {
	if err := sk.ValidateOpaqueId("art", articleId); err != nil {
		return "", &KeyError{detail: "a member sort key needs an article id"}
	}
	return memberPrefix + articleId, nil
}

// ProposalSortKey is the sort key for one open question.
func ProposalSortKey(id domain.ClusterId) (string, error) {
	if id.IsZero() {
		return "", &KeyError{detail: "a proposal sort key needs a proposal id"}
	}
	return proposalPrefix + id.String(), nil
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
