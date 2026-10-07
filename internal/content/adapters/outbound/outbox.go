package outbound

import (
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The co-located semantic outbox (ADR-0003 clause 11.5, ADR-0004 clauses 4
// and 5; data key design slice DKP-10, backlog DKB-07).
//
//	outbox row   PK = TENANT#<t>#ARTICLE#<articleId>
//	             SK = OUTBOX#V#<020d aggregateVersion>#<03d ordinal>
//	pending idx  OPSPK = CELL#<cellId>#OUTBOX#<YYYY-MM-DD of next attempt>#<000>
//	             OPSSK = <next attempt key time>#TENANT#<t>#<eventId>
//	inventory    INVPK = TENANT#<t>#INVENTORY#<bucket>
//	             INVSK = ARTICLE#<articleId>#<PK>#<SK>
//
// An outbox row lives in the partition of the article whose transition it
// announces, and is written in that article's one-scope transaction with the
// condition that its sort key is absent. It is ordered by the aggregate
// version and an ordinal within that version, so no counter exists anywhere:
// two commits on two articles cannot collide, and a second commit of one
// version loses the condition.
//
// Every domain event the transaction produced gets a row, because the row is
// the durable record of that event: an enrichment proposal, for one, is stored
// nowhere else. The row renders the event at commit (Event). A row whose event
// crosses the context boundary also renders the integration message, the
// envelope with its payload, encoded at commit (Message): what is sent is then
// decided by the transaction, and the fences and cell it names are the
// commit's, never a relay's (ADR-0026 decision 8). Content exports two facts
// of its nine events (ADR-0022), so most rows carry no message.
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
	// outboxSchemaVersion is the stored shape of an outbox row. It moved from
	// 1 to 2 when the row left the tenant-wide TENANT#<t>#OUTBOX partition
	// for the article partition, lost its sequence and delivered flag, and
	// began to carry the rendered event, message and pending-index attributes.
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

// ErrNotPending is returned when a relay reloads or marks a row that is no
// longer pending: it was dispatched already, or it never carried a message.
// It is a conflict, never a reason to send again.
var ErrNotPending = &StorageError{Code: "editorial_outbox_not_pending"}

// OutboxKey addresses one outbox row within its tenant: the article, the
// aggregate version whose commit wrote it, and its ordinal within that
// version. It is not a key string: the relay hands it back with a scope, and
// the keys are rendered from both.
type OutboxKey struct {
	article domain.ArticleId
	version domain.Version
	ordinal int
}

// NewOutboxKey names one row. A relay receives keys from the pending index;
// a dispatcher woken by a stream builds one from the row it was handed.
func NewOutboxKey(id domain.ArticleId, version domain.Version, ordinal int) (OutboxKey, error) {
	return outboxKeyOf(id.String(), version.Uint(), ordinal)
}

// ArticleId is the article whose partition holds the row.
func (k OutboxKey) ArticleId() domain.ArticleId { return k.article }

// AggregateVersion is the version whose commit wrote the row.
func (k OutboxKey) AggregateVersion() domain.Version { return k.version }

// Ordinal is the row's position among the events of that version.
func (k OutboxKey) Ordinal() int { return k.ordinal }

// IsZero reports a key nobody built.
func (k OutboxKey) IsZero() bool { return k.article.IsZero() }

// OutboxSortKey is SK=OUTBOX#V#<020d aggregateVersion>#<03d ordinal>, ordered
// by version and then ordinal.
func OutboxSortKey(version domain.Version, ordinal int) (keygrammar.SortKey, error) {
	key, err := keygrammar.OutboxSortKey(version.Uint(), ordinal)
	if err != nil {
		return keygrammar.SortKey{}, keyFailure("an outbox sort key could not be rendered", err)
	}
	return key, nil
}

// PendingOutboxShards returns every fixed shard of the pending outbox index,
// in order. A relay reads all of them for each time bucket it covers.
func PendingOutboxShards() ([]keygrammar.FixedBucket, error) {
	shards, err := outboxShards.Buckets()
	if err != nil {
		return nil, keyFailure("the pending outbox shard scheme is unknown", err)
	}
	return shards, nil
}

// PendingOutboxBucket returns the pending outbox index time bucket that holds
// an entry next due at t. A relay walks a bounded horizon of these with
// TimeBucket.Next; the horizon is the relay's, not this adapter's.
func PendingOutboxBucket(t time.Time) (keygrammar.TimeBucket, error) {
	bucket, err := outboxTimeBuckets.BucketOf(t)
	if err != nil {
		return keygrammar.TimeBucket{}, keyFailure("a pending outbox time bucket could not be rendered", err)
	}
	return bucket, nil
}

// PendingOutboxPartitionKey is one partition of the worker-only pending
// outbox index: CELL#<cellId>#OUTBOX#<YYYY-MM-DD>#<shard>. It names a cell,
// never a scope.
func PendingOutboxPartitionKey(cell keygrammar.CellId, bucket keygrammar.TimeBucket, shard keygrammar.FixedBucket) (keygrammar.CellIndexKey, error) {
	if bucket.Scheme() != outboxTimeBuckets && !bucket.IsZero() {
		return keygrammar.CellIndexKey{}, &KeyError{detail: "the time bucket is not of the pending outbox index's scheme"}
	}
	if shard.Scheme() != outboxShards && shard.String() != "" {
		return keygrammar.CellIndexKey{}, &KeyError{detail: "the shard is not of the pending outbox index's scheme"}
	}
	key, err := keygrammar.CellOutboxPartition(cell, bucket, shard)
	if err != nil {
		return keygrammar.CellIndexKey{}, keyFailure("a pending outbox partition could not be rendered", err)
	}
	return key, nil
}

// pendingOutboxSortKey is <next attempt key time>#TENANT#<t>#<eventId>.
func pendingOutboxSortKey(nextAttempt time.Time, scope sk.DataScope, eventId string) (keygrammar.SortKey, error) {
	id, err := keygrammar.ParseId(eventId)
	if err != nil {
		return keygrammar.SortKey{}, keyFailure("a pending outbox entry needs a valid event id", err)
	}
	key, err := keygrammar.CellOutboxSortKey(nextAttempt, scope, id)
	if err != nil {
		return keygrammar.SortKey{}, keyFailure("a pending outbox sort key could not be rendered", err)
	}
	return key, nil
}

// EventIdFor derives the identity of the fact one outbox row announces from
// the row's own identity: evt_ followed by 22 lower-case Crockford characters
// of SHA-256 over the article, version and ordinal. It is derived rather than
// minted so a reconstruction of the row from persisted state produces the same
// id (ADR-0004 clauses 3 and 5), and it is unique within the scope because the
// row is. The tenant is not an input: the same article in two tenants carries
// the same event id, and only scope separates them, as it must.
func EventIdFor(id domain.ArticleId, version domain.Version, ordinal int) (string, error) {
	if id.IsZero() || version == 0 || ordinal < 0 || ordinal > keygrammar.MaxOutboxOrdinal {
		return "", &KeyError{detail: "an event id needs an article, a committed version and an ordinal"}
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "content\x00article\x00%s\x00%020d\x00%03d", id, version.Uint(), ordinal))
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

// OutboxRecord is one SK=OUTBOX#V#<020d>#<03d> item: one domain event of one
// committed transition, rendered at commit, with the integration message it
// implies when it crosses the context boundary. It is a tenant-owned base
// item, so it carries the inventory attribute from its first write (clause
// 11.7). OpsPK, OpsSK and NextAttemptAt are the sparse pending-index
// attributes: present from commit until dispatch on a row with a message, and
// never on a row without one.
type OutboxRecord struct {
	PK               string      `json:"pk" dynamodbav:"pk"`
	SK               string      `json:"sk" dynamodbav:"sk"`
	InvPK            string      `json:"invpk" dynamodbav:"invpk"`
	InvSK            string      `json:"invsk" dynamodbav:"invsk"`
	OpsPK            string      `json:"opspk,omitempty" dynamodbav:"opspk,omitempty"`
	OpsSK            string      `json:"opssk,omitempty" dynamodbav:"opssk,omitempty"`
	SchemaVersion    int         `json:"schemaVersion" dynamodbav:"schemaVersion"`
	BucketScheme     int         `json:"bucketScheme" dynamodbav:"bucketScheme"`
	TimeBucketScheme int         `json:"timeBucketScheme" dynamodbav:"timeBucketScheme"`
	TenantId         string      `json:"tenantId" dynamodbav:"tenantId"`
	ArticleId        string      `json:"articleId" dynamodbav:"articleId"`
	AggregateVersion uint64      `json:"aggregateVersion" dynamodbav:"aggregateVersion"`
	Ordinal          int         `json:"ordinal" dynamodbav:"ordinal"`
	EventId          string      `json:"eventId" dynamodbav:"eventId"`
	EventName        string      `json:"eventName" dynamodbav:"eventName"`
	OccurredAt       string      `json:"occurredAt" dynamodbav:"occurredAt"`
	Event            EventRecord `json:"event" dynamodbav:"event"`
	// Message is the encoded integration envelope with its payload, exactly
	// the bytes a relay sends. It is empty for an event that stays local.
	Message       string `json:"message,omitempty" dynamodbav:"message,omitempty"`
	NextAttemptAt string `json:"nextAttemptAt,omitempty" dynamodbav:"nextAttemptAt,omitempty"`
}

// Pending reports whether the row still waits for a relay.
func (r OutboxRecord) Pending() bool { return r.OpsPK != "" }

// EventRecord is one domain event as it was committed, in this context's own
// vocabulary. Only the fields the event carries are set.
type EventRecord struct {
	Name        string            `json:"name" dynamodbav:"name"`
	Revision    uint64            `json:"revision,omitempty" dynamodbav:"revision,omitempty"`
	Locale      string            `json:"locale,omitempty" dynamodbav:"locale,omitempty"`
	ContentHash string            `json:"contentHash,omitempty" dynamodbav:"contentHash,omitempty"`
	From        string            `json:"from,omitempty" dynamodbav:"from,omitempty"`
	To          string            `json:"to,omitempty" dynamodbav:"to,omitempty"`
	Actor       string            `json:"actor,omitempty" dynamodbav:"actor,omitempty"`
	Reason      string            `json:"reason,omitempty" dynamodbav:"reason,omitempty"`
	CoverAsset  string            `json:"coverAsset,omitempty" dynamodbav:"coverAsset,omitempty"`
	DecidedAt   string            `json:"decidedAt,omitempty" dynamodbav:"decidedAt,omitempty"`
	PublishedAt string            `json:"publishedAt,omitempty" dynamodbav:"publishedAt,omitempty"`
	Provenance  *ProvenanceRecord `json:"provenance,omitempty" dynamodbav:"provenance,omitempty"`
	Origin      *OriginRecord     `json:"origin,omitempty" dynamodbav:"origin,omitempty"`
	// Proposal is advisory model output, bounded by domain.MaxProposalBytes.
	Proposal string `json:"proposal,omitempty" dynamodbav:"proposal,omitempty"`
}

// ProvenanceRecord is who or what wrote a revision or a proposal.
type ProvenanceRecord struct {
	Kind          string `json:"kind" dynamodbav:"kind"`
	Actor         string `json:"actor,omitempty" dynamodbav:"actor,omitempty"`
	ModelProvider string `json:"modelProvider,omitempty" dynamodbav:"modelProvider,omitempty"`
	ModelName     string `json:"modelName,omitempty" dynamodbav:"modelName,omitempty"`
	ModelMode     string `json:"modelMode,omitempty" dynamodbav:"modelMode,omitempty"`
}

// PendingIndexEntry is what the pending outbox index holds for one pending
// row: its keys, the tenant it belongs to and the identity the relay reloads
// by. It models the index's INCLUDE projection: no event, no message.
type PendingIndexEntry struct {
	PK               string `json:"pk" dynamodbav:"pk"`
	SK               string `json:"sk" dynamodbav:"sk"`
	OpsPK            string `json:"opspk" dynamodbav:"opspk"`
	OpsSK            string `json:"opssk" dynamodbav:"opssk"`
	TenantId         string `json:"tenantId" dynamodbav:"tenantId"`
	ArticleId        string `json:"articleId" dynamodbav:"articleId"`
	AggregateVersion uint64 `json:"aggregateVersion" dynamodbav:"aggregateVersion"`
	Ordinal          int    `json:"ordinal" dynamodbav:"ordinal"`
	EventId          string `json:"eventId" dynamodbav:"eventId"`
	NextAttemptAt    string `json:"nextAttemptAt" dynamodbav:"nextAttemptAt"`
}

// ProjectPendingIndex is the pending index entry a row projects, or false for
// a row that is not pending.
func ProjectPendingIndex(rec OutboxRecord) (PendingIndexEntry, bool) {
	if !rec.Pending() {
		return PendingIndexEntry{}, false
	}
	return PendingIndexEntry{
		PK: rec.PK, SK: rec.SK, OpsPK: rec.OpsPK, OpsSK: rec.OpsSK,
		TenantId: rec.TenantId, ArticleId: rec.ArticleId, AggregateVersion: rec.AggregateVersion,
		Ordinal: rec.Ordinal, EventId: rec.EventId, NextAttemptAt: rec.NextAttemptAt,
	}, true
}

// ToOutboxRecords maps the events of one commit to their rows, rendering every
// key, the event, and the message of each fact that crosses the boundary,
// under the scope, cell and fences of that commit.
//
// The events must belong to the article and the scope, and announce versions
// the commit made: after expected (zero for a create) and at most the
// article's version. Events of one version are numbered in the order given,
// which is the order the aggregate produced them.
func ToOutboxRecords(scope sk.DataScope, cell keygrammar.CellId, fences sk.Epochs, article *domain.Article, expected domain.Version, evts []domain.Event) ([]OutboxRecord, error) {
	if err := requireTenant(scope); err != nil {
		return nil, err
	}
	if article == nil {
		return nil, &KeyError{detail: "no article to map"}
	}
	if cell.IsZero() {
		return nil, &KeyError{detail: "an outbox row names the cell that committed it"}
	}
	pk, err := ArticlePartitionKey(scope, article.Id())
	if err != nil {
		return nil, err
	}
	tenant, _ := scope.TenantId()
	origin := Origin{Placement: cell.String(), AuthorityEpoch: fences.Authority, TenantEpoch: tenantEpochOf(fences)}
	ordinals := map[domain.Version]int{}
	out := make([]OutboxRecord, 0, len(evts))
	for _, e := range evts {
		if e == nil {
			return nil, &KeyError{detail: "no event to map"}
		}
		if !e.Scope().Equal(scope) {
			return nil, &KeyError{detail: "the event does not belong to the scope it is being written under"}
		}
		if e.AggregateId() != article.Id() {
			return nil, &KeyError{detail: "the event belongs to another article than the one it is committed with"}
		}
		version := e.AggregateVersion()
		if version <= expected || version > article.Version() {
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
		eventId, err := EventIdFor(article.Id(), version, ordinal)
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
			TenantId: tenant.String(), ArticleId: article.Id().String(),
			AggregateVersion: version.Uint(), Ordinal: ordinal, EventId: eventId,
			EventName: e.EventName(), OccurredAt: formatTime(e.OccurredAt()), Event: rendered,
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
		out = append(out, rec)
	}
	return out, nil
}

// pend encodes the message and sets the pending-index attributes. The first
// attempt is due when the fact occurred, which is the commit's own decision
// time, from the clock the aggregate was given.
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
		return keyFailure("a pending outbox entry needs a valid event id", err)
	}
	shard, err := outboxShards.BucketFor(eventId)
	if err != nil {
		return keyFailure("a pending outbox entry could not be placed in a shard", err)
	}
	opsPK, err := PendingOutboxPartitionKey(cell, bucket, shard)
	if err != nil {
		return err
	}
	opsSK, err := pendingOutboxSortKey(due, scope, r.EventId)
	if err != nil {
		return err
	}
	r.Message = string(encoded)
	r.OpsPK, r.OpsSK = opsPK.String(), opsSK.String()
	r.NextAttemptAt = formatTime(due)
	return nil
}

// tenantEpochOf is the envelope's scope epoch. The shared kernel fences
// lifecycle, authority, placement and recovery separately and the contract
// names one "tenantEpoch" without saying which: the tenant's lifecycle fence
// is the reading taken here, as cmd/pipeline-worker took it before the
// message was rendered at commit, and it is the one mapping the contract's
// owner should confirm.
func tenantEpochOf(fences sk.Epochs) uint64 { return fences.Lifecycle }

// toEventRecord renders one domain event in this context's own vocabulary.
func toEventRecord(e domain.Event) (EventRecord, error) {
	rec := EventRecord{Name: e.EventName()}
	if change, ok := e.(interface{ Change() domain.StateChange }); ok {
		c := change.Change()
		rec.From, rec.To = string(c.From), string(c.To)
	}
	switch v := e.(type) {
	case domain.ArticleDrafted:
		rec.Revision, rec.Locale, rec.ContentHash = v.Revision.Uint(), v.Locale.String(), v.Hash.String()
		rec.Provenance = provenanceRecordOf(v.Provenance)
		if !v.Origin.IsZero() {
			rec.Origin = &OriginRecord{RawItemId: v.Origin.RawItemId(), SourcePolicyId: v.Origin.SourcePolicyId(), SourceHash: v.Origin.SourceHash().String()}
		}
	case domain.ArticleRevised:
		rec.Revision, rec.Locale, rec.ContentHash = v.Revision.Uint(), v.Locale.String(), v.Hash.String()
		rec.Provenance = provenanceRecordOf(v.Provenance)
	case domain.ArticleSubmittedForReview:
		rec.Revision, rec.Actor = v.Revision.Uint(), v.Actor.String()
	case domain.ArticleRejected:
		rec.Revision, rec.Actor, rec.Reason = v.Revision.Uint(), v.Actor.String(), v.Reason
	case domain.ArticleRevisionApproved:
		rec.Revision, rec.ContentHash, rec.CoverAsset, rec.Actor = v.Revision.Uint(), v.Hash.String(), v.CoverAsset.String(), v.Actor.String()
		rec.DecidedAt = formatTime(v.DecidedAt)
	case domain.ArticleApprovalWithdrawn:
		rec.Revision, rec.Actor = v.Revision.Uint(), v.Actor.String()
	case domain.ArticlePublished:
		rec.Revision, rec.ContentHash, rec.CoverAsset, rec.Actor = v.Revision.Uint(), v.Hash.String(), v.CoverAsset.String(), v.Actor.String()
		rec.PublishedAt = formatTime(v.PublishedAt)
	case domain.ArticleArchived:
		rec.Actor = v.Actor.String()
	case domain.EnrichmentProposed:
		rec.Revision, rec.Proposal = v.Revision.Uint(), v.Proposal
		rec.Provenance = provenanceRecordOf(v.Provenance)
	default:
		// An event this mapper does not know would be stored as a name with
		// nothing behind it. Refusing it makes a new event type a mapping
		// change with a golden, not a silent loss.
		return EventRecord{}, &KeyError{detail: "an event of a type the outbox mapper does not render"}
	}
	return rec, nil
}

func provenanceRecordOf(p domain.Provenance) *ProvenanceRecord {
	switch {
	case p.IsModel():
		return &ProvenanceRecord{Kind: "model", ModelProvider: p.Provider(), ModelName: p.Model(), ModelMode: p.Mode()}
	case p.IsService():
		return &ProvenanceRecord{Kind: "service", Actor: p.Actor().String()}
	case p.IsHuman():
		return &ProvenanceRecord{Kind: "human", Actor: p.Actor().String()}
	default:
		return nil
	}
}

// outboxKeyOf rebuilds a row's typed key from its stored identity.
func outboxKeyOf(articleId string, version uint64, ordinal int) (OutboxKey, error) {
	id, err := domain.ParseArticleId(articleId)
	if err != nil {
		return OutboxKey{}, &KeyError{detail: "an outbox entry names no valid article", cause: err}
	}
	if version == 0 || ordinal < 0 || ordinal > keygrammar.MaxOutboxOrdinal {
		return OutboxKey{}, &KeyError{detail: "an outbox entry names no committed version or ordinal"}
	}
	return OutboxKey{article: id, version: domain.Version(version), ordinal: ordinal}, nil
}

// PendingFact is one entry of the pending outbox index, as a relay sees it:
// routing, not authority. Tenant is read from the entry's sort key and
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
func toPendingFact(entry PendingIndexEntry) (PendingFact, error) {
	parsed, err := keygrammar.ParseCellOutboxSortKey(entry.OpsSK)
	if err != nil {
		return PendingFact{}, keyFailure("a pending outbox entry has a sort key this adapter did not render", err)
	}
	if parsed.Tenant.String() != entry.TenantId || parsed.EventId.String() != entry.EventId {
		return PendingFact{}, &KeyError{detail: "a pending outbox entry's sort key disagrees with its projection"}
	}
	key, err := outboxKeyOf(entry.ArticleId, entry.AggregateVersion, entry.Ordinal)
	if err != nil {
		return PendingFact{}, err
	}
	scope := parsed.Scope()
	pk, err := ArticlePartitionKey(scope, key.article)
	if err != nil {
		return PendingFact{}, err
	}
	sortKey, err := OutboxSortKey(key.version, key.ordinal)
	if err != nil {
		return PendingFact{}, err
	}
	if pk.String() != entry.PK || sortKey.String() != entry.SK {
		return PendingFact{}, &KeyError{detail: "a pending outbox entry points at a row its identity does not render"}
	}
	return PendingFact{Tenant: parsed.Tenant, Key: key, EventId: entry.EventId, NextAttempt: parsed.NextAttempt}, nil
}

// checkPendingRow is the relay's scope revalidation: the row read under scope
// belongs to scope, is the row its key names, still carries a message, and
// that message's envelope names the same tenant, event and aggregate.
func checkPendingRow(scope sk.DataScope, key OutboxKey, rec OutboxRecord) (OutboxMessage, error) {
	if rec.SchemaVersion != outboxSchemaVersion {
		return OutboxMessage{}, &KeyError{detail: "the stored outbox row has an unsupported schema version"}
	}
	if err := checkOwnership(scope, rec.TenantId, rec.PK, key.article); err != nil {
		return OutboxMessage{}, err
	}
	if rec.ArticleId != key.article.String() || rec.AggregateVersion != key.version.Uint() || rec.Ordinal != key.ordinal {
		return OutboxMessage{}, &KeyError{detail: "the stored outbox row is not the one its key names"}
	}
	if !rec.Pending() || rec.Message == "" {
		return OutboxMessage{}, ErrNotPending
	}
	encoded := []byte(rec.Message)
	envelope, err := events.Decode(encoded)
	if err != nil {
		return OutboxMessage{}, &KeyError{detail: "the stored message does not decode as an envelope", cause: err}
	}
	tenant, _ := scope.TenantId()
	if envelope.Scope.Kind != "tenant" || envelope.Scope.TenantId != tenant.String() ||
		envelope.EventId != rec.EventId || envelope.AggregateId != rec.ArticleId ||
		envelope.AggregateVersion != rec.AggregateVersion {
		return OutboxMessage{}, &KeyError{detail: "the stored message names another scope, event or aggregate than its row"}
	}
	return OutboxMessage{Key: key, Envelope: envelope, Encoded: encoded}, nil
}
