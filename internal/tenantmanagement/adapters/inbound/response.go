package inbound

import (
	"sort"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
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

// --- the platform administration family ----------------------------------------
//
// These are wire types like the two above, and for the same reason: an
// application summary is this context's own projection and changes when the
// aggregate does, while a response is a contract with whatever reads it. No
// schema exists under contracts/ for any of them, so they are Proposed wire
// types and not a contract; none may be decoded strictly by a client until
// one does.

// accountResponse is one tenant account as a platform operator reads it.
//
// It carries both lifecycles. `state` is the aggregate's fifteen-state
// position and is what the operator acts on; `kernelLifecycle` is the
// four-state projection admission answers with. Rendering one instead of the
// other would leave an operator unable to tell a suspension that is waiting
// for its start fence from one that has finished.
type accountResponse struct {
	TenantId            string   `json:"tenantId"`
	State               string   `json:"state"`
	KernelLifecycle     string   `json:"kernelLifecycle"`
	MayAdmit            bool     `json:"mayAdmit"`
	TenantEpoch         uint64   `json:"tenantEpoch"`
	RecoveryAuthEpoch   uint64   `json:"recoveryAuthEpoch"`
	LastReceiptSequence uint64   `json:"lastReceiptSequence"`
	Regions             []string `json:"regions"`
}

type accountListResponse struct {
	Items      []accountResponse `json:"items"`
	NextCursor string            `json:"nextCursor,omitempty"`
}

// membershipResponse is one membership as a platform operator reads it.
type membershipResponse struct {
	TenantId string   `json:"tenantId"`
	Subject  string   `json:"subject"`
	Grants   []string `json:"grants"`
	Version  uint64   `json:"version"`
	Active   bool     `json:"active"`
}

type membershipListResponse struct {
	Items      []membershipResponse `json:"items"`
	NextCursor string               `json:"nextCursor,omitempty"`
}

type placementResponse struct {
	Cell       string `json:"cell"`
	Region     string `json:"region"`
	State      string `json:"state"`
	Epoch      uint64 `json:"epoch"`
	TargetCell string `json:"targetCell,omitempty"`
}

type quotaResponse struct {
	Feature string `json:"feature"`
	Quota   uint64 `json:"quota"`
}

// entitlementsResponse carries the budget policy reference and never an
// amount: what a budget costs is not this context's fact.
type entitlementsResponse struct {
	PolicyVersion uint64          `json:"policyVersion"`
	BudgetPolicy  string          `json:"budgetPolicy"`
	Quotas        []quotaResponse `json:"quotas"`
}

// tenantDetailResponse is one tenant's administration screen.
//
// Placement and entitlements are pointers because an account in provisioning
// legitimately has neither. A null says the record is absent; a zero-valued
// object would say the tenant is placed in the empty cell, which is not a
// thing that can be true.
//
// `steps` is the use case's operator step table filtered by the account's
// current state. A client renders exactly these verbs: a verb it adds is one
// the aggregate would refuse, and a verb it drops is one the operator then
// cannot reach.
type tenantDetailResponse struct {
	Account      accountResponse       `json:"account"`
	Placement    *placementResponse    `json:"placement"`
	Entitlements *entitlementsResponse `json:"entitlements"`
	Steps        []stepResponse        `json:"steps"`
}

// stepResponse is one offered lifecycle step and the state it reaches, so a
// screen can say where a verb leads without restating the aggregate.
type stepResponse struct {
	Step    string `json:"step"`
	Reaches string `json:"reaches"`
}

func toAccountResponse(summary application.AccountSummary) accountResponse {
	regions := summary.Regions
	if regions == nil {
		regions = []string{}
	}
	return accountResponse{
		TenantId:            summary.TenantId,
		State:               summary.State,
		KernelLifecycle:     summary.KernelLifecycle,
		MayAdmit:            summary.MayAdmit,
		TenantEpoch:         summary.TenantEpoch,
		RecoveryAuthEpoch:   summary.RecoveryAuthEpoch,
		LastReceiptSequence: summary.LastReceiptSequence,
		Regions:             regions,
	}
}

func toAccountListResponse(page application.AccountPage) accountListResponse {
	items := make([]accountResponse, 0, len(page.Items))
	for _, item := range page.Items {
		items = append(items, toAccountResponse(item))
	}
	return accountListResponse{Items: items, NextCursor: page.NextCursor}
}

func toMembershipResponse(summary application.MembershipSummary) membershipResponse {
	grants := summary.Grants
	if grants == nil {
		grants = []string{}
	}
	return membershipResponse{
		TenantId: summary.TenantId,
		Subject:  summary.Subject,
		Grants:   grants,
		Version:  summary.Version,
		Active:   summary.Active,
	}
}

func toMembershipListResponse(page application.MembershipPage) membershipListResponse {
	items := make([]membershipResponse, 0, len(page.Items))
	for _, item := range page.Items {
		items = append(items, toMembershipResponse(item))
	}
	return membershipListResponse{Items: items, NextCursor: page.NextCursor}
}

func toTenantDetailResponse(detail application.TenantDetail) tenantDetailResponse {
	out := tenantDetailResponse{
		Account: toAccountResponse(detail.Account),
		Steps:   make([]stepResponse, 0, len(detail.Steps)),
	}
	for _, step := range detail.Steps {
		reaches, _ := application.StepReaches(step)
		out.Steps = append(out.Steps, stepResponse{Step: string(step), Reaches: reaches})
	}
	if detail.PlacementKnown {
		out.Placement = &placementResponse{
			Cell:       detail.Placement.Cell,
			Region:     detail.Placement.Region,
			State:      detail.Placement.State,
			Epoch:      detail.Placement.Epoch,
			TargetCell: detail.Placement.TargetCell,
		}
	}
	if detail.EntitlementsKnown {
		quotas := make([]quotaResponse, 0, len(detail.Entitlements.Quotas))
		for _, quota := range detail.Entitlements.Quotas {
			quotas = append(quotas, quotaResponse{Feature: quota.Feature, Quota: quota.Quota})
		}
		out.Entitlements = &entitlementsResponse{
			PolicyVersion: detail.Entitlements.PolicyVersion,
			BudgetPolicy:  detail.Entitlements.BudgetPolicy,
			Quotas:        quotas,
		}
	}
	return out
}
