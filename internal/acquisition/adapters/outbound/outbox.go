package outbound

import (
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The co-located semantic outbox, tenant and platform separately (ADR-0003
// clause 11.5, ADR-0004 clauses 4 and 5; data key design slice DKP-13,
// backlog DKB-07). Every key is rendered by internal/platform/keygrammar.
//
// The tenant outbox lives in the tenant business-authority table (Store):
//
//	outbox row   PK = TENANT#<t>#SOURCE_POLICY#<policyId>   or
//	             PK = TENANT#<t>#ACQUISITION_RUN#<runId>
//	             SK = OUTBOX#V#<020d aggregateVersion>#<03d ordinal>
//	pending idx  OPSPK = CELL#<cellId>#OUTBOX#<YYYY-MM-DD of next attempt>#<000>
//	             OPSSK = <next attempt key time>#TENANT#<t>#<eventId>
//	inventory    INVPK = TENANT#<t>#INVENTORY#<bucket>
//	             INVSK = <TYPE>#<aggregateId>#<PK>#<SK>
//
// The platform outbox lives in the acquisition-reference table
// (ReferenceStore), beside the definition whose transition it announces:
//
//	outbox row   PK = PLATFORM#SOURCE#<definitionId>
//	             SK = OUTBOX#V#<020d aggregateVersion>#<03d ordinal>
//	pending idx  OPSPK = PLATFORM#OUTBOX#<YYYY-MM-DD of next attempt>#<000>
//	             OPSSK = <next attempt key time>#<eventId>
//
// A platform row carries no inventory attribute, because the inventory
// enumerates a tenant and a definition is no tenant's; and it never enters a
// cell index, which is tenant routing and never PlatformScope.
//
// A row lives in the partition of the aggregate whose transition it
// announces, and is written in that aggregate's one-scope transaction under
// the condition that its sort key is absent. It is ordered by aggregate
// version and an ordinal within that version, so no counter exists anywhere:
// two commits on two aggregates cannot collide, and a second commit of one
// version loses the condition.
//
// Every domain event the transaction produced gets a row, because the row is
// the durable record of that event. A row whose event crosses the context
// boundary also carries the integration message, encoded at commit from the
// commit's cell and fences (ADR-0026 decision 8), so what is sent is decided
// by the transaction and never by a relay. Acquisition exports two of its
// thirteen events, both tenant facts (ADR-0023): EVT-ACQ-001 raw item
// accepted, which Content's normalizer consumes, and the run-completed fact.
// No platform event is catalogued today, so no platform row pends yet; the
// platform index exists so that the first catalogued platform fact has a
// form to pend in that is not a tenant's.
//
// Only a row with a message carries the sparse pending attributes, set at
// commit and removed on dispatch, so a relay finds pending work through the
// index without a filter or a Scan, and reloads the base row under the scope
// the entry names before it sends anything (ADR-0003 clause 3).
//
// Delivery is at least once. A relay that sends and then fails to mark the row
// dispatched sends it again, with the same event id, because the id is derived
// from the row; consumers hold an inbox claim keyed by it (ADR-0004 clauses 6
// and 7). Nothing here claims exactly once.
const (
	// outboxSchemaVersion is the stored shape of an outbox row. It moved from
	// 1 to 2 when the row left the tenant-wide outbox partition for the
	// aggregate partition, lost its sequence and delivered flag, and began to
	// carry the rendered event, message, inventory and pending attributes.
	outboxSchemaVersion = 2

	// outboxShards is the fixed shard scheme of both pending indexes. Its
	// count is one (clause 11.6).
	outboxShards = keygrammar.BucketSchemeV1

	// outboxTimeBuckets is the time-bucket width of both pending indexes: one
	// UTC day (ADR-0003 clause 11.5 as amended for DKP-10 and DKP-13).
	outboxTimeBuckets = keygrammar.TimeBucketSchemeV1

	// eventIdPrefix is the opaque prefix of the event ids this context mints.
	eventIdPrefix = "evt"
)

// MaxMessageBytes bounds one encoded integration message: NFR-CAP-001 records
// event contracts at 64 KiB or an S3 reference (ADR-0004 clause 12). A commit
// whose fact would render larger is refused with ErrOverBudget rather than
// stored as a message no bus would carry.
//
// It is also the only bound on the source item id, object class and terminal
// reason a fact carries: the domain bounds none of them, and every one of them
// reaches its row only through an event that crosses, so a commit whose
// message fits holds each of them to under 64 KiB.
const MaxMessageBytes = 65_536

// StorageError is a refusal by a store that is neither a key problem nor a
// port error. Its Code is stable and its Detail never carries content.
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
	// ErrOverBudget: a message exceeds the event contract budget.
	ErrOverBudget = &StorageError{Code: "acquisition_item_over_budget"}
	// ErrIncompleteChange: an event announces a version the commit did not
	// make, so it has no row to be written to.
	ErrIncompleteChange = &StorageError{Code: "acquisition_change_incomplete"}
	// ErrNotPending: a relay reloaded or marked a row that is no longer
	// pending. It was dispatched already, or it never carried a message. It
	// is a conflict, never a reason to send again.
	ErrNotPending = &StorageError{Code: "acquisition_outbox_not_pending"}
)

// outboxAggregate is which of this context's aggregates a row belongs to.
type outboxAggregate uint8

const (
	outboxPolicy outboxAggregate = iota + 1
	outboxRun
	outboxDefinition
)

// The aggregate type names the domain events carry.
const (
	policyAggregateName     = "SourcePolicy"
	runAggregateName        = "AcquisitionRun"
	definitionAggregateName = "PlatformSourceDefinition"
)

func (a outboxAggregate) name() string {
	switch a {
	case outboxPolicy:
		return policyAggregateName
	case outboxRun:
		return runAggregateName
	case outboxDefinition:
		return definitionAggregateName
	default:
		return ""
	}
}

// OutboxKey addresses one outbox row within its scope: the aggregate, the
// version whose commit wrote it, and its ordinal within that version. It is
// not a key string: a relay hands it back with a scope, and the keys are
// rendered from both.
type OutboxKey struct {
	kind    outboxAggregate
	id      string
	version uint64
	ordinal int
}

// NewPolicyOutboxKey names one row of a tenant source policy.
func NewPolicyOutboxKey(id domain.SourcePolicyId, version uint64, ordinal int) (OutboxKey, error) {
	return outboxKeyOf(policyAggregateName, id.String(), version, ordinal)
}

// NewRunOutboxKey names one row of a tenant acquisition run.
func NewRunOutboxKey(id domain.RunId, version uint64, ordinal int) (OutboxKey, error) {
	return outboxKeyOf(runAggregateName, id.String(), version, ordinal)
}

// NewDefinitionOutboxKey names one row of a platform source definition.
func NewDefinitionOutboxKey(id domain.PlatformSourceDefinitionId, version uint64, ordinal int) (OutboxKey, error) {
	return outboxKeyOf(definitionAggregateName, id.String(), version, ordinal)
}

// AggregateType is the aggregate the row belongs to, in the domain's words.
func (k OutboxKey) AggregateType() string { return k.kind.name() }

// AggregateId is the aggregate whose partition holds the row.
func (k OutboxKey) AggregateId() string { return k.id }

// AggregateVersion is the version whose commit wrote the row.
func (k OutboxKey) AggregateVersion() uint64 { return k.version }

// Ordinal is the row's position among the events of that version.
func (k OutboxKey) Ordinal() int { return k.ordinal }

// IsZero reports a key nobody built.
func (k OutboxKey) IsZero() bool { return k.kind == 0 }

// IsPlatform reports a row of the platform outbox.
func (k OutboxKey) IsPlatform() bool { return k.kind == outboxDefinition }

// partition renders the aggregate partition the row lives in, under scope. The
// builders refuse the wrong kind of scope for the aggregate.
func (k OutboxKey) partition(scope sk.DataScope) (keygrammar.PartitionKey, error) {
	switch k.kind {
	case outboxPolicy:
		id, err := domain.ParseSourcePolicyId(k.id)
		if err != nil {
			return keygrammar.PartitionKey{}, err
		}
		return PolicyPartitionKey(scope, id)
	case outboxRun:
		id, err := domain.ParseRunId(k.id)
		if err != nil {
			return keygrammar.PartitionKey{}, err
		}
		return RunPartitionKey(scope, id)
	case outboxDefinition:
		id, err := domain.ParsePlatformSourceDefinitionId(k.id)
		if err != nil {
			return keygrammar.PartitionKey{}, err
		}
		return DefinitionPartitionKey(scope, id)
	default:
		return keygrammar.PartitionKey{}, &KeyError{detail: "an outbox row is addressed by a key"}
	}
}

// address renders one row's base keys from a scope and its typed key.
func (k OutboxKey) address(scope sk.DataScope) (string, string, error) {
	if k.IsZero() {
		return "", "", &KeyError{detail: "an outbox row is addressed by a key"}
	}
	pk, err := k.partition(scope)
	if err != nil {
		return "", "", err
	}
	sortKey, err := OutboxSortKey(k.version, k.ordinal)
	if err != nil {
		return "", "", err
	}
	return pk.String(), sortKey.String(), nil
}

// outboxKeyOf rebuilds a row's typed key from its stored identity.
func outboxKeyOf(aggregateType, aggregateId string, version uint64, ordinal int) (OutboxKey, error) {
	var kind outboxAggregate
	var err error
	switch aggregateType {
	case policyAggregateName:
		kind = outboxPolicy
		_, err = domain.ParseSourcePolicyId(aggregateId)
	case runAggregateName:
		kind = outboxRun
		_, err = domain.ParseRunId(aggregateId)
	case definitionAggregateName:
		kind = outboxDefinition
		_, err = domain.ParsePlatformSourceDefinitionId(aggregateId)
	default:
		return OutboxKey{}, &KeyError{detail: "an outbox entry names an aggregate type this context does not have"}
	}
	if err != nil {
		return OutboxKey{}, &KeyError{detail: "an outbox entry names no valid aggregate"}
	}
	if version == 0 || ordinal < 0 || ordinal > keygrammar.MaxOutboxOrdinal {
		return OutboxKey{}, &KeyError{detail: "an outbox entry names no committed version or ordinal"}
	}
	return OutboxKey{kind: kind, id: aggregateId, version: version, ordinal: ordinal}, nil
}

// OutboxSortKey is SK=OUTBOX#V#<020d aggregateVersion>#<03d ordinal>, ordered
// by version and then ordinal. Tenant and platform rows share the form.
func OutboxSortKey(version uint64, ordinal int) (keygrammar.SortKey, error) {
	return keygrammar.OutboxSortKey(version, ordinal)
}

// EventIdFor derives the identity of the fact one outbox row announces from
// the row's own identity: evt_ followed by 22 lower-case Crockford characters
// of SHA-256 over the context, the aggregate, its version and the ordinal. It
// is derived rather than minted, so a reconstruction of the row from
// persisted state, and every redelivery of its message, carries the same id
// (ADR-0004 clauses 3 and 5); the stand-in relay that minted a fresh id per
// delivery made every redelivery a new message to Content's inbox. The scope
// is not an input: the same aggregate in two tenants carries the same event
// id, and only scope separates them, as it must.
func EventIdFor(key OutboxKey) (string, error) {
	if key.IsZero() || key.version == 0 || key.ordinal < 0 || key.ordinal > keygrammar.MaxOutboxOrdinal {
		return "", &KeyError{detail: "an event id needs an aggregate, a committed version and an ordinal"}
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "acquisition\x00%s\x00%s\x00%020d\x00%03d", key.kind.name(), key.id, key.version, key.ordinal))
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

// crockford is the kernel's opaque-id alphabet: lower-case Crockford base32
// without i, l, o and u.
const crockford = "0123456789abcdefghjkmnpqrstvwxyz"

// OutboxRecord is one tenant SK=OUTBOX#V#<020d>#<03d> item: one domain event of
// one committed transition, rendered at commit, with the integration message
// it implies when it crosses the context boundary. It is a tenant-owned base
// item, so it carries the inventory attribute from its first write (clause
// 11.7). OPSPK, OPSSK and NextAttemptAt are the sparse pending-index
// attributes: present from commit until dispatch on a row with a message, and
// never on a row without one.
type OutboxRecord struct {
	PK               string      `json:"PK" dynamodbav:"PK"`
	SK               string      `json:"SK" dynamodbav:"SK"`
	INVPK            string      `json:"INVPK" dynamodbav:"INVPK"`
	INVSK            string      `json:"INVSK" dynamodbav:"INVSK"`
	OPSPK            string      `json:"OPSPK,omitempty" dynamodbav:"OPSPK,omitempty"`
	OPSSK            string      `json:"OPSSK,omitempty" dynamodbav:"OPSSK,omitempty"`
	SchemaVersion    int         `json:"schemaVersion" dynamodbav:"schemaVersion"`
	BucketScheme     int         `json:"bucketScheme" dynamodbav:"bucketScheme"`
	TimeBucketScheme int         `json:"timeBucketScheme" dynamodbav:"timeBucketScheme"`
	TenantId         string      `json:"tenantId" dynamodbav:"tenantId"`
	AggregateType    string      `json:"aggregateType" dynamodbav:"aggregateType"`
	AggregateId      string      `json:"aggregateId" dynamodbav:"aggregateId"`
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
func (r OutboxRecord) Pending() bool { return r.OPSPK != "" }

// PlatformOutboxRecord is one platform SK=OUTBOX#V#<020d>#<03d> item in a
// definition's partition of the acquisition-reference table. It is the
// tenant row without a tenant: no tenantId and no inventory attribute. Its
// pending attributes, when it has a message, name the platform pending index,
// never a cell.
type PlatformOutboxRecord struct {
	PK               string      `json:"PK" dynamodbav:"PK"`
	SK               string      `json:"SK" dynamodbav:"SK"`
	OPSPK            string      `json:"OPSPK,omitempty" dynamodbav:"OPSPK,omitempty"`
	OPSSK            string      `json:"OPSSK,omitempty" dynamodbav:"OPSSK,omitempty"`
	SchemaVersion    int         `json:"schemaVersion" dynamodbav:"schemaVersion"`
	BucketScheme     int         `json:"bucketScheme" dynamodbav:"bucketScheme"`
	TimeBucketScheme int         `json:"timeBucketScheme" dynamodbav:"timeBucketScheme"`
	AggregateType    string      `json:"aggregateType" dynamodbav:"aggregateType"`
	AggregateId      string      `json:"aggregateId" dynamodbav:"aggregateId"`
	AggregateVersion uint64      `json:"aggregateVersion" dynamodbav:"aggregateVersion"`
	Ordinal          int         `json:"ordinal" dynamodbav:"ordinal"`
	EventId          string      `json:"eventId" dynamodbav:"eventId"`
	EventName        string      `json:"eventName" dynamodbav:"eventName"`
	OccurredAt       string      `json:"occurredAt" dynamodbav:"occurredAt"`
	Event            EventRecord `json:"event" dynamodbav:"event"`
	Message          string      `json:"message,omitempty" dynamodbav:"message,omitempty"`
	NextAttemptAt    string      `json:"nextAttemptAt,omitempty" dynamodbav:"nextAttemptAt,omitempty"`
}

// Pending reports whether the row still waits for a relay.
func (r PlatformOutboxRecord) Pending() bool { return r.OPSPK != "" }

// EventRecord is one domain event as it was committed, in this context's own
// vocabulary. Only the fields the event carries are set; Enabled and
// ItemCount are pointers because false and zero are facts, not absences.
type EventRecord struct {
	Name           string  `json:"name" dynamodbav:"name"`
	Key            string  `json:"key,omitempty" dynamodbav:"key,omitempty"`
	Method         string  `json:"method,omitempty" dynamodbav:"method,omitempty"`
	SourceType     string  `json:"sourceType,omitempty" dynamodbav:"sourceType,omitempty"`
	Enabled        *bool   `json:"enabled,omitempty" dynamodbav:"enabled,omitempty"`
	PolicyId       string  `json:"policyId,omitempty" dynamodbav:"policyId,omitempty"`
	PolicyVersion  uint64  `json:"policyVersion,omitempty" dynamodbav:"policyVersion,omitempty"`
	BatchLimit     uint32  `json:"batchLimit,omitempty" dynamodbav:"batchLimit,omitempty"`
	Outcome        string  `json:"outcome,omitempty" dynamodbav:"outcome,omitempty"`
	ItemCount      *uint32 `json:"itemCount,omitempty" dynamodbav:"itemCount,omitempty"`
	TerminalReason string  `json:"terminalReason,omitempty" dynamodbav:"terminalReason,omitempty"`
	RawItemId      string  `json:"rawItemId,omitempty" dynamodbav:"rawItemId,omitempty"`
	RunId          string  `json:"runId,omitempty" dynamodbav:"runId,omitempty"`
	SourceItemId   string  `json:"sourceItemId,omitempty" dynamodbav:"sourceItemId,omitempty"`
	ContentHash    string  `json:"contentHash,omitempty" dynamodbav:"contentHash,omitempty"`
	ObjectClass    string  `json:"objectClass,omitempty" dynamodbav:"objectClass,omitempty"`
	FetchedAt      string  `json:"fetchedAt,omitempty" dynamodbav:"fetchedAt,omitempty"`
}

// toEventRecord renders one domain event in this context's own vocabulary.
func toEventRecord(e domain.Event) (EventRecord, error) {
	rec := EventRecord{Name: e.EventName()}
	switch v := e.(type) {
	case domain.PlatformSourceDefined:
		rec.Key, rec.Method, rec.SourceType = v.Key.String(), v.Method.String(), v.SourceType.String()
	case domain.PlatformSourceChanged:
		enabled := v.Enabled
		rec.Key, rec.Enabled = v.Key.String(), &enabled
	case domain.SourcePolicyRegistered:
		rec.Key, rec.Method = v.Key.String(), v.Method.String()
	case domain.SourcePolicyChanged:
		enabled := v.Enabled
		rec.Key, rec.Enabled = v.Key.String(), &enabled
	case domain.RunAccepted:
		rec.PolicyId, rec.PolicyVersion, rec.BatchLimit = v.PolicyId.String(), v.PolicyVersion, v.BatchLimit
	case domain.RunStarted:
		rec.PolicyId = v.PolicyId.String()
	case domain.RunFinished:
		count := v.ItemCount
		rec.PolicyId, rec.PolicyVersion, rec.Outcome = v.PolicyId.String(), v.PolicyVersion, v.Outcome.String()
		rec.ItemCount, rec.TerminalReason = &count, v.TerminalReason
	case domain.RawItemAccepted:
		rec.RawItemId, rec.RunId, rec.PolicyId = v.RawItemId.String(), v.RunId.String(), v.PolicyId.String()
		rec.SourceItemId, rec.ContentHash, rec.ObjectClass = v.SourceItemId, v.ContentHash.String(), v.ObjectClass
		rec.FetchedAt = v.FetchedAt.UTC().Format(stamp)
	default:
		// An event this mapper does not know would be stored as a name with
		// nothing behind it. Refusing it makes a new event type a mapping
		// change with a golden, not a silent loss.
		return EventRecord{}, &KeyError{detail: "an event of a type the outbox mapper does not render"}
	}
	return rec, nil
}

// aggregateRef is the aggregate one commit writes: its kind and id, its
// rendered partition, and its version after the commit.
type aggregateRef struct {
	kind    outboxAggregate
	id      string
	pk      keygrammar.PartitionKey
	version uint64
}

// stagedEvent is one event of a commit with the row identity it gets.
type stagedEvent struct {
	event   domain.Event
	key     OutboxKey
	sortKey keygrammar.SortKey
	eventId string
}

// stageEvents numbers the events of one commit and checks each belongs to it:
// the scope, the aggregate, and a version the commit made, after expected
// (zero for a create) and at most the aggregate's version. Events of one
// version are numbered in the order given, which is the order the aggregate
// produced them. Nothing is written by a caller until every event passed.
func stageEvents(scope sk.DataScope, ref aggregateRef, expected uint64, evts []domain.Event) ([]stagedEvent, error) {
	ordinals := map[uint64]int{}
	out := make([]stagedEvent, 0, len(evts))
	for _, e := range evts {
		if e == nil {
			return nil, &KeyError{detail: "no event to map"}
		}
		if !e.Scope().Equal(scope) {
			return nil, &KeyError{detail: "the event belongs to a different scope than the one it is being written under"}
		}
		if e.AggregateType() != ref.kind.name() || e.AggregateId() != ref.id {
			return nil, &KeyError{detail: "the event belongs to another aggregate than the one it is committed with"}
		}
		version := e.AggregateVersion()
		if version <= expected || version > ref.version {
			return nil, &StorageError{Code: ErrIncompleteChange.Code, Detail: "an event announces a version this commit did not make"}
		}
		ordinal := ordinals[version]
		ordinals[version] = ordinal + 1
		key, err := outboxKeyOf(ref.kind.name(), ref.id, version, ordinal)
		if err != nil {
			return nil, err
		}
		sortKey, err := OutboxSortKey(version, ordinal)
		if err != nil {
			return nil, err
		}
		eventId, err := EventIdFor(key)
		if err != nil {
			return nil, err
		}
		out = append(out, stagedEvent{event: e, key: key, sortKey: sortKey, eventId: eventId})
	}
	return out, nil
}

// translator maps a domain event onto the integration fact it implies.
// ToIntegrationEvent is the only one a store is built with.
type translator func(sk.DataScope, Origin, string, domain.Event) (Publication, bool, error)

// toOutboxRecords maps the events of one tenant commit to their rows,
// rendering every key, the event, and the message of each fact that crosses
// the boundary, under the scope, cell and fences of that commit.
func toOutboxRecords(scope sk.DataScope, cell keygrammar.CellId, fences sk.Epochs, ref aggregateRef, expected uint64, evts []domain.Event) ([]OutboxRecord, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return nil, err
	}
	if cell.IsZero() {
		return nil, &KeyError{detail: "an outbox row names the cell that committed it"}
	}
	if ref.kind == outboxDefinition {
		return nil, &KeyError{detail: "a platform definition has no tenant outbox"}
	}
	staged, err := stageEvents(scope, ref, expected, evts)
	if err != nil {
		return nil, err
	}
	origin := Origin{Placement: cell.String(), AuthorityEpoch: fences.Authority, TenantEpoch: tenantEpochOf(fences)}
	out := make([]OutboxRecord, 0, len(staged))
	for _, s := range staged {
		invPK, invSK, err := inventoryEntry(scope, ref.pk, s.sortKey)
		if err != nil {
			return nil, err
		}
		rendered, err := toEventRecord(s.event)
		if err != nil {
			return nil, err
		}
		rec := OutboxRecord{
			PK: ref.pk.String(), SK: s.sortKey.String(), INVPK: invPK.String(), INVSK: invSK.String(),
			SchemaVersion: outboxSchemaVersion, BucketScheme: int(outboxShards), TimeBucketScheme: int(outboxTimeBuckets),
			TenantId: tenant.String(), AggregateType: s.key.AggregateType(), AggregateId: s.key.id,
			AggregateVersion: s.key.version, Ordinal: s.key.ordinal, EventId: s.eventId,
			EventName: s.event.EventName(), OccurredAt: s.event.OccurredAt().UTC().Format(stamp), Event: rendered,
		}
		publication, crosses, err := ToIntegrationEvent(scope, origin, s.eventId, s.event)
		if err != nil {
			return nil, err
		}
		if crosses {
			message, at, err := renderMessage(publication, "tenant", s.event.OccurredAt())
			if err != nil {
				return nil, err
			}
			opsPK, opsSK, err := tenantPending(scope, cell, s.eventId, s.event.OccurredAt())
			if err != nil {
				return nil, err
			}
			rec.Message, rec.OPSPK, rec.OPSSK, rec.NextAttemptAt = message, opsPK, opsSK, at
		}
		out = append(out, rec)
	}
	return out, nil
}

// toPlatformOutboxRecords maps the events of one platform commit to their
// rows. It is the tenant mapper without a tenant: no inventory attribute, and
// a message, when the translator says the event crosses, pends in the
// platform index. No platform event crosses under ToIntegrationEvent today.
func toPlatformOutboxRecords(scope sk.DataScope, cell keygrammar.CellId, fences sk.Epochs, ref aggregateRef, expected uint64, evts []domain.Event, translate translator) ([]PlatformOutboxRecord, error) {
	if err := scope.Validate(); err != nil {
		return nil, ErrUnscoped
	}
	if !scope.IsPlatform() || ref.kind != outboxDefinition {
		return nil, &KeyError{detail: "the platform outbox holds platform definitions only, under the platform scope"}
	}
	if cell.IsZero() {
		return nil, &KeyError{detail: "an outbox row names the cell that committed it"}
	}
	if translate == nil {
		translate = ToIntegrationEvent
	}
	staged, err := stageEvents(scope, ref, expected, evts)
	if err != nil {
		return nil, err
	}
	origin := Origin{Placement: cell.String(), AuthorityEpoch: fences.Authority}
	out := make([]PlatformOutboxRecord, 0, len(staged))
	for _, s := range staged {
		rendered, err := toEventRecord(s.event)
		if err != nil {
			return nil, err
		}
		rec := PlatformOutboxRecord{
			PK: ref.pk.String(), SK: s.sortKey.String(),
			SchemaVersion: outboxSchemaVersion, BucketScheme: int(outboxShards), TimeBucketScheme: int(outboxTimeBuckets),
			AggregateType: s.key.AggregateType(), AggregateId: s.key.id,
			AggregateVersion: s.key.version, Ordinal: s.key.ordinal, EventId: s.eventId,
			EventName: s.event.EventName(), OccurredAt: s.event.OccurredAt().UTC().Format(stamp), Event: rendered,
		}
		publication, crosses, err := translate(scope, origin, s.eventId, s.event)
		if err != nil {
			return nil, err
		}
		if crosses {
			message, at, err := renderMessage(publication, "platform", s.event.OccurredAt())
			if err != nil {
				return nil, err
			}
			opsPK, opsSK, err := platformPending(scope, s.eventId, s.event.OccurredAt())
			if err != nil {
				return nil, err
			}
			rec.Message, rec.OPSPK, rec.OPSSK, rec.NextAttemptAt = message, opsPK, opsSK, at
		}
		out = append(out, rec)
	}
	return out, nil
}

// renderMessage encodes a publication at commit and holds it to the event
// contract budget. The envelope must name the kind of scope the row is
// written under: a platform row never carries a tenant message, nor a tenant
// row a platform one. The first attempt is due when the fact occurred, the
// commit's own decision time from the clock the aggregate was given.
func renderMessage(publication Publication, scopeKind string, due time.Time) (string, string, error) {
	if publication.Envelope.Scope.Kind != scopeKind {
		return "", "", &KeyError{detail: "a message names another kind of scope than the row it is committed in"}
	}
	encoded, err := events.Encode(publication.Envelope, publication.Payload)
	if err != nil {
		return "", "", fmt.Errorf("rendering the integration message: %w", err)
	}
	if len(encoded) > MaxMessageBytes {
		return "", "", &StorageError{Code: ErrOverBudget.Code, Detail: fmt.Sprintf("an integration message of %d bytes exceeds the %d-byte event contract budget", len(encoded), MaxMessageBytes)}
	}
	return string(encoded), due.UTC().Format(stamp), nil
}

// pendingPlacement is where an entry for eventId first due at due is filed:
// the day bucket of due, and the shard placed by the event id,
// deterministically, so an entry never moves between shards. Under the first
// scheme there is one shard.
func pendingPlacement(eventId string, due time.Time) (keygrammar.TimeBucket, keygrammar.FixedBucket, keygrammar.Id, error) {
	bucket, err := PendingOutboxBucket(due)
	if err != nil {
		return keygrammar.TimeBucket{}, keygrammar.FixedBucket{}, keygrammar.Id{}, err
	}
	id, err := keygrammar.ParseId(eventId)
	if err != nil {
		return keygrammar.TimeBucket{}, keygrammar.FixedBucket{}, keygrammar.Id{}, err
	}
	shard, err := outboxShards.BucketFor(id)
	if err != nil {
		return keygrammar.TimeBucket{}, keygrammar.FixedBucket{}, keygrammar.Id{}, err
	}
	return bucket, shard, id, nil
}

// tenantPending renders the cell index attributes of a pending tenant row.
func tenantPending(scope sk.DataScope, cell keygrammar.CellId, eventId string, due time.Time) (string, string, error) {
	bucket, shard, id, err := pendingPlacement(eventId, due)
	if err != nil {
		return "", "", err
	}
	opsPK, err := PendingOutboxPartitionKey(cell, bucket, shard)
	if err != nil {
		return "", "", err
	}
	opsSK, err := keygrammar.CellOutboxSortKey(due, scope, id)
	if err != nil {
		return "", "", err
	}
	return opsPK.String(), opsSK.String(), nil
}

// platformPending renders the platform index attributes of a pending
// platform row.
func platformPending(scope sk.DataScope, eventId string, due time.Time) (string, string, error) {
	bucket, shard, id, err := pendingPlacement(eventId, due)
	if err != nil {
		return "", "", err
	}
	opsPK, err := PlatformPendingOutboxPartitionKey(scope, bucket, shard)
	if err != nil {
		return "", "", err
	}
	opsSK, err := keygrammar.PlatformOutboxSortKey(due, scope, id)
	if err != nil {
		return "", "", err
	}
	return opsPK.String(), opsSK.String(), nil
}

// tenantEpochOf is the envelope's scope epoch. The shared kernel fences
// lifecycle, authority, placement and recovery separately and the contract
// names one tenantEpoch without saying which: the tenant's lifecycle fence is
// the reading taken here, as Content takes it, and it is the one mapping the
// contract's owner should confirm.
func tenantEpochOf(fences sk.Epochs) uint64 { return fences.Lifecycle }

// --- the pending indexes ------------------------------------------------------

// PendingOutboxShards returns every fixed shard of the pending outbox indexes,
// in order. A relay reads all of them for each time bucket it covers.
func PendingOutboxShards() ([]keygrammar.FixedBucket, error) {
	return outboxShards.Buckets()
}

// PendingOutboxBucket returns the pending outbox time bucket that holds an
// entry next due at t. A relay walks a bounded horizon of these with
// TimeBucket.Next; the horizon is the relay's, not this adapter's.
func PendingOutboxBucket(t time.Time) (keygrammar.TimeBucket, error) {
	return outboxTimeBuckets.BucketOf(t)
}

// checkPendingScheme refuses a bucket or shard of another scheme.
func checkPendingScheme(bucket keygrammar.TimeBucket, shard keygrammar.FixedBucket) error {
	if bucket.Scheme() != outboxTimeBuckets && !bucket.IsZero() {
		return &KeyError{detail: "the time bucket is not of the pending outbox index's scheme"}
	}
	if shard.Scheme() != outboxShards && shard.String() != "" {
		return &KeyError{detail: "the shard is not of the pending outbox index's scheme"}
	}
	return nil
}

// PendingOutboxPartitionKey is one partition of the worker-only tenant
// pending outbox index: CELL#<cellId>#OUTBOX#<YYYY-MM-DD>#<shard>. It names a
// cell, never a scope.
func PendingOutboxPartitionKey(cell keygrammar.CellId, bucket keygrammar.TimeBucket, shard keygrammar.FixedBucket) (keygrammar.CellIndexKey, error) {
	if err := checkPendingScheme(bucket, shard); err != nil {
		return keygrammar.CellIndexKey{}, err
	}
	return keygrammar.CellOutboxPartition(cell, bucket, shard)
}

// PlatformPendingOutboxPartitionKey is one partition of the platform pending
// outbox index: PLATFORM#OUTBOX#<YYYY-MM-DD>#<shard>. It refuses a tenant
// scope.
func PlatformPendingOutboxPartitionKey(scope sk.DataScope, bucket keygrammar.TimeBucket, shard keygrammar.FixedBucket) (keygrammar.IndexKey, error) {
	if err := checkPendingScheme(bucket, shard); err != nil {
		return keygrammar.IndexKey{}, err
	}
	return keygrammar.PlatformOutboxPartition(scope, bucket, shard)
}

// PendingIndexEntry is what the tenant pending outbox index holds for one
// pending row: its keys, the tenant it belongs to and the identity the relay
// reloads by. It models the index's INCLUDE projection: no event, no message.
type PendingIndexEntry struct {
	PK               string `json:"PK" dynamodbav:"PK"`
	SK               string `json:"SK" dynamodbav:"SK"`
	OPSPK            string `json:"OPSPK" dynamodbav:"OPSPK"`
	OPSSK            string `json:"OPSSK" dynamodbav:"OPSSK"`
	TenantId         string `json:"tenantId" dynamodbav:"tenantId"`
	AggregateType    string `json:"aggregateType" dynamodbav:"aggregateType"`
	AggregateId      string `json:"aggregateId" dynamodbav:"aggregateId"`
	AggregateVersion uint64 `json:"aggregateVersion" dynamodbav:"aggregateVersion"`
	Ordinal          int    `json:"ordinal" dynamodbav:"ordinal"`
	EventId          string `json:"eventId" dynamodbav:"eventId"`
	NextAttemptAt    string `json:"nextAttemptAt" dynamodbav:"nextAttemptAt"`
}

// PlatformPendingIndexEntry is the platform pending outbox index's INCLUDE
// projection of one pending platform row. It names no tenant.
type PlatformPendingIndexEntry struct {
	PK               string `json:"PK" dynamodbav:"PK"`
	SK               string `json:"SK" dynamodbav:"SK"`
	OPSPK            string `json:"OPSPK" dynamodbav:"OPSPK"`
	OPSSK            string `json:"OPSSK" dynamodbav:"OPSSK"`
	AggregateType    string `json:"aggregateType" dynamodbav:"aggregateType"`
	AggregateId      string `json:"aggregateId" dynamodbav:"aggregateId"`
	AggregateVersion uint64 `json:"aggregateVersion" dynamodbav:"aggregateVersion"`
	Ordinal          int    `json:"ordinal" dynamodbav:"ordinal"`
	EventId          string `json:"eventId" dynamodbav:"eventId"`
	NextAttemptAt    string `json:"nextAttemptAt" dynamodbav:"nextAttemptAt"`
}

// ProjectPendingIndex is the pending index entry a tenant row projects, or
// false for a row that is not pending.
func ProjectPendingIndex(rec OutboxRecord) (PendingIndexEntry, bool) {
	if !rec.Pending() {
		return PendingIndexEntry{}, false
	}
	return PendingIndexEntry{
		PK: rec.PK, SK: rec.SK, OPSPK: rec.OPSPK, OPSSK: rec.OPSSK, TenantId: rec.TenantId,
		AggregateType: rec.AggregateType, AggregateId: rec.AggregateId, AggregateVersion: rec.AggregateVersion,
		Ordinal: rec.Ordinal, EventId: rec.EventId, NextAttemptAt: rec.NextAttemptAt,
	}, true
}

// ProjectPlatformPendingIndex is the platform pending index entry a platform
// row projects, or false for a row that is not pending.
func ProjectPlatformPendingIndex(rec PlatformOutboxRecord) (PlatformPendingIndexEntry, bool) {
	if !rec.Pending() {
		return PlatformPendingIndexEntry{}, false
	}
	return PlatformPendingIndexEntry{
		PK: rec.PK, SK: rec.SK, OPSPK: rec.OPSPK, OPSSK: rec.OPSSK,
		AggregateType: rec.AggregateType, AggregateId: rec.AggregateId, AggregateVersion: rec.AggregateVersion,
		Ordinal: rec.Ordinal, EventId: rec.EventId, NextAttemptAt: rec.NextAttemptAt,
	}, true
}

// PendingFact is one entry of the tenant pending outbox index, as a relay
// sees it: routing, not authority. Tenant is read from the entry's sort key
// and agreed with its projected attribute; the relay reloads the row under
// TenantScope(Tenant) with LoadPending before it sends anything.
type PendingFact struct {
	Tenant      sk.TenantId
	Key         OutboxKey
	EventId     string
	NextAttempt time.Time
}

// Scope is the tenant scope the entry names.
func (f PendingFact) Scope() sk.DataScope { return sk.TenantScope(f.Tenant) }

// PlatformPendingFact is one entry of the platform pending outbox index. Its
// scope is the platform scope, always.
type PlatformPendingFact struct {
	Key         OutboxKey
	EventId     string
	NextAttempt time.Time
}

// Scope is the platform scope.
func (f PlatformPendingFact) Scope() sk.DataScope { return sk.PlatformScope() }

// PendingPageRequest bounds one read of a pending outbox index: one time
// bucket, one fixed shard, and a page of at most application.MaxPageLimit
// entries (NFR-CAP-009). After is the NextCursor of the previous page.
type PendingPageRequest struct {
	Bucket keygrammar.TimeBucket
	Shard  keygrammar.FixedBucket
	Limit  int
	After  string
}

// PendingPage is one page of tenant pending facts in due order.
type PendingPage struct {
	Facts      []PendingFact
	NextCursor string
}

// PlatformPendingPage is one page of platform pending facts in due order.
type PlatformPendingPage struct {
	Facts      []PlatformPendingFact
	NextCursor string
}

// OutboxMessage is one pending row reloaded under its scope: the message
// exactly as the commit rendered it, and its envelope decoded strictly from
// those bytes (the payload stays raw in Envelope.Payload).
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

// toPendingFact reads one tenant index entry, refusing an entry that does not
// agree with itself: its sort key, its projected tenant and its projected
// keys must all name the same row, and the row must be a tenant aggregate's.
func toPendingFact(entry PendingIndexEntry) (PendingFact, error) {
	parsed, err := keygrammar.ParseCellOutboxSortKey(entry.OPSSK)
	if err != nil {
		return PendingFact{}, err
	}
	if parsed.Tenant.String() != entry.TenantId || parsed.EventId.String() != entry.EventId {
		return PendingFact{}, &KeyError{detail: "a pending outbox entry's sort key disagrees with its projection"}
	}
	key, err := outboxKeyOf(entry.AggregateType, entry.AggregateId, entry.AggregateVersion, entry.Ordinal)
	if err != nil {
		return PendingFact{}, err
	}
	pk, sortKey, err := key.address(parsed.Scope())
	if err != nil {
		return PendingFact{}, err
	}
	if pk != entry.PK || sortKey != entry.SK {
		return PendingFact{}, &KeyError{detail: "a pending outbox entry points at a row its identity does not render"}
	}
	return PendingFact{Tenant: parsed.Tenant, Key: key, EventId: entry.EventId, NextAttempt: parsed.NextAttempt}, nil
}

// toPlatformPendingFact reads one platform index entry, with the same
// self-agreement checks; its row must be a platform definition's.
func toPlatformPendingFact(entry PlatformPendingIndexEntry) (PlatformPendingFact, error) {
	parsed, err := keygrammar.ParsePlatformOutboxSortKey(entry.OPSSK)
	if err != nil {
		return PlatformPendingFact{}, err
	}
	if parsed.EventId.String() != entry.EventId {
		return PlatformPendingFact{}, &KeyError{detail: "a pending outbox entry's sort key disagrees with its projection"}
	}
	key, err := outboxKeyOf(entry.AggregateType, entry.AggregateId, entry.AggregateVersion, entry.Ordinal)
	if err != nil {
		return PlatformPendingFact{}, err
	}
	pk, sortKey, err := key.address(parsed.Scope())
	if err != nil {
		return PlatformPendingFact{}, err
	}
	if pk != entry.PK || sortKey != entry.SK {
		return PlatformPendingFact{}, &KeyError{detail: "a pending outbox entry points at a row its identity does not render"}
	}
	return PlatformPendingFact{Key: key, EventId: entry.EventId, NextAttempt: parsed.NextAttempt}, nil
}

// decodePending decodes a stored message and checks it names the row it is
// stored in: the scope, the event and the aggregate.
func decodePending(key OutboxKey, message, eventId, aggregateId string, version uint64, scope events.Scope) (OutboxMessage, error) {
	encoded := []byte(message)
	envelope, err := events.Decode(encoded)
	if err != nil {
		return OutboxMessage{}, &KeyError{detail: "the stored message does not decode as an envelope"}
	}
	if envelope.Scope.Kind != scope.Kind || envelope.Scope.TenantId != scope.TenantId ||
		envelope.EventId != eventId || envelope.AggregateId != aggregateId || envelope.AggregateVersion != version {
		return OutboxMessage{}, &KeyError{detail: "the stored message names another scope, event or aggregate than its row"}
	}
	return OutboxMessage{Key: key, Envelope: envelope, Encoded: encoded}, nil
}

// checkPendingRow is the tenant relay's scope revalidation: the row read
// under scope belongs to scope, is the row its key names, still carries a
// message, and that message names the same tenant, event and aggregate.
func checkPendingRow(scope sk.DataScope, key OutboxKey, rec OutboxRecord) (OutboxMessage, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return OutboxMessage{}, err
	}
	if rec.SchemaVersion != outboxSchemaVersion {
		return OutboxMessage{}, &KeyError{detail: "the stored outbox row has an unsupported schema version"}
	}
	if rec.TenantId != tenant.String() {
		return OutboxMessage{}, &KeyError{detail: "a stored outbox row was read under a scope it does not belong to"}
	}
	if rec.AggregateType != key.AggregateType() || rec.AggregateId != key.id || rec.AggregateVersion != key.version || rec.Ordinal != key.ordinal {
		return OutboxMessage{}, &KeyError{detail: "the stored outbox row is not the one its key names"}
	}
	if !rec.Pending() || rec.Message == "" {
		return OutboxMessage{}, ErrNotPending
	}
	return decodePending(key, rec.Message, rec.EventId, rec.AggregateId, rec.AggregateVersion, events.Scope{Kind: "tenant", TenantId: tenant.String()})
}

// checkPlatformPendingRow is the platform relay's revalidation of a row read
// under the platform scope.
func checkPlatformPendingRow(key OutboxKey, rec PlatformOutboxRecord) (OutboxMessage, error) {
	if rec.SchemaVersion != outboxSchemaVersion {
		return OutboxMessage{}, &KeyError{detail: "the stored outbox row has an unsupported schema version"}
	}
	if rec.AggregateType != key.AggregateType() || rec.AggregateId != key.id || rec.AggregateVersion != key.version || rec.Ordinal != key.ordinal {
		return OutboxMessage{}, &KeyError{detail: "the stored outbox row is not the one its key names"}
	}
	if !rec.Pending() || rec.Message == "" {
		return OutboxMessage{}, ErrNotPending
	}
	return decodePending(key, rec.Message, rec.EventId, rec.AggregateId, rec.AggregateVersion, events.Scope{Kind: "platform"})
}
