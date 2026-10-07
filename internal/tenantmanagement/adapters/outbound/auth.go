package outbound

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strings"

	kg "github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/memtable"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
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
// tenant, a membership by its subject's digest, a binding by its bounded
// context and a service grant by its service's digest.
const (
	accountType      kg.AggregateType = "ACCOUNT"
	membershipType   kg.AggregateType = "MEMBERSHIP"
	placementType    kg.AggregateType = "PLACEMENT"
	entitlementType  kg.AggregateType = "ENTITLEMENT"
	authorityType    kg.AggregateType = "AUTHORITY"
	serviceGrantType kg.AggregateType = "SERVICE_GRANT"
)

// commandFamilyLabel is a service grant's child: one item per command family
// the service is allowlisted for, SK=FAMILY#<digest of the command family>.
const commandFamilyLabel kg.Label = "FAMILY"

// The membership listing index (Pool section 6's MEMBERSHIP#<fixedBucket>
// form): GSIPK=TENANT#<tenantId>#MEMBERSHIP#<bucket>,
// GSISK=SUBJECT#<digest of the subject>.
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

// errUnkeyable refuses an identity that cannot be a key segment: a bounded
// context outside the grammar, or a blank subject, service or command family.
// Nothing can have been filed under such an identity, so a read answers
// not-found and a write is refused.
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

// digest is the key identifier for a value the grammar cannot carry as it
// is. A membership subject is whatever the identity provider issued, and a
// service name and a command family are free text; any of them may hold a
// '#', white space or more than a segment's bytes. The digest is a SHA-256
// over the length-prefixed parts, rendered as 64 lower-case hex characters,
// so it can never contain a separator or spell a namespace segment, and
// ("ab", "c") never meets ("a", "bc"). The record keeps the value itself
// (COPUR/daily-ev-news-serverless-go#59).
func digest(scope sk.DataScope, parts ...string) (kg.Id, error) {
	if _, err := requireTenant(scope); err != nil {
		return kg.Id{}, err
	}
	h := sha256.New()
	for _, part := range parts {
		if strings.TrimSpace(part) == "" {
			return kg.Id{}, errUnkeyable
		}
		var size [8]byte
		binary.BigEndian.PutUint64(size[:], uint64(len(part)))
		_, _ = h.Write(size[:]) // hash.Hash.Write never returns an error
		_, _ = h.Write([]byte(part))
	}
	id, err := kg.ParseId(hex.EncodeToString(h.Sum(nil)))
	if err != nil {
		return kg.Id{}, err
	}
	return id, nil
}

// membershipKey renders TENANT#<t>#AUTH#MEMBERSHIP#<digest of the subject>.
func membershipKey(scope sk.DataScope, subject string) (kg.AuthPartitionKey, kg.Id, error) {
	id, err := digest(scope, subject)
	if err != nil {
		return kg.AuthPartitionKey{}, kg.Id{}, err
	}
	pk, err := authPartition(scope, membershipType, id)
	return pk, id, err
}

// membershipIndexKeys renders a membership's listing entry: the tenant's
// MEMBERSHIP index partition for the subject digest's bucket, and
// SUBJECT#<digest of the subject>.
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

// membershipCursorSortKey is the index sort key a membership listing resumes
// after: SUBJECT#<digest of the cursor's subject>. An empty cursor starts at
// the beginning; a blank one names no subject and is malformed.
func membershipCursorSortKey(scope sk.DataScope, cursor string) (string, error) {
	if cursor == "" {
		return "", nil
	}
	id, err := digest(scope, cursor)
	if errors.Is(err, errUnkeyable) {
		return "", application.ErrMalformedRequest
	}
	if err != nil {
		return "", err
	}
	key, err := kg.SortKeyOf(kg.IdPart(subjectLabel, id))
	if err != nil {
		return "", application.ErrMalformedRequest
	}
	return key.String(), nil
}

// authorityKey renders TENANT#<t>#AUTH#AUTHORITY#<boundedContext>.
func authorityKey(scope sk.DataScope, boundedContext domain.BoundedContext) (kg.AuthPartitionKey, error) {
	id, err := identity(scope, boundedContext.String())
	if err != nil {
		return kg.AuthPartitionKey{}, err
	}
	return authPartition(scope, authorityType, id)
}

// serviceGrantKeys renders TENANT#<t>#AUTH#SERVICE_GRANT#<digest of the
// service> and SK=FAMILY#<digest of the command family>.
func serviceGrantKeys(scope sk.DataScope, service sk.SystemService, commandFamily string) (kg.AuthPartitionKey, kg.SortKey, error) {
	serviceId, err := digest(scope, string(service))
	if err != nil {
		return kg.AuthPartitionKey{}, kg.SortKey{}, err
	}
	familyId, err := digest(scope, commandFamily)
	if err != nil {
		return kg.AuthPartitionKey{}, kg.SortKey{}, err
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

// The AUTH table's two indexes. Both are tenant-leading and sparse, and both
// project INCLUDE, never ALL (ADR-0003 clause 11.3).
const (
	// membershipIndexName is the MEMBERSHIP listing index; it projects the
	// membership record, so a listing reads no base item.
	membershipIndexName = "membership"
	// inventoryIndexName is the clause 9 inventory index (inventory.go); it
	// projects nothing but its keys, because its reader needs only the base
	// key each entry points at.
	inventoryIndexName = "inventory"
)

// authNamespace is the table whose partition keys are DATA-11 AUTH keys, with
// the tenant-leading membership index derived from them and the clause 9
// inventory index every one of them enters (inventory.go). Every method takes
// kg.AuthPartitionKey. Like orchNamespace it does not lock; the store holds
// its one lock around every call.
type authNamespace struct {
	log   *accessLog
	table *memtable.Table
}

func newAuthNamespace(log *accessLog) *authNamespace {
	table, err := memtable.New(
		memtable.IndexSpec{Name: membershipIndexName, Projection: membershipProjection},
		memtable.IndexSpec{Name: inventoryIndexName},
	)
	if err != nil {
		panic(err) // two distinct, named indexes cannot be refused
	}
	return &authNamespace{log: log, table: table}
}

// listingEntry is a membership's key in the MEMBERSHIP listing index.
type listingEntry struct {
	pk      kg.IndexKey
	sortKey kg.SortKey
}

// stage renders an AUTH item for commit, with the inventory pair it carries
// and, for a membership, its listing entry. An AUTH item cannot be staged
// without its inventory pair: this is the only way to build one.
func (n *authNamespace) stage(pk kg.AuthPartitionKey, sortKey kg.SortKey, record any, cond memtable.Condition, listing *listingEntry) (staged, error) {
	if pk.IsZero() || sortKey.IsZero() {
		return staged{}, errKeyNotBuilt
	}
	invPK, invSK, err := authInventoryKeys(pk, sortKey)
	if err != nil {
		return staged{}, err
	}
	indexes := map[string]memtable.IndexKey{inventoryIndexName: {PK: invPK.String(), SK: invSK.String()}}
	if listing != nil {
		if listing.pk.IsZero() || listing.sortKey.IsZero() {
			return staged{}, errKeyNotBuilt
		}
		indexes[membershipIndexName] = memtable.IndexKey{PK: listing.pk.String(), SK: listing.sortKey.String()}
	}
	item := memtable.Item{PK: pk.String(), SK: sortKey.String(), Indexes: indexes, Record: record}
	return stage(n.table, spaceAuth, pk.Scope(), memtable.Put{Item: item, Condition: cond})
}

// put writes one AUTH item on its own, unconditionally.
func (n *authNamespace) put(pk kg.AuthPartitionKey, sortKey kg.SortKey, record any) error {
	item, err := n.stage(pk, sortKey, record, memtable.Condition{}, nil)
	if err != nil {
		return err
	}
	return commit(n.log, item)
}

// get reads one AUTH item into dst.
func (n *authNamespace) get(pk kg.AuthPartitionKey, sortKey kg.SortKey, dst any) (bool, error) {
	return getInto(n.table, n.log, spaceAuth, pk.Scope(), pk.String(), sortKey.String(), dst)
}

// queryIndex reads one MEMBERSHIP index partition in sort-key order, strictly
// after the sort key named, at most limit items.
func (n *authNamespace) queryIndex(ipk kg.IndexKey, after string, limit int) ([]row, error) {
	return queryRows(n.table, n.log, spaceMembershipIndex, ipk.Scope(), membershipIndexName, ipk.String(), after, limit)
}
