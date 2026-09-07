package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"time"
)

// maxSourceRevisionLength bounds the opaque upstream revision marker.
const maxSourceRevisionLength = 128

// ContentHash is the lowercase hexadecimal SHA-256 of the exact bytes an
// observation was decoded from. Two observations with one hash are one
// fact; a differing hash is the only thing that creates a new revision.
type ContentHash string

// HashBytes computes the content hash of raw source bytes.
func HashBytes(raw []byte) ContentHash {
	sum := sha256.Sum256(raw)
	return ContentHash(hex.EncodeToString(sum[:]))
}

// ParseContentHash validates a 64-character lowercase hexadecimal hash.
func ParseContentHash(value string) (ContentHash, error) {
	if len(value) != sha256.Size*2 {
		return "", invalid(CodeInvalidProvenance, "hash", "must be 64 hexadecimal characters")
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return "", invalid(CodeInvalidProvenance, "hash", "must be lowercase hexadecimal")
		}
	}
	return ContentHash(value), nil
}

// IsValid reports whether the hash parses.
func (h ContentHash) IsValid() bool {
	_, err := ParseContentHash(string(h))
	return err == nil
}

// Provenance records where and when a platform fact was observed. It is
// immutable and part of every snapshot; the read model displays it as
// freshness (solution architecture section 7 "Authority and consistency").
type Provenance struct {
	source         SourceId
	sourceRevision string
	observedAt     time.Time
	hash           ContentHash
}

// NewProvenance validates a provenance. ObservedAt is stored in UTC.
func NewProvenance(source SourceId, sourceRevision string, observedAt time.Time, hash ContentHash) (Provenance, error) {
	if !source.IsValid() {
		return Provenance{}, invalid(CodeInvalidProvenance, "source", "invalid source id")
	}
	if sourceRevision == "" || !validText(sourceRevision, maxSourceRevisionLength) {
		return Provenance{}, invalid(CodeInvalidProvenance, "sourceRevision", "required, at most 128 printable characters")
	}
	if observedAt.IsZero() {
		return Provenance{}, invalid(CodeInvalidProvenance, "observedAt", "required")
	}
	if !hash.IsValid() {
		return Provenance{}, invalid(CodeInvalidProvenance, "hash", "invalid content hash")
	}
	return Provenance{source: source, sourceRevision: sourceRevision, observedAt: observedAt.UTC(), hash: hash}, nil
}

// Source returns the observing source.
func (p Provenance) Source() SourceId { return p.source }

// SourceRevision returns the opaque upstream revision marker (an ETag, an
// "as of" parameter or the observation timestamp when the source has none).
func (p Provenance) SourceRevision() string { return p.sourceRevision }

// ObservedAt returns the UTC observation time.
func (p Provenance) ObservedAt() time.Time { return p.observedAt }

// Hash returns the content hash of the observed bytes.
func (p Provenance) Hash() ContentHash { return p.hash }

// IsZero reports whether the provenance was not constructed.
func (p Provenance) IsZero() bool { return p.source == "" }
