package outbound

import (
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

// recordSchema is the stored shape of the run and idempotency items. Version
// 1 was the tenant-wide layout (TENANT#<t>#WORKFLOW with RUN# and KEY# sort
// keys and no fingerprint), which was only ever held in memory. Version 2 is
// the aggregate-partition layout in keys.go. The golden files under testdata
// pin it; a change to them without a change here is a defect.
const recordSchema = 2

// runRecord is a run's META item. It is the only item of the run's partition
// until DKP-11 moves the run's outbox rows in beside it.
type runRecord struct {
	PK             string            `json:"pk"`
	SK             string            `json:"sk"`
	RunsPK         string            `json:"gsi1pk"`
	RunsSK         string            `json:"gsi1sk"`
	InventoryPK    string            `json:"invpk"`
	InventorySK    string            `json:"invsk"`
	SchemaVersion  int               `json:"schemaVersion"`
	BucketScheme   int               `json:"bucketScheme"`
	TenantId       string            `json:"tenantId"`
	RunId          string            `json:"runId"`
	IdempotencyKey string            `json:"idempotencyKey"`
	State          string            `json:"state"`
	Stage          string            `json:"stage"`
	Attempts       map[string]uint32 `json:"attempts"`
	Reason         string            `json:"reason"`
	EndedBy        string            `json:"endedBy"`
	Version        uint64            `json:"version"`
	StartedAt      time.Time         `json:"startedAt"`
	UpdatedAt      time.Time         `json:"updatedAt"`
}

// claimRecord is the start-run idempotency claim: which run a key started, and
// the fingerprint of the request that started it (DKB-13).
//
// ExpiresAt is the TTL attribute, and it is never set. No retention for an
// idempotency claim is recorded on the DATA-08 table row, in ADR-0003, in
// ADR-0004 or in the NFR register, and ADR-0003 clause 8 permits TTL only for
// connections, challenges, caches and inbox claims. The API catalogue's
// 24-hour replay window is a client contract, not a table-row retention.
// Choosing a number here would set a threshold before the owner records it
// (P-04), so the attribute is named and left empty until the table row
// carries both the retention and whether TTL is its mechanism.
type claimRecord struct {
	PK                 string    `json:"pk"`
	SK                 string    `json:"sk"`
	InventoryPK        string    `json:"invpk"`
	InventorySK        string    `json:"invsk"`
	SchemaVersion      int       `json:"schemaVersion"`
	BucketScheme       int       `json:"bucketScheme"`
	TenantId           string    `json:"tenantId"`
	Operation          string    `json:"operation"`
	IdempotencyKey     string    `json:"idempotencyKey"`
	RunId              string    `json:"runId"`
	RequestFingerprint string    `json:"requestFingerprint"`
	CreatedAt          time.Time `json:"createdAt"`
	ExpiresAt          *int64    `json:"expiresAt,omitempty"`
}

func tenantOf(scope sk.DataScope) (string, error) {
	id, ok := scope.TenantId()
	if !ok {
		return "", ErrUnscoped
	}
	return id.String(), nil
}

// toRunRecord maps a run onto its META item, keys included.
func toRunRecord(scope sk.DataScope, run *domain.PipelineRun) (runRecord, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return runRecord{}, err
	}
	pk, err := RunPartitionKey(scope, run.Id())
	if err != nil {
		return runRecord{}, err
	}
	meta := keygrammar.Meta()
	runsPK, runsSK, err := runsIndexEntry(scope, pk, run.StartedAt(), run.Id())
	if err != nil {
		return runRecord{}, err
	}
	invPK, invSK, err := inventoryEntry(scope, pk, meta)
	if err != nil {
		return runRecord{}, err
	}
	attempts := make(map[string]uint32, len(run.AttemptsByStage()))
	for stage, n := range run.AttemptsByStage() {
		attempts[stage.String()] = n
	}
	return runRecord{
		PK: pk.String(), SK: meta.String(), RunsPK: runsPK.String(), RunsSK: runsSK.String(),
		InventoryPK: invPK.String(), InventorySK: invSK.String(),
		SchemaVersion: recordSchema, BucketScheme: int(bucketScheme), TenantId: tenant,
		RunId: run.Id().String(), IdempotencyKey: run.Key().String(),
		State: run.State().String(), Stage: run.Stage().String(), Attempts: attempts,
		Reason: run.Reason(), EndedBy: run.EndedBy(), Version: run.Version(),
		StartedAt: run.StartedAt().UTC(), UpdatedAt: run.UpdatedAt().UTC(),
	}, nil
}

// fromRunRecord rebuilds a run, re-checking that the item is the one its keys
// say it is: a record read under one tenant's key that names another tenant,
// or a key its own identity does not render, is refused rather than trusted.
func fromRunRecord(scope sk.DataScope, r runRecord) (*domain.PipelineRun, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return nil, err
	}
	if r.TenantId != tenant {
		return nil, &KeyError{detail: "a stored run names a different tenant than the scope it was read under"}
	}
	if r.SchemaVersion != recordSchema {
		return nil, &KeyError{detail: "a stored run was written under a schema this adapter does not read"}
	}
	id, err := domain.ParseRunId(r.RunId)
	if err != nil {
		return nil, err
	}
	pk, err := RunPartitionKey(scope, id)
	if err != nil {
		return nil, err
	}
	if pk.String() != r.PK || keygrammar.Meta().String() != r.SK {
		return nil, &KeyError{detail: "a stored run sits under a key its own identity does not render"}
	}
	key, err := domain.ParseIdempotencyKey(r.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	state, err := domain.ParseRunState(r.State)
	if err != nil {
		return nil, err
	}
	stage, err := domain.ParseStage(r.Stage)
	if err != nil {
		return nil, err
	}
	attempts := make(map[domain.Stage]uint32, len(r.Attempts))
	for raw, n := range r.Attempts {
		s, err := domain.ParseStage(raw)
		if err != nil {
			return nil, err
		}
		attempts[s] = n
	}
	return domain.RehydrateRun(scope, id, key, state, stage, attempts, r.Reason, r.EndedBy, r.Version, r.StartedAt, r.UpdatedAt)
}

// toClaimRecord maps the claim a run's creation writes. The claim is made when
// the run is accepted, in the same transaction, so its time is the run's.
func toClaimRecord(scope sk.DataScope, run *domain.PipelineRun, fingerprint domain.RequestFingerprint) (claimRecord, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return claimRecord{}, err
	}
	if fingerprint.IsZero() {
		return claimRecord{}, &KeyError{detail: "an idempotency claim records the fingerprint of the request that made it"}
	}
	pk, err := IdempotencyPartitionKey(scope, run.Key())
	if err != nil {
		return claimRecord{}, err
	}
	meta := keygrammar.Meta()
	invPK, invSK, err := inventoryEntry(scope, pk, meta)
	if err != nil {
		return claimRecord{}, err
	}
	return claimRecord{
		PK: pk.String(), SK: meta.String(), InventoryPK: invPK.String(), InventorySK: invSK.String(),
		SchemaVersion: recordSchema, BucketScheme: int(bucketScheme), TenantId: tenant,
		Operation: string(startRunOperation), IdempotencyKey: run.Key().String(), RunId: run.Id().String(),
		RequestFingerprint: fingerprint.String(), CreatedAt: run.StartedAt().UTC(),
	}, nil
}

// fromClaimRecord reads which run a claim names and the fingerprint it holds,
// after the same checks fromRunRecord makes.
func fromClaimRecord(scope sk.DataScope, key domain.IdempotencyKey, r claimRecord) (domain.RunId, domain.RequestFingerprint, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return domain.RunId{}, domain.RequestFingerprint{}, err
	}
	if r.TenantId != tenant {
		return domain.RunId{}, domain.RequestFingerprint{}, &KeyError{detail: "a stored idempotency claim names a different tenant than the scope it was read under"}
	}
	if r.SchemaVersion != recordSchema || r.Operation != string(startRunOperation) || r.IdempotencyKey != key.String() {
		return domain.RunId{}, domain.RequestFingerprint{}, &KeyError{detail: "a stored idempotency claim is not the claim its key names"}
	}
	id, err := domain.ParseRunId(r.RunId)
	if err != nil {
		return domain.RunId{}, domain.RequestFingerprint{}, err
	}
	fingerprint, err := domain.ParseRequestFingerprint(r.RequestFingerprint)
	if err != nil {
		return domain.RunId{}, domain.RequestFingerprint{}, err
	}
	return id, fingerprint, nil
}
