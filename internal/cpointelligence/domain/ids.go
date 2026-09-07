package domain

import (
	"strings"
	"unicode/utf8"
)

// Identifier grammar. Source-qualified identifiers are "<source>:<key>" so
// that a station or operator observed through two sources can never collide
// and the source is visible in every key, log and event.
const (
	maxSourceIdLength = 32
	maxKeyLength      = 64
	idSeparator       = ":"
)

// SourceEpdk is the source identifier of the EPDK charging-station API.
const SourceEpdk SourceId = "epdk"

// SourceId names an authorized external source: lowercase ASCII letters,
// digits and hyphens, starting with a letter.
type SourceId string

// ParseSourceId validates a source identifier.
func ParseSourceId(value string) (SourceId, error) {
	if value == "" || len(value) > maxSourceIdLength || value[0] < 'a' || value[0] > 'z' {
		return "", invalid(CodeInvalidId, "sourceId", "must be 1-32 lowercase ASCII characters starting with a letter")
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return "", invalid(CodeInvalidId, "sourceId", "contains a character outside [a-z0-9-]")
		}
	}
	return SourceId(value), nil
}

// IsValid reports whether the source identifier parses.
func (s SourceId) IsValid() bool {
	_, err := ParseSourceId(string(s))
	return err == nil
}

func validKey(key string) bool {
	if key == "" || len(key) > maxKeyLength {
		return false
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '.' && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func parseQualified(value, field string) (SourceId, string, error) {
	i := strings.Index(value, idSeparator)
	if i < 0 {
		return "", "", invalid(CodeInvalidId, field, "must be <source>:<key>")
	}
	source, err := ParseSourceId(value[:i])
	if err != nil {
		return "", "", invalid(CodeInvalidId, field, "source part is invalid")
	}
	key := value[i+1:]
	if !validKey(key) {
		return "", "", invalid(CodeInvalidId, field, "key part must be 1-64 characters of [A-Za-z0-9._-]")
	}
	return source, key, nil
}

// StationId is the source-qualified identity of a charging station.
type StationId string

// NewStationId builds a station identity from a source and its key.
func NewStationId(source SourceId, key string) (StationId, error) {
	return ParseStationId(string(source) + idSeparator + key)
}

// ParseStationId validates a station identity.
func ParseStationId(value string) (StationId, error) {
	if _, _, err := parseQualified(value, "stationId"); err != nil {
		return "", err
	}
	return StationId(value), nil
}

// IsValid reports whether the identity parses.
func (s StationId) IsValid() bool {
	_, err := ParseStationId(string(s))
	return err == nil
}

// Source returns the source part.
func (s StationId) Source() SourceId {
	source, _, _ := parseQualified(string(s), "stationId")
	return source
}

// Key returns the source-local key.
func (s StationId) Key() string {
	_, key, _ := parseQualified(string(s), "stationId")
	return key
}

// CpoOperatorId is the source-qualified identity of a charge point operator.
// It is distinct from TenantId, PublisherConnectionId and the legacy CPO
// execution shard (naming guardrails).
type CpoOperatorId string

// NewCpoOperatorId builds an operator identity from a source and its key.
func NewCpoOperatorId(source SourceId, key string) (CpoOperatorId, error) {
	return ParseCpoOperatorId(string(source) + idSeparator + key)
}

// ParseCpoOperatorId validates an operator identity.
func ParseCpoOperatorId(value string) (CpoOperatorId, error) {
	if _, _, err := parseQualified(value, "operatorId"); err != nil {
		return "", err
	}
	return CpoOperatorId(value), nil
}

// IsValid reports whether the identity parses.
func (o CpoOperatorId) IsValid() bool {
	_, err := ParseCpoOperatorId(string(o))
	return err == nil
}

// IsZero reports whether no operator is named.
func (o CpoOperatorId) IsZero() bool { return o == "" }

// SocketId identifies one socket within a station snapshot.
type SocketId string

// ParseSocketId validates a socket identifier: 1-64 characters of
// [A-Za-z0-9._-].
func ParseSocketId(value string) (SocketId, error) {
	if !validKey(value) {
		return "", invalid(CodeInvalidId, "socketId", "must be 1-64 characters of [A-Za-z0-9._-]")
	}
	return SocketId(value), nil
}

// WatchId identifies a tenant's CpoWatch. Its grammar is the same as a key.
type WatchId string

// ParseWatchId validates a watch identifier.
func ParseWatchId(value string) (WatchId, error) {
	if !validKey(value) {
		return "", invalid(CodeInvalidId, "watchId", "must be 1-64 characters of [A-Za-z0-9._-]")
	}
	return WatchId(value), nil
}

// SnapshotRevision is the 1-based, strictly increasing revision of one
// platform snapshot. A correction creates revision n+1; revisions are never
// rewritten.
type SnapshotRevision uint64

// FirstRevision is the revision of the first accepted observation.
const FirstRevision SnapshotRevision = 1

// IsValid reports whether the revision is at least FirstRevision.
func (r SnapshotRevision) IsValid() bool { return r >= FirstRevision }

// Next returns the following revision.
func (r SnapshotRevision) Next() SnapshotRevision { return r + 1 }

// validText reports whether a source string is valid UTF-8, within the
// length bound and free of control characters. Source text is preserved
// as observed; it is never trimmed or case-folded here.
func validText(value string, maxLength int) bool {
	if len(value) > maxLength || !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}
