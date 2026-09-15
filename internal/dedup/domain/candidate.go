package domain

import (
	"sort"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// ArticleRef is how this context names an article without importing Content's
// domain. It is an opaque id and the exact revision the decision was made
// about: a cluster that did not name the revision would silently mean something
// else the moment the article was revised.
type ArticleRef struct {
	id       string
	revision uint64
}

// NewArticleRef validates a reference.
func NewArticleRef(id string, revision uint64) (ArticleRef, error) {
	if err := sk.ValidateOpaqueId("art", id); err != nil {
		return ArticleRef{}, newError(CodeInvalidMember, "an article reference is an opaque article id")
	}
	if revision == 0 {
		return ArticleRef{}, newError(CodeInvalidMember,
			"an article reference names the exact revision the decision was made about")
	}
	return ArticleRef{id: id, revision: revision}, nil
}

func (a ArticleRef) Id() string       { return a.id }
func (a ArticleRef) Revision() uint64 { return a.revision }
func (a ArticleRef) IsZero() bool     { return a.id == "" }

// Equal compares two references. A different revision is a different reference.
func (a ArticleRef) Equal(other ArticleRef) bool {
	return a.id != "" && a.id == other.id && a.revision == other.revision
}

// Candidate is one article offered to a run, reduced to what the decision uses.
//
// It carries no title, body or URL beyond their normalised forms: the decision
// is made on those, and holding the originals here would invite a later change
// to decide on something the evidence does not record.
type Candidate struct {
	ref         ArticleRef
	url         CanonicalUrl
	fingerprint Fingerprint
	publishedAt time.Time
}

// NewCandidate reduces one article to what the decision uses.
func NewCandidate(ref ArticleRef, url CanonicalUrl, fingerprint Fingerprint, publishedAt time.Time) (Candidate, error) {
	if ref.IsZero() {
		return Candidate{}, newError(CodeInvalidMember, "a candidate names an article")
	}
	if url.IsZero() && fingerprint.IsZero() {
		return Candidate{}, newError(CodeInvalidFingerprint,
			"a candidate offers a canonical url or a fingerprint; with neither there is nothing to compare")
	}
	if publishedAt.IsZero() {
		return Candidate{}, newError(CodeInvalidMember,
			"a candidate records when it was published, because that is what decides which of two duplicates is the primary")
	}
	return Candidate{ref: ref, url: url, fingerprint: fingerprint, publishedAt: publishedAt.UTC()}, nil
}

func (c Candidate) Ref() ArticleRef          { return c.ref }
func (c Candidate) Url() CanonicalUrl        { return c.url }
func (c Candidate) Fingerprint() Fingerprint { return c.fingerprint }
func (c Candidate) PublishedAt() time.Time   { return c.publishedAt }

// Threshold is how many bits two fingerprints may differ in and still be the
// same story. It is a policy, so it is named, bounded and recorded with the run
// that used it: a cluster is only reproducible if the threshold is too.
type Threshold struct {
	bits int
	set  bool
}

// DefaultThresholdBits is the starting policy. It is a hypothesis until a
// measured corpus replaces it, and it is recorded on every run so a later
// change never silently re-explains an earlier decision.
const DefaultThresholdBits = 3

// NewThreshold validates the policy.
func NewThreshold(bits int) (Threshold, error) {
	if bits < 0 || bits > 16 {
		return Threshold{}, newError(CodeInvalidThreshold,
			"a similarity threshold is 0 to 16 bits of 64; beyond that unrelated texts collide")
	}
	return Threshold{bits: bits, set: true}, nil
}

func (t Threshold) Bits() int    { return t.bits }
func (t Threshold) IsZero() bool { return !t.set }

// Similar reports whether two candidates are the same story under this policy.
//
// An exact canonical URL match is decisive on its own: the same address is the
// same article, whatever the text does. Otherwise the fingerprints decide.
func (t Threshold) Similar(a, b Candidate) bool {
	if a.url.Equal(b.url) {
		return true
	}
	if t.IsZero() {
		return false
	}
	return a.fingerprint.Distance(b.fingerprint) <= t.bits
}

// sortCandidates puts candidates in the order the decision is made in: oldest
// first, then by article id.
//
// This is what makes the result independent of the order the inputs arrived in,
// which is the difference between a decision an editor can reproduce and one
// that depends on which worker happened to read which page first.
func sortCandidates(in []Candidate) []Candidate {
	out := append([]Candidate{}, in...)
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].publishedAt.Equal(out[j].publishedAt) {
			return out[i].publishedAt.Before(out[j].publishedAt)
		}
		if out[i].ref.id != out[j].ref.id {
			return out[i].ref.id < out[j].ref.id
		}
		return out[i].ref.revision < out[j].ref.revision
	})
	return out
}
