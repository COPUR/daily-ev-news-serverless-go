package inbound

import (
	"net/http"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// HTTP responses are their own types, separate from the application's results
// and from the domain's aggregates. The wire shape is a contract with every
// client that has already been written against it, so it changes only
// deliberately — a field renamed in a use-case result must not silently rename
// itself in the API.

// policyResponse is what a command about a policy answers: enough to act on,
// never the configuration. There is no read that returns the endpoint, the
// user agent or the robots decision, so a screen states new promises rather
// than editing the current ones.
type policyResponse struct {
	SourcePolicyId string `json:"sourcePolicyId"`
	Key            string `json:"key"`
	Enabled        bool   `json:"enabled"`
	Version        uint64 `json:"version"`
}

// runResponse is the state of one run. TerminalReason is present and empty
// until the run fails, so a client reads one shape throughout.
type runResponse struct {
	RunId          string `json:"runId"`
	SourcePolicyId string `json:"sourcePolicyId"`
	State          string `json:"state"`
	Language       string `json:"language,omitempty"`
	ItemCount      uint32 `json:"itemCount"`
	Version        uint64 `json:"version"`
	TerminalReason string `json:"terminalReason"`
}

// listResponse is one page of the inventory. The cursor is opaque: it goes
// back to the caller verbatim and comes back the same way.
type listResponse struct {
	Items      []summaryResponse `json:"items"`
	NextCursor string            `json:"nextCursor,omitempty"`
}

// summaryResponse deliberately omits the endpoint and the user agent: a
// listing is an inventory, not a way to read every source's configuration.
type summaryResponse struct {
	SourcePolicyId string `json:"sourcePolicyId"`
	Key            string `json:"key"`
	Method         string `json:"method"`
	SourceType     string `json:"sourceType"`
	Language       string `json:"language,omitempty"`
	Enabled        bool   `json:"enabled"`
	IsSubscription bool   `json:"isSubscription"`
	Version        uint64 `json:"version"`
}

// definitionListResponse is one page of the platform catalogue. It is the
// wire shape of both the tenant-side read (`sources.definitions.list`) and
// the platform family (`platform.sources.list`, `PlatformSourcePage` in the
// catalogue), so a client written against one reads the other.
type definitionListResponse struct {
	Items      []definitionResponse `json:"items"`
	NextCursor string               `json:"nextCursor,omitempty"`
}

// definitionResponse carries the endpoint, unlike a policy summary: a
// definition is the platform's published offer and a subscriber is entitled
// to know which host it would be reading. The user agent and the robots
// decision stay the platform's.
type definitionResponse struct {
	DefinitionId string `json:"definitionId"`
	Key          string `json:"key"`
	Method       string `json:"method"`
	Endpoint     string `json:"endpoint"`
	SourceType   string `json:"sourceType"`
	Language     string `json:"language,omitempty"`
	Enabled      bool   `json:"enabled"`
	Version      uint64 `json:"version"`
}

func toDefinitionListResponse(page application.DefinitionPage) definitionListResponse {
	out := definitionListResponse{Items: make([]definitionResponse, 0, len(page.Items)), NextCursor: page.NextCursor}
	for _, item := range page.Items {
		out.Items = append(out.Items, definitionResponse{
			DefinitionId: item.Id, Key: item.Key, Method: item.Method, Endpoint: item.Endpoint,
			SourceType: item.SourceType, Language: item.Language, Enabled: item.Enabled, Version: item.Version,
		})
	}
	return out
}

func toPolicyResponse(res application.PolicyResult) policyResponse {
	return policyResponse{SourcePolicyId: res.SourcePolicyId, Key: res.Key, Enabled: res.Enabled, Version: res.Version}
}

func toRunResponse(res application.RunResult) runResponse {
	return runResponse{
		RunId: res.RunId, SourcePolicyId: res.SourcePolicyId, State: res.State, Language: res.Language,
		ItemCount: res.ItemCount, Version: res.Version, TerminalReason: res.TerminalReason,
	}
}

func toListResponse(page application.PolicyPage) listResponse {
	out := listResponse{Items: make([]summaryResponse, 0, len(page.Items)), NextCursor: page.NextCursor}
	for _, item := range page.Items {
		out.Items = append(out.Items, summaryResponse{
			SourcePolicyId: item.Id, Key: item.Key, Method: item.Method, SourceType: item.SourceType, Language: item.Language,
			Enabled: item.Enabled, IsSubscription: item.IsSubscription, Version: item.Version,
		})
	}
	return out
}

// respondPolicy maps a policy command's result, or the error that replaced it.
func (h *Handler) respondPolicy(w http.ResponseWriter, r *http.Request, tctx sk.TenantContext, status int, res application.PolicyResult, err error, which resource) {
	if err != nil {
		h.respond(w, r, tctx, status, nil, err, which)
		return
	}
	h.write(w, r, status, toPolicyResponse(res))
}

// respondRun maps a run command's result, or the error that replaced it.
func (h *Handler) respondRun(w http.ResponseWriter, r *http.Request, tctx sk.TenantContext, status int, res application.RunResult, err error, which resource) {
	if err != nil {
		h.respond(w, r, tctx, status, nil, err, which)
		return
	}
	h.write(w, r, status, toRunResponse(res))
}
