package sharedkernel_test

import (
	"errors"
	"strings"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// A grant set is authorization data. The zero value must authorize nothing,
// and a caller must not be able to reach in and add one (P-19).
func TestGrantSetIsImmutableAndFailsClosed(t *testing.T) {
	var zero sk.GrantSet
	if zero.Has("editorial:review") || zero.Len() != 0 {
		t.Error("the zero grant set authorizes something")
	}
	if zero.Has("") {
		t.Error("the empty grant name is satisfiable")
	}

	set, err := sk.NewGrantSet("news:read", "editorial:review", "news:read")
	if err != nil {
		t.Fatalf("NewGrantSet: %v", err)
	}
	if set.Len() != 2 {
		t.Errorf("Len = %d, want 2 after de-duplication", set.Len())
	}
	if got := set.Grants(); got[0] != "editorial:review" || got[1] != "news:read" {
		t.Errorf("Grants = %v, want sorted", got)
	}
	if !set.Has("news:read") || set.Has("news:write") {
		t.Error("Has does not answer membership correctly")
	}

	// Handing out the slice must not hand out the set.
	got := set.Grants()
	got[0] = "platform:tenants:admin"
	if set.Has("platform:tenants:admin") {
		t.Error("mutating the returned slice changed the set")
	}

	if _, err := sk.NewGrantSet("news:read", ""); !errors.Is(err, sk.ErrGrantInvalid) {
		t.Errorf("an empty grant name was accepted: %v", err)
	}
}

// The content hash is provenance: it binds an approval to exact bytes. It is
// never a storage key, so only the canonical form parses.
func TestContentHash(t *testing.T) {
	body := []byte("the quick brown fox")
	h := sk.ContentHashOf(body)
	if !strings.HasPrefix(h.String(), "sha256:") || len(h.String()) != len("sha256:")+64 {
		t.Fatalf("ContentHashOf produced %q", h.String())
	}
	if h.IsZero() {
		t.Error("a computed hash reports IsZero")
	}
	if !h.Equal(sk.ContentHashOf(body)) {
		t.Error("the same bytes hashed to different values")
	}
	if h.Equal(sk.ContentHashOf([]byte("different"))) {
		t.Error("different bytes hashed equal")
	}

	parsed, err := sk.ParseContentHash(h.String())
	if err != nil || !parsed.Equal(h) {
		t.Fatalf("round trip: %v", err)
	}

	var zero sk.ContentHash
	if !zero.IsZero() || zero.String() != "" {
		t.Error("the zero hash is usable")
	}
	if zero.Equal(zero) {
		t.Error("two zero hashes compare equal, so an unset hash would satisfy a binding")
	}

	random := sk.RandomIdGenerator{}.NewId()
	if len(random) != sk.OpaqueIdBodyLength {
		t.Errorf("random body length %d, want %d", len(random), sk.OpaqueIdBodyLength)
	}
	if err := sk.ValidateOpaqueId("mca", "mca_"+random); err != nil {
		t.Errorf("a random identifier failed its own grammar: %v", err)
	}
	if random == (sk.RandomIdGenerator{}).NewId() {
		t.Error("the random generator repeated an identifier")
	}

	for _, bad := range []string{
		"", "sha256:", h.String()[7:], strings.ToUpper(h.String()),
		"sha1:" + h.String()[7:], "sha256:" + strings.Repeat("g", 64),
		"sha256:" + strings.Repeat("a", 63), "sha256:" + strings.Repeat("a", 65),
	} {
		if _, err := sk.ParseContentHash(bad); !errors.Is(err, sk.ErrInvalidContentHash) {
			t.Errorf("ParseContentHash(%q) was accepted", bad)
		}
	}
}

// Correlation is diagnostic metadata that must travel every hop; an absent one
// is distinguishable so a missing hop is visible rather than invented.
func TestCorrelationZeroValueIsDistinguishable(t *testing.T) {
	var zero sk.Correlation
	if !zero.IsZero() {
		t.Error("the zero correlation does not report IsZero")
	}
	set := sk.Correlation{CorrelationId: "cor_1", CausationKind: sk.CausationCommand, CausationId: "cmd_1"}
	if set.IsZero() {
		t.Error("a populated correlation reports IsZero")
	}
	if sk.CausationCommand == sk.CausationFact || sk.CausationFact == sk.CausationResult {
		t.Error("the causation kinds are not distinct")
	}
}

// Aggregate identifiers are opaque: no name, address or account number, and a
// fixed grammar so a key built from one cannot be ambiguous.
func TestOpaqueIdGrammar(t *testing.T) {
	gen := sk.NewSequentialIdGenerator()
	first, second := gen.NewId(), gen.NewId()
	if first == second {
		t.Error("the sequential generator repeated an identifier")
	}
	if len(first) != sk.OpaqueIdBodyLength {
		t.Errorf("body length %d, want %d", len(first), sk.OpaqueIdBodyLength)
	}
	if err := sk.ValidateOpaqueId("art", "art_"+first); err != nil {
		t.Errorf("a generated identifier failed its own grammar: %v", err)
	}

	random := sk.RandomIdGenerator{}.NewId()
	if len(random) != sk.OpaqueIdBodyLength {
		t.Errorf("random body length %d, want %d", len(random), sk.OpaqueIdBodyLength)
	}
	if err := sk.ValidateOpaqueId("mca", "mca_"+random); err != nil {
		t.Errorf("a random identifier failed its own grammar: %v", err)
	}
	if random == (sk.RandomIdGenerator{}).NewId() {
		t.Error("the random generator repeated an identifier")
	}

	for _, bad := range []string{
		"", "art", "art_", "art_short", "ART_" + first, "art_" + strings.ToUpper(random),
		"art_" + first + "x", "art_" + first[:len(first)-1] + "i",
		"a_" + first, "/art_" + first, "art_" + first + "/",
	} {
		if err := sk.ValidateOpaqueId("art", bad); err == nil {
			t.Errorf("ValidateOpaqueId accepted %q", bad)
		}
	}
	// The prefix has to match the one being asserted.
	if err := sk.ValidateOpaqueId("art", "mca_"+first); err == nil {
		t.Error("an identifier with a foreign prefix was accepted")
	}
	// The error must not echo the rejected value.
	err := sk.ValidateOpaqueId("art", "art_deadbeefdeadbeefdeadbeef")
	if err == nil || strings.Contains(err.Error(), "deadbeef") {
		t.Errorf("the error echoes the rejected identifier: %v", err)
	}
}
