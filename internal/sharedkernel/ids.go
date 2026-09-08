package sharedkernel

import (
	"crypto/rand"
	"errors"
	"fmt"
	"regexp"
	"sync"
)

// ErrInvalidOpaqueId is returned for an aggregate identifier that does not
// follow its named grammar.
var ErrInvalidOpaqueId = errors.New("sharedkernel: invalid opaque id")

var opaqueIdRe = regexp.MustCompile(`^[a-z]{2,12}_[0-9A-Z]{16,26}$`)

// ValidateOpaqueId checks an opaque aggregate identifier against the grammar
// `<prefix>_<16..26 uppercase alphanumerics>`. Identifiers are opaque: no
// customer name, e-mail, storage key or provider identifier is ever encoded.
func ValidateOpaqueId(prefix, value string) error {
	if !opaqueIdRe.MatchString(value) || value[:len(prefix)+1] != prefix+"_" {
		return fmt.Errorf("%w: %q must match %s_<16..26 uppercase alphanumerics>", ErrInvalidOpaqueId, value, prefix)
	}
	return nil
}

// IdGenerator produces opaque identifiers with a named prefix. Production
// injects RandomIdGenerator; tests inject SequentialIdGenerator so that every
// identifier is deterministic.
type IdGenerator interface {
	NextId(prefix string) string
}

// RandomIdGenerator draws 128 random bits per identifier.
type RandomIdGenerator struct{}

// NextId returns prefix + "_" + 26 Crockford Base32 characters.
func (RandomIdGenerator) NextId(prefix string) string {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		panic("sharedkernel: entropy unavailable: " + err.Error())
	}
	var hi, lo uint64
	for i := 0; i < 8; i++ {
		hi = hi<<8 | uint64(random[i])
		lo = lo<<8 | uint64(random[i+8])
	}
	hi &= 0x7FFFFFFFFFFFFFFF
	id := TenantId{hi: hi, lo: lo, set: true}
	return prefix + "_" + id.String()[len(tenantIdPrefix):]
}

// SequentialIdGenerator returns prefix_0000000000000001, ... per prefix.
type SequentialIdGenerator struct {
	mu       sync.Mutex
	counters map[string]uint64
}

// NewSequentialIdGenerator returns a fresh deterministic generator.
func NewSequentialIdGenerator() *SequentialIdGenerator {
	return &SequentialIdGenerator{counters: map[string]uint64{}}
}

// NextId returns the next identifier for the prefix.
func (g *SequentialIdGenerator) NextId(prefix string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.counters[prefix]++
	return fmt.Sprintf("%s_%016d", prefix, g.counters[prefix])
}
