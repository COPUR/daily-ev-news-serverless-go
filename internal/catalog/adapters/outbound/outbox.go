package outbound

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The co-located semantic outbox (ADR-0003 clause 11.5, ADR-0004 clauses 4
// and 5; data key design slice DKP-12, backlog DKB-07), in the shape Content
// set as the reference in DKP-10.
//
//	import rows     PK = TENANT#<t>#IMPORT#<importId>   SK = OUTBOX#V#<020d importVersion>#<03d ordinal>
//	catalogue rows  PK = TENANT#<t>#CATALOG#<t>         SK = OUTBOX#V#<020d catalogueVersion>#<03d ordinal>
//	pending idx     OPSPK = CELL#<cellId>#OUTBOX#<YYYY-MM-DD of next attempt>#<000>
//	                OPSSK = <next attempt key time>#TENANT#<t>#<eventId>
//	inventory       INVPK/INVSK as every other tenant-owned item
//
// A row lives in the partition of the aggregate that produced its event: the
// import for requesting, reading, failing, validating and rejecting; the
// catalogue for activating and rolling back. Each is written in that
// aggregate's one-scope transaction, together with its META, on the condition
// that its sort key is absent. It is ordered by the aggregate's own version
// and an ordinal within that version, so no counter exists anywhere: two
// commits on two imports cannot collide, and a second commit of one version
// loses the row's condition whatever META says.
//
// Activation moves two aggregates in one transaction, the catalogue and the
// import it points at (CatalogRepository.SaveWithImport), and the import
// produces no event of its own when it does: every event of that transaction
// is the catalogue's, so its rows go to the catalogue partition and the import
// partition gains none. The catalogue's META is in the same transaction as
// those rows, which is the invariant this file keeps.
//
// Every domain event a transaction produced gets a row, because the row is the
// durable record of that event: a chunk failure's problem and a rejection's
// reason are stored nowhere else. The row renders the event at commit (Event).
// The one fact this context exports, EVT-CAT-001 (integration.go), is also
// rendered as its integration message, the envelope with its payload, encoded
// at commit (Message), naming the commit's cell and fences rather than a
// relay's (ADR-0026 decision 8).
//
// Only a row with a message carries the sparse pending-index attributes, set at
// commit and removed on dispatch, so a relay finds pending work through the
// index without a filter or a Scan. The index is worker-only routing, not
// PlatformScope: each entry carries its tenant, and the relay reloads the base
// row under that tenant's scope before it sends anything (ADR-0003 clause 3).
//
// Delivery is at least once. A relay that sends and then fails to mark the row
// dispatched sends it again; consumers hold an inbox claim for exactly that
// reason (ADR-0004 clauses 6 and 7). Nothing here claims exactly once.
//
// This context has no inbox: it consumes no message. Its only inbound adapter
// is the HTTP handler, and a command a person sends is made idempotent by the
// source-digest claim and the expected versions, not by a message id. The
// import worker the target names (FN-WRK-10, CMD-CAT-001) does not exist yet;
// the slice that builds it brings its inbox with it.
const (
	// outboxSchemaVersion is the stored shape of an outbox row. It moved from
	// 1 to 2 when the row left the tenant-wide catalogue outbox partition for
	// the partition of the aggregate that produced it, lost its sequence, and
	// began to carry the rendered event, message and pending attributes.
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

// MaxItemBytes is the NFR-CAP-001 item budget, 256 KiB, as ADR-0003 clause 7
// records it. An outbox row whose rendering exceeds it is refused at commit.
// It is measured as the row's JSON encoding (ItemBytes), which counts every
// attribute name and value and more punctuation than DynamoDB charges, so a
// row it admits fits; WP-2.1 repeats the measurement against the service.
const MaxItemBytes = 262_144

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

// Sentinels for errors.Is.
var (
	// ErrOverBudget: a message or an outbox row exceeds an NFR-CAP-001 budget.
	ErrOverBudget = &StorageError{Code: "catalog_item_over_budget"}
	// ErrIncompleteChange: an event announces a version the commit did not
	// make, so it has no row to be written to.
	ErrIncompleteChange = &StorageError{Code: "catalog_change_incomplete"}
	// ErrNotPending is returned when a relay reloads or marks a row that is no
	// longer pending: it was dispatched already, or it never carried a
	// message. It is a conflict, never a reason to send again.
	ErrNotPending = &StorageError{Code: "catalog_outbox_not_pending"}
)

// OutboxKey addresses one outbox row within its tenant: the aggregate whose
// partition holds it, the version whose commit wrote it, and its ordinal
// within that version. It is not a key string: the relay hands it back with a
// scope, and the keys are rendered from both. A catalogue row names no id,
// because the catalogue's identity is the scope's own tenant.
type OutboxKey struct {
	aggregate string
	importId  domain.ImportId
	version   uint64
	ordinal   int
}

// NewImportOutboxKey names one row in an import's partition.
func NewImportOutboxKey(id domain.ImportId, version uint64, ordinal int) (OutboxKey, error) {
	if id.IsZero() {
		return OutboxKey{}, newKeyError("an import outbox row names its import")
	}
	return outboxKeyOf(domain.AggregateImport, id, version, ordinal)
}

// NewCatalogOutboxKey names one row in the catalogue's partition.
func NewCatalogOutboxKey(version uint64, ordinal int) (OutboxKey, error) {
	return outboxKeyOf(domain.AggregateCatalog, domain.ImportId{}, version, ordinal)
}

func outboxKeyOf(aggregate string, id domain.ImportId, version uint64, ordinal int) (OutboxKey, error) {
	if version == 0 || ordinal < 0 || ordinal > keygrammar.MaxOutboxOrdinal {
		return OutboxKey{}, newKeyError("an outbox row names a committed version and an ordinal of 0..999")
	}
	return OutboxKey{aggregate: aggregate, importId: id, version: version, ordinal: ordinal}, nil
}

// AggregateType is domain.AggregateImport or domain.AggregateCatalog.
func (k OutboxKey) AggregateType() string { return k.aggregate }

// ImportId is the import whose partition holds the row; zero for a catalogue
// row.
func (k OutboxKey) ImportId() domain.ImportId { return k.importId }

// AggregateVersion is the version whose commit wrote the row.
func (k OutboxKey) AggregateVersion() uint64 { return k.version }

// Ordinal is the row's position among the events of that version.
func (k OutboxKey) Ordinal() int { return k.ordinal }

// IsZero reports a key nobody built.
func (k OutboxKey) IsZero() bool { return k.aggregate == "" }

// partition is the base partition the row lives in, under scope.
func (k OutboxKey) partition(scope sk.DataScope) (keygrammar.PartitionKey, error) {
	switch k.aggregate {
	case domain.AggregateImport:
		return ImportPartitionKey(scope, k.importId)
	case domain.AggregateCatalog:
		return CatalogPartitionKey(scope)
	default:
		return keygrammar.PartitionKey{}, newKeyError("an outbox row is addressed by a key")
	}
}

// keys renders the row's base key and inventory pair under scope.
func (k OutboxKey) keys(scope sk.DataScope) (Keys, error) {
	pk, err := k.partition(scope)
	if err != nil {
		return Keys{}, err
	}
	sortKey, err := keygrammar.OutboxSortKey(k.version, k.ordinal)
	if err != nil {
		return Keys{}, err
	}
	return keysFor(scope, pk, sortKey)
}

// PendingOutboxShards returns every fixed shard of the pending outbox index,
// in order. A relay reads all of them for each time bucket it covers.
func PendingOutboxShards() ([]keygrammar.FixedBucket, error) {
	return outboxShards.Buckets()
}

// PendingOutboxBucket returns the pending outbox index time bucket that holds
// an entry next due at t. A relay walks a bounded horizon of these with
// TimeBucket.Next; the horizon is the relay's, not this adapter's.
func PendingOutboxBucket(t time.Time) (keygrammar.TimeBucket, error) {
	return outboxTimeBuckets.BucketOf(t)
}

// PendingOutboxPartitionKey is one partition of the worker-only pending outbox
// index. It names a cell, never a scope.
func PendingOutboxPartitionKey(cell keygrammar.CellId, bucket keygrammar.TimeBucket, shard keygrammar.FixedBucket) (keygrammar.CellIndexKey, error) {
	if !bucket.IsZero() && bucket.Scheme() != outboxTimeBuckets {
		return keygrammar.CellIndexKey{}, newKeyError("the time bucket is not of the pending outbox index's scheme")
	}
	if shard.String() != "" && shard.Scheme() != outboxShards {
		return keygrammar.CellIndexKey{}, newKeyError("the shard is not of the pending outbox index's scheme")
	}
	return keygrammar.CellOutboxPartition(cell, bucket, shard)
}

// EventIdFor derives the identity of the fact one outbox row announces from
// the row's own identity: evt_ followed by 22 lower-case Crockford characters
// of SHA-256 over the aggregate, its id where it has one, the version and the
// ordinal. It is derived rather than minted so a reconstruction of the row from
// persisted state produces the same id (ADR-0004 clauses 3 and 5), and it is
// unique within the scope because the row is. The tenant is not an input, not
// even for the catalogue whose identity is its tenant: the same row in two
// tenants carries the same event id, and only scope separates them.
func EventIdFor(key OutboxKey) (string, error) {
	if key.version == 0 || key.ordinal < 0 || key.ordinal > keygrammar.MaxOutboxOrdinal {
		return "", newKeyError("an event id needs a committed version and an ordinal")
	}
	var input []byte
	switch key.aggregate {
	case domain.AggregateImport:
		if key.importId.IsZero() {
			return "", newKeyError("an import event id needs the import")
		}
		input = fmt.Appendf(nil, "catalog\x00import\x00%s\x00%020d\x00%03d", key.importId, key.version, key.ordinal)
	case domain.AggregateCatalog:
		input = fmt.Appendf(nil, "catalog\x00catalog\x00%020d\x00%03d", key.version, key.ordinal)
	default:
		return "", newKeyError("an event id needs an outbox key")
	}
	sum := sha256.Sum256(input)
	body := make([]byte, sk.OpaqueIdBodyLength)
	for i := range body {
		// 32 divides 256, so every character is equally likely.
		body[i] = crockford[int(sum[i])%len(crockford)]
	}
	out := eventIdPrefix + "_" + string(body)
	if err := sk.ValidateOpaqueId(eventIdPrefix, out); err != nil {
		return "", newKeyError("a derived event id does not match the opaque id grammar")
	}
	return out, nil
}

// crockford is the kernel's opaque-id alphabet: lower-case Crockford base32
// without i, l, o and u.
const crockford = "0123456789abcdefghjkmnpqrstvwxyz"

// OutboxRecord is the body of one outbox item: one domain event of one
// committed transition, rendered at commit, with the integration message it
// implies when it crosses the context boundary. The item's Keys carry the
// inventory pair from its first write (clause 11.7), and the sparse pending
// index pair (OpsPK, OpsSK) from commit until dispatch on a row with a
// message, never on a row without one. NextAttemptAt is set exactly while the
// pending pair is.
type OutboxRecord struct {
	SchemaVersion    int    `json:"schemaVersion"`
	BucketScheme     int    `json:"bucketScheme"`
	TimeBucketScheme int    `json:"timeBucketScheme"`
	TenantId         string `json:"tenantId"`
	// AggregateType and ImportId name the partition: an import's, or the
	// catalogue's, which has no id beyond its tenant.
	AggregateType    string      `json:"aggregateType"`
	ImportId         string      `json:"importId,omitempty"`
	AggregateVersion uint64      `json:"aggregateVersion"`
	Ordinal          int         `json:"ordinal"`
	EventId          string      `json:"eventId"`
	EventName        string      `json:"eventName"`
	OccurredAt       time.Time   `json:"occurredAt"`
	Event            EventRecord `json:"event"`
	// Message is the encoded integration envelope with its payload, exactly
	// the bytes a relay sends. It is empty for an event that stays local.
	Message       string     `json:"message,omitempty"`
	NextAttemptAt *time.Time `json:"nextAttemptAt,omitempty"`
}

// EventRecord is one domain event as it was committed, in this context's own
// vocabulary. Only the fields the event carries are set. AggregateId is the
// event's own subject: the import, for an import event and for a catalogue
// event alike, because a catalogue event names the import it activated.
type EventRecord struct {
	Name         string `json:"name"`
	AggregateId  string `json:"aggregateId"`
	ImportId     string `json:"importId,omitempty"`
	Vendor       string `json:"vendor,omitempty"`
	SourceHash   string `json:"sourceHash,omitempty"`
	ChunkCount   uint32 `json:"chunkCount,omitempty"`
	Chunk        uint32 `json:"chunk,omitempty"`
	ProductCount int    `json:"productCount,omitempty"`
	Remaining    uint32 `json:"remaining,omitempty"`
	Replaced     string `json:"replaced,omitempty"`
	From         string `json:"from,omitempty"`
	To           string `json:"to,omitempty"`
	Actor        string `json:"actor,omitempty"`
	Rollback     bool   `json:"rollback,omitempty"`
	// Problem and Reason are the words of a reader or an operator. The domain
	// bounds neither, so the item budget of the row is what bounds them here.
	Problem string `json:"problem,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

// PendingIndexEntry is what the pending outbox index holds for one pending
// row: its keys, the tenant it belongs to and the identity the relay reloads
// by. It models the INCLUDE projection of the index: no event, no message.
type PendingIndexEntry struct {
	PK               string    `json:"pk"`
	SK               string    `json:"sk"`
	OpsPK            string    `json:"opspk"`
	OpsSK            string    `json:"opssk"`
	TenantId         string    `json:"tenantId"`
	AggregateType    string    `json:"aggregateType"`
	ImportId         string    `json:"importId,omitempty"`
	AggregateVersion uint64    `json:"aggregateVersion"`
	Ordinal          int       `json:"ordinal"`
	EventId          string    `json:"eventId"`
	NextAttemptAt    time.Time `json:"nextAttemptAt"`
}

// Pending reports whether the item is an outbox row still waiting for a relay.
func (it Item) Pending() bool { return it.Outbox != nil && it.OpsPK != "" }

// ProjectPendingIndex is the pending index entry an item projects, or false for
// an item that is not a pending outbox row.
func ProjectPendingIndex(it Item) (PendingIndexEntry, bool) {
	if !it.Pending() || it.Outbox.NextAttemptAt == nil {
		return PendingIndexEntry{}, false
	}
	rec := it.Outbox
	return PendingIndexEntry{
		PK: it.PK, SK: it.SK, OpsPK: it.OpsPK, OpsSK: it.OpsSK,
		TenantId: rec.TenantId, AggregateType: rec.AggregateType, ImportId: rec.ImportId,
		AggregateVersion: rec.AggregateVersion, Ordinal: rec.Ordinal, EventId: rec.EventId,
		NextAttemptAt: *rec.NextAttemptAt,
	}, true
}

// ToImportOutboxItems maps the events of one import commit to their rows in
// the import partition, under the scope, cell and fences of that commit. The
// events must be the import events of this import and announce versions the
// commit made: after expected (zero for a create) and at most the version of
// the import. Events of one version are numbered in the order given, which is
// the order the aggregate produced them.
func ToImportOutboxItems(scope sk.DataScope, cell keygrammar.CellId, fences sk.Epochs, imp *domain.CatalogImport, expected uint64, evts []domain.Event) ([]Item, error) {
	if imp == nil {
		return nil, newKeyError("no import to map")
	}
	target := OutboxKey{aggregate: domain.AggregateImport, importId: imp.Id()}
	return toOutboxItems(scope, cell, fences, target, expected, imp.Version(), evts)
}

// ToCatalogOutboxItems maps the events of one catalogue commit to their rows
// in the catalogue partition. expected is the version the commit started
// from; an absent catalogue starts from one (Catalogs.Save).
func ToCatalogOutboxItems(scope sk.DataScope, cell keygrammar.CellId, fences sk.Epochs, catalog *domain.Catalog, expected uint64, evts []domain.Event) ([]Item, error) {
	if catalog == nil {
		return nil, newKeyError("no catalogue to map")
	}
	target := OutboxKey{aggregate: domain.AggregateCatalog}
	return toOutboxItems(scope, cell, fences, target, expected, catalog.Version(), evts)
}

func toOutboxItems(scope sk.DataScope, cell keygrammar.CellId, fences sk.Epochs, target OutboxKey, expected, current uint64, evts []domain.Event) ([]Item, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return nil, err
	}
	if cell.IsZero() {
		return nil, newKeyError("an outbox row names the cell that committed it")
	}
	origin := Origin{Placement: cell.String(), AuthorityEpoch: fences.Authority, TenantEpoch: tenantEpochOf(fences)}
	ordinals := map[uint64]int{}
	out := make([]Item, 0, len(evts))
	for _, e := range evts {
		if e == nil {
			return nil, newKeyError("no event to map")
		}
		if !e.Scope().Equal(scope) {
			return nil, newKeyError("a fact belonging to another scope cannot be written to this outbox")
		}
		if e.AggregateType() != target.aggregate {
			return nil, newKeyError("the event belongs to another aggregate than the one it is committed with")
		}
		if target.aggregate == domain.AggregateImport && e.AggregateId() != target.importId.String() {
			return nil, newKeyError("the event belongs to another import than the one it is committed with")
		}
		version := e.AggregateVersion()
		if version <= expected || version > current {
			return nil, &StorageError{Code: ErrIncompleteChange.Code, Detail: "an event announces a version this commit did not make"}
		}
		ordinal := ordinals[version]
		ordinals[version] = ordinal + 1
		key, err := outboxKeyOf(target.aggregate, target.importId, version, ordinal)
		if err != nil {
			return nil, err
		}
		it, err := toOutboxItem(scope, cell, origin, tenant, key, e)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, nil
}

// toOutboxItem renders one row: its keys, the event, and, for a fact that
// crosses the boundary, the message and the pending attributes. A row over
// the item budget is refused here, before anything is written.
func toOutboxItem(scope sk.DataScope, cell keygrammar.CellId, origin Origin, tenant string, key OutboxKey, e domain.Event) (Item, error) {
	keys, err := key.keys(scope)
	if err != nil {
		return Item{}, err
	}
	eventId, err := EventIdFor(key)
	if err != nil {
		return Item{}, err
	}
	rendered, err := toEventRecord(e)
	if err != nil {
		return Item{}, err
	}
	it := Item{Keys: keys, Outbox: &OutboxRecord{
		SchemaVersion: outboxSchemaVersion, BucketScheme: int(outboxShards), TimeBucketScheme: int(outboxTimeBuckets),
		TenantId: tenant, AggregateType: key.aggregate, ImportId: key.importId.String(),
		AggregateVersion: key.version, Ordinal: key.ordinal, EventId: eventId,
		EventName: e.EventName(), OccurredAt: e.OccurredAt().UTC(), Event: rendered,
	}}
	publication, crosses, err := ToIntegrationEvent(scope, origin, eventId, e)
	if err != nil {
		return Item{}, err
	}
	if crosses {
		if err := it.pend(scope, cell, publication, e.OccurredAt()); err != nil {
			return Item{}, err
		}
	}
	if n := ItemBytes(it); n > MaxItemBytes {
		return Item{}, &StorageError{Code: ErrOverBudget.Code, Detail: fmt.Sprintf("an outbox row of %d bytes exceeds the %d-byte item budget", n, MaxItemBytes)}
	}
	return it, nil
}

// pend encodes the message and sets the pending-index attributes. The first
// attempt is due when the fact occurred, which is the decision time of the
// commit itself, from the clock the aggregate was given.
func (it *Item) pend(scope sk.DataScope, cell keygrammar.CellId, publication Publication, due time.Time) error {
	encoded, err := events.Encode(publication.Envelope, publication.Payload)
	if err != nil {
		return fmt.Errorf("rendering the integration message: %w", err)
	}
	if len(encoded) > MaxMessageBytes {
		return &StorageError{Code: ErrOverBudget.Code, Detail: fmt.Sprintf("an integration message of %d bytes exceeds the %d-byte event contract budget", len(encoded), MaxMessageBytes)}
	}
	bucket, err := PendingOutboxBucket(due)
	if err != nil {
		return err
	}
	// The shard is placed by the event id, deterministically, so a row never
	// moves between shards. Under the first scheme there is one shard.
	eventId, err := keygrammar.ParseId(it.Outbox.EventId)
	if err != nil {
		return err
	}
	shard, err := outboxShards.BucketFor(eventId)
	if err != nil {
		return err
	}
	opsPK, err := PendingOutboxPartitionKey(cell, bucket, shard)
	if err != nil {
		return err
	}
	opsSK, err := keygrammar.CellOutboxSortKey(due, scope, eventId)
	if err != nil {
		return err
	}
	at := due.UTC()
	it.Outbox.Message = string(encoded)
	it.Outbox.NextAttemptAt = &at
	it.OpsPK, it.OpsSK = opsPK.String(), opsSK.String()
	return nil
}

// ItemBytes is the length of the JSON encoding of an item: an upper bound on
// what DynamoDB counts for it (see MaxItemBytes). An item that cannot be
// encoded counts as over the budget, so it fails loudly rather than pass
// unmeasured.
func ItemBytes(it Item) int {
	encoded, err := json.Marshal(it)
	if err != nil {
		return MaxItemBytes + 1
	}
	return len(encoded)
}

// tenantEpochOf is the scope epoch of the envelope. The shared kernel fences
// lifecycle, authority, placement and recovery separately and the contract
// names one tenantEpoch without saying which: the lifecycle fence of the
// tenant is the reading taken here, as Content takes it, and it is the one
// mapping the owner of the contract should confirm.
func tenantEpochOf(fences sk.Epochs) uint64 { return fences.Lifecycle }

// toEventRecord renders one domain event in the vocabulary of this context.
func toEventRecord(e domain.Event) (EventRecord, error) {
	rec := EventRecord{Name: e.EventName(), AggregateId: e.AggregateId()}
	switch v := e.(type) {
	case domain.ImportRequested:
		rec.Vendor, rec.SourceHash, rec.ChunkCount, rec.Actor = v.Vendor, v.SourceHash, v.ChunkCount, v.RequestedBy
	case domain.ChunkRead:
		rec.Chunk, rec.ProductCount, rec.Remaining = v.Chunk, v.ProductCount, v.Remaining
	case domain.ChunkFailed:
		rec.Chunk, rec.Problem = v.Chunk, v.Problem
	case domain.ImportValidated:
		rec.ProductCount, rec.ChunkCount = v.ProductCount, v.ChunkCount
	case domain.ImportRejected:
		rec.Reason = v.Reason
	case domain.ImportActivated:
		rec.ImportId, rec.Vendor, rec.ProductCount, rec.SourceHash = v.ImportId, v.Vendor, v.ProductCount, v.SourceHash
		rec.Replaced, rec.Actor, rec.Rollback = v.Replaced, v.ActivatedBy, v.Rollback
	case domain.RolledBack:
		rec.To, rec.From, rec.Reason, rec.Actor = v.To, v.From, v.Reason, v.ActedBy
	default:
		// An event this mapper does not know would be stored as a name with
		// nothing behind it. Refusing it makes a new event type a mapping
		// change with a golden, not a silent loss.
		return EventRecord{}, newKeyError("an event of a type the outbox mapper does not render")
	}
	return rec, nil
}

// PendingFact is one entry of the pending outbox index, as a relay sees it:
// routing, not authority. Tenant is read from the sort key of the entry and
// agreed with its projected attribute; the relay reloads the row under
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
// entries. After is the NextCursor of the previous page.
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

// OutboxMessage is one pending row reloaded under the scope of its tenant:
// the message exactly as the commit rendered it, and its envelope decoded
// strictly from those bytes (the payload stays raw in Envelope.Payload).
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
func toPendingFact(entry PendingIndexEntry) (PendingFact, error) {
	parsed, err := keygrammar.ParseCellOutboxSortKey(entry.OpsSK)
	if err != nil {
		return PendingFact{}, err
	}
	if parsed.Tenant.String() != entry.TenantId || parsed.EventId.String() != entry.EventId {
		return PendingFact{}, newKeyError("a pending outbox entry has a sort key that disagrees with its projection")
	}
	key, err := outboxKeyFromRecord(entry.AggregateType, entry.ImportId, entry.AggregateVersion, entry.Ordinal)
	if err != nil {
		return PendingFact{}, err
	}
	keys, err := key.keys(parsed.Scope())
	if err != nil {
		return PendingFact{}, err
	}
	if keys.PK != entry.PK || keys.SK != entry.SK {
		return PendingFact{}, newKeyError("a pending outbox entry points at a row its identity does not render")
	}
	return PendingFact{Tenant: parsed.Tenant, Key: key, EventId: entry.EventId, NextAttempt: parsed.NextAttempt}, nil
}

// outboxKeyFromRecord rebuilds the typed key of a row from its stored
// identity.
func outboxKeyFromRecord(aggregate, importId string, version uint64, ordinal int) (OutboxKey, error) {
	switch aggregate {
	case domain.AggregateImport:
		id, err := domain.ParseImportId(importId)
		if err != nil {
			return OutboxKey{}, newKeyError("an import outbox entry names no valid import")
		}
		return NewImportOutboxKey(id, version, ordinal)
	case domain.AggregateCatalog:
		if importId != "" {
			return OutboxKey{}, newKeyError("a catalogue outbox entry names an import partition")
		}
		return NewCatalogOutboxKey(version, ordinal)
	default:
		return OutboxKey{}, newKeyError("an outbox entry names no aggregate this context has")
	}
}

// checkPendingRow is the scope revalidation of the relay: the row read under
// scope belongs to scope, is the row its key names, still carries a message,
// and the envelope of that message names the same tenant, event and aggregate.
func checkPendingRow(scope sk.DataScope, key OutboxKey, it Item) (OutboxMessage, error) {
	rec := it.Outbox
	if rec == nil || rec.SchemaVersion != outboxSchemaVersion {
		return OutboxMessage{}, newKeyError("the stored outbox row has an unsupported schema version")
	}
	tenant, err := tenantOf(scope)
	if err != nil {
		return OutboxMessage{}, err
	}
	if rec.TenantId != tenant {
		return OutboxMessage{}, newKeyError("a stored outbox row names a different tenant than the scope it was read under")
	}
	if rec.AggregateType != key.aggregate || rec.ImportId != key.importId.String() ||
		rec.AggregateVersion != key.version || rec.Ordinal != key.ordinal {
		return OutboxMessage{}, newKeyError("the stored outbox row is not the one its key names")
	}
	if !it.Pending() || rec.Message == "" {
		return OutboxMessage{}, ErrNotPending
	}
	encoded := []byte(rec.Message)
	envelope, err := events.Decode(encoded)
	if err != nil {
		return OutboxMessage{}, newKeyError("the stored message does not decode as an envelope")
	}
	if envelope.Scope.Kind != "tenant" || envelope.Scope.TenantId != tenant ||
		envelope.EventId != rec.EventId || envelope.AggregateId != rec.Event.AggregateId ||
		envelope.AggregateVersion != rec.AggregateVersion {
		return OutboxMessage{}, newKeyError("the stored message names another scope, event or aggregate than its row")
	}
	return OutboxMessage{Key: key, Envelope: envelope, Encoded: encoded}, nil
}
