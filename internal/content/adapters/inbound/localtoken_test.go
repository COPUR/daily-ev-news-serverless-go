package inbound_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/inbound"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The key is built here, not committed. A signing key in a source file is a
// signing key in every clone of this repository.
func testKey(b byte) []byte {
	key := make([]byte, inbound.LocalTokenMinKeyBytes)
	for i := range key {
		key[i] = b ^ byte(i)
	}
	return key
}

var tokenNow = time.Date(2026, 9, 12, 8, 0, 0, 0, time.UTC)

// sign mints a credential the way a caller outside this package would have to:
// through the exported minting function.
func sign(t *testing.T, key []byte, subject, session string, issuedAt time.Time, lifetime time.Duration) string {
	t.Helper()
	token, err := inbound.SignLocalDevelopmentToken(key, subject, session, issuedAt, lifetime)
	if err != nil {
		t.Fatalf("minting: %v", err)
	}
	return token
}

// signRaw signs arbitrary payload bytes, so a test can present a payload the
// minting function would refuse to produce.
func signRaw(key []byte, payload []byte) string {
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("daily-ev-news/local-development-principal/v1\x00"))
	mac.Write([]byte(encoded))
	return encoded + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// serve runs one request through the middleware and reports the principal the
// handler below it saw.
func serve(t *testing.T, verifier *inbound.LocalTokenVerifier, header string) (sk.Principal, bool) {
	t.Helper()
	var seen sk.Principal
	var ok bool
	next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		p, err := inbound.RequestContextPrincipals{}.Principal(r)
		seen, ok = p, err == nil
	})
	req := httptest.NewRequest(http.MethodGet, "/v1/tenants/x/articles", nil)
	if header != "" {
		req.Header.Set("Authorization", header)
	}
	verifier.Middleware(next).ServeHTTP(httptest.NewRecorder(), req)
	return seen, ok
}

func newVerifier(t *testing.T, key []byte, clock sk.Clock, placement string) *inbound.LocalTokenVerifier {
	t.Helper()
	v, err := inbound.NewLocalTokenVerifier(key, clock, inbound.LocalTokenOptions{Placement: placement})
	if err != nil {
		t.Fatalf("building the verifier: %v", err)
	}
	return v
}

func TestLocalTokenVerifierAcceptsOnlyAWellFormedUnexpiredCredential(t *testing.T) {
	key := testKey(0x2b)
	clock := sk.NewFixedClock(tokenNow)
	valid := sign(t, key, "editor-17", "ses-local-1", tokenNow, 5*time.Minute)

	tests := []struct {
		name   string
		header string
		admit  bool
	}{
		{"a valid credential", "Local " + valid, true},
		{"no header at all", "", false},
		{"the bearer scheme is not this one", "Bearer " + valid, false},
		{"no scheme", valid, false},
		{"the scheme is case sensitive", "local " + valid, false},
		{"an empty credential", "Local ", false},
		{"no separator", "Local " + strings.ReplaceAll(valid, ".", ""), false},
		{"an empty payload segment", "Local ." + strings.SplitN(valid, ".", 2)[1], false},
		{"an empty signature segment", "Local " + strings.SplitN(valid, ".", 2)[0] + ".", false},
		{"a payload that is not base64", "Local !!!!." + strings.SplitN(valid, ".", 2)[1], false},
		{"a signature that is not base64", "Local " + strings.SplitN(valid, ".", 2)[0] + ".!!!!", false},
		{"a credential signed with another key", "Local " + sign(t, testKey(0x5c), "editor-17", "ses-local-1", tokenNow, 5*time.Minute), false},
		{"a truncated signature", "Local " + strings.SplitN(valid, ".", 2)[0] + "." + strings.SplitN(valid, ".", 2)[1][:8], false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			verifier := newVerifier(t, key, clock, "cell-01")
			_, admitted := serve(t, verifier, tc.header)
			if admitted != tc.admit {
				t.Fatalf("admitted = %v, want %v", admitted, tc.admit)
			}
		})
	}
}

func TestLocalTokenVerifierRejectsATamperedPayload(t *testing.T) {
	key := testKey(0x2b)
	verifier := newVerifier(t, key, sk.NewFixedClock(tokenNow), "cell-01")

	original := sign(t, key, "editor-17", "ses-local-1", tokenNow, 5*time.Minute)
	mac := strings.SplitN(original, ".", 2)[1]

	// Re-encode the payload naming a different subject, keeping the original
	// signature. This is the whole reason the signature is checked first.
	forged, err := json.Marshal(map[string]any{
		"sub": "chief-3", "sid": "ses-local-1",
		"iat": tokenNow.Unix(), "exp": tokenNow.Add(5 * time.Minute).Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}
	header := "Local " + base64.RawURLEncoding.EncodeToString(forged) + "." + mac
	if _, admitted := serve(t, verifier, header); admitted {
		t.Fatal("a payload swapped under an unchanged signature was admitted")
	}
}

func TestLocalTokenVerifierBoundsTheValidityWindow(t *testing.T) {
	key := testKey(0x2b)

	tests := []struct {
		name    string
		payload map[string]any
		at      time.Time
		admit   bool
	}{
		{"inside the window", map[string]any{"sub": "e", "sid": "s", "iat": tokenNow.Unix(), "exp": tokenNow.Add(5 * time.Minute).Unix()}, tokenNow.Add(time.Minute), true},
		{"expired", map[string]any{"sub": "e", "sid": "s", "iat": tokenNow.Unix(), "exp": tokenNow.Add(5 * time.Minute).Unix()}, tokenNow.Add(6 * time.Minute), false},
		{"exactly at expiry", map[string]any{"sub": "e", "sid": "s", "iat": tokenNow.Unix(), "exp": tokenNow.Add(5 * time.Minute).Unix()}, tokenNow.Add(5 * time.Minute), false},
		{"dated in the future", map[string]any{"sub": "e", "sid": "s", "iat": tokenNow.Add(time.Hour).Unix(), "exp": tokenNow.Add(time.Hour + 5*time.Minute).Unix()}, tokenNow, false},
		// The bound is on the lifetime the credential was issued with, not on
		// what it has left: a year-long credential is refused on its first use.
		{"issued to live a year, still fresh", map[string]any{"sub": "e", "sid": "s", "iat": tokenNow.Unix(), "exp": tokenNow.Add(365 * 24 * time.Hour).Unix()}, tokenNow.Add(time.Minute), false},
		{"expiry before issue", map[string]any{"sub": "e", "sid": "s", "iat": tokenNow.Unix(), "exp": tokenNow.Add(-time.Minute).Unix()}, tokenNow, false},
		{"no validity window", map[string]any{"sub": "e", "sid": "s", "iat": 0, "exp": 0}, tokenNow, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.payload)
			if err != nil {
				t.Fatal(err)
			}
			verifier := newVerifier(t, key, sk.NewFixedClock(tc.at), "cell-01")
			_, admitted := serve(t, verifier, "Local "+signRaw(key, raw))
			if admitted != tc.admit {
				t.Fatalf("admitted = %v, want %v", admitted, tc.admit)
			}
		})
	}
}

func TestLocalTokenVerifierRejectsAPayloadOutsideTheClosedContract(t *testing.T) {
	key := testKey(0x2b)
	verifier := newVerifier(t, key, sk.NewFixedClock(tokenNow), "cell-01")
	window := map[string]any{"iat": tokenNow.Unix(), "exp": tokenNow.Add(5 * time.Minute).Unix()}

	tests := []struct {
		name string
		raw  string
	}{
		{"an unknown field", `{"sub":"e","sid":"s","iat":` + itoa(window["iat"]) + `,"exp":` + itoa(window["exp"]) + `,"tenantId":"tnt_x"}`},
		{"a grants claim", `{"sub":"e","sid":"s","iat":` + itoa(window["iat"]) + `,"exp":` + itoa(window["exp"]) + `,"grants":["editorial:review"]}`},
		{"a placement claim", `{"sub":"e","sid":"s","iat":` + itoa(window["iat"]) + `,"exp":` + itoa(window["exp"]) + `,"placement":"cell-99"}`},
		{"trailing bytes after the document", `{"sub":"e","sid":"s","iat":` + itoa(window["iat"]) + `,"exp":` + itoa(window["exp"]) + `} {"sub":"chief-3"}`},
		{"no subject", `{"sub":"","sid":"s","iat":` + itoa(window["iat"]) + `,"exp":` + itoa(window["exp"]) + `}`},
		{"no session", `{"sub":"e","sid":"","iat":` + itoa(window["iat"]) + `,"exp":` + itoa(window["exp"]) + `}`},
		{"not an object", `["sub","e"]`},
		{"empty payload", ``},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, admitted := serve(t, verifier, "Local "+signRaw(key, []byte(tc.raw))); admitted {
				t.Fatal("a payload outside the closed contract was admitted")
			}
		})
	}
}

func TestLocalTokenVerifierRefusesAnIncompleteWiring(t *testing.T) {
	tests := []struct {
		name  string
		key   []byte
		clock sk.Clock
	}{
		{"no key", nil, sk.SystemClock{}},
		{"a key one byte short", make([]byte, inbound.LocalTokenMinKeyBytes-1), sk.SystemClock{}},
		{"no clock", testKey(0x2b), nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := inbound.NewLocalTokenVerifier(tc.key, tc.clock, inbound.LocalTokenOptions{}); err == nil {
				t.Fatal("an incomplete wiring was accepted")
			}
		})
	}
}

func TestParseLocalTokenKeyRefusesAnythingButALongEnoughHexKey(t *testing.T) {
	tests := []struct {
		name   string
		raw    string
		accept bool
	}{
		{"a 32-byte hex key", hex.EncodeToString(testKey(0x2b)), true},
		{"whitespace around it", " " + hex.EncodeToString(testKey(0x2b)) + "\n", true},
		{"not hex", "zzzz", false},
		{"too short", hex.EncodeToString(make([]byte, 31)), false},
		{"empty", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := inbound.ParseLocalTokenKey(tc.raw)
			if (err == nil) != tc.accept {
				t.Fatalf("accepted = %v, want %v (err %v)", err == nil, tc.accept, err)
			}
		})
	}
}

func TestSignLocalDevelopmentTokenRefusesWhatItMayNotMint(t *testing.T) {
	key := testKey(0x2b)
	tests := []struct {
		name     string
		key      []byte
		subject  string
		session  string
		lifetime time.Duration
	}{
		{"a short key", make([]byte, 8), "e", "s", time.Minute},
		{"no subject", key, "", "s", time.Minute},
		{"no session", key, "e", "", time.Minute},
		{"no lifetime", key, "e", "s", 0},
		{"a lifetime beyond the bound", key, "e", "s", LocalTokenLifetimeBeyondBound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := inbound.SignLocalDevelopmentToken(tc.key, tc.subject, tc.session, tokenNow, tc.lifetime); err == nil {
				t.Fatal("a credential that should not exist was minted")
			}
		})
	}
}

// LocalTokenLifetimeBeyondBound is one second past what may be minted.
const LocalTokenLifetimeBeyondBound = inbound.LocalTokenMaxLifetime + time.Second

func itoa(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}
