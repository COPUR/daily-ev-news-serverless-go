package inbound

import (
	"net/http"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/application"
)

// HTTP responses are their own types, separate from the application's results
// and from the domain's aggregates. The wire shape is a contract with every
// client that has already been written against it, so it changes only
// deliberately — a field renamed in a use-case result must not silently rename
// itself in the API.
//
// What is absent is absent from the use-case results too, and is a contract
// question for the context owner (P-14) rather than something the transport
// invents: a run's started and updated times, and its attempts at stages other
// than the current one.

// runResponse is one run as a caller sees it after acting on it or reading it.
// Every field is always present, so the shape a client decodes is the same on
// every route: reason and endedBy are empty strings until something sets them,
// and reused is false on every route but runs.start.
type runResponse struct {
	RunId          string `json:"runId"`
	IdempotencyKey string `json:"idempotencyKey"`
	State          string `json:"state"`
	Stage          string `json:"stage"`
	Attempts       uint32 `json:"attempts"`
	NeedsAPerson   bool   `json:"needsAPerson"`
	Version        uint64 `json:"version"`
	Reason         string `json:"reason"`
	EndedBy        string `json:"endedBy"`
	Reused         bool   `json:"reused"`
}

// runSummaryResponse is one line of a listing: where a run is and whether anyone
// needs to do anything about it.
type runSummaryResponse struct {
	RunId          string `json:"runId"`
	IdempotencyKey string `json:"idempotencyKey"`
	State          string `json:"state"`
	Stage          string `json:"stage"`
	Attempts       uint32 `json:"attempts"`
	NeedsAPerson   bool   `json:"needsAPerson"`
	Version        uint64 `json:"version"`
}

// runListResponse is one page. The cursor is the sealed token (DKP-17), never
// the store's sort key; a client passes it back verbatim. It is absent on the
// last page.
type runListResponse struct {
	Items      []runSummaryResponse `json:"items"`
	NextCursor string               `json:"nextCursor,omitempty"`
}

func toRunResponse(res application.RunResult) runResponse {
	return runResponse{
		RunId:          res.RunId,
		IdempotencyKey: res.IdempotencyKey,
		State:          res.State,
		Stage:          res.Stage,
		Attempts:       res.Attempts,
		NeedsAPerson:   res.NeedsAPerson,
		Version:        res.Version,
		Reason:         res.Reason,
		EndedBy:        res.EndedBy,
		Reused:         res.Reused,
	}
}

func toRunSummaryResponse(item application.RunSummary) runSummaryResponse {
	return runSummaryResponse{
		RunId:          item.RunId,
		IdempotencyKey: item.IdempotencyKey,
		State:          item.State,
		Stage:          item.Stage,
		Attempts:       item.Attempts,
		NeedsAPerson:   item.NeedsAPerson,
		Version:        item.Version,
	}
}

// toRunListResponse renders a page. An empty page is an empty array, never
// null, so a client's loop over it needs no special case. nextCursor is the
// sealed token, never the store's cursor.
func toRunListResponse(page application.RunPage, nextCursor string) runListResponse {
	out := runListResponse{Items: make([]runSummaryResponse, 0, len(page.Items)), NextCursor: nextCursor}
	for _, item := range page.Items {
		out.Items = append(out.Items, toRunSummaryResponse(item))
	}
	return out
}

// respondRun maps a command or read result, or the error that replaced it.
func (h *Handler) respondRun(w http.ResponseWriter, r *http.Request, tctx sk.TenantContext, status int, res application.RunResult, err error) {
	if err != nil {
		h.refuseFor(w, r, tctx, err)
		return
	}
	h.write(w, r, status, toRunResponse(res))
}
