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
	// Locale is the language the source declared, a BCP 47 tag, carried so
	// a consumer can normalize items that do not state their own (ADR-0035).
	// Absent when the source declared none; an additive field, so the
	// contract stays v1.
	Locale string `json:"locale,omitempty"`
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

// DedupRunCompletedV1 is EVT-DED-001: one duplicate-resolution pass finished.
//
// It carries counts and the threshold, not membership. A consumer that needs to
// know which articles were merged reads the clusters the run recorded; putting
// the membership on the bus would make an unbounded payload out of a fact whose
// purpose is to say that a decision exists. The threshold is here because a
// cluster is only reproducible alongside the policy that produced it.
type DedupRunCompletedV1 struct {
	RunId          string `json:"runId"`
	ThresholdBits  int    `json:"thresholdBits"`
	CandidateCount uint32 `json:"candidateCount"`
	ClusterCount   uint32 `json:"clusterCount"`
	DuplicateCount uint32 `json:"duplicateCount"`
	Outcome        string `json:"outcome"`
	TerminalReason string `json:"terminalReason,omitempty"`
}

// NewsletterVersionCreatedV1 is EVT-NWS-001: a new immutable version of a
// tenant's newsletter exists.
//
// It carries the version's identity, its content hash and who produced it,
// never the body. A consumer that needs the body reads the version; putting it
// on the bus would make an unbounded payload out of a fact whose purpose is to
// say that a version exists. Whether a model produced it is on the fact because
// a downstream reader should not have to look that up to know.
type NewsletterVersionCreatedV1 struct {
	NewsletterId string `json:"newsletterId"`
	Version      uint64 `json:"version"`
	ContentHash  string `json:"contentHash"`
	ItemCount    int    `json:"itemCount"`
	Actor        string `json:"actor"`
	Model        string `json:"model,omitempty"`
	ByModel      bool   `json:"byModel"`
	DerivedFrom  uint64 `json:"derivedFrom,omitempty"`
}

// PipelineRunProgressedV1 is EVT-WFL-001: a pipeline run moved.
//
// It names both stages rather than only the current one, because a consumer
// otherwise cannot tell a retry from an advance, and those mean opposite things
// to anyone watching a queue.
type PipelineRunProgressedV1 struct {
	RunId   string `json:"runId"`
	From    string `json:"from"`
	To      string `json:"to"`
	State   string `json:"state"`
	Attempt uint32 `json:"attempt"`
	Retry   bool   `json:"retry"`
}

// PipelineRunTerminatedV1 is EVT-WFL-002: a pipeline run ended, and how.
//
// Completed, failed and abandoned are three different outcomes and this keeps
// them apart. A run someone stopped on purpose is not an incident, and
// reporting it as one teaches an operations team to ignore the alert that
// matters.
type PipelineRunTerminatedV1 struct {
	RunId     string `json:"runId"`
	Outcome   string `json:"outcome"`
	LastStage string `json:"lastStage"`
	Reason    string `json:"reason,omitempty"`
	EndedBy   string `json:"endedBy,omitempty"`
}

// CatalogImportActivatedV1 is EVT-CAT-001: this import is now what a tenant's
// catalogue says.
//
// It carries counts and the version it replaced, never the products. Putting a
// whole catalogue on the bus would make an unbounded payload out of a fact
// whose purpose is to say that the catalogue changed; a consumer that needs the
// products reads them.
//
// Rollback distinguishes restoring an earlier version from promoting a new one.
// The two mean opposite things to anyone watching, and a consumer that could
// not tell them apart would treat a recovery as a release.
type CatalogImportActivatedV1 struct {
	ImportId     string `json:"importId"`
	Vendor       string `json:"vendor,omitempty"`
	ProductCount int    `json:"productCount"`
	SourceHash   string `json:"sourceHash,omitempty"`
	Replaced     string `json:"replaced,omitempty"`
	ActivatedBy  string `json:"activatedBy"`
	Rollback     bool   `json:"rollback"`
}
