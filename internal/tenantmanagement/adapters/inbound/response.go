package inbound

import (
	"sort"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// HTTP responses are their own types, separate from the kernel's decision.
// Each is a contract with a client already written against it, so it changes
// only deliberately.

// selectionResponse is what a browser receives from a tenant selection
// (BOM FN-API-10, session.tenant.select). It withholds what a browser has no
// use for and must not learn to rely on: the epochs and the placement are
// routing and fencing metadata for the contexts that act on the decision,
// and the nonce is the request's. Whether the selection was admitted is the
// status code.
type selectionResponse struct {
	TenantId           string    `json:"tenantId"`
	Subject            string    `json:"subject"`
	Lifecycle          string    `json:"lifecycle"`
	MembershipVersion  uint64    `json:"membershipVersion"`
	EntitlementVersion uint64    `json:"entitlementVersion"`
	DecidedAt          time.Time `json:"decidedAt"`
	Grants             []string  `json:"grants"`
}

// decisionResponse is contracts/tenant-admission.v1.json, field for field. A
// consumer decodes it strictly, so a field added here without a v2 breaks
// every consumer at once — which is the point of the closed contract.
type decisionResponse struct {
	Admitted           bool           `json:"admitted"`
	TenantId           string         `json:"tenantId"`
	Subject            string         `json:"subject"`
	MembershipVersion  uint64         `json:"membershipVersion"`
	EntitlementVersion uint64         `json:"entitlementVersion"`
	Lifecycle          string         `json:"lifecycle"`
	Epochs             epochsResponse `json:"epochs"`
	Placement          string         `json:"placement"`
	DecidedAt          string         `json:"decidedAt"`
	Grants             []string       `json:"grants"`
}

type epochsResponse struct {
	Lifecycle uint64 `json:"lifecycle"`
	Authority uint64 `json:"authority"`
	Placement uint64 `json:"placement"`
	Recovery  uint64 `json:"recovery"`
}

// grantNames renders a grant set in a stable order, so two selections of the
// same membership answer byte for byte the same.
func grantNames(set sk.GrantSet) []string {
	grants := set.Grants()
	out := make([]string, 0, len(grants))
	for _, g := range grants {
		out = append(out, string(g))
	}
	sort.Strings(out)
	return out
}

func toSelectionResponse(d sk.AdmissionDecision) selectionResponse {
	return selectionResponse{
		TenantId:           d.Tenant.String(),
		Subject:            d.Subject,
		Lifecycle:          string(d.Lifecycle),
		MembershipVersion:  d.MembershipVersion,
		EntitlementVersion: d.EntitlementVersion,
		DecidedAt:          d.DecidedAt.UTC(),
		Grants:             grantNames(d.TenantGrants),
	}
}

func toDecisionResponse(d sk.AdmissionDecision) decisionResponse {
	return decisionResponse{
		Admitted:           d.Admitted,
		TenantId:           d.Tenant.String(),
		Subject:            d.Subject,
		MembershipVersion:  d.MembershipVersion,
		EntitlementVersion: d.EntitlementVersion,
		Lifecycle:          string(d.Lifecycle),
		Epochs: epochsResponse{
			Lifecycle: d.Epochs.Lifecycle,
			Authority: d.Epochs.Authority,
			Placement: d.Epochs.Placement,
			Recovery:  d.Epochs.Recovery,
		},
		Placement: d.Placement,
		DecidedAt: d.DecidedAt.UTC().Format(time.RFC3339Nano),
		Grants:    grantNames(d.TenantGrants),
	}
}
