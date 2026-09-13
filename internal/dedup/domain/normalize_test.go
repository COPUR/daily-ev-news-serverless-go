package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
)

// The same article reached by different routes is one article. Everything in
// this list is a way a link can differ without the destination differing.
func TestLinksThatDifferOnlyInHowTheyWereSharedAreOneArticle(t *testing.T) {
	const want = "//electricfreight.example/2026/09/corridor-opens"
	for name, raw := range map[string]string{
		"plain":            "https://electricfreight.example/2026/09/corridor-opens",
		"http":             "http://electricfreight.example/2026/09/corridor-opens",
		"www":              "https://www.electricfreight.example/2026/09/corridor-opens",
		"uppercase host":   "https://ElectricFreight.Example/2026/09/corridor-opens",
		"uppercase scheme": "HTTPS://electricfreight.example/2026/09/corridor-opens",
		"trailing slash":   "https://electricfreight.example/2026/09/corridor-opens/",
		"fragment":         "https://electricfreight.example/2026/09/corridor-opens#lede",
		"default port":     "https://electricfreight.example:443/2026/09/corridor-opens",
		"newsletter":       "https://electricfreight.example/2026/09/corridor-opens?utm_source=newsletter&utm_medium=email",
		"social":           "https://www.electricfreight.example/2026/09/corridor-opens?fbclid=abc123#share",
		"padded":           "  https://electricfreight.example/2026/09/corridor-opens  ",
	} {
		got, err := domain.Canonicalize(raw)
		if err != nil {
			t.Fatalf("%s: Canonicalize: %v", name, err)
		}
		if got.String() != want {
			t.Errorf("%s: canonical form %q, want %q", name, got.String(), want)
		}
	}

	// Query parameters that select the article are kept, and ordering them makes
	// two spellings of the same request one article.
	first, err := domain.Canonicalize("https://news.example/article?id=42&page=2&utm_campaign=launch")
	if err != nil {
		t.Fatal(err)
	}
	second, err := domain.Canonicalize("https://news.example/article?page=2&id=42")
	if err != nil {
		t.Fatal(err)
	}
	if !first.Equal(second) {
		t.Errorf("query order changed the article: %q vs %q", first, second)
	}
	if !strings.Contains(first.String(), "id=42") || strings.Contains(first.String(), "utm_campaign") {
		t.Errorf("the kept query is wrong: %q", first)
	}
}

// Everything that can change which article is meant survives canonicalization.
// This is the half of the rule that prevents a false merge.
func TestLinksToDifferentArticlesStayDifferent(t *testing.T) {
	base, err := domain.Canonicalize("https://news.example/2026/09/corridor-opens?id=42")
	if err != nil {
		t.Fatal(err)
	}
	for name, raw := range map[string]string{
		"another path":       "https://news.example/2026/09/corridor-closes?id=42",
		"another host":       "https://other.example/2026/09/corridor-opens?id=42",
		"a subdomain":        "https://eu.news.example/2026/09/corridor-opens?id=42",
		"another selector":   "https://news.example/2026/09/corridor-opens?id=43",
		"an extra selector":  "https://news.example/2026/09/corridor-opens?id=42&page=2",
		"a non-default port": "https://news.example:8443/2026/09/corridor-opens?id=42",
		"deeper path":        "https://news.example/2026/09/corridor-opens/part-two?id=42",
	} {
		other, err := domain.Canonicalize(raw)
		if err != nil {
			t.Fatalf("%s: Canonicalize: %v", name, err)
		}
		if base.Equal(other) {
			t.Errorf("%s: two different articles canonicalized to %q", name, base)
		}
	}

	// An absent URL matches nothing, including another absent one. Otherwise
	// every article with no link would be the same story.
	var absent domain.CanonicalUrl
	if !absent.IsZero() || absent.Equal(absent) || absent.Equal(base) || base.Equal(absent) {
		t.Error("an absent url identifies an article")
	}
}

// A URL that cannot be reduced is refused rather than guessed at, because a
// guess here merges two articles that were never compared.
func TestAUrlThatCannotBeReducedIsRefused(t *testing.T) {
	for name, raw := range map[string]string{
		"empty":        "",
		"blank":        "   ",
		"no scheme":    "news.example/article",
		"no host":      "https:///article",
		"not the web":  "ftp://news.example/article",
		"a file":       "file:///etc/passwd",
		"javascript":   "javascript:alert(1)",
		"a bad escape": "https://news.example/%zz",
		"an oversize":  "https://news.example/" + strings.Repeat("a", 2048),
	} {
		if _, err := domain.Canonicalize(raw); !errors.Is(err, domain.ErrInvalidUrl) {
			t.Errorf("%s: Canonicalize was not refused: %v", name, err)
		}
	}

	// The refusal explains the rule without echoing the address, which can carry
	// a token or a reader identifier.
	_, err := domain.Canonicalize("ftp://news.example/article?session=secret-value")
	if err == nil || strings.Contains(err.Error(), "secret-value") {
		t.Errorf("the refusal echoes the rejected url: %v", err)
	}
}

// What the fingerprint actually buys at the default threshold: text that
// normalizes to the same words is one story, and nothing looser than that is
// merged without a human. A rewrite is over the threshold by design.
func TestTheFingerprintMergesRepublicationAndNothingLooser(t *testing.T) {
	const title = "Freight corridor opens to heavy vehicles"
	const body = "The operator said the corridor between Lyon and Turin will open to heavy vehicles in March, " +
		"adding forty charging bays along the route and doubling the number of megawatt chargers available to freight customers."

	original := domain.ComputeFingerprint(title, body)
	threshold, err := domain.NewThreshold(domain.DefaultThresholdBits)
	if err != nil {
		t.Fatal(err)
	}

	// Republication differs in presentation only.
	for name, republished := range map[string]domain.Fingerprint{
		"shouted headline": domain.ComputeFingerprint(strings.ToUpper(title), body),
		"punctuated":       domain.ComputeFingerprint(title+"!", "  "+body+"\n"),
		"re-typeset":       domain.ComputeFingerprint(title, strings.ReplaceAll(body, ",", " —")),
	} {
		if d := original.Distance(republished); d > threshold.Bits() {
			t.Errorf("%s: distance %d exceeds the %d-bit policy, so a republished story would not merge", name, d, threshold.Bits())
		}
	}

	// A rewrite and an unrelated story are both outside the policy. They differ
	// by a lot, which is what leaves room for a measured threshold later.
	rewrite := domain.ComputeFingerprint(title,
		strings.Replace(body, "heavy vehicles in March", "heavy trucks in April", 1))
	unrelated := domain.ComputeFingerprint("Battery plant delayed again",
		"Construction of the cell plant in Valencia has slipped by two quarters after a dispute with the grid operator.")

	rewriteDistance, unrelatedDistance := original.Distance(rewrite), original.Distance(unrelated)
	if rewriteDistance <= threshold.Bits() {
		t.Errorf("a rewrite merged automatically at %d bits; only a human confirms a rewrite", rewriteDistance)
	}
	if unrelatedDistance <= rewriteDistance {
		t.Errorf("an unrelated story (%d bits) is no further away than a rewrite (%d bits)", unrelatedDistance, rewriteDistance)
	}
}

// The fingerprint is evidence, so it has to behave like evidence: stable across
// runs, symmetric, and never reporting similarity it does not have.
func TestTheFingerprintIsStableSymmetricAndFailsClosed(t *testing.T) {
	const title = "Corridor opens"
	const body = "The operator said the corridor will open in March."

	first := domain.ComputeFingerprint(title, body)
	if first.IsZero() {
		t.Fatal("a fingerprint of real text reports absent")
	}
	if second := domain.ComputeFingerprint(title, body); second.Value() != first.Value() || first.Distance(second) != 0 {
		t.Error("the same text fingerprinted differently in one run")
	}
	// A stored fingerprint rebuilds to the same value: a decision made last week
	// has to stay explainable this week.
	if stored := domain.ParseFingerprint(first.Value(), true); stored.Distance(first) != 0 {
		t.Error("a stored fingerprint did not rebuild")
	}

	other := domain.ComputeFingerprint("Battery plant delayed", "Construction slipped by two quarters after a grid dispute.")
	if first.Distance(other) != other.Distance(first) {
		t.Error("distance is not symmetric")
	}

	// Absent fingerprints report the maximum, never zero. An article with no
	// usable text must not read as identical to every other one.
	var absent domain.Fingerprint
	if !absent.IsZero() {
		t.Error("the zero fingerprint does not report absent")
	}
	if absent.Distance(absent) != domain.FingerprintBits || absent.Distance(first) != domain.FingerprintBits {
		t.Error("an absent fingerprint reads as similar")
	}
	if empty := domain.ComputeFingerprint("", "   \n\t"); !empty.IsZero() {
		t.Error("text with no words produced a fingerprint")
	}
	if punctuation := domain.ComputeFingerprint("", "!!! ??? ---"); !punctuation.IsZero() {
		t.Error("punctuation alone produced a fingerprint")
	}

	// Word order is part of the story: the shingles are ordered triples.
	forwards := domain.ComputeFingerprint("", "the grid operator refused the battery plant connection")
	backwards := domain.ComputeFingerprint("", "connection plant battery the refused operator grid the")
	if forwards.Distance(backwards) <= domain.DefaultThresholdBits {
		t.Error("reversing the words left the story unchanged")
	}
}

// The threshold is a policy, so it is bounded and an unset one authorizes
// nothing on its own.
func TestTheThresholdIsBoundedAndAnUnsetOneMergesNothing(t *testing.T) {
	for _, bits := range []int{-1, 17, 64, 1000} {
		if _, err := domain.NewThreshold(bits); !errors.Is(err, domain.ErrInvalidThreshold) {
			t.Errorf("NewThreshold(%d) was accepted", bits)
		}
	}
	for _, bits := range []int{0, 3, 16} {
		th, err := domain.NewThreshold(bits)
		if err != nil || th.IsZero() || th.Bits() != bits {
			t.Errorf("NewThreshold(%d) = %+v, %v", bits, th, err)
		}
	}
}
