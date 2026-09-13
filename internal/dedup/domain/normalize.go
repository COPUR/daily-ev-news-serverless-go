package domain

import (
	"net/url"
	"sort"
	"strings"
	"unicode"
)

// Normalization is where "the same story" is defined. Two articles are
// candidates for the same cluster when their canonical URLs match exactly, or
// when their content fingerprints differ by no more than the run's threshold.
// Both rules are stated here rather than inside the clustering loop, so the
// definition can be read and tested on its own.
//
// At DefaultThresholdBits the second rule is deliberately narrow. Measured
// against the cases in normalize_test.go, text that normalizes to the same
// words is 0 bits apart, a four-word trailing attribution is 5, a one-word
// rewrite is 7 and an unrelated story is 33. So three bits merges
// republication and nothing looser: a rewrite of the same event is left to a
// merge proposal that a person confirms. Widening that is a calibration
// decision that needs a measured corpus, not a larger number.

// trackingParameters are query keys that identify how a reader arrived, not
// which article they arrived at. Dropping them is what makes a link shared on
// three channels one article rather than three.
var trackingParameters = map[string]bool{
	"utm_source": true, "utm_medium": true, "utm_campaign": true, "utm_term": true,
	"utm_content": true, "utm_id": true, "gclid": true, "fbclid": true, "mc_cid": true,
	"mc_eid": true, "igshid": true, "ref": true, "ref_src": true, "s": true, "spm": true,
	"yclid": true, "msclkid": true, "_hsenc": true, "_hsmi": true,
}

// CanonicalUrl is a URL reduced to what identifies the article.
type CanonicalUrl struct{ value string }

// Canonicalize reduces a URL to the form two links to the same article share.
//
// It lower-cases the scheme and host, drops a leading "www.", drops the
// fragment, drops tracking parameters, sorts what remains, and drops a trailing
// slash. Everything it drops is something that can differ between two links to
// the same article; everything it keeps can change which article is meant.
func Canonicalize(raw string) (CanonicalUrl, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return CanonicalUrl{}, newError(CodeInvalidUrl, "a url is empty")
	}
	if len(trimmed) > 2048 {
		return CanonicalUrl{}, newError(CodeInvalidUrl, "a url is longer than 2048 characters")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return CanonicalUrl{}, newError(CodeInvalidUrl, "a url is not parseable")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return CanonicalUrl{}, newError(CodeInvalidUrl, "a url is http or https")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return CanonicalUrl{}, newError(CodeInvalidUrl, "a url names no host")
	}
	host = strings.TrimPrefix(host, "www.")

	// The scheme is normalised away: http and https reach the same article, and
	// a site that moved to https did not publish a second story.
	out := "//" + host
	if port := u.Port(); port != "" && port != "80" && port != "443" {
		out += ":" + port
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	if len(path) > 1 {
		path = strings.TrimRight(path, "/")
	}
	out += path

	if kept := keepQuery(u.Query()); kept != "" {
		out += "?" + kept
	}
	return CanonicalUrl{value: out}, nil
}

func keepQuery(values url.Values) string {
	keys := make([]string, 0, len(values))
	for key := range values {
		if trackingParameters[strings.ToLower(key)] {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		vs := append([]string{}, values[key]...)
		sort.Strings(vs)
		for _, v := range vs {
			parts = append(parts, url.QueryEscape(key)+"="+url.QueryEscape(v))
		}
	}
	return strings.Join(parts, "&")
}

func (c CanonicalUrl) String() string { return c.value }
func (c CanonicalUrl) IsZero() bool   { return c.value == "" }

// Equal reports whether two URLs identify the same article. Two zero values are
// never equal: an absent URL identifies nothing.
func (c CanonicalUrl) Equal(other CanonicalUrl) bool {
	return c.value != "" && c.value == other.value
}

// --- fingerprint ---------------------------------------------------------------

// FingerprintBits is the width of a content fingerprint.
const FingerprintBits = 64

// Fingerprint is a similarity hash: two near-identical texts differ in few
// bits, where a cryptographic hash would differ in about half of them. That is
// the whole reason it is not a content hash.
type Fingerprint struct {
	value uint64
	set   bool
}

// Fingerprint computes the similarity hash of a title and body.
//
// It shingles the normalised words into overlapping triples, so that word
// order matters but a single inserted word does not shift every shingle. A text
// with too few words to shingle falls back to its words.
func ComputeFingerprint(title, body string) Fingerprint {
	words := append(normalizeWords(title), normalizeWords(body)...)
	shingles := shingle(words, 3)
	if len(shingles) == 0 {
		return Fingerprint{}
	}
	var bits [FingerprintBits]int
	for _, s := range shingles {
		h := fnv64(s)
		for i := 0; i < FingerprintBits; i++ {
			if h&(1<<uint(i)) != 0 {
				bits[i]++
			} else {
				bits[i]--
			}
		}
	}
	var out uint64
	for i := 0; i < FingerprintBits; i++ {
		if bits[i] > 0 {
			out |= 1 << uint(i)
		}
	}
	return Fingerprint{value: out, set: true}
}

// ParseFingerprint rebuilds a stored fingerprint.
func ParseFingerprint(value uint64, set bool) Fingerprint {
	return Fingerprint{value: value, set: set}
}

// Value exposes the bits for storage.
func (f Fingerprint) Value() uint64 { return f.value }

// IsZero reports that no fingerprint could be computed, which is not the same
// as one that happened to be zero.
func (f Fingerprint) IsZero() bool { return !f.set }

// Distance counts the bits two fingerprints differ in. It is meaningless
// against an absent fingerprint, which reports the maximum instead of zero so
// that absence never reads as similarity.
func (f Fingerprint) Distance(other Fingerprint) int {
	if f.IsZero() || other.IsZero() {
		return FingerprintBits
	}
	x := f.value ^ other.value
	count := 0
	for x != 0 {
		x &= x - 1
		count++
	}
	return count
}

// normalizeWords lower-cases, strips punctuation and splits on whitespace.
func normalizeWords(text string) []string {
	var b strings.Builder
	b.Grow(len(text))
	for _, r := range strings.ToLower(text) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	return strings.Fields(b.String())
}

// shingle builds overlapping n-grams, falling back to single words when there
// are too few to form one.
func shingle(words []string, n int) []string {
	if len(words) == 0 {
		return nil
	}
	if len(words) < n {
		return words
	}
	out := make([]string, 0, len(words)-n+1)
	for i := 0; i+n <= len(words); i++ {
		out = append(out, strings.Join(words[i:i+n], " "))
	}
	return out
}

// fnv64 is FNV-1a, chosen because it is short, stable across builds and
// platforms, and has no seed to forget.
func fnv64(s string) uint64 {
	const (
		offset = 14695981039346656037
		prime  = 1099511628211
	)
	h := uint64(offset)
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= prime
	}
	return h
}
