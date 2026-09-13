package inbound

import (
	"net/http"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
)

// HTTP responses are their own types, separate from the application's results
// and from the domain's aggregates. The wire shape is a contract with every
// client that has already been written against it, so it changes only
// deliberately — a field renamed in a use-case result must not silently rename
// itself in the API.

type articleResponse struct {
	ArticleId       string `json:"articleId"`
	State           string `json:"state"`
	Version         uint64 `json:"version"`
	CurrentRevision uint64 `json:"currentRevision"`
	ContentHash     string `json:"contentHash"`
}

type articleViewResponse struct {
	articleResponse
	Headline      string     `json:"headline"`
	Body          string     `json:"body"`
	Locale        string     `json:"locale"`
	RevisionCount int        `json:"revisionCount"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
	Approved      bool       `json:"approved"`
	ApprovedAt    *time.Time `json:"approvedAt,omitempty"`
	Published     bool       `json:"published"`
	PublishedAt   *time.Time `json:"publishedAt,omitempty"`
	CoverAsset    string     `json:"coverAsset,omitempty"`
}

func toArticleResponse(res application.ArticleResult) articleResponse {
	return articleResponse{
		ArticleId:       res.ArticleId,
		State:           res.State,
		Version:         res.Version,
		CurrentRevision: res.CurrentRevision,
		ContentHash:     res.ContentHash,
	}
}

func toArticleViewResponse(view application.ArticleView) articleViewResponse {
	out := articleViewResponse{
		articleResponse: toArticleResponse(view.ArticleResult),
		Headline:        view.Headline,
		Body:            view.Body,
		Locale:          view.Locale,
		RevisionCount:   view.RevisionCount,
		CreatedAt:       view.CreatedAt,
		UpdatedAt:       view.UpdatedAt,
		Approved:        view.Approved,
		Published:       view.Published,
		CoverAsset:      view.CoverAsset,
	}
	if view.Approved {
		at := view.ApprovedAt
		out.ApprovedAt = &at
	}
	if view.Published {
		at := view.PublishedAt
		out.PublishedAt = &at
	}
	return out
}

// respondArticle maps a command result, or the error that replaced it.
func (h *Handler) respondArticle(w http.ResponseWriter, r *http.Request, status int, res application.ArticleResult, err error) {
	if err != nil {
		h.respond(w, r, status, nil, err)
		return
	}
	h.write(w, r, status, toArticleResponse(res))
}
