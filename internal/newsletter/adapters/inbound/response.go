package inbound

import (
	"net/http"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/application"
)

// HTTP responses are their own types, separate from the application's results
// and from the domain's aggregates. The wire shape is a contract with every
// client that has already been written against it, so it changes only
// deliberately — a field renamed in a use-case result must not silently rename
// itself in the API.
//
// What the aggregate holds but no result exposes — createdAt, updatedAt,
// approvedAt, sentAt — is absent here as well; surfacing it is a contract
// question for the context owner, not a mapping this file may invent.

// documentResponse answers every command and the single-document read.
// approvedVersion is 0 and approvedBy empty when no approval binds; version is
// the optimistic-concurrency version the next command must carry.
type documentResponse struct {
	NewsletterId    string `json:"newsletterId"`
	Title           string `json:"title"`
	State           string `json:"state"`
	LatestVersion   uint64 `json:"latestVersion"`
	LatestHash      string `json:"latestHash"`
	VersionCount    int    `json:"versionCount"`
	ApprovedVersion uint64 `json:"approvedVersion"`
	ApprovedBy      string `json:"approvedBy"`
	Version         uint64 `json:"version"`
}

type itemResponse struct {
	ArticleId string `json:"articleId"`
	Revision  uint64 `json:"revision"`
}

// versionResponse answers the single-version read. It is the only answer that
// carries a body and the only one that exposes byModel: an approver sees what
// a machine wrote before approving it, not afterwards. model is empty when a
// person wrote the version; derivedFrom is 0 unless it is a rollback.
type versionResponse struct {
	Number      uint64         `json:"number"`
	ContentHash string         `json:"contentHash"`
	Items       []itemResponse `json:"items"`
	Actor       string         `json:"actor"`
	Model       string         `json:"model"`
	ByModel     bool           `json:"byModel"`
	DerivedFrom uint64         `json:"derivedFrom"`
	Body        string         `json:"body"`
}

// summaryResponse is one row of a listing: no body, no items, no timestamps.
// A listing is an index, not a way to read every issue.
type summaryResponse struct {
	NewsletterId  string `json:"newsletterId"`
	Title         string `json:"title"`
	State         string `json:"state"`
	LatestVersion uint64 `json:"latestVersion"`
	VersionCount  int    `json:"versionCount"`
	ApprovedBy    string `json:"approvedBy"`
	Version       uint64 `json:"version"`
}

type listResponse struct {
	Items      []summaryResponse `json:"items"`
	NextCursor string            `json:"nextCursor,omitempty"`
}

func toDocumentResponse(res application.DocumentResult) documentResponse {
	return documentResponse{
		NewsletterId:    res.Id,
		Title:           res.Title,
		State:           res.State,
		LatestVersion:   res.LatestVersion,
		LatestHash:      res.LatestHash,
		VersionCount:    res.VersionCount,
		ApprovedVersion: res.ApprovedVersion,
		ApprovedBy:      res.ApprovedBy,
		Version:         res.Version,
	}
}

func toVersionResponse(res application.VersionResult, body []byte) versionResponse {
	items := make([]itemResponse, 0, len(res.Items))
	for _, item := range res.Items {
		items = append(items, itemResponse{ArticleId: item.ArticleId, Revision: item.Revision})
	}
	return versionResponse{
		Number:      res.Number,
		ContentHash: res.Hash,
		Items:       items,
		Actor:       res.Actor,
		Model:       res.Model,
		ByModel:     res.ByModel,
		DerivedFrom: res.DerivedFrom,
		Body:        string(body),
	}
}

func toListResponse(page application.DocumentPage) listResponse {
	out := listResponse{Items: make([]summaryResponse, 0, len(page.Items)), NextCursor: page.NextCursor}
	for _, item := range page.Items {
		out.Items = append(out.Items, summaryResponse{
			NewsletterId: item.Id, Title: item.Title, State: item.State,
			LatestVersion: item.LatestVersion, VersionCount: item.VersionCount,
			ApprovedBy: item.ApprovedBy, Version: item.Version,
		})
	}
	return out
}

// respondDocument maps a command or read result, or the error that replaced it.
func (h *Handler) respondDocument(w http.ResponseWriter, r *http.Request, status int, res application.DocumentResult, err error) {
	if err != nil {
		h.respond(w, r, status, nil, err)
		return
	}
	h.write(w, r, status, toDocumentResponse(res))
}
