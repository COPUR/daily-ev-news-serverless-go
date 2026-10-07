package outbound

import (
	"context"
	"crypto/sha256"
	"fmt"
	"sort"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The co-located semantic outbox (ADR-0003 clause 11.5, ADR-0004 clauses 4
// and 5; data key design slice DKP-14, backlog DKB-07).
//
//	run row       PK = TENANT#<t>#RUN#<runId>             SK = OUTBOX#V#<020d aggregateVersion>#<03d ordinal>
//	cluster row   PK = TENANT#<t>#CLUSTER#<clusterId>     SK = OUTBOX#V#<020d aggregateVersion>#<03d ordinal>
//	proposal row  PK = TENANT#<t>#PROPOSAL#<proposalId>   SK = OUTBOX#V#<020d aggregateVersion>#<03d ordinal>
//	pending idx   OPSPK = CELL#<cellId>#OUTBOX#<YYYY-MM-DD of next attempt>#<000>
//	              OPSSK = <next attempt key time>#TENANT#<t>#<eventId>
//	inventory     INVPK/INVSK as every other tenant-owned item (keys.go)
//
// An outbox row lives in the partition of the aggregate whose transition it
// announces, and is written in that aggregate's one-scope transaction with the
// condition that its sort key is absent. It is ordered by the aggregate
// version and an ordinal within that version, so no counter exists anywhere:
// two commits on two aggregates cannot collide, and a second commit of one
// version loses the condition. A pass's completion is still one transaction:
// each ClusterFormed row is written in its cluster's partition and the
// RunCompleted row in the run's, beside the run, the clusters and the member
// reservations they announce, so on any refusal none of them lands.
//
// Every domain event the transaction produced gets a row, because the row is
// the durable record of that event: a model's merge proposal, for one, is
// stored nowhere else in the words the model used. The row renders the event
// at commit in this context's own vocabulary (Event). The one event that
// crosses the context boundary, RunCompleted as EVT-DED-001 (ADR-0024), also
// renders its integration message, the envelope with its payload, encoded at
// commit (Message): what is sent is then decided by the transaction, and the
// fences and cell it names are the commit's, never a relay's (ADR-0026
// decision 8). Seven of the eight events stay local and carry no message.
//
// Only a row with a message carries the sparse pending-index attributes, set
// at commit and removed on dispatch, so a relay finds pending work through
// the index without a filter or a Scan. The index is worker-only routing, not
// PlatformScope: its entries carry their tenant, and the relay reloads the
// base row under that tenant's scope before it sends anything (ADR-0003 clause
// 3).
//
// Delivery is at least once. A relay that sends and then fails to mark the row
// dispatched sends it again; a consumer holds an inbox claim for exactly that
// reason (ADR-0004 clauses 6 and 7). Nothing here claims exactly once.
const (
	// outboxSchemaVersion is the stored shape of an outbox row. It moved from
	// 1 to 2 when the row left the tenant-wide TENANT#<t>#DEDUP#OUTBOX
	// partition for the aggregate partition, lost its sequence, and began to
	// carry the rendered event, the message and the pending-index attributes.
	outboxSchemaVersion = 2

	// outboxShards is the fixed shard scheme of the pending outbox index. Its
	// count is one (clause 11.6).
	outboxShards = keygrammar.BucketSchemeV1

	// outboxTimeBuckets is the time-bucket width of the pending outbox index:
	// one UTC day (ADR-0003 clause 11.5 as amended for DKP-10).
	outboxTimeBuckets = keygrammar.TimeBucketSchemeV1

	// eventIdPrefix is the opaque prefix of the event ids this context mints.
	eventIdPrefix = "evt"
)

// MaxMessageBytes bounds one encoded integration message: NFR-CAP-001 records
// event contracts at 64 KiB or an S3 reference (ADR-0004 clause 12). A commit
// whose fact would render larger is refused with ErrOverBudget rather than
// stored as a message no bus would carry.
const MaxMessageBytes = 65_536

// StorageError is a refusal by the store that is neither a key problem nor a
// concurrency conflict. Its Code is stable and its Detail never carries
// content.
type StorageError struct {
	Code   string
	Detail string
}

func (e *StorageError) Error() string {
	if e.Detail == "" {
		return e.Code
	}
	return e.Code + ": " + e.Detail
}

// Is matches by Code.
func (e *StorageError) Is(target error) bool {
	other, ok := target.(*StorageError)
	return ok && other.Code == e.Code
}

var (
	// ErrOverBudget: an integration message exceeds the NFR-CAP-001 event
	// contract budget.
	ErrOverBudget = &StorageError{Code: "dedup_item_over_budget"}
	// ErrNotPending is returned when a relay reloads or marks a row that is no
	// longer pending: it was dispatched already, or it never carried a
	// message. It is a conflict, never a reason to send again.
	ErrNotPending = &StorageError{Code: "dedup_outbox_not_pending"}
)

// OutboxKey addresses one outbox row within its tenant: the aggregate, the
// version whose commit wrote it, and its ordinal within that version. It is
// not a key string: the relay hands it back with a scope, and the keys are
// rendered from both.
type OutboxKey struct {
	aggregate string
	id        string
	version   uint64
	ordinal   int
}

// NewOutboxKey names one row. The aggregate type is one of domain.AggregateRun,
// domain.AggregateCluster and domain.AggregateProposal, and the id must be in
// that aggregate's grammar.
func NewOutboxKey(aggregateType, aggregateId string, version uint64, ordinal int) (OutboxKey, error) {
	switch aggregateType {
	case domain.AggregateRun:
		if _, err := domain.ParseRunId(aggregateId); err != nil {
			return OutboxKey{}, &KeyError{detail: "an outbox row of a run names no valid run id", cause: err}
		}
	case domain.AggregateCluster, domain.AggregateProposal:
		if _, err := domain.ParseClusterId(aggregateId); err != nil {
			return OutboxKey{}, &KeyError{detail: "an outbox row of a cluster or proposal names no valid id", cause: err}
		}
	default:
		return OutboxKey{}, refuseKey("an outbox row names an aggregate type this context does not have")
	}
	if version == 0 || ordinal < 0 || ordinal > keygrammar.MaxOutboxOrdinal {
		return OutboxKey{}, refuseKey("an outbox row names a committed version and an ordinal of 0..999")
	}
	return OutboxKey{aggregate: aggregateType, id: aggregateId, version: version, ordinal: ordinal}, nil
}

// AggregateType is the type of the aggregate whose partition holds the row.
func (k OutboxKey) AggregateType() string { return k.aggregate }

// AggregateId is the aggregate whose partition holds the row.
func (k OutboxKey) AggregateId() string { return k.id }

// AggregateVersion is the version whose commit wrote the row.
func (k OutboxKey) AggregateVersion() uint64 { return k.version }

// Ordinal is the row's position among the events of that version.
func (k OutboxKey) Ordinal() int { return k.ordinal }

// IsZero reports a key nobody built.
func (k OutboxKey) IsZero() bool { return k.aggregate == "" }

// OutboxSortKey is SK=OUTBOX#V#<020d aggregateVersion>#<03d ordinal>, ordered
// by version and then ordinal.
func OutboxSortKey(version uint64, ordinal int) (keygrammar.SortKey, error) {
	key, err := keygrammar.OutboxSortKey(version, ordinal)
	return key, keyError("outbox sort", err)
}

// aggregatePartition is the partition of the aggregate a row belongs to.
func aggregatePartition(scope sk.DataScope, key OutboxKey) (keygrammar.PartitionKey, error) {
	switch key.aggregate {
	case domain.AggregateRun:
		id, err := domain.ParseRunId(key.id)
		if err != nil {
			return keygrammar.PartitionKey{}, &KeyError{detail: "an outbox row of a run names no valid run id", cause: err}
		}
		return RunKey(scope, id)
	case domain.AggregateCluster, domain.AggregateProposal:
		id, err := domain.ParseClusterId(key.id)
		if err != nil {
			return keygrammar.PartitionKey{}, &KeyError{detail: "an outbox row names no valid cluster or proposal id", cause: err}
		}
		if key.aggregate == domain.AggregateCluster {
			return ClusterKey(scope, id)
		}
		return ProposalKey(scope, id)
	default:
		return keygrammar.PartitionKey{}, refuseKey("an outbox row is addressed by a key")
	}
}

// outboxAddress renders one row's keys from a scope and its typed key.
func outboxAddress(scope sk.DataScope, key OutboxKey) (string, string, error) {
	if key.IsZero() {
		return "", "", refuseKey("an outbox row is addressed by a key")
	}
	pk, err := aggregatePartition(scope, key)
	if err != nil {
		return "", "", err
	}
	sortKey, err := OutboxSortKey(key.version, key.ordinal)
	if err != nil {
		return "", "", err
	}
	return pk.String(), sortKey.String(), nil
}

// PendingOutboxShards returns every fixed shard of the pending outbox index,
// in order. A relay reads all of them for each time bucket it covers.
func PendingOutboxShards() ([]keygrammar.FixedBucket, error) {
	shards, err := outboxShards.Buckets()
	return shards, keyError("pending outbox shard", err)
}

// PendingOutboxBucket returns the pending outbox index time bucket that holds
// an entry next due at t. A relay walks a bounded horizon of these with
// TimeBucket.Next; the horizon is the relay's, not this adapter's.
func PendingOutboxBucket(t time.Time) (keygrammar.TimeBucket, error) {
	bucket, err := outboxTimeBuckets.BucketOf(t)
	return bucket, keyError("pending outbox time bucket", err)
}

// PendingOutboxPartitionKey is one partition of the worker-only pending
// outbox index: CELL#<cellId>#OUTBOX#<YYYY-MM-DD>#<shard>. It names a cell,
// never a scope.
func PendingOutboxPartitionKey(cell keygrammar.CellId, bucket keygrammar.TimeBucket, shard keygrammar.FixedBucket) (keygrammar.CellIndexKey, error) {
	if bucket.Scheme() != outboxTimeBuckets && !bucket.IsZero() {
		return keygrammar.CellIndexKey{}, refuseKey("the time bucket is not of the pending outbox index scheme")
	}
	if shard.Scheme() != outboxShards && shard.String() != "" {
		return keygrammar.CellIndexKey{}, refuseKey("the shard is not of the pending outbox index scheme")
	}
	key, err := keygrammar.CellOutboxPartition(cell, bucket, shard)
	return key, keyError("pending outbox partition", err)
}

// pendingOutboxSortKey is <next attempt key time>#TENANT#<t>#<eventId>.
func pendingOutboxSortKey(nextAttempt time.Time, scope sk.DataScope, eventId string) (keygrammar.SortKey, error) {
	id, err := keygrammar.ParseId(eventId)
	if err != nil {
		return keygrammar.SortKey{}, keyError("pending outbox", err)
	}
	key, err := keygrammar.CellOutboxSortKey(nextAttempt, scope, id)
	return key, keyError("pending outbox sort", err)
}

// EventIdFor derives the identity of the fact one outbox row announces from
// the row's own identity: evt_ followed by 22 lower-case Crockford characters
// of SHA-256 over the aggregate type and id, the version and the ordinal. It
// is derived rather than minted so a reconstruction of the row from persisted
// state produces the same id (ADR-0004 clauses 3 and 5), and it is unique
// within the scope because the row is. The aggregate type is an input because
// a proposal and a cluster share one id grammar. The tenant is not an input:
// the same row in two tenants carries the same event id, and only scope
// separates them, as it must.
func EventIdFor(key OutboxKey) (string, error) {
	if key.IsZero() {
		return "", refuseKey("an event id needs the outbox row it announces")
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "dedup\x00%s\x00%s\x00%020d\x00%03d", key.aggregate, key.id, key.version, key.ordinal))
	body := make([]byte, sk.OpaqueIdBodyLength)
	for i := range body {
		// 32 divides 256, so every character is equally likely.
		body[i] = crockford[int(sum[i])%len(crockford)]
	}
	out := eventIdPrefix + "_" + string(body)
	if err := sk.ValidateOpaqueId(eventIdPrefix, out); err != nil {
		return "", &KeyError{detail: "a derived event id does not match the opaque id grammar", cause: err}
	}
	return out, nil
}

// crockford is the kernel's opaque-id alphabet: lower-case Crockford base32
// without i, l, o and u.
const crockford = "0123456789abcdefghjkmnpqrstvwxyz"

// OutboxRecord is one SK=OUTBOX#V#<020d>#<03d> item's payload: one domain
// event of one committed transition, rendered at commit, with the integration
// message it implies when it crosses the context boundary. The item carrying
// it is tenant-owned, so it carries the inventory attributes from its first
// write (clause 11.7); the pending-index attributes are on the item, present
// from commit until dispatch on a row with a message, and NextAttemptAt is set
// exactly while they are.
type OutboxRecord struct {
	SchemaVersion    int
	BucketScheme     int
	TimeBucketScheme int
	TenantId         string
	AggregateType    string
	AggregateId      string
	AggregateVersion uint64
	Ordinal          int
	EventId          string
	EventName        string
	OccurredAt       time.Time
	Event            EventRecord
	// Message is the encoded integration envelope with its payload, exactly
	// the bytes a relay sends. It is empty for an event that stays local.
	Message       string
	NextAttemptAt time.Time
}

// Pending reports whether the row still waits for a relay.
func (r OutboxRecord) Pending() bool { return !r.NextAttemptAt.IsZero() }

// Key is the typed key of the row.
func (r OutboxRecord) Key() (OutboxKey, error) {
	return NewOutboxKey(r.AggregateType, r.AggregateId, r.AggregateVersion, r.Ordinal)
}

// EventRecord is one domain event as it was committed, in this context's own
// vocabulary. Only the fields the event carries are set.
type EventRecord struct {
	Name           string
	ThresholdBits  int
	CandidateCount uint32
	ClusterCount   uint32
	DuplicateCount uint32
	Reason         string
	RunId          string
	Primary        *memberRecord
	Members        []memberRecord
	Model          string
	Rationale      string
	Left           *memberRecord
	Right          *memberRecord
	Confirmed      bool
	DecidedBy      string
}

func refRecord(ref domain.ArticleRef) *memberRecord {
	return &memberRecord{ArticleId: ref.Id(), Revision: ref.Revision()}
}

// toEventRecord renders one domain event in this context's own vocabulary.
func toEventRecord(e domain.Event) (EventRecord, error) {
	rec := EventRecord{Name: e.EventName()}
	switch v := e.(type) {
	case domain.RunAccepted:
		rec.ThresholdBits = v.ThresholdBits
	case domain.RunStarted:
	case domain.RunCompleted:
		rec.ThresholdBits, rec.CandidateCount = v.ThresholdBits, v.CandidateCount
		rec.ClusterCount, rec.DuplicateCount = v.ClusterCount, v.DuplicateCount
	case domain.RunFailed:
		rec.Reason = v.Reason
	case domain.ClusterFormed:
		rec.RunId, rec.Primary = v.RunId, refRecord(v.Primary)
		rec.Members = make([]memberRecord, 0, len(v.Members))
		for _, m := range v.Members {
			rec.Members = append(rec.Members, memberRecord{ArticleId: m.Id(), Revision: m.Revision()})
		}
	case domain.MergeProposed:
		rec.Model, rec.Rationale = v.Model, v.Rationale
		rec.Left, rec.Right = refRecord(v.Left), refRecord(v.Right)
	case domain.MergeAnswered:
		rec.Confirmed, rec.DecidedBy = v.Confirmed, v.DecidedBy
		rec.Left, rec.Right = refRecord(v.Left), refRecord(v.Right)
	default:
		// An event this mapper does not know would be stored as a name with
		// nothing behind it. Refusing it makes a new event type a mapping
		// change with a golden, not a silent loss.
		return EventRecord{}, refuseKey("an event of a type the outbox mapper does not render")
	}
	return rec, nil
}

// aggregateWrite names one aggregate a transaction writes and the versions
// its events may announce: after the version it was read at, up to and
// including the one it is written at.
type aggregateWrite struct {
	typ, id     string
	after, upTo uint64
}

// announcedBy reports whether an event announces a version the transaction
// makes of an aggregate it writes.
func announcedBy(owners []aggregateWrite, e domain.Event) bool {
	for _, o := range owners {
		if o.typ == e.AggregateType() && o.id == e.AggregateId() {
			v := e.AggregateVersion()
			return v > o.after && v <= o.upTo
		}
	}
	return false
}

// stageOutbox builds the outbox writes of one commit without touching the
// store: one row per event, in the partition of the aggregate it announces,
// numbered within its version in the order given, which is the order the
// aggregate produced them. Every row is conditioned on its key being absent.
//
// A fact from another scope refuses the whole commit, as does an event that
// announces an aggregate or version this commit does not write, or a message
// over MaxMessageBytes; nothing is staged, so nothing lands. The caller applies
// the writes in the same transaction as the aggregates they announce.
func (s *Store) stageOutbox(scope sk.DataScope, fences sk.Epochs, owners []aggregateWrite, evts []domain.Event) ([]write, error) {
	if len(evts) == 0 {
		return nil, nil
	}
	tenant, err := tenantOf(scope)
	if err != nil {
		return nil, err
	}
	origin := Origin{Placement: s.cell.String(), AuthorityEpoch: fences.Authority, TenantEpoch: tenantEpochOf(fences)}
	ordinals := map[string]int{}
	staged := make([]write, 0, len(evts))
	for _, e := range evts {
		if e == nil {
			return nil, refuseKey("no event to write to the outbox")
		}
		if !e.Scope().Equal(scope) {
			return nil, refuseKey("a fact belonging to another scope cannot be written to this outbox")
		}
		if !announcedBy(owners, e) {
			return nil, &application.Error{Code: application.CodeRefused, Detail: "an event announces an aggregate or version this commit does not write"}
		}
		slot := fmt.Sprintf("%s\x00%s\x00%d", e.AggregateType(), e.AggregateId(), e.AggregateVersion())
		ordinal := ordinals[slot]
		ordinals[slot] = ordinal + 1
		key, err := NewOutboxKey(e.AggregateType(), e.AggregateId(), e.AggregateVersion(), ordinal)
		if err != nil {
			return nil, err
		}
		it, err := s.outboxItem(scope, tenant, origin, key, e)
		if err != nil {
			return nil, err
		}
		staged = append(staged, put(it, mustNotExist("outbox row")))
	}
	return staged, nil
}

// outboxItem renders one row: its keys, its inventory attributes, its event,
// and for a fact that crosses the boundary its message and pending-index
// attributes. The first attempt is due when the fact occurred, which is the
// commit's own decision time, from the clock the aggregate was given.
func (s *Store) outboxItem(scope sk.DataScope, tenant string, origin Origin, key OutboxKey, e domain.Event) (item, error) {
	pk, err := aggregatePartition(scope, key)
	if err != nil {
		return item{}, err
	}
	sortKey, err := OutboxSortKey(key.version, key.ordinal)
	if err != nil {
		return item{}, err
	}
	it, err := newItem(scope, pk, sortKey)
	if err != nil {
		return item{}, err
	}
	eventId, err := EventIdFor(key)
	if err != nil {
		return item{}, err
	}
	rendered, err := toEventRecord(e)
	if err != nil {
		return item{}, err
	}
	rec := OutboxRecord{
		SchemaVersion: outboxSchemaVersion, BucketScheme: int(outboxShards), TimeBucketScheme: int(outboxTimeBuckets),
		TenantId: tenant, AggregateType: key.aggregate, AggregateId: key.id,
		AggregateVersion: key.version, Ordinal: key.ordinal, EventId: eventId,
		EventName: e.EventName(), OccurredAt: e.OccurredAt().UTC(), Event: rendered,
	}
	publication, crosses, err := ToIntegrationEvent(scope, origin, eventId, e)
	if err != nil {
		return item{}, err
	}
	if crosses {
		encoded, err := events.Encode(publication.Envelope, publication.Payload)
		if err != nil {
			return item{}, fmt.Errorf("rendering the integration message: %w", err)
		}
		if len(encoded) > MaxMessageBytes {
			return item{}, &StorageError{Code: ErrOverBudget.Code, Detail: fmt.Sprintf("an integration message of %d bytes exceeds the %d-byte event contract budget", len(encoded), MaxMessageBytes)}
		}
		due := e.OccurredAt().UTC()
		opsPK, opsSK, err := s.pendingKeys(scope, eventId, due)
		if err != nil {
			return item{}, err
		}
		rec.Message, rec.NextAttemptAt = string(encoded), due
		it.opsPK, it.opsSK = opsPK, opsSK
	}
	it.outbox = &rec
	return it, nil
}

// pendingKeys renders a pending row's index attributes. The shard is placed
// by the event id, deterministically, so a row never moves between shards;
// under the first scheme there is one shard.
func (s *Store) pendingKeys(scope sk.DataScope, eventId string, due time.Time) (string, string, error) {
	bucket, err := PendingOutboxBucket(due)
	if err != nil {
		return "", "", err
	}
	id, err := keygrammar.ParseId(eventId)
	if err != nil {
		return "", "", keyError("pending outbox", err)
	}
	shard, err := outboxShards.BucketFor(id)
	if err != nil {
		return "", "", keyError("pending outbox shard", err)
	}
	opsPK, err := PendingOutboxPartitionKey(s.cell, bucket, shard)
	if err != nil {
		return "", "", err
	}
	opsSK, err := pendingOutboxSortKey(due, scope, eventId)
	if err != nil {
		return "", "", err
	}
	return opsPK.String(), opsSK.String(), nil
}

// tenantEpochOf is the envelope's scope epoch. The shared kernel fences
// lifecycle, authority, placement and recovery separately and the contract
// names one "tenantEpoch" without saying which: the tenant's lifecycle fence
// is the reading taken here, as Content takes it, and it is the one mapping
// the contract's owner should confirm.
func tenantEpochOf(fences sk.Epochs) uint64 { return fences.Lifecycle }

// PendingFact is one entry of the pending outbox index, as a relay sees it:
// routing, not authority. Tenant is read from the entry's sort key and agreed
// with its projected attribute; the relay reloads the row under
// TenantScope(Tenant) with LoadPending before it sends anything.
type PendingFact struct {
	Tenant      sk.TenantId
	Key         OutboxKey
	EventId     string
	NextAttempt time.Time
}

// Scope is the tenant scope the entry names.
func (f PendingFact) Scope() sk.DataScope { return sk.TenantScope(f.Tenant) }

// PendingPageRequest bounds one read of the pending outbox index: one time
// bucket, one fixed shard, and a page of at most application.MaxPageLimit
// entries (NFR-CAP-009). After is the NextCursor of the previous page.
type PendingPageRequest struct {
	Bucket keygrammar.TimeBucket
	Shard  keygrammar.FixedBucket
	Limit  int
	After  string
}

// PendingPage is one page of pending facts in due order.
type PendingPage struct {
	Facts      []PendingFact
	NextCursor string
}

// OutboxMessage is one pending row reloaded under its tenant's scope: the
// message exactly as the commit rendered it, and its envelope decoded strictly
// from those bytes (the payload stays raw in Envelope.Payload).
type OutboxMessage struct {
	Key      OutboxKey
	Envelope events.Envelope
	Encoded  []byte
}

// pendingLimit clamps a requested page size to the listing bounds.
func pendingLimit(limit int) int {
	switch {
	case limit <= 0:
		return application.DefaultPageLimit
	case limit > application.MaxPageLimit:
		return application.MaxPageLimit
	default:
		return limit
	}
}

// toPendingFact reads one index entry, refusing an entry that does not agree
// with itself: its sort key, its projected tenant and its projected keys must
// all name the same row, or the entry is not routed at all.
func toPendingFact(it item) (PendingFact, error) {
	if it.outbox == nil {
		return PendingFact{}, refuseKey("a pending outbox entry projects no outbox row")
	}
	parsed, err := keygrammar.ParseCellOutboxSortKey(it.opsSK)
	if err != nil {
		return PendingFact{}, keyError("pending outbox", err)
	}
	rec := it.outbox
	if parsed.Tenant.String() != rec.TenantId || parsed.EventId.String() != rec.EventId {
		return PendingFact{}, refuseKey("a pending outbox entry sort key disagrees with its projection")
	}
	key, err := rec.Key()
	if err != nil {
		return PendingFact{}, err
	}
	pk, sortKey, err := outboxAddress(parsed.Scope(), key)
	if err != nil {
		return PendingFact{}, err
	}
	if pk != it.pk || sortKey != it.sk {
		return PendingFact{}, refuseKey("a pending outbox entry points at a row its identity does not render")
	}
	return PendingFact{Tenant: parsed.Tenant, Key: key, EventId: rec.EventId, NextAttempt: parsed.NextAttempt}, nil
}

// checkPendingRow is the relay's scope revalidation: the row read under scope
// belongs to scope, is the row its key names, still carries a message, and
// that message's envelope names the same tenant, event and aggregate.
func checkPendingRow(scope sk.DataScope, key OutboxKey, it item) (OutboxMessage, error) {
	rec := it.outbox
	if rec.SchemaVersion != outboxSchemaVersion {
		return OutboxMessage{}, refuseKey("the stored outbox row has an unsupported schema version")
	}
	tenant, err := tenantOf(scope)
	if err != nil {
		return OutboxMessage{}, err
	}
	if rec.TenantId != tenant {
		return OutboxMessage{}, refuseKey("a stored outbox row names a different tenant than the scope it was read under")
	}
	if rec.AggregateType != key.aggregate || rec.AggregateId != key.id ||
		rec.AggregateVersion != key.version || rec.Ordinal != key.ordinal {
		return OutboxMessage{}, refuseKey("the stored outbox row is not the one its key names")
	}
	if !rec.Pending() || rec.Message == "" || it.opsPK == "" {
		return OutboxMessage{}, ErrNotPending
	}
	encoded := []byte(rec.Message)
	envelope, err := events.Decode(encoded)
	if err != nil {
		return OutboxMessage{}, &KeyError{detail: "the stored message does not decode as an envelope", cause: err}
	}
	if envelope.Scope.Kind != "tenant" || envelope.Scope.TenantId != tenant ||
		envelope.EventId != rec.EventId || envelope.AggregateId != rec.AggregateId ||
		envelope.AggregateVersion != rec.AggregateVersion {
		return OutboxMessage{}, refuseKey("the stored message names another scope, event or aggregate than its row")
	}
	return OutboxMessage{Key: key, Envelope: envelope, Encoded: encoded}, nil
}

// PendingOutbox reads one page of the worker-only pending outbox index: this
// store's cell, one time bucket, one fixed shard, in due order. It is what the
// relay reads (FN-EVT-01/FN-EVT-02 when they exist), never a tenant-facing
// adapter, and it is not an application port.
//
// Every entry carries its tenant, and entries of every tenant placed in the
// cell share the partition: the index is routing. The page returns routing
// only, never a message; the relay reloads each row under the tenant the entry
// names (LoadPending) and sends nothing a reload does not confirm. The cursor
// is the sort key of the last entry returned; the next page starts strictly
// after it.
func (s *Store) PendingOutbox(_ context.Context, req PendingPageRequest) (PendingPage, error) {
	pk, err := PendingOutboxPartitionKey(s.cell, req.Bucket, req.Shard)
	if err != nil {
		return PendingPage{}, err
	}
	if req.After != "" {
		if _, err := keygrammar.ParseCellOutboxSortKey(req.After); err != nil {
			return PendingPage{}, &application.Error{Code: application.CodeInvalidCommand, Detail: "the page cursor is not one this index issued"}
		}
	}
	limit := pendingLimit(req.Limit)

	s.mu.Lock()
	defer s.mu.Unlock()
	found := s.queryIndex(IndexPending, []string{pk.String()}, req.After)
	page := PendingPage{}
	for i, it := range found {
		if i == limit {
			page.NextCursor = found[i-1].opsSK
			break
		}
		fact, err := toPendingFact(it)
		if err != nil {
			return PendingPage{}, err
		}
		page.Facts = append(page.Facts, fact)
	}
	return page, nil
}

// LoadPending strongly reads one outbox row under the scope a pending entry
// named and returns its message, exactly as the commit rendered it. It is the
// relay's scope revalidation: a row another tenant owns is not found here, a
// row whose stored identity or message disagrees with its key is refused, and
// a row that is no longer pending is ErrNotPending, so a relay that lost a
// race sends nothing.
func (s *Store) LoadPending(_ context.Context, scope sk.DataScope, key OutboxKey) (OutboxMessage, error) {
	pk, sortKey, err := outboxAddress(scope, key)
	if err != nil {
		return OutboxMessage{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	found, ok := s.get(pk, sortKey)
	if !ok || found.outbox == nil {
		return OutboxMessage{}, notFound("outbox row")
	}
	return checkPendingRow(scope, key, found)
}

// MarkDispatched removes one row's pending attributes, conditional on the row
// still being pending: the model of an UpdateItem that REMOVEs opspk, opssk
// and nextAttemptAt under attribute_exists(opspk). A row that is not pending
// is ErrNotPending: another relay dispatched it, or it never carried a
// message. That is a conflict to record, never a reason to send again.
//
// Delivery stays at least once. A relay that sent a message and then failed
// here will find the row again and send it again; the consumer's inbox claim
// is what makes that harmless.
func (s *Store) MarkDispatched(_ context.Context, scope sk.DataScope, key OutboxKey) error {
	pk, sortKey, err := outboxAddress(scope, key)
	if err != nil {
		return err
	}
	tenant, err := tenantOf(scope)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.items[itemKey(pk, sortKey)]
	if !ok || existing.outbox == nil {
		return notFound("outbox row")
	}
	if existing.outbox.TenantId != tenant {
		return refuseKey("a stored outbox row names a different tenant than the scope it was marked under")
	}
	if existing.opsPK == "" || !existing.outbox.Pending() {
		return ErrNotPending
	}
	rec := *existing.outbox
	rec.NextAttemptAt = time.Time{}
	existing.outbox = &rec
	existing.opsPK, existing.opsSK = "", ""
	s.items[itemKey(pk, sortKey)] = existing
	s.record(Access{Operation: OperationUpdate, PartitionKey: pk, SortKey: sortKey})
	return nil
}

// OutboxOf reads the outbox rows of one aggregate in one scope, in version and
// ordinal order: a Query of the aggregate partition for its outbox children.
// It is not a port; it lets a test or an operator read what a commit recorded,
// and another tenant's aggregate with the same id is not in it.
func (s *Store) OutboxOf(_ context.Context, scope sk.DataScope, aggregateType, aggregateId string) ([]OutboxRecord, error) {
	key, err := NewOutboxKey(aggregateType, aggregateId, 1, 0)
	if err != nil {
		return nil, err
	}
	pk, err := aggregatePartition(scope, key)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]OutboxRecord, 0)
	for _, it := range s.queryBase(pk.String()) {
		if it.outbox != nil {
			out = append(out, *it.outbox)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].AggregateVersion != out[j].AggregateVersion {
			return out[i].AggregateVersion < out[j].AggregateVersion
		}
		return out[i].Ordinal < out[j].Ordinal
	})
	return out, nil
}
