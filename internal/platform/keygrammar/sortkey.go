package keygrammar

import (
	"fmt"
	"strings"
	"time"
)

// SortKey is a rendered sort key, base table or GSI. The zero value is not a
// key.
type SortKey struct{ value string }

// String is the rendered key.
func (k SortKey) String() string { return k.value }

// IsZero reports whether the key was never built.
func (k SortKey) IsZero() bool { return k.value == "" }

// MaxOutboxOrdinal is the largest event ordinal within one aggregate version
// that the outbox sort key's three-digit field holds.
const MaxOutboxOrdinal = 999

// MaxSortKeyParts bounds a composite sort key.
const MaxSortKeyParts = 4

// Meta is SK=META, the item carrying an aggregate's state, expected version
// and a summary of its current child (ADR-0003 clause 11.1).
func Meta() SortKey { return SortKey{value: metaSortKey} }

// ChildSortKey renders <LABEL>#<020d ordinal>, one history child under the
// aggregate partition: REV for Content revisions, VER for Newsletter versions
// (ADR-0003 clause 11.1). Twenty digits hold every uint64, so text order is
// ordinal order.
func ChildSortKey(label Label, ordinal uint64) (SortKey, error) {
	return SortKeyOf(OrdinalPart(label, ordinal))
}

// OutboxSortKey renders OUTBOX#V#<020d aggregateVersion>#<03d ordinal>, the
// co-located semantic outbox item of ADR-0003 clause 11.5 and ADR-0004
// clause 5. It is ordered by aggregate version and needs no sequence counter.
// Version zero is refused: an outbox row records a committed transition, and
// an unset version is the likelier source of a zero than a real one.
func OutboxSortKey(aggregateVersion uint64, ordinal int) (SortKey, error) {
	if aggregateVersion == 0 {
		return SortKey{}, newError(CodeOrdinalInvalid, "an outbox key needs the committed aggregate version, which is at least one")
	}
	if ordinal < 0 || ordinal > MaxOutboxOrdinal {
		return SortKey{}, newError(CodeOrdinalInvalid, "an outbox ordinal must be 0..999")
	}
	return SortKey{value: fmt.Sprintf("%s#%s#%020d#%03d", outboxSegment, outboxVersionTag, aggregateVersion, ordinal)}, nil
}

// Part is one <LABEL>#<value> pair of a composite sort key. It is built by
// IdPart, OrdinalPart or TimePart; the zero Part is refused.
type Part struct {
	label string
	value string
	err   error
}

// IdPart is <LABEL>#<identifier>.
func IdPart(label Label, id Identifier) Part {
	l, err := token("a sort key label", string(label), reservedLabels)
	if err != nil {
		return Part{err: err}
	}
	value, err := identifier(id)
	if err != nil {
		return Part{err: err}
	}
	return Part{label: l, value: value}
}

// OrdinalPart is <LABEL>#<020d ordinal>.
func OrdinalPart(label Label, ordinal uint64) Part {
	l, err := token("a sort key label", string(label), reservedLabels)
	if err != nil {
		return Part{err: err}
	}
	return Part{label: l, value: fmt.Sprintf("%020d", ordinal)}
}

// TimePart is <LABEL>#<KeyTime(t)>, for example UPDATED#<time> in a state
// listing's sort key.
func TimePart(label Label, t time.Time) Part {
	l, err := token("a sort key label", string(label), reservedLabels)
	if err != nil {
		return Part{err: err}
	}
	value, err := KeyTime(t)
	if err != nil {
		return Part{err: err}
	}
	return Part{label: l, value: value}
}

// SortKeyOf joins one to MaxSortKeyParts parts:
// <LABEL>#<value>[#<LABEL>#<value>...]. A label is used with one kind of value
// within a table: IdPart("REV", x) and OrdinalPart("REV", n) could otherwise
// render the same text.
func SortKeyOf(parts ...Part) (SortKey, error) {
	if len(parts) == 0 || len(parts) > MaxSortKeyParts {
		return SortKey{}, newError(CodeKeyInvalid, "a composite sort key has 1..4 parts")
	}
	rendered := make([]string, 0, 2*len(parts))
	for _, p := range parts {
		if p.err != nil {
			return SortKey{}, p.err
		}
		if p.label == "" {
			return SortKey{}, newError(CodeKeyInvalid, "a sort key part was never built")
		}
		rendered = append(rendered, p.label, p.value)
	}
	return sortKey(strings.Join(rendered, separator))
}

func sortKey(value string) (SortKey, error) {
	if len(value) > MaxSortKeyBytes {
		return SortKey{}, newError(CodeKeyTooLong, "a sort key exceeds its bound")
	}
	return SortKey{value: value}, nil
}
