package keygrammar

import (
	"strings"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// PartitionKey is a rendered base-table partition key. It remembers whose it
// is and which aggregate it names, so an inventory entry can be derived from
// it rather than restated beside it. The zero value is not a key.
type PartitionKey struct {
	value    string
	tenant   sk.TenantId
	platform bool
	typ      string
	id       string
}

// String is the rendered key.
func (k PartitionKey) String() string { return k.value }

// IsZero reports whether the key was never built.
func (k PartitionKey) IsZero() bool { return k.value == "" }

// Scope is the scope the key was built for; the zero key has the unset scope.
func (k PartitionKey) Scope() sk.DataScope { return scopeOf(k.tenant, k.platform) }

func (k PartitionKey) base() PartitionKey { return k }

// OrchPartitionKey is a DATA-11 orchestration-namespace key, tenant
// (TENANT#<t>#ORCH#...) or platform (PLATFORM#ORCH#...). It is its own type so
// that an orchestration writer cannot be handed an AUTH key.
type OrchPartitionKey struct{ key PartitionKey }

// String is the rendered key.
func (k OrchPartitionKey) String() string { return k.key.value }

// IsZero reports whether the key was never built.
func (k OrchPartitionKey) IsZero() bool { return k.key.IsZero() }

// Scope is the scope the key was built for.
func (k OrchPartitionKey) Scope() sk.DataScope { return k.key.Scope() }

func (k OrchPartitionKey) base() PartitionKey { return k.key }

// AuthPartitionKey is a DATA-11 protected-authority key, TENANT#<t>#AUTH#...,
// which FN-WRK-29 alone writes. There is no platform form.
type AuthPartitionKey struct{ key PartitionKey }

// String is the rendered key.
func (k AuthPartitionKey) String() string { return k.key.value }

// IsZero reports whether the key was never built.
func (k AuthPartitionKey) IsZero() bool { return k.key.IsZero() }

// Scope is the scope the key was built for.
func (k AuthPartitionKey) Scope() sk.DataScope { return k.key.Scope() }

func (k AuthPartitionKey) base() PartitionKey { return k.key }

// ErasurePartitionKey is a DATA-16 erasure-ledger key,
// TENANT#<t>#ERASURE#<TYPE>#<id>: the tenant identifier's never-reuse
// reservation and its append-only decisions and tombstone. FN-WRK-29 alone
// writes it, and never updates or deletes an item under it. There is no
// platform form.
//
// It is deliberately not a BaseKey. InventoryEntry accepts only a BaseKey,
// so no clause 9 inventory pair can be rendered for a ledger item: the
// inventory is what the restore, export and erasure workers enumerate, and
// ADR-0013 clause 8 excludes the ledger from every tenant deletion role and
// replays it from an independently retained copy rather than restoring it
// with the tenant (ADR-0003 clauses 9 and 11.7).
type ErasurePartitionKey struct{ key PartitionKey }

// String is the rendered key.
func (k ErasurePartitionKey) String() string { return k.key.value }

// IsZero reports whether the key was never built.
func (k ErasurePartitionKey) IsZero() bool { return k.key.IsZero() }

// Scope is the scope the key was built for.
func (k ErasurePartitionKey) Scope() sk.DataScope { return k.key.Scope() }

// BaseKey is any base-table partition key a tenant inventory may name. It is
// sealed: only PartitionKey, OrchPartitionKey and AuthPartitionKey implement
// it. ErasurePartitionKey does not, on purpose (see above).
type BaseKey interface {
	String() string
	base() PartitionKey
}

// TenantPartition renders TENANT#<tenantId>#<TYPE>#<aggregateId>, the
// aggregate partition of ADR-0003 clause 2. The partition is the aggregate,
// never the tenant. It refuses the platform scope and an unset scope.
func TenantPartition(scope sk.DataScope, typ AggregateType, id Identifier) (PartitionKey, error) {
	return tenantKey(scope, "", typ, id)
}

// PlatformPartition renders PLATFORM#<TYPE>#<aggregateId> for a platform
// reference fact. It refuses a tenant scope and an unset scope: a tenant
// never writes platform scope.
func PlatformPartition(scope sk.DataScope, typ AggregateType, id Identifier) (PartitionKey, error) {
	return platformKey(scope, "", typ, id)
}

// TenantOrchPartition renders TENANT#<tenantId>#ORCH#<TYPE>#<aggregateId>, the
// DATA-11 orchestration namespace API writers use.
func TenantOrchPartition(scope sk.DataScope, typ AggregateType, id Identifier) (OrchPartitionKey, error) {
	key, err := tenantKey(scope, orchNamespace, typ, id)
	return OrchPartitionKey{key: key}, err
}

// TenantAuthPartition renders TENANT#<tenantId>#AUTH#<TYPE>#<aggregateId>, the
// DATA-11 protected authority namespace. It is a separate function from
// TenantOrchPartition on purpose (ADR-0003 clause 2): no call site renders
// both namespaces through one parameter.
func TenantAuthPartition(scope sk.DataScope, typ AggregateType, id Identifier) (AuthPartitionKey, error) {
	key, err := tenantKey(scope, authNamespace, typ, id)
	return AuthPartitionKey{key: key}, err
}

// TenantErasurePartition renders TENANT#<tenantId>#ERASURE#<TYPE>#<id>, the
// DATA-16 erasure-ledger namespace. It is its own function and returns its
// own key type, separate from TenantOrchPartition and TenantAuthPartition, so
// neither an orchestration nor an authority writer can obtain a ledger key,
// and ERASURE is reserved, so no generic builder renders a prefix of it. It
// refuses the platform scope and an unset scope: a ledger item always
// belongs to one tenant identifier.
func TenantErasurePartition(scope sk.DataScope, typ AggregateType, id Identifier) (ErasurePartitionKey, error) {
	key, err := tenantKey(scope, erasureNamespace, typ, id)
	return ErasurePartitionKey{key: key}, err
}

// PlatformOrchPartition renders PLATFORM#ORCH#<TYPE>#<aggregateId> for
// platform orchestration, for example the account registry
// PLATFORM#ORCH#TENANTS#<fixedBucket>, whose identity is a FixedBucket.
func PlatformOrchPartition(scope sk.DataScope, typ AggregateType, id Identifier) (OrchPartitionKey, error) {
	key, err := platformKey(scope, orchNamespace, typ, id)
	return OrchPartitionKey{key: key}, err
}

// InboxKind is the closed set of message kinds an inbox claim normalizes
// (Pool section 6): a fact's eventId, a command's commandId, or an
// operational resultId.
type InboxKind uint8

// The inbox kinds. The zero value is not a kind.
const (
	InboxFact InboxKind = iota + 1
	InboxCommand
	InboxResult
)

// String renders the kind's segment, or "" for an unknown kind.
func (k InboxKind) String() string {
	switch k {
	case InboxFact:
		return "FACT"
	case InboxCommand:
		return "COMMAND"
	case InboxResult:
		return "RESULT"
	default:
		return ""
	}
}

// TenantInboxPartition renders ADR-0004 clause 6's inbox claim key,
// TENANT#<tenantId>#INBOX#<CONSUMER>#<KIND>#<messageId>. One claim is one
// partition, so a consumer's claims never share a hot partition.
func TenantInboxPartition(scope sk.DataScope, consumer Consumer, kind InboxKind, messageId Identifier) (PartitionKey, error) {
	prefix, tenant, err := tenantPrefix(scope)
	if err != nil {
		return PartitionKey{}, err
	}
	parts, id, err := inboxParts(consumer, kind, messageId)
	if err != nil {
		return PartitionKey{}, err
	}
	return partition(PartitionKey{tenant: tenant, typ: inboxSegment, id: id}, append([]string{prefix}, parts...))
}

// PlatformInboxPartition renders the distinct platform equivalent,
// PLATFORM#INBOX#<CONSUMER>#<KIND>#<messageId>.
func PlatformInboxPartition(scope sk.DataScope, consumer Consumer, kind InboxKind, messageId Identifier) (PartitionKey, error) {
	if err := requirePlatform(scope); err != nil {
		return PartitionKey{}, err
	}
	parts, id, err := inboxParts(consumer, kind, messageId)
	if err != nil {
		return PartitionKey{}, err
	}
	return partition(PartitionKey{platform: true, typ: inboxSegment, id: id}, append([]string{platformSegment}, parts...))
}

// TenantIdempotencyPartition renders Pool section 6's idempotent command key,
// TENANT#<tenantId>#IDEMPOTENCY#<OPERATION>#<key>. The operation segment keeps
// one key reused by two commands from colliding.
func TenantIdempotencyPartition(scope sk.DataScope, operation Operation, key Identifier) (PartitionKey, error) {
	prefix, tenant, err := tenantPrefix(scope)
	if err != nil {
		return PartitionKey{}, err
	}
	op, err := token("an operation", string(operation), nil)
	if err != nil {
		return PartitionKey{}, err
	}
	value, err := identifier(key)
	if err != nil {
		return PartitionKey{}, err
	}
	return partition(PartitionKey{tenant: tenant, typ: idempotencySegment, id: value},
		[]string{prefix, idempotencySegment, op, value})
}

func inboxParts(consumer Consumer, kind InboxKind, messageId Identifier) ([]string, string, error) {
	c, err := token("a consumer", string(consumer), nil)
	if err != nil {
		return nil, "", err
	}
	k := kind.String()
	if k == "" {
		return nil, "", newError(CodeTokenInvalid, "an inbox kind must be FACT, COMMAND or RESULT")
	}
	id, err := identifier(messageId)
	if err != nil {
		return nil, "", err
	}
	return []string{inboxSegment, c, k, id}, id, nil
}

func tenantKey(scope sk.DataScope, namespace string, typ AggregateType, id Identifier) (PartitionKey, error) {
	prefix, tenant, err := tenantPrefix(scope)
	if err != nil {
		return PartitionKey{}, err
	}
	t, value, err := typeAndId(typ, id)
	if err != nil {
		return PartitionKey{}, err
	}
	parts := []string{prefix}
	if namespace != "" {
		parts = append(parts, namespace)
	}
	return partition(PartitionKey{tenant: tenant, typ: t, id: value}, append(parts, t, value))
}

func platformKey(scope sk.DataScope, namespace string, typ AggregateType, id Identifier) (PartitionKey, error) {
	if err := requirePlatform(scope); err != nil {
		return PartitionKey{}, err
	}
	t, value, err := typeAndId(typ, id)
	if err != nil {
		return PartitionKey{}, err
	}
	parts := []string{platformSegment}
	if namespace != "" {
		parts = append(parts, namespace)
	}
	return partition(PartitionKey{platform: true, typ: t, id: value}, append(parts, t, value))
}

func typeAndId(typ AggregateType, id Identifier) (string, string, error) {
	t, err := token("an aggregate type", string(typ), reservedTypes)
	if err != nil {
		return "", "", err
	}
	value, err := identifier(id)
	if err != nil {
		return "", "", err
	}
	return t, value, nil
}

func partition(key PartitionKey, parts []string) (PartitionKey, error) {
	value := strings.Join(parts, separator)
	if len(value) > MaxPartitionKeyBytes {
		return PartitionKey{}, newError(CodeKeyTooLong, "a partition key exceeds its bound")
	}
	key.value = value
	return key, nil
}

// tenantPrefix renders TENANT#<tenantId> from the scope's TenantId. It is
// the only place this package spells a tenant, and it never reads
// DataScope.String.
func tenantPrefix(scope sk.DataScope) (string, sk.TenantId, error) {
	if err := scope.Validate(); err != nil {
		return "", sk.TenantId{}, &Error{Code: CodeScopeMissing, Detail: "a key needs a data scope", cause: err}
	}
	tenant, ok := scope.TenantId()
	if !ok {
		return "", sk.TenantId{}, newError(CodeScopeWrong, "a tenant-owned key needs a tenant scope; the platform scope has no tenant partition")
	}
	return tenantSegment + separator + tenant.String(), tenant, nil
}

func requirePlatform(scope sk.DataScope) error {
	if err := scope.Validate(); err != nil {
		return &Error{Code: CodeScopeMissing, Detail: "a key needs a data scope", cause: err}
	}
	if !scope.IsPlatform() {
		return newError(CodeScopeWrong, "a platform key needs the platform scope; a tenant never writes platform scope")
	}
	return nil
}

func scopeOf(tenant sk.TenantId, platform bool) sk.DataScope {
	switch {
	case platform:
		return sk.PlatformScope()
	case !tenant.IsZero():
		return sk.TenantScope(tenant)
	default:
		return sk.DataScope{}
	}
}
