package cursor

import (
	"encoding/hex"
	"log/slog"
	"strings"
)

// Key bounds.
const (
	// MinKeyBytes is the shortest key material accepted: 256 bits, the
	// HMAC-SHA256 block of security the MAC is sized for.
	MinKeyBytes = 32
	// MaxKeyBytes bounds key material, so a configuration mistake (a file
	// pasted into a variable) is refused rather than hashed.
	MaxKeyBytes = 128
	// MaxKeyIdBytes bounds a key id; the id travels in every token.
	MaxKeyIdBytes = 32
	// MaxPreviousKeys bounds how many retired-but-still-verifying keys a ring
	// holds. Rotation needs one; more is a key nobody retired.
	MaxPreviousKeys = 4
)

// Key is one signing key: an id that travels in every token it signs, and
// material that never leaves this package.
//
// The material is unexported and Key renders as its id alone through fmt and
// log/slog, so logging a Key or a ring cannot publish a secret.
type Key struct {
	id       string
	material []byte
}

// NewKey builds a key. The id is 1..MaxKeyIdBytes bytes of [a-z0-9-]; the
// material is MinKeyBytes..MaxKeyBytes bytes and is copied, so a caller that
// reuses its buffer does not change the key.
func NewKey(id string, material []byte) (Key, error) {
	if !validKeyId(id) {
		return Key{}, newError(CodeKeyInvalid, "a key id is 1 to 32 bytes of lower-case letters, digits and hyphens")
	}
	if len(material) < MinKeyBytes {
		return Key{}, newError(CodeKeyInvalid, "key material is shorter than 32 bytes")
	}
	if len(material) > MaxKeyBytes {
		return Key{}, newError(CodeKeyInvalid, "key material is longer than 128 bytes")
	}
	held := make([]byte, len(material))
	copy(held, material)
	return Key{id: id, material: held}, nil
}

// Id returns the key id a token names.
func (k Key) Id() string { return k.id }

// IsZero reports whether the key was never built.
func (k Key) IsZero() bool { return k.id == "" || len(k.material) == 0 }

// String renders the id alone. It exists so that %v, %s and %+v never print
// the material.
func (k Key) String() string { return "cursor key " + k.id }

// GoString renders the id alone, for %#v.
func (k Key) GoString() string { return "cursor.Key{id:" + k.id + "}" }

// LogValue renders the id alone, for log/slog.
func (k Key) LogValue() slog.Value { return slog.StringValue(k.String()) }

func validKeyId(id string) bool {
	if id == "" || len(id) > MaxKeyIdBytes {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

// KeyRing is the port a Sealer signs and verifies through. It is declared
// here, beside its only consumer, and implemented by whatever holds the keys:
// StaticKeyRing for tests and development, a Secrets Manager adapter in a
// deployed runtime (not yet written).
type KeyRing interface {
	// Signing returns the key every new cursor is signed with.
	Signing() (Key, error)
	// Verifying returns the key with this id if the ring still accepts
	// cursors signed under it: the signing key, or a previous key not yet
	// retired. A retired or unknown id answers false.
	Verifying(id string) (Key, bool)
}

// StaticKeyRing is a KeyRing fixed at construction: one signing key and up to
// MaxPreviousKeys previous keys that still verify.
type StaticKeyRing struct {
	signing  Key
	previous []Key
}

var _ KeyRing = (*StaticKeyRing)(nil)

// NewStaticKeyRing builds a ring. It refuses a zero signing key, a zero
// previous key, a repeated key id, and more than MaxPreviousKeys previous
// keys.
func NewStaticKeyRing(signing Key, previous ...Key) (*StaticKeyRing, error) {
	if signing.IsZero() {
		return nil, newError(CodeKeyRingInvalid, "a key ring needs a signing key")
	}
	if len(previous) > MaxPreviousKeys {
		return nil, newError(CodeKeyRingInvalid, "a key ring holds at most four previous keys")
	}
	seen := map[string]bool{signing.id: true}
	held := make([]Key, 0, len(previous))
	for _, key := range previous {
		if key.IsZero() {
			return nil, newError(CodeKeyRingInvalid, "a previous key was never built")
		}
		if seen[key.id] {
			return nil, newError(CodeKeyRingInvalid, "two keys in one ring share an id")
		}
		seen[key.id] = true
		held = append(held, key)
	}
	return &StaticKeyRing{signing: signing, previous: held}, nil
}

// Signing returns the signing key.
func (r *StaticKeyRing) Signing() (Key, error) {
	if r == nil || r.signing.IsZero() {
		return Key{}, newError(CodeKeyRingInvalid, "the key ring was never built")
	}
	return r.signing, nil
}

// Verifying returns the signing key or a previous key by id.
func (r *StaticKeyRing) Verifying(id string) (Key, bool) {
	if r == nil {
		return Key{}, false
	}
	if id == r.signing.id {
		return r.signing, true
	}
	for _, key := range r.previous {
		if key.id == id {
			return key, true
		}
	}
	return Key{}, false
}

// KeyIds returns the signing key id followed by the previous key ids, for a
// startup log line. It returns ids only.
func (r *StaticKeyRing) KeyIds() []string {
	if r == nil {
		return nil
	}
	out := []string{r.signing.id}
	for _, key := range r.previous {
		out = append(out, key.id)
	}
	return out
}

// ParseKeySpec reads one key from configuration as "<keyId>:<hex material>".
// Surrounding white space is trimmed; anything else that is not exactly that
// shape is refused. The error never repeats the value.
func ParseKeySpec(spec string) (Key, error) {
	id, encoded, ok := strings.Cut(strings.TrimSpace(spec), ":")
	if !ok {
		return Key{}, newError(CodeKeyInvalid, "a key is written <keyId>:<hex material>")
	}
	material, err := hex.DecodeString(encoded)
	if err != nil {
		return Key{}, newError(CodeKeyInvalid, "key material is not hex")
	}
	return NewKey(id, material)
}

// deployedRuntimeMarkers are set by the Lambda runtime. The development key
// source refuses to run where any of them is set.
var deployedRuntimeMarkers = []string{"AWS_LAMBDA_FUNCTION_NAME", "AWS_EXECUTION_ENV", "AWS_LAMBDA_RUNTIME_API"}

// LoadDevelopmentKeyRing builds a ring from two environment variables: the
// variable named current holds the signing key, and the optional variable
// named previous holds a comma-separated list of keys that still verify, each
// written <keyId>:<hex material>.
//
// It is the development key source, and it fails closed:
//
//   - in a deployed runtime (any Lambda runtime marker set) it refuses to run,
//     whatever the variables hold, because a deployed function must read its
//     keys from a secret store and never from its environment;
//   - an unset or blank signing key is refused, never replaced by a generated
//     or default one;
//   - a key that does not parse, is shorter than MinKeyBytes, or repeats an id
//     is refused.
//
// Errors name the variable, never its value.
func LoadDevelopmentKeyRing(getenv func(string) string, current, previous string) (*StaticKeyRing, error) {
	if getenv == nil || current == "" {
		return nil, newError(CodeKeyRingInvalid, "the development key source needs an environment and a variable name")
	}
	for _, marker := range deployedRuntimeMarkers {
		if getenv(marker) != "" {
			return nil, newError(CodeDeployedRuntime, "the development cursor key source refuses to run in a deployed runtime; a deployed runtime reads its cursor keys from a secret store")
		}
	}
	raw := getenv(current)
	if strings.TrimSpace(raw) == "" {
		return nil, newError(CodeKeyMissing, current+" is required: there is no default cursor key")
	}
	signing, err := ParseKeySpec(raw)
	if err != nil {
		return nil, newError(CodeKeyInvalid, current+" must be <keyId>:<hex material> with at least 32 bytes of material")
	}
	var retired []Key
	if previous != "" {
		if list := strings.TrimSpace(getenv(previous)); list != "" {
			for _, spec := range strings.Split(list, ",") {
				key, err := ParseKeySpec(spec)
				if err != nil {
					return nil, newError(CodeKeyInvalid, previous+" must be a comma-separated list of <keyId>:<hex material> with at least 32 bytes of material each")
				}
				retired = append(retired, key)
			}
		}
	}
	ring, err := NewStaticKeyRing(signing, retired...)
	if err != nil {
		return nil, err
	}
	return ring, nil
}
