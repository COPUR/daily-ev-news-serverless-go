package keygrammar

import (
	"fmt"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Codes owned by this package. Like the shared kernel's, they are stable and
// never reworded. A detail never repeats the rejected value: a key segment can
// be an identifier a caller supplied.
const (
	CodeSegmentInvalid sk.Code = "key_segment_invalid"
	CodeValueInvalid   sk.Code = "key_value_invalid"
	CodeOrdinalInvalid sk.Code = "key_ordinal_invalid"
	CodeTimeInvalid    sk.Code = "key_time_invalid"
	CodeBucketInvalid  sk.Code = "key_bucket_invalid"
)

// Sentinels for errors.Is. A scope that is unset is sk.ErrScopeMissing; a scope
// of the wrong kind is sk.ErrScopeMismatch.
var (
	ErrSegmentInvalid = &sk.Error{Code: CodeSegmentInvalid}
	ErrValueInvalid   = &sk.Error{Code: CodeValueInvalid}
	ErrOrdinalInvalid = &sk.Error{Code: CodeOrdinalInvalid}
	ErrTimeInvalid    = &sk.Error{Code: CodeTimeInvalid}
	ErrBucketInvalid  = &sk.Error{Code: CodeBucketInvalid}
)

func fail(code sk.Code, format string, args ...any) error {
	return &sk.Error{Code: code, Detail: fmt.Sprintf(format, args...)}
}

const (
	sep            = "#"
	tenantPrefix   = "TENANT"
	platformPrefix = "PLATFORM"
	metaSortKey    = "META"
	outboxKind     = "OUTBOX"
	inventoryKind  = "INVENTORY"

	maxSegmentBytes = 32
	maxValueBytes   = 256
	maxOutboxInTx   = 999
)

// Segment is a type, kind or namespace token: an upper-case ASCII letter
// followed by upper-case letters, digits or underscores, at most 32 bytes.
// It is a constant a context declares once, never data.
type Segment struct{ value string }

// NewSegment validates a segment.
func NewSegment(raw string) (Segment, error) {
	if raw == "" || len(raw) > maxSegmentBytes {
		return Segment{}, fail(CodeSegmentInvalid, "a segment is 1 to %d bytes", maxSegmentBytes)
	}
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		upper := c >= 'A' && c <= 'Z'
		if i == 0 && !upper {
			return Segment{}, fail(CodeSegmentInvalid, "a segment starts with an upper-case letter")
		}
		if !upper && !(c >= '0' && c <= '9') && c != '_' {
			return Segment{}, fail(CodeSegmentInvalid, "a segment holds upper-case letters, digits and underscores only")
		}
	}
	if raw == tenantPrefix || raw == platformPrefix || raw == metaSortKey {
		return Segment{}, fail(CodeSegmentInvalid, "the segment is reserved by the grammar")
	}
	return Segment{value: raw}, nil
}

// MustSegment is NewSegment for package-level declarations, where an invalid
// constant is a programming error found at start-up.
func MustSegment(raw string) Segment {
	s, err := NewSegment(raw)
	if err != nil {
		panic(err)
	}
	return s
}

// String returns the segment.
func (s Segment) String() string { return s.value }

// IsZero reports whether the segment was never set.
func (s Segment) IsZero() bool { return s.value == "" }

// Identifier is what a context passes as an aggregate identity: its own typed
// identifier, never a raw string (ADR-0003 clause 2).
type Identifier interface {
	String() string
	IsZero() bool
}

var (
	outboxSegment    = MustSegment(outboxKind)
	inventorySegment = MustSegment(inventoryKind)
)

// checkValue accepts printable ASCII other than space and '#'.
func checkValue(v string) error {
	if v == "" || len(v) > maxValueBytes {
		return fail(CodeValueInvalid, "a key value is 1 to %d bytes", maxValueBytes)
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		if c <= ' ' || c > '~' || c == '#' {
			return fail(CodeValueInvalid, "a key value holds printable ASCII other than space and '#'")
		}
	}
	return nil
}

func checkSegment(s Segment) error {
	if s.IsZero() {
		return fail(CodeSegmentInvalid, "a key needs a type or kind segment")
	}
	return nil
}

func checkIdentifier(id Identifier) error {
	if id == nil || id.IsZero() {
		return fail(CodeValueInvalid, "a key needs an aggregate identifier")
	}
	return checkValue(id.String())
}

// tenantToken renders TENANT#<tenantId>, refusing an unset or platform scope.
func tenantToken(scope sk.DataScope) (string, error) {
	if err := scope.Validate(); err != nil {
		return "", &sk.Error{Code: sk.CodeScopeMissing, Detail: "a tenant key needs a set scope"}
	}
	id, ok := scope.TenantId()
	if !ok {
		return "", &sk.Error{Code: sk.CodeScopeMismatch, Detail: "a tenant key cannot be rendered for the platform scope"}
	}
	return tenantPrefix + sep + id.String(), nil
}

// platformToken renders PLATFORM, refusing an unset or tenant scope.
func platformToken(scope sk.DataScope) (string, error) {
	if err := scope.Validate(); err != nil {
		return "", &sk.Error{Code: sk.CodeScopeMissing, Detail: "a platform key needs a set scope"}
	}
	if !scope.IsPlatform() {
		return "", &sk.Error{Code: sk.CodeScopeMismatch, Detail: "a platform key cannot be rendered for a tenant scope"}
	}
	return platformPrefix, nil
}

// TenantAggregate is a tenant aggregate's base partition,
// TENANT#<tenantId>#<TYPE>#<aggregateId> (ADR-0003 clause 2).
func TenantAggregate(scope sk.DataScope, typ Segment, id Identifier) (string, error) {
	token, err := tenantToken(scope)
	if err != nil {
		return "", err
	}
	if err := checkSegment(typ); err != nil {
		return "", err
	}
	if err := checkIdentifier(id); err != nil {
		return "", err
	}
	return token + sep + typ.value + sep + id.String(), nil
}

// TenantNamespacedAggregate is a base partition inside a physically distinct
// namespace, TENANT#<tenantId>#<NS>#<TYPE>#<aggregateId>. DATA-11's ORCH and
// AUTH namespaces are the one recorded use: IAM LeadingKeys conditions match
// the namespace, so a role limited to one cannot address the other.
func TenantNamespacedAggregate(scope sk.DataScope, namespace, typ Segment, id Identifier) (string, error) {
	token, err := tenantToken(scope)
	if err != nil {
		return "", err
	}
	if err := checkSegment(namespace); err != nil {
		return "", err
	}
	if err := checkSegment(typ); err != nil {
		return "", err
	}
	if err := checkIdentifier(id); err != nil {
		return "", err
	}
	return token + sep + namespace.value + sep + typ.value + sep + id.String(), nil
}

// PlatformAggregate is a platform reference fact's partition,
// PLATFORM#<TYPE>#<aggregateId>. It requires the platform scope.
func PlatformAggregate(scope sk.DataScope, typ Segment, id Identifier) (string, error) {
	token, err := platformToken(scope)
	if err != nil {
		return "", err
	}
	if err := checkSegment(typ); err != nil {
		return "", err
	}
	if err := checkIdentifier(id); err != nil {
		return "", err
	}
	return token + sep + typ.value + sep + id.String(), nil
}

// TenantIndex is a tenant-leading index or claim key,
// TENANT#<tenantId>#<KIND>#<value>#..., such as the state list
// (STATE#<state>#<day>#<bucket>), the inbox claim
// (INBOX#<consumer>#<kind>#<messageId>) or an idempotency key
// (IDEMPOTENCY#<operation>#<key>). Every value is checked; at least one is
// required.
func TenantIndex(scope sk.DataScope, kind Segment, values ...string) (string, error) {
	token, err := tenantToken(scope)
	if err != nil {
		return "", err
	}
	return join(token, kind, values)
}

// PlatformIndex is a platform-owned index key, PLATFORM#<KIND>#<value>#...,
// such as the tenant registry PLATFORM#ORCH#TENANTS#<bucket>.
func PlatformIndex(scope sk.DataScope, kind Segment, values ...string) (string, error) {
	token, err := platformToken(scope)
	if err != nil {
		return "", err
	}
	return join(token, kind, values)
}

func join(token string, kind Segment, values []string) (string, error) {
	if err := checkSegment(kind); err != nil {
		return "", err
	}
	if len(values) == 0 {
		return "", fail(CodeValueInvalid, "an index key needs at least one value")
	}
	out := token + sep + kind.value
	for _, v := range values {
		if err := checkValue(v); err != nil {
			return "", err
		}
		out += sep + v
	}
	return out, nil
}

// Inventory is the clause 9 inventory index partition every tenant-owned item
// carries, TENANT#<tenantId>#INVENTORY#<bucket>. The bucket comes from
// FixedBucket.
func Inventory(scope sk.DataScope, bucket string) (string, error) {
	if err := checkBucket(bucket); err != nil {
		return "", err
	}
	return TenantIndex(scope, inventorySegment, bucket)
}

// Meta is the sort key of an aggregate's root item.
func Meta() string { return metaSortKey }

// Child is the sort key of one child item in an aggregate's history,
// <KIND>#<020d ordinal>, such as REV#00000000000000000003 (ADR-0003 clause
// 11.1). Zero-padding makes byte order ordinal order. Ordinals start at one.
func Child(kind Segment, ordinal uint64) (string, error) {
	if err := checkSegment(kind); err != nil {
		return "", err
	}
	if kind == outboxSegment {
		return "", fail(CodeSegmentInvalid, "outbox rows are keyed by Outbox, not Child")
	}
	if ordinal == 0 {
		return "", fail(CodeOrdinalInvalid, "a child ordinal starts at one")
	}
	return fmt.Sprintf("%s%s%020d", kind.value, sep, ordinal), nil
}

// Outbox is the sort key of one semantic outbox row, co-located in its
// aggregate's partition: OUTBOX#V#<020d aggregateVersion>#<03d ordinal>
// (ADR-0003 clause 11.5, ADR-0004 clause 5). The version is the aggregate
// version the transaction commits; the ordinal numbers the events that one
// transition produced, from zero. Written with attribute_not_exists, a
// duplicate commit of the same version is refused rather than overwritten.
func Outbox(aggregateVersion uint64, ordinal int) (string, error) {
	if aggregateVersion == 0 {
		return "", fail(CodeOrdinalInvalid, "an outbox row needs the aggregate version it commits")
	}
	if ordinal < 0 || ordinal > maxOutboxInTx {
		return "", fail(CodeOrdinalInvalid, "an outbox ordinal is 0 to %d", maxOutboxInTx)
	}
	return fmt.Sprintf("%s%sV%s%020d%s%03d", outboxKind, sep, sep, aggregateVersion, sep, ordinal), nil
}
