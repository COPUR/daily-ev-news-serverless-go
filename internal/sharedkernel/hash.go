package sharedkernel

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
)

// ErrInvalidContentHash is returned for a malformed content hash.
var ErrInvalidContentHash = errors.New("sharedkernel: invalid content hash")

var contentHashRe = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// ContentHash is the immutable SHA-256 identity of a body of bytes, written
// as "sha256:<64 lowercase hex>". It is provenance, never a storage key.
type ContentHash struct {
	value string
}

// ParseContentHash validates the canonical form.
func ParseContentHash(value string) (ContentHash, error) {
	if !contentHashRe.MatchString(value) {
		return ContentHash{}, fmt.Errorf("%w: %q", ErrInvalidContentHash, value)
	}
	return ContentHash{value: value}, nil
}

// ContentHashOf hashes the bytes.
func ContentHashOf(body []byte) ContentHash {
	sum := sha256.Sum256(body)
	return ContentHash{value: "sha256:" + hex.EncodeToString(sum[:])}
}

// String returns the canonical form, or "" for the zero value.
func (h ContentHash) String() string { return h.value }

// IsZero reports whether the hash is unset.
func (h ContentHash) IsZero() bool { return h.value == "" }

// Equal reports whether two hashes are identical and non-zero.
func (h ContentHash) Equal(other ContentHash) bool {
	return h.value != "" && h.value == other.value
}
