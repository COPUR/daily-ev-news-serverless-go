package events

import "time"

// RawItemAcceptedV1 is EVT-ACQ-001: Acquisition accepted one raw item.
// Object references are hash-bound provenance, never storage keys.
type RawItemAcceptedV1 struct {
	RawItemId      string    `json:"rawItemId"`
	RunId          string    `json:"runId"`
	SourcePolicyId string    `json:"sourcePolicyId"`
	SourceItemId   string    `json:"sourceItemId"`
	ContentHash    string    `json:"contentHash"`
	ObjectClass    string    `json:"objectClass"`
	FetchedAt      time.Time `json:"fetchedAt"`
}

// AcquisitionRunCompletedV1 is EVT-ACQ-002.
type AcquisitionRunCompletedV1 struct {
	RunId          string `json:"runId"`
	SourcePolicyId string `json:"sourcePolicyId"`
	PolicyVersion  uint64 `json:"policyVersion"`
	ItemCount      uint32 `json:"itemCount"`
	Outcome        string `json:"outcome"`
	TerminalReason string `json:"terminalReason,omitempty"`
}

// ArticleNormalizedV1 is EVT-CNT-001.
type ArticleNormalizedV1 struct {
	ArticleId      string `json:"articleId"`
	Revision       uint64 `json:"revision"`
	RawItemId      string `json:"rawItemId"`
	SourceHash     string `json:"sourceHash"`
	NormalizedHash string `json:"normalizedHash"`
	Locale         string `json:"locale"`
}

// ArticleReviewStateChangedV1 is EVT-CNT-002.
type ArticleReviewStateChangedV1 struct {
	ArticleId string `json:"articleId"`
	Revision  uint64 `json:"revision"`
	From      string `json:"from"`
	To        string `json:"to"`
	Reason    string `json:"reason,omitempty"`
}
