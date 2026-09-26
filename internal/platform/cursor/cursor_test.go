package cursor_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/cursor"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// Fixed keys. The material is derived from a label at run time, so no key
// material is written in this file: a key in a source file is a key in every
// clone, and a test key is indistinguishable from a live one.
func material(label string) []byte {
	sum := sha256.Sum256([]byte("cursor fixture " + label))
	return sum[:]
}

func fixedKey(t testing.TB, id, label string) cursor.Key {
	t.Helper()
	key, err := cursor.NewKey(id, material(label))
	if err != nil {
		t.Fatalf("NewKey: %v", err)
	}
	return key
}

func ring(t testing.TB, signing cursor.Key, previous ...cursor.Key) *cursor.StaticKeyRing {
	t.Helper()
	r, err := cursor.NewStaticKeyRing(signing, previous...)
	if err != nil {
		t.Fatalf("NewStaticKeyRing: %v", err)
	}
	return r
}

func sealer(t testing.TB, r cursor.KeyRing) *cursor.Sealer {
	t.Helper()
	s, err := cursor.NewSealer(r)
	if err != nil {
		t.Fatalf("NewSealer: %v", err)
	}
	return s
}

var (
	drafts    = cursor.Binding{Listing: "content.articles.list", Filter: []string{"DRAFT"}}
	published = cursor.Binding{Listing: "content.articles.list", Filter: []string{"PUBLISHED"}}
	runs      = cursor.Binding{Listing: "workflowops.runs.list"}
	inner     = []byte("CHANGED#2026-09-12T08:00:00.000000000Z#ARTICLE#art_2m9q4x7k3b8vn5htgpr61z")
)

func mustSeal(t testing.TB, s *cursor.Sealer, scope sk.DataScope, b cursor.Binding, in []byte) string {
	t.Helper()
	sealed, err := s.Seal(scope, b, in)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	return sealed
}

func TestSealThenOpenReturnsTheInnerCursor(t *testing.T) {
	p := tenanttest.Paired(t)
	s := sealer(t, ring(t, fixedKey(t, "k1", "one")))
	for _, scope := range []sk.DataScope{p.A.Scope, p.B.Scope, p.Platform.Scope} {
		sealed := mustSeal(t, s, scope, drafts, inner)
		got, err := s.Open(scope, drafts, sealed)
		if err != nil {
			t.Fatalf("%s: Open: %v", scope.Kind(), err)
		}
		if !bytes.Equal(got, inner) {
			t.Fatalf("%s: opened %q, want %q", scope.Kind(), got, inner)
		}
	}
}

// The token is opaque: it carries no separator a caller could read as a key
// segment, and it does not contain the inner cursor in the clear.
func TestATokenIsOpaqueBase64URL(t *testing.T) {
	p := tenanttest.Paired(t)
	s := sealer(t, ring(t, fixedKey(t, "k1", "one")))
	sealed := mustSeal(t, s, p.A.Scope, drafts, inner)
	for _, c := range sealed {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			t.Fatalf("the token carries %q, outside unpadded base64url", c)
		}
	}
	if strings.Contains(sealed, "ARTICLE") || strings.Contains(sealed, "#") {
		t.Fatal("the token shows the inner key in the clear")
	}
	if len(sealed) > cursor.MaxTokenLength {
		t.Fatalf("token length %d exceeds the bound %d", len(sealed), cursor.MaxTokenLength)
	}
}

func TestTheLongestInnerCursorFitsTheTokenBound(t *testing.T) {
	p := tenanttest.Paired(t)
	id := strings.Repeat("k", cursor.MaxKeyIdBytes)
	s := sealer(t, ring(t, fixedKey(t, id, "long")))
	longest := bytes.Repeat([]byte("x"), cursor.MaxInnerBytes)
	sealed := mustSeal(t, s, p.A.Scope, drafts, longest)
	if len(sealed) != cursor.MaxTokenLength {
		t.Fatalf("the longest token is %d characters, the bound is %d", len(sealed), cursor.MaxTokenLength)
	}
	if _, err := s.Open(p.A.Scope, drafts, sealed); err != nil {
		t.Fatalf("the longest token did not open: %v", err)
	}
	if _, err := s.Seal(p.A.Scope, drafts, append(longest, 'x')); !errors.Is(err, cursor.ErrInnerInvalid) {
		t.Fatalf("an inner cursor over the bound was sealed: %v", err)
	}
}

// Every single-byte change to the decoded token, re-encoded canonically, is
// refused: the version, the key id, the inner cursor and the MAC are all
// covered.
func TestOpenRefusesAForgedCursor(t *testing.T) {
	p := tenanttest.Paired(t)
	s := sealer(t, ring(t, fixedKey(t, "k1", "one")))
	sealed := mustSeal(t, s, p.A.Scope, drafts, inner)
	raw, err := base64.RawURLEncoding.DecodeString(sealed)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	for i := range raw {
		forged := append([]byte(nil), raw...)
		forged[i] ^= 0x01
		if _, err := s.Open(p.A.Scope, drafts, base64.RawURLEncoding.EncodeToString(forged)); err == nil {
			t.Fatalf("a token with byte %d changed was accepted", i)
		}
	}

	// A caller who knows the format but not the key: the same key id, an
	// inner cursor of its choosing, and a MAC from a key it made up.
	attacker := sealer(t, ring(t, fixedKey(t, "k1", "attacker")))
	chosen := mustSeal(t, attacker, p.A.Scope, drafts, []byte("CHANGED#0000-01-01T00:00:00.000000000Z#ARTICLE#art_0000000000000000000000"))
	if _, err := s.Open(p.A.Scope, drafts, chosen); !errors.Is(err, cursor.ErrSignatureInvalid) {
		t.Fatalf("a cursor signed with a made-up key = %v, want signature invalid", err)
	}

	// The raw inner key, which is what the listing used to hand out.
	if _, err := s.Open(p.A.Scope, drafts, string(inner)); !errors.Is(err, cursor.ErrMalformed) {
		t.Fatalf("a raw sort key = %v, want malformed", err)
	}
}

func TestOpenRefusesTruncatedAndGarbageCursors(t *testing.T) {
	p := tenanttest.Paired(t)
	s := sealer(t, ring(t, fixedKey(t, "k1", "one")))
	sealed := mustSeal(t, s, p.A.Scope, drafts, inner)
	raw, _ := base64.RawURLEncoding.DecodeString(sealed)
	wrongVersion := append([]byte(nil), raw...)
	wrongVersion[0] = 2
	badIdLength := append([]byte(nil), raw...)
	badIdLength[1] = 0

	cases := map[string]string{
		"empty":                       "",
		"one character short":         sealed[:len(sealed)-1],
		"two characters short":        sealed[:len(sealed)-2],
		"half":                        sealed[:len(sealed)/2],
		"one character":               sealed[:1],
		"one character extra":         sealed + "A",
		"padded":                      sealed + "==",
		"standard alphabet":           strings.NewReplacer("-", "+", "_", "/").Replace(sealed) + "+",
		"a newline inside":            sealed[:10] + "\n" + sealed[10:],
		"a carriage return inside":    sealed[:10] + "\r" + sealed[10:],
		"a space inside":              sealed[:10] + " " + sealed[10:],
		"not base64":                  "!!not-a-cursor!!",
		"over the length bound":       strings.Repeat("A", cursor.MaxTokenLength+1),
		"an unknown version":          base64.RawURLEncoding.EncodeToString(wrongVersion),
		"a zero key id length":        base64.RawURLEncoding.EncodeToString(badIdLength),
		"the MAC alone":               base64.RawURLEncoding.EncodeToString(raw[len(raw)-32:]),
		"everything but the MAC":      base64.RawURLEncoding.EncodeToString(raw[:len(raw)-32]),
		"one byte of the MAC dropped": base64.RawURLEncoding.EncodeToString(raw[:len(raw)-1]),
	}
	for name, candidate := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := s.Open(p.A.Scope, drafts, candidate)
			if err == nil {
				t.Fatalf("accepted, opened %q", got)
			}
			var typed *cursor.Error
			if !errors.As(err, &typed) {
				t.Fatalf("the refusal is untyped: %T", err)
			}
		})
	}
}

// A cursor is bound to the query it pages: the listing and every filter.
func TestOpenRefusesACursorPresentedForAnotherListingOrFilter(t *testing.T) {
	p := tenanttest.Paired(t)
	s := sealer(t, ring(t, fixedKey(t, "k1", "one")))
	sealed := mustSeal(t, s, p.A.Scope, drafts, inner)
	for name, other := range map[string]cursor.Binding{
		"another state":        published,
		"another listing":      runs,
		"no filter":            {Listing: drafts.Listing},
		"an extra filter":      {Listing: drafts.Listing, Filter: []string{"DRAFT", ""}},
		"a split filter":       {Listing: drafts.Listing, Filter: []string{"DR", "AFT"}},
		"the filter lowercase": {Listing: drafts.Listing, Filter: []string{"draft"}},
	} {
		if _, err := s.Open(p.A.Scope, other, sealed); !errors.Is(err, cursor.ErrSignatureInvalid) {
			t.Errorf("%s: %v, want signature invalid", name, err)
		}
	}
}

// Rotation: a ring signs with its current key and still verifies with its
// previous keys; retiring a key refuses every cursor it signed.
func TestRotationKeepsThePreviousKeyVerifyingUntilItIsRetired(t *testing.T) {
	p := tenanttest.Paired(t)
	k1, k2, k3 := fixedKey(t, "k1", "one"), fixedKey(t, "k2", "two"), fixedKey(t, "k3", "three")

	before := sealer(t, ring(t, k1))
	signedByK1 := mustSeal(t, before, p.A.Scope, drafts, inner)

	rotated := sealer(t, ring(t, k2, k1))
	got, err := rotated.Open(p.A.Scope, drafts, signedByK1)
	if err != nil || !bytes.Equal(got, inner) {
		t.Fatalf("a cursor signed by the previous key did not open after rotation: %v", err)
	}
	signedByK2 := mustSeal(t, rotated, p.A.Scope, drafts, inner)
	if signedByK2 == signedByK1 {
		t.Fatal("after rotation the ring still signs with the previous key")
	}

	retired := sealer(t, ring(t, k3, k2))
	if _, err := retired.Open(p.A.Scope, drafts, signedByK1); !errors.Is(err, cursor.ErrUnknownKey) {
		t.Fatalf("a cursor signed by a retired key = %v, want unknown key", err)
	}
	if _, err := retired.Open(p.A.Scope, drafts, signedByK2); err != nil {
		t.Fatalf("a cursor signed by the still-verifying previous key was refused: %v", err)
	}

	// Re-keyed: the same id, different material, is not the same key.
	rekeyed := sealer(t, ring(t, fixedKey(t, "k1", "not-one")))
	if _, err := rekeyed.Open(p.A.Scope, drafts, signedByK1); !errors.Is(err, cursor.ErrSignatureInvalid) {
		t.Fatalf("a cursor opened under re-keyed material: %v", err)
	}
}

func TestSealRefusesAnUnsetScopeABadBindingAndAnEmptyCursor(t *testing.T) {
	p := tenanttest.Paired(t)
	s := sealer(t, ring(t, fixedKey(t, "k1", "one")))
	if _, err := s.Seal(sk.DataScope{}, drafts, inner); !errors.Is(err, cursor.ErrScopeInvalid) {
		t.Errorf("unset scope: %v", err)
	}
	if _, err := s.Open(sk.DataScope{}, drafts, mustSeal(t, s, p.A.Scope, drafts, inner)); !errors.Is(err, cursor.ErrScopeInvalid) {
		t.Errorf("open under an unset scope: %v", err)
	}
	if _, err := s.Seal(sk.TenantScope(sk.TenantId{}), drafts, inner); !errors.Is(err, cursor.ErrScopeInvalid) {
		t.Errorf("tenant scope without a tenant: %v", err)
	}
	if _, err := s.Seal(p.A.Scope, drafts, nil); !errors.Is(err, cursor.ErrInnerInvalid) {
		t.Errorf("empty inner: %v", err)
	}
	for name, b := range map[string]cursor.Binding{
		"no listing":        {},
		"listing too long":  {Listing: strings.Repeat("l", cursor.MaxListingBytes+1)},
		"too many filters":  {Listing: "x", Filter: make([]string, cursor.MaxFilterValues+1)},
		"a filter too long": {Listing: "x", Filter: []string{strings.Repeat("f", cursor.MaxFilterValueBytes+1)}},
	} {
		if _, err := s.Seal(p.A.Scope, b, inner); !errors.Is(err, cursor.ErrBindingInvalid) {
			t.Errorf("seal, %s: %v", name, err)
		}
		if _, err := s.Open(p.A.Scope, b, "AAAA"); !errors.Is(err, cursor.ErrBindingInvalid) {
			t.Errorf("open, %s: %v", name, err)
		}
	}
	var nilSealer *cursor.Sealer
	if _, err := nilSealer.Seal(p.A.Scope, drafts, inner); !errors.Is(err, cursor.ErrKeyRingInvalid) {
		t.Errorf("nil sealer seal: %v", err)
	}
	if _, err := nilSealer.Open(p.A.Scope, drafts, "AAAA"); !errors.Is(err, cursor.ErrKeyRingInvalid) {
		t.Errorf("nil sealer open: %v", err)
	}
}

// Errors are safe to log: none repeats the token, the inner cursor or a filter
// value.
func TestErrorsNeverRepeatTheCursorOrTheFilter(t *testing.T) {
	p := tenanttest.Paired(t)
	s := sealer(t, ring(t, fixedKey(t, "k1", "one")))
	sealed := mustSeal(t, s, p.A.Scope, drafts, inner)
	secretFilter := cursor.Binding{Listing: "content.articles.list", Filter: []string{"state-value-7f3a"}}
	for _, candidate := range []string{sealed, sealed[:20], "garbage-cursor-value-9c1d"} {
		for _, b := range []cursor.Binding{drafts, secretFilter} {
			_, err := s.Open(p.B.Scope, b, candidate)
			if err == nil {
				t.Fatal("expected a refusal")
			}
			msg := err.Error()
			for _, leak := range []string{candidate, string(inner), "state-value-7f3a", tenanttest.TenantARaw, tenanttest.TenantBRaw} {
				if strings.Contains(msg, leak) {
					t.Fatalf("the error %q repeats an input", msg)
				}
			}
		}
	}
}

func TestNewSealerRefusesARingWithoutASigningKey(t *testing.T) {
	if _, err := cursor.NewSealer(nil); !errors.Is(err, cursor.ErrKeyRingInvalid) {
		t.Errorf("nil ring: %v", err)
	}
	var empty *cursor.StaticKeyRing
	if _, err := cursor.NewSealer(empty); !errors.Is(err, cursor.ErrKeyRingInvalid) {
		t.Errorf("nil static ring: %v", err)
	}
}

// --- keys and rings ------------------------------------------------------------

func TestNewKeyRefusesShortMaterialAndIdsOutsideTheGrammar(t *testing.T) {
	good := material("one")
	for name, tc := range map[string]struct {
		id       string
		material []byte
	}{
		"empty id":            {"", good},
		"upper-case id":       {"K1", good},
		"id with a colon":     {"k:1", good},
		"id with a hash":      {"k#1", good},
		"id too long":         {strings.Repeat("k", cursor.MaxKeyIdBytes+1), good},
		"no material":         {"k1", nil},
		"one byte short":      {"k1", good[:cursor.MinKeyBytes-1]},
		"material over bound": {"k1", bytes.Repeat(good, 5)},
	} {
		if _, err := cursor.NewKey(tc.id, tc.material); !errors.Is(err, cursor.ErrKeyInvalid) {
			t.Errorf("%s: %v, want key invalid", name, err)
		}
	}
	// The material is copied: a caller reusing its buffer does not change the key.
	buf := material("copy")
	key, err := cursor.NewKey("k1", buf)
	if err != nil {
		t.Fatalf("NewKey: %v", err)
	}
	p := tenanttest.Paired(t)
	s := sealer(t, ring(t, key))
	before := mustSeal(t, s, p.A.Scope, drafts, inner)
	for i := range buf {
		buf[i] = 0
	}
	if after := mustSeal(t, s, p.A.Scope, drafts, inner); after != before {
		t.Fatal("zeroing the caller's buffer changed the key")
	}
}

func TestNewStaticKeyRingRefusesAnIncompleteOrAmbiguousRing(t *testing.T) {
	k1, k2 := fixedKey(t, "k1", "one"), fixedKey(t, "k2", "two")
	if _, err := cursor.NewStaticKeyRing(cursor.Key{}); !errors.Is(err, cursor.ErrKeyRingInvalid) {
		t.Errorf("zero signing key: %v", err)
	}
	if _, err := cursor.NewStaticKeyRing(k1, cursor.Key{}); !errors.Is(err, cursor.ErrKeyRingInvalid) {
		t.Errorf("zero previous key: %v", err)
	}
	if _, err := cursor.NewStaticKeyRing(k1, fixedKey(t, "k1", "other")); !errors.Is(err, cursor.ErrKeyRingInvalid) {
		t.Errorf("repeated id: %v", err)
	}
	many := []cursor.Key{}
	for i := range cursor.MaxPreviousKeys + 1 {
		many = append(many, fixedKey(t, fmt.Sprintf("p%d", i), fmt.Sprintf("p%d", i)))
	}
	if _, err := cursor.NewStaticKeyRing(k1, many...); !errors.Is(err, cursor.ErrKeyRingInvalid) {
		t.Errorf("too many previous keys: %v", err)
	}
	r := ring(t, k2, k1)
	if ids := r.KeyIds(); len(ids) != 2 || ids[0] != "k2" || ids[1] != "k1" {
		t.Errorf("KeyIds = %v", ids)
	}
	if _, ok := r.Verifying("k9"); ok {
		t.Error("an unknown id verified")
	}
}

// A key renders as its id alone, however it is printed or logged.
func TestAKeyNeverRendersItsMaterial(t *testing.T) {
	key := fixedKey(t, "k1", "one")
	r := ring(t, key)
	hexed := hex.EncodeToString(material("one"))
	var logs bytes.Buffer
	slog.New(slog.NewJSONHandler(&logs, nil)).Info("keys", slog.Any("key", key), slog.Any("ring", r.KeyIds()))
	for _, rendered := range []string{
		fmt.Sprintf("%v", key), fmt.Sprintf("%+v", key), fmt.Sprintf("%#v", key), fmt.Sprintf("%s", key),
		fmt.Sprintf("%x", key), fmt.Sprintf("%v", []cursor.Key{key}), logs.String(),
	} {
		if strings.Contains(rendered, hexed) || strings.Contains(rendered, string(material("one"))) {
			t.Fatalf("a rendering carries the material: %q", rendered)
		}
		if !strings.Contains(rendered, "k1") && !strings.Contains(rendered, hex.EncodeToString([]byte("k1"))) {
			t.Fatalf("a rendering lost the id: %q", rendered)
		}
	}
}

func TestParseKeySpecIsStrict(t *testing.T) {
	good := hex.EncodeToString(material("one"))
	key, err := cursor.ParseKeySpec("  k1:" + good + "  ")
	if err != nil || key.Id() != "k1" {
		t.Fatalf("a well-formed spec: %v", err)
	}
	for name, spec := range map[string]string{
		"empty":          "",
		"no separator":   good,
		"no id":          ":" + good,
		"not hex":        "k1:" + strings.Repeat("zz", 32),
		"odd hex":        "k1:" + good[:len(good)-1],
		"short":          "k1:" + good[:62],
		"no material":    "k1:",
		"two separators": "k1:" + good + ":x",
	} {
		if _, err := cursor.ParseKeySpec(spec); !errors.Is(err, cursor.ErrKeyInvalid) {
			t.Errorf("%s: %v, want key invalid", name, err)
		} else if good != "" && strings.Contains(err.Error(), good) {
			t.Errorf("%s: the error repeats the material", name)
		}
	}
}
