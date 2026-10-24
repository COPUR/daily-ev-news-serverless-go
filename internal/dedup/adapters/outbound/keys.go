// Package outbound implements the Duplicate resolution application ports:
// persistence records, key construction, mapping, and the transactional outbox.
//
// Everything about storage lives here. The domain has no tags and no knowledge
// of a table; the application has no knowledge of a key.
package outbound

import (
	"errors"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The table layout (ADR-0003 clause 2 as amended 2026-09-24, option A of the
// data key design plan, slice DKP-06). The base-table partition is the
// aggregate, never the tenant: one tenant's writes spread over as many
// partitions as it has aggregates, and a tenant-wide listing is a named query
// on a tenant-leading index rather than a walk of one partition. Every key is
// rendered by internal/platform/keygrammar from the scope and a typed
// identity, so the tenant is part of the identity of every row and a key
// cannot be built without one.
//
//	run          PK = TENANT#<t>#RUN#<runId>                SK = META
//	cluster      PK = TENANT#<t>#CLUSTER#<clusterId>        SK = META
//	reservation  PK = TENANT#<t>#MEMBER#<articleId>         SK = META
//	proposal     PK = TENANT#<t>#PROPOSAL#<proposalId>      SK = META
//	pointer      PK = TENANT#<t>#ARTICLE#<articleId>        SK = META
//	candidate    PK = TENANT#<t>#ARTICLE#<articleId>        SK = CANDIDATE#<020d revision>
//
// Listing index (one overloaded tenant-leading GSI, INCLUDE projection of
// the attributes each listing returns, ADR-0003 clauses 3 and 11.3):
//
//	candidates   GSI1PK = TENANT#<t>#CANDIDATES#<bucket>    GSI1SK = LEARNED#<keyTime>#ARTICLE#<articleId>
//	clusters     GSI1PK = TENANT#<t>#CLUSTERS#<bucket>      GSI1SK = CLUSTER#<clusterId>
//	proposals    GSI1PK = TENANT#<t>#PROPOSALS#<bucket>     GSI1SK = PROPOSAL#<proposalId>
//
// Inventory index (ADR-0003 clauses 9 and 11.7), on every item above:
//
//	INVPK = TENANT#<t>#INVENTORY#<bucket>   INVSK = <TYPE>#<id>#<PK>#<SK>
//
// Outbox rows are children of the aggregate partition they announce, and
// inbox claims are partitions of their own (slice DKP-14):
//
//	outbox row   PK = <the run, cluster or proposal partition>   SK = OUTBOX#V#<020d version>#<03d ordinal>
//	inbox claim  PK = TENANT#<t>#INBOX#DEDUP_PROJECTOR#FACT#<messageId>   SK = META
//
// The worker-only pending outbox index that routes a relay to the rows that
// carry a message is described in outbox.go.
//
// The reservation is what makes "an article is in at most one cluster" a
// storage fact rather than a hope. It is a uniqueness item: its partition is
// the unique value, the article, with SK=META, and a second cluster claiming
// the same article collides on a key that already exists. It is not a child
// of the cluster (clause 11.1's child items are an aggregate's history, and a
// key under the cluster would differ per cluster and so enforce nothing), and
// it is not an item in the article partition either, because that partition
// is the candidate projection's, written by another writer on another path.
//
// The pointer is what lets Offer find an article's current candidate by exact
// key (backlog DKB-10): SK=META in the article partition names the revision
// whose CANDIDATE# child is current. Offer reads it, and a newer revision
// replaces the pointer and the child in one transaction conditioned on the
// revision the pointer held.
const (
	runType      keygrammar.AggregateType = "RUN"
	clusterType  keygrammar.AggregateType = "CLUSTER"
	memberType   keygrammar.AggregateType = "MEMBER"
	proposalType keygrammar.AggregateType = "PROPOSAL"
	articleType  keygrammar.AggregateType = "ARTICLE"

	candidateLabel keygrammar.Label = "CANDIDATE"
	learnedLabel   keygrammar.Label = "LEARNED"
	articleLabel   keygrammar.Label = "ARTICLE"
	clusterLabel   keygrammar.Label = "CLUSTER"
	proposalLabel  keygrammar.Label = "PROPOSAL"

	candidatesQuery keygrammar.Query = "CANDIDATES"
	clustersQuery   keygrammar.Query = "CLUSTERS"
	proposalsQuery  keygrammar.Query = "PROPOSALS"

	// bucketScheme is the fixed bucket scheme this table's listing and
	// inventory keys are written under (ADR-0003 clause 11.6). Its count is
	// one; the segment is present so that a later count is a new scheme, not
	// a new key shape.
	bucketScheme = keygrammar.BucketSchemeV1

	schemaVersion = 1
)

// ErrUnscoped is returned by every key builder when it is handed a scope nobody
// set, or the platform scope. It exists so a missing scope surfaces as a
// refusal at the storage edge rather than as a key that happens to look
// plausible.
var ErrUnscoped = &KeyError{detail: "no usable data scope was supplied to a key builder"}

// KeyError is a typed key-construction failure. When the key grammar refused
// the input, the grammar's own error is wrapped, so a caller may also match
// keygrammar.ErrScopeWrong and its siblings.
type KeyError struct {
	detail string
	cause  error
}

func (e *KeyError) Error() string { return "dedup_key_unscoped: " + e.detail }

// Is matches any KeyError, so errors.Is(err, ErrUnscoped) holds for every key
// refusal this package makes.
func (e *KeyError) Is(target error) bool {
	_, ok := target.(*KeyError)
	return ok
}

// CauseCode and CauseDetail let a log line name a key refusal by its code and
// detail (httpjson.Coded, N-67). KeyError is declared here, in adapters/outbound,
// where no inbound adapter's typedCause can name it. The code is the one Error()
// leads with, and the detail is written at each construction site from constants.
func (e *KeyError) CauseCode() string   { return "dedup_key_unscoped" }
func (e *KeyError) CauseDetail() string { return e.detail }

// Unwrap yields the key grammar's error, if it was the one that refused.
func (e *KeyError) Unwrap() error { return e.cause }

func refuseKey(detail string) *KeyError { return &KeyError{detail: detail} }

// keyError wraps a key grammar refusal. The grammar's detail never repeats
// the input, so neither does this one.
func keyError(what string, err error) error {
	if err == nil {
		return nil
	}
	var existing *KeyError
	if errors.As(err, &existing) {
		return err
	}
	return &KeyError{detail: "a " + what + " key could not be built: " + err.Error(), cause: err}
}

// RunKey is the partition of one pass.
func RunKey(scope sk.DataScope, id domain.RunId) (keygrammar.PartitionKey, error) {
	if id.IsZero() {
		return keygrammar.PartitionKey{}, refuseKey("a run key needs a run id")
	}
	pk, err := keygrammar.TenantPartition(scope, runType, id)
	return pk, keyError("run", err)
}

// ClusterKey is the partition of one recorded decision.
func ClusterKey(scope sk.DataScope, id domain.ClusterId) (keygrammar.PartitionKey, error) {
	if id.IsZero() {
		return keygrammar.PartitionKey{}, refuseKey("a cluster key needs a cluster id")
	}
	pk, err := keygrammar.TenantPartition(scope, clusterType, id)
	return pk, keyError("cluster", err)
}

// ProposalKey is the partition of one open question.
func ProposalKey(scope sk.DataScope, id domain.ClusterId) (keygrammar.PartitionKey, error) {
	if id.IsZero() {
		return keygrammar.PartitionKey{}, refuseKey("a proposal key needs a proposal id")
	}
	pk, err := keygrammar.TenantPartition(scope, proposalType, id)
	return pk, keyError("proposal", err)
}

// MemberKey is the uniqueness partition that reserves an article for one
// cluster.
func MemberKey(scope sk.DataScope, articleId string) (keygrammar.PartitionKey, error) {
	id, err := articleIdentity(articleId, "member")
	if err != nil {
		return keygrammar.PartitionKey{}, err
	}
	pk, err := keygrammar.TenantPartition(scope, memberType, id)
	return pk, keyError("member", err)
}

// ArticleKey is the partition holding an article's candidate pointer and its
// current candidate.
func ArticleKey(scope sk.DataScope, articleId string) (keygrammar.PartitionKey, error) {
	id, err := articleIdentity(articleId, "article")
	if err != nil {
		return keygrammar.PartitionKey{}, err
	}
	pk, err := keygrammar.TenantPartition(scope, articleType, id)
	return pk, keyError("article", err)
}

// CandidateSortKey is the child item holding one revision's candidate,
// CANDIDATE#<020d revision> (ADR-0003 clause 11.1's child form).
func CandidateSortKey(revision uint64) (keygrammar.SortKey, error) {
	if revision == 0 {
		return keygrammar.SortKey{}, refuseKey("a candidate key needs the revision it records")
	}
	key, err := keygrammar.ChildSortKey(candidateLabel, revision)
	return key, keyError("candidate", err)
}

// CandidateIndexSortKey orders a tenant's candidates oldest first:
// LEARNED#<keyTime>#ARTICLE#<articleId>. The time is the moment this platform
// learned of the article, in the fixed-width key time of ADR-0003 clause 11.4,
// and the article id breaks a tie. It is byte for byte the order the pool was
// read in before the re-key, so a pass reads the same candidates it did: the
// oldest-500 question (backlog DKB-10) is ADR-0024's to answer, not this
// layout's.
func CandidateIndexSortKey(candidate domain.Candidate) (keygrammar.SortKey, error) {
	if candidate.Ref().IsZero() {
		return keygrammar.SortKey{}, refuseKey("a candidate sort key needs an article")
	}
	id, err := articleIdentity(candidate.Ref().Id(), "candidate")
	if err != nil {
		return keygrammar.SortKey{}, err
	}
	key, err := keygrammar.SortKeyOf(
		keygrammar.TimePart(learnedLabel, candidate.PublishedAt()),
		keygrammar.IdPart(articleLabel, id),
	)
	return key, keyError("candidate listing", err)
}

// ClusterIndexSortKey orders a tenant's clusters by id in the listing index.
func ClusterIndexSortKey(id domain.ClusterId) (keygrammar.SortKey, error) {
	if id.IsZero() {
		return keygrammar.SortKey{}, refuseKey("a cluster listing key needs a cluster id")
	}
	key, err := keygrammar.SortKeyOf(keygrammar.IdPart(clusterLabel, id))
	return key, keyError("cluster listing", err)
}

// ProposalIndexSortKey orders a tenant's proposals by id in the listing index.
func ProposalIndexSortKey(id domain.ClusterId) (keygrammar.SortKey, error) {
	if id.IsZero() {
		return keygrammar.SortKey{}, refuseKey("a proposal listing key needs a proposal id")
	}
	key, err := keygrammar.SortKeyOf(keygrammar.IdPart(proposalLabel, id))
	return key, keyError("proposal listing", err)
}

// listingPartition is the listing-index partition an item of base partition
// pk is filed under: the named query's tenant-leading partition, in the
// bucket the scheme assigns that aggregate.
func listingPartition(scope sk.DataScope, query keygrammar.Query, pk keygrammar.PartitionKey) (keygrammar.IndexKey, error) {
	bucket, err := bucketScheme.BucketFor(pk)
	if err != nil {
		return keygrammar.IndexKey{}, keyError("listing", err)
	}
	key, err := keygrammar.TenantIndexPartition(scope, query, bucket)
	return key, keyError("listing", err)
}

// listingPartitions is every partition of one named listing, one per bucket,
// in bucket order. A read merges them by sort key.
func listingPartitions(scope sk.DataScope, query keygrammar.Query) ([]string, error) {
	buckets, err := bucketScheme.Buckets()
	if err != nil {
		return nil, keyError("listing", err)
	}
	out := make([]string, 0, len(buckets))
	for _, bucket := range buckets {
		key, err := keygrammar.TenantIndexPartition(scope, query, bucket)
		if err != nil {
			return nil, keyError("listing", err)
		}
		out = append(out, key.String())
	}
	return out, nil
}

// inventoryPartitions is every value of the clause 9 inventory index for one
// tenant. Restore, export and offboarding read all of them.
func inventoryPartitions(scope sk.DataScope) ([]string, error) {
	buckets, err := bucketScheme.Buckets()
	if err != nil {
		return nil, keyError("inventory", err)
	}
	out := make([]string, 0, len(buckets))
	for _, bucket := range buckets {
		key, err := keygrammar.InventoryPartition(scope, bucket)
		if err != nil {
			return nil, keyError("inventory", err)
		}
		out = append(out, key.String())
	}
	return out, nil
}

// articleIdentity validates an article id in the opaque grammar before it
// becomes a key segment.
func articleIdentity(articleId, what string) (keygrammar.Id, error) {
	if err := sk.ValidateOpaqueId("art", articleId); err != nil {
		return keygrammar.Id{}, refuseKey("a " + what + " key needs an article id")
	}
	id, err := keygrammar.ParseId(articleId)
	if err != nil {
		return keygrammar.Id{}, keyError(what, err)
	}
	return id, nil
}
