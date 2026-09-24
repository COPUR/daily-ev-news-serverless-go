package outbound

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The co-located semantic outbox (ADR-0003 clause 11.5, ADR-0004 clauses 4
// and 5; data key design slice DKP-15, backlog DKB-07).
//
//	outbox row   PK = TENANT#<t>#NEWSLETTER#<newsletterId>
//	             SK = OUTBOX#V#<020d aggregateVersion>#<03d ordinal>
//	pending idx  OPSPK = CELL#<cellId>#OUTBOX#<YYYY-MM-DD of next attempt>#<000>
//	             OPSSK = <next attempt key time>#TENANT#<t>#<eventId>
//	inventory    INVPK = TENANT#<t>#INVENTORY#<bucket>
//	             INVSK = NEWSLETTER#<newsletterId>#<PK>#<SK>
//
// An outbox row lives in the partition of the document whose change it
// announces, beside META and the VER# children, and is written in that
// document's one-scope transaction with the condition that its sort key is
// absent. It is ordered by the aggregate version and an ordinal within that
// version, so no counter exists anywhere: two commits on two documents cannot
// collide, and a second commit of one version loses the condition. The
// tenant-wide TENANT#<t>#NEWSLETTER#OUTBOX partition this replaces, which had
// the shape of a document partition whose id was OUTBOX, is gone.
//
// Every domain event the transaction produced gets a row, because the row is
// the durable record of that event: who approved an issue, when that approval
// was superseded, who recorded the send and why an issue was archived are
// stored nowhere else as facts. The row renders the event at commit (Event).
// Newsletter exports one fact of its six events, EVT-NWS-001 (ADR-0025
// decision 9): only a VersionCreated row also renders the integration message,
// the envelope with its payload, encoded at commit (Message), so the fences
// and cell it names are the commit's, never a relay's (ADR-0026 decision 8).
// Drafting, approval, supersession, sending and archival stay local: their
// rows carry no message and never pend.
//
// Only a row with a message carries the sparse pending-index attributes, set
// at commit and removed on dispatch, so the relay finds pending work through
// the index without a filter or a Scan. The index is worker-only routing, not
// PlatformScope: its entries carry their tenant, and the relay reloads the
// base row under that tenant's scope before it sends anything (ADR-0003 clause
// 3). The index is the model of a GSI with an INCLUDE projection of
// PendingIndexEntry; the message itself is never copied into it.
//
// Delivery is at least once. A relay that sends and then fails to mark the row
// dispatched sends it again; consumers hold an inbox claim for exactly that
// reason (ADR-0004 clauses 6 and 7). Nothing here claims exactly once.
const (
	// outboxShards is the fixed shard scheme of the pending outbox index. Its
	// count is one (clause 11.6).
	outboxShards = keygrammar.BucketSchemeV1

	// outboxTimeBuckets is the time-bucket width of the pending outbox index:
	// one UTC day (ADR-0003 clause 11.5 as amended for DKP-10).
	outboxTimeBuckets = keygrammar.TimeBucketSchemeV1

	// eventIdPrefix is the opaque prefix of the event ids this context mints.
	eventIdPrefix = "evt"
)

// NFR-CAP-001 budgets, as ADR-0003 clause 7 and ADR-0004 clause 12 record
// them. They were written down before this package measured anything.
const (
	// MaxItemBytes is the item budget: 256 KiB. An outbox row is held to it at
	// commit, measured as its marshalled record, keys included, which
	// overstates DynamoDB's own count and so is the stricter test.
	MaxItemBytes = 262_144

	// MaxMessageBytes bounds one encoded integration message: event contracts
	// are 64 KiB or an S3 reference. A commit whose fact would render larger
	// is refused with ErrOverBudget rather than stored as a message no bus
	// would carry.
	MaxMessageBytes = 65_536
)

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
	// ErrOverBudget: an outbox row exceeds the item budget, or the message it
	// would carry exceeds the event contract budget.
	ErrOverBudget = &StorageError{Code: "newsletter_item_over_budget"}

	// ErrNotPending is returned when a relay reloads or marks a row that is
	// no longer pending: it was dispatched already, or it never carried a
	// message. It is a conflict, never a reason to send again.
	ErrNotPending = &StorageError{Code: "newsletter_outbox_not_pending"}

	// ErrIncompleteChange: an event of a commit announces a version the
	// commit did not make, so it has no row to be written to.
	ErrIncompleteChange = &StorageError{Code: "newsletter_change_incomplete"}
)

// OutboxKey addresses one outbox row within its tenant: the document, the
// aggregate version whose commit wrote it, and its ordinal within that
// version. It is not a key string: the relay hands it back with a scope, and
// the keys are rendered from both.
type OutboxKey struct {
	newsletter domain.NewsletterId
	version    uint64
	ordinal    int
}

// NewOutboxKey names one row. A relay receives keys from the pending index;
// a dispatcher woken by a stream builds one from the row it was handed.
func NewOutboxKey(id domain.NewsletterId, version uint64, ordinal int) (OutboxKey, error) {
	return outboxKeyOf(id.String(), version, ordinal)
}

// NewsletterId is the document whose partition holds the row.
func (k OutboxKey) NewsletterId() domain.NewsletterId { return k.newsletter }

// AggregateVersion is the version whose commit wrote the row.
func (k OutboxKey) AggregateVersion() uint64 { return k.version }

// Ordinal is the row's position among the events of that version.
func (k OutboxKey) Ordinal() int { return k.ordinal }

// IsZero reports a key nobody built.
func (k OutboxKey) IsZero() bool { return k.newsletter.IsZero() }

// OutboxSortKey is SK=OUTBOX#V#<020d aggregateVersion>#<03d ordinal>, ordered
// by version and then ordinal.
func OutboxSortKey(version uint64, ordinal int) (keygrammar.SortKey, error) {
	return keygrammar.OutboxSortKey(version, ordinal)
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

// PendingOutboxPartitionKey is one partition of the worker-only pending
// outbox index: CELL#<cellId>#OUTBOX#<YYYY-MM-DD>#<shard>. It names a cell,
// never a scope.
func PendingOutboxPartitionKey(cell keygrammar.CellId, bucket keygrammar.TimeBucket, shard keygrammar.FixedBucket) (keygrammar.CellIndexKey, error) {
	if bucket.Scheme() != outboxTimeBuckets && !bucket.IsZero() {
		return keygrammar.CellIndexKey{}, &KeyError{detail: "the time bucket is not of the scheme of the pending outbox index"}
	}
	if shard.Scheme() != outboxShards && shard.String() != "" {
		return keygrammar.CellIndexKey{}, &KeyError{detail: "the shard is not of the scheme of the pending outbox index"}
	}
	return keygrammar.CellOutboxPartition(cell, bucket, shard)
}

// pendingOutboxSortKey is <next attempt key time>#TENANT#<t>#<eventId>.
func pendingOutboxSortKey(nextAttempt time.Time, scope sk.DataScope, eventId string) (keygrammar.SortKey, error) {
	id, err := keygrammar.ParseId(eventId)
	if err != nil {
		return keygrammar.SortKey{}, err
	}
	return keygrammar.CellOutboxSortKey(nextAttempt, scope, id)
}

// EventIdFor derives the identity of the fact one outbox row announces from
// the identity of the row itself: evt_ followed by 22 lower-case Crockford
// characters of SHA-256 over the document, version and ordinal. It is derived
// rather than minted so a reconstruction of the row from persisted state
// produces the same id (ADR-0004 clauses 3 and 5), and it is unique within the
// scope because the row is. The tenant is not an input: the same document id
// in two tenants carries the same event id, and only scope separates them, as
// it must.
func EventIdFor(id domain.NewsletterId, version uint64, ordinal int) (string, error) {
	if id.IsZero() || version == 0 || ordinal < 0 || ordinal > keygrammar.MaxOutboxOrdinal {
		return "", &KeyError{detail: "an event id needs a document, a committed version and an ordinal"}
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "newsletter\x00document\x00%s\x00%020d\x00%03d", id, version, ordinal))
	body := make([]byte, sk.OpaqueIdBodyLength)
	for i := range body {
		// 32 divides 256, so every character is equally likely.
		body[i] = crockford[int(sum[i])%len(crockford)]
	}
	out := eventIdPrefix + "_" + string(body)
	if err := sk.ValidateOpaqueId(eventIdPrefix, out); err != nil {
		return "", &KeyError{detail: "a derived event id does not match the opaque id grammar"}
	}
	return out, nil
}

// crockford is the opaque-id alphabet of the shared kernel: lower-case
// Crockford base32 without i, l, o and u.
const crockford = "0123456789abcdefghjkmnpqrstvwxyz"

// OutboxRecord is one SK=OUTBOX#V#<020d>#<03d> item: one domain event of one
// committed change, rendered at commit, with the integration message it
// implies when it crosses the context boundary. It is a tenant-owned base
// item, so it carries the inventory attribute from its first write (clause
// 11.7). OpsPK, OpsSK and NextAttemptAt are the sparse pending-index
// attributes: present from commit until dispatch on a row with a message, and
// never on a row without one.
type OutboxRecord struct {
	PK               string      `json:"pk"`
	SK               string      `json:"sk"`
	InvPK            string      `json:"invpk"`
	InvSK            string      `json:"invsk"`
	OpsPK            string      `json:"opspk,omitempty"`
	OpsSK            string      `json:"opssk,omitempty"`
	SchemaVersion    int         `json:"schemaVersion"`
	BucketScheme     int         `json:"bucketScheme"`
	TimeBucketScheme int         `json:"timeBucketScheme"`
	TenantId         string      `json:"tenantId"`
	NewsletterId     string      `json:"newsletterId"`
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

// Pending reports whether the row still waits for a relay.
func (r OutboxRecord) Pending() bool { return r.OpsPK != "" }

// EventRecord is one domain event as it was committed, in the vocabulary of
// this context. Only the fields the event carries are set.
//
// Version is the document version the fact is about (the new version, the one
// approved, the one whose approval was dropped, the one sent), not the
// aggregate version, which the row carries. Actor is the person who acted:
// the author of the version, who recorded the send, who archived. ApprovedBy
// is the person whose approval was given or dropped.
type EventRecord struct {
	Name        string `json:"name"`
	Title       string `json:"title,omitempty"`
	Version     uint64 `json:"version,omitempty"`
	ContentHash string `json:"contentHash,omitempty"`
	ItemCount   int    `json:"itemCount,omitempty"`
	Actor       string `json:"actor,omitempty"`
	Model       string `json:"model,omitempty"`
	ByModel     bool   `json:"byModel,omitempty"`
	DerivedFrom uint64 `json:"derivedFrom,omitempty"`
	ApprovedBy  string `json:"approvedBy,omitempty"`
	Reason      string `json:"reason,omitempty"`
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
	NewsletterId     string    `json:"newsletterId"`
	AggregateVersion uint64    `json:"aggregateVersion"`
	Ordinal          int       `json:"ordinal"`
	EventId          string    `json:"eventId"`
	NextAttemptAt    time.Time `json:"nextAttemptAt"`
}

// ProjectPendingIndex is the pending index entry a row projects, or false for
// a row that is not pending.
func ProjectPendingIndex(rec OutboxRecord) (PendingIndexEntry, bool) {
	if !rec.Pending() || rec.NextAttemptAt == nil {
		return PendingIndexEntry{}, false
	}
	return PendingIndexEntry{
		PK: rec.PK, SK: rec.SK, OpsPK: rec.OpsPK, OpsSK: rec.OpsSK,
		TenantId: rec.TenantId, NewsletterId: rec.NewsletterId, AggregateVersion: rec.AggregateVersion,
		Ordinal: rec.Ordinal, EventId: rec.EventId, NextAttemptAt: *rec.NextAttemptAt,
	}, true
}

// ToOutboxRecords maps the events of one commit to their rows, rendering every
// key, the event, and the message of the one fact that crosses the boundary,
// under the scope, cell and fences of that commit.
//
// The events must belong to the document and the scope, and announce versions
// the commit made: after expected (zero for a create) and at most the version
// of the document. Events of one version are numbered in the order given,
// which is the order the aggregate produced them. Each row is held to the item
// budget, and each message to the event contract budget, before any row is
// returned, so a refused commit writes nothing.
func ToOutboxRecords(scope sk.DataScope, cell keygrammar.CellId, fences sk.Epochs, doc *domain.NewsletterDocument, expected uint64, evts []domain.Event) ([]OutboxRecord, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, &KeyError{detail: "no newsletter to map"}
	}
	if cell.IsZero() {
		return nil, &KeyError{detail: "an outbox row names the cell that committed it"}
	}
	pk, err := DocumentPartitionKey(scope, doc.Id())
	if err != nil {
		return nil, err
	}
	origin := Origin{Placement: cell.String(), AuthorityEpoch: fences.Authority, TenantEpoch: tenantEpochOf(fences)}
	ordinals := map[uint64]int{}
	out := make([]OutboxRecord, 0, len(evts))
	for _, e := range evts {
		if e == nil {
			return nil, &KeyError{detail: "no event to map"}
		}
		if !e.Scope().Equal(scope) {
			return nil, &KeyError{detail: "a fact belonging to another scope cannot be written to this outbox"}
		}
		if e.AggregateType() != domain.AggregateNewsletter || e.AggregateId() != doc.Id().String() {
			return nil, &KeyError{detail: "the event belongs to another aggregate than the document it is committed with"}
		}
		version := e.AggregateVersion()
		if version <= expected || version > doc.Version() {
			return nil, &StorageError{Code: ErrIncompleteChange.Code, Detail: "an event announces a version this commit did not make"}
		}
		ordinal := ordinals[version]
		ordinals[version] = ordinal + 1
		sortKey, err := OutboxSortKey(version, ordinal)
		if err != nil {
			return nil, err
		}
		invPK, invSK, err := inventoryKeys(scope, pk, sortKey)
		if err != nil {
			return nil, err
		}
		eventId, err := EventIdFor(doc.Id(), version, ordinal)
		if err != nil {
			return nil, err
		}
		rendered, err := toEventRecord(e)
		if err != nil {
			return nil, err
		}
		rec := OutboxRecord{
			PK: pk.String(), SK: sortKey.String(), InvPK: invPK, InvSK: invSK,
			SchemaVersion: outboxSchemaVersion, BucketScheme: int(outboxShards), TimeBucketScheme: int(outboxTimeBuckets),
			TenantId: tenant, NewsletterId: doc.Id().String(),
			AggregateVersion: version, Ordinal: ordinal, EventId: eventId,
			EventName: e.EventName(), OccurredAt: e.OccurredAt().UTC(), Event: rendered,
		}
		publication, crosses, err := ToIntegrationEvent(scope, origin, eventId, e)
		if err != nil {
			return nil, err
		}
		if crosses {
			if err := rec.pend(scope, cell, publication, e.OccurredAt()); err != nil {
				return nil, err
			}
		}
		if err := checkItemBudget(rec); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, nil
}

// checkItemBudget holds one row to the item budget.
func checkItemBudget(rec OutboxRecord) error {
	raw, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("measuring an outbox row: %w", err)
	}
	if len(raw) > MaxItemBytes {
		return &StorageError{Code: ErrOverBudget.Code, Detail: fmt.Sprintf("an outbox row of %d bytes exceeds the %d-byte item budget", len(raw), MaxItemBytes)}
	}
	return nil
}

// pend encodes the message and sets the pending-index attributes. The first
// attempt is due when the fact occurred, which is the decision time of the
// commit itself, from the clock the aggregate was given.
func (r *OutboxRecord) pend(scope sk.DataScope, cell keygrammar.CellId, publication Publication, due time.Time) error {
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
	eventId, err := keygrammar.ParseId(r.EventId)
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
	opsSK, err := pendingOutboxSortKey(due, scope, r.EventId)
	if err != nil {
		return err
	}
	at := due.UTC()
	r.Message = string(encoded)
	r.OpsPK, r.OpsSK = opsPK.String(), opsSK.String()
	r.NextAttemptAt = &at
	return nil
}

// tenantEpochOf is the scope epoch of the envelope. The shared kernel fences
// lifecycle, authority, placement and recovery separately and the contract
// names one tenantEpoch without saying which: the lifecycle fence of the
// tenant is the reading taken here, as Content takes it (DKP-10), and it is
// the one mapping the owner of the contract should confirm.
func tenantEpochOf(fences sk.Epochs) uint64 { return fences.Lifecycle }

// toEventRecord renders one domain event in the vocabulary of this context.
func toEventRecord(e domain.Event) (EventRecord, error) {
	rec := EventRecord{Name: e.EventName()}
	switch v := e.(type) {
	case domain.Drafted:
		rec.Title = v.Title
	case domain.VersionCreated:
		rec.Version, rec.ContentHash, rec.ItemCount = v.Version.Number, v.Version.Hash, v.Version.ItemCount
		rec.Actor, rec.Model, rec.ByModel, rec.DerivedFrom = v.Version.Actor, v.Version.Model, v.Version.ByModel, v.Version.DerivedFrom
	case domain.Approved:
		rec.Version, rec.ApprovedBy, rec.ContentHash = v.Version, v.ApprovedBy, v.Hash
	case domain.ApprovalSuperseded:
		rec.Version, rec.ApprovedBy = v.Version, v.ApprovedBy
	case domain.Sent:
		rec.Version, rec.Actor, rec.ContentHash = v.Version, v.SentBy, v.Hash
	case domain.Archived:
		rec.Actor, rec.Reason = v.ArchivedBy, v.Reason
	default:
		// An event this mapper does not know would be stored as a name with
		// nothing behind it. Refusing it makes a new event type a mapping
		// change with a golden, not a silent loss.
		return EventRecord{}, &KeyError{detail: "an event of a type the outbox mapper does not render"}
	}
	return rec, nil
}

// outboxKeyOf rebuilds the typed key of a row from its stored identity.
func outboxKeyOf(newsletterId string, version uint64, ordinal int) (OutboxKey, error) {
	id, err := domain.ParseNewsletterId(newsletterId)
	if err != nil {
		return OutboxKey{}, &KeyError{detail: "an outbox entry names no valid newsletter"}
	}
	if version == 0 || ordinal < 0 || ordinal > keygrammar.MaxOutboxOrdinal {
		return OutboxKey{}, &KeyError{detail: "an outbox entry names no committed version or ordinal"}
	}
	return OutboxKey{newsletter: id, version: version, ordinal: ordinal}, nil
}

// outboxAddress renders the keys of one row from a scope and its typed key.
func outboxAddress(scope sk.DataScope, key OutboxKey) (string, string, error) {
	if key.IsZero() {
		return "", "", &KeyError{detail: "an outbox row is addressed by a key"}
	}
	pk, err := DocumentPartitionKey(scope, key.newsletter)
	if err != nil {
		return "", "", err
	}
	sortKey, err := OutboxSortKey(key.version, key.ordinal)
	if err != nil {
		return "", "", err
	}
	return pk.String(), sortKey.String(), nil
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

// OutboxMessage is one pending row reloaded under the scope of its tenant: the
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
func toPendingFact(entry PendingIndexEntry) (PendingFact, error) {
	parsed, err := keygrammar.ParseCellOutboxSortKey(entry.OpsSK)
	if err != nil {
		return PendingFact{}, err
	}
	if parsed.Tenant.String() != entry.TenantId || parsed.EventId.String() != entry.EventId {
		return PendingFact{}, &KeyError{detail: "a pending outbox entry has a sort key that disagrees with its projection"}
	}
	key, err := outboxKeyOf(entry.NewsletterId, entry.AggregateVersion, entry.Ordinal)
	if err != nil {
		return PendingFact{}, err
	}
	pk, sortKey, err := outboxAddress(parsed.Scope(), key)
	if err != nil {
		return PendingFact{}, err
	}
	if pk != entry.PK || sortKey != entry.SK {
		return PendingFact{}, &KeyError{detail: "a pending outbox entry points at a row its identity does not render"}
	}
	return PendingFact{Tenant: parsed.Tenant, Key: key, EventId: entry.EventId, NextAttempt: parsed.NextAttempt}, nil
}

// checkPendingRow is the scope revalidation of the relay: the row read under
// scope belongs to scope, is the row its key names, still carries a message,
// and the envelope of that message names the same tenant, event and aggregate.
func checkPendingRow(scope sk.DataScope, key OutboxKey, rec OutboxRecord) (OutboxMessage, error) {
	if rec.SchemaVersion != outboxSchemaVersion {
		return OutboxMessage{}, &KeyError{detail: "the stored outbox row has an unsupported schema version"}
	}
	if err := checkOwner(scope, rec.TenantId); err != nil {
		return OutboxMessage{}, err
	}
	pk, sortKey, err := outboxAddress(scope, key)
	if err != nil {
		return OutboxMessage{}, err
	}
	if rec.PK != pk || rec.SK != sortKey || rec.NewsletterId != key.newsletter.String() ||
		rec.AggregateVersion != key.version || rec.Ordinal != key.ordinal {
		return OutboxMessage{}, &KeyError{detail: "the stored outbox row is not the one its key names"}
	}
	if !rec.Pending() || rec.Message == "" {
		return OutboxMessage{}, ErrNotPending
	}
	encoded := []byte(rec.Message)
	envelope, err := events.Decode(encoded)
	if err != nil {
		return OutboxMessage{}, &KeyError{detail: "the stored message does not decode as an envelope"}
	}
	if envelope.Scope.Kind != "tenant" || envelope.Scope.TenantId != rec.TenantId ||
		envelope.EventId != rec.EventId || envelope.AggregateId != rec.NewsletterId ||
		envelope.AggregateVersion != rec.AggregateVersion {
		return OutboxMessage{}, &KeyError{detail: "the stored message names another scope, event or aggregate than its row"}
	}
	return OutboxMessage{Key: key, Envelope: envelope, Encoded: encoded}, nil
}
