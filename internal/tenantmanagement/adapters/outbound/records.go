package outbound

import (
	"sort"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// Persistence records are separate types from the domain's aggregates. They
// carry the serialization tags and the schema version; the domain carries
// neither. Mapping is explicit, in this file, with golden tests
// (records_internal_test.go), so a change to storage cannot silently change
// the model and a change to the model cannot silently change what is stored.
//
// A record holds attributes and no key: the table stores PK, SK and every
// index key beside the record, as DynamoDB does, and sizes them there
// (memtable.EstimateItemSize). A record does hold its tenant, so a read
// checks that the item it decoded belongs to the scope that asked for it,
// and a value the key only digests (a subject, a service, a command family)
// is kept verbatim.

// recordSchemaVersion is the schema every record here is written with. A
// change to any record's shape is a new version and a golden change.
const recordSchemaVersion = 1

// errRecordScope refuses a stored record whose tenant is not the one whose
// partition held it. Only a write that bypassed this file's mappers can have
// produced one, so it is a storage defect, never a caller's mistake.
var errRecordScope = application.NewStoreError(application.StoreRecordScope, nil)

// The version attributes a conditional write compares (memtable.Condition).
const (
	accountVersionAttr    = "tenantEpoch"
	membershipVersionAttr = "version"
)

// accountRecord is TENANT#<t>#AUTH#ACCOUNT#<t>, SK=META.
type accountRecord struct {
	SchemaVersion       int      `json:"schemaVersion"`
	TenantId            string   `json:"tenantId"`
	State               string   `json:"state"`
	Residency           []string `json:"residency"`
	TenantEpoch         uint64   `json:"tenantEpoch"`
	RecoveryAuthEpoch   uint64   `json:"recoveryAuthEpoch"`
	LastReceiptSequence uint64   `json:"lastReceiptSequence"`
}

// membershipRecord is TENANT#<t>#AUTH#MEMBERSHIP#<digest>, SK=META. Every
// attribute is projected into the MEMBERSHIP listing index, because a listing
// shows the whole membership.
type membershipRecord struct {
	SchemaVersion int      `json:"schemaVersion"`
	TenantId      string   `json:"tenantId"`
	Subject       string   `json:"subject"`
	Grants        []string `json:"grants"`
	Version       uint64   `json:"version"`
	Active        bool     `json:"active"`
}

// membershipProjection is what the MEMBERSHIP listing index copies (INCLUDE,
// ADR-0003 clause 11.3): the membership itself, so a listing never reads the
// base items it lists.
var membershipProjection = []string{"schemaVersion", "tenantId", "subject", "grants", "version", "active"}

// placementRecord is TENANT#<t>#AUTH#PLACEMENT#<t>, SK=META. The target is
// present only while a move is in flight.
type placementRecord struct {
	SchemaVersion int    `json:"schemaVersion"`
	TenantId      string `json:"tenantId"`
	Cell          string `json:"cell"`
	Region        string `json:"region"`
	State         string `json:"state"`
	Epoch         uint64 `json:"epoch"`
	TargetCell    string `json:"targetCell,omitempty"`
	TargetRegion  string `json:"targetRegion,omitempty"`
}

// entitlementRecord is TENANT#<t>#AUTH#ENTITLEMENT#<t>, SK=META. A JSON
// object's keys encode in sorted order, so the quota table is stored
// deterministically.
type entitlementRecord struct {
	SchemaVersion int               `json:"schemaVersion"`
	TenantId      string            `json:"tenantId"`
	PolicyVersion uint64            `json:"policyVersion"`
	BudgetPolicy  string            `json:"budgetPolicy"`
	Quotas        map[string]uint64 `json:"quotas"`
}

// authorityRecord is TENANT#<t>#AUTH#AUTHORITY#<boundedContext>, SK=META. The
// incoming writer is present only while a transfer is in flight.
type authorityRecord struct {
	SchemaVersion  int    `json:"schemaVersion"`
	TenantId       string `json:"tenantId"`
	BoundedContext string `json:"boundedContext"`
	Writer         string `json:"writer"`
	Incoming       string `json:"incoming,omitempty"`
	Phase          string `json:"phase"`
	Epoch          uint64 `json:"epoch"`
}

// serviceGrantRecord is TENANT#<t>#AUTH#SERVICE_GRANT#<digest of the
// service>, SK=FAMILY#<digest of the command family>: one allowlisted
// command family, kept verbatim beside the digests that key it.
type serviceGrantRecord struct {
	SchemaVersion int    `json:"schemaVersion"`
	TenantId      string `json:"tenantId"`
	Service       string `json:"service"`
	CommandFamily string `json:"commandFamily"`
}

// registryRecord is PLATFORM#ORCH#TENANTS#<bucket>, SK=ACCOUNT#<t>: a
// tenant's identifier and nothing else. What the account says is read from
// the account (orch.go).
type registryRecord struct {
	SchemaVersion int    `json:"schemaVersion"`
	TenantId      string `json:"tenantId"`
}

// erasureRecordRecord is a TenantErasureRecord as the ledger stores it.
type erasureRecordRecord struct {
	LastSequence uint64 `json:"lastSequence"`
	Tombstoned   bool   `json:"tombstoned"`
}

// erasureEntryRecord is one ErasureEntry as the ledger stores it.
type erasureEntryRecord struct {
	Sequence uint64 `json:"sequence"`
	Kind     string `json:"kind"`
	Subject  string `json:"subject"`
}

// reservationRecord is TENANT#<t>#ERASURE#RESERVATION#<t>, SK=META: the
// erasure record as the bootstrap receipt opened it (ledger.go).
type reservationRecord struct {
	SchemaVersion int                 `json:"schemaVersion"`
	TenantId      string              `json:"tenantId"`
	Record        erasureRecordRecord `json:"record"`
}

// tombstoneRecord is TENANT#<t>#ERASURE#TOMBSTONE#<t>, SK=META: the record
// after its unique terminal line, and that line.
type tombstoneRecord struct {
	SchemaVersion int                 `json:"schemaVersion"`
	TenantId      string              `json:"tenantId"`
	Record        erasureRecordRecord `json:"record"`
	Entry         erasureEntryRecord  `json:"entry"`
}

// tenantOf is the tenant a scope names, or the empty string.
func tenantOf(scope sk.DataScope) string {
	tenant, ok := scope.TenantId()
	if !ok {
		return ""
	}
	return tenant.String()
}

// recordScope checks a decoded record against the scope that read it and
// the schema this file writes.
func recordScope(scope sk.DataScope, schemaVersion int, tenantId string) error {
	if schemaVersion != recordSchemaVersion {
		return domain.ErrInvalidStoredRecord
	}
	if tenantId == "" || tenantId != tenantOf(scope) {
		return errRecordScope
	}
	return nil
}

func accountRecordOf(a domain.TenantAccount) accountRecord {
	regions := make([]string, 0)
	for _, region := range a.Residency().Regions() {
		regions = append(regions, region.String())
	}
	return accountRecord{
		SchemaVersion: recordSchemaVersion, TenantId: tenantOf(a.Scope()), State: a.State().String(),
		Residency: regions, TenantEpoch: a.TenantEpoch(), RecoveryAuthEpoch: a.RecoveryAuthEpoch(),
		LastReceiptSequence: a.LastReceiptSequence(),
	}
}

func (r accountRecord) domain(scope sk.DataScope) (domain.TenantAccount, error) {
	if err := recordScope(scope, r.SchemaVersion, r.TenantId); err != nil {
		return domain.TenantAccount{}, err
	}
	state, err := domain.ParseLifecycleState(r.State)
	if err != nil {
		return domain.TenantAccount{}, err
	}
	regions := make([]domain.Region, 0, len(r.Residency))
	for _, raw := range r.Residency {
		region, err := domain.ParseRegion(raw)
		if err != nil {
			return domain.TenantAccount{}, domain.ErrInvalidStoredRecord
		}
		regions = append(regions, region)
	}
	residency, err := domain.NewResidencyEligibility(regions...)
	if err != nil {
		return domain.TenantAccount{}, domain.ErrInvalidStoredRecord
	}
	return domain.RehydrateTenantAccount(scope, state, residency, r.TenantEpoch, r.RecoveryAuthEpoch, r.LastReceiptSequence)
}

func membershipRecordOf(m domain.TenantMembership) membershipRecord {
	grants := make([]string, 0, m.Grants().Len())
	for _, grant := range m.Grants().Grants() {
		grants = append(grants, string(grant))
	}
	return membershipRecord{
		SchemaVersion: recordSchemaVersion, TenantId: tenantOf(m.Scope()), Subject: m.Subject(),
		Grants: grants, Version: m.Version(), Active: m.IsActive(),
	}
}

func (r membershipRecord) domain(scope sk.DataScope) (domain.TenantMembership, error) {
	if err := recordScope(scope, r.SchemaVersion, r.TenantId); err != nil {
		return domain.TenantMembership{}, err
	}
	grants := make([]sk.Grant, 0, len(r.Grants))
	for _, grant := range r.Grants {
		grants = append(grants, sk.Grant(grant))
	}
	set, err := sk.NewGrantSet(grants...)
	if err != nil {
		return domain.TenantMembership{}, domain.ErrInvalidStoredRecord
	}
	return domain.RehydrateMembership(scope, r.Subject, set, r.Version, r.Active)
}

func placementRecordOf(p domain.TenantPlacement) placementRecord {
	targetCell, _ := p.TargetCell()
	targetRegion, _ := p.TargetRegion()
	return placementRecord{
		SchemaVersion: recordSchemaVersion, TenantId: tenantOf(p.Scope()), Cell: p.Cell().String(),
		Region: p.Region().String(), State: p.State().String(), Epoch: p.PlacementEpoch(),
		TargetCell: targetCell.String(), TargetRegion: targetRegion.String(),
	}
}

func (r placementRecord) domain(scope sk.DataScope) (domain.TenantPlacement, error) {
	if err := recordScope(scope, r.SchemaVersion, r.TenantId); err != nil {
		return domain.TenantPlacement{}, err
	}
	state, err := domain.ParsePlacementState(r.State)
	if err != nil {
		return domain.TenantPlacement{}, err
	}
	region, err := domain.ParseRegion(r.Region)
	if err != nil {
		return domain.TenantPlacement{}, domain.ErrInvalidStoredRecord
	}
	var targetRegion domain.Region
	if r.TargetRegion != "" {
		if targetRegion, err = domain.ParseRegion(r.TargetRegion); err != nil {
			return domain.TenantPlacement{}, domain.ErrInvalidStoredRecord
		}
	}
	return domain.RehydratePlacement(scope, domain.CellId(r.Cell), region, state, r.Epoch, domain.CellId(r.TargetCell), targetRegion)
}

func entitlementRecordOf(p domain.EntitlementProfile) entitlementRecord {
	quotas := map[string]uint64{}
	for _, feature := range p.Features() {
		quota, _ := p.QuotaFor(feature)
		quotas[feature.String()] = quota
	}
	return entitlementRecord{
		SchemaVersion: recordSchemaVersion, TenantId: tenantOf(p.Scope()), PolicyVersion: p.PolicyVersion(),
		BudgetPolicy: p.BudgetPolicy().String(), Quotas: quotas,
	}
}

func (r entitlementRecord) domain(scope sk.DataScope) (domain.EntitlementProfile, error) {
	if err := recordScope(scope, r.SchemaVersion, r.TenantId); err != nil {
		return domain.EntitlementProfile{}, err
	}
	budget, err := domain.ParseBudgetPolicyRef(r.BudgetPolicy)
	if err != nil {
		return domain.EntitlementProfile{}, domain.ErrInvalidStoredRecord
	}
	names := make([]string, 0, len(r.Quotas))
	for name := range r.Quotas {
		names = append(names, name)
	}
	sort.Strings(names)
	quotas := make(map[domain.FeatureKey]uint64, len(names))
	for _, name := range names {
		feature, err := domain.ParseFeatureKey(name)
		if err != nil || feature.String() != name {
			return domain.EntitlementProfile{}, domain.ErrInvalidStoredRecord
		}
		quotas[feature] = r.Quotas[name]
	}
	// GrantEntitlements takes every stored field and checks each; it is the
	// profile's rehydration as well as its construction.
	profile, err := domain.GrantEntitlements(scope, r.PolicyVersion, budget, quotas)
	if err != nil {
		return domain.EntitlementProfile{}, domain.ErrInvalidStoredRecord
	}
	return profile, nil
}

func authorityRecordOf(b domain.TenantAuthorityBinding) authorityRecord {
	incoming, _ := b.Incoming()
	return authorityRecord{
		SchemaVersion: recordSchemaVersion, TenantId: tenantOf(b.Scope()), BoundedContext: b.Context().String(),
		Writer: b.Writer().String(), Incoming: incoming.String(), Phase: b.Phase().String(), Epoch: b.AuthorityEpoch(),
	}
}

func (r authorityRecord) domain(scope sk.DataScope) (domain.TenantAuthorityBinding, error) {
	if err := recordScope(scope, r.SchemaVersion, r.TenantId); err != nil {
		return domain.TenantAuthorityBinding{}, err
	}
	phase, err := domain.ParseAuthorityPhase(r.Phase)
	if err != nil {
		return domain.TenantAuthorityBinding{}, err
	}
	context, err := domain.ParseBoundedContext(r.BoundedContext)
	if err != nil {
		return domain.TenantAuthorityBinding{}, domain.ErrInvalidStoredRecord
	}
	writer, err := domain.ParseWriterId(r.Writer)
	if err != nil {
		return domain.TenantAuthorityBinding{}, domain.ErrInvalidStoredRecord
	}
	var incoming domain.WriterId
	if r.Incoming != "" {
		if incoming, err = domain.ParseWriterId(r.Incoming); err != nil {
			return domain.TenantAuthorityBinding{}, domain.ErrInvalidStoredRecord
		}
	}
	return domain.RehydrateAuthorityBinding(scope, context, writer, incoming, phase, r.Epoch)
}

func serviceGrantRecordOf(scope sk.DataScope, service sk.SystemService, commandFamily string) serviceGrantRecord {
	return serviceGrantRecord{
		SchemaVersion: recordSchemaVersion, TenantId: tenantOf(scope),
		Service: string(service), CommandFamily: commandFamily,
	}
}

// grants reports whether a decoded service grant is the one its key digests:
// the digests of two different values never meet, so a record naming another
// service or family was filed by a write that bypassed serviceGrantKeys.
func (r serviceGrantRecord) grants(scope sk.DataScope, service sk.SystemService, commandFamily string) (bool, error) {
	if err := recordScope(scope, r.SchemaVersion, r.TenantId); err != nil {
		return false, err
	}
	if r.Service != string(service) || r.CommandFamily != commandFamily {
		return false, domain.ErrInvalidStoredRecord
	}
	return true, nil
}

func registryRecordOf(tenant sk.TenantId) registryRecord {
	return registryRecord{SchemaVersion: recordSchemaVersion, TenantId: tenant.String()}
}

func (r registryRecord) tenant() (sk.TenantId, error) {
	if r.SchemaVersion != recordSchemaVersion {
		return sk.TenantId{}, domain.ErrInvalidStoredRecord
	}
	tenant, err := sk.ParseTenantId(r.TenantId)
	if err != nil {
		return sk.TenantId{}, domain.ErrInvalidStoredRecord
	}
	return tenant, nil
}

func erasureRecordRecordOf(r domain.TenantErasureRecord) erasureRecordRecord {
	return erasureRecordRecord{LastSequence: r.LastSequence(), Tombstoned: r.IsTombstoned()}
}

func (r erasureRecordRecord) domain(scope sk.DataScope) (domain.TenantErasureRecord, error) {
	return domain.RehydrateErasureRecord(scope, r.LastSequence, r.Tombstoned)
}

func reservationRecordOf(r domain.TenantErasureRecord) reservationRecord {
	return reservationRecord{SchemaVersion: recordSchemaVersion, TenantId: tenantOf(r.Scope()), Record: erasureRecordRecordOf(r)}
}

func (r reservationRecord) domain(scope sk.DataScope) (domain.TenantErasureRecord, error) {
	if err := recordScope(scope, r.SchemaVersion, r.TenantId); err != nil {
		return domain.TenantErasureRecord{}, err
	}
	return r.Record.domain(scope)
}

func tombstoneRecordOf(r domain.TenantErasureRecord, e domain.ErasureEntry) tombstoneRecord {
	return tombstoneRecord{
		SchemaVersion: recordSchemaVersion, TenantId: tenantOf(r.Scope()), Record: erasureRecordRecordOf(r),
		Entry: erasureEntryRecord{Sequence: e.Sequence(), Kind: e.Kind().String(), Subject: e.Subject()},
	}
}

func (r tombstoneRecord) domain(scope sk.DataScope) (domain.TenantErasureRecord, domain.ErasureEntry, error) {
	if err := recordScope(scope, r.SchemaVersion, r.TenantId); err != nil {
		return domain.TenantErasureRecord{}, domain.ErasureEntry{}, err
	}
	record, err := r.Record.domain(scope)
	if err != nil {
		return domain.TenantErasureRecord{}, domain.ErasureEntry{}, err
	}
	kind, err := domain.ParseErasureEntryKind(r.Entry.Kind)
	if err != nil {
		return domain.TenantErasureRecord{}, domain.ErasureEntry{}, err
	}
	entry, err := domain.RehydrateErasureEntry(scope, r.Entry.Sequence, kind, r.Entry.Subject)
	if err != nil {
		return domain.TenantErasureRecord{}, domain.ErasureEntry{}, err
	}
	return record, entry, nil
}
