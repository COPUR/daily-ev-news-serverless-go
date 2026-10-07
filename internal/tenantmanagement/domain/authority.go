package domain

import (
	"errors"
	"strings"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Errors for the authority binding.
var (
	// ErrInvalidBoundedContext rejects a context name that is not a
	// canonical lowercase identifier.
	ErrInvalidBoundedContext = errors.New("tenantmanagement: invalid bounded context name")
	// ErrInvalidWriterId rejects a writer that is not a canonical lowercase
	// identifier, and a transfer to the writer that already holds authority.
	ErrInvalidWriterId = errors.New("tenantmanagement: invalid writer id")
	// ErrInvalidAuthorityTransition rejects a transfer that is not legal
	// from the binding's current phase.
	ErrInvalidAuthorityTransition = errors.New("tenantmanagement: invalid authority transition")
)

// parseSlug is the canonical lowercase identifier grammar shared by the
// region, context and writer value objects: ASCII letters, digits and
// interior hyphens, trimmed and case-folded.
func parseSlug(raw string, maxLength int) (string, bool) {
	value := strings.ToLower(strings.TrimSpace(raw))
	if value == "" || len(value) > maxLength {
		return "", false
	}
	if strings.HasPrefix(value, "-") || strings.HasSuffix(value, "-") {
		return "", false
	}
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9':
		case r == '-':
		default:
			return "", false
		}
	}
	return value, true
}

// maxNameLength bounds a context or writer identifier.
const maxNameLength = 64

// BoundedContext names one of the platform's bounded contexts. Authority is
// held per tenant and per context, so the name is part of the binding's
// identity rather than a label on it.
type BoundedContext struct {
	value string
}

// ParseBoundedContext canonicalises and validates a context name.
func ParseBoundedContext(raw string) (BoundedContext, error) {
	value, ok := parseSlug(raw, maxNameLength)
	if !ok {
		return BoundedContext{}, ErrInvalidBoundedContext
	}
	return BoundedContext{value: value}, nil
}

// String returns the canonical name.
func (c BoundedContext) String() string { return c.value }

// IsZero reports whether the name was never parsed.
func (c BoundedContext) IsZero() bool { return c.value == "" }

// Equal compares two names by canonical value.
func (c BoundedContext) Equal(other BoundedContext) bool { return c.value == other.value }

// WriterId names the one deployable that may write a tenant's facts for one
// bounded context.
type WriterId struct {
	value string
}

// ParseWriterId canonicalises and validates a writer identifier.
func ParseWriterId(raw string) (WriterId, error) {
	value, ok := parseSlug(raw, maxNameLength)
	if !ok {
		return WriterId{}, ErrInvalidWriterId
	}
	return WriterId{value: value}, nil
}

// String returns the canonical writer identifier.
func (w WriterId) String() string { return w.value }

// IsZero reports whether the identifier was never parsed.
func (w WriterId) IsZero() bool { return w.value == "" }

// AuthorityPhase says whether a transfer is in flight.
type AuthorityPhase uint8

const (
	// AuthorityUnknown is the zero value.
	AuthorityUnknown AuthorityPhase = iota
	// AuthorityCurrent is one settled writer.
	AuthorityCurrent
	// AuthorityTransferring has a successor chosen; the outgoing writer
	// still holds authority until the transfer completes.
	AuthorityTransferring
)

func (p AuthorityPhase) String() string {
	switch p {
	case AuthorityCurrent:
		return "current"
	case AuthorityTransferring:
		return "transferring"
	default:
		return "unknown"
	}
}

// TenantAuthorityBinding names exactly one writer for one tenant and one
// bounded context, and the epoch that fences work issued under a previous
// writer.
//
// Exactly one writer holds authority at every instant, mid-transfer included.
// Two writers for one fact is the failure this aggregate exists to prevent,
// so the incoming writer acquires authority on arrival and never alongside
// the outgoing one. Physical co-location of rows in a pooled table changes
// nothing here: this binding, and not the storage layout, says who writes.
type TenantAuthorityBinding struct {
	scope    sk.DataScope
	context  BoundedContext
	writer   WriterId
	incoming WriterId
	phase    AuthorityPhase
	epoch    uint64
}

// BindAuthority names the first writer for a tenant and context at epoch 1.
func BindAuthority(scope sk.DataScope, context BoundedContext, writer WriterId) (TenantAuthorityBinding, error) {
	if err := scope.Validate(); err != nil {
		return TenantAuthorityBinding{}, err
	}
	if context.IsZero() {
		return TenantAuthorityBinding{}, ErrInvalidBoundedContext
	}
	if writer.IsZero() {
		return TenantAuthorityBinding{}, ErrInvalidWriterId
	}
	return TenantAuthorityBinding{
		scope:   scope,
		context: context,
		writer:  writer,
		phase:   AuthorityCurrent,
		epoch:   1,
	}, nil
}

// Scope returns the binding's DataScope.
func (b TenantAuthorityBinding) Scope() sk.DataScope { return b.scope }

// TenantScope returns the owning scope in its concrete type.
func (b TenantAuthorityBinding) TenantScope() sk.DataScope { return b.scope }

// Context returns the bounded context this binding is for.
func (b TenantAuthorityBinding) Context() BoundedContext { return b.context }

// Writer returns the one writer that currently holds authority.
func (b TenantAuthorityBinding) Writer() WriterId { return b.writer }

// Phase returns whether a transfer is in flight.
func (b TenantAuthorityBinding) Phase() AuthorityPhase { return b.phase }

// AuthorityEpoch returns the epoch that fences work issued under a previous
// writer.
func (b TenantAuthorityBinding) AuthorityEpoch() uint64 { return b.epoch }

// Incoming returns the successor a transfer in flight will hand authority
// to, if any. It holds no authority until the transfer completes.
func (b TenantAuthorityBinding) Incoming() (WriterId, bool) {
	if b.phase != AuthorityTransferring {
		return WriterId{}, false
	}
	return b.incoming, true
}

// IsWrittenBy reports whether this writer holds authority. The zero binding
// answers no to everyone, so an unbound context has no writer rather than any
// writer.
func (b TenantAuthorityBinding) IsWrittenBy(writer WriterId) bool {
	return b.phase != AuthorityUnknown && !writer.IsZero() && b.writer == writer
}

// BeginTransfer chooses a successor. Authority does not move yet.
func (b TenantAuthorityBinding) BeginTransfer(target WriterId) (TenantAuthorityBinding, error) {
	if b.phase != AuthorityCurrent {
		return TenantAuthorityBinding{}, ErrInvalidAuthorityTransition
	}
	if target.IsZero() || target == b.writer {
		return TenantAuthorityBinding{}, ErrInvalidWriterId
	}
	b.incoming = target
	b.phase = AuthorityTransferring
	return b, nil
}

// CompleteTransfer moves authority to the successor and advances the epoch,
// which is the moment work issued under the old writer becomes stale.
func (b TenantAuthorityBinding) CompleteTransfer() (TenantAuthorityBinding, error) {
	if b.phase != AuthorityTransferring {
		return TenantAuthorityBinding{}, ErrInvalidAuthorityTransition
	}
	b.writer = b.incoming
	b.incoming = WriterId{}
	b.phase = AuthorityCurrent
	b.epoch++
	return b, nil
}
