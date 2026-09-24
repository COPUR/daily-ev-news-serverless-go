package outbound

import (
	"errors"

	kg "github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// This file is DATA-11's protected authority namespace,
// TENANT#<tenantId>#AUTH#<TYPE>#<aggregateId> (BILL_OF_MATERIALS.md row
// DATA-11; ADR-0003 clause 2 as amended 2026-09-24). FN-WRK-29, the
// tenant-control mutation broker, is its sole raw writer; FN-API-09 and every
// orchestration continuation hold dynamodb:LeadingKeys only for the ORCH
// prefixes and have no raw write here. FN-API-11, admission, reads these
// records in one bounded read and writes none of them.
//
// Every record this context's admission decision relies on is here, because
// each is current authority rather than a pending request, and DATA-18
// journals each of them as a security-relevant delta ("lifecycle,
// membership/grant, entitlement, placement/authority"):
//
//	ACCOUNT        lifecycle state, tenant epoch, recovery epoch
//	MEMBERSHIP     a subject's grants and version
//	PLACEMENT      the serving cell and placement epoch
//	ENTITLEMENT    the approved profile and its policy version
//	AUTHORITY      the one writer per bounded context and its epoch
//	SERVICE_GRANT  which command families an internal service may run
//
// orch.go is the other namespace. The builders below return
// kg.AuthPartitionKey and only authNamespace accepts it.

// The aggregate types of the protected namespace. The aggregate is the
// partition (ADR-0003 clause 2): a singleton per tenant is keyed by the
// tenant, a membership by its subject, a binding by its bounded context and
// a service grant by its service.
const (
	accountType      kg.AggregateType = "ACCOUNT"
	membershipType   kg.AggregateType = "MEMBERSHIP"
	placementType    kg.AggregateType = "PLACEMENT"
	entitlementType  kg.AggregateType = "ENTITLEMENT"
	authorityType    kg.AggregateType = "AUTHORITY"
	serviceGrantType kg.AggregateType = "SERVICE_GRANT"
)

// commandFamilyLabel is a service grant's child: one item per command family
// the service is allowlisted for, SK=FAMILY#<commandFamily>.
const commandFamilyLabel kg.Label = "FAMILY"

// The membership listing index (Pool section 6's MEMBERSHIP#<fixedBucket>
// form): GSIPK=TENANT#<tenantId>#MEMBERSHIP#<bucket>, GSISK=SUBJECT#<subject>.
// It is tenant-leading, so a listing reads one tenant's memberships and
// nothing else.
const (
	membershipQuery kg.Query = "MEMBERSHIP"
	subjectLabel    kg.Label = "SUBJECT"
	membershipIndex          = kg.BucketSchemeV1
)

// errPlatformScope refuses the platform scope where a tenant scope is
// required. Every protected record is tenant-owned; the platform has no AUTH
// partition, so a platform-scoped read or write addresses nothing.
var errPlatformScope = errors.New("tenantmanagement/outbound: the platform scope has no tenant partition")

// errUnkeyable refuses an identity that cannot be a key segment: empty, too
// long, or carrying '#', a control character or white space. Nothing can
// have been filed under such an identity, so a read answers not-found and a
// write is refused.
var errUnkeyable = errors.New("tenantmanagement/outbound: the identity cannot be rendered as a key segment")

// tenantKeyError translates a tenant-key refusal into this adapter's
// vocabulary.
func tenantKeyError(err error) error {
	switch {
	case errors.Is(err, kg.ErrScopeMissing):
		return ErrUnscoped
	case errors.Is(err, kg.ErrScopeWrong):
		return errPlatformScope
	case errors.Is(err, kg.ErrIdentifierInvalid):
		return errUnkeyable
	default:
		return err
	}
}

// requireTenant checks the scope before any identity is parsed, so an
// unusable scope is always reported as a scope, whatever identity came with
// it.
func requireTenant(scope sk.DataScope) (sk.TenantId, error) {
	if scope.Validate() != nil {
		return sk.TenantId{}, ErrUnscoped
	}
	tenant, ok := scope.TenantId()
	if !ok {
		return sk.TenantId{}, errPlatformScope
	}
	return tenant, nil
}

func authPartition(scope sk.DataScope, typ kg.AggregateType, id kg.Identifier) (kg.AuthPartitionKey, error) {
	pk, err := kg.TenantAuthPartition(scope, typ, id)
	if err != nil {
		return kg.AuthPartitionKey{}, tenantKeyError(err)
	}
	return pk, nil
}

// singletonKey renders the partition of a record a tenant has exactly one of:
// TENANT#<t>#AUTH#<TYPE>#<t>.
func singletonKey(scope sk.DataScope, typ kg.AggregateType) (kg.AuthPartitionKey, error) {
	tenant, err := requireTenant(scope)
	if err != nil {
		return kg.AuthPartitionKey{}, err
	}
	return authPartition(scope, typ, tenant)
}

func accountKey(scope sk.DataScope) (kg.AuthPartitionKey, error) {
	return singletonKey(scope, accountType)
}

func placementKey(scope sk.DataScope) (kg.AuthPartitionKey, error) {
	return singletonKey(scope, placementType)
}

func entitlementKey(scope sk.DataScope) (kg.AuthPartitionKey, error) {
	return singletonKey(scope, entitlementType)
}

// identity parses a free-form identity after the scope has been checked.
func identity(scope sk.DataScope, raw string) (kg.Id, error) {
	if _, err := requireTenant(scope); err != nil {
		return kg.Id{}, err
	}
	id, err := kg.ParseId(raw)
	if err != nil {
		return kg.Id{}, errUnkeyable
	}
	return id, nil
}

// membershipKey renders TENANT#<t>#AUTH#MEMBERSHIP#<subject>.
func membershipKey(scope sk.DataScope, subject string) (kg.AuthPartitionKey, kg.Id, error) {
	id, err := identity(scope, subject)
	if err != nil {
		return kg.AuthPartitionKey{}, kg.Id{}, err
	}
	pk, err := authPartition(scope, membershipType, id)
	return pk, id, err
}

// membershipIndexKeys renders a membership's listing entry: the tenant's
// MEMBERSHIP index partition for the subject's bucket, and SUBJECT#<subject>.
func membershipIndexKeys(scope sk.DataScope, subject kg.Id) (kg.IndexKey, kg.SortKey, error) {
	bucket, err := membershipIndex.BucketFor(subject)
	if err != nil {
		return kg.IndexKey{}, kg.SortKey{}, err
	}
	ipk, err := kg.TenantIndexPartition(scope, membershipQuery, bucket)
	if err != nil {
		return kg.IndexKey{}, kg.SortKey{}, tenantKeyError(err)
	}
	isk, err := kg.SortKeyOf(kg.IdPart(subjectLabel, subject))
	if err != nil {
		return kg.IndexKey{}, kg.SortKey{}, err
	}
	return ipk, isk, nil
}

// authorityKey renders TENANT#<t>#AUTH#AUTHORITY#<boundedContext>.
func authorityKey(scope sk.DataScope, boundedContext domain.BoundedContext) (kg.AuthPartitionKey, error) {
	id, err := identity(scope, boundedContext.String())
	if err != nil {
		return kg.AuthPartitionKey{}, err
	}
	return authPartition(scope, authorityType, id)
}

// serviceGrantKeys renders TENANT#<t>#AUTH#SERVICE_GRANT#<service> and
// SK=FAMILY#<commandFamily>.
func serviceGrantKeys(scope sk.DataScope, service sk.SystemService, commandFamily string) (kg.AuthPartitionKey, kg.SortKey, error) {
	serviceId, err := identity(scope, string(service))
	if err != nil {
		return kg.AuthPartitionKey{}, kg.SortKey{}, err
	}
	familyId, err := kg.ParseId(commandFamily)
	if err != nil {
		return kg.AuthPartitionKey{}, kg.SortKey{}, errUnkeyable
	}
	pk, err := authPartition(scope, serviceGrantType, serviceId)
	if err != nil {
		return kg.AuthPartitionKey{}, kg.SortKey{}, err
	}
	sortKey, err := kg.SortKeyOf(kg.IdPart(commandFamilyLabel, familyId))
	if err != nil {
		return kg.AuthPartitionKey{}, kg.SortKey{}, err
	}
	return pk, sortKey, nil
}

// authNamespace holds the items whose partition key is a DATA-11 AUTH key,
// and the tenant-leading membership index derived from them. Every method
// takes kg.AuthPartitionKey. Like orchNamespace it does not lock; the store
// holds the table's one lock around every call.
type authNamespace struct {
	log   *accessLog
	items map[string]map[string]any
	// index is the membership listing index: index partition -> index sort
	// key -> the base item it projects. It is maintained in the same
	// critical section as the base write, as a GSI is by the table.
	index map[string]map[string]any
}

func newAuthNamespace(log *accessLog) *authNamespace {
	return &authNamespace{log: log, items: map[string]map[string]any{}, index: map[string]map[string]any{}}
}

func (n *authNamespace) put(pk kg.AuthPartitionKey, sortKey kg.SortKey, record any) error {
	if pk.IsZero() || sortKey.IsZero() {
		return errKeyNotBuilt
	}
	n.log.record(opPut, spaceAuth, pk.String())
	partition, ok := n.items[pk.String()]
	if !ok {
		partition = map[string]any{}
		n.items[pk.String()] = partition
	}
	partition[sortKey.String()] = record
	return nil
}

// putIndexed writes the item and its listing-index entry together.
func (n *authNamespace) putIndexed(pk kg.AuthPartitionKey, sortKey kg.SortKey, record any, ipk kg.IndexKey, isk kg.SortKey) error {
	if ipk.IsZero() || isk.IsZero() {
		return errKeyNotBuilt
	}
	if err := n.put(pk, sortKey, record); err != nil {
		return err
	}
	partition, ok := n.index[ipk.String()]
	if !ok {
		partition = map[string]any{}
		n.index[ipk.String()] = partition
	}
	partition[isk.String()] = record
	return nil
}

func (n *authNamespace) get(pk kg.AuthPartitionKey, sortKey kg.SortKey) (any, bool) {
	n.log.record(opGet, spaceAuth, pk.String())
	record, ok := n.items[pk.String()][sortKey.String()]
	return record, ok
}

// queryIndex reads one index partition in sort-key order, strictly after
// the sort key named, at most limit items.
func (n *authNamespace) queryIndex(ipk kg.IndexKey, after string, limit int) []row {
	n.log.record(opQuery, spaceMembershipIndex, ipk.String())
	return pageRows(n.index[ipk.String()], after, limit)
}
