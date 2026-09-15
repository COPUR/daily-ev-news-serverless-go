package sharedkernel

import (
	"crypto/rand"
	"fmt"
	"regexp"
	"strings"
	"sync"
)

// OpaqueIdBodyLength is the number of characters after the prefix in an
// aggregate identifier.
const OpaqueIdBodyLength = 22

// opaqueIdAlphabet is Crockford base32 in lower case, with the ambiguous
// glyphs i, l, o and u removed. It is deliberately the aggregate-id alphabet:
// TenantId has its own uppercase ULID grammar in tenantid.go, because
// NAMING_AND_GUARDRAILS.md makes that one normative for the customer boundary.
const opaqueIdAlphabet = "0123456789abcdefghjkmnpqrstvwxyz"

var opaqueIdRe = regexp.MustCompile(`^[a-z]{2,12}_[0-9a-hjkmnp-tv-z]{22}$`)

// ValidateOpaqueId checks an aggregate identifier against the grammar
// `<prefix>_<22 lower-case Crockford characters>`. Identifiers are opaque: no
// customer name, e-mail, storage key or provider identifier is ever encoded.
//
// The error never echoes the rejected input.
func ValidateOpaqueId(prefix, value string) error {
	if !opaqueIdRe.MatchString(value) || !strings.HasPrefix(value, prefix+"_") {
		return newError(CodeOpaqueIdInvalid,
			"identifier does not match %s_<%d lower-case Crockford characters>", prefix, OpaqueIdBodyLength)
	}
	return nil
}

// RandomIdGenerator draws its identifiers from the operating system's entropy
// source. It is the production generator: a restart never repeats an
// identifier.
type RandomIdGenerator struct{}

// NewId returns 22 Crockford characters of randomness.
func (RandomIdGenerator) NewId() string {
	var raw [OpaqueIdBodyLength]byte
	if _, err := rand.Read(raw[:]); err != nil {
		panic("sharedkernel: entropy unavailable: " + err.Error())
	}
	out := make([]byte, OpaqueIdBodyLength)
	for i, b := range raw {
		out[i] = opaqueIdAlphabet[int(b)%len(opaqueIdAlphabet)]
	}
	return string(out)
}

// SequentialIdGenerator returns 0000000000000000000001, ...000002 and so on,
// so a test can name the identifier it expects without seeding a string.
type SequentialIdGenerator struct {
	mu sync.Mutex
	n  uint64
}

// NewSequentialIdGenerator returns a fresh deterministic generator.
func NewSequentialIdGenerator() *SequentialIdGenerator {
	return &SequentialIdGenerator{}
}

// NewId returns the next identifier body.
func (g *SequentialIdGenerator) NewId() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.n++
	return fmt.Sprintf("%0*d", OpaqueIdBodyLength, g.n)
}
