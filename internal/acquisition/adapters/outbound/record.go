package outbound

import (
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Records are separate types from aggregates and carry the serialization tags
// the domain refuses. Bytes coming back are revalidated through the domain's
// own constructors, so storage is never trusted to have stayed consistent.
//
// Every tenant-owned record carries its base key (PK, SK) and the clause 9
// inventory pair (INVPK, INVSK) from its first write. The attribute names are
// the in-memory model's; WP-2.1 fixes the persisted ones (ADR-0003, left open).

type complianceRecord struct {
	FetchIntervalSeconds int64  `json:"fetchIntervalSeconds" dynamodbav:"fetchIntervalSeconds"`
	RequestsPerHour      uint32 `json:"requestsPerHour" dynamodbav:"requestsPerHour"`
	UserAgent            string `json:"userAgent" dynamodbav:"userAgent"`
	RobotsAllowed        bool   `json:"robotsAllowed" dynamodbav:"robotsAllowed"`
	RobotsCheckedAt      string `json:"robotsCheckedAt,omitempty" dynamodbav:"robotsCheckedAt,omitempty"`
	RequiresCredential   bool   `json:"requiresCredential" dynamodbav:"requiresCredential"`
}

// policyRecord is a source policy's META item.
type policyRecord struct {
	PK             string           `json:"PK" dynamodbav:"PK"`
	SK             string           `json:"SK" dynamodbav:"SK"`
	INVPK          string           `json:"INVPK" dynamodbav:"INVPK"`
	INVSK          string           `json:"INVSK" dynamodbav:"INVSK"`
	SchemaVersion  int              `json:"schemaVersion" dynamodbav:"schemaVersion"`
	TenantId       string           `json:"tenantId" dynamodbav:"tenantId"`
	SourcePolicyId string           `json:"sourcePolicyId" dynamodbav:"sourcePolicyId"`
	Key            string           `json:"key" dynamodbav:"key"`
	Method         string           `json:"method" dynamodbav:"method"`
	Endpoint       string           `json:"endpoint" dynamodbav:"endpoint"`
	SourceType     string           `json:"sourceType" dynamodbav:"sourceType"`
	Compliance     complianceRecord `json:"compliance" dynamodbav:"compliance"`
	DefinitionId   string           `json:"definitionId,omitempty" dynamodbav:"definitionId,omitempty"`
	DefinitionVer  uint64           `json:"definitionVersion,omitempty" dynamodbav:"definitionVersion,omitempty"`
	Enabled        bool             `json:"enabled" dynamodbav:"enabled"`
	Version        uint64           `json:"version" dynamodbav:"version"`
	CreatedAt      string           `json:"createdAt" dynamodbav:"createdAt"`
	UpdatedAt      string           `json:"updatedAt" dynamodbav:"updatedAt"`
}

// definitionRecord is a platform source definition's META item in the
// acquisition-reference table. It is platform-owned and carries no inventory
// attribute: the inventory enumerates a tenant, and a definition is no
// tenant's. GSI1PK/GSI1SK place it in the platform catalogue listing.
type definitionRecord struct {
	PK            string           `json:"PK" dynamodbav:"PK"`
	SK            string           `json:"SK" dynamodbav:"SK"`
	GSI1PK        string           `json:"GSI1PK" dynamodbav:"GSI1PK"`
	GSI1SK        string           `json:"GSI1SK" dynamodbav:"GSI1SK"`
	SchemaVersion int              `json:"schemaVersion" dynamodbav:"schemaVersion"`
	DefinitionId  string           `json:"definitionId" dynamodbav:"definitionId"`
	Key           string           `json:"key" dynamodbav:"key"`
	Method        string           `json:"method" dynamodbav:"method"`
	Endpoint      string           `json:"endpoint" dynamodbav:"endpoint"`
	SourceType    string           `json:"sourceType" dynamodbav:"sourceType"`
	Compliance    complianceRecord `json:"compliance" dynamodbav:"compliance"`
	Enabled       bool             `json:"enabled" dynamodbav:"enabled"`
	Version       uint64           `json:"version" dynamodbav:"version"`
	CreatedAt     string           `json:"createdAt" dynamodbav:"createdAt"`
	UpdatedAt     string           `json:"updatedAt" dynamodbav:"updatedAt"`
}

// runRecord is an acquisition run's META item. It holds the run's state,
// expected version and the count of its receipts, never the receipts
// themselves (ADR-0003 clause 11.1): a receipt list bounded only by count has
// no byte bound, and at MaxBatchLimit receipts it would outgrow the item.
type runRecord struct {
	PK             string `json:"PK" dynamodbav:"PK"`
	SK             string `json:"SK" dynamodbav:"SK"`
	INVPK          string `json:"INVPK" dynamodbav:"INVPK"`
	INVSK          string `json:"INVSK" dynamodbav:"INVSK"`
	SchemaVersion  int    `json:"schemaVersion" dynamodbav:"schemaVersion"`
	TenantId       string `json:"tenantId" dynamodbav:"tenantId"`
	RunId          string `json:"runId" dynamodbav:"runId"`
	SourcePolicyId string `json:"sourcePolicyId" dynamodbav:"sourcePolicyId"`
	PolicyVersion  uint64 `json:"policyVersion" dynamodbav:"policyVersion"`
	State          string `json:"state" dynamodbav:"state"`
	BatchLimit     uint32 `json:"batchLimit" dynamodbav:"batchLimit"`
	ReceiptCount   uint32 `json:"receiptCount" dynamodbav:"receiptCount"`
	TerminalReason string `json:"terminalReason,omitempty" dynamodbav:"terminalReason,omitempty"`
	Version        uint64 `json:"version" dynamodbav:"version"`
	AcceptedAt     string `json:"acceptedAt" dynamodbav:"acceptedAt"`
	UpdatedAt      string `json:"updatedAt" dynamodbav:"updatedAt"`
}

// receiptRecord is one raw item receipt, a child item of its run's partition
// at SK=RECEIPT#<020d ordinal>. It is written once and never changed: a
// receipt is evidence of a read that happened.
type receiptRecord struct {
	PK            string `json:"PK" dynamodbav:"PK"`
	SK            string `json:"SK" dynamodbav:"SK"`
	INVPK         string `json:"INVPK" dynamodbav:"INVPK"`
	INVSK         string `json:"INVSK" dynamodbav:"INVSK"`
	SchemaVersion int    `json:"schemaVersion" dynamodbav:"schemaVersion"`
	TenantId      string `json:"tenantId" dynamodbav:"tenantId"`
	RunId         string `json:"runId" dynamodbav:"runId"`
	Ordinal       uint64 `json:"ordinal" dynamodbav:"ordinal"`
	RawItemId     string `json:"rawItemId" dynamodbav:"rawItemId"`
	SourceItemId  string `json:"sourceItemId" dynamodbav:"sourceItemId"`
	ContentHash   string `json:"contentHash" dynamodbav:"contentHash"`
	ObjectClass   string `json:"objectClass" dynamodbav:"objectClass"`
	FetchedAt     string `json:"fetchedAt" dynamodbav:"fetchedAt"`
}

// OutboxRecord is one pending fact. It carries the event name and the scope it
// belongs to, never the aggregate's whole state. Its keys are the legacy ones
// until DKP-13 (outbox.go).
type OutboxRecord struct {
	// Event is the domain event the row announces, carried in memory only. A
	// relay needs it to build the message: a row that records that a fact
	// happened but cannot reproduce the fact is a log line, not an outbox.
	//
	// Holding it in memory is a stand-in, and a known one. A durable outbox
	// stores the rendered envelope and payload at commit time, so that what is
	// sent is decided by the transaction rather than by whichever version of
	// the mapper the relay happens to be running. That change belongs with the
	// storage adapter (ADR-0003/0004), which is cloud-tier work.
	Event            domain.Event `json:"-" dynamodbav:"-"`
	PK               string       `json:"pk" dynamodbav:"pk"`
	SK               string       `json:"sk" dynamodbav:"sk"`
	SchemaVersion    int          `json:"schemaVersion" dynamodbav:"schemaVersion"`
	Scope            string       `json:"scope" dynamodbav:"scope"`
	EventName        string       `json:"eventName" dynamodbav:"eventName"`
	AggregateType    string       `json:"aggregateType" dynamodbav:"aggregateType"`
	AggregateId      string       `json:"aggregateId" dynamodbav:"aggregateId"`
	AggregateVersion uint64       `json:"aggregateVersion" dynamodbav:"aggregateVersion"`
	OccurredAt       string       `json:"occurredAt" dynamodbav:"occurredAt"`
	Sequence         uint64       `json:"sequence" dynamodbav:"sequence"`
	Delivered        bool         `json:"delivered" dynamodbav:"delivered"`
}

const stamp = time.RFC3339Nano

func toComplianceRecord(c domain.Compliance) complianceRecord {
	out := complianceRecord{
		FetchIntervalSeconds: int64(c.RateLimit().Interval() / time.Second),
		RequestsPerHour:      c.RateLimit().PerHour(),
		UserAgent:            c.UserAgent().String(),
		RobotsAllowed:        c.Robots().Allowed(),
		RequiresCredential:   c.RequiresCredential(),
	}
	if !c.Robots().IsZero() {
		out.RobotsCheckedAt = c.Robots().CheckedAt().Format(stamp)
	}
	return out
}

func fromComplianceRecord(rec complianceRecord) (domain.Compliance, error) {
	rate, err := domain.NewRateLimit(time.Duration(rec.FetchIntervalSeconds)*time.Second, rec.RequestsPerHour)
	if err != nil {
		return domain.Compliance{}, err
	}
	agent, err := domain.ParseUserAgent(rec.UserAgent)
	if err != nil {
		return domain.Compliance{}, err
	}
	var robots domain.RobotsDecision
	if rec.RobotsCheckedAt != "" {
		checkedAt, err := time.Parse(stamp, rec.RobotsCheckedAt)
		if err != nil {
			return domain.Compliance{}, &KeyError{detail: "a stored robots timestamp is not RFC 3339"}
		}
		robots, err = domain.NewRobotsDecision(rec.RobotsAllowed, checkedAt)
		if err != nil {
			return domain.Compliance{}, err
		}
	}
	// Rehydration deliberately does not re-run the freshness rule: a stored
	// policy may be stale, and that is what AuthoriseRun is for. Refusing to
	// load it would make a stale policy unreadable and so unfixable.
	return domain.RehydrateCompliance(rate, agent, robots, rec.RequiresCredential), nil
}

// tenantOf returns the tenant a tenant-owned record is written under.
func tenantOf(scope sk.DataScope) (sk.TenantId, error) {
	tenant, ok := scope.TenantId()
	if !ok {
		return sk.TenantId{}, &KeyError{detail: "a tenant-owned record needs a tenant scope"}
	}
	return tenant, nil
}

func toPolicyRecord(scope sk.DataScope, p *domain.SourcePolicy) (policyRecord, error) {
	if !p.Scope().Equal(scope) {
		return policyRecord{}, &KeyError{detail: "the policy belongs to a different scope than the one it is being written under"}
	}
	pk, err := PolicyPartitionKey(scope, p.Id())
	if err != nil {
		return policyRecord{}, err
	}
	meta := keygrammar.Meta()
	invPK, invSK, err := inventoryEntry(scope, pk, meta)
	if err != nil {
		return policyRecord{}, err
	}
	tenant, err := tenantOf(scope)
	if err != nil {
		return policyRecord{}, err
	}
	rec := policyRecord{
		PK: pk.String(), SK: meta.String(), INVPK: invPK.String(), INVSK: invSK.String(),
		SchemaVersion: schemaVersion, TenantId: tenant.String(),
		SourcePolicyId: p.Id().String(), Key: p.Key().String(), Method: p.Method().String(),
		Endpoint: p.Endpoint().String(), SourceType: p.SourceType().String(),
		Compliance: toComplianceRecord(p.Compliance()), Enabled: p.Enabled(), Version: p.Version(),
		CreatedAt: p.CreatedAt().Format(stamp), UpdatedAt: p.UpdatedAt().Format(stamp),
	}
	sub := p.Subscription()
	if !sub.IsZero() {
		rec.DefinitionId = sub.Definition().String()
		rec.DefinitionVer = sub.Version()
	}
	return rec, nil
}

func fromPolicyRecord(scope sk.DataScope, rec policyRecord) (*domain.SourcePolicy, error) {
	tenant, ok := scope.TenantId()
	if !ok || rec.TenantId != tenant.String() {
		return nil, &KeyError{detail: "a stored policy was read under a scope it does not belong to"}
	}
	if rec.SchemaVersion != schemaVersion {
		return nil, &KeyError{detail: "a stored policy carries an unknown schema version"}
	}
	id, err := domain.ParseSourcePolicyId(rec.SourcePolicyId)
	if err != nil {
		return nil, err
	}
	key, err := domain.ParseSourceKey(rec.Key)
	if err != nil {
		return nil, err
	}
	method, err := domain.ParseMethod(rec.Method)
	if err != nil {
		return nil, err
	}
	endpoint, err := domain.ParseEndpoint(rec.Endpoint)
	if err != nil {
		return nil, err
	}
	sourceType, err := domain.ParseSourceType(rec.SourceType)
	if err != nil {
		return nil, err
	}
	compliance, err := fromComplianceRecord(rec.Compliance)
	if err != nil {
		return nil, err
	}
	var sub domain.Subscription
	if rec.DefinitionId != "" {
		defId, err := domain.ParsePlatformSourceDefinitionId(rec.DefinitionId)
		if err != nil {
			return nil, err
		}
		sub, err = domain.NewSubscription(defId, rec.DefinitionVer)
		if err != nil {
			return nil, err
		}
	}
	createdAt, err := time.Parse(stamp, rec.CreatedAt)
	if err != nil {
		return nil, &KeyError{detail: "a stored policy timestamp is not RFC 3339"}
	}
	updatedAt, err := time.Parse(stamp, rec.UpdatedAt)
	if err != nil {
		return nil, &KeyError{detail: "a stored policy timestamp is not RFC 3339"}
	}
	return domain.RehydrateSourcePolicy(scope, id, key, method, endpoint, sourceType, compliance, sub,
		rec.Enabled, rec.Version, createdAt, updatedAt)
}

func toDefinitionRecord(scope sk.DataScope, d *domain.PlatformSourceDefinition) (definitionRecord, error) {
	if !d.Scope().Equal(scope) {
		return definitionRecord{}, &KeyError{detail: "the definition belongs to a different scope than the one it is being written under"}
	}
	pk, err := DefinitionPartitionKey(scope, d.Id())
	if err != nil {
		return definitionRecord{}, err
	}
	gsiPK, gsiSK, err := catalogueEntry(scope, pk, d.Id())
	if err != nil {
		return definitionRecord{}, err
	}
	return definitionRecord{
		PK: pk.String(), SK: keygrammar.Meta().String(), GSI1PK: gsiPK.String(), GSI1SK: gsiSK.String(),
		SchemaVersion: schemaVersion, DefinitionId: d.Id().String(),
		Key: d.Key().String(), Method: d.Method().String(), Endpoint: d.Endpoint().String(),
		SourceType: d.SourceType().String(), Compliance: toComplianceRecord(d.Compliance()),
		Enabled: d.Enabled(), Version: d.Version(),
		CreatedAt: d.CreatedAt().Format(stamp), UpdatedAt: d.UpdatedAt().Format(stamp),
	}, nil
}

func fromDefinitionRecord(scope sk.DataScope, rec definitionRecord) (*domain.PlatformSourceDefinition, error) {
	if !scope.IsPlatform() {
		return nil, &KeyError{detail: "a stored definition was read under a tenant scope"}
	}
	if rec.SchemaVersion != schemaVersion {
		return nil, &KeyError{detail: "a stored definition carries an unknown schema version"}
	}
	id, err := domain.ParsePlatformSourceDefinitionId(rec.DefinitionId)
	if err != nil {
		return nil, err
	}
	key, err := domain.ParseSourceKey(rec.Key)
	if err != nil {
		return nil, err
	}
	method, err := domain.ParseMethod(rec.Method)
	if err != nil {
		return nil, err
	}
	endpoint, err := domain.ParseEndpoint(rec.Endpoint)
	if err != nil {
		return nil, err
	}
	sourceType, err := domain.ParseSourceType(rec.SourceType)
	if err != nil {
		return nil, err
	}
	compliance, err := fromComplianceRecord(rec.Compliance)
	if err != nil {
		return nil, err
	}
	createdAt, err := time.Parse(stamp, rec.CreatedAt)
	if err != nil {
		return nil, &KeyError{detail: "a stored definition timestamp is not RFC 3339"}
	}
	updatedAt, err := time.Parse(stamp, rec.UpdatedAt)
	if err != nil {
		return nil, &KeyError{detail: "a stored definition timestamp is not RFC 3339"}
	}
	return domain.RehydratePlatformSourceDefinition(scope, id, key, method, endpoint, sourceType,
		compliance, rec.Enabled, rec.Version, createdAt, updatedAt)
}

// toRunRecords maps a run onto its META item and one child item per receipt,
// in the order the run holds them.
func toRunRecords(scope sk.DataScope, r *domain.AcquisitionRun) (runRecord, []receiptRecord, error) {
	if !r.Scope().Equal(scope) {
		return runRecord{}, nil, &KeyError{detail: "the run belongs to a different scope than the one it is being written under"}
	}
	pk, err := RunPartitionKey(scope, r.Id())
	if err != nil {
		return runRecord{}, nil, err
	}
	meta := keygrammar.Meta()
	invPK, invSK, err := inventoryEntry(scope, pk, meta)
	if err != nil {
		return runRecord{}, nil, err
	}
	tenant, err := tenantOf(scope)
	if err != nil {
		return runRecord{}, nil, err
	}
	receipts := make([]receiptRecord, 0, r.ItemCount())
	for i, receipt := range r.Receipts() {
		child, err := toReceiptRecord(scope, pk, tenant, r.Id(), uint64(i+1), receipt)
		if err != nil {
			return runRecord{}, nil, err
		}
		receipts = append(receipts, child)
	}
	return runRecord{
		PK: pk.String(), SK: meta.String(), INVPK: invPK.String(), INVSK: invSK.String(),
		SchemaVersion: schemaVersion, TenantId: tenant.String(),
		RunId: r.Id().String(), SourcePolicyId: r.PolicyId().String(), PolicyVersion: r.PolicyVersion(),
		State: r.State().String(), BatchLimit: r.BatchLimit(), ReceiptCount: uint32(len(receipts)),
		TerminalReason: r.TerminalReason(), Version: r.Version(),
		AcceptedAt: r.AcceptedAt().Format(stamp), UpdatedAt: r.UpdatedAt().Format(stamp),
	}, receipts, nil
}

func toReceiptRecord(scope sk.DataScope, pk keygrammar.PartitionKey, tenant sk.TenantId, run domain.RunId, ordinal uint64, r domain.RawItemReceipt) (receiptRecord, error) {
	sortKey, err := ReceiptSortKey(ordinal)
	if err != nil {
		return receiptRecord{}, err
	}
	invPK, invSK, err := inventoryEntry(scope, pk, sortKey)
	if err != nil {
		return receiptRecord{}, err
	}
	return receiptRecord{
		PK: pk.String(), SK: sortKey.String(), INVPK: invPK.String(), INVSK: invSK.String(),
		SchemaVersion: schemaVersion, TenantId: tenant.String(), RunId: run.String(), Ordinal: ordinal,
		RawItemId: r.Id().String(), SourceItemId: r.SourceItemId(),
		ContentHash: r.ContentHash().String(), ObjectClass: r.ObjectClass(),
		FetchedAt: r.FetchedAt().Format(stamp),
	}, nil
}

// fromReceiptRecord rebuilds one receipt, refusing one read under a scope it
// does not belong to.
func fromReceiptRecord(scope sk.DataScope, rec receiptRecord) (domain.RawItemReceipt, error) {
	tenant, ok := scope.TenantId()
	if !ok || rec.TenantId != tenant.String() {
		return domain.RawItemReceipt{}, &KeyError{detail: "a stored receipt was read under a scope it does not belong to"}
	}
	if rec.SchemaVersion != schemaVersion {
		return domain.RawItemReceipt{}, &KeyError{detail: "a stored receipt carries an unknown schema version"}
	}
	itemId, err := domain.ParseRawItemId(rec.RawItemId)
	if err != nil {
		return domain.RawItemReceipt{}, err
	}
	hash, err := sk.ParseContentHash(rec.ContentHash)
	if err != nil {
		return domain.RawItemReceipt{}, &KeyError{detail: "a stored receipt carries no usable content hash"}
	}
	fetchedAt, err := time.Parse(stamp, rec.FetchedAt)
	if err != nil {
		return domain.RawItemReceipt{}, &KeyError{detail: "a stored receipt timestamp is not RFC 3339"}
	}
	return domain.RehydrateRawItemReceipt(itemId, rec.SourceItemId, hash, rec.ObjectClass, fetchedAt)
}

// fromRunRecords rebuilds a run from its META item and its receipt children,
// which must be exactly ordinals 1..ReceiptCount of the same run, in order.
func fromRunRecords(scope sk.DataScope, rec runRecord, children []receiptRecord) (*domain.AcquisitionRun, error) {
	tenant, ok := scope.TenantId()
	if !ok || rec.TenantId != tenant.String() {
		return nil, &KeyError{detail: "a stored run was read under a scope it does not belong to"}
	}
	if rec.SchemaVersion != schemaVersion {
		return nil, &KeyError{detail: "a stored run carries an unknown schema version"}
	}
	if uint32(len(children)) != rec.ReceiptCount {
		return nil, &KeyError{detail: "the receipt count stored on a run does not match its receipt items"}
	}
	runId, err := domain.ParseRunId(rec.RunId)
	if err != nil {
		return nil, err
	}
	policyId, err := domain.ParseSourcePolicyId(rec.SourcePolicyId)
	if err != nil {
		return nil, err
	}
	state, err := domain.ParseRunState(rec.State)
	if err != nil {
		return nil, err
	}
	receipts := make([]domain.RawItemReceipt, 0, len(children))
	for i, child := range children {
		if child.Ordinal != uint64(i+1) || child.RunId != rec.RunId {
			return nil, &KeyError{detail: "the receipt items stored under a run are not its own, in order"}
		}
		receipt, err := fromReceiptRecord(scope, child)
		if err != nil {
			return nil, err
		}
		receipts = append(receipts, receipt)
	}
	acceptedAt, err := time.Parse(stamp, rec.AcceptedAt)
	if err != nil {
		return nil, &KeyError{detail: "a stored run timestamp is not RFC 3339"}
	}
	updatedAt, err := time.Parse(stamp, rec.UpdatedAt)
	if err != nil {
		return nil, &KeyError{detail: "a stored run timestamp is not RFC 3339"}
	}
	return domain.RehydrateRun(scope, runId, policyId, rec.PolicyVersion, state, rec.BatchLimit,
		receipts, rec.TerminalReason, rec.Version, acceptedAt, updatedAt)
}

func toOutboxRecord(scope sk.DataScope, sequence uint64, e domain.Event) (OutboxRecord, error) {
	if !e.Scope().Equal(scope) {
		return OutboxRecord{}, &KeyError{detail: "the event belongs to a different scope than the one it is being written under"}
	}
	pk, err := OutboxPartitionKey(scope)
	if err != nil {
		return OutboxRecord{}, err
	}
	sortKey, err := OutboxSortKey(sequence, e.EventName())
	if err != nil {
		return OutboxRecord{}, err
	}
	return OutboxRecord{
		Event: e,
		PK:    pk, SK: sortKey, SchemaVersion: outboxSchemaVersion, Scope: scope.String(),
		EventName: e.EventName(), AggregateType: e.AggregateType(), AggregateId: e.AggregateId(),
		AggregateVersion: e.AggregateVersion(), OccurredAt: e.OccurredAt().Format(stamp),
		Sequence: sequence, Delivered: false,
	}, nil
}
