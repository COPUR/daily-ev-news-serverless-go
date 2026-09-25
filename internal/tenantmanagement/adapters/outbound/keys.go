package outbound

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// DATA-11 keeps two physically distinct partition-key namespaces in one table
// (BOM DATA-11; Pool §6; ADR-0003 clause 2 as amended by DKP-00):
//
//	protected authority   PK = TENANT#<tenantId>#AUTH#<TYPE>#<id>    SK = META
//	orchestration         PK = TENANT#<tenantId>#ORCH#<TYPE>#<id>    (no record here yet)
//	tenant registry       PK = PLATFORM#ORCH#TENANTS#<bucket>        SK = <tenantId>
//	membership listing    GSI PK = TENANT#<tenantId>#LIST#MEMBERSHIP GSI SK = <subject>
//
// Every record this store holds is current authority, so every one of them is
// an AUTH item: the account, each membership, the placement, the entitlement
// profile, each context's authority binding and each allowlist entry. ORCH
// holds pending requests, manifests and outbox metadata, "never current
// authority" (domain architecture §11); the only ORCH item the harness needs
// is the platform tenant registry that account listing reads, which
// provisioning binds before any authority exists (BOM FN-API-09).
//
// The namespace is a partition-key segment and never a sort-key discriminator
// or an attribute, because the policy that keeps API roles out of authority
// data, dynamodb:LeadingKeys, matches partition keys only. These builders are
// the only place in this context that renders a key, and each one renders
// exactly one namespace: there is no function here that takes the namespace
// as an argument, so an orchestration write cannot be pointed at an authority
// key by passing the wrong value.

// ErrUnscoped refuses an operation on a scope nobody set. It is not
// application.ErrNotFound on purpose: a forgotten scope parameter must read as
// a defect on this side, never as an absent record the caller may create.
var ErrUnscoped = errors.New("tenantmanagement/outbound: no data scope was supplied")

// errPlatformScope refuses the platform scope where a tenant key is needed.
// Every authority record is tenant-owned; the platform has no AUTH partition,
// so a platform-scoped read or write of one addresses nothing.
var errPlatformScope = errors.New("tenantmanagement/outbound: the platform scope has no tenant partition")

// errKey refuses a key part the grammar cannot carry. It never repeats the
// value.
var errKey = errors.New("tenantmanagement/outbound: a key part is not usable")

var (
	authorityNamespace     = keygrammar.MustSegment("AUTH")
	orchestrationNamespace = keygrammar.MustSegment("ORCH")

	accountType      = keygrammar.MustSegment("ACCOUNT")
	membershipType   = keygrammar.MustSegment("MEMBERSHIP")
	placementType    = keygrammar.MustSegment("PLACEMENT")
	entitlementsType = keygrammar.MustSegment("ENTITLEMENTS")
	authorityType    = keygrammar.MustSegment("AUTHORITY")
	allowlistType    = keygrammar.MustSegment("ALLOWLIST")

	listKind = keygrammar.MustSegment("LIST")
)

const (
	// registryValue names the tenant registry inside the platform ORCH
	// namespace.
	registryValue = "TENANTS"
	// registryBuckets is the registry's fixed bucket count. It starts at one
	// (ADR-0003 clause 11.6): one registry partition, no sharding. Raising it
	// is a clause 10 amendment; List already reads every bucket.
	registryBuckets = keygrammar.FirstBucketCount
)

// keyPart is a value the grammar accepts as an aggregate identifier.
type keyPart string

func (k keyPart) String() string { return string(k) }
func (k keyPart) IsZero() bool   { return k == "" }

// digest is the identifier for a value the grammar cannot carry as it is. A
// membership subject is whatever the identity provider issued, and a service
// name and command family are free text; any of them may hold a '#' or a
// space. The digest is fixed-width lower-case hex, so it can never contain a
// separator or spell a namespace segment. The record keeps the value itself.
func digest(parts ...string) keyPart {
	h := sha256.New()
	for _, part := range parts {
		// A length prefix keeps ("ab", "c") and ("a", "bc") apart.
		var size [8]byte
		binary.BigEndian.PutUint64(size[:], uint64(len(part)))
		_, _ = h.Write(size[:]) // hash.Hash.Write never returns an error
		_, _ = h.Write([]byte(part))
	}
	return keyPart(hex.EncodeToString(h.Sum(nil)))
}

// tenantOf returns the tenant a scope names, refusing an unset scope and the
// platform scope.
func tenantOf(scope sk.DataScope) (sk.TenantId, error) {
	if err := scope.Validate(); err != nil {
		return sk.TenantId{}, ErrUnscoped
	}
	id, ok := scope.TenantId()
	if !ok {
		return sk.TenantId{}, errPlatformScope
	}
	return id, nil
}

// authorityKey renders one protected authority item's partition key,
// TENANT#<tenantId>#AUTH#<TYPE>#<id>. It is the only renderer of the AUTH
// namespace.
func authorityKey(scope sk.DataScope, typ keygrammar.Segment, id keygrammar.Identifier) (string, error) {
	if _, err := tenantOf(scope); err != nil {
		return "", err
	}
	key, err := keygrammar.TenantNamespacedAggregate(scope, authorityNamespace, typ, id)
	if err != nil {
		return "", errKey
	}
	return key, nil
}

// AccountKey is the tenant account's partition key. The account is a
// singleton per tenant, so its identifier is the tenant's own.
func AccountKey(scope sk.DataScope) (string, error) {
	id, err := tenantOf(scope)
	if err != nil {
		return "", err
	}
	return authorityKey(scope, accountType, id)
}

// MembershipKey is one membership's partition key. The subject is carried as
// its digest; see digest.
func MembershipKey(scope sk.DataScope, subject string) (string, error) {
	if strings.TrimSpace(subject) == "" {
		return "", errKey
	}
	return authorityKey(scope, membershipType, digest(subject))
}

// PlacementKey is the tenant placement's partition key.
func PlacementKey(scope sk.DataScope) (string, error) {
	id, err := tenantOf(scope)
	if err != nil {
		return "", err
	}
	return authorityKey(scope, placementType, id)
}

// EntitlementsKey is the entitlement profile's partition key.
func EntitlementsKey(scope sk.DataScope) (string, error) {
	id, err := tenantOf(scope)
	if err != nil {
		return "", err
	}
	return authorityKey(scope, entitlementsType, id)
}

// AuthorityBindingKey is one bounded context's authority binding partition
// key. A context name is a lower-case slug, which the grammar carries as it
// is.
func AuthorityBindingKey(scope sk.DataScope, boundedContext domain.BoundedContext) (string, error) {
	if boundedContext.IsZero() {
		return "", errKey
	}
	return authorityKey(scope, authorityType, keyPart(boundedContext.String()))
}

// AllowlistKey is one allowlist entry's partition key: one system service for
// one command family, carried as their digest.
func AllowlistKey(scope sk.DataScope, service sk.SystemService, commandFamily string) (string, error) {
	if strings.TrimSpace(string(service)) == "" || strings.TrimSpace(commandFamily) == "" {
		return "", errKey
	}
	return authorityKey(scope, allowlistType, digest(string(service), commandFamily))
}

// MembershipListKey is the partition key of the tenant-leading index a
// tenant's memberships are listed from. Each membership item carries it with
// its subject as the index sort key, so a listing is a query on one tenant's
// index partition and never a walk of the table.
func MembershipListKey(scope sk.DataScope) (string, error) {
	if _, err := tenantOf(scope); err != nil {
		return "", err
	}
	key, err := keygrammar.TenantIndex(scope, listKind, membershipType.String())
	if err != nil {
		return "", errKey
	}
	return key, nil
}

// RegistryKey is the partition of the platform tenant registry that holds a
// tenant: PLATFORM#ORCH#TENANTS#<bucket>, with the tenant id as the sort key.
// It needs the platform scope, and the tenant it files is a value in the key,
// never the scope of the write.
func RegistryKey(platform sk.DataScope, tenant sk.TenantId) (string, error) {
	if tenant.IsZero() {
		return "", errKey
	}
	bucket, err := keygrammar.FixedBucket(registryBuckets, tenant.String())
	if err != nil {
		return "", errKey
	}
	return registryPartition(platform, bucket)
}

// registryPartition renders one registry bucket's partition key. A tenant
// scope is refused as a scope mismatch: a tenant reading the registry would be
// a tenant reading its neighbours.
func registryPartition(platform sk.DataScope, bucket string) (string, error) {
	if err := platform.Validate(); err != nil {
		return "", ErrUnscoped
	}
	if !platform.IsPlatform() {
		return "", application.ErrScopeMismatch
	}
	key, err := keygrammar.PlatformIndex(platform, orchestrationNamespace, registryValue, bucket)
	if err != nil {
		return "", errKey
	}
	return key, nil
}
