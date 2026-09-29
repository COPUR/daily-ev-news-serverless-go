package inbound

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The local development principal source.
//
// ADR-0006 fixes the production edge: a Cognito-issued, sender-constrained
// token checked by a Lambda authorizer, in exactly two token classes. None of
// that can run on a laptop, and this repository may not carry an authorizer
// template before G0. The result was a composition root that wired no verifier
// at all, so the deployable answered 401 to every request and no use case below
// the handler was reachable (ADR-0022's recorded risk).
//
// This file closes that gap for local development only. What it verifies is
// deliberately NOT one of ADR-0006's two token classes: it carries no tenant,
// no membership, no grant and no placement claim, so it cannot become a
// second source of tenant identity. Admission stays the only authority, and
// this credential answers one question — which subject is making the request.

const (
	// LocalTokenScheme is the Authorization scheme. It is not "Bearer": a
	// development credential that answers to the production scheme is one
	// copy-paste away from being sent to a production edge.
	LocalTokenScheme = "Local"

	// LocalTokenMaxLifetime bounds the lifetime a token may be *issued* with.
	// ADR-0006 clause 7 bounds a business access token at sixty minutes; a
	// development credential that nothing can revoke gets far less.
	LocalTokenMaxLifetime = 15 * time.Minute

	// LocalTokenMinKeyBytes is the shortest accepted signing key. HMAC-SHA256
	// with a short key is a password, not a key.
	LocalTokenMinKeyBytes = 32

	// localTokenDomain is prepended to the signed bytes so a MAC produced for
	// this purpose can never be replayed as a MAC for another one.
	localTokenDomain = "daily-ev-news/local-development-principal/v1\x00"
)

// ErrLocalTokenKeyTooShort is returned when the configured key is too short.
var ErrLocalTokenKeyTooShort = errors.New("inbound: the local development signing key is shorter than the minimum")

// LocalTokenVerifier verifies the local development credential and establishes
// the principal it names.
//
// It is a transport, not an authority: it decides only that a caller holds the
// signing key and named a subject before the token expired. Whether that
// subject may act in a tenant is Tenant Management's answer, asked afterwards.
type LocalTokenVerifier struct {
	key         []byte
	clock       sk.Clock
	placement   string
	maxLifetime time.Duration
	log         *slog.Logger
}

// LocalTokenOptions configure a verifier. Placement is the cell the runtime
// observed, never a token claim: the shared kernel's Principal.Placement is
// "as observed by the runtime", and a token that could set it would let a
// caller choose which cell it claims to have been served by.
type LocalTokenOptions struct {
	Placement   string
	MaxLifetime time.Duration
	Logger      *slog.Logger
}

// NewLocalTokenVerifier builds the verifier. A key shorter than the minimum is
// a startup failure rather than a weaker signature.
func NewLocalTokenVerifier(key []byte, clock sk.Clock, opts LocalTokenOptions) (*LocalTokenVerifier, error) {
	if len(key) < LocalTokenMinKeyBytes {
		return nil, ErrLocalTokenKeyTooShort
	}
	if clock == nil {
		return nil, errors.New("inbound: the local token verifier needs a clock")
	}
	if opts.MaxLifetime <= 0 || opts.MaxLifetime > LocalTokenMaxLifetime {
		opts.MaxLifetime = LocalTokenMaxLifetime
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	held := make([]byte, len(key))
	copy(held, key)
	return &LocalTokenVerifier{key: held, clock: clock, placement: opts.Placement,
		maxLifetime: opts.MaxLifetime, log: opts.Logger}, nil
}

// ParseLocalTokenKey decodes a hex-encoded signing key from configuration. The
// key arrives from the environment: this repository may commit no key material,
// and a key in a source file is a key in every clone.
func ParseLocalTokenKey(encoded string) ([]byte, error) {
	key, err := hex.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return nil, errors.New("inbound: the local development signing key is not hex")
	}
	if len(key) < LocalTokenMinKeyBytes {
		return nil, ErrLocalTokenKeyTooShort
	}
	return key, nil
}

// localClaims is the wire shape. It is closed: a field this build does not
// understand — a tenant, a grant, a placement — is a rejected token, not a
// field to ignore. That is what stops this credential from growing into a
// second source of tenant identity.
type localClaims struct {
	Subject   string `json:"sub"`
	SessionId string `json:"sid"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

// Middleware verifies the credential and attaches the principal it names.
//
// Every failure is the same non-event: no principal is attached and the request
// continues to the handler, which refuses it with the one `unauthenticated`
// answer it already gives. The caller never learns whether the token was
// absent, malformed, unsigned, signed with another key or expired.
func (v *LocalTokenVerifier) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, err := v.verify(r.Header.Get("Authorization"))
		if err != nil {
			// The reason goes to the log, never to the client, and the token
			// itself goes nowhere: it is a credential.
			v.log.DebugContext(r.Context(), "inbound: local development credential refused",
				slog.String("reason", causeFor(err)))
			next.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r.WithContext(WithVerifiedPrincipal(r.Context(), principal)))
	})
}

func (v *LocalTokenVerifier) verify(header string) (sk.Principal, error) {
	rest, ok := strings.CutPrefix(header, LocalTokenScheme+" ")
	if !ok {
		return sk.Principal{}, credentialRefusal("no local credential")
	}
	encodedPayload, encodedMac, ok := strings.Cut(rest, ".")
	if !ok || encodedPayload == "" || encodedMac == "" {
		return sk.Principal{}, credentialRefusal("malformed credential")
	}
	// The signature is checked before the payload is decoded: unverified bytes
	// are never parsed into anything this process then reasons about.
	mac, err := base64.RawURLEncoding.DecodeString(encodedMac)
	if err != nil {
		return sk.Principal{}, credentialRefusal("malformed signature")
	}
	expected := v.sign(encodedPayload)
	if !hmac.Equal(mac, expected) {
		return sk.Principal{}, credentialRefusal("signature does not verify")
	}
	raw, err := base64.RawURLEncoding.DecodeString(encodedPayload)
	if err != nil {
		return sk.Principal{}, credentialRefusal("malformed payload")
	}

	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	var claims localClaims
	if err := dec.Decode(&claims); err != nil {
		return sk.Principal{}, credentialRefusal("payload does not match the local credential contract")
	}
	// DisallowUnknownFields does not reject a second document or trailing
	// bytes, and a credential is exactly where that matters.
	if err := dec.Decode(new(struct{})); !errors.Is(err, io.EOF) {
		return sk.Principal{}, credentialRefusal("payload carries more than one document")
	}

	if claims.Subject == "" || claims.SessionId == "" {
		return sk.Principal{}, credentialRefusal("credential names no subject or session")
	}
	if claims.IssuedAt <= 0 || claims.ExpiresAt <= 0 {
		return sk.Principal{}, credentialRefusal("credential carries no usable validity window")
	}
	issuedAt, expiresAt := time.Unix(claims.IssuedAt, 0).UTC(), time.Unix(claims.ExpiresAt, 0).UTC()
	// The bound is on the lifetime the token was ISSUED with, not on the time
	// it has left: a token minted to live a year is refused on its first use,
	// not accepted for its final fifteen minutes.
	if !expiresAt.After(issuedAt) || expiresAt.Sub(issuedAt) > v.maxLifetime {
		return sk.Principal{}, credentialRefusal("credential lifetime is outside the permitted bound")
	}
	now := v.clock.Now()
	if now.Before(issuedAt) {
		return sk.Principal{}, credentialRefusal("credential is dated in the future")
	}
	if !now.Before(expiresAt) {
		return sk.Principal{}, credentialRefusal("credential has expired")
	}

	// Subject and session are what the credential establishes. Placement is
	// what the runtime observed. Nothing else is set, because nothing else is
	// this credential's to say.
	return sk.Principal{Subject: claims.Subject, SessionId: claims.SessionId, Placement: v.placement}, nil
}

func (v *LocalTokenVerifier) sign(encodedPayload string) []byte {
	mac := hmac.New(sha256.New, v.key)
	mac.Write([]byte(localTokenDomain))
	mac.Write([]byte(encodedPayload))
	return mac.Sum(nil)
}

// SignLocalDevelopmentToken mints a credential for local development.
//
// It ships in the binary so that a developer can mint one without a second
// build of this format; holding the signing key is the whole of its authority,
// which is why the key may not be committed and the verifier is off by default.
func SignLocalDevelopmentToken(key []byte, subject, sessionId string, issuedAt time.Time, lifetime time.Duration) (string, error) {
	switch {
	case len(key) < LocalTokenMinKeyBytes:
		return "", ErrLocalTokenKeyTooShort
	case subject == "" || sessionId == "":
		return "", credentialRefusal("inbound: a local credential names a subject and a session")
	case lifetime <= 0 || lifetime > LocalTokenMaxLifetime:
		return "", credentialRefusal("inbound: a local credential's lifetime is outside the permitted bound")
	}
	payload, err := json.Marshal(localClaims{
		Subject: subject, SessionId: sessionId,
		IssuedAt: issuedAt.UTC().Unix(), ExpiresAt: issuedAt.Add(lifetime).UTC().Unix(),
	})
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(localTokenDomain))
	mac.Write([]byte(encoded))
	return encoded + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

// credentialRefusal is why verify refused a local credential. Every value is
// fixed text written above; none carries the token, a claim or any byte the
// caller sent, which is what lets causeFor log it as a detail.
type credentialRefusal string

func (c credentialRefusal) Error() string { return string(c) }
