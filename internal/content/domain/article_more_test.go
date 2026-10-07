package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

func TestRejectReturnsAnArticleToDraft(t *testing.T) {
	h := newHarness(t)
	a := h.article
	if _, err := a.SubmitForReview(h.actor, a.Version(), h.tick()); err != nil {
		t.Fatalf("SubmitForReview: %v", err)
	}
	events, err := a.Reject(h.actor, "needs a second source", a.Version(), h.tick())
	if err != nil {
		t.Fatalf("Reject: %v", err)
	}
	assertEvents(t, events, "content.article.rejected.v1")
	if a.State() != domain.StateDraft {
		t.Errorf("state = %s, want DRAFT", a.State())
	}
	rejected, ok := events[0].(domain.ArticleRejected)
	if !ok {
		t.Fatalf("event type %T", events[0])
	}
	if rejected.Reason != "needs a second source" || rejected.Actor != h.actor {
		t.Errorf("rejection did not record who decided and why: %+v", rejected)
	}
}

// Every command names the human who ran it.
func TestCommandsRequireANamedActor(t *testing.T) {
	var anonymous domain.ActorId

	t.Run("SubmitForReview", func(t *testing.T) {
		h := newHarness(t)
		if _, err := h.article.SubmitForReview(anonymous, h.article.Version(), h.tick()); !errors.Is(err, domain.ErrInvalidActor) {
			t.Errorf("err = %v, want ErrInvalidActor", err)
		}
	})
	t.Run("Archive", func(t *testing.T) {
		h := newHarness(t)
		if _, err := h.article.Archive(anonymous, h.article.Version(), h.tick()); !errors.Is(err, domain.ErrInvalidActor) {
			t.Errorf("err = %v, want ErrInvalidActor", err)
		}
	})
	t.Run("Reject", func(t *testing.T) {
		h := newHarness(t)
		if _, err := h.article.SubmitForReview(h.actor, h.article.Version(), h.tick()); err != nil {
			t.Fatal(err)
		}
		if _, err := h.article.Reject(anonymous, "", h.article.Version(), h.tick()); !errors.Is(err, domain.ErrInvalidActor) {
			t.Errorf("err = %v, want ErrInvalidActor", err)
		}
	})
	t.Run("Approve", func(t *testing.T) {
		h := newHarness(t)
		if _, err := h.article.SubmitForReview(h.actor, h.article.Version(), h.tick()); err != nil {
			t.Fatal(err)
		}
		rev := h.article.CurrentRevision()
		if _, err := h.article.Approve(anonymous, rev.Number(), rev.ContentHash(), h.cover, h.article.Version(), h.tick()); !errors.Is(err, domain.ErrInvalidActor) {
			t.Errorf("err = %v, want ErrInvalidActor", err)
		}
	})
	t.Run("WithdrawApproval", func(t *testing.T) {
		h := newHarness(t)
		h.toApproved()
		if _, err := h.article.WithdrawApproval(anonymous, h.article.Version(), h.tick()); !errors.Is(err, domain.ErrInvalidActor) {
			t.Errorf("err = %v, want ErrInvalidActor", err)
		}
	})
	t.Run("Publish", func(t *testing.T) {
		h := newHarness(t)
		h.toApproved()
		if _, err := h.article.Publish(anonymous, h.tick(), h.article.Version(), h.tick()); !errors.Is(err, domain.ErrInvalidActor) {
			t.Errorf("err = %v, want ErrInvalidActor", err)
		}
	})
}

func TestDraftArticleValidatesItsInputs(t *testing.T) {
	scope := newHarness(t).scope
	prov, _ := domain.HumanProvenance(mustActor(t, "editor-17"))
	id := mustArticleId(t)
	head := mustHeadline(t, "h")
	body := mustBody(t, "b")
	loc := mustLocale(t, "en")

	if _, _, err := domain.DraftArticle(scope, domain.ArticleId{}, head, body, loc, prov, t0); !errors.Is(err, domain.ErrInvalidArticleId) {
		t.Errorf("missing id = %v, want ErrInvalidArticleId", err)
	}
	if _, _, err := domain.DraftArticle(scope, id, domain.Headline{}, body, loc, prov, t0); !errors.Is(err, domain.ErrInvalidHeadline) {
		t.Errorf("missing headline = %v, want ErrInvalidHeadline", err)
	}
	if _, _, err := domain.DraftArticle(scope, id, head, body, loc, domain.Provenance{}, t0); !errors.Is(err, domain.ErrInvalidActor) {
		t.Errorf("missing provenance = %v, want ErrInvalidActor", err)
	}
}

func TestReviseValidatesItsInputs(t *testing.T) {
	h := newHarness(t)
	a := h.article
	prov, _ := domain.HumanProvenance(h.actor)
	if _, err := a.Revise(domain.Headline{}, mustBody(t, "b"), mustLocale(t, "en"), prov, a.Version(), h.tick()); !errors.Is(err, domain.ErrInvalidHeadline) {
		t.Errorf("err = %v, want ErrInvalidHeadline", err)
	}
	if _, err := a.Revise(mustHeadline(t, "h"), mustBody(t, "b"), mustLocale(t, "en"), domain.Provenance{}, a.Version(), h.tick()); !errors.Is(err, domain.ErrInvalidActor) {
		t.Errorf("err = %v, want ErrInvalidActor", err)
	}
	if _, err := a.ProposeEnrichment(domain.Provenance{}, "x", a.Version(), h.tick()); !errors.Is(err, domain.ErrInvalidActor) {
		t.Errorf("err = %v, want ErrInvalidActor", err)
	}
}

func TestRehydrateArticleRebuildsAndValidates(t *testing.T) {
	h := newHarness(t)
	h.toApproved()
	src := h.article
	approval, _ := src.Approval()

	got, err := domain.RehydrateArticle(src.Scope(), src.Id(), src.State(), src.Version(), src.Revisions(), &approval, nil, src.CreatedAt(), src.UpdatedAt())
	if err != nil {
		t.Fatalf("RehydrateArticle: %v", err)
	}
	if got.State() != src.State() || got.Version() != src.Version() || got.CurrentRevision().ContentHash() != src.CurrentRevision().ContentHash() {
		t.Error("rehydrated article does not match the source")
	}
	if !got.CreatedAt().Equal(src.CreatedAt()) || !got.UpdatedAt().Equal(src.UpdatedAt()) {
		t.Error("timestamps were not preserved")
	}

	revs := src.Revisions()
	cases := []struct {
		name string
		call func() (*domain.Article, error)
		want error
	}{
		{"unusable scope", func() (*domain.Article, error) {
			return domain.RehydrateArticle(sk.DataScope{}, src.Id(), src.State(), src.Version(), revs, nil, nil, t0, t0)
		}, domain.ErrInvalidScope},
		{"missing id", func() (*domain.Article, error) {
			return domain.RehydrateArticle(src.Scope(), domain.ArticleId{}, src.State(), src.Version(), revs, nil, nil, t0, t0)
		}, domain.ErrInvalidArticleId},
		{"unknown state", func() (*domain.Article, error) {
			return domain.RehydrateArticle(src.Scope(), src.Id(), domain.EditorialState("LIVE"), src.Version(), revs, nil, nil, t0, t0)
		}, domain.ErrUnknownState},
		{"zero version", func() (*domain.Article, error) {
			return domain.RehydrateArticle(src.Scope(), src.Id(), src.State(), 0, revs, nil, nil, t0, t0)
		}, domain.ErrVersionConflict},
		{"no revisions", func() (*domain.Article, error) {
			return domain.RehydrateArticle(src.Scope(), src.Id(), src.State(), src.Version(), nil, nil, nil, t0, t0)
		}, domain.ErrRevisionMismatch},
		{"published without a publication record", func() (*domain.Article, error) {
			return domain.RehydrateArticle(src.Scope(), src.Id(), domain.StatePublished, src.Version(), revs, &approval, nil, t0, t0)
		}, domain.ErrApprovalRequired},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.call(); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

// Storage that has been corrupted or hand-edited cannot produce an article with
// a gap in its revision history.
func TestRehydrateArticleRefusesADiscontinuousHistory(t *testing.T) {
	h := newHarness(t)
	src := h.article
	prov, _ := domain.HumanProvenance(h.actor)
	if _, err := src.Revise(mustHeadline(t, "second"), mustBody(t, "second"), mustLocale(t, "en"), prov, src.Version(), h.tick()); err != nil {
		t.Fatal(err)
	}
	revs := src.Revisions()
	gapped := []domain.Revision{revs[1]} // starts at revision 2

	if _, err := domain.RehydrateArticle(src.Scope(), src.Id(), src.State(), src.Version(), gapped, nil, nil, t0, t0); !errors.Is(err, domain.ErrRevisionMismatch) {
		t.Fatalf("err = %v, want ErrRevisionMismatch", err)
	}
}

// Reachable only from storage: an APPROVED article whose approval is gone.
func TestPublishWithoutALiveApprovalIsRefused(t *testing.T) {
	h := newHarness(t)
	src := h.article
	broken, err := domain.RehydrateArticle(src.Scope(), src.Id(), domain.StateApproved, src.Version(), src.Revisions(), nil, nil, t0, t0)
	if err != nil {
		t.Fatalf("RehydrateArticle: %v", err)
	}
	if _, err := broken.Publish(h.actor, h.tick(), broken.Version(), h.tick()); !errors.Is(err, domain.ErrApprovalRequired) {
		t.Fatalf("err = %v, want ErrApprovalRequired", err)
	}
}

func TestRevisionAndVariantAccessorsRoundTrip(t *testing.T) {
	h := newHarness(t)
	a := h.article
	rev := a.CurrentRevision()

	if rev.Headline().String() != "Charging corridor opens" {
		t.Errorf("Headline = %q", rev.Headline().String())
	}
	if rev.Body().String() != "The corridor spans four provinces." {
		t.Errorf("Body = %q", rev.Body().String())
	}
	if rev.Locale().String() != "en" {
		t.Errorf("Locale = %q", rev.Locale().String())
	}
	if rev.CreatedAt().IsZero() || a.CreatedAt().IsZero() || a.UpdatedAt().IsZero() {
		t.Error("timestamps are zero")
	}
	if rev.Provenance().Kind() != domain.ProvenanceHuman || rev.Provenance().Actor() != h.actor {
		t.Error("revision provenance is wrong")
	}

	model, _ := domain.ModelProvenance("bedrock", "claude-x", "translate")
	if model.Provider() != "bedrock" || model.Model() != "claude-x" || model.Mode() != "translate" {
		t.Error("model provenance accessors are wrong")
	}

	v, err := domain.NewVariant(h.scope, a.Id(), rev.Number(), rev.ContentHash(), mustLocale(t, "tr"),
		mustHeadline(t, "Başlık"), mustBody(t, "Gövde."), model, h.tick())
	if err != nil {
		t.Fatalf("NewVariant: %v", err)
	}
	if !v.Scope().Equal(h.scope) || v.ArticleId() != a.Id() || v.Locale().String() != "tr" {
		t.Error("variant identity accessors are wrong")
	}
	if v.Headline().String() != "Başlık" || v.Body().String() != "Gövde." || !v.Provenance().IsModel() || v.CreatedAt().IsZero() {
		t.Error("variant content accessors are wrong")
	}
}

func TestNewVariantValidatesEveryBinding(t *testing.T) {
	h := newHarness(t)
	a := h.article
	rev := a.CurrentRevision()
	model, _ := domain.ModelProvenance("bedrock", "claude-x", "translate")
	tr := mustLocale(t, "tr")
	head := mustHeadline(t, "h")
	body := mustBody(t, "b")

	cases := map[string]struct {
		call func() (domain.Variant, error)
		want error
	}{
		"no article": {func() (domain.Variant, error) {
			return domain.NewVariant(h.scope, domain.ArticleId{}, rev.Number(), rev.ContentHash(), tr, head, body, model, t0)
		}, domain.ErrInvalidArticleId},
		"no hash": {func() (domain.Variant, error) {
			return domain.NewVariant(h.scope, a.Id(), rev.Number(), domain.ContentHash{}, tr, head, body, model, t0)
		}, domain.ErrInvalidContentHash},
		"no locale": {func() (domain.Variant, error) {
			return domain.NewVariant(h.scope, a.Id(), rev.Number(), rev.ContentHash(), domain.Locale{}, head, body, model, t0)
		}, domain.ErrInvalidLocale},
		"no headline": {func() (domain.Variant, error) {
			return domain.NewVariant(h.scope, a.Id(), rev.Number(), rev.ContentHash(), tr, domain.Headline{}, body, model, t0)
		}, domain.ErrInvalidHeadline},
		"no provenance": {func() (domain.Variant, error) {
			return domain.NewVariant(h.scope, a.Id(), rev.Number(), rev.ContentHash(), tr, head, body, domain.Provenance{}, t0)
		}, domain.ErrInvalidActor},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := tc.call(); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestParseRevisionNumber(t *testing.T) {
	r, err := domain.ParseRevisionNumber(4)
	if err != nil || r.Uint() != 4 {
		t.Fatalf("ParseRevisionNumber(4) = %v, %v", r, err)
	}
	if _, err := domain.ParseRevisionNumber(0); !errors.Is(err, domain.ErrRevisionMismatch) {
		t.Errorf("ParseRevisionNumber(0) = %v, want ErrRevisionMismatch", err)
	}
}

func TestStateAndActionRender(t *testing.T) {
	if domain.StateUnderReview.String() != "UNDER_REVIEW" {
		t.Error("EditorialState.String is wrong")
	}
	action, ok := domain.Transition(domain.StateApproved, domain.StatePublished)
	if !ok || action.String() != "publish" {
		t.Errorf("action = %q ok = %v", action, ok)
	}
}

func TestErrorRendersWithAndWithoutDetail(t *testing.T) {
	if got := domain.ErrIllegalTransition.Error(); got != "editorial_illegal_transition" {
		t.Errorf("bare sentinel renders as %q", got)
	}
	err := domain.CheckTransition(domain.StateArchived, domain.StateDraft)
	if got := err.Error(); got == "editorial_illegal_transition" {
		t.Error("a detailed error rendered without its detail")
	}
}

func TestHumanProvenanceRequiresAnActor(t *testing.T) {
	if _, err := domain.HumanProvenance(domain.ActorId{}); !errors.Is(err, domain.ErrInvalidActor) {
		t.Errorf("err = %v, want ErrInvalidActor", err)
	}
}

// DKP-10 fixed MaxProposalBytes at 32,768 before the outbox size fixture that
// relies on it (P-04). The bound is inclusive; one byte more, an empty
// proposal and invalid UTF-8 are refused, and a refusal changes nothing.
func TestEnrichmentProposalsAreBoundedInBytes(t *testing.T) {
	if domain.MaxProposalBytes != 32_768 {
		t.Fatalf("MaxProposalBytes is %d; changing it is a clause 7 budget question", domain.MaxProposalBytes)
	}
	model, err := domain.ModelProvenance("bedrock", "claude-x", "summarise")
	if err != nil {
		t.Fatal(err)
	}
	for name, proposal := range map[string]string{
		"empty":                     "",
		"white space":               " \n\t ",
		"one too many":              strings.Repeat("p", domain.MaxProposalBytes+1),
		"invalid":                   "a\xffb",
		"multi-byte over the bound": strings.Repeat("é", domain.MaxProposalBytes/2) + "x",
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			before := h.article.Version()
			_, err := h.article.ProposeEnrichment(model, proposal, before, h.tick())
			if !errors.Is(err, domain.ErrInvalidProposal) {
				t.Fatalf("err = %v, want ErrInvalidProposal", err)
			}
			if h.article.Version() != before {
				t.Fatal("a refused proposal moved the version")
			}
			if strings.Contains(err.Error(), proposal) && proposal != "" {
				t.Fatal("the refusal repeats the model output")
			}
		})
	}
	h := newHarness(t)
	events, err := h.article.ProposeEnrichment(model, strings.Repeat("p", domain.MaxProposalBytes), h.article.Version(), h.tick())
	if err != nil {
		t.Fatalf("a proposal at the bound was refused: %v", err)
	}
	proposed, ok := events[0].(domain.EnrichmentProposed)
	if !ok || len(proposed.Proposal) != domain.MaxProposalBytes {
		t.Fatalf("the proposal at the bound was not recorded whole: %T", events[0])
	}
}
