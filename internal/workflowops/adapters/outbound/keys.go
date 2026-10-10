package outbound

import (
	"encoding/base64"
	"errors"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

// The DATA-08 layout, rendered by internal/platform/keygrammar and never
// spelled here (ADR-0003 clause 2 as amended 2026-09-24; data key design plan
// slice DKP-07, backlog DKB-01 option A, DKB-08 record half, DKB-13).
//
//	run          PK = TENANT#<t>#PIPELINE_RUN#<runId>                 SK = META
//	idempotency  PK = TENANT#<t>#IDEMPOTENCY#START_RUN#<b64url(key)>  SK = META
//	runs index   GSI1PK = TENANT#<t>#RUNS#<bucket>   GSI1SK = STARTED#<KeyTime>#RUN#<runId>
//	inventory    INVPK = TENANT#<t>#INVENTORY#<bucket>   INVSK = <TYPE>#<id>#<PK>#<SK>
//	outbox       PK = TENANT#<t>#PIPELINE_RUN#<runId>  SK = OUTBOX#V#<020d version>#<03d ordinal>
//	             (outbox.go, DKP-11)
//
// The partition is the aggregate, never the tenant: one run is one partition,
// so a tenant with many runs spreads its writes rather than meeting one
// partition's ceiling as a tenant (clause 2, clause 10).
//
// A run has no history children. Its only collection is the attempts count per
// stage, bounded by count (the closed set of five stages) and by bytes (a stage
// token and a uint32 each), so it stays on META (clause 11.1). What happened to
// a run over time is its facts, which are the outbox rows beside META in the
// run partition, not a list on the item.
//
// The idempotency claim is its own partition under the Pool section 6 grammar,
// written in the run's transaction (clause 7). The operation segment keeps the
// key one caller sends to start a run from colliding with the same key sent
// to another command, should one ever take a key.
//
// Listing a tenant's runs is a named query answered by a tenant-leading GSI
// (clause 3), never by reading a tenant-wide base partition. Its sort key
// starts with the run's start time as a fixed-width KeyTime (clause 11.4). The
// start time never changes, so a run keeps its place while it moves and a
// cursor is never overtaken by the row it points at. The index projects the
// summary attributes the listing returns (clause 11.3): runId,
// idempotencyKey, state, stage, attempts, version. Its selectivity and skew
// estimates are WP-0.2 and WP-2.1 work (clause 5) and are not recorded here.
//
// Every fixed bucket segment is present with BucketSchemeV1, whose count is one
// (clause 11.6): no application sharding.
const (
	pipelineRunType   keygrammar.AggregateType = "PIPELINE_RUN"
	startRunOperation keygrammar.Operation     = "START_RUN"
	runsQuery         keygrammar.Query         = "RUNS"
	startedLabel      keygrammar.Label         = "STARTED"
	runLabel          keygrammar.Label         = "RUN"

	bucketScheme = keygrammar.BucketSchemeV1
)

// ErrUnscoped is matched by every key-construction failure in this package.
var ErrUnscoped = &KeyError{detail: "no usable data scope was supplied to a key builder"}

// KeyError is a typed key-construction failure. Its cause, when it has one,
// is the keygrammar error, so a caller may also match keygrammar's codes.
type KeyError struct {
	detail string
	cause  error
}

func (e *KeyError) Error() string { return "workflow_key_unscoped: " + e.detail }
func (e *KeyError) Is(target error) bool {
	_, ok := target.(*KeyError)
	return ok
}

// CauseCode and CauseDetail let a log line name a key refusal by its code and
// detail (httpjson.Coded, N-67). KeyError is declared here, in adapters/outbound,
// where no inbound adapter's typedCause can name it. The code is the one Error()
// leads with, and the detail is written at each construction site from constants.
func (e *KeyError) CauseCode() string   { return "workflow_key_unscoped" }
func (e *KeyError) CauseDetail() string { return e.detail }

func (e *KeyError) Unwrap() error { return e.cause }

func keyError(detail string, cause error) error {
	var existing *KeyError
	if errors.As(cause, &existing) {
		return cause
	}
	return &KeyError{detail: detail, cause: cause}
}

// RunPartitionKey is one run's aggregate partition,
// TENANT#<t>#PIPELINE_RUN#<runId>. It refuses the platform scope and an unset
// one: a pipeline run is tenant-owned.
func RunPartitionKey(scope sk.DataScope, id domain.RunId) (keygrammar.PartitionKey, error) {
	if id.IsZero() {
		return keygrammar.PartitionKey{}, &KeyError{detail: "a run partition needs a run id"}
	}
	pk, err := keygrammar.TenantPartition(scope, pipelineRunType, id)
	if err != nil {
		return keygrammar.PartitionKey{}, keyError("a run partition could not be built", err)
	}
	return pk, nil
}

// IdempotencyPartitionKey is the start-run claim for one key,
// TENANT#<t>#IDEMPOTENCY#START_RUN#<b64url(key)>.
//
// The key is rendered as unpadded base64url of its bytes. A domain key is
// printable ASCII up to 128 bytes and may contain '#', which no key segment
// may; base64url has no '#', is injective, and keeps the longest key at 171
// bytes, inside keygrammar's identifier bound. The key itself is stored
// verbatim on the item.
func IdempotencyPartitionKey(scope sk.DataScope, key domain.IdempotencyKey) (keygrammar.PartitionKey, error) {
	if key.IsZero() {
		return keygrammar.PartitionKey{}, &KeyError{detail: "an idempotency claim needs a key"}
	}
	segment, err := keygrammar.ParseId(base64.RawURLEncoding.EncodeToString([]byte(key.String())))
	if err != nil {
		return keygrammar.PartitionKey{}, keyError("an idempotency key could not be rendered as a key segment", err)
	}
	pk, err := keygrammar.TenantIdempotencyPartition(scope, startRunOperation, segment)
	if err != nil {
		return keygrammar.PartitionKey{}, keyError("an idempotency partition could not be built", err)
	}
	return pk, nil
}

// RunsIndexPartitionKey is one bucket of the runs listing,
// TENANT#<t>#RUNS#<bucket>.
func RunsIndexPartitionKey(scope sk.DataScope, bucket keygrammar.FixedBucket) (keygrammar.IndexKey, error) {
	pk, err := keygrammar.TenantIndexPartition(scope, runsQuery, bucket)
	if err != nil {
		return keygrammar.IndexKey{}, keyError("a runs index partition could not be built", err)
	}
	return pk, nil
}

// RunsIndexSortKey orders a run in the listing by when it started, then by id:
// STARTED#<KeyTime>#RUN#<runId>.
func RunsIndexSortKey(startedAt time.Time, id domain.RunId) (keygrammar.SortKey, error) {
	if id.IsZero() {
		return keygrammar.SortKey{}, &KeyError{detail: "a runs index sort key needs a run id"}
	}
	sortKey, err := keygrammar.SortKeyOf(keygrammar.TimePart(startedLabel, startedAt), keygrammar.IdPart(runLabel, id))
	if err != nil {
		return keygrammar.SortKey{}, keyError("a runs index sort key could not be built", err)
	}
	return sortKey, nil
}

// runsIndexEntry places a run in the listing: the bucket is the scheme's
// bucket for the run's own partition, so a run never moves between buckets.
func runsIndexEntry(scope sk.DataScope, pk keygrammar.PartitionKey, startedAt time.Time, id domain.RunId) (keygrammar.IndexKey, keygrammar.SortKey, error) {
	bucket, err := bucketScheme.BucketFor(pk)
	if err != nil {
		return keygrammar.IndexKey{}, keygrammar.SortKey{}, keyError("a run could not be placed in a bucket", err)
	}
	indexPK, err := RunsIndexPartitionKey(scope, bucket)
	if err != nil {
		return keygrammar.IndexKey{}, keygrammar.SortKey{}, err
	}
	indexSK, err := RunsIndexSortKey(startedAt, id)
	if err != nil {
		return keygrammar.IndexKey{}, keygrammar.SortKey{}, err
	}
	return indexPK, indexSK, nil
}

// inventoryEntry renders the clause 9 inventory attribute pair every
// tenant-owned item carries from its first write (clause 11.7).
func inventoryEntry(scope sk.DataScope, pk keygrammar.PartitionKey, sortKey keygrammar.SortKey) (keygrammar.IndexKey, keygrammar.SortKey, error) {
	invPK, invSK, err := keygrammar.InventoryEntry(scope, bucketScheme, pk, sortKey)
	if err != nil {
		return keygrammar.IndexKey{}, keygrammar.SortKey{}, keyError("an inventory entry could not be built", err)
	}
	return invPK, invSK, nil
}
