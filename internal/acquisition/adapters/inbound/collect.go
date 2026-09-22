package inbound

import (
	"net/http"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
)

// The connector routes: validating a source before it is registered, and
// running one collection against a registered one.
//
// Neither has a BOM row. In the target, a collection is FN-WRK-03's work as a
// system principal on a schedule, not an operator's POST; validation is the
// setup step the current platform's operator guide prescribes (NEWS-002) and
// the API catalogue names no operation for it. They are mounted here because
// an operator surface needs them and the use cases exist, and they are marked
// Proposed in the surface document rather than presented as target routes.
//
// Both answer only where a composition root wired a connector. Every
// deployable's default is none, so mounting this handler without one yields
// two routes that refuse — the same shape the platform families use.

// validationRequest previews a source that does not exist yet, so it carries
// the source's particulars rather than a policy id.
type validationRequest struct {
	Endpoint  string `json:"endpoint"`
	Method    string `json:"method"`
	UserAgent string `json:"userAgent"`
	MaxItems  uint32 `json:"maxItems"`
}

// validationResponse is what an operator is shown before they save a source.
// It carries no bodies: a preview that handed a screen the untrusted bytes
// would be the first thing to render them (P-13).
type validationResponse struct {
	Readable  bool                 `json:"readable"`
	ItemCount int                  `json:"itemCount"`
	Warnings  []string             `json:"warnings"`
	Items     []validationItemView `json:"items"`
}

type validationItemView struct {
	SourceItemId string    `json:"sourceItemId"`
	Title        string    `json:"title"`
	Link         string    `json:"link"`
	PublishedAt  time.Time `json:"publishedAt"`
	BodyBytes    int       `json:"bodyBytes"`
}

// collectRequest runs one collection against a registered policy.
type collectRequest struct {
	SourcePolicyId string `json:"sourcePolicyId"`
	RunId          string `json:"runId"`
	BatchLimit     uint32 `json:"batchLimit"`
}

// collectResponse is the run as it ended plus what the connector reported.
// Stored is separate from the run's item count because they answer different
// questions: how many bodies this platform now holds, and how many receipts
// the run carries as evidence.
type collectResponse struct {
	Run      runResponse `json:"run"`
	Stored   int         `json:"stored"`
	Warnings []string    `json:"warnings"`
}

// validateSource reads a source and reports what it found, creating nothing.
// It answers 200 rather than 201 for exactly that reason: there is nothing to
// point a Location at.
func (h *Handler) validateSource(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body validationRequest
	if !h.decode(w, r, &body) {
		return
	}
	result, err := h.svc.ValidateSource(r.Context(), tctx, application.ValidateSourceCommand{
		AssertedTenant: asserted, Endpoint: body.Endpoint, Method: body.Method,
		UserAgent: body.UserAgent, MaxItems: body.MaxItems,
	})
	if err != nil {
		h.respond(w, r, tctx, 0, nil, err, policyResource)
		return
	}
	h.write(w, r, http.StatusOK, toValidationResponse(result))
}

// collect runs one collection and answers the run as it ended.
//
// A run that failed because the source could not be read is still a completed
// request: the platform did what was asked and recorded the outcome. The
// refusal reaches the caller as the error the use case returned, and the run
// it names carries the terminal reason.
func (h *Handler) collect(w http.ResponseWriter, r *http.Request) {
	tctx, asserted, ok := h.contextFor(w, r)
	if !ok {
		return
	}
	var body collectRequest
	if !h.decode(w, r, &body) {
		return
	}
	result, err := h.svc.Collect(r.Context(), tctx, application.CollectCommand{
		AssertedTenant: asserted, SourcePolicyId: body.SourcePolicyId,
		RunId: body.RunId, BatchLimit: body.BatchLimit,
	})
	if err != nil {
		h.respond(w, r, tctx, 0, nil, err, runResource)
		return
	}
	h.write(w, r, http.StatusOK, collectResponse{
		Run: toRunResponse(result.Run), Stored: result.Stored, Warnings: emptyIfNil(result.Warnings),
	})
}

func toValidationResponse(result application.ValidationResult) validationResponse {
	out := validationResponse{
		Readable: result.Readable, ItemCount: result.ItemCount,
		Warnings: emptyIfNil(result.Warnings), Items: []validationItemView{},
	}
	for _, item := range result.Items {
		out.Items = append(out.Items, validationItemView{
			SourceItemId: item.SourceItemId, Title: item.Title, Link: item.Link,
			PublishedAt: item.PublishedAt, BodyBytes: item.BodyBytes,
		})
	}
	return out
}

// emptyIfNil keeps a JSON array an array. A client that reads `warnings` as a
// list should not have to tell a nil from an empty one.
func emptyIfNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
