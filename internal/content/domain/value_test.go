package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
)

const (
	articleARaw = "art_2m9q4x7k3b8vn5htgpr61z"
	coverRaw    = "mca_7k3b8vn5htgpr61z2m9q4x"
)

func TestParseArticleIdEnforcesItsGrammar(t *testing.T) {
	id, err := domain.ParseArticleId(articleARaw)
	if err != nil {
		t.Fatalf("ParseArticleId: %v", err)
	}
	if id.String() != articleARaw || id.IsZero() {
		t.Errorf("round trip = %q zero=%v", id.String(), id.IsZero())
	}

	for _, bad := range []string{"", "2m9q4x7k3b8vn5htgpr61z", "art_", "art_short", "ART_2M9Q4X7K3B8VN5HTGPR61Z",
		"art_2m9q4x7k3b8vn5htgpr61zz", "art_2m9q4x7k3b8vn5htgpr61i", "art_../../secrets", "art_2m9q4x7k3b8vn5htgpr#1z"} {
		if got, err := domain.ParseArticleId(bad); !errors.Is(err, domain.ErrInvalidArticleId) {
			t.Errorf("ParseArticleId(%q) = %v,%v want ErrInvalidArticleId", bad, got, err)
		}
	}
}

func TestArticleIdErrorDoesNotEchoInput(t *testing.T) {
	_, err := domain.ParseArticleId("art_secretvaluenobodyshouldseeeee")
	if err == nil {
		t.Fatal("want an error")
	}
	if strings.Contains(err.Error(), "secretvalue") {
		t.Errorf("error %q echoes the input", err)
	}
}

// Primitive obsession: a headline is a bounded, control-free value, not a string.
func TestParseHeadlineBoundsAndCleansliness(t *testing.T) {
	h, err := domain.ParseHeadline("  Tesla opens its Supercharger network in Türkiye  ")
	if err != nil {
		t.Fatalf("ParseHeadline: %v", err)
	}
	if h.String() != "Tesla opens its Supercharger network in Türkiye" {
		t.Errorf("headline not trimmed: %q", h.String())
	}

	cases := map[string]string{
		"empty":        "",
		"only spaces":  "   ",
		"newline":      "Tesla opens\nits network",
		"tab":          "Tesla\topens",
		"nul byte":     "Tesla\x00opens",
		"over maximum": strings.Repeat("a", domain.MaxHeadlineRunes+1),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := domain.ParseHeadline(raw); !errors.Is(err, domain.ErrInvalidHeadline) {
				t.Errorf("ParseHeadline = %v, want ErrInvalidHeadline", err)
			}
		})
	}
	if _, err := domain.ParseHeadline(strings.Repeat("ü", domain.MaxHeadlineRunes)); err != nil {
		t.Errorf("a headline of exactly the maximum in runes was rejected: %v", err)
	}
}

func TestParseBodyBounds(t *testing.T) {
	if _, err := domain.ParseBody("A short body."); err != nil {
		t.Fatalf("ParseBody: %v", err)
	}
	for name, raw := range map[string]string{
		"empty":        "",
		"only spaces":  "  \n ",
		"over maximum": strings.Repeat("a", domain.MaxBodyBytes+1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := domain.ParseBody(raw); !errors.Is(err, domain.ErrInvalidBody) {
				t.Errorf("ParseBody = %v, want ErrInvalidBody", err)
			}
		})
	}
}

func TestParseLocaleIsAnAllowlist(t *testing.T) {
	for _, raw := range []string{"en", "tr"} {
		if _, err := domain.ParseLocale(raw); err != nil {
			t.Errorf("ParseLocale(%q) = %v", raw, err)
		}
	}
	for _, raw := range []string{"", "EN", "en-GB", "de", "*", "en;q=0.9"} {
		if _, err := domain.ParseLocale(raw); !errors.Is(err, domain.ErrInvalidLocale) {
			t.Errorf("ParseLocale(%q) = %v, want ErrInvalidLocale", raw, err)
		}
	}
}

func TestContentHashIsDeterministicAndSeparatesFields(t *testing.T) {
	en := mustLocale(t, "en")
	h1 := domain.ComputeContentHash(mustHeadline(t, "One"), mustBody(t, "Two"), en)
	h2 := domain.ComputeContentHash(mustHeadline(t, "One"), mustBody(t, "Two"), en)
	if h1 != h2 {
		t.Error("the same content hashed to two values")
	}
	if h1.String() == "" || len(h1.String()) != 64 {
		t.Errorf("hash %q is not 64 hex characters", h1.String())
	}

	// "One"+"Two" must not collide with "OneT"+"wo": the field boundary is part
	// of the hashed material, or an approval could be rebound to other content.
	shifted := domain.ComputeContentHash(mustHeadline(t, "OneT"), mustBody(t, "wo"), en)
	if h1 == shifted {
		t.Error("hash does not separate headline from body")
	}
	if h1 == domain.ComputeContentHash(mustHeadline(t, "One"), mustBody(t, "Two"), mustLocale(t, "tr")) {
		t.Error("hash does not include the locale")
	}
}

func TestParseContentHashRejectsAnythingButLowerHex(t *testing.T) {
	valid := domain.ComputeContentHash(mustHeadline(t, "h"), mustBody(t, "b"), mustLocale(t, "en")).String()
	if _, err := domain.ParseContentHash(valid); err != nil {
		t.Fatalf("ParseContentHash(valid) = %v", err)
	}
	for _, bad := range []string{"", strings.ToUpper(valid), valid[:63], valid + "0", strings.Repeat("z", 64)} {
		if _, err := domain.ParseContentHash(bad); !errors.Is(err, domain.ErrInvalidContentHash) {
			t.Errorf("ParseContentHash(%q...) = %v, want ErrInvalidContentHash", bad[:min(8, len(bad))], err)
		}
	}
}

func TestRevisionNumbersStartAtOneAndAdvance(t *testing.T) {
	first := domain.FirstRevision()
	if first.Uint() != 1 {
		t.Errorf("FirstRevision = %d, want 1", first.Uint())
	}
	if next := first.Next(); next.Uint() != 2 {
		t.Errorf("Next = %d, want 2", next.Uint())
	}
	var zero domain.RevisionNumber
	if !zero.IsZero() {
		t.Error("zero revision number does not report IsZero")
	}
}

// Provenance is how "model output is advisory" becomes a type rather than a
// convention: a decision carries a human actor, a proposal may carry a model.
func TestProvenanceDistinguishesHumanFromModel(t *testing.T) {
	human, err := domain.HumanProvenance(mustActor(t, "editor-17"))
	if err != nil {
		t.Fatalf("HumanProvenance: %v", err)
	}
	if !human.IsHuman() || human.IsModel() {
		t.Error("human provenance misreports")
	}

	model, err := domain.ModelProvenance("bedrock", "claude-x", "summarise")
	if err != nil {
		t.Fatalf("ModelProvenance: %v", err)
	}
	if model.IsHuman() || !model.IsModel() {
		t.Error("model provenance misreports")
	}
	if _, err := domain.ModelProvenance("", "claude-x", "summarise"); err == nil {
		t.Error("a model provenance without a provider was accepted")
	}

	service, err := domain.ServiceProvenance(mustActor(t, "svc_content_normalizer"))
	if err != nil {
		t.Fatalf("ServiceProvenance: %v", err)
	}
	if service.IsHuman() || service.IsModel() || !service.IsService() || service.Kind() != domain.ProvenanceService {
		t.Error("service provenance misreports, or reads as a person's or a model's")
	}
	if service.Actor().String() != "svc_content_normalizer" {
		t.Errorf("service provenance names %q", service.Actor())
	}
	if _, err := domain.ServiceProvenance(domain.ActorId{}); err == nil {
		t.Error("a service provenance naming no service was accepted")
	}
}

func TestParseActorIdRejectsEmptyAndOversized(t *testing.T) {
	if _, err := domain.ParseActorId("editor-17"); err != nil {
		t.Fatalf("ParseActorId: %v", err)
	}
	for _, bad := range []string{"", "   ", strings.Repeat("a", 201)} {
		if _, err := domain.ParseActorId(bad); !errors.Is(err, domain.ErrInvalidActor) {
			t.Errorf("ParseActorId = %v, want ErrInvalidActor", err)
		}
	}
}

func TestParseMediaCorrelationIdEnforcesItsGrammar(t *testing.T) {
	if _, err := domain.ParseMediaCorrelationId(coverRaw); err != nil {
		t.Fatalf("ParseMediaCorrelationId: %v", err)
	}
	for _, bad := range []string{"", "mca_", "art_7k3b8vn5htgpr61z2m9q4x", "mca_7k3b8vn5htgpr61z2m9q4"} {
		if _, err := domain.ParseMediaCorrelationId(bad); !errors.Is(err, domain.ErrInvalidCorrelation) {
			t.Errorf("ParseMediaCorrelationId(%q) = %v, want ErrInvalidCorrelation", bad, err)
		}
	}
}

func mustHeadline(t *testing.T, s string) domain.Headline {
	t.Helper()
	h, err := domain.ParseHeadline(s)
	if err != nil {
		t.Fatalf("ParseHeadline(%q): %v", s, err)
	}
	return h
}

func mustBody(t *testing.T, s string) domain.Body {
	t.Helper()
	b, err := domain.ParseBody(s)
	if err != nil {
		t.Fatalf("ParseBody: %v", err)
	}
	return b
}

func mustLocale(t *testing.T, s string) domain.Locale {
	t.Helper()
	l, err := domain.ParseLocale(s)
	if err != nil {
		t.Fatalf("ParseLocale(%q): %v", s, err)
	}
	return l
}

func mustActor(t *testing.T, s string) domain.ActorId {
	t.Helper()
	a, err := domain.ParseActorId(s)
	if err != nil {
		t.Fatalf("ParseActorId(%q): %v", s, err)
	}
	return a
}

// Model provenance lands in the revision item beside a body of up to
// MaxBodyBytes, so each field is bounded in bytes, not only checked for
// presence (ADR-0003 clause 11.2). Multi-byte text counts in bytes.
func TestModelProvenanceFieldsAreBoundedInBytes(t *testing.T) {
	provider := strings.Repeat("p", domain.MaxModelProviderBytes)
	model := strings.Repeat("m", domain.MaxModelNameBytes)
	mode := strings.Repeat("d", domain.MaxModelModeBytes)
	providerOver := strings.Repeat("p", domain.MaxModelProviderBytes+1)
	modelOver := strings.Repeat("m", domain.MaxModelNameBytes+1)
	modeOver := strings.Repeat("d", domain.MaxModelModeBytes+1)
	providerOverInRunes := strings.Repeat("é", domain.MaxModelProviderBytes/2+1)
	modelFarOver := strings.Repeat("m", 10*domain.MaxModelNameBytes)

	if domain.MaxModelProviderBytes != 64 || domain.MaxModelNameBytes != 128 || domain.MaxModelModeBytes != 64 {
		t.Fatal("the model provenance bounds moved; they are fixed before the size fixture that relies on them (P-04)")
	}
	got, err := domain.ModelProvenance(provider, model, mode)
	if err != nil {
		t.Fatalf("provenance at every bound was refused: %v", err)
	}
	if got.Provider() != provider || got.Model() != model || got.Mode() != mode {
		t.Error("provenance at the bound was altered")
	}

	cases := map[string][3]string{
		"provider one byte over":   {providerOver, model, mode},
		"model one byte over":      {provider, modelOver, mode},
		"mode one byte over":       {provider, model, modeOver},
		"provider over in runes":   {providerOverInRunes, model, mode},
		"empty provider":           {"", model, mode},
		"empty model":              {provider, "", mode},
		"empty mode":               {provider, model, ""},
		"model over by far":        {provider, modelFarOver, mode},
		"every field over at once": {providerOver, modelOver, modeOver},
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := domain.ModelProvenance(in[0], in[1], in[2])
			if !errors.Is(err, domain.ErrInvalidActor) {
				t.Fatalf("err = %v, want ErrInvalidActor", err)
			}
			for _, field := range in {
				if len(field) > 8 && strings.Contains(err.Error(), field) {
					t.Error("the error repeats the rejected value")
				}
			}
		})
	}
}
