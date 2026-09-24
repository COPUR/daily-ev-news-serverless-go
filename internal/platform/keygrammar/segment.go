package keygrammar

import (
	"reflect"
	"strconv"
	"unicode"
	"unicode/utf8"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Bounds on what a key may be built from. The two key bounds are DynamoDB's
// documented key-attribute limits (partition 2048 bytes, sort 1024 bytes) as
// cited in ADR-0003; WP-2.1 re-confirms them against current AWS
// documentation before anything else depends on them. The token and
// identifier bounds are grammar bounds chosen here, before any measurement,
// so that a key built from bounded parts cannot approach those limits by
// accident.
const (
	// MaxTokenBytes bounds a TYPE, label, query, operation or consumer token.
	MaxTokenBytes = 64
	// MaxIdentifierBytes bounds one identifier segment.
	MaxIdentifierBytes = 256
	// MaxPartitionKeyBytes bounds a rendered partition or GSI partition key.
	MaxPartitionKeyBytes = 2048
	// MaxSortKeyBytes bounds a rendered sort or GSI sort key.
	MaxSortKeyBytes = 1024
)

// The segment types. Each is a distinct named type, so an aggregate TYPE
// cannot be passed where a child label is expected without a visible
// conversion, and each is validated by every builder that renders it: a token
// is 1..MaxTokenBytes of upper-case A-Z, 0-9 and underscore, starting with a
// letter. A context declares its tokens as typed constants in its outbound
// adapter, for example
//
//	const articleType keygrammar.AggregateType = "ARTICLE"
type (
	// AggregateType is the <TYPE> segment of an aggregate partition.
	AggregateType string
	// Label names one segment of a sort key: a child (REV, VER), or a part
	// of a composite sort key (UPDATED, ARTICLE).
	Label string
	// Query names a GSI listing (STATE, MEMBERSHIP).
	Query string
	// Operation names the command an idempotency key belongs to.
	Operation string
	// Consumer names the deployable that claims an inbox message.
	Consumer string
)

// Tokens that open a structural form. The generic builders refuse them, so
// that no generic key is also a prefix of a namespaced, erasure-ledger,
// inbox, idempotency or inventory key.
var (
	reservedTypes = map[string]bool{
		orchNamespace: true, authNamespace: true, erasureNamespace: true, inboxSegment: true,
		idempotencySegment: true, inventorySegment: true,
	}
	// OUTBOX is reserved as a query too, so no generic listing renders
	// PLATFORM#OUTBOX#... or TENANT#<t>#OUTBOX#...: the platform pending
	// outbox index is PlatformOutboxPartition's alone (DKP-13).
	reservedQueries = map[string]bool{
		orchNamespace: true, authNamespace: true, erasureNamespace: true, inboxSegment: true,
		idempotencySegment: true, inventorySegment: true, outboxSegment: true,
	}
	reservedLabels = map[string]bool{metaSortKey: true, outboxSegment: true}
)

const (
	tenantSegment      = "TENANT"
	platformSegment    = "PLATFORM"
	orchNamespace      = "ORCH"
	authNamespace      = "AUTH"
	erasureNamespace   = "ERASURE"
	inboxSegment       = "INBOX"
	idempotencySegment = "IDEMPOTENCY"
	inventorySegment   = "INVENTORY"
	metaSortKey        = "META"
	outboxSegment      = "OUTBOX"
	outboxVersionTag   = "V"
	separator          = "#"
)

// token validates one segment token. The detail names the kind of token, never
// its value.
func token(kind, value string, reserved map[string]bool) (string, error) {
	if len(value) == 0 || len(value) > MaxTokenBytes {
		return "", newError(CodeTokenInvalid, kind+" must be 1.."+strconv.Itoa(MaxTokenBytes)+" bytes")
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		switch {
		case c >= 'A' && c <= 'Z':
		case i > 0 && (c >= '0' && c <= '9' || c == '_'):
		default:
			return "", newError(CodeTokenInvalid, kind+" must be upper-case A-Z, 0-9 and underscore, starting with a letter")
		}
	}
	if reserved[value] {
		return "", newError(CodeTokenReserved, kind+" is a reserved structural token")
	}
	return value, nil
}

// Identifier is anything that renders an identifier segment: a context's own
// typed aggregate id, a sharedkernel.TenantId, a FixedBucket, or an Id. A raw
// string is not one, so a free string cannot be passed by accident; the value
// is validated whatever its type.
type Identifier interface{ String() string }

// Id is an identifier segment for a context whose identity is a string rather
// than a typed value. It exists only through ParseId.
type Id struct{ value string }

// ParseId validates an identifier segment: non-empty, at most
// MaxIdentifierBytes, valid UTF-8, and free of '#', control characters and
// white space.
func ParseId(value string) (Id, error) {
	if err := checkIdentifier(value); err != nil {
		return Id{}, err
	}
	return Id{value: value}, nil
}

// String returns the identifier, or "" for the zero Id.
func (i Id) String() string { return i.value }

// IsZero reports whether the Id was never parsed.
func (i Id) IsZero() bool { return i.value == "" }

func checkIdentifier(value string) error {
	if len(value) == 0 || len(value) > MaxIdentifierBytes {
		return newError(CodeIdentifierInvalid, "an identifier must be 1.."+strconv.Itoa(MaxIdentifierBytes)+" bytes")
	}
	if !utf8.ValidString(value) {
		return newError(CodeIdentifierInvalid, "an identifier must be valid UTF-8")
	}
	for _, r := range value {
		if r == '#' || unicode.IsControl(r) || unicode.IsSpace(r) {
			return newError(CodeIdentifierInvalid, "an identifier may not contain '#', a control character or white space")
		}
	}
	return nil
}

// identifier renders an Identifier after refusing the values that would put
// a scope where an identity belongs.
func identifier(id Identifier) (string, error) {
	if id == nil {
		return "", newError(CodeIdentifierInvalid, "an identifier is required")
	}
	// A typed nil pointer would panic inside its own String method.
	if v := reflect.ValueOf(id); v.Kind() == reflect.Pointer && v.IsNil() {
		return "", newError(CodeIdentifierInvalid, "an identifier is required")
	}
	switch id.(type) {
	case sk.DataScope, *sk.DataScope:
		// The scope is its own parameter. Rendering it again as an identity
		// would make the key's tenant say two things.
		return "", newError(CodeIdentifierInvalid, "a scope is not an identifier")
	}
	value := id.String()
	if err := checkIdentifier(value); err != nil {
		return "", err
	}
	return value, nil
}
