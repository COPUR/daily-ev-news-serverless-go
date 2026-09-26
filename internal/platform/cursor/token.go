package cursor

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"hash"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Token bounds.
const (
	// Version is the token format this package writes and the only one it
	// opens.
	Version byte = 1
	// MaxInnerBytes bounds the inner cursor. An adapter's sort key is well
	// under it; a longer one is a defect, not a page.
	MaxInnerBytes = 512
	// MaxListingBytes bounds a Binding's listing name.
	MaxListingBytes = 128
	// MaxFilterValues bounds how many filter values a Binding carries.
	MaxFilterValues = 16
	// MaxFilterValueBytes bounds one filter value.
	MaxFilterValueBytes = 256

	macBytes = sha256.Size
	// minRawBytes is a version, a key id length, a one-byte key id, a
	// one-byte inner cursor and the MAC.
	minRawBytes = 1 + 1 + 1 + 1 + macBytes
	maxRawBytes = 1 + 1 + MaxKeyIdBytes + MaxInnerBytes + macBytes
)

// MaxTokenLength is the longest token Open reads. Anything longer is refused
// before it is decoded.
var MaxTokenLength = base64.RawURLEncoding.EncodedLen(maxRawBytes)

// macLabel separates this package's MACs from any other use of the same key.
const macLabel = "daily-ev-news/page-cursor"

// Binding names the query a cursor pages. Listing is a stable name for the
// route or named query ("content.articles.list"); Filter is every
// caller-chosen parameter that selects which rows the listing returns, in a
// fixed order. The page size is not a filter: a caller may change it between
// pages.
type Binding struct {
	Listing string
	Filter  []string
}

func (b Binding) validate() error {
	if b.Listing == "" || len(b.Listing) > MaxListingBytes {
		return newError(CodeBindingInvalid, "a cursor binding names its listing in 1 to 128 bytes")
	}
	if len(b.Filter) > MaxFilterValues {
		return newError(CodeBindingInvalid, "a cursor binding carries at most sixteen filter values")
	}
	for _, value := range b.Filter {
		if len(value) > MaxFilterValueBytes {
			return newError(CodeBindingInvalid, "a cursor filter value is longer than 256 bytes")
		}
	}
	return nil
}

// Sealer seals and opens cursors through a KeyRing. It holds no request-,
// tenant- or caller-specific state, so one Sealer serves every tenant.
type Sealer struct {
	ring KeyRing
}

// NewSealer builds a Sealer. It refuses a nil ring and a ring with no signing
// key, so a misconfigured composition root fails at startup rather than on
// the first listing.
func NewSealer(ring KeyRing) (*Sealer, error) {
	if ring == nil {
		return nil, newError(CodeKeyRingInvalid, "a sealer needs a key ring")
	}
	if _, err := ring.Signing(); err != nil {
		return nil, newError(CodeKeyRingInvalid, "the key ring has no usable signing key")
	}
	return &Sealer{ring: ring}, nil
}

// Seal returns the opaque token for an inner cursor, bound to scope and to
// binding, signed with the ring's signing key.
func (s *Sealer) Seal(scope sk.DataScope, binding Binding, inner []byte) (string, error) {
	if s == nil || s.ring == nil {
		return "", newError(CodeKeyRingInvalid, "the sealer was never built")
	}
	if err := scope.Validate(); err != nil {
		return "", newError(CodeScopeInvalid, "a cursor is sealed under an admitted scope")
	}
	if err := binding.validate(); err != nil {
		return "", err
	}
	if len(inner) == 0 || len(inner) > MaxInnerBytes {
		return "", newError(CodeInnerInvalid, "an inner cursor is 1 to 512 bytes")
	}
	key, err := s.ring.Signing()
	if err != nil || key.IsZero() {
		return "", newError(CodeKeyRingInvalid, "the key ring has no usable signing key")
	}
	raw := make([]byte, 0, 2+len(key.id)+len(inner)+macBytes)
	raw = append(raw, Version, byte(len(key.id)))
	raw = append(raw, key.id...)
	raw = append(raw, inner...)
	raw = append(raw, mac(key, Version, scope, binding, inner)...)
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// Open verifies a token against scope and binding and returns the inner
// cursor it carries. It refuses, with a typed error that repeats none of the
// token:
//
//   - an empty, over-long, non-canonical or undecodable token (malformed);
//   - an unknown version, or a key id outside the grammar (malformed);
//   - a key id the ring no longer verifies with (unknown key);
//   - a MAC that does not verify, which is what a forged token, a truncated
//     one, a token issued to another scope and a token issued for another
//     listing or filter all produce (signature invalid).
//
// The comparison is constant-time.
func (s *Sealer) Open(scope sk.DataScope, binding Binding, token string) ([]byte, error) {
	if s == nil || s.ring == nil {
		return nil, newError(CodeKeyRingInvalid, "the sealer was never built")
	}
	if err := scope.Validate(); err != nil {
		return nil, newError(CodeScopeInvalid, "a cursor is opened under an admitted scope")
	}
	if err := binding.validate(); err != nil {
		return nil, err
	}
	if token == "" || len(token) > MaxTokenLength {
		return nil, newError(CodeMalformed, "the cursor is empty or longer than the bound")
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	// The decoder skips CR and LF even in strict mode, so a token is also
	// required to be its own canonical encoding: no two strings open to one
	// cursor, and a mutated token never opens.
	if err != nil || base64.RawURLEncoding.EncodeToString(raw) != token {
		return nil, newError(CodeMalformed, "the cursor is not canonical base64url")
	}
	if len(raw) < minRawBytes || len(raw) > maxRawBytes {
		return nil, newError(CodeMalformed, "the cursor is shorter or longer than any this format writes")
	}
	if raw[0] != Version {
		return nil, newError(CodeMalformed, "the cursor names a format version this build does not open")
	}
	idLen := int(raw[1])
	if idLen < 1 || idLen > MaxKeyIdBytes || 2+idLen+1+macBytes > len(raw) {
		return nil, newError(CodeMalformed, "the cursor's key id length is out of bounds")
	}
	id := string(raw[2 : 2+idLen])
	if !validKeyId(id) {
		return nil, newError(CodeMalformed, "the cursor's key id is outside the grammar")
	}
	inner := raw[2+idLen : len(raw)-macBytes]
	if len(inner) > MaxInnerBytes {
		return nil, newError(CodeMalformed, "the cursor's inner cursor is longer than the bound")
	}
	key, ok := s.ring.Verifying(id)
	if !ok || key.IsZero() {
		return nil, newError(CodeUnknownKey, "the cursor was signed by a key this ring no longer verifies with")
	}
	if !hmac.Equal(raw[len(raw)-macBytes:], mac(key, raw[0], scope, binding, inner)) {
		return nil, newError(CodeSignatureInvalid, "the cursor does not verify for this scope and listing")
	}
	out := make([]byte, len(inner))
	copy(out, inner)
	return out, nil
}

// mac is HMAC-SHA256 over every input, each length-prefixed so that no two
// different inputs share an encoding.
func mac(key Key, version byte, scope sk.DataScope, binding Binding, inner []byte) []byte {
	h := hmac.New(sha256.New, key.material)
	field(h, []byte(macLabel))
	field(h, []byte{version})
	field(h, []byte(key.id))
	field(h, []byte(scope.Kind().String()))
	tenant := ""
	if id, ok := scope.TenantId(); ok {
		tenant = id.String()
	}
	field(h, []byte(tenant))
	field(h, []byte(binding.Listing))
	var count [4]byte
	binary.BigEndian.PutUint32(count[:], uint32(len(binding.Filter)))
	_, _ = h.Write(count[:])
	for _, value := range binding.Filter {
		field(h, []byte(value))
	}
	field(h, inner)
	return h.Sum(nil)
}

func field(h hash.Hash, value []byte) {
	var length [4]byte
	binary.BigEndian.PutUint32(length[:], uint32(len(value)))
	_, _ = h.Write(length[:])
	_, _ = h.Write(value)
}
