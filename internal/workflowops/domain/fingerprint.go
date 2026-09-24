package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
)

// RequestFingerprint is what a start request asked for, apart from the key
// that names it.
//
// An idempotency key says "these requests are one intent"; the fingerprint is
// how that claim is checked rather than trusted. A retry carries the same key
// and the same fingerprint and is given the run the first request started. A
// request that reuses a key with a different fingerprint is a different intent
// under a borrowed name, and returning the earlier run to it would tell the
// caller its request was honoured when it was not (DKB-13).
//
// It is a SHA-256 over a canonical, length-prefixed rendering of the fields
// that define the intent, rendered "sha256:<64 lower-case hex>". The rendering
// names its scheme, so a later command version that adds a field changes every
// fingerprint visibly rather than colliding with the earlier one.
type RequestFingerprint struct{ value string }

const (
	fingerprintPrefix = "sha256:"
	// startRunIntentV1 names the canonical rendering of a start request. A
	// new field in StartRunFingerprint is a new scheme name, never an edit to
	// this one.
	startRunIntentV1 = "workflowops.start-run.v1"
)

// StartRunFingerprint fingerprints one request to start a run.
//
// The one field a caller chooses is the run id it named, or none: a request
// that named no run id and one that named run_X are different intents, and so
// are requests naming run_X and run_Y. Three things are deliberately not
// fields:
//
//   - The scope. It is already the first segment of the key the fingerprint
//     is stored under, so two tenants' identical keys never meet.
//   - The idempotency key. It names the intent; it is not part of it.
//   - The acting subject. ADR-0027 decision 1 scopes a key to the tenant, so
//     a retry by another operator of the same tenant is the same intent.
func StartRunFingerprint(requested RunId) RequestFingerprint {
	var b strings.Builder
	canonicalField(&b, "intent", startRunIntentV1)
	canonicalField(&b, "runId", requested.String())
	sum := sha256.Sum256([]byte(b.String()))
	return RequestFingerprint{value: fingerprintPrefix + hex.EncodeToString(sum[:])}
}

// canonicalField renders name=<byte length>:value and a newline. The length
// prefix is what makes the rendering injective: no value can end one field and
// begin the next.
func canonicalField(b *strings.Builder, name, value string) {
	b.WriteString(name)
	b.WriteByte('=')
	b.WriteString(strconv.Itoa(len(value)))
	b.WriteByte(':')
	b.WriteString(value)
	b.WriteByte('\n')
}

// ParseRequestFingerprint validates a fingerprint read back from storage.
func ParseRequestFingerprint(raw string) (RequestFingerprint, error) {
	digest, ok := strings.CutPrefix(raw, fingerprintPrefix)
	if !ok || len(digest) != sha256.Size*2 {
		return RequestFingerprint{}, newError(CodeInvalidId, "a request fingerprint is sha256: and 64 lower-case hex digits")
	}
	for i := 0; i < len(digest); i++ {
		c := digest[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return RequestFingerprint{}, newError(CodeInvalidId, "a request fingerprint is sha256: and 64 lower-case hex digits")
		}
	}
	return RequestFingerprint{value: raw}, nil
}

func (f RequestFingerprint) String() string { return f.value }
func (f RequestFingerprint) IsZero() bool   { return f.value == "" }

// Replays decides whether a request carrying this fingerprint is a replay of
// the request that first used its key, whose fingerprint is first.
//
// It fails closed: a missing fingerprint on either side is not a match,
// because a claim that cannot be checked is not evidence of the same intent.
func (f RequestFingerprint) Replays(first RequestFingerprint) error {
	if f.IsZero() || first.IsZero() || f.value != first.value {
		return newError(CodeIdempotencyMismatch,
			"the idempotency key already names a run started by a different request; one key is one intent")
	}
	return nil
}
