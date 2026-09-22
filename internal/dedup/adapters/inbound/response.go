package inbound

import (
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
)

// HTTP responses are their own types, separate from the application's results
// and from the domain's aggregates. The wire shape is a contract with every
// client that has already been written against it, so it changes only
// deliberately — a field renamed in a use-case result must not silently rename
// itself in the API.
//
// What is absent is absent from the use-case results too, and is a contract
// question for the context owner (P-14) rather than something the transport
// invents: a run's terminal reason, accepted and updated times and cluster
// ids; a cluster's member revisions, decision time and forming run; a
// proposal's member revisions and proposed and decided times.

// runResponse is one pass. The synchronous route answers only a terminal
// state; FAILED is answered as a refusal and read back through this shape.
type runResponse struct {
	RunId          string `json:"runId"`
	State          string `json:"state"`
	ThresholdBits  int    `json:"thresholdBits"`
	CandidateCount uint32 `json:"candidateCount"`
	ClusterCount   uint32 `json:"clusterCount"`
	DuplicateCount uint32 `json:"duplicateCount"`
}

// clusterResponse is one recorded decision: which articles are one story, and
// which is the one to use.
type clusterResponse struct {
	ClusterId string   `json:"clusterId"`
	PrimaryId string   `json:"primaryId"`
	MemberIds []string `json:"memberIds"`
	Size      int      `json:"size"`
}

type clusterListResponse struct {
	Items      []clusterResponse `json:"items"`
	NextCursor string            `json:"nextCursor,omitempty"`
}

// proposalResponse is a model's suggestion as an editor sees it. The model and
// the state are on it so a reader never mistakes a suggestion for a decision;
// the rationale is model output and is rendered as text, never as markup.
type proposalResponse struct {
	ProposalId string `json:"proposalId"`
	LeftId     string `json:"leftId"`
	RightId    string `json:"rightId"`
	Model      string `json:"model"`
	Rationale  string `json:"rationale"`
	State      string `json:"state"`
	DecidedBy  string `json:"decidedBy"`
}

type proposalListResponse struct {
	Items      []proposalResponse `json:"items"`
	NextCursor string             `json:"nextCursor,omitempty"`
}

func toRunResponse(res application.RunResult) runResponse {
	return runResponse{
		RunId:          res.RunId,
		State:          res.State,
		ThresholdBits:  res.ThresholdBits,
		CandidateCount: res.CandidateCount,
		ClusterCount:   res.ClusterCount,
		DuplicateCount: res.DuplicateCount,
	}
}

func toClusterResponse(item application.ClusterSummary) clusterResponse {
	return clusterResponse{
		ClusterId: item.Id,
		PrimaryId: item.PrimaryId,
		MemberIds: append([]string{}, item.MemberIds...),
		Size:      item.Size,
	}
}

// toClusterListResponse renders a page. An empty page is an empty array, never
// null, so a client's loop over it needs no special case.
func toClusterListResponse(page application.ClusterPage) clusterListResponse {
	out := clusterListResponse{Items: make([]clusterResponse, 0, len(page.Items)), NextCursor: page.NextCursor}
	for _, item := range page.Items {
		out.Items = append(out.Items, toClusterResponse(item))
	}
	return out
}

func toProposalResponse(item application.ProposalSummary) proposalResponse {
	return proposalResponse{
		ProposalId: item.Id,
		LeftId:     item.LeftId,
		RightId:    item.RightId,
		Model:      item.Model,
		Rationale:  item.Rationale,
		State:      item.State,
		DecidedBy:  item.DecidedBy,
	}
}

func toProposalListResponse(page application.ProposalPage) proposalListResponse {
	out := proposalListResponse{Items: make([]proposalResponse, 0, len(page.Items)), NextCursor: page.NextCursor}
	for _, item := range page.Items {
		out.Items = append(out.Items, toProposalResponse(item))
	}
	return out
}
