package sharedkernel

import (
	"encoding/binary"
	"io"
)

// TenantIdLength is the exact ASCII length of a canonical tenant identifier:
// the prefix "tnt_" plus a 26-character Crockford Base32 ULID.
const TenantIdLength = 30

const (
	tenantIdPrefix    = "tnt_"
	ulidLength        = 26
	crockfordAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	maxUnixMilli      = 1<<48 - 1
)

var crockfordValue = func() [256]byte {
	var table [256]byte
	for i := range table {
		table[i] = 0xFF
	}
	for i := 0; i < len(crockfordAlphabet); i++ {
		table[crockfordAlphabet[i]] = byte(i)
	}
	return table
}()

// TenantId is an opaque, immutable, server-generated tenant identifier.
//
// It is never a customer name, e-mail domain, identity-provider username, AWS
// account ID or storage key. The only way to obtain a non-zero TenantId is
// ParseTenantId on a canonical string or GenerateTenantId on the server; a
// raw string never crosses a port boundary. The zero value IsZero and never
// identifies a tenant.
type TenantId struct {
	hi, lo uint64
	set    bool
}

// ParseTenantId validates and parses a canonical tenant identifier.
//
// Exactly 128 bits are consumed and the value must re-encode to the identical
// string; lowercase or non-canonical encodings, Unicode, whitespace, a wrong
// length, an overflowing leading character, and the forbidden sentinels
// ("global", "public", "platform", empty) are all rejected.
func ParseTenantId(value string) (TenantId, error) {
	if len(value) != TenantIdLength {
		return TenantId{}, newError(CodeTenantIdInvalid, "length %d, want %d", len(value), TenantIdLength)
	}
	if value[:len(tenantIdPrefix)] != tenantIdPrefix {
		return TenantId{}, newError(CodeTenantIdInvalid, "tenant id lacks the %q prefix", tenantIdPrefix)
	}
	body := value[len(tenantIdPrefix):]
	if body[0] < '0' || body[0] > '7' {
		return TenantId{}, newError(CodeTenantIdInvalid, "leading character overflows 128 bits")
	}
	var hi, lo uint64
	for i := 0; i < ulidLength; i++ {
		digit := crockfordValue[body[i]]
		if digit == 0xFF {
			return TenantId{}, newError(CodeTenantIdInvalid, "non-canonical character at position %d", i)
		}
		hi = hi<<5 | lo>>59
		lo = lo<<5 | uint64(digit)
	}
	id := TenantId{hi: hi, lo: lo, set: true}
	if id.String() != value {
		return TenantId{}, newError(CodeTenantIdInvalid, "value does not re-encode canonically")
	}
	return id, nil
}

// MustParseTenantId is ParseTenantId for fixtures and tests; it panics on an
// invalid value and must not be used on any input that reaches production.
func MustParseTenantId(value string) TenantId {
	id, err := ParseTenantId(value)
	if err != nil {
		panic(err)
	}
	return id
}

// GenerateTenantId creates a new tenant identifier on the server from the
// injected clock (48-bit millisecond timestamp) and entropy source (80 random
// bits). Both are injected so that tests are deterministic.
func GenerateTenantId(clock Clock, entropy io.Reader) (TenantId, error) {
	if clock == nil || entropy == nil {
		return TenantId{}, newError(CodeTenantIdInvalid, "clock and entropy are required")
	}
	millis := clock.Now().UTC().UnixMilli()
	if millis < 0 || millis > maxUnixMilli {
		return TenantId{}, newError(CodeTenantIdInvalid, "timestamp outside the 48-bit range")
	}
	var random [10]byte
	if _, err := io.ReadFull(entropy, random[:]); err != nil {
		return TenantId{}, newError(CodeTenantIdInvalid, "entropy is unavailable")
	}
	hi := uint64(millis)<<16 | uint64(random[0])<<8 | uint64(random[1])
	lo := binary.BigEndian.Uint64(random[2:10])
	return TenantId{hi: hi, lo: lo, set: true}, nil
}

// String returns the canonical 30-character encoding, or "" for the zero value.
func (t TenantId) String() string {
	if !t.set {
		return ""
	}
	var out [TenantIdLength]byte
	copy(out[:], tenantIdPrefix)
	hi, lo := t.hi, t.lo
	for i := TenantIdLength - 1; i >= len(tenantIdPrefix); i-- {
		out[i] = crockfordAlphabet[lo&31]
		lo = lo>>5 | hi<<59
		hi >>= 5
	}
	return string(out[:])
}

// IsZero reports whether the identifier is the zero value.
func (t TenantId) IsZero() bool { return !t.set }

// Equal reports whether two identifiers name the same tenant. Two zero values
// are never equal because a zero value identifies no tenant.
func (t TenantId) Equal(other TenantId) bool {
	return t.set && other.set && t.hi == other.hi && t.lo == other.lo
}

// UnixMilli returns the millisecond timestamp embedded at generation time. It
// is diagnostic metadata, never ordering or business authority.
func (t TenantId) UnixMilli() int64 {
	return int64(t.hi >> 16)
}
